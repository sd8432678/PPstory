package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ppstory/server/internal/config"
	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/stage2"
	"github.com/ppstory/server/internal/store"
	"github.com/ppstory/server/internal/store/memory"
)

func tribeEnv(t *testing.T) (*TribeService, store.Store, *game.Catalog) {
	t.Helper()
	cfg, err := config.Load("../../config/config.json")
	if err != nil {
		t.Fatalf("加载阶段 1 配置失败: %v", err)
	}
	catalog, err := game.NewCatalog(cfg.Game.Crops, cfg.Game.Items)
	if err != nil {
		t.Fatalf("构建作物目录失败: %v", err)
	}
	s2, err := stage2.Load("../../config/stage2_config.json")
	if err != nil {
		t.Fatalf("加载阶段 2 配置失败: %v", err)
	}
	st := memory.New()
	svc := NewTribeService(st, catalog, s2, time.FixedZone("CST", 8*3600))
	return svc, st, catalog
}

func newPlayer(t *testing.T, st store.Store, nickname string, level int, coins int64) *domain.Account {
	t.Helper()
	acct, _, err := st.GetOrCreateAccount(context.Background(), "dev_"+nickname, nickname, func(a *domain.Account) error {
		a.Nickname = nickname
		a.Level = level
		a.Coins = coins
		a.Inventory = map[string]int64{"wheat_seed": 99}
		a.Plots = []domain.Plot{{Index: 0, Unlocked: true, State: domain.PlotStateEmpty}}
		return nil
	})
	if err != nil {
		t.Fatalf("创建测试账号失败: %v", err)
	}
	return acct
}

func codeOf(err error) int {
	var se *Error
	if errors.As(err, &se) {
		return se.Code
	}
	return 0
}

func setupTribe(t *testing.T, members int) (*TribeService, store.Store, *game.Catalog, []*domain.Account) {
	t.Helper()
	svc, st, catalog := tribeEnv(t)
	leader := newPlayer(t, st, "leader_"+t.Name(), 10, 10000)
	if _, err := svc.Create(context.Background(), leader.ID, fmt.Sprintf("部%d", time.Now().UnixNano()%1000000), "TEST"); err != nil {
		t.Fatalf("创建部落失败: %v", err)
	}
	accts := []*domain.Account{leader}
	for i := 1; i < members; i++ {
		p := newPlayer(t, st, "member"+string(rune('a'+i))+"_"+t.Name(), 6, 1000)
		tribe, _ := st.GetTribe(context.Background(), mustTribeID(t, st, leader.ID))
		if _, err := svc.Join(context.Background(), p.ID, tribe.ID); err != nil {
			t.Fatalf("加入部落失败: %v", err)
		}
		accts = append(accts, p)
	}
	return svc, st, catalog, accts
}

func mustTribeID(t *testing.T, st store.Store, accountID string) int64 {
	t.Helper()
	acct, err := st.GetAccount(context.Background(), accountID)
	if err != nil || acct.TribeID == 0 {
		t.Fatalf("读取账号部落失败: %v", err)
	}
	return acct.TribeID
}

func TestTribeCreateJoinLeaveCooldown(t *testing.T) {
	svc, st, _, accts := setupTribe(t, 3)
	leader := accts[0]
	ctx := context.Background()

	ov, err := svc.Overview(ctx, leader.ID)
	if err != nil || !ov.InTribe || ov.Tribe.MemberCount != 3 || !ov.Tribe.Active {
		t.Fatalf("概览不符合预期: %+v err=%v", ov, err)
	}
	acct, _ := st.GetAccount(ctx, leader.ID)
	if acct.Coins != 7000 {
		t.Fatalf("创建应扣 3000 金币，实际余额 %d", acct.Coins)
	}

	// 重名创建被拒 2103。
	other := newPlayer(t, st, "other_"+t.Name(), 10, 10000)
	if _, err := svc.Create(ctx, other.ID, ov.Tribe.Name, "OTHR"); codeOf(err) != 2103 {
		t.Fatalf("重名创建应返回 2103，实际 %v", err)
	}

	// 族长不能直接退出 2109。
	if err := svc.Leave(ctx, leader.ID); codeOf(err) != 2109 {
		t.Fatalf("族长退出应返回 2109，实际 %v", err)
	}
	// 普通成员退出后进入冷却，立即再加入被拒 2110。
	if err := svc.Leave(ctx, accts[1].ID); err != nil {
		t.Fatalf("成员退出失败: %v", err)
	}
	if _, err := svc.Join(ctx, accts[1].ID, mustTribeID(t, st, leader.ID)); codeOf(err) != 2110 {
		t.Fatalf("冷却期加入应返回 2110，实际 %v", err)
	}
}

func TestTribeTransferAndDisband(t *testing.T) {
	svc, st, _, accts := setupTribe(t, 3)
	ctx := context.Background()
	leader, heir := accts[0], accts[1]

	// 非族长不能转让。
	if err := svc.Transfer(ctx, accts[2].ID, leader.ID); codeOf(err) != 2109 {
		t.Fatalf("非族长转让应返回 2109，实际 %v", err)
	}
	if err := svc.Transfer(ctx, leader.ID, heir.ID); err != nil {
		t.Fatalf("转让族长失败: %v", err)
	}
	m, _ := st.GetTribeMember(ctx, mustTribeID(t, st, heir.ID), heir.ID)
	if m.Role != "leader" {
		t.Fatalf("转让后角色应为 leader，实际 %s", m.Role)
	}
	tribeID := mustTribeID(t, st, heir.ID)
	if err := svc.Disband(ctx, heir.ID); err != nil {
		t.Fatalf("解散失败: %v", err)
	}
	if _, err := st.GetTribe(ctx, tribeID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("解散后部落应不存在，实际 err=%v", err)
	}
	for _, a := range accts {
		acct, _ := st.GetAccount(ctx, a.ID)
		if acct.TribeID != 0 {
			t.Fatalf("解散后成员 %s 仍绑定部落 %d", a.ID, acct.TribeID)
		}
	}
	if _, err := svc.Join(ctx, accts[2].ID, tribeID); codeOf(err) != 2101 {
		t.Fatalf("加入已解散部落应返回 2101，实际 %v", err)
	}
}

func TestTribeDailyConsumeAtomic(t *testing.T) {
	_, st, _, accts := setupTribe(t, 3)
	ctx := context.Background()
	tribeID := mustTribeID(t, st, accts[0].ID)
	day := time.Now().UnixMilli()
	const workers = 20
	var ok, conflict int64
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := st.ConsumeTribeAid(ctx, tribeID, accts[0].ID, day, "harvest", 5, 3, 10, time.Now().UnixMilli())
			if err == nil {
				atomic.AddInt64(&ok, 1)
			} else if errors.Is(err, store.ErrConflict) {
				atomic.AddInt64(&conflict, 1)
			}
		}()
	}
	wg.Wait()
	if ok != 5 || conflict != workers-5 {
		t.Fatalf("并发扣减应恰好成功 5 次，实际 ok=%d conflict=%d", ok, conflict)
	}
	d, _ := st.GetTribeDaily(ctx, tribeID, accts[0].ID, day)
	if d.XPUsed != 10 {
		t.Fatalf("XP 应被封顶在 10，实际 %d", d.XPUsed)
	}
}

func TestTribeOrdersIdempotentAndSettlement(t *testing.T) {
	svc, st, _, accts := setupTribe(t, 3)
	ctx := context.Background()

	first, err := svc.Orders(ctx, accts[0].ID)
	if err != nil {
		t.Fatalf("读取本周订单失败: %v", err)
	}
	if len(first.Orders) != 3 {
		t.Fatalf("Lv1 每周应 3 单，实际 %d", len(first.Orders))
	}
	second, _ := svc.Orders(ctx, accts[0].ID)
	for i := range first.Orders {
		if first.Orders[i].ID != second.Orders[i].ID {
			t.Fatalf("同周重复读取不应生成新订单: %s != %s", first.Orders[i].ID, second.Orders[i].ID)
		}
	}
	// 跨周生成新订单。
	svc.now = func() time.Time { return time.Now().AddDate(0, 0, 7) }
	third, _ := svc.Orders(ctx, accts[0].ID)
	if third.WeekStartAt == first.WeekStartAt || third.Orders[0].ID == first.Orders[0].ID {
		t.Fatalf("跨周应生成新的 week_start_at 与订单")
	}
	svc.now = time.Now

	order := first.Orders[0]
	itemID := order.Requirements[0].ItemID
	required := order.Requirements[0].Qty
	for _, a := range accts {
		if err := st.Update(ctx, func(tx store.Tx) error {
			cur, err := tx.Account(ctx, a.ID)
			if err != nil {
				return err
			}
			cur.Inventory[itemID] = required
			return nil
		}); err != nil {
			t.Fatalf("预置库存失败: %v", err)
		}
	}
	split := []int64{required * 3 / 10, required * 3 / 10, 0}
	split[2] = required - split[0] - split[1]
	var last *TribeDeliverResult
	for i, a := range accts {
		res, err := svc.Deliver(ctx, a.ID, order.ID, []domain.ItemQty{{ItemID: itemID, Qty: split[i]}})
		if err != nil {
			t.Fatalf("第 %d 人交付失败: %v", i+1, err)
		}
		last = res
	}
	if len(last.Allocations) != 3 || last.Order.Status != "settled" {
		t.Fatalf("满额后应 3 人结算，实际 allocations=%d status=%s", len(last.Allocations), last.Order.Status)
	}
	var coins int64
	for _, a := range last.Allocations {
		coins += a.RewardCoins
	}
	if coins > order.RewardPreview.TotalCoins {
		t.Fatalf("分配金币不能超过总奖励：%d > %d", coins, order.RewardPreview.TotalCoins)
	}
	tribe, _ := st.GetTribe(ctx, mustTribeID(t, st, accts[0].ID))
	if tribe.ContributionPoints != 100 {
		t.Fatalf("结算后部落 TP 应为 100，实际 %d", tribe.ContributionPoints)
	}
}

func TestTribeOrderShareCapAndContributors(t *testing.T) {
	svc, st, _, accts := setupTribe(t, 6)
	ctx := context.Background()
	orders, err := svc.Orders(ctx, accts[0].ID)
	if err != nil {
		t.Fatalf("读取订单失败: %v", err)
	}
	order := orders.Orders[0]
	itemID := order.Requirements[0].ItemID
	required := order.Requirements[0].Qty
	give := func(a *domain.Account) {
		_ = st.Update(ctx, func(tx store.Tx) error {
			cur, err := tx.Account(ctx, a.ID)
			if err != nil {
				return err
			}
			cur.Inventory[itemID] = required
			return nil
		})
	}

	// 单成员超过 60% 上限直接拒绝。
	give(accts[0])
	if _, err := svc.Deliver(ctx, accts[0].ID, order.ID, []domain.ItemQty{{ItemID: itemID, Qty: required * 7 / 10}}); codeOf(err) != 2120 {
		t.Fatalf("超过 60%% 应返回 2120，实际 %v", err)
	}

	// T6c：两人各 50% 交满时，贡献人数只有 2 < 3，最后一笔被拒。
	give(accts[0])
	if _, err := svc.Deliver(ctx, accts[0].ID, order.ID, []domain.ItemQty{{ItemID: itemID, Qty: required / 2}}); err != nil {
		t.Fatalf("50%% 交付失败: %v", err)
	}
	give(accts[1])
	if _, err := svc.Deliver(ctx, accts[1].ID, order.ID, []domain.ItemQty{{ItemID: itemID, Qty: required / 2}}); codeOf(err) != 2120 {
		t.Fatalf("贡献人数不足应返回 2120，实际 %v", err)
	}
}

func TestTribeOrderSettledViewConsistent(t *testing.T) {
	svc, st, _, accts := setupTribe(t, 3)
	ctx := context.Background()
	orders, err := svc.Orders(ctx, accts[0].ID)
	if err != nil || len(orders.Orders) == 0 {
		t.Fatalf("读取订单失败: %v", err)
	}
	order := orders.Orders[0]
	itemID := order.Requirements[0].ItemID
	total := order.Requirements[0].Qty
	parts := []int64{total * 6 / 10, total / 5}
	parts = append(parts, total-parts[0]-parts[1])
	for i, a := range accts[:3] {
		if err := st.Update(ctx, func(tx store.Tx) error {
			cur, err := tx.Account(ctx, a.ID)
			if err != nil {
				return err
			}
			cur.Inventory[itemID] = parts[i]
			return nil
		}); err != nil {
			t.Fatalf("准备背包失败: %v", err)
		}
		if _, err := svc.Deliver(ctx, a.ID, order.ID, []domain.ItemQty{{ItemID: itemID, Qty: parts[i]}}); err != nil {
			t.Fatalf("第 %d 笔交付失败: %v", i+1, err)
		}
	}

	got, err := svc.Orders(ctx, accts[0].ID)
	if err != nil {
		t.Fatalf("结算后读取订单失败: %v", err)
	}
	var view *TribeOrderView
	for i := range got.Orders {
		if got.Orders[i].ID == order.ID {
			view = &got.Orders[i]
			break
		}
	}
	if view == nil {
		t.Fatalf("结算后找不到订单 %s", order.ID)
	}
	if view.Status != "settled" {
		t.Fatalf("订单应为 settled，实际 %s", view.Status)
	}
	if view.Requirements[0].Delivered != total || view.Progress.DeliveredQty != total ||
		view.Progress.Percent != 100 || !view.Progress.Complete {
		t.Fatalf("结算后进度应满额 %d，实际 req=%+v progress=%+v", total, view.Requirements[0], view.Progress)
	}
	if view.SettledAt <= 0 {
		t.Fatalf("settled_at 应写入结算时间，实际 %d", view.SettledAt)
	}
	if len(view.Allocations) != 3 {
		t.Fatalf("allocations 应有 3 人，实际 %d: %+v", len(view.Allocations), view.Allocations)
	}
	byAccount := map[string]domain.TribeOrderSettlement{}
	for _, a := range view.Allocations {
		byAccount[a.AccountID] = a
	}
	for i, a := range accts[:3] {
		alloc, ok := byAccount[a.ID]
		if !ok || alloc.DeliveredQty != parts[i] || alloc.RewardCoins <= 0 {
			t.Fatalf("allocations 缺少/错误 %s: %+v", a.ID, alloc)
		}
	}
}

func TestTribeOrderDeliveryErrorCodes(t *testing.T) {
	svc, st, catalog, accts := setupTribe(t, 3)
	ctx := context.Background()
	orders, err := svc.Orders(ctx, accts[0].ID)
	if err != nil || len(orders.Orders) == 0 {
		t.Fatalf("读取订单失败: %v", err)
	}
	order := orders.Orders[0]
	itemID := order.Requirements[0].ItemID
	required := order.Requirements[0].Qty
	give := func(a *domain.Account, qty int64) {
		_ = st.Update(ctx, func(tx store.Tx) error {
			cur, err := tx.Account(ctx, a.ID)
			if err != nil {
				return err
			}
			cur.Inventory[itemID] = qty
			return nil
		})
	}

	// 低于单次交付下限 → 2116，data.min_delivery。
	give(accts[0], required+1)
	_, err = svc.Deliver(ctx, accts[0].ID, order.ID, []domain.ItemQty{{ItemID: itemID, Qty: 1}})
	if codeOf(err) != 2116 {
		t.Fatalf("低于下限应返回 2116，实际 %v", err)
	}
	var se *Error
	if !errors.As(err, &se) {
		t.Fatalf("错误类型不符: %v", err)
	}
	if d, ok := se.Data.(map[string]any); !ok || d["min_delivery"] == nil {
		t.Fatalf("2116 应带 min_delivery，实际 %#v", se.Data)
	}

	// 超过剩余需求 → 2117，data.remaining。
	_, err = svc.Deliver(ctx, accts[0].ID, order.ID, []domain.ItemQty{{ItemID: itemID, Qty: required + 1}})
	if codeOf(err) != 2117 {
		t.Fatalf("超过剩余需求应返回 2117，实际 %v", err)
	}
	if !errors.As(err, &se) {
		t.Fatalf("错误类型不符: %v", err)
	}
	if d, ok := se.Data.(map[string]any); !ok || d["remaining"] == nil {
		t.Fatalf("2117 应带 remaining，实际 %#v", se.Data)
	}

	// 物品不在需求内 → 1001。
	_, err = svc.Deliver(ctx, accts[0].ID, order.ID, []domain.ItemQty{{ItemID: "not_in_order", Qty: required / 2}})
	if codeOf(err) != 1001 {
		t.Fatalf("物品不在需求内应返回 1001，实际 %v", err)
	}

	// 背包不足 → 1006（不再使用 2116）。
	_, err = svc.Deliver(ctx, accts[1].ID, order.ID, []domain.ItemQty{{ItemID: itemID, Qty: required / 2}})
	if codeOf(err) != 1006 {
		t.Fatalf("背包不足应返回 1006，实际 %v", err)
	}

	// 订单不存在 → 1004。
	_, err = svc.Deliver(ctx, accts[0].ID, "tord_missing", []domain.ItemQty{{ItemID: itemID, Qty: required / 2}})
	if codeOf(err) != 1004 {
		t.Fatalf("订单不存在应返回 1004，实际 %v", err)
	}

	// 仓库数量非法 → 2123；仓库未解锁 → 2125。
	if _, err := svc.Deposit(ctx, accts[0].ID, catalog.Crops()[0].YieldItemID, 0); codeOf(err) != 2123 {
		t.Fatalf("存取数量 0 应返回 2123，实际 %v", err)
	}
}

func TestTribeWarehouse(t *testing.T) {
	svc, st, catalog, accts := setupTribe(t, 3)
	ctx := context.Background()
	leader := accts[0]
	tribeID := mustTribeID(t, st, leader.ID)
	// 直接抬 TP 到 Lv3（1200）验证容量与解锁。
	tribe, _ := st.GetTribe(ctx, tribeID)
	tribe.ContributionPoints = 1200
	tribe.Level = 3
	if err := st.SaveTribe(ctx, tribe); err != nil {
		t.Fatalf("更新部落等级失败: %v", err)
	}
	itemID := catalog.Crops()[0].YieldItemID
	_ = st.Update(ctx, func(tx store.Tx) error {
		cur, err := tx.Account(ctx, leader.ID)
		if err != nil {
			return err
		}
		cur.Inventory[itemID] = 500
		return nil
	})
	res, err := svc.Deposit(ctx, leader.ID, itemID, 150)
	if err != nil {
		t.Fatalf("存入仓库失败: %v", err)
	}
	if res.WarehouseUsed != 150 || res.WarehouseCapacity != 200 {
		t.Fatalf("容量口径不符: used=%d cap=%d", res.WarehouseUsed, res.WarehouseCapacity)
	}
	if _, err := svc.Deposit(ctx, leader.ID, itemID, 60); codeOf(err) != 2126 {
		t.Fatalf("超出容量应返回 2126，实际 %v", err)
	}
	if _, err := svc.Deposit(ctx, leader.ID, "wheat_seed", 1); codeOf(err) != 2127 {
		t.Fatalf("种子应禁止存入 2127，实际 %v", err)
	}
	if _, err := svc.Withdraw(ctx, leader.ID, itemID, 50); err != nil {
		t.Fatalf("取出失败: %v", err)
	}
	logs, err := svc.Logs(ctx, leader.ID, 10, "")
	if err != nil || len(logs.Items) != 2 {
		t.Fatalf("日志应有 2 条，实际 %d err=%v", len(logs.Items), err)
	}
}

func TestTribeWarehouseLockedAtLevel1(t *testing.T) {
	svc, st, catalog, accts := setupTribe(t, 3)
	ctx := context.Background()
	itemID := catalog.Crops()[0].YieldItemID
	_ = st.Update(ctx, func(tx store.Tx) error {
		cur, err := tx.Account(ctx, accts[0].ID)
		if err != nil {
			return err
		}
		cur.Inventory[itemID] = 10
		return nil
	})
	if _, err := svc.Deposit(ctx, accts[0].ID, itemID, 1); codeOf(err) != 2125 {
		t.Fatalf("Lv1 仓库应未解锁 2125，实际 %v", err)
	}
}

func TestTribeOrderGenerationRules(t *testing.T) {
	svc, st, catalog, accts := setupTribe(t, 3)
	ctx := context.Background()
	tribeID := mustTribeID(t, st, accts[0].ID)

	// 成员最低等级 6：已解锁小麦(3)、胡萝卜(12)、土豆(32)、玉米(110)，
	// 按售价取前 3 => 玉米、土豆、胡萝卜。
	pool := svc.tribeOrderCropPool(ctx, tribeID)
	got := make([]string, 0, len(pool))
	for _, c := range pool {
		got = append(got, c.ID)
	}
	if strings.Join(got, ",") != "corn,potato,carrot" {
		t.Fatalf("作物池应为 corn,potato,carrot，实际 %v", got)
	}

	// 数量公式：clamp(round_to_5(3000 / 售价), 15, 80)。
	qtyCases := map[int64]int{3: 80, 12: 80, 32: 80, 110: 25, 170: 20, 350: 15}
	for price, want := range qtyCases {
		if q := svc.tribeOrderQty(price); q != want {
			t.Fatalf("售价 %d 的需求量应为 %d，实际 %d", price, want, q)
		}
	}

	orders, err := svc.Orders(ctx, accts[0].ID)
	if err != nil {
		t.Fatalf("读取本周订单失败: %v", err)
	}
	if len(orders.Orders) != 3 {
		t.Fatalf("Lv1 每周应 3 单，实际 %d", len(orders.Orders))
	}
	poolSet := map[string]bool{"corn": true, "potato": true, "carrot": true}
	for _, o := range orders.Orders {
		if len(o.Requirements) != 1 {
			t.Fatalf("一单只允许一种作物，实际 %d 项", len(o.Requirements))
		}
		req := o.Requirements[0]
		if !poolSet[req.ItemID] {
			t.Fatalf("订单作物 %s 不在前 3 高价池内", req.ItemID)
		}
		def, ok := catalog.CropByProduct(req.ItemID)
		if !ok {
			t.Fatalf("未知作物产物 %s", req.ItemID)
		}
		if want := svc.tribeOrderQty(def.SellPrice); req.Qty != int64(want) {
			t.Fatalf("作物 %s 数量应为 %d，实际 %d", def.ID, want, req.Qty)
		}
		wantCoins, wantXP := game.OrderReward(def, int(req.Qty), 2.2, 1.32)
		if o.RewardPreview.TotalCoins != wantCoins || o.RewardPreview.TotalXP != wantXP {
			t.Fatalf("作物 %s 奖励应为 %d/%d，实际 %d/%d", def.ID, wantCoins, wantXP,
				o.RewardPreview.TotalCoins, o.RewardPreview.TotalXP)
		}
	}

	// 同一 (tribe_id, week_start_at, slot) 重放生成结果完全一致。
	tribe, _ := st.GetTribe(ctx, tribeID)
	weekStart := svc.WeekStart(svc.now())
	first := svc.buildOrders(ctx, tribe, weekStart, 3)
	second := svc.buildOrders(ctx, tribe, weekStart, 3)
	if len(first) != len(second) {
		t.Fatalf("重放订单数量不一致: %d != %d", len(first), len(second))
	}
	for i := range first {
		if first[i].ID != second[i].ID || len(first[i].Requirements) != len(second[i].Requirements) {
			t.Fatalf("重放第 %d 单不一致", i)
		}
		for j := range first[i].Requirements {
			if first[i].Requirements[j] != second[i].Requirements[j] {
				t.Fatalf("重放第 %d 单需求不一致: %+v != %+v", i, first[i].Requirements[j], second[i].Requirements[j])
			}
		}
		if first[i].RewardCoins != second[i].RewardCoins || first[i].RewardXP != second[i].RewardXP {
			t.Fatalf("重放第 %d 单奖励不一致", i)
		}
	}
}

func TestTribeRefundMultiItem(t *testing.T) {
	svc, st, catalog, accts := setupTribe(t, 3)
	ctx := context.Background()
	tribeID := mustTribeID(t, st, accts[0].ID)
	crops := catalog.Crops()
	itemA, itemB := crops[0].YieldItemID, crops[1].YieldItemID
	weekStart := svc.WeekStart(svc.now())

	// 临时把订单需求改成两项，验证退款遍历 items[] 逐项退回。
	order := domain.TribeOrder{
		ID: "tord_multi_" + t.Name(), TribeID: tribeID, WeekStartAt: weekStart.UnixMilli(), SlotIndex: 99,
		Status: "open",
		Requirements: []domain.TribeOrderRequirement{
			{ItemID: itemA, Qty: 30}, {ItemID: itemB, Qty: 20},
		},
		RewardCoins: 1000, RewardXP: 100, CreatedAt: svc.nowMs(),
	}
	if err := st.EnsureTribeOrders(ctx, []domain.TribeOrder{order}); err != nil {
		t.Fatalf("写入双物品订单失败: %v", err)
	}

	member := accts[1]
	if err := st.Update(ctx, func(tx store.Tx) error {
		cur, err := tx.Account(ctx, member.ID)
		if err != nil {
			return err
		}
		cur.Inventory[itemA] = 10
		cur.Inventory[itemB] = 10
		return nil
	}); err != nil {
		t.Fatalf("预置双物品库存失败: %v", err)
	}
	if _, err := svc.Deliver(ctx, member.ID, order.ID, []domain.ItemQty{
		{ItemID: itemA, Qty: 10}, {ItemID: itemB, Qty: 10},
	}); err != nil {
		t.Fatalf("双物品交付失败: %v", err)
	}
	if err := svc.Leave(ctx, member.ID); err != nil {
		t.Fatalf("成员退出失败: %v", err)
	}

	acct, err := st.GetAccount(ctx, member.ID)
	if err != nil {
		t.Fatalf("读取退款后账号失败: %v", err)
	}
	if acct.Inventory[itemA] != 10 || acct.Inventory[itemB] != 10 {
		t.Fatalf("两项都应原路退回 10，实际 %s=%d %s=%d",
			itemA, acct.Inventory[itemA], itemB, acct.Inventory[itemB])
	}
	got, err := st.GetTribeOrder(ctx, order.ID)
	if err != nil {
		t.Fatalf("读取退款后订单失败: %v", err)
	}
	if len(got.Deliveries) != 0 {
		t.Fatalf("退款后交付记录应清空，实际 %d 条", len(got.Deliveries))
	}
}

func TestTribeMembersOnlineApprox(t *testing.T) {
	svc, st, _, accts := setupTribe(t, 3)
	ctx := context.Background()
	fixed := time.Unix(1797570000, 0)
	svc.now = func() time.Time { return fixed }
	if err := st.Update(ctx, func(tx store.Tx) error {
		leader, err := tx.Account(ctx, accts[0].ID)
		if err != nil {
			return err
		}
		leader.LastLoginAt = fixed.Unix() - 600
		member, err := tx.Account(ctx, accts[1].ID)
		if err != nil {
			return err
		}
		member.LastLoginAt = fixed.Unix() - 10
		return nil
	}); err != nil {
		t.Fatalf("写入登录时间失败: %v", err)
	}
	view, err := svc.Members(ctx, accts[0].ID)
	if err != nil {
		t.Fatalf("读取成员列表失败: %v", err)
	}
	online := map[string]bool{}
	for _, m := range view.Members {
		online[m.AccountID] = m.Online
	}
	if online[accts[0].ID] {
		t.Fatal("登录超过 5 分钟的成员应显示离线")
	}
	if !online[accts[1].ID] {
		t.Fatal("5 分钟内登录的成员应显示在线")
	}
}

func TestStage2ConfigValidation(t *testing.T) {
	dir := t.TempDir()
	badVersion := filepath.Join(dir, "bad.json")
	raw, _ := os.ReadFile("../../config/stage2_config.json")
	_ = raw
	_ = os.WriteFile(badVersion, []byte(`{"version":"0.1.0"}`), 0o644)
	if _, err := stage2.Load(badVersion); err == nil || !strings.Contains(err.Error(), "stage2.version") {
		t.Fatalf("版本不匹配应报 stage2.version，实际 %v", err)
	}
	unknown := filepath.Join(dir, "unknown.json")
	_ = os.WriteFile(unknown, []byte(`{"version":"0.2.2","newField":1}`), 0o644)
	if _, err := stage2.Load(unknown); err == nil {
		t.Fatal("未知字段应导致加载失败")
	}
}
