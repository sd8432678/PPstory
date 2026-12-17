package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ppstory/server/internal/cache"
	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/platform/idgen"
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
	now        func() time.Time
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
		now:        time.Now,
	}
}

// Login 按设备号登录（不存在则创建账号），返回账号、令牌与过期时间。
func (s *AuthService) Login(ctx context.Context, deviceID, nickname string) (*domain.Account, string, int64, bool, int64, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil, "", 0, false, 0, InvalidParam("device_id 不能为空")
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
		// 第 1 槽固定新手首单（小麦 ×12，不刷新），其余按等级随机。
		created := 0
		if first, ok, fErr := s.orders.NewFirstOrder(a.ID, now); fErr != nil {
			return fmt.Errorf("初始化新手首单失败: %w", fErr)
		} else if ok {
			a.Orders = append(a.Orders, first)
			created++
		}
		for ; created < s.orders.OpenCount(); created++ {
			order, oErr := s.orders.NewOrder(a.ID, a.Level, now)
			if oErr != nil {
				return fmt.Errorf("初始化订单失败: %w", oErr)
			}
			a.Orders = append(a.Orders, order)
		}
		return nil
	})
	if err != nil {
		return nil, "", 0, false, 0, err
	}

	// 等级表调整后老账号可能停留在旧等级上，登录时按累计 XP 校正并落库。
	if len(s.defaults.Levels) > 0 {
		if want := game.LevelForExp(s.defaults.Levels, acct.Exp); want != acct.Level {
			if err := s.store.Update(ctx, func(tx store.Tx) error {
				a, err := tx.Account(ctx, acct.ID)
				if err != nil {
					return err
				}
				syncLevel(s.defaults.Levels, a)
				return nil
			}); err != nil {
				return nil, "", 0, false, 0, fmt.Errorf("校正等级失败: %w", err)
			}
			acct.Level = want
		}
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
