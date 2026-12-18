// Package httpapi 提供 HTTP 接口层：路由、鉴权、幂等、统一响应。
package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/protocol"
	"github.com/ppstory/server/internal/service"
)

type api struct {
	auth     *service.AuthService
	farm     *service.FarmService
	orderSvc *service.OrderService
	shopSvc  *service.ShopService
	catalog  *game.Catalog
	gameCfg  gameRules
	logger   *slog.Logger
	maxBody  int64
	version  string
}

// gameRules catalog 接口下发的规则参数。
type gameRules struct {
	StealCooldownSeconds int                    `json:"steal_cooldown_seconds"`
	StealPerVisit        int                    `json:"steal_per_visit"`
	InitialPlots         int                    `json:"initial_plots"`
	MaxPlots             int                    `json:"max_plots"`
	OrderTTLSeconds      int                    `json:"order_ttl_seconds"`
	OrderRefillSeconds   int                    `json:"order_refill_interval_seconds"`
	OrderExpiringSoonSec int                    `json:"order_expiring_soon_seconds"`
	OpenOrderCount       int                    `json:"open_order_count"`
	PlotUnlocks          []domain.PlotUnlockDef `json:"plot_unlocks"`
	MaxLevel             int                    `json:"max_level"`
	Levels               []domain.LevelDef      `json:"levels"`
	OrderPoolRules       string                 `json:"order_pool_rules"`
	TutorialSteps        []domain.QuestStepDef  `json:"tutorial"`
	StarterXP            int64                  `json:"starter_xp"`
}

func writeJSON(w http.ResponseWriter, status int, env protocol.Envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(env)
}

func writeOK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, protocol.Envelope{
		Code:       protocol.CodeOK,
		Data:       data,
		ServerTime: time.Now().UnixMilli(),
	})
}

func writePage[T any](w http.ResponseWriter, items []T, total int) {
	writeOK(w, protocol.Page[T]{Items: items, Total: total})
}

func writeError(w http.ResponseWriter, logger *slog.Logger, err error) {
	se := service.AsError(err)
	if se.Code == protocol.CodeInternal && logger != nil {
		logger.Error("请求处理失败", "error", err)
	}
	env := protocol.Envelope{Code: se.Code, Msg: se.Msg, ServerTime: time.Now().UnixMilli()}
	writeJSON(w, se.Status, env)
}
