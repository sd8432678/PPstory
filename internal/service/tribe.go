package service

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ppstory/server/internal/cache"
	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/protocol"
	"github.com/ppstory/server/internal/stage2"
	"github.com/ppstory/server/internal/store"
)

// TribeOptions 部落服务参数。
type TribeOptions struct {
	Config   *stage2.Config
	Location *time.Location
}

// TribeService 阶段 2 部落 A 批：部落 CRUD、TP 与等级、每日次数、周订单、仓库。
type TribeService struct {
	store   store.Store
	catalog *game.Catalog
	cfg     *stage2.Config
	loc     *time.Location
	// kv 邻居推荐缓存；加入/退出/踢人/解散后按成员失效。
	kv  cache.KVStore
	now func() time.Time
}

// NewTribeService 创建部落服务。
func NewTribeService(st store.Store, catalog *game.Catalog, cfg *stage2.Config, loc *time.Location) *TribeService {
	if loc == nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	return &TribeService{store: st, catalog: catalog, cfg: cfg, loc: loc, now: time.Now}
}

// SetNeighborCache 注入邻居推荐缓存，用于部落成员变化时失效 /players 结果。
func (s *TribeService) SetNeighborCache(kv cache.KVStore) { s.kv = kv }

// ---------- 视图 ----------

// TribeBenefits 等级权益。
type TribeBenefits struct {
	Level              int   `json:"level"`
	RequiredPoints     int64 `json:"required_points"`
	HarvestAidPerDay   int   `json:"harvest_aid_per_day"`
	WaterAidPerDay     int   `json:"water_aid_per_day"`
	GuardAidPerDay     int   `json:"guard_aid_per_day"`
	WarehouseSlots     int64 `json:"warehouse_slots"`
	TribeOrdersPerWeek int   `json:"tribe_orders_per_week"`
}

// TribeView 部落概览。
type TribeView struct {
	ID                 string         `json:"id"`
	Name               string         `json:"name"`
	Tag                string         `json:"tag"`
	Level              int            `json:"level"`
	ContributionPoints int64          `json:"contribution_points"`
	NextLevelPoints    *int64         `json:"next_level_points"`
	MemberCount        int            `json:"member_count"`
	MaxMembers         int            `json:"max_members"`
	MinMembersToActive int            `json:"min_members_to_activate"`
	Active             bool           `json:"active"`
	MyRole             string         `json:"my_role"`
	CreatedAt          int64          `json:"created_at"`
	Benefits           TribeBenefits  `json:"benefits"`
	NextBenefits       *TribeBenefits `json:"next_benefits"`
}

// TribeCooldownView 冷却展示。
type TribeCooldownView struct {
	Active           bool   `json:"active"`
	Scope            string `json:"scope"`
	ExpiresAt        int64  `json:"expires_at"`
	RemainingSeconds int64  `json:"remaining_seconds"`
}

// TribeEligibility 创建/加入条件拦截。
type TribeEligibility struct {
	CreateOK        bool     `json:"create_ok"`
	CreateBlockers  []string `json:"create_blockers"`
	JoinOK          bool     `json:"join_ok"`
	JoinBlockers    []string `json:"join_blockers"`
	CreateMinLevel  int      `json:"create_min_level"`
	CreateCostCoins int64    `json:"create_cost_coins"`
	JoinMinLevel    int      `json:"join_min_level"`
	JoinCostCoins   int64    `json:"join_cost_coins"`
}

// TribeOverview 大厅概览。
type TribeOverview struct {
	InTribe     bool              `json:"in_tribe"`
	Player      PlayerView        `json:"player"`
	Tribe       *TribeView        `json:"tribe"`
	Eligibility TribeEligibility  `json:"eligibility"`
	Cooldown    TribeCooldownView `json:"cooldown"`
}

// TribeMemberView 成员。
type TribeMemberView struct {
	AccountID string `json:"account_id"`
	Name      string `json:"name"`
	Level     int    `json:"level"`
	Role      string `json:"role"`
	// Online 为近似在线口径：最近一次登录在 5 分钟内。登录动作才刷新 last_login_at。
	Online   bool  `json:"online"`
	JoinedAt int64 `json:"joined_at"`
	IsMe     bool  `json:"is_me"`
}

// TribeMembersView 成员列表。
type TribeMembersView struct {
	Tribe   TribeView         `json:"tribe"`
	Members []TribeMemberView `json:"members"`
}

// AidBalance 单类次数。
type AidBalance struct {
	Used  int `json:"used"`
	Limit int `json:"limit"`
}

// DailyAidView 每日互助余额。
type DailyAidView struct {
	Harvest AidBalance `json:"harvest"`
	Water   AidBalance `json:"water"`
	Guard   AidBalance `json:"guard"`
	XP      AidBalance `json:"xp"`
}

// TribeAidPlotView 互助目标地块（不暴露原始产量，只给帮收预览收益）。
type TribeAidPlotView struct {
	PlotIndex        int    `json:"plot_index"`
	CropID           string `json:"crop_id"`
	CropName         string `json:"crop_name"`
	State            string `json:"state"`
	RipeAt           int64  `json:"ripe_at"`
	RemainSeconds    int64  `json:"remain_seconds"`
	RewardPreviewQty int64  `json:"reward_preview_qty"`
	HarvestedToday   bool   `json:"harvested_today"`
	WateredToday     bool   `json:"watered_today"`
}

// TribeGuardView 守夜 buff。Active=false 时其余字段为 0。
type TribeGuardView struct {
	Active           bool    `json:"active"`
	ExpiresAt        int64   `json:"expires_at"`
	RemainingSeconds int64   `json:"remaining_seconds"`
	DurationSeconds  int64   `json:"duration_seconds"`
	StealBlockChance float64 `json:"steal_block_chance"`
}

// TribeAidTargetView 互助目标成员。
type TribeAidTargetView struct {
	AccountID string             `json:"account_id"`
	Name      string             `json:"name"`
	Level     int                `json:"level"`
	Guard     *TribeGuardView    `json:"guard"`
	Plots     []TribeAidPlotView `json:"plots"`
}

// TribeAidView 互助面板。
type TribeAidView struct {
	Active     bool                 `json:"active"`
	Tribe      TribeBrief           `json:"tribe"`
	Daily      DailyAidView         `json:"daily"`
	XPDailyCap int                  `json:"xp_daily_cap"`
	Targets    []TribeAidTargetView `json:"targets"`
}

// TribeAidRewardView 帮收红利。
type TribeAidRewardView struct {
	ItemID   string `json:"item_id"`
	ItemName string `json:"item_name"`
	Qty      int64  `json:"qty"`
}

// TribeAidContributionView 本次互助的 TP 变化。
type TribeAidContributionView struct {
	TPAdded int64 `json:"tp_added"`
	TPTotal int64 `json:"tp_total"`
}

// TribeAidXPView 互助 XP 变化（受每日上限约束，超限仍给 TP）。
type TribeAidXPView struct {
	Granted   int `json:"granted"`
	DailyUsed int `json:"daily_used"`
	DailyCap  int `json:"daily_cap"`
}

// TribeAidResultView 帮收 / 帮浇 / 守夜统一响应。
type TribeAidResultView struct {
	Action               string                   `json:"action"`
	TargetAccountID      string                   `json:"target_account_id"`
	PlotIndex            int                      `json:"plot_index,omitempty"`
	Reward               *TribeAidRewardView      `json:"reward,omitempty"`
	TimeReductionSeconds int64                    `json:"time_reduction_seconds,omitempty"`
	NewRemainSeconds     int64                    `json:"new_remain_seconds,omitempty"`
	Guard                *TribeGuardView          `json:"guard,omitempty"`
	Blocked              bool                     `json:"blocked"`
	Refreshed            bool                     `json:"refreshed"`
	Contribution         TribeAidContributionView `json:"contribution"`
	XP                   TribeAidXPView           `json:"xp"`
	Daily                AidBalance               `json:"daily"`
	Message              string                   `json:"message"`
}

// TribeBrief 部落简要信息。
type TribeBrief struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Level              int    `json:"level"`
	MemberCount        int    `json:"member_count"`
	MinMembersToActive int    `json:"min_members_to_activate"`
}

// TribeOrderItemView 订单需求项。
type TribeOrderItemView struct {
	ItemID    string `json:"item_id"`
	Name      string `json:"name"`
	Qty       int64  `json:"qty"`
	Delivered int64  `json:"delivered"`
	Remaining int64  `json:"remaining"`
}

// TribeOrderProgress 进度。
type TribeOrderProgress struct {
	DeliveredQty int64 `json:"delivered_qty"`
	RequiredQty  int64 `json:"required_qty"`
	Percent      int   `json:"percent"`
	Complete     bool  `json:"complete"`
}

// TribeOrderRewardPreview 奖励预览。
type TribeOrderRewardPreview struct {
	TotalCoins     int64 `json:"total_coins"`
	TotalXP        int64 `json:"total_xp"`
	TPOnSettlement int64 `json:"tp_on_settlement"`
}

// TribeContributorView 贡献者。
type TribeContributorView struct {
	AccountID    string  `json:"account_id"`
	Name         string  `json:"name"`
	DeliveredQty int64   `json:"delivered_qty"`
	Ratio        float64 `json:"ratio"`
}

// TribeOrderMe 我的交付。
type TribeOrderMe struct {
	AccountID    string  `json:"account_id"`
	Contributed  bool    `json:"contributed"`
	DeliveredQty int64   `json:"delivered_qty"`
	Share        float64 `json:"share"`
}

// TribeOrderView 订单视图。
type TribeOrderView struct {
	ID                    string                        `json:"id"`
	WeekStartAt           int64                         `json:"week_start_at"`
	SlotIndex             int                           `json:"slot_index"`
	Status                string                        `json:"status"`
	Requirements          []TribeOrderItemView          `json:"requirements"`
	Progress              TribeOrderProgress            `json:"progress"`
	Contributors          []TribeContributorView        `json:"contributors"`
	ContributorCount      int                           `json:"contributor_count"`
	MinContributors       int                           `json:"min_contributors"`
	RewardPreview         TribeOrderRewardPreview       `json:"reward_preview"`
	Me                    TribeOrderMe                  `json:"me"`
	CanDeliver            bool                          `json:"can_deliver"`
	SettlementBlockReason string                        `json:"settlement_block_reason"`
	SettledAt             int64                         `json:"settled_at"`
	Allocations           []domain.TribeOrderSettlement `json:"allocations"`
}

// TribeOrdersView 本周订单。
type TribeOrdersView struct {
	WeekStartAt       int64            `json:"week_start_at"`
	RefreshWeekday    int              `json:"refresh_weekday"`
	RefreshHour       int              `json:"refresh_hour"`
	PerWeek           int              `json:"per_week"`
	MinContributors   int              `json:"min_contributors"`
	MaxSharePerMember float64          `json:"max_share_per_member"`
	SlotExempt        bool             `json:"slot_exempt"`
	NextRefreshAt     int64            `json:"next_refresh_at"`
	Orders            []TribeOrderView `json:"orders"`
}

// TribeWarehouseView 仓库概览。
type TribeWarehouseView struct {
	TribeID             string                   `json:"tribe_id"`
	TribeLevel          int                      `json:"tribe_level"`
	UnlockTribeLevel    int                      `json:"unlock_tribe_level"`
	Unlocked            bool                     `json:"unlocked"`
	Capacity            int64                    `json:"capacity"`
	Used                int64                    `json:"used"`
	Items               []TribeWarehouseItemView `json:"items"`
	MyInventory         []InventoryItem          `json:"my_inventory"`
	LogRetentionSeconds int64                    `json:"log_retention_seconds"`
}

// TribeWarehouseItemView 仓库条目。
type TribeWarehouseItemView struct {
	ItemID string `json:"item_id"`
	Name   string `json:"name"`
	Qty    int64  `json:"qty"`
}

// TribeWarehouseLogView 日志条目。
type TribeWarehouseLogView struct {
	ID           string `json:"id"`
	Action       string `json:"action"`
	AccountID    string `json:"account_id"`
	MemberName   string `json:"member_name"`
	ItemID       string `json:"item_id"`
	ItemName     string `json:"item_name"`
	Qty          int64  `json:"qty"`
	BalanceAfter int64  `json:"balance_after"`
	CreatedAt    int64  `json:"created_at"`
}

// TribeWarehouseLogsView 日志列表。
type TribeWarehouseLogsView struct {
	Items        []TribeWarehouseLogView `json:"items"`
	NextBeforeID string                  `json:"next_before_id"`
}

// TribeDeliverResult 交付结果。
type TribeDeliverResult struct {
	Order       TribeOrderView                `json:"order"`
	Allocations []domain.TribeOrderSettlement `json:"allocations"`
	Message     string                        `json:"message"`
}

// ---------- 基础工具 ----------

func (s *TribeService) nowMs() int64 { return s.now().UnixMilli() }

// GameDayStart 返回最近一个 04:00 游戏日起点（毫秒）。
func (s *TribeService) GameDayStart(now time.Time) time.Time {
	t := now.In(s.loc)
	day := time.Date(t.Year(), t.Month(), t.Day(), s.cfg.TribeOrders.RefreshHour, 0, 0, 0, s.loc)
	if day.After(t) {
		day = day.AddDate(0, 0, -1)
	}
	return day
}

// WeekStart 返回最近一个周一 04:00（毫秒基准）。
func (s *TribeService) WeekStart(now time.Time) time.Time {
	t := now.In(s.loc)
	day := time.Date(t.Year(), t.Month(), t.Day(), s.cfg.TribeOrders.RefreshHour, 0, 0, 0, s.loc)
	offset := (int(t.Weekday()) - s.cfg.TribeOrders.RefreshWeekday + 7) % 7
	start := day.AddDate(0, 0, -offset)
	if start.After(t) {
		start = start.AddDate(0, 0, -7)
	}
	return start
}

func (s *TribeService) level(level int) stage2.Level {
	idx := level - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(s.cfg.Tribe.Levels) {
		idx = len(s.cfg.Tribe.Levels) - 1
	}
	return s.cfg.Tribe.Levels[idx]
}

func (s *TribeService) benefits(lv stage2.Level) TribeBenefits {
	return TribeBenefits{
		Level: lv.Level, RequiredPoints: lv.ContributionPoints,
		HarvestAidPerDay: lv.HarvestAidPerDay, WaterAidPerDay: lv.WaterAidPerDay,
		GuardAidPerDay: lv.GuardAidPerDay, WarehouseSlots: lv.WarehouseSlots,
		TribeOrdersPerWeek: lv.TribeOrdersPerWeek,
	}
}

func (s *TribeService) tribeView(t *domain.Tribe, myRole string) *TribeView {
	// 等级以 TP 推导为准（TP 只增不减，避免漏写 level 时权益滞后）。
	lvl := t.Level
	if calc := s.cfg.LevelFor(t.ContributionPoints).Level; calc > lvl {
		lvl = calc
	}
	cur := s.level(lvl)
	lv := s.benefits(cur)
	v := &TribeView{
		ID: fmt.Sprintf("tribe_%d", t.ID), Name: t.Name, Tag: t.Tag, Level: lvl,
		ContributionPoints: t.ContributionPoints, MemberCount: t.MemberCount,
		MaxMembers: s.cfg.Unlock.MaxMembers, MinMembersToActive: s.cfg.Unlock.MinMembersToActivate,
		Active: t.MemberCount >= s.cfg.Unlock.MinMembersToActivate,
		MyRole: myRole, CreatedAt: t.CreatedAt, Benefits: lv,
	}
	if lvl < s.cfg.MaxLevel().Level {
		next := s.benefits(s.level(lvl + 1))
		v.NextBenefits = &next
		pts := next.RequiredPoints
		v.NextLevelPoints = &pts
	}
	return v
}

func (s *TribeService) cooldownView(accountID string, nowMs int64) (TribeCooldownView, error) {
	c, err := s.store.GetTribeCooldown(context.Background(), accountID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return TribeCooldownView{}, err
	}
	v := TribeCooldownView{}
	if c != nil && c.UntilMs > nowMs {
		v.Active, v.Scope, v.ExpiresAt = true, c.Scope, c.UntilMs
		v.RemainingSeconds = (c.UntilMs - nowMs) / 1000
	}
	return v, nil
}

func (s *TribeService) requireMember(ctx context.Context, accountID string) (*domain.Account, *domain.Tribe, *domain.TribeMember, error) {
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, nil, nil, mapStoreErr(err)
	}
	if acct.TribeID == 0 {
		return nil, nil, nil, TribeError(protocol.CodeTribeNotJoined, "尚未加入部落")
	}
	t, err := s.store.GetTribe(ctx, acct.TribeID)
	if err != nil {
		return nil, nil, nil, mapStoreErr(err)
	}
	m, err := s.store.GetTribeMember(ctx, acct.TribeID, accountID)
	if err != nil {
		return nil, nil, nil, mapStoreErr(err)
	}
	return acct, t, m, nil
}

// ---------- 大厅 / CRUD ----------

// Overview 返回大厅概览（未加入也返回 code=0）。
func (s *TribeService) Overview(ctx context.Context, accountID string) (*TribeOverview, error) {
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	nowMs := s.nowMs()
	cd, err := s.cooldownView(accountID, nowMs)
	if err != nil {
		return nil, err
	}
	out := &TribeOverview{Player: toPlayerView(acct), Cooldown: cd}
	out.Eligibility.CreateMinLevel = s.cfg.Unlock.CreateMinLevel
	out.Eligibility.CreateCostCoins = s.cfg.Unlock.CreateCostCoins
	out.Eligibility.JoinMinLevel = s.cfg.Unlock.JoinMinLevel
	out.Eligibility.JoinCostCoins = s.cfg.Unlock.JoinCostCoins
	blockCreate := []string{}
	blockJoin := []string{}
	if acct.Level < s.cfg.Unlock.CreateMinLevel {
		blockCreate = append(blockCreate, "level")
	}
	if acct.Coins < s.cfg.Unlock.CreateCostCoins {
		blockCreate = append(blockCreate, "coins")
	}
	if acct.Level < s.cfg.Unlock.JoinMinLevel {
		blockJoin = append(blockJoin, "level")
	}
	if cd.Active {
		blockCreate = append(blockCreate, "cooldown")
		blockJoin = append(blockJoin, "cooldown")
	}
	if acct.TribeID != 0 {
		blockCreate = append(blockCreate, "joined")
		blockJoin = append(blockJoin, "joined")
	}
	out.Eligibility.CreateBlockers = blockCreate
	out.Eligibility.JoinBlockers = blockJoin
	out.Eligibility.CreateOK = len(blockCreate) == 0
	out.Eligibility.JoinOK = len(blockJoin) == 0
	if acct.TribeID == 0 {
		return out, nil
	}
	t, err := s.store.GetTribe(ctx, acct.TribeID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	role := "member"
	if m, err := s.store.GetTribeMember(ctx, t.ID, accountID); err == nil {
		role = m.Role
	}
	out.InTribe = true
	out.Tribe = s.tribeView(t, role)
	return out, nil
}

func validTribeName(s string, rule stage2.NameRule) bool {
	n := utf8.RuneCountInString(s)
	return n >= rule.MinLength && n <= rule.MaxLength
}

func validTribeTag(s string, rule stage2.NameRule) bool {
	if utf8.RuneCountInString(s) != rule.TagLength {
		return false
	}
	for _, r := range s {
		if r == ' ' || r == '\u3000' {
			return false
		}
	}
	return true
}

// Create 创建部落。
func (s *TribeService) Create(ctx context.Context, accountID, name, tag string) (*TribeOverview, error) {
	name, tag = strings.TrimSpace(name), strings.TrimSpace(tag)
	if !validTribeName(name, s.cfg.Tribe.NameRule) || !validTribeTag(tag, s.cfg.Tribe.NameRule) {
		return nil, TribeError(protocol.CodeTribeNameInvalid, "部落名称需 2–8 个字符，标签需恰好 4 个字符")
	}
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if acct.TribeID != 0 {
		return nil, TribeError(protocol.CodeTribeAlreadyJoined, "已经在部落中")
	}
	if acct.Level < s.cfg.Unlock.CreateMinLevel {
		return nil, TribeError(protocol.CodeTribeLevelLow, "等级不足 %d 级，无法创建部落", s.cfg.Unlock.CreateMinLevel)
	}
	if acct.Coins < s.cfg.Unlock.CreateCostCoins {
		return nil, TribeError(protocol.CodeTribeCoinsLow, "金币不足 %d，无法创建部落", s.cfg.Unlock.CreateCostCoins)
	}
	cd, err := s.cooldownView(accountID, s.nowMs())
	if err != nil {
		return nil, err
	}
	if cd.Active {
		return nil, TribeError(protocol.CodeTribeCooldown, "退出/解散冷却中，%d 秒后可创建", cd.RemainingSeconds)
	}
	if _, err := s.store.GetTribeByName(ctx, name); err == nil {
		return nil, TribeError(protocol.CodeTribeNameTaken, "部落名称已被占用")
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, mapStoreErr(err)
	}
	t := &domain.Tribe{Name: name, Tag: tag, LeaderID: accountID}
	if err := s.store.CreateTribe(ctx, t, acct.Nickname, s.cfg.Unlock.CreateCostCoins, s.nowMs()); err != nil {
		if errors.Is(err, store.ErrAlreadyExists) {
			return nil, TribeError(protocol.CodeTribeNameTaken, "部落名称已被占用")
		}
		if errors.Is(err, store.ErrConflict) {
			return nil, TribeError(protocol.CodeTribeCoinsLow, "金币不足，无法创建部落")
		}
		return nil, mapStoreErr(err)
	}
	return s.Overview(ctx, accountID)
}

// List 可加入部落列表。
func (s *TribeService) List(ctx context.Context, keyword string, limit int) ([]TribeView, int, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	tribes, err := s.store.ListTribes(ctx, keyword, limit)
	if err != nil {
		return nil, 0, mapStoreErr(err)
	}
	out := make([]TribeView, 0, len(tribes))
	for i := range tribes {
		v := s.tribeView(&tribes[i], "")
		out = append(out, *v)
	}
	return out, len(out), nil
}

// Join 加入部落。
func (s *TribeService) Join(ctx context.Context, accountID string, tribeID int64) (*TribeOverview, error) {
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if acct.TribeID != 0 {
		return nil, TribeError(protocol.CodeTribeAlreadyJoined, "已经在部落中")
	}
	if acct.Level < s.cfg.Unlock.JoinMinLevel {
		return nil, TribeError(protocol.CodeTribeLevelLow, "等级不足 %d 级，无法加入部落", s.cfg.Unlock.JoinMinLevel)
	}
	cd, err := s.cooldownView(accountID, s.nowMs())
	if err != nil {
		return nil, err
	}
	if cd.Active {
		return nil, TribeError(protocol.CodeTribeCooldown, "退出/解散冷却中，%d 秒后可加入", cd.RemainingSeconds)
	}
	t, err := s.store.GetTribe(ctx, tribeID)
	if err != nil {
		return nil, TribeError(protocol.CodeTribeNotFound, "部落不存在或已解散")
	}
	if t.MemberCount >= s.cfg.Unlock.MaxMembers {
		return nil, TribeError(protocol.CodeTribeFull, "部落人数已满")
	}
	if err := s.store.AddTribeMember(ctx, &domain.TribeMember{
		TribeID: tribeID, AccountID: accountID, Name: acct.Nickname, Level: acct.Level,
	}, s.nowMs()); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, TribeError(protocol.CodeTribeAlreadyJoined, "已经在部落中")
		}
		return nil, mapStoreErr(err)
	}
	s.invalidateTribeNeighborCache(ctx, tribeID)
	return s.Overview(ctx, accountID)
}

// invalidateTribeNeighborCache 部落成员变化后失效全部成员的 /players 缓存。
// 失败不阻断业务，缓存到期后会自愈（宁可多推同部落也不报错）。
func (s *TribeService) invalidateTribeNeighborCache(ctx context.Context, tribeID int64) {
	invalidateNeighborCache(ctx, s.kv, s.tribeMemberIDs(ctx, tribeID), tribeID)
}

// tribeMemberIDs 读取当前成员账号；成员被移除前先取快照，保证被移除者与留守者缓存都失效。
func (s *TribeService) tribeMemberIDs(ctx context.Context, tribeID int64) []string {
	members, err := s.store.ListTribeMembers(ctx, tribeID)
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(members))
	for _, m := range members {
		ids = append(ids, m.AccountID)
	}
	return ids
}

// Leave 退出部落（族长需先转让或解散）。
func (s *TribeService) Leave(ctx context.Context, accountID string) error {
	acct, t, m, err := s.requireMember(ctx, accountID)
	if err != nil {
		return err
	}
	if m.Role == "leader" {
		return TribeError(protocol.CodeTribeNoPermission, "族长不能直接退出，请先转让族长或解散部落")
	}
	nowMs := s.nowMs()
	memberIDs := s.tribeMemberIDs(ctx, t.ID)
	if err := s.store.RefundTribeDeliveries(ctx, t.ID, accountID, nowMs); err != nil {
		return mapStoreErr(err)
	}
	if err := s.store.RemoveTribeMember(ctx, t.ID, accountID); err != nil {
		return mapStoreErr(err)
	}
	_ = acct
	invalidateNeighborCache(ctx, s.kv, memberIDs, t.ID)
	if err := s.store.SetTribeCooldown(ctx, accountID, "leave", nowMs+s.cfg.Unlock.LeaveCooldownSeconds*1000); err != nil {
		return mapStoreErr(err)
	}
	return nil
}

// Disband 解散部落（族长）。
func (s *TribeService) Disband(ctx context.Context, accountID string) error {
	_, t, m, err := s.requireMember(ctx, accountID)
	if err != nil {
		return err
	}
	if m.Role != "leader" {
		return TribeError(protocol.CodeTribeNoPermission, "只有族长可以解散部落")
	}
	nowMs := s.nowMs()
	memberIDs := s.tribeMemberIDs(ctx, t.ID)
	if err := s.store.DisbandTribe(ctx, t.ID, nowMs); err != nil {
		return mapStoreErr(err)
	}
	invalidateNeighborCache(ctx, s.kv, memberIDs, t.ID)
	if err := s.store.SetTribeCooldown(ctx, accountID, "disband", nowMs+s.cfg.Unlock.DissolveCooldownSeconds*1000); err != nil {
		return mapStoreErr(err)
	}
	return nil
}

// Transfer 转让族长。
func (s *TribeService) Transfer(ctx context.Context, accountID, targetID string) error {
	_, t, m, err := s.requireMember(ctx, accountID)
	if err != nil {
		return err
	}
	if m.Role != "leader" {
		return TribeError(protocol.CodeTribeNoPermission, "只有族长可以转让")
	}
	if targetID == accountID {
		return TribeError(protocol.CodeTribeInvalidTarget, "不能转让给自己")
	}
	if _, err := s.store.GetTribeMember(ctx, t.ID, targetID); err != nil {
		return TribeError(protocol.CodeTribeInvalidTarget, "目标不是本部落成员")
	}
	return mapStoreErr(s.store.TransferTribeLeader(ctx, t.ID, targetID, accountID, s.nowMs()))
}

// Kick 踢出成员。
func (s *TribeService) Kick(ctx context.Context, accountID, targetID string) (int, error) {
	_, t, m, err := s.requireMember(ctx, accountID)
	if err != nil {
		return 0, err
	}
	if m.Role != "leader" {
		return 0, TribeError(protocol.CodeTribeNoPermission, "只有族长可以踢人")
	}
	if targetID == accountID {
		return 0, TribeError(protocol.CodeTribeNoPermission, "不能踢出自己")
	}
	if _, err := s.store.GetTribeMember(ctx, t.ID, targetID); err != nil {
		return 0, TribeError(protocol.CodeNotFound, "成员不存在")
	}
	nowMs := s.nowMs()
	memberIDs := s.tribeMemberIDs(ctx, t.ID)
	if err := s.store.RefundTribeDeliveries(ctx, t.ID, targetID, nowMs); err != nil {
		return 0, mapStoreErr(err)
	}
	if err := s.store.RemoveTribeMember(ctx, t.ID, targetID); err != nil {
		return 0, mapStoreErr(err)
	}
	invalidateNeighborCache(ctx, s.kv, memberIDs, t.ID)
	return t.MemberCount - 1, nil
}

// membersOnlineWindowSeconds 成员“在线”近似窗口：最近登录在 5 分钟内。
// last_login_at 只在登录时刷新，不能代表实时在线，客户端仅作展示。
const membersOnlineWindowSeconds = 300

// Members 成员列表。
func (s *TribeService) Members(ctx context.Context, accountID string) (*TribeMembersView, error) {
	_, t, m, err := s.requireMember(ctx, accountID)
	if err != nil {
		return nil, err
	}
	list, err := s.store.ListTribeMembers(ctx, t.ID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	nowSec := s.now().Unix()
	out := &TribeMembersView{Tribe: *s.tribeView(t, m.Role), Members: make([]TribeMemberView, 0, len(list))}
	for _, x := range list {
		online := false
		if acct, err := s.store.GetAccount(ctx, x.AccountID); err == nil && acct.LastLoginAt > 0 {
			online = nowSec-acct.LastLoginAt <= membersOnlineWindowSeconds
		}
		out.Members = append(out.Members, TribeMemberView{
			AccountID: x.AccountID, Name: x.Name, Level: x.Level, Role: x.Role,
			Online: online, JoinedAt: x.JoinedAt, IsMe: x.AccountID == accountID,
		})
	}
	return out, nil
}

// ---------- 每日次数（A 批只读概览；扣减接口留给 B 批帮收/帮浇） ----------

func (s *TribeService) aidLimits(lv stage2.Level) (harvest, water, guard int) {
	return lv.HarvestAidPerDay, lv.WaterAidPerDay, lv.GuardAidPerDay
}

// Aid 返回互助面板。
func (s *TribeService) Aid(ctx context.Context, accountID string) (*TribeAidView, error) {
	_, t, _, err := s.requireMember(ctx, accountID)
	if err != nil {
		return nil, err
	}
	lv := s.levelOf(t)
	harvest, water, guard := s.aidLimits(lv)
	day := s.GameDayStart(s.now())
	d, err := s.store.GetTribeDaily(ctx, t.ID, accountID, day.UnixMilli())
	if err != nil {
		return nil, mapStoreErr(err)
	}
	out := &TribeAidView{
		Active: t.MemberCount >= s.cfg.Unlock.MinMembersToActivate,
		Tribe: TribeBrief{
			ID: fmt.Sprintf("tribe_%d", t.ID), Name: t.Name, Level: t.Level,
			MemberCount: t.MemberCount, MinMembersToActive: s.cfg.Unlock.MinMembersToActivate,
		},
		Daily: DailyAidView{
			Harvest: AidBalance{Used: d.HarvestUsed, Limit: harvest},
			Water:   AidBalance{Used: d.WaterUsed, Limit: water},
			Guard:   AidBalance{Used: d.GuardUsed, Limit: guard},
			XP:      AidBalance{Used: d.XPUsed, Limit: s.cfg.Aid.DailyXPCap},
		},
		XPDailyCap: s.cfg.Aid.DailyXPCap,
		Targets:    []TribeAidTargetView{},
	}
	members, err := s.store.ListTribeMembers(ctx, t.ID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	// 互助流水是“每地块每日 1 次”的权威来源，面板直接按当日流水标注。
	logs, err := s.store.ListTribeAidLogs(ctx, t.ID, day.UnixMilli())
	if err != nil {
		return nil, mapStoreErr(err)
	}
	flags := make(map[string]bool, len(logs))
	for _, l := range logs {
		flags[aidPlotFlagKey(l.TargetID, l.Action, l.PlotIndex)] = true
	}
	guards, err := s.store.ListTribeGuards(ctx, t.ID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	guardOf := make(map[string]domain.TribeGuard, len(guards))
	for _, g := range guards {
		guardOf[g.TargetID] = g
	}
	nowMs := s.nowMs()
	for _, mem := range members {
		if mem.AccountID == accountID {
			continue
		}
		target, err := s.store.GetAccount(ctx, mem.AccountID)
		if err != nil {
			continue
		}
		gv := &TribeGuardView{DurationSeconds: s.cfg.Aid.Guard.DurationSeconds, StealBlockChance: s.cfg.Aid.Guard.StealBlockChance}
		if g, ok := guardOf[mem.AccountID]; ok && g.ExpiresAt > nowMs {
			gv.Active = true
			gv.ExpiresAt = g.ExpiresAt
			gv.RemainingSeconds = (g.ExpiresAt - nowMs + 999) / 1000
		}
		tv := TribeAidTargetView{AccountID: mem.AccountID, Name: target.Nickname, Level: target.Level, Guard: gv, Plots: []TribeAidPlotView{}}
		for i := range target.Plots {
			p := target.Plots[i]
			if !p.Unlocked || p.CropID == "" {
				continue
			}
			state := effectiveState(p, nowMs)
			if state == domain.PlotStateEmpty {
				continue
			}
			crop, ok := s.catalog.Crop(p.CropID)
			if !ok {
				continue
			}
			pv := TribeAidPlotView{
				PlotIndex: p.Index, CropID: p.CropID, CropName: crop.Name, State: state,
				RipeAt: p.RipeAt, RemainSeconds: int64(remainSeconds(p.RipeAt, nowMs)),
				HarvestedToday: flags[aidPlotFlagKey(mem.AccountID, "harvest", p.Index)],
				WateredToday:   flags[aidPlotFlagKey(mem.AccountID, "water", p.Index)],
			}
			if state == domain.PlotStateRipe {
				left := p.YieldTotal - p.StolenQty
				if left < 0 {
					left = 0
				}
				pv.RewardPreviewQty = int64(math.Floor(float64(left) * s.cfg.Aid.Harvest.HelperRewardRate))
			}
			tv.Plots = append(tv.Plots, pv)
		}
		out.Targets = append(out.Targets, tv)
	}
	sort.Slice(out.Targets, func(i, j int) bool { return out.Targets[i].AccountID < out.Targets[j].AccountID })
	return out, nil
}

// ---------- 帮收 / 帮浇 / 守夜（B 批） ----------

// aidPlotFlagKey 互助面板标记：目标地块当日是否已被帮收/帮浇。
func aidPlotFlagKey(targetID, action string, plotIndex int) string {
	return fmt.Sprintf("%s|%s|%d", targetID, action, plotIndex)
}

// levelOf 返回按 TP 推导后的当前部落等级权益（等级以 TP 为准，避免漏写 level 时权益滞后）。
func (s *TribeService) levelOf(t *domain.Tribe) stage2.Level {
	lvl := t.Level
	if calc := s.cfg.LevelFor(t.ContributionPoints).Level; calc > lvl {
		lvl = calc
	}
	return s.level(lvl)
}

// syncTribeLevel 结算 TP 后把等级落库，保证下一次读取的权益立即生效。
func (s *TribeService) syncTribeLevel(ctx context.Context, tribeID int64) {
	fresh, err := s.store.GetTribe(ctx, tribeID)
	if err != nil {
		return
	}
	lv := s.cfg.LevelFor(fresh.ContributionPoints)
	if lv.Level != fresh.Level {
		fresh.Level = lv.Level
		fresh.UpdatedAt = s.nowMs()
		_ = s.store.SaveTribe(ctx, fresh)
	}
}

// FarmAidRecordView 被帮助记录条目。
type FarmAidRecordView struct {
	ID              string `json:"id"`
	Action          string `json:"action"`
	HelperAccountID string `json:"helper_account_id"`
	HelperName      string `json:"helper_name"`
	PlotIndex       int    `json:"plot_index"`
	CropID          string `json:"crop_id"`
	CropName        string `json:"crop_name"`
	Qty             int64  `json:"qty"`
	CreatedAt       int64  `json:"created_at"`
}

// FarmAidRecordsView 被帮助记录列表。
type FarmAidRecordsView struct {
	Items []FarmAidRecordView `json:"items"`
}

// FarmAidRecords 读取自己被帮收/帮浇的记录，按时间倒序。
func (s *TribeService) FarmAidRecords(ctx context.Context, accountID string, limit int) (*FarmAidRecordsView, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	records, err := s.store.ListTribeAidRecords(ctx, accountID, limit)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	out := &FarmAidRecordsView{Items: make([]FarmAidRecordView, 0, len(records))}
	for _, r := range records {
		item := FarmAidRecordView{
			ID: r.ID, Action: r.Action, HelperAccountID: r.HelperID, HelperName: r.HelperName,
			PlotIndex: r.PlotIndex, CropID: r.CropID, Qty: r.Qty, CreatedAt: r.CreatedAt,
		}
		if def, ok := s.catalog.Crop(r.CropID); ok {
			item.CropName = def.Name
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// HarvestAid 帮收：目标地块成熟时，帮助者获得 floor(剩余产量 × helperRewardRate)，主人不减产。
func (s *TribeService) HarvestAid(ctx context.Context, accountID, targetID string, plotIndex int) (*TribeAidResultView, error) {
	return s.settleAid(ctx, accountID, targetID, "harvest", plotIndex)
}

// WaterAid 帮浇：缩短剩余成熟时间 max(1, floor(remain_seconds × timeReductionRate))。
func (s *TribeService) WaterAid(ctx context.Context, accountID, targetID string, plotIndex int) (*TribeAidResultView, error) {
	return s.settleAid(ctx, accountID, targetID, "water", plotIndex)
}

// GuardAid 守夜：给同部落成员挂 2 小时 buff，同目标不叠加只刷新。
func (s *TribeService) GuardAid(ctx context.Context, accountID, targetID string) (*TribeAidResultView, error) {
	return s.settleAid(ctx, accountID, targetID, "guard", -1)
}

func (s *TribeService) settleAid(ctx context.Context, accountID, targetID, action string, plotIndex int) (*TribeAidResultView, error) {
	_, t, _, err := s.requireMember(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if targetID == accountID {
		return nil, TribeError(protocol.CodeTribeInvalidTarget, "不能对自己发起互助")
	}
	if t.MemberCount < s.cfg.Unlock.MinMembersToActivate {
		return nil, TribeError(protocol.CodeTribeInactive, "部落成员不足 %d 人，互助尚未激活", s.cfg.Unlock.MinMembersToActivate)
	}
	if _, err := s.store.GetTribeMember(ctx, t.ID, targetID); err != nil {
		return nil, TribeError(protocol.CodeTribeInvalidTarget, "互助目标无效：仅可帮助同部落的其他成员")
	}

	lv := s.levelOf(t)
	harvestLimit, waterLimit, guardLimit := s.aidLimits(lv)
	req := domain.TribeAidSettleRequest{
		TribeID: t.ID, HelperID: accountID, TargetID: targetID, Action: action,
		PlotIndex: plotIndex, DayStartAt: s.GameDayStart(s.now()).UnixMilli(), NowMs: s.nowMs(),
		XPCap: s.cfg.Aid.DailyXPCap, YieldItemIDs: s.yieldItemIDs(),
	}
	var limit int
	var tp int64
	switch action {
	case "harvest":
		limit, tp = harvestLimit, s.cfg.Contribution.Sources.HarvestAid
		req.XP = s.cfg.Aid.Harvest.XP
		req.RewardRate = s.cfg.Aid.Harvest.HelperRewardRate
	case "water":
		limit, tp = waterLimit, s.cfg.Contribution.Sources.WaterAid
		req.XP = s.cfg.Aid.Water.XP
		req.WaterRate = s.cfg.Aid.Water.TimeReductionRate
	case "guard":
		limit, tp = guardLimit, s.cfg.Contribution.Sources.GuardAid
		req.XP = s.cfg.Aid.Guard.XP
		req.GuardDurationSeconds = s.cfg.Aid.Guard.DurationSeconds
	default:
		return nil, InvalidParam("未知互助类型")
	}
	req.Limit, req.TP = limit, tp

	res, err := s.store.SettleTribeAid(ctx, req)
	if err != nil {
		return nil, s.mapAidErr(action, err)
	}
	s.syncTribeLevel(ctx, t.ID)

	used := res.Daily.HarvestUsed
	if action == "water" {
		used = res.Daily.WaterUsed
	} else if action == "guard" {
		used = res.Daily.GuardUsed
	}
	out := &TribeAidResultView{
		Action: action, TargetAccountID: targetID, PlotIndex: plotIndex,
		Contribution: TribeAidContributionView{TPAdded: tp, TPTotal: res.TPTotal},
		XP:           TribeAidXPView{Granted: res.XPGranted, DailyUsed: res.Daily.XPUsed, DailyCap: s.cfg.Aid.DailyXPCap},
		Daily:        AidBalance{Used: used, Limit: limit},
	}
	switch action {
	case "harvest":
		name := s.catalog.ItemName(res.RewardItemID)
		out.Reward = &TribeAidRewardView{ItemID: res.RewardItemID, ItemName: name, Qty: res.RewardQty}
		out.PlotIndex = plotIndex
		out.Message = fmt.Sprintf("帮收成功：获得 %s ×%d（+%d TP，+%d 经验）", name, res.RewardQty, tp, res.XPGranted)
	case "water":
		out.TimeReductionSeconds = res.TimeReductionSec
		out.NewRemainSeconds = res.NewRemainSeconds
		out.PlotIndex = plotIndex
		out.Message = fmt.Sprintf("帮浇成功：剩余时间缩短 %d 秒（+%d TP，+%d 经验）", res.TimeReductionSec, tp, res.XPGranted)
	case "guard":
		out.Blocked = false
		out.Refreshed = res.GuardRefreshed
		out.PlotIndex = 0
		if res.Guard != nil {
			out.Guard = &TribeGuardView{
				Active: true, ExpiresAt: res.Guard.ExpiresAt,
				RemainingSeconds: (res.Guard.ExpiresAt - req.NowMs + 999) / 1000,
				DurationSeconds:  s.cfg.Aid.Guard.DurationSeconds,
				StealBlockChance: s.cfg.Aid.Guard.StealBlockChance,
			}
		}
		out.Message = fmt.Sprintf("守夜已生效：%d 小时内每次被偷 %.0f%% 概率拦截（+%d TP，+%d 经验）",
			s.cfg.Aid.Guard.DurationSeconds/3600, s.cfg.Aid.Guard.StealBlockChance*100, tp, res.XPGranted)
	}
	return out, nil
}

// yieldItemIDs 构建作物 → 产物映射，帮收结算按目标地块实际作物取产物。
func (s *TribeService) yieldItemIDs() map[string]string {
	out := make(map[string]string)
	for _, c := range s.catalog.Crops() {
		out[c.ID] = c.YieldItemID
	}
	return out
}

// mapAidErr 把仓储结算错误映射为契约 v2 的互助错误码。
func (s *TribeService) mapAidErr(action string, err error) error {
	switch {
	case errors.Is(err, store.ErrTribeAidLowYield):
		return TribeError(protocol.CodeTribeAidPlotInvalid, "该地块产量过低，无法帮收")
	case errors.Is(err, store.ErrTribeAidPlotState):
		if action == "water" {
			return TribeError(protocol.CodeTribeAidPlotInvalid, "该地块不是生长中状态，无法帮浇")
		}
		return TribeError(protocol.CodeTribeAidPlotInvalid, "地块状态不支持或今日已帮收")
	case errors.Is(err, store.ErrTribeAidDone):
		if action == "water" {
			return TribeError(protocol.CodeTribeAidPlotWatered, "该地块今日已浇水")
		}
		return TribeError(protocol.CodeTribeAidPlotInvalid, "该地块今日已帮收")
	case errors.Is(err, store.ErrConflict):
		return TribeError(protocol.CodeTribeDailyExhausted, "今日该类互助次数已用完")
	case errors.Is(err, store.ErrNotFound):
		return TribeError(protocol.CodeTribeInvalidTarget, "互助目标无效：仅可帮助同部落的其他成员")
	default:
		return mapStoreErr(err)
	}
}

// ---------- 部落周订单 ----------

func (s *TribeService) weekKey(now time.Time) int64 {
	return s.WeekStart(now).UnixMilli()
}

func hashPick(seed string, mod int) int {
	if mod <= 0 {
		return 0
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	return int(h.Sum32() % uint32(mod))
}

// tribeOrderCropPoolSize 与 0.2.1 配置 requirement.cropPool=top3_by_price_among_unlocked 对应。
const tribeOrderCropPoolSize = 3

// tribeOrderUnlockLevel 返回部落订单的作物解锁基准等级。
// 部落订单由全体成员共享，取当前成员的最低等级，保证每个人都能种出被要求的作物。
func (s *TribeService) tribeOrderUnlockLevel(ctx context.Context, tribeID int64) int {
	members, err := s.store.ListTribeMembers(ctx, tribeID)
	if err != nil {
		return 1
	}
	minLevel := 0
	for _, m := range members {
		acct, err := s.store.GetAccount(ctx, m.AccountID)
		if err != nil {
			continue
		}
		if minLevel == 0 || acct.Level < minLevel {
			minLevel = acct.Level
		}
	}
	if minLevel <= 0 {
		minLevel = 1
	}
	return minLevel
}

// tribeOrderCropPool 返回当前已解锁作物按售价降序的前 3 种（同价按 ID 升序）。
func (s *TribeService) tribeOrderCropPool(ctx context.Context, tribeID int64) []domain.CropDef {
	level := s.tribeOrderUnlockLevel(ctx, tribeID)
	crops := s.catalog.Crops()
	pool := make([]domain.CropDef, 0, len(crops))
	for _, c := range crops {
		if c.UnlockLevel <= level {
			pool = append(pool, c)
		}
	}
	if len(pool) == 0 {
		return nil
	}
	sort.SliceStable(pool, func(i, j int) bool {
		if pool[i].SellPrice != pool[j].SellPrice {
			return pool[i].SellPrice > pool[j].SellPrice
		}
		return pool[i].ID < pool[j].ID
	})
	if len(pool) > tribeOrderCropPoolSize {
		pool = pool[:tribeOrderCropPoolSize]
	}
	return pool
}

// tribeOrderQty 按 0.2.1 公式算需求量：clamp(round_to_N(targetValueCoins / sellPrice), min, max)。
func (s *TribeService) tribeOrderQty(sellPrice int64) int {
	r := s.cfg.TribeOrders.Requirement
	if sellPrice <= 0 || r.QuantityRoundTo <= 0 || len(r.QuantityClamp) != 2 {
		return 0
	}
	step := float64(r.QuantityRoundTo)
	qty := int64(math.Round(float64(r.TargetValueCoins)/float64(sellPrice)/step) * step)
	if qty < r.QuantityClamp[0] {
		qty = r.QuantityClamp[0]
	}
	if qty > r.QuantityClamp[1] {
		qty = r.QuantityClamp[1]
	}
	return int(qty)
}

// buildOrders 生成某周的订单（确定性，便于按周幂等）。
// 作物：hash(tribe_id, week_start_at, slot) 从按售价前 3 的已解锁作物中选 1；
// 数量与奖励按 0.2.1 公式封盘，一单一种作物。
func (s *TribeService) buildOrders(ctx context.Context, t *domain.Tribe, weekStart time.Time, perWeek int) []domain.TribeOrder {
	pool := s.tribeOrderCropPool(ctx, t.ID)
	if len(pool) == 0 {
		return nil
	}
	out := make([]domain.TribeOrder, 0, perWeek)
	nowMs := s.nowMs()
	for slot := 0; slot < perWeek; slot++ {
		seed := fmt.Sprintf("%d|%d|%d", t.ID, weekStart.UnixMilli(), slot)
		crop := pool[hashPick(seed, len(pool))]
		qty := s.tribeOrderQty(crop.SellPrice)
		if qty <= 0 {
			continue
		}
		draft, err := s.catalog.BuildOrder(crop.ID, qty, s.cfg.TribeOrders.RewardRateVsPrice, s.cfg.TribeOrders.XPRateVsBase)
		if err != nil {
			continue
		}
		reqs := make([]domain.TribeOrderRequirement, 0, len(draft.Requirements))
		for _, r := range draft.Requirements {
			reqs = append(reqs, domain.TribeOrderRequirement{ItemID: r.ItemID, Name: s.catalog.ItemName(r.ItemID), Qty: r.Qty})
		}
		out = append(out, domain.TribeOrder{
			ID: fmt.Sprintf("tord_%d_%d_%d", t.ID, weekStart.Unix(), slot), TribeID: t.ID,
			WeekStartAt: weekStart.UnixMilli(), SlotIndex: slot, Status: "open",
			Requirements: reqs, RewardCoins: draft.RewardCoins, RewardXP: draft.RewardExp,
			CreatedAt: nowMs,
		})
	}
	return out
}

// Orders 返回本周订单（按周幂等生成）。
func (s *TribeService) Orders(ctx context.Context, accountID string) (*TribeOrdersView, error) {
	_, t, _, err := s.requireMember(ctx, accountID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	weekStart := s.WeekStart(now)
	lv := s.level(t.Level)
	orders := s.buildOrders(ctx, t, weekStart, lv.TribeOrdersPerWeek)
	if err := s.store.EnsureTribeOrders(ctx, orders); err != nil {
		return nil, mapStoreErr(err)
	}
	list, err := s.store.ListTribeOrders(ctx, t.ID, weekStart.UnixMilli())
	if err != nil {
		return nil, mapStoreErr(err)
	}
	out := &TribeOrdersView{
		WeekStartAt: weekStart.UnixMilli(), RefreshWeekday: s.cfg.TribeOrders.RefreshWeekday,
		RefreshHour: s.cfg.TribeOrders.RefreshHour, PerWeek: lv.TribeOrdersPerWeek,
		MinContributors: s.cfg.TribeOrders.MinContributors, MaxSharePerMember: s.cfg.TribeOrders.MaxSharePerMember,
		SlotExempt:    s.cfg.TribeOrders.SlotExempt,
		NextRefreshAt: weekStart.AddDate(0, 0, 7).UnixMilli(),
		Orders:        make([]TribeOrderView, 0, len(list)),
	}
	members, _ := s.store.ListTribeMembers(ctx, t.ID)
	nameOf := make(map[string]string, len(members))
	for _, m := range members {
		nameOf[m.AccountID] = m.Name
	}
	for i := range list {
		out.Orders = append(out.Orders, s.orderView(&list[i], accountID, nameOf))
	}
	return out, nil
}

func (s *TribeService) orderView(o *domain.TribeOrder, accountID string, nameOf map[string]string) TribeOrderView {
	var required, delivered int64
	reqs := make([]TribeOrderItemView, 0, len(o.Requirements))
	for _, r := range o.Requirements {
		required += r.Qty
		delivered += r.Delivered
		rem := r.Qty - r.Delivered
		if rem < 0 {
			rem = 0
		}
		reqs = append(reqs, TribeOrderItemView{ItemID: r.ItemID, Name: s.catalog.ItemName(r.ItemID), Qty: r.Qty, Delivered: r.Delivered, Remaining: rem})
	}
	pct := 0
	if required > 0 {
		pct = int(float64(delivered) / float64(required) * 100)
	}
	v := TribeOrderView{
		ID: o.ID, WeekStartAt: o.WeekStartAt, SlotIndex: o.SlotIndex, Status: o.Status,
		Requirements:    reqs,
		Progress:        TribeOrderProgress{DeliveredQty: delivered, RequiredQty: required, Percent: pct, Complete: required > 0 && delivered >= required},
		MinContributors: s.cfg.TribeOrders.MinContributors,
		RewardPreview:   TribeOrderRewardPreview{TotalCoins: o.RewardCoins, TotalXP: o.RewardXP, TPOnSettlement: s.cfg.TribeOrders.ContributionPoints},
		SettledAt:       o.SettledAt, Allocations: []domain.TribeOrderSettlement{},
	}
	for _, d := range o.Deliveries {
		ratio := 0.0
		if required > 0 {
			ratio = math.Round(float64(d.DeliveredQty)/float64(required)*10000) / 10000
		}
		if float64(d.DeliveredQty) >= s.cfg.TribeOrders.MinShareForContributor*float64(required)-1e-9 {
			v.Contributors = append(v.Contributors, TribeContributorView{
				AccountID: d.AccountID, Name: nameOf[d.AccountID], DeliveredQty: d.DeliveredQty, Ratio: ratio,
			})
		}
		if d.AccountID == accountID {
			v.Me = TribeOrderMe{AccountID: d.AccountID, Contributed: d.DeliveredQty > 0, DeliveredQty: d.DeliveredQty, Share: ratio}
		}
	}
	// 已结算订单的分配明细由交付记录 + 订单奖励复算，读取接口也保持一致。
	if o.Status == "settled" {
		for _, d := range o.Deliveries {
			if float64(d.DeliveredQty) < s.cfg.TribeOrders.MinShareForContributor*float64(required)-1e-9 {
				continue
			}
			ratio := 0.0
			if required > 0 {
				ratio = float64(d.DeliveredQty) / float64(required)
			}
			v.Allocations = append(v.Allocations, domain.TribeOrderSettlement{
				AccountID: d.AccountID, Name: nameOf[d.AccountID], DeliveredQty: d.DeliveredQty,
				Ratio:       math.Round(ratio*10000) / 10000,
				RewardCoins: int64(math.Floor(float64(o.RewardCoins) * ratio)),
				RewardXP:    int64(math.Floor(float64(o.RewardXP) * ratio)),
			})
		}
		sort.Slice(v.Allocations, func(i, j int) bool { return v.Allocations[i].AccountID < v.Allocations[j].AccountID })
	}
	v.ContributorCount = len(v.Contributors)
	v.CanDeliver = o.Status == "open" && !v.Progress.Complete
	if v.Progress.Complete && v.ContributorCount < s.cfg.TribeOrders.MinContributors {
		v.SettlementBlockReason = "min_contributors"
		v.CanDeliver = false
	}
	return v
}

// Deliver 交付部落订单。
func (s *TribeService) Deliver(ctx context.Context, accountID, orderID string, items []domain.ItemQty) (*TribeDeliverResult, error) {
	_, t, _, err := s.requireMember(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, InvalidParam("交付物品不能为空")
	}
	o, err := s.store.GetTribeOrder(ctx, orderID)
	if err != nil || o.TribeID != t.ID {
		return nil, TribeError(protocol.CodeNotFound, "订单不存在")
	}
	if o.Status != "open" {
		return nil, TribeError(protocol.CodeTribeOrderStateLocked, "订单已结算或已作废，不可再交付")
	}
	req := domain.TribeDeliverRequest{
		OrderID: orderID, AccountID: accountID, Items: items,
		MinShare: s.cfg.TribeOrders.MinShareForContributor, MaxShare: s.cfg.TribeOrders.MaxSharePerMember,
		MinContrib: s.cfg.TribeOrders.MinContributors, TPPerOrder: s.cfg.TribeOrders.ContributionPoints,
		NowMs: s.nowMs(),
	}
	updated, settlements, err := s.store.DeliverTribeOrder(ctx, req)
	if err != nil {
		var belowMin *store.TribeDeliverBelowMinError
		var overRemain *store.TribeDeliverOverRemainingError
		switch {
		case errors.As(err, &belowMin):
			return nil, TribeErrorData(protocol.CodeTribeOrderBelowMin,
				map[string]any{"min_delivery": belowMin.MinDelivery},
				"单次交付量低于下限（至少 %d 个）", belowMin.MinDelivery)
		case errors.As(err, &overRemain):
			return nil, TribeErrorData(protocol.CodeTribeOrderOverRemain,
				map[string]any{"item_id": overRemain.ItemID, "remaining": overRemain.Remaining},
				"交付量超过剩余需求（剩余 %d 个）", overRemain.Remaining)
		case errors.Is(err, store.ErrTribeDeliverInvalid):
			return nil, InvalidParam("交付物品或数量不合法")
		case errors.Is(err, store.ErrTribeShareLimit):
			return nil, TribeError(protocol.CodeTribeShareLimit, "超过个人交付上限（%d%%），或交付后贡献人数不足 %d 人",
				int(s.cfg.TribeOrders.MaxSharePerMember*100), s.cfg.TribeOrders.MinContributors)
		case errors.Is(err, store.ErrTribeItemMissing):
			return nil, TribeError(protocol.CodeInsufficient, "交付物品不足")
		case errors.Is(err, store.ErrConflict):
			return nil, TribeError(protocol.CodeTribeOrderStateLocked, "订单已结算或已作废，不可再交付")
		default:
			return nil, mapStoreErr(err)
		}
	}
	// 结算后按 TP 校正等级（权益立即生效）。
	if len(settlements) > 0 {
		if fresh, err := s.store.GetTribe(ctx, t.ID); err == nil {
			lv := s.cfg.LevelFor(fresh.ContributionPoints)
			if lv.Level != fresh.Level {
				fresh.Level = lv.Level
				fresh.UpdatedAt = s.nowMs()
				_ = s.store.SaveTribe(ctx, fresh)
			}
		}
	}
	members, _ := s.store.ListTribeMembers(ctx, t.ID)
	nameOf := make(map[string]string, len(members))
	for _, m := range members {
		nameOf[m.AccountID] = m.Name
	}
	for i := range settlements {
		settlements[i].Name = nameOf[settlements[i].AccountID]
	}
	v := s.orderView(updated, accountID, nameOf)
	v.Allocations = settlements
	msg := "交付成功"
	if len(settlements) > 0 {
		for _, a := range settlements {
			if a.AccountID == accountID {
				msg = fmt.Sprintf("部落订单已结算：+%d 金币，+%d 经验", a.RewardCoins, a.RewardXP)
			}
		}
	}
	return &TribeDeliverResult{Order: v, Allocations: settlements, Message: msg}, nil
}

// ---------- 仓库 ----------

func (s *TribeService) warehouseCapacity(t *domain.Tribe) (int64, bool) {
	lv := s.level(t.Level)
	if t.Level < s.cfg.Warehouse.UnlockTribeLevel || lv.WarehouseSlots <= 0 {
		return 0, false
	}
	return lv.WarehouseSlots, true
}

// Warehouse 仓库概览。
func (s *TribeService) Warehouse(ctx context.Context, accountID string) (*TribeWarehouseView, error) {
	acct, t, _, err := s.requireMember(ctx, accountID)
	if err != nil {
		return nil, err
	}
	cap, unlocked := s.warehouseCapacity(t)
	items, used, err := s.store.TribeWarehouse(ctx, t.ID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	out := &TribeWarehouseView{
		TribeID: fmt.Sprintf("tribe_%d", t.ID), TribeLevel: t.Level,
		UnlockTribeLevel: s.cfg.Warehouse.UnlockTribeLevel, Unlocked: unlocked,
		Capacity: cap, Used: used, Items: make([]TribeWarehouseItemView, 0, len(items)),
		MyInventory: toInventoryView(acct, s.catalog), LogRetentionSeconds: s.cfg.Warehouse.LogRetentionSeconds,
	}
	for _, it := range items {
		out.Items = append(out.Items, TribeWarehouseItemView{ItemID: it.ItemID, Name: s.catalog.ItemName(it.ItemID), Qty: it.Qty})
	}
	return out, nil
}

func (s *TribeService) checkItem(itemID string) error {
	if _, ok := s.catalog.CropByProduct(itemID); !ok {
		return TribeError(protocol.CodeTribeItemForbidden, "该物品不能存入部落仓库")
	}
	for _, f := range s.cfg.Warehouse.ForbiddenItems {
		if f == itemID {
			return TribeError(protocol.CodeTribeItemForbidden, "该物品不能存入部落仓库")
		}
	}
	return nil
}

// Deposit 存入仓库。
func (s *TribeService) Deposit(ctx context.Context, accountID, itemID string, qty int64) (*TribeWarehouseResultView, error) {
	return s.warehouseOp(ctx, accountID, "deposit", itemID, qty)
}

// Withdraw 取出仓库。
func (s *TribeService) Withdraw(ctx context.Context, accountID, itemID string, qty int64) (*TribeWarehouseResultView, error) {
	return s.warehouseOp(ctx, accountID, "withdraw", itemID, qty)
}

// TribeWarehouseResultView 存取结果。
type TribeWarehouseResultView struct {
	Action            string `json:"action"`
	ItemID            string `json:"item_id"`
	Name              string `json:"name"`
	Qty               int64  `json:"qty"`
	WarehouseUsed     int64  `json:"warehouse_used"`
	WarehouseCapacity int64  `json:"warehouse_capacity"`
	WarehouseItemQty  int64  `json:"warehouse_item_qty"`
	MyItemQty         int64  `json:"my_item_qty"`
}

func (s *TribeService) warehouseOp(ctx context.Context, accountID, action, itemID string, qty int64) (*TribeWarehouseResultView, error) {
	_, t, m, err := s.requireMember(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if qty <= 0 {
		return nil, TribeError(protocol.CodeTribeWarehouseQtyBad, "存取数量无效")
	}
	if err := s.checkItem(itemID); err != nil {
		return nil, err
	}
	cap, unlocked := s.warehouseCapacity(t)
	if !unlocked {
		return nil, TribeError(protocol.CodeTribeWarehouseLocked, "部落达到 %d 级后开放仓库", s.cfg.Warehouse.UnlockTribeLevel)
	}
	res, err := s.store.TribeWarehouseOp(ctx, t.ID, accountID, m.Name, action, itemID, qty, cap, idgen.New("wlog"), s.nowMs())
	if err != nil {
		switch {
		case errors.Is(err, store.ErrTribeCapacity):
			return nil, TribeError(protocol.CodeTribeWarehouseFull, "部落仓库容量不足")
		case errors.Is(err, store.ErrTribeForbiddenItem):
			return nil, TribeError(protocol.CodeTribeItemForbidden, "该物品不能存入部落仓库")
		case errors.Is(err, store.ErrTribeItemMissing):
			if action == "deposit" {
				return nil, Insufficient("背包中该物品不足")
			}
			return nil, TribeError(protocol.CodeTribeWarehouseShort, "仓库中该物品不足")
		default:
			return nil, mapStoreErr(err)
		}
	}
	return &TribeWarehouseResultView{
		Action: res.Action, ItemID: res.ItemID, Name: s.catalog.ItemName(res.ItemID), Qty: res.Qty,
		WarehouseUsed: res.WarehouseUsed, WarehouseCapacity: res.WarehouseCapacity,
		WarehouseItemQty: res.WarehouseItemQty, MyItemQty: res.MyItemQty,
	}, nil
}

// Logs 仓库存取日志。
func (s *TribeService) Logs(ctx context.Context, accountID string, limit int, beforeID string) (*TribeWarehouseLogsView, error) {
	_, t, _, err := s.requireMember(ctx, accountID)
	if err != nil {
		return nil, err
	}
	list, err := s.store.TribeWarehouseLogs(ctx, t.ID, limit, beforeID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	cutoff := s.nowMs() - s.cfg.Warehouse.LogRetentionSeconds*1000
	out := &TribeWarehouseLogsView{Items: make([]TribeWarehouseLogView, 0, len(list))}
	for _, l := range list {
		if l.CreatedAt < cutoff {
			continue
		}
		out.Items = append(out.Items, TribeWarehouseLogView{
			ID: l.ID, Action: l.Action, AccountID: l.AccountID, MemberName: l.MemberName,
			ItemID: l.ItemID, ItemName: s.catalog.ItemName(l.ItemID), Qty: l.Qty,
			BalanceAfter: l.BalanceAfter, CreatedAt: l.CreatedAt,
		})
	}
	return out, nil
}
