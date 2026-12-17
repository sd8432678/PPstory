class_name FarmGrid
extends Node2D
## 等距农田网格：TileSet 等距形状，格子 144×84（半格 72×42），4 列 × 6 行共 24 格。
## 只负责渲染地块/锁定态/作物与选中态，不发请求、不处理业务规则。

signal plot_selected(cell: Vector2i)

const SOURCE_ID := 0
const ATLAS_COORDS := Vector2i(0, 0)
const CROP_SEEDLING: Texture2D = preload("res://assets/art/placeholder/crop_seedling_PLACEHOLDER.svg")
const CROP_MATURE: Texture2D = preload("res://assets/art/placeholder/crop_mature_PLACEHOLDER.svg")
const LOCKED_TILE: Texture2D = preload("res://assets/art/placeholder/locked_iso_PLACEHOLDER.svg")

@export var columns: int = 4
@export var rows: int = 6

@onready var soil: TileMapLayer = $Soil
@onready var locked_layer: Node2D = $Locked
@onready var crops: Node2D = $Crops
@onready var highlight: Sprite2D = $Highlight

var _plots: Array = []          # index -> plot view（Protocol.plot 结构）
var _by_cell: Dictionary = {}   # Vector2i -> plot view
var _selected := Vector2i(-1, -1)

func _ready() -> void:
	highlight.visible = false

## 用 Protocol.farm() 的结果渲染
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
	_rebuild_overlays()
	_sync_highlight()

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
			soil.set_cell(Vector2i(x, y), SOURCE_ID, ATLAS_COORDS)

func _rebuild_overlays() -> void:
	for child in locked_layer.get_children():
		child.queue_free()
	for child in crops.get_children():
		child.queue_free()

	for cell in _by_cell:
		var plot: Dictionary = _by_cell[cell]
		if not bool(plot.get("unlocked", true)):
			var lock_sprite := Sprite2D.new()
			lock_sprite.texture = LOCKED_TILE
			lock_sprite.position = soil.map_to_local(cell)
			locked_layer.add_child(lock_sprite)
			continue
		if str(plot.get("state", "empty")) == "empty":
			continue
		var crop_sprite := Sprite2D.new()
		crop_sprite.texture = CROP_MATURE if str(plot.get("state", "")) == "ripe" else CROP_SEEDLING
		crop_sprite.position = soil.map_to_local(cell) + Vector2(0.0, -6.0)
		crops.add_child(crop_sprite)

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
