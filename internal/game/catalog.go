// Package game 提供静态玩法数据（作物、道具）与确定性结算算法。
package game

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"sort"

	"github.com/ppstory/server/internal/domain"
)

// Catalog 作物/道具目录，启动时一次性构建，运行期只读。
type Catalog struct {
	crops    map[string]domain.CropDef
	items    map[string]domain.ItemDef
	products map[string]domain.CropDef // 产物 item_id → 作物
	cropList []domain.CropDef
	itemList []domain.ItemDef
}

// NewCatalog 校验并构建目录。
func NewCatalog(crops []domain.CropDef, items []domain.ItemDef) (*Catalog, error) {
	if len(crops) == 0 {
		return nil, errors.New("catalog: 作物配置为空")
	}
	c := &Catalog{
		crops:    make(map[string]domain.CropDef, len(crops)),
		items:    make(map[string]domain.ItemDef, len(items)),
		products: make(map[string]domain.CropDef, len(crops)),
	}
	for _, def := range crops {
		if def.ID == "" || def.SeedItemID == "" || def.YieldItemID == "" {
			return nil, fmt.Errorf("catalog: 作物 %q 缺少 id/seed_item_id/yield_item_id", def.ID)
		}
		if def.GrowSeconds <= 0 || def.YieldMin <= 0 || def.YieldMax < def.YieldMin {
			return nil, fmt.Errorf("catalog: 作物 %s 的生长时间或产量区间非法", def.ID)
		}
		if _, dup := c.crops[def.ID]; dup {
			return nil, fmt.Errorf("catalog: 作物 id 重复: %s", def.ID)
		}
		if _, dup := c.products[def.YieldItemID]; dup {
			return nil, fmt.Errorf("catalog: 产物 item_id 重复: %s", def.YieldItemID)
		}
		c.crops[def.ID] = def
		c.products[def.YieldItemID] = def
		c.cropList = append(c.cropList, def)
	}
	for _, def := range items {
		if def.ID == "" {
			return nil, errors.New("catalog: 道具 id 为空")
		}
		if _, dup := c.items[def.ID]; dup {
			return nil, fmt.Errorf("catalog: 道具 id 重复: %s", def.ID)
		}
		c.items[def.ID] = def
		c.itemList = append(c.itemList, def)
	}
	sort.Slice(c.cropList, func(i, j int) bool { return c.cropList[i].ID < c.cropList[j].ID })
	sort.Slice(c.itemList, func(i, j int) bool { return c.itemList[i].ID < c.itemList[j].ID })
	return c, nil
}

// Crop 查询作物定义。
func (c *Catalog) Crop(id string) (domain.CropDef, bool) {
	def, ok := c.crops[id]
	return def, ok
}

// CropByProduct 按产物 item_id 反查作物，用于仓库出售定价。
func (c *Catalog) CropByProduct(itemID string) (domain.CropDef, bool) {
	def, ok := c.products[itemID]
	return def, ok
}

// Crops 返回作物列表副本。
func (c *Catalog) Crops() []domain.CropDef {
	return append([]domain.CropDef(nil), c.cropList...)
}

// Items 返回道具列表副本。
func (c *Catalog) Items() []domain.ItemDef {
	return append([]domain.ItemDef(nil), c.itemList...)
}

// ItemName 返回展示名，未配置时回退为 ID。
func (c *Catalog) ItemName(id string) string {
	if def, ok := c.items[id]; ok && def.Name != "" {
		return def.Name
	}
	return id
}

// Item 查询物品定义。
func (c *Catalog) Item(id string) (domain.ItemDef, bool) {
	def, ok := c.items[id]
	return def, ok
}

// SealedYield 在播种时封盘产量。使用账号+地块+播种时间作为种子，
// 保证同一茬无论何时收获、被偷几次，产量口径都一致。
// yield_min == yield_max 表示确定产量，直接返回该值，不做随机。
func SealedYield(seed string, def domain.CropDef) int {
	if def.YieldMax <= def.YieldMin {
		return def.YieldMin
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(seed))
	r := rand.New(rand.NewPCG(h.Sum64(), 0x9e3779b97f4a7c15))
	return def.YieldMin + r.IntN(def.YieldMax-def.YieldMin+1)
}

// OrderQtyModeLevelScaled 按等级现算下单量。
const OrderQtyModeLevelScaled = "level_scaled"

// 订单经济默认系数：与策划公式保持一致。
const (
	DefaultOrderLevelScaling = 0.12
	DefaultOrderCoinRate     = 1.6
	DefaultOrderExpRate      = 0.6
)

// roundPercent 计算 value×rate 并按百分比四舍五入（rate 为倍率，1.6 表示 160%）。
func roundPercent(value int64, rate float64) int64 {
	pct := int64(math.Round(rate * 100))
	return (2*value*pct + 100) / 200
}

// OrderQtyAt 按等级现算某作物的下单量（策划 0.5.2）：
//
//	Q = round(qty × (1 + growth × (Lv−1)))，再夹到 [orderQtyMin, orderQtyMax]
//
// qty 是 1 级的基线产量，growth 是每级增量系数（0.12）。
// 取整用百分比整数运算，避免浮点尾差导致 7.5 被算成 7。
func OrderQtyAt(base domain.OrderBaseQty, level int, growth float64) int {
	if base.Qty <= 0 {
		return 0
	}
	if level < 1 {
		level = 1
	}
	if growth <= 0 {
		growth = DefaultOrderLevelScaling
	}
	step := int64(math.Round(growth * 100))
	cur := 100 + step*int64(level-1)
	// (2·qty·cur + 100) / 200：四舍五入的整数写法。
	qty := int((2*int64(base.Qty)*cur + 100) / 200)
	if qty < base.OrderQtyMin {
		qty = base.OrderQtyMin
	}
	if base.OrderQtyMax > 0 && qty > base.OrderQtyMax {
		qty = base.OrderQtyMax
	}
	return qty
}

// OrderDraft 订单草稿：需求、金币与经验都在这里一次性算好。
type OrderDraft struct {
	Requirements []domain.ItemQty
	RewardCoins  int64
	RewardExp    int64
}

// OrderReward 按产物售价与作物经验封盘订单奖励（策划倍率：金币 1.6、经验 0.6）。
func OrderReward(def domain.CropDef, qty int, coinRate, expRate float64) (int64, int64) {
	if coinRate <= 0 {
		coinRate = DefaultOrderCoinRate
	}
	if expRate <= 0 {
		expRate = DefaultOrderExpRate
	}
	return roundPercent(int64(qty)*def.SellPrice, coinRate), roundPercent(int64(qty)*def.Exp, expRate)
}

// BuildOrder 生成单作物订单：一条需求 + 按数量封盘的奖励。
func (c *Catalog) BuildOrder(cropID string, qty int, coinRate, expRate float64) (OrderDraft, error) {
	def, ok := c.crops[cropID]
	if !ok {
		return OrderDraft{}, fmt.Errorf("catalog: 未知作物 %s", cropID)
	}
	if qty <= 0 {
		return OrderDraft{}, fmt.Errorf("catalog: 订单数量必须大于 0")
	}
	coins, exp := OrderReward(def, qty, coinRate, expRate)
	return OrderDraft{
		Requirements: []domain.ItemQty{{ItemID: def.YieldItemID, Qty: int64(qty)}},
		RewardCoins:  coins,
		RewardExp:    exp,
	}, nil
}

