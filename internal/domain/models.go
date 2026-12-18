// Package domain 定义游戏服务端的核心数据结构。
// 这些结构同时是内存仓储与 MySQL 仓储的持久化模型，字段变更需同步 deploy/sql。
package domain

import "strconv"

// 地块状态。ripe 由 ripe_at 与服务端时间推导，不单独持久化。
const (
	PlotStateEmpty   = "empty"
	PlotStateGrowing = "growing"
	PlotStateRipe    = "ripe"
)

// 订单状态。
const (
	OrderStatusOpen      = "open"
	OrderStatusCompleted = "completed"
	OrderStatusExpired   = "expired"
)

// 订单条目方向。
const (
	OrderItemRequire = "require"
	OrderItemReward  = "reward"
)

// LevelDef 等级配置：cumulative_xp 为达到该等级的累计经验，xp_to_next 仅用于客户端进度条，
// plot_cap 为该等级最多可拥有的地块数。判级只使用 cumulative_xp。
type LevelDef struct {
	Level        int    `json:"level"`
	CumulativeXP int64  `json:"cumulative_xp"`
	XPToNext     *int64 `json:"xp_to_next"`
	PlotCap      int    `json:"plot_cap"`
}

// PlotUnlockDef 地块解锁配置。Index 为地块序号 k（7..24），与 0 基 plot_index 相差 1。
type PlotUnlockDef struct {
	Index       int   `json:"index"`
	UnlockLevel int   `json:"unlock_level"`
	Price       int64 `json:"price"`
}

// CropDef 作物配置。由配置中心/配置文件下发，不入库。
// YieldMin == YieldMax 表示确定产量（策划定稿的 6 种作物都是确定产量），不做随机。
// OrderQtyMin/OrderQtyMax 是该作物订单量的下界/上界：下界为解锁等级时的量，上界为满级时的量，
// 实际下单量由服务端按等级现算，不是随机区间。
type CropDef struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	SeedItemID  string `json:"seed_item_id"`
	YieldItemID string `json:"yield_item_id"`
	GrowSeconds int    `json:"grow_seconds"`
	YieldMin    int    `json:"yield_min"`
	YieldMax    int    `json:"yield_max"`
	SeedPrice   int64  `json:"seed_price"` // 种子价格（金币）
	SellPrice   int64  `json:"sell_price"` // 产物售价（金币/个）
	Exp         int64  `json:"exp"`        // 单次收获经验
	UnlockLevel int    `json:"unlock_level"`
	OrderQtyMin int    `json:"order_qty_min"`
	OrderQtyMax int    `json:"order_qty_max"`
}

// QuestStepDef 新手链单步配置。步骤按顺序推进，前一步未完成不会推进下一步。
// Type 取值：harvest（收获）/ plant（播种）/ sell（出售）/ order（完成订单）/
// reach_level（达到等级）/ harvest_count（累计收获某作物次数）。
type QuestStepDef struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Type   string `json:"type"`
	Target int    `json:"target,omitempty"`  // 次数 / 数量 / 等级
	CropID string `json:"crop_id,omitempty"` // 限定作物，空表示任意
	Coins  int64  `json:"coins"`             // 完成该步实发的金币
	XP     int64  `json:"xp"`                // 完成该步实发的经验
}

// 新手链步骤类型。
const (
	QuestTypeHarvest      = "harvest"
	QuestTypePlant        = "plant"
	QuestTypeSell         = "sell"
	QuestTypeOrder        = "order"
	QuestTypeReachLevel   = "reach_level"
	QuestTypeHarvestCount = "harvest_count"
)

// ItemDef 道具/货币以外的物品定义。
type ItemDef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"` // seed | product | material
}

// ItemQty 物品数量，用于配置、订单条目与协议传输。
type ItemQty struct {
	ItemID string `json:"item_id"`
	Qty    int64  `json:"qty"`
}

// Plot 地块。account_id + index 唯一。
type Plot struct {
	Index      int    `json:"index"`
	Unlocked   bool   `json:"unlocked"`
	State      string `json:"state"` // 存储值仅为 empty / growing；ripe 由 RipeAt 推导
	CropID     string `json:"crop_id,omitempty"`
	PlantedAt  int64  `json:"planted_at,omitempty"` // Unix 毫秒
	RipeAt     int64  `json:"ripe_at,omitempty"`    // Unix 毫秒
	YieldTotal int    `json:"yield_total"`          // 播种时由服务端封盘，之后不再变化
	StolenQty  int    `json:"stolen_qty"`
	StealCount int    `json:"steal_count"`
}

// Order 订单。requirements / reward_items 在 MySQL 中拆到 order_items 表。
// RewardCoins/RewardExp 在生成订单时一次性封盘，之后不再随配置变化。
type Order struct {
	ID           string    `json:"id"`
	AccountID    string    `json:"account_id"`
	Status       string    `json:"status"`
	Requirements []ItemQty `json:"requirements"`
	RewardCoins  int64     `json:"reward_coins"`
	RewardExp    int64     `json:"reward_exp"`
	RewardItems  []ItemQty `json:"reward_items"`
	CreatedAt    int64     `json:"created_at"`
	ExpiresAt    int64     `json:"expires_at"` // 0 表示永不刷新（新手首单）
	CompletedAt  int64     `json:"completed_at,omitempty"`
}

// 账号标记位。
const (
	// FlagStarterXPGranted 新手启动经验（tutorial.starter_xp）已发放。
	FlagStarterXPGranted uint64 = 1 << 0
)

// Account 账号聚合根。读取时总是返回副本，避免绕过仓储加锁直接改数据。
type Account struct {
	ID        string
	DeviceID  string
	Nickname  string
	Level     int
	Coins     int64
	Exp       int64
	PlotCount int
	Plots     []Plot
	Inventory map[string]int64
	Orders    []Order
	// QuestStep 已完成的新手链步数，0 表示一步未完成。
	QuestStep int
	// QuestCounters 新手链计数器（harvest_count 步骤用），键为步骤 ID。
	QuestCounters map[string]int64
	// Flags 账号标记位，用于一次性奖励等幂等控制。
	Flags uint64
	// LastRefillAt 最近一次订单刷新点的毫秒时间戳，用于“过期不立即补单，刷新点统一补满”。
	LastRefillAt int64
	CreatedAt    int64
	UpdatedAt    int64
}

// StealRecord 偷菜流水。thief_id + cycle_key 唯一，保证同一地块同一茬只能偷一次。
type StealRecord struct {
	ID             string `json:"id"`
	ThiefID        string `json:"thief_id"`
	ThiefNickname  string `json:"thief_nickname"`
	VictimID       string `json:"victim_id"`
	VictimNickname string `json:"victim_nickname"`
	PlotIndex      int    `json:"plot_index"`
	CropID         string `json:"crop_id"`
	Qty            int    `json:"qty"`
	CycleKey       string `json:"cycle_key"`
	CreatedAt      int64  `json:"created_at"`
}

// PlayerSummary 用于邻居列表等轻量场景，避免拉取完整农场。
type PlayerSummary struct {
	ID        string `json:"id"`
	Nickname  string `json:"nickname"`
	Level     int    `json:"level"`
	PlotCount int    `json:"plot_count"`
}

// CloneAccount 深拷贝账号聚合，保证仓储内外的数据隔离。
func CloneAccount(a *Account) *Account {
	if a == nil {
		return nil
	}
	c := *a
	c.Plots = append([]Plot(nil), a.Plots...)
	c.Inventory = make(map[string]int64, len(a.Inventory))
	for k, v := range a.Inventory {
		c.Inventory[k] = v
	}
	c.QuestCounters = make(map[string]int64, len(a.QuestCounters))
	for k, v := range a.QuestCounters {
		c.QuestCounters[k] = v
	}
	c.Orders = make([]Order, 0, len(a.Orders))
	for _, o := range a.Orders {
		o.Requirements = append([]ItemQty(nil), o.Requirements...)
		o.RewardItems = append([]ItemQty(nil), o.RewardItems...)
		c.Orders = append(c.Orders, o)
	}
	return &c
}

// CycleKey 标识“某账号某地块的某一茬”，用于偷菜去重。
func CycleKey(victimID string, plotIndex int, plantedAt int64) string {
	return victimID + ":" + strconv.Itoa(plotIndex) + ":" + strconv.FormatInt(plantedAt, 10)
}
