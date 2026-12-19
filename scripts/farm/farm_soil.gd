class_name FarmSoil
extends Node2D
## 单点透视田板占位：四角由 FarmGrid 的单应变换给出，逐格按四边形绘制。
## 美术 B 版四态砖/土边贴图到位后，把这里的纯色四边形换成贴图绘制即可，格位不用改。

const SOIL_MARGIN := 18.0

const COLOR_SOIL := Color(0.478, 0.337, 0.208, 1.0)
const COLOR_SOIL_ALT := Color(0.502, 0.357, 0.224, 1.0)
const COLOR_GRASS_LOCKED := Color(0.357, 0.494, 0.267, 1.0)
const COLOR_GRASS_LOCKED_ALT := Color(0.376, 0.514, 0.282, 1.0)
const COLOR_GRASS_EDGE := Color(0.463, 0.616, 0.333, 1.0)
const COLOR_GRASS_EDGE_BORDER := Color(0.310, 0.443, 0.224, 1.0)
const COLOR_BORDER := Color(0.239, 0.161, 0.094, 0.55)
const COLOR_TILL := Color(0.337, 0.216, 0.118, 0.5)
const COLOR_BEVEL := Color(1.0, 0.925, 0.769, 0.14)
## 整片田的落地投影：两层错位叠加出柔边
const BOARD_SHADOW_NEAR := Color(0, 0, 0, 0.13)
const BOARD_SHADOW_FAR := Color(0, 0, 0, 0.06)
## 纵深：后排略微压暗（幅度很小，只影响观感，不影响点击区域）
const ROW_SHADE_BACK := 0.08

var columns: int = 6
var rows: int = 4
var _cells: Dictionary = {}  # Vector2i -> {locked: bool}
var _grid: Node = null

## cells: Vector2i -> {locked: bool}；grid 提供 cell_polygon()/board_polygon()
func render(cells: Dictionary, cols: int, rws: int, grid: Node) -> void:
	_cells = cells
	columns = maxi(cols, 1)
	rows = maxi(rws, 1)
	_grid = grid
	queue_redraw()

func _draw() -> void:
	if _grid == null or not is_instance_valid(_grid):
		return
	var board: PackedVector2Array = _grid.call("board_polygon")
	if board.size() < 3:
		return
	# 田板落地投影：先远后近，让整块田「立」在草地上
	_draw_offset_polygon(board, Vector2(0, 12), BOARD_SHADOW_FAR)
	_draw_offset_polygon(board, Vector2(0, 5), BOARD_SHADOW_NEAR)
	draw_colored_polygon(board, COLOR_GRASS_EDGE)
	_draw_closed(board, COLOR_GRASS_EDGE_BORDER, 3.0)

	for y in rows:
		for x in columns:
			_draw_tile(Vector2i(x, y))

func _draw_tile(cell: Vector2i) -> void:
	var polygon: PackedVector2Array = _grid.call("cell_polygon", cell)
	if polygon.size() < 4:
		return
	var locked := bool((_cells.get(cell, {}) as Dictionary).get("locked", false))
	var base := COLOR_GRASS_LOCKED if locked else COLOR_SOIL
	if (cell.x + cell.y) % 2 == 1:
		base = COLOR_GRASS_LOCKED_ALT if locked else COLOR_SOIL_ALT
	draw_colored_polygon(polygon, base)

	if locked:
		var hatch := Color(0, 0, 0, 0.16)
		for t in [0.42, 0.66]:
			draw_line(polygon[0].lerp(polygon[3], t), polygon[1].lerp(polygon[2], t), hatch, 3.0, true)
	else:
		for t in [0.34, 0.56, 0.78]:
			draw_line(polygon[0].lerp(polygon[3], t), polygon[1].lerp(polygon[2], t), COLOR_TILL, 4.0, true)
	# 顶边高光 + 格子描边，立体感来自明暗而不是菱形
	draw_line(polygon[0], polygon[1], COLOR_BEVEL, 2.0, true)
	_draw_closed(polygon, COLOR_BORDER, 1.5)

	# 后排轻微压暗，强化纵深
	if rows > 1:
		var alpha := ROW_SHADE_BACK * (1.0 - float(cell.y) / float(rows - 1))
		if alpha > 0.001:
			draw_colored_polygon(polygon, Color(0, 0, 0, alpha))

func _draw_offset_polygon(polygon: PackedVector2Array, offset: Vector2, color: Color) -> void:
	var moved := PackedVector2Array()
	for point in polygon:
		moved.append(point + offset)
	draw_colored_polygon(moved, color)

func _draw_closed(polygon: PackedVector2Array, color: Color, width: float) -> void:
	var closed := polygon.duplicate()
	closed.append(polygon[0])
	draw_polyline(closed, color, width, true)
