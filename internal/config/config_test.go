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
			if cfg.Game.InitialPlots != 24 || cfg.Game.MaxPlots != 24 {
				t.Fatalf("%s 地块配置应为 24/24，实际 %d/%d", name, cfg.Game.InitialPlots, cfg.Game.MaxPlots)
			}
		})
	}
}
