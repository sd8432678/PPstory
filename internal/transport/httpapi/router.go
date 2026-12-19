package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/ppstory/server/internal/cache"
	"github.com/ppstory/server/internal/config"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/service"
)

// Deps 路由依赖。
type Deps struct {
	Auth             *service.AuthService
	Farm             *service.FarmService
	Orders           *service.OrderService
	Shop             *service.ShopService
	Tribe            *service.TribeService
	Catalog          *game.Catalog
	Game             config.Game
	OrderCfg         config.Orders
	SocialCfg        config.Social
	Logger           *slog.Logger
	Version          string
	Revision         string
	AllowedOrigins   []string
	MaxBodyBytes     int64
	Idempotency      cache.IdempotencyStore
	WebSocketHandler http.Handler
}

// NewRouter 组装 HTTP 路由。
func NewRouter(d Deps) http.Handler {
	a := &api{
		auth:     d.Auth,
		farm:     d.Farm,
		orderSvc: d.Orders,
		shopSvc:  d.Shop,
		tribeSvc: d.Tribe,
		catalog:  d.Catalog,
		gameCfg: gameRules{
			StealCooldownSeconds: d.Game.StealCooldownSeconds,
			StealPerVisit:        d.Game.StealPerVisit,
			InitialPlots:         d.Game.InitialPlots,
			MaxPlots:             d.Game.MaxPlots,
			OrderTTLSeconds:      d.OrderCfg.TTLSeconds,
			OrderRefillSeconds:   d.OrderCfg.RefillIntervalSeconds,
			OrderExpiringSoonSec: d.OrderCfg.ExpiryWarningSeconds,
			OpenOrderCount:       d.OrderCfg.SlotCount,
			OrderRefreshMode:     d.OrderCfg.RefreshMode,
			OrderRefreshAtHours:  d.OrderCfg.RefreshAtHours,
			OrderRefreshTimezone: d.OrderCfg.RefreshTimezone,
			OrderMaxPerCrop:      d.OrderCfg.MaxOrdersPerCrop,
			OrderCoinMultiplier:  d.OrderCfg.CoinMultiplier,
			OrderXPMultiplier:    d.OrderCfg.XPMultiplier,
			NeighborResultCount:  d.SocialCfg.Neighbors.ResultCount,
			NeighborResetHour:    d.SocialCfg.Neighbors.ResetHour,
			NeighborRefreshDaily: d.SocialCfg.Neighbors.ManualRefreshPerDay,
			PlotUnlocks:          d.Game.PlotUnlocks,
			MaxLevel:             len(d.Game.Levels),
			Levels:               d.Game.Levels,
			TutorialSteps:        d.Game.Tutorial.Steps,
			StarterXP:            d.Game.Tutorial.StarterXP,
		},
		logger:   d.Logger,
		maxBody:  d.MaxBodyBytes,
		version:  d.Version,
		revision: d.Revision,
	}
	if a.maxBody <= 0 {
		a.maxBody = 1 << 20
	}

	idem := newIdempotency(d.Idempotency, 10*time.Minute)
	auth := func(h http.HandlerFunc) http.Handler { return a.requireAuth(h) }
	idemAuth := func(h http.HandlerFunc) http.Handler { return a.requireAuth(idem.Middleware(h)) }

	mux := http.NewServeMux()
	// 公开接口
	mux.HandleFunc("GET /healthz", a.health)
	mux.HandleFunc("GET /api/v1/catalog", a.catalogHandler)
	mux.HandleFunc("POST /api/v1/auth/guest", a.guestLogin)
	// 需要登录
	mux.Handle("POST /api/v1/auth/logout", auth(a.logout))
	mux.Handle("GET /api/v1/profile", auth(a.profile))
	mux.Handle("GET /api/v1/farm", auth(a.myFarm))
	mux.Handle("GET /api/v1/inventory", auth(a.inventory))
	mux.Handle("POST /api/v1/warehouse/sell", idemAuth(a.sell))
	mux.Handle("GET /api/v1/players", auth(a.players))
	mux.Handle("POST /api/v1/players/refresh", idemAuth(a.refreshPlayers))
	mux.Handle("GET /api/v1/farms/{account_id}", auth(a.visitFarm))
	mux.Handle("GET /api/v1/steals", auth(a.stealRecords))
	mux.Handle("GET /api/v1/orders", auth(a.ordersHandler))
	mux.Handle("GET /api/v1/newbie", auth(a.newbie))
	mux.Handle("GET /api/v1/shop/seeds", auth(a.seedShop))
	mux.Handle("POST /api/v1/shop/seeds/buy", idemAuth(a.buySeeds))
	// 写接口：鉴权 + 幂等
	mux.Handle("POST /api/v1/farm/plots/{index}/plant", idemAuth(a.plant))
	mux.Handle("POST /api/v1/farm/plots/{index}/unlock", idemAuth(a.unlockPlot))
	mux.Handle("POST /api/v1/farm/plots/{index}/harvest", idemAuth(a.harvest))
	mux.Handle("POST /api/v1/farms/{account_id}/steal", idemAuth(a.steal))
	mux.Handle("POST /api/v1/farms/{account_id}/steal/batch", idemAuth(a.stealBatch))
	mux.Handle("POST /api/v1/farms/{account_id}/care", idemAuth(a.careFarm))
	mux.Handle("POST /api/v1/orders/{id}/complete", idemAuth(a.completeOrder))

	if d.Tribe != nil {
		// 阶段 2 A 批：部落 CRUD、每日次数、周订单、仓库。
		mux.Handle("GET /api/v1/tribe", auth(a.tribeOverview))
		mux.Handle("GET /api/v1/tribes", auth(a.tribeList))
		mux.Handle("GET /api/v1/tribe/members", auth(a.tribeMembers))
		mux.Handle("GET /api/v1/tribe/aid", auth(a.tribeAid))
		mux.Handle("GET /api/v1/farms/me/aid-records", auth(a.farmAidRecords))
		mux.Handle("POST /api/v1/tribe/aid/harvest", idemAuth(a.tribeAidHarvest))
		mux.Handle("POST /api/v1/tribe/aid/water", idemAuth(a.tribeAidWater))
		mux.Handle("POST /api/v1/tribe/aid/guard", idemAuth(a.tribeAidGuard))
		mux.Handle("GET /api/v1/tribe/orders", auth(a.tribeOrders))
		mux.Handle("GET /api/v1/tribe/warehouse", auth(a.tribeWarehouse))
		mux.Handle("GET /api/v1/tribe/warehouse/logs", auth(a.tribeWarehouseLogs))

		mux.Handle("POST /api/v1/tribe/create", idemAuth(a.tribeCreate))
		mux.Handle("POST /api/v1/tribes/{id}/join", idemAuth(a.tribeJoin))
		mux.Handle("POST /api/v1/tribe/leave", idemAuth(a.tribeLeave))
		mux.Handle("POST /api/v1/tribe/disband", idemAuth(a.tribeDisband))
		mux.Handle("POST /api/v1/tribe/transfer", idemAuth(a.tribeTransfer))
		mux.Handle("POST /api/v1/tribe/kick", idemAuth(a.tribeKick))
		mux.Handle("POST /api/v1/tribe/orders/{id}/deliver", idemAuth(a.tribeDeliver))
		mux.Handle("POST /api/v1/tribe/warehouse/deposit", idemAuth(a.tribeDeposit))
		mux.Handle("POST /api/v1/tribe/warehouse/withdraw", idemAuth(a.tribeWithdraw))
	}

	if d.WebSocketHandler != nil {
		mux.Handle("GET /ws", d.WebSocketHandler)
	}
	return cors(d.AllowedOrigins, a.logRequests(a.recoverPanic(mux)))
}
