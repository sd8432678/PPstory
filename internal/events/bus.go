// Package events 提供进程内事件总线，用于把业务事件推给 WebSocket 网关。
// 单机阶段用内存实现；多实例部署时替换为 Redis Pub/Sub 或消息队列即可。
package events

import (
	"sync"
	"time"
)

// Event 业务事件，AccountID 决定推送目标。
type Event struct {
	AccountID string
	Type      string
	Data      any
	At        int64
}

// Bus 简单的发布订阅实现。
type Bus struct {
	mu     sync.RWMutex
	nextID int64
	subs   map[int64]chan Event
}

// NewBus 创建事件总线。
func NewBus() *Bus {
	return &Bus{subs: make(map[int64]chan Event)}
}

// Subscribe 订阅事件，返回订阅 ID 与只读通道。buffer 为通道缓冲长度。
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

// Publish 非阻塞广播。订阅者消费过慢时丢弃事件，避免拖慢结算链路，
// 客户端重连/刷新时以服务端快照为准。
func (b *Bus) Publish(accountID, eventType string, data any) {
	e := Event{AccountID: accountID, Type: eventType, Data: data, At: time.Now().UnixMilli()}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subs {
		select {
		case ch <- e:
		default:
		}
	}
}
