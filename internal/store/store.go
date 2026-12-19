// Package store 定义持久化接口。业务层只依赖该接口，
// 便于从内存实现切换到 MySQL 实现。
package store

import (
	"context"
	"errors"

	"github.com/ppstory/server/internal/domain"
)

// 仓储错误。业务层根据它们映射为合适的协议响应码。
var (
	ErrNotFound      = errors.New("store: 记录不存在")
	ErrAlreadyExists = errors.New("store: 记录已存在")
	ErrConflict      = errors.New("store: 并发冲突")
	// 阶段 2 部落错误：用于映射到 2120/2126/2127 等业务码。
	ErrTribeShareLimit    = errors.New("store: 超过个人交付份额上限或贡献人数不足")
	ErrTribeCapacity      = errors.New("store: 部落仓库容量不足")
	ErrTribeForbiddenItem = errors.New("store: 禁止存入该物品")
	ErrTribeItemMissing   = errors.New("store: 物品不足")
	// 交付参数非法（数量 <= 0、物品不在需求内）。
	ErrTribeDeliverInvalid = errors.New("store: 交付参数非法")
	// B 批互助结算错误。
	ErrTribeAidPlotState = errors.New("store: 互助目标地块当前不可帮收/帮浇")
	ErrTribeAidDone      = errors.New("store: 该地块今日已互助")
)

// TribeDeliverBelowMinError 单次交付低于契约下限（2116）。
type TribeDeliverBelowMinError struct {
	MinDelivery int64
}

func (e *TribeDeliverBelowMinError) Error() string { return "store: 单次交付量低于下限" }

// TribeDeliverOverRemainingError 交付量超过剩余需求（2117）。
type TribeDeliverOverRemainingError struct {
	ItemID    string
	Remaining int64
}

func (e *TribeDeliverOverRemainingError) Error() string { return "store: 交付量超过剩余需求" }

// Tx 表示一次事务内的读写视图。
// 关键约束：Account 返回的是事务内副本，函数返回 nil 才提交，
// 返回错误则整体丢弃，保证结算的原子性（MySQL 实现对应单事务 + 行锁）。
type Tx interface {
	Account(ctx context.Context, id string) (*domain.Account, error)
	// StealExists 判断某个小偷是否已经偷过这一茬，用于防重复结算。
	StealExists(ctx context.Context, thiefID, cycleKey string) (bool, error)
	AddStealRecord(ctx context.Context, rec *domain.StealRecord) error
	// TouchNeighborPair 记录“某玩家上次偷某目标”的时间，供邻居推荐新鲜度因子使用。
	TouchNeighborPair(ctx context.Context, playerID, targetID string, at int64) error
	// CountStealsByVictim 统计某目标从 sinceMs 起被偷成功次数，用于 NPC 农场的每日上限。
	CountStealsByVictim(ctx context.Context, victimID string, sinceMs int64) (int, error)
	// GrantTribeDailyLoginTP 按游戏日幂等给部落加“成员每日首登”TP，返回本次是否实际发放。
	GrantTribeDailyLoginTP(ctx context.Context, tribeID int64, accountID string, dayStartAt, tp, nowMs int64) (bool, error)
	// ConsumeStealAttempt 按游戏日扣减攻方偷菜次数，返回扣减后剩余次数；次数不足时 ok=false。
	ConsumeStealAttempt(ctx context.Context, accountID string, dayStartAt int64, limit int, nowMs int64) (remaining int, ok bool, err error)
}

// Store 账号聚合与偷菜流水的持久化接口。
type Store interface {
	TribeStore
	PlotEventStore
	// GetOrCreateAccount 按 device_id 查找或创建账号，initFn 仅在新建时执行且与创建同事务。
	GetOrCreateAccount(ctx context.Context, deviceID, nickname string, initFn func(*domain.Account) error) (*domain.Account, bool, error)
	GetAccount(ctx context.Context, id string) (*domain.Account, error)
	// ListNeighborCandidates 返回通过硬过滤的邻居候选（含可偷价值与新鲜度所需数据）。
	ListNeighborCandidates(ctx context.Context, viewerID string, f domain.NeighborFilter, limit int) ([]domain.NeighborCandidate, error)
	// Update 在单个事务内完成多账号结算。
	Update(ctx context.Context, fn func(tx Tx) error) error
	ListStealsByVictim(ctx context.Context, victimID string, limit int) ([]domain.StealRecord, error)
	ListStealsByThief(ctx context.Context, thiefID string, limit int) ([]domain.StealRecord, error)
	// GetStealAttempts 返回攻方某游戏日已用偷菜次数；无记录返回 0。
	GetStealAttempts(ctx context.Context, accountID string, dayStartAt int64) (int, error)
	// ConsumeCareQuota 在单事务/单锁内消耗 1 次串门照顾配额。
	// 计数与同部落帮浇共用 tribe_aid_daily.water_used：同部落传真实 tribe_id，非部落传 0。
	ConsumeCareQuota(ctx context.Context, tribeID int64, accountID string, dayStartAt int64, limit int, nowMs int64) (remaining int, ok bool, err error)
	Close() error
}

// PlotEventStore 阶段 3 生长事件的数据访问。唯一键 (account_id, plot_index, cycle_key)
// 与 (account_id, plot_index, spawn_day_start_at) 由仓储保证，冲突统一映射为 ErrAlreadyExists。
type PlotEventStore interface {
	CreatePlotEvent(ctx context.Context, ev *domain.PlotEvent) error
	// GetPlotEvent 按茬读取事件，不存在返回 ErrNotFound。
	GetPlotEvent(ctx context.Context, accountID string, plotIndex int, cycleKey string) (*domain.PlotEvent, error)
	// ListPlotEvents 批量读取若干茬的事件；空入参返回空结果。
	ListPlotEvents(ctx context.Context, accountID string, cycleKeys []string) ([]domain.PlotEvent, error)
	// ResolvePlotEvent 在单事务/单锁内把未处理事件标记为已处理。
	// 已经处理过时返回该事件与 already=true（幂等，不报错）；事件不存在返回 ErrNotFound。
	ResolvePlotEvent(ctx context.Context, accountID string, plotIndex int, cycleKey, resolvedBy string, nowMs int64) (*domain.PlotEvent, bool, error)
	// CountPlotEvents 返回某账号某游戏日已生成的事件数（按 spawn_day_start_at）。
	CountPlotEvents(ctx context.Context, accountID string, dayStartAt int64) (int, error)
}

// TribeStore 阶段 2 部落数据访问。写操作在仓储内保证单事务原子性
// （尤其是 tribe_aid_daily 的校验→扣减→结算、订单交付与仓库存取）。
type TribeStore interface {
	CreateTribe(ctx context.Context, t *domain.Tribe, leaderName string, costCoins int64, nowMs int64) error
	GetTribe(ctx context.Context, id int64) (*domain.Tribe, error)
	GetTribeByName(ctx context.Context, name string) (*domain.Tribe, error)
	ListTribes(ctx context.Context, keyword string, limit int) ([]domain.Tribe, error)
	SaveTribe(ctx context.Context, t *domain.Tribe) error

	AddTribeMember(ctx context.Context, m *domain.TribeMember, nowMs int64) error
	RemoveTribeMember(ctx context.Context, tribeID int64, accountID string) error
	GetTribeMember(ctx context.Context, tribeID int64, accountID string) (*domain.TribeMember, error)
	ListTribeMembers(ctx context.Context, tribeID int64) ([]domain.TribeMember, error)
	SetAccountTribe(ctx context.Context, accountID string, tribeID int64, nowMs int64) error
	TransferTribeLeader(ctx context.Context, tribeID int64, newLeaderID, oldLeaderID string, nowMs int64) error
	DisbandTribe(ctx context.Context, tribeID int64, nowMs int64) error

	SetTribeCooldown(ctx context.Context, accountID, scope string, untilMs int64) error
	GetTribeCooldown(ctx context.Context, accountID string) (*domain.TribeCooldown, error)

	// GetTribeDaily 读取当日互助余额（不存在则返回零值）。
	GetTribeDaily(ctx context.Context, tribeID int64, accountID string, dayStartAt int64) (*domain.TribeAidDaily, error)
	// ConsumeTribeAid 在单事务内完成“读余额→校验上限→扣减→写流水”。
	// action 取 harvest / water / guard；limit 为配置上限，xp/xpCap 用于互助 XP。
	ConsumeTribeAid(ctx context.Context, tribeID int64, accountID string, dayStartAt int64, action string, limit, xp, xpCap int, nowMs int64) (*domain.TribeAidDaily, error)
	// SettleTribeAid 在单事务内完成“地块/守夜状态校验→每日一次判定→次数与 XP 扣减→
	// 奖励/浇水/守夜写入→部落 TP 累加”。目标地块当前不可帮收时返回 ErrTribeAidPlotState。
	SettleTribeAid(ctx context.Context, req domain.TribeAidSettleRequest) (*domain.TribeAidSettleResult, error)
	// GetTribeGuard 读取目标当前守夜 buff；不存在返回 ErrNotFound。
	GetTribeGuard(ctx context.Context, targetID string) (*domain.TribeGuard, error)
	// ListTribeGuards 读取部落内全部守夜 buff（含已过期，由业务层过滤）。
	ListTribeGuards(ctx context.Context, tribeID int64) ([]domain.TribeGuard, error)
	// ListTribeAidLogs 读取某游戏日的互助流水，用于互助面板的 harvested_today / watered_today。
	ListTribeAidLogs(ctx context.Context, tribeID int64, dayStartAt int64) ([]domain.TribeAidLog, error)
	// ListTribeAidRecords 读取某玩家被帮收/帮浇的记录，按时间倒序，供农场页展示。
	ListTribeAidRecords(ctx context.Context, targetID string, limit int) ([]domain.TribeAidRecord, error)

	// EnsureTribeOrders 按 (tribe_id, week_start_at, slot_index) 幂等写入本周订单。
	EnsureTribeOrders(ctx context.Context, orders []domain.TribeOrder) error
	ListTribeOrders(ctx context.Context, tribeID int64, weekStartAt int64) ([]domain.TribeOrder, error)
	GetTribeOrder(ctx context.Context, orderID string) (*domain.TribeOrder, error)
	// DeliverTribeOrder 在单事务内完成：校验数量与个人份额上限→扣背包→累加交付→
	// 满额时校验贡献人数并结算发奖。返回更新后的订单与（若结算）分配明细。
	DeliverTribeOrder(ctx context.Context, req domain.TribeDeliverRequest) (*domain.TribeOrder, []domain.TribeOrderSettlement, error)
	// RefundTribeDeliveries 成员退出/被踢时，把其在未结算订单里的交付原路退回。
	RefundTribeDeliveries(ctx context.Context, tribeID int64, accountID string, nowMs int64) error

	TribeWarehouse(ctx context.Context, tribeID int64) ([]domain.TribeWarehouseItem, int64, error)
	TribeWarehouseOp(ctx context.Context, tribeID int64, accountID, memberName, action, itemID string, qty, capacity int64, logID string, nowMs int64) (*domain.TribeWarehouseResult, error)
	TribeWarehouseLogs(ctx context.Context, tribeID int64, limit int, beforeID string) ([]domain.TribeWarehouseLog, error)
}
