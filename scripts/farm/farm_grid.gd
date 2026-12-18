class_name FarmGrid
extends Node2D
## 等距农田网格：TileSet 等距形状，格子 144×84（半格 72×42），4 列 × 6 行共 24 格。
## 只负责渲染地块/锁定态/作物与选中态，不发请求、不处理业务规则。
## 美术：批次 1（assets/art/tiles、assets/art/crops），地块 176×116（含 16px 透明外扩），
## 菱形在贴图内居中，故 TileSet 不需要额外 texture_origin 偏移。

signal plot_selected(cell: Vector2i)

const SOURCE_ID := 0
## 图集列：0/1=耕地 plow，2/3=干燥 dry，4/5=草地 grass，6/7=湿润 wet
const ATLAS_PLOW_A := Vector2i(0, 0)
const ATLAS_PLOW_B := Vector2i(1, 0)
const ATLAS_GRASS_A := Vector2i(4, 0)
const ATLAS_GRASS_B := Vector2i(5, 0)

## 作物帧：128×160，底部锚点 (64,156)，交付统一缩放 0.398
const CROP_SCALE := 0.398
const CROP_OFFSET := Vector2(-64.0, -156.0)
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

@export var columns: int = 4
@export var rows: int = 6

@onready var soil: TileMapLayer = $Soil
@onready var locked_layer: Node2D = $Locked
@onready var crops: Node2D = $Crops
@onready var highlight: Node2D = $Highlight

var _plots: Array = []          # index -> plot view（Protocol.plot 结构）
var _by_cell: Dictionary = {}   # Vector2i -> plot view
var _selected := Vector2i(-1, -1)
var _stage_key: String = ""     # 作物帧签名，避免每帧重建

func _ready() -> void:
	_place_barn()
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
	_sync_highlight()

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

func selected_cell() -> Vector2i:
	return _selected

func get_plot(cell: Vector2i) -> Dictionary:
	return _by_cell.get(cell, {})

func is_locked(cell: Vector2i) -> bool:
	var plot := get_plot(cell)
	return not plot.is_empty() and not bool(plot.get("unlocked", true))

func clear_selection() -> void:
	_selected = Vector2i(-1, -1)
	highlight.visible = false

func select_cell(cell: Vector2i) -> void:
	if not _by_cell.has(cell):
		return
	_selected = cell
	highlight.position = soil.map_to_local(cell)
	highlight.visible = true
	plot_selected.emit(cell)

## 网格在本地坐标下的包围盒，供相机取景
## 升级态接口：目前只放 Lv1，服务端有谷仓等级后再调用
func set_barn_level(level: int) -> void:
	var clamped := clampi(level, 1, BARN_TEXTURES.size())
	var path := str(BARN_TEXTURES[clamped])
	if ResourceLoader.exists(path):
		var tex := load(path)
		if tex != null:
			$Barn.texture = tex
	_place_barn()

## 3×2 占地的南顶点贴在农田包围盒右上角外侧，图片按 bottom_center 对齐
func _place_barn() -> void:
	var barn := get_node_or_null("Barn")
	if barn == null or barn.texture == null:
		return
	var rect := content_rect()
	if rect.size.x <= 0.0:
		return
	var display := BARN_SIZE * BARN_SCALE
	# 锚点＝包围盒右上角外侧，再按其 bottom_center 摆图
	var anchor := Vector2(rect.end.x + 60.0, rect.position.y + 150.0)
	(barn as Node2D).position = anchor + Vector2(-display.x * 0.5, -display.y)
	# 屏幕内收：整只谷仓不出屏、不被顶部 HUD 压住
	var xf := get_viewport().get_canvas_transform()
	var zoom := xf.get_scale()
	var top_left: Vector2 = xf * (barn as Node2D).position
	var bottom_right: Vector2 = xf * ((barn as Node2D).position + display)
	if top_left.y < 128.0:
		(barn as Node2D).position.y += (128.0 - top_left.y) / zoom.y
		bottom_right.y = 128.0 + display.y * zoom.y
	if bottom_right.x > 1272.0:
		(barn as Node2D).position.x -= (bottom_right.x - 1272.0) / zoom.x

func content_rect() -> Rect2:
	var tile_size := Vector2(soil.tile_set.tile_size) if soil.tile_set != null else Vector2(144, 84)
	var min_point := Vector2.INF
	var max_point := -Vector2.INF
	for y in rows:
		for x in columns:
			var point := soil.map_to_local(Vector2i(x, y))
			min_point = min_point.min(point)
			max_point = max_point.max(point)
	if min_point == Vector2.INF:
		return Rect2()
	return Rect2(min_point - tile_size * 0.5, (max_point - min_point) + tile_size)

func _rebuild_tiles() -> void:
	soil.clear()
	for y in rows:
		for x in columns:
			var cell := Vector2i(x, y)
			var plot := get_plot(cell)
			if not plot.is_empty() and not bool(plot.get("unlocked", true)):
				soil.set_cell(cell, SOURCE_ID, ATLAS_GRASS_A if (x + y) % 2 == 0 else ATLAS_GRASS_B)
			else:
				soil.set_cell(cell, SOURCE_ID, ATLAS_PLOW_A if (x + y) % 2 == 0 else ATLAS_PLOW_B)

func _rebuild_locked() -> void:
	_clear_children(locked_layer)
	for cell in _by_cell:
		if not bool(_by_cell[cell].get("unlocked", true)):
			_add_locked_marker(cell)

## 作物层完全由 _plots 推导：空地/生长/成熟三态只认地块数据，不复用旧节点
func _rebuild_crops() -> void:
	_clear_children(crops)
	for cell in _by_cell:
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
		sprite.offset = CROP_OFFSET
		sprite.scale = Vector2.ONE * CROP_SCALE
		sprite.position = soil.map_to_local(cell)
		crops.add_child(sprite)

## 锁定地块：草地贴图 + 半透明压暗 + “锁”字标记（批次 1 无锁图标）
func _add_locked_marker(cell: Vector2i) -> void:
	var center := soil.map_to_local(cell)
	var dim := Polygon2D.new()
	dim.polygon = PackedVector2Array([
		center + Vector2(0, -42), center + Vector2(72, 0),
		center + Vector2(0, 42), center + Vector2(-72, 0),
	])
	dim.color = Color(0.03, 0.06, 0.04, 0.35)
	locked_layer.add_child(dim)

	var label := Label.new()
	label.text = "锁"
	label.position = center + Vector2(-9, -18)
	label.add_theme_font_size_override("font_size", 16)
	label.add_theme_color_override("font_color", Color(1, 0.964706, 0.878431, 1))
	label.add_theme_color_override("font_outline_color", Color(0.243137, 0.188235, 0.12549, 1))
	label.add_theme_constant_override("outline_size", 2)
	locked_layer.add_child(label)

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

func _sync_highlight() -> void:
	if _by_cell.has(_selected):
		highlight.position = soil.map_to_local(_selected)
		highlight.visible = true
	else:
		clear_selection()

func _unhandled_input(event: InputEvent) -> void:
	if not (event is InputEventMouseButton):
		return
	var mouse_event := event as InputEventMouseButton
	if not mouse_event.pressed or mouse_event.button_index != MOUSE_BUTTON_LEFT:
		return

	var local_pos := soil.to_local(get_global_mouse_position())
	var cell := soil.local_to_map(local_pos)
	if not _by_cell.has(cell):
		return
	# 只响应菱形范围内的点击，避免点到菱形之间的空隙也选中
	var offset: Vector2 = local_pos - soil.map_to_local(cell)
	var tile_size := Vector2(soil.tile_set.tile_size)
	if absf(offset.x) / (tile_size.x * 0.5) + absf(offset.y) / (tile_size.y * 0.5) > 1.0:
		return

	select_cell(cell)
	get_viewport().set_input_as_handled()
