package service

import (
	"context"
	"testing"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/protocol"
	"github.com/ppstory/server/internal/store"
)

func newNPCService(t *testing.T, env *testEnv) *NPCService {
	t.Helper()
	svc := NewNPCService(env.store, env.catalog, NPCOptions{
		Respawn:  30 * time.Minute,
		MaxPlots: 24,
		Farms: []NPCFarmDef{{
			Key: "zhang", Nickname: "老张的农场", Level: 1,
			Plots: []NPCPlotDef{{Index: 0, CropID: "wheat", YieldTotal: 10}},
		}},
	})
	svc.now = func() time.Time { return env.clock }
	if err := svc.Ensure(context.Background()); err != nil {
		t.Fatalf("NPC 农场初始化失败: %v", err)
	}
	return svc
}

// NPC 农场：启动建号、成熟地块、可被偷且走同一结算，偷满后周期恢复。
func TestNPCFarmBootstrapStealAndRespawn(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	npcSvc := newNPCService(t, env)

	acct, _, err := env.store.GetOrCreateAccount(ctx, "npc_zhang", "老张的农场", func(a *domain.Account) error { return nil })
	if err != nil {
		t.Fatalf("读取 NPC 账号失败: %v", err)
	}
	if !acct.IsNPC || acct.Nickname != "老张的农场" || acct.Level != 1 {
		t.Fatalf("NPC 账号模板未生效: %+v", acct)
	}
	if acct.Plots[0].YieldTotal != 10 || acct.Plots[0].RipeAt == 0 || acct.Plots[0].StolenQty != 0 {
		t.Fatalf("NPC 地块应为成熟满产: %+v", acct.Plots[0])
	}
	if acct.LastLoginAt != env.clock.Unix() {
		t.Fatalf("NPC 最近登录时间应刷新为当前时钟: %d", acct.LastLoginAt)
	}

	alice, _, _, _, _, err := env.auth.Login(ctx, "device-npc-thief", "小偷")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	env.farm.opts.StealCooldown = time.Nanosecond
	if _, err := env.farm.Steal(ctx, alice.ID, acct.ID, 0); err != nil {
		t.Fatalf("偷 NPC 农场应成功: %v", err)
	}
	got, err := env.store.GetAccount(ctx, acct.ID)
	if err != nil {
		t.Fatalf("读取 NPC 账号失败: %v", err)
	}
	if got.Plots[0].StolenQty != 1 {
		t.Fatalf("NPC 地块应按同一结算规则扣减，实际 stolen=%d", got.Plots[0].StolenQty)
	}

	// 偷满后由恢复任务重置为成熟满产。
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, acct.ID)
		if err != nil {
			return err
		}
		a.Plots[0].StolenQty = a.Plots[0].YieldTotal
		return nil
	}); err != nil {
		t.Fatalf("模拟偷满失败: %v", err)
	}
	if err := npcSvc.restoreAll(ctx, "test"); err != nil {
		t.Fatalf("NPC 恢复失败: %v", err)
	}
	got, err = env.store.GetAccount(ctx, acct.ID)
	if err != nil {
		t.Fatalf("读取 NPC 账号失败: %v", err)
	}
	if got.Plots[0].StolenQty != 0 || got.Plots[0].YieldTotal != 10 || got.Plots[0].RipeAt == 0 {
		t.Fatalf("周期性恢复应重置为成熟满产: %+v", got.Plots[0])
	}
}

// NPC 每日被偷上限：当日达到 DailyStolenMax 后拒绝，不无限刷。
func TestNPCFarmDailyCap(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	newNPCService(t, env)
	acct, _, err := env.store.GetOrCreateAccount(ctx, "npc_zhang", "老张的农场", func(a *domain.Account) error { return nil })
	if err != nil {
		t.Fatalf("读取 NPC 账号失败: %v", err)
	}
	alice, _, _, _, _, err := env.auth.Login(ctx, "device-npc-cap", "刷子")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		for i := 0; i < env.farm.opts.Neighbors.DailyStolenMax; i++ {
			rec := domain.StealRecord{
				ID: "stl-cap-" + string(rune('a'+i)), ThiefID: alice.ID, VictimID: acct.ID,
				PlotIndex: i, CropID: "wheat", Qty: 1,
				CycleKey: "cap:" + string(rune('a'+i)), CreatedAt: env.clock.UnixMilli(),
			}
			if err := tx.AddStealRecord(ctx, &rec); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("准备被偷记录失败: %v", err)
	}
	env.farm.opts.StealCooldown = time.Nanosecond
	_, err = env.farm.Steal(ctx, alice.ID, acct.ID, 0)
	requireCode(t, err, protocol.CodeConflict)
}

// NPC 农场的 device_id 可预测，游客登录必须拒绝，避免被客户端接管。
func TestGuestCannotLoginAsNPC(t *testing.T) {
	env := newTestEnv(t)
	newNPCService(t, env)
	_, _, _, _, _, err := env.auth.Login(context.Background(), "npc_zhang", "冒名")
	requireCode(t, err, protocol.CodeForbidden)
}

// NPC 在推荐里永远排在真实玩家之后（即使 NPC 分数更高）。
func TestNPCNeighborsRankAfterRealPlayers(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	newNPCService(t, env)
	viewer, _, _, _, _, err := env.auth.Login(ctx, "device-npc-viewer", "Viewer")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	real, _, _, _, _, err := env.auth.Login(ctx, "device-npc-real", "真实玩家")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	nowMs := env.clock.UnixMilli()
	if err := env.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, real.ID)
		if err != nil {
			return err
		}
		a.CreatedAt = nowMs - 72*3600*1000
		a.LastLoginAt = env.clock.Unix() - 3600
		a.Level = 1
		a.Plots[0].CropID = "wheat"
		a.Plots[0].State = domain.PlotStateGrowing
		a.Plots[0].PlantedAt = nowMs
		a.Plots[0].RipeAt = nowMs + 60_000 // 未成熟：可偷价值 0，分数低于 NPC
		a.Plots[0].YieldTotal = 10
		return nil
	}); err != nil {
		t.Fatalf("准备真实候选失败: %v", err)
	}
	views, err := env.farm.Neighbors(ctx, viewer.ID)
	if err != nil {
		t.Fatalf("邻居推荐失败: %v", err)
	}
	if len(views) != 2 {
		t.Fatalf("应有 1 个真实候选 + 1 个 NPC，实际 %d", len(views))
	}
	if views[0].NPC {
		t.Fatal("真实玩家必须排在 NPC 之前")
	}
	if !views[1].NPC || views[1].Nickname != "老张的农场" {
		t.Fatalf("NPC 应补足在后，实际 %+v", views[1])
	}
}
