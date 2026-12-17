class_name FarmGrid
extends Node2D
## 等距农田网格：TileSet 使用等距形状，格子 144×84（半格 72×42）。
## 只负责渲染地块/作物与选中态，不发请求、不处理业务规则。

signal plot_selected(cell: Vector2i)

const SOURCE_ID := 0
const ATLAS_COORDS := Vector2i(0, 0)
const CROP_SEEDLING: Texture2D = preload("res://assets/art/placeholder/crop_seedling_PLACEHOLDER.svg")
const CROP_MATURE: Texture2D = preload("res://assets/art/placeholder/crop_mature_PLACEHOLDER.svg")

@export var columns: int = 4
@export var rows: int = 6

@onready var soil: TileMapLayer = $Soil
@onready var crops: Node2D = $Crops
@onready var highlight: Sprite2D = $Highlight

var _plots: Dictionary = {}
var _selected := Vector2i(-1, -1)

func _ready() -> void:
	highlight.visible = false

## 按服务端农场数据渲染。plots 元素假定字段：x, y, state("empty"/"occupied"), stage("seed"/"growing"/"mature")
func render_farm(farm: Dictionary) -> void:
	columns = maxi(int(farm.get("width", columns)), 1)
	rows = maxi(int(farm.get("height", rows)), 1)

	_plots.clear()
	# 先按农田尺寸铺满空地，再用服务端地块数据覆盖，保证空农场也能点击选中
	for y in rows:
		for x in columns:
			_plots[Vector2i(x, y)] = {"x": x, "y": y, "state": "empty"}
	for plot_any in farm.get("plots", []):
		if typeof(plot_any) != TYPE_DICTIONARY:
			continue
		var plot: Dictionary = plot_any
		var cell := Vector2i(int(plot.get("x", 0)), int(plot.get("y", 0)))
		if not _plots.has(cell):
			continue
		if not plot.has("state"):
			plot["state"] = "occupied"
		_plots[cell] = plot

	_rebuild_tiles()
	_rebuild_crops()
	_sync_highlight()

func selected_cell() -> Vector2i:
	return _selected

func get_plot(cell: Vector2i) -> Dictionary:
	return _plots.get(cell, {})

func clear_selection() -> void:
	_selected = Vector2i(-1, -1)
	highlight.visible = false

func select_cell(cell: Vector2i) -> void:
	if not _plots.has(cell):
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

func _rebuild_crops() -> void:
	for child in crops.get_children():
		child.queue_free()
	for cell in _plots:
		var plot: Dictionary = _plots[cell]
		if str(plot.get("state", "empty")) == "empty":
			continue
		var sprite := Sprite2D.new()
		sprite.texture = CROP_MATURE if str(plot.get("stage", "")) == "mature" else CROP_SEEDLING
		sprite.position = soil.map_to_local(cell) + Vector2(0.0, -6.0)
		crops.add_child(sprite)

func _sync_highlight() -> void:
	if _plots.has(_selected):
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

	var cell := soil.local_to_map(soil.to_local(get_global_mouse_position()))
	if not _plots.has(cell):
		return
	# 只响应菱形范围内的点击，避免点到菱形之间的空隙也选中
	var offset: Vector2 = soil.to_local(get_global_mouse_position()) - soil.map_to_local(cell)
	var tile_size := Vector2(soil.tile_set.tile_size)
	if absf(offset.x) / (tile_size.x * 0.5) + absf(offset.y) / (tile_size.y * 0.5) > 1.0:
		return

	select_cell(cell)
	get_viewport().set_input_as_handled()
