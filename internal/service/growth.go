package service

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/stage3"
	"github.com/ppstory/server/internal/store"
)

// growthConfig 返回生效的生长事件配置；nil 表示未开启。
func (s *FarmService) growthConfig() *stage3.GrowthEvents {
	if s.opts.Growth == nil || !s.opts.Growth.Enabled {
		return nil
	}
	return s.opts.Growth
}

// ensurePlotEvents 懒生成某账号的生长事件。调用时机：Snapshot / Visit / Harvest 前，
// 没有后台任务；生成失败按业务错误上抛，避免静默丢失减产依据。
func (s *FarmService) ensurePlotEvents(ctx context.Context, accountID string) error {
	if s.growthConfig() == nil {
		return nil
	}
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	return s.ensurePlotEventsFor(ctx, acct)
}

// ensurePlotEventsFor 用已读取的账号副本生成事件，避免重复读库。
// 规则：只处理生长窗口内的地块；同一茬已有事件则跳过；每账号每个游戏日最多 1 条。
func (s *FarmService) ensurePlotEventsFor(ctx context.Context, acct *domain.Account) error {
	cfg := s.growthConfig()
	if cfg == nil {
		return nil
	}
	now := s.now()
	nowMs := now.UnixMilli()
	dayStartAt := s.dailyResetStart(now).UnixMilli()
	dailyLimit := cfg.MaxPerPlotPerDay
	if dailyLimit <= 0 {
		dailyLimit = 1
	}
	generated, err := s.store.CountPlotEvents(ctx, acct.ID, dayStartAt)
	if err != nil {
		return err
	}
	if generated >= dailyLimit {
		return nil
	}
	for i := range acct.Plots {
		plot := acct.Plots[i]
		if effectiveState(plot, nowMs) != domain.PlotStateGrowing {
			continue
		}
		def, ok := s.catalog.Crop(plot.CropID)
		if !ok || def.GrowSeconds <= 0 || plot.PlantedAt <= 0 {
			continue
		}
		rate := float64(nowMs-plot.PlantedAt) / float64(def.GrowSeconds*1000)
		if rate < cfg.WindowStartRate || rate >= cfg.WindowEndRate {
			continue
		}
		cycle := domain.CycleKey(acct.ID, plot.Index, plot.PlantedAt)
		if _, err := s.store.GetPlotEvent(ctx, acct.ID, plot.Index, cycle); err == nil {
			continue
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		roll, kindRoll := growthEventRoll(acct.ID, plot.Index, plot.PlantedAt)
		if roll >= cfg.Probability(plot.CropID) {
			continue
		}
		ev := &domain.PlotEvent{
			ID:              idgen.New("pev"),
			AccountID:       acct.ID,
			PlotIndex:       plot.Index,
			CycleKey:        cycle,
			Kind:            growthEventKind(cfg, kindRoll),
			SpawnAt:         nowMs,
			DeadlineAt:      plot.RipeAt,
			SpawnDayStartAt: dayStartAt,
		}
		if err := s.store.CreatePlotEvent(ctx, ev); err != nil {
			if errors.Is(err, store.ErrAlreadyExists) {
				// 并发下由 uk_cycle / uk_day 兜底，冲突忽略即可。
				return nil
			}
			return err
		}
		return nil // 每账号每天最多 1 条
	}
	return nil
}

// tutorialEventWindow 第 13 步保底事件的有效期：地块没有在种作物时给 30 分钟窗口。
const tutorialEventWindow = 30 * 60 * 1000

// ensureTutorialEvent 新手链第 13 步（照顾）保底：账号当前待完成的正是该步、且田里没有任何
// 待处理事件时，在地块 0 造一条 water 事件，避免玩家无事件可照顾而卡住引导。
// 只造一次（该茬唯一键保证）；不改产量、不改成熟时间，但会计入当天的每日事件上限（uk_day 同键）。
func (s *FarmService) ensureTutorialEvent(ctx context.Context, acct *domain.Account) error {
	cfg := s.growthConfig()
	if cfg == nil {
		return nil
	}
	guaranteedStep := cfg.TutorialGuaranteedStep
	if guaranteedStep <= 0 {
		guaranteedStep = 13
	}
	// QuestStep 是已完成步数（0 基），待完成步骤从 1 开始编号，因此 +1 后与配置比较。
	if acct.QuestStep+1 != guaranteedStep || len(acct.Plots) == 0 {
		return nil
	}
	// 只有该步确实是「照顾」时才保底，避免配置漂移后在别的步骤乱造事件。
	steps := s.quest.Steps()
	if acct.QuestStep >= len(steps) || steps[acct.QuestStep].Type != domain.QuestTypeCare {
		return nil
	}
	pending, err := s.hasPendingPlotEvent(ctx, acct)
	if err != nil {
		return err
	}
	if pending {
		return nil
	}
	now := s.now()
	nowMs := now.UnixMilli()
	plot := acct.Plots[0]
	deadline := nowMs + tutorialEventWindow
	if effectiveState(plot, nowMs) == domain.PlotStateGrowing {
		deadline = plot.RipeAt
	}
	ev := &domain.PlotEvent{
		ID:              idgen.New("pev"),
		AccountID:       acct.ID,
		PlotIndex:       plot.Index,
		CycleKey:        domain.CycleKey(acct.ID, plot.Index, plot.PlantedAt),
		Kind:            domain.PlotEventKindWater,
		SpawnAt:         nowMs,
		DeadlineAt:      deadline,
		SpawnDayStartAt: s.dailyResetStart(now).UnixMilli(),
	}
	if err := s.store.CreatePlotEvent(ctx, ev); err != nil {
		if errors.Is(err, store.ErrAlreadyExists) {
			// 并发/重复调用由唯一键兜底，冲突忽略。
			return nil
		}
		return err
	}
	return nil
}

// hasPendingPlotEvent 判断账号当前各茬是否还有未处理的生长事件。
func (s *FarmService) hasPendingPlotEvent(ctx context.Context, acct *domain.Account) (bool, error) {
	keys := make([]string, 0, len(acct.Plots))
	for _, plot := range acct.Plots {
		keys = append(keys, domain.CycleKey(acct.ID, plot.Index, plot.PlantedAt))
	}
	events, err := s.store.ListPlotEvents(ctx, acct.ID, keys)
	if err != nil {
		return false, err
	}
	for _, ev := range events {
		if !ev.Resolved {
			return true, nil
		}
	}
	return false, nil
}

// growthSeed 用 FNV-1a 派生可复现种子：同一账号 + 地块 + 播种时间恒定。
func growthSeed(accountID string, plotIndex int, plantedAt int64) int64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s:%d:%d", accountID, plotIndex, plantedAt)
	return int64(h.Sum64())
}

// growthEventRoll 返回 (出事件判定, 类型判定) 两个可复现随机数。
func growthEventRoll(accountID string, plotIndex int, plantedAt int64) (roll, kindRoll float64) {
	rng := rand.New(rand.NewSource(growthSeed(accountID, plotIndex, plantedAt)))
	return rng.Float64(), rng.Float64()
}

// growthEventKind 按 typeShare 判定事件类型。
func growthEventKind(cfg *stage3.GrowthEvents, roll float64) string {
	if roll < cfg.TypeShare.Water {
		return domain.PlotEventKindWater
	}
	return domain.PlotEventKindPest
}

// untreatedYield 未处理事件的收获产量：max(1, floor(qty*rate))，qty<=0 保持 0。
func untreatedYield(qty int, rate float64) int {
	if qty <= 0 {
		return qty
	}
	out := int(float64(qty) * rate)
	if out < 1 {
		out = 1
	}
	return out
}

// loadPlotEvents 批量读取账号各地块当前茬的事件，按地块序号索引。
// 未开启生长事件时返回 nil，调用方无需再做判断。
func (s *FarmService) loadPlotEvents(ctx context.Context, acct *domain.Account) (map[int]domain.PlotEvent, error) {
	if s.growthConfig() == nil {
		return nil, nil
	}
	keys := make([]string, 0, len(acct.Plots))
	for _, plot := range acct.Plots {
		// 空地块也要查：引导第 13 步的保底事件就挂在地块 0 的“未种植”茬上（planted_at=0）。
		if !plot.Unlocked {
			continue
		}
		keys = append(keys, domain.CycleKey(acct.ID, plot.Index, plot.PlantedAt))
	}
	events, err := s.store.ListPlotEvents(ctx, acct.ID, keys)
	if err != nil {
		return nil, err
	}
	out := make(map[int]domain.PlotEvent, len(events))
	for _, ev := range events {
		out[ev.PlotIndex] = ev
	}
	return out, nil
}

// plotEventView 返回某个地块的事件视图；该茬没有事件时返回 nil。
func plotEventView(events map[int]domain.PlotEvent, plotIndex int, nowMs int64) *PlotEventView {
	ev, ok := events[plotIndex]
	if !ok {
		return nil
	}
	return &PlotEventView{
		Kind:             ev.Kind,
		DeadlineAt:       ev.DeadlineAt,
		RemainingSeconds: remainSeconds(ev.DeadlineAt, nowMs),
		Resolved:         ev.Resolved,
	}
}

// harvestEventState 返回收获前该茬的待处理事件状态。事件不存在或未开启返回 (cycle, false, nil)。
func (s *FarmService) harvestEventState(ctx context.Context, accountID string, plotIndex int) (string, bool, error) {
	cfg := s.growthConfig()
	if cfg == nil {
		return "", false, nil
	}
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	if err := s.ensurePlotEventsFor(ctx, acct); err != nil {
		return "", false, err
	}
	if plotIndex < 0 || plotIndex >= len(acct.Plots) {
		return "", false, nil
	}
	plot := acct.Plots[plotIndex]
	if plot.PlantedAt <= 0 {
		return "", false, nil
	}
	cycle := domain.CycleKey(accountID, plotIndex, plot.PlantedAt)
	ev, err := s.store.GetPlotEvent(ctx, accountID, plotIndex, cycle)
	if errors.Is(err, store.ErrNotFound) {
		return cycle, false, nil
	}
	if err != nil {
		return "", false, err
	}
	return cycle, !ev.Resolved, nil
}
