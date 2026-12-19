package service

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/events"
	"github.com/ppstory/server/internal/protocol"
	"github.com/ppstory/server/internal/stage2"
	"github.com/ppstory/server/internal/store"
)

// ripePlots 构造 n 块同一茬、已成熟、产量 4 的小麦地。
func ripePlots(nowMs int64, n int) []domain.Plot {
	plantedAt := nowMs - 20_000
	plots := make([]domain.Plot, n)
	for i := 0; i < n; i++ {
		plots[i] = domain.Plot{
			Index: i, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat",
			PlantedAt: plantedAt, RipeAt: nowMs - 1000, YieldTotal: 4,
		}
	}
	return plots
}

// addVictimStealRecords 直接写 victim 的偷菜流水，构造“今日已被偷 N 次”。
func addVictimStealRecords(t *testing.T, st store.Store, victimID string, n int, nowMs int64) {
	t.Helper()
	if err := st.Update(context.Background(), func(tx store.Tx) error {
		for i := 0; i < n; i++ {
			if err := tx.AddStealRecord(context.Background(), &domain.StealRecord{
				ID: fmt.Sprintf("stl_pre_%s_%d", victimID, i), ThiefID: fmt.Sprintf("thief_pre_%s_%d", victimID, i),
				VictimID: victimID, PlotIndex: 20 + i, CropID: "wheat", Qty: 1,
				CycleKey: fmt.Sprintf("%s:pre:%d", victimID, i), CreatedAt: nowMs,
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("准备被偷流水失败: %v", err)
	}
}

func createCareEvent(t *testing.T, st store.Store, accountID string, plotIndex int, plantedAt int64, kind string, dayStartAt int64) {
	t.Helper()
	ev := &domain.PlotEvent{
		ID: fmt.Sprintf("pev_%s_%d", accountID, plotIndex), AccountID: accountID, PlotIndex: plotIndex,
		CycleKey: domain.CycleKey(accountID, plotIndex, plantedAt), Kind: kind,
		SpawnAt: plantedAt + 1000, DeadlineAt: plantedAt + 9000, SpawnDayStartAt: dayStartAt,
	}
	if err := st.CreatePlotEvent(context.Background(), ev); err != nil {
		t.Fatalf("准备生长事件失败: %v", err)
	}
}

// 一键偷菜上限 = min(剩余次数, 3 - 今日已被偷次数, 候选数)。
func TestStealBatchDailyLimits(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	env.farm.opts.DailyAttempts = 10
	env.farm.opts.DailyResetHour = 4
	env.farm.opts.Neighbors.Location = time.UTC

	victim1, _, _, _, _, err := env.auth.Login(ctx, "device-batch-v1", "V1")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	thief1, _, _, _, _, err := env.auth.Login(ctx, "device-batch-t1", "T1")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	nowMs := env.clock.UnixMilli()
	setTargetPlots(t, env.store, victim1.ID, ripePlots(nowMs, 5))
	addVictimStealRecords(t, env.store, victim1.ID, 2, nowMs)

	res, err := env.farm.StealBatch(ctx, thief1.ID, victim1.ID)
	if err != nil {
		t.Fatalf("一键偷菜失败: %v", err)
	}
	if len(res.Results) != 1 || !res.Results[0].OK || res.Results[0].PlotIndex != 0 {
		t.Fatalf("今日已被偷 2 次时只应偷 1 块，实际 %+v", res.Results)
	}
	if res.Summary.Stolen != 1 || res.Summary.AttemptsUsed != 1 || res.Summary.RemainingAttempts != 9 || res.Summary.DailyLimit != 10 {
		t.Fatalf("汇总错误: %+v", res.Summary)
	}
	if res.StealAttempts == nil || res.StealAttempts.Used != 1 {
		t.Fatalf("次数视图错误: %+v", res.StealAttempts)
	}

	// 未被偷过的农场：min(10, 3, 5) = 3。
	victim2, _, _, _, _, err := env.auth.Login(ctx, "device-batch-v2", "V2")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	thief2, _, _, _, _, err := env.auth.Login(ctx, "device-batch-t2", "T2")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	setTargetPlots(t, env.store, victim2.ID, ripePlots(nowMs, 5))
	res, err = env.farm.StealBatch(ctx, thief2.ID, victim2.ID)
	if err != nil {
		t.Fatalf("一键偷菜失败: %v", err)
	}
	if res.Summary.Stolen != 3 || res.Summary.AttemptsUsed != 3 || res.Summary.RemainingAttempts != 7 {
		t.Fatalf("每日最多被偷 3 块，实际 %+v", res.Summary)
	}
	if len(res.Results) != 3 || res.Results[0].Qty != 1 || res.Results[0].ItemID != "wheat" {
		t.Fatalf("结果明细错误: %+v", res.Results)
	}
}

// 守夜拦截：每块都计 blocked 且消耗次数，但不写流水。
func TestStealBatchGuardBlocksConsumeAttempts(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	env.farm.opts.DailyAttempts = 10
	env.farm.opts.DailyResetHour = 4
	env.farm.opts.Neighbors.Location = time.UTC
	s2, err := stage2.Load("../../config/stage2_config.json")
	if err != nil {
		t.Fatalf("加载阶段 2 配置失败: %v", err)
	}
	env.farm.SetStage2Config(s2)
	env.farm.randFloat = func() float64 { return 0 } // 必拦

	victim, _, _, _, _, err := env.auth.Login(ctx, "device-batch-guard-v", "GV")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	thief, _, _, _, _, err := env.auth.Login(ctx, "device-batch-guard-t", "GT")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	nowMs := env.clock.UnixMilli()
	setTargetPlots(t, env.store, victim.ID, ripePlots(nowMs, 3))
	dayStartAt := env.farm.dailyResetStart(env.clock).UnixMilli()
	if _, err := env.store.SettleTribeAid(ctx, domain.TribeAidSettleRequest{
		TribeID: 0, HelperID: thief.ID, TargetID: victim.ID, Action: "guard", PlotIndex: -1,
		DayStartAt: dayStartAt, NowMs: nowMs, Limit: 10, GuardDurationSeconds: 7200,
	}); err != nil {
		t.Fatalf("准备守夜 buff 失败: %v", err)
	}

	res, err := env.farm.StealBatch(ctx, thief.ID, victim.ID)
	if err != nil {
		t.Fatalf("一键偷菜失败: %v", err)
	}
	if len(res.Results) != 3 || res.Summary.Blocked != 3 || res.Summary.Stolen != 0 {
		t.Fatalf("应全部被拦，实际 %+v / %+v", res.Results, res.Summary)
	}
	for _, r := range res.Results {
		if r.OK || !r.Blocked || r.Qty != 0 {
			t.Fatalf("被拦地块结果错误: %+v", r)
		}
	}
	if res.Summary.AttemptsUsed != 3 || res.Summary.RemainingAttempts != 7 {
		t.Fatalf("被拦也应消耗次数: %+v", res.Summary)
	}
	used, err := env.store.GetStealAttempts(ctx, thief.ID, dayStartAt)
	if err != nil || used != 3 {
		t.Fatalf("DB 已用次数应为 3，实际 %d err=%v", used, err)
	}
	records, err := env.store.ListStealsByThief(ctx, thief.ID, 10)
	if err != nil || len(records) != 0 {
		t.Fatalf("被拦不应写偷菜流水，实际 %d err=%v", len(records), err)
	}
}

// care 与同部落帮浇共用 water_used 配额；非部落玩家是独立的 5 次。
func TestCareSharesTribeWaterQuota(t *testing.T) {
	_, st, catalog, accts := setupTribe(t, 2)
	ctx := context.Background()
	leader, member := accts[0], accts[1]
	farm := NewFarmService(st, catalog, events.NewBus(), FarmOptions{Levels: testLevels}, nil)

	now := time.Now()
	nowMs := now.UnixMilli()
	dayStartAt := farm.dailyResetStart(now).UnixMilli()
	tribeID := mustTribeID(t, st, leader.ID)
	for i := 0; i < 4; i++ {
		if _, err := st.ConsumeTribeAid(ctx, tribeID, leader.ID, dayStartAt, "water", 5, 0, 30, nowMs); err != nil {
			t.Fatalf("准备帮浇次数失败: %v", err)
		}
	}
	before, err := st.GetTribe(ctx, tribeID)
	if err != nil {
		t.Fatalf("读取部落失败: %v", err)
	}
	plantedAt := nowMs - 5000
	setTargetPlots(t, st, member.ID, []domain.Plot{
		{Index: 0, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", PlantedAt: plantedAt, RipeAt: nowMs + 5000, YieldTotal: 4},
		{Index: 1, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", PlantedAt: plantedAt, RipeAt: nowMs + 5000, YieldTotal: 4},
	})
	for i := 0; i < 2; i++ {
		createCareEvent(t, st, member.ID, i, plantedAt, domain.PlotEventKindWater, dayStartAt)
	}

	res, err := farm.Care(ctx, leader.ID, member.ID, "all")
	if err != nil {
		t.Fatalf("照顾失败: %v", err)
	}
	if res.Handled != 1 || res.XP != 2 || res.TP != 3 || len(res.Plots) != 1 || res.Plots[0] != 0 {
		t.Fatalf("配额只剩 1 次时结果错误: %+v", res)
	}
	if res.CareQuota == nil || res.CareQuota.Used != 5 || res.CareQuota.Remaining != 0 {
		t.Fatalf("care_quota 应与帮浇共用计数: %+v", res.CareQuota)
	}
	// 剩余事件第二次请求应返回配额不足。
	_, err = farm.Care(ctx, leader.ID, member.ID, "all")
	requireCode(t, err, protocol.CodeTribeDailyExhausted)
	e, ok := err.(*Error)
	if !ok {
		t.Fatalf("应为业务错误，实际 %T", err)
	}
	if data, ok := e.Data.(CareQuotaErrorData); !ok || data.CareQuota == nil || data.CareQuota.Remaining != 0 {
		t.Fatalf("配额不足响应数据错误: %+v", e.Data)
	}
	after, err := st.GetTribe(ctx, tribeID)
	if err != nil {
		t.Fatalf("读取部落失败: %v", err)
	}
	if after.ContributionPoints != before.ContributionPoints+3 {
		t.Fatalf("同部落照顾应 +3 TP，实际 %d → %d", before.ContributionPoints, after.ContributionPoints)
	}

	// /farm 与 /farms/{id} 都下发查看者自己的配额。
	snap, err := farm.Snapshot(ctx, leader.ID)
	if err != nil || snap.CareQuota == nil || snap.CareQuota.Used != 5 {
		t.Fatalf("农场视图未下发 care_quota: %+v err=%v", snap, err)
	}
	visit, err := farm.Visit(ctx, leader.ID, member.ID)
	if err != nil || visit.CareQuota == nil || visit.CareQuota.Used != 5 {
		t.Fatalf("拜访视图未下发 care_quota: %+v err=%v", visit, err)
	}

	// 非部落玩家：独立 5 次，与部落计数互不影响。
	outsider := newPlayer(t, st, "outsider_"+t.Name(), 5, 1000)
	target := newPlayer(t, st, "target_"+t.Name(), 5, 1000)
	setTargetPlots(t, st, target.ID, func() []domain.Plot {
		plots := make([]domain.Plot, 6)
		for i := range plots {
			plots[i] = domain.Plot{Index: i, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", PlantedAt: plantedAt, RipeAt: nowMs + 5000, YieldTotal: 4}
		}
		return plots
	}())
	for i := 0; i < 6; i++ {
		createCareEvent(t, st, target.ID, i, plantedAt, domain.PlotEventKindPest, dayStartAt)
	}
	res, err = farm.Care(ctx, outsider.ID, target.ID, "pest")
	if err != nil {
		t.Fatalf("非部落照顾失败: %v", err)
	}
	if res.Handled != 5 || res.TP != 0 || res.CareQuota == nil || res.CareQuota.Used != 5 || res.CareQuota.Remaining != 0 {
		t.Fatalf("非部落玩家应有独立 5 次配额: %+v", res)
	}
	_, err = farm.Care(ctx, outsider.ID, target.ID, "pest")
	requireCode(t, err, protocol.CodeTribeDailyExhausted)
}

// 同一事件并发处理只结算一次，XP 只加一次。
func TestCareSameEventOnlyOnceConcurrent(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	alice, _, _, _, _, err := env.auth.Login(ctx, "device-care-race", "Race")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	nowMs := env.clock.UnixMilli()
	plantedAt := nowMs - 5000
	setTargetPlots(t, env.store, alice.ID, []domain.Plot{
		{Index: 0, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", PlantedAt: plantedAt, RipeAt: nowMs + 5000, YieldTotal: 4},
	})
	createCareEvent(t, env.store, alice.ID, 0, plantedAt, domain.PlotEventKindWater, env.farm.dailyResetStart(env.clock).UnixMilli())
	before, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}

	var wg sync.WaitGroup
	var handled int32
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, err := env.farm.Care(ctx, alice.ID, alice.ID, "all")
			errs[idx] = err
			if err == nil {
				atomic.AddInt32(&handled, int32(res.Handled))
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("并发照顾第 %d 个失败: %v", i, err)
		}
	}
	if handled != 1 {
		t.Fatalf("同一事件只能结算一次，实际 handled=%d", handled)
	}
	after, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if after.Exp-before.Exp != 2 {
		t.Fatalf("XP 只应加一次（2），实际 %d", after.Exp-before.Exp)
	}
}
