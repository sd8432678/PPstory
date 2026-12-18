package memory

import (
	"context"
	"fmt"
)

func stealAttemptKey(accountID string, dayStartAt int64) string {
	return fmt.Sprintf("%s|%d", accountID, dayStartAt)
}

// GetStealAttempts 返回攻方某游戏日已用偷菜次数。
func (s *Store) GetStealAttempts(ctx context.Context, accountID string, dayStartAt int64) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.stealAttempts[stealAttemptKey(accountID, dayStartAt)], nil
}

// ConsumeStealAttempt 在调用方事务内原子扣减每日偷菜次数。
func (t *txn) ConsumeStealAttempt(ctx context.Context, accountID string, dayStartAt int64, limit int, nowMs int64) (int, bool, error) {
	key := stealAttemptKey(accountID, dayStartAt)
	used := t.store.stealAttempts[key]
	if used >= limit {
		return 0, false, nil
	}
	t.store.stealAttempts[key] = used + 1
	return limit - used - 1, true, nil
}
