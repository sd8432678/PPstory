package service

import (
	"context"

	"github.com/ppstory/server/internal/domain"
)

// QuestEvent 触发新手链推进的动作。
type QuestEvent struct {
	Type   string
	CropID string
}

// QuestTracker 新手链推进器：步骤严格按顺序完成，完成一步立即发放该步 XP。
// 判级仍以累计 XP 为准，发放后立刻按等级表重算等级。
type QuestTracker struct {
	steps  []domain.QuestStepDef
	levels []domain.LevelDef
}

// NewQuestTracker 创建新手链推进器。steps 为空表示未开启。
func NewQuestTracker(steps []domain.QuestStepDef, levels []domain.LevelDef) *QuestTracker {
	return &QuestTracker{steps: steps, levels: levels}
}

// Steps 返回步骤配置副本。
func (t *QuestTracker) Steps() []domain.QuestStepDef {
	if t == nil {
		return nil
	}
	return append([]domain.QuestStepDef(nil), t.steps...)
}

// Enabled 是否开启新手链。
func (t *QuestTracker) Enabled() bool { return t != nil && len(t.steps) > 0 }

// Advance 按动作推进新手链，返回本次实发的经验。
// 一次动作最多完成一步；若后续步骤是“达到等级”这类无动作条件，可继续连锁完成。
func (t *QuestTracker) Advance(acct *domain.Account, evt QuestEvent) int64 {
	if !t.Enabled() {
		return 0
	}
	if acct.QuestCounters == nil {
		acct.QuestCounters = make(map[string]int64)
	}
	// 累计类步骤统计所有历史动作，不受“当前进行到第几步”影响。
	if evt.Type == domain.QuestTypeHarvest {
		for _, step := range t.steps {
			if step.Type == domain.QuestTypeHarvestCount && (step.CropID == "" || step.CropID == evt.CropID) {
				acct.QuestCounters[step.ID]++
			}
		}
	}
	var gained int64
	// 先结算“达到等级”这类无动作条件的步骤。它们只在动作开始时判定，
	// 避免上一步发放的 XP 让下一步在同一次动作里连锁完成。
	for acct.QuestStep < len(t.steps) {
		step := t.steps[acct.QuestStep]
		if step.Type != domain.QuestTypeReachLevel || acct.Level < step.Target {
			break
		}
		acct.QuestStep++
		acct.Exp += step.XP
		gained += step.XP
		syncLevel(t.levels, acct)
	}
	if acct.QuestStep >= len(t.steps) {
		return gained
	}
	// 再用本次动作推进一步（一次动作最多完成一步）。
	step := t.steps[acct.QuestStep]
	done := false
	switch step.Type {
	case domain.QuestTypeReachLevel:
		return gained
	case domain.QuestTypeHarvestCount:
		done = acct.QuestCounters[step.ID] >= int64(step.Target)
	default:
		if evt.Type != step.Type {
			return gained
		}
		if step.CropID != "" && step.CropID != evt.CropID {
			return gained
		}
		done = true
	}
	if !done {
		return gained
	}
	acct.QuestStep++
	acct.Exp += step.XP
	gained += step.XP
	syncLevel(t.levels, acct)
	return gained
}

// QuestStepView 单步进度视图。
type QuestStepView struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Type     string `json:"type"`
	Target   int    `json:"target,omitempty"`
	CropID   string `json:"crop_id,omitempty"`
	XP       int64  `json:"xp"`
	Progress int64  `json:"progress"`
	Done     bool   `json:"done"`
}

// NewbieView 新手链进度。
type NewbieView struct {
	Enabled   bool            `json:"enabled"`
	Step      int             `json:"completed_steps"`
	Total     int             `json:"total_steps"`
	GrantedXP int64           `json:"granted_xp"`
	TotalXP   int64           `json:"total_xp"`
	Steps     []QuestStepView `json:"steps"`
}

// Newbie 返回账号的新手链进度。
func (s *FarmService) Newbie(ctx context.Context, accountID string) (*NewbieView, error) {
	acct, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	return buildNewbieView(s.quest, acct), nil
}

func buildNewbieView(t *QuestTracker, acct *domain.Account) *NewbieView {
	view := &NewbieView{Enabled: t.Enabled(), Step: acct.QuestStep}
	if !view.Enabled {
		return view
	}
	steps := t.Steps()
	view.Total = len(steps)
	for i, step := range steps {
		item := QuestStepView{
			ID: step.ID, Title: step.Title, Type: step.Type,
			Target: step.Target, CropID: step.CropID, XP: step.XP,
			Done: i < acct.QuestStep,
		}
		view.TotalXP += step.XP
		if item.Done {
			view.GrantedXP += step.XP
		}
		if step.Type == domain.QuestTypeHarvestCount {
			item.Progress = acct.QuestCounters[step.ID]
			if item.Progress > int64(step.Target) {
				item.Progress = int64(step.Target)
			}
		} else if item.Done {
			item.Progress = 1
		}
		view.Steps = append(view.Steps, item)
	}
	return view
}
