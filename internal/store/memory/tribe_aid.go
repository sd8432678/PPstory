package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/store"
)

func aidPlotState(p domain.Plot, nowMs int64) string {
	if !p.Unlocked || p.CropID == "" || p.State == domain.PlotStateEmpty {
		return domain.PlotStateEmpty
	}
	if p.RipeAt > 0 && nowMs >= p.RipeAt {
		return domain.PlotStateRipe
	}
	return domain.PlotStateGrowing
}

func (s *Store) aidLogExists(targetID, action string, plotIndex int, dayStart int64) bool {
	for _, l := range s.aidLogs {
		if l.TargetID == targetID && l.Action == action && l.PlotIndex == plotIndex && l.DayStartAt == dayStart {
			return true
		}
	}
	return false
}

// SettleTribeAid 内存实现，语义与 MySQL 单事务实现一致。
func (s *Store) SettleTribeAid(ctx context.Context, req domain.TribeAidSettleRequest) (*domain.TribeAidSettleResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	helper, ok := s.accounts[req.HelperID]
	if !ok {
		return nil, store.ErrNotFound
	}
	victim, ok := s.accounts[req.TargetID]
	if !ok {
		return nil, store.ErrNotFound
	}
	if req.Action != "guard" && (req.PlotIndex < 0 || req.PlotIndex >= len(victim.Plots)) {
		return nil, store.ErrTribeAidPlotState
	}

	nowMs := req.NowMs
	key := aidKey(req.TribeID, req.HelperID, req.DayStartAt)
	daily, exists := s.aidDaily[key]
	if !exists {
		daily = &domain.TribeAidDaily{TribeID: req.TribeID, AccountID: req.HelperID, DayStartAt: req.DayStartAt}
	}
	used := map[string]int{"harvest": daily.HarvestUsed, "water": daily.WaterUsed, "guard": daily.GuardUsed}[req.Action]
	col := ""
	switch req.Action {
	case "harvest":
		col = "harvest"
	case "water":
		col = "water"
	case "guard":
		col = "guard"
	default:
		return nil, fmt.Errorf("memory: 未知互助类型 %s", req.Action)
	}
	if used >= req.Limit {
		return nil, store.ErrConflict
	}

	grant := 0
	if req.XP > 0 && daily.XPUsed < req.XPCap {
		grant = req.XP
		if daily.XPUsed+grant > req.XPCap {
			grant = req.XPCap - daily.XPUsed
		}
	}

	res := &domain.TribeAidSettleResult{}
	var (
		itemID string
		qty    int64
		plot   *domain.Plot
	)
	switch req.Action {
	case "harvest":
		p := &victim.Plots[req.PlotIndex]
		if aidPlotState(*p, nowMs) != domain.PlotStateRipe {
			return nil, store.ErrTribeAidPlotState
		}
		remaining := p.YieldTotal - p.StolenQty
		if remaining <= 0 {
			return nil, store.ErrTribeAidPlotState
		}
		qty = int64(math.Floor(float64(remaining) * req.RewardRate))
		if qty < req.RewardMinQty {
			qty = req.RewardMinQty
		}
		if s.aidLogExists(req.TargetID, "harvest", req.PlotIndex, req.DayStartAt) {
			return nil, store.ErrTribeAidDone
		}
		itemID = req.YieldItemIDs[p.CropID]
		if itemID == "" {
			itemID = p.CropID
		}
		res.RewardItemID = itemID
		res.RewardQty = qty

	case "water":
		p := &victim.Plots[req.PlotIndex]
		if aidPlotState(*p, nowMs) != domain.PlotStateGrowing {
			return nil, store.ErrTribeAidPlotState
		}
		if s.aidLogExists(req.TargetID, "water", req.PlotIndex, req.DayStartAt) {
			return nil, store.ErrTribeAidDone
		}
		remainSec := int64(math.Ceil(float64(p.RipeAt-nowMs) / 1000))
		if remainSec < 1 {
			remainSec = 1
		}
		reduction := int64(math.Floor(float64(remainSec) * req.WaterRate))
		if reduction < 1 {
			reduction = 1
		}
		newRemain := remainSec - reduction
		if newRemain < 1 {
			newRemain = 1
		}
		p.RipeAt = nowMs + newRemain*1000
		plot = p
		res.TimeReductionSec = reduction
		res.NewRemainSeconds = newRemain

	case "guard":
		expiresAt := nowMs + req.GuardDurationSeconds*1000
		if g, ok := s.guards[req.TargetID]; ok && g.ExpiresAt > nowMs {
			res.GuardRefreshed = true
		}
		g := &domain.TribeGuard{
			TargetID: req.TargetID, TribeID: req.TribeID, HelperID: req.HelperID,
			ExpiresAt: expiresAt, UpdatedAt: nowMs,
		}
		s.guards[req.TargetID] = g
		res.Guard = &domain.TribeGuard{TargetID: g.TargetID, TribeID: g.TribeID, HelperID: g.HelperID, ExpiresAt: g.ExpiresAt, UpdatedAt: g.UpdatedAt}
	}

	// 全部校验通过后才落盘，保证失败路径不产生副作用。
	if !exists {
		s.aidDaily[key] = daily
	}
	switch col {
	case "harvest":
		daily.HarvestUsed++
	case "water":
		daily.WaterUsed++
	case "guard":
		daily.GuardUsed++
	}
	daily.XPUsed += grant
	helper.Exp += int64(grant)
	if req.Action == "harvest" {
		helper.Inventory[itemID] += qty
		s.aidLogs = append(s.aidLogs, domain.TribeAidLog{
			ID: idgen.New("aid"), TribeID: req.TribeID, HelperID: req.HelperID, TargetID: req.TargetID,
			Action: req.Action, PlotIndex: req.PlotIndex, DayStartAt: req.DayStartAt,
			Payload: fmt.Sprintf(`{"crop_id":%q,"qty":%d}`, victim.Plots[req.PlotIndex].CropID, qty), CreatedAt: nowMs,
		})
	}
	if req.Action == "water" && plot != nil {
		s.aidLogs = append(s.aidLogs, domain.TribeAidLog{
			ID: idgen.New("aid"), TribeID: req.TribeID, HelperID: req.HelperID, TargetID: req.TargetID,
			Action: req.Action, PlotIndex: req.PlotIndex, DayStartAt: req.DayStartAt,
			Payload: fmt.Sprintf(`{"crop_id":%q,"reduction_seconds":%d}`, plot.CropID, res.TimeReductionSec), CreatedAt: nowMs,
		})
	}
	if t, ok := s.tribes[req.TribeID]; ok && req.TP > 0 {
		t.ContributionPoints += req.TP
	}
	if t, ok := s.tribes[req.TribeID]; ok {
		res.TPTotal = t.ContributionPoints
	}
	d := *daily
	res.Daily = d
	res.XPGranted = grant
	return res, nil
}

func (s *Store) GetTribeGuard(ctx context.Context, targetID string) (*domain.TribeGuard, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	g, ok := s.guards[targetID]
	if !ok {
		return nil, store.ErrNotFound
	}
	c := *g
	return &c, nil
}

func (s *Store) ListTribeGuards(ctx context.Context, tribeID int64) ([]domain.TribeGuard, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.TribeGuard, 0)
	for _, g := range s.guards {
		if g.TribeID == tribeID {
			out = append(out, *g)
		}
	}
	return out, nil
}

func (s *Store) ListTribeAidLogs(ctx context.Context, tribeID int64, dayStartAt int64) ([]domain.TribeAidLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.TribeAidLog, 0)
	for _, l := range s.aidLogs {
		if l.TribeID == tribeID && l.DayStartAt == dayStartAt {
			out = append(out, l)
		}
	}
	return out, nil
}

func (s *Store) ListTribeAidRecords(ctx context.Context, targetID string, limit int) ([]domain.TribeAidRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.TribeAidRecord, 0)
	for _, l := range s.aidLogs {
		if l.TargetID != targetID || (l.Action != "harvest" && l.Action != "water") {
			continue
		}
		r := domain.TribeAidRecord{
			ID: l.ID, Action: l.Action, HelperID: l.HelperID, PlotIndex: l.PlotIndex, CreatedAt: l.CreatedAt,
		}
		if a, ok := s.accounts[l.HelperID]; ok {
			r.HelperName = a.Nickname
		}
		var p struct {
			CropID string `json:"crop_id"`
			Qty    int64  `json:"qty"`
		}
		_ = json.Unmarshal([]byte(l.Payload), &p)
		r.CropID, r.Qty = p.CropID, p.Qty
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt == out[j].CreatedAt {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt > out[j].CreatedAt
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
