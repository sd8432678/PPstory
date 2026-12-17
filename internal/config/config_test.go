package config

import (
	"path/filepath"
	"testing"
)

// 启动断言：等级表、地块表与免费地块数不一致时必须拒绝启动。
func TestConfigAssertionsRejectBadData(t *testing.T) {
	t.Setenv("PPSTORY_MYSQL_DSN", "ppstory:test@tcp(127.0.0.1:3306)/ppstory")
	cfg, err := Load(filepath.Join("..", "..", "config", "config.json"))
	if err != nil {
		t.Fatalf("加载基准配置失败: %v", err)
	}

	badNext := *cfg.Game.Levels[0].XPToNext + 1
	cfg.Game.Levels[0].XPToNext = &badNext
	if err := validateLevels(cfg.Game.Levels, cfg.Game.InitialPlots, cfg.Game.MaxPlots); err == nil {
		t.Fatal("xp_to_next 与累计 XP 差值不一致时应断言失败")
	}

	cfg, _ = Load(filepath.Join("..", "..", "config", "config.json"))
	cfg.Game.Levels = cfg.Game.Levels[:15]
	if err := validateLevels(cfg.Game.Levels, cfg.Game.InitialPlots, cfg.Game.MaxPlots); err == nil {
		t.Fatal("levels 长度不是 16 时应断言失败")
	}

	cfg, _ = Load(filepath.Join("..", "..", "config", "config.json"))
	cfg.Game.PlotUnlocks[0].UnlockLevel = 1
	if err := validatePlotUnlocks(cfg.Game.PlotUnlocks, cfg.Game.Levels, cfg.Game.InitialPlots, cfg.Game.MaxPlots); err == nil {
		t.Fatal("解锁等级处 plotCap 不足时应断言失败")
	}

	cfg, _ = Load(filepath.Join("..", "..", "config", "config.json"))
	cfg.Game.PlotUnlocks = cfg.Game.PlotUnlocks[:17]
	if err := validatePlotUnlocks(cfg.Game.PlotUnlocks, cfg.Game.Levels, cfg.Game.InitialPlots, cfg.Game.MaxPlots); err == nil {
		t.Fatal("可购买地块不是 18 块时应断言失败")
	}
}

// 示例配置必须与策划定稿的 16 级表、地块表一致。
func TestExampleConfigsUse24Plots(t *testing.T) {
	for _, name := range []string{"config.json", "config.production.json"} {
		t.Run(name, func(t *testing.T) {
			// 生产配置的 DSN 由环境注入，测试时给一个占位值以通过校验。
			t.Setenv("PPSTORY_MYSQL_DSN", "ppstory:test@tcp(127.0.0.1:3306)/ppstory")
			cfg, err := Load(filepath.Join("..", "..", "config", name))
			if err != nil {
				t.Fatalf("加载 %s 失败: %v", name, err)
			}
			if cfg.Game.InitialPlots != 6 || cfg.Game.MaxPlots != 24 {
				t.Fatalf("%s 地块配置应为 6/24，实际 %d/%d", name, cfg.Game.InitialPlots, cfg.Game.MaxPlots)
			}
			if len(cfg.Game.Levels) != 16 || cfg.Game.Levels[0].CumulativeXP != 0 || cfg.Game.Levels[2].PlotCap != 8 || cfg.Game.Levels[15].CumulativeXP != 21940 {
				t.Fatalf("%s levels 与策划表不一致: %+v", name, cfg.Game.Levels)
			}
			if cfg.Game.Levels[15].XPToNext != nil {
				t.Fatalf("%s 最高级 xp_to_next 必须为 null", name)
			}
			if len(cfg.Game.PlotUnlocks) != 18 {
				t.Fatalf("%s plot_unlocks 应为 18 条，实际 %d", name, len(cfg.Game.PlotUnlocks))
			}
			first, last := cfg.Game.PlotUnlocks[0], cfg.Game.PlotUnlocks[len(cfg.Game.PlotUnlocks)-1]
			if first.Index != 7 || first.UnlockLevel != 3 || first.Price != 300 {
				t.Fatalf("%s 第 7 块配置异常: %+v", name, first)
			}
			if last.Index != 24 || last.UnlockLevel != 15 || last.Price != 295600 {
				t.Fatalf("%s 第 24 块配置异常: %+v", name, last)
			}
			cropLevels := map[string]int{}
			for _, crop := range cfg.Game.Crops {
				cropLevels[crop.ID] = crop.UnlockLevel
			}
			for crop, level := range map[string]int{"carrot": 2, "potato": 4, "corn": 6, "tomato": 9, "pumpkin": 12} {
				if cropLevels[crop] != level {
					t.Fatalf("%s 作物 %s 解锁等级期望 %d，实际 %d", name, crop, level, cropLevels[crop])
				}
			}
		})
	}
}
