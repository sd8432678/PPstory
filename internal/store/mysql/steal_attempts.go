package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// GetStealAttempts 返回攻方某游戏日已用偷菜次数。
func (s *Store) GetStealAttempts(ctx context.Context, accountID string, dayStartAt int64) (int, error) {
	var used int
	err := s.db.QueryRowContext(ctx,
		`SELECT used FROM steal_attempts_daily WHERE account_id = ? AND day_start_at = ?`, accountID, dayStartAt).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("mysql: 读取偷菜次数失败: %w", err)
	}
	return used, nil
}

// ConsumeStealAttempt 在调用方事务内原子扣减每日偷菜次数。
func (t *txn) ConsumeStealAttempt(ctx context.Context, accountID string, dayStartAt int64, limit int, nowMs int64) (int, bool, error) {
	if _, err := t.tx.ExecContext(ctx,
		`INSERT INTO steal_attempts_daily (account_id, day_start_at, used, updated_at) VALUES (?, ?, 0, ?)
		 ON DUPLICATE KEY UPDATE updated_at = VALUES(updated_at)`, accountID, dayStartAt, nowMs); err != nil {
		return 0, false, fmt.Errorf("mysql: 初始化偷菜次数失败: %w", err)
	}
	var used int
	if err := t.tx.QueryRowContext(ctx,
		`SELECT used FROM steal_attempts_daily WHERE account_id = ? AND day_start_at = ? FOR UPDATE`,
		accountID, dayStartAt).Scan(&used); err != nil {
		return 0, false, fmt.Errorf("mysql: 读取偷菜次数失败: %w", err)
	}
	if used >= limit {
		return 0, false, nil
	}
	if _, err := t.tx.ExecContext(ctx,
		`UPDATE steal_attempts_daily SET used = used + 1, updated_at = ? WHERE account_id = ? AND day_start_at = ?`,
		nowMs, accountID, dayStartAt); err != nil {
		return 0, false, fmt.Errorf("mysql: 扣减偷菜次数失败: %w", err)
	}
	return limit - used - 1, true, nil
}
