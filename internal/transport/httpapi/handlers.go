package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/ppstory/server/internal/service"
)

func (a *api) health(w http.ResponseWriter, r *http.Request) {
	writeOK(w, map[string]any{"status": "ok", "version": a.version, "revision": a.revision})
}

// catalogHandler 返回静态玩法数据与规则参数，客户端启动时拉取一次即可。
func (a *api) catalogHandler(w http.ResponseWriter, r *http.Request) {
	writeOK(w, map[string]any{
		"crops":  a.catalog.Crops(),
		"items":  a.catalog.Items(),
		"rules":  a.gameCfg,
		"server": map[string]any{"version": a.version, "revision": a.revision},
	})
}

func (a *api) guestLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceID string `json:"device_id"`
		Nickname string `json:"nickname"`
	}
	if err := a.decodeJSON(w, r, &req); err != nil {
		writeError(w, a.logger, err)
		return
	}
	acct, token, expiresAt, created, starterXP, err := a.auth.Login(r.Context(), req.DeviceID, req.Nickname)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	farm, err := a.farm.Snapshot(r.Context(), acct.ID)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, service.LoginResult{Token: token, ExpiresAt: expiresAt, Created: created, StarterXP: starterXP, Farm: farm})
}

func (a *api) logout(w http.ResponseWriter, r *http.Request) {
	a.auth.Logout(r.Context(), bearerToken(r))
	writeOK(w, map[string]any{"ok": true})
}

func (a *api) profile(w http.ResponseWriter, r *http.Request) {
	player, err := a.farm.Player(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, player)
}

func (a *api) myFarm(w http.ResponseWriter, r *http.Request) {
	view, err := a.farm.Snapshot(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, view)
}

// farmAidRecords 我被帮收/帮浇的记录，供农场页展示。
func (a *api) farmAidRecords(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, a.logger, service.InvalidParam("limit 必须是正整数"))
			return
		}
		limit = n
	}
	view, err := a.tribeSvc.FarmAidRecords(r.Context(), accountIDFrom(r.Context()), limit)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, view)
}

func (a *api) inventory(w http.ResponseWriter, r *http.Request) {
	items, err := a.farm.Inventory(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writePage(w, items, len(items))
}

// sell 仓库出售：只接受 item_id + qty，单价与总额全部由服务端按作物配置结算。
func (a *api) sell(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ItemID string `json:"item_id"`
		Qty    int    `json:"qty"`
	}
	if err := a.decodeJSON(w, r, &req); err != nil {
		writeError(w, a.logger, err)
		return
	}
	if req.ItemID == "" {
		writeError(w, a.logger, service.InvalidParam("item_id 不能为空"))
		return
	}
	result, err := a.farm.Sell(r.Context(), accountIDFrom(r.Context()), req.ItemID, req.Qty)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, result)
}

// players 返回四因子加权后的邻居推荐（策划 0.5.2）。客户端只按服务端顺序展示。
func (a *api) players(w http.ResponseWriter, r *http.Request) {
	items, err := a.farm.Neighbors(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writePage(w, items, len(items))
}

// refreshPlayers 手动刷新邻居列表：消耗当日配额（每日 4:00 重置），按当前田地状态重算。
func (a *api) refreshPlayers(w http.ResponseWriter, r *http.Request) {
	items, err := a.farm.RefreshNeighbors(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writePage(w, items, len(items))
}

func (a *api) plant(w http.ResponseWriter, r *http.Request) {
	index, err := pathInt(r, "index")
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	var req struct {
		CropID string `json:"crop_id"`
	}
	if err := a.decodeJSON(w, r, &req); err != nil {
		writeError(w, a.logger, err)
		return
	}
	result, err := a.farm.Plant(r.Context(), accountIDFrom(r.Context()), index, req.CropID)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, result)
}

func (a *api) unlockPlot(w http.ResponseWriter, r *http.Request) {
	index, err := pathInt(r, "index")
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	result, err := a.farm.UnlockPlot(r.Context(), accountIDFrom(r.Context()), index)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, result)
}

func (a *api) harvest(w http.ResponseWriter, r *http.Request) {
	index, err := pathInt(r, "index")
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	result, err := a.farm.Harvest(r.Context(), accountIDFrom(r.Context()), index)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, result)
}

func (a *api) visitFarm(w http.ResponseWriter, r *http.Request) {
	view, err := a.farm.Visit(r.Context(), accountIDFrom(r.Context()), r.PathValue("account_id"))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, view)
}

func (a *api) steal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PlotIndex *int `json:"plot_index"`
	}
	if err := a.decodeJSON(w, r, &req); err != nil {
		writeError(w, a.logger, err)
		return
	}
	if req.PlotIndex == nil || *req.PlotIndex < 0 {
		writeError(w, a.logger, service.InvalidParam("plot_index 不能为空"))
		return
	}
	result, err := a.farm.Steal(r.Context(), accountIDFrom(r.Context()), r.PathValue("account_id"), *req.PlotIndex)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, result)
}

// stealBatch 一键偷菜：请求体可空，偷哪几块、偷多少全由服务端按上限裁决。
func (a *api) stealBatch(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength != 0 {
		var req struct{}
		if err := a.decodeJSON(w, r, &req); err != nil {
			writeError(w, a.logger, err)
			return
		}
	}
	result, err := a.farm.StealBatch(r.Context(), accountIDFrom(r.Context()), r.PathValue("account_id"))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, result)
}

// careFarm 串门照顾：处理目标农场所有未处理且类型匹配的生长事件。请求体可空（等价 all）。
func (a *api) careFarm(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind string `json:"kind"`
	}
	if r.ContentLength != 0 {
		if err := a.decodeJSON(w, r, &req); err != nil {
			writeError(w, a.logger, err)
			return
		}
	}
	result, err := a.farm.Care(r.Context(), accountIDFrom(r.Context()), r.PathValue("account_id"), req.Kind)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, result)
}

func (a *api) stealRecords(w http.ResponseWriter, r *http.Request) {
	role := r.URL.Query().Get("role")
	if role == "" {
		role = "victim"
	}
	if role != "victim" && role != "thief" {
		writeError(w, a.logger, service.InvalidParam("role 仅支持 victim 或 thief"))
		return
	}
	items, err := a.farm.StealRecords(r.Context(), accountIDFrom(r.Context()), role, queryInt(r, "limit", 50))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writePage(w, items, len(items))
}

func (a *api) ordersHandler(w http.ResponseWriter, r *http.Request) {
	items, err := a.orderSvc.List(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writePage(w, items, len(items))
}

func (a *api) completeOrder(w http.ResponseWriter, r *http.Request) {
	result, err := a.orderSvc.Complete(r.Context(), accountIDFrom(r.Context()), r.PathValue("id"))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, result)
}

// seedShop 种子商店列表：只返回当前等级已解锁的作物种子，价格由服务端下发。
func (a *api) seedShop(w http.ResponseWriter, r *http.Request) {
	items, err := a.shopSvc.Seeds(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writePage(w, items, len(items))
}

// buySeeds 买种子：客户端只上报 crop_id 与数量，价格与校验全在服务端。
func (a *api) buySeeds(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CropID string `json:"crop_id"`
		Qty    int    `json:"qty"`
	}
	if err := a.decodeJSON(w, r, &req); err != nil {
		writeError(w, a.logger, err)
		return
	}
	if req.CropID == "" {
		writeError(w, a.logger, service.InvalidParam("crop_id 不能为空"))
		return
	}
	result, err := a.shopSvc.BuySeeds(r.Context(), accountIDFrom(r.Context()), req.CropID, req.Qty)
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, result)
}

// newbie 返回新手链进度，客户端只展示，发放由服务端结算。
func (a *api) newbie(w http.ResponseWriter, r *http.Request) {
	view, err := a.farm.Newbie(r.Context(), accountIDFrom(r.Context()))
	if err != nil {
		writeError(w, a.logger, err)
		return
	}
	writeOK(w, view)
}

func (a *api) decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, a.maxBody)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		return service.InvalidParam("请求体不是合法 JSON 或字段类型错误")
	}
	return nil
}

func pathInt(r *http.Request, name string) (int, error) {
	raw := r.PathValue(name)
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, service.InvalidParam("路径参数 %s 必须是整数", name)
	}
	return v, nil
}

func queryInt(r *http.Request, name string, fallback int) int {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}
