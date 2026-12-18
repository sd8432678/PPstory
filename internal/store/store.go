// Package store 定义持久化接口。业务层只依赖该接口，
// 便于从内存实现切换到 MySQL 实现。
package store

import (
	"context"
	"errors"

	"github.com/ppstory/server/internal/domain"
)

// 仓储错误。业务层根据它们映射为合适的协议响应码。
var (
	ErrNotFound      = errors.New("store: 记录不存在")
	ErrAlreadyExists = errors.New("store: 记录已存在")
	ErrConflict      = errors.New("store: 并发冲突")
)

// Tx 表示一次事务内的读写视图。
// 关键约束：Account 返回的是事务内副本，函数返回 nil 才提交，
// 返回错误则整体丢弃，保证结算的原子性（MySQL 实现对应单事务 + 行锁）。
type Tx interface {
	Account(ctx context.Context, id string) (*domain.Account, error)
	// StealExists 判断某个小偷是否已经偷过这一茬，用于防重复结算。
	StealExists(ctx context.Context, thiefID, cycleKey string) (bool, error)
	AddStealRecord(ctx context.Context, rec *domain.StealRecord) error
	// TouchNeighborPair 记录“某玩家上次偷某目标”的时间，供邻居推荐新鲜度因子使用。
	TouchNeighborPair(ctx context.Context, playerID, targetID string, at int64) error
	// CountStealsByVictim 统计某目标从 sinceMs 起被偷成功次数，用于 NPC 农场的每日上限。
	CountStealsByVictim(ctx context.Context, victimID string, sinceMs int64) (int, error)
}

// Store 账号聚合与偷菜流水的持久化接口。
type Store interface {
	// GetOrCreateAccount 按设备号查找或创建账号，initFn 仅在新建时执行且与创建同事务。
	GetOrCreateAccount(ctx context.Context, deviceID, nickname string, initFn func(*domain.Account) error) (*domain.Account, bool, error)
	GetAccount(ctx context.Context, id string) (*domain.Account, error)
	// ListNeighborCandidates 返回通过硬过滤的邻居候选（含可偷价值与新鲜度所需数据）。
	ListNeighborCandidates(ctx context.Context, viewerID string, f domain.NeighborFilter, limit int) ([]domain.NeighborCandidate, error)
	// Update 在单个事务内完成多账号结算。
	Update(ctx context.Context, fn func(tx Tx) error) error
	ListStealsByVictim(ctx context.Context, victimID string, limit int) ([]domain.StealRecord, error)
	ListStealsByThief(ctx context.Context, thiefID string, limit int) ([]domain.StealRecord, error)
	Close() error
}
