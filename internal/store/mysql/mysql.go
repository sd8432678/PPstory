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
	"hash/fnv"
	"strconv"
	"strings"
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

// ListNeighborCandidates 返回通过硬过滤的邻居候选。
// 可偷价值只统计“田里已成熟且未被偷满”的地块，与偷菜结算同源（封盘产量 − 已被偷数量）。
func (s *Store) ListNeighborCandidates(ctx context.Context, viewerID string, f domain.NeighborFilter, limit int) ([]domain.NeighborCandidate, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	args := []any{viewerID, f.DayStartMs, viewerID, (f.NowMs / 1000) - f.LastLoginWithinSeconds, f.NowMs - f.MinAccountAgeSeconds*1000}
	query := `SELECT a.id, a.nickname, a.level, a.plot_count, a.is_npc, a.created_at, a.last_login_at,
	                 COALESCE(np.last_stolen_at, 0), COALESCE(s.cnt, 0)
	          FROM accounts a
	          LEFT JOIN neighbor_pair np ON np.player_id = ? AND np.target_id = a.id
	          LEFT JOIN (
	              SELECT victim_id, COUNT(*) AS cnt FROM steal_records
	              WHERE created_at >= ? GROUP BY victim_id
	          ) s ON s.victim_id = a.id
	          WHERE a.id <> ? AND a.last_login_at >= ?
	            AND (a.is_npc = 1 OR a.created_at <= ?)`
	if f.ExcludeDailyStolenMax {
		query += ` AND COALESCE(s.cnt, 0) < ?`
		args = append(args, f.DailyStolenMax)
	}
	// 阶段 2：排除同部落候选（未加入部落时不加条件）。
	if f.ExcludeTribeID != 0 {
		query += ` AND (a.tribe_id IS NULL OR a.tribe_id <> ?)`
		args = append(args, f.ExcludeTribeID)
	}
	query += ` ORDER BY a.last_login_at DESC, a.id ASC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("mysql: 查询邻居候选失败: %w", err)
	}
	defer rows.Close()
	out := make([]domain.NeighborCandidate, 0, limit)
	for rows.Next() {
		c := domain.NeighborCandidate{StealableQty: make(map[string]int)}
		if err := rows.Scan(&c.ID, &c.Nickname, &c.Level, &c.PlotCount, &c.IsNPC, &c.CreatedAt, &c.LastLoginAt,
			&c.LastStolenAt, &c.StolenToday); err != nil {
			return nil, fmt.Errorf("mysql: 读取邻居候选失败: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("mysql: 读取邻居候选失败: %w", err)
	}
	if len(out) == 0 {
		return out, nil
	}

	index := make(map[string]int, len(out))
	ids := make([]any, 0, len(out)+1)
	for i := range out {
		index[out[i].ID] = i
		ids = append(ids, out[i].ID)
	}
	ids = append(ids, f.NowMs)
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(out)), ",")
	rows, err = s.db.QueryContext(ctx,
		`SELECT account_id, crop_id, SUM(yield_total - stolen_qty) AS qty
		 FROM plots
		 WHERE account_id IN (`+placeholders+`) AND crop_id <> '' AND unlocked = 1
		   AND yield_total > stolen_qty AND ripe_at > 0 AND ripe_at <= ?
		 GROUP BY account_id, crop_id`, ids...)
	if err != nil {
		return nil, fmt.Errorf("mysql: 查询邻居可偷价值失败: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var accountID, cropID string
		var qty int
		if err := rows.Scan(&accountID, &cropID, &qty); err != nil {
			return nil, fmt.Errorf("mysql: 读取邻居可偷价值失败: %w", err)
		}
		if i, ok := index[accountID]; ok {
			out[i].StealableQty[cropID] = qty
		}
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
			// 并发建号会在订单/地块行上偶发死锁：退避后重开事务，避免直接冒泡成 500。
			if isRetryable(err) {
				select {
				case <-ctx.Done():
					return nil, false, ctx.Err()
				case <-time.After(time.Duration(attempt+1) * 20 * time.Millisecond):
				}
				continue
			}
			return nil, false, err
		}
		if err := tx.Commit(); err != nil {
			if isRetryable(err) {
				select {
				case <-ctx.Done():
					return nil, false, ctx.Err()
				case <-time.After(time.Duration(attempt+1) * 20 * time.Millisecond):
				}
				continue
			}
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
	for _, pair := range t.pairs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO neighbor_pair (player_id, target_id, last_stolen_at) VALUES (?, ?, ?)
			 ON DUPLICATE KEY UPDATE last_stolen_at = VALUES(last_stolen_at)`,
			pair.playerID, pair.targetID, pair.at); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("mysql: 写入邻居新鲜度失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("mysql: 提交事务失败: %w", err)
	}
	return nil
}

type neighborPair struct {
	playerID string
	targetID string
	at       int64
}

type txn struct {
	ctx      context.Context
	tx       *sql.Tx
	accounts map[string]*domain.Account
	order    []string
	records  []domain.StealRecord
	pairs    []neighborPair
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

func (t *txn) TouchNeighborPair(ctx context.Context, playerID, targetID string, at int64) error {
	t.pairs = append(t.pairs, neighborPair{playerID: playerID, targetID: targetID, at: at})
	return nil
}

func (t *txn) CountStealsByVictim(ctx context.Context, victimID string, sinceMs int64) (int, error) {
	var n int
	if err := t.tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM steal_records WHERE victim_id = ? AND created_at >= ?`, victimID, sinceMs).Scan(&n); err != nil {
		return 0, fmt.Errorf("mysql: 统计被偷次数失败: %w", err)
	}
	for _, r := range t.records {
		if r.VictimID == victimID && r.CreatedAt >= sinceMs {
			n++
		}
	}
	return n, nil
}

const accountColumns = `a.id, a.device_id, a.nickname, a.level, a.coins, a.exp, a.plot_count,
	a.quest_step, a.quest_counters, a.flags, a.is_npc,
	COALESCE(s.last_refill_point, a.last_refill_at) AS last_refill_point,
	a.last_login_at, a.created_at, a.updated_at, COALESCE(a.tribe_id, 0)`

func loadAccount(ctx context.Context, tx *sql.Tx, id string, forUpdate bool) (*domain.Account, error) {
	query := `SELECT ` + accountColumns + ` FROM accounts a
		LEFT JOIN order_slot_state s ON s.player_id = a.id WHERE a.id = ?`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	a := &domain.Account{Inventory: make(map[string]int64), QuestCounters: make(map[string]int64)}
	var counters []byte
	err := tx.QueryRowContext(ctx, query, id).Scan(
		&a.ID, &a.DeviceID, &a.Nickname, &a.Level, &a.Coins, &a.Exp, &a.PlotCount,
		&a.QuestStep, &counters, &a.Flags, &a.IsNPC, &a.LastRefillPoint, &a.LastLoginAt, &a.CreatedAt, &a.UpdatedAt, &a.TribeID)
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
	// 记录加载时签名：保存时据此跳过未变化的地块/订单，消除写放大。
	a.PlotSig = plotsSig(a.Plots)
	a.OrderSig = ordersSig(a.Orders)
	return a, nil
}

// plotsSig 计算地块集合的内容签名，用于判断是否需要落库。
func plotsSig(plots []domain.Plot) string {
	h := fnv.New64a()
	for _, p := range plots {
		fmt.Fprintf(h, "%d|%t|%s|%s|%d|%d|%d|%d|%d;",
			p.Index, p.Unlocked, p.State, p.CropID, p.PlantedAt, p.RipeAt, p.YieldTotal, p.StolenQty, p.StealCount)
	}
	return strconv.FormatUint(h.Sum64(), 16)
}

// ordersSig 计算订单集合的内容签名（含状态、封盘奖励与明细）。
func ordersSig(orders []domain.Order) string {
	h := fnv.New64a()
	for _, o := range orders {
		fmt.Fprintf(h, "%s|%s|%d|%d|%d|%d|%d;", o.ID, o.Status, o.RewardCoins, o.RewardExp, o.CreatedAt, o.ExpiresAt, o.CompletedAt)
		for _, it := range o.Requirements {
			fmt.Fprintf(h, "r:%s:%d;", it.ItemID, it.Qty)
		}
		for _, it := range o.RewardItems {
			fmt.Fprintf(h, "w:%s:%d;", it.ItemID, it.Qty)
		}
	}
	return strconv.FormatUint(h.Sum64(), 16)
}

// upsertPlots 把整个地块集合合并成一条多值 upsert。
func upsertPlots(ctx context.Context, tx *sql.Tx, a *domain.Account) error {
	if len(a.Plots) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString(`INSERT INTO plots (account_id, plot_index, unlocked, state, crop_id, planted_at, ripe_at,
	                    yield_total, stolen_qty, steal_count) VALUES `)
	args := make([]any, 0, len(a.Plots)*10)
	for i, p := range a.Plots {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString("(?,?,?,?,?,?,?,?,?,?)")
		args = append(args, a.ID, p.Index, p.Unlocked, p.State, p.CropID, p.PlantedAt, p.RipeAt,
			p.YieldTotal, p.StolenQty, p.StealCount)
	}
	b.WriteString(` ON DUPLICATE KEY UPDATE unlocked = VALUES(unlocked), state = VALUES(state), crop_id = VALUES(crop_id),
	   planted_at = VALUES(planted_at), ripe_at = VALUES(ripe_at), yield_total = VALUES(yield_total),
	   stolen_qty = VALUES(stolen_qty), steal_count = VALUES(steal_count)`)
	if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
		return fmt.Errorf("mysql: 保存地块失败: %w", err)
	}
	return nil
}

// saveInventory 全量覆盖仓库：一条删除 + 一条多值插入。
func saveInventory(ctx context.Context, tx *sql.Tx, a *domain.Account) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM inventory_items WHERE account_id = ?`, a.ID); err != nil {
		return fmt.Errorf("mysql: 清理仓库失败: %w", err)
	}
	var b strings.Builder
	b.WriteString(`INSERT INTO inventory_items (account_id, item_id, qty, updated_at) VALUES `)
	args := make([]any, 0, len(a.Inventory)*4)
	n := 0
	for itemID, qty := range a.Inventory {
		if qty <= 0 {
			continue
		}
		if n > 0 {
			b.WriteByte(',')
		}
		b.WriteString("(?,?,?,?)")
		args = append(args, a.ID, itemID, qty, a.UpdatedAt)
		n++
	}
	if n == 0 {
		return nil
	}
	b.WriteString(` ON DUPLICATE KEY UPDATE qty = VALUES(qty), updated_at = VALUES(updated_at)`)
	if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
		return fmt.Errorf("mysql: 保存仓库失败: %w", err)
	}
	return nil
}

// saveOrders 写入订单集合：订单行多值 upsert，明细整体重写（1 删 + 1 多值插入）。
func saveOrders(ctx context.Context, tx *sql.Tx, a *domain.Account) error {
	if len(a.Orders) == 0 {
		return deleteMissingOrders(ctx, tx, a)
	}
	var b strings.Builder
	b.WriteString(`INSERT INTO orders (id, account_id, status, reward_coins, reward_exp, created_at, expires_at, completed_at) VALUES `)
	args := make([]any, 0, len(a.Orders)*8)
	ids := make([]any, 0, len(a.Orders))
	for i, o := range a.Orders {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString("(?,?,?,?,?,?,?,?)")
		args = append(args, o.ID, a.ID, o.Status, o.RewardCoins, o.RewardExp, o.CreatedAt, o.ExpiresAt, o.CompletedAt)
		ids = append(ids, o.ID)
	}
	b.WriteString(` ON DUPLICATE KEY UPDATE status = VALUES(status), completed_at = VALUES(completed_at)`)
	if _, err := tx.ExecContext(ctx, b.String(), args...); err != nil {
		return fmt.Errorf("mysql: 保存订单失败: %w", err)
	}

	del := `DELETE FROM order_items WHERE order_id IN (?` + strings.Repeat(",?", len(ids)-1) + `)`
	if _, err := tx.ExecContext(ctx, del, ids...); err != nil {
		return fmt.Errorf("mysql: 清理订单条目失败: %w", err)
	}
	var ib strings.Builder
	ib.WriteString(`INSERT INTO order_items (order_id, direction, item_id, qty) VALUES `)
	iargs := make([]any, 0, 16)
	n := 0
	for _, o := range a.Orders {
		for _, item := range o.Requirements {
			if n > 0 {
				ib.WriteByte(',')
			}
			ib.WriteString("(?,?,?,?)")
			iargs = append(iargs, o.ID, domain.OrderItemRequire, item.ItemID, item.Qty)
			n++
		}
		for _, item := range o.RewardItems {
			if n > 0 {
				ib.WriteByte(',')
			}
			ib.WriteString("(?,?,?,?)")
			iargs = append(iargs, o.ID, domain.OrderItemReward, item.ItemID, item.Qty)
			n++
		}
	}
	if n > 0 {
		if _, err := tx.ExecContext(ctx, ib.String(), iargs...); err != nil {
			return fmt.Errorf("mysql: 保存订单条目失败: %w", err)
		}
	}
	return deleteMissingOrders(ctx, tx, a)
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
		                       flags, is_npc, last_refill_at, last_login_at, created_at, updated_at, tribe_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, 0))
		 ON DUPLICATE KEY UPDATE nickname = VALUES(nickname), level = VALUES(level), coins = VALUES(coins),
		   exp = VALUES(exp), plot_count = VALUES(plot_count), quest_step = VALUES(quest_step),
		   quest_counters = VALUES(quest_counters), flags = VALUES(flags), is_npc = VALUES(is_npc),
		   last_refill_at = VALUES(last_refill_at), last_login_at = VALUES(last_login_at),
		   updated_at = VALUES(updated_at), tribe_id = VALUES(tribe_id)`,
		a.ID, a.DeviceID, a.Nickname, a.Level, a.Coins, a.Exp, a.PlotCount, a.QuestStep, counters,
		a.Flags, a.IsNPC, a.LastRefillPoint, a.LastLoginAt, a.CreatedAt, a.UpdatedAt, a.TribeID)
	if err != nil {
		return fmt.Errorf("mysql: 保存账号失败: %w", err)
	}
	if err := saveOrderSlotState(ctx, tx, a); err != nil {
		return err
	}

	// 地块只在内容变化时写入；24 个地块合并成一条多值 upsert，避免 24 次往返。
	if sig := plotsSig(a.Plots); sig != a.PlotSig {
		if err := upsertPlots(ctx, tx, a); err != nil {
			return err
		}
		a.PlotSig = sig
	}

	// 仓库按“全量覆盖”落库：先清空该账号的仓库行再写入当前快照。
	// 只做 upsert 的话，出售把某个物品卖到 0 后内存里删了键，DB 里旧行仍在，
	// 下次读取会把卖掉的产物“还原”回来（线上 P0）。
	if err := saveInventory(ctx, tx, a); err != nil {
		return err
	}

	// 订单只在结构/状态变化时写入（出售、收获不改订单），避免每次结算重写全部订单明细。
	if sig := ordersSig(a.Orders); sig != a.OrderSig {
		if err := saveOrders(ctx, tx, a); err != nil {
			return err
		}
		a.OrderSig = sig
	}
	return nil
}

// deleteMissingOrders 删除聚合里已经不存在的订单行。
// 过期槽位与新手首单是“从聚合里移除”，不做全量覆盖会留下幽灵订单。
func deleteMissingOrders(ctx context.Context, tx *sql.Tx, a *domain.Account) error {
	if len(a.Orders) == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM orders WHERE account_id = ?`, a.ID); err != nil {
			return fmt.Errorf("mysql: 清理订单失败: %w", err)
		}
		return nil
	}
	args := make([]any, 0, len(a.Orders)+1)
	args = append(args, a.ID)
	for _, o := range a.Orders {
		args = append(args, o.ID)
	}
	query := `DELETE FROM orders WHERE account_id = ? AND id NOT IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(a.Orders)), ",") + `)`
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("mysql: 清理过期订单失败: %w", err)
	}
	return nil
}

// saveOrderSlotState 落库订单刷新状态。slots 是当前订单 ID 的快照，用于排查“哪个槽位空着”。
func saveOrderSlotState(ctx context.Context, tx *sql.Tx, a *domain.Account) error {
	slots := make([]string, 0, len(a.Orders))
	for _, o := range a.Orders {
		slots = append(slots, o.ID)
	}
	raw, err := json.Marshal(slots)
	if err != nil {
		return fmt.Errorf("mysql: 序列化订单槽位失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO order_slot_state (player_id, last_refill_point, slots, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE last_refill_point = VALUES(last_refill_point),
		   slots = VALUES(slots), updated_at = VALUES(updated_at)`,
		a.ID, a.LastRefillPoint, raw, a.UpdatedAt); err != nil {
		return fmt.Errorf("mysql: 保存订单刷新状态失败: %w", err)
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
