package game

import (
	"math"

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

// LevelForExp 按累计经验推导等级。
func LevelForExp(levels []domain.LevelDef, exp int64) int {
	level := 1
	for _, lv := range levels {
		if exp >= lv.ExpRequired {
			level = lv.Level
		}
	}
	return level
}

// PlotUnlockPrice 按策划公式计算地块解锁价格：
// 第 k 块（k=7..24）价格 = base × growth^(k-7)，四舍五入到 roundTo 的整数倍。
// k < 7 返回 0（初始地块不售卖）。
func PlotUnlockPrice(plotIndex int, base int64, growth, roundTo float64) int64 {
	k := plotIndex + 1
	if k < 7 || base <= 0 || growth <= 1 || roundTo <= 0 {
		return 0
	}
	raw := float64(base) * math.Pow(growth, float64(k-7))
	return int64(math.Round(raw/roundTo)) * int64(roundTo)
}
