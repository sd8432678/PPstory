// Package stage2 加载阶段 2（部落互助）独立配置。
// 与 mvp_config.json 完全分离：本包只读 stage2_config.json，不覆盖阶段 1 任何字段。
package stage2

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// SupportedVersion 阶段 2 服务端对齐的配置版本。
const SupportedVersion = "0.2.2"

// Config 阶段 2 配置（仅加载 A 批实际使用的字段，未知字段直接报错）。
type Config struct {
	Version      string       `json:"version"`
	Description  string       `json:"description"`
	TimeUnit     string       `json:"timeUnit"`
	CurrencyUnit string       `json:"currencyUnit"`
	Unlock       Unlock       `json:"unlock"`
	Tribe        Tribe        `json:"tribe"`
	Contribution Contribution `json:"contribution"`
	Aid          Aid          `json:"aid"`
	TribeOrders  TribeOrders  `json:"tribeOrders"`
	Warehouse    Warehouse    `json:"warehouse"`
	Integration  Integration  `json:"integration"`
	// Pending 策划待确认项，仅存档展示，服务端不使用。
	Pending []string `json:"pending"`
}

// Integration 与阶段 1 玩法的联动开关（B 批消费）。
type Integration struct {
	Steal struct {
		SameTribeStealable        bool   `json:"sameTribeStealable"`
		NeighborsExcludeSameTribe bool   `json:"neighborsExcludeSameTribe"`
		Note                      string `json:"note"`
	} `json:"steal"`
	Plots struct {
		AidScope                string `json:"aidScope"`
		MaxPlotsPerTargetPerDay int    `json:"maxPlotsPerTargetPerDay"`
	} `json:"plots"`
	// Orders/Level/Stage3 为后续批次预留，结构未冻结，原样接收不解析。
	Orders json.RawMessage `json:"orders"`
	Level  json.RawMessage `json:"level"`
	Stage3 json.RawMessage `json:"stage3"`
}

// Unlock 部落创建/加入门槛与冷却。
type Unlock struct {
	CreateMinLevel          int    `json:"createMinLevel"`
	CreateCostCoins         int64  `json:"createCostCoins"`
	JoinMinLevel            int    `json:"joinMinLevel"`
	JoinCostCoins           int64  `json:"joinCostCoins"`
	MinMembersToActivate    int    `json:"minMembersToActivate"`
	MaxMembers              int    `json:"maxMembers"`
	LeaveCooldownSeconds    int64  `json:"leaveCooldownSeconds"`
	DissolveCooldownSeconds int64  `json:"dissolveCooldownSeconds"`
	Note                    string `json:"note"`
}

// Tribe 部落基础规则。
type Tribe struct {
	Levels   []Level  `json:"levels"`
	NameRule NameRule `json:"nameRule"`
}

// Level 部落等级权益。
type Level struct {
	Level              int   `json:"level"`
	ContributionPoints int64 `json:"contributionPoints"`
	HarvestAidPerDay   int   `json:"harvestAidPerDay"`
	WaterAidPerDay     int   `json:"waterAidPerDay"`
	GuardAidPerDay     int   `json:"guardAidPerDay"`
	WarehouseSlots     int64 `json:"warehouseSlots"`
	TribeOrdersPerWeek int   `json:"tribeOrdersPerWeek"`
}

// NameRule 名称与标签规则。
type NameRule struct {
	MinLength int    `json:"minLength"`
	MaxLength int    `json:"maxLength"`
	Unique    bool   `json:"unique"`
	TagLength int    `json:"tagLength"`
	TagUnique bool   `json:"tagUnique"`
	Note      string `json:"note"`
}

// Contribution TP 来源。
type Contribution struct {
	Sources struct {
		HarvestAid            int64 `json:"harvestAid"`
		WaterAid              int64 `json:"waterAid"`
		GuardAid              int64 `json:"guardAid"`
		TribeOrderComplete    int64 `json:"tribeOrderComplete"`
		MemberDailyFirstLogin int64 `json:"memberDailyFirstLogin"`
	} `json:"sources"`
	Formula string `json:"formula"`
	Note    string `json:"note"`
}

// Aid 互助规则（A 批只用 XP 上限与各玩法 XP，结算留到 B 批）。
type Aid struct {
	Harvest struct {
		TargetState           string  `json:"targetState"`
		PlotsPerAction        int     `json:"plotsPerAction"`
		HelperRewardRate      float64 `json:"helperRewardRate"`
		HelperRewardMinQty    int64   `json:"helperRewardMinQty"`
		OwnerLossRate         float64 `json:"ownerLossRate"`
		XP                    int     `json:"xp"`
		SingleCooldownSeconds int64   `json:"singleCooldownSeconds"`
		Note                  string  `json:"note"`
	} `json:"harvest"`
	Water struct {
		TargetState           string  `json:"targetState"`
		TimeReductionRate     float64 `json:"timeReductionRate"`
		Stackable             bool    `json:"stackable"`
		OncePerPlotPerDay     bool    `json:"oncePerPlotPerDay"`
		XP                    int     `json:"xp"`
		SingleCooldownSeconds int64   `json:"singleCooldownSeconds"`
		Note                  string  `json:"note"`
	} `json:"water"`
	Guard struct {
		DurationSeconds  int64   `json:"durationSeconds"`
		XP               int     `json:"xp"`
		Stackable        bool    `json:"stackable"`
		Note             string  `json:"note"`
		StealBlockChance float64 `json:"stealBlockChance"`
		OnBlocked        string  `json:"onBlocked"`
	} `json:"guard"`
	DailyXPCap int    `json:"dailyXpCap"`
	Note       string `json:"note"`
}

// TribeOrders 部落周订单规则。
type TribeOrders struct {
	RefreshWeekday         int              `json:"refreshWeekday"`
	RefreshHour            int              `json:"refreshHour"`
	PerWeek                int              `json:"perWeek"`
	MinContributors        int              `json:"minContributors"`
	ContributionPoints     int64            `json:"contributionPoints"`
	SlotExempt             bool             `json:"slotExempt"`
	MinShareForContributor float64          `json:"minShareForContributor"`
	MaxSharePerMember      float64          `json:"maxSharePerMember"`
	WeekKey                string           `json:"weekKey"`
	DistributeBy           string           `json:"distributeBy"`
	ShareRule              string           `json:"shareRule"`
	Note                   string           `json:"note"`
	RewardRateVsPrice      float64          `json:"rewardRateVsPrice"`
	XPRateVsBase           float64          `json:"xpRateVsBase"`
	Requirement            OrderRequirement `json:"requirement"`
}

// OrderRequirement 0.2.1 定稿的订单需求生成规则。
type OrderRequirement struct {
	Mode               string   `json:"mode"`
	HashInput          []string `json:"hashInput"`
	CropPool           string   `json:"cropPool"`
	TargetValueCoins   int64    `json:"targetValueCoins"`
	QuantityRoundTo    int64    `json:"quantityRoundTo"`
	QuantityClamp      []int64  `json:"quantityClamp"`
	QuantityFormula    string   `json:"quantityFormula"`
	RewardFormula      string   `json:"rewardFormula"`
	XPFormula          string   `json:"xpFormula"`
	SingleItemPerOrder bool     `json:"singleItemPerOrder"`
	RefundRule         string   `json:"refundRule"`
	Note               string   `json:"note"`
}

// validate 校验 0.2.1 订单需求生成规则。
func (r OrderRequirement) validate() error {
	if r.Mode != "deterministic_hash" {
		return fmt.Errorf("stage2.tribeOrders.requirement.mode 目前仅支持 deterministic_hash，实际 %q", r.Mode)
	}
	want := []string{"tribe_id", "week_start_at", "slot"}
	if len(r.HashInput) != len(want) {
		return fmt.Errorf("stage2.tribeOrders.requirement.hashInput 必须是 %v", want)
	}
	for i := range want {
		if r.HashInput[i] != want[i] {
			return fmt.Errorf("stage2.tribeOrders.requirement.hashInput 必须是 %v，实际 %v", want, r.HashInput)
		}
	}
	if r.CropPool != "top3_by_price_among_unlocked" {
		return fmt.Errorf("stage2.tribeOrders.requirement.cropPool 目前仅支持 top3_by_price_among_unlocked，实际 %q", r.CropPool)
	}
	if r.TargetValueCoins <= 0 {
		return fmt.Errorf("stage2.tribeOrders.requirement.targetValueCoins 必须大于 0")
	}
	if r.QuantityRoundTo <= 0 {
		return fmt.Errorf("stage2.tribeOrders.requirement.quantityRoundTo 必须大于 0")
	}
	if len(r.QuantityClamp) != 2 || r.QuantityClamp[0] <= 0 || r.QuantityClamp[0] > r.QuantityClamp[1] {
		return fmt.Errorf("stage2.tribeOrders.requirement.quantityClamp 必须是 [min,max] 且 min>0、min<=max")
	}
	if !r.SingleItemPerOrder {
		return fmt.Errorf("stage2.tribeOrders.requirement.singleItemPerOrder 必须为 true")
	}
	if r.RefundRule != "refund_each_item_in_items_array" {
		return fmt.Errorf("stage2.tribeOrders.requirement.refundRule 目前仅支持 refund_each_item_in_items_array，实际 %q", r.RefundRule)
	}
	return nil
}

// Warehouse 部落仓库规则。
type Warehouse struct {
	UnlockTribeLevel    int      `json:"unlockTribeLevel"`
	SlotsPerTribeLevel  int64    `json:"slotsPerTribeLevel"`
	AccessRule          string   `json:"accessRule"`
	LogRetentionSeconds int64    `json:"logRetentionSeconds"`
	ForbiddenItems      []string `json:"forbiddenItems"`
	Note                string   `json:"note"`
}

// Load 读取并校验配置；错误信息带具体键名，启动阶段直接失败。
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取阶段 2 配置失败(%s): %w", path, err)
	}
	cfg := &Config{}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(cfg); err != nil {
		return nil, fmt.Errorf("解析阶段 2 配置失败(%s): %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate 校验必填项与取值。
func (c *Config) Validate() error {
	if c.Version != SupportedVersion {
		return fmt.Errorf("stage2.version 不匹配：需要 %s，实际 %q", SupportedVersion, c.Version)
	}
	if c.Unlock.CreateMinLevel <= 0 {
		return fmt.Errorf("stage2.unlock.createMinLevel 必须大于 0")
	}
	if c.Unlock.CreateCostCoins < 0 {
		return fmt.Errorf("stage2.unlock.createCostCoins 不能为负")
	}
	if c.Unlock.JoinMinLevel <= 0 {
		return fmt.Errorf("stage2.unlock.joinMinLevel 必须大于 0")
	}
	if c.Unlock.MaxMembers < 2 {
		return fmt.Errorf("stage2.unlock.maxMembers 至少为 2")
	}
	if c.Unlock.MinMembersToActivate < 1 || c.Unlock.MinMembersToActivate > c.Unlock.MaxMembers {
		return fmt.Errorf("stage2.unlock.minMembersToActivate 必须在 [1, maxMembers] 区间")
	}
	if c.Unlock.LeaveCooldownSeconds < 0 || c.Unlock.DissolveCooldownSeconds < 0 {
		return fmt.Errorf("stage2.unlock.leaveCooldownSeconds/dissolveCooldownSeconds 不能为负")
	}
	if len(c.Tribe.Levels) == 0 {
		return fmt.Errorf("stage2.tribe.levels 不能为空")
	}
	last := int64(-1)
	for i, lv := range c.Tribe.Levels {
		if lv.Level != i+1 {
			return fmt.Errorf("stage2.tribe.levels[%d].level 必须连续从 1 开始，实际 %d", i, lv.Level)
		}
		if lv.ContributionPoints < last {
			return fmt.Errorf("stage2.tribe.levels[%d].contributionPoints 必须单调递增", i)
		}
		last = lv.ContributionPoints
		if lv.WarehouseSlots < 0 {
			return fmt.Errorf("stage2.tribe.levels[%d].warehouseSlots 不能为负", i)
		}
		if lv.TribeOrdersPerWeek < 0 {
			return fmt.Errorf("stage2.tribe.levels[%d].tribeOrdersPerWeek 不能为负", i)
		}
	}
	if c.Tribe.NameRule.MinLength < 1 || c.Tribe.NameRule.MaxLength < c.Tribe.NameRule.MinLength {
		return fmt.Errorf("stage2.tribe.nameRule 长度区间非法")
	}
	if c.Tribe.NameRule.TagLength <= 0 {
		return fmt.Errorf("stage2.tribe.nameRule.tagLength 必须大于 0")
	}
	if c.Aid.DailyXPCap < 0 {
		return fmt.Errorf("stage2.aid.dailyXpCap 不能为负")
	}
	if c.Aid.Harvest.HelperRewardRate < 0 {
		return fmt.Errorf("stage2.aid.harvest.helperRewardRate 不能为负")
	}
	if c.Aid.Harvest.HelperRewardMinQty < 1 {
		return fmt.Errorf("stage2.aid.harvest.helperRewardMinQty 必须大于等于 1")
	}
	if c.TribeOrders.PerWeek <= 0 {
		return fmt.Errorf("stage2.tribeOrders.perWeek 必须大于 0")
	}
	if c.TribeOrders.MinContributors < 2 {
		return fmt.Errorf("stage2.tribeOrders.minContributors 至少为 2")
	}
	if c.TribeOrders.MinShareForContributor <= 0 || c.TribeOrders.MaxSharePerMember <= 0 {
		return fmt.Errorf("stage2.tribeOrders.minShareForContributor/maxSharePerMember 必须大于 0")
	}
	if c.TribeOrders.MaxSharePerMember > 1 {
		return fmt.Errorf("stage2.tribeOrders.maxSharePerMember 不能大于 1")
	}
	if c.TribeOrders.RewardRateVsPrice <= 0 || c.TribeOrders.XPRateVsBase <= 0 {
		return fmt.Errorf("stage2.tribeOrders.rewardRateVsPrice/xpRateVsBase 必须大于 0")
	}
	if c.TribeOrders.WeekKey != "week_start_at" {
		return fmt.Errorf("stage2.tribeOrders.weekKey 目前仅支持 week_start_at，实际 %q", c.TribeOrders.WeekKey)
	}
	if err := c.TribeOrders.Requirement.validate(); err != nil {
		return err
	}
	if c.Warehouse.UnlockTribeLevel <= 0 {
		return fmt.Errorf("stage2.warehouse.unlockTribeLevel 必须大于 0")
	}
	if c.Warehouse.SlotsPerTribeLevel < 0 {
		return fmt.Errorf("stage2.warehouse.slotsPerTribeLevel 不能为负")
	}
	return nil
}

// LevelFor 返回 TP 对应的部落等级。
func (c *Config) LevelFor(tp int64) Level {
	cur := c.Tribe.Levels[0]
	for _, lv := range c.Tribe.Levels {
		if tp >= lv.ContributionPoints {
			cur = lv
		}
	}
	return cur
}

// MaxLevel 返回最高等级配置。
func (c *Config) MaxLevel() Level {
	return c.Tribe.Levels[len(c.Tribe.Levels)-1]
}
