package main

import (
	"path/filepath"
	"testing"

	"github.com/ppstory/server/internal/config"
	"github.com/ppstory/server/internal/stage2"
)

// 仓库自带配置必须能在没有 /etc/ppstory 的机器上直接加载阶段 2 配置。
func TestRepoConfigStage2RelativePathLoads(t *testing.T) {
	t.Setenv("PPSTORY_MYSQL_DSN", "ppstory:test@tcp(127.0.0.1:3306)/ppstory")
	t.Setenv("PPSTORY_STAGE2_CONFIG", "")

	cfg, err := config.Load(filepath.Join("..", "..", "config", "config.json"))
	if err != nil {
		t.Fatalf("加载仓库配置失败: %v", err)
	}
	if filepath.IsAbs(cfg.Stage2.ConfigPath) {
		t.Fatalf("默认阶段 2 配置应为相对路径，实际 %q", cfg.Stage2.ConfigPath)
	}
	s2, err := stage2.Load(filepath.Join("..", "..", cfg.Stage2.ConfigPath))
	if err != nil {
		t.Fatalf("按默认相对路径加载阶段 2 配置失败: %v", err)
	}
	if s2.Version != stage2.SupportedVersion {
		t.Fatalf("阶段 2 配置版本应为 %s，实际 %s", stage2.SupportedVersion, s2.Version)
	}
}

// 优先级：命令行 -stage2 > 环境变量/配置文件；命令行缺省时沿用配置值。
func TestStage2PathWithFlag(t *testing.T) {
	if got := stage2PathWithFlag("config/stage2_config.json", ""); got != "config/stage2_config.json" {
		t.Fatalf("未传 -stage2 时应沿用配置值，实际 %q", got)
	}
	if got := stage2PathWithFlag("config/stage2_config.json", "/opt/ppstory/stage2_config.json"); got != "/opt/ppstory/stage2_config.json" {
		t.Fatalf("-stage2 应覆盖配置值，实际 %q", got)
	}
	if got := stage2PathWithFlag("", "/opt/ppstory/stage2_config.json"); got != "/opt/ppstory/stage2_config.json" {
		t.Fatalf("配置文件为空时 -stage2 应生效，实际 %q", got)
	}
}
