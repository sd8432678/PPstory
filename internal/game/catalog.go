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
	cropList []domain.CropDef
	itemList []domain.ItemDef
}

// NewCatalog 校验并构建目录。
func NewCatalog(crops []domain.CropDef, items []domain.ItemDef) (*Catalog, error) {
	if len(crops) == 0 {
		return nil, errors.New("catalog: 作物配置为空")
	}
	c := &Catalog{
		crops: make(map[string]domain.CropDef, len(crops)),
		items: make(map[string]domain.ItemDef, len(items)),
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
		c.crops[def.ID] = def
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

// OrderOptions 订单生成口径。
type OrderOptions struct {
	// QuantityMode 下单量算法，当前仅支持 level_scaled。
	QuantityMode string
	// LevelScaling 每级增量系数，默认 0.12。
	LevelScaling float64
	// CoinRate 订单金币倍率（相对产物售价），默认 1.6。
	CoinRate float64
	// ExpRate 订单经验倍率（相对单次收获经验），默认 0.6。
	ExpRate float64
}

// OrderQtyModeLevelScaled 按等级现算下单量。
const OrderQtyModeLevelScaled = "level_scaled"

// OrderQty 按等级现算某作物的下单量：
//
//	Q = round(qty_base × (1 + scaling × (Lv−1)))，再夹到 [order_qty_min, order_qty_max]
//
// qty_base 由 order_qty_min 反解（保证解锁等级时正好等于下界）：
//
//	qty_base = order_qty_min / (1 + scaling × (unlock_level−1))
func OrderQty(def domain.CropDef, level int, scaling float64) int {
	if def.OrderQtyMin <= 0 {
		return 0
	}
	if level < def.UnlockLevel {
		level = def.UnlockLevel
	}
	if scaling <= 0 {
		scaling = 0.12
	}
	base := float64(def.OrderQtyMin) / (1 + scaling*float64(def.UnlockLevel-1))
	qty := int(math.Round(base * (1 + scaling*float64(level-1))))
	if qty < def.OrderQtyMin {
		qty = def.OrderQtyMin
	}
	if def.OrderQtyMax > 0 && qty > def.OrderQtyMax {
		qty = def.OrderQtyMax
	}
	return qty
}

// OrderDraft 订单草稿：需求、金币与经验都在这里一次性算好。
type OrderDraft struct {
	Requirements []domain.ItemQty
	RewardCoins  int64
	RewardExp    int64
}

// BuildOrder 按玩家等级生成一个订单：随机挑 1~2 种当前等级已解锁的作物，
// 下单量按 OrderQty 现算，奖励按产物售价与作物经验封盘。
func (c *Catalog) BuildOrder(level int, opts OrderOptions) (OrderDraft, error) {
	if opts.QuantityMode == "" {
		opts.QuantityMode = OrderQtyModeLevelScaled
	}
	if opts.QuantityMode != OrderQtyModeLevelScaled {
		return OrderDraft{}, fmt.Errorf("catalog: 不支持的订单数量模式: %s", opts.QuantityMode)
	}
	available := make([]domain.CropDef, 0, len(c.cropList))
	for _, def := range c.cropList {
		if def.UnlockLevel <= level && def.OrderQtyMin > 0 {
			available = append(available, def)
		}
	}
	if len(available) == 0 {
		return OrderDraft{}, fmt.Errorf("catalog: 等级 %d 没有可下单的作物", level)
	}
	n := 1 + rand.IntN(2)
	if n > len(available) {
		n = len(available)
	}
	perm := rand.Perm(len(available))
	draft := OrderDraft{Requirements: make([]domain.ItemQty, 0, n)}
	for _, idx := range perm[:n] {
		def := available[idx]
		qty := OrderQty(def, level, opts.LevelScaling)
		if qty <= 0 {
			continue
		}
		draft.Requirements = append(draft.Requirements, domain.ItemQty{ItemID: def.YieldItemID, Qty: int64(qty)})
		draft.RewardCoins += int64(math.Round(float64(qty) * float64(def.SellPrice) * opts.CoinRate))
		draft.RewardExp += int64(math.Round(float64(qty) * float64(def.Exp) * opts.ExpRate))
	}
	if len(draft.Requirements) == 0 {
		return OrderDraft{}, fmt.Errorf("catalog: 等级 %d 生成订单失败", level)
	}
	return draft, nil
}

