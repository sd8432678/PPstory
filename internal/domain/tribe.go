package domain

// Tribe 部落主体。TP 为累计值，只增不减；等级由 TP 与配置门槛推导。
// ID 用自增整数，接口层格式化为 tribe_<id>。
type Tribe struct {
	ID                 int64
	Name               string
	Tag                string
	Level              int
	ContributionPoints int64
	MemberCount        int
	CreatedAt          int64
	UpdatedAt          int64
	LeaderID           string
}

// TribeMember 部落成员。Role 取 leader / member。
type TribeMember struct {
	TribeID   int64
	AccountID string
	Name      string
	Level     int
	Role      string
	JoinedAt  int64
}

// TribeAidDaily 每日互助余额，按游戏日（04:00 重置）一行。
type TribeAidDaily struct {
	TribeID     int64
	AccountID   string
	DayStartAt  int64
	HarvestUsed int
	WaterUsed   int
	GuardUsed   int
	XPUsed      int
}

// TribeAidLog 互助流水。帮收/帮浇/守夜的“每地块每日 1 次”以此表为权威。
type TribeAidLog struct {
	ID         string
	TribeID    int64
	HelperID   string
	TargetID   string
	Action     string
	PlotIndex  int
	DayStartAt int64
	Payload    string
	CreatedAt  int64
}

// TribeAidRecord 被帮助记录（只读），用于农场页展示帮收/帮浇明细。
type TribeAidRecord struct {
	ID         string
	Action     string // harvest | water
	HelperID   string
	HelperName string
	PlotIndex  int
	CropID     string
	Qty        int64
	CreatedAt  int64
}

// TribeGuard 守夜 buff。同一目标只保留一条，重复守夜刷新到期时间。
type TribeGuard struct {
	TargetID  string
	TribeID   int64
	HelperID  string
	ExpiresAt int64 // Unix 毫秒
	UpdatedAt int64
}

// TribeAidSettleRequest 互助结算请求。服务层已完成成员、目标与配置校验，
// 仓储在单事务内完成“状态校验 → 每日一次判定 → 次数/XP 扣减 → 奖励或 buff 写入”。
type TribeAidSettleRequest struct {
	TribeID    int64
	HelperID   string
	TargetID   string
	Action     string // harvest | water | guard
	PlotIndex  int
	DayStartAt int64
	NowMs      int64
	// Limit 为当前部落等级下的每日上限；XP/XPCap 用于互助 XP 日上限。
	Limit int
	XP    int
	XPCap int
	// TP 为本次互助给部落的贡献点。
	TP int64
	// RewardRate 帮收红利比例（floor(剩余产量 × rate)，最低 RewardMinQty）。
	RewardRate   float64
	RewardMinQty int64
	// WaterRate 帮浇缩短剩余时间的比例。
	WaterRate float64
	// GuardDurationSeconds 守夜时长（秒）。
	GuardDurationSeconds int64
	// YieldItemIDs 作物 ID → 产物 item_id，帮收时由仓储按实际地块作物取产物。
	YieldItemIDs map[string]string
}

// TribeAidSettleResult 互助结算结果。
type TribeAidSettleResult struct {
	Daily            TribeAidDaily
	XPGranted        int
	TPTotal          int64
	RewardItemID     string
	RewardItemName   string
	RewardQty        int64
	TimeReductionSec int64
	NewRemainSeconds int64
	Guard            *TribeGuard
	GuardRefreshed   bool
}

// TribeOrderRequirement 部落订单需求项。
type TribeOrderRequirement struct {
	ItemID    string `json:"item_id"`
	Name      string `json:"name"`
	Qty       int64  `json:"qty"`
	Delivered int64  `json:"delivered"`
}

// TribeOrder 部落周订单。
type TribeOrder struct {
	ID           string
	TribeID      int64
	WeekStartAt  int64
	SlotIndex    int
	Status       string // open | settled | expired
	Requirements []TribeOrderRequirement
	RewardCoins  int64
	RewardXP     int64
	CreatedAt    int64
	SettledAt    int64
	Deliveries   []TribeDelivery
}

// TribeDelivery 成员对某张订单的累计交付。
// Items 记录按物品的累计交付量，退款时逐项原路退回；DeliveredQty 是总量，用于份额与结算。
type TribeDelivery struct {
	OrderID      string
	AccountID    string
	DeliveredQty int64
	Items        map[string]int64
	UpdatedAt    int64
}

// TribeOrderSettlement 结算分配结果。
type TribeOrderSettlement struct {
	AccountID    string  `json:"account_id"`
	Name         string  `json:"name"`
	DeliveredQty int64   `json:"delivered_qty"`
	Ratio        float64 `json:"ratio"`
	RewardCoins  int64   `json:"reward_coins"`
	RewardXP     int64   `json:"reward_xp"`
}

// TribeWarehouseItem 部落仓库条目。
type TribeWarehouseItem struct {
	TribeID   int64
	ItemID    string
	Name      string
	Qty       int64
	UpdatedAt int64
}

// TribeWarehouseLog 仓库存取流水。
type TribeWarehouseLog struct {
	ID           string
	TribeID      int64
	AccountID    string
	MemberName   string
	Action       string // deposit | withdraw
	ItemID       string
	ItemName     string
	Qty          int64
	BalanceAfter int64
	CreatedAt    int64
}

// TribeCooldown 退出/解散后的冷却（创建与加入共用一条）。
type TribeCooldown struct {
	Scope   string
	UntilMs int64
}

// TribeWarehouseResult 存取结果。
type TribeWarehouseResult struct {
	Action            string
	ItemID            string
	Qty               int64
	WarehouseUsed     int64
	WarehouseCapacity int64
	WarehouseItemQty  int64
	MyItemQty         int64
}

// TribeDeliverRequest 部落订单交付请求（服务层解析后传入仓储）。
type TribeDeliverRequest struct {
	OrderID    string
	AccountID  string
	Items      []ItemQty
	MinShare   float64
	MaxShare   float64
	MinContrib int
	TPPerOrder int64
	// NowMs 结算时间（毫秒）；满额结算时写入 settled_at。
	NowMs int64
}
