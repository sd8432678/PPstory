extends Control
## 阶段 2 A 批 Mock 预览入口（不接真服务端，不改阶段 1 农场主界面）
## 运行：godot --path . res://scenes/stage2/tribe_preview.tscn --resolution 1280x720
## 左上角可切换「已加入示例 / 未加入示例 / 重置 Mock」。

const THEME_PATH := "res://ui/theme/panel_skin.tres"

@onready var _panel: Control = %TribePanel

func _ready() -> void:
	# 预览场景固定走 Mock，不影响游戏内真实 HTTP 数据
	Stage2.set_mock_scenario("joined")
	_build_scenario_bar()
	_panel.visible = true
	await _panel.open()

func _build_scenario_bar() -> void:
	var bar := PanelContainer.new()
	var style := StyleBoxFlat.new()
	style.bg_color = Color(0.08, 0.1, 0.07, 0.88)
	style.border_color = Color(0.17, 0.21, 0.13, 1)
	style.set_border_width_all(1)
	style.set_corner_radius_all(6)
	style.content_margin_left = 8
	style.content_margin_right = 8
	style.content_margin_top = 3
	style.content_margin_bottom = 3
	bar.add_theme_stylebox_override("panel", style)
	bar.position = Vector2(12, 4)
	bar.size = Vector2(414, 32)
	bar.theme = load(THEME_PATH)
	add_child(bar)
	var row := Stage2Ui.hbox(6)
	bar.add_child(row)
	row.add_child(Stage2Ui.label("Mock 预览：", &"HudNote", 13, Stage2Ui.CREAM))
	var joined_btn := Stage2Ui.button("已加入示例", Vector2(102, 26))
	joined_btn.pressed.connect(_on_scenario.bind("joined"))
	row.add_child(joined_btn)
	var none_btn := Stage2Ui.button("未加入示例", Vector2(102, 26))
	none_btn.pressed.connect(_on_scenario.bind("none"))
	row.add_child(none_btn)
	var reset_btn := Stage2Ui.button("重置 Mock", Vector2(88, 26))
	reset_btn.pressed.connect(_on_scenario.bind("joined"))
	row.add_child(reset_btn)

func _on_scenario(scenario_name: String) -> void:
	Stage2.set_mock_scenario(scenario_name)
	await _panel.open()
	await _panel.show_tab(0)
