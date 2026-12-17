package game

import (
	"testing"

	"github.com/ppstory/server/internal/domain"
)

func TestPlotUnlockPrice(t *testing.T) {
	cases := []struct {
		plotIndex int
		want      int64
	}{
		{5, 0},       // 第 6 块属于初始地块，不出售
		{6, 300},     // 第 7 块：300×1.5^0
		{7, 450},     // 第 8 块：300×1.5^1
		{8, 700},     // 第 9 块：675 取整到 50
		{23, 295600}, // 第 24 块
	}
	for _, c := range cases {
		if got := PlotUnlockPrice(c.plotIndex, 300, 1.5, 50); got != c.want {
			t.Fatalf("地块 %d 价格期望 %d，实际 %d", c.plotIndex+1, c.want, got)
		}
	}
}

func TestRequiredLevelAndExpLevel(t *testing.T) {
	levels := []domain.LevelDef{
		{Level: 1, ExpRequired: 0, MaxPlots: 6},
		{Level: 2, ExpRequired: 10, MaxPlots: 8},
		{Level: 3, ExpRequired: 25, MaxPlots: 10},
		{Level: 10, ExpRequired: 320, MaxPlots: 24},
	}
	cases := []struct {
		plotIndex int
		want      int
	}{
		{0, 1}, {5, 1}, {6, 2}, {7, 2}, {8, 3}, {23, 10},
	}
	for _, c := range cases {
		got, ok := RequiredLevel(c.plotIndex, levels)
		if !ok || got != c.want {
			t.Fatalf("地块 %d 等级门槛期望 %d，实际 %d (ok=%v)", c.plotIndex+1, c.want, got, ok)
		}
	}
	if _, ok := RequiredLevel(24, levels); ok {
		t.Fatal("超出 levels 覆盖范围应返回 false")
	}
	if got := LevelForExp(levels, 9); got != 1 {
		t.Fatalf("9 经验应为 1 级，实际 %d", got)
	}
	if got := LevelForExp(levels, 10); got != 2 {
		t.Fatalf("10 经验应为 2 级，实际 %d", got)
	}
	if got := LevelForExp(levels, 9999); got != 10 {
		t.Fatalf("高经验应为最高级 10，实际 %d", got)
	}
}
