class_name FarmSoil
extends Node2D
## 斜铺矩形田板占位底图：
##   x = origin.x + col * stepX + row * shiftX
##   y = origin.y + row * stepY
## 6 列 × 4 行共 24 格，行横向排列、每行整体向右错开，形成一个斜铺的平行四边形。
## 单块尺寸 / stepX / stepY / shiftX / 锚点均为占位参数，等美术给正式值后只改这里；
## 格子是圆角方砖，整片田外再画一圈草地边缘。

## 美术参数占位（正式值到位后直接替换以下常量）
const TILE_WIDTH := 104.0
const TILE_HEIGHT := 96.0
const STEP_X := 112.0      # 同一行相邻格水平间距
const STEP_Y := 100.0      # 相邻行垂直间距
const SHIFT_X := 34.0      # 每行整体向右错开的距离
const ORIGIN := Vector2(40, 24)
const GRASS_MARGIN := 16.0

const COLOR_SOIL := Color(0.478, 0.337, 0.208, 1.0)
const COLOR_SOIL_ALT := Color(0.502, 0.357, 0.224, 1.0)
const COLOR_GRASS_LOCKED := Color(0.357, 0.494, 0.267, 1.0)
const COLOR_GRASS_LOCKED_ALT := Color(0.376, 0.514, 0.282, 1.0)
const COLOR_GRASS_EDGE := Color(0.463, 0.616, 0.333, 1.0)
const COLOR_GRASS_EDGE_BORDER := Color(0.310, 0.443, 0.224, 1.0)
const COLOR_BORDER := Color(0.239, 0.161, 0.094, 1.0)
const COLOR_TILL := Color(0.337, 0.216, 0.118, 0.5)
const COLOR_BEVEL := Color(1.0, 0.925, 0.769, 0.14)

var columns: int = 6
var rows: int = 4
var _cells: Dictionary = {}  # Vector2i -> {locked: bool}
var _styles: Dictionary = {} # 预建 StyleBoxFlat，避免每帧新建

func _ready() -> void:
	_build_styles()

func _build_styles() -> void:
	_styles = {}
	var defs := {
		"soil": COLOR_SOIL,
		"soil_alt": COLOR_SOIL_ALT,
		"locked": COLOR_GRASS_LOCKED,
		"locked_alt": COLOR_GRASS_LOCKED_ALT,
	}
	for key in defs.keys():
		var style := StyleBoxFlat.new()
		style.bg_color = defs[key]
		style.border_color = COLOR_BORDER
		style.set_border_width_all(2)
		style.set_corner_radius_all(10)
		style.corner_detail = 6
		style.anti_aliasing = true
		_styles[key] = style
	var shadow := StyleBoxFlat.new()
	shadow.bg_color = Color(0, 0, 0, 0.24)
	shadow.set_corner_radius_all(10)
	shadow.corner_detail = 6
	shadow.anti_aliasing = true
	_styles["shadow"] = shadow

## cells: Vector2i -> {locked: bool}
func render(cells: Dictionary, cols: int, rws: int) -> void:
	_cells = cells
	columns = maxi(cols, 1)
	rows = maxi(rws, 1)
	queue_redraw()

func _draw() -> void:
	if _styles.is_empty():
		_build_styles()
	_draw_grass_edge()
	for y in rows:
		for x in columns:
			var rect := cell_rect(Vector2i(x, y))
			var locked := bool((_cells.get(Vector2i(x, y), {}) as Dictionary).get("locked", false))
			var key := ("locked" if locked else "soil") + ("_alt" if (x + y) % 2 == 1 else "")
			# 投影 + 圆角方砖
			draw_style_box(_styles["shadow"], Rect2(rect.position + Vector2(0, 4), rect.size))
			draw_style_box(_styles[key], rect)
			if locked:
				var line_color := Color(0, 0, 0, 0.16)
				draw_line(rect.position + Vector2(10, 34), rect.position + Vector2(rect.size.x - 10, 26), line_color, 3.0)
				draw_line(rect.position + Vector2(10, 62), rect.position + Vector2(rect.size.x - 10, 54), line_color, 3.0)
			else:
				# 耕地犁沟：随行倾斜保持一致
				for i in 3:
					var ly := rect.position.y + 30.0 + float(i) * 20.0
					draw_line(
						Vector2(rect.position.x + 14.0, ly),
						Vector2(rect.end.x - 14.0, ly - 7.0),
						COLOR_TILL, 3.0
					)
			# 上缘提亮
			draw_line(
				Vector2(rect.position.x + 12.0, rect.position.y + 3.0),
				Vector2(rect.end.x - 12.0, rect.position.y + 3.0),
				COLOR_BEVEL, 2.0
			)

## 整片田外围草地边缘（平行四边形）
func _draw_grass_edge() -> void:
	if columns <= 0 or rows <= 0:
		return
	var m := GRASS_MARGIN
	var top_left := ORIGIN + Vector2(-m, -m)
	var top_right := ORIGIN + Vector2(float(columns - 1) * STEP_X + TILE_WIDTH + m, -m)
	var bottom_right := ORIGIN + Vector2(float(columns - 1) * STEP_X + TILE_WIDTH + m + float(rows - 1) * SHIFT_X, float(rows - 1) * STEP_Y + TILE_HEIGHT + m)
	var bottom_left := ORIGIN + Vector2(float(rows - 1) * SHIFT_X - m, float(rows - 1) * STEP_Y + TILE_HEIGHT + m)
	var points := PackedVector2Array([top_left, top_right, bottom_right, bottom_left])
	draw_colored_polygon(points, COLOR_GRASS_EDGE)
	var outline := points.duplicate()
	outline.append(top_left)
	draw_polyline(outline, COLOR_GRASS_EDGE_BORDER, 4.0)

## 单格左上角坐标（与 FarmGrid 的坐标公式保持一致）
func cell_rect(cell: Vector2i) -> Rect2:
	var origin := ORIGIN + Vector2(float(cell.x) * STEP_X + float(cell.y) * SHIFT_X, float(cell.y) * STEP_Y)
	return Rect2(origin, Vector2(TILE_WIDTH, TILE_HEIGHT))
