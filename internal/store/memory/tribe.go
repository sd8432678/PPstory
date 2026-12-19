package memory

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/store"
)

func aidKey(tribeID int64, accountID string, dayStart int64) string {
	return fmt.Sprintf("%d|%s|%d", tribeID, accountID, dayStart)
}

func cloneTribe(t *domain.Tribe) *domain.Tribe {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

func (s *Store) CreateTribe(ctx context.Context, t *domain.Tribe, leaderName string, costCoins int64, nowMs int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.tribes {
		if x.Name == t.Name {
			return store.ErrAlreadyExists
		}
	}
	if acct, ok := s.accounts[t.LeaderID]; ok {
		if acct.Coins < costCoins {
			return store.ErrConflict
		}
		acct.Coins -= costCoins
	}
	s.tribeSeq++
	t.ID = s.tribeSeq
	t.CreatedAt = nowMs
	t.UpdatedAt = nowMs
	t.MemberCount = 1
	t.Level = 1
	s.tribes[t.ID] = cloneTribe(t)
	s.members[t.ID] = map[string]*domain.TribeMember{
		t.LeaderID: {TribeID: t.ID, AccountID: t.LeaderID, Name: leaderName, Role: "leader", JoinedAt: nowMs},
	}
	if acct, ok := s.accounts[t.LeaderID]; ok {
		acct.TribeID = t.ID
	}
	return nil
}

func (s *Store) GetTribe(ctx context.Context, id int64) (*domain.Tribe, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tribes[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	c := cloneTribe(t)
	c.MemberCount = len(s.members[id])
	return c, nil
}

func (s *Store) GetTribeByName(ctx context.Context, name string) (*domain.Tribe, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, t := range s.tribes {
		if t.Name == name {
			c := cloneTribe(t)
			c.MemberCount = len(s.members[t.ID])
			return c, nil
		}
	}
	return nil, store.ErrNotFound
}

func (s *Store) ListTribes(ctx context.Context, keyword string, limit int) ([]domain.Tribe, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	out := make([]domain.Tribe, 0, limit)
	ids := make([]int64, 0, len(s.tribes))
	for id := range s.tribes {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		t := s.tribes[id]
		if keyword != "" && !strings.Contains(t.Name, keyword) {
			continue
		}
		c := cloneTribe(t)
		c.MemberCount = len(s.members[id])
		out = append(out, *c)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (s *Store) SaveTribe(ctx context.Context, t *domain.Tribe) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tribes[t.ID]; !ok {
		return store.ErrNotFound
	}
	c := cloneTribe(t)
	c.MemberCount = len(s.members[t.ID])
	s.tribes[t.ID] = c
	return nil
}

func (s *Store) AddTribeMember(ctx context.Context, m *domain.TribeMember, nowMs int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tribes[m.TribeID]
	if !ok {
		return store.ErrNotFound
	}
	if acct, ok := s.accounts[m.AccountID]; ok && acct.TribeID != 0 {
		return store.ErrConflict
	}
	if s.members[m.TribeID] == nil {
		s.members[m.TribeID] = make(map[string]*domain.TribeMember)
	}
	if _, exists := s.members[m.TribeID][m.AccountID]; exists {
		return store.ErrAlreadyExists
	}
	m.JoinedAt = nowMs
	m.Role = "member"
	cp := *m
	s.members[m.TribeID][m.AccountID] = &cp
	t.MemberCount = len(s.members[m.TribeID])
	t.UpdatedAt = nowMs
	if acct, ok := s.accounts[m.AccountID]; ok {
		acct.TribeID = m.TribeID
	}
	return nil
}

func (s *Store) RemoveTribeMember(ctx context.Context, tribeID int64, accountID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tribes[tribeID]
	if !ok {
		return store.ErrNotFound
	}
	if _, ok := s.members[tribeID][accountID]; !ok {
		return store.ErrNotFound
	}
	delete(s.members[tribeID], accountID)
	t.MemberCount = len(s.members[tribeID])
	if acct, ok := s.accounts[accountID]; ok {
		acct.TribeID = 0
	}
	return nil
}

func (s *Store) GetTribeMember(ctx context.Context, tribeID int64, accountID string) (*domain.TribeMember, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.members[tribeID][accountID]
	if !ok {
		return nil, store.ErrNotFound
	}
	c := *m
	if acct, ok := s.accounts[accountID]; ok {
		c.Name, c.Level = acct.Nickname, acct.Level
	}
	return &c, nil
}

func (s *Store) ListTribeMembers(ctx context.Context, tribeID int64) ([]domain.TribeMember, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.TribeMember, 0, len(s.members[tribeID]))
	for _, m := range s.members[tribeID] {
		c := *m
		if acct, ok := s.accounts[m.AccountID]; ok {
			c.Name, c.Level = acct.Nickname, acct.Level
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].JoinedAt < out[j].JoinedAt })
	return out, nil
}

func (s *Store) SetAccountTribe(ctx context.Context, accountID string, tribeID int64, nowMs int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	acct, ok := s.accounts[accountID]
	if !ok {
		return store.ErrNotFound
	}
	acct.TribeID = tribeID
	acct.UpdatedAt = nowMs
	return nil
}

func (s *Store) TransferTribeLeader(ctx context.Context, tribeID int64, newLeaderID, oldLeaderID string, nowMs int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tribes[tribeID]
	if !ok {
		return store.ErrNotFound
	}
	if m, ok := s.members[tribeID][newLeaderID]; ok {
		m.Role = "leader"
	} else {
		return store.ErrNotFound
	}
	if m, ok := s.members[tribeID][oldLeaderID]; ok {
		m.Role = "member"
	}
	t.LeaderID = newLeaderID
	t.UpdatedAt = nowMs
	return nil
}

func (s *Store) DisbandTribe(ctx context.Context, tribeID int64, nowMs int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tribes[tribeID]; !ok {
		return store.ErrNotFound
	}
	for aid := range s.members[tribeID] {
		if acct, ok := s.accounts[aid]; ok {
			acct.TribeID = 0
		}
	}
	for id, o := range s.orders {
		if o.TribeID == tribeID {
			delete(s.orders, id)
			delete(s.deliveries, id)
		}
	}
	delete(s.members, tribeID)
	delete(s.warehouse, tribeID)
	delete(s.tribes, tribeID)
	return nil
}

func (s *Store) SetTribeCooldown(ctx context.Context, accountID, scope string, untilMs int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cooldowns[accountID] = domain.TribeCooldown{Scope: scope, UntilMs: untilMs}
	return nil
}

func (s *Store) GetTribeCooldown(ctx context.Context, accountID string) (*domain.TribeCooldown, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := s.cooldowns[accountID]
	return &c, nil
}

func (s *Store) GetTribeDaily(ctx context.Context, tribeID int64, accountID string, dayStart int64) (*domain.TribeAidDaily, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if d, ok := s.aidDaily[aidKey(tribeID, accountID, dayStart)]; ok {
		c := *d
		return &c, nil
	}
	return &domain.TribeAidDaily{TribeID: tribeID, AccountID: accountID, DayStartAt: dayStart}, nil
}

// ConsumeCareQuota 消耗 1 次串门照顾配额。与帮浇共用同一行的 water_used，
// 非部落玩家使用 tribe_id=0 的独立行，语义与 MySQL 单事务实现一致。
func (s *Store) ConsumeCareQuota(ctx context.Context, tribeID int64, accountID string, dayStartAt int64, limit int, nowMs int64) (int, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := aidKey(tribeID, accountID, dayStartAt)
	d, ok := s.aidDaily[key]
	if !ok {
		d = &domain.TribeAidDaily{TribeID: tribeID, AccountID: accountID, DayStartAt: dayStartAt}
		s.aidDaily[key] = d
	}
	if d.WaterUsed >= limit {
		return 0, false, nil
	}
	d.WaterUsed++
	return limit - d.WaterUsed, true, nil
}

func (s *Store) ConsumeTribeAid(ctx context.Context, tribeID int64, accountID string, dayStart int64, action string, limit, xp, xpCap int, nowMs int64) (*domain.TribeAidDaily, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := aidKey(tribeID, accountID, dayStart)
	d, ok := s.aidDaily[key]
	if !ok {
		d = &domain.TribeAidDaily{TribeID: tribeID, AccountID: accountID, DayStartAt: dayStart}
		s.aidDaily[key] = d
	}
	var used *int
	switch action {
	case "harvest":
		used = &d.HarvestUsed
	case "water":
		used = &d.WaterUsed
	case "guard":
		used = &d.GuardUsed
	default:
		return nil, fmt.Errorf("memory: 未知互助类型 %s", action)
	}
	if *used >= limit {
		return nil, store.ErrConflict
	}
	*used++
	if xp > 0 && d.XPUsed < xpCap {
		grant := xp
		if d.XPUsed+grant > xpCap {
			grant = xpCap - d.XPUsed
		}
		d.XPUsed += grant
	}
	c := *d
	return &c, nil
}

func (s *Store) EnsureTribeOrders(ctx context.Context, orders []domain.TribeOrder) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range orders {
		exists := false
		for _, x := range s.orders {
			if x.TribeID == o.TribeID && x.WeekStartAt == o.WeekStartAt && x.SlotIndex == o.SlotIndex {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		cp := o
		cp.Deliveries = nil
		s.orders[cp.ID] = &cp
		s.deliveries[cp.ID] = make(map[string]*domain.TribeDelivery)
	}
	return nil
}

func (s *Store) ListTribeOrders(ctx context.Context, tribeID int64, weekStartAt int64) ([]domain.TribeOrder, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.TribeOrder, 0, 4)
	for _, o := range s.orders {
		if o.TribeID != tribeID || o.WeekStartAt != weekStartAt {
			continue
		}
		c := *o
		c.Deliveries = nil
		for _, d := range s.deliveries[o.ID] {
			c.Deliveries = append(c.Deliveries, *d)
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SlotIndex < out[j].SlotIndex })
	return out, nil
}

func (s *Store) GetTribeOrder(ctx context.Context, orderID string) (*domain.TribeOrder, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	o, ok := s.orders[orderID]
	if !ok {
		return nil, store.ErrNotFound
	}
	c := *o
	for _, d := range s.deliveries[orderID] {
		c.Deliveries = append(c.Deliveries, *d)
	}
	return &c, nil
}

func (s *Store) DeliverTribeOrder(ctx context.Context, req domain.TribeDeliverRequest) (*domain.TribeOrder, []domain.TribeOrderSettlement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[req.OrderID]
	if !ok {
		return nil, nil, store.ErrNotFound
	}
	if o.Status != "open" {
		return nil, nil, store.ErrConflict
	}
	acct, ok := s.accounts[req.AccountID]
	if !ok {
		return nil, nil, store.ErrNotFound
	}
	var total int64
	for _, r := range o.Requirements {
		total += r.Qty
	}
	// 校验物品与背包。
	need := make(map[string]int64, len(req.Items))
	for _, it := range req.Items {
		if it.Qty <= 0 {
			return nil, nil, store.ErrTribeDeliverInvalid
		}
		found := false
		for _, r := range o.Requirements {
			if r.ItemID == it.ItemID {
				found = true
				break
			}
		}
		if !found {
			return nil, nil, store.ErrTribeDeliverInvalid
		}
		need[it.ItemID] += it.Qty
	}
	for itemID, qty := range need {
		if acct.Inventory[itemID] < qty {
			return nil, nil, store.ErrTribeItemMissing
		}
	}
	if s.deliveries[req.OrderID] == nil {
		s.deliveries[req.OrderID] = make(map[string]*domain.TribeDelivery)
	}
	cur := s.deliveries[req.OrderID][req.AccountID]
	var before int64
	if cur != nil {
		before = cur.DeliveredQty
	}
	add := int64(0)
	for _, q := range need {
		add += q
	}
	after := before + add
	// 单项/总量超过剩余需求与单次交付下限（2117 / 2116）。
	sumBefore := int64(0)
	itemDelivered := map[string]int64{}
	for _, d := range s.deliveries[req.OrderID] {
		sumBefore += d.DeliveredQty
		if len(d.Items) == 0 && len(o.Requirements) == 1 {
			itemDelivered[o.Requirements[0].ItemID] += d.DeliveredQty
			continue
		}
		for itemID, qty := range d.Items {
			itemDelivered[itemID] += qty
		}
	}
	for _, it := range req.Items {
		remaining := int64(0)
		for _, r := range o.Requirements {
			if r.ItemID == it.ItemID {
				remaining = r.Qty - itemDelivered[it.ItemID]
				break
			}
		}
		if it.Qty > remaining {
			return nil, nil, &store.TribeDeliverOverRemainingError{ItemID: it.ItemID, Remaining: remaining}
		}
	}
	remainingBefore := total - sumBefore
	if remainingBefore > 0 {
		minDelivery := int64(math.Ceil(req.MinShare * float64(total)))
		if minDelivery > remainingBefore {
			minDelivery = remainingBefore
		}
		if add < minDelivery {
			return nil, nil, &store.TribeDeliverBelowMinError{MinDelivery: minDelivery}
		}
	}
	if float64(after) > req.MaxShare*float64(total)+1e-9 {
		return nil, nil, store.ErrTribeShareLimit
	}
	deliveredTotal := add
	for _, d := range s.deliveries[req.OrderID] {
		deliveredTotal += d.DeliveredQty
	}
	contributors := 0
	wouldFull := deliveredTotal >= total
	if wouldFull {
		seenSelf := false
		for aid, d := range s.deliveries[req.OrderID] {
			q := d.DeliveredQty
			if aid == req.AccountID {
				q = after
				seenSelf = true
			}
			if float64(q) >= req.MinShare*float64(total)-1e-9 {
				contributors++
			}
		}
		if !seenSelf && float64(after) >= req.MinShare*float64(total)-1e-9 {
			contributors++
		}
		if contributors < req.MinContrib {
			return nil, nil, store.ErrTribeShareLimit
		}
	}
	// 应用扣减与交付。
	for itemID, qty := range need {
		acct.Inventory[itemID] -= qty
	}
	if cur == nil {
		cur = &domain.TribeDelivery{OrderID: req.OrderID, AccountID: req.AccountID}
		s.deliveries[req.OrderID][req.AccountID] = cur
	}
	if cur.Items == nil {
		cur.Items = make(map[string]int64, len(need))
	}
	for itemID, qty := range need {
		cur.Items[itemID] += qty
	}
	cur.DeliveredQty = after
	cur.UpdatedAt = 0
	for i := range o.Requirements {
		var sum int64
		for _, d := range s.deliveries[req.OrderID] {
			if len(d.Items) > 0 {
				sum += d.Items[o.Requirements[i].ItemID]
			} else if len(o.Requirements) == 1 {
				// 历史交付没有分项数据，单物品订单退回总量。
				sum += d.DeliveredQty
			}
		}
		o.Requirements[i].Delivered = sum
	}
	var settlements []domain.TribeOrderSettlement
	if wouldFull {
		settledAt := req.NowMs
		if settledAt <= 0 {
			settledAt = time.Now().UnixMilli()
		}
		o.Status = "settled"
		o.SettledAt = settledAt
		for aid, d := range s.deliveries[req.OrderID] {
			if float64(d.DeliveredQty) < req.MinShare*float64(total)-1e-9 {
				continue
			}
			ratio := float64(d.DeliveredQty) / float64(total)
			coins := int64(math.Floor(float64(o.RewardCoins) * ratio))
			xp := int64(math.Floor(float64(o.RewardXP) * ratio))
			settlements = append(settlements, domain.TribeOrderSettlement{
				AccountID: aid, DeliveredQty: d.DeliveredQty, Ratio: ratio, RewardCoins: coins, RewardXP: xp,
			})
			if a, ok := s.accounts[aid]; ok {
				a.Coins += coins
				a.Exp += xp
			}
		}
		if t, ok := s.tribes[o.TribeID]; ok {
			t.ContributionPoints += req.TPPerOrder
		}
	}
	c := *o
	c.Deliveries = nil
	for _, d := range s.deliveries[o.ID] {
		c.Deliveries = append(c.Deliveries, *d)
	}
	return &c, settlements, nil
}

func (s *Store) RefundTribeDeliveries(ctx context.Context, tribeID int64, accountID string, nowMs int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, o := range s.orders {
		if o.TribeID != tribeID || o.Status != "open" {
			continue
		}
		d, ok := s.deliveries[id][accountID]
		if !ok || d.DeliveredQty <= 0 {
			continue
		}
		acct := s.accounts[accountID]
		if acct != nil {
			// 逐项原路退回；旧数据没有 Items 时按单物品订单回退。
			if len(d.Items) > 0 {
				itemIDs := make([]string, 0, len(d.Items))
				for itemID := range d.Items {
					itemIDs = append(itemIDs, itemID)
				}
				sort.Strings(itemIDs)
				for _, itemID := range itemIDs {
					if qty := d.Items[itemID]; qty > 0 {
						acct.Inventory[itemID] += qty
					}
				}
			} else {
				for _, r := range o.Requirements {
					acct.Inventory[r.ItemID] += d.DeliveredQty
				}
			}
		}
		delete(s.deliveries[id], accountID)
	}
	return nil
}

func (s *Store) TribeWarehouse(ctx context.Context, tribeID int64) ([]domain.TribeWarehouseItem, int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]domain.TribeWarehouseItem, 0, len(s.warehouse[tribeID]))
	var used int64
	for itemID, qty := range s.warehouse[tribeID] {
		if qty <= 0 {
			continue
		}
		items = append(items, domain.TribeWarehouseItem{TribeID: tribeID, ItemID: itemID, Qty: qty})
		used += qty
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ItemID < items[j].ItemID })
	return items, used, nil
}

func (s *Store) TribeWarehouseOp(ctx context.Context, tribeID int64, accountID, memberName, action, itemID string, qty, capacity int64, logID string, nowMs int64) (*domain.TribeWarehouseResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if qty <= 0 {
		return nil, store.ErrConflict
	}
	acct, ok := s.accounts[accountID]
	if !ok {
		return nil, store.ErrNotFound
	}
	if s.warehouse[tribeID] == nil {
		s.warehouse[tribeID] = make(map[string]int64)
	}
	var used int64
	for _, q := range s.warehouse[tribeID] {
		used += q
	}
	whQty := s.warehouse[tribeID][itemID]
	switch action {
	case "deposit":
		if acct.Inventory[itemID] < qty {
			return nil, store.ErrTribeItemMissing
		}
		if used+qty > capacity {
			return nil, store.ErrTribeCapacity
		}
		acct.Inventory[itemID] -= qty
		s.warehouse[tribeID][itemID] += qty
	case "withdraw":
		if whQty < qty {
			return nil, store.ErrTribeItemMissing
		}
		s.warehouse[tribeID][itemID] -= qty
		acct.Inventory[itemID] += qty
	default:
		return nil, store.ErrConflict
	}
	bal := s.warehouse[tribeID][itemID]
	s.whLogs = append(s.whLogs, domain.TribeWarehouseLog{
		ID: logID, TribeID: tribeID, AccountID: accountID, MemberName: memberName,
		Action: action, ItemID: itemID, Qty: qty, BalanceAfter: bal, CreatedAt: nowMs,
	})
	var usedAfter int64
	for _, q := range s.warehouse[tribeID] {
		usedAfter += q
	}
	return &domain.TribeWarehouseResult{
		Action: action, ItemID: itemID, Qty: qty,
		WarehouseUsed: usedAfter, WarehouseCapacity: capacity,
		WarehouseItemQty: bal, MyItemQty: acct.Inventory[itemID],
	}, nil
}

func (s *Store) TribeWarehouseLogs(ctx context.Context, tribeID int64, limit int, beforeID string) ([]domain.TribeWarehouseLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	out := make([]domain.TribeWarehouseLog, 0, limit)
	for i := len(s.whLogs) - 1; i >= 0 && len(out) < limit; i-- {
		l := s.whLogs[i]
		if l.TribeID != tribeID {
			continue
		}
		if beforeID != "" && l.ID == beforeID {
			break
		}
		out = append(out, l)
	}
	return out, nil
}
