// Package ws 实现 WebSocket 推送网关。
// 设计取舍：WebSocket 只用于服务端推送与心跳，所有写操作仍走 HTTP，
// 避免同一套校验逻辑维护两份，也便于按接口做幂等与限流。
package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/ppstory/server/internal/cache"
	"github.com/ppstory/server/internal/events"
	"github.com/ppstory/server/internal/protocol"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = 25 * time.Second
	presenceTTL    = 90 * time.Second
	maxMessageSize = 4 << 10
)

// Authenticator 由认证服务实现，避免 ws 包反向依赖 service。
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (string, error)
}

// Frame 是 WebSocket 帧的统一结构，与 HTTP 响应用同一套 code/data。
type Frame struct {
	Type  string `json:"type"`
	ReqID string `json:"req_id,omitempty"`
	protocol.Envelope
}

// Hub 维护账号到连接的映射，并按账号路由事件。
type Hub struct {
	logger         *slog.Logger
	queueSize      int
	allowedOrigins []string
	upgrader       websocket.Upgrader
	presence       cache.PresenceStore
	instanceID     string

	mu      sync.RWMutex
	clients map[string]map[*client]struct{}
}

// NewHub 创建推送网关。presence 为空时跳在线状态写入。
func NewHub(logger *slog.Logger, queueSize int, allowedOrigins []string, presence cache.PresenceStore, instanceID string) *Hub {
	if queueSize <= 0 {
		queueSize = 64
	}
	h := &Hub{
		logger:         logger,
		queueSize:      queueSize,
		allowedOrigins: allowedOrigins,
		presence:       presence,
		instanceID:     instanceID,
		clients:        make(map[string]map[*client]struct{}),
	}
	h.upgrader = websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 8192,
		CheckOrigin:     h.checkOrigin,
	}
	return h
}

func (h *Hub) checkOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // 原生客户端（Godot）通常不带 Origin
	}
	for _, allowed := range h.allowedOrigins {
		if allowed == "*" {
			return true
		}
		if strings.EqualFold(allowed, origin) {
			return true
		}
	}
	// 同源访问允许
	host := strings.TrimPrefix(strings.TrimPrefix(origin, "http://"), "https://")
	return strings.EqualFold(host, r.Host)
}

// Handler 处理升级请求。令牌通过 ?token= 传入（原生客户端无法自定义握手头时使用），
// 也支持 Authorization: Bearer。
func (h *Hub) Handler(auth Authenticator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("token")
		if token == "" {
			header := r.Header.Get("Authorization")
			if len(header) > 7 && strings.EqualFold(header[:7], "bearer ") {
				token = strings.TrimSpace(header[7:])
			}
		}
		if token == "" {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			http.Error(w, `{"code":1002,"msg":"缺少 token"}`, http.StatusUnauthorized)
			return
		}
		accountID, err := auth.Authenticate(r.Context(), token)
		if err != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			http.Error(w, `{"code":1002,"msg":"token 无效或已过期"}`, http.StatusUnauthorized)
			return
		}
		conn, err := h.upgrader.Upgrade(w, r, nil)
		if err != nil {
			h.logger.Warn("websocket 升级失败", "error", err)
			return
		}
		c := &client{hub: h, conn: conn, accountID: accountID, send: make(chan []byte, h.queueSize)}
		h.register(c)
		c.enqueue(Frame{
			Type:     "hello",
			Envelope: protocol.Envelope{Code: protocol.CodeOK, Data: map[string]any{"account_id": accountID}, ServerTime: time.Now().UnixMilli()},
		})
		go c.writeLoop()
		c.readLoop()
		h.unregister(c)
		_ = conn.Close()
	}
}

// Run 订阅事件总线并路由到对应账号的连接，直到 ctx 取消。
func (h *Hub) Run(ctx context.Context, bus *events.Bus) {
	subID, ch := bus.Subscribe(512)
	defer bus.Unsubscribe(subID)
	for {
		select {
		case <-ctx.Done():
			h.Shutdown()
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			raw, err := json.Marshal(Frame{
				Type:     e.Type,
				Envelope: protocol.Envelope{Code: protocol.CodeOK, Data: e.Data, ServerTime: e.At},
			})
			if err != nil {
				h.logger.Error("websocket 事件序列化失败", "type", e.Type, "error", err)
				continue
			}
			h.broadcast(e.AccountID, raw)
		}
	}
}

// Shutdown 关闭所有连接。
func (h *Hub) Shutdown() {
	h.mu.Lock()
	all := make([]*client, 0, len(h.clients))
	for _, set := range h.clients {
		for c := range set {
			all = append(all, c)
		}
	}
	h.clients = make(map[string]map[*client]struct{})
	h.mu.Unlock()
	for _, c := range all {
		c.shutdown()
		_ = c.conn.Close()
	}
}

func (h *Hub) register(c *client) {
	h.mu.Lock()
	set, ok := h.clients[c.accountID]
	if !ok {
		set = make(map[*client]struct{})
		h.clients[c.accountID] = set
	}
	set[c] = struct{}{}
	count := len(set)
	h.mu.Unlock()
	h.logger.Info("websocket 已连接", "account_id", c.accountID, "connections", count)
	h.markOnline(c.accountID)
}

func (h *Hub) unregister(c *client) {
	h.mu.Lock()
	if set, ok := h.clients[c.accountID]; ok {
		delete(set, c)
		if len(set) == 0 {
			delete(h.clients, c.accountID)
		}
	}
	h.mu.Unlock()
	c.shutdown()
	h.markOffline(c.accountID)
}

// markOnline 写入/刷新在线状态，TTL 90s，由心跳周期性续期。
func (h *Hub) markOnline(accountID string) {
	if h.presence == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := h.presence.Online(ctx, accountID, h.instanceID, presenceTTL); err != nil {
		h.logger.Warn("写入在线状态失败", "account_id", accountID, "error", err)
		return
	}
	if n, err := h.presence.Count(ctx); err == nil {
		h.logger.Info("在线人数更新", "account_id", accountID, "online", n)
	}
}

func (h *Hub) markOffline(accountID string) {
	if h.presence == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := h.presence.Offline(ctx, accountID, h.instanceID); err != nil {
		h.logger.Warn("清理在线状态失败", "account_id", accountID, "error", err)
	}
}

func (h *Hub) broadcast(accountID string, raw []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients[accountID] {
		if !c.enqueueRaw(raw) {
			h.logger.Warn("websocket 推送队列已满，丢弃事件", "account_id", accountID)
		}
	}
}

type client struct {
	hub       *Hub
	conn      *websocket.Conn
	accountID string

	mu     sync.Mutex
	closed bool
	send   chan []byte
}

func (c *client) enqueue(frame Frame) bool {
	raw, err := json.Marshal(frame)
	if err != nil {
		c.hub.logger.Error("websocket 帧序列化失败", "type", frame.Type, "error", err)
		return false
	}
	return c.enqueueRaw(raw)
}

func (c *client) enqueueRaw(raw []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return false
	}
	select {
	case c.send <- raw:
		return true
	default:
		return false
	}
}

func (c *client) shutdown() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	close(c.send)
}

func (c *client) writeLoop() {
	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()
	defer func() { _ = c.conn.Close() }()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
			c.hub.markOnline(c.accountID)
		}
	}
}

func (c *client) readLoop() {
	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		_, raw, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
				c.hub.logger.Info("websocket 断开", "account_id", c.accountID, "error", err)
			}
			return
		}
		var in struct {
			Type  string `json:"type"`
			ReqID string `json:"req_id"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			c.enqueue(Frame{Type: "error", Envelope: protocol.Envelope{Code: protocol.CodeInvalidParam, Msg: "帧格式错误", ServerTime: time.Now().UnixMilli()}})
			continue
		}
		switch in.Type {
		case "ping":
			c.enqueue(Frame{
				Type:     "pong",
				ReqID:    in.ReqID,
				Envelope: protocol.Envelope{Code: protocol.CodeOK, ServerTime: time.Now().UnixMilli()},
			})
		default:
			c.enqueue(Frame{
				Type:     "error",
				ReqID:    in.ReqID,
				Envelope: protocol.Envelope{Code: protocol.CodeInvalidParam, Msg: "WebSocket 仅支持心跳与推送，业务操作请调用 HTTP 接口", ServerTime: time.Now().UnixMilli()},
			})
		}
	}
}
