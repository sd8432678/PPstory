// Package config 负责加载与校验服务端配置。配置使用 JSON，支持环境变量覆盖关键项。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/stage3"
)

// Config 顶层配置。
type Config struct {
	HTTP    HTTP    `json:"http"`
	Storage Storage `json:"storage"`
	Redis   Redis   `json:"redis"`
	Orders  Orders  `json:"orders"`
	Social  Social  `json:"social"`
	Theft   Theft   `json:"theft"`
	Game    Game    `json:"game"`
	Stage2  Stage2  `json:"stage2"`
	// GrowthEvents 阶段 3 生长事件配置。省略时使用 0.6.0 默认值；定义放 internal/stage3，
	// 供 service 直接引用而不依赖 config 包。
	GrowthEvents *stage3.GrowthEvents `json:"growthEvents"`
}

// Stage2 阶段 2 独立配置文件位置。config_path 为空表示不启用阶段 2 接口。
// 阶段 2 配置本身由 internal/stage2 单独严格解析，不与 mvp 配置合并。
type Stage2 struct {
	ConfigPath string `json:"config_path"`
}

// Theft 偷菜兜底配置：低 DAU 时用 NPC 农场保证玩家一进游戏就有可偷对象。
// NPC 是配置驱动的真实账号（真实地块、真实结算），只是不进新手保护、周期恢复作物。
type Theft struct {
	// DailyAttempts 攻方每日偷菜次数上限，按 04:00 游戏日重置。
	DailyAttempts int `json:"dailyAttempts"`
	// NPCRespawnSeconds 作物恢复周期，到期把配置里的地块重置为成熟满产。
	NPCRespawnSeconds int       `json:"npcRespawnSeconds"`
	NPCFarms          []NPCFarm `json:"npcFarms"`
}

// NPCFarm 一个 NPC 农场。key 固定，转成 device_id = "npc_<key>"，重启不会重复建号。
type NPCFarm struct {
	Key      string    `json:"key"`
	Nickname string    `json:"nickname"`
	Level    int       `json:"level"`
	Plots    []NPCPlot `json:"plots"`
}

// NPCPlot NPC 地块模板。index 从 0 开始，YieldTotal 是封盘产量（决定可偷几份）。
type NPCPlot struct {
	Index      int    `json:"index"`
	CropID     string `json:"cropId"`
	YieldTotal int    `json:"yieldTotal"`
}

// Orders 订单生命周期与生成配置（策划 0.5.2 定稿）。
// 刷新按 Asia/Shanghai 的绝对时刻（默认 0/6/12/18 点）补齐空槽；TTL 与刷新是两套独立计时。
type Orders struct {
	SlotCount              int                   `json:"slotCount"`
	RefreshMode            string                `json:"refreshMode"`
	RefreshAtHours         []int                 `json:"refreshAtHours"`
	RefreshTimezone        string                `json:"refreshTimezone"`
	RefillIntervalSeconds  int                   `json:"refillIntervalSeconds"`
	RefillIntervalUsage    string                `json:"refillIntervalUsage"`
	MissedRefreshPolicy    string                `json:"missedRefreshPolicy"`
	TTLSeconds             int                   `json:"ttlSeconds"`
	ExpiryWarningSeconds   int                   `json:"expiryWarningSeconds"`
	ExpireRule             string                `json:"expireRule"`
	CoinMultiplier         float64               `json:"coinMultiplier"`
	XPMultiplier           float64               `json:"xpMultiplier"`
	MaxOrdersPerCrop       int                   `json:"maxOrdersPerCrop"`
	QuantityMode           string                `json:"quantityMode"`
	PoolRule               string                `json:"poolRule"`
	QuantityGrowthPerLevel float64               `json:"quantityGrowthPerLevel"`
	BaseQuantity           []domain.OrderBaseQty `json:"baseQuantity"`
	FirstOrder             OrderFirst            `json:"firstOrder"`
}

// OrderFirst 新手首单：固定占 0 号槽位，不参与 TTL 与刷新替换，新手链第 N 步完成后移除。
type OrderFirst struct {
	CropID                      string `json:"cropId"`
	Qty                         int    `json:"qty"`
	RewardCoins                 int64  `json:"rewardCoins"`
	RewardXp                    int64  `json:"rewardXp"`
	FixedSlotIndex              int    `json:"fixedSlotIndex"`
	PersistentUntilTutorialStep int    `json:"persistentUntilTutorialStep"`
	Expires                     bool   `json:"expires"`
	ExemptFromRefresh           bool   `json:"exemptFromRefresh"`
}

// Social 社交玩法配置。
type Social struct {
	Neighbors Neighbors `json:"neighbors"`
}

// Neighbors 邻居推荐（策划 0.5.2 version 2）：四因子加权 + 硬过滤 + fallback 逐级放宽。
type Neighbors struct {
	Version                 int                `json:"version"`
	CandidateFilter         NeighborFilter     `json:"candidateFilter"`
	Weights                 NeighborWeights    `json:"weights"`
	ValueBasis              string             `json:"valueBasis"`
	ValueNormalizeCoins     float64            `json:"valueNormalizeCoins"`
	LevelGapNormalizeLevels float64            `json:"levelGapNormalizeLevels"`
	ActivityBasis           string             `json:"activityBasis"`
	ActivityScore           NeighborActivity   `json:"activityScore"`
	FreshBasis              string             `json:"freshBasis"`
	FreshWindowSeconds      int                `json:"freshWindowSeconds"`
	FreshScore              NeighborFresh      `json:"freshScore"`
	UnripeOnlyPenalty       float64            `json:"unripeOnlyPenalty"`
	ScoreFormula            string             `json:"scoreFormula"`
	TieBreaker              []string           `json:"tieBreaker"`
	ResultCount             int                `json:"resultCount"`
	ResetHour               int                `json:"resetHour"`
	ManualRefreshPerDay     int                `json:"manualRefreshPerDay"`
	FallbackTiers           []NeighborFallback `json:"fallbackTiers"`
}

// NeighborFilter 候选硬过滤。excludeSameTribe=false 时完全不查部落数据（阶段 1 无部落）。
type NeighborFilter struct {
	MinAccountAgeSeconds             int64 `json:"minAccountAgeSeconds"`
	LastLoginWithinSeconds           int64 `json:"lastLoginWithinSeconds"`
	ExcludeSameTribe                 bool  `json:"excludeSameTribe"`
	ExcludeSameTribeAppliesFromStage int   `json:"excludeSameTribeAppliesFromStage"`
	ExcludeDailyStolenMax            bool  `json:"excludeDailyStolenMax"`
	DailyStolenMax                   int   `json:"dailyStolenMax"`
	ExcludeTruce                     bool  `json:"excludeTruce"`
}

// NeighborWeights 四因子权重，合计为 1。
type NeighborWeights struct {
	Value    float64 `json:"value"`
	LevelGap float64 `json:"levelGap"`
	Activity float64 `json:"activity"`
	Fresh    float64 `json:"fresh"`
}

// NeighborActivity 活跃度分段（按 last_login_at 距今时长）。
type NeighborActivity struct {
	Within24h float64 `json:"within24h"`
	Within72h float64 `json:"within72h"`
	Within7d  float64 `json:"within7d"`
	Else      float64 `json:"else"`
}

// NeighborFresh 新鲜度分段（按我上次偷他的时间）。
type NeighborFresh struct {
	NotStolenIn7d float64 `json:"notStolenIn7d"`
	Else          float64 `json:"else"`
}

// NeighborFallback 候选不足时的逐级放宽。新手保护与休战账号任何一级都不放开。
type NeighborFallback struct {
	Tier  int    `json:"tier"`
	Relax string `json:"relax"`
}

// Redis 缓存配置。addr 为空时退回进程内缓存，仅限单实例开发。
type Redis struct {
	Addr           string `json:"addr"`
	Password       string `json:"password"`
	DB             int    `json:"db"`
	PoolSize       int    `json:"pool_size"`
	DialTimeoutSec int    `json:"dial_timeout_sec"`
	KeyPrefix      string `json:"key_prefix"`
	EventChannel   string `json:"event_channel"`
}

// HTTP 服务配置。
type HTTP struct {
	Addr                   string   `json:"addr"`
	ReadHeaderTimeoutSec   int      `json:"read_header_timeout_sec"`
	ReadTimeoutSec         int      `json:"read_timeout_sec"`
	WriteTimeoutSec        int      `json:"write_timeout_sec"`
	IdleTimeoutSec         int      `json:"idle_timeout_sec"`
	ShutdownTimeoutSec     int      `json:"shutdown_timeout_sec"`
	MaxBodyBytes           int64    `json:"max_body_bytes"`
	AllowedOrigins         []string `json:"allowed_origins"` // "*" 表示放开，仅限开发
	WebSocketPushQueueSize int      `json:"websocket_push_queue_size"`
}

// Storage 存储配置。MySQL 已确认，内存驱动仅用于本地联调与单测。
type Storage struct {
	Driver                string `json:"driver"` // memory | mysql
	MySQLDSN              string `json:"mysql_dsn"`
	MySQLMaxOpenConns     int    `json:"mysql_max_open_conns"`
	MySQLMaxIdleConns     int    `json:"mysql_max_idle_conns"`
	MySQLConnMaxLifetimeS int    `json:"mysql_conn_max_lifetime_sec"`
}

// Game 玩法与经济配置。作物定义放配置而非数据库，便于灰度调参。
type Game struct {
	InitialCoins         int64                  `json:"initial_coins"`
	InitialPlots         int                    `json:"initial_plots"`
	MaxPlots             int                    `json:"max_plots"`
	InitialInventory     []domain.ItemQty       `json:"initial_inventory"`
	StealCooldownSeconds int                    `json:"steal_cooldown_seconds"`
	StealPerVisit        int                    `json:"steal_per_visit"`
	Tutorial             Tutorial               `json:"tutorial"`
	SessionTTLHours      int                    `json:"session_ttl_hours"`
	PlotUnlocks          []domain.PlotUnlockDef `json:"plot_unlocks"`
	Levels               []domain.LevelDef      `json:"levels"`
	Crops                []domain.CropDef       `json:"crops"`
	Items                []domain.ItemDef       `json:"items"`
}

// Tutorial 新手引导配置。步骤顺序推进，每步完成即实发金币与 XP。
type Tutorial struct {
	Enabled bool `json:"enabled"`
	// StarterXP 创建账号时一次性写入的启动经验，不占 steps、不计入 steps 合计。
	StarterXP int64                 `json:"starter_xp"`
	Steps     []domain.QuestStepDef `json:"steps"`
}

// Load 读取配置文件并应用环境变量覆盖。
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}
	cfg := &Config{}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields() // 配置写错字段时尽早暴露
	if err := dec.Decode(cfg); err != nil {
		return nil, fmt.Errorf("解析配置文件失败: %w", err)
	}
	cfg.applyDefaults()
	cfg.applyEnv()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) applyDefaults() {
	if c.HTTP.Addr == "" {
		c.HTTP.Addr = ":8080"
	}
	if c.HTTP.ReadHeaderTimeoutSec <= 0 {
		c.HTTP.ReadHeaderTimeoutSec = 5
	}
	if c.HTTP.ReadTimeoutSec <= 0 {
		c.HTTP.ReadTimeoutSec = 10
	}
	if c.HTTP.WriteTimeoutSec <= 0 {
		c.HTTP.WriteTimeoutSec = 10
	}
	if c.HTTP.IdleTimeoutSec <= 0 {
		c.HTTP.IdleTimeoutSec = 60
	}
	if c.HTTP.ShutdownTimeoutSec <= 0 {
		c.HTTP.ShutdownTimeoutSec = 10
	}
	if c.HTTP.MaxBodyBytes <= 0 {
		c.HTTP.MaxBodyBytes = 1 << 20
	}
	if len(c.HTTP.AllowedOrigins) == 0 {
		c.HTTP.AllowedOrigins = []string{"*"}
	}
	if c.HTTP.WebSocketPushQueueSize <= 0 {
		c.HTTP.WebSocketPushQueueSize = 64
	}
	if c.Storage.Driver == "" {
		c.Storage.Driver = "memory"
	}
	if c.Storage.MySQLMaxOpenConns <= 0 {
		c.Storage.MySQLMaxOpenConns = 50
	}
	if c.Storage.MySQLMaxIdleConns <= 0 {
		c.Storage.MySQLMaxIdleConns = 10
	}
	if c.Storage.MySQLConnMaxLifetimeS <= 0 {
		c.Storage.MySQLConnMaxLifetimeS = 1800
	}
	if c.Redis.PoolSize <= 0 {
		c.Redis.PoolSize = 20
	}
	if c.Redis.DialTimeoutSec <= 0 {
		c.Redis.DialTimeoutSec = 3
	}
	if c.Redis.KeyPrefix == "" {
		c.Redis.KeyPrefix = "ppstory"
	}
	if c.Redis.EventChannel == "" {
		c.Redis.EventChannel = "ppstory:events"
	}
	if c.Game.InitialPlots <= 0 {
		c.Game.InitialPlots = 6
	}
	if c.Game.MaxPlots <= 0 {
		c.Game.MaxPlots = 9
	}
	if c.Game.MaxPlots < c.Game.InitialPlots {
		c.Game.MaxPlots = c.Game.InitialPlots
	}
	if c.Game.StealPerVisit <= 0 {
		c.Game.StealPerVisit = 1
	}
	if len(c.Game.PlotUnlocks) == 0 {
		c.Game.PlotUnlocks = defaultPlotUnlocks()
	}
	if len(c.Game.Levels) == 0 {
		c.Game.Levels = defaultLevels(c.Game.InitialPlots, c.Game.MaxPlots)
	}
	if c.Game.StealCooldownSeconds <= 0 {
		c.Game.StealCooldownSeconds = 5
	}
	if c.Theft.DailyAttempts <= 0 {
		c.Theft.DailyAttempts = 10
	}
	if c.Orders.SlotCount <= 0 {
		c.Orders.SlotCount = 3
	}
	if c.Orders.RefreshMode == "" {
		c.Orders.RefreshMode = "absolute_hour"
	}
	if len(c.Orders.RefreshAtHours) == 0 {
		c.Orders.RefreshAtHours = []int{0, 6, 12, 18}
	}
	if c.Orders.RefreshTimezone == "" {
		c.Orders.RefreshTimezone = "Asia/Shanghai"
	}
	if c.Orders.RefillIntervalSeconds <= 0 {
		c.Orders.RefillIntervalSeconds = 21600
	}
	if c.Orders.RefillIntervalUsage == "" {
		c.Orders.RefillIntervalUsage = "client_countdown_only"
	}
	if c.Orders.MissedRefreshPolicy == "" {
		c.Orders.MissedRefreshPolicy = "single_refill"
	}
	if c.Orders.TTLSeconds <= 0 {
		c.Orders.TTLSeconds = 86400
	}
	if c.Orders.ExpiryWarningSeconds <= 0 {
		c.Orders.ExpiryWarningSeconds = 10800
	}
	if c.Orders.CoinMultiplier <= 0 {
		c.Orders.CoinMultiplier = 1.6
	}
	if c.Orders.XPMultiplier <= 0 {
		c.Orders.XPMultiplier = 0.6
	}
	if c.Orders.MaxOrdersPerCrop <= 0 {
		c.Orders.MaxOrdersPerCrop = 1
	}
	if c.Orders.QuantityMode == "" {
		c.Orders.QuantityMode = "level_scaled"
	}
	if c.Orders.PoolRule == "" {
		c.Orders.PoolRule = "unlocked_crops_only"
	}
	if c.Orders.QuantityGrowthPerLevel <= 0 {
		c.Orders.QuantityGrowthPerLevel = 0.12
	}
	if c.Orders.FirstOrder.CropID == "" {
		c.Orders.FirstOrder = OrderFirst{
			CropID: "wheat", Qty: 12, RewardCoins: 58, RewardXp: 7,
			FixedSlotIndex: 0, PersistentUntilTutorialStep: 4,
			Expires: false, ExemptFromRefresh: true,
		}
	}
	if c.Social.Neighbors.Version <= 0 {
		c.Social.Neighbors.Version = 2
	}
	if c.Social.Neighbors.ResultCount <= 0 {
		c.Social.Neighbors.ResultCount = 20
	}
	if c.Social.Neighbors.ResetHour <= 0 {
		c.Social.Neighbors.ResetHour = 4
	}
	if c.Social.Neighbors.CandidateFilter.DailyStolenMax <= 0 {
		c.Social.Neighbors.CandidateFilter.DailyStolenMax = 3
	}
	if c.Theft.NPCRespawnSeconds <= 0 {
		c.Theft.NPCRespawnSeconds = 1800
	}
	if len(c.Game.Tutorial.Steps) == 0 {
		c.Game.Tutorial = defaultTutorial()
	}
	if c.Game.Tutorial.StarterXP <= 0 {
		c.Game.Tutorial.StarterXP = 60
	}
	if c.Game.SessionTTLHours <= 0 {
		c.Game.SessionTTLHours = 720
	}
	if c.GrowthEvents == nil {
		def := stage3.Default()
		c.GrowthEvents = &def
	}
}

func (c *Config) applyEnv() {
	if v := os.Getenv("PPSTORY_HTTP_ADDR"); v != "" {
		c.HTTP.Addr = v
	}
	if v := os.Getenv("PPSTORY_STORAGE_DRIVER"); v != "" {
		c.Storage.Driver = v
	}
	if v := os.Getenv("PPSTORY_MYSQL_DSN"); v != "" {
		c.Storage.MySQLDSN = v
	}
	if v := os.Getenv("PPSTORY_REDIS_ADDR"); v != "" {
		c.Redis.Addr = v
	}
	if v := os.Getenv("PPSTORY_REDIS_PASSWORD"); v != "" {
		c.Redis.Password = v
	}
	if v := os.Getenv("PPSTORY_REDIS_DB"); v != "" {
		if db, err := strconv.Atoi(v); err == nil {
			c.Redis.DB = db
		}
	}
	// 阶段 2 配置文件位置：允许部署机用环境变量覆盖，避免绑定 /etc 固定路径。
	if v := os.Getenv("PPSTORY_STAGE2_CONFIG"); v != "" {
		c.Stage2.ConfigPath = v
	}
}

// Validate 启动前校验，避免带着错误配置上线。
func (c *Config) Validate() error {
	if c.HTTP.Addr == "" {
		return errors.New("http.addr 不能为空")
	}
	switch c.Storage.Driver {
	case "memory":
	case "mysql":
		if c.Storage.MySQLDSN == "" {
			return errors.New("storage.driver=mysql 时 storage.mysql_dsn 不能为空")
		}
	default:
		return fmt.Errorf("不支持的 storage.driver: %s", c.Storage.Driver)
	}
	if err := c.validateOrders(); err != nil {
		return err
	}
	if err := c.validateNeighbors(); err != nil {
		return err
	}
	if err := c.validateTheft(); err != nil {
		return err
	}
	if c.GrowthEvents != nil {
		if err := c.GrowthEvents.Validate(); err != nil {
			return err
		}
	}
	if err := validateTutorial(c.Game.Tutorial, c.Game.Crops, c.Game.Levels); err != nil {
		return err
	}
	if len(c.Game.Crops) == 0 {
		return errors.New("game.crops 不能为空")
	}
	seenCrop := make(map[string]struct{}, len(c.Game.Crops))
	for _, crop := range c.Game.Crops {
		if crop.ID == "" {
			return errors.New("game.crops 存在空 id")
		}
		if _, ok := seenCrop[crop.ID]; ok {
			return fmt.Errorf("game.crops 存在重复 id: %s", crop.ID)
		}
		seenCrop[crop.ID] = struct{}{}
		if crop.GrowSeconds <= 0 {
			return fmt.Errorf("作物 %s 的 grow_seconds 必须大于 0", crop.ID)
		}
		if crop.YieldMin <= 0 || crop.YieldMax < crop.YieldMin {
			return fmt.Errorf("作物 %s 的产量区间非法", crop.ID)
		}
		if crop.SeedPrice <= 0 || crop.SellPrice <= 0 || crop.Exp <= 0 {
			return fmt.Errorf("作物 %s 的 seed_price/sell_price/exp 必须大于 0", crop.ID)
		}
		if crop.SeedItemID == "" || crop.YieldItemID == "" {
			return fmt.Errorf("作物 %s 缺少种子或产物 item_id", crop.ID)
		}
	}
	if c.Game.InitialPlots > c.Game.MaxPlots {
		return errors.New("game.initial_plots 不能大于 game.max_plots")
	}
	if err := validateLevels(c.Game.Levels, c.Game.InitialPlots, c.Game.MaxPlots); err != nil {
		return err
	}
	if err := validatePlotUnlocks(c.Game.PlotUnlocks, c.Game.Levels, c.Game.InitialPlots, c.Game.MaxPlots); err != nil {
		return err
	}
	for _, crop := range c.Game.Crops {
		if crop.UnlockLevel < 1 || crop.UnlockLevel > len(c.Game.Levels) {
			return fmt.Errorf("作物 %s 的 unlock_level 必须在 1..%d", crop.ID, len(c.Game.Levels))
		}
	}
	return nil
}

// validateOrders 校验订单口径。下单量公式与策划 baseQuantity 表必须在解锁等级与满级都对上，
// 避免配置漂移导致订单量突变。
func (c *Config) validateOrders() error {
	o := c.Orders
	if o.SlotCount <= 0 {
		return errors.New("orders.slotCount 必须大于 0")
	}
	if o.RefreshMode != "absolute_hour" {
		return fmt.Errorf("orders.refreshMode 目前仅支持 absolute_hour，实际 %s", o.RefreshMode)
	}
	if len(o.RefreshAtHours) == 0 {
		return errors.New("orders.refreshAtHours 不能为空")
	}
	for i, h := range o.RefreshAtHours {
		if h < 0 || h > 23 {
			return fmt.Errorf("orders.refreshAtHours 必须在 0..23，实际 %d", h)
		}
		if i > 0 && h <= o.RefreshAtHours[i-1] {
			return errors.New("orders.refreshAtHours 必须严格递增且不重复")
		}
	}
	if _, err := time.LoadLocation(o.RefreshTimezone); err != nil {
		return fmt.Errorf("orders.refreshTimezone 无法加载: %w", err)
	}
	if o.TTLSeconds <= 0 {
		return errors.New("orders.ttlSeconds 必须大于 0")
	}
	if o.ExpiryWarningSeconds <= 0 || o.ExpiryWarningSeconds >= o.TTLSeconds {
		return fmt.Errorf("orders.expiryWarningSeconds 必须在 (0, ttlSeconds) 区间内，实际 ttl=%d warning=%d",
			o.TTLSeconds, o.ExpiryWarningSeconds)
	}
	if o.RefillIntervalSeconds <= 0 {
		return errors.New("orders.refillIntervalSeconds 必须大于 0")
	}
	if o.CoinMultiplier <= 0 || o.XPMultiplier <= 0 {
		return errors.New("orders.coinMultiplier/xpMultiplier 必须大于 0")
	}
	if o.MaxOrdersPerCrop < 1 {
		return errors.New("orders.maxOrdersPerCrop 必须大于等于 1")
	}
	if o.QuantityMode != game.OrderQtyModeLevelScaled {
		return fmt.Errorf("orders.quantityMode 目前仅支持 %s，实际 %s", game.OrderQtyModeLevelScaled, o.QuantityMode)
	}
	if o.PoolRule != "unlocked_crops_only" {
		return fmt.Errorf("orders.poolRule 目前仅支持 unlocked_crops_only，实际 %s", o.PoolRule)
	}
	if o.QuantityGrowthPerLevel <= 0 {
		return errors.New("orders.quantityGrowthPerLevel 必须大于 0")
	}
	if len(o.BaseQuantity) == 0 {
		return errors.New("orders.baseQuantity 不能为空")
	}
	cropByID := make(map[string]domain.CropDef, len(c.Game.Crops))
	for _, crop := range c.Game.Crops {
		cropByID[crop.ID] = crop
	}
	seen := make(map[string]struct{}, len(o.BaseQuantity))
	maxLevel := len(c.Game.Levels)
	for _, base := range o.BaseQuantity {
		crop, ok := cropByID[base.CropID]
		if !ok {
			return fmt.Errorf("orders.baseQuantity 引用了不存在的作物: %s", base.CropID)
		}
		if _, dup := seen[base.CropID]; dup {
			return fmt.Errorf("orders.baseQuantity 作物重复: %s", base.CropID)
		}
		seen[base.CropID] = struct{}{}
		if base.Qty <= 0 || base.OrderQtyMin <= 0 || base.OrderQtyMax < base.OrderQtyMin {
			return fmt.Errorf("作物 %s 的 baseQuantity 数量区间非法", base.CropID)
		}
		if got := game.OrderQtyAt(base, crop.UnlockLevel, o.QuantityGrowthPerLevel); got != base.OrderQtyMin {
			return fmt.Errorf("作物 %s 在解锁等级 %d 的下单量应为 %d，按公式算得 %d",
				base.CropID, crop.UnlockLevel, base.OrderQtyMin, got)
		}
		if got := game.OrderQtyAt(base, maxLevel, o.QuantityGrowthPerLevel); got != base.OrderQtyMax {
			return fmt.Errorf("作物 %s 在满级 %d 的下单量应为 %d，按公式算得 %d",
				base.CropID, maxLevel, base.OrderQtyMax, got)
		}
	}
	for _, crop := range c.Game.Crops {
		if _, ok := seen[crop.ID]; !ok {
			return fmt.Errorf("作物 %s 缺少 orders.baseQuantity 配置", crop.ID)
		}
	}
	first := o.FirstOrder
	if first.CropID != "" {
		if _, ok := cropByID[first.CropID]; !ok {
			return fmt.Errorf("orders.firstOrder.cropId 不存在: %s", first.CropID)
		}
		if first.Qty <= 0 {
			return errors.New("orders.firstOrder.qty 必须大于 0")
		}
		if first.RewardCoins < 0 || first.RewardXp < 0 {
			return errors.New("orders.firstOrder 奖励不能为负")
		}
		if first.FixedSlotIndex < 0 || first.FixedSlotIndex >= o.SlotCount {
			return fmt.Errorf("orders.firstOrder.fixedSlotIndex 必须在 0..%d", o.SlotCount-1)
		}
		if first.PersistentUntilTutorialStep < 0 || first.PersistentUntilTutorialStep > len(c.Game.Tutorial.Steps) {
			return fmt.Errorf("orders.firstOrder.persistentUntilTutorialStep 必须在 0..%d", len(c.Game.Tutorial.Steps))
		}
	}
	return nil
}

// validateTheft 校验 NPC 农场模板。配置写错宁可启动失败，也不要在线上生成一个空农场。
func (c *Config) validateTheft() error {
	cropByID := make(map[string]domain.CropDef, len(c.Game.Crops))
	for _, crop := range c.Game.Crops {
		cropByID[crop.ID] = crop
	}
	seenKey := make(map[string]struct{}, len(c.Theft.NPCFarms))
	for _, farm := range c.Theft.NPCFarms {
		if farm.Key == "" {
			return errors.New("theft.npcFarms 存在空 key")
		}
		for _, r := range farm.Key {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
				return fmt.Errorf("theft.npcFarms.key 只允许小写字母/数字/下划线: %s", farm.Key)
			}
		}
		if _, dup := seenKey[farm.Key]; dup {
			return fmt.Errorf("theft.npcFarms.key 重复: %s", farm.Key)
		}
		seenKey[farm.Key] = struct{}{}
		if farm.Nickname == "" {
			return fmt.Errorf("NPC 农场 %s 缺少可读名称", farm.Key)
		}
		if farm.Level < 1 || farm.Level > len(c.Game.Levels) {
			return fmt.Errorf("NPC 农场 %s 的 level 必须在 1..%d", farm.Key, len(c.Game.Levels))
		}
		if len(farm.Plots) == 0 {
			return fmt.Errorf("NPC 农场 %s 至少要有 1 块地", farm.Key)
		}
		seenPlot := make(map[int]struct{}, len(farm.Plots))
		for _, plot := range farm.Plots {
			if plot.Index < 0 || plot.Index >= c.Game.MaxPlots {
				return fmt.Errorf("NPC 农场 %s 的地块下标越界: %d", farm.Key, plot.Index)
			}
			if _, dup := seenPlot[plot.Index]; dup {
				return fmt.Errorf("NPC 农场 %s 的地块下标重复: %d", farm.Key, plot.Index)
			}
			seenPlot[plot.Index] = struct{}{}
			crop, ok := cropByID[plot.CropID]
			if !ok {
				return fmt.Errorf("NPC 农场 %s 引用了不存在的作物: %s", farm.Key, plot.CropID)
			}
			if plot.YieldTotal <= 0 {
				return fmt.Errorf("NPC 农场 %s 的作物产量必须大于 0", farm.Key)
			}
			if crop.UnlockLevel > farm.Level {
				return fmt.Errorf("NPC 农场 %s 等级 %d 种不了未解锁作物 %s", farm.Key, farm.Level, plot.CropID)
			}
		}
	}
	return nil
}

// validateNeighbors 校验邻居推荐口径。权重必须合计为 1，否则排序会被悄悄放大或缩小。
func (c *Config) validateNeighbors() error {
	n := c.Social.Neighbors
	if n.Version < 2 {
		return fmt.Errorf("social.neighbors.version 必须大于等于 2，实际 %d", n.Version)
	}
	sum := n.Weights.Value + n.Weights.LevelGap + n.Weights.Activity + n.Weights.Fresh
	if sum < 0.999 || sum > 1.001 {
		return fmt.Errorf("social.neighbors.weights 合计必须为 1，实际 %.4f", sum)
	}
	for name, w := range map[string]float64{
		"value": n.Weights.Value, "levelGap": n.Weights.LevelGap,
		"activity": n.Weights.Activity, "fresh": n.Weights.Fresh,
	} {
		if w < 0 {
			return fmt.Errorf("social.neighbors.weights.%s 不能为负", name)
		}
	}
	if n.ValueNormalizeCoins <= 0 {
		return errors.New("social.neighbors.valueNormalizeCoins 必须大于 0")
	}
	if n.LevelGapNormalizeLevels <= 0 {
		return errors.New("social.neighbors.levelGapNormalizeLevels 必须大于 0")
	}
	if n.FreshWindowSeconds <= 0 {
		return errors.New("social.neighbors.freshWindowSeconds 必须大于 0")
	}
	if n.UnripeOnlyPenalty < 0 || n.UnripeOnlyPenalty >= 1 {
		return fmt.Errorf("social.neighbors.unripeOnlyPenalty 必须在 [0,1)，实际 %.2f", n.UnripeOnlyPenalty)
	}
	if n.ResultCount <= 0 || n.ResultCount > 200 {
		return fmt.Errorf("social.neighbors.resultCount 必须在 1..200，实际 %d", n.ResultCount)
	}
	if n.ResetHour < 0 || n.ResetHour > 23 {
		return fmt.Errorf("social.neighbors.resetHour 必须在 0..23，实际 %d", n.ResetHour)
	}
	if n.ManualRefreshPerDay < 0 {
		return errors.New("social.neighbors.manualRefreshPerDay 不能为负")
	}
	if n.CandidateFilter.MinAccountAgeSeconds < 0 || n.CandidateFilter.LastLoginWithinSeconds <= 0 {
		return errors.New("social.neighbors.candidateFilter 的新手保护/登录窗口配置非法")
	}
	if n.CandidateFilter.DailyStolenMax <= 0 {
		return errors.New("social.neighbors.candidateFilter.dailyStolenMax 必须大于 0")
	}
	if len(n.FallbackTiers) == 0 {
		return errors.New("social.neighbors.fallbackTiers 不能为空")
	}
	for i, tier := range n.FallbackTiers {
		if tier.Tier != i+1 {
			return fmt.Errorf("social.neighbors.fallbackTiers 第 %d 级的 tier 应为 %d，实际 %d", i+1, i+1, tier.Tier)
		}
		if tier.Relax == "" {
			return fmt.Errorf("social.neighbors.fallbackTiers 第 %d 级缺少 relax 说明", tier.Tier)
		}
	}
	return nil
}

// defaultLevels 策划定稿的 16 级表。判级只用 cumulative_xp，xp_to_next 仅给客户端画进度条。
func defaultLevels(initial, maxPlots int) []domain.LevelDef {
	cum := []int64{0, 200, 450, 760, 1150, 1640, 2250, 3015, 3970, 5160, 6650, 8515, 10845, 13755, 17395, 21940}
	next := []int64{200, 250, 310, 390, 490, 610, 765, 955, 1190, 1490, 1865, 2330, 2910, 3640, 4545}
	caps := []int{6, 6, 8, 8, 10, 10, 12, 12, 14, 14, 16, 18, 20, 22, 24, 24}
	levels := make([]domain.LevelDef, 0, len(cum))
	for i := range cum {
		item := domain.LevelDef{Level: i + 1, CumulativeXP: cum[i], PlotCap: caps[i]}
		if i < len(next) {
			v := next[i]
			item.XPToNext = &v
		}
		levels = append(levels, item)
	}
	if len(levels) > 0 {
		levels[0].PlotCap = initial
		levels[len(levels)-1].PlotCap = maxPlots
	}
	return levels
}

func defaultPlotUnlocks() []domain.PlotUnlockDef {
	return []domain.PlotUnlockDef{
		{Index: 7, UnlockLevel: 3, Price: 300},
		{Index: 8, UnlockLevel: 3, Price: 450},
		{Index: 9, UnlockLevel: 5, Price: 700},
		{Index: 10, UnlockLevel: 5, Price: 1000},
		{Index: 11, UnlockLevel: 7, Price: 1500},
		{Index: 12, UnlockLevel: 7, Price: 2300},
		{Index: 13, UnlockLevel: 9, Price: 3400},
		{Index: 14, UnlockLevel: 9, Price: 5150},
		{Index: 15, UnlockLevel: 11, Price: 7700},
		{Index: 16, UnlockLevel: 11, Price: 11550},
		{Index: 17, UnlockLevel: 12, Price: 17300},
		{Index: 18, UnlockLevel: 12, Price: 25950},
		{Index: 19, UnlockLevel: 13, Price: 38900},
		{Index: 20, UnlockLevel: 13, Price: 58400},
		{Index: 21, UnlockLevel: 14, Price: 87550},
		{Index: 22, UnlockLevel: 14, Price: 131350},
		{Index: 23, UnlockLevel: 15, Price: 197050},
		{Index: 24, UnlockLevel: 15, Price: 295600},
	}
}

// defaultTutorial 策划 0.5.0 定稿的 1–7 步 + 0.6.0 新增的 8–16 步：
// 前 7 步按步实发合计 350 金币 / 300 XP，8–16 步不再发 XP，只发金币与种子/装饰。
// starter_xp 60 在账号创建时一次性写入，不占步骤、不计入步骤合计。
// 收获类步骤按“收获事件次数”计数（一次收 3 块地算 3 次），不按单位数。
func defaultTutorial() Tutorial {
	return Tutorial{
		Enabled:   true,
		StarterXP: 60,
		Steps: []domain.QuestStepDef{
			{ID: "q1_wheat3", Title: "收获 3 次小麦", Type: domain.QuestTypeHarvestCount, Target: 3, CropID: "wheat", Coins: 20, XP: 40},
			{ID: "q2_plant6", Title: "播种 6 块地", Type: domain.QuestTypePlant, Target: 6, Coins: 30, XP: 40},
			{ID: "q3_sell10", Title: "出售 10 个产物", Type: domain.QuestTypeSell, Target: 10, Coins: 50, XP: 40},
			{ID: "q4_order", Title: "完成 1 个订单", Type: domain.QuestTypeOrder, Target: 1, Coins: 80, XP: 60},
			{ID: "q5_wheat12", Title: "累计收获 12 次小麦", Type: domain.QuestTypeHarvestCount, Target: 12, CropID: "wheat", Coins: 60, XP: 50},
			{ID: "q6_plant_carrot", Title: "播种胡萝卜", Type: domain.QuestTypePlant, Target: 1, CropID: "carrot", Coins: 40, XP: 40},
			{ID: "q7_harvest_carrot", Title: "收获 3 次胡萝卜", Type: domain.QuestTypeHarvestCount, Target: 3, CropID: "carrot", Coins: 70, XP: 30},
			{ID: "q8_batch_harvest", Title: "收获 6 块地", Type: domain.QuestTypeBatchHarvest, Target: 6, Coins: 40, Seeds: []domain.ItemQty{{ItemID: "wheat_seed", Qty: 5}}},
			{ID: "q9_sell40", Title: "出售 40 个产物", Type: domain.QuestTypeSellCount, Target: 40, Coins: 60},
			{ID: "q10_unlock8", Title: "解锁第 8 块地", Type: domain.QuestTypeUnlockPlot, Target: 7, Coins: 100, Seeds: []domain.ItemQty{{ItemID: "carrot_seed", Qty: 3}}},
			{ID: "q11_order2", Title: "完成 2 个订单", Type: domain.QuestTypeCompleteOrder, Target: 2, Coins: 80},
			{ID: "q12_harvest_carrot6", Title: "收获 6 次胡萝卜", Type: domain.QuestTypeHarvestCount, Target: 6, CropID: "carrot", Seeds: []domain.ItemQty{{ItemID: "carrot_seed", Qty: 5}}},
			{ID: "q13_care", Title: "照顾作物 1 次", Type: domain.QuestTypeCare, Target: 1, Coins: 40},
			{ID: "q14_steal", Title: "偷菜 1 次", Type: domain.QuestTypeStealCount, Target: 1, Coins: 30},
			{ID: "q15_care_neighbor", Title: "照顾邻居 1 次", Type: domain.QuestTypeCareNeighbor, Target: 1, Coins: 30, Seeds: []domain.ItemQty{{ItemID: "wheat_seed", Qty: 5}}},
			{ID: "q16_harvest25", Title: "累计收获 25 次", Type: domain.QuestTypeHarvest, Target: 25, Coins: 120, Decor: "scarecrow"},
		},
	}
}

// validateTutorial 校验新手链，并断言引用作物的行为步骤不会卡死：
// 该作物的解锁等级必须不高于“启动经验 + 前面步骤累计 XP”所能达到的等级，否则拒绝启动。
// 覆盖 plant（播种 X）与 harvest_count（收获 X）两类步骤；8–16 步 XP 为 0，不要求 XP>0。
func validateTutorial(t Tutorial, crops []domain.CropDef, levels []domain.LevelDef) error {
	if !t.Enabled {
		return nil
	}
	if len(t.Steps) == 0 {
		return errors.New("game.tutorial.steps 不能为空")
	}
	if t.StarterXP < 0 {
		return errors.New("game.tutorial.starter_xp 不能为负")
	}
	cropByID := make(map[string]domain.CropDef, len(crops))
	for _, crop := range crops {
		cropByID[crop.ID] = crop
	}
	seen := make(map[string]struct{}, len(t.Steps))
	cumXP := t.StarterXP
	for i, step := range t.Steps {
		if step.ID == "" {
			return fmt.Errorf("新手链第 %d 步缺少 id", i+1)
		}
		if _, dup := seen[step.ID]; dup {
			return fmt.Errorf("新手链步骤 id 重复: %s", step.ID)
		}
		seen[step.ID] = struct{}{}
		if step.XP < 0 {
			return fmt.Errorf("新手链步骤 %s 的 xp 不能为负", step.ID)
		}
		if step.Coins < 0 {
			return fmt.Errorf("新手链步骤 %s 的 coins 不能为负", step.ID)
		}
		switch step.Type {
		case domain.QuestTypeHarvest, domain.QuestTypePlant, domain.QuestTypeSell, domain.QuestTypeOrder:
		case domain.QuestTypeReachLevel:
			if step.Target <= 0 || step.Target > len(levels) {
				return fmt.Errorf("新手链步骤 %s 的 target 必须在 1..%d", step.ID, len(levels))
			}
		case domain.QuestTypeHarvestCount:
			if step.Target <= 0 {
				return fmt.Errorf("新手链步骤 %s 的 target 必须大于 0", step.ID)
			}
			if step.CropID == "" {
				return fmt.Errorf("新手链步骤 %s 需要指定 crop_id", step.ID)
			}
		case domain.QuestTypeBatchHarvest, domain.QuestTypeSellCount, domain.QuestTypeUnlockPlot,
			domain.QuestTypeCompleteOrder, domain.QuestTypeCare, domain.QuestTypeStealCount,
			domain.QuestTypeCareNeighbor:
			if step.Target <= 0 {
				return fmt.Errorf("新手链步骤 %s 的 target 必须大于 0", step.ID)
			}
		default:
			return fmt.Errorf("新手链步骤 %s 的类型不支持: %s", step.ID, step.Type)
		}
		if step.CropID != "" {
			crop, ok := cropByID[step.CropID]
			if !ok {
				return fmt.Errorf("新手链步骤 %s 引用了不存在的作物: %s", step.ID, step.CropID)
			}
			if step.Type == domain.QuestTypePlant || step.Type == domain.QuestTypeHarvestCount {
				reachable := game.LevelForExp(levels, cumXP)
				if crop.UnlockLevel > reachable {
					return fmt.Errorf("新手链步骤 %s 要求操作 %s（需 Lv%d），但启动经验+前面步骤累计 XP %d 只能到 Lv%d",
						step.ID, crop.ID, crop.UnlockLevel, cumXP, reachable)
				}
			}
		}
		cumXP += step.XP
	}
	return nil
}

func validateLevels(levels []domain.LevelDef, initial, maxPlots int) error {
	if len(levels) != 16 {
		return fmt.Errorf("game.levels 必须为 16 级，实际 %d", len(levels))
	}
	prevCap := 0
	for i, lv := range levels {
		if lv.Level != i+1 {
			return fmt.Errorf("game.levels 等级必须从 1 连续递增，第 %d 行是 %d", i+1, lv.Level)
		}
		if i == 0 {
			if lv.CumulativeXP != 0 {
				return errors.New("level 1 的 cumulative_xp 必须为 0")
			}
		} else if lv.CumulativeXP <= levels[i-1].CumulativeXP {
			return fmt.Errorf("level %d 的 cumulative_xp 必须严格大于上一级", lv.Level)
		}
		if i < len(levels)-1 {
			if lv.XPToNext == nil {
				return fmt.Errorf("level %d 缺少 xp_to_next", lv.Level)
			}
			diff := levels[i+1].CumulativeXP - lv.CumulativeXP
			if *lv.XPToNext != diff {
				return fmt.Errorf("level %d 的 xp_to_next(%d) 与累计 XP 差值(%d) 不一致", lv.Level, *lv.XPToNext, diff)
			}
		} else if lv.XPToNext != nil {
			return errors.New("最高级的 xp_to_next 必须为 null")
		}
		if lv.PlotCap < prevCap || lv.PlotCap > maxPlots {
			return fmt.Errorf("level %d 的 plot_cap 必须在 %d..%d 内且单调不减", lv.Level, prevCap, maxPlots)
		}
		prevCap = lv.PlotCap
	}
	if levels[0].PlotCap != initial {
		return fmt.Errorf("level 1 的 plot_cap(%d) 必须等于 freePlotCount(%d)", levels[0].PlotCap, initial)
	}
	if levels[len(levels)-1].PlotCap != maxPlots {
		return fmt.Errorf("最高级的 plot_cap(%d) 必须等于总容量(%d)", levels[len(levels)-1].PlotCap, maxPlots)
	}
	return nil
}

func validatePlotUnlocks(defs []domain.PlotUnlockDef, levels []domain.LevelDef, initial, maxPlots int) error {
	if initial != 6 || len(defs) != 18 {
		return fmt.Errorf("freePlotCount 必须为 6、可购买地块必须为 18，实际 %d/%d", initial, len(defs))
	}
	if initial+len(defs) != maxPlots {
		return fmt.Errorf("freePlotCount(%d) + 可购买地块(%d) 必须等于总容量(%d)", initial, len(defs), maxPlots)
	}
	prevPrice := int64(0)
	prevLevel := 0
	for i, def := range defs {
		wantIndex := initial + 1 + i
		if def.Index != wantIndex {
			return fmt.Errorf("plot_unlocks 第 %d 行地块序号应为 %d，实际 %d", i+1, wantIndex, def.Index)
		}
		if def.UnlockLevel < 1 || def.UnlockLevel > len(levels) {
			return fmt.Errorf("第 %d 块 unlock_level 必须在 1..%d", def.Index, len(levels))
		}
		if levels[def.UnlockLevel-1].PlotCap < def.Index {
			return fmt.Errorf("level %d 的 plot_cap=%d 不足以解锁第 %d 块", def.UnlockLevel, levels[def.UnlockLevel-1].PlotCap, def.Index)
		}
		if def.Price <= 0 {
			return fmt.Errorf("第 %d 块解锁价格必须大于 0", def.Index)
		}
		if def.Price < prevPrice {
			return fmt.Errorf("第 %d 块解锁价格不能低于前一块", def.Index)
		}
		if def.UnlockLevel < prevLevel {
			return fmt.Errorf("第 %d 块 unlock_level 不能低于前一块", def.Index)
		}
		prevPrice = def.Price
		prevLevel = def.UnlockLevel
	}
	return nil
}
