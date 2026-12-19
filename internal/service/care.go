package service

import (
	"context"
	"errors"
	"time"

	"github.com/ppstory/server/internal/domain"
	"github.com/ppstory/server/internal/protocol"
	"github.com/ppstory/server/internal/store"
)

// careDailyLimit 每日串门照顾次数，与同部落帮浇共用 tribe_aid_daily.water_used。
const careDailyLimit = 5

// careQuotaView 构造查看者的照顾配额视图；tribeID 为 0 时读取非部落玩家的独立计数。
func (s *FarmService) careQuotaView(ctx context.Context, accountID string, tribeID int64, now time.Time) (*CareQuotaView, error) {
	dayStart := s.dailyResetStart(now)
	d, err := s.store.GetTribeDaily(ctx, tribeID, accountID, dayStart.UnixMilli())
	if err != nil {
		return nil, mapStoreErr(err)
	}
	used := d.WaterUsed
	remaining := careDailyLimit - used
	if remaining < 0 {
		remaining = 0
	}
	return &CareQuotaView{
		Used: used, Limit: careDailyLimit, Remaining: remaining,
		ResetsAt: dayStart.AddDate(0, 0, 1).UnixMilli(),
	}, nil
}

// careRewards 返回照顾奖励：自己 +selfXP，他人 +neighborXP，同部落再 +neighborTP。
// 配置缺失时使用 0.6.0 定稿默认值 2 / 2 / 3。
func (s *FarmService) careRewards() (selfXP, neighborXP, neighborTP int) {
	selfXP, neighborXP, neighborTP = 2, 2, 3
	cfg := s.growthConfig()
	if cfg == nil {
		return
	}
	if cfg.SelfCareXP > 0 {
		selfXP = cfg.SelfCareXP
	}
	if cfg.NeighborCareXP > 0 {
		neighborXP = cfg.NeighborCareXP
	}
	if cfg.NeighborCareTP > 0 {
		neighborTP = cfg.NeighborCareTP
	}
	return
}

// careCandidates 读取目标农场当前茬未处理且类型匹配的生长事件，按地块序号升序。
func (s *FarmService) careCandidates(ctx context.Context, acct *domain.Account, kind string) ([]domain.PlotEvent, error) {
	keys := make([]string, 0, len(acct.Plots))
	for _, p := range acct.Plots {
		if p.CropID == "" || p.PlantedAt <= 0 {
			continue
		}
		keys = append(keys, domain.CycleKey(acct.ID, p.Index, p.PlantedAt))
	}
	if len(keys) == 0 {
		return nil, nil
	}
	events, err := s.store.ListPlotEvents(ctx, acct.ID, keys)
	if err != nil {
		return nil, err
	}
	out := make([]domain.PlotEvent, 0, len(events))
	for _, ev := range events {
		if ev.Resolved {
			continue
		}
		if kind != "" && kind != "all" && kind != ev.Kind {
			continue
		}
		out = append(out, ev)
	}
	return out, nil
}

// Care 串门照顾：处理目标农场所有未处理且类型匹配的生长事件。
// 每块独立幂等（ResolvePlotEvent），他人农场每块消耗 1 次配额，同部落每块再加 TP。
func (s *FarmService) Care(ctx context.Context, accountID, targetID, kind string) (*CareResultView, error) {
	if kind != "" && kind != "all" && kind != domain.PlotEventKindWater && kind != domain.PlotEventKindPest {
		return nil, InvalidParam("kind 仅支持 water / pest / all")
	}
	helper, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	target, err := s.store.GetAccount(ctx, targetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, NotFound("农场不存在")
		}
		return nil, err
	}
	// 与 Snapshot / Visit 同口径：先补生成当日事件，再结算。
	if err := s.ensurePlotEventsFor(ctx, target); err != nil {
		return nil, err
	}
	events, err := s.careCandidates(ctx, target, kind)
	if err != nil {
		return nil, err
	}

	self := accountID == targetID
	sameTribe := !self && helper.TribeID != 0 && helper.TribeID == target.TribeID
	// 照顾配额是玩家个人计数，与同部落帮浇共用 tribe_aid_daily.water_used：
	// 已加入部落用真实 tribe_id，非部落玩家用 tribe_id=0 的独立行。
	quotaTribeID := helper.TribeID

	now := s.now()
	nowMs := now.UnixMilli()
	dayStartAt := s.dailyResetStart(now).UnixMilli()
	available := -1
	if !self {
		d, err := s.store.GetTribeDaily(ctx, quotaTribeID, accountID, dayStartAt)
		if err != nil {
			return nil, mapStoreErr(err)
		}
		available = careDailyLimit - d.WaterUsed
		if available < 0 {
			available = 0
		}
		if available == 0 && len(events) > 0 {
			quota, err := s.careQuotaView(ctx, accountID, quotaTribeID, now)
			if err != nil {
				return nil, err
			}
			e := TribeError(protocol.CodeTribeDailyExhausted, "今日照顾次数已用完（每日 %d 次），明天再来", careDailyLimit)
			e.Data = CareQuotaErrorData{CareQuota: quota}
			return nil, e
		}
	}

	selfXP, neighborXP, neighborTP := s.careRewards()
	handled, xpGained, tpGained := 0, 0, 0
	plots := make([]int, 0, len(events))
	for _, ev := range events {
		// 配额不足时只处理到配额上限，剩余事件留给下一次请求。
		if !self && handled >= available {
			break
		}
		resolved, already, err := s.store.ResolvePlotEvent(ctx, targetID, ev.PlotIndex, ev.CycleKey, accountID, nowMs)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return nil, mapStoreErr(err)
		}
		if already || resolved == nil {
			continue
		}
		if !self {
			_, ok, err := s.store.ConsumeCareQuota(ctx, quotaTribeID, accountID, dayStartAt, careDailyLimit, nowMs)
			if err != nil {
				return nil, mapStoreErr(err)
			}
			if !ok {
				break
			}
		}
		gain := selfXP
		if !self {
			gain = neighborXP
		}
		if err := s.store.Update(ctx, func(tx store.Tx) error {
			acct, err := tx.Account(ctx, accountID)
			if err != nil {
				return mapStoreErr(err)
			}
			acct.Exp += int64(gain)
			syncLevel(s.opts.Levels, acct)
			s.quest.Advance(acct, QuestEvent{Type: "care", Qty: 1})
			if !self {
				s.quest.Advance(acct, QuestEvent{Type: "care_neighbor", Qty: 1})
			}
			acct.UpdatedAt = nowMs
			return nil
		}); err != nil {
			return nil, err
		}
		handled++
		xpGained += gain
		plots = append(plots, ev.PlotIndex)
		if sameTribe {
			tpGained += neighborTP
		}
	}
	if tpGained > 0 {
		if err := s.addTribeTP(ctx, quotaTribeID, tpGained); err != nil {
			return nil, err
		}
	}

	quota, err := s.careQuotaView(ctx, accountID, quotaTribeID, now)
	if err != nil {
		return nil, err
	}
	player, err := s.Player(ctx, accountID)
	if err != nil {
		return nil, err
	}
	return &CareResultView{
		Handled: handled, XP: xpGained, TP: tpGained, Plots: plots,
		CareQuota: quota, Player: player,
	}, nil
}

// addTribeTP 给部落累加贡献点。care 的 TP 不参与互助每日 XP 上限。
func (s *FarmService) addTribeTP(ctx context.Context, tribeID int64, tp int) error {
	t, err := s.store.GetTribe(ctx, tribeID)
	if err != nil {
		return mapStoreErr(err)
	}
	t.ContributionPoints += int64(tp)
	t.UpdatedAt = s.now().UnixMilli()
	return mapStoreErr(s.store.SaveTribe(ctx, t))
}
