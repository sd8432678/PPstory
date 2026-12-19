class_name FarmSoil
extends Node2D
## 正矩形农田底图（占位）：6 列 × 4 行、单块 128×128、整片 768×512。
## 美术的四态地块贴图未到之前，用纯色 + 阴影/描边表现立体感；
## 贴图到位后只需把 _draw 的 fill 换成 texture 绘制，布局与交互不用改。

const TILE_SIZE := 128.0

## 占位配色（贴图到位后可整体替换）
const COLOR_SOIL := Color(0.451, 0.302, 0.184, 1.0)
const COLOR_SOIL_ALT := Color(0.478, 0.325, 0.204, 1.0)
const COLOR_GRASS_LOCKED := Color(0.286, 0.404, 0.216, 1.0)
const COLOR_GRASS_LOCKED_ALT := Color(0.306, 0.424, 0.231, 1.0)
const COLOR_BORDER := Color(0.196, 0.129, 0.071, 1.0)
const COLOR_TILL := Color(0.286, 0.176, 0.094, 0.55)
const COLOR_BEVEL := Color(1.0, 0.925, 0.769, 0.16)

var columns: int = 6
var rows: int = 4
var _cells: Dictionary = {}  # Vector2i -> {locked: bool}

## cells: Vector2i -> {locked: bool}
func render(cells: Dictionary, cols: int, rws: int) -> void:
	_cells = cells
	columns = maxi(cols, 1)
	rows = maxi(rws, 1)
	queue_redraw()

func _draw() -> void:
	for y in rows:
		for x in columns:
			var rect := Rect2(Vector2(x, y) * TILE_SIZE, Vector2(TILE_SIZE, TILE_SIZE))
			var locked := bool((_cells.get(Vector2i(x, y), {}) as Dictionary).get("locked", false))
			var base := COLOR_GRASS_LOCKED if locked else COLOR_SOIL
			if (x + y) % 2 == 0:
				base = COLOR_GRASS_LOCKED_ALT if locked else COLOR_SOIL_ALT
			# 投影：整格向下偏移 5px，形成层次
			draw_rect(Rect2(rect.position + Vector2(0, 5), rect.size), Color(0, 0, 0, 0.24))
			draw_rect(rect, base)
			if locked:
				# 锁定地块：几条斜纹弱化，提示不可操作
				var line_color := Color(0, 0, 0, 0.14)
				draw_line(rect.position + Vector2(0, 44), rect.position + Vector2(44, 0), line_color, 3.0)
				draw_line(rect.position + Vector2(0, 96), rect.position + Vector2(96, 0), line_color, 3.0)
				draw_line(rect.position + Vector2(32, 128), rect.position + Vector2(128, 32), line_color, 3.0)
				draw_line(rect.position + Vector2(84, 128), rect.position + Vector2(128, 84), line_color, 3.0)
			else:
				# 耕地纹理：三条横向犁沟
				for i in 3:
					var ly := rect.position.y + 34.0 + float(i) * 26.0
					draw_line(Vector2(rect.position.x + 16.0, ly), Vector2(rect.end.x - 16.0, ly), COLOR_TILL, 4.0)
			# 立体边缘：上/左提亮，下/右压暗
			draw_line(rect.position + Vector2(2, 2), rect.position + Vector2(rect.size.x - 2, 2), COLOR_BEVEL, 2.0)
			draw_line(rect.position + Vector2(2, 2), rect.position + Vector2(2, rect.size.y - 2), COLOR_BEVEL, 2.0)
			draw_line(rect.position + Vector2(2, rect.size.y - 2), rect.position + Vector2(rect.size.x - 2, rect.size.y - 2), Color(0, 0, 0, 0.22), 2.0)
			draw_line(rect.position + Vector2(rect.size.x - 2, 2), rect.position + Vector2(rect.size.x - 2, rect.size.y - 2), Color(0, 0, 0, 0.22), 2.0)
			draw_rect(rect, COLOR_BORDER, false, 2.0)
	# 整片农田外框：强调 768×512 的正矩形边界
	var outer := Rect2(Vector2.ZERO, Vector2(columns, rows) * TILE_SIZE)
	draw_rect(outer.grow(2.0), Color(0, 0, 0, 0.28), false, 4.0)
	draw_rect(outer, COLOR_BORDER, false, 3.0)
