// Package memory 提供 cache 接口的内存实现，仅用于单实例开发与测试。
package memory

import (
	"context"
	"sync"
	"time"

	"github.com/ppstory/server/internal/cache"
)

type session struct {
	accountID string
	expiresAt time.Time
}

type Cache struct {
	mu       sync.Mutex
	sessions map[string]session
	cooldown map[string]time.Time
	idem     map[string]idemEntry
	presence map[string]time.Time
	kv       map[string]kvEntry
	now      func() time.Time
}

type idemEntry struct {
	locked  bool
	record  *cache.IdempotencyRecord
	expires time.Time
}

type kvEntry struct {
	val       []byte
	expiresAt time.Time
}

// New 创建内存缓存。
func New() *Cache {
	return &Cache{
		sessions: make(map[string]session),
		cooldown: make(map[string]time.Time),
		idem:     make(map[string]idemEntry),
		presence: make(map[string]time.Time),
		kv:       make(map[string]kvEntry),
		now:      time.Now,
	}
}

// SetClock 注入时钟，便于单元测试控制过期与冷却。
func (c *Cache) SetClock(now func() time.Time) {
	if now == nil {
		return
	}
	c.mu.Lock()
	c.now = now
	c.mu.Unlock()
}

func (c *Cache) Put(ctx context.Context, token, accountID string, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessions[token] = session{accountID: accountID, expiresAt: c.now().Add(ttl)}
	return nil
}

func (c *Cache) GetSession(ctx context.Context, token string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.sessions[token]
	if !ok || c.now().After(s.expiresAt) {
		delete(c.sessions, token)
		return "", cache.ErrNotFound
	}
	return s.accountID, nil
}

func (c *Cache) Delete(ctx context.Context, token string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.sessions, token)
	return nil
}

// --- 通用 KV ---

func (c *Cache) GetValue(ctx context.Context, key string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.kv[key]
	if !ok || c.now().After(e.expiresAt) {
		delete(c.kv, key)
		return nil, cache.ErrNotFound
	}
	return e.val, nil
}

func (c *Cache) SetValue(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.kv[key] = kvEntry{val: val, expiresAt: c.now().Add(ttl)}
	return nil
}

func (c *Cache) DeleteValue(ctx context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.kv, key)
	return nil
}

func (c *Cache) Acquire(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if until, ok := c.cooldown[key]; ok && now.Before(until) {
		return false, nil
	}
	c.cooldown[key] = now.Add(ttl)
	return true, nil
}

func (c *Cache) ReleaseCooldown(ctx context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.cooldown, key)
	return nil
}

func (c *Cache) Begin(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	e, ok := c.idem[key]
	if ok && now.Before(e.expires) {
		if e.locked {
			return false, nil
		}
		return true, nil // 已有结果时仍进入执行，Save 会覆盖（生产实现由调用方先 Get）
	}
	c.idem[key] = idemEntry{locked: true, expires: now.Add(ttl)}
	return true, nil
}

func (c *Cache) GetRecord(ctx context.Context, key string) (*cache.IdempotencyRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.idem[key]
	if !ok || e.record == nil || c.now().After(e.expires) {
		return nil, cache.ErrNotFound
	}
	return e.record, nil
}

func (c *Cache) Save(ctx context.Context, key string, rec cache.IdempotencyRecord, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := rec
	c.idem[key] = idemEntry{record: &r, expires: c.now().Add(ttl)}
	return nil
}

func (c *Cache) Release(ctx context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.idem[key]
	if ok && e.locked && e.record == nil {
		delete(c.idem, key)
	}
	return nil
}

func (c *Cache) Online(ctx context.Context, accountID, instanceID string, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.presence[accountID+"|"+instanceID] = c.now().Add(ttl)
	return nil
}

func (c *Cache) Offline(ctx context.Context, accountID, instanceID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.presence, accountID+"|"+instanceID)
	return nil
}

func (c *Cache) Count(ctx context.Context) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	var n int64
	for key, until := range c.presence {
		if now.After(until) {
			delete(c.presence, key)
			continue
		}
		n++
	}
	return n, nil
}

func (c *Cache) Ping(ctx context.Context) error { return nil }
