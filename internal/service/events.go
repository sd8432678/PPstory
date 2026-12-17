package service

// 服务端主动推送给客户端的事件类型（WebSocket）。
const (
	EventAccountUpdated = "account.updated"
	EventFarmUpdated    = "farm.updated"
	EventOrdersUpdated  = "orders.updated"
	EventStealReceived  = "steal.received"
)

// AccountUpdatedData account.updated 事件负载，金币/经验/仓库变化时推送。
type AccountUpdatedData struct {
	Player    PlayerView      `json:"player"`
	Inventory []InventoryItem `json:"inventory"`
}

// FarmUpdatedData farm.updated 事件负载。
type FarmUpdatedData struct {
	Reason string          `json:"reason"`
	Plots  []OwnerPlotView `json:"plots"`
}

// OrdersUpdatedData orders.updated 事件负载。
type OrdersUpdatedData struct {
	Orders []OrderView `json:"orders"`
}

// StealReceivedData steal.received 事件负载，只推给被偷的一方。
type StealReceivedData struct {
	Record StealRecordView `json:"record"`
	Plots  []OwnerPlotView `json:"plots"`
}
