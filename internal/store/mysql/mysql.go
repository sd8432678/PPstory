// Package mysql 提供基于 MySQL 8.0 的仓储实现。
// 账号聚合在单事务内读取并加行锁（SELECT ... FOR UPDATE），
// 结算函数成功后才整体写回，对应 schema 见 deploy/sql/0001_init.sql。
package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/store"
)

// MySQL 错误码。
const (
	errDupEntry        = 1062
	errLockWaitTimeout = 1205
	errDeadlock        = 1213
)

// Options 连接池参数。
type Options struct {
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// Store MySQL 仓储。
type Store struct {
	db *sql.DB
}

// Open 建立连接并做一次连通性检查，避免服务“假启动”。
func Open(ctx context.Context, opts Options) (*Store, error) {
	db, err := sql.Open("mysql", opts.DSN)
	if err != nil {
		return nil, fmt.Errorf("mysql: 打开连接失败: %w", err)
	}
	if opts.MaxOpenConns > 0 {
		db.SetMaxOpenConns(opts.MaxOpenConns)
	}
	if opts.MaxIdleConns > 0 {
		db.SetMaxIdleConns(opts.MaxIdleConns)
	}
	if opts.ConnMaxLifetime > 0 {
		db.SetConnMaxLifetime(opts.ConnMaxLifetime)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("mysql: 连接检查失败: %w", err)
	}
	return &Store{db: db}, nil
}

// Close 关闭连接池。
func (s *Store) Close() error { return s.db.Close() }

// GetAccount 读取账号聚合。
func (s *Store) GetAccount(ctx context.Context, id string) (*domain.Account, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("mysql: 开启只读事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	acct, err := loadAccount(ctx, tx, id, false)
	if err != nil {
		return nil, err
	}
	return acct, nil
}

// ListAccounts 按注册时间倒序返回账号摘要。
func (s *Store) ListAccounts(ctx context.Context, excludeID string, limit int) ([]domain.PlayerSummary, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, nickname, level, plot_count FROM accounts
		 WHERE id <> ? ORDER BY created_at DESC LIMIT ?`, excludeID, limit)
	if err != nil {
		return nil, fmt.Errorf("mysql: 查询账号列表失败: %w", err)
	}
	defer rows.Close()
	out := make([]domain.PlayerSummary, 0, limit)
	for rows.Next() {
		var p domain.PlayerSummary
		if err := rows.Scan(&p.ID, &p.Nickname, &p.Level, &p.PlotCount); err != nil {
			return nil, fmt.Errorf("mysql: 读取账号列表失败: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetOrCreateAccount 按设备号查找或创建账号。
func (s *Store) GetOrCreateAccount(ctx context.Context, deviceID, nickname string, initFn func(*domain.Account) error) (*domain.Account, bool, error) {
	existing, err := s.getAccountByDevice(ctx, deviceID)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, false, err
	}

	for attempt := 0; attempt < 3; attempt++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, false, fmt.Errorf("mysql: 开启事务失败: %w", err)
		}
		now := time.Now().UnixMilli()
		acct := &domain.Account{
			ID:        idgen.New("acc"),
			DeviceID:  deviceID,
			Nickname:  nickname,
			Level:     1,
			Inventory: make(map[string]int64),
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := initFn(acct); err != nil {
			_ = tx.Rollback()
			return nil, false, err
		}
		if err := saveAccount(ctx, tx, acct); err != nil {
			_ = tx.Rollback()
			if isDup(err) {
				// 并发创建：回查已存在账号。
				got, getErr := s.getAccountByDevice(ctx, deviceID)
				if getErr == nil {
					return got, false, nil
				}
			}
			return nil, false, err
		}
		if err := tx.Commit(); err != nil {
			return nil, false, fmt.Errorf("mysql: 提交创建账号失败: %w", err)
		}
		return domain.CloneAccount(acct), true, nil
	}
	return nil, false, errors.New("mysql: 创建账号重试次数耗尽")
}

// Update 在单事务内执行多账号结算。死锁/锁等待超时会自动重试。
func (s *Store) Update(ctx context.Context, fn func(tx store.Tx) error) error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		err := s.runTx(ctx, fn)
		if err == nil {
			return nil
		}
		if !isRetryable(err) {
			return err
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 20 * time.Millisecond):
		}
	}
	return fmt.Errorf("mysql: 事务重试耗尽: %w", lastErr)
}

// ListStealsByVictim 查询“谁偷了我”，按时间倒序。
func (s *Store) ListStealsByVictim(ctx context.Context, victimID string, limit int) ([]domain.StealRecord, error) {
	return s.listSteals(ctx, "victim_id", victimID, limit)
}

// ListStealsByThief 查询“我偷了谁”，按时间倒序。
func (s *Store) ListStealsByThief(ctx context.Context, thiefID string, limit int) ([]domain.StealRecord, error) {
	return s.listSteals(ctx, "thief_id", thiefID, limit)
}

func (s *Store) listSteals(ctx context.Context, column, accountID string, limit int) ([]domain.StealRecord, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if column != "thief_id" && column != "victim_id" { // 防注入：仅允许内部常量
		return nil, errors.New("mysql: 非法的查询列")
	}
	query := `SELECT id, thief_id, thief_nickname, victim_id, victim_nickname,
	                 victim_plot_index, crop_id, qty, cycle_key, created_at
	          FROM steal_records WHERE ` + column + ` = ? ORDER BY created_at DESC LIMIT ?`
	rows, err := s.db.QueryContext(ctx, query, accountID, limit)
	if err != nil {
		return nil, fmt.Errorf("mysql: 查询偷菜流水失败: %w", err)
	}
	defer rows.Close()
	out := make([]domain.StealRecord, 0, limit)
	for rows.Next() {
		var r domain.StealRecord
		if err := rows.Scan(&r.ID, &r.ThiefID, &r.ThiefNickname, &r.VictimID, &r.VictimNickname,
			&r.PlotIndex, &r.CropID, &r.Qty, &r.CycleKey, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("mysql: 读取偷菜流水失败: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) getAccountByDevice(ctx context.Context, deviceID string) (*domain.Account, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM accounts WHERE device_id = ?`, deviceID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mysql: 按设备号查询账号失败: %w", err)
	}
	return s.GetAccount(ctx, id)
}

func (s *Store) runTx(ctx context.Context, fn func(tx store.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("mysql: 开启事务失败: %w", err)
	}
	t := &txn{ctx: ctx, tx: tx, accounts: make(map[string]*domain.Account)}
	if err := fn(t); err != nil {
		_ = tx.Rollback()
		return err
	}
	for _, id := range t.order {
		if err := saveAccount(ctx, tx, t.accounts[id]); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	for _, rec := range t.records {
		r := rec
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO steal_records
			 (id, thief_id, thief_nickname, victim_id, victim_nickname, victim_plot_index, crop_id, qty, cycle_key, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, r.ThiefID, r.ThiefNickname, r.VictimID, r.VictimNickname, r.PlotIndex, r.CropID, r.Qty, r.CycleKey, r.CreatedAt); err != nil {
			_ = tx.Rollback()
			if isDup(err) {
				return store.ErrConflict
			}
			return fmt.Errorf("mysql: 写入偷菜流水失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("mysql: 提交事务失败: %w", err)
	}
	return nil
}

type txn struct {
	ctx      context.Context
	tx       *sql.Tx
	accounts map[string]*domain.Account
	order    []string
	records  []domain.StealRecord
}

func (t *txn) Account(ctx context.Context, id string) (*domain.Account, error) {
	if a, ok := t.accounts[id]; ok {
		return a, nil
	}
	acct, err := loadAccount(ctx, t.tx, id, true)
	if err != nil {
		return nil, err
	}
	t.accounts[id] = acct
	t.order = append(t.order, id)
	return acct, nil
}

func (t *txn) StealExists(ctx context.Context, thiefID, cycleKey string) (bool, error) {
	for _, r := range t.records {
		if r.ThiefID == thiefID && r.CycleKey == cycleKey {
			return true, nil
		}
	}
	var one int
	err := t.tx.QueryRowContext(ctx,
		`SELECT 1 FROM steal_records WHERE thief_id = ? AND cycle_key = ? LIMIT 1`,
		thiefID, cycleKey).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("mysql: 查询偷菜去重失败: %w", err)
	}
	return true, nil
}

func (t *txn) AddStealRecord(ctx context.Context, rec *domain.StealRecord) error {
	for _, r := range t.records {
		if r.ThiefID == rec.ThiefID && r.CycleKey == rec.CycleKey {
			return store.ErrConflict
		}
	}
	t.records = append(t.records, *rec)
	return nil
}

const accountColumns = `id, device_id, nickname, level, coins, exp, plot_count, quest_step, quest_counters, flags, last_refill_at, created_at, updated_at`

func loadAccount(ctx context.Context, tx *sql.Tx, id string, forUpdate bool) (*domain.Account, error) {
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE id = ?`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	a := &domain.Account{Inventory: make(map[string]int64), QuestCounters: make(map[string]int64)}
	var counters []byte
	err := tx.QueryRowContext(ctx, query, id).Scan(
		&a.ID, &a.DeviceID, &a.Nickname, &a.Level, &a.Coins, &a.Exp, &a.PlotCount,
		&a.QuestStep, &counters, &a.Flags, &a.LastRefillAt, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取账号失败: %w", err)
	}
	if len(counters) > 0 {
		if err := json.Unmarshal(counters, &a.QuestCounters); err != nil {
			return nil, fmt.Errorf("mysql: 解析新手链计数器失败: %w", err)
		}
		if a.QuestCounters == nil {
			a.QuestCounters = make(map[string]int64)
		}
	}

	rows, err := tx.QueryContext(ctx,
		`SELECT plot_index, unlocked, state, crop_id, planted_at, ripe_at, yield_total, stolen_qty, steal_count
		 FROM plots WHERE account_id = ? ORDER BY plot_index`, id)
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取地块失败: %w", err)
	}
	for rows.Next() {
		var p domain.Plot
		if err := rows.Scan(&p.Index, &p.Unlocked, &p.State, &p.CropID, &p.PlantedAt, &p.RipeAt,
			&p.YieldTotal, &p.StolenQty, &p.StealCount); err != nil {
			rows.Close()
			return nil, fmt.Errorf("mysql: 解析地块失败: %w", err)
		}
		a.Plots = append(a.Plots, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("mysql: 读取地块失败: %w", err)
	}

	rows, err = tx.QueryContext(ctx,
		`SELECT item_id, qty FROM inventory_items WHERE account_id = ? AND qty > 0`, id)
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取仓库失败: %w", err)
	}
	for rows.Next() {
		var itemID string
		var qty int64
		if err := rows.Scan(&itemID, &qty); err != nil {
			rows.Close()
			return nil, fmt.Errorf("mysql: 解析仓库失败: %w", err)
		}
		a.Inventory[itemID] = qty
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("mysql: 读取仓库失败: %w", err)
	}

	rows, err = tx.QueryContext(ctx,
		`SELECT id, status, reward_coins, reward_exp, created_at, expires_at, completed_at
		 FROM orders WHERE account_id = ? ORDER BY created_at`, id)
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取订单失败: %w", err)
	}
	index := make(map[string]int)
	for rows.Next() {
		var o domain.Order
		o.AccountID = id
		if err := rows.Scan(&o.ID, &o.Status, &o.RewardCoins, &o.RewardExp, &o.CreatedAt, &o.ExpiresAt, &o.CompletedAt); err != nil {
			rows.Close()
			return nil, fmt.Errorf("mysql: 解析订单失败: %w", err)
		}
		index[o.ID] = len(a.Orders)
		a.Orders = append(a.Orders, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("mysql: 读取订单失败: %w", err)
	}

	if len(a.Orders) > 0 {
		rows, err = tx.QueryContext(ctx,
			`SELECT oi.order_id, oi.direction, oi.item_id, oi.qty
			 FROM order_items oi JOIN orders o ON o.id = oi.order_id
			 WHERE o.account_id = ?`, id)
		if err != nil {
			return nil, fmt.Errorf("mysql: 读取订单条目失败: %w", err)
		}
		for rows.Next() {
			var orderID, direction, itemID string
			var qty int64
			if err := rows.Scan(&orderID, &direction, &itemID, &qty); err != nil {
				rows.Close()
				return nil, fmt.Errorf("mysql: 解析订单条目失败: %w", err)
			}
			idx, ok := index[orderID]
			if !ok {
				continue
			}
			item := domain.ItemQty{ItemID: itemID, Qty: qty}
			if direction == domain.OrderItemReward {
				a.Orders[idx].RewardItems = append(a.Orders[idx].RewardItems, item)
			} else {
				a.Orders[idx].Requirements = append(a.Orders[idx].Requirements, item)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("mysql: 读取订单条目失败: %w", err)
		}
	}
	return a, nil
}

func saveAccount(ctx context.Context, tx *sql.Tx, a *domain.Account) error {
	a.UpdatedAt = time.Now().UnixMilli()
	counters := []byte("{}")
	if len(a.QuestCounters) > 0 {
		raw, err := json.Marshal(a.QuestCounters)
		if err != nil {
			return fmt.Errorf("mysql: 序列化新手链计数器失败: %w", err)
		}
		counters = raw
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO accounts (id, device_id, nickname, level, coins, exp, plot_count, quest_step, quest_counters,
		                       flags, last_refill_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE nickname = VALUES(nickname), level = VALUES(level), coins = VALUES(coins),
		   exp = VALUES(exp), plot_count = VALUES(plot_count), quest_step = VALUES(quest_step),
		   quest_counters = VALUES(quest_counters), flags = VALUES(flags),
		   last_refill_at = VALUES(last_refill_at),
		   updated_at = VALUES(updated_at)`,
		a.ID, a.DeviceID, a.Nickname, a.Level, a.Coins, a.Exp, a.PlotCount, a.QuestStep, counters,
		a.Flags, a.LastRefillAt, a.CreatedAt, a.UpdatedAt)
	if err != nil {
		return fmt.Errorf("mysql: 保存账号失败: %w", err)
	}

	for _, p := range a.Plots {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO plots (account_id, plot_index, unlocked, state, crop_id, planted_at, ripe_at,
			                    yield_total, stolen_qty, steal_count)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE unlocked = VALUES(unlocked), state = VALUES(state), crop_id = VALUES(crop_id),
			   planted_at = VALUES(planted_at), ripe_at = VALUES(ripe_at), yield_total = VALUES(yield_total),
			   stolen_qty = VALUES(stolen_qty), steal_count = VALUES(steal_count)`,
			a.ID, p.Index, p.Unlocked, p.State, p.CropID, p.PlantedAt, p.RipeAt,
			p.YieldTotal, p.StolenQty, p.StealCount); err != nil {
			return fmt.Errorf("mysql: 保存地块失败: %w", err)
		}
	}

	// 仓库按“全量覆盖”落库：先清空该账号的仓库行再写入当前快照。
	// 只做 upsert 的话，出售把某个物品卖到 0 后内存里删了键，DB 里旧行仍在，
	// 下次读取会把卖掉的产物“还原”回来（线上 P0）。
	if _, err := tx.ExecContext(ctx, `DELETE FROM inventory_items WHERE account_id = ?`, a.ID); err != nil {
		return fmt.Errorf("mysql: 清理仓库失败: %w", err)
	}
	for itemID, qty := range a.Inventory {
		if qty <= 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO inventory_items (account_id, item_id, qty, updated_at)
			 VALUES (?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE qty = VALUES(qty), updated_at = VALUES(updated_at)`,
			a.ID, itemID, qty, a.UpdatedAt); err != nil {
			return fmt.Errorf("mysql: 保存仓库失败: %w", err)
		}
	}

	for _, o := range a.Orders {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO orders (id, account_id, status, reward_coins, reward_exp, created_at, expires_at, completed_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE status = VALUES(status), completed_at = VALUES(completed_at)`,
			o.ID, a.ID, o.Status, o.RewardCoins, o.RewardExp, o.CreatedAt, o.ExpiresAt, o.CompletedAt); err != nil {
			return fmt.Errorf("mysql: 保存订单失败: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM order_items WHERE order_id = ?`, o.ID); err != nil {
			return fmt.Errorf("mysql: 清理订单条目失败: %w", err)
		}
		for _, item := range o.Requirements {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO order_items (order_id, direction, item_id, qty) VALUES (?, ?, ?, ?)`,
				o.ID, domain.OrderItemRequire, item.ItemID, item.Qty); err != nil {
				return fmt.Errorf("mysql: 保存订单需求失败: %w", err)
			}
		}
		for _, item := range o.RewardItems {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO order_items (order_id, direction, item_id, qty) VALUES (?, ?, ?, ?)`,
				o.ID, domain.OrderItemReward, item.ItemID, item.Qty); err != nil {
				return fmt.Errorf("mysql: 保存订单奖励失败: %w", err)
			}
		}
	}
	return nil
}

func isDup(err error) bool {
	var me *mysqldriver.MySQLError
	return errors.As(err, &me) && me.Number == errDupEntry
}

func isRetryable(err error) bool {
	var me *mysqldriver.MySQLError
	if !errors.As(err, &me) {
		return false
	}
	return me.Number == errDeadlock || me.Number == errLockWaitTimeout
}
