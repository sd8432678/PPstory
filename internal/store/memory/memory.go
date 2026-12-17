// Package memory 提供进程内仓储实现，用于本地联调与单元测试。
// 语义与 MySQL 实现保持一致：Update 内的所有账号变更要么全部提交，要么全部丢弃。
package memory

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/store"
)

// Store 内存仓储。
type Store struct {
	mu         sync.RWMutex
	accounts   map[string]*domain.Account
	byDevice   map[string]string
	steals     []domain.StealRecord
	stealIndex map[string]struct{} // thiefID + "|" + cycleKey
}

// New 创建内存仓储。
func New() *Store {
	return &Store{
		accounts:   make(map[string]*domain.Account),
		byDevice:   make(map[string]string),
		stealIndex: make(map[string]struct{}),
	}
}

// GetOrCreateAccount 按设备号查找或创建账号。
func (s *Store) GetOrCreateAccount(ctx context.Context, deviceID, nickname string, initFn func(*domain.Account) error) (*domain.Account, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.byDevice[deviceID]; ok {
		return domain.CloneAccount(s.accounts[id]), false, nil
	}
	now := time.Now().UnixMilli()
	acct := &domain.Account{
		ID:        idgen.New("acc"),
		DeviceID:  deviceID,
		Nickname:  nickname,
		Level:     1,
		Inventory: make(map[string]int64),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := initFn(acct); err != nil {
		return nil, false, err
	}
	s.accounts[acct.ID] = domain.CloneAccount(acct)
	s.byDevice[deviceID] = acct.ID
	return domain.CloneAccount(acct), true, nil
}

// GetAccount 返回账号副本。
func (s *Store) GetAccount(ctx context.Context, id string) (*domain.Account, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	acct, ok := s.accounts[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	return domain.CloneAccount(acct), nil
}

// ListAccounts 按注册时间倒序返回账号摘要。
func (s *Store) ListAccounts(ctx context.Context, excludeID string, limit int) ([]domain.PlayerSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]*domain.Account, 0, len(s.accounts))
	for _, a := range s.accounts {
		if a.ID == excludeID {
			continue
		}
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt > list[j].CreatedAt })
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	out := make([]domain.PlayerSummary, 0, len(list))
	for _, a := range list {
		out = append(out, domain.PlayerSummary{ID: a.ID, Nickname: a.Nickname, Level: a.Level, PlotCount: a.PlotCount})
	}
	return out, nil
}

// Update 在全局锁内执行事务函数，成功才写回。
func (s *Store) Update(ctx context.Context, fn func(tx store.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx := &txn{
		store:    s,
		accounts: make(map[string]*domain.Account, 2),
	}
	if err := fn(tx); err != nil {
		return err
	}
	for _, id := range tx.order {
		s.accounts[id] = tx.accounts[id]
	}
	for _, rec := range tx.records {
		r := rec
		s.steals = append(s.steals, r)
		s.stealIndex[stealKey(r.ThiefID, r.CycleKey)] = struct{}{}
	}
	return nil
}

// ListStealsByVictim 查询“谁偷了我”。
func (s *Store) ListStealsByVictim(ctx context.Context, victimID string, limit int) ([]domain.StealRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.StealRecord, 0, limit)
	for i := len(s.steals) - 1; i >= 0 && (limit <= 0 || len(out) < limit); i-- {
		if s.steals[i].VictimID == victimID {
			out = append(out, s.steals[i])
		}
	}
	return out, nil
}

// ListStealsByThief 查询“我偷了谁”。
func (s *Store) ListStealsByThief(ctx context.Context, thiefID string, limit int) ([]domain.StealRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.StealRecord, 0, limit)
	for i := len(s.steals) - 1; i >= 0 && (limit <= 0 || len(out) < limit); i-- {
		if s.steals[i].ThiefID == thiefID {
			out = append(out, s.steals[i])
		}
	}
	return out, nil
}

// Close 内存实现无需释放资源。
func (s *Store) Close() error { return nil }

type txn struct {
	store    *Store
	accounts map[string]*domain.Account
	order    []string
	records  []domain.StealRecord
}

func (t *txn) Account(ctx context.Context, id string) (*domain.Account, error) {
	if a, ok := t.accounts[id]; ok {
		return a, nil
	}
	src, ok := t.store.accounts[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	c := domain.CloneAccount(src)
	t.accounts[id] = c
	t.order = append(t.order, id)
	return c, nil
}

func (t *txn) StealExists(ctx context.Context, thiefID, cycleKey string) (bool, error) {
	if _, ok := t.store.stealIndex[stealKey(thiefID, cycleKey)]; ok {
		return true, nil
	}
	for _, r := range t.records {
		if r.ThiefID == thiefID && r.CycleKey == cycleKey {
			return true, nil
		}
	}
	return false, nil
}

func (t *txn) AddStealRecord(ctx context.Context, rec *domain.StealRecord) error {
	for _, r := range t.records {
		if r.ThiefID == rec.ThiefID && r.CycleKey == rec.CycleKey {
			return store.ErrConflict
		}
	}
	t.records = append(t.records, *rec)
	return nil
}

func stealKey(thiefID, cycleKey string) string {
	return thiefID + "|" + cycleKey
}
