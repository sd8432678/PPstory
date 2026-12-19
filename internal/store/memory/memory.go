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
	mu          sync.RWMutex
	accounts    map[string]*domain.Account
	byDevice    map[string]string
	steals      []domain.StealRecord
	stealIndex  map[string]struct{} // thiefID + "|" + cycleKey
	neighborRel map[string]int64    // thiefID + "|" + victimID → last_stolen_at
	plotEvents  []domain.PlotEvent

	tribes        map[int64]*domain.Tribe
	tribeSeq      int64
	members       map[int64]map[string]*domain.TribeMember
	aidDaily      map[string]*domain.TribeAidDaily
	aidLogs       []domain.TribeAidLog
	guards        map[string]*domain.TribeGuard
	dailyLogins   map[string]bool
	stealAttempts map[string]int
	orders        map[string]*domain.TribeOrder
	deliveries    map[string]map[string]*domain.TribeDelivery
	warehouse     map[int64]map[string]int64
	whLogs        []domain.TribeWarehouseLog
	cooldowns     map[string]domain.TribeCooldown
}

// New 创建内存仓储。
func New() *Store {
	return &Store{
		accounts:      make(map[string]*domain.Account),
		byDevice:      make(map[string]string),
		stealIndex:    make(map[string]struct{}),
		neighborRel:   make(map[string]int64),
		plotEvents:    make([]domain.PlotEvent, 0),
		tribes:        make(map[int64]*domain.Tribe),
		members:       make(map[int64]map[string]*domain.TribeMember),
		aidDaily:      make(map[string]*domain.TribeAidDaily),
		guards:        make(map[string]*domain.TribeGuard),
		dailyLogins:   make(map[string]bool),
		stealAttempts: make(map[string]int),
		orders:        make(map[string]*domain.TribeOrder),
		deliveries:    make(map[string]map[string]*domain.TribeDelivery),
		warehouse:     make(map[int64]map[string]int64),
		cooldowns:     make(map[string]domain.TribeCooldown),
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

// ListNeighborCandidates 返回通过硬过滤的邻居候选，语义与 MySQL 实现保持一致。
func (s *Store) ListNeighborCandidates(ctx context.Context, viewerID string, f domain.NeighborFilter, limit int) ([]domain.NeighborCandidate, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.NeighborCandidate, 0, len(s.accounts))
	for _, a := range s.accounts {
		if a.ID == viewerID {
			continue
		}
		if f.ExcludeTribeID != 0 && a.TribeID == f.ExcludeTribeID {
			continue
		}
		if !a.IsNPC && a.CreatedAt > f.NowMs-f.MinAccountAgeSeconds*1000 {
			continue
		}
		if a.LastLoginAt*1000 < f.NowMs-f.LastLoginWithinSeconds*1000 {
			continue
		}
		stolenToday := 0
		for _, r := range s.steals {
			if r.VictimID == a.ID && r.CreatedAt >= f.DayStartMs {
				stolenToday++
			}
		}
		if f.ExcludeDailyStolenMax && stolenToday >= f.DailyStolenMax {
			continue
		}
		c := domain.NeighborCandidate{
			ID: a.ID, Nickname: a.Nickname, Level: a.Level, PlotCount: a.PlotCount, IsNPC: a.IsNPC,
			CreatedAt: a.CreatedAt, LastLoginAt: a.LastLoginAt,
			LastStolenAt: s.neighborRel[neighborKey(viewerID, a.ID)], StolenToday: stolenToday,
			StealableQty: make(map[string]int),
		}
		for _, p := range a.Plots {
			if !p.Unlocked || p.CropID == "" || p.RipeAt <= 0 || p.RipeAt > f.NowMs {
				continue
			}
			if remain := p.YieldTotal - p.StolenQty; remain > 0 {
				c.StealableQty[p.CropID] += remain
			}
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastLoginAt != out[j].LastLoginAt {
			return out[i].LastLoginAt > out[j].LastLoginAt
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func neighborKey(playerID, targetID string) string {
	return playerID + "|" + targetID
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
	for _, p := range tx.pairs {
		s.neighborRel[neighborKey(p.playerID, p.targetID)] = p.at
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
	pairs    []pairTouch
}

type pairTouch struct {
	playerID string
	targetID string
	at       int64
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

func (t *txn) TouchNeighborPair(ctx context.Context, playerID, targetID string, at int64) error {
	t.pairs = append(t.pairs, pairTouch{playerID: playerID, targetID: targetID, at: at})
	return nil
}

func (t *txn) CountStealsByVictim(ctx context.Context, victimID string, sinceMs int64) (int, error) {
	n := 0
	for _, r := range t.store.steals {
		if r.VictimID == victimID && r.CreatedAt >= sinceMs {
			n++
		}
	}
	for _, r := range t.records {
		if r.VictimID == victimID && r.CreatedAt >= sinceMs {
			n++
		}
	}
	return n, nil
}

func stealKey(thiefID, cycleKey string) string {
	return thiefID + "|" + cycleKey
}
