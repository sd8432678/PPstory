// Package redis 提供 cache 接口的 Redis 实现，用于多实例部署。
package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ppstory/server/internal/cache"
)

// Options Redis 连接参数。
type Options struct {
	Addr        string
	Password    string
	DB          int
	PoolSize    int
	DialTimeout time.Duration
	KeyPrefix   string
}

// Cache Redis 缓存实现，同时满足会话、冷却、幂等、在线状态接口。
type Cache struct {
	client *goredis.Client
	prefix string
}

// New 建立连接并做 PING 检查，避免服务“假启动”。
func New(ctx context.Context, opts Options) (*Cache, error) {
	if opts.Addr == "" {
		return nil, errors.New("redis: addr 不能为空")
	}
	if opts.PoolSize <= 0 {
		opts.PoolSize = 20
	}
	if opts.DialTimeout <= 0 {
		opts.DialTimeout = 3 * time.Second
	}
	if opts.KeyPrefix == "" {
		opts.KeyPrefix = "ppstory"
	}
	client := goredis.NewClient(&goredis.Options{
		Addr:        opts.Addr,
		Password:    opts.Password,
		DB:          opts.DB,
		PoolSize:    opts.PoolSize,
		DialTimeout: opts.DialTimeout,
	})
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("redis: 连接检查失败: %w", err)
	}
	return &Cache{client: client, prefix: opts.KeyPrefix}, nil
}

// Close 关闭连接。
func (c *Cache) Close() error { return c.client.Close() }

// Client 暴露底层客户端，供事件总线复用。
func (c *Cache) Client() *goredis.Client { return c.client }

// Ping 健康检查。
func (c *Cache) Ping(ctx context.Context) error { return c.client.Ping(ctx).Err() }

func (c *Cache) key(kind, id string) string {
	return c.prefix + ":" + kind + ":" + id
}

// --- 会话 ---

func (c *Cache) Put(ctx context.Context, token, accountID string, ttl time.Duration) error {
	return c.client.Set(ctx, c.key("session", token), accountID, ttl).Err()
}

func (c *Cache) GetSession(ctx context.Context, token string) (string, error) {
	val, err := c.client.Get(ctx, c.key("session", token)).Result()
	if errors.Is(err, goredis.Nil) {
		return "", cache.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return val, nil
}

func (c *Cache) Delete(ctx context.Context, token string) error {
	return c.client.Del(ctx, c.key("session", token)).Err()
}

// --- 通用 KV（邻居推荐结果缓存）---

func (c *Cache) GetValue(ctx context.Context, key string) ([]byte, error) {
	val, err := c.client.Get(ctx, c.key("kv", key)).Bytes()
	if errors.Is(err, goredis.Nil) {
		return nil, cache.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return val, nil
}

func (c *Cache) SetValue(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	return c.client.Set(ctx, c.key("kv", key), val, ttl).Err()
}

func (c *Cache) DeleteValue(ctx context.Context, key string) error {
	return c.client.Del(ctx, c.key("kv", key)).Err()
}

// --- 冷却 ---

func (c *Cache) Acquire(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return c.client.SetNX(ctx, c.key("cd", key), "1", ttl).Result()
}

// ReleaseCooldown 删除冷却键，用于偷菜失败时退还冷却。
func (c *Cache) ReleaseCooldown(ctx context.Context, key string) error {
	return c.client.Del(ctx, c.key("cd", key)).Err()
}

// --- 幂等 ---

func (c *Cache) Begin(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return c.client.SetNX(ctx, c.key("idem:lock", key), "1", ttl).Result()
}

func (c *Cache) GetRecord(ctx context.Context, key string) (*cache.IdempotencyRecord, error) {
	raw, err := c.client.Get(ctx, c.key("idem", key)).Bytes()
	if errors.Is(err, goredis.Nil) {
		return nil, cache.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var rec cache.IdempotencyRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, fmt.Errorf("redis: 解析幂等结果失败: %w", err)
	}
	return &rec, nil
}

func (c *Cache) Save(ctx context.Context, key string, rec cache.IdempotencyRecord, ttl time.Duration) error {
	raw, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("redis: 序列化幂等结果失败: %w", err)
	}
	pipe := c.client.TxPipeline()
	pipe.Set(ctx, c.key("idem", key), raw, ttl)
	pipe.Del(ctx, c.key("idem:lock", key))
	_, err = pipe.Exec(ctx)
	return err
}

func (c *Cache) Release(ctx context.Context, key string) error {
	return c.client.Del(ctx, c.key("idem:lock", key)).Err()
}

// --- 在线状态 ---
// 每个连接一条带 TTL 的 string 键，按账号+实例区分，天然支持多实例与自动过期。

const onlineKind = "online"

func (c *Cache) onlineKey(accountID, instanceID string) string {
	return c.key(onlineKind, accountID+"|"+instanceID)
}

func (c *Cache) Online(ctx context.Context, accountID, instanceID string, ttl time.Duration) error {
	return c.client.Set(ctx, c.onlineKey(accountID, instanceID), "1", ttl).Err()
}

func (c *Cache) Offline(ctx context.Context, accountID, instanceID string) error {
	return c.client.Del(ctx, c.onlineKey(accountID, instanceID)).Err()
}

func (c *Cache) Count(ctx context.Context) (int64, error) {
	pattern := c.prefix + ":" + onlineKind + ":*"
	var cursor uint64
	var count int64
	for {
		keys, next, err := c.client.Scan(ctx, cursor, pattern, 200).Result()
		if err != nil {
			return 0, err
		}
		count += int64(len(keys))
		cursor = next
		if cursor == 0 {
			return count, nil
		}
	}
}
