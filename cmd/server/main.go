// PPstory 游戏服务端入口。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ppstory/server/internal/cache"
	cachememory "github.com/ppstory/server/internal/cache/memory"
	cacheredis "github.com/ppstory/server/internal/cache/redis"
	"github.com/ppstory/server/internal/config"
	"github.com/ppstory/server/internal/events"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/service"
	"github.com/ppstory/server/internal/stage2"
	"github.com/ppstory/server/internal/store"
	"github.com/ppstory/server/internal/store/memory"
	mysqlstore "github.com/ppstory/server/internal/store/mysql"
	"github.com/ppstory/server/internal/transport/httpapi"
	"github.com/ppstory/server/internal/transport/ws"

	// 内嵌时区数据：刷新点按 Asia/Shanghai 解释，宿主机缺少 tzdata 时也不能退化。
	_ "time/tzdata"
)

// version/revision 由构建脚本通过 -ldflags 注入，默认开发版本。
var (
	version  = "0.1.0-dev"
	revision = "unknown"
)

func main() {
	configPath := flag.String("config", defaultConfigPath(), "配置文件路径")
	stage2Path := flag.String("stage2", "", "阶段 2 配置文件路径（覆盖 config.stage2.config_path 与 PPSTORY_STAGE2_CONFIG）")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	if err := run(*configPath, *stage2Path, logger); err != nil {
		logger.Error("服务启动失败", "error", err)
		os.Exit(1)
	}
}

func run(configPath, stage2Path string, logger *slog.Logger) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	// 命令行优先级最高；环境变量已在 config.Load 内覆盖配置文件。
	cfg.Stage2.ConfigPath = stage2PathWithFlag(cfg.Stage2.ConfigPath, stage2Path)
	catalog, err := game.NewCatalog(cfg.Game.Crops, cfg.Game.Items)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	bus := events.NewBus()
	instanceID := idgen.New("inst")

	var (
		sessions   cache.SessionStore
		cooldown   cache.CooldownStore
		idem       cache.IdempotencyStore
		presence   cache.PresenceStore
		kv         cache.KVStore
		closeCache = func() {}
	)
	if cfg.Redis.Addr != "" {
		rc, err := cacheredis.New(ctx, cacheredis.Options{
			Addr:        cfg.Redis.Addr,
			Password:    cfg.Redis.Password,
			DB:          cfg.Redis.DB,
			PoolSize:    cfg.Redis.PoolSize,
			DialTimeout: time.Duration(cfg.Redis.DialTimeoutSec) * time.Second,
			KeyPrefix:   cfg.Redis.KeyPrefix,
		})
		if err != nil {
			return err
		}
		sessions, cooldown, idem, presence, kv = rc, rc, rc, rc, rc
		closeCache = func() { _ = rc.Close() }
		bus.EnableRedis(ctx, rc.Client(), instanceID, cfg.Redis.EventChannel)
		logger.Info("Redis 已接入", "addr", cfg.Redis.Addr, "db", cfg.Redis.DB, "instance_id", instanceID)
	} else {
		mc := cachememory.New()
		sessions, cooldown, idem, presence, kv = mc, mc, mc, mc, mc
		logger.Warn("未配置 Redis，使用进程内缓存（仅限单实例开发）")
	}
	defer closeCache()

	refreshLoc, err := time.LoadLocation(cfg.Orders.RefreshTimezone)
	if err != nil {
		return fmt.Errorf("加载订单刷新时区失败: %w", err)
	}
	orderSvc := service.NewOrderService(st, catalog, bus, service.OrderOptions{
		SlotCount:        cfg.Orders.SlotCount,
		RefreshHours:     cfg.Orders.RefreshAtHours,
		Location:         refreshLoc,
		TTL:              time.Duration(cfg.Orders.TTLSeconds) * time.Second,
		ExpiringSoon:     time.Duration(cfg.Orders.ExpiryWarningSeconds) * time.Second,
		Growth:           cfg.Orders.QuantityGrowthPerLevel,
		CoinRate:         cfg.Orders.CoinMultiplier,
		ExpRate:          cfg.Orders.XPMultiplier,
		MaxOrdersPerCrop: cfg.Orders.MaxOrdersPerCrop,
		BaseQty:          cfg.Orders.BaseQuantity,
		FirstOrder: service.OrderFirstOptions{
			Enabled:             cfg.Orders.FirstOrder.CropID != "",
			CropID:              cfg.Orders.FirstOrder.CropID,
			Qty:                 cfg.Orders.FirstOrder.Qty,
			RewardCoins:         cfg.Orders.FirstOrder.RewardCoins,
			RewardExp:           cfg.Orders.FirstOrder.RewardXp,
			PersistentUntilStep: cfg.Orders.FirstOrder.PersistentUntilTutorialStep,
		},
		Levels:     cfg.Game.Levels,
		QuestSteps: cfg.Game.Tutorial.Steps,
	})
	authSvc := service.NewAuthService(st, service.AccountDefaults{
		Coins:            cfg.Game.InitialCoins,
		InitialPlots:     cfg.Game.InitialPlots,
		MaxPlots:         cfg.Game.MaxPlots,
		InitialInventory: cfg.Game.InitialInventory,
		Levels:           cfg.Game.Levels,
		StarterXP:        cfg.Game.Tutorial.StarterXP,
	}, orderSvc, sessions, time.Duration(cfg.Game.SessionTTLHours)*time.Hour)
	farmSvc := service.NewFarmService(st, catalog, bus, service.FarmOptions{
		StealCooldown:  time.Duration(cfg.Game.StealCooldownSeconds) * time.Second,
		StealPerVisit:  cfg.Game.StealPerVisit,
		DailyAttempts:  cfg.Theft.DailyAttempts,
		DailyResetHour: cfg.Social.Neighbors.ResetHour,
		Levels:         cfg.Game.Levels,
		PlotUnlocks:    cfg.Game.PlotUnlocks,
		QuestSteps:     cfg.Game.Tutorial.Steps,
		Neighbors:      neighborOptions(cfg.Social.Neighbors, refreshLoc),
		Growth:         cfg.GrowthEvents,
	}, cooldown)
	farmSvc.SetNeighborCache(kv)

	// NPC 农场：低 DAU 时的可偷兜底。启动即对齐，运行期按配置周期恢复作物。
	npcSvc := service.NewNPCService(st, catalog, service.NPCOptions{
		Respawn:  time.Duration(cfg.Theft.NPCRespawnSeconds) * time.Second,
		MaxPlots: cfg.Game.MaxPlots,
		Farms:    npcFarmOptions(cfg.Theft.NPCFarms),
	})
	if err := npcSvc.Ensure(ctx); err != nil {
		logger.Error("NPC 农场初始化失败（不影响启动，下个恢复周期重试）", "err", err)
	}

	hub := ws.NewHub(logger, cfg.HTTP.WebSocketPushQueueSize, cfg.HTTP.AllowedOrigins, presence, instanceID)
	// 阶段 2：独立配置文件，缺文件或版本不符直接启动失败（配置与二进制成对发布）。
	var tribeSvc *service.TribeService
	if cfg.Stage2.ConfigPath != "" {
		s2cfg, err := stage2.Load(cfg.Stage2.ConfigPath)
		if err != nil {
			return err
		}
		tribeSvc = service.NewTribeService(st, catalog, s2cfg, refreshLoc)
		tribeSvc.SetNeighborCache(kv)
		authSvc.SetStage2Config(s2cfg, refreshLoc)
		// 阶段 1 的偷菜与邻居推荐接入阶段 2 配置：同部落拒绝 + 守夜拦截 + 同部落过滤。
		farmSvc.SetStage2Config(s2cfg)
		logger.Info("阶段 2 配置已加载", "path", cfg.Stage2.ConfigPath, "version", s2cfg.Version,
			"create_min_level", s2cfg.Unlock.CreateMinLevel, "orders_per_week", s2cfg.TribeOrders.PerWeek)
	}

	router := httpapi.NewRouter(httpapi.Deps{
		Auth:             authSvc,
		Farm:             farmSvc,
		Orders:           orderSvc,
		Shop:             service.NewShopService(st, catalog, bus, cfg.Game.Levels),
		Tribe:            tribeSvc,
		Catalog:          catalog,
		Game:             cfg.Game,
		OrderCfg:         cfg.Orders,
		SocialCfg:        cfg.Social,
		Logger:           logger,
		Version:          version,
		Revision:         revision,
		AllowedOrigins:   cfg.HTTP.AllowedOrigins,
		MaxBodyBytes:     cfg.HTTP.MaxBodyBytes,
		Idempotency:      idem,
		WebSocketHandler: hub.Handler(authSvc),
	})

	srv := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           router,
		ReadHeaderTimeout: time.Duration(cfg.HTTP.ReadHeaderTimeoutSec) * time.Second,
		ReadTimeout:       time.Duration(cfg.HTTP.ReadTimeoutSec) * time.Second,
		WriteTimeout:      time.Duration(cfg.HTTP.WriteTimeoutSec) * time.Second,
		IdleTimeout:       time.Duration(cfg.HTTP.IdleTimeoutSec) * time.Second,
	}

	go hub.Run(ctx, bus)
	go npcSvc.Run(ctx)

	serveErr := make(chan error, 1)
	go func() {
		logger.Info("PPstory 服务端启动", "addr", cfg.HTTP.Addr, "storage", cfg.Storage.Driver, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("http 服务异常退出: %w", err)
	case <-ctx.Done():
		logger.Info("收到退出信号，开始优雅关闭")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.HTTP.ShutdownTimeoutSec)*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("http 优雅关闭失败", "error", err)
	}
	hub.Shutdown()
	logger.Info("服务已停止")
	return nil
}

// npcFarmOptions 把配置映射为服务层 NPC 农场定义。
func npcFarmOptions(farms []config.NPCFarm) []service.NPCFarmDef {
	out := make([]service.NPCFarmDef, 0, len(farms))
	for _, farm := range farms {
		plots := make([]service.NPCPlotDef, 0, len(farm.Plots))
		for _, plot := range farm.Plots {
			plots = append(plots, service.NPCPlotDef{Index: plot.Index, CropID: plot.CropID, YieldTotal: plot.YieldTotal})
		}
		out = append(out, service.NPCFarmDef{Key: farm.Key, Nickname: farm.Nickname, Level: farm.Level, Plots: plots})
	}
	return out
}

// neighborOptions 把配置映射为服务层参数（服务层不直接依赖 config 包）。
func neighborOptions(n config.Neighbors, loc *time.Location) service.NeighborOptions {
	tiers := make([]service.NeighborFallbackTier, 0, len(n.FallbackTiers))
	for _, tier := range n.FallbackTiers {
		tiers = append(tiers, service.NeighborFallbackTier{Tier: tier.Tier, Relax: tier.Relax})
	}
	return service.NeighborOptions{
		Location:               loc,
		MinAccountAgeSeconds:   n.CandidateFilter.MinAccountAgeSeconds,
		LastLoginWithinSeconds: n.CandidateFilter.LastLoginWithinSeconds,
		DailyStolenMax:         n.CandidateFilter.DailyStolenMax,
		ExcludeDailyStolenMax:  n.CandidateFilter.ExcludeDailyStolenMax,
		ValueWeight:            n.Weights.Value,
		LevelGapWeight:         n.Weights.LevelGap,
		ActivityWeight:         n.Weights.Activity,
		FreshWeight:            n.Weights.Fresh,
		ValueNormalizeCoins:    n.ValueNormalizeCoins,
		LevelGapNormalizeLevel: n.LevelGapNormalizeLevels,
		Activity24h:            n.ActivityScore.Within24h,
		Activity72h:            n.ActivityScore.Within72h,
		Activity7d:             n.ActivityScore.Within7d,
		ActivityElse:           n.ActivityScore.Else,
		FreshWindowSeconds:     int64(n.FreshWindowSeconds),
		FreshNotStolen:         n.FreshScore.NotStolenIn7d,
		FreshElse:              n.FreshScore.Else,
		UnripeOnlyPenalty:      n.UnripeOnlyPenalty,
		ResultCount:            n.ResultCount,
		ResetHour:              n.ResetHour,
		ManualRefreshPerDay:    n.ManualRefreshPerDay,
		FallbackTiers:          tiers,
	}
}

func openStore(ctx context.Context, cfg *config.Config) (store.Store, error) {
	switch cfg.Storage.Driver {
	case "mysql":
		db, err := mysqlstore.Open(ctx, mysqlstore.Options{
			DSN:             cfg.Storage.MySQLDSN,
			MaxOpenConns:    cfg.Storage.MySQLMaxOpenConns,
			MaxIdleConns:    cfg.Storage.MySQLMaxIdleConns,
			ConnMaxLifetime: time.Duration(cfg.Storage.MySQLConnMaxLifetimeS) * time.Second,
		})
		if err != nil {
			return nil, err
		}
		return db, nil
	case "memory":
		return memory.New(), nil
	default:
		return nil, fmt.Errorf("不支持的存储驱动: %s", cfg.Storage.Driver)
	}
}

func defaultConfigPath() string {
	if path := os.Getenv("PPSTORY_CONFIG"); path != "" {
		return path
	}
	return "config/config.json"
}

// stage2PathWithFlag 计算最终生效的阶段 2 配置路径：命令行显式传入优先，
// 否则沿用配置文件（可能已被 PPSTORY_STAGE2_CONFIG 覆盖）的值；空串表示不启用阶段 2。
func stage2PathWithFlag(cfgValue, flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	return cfgValue
}
