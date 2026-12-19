package service

import (
	"context"
	"testing"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/stage3"
	"github.com/ppstory/server/internal/store"
)

// stage3TutorialSteps 与 config/config.json 的 16 步新手链一致（8–16 步 XP 全为 0）。
func stage3TutorialSteps() []domain.QuestStepDef {
	return []domain.QuestStepDef{
		{ID: "q1_wheat3", Type: domain.QuestTypeHarvestCount, Target: 3, CropID: "wheat", Coins: 20, XP: 40},
		{ID: "q2_plant6", Type: domain.QuestTypePlant, Target: 6, Coins: 30, XP: 40},
		{ID: "q3_sell10", Type: domain.QuestTypeSell, Target: 10, Coins: 50, XP: 40},
		{ID: "q4_order", Type: domain.QuestTypeOrder, Target: 1, Coins: 80, XP: 60},
		{ID: "q5_wheat12", Type: domain.QuestTypeHarvestCount, Target: 12, CropID: "wheat", Coins: 60, XP: 50},
		{ID: "q6_plant_carrot", Type: domain.QuestTypePlant, Target: 1, CropID: "carrot", Coins: 40, XP: 40},
		{ID: "q7_harvest_carrot", Type: domain.QuestTypeHarvestCount, Target: 3, CropID: "carrot", Coins: 70, XP: 30},
		{ID: "q8_batch_harvest", Type: domain.QuestTypeBatchHarvest, Target: 6, Coins: 40,
			Seeds: []domain.ItemQty{{ItemID: "wheat_seed", Qty: 5}}},
		{ID: "q9_sell40", Type: domain.QuestTypeSellCount, Target: 40, Coins: 60},
		{ID: "q10_unlock8", Type: domain.QuestTypeUnlockPlot, Target: 7, Coins: 100,
			Seeds: []domain.ItemQty{{ItemID: "carrot_seed", Qty: 3}}},
		{ID: "q11_order2", Type: domain.QuestTypeCompleteOrder, Target: 2, Coins: 80},
		{ID: "q12_harvest_carrot6", Type: domain.QuestTypeHarvestCount, Target: 6, CropID: "carrot",
			Seeds: []domain.ItemQty{{ItemID: "carrot_seed", Qty: 5}}},
		{ID: "q13_care", Type: domain.QuestTypeCare, Target: 1, Coins: 40},
		{ID: "q14_steal", Type: domain.QuestTypeStealCount, Target: 1, Coins: 30},
		{ID: "q15_care_neighbor", Type: domain.QuestTypeCareNeighbor, Target: 1, Coins: 30,
			Seeds: []domain.ItemQty{{ItemID: "wheat_seed", Qty: 5}}},
		{ID: "q16_harvest25", Type: domain.QuestTypeHarvest, Target: 25, Coins: 120, Decor: "scarecrow"},
	}
}

// setQuestStep 直接改内存仓储里的新手链进度，跳过前置步骤构造。
func setQuestStep(t *testing.T, st store.Store, accountID string, step int) {
	t.Helper()
	if err := st.Update(context.Background(), func(tx store.Tx) error {
		a, err := tx.Account(context.Background(), accountID)
		if err != nil {
			return err
		}
		a.QuestStep = step
		return nil
	}); err != nil {
		t.Fatalf("设置新手链进度失败: %v", err)
	}
}

// 第 8 步：单块收获 6 次完成 batch_harvest，只发金币与种子，不再发 XP。
func TestTutorialStep8BatchHarvest(t *testing.T) {
	env := newTestEnvWithQuest(t, stage3TutorialSteps())
	ctx := context.Background()
	alice, _, _, _, _, err := env.auth.Login(ctx, "device-q8", "第八步")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	setQuestStep(t, env.store, alice.ID, 7)
	nowMs := env.clock.UnixMilli()
	plots := make([]domain.Plot, 0, 6)
	for i := 0; i < 6; i++ {
		plots = append(plots, domain.Plot{
			Index: i, Unlocked: true, State: domain.PlotStateGrowing, CropID: "wheat",
			PlantedAt: nowMs - 11_000, RipeAt: nowMs - 1000, YieldTotal: 4,
		})
	}
	setTargetPlots(t, env.store, alice.ID, plots)
	before, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}

	for i := 0; i < 6; i++ {
		if _, err := env.farm.Harvest(ctx, alice.ID, i); err != nil {
			t.Fatalf("第 %d 块收获失败: %v", i, err)
		}
	}
	acct, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != 8 {
		t.Fatalf("收获 6 块后应完成第 8 步，实际 quest_step=%d", acct.QuestStep)
	}
	// 6 次收获各 1 点小麦经验，步骤本身 XP=0。
	if acct.Exp != before.Exp+6 {
		t.Fatalf("第 8 步不应发 XP，期望 %d，实际 %d", before.Exp+6, acct.Exp)
	}
	if acct.Coins != before.Coins+40 {
		t.Fatalf("第 8 步应发 40 金币，实际增加 %d", acct.Coins-before.Coins)
	}
	if got := acct.Inventory["wheat_seed"] - before.Inventory["wheat_seed"]; got != 5 {
		t.Fatalf("第 8 步应发 5 个小麦种子，实际 %d", got)
	}
}

// 第 9 步：sell_count 通过别名计入 sell 事件的件数。
func TestTutorialStep9SellCountAlias(t *testing.T) {
	env := newTestEnvWithQuest(t, stage3TutorialSteps())
	ctx := context.Background()
	alice, _, _, _, _, err := env.auth.Login(ctx, "device-q9", "第九步")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	setQuestStep(t, env.store, alice.ID, 8)
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		a.Inventory["wheat"] = 50
		return nil
	}); err != nil {
		t.Fatalf("准备仓库失败: %v", err)
	}
	before, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}

	if _, err := env.farm.Sell(ctx, alice.ID, "wheat", 40); err != nil {
		t.Fatalf("出售失败: %v", err)
	}
	acct, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != 9 {
		t.Fatalf("出售 40 件后应完成第 9 步，实际 quest_step=%d", acct.QuestStep)
	}
	// 40 件 × 3 金币售价 + 第 9 步 60 金币奖励。
	if want := before.Coins + 120 + 60; acct.Coins != want {
		t.Fatalf("金币应为 %d，实际 %d", want, acct.Coins)
	}
	if acct.Exp != before.Exp {
		t.Fatalf("第 9 步不应发 XP，实际 %d", acct.Exp-before.Exp)
	}
}

// 第 10 步：unlock_plot 的 target 是 0 基地块序号，只有解锁到该序号才计数。
func TestTutorialStep10UnlockTargetPlot(t *testing.T) {
	env := newTestEnvWithQuest(t, stage3TutorialSteps())
	ctx := context.Background()
	alice, _, _, _, _, err := env.auth.Login(ctx, "device-q10", "第十步")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	setQuestStep(t, env.store, alice.ID, 9)
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		a.Exp = 450 // Lv3：第 8 块地解锁等级
		a.Coins = 1000
		plots := make([]domain.Plot, 0, 8)
		for i := 0; i < 8; i++ {
			plots = append(plots, domain.Plot{
				Index: i, Unlocked: i < 6, State: domain.PlotStateEmpty,
			})
		}
		a.Plots = plots
		a.PlotCount = 6
		return nil
	}); err != nil {
		t.Fatalf("准备账号失败: %v", err)
	}

	// 解锁 6 号地块（0 基）不是目标序号，不应推进第 10 步。
	if _, err := env.farm.UnlockPlot(ctx, alice.ID, 6); err != nil {
		t.Fatalf("解锁 6 号地块失败: %v", err)
	}
	acct, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != 9 {
		t.Fatalf("解锁非目标地块不应完成第 10 步，实际 quest_step=%d", acct.QuestStep)
	}

	before := acct
	if _, err := env.farm.UnlockPlot(ctx, alice.ID, 7); err != nil {
		t.Fatalf("解锁 7 号地块失败: %v", err)
	}
	acct, err = env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != 10 {
		t.Fatalf("解锁目标地块后应完成第 10 步，实际 quest_step=%d", acct.QuestStep)
	}
	if want := before.Coins - 450 + 100; acct.Coins != want {
		t.Fatalf("金币应为 %d，实际 %d", want, acct.Coins)
	}
	if got := acct.Inventory["carrot_seed"] - before.Inventory["carrot_seed"]; got != 3 {
		t.Fatalf("第 10 步应发 3 个胡萝卜种子，实际 %d", got)
	}
	if acct.Exp != before.Exp {
		t.Fatalf("第 10 步不应发 XP，实际 %d", acct.Exp-before.Exp)
	}
}

// 第 11 步：complete_order 通过别名计入 order 事件，累计 2 次完成。
func TestTutorialStep11CompleteOrderAlias(t *testing.T) {
	env := newTestEnvWithQuest(t, stage3TutorialSteps())
	ctx := context.Background()
	alice, _, _, _, _, err := env.auth.Login(ctx, "device-q11", "第十一步")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	setQuestStep(t, env.store, alice.ID, 10)
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		a.Inventory["wheat"] = 999
		a.Inventory["carrot"] = 999
		return nil
	}); err != nil {
		t.Fatalf("准备仓库失败: %v", err)
	}
	before, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}

	// 取两张已存在的可接订单，按订单奖励记录期望值（订单奖励自带经验，不算步骤 XP）。
	ids := make([]string, 0, 2)
	var rewardCoins, rewardExp int64
	for _, order := range before.Orders {
		if order.Status != domain.OrderStatusOpen || len(ids) == 2 {
			continue
		}
		ids = append(ids, order.ID)
		rewardCoins += order.RewardCoins
		rewardExp += order.RewardExp
	}
	if len(ids) != 2 {
		t.Fatalf("应至少有 2 张可接订单，实际 %d", len(ids))
	}
	for i, id := range ids {
		if _, err := env.orders.Complete(ctx, alice.ID, id); err != nil {
			t.Fatalf("第 %d 次交付失败: %v", i+1, err)
		}
	}
	acct, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != 11 {
		t.Fatalf("交付 2 个订单后应完成第 11 步，实际 quest_step=%d", acct.QuestStep)
	}
	if want := before.Coins + rewardCoins + 80; acct.Coins != want {
		t.Fatalf("金币应为 %d，实际 %d", want, acct.Coins)
	}
	if want := before.Exp + rewardExp; acct.Exp != want {
		t.Fatalf("第 11 步不应发 XP（只应有订单奖励 %d），期望 %d 实际 %d", rewardExp, want, acct.Exp)
	}
}

// 第 13–15 步：care / steal_count / care_neighbor 的别名映射与奖励。
func TestTutorialSteps13To15Events(t *testing.T) {
	env := newTestEnvWithQuest(t, stage3TutorialSteps())
	ctx := context.Background()
	alice, _, _, _, _, err := env.auth.Login(ctx, "device-q1315", "社交步骤")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	setQuestStep(t, env.store, alice.ID, 12)
	advance := func(evt QuestEvent) {
		t.Helper()
		if err := env.store.Update(ctx, func(tx store.Tx) error {
			a, err := tx.Account(ctx, alice.ID)
			if err != nil {
				return err
			}
			env.farm.quest.Advance(a, evt)
			return nil
		}); err != nil {
			t.Fatalf("推进新手链失败: %v", err)
		}
	}

	before, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	advance(QuestEvent{Type: domain.QuestTypeCare, Qty: 1})
	acct, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != 13 || acct.Coins != before.Coins+40 {
		t.Fatalf("照顾后应完成第 13 步并发 40 金币，实际 quest_step=%d coins=%d", acct.QuestStep, acct.Coins)
	}

	advance(QuestEvent{Type: domain.QuestTypeSteal, Qty: 1})
	acct, err = env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != 14 || acct.Coins != before.Coins+70 {
		t.Fatalf("偷菜后应完成第 14 步，实际 quest_step=%d coins=%d", acct.QuestStep, acct.Coins)
	}

	advance(QuestEvent{Type: domain.QuestTypeCareNeighbor, Qty: 1})
	acct, err = env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != 15 || acct.Coins != before.Coins+100 {
		t.Fatalf("照顾邻居后应完成第 15 步，实际 quest_step=%d coins=%d", acct.QuestStep, acct.Coins)
	}
	if got := acct.Inventory["wheat_seed"] - before.Inventory["wheat_seed"]; got != 5 {
		t.Fatalf("第 15 步应发 5 个小麦种子，实际 %d", got)
	}
}

// 第 13 步保底事件：待完成步骤是 care 且田里没有待处理事件时，在地块 0 造一条 water 事件，
// 且重复读取不重复造。
func TestTutorialGuaranteedPlotEvent(t *testing.T) {
	env := newTestEnvWithQuest(t, stage3TutorialSteps())
	ctx := context.Background()
	env.farm.opts.Growth = &stage3.GrowthEvents{
		Enabled:                true,
		ProbabilityByCrop:      map[string]float64{"wheat": 0, "carrot": 0},
		TypeShare:              stage3.TypeShare{Water: 0.6, Pest: 0.4},
		WindowStartRate:        0.3,
		WindowEndRate:          0.7,
		MaxPerPlotPerCycle:     1,
		MaxPerPlotPerDay:       1,
		UntreatedYieldRate:     0.8,
		TutorialGuaranteedStep: 13,
	}
	alice, _, _, _, _, err := env.auth.Login(ctx, "device-tut-event", "保底事件")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	setQuestStep(t, env.store, alice.ID, 12)

	farm, err := env.farm.Snapshot(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取农场失败: %v", err)
	}
	if farm.Plots[0].Event == nil || farm.Plots[0].Event.Kind != domain.PlotEventKindWater {
		t.Fatalf("第 13 步应在地块 0 造 water 事件: %+v", farm.Plots[0].Event)
	}
	cycle := domain.CycleKey(alice.ID, 0, 0)
	ev, err := env.store.GetPlotEvent(ctx, alice.ID, 0, cycle)
	if err != nil {
		t.Fatalf("读取事件失败: %v", err)
	}
	if ev.Resolved {
		t.Fatalf("保底事件应为待处理: %+v", ev)
	}
	if ev.DeadlineAt != env.clock.UnixMilli()+tutorialEventWindow {
		t.Fatalf("空地块的保底事件有效期应为 30 分钟，实际 %d", ev.DeadlineAt-env.clock.UnixMilli())
	}

	// 重复读取不重复造。
	if _, err := env.farm.Snapshot(ctx, alice.ID); err != nil {
		t.Fatalf("重复读取农场失败: %v", err)
	}
	keys := []string{cycle}
	for i := 1; i < len(farm.Plots); i++ {
		keys = append(keys, domain.CycleKey(alice.ID, i, 0))
	}
	events, err := env.store.ListPlotEvents(ctx, alice.ID, keys)
	if err != nil {
		t.Fatalf("读取事件列表失败: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("保底事件只应造一次，实际 %d 条", len(events))
	}

	// 不在该步骤时不应造事件。
	bob, _, _, _, _, err := env.auth.Login(ctx, "device-tut-event-off", "非保底")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	setQuestStep(t, env.store, bob.ID, 11)
	bobFarm, err := env.farm.Snapshot(ctx, bob.ID)
	if err != nil {
		t.Fatalf("读取农场失败: %v", err)
	}
	if bobFarm.Plots[0].Event != nil {
		t.Fatalf("非第 13 步不应造保底事件: %+v", bobFarm.Plots[0].Event)
	}
}

// 第 8–16 步全链：完成全部步骤后 XP 不增加（不含行为本身产生的经验），奖励按配置发放。
func TestTutorialStage3ChainGrantsNoXP(t *testing.T) {
	env := newTestEnvWithQuest(t, stage3TutorialSteps())
	ctx := context.Background()
	alice, _, _, _, _, err := env.auth.Login(ctx, "device-q16", "全链")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	setQuestStep(t, env.store, alice.ID, 7)
	before, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}

	seq := []QuestEvent{
		{Type: domain.QuestTypeBatchHarvest, Qty: 1},
		{Type: domain.QuestTypeBatchHarvest, Qty: 1},
		{Type: domain.QuestTypeBatchHarvest, Qty: 1},
		{Type: domain.QuestTypeBatchHarvest, Qty: 1},
		{Type: domain.QuestTypeBatchHarvest, Qty: 1},
		{Type: domain.QuestTypeBatchHarvest, Qty: 1},
		{Type: domain.QuestTypeSell, Qty: 40},
		{Type: domain.QuestTypeUnlockPlot, Index: 7, Qty: 1},
		{Type: domain.QuestTypeOrder, Qty: 1},
		{Type: domain.QuestTypeOrder, Qty: 1},
		{Type: domain.QuestTypeHarvest, CropID: "carrot", Qty: 6},
		{Type: domain.QuestTypeCare, Qty: 1},
		{Type: domain.QuestTypeSteal, Qty: 1},
		{Type: domain.QuestTypeCareNeighbor, Qty: 1},
		{Type: domain.QuestTypeHarvest, Qty: 25},
	}
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		for _, evt := range seq {
			env.farm.quest.Advance(a, evt)
		}
		return nil
	}); err != nil {
		t.Fatalf("推进新手链失败: %v", err)
	}

	acct, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != len(stage3TutorialSteps()) {
		t.Fatalf("第 8–16 步应全部完成，实际 %d/%d", acct.QuestStep, len(stage3TutorialSteps()))
	}
	if acct.Exp != before.Exp {
		t.Fatalf("第 8–16 步不应发 XP，实际增加 %d", acct.Exp-before.Exp)
	}
	if want := before.Coins + 500; acct.Coins != want {
		t.Fatalf("第 8–16 步应发 500 金币，期望 %d，实际 %d", want, acct.Coins)
	}
	if got := acct.Inventory["wheat_seed"] - before.Inventory["wheat_seed"]; got != 10 {
		t.Fatalf("小麦种子应发 10 个，实际 %d", got)
	}
	if got := acct.Inventory["carrot_seed"] - before.Inventory["carrot_seed"]; got != 8 {
		t.Fatalf("胡萝卜种子应发 8 个，实际 %d", got)
	}
	if acct.Inventory["decor_scarecrow"] != 1 {
		t.Fatalf("第 16 步应发稻草人装饰，实际 %d", acct.Inventory["decor_scarecrow"])
	}
}
