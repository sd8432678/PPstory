package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	cachememory "github.com/ppstory/server/internal/cache/memory"
	"github.com/ppstory/server/internal/config"
	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/events"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/service"
	"github.com/ppstory/server/internal/store/memory"
)

type envelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func newTestAPI(t *testing.T) *httptest.Server {
	t.Helper()
	catalog, err := game.NewCatalog(
		[]domain.CropDef{{
			ID: "wheat", Name: "小麦", SeedItemID: "wheat_seed", YieldItemID: "wheat",
			GrowSeconds: 1, YieldMin: 4, YieldMax: 4, UnlockLevel: 1, OrderQtyMin: 1, OrderQtyMax: 2,
		}},
		[]domain.ItemDef{
			{ID: "wheat_seed", Name: "小麦种子", Type: "seed"},
			{ID: "wheat", Name: "小麦", Type: "product"},
		},
	)
	if err != nil {
		t.Fatalf("构建目录失败: %v", err)
	}
	st := memory.New()
	mc := cachememory.New()
	bus := events.NewBus()
	orderSvc := service.NewOrderService(st, catalog, bus, service.OrderOptions{
		OpenCount: 3, TTL: time.Hour, QtyMin: 1, QtyMax: 2,
		RewardCoinsMin: 50, RewardCoinsMax: 50, RewardExp: 10,
	})
	authSvc := service.NewAuthService(st, service.AccountDefaults{
		Coins: 100, InitialPlots: 24, MaxPlots: 24,
		InitialInventory: []domain.ItemQty{{ItemID: "wheat_seed", Qty: 5}},
	}, orderSvc, mc, time.Hour)
	farmSvc := service.NewFarmService(st, catalog, bus, service.FarmOptions{StealCooldown: 5 * time.Second, StealPerVisit: 1}, mc)

	router := NewRouter(Deps{
		Auth: authSvc, Farm: farmSvc, Orders: orderSvc, Catalog: catalog,
		Game: config.Game{
			StealCooldownSeconds: 5, StealPerVisit: 1, InitialPlots: 24, MaxPlots: 24,
			OrderTTLSeconds: 3600, OpenOrderCount: 3,
		},
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Version:        "test",
		AllowedOrigins: []string{"*"},
		MaxBodyBytes:   1 << 20,
		Idempotency:    mc,
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv
}

func doRequest(t *testing.T, method, url, token, idemKey string, body any) (int, envelope) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读取响应失败: %v", err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("响应不是合法 JSON: %s", raw)
	}
	return resp.StatusCode, env
}

func decodeData[T any](t *testing.T, env envelope) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(env.Data, &out); err != nil {
		t.Fatalf("解析 data 失败: %v", err)
	}
	return out
}

type loginData struct {
	Token   string           `json:"token"`
	Created bool             `json:"created"`
	Farm    service.FarmView `json:"farm"`
}

func TestHTTPFlowAndIdempotency(t *testing.T) {
	srv := newTestAPI(t)
	base := srv.URL

	status, env := doRequest(t, http.MethodPost, base+"/api/v1/auth/guest", "", "", map[string]string{
		"device_id": "device-http-1",
	})
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("游客登录失败: status=%d code=%d msg=%s", status, env.Code, env.Msg)
	}
	login := decodeData[loginData](t, env)
	if login.Token == "" || !login.Created {
		t.Fatalf("登录返回异常: %+v", login)
	}
	if len(login.Farm.Plots) != 24 || login.Farm.Player.Coins != 100 {
		t.Fatalf("初始农场异常: plots=%d coins=%d", len(login.Farm.Plots), login.Farm.Player.Coins)
	}
	token := login.Token
	accountID := login.Farm.Player.ID

	// 未带令牌应返回 401。
	status, env = doRequest(t, http.MethodGet, base+"/api/v1/farm", "", "", nil)
	if status != http.StatusUnauthorized || env.Code != 1002 {
		t.Fatalf("未登录访问应被拒绝: status=%d code=%d", status, env.Code)
	}

	// 目录接口无需登录。
	status, env = doRequest(t, http.MethodGet, base+"/api/v1/catalog", "", "", nil)
	if status != http.StatusOK || env.Code != 0 || len(env.Data) == 0 {
		t.Fatalf("目录接口异常: status=%d code=%d", status, env.Code)
	}

	// 同一 Idempotency-Key 重复播种只应消耗一次种子。
	status1, env1 := doRequest(t, http.MethodPost, base+"/api/v1/farm/plots/0/plant", token, "plant-key-1", map[string]string{"crop_id": "wheat"})
	status2, env2 := doRequest(t, http.MethodPost, base+"/api/v1/farm/plots/0/plant", token, "plant-key-1", map[string]string{"crop_id": "wheat"})
	if status1 != http.StatusOK || status2 != http.StatusOK {
		t.Fatalf("播种失败: %d/%d code=%d", status1, status2, env1.Code)
	}
	if !bytes.Equal(env1.Data, env2.Data) {
		t.Fatal("幂等重放应返回完全一致的结果")
	}
	_, farmEnv := doRequest(t, http.MethodGet, base+"/api/v1/farm", token, "", nil)
	farm := decodeData[service.FarmView](t, farmEnv)
	if qtyOf(farm.Inventory, "wheat_seed") != 4 {
		t.Fatalf("重复请求导致种子被多扣: %d", qtyOf(farm.Inventory, "wheat_seed"))
	}

	// 冷却后再收获；同一 key 重放不重复发奖。
	time.Sleep(1100 * time.Millisecond)
	status, env = doRequest(t, http.MethodPost, base+"/api/v1/farm/plots/0/harvest", token, "harvest-key-1", nil)
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("收获失败: status=%d code=%d msg=%s", status, env.Code, env.Msg)
	}
	harvested := decodeData[service.ActionResult](t, env)
	if len(harvested.Gained) != 1 || harvested.Gained[0].Qty != 4 {
		t.Fatalf("收获产出错误: %+v", harvested.Gained)
	}
	_, replayEnv := doRequest(t, http.MethodPost, base+"/api/v1/farm/plots/0/harvest", token, "harvest-key-1", nil)
	if !bytes.Equal(env.Data, replayEnv.Data) {
		t.Fatal("收获幂等重放结果不一致")
	}
	status, env = doRequest(t, http.MethodPost, base+"/api/v1/farm/plots/0/harvest", token, "", nil)
	if status != http.StatusConflict || env.Code != 1005 {
		t.Fatalf("空地块收获应返回 409/1005: status=%d code=%d", status, env.Code)
	}

	// 不能偷自己。
	status, env = doRequest(t, http.MethodPost, base+"/api/v1/farms/"+accountID+"/steal", token, "steal-self-1", map[string]int{"plot_index": 0})
	if status != http.StatusForbidden || env.Code != 1003 {
		t.Fatalf("偷自己应被拒绝: status=%d code=%d", status, env.Code)
	}

	// 订单列表初始 3 条。
	_, ordersEnv := doRequest(t, http.MethodGet, base+"/api/v1/orders", token, "", nil)
	orders := decodeData[struct {
		Items []service.OrderView `json:"items"`
		Total int                 `json:"total"`
	}](t, ordersEnv)
	if orders.Total != 3 {
		t.Fatalf("初始订单数量错误: %d", orders.Total)
	}
}

func qtyOf(items []service.InventoryItem, itemID string) int64 {
	for _, item := range items {
		if item.ItemID == itemID {
			return item.Qty
		}
	}
	return 0
}
