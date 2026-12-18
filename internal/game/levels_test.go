package game

import (
	"testing"

	"github.com/ppstory/server/internal/domain"
)

var designLevels = []domain.LevelDef{
	{Level: 1, CumulativeXP: 0, PlotCap: 6},
	{Level: 2, CumulativeXP: 200, PlotCap: 6},
	{Level: 3, CumulativeXP: 450, PlotCap: 8},
	{Level: 4, CumulativeXP: 760, PlotCap: 8},
	{Level: 5, CumulativeXP: 1150, PlotCap: 10},
	{Level: 6, CumulativeXP: 1640, PlotCap: 10},
	{Level: 7, CumulativeXP: 2250, PlotCap: 12},
	{Level: 8, CumulativeXP: 3015, PlotCap: 12},
	{Level: 9, CumulativeXP: 3970, PlotCap: 14},
	{Level: 10, CumulativeXP: 5160, PlotCap: 14},
	{Level: 11, CumulativeXP: 6650, PlotCap: 16},
	{Level: 12, CumulativeXP: 8515, PlotCap: 18},
	{Level: 13, CumulativeXP: 10845, PlotCap: 20},
	{Level: 14, CumulativeXP: 13755, PlotCap: 22},
	{Level: 15, CumulativeXP: 17395, PlotCap: 24},
	{Level: 16, CumulativeXP: 21940, PlotCap: 24},
}

func TestLevelForExpUsesCumulativeThreshold(t *testing.T) {
	cases := []struct {
		exp  int64
		want int
	}{
		{0, 1}, {199, 1}, {200, 2}, {449, 2}, {450, 3},
		{21939, 15}, {21940, 16}, {999999, 16},
	}
	for _, c := range cases {
		if got := LevelForExp(designLevels, c.exp); got != c.want {
			t.Fatalf("%d 经验期望 %d 级，实际 %d", c.exp, c.want, got)
		}
	}
}

func TestPlotCapForLevel(t *testing.T) {
	cases := map[int]int{0: 6, 1: 6, 3: 8, 5: 10, 11: 16, 15: 24, 16: 24, 99: 24}
	for level, want := range cases {
		if got := PlotCapForLevel(designLevels, level); got != want {
			t.Fatalf("等级 %d 的 plotCap 期望 %d，实际 %d", level, want, got)
		}
	}
}
