// Package protocol 定义客户端与服务端共用的响应码与统一包体。
package protocol

// 业务响应码。HTTP status 只表达传输层语义，业务结果一律看 code。
const (
	CodeOK           = 0
	CodeInvalidParam = 1001
	CodeUnauthorized = 1002
	CodeForbidden    = 1003
	CodeNotFound     = 1004
	CodeConflict     = 1005 // 状态不允许，如地块未成熟
	CodeInsufficient = 1006 // 种子/物品不足
	CodeRateLimited  = 1007
	CodeNoCoins      = 1008 // 金币不足（与物品不足分开，客户端按 code 直接分流）
	CodeInternal     = 1500

	// 阶段 2 部落错误码（21xx，与阶段 1 空间不冲突）。
	CodeTribeNotFound       = 2101
	CodeTribeNameInvalid    = 2102
	CodeTribeNameTaken      = 2103
	CodeTribeLevelLow       = 2104
	CodeTribeCoinsLow       = 2105
	CodeTribeAlreadyJoined  = 2106
	CodeTribeNotJoined      = 2107
	CodeTribeFull           = 2108
	CodeTribeNoPermission   = 2109
	CodeTribeCooldown       = 2110
	CodeTribeInactive       = 2111
	CodeTribeDailyExhausted = 2112
	CodeTribeInvalidTarget  = 2113
	CodeTribeShareLimit     = 2120
	CodeTribeOrderInsufficient = 2116
	CodeTribeOrderInvalid   = 2117
	CodeTribeQtyInvalid     = 2118
	CodeTribeWarehouseLocked = 2119
	CodeTribeWarehouseFull  = 2126
	CodeTribeItemForbidden  = 2127
	CodeTribeWarehouseShort = 2122
)

// Envelope 是所有 HTTP 响应与 WebSocket 帧共用的外层结构。
type Envelope struct {
	Code       int    `json:"code"`
	Msg        string `json:"msg,omitempty"`
	Data       any    `json:"data,omitempty"`
	ServerTime int64  `json:"server_time"`
}

// Page 列表类接口的统一分页结构。
type Page[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}
