package game

import (
	"testing"

	"github.com/ppstory/server/internal/domain"
)

func TestPlotUnlockPrice(t *testing.T) {
	prices := []int64{
		300, 450, 700, 1000, 1500, 2300, 3400, 5150, 7700,
		11550, 17300, 25950, 38900, 58400, 87550, 131350, 197050, 295600,
	}
	cases := []struct {
		plotIndex int
		want      int64
		ok        bool
	}{
		{5, 0, false}, // 初始地块不出售
		{6, 300, true},
		{7, 450, true},
		{8, 700, true},
		{23, 295600, true},
		{24, 0, false},
	}
	for _, c := range cases {
		got, ok := PlotUnlockPrice(prices, c.plotIndex, 6)
		if ok != c.ok || got != c.want {
			t.Fatalf("地块 %d 价格期望 %d(ok=%v)，实际 %d(ok=%v)", c.plotIndex+1, c.want, c.ok, got, ok)
		}
	}
}

func TestRequiredLevelAndExpLevel(t *testing.T) {
	levels := []domain.LevelDef{
		{Level: 1, ExpRequired: 0, MaxPlots: 6},
		{Level: 2, ExpRequired: 10, MaxPlots: 6},
		{Level: 3, ExpRequired: 25, MaxPlots: 8},
		{Level: 4, ExpRequired: 45, MaxPlots: 8},
		{Level: 5, ExpRequired: 70, MaxPlots: 10},
		{Level: 7, ExpRequired: 140, MaxPlots: 12},
		{Level: 9, ExpRequired: 250, MaxPlots: 14},
		{Level: 11, ExpRequired: 400, MaxPlots: 16},
		{Level: 15, ExpRequired: 820, MaxPlots: 24},
		{Level: 16, ExpRequired: 950, MaxPlots: 24},
	}
	cases := []struct {
		plotIndex int
		want      int
	}{
		{0, 1}, {5, 1}, {6, 3}, {7, 3}, {8, 5}, {9, 5},
		{10, 7}, {11, 7}, {12, 9}, {14, 11}, {16, 15}, {23, 15},
	}
	for _, c := range cases {
		got, ok := RequiredLevel(c.plotIndex, levels)
		if !ok || got != c.want {
			t.Fatalf("地块 %d 等级门槛期望 %d，实际 %d (ok=%v)", c.plotIndex+1, c.want, got, ok)
		}
	}
	if got := LevelForExp(levels, 24); got != 1 {
		t.Fatalf("24 经验应为 1 级，实际 %d", got)
	}
	if got := LevelForExp(levels, 25); got != 3 {
		t.Fatalf("25 经验应为 3 级，实际 %d", got)
	}
	if got := LevelForExp(levels, 99999); got != 16 {
		t.Fatalf("高经验应为 16 级上限，实际 %d", got)
	}
}
