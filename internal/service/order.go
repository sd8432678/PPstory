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
	OpenCount int
	// TTL 订单有效期，过期后槽位移除。
	TTL time.Duration
	// RefillInterval 刷新点间隔：过期不立即补单，到下一个刷新点统一补满。
	RefillInterval time.Duration
	// ExpiringSoon 到期前倒计时提示窗口。
	ExpiringSoon time.Duration
	QuantityMode string
	LevelScaling float64
	CoinRate     float64
	ExpRate      float64
	Levels       []domain.LevelDef
	QuestSteps   []domain.QuestStepDef
	// FirstItemID / FirstQty 新手首单固定内容（小麦 ×12），为空表示不生成固定首单。
	FirstItemID string
	FirstQty    int
}

// OrderService 订单生成与结算。所有校验与扣减都在服务端事务内完成。
type OrderService struct {
	store   store.Store
	catalog *game.Catalog
	bus     *events.Bus
	opts    OrderOptions
	quest   *QuestTracker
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
	if opts.RefillInterval <= 0 {
		opts.RefillInterval = 4 * time.Hour
	}
	if opts.ExpiringSoon <= 0 || opts.ExpiringSoon >= opts.TTL {
		opts.ExpiringSoon = 3 * time.Hour
		if opts.ExpiringSoon >= opts.TTL {
			opts.ExpiringSoon = opts.TTL / 2
		}
	}
	return &OrderService{
		store: st, catalog: catalog, bus: bus, opts: opts,
		quest: NewQuestTracker(opts.QuestSteps, opts.Levels),
		now:   time.Now,
	}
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

// NewFixedOrder 生成新手首单：固定作物 × 固定数量，expires_at=0 表示不刷新。
func (s *OrderService) NewFixedOrder(accountID, itemID string, qty int, now time.Time) (domain.Order, error) {
	draft, err := s.catalog.BuildFixedOrder(itemID, qty, game.OrderOptions{
		CoinRate: s.opts.CoinRate,
		ExpRate:  s.opts.ExpRate,
	})
	if err != nil {
		return domain.Order{}, err
	}
	return domain.Order{
		ID:           idgen.New("ord"),
		AccountID:    accountID,
		Status:       domain.OrderStatusOpen,
		Requirements: draft.Requirements,
		RewardCoins:  draft.RewardCoins,
		RewardExp:    draft.RewardExp,
		CreatedAt:    now.UnixMilli(),
		ExpiresAt:    0, // 永不刷新：新手链“完成 1 单”完成前一直保留
	}, nil
}

// NewFirstOrder 按配置生成新手首单；未配置固定首单时 ok=false。
func (s *OrderService) NewFirstOrder(accountID string, now time.Time) (domain.Order, bool, error) {
	if s.opts.FirstItemID == "" || s.opts.FirstQty <= 0 {
		return domain.Order{}, false, nil
	}
	o, err := s.NewFixedOrder(accountID, s.opts.FirstItemID, s.opts.FirstQty, now)
	return o, true, err
}

// orderExpired 判断订单是否过期；expires_at=0 视为不过期（新手首单）。
func orderExpired(o domain.Order, nowMs int64) bool {
	return o.ExpiresAt > 0 && nowMs >= o.ExpiresAt
}

// List 返回账号当前订单。
// 有订单到期时在此落库过期状态；只有到达刷新点才统一补满槽位（策划 0.5.1）。
func (s *OrderService) List(ctx context.Context, accountID string) ([]OrderView, error) {
	now := s.now()
	nowMs := now.UnixMilli()
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if !s.refreshDue(acct, nowMs) {
		return s.buildViews(acct, nowMs), nil
	}
	var out []OrderView
	err = s.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, accountID)
		if err != nil {
			return mapStoreErr(err)
		}
		if err := s.expireAndRefill(a, now, nowMs); err != nil {
			return err
		}
		out = s.buildViews(a, nowMs)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *OrderService) buildViews(acct *domain.Account, nowMs int64) []OrderView {
	out := make([]OrderView, 0, len(acct.Orders))
	for _, o := range acct.Orders {
		out = append(out, toOrderView(o, s.catalog, acct.Inventory, nowMs, s.opts.ExpiringSoon))
	}
	return out
}

// refreshDue 判断本次读取是否需要落库（有过期订单，或刷新点已到）。
func (s *OrderService) refreshDue(acct *domain.Account, nowMs int64) bool {
	var latestExpired int64
	for _, o := range acct.Orders {
		if o.Status == domain.OrderStatusOpen && orderExpired(o, nowMs) {
			return true
		}
		if o.Status == domain.OrderStatusExpired && o.ExpiresAt > latestExpired {
			latestExpired = o.ExpiresAt
		}
	}
	if latestExpired == 0 || latestExpired <= acct.LastRefillAt {
		return false
	}
	return nowMs >= s.nextRefillAt(latestExpired)
}

// nextRefillAt 返回严格晚于 ms 的下一个刷新点，按 RefillInterval 对齐到固定时刻。
func (s *OrderService) nextRefillAt(ms int64) int64 {
	step := s.opts.RefillInterval.Milliseconds()
	if step <= 0 {
		step = 4 * 60 * 60 * 1000
	}
	return (ms/step + 1) * step
}

// expireAndRefill 把到期订单置为 expired，并在下一个刷新点统一补满。
// 过期本身不扣金币/经验、不动仓库：已交付部分不受处罚。
func (s *OrderService) expireAndRefill(acct *domain.Account, now time.Time, nowMs int64) error {
	var latestExpired int64
	for i := range acct.Orders {
		o := &acct.Orders[i]
		if o.Status == domain.OrderStatusExpired && o.ExpiresAt > latestExpired {
			latestExpired = o.ExpiresAt
		}
		if o.Status != domain.OrderStatusOpen || !orderExpired(*o, nowMs) {
			continue
		}
		o.Status = domain.OrderStatusExpired
		if o.ExpiresAt > latestExpired {
			latestExpired = o.ExpiresAt
		}
	}
	if latestExpired == 0 || latestExpired <= acct.LastRefillAt {
		return nil
	}
	tick := s.nextRefillAt(latestExpired)
	if nowMs < tick {
		return nil // 未到刷新点，槽位先空着
	}
	open := 0
	for i := range acct.Orders {
		if acct.Orders[i].Status == domain.OrderStatusOpen {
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
	acct.LastRefillAt = tick
	acct.UpdatedAt = nowMs
	return nil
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
		if orderExpired(*order, nowMs) {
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
		syncLevel(s.opts.Levels, acct)
		gained := make([]InventoryItem, 0, len(order.RewardItems)+1)
		for _, reward := range order.RewardItems {
			acct.Inventory[reward.ItemID] += reward.Qty
			gained = append(gained, InventoryItem{ItemID: reward.ItemID, Name: s.catalog.ItemName(reward.ItemID), Qty: reward.Qty})
		}
		order.Status = domain.OrderStatusCompleted
		order.CompletedAt = nowMs

		syncLevel(s.opts.Levels, acct)
		s.quest.Advance(acct, QuestEvent{Type: domain.QuestTypeOrder, Qty: 1})
		// 过期槽位等刷新点；交付的槽位立即补一张，保持可接单数量。
		if err := s.expireAndRefill(acct, now, nowMs); err != nil {
			return err
		}
		open := 0
		for i := range acct.Orders {
			if acct.Orders[i].Status == domain.OrderStatusOpen {
				open++
			}
		}
		if open < s.opts.OpenCount {
			fresh, genErr := s.NewOrder(acct.ID, acct.Level, now)
			if genErr != nil {
				return fmt.Errorf("生成补单失败: %w", genErr)
			}
			acct.Orders = append(acct.Orders, fresh)
		}
		acct.UpdatedAt = nowMs

		result = ActionResult{
			Player:    toPlayerView(acct),
			Inventory: toInventoryView(acct, s.catalog),
			Gained:    gained,
		}
		view := toOrderView(*order, s.catalog, acct.Inventory, nowMs, s.opts.ExpiringSoon)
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

func toOrderView(o domain.Order, catalog *game.Catalog, inventory map[string]int64, nowMs int64, expiringSoon time.Duration) OrderView {
	status := o.Status
	if status == domain.OrderStatusOpen && orderExpired(o, nowMs) {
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
	var remaining int64
	if status == domain.OrderStatusOpen && o.ExpiresAt > 0 {
		remaining = (o.ExpiresAt - nowMs) / 1000
		if remaining < 0 {
			remaining = 0
		}
	}
	expiringSoonFlag := remaining > 0 && remaining <= int64(expiringSoon/time.Second)
	return OrderView{
		ID:               o.ID,
		Requirements:     reqs,
		RewardCoins:      o.RewardCoins,
		RewardItems:      rewards,
		Status:           status,
		CreatedAt:        o.CreatedAt,
		ExpiresAt:        o.ExpiresAt,
		RemainingSeconds: remaining,
		ExpiringSoon:     expiringSoonFlag,
		CompletedAt:      o.CompletedAt,
		CanComplete:      can,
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
