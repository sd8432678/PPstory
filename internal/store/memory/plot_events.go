package memory

import (
	"context"
	"sort"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/store"
)

// CreatePlotEvent 写入生长事件。任唯一键（茬 / 每日）冲突返回 store.ErrAlreadyExists。
func (s *Store) CreatePlotEvent(ctx context.Context, ev *domain.PlotEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, cur := range s.plotEvents {
		if cur.AccountID != ev.AccountID {
			continue
		}
		if cur.PlotIndex != ev.PlotIndex {
			continue
		}
		if cur.CycleKey == ev.CycleKey || cur.SpawnDayStartAt == ev.SpawnDayStartAt {
			return store.ErrAlreadyExists
		}
	}
	s.plotEvents = append(s.plotEvents, *ev)
	return nil
}

// GetPlotEvent 按茬读取生长事件。
func (s *Store) GetPlotEvent(ctx context.Context, accountID string, plotIndex int, cycleKey string) (*domain.PlotEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.plotEvents {
		ev := s.plotEvents[i]
		if ev.AccountID == accountID && ev.PlotIndex == plotIndex && ev.CycleKey == cycleKey {
			return &ev, nil
		}
	}
	return nil, store.ErrNotFound
}

// ListPlotEvents 批量读取若干茬的事件，按地块序号升序返回。
func (s *Store) ListPlotEvents(ctx context.Context, accountID string, cycleKeys []string) ([]domain.PlotEvent, error) {
	out := make([]domain.PlotEvent, 0, len(cycleKeys))
	if len(cycleKeys) == 0 {
		return out, nil
	}
	index := make(map[string]struct{}, len(cycleKeys))
	for _, key := range cycleKeys {
		index[key] = struct{}{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ev := range s.plotEvents {
		if ev.AccountID != accountID {
			continue
		}
		if _, ok := index[ev.CycleKey]; ok {
			out = append(out, ev)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PlotIndex < out[j].PlotIndex })
	return out, nil
}

// ResolvePlotEvent 标记事件已处理；已处理时返回 already=true，语义与 MySQL 的 RowsAffected=0 一致。
func (s *Store) ResolvePlotEvent(ctx context.Context, accountID string, plotIndex int, cycleKey, resolvedBy string, nowMs int64) (*domain.PlotEvent, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.plotEvents {
		ev := &s.plotEvents[i]
		if ev.AccountID != accountID || ev.PlotIndex != plotIndex || ev.CycleKey != cycleKey {
			continue
		}
		if ev.Resolved {
			out := *ev
			return &out, true, nil
		}
		ev.Resolved = true
		ev.ResolvedBy = resolvedBy
		ev.ResolvedAt = nowMs
		out := *ev
		return &out, false, nil
	}
	return nil, false, store.ErrNotFound
}

// CountPlotEvents 统计某账号某游戏日已生成的事件数。
func (s *Store) CountPlotEvents(ctx context.Context, accountID string, dayStartAt int64) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, ev := range s.plotEvents {
		if ev.AccountID == accountID && ev.SpawnDayStartAt == dayStartAt {
			n++
		}
	}
	return n, nil
}
