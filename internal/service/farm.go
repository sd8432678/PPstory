package service

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"time"

	"github.com/ppstory/server/internal/cache"
	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/events"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/protocol"
	"github.com/ppstory/server/internal/stage2"
	"github.com/ppstory/server/internal/stage3"
	"github.com/ppstory/server/internal/store"
)

// FarmOptions 农场玩法参数。
type FarmOptions struct {
	StealCooldown time.Duration
	StealPerVisit int
	// DailyAttempts 攻方每日偷菜上限；DailyResetHour 为游戏日重置点（默认 04:00）。
	DailyAttempts  int
	DailyResetHour int
	Levels         []domain.LevelDef
	PlotUnlocks    []domain.PlotUnlockDef
	QuestSteps     []domain.QuestStepDef
	Neighbors      NeighborOptions
	// Growth 阶段 3 生长事件配置；nil 表示关闭。
	Growth *stage3.GrowthEvents
}

// FarmService 农场核心逻辑：种植、收获、拜访、偷菜。
// 所有产量与状态都由服务端计算，客户端只发“意图”。
type FarmService struct {
	store    store.Store
	catalog  *game.Catalog
	bus      *events.Bus
	opts     FarmOptions
	cooldown cache.CooldownStore
	// kv 邻居推荐结果缓存；nil 表示每次实时计算（单测/本地）。
	kv cache.KVStore
	// stage2 阶段 2 配置；nil 表示未启用（保持阶段 1 行为）。
	stage2 *stage2.Config
	// randFloat 守夜拦截判定，测试可注入固定值。
	randFloat func() float64
	unlocks   map[int]domain.PlotUnlockDef
	quest     *QuestTracker
	now       func() time.Time
}

// NewFarmService 创建农场服务。cooldown 生产环境传入 Redis 实现。
func NewFarmService(st store.Store, catalog *game.Catalog, bus *events.Bus, opts FarmOptions, cooldown cache.CooldownStore) *FarmService {
	if opts.StealPerVisit <= 0 {
		opts.StealPerVisit = 1
	}
	if opts.DailyAttempts <= 0 {
		opts.DailyAttempts = 10
	}
	if opts.DailyResetHour <= 0 {
		opts.DailyResetHour = 4
	}
	opts.Neighbors = opts.Neighbors.withDefaults()
	return &FarmService{
		store:     st,
		catalog:   catalog,
		bus:       bus,
		opts:      opts,
		cooldown:  cooldown,
		unlocks:   makePlotUnlockMap(opts.PlotUnlocks),
		quest:     NewQuestTracker(opts.QuestSteps, opts.Levels),
		randFloat: rand.Float64,
		now:       time.Now,
	}
}

// SetNeighborCache 注入邻居推荐结果缓存（生产为 Redis，多实例共享）。nil 表示关闭缓存。
func (s *FarmService) SetNeighborCache(kv cache.KVStore) { s.kv = kv }

// SetStage2Config 注入阶段 2 配置，用于同部落偷菜拒绝与守夜拦截。
func (s *FarmService) SetStage2Config(cfg *stage2.Config) { s.stage2 = cfg }

func makePlotUnlockMap(defs []domain.PlotUnlockDef) map[int]domain.PlotUnlockDef {
	out := make(map[int]domain.PlotUnlockDef, len(defs))
	for _, def := range defs {
		out[def.Index-1] = def // 转成 0 基 plot_index
	}
	return out
}

// Snapshot 返回自己农场的完整快照。
func (s *FarmService) Snapshot(ctx context.Context, accountID string) (*FarmView, error) {
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	now := s.now()
	nowMs := now.UnixMilli()
	if err := s.ensurePlotEventsFor(ctx, acct); err != nil {
		return nil, err
	}
	if err := s.ensureTutorialEvent(ctx, acct); err != nil {
		return nil, err
	}
	view := s.buildFarm(acct, nowMs)
	events, err := s.loadPlotEvents(ctx, acct)
	if err != nil {
		return nil, err
	}
	for i := range view.Plots {
		view.Plots[i].Event = plotEventView(events, view.Plots[i].Index, nowMs)
	}
	guard, err := s.guardView(ctx, accountID, nowMs)
	if err != nil {
		return nil, err
	}
	view.Guard = guard
	attempts, err := s.loadStealAttempts(ctx, accountID, now)
	if err != nil {
		return nil, err
	}
	view.StealAttempts = attempts
	quota, err := s.careQuotaView(ctx, accountID, acct.TribeID, now)
	if err != nil {
		return nil, err
	}
	view.CareQuota = quota
	return view, nil
}

// Inventory 返回仓库列表。
func (s *FarmService) Inventory(ctx context.Context, accountID string) ([]InventoryItem, error) {
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	return toInventoryView(acct, s.catalog), nil
}

// Player 返回玩家基础信息。
func (s *FarmService) Player(ctx context.Context, accountID string) (PlayerView, error) {
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return PlayerView{}, mapStoreErr(err)
	}
	return toPlayerView(acct), nil
}

// Plant 播种：校验地块/等级/种子，消耗种子并在服务端封盘产量。
func (s *FarmService) Plant(ctx context.Context, accountID string, plotIndex int, cropID string) (*ActionResult, error) {
	def, ok := s.catalog.Crop(cropID)
	if !ok {
		return nil, InvalidParam("未知作物: %s", cropID)
	}
	now := s.now()
	nowMs := now.UnixMilli()
	var farm FarmView
	err := s.store.Update(ctx, func(tx store.Tx) error {
		acct, err := tx.Account(ctx, accountID)
		if err != nil {
			return mapStoreErr(err)
		}
		syncLevel(s.opts.Levels, acct)
		if plotIndex < 0 || plotIndex >= len(acct.Plots) {
			return NotFound("地块不存在")
		}
		plot := &acct.Plots[plotIndex]
		if !plot.Unlocked {
			return Forbidden("地块尚未解锁")
		}
		if effectiveState(*plot, nowMs) != domain.PlotStateEmpty {
			return Conflict("地块不是空闲状态")
		}
		if acct.Level < def.UnlockLevel {
			return Forbidden("等级不足，无法种植该作物")
		}
		if acct.Inventory[def.SeedItemID] <= 0 {
			return Insufficient("%s 不足", s.catalog.ItemName(def.SeedItemID))
		}
		acct.Inventory[def.SeedItemID]--
		plot.State = domain.PlotStateGrowing
		plot.CropID = def.ID
		plot.PlantedAt = nowMs
		plot.RipeAt = nowMs + int64(def.GrowSeconds)*1000
		plot.YieldTotal = game.SealedYield(fmt.Sprintf("%s|%d|%d|%s", accountID, plotIndex, nowMs, def.ID), def)
		plot.StolenQty = 0
		plot.StealCount = 0
		s.quest.Advance(acct, QuestEvent{Type: domain.QuestTypePlant, CropID: def.ID, Qty: 1})
		acct.UpdatedAt = nowMs
		farm = *s.buildFarm(acct, nowMs)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.publishFarm(accountID, "plant", farm.Plots)
	s.bus.Publish(accountID, EventAccountUpdated, AccountUpdatedData{Player: farm.Player, Inventory: farm.Inventory})
	return &ActionResult{Player: farm.Player, Farm: &farm}, nil
}

// Harvest 收获：以服务端封盘产量减去被偷数量结算，随后清空地块。
// 若该茬有未处理的生长事件，产量按 untreatedYieldRate 减产（绝不枯萎、不延长成熟）。
func (s *FarmService) Harvest(ctx context.Context, accountID string, plotIndex int) (*ActionResult, error) {
	now := s.now()
	nowMs := now.UnixMilli()
	pendingCycle, untreated, err := s.harvestEventState(ctx, accountID, plotIndex)
	if err != nil {
		return nil, err
	}
	var farm FarmView
	var gained []InventoryItem
	var resolvedEvent bool
	err = s.store.Update(ctx, func(tx store.Tx) error {
		acct, err := tx.Account(ctx, accountID)
		if err != nil {
			return mapStoreErr(err)
		}
		syncLevel(s.opts.Levels, acct)
		if plotIndex < 0 || plotIndex >= len(acct.Plots) {
			return NotFound("地块不存在")
		}
		plot := &acct.Plots[plotIndex]
		if effectiveState(*plot, nowMs) != domain.PlotStateRipe {
			if effectiveState(*plot, nowMs) == domain.PlotStateGrowing {
				return Conflict("作物尚未成熟")
			}
			return Conflict("地块没有可收获的作物")
		}
		def, ok := s.catalog.Crop(plot.CropID)
		if !ok {
			return Internal(fmt.Errorf("作物配置缺失: %s", plot.CropID))
		}
		qty := plot.YieldTotal - plot.StolenQty
		if qty < 0 {
			qty = 0
		}
		// 未处理的生长事件只影响本茬产量；种植时间未变才说明事件属于当前茬。
		if untreated && domain.CycleKey(accountID, plotIndex, plot.PlantedAt) == pendingCycle {
			qty = untreatedYield(qty, s.growthConfig().UntreatedYieldRate)
			resolvedEvent = true
		}
		if qty > 0 {
			acct.Inventory[def.YieldItemID] += int64(qty)
			// 经验按作物配置单次结算，与产量多少无关。
			acct.Exp += def.Exp
			syncLevel(s.opts.Levels, acct)
			gained = append(gained, InventoryItem{ItemID: def.YieldItemID, Name: def.Name, Qty: int64(qty)})
		}
		*plot = domain.Plot{Index: plot.Index, Unlocked: plot.Unlocked, State: domain.PlotStateEmpty}
		s.quest.Advance(acct, QuestEvent{Type: domain.QuestTypeHarvest, CropID: def.ID, Qty: 1})
		// 阶段 3 第 8 步「累计收获 6 块」按单块收获次数累计：当前没有批量收获接口，
		// 每收一块同时发 batch_harvest 与 harvest 两个事件。
		s.quest.Advance(acct, QuestEvent{Type: domain.QuestTypeBatchHarvest, Qty: 1})
		acct.UpdatedAt = nowMs
		farm = *s.buildFarm(acct, nowMs)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if resolvedEvent {
		// 收获已提交：事件结算失败不回滚产量（该茬已结束，不可能再次收获），
		// 最差结果是事件保留 pending，不影响后续地块。
		_, _, _ = s.store.ResolvePlotEvent(ctx, accountID, plotIndex, pendingCycle, accountID, nowMs)
	}
	s.publishFarm(accountID, "harvest", farm.Plots)
	s.bus.Publish(accountID, EventAccountUpdated, AccountUpdatedData{Player: farm.Player, Inventory: farm.Inventory})
	return &ActionResult{Player: farm.Player, Farm: &farm, Gained: gained}, nil
}

// UnlockPlot 解锁地块：校验等级与金币，扣费后返回最新农场。
// 价格由 game.PlotUnlockPrice 按地块序号计算，服务端为唯一权威。
func (s *FarmService) UnlockPlot(ctx context.Context, accountID string, plotIndex int) (*ActionResult, error) {
	nowMs := s.now().UnixMilli()
	var cost int64
	var farm FarmView
	err := s.store.Update(ctx, func(tx store.Tx) error {
		acct, err := tx.Account(ctx, accountID)
		if err != nil {
			return mapStoreErr(err)
		}
		syncLevel(s.opts.Levels, acct)
		if plotIndex < 0 || plotIndex >= len(acct.Plots) {
			return NotFound("地块不存在")
		}
		plot := &acct.Plots[plotIndex]
		if plot.Unlocked {
			return Conflict("地块已解锁")
		}
		def, ok := s.unlocks[plotIndex]
		if !ok {
			return Internal(fmt.Errorf("地块 %d 缺少解锁配置", plotIndex+1))
		}
		cap := game.PlotCapForLevel(s.opts.Levels, acct.Level)
		if acct.PlotCount >= cap {
			return Forbidden("当前等级最多拥有 %d 块地块，请先升级", cap)
		}
		if acct.Level < def.UnlockLevel {
			return Forbidden("需要达到 %d 级才能解锁该地块", def.UnlockLevel)
		}
		cost = def.Price
		if cost <= 0 {
			return Internal(fmt.Errorf("地块 %d 解锁价格配置异常", plotIndex+1))
		}
		if acct.Coins < cost {
			return NoCoins("金币不足，解锁需要 %d 金币", cost)
		}
		acct.Coins -= cost
		plot.Unlocked = true
		if plot.State == "" {
			plot.State = domain.PlotStateEmpty
		}
		acct.PlotCount++
		if acct.PlotCount > len(acct.Plots) {
			acct.PlotCount = len(acct.Plots)
		}
		// 阶段 3 第 10 步「解锁地块」：把 0 基地块序号交给 tracker 与步骤 target 比较，
		// 只有解锁到目标地块才计数，其他解锁不会误计。
		s.quest.Advance(acct, QuestEvent{Type: domain.QuestTypeUnlockPlot, Index: plotIndex, Qty: 1})
		acct.UpdatedAt = nowMs
		farm = *s.buildFarm(acct, nowMs)
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.publishFarm(accountID, "unlock", farm.Plots)
	s.bus.Publish(accountID, EventAccountUpdated, AccountUpdatedData{Player: farm.Player, Inventory: farm.Inventory})
	return &ActionResult{Player: farm.Player, Farm: &farm, Cost: cost}, nil
}

// Sell 出售仓库产物：单价取服务端作物配置，客户端只上报 item_id 与数量。
func (s *FarmService) Sell(ctx context.Context, accountID, itemID string, qty int) (*ActionResult, error) {
	if qty <= 0 {
		return nil, InvalidParam("出售数量必须大于 0")
	}
	def, ok := s.catalog.CropByProduct(itemID)
	if !ok || def.SellPrice <= 0 {
		return nil, InvalidParam("该物品不可出售")
	}
	nowMs := s.now().UnixMilli()
	var farm FarmView
	var sold SoldView
	err := s.store.Update(ctx, func(tx store.Tx) error {
		acct, err := tx.Account(ctx, accountID)
		if err != nil {
			return mapStoreErr(err)
		}
		have := acct.Inventory[itemID]
		if have < int64(qty) {
			return Insufficient("%s 不足，当前 %d 个", s.catalog.ItemName(itemID), have)
		}
		acct.Inventory[itemID] = have - int64(qty)
		if acct.Inventory[itemID] <= 0 {
			delete(acct.Inventory, itemID)
		}
		coins := int64(qty) * def.SellPrice
		acct.Coins += coins
		s.quest.Advance(acct, QuestEvent{Type: domain.QuestTypeSell, CropID: def.ID, Qty: qty})
		acct.UpdatedAt = nowMs
		sold = SoldView{
			ItemID:    itemID,
			Name:      s.catalog.ItemName(itemID),
			Qty:       int64(qty),
			UnitPrice: def.SellPrice,
			Coins:     coins,
		}
		farm = *s.buildFarm(acct, nowMs)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.bus.Publish(accountID, EventAccountUpdated, AccountUpdatedData{Player: farm.Player, Inventory: farm.Inventory})
	return &ActionResult{Player: farm.Player, Inventory: farm.Inventory, Sold: &sold}, nil
}

// Visit 拜访他人农场。只暴露“是否可偷”，不返回产量细节。
func (s *FarmService) Visit(ctx context.Context, viewerID, targetID string) (*VisitView, error) {
	viewer, err := s.store.GetAccount(ctx, viewerID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	target, err := s.store.GetAccount(ctx, targetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, NotFound("农场不存在")
		}
		return nil, err
	}
	records, err := s.store.ListStealsByThief(ctx, viewerID, 200)
	if err != nil {
		return nil, err
	}
	stolen := make(map[string]struct{}, len(records))
	for _, r := range records {
		stolen[r.CycleKey] = struct{}{}
	}
	now := s.now()
	nowMs := now.UnixMilli()
	if err := s.ensurePlotEventsFor(ctx, target); err != nil {
		return nil, err
	}
	events, err := s.loadPlotEvents(ctx, target)
	if err != nil {
		return nil, err
	}
	view := &VisitView{
		Player:     toPlayerView(target),
		Plots:      make([]VisitPlotView, 0, len(target.Plots)),
		ServerTime: nowMs,
	}
	for i := range target.Plots {
		plot := target.Plots[i]
		state := effectiveState(plot, nowMs)
		item := VisitPlotView{
			Index:         plot.Index,
			State:         state,
			RipeAt:        plot.RipeAt,
			RemainSeconds: remainSeconds(plot.RipeAt, nowMs),
		}
		if state != domain.PlotStateEmpty {
			if def, ok := s.catalog.Crop(plot.CropID); ok {
				item.CropID = def.ID
				item.CropName = def.Name
			}
			cycle := domain.CycleKey(targetID, plot.Index, plot.PlantedAt)
			_, already := stolen[cycle]
			item.AlreadyStolen = already
			remaining := plot.YieldTotal - plot.StolenQty
			item.Stealable = state == domain.PlotStateRipe && remaining > 0 && !already && viewerID != targetID
		}
		item.Event = plotEventView(events, plot.Index, nowMs)
		view.Plots = append(view.Plots, item)
	}
	guard, err := s.guardView(ctx, targetID, nowMs)
	if err != nil {
		return nil, err
	}
	view.Guard = guard
	attempts, err := s.loadStealAttempts(ctx, viewerID, now)
	if err != nil {
		return nil, err
	}
	view.StealAttempts = attempts
	quota, err := s.careQuotaView(ctx, viewerID, viewer.TribeID, now)
	if err != nil {
		return nil, err
	}
	view.CareQuota = quota
	return view, nil
}

// dailyResetStart 返回最近一个 04:00 游戏日起点。
func (s *FarmService) dailyResetStart(now time.Time) time.Time {
	return stage2DayStart(now, s.opts.Neighbors.Location, s.opts.DailyResetHour)
}

// stealAttemptsView 构造当日偷菜次数视图。
func (s *FarmService) stealAttemptsView(used int, now time.Time) *StealAttemptsView {
	limit := s.opts.DailyAttempts
	if limit <= 0 {
		limit = 10
	}
	remaining := limit - used
	if remaining < 0 {
		remaining = 0
	}
	return &StealAttemptsView{
		Used: used, Limit: limit, Remaining: remaining,
		ResetsAt: s.dailyResetStart(now).AddDate(0, 0, 1).UnixMilli(),
	}
}

// loadStealAttempts 读取账号当日已用次数并转换为视图。
func (s *FarmService) loadStealAttempts(ctx context.Context, accountID string, now time.Time) (*StealAttemptsView, error) {
	used, err := s.store.GetStealAttempts(ctx, accountID, s.dailyResetStart(now).UnixMilli())
	if err != nil {
		return nil, err
	}
	return s.stealAttemptsView(used, now), nil
}
func (s *FarmService) guardView(ctx context.Context, targetID string, nowMs int64) (*TribeGuardView, error) {
	if s.stage2 == nil {
		return nil, nil
	}
	g, err := s.store.GetTribeGuard(ctx, targetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if g.ExpiresAt <= nowMs {
		return nil, nil
	}
	remain := (g.ExpiresAt - nowMs + 999) / 1000
	if remain < 0 {
		remain = 0
	}
	return &TribeGuardView{
		Active:           true,
		ExpiresAt:        g.ExpiresAt,
		RemainingSeconds: remain,
		DurationSeconds:  s.stage2.Aid.Guard.DurationSeconds,
		StealBlockChance: s.stage2.Aid.Guard.StealBlockChance,
	}, nil
}

// Steal 偷菜：客户端只上报目标地块，数量与归属全部由服务端裁决。
// 同一个 (thief, 地块, 茬) 只能成功一次，数据库唯一索引兜底。
var (
	// errStealDailyExhausted 攻方当日偷菜次数已用完（由事务内计数返回）。
	errStealDailyExhausted = errors.New("service: 今日偷菜次数已用完")
)

func (s *FarmService) Steal(ctx context.Context, thiefID, victimID string, plotIndex int) (*ActionResult, error) {
	if thiefID == victimID {
		return nil, Forbidden("不能偷自己的菜")
	}
	now := s.now()
	nowMs := now.UnixMilli()
	acquired, err := s.acquireStealSlot(ctx, thiefID)
	if err != nil {
		return nil, err
	}
	if !acquired {
		wait := int((s.opts.StealCooldown + time.Second - 1) / time.Second)
		if wait < 1 {
			wait = 1
		}
		return nil, RateLimited("偷菜太频繁，请 %d 秒后再试", wait)
	}

	var record domain.StealRecord
	var gained []InventoryItem
	var thiefFarm FarmView
	var victimPlots []OwnerPlotView
	var blocked bool
	var attemptsRemaining int
	// 守夜 buff 只影响概率判定，先读出当前生效状态；无守夜时保持阶段 1 完全一致。
	var guard *domain.TribeGuard
	if s.stage2 != nil {
		guard, err = s.store.GetTribeGuard(ctx, victimID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			s.releaseStealSlot(ctx, thiefID)
			return nil, err
		}
		if errors.Is(err, store.ErrNotFound) {
			guard = nil
		}
	}
	err = s.store.Update(ctx, func(tx store.Tx) error {
		thief, err := tx.Account(ctx, thiefID)
		if err != nil {
			return mapStoreErr(err)
		}
		victim, err := tx.Account(ctx, victimID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return NotFound("农场不存在")
			}
			return err
		}
		// 阶段 2：同部落成员不可互偷（不扣任何资源，冷却在失败路径统一退还）。
		if s.stage2 != nil && !s.stage2.Integration.Steal.SameTribeStealable &&
			thief.TribeID != 0 && thief.TribeID == victim.TribeID {
			return TribeError(protocol.CodeTribeSameTribeSteal, "同部落成员之间不可偷菜")
		}
		if plotIndex < 0 || plotIndex >= len(victim.Plots) {
			return NotFound("地块不存在")
		}
		// NPC 农场是低 DAU 兜底，但仍遵守每日被偷上限，避免被无限刷。
		if victim.IsNPC {
			stolen, err := tx.CountStealsByVictim(ctx, victimID, s.neighborDayStart(now).UnixMilli())
			if err != nil {
				return err
			}
			if stolen >= s.opts.Neighbors.DailyStolenMax {
				return Conflict("这个农场今天已经被偷满了，明天再来")
			}
		}
		plot := &victim.Plots[plotIndex]
		if effectiveState(*plot, nowMs) != domain.PlotStateRipe {
			return Conflict("这块地还没有成熟")
		}
		def, ok := s.catalog.Crop(plot.CropID)
		if !ok {
			return Internal(fmt.Errorf("作物配置缺失: %s", plot.CropID))
		}
		remaining := plot.YieldTotal - plot.StolenQty
		if remaining <= 0 {
			return Conflict("这块地已经被偷光了")
		}
		cycle := domain.CycleKey(victimID, plotIndex, plot.PlantedAt)
		exists, err := tx.StealExists(ctx, thiefID, cycle)
		if err != nil {
			return err
		}
		if exists {
			return Conflict("这块地你已经偷过了")
		}
		// 每日次数：所有通过合法性校验的偷窃都计数，被守夜拦截也消耗。
		rem, ok, err := tx.ConsumeStealAttempt(ctx, thiefID, s.dailyResetStart(now).UnixMilli(), s.opts.DailyAttempts, nowMs)
		if err != nil {
			return err
		}
		if !ok {
			return errStealDailyExhausted
		}
		attemptsRemaining = rem
		// 守夜：对每次有效偷窃独立判定，50% 拦截。拦截时本次不结算，
		// 不写防守方流水、不占防守方冷却，但攻击方本次偷窃次数已消耗（保持冷却占用）。
		if guard != nil && guard.ExpiresAt > nowMs {
			chance := s.stage2.Aid.Guard.StealBlockChance
			if chance > 0 && s.randFloat() < chance {
				blocked = true
				thiefFarm = *s.buildFarm(thief, nowMs)
				return nil
			}
		}
		qty := s.opts.StealPerVisit
		if qty > remaining {
			qty = remaining
		}
		plot.StolenQty += qty
		plot.StealCount++
		thief.Inventory[def.YieldItemID] += int64(qty)
		record = domain.StealRecord{
			ID:             idgen.New("stl"),
			ThiefID:        thiefID,
			ThiefNickname:  thief.Nickname,
			VictimID:       victimID,
			VictimNickname: victim.Nickname,
			PlotIndex:      plotIndex,
			CropID:         def.ID,
			Qty:            qty,
			CycleKey:       cycle,
			CreatedAt:      nowMs,
		}
		if err := tx.AddStealRecord(ctx, &record); err != nil {
			if errors.Is(err, store.ErrConflict) {
				return Conflict("这块地你已经偷过了")
			}
			return err
		}
		// 记录“我偷他的时间”，供邻居推荐的新鲜度因子使用（7 天内偷过为 0 分）。
		if err := tx.TouchNeighborPair(ctx, thiefID, victimID, nowMs); err != nil {
			return err
		}
		// 阶段 3 引导埋点：单块成功累计 1 次。
		s.quest.Advance(thief, QuestEvent{Type: "steal", Qty: 1})
		thiefFarm = *s.buildFarm(thief, nowMs)
		victimPlots = s.buildOwnerPlots(victim, nowMs)
		gained = []InventoryItem{{ItemID: def.YieldItemID, Name: def.Name, Qty: int64(qty)}}
		return nil
	})
	if err != nil {
		// 偷菜失败（空地、未成熟、已偷过等）退还冷却，不白锁玩家。
		s.releaseStealSlot(ctx, thiefID)
		if errors.Is(err, errStealDailyExhausted) {
			e := RateLimited("今日偷菜次数已用完（每日 %d 次），明天再来", s.opts.DailyAttempts)
			e.Data = StealAttemptsErrorData{StealAttempts: s.stealAttemptsView(s.opts.DailyAttempts, now)}
			return nil, e
		}
		return nil, err
	}
	attempts := s.stealAttemptsView(s.opts.DailyAttempts-attemptsRemaining, now)
	if blocked {
		// 被守夜拦截是成功响应：code=0、blocked=true、loot=null；冷却保留表示攻击方次数已消耗。
		return &ActionResult{
			Player:        thiefFarm.Player,
			Inventory:     thiefFarm.Inventory,
			Blocked:       true,
			StealAttempts: attempts,
		}, nil
	}
	recView := toStealRecordView(record, s.catalog)
	s.bus.Publish(thiefID, EventAccountUpdated, AccountUpdatedData{Player: thiefFarm.Player, Inventory: thiefFarm.Inventory})
	s.bus.Publish(victimID, EventFarmUpdated, FarmUpdatedData{Reason: "steal", Plots: victimPlots})
	s.bus.Publish(victimID, EventStealReceived, StealReceivedData{Record: recView, Plots: victimPlots})
	return &ActionResult{
		Player:        thiefFarm.Player,
		Inventory:     thiefFarm.Inventory,
		Gained:        gained,
		Loot:          gained,
		Steal:         &recView,
		StealAttempts: attempts,
	}, nil
}

// StealRecords 查询偷菜流水。role=thief 查“我偷了谁”，否则查“谁偷了我”。
func (s *FarmService) StealRecords(ctx context.Context, accountID, role string, limit int) ([]StealRecordView, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var (
		records []domain.StealRecord
		err     error
	)
	if role == "thief" {
		records, err = s.store.ListStealsByThief(ctx, accountID, limit)
	} else {
		records, err = s.store.ListStealsByVictim(ctx, accountID, limit)
	}
	if err != nil {
		return nil, err
	}
	out := make([]StealRecordView, 0, len(records))
	for _, r := range records {
		out = append(out, toStealRecordView(r, s.catalog))
	}
	return out, nil
}

// acquireStealSlot 通过 Cache 的原子 SETNX 占用冷却名额，多实例共享同一限制。
// 返回 false 表示仍在冷却期内；调用方在结算失败时必须 releaseStealSlot 退还。
func (s *FarmService) acquireStealSlot(ctx context.Context, accountID string) (bool, error) {
	if s.cooldown == nil || s.opts.StealCooldown <= 0 {
		return true, nil
	}
	ok, err := s.cooldown.Acquire(ctx, "steal:"+accountID, s.opts.StealCooldown)
	if err != nil {
		return false, fmt.Errorf("偷菜冷却检查失败: %w", err)
	}
	return ok, nil
}

// releaseStealSlot 退还本次冷却占用。失败不影响业务错误返回（最差是多锁一次冷却）。
func (s *FarmService) releaseStealSlot(ctx context.Context, accountID string) {
	if s.cooldown == nil || s.opts.StealCooldown <= 0 {
		return
	}
	_ = s.cooldown.ReleaseCooldown(ctx, "steal:"+accountID)
}

func (s *FarmService) buildFarm(acct *domain.Account, nowMs int64) *FarmView {
	return &FarmView{
		Player:     toPlayerView(acct),
		Plots:      s.buildOwnerPlots(acct, nowMs),
		Inventory:  toInventoryView(acct, s.catalog),
		ServerTime: nowMs,
	}
}

func (s *FarmService) buildOwnerPlots(acct *domain.Account, nowMs int64) []OwnerPlotView {
	out := make([]OwnerPlotView, 0, len(acct.Plots))
	for i := range acct.Plots {
		plot := acct.Plots[i]
		state := effectiveState(plot, nowMs)
		item := OwnerPlotView{
			Index:      plot.Index,
			Unlocked:   plot.Unlocked,
			State:      state,
			StolenQty:  plot.StolenQty,
			StealCount: plot.StealCount,
		}
		if !plot.Unlocked {
			if def, ok := s.unlocks[plot.Index]; ok {
				item.RequiredLevel = def.UnlockLevel
				item.UnlockCost = def.Price
			}
		}
		if state != domain.PlotStateEmpty {
			if def, ok := s.catalog.Crop(plot.CropID); ok {
				item.CropID = def.ID
				item.CropName = def.Name
			}
			item.PlantedAt = plot.PlantedAt
			item.RipeAt = plot.RipeAt
			item.RemainSeconds = remainSeconds(plot.RipeAt, nowMs)
			item.YieldTotal = plot.YieldTotal
			if remaining := plot.YieldTotal - plot.StolenQty; remaining > 0 {
				item.RemainingYield = remaining
			}
		}
		out = append(out, item)
	}
	return out
}

func (s *FarmService) publishFarm(accountID, reason string, plots []OwnerPlotView) {
	s.bus.Publish(accountID, EventFarmUpdated, FarmUpdatedData{Reason: reason, Plots: plots})
}
