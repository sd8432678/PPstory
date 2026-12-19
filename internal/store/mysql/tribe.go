package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/store"
)

func jsonReq(items []domain.TribeOrderRequirement) []byte {
	raw, _ := json.Marshal(items)
	return raw
}

func parseReq(raw []byte) []domain.TribeOrderRequirement {
	var items []domain.TribeOrderRequirement
	_ = json.Unmarshal(raw, &items)
	return items
}

// parseItemQty 解析按物品累计的交付量；空值/旧数据返回空 map。
func parseItemQty(raw []byte) map[string]int64 {
	out := map[string]int64{}
	if len(raw) == 0 {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func jsonItemQty(items map[string]int64) []byte {
	raw, _ := json.Marshal(items)
	return raw
}

func (s *Store) CreateTribe(ctx context.Context, t *domain.Tribe, leaderName string, costCoins int64, nowMs int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("mysql: 开启创建部落事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tribe WHERE name = ?`, t.Name).Scan(&exists); err != nil {
		return fmt.Errorf("mysql: 检查部落名称失败: %w", err)
	}
	if exists > 0 {
		return store.ErrAlreadyExists
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO tribe (name, tag, level, contribution_points, member_count, leader_id, created_at, updated_at)
		 VALUES (?, ?, 1, 0, 1, ?, ?, ?)`,
		t.Name, t.Tag, t.LeaderID, nowMs, nowMs)
	if err != nil {
		if isDup(err) {
			return store.ErrAlreadyExists
		}
		return fmt.Errorf("mysql: 创建部落失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("mysql: 读取部落 ID 失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tribe_member (tribe_id, account_id, name, level, role, joined_at) VALUES (?, ?, ?, 1, 'leader', ?)`,
		id, t.LeaderID, leaderName, nowMs); err != nil {
		return fmt.Errorf("mysql: 写入族长失败: %w", err)
	}
	if costCoins > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE accounts SET coins = coins - ?, tribe_id = ?, updated_at = ? WHERE id = ? AND coins >= ?`,
			costCoins, id, nowMs, t.LeaderID, costCoins)
		if err != nil {
			return fmt.Errorf("mysql: 扣除创建费用失败: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return store.ErrConflict
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET tribe_id = ?, updated_at = ? WHERE id = ?`, id, nowMs, t.LeaderID); err != nil {
			return fmt.Errorf("mysql: 绑定部落失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("mysql: 提交创建部落失败: %w", err)
	}
	t.ID = id
	t.Level = 1
	t.MemberCount = 1
	t.CreatedAt, t.UpdatedAt = nowMs, nowMs
	return nil
}

func (s *Store) GetTribe(ctx context.Context, id int64) (*domain.Tribe, error) {
	t := &domain.Tribe{}
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, tag, level, contribution_points, leader_id, created_at, updated_at,
		        (SELECT COUNT(*) FROM tribe_member m WHERE m.tribe_id = tribe.id)
		 FROM tribe WHERE id = ?`, id).
		Scan(&t.ID, &t.Name, &t.Tag, &t.Level, &t.ContributionPoints, &t.LeaderID, &t.CreatedAt, &t.UpdatedAt, &t.MemberCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取部落失败: %w", err)
	}
	return t, nil
}

func (s *Store) GetTribeByName(ctx context.Context, name string) (*domain.Tribe, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM tribe WHERE name = ?`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mysql: 查询部落名失败: %w", err)
	}
	return s.GetTribe(ctx, id)
}

func (s *Store) ListTribes(ctx context.Context, keyword string, limit int) ([]domain.Tribe, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	query := `SELECT id, name, tag, level, contribution_points, leader_id, created_at, updated_at,
	                 (SELECT COUNT(*) FROM tribe_member m WHERE m.tribe_id = tribe.id)
	          FROM tribe`
	args := []any{}
	if keyword != "" {
		query += ` WHERE name LIKE ?`
		args = append(args, "%"+keyword+"%")
	}
	query += ` ORDER BY id ASC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("mysql: 查询部落列表失败: %w", err)
	}
	defer rows.Close()
	out := make([]domain.Tribe, 0, limit)
	for rows.Next() {
		var t domain.Tribe
		if err := rows.Scan(&t.ID, &t.Name, &t.Tag, &t.Level, &t.ContributionPoints, &t.LeaderID, &t.CreatedAt, &t.UpdatedAt, &t.MemberCount); err != nil {
			return nil, fmt.Errorf("mysql: 解析部落列表失败: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) SaveTribe(ctx context.Context, t *domain.Tribe) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE tribe SET name = ?, tag = ?, level = ?, contribution_points = ?, updated_at = ? WHERE id = ?`,
		t.Name, t.Tag, t.Level, t.ContributionPoints, t.UpdatedAt, t.ID)
	if err != nil {
		return fmt.Errorf("mysql: 保存部落失败: %w", err)
	}
	return nil
}

func (s *Store) AddTribeMember(ctx context.Context, m *domain.TribeMember, nowMs int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("mysql: 开启加入部落事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var tribeID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT tribe_id FROM accounts WHERE id = ? FOR UPDATE`, m.AccountID).Scan(&tribeID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrNotFound
		}
		return fmt.Errorf("mysql: 读取账号部落失败: %w", err)
	}
	if tribeID.Valid && tribeID.Int64 != 0 {
		return store.ErrConflict
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tribe_member (tribe_id, account_id, name, level, role, joined_at) VALUES (?, ?, ?, ?, 'member', ?)`,
		m.TribeID, m.AccountID, m.Name, m.Level, nowMs); err != nil {
		if isDup(err) {
			return store.ErrAlreadyExists
		}
		return fmt.Errorf("mysql: 写入成员失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET tribe_id = ?, updated_at = ? WHERE id = ?`, m.TribeID, nowMs, m.AccountID); err != nil {
		return fmt.Errorf("mysql: 绑定账号部落失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE tribe SET member_count = (SELECT COUNT(*) FROM tribe_member WHERE tribe_id = ?), updated_at = ? WHERE id = ?`,
		m.TribeID, nowMs, m.TribeID); err != nil {
		return fmt.Errorf("mysql: 更新成员数失败: %w", err)
	}
	return tx.Commit()
}

func (s *Store) RemoveTribeMember(ctx context.Context, tribeID int64, accountID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("mysql: 开启退出部落事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM tribe_member WHERE tribe_id = ? AND account_id = ?`, tribeID, accountID)
	if err != nil {
		return fmt.Errorf("mysql: 删除成员失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET tribe_id = NULL WHERE id = ? AND tribe_id = ?`, accountID, tribeID); err != nil {
		return fmt.Errorf("mysql: 解绑账号部落失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE tribe SET member_count = (SELECT COUNT(*) FROM tribe_member WHERE tribe_id = ?) WHERE id = ?`,
		tribeID, tribeID); err != nil {
		return fmt.Errorf("mysql: 更新成员数失败: %w", err)
	}
	return tx.Commit()
}

func (s *Store) GetTribeMember(ctx context.Context, tribeID int64, accountID string) (*domain.TribeMember, error) {
	m := &domain.TribeMember{TribeID: tribeID}
	err := s.db.QueryRowContext(ctx,
		`SELECT m.account_id, COALESCE(a.nickname, m.name), COALESCE(a.level, m.level), m.role, m.joined_at
		 FROM tribe_member m LEFT JOIN accounts a ON a.id = m.account_id
		 WHERE m.tribe_id = ? AND m.account_id = ?`, tribeID, accountID).
		Scan(&m.AccountID, &m.Name, &m.Level, &m.Role, &m.JoinedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取成员失败: %w", err)
	}
	return m, nil
}

func (s *Store) ListTribeMembers(ctx context.Context, tribeID int64) ([]domain.TribeMember, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT m.account_id, COALESCE(a.nickname, m.name), COALESCE(a.level, m.level), m.role, m.joined_at
		 FROM tribe_member m LEFT JOIN accounts a ON a.id = m.account_id
		 WHERE m.tribe_id = ? ORDER BY m.joined_at ASC`, tribeID)
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取成员列表失败: %w", err)
	}
	defer rows.Close()
	out := make([]domain.TribeMember, 0, 10)
	for rows.Next() {
		m := domain.TribeMember{TribeID: tribeID}
		if err := rows.Scan(&m.AccountID, &m.Name, &m.Level, &m.Role, &m.JoinedAt); err != nil {
			return nil, fmt.Errorf("mysql: 解析成员失败: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) SetAccountTribe(ctx context.Context, accountID string, tribeID int64, nowMs int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE accounts SET tribe_id = NULLIF(?,0), updated_at = ? WHERE id = ?`, tribeID, nowMs, accountID)
	if err != nil {
		return fmt.Errorf("mysql: 更新账号部落失败: %w", err)
	}
	return nil
}

func (s *Store) TransferTribeLeader(ctx context.Context, tribeID int64, newLeaderID, oldLeaderID string, nowMs int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("mysql: 开启转让事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE tribe_member SET role = 'member' WHERE tribe_id = ? AND account_id = ?`, tribeID, oldLeaderID); err != nil {
		return fmt.Errorf("mysql: 降级原族长失败: %w", err)
	}
	res, err := tx.ExecContext(ctx, `UPDATE tribe_member SET role = 'leader' WHERE tribe_id = ? AND account_id = ?`, tribeID, newLeaderID)
	if err != nil {
		return fmt.Errorf("mysql: 提升新族长失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tribe SET leader_id = ?, updated_at = ? WHERE id = ?`, newLeaderID, nowMs, tribeID); err != nil {
		return fmt.Errorf("mysql: 更新族长失败: %w", err)
	}
	return tx.Commit()
}

func (s *Store) DisbandTribe(ctx context.Context, tribeID int64, nowMs int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("mysql: 开启解散事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET tribe_id = NULL WHERE tribe_id = ?`, tribeID); err != nil {
		return fmt.Errorf("mysql: 解绑成员失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tribe_warehouse WHERE tribe_id = ?`, tribeID); err != nil {
		return fmt.Errorf("mysql: 清理仓库失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tribe_order WHERE tribe_id = ?`, tribeID); err != nil {
		return fmt.Errorf("mysql: 清理订单失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tribe_aid_daily WHERE tribe_id = ?`, tribeID); err != nil {
		return fmt.Errorf("mysql: 清理互助余额失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tribe_member WHERE tribe_id = ?`, tribeID); err != nil {
		return fmt.Errorf("mysql: 清理成员失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tribe WHERE id = ?`, tribeID); err != nil {
		return fmt.Errorf("mysql: 解散部落失败: %w", err)
	}
	return tx.Commit()
}

func (s *Store) SetTribeCooldown(ctx context.Context, accountID, scope string, untilMs int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET tribe_cooldown_until = ?, tribe_cooldown_scope = ? WHERE id = ?`, untilMs, scope, accountID)
	if err != nil {
		return fmt.Errorf("mysql: 写入部落冷却失败: %w", err)
	}
	return nil
}

func (s *Store) GetTribeCooldown(ctx context.Context, accountID string) (*domain.TribeCooldown, error) {
	c := &domain.TribeCooldown{}
	err := s.db.QueryRowContext(ctx,
		`SELECT tribe_cooldown_scope, tribe_cooldown_until FROM accounts WHERE id = ?`, accountID).
		Scan(&c.Scope, &c.UntilMs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取部落冷却失败: %w", err)
	}
	return c, nil
}

func (s *Store) GetTribeDaily(ctx context.Context, tribeID int64, accountID string, dayStart int64) (*domain.TribeAidDaily, error) {
	d := &domain.TribeAidDaily{TribeID: tribeID, AccountID: accountID, DayStartAt: dayStart}
	err := s.db.QueryRowContext(ctx,
		`SELECT harvest_used, water_used, guard_used, xp_used FROM tribe_aid_daily
		 WHERE tribe_id = ? AND account_id = ? AND day_start_at = ?`, tribeID, accountID, dayStart).
		Scan(&d.HarvestUsed, &d.WaterUsed, &d.GuardUsed, &d.XPUsed)
	if errors.Is(err, sql.ErrNoRows) {
		return d, nil
	}
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取互助余额失败: %w", err)
	}
	return d, nil
}

// ConsumeCareQuota 单事务消耗 1 次串门照顾配额。计数复用 tribe_aid_daily.water_used，
// 与同部落帮浇共用同一行；非部落玩家 tribeID=0 使用独立行。
// SELECT ... FOR UPDATE + UPDATE 保证多实例下不超发。
func (s *Store) ConsumeCareQuota(ctx context.Context, tribeID int64, accountID string, dayStartAt int64, limit int, nowMs int64) (int, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, fmt.Errorf("mysql: 开启照顾配额事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tribe_aid_daily (tribe_id, account_id, day_start_at, harvest_used, water_used, guard_used, xp_used, updated_at)
		 VALUES (?, ?, ?, 0, 0, 0, 0, ?) ON DUPLICATE KEY UPDATE updated_at = VALUES(updated_at)`,
		tribeID, accountID, dayStartAt, nowMs); err != nil {
		return 0, false, fmt.Errorf("mysql: 初始化照顾配额失败: %w", err)
	}
	var used int
	if err := tx.QueryRowContext(ctx,
		`SELECT water_used FROM tribe_aid_daily
		 WHERE tribe_id = ? AND account_id = ? AND day_start_at = ? FOR UPDATE`,
		tribeID, accountID, dayStartAt).Scan(&used); err != nil {
		return 0, false, fmt.Errorf("mysql: 读取照顾配额失败: %w", err)
	}
	if used >= limit {
		return 0, false, nil
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE tribe_aid_daily SET water_used = water_used + 1, updated_at = ?
		 WHERE tribe_id = ? AND account_id = ? AND day_start_at = ?`,
		nowMs, tribeID, accountID, dayStartAt); err != nil {
		return 0, false, fmt.Errorf("mysql: 扣减照顾配额失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, false, fmt.Errorf("mysql: 提交照顾配额事务失败: %w", err)
	}
	return limit - used - 1, true, nil
}

func (s *Store) ConsumeTribeAid(ctx context.Context, tribeID int64, accountID string, dayStart int64, action string, limit, xp, xpCap int, nowMs int64) (*domain.TribeAidDaily, error) {
	col := map[string]string{"harvest": "harvest_used", "water": "water_used", "guard": "guard_used"}[action]
	if col == "" {
		return nil, fmt.Errorf("mysql: 未知互助类型 %s", action)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("mysql: 开启互助事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tribe_aid_daily (tribe_id, account_id, day_start_at, harvest_used, water_used, guard_used, xp_used, updated_at)
		 VALUES (?, ?, ?, 0, 0, 0, 0, ?) ON DUPLICATE KEY UPDATE updated_at = VALUES(updated_at)`,
		tribeID, accountID, dayStart, nowMs); err != nil {
		return nil, fmt.Errorf("mysql: 初始化互助余额失败: %w", err)
	}
	d := &domain.TribeAidDaily{TribeID: tribeID, AccountID: accountID, DayStartAt: dayStart}
	if err := tx.QueryRowContext(ctx,
		`SELECT harvest_used, water_used, guard_used, xp_used FROM tribe_aid_daily
		 WHERE tribe_id = ? AND account_id = ? AND day_start_at = ? FOR UPDATE`, tribeID, accountID, dayStart).
		Scan(&d.HarvestUsed, &d.WaterUsed, &d.GuardUsed, &d.XPUsed); err != nil {
		return nil, fmt.Errorf("mysql: 读取互助余额失败: %w", err)
	}
	used := map[string]int{"harvest": d.HarvestUsed, "water": d.WaterUsed, "guard": d.GuardUsed}[action]
	if used >= limit {
		return nil, store.ErrConflict
	}
	grant := 0
	if xp > 0 && d.XPUsed < xpCap {
		grant = xp
		if d.XPUsed+grant > xpCap {
			grant = xpCap - d.XPUsed
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE tribe_aid_daily SET `+col+` = `+col+` + 1, xp_used = xp_used + ?, updated_at = ? 
		 WHERE tribe_id = ? AND account_id = ? AND day_start_at = ?`,
		grant, nowMs, tribeID, accountID, dayStart); err != nil {
		return nil, fmt.Errorf("mysql: 扣减互助次数失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("mysql: 提交互助事务失败: %w", err)
	}
	used++
	d.XPUsed += grant
	switch action {
	case "harvest":
		d.HarvestUsed = used
	case "water":
		d.WaterUsed = used
	case "guard":
		d.GuardUsed = used
	}
	return d, nil
}

func (s *Store) EnsureTribeOrders(ctx context.Context, orders []domain.TribeOrder) error {
	for _, o := range orders {
		if _, err := s.db.ExecContext(ctx,
			`INSERT INTO tribe_order (id, tribe_id, week_start_at, slot_index, status, requirements, reward_coins, reward_xp, created_at, settled_at)
			 VALUES (?, ?, ?, ?, 'open', ?, ?, ?, ?, 0)
			 ON DUPLICATE KEY UPDATE id = id`,
			o.ID, o.TribeID, o.WeekStartAt, o.SlotIndex, jsonReq(o.Requirements), o.RewardCoins, o.RewardXP, o.CreatedAt); err != nil {
			return fmt.Errorf("mysql: 生成部落订单失败: %w", err)
		}
	}
	return nil
}

func (s *Store) loadOrderRow(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, orderID string) (*domain.TribeOrder, error) {
	o := &domain.TribeOrder{}
	var raw []byte
	err := q.QueryRowContext(ctx,
		`SELECT id, tribe_id, week_start_at, slot_index, status, requirements, reward_coins, reward_xp, created_at, settled_at
		 FROM tribe_order WHERE id = ?`, orderID).
		Scan(&o.ID, &o.TribeID, &o.WeekStartAt, &o.SlotIndex, &o.Status, &raw, &o.RewardCoins, &o.RewardXP, &o.CreatedAt, &o.SettledAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取部落订单失败: %w", err)
	}
	o.Requirements = parseReq(raw)
	return o, nil
}

func (s *Store) ListTribeOrders(ctx context.Context, tribeID int64, weekStartAt int64) ([]domain.TribeOrder, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM tribe_order WHERE tribe_id = ? AND week_start_at = ? ORDER BY slot_index ASC`, tribeID, weekStartAt)
	if err != nil {
		return nil, fmt.Errorf("mysql: 查询部落订单失败: %w", err)
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	out := make([]domain.TribeOrder, 0, len(ids))
	for _, id := range ids {
		o, err := s.GetTribeOrder(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}
	return out, nil
}

func (s *Store) GetTribeOrder(ctx context.Context, orderID string) (*domain.TribeOrder, error) {
	o, err := s.loadOrderRow(ctx, s.db, orderID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT account_id, delivered_qty, updated_at FROM tribe_order_delivery WHERE order_id = ?`, orderID)
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取订单交付失败: %w", err)
	}
	defer rows.Close()
	total := make(map[string]int64)
	for rows.Next() {
		var d domain.TribeDelivery
		if err := rows.Scan(&d.AccountID, &d.DeliveredQty, &d.UpdatedAt); err != nil {
			return nil, err
		}
		d.OrderID = orderID
		o.Deliveries = append(o.Deliveries, d)
		total[d.AccountID] = d.DeliveredQty
	}
	return o, rows.Err()
}

func (s *Store) DeliverTribeOrder(ctx context.Context, req domain.TribeDeliverRequest) (*domain.TribeOrder, []domain.TribeOrderSettlement, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("mysql: 开启交付事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// 锁订单行：交付必须按订单串行化。否则两个实例同时“补足最后一笔”时，
	// 各自基于旧快照判断未满，最终交付总量已达标却不触发结算（奖励不发、订单卡 open）。
	var lockedStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM tribe_order WHERE id = ? FOR UPDATE`, req.OrderID).Scan(&lockedStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, store.ErrNotFound
		}
		return nil, nil, fmt.Errorf("mysql: 锁定部落订单失败: %w", err)
	}
	if lockedStatus != "open" {
		return nil, nil, store.ErrConflict
	}
	o, err := s.loadOrderRow(ctx, tx, req.OrderID)
	if err != nil {
		return nil, nil, err
	}
	if o.Status != "open" {
		return nil, nil, store.ErrConflict
	}
	var total int64
	reqByItem := make(map[string]int64, len(o.Requirements))
	for _, r := range o.Requirements {
		total += r.Qty
		reqByItem[r.ItemID] = r.Qty
	}
	add := int64(0)
	for _, it := range req.Items {
		if it.Qty <= 0 || reqByItem[it.ItemID] == 0 {
			return nil, nil, store.ErrTribeDeliverInvalid
		}
		add += it.Qty
	}
	if add <= 0 {
		return nil, nil, store.ErrTribeDeliverInvalid
	}
	// 锁账号并校验背包。
	var balance int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM accounts WHERE id = ? FOR UPDATE`, req.AccountID).Scan(new(string)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, store.ErrNotFound
		}
		return nil, nil, fmt.Errorf("mysql: 锁定账号失败: %w", err)
	}
	for _, it := range req.Items {
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(qty,0) FROM inventory_items WHERE account_id = ? AND item_id = ?`, req.AccountID, it.ItemID).Scan(&balance); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil, store.ErrTribeItemMissing
			}
			return nil, nil, fmt.Errorf("mysql: 读取背包失败: %w", err)
		}
		if balance < it.Qty {
			return nil, nil, store.ErrTribeItemMissing
		}
	}
	var before int64
	var rawBeforeItems []byte
	if err := tx.QueryRowContext(ctx,
		`SELECT delivered_qty, items FROM tribe_order_delivery WHERE order_id = ? AND account_id = ? FOR UPDATE`,
		req.OrderID, req.AccountID).Scan(&before, &rawBeforeItems); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, fmt.Errorf("mysql: 读取交付累计失败: %w", err)
	}
	deliveredItems := parseItemQty(rawBeforeItems)
	for _, it := range req.Items {
		deliveredItems[it.ItemID] += it.Qty
	}
	after := before + add
	rows, err := tx.QueryContext(ctx,
		`SELECT account_id, delivered_qty, items FROM tribe_order_delivery WHERE order_id = ? FOR UPDATE`, req.OrderID)
	if err != nil {
		return nil, nil, fmt.Errorf("mysql: 读取交付列表失败: %w", err)
	}
	delivered := map[string]int64{}
	itemDelivered := map[string]int64{}
	var sumBefore int64
	for rows.Next() {
		var aid string
		var q int64
		var rawItems []byte
		if err := rows.Scan(&aid, &q, &rawItems); err != nil {
			rows.Close()
			return nil, nil, err
		}
		delivered[aid] = q
		sumBefore += q
		items := parseItemQty(rawItems)
		if len(items) == 0 && len(o.Requirements) == 1 {
			// 0.2.1 之前的历史交付没有分项数据，只可能是单物品订单。
			items[o.Requirements[0].ItemID] = q
		}
		for itemID, qty := range items {
			itemDelivered[itemID] += qty
		}
	}
	rows.Close()
	// 单项/总量超过剩余需求：直接拒绝，不静默截断（2117）。
	for _, it := range req.Items {
		remaining := reqByItem[it.ItemID] - itemDelivered[it.ItemID]
		if it.Qty > remaining {
			return nil, nil, &store.TribeDeliverOverRemainingError{ItemID: it.ItemID, Remaining: remaining}
		}
	}
	// 单次交付低于下限：min(ceil(20% 总需求), 当前剩余需求)（2116）。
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
	delivered[req.AccountID] = after
	var sum int64
	for _, q := range delivered {
		sum += q
	}
	wouldFull := sum >= total
	contributors := 0
	if wouldFull {
		for _, q := range delivered {
			if float64(q) >= req.MinShare*float64(total)-1e-9 {
				contributors++
			}
		}
		if contributors < req.MinContrib {
			return nil, nil, store.ErrTribeShareLimit
		}
	}
	for _, it := range req.Items {
		res, err := tx.ExecContext(ctx,
			`UPDATE inventory_items SET qty = qty - ?, updated_at = ? WHERE account_id = ? AND item_id = ? AND qty >= ?`,
			it.Qty, 0, req.AccountID, it.ItemID, it.Qty)
		if err != nil {
			return nil, nil, fmt.Errorf("mysql: 扣除交付物品失败: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, nil, store.ErrTribeItemMissing
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tribe_order_delivery (order_id, account_id, delivered_qty, items, updated_at) VALUES (?, ?, ?, ?, 0)
		 ON DUPLICATE KEY UPDATE delivered_qty = VALUES(delivered_qty), items = VALUES(items)`,
		req.OrderID, req.AccountID, after, jsonItemQty(deliveredItems)); err != nil {
		return nil, nil, fmt.Errorf("mysql: 写入交付累计失败: %w", err)
	}
	totalDelivered := make(map[string]int64, len(itemDelivered))
	for itemID, qty := range itemDelivered {
		totalDelivered[itemID] = qty
	}
	for _, it := range req.Items {
		totalDelivered[it.ItemID] += it.Qty
	}
	for i := range o.Requirements {
		o.Requirements[i].Delivered = totalDelivered[o.Requirements[i].ItemID]
	}
	var settlements []domain.TribeOrderSettlement
	if wouldFull {
		for aid, q := range delivered {
			if float64(q) < req.MinShare*float64(total)-1e-9 {
				continue
			}
			ratio := float64(q) / float64(total)
			coins := int64(math.Floor(float64(o.RewardCoins) * ratio))
			xp := int64(math.Floor(float64(o.RewardXP) * ratio))
			if _, err := tx.ExecContext(ctx, `UPDATE accounts SET coins = coins + ?, exp = exp + ? WHERE id = ?`, coins, xp, aid); err != nil {
				return nil, nil, fmt.Errorf("mysql: 发放部落订单奖励失败: %w", err)
			}
			settlements = append(settlements, domain.TribeOrderSettlement{
				AccountID: aid, DeliveredQty: q, Ratio: ratio, RewardCoins: coins, RewardXP: xp,
			})
		}
		if req.TPPerOrder > 0 {
			if _, err := tx.ExecContext(ctx,
				`UPDATE tribe SET contribution_points = contribution_points + ? WHERE id = ?`, req.TPPerOrder, o.TribeID); err != nil {
				return nil, nil, fmt.Errorf("mysql: 增加部落 TP 失败: %w", err)
			}
		}
		settledAt := req.NowMs
		if settledAt <= 0 {
			settledAt = time.Now().UnixMilli()
		}
		o.Status = "settled"
		o.SettledAt = settledAt
		res, err := tx.ExecContext(ctx, `UPDATE tribe_order SET status = 'settled', settled_at = ? WHERE id = ? AND status = 'open'`, settledAt, o.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("mysql: 更新订单状态失败: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			// 另一实例已抢先结算，本次整体回滚，避免重复发奖。
			return nil, nil, store.ErrConflict
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tribe_order SET requirements = ? WHERE id = ?`, jsonReq(o.Requirements), o.ID); err != nil {
		return nil, nil, fmt.Errorf("mysql: 更新订单进度失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("mysql: 提交交付事务失败: %w", err)
	}
	for aid, q := range delivered {
		o.Deliveries = append(o.Deliveries, domain.TribeDelivery{OrderID: o.ID, AccountID: aid, DeliveredQty: q})
	}
	return o, settlements, nil
}

func (s *Store) RefundTribeDeliveries(ctx context.Context, tribeID int64, accountID string, nowMs int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("mysql: 开启退款事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx,
		`SELECT d.order_id, d.delivered_qty, d.items, o.requirements
		 FROM tribe_order_delivery d JOIN tribe_order o ON o.id = d.order_id
		 WHERE o.tribe_id = ? AND o.status = 'open' AND d.account_id = ? FOR UPDATE`, tribeID, accountID)
	if err != nil {
		return fmt.Errorf("mysql: 查询待退款交付失败: %w", err)
	}
	type refund struct {
		orderID string
		items   map[string]int64
		legacy  []domain.TribeOrderRequirement
		qty     int64
	}
	refunds := []refund{}
	for rows.Next() {
		var orderID string
		var qty int64
		var rawItems, rawReq []byte
		if err := rows.Scan(&orderID, &qty, &rawItems, &rawReq); err != nil {
			rows.Close()
			return err
		}
		r := refund{orderID: orderID, items: parseItemQty(rawItems), qty: qty}
		if len(r.items) == 0 {
			// 0.2.1 之前的历史交付没有分项数据，只可能是单物品订单。
			r.legacy = parseReq(rawReq)
		}
		refunds = append(refunds, r)
	}
	rows.Close()
	for _, r := range refunds {
		// 逐项原路退回，不依赖需求数组的顺序。
		itemIDs := make([]string, 0, len(r.items))
		for itemID := range r.items {
			itemIDs = append(itemIDs, itemID)
		}
		sort.Strings(itemIDs)
		for _, itemID := range itemIDs {
			if qty := r.items[itemID]; qty > 0 {
				if err := addInventory(ctx, tx, accountID, itemID, qty, nowMs); err != nil {
					return err
				}
			}
		}
		if len(r.legacy) == 1 {
			for _, req := range r.legacy {
				if err := addInventory(ctx, tx, accountID, req.ItemID, r.qty, nowMs); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tribe_order_delivery WHERE order_id = ? AND account_id = ?`, r.orderID, accountID); err != nil {
			return fmt.Errorf("mysql: 清理交付记录失败: %w", err)
		}
	}
	return tx.Commit()
}

func addInventory(ctx context.Context, tx *sql.Tx, accountID, itemID string, qty, nowMs int64) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO inventory_items (account_id, item_id, qty, updated_at) VALUES (?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE qty = qty + VALUES(qty), updated_at = VALUES(updated_at)`,
		accountID, itemID, qty, nowMs); err != nil {
		return fmt.Errorf("mysql: 退回收物失败: %w", err)
	}
	return nil
}

func (s *Store) TribeWarehouse(ctx context.Context, tribeID int64) ([]domain.TribeWarehouseItem, int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT item_id, qty, updated_at FROM tribe_warehouse WHERE tribe_id = ? AND qty > 0 ORDER BY item_id`, tribeID)
	if err != nil {
		return nil, 0, fmt.Errorf("mysql: 读取部落仓库失败: %w", err)
	}
	defer rows.Close()
	items := []domain.TribeWarehouseItem{}
	var used int64
	for rows.Next() {
		var it domain.TribeWarehouseItem
		it.TribeID = tribeID
		if err := rows.Scan(&it.ItemID, &it.Qty, &it.UpdatedAt); err != nil {
			return nil, 0, err
		}
		items = append(items, it)
		used += it.Qty
	}
	return items, used, rows.Err()
}

func (s *Store) TribeWarehouseOp(ctx context.Context, tribeID int64, accountID, memberName, action, itemID string, qty, capacity int64, logID string, nowMs int64) (*domain.TribeWarehouseResult, error) {
	if qty <= 0 {
		return nil, store.ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("mysql: 开启仓库事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := tx.QueryRowContext(ctx, `SELECT id FROM accounts WHERE id = ? FOR UPDATE`, accountID).Scan(new(string)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, store.ErrNotFound
		}
		return nil, fmt.Errorf("mysql: 锁定账号失败: %w", err)
	}
	var used int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(qty),0) FROM tribe_warehouse WHERE tribe_id = ? FOR UPDATE`, tribeID).Scan(&used); err != nil {
		return nil, fmt.Errorf("mysql: 统计仓库容量失败: %w", err)
	}
	var whQty int64
	_ = tx.QueryRowContext(ctx,
		`SELECT COALESCE(qty,0) FROM tribe_warehouse WHERE tribe_id = ? AND item_id = ?`, tribeID, itemID).Scan(&whQty)
	var myQty int64
	_ = tx.QueryRowContext(ctx,
		`SELECT COALESCE(qty,0) FROM inventory_items WHERE account_id = ? AND item_id = ?`, accountID, itemID).Scan(&myQty)
	switch action {
	case "deposit":
		if myQty < qty {
			return nil, store.ErrTribeItemMissing
		}
		if used+qty > capacity {
			return nil, store.ErrTribeCapacity
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE inventory_items SET qty = qty - ?, updated_at = ? WHERE account_id = ? AND item_id = ?`,
			qty, nowMs, accountID, itemID); err != nil {
			return nil, fmt.Errorf("mysql: 扣除背包失败: %w", err)
		}
		myQty -= qty
		whQty += qty
	case "withdraw":
		if whQty < qty {
			return nil, store.ErrTribeItemMissing
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO inventory_items (account_id, item_id, qty, updated_at) VALUES (?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE qty = qty + VALUES(qty), updated_at = VALUES(updated_at)`,
			accountID, itemID, qty, nowMs); err != nil {
			return nil, fmt.Errorf("mysql: 返还背包失败: %w", err)
		}
		myQty += qty
		whQty -= qty
	default:
		return nil, store.ErrConflict
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tribe_warehouse (tribe_id, item_id, qty, updated_at) VALUES (?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE qty = VALUES(qty), updated_at = VALUES(updated_at)`,
		tribeID, itemID, whQty, nowMs); err != nil {
		return nil, fmt.Errorf("mysql: 写入部落仓库失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tribe_warehouse_log (id, tribe_id, account_id, member_name, action, item_id, qty, balance_after, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		logID, tribeID, accountID, memberName, action, itemID, qty, whQty, nowMs); err != nil {
		return nil, fmt.Errorf("mysql: 写入仓库日志失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("mysql: 提交仓库事务失败: %w", err)
	}
	usedAfter := used
	if action == "deposit" {
		usedAfter += qty
	} else {
		usedAfter -= qty
	}
	return &domain.TribeWarehouseResult{
		Action: action, ItemID: itemID, Qty: qty,
		WarehouseUsed: usedAfter, WarehouseCapacity: capacity,
		WarehouseItemQty: whQty, MyItemQty: myQty,
	}, nil
}

func (s *Store) TribeWarehouseLogs(ctx context.Context, tribeID int64, limit int, beforeID string) ([]domain.TribeWarehouseLog, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := `SELECT id, tribe_id, account_id, member_name, action, item_id, qty, balance_after, created_at
	          FROM tribe_warehouse_log WHERE tribe_id = ?`
	args := []any{tribeID}
	if beforeID != "" {
		var created int64
		if err := s.db.QueryRowContext(ctx, `SELECT created_at FROM tribe_warehouse_log WHERE id = ?`, beforeID).Scan(&created); err == nil {
			query += ` AND created_at < ?`
			args = append(args, created)
		}
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取仓库日志失败: %w", err)
	}
	defer rows.Close()
	out := make([]domain.TribeWarehouseLog, 0, limit)
	for rows.Next() {
		var l domain.TribeWarehouseLog
		if err := rows.Scan(&l.ID, &l.TribeID, &l.AccountID, &l.MemberName, &l.Action, &l.ItemID, &l.Qty, &l.BalanceAfter, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

var _ = strings.TrimSpace
