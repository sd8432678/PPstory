package service

import (
	"context"
	"testing"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/stage2"
)

func TestAuthDailyFirstLoginTPIdempotent(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	fixed := time.Date(2026, 12, 18, 10, 0, 0, 0, time.FixedZone("CST", 8*3600))
	env.auth.now = func() time.Time { return fixed }
	cfg := &stage2.Config{}
	cfg.Contribution.Sources.MemberDailyFirstLogin = 10
	cfg.TribeOrders.RefreshHour = 4
	env.auth.SetStage2Config(cfg, fixed.Location())

	acct, _, _, _, _, err := env.auth.Login(ctx, "dev-daily-tp", "首登TP")
	if err != nil {
		t.Fatalf("首次登录失败: %v", err)
	}
	// 加入部落：创建部落时自动把登录账号设为 leader。
	tr := &domain.Tribe{Name: "首登测试", Tag: "DTP1", LeaderID: acct.ID}
	if err := env.store.CreateTribe(ctx, tr, acct.Nickname, 0, fixed.UnixMilli()); err != nil {
		t.Fatalf("创建部落失败: %v", err)
	}
	tribeID := tr.ID

	// 加入后的第一次登录发 10 TP；同日第二次登录不再发。
	if _, _, _, _, _, err := env.auth.Login(ctx, "dev-daily-tp", "首登TP"); err != nil {
		t.Fatalf("第二次登录失败: %v", err)
	}
	tribe, _ := env.store.GetTribe(ctx, tribeID)
	if tribe.ContributionPoints != 10 {
		t.Fatalf("每日首登应发 10 TP，实际 %d", tribe.ContributionPoints)
	}
	if _, _, _, _, _, err := env.auth.Login(ctx, "dev-daily-tp", "首登TP"); err != nil {
		t.Fatalf("第三次登录失败: %v", err)
	}
	tribe, _ = env.store.GetTribe(ctx, tribeID)
	if tribe.ContributionPoints != 10 {
		t.Fatalf("同游戏日重复登录不应重复发 TP，实际 %d", tribe.ContributionPoints)
	}

	// 跨游戏日再发一次。
	env.auth.now = func() time.Time { return fixed.AddDate(0, 0, 1) }
	if _, _, _, _, _, err := env.auth.Login(ctx, "dev-daily-tp", "首登TP"); err != nil {
		t.Fatalf("次日登录失败: %v", err)
	}
	tribe, _ = env.store.GetTribe(ctx, tribeID)
	if tribe.ContributionPoints != 20 {
		t.Fatalf("次日首登应再发 10 TP，实际 %d", tribe.ContributionPoints)
	}
}
