package service

import (
	"context"
	"testing"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/protocol"
	"github.com/ppstory/server/internal/stage3"
)

// growthTestConfig 固定为“必出 water”的配置，避免测试依赖概率。
func growthTestConfig() *stage3.GrowthEvents {
	return &stage3.GrowthEvents{
		Enabled:            true,
		ProbabilityByCrop:  map[string]float64{"wheat": 1},
		TypeShare:          stage3.TypeShare{Water: 1},
		WindowStartRate:    0.3,
		WindowEndRate:      0.7,
		MaxPerPlotPerCycle: 1,
		MaxPerPlotPerDay:   1,
		UntreatedYieldRate: 0.8,
	}
}

// 可复现随机：同一账号+地块+播种时间恒定；不同播种时间能覆盖“出/不出”和两种类型。
func TestGrowthEventRollIsReproducible(t *testing.T) {
	const plantedAt = int64(1_700_000_000_000)
	roll, kindRoll := growthEventRoll("acc-roll", 0, plantedAt)
	againRoll, againKind := growthEventRoll("acc-roll", 0, plantedAt)
	if roll != againRoll || kindRoll != againKind {
		t.Fatalf("同一茬的随机数必须可复现: (%v,%v) vs (%v,%v)", roll, kindRoll, againRoll, againKind)
	}
	if roll < 0 || roll >= 1 || kindRoll < 0 || kindRoll >= 1 {
		t.Fatalf("随机数必须落在 [0,1): %v / %v", roll, kindRoll)
	}
	if other, _ := growthEventRoll("acc-roll", 0, plantedAt+1); other == roll {
		t.Fatal("不同播种时间不应得到同一随机数")
	}

	prob := stage3.Default().Probability("wheat")
	defaults := stage3.Default()
	var hit, miss, water, pest bool
	for i := 0; i < 500; i++ {
		r, k := growthEventRoll("acc-cover", 0, int64(i))
		if r < prob {
			hit = true
		} else {
			miss = true
		}
		if growthEventKind(&defaults, k) == domain.PlotEventKindWater {
			water = true
		} else {
			pest = true
		}
	}
	if !hit || !miss {
		t.Fatalf("概率 %.2f 下应同时出现出/不出事件: hit=%v miss=%v", prob, hit, miss)
	}
	if !water || !pest {
		t.Fatalf("typeShare 0.6/0.4 下应同时出现 water/pest: water=%v pest=%v", water, pest)
	}
}

// 未处理事件收获减产 20%（floor 后至少 1 个），事件标记为已处理，再次收获不重复结算。
func TestHarvestUntreatedEventCutsYield(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	env.farm.opts.Growth = growthTestConfig()

	alice, _, _, _, _, err := env.auth.Login(ctx, "device-growth-cut", "减产")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	nowMs := env.clock.UnixMilli()
	plantedAt := nowMs - 11_000
	setTargetPlots(t, env.store, alice.ID, []domain.Plot{
		{Index: 0, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", PlantedAt: plantedAt, RipeAt: nowMs - 1000, YieldTotal: 10},
		{Index: 1, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", PlantedAt: plantedAt, RipeAt: nowMs - 1000, YieldTotal: 1},
	})
	dayStartAt := env.farm.dailyResetStart(env.clock).UnixMilli()
	for _, plotIndex := range []int{0, 1} {
		ev := &domain.PlotEvent{
			ID: "pev_test", AccountID: alice.ID, PlotIndex: plotIndex,
			CycleKey: domain.CycleKey(alice.ID, plotIndex, plantedAt),
			Kind:     domain.PlotEventKindPest,
			SpawnAt:  nowMs - 5000, DeadlineAt: nowMs - 1000, SpawnDayStartAt: dayStartAt,
		}
		if err := env.store.CreatePlotEvent(ctx, ev); err != nil {
			t.Fatalf("准备事件失败: %v", err)
		}
	}

	harvested, err := env.farm.Harvest(ctx, alice.ID, 0)
	if err != nil {
		t.Fatalf("收获失败: %v", err)
	}
	if len(harvested.Gained) != 1 || harvested.Gained[0].Qty != 8 {
		t.Fatalf("未处理事件应减产 20%%：10 → 8，实际 %+v", harvested.Gained)
	}
	if harvested.Player.Exp != 1 {
		t.Fatalf("减产不改变经验结算，实际 %d", harvested.Player.Exp)
	}
	ev, err := env.store.GetPlotEvent(ctx, alice.ID, 0, domain.CycleKey(alice.ID, 0, plantedAt))
	if err != nil {
		t.Fatalf("读取事件失败: %v", err)
	}
	if !ev.Resolved || ev.ResolvedBy != alice.ID || ev.ResolvedAt == 0 {
		t.Fatalf("收获后事件应标记为本人已处理: %+v", ev)
	}

	// 产量 1 时 floor(0.8)=0，按最低 1 个结算。
	small, err := env.farm.Harvest(ctx, alice.ID, 1)
	if err != nil {
		t.Fatalf("收获失败: %v", err)
	}
	if len(small.Gained) != 1 || small.Gained[0].Qty != 1 {
		t.Fatalf("最低产量应为 1，实际 %+v", small.Gained)
	}

	// 再次收获已空地块不应再次结算（也不会重置事件）。
	_, err = env.farm.Harvest(ctx, alice.ID, 0)
	requireCode(t, err, protocol.CodeConflict)
	stored, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if got := stored.Inventory["wheat"]; got != 9 {
		t.Fatalf("两次收获合计应为 8+1，实际 %d", got)
	}
}

// 每账号每日最多 1 条：同一天第二块符合窗口的地块不会再生成事件。
func TestGrowthEventsDailyLimitPerAccount(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	env.farm.opts.Growth = growthTestConfig()

	alice, _, _, _, _, err := env.auth.Login(ctx, "device-growth-daily", "限制")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	nowMs := env.clock.UnixMilli()
	plantedAt := nowMs - 5000 // 10 秒作物，进度 0.5 落在 [0.3,0.7)
	setTargetPlots(t, env.store, alice.ID, []domain.Plot{
		{Index: 0, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", PlantedAt: plantedAt, RipeAt: nowMs + 5000, YieldTotal: 4},
		{Index: 1, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", PlantedAt: plantedAt, RipeAt: nowMs + 5000, YieldTotal: 4},
	})

	farm, err := env.farm.Snapshot(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取农场失败: %v", err)
	}
	if farm.Plots[0].Event == nil || farm.Plots[0].Event.Kind != domain.PlotEventKindWater {
		t.Fatalf("第一块地应生成 water 事件: %+v", farm.Plots[0].Event)
	}
	if farm.Plots[0].Event.RemainingSeconds != 5 || farm.Plots[0].Event.DeadlineAt != nowMs+5000 {
		t.Fatalf("事件剩余时间/截止时间错误: %+v", farm.Plots[0].Event)
	}
	if farm.Plots[1].Event != nil {
		t.Fatalf("同账号当天第二块地不应再生成事件: %+v", farm.Plots[1].Event)
	}
	dayStartAt := env.farm.dailyResetStart(env.clock).UnixMilli()
	count, err := env.store.CountPlotEvents(ctx, alice.ID, dayStartAt)
	if err != nil || count != 1 {
		t.Fatalf("当天事件数应为 1，实际 %d err=%v", count, err)
	}

	// 重复触发（再次读取/拜访）也不会补出第二条。
	env.advance(time.Second)
	bob, _, _, _, _, err := env.auth.Login(ctx, "device-growth-viewer", "访客")
	if err != nil {
		t.Fatalf("访客登录失败: %v", err)
	}
	visit, err := env.farm.Visit(ctx, bob.ID, alice.ID)
	if err != nil {
		t.Fatalf("拜访失败: %v", err)
	}
	if visit.Plots[0].Event == nil || visit.Plots[1].Event != nil {
		t.Fatalf("拜访视图事件下发错误: %+v / %+v", visit.Plots[0].Event, visit.Plots[1].Event)
	}
	count, err = env.store.CountPlotEvents(ctx, alice.ID, dayStartAt)
	if err != nil || count != 1 {
		t.Fatalf("重复触发后事件数仍应为 1，实际 %d err=%v", count, err)
	}

	// 概率 0 的作物恒不出事件。
	env.farm.opts.Growth.ProbabilityByCrop = map[string]float64{"wheat": 0}
	carol, _, _, _, _, err := env.auth.Login(ctx, "device-growth-never", "无事件")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	setTargetPlots(t, env.store, carol.ID, []domain.Plot{
		{Index: 0, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", PlantedAt: plantedAt, RipeAt: nowMs + 5000, YieldTotal: 4},
	})
	never, err := env.farm.Snapshot(ctx, carol.ID)
	if err != nil {
		t.Fatalf("读取农场失败: %v", err)
	}
	if never.Plots[0].Event != nil {
		t.Fatalf("概率为 0 时不应生成事件: %+v", never.Plots[0].Event)
	}
	if got, _ := env.store.CountPlotEvents(ctx, carol.ID, dayStartAt); got != 0 {
		t.Fatalf("概率为 0 时事件数应为 0，实际 %d", got)
	}
}
