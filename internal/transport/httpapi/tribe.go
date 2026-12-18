package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/service"
)

func parseTribeID(raw string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimPrefix(raw, "tribe_"), 10, 64)
	return id, err == nil && id > 0
}

// tribeOverview GET /api/v1/tribe
func (a *api) tribeOverview(w http.ResponseWriter, r *http.Request) {
	v, err := a.tribeSvc.Overview(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeList GET /api/v1/tribes
func (a *api) tribeList(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, total, err := a.tribeSvc.List(r.Context(), r.URL.Query().Get("name"), limit)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writePage(w, items, total)
}

// tribeCreate POST /api/v1/tribe/create
func (a *api) tribeCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Tag  string `json:"tag"`
	}
	if err := a.decodeJSON(w, r, &req); err != nil {
		writeError(w, a.logger, err)
		return
	}
	v, err := a.tribeSvc.Create(r.Context(), accountIDFrom(r.Context()), req.Name, req.Tag)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeJoin POST /api/v1/tribes/{id}/join
func (a *api) tribeJoin(w http.ResponseWriter, r *http.Request) {
	id, ok := parseTribeID(r.PathValue("id"))
	if !ok {
		writeError(w, a.logger, service.InvalidParam("部落 ID 非法"))
		return
	}
	v, err := a.tribeSvc.Join(r.Context(), accountIDFrom(r.Context()), id)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeLeave POST /api/v1/tribe/leave
func (a *api) tribeLeave(w http.ResponseWriter, r *http.Request) {
	if err := a.tribeSvc.Leave(r.Context(), accountIDFrom(r.Context())); err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, map[string]any{"in_tribe": false})
}

// tribeDisband POST /api/v1/tribe/disband
func (a *api) tribeDisband(w http.ResponseWriter, r *http.Request) {
	if err := a.tribeSvc.Disband(r.Context(), accountIDFrom(r.Context())); err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, map[string]any{"in_tribe": false})
}

// tribeTransfer POST /api/v1/tribe/transfer
func (a *api) tribeTransfer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccountID string `json:"account_id"`
	}
	if err := a.decodeJSON(w, r, &req); err != nil {
		writeError(w, a.logger, err)
		return
	}
	if err := a.tribeSvc.Transfer(r.Context(), accountIDFrom(r.Context()), req.AccountID); err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, map[string]any{"ok": true})
}

// tribeKick POST /api/v1/tribe/kick
func (a *api) tribeKick(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccountID string `json:"account_id"`
	}
	if err := a.decodeJSON(w, r, &req); err != nil {
		writeError(w, a.logger, err)
		return
	}
	count, err := a.tribeSvc.Kick(r.Context(), accountIDFrom(r.Context()), req.AccountID)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, map[string]any{"account_id": req.AccountID, "member_count": count})
}

// tribeMembers GET /api/v1/tribe/members
func (a *api) tribeMembers(w http.ResponseWriter, r *http.Request) {
	v, err := a.tribeSvc.Members(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeAid GET /api/v1/tribe/aid
func (a *api) tribeAid(w http.ResponseWriter, r *http.Request) {
	v, err := a.tribeSvc.Aid(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeAidParse 解析互助写请求：target_account_id 必填，plot_index 由各接口决定是否必填。
func (a *api) tribeAidParse(w http.ResponseWriter, r *http.Request, needPlot bool) (string, int, bool) {
	var req struct {
		TargetAccountID string `json:"target_account_id"`
		PlotIndex       *int   `json:"plot_index"`
	}
	if err := a.decodeJSON(w, r, &req); err != nil {
		writeError(w, a.logger, err)
		return "", 0, false
	}
	if req.TargetAccountID == "" {
		writeError(w, a.logger, service.InvalidParam("target_account_id 不能为空"))
		return "", 0, false
	}
	if needPlot && (req.PlotIndex == nil || *req.PlotIndex < 0) {
		writeError(w, a.logger, service.InvalidParam("plot_index 不能为空"))
		return "", 0, false
	}
	plotIndex := -1
	if req.PlotIndex != nil {
		plotIndex = *req.PlotIndex
	}
	return req.TargetAccountID, plotIndex, true
}

// tribeAidHarvest POST /api/v1/tribe/aid/harvest
func (a *api) tribeAidHarvest(w http.ResponseWriter, r *http.Request) {
	targetID, plotIndex, ok := a.tribeAidParse(w, r, true)
	if !ok {
		return
	}
	v, err := a.tribeSvc.HarvestAid(r.Context(), accountIDFrom(r.Context()), targetID, plotIndex)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeAidWater POST /api/v1/tribe/aid/water
func (a *api) tribeAidWater(w http.ResponseWriter, r *http.Request) {
	targetID, plotIndex, ok := a.tribeAidParse(w, r, true)
	if !ok {
		return
	}
	v, err := a.tribeSvc.WaterAid(r.Context(), accountIDFrom(r.Context()), targetID, plotIndex)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeAidGuard POST /api/v1/tribe/aid/guard
func (a *api) tribeAidGuard(w http.ResponseWriter, r *http.Request) {
	targetID, _, ok := a.tribeAidParse(w, r, false)
	if !ok {
		return
	}
	v, err := a.tribeSvc.GuardAid(r.Context(), accountIDFrom(r.Context()), targetID)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeOrders GET /api/v1/tribe/orders
func (a *api) tribeOrders(w http.ResponseWriter, r *http.Request) {
	v, err := a.tribeSvc.Orders(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeDeliver POST /api/v1/tribe/orders/{id}/deliver
func (a *api) tribeDeliver(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ItemID string `json:"item_id"`
		Qty    int64  `json:"qty"`
		Items  []struct {
			ItemID string `json:"item_id"`
			Qty    int64  `json:"qty"`
		} `json:"items"`
	}
	if err := a.decodeJSON(w, r, &req); err != nil {
		writeError(w, a.logger, err)
		return
	}
	items := make([]domain.ItemQty, 0, len(req.Items)+1)
	if req.ItemID != "" {
		items = append(items, domain.ItemQty{ItemID: req.ItemID, Qty: req.Qty})
	}
	for _, it := range req.Items {
		items = append(items, domain.ItemQty{ItemID: it.ItemID, Qty: it.Qty})
	}
	v, err := a.tribeSvc.Deliver(r.Context(), accountIDFrom(r.Context()), r.PathValue("id"), items)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeWarehouse GET /api/v1/tribe/warehouse
func (a *api) tribeWarehouse(w http.ResponseWriter, r *http.Request) {
	v, err := a.tribeSvc.Warehouse(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeDeposit POST /api/v1/tribe/warehouse/deposit
func (a *api) tribeDeposit(w http.ResponseWriter, r *http.Request) { a.tribeWarehouseOp(w, r, false) }

// tribeWithdraw POST /api/v1/tribe/warehouse/withdraw
func (a *api) tribeWithdraw(w http.ResponseWriter, r *http.Request) { a.tribeWarehouseOp(w, r, true) }

func (a *api) tribeWarehouseOp(w http.ResponseWriter, r *http.Request, withdraw bool) {
	var req struct {
		ItemID string `json:"item_id"`
		Qty    int64  `json:"qty"`
	}
	if err := a.decodeJSON(w, r, &req); err != nil {
		writeError(w, a.logger, err)
		return
	}
	var (
		v   *service.TribeWarehouseResultView
		err error
	)
	if withdraw {
		v, err = a.tribeSvc.Withdraw(r.Context(), accountIDFrom(r.Context()), req.ItemID, req.Qty)
	} else {
		v, err = a.tribeSvc.Deposit(r.Context(), accountIDFrom(r.Context()), req.ItemID, req.Qty)
	}
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}

// tribeWarehouseLogs GET /api/v1/tribe/warehouse/logs
func (a *api) tribeWarehouseLogs(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	v, err := a.tribeSvc.Logs(r.Context(), accountIDFrom(r.Context()), limit, r.URL.Query().Get("before_id"))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, v)
}
