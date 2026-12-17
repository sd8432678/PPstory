package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/events"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/store"
)

// OrderOptions 订单玩法参数。
type OrderOptions struct {
	OpenCount    int
	TTL          time.Duration
	QuantityMode string
	LevelScaling float64
	CoinRate     float64
	ExpRate      float64
	Levels       []domain.LevelDef
}

// OrderService 订单生成与结算。所有校验与扣减都在服务端事务内完成。
type OrderService struct {
	store   store.Store
	catalog *game.Catalog
	bus     *events.Bus
	opts    OrderOptions
	now     func() time.Time
}

// NewOrderService 创建订单服务。
func NewOrderService(st store.Store, catalog *game.Catalog, bus *events.Bus, opts OrderOptions) *OrderService {
	if opts.OpenCount <= 0 {
		opts.OpenCount = 3
	}
	if opts.TTL <= 0 {
		opts.TTL = 24 * time.Hour
	}
	return &OrderService{store: st, catalog: catalog, bus: bus, opts: opts, now: time.Now}
}

// OpenCount 返回保持的待接订单数量。
func (s *OrderService) OpenCount() int { return s.opts.OpenCount }

// NewOrder 生成一个订单（不落库，由调用方放进事务/账号聚合）。
// 需求数量按玩家当前等级现算，金币/经验在生成时封盘。
func (s *OrderService) NewOrder(accountID string, level int, now time.Time) (domain.Order, error) {
	draft, err := s.catalog.BuildOrder(level, game.OrderOptions{
		QuantityMode: s.opts.QuantityMode,
		LevelScaling: s.opts.LevelScaling,
		CoinRate:     s.opts.CoinRate,
		ExpRate:      s.opts.ExpRate,
	})
	if err != nil {
		return domain.Order{}, err
	}
	nowMs := now.UnixMilli()
	return domain.Order{
		ID:           idgen.New("ord"),
		AccountID:    accountID,
		Status:       domain.OrderStatusOpen,
		Requirements: draft.Requirements,
		RewardCoins:  draft.RewardCoins,
		RewardExp:    draft.RewardExp,
		CreatedAt:    nowMs,
		ExpiresAt:    nowMs + s.opts.TTL.Milliseconds(),
	}, nil
}

// List 返回账号当前订单（含过期状态推导），不改库。
func (s *OrderService) List(ctx context.Context, accountID string) ([]OrderView, error) {
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	now := s.now().UnixMilli()
	out := make([]OrderView, 0, len(acct.Orders))
	for _, o := range acct.Orders {
		out = append(out, toOrderView(o, s.catalog, acct.Inventory, now))
	}
	return out, nil
}

// Complete 交付订单：校验库存 → 扣除 → 发奖 → 补新订单，全部在同一事务内。
func (s *OrderService) Complete(ctx context.Context, accountID, orderID string) (*ActionResult, error) {
	now := s.now()
	nowMs := now.UnixMilli()
	var result ActionResult
	err := s.store.Update(ctx, func(tx store.Tx) error {
		acct, err := tx.Account(ctx, accountID)
		if err != nil {
			return mapStoreErr(err)
		}
		idx := -1
		for i := range acct.Orders {
			if acct.Orders[i].ID == orderID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return NotFound("订单不存在")
		}
		order := &acct.Orders[idx]
		if order.Status != domain.OrderStatusOpen {
			return Conflict("订单已结束，无法重复提交")
		}
		if nowMs >= order.ExpiresAt {
			return Conflict("订单已过期")
		}
		// 先校验后扣减，避免部分扣除。
		for _, req := range order.Requirements {
			if acct.Inventory[req.ItemID] < req.Qty {
				return Insufficient("%s 不足，需要 %d 个", s.catalog.ItemName(req.ItemID), req.Qty)
			}
		}
		for _, req := range order.Requirements {
			acct.Inventory[req.ItemID] -= req.Qty
		}
		acct.Coins += order.RewardCoins
		acct.Exp += order.RewardExp
		if lv := game.LevelForExp(s.opts.Levels, acct.Exp); lv > acct.Level {
			acct.Level = lv
		}
		gained := make([]InventoryItem, 0, len(order.RewardItems)+1)
		for _, reward := range order.RewardItems {
			acct.Inventory[reward.ItemID] += reward.Qty
			gained = append(gained, InventoryItem{ItemID: reward.ItemID, Name: s.catalog.ItemName(reward.ItemID), Qty: reward.Qty})
		}
		order.Status = domain.OrderStatusCompleted
		order.CompletedAt = nowMs

		if err := s.refill(acct, now); err != nil {
			return err
		}
		acct.UpdatedAt = nowMs

		result = ActionResult{
			Player:    toPlayerView(acct),
			Inventory: toInventoryView(acct, s.catalog),
			Gained:    gained,
		}
		view := toOrderView(*order, s.catalog, acct.Inventory, nowMs)
		result.Order = &view
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.bus.Publish(accountID, EventAccountUpdated, AccountUpdatedData{Player: result.Player, Inventory: result.Inventory})
	if orders, listErr := s.List(ctx, accountID); listErr == nil {
		s.bus.Publish(accountID, EventOrdersUpdated, OrdersUpdatedData{Orders: orders})
	}
	return &result, nil
}

func (s *OrderService) refill(acct *domain.Account, now time.Time) error {
	nowMs := now.UnixMilli()
	open := 0
	for i := range acct.Orders {
		o := &acct.Orders[i]
		if o.Status == domain.OrderStatusOpen && nowMs >= o.ExpiresAt {
			o.Status = domain.OrderStatusExpired
		}
		if o.Status == domain.OrderStatusOpen {
			open++
		}
	}
	for open < s.opts.OpenCount {
		o, err := s.NewOrder(acct.ID, acct.Level, now)
		if err != nil {
			return fmt.Errorf("生成补单失败: %w", err)
		}
		acct.Orders = append(acct.Orders, o)
		open++
	}
	return nil
}

func toOrderView(o domain.Order, catalog *game.Catalog, inventory map[string]int64, nowMs int64) OrderView {
	status := o.Status
	if status == domain.OrderStatusOpen && nowMs >= o.ExpiresAt {
		status = domain.OrderStatusExpired
	}
	can := status == domain.OrderStatusOpen
	reqs := make([]OrderItemView, 0, len(o.Requirements))
	for _, item := range o.Requirements {
		if inventory[item.ItemID] < item.Qty {
			can = false
		}
		reqs = append(reqs, OrderItemView{ItemID: item.ItemID, Name: catalog.ItemName(item.ItemID), Qty: item.Qty})
	}
	rewards := make([]OrderItemView, 0, len(o.RewardItems))
	for _, item := range o.RewardItems {
		rewards = append(rewards, OrderItemView{ItemID: item.ItemID, Name: catalog.ItemName(item.ItemID), Qty: item.Qty})
	}
	return OrderView{
		ID:           o.ID,
		Requirements: reqs,
		RewardCoins:  o.RewardCoins,
		RewardItems:  rewards,
		Status:       status,
		CreatedAt:    o.CreatedAt,
		ExpiresAt:    o.ExpiresAt,
		CompletedAt:  o.CompletedAt,
		CanComplete:  can,
	}
}

func mapStoreErr(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return NotFound("数据不存在")
	case errors.Is(err, store.ErrConflict):
		return Conflict("操作冲突，请重试")
	default:
		return err
	}
}
