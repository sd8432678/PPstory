package service

import (
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/game"
)

// PlayerView 玩家基础信息，所有接口统一返回服务端结算后的值。
type PlayerView struct {
	ID        string `json:"id"`
	Nickname  string `json:"nickname"`
	Level     int    `json:"level"`
	Coins     int64  `json:"coins"`
	Exp       int64  `json:"exp"`
	PlotCount int    `json:"plot_count"`
}

// NeighborView 邻居推荐结果。score 由服务端四因子加权算出，客户端只排序展示。
type NeighborView struct {
	ID                  string  `json:"id"`
	Nickname            string  `json:"nickname"`
	Level               int     `json:"level"`
	PlotCount           int     `json:"plot_count"`
	StealableValueCoins int64   `json:"stealable_value_coins"`
	LevelGap            int     `json:"level_gap"`
	Score               float64 `json:"score"`
	// Tier 本次结果使用的 fallback 级别，0 表示基础过滤。
	Tier        int   `json:"tier"`
	LastLoginAt int64 `json:"last_login_at"`
	// NPC NPC 农场（低 DAU 兜底），客户端可加标识；排序永远在真实玩家之后。
	NPC bool `json:"npc"`
}

// InventoryItem 仓库条目，带展示名，客户端无需再查表。
type InventoryItem struct {
	ItemID string `json:"item_id"`
	Name   string `json:"name"`
	Qty    int64  `json:"qty"`
}

// OwnerPlotView 自己的地块视图，包含产量与偷菜信息。
type OwnerPlotView struct {
	Index          int    `json:"index"`
	Unlocked       bool   `json:"unlocked"`
	State          string `json:"state"`
	CropID         string `json:"crop_id,omitempty"`
	CropName       string `json:"crop_name,omitempty"`
	PlantedAt      int64  `json:"planted_at,omitempty"`
	RipeAt         int64  `json:"ripe_at,omitempty"`
	RemainSeconds  int    `json:"remain_seconds"`
	YieldTotal     int    `json:"yield_total,omitempty"`
	StolenQty      int    `json:"stolen_qty"`
	RemainingYield int    `json:"remaining_yield"`
	StealCount     int    `json:"steal_count"`
	RequiredLevel  int    `json:"required_level,omitempty"`
	UnlockCost     int64  `json:"unlock_cost,omitempty"`
	// Event 生长事件；当前茬没有事件时省略（已处理也下发，便于展示“已处理”）。
	Event *PlotEventView `json:"event,omitempty"`
}

// PlotEventView 生长事件视图。剩余时间按服务端时间计算，客户端只做展示。
type PlotEventView struct {
	Kind             string `json:"kind"`
	DeadlineAt       int64  `json:"deadline_at"`
	RemainingSeconds int    `json:"remaining_seconds"`
	Resolved         bool   `json:"resolved"`
}

// VisitPlotView 拜访他人农场的地块视图。隐藏产量细节，只暴露是否可偷，
// 避免客户端拿产量做任何结算推断。
type VisitPlotView struct {
	Index         int            `json:"index"`
	State         string         `json:"state"`
	CropID        string         `json:"crop_id,omitempty"`
	CropName      string         `json:"crop_name,omitempty"`
	RipeAt        int64          `json:"ripe_at,omitempty"`
	RemainSeconds int            `json:"remain_seconds"`
	Stealable     bool           `json:"stealable"`
	AlreadyStolen bool           `json:"already_stolen"`
	Event         *PlotEventView `json:"event,omitempty"`
}

// FarmView 自己的农场快照。
// StealAttemptsView 攻方当日偷菜次数。04:00 游戏日重置。
type StealAttemptsView struct {
	Used      int   `json:"used"`
	Limit     int   `json:"limit"`
	Remaining int   `json:"remaining"`
	ResetsAt  int64 `json:"resets_at"`
}

// StealAttemptsErrorData 次数用尽（1007）时的错误响应体，字段位置与成功响应一致。
type StealAttemptsErrorData struct {
	StealAttempts *StealAttemptsView `json:"steal_attempts"`
}

// CareQuotaView 每日串门照顾次数。与同部落帮浇共用 tribe_aid_daily.water_used，04:00 重置。
type CareQuotaView struct {
	Used      int   `json:"used"`
	Limit     int   `json:"limit"`
	Remaining int   `json:"remaining"`
	ResetsAt  int64 `json:"resets_at"`
}

// CareQuotaErrorData 照顾配额不足时的错误响应体，字段位置与成功响应一致。
type CareQuotaErrorData struct {
	CareQuota *CareQuotaView `json:"care_quota"`
}

// FarmView 自己农场。
type FarmView struct {
	Player        PlayerView         `json:"player"`
	Plots         []OwnerPlotView    `json:"plots"`
	Inventory     []InventoryItem    `json:"inventory"`
	ServerTime    int64              `json:"server_time"`
	StealAttempts *StealAttemptsView `json:"steal_attempts,omitempty"`
	// CareQuota 查看者自己的串门照顾配额。
	CareQuota *CareQuotaView `json:"care_quota,omitempty"`
	// Guard 守夜 buff；未开启阶段 2 或无有效守夜时省略。
	Guard *TribeGuardView `json:"guard,omitempty"`
}

// VisitView 他人农场快照。
type VisitView struct {
	Player        PlayerView         `json:"player"`
	Plots         []VisitPlotView    `json:"plots"`
	ServerTime    int64              `json:"server_time"`
	StealAttempts *StealAttemptsView `json:"steal_attempts,omitempty"`
	// CareQuota 查看者自己的串门照顾配额。
	CareQuota *CareQuotaView  `json:"care_quota,omitempty"`
	Guard     *TribeGuardView `json:"guard,omitempty"`
}

// StealBatchPlotResult 一键偷菜的单块结果。被守夜拦截时 ok=false、blocked=true、qty=0。
type StealBatchPlotResult struct {
	PlotIndex int    `json:"plot_index"`
	OK        bool   `json:"ok"`
	Blocked   bool   `json:"blocked"`
	Qty       int    `json:"qty"`
	ItemID    string `json:"item_id,omitempty"`
}

// StealBatchSummary 一键偷菜汇总。
type StealBatchSummary struct {
	Stolen            int `json:"stolen"`
	Blocked           int `json:"blocked"`
	AttemptsUsed      int `json:"attempts_used"`
	RemainingAttempts int `json:"remaining_attempts"`
	DailyLimit        int `json:"daily_limit"`
}

// StealBatchResult 一键偷菜响应。
type StealBatchResult struct {
	Results       []StealBatchPlotResult `json:"results"`
	Summary       StealBatchSummary      `json:"summary"`
	StealAttempts *StealAttemptsView     `json:"steal_attempts,omitempty"`
	Player        PlayerView             `json:"player"`
	Inventory     []InventoryItem        `json:"inventory"`
}

// CareResultView 串门照顾结果。tp 仅在与目标同部落时累加。
type CareResultView struct {
	Handled   int            `json:"handled"`
	XP        int            `json:"xp"`
	TP        int            `json:"tp"`
	Plots     []int          `json:"plots"`
	CareQuota *CareQuotaView `json:"care_quota,omitempty"`
	Player    PlayerView     `json:"player"`
}

// OrderItemView 订单条目视图。
type OrderItemView struct {
	ItemID string `json:"item_id"`
	Name   string `json:"name"`
	Qty    int64  `json:"qty"`
}

// OrderView 订单视图。
type OrderView struct {
	ID           string          `json:"id"`
	Requirements []OrderItemView `json:"requirements"`
	RewardCoins  int64           `json:"reward_coins"`
	RewardItems  []OrderItemView `json:"reward_items"`
	Status       string          `json:"status"`
	CreatedAt    int64           `json:"created_at"`
	ExpiresAt    int64           `json:"expires_at"`
	// RemainingSeconds 剩余秒数；expires_at=0（新手首单）或已过期时为 0。
	RemainingSeconds int64 `json:"remaining_seconds"`
	// ExpiringSoon 是否进入到期前提示窗口（默认 3 小时），客户端用于显示倒计时。
	ExpiringSoon bool  `json:"expiring_soon"`
	CompletedAt  int64 `json:"completed_at,omitempty"`
	CanComplete  bool  `json:"can_complete"`
}

// StealRecordView 偷菜流水视图。
type StealRecordView struct {
	ID             string `json:"id"`
	ThiefID        string `json:"thief_id"`
	ThiefNickname  string `json:"thief_nickname"`
	VictimID       string `json:"victim_id"`
	VictimNickname string `json:"victim_nickname"`
	PlotIndex      int    `json:"plot_index"`
	CropID         string `json:"crop_id"`
	CropName       string `json:"crop_name"`
	Qty            int    `json:"qty"`
	CreatedAt      int64  `json:"created_at"`
}

// SoldView 仓库出售结果，价格由服务端下发。
type SoldView struct {
	ItemID    string `json:"item_id"`
	Name      string `json:"name"`
	Qty       int64  `json:"qty"`
	UnitPrice int64  `json:"unit_price"`
	Coins     int64  `json:"coins"`
}

// ActionResult 写操作统一返回：结算后的玩家、可选农场/仓库、本次收益。
type ActionResult struct {
	Player    PlayerView       `json:"player"`
	Farm      *FarmView        `json:"farm,omitempty"`
	Inventory []InventoryItem  `json:"inventory,omitempty"`
	Gained    []InventoryItem  `json:"gained,omitempty"`
	Order     *OrderView       `json:"order,omitempty"`
	Steal     *StealRecordView `json:"steal,omitempty"`
	// Blocked 守夜拦截标记：拦截时 code=0、blocked=true、loot 为空。
	Blocked bool            `json:"blocked"`
	Loot    []InventoryItem `json:"loot"`
	// StealAttempts 本次偷菜后的当日剩余次数（仅偷菜响应返回）。
	StealAttempts *StealAttemptsView `json:"steal_attempts,omitempty"`
	Sold          *SoldView          `json:"sold,omitempty"`
	Bought        *SeedPurchase      `json:"bought,omitempty"`
	Cost          int64              `json:"cost,omitempty"`
}

// LoginResult 游客登录结果。
type LoginResult struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expires_at"`
	Created   bool   `json:"created"`
	// StarterXP 本次创建账号时写入的启动经验，0 表示本次没有发放（老账号或已发过）。
	StarterXP int64     `json:"starter_xp,omitempty"`
	Farm      *FarmView `json:"farm"`
}

func toPlayerView(a *domain.Account) PlayerView {
	return PlayerView{
		ID:        a.ID,
		Nickname:  a.Nickname,
		Level:     a.Level,
		Coins:     a.Coins,
		Exp:       a.Exp,
		PlotCount: a.PlotCount,
	}
}

func effectiveState(p domain.Plot, now int64) string {
	if !p.Unlocked || p.CropID == "" || p.State == domain.PlotStateEmpty {
		return domain.PlotStateEmpty
	}
	if p.RipeAt > 0 && now >= p.RipeAt {
		return domain.PlotStateRipe
	}
	return domain.PlotStateGrowing
}

func remainSeconds(ripeAt, now int64) int {
	if ripeAt <= now {
		return 0
	}
	return int((ripeAt - now + 999) / 1000)
}

func toInventoryView(a *domain.Account, catalog *game.Catalog) []InventoryItem {
	out := make([]InventoryItem, 0, len(a.Inventory))
	for id, qty := range a.Inventory {
		if qty <= 0 {
			continue
		}
		out = append(out, InventoryItem{ItemID: id, Name: catalog.ItemName(id), Qty: qty})
	}
	sortInventory(out)
	return out
}

func sortInventory(items []InventoryItem) {
	// 数量多的排前面，便于客户端直接展示；数量相同按 item_id 稳定排序。
	for i := 1; i < len(items); i++ {
		for j := i; j > 0; j-- {
			if items[j-1].Qty < items[j].Qty || (items[j-1].Qty == items[j].Qty && items[j-1].ItemID > items[j].ItemID) {
				items[j-1], items[j] = items[j], items[j-1]
				continue
			}
			break
		}
	}
}

func toStealRecordView(r domain.StealRecord, catalog *game.Catalog) StealRecordView {
	cropName := ""
	if def, ok := catalog.Crop(r.CropID); ok {
		cropName = def.Name
	}
	return StealRecordView{
		ID:             r.ID,
		ThiefID:        r.ThiefID,
		ThiefNickname:  r.ThiefNickname,
		VictimID:       r.VictimID,
		VictimNickname: r.VictimNickname,
		PlotIndex:      r.PlotIndex,
		CropID:         r.CropID,
		CropName:       cropName,
		Qty:            r.Qty,
		CreatedAt:      r.CreatedAt,
	}
}

func nowMillis(t time.Time) int64 { return t.UnixMilli() }

// syncLevel 按累计 XP 重算等级。等级只以经验为唯一依据，
// 等级表调整后老账号的超额等级会在下一次读写时被校正。
func syncLevel(levels []domain.LevelDef, acct *domain.Account) {
	if len(levels) == 0 {
		return
	}
	if lv := game.LevelForExp(levels, acct.Exp); lv != acct.Level {
		acct.Level = lv
	}
}
