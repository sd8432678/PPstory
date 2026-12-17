// Package events 提供事件总线。单实例使用进程内分发；
// 配置 Redis 后通过 Pub/Sub 跨实例转发，保证多网关下推送不丢。
package events

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// Event 业务事件，AccountID 决定推送目标。
type Event struct {
	AccountID string
	Type      string
	Data      any
	At        int64
}

// Bus 发布订阅实现。
type Bus struct {
	mu     sync.RWMutex
	nextID int64
	subs   map[int64]chan Event

	remote     *goredis.Client
	instanceID string
	channel    string
}

// NewBus 创建本地事件总线。
func NewBus() *Bus {
	return &Bus{subs: make(map[int64]chan Event)}
}

// EnableRedis 开启跨实例转发。事件同时本地分发并发布到 Redis，
// 其它实例收到后只做本地分发，Origin 相同的消息会被忽略。
func (b *Bus) EnableRedis(ctx context.Context, client *goredis.Client, instanceID, channel string) {
	if client == nil || channel == "" {
		return
	}
	b.remote = client
	b.instanceID = instanceID
	b.channel = channel
	go b.subscribeRemote(ctx)
}

type remoteEvent struct {
	Origin    string          `json:"origin"`
	AccountID string          `json:"account_id"`
	Type      string          `json:"type"`
	Data      json.RawMessage `json:"data"`
	At        int64           `json:"at"`
}

func (b *Bus) subscribeRemote(ctx context.Context) {
	sub := b.remote.Subscribe(ctx, b.channel)
	defer func() { _ = sub.Close() }()
	ch := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			var re remoteEvent
			if err := json.Unmarshal([]byte(msg.Payload), &re); err != nil {
				continue
			}
			if re.Origin == b.instanceID {
				continue // 本实例已本地分发过
			}
			b.deliver(Event{AccountID: re.AccountID, Type: re.Type, Data: re.Data, At: re.At})
		}
	}
}

// Subscribe 订阅事件，返回订阅 ID 与只读通道。
func (b *Bus) Subscribe(buffer int) (int64, <-chan Event) {
	if buffer <= 0 {
		buffer = 128
	}
	ch := make(chan Event, buffer)
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.subs[id] = ch
	b.mu.Unlock()
	return id, ch
}

// Unsubscribe 取消订阅并关闭通道。
func (b *Bus) Unsubscribe(id int64) {
	b.mu.Lock()
	if ch, ok := b.subs[id]; ok {
		delete(b.subs, id)
		close(ch)
	}
	b.mu.Unlock()
}

// Publish 非阻塞本地广播 + 异步跨实例发布。
func (b *Bus) Publish(accountID, eventType string, data any) {
	at := time.Now().UnixMilli()
	b.deliver(Event{AccountID: accountID, Type: eventType, Data: data, At: at})

	if b.remote == nil {
		return
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	payload, err := json.Marshal(remoteEvent{Origin: b.instanceID, AccountID: accountID, Type: eventType, Data: raw, At: at})
	if err != nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = b.remote.Publish(ctx, b.channel, payload).Err()
	}()
}

func (b *Bus) deliver(e Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subs {
		select {
		case ch <- e:
		default:
		}
	}
}
