package config

import (
	"path/filepath"
	"testing"
)

// 农场改为 4×6=24 块后，示例配置必须同步，避免线下联调与线上不一致。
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
			if len(cfg.Game.Levels) != 16 || cfg.Game.Levels[0].MaxPlots != 6 || cfg.Game.Levels[2].MaxPlots != 8 || cfg.Game.Levels[15].MaxPlots != 24 {
				t.Fatalf("%s levels 应为 16 级且覆盖 6..24: %+v", name, cfg.Game.Levels)
			}
			wantPrices := []int64{300, 450, 700, 1000, 1500, 2300, 3400, 5150, 7700, 11550, 17300, 25950, 38900, 58400, 87550, 131350, 197050, 295600}
			if len(cfg.Game.PlotUnlockPrices) != len(wantPrices) {
				t.Fatalf("%s 解锁价格数量应为 %d，实际 %d", name, len(wantPrices), len(cfg.Game.PlotUnlockPrices))
			}
			for i, want := range wantPrices {
				if cfg.Game.PlotUnlockPrices[i] != want {
					t.Fatalf("%s 第 %d 块价格应为 %d，实际 %d", name, 7+i, want, cfg.Game.PlotUnlockPrices[i])
				}
			}
		})
	}
}
