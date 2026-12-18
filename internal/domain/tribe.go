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
}
