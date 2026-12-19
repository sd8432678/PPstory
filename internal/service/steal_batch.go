package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/protocol"
	"github.com/ppstory/server/internal/store"
)

// stealBatchMaxPerVictim 同一农场每日最多被偷的地块数（含所有小偷）。
const stealBatchMaxPerVictim = 3

// StealBatch 一键偷菜：按地块序号升序逐块结算，整批只占用一次冷却。
// 上限 = min(当日剩余次数, 3 - 该农场今日已被偷次数, 可偷候选数)。
// 守夜拦截的块返回 blocked=true 且消耗次数，但不会写流水、不占防守方地块。
func (s *FarmService) StealBatch(ctx context.Context, thiefID, victimID string) (*StealBatchResult, error) {
	if thiefID == victimID {
		return nil, Forbidden("不能偷自己的菜")
	}
	now := s.now()
	nowMs := now.UnixMilli()
	dayStartMs := s.dailyResetStart(now).UnixMilli()

	acquired, err := s.acquireStealSlot(ctx, thiefID)
	if err != nil {
		return nil, err
	}
	if !acquired {
		wait := int((s.opts.StealCooldown + time.Second - 1) / time.Second)
		if wait < 1 {
			wait = 1
		}
		return nil, RateLimited("偷菜太频繁，请 %d 秒后再试", wait)
	}

	used, err := s.store.GetStealAttempts(ctx, thiefID, dayStartMs)
	if err != nil {
		s.releaseStealSlot(ctx, thiefID)
		return nil, err
	}
	remaining := s.opts.DailyAttempts - used
	if remaining <= 0 {
		s.releaseStealSlot(ctx, thiefID)
		e := RateLimited("今日偷菜次数已用完（每日 %d 次），明天再来", s.opts.DailyAttempts)
		e.Data = StealAttemptsErrorData{StealAttempts: s.stealAttemptsView(s.opts.DailyAttempts, now)}
		return nil, e
	}

	// 守夜 buff 在读事务外读取，与单块偷菜口径一致；只影响概率判定。
	var guard *domain.TribeGuard
	if s.stage2 != nil {
		guard, err = s.store.GetTribeGuard(ctx, victimID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			s.releaseStealSlot(ctx, thiefID)
			return nil, err
		}
		if errors.Is(err, store.ErrNotFound) {
			guard = nil
		}
	}

	var (
		results           []StealBatchPlotResult
		records           []domain.StealRecord
		thiefFarm         FarmView
		victimPlots       []OwnerPlotView
		attemptsUsed      int
		attemptsRemaining = remaining
		stolenCount       int
		blockedCount      int
	)
	err = s.store.Update(ctx, func(tx store.Tx) error {
		thief, err := tx.Account(ctx, thiefID)
		if err != nil {
			return mapStoreErr(err)
		}
		victim, err := tx.Account(ctx, victimID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return NotFound("农场不存在")
			}
			return err
		}
		// 阶段 2：同部落成员不可互偷（与单块偷菜一致，整批失败不扣任何资源）。
		if s.stage2 != nil && !s.stage2.Integration.Steal.SameTribeStealable &&
			thief.TribeID != 0 && thief.TribeID == victim.TribeID {
			return TribeError(protocol.CodeTribeSameTribeSteal, "同部落成员之间不可偷菜")
		}
		stolenToday, err := tx.CountStealsByVictim(ctx, victimID, dayStartMs)
		if err != nil {
			return err
		}
		// NPC 农场仍遵守每日被偷上限，避免被无限刷。
		if victim.IsNPC && stolenToday >= s.opts.Neighbors.DailyStolenMax {
			return Conflict("这个农场今天已经被偷满了，明天再来")
		}

		candidates := make([]int, 0, len(victim.Plots))
		for i := range victim.Plots {
			plot := &victim.Plots[i]
			if effectiveState(*plot, nowMs) != domain.PlotStateRipe {
				continue
			}
			if plot.YieldTotal-plot.StolenQty <= 0 {
				continue
			}
			cycle := domain.CycleKey(victimID, i, plot.PlantedAt)
			exists, err := tx.StealExists(ctx, thiefID, cycle)
			if err != nil {
				return err
			}
			if exists {
				continue
			}
			candidates = append(candidates, i)
		}

		limit := remaining
		if room := stealBatchMaxPerVictim - stolenToday; room < limit {
			limit = room
		}
		if len(candidates) < limit {
			limit = len(candidates)
		}
		if limit <= 0 {
			if stolenToday >= stealBatchMaxPerVictim {
				return Conflict("这个农场今天已经被偷满了，明天再来")
			}
			return Conflict("没有可以偷的地块，明天再来")
		}

		results = make([]StealBatchPlotResult, 0, limit)
		for _, idx := range candidates[:limit] {
			rem, ok, err := tx.ConsumeStealAttempt(ctx, thiefID, dayStartMs, s.opts.DailyAttempts, nowMs)
			if err != nil {
				return err
			}
			if !ok {
				break
			}
			attemptsUsed++
			attemptsRemaining = rem

			res := StealBatchPlotResult{PlotIndex: idx}
			// 守夜：每块独立判定，被拦也计次，但不结算、不写流水。
			if guard != nil && guard.ExpiresAt > nowMs {
				chance := s.stage2.Aid.Guard.StealBlockChance
				if chance > 0 && s.randFloat() < chance {
					res.Blocked = true
					results = append(results, res)
					blockedCount++
					continue
				}
			}

			plot := &victim.Plots[idx]
			def, ok := s.catalog.Crop(plot.CropID)
			if !ok {
				return Internal(fmt.Errorf("作物配置缺失: %s", plot.CropID))
			}
			qty := s.opts.StealPerVisit
			if remainYield := plot.YieldTotal - plot.StolenQty; qty > remainYield {
				qty = remainYield
			}
			if qty < 1 {
				qty = 1
			}
			plot.StolenQty += qty
			plot.StealCount++
			thief.Inventory[def.YieldItemID] += int64(qty)
			rec := domain.StealRecord{
				ID:             idgen.New("stl"),
				ThiefID:        thiefID,
				ThiefNickname:  thief.Nickname,
				VictimID:       victimID,
				VictimNickname: victim.Nickname,
				PlotIndex:      idx,
				CropID:         def.ID,
				Qty:            qty,
				CycleKey:       domain.CycleKey(victimID, idx, plot.PlantedAt),
				CreatedAt:      nowMs,
			}
			if err := tx.AddStealRecord(ctx, &rec); err != nil {
				if errors.Is(err, store.ErrConflict) {
					return Conflict("这块地你已经偷过了")
				}
				return err
			}
			if err := tx.TouchNeighborPair(ctx, thiefID, victimID, nowMs); err != nil {
				return err
			}
			// 阶段 3 引导埋点：每成功一块累计一次；步骤配置可后续补。
			s.quest.Advance(thief, QuestEvent{Type: "steal", Qty: 1})
			res.OK = true
			res.Qty = qty
			res.ItemID = def.YieldItemID
			results = append(results, res)
			records = append(records, rec)
			stolenCount++
		}
		thiefFarm = *s.buildFarm(thief, nowMs)
		victimPlots = s.buildOwnerPlots(victim, nowMs)
		return nil
	})
	if err != nil {
		// 整体校验失败才退还冷却；成功（含全部被拦）保留，表示次数已消耗。
		s.releaseStealSlot(ctx, thiefID)
		return nil, err
	}

	out := &StealBatchResult{
		Results: results,
		Summary: StealBatchSummary{
			Stolen: stolenCount, Blocked: blockedCount,
			AttemptsUsed: attemptsUsed, RemainingAttempts: attemptsRemaining,
			DailyLimit: s.opts.DailyAttempts,
		},
		StealAttempts: s.stealAttemptsView(s.opts.DailyAttempts-attemptsRemaining, now),
		Player:        thiefFarm.Player,
		Inventory:     thiefFarm.Inventory,
	}
	if stolenCount > 0 {
		s.bus.Publish(thiefID, EventAccountUpdated, AccountUpdatedData{Player: thiefFarm.Player, Inventory: thiefFarm.Inventory})
		s.bus.Publish(victimID, EventFarmUpdated, FarmUpdatedData{Reason: "steal", Plots: victimPlots})
		for _, rec := range records {
			s.bus.Publish(victimID, EventStealReceived, StealReceivedData{
				Record: toStealRecordView(rec, s.catalog), Plots: victimPlots,
			})
		}
	}
	return out, nil
}
