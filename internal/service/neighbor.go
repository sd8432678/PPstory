package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/ppstory/server/internal/cache"
	"github.com/ppstory/server/internal/domain"
)

// neighborCacheKey 邻居推荐结果缓存键：按账号 + 所属部落缓存。
// 部落 ID 参与键名，加入/退出/踢人/解散后旧键自然失效。
func neighborCacheKey(accountID string, tribeID int64) string {
	return fmt.Sprintf("neighbors:list:%d:%s", tribeID, accountID)
}

// invalidateNeighborCache 删除受影响账号的邻居缓存。失败按“宁可多推同部落也不报错”兜底，
// 缓存到期后会自愈，不影响任何结算。
func invalidateNeighborCache(ctx context.Context, kv cache.KVStore, accountIDs []string, tribeIDs ...int64) {
	if kv == nil {
		return
	}
	for _, accountID := range accountIDs {
		for _, tribeID := range tribeIDs {
			_ = kv.DeleteValue(ctx, neighborCacheKey(accountID, tribeID))
		}
		// 未加入部落时的缓存键也要清，避免退出后仍命中旧的同部落过滤结果。
		_ = kv.DeleteValue(ctx, neighborCacheKey(accountID, 0))
	}
}

// NeighborFallbackTier 候选不足时的逐级放宽（与 social.neighbors.fallbackTiers 对应）。
type NeighborFallbackTier struct {
	Tier  int
	Relax string
}

// NeighborOptions 邻居推荐参数（策划 0.5.2 social.neighbors）。
type NeighborOptions struct {
	Location               *time.Location
	MinAccountAgeSeconds   int64
	LastLoginWithinSeconds int64
	DailyStolenMax         int
	ExcludeDailyStolenMax  bool
	ValueWeight            float64
	LevelGapWeight         float64
	ActivityWeight         float64
	FreshWeight            float64
	ValueNormalizeCoins    float64
	LevelGapNormalizeLevel float64
	Activity24h            float64
	Activity72h            float64
	Activity7d             float64
	ActivityElse           float64
	FreshWindowSeconds     int64
	FreshNotStolen         float64
	FreshElse              float64
	UnripeOnlyPenalty      float64
	ResultCount            int
	ResetHour              int
	ManualRefreshPerDay    int
	FallbackTiers          []NeighborFallbackTier
}

const (
	// relaxedLoginWindowSeconds fallback tier1 把最近登录窗口放宽到 30 天。
	relaxedLoginWindowSeconds = 30 * 24 * 3600
	// neighborQueryLimit 每级单次拉取的候选上限；结果只需要 ResultCount 个，多取一些用于打分排序。
	neighborQueryLimit = 200
)

func (o NeighborOptions) withDefaults() NeighborOptions {
	if o.Location == nil {
		o.Location = time.FixedZone("CST", 8*3600)
	}
	if o.ResultCount <= 0 {
		o.ResultCount = 20
	}
	if o.ValueNormalizeCoins <= 0 {
		o.ValueNormalizeCoins = 4000
	}
	if o.LevelGapNormalizeLevel <= 0 {
		o.LevelGapNormalizeLevel = 10
	}
	if o.FreshWindowSeconds <= 0 {
		o.FreshWindowSeconds = 7 * 24 * 3600
	}
	if o.DailyStolenMax <= 0 {
		o.DailyStolenMax = 3
	}
	if o.ResetHour < 0 || o.ResetHour > 23 {
		o.ResetHour = 4
	}
	return o
}

// Neighbors 返回四因子加权后的邻居推荐（带缓存）。
// 缓存有效期到下一个每日重置点（resetHour）；手动刷新会覆盖缓存。
func (s *FarmService) Neighbors(ctx context.Context, accountID string) ([]NeighborView, error) {
	viewer, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if s.kv != nil {
		if raw, err := s.kv.GetValue(ctx, neighborCacheKey(accountID, viewer.TribeID)); err == nil {
			var cached []NeighborView
			if json.Unmarshal(raw, &cached) == nil {
				return cached, nil
			}
		}
	}
	views, err := s.neighborsUncached(ctx, viewer)
	if err != nil {
		return nil, err
	}
	s.cacheNeighbors(ctx, accountID, viewer.TribeID, views)
	return views, nil
}

// cacheNeighbors 写入邻居推荐结果，TTL 对齐下一个每日重置点。
func (s *FarmService) cacheNeighbors(ctx context.Context, accountID string, tribeID int64, views []NeighborView) {
	if s.kv == nil {
		return
	}
	now := s.now()
	ttl := s.nextNeighborReset(now).Sub(now)
	if ttl <= 0 {
		ttl = time.Second
	}
	raw, err := json.Marshal(views)
	if err != nil {
		return
	}
	_ = s.kv.SetValue(ctx, neighborCacheKey(accountID, tribeID), raw, ttl)
}

// neighborsUncached 实时计算推荐结果。
// 候选不足 ResultCount 时按 fallbackTiers 逐级放宽；仍不足则返回实际数量，不填假数据。
// 新手保护与休战账号在任何一级都不放开。
func (s *FarmService) neighborsUncached(ctx context.Context, viewer *domain.Account) ([]NeighborView, error) {
	now := s.now()
	opts := s.opts.Neighbors
	tiers := len(opts.FallbackTiers)
	if tiers == 0 {
		tiers = 4
	}
	var last []NeighborView
	// tier0 基础过滤；tier1..tierN-1 为配置里的逐级放宽；仍不足时按 tierN 返回实际数量。
	for tier := 0; tier < tiers; tier++ {
		filter := s.neighborFilter(tier, now, viewer)
		cands, err := s.store.ListNeighborCandidates(ctx, viewer.ID, filter, neighborQueryLimit)
		if err != nil {
			return nil, err
		}
		views := s.scoreNeighbors(viewer, cands, tier, now)
		if len(views) >= opts.ResultCount {
			return views[:opts.ResultCount], nil
		}
		last = views
	}
	// tier4（return_actual_count）：不填假数据，标记为已用尽 fallback。
	for i := range last {
		last[i].Tier = tiers
	}
	return last, nil
}

// RefreshNeighbors 手动刷新：消耗当日配额后重新计算（按当前田地状态实时重算）。
func (s *FarmService) RefreshNeighbors(ctx context.Context, accountID string) ([]NeighborView, error) {
	opts := s.opts.Neighbors
	if opts.ManualRefreshPerDay <= 0 {
		return nil, Forbidden("今日没有手动刷新机会")
	}
	viewer, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	now := s.now()
	reset := s.nextNeighborReset(now)
	ttl := reset.Sub(now)
	if ttl <= 0 {
		ttl = time.Second
	}
	acquired := 0
	if s.cooldown != nil {
		for i := 1; i <= opts.ManualRefreshPerDay; i++ {
			ok, err := s.cooldown.Acquire(ctx, fmt.Sprintf("neighbors:refresh:%s:%d", accountID, i), ttl)
			if err != nil {
				return nil, fmt.Errorf("手动刷新配额检查失败: %w", err)
			}
			if ok {
				acquired = i
				break
			}
		}
		if acquired == 0 {
			return nil, RateLimited("今日手动刷新次数已用完，%s 重置", reset.Format("2006-01-02 15:04"))
		}
	}
	views, err := s.neighborsUncached(ctx, viewer)
	if err != nil {
		if acquired > 0 && s.cooldown != nil {
			_ = s.cooldown.ReleaseCooldown(ctx, fmt.Sprintf("neighbors:refresh:%s:%d", accountID, acquired))
		}
		return nil, err
	}
	// 手动刷新结果覆盖缓存，其他实例随后读到的是新列表。
	s.cacheNeighbors(ctx, accountID, viewer.TribeID, views)
	return views, nil
}

// nextNeighborReset 返回下一个每日重置点（默认 04:00，按配置时区）。
func (s *FarmService) nextNeighborReset(now time.Time) time.Time {
	opts := s.opts.Neighbors
	t := now.In(opts.Location)
	reset := time.Date(t.Year(), t.Month(), t.Day(), opts.ResetHour, 0, 0, 0, opts.Location)
	if !reset.After(t) {
		reset = reset.AddDate(0, 0, 1)
	}
	return reset
}

// neighborDayStart 返回当前“游戏日”的起点（最近一个重置点），用于统计当日被偷次数。
func (s *FarmService) neighborDayStart(now time.Time) time.Time {
	return s.nextNeighborReset(now).AddDate(0, 0, -1)
}

// neighborFilter 按 fallback 级别生成硬过滤条件。
// tier0 基础；tier1 放宽最近登录；tier2 放开“当日被偷满”；tier3 只影响打分（不放开新手保护/休战）。
func (s *FarmService) neighborFilter(tier int, now time.Time, viewer *domain.Account) domain.NeighborFilter {
	opts := s.opts.Neighbors
	f := domain.NeighborFilter{
		MinAccountAgeSeconds:   opts.MinAccountAgeSeconds,
		LastLoginWithinSeconds: opts.LastLoginWithinSeconds,
		ExcludeDailyStolenMax:  opts.ExcludeDailyStolenMax,
		DailyStolenMax:         opts.DailyStolenMax,
		DayStartMs:             s.neighborDayStart(now).UnixMilli(),
		NowMs:                  now.UnixMilli(),
	}
	// 阶段 2：按 integration.steal.neighborsExcludeSameTribe 排除同部落候选。
	if s.stage2 != nil && s.stage2.Integration.Steal.NeighborsExcludeSameTribe && viewer.TribeID != 0 {
		f.ExcludeTribeID = viewer.TribeID
	}
	if tier >= 1 {
		f.LastLoginWithinSeconds = relaxedLoginWindowSeconds
	}
	if tier >= 2 {
		f.ExcludeDailyStolenMax = false
	}
	return f
}

// scoreNeighbors 计算四因子加权得分并排序：
// score = 0.40×价值 + 0.30×等级接近 + 0.20×活跃度 + 0.10×新鲜度；同分先比等级差再比账号 ID。
// tier>=3 时不再对“只有未成熟作物”的候选打折。
func (s *FarmService) scoreNeighbors(viewer *domain.Account, cands []domain.NeighborCandidate, tier int, now time.Time) []NeighborView {
	opts := s.opts.Neighbors
	nowMs := now.UnixMilli()
	views := make([]NeighborView, 0, len(cands))
	for _, c := range cands {
		value := int64(0)
		for cropID, qty := range c.StealableQty {
			if def, ok := s.catalog.Crop(cropID); ok && def.SellPrice > 0 {
				value += int64(qty) * def.SellPrice
			}
		}
		valueFactor := math.Min(1, float64(value)/opts.ValueNormalizeCoins)
		gap := c.Level - viewer.Level
		if gap < 0 {
			gap = -gap
		}
		levelFactor := 1 - math.Min(1, float64(gap)/opts.LevelGapNormalizeLevel)
		activity := s.activityScore(c.LastLoginAt, now)
		fresh := opts.FreshNotStolen
		if c.LastStolenAt > 0 && nowMs-c.LastStolenAt < opts.FreshWindowSeconds*1000 {
			fresh = opts.FreshElse
		}
		score := opts.ValueWeight*valueFactor + opts.LevelGapWeight*levelFactor +
			opts.ActivityWeight*activity + opts.FreshWeight*fresh
		if value == 0 && tier < 3 {
			// 只有未成熟作物（没有可偷价值）：按策划口径打折，避免占满推荐位。
			score *= 1 - opts.UnripeOnlyPenalty
		}
		views = append(views, NeighborView{
			ID:                  c.ID,
			Nickname:            c.Nickname,
			Level:               c.Level,
			PlotCount:           c.PlotCount,
			StealableValueCoins: value,
			LevelGap:            gap,
			Score:               math.Round(score*10000) / 10000,
			Tier:                tier,
			LastLoginAt:         c.LastLoginAt,
			NPC:                 c.IsNPC,
		})
	}
	sort.SliceStable(views, func(i, j int) bool {
		// 真实玩家永远排在 NPC 之前；NPC 只在真实候选不足时补足。
		if views[i].NPC != views[j].NPC {
			return !views[i].NPC
		}
		if diff := views[i].Score - views[j].Score; diff > 1e-9 || diff < -1e-9 {
			return diff > 0
		}
		if views[i].LevelGap != views[j].LevelGap {
			return views[i].LevelGap < views[j].LevelGap
		}
		return views[i].ID < views[j].ID
	})
	return views
}

// activityScore 按最近登录距今天数分段评分（服务端权威的 last_login_at）。
func (s *FarmService) activityScore(lastLoginAt int64, now time.Time) float64 {
	opts := s.opts.Neighbors
	if lastLoginAt <= 0 {
		return opts.ActivityElse
	}
	age := now.Unix() - lastLoginAt
	switch {
	case age <= 24*3600:
		return opts.Activity24h
	case age <= 72*3600:
		return opts.Activity72h
	case age <= 7*24*3600:
		return opts.Activity7d
	default:
		return opts.ActivityElse
	}
}
