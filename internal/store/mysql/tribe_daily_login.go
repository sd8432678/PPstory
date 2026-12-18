package mysql

import (
	"context"
	"fmt"
)

// GrantTribeDailyLoginTP 在调用方事务内按 (account_id, day_start_at) 幂等发放每日首登 TP。
func (t *txn) GrantTribeDailyLoginTP(ctx context.Context, tribeID int64, accountID string, dayStartAt, tp, nowMs int64) (bool, error) {
	res, err := t.tx.ExecContext(ctx,
		`INSERT IGNORE INTO tribe_daily_login (account_id, tribe_id, day_start_at, created_at) VALUES (?, ?, ?, ?)`,
		accountID, tribeID, dayStartAt, nowMs)
	if err != nil {
		return false, fmt.Errorf("mysql: 写入每日首登记录失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil
	}
	if tp > 0 {
		if _, err := t.tx.ExecContext(ctx,
			`UPDATE tribe SET contribution_points = contribution_points + ?, updated_at = ? WHERE id = ?`,
			tp, nowMs, tribeID); err != nil {
			return false, fmt.Errorf("mysql: 增加每日首登 TP 失败: %w", err)
		}
	}
	return true, nil
}
