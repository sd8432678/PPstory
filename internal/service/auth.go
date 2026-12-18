package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ppstory/server/internal/cache"
	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/stage2"
	"github.com/ppstory/server/internal/store"
)

// AccountDefaults 新账号初始化参数。Levels 用于登录时按累计 XP 校正等级。
type AccountDefaults struct {
	Coins            int64
	InitialPlots     int
	MaxPlots         int
	InitialInventory []domain.ItemQty
	Levels           []domain.LevelDef
	// StarterXP 创建账号时一次性写入的启动经验，不占新手链步骤。
	StarterXP int64
}

// AuthService 负责游客登录、会话令牌校验与登出。
// 会话存放于 cache.SessionStore（生产为 Redis），支持多实例共享。
type AuthService struct {
	store      store.Store
	defaults   AccountDefaults
	orders     *OrderService
	sessions   cache.SessionStore
	sessionTTL time.Duration
	// stage2/loc 用于登录成功后的部落每日首登 TP。
	stage2 *stage2.Config
	loc    *time.Location
	now    func() time.Time
}

// NewAuthService 创建认证服务。
func NewAuthService(st store.Store, defaults AccountDefaults, orders *OrderService, sessions cache.SessionStore, sessionTTL time.Duration) *AuthService {
	if sessionTTL <= 0 {
		sessionTTL = 30 * 24 * time.Hour
	}
	if defaults.MaxPlots < defaults.InitialPlots {
		defaults.MaxPlots = defaults.InitialPlots
	}
	return &AuthService{
		store:      st,
		defaults:   defaults,
		orders:     orders,
		sessions:   sessions,
		sessionTTL: sessionTTL,
		loc:        time.FixedZone("CST", 8*3600),
		now:        time.Now,
	}
}

// SetStage2Config 注入阶段 2 配置，登录成功路径据此发放部落每日首登 TP。
func (s *AuthService) SetStage2Config(cfg *stage2.Config, loc *time.Location) {
	s.stage2 = cfg
	if loc != nil {
		s.loc = loc
	}
}

// Login 按设备号登录（不存在则创建账号），返回账号、令牌与过期时间。
func (s *AuthService) Login(ctx context.Context, deviceID, nickname string) (*domain.Account, string, int64, bool, int64, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil, "", 0, false, 0, InvalidParam("device_id 不能为空")
	}
	// NPC 农场用可预测的 device_id，禁止客户端用游客登录接管。
	if strings.HasPrefix(deviceID, "npc_") {
		return nil, "", 0, false, 0, Forbidden("该设备号不可用")
	}
	nickname = strings.TrimSpace(nickname)
	if n := len([]rune(nickname)); n > 16 {
		return nil, "", 0, false, 0, InvalidParam("昵称不能超过 16 个字符")
	}

	now := s.now()
	var starterXP int64
	acct, created, err := s.store.GetOrCreateAccount(ctx, deviceID, nickname, func(a *domain.Account) error {
		if a.Nickname == "" {
			suffix := a.ID
			if len(suffix) > 4 {
				suffix = suffix[len(suffix)-4:]
			}
			a.Nickname = "农夫" + suffix
		}
		a.Coins = s.defaults.Coins
		a.PlotCount = s.defaults.InitialPlots
		a.Plots = make([]domain.Plot, s.defaults.MaxPlots)
		for i := range a.Plots {
			a.Plots[i] = domain.Plot{Index: i, Unlocked: i < s.defaults.InitialPlots, State: domain.PlotStateEmpty}
		}
		for _, item := range s.defaults.InitialInventory {
			if item.ItemID != "" && item.Qty > 0 {
				a.Inventory[item.ItemID] += item.Qty
			}
		}
		// 启动经验在账号创建时写入，用 flag 位保证幂等；不占步骤、不计入步骤合计。
		if s.defaults.StarterXP > 0 && a.Flags&domain.FlagStarterXPGranted == 0 {
			a.Flags |= domain.FlagStarterXPGranted
			a.Exp += s.defaults.StarterXP
			syncLevel(s.defaults.Levels, a)
			starterXP = s.defaults.StarterXP
		}
		// 第 1 槽固定新手首单（小麦 ×12，不刷新），其余按等级随机补齐。
		a.LastLoginAt = now.Unix()
		if err := s.orders.InitAccount(a, now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, "", 0, false, 0, err
	}
	if acct.IsNPC {
		return nil, "", 0, false, 0, Forbidden("该设备号不可用")
	}
	// 登录即刷新 last_login_at（邻居推荐活跃度的服务端权威来源），同时按累计 XP 校正等级。
	if err := s.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, acct.ID)
		if err != nil {
			return err
		}
		a.LastLoginAt = now.Unix()
		syncLevel(s.defaults.Levels, a)
		// 部落成员每日首登 TP：按游戏日幂等，放在登录成功的同一事务里。
		if s.stage2 != nil && a.TribeID != 0 && s.stage2.Contribution.Sources.MemberDailyFirstLogin > 0 {
			day := stage2DayStart(now, s.loc, s.stage2.TribeOrders.RefreshHour).UnixMilli()
			if _, err := tx.GrantTribeDailyLoginTP(ctx, a.TribeID, a.ID, day,
				s.stage2.Contribution.Sources.MemberDailyFirstLogin, now.UnixMilli()); err != nil {
				return err
			}
		}
		acct.Level = a.Level
		acct.LastLoginAt = a.LastLoginAt
		return nil
	}); err != nil {
		return nil, "", 0, false, 0, fmt.Errorf("更新登录时间失败: %w", err)
	}

	token := idgen.Token()
	expiresAt := now.Add(s.sessionTTL)
	if err := s.sessions.Put(ctx, token, acct.ID, s.sessionTTL); err != nil {
		return nil, "", 0, false, 0, fmt.Errorf("写入会话失败: %w", err)
	}
	return acct, token, expiresAt.UnixMilli(), created, starterXP, nil
}

// Authenticate 校验令牌并返回账号 ID。
func (s *AuthService) Authenticate(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", Unauthorized()
	}
	accountID, err := s.sessions.GetSession(ctx, token)
	if err != nil {
		return "", Unauthorized()
	}
	return accountID, nil
}

// Logout 使令牌立即失效。
func (s *AuthService) Logout(ctx context.Context, token string) {
	_ = s.sessions.Delete(ctx, token)
}
