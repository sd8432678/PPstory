package service

import (
	"context"
	"testing"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/events"
	"github.com/ppstory/server/internal/stage2"
	"github.com/ppstory/server/internal/store"

	cachemem "github.com/ppstory/server/internal/cache/memory"
)

// setTargetPlots 直接改内存仓储里的目标地块，构造成熟/生长中场景。
func setTargetPlots(t *testing.T, st store.Store, accountID string, plots []domain.Plot) {
	t.Helper()
	if err := st.Update(context.Background(), func(tx store.Tx) error {
		a, err := tx.Account(context.Background(), accountID)
		if err != nil {
			return err
		}
		a.Plots = plots
		return nil
	}); err != nil {
		t.Fatalf("准备地块失败: %v", err)
	}
}

func TestFarmAidRecordsAndGuardView(t *testing.T) {
	svc, st, catalog, accts := setupTribe(t, 3)
	ctx := context.Background()
	leader, target := accts[0], accts[1]
	tribe, _ := st.GetTribe(ctx, mustTribeID(t, st, leader.ID))
	tribe.ContributionPoints = 1200
	tribe.Level = 3
	if err := st.SaveTribe(ctx, tribe); err != nil {
		t.Fatalf("提升部落等级失败: %v", err)
	}
	nowMs := svc.nowMs()
	setTargetPlots(t, st, target.ID, []domain.Plot{
		{Index: 0, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", RipeAt: nowMs - 1000, YieldTotal: 23},
		{Index: 1, Unlocked: true, State: domain.PlotStateGrowing, CropID: "carrot", RipeAt: nowMs + 260_000, YieldTotal: 20},
	})
	if _, err := svc.HarvestAid(ctx, leader.ID, target.ID, 0); err != nil {
		t.Fatalf("帮收失败: %v", err)
	}
	if _, err := svc.WaterAid(ctx, leader.ID, target.ID, 1); err != nil {
		t.Fatalf("帮浇失败: %v", err)
	}
	if _, err := svc.GuardAid(ctx, leader.ID, target.ID); err != nil {
		t.Fatalf("守夜失败: %v", err)
	}

	records, err := svc.FarmAidRecords(ctx, target.ID, 20)
	if err != nil {
		t.Fatalf("读取被帮助记录失败: %v", err)
	}
	if len(records.Items) != 2 {
		t.Fatalf("应有 2 条记录，实际 %d", len(records.Items))
	}
	byAction := map[string]FarmAidRecordView{}
	for _, r := range records.Items {
		byAction[r.Action] = r
	}
	h := byAction["harvest"]
	if h.HelperAccountID != leader.ID || h.HelperName != leader.Nickname || h.PlotIndex != 0 || h.CropID != "wheat" || h.CropName == "" || h.Qty != 2 {
		t.Fatalf("帮收记录不符合预期: %+v", h)
	}
	w := byAction["water"]
	if w.PlotIndex != 1 || w.CropID != "carrot" || w.CropName == "" || w.Qty != 0 {
		t.Fatalf("帮浇记录不符合预期: %+v", w)
	}
	one, _ := svc.FarmAidRecords(ctx, target.ID, 1)
	if len(one.Items) != 1 {
		t.Fatalf("limit=1 应只返回 1 条，实际 %d", len(one.Items))
	}

	// 守夜 buff 在 /farm 与 /farms/{id} 的农场视图里都要可见。
	farm := NewFarmService(st, catalog, events.NewBus(), FarmOptions{}, nil)
	farm.SetStage2Config(svc.cfg)
	snap, err := farm.Snapshot(ctx, target.ID)
	if err != nil || snap.Guard == nil {
		t.Fatalf("自己的农场应返回守夜 buff: view=%+v err=%v", snap, err)
	}
	if !snap.Guard.Active || snap.Guard.DurationSeconds != 7200 || snap.Guard.StealBlockChance != 0.5 || snap.Guard.RemainingSeconds <= 0 {
		t.Fatalf("守夜字段不符合契约: %+v", snap.Guard)
	}
	visit, err := farm.Visit(ctx, leader.ID, target.ID)
	if err != nil || visit.Guard == nil || !visit.Guard.Active {
		t.Fatalf("拜访农场应返回守夜 buff: view=%+v err=%v", visit, err)
	}
	// 过期后不再下发。
	farm.now = func() time.Time { return time.Now().Add(3 * time.Hour) }
	expired, err := farm.Snapshot(ctx, target.ID)
	if err != nil || expired.Guard != nil {
		t.Fatalf("守夜过期后不应返回 guard: view=%+v err=%v", expired, err)
	}
}

func TestHarvestAidRewardZeroAndDailyOnce(t *testing.T) {
	svc, st, _, accts := setupTribe(t, 3)
	ctx := context.Background()
	helper, target, other := accts[0], accts[1], accts[2]
	nowMs := svc.nowMs()
	// 成熟地块：剩余产量 23，10% 向下取整 = 2；产量 9 时向下取整为 0，按最低 1 个发放。
	setTargetPlots(t, st, target.ID, []domain.Plot{
		{Index: 0, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", RipeAt: nowMs - 1000, YieldTotal: 23},
		{Index: 1, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", RipeAt: nowMs - 1000, YieldTotal: 9},
		{Index: 2, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", RipeAt: nowMs + 60_000, YieldTotal: 20},
	})

	res, err := svc.HarvestAid(ctx, helper.ID, target.ID, 0)
	if err != nil {
		t.Fatalf("帮收失败: %v", err)
	}
	if res.Reward == nil || res.Reward.Qty != 2 || res.Reward.ItemID != "wheat" {
		t.Fatalf("帮收红利应为 2 个小麦，实际 %+v", res.Reward)
	}
	if res.XP.Granted != 4 || res.Contribution.TPAdded != 15 || res.Daily.Used != 1 {
		t.Fatalf("帮收结算不符合预期: %+v", res)
	}
	h, _ := st.GetAccount(ctx, helper.ID)
	if h.Inventory["wheat"] != 2 {
		t.Fatalf("帮助者应获得 2 个小麦，实际 %d", h.Inventory["wheat"])
	}
	owner, _ := st.GetAccount(ctx, target.ID)
	if owner.Inventory["wheat"] != 0 {
		t.Fatalf("主人不应被扣除收成，实际 %d", owner.Inventory["wheat"])
	}
	// 同一地块当天再帮（自己或他人）都返回 2114，且不重复结算。
	if _, err := svc.HarvestAid(ctx, helper.ID, target.ID, 0); codeOf(err) != 2114 {
		t.Fatalf("同一地块重复帮收应返回 2114，实际 %v", err)
	}
	if _, err := svc.HarvestAid(ctx, other.ID, target.ID, 0); codeOf(err) != 2114 {
		t.Fatalf("他人重复帮收同一地块应返回 2114，实际 %v", err)
	}
	// 产量 9：floor(0.9)=0，按 helperRewardMinQty=1 发放，不再返回 2114。
	low, err := svc.HarvestAid(ctx, other.ID, target.ID, 1)
	if err != nil {
		t.Fatalf("低产量帮收应成功并保底 1 个: %v", err)
	}
	if low.Reward == nil || low.Reward.Qty != 1 || low.Daily.Used != 1 {
		t.Fatalf("低产量帮收应保底 1 个，实际 %+v", low)
	}
	// 未成熟地块：2114 且不扣次数。
	if _, err := svc.HarvestAid(ctx, other.ID, target.ID, 2); codeOf(err) != 2114 {
		t.Fatalf("未成熟地块应返回 2114，实际 %v", err)
	}
	daily, _ := st.GetTribeDaily(ctx, mustTribeID(t, st, helper.ID), other.ID, svc.GameDayStart(svc.now()).UnixMilli())
	if daily.HarvestUsed != 1 {
		t.Fatalf("未成熟地块不应扣次数，实际 used=%d", daily.HarvestUsed)
	}
}

func TestWaterAidOncePerPlotPerDay(t *testing.T) {
	svc, st, _, accts := setupTribe(t, 3)
	ctx := context.Background()
	helper, target, other := accts[0], accts[1], accts[2]
	nowMs := svc.nowMs()
	// 帮浇 Lv.2 才解锁。
	tribe, _ := st.GetTribe(ctx, mustTribeID(t, st, helper.ID))
	tribe.ContributionPoints = 400
	tribe.Level = 2
	if err := st.SaveTribe(ctx, tribe); err != nil {
		t.Fatalf("提升部落等级失败: %v", err)
	}
	setTargetPlots(t, st, target.ID, []domain.Plot{
		{Index: 0, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat", RipeAt: nowMs + 260_000, YieldTotal: 20},
	})
	res, err := svc.WaterAid(ctx, helper.ID, target.ID, 0)
	if err != nil {
		t.Fatalf("帮浇失败: %v", err)
	}
	if res.TimeReductionSeconds != 26 || res.NewRemainSeconds != 234 {
		t.Fatalf("帮浇缩短时间应为 26 秒，实际 %+v", res)
	}
	if res.Daily.Used != 1 || res.Contribution.TPAdded != 10 || res.XP.Granted != 3 {
		t.Fatalf("帮浇结算不符合预期: %+v", res)
	}
	if _, err := svc.WaterAid(ctx, other.ID, target.ID, 0); codeOf(err) != 2115 {
		t.Fatalf("同地块当天第二次帮浇应返回 2115，实际 %v", err)
	}
	owner, _ := st.GetAccount(ctx, target.ID)
	if diff := owner.Plots[0].RipeAt - (nowMs + 234_000); diff < -1000 || diff > 1000 {
		t.Fatalf("地块成熟时间应缩短到约 %d，实际 %d", nowMs+234_000, owner.Plots[0].RipeAt)
	}
}

func TestGuardAidRefreshAndLimit(t *testing.T) {
	svc, st, _, accts := setupTribe(t, 3)
	ctx := context.Background()
	leader, target, other := accts[0], accts[1], accts[2]
	tribeID := mustTribeID(t, st, leader.ID)
	// 守夜 Lv.3 才解锁：直接抬 TP，验证权益即时生效。
	tribe, _ := st.GetTribe(ctx, tribeID)
	tribe.ContributionPoints = 1200
	tribe.Level = 3
	if err := st.SaveTribe(ctx, tribe); err != nil {
		t.Fatalf("提升部落等级失败: %v", err)
	}
	base := svc.now()
	svc.now = func() time.Time { return base }
	first, err := svc.GuardAid(ctx, leader.ID, target.ID)
	if err != nil {
		t.Fatalf("守夜失败: %v", err)
	}
	if first.Guard == nil || !first.Guard.Active || first.Blocked || first.Refreshed {
		t.Fatalf("首次守夜响应不符合预期: %+v", first)
	}
	g, _ := st.GetTribeGuard(ctx, target.ID)
	if g.ExpiresAt != base.UnixMilli()+7200_000 {
		t.Fatalf("首次守夜到期时间应为 +2h，实际 %d", g.ExpiresAt)
	}
	// 10 分钟后另一成员再守夜：只刷新为本次 +2h，不叠加。
	svc.now = func() time.Time { return base.Add(10 * time.Minute) }
	second, err := svc.GuardAid(ctx, other.ID, target.ID)
	if err != nil {
		t.Fatalf("再次守夜失败: %v", err)
	}
	if !second.Refreshed {
		t.Fatalf("再次守夜应标记 refreshed=true")
	}
	g, _ = st.GetTribeGuard(ctx, target.ID)
	if want := base.Add(10*time.Minute).UnixMilli() + 7200_000; g.ExpiresAt != want {
		t.Fatalf("刷新后到期时间应为 %d，实际 %d", want, g.ExpiresAt)
	}
	// 同一帮助者当日守夜次数（Lv.3 为 1）用完后返回 2112。
	if _, err := svc.GuardAid(ctx, leader.ID, target.ID); codeOf(err) != 2112 {
		t.Fatalf("守夜次数用完应返回 2112，实际 %v", err)
	}
}

func TestNeighborExcludeSameTribe(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	viewer, _, _, _, _, err := env.auth.Login(ctx, "device-viewer", "Viewer")
	if err != nil {
		t.Fatalf("viewer 登录失败: %v", err)
	}
	mate, _, _, _, _, err := env.auth.Login(ctx, "device-mate", "Mate")
	if err != nil {
		t.Fatalf("mate 登录失败: %v", err)
	}
	nowMs := env.clock.UnixMilli()
	for _, id := range []string{viewer.ID, mate.ID} {
		if err := env.store.Update(ctx, func(tx store.Tx) error {
			a, err := tx.Account(ctx, id)
			if err != nil {
				return err
			}
			a.TribeID = 42
			a.CreatedAt = nowMs - 72*3600*1000
			a.LastLoginAt = env.clock.Unix()
			return nil
		}); err != nil {
			t.Fatalf("准备部落账号失败: %v", err)
		}
	}
	filter := domain.NeighborFilter{
		MinAccountAgeSeconds: 48 * 3600, LastLoginWithinSeconds: 7 * 24 * 3600,
		DayStartMs: nowMs - 3600*1000, NowMs: nowMs, ExcludeTribeID: 42,
	}
	cands, err := env.store.ListNeighborCandidates(ctx, viewer.ID, filter, 50)
	if err != nil {
		t.Fatalf("查询邻居候选失败: %v", err)
	}
	for _, c := range cands {
		if c.ID == mate.ID {
			t.Fatalf("同部落成员不应出现在邻居候选: %+v", c)
		}
	}
}

func TestTribeMemberChangeInvalidatesNeighborCache(t *testing.T) {
	svc, st, _, accts := setupTribe(t, 3)
	ctx := context.Background()
	tribeID := mustTribeID(t, st, accts[0].ID)
	mc := cachemem.New()
	svc.SetNeighborCache(mc)

	setKeys := func(ids []string, tribe int64) {
		for _, id := range ids {
			if err := mc.SetValue(ctx, neighborCacheKey(id, tribe), []byte("[]"), time.Hour); err != nil {
				t.Fatalf("写入缓存失败: %v", err)
			}
		}
	}
	assertCleared := func(ids []string, tribe int64) {
		for _, id := range ids {
			if _, err := mc.GetValue(ctx, neighborCacheKey(id, tribe)); err == nil {
				t.Fatalf("成员变化后 %s 的邻居缓存未失效", id)
			}
		}
	}

	// 加入：原有成员与新成员的缓存都要失效。
	joiner := newPlayer(t, st, "joiner_"+t.Name(), 6, 1000)
	all := []string{accts[0].ID, accts[1].ID, accts[2].ID, joiner.ID}
	setKeys(all, tribeID)
	if _, err := svc.Join(ctx, joiner.ID, tribeID); err != nil {
		t.Fatalf("加入部落失败: %v", err)
	}
	assertCleared(all, tribeID)

	// 退出：留守成员与被移除成员的缓存都要失效。
	setKeys(all, tribeID)
	if err := svc.Leave(ctx, accts[2].ID); err != nil {
		t.Fatalf("退出部落失败: %v", err)
	}
	assertCleared(all, tribeID)

	// 踢人。
	remaining := []string{accts[0].ID, accts[1].ID, joiner.ID}
	setKeys(remaining, tribeID)
	if _, err := svc.Kick(ctx, accts[0].ID, accts[1].ID); err != nil {
		t.Fatalf("踢人失败: %v", err)
	}
	assertCleared(remaining, tribeID)

	// 解散。
	setKeys([]string{accts[0].ID, joiner.ID}, tribeID)
	if err := svc.Disband(ctx, accts[0].ID); err != nil {
		t.Fatalf("解散失败: %v", err)
	}
	assertCleared([]string{accts[0].ID, joiner.ID}, tribeID)
}

func TestStealSameTribeAndGuardBlock(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	cfg := &stage2.Config{}
	cfg.Integration.Steal.SameTribeStealable = false
	cfg.Integration.Steal.NeighborsExcludeSameTribe = true
	cfg.Aid.Guard.StealBlockChance = 0.5
	env.farm.SetStage2Config(cfg)

	thief, _, _, _, _, _ := env.auth.Login(ctx, "device-thief", "Thief")
	victim, _, _, _, _, _ := env.auth.Login(ctx, "device-victim", "Victim")
	nowMs := env.clock.UnixMilli()
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, _ := tx.Account(ctx, victim.ID)
		a.Plots[0] = domain.Plot{Index: 0, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat",
			PlantedAt: nowMs - 60_000, RipeAt: nowMs - 1000, YieldTotal: 10}
		t, _ := tx.Account(ctx, thief.ID)
		t.TribeID, victim.TribeID = 0, 0
		return nil
	}); err != nil {
		t.Fatalf("准备偷菜场景失败: %v", err)
	}

	// 同部落直接拒绝 2124，且不消耗偷菜冷却。
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		t, _ := tx.Account(ctx, thief.ID)
		t.TribeID = 7
		v, _ := tx.Account(ctx, victim.ID)
		v.TribeID = 7
		return nil
	}); err != nil {
		t.Fatalf("设置同部落失败: %v", err)
	}
	if _, err := env.farm.Steal(ctx, thief.ID, victim.ID, 0); codeOf(err) != 2124 {
		t.Fatalf("同部落偷菜应返回 2124，实际 %v", err)
	}
	if _, err := env.farm.Steal(ctx, thief.ID, victim.ID, 0); codeOf(err) != 2124 {
		t.Fatalf("同部落失败后不应进入冷却，实际 %v", err)
	}

	// 不同部落 + 守夜：拦截为成功响应，消耗攻击方次数，不写防守方流水。
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		v, _ := tx.Account(ctx, victim.ID)
		v.TribeID = 0
		return nil
	}); err != nil {
		t.Fatalf("解除同部落失败: %v", err)
	}
	if _, err := env.store.SettleTribeAid(ctx, domain.TribeAidSettleRequest{
		TribeID: 1, HelperID: victim.ID, TargetID: victim.ID, Action: "guard", PlotIndex: -1,
		DayStartAt: 0, NowMs: nowMs, Limit: 5, GuardDurationSeconds: 7200,
	}); err != nil {
		t.Fatalf("写入守夜 buff 失败: %v", err)
	}
	env.farm.randFloat = func() float64 { return 0 } // 必定拦截
	res, err := env.farm.Steal(ctx, thief.ID, victim.ID, 0)
	if err != nil {
		t.Fatalf("被守夜拦截不应返回错误: %v", err)
	}
	if !res.Blocked || res.Loot != nil || res.Steal != nil {
		t.Fatalf("拦截响应应 blocked=true、loot=null、无流水，实际 %+v", res)
	}
	if res.StealAttempts == nil || res.StealAttempts.Used != 1 || res.StealAttempts.Remaining != 9 {
		t.Fatalf("拦截应消耗一次每日偷菜次数，实际 %+v", res.StealAttempts)
	}
	after, _ := env.store.GetAccount(ctx, victim.ID)
	if after.Plots[0].StolenQty != 0 {
		t.Fatalf("拦截不应写防守方被偷数量，实际 %d", after.Plots[0].StolenQty)
	}
	if _, err := env.farm.Steal(ctx, thief.ID, victim.ID, 0); codeOf(err) != 1007 {
		t.Fatalf("拦截应消耗攻击方本次次数（进入冷却），实际 %v", err)
	}
}
