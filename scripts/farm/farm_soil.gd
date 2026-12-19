class_name FarmSoil
extends Node2D
## 斜铺矩形田板占位底图（美术参数见 farm_rect_spec.md）：
## 单块 128×128、列/行步进均 128；24 块在同一个父节点里，父节点 rotation = -11°，
## 子节点用未旋转的局部坐标按 128 步进摆，避免逐块叠加屏幕坐标产生累计误差。
## 田板含 18px 土边：804×548（6×128 + 36，4×128 + 36）。
## 美术四态贴图未到前用圆角纯色方砖 + 阴影/描边占位，图到了直接替换绘制。

const TILE_SIZE := 128.0
const SOIL_MARGIN := 18.0
const COLUMNS := 6
const ROWS := 4
const SOIL_SIZE := Vector2(804, 548)

const COLOR_SOIL := Color(0.478, 0.337, 0.208, 1.0)
const COLOR_SOIL_ALT := Color(0.502, 0.357, 0.224, 1.0)
const COLOR_GRASS_LOCKED := Color(0.357, 0.494, 0.267, 1.0)
const COLOR_GRASS_LOCKED_ALT := Color(0.376, 0.514, 0.282, 1.0)
const COLOR_GRASS_EDGE := Color(0.463, 0.616, 0.333, 1.0)
const COLOR_GRASS_EDGE_BORDER := Color(0.310, 0.443, 0.224, 1.0)
const COLOR_BORDER := Color(0.239, 0.161, 0.094, 1.0)
const COLOR_TILL := Color(0.337, 0.216, 0.118, 0.5)
const COLOR_BEVEL := Color(1.0, 0.925, 0.769, 0.14)
## 整片田的落地投影：两层叠加出柔边，让田板看起来「立」在草地上
const BOARD_SHADOW_NEAR := Color(0, 0, 0, 0.13)
const BOARD_SHADOW_FAR := Color(0, 0, 0, 0.06)
## 纵深：后排略微压暗（幅度很小，只影响观感，不影响点击区域）
const ROW_SHADE_BACK := 0.08

var columns: int = COLUMNS
var rows: int = ROWS
var _cells: Dictionary = {}  # Vector2i -> {locked: bool}
var _styles: Dictionary = {}
var _row_shade: Array = []   # 每行一层压暗样式，随行数重建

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
		style.set_corner_radius_all(12)
		style.corner_detail = 6
		style.anti_aliasing = true
		_styles[key] = style
	var shadow := StyleBoxFlat.new()
	shadow.bg_color = Color(0, 0, 0, 0.24)
	shadow.set_corner_radius_all(12)
	shadow.corner_detail = 6
	shadow.anti_aliasing = true
	_styles["shadow"] = shadow
	var edge := StyleBoxFlat.new()
	edge.bg_color = COLOR_GRASS_EDGE
	edge.border_color = COLOR_GRASS_EDGE_BORDER
	edge.set_border_width_all(3)
	edge.set_corner_radius_all(16)
	edge.corner_detail = 8
	edge.anti_aliasing = true
	_styles["edge"] = edge
	for def in [["board_far", BOARD_SHADOW_FAR], ["board_near", BOARD_SHADOW_NEAR]]:
		var board := StyleBoxFlat.new()
		board.bg_color = def[1]
		board.set_corner_radius_all(24)
		board.corner_detail = 8
		board.anti_aliasing = true
		_styles[def[0]] = board

## 行压暗样式随行数重建：第 0 行（后排）最暗，最后一行不压
func _build_row_shade() -> void:
	_row_shade.clear()
	var span := maxi(rows - 1, 1)
	for y in rows:
		var alpha := ROW_SHADE_BACK * (1.0 - float(y) / float(span))
		var style := StyleBoxFlat.new()
		style.bg_color = Color(0, 0, 0, alpha)
		style.set_corner_radius_all(12)
		style.corner_detail = 6
		style.anti_aliasing = true
		_row_shade.append(style)

## cells: Vector2i -> {locked: bool}
func render(cells: Dictionary, cols: int, rws: int) -> void:
	_cells = cells
	columns = maxi(cols, 1)
	rows = maxi(rws, 1)
	_build_row_shade()
	queue_redraw()

func _draw() -> void:
	if _styles.is_empty():
		_build_styles()
	if _row_shade.size() != rows:
		_build_row_shade()
	# 田板落地投影：先远后近，外大内深，投影随田板一起旋转
	draw_style_box(_styles["board_far"], Rect2(Vector2(-10, 22), SOIL_SIZE + Vector2(20, 24)))
	draw_style_box(_styles["board_near"], Rect2(Vector2(-4, 10), SOIL_SIZE + Vector2(8, 14)))
	# 18px 土边 / 草地边缘（804×548，随父节点一起旋转）
	draw_style_box(_styles["edge"], Rect2(Vector2.ZERO, SOIL_SIZE))
	for y in rows:
		for x in columns:
			var rect := cell_rect(Vector2i(x, y))
			var locked := bool((_cells.get(Vector2i(x, y), {}) as Dictionary).get("locked", false))
			var key := ("locked" if locked else "soil") + ("_alt" if (x + y) % 2 == 1 else "")
			draw_style_box(_styles["shadow"], Rect2(rect.position + Vector2(0, 5), rect.size))
			draw_style_box(_styles[key], rect)
			if locked:
				var line_color := Color(0, 0, 0, 0.16)
				draw_line(rect.position + Vector2(14, 44), rect.position + Vector2(rect.size.x - 14, 36), line_color, 3.0)
				draw_line(rect.position + Vector2(14, 78), rect.position + Vector2(rect.size.x - 14, 70), line_color, 3.0)
			else:
				for i in 3:
					var ly := rect.position.y + 41.0 + float(i) * 25.0
					draw_line(
						Vector2(rect.position.x + 18.0, ly),
						Vector2(rect.end.x - 18.0, ly - 8.0),
						COLOR_TILL, 4.0
					)
			draw_line(
				Vector2(rect.position.x + 14.0, rect.position.y + 3.0),
				Vector2(rect.end.x - 14.0, rect.position.y + 3.0),
				COLOR_BEVEL, 2.0
			)
			# 后排轻微压暗，强化纵深（贴合圆角，不影响点击判定）
			if y < _row_shade.size():
				draw_style_box(_row_shade[y], rect)

## 单格左上角坐标：未旋转的局部坐标，18px 土边 + 128 步进
func cell_rect(cell: Vector2i) -> Rect2:
	return Rect2(Vector2(SOIL_MARGIN + float(cell.x) * TILE_SIZE, SOIL_MARGIN + float(cell.y) * TILE_SIZE), Vector2(TILE_SIZE, TILE_SIZE))
