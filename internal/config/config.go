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
)

// Config 顶层配置。
type Config struct {
	HTTP    HTTP    `json:"http"`
	Storage Storage `json:"storage"`
	Redis   Redis   `json:"redis"`
	Game    Game    `json:"game"`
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
	InitialCoins         int64             `json:"initial_coins"`
	InitialPlots         int               `json:"initial_plots"`
	MaxPlots             int               `json:"max_plots"`
	InitialInventory     []domain.ItemQty  `json:"initial_inventory"`
	StealCooldownSeconds int               `json:"steal_cooldown_seconds"`
	StealPerVisit        int               `json:"steal_per_visit"`
	OpenOrderCount       int               `json:"open_order_count"`
	OrderTTLSeconds      int               `json:"order_ttl_seconds"`
	OrderQtyMin          int               `json:"order_qty_min"`
	OrderQtyMax          int               `json:"order_qty_max"`
	OrderRewardCoinsMin  int64             `json:"order_reward_coins_min"`
	OrderRewardCoinsMax  int64             `json:"order_reward_coins_max"`
	OrderRewardExp       int64             `json:"order_reward_exp"`
	SessionTTLHours      int               `json:"session_ttl_hours"`
	PlotUnlockPrices     []int64           `json:"plot_unlock_prices"`
	Levels               []domain.LevelDef `json:"levels"`
	Crops                []domain.CropDef  `json:"crops"`
	Items                []domain.ItemDef  `json:"items"`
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
	if len(c.Game.PlotUnlockPrices) == 0 {
		c.Game.PlotUnlockPrices = defaultPlotUnlockPrices()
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
	if c.Game.OrderTTLSeconds <= 0 {
		c.Game.OrderTTLSeconds = 86400
	}
	if c.Game.OrderQtyMin <= 0 {
		c.Game.OrderQtyMin = 3
	}
	if c.Game.OrderQtyMax <= 0 {
		c.Game.OrderQtyMax = 8
	}
	if c.Game.OrderRewardCoinsMin <= 0 {
		c.Game.OrderRewardCoinsMin = 40
	}
	if c.Game.OrderRewardCoinsMax <= c.Game.OrderRewardCoinsMin {
		c.Game.OrderRewardCoinsMax = c.Game.OrderRewardCoinsMin * 3
	}
	if c.Game.OrderRewardExp <= 0 {
		c.Game.OrderRewardExp = 10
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
	if err := validatePlotPrices(c.Game.PlotUnlockPrices, c.Game.InitialPlots, c.Game.MaxPlots); err != nil {
		return err
	}
	return nil
}

// defaultPlotUnlockPrices 策划定稿价目，对应第 7..24 块。
func defaultPlotUnlockPrices() []int64 {
	return []int64{
		300, 450, 700, 1000, 1500, 2300, 3400, 5150, 7700,
		11550, 17300, 25950, 38900, 58400, 87550, 131350, 197050, 295600,
	}
}

// defaultLevels 生成 16 级占位表；exp_required 在 XP 曲线定稿前仅用于联调。
func defaultLevels(initial, maxPlots int) []domain.LevelDef {
	caps := []int{6, 6, 8, 8, 10, 10, 12, 12, 14, 14, 16, 18, 20, 22, 24, 24}
	exp := []int64{0, 10, 25, 45, 70, 100, 140, 190, 250, 320, 400, 490, 590, 700, 820, 950}
	levels := make([]domain.LevelDef, 0, len(exp))
	for i := range exp {
		plots := caps[i]
		if plots < initial {
			plots = initial
		}
		if plots > maxPlots {
			plots = maxPlots
		}
		levels = append(levels, domain.LevelDef{Level: i + 1, ExpRequired: exp[i], MaxPlots: plots})
	}
	if len(levels) > 0 {
		levels[0].MaxPlots = initial
		levels[len(levels)-1].MaxPlots = maxPlots
	}
	return levels
}

func validatePlotPrices(prices []int64, initial, maxPlots int) error {
	want := maxPlots - initial
	if want <= 0 {
		return nil
	}
	if len(prices) != want {
		return fmt.Errorf("game.plot_unlock_prices 应有 %d 个价格（第 %d..%d 块），实际 %d", want, initial+1, maxPlots, len(prices))
	}
	for i, price := range prices {
		if price <= 0 {
			return fmt.Errorf("第 %d 块解锁价格必须大于 0", initial+1+i)
		}
		if i > 0 && price < prices[i-1] {
			return fmt.Errorf("第 %d 块解锁价格不能低于前一块", initial+1+i)
		}
	}
	return nil
}

// defaultLevels 在未配置 levels 时生成 10 级占位表，容量从 initial 均匀增长到 max。
func defaultLevels(initial, maxPlots int) []domain.LevelDef {
	exp := []int64{0, 10, 25, 45, 70, 100, 140, 190, 250, 320}
	levels := make([]domain.LevelDef, 0, len(exp))
	for i := range exp {
		plots := initial
		if len(exp) > 1 && maxPlots > initial {
			plots = initial + (maxPlots-initial)*i/(len(exp)-1)
		}
		levels = append(levels, domain.LevelDef{Level: i + 1, ExpRequired: exp[i], MaxPlots: plots})
	}
	if len(levels) > 0 {
		levels[len(levels)-1].MaxPlots = maxPlots
	}
	return levels
}

func validateLevels(levels []domain.LevelDef, initial, maxPlots int) error {
	if len(levels) == 0 {
		return errors.New("game.levels 不能为空")
	}
	prevPlots := 0
	for i, lv := range levels {
		if lv.Level != i+1 {
			return fmt.Errorf("game.levels 等级必须从 1 连续递增，第 %d 行是 %d", i+1, lv.Level)
		}
		if lv.ExpRequired < 0 {
			return fmt.Errorf("level %d 的 exp_required 不能为负", lv.Level)
		}
		if i > 0 && lv.ExpRequired < levels[i-1].ExpRequired {
			return fmt.Errorf("level %d 的 exp_required 必须单调不减", lv.Level)
		}
		if lv.MaxPlots < prevPlots || lv.MaxPlots > maxPlots {
			return fmt.Errorf("level %d 的 max_plots 必须在 %d..%d 内且单调不减", lv.Level, prevPlots, maxPlots)
		}
		prevPlots = lv.MaxPlots
	}
	if levels[0].MaxPlots != initial {
		return fmt.Errorf("level 1 的 max_plots(%d) 必须等于 initial_plots(%d)", levels[0].MaxPlots, initial)
	}
	if levels[len(levels)-1].MaxPlots != maxPlots {
		return fmt.Errorf("最高等级的 max_plots(%d) 必须等于 max_plots(%d)", levels[len(levels)-1].MaxPlots, maxPlots)
	}
	return nil
}
