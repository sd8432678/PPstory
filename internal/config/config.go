// Package config 负责加载与校验服务端配置。配置使用 JSON，支持环境变量覆盖关键项。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/game"
)

// Config 顶层配置。
type Config struct {
	HTTP    HTTP    `json:"http"`
	Storage Storage `json:"storage"`
	Redis   Redis   `json:"redis"`
	Orders  Orders  `json:"orders"`
	Game    Game    `json:"game"`
}

// Orders 订单生命周期配置（策划 0.5.1 口径）。
// 过期不立即补单，只在刷新点统一补满；到期前 ExpiringSoonSeconds 内下发倒计时。
type Orders struct {
	TTLSeconds            int `json:"ttlSeconds"`
	RefillIntervalSeconds int `json:"refillIntervalSeconds"`
	ExpiringSoonSeconds   int `json:"expiringSoonSeconds"`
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
	OpenOrderCount       int                    `json:"open_order_count"`
	OrderQuantityMode    string                 `json:"order_quantity_mode"`    // level_scaled：下单量按等级现算
	OrderLevelScaling    float64                `json:"order_level_scaling"`    // 每级增量系数
	OrderRewardCoinRate  float64                `json:"order_reward_coin_rate"` // 订单金币倍率（相对产物售价）
	OrderRewardExpRate   float64                `json:"order_reward_exp_rate"`  // 订单经验倍率（相对单次收获经验）
	OrderPoolRules       string                 `json:"order_pool_rules"`       // unlocked_crops_only：订单只出已解锁作物
	OrderFirstItemID     string                 `json:"order_first_item_id"`    // 新手首单固定产物
	OrderFirstLockedQty  int                    `json:"order_first_locked_qty"` // 新手首单固定数量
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
		c.Storage.MySQLMaxOpenConns = 20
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
	if c.Game.OpenOrderCount <= 0 {
		c.Game.OpenOrderCount = 3
	}
	if c.Orders.TTLSeconds <= 0 {
		c.Orders.TTLSeconds = 86400
	}
	if c.Orders.RefillIntervalSeconds <= 0 {
		c.Orders.RefillIntervalSeconds = 14400
	}
	if c.Orders.ExpiringSoonSeconds <= 0 {
		c.Orders.ExpiringSoonSeconds = 10800
	}
	if c.Game.OrderQuantityMode == "" {
		c.Game.OrderQuantityMode = "level_scaled"
	}
	if c.Game.OrderLevelScaling <= 0 {
		c.Game.OrderLevelScaling = 0.12
	}
	if c.Game.OrderRewardCoinRate <= 0 {
		c.Game.OrderRewardCoinRate = 1.6
	}
	if c.Game.OrderRewardExpRate <= 0 {
		c.Game.OrderRewardExpRate = 0.6
	}
	if c.Game.OrderPoolRules == "" {
		c.Game.OrderPoolRules = "unlocked_crops_only"
	}
	if c.Game.OrderFirstLockedQty <= 0 {
		c.Game.OrderFirstLockedQty = 12
	}
	if c.Game.OrderFirstItemID == "" {
		c.Game.OrderFirstItemID = "wheat"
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
	if c.Orders.TTLSeconds <= 0 {
		return errors.New("orders.ttlSeconds 必须大于 0")
	}
	if c.Orders.RefillIntervalSeconds <= 0 {
		return errors.New("orders.refillIntervalSeconds 必须大于 0")
	}
	if c.Orders.ExpiringSoonSeconds <= 0 || c.Orders.ExpiringSoonSeconds >= c.Orders.TTLSeconds {
		return fmt.Errorf("orders.expiringSoonSeconds 必须在 (0, ttlSeconds) 区间内，实际 ttl=%d soon=%d",
			c.Orders.TTLSeconds, c.Orders.ExpiringSoonSeconds)
	}
	if c.Game.OrderQuantityMode != game.OrderQtyModeLevelScaled {
		return fmt.Errorf("game.order_quantity_mode 目前仅支持 %s，实际 %s", game.OrderQtyModeLevelScaled, c.Game.OrderQuantityMode)
	}
	if c.Game.OrderLevelScaling <= 0 || c.Game.OrderRewardCoinRate <= 0 || c.Game.OrderRewardExpRate <= 0 {
		return errors.New("订单等级系数与奖励倍率必须大于 0")
	}
	if c.Game.OrderPoolRules != "unlocked_crops_only" {
		return fmt.Errorf("game.order_pool_rules 目前仅支持 unlocked_crops_only，实际 %s", c.Game.OrderPoolRules)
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
		if crop.OrderQtyMin <= 0 || crop.OrderQtyMax < crop.OrderQtyMin {
			return fmt.Errorf("作物 %s 的 order_qty_min/order_qty_max 非法", crop.ID)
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
		// order_qty_min/max 是下单量区间的下界与上界：解锁等级时等于下界，满级时等于上界。
		if got := game.OrderQty(crop, crop.UnlockLevel, c.Game.OrderLevelScaling); got != crop.OrderQtyMin {
			return fmt.Errorf("作物 %s 在解锁等级 %d 的下单量应为 order_qty_min(%d)，按公式算得 %d",
				crop.ID, crop.UnlockLevel, crop.OrderQtyMin, got)
		}
		maxLevel := len(c.Game.Levels)
		if got := game.OrderQty(crop, maxLevel, c.Game.OrderLevelScaling); got != crop.OrderQtyMax {
			return fmt.Errorf("作物 %s 在满级 %d 的下单量应为 order_qty_max(%d)，按公式算得 %d",
				crop.ID, maxLevel, crop.OrderQtyMax, got)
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

// defaultTutorial 策划 0.5.0 定稿：7 步按步实发，合计 350 金币 / 300 XP。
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
		},
	}
}

// validateTutorial 校验新手链，并断言引用作物的行为步骤不会卡死：
// 该作物的解锁等级必须不高于“启动经验 + 前面步骤累计 XP”所能达到的等级，否则拒绝启动。
// 覆盖 plant（播种 X）与 harvest_count（收获 X）两类步骤。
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
		if step.XP <= 0 {
			return fmt.Errorf("新手链步骤 %s 的 xp 必须大于 0", step.ID)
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
