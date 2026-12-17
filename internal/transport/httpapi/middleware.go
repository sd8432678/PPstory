package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ppstory/server/internal/service"
)

type contextKey string

const ctxKeyAccountID contextKey = "account_id"

func accountIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(ctxKeyAccountID).(string)
	return id
}

// requireAuth 校验 Bearer Token，并把账号 ID 放入请求上下文。
func (a *api) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		accountID, err := a.auth.Authenticate(token)
		if err != nil {
			writeError(w, a.logger, err)
			return
		}
		// 同步给外层访问日志，避免日志里账号为空。
		if setter, ok := w.(accountIDSetter); ok {
			setter.setAccountID(accountID)
		}
		ctx := context.WithValue(r.Context(), ctxKeyAccountID, accountID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if len(header) > 7 && strings.EqualFold(header[:7], "bearer ") {
		return strings.TrimSpace(header[7:])
	}
	return ""
}

// statusRecorder 记录状态码供访问日志使用，同时保留 Hijack/Flush 能力，
// 否则 WebSocket 升级会因包装器丢失 http.Hijacker 而失败。
type statusRecorder struct {
	http.ResponseWriter
	status    int
	accountID string
}

type accountIDSetter interface {
	setAccountID(id string)
}

func (r *statusRecorder) setAccountID(id string) { r.accountID = id }

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("httpapi: ResponseWriter 不支持 Hijack")
	}
	return h.Hijack()
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (a *api) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		// WebSocket 是长连接，握手由 hijack 直接完成，不纳入常规耗时日志；
		// 连接生命周期由 ws.Hub 记录。
		if r.URL.Path == "/ws" {
			return
		}
		a.logger.Info("http",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"cost_ms", time.Since(start).Milliseconds(),
			"account_id", rec.accountID,
		)
	})
}

func (a *api) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				a.logger.Error("panic 已恢复", "panic", v, "path", r.URL.Path)
				writeError(w, a.logger, service.Internal(fmt.Errorf("panic: %v", v)))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// cors 允许 Godot Web 导出/调试页面跨域访问。生产环境请收紧 allowed。
func cors(allowed []string, next http.Handler) http.Handler {
	allowAll := false
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, origin := range allowed {
		if origin == "*" {
			allowAll = true
		}
		allowedSet[origin] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if allowAll {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else if _, ok := allowedSet[origin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// idempotency 对带 Idempotency-Key 的写请求做结果缓存，防止客户端重试造成重复结算。
// 缓存范围：账号 + 路径 + key；同一 key 的并发请求会串行执行并复用首个结果。
type idempotency struct {
	mu      sync.Mutex
	entries map[string]*idemEntry
	ttl     time.Duration
	now     func() time.Time
}

type idemEntry struct {
	mu          sync.Mutex
	done        bool
	status      int
	contentType string
	body        []byte
	at          time.Time
}

func newIdempotency(ttl time.Duration) *idempotency {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	return &idempotency{entries: make(map[string]*idemEntry), ttl: ttl, now: time.Now}
}

func (m *idempotency) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if key == "" {
			next.ServeHTTP(w, r)
			return
		}
		if len(key) > 128 {
			writeError(w, nil, service.InvalidParam("Idempotency-Key 过长"))
			return
		}
		cacheKey := accountIDFrom(r.Context()) + "|" + r.URL.Path + "|" + key
		entry := m.entryFor(cacheKey)
		entry.mu.Lock()
		defer entry.mu.Unlock()
		if entry.done {
			w.Header().Set("Content-Type", entry.contentType)
			w.Header().Set("Idempotent-Replayed", "true")
			w.WriteHeader(entry.status)
			_, _ = w.Write(entry.body)
			return
		}
		rec := newBufferRecorder()
		next.ServeHTTP(rec, r)
		// 仅缓存非 5xx 结果，服务端临时故障允许客户端用同一 key 重试。
		if rec.status < http.StatusInternalServerError {
			entry.done = true
			entry.status = rec.status
			entry.body = rec.body.Bytes()
			entry.contentType = rec.header.Get("Content-Type")
			entry.at = m.now()
		}
		for k, values := range rec.header {
			for _, v := range values {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(rec.status)
		_, _ = w.Write(rec.body.Bytes())
	})
}

func (m *idempotency) entryFor(key string) *idemEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.entries[key]; ok {
		return e
	}
	m.sweepLocked()
	e := &idemEntry{at: m.now()}
	m.entries[key] = e
	return e
}

func (m *idempotency) sweepLocked() {
	now := m.now()
	for key, e := range m.entries {
		// 成功结果按 TTL 回收；长时间未完成的请求（异常场景）也一并清理。
		if now.Sub(e.at) > m.ttl {
			delete(m.entries, key)
		}
	}
}

type bufferRecorder struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func newBufferRecorder() *bufferRecorder {
	return &bufferRecorder{header: make(http.Header), status: http.StatusOK}
}

func (r *bufferRecorder) Header() http.Header         { return r.header }
func (r *bufferRecorder) WriteHeader(code int)        { r.status = code }
func (r *bufferRecorder) Write(b []byte) (int, error) { return r.body.Write(b) }
