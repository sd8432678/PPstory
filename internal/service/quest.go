package service

import (
	"context"

	"github.com/ppstory/server/internal/domain"
)

// QuestEvent 触发新手链推进的动作。
type QuestEvent struct {
	Type   string
	CropID string
	// Qty 本次动作的计数：出售按件数累计；播种/收获/交单按 1 次累计。
	Qty int
	// Index 本次动作的对象序号（unlock_plot 用 0 基地块序号），其余事件为 0。
	Index int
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

// Advance 按动作累计进度并推进新手链，返回本次实发的经验。
//
// 所有步骤都按“累计”口径计数：动作发生在轮到该步骤之前也照常计数，
// 轮到它时直接补齐。否则玩家先卖掉产物、再轮到「出售」步骤时会永久卡死。
func (t *QuestTracker) Advance(acct *domain.Account, evt QuestEvent) int64 {
	if !t.Enabled() {
		return 0
	}
	if acct.QuestCounters == nil {
		acct.QuestCounters = make(map[string]int64)
	}
	qty := evt.Qty
	if qty <= 0 {
		qty = 1
	}
	for _, step := range t.steps {
		if !stepMatchesEvent(step, evt) {
			continue
		}
		if step.Type == domain.QuestTypeUnlockPlot {
			// 解锁步骤的 target 是 0 基地块序号：解锁到目标地块即记满，不再按次数累加。
			acct.QuestCounters[step.ID] = int64(questTarget(step))
			continue
		}
		acct.QuestCounters[step.ID] += int64(qty)
	}
	// 等级快照取本次动作之前的值：“达到等级”步骤只认它，
	// 保证本次发放的 XP 不会让下一步在同一次动作里连锁完成。
	levelAtEntry := acct.Level
	var gained int64
	for acct.QuestStep < len(t.steps) {
		step := t.steps[acct.QuestStep]
		var done bool
		if step.Type == domain.QuestTypeReachLevel {
			done = levelAtEntry >= step.Target
		} else {
			done = acct.QuestCounters[step.ID] >= int64(questTarget(step))
		}
		if !done {
			break
		}
		acct.QuestStep++
		acct.Coins += step.Coins
		acct.Exp += step.XP
		grantQuestItems(acct, step)
		gained += step.XP
		syncLevel(t.levels, acct)
	}
	return gained
}

// grantQuestItems 发放步骤附带的种子与装饰，统一记在背包里（装饰键为 decor_<name>）。
func grantQuestItems(acct *domain.Account, step domain.QuestStepDef) {
	if acct.Inventory == nil {
		acct.Inventory = make(map[string]int64)
	}
	for _, seed := range step.Seeds {
		if seed.ItemID == "" || seed.Qty <= 0 {
			continue
		}
		acct.Inventory[seed.ItemID] += seed.Qty
	}
	if step.Decor != "" {
		acct.Inventory["decor_"+step.Decor]++
	}
}

// questEventType 把步骤类型映射为服务端埋点的事件类型。
// sell_count / complete_order / steal_count 是设计稿的步骤名，埋点统一用 sell / order / steal；
// 其余步骤类型与事件类型同名。
func questEventType(stepType string) string {
	switch stepType {
	case domain.QuestTypeSellCount:
		return domain.QuestTypeSell
	case domain.QuestTypeCompleteOrder:
		return domain.QuestTypeOrder
	case domain.QuestTypeStealCount:
		return domain.QuestTypeSteal
	default:
		return stepType
	}
}

// stepMatchesEvent 判断本次动作是否计入某步骤的累计数。
func stepMatchesEvent(step domain.QuestStepDef, evt QuestEvent) bool {
	if evt.Type == "" {
		return false
	}
	switch step.Type {
	case domain.QuestTypeReachLevel:
		return false
	case domain.QuestTypeHarvestCount:
		return evt.Type == domain.QuestTypeHarvest && (step.CropID == "" || step.CropID == evt.CropID)
	case domain.QuestTypeUnlockPlot:
		// target 是 0 基地块序号：只有解锁该序号的地块才计数，其他解锁不误计。
		return evt.Type == domain.QuestTypeUnlockPlot && evt.Index == step.Target
	}
	if evt.Type != questEventType(step.Type) {
		return false
	}
	return step.CropID == "" || step.CropID == evt.CropID
}

// questTarget 步骤需要的次数，缺省按 1 次算。
func questTarget(step domain.QuestStepDef) int {
	if step.Target > 0 {
		return step.Target
	}
	return 1
}

// QuestStepView 单步进度视图。
type QuestStepView struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Type     string `json:"type"`
	Target   int    `json:"target,omitempty"`
	CropID   string `json:"crop_id,omitempty"`
	Coins    int64  `json:"coins"`
	XP       int64  `json:"xp"`
	Progress int64  `json:"progress"`
	Done     bool   `json:"done"`
}

// NewbieView 新手链进度。
type NewbieView struct {
	Enabled      bool            `json:"enabled"`
	Step         int             `json:"completed_steps"`
	Total        int             `json:"total_steps"`
	GrantedXP    int64           `json:"granted_xp"`
	TotalXP      int64           `json:"total_xp"`
	GrantedCoins int64           `json:"granted_coins"`
	TotalCoins   int64           `json:"total_coins"`
	Steps        []QuestStepView `json:"steps"`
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
			Target: step.Target, CropID: step.CropID, Coins: step.Coins, XP: step.XP,
			Done: i < acct.QuestStep,
		}
		view.TotalXP += step.XP
		view.TotalCoins += step.Coins
		if item.Done {
			view.GrantedXP += step.XP
			view.GrantedCoins += step.Coins
		}
		if step.Type != domain.QuestTypeReachLevel {
			// 累计类步骤展示已累计次数，封顶到目标值。
			item.Progress = acct.QuestCounters[step.ID]
			if target := int64(questTarget(step)); item.Progress > target {
				item.Progress = target
			}
		} else if item.Done {
			item.Progress = 1
		}
		view.Steps = append(view.Steps, item)
	}
	return view
}
