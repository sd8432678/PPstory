package httpapi

import (
	"bytes"
	"context"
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
	"github.com/ppstory/server/internal/store"
	"github.com/ppstory/server/internal/store/memory"
)

type envelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func newTestAPI(t *testing.T) (*httptest.Server, *memory.Store) {
	t.Helper()
	catalog, err := game.NewCatalog(
		[]domain.CropDef{{
			ID: "wheat", Name: "小麦", SeedItemID: "wheat_seed", YieldItemID: "wheat",
			GrowSeconds: 1, YieldMin: 4, YieldMax: 4, SeedPrice: 6, SellPrice: 3, Exp: 1,
			UnlockLevel: 1,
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
		SlotCount: 3, RefreshHours: []int{0, 6, 12, 18}, Location: time.UTC,
		TTL: time.Hour, ExpiringSoon: 30 * time.Minute,
		Growth: 0.12, CoinRate: 1.6, ExpRate: 0.6, MaxOrdersPerCrop: 1,
		BaseQty: []domain.OrderBaseQty{{CropID: "wheat", Qty: 4, OrderQtyMin: 4, OrderQtyMax: 11}},
		Levels:  testLevels,
	})
	authSvc := service.NewAuthService(st, service.AccountDefaults{
		Coins: 100, InitialPlots: 6, MaxPlots: 24,
		InitialInventory: []domain.ItemQty{{ItemID: "wheat_seed", Qty: 5}},
		Levels:           testLevels,
	}, orderSvc, mc, time.Hour)
	farmSvc := service.NewFarmService(st, catalog, bus, service.FarmOptions{
		StealCooldown: 5 * time.Second, StealPerVisit: 1,
		Levels: testLevels, PlotUnlocks: testUnlocks,
		Neighbors: service.NeighborOptions{
			Location: time.UTC, MinAccountAgeSeconds: 0, LastLoginWithinSeconds: 7 * 24 * 3600,
			DailyStolenMax: 3, ExcludeDailyStolenMax: true,
			ValueWeight: 0.4, LevelGapWeight: 0.3, ActivityWeight: 0.2, FreshWeight: 0.1,
			ValueNormalizeCoins: 4000, LevelGapNormalizeLevel: 10,
			Activity24h: 1, Activity72h: 0.6, Activity7d: 0.2,
			FreshWindowSeconds: 7 * 24 * 3600, FreshNotStolen: 1,
			UnripeOnlyPenalty: 0.5, ResultCount: 20, ResetHour: 4, ManualRefreshPerDay: 1,
			FallbackTiers: []service.NeighborFallbackTier{{Tier: 1}, {Tier: 2}, {Tier: 3}, {Tier: 4}},
		},
	}, mc)

	router := NewRouter(Deps{
		Auth: authSvc, Farm: farmSvc, Orders: orderSvc, Catalog: catalog,
		Shop: service.NewShopService(st, catalog, bus, testLevels),
		Game: config.Game{
			StealCooldownSeconds: 5, StealPerVisit: 1, InitialPlots: 6, MaxPlots: 24,
			PlotUnlocks: testUnlocks, Levels: testLevels,
		},
		OrderCfg: config.Orders{
			SlotCount: 3, TTLSeconds: 3600, ExpiryWarningSeconds: 300, RefillIntervalSeconds: 600,
			RefreshMode: "absolute_hour", RefreshAtHours: []int{0, 6, 12, 18},
			RefreshTimezone: "Asia/Shanghai", MaxOrdersPerCrop: 1,
			CoinMultiplier: 1.6, XPMultiplier: 0.6,
		},
		SocialCfg:      config.Social{Neighbors: config.Neighbors{ResultCount: 20, ResetHour: 4, ManualRefreshPerDay: 1}},
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Version:        "test",
		AllowedOrigins: []string{"*"},
		MaxBodyBytes:   1 << 20,
		Idempotency:    mc,
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv, st
}

var testLevels = []domain.LevelDef{
	{Level: 1, CumulativeXP: 0, PlotCap: 6},
	{Level: 2, CumulativeXP: 200, PlotCap: 6},
	{Level: 3, CumulativeXP: 450, PlotCap: 8},
	{Level: 4, CumulativeXP: 760, PlotCap: 8},
	{Level: 5, CumulativeXP: 1150, PlotCap: 10},
	{Level: 6, CumulativeXP: 1640, PlotCap: 10},
	{Level: 7, CumulativeXP: 2250, PlotCap: 12},
	{Level: 8, CumulativeXP: 3015, PlotCap: 12},
	{Level: 9, CumulativeXP: 3970, PlotCap: 14},
	{Level: 10, CumulativeXP: 5160, PlotCap: 14},
	{Level: 11, CumulativeXP: 6650, PlotCap: 16},
	{Level: 12, CumulativeXP: 8515, PlotCap: 18},
	{Level: 13, CumulativeXP: 10845, PlotCap: 20},
	{Level: 14, CumulativeXP: 13755, PlotCap: 22},
	{Level: 15, CumulativeXP: 17395, PlotCap: 24},
	{Level: 16, CumulativeXP: 21940, PlotCap: 24},
}

var testUnlocks = []domain.PlotUnlockDef{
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
	srv, st := newTestAPI(t)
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
	unlocked := 0
	for _, plot := range login.Farm.Plots {
		if plot.Unlocked {
			unlocked++
		}
	}
	if unlocked != 6 {
		t.Fatalf("初始应解锁 6 块，实际 %d", unlocked)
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

	// 同一 key 换 body：服务端按首次请求执行一次并原样重放，不返回 2014，也不会执行第二个 body。
	status3, env3 := doRequest(t, http.MethodPost, base+"/api/v1/farm/plots/1/plant", token, "plant-key-mixed", map[string]string{"crop_id": "wheat"})
	status4, env4 := doRequest(t, http.MethodPost, base+"/api/v1/farm/plots/1/plant", token, "plant-key-mixed", map[string]string{"crop_id": "carrot"})
	if status3 != http.StatusOK || env3.Code != 0 || status4 != http.StatusOK || env4.Code != 0 {
		t.Fatalf("同 key 不同 body 应重放首次成功结果: %d/%d code=%d/%d", status3, status4, env3.Code, env4.Code)
	}
	if !bytes.Equal(env3.Data, env4.Data) {
		t.Fatal("同 key 不同 body 应返回首次结果，不应重新执行")
	}
	_, farmEnv = doRequest(t, http.MethodGet, base+"/api/v1/farm", token, "", nil)
	farm = decodeData[service.FarmView](t, farmEnv)
	if farm.Plots[1].CropID != "wheat" {
		t.Fatalf("第二个 body 不应生效，plot1 应仍是首次的 wheat，实际 %s", farm.Plots[1].CropID)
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

	// 仓库出售：单价全部由服务端按作物配置结算，小麦 3 金币/个。
	status, env = doRequest(t, http.MethodPost, base+"/api/v1/warehouse/sell", token, "sell-key-1",
		map[string]any{"item_id": "wheat", "qty": 2})
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("出售失败: status=%d code=%d msg=%s", status, env.Code, env.Msg)
	}
	sold := decodeData[service.ActionResult](t, env)
	if sold.Sold == nil || sold.Sold.UnitPrice != 3 || sold.Sold.Coins != 6 {
		t.Fatalf("出售结算异常: %+v", sold.Sold)
	}
	if qtyOf(sold.Inventory, "wheat") != 2 {
		t.Fatalf("出售后小麦应剩 2，实际 %d", qtyOf(sold.Inventory, "wheat"))
	}

	// 超出库存出售应返回 1006，且不扣物品。
	status, env = doRequest(t, http.MethodPost, base+"/api/v1/warehouse/sell", token, "sell-key-2",
		map[string]any{"item_id": "wheat", "qty": 99})
	if status != http.StatusBadRequest || env.Code != 1006 {
		t.Fatalf("超库存出售应返回 400/1006: status=%d code=%d", status, env.Code)
	}

	// 种子商店：列表只含已解锁作物，购买价格由服务端下发。
	status, env = doRequest(t, http.MethodGet, base+"/api/v1/shop/seeds", token, "", nil)
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("商店列表失败: status=%d code=%d", status, env.Code)
	}
	shopList := decodeData[struct {
		Items []service.SeedOffer `json:"items"`
		Total int                 `json:"total"`
	}](t, env)
	if shopList.Total != 1 || len(shopList.Items) != 1 || shopList.Items[0].Price != 6 {
		t.Fatalf("Lv1 商店应只有小麦种子（6 金币）: %+v", shopList)
	}

	status, env = doRequest(t, http.MethodPost, base+"/api/v1/shop/seeds/buy", token, "shop-key-1",
		map[string]any{"crop_id": "wheat", "qty": 3})
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("购买种子失败: status=%d code=%d", status, env.Code)
	}
	bought := decodeData[service.ActionResult](t, env)
	if bought.Bought == nil || bought.Bought.UnitPrice != 6 || bought.Bought.Cost != 18 {
		t.Fatalf("购买结算异常: %+v", bought.Bought)
	}

	status, env = doRequest(t, http.MethodPost, base+"/api/v1/shop/seeds/buy", token, "shop-key-2",
		map[string]any{"crop_id": "wheat", "qty": 0})
	if status != http.StatusBadRequest || env.Code != 1001 {
		t.Fatalf("非法数量应返回 400/1001: status=%d code=%d", status, env.Code)
	}

	status, env = doRequest(t, http.MethodPost, base+"/api/v1/shop/seeds/buy", token, "shop-key-3",
		map[string]any{"crop_id": "wheat", "qty": 1000})
	if status != http.StatusBadRequest || env.Code != 1008 {
		t.Fatalf("金币不足应返回 400/1008: status=%d code=%d", status, env.Code)
	}

	// 第 7 块解锁：等级不足 → 提升后解锁 → 幂等重放不重复扣费。
	status, env = doRequest(t, http.MethodPost, base+"/api/v1/farm/plots/6/unlock", token, "unlock-key-pre", nil)
	if status != http.StatusForbidden || env.Code != 1003 {
		t.Fatalf("等级不足解锁应返回 403/1003: status=%d code=%d", status, env.Code)
	}
	if err := st.Update(context.Background(), func(tx store.Tx) error {
		a, err := tx.Account(context.Background(), accountID)
		if err != nil {
			return err
		}
		// 等级只由累计 XP 决定：450 XP = 3 级。
		a.Exp = 450
		a.Level = 3
		a.Coins = 500
		return nil
	}); err != nil {
		t.Fatalf("准备账号失败: %v", err)
	}
	status, env = doRequest(t, http.MethodPost, base+"/api/v1/farm/plots/6/unlock", token, "unlock-key-1", nil)
	if status != http.StatusOK || env.Code != 0 {
		t.Fatalf("解锁失败: status=%d code=%d msg=%s", status, env.Code, env.Msg)
	}
	unlockedResult := decodeData[service.ActionResult](t, env)
	if unlockedResult.Cost != 300 || unlockedResult.Player.Coins != 200 || unlockedResult.Player.PlotCount != 7 {
		t.Fatalf("解锁结算异常: %+v", unlockedResult)
	}
	_, replayUnlock := doRequest(t, http.MethodPost, base+"/api/v1/farm/plots/6/unlock", token, "unlock-key-1", nil)
	if !bytes.Equal(env.Data, replayUnlock.Data) {
		t.Fatal("解锁幂等重放结果不一致")
	}
	_, profileEnv := doRequest(t, http.MethodGet, base+"/api/v1/profile", token, "", nil)
	profile := decodeData[service.PlayerView](t, profileEnv)
	if profile.Coins != 200 {
		t.Fatalf("幂等重放导致重复扣费: coins=%d", profile.Coins)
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
