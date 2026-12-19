class_name FarmGrid
extends Node2D
## 正矩形农田网格：6 列 × 4 行共 24 块，单块 128×128，整片 768×512。
## plotIndex 语义不变：服务端 index 0 基，展示为 1 基（index 0–5 是第 1 行）。
## 美术的四态地块贴图未到前由 FarmSoil 用占位纯色绘制；作物沿用 128×160 底边中点锚点。
## 本层只负责渲染地块/锁定态/作物与选中态，不发请求、不处理业务规则。

signal plot_selected(cell: Vector2i)

## 斜铺矩形田板：6 列 × 4 行，行横向排列、每行整体向右上错开成平行四边形。
## x = origin.x + col * stepX + row * shiftX；y = origin.y + row * stepY
## 参数与 FarmSoil 保持一致（美术给正式值后两处同步替换）。
const TILE_WIDTH := 104.0
const TILE_HEIGHT := 96.0
const STEP_X := 112.0
const STEP_Y := 100.0
const SHIFT_X := 34.0
const GRID_ORIGIN := Vector2(40, 24)
const GRASS_MARGIN := 16.0
## 作物帧 128×160，底边中点锚点；缩放后画在格子中央偏上
const CROP_SIZE := Vector2(128, 160)
const CROP_SCALE := 0.78
const CROP_BOTTOM_OFFSET := 30.0
const CROP_STAGE_COUNT := 4
const CROP_STAGES := {
	"wheat": [
		preload("res://assets/art/crops/crop_wheat_s1.png"),
		preload("res://assets/art/crops/crop_wheat_s2.png"),
		preload("res://assets/art/crops/crop_wheat_s3.png"),
		preload("res://assets/art/crops/crop_wheat_s4.png"),
	],
	"carrot": [
		preload("res://assets/art/crops/crop_carrot_s1.png"),
		preload("res://assets/art/crops/crop_carrot_s2.png"),
		preload("res://assets/art/crops/crop_carrot_s3.png"),
		preload("res://assets/art/crops/crop_carrot_s4.png"),
	],
	"corn": [
		preload("res://assets/art/crops/crop_corn_s1.png"),
		preload("res://assets/art/crops/crop_corn_s2.png"),
		preload("res://assets/art/crops/crop_corn_s3.png"),
		preload("res://assets/art/crops/crop_corn_s4.png"),
	],
	"tomato": [
		preload("res://assets/art/crops/crop_tomato_s1.png"),
		preload("res://assets/art/crops/crop_tomato_s2.png"),
		preload("res://assets/art/crops/crop_tomato_s3.png"),
		preload("res://assets/art/crops/crop_tomato_s4.png"),
	],
	"pumpkin": [
		preload("res://assets/art/crops/crop_pumpkin_s1.png"),
		preload("res://assets/art/crops/crop_pumpkin_s2.png"),
		preload("res://assets/art/crops/crop_pumpkin_s3.png"),
		preload("res://assets/art/crops/crop_pumpkin_s4.png"),
	],
	"potato": [
		preload("res://assets/art/crops/crop_potato_s1.png"),
		preload("res://assets/art/crops/crop_potato_s2.png"),
		preload("res://assets/art/crops/crop_potato_s3.png"),
		preload("res://assets/art/crops/crop_potato_s4.png"),
	],
}
## 服务端存在但美术未交付的作物才走兜底；0.4.1 的 6 种作物均已覆盖
const CROP_FALLBACK := "wheat"
## 谷仓：纯装饰，3×2 占地、bottom_center 锚点、不可点击；升级态接口先留好，数据暂不接
const BARN_SIZE := Vector2(420, 379)
## 显示缩放：按 3×2 格视觉体量（约 252×227），保证 1280×720 下整体可见
const BARN_SCALE := 0.6
const BARN_FOOTPRINT := Vector2i(3, 2)
const BARN_TEXTURES := {
	1: "res://assets/art/buildings/building_barn_01.png",
	2: "res://assets/art/buildings/building_barn_02.png",
	3: "res://assets/art/buildings/building_barn_03.png",
}

## 选中与「下一块可解锁」配色
const HIGHLIGHT_FILL := Color(1, 0.92, 0.45, 0.18)
const HIGHLIGHT_LINE := Color(1, 0.92, 0.45, 0.95)
const MULTI_FILL := Color(0.62, 0.87, 0.45, 0.16)
const MULTI_LINE := Color(0.62, 0.87, 0.45, 0.9)
const NEXT_FILL := Color(1, 0.78, 0.35, 0.14)
const NEXT_LINE := Color(1, 0.78, 0.35, 1.0)
const NEXT_TEXT := Color(1, 0.87, 0.55, 1.0)

@export var columns: int = 6
@export var rows: int = 4

@onready var soil: FarmSoil = $Soil
@onready var locked_layer: Node2D = $Locked
@onready var crops: Node2D = $Crops
@onready var highlight: Node2D = $Highlight
@onready var selection_layer: Node2D = $Selection

var _plots: Array = []          # index -> plot view（Protocol.plot 结构）
var _by_cell: Dictionary = {}   # Vector2i -> plot view
var _selected := Vector2i(-1, -1)
var _selection: Dictionary = {} # Vector2i -> true，支持 Ctrl 多选 / Shift 连选
var _anchor := Vector2i(-1, -1)
var _stage_key: String = ""     # 作物帧签名，避免每帧重建
var _next_unlock := Vector2i(-1, -1)

func _ready() -> void:
	place_barn()
	highlight.visible = false

## 用 Protocol.farm() 的结果渲染（整块替换：先清空旧覆盖层，避免重复刷新叠加）
func render_farm(farm: Dictionary) -> void:
	columns = maxi(int(farm.get("width", columns)), 1)
	rows = maxi(int(farm.get("height", rows)), 1)
	_plots = farm.get("plots", [])
	_by_cell.clear()
	for plot_any in _plots:
		if typeof(plot_any) != TYPE_DICTIONARY:
			continue
		var plot: Dictionary = plot_any
		_by_cell[Vector2i(int(plot.get("x", 0)), int(plot.get("y", 0)))] = plot
	_rebuild_tiles()
	_rebuild_locked()
	_rebuild_crops()
	_stage_key = _crop_signature()
	_sync_highlights()

## 每秒调用：生长阶段变化时只重建作物层（不重建地块与锁定标记）
func refresh_crops() -> void:
	var key := _crop_signature()
	if key == _stage_key:
		return
	_stage_key = key
	_rebuild_crops()

## 立即从场景树移除并释放，保证同一帧内多次重建也不会残留/叠加
func _clear_children(node: Node) -> void:
	for child in node.get_children():
		node.remove_child(child)
		child.queue_free()

func _crop_signature() -> String:
	var parts := PackedStringArray()
	for plot_any in _plots:
		if typeof(plot_any) != TYPE_DICTIONARY:
			continue
		var plot: Dictionary = plot_any
		if not bool(plot.get("unlocked", true)) or _display_state(plot) == "empty":
			continue
		parts.append("%d:%s:%d" % [int(plot.get("index", 0)), str(plot.get("crop_id", "")), _stage_of(plot)])
	return "|".join(parts)

# ---------------------------------------------------------------- 坐标与查询

func cell_rect(cell: Vector2i) -> Rect2:
	var origin := GRID_ORIGIN + Vector2(float(cell.x) * STEP_X + float(cell.y) * SHIFT_X, float(cell.y) * STEP_Y)
	return Rect2(origin, Vector2(TILE_WIDTH, TILE_HEIGHT))

## 斜铺网格反解：先按 y 求行，再按该行的水平偏移求列
func cell_at(local_pos: Vector2) -> Vector2i:
	var local := local_pos - GRID_ORIGIN
	var row := floori(local.y / STEP_Y)
	var col := floori((local.x - float(row) * SHIFT_X) / STEP_X)
	return Vector2i(col, row)

func selected_cell() -> Vector2i:
	return _selected

## 当前多选地块（按 plot index 排序，播种/收获按顺序逐块请求）
func selected_cells() -> Array:
	var cells: Array = _selection.keys()
	cells.sort_custom(func(a: Vector2i, b: Vector2i) -> bool:
		return (a.y * columns + a.x) < (b.y * columns + b.x))
	return cells

func get_plot(cell: Vector2i) -> Dictionary:
	return _by_cell.get(cell, {})

func is_locked(cell: Vector2i) -> bool:
	var plot := get_plot(cell)
	return not plot.is_empty() and not bool(plot.get("unlocked", true))

## 下一块可解锁：按 plot index 顺序的第一块锁定地块
func next_locked_cell() -> Vector2i:
	var best := Vector2i(-1, -1)
	var best_index := 1 << 30
	for cell_any in _by_cell.keys():
		var cell: Vector2i = cell_any
		var plot: Dictionary = _by_cell[cell]
		if bool(plot.get("unlocked", true)):
			continue
		var index := int(plot.get("index", 0))
		if index < best_index:
			best_index = index
			best = cell
	return best

func next_unlock_info() -> Dictionary:
	var cell := next_locked_cell()
	if cell.x < 0:
		return {}
	var plot := get_plot(cell)
	return {
		"cell": cell,
		"index": int(plot.get("index", 0)),
		"required_level": int(plot.get("required_level", 1)),
		"unlock_cost": int(plot.get("unlock_cost", 0)),
	}

## 所有已解锁的空地（批量播种「全部空地」用）
func empty_unlocked_cells() -> Array:
	var cells: Array = []
	for cell_any in _by_cell.keys():
		var cell: Vector2i = cell_any
		var plot: Dictionary = _by_cell[cell]
		if not bool(plot.get("unlocked", true)):
			continue
		if _display_state(plot) != "empty":
			continue
		cells.append(cell)
	cells.sort_custom(func(a: Vector2i, b: Vector2i) -> bool:
		return (a.y * columns + a.x) < (b.y * columns + b.x))
	return cells

# ---------------------------------------------------------------- 选中

func clear_selection() -> void:
	_selected = Vector2i(-1, -1)
	_anchor = Vector2i(-1, -1)
	_selection.clear()
	highlight.visible = false
	_clear_children(selection_layer)

## additive=true：Ctrl 点击切换单格；range_select=true：Shift 连选矩形区域
func select_cell(cell: Vector2i, additive: bool = false, range_select: bool = false) -> void:
	if not _by_cell.has(cell):
		return
	if range_select and _anchor.x >= 0 and _by_cell.has(_anchor):
		_selection.clear()
		var x0 := mini(_anchor.x, cell.x)
		var x1 := maxi(_anchor.x, cell.x)
		var y0 := mini(_anchor.y, cell.y)
		var y1 := maxi(_anchor.y, cell.y)
		for y in range(y0, y1 + 1):
			for x in range(x0, x1 + 1):
				var pick := Vector2i(x, y)
				if _by_cell.has(pick):
					_selection[pick] = true
		_selected = cell
	elif additive:
		if _selection.has(cell):
			_selection.erase(cell)
			if _selected == cell:
				_selected = _first_selected()
		else:
			_selection[cell] = true
			_selected = cell
			_anchor = cell
	else:
		_selection.clear()
		_selection[cell] = true
		_selected = cell
		_anchor = cell
	_sync_highlights()
	plot_selected.emit(cell)

func _first_selected() -> Vector2i:
	for cell_any in _selection.keys():
		return cell_any
	return Vector2i(-1, -1)

func _sync_highlights() -> void:
	highlight.visible = false
	_clear_children(selection_layer)
	if _selection.is_empty() or not _by_cell.has(_selected):
		_selected = Vector2i(-1, -1)
		return
	var primary := highlight as FarmHighlight
	if primary != null:
		primary.configure(Vector2(TILE_WIDTH, TILE_HEIGHT), HIGHLIGHT_FILL, HIGHLIGHT_LINE, 3, 10)
	highlight.position = cell_rect(_selected).position
	highlight.visible = true
	for cell_any in _selection.keys():
		var cell: Vector2i = cell_any
		if cell == _selected:
			continue
		_add_round_marker(selection_layer, cell, MULTI_FILL, MULTI_LINE, 3)

## 圆角方砖高亮/压暗（与选中态同形，便于多选与锁定态复用）
func _add_round_marker(parent: Node2D, cell: Vector2i, fill: Color, line: Color, width: int) -> void:
	var marker := FarmHighlight.new()
	marker.configure(Vector2(TILE_WIDTH, TILE_HEIGHT), fill, line, width, 10)
	marker.position = cell_rect(cell).position
	parent.add_child(marker)

# ---------------------------------------------------------------- 渲染

## 网格在本地坐标下的包围盒（含草地边缘），供相机取景
func content_rect() -> Rect2:
	var min_point := Vector2.INF
	var max_point := -Vector2.INF
	for y in rows:
		for x in columns:
			var rect := cell_rect(Vector2i(x, y))
			min_point = min_point.min(rect.position)
			max_point = max_point.max(rect.end)
	if min_point == Vector2.INF:
		return Rect2()
	return Rect2(min_point, max_point - min_point).grow(GRASS_MARGIN)

## 升级态接口：目前只放 Lv1，服务端有谷仓等级后再调用
func set_barn_level(level: int) -> void:
	var clamped := clampi(level, 1, BARN_TEXTURES.size())
	var path := str(BARN_TEXTURES[clamped])
	if ResourceLoader.exists(path):
		var tex := load(path)
		if tex != null:
			$Barn.texture = tex
	place_barn()

## 紧贴农田包围盒右上角外侧：屏幕坐标算完再换回本地，保证整只谷仓可见且不压地块
func place_barn() -> void:
	var barn := get_node_or_null("Barn") as Sprite2D
	if barn == null or barn.texture == null:
		return
	var rect := content_rect()
	if rect.size.x <= 0.0:
		return
	var xf := get_viewport().get_canvas_transform()
	var zoom := xf.get_scale()
	var screen_rect := Rect2(xf * rect.position, rect.size * zoom)
	var target := Vector2(screen_rect.end.x + 20.0, maxf(screen_rect.position.y, 128.0))
	var max_x := 1272.0 - BARN_SIZE.x * BARN_SCALE * zoom.x
	target.x = minf(target.x, max_x)
	barn.global_position = xf.affine_inverse() * target

func _rebuild_tiles() -> void:
	var cells: Dictionary = {}
	for y in rows:
		for x in columns:
			var cell := Vector2i(x, y)
			var plot := get_plot(cell)
			var locked := not plot.is_empty() and not bool(plot.get("unlocked", true))
			cells[cell] = {"locked": locked}
	soil.render(cells, columns, rows)

func _rebuild_locked() -> void:
	_clear_children(locked_layer)
	_next_unlock = next_locked_cell()
	for cell_any in _by_cell.keys():
		var cell: Vector2i = cell_any
		if bool(_by_cell[cell].get("unlocked", true)):
			continue
		_add_locked_marker(cell, cell == _next_unlock)

## 作物层完全由 _plots 推导：空地/生长/成熟三态只认地块数据，不复用旧节点
func _rebuild_crops() -> void:
	_clear_children(crops)
	for cell_any in _by_cell.keys():
		var cell: Vector2i = cell_any
		var plot: Dictionary = _by_cell[cell]
		if not bool(plot.get("unlocked", true)):
			continue
		if _display_state(plot) == "empty":
			continue
		var stage := _stage_of(plot)
		var frames: Array = CROP_STAGES.get(str(plot.get("crop_id", "")), CROP_STAGES[CROP_FALLBACK])
		var sprite := Sprite2D.new()
		sprite.texture = frames[clampi(stage - 1, 0, CROP_STAGE_COUNT - 1)]
		sprite.centered = false
		# 底边中点锚点：offset 让贴图底边落在 sprite.position
		sprite.offset = Vector2(-CROP_SIZE.x * 0.5, -CROP_SIZE.y)
		sprite.scale = Vector2.ONE * CROP_SCALE
		var rect := cell_rect(cell)
		sprite.position = Vector2(rect.get_center().x, rect.position.y + TILE_HEIGHT * 0.5 + CROP_BOTTOM_OFFSET)
		crops.add_child(sprite)

## 锁定地块：整格压暗 + “锁”字；下一块可解锁额外描金边并显示等级/价格
func _add_locked_marker(cell: Vector2i, is_next: bool) -> void:
	var rect := cell_rect(cell)
	_add_round_marker(locked_layer, cell, Color(0.03, 0.06, 0.04, 0.12 if is_next else 0.42), Color(0, 0, 0, 0), 0)

	if is_next:
		_add_round_marker(locked_layer, cell, NEXT_FILL, NEXT_LINE, 3)
		var title := Label.new()
		title.text = "下一块"
		title.position = rect.position + Vector2(0, 2)
		title.size = Vector2(TILE_WIDTH, 14)
		title.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
		title.add_theme_font_size_override("font_size", 10)
		title.add_theme_color_override("font_color", NEXT_TEXT)
		title.add_theme_color_override("font_outline_color", Color(0.243137, 0.188235, 0.12549, 1))
		title.add_theme_constant_override("outline_size", 3)
		locked_layer.add_child(title)

	var label := Label.new()
	label.text = "锁"
	label.position = rect.position + Vector2(0, 16)
	label.size = Vector2(TILE_WIDTH, 26)
	label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	label.add_theme_font_size_override("font_size", 18 if is_next else 16)
	label.add_theme_color_override("font_color", Color(1, 0.964706, 0.878431, 0.95 if is_next else 0.6))
	label.add_theme_color_override("font_outline_color", Color(0.243137, 0.188235, 0.12549, 1))
	label.add_theme_constant_override("outline_size", 2)
	locked_layer.add_child(label)

	if is_next:
		var plot := get_plot(cell)
		var info := Label.new()
		info.text = "Lv.%d · %s金币" % [
			int(plot.get("required_level", 1)),
			_str_coins(int(plot.get("unlock_cost", 0))),
		]
		info.position = rect.position + Vector2(0, 46)
		info.size = Vector2(TILE_WIDTH, 16)
		info.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
		info.clip_text = true
		info.add_theme_font_size_override("font_size", 10)
		info.add_theme_color_override("font_color", Color(1, 0.964706, 0.878431, 1))
		info.add_theme_color_override("font_outline_color", Color(0.243137, 0.188235, 0.12549, 1))
		info.add_theme_constant_override("outline_size", 3)
		locked_layer.add_child(info)

func _str_coins(value: int) -> String:
	var text := str(absi(value))
	var out := ""
	var count := 0
	for i in range(text.length() - 1, -1, -1):
		out = text[i] + out
		count += 1
		if count % 3 == 0 and i > 0:
			out = "," + out
	return ("-" if value < 0 else "") + out

## 服务端只给 growing + ripe_at，这里按校时后的时间推导显示状态
func _display_state(plot: Dictionary) -> String:
	var state := str(plot.get("state", "empty"))
	if state == "growing":
		var ripe_at := int(plot.get("ripe_at", 0))
		if ripe_at > 0 and Net.server_now_ms() >= ripe_at:
			return "ripe"
	return state

## 生长阶段 1..4：按 planted_at → ripe_at 的进度切帧；拜访视图缺 planted_at 时用第 2 帧
func _stage_of(plot: Dictionary) -> int:
	if _display_state(plot) == "ripe":
		return CROP_STAGE_COUNT
	var planted_at := int(plot.get("planted_at", 0))
	var ripe_at := int(plot.get("ripe_at", 0))
	if planted_at > 0 and ripe_at > planted_at:
		var progress := clampf(float(Net.server_now_ms() - planted_at) / float(ripe_at - planted_at), 0.0, 1.0)
		return clampi(int(ceilf(progress * CROP_STAGE_COUNT)), 1, CROP_STAGE_COUNT)
	return 2

func _unhandled_input(event: InputEvent) -> void:
	if not (event is InputEventMouseButton):
		return
	var mouse_event := event as InputEventMouseButton
	if not mouse_event.pressed or mouse_event.button_index != MOUSE_BUTTON_LEFT:
		return

	var local_pos := to_local(get_global_mouse_position())
	var cell := cell_at(local_pos)
	if not _by_cell.has(cell):
		return
	if not cell_rect(cell).has_point(local_pos):
		return

	var additive := mouse_event.ctrl_pressed or Input.is_key_pressed(KEY_CTRL)
	select_cell(cell, additive, mouse_event.shift_pressed)
	get_viewport().set_input_as_handled()
