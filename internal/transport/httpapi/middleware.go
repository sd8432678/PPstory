package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/ppstory/server/internal/cache"
	"github.com/ppstory/server/internal/protocol"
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
		accountID, err := a.auth.Authenticate(r.Context(), bearerToken(r))
		if err != nil {
			writeError(w, a.logger, err)
			return
		}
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

// statusRecorder 记录状态码供访问日志使用，同时保留 Hijack/Flush 能力。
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
		if r.URL.Path == "/ws" {
			return // 长连接由 ws.Hub 记录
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

// cors 允许 Godot Web 导出/调试页面跨域访问。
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

// idempotency 使用 Redis 缓存写接口结果，防止客户端重试造成重复结算。
// 同一 key 的并发请求通过 SETNX 锁串行化，后到请求等待并复用首个结果。
type idempotency struct {
	store cache.IdempotencyStore
	ttl   time.Duration
}

func newIdempotency(store cache.IdempotencyStore, ttl time.Duration) *idempotency {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	return &idempotency{store: store, ttl: ttl}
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
		cacheKey := idempotencyKey(accountIDFrom(r.Context()), r.URL.Path, key)
		if rec, err := m.store.GetRecord(r.Context(), cacheKey); err == nil {
			writeRecord(w, rec)
			return
		} else if !errors.Is(err, cache.ErrNotFound) {
			writeError(w, nil, service.Internal(err))
			return
		}
		acquired, err := m.store.Begin(r.Context(), cacheKey, 30*time.Second)
		if err != nil {
			writeError(w, nil, service.Internal(err))
			return
		}
		if !acquired {
			m.replay(w, r, cacheKey)
			return
		}

		rec := newBufferRecorder()
		next.ServeHTTP(rec, r)
		if rec.status >= http.StatusInternalServerError {
			// 5xx 不缓存，释放锁允许客户端用同一 key 重试。
			releaseCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = m.store.Release(releaseCtx, cacheKey)
			cancel()
		} else {
			saveCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = m.store.Save(saveCtx, cacheKey, cache.IdempotencyRecord{
				Status:      rec.status,
				ContentType: rec.header.Get("Content-Type"),
				Body:        rec.body.Bytes(),
			}, m.ttl)
			cancel()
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

// replay 等待在途请求完成并重放其结果。
func (m *idempotency) replay(w http.ResponseWriter, r *http.Request, cacheKey string) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec, err := m.store.GetRecord(r.Context(), cacheKey)
		if err == nil {
			writeRecord(w, rec)
			return
		}
		if !errors.Is(err, cache.ErrNotFound) {
			writeError(w, nil, service.Internal(err))
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	writeError(w, nil, service.Conflict("上一次请求仍在处理中，请稍后重试"))
}

func idempotencyKey(accountID, path, key string) string {
	sum := sha1.Sum([]byte(path))
	return accountID + ":" + hex.EncodeToString(sum[:8]) + ":" + key
}

func writeRecord(w http.ResponseWriter, rec *cache.IdempotencyRecord) {
	w.Header().Set("Content-Type", rec.ContentType)
	w.Header().Set("Idempotent-Replayed", "true")
	w.WriteHeader(rec.Status)
	_, _ = w.Write(rec.Body)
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

var _ = protocol.CodeOK
