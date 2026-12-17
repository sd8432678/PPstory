package game

import (
	"github.com/ppstory/server/internal/domain"
)

// RequiredLevel 返回解锁某地块所需的最低等级，按 levels 表的 max_plots 推导。
// plotIndex 为 0 基下标，地块序号 k = plotIndex + 1。
func RequiredLevel(plotIndex int, levels []domain.LevelDef) (int, bool) {
	k := plotIndex + 1
	for _, lv := range levels {
		if lv.MaxPlots >= k {
			return lv.Level, true
		}
	}
	return 0, false
}

// LevelForExp 按累计经验推导等级，最高不超过 levels 表定义的上限。
func LevelForExp(levels []domain.LevelDef, exp int64) int {
	level := 1
	for _, lv := range levels {
		if exp >= lv.ExpRequired {
			level = lv.Level
		}
	}
	return level
}

// PlotUnlockPrice 返回地块解锁价格。prices 依次对应第 initialPlots+1..maxPlots 块，
// 由服务端配置下发，客户端不得自行按公式计算。
func PlotUnlockPrice(prices []int64, plotIndex, initialPlots int) (int64, bool) {
	idx := plotIndex - initialPlots
	if idx < 0 || idx >= len(prices) {
		return 0, false
	}
	return prices[idx], true
}
