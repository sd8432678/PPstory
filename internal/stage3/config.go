// Package stage3 定义阶段 3 玩法配置（生长事件等）。
// 与 internal/stage2 一样独立成包：service 只依赖这里的结构体，
// 不依赖 internal/config，避免 config → service 的循环引用。
package stage3

import (
	"fmt"
	"math"
	"sort"
)

// TypeShare 生长事件类型占比。
type TypeShare struct {
	Water float64 `json:"water"`
	Pest  float64 `json:"pest"`
}

// GrowthEvents 生长事件（浇水 water / 虫害 pest）配置（0.6.0 定稿）。
// 事件只影响未处理时的收获产量，绝不枯萎、不延长成熟时间。
type GrowthEvents struct {
	Enabled bool `json:"enabled"`
	// ProbabilityByCrop 每种作物每茬出现事件的概率，未配置的作物按 0 处理。
	ProbabilityByCrop map[string]float64 `json:"probabilityByCrop"`
	// TypeShare 事件类型占比，water + pest 应等于 1。
	TypeShare TypeShare `json:"typeShare"`
	// WindowStartRate/WindowEndRate 生成窗口，按 elapsed/growSeconds 的比例表示。
	WindowStartRate float64 `json:"windowStartRate"`
	WindowEndRate   float64 `json:"windowEndRate"`
	// MaxPerPlotPerCycle 每茬最多事件数；MaxPerPlotPerDay 每账号每日最多事件数。
	MaxPerPlotPerCycle int `json:"maxPerPlotPerCycle"`
	MaxPerPlotPerDay   int `json:"maxPerPlotPerDay"`
	// UntreatedYieldRate 未处理事件的收获产量系数（0.8 即减产 20%）。
	UntreatedYieldRate float64 `json:"untreatedYieldRate"`
	// 后续批次（串门照顾）使用，本批只透传。
	SelfCareXP             int `json:"selfCareXp"`
	NeighborCareXP         int `json:"neighborCareXp"`
	NeighborCareTP         int `json:"neighborCareTp"`
	TutorialGuaranteedStep int `json:"tutorialGuaranteedStep"`
}

// Default 返回 0.6.0 定稿默认值。配置里省略 growthEvents 时使用。
func Default() GrowthEvents {
	return GrowthEvents{
		Enabled: true,
		ProbabilityByCrop: map[string]float64{
			"wheat":   0.10,
			"carrot":  0.18,
			"potato":  0.22,
			"corn":    0.25,
			"tomato":  0.28,
			"pumpkin": 0.30,
		},
		TypeShare:              TypeShare{Water: 0.6, Pest: 0.4},
		WindowStartRate:        0.3,
		WindowEndRate:          0.7,
		MaxPerPlotPerCycle:     1,
		MaxPerPlotPerDay:       1,
		UntreatedYieldRate:     0.8,
		SelfCareXP:             2,
		NeighborCareXP:         2,
		NeighborCareTP:         3,
		TutorialGuaranteedStep: 13,
	}
}

// Probability 返回某作物出现生长事件的概率，未配置的作物为 0。
func (g GrowthEvents) Probability(cropID string) float64 {
	return g.ProbabilityByCrop[cropID]
}

// Validate 校验生长事件配置。关闭时不做取值校验，允许只写 enabled=false。
func (g GrowthEvents) Validate() error {
	if !g.Enabled {
		return nil
	}
	crops := make([]string, 0, len(g.ProbabilityByCrop))
	for crop := range g.ProbabilityByCrop {
		crops = append(crops, crop)
	}
	sort.Strings(crops)
	for _, crop := range crops {
		if p := g.ProbabilityByCrop[crop]; p < 0 || p > 1 {
			return fmt.Errorf("growthEvents.probabilityByCrop.%s 必须在 [0,1]，实际 %.4f", crop, p)
		}
	}
	if g.TypeShare.Water < 0 || g.TypeShare.Water > 1 || g.TypeShare.Pest < 0 || g.TypeShare.Pest > 1 {
		return fmt.Errorf("growthEvents.typeShare 的 water/pest 必须在 [0,1]，实际 %.2f/%.2f", g.TypeShare.Water, g.TypeShare.Pest)
	}
	if sum := g.TypeShare.Water + g.TypeShare.Pest; math.Abs(sum-1) > 0.001 {
		return fmt.Errorf("growthEvents.typeShare 的 water+pest 必须为 1，实际 %.4f", sum)
	}
	if g.WindowStartRate <= 0 || g.WindowEndRate > 1 || g.WindowStartRate >= g.WindowEndRate {
		return fmt.Errorf("growthEvents 生成窗口必须满足 0 < windowStartRate < windowEndRate <= 1，实际 %.2f/%.2f",
			g.WindowStartRate, g.WindowEndRate)
	}
	if g.UntreatedYieldRate <= 0 || g.UntreatedYieldRate > 1 {
		return fmt.Errorf("growthEvents.untreatedYieldRate 必须在 (0,1]，实际 %.2f", g.UntreatedYieldRate)
	}
	if g.MaxPerPlotPerCycle <= 0 || g.MaxPerPlotPerDay <= 0 {
		return fmt.Errorf("growthEvents.maxPerPlotPerCycle/maxPerPlotPerDay 必须大于 0，实际 %d/%d",
			g.MaxPerPlotPerCycle, g.MaxPerPlotPerDay)
	}
	return nil
}
