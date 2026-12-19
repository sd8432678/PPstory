class_name FarmGrid
extends Node2D
## 单点透视田板（美术 B 版）：
## - 6×4 网格（每格 128 单位，整片 768×512）经四点单应变换投影到屏幕四边形；
## - 屏幕四角按美术给的顺序「近→左→远→右」，1280×720 基准坐标；
## - 每行按自己的 ky 纵向压缩砖块，行高由投影自带，不再做整体旋转/压扁；
## - 作物不进变形层：直立精灵按砖底边中点落位，进 Actors 层按屏幕 y 升序绘制，前排盖后排；
## - 点击用逆变换把鼠标反解回网格坐标。
## plotIndex 语义不变：服务端 0 基，展示 1 基（index 0–5 为第一行 = 最远一行）。

signal plot_selected(cell: Vector2i)

const TILE_SIZE := 128.0
const COLUMNS := 6
const ROWS := 4
const GRID_SIZE := Vector2(768, 512)
## 屏幕四角（1280×720 基准，美术 B 版第二稿：整片田上移 88px 避开底部操作栏；顺序：近→左→远→右）
const CORNER_NEAR := Vector2(535, 600)
const CORNER_LEFT := Vector2(298, 425)
const CORNER_FAR := Vector2(685, 312)
const CORNER_RIGHT := Vector2(932, 376)
## 地平线与消失点：美术标定信息，相机本身保持 0°、1:1，不再旋转
const HORIZON_Y := 183.0
const VANISHING_POINT := Vector2(640, 183)
## 土边 18px（网格外扩，804×548 对应 768×512 再外扩 18）
const SOIL_MARGIN := 18.0

## 作物画布 128×160，底边中点锚点 (64,128)，向上溢 32
const CROP_SIZE := Vector2(128, 160)
const CROP_ANCHOR := Vector2(64, 128)
## 作物落位：砖底边中点 + 该偏移（美术给正式落点后改这里）
const CROP_SCREEN_OFFSET := Vector2(0, 2)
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
const CROP_FALLBACK := "wheat"
## 谷仓：纯装饰，3×2 占地、bottom_center 锚点、不可点击；升级态接口先留好，数据暂不接
const BARN_SIZE := Vector2(420, 379)
const BARN_SCALE := 0.6
const BARN_FOOTPRINT := Vector2i(3, 2)
const BARN_TEXTURES := {
	1: "res://assets/art/buildings/building_barn_01.png",
	2: "res://assets/art/buildings/building_barn_02.png",
	3: "res://assets/art/buildings/building_barn_03.png",
}

## 纵深：同一行里再给一点远近差（后排略小略暗），幅度很小，不影响点击
const ROW_SCALE_BACK := 0.94
const ROW_SCALE_FRONT := 1.0
const ROW_TINT_BACK := Color(0.84, 0.87, 0.84, 1.0)
## 落地阴影半轴（按行 ky 再压一次）
const CROP_SHADOW_RADIUS := Vector2(36, 13)
const SHADOW_STRENGTH := 0.18
const BARN_SHADOW_RADIUS := Vector2(132, 26)

## 选中与「下一块可解锁」配色
const HIGHLIGHT_FILL := Color(1, 0.92, 0.45, 0.18)
const HIGHLIGHT_LINE := Color(1, 0.92, 0.45, 0.95)
const MULTI_FILL := Color(0.62, 0.87, 0.45, 0.16)
const MULTI_LINE := Color(0.62, 0.87, 0.45, 0.9)
const NEXT_FILL := Color(1, 0.78, 0.35, 0.14)
const NEXT_LINE := Color(1, 0.78, 0.35, 1.0)
const NEXT_TEXT := Color(1, 0.87, 0.55, 1.0)

@export var columns: int = COLUMNS
@export var rows: int = ROWS

@onready var soil: FarmSoil = $Soil
@onready var shadows: Node2D = $Shadows
@onready var locked_layer: Node2D = $Locked
## 作物、木牌、栅栏等立在地面上的东西都放这一层，按脚底屏幕 y 排序做前后遮挡
@onready var actors: Node2D = $Actors
@onready var highlight: Node2D = $Highlight
@onready var selection_layer: Node2D = $Selection

var _plots: Array = []
var _by_cell: Dictionary = {}
var _selected := Vector2i(-1, -1)
var _selection: Dictionary = {}
var _anchor := Vector2i(-1, -1)
var _stage_key: String = ""
var _next_unlock := Vector2i(-1, -1)
## 分层重建用：作物与作物阴影分开关联，避免每次刷新把摆件一起清掉
var _crop_nodes: Array = []
var _crop_shadows: Array = []

## 单应矩阵（grid → screen）与其逆矩阵，行主序 3×3
var _h := PackedFloat64Array()
var _h_inv := PackedFloat64Array()
## 每行砖的屏幕宽高比例（该行底边长 / 128），作物与阴影按它等比缩放
var _row_scale: Array = []
var _board_quad := PackedVector2Array()
var _grid_quad := PackedVector2Array()
var _content := Rect2()

func _ready() -> void:
	_build_mapping()
	place_barn()
	highlight.visible = false

# ---------------------------------------------------------------- 透视映射

func _build_mapping() -> void:
	var grid_quad := [
		Vector2(0, 0),
		Vector2(GRID_SIZE.x, 0),
		Vector2(GRID_SIZE.x, GRID_SIZE.y),
		Vector2(0, GRID_SIZE.y),
	]
	# 顺序对应：网格左上（远排最左）→ 左；右上 → 远；右下 → 右；左下 → 近
	var screen_quad := [CORNER_LEFT, CORNER_FAR, CORNER_RIGHT, CORNER_NEAR]
	_h = _solve_homography(grid_quad, screen_quad)
	_h_inv = _invert3(_h)

	_grid_quad = PackedVector2Array()
	for corner in grid_quad:
		_grid_quad.append(grid_to_screen(corner))
	_board_quad = PackedVector2Array([
		grid_to_screen(Vector2(-SOIL_MARGIN, -SOIL_MARGIN)),
		grid_to_screen(Vector2(GRID_SIZE.x + SOIL_MARGIN, -SOIL_MARGIN)),
		grid_to_screen(Vector2(GRID_SIZE.x + SOIL_MARGIN, GRID_SIZE.y + SOIL_MARGIN)),
		grid_to_screen(Vector2(-SOIL_MARGIN, GRID_SIZE.y + SOIL_MARGIN)),
	])
	_content = Rect2(_board_quad[0], Vector2.ZERO)
	for point in _board_quad:
		_content = _content.expand(point)
	_build_row_scale()

## 行缩放：该行「进深边」在屏幕上的长度 / 128，作为这一行作物与阴影的等比缩放
## （砖本身的透视变形由四点多边形负责，这里只给直立图层一个行级比例）
func _build_row_scale() -> void:
	_row_scale.clear()
	for row in rows:
		var top: Vector2 = grid_to_screen(Vector2(GRID_SIZE.x * 0.5, float(row) * TILE_SIZE))
		var bottom: Vector2 = grid_to_screen(Vector2(GRID_SIZE.x * 0.5, float(row + 1) * TILE_SIZE))
		_row_scale.append(maxf(top.distance_to(bottom) / TILE_SIZE, 0.05))

func row_scale(row: int) -> float:
	if _row_scale.is_empty():
		return 1.0
	return float(_row_scale[clampi(row, 0, _row_scale.size() - 1)])

func grid_to_screen(point: Vector2) -> Vector2:
	var den := _h[6] * point.x + _h[7] * point.y + _h[8]
	if absf(den) < 1e-9:
		den = 1e-9
	return Vector2(
		(_h[0] * point.x + _h[1] * point.y + _h[2]) / den,
		(_h[3] * point.x + _h[4] * point.y + _h[5]) / den
	)

func screen_to_grid(point: Vector2) -> Vector2:
	var den := _h_inv[6] * point.x + _h_inv[7] * point.y + _h_inv[8]
	if absf(den) < 1e-9:
		den = 1e-9
	return Vector2(
		(_h_inv[0] * point.x + _h_inv[1] * point.y + _h_inv[2]) / den,
		(_h_inv[3] * point.x + _h_inv[4] * point.y + _h_inv[5]) / den
	)

## 四点对应解单应矩阵：dst = H * src（齐次坐标，h22 归一为 1）
func _solve_homography(src: Array, dst: Array) -> PackedFloat64Array:
	var mat: Array = []
	for i in 4:
		var u: float = (src[i] as Vector2).x
		var v: float = (src[i] as Vector2).y
		var x: float = (dst[i] as Vector2).x
		var y: float = (dst[i] as Vector2).y
		mat.append([u, v, 1.0, 0.0, 0.0, 0.0, -x * u, -x * v, x])
		mat.append([0.0, 0.0, 0.0, u, v, 1.0, -y * u, -y * v, y])

	for col in 8:
		var pivot := col
		for r in range(col + 1, 8):
			if absf(mat[r][col]) > absf(mat[pivot][col]):
				pivot = r
		if pivot != col:
			var tmp: Array = mat[col]
			mat[col] = mat[pivot]
			mat[pivot] = tmp
		var divisor := float(mat[col][col])
		if absf(divisor) < 1e-12:
			continue
		for c in range(col, 9):
			mat[col][c] = float(mat[col][c]) / divisor
		for r in 8:
			if r == col:
				continue
			var factor := float(mat[r][col])
			if absf(factor) < 1e-12:
				continue
			for c in range(col, 9):
				mat[r][c] = float(mat[r][c]) - factor * float(mat[col][c])

	return PackedFloat64Array([
		mat[0][8], mat[1][8], mat[2][8],
		mat[3][8], mat[4][8], mat[5][8],
		mat[6][8], mat[7][8], 1.0,
	])

func _invert3(m: PackedFloat64Array) -> PackedFloat64Array:
	var a := m[0]; var b := m[1]; var c := m[2]
	var d := m[3]; var e := m[4]; var f := m[5]
	var g := m[6]; var h := m[7]; var i := m[8]
	var det := a * (e * i - f * h) - b * (d * i - f * g) + c * (d * h - e * g)
	if absf(det) < 1e-12:
		return PackedFloat64Array([1, 0, 0, 0, 1, 0, 0, 0, 1])
	var inv := 1.0 / det
	return PackedFloat64Array([
		(e * i - f * h) * inv, (c * h - b * i) * inv, (b * f - c * e) * inv,
		(f * g - d * i) * inv, (a * i - c * g) * inv, (c * d - a * f) * inv,
		(d * h - e * g) * inv, (b * g - a * h) * inv, (a * e - b * d) * inv,
	])

# ---------------------------------------------------------------- 查询

## 单格四角（屏幕坐标）：[远左, 远右, 近右, 近左]
func cell_polygon(cell: Vector2i) -> PackedVector2Array:
	var x0 := float(cell.x) * TILE_SIZE
	var y0 := float(cell.y) * TILE_SIZE
	var x1 := x0 + TILE_SIZE
	var y1 := y0 + TILE_SIZE
	return PackedVector2Array([
		grid_to_screen(Vector2(x0, y0)),
		grid_to_screen(Vector2(x1, y0)),
		grid_to_screen(Vector2(x1, y1)),
		grid_to_screen(Vector2(x0, y1)),
	])

## 单格中心（屏幕坐标）
func cell_center(cell: Vector2i) -> Vector2:
	return grid_to_screen(Vector2((float(cell.x) + 0.5) * TILE_SIZE, (float(cell.y) + 0.5) * TILE_SIZE))

## 单格底边中点（作物/摆件落位用）
func cell_bottom_center(cell: Vector2i) -> Vector2:
	var polygon := cell_polygon(cell)
	return (polygon[2] + polygon[3]) * 0.5

## 单格投影后的包围盒（标签排版用）
func cell_bounds(cell: Vector2i) -> Rect2:
	var polygon := cell_polygon(cell)
	var rect := Rect2(polygon[0], Vector2.ZERO)
	for point in polygon:
		rect = rect.expand(point)
	return rect

func board_polygon() -> PackedVector2Array:
	return _board_quad.duplicate()

func board_corners() -> PackedVector2Array:
	return _grid_quad.duplicate()

## 整片田的屏幕包围盒（谷仓摆放、调试用）
func content_rect() -> Rect2:
	return _content

## 四角实测值（透视标定核对用）
func measured_corners() -> Dictionary:
	return {
		"near": grid_to_screen(Vector2(0, GRID_SIZE.y)),
		"left": grid_to_screen(Vector2(0, 0)),
		"far": grid_to_screen(Vector2(GRID_SIZE.x, 0)),
		"right": grid_to_screen(Vector2(GRID_SIZE.x, GRID_SIZE.y)),
		"row_steps": row_screen_steps(),
		"row_scale": _row_scale.duplicate(),
	}

## 每行上下边界的屏幕 y（沿中轴线），用于和美术给的 104/98/93/89 对账
func row_screen_steps() -> Array:
	var boundaries: Array = []
	for row in rows + 1:
		boundaries.append(grid_to_screen(Vector2(GRID_SIZE.x * 0.5, float(row) * TILE_SIZE)).y)
	return boundaries

# ---------------------------------------------------------------- 渲染

## 用 Protocol.farm() 的结果渲染（整块替换，避免重复刷新叠加）
func render_farm(farm: Dictionary) -> void:
	columns = maxi(int(farm.get("width", columns)), 1)
	rows = maxi(int(farm.get("height", rows)), 1)
	_build_row_scale()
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

## 每秒调用：生长阶段变化时只重建作物层
func refresh_crops() -> void:
	var key := _crop_signature()
	if key == _stage_key:
		return
	_stage_key = key
	_rebuild_crops()

func _clear_children(node: Node) -> void:
	for child in node.get_children():
		node.remove_child(child)
		child.queue_free()

## 只清掉指定节点（作物/影子/摆件分层管理，重建作物时不动摆件）
func _clear_nodes(nodes: Array) -> void:
	for node_any in nodes:
		if not is_instance_valid(node_any):
			continue
		var node: Node = node_any
		if node.get_parent() != null:
			node.get_parent().remove_child(node)
		node.queue_free()
	nodes.clear()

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

## 升级态接口：目前只放 Lv1，服务端有谷仓等级后再调用
func set_barn_level(level: int) -> void:
	var clamped := clampi(level, 1, BARN_TEXTURES.size())
	var path := str(BARN_TEXTURES[clamped])
	if ResourceLoader.exists(path):
		var tex := load(path)
		if tex != null:
			$Barn.texture = tex
	place_barn()

## 谷仓：贴在整片田右侧，屏幕坐标换算走画布变换（点不到，纯装饰）
func place_barn() -> void:
	var barn := get_node_or_null("Barn") as Sprite2D
	if barn == null or barn.texture == null or _h.is_empty():
		return
	var rect := content_rect()
	var xf := get_viewport().get_canvas_transform()
	var zoom := xf.get_scale()
	var screen_rect := Rect2(xf * rect.position, rect.size * zoom)
	var target := Vector2(screen_rect.end.x + 20.0, maxf(screen_rect.position.y, 128.0))
	var max_x := 1272.0 - BARN_SIZE.x * BARN_SCALE * zoom.x
	target.x = minf(target.x, max_x)
	barn.global_position = xf.affine_inverse() * target
	# 建筑落地阴影：贴谷仓底部中点
	var barn_shadow := get_node_or_null("BarnShadow") as FarmShadow
	if barn_shadow != null:
		barn_shadow.global_position = barn.global_position + Vector2(
			BARN_SIZE.x * BARN_SCALE * 0.5,
			BARN_SIZE.y * BARN_SCALE - 4.0
		)
		barn_shadow.configure(BARN_SHADOW_RADIUS, SHADOW_STRENGTH)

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
		primary.configure_polygon(cell_polygon(_selected), HIGHLIGHT_FILL, HIGHLIGHT_LINE, 4)
	highlight.position = Vector2.ZERO
	highlight.visible = true
	for cell_any in _selection.keys():
		var cell: Vector2i = cell_any
		if cell == _selected:
			continue
		_add_polygon_marker(selection_layer, cell, MULTI_FILL, MULTI_LINE, 4)

func _add_polygon_marker(parent: Node2D, cell: Vector2i, fill: Color, line: Color, width: int) -> void:
	var marker := FarmHighlight.new()
	marker.configure_polygon(cell_polygon(cell), fill, line, width)
	parent.add_child(marker)

# ---------------------------------------------------------------- 渲染细节

func _rebuild_tiles() -> void:
	var cells: Dictionary = {}
	for y in rows:
		for x in columns:
			var cell := Vector2i(x, y)
			var plot := get_plot(cell)
			var locked := not plot.is_empty() and not bool(plot.get("unlocked", true))
			cells[cell] = {"locked": locked}
	soil.render(cells, columns, rows, self)

func _rebuild_locked() -> void:
	_clear_children(locked_layer)
	_next_unlock = next_locked_cell()
	for cell_any in _by_cell.keys():
		var cell: Vector2i = cell_any
		if bool(_by_cell[cell].get("unlocked", true)):
			continue
		_add_locked_marker(cell, cell == _next_unlock)

## 作物：直立图层，按砖底边中点 + 偏移落位，按屏幕 y 排序（前排盖后排）
func _rebuild_crops() -> void:
	_clear_nodes(_crop_nodes)
	_clear_nodes(_crop_shadows)
	for cell_any in _by_cell.keys():
		var cell: Vector2i = cell_any
		var plot: Dictionary = _by_cell[cell]
		if not bool(plot.get("unlocked", true)):
			continue
		if _display_state(plot) == "empty":
			continue
		var stage := _stage_of(plot)
		var frames: Array = CROP_STAGES.get(str(plot.get("crop_id", "")), CROP_STAGES[CROP_FALLBACK])
		var depth := _row_depth(cell.y)
		var sprite := Sprite2D.new()
		sprite.texture = frames[clampi(stage - 1, 0, CROP_STAGE_COUNT - 1)]
		sprite.centered = false
		# 底边中点锚点：offset 让贴图底边落在 sprite.position
		sprite.offset = Vector2(-CROP_SIZE.x * 0.5, -CROP_SIZE.y)
		var feet := cell_bottom_center(cell) + CROP_SCREEN_OFFSET
		sprite.position = feet
		# 作物不进变形层，但按该行 ky 与远近深浅等比缩放，贴合格子大小
		var factor := float(depth["row_scale"]) * float(depth["scale"])
		sprite.scale = Vector2(factor, factor)
		sprite.self_modulate = depth["tint"]
		actors.add_child(sprite)
		_crop_nodes.append(sprite)
		_crop_shadows.append(_add_shadow(feet, CROP_SHADOW_RADIUS * float(depth["row_scale"])))

## 行纵深：第 0 行（最远）最小最暗，最后一行满尺寸原色；ky 来自透视投影
func _row_depth(row: int) -> Dictionary:
	var span := maxi(rows - 1, 1)
	var t := clampf(float(row) / float(span), 0.0, 1.0)
	var scale_factor := lerpf(ROW_SCALE_BACK, ROW_SCALE_FRONT, t)
	return {
		"scale": scale_factor,
		"row_scale": row_scale(row),
		"tint": ROW_TINT_BACK.lerp(Color.WHITE, t),
	}

## 落地阴影：放在田板 Shadows 层，位置取物体脚底
func _add_shadow(feet: Vector2, radius: Vector2) -> FarmShadow:
	var shadow := FarmShadow.new()
	shadow.position = feet + Vector2(0, 2)
	shadows.add_child(shadow)
	shadow.configure(radius, SHADOW_STRENGTH)
	return shadow

## 木牌/栅栏/前景草带等摆件入口：贴图按底边中点落在屏幕坐标，自动带阴影并进 y 排序层
func add_prop(texture: Texture2D, feet_screen: Vector2, scale_factor: float = 1.0, shadow_radius: Vector2 = Vector2(30, 10)) -> Sprite2D:
	var sprite := Sprite2D.new()
	sprite.texture = texture
	sprite.centered = false
	sprite.offset = Vector2(-texture.get_width() * 0.5, -texture.get_height())
	sprite.position = feet_screen
	sprite.scale = Vector2(scale_factor, scale_factor)
	actors.add_child(sprite)
	_add_shadow(feet_screen, shadow_radius * scale_factor)
	return sprite

## 锁定地块：整格压暗 + “锁”字；下一块可解锁额外描金边并显示等级/价格
func _add_locked_marker(cell: Vector2i, is_next: bool) -> void:
	var marker := FarmHighlight.new()
	marker.configure_polygon(cell_polygon(cell), Color(0.03, 0.06, 0.04, 0.12 if is_next else 0.42), Color(0, 0, 0, 0), 0)
	locked_layer.add_child(marker)

	var bounds := cell_bounds(cell)
	if is_next:
		_add_polygon_marker(locked_layer, cell, NEXT_FILL, NEXT_LINE, 4)
		var title := Label.new()
		title.text = "下一块"
		title.position = bounds.position + Vector2(0, bounds.size.y * 0.08)
		title.size = Vector2(bounds.size.x, 18)
		title.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
		title.add_theme_font_size_override("font_size", 11)
		title.add_theme_color_override("font_color", NEXT_TEXT)
		title.add_theme_color_override("font_outline_color", Color(0.243137, 0.188235, 0.12549, 1))
		title.add_theme_constant_override("outline_size", 2)
		locked_layer.add_child(title)

	var label := Label.new()
	label.text = "锁"
	label.position = bounds.position + Vector2(0, bounds.size.y * 0.34)
	label.size = Vector2(bounds.size.x, 32)
	label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	label.add_theme_font_size_override("font_size", 20 if is_next else 17)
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
		info.position = bounds.position + Vector2(0, bounds.size.y * 0.68)
		info.size = Vector2(bounds.size.x, 22)
		info.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
		info.vertical_alignment = VERTICAL_ALIGNMENT_CENTER
		info.add_theme_font_size_override("font_size", 11)
		info.add_theme_color_override("font_color", Color(1, 0.964706, 0.878431, 1))
		info.add_theme_color_override("font_outline_color", Color(0.243137, 0.188235, 0.12549, 1))
		info.add_theme_constant_override("outline_size", 1)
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

func _display_state(plot: Dictionary) -> String:
	var state := str(plot.get("state", "empty"))
	if state == "growing":
		var ripe_at := int(plot.get("ripe_at", 0))
		if ripe_at > 0 and Net.server_now_ms() >= ripe_at:
			return "ripe"
	return state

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

	# 用逆单应把鼠标反解回网格坐标，再按 128 取整
	var grid_pos := screen_to_grid(get_global_mouse_position())
	if grid_pos.x < 0.0 or grid_pos.y < 0.0:
		return
	var cell := Vector2i(floori(grid_pos.x / TILE_SIZE), floori(grid_pos.y / TILE_SIZE))
	if cell.x >= columns or cell.y >= rows:
		return
	if not _by_cell.has(cell):
		return

	var additive := mouse_event.ctrl_pressed or Input.is_key_pressed(KEY_CTRL)
	select_cell(cell, additive, mouse_event.shift_pressed)
	get_viewport().set_input_as_handled()
