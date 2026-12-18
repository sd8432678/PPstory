package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ppstory/server/internal/cache/memory"
	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/events"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/protocol"
	"github.com/ppstory/server/internal/store"
	memstore "github.com/ppstory/server/internal/store/memory"
)

type testEnv struct {
	clock   time.Time
	store   *memstore.Store
	farm    *FarmService
	orders  *OrderService
	shop    *ShopService
	auth    *AuthService
	catalog *game.Catalog
	bus     *events.Bus
	cache   *memory.Cache
}

func newTestEnv(t *testing.T) *testEnv {
	return newTestEnvWithQuest(t, nil)
}

func newTestEnvWithQuest(t *testing.T, steps []domain.QuestStepDef) *testEnv {
	t.Helper()
	catalog, err := game.NewCatalog(
		[]domain.CropDef{{
			ID: "wheat", Name: "小麦", SeedItemID: "wheat_seed", YieldItemID: "wheat",
			GrowSeconds: 10, YieldMin: 4, YieldMax: 4, SeedPrice: 6, SellPrice: 3, Exp: 1,
			UnlockLevel: 1,
		}, {
			ID: "carrot", Name: "胡萝卜", SeedItemID: "carrot_seed", YieldItemID: "carrot",
			GrowSeconds: 10, YieldMin: 4, YieldMax: 4, SeedPrice: 24, SellPrice: 12, Exp: 5,
			UnlockLevel: 2,
		}},
		[]domain.ItemDef{
			{ID: "wheat_seed", Name: "小麦种子", Type: "seed"},
			{ID: "wheat", Name: "小麦", Type: "product"},
			{ID: "carrot_seed", Name: "胡萝卜种子", Type: "seed"},
			{ID: "carrot", Name: "胡萝卜", Type: "product"},
		},
	)
	if err != nil {
		t.Fatalf("构建目录失败: %v", err)
	}

	st := memstore.New()
	mc := memory.New()
	bus := events.NewBus()
	env := &testEnv{
		clock:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		store:   st,
		catalog: catalog,
		bus:     bus,
		cache:   mc,
	}
	now := func() time.Time { return env.clock }
	mc.SetClock(now)

	env.orders = NewOrderService(st, catalog, bus, OrderOptions{
		SlotCount: 3, RefreshHours: []int{0, 6, 12, 18}, Location: time.UTC,
		TTL: time.Hour, ExpiringSoon: 30 * time.Minute,
		Growth: 0.12, CoinRate: 1.6, ExpRate: 0.6, MaxOrdersPerCrop: 1,
		BaseQty: []domain.OrderBaseQty{
			{CropID: "wheat", Qty: 4, OrderQtyMin: 4, OrderQtyMax: 11},
			{CropID: "carrot", Qty: 3, OrderQtyMin: 3, OrderQtyMax: 8},
		},
		FirstOrder: OrderFirstOptions{Enabled: true, CropID: "wheat", Qty: 12, PersistentUntilStep: 4},
		Levels:     testLevels, QuestSteps: steps,
	})
	if steps == nil {
		env.orders.opts.FirstOrder.Enabled = false
	}
	env.orders.now = now
	env.auth = NewAuthService(st, AccountDefaults{
		Coins:        100,
		InitialPlots: 6,
		MaxPlots:     24,
		InitialInventory: []domain.ItemQty{
			{ItemID: "wheat_seed", Qty: 5},
		},
		Levels: testLevels,
	}, env.orders, mc, time.Hour)
	env.auth.now = now
	env.farm = NewFarmService(st, catalog, bus, FarmOptions{
		StealCooldown: 5 * time.Second, StealPerVisit: 1,
		Levels: testLevels, PlotUnlocks: testUnlocks, QuestSteps: steps,
	}, mc)
	env.farm.now = now
	env.shop = NewShopService(st, catalog, bus, testLevels)
	env.shop.now = now
	return env
}

var testLevels = []domain.LevelDef{
	{Level: 1, CumulativeXP: 0, PlotCap: 6},
	{Level: 2, CumulativeXP: 200, PlotCap: 6},
	{Level: 3, CumulativeXP: 450, PlotCap: 8},
	{Level: 4, CumulativeXP: 760, PlotCap: 8},
	{Level: 5, CumulativeXP: 1150, PlotCap: 10},
	{Level: 6, CumulativeXP: 1640, PlotCap: 10},
	{Level: 7, CumulativeXP: 2250, PlotCap: 12},
	{Level: 8, CumulativeXP: 3015, PlotCap: 12},
	{Level: 9, CumulativeXP: 3970, PlotCap: 14},
	{Level: 10, CumulativeXP: 5160, PlotCap: 14},
	{Level: 11, CumulativeXP: 6650, PlotCap: 16},
	{Level: 12, CumulativeXP: 8515, PlotCap: 18},
	{Level: 13, CumulativeXP: 10845, PlotCap: 20},
	{Level: 14, CumulativeXP: 13755, PlotCap: 22},
	{Level: 15, CumulativeXP: 17395, PlotCap: 24},
	{Level: 16, CumulativeXP: 21940, PlotCap: 24},
}

var testUnlocks = []domain.PlotUnlockDef{
	{Index: 7, UnlockLevel: 3, Price: 300},
	{Index: 8, UnlockLevel: 3, Price: 450},
	{Index: 9, UnlockLevel: 5, Price: 700},
	{Index: 10, UnlockLevel: 5, Price: 1000},
	{Index: 11, UnlockLevel: 7, Price: 1500},
	{Index: 12, UnlockLevel: 7, Price: 2300},
	{Index: 13, UnlockLevel: 9, Price: 3400},
	{Index: 14, UnlockLevel: 9, Price: 5150},
	{Index: 15, UnlockLevel: 11, Price: 7700},
	{Index: 16, UnlockLevel: 11, Price: 11550},
	{Index: 17, UnlockLevel: 12, Price: 17300},
	{Index: 18, UnlockLevel: 12, Price: 25950},
	{Index: 19, UnlockLevel: 13, Price: 38900},
	{Index: 20, UnlockLevel: 13, Price: 58400},
	{Index: 21, UnlockLevel: 14, Price: 87550},
	{Index: 22, UnlockLevel: 14, Price: 131350},
	{Index: 23, UnlockLevel: 15, Price: 197050},
	{Index: 24, UnlockLevel: 15, Price: 295600},
}

func (e *testEnv) advance(d time.Duration) { e.clock = e.clock.Add(d) }

func requireCode(t *testing.T, err error, want int) {
	t.Helper()
	if err == nil {
		t.Fatalf("期望错误码 %d，实际成功", want)
	}
	var se *Error
	if !errors.As(err, &se) {
		t.Fatalf("期望业务错误，实际: %v", err)
	}
	if se.Code != want {
		t.Fatalf("期望错误码 %d，实际 %d (%s)", want, se.Code, se.Msg)
	}
}

func TestUnlockPlot(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	alice, _, _, _, _, err := env.auth.Login(ctx, "device-unlock", "Unlocker")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}

	// 等级 1 只能解锁前 6 块，第 7 块要求等级 3。
	_, err = env.farm.UnlockPlot(ctx, alice.ID, 6)
	requireCode(t, err, protocol.CodeForbidden)

	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		// 等级只由累计 XP 决定：450 XP = 3 级。
		a.Exp = 450
		a.Level = 3
		a.Coins = 500
		return nil
	}); err != nil {
		t.Fatalf("准备账号失败: %v", err)
	}

	// 第 7 块定稿价 300。
	result, err := env.farm.UnlockPlot(ctx, alice.ID, 6)
	if err != nil {
		t.Fatalf("解锁第 7 块失败: %v", err)
	}
	if result.Cost != 300 || result.Player.Coins != 200 || result.Player.PlotCount != 7 {
		t.Fatalf("解锁结算异常: cost=%d coins=%d plots=%d", result.Cost, result.Player.Coins, result.Player.PlotCount)
	}
	if result.Farm == nil || !result.Farm.Plots[6].Unlocked {
		t.Fatal("返回的农场未包含已解锁地块")
	}

	_, err = env.farm.UnlockPlot(ctx, alice.ID, 6)
	requireCode(t, err, protocol.CodeConflict)

	// 第 8 块定稿价 450，剩余 200 金币不足。
	_, err = env.farm.UnlockPlot(ctx, alice.ID, 7)
	requireCode(t, err, protocol.CodeNoCoins)

	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		// 1150 XP = 5 级。
		a.Exp = 1150
		a.Level = 5
		a.Coins = 1000
		return nil
	}); err != nil {
		t.Fatalf("准备账号失败: %v", err)
	}
	result, err = env.farm.UnlockPlot(ctx, alice.ID, 7)
	if err != nil {
		t.Fatalf("解锁第 8 块失败: %v", err)
	}
	if result.Cost != 450 || result.Player.Coins != 550 {
		t.Fatalf("第 8 块结算异常: cost=%d coins=%d", result.Cost, result.Player.Coins)
	}

	// 第 9 块要求 Lv5、价格 700，550 金币不足。
	_, err = env.farm.UnlockPlot(ctx, alice.ID, 8)
	requireCode(t, err, protocol.CodeNoCoins)
}

// 老账号的等级必须按累计 XP 重算，不能保留旧等级表下的超额等级。
func TestLoginRecomputesLevelFromXp(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	alice, _, _, _, _, err := env.auth.Login(ctx, "device-legacy", "Legacy")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	// 模拟旧数据：exp=61 却停留在 2 级（新表 61 XP 只够 1 级）。
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		a.Exp = 61
		a.Level = 2
		return nil
	}); err != nil {
		t.Fatalf("准备旧数据失败: %v", err)
	}

	reloaded, _, _, _, _, err := env.auth.Login(ctx, "device-legacy", "Legacy")
	if err != nil {
		t.Fatalf("重新登录失败: %v", err)
	}
	if reloaded.Level != 1 {
		t.Fatalf("61 XP 应校正为 1 级，实际 %d", reloaded.Level)
	}
	stored, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if stored.Level != 1 {
		t.Fatalf("校正后的等级应落库为 1，实际 %d", stored.Level)
	}
}

// 新手链：7 步按步实发合计 300 XP，且前 5 步能把玩家送到 Lv2。
func TestNewbieChainFlow(t *testing.T) {
	steps := []domain.QuestStepDef{
		{ID: "q1", Type: domain.QuestTypeHarvestCount, Target: 3, CropID: "wheat", Coins: 20, XP: 40},
		{ID: "q2", Type: domain.QuestTypePlant, Target: 6, Coins: 30, XP: 40},
		{ID: "q3", Type: domain.QuestTypeSell, Target: 10, Coins: 50, XP: 40},
		{ID: "q4", Type: domain.QuestTypeOrder, Target: 1, Coins: 80, XP: 60},
		{ID: "q5", Type: domain.QuestTypeHarvestCount, Target: 12, CropID: "wheat", Coins: 60, XP: 50},
		{ID: "q6", Type: domain.QuestTypePlant, Target: 1, CropID: "carrot", Coins: 40, XP: 40},
		{ID: "q7", Type: domain.QuestTypeHarvestCount, Target: 3, CropID: "carrot", Coins: 70, XP: 30},
	}
	env := newTestEnvWithQuest(t, steps)
	ctx := context.Background()

	alice, _, _, _, _, err := env.auth.Login(ctx, "device-quest", "新农")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	// 首单固定小麦 ×12 且不过期。
	first := alice.Orders[0]
	if len(first.Requirements) != 1 || first.Requirements[0].ItemID != "wheat" || first.Requirements[0].Qty != 12 {
		t.Fatalf("新手首单应为小麦 ×12，实际 %+v", first.Requirements)
	}
	if first.ExpiresAt != 0 {
		t.Fatalf("新手首单不应过期刷新，expires_at=%d", first.ExpiresAt)
	}
	env.advance(48 * time.Hour)
	orders, err := env.orders.List(ctx, alice.ID)
	if err != nil {
		t.Fatalf("订单列表失败: %v", err)
	}
	if orders[0].Status != domain.OrderStatusOpen {
		t.Fatalf("新手首单 48 小时后仍应可交付，实际 %s", orders[0].Status)
	}

	// 准备种子与产物。
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		a.Inventory["wheat_seed"] = 40
		a.Inventory["wheat"] = 24
		a.Inventory["carrot_seed"] = 5
		return nil
	}); err != nil {
		t.Fatalf("准备仓库失败: %v", err)
	}
	before, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}

	// 前 3 次小麦收获，一次收一块地算一次，凑齐第 1 步。
	for i := 0; i < 3; i++ {
		if _, err := env.farm.Plant(ctx, alice.ID, i, "wheat"); err != nil {
			t.Fatalf("播种失败: %v", err)
		}
		env.advance(11 * time.Second)
		if _, err := env.farm.Harvest(ctx, alice.ID, i); err != nil {
			t.Fatalf("收获失败: %v", err)
		}
	}
	// 再播 3 块，累计播种 6 块。
	for i := 3; i < 6; i++ {
		if _, err := env.farm.Plant(ctx, alice.ID, i, "wheat"); err != nil {
			t.Fatalf("播种失败: %v", err)
		}
	}
	// 出售 10 个（按件数累计）。
	if _, err := env.farm.Sell(ctx, alice.ID, "wheat", 10); err != nil {
		t.Fatalf("出售失败: %v", err)
	}
	// 交付首单。
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		a.Inventory["wheat"] = 12
		return nil
	}); err != nil {
		t.Fatalf("准备首单产物失败: %v", err)
	}
	if _, err := env.orders.Complete(ctx, alice.ID, first.ID); err != nil {
		t.Fatalf("交付订单失败: %v", err)
	}

	// 第 5 步：累计 12 次小麦收获（已收 3 次，再收 9 次）。
	for i := 0; i < 9; i++ {
		if _, err := env.farm.Plant(ctx, alice.ID, 0, "wheat"); err != nil {
			t.Fatalf("第 %d 次补种失败: %v", i, err)
		}
		env.advance(11 * time.Second)
		if _, err := env.farm.Harvest(ctx, alice.ID, 0); err != nil {
			t.Fatalf("第 %d 次收获失败: %v", i, err)
		}
	}

	acct, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != 5 {
		t.Fatalf("完成前 5 步后 quest_step 应为 5，实际 %d", acct.QuestStep)
	}
	if acct.Level < 2 {
		t.Fatalf("前 5 步应至少到 Lv2，实际 Lv%d（exp=%d）", acct.Level, acct.Exp)
	}

	// 第 6 步：播种胡萝卜。
	if _, err := env.farm.Plant(ctx, alice.ID, 2, "carrot"); err != nil {
		t.Fatalf("播种胡萝卜失败: %v", err)
	}
	// 第 7 步：收获 3 次胡萝卜（按收获事件次数，不按单位数）。
	for i := 0; i < 3; i++ {
		if i > 0 {
			if _, err := env.farm.Plant(ctx, alice.ID, 2, "carrot"); err != nil {
				t.Fatalf("第 %d 次补种胡萝卜失败: %v", i, err)
			}
		}
		env.advance(11 * time.Second)
		if _, err := env.farm.Harvest(ctx, alice.ID, 2); err != nil {
			t.Fatalf("第 %d 次收获胡萝卜失败: %v", i, err)
		}
	}
	acct, err = env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != len(steps) {
		t.Fatalf("新手链应全部完成，实际 %d/%d", acct.QuestStep, len(steps))
	}
	if acct.Coins < before.Coins+350 {
		t.Fatalf("新手链合计应发 350 金币，实际增加 %d", acct.Coins-before.Coins)
	}
	view, err := env.farm.Newbie(ctx, alice.ID)
	if err != nil {
		t.Fatalf("查询新手链失败: %v", err)
	}
	if view.GrantedXP != 300 || view.TotalXP != 300 {
		t.Fatalf("新手链总经验应为 300，实际 granted=%d total=%d", view.GrantedXP, view.TotalXP)
	}
}

// 回归：动作发生在轮到该步骤之前也必须计数，否则先卖后轮到 q3 会永久卡住。
func TestQuestCountsActionsBeforeStepIsCurrent(t *testing.T) {
	steps := []domain.QuestStepDef{
		{ID: "q1", Type: domain.QuestTypeHarvest, Target: 1, XP: 40},
		{ID: "q2", Type: domain.QuestTypePlant, Target: 1, XP: 40},
		{ID: "q3", Type: domain.QuestTypeSell, Target: 1, XP: 40},
		{ID: "q4", Type: domain.QuestTypeOrder, Target: 1, XP: 60},
		{ID: "q5", Type: domain.QuestTypeHarvestCount, Target: 12, CropID: "wheat", XP: 50},
		{ID: "q6", Type: domain.QuestTypePlant, Target: 1, CropID: "carrot", XP: 40},
		{ID: "q7", Type: domain.QuestTypeHarvestCount, Target: 3, CropID: "carrot", XP: 30},
	}
	env := newTestEnvWithQuest(t, steps)
	ctx := context.Background()

	alice, _, _, _, _, err := env.auth.Login(ctx, "device-quest-order", "顺序")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		a.Inventory["wheat"] = 3
		a.Inventory["wheat_seed"] = 20
		return nil
	}); err != nil {
		t.Fatalf("准备仓库失败: %v", err)
	}

	// q1：收获。
	if _, err := env.farm.Plant(ctx, alice.ID, 0, "wheat"); err != nil {
		t.Fatalf("播种失败: %v", err)
	}
	env.advance(11 * time.Second)
	if _, err := env.farm.Harvest(ctx, alice.ID, 0); err != nil {
		t.Fatalf("收获失败: %v", err)
	}

	// 此时当前步骤是 q2（播种），先出售：q3 尚未轮到，但必须计数。
	if _, err := env.farm.Sell(ctx, alice.ID, "wheat", 1); err != nil {
		t.Fatalf("出售失败: %v", err)
	}

	// 播种完成 q2 后，q3 应凭已累计的出售次数立刻补齐。
	if _, err := env.farm.Plant(ctx, alice.ID, 1, "wheat"); err != nil {
		t.Fatalf("播种失败: %v", err)
	}
	acct, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != 3 {
		t.Fatalf("先出售后播种，q3 应补齐到第 3 步，实际 %d", acct.QuestStep)
	}
	if acct.Exp < 120 {
		t.Fatalf("前 3 步应实发 120 XP（另加收获经验），实际 %d", acct.Exp)
	}

	// q4：完成订单。已有首单小麦 ×12，补足后交付。
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		a.Inventory["wheat"] = 20
		return nil
	}); err != nil {
		t.Fatalf("准备仓库失败: %v", err)
	}
	if _, err := env.orders.Complete(ctx, alice.ID, alice.Orders[0].ID); err != nil {
		t.Fatalf("交付订单失败: %v", err)
	}
	acct, err = env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if acct.QuestStep != 4 {
		t.Fatalf("交付订单后 q4 应完成，实际 %d", acct.QuestStep)
	}
}

// 种子商店：列表按等级过滤，购买校验等级/金币，价格只认服务端配置。
func TestSeedShop(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	alice, _, _, _, _, err := env.auth.Login(ctx, "device-shop", "买家")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}

	offers, err := env.shop.Seeds(ctx, alice.ID)
	if err != nil {
		t.Fatalf("查商店失败: %v", err)
	}
	if len(offers) != 1 || offers[0].CropID != "wheat" || offers[0].Price != 6 {
		t.Fatalf("Lv1 只应看到小麦种子（6 金币），实际 %+v", offers)
	}

	result, err := env.shop.BuySeeds(ctx, alice.ID, "wheat", 2)
	if err != nil {
		t.Fatalf("购买失败: %v", err)
	}
	if result.Bought == nil || result.Bought.UnitPrice != 6 || result.Bought.Cost != 12 {
		t.Fatalf("购买结算错误: %+v", result.Bought)
	}
	if result.Player.Coins != 88 {
		t.Fatalf("金币应为 88，实际 %d", result.Player.Coins)
	}
	if qty := inventoryQty(result.Inventory, "wheat_seed"); qty != 7 {
		t.Fatalf("小麦种子应为 7，实际 %d", qty)
	}

	// 未解锁作物（胡萝卜需 Lv2）
	if _, err := env.shop.BuySeeds(ctx, alice.ID, "carrot", 1); err == nil {
		t.Fatal("未解锁作物购买应失败")
	} else {
		requireCode(t, err, protocol.CodeForbidden)
	}
	// 金币不足
	if _, err := env.shop.BuySeeds(ctx, alice.ID, "wheat", 100); err == nil {
		t.Fatal("金币不足应失败")
	} else {
		requireCode(t, err, protocol.CodeNoCoins)
	}
	// 非法数量与未知作物
	_, err = env.shop.BuySeeds(ctx, alice.ID, "wheat", 0)
	requireCode(t, err, protocol.CodeInvalidParam)
	_, err = env.shop.BuySeeds(ctx, alice.ID, "not_exist", 1)
	requireCode(t, err, protocol.CodeInvalidParam)

	// 升到 2 级后胡萝卜种子应出现在列表里。
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		a.Exp = 200
		return nil
	}); err != nil {
		t.Fatalf("准备等级失败: %v", err)
	}
	offers, err = env.shop.Seeds(ctx, alice.ID)
	if err != nil {
		t.Fatalf("查商店失败: %v", err)
	}
	if len(offers) != 2 {
		t.Fatalf("Lv2 应看到 2 种种子，实际 %+v", offers)
	}
}

// 启动经验：创建账号时写入一次，重复登录不再发放，不占新手链步骤。
func TestStarterXPOnlyAtCreation(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	giftAuth := NewAuthService(env.store, AccountDefaults{
		Coins: 100, InitialPlots: 6, MaxPlots: 24,
		InitialInventory: []domain.ItemQty{{ItemID: "wheat_seed", Qty: 5}},
		Levels:           testLevels,
		StarterXP:        60,
	}, env.orders, env.cache, time.Hour)
	giftAuth.now = func() time.Time { return env.clock }

	first, _, _, created, gift, err := giftAuth.Login(ctx, "device-gift", "礼包")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if !created || gift != 60 {
		t.Fatalf("创建账号应写入 60 XP 启动经验，created=%v starter=%d", created, gift)
	}
	if first.Exp != 60 {
		t.Fatalf("登录后经验应为 60，实际 %d", first.Exp)
	}
	if first.Level != 1 {
		t.Fatalf("60 XP 仍应是 1 级，实际 %d", first.Level)
	}

	second, _, _, _, gift2, err := giftAuth.Login(ctx, "device-gift", "礼包")
	if err != nil {
		t.Fatalf("二次登录失败: %v", err)
	}
	if gift2 != 0 || second.Exp != 60 {
		t.Fatalf("启动经验不应重复发放：starter=%d exp=%d", gift2, second.Exp)
	}
	if second.Coins != first.Coins || second.PlotCount == 0 {
		t.Fatalf("重复登录不应重置账号：coins=%d plots=%d", second.Coins, second.PlotCount)
	}
	// 礼包不计入新手链进度。
	if second.QuestStep != 0 {
		t.Fatalf("登录礼包不应推进新手链，实际 quest_step=%d", second.QuestStep)
	}
}

func TestStealDailyAttemptsAndReset(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	env.farm.opts.DailyAttempts = 1
	env.farm.opts.DailyResetHour = 4
	env.farm.opts.Neighbors.Location = time.UTC
	alice, _, _, _, _, err := env.auth.Login(ctx, "device-daily-alice", "Alice")
	if err != nil {
		t.Fatalf("Alice 登录失败: %v", err)
	}
	bob, _, _, _, _, err := env.auth.Login(ctx, "device-daily-bob", "Bob")
	if err != nil {
		t.Fatalf("Bob 登录失败: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := env.farm.Plant(ctx, alice.ID, i, "wheat"); err != nil {
			t.Fatalf("播种失败: %v", err)
		}
	}
	env.advance(11 * time.Second)

	stolen, err := env.farm.Steal(ctx, bob.ID, alice.ID, 0)
	if err != nil {
		t.Fatalf("第一次偷菜失败: %v", err)
	}
	if stolen.StealAttempts == nil || stolen.StealAttempts.Used != 1 || stolen.StealAttempts.Remaining != 0 || stolen.StealAttempts.Limit != 1 {
		t.Fatalf("偷菜响应次数错误: %+v", stolen.StealAttempts)
	}
	farm, err := env.farm.Snapshot(ctx, bob.ID)
	if err != nil {
		t.Fatalf("读取农场失败: %v", err)
	}
	if farm.StealAttempts == nil || farm.StealAttempts.Used != 1 || farm.StealAttempts.Remaining != 0 {
		t.Fatalf("农场视图次数错误: %+v", farm.StealAttempts)
	}

	env.advance(6 * time.Second)
	_, err = env.farm.Steal(ctx, bob.ID, alice.ID, 1)
	requireCode(t, err, protocol.CodeRateLimited)
	e, ok := err.(*Error)
	if !ok {
		t.Fatalf("次数用完应返回业务错误，实际 %T", err)
	}
	attempts, ok := e.Data.(StealAttemptsErrorData)
	if !ok || attempts.StealAttempts == nil || attempts.StealAttempts.Remaining != 0 || attempts.StealAttempts.Used != 1 {
		t.Fatalf("次数用完响应数据错误: %+v", e.Data)
	}

	// 跨过 04:00 游戏日后次数重置。
	env.advance(24 * time.Hour)
	again, err := env.farm.Steal(ctx, bob.ID, alice.ID, 1)
	if err != nil {
		t.Fatalf("次日偷菜应成功: %v", err)
	}
	if again.StealAttempts == nil || again.StealAttempts.Used != 1 || again.StealAttempts.Remaining != 0 {
		t.Fatalf("次日次数错误: %+v", again.StealAttempts)
	}
}

func TestFarmFlowAndSteal(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	alice, _, _, created, _, err := env.auth.Login(ctx, "device-alice", "Alice")
	if err != nil {
		t.Fatalf("Alice 登录失败: %v", err)
	}
	if !created {
		t.Fatal("首次登录应创建账号")
	}
	if alice.Coins != 100 || alice.PlotCount != 6 || len(alice.Plots) != 24 {
		t.Fatalf("初始账号数据不符合预期: coins=%d plots=%d/%d", alice.Coins, alice.PlotCount, len(alice.Plots))
	}
	unlocked := 0
	for _, p := range alice.Plots {
		if p.Unlocked {
			unlocked++
		}
	}
	if unlocked != 6 {
		t.Fatalf("初始应解锁 6 块，实际 %d", unlocked)
	}
	if alice.Inventory["wheat_seed"] != 5 {
		t.Fatalf("初始种子数量错误: %d", alice.Inventory["wheat_seed"])
	}
	if len(alice.Orders) != 3 {
		t.Fatalf("初始订单数量错误: %d", len(alice.Orders))
	}

	planted, err := env.farm.Plant(ctx, alice.ID, 0, "wheat")
	if err != nil {
		t.Fatalf("播种失败: %v", err)
	}
	if planted.Farm.Plots[0].State != domain.PlotStateGrowing {
		t.Fatalf("播种后状态错误: %s", planted.Farm.Plots[0].State)
	}
	if planted.Farm.Player.ID != alice.ID {
		t.Fatal("返回的玩家信息不匹配")
	}
	if got := planted.Farm.Inventory; len(got) != 1 || got[0].Qty != 4 {
		t.Fatalf("种子应扣减为 4，实际: %+v", got)
	}

	_, err = env.farm.Harvest(ctx, alice.ID, 0)
	requireCode(t, err, protocol.CodeConflict)

	env.advance(11 * time.Second)
	harvested, err := env.farm.Harvest(ctx, alice.ID, 0)
	if err != nil {
		t.Fatalf("收获失败: %v", err)
	}
	if len(harvested.Gained) != 1 || harvested.Gained[0].Qty != 4 || harvested.Gained[0].ItemID != "wheat" {
		t.Fatalf("收获产出错误: %+v", harvested.Gained)
	}
	if harvested.Farm.Plots[0].State != domain.PlotStateEmpty {
		t.Fatal("收获后地块应清空")
	}
	if harvested.Player.Exp != 1 {
		t.Fatalf("经验结算错误: %d", harvested.Player.Exp)
	}

	bob, _, _, _, _, err := env.auth.Login(ctx, "device-bob", "Bob")
	if err != nil {
		t.Fatalf("Bob 登录失败: %v", err)
	}

	// Alice 再种两块地，等待成熟供 Bob 偷取。
	if _, err := env.farm.Plant(ctx, alice.ID, 0, "wheat"); err != nil {
		t.Fatalf("Alice 第二次播种失败: %v", err)
	}
	if _, err := env.farm.Plant(ctx, alice.ID, 1, "wheat"); err != nil {
		t.Fatalf("Alice 第二块地播种失败: %v", err)
	}
	env.advance(11 * time.Second)

	visit, err := env.farm.Visit(ctx, bob.ID, alice.ID)
	if err != nil {
		t.Fatalf("拜访失败: %v", err)
	}
	if !visit.Plots[0].Stealable || visit.Plots[0].State != domain.PlotStateRipe {
		t.Fatalf("成熟地块应可偷: %+v", visit.Plots[0])
	}
	if visit.Plots[0].AlreadyStolen {
		t.Fatal("首次拜访不应标记已偷")
	}

	// 偷空地失败不应消耗冷却：紧接着偷成熟地块仍能成功。
	_, err = env.farm.Steal(ctx, bob.ID, alice.ID, 2)
	requireCode(t, err, protocol.CodeConflict)

	stolen, err := env.farm.Steal(ctx, bob.ID, alice.ID, 0)
	if err != nil {
		t.Fatalf("偷菜失败: %v", err)
	}
	if stolen.Steal == nil || stolen.Steal.Qty != 1 || stolen.Steal.VictimID != alice.ID {
		t.Fatalf("偷菜结果错误: %+v", stolen.Steal)
	}
	if len(stolen.Gained) != 1 || stolen.Gained[0].Qty != 1 {
		t.Fatalf("偷菜收益错误: %+v", stolen.Gained)
	}

	// 成功偷菜后才进入冷却，冷却期内再次发起会被限流（防脚本刷接口）。
	_, err = env.farm.Steal(ctx, bob.ID, alice.ID, 3)
	requireCode(t, err, protocol.CodeRateLimited)

	// 冷却结束后重复偷同一地块属于业务失败，失败不占用新的冷却。
	env.advance(6 * time.Second)
	_, err = env.farm.Steal(ctx, bob.ID, alice.ID, 0)
	requireCode(t, err, protocol.CodeConflict)

	// 上一步失败已退还冷却，立刻偷另一块地即可成功，无需再等 5 秒。
	if _, err := env.farm.Steal(ctx, bob.ID, alice.ID, 1); err != nil {
		t.Fatalf("失败退还冷却后应立即可以偷菜: %v", err)
	}

	// Alice 收获被偷过的地块，产量应为封盘值 4 - 1 = 3。
	aliceHarvest, err := env.farm.Harvest(ctx, alice.ID, 0)
	if err != nil {
		t.Fatalf("Alice 收获失败: %v", err)
	}
	if len(aliceHarvest.Gained) != 1 || aliceHarvest.Gained[0].Qty != 3 {
		t.Fatalf("被偷后的产量错误: %+v", aliceHarvest.Gained)
	}
	if aliceHarvest.Player.Exp != 2 {
		t.Fatalf("经验累计错误: %d", aliceHarvest.Player.Exp)
	}

	victimRecords, err := env.farm.StealRecords(ctx, alice.ID, "victim", 10)
	if err != nil || len(victimRecords) != 2 {
		t.Fatalf("受害记录数量错误: %d, err=%v", len(victimRecords), err)
	}
	thiefRecords, err := env.farm.StealRecords(ctx, bob.ID, "thief", 10)
	if err != nil || len(thiefRecords) != 2 {
		t.Fatalf("小偷记录数量错误: %d, err=%v", len(thiefRecords), err)
	}

	// 自己偷自己应被拒绝。
	_, err = env.farm.Steal(ctx, alice.ID, alice.ID, 1)
	requireCode(t, err, protocol.CodeForbidden)
}

func TestOrderCompletionIsAtomic(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	alice, _, _, _, _, err := env.auth.Login(ctx, "device-order", "Alice")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	order := alice.Orders[0]

	// 补齐订单所需物品，模拟玩家收获后的仓库。
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		acct, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		for _, req := range order.Requirements {
			acct.Inventory[req.ItemID] = req.Qty
		}
		return nil
	}); err != nil {
		t.Fatalf("准备仓库失败: %v", err)
	}

	result, err := env.orders.Complete(ctx, alice.ID, order.ID)
	if err != nil {
		t.Fatalf("交付订单失败: %v", err)
	}
	if result.Order == nil || result.Order.Status != domain.OrderStatusCompleted {
		t.Fatalf("订单状态错误: %+v", result.Order)
	}
	if result.Player.Coins != 119 {
		t.Fatalf("金币奖励错误: %d", result.Player.Coins)
	}
	if result.Player.Exp != 2 {
		t.Fatalf("经验奖励错误: %d", result.Player.Exp)
	}
	for _, req := range order.Requirements {
		if result.Inventory != nil && inventoryQty(result.Inventory, req.ItemID) != 0 {
			t.Fatalf("订单需求 %s 未扣干净", req.ItemID)
		}
	}

	// 重复提交同一订单必须失败，且不重复发奖。
	_, err = env.orders.Complete(ctx, alice.ID, order.ID)
	requireCode(t, err, protocol.CodeConflict)

	orders, err := env.orders.List(ctx, alice.ID)
	if err != nil {
		t.Fatalf("订单列表失败: %v", err)
	}
	open := 0
	for _, o := range orders {
		if o.Status == domain.OrderStatusOpen {
			open++
		}
	}
	if open != 3 {
		t.Fatalf("补单后待接订单应为 3，实际 %d", open)
	}
}

func TestSellWarehouseItem(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	alice, _, _, _, _, err := env.auth.Login(ctx, "device-sell", "Seller")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		a.Inventory["wheat"] = 5
		return nil
	}); err != nil {
		t.Fatalf("准备仓库失败: %v", err)
	}

	// 售价由服务端按作物配置结算：小麦 3 金币/个。
	result, err := env.farm.Sell(ctx, alice.ID, "wheat", 4)
	if err != nil {
		t.Fatalf("出售失败: %v", err)
	}
	if result.Sold == nil || result.Sold.UnitPrice != 3 || result.Sold.Coins != 12 {
		t.Fatalf("出售结算错误: %+v", result.Sold)
	}
	if result.Player.Coins != 112 {
		t.Fatalf("金币结算错误: %d", result.Player.Coins)
	}
	if qty := inventoryQty(result.Inventory, "wheat"); qty != 1 {
		t.Fatalf("出售后剩余应为 1，实际 %d", qty)
	}

	// 数量超过库存应拒绝，且不扣物品。
	_, err = env.farm.Sell(ctx, alice.ID, "wheat", 2)
	requireCode(t, err, protocol.CodeInsufficient)

	// 种子等不可出售物品直接拒绝。
	_, err = env.farm.Sell(ctx, alice.ID, "wheat_seed", 1)
	requireCode(t, err, protocol.CodeInvalidParam)

	_, err = env.farm.Sell(ctx, alice.ID, "wheat", 0)
	requireCode(t, err, protocol.CodeInvalidParam)
}

func inventoryQty(items []InventoryItem, itemID string) int64 {
	for _, item := range items {
		if item.ItemID == itemID {
			return item.Qty
		}
	}
	return 0
}

// 订单过期（策划 0.5.2）：TTL 与绝对刷新点相互独立。
// 到期即移除槽位、不立即补单，只在下个刷新点（UTC 0/6/12/18）统一补满；过期不处罚已交付部分。
func TestOrderExpiryRefillsOnlyAtRefreshPoint(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	env.orders.opts.TTL = 2 * time.Hour
	env.orders.opts.ExpiringSoon = time.Hour
	env.orders.opts.FirstOrder = OrderFirstOptions{
		Enabled: true, CropID: "wheat", Qty: 12, PersistentUntilStep: 4,
	}

	alice, _, _, _, _, err := env.auth.Login(ctx, "device-order-ttl", "过期测试")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	orders, err := env.orders.List(ctx, alice.ID)
	if err != nil {
		t.Fatalf("订单列表失败: %v", err)
	}
	if len(orders) != 3 {
		t.Fatalf("初始应有 3 张订单，实际 %d", len(orders))
	}

	// 01:30：普通订单还剩 30 分钟，应进入倒计时窗口；首单不刷新、不提示。
	env.advance(90 * time.Minute)
	orders, err = env.orders.List(ctx, alice.ID)
	if err != nil {
		t.Fatalf("订单列表失败: %v", err)
	}
	var normal *OrderView
	for i := range orders {
		if orders[i].ExpiresAt > 0 {
			normal = &orders[i]
			break
		}
	}
	if normal == nil {
		t.Fatal("应存在带有效期的普通订单")
	}
	if normal.RemainingSeconds != 1800 {
		t.Fatalf("剩余秒数应为 1800，实际 %d", normal.RemainingSeconds)
	}
	if !normal.ExpiringSoon {
		t.Fatal("到期前 30 分钟应标记 expiring_soon")
	}

	before, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}

	// 02:30：两张普通单过期，槽位移除且不立即补单（最近刷新点是 00:00）。
	env.advance(time.Hour)
	orders, err = env.orders.List(ctx, alice.ID)
	if err != nil {
		t.Fatalf("订单列表失败: %v", err)
	}
	if got := countOpenOrders(orders); got != 1 {
		t.Fatalf("过期后应只剩首单，实际 open=%d", got)
	}
	for _, o := range orders {
		if o.ExpiresAt > 0 {
			t.Fatalf("过期订单应从槽位移除，实际仍有 expires_at=%d", o.ExpiresAt)
		}
	}

	// 已交付部分不处罚：金币、经验、仓库都不因过期变化。
	after, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if after.Coins != before.Coins || after.Exp != before.Exp {
		t.Fatalf("过期不应处罚：金币 %d→%d，经验 %d→%d", before.Coins, after.Coins, before.Exp, after.Exp)
	}
	for itemID, qty := range before.Inventory {
		if after.Inventory[itemID] != qty {
			t.Fatalf("过期不应回收物品：%s %d→%d", itemID, qty, after.Inventory[itemID])
		}
	}

	// 05:59：仍不到刷新点，不补单。
	env.advance(3*time.Hour + 29*time.Minute)
	orders, err = env.orders.List(ctx, alice.ID)
	if err != nil {
		t.Fatalf("订单列表失败: %v", err)
	}
	if got := countOpenOrders(orders); got != 1 {
		t.Fatalf("刷新点前不应补单，实际 open=%d", got)
	}

	// 06:00:30：到刷新点，统一补满到 3 张。
	env.advance(90 * time.Second)
	orders, err = env.orders.List(ctx, alice.ID)
	if err != nil {
		t.Fatalf("订单列表失败: %v", err)
	}
	if got := countOpenOrders(orders); got != 3 {
		t.Fatalf("刷新点应补满到 3 张，实际 open=%d", got)
	}
	// 重复读取不重复补单（刷新幂等，不累加时间）。
	if orders, err = env.orders.List(ctx, alice.ID); err != nil {
		t.Fatalf("订单列表失败: %v", err)
	}
	if got := countOpenOrders(orders); got != 3 {
		t.Fatalf("重复读取不应重复补单，实际 open=%d", got)
	}
	stored, err := env.store.GetAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	wantTick := time.Date(2026, 1, 1, 6, 0, 0, 0, time.UTC).UnixMilli()
	if stored.LastRefillPoint != wantTick {
		t.Fatalf("刷新点应落库为 %d，实际 %d", wantTick, stored.LastRefillPoint)
	}
}

// 新手首单：不参与刷新替换，新手链第 4 步完成后从槽位移除。
func TestFirstOrderRemovedAfterTutorialStep(t *testing.T) {
	steps := []domain.QuestStepDef{
		{ID: "q1", Type: domain.QuestTypeHarvest, Target: 1, XP: 40},
		{ID: "q2", Type: domain.QuestTypePlant, Target: 1, XP: 40},
		{ID: "q3", Type: domain.QuestTypeSell, Target: 1, XP: 40},
		{ID: "q4", Type: domain.QuestTypeOrder, Target: 1, XP: 60},
	}
	env := newTestEnvWithQuest(t, steps)
	ctx := context.Background()
	alice, _, _, _, _, err := env.auth.Login(ctx, "device-first-order", "首单")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	orders, err := env.orders.List(ctx, alice.ID)
	if err != nil {
		t.Fatalf("订单列表失败: %v", err)
	}
	if len(orders) != 3 {
		t.Fatalf("首单应占 0 号槽位、总计 3 张，实际 %d", len(orders))
	}
	firstID := ""
	for _, o := range orders {
		if o.ExpiresAt == 0 {
			firstID = o.ID
			if len(o.Requirements) != 1 || o.Requirements[0].Qty != 12 || o.RewardCoins != 58 {
				t.Fatalf("首单内容应为小麦 ×12 / 58 币，实际 %+v", o)
			}
		}
	}
	if firstID == "" {
		t.Fatal("应存在不刷新的新手首单")
	}

	// 直接推进到第 4 步（模拟完成前 4 步），下一次读取即移除首单。
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, alice.ID)
		if err != nil {
			return err
		}
		a.QuestStep = 4
		return nil
	}); err != nil {
		t.Fatalf("推进新手链失败: %v", err)
	}
	orders, err = env.orders.List(ctx, alice.ID)
	if err != nil {
		t.Fatalf("订单列表失败: %v", err)
	}
	for _, o := range orders {
		if o.ID == firstID {
			t.Fatal("新手链第 4 步完成后首单应被移除")
		}
	}
	// 交付补单逻辑保持 3 张可接单：首单移除后由刷新点/交付补齐，这里只断言不会超过槽位数。
	if got := countOpenOrders(orders); got > 3 {
		t.Fatalf("可接单数量不应超过 3，实际 %d", got)
	}
}

func countOpenOrders(orders []OrderView) int {
	n := 0
	for _, o := range orders {
		if o.Status == domain.OrderStatusOpen {
			n++
		}
	}
	return n
}
