package game

import (
	"github.com/ppstory/server/internal/domain"
)

// LevelForExp 按累计经验阈值判级：level = max{l | xp >= cumulativeXP[l]}。
// xp_to_next 不参与判级，仅用于客户端进度条。
func LevelForExp(levels []domain.LevelDef, exp int64) int {
	level := 1
	for _, lv := range levels {
		if exp >= lv.CumulativeXP {
			level = lv.Level
		}
	}
	return level
}

// PlotCapForLevel 返回该等级最多可拥有的地块数，等级越界时按边界处理。
func PlotCapForLevel(levels []domain.LevelDef, level int) int {
	if len(levels) == 0 {
		return 0
	}
	if level < 1 {
		level = 1
	}
	if level > len(levels) {
		level = len(levels)
	}
	return levels[level-1].PlotCap
}
