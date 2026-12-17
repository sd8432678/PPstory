package game

import (
	"testing"

	"github.com/ppstory/server/internal/domain"
)

// 策划自测值：土豆 Lv4 订单 Q=11 → 563 币 / 66 XP。
func TestOrderQtyAndRewardMatchDesign(t *testing.T) {
	potato := domain.CropDef{
		ID: "potato", UnlockLevel: 4, OrderQtyMin: 11, OrderQtyMax: 22,
		SellPrice: 32, Exp: 10,
	}
	if got := OrderQty(potato, 4, 0.12); got != 11 {
		t.Fatalf("土豆 Lv4 下单量应为 11，实际 %d", got)
	}
	if got := OrderQty(potato, 16, 0.12); got != 22 {
		t.Fatalf("土豆满级下单量应为上界 22，实际 %d", got)
	}
	coins := roundPercent(int64(OrderQty(potato, 4, 0.12))*potato.SellPrice, 1.6)
	exp := roundPercent(int64(OrderQty(potato, 4, 0.12))*potato.Exp, 0.6)
	if coins != 563 || exp != 66 {
		t.Fatalf("土豆 Lv4 订单奖励应为 563/66，实际 %d/%d", coins, exp)
	}

	// 南瓜 Lv12 Q=9 → 5,040 币 / 302 XP。
	pumpkin := domain.CropDef{
		ID: "pumpkin", UnlockLevel: 12, OrderQtyMin: 9, OrderQtyMax: 11,
		SellPrice: 350, Exp: 56,
	}
	qty := OrderQty(pumpkin, 12, 0.12)
	if qty != 9 {
		t.Fatalf("南瓜 Lv12 下单量应为 9，实际 %d", qty)
	}
	if got := OrderQty(pumpkin, 16, 0.12); got != 11 {
		t.Fatalf("南瓜满级下单量应为上界 11，实际 %d", got)
	}
	coins = roundPercent(int64(qty)*pumpkin.SellPrice, 1.6)
	exp = roundPercent(int64(qty)*pumpkin.Exp, 0.6)
	if coins != 5040 || exp != 302 {
		t.Fatalf("南瓜 Lv12 订单奖励应为 5040/302，实际 %d/%d", coins, exp)
	}
}

// 订单只能出现当前等级已解锁的作物，且数量按等级现算，不是随机区间。
func TestBuildOrderRespectsUnlockLevel(t *testing.T) {
	catalog, err := NewCatalog([]domain.CropDef{
		{ID: "wheat", Name: "小麦", SeedItemID: "wheat_seed", YieldItemID: "wheat",
			GrowSeconds: 120, YieldMin: 3, YieldMax: 3, SeedPrice: 6, SellPrice: 3, Exp: 1,
			UnlockLevel: 1, OrderQtyMin: 4, OrderQtyMax: 11},
		{ID: "pumpkin", Name: "南瓜", SeedItemID: "pumpkin_seed", YieldItemID: "pumpkin",
			GrowSeconds: 57600, YieldMin: 8, YieldMax: 8, SeedPrice: 960, SellPrice: 350, Exp: 56,
			UnlockLevel: 12, OrderQtyMin: 9, OrderQtyMax: 11},
	}, nil)
	if err != nil {
		t.Fatalf("构建目录失败: %v", err)
	}
	for i := 0; i < 30; i++ {
		draft, err := catalog.BuildOrder(1, OrderOptions{})
		if err != nil {
			t.Fatalf("Lv1 生成订单失败: %v", err)
		}
		for _, req := range draft.Requirements {
			if req.ItemID != "wheat" {
				t.Fatalf("Lv1 订单不应出现未解锁作物: %+v", req)
			}
			if req.Qty != 4 {
				t.Fatalf("小麦 Lv1 下单量应为 4，实际 %d", req.Qty)
			}
		}
		if draft.RewardCoins != 19 || draft.RewardExp != 2 {
			t.Fatalf("小麦 Lv1 订单奖励应为 19/2，实际 %d/%d", draft.RewardCoins, draft.RewardExp)
		}
	}
}

// yield_min == yield_max 时产量必须等于该固定值，不做随机。
func TestSealedYieldIsFixedWhenRangeIsSingle(t *testing.T) {
	def := domain.CropDef{ID: "potato", YieldMin: 5, YieldMax: 5}
	for _, seed := range []string{"a", "b", "c", "acc_1|0|1700000000000|potato"} {
		if got := SealedYield(seed, def); got != 5 {
			t.Fatalf("确定产量应为 5，seed=%s 实际 %d", seed, got)
		}
	}
}
