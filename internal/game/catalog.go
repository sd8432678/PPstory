// Package game 提供静态玩法数据（作物、道具）与确定性结算算法。
package game

import (
	"errors"
	"fmt"
	"hash/fnv"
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
func SealedYield(seed string, def domain.CropDef) int {
	h := fnv.New64a()
	_, _ = h.Write([]byte(seed))
	r := rand.New(rand.NewPCG(h.Sum64(), 0x9e3779b97f4a7c15))
	span := def.YieldMax - def.YieldMin
	if span <= 0 {
		return def.YieldMin
	}
	return def.YieldMin + r.IntN(span+1)
}

// RandomOrder 生成一个订单需求：随机 1~2 种作物产物。
func (c *Catalog) RandomOrder(qtyMin, qtyMax int) ([]domain.ItemQty, error) {
	if len(c.cropList) == 0 {
		return nil, errors.New("catalog: 无可用作物")
	}
	if qtyMin <= 0 {
		qtyMin = 1
	}
	if qtyMax < qtyMin {
		qtyMax = qtyMin
	}
	n := 1 + rand.IntN(2)
	if n > len(c.cropList) {
		n = len(c.cropList)
	}
	perm := rand.Perm(len(c.cropList))
	reqs := make([]domain.ItemQty, 0, n)
	for _, idx := range perm[:n] {
		def := c.cropList[idx]
		lo, hi := def.OrderQtyMin, def.OrderQtyMax
		if lo <= 0 {
			lo = qtyMin
		}
		if hi < lo {
			hi = lo
		}
		qty := lo + rand.IntN(hi-lo+1)
		reqs = append(reqs, domain.ItemQty{ItemID: def.YieldItemID, Qty: int64(qty)})
	}
	return reqs, nil
}
