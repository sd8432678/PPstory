class_name Stage2Ui
extends RefCounted
## 阶段 2 页面通用组件（C7：次数徽章、进度条、卡片、空态、错误提示、页签样式）
## 浅底一律深棕 #3A2A18 无描边；深色徽章/页签用奶白 #FFF6E0 + 2px 描边（typography.md §2.1）。

const DARK := Color(0.227451, 0.164706, 0.094118, 1)
const TITLE := Color(0.352941, 0.270588, 0.180392, 1)
const MUTED := Color(0.419608, 0.360784, 0.286275, 1)
const GREEN := Color(0.431373, 0.498039, 0.207843, 1)
const RED := Color(0.752941, 0.27451, 0.227451, 1)
const BRASS := Color(0.87451, 0.717647, 0.34902, 1)
const CREAM := Color(1, 0.964706, 0.878431, 1)
const OUTLINE := Color(0.243137, 0.188235, 0.12549, 1)
const CARD_BG := Color(0.972549, 0.92549, 0.803922, 1)
const CARD_BORDER := Color(0.784314, 0.639216, 0.419608, 1)
const MUTED_BG := Color(0.847059, 0.784314, 0.647059, 1)

static var _tab_style_on: StyleBoxTexture = null
static var _tab_style_off: StyleBoxTexture = null

static func clear(node: Node) -> void:
	for child in node.get_children():
		node.remove_child(child)
		child.queue_free()

static func card() -> PanelContainer:
	var panel := PanelContainer.new()
	panel.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	panel.add_theme_stylebox_override("panel", card_style())
	return panel

static func card_style() -> StyleBoxFlat:
	var style := StyleBoxFlat.new()
	style.bg_color = CARD_BG
	style.border_color = CARD_BORDER
	style.set_border_width_all(1)
	style.set_corner_radius_all(8)
	style.content_margin_left = 12
	style.content_margin_right = 12
	style.content_margin_top = 10
	style.content_margin_bottom = 10
	return style

static func label(text: String, variation: StringName = &"", font_size: int = 0, color: Color = Color(0, 0, 0, 0)) -> Label:
	var node := Label.new()
	node.text = text
	if variation != &"":
		node.theme_type_variation = variation
	if font_size > 0:
		node.add_theme_font_size_override("font_size", font_size)
	if color.a > 0.0:
		node.add_theme_color_override("font_color", color)
	return node

static func wrapped_label(text: String, variation: StringName = &"", font_size: int = 0, color: Color = Color(0, 0, 0, 0)) -> Label:
	var node := label(text, variation, font_size, color)
	node.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
	node.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	return node

static func button(text: String, min_size: Vector2 = Vector2(80, 36), small: bool = true) -> Button:
	var node := Button.new()
	node.text = text
	if small:
		node.theme_type_variation = &"BtnSm"
	node.custom_minimum_size = min_size
	node.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	return node

static func hbox(separation: int = 8) -> HBoxContainer:
	var node := HBoxContainer.new()
	node.add_theme_constant_override("separation", separation)
	node.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	return node

static func vbox(separation: int = 8) -> VBoxContainer:
	var node := VBoxContainer.new()
	node.add_theme_constant_override("separation", separation)
	node.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	return node

static func spacer() -> Control:
	var node := Control.new()
	node.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	return node

static func progress_bar(value: float, max_value: float, min_width: float = 240.0) -> ProgressBar:
	var bar := ProgressBar.new()
	bar.custom_minimum_size = Vector2(min_width, 14)
	bar.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	bar.max_value = maxf(max_value, 1.0)
	bar.value = clampf(value, 0.0, bar.max_value)
	bar.show_percentage = false
	return bar

static func badge(text: String, bg: Color, fg: Color) -> PanelContainer:
	var pill := PanelContainer.new()
	var style := StyleBoxFlat.new()
	style.bg_color = bg
	style.set_corner_radius_all(9)
	style.content_margin_left = 8
	style.content_margin_right = 8
	style.content_margin_top = 2
	style.content_margin_bottom = 2
	pill.add_theme_stylebox_override("panel", style)
	var text_label := label(text, &"RowTitle", 12, fg)
	pill.add_child(text_label)
	pill.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	return pill

static func empty_state(text: String) -> PanelContainer:
	var panel := card()
	var body := vbox(6)
	body.alignment = BoxContainer.ALIGNMENT_CENTER
	var message := wrapped_label(text, &"PanelSub", 16, MUTED)
	message.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	body.add_child(message)
	panel.add_child(body)
	return panel

## 页签底图九宫格（选中 ui_tab / 未选中 ui_tab_off，规格见 ui_skin_manifest.json）
static func apply_tab_style(button: Button, selected: bool) -> void:
	if _tab_style_on == null or _tab_style_off == null:
		_build_tab_styles()
	var style: StyleBoxTexture = _tab_style_on if selected else _tab_style_off
	button.add_theme_stylebox_override("normal", style)
	button.add_theme_stylebox_override("hover", style)
	button.add_theme_stylebox_override("pressed", style)
	button.add_theme_stylebox_override("focus", style)
	button.add_theme_font_size_override("font_size", 16)
	if selected:
		button.add_theme_color_override("font_color", DARK)
		button.add_theme_color_override("font_hover_color", DARK)
		button.add_theme_color_override("font_pressed_color", DARK)
		button.add_theme_constant_override("outline_size", 0)
	else:
		button.add_theme_color_override("font_color", CREAM)
		button.add_theme_color_override("font_hover_color", CREAM)
		button.add_theme_color_override("font_pressed_color", CREAM)
		button.add_theme_color_override("font_outline_color", OUTLINE)
		button.add_theme_constant_override("outline_size", 2)

static func _build_tab_styles() -> void:
	_tab_style_on = _make_tab_style("res://assets/art/ui/skin/ui_tab.png")
	_tab_style_off = _make_tab_style("res://assets/art/ui/skin/ui_tab_off.png")

static func _make_tab_style(path: String) -> StyleBoxTexture:
	var style := StyleBoxTexture.new()
	style.texture = load(path)
	style.texture_margin_left = 60.0
	style.texture_margin_top = 30.0
	style.texture_margin_right = 60.0
	style.texture_margin_bottom = 20.0
	style.content_margin_left = 16.0
	style.content_margin_right = 16.0
	style.content_margin_top = 4.0
	style.content_margin_bottom = 8.0
	return style
