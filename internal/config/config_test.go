package config

import (
	"path/filepath"
	"testing"

	"github.com/ppstory/server/internal/domain"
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

	cfg, _ = Load(filepath.Join("..", "..", "config", "config.json"))
	cfg.Orders.ExpiryWarningSeconds = cfg.Orders.TTLSeconds
	if err := cfg.Validate(); err == nil {
		t.Fatal("订单倒计时窗口不小于 TTL 时应断言失败")
	}

	// 0.5.2：下单量基线缺失时拒绝启动，避免订单池漏掉某种作物。
	cfg, _ = Load(filepath.Join("..", "..", "config", "config.json"))
	cfg.Orders.BaseQuantity = cfg.Orders.BaseQuantity[1:]
	if err := cfg.Validate(); err == nil {
		t.Fatal("baseQuantity 缺少作物时应断言失败")
	}

	// 邻居权重合计不为 1 时拒绝启动，避免排序被悄悄放大。
	cfg, _ = Load(filepath.Join("..", "..", "config", "config.json"))
	cfg.Social.Neighbors.Weights.Value = 0.9
	if err := cfg.Validate(); err == nil {
		t.Fatal("邻居权重合计不为 1 时应断言失败")
	}
}

// 新手链断言：播种步骤的作物解锁等级不能高于前面步骤累计 XP 所能达到的等级。
func TestTutorialBehaviorStepsMustBeReachable(t *testing.T) {
	t.Setenv("PPSTORY_MYSQL_DSN", "ppstory:test@tcp(127.0.0.1:3306)/ppstory")
	cfg, err := Load(filepath.Join("..", "..", "config", "config.json"))
	if err != nil {
		t.Fatalf("加载基准配置失败: %v", err)
	}

	// 第一步就要求播种胡萝卜（需 Lv2），前面没有 XP，应当断言失败。
	bad := []domain.QuestStepDef{
		{ID: "q1", Type: domain.QuestTypePlant, Target: 1, CropID: "carrot", XP: 10},
	}
	if err := validateTutorial(Tutorial{Enabled: true, Steps: bad}, cfg.Game.Crops, cfg.Game.Levels); err == nil {
		t.Fatal("播种步骤解锁等级不可达时应断言失败")
	}

	// 先给足 200 XP 再要求播种胡萝卜就合法。
	ok := []domain.QuestStepDef{
		{ID: "q1", Type: domain.QuestTypeHarvest, Target: 1, XP: 230},
		{ID: "q2", Type: domain.QuestTypePlant, Target: 1, CropID: "carrot", XP: 70},
	}
	if err := validateTutorial(Tutorial{Enabled: true, Steps: ok}, cfg.Game.Crops, cfg.Game.Levels); err != nil {
		t.Fatalf("累计 XP 足够时不应断言失败: %v", err)
	}

	// 收获类行为步骤同样要覆盖：胡萝卜需 Lv2，前面没有 XP 时断言失败。
	badHarvest := []domain.QuestStepDef{
		{ID: "h1", Type: domain.QuestTypeHarvestCount, Target: 3, CropID: "carrot", XP: 10},
	}
	if err := validateTutorial(Tutorial{Enabled: true, Steps: badHarvest}, cfg.Game.Crops, cfg.Game.Levels); err == nil {
		t.Fatal("收获步骤引用的作物未解锁时应断言失败")
	}
	// 只靠 60 XP 启动经验也到不了 Lv2（60 < 200），仍应断言失败。
	if err := validateTutorial(Tutorial{Enabled: true, StarterXP: 60, Steps: badHarvest}, cfg.Game.Crops, cfg.Game.Levels); err == nil {
		t.Fatal("60 XP 启动经验不足以解锁胡萝卜，应断言失败")
	}

	// 定稿新手链：16 步，前 7 步 350 金币 / 300 XP，8–16 步只发金币与物品不发 XP，
	// 合计 850 金币 / 300 XP；启动经验 60 XP 不计入合计。
	var totalXP, totalCoins, first5 int64
	for i, step := range cfg.Game.Tutorial.Steps {
		totalXP += step.XP
		totalCoins += step.Coins
		if i < 5 {
			first5 += step.XP
		}
	}
	if len(cfg.Game.Tutorial.Steps) != 16 || totalXP != 300 || totalCoins != 850 || first5 != 230 || cfg.Game.Tutorial.StarterXP != 60 {
		t.Fatalf("新手链应为 16 步 / 850 币 / 300 XP（前 5 步 230），实际 %d 步 / %d 币 / %d XP / 前5 %d / starter %d",
			len(cfg.Game.Tutorial.Steps), totalCoins, totalXP, first5, cfg.Game.Tutorial.StarterXP)
	}
	for _, step := range cfg.Game.Tutorial.Steps[7:] {
		if step.XP != 0 {
			t.Fatalf("第 8 步之后不应再发 XP: %s xp=%d", step.ID, step.XP)
		}
	}

	// 8–16 步的新类型允许 XP=0，但 target 必须大于 0。
	zeroXP := []domain.QuestStepDef{
		{ID: "b1", Type: domain.QuestTypeBatchHarvest, Target: 6},
		{ID: "s1", Type: domain.QuestTypeSellCount, Target: 40},
		{ID: "u1", Type: domain.QuestTypeUnlockPlot, Target: 7},
		{ID: "o1", Type: domain.QuestTypeCompleteOrder, Target: 2},
		{ID: "c1", Type: domain.QuestTypeCare, Target: 1},
		{ID: "t1", Type: domain.QuestTypeStealCount, Target: 1},
		{ID: "n1", Type: domain.QuestTypeCareNeighbor, Target: 1},
	}
	if err := validateTutorial(Tutorial{Enabled: true, Steps: zeroXP}, cfg.Game.Crops, cfg.Game.Levels); err != nil {
		t.Fatalf("新步骤类型且 XP=0 时应通过校验: %v", err)
	}
	badTarget := []domain.QuestStepDef{{ID: "b1", Type: domain.QuestTypeBatchHarvest, Target: 0}}
	if err := validateTutorial(Tutorial{Enabled: true, Steps: badTarget}, cfg.Game.Crops, cfg.Game.Levels); err == nil {
		t.Fatal("新步骤类型 target 为 0 时应断言失败")
	}
}

// 阶段 2 配置默认必须是仓库内相对路径（make run 在任意无 /etc/ppstory 的机器也要能起），
// 并允许 PPSTORY_STAGE2_CONFIG 覆盖以适配部署机的绝对路径。
func TestStage2ConfigPathDefaultsAndEnvOverride(t *testing.T) {
	t.Setenv("PPSTORY_MYSQL_DSN", "ppstory:test@tcp(127.0.0.1:3306)/ppstory")
	t.Setenv("PPSTORY_STAGE2_CONFIG", "")

	cfg, err := Load(filepath.Join("..", "..", "config", "config.json"))
	if err != nil {
		t.Fatalf("加载基准配置失败: %v", err)
	}
	want := filepath.Join("config", "stage2_config.json")
	if cfg.Stage2.ConfigPath != want {
		t.Fatalf("stage2.config_path 默认应为 %q，实际 %q", want, cfg.Stage2.ConfigPath)
	}
	if filepath.IsAbs(cfg.Stage2.ConfigPath) {
		t.Fatalf("默认路径不能是绝对路径: %q", cfg.Stage2.ConfigPath)
	}

	t.Setenv("PPSTORY_STAGE2_CONFIG", "/opt/ppstory/stage2_config.json")
	cfg, err = Load(filepath.Join("..", "..", "config", "config.json"))
	if err != nil {
		t.Fatalf("环境变量覆盖后加载失败: %v", err)
	}
	if cfg.Stage2.ConfigPath != "/opt/ppstory/stage2_config.json" {
		t.Fatalf("PPSTORY_STAGE2_CONFIG 未生效: %q", cfg.Stage2.ConfigPath)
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
