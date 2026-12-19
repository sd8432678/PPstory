package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/store"
)

const plotEventColumns = `id, account_id, plot_index, cycle_key, kind, spawn_at, deadline_at,
	spawn_day_start_at, resolved, resolved_by, resolved_at`

// CreatePlotEvent 写入生长事件。唯一键冲突（同茬 / 同地块同游戏日）返回 store.ErrAlreadyExists。
func (s *Store) CreatePlotEvent(ctx context.Context, ev *domain.PlotEvent) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO plot_events (`+plotEventColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.AccountID, ev.PlotIndex, ev.CycleKey, ev.Kind, ev.SpawnAt, ev.DeadlineAt,
		ev.SpawnDayStartAt, ev.Resolved, ev.ResolvedBy, ev.ResolvedAt)
	if err != nil {
		if isDup(err) {
			return store.ErrAlreadyExists
		}
		return fmt.Errorf("mysql: 写入生长事件失败: %w", err)
	}
	return nil
}

// GetPlotEvent 按茬读取生长事件。
func (s *Store) GetPlotEvent(ctx context.Context, accountID string, plotIndex int, cycleKey string) (*domain.PlotEvent, error) {
	ev := &domain.PlotEvent{}
	err := s.db.QueryRowContext(ctx,
		`SELECT `+plotEventColumns+` FROM plot_events
		 WHERE account_id = ? AND plot_index = ? AND cycle_key = ?`, accountID, plotIndex, cycleKey).
		Scan(&ev.ID, &ev.AccountID, &ev.PlotIndex, &ev.CycleKey, &ev.Kind, &ev.SpawnAt, &ev.DeadlineAt,
			&ev.SpawnDayStartAt, &ev.Resolved, &ev.ResolvedBy, &ev.ResolvedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取生长事件失败: %w", err)
	}
	return ev, nil
}

// ListPlotEvents 批量读取若干茬的事件，按地块序号升序返回。
func (s *Store) ListPlotEvents(ctx context.Context, accountID string, cycleKeys []string) ([]domain.PlotEvent, error) {
	out := make([]domain.PlotEvent, 0, len(cycleKeys))
	if len(cycleKeys) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(cycleKeys)+1)
	args = append(args, accountID)
	for _, key := range cycleKeys {
		args = append(args, key)
	}
	query := `SELECT ` + plotEventColumns + ` FROM plot_events WHERE account_id = ? AND cycle_key IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(cycleKeys)), ",") + `) ORDER BY plot_index`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("mysql: 查询生长事件失败: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ev domain.PlotEvent
		if err := rows.Scan(&ev.ID, &ev.AccountID, &ev.PlotIndex, &ev.CycleKey, &ev.Kind, &ev.SpawnAt, &ev.DeadlineAt,
			&ev.SpawnDayStartAt, &ev.Resolved, &ev.ResolvedBy, &ev.ResolvedAt); err != nil {
			return nil, fmt.Errorf("mysql: 读取生长事件失败: %w", err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// ResolvePlotEvent 在单事务内把未处理事件标记为已处理。
// UPDATE 影响行数为 0 时说明已经处理过（幂等），回读事件并返回 already=true。
func (s *Store) ResolvePlotEvent(ctx context.Context, accountID string, plotIndex int, cycleKey, resolvedBy string, nowMs int64) (*domain.PlotEvent, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, fmt.Errorf("mysql: 开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE plot_events SET resolved = 1, resolved_by = ?, resolved_at = ?
		 WHERE account_id = ? AND plot_index = ? AND cycle_key = ? AND resolved = 0`,
		resolvedBy, nowMs, accountID, plotIndex, cycleKey)
	if err != nil {
		return nil, false, fmt.Errorf("mysql: 更新生长事件失败: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return nil, false, fmt.Errorf("mysql: 读取生长事件影响行数失败: %w", err)
	}
	ev := &domain.PlotEvent{}
	err = tx.QueryRowContext(ctx,
		`SELECT `+plotEventColumns+` FROM plot_events
		 WHERE account_id = ? AND plot_index = ? AND cycle_key = ?`, accountID, plotIndex, cycleKey).
		Scan(&ev.ID, &ev.AccountID, &ev.PlotIndex, &ev.CycleKey, &ev.Kind, &ev.SpawnAt, &ev.DeadlineAt,
			&ev.SpawnDayStartAt, &ev.Resolved, &ev.ResolvedBy, &ev.ResolvedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, store.ErrNotFound
	}
	if err != nil {
		return nil, false, fmt.Errorf("mysql: 读取生长事件失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("mysql: 提交生长事件失败: %w", err)
	}
	return ev, affected == 0, nil
}

// CountPlotEvents 统计某账号某游戏日已生成的事件数。
func (s *Store) CountPlotEvents(ctx context.Context, accountID string, dayStartAt int64) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM plot_events WHERE account_id = ? AND spawn_day_start_at = ?`,
		accountID, dayStartAt).Scan(&n); err != nil {
		return 0, fmt.Errorf("mysql: 统计生长事件失败: %w", err)
	}
	return n, nil
}
