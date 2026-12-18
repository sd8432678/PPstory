package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/platform/idgen"
	"github.com/ppstory/server/internal/store"
)

// plotStateAt 按服务端时间推导地块状态，与阶段 1 的 effectiveState 同口径。
func plotStateAt(p domain.Plot, nowMs int64) string {
	if !p.Unlocked || p.CropID == "" || p.State == domain.PlotStateEmpty {
		return domain.PlotStateEmpty
	}
	if p.RipeAt > 0 && nowMs >= p.RipeAt {
		return domain.PlotStateRipe
	}
	return domain.PlotStateGrowing
}

// consumeAidDailyTx 在调用方事务内完成“读余额→校验上限→扣次数与 XP”。
func consumeAidDailyTx(ctx context.Context, tx *sql.Tx, tribeID int64, accountID string, dayStart int64, action string, limit, xp, xpCap int, nowMs int64) (*domain.TribeAidDaily, int, error) {
	col := map[string]string{"harvest": "harvest_used", "water": "water_used", "guard": "guard_used"}[action]
	if col == "" {
		return nil, 0, fmt.Errorf("mysql: 未知互助类型 %s", action)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tribe_aid_daily (tribe_id, account_id, day_start_at, harvest_used, water_used, guard_used, xp_used, updated_at)
		 VALUES (?, ?, ?, 0, 0, 0, 0, ?) ON DUPLICATE KEY UPDATE updated_at = VALUES(updated_at)`,
		tribeID, accountID, dayStart, nowMs); err != nil {
		return nil, 0, fmt.Errorf("mysql: 初始化互助余额失败: %w", err)
	}
	d := &domain.TribeAidDaily{TribeID: tribeID, AccountID: accountID, DayStartAt: dayStart}
	if err := tx.QueryRowContext(ctx,
		`SELECT harvest_used, water_used, guard_used, xp_used FROM tribe_aid_daily
		 WHERE tribe_id = ? AND account_id = ? AND day_start_at = ? FOR UPDATE`, tribeID, accountID, dayStart).
		Scan(&d.HarvestUsed, &d.WaterUsed, &d.GuardUsed, &d.XPUsed); err != nil {
		return nil, 0, fmt.Errorf("mysql: 读取互助余额失败: %w", err)
	}
	used := map[string]int{"harvest": d.HarvestUsed, "water": d.WaterUsed, "guard": d.GuardUsed}[action]
	if used >= limit {
		return nil, 0, store.ErrConflict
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
		return nil, 0, fmt.Errorf("mysql: 扣减互助次数失败: %w", err)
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
	return d, grant, nil
}

// SettleTribeAid 单事务完成互助结算。帮收红利为 0 时在扣次数前返回 ErrTribeAidLowYield。
func (s *Store) SettleTribeAid(ctx context.Context, req domain.TribeAidSettleRequest) (*domain.TribeAidSettleResult, error) {
	if req.PlotIndex < -1 || (req.Action != "guard" && req.PlotIndex < 0) {
		return nil, store.ErrTribeAidPlotState
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("mysql: 开启互助事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	helper, err := loadAccount(ctx, tx, req.HelperID, true)
	if err != nil {
		return nil, err
	}
	victim, err := loadAccount(ctx, tx, req.TargetID, true)
	if err != nil {
		return nil, err
	}
	if req.PlotIndex >= len(victim.Plots) && req.Action != "guard" {
		return nil, store.ErrTribeAidPlotState
	}

	nowMs := req.NowMs
	res := &domain.TribeAidSettleResult{}

	switch req.Action {
	case "harvest":
		plot := &victim.Plots[req.PlotIndex]
		if plotStateAt(*plot, nowMs) != domain.PlotStateRipe {
			return nil, store.ErrTribeAidPlotState
		}
		remaining := plot.YieldTotal - plot.StolenQty
		if remaining <= 0 {
			return nil, store.ErrTribeAidLowYield
		}
		qty := int64(math.Floor(float64(remaining) * req.RewardRate))
		if qty <= 0 {
			// 红利为 0：不写日志、不扣次数、不结算，直接返回专用错误。
			return nil, store.ErrTribeAidLowYield
		}
		def, ok := req.YieldItemIDs[plot.CropID]
		if !ok || def == "" {
			def = plot.CropID
		}
		payload, _ := json.Marshal(map[string]any{"crop_id": plot.CropID, "qty": qty})
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO tribe_aid_log (id, tribe_id, helper_id, target_id, action, plot_index, day_start_at, payload, created_at)
			 VALUES (?, ?, ?, ?, 'harvest', ?, ?, ?, ?)`,
			idgen.New("aid"), req.TribeID, req.HelperID, req.TargetID, req.PlotIndex, req.DayStartAt, payload, nowMs); err != nil {
			if isDup(err) {
				return nil, store.ErrTribeAidDone
			}
			return nil, fmt.Errorf("mysql: 写入互助流水失败: %w", err)
		}
		daily, grant, err := consumeAidDailyTx(ctx, tx, req.TribeID, req.HelperID, req.DayStartAt, req.Action, req.Limit, req.XP, req.XPCap, nowMs)
		if err != nil {
			return nil, err
		}
		helper.Inventory[def] += qty
		helper.Exp += int64(grant)
		res.Daily = *daily
		res.XPGranted = grant
		res.RewardItemID = def
		res.RewardQty = qty
		if err := saveAccount(ctx, tx, helper); err != nil {
			return nil, err
		}

	case "water":
		plot := &victim.Plots[req.PlotIndex]
		if plotStateAt(*plot, nowMs) != domain.PlotStateGrowing {
			return nil, store.ErrTribeAidPlotState
		}
		remainSec := int64(math.Ceil(float64(plot.RipeAt-nowMs) / 1000))
		if remainSec < 1 {
			remainSec = 1
		}
		reduction := int64(math.Floor(float64(remainSec) * req.WaterRate))
		if reduction < 1 {
			reduction = 1
		}
		newRemain := remainSec - reduction
		if newRemain < 1 {
			newRemain = 1
		}
		payload, _ := json.Marshal(map[string]any{"crop_id": plot.CropID, "reduction_seconds": reduction})
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO tribe_aid_log (id, tribe_id, helper_id, target_id, action, plot_index, day_start_at, payload, created_at)
			 VALUES (?, ?, ?, ?, 'water', ?, ?, ?, ?)`,
			idgen.New("aid"), req.TribeID, req.HelperID, req.TargetID, req.PlotIndex, req.DayStartAt, payload, nowMs); err != nil {
			if isDup(err) {
				return nil, store.ErrTribeAidDone
			}
			return nil, fmt.Errorf("mysql: 写入互助流水失败: %w", err)
		}
		daily, grant, err := consumeAidDailyTx(ctx, tx, req.TribeID, req.HelperID, req.DayStartAt, req.Action, req.Limit, req.XP, req.XPCap, nowMs)
		if err != nil {
			return nil, err
		}
		plot.RipeAt = nowMs + newRemain*1000
		helper.Exp += int64(grant)
		res.Daily = *daily
		res.XPGranted = grant
		res.TimeReductionSec = reduction
		res.NewRemainSeconds = newRemain
		if err := saveAccount(ctx, tx, helper); err != nil {
			return nil, err
		}
		if err := saveAccount(ctx, tx, victim); err != nil {
			return nil, err
		}

	case "guard":
		daily, grant, err := consumeAidDailyTx(ctx, tx, req.TribeID, req.HelperID, req.DayStartAt, req.Action, req.Limit, req.XP, req.XPCap, nowMs)
		if err != nil {
			return nil, err
		}
		expiresAt := nowMs + req.GuardDurationSeconds*1000
		var existing int64
		err = tx.QueryRowContext(ctx, `SELECT expires_at FROM tribe_guard WHERE target_id = ? FOR UPDATE`, req.TargetID).Scan(&existing)
		switch {
		case err == nil:
			res.GuardRefreshed = existing > nowMs
		case errors.Is(err, sql.ErrNoRows):
		default:
			return nil, fmt.Errorf("mysql: 读取守夜 buff 失败: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO tribe_guard (target_id, tribe_id, helper_id, expires_at, updated_at) VALUES (?, ?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE tribe_id = VALUES(tribe_id), helper_id = VALUES(helper_id),
			   expires_at = VALUES(expires_at), updated_at = VALUES(updated_at)`,
			req.TargetID, req.TribeID, req.HelperID, expiresAt, nowMs); err != nil {
			return nil, fmt.Errorf("mysql: 写入守夜 buff 失败: %w", err)
		}
		helper.Exp += int64(grant)
		res.Daily = *daily
		res.XPGranted = grant
		res.Guard = &domain.TribeGuard{
			TargetID: req.TargetID, TribeID: req.TribeID, HelperID: req.HelperID,
			ExpiresAt: expiresAt, UpdatedAt: nowMs,
		}
		if err := saveAccount(ctx, tx, helper); err != nil {
			return nil, err
		}

	default:
		return nil, fmt.Errorf("mysql: 未知互助类型 %s", req.Action)
	}

	if req.TP > 0 {
		if _, err := tx.ExecContext(ctx,
			`UPDATE tribe SET contribution_points = contribution_points + ?, updated_at = ? WHERE id = ?`,
			req.TP, nowMs, req.TribeID); err != nil {
			return nil, fmt.Errorf("mysql: 增加部落 TP 失败: %w", err)
		}
		if err := tx.QueryRowContext(ctx,
			`SELECT contribution_points FROM tribe WHERE id = ?`, req.TribeID).Scan(&res.TPTotal); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, store.ErrNotFound
			}
			return nil, fmt.Errorf("mysql: 读取部落 TP 失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("mysql: 提交互助事务失败: %w", err)
	}
	return res, nil
}

// ListTribeAidRecords 读取某玩家被帮收/帮浇的记录，按时间倒序。
func (s *Store) ListTribeAidRecords(ctx context.Context, targetID string, limit int) ([]domain.TribeAidRecord, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT l.id, l.action, l.helper_id, COALESCE(a.nickname, ''), l.plot_index, l.payload, l.created_at
		 FROM tribe_aid_log l LEFT JOIN accounts a ON a.id = l.helper_id
		 WHERE l.target_id = ? AND l.action IN ('harvest', 'water')
		 ORDER BY l.created_at DESC, l.id DESC LIMIT ?`, targetID, limit)
	if err != nil {
		return nil, fmt.Errorf("mysql: 查询被帮助记录失败: %w", err)
	}
	defer rows.Close()
	out := make([]domain.TribeAidRecord, 0)
	for rows.Next() {
		var r domain.TribeAidRecord
		var payload []byte
		if err := rows.Scan(&r.ID, &r.Action, &r.HelperID, &r.HelperName, &r.PlotIndex, &payload, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("mysql: 读取被帮助记录失败: %w", err)
		}
		var p struct {
			CropID string `json:"crop_id"`
			Qty    int64  `json:"qty"`
		}
		_ = json.Unmarshal(payload, &p)
		r.CropID, r.Qty = p.CropID, p.Qty
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetTribeGuard 读取目标当前守夜 buff。
func (s *Store) GetTribeGuard(ctx context.Context, targetID string) (*domain.TribeGuard, error) {
	g := &domain.TribeGuard{TargetID: targetID}
	err := s.db.QueryRowContext(ctx,
		`SELECT tribe_id, helper_id, expires_at, updated_at FROM tribe_guard WHERE target_id = ?`, targetID).
		Scan(&g.TribeID, &g.HelperID, &g.ExpiresAt, &g.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mysql: 读取守夜 buff 失败: %w", err)
	}
	return g, nil
}

// ListTribeGuards 读取部落内全部守夜 buff（含已过期）。
func (s *Store) ListTribeGuards(ctx context.Context, tribeID int64) ([]domain.TribeGuard, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT target_id, tribe_id, helper_id, expires_at, updated_at FROM tribe_guard WHERE tribe_id = ?`, tribeID)
	if err != nil {
		return nil, fmt.Errorf("mysql: 查询守夜 buff 失败: %w", err)
	}
	defer rows.Close()
	out := make([]domain.TribeGuard, 0)
	for rows.Next() {
		var g domain.TribeGuard
		if err := rows.Scan(&g.TargetID, &g.TribeID, &g.HelperID, &g.ExpiresAt, &g.UpdatedAt); err != nil {
			return nil, fmt.Errorf("mysql: 读取守夜 buff 失败: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// ListTribeAidLogs 读取某游戏日的互助流水。
func (s *Store) ListTribeAidLogs(ctx context.Context, tribeID int64, dayStartAt int64) ([]domain.TribeAidLog, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, tribe_id, helper_id, target_id, action, plot_index, day_start_at, payload, created_at
		 FROM tribe_aid_log WHERE tribe_id = ? AND day_start_at = ?`, tribeID, dayStartAt)
	if err != nil {
		return nil, fmt.Errorf("mysql: 查询互助流水失败: %w", err)
	}
	defer rows.Close()
	out := make([]domain.TribeAidLog, 0)
	for rows.Next() {
		var l domain.TribeAidLog
		var payload []byte
		if err := rows.Scan(&l.ID, &l.TribeID, &l.HelperID, &l.TargetID, &l.Action, &l.PlotIndex, &l.DayStartAt, &payload, &l.CreatedAt); err != nil {
			return nil, fmt.Errorf("mysql: 读取互助流水失败: %w", err)
		}
		l.Payload = string(payload)
		out = append(out, l)
	}
	return out, rows.Err()
}
