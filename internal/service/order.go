package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/events"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/store"
)

// OrderFirstOptions 新手首单：固定作物与奖励，占固定槽位，不参与 TTL/刷新替换。
type OrderFirstOptions struct {
	Enabled bool
	CropID  string
	Qty     int
	// RewardCoins/RewardExp 为 0 时按订单倍率现算。
	RewardCoins int64
	RewardExp   int64
	// PersistentUntilStep 新手链完成到该步数后移除该单。
	PersistentUntilStep int
}

// OrderOptions 订单玩法参数（策划 0.5.2）。
type OrderOptions struct {
	// SlotCount 订单槽位总数，首单也占一个槽位。
	SlotCount int
	// RefreshHours 刷新点的绝对时刻（小时），按 Location 解释。
	RefreshHours []int
	// Location 刷新时区，默认 Asia/Shanghai。
	Location *time.Location
	// TTL 订单有效期；与刷新点相互独立。
	TTL time.Duration
	// ExpiringSoon 到期前倒计时提示窗口。
	ExpiringSoon time.Duration
	Growth       float64
	CoinRate     float64
	ExpRate      float64
	// MaxOrdersPerCrop 同一作物同时存在的订单上限。
	MaxOrdersPerCrop int
	BaseQty          []domain.OrderBaseQty
	FirstOrder       OrderFirstOptions
	Levels           []domain.LevelDef
	QuestSteps       []domain.QuestStepDef
}

// OrderService 订单生成与结算。所有校验与扣减都在服务端事务内完成。
type OrderService struct {
	store   store.Store
	catalog *game.Catalog
	bus     *events.Bus
	opts    OrderOptions
	quest   *QuestTracker
	baseQty map[string]domain.OrderBaseQty
	now     func() time.Time
}

// NewOrderService 创建订单服务。
func NewOrderService(st store.Store, catalog *game.Catalog, bus *events.Bus, opts OrderOptions) *OrderService {
	if opts.SlotCount <= 0 {
		opts.SlotCount = 3
	}
	if len(opts.RefreshHours) == 0 {
		opts.RefreshHours = []int{0, 6, 12, 18}
	}
	if opts.Location == nil {
		loc, err := time.LoadLocation("Asia/Shanghai")
		if err != nil {
			loc = time.FixedZone("CST", 8*60*60)
		}
		opts.Location = loc
	}
	if opts.TTL <= 0 {
		opts.TTL = 24 * time.Hour
	}
	if opts.ExpiringSoon <= 0 || opts.ExpiringSoon >= opts.TTL {
		opts.ExpiringSoon = 3 * time.Hour
		if opts.ExpiringSoon >= opts.TTL {
			opts.ExpiringSoon = opts.TTL / 2
		}
	}
	if opts.Growth <= 0 {
		opts.Growth = game.DefaultOrderLevelScaling
	}
	if opts.CoinRate <= 0 {
		opts.CoinRate = game.DefaultOrderCoinRate
	}
	if opts.ExpRate <= 0 {
		opts.ExpRate = game.DefaultOrderExpRate
	}
	if opts.MaxOrdersPerCrop <= 0 {
		opts.MaxOrdersPerCrop = 1
	}
	baseQty := make(map[string]domain.OrderBaseQty, len(opts.BaseQty))
	for _, base := range opts.BaseQty {
		baseQty[base.CropID] = base
	}
	return &OrderService{
		store: st, catalog: catalog, bus: bus, opts: opts,
		quest:   NewQuestTracker(opts.QuestSteps, opts.Levels),
		baseQty: baseQty,
		now:     time.Now,
	}
}

// SlotCount 返回订单槽位总数。
func (s *OrderService) SlotCount() int { return s.opts.SlotCount }

// LatestRefreshPoint 返回不晚于 now 的最近一个刷新点（按配置时区的绝对时刻）。
func (s *OrderService) LatestRefreshPoint(now time.Time) time.Time {
	t := now.In(s.opts.Location)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, s.opts.Location)
	hour := -1
	for _, h := range s.opts.RefreshHours {
		if h <= t.Hour() {
			hour = h
		}
	}
	if hour < 0 {
		// 还没到今天第一个刷新点：取昨天最后一个刷新点。
		day = day.AddDate(0, 0, -1)
		hour = s.opts.RefreshHours[len(s.opts.RefreshHours)-1]
	}
	return time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, s.opts.Location)
}

// LatestRefreshPointMs 返回最近刷新点的毫秒时间戳。
func (s *OrderService) LatestRefreshPointMs(now time.Time) int64 {
	return s.LatestRefreshPoint(now).UnixMilli()
}

// NextRefreshPointMs 返回严格晚于 now 的下一个刷新点毫秒时间戳，供客户端倒计时。
func (s *OrderService) NextRefreshPointMs(now time.Time) int64 {
	latest := s.LatestRefreshPoint(now)
	next := latest.AddDate(0, 0, 1)
	for _, h := range s.opts.RefreshHours {
		candidate := time.Date(latest.Year(), latest.Month(), latest.Day(), h, 0, 0, 0, s.opts.Location)
		if candidate.After(now) {
			next = candidate
			break
		}
	}
	return next.UnixMilli()
}

// newOrderLocked 在事务内按已占用订单数生成订单，不额外读库。
func (s *OrderService) newOrderLocked(accountID string, level int, now time.Time, perCrop map[string]int) (domain.Order, error) {
	available := make([]domain.CropDef, 0, len(s.baseQty))
	for _, def := range s.catalog.Crops() {
		if def.UnlockLevel > level {
			continue
		}
		if _, ok := s.baseQty[def.ID]; !ok {
			continue
		}
		available = append(available, def)
	}
	if len(available) == 0 {
		return domain.Order{}, fmt.Errorf("等级 %d 没有可下单的作物", level)
	}
	pool := make([]domain.CropDef, 0, len(available))
	for _, def := range available {
		if perCrop[def.ID] < s.opts.MaxOrdersPerCrop {
			pool = append(pool, def)
		}
	}
	if len(pool) == 0 {
		// 所有已解锁作物都占满上限时允许重复，否则低等级玩家会没有订单。
		pool = available
	}
	def := pool[rand.IntN(len(pool))]
	base := s.baseQty[def.ID]
	qty := game.OrderQtyAt(base, level, s.opts.Growth)
	draft, err := s.catalog.BuildOrder(def.ID, qty, s.opts.CoinRate, s.opts.ExpRate)
	if err != nil {
		return domain.Order{}, err
	}
	nowMs := now.UnixMilli()
	createdAt := nowMs
	return domain.Order{
		ID:           idgen.New("ord"),
		AccountID:    accountID,
		Status:       domain.OrderStatusOpen,
		Requirements: draft.Requirements,
		RewardCoins:  draft.RewardCoins,
		RewardExp:    draft.RewardExp,
		CreatedAt:    createdAt,
		ExpiresAt:    nowMs + s.opts.TTL.Milliseconds(),
	}, nil
}

// NewFirstOrder 按配置生成新手首单；未配置固定首单时 ok=false。
func (s *OrderService) NewFirstOrder(accountID string, now time.Time) (domain.Order, bool, error) {
	first := s.opts.FirstOrder
	if !first.Enabled || first.CropID == "" || first.Qty <= 0 {
		return domain.Order{}, false, nil
	}
	draft, err := s.catalog.BuildOrder(first.CropID, first.Qty, s.opts.CoinRate, s.opts.ExpRate)
	if err != nil {
		return domain.Order{}, false, err
	}
	// 固定奖励（策划 0.5.2 首单 58 币 / 7 XP）优先于按倍率现算。
	coins, exp := first.RewardCoins, first.RewardExp
	if coins <= 0 {
		coins = draft.RewardCoins
	}
	if exp <= 0 {
		exp = draft.RewardExp
	}
	return domain.Order{
		ID:           idgen.New("ord"),
		AccountID:    accountID,
		Status:       domain.OrderStatusOpen,
		Requirements: draft.Requirements,
		RewardCoins:  coins,
		RewardExp:    exp,
		CreatedAt:    now.UnixMilli(),
		ExpiresAt:    0, // 不受 TTL 约束：新手链第 N 步完成前一直保留
	}, true, nil
}

// InitAccount 初始化新账号的订单槽位：固定首单 + 普通订单补满，并把刷新点对齐到当前最近刷新点，
// 避免上线瞬间因为 0 值触发一次“过期补单”。
func (s *OrderService) InitAccount(acct *domain.Account, now time.Time) error {
	perCrop := make(map[string]int)
	if first, ok, err := s.NewFirstOrder(acct.ID, now); err != nil {
		return fmt.Errorf("初始化新手首单失败: %w", err)
	} else if ok {
		acct.Orders = append(acct.Orders, first)
		if def, found := s.catalog.CropByProduct(first.Requirements[0].ItemID); found {
			perCrop[def.ID]++
		}
	}
	for len(acct.Orders) < s.opts.SlotCount {
		order, err := s.newOrderLocked(acct.ID, acct.Level, now, perCrop)
		if err != nil {
			return fmt.Errorf("初始化订单失败: %w", err)
		}
		if def, found := s.catalog.CropByProduct(order.Requirements[0].ItemID); found {
			perCrop[def.ID]++
		}
		acct.Orders = append(acct.Orders, order)
	}
	acct.LastRefillPoint = s.LatestRefreshPointMs(now)
	return nil
}

// orderExpired 判断订单是否过期；expires_at=0 视为不过期（新手首单）。
func orderExpired(o domain.Order, nowMs int64) bool {
	return o.ExpiresAt > 0 && nowMs >= o.ExpiresAt
}

// openOrderCount 统计可接单数量。
func openOrderCount(acct *domain.Account) int {
	n := 0
	for i := range acct.Orders {
		if acct.Orders[i].Status == domain.OrderStatusOpen {
			n++
		}
	}
	return n
}

// cropsInOpenOrders 统计可接单里每种作物的数量，用于 MaxOrdersPerCrop。
func (s *OrderService) cropsInOpenOrders(acct *domain.Account) map[string]int {
	out := make(map[string]int)
	for i := range acct.Orders {
		o := acct.Orders[i]
		if o.Status != domain.OrderStatusOpen {
			continue
		}
		for _, req := range o.Requirements {
			if def, ok := s.catalog.CropByProduct(req.ItemID); ok {
				out[def.ID]++
			}
		}
	}
	return out
}

// List 返回账号当前订单。
// 有订单到期、首单可移除或刷新点已到时在此落库；过期只移除槽位，不立即补单。
func (s *OrderService) List(ctx context.Context, accountID string) ([]OrderView, error) {
	now := s.now()
	nowMs := now.UnixMilli()
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if !s.reconcileDue(acct, now, nowMs) {
		return s.buildViews(acct, nowMs), nil
	}
	var out []OrderView
	err = s.store.Update(ctx, func(tx store.Tx) error {
		a, err := tx.Account(ctx, accountID)
		if err != nil {
			return mapStoreErr(err)
		}
		expired := s.reconcile(a, now, nowMs)
		logOrderExpiry(accountID, expired)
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

// reconcileDue 判断本次读取是否需要落库。
func (s *OrderService) reconcileDue(acct *domain.Account, now time.Time, nowMs int64) bool {
	if s.firstOrderRemovable(acct) {
		return true
	}
	for i := range acct.Orders {
		if acct.Orders[i].Status == domain.OrderStatusOpen && orderExpired(acct.Orders[i], nowMs) {
			return true
		}
	}
	return acct.LastRefillPoint < s.LatestRefreshPointMs(now)
}

// firstOrderRemovable 新手链到达指定步数后，首单（expires_at=0）应当移除。
func (s *OrderService) firstOrderRemovable(acct *domain.Account) bool {
	if !s.opts.FirstOrder.Enabled || s.opts.FirstOrder.CropID == "" {
		return false
	}
	if acct.QuestStep < s.opts.FirstOrder.PersistentUntilStep {
		return false
	}
	for i := range acct.Orders {
		if acct.Orders[i].ExpiresAt == 0 {
			return true
		}
	}
	return false
}

// reconcile 执行一轮订单状态结算，返回本次因过期被移除的订单用于留日志。
// 顺序：首单移除 → TTL 过期移除 → 刷新点补满（只补一次）。
func (s *OrderService) reconcile(acct *domain.Account, now time.Time, nowMs int64) []domain.Order {
	var expired []domain.Order
	var kept []domain.Order
	removeFirst := s.firstOrderRemovable(acct)
	for i := range acct.Orders {
		o := acct.Orders[i]
		if removeFirst && o.ExpiresAt == 0 {
			expired = append(expired, o)
			continue
		}
		if o.Status == domain.OrderStatusOpen && orderExpired(o, nowMs) {
			// 到期即移除槽位：不扣金币/经验/仓库，已交付部分不处罚。
			expired = append(expired, o)
			continue
		}
		kept = append(kept, o)
	}
	acct.Orders = kept

	latest := s.LatestRefreshPointMs(now)
	if acct.LastRefillPoint < latest {
		perCrop := s.cropsInOpenOrders(acct)
		for openOrderCount(acct) < s.opts.SlotCount {
			order, err := s.newOrderLocked(acct.ID, acct.Level, now, perCrop)
			if err != nil {
				// 配置异常时保持现状，不阻塞读取；下次读取会继续尝试。
				break
			}
			if def, ok := s.catalog.CropByProduct(order.Requirements[0].ItemID); ok {
				perCrop[def.ID]++
			}
			acct.Orders = append(acct.Orders, order)
		}
		acct.LastRefillPoint = latest
	}
	acct.UpdatedAt = nowMs
	return expired
}

func logOrderExpiry(accountID string, expired []domain.Order) {
	for _, o := range expired {
		slog.Info("订单槽位移除", "account_id", accountID, "order_id", o.ID, "expires_at", o.ExpiresAt,
			"status", o.Status, "reason", "ttl_or_first_order")
	}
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
		expired := s.reconcile(acct, now, nowMs)
		logOrderExpiry(accountID, expired)
		if openOrderCount(acct) < s.opts.SlotCount {
			fresh, genErr := s.newOrderLocked(acct.ID, acct.Level, now, s.cropsInOpenOrders(acct))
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
