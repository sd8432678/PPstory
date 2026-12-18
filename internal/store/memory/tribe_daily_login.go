package memory

import (
	"context"
	"fmt"
)

// GrantTribeDailyLoginTP 内存实现：按账号 + 游戏日幂等。
func (t *txn) GrantTribeDailyLoginTP(ctx context.Context, tribeID int64, accountID string, dayStartAt, tp, nowMs int64) (bool, error) {
	key := fmt.Sprintf("%s|%d", accountID, dayStartAt)
	if t.store.dailyLogins[key] {
		return false, nil
	}
	t.store.dailyLogins[key] = true
	if tribe, ok := t.store.tribes[tribeID]; ok && tp > 0 {
		tribe.ContributionPoints += tp
	}
	return true, nil
}
