package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/store"
)

// AccountDefaults 新账号初始化参数。
type AccountDefaults struct {
	Coins            int64
	InitialPlots     int
	MaxPlots         int
	InitialInventory []domain.ItemQty
}

// AuthService 负责游客登录、会话令牌校验与登出。
// MVP 会话存在进程内存；多实例部署时改存 Redis（见 docs/architecture.md）。
type AuthService struct {
	store      store.Store
	defaults   AccountDefaults
	orders     *OrderService
	sessionTTL time.Duration
	now        func() time.Time

	mu       sync.RWMutex
	sessions map[string]session
}

type session struct {
	accountID string
	expiresAt time.Time
}

// NewAuthService 创建认证服务。
func NewAuthService(st store.Store, defaults AccountDefaults, orders *OrderService, sessionTTL time.Duration) *AuthService {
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
		sessionTTL: sessionTTL,
		now:        time.Now,
		sessions:   make(map[string]session),
	}
}

// Login 按设备号登录（不存在则创建账号），返回账号、令牌与过期时间。
func (s *AuthService) Login(ctx context.Context, deviceID, nickname string) (*domain.Account, string, int64, bool, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil, "", 0, false, InvalidParam("device_id 不能为空")
	}
	nickname = strings.TrimSpace(nickname)
	if n := len([]rune(nickname)); n > 16 {
		return nil, "", 0, false, InvalidParam("昵称不能超过 16 个字符")
	}

	now := s.now()
	acct, created, err := s.store.GetOrCreateAccount(ctx, deviceID, nickname, func(a *domain.Account) error {
		if a.Nickname == "" {
			// ID 由仓储在 initFn 前生成，用后 4 位做默认昵称，保证可读且不重复感。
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
		for i := 0; i < s.orders.OpenCount(); i++ {
			order, oErr := s.orders.NewOrder(a.ID, now)
			if oErr != nil {
				return fmt.Errorf("初始化订单失败: %w", oErr)
			}
			a.Orders = append(a.Orders, order)
		}
		return nil
	})
	if err != nil {
		return nil, "", 0, false, err
	}
	if acct.Nickname == "" {
		acct.Nickname = nickname
	}

	token := idgen.Token()
	expiresAt := now.Add(s.sessionTTL)
	s.mu.Lock()
	s.sessions[token] = session{accountID: acct.ID, expiresAt: expiresAt}
	s.mu.Unlock()
	return acct, token, expiresAt.UnixMilli(), created, nil
}

// Authenticate 校验令牌并返回账号 ID。
func (s *AuthService) Authenticate(token string) (string, error) {
	if token == "" {
		return "", Unauthorized()
	}
	s.mu.RLock()
	sess, ok := s.sessions[token]
	s.mu.RUnlock()
	if !ok || s.now().After(sess.expiresAt) {
		if ok {
			s.mu.Lock()
			delete(s.sessions, token)
			s.mu.Unlock()
		}
		return "", Unauthorized()
	}
	return sess.accountID, nil
}

// Logout 使令牌立即失效。
func (s *AuthService) Logout(token string) {
	s.mu.Lock()
	delete(s.sessions, token)
	s.mu.Unlock()
}

// RunJanitor 定期清理过期会话，避免内存长期增长。
func (s *AuthService) RunJanitor(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 10 * time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := s.now()
			s.mu.Lock()
			for token, sess := range s.sessions {
				if now.After(sess.expiresAt) {
					delete(s.sessions, token)
				}
			}
			s.mu.Unlock()
		}
	}
}
