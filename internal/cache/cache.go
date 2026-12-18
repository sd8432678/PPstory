// Package cache 定义会话、冷却、幂等与在线状态所需的最小接口。
// 生产环境使用 Redis 实现，内存实现仅用于单元测试与单实例本地开发。
package cache

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound 缓存键不存在。
var ErrNotFound = errors.New("cache: 键不存在")

// SessionStore 登录会话。
type SessionStore interface {
	Put(ctx context.Context, token, accountID string, ttl time.Duration) error
	GetSession(ctx context.Context, token string) (string, error)
	Delete(ctx context.Context, token string) error
}

// CooldownStore 原子冷却，用于偷菜频控。
type CooldownStore interface {
	// Acquire 在 key 未处于冷却期时占用并返回 true。
	Acquire(ctx context.Context, key string, ttl time.Duration) (bool, error)
	// ReleaseCooldown 释放本次占用，用于业务失败时退还冷却。
	ReleaseCooldown(ctx context.Context, key string) error
}

// IdempotencyRecord 写接口的幂等结果快照。
type IdempotencyRecord struct {
	Status      int    `json:"status"`
	ContentType string `json:"content_type"`
	Body        []byte `json:"body"`
}

// IdempotencyStore 写接口幂等。Begin 获取处理锁，Save 保存结果，Release 释放锁。
type IdempotencyStore interface {
	Begin(ctx context.Context, key string, ttl time.Duration) (bool, error)
	GetRecord(ctx context.Context, key string) (*IdempotencyRecord, error)
	Save(ctx context.Context, key string, rec IdempotencyRecord, ttl time.Duration) error
	Release(ctx context.Context, key string) error
}

// KVStore 通用键值缓存，用于邻居推荐结果等可重算的数据。
// 键失效即回源计算，不参与任何结算，允许 Redis 丢数据。
type KVStore interface {
	GetValue(ctx context.Context, key string) ([]byte, error)
	SetValue(ctx context.Context, key string, val []byte, ttl time.Duration) error
	DeleteValue(ctx context.Context, key string) error
}

// PresenceStore 在线状态，按账号+实例维度记录并带过期时间。
type PresenceStore interface {
	Online(ctx context.Context, accountID, instanceID string, ttl time.Duration) error
	Offline(ctx context.Context, accountID, instanceID string) error
	Count(ctx context.Context) (int64, error)
}

// Health 缓存连通性检查。
type Health interface {
	Ping(ctx context.Context) error
}
