package service

import (
	"context"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/events"
	"github.com/ppstory/server/internal/game"
	"github.com/ppstory/server/internal/store"
)

// SeedOffer 种子商店在售条目。价格与解锁等级全部来自服务端作物配置。
type SeedOffer struct {
	CropID      string `json:"crop_id"`
	CropName    string `json:"crop_name"`
	SeedItemID  string `json:"seed_item_id"`
	SeedName    string `json:"seed_name"`
	UnlockLevel int    `json:"unlock_level"`
	Price       int64  `json:"price"`
	Owned       int64  `json:"owned"`
}

// SeedPurchase 购买结果。
type SeedPurchase struct {
	CropID    string `json:"crop_id"`
	ItemID    string `json:"item_id"`
	Name      string `json:"name"`
	Qty       int64  `json:"qty"`
	UnitPrice int64  `json:"unit_price"`
	Cost      int64  `json:"cost"`
}

// ShopService 种子商店。只卖已解锁作物的种子，价格服务端说了算。
type ShopService struct {
	store   store.Store
	catalog *game.Catalog
	bus     *events.Bus
	levels  []domain.LevelDef
	now     func() time.Time
}

// NewShopService 创建种子商店服务。
func NewShopService(st store.Store, catalog *game.Catalog, bus *events.Bus, levels []domain.LevelDef) *ShopService {
	return &ShopService{store: st, catalog: catalog, bus: bus, levels: levels, now: time.Now}
}

// Seeds 返回当前等级可购买的种子列表（未解锁作物不出现）。
func (s *ShopService) Seeds(ctx context.Context, accountID string) ([]SeedOffer, error) {
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	syncLevel(s.levels, acct)
	offers := make([]SeedOffer, 0, len(s.catalog.Crops()))
	for _, def := range s.catalog.Crops() {
		if def.SeedPrice <= 0 || def.UnlockLevel > acct.Level {
			continue
		}
		if _, ok := s.catalog.Item(def.SeedItemID); !ok {
			continue
		}
		offers = append(offers, SeedOffer{
			CropID:      def.ID,
			CropName:    def.Name,
			SeedItemID:  def.SeedItemID,
			SeedName:    s.catalog.ItemName(def.SeedItemID),
			UnlockLevel: def.UnlockLevel,
			Price:       def.SeedPrice,
			Owned:       acct.Inventory[def.SeedItemID],
		})
	}
	return offers, nil
}

// BuySeeds 购买种子：校验等级与金币，扣费后加库存，全部在服务端事务内完成。
func (s *ShopService) BuySeeds(ctx context.Context, accountID, cropID string, qty int) (*ActionResult, error) {
	if qty <= 0 {
		return nil, InvalidParam("购买数量必须大于 0")
	}
	def, ok := s.catalog.Crop(cropID)
	if !ok || def.SeedPrice <= 0 {
		return nil, InvalidParam("该种子不存在或不可购买")
	}
	nowMs := s.now().UnixMilli()
	var player PlayerView
	var inventory []InventoryItem
	var bought SeedPurchase
	err := s.store.Update(ctx, func(tx store.Tx) error {
		acct, err := tx.Account(ctx, accountID)
		if err != nil {
			return mapStoreErr(err)
		}
		syncLevel(s.levels, acct)
		if acct.Level < def.UnlockLevel {
			return Forbidden("该种子需要 Lv%d 解锁", def.UnlockLevel)
		}
		cost := int64(qty) * def.SeedPrice
		if acct.Coins < cost {
			return Insufficient("金币不足，需要 %d，当前 %d", cost, acct.Coins)
		}
		acct.Coins -= cost
		acct.Inventory[def.SeedItemID] += int64(qty)
		acct.UpdatedAt = nowMs
		player = toPlayerView(acct)
		inventory = toInventoryView(acct, s.catalog)
		bought = SeedPurchase{
			CropID:    def.ID,
			ItemID:    def.SeedItemID,
			Name:      s.catalog.ItemName(def.SeedItemID),
			Qty:       int64(qty),
			UnitPrice: def.SeedPrice,
			Cost:      cost,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.bus.Publish(accountID, EventAccountUpdated, AccountUpdatedData{Player: player, Inventory: inventory})
	return &ActionResult{Player: player, Inventory: inventory, Bought: &bought, Cost: bought.Cost}, nil
}
