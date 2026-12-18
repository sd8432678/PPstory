package service

import (
	"context"
	"testing"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/protocol"
	"github.com/ppstory/server/internal/store"
)

// setupNeighbors 构造邻居推荐用的候选池，覆盖硬过滤、四因子打分与 fallback。
func setupNeighbors(t *testing.T) (*testEnv, *domain.Account, map[string]string) {
	t.Helper()
	env := newTestEnv(t)
	env.farm.opts.Neighbors = NeighborOptions{
		Location:               time.UTC,
		MinAccountAgeSeconds:   48 * 3600,
		LastLoginWithinSeconds: 7 * 24 * 3600,
		DailyStolenMax:         3,
		ExcludeDailyStolenMax:  true,
		ValueWeight:            0.40, LevelGapWeight: 0.30, ActivityWeight: 0.20, FreshWeight: 0.10,
		ValueNormalizeCoins: 4000, LevelGapNormalizeLevel: 10,
		Activity24h: 1.0, Activity72h: 0.6, Activity7d: 0.2, ActivityElse: 0,
		FreshWindowSeconds: 7 * 24 * 3600, FreshNotStolen: 1.0, FreshElse: 0,
		UnripeOnlyPenalty: 0.5, ResultCount: 20, ResetHour: 4, ManualRefreshPerDay: 1,
		FallbackTiers: []NeighborFallbackTier{{Tier: 1}, {Tier: 2}, {Tier: 3}, {Tier: 4}},
	}
	ctx := context.Background()
	viewer, _, _, _, _, err := env.auth.Login(ctx, "device-viewer", "Viewer")
	if err != nil {
		t.Fatalf("viewer 登录失败: %v", err)
	}
	nowMs := env.clock.UnixMilli()
	nowSec := env.clock.Unix()

	type candidate struct {
		device  string
		level   int
		age     time.Duration // 账号创建距今
		login   time.Duration // 最近登录距今
		ripeQty int           // 成熟可偷产量，0 表示只有未成熟作物
	}
	list := []candidate{
		{device: "device-bob", level: 2, age: 72 * time.Hour, login: time.Hour, ripeQty: 10},
		{device: "device-carol", level: 8, age: 72 * time.Hour, login: time.Hour},
		{device: "device-dave", level: 1, age: time.Hour, login: time.Minute, ripeQty: 10}, // 新手保护
		{device: "device-erin", level: 1, age: 72 * time.Hour, login: 8 * 24 * time.Hour},  // 7 天未登录
		{device: "device-frank", level: 3, age: 72 * time.Hour, login: time.Hour},           // 当日被偷满
	}
	byDevice := make(map[string]string, len(list))
	for _, c := range list {
		acct, _, _, _, _, err := env.auth.Login(ctx, c.device, c.device)
		if err != nil {
			t.Fatalf("%s 登录失败: %v", c.device, err)
		}
		byDevice[c.device] = acct.ID
		if err := env.store.Update(ctx, func(tx store.Tx) error {
			a, err := tx.Account(ctx, acct.ID)
			if err != nil {
				return err
			}
			a.Level = c.level
			a.CreatedAt = nowMs - c.age.Milliseconds()
			a.LastLoginAt = nowSec - int64(c.login/time.Second)
			if c.ripeQty > 0 {
				a.Plots[0] = domain.Plot{Index: 0, Unlocked: true, State: domain.PlotStateGrowing,
					CropID: "wheat", PlantedAt: nowMs - 60_000, RipeAt: nowMs - 1000, YieldTotal: c.ripeQty}
			} else {
				// 只有未成熟作物：可偷价值为 0，应被打折。
				a.Plots[0] = domain.Plot{Index: 0, Unlocked: true, State: domain.PlotStateGrowing,
					CropID: "wheat", PlantedAt: nowMs, RipeAt: nowMs + 60_000, YieldTotal: 10}
			}
			return nil
		}); err != nil {
			t.Fatalf("准备 %s 数据失败: %v", c.device, err)
		}
	}
	// frank 今天已被偷 3 次（同一目标不同茬，靠 cycle_key 区分）。
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		for i := 0; i < 3; i++ {
			rec := domain.StealRecord{
				ID: "stl-frank-" + string(rune('a'+i)), ThiefID: byDevice["device-bob"],
				VictimID: byDevice["device-frank"], PlotIndex: i, CropID: "wheat", Qty: 1,
				CycleKey: "frank:" + string(rune('a'+i)), CreatedAt: nowMs - int64(i)*1000,
			}
			if err := tx.AddStealRecord(ctx, &rec); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("准备被偷记录失败: %v", err)
	}
	return env, viewer, byDevice
}

// 四因子排序 + 硬过滤 + fallback：新手保护任何一级都不放开。
func TestNeighborsScoringFiltersAndFallback(t *testing.T) {
	env, viewer, byDevice := setupNeighbors(t)
	views, err := env.farm.Neighbors(context.Background(), viewer.ID)
	if err != nil {
		t.Fatalf("邻居推荐失败: %v", err)
	}
	if len(views) == 0 {
		t.Fatal("应至少返回实际候选，不能返回空列表")
	}
	for _, v := range views {
		if v.ID == byDevice["device-dave"] {
			t.Fatal("48 小时内新账号属于新手保护，任何一级都不应放开")
		}
	}
	// bob 等级接近、活跃、有成熟作物，应排第一。
	if views[0].Nickname != "device-bob" {
		t.Fatalf("bob 应排第一，实际 %s（score=%v）", views[0].Nickname, views[0].Score)
	}
	if views[0].StealableValueCoins != 30 {
		t.Fatalf("bob 可偷价值应为 10×3=30，实际 %d", views[0].StealableValueCoins)
	}
	// 基础过滤只有 bob/carol，不足 20 后逐级放宽，最终 tier=4 表示返回实际数量。
	if views[0].Tier != 4 {
		t.Fatalf("候选不足时应标记为 tier4（返回实际数量），实际 %d", views[0].Tier)
	}
	if len(views) != 4 {
		t.Fatalf("应返回 4 个实际候选（不含新手保护账号），实际 %d", len(views))
	}
}

// 手动刷新：每日 1 次，跨实例共享配额（Redis 实现），用尽后返回 429。
func TestNeighborsManualRefreshQuota(t *testing.T) {
	env, viewer, _ := setupNeighbors(t)
	ctx := context.Background()
	if _, err := env.farm.RefreshNeighbors(ctx, viewer.ID); err != nil {
		t.Fatalf("首次手动刷新应成功: %v", err)
	}
	_, err := env.farm.RefreshNeighbors(ctx, viewer.ID)
	requireCode(t, err, protocol.CodeRateLimited)
}
