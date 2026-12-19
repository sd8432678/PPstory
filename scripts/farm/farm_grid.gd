class_name FarmGrid
extends Node2D
## 单点透视田板（美术 B 版烘焙切图）：
## - 布局/缩放全部读 assets/art/farm_rect/farm_b_manifest.json：四角、单应、每块砖的
##   place_anchor/place_size/crop_anchor/crop_scale、道具落点、砂埂底板；
## - 砖是 2× 烘焙图，按 place_size_1x 以 0.5 缩放贴到 place_anchor，不再做运行时变形；
## - 作物不进变形层：直立精灵按 manifest 的逐砖 crop_anchor（底心）落位、crop_scale 缩放，
##   放 Actors 层按屏幕 y 排序，前排盖后排；
## - 点击用单应逆变换把鼠标反解回网格坐标。
## plotIndex 语义不变：服务端 0 基，展示 1 基（index 0–5 为第一行 = 最远一行）。

signal plot_selected(cell: Vector2i)

const MANIFEST_PATH := "res://assets/art/farm_rect/persp2/farm_persp2_manifest.json"
## persp2 资产根：tiles/、field/、props/、bg/ 都在这一层
const ART_ROOT := "res://assets/art/farm_rect/persp2/"
const TILE_SIZE := 128.0
const COLUMNS := 6
const ROWS := 4
const GRID_SIZE := Vector2(768, 512)
## 兜底四角（manifest 缺失时用；顺序：近→左→远→右，1280×720 基准）
const CORNER_NEAR := Vector2(535, 600)
const CORNER_LEFT := Vector2(298, 425)
const CORNER_FAR := Vector2(685, 312)
const CORNER_RIGHT := Vector2(932, 376)
## 2× 烘焙图按 place_size_1x 贴，缩放固定 0.5
const ART_SCALE := 0.5

## 作物画布 128×160，底边中点锚点 (64,128)，向上溢 32
const CROP_SIZE := Vector2(128, 160)
const CROP_ANCHOR := Vector2(64, 128)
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
## B 版取景下谷仓固定落在右下角草地，前景草带会盖住底部，避免压住背景小屋
const BARN_TOPLEFT := Vector2(994, 388)
const BARN_FOOTPRINT := Vector2i(3, 2)
const BARN_TEXTURES := {
	1: "res://assets/art/buildings/building_barn_01.png",
	2: "res://assets/art/buildings/building_barn_02.png",
	3: "res://assets/art/buildings/building_barn_03.png",
}

## 落地阴影半轴（按该砖 crop_scale 再压）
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
## 生长事件：浇水=蓝、除虫=橙；服务端判定，客户端只展示状态与剩余窗口
const EVENT_WATER_COLOR := Color(0.267, 0.569, 0.945, 1.0)
const EVENT_PEST_COLOR := Color(0.898, 0.404, 0.184, 1.0)

@export var columns: int = COLUMNS
@export var rows: int = ROWS

@onready var slab: Sprite2D = $Slab
@onready var fence_layer: Node2D = $Fence
@onready var tile_layer: Node2D = $Tiles
@onready var shadows: Node2D = $Shadows
@onready var locked_layer: Node2D = $Locked
## 作物、木牌等立在地面上的东西都放这一层，按脚底屏幕 y 排序做前后遮挡
@onready var actors: Node2D = $Actors
@onready var highlight: Node2D = $Highlight
@onready var selection_layer: Node2D = $Selection
## 生长事件标记（水滴/虫）画在最上层，不被作物挡住
@onready var events_layer: Node2D = $Events
## 前景草带盖在作物之上
@onready var fg_layer: Node2D = $FG

var _plots: Array = []
var _by_cell: Dictionary = {}
var _selected := Vector2i(-1, -1)
var _selection: Dictionary = {}
var _anchor := Vector2i(-1, -1)
var _stage_key: String = ""
var _next_unlock := Vector2i(-1, -1)
var _crop_nodes: Array = []
var _crop_shadows: Array = []
var _sign_nodes: Array = []
## 事件标记：{label, expires_at, kind}；每秒只更新文案，不重建节点
var _event_nodes: Array = []
var _event_marks: Array = []
## 只有自己农场显示解锁木牌与「下一块」引导；邻居视角不能解锁
var show_unlock_signs: bool = true

## manifest 解析结果
var _manifest: Dictionary = {}
var _tile_info: Dictionary = {}      # Vector2i -> {anchor, size, crop_anchor, crop_scale, sprite}
var _texture_cache: Dictionary = {}  # res 路径 -> Texture2D
var _tile_sprites: Dictionary = {}   # Vector2i -> Sprite2D
var _board_quad := PackedVector2Array()
var _grid_quad := PackedVector2Array()
var _content := Rect2()

## 单应矩阵（grid → screen）与逆矩阵，行主序 3×3
var _h := PackedFloat64Array()
var _h_inv := PackedFloat64Array()

func _ready() -> void:
	_load_manifest()
	_build_mapping()
	_build_static_art()
	highlight.visible = false
	place_barn()

# ---------------------------------------------------------------- manifest

func _load_manifest() -> void:
	if not ResourceLoader.exists(MANIFEST_PATH):
		push_warning("farm_b_manifest.json 缺失，退化到占位布局")
		return
	var file := FileAccess.open(MANIFEST_PATH, FileAccess.READ)
	if file == null:
		return
	var parsed: Variant = JSON.parse_string(file.get_as_text())
	file.close()
	if typeof(parsed) != TYPE_DICTIONARY:
		return
	_manifest = parsed
	_content = Rect2()
	for tile_any in _manifest.get("tiles", []):
		if typeof(tile_any) != TYPE_DICTIONARY:
			continue
		var tile: Dictionary = tile_any
		# persp2：内容区按逐砖 bbox 求并集（manifest 的 field_bbox 只覆盖远排，不能直接用）
		var bbox: Array = tile.get("bbox", [])
		if bbox.size() >= 4:
			var rect := Rect2(
				Vector2(float(bbox[0]), float(bbox[1])),
				Vector2(float(bbox[2]) - float(bbox[0]), float(bbox[3]) - float(bbox[1]))
			)
			_content = rect if _content.size.x <= 0.0 else _content.merge(rect)
		# manifest 的 r=0 是最靠近镜头的一排；内部网格 row 0 是最远一排（plotIndex 1–6），此处一次换算
		var cell := Vector2i(int(tile.get("c", 0)), ROWS - 1 - int(tile.get("r", 0)))
		# persp2：place_pos_1x 是砖图左上角落点（旧版是 anchor），size_1x 固定按 0.5 贴
		var place: Array = tile.get("place_pos_1x", tile.get("place_anchor_1x", [0, 0]))
		var size: Array = tile.get("place_size_1x", [128, 128])
		var crop: Array = tile.get("crop_anchor_1x", [0, 0])
		var quad := PackedVector2Array()
		for point_any in tile.get("quad", []):
			if typeof(point_any) == TYPE_ARRAY and (point_any as Array).size() >= 2:
				quad.append(Vector2(float(point_any[0]), float(point_any[1])))
		_tile_info[cell] = {
			"pos": Vector2(float(place[0]), float(place[1])),
			"size": Vector2(float(size[0]), float(size[1])),
			"crop_anchor": Vector2(float(crop[0]), float(crop[1])),
			"crop_scale": float(tile.get("crop_scale", 1.0)),
			"sprite": str(tile.get("sprite", "")),
			"quad": quad,
		}

## 田四角：persp2 manifest 用 near_left/near_right/far_left/far_right，同时兼容旧键
func _field_corners() -> Dictionary:
	var corners: Dictionary = _manifest.get("field_corners", {})
	if corners.is_empty():
		return {
			"near_left": CORNER_LEFT, "near_right": CORNER_NEAR,
			"far_left": CORNER_FAR, "far_right": CORNER_RIGHT,
			"near": CORNER_NEAR, "left": CORNER_LEFT, "far": CORNER_FAR, "right": CORNER_RIGHT,
		}
	var out := {}
	for key in ["near_left", "near_right", "far_left", "far_right"]:
		var value: Array = corners.get(key, [])
		if value.size() >= 2:
			out[key] = Vector2(float(value[0]), float(value[1]))
	# 旧字段兜底（近/左/远/右）
	if not out.has("near_left") and corners.has("left"):
		out["near_left"] = Vector2(corners["left"][0], corners["left"][1])
	if not out.has("near_right") and corners.has("right"):
		out["near_right"] = Vector2(corners["right"][0], corners["right"][1])
	if not out.has("far_left") and corners.has("far"):
		out["far_left"] = Vector2(corners["far"][0], corners["far"][1])
	if not out.has("far_right") and corners.has("far"):
		out["far_right"] = Vector2(corners["far"][0], corners["far"][1])
	out["near"] = (out["near_left"] + out["near_right"]) * 0.5 if out.has("near_left") and out.has("near_right") else Vector2.ZERO
	out["far"] = (out["far_left"] + out["far_right"]) * 0.5 if out.has("far_left") and out.has("far_right") else Vector2.ZERO
	out["left"] = out.get("near_left", Vector2.ZERO)
	out["right"] = out.get("near_right", Vector2.ZERO)
	return out

func _texture(path: String) -> Texture2D:
	if path == "":
		return null
	if _texture_cache.has(path):
		return _texture_cache[path]
	var full := path if path.begins_with("res://") else ART_ROOT + path
	if not ResourceLoader.exists(full):
		return null
	var tex: Texture2D = load(full)
	_texture_cache[path] = tex
	return tex

# ---------------------------------------------------------------- 透视映射

func _build_mapping() -> void:
	var corners := _field_corners()
	var grid_quad := [
		Vector2(0, 0),
		Vector2(GRID_SIZE.x, 0),
		Vector2(GRID_SIZE.x, GRID_SIZE.y),
		Vector2(0, GRID_SIZE.y),
	]
	# 网格 y=0 是最远一排：左上=远左，右上=远右，右下=近右，左下=近左
	var screen_quad := [
		corners.get("far_left", Vector2.ZERO),
		corners.get("far_right", Vector2.ZERO),
		corners.get("near_right", Vector2.ZERO),
		corners.get("near_left", Vector2.ZERO),
	]
	_h = _solve_homography(grid_quad, screen_quad)
	_h_inv = _invert3(_h)

	_grid_quad = PackedVector2Array()
	for corner in grid_quad:
		_grid_quad.append(grid_to_screen(corner))
	var bbox: Array = _manifest.get("field_bbox", [])
	if _content.size.x > 0.0:
		pass
	elif bbox.size() >= 4:
		_content = Rect2(
			Vector2(float(bbox[0]), float(bbox[1])),
			Vector2(float(bbox[2]) - float(bbox[0]), float(bbox[3]) - float(bbox[1]))
		)
	else:
		_content = Rect2(_grid_quad[0], Vector2.ZERO)
		for point in _grid_quad:
			_content = _content.expand(point)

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

# ---------------------------------------------------------------- 静态美术

## 田板、栅栏、前景草带：落点全部来自 manifest（persp2：plate / props.fence.segments / props.fg_grass）
func _build_static_art() -> void:
	var plate: Dictionary = _manifest.get("plate", _manifest.get("slab", {}))
	var plate_tex := _texture(str(plate.get("file", "")))
	if plate_tex != null and slab != null:
		var pos: Array = plate.get("pos_1x", plate.get("pos", [0, 0]))
		var size: Array = plate.get("size_1x", plate.get("size", [plate_tex.get_width(), plate_tex.get_height()]))
		slab.texture = plate_tex
		slab.centered = false
		slab.position = Vector2(float(pos[0]), float(pos[1]))
		slab.scale = Vector2(float(size[0]) / float(plate_tex.get_width()), float(size[1]) / float(plate_tex.get_height()))

	_clear_children(fence_layer)
	var fence_cfg: Variant = _manifest.get("props", {}).get("fence", [])
	var segments: Array = fence_cfg.get("segments", []) if typeof(fence_cfg) == TYPE_DICTIONARY else fence_cfg
	for seg_any in segments:
		_add_fence(seg_any)

	_clear_children(fg_layer)
	var fg_cfg: Variant = _manifest.get("props", {}).get("fg_grass", [])
	if typeof(fg_cfg) == TYPE_DICTIONARY:
		_add_fg_bands(fg_cfg)
	else:
		for strip_any in fg_cfg:
			_add_fg_strip(strip_any)

	# 木牌改为随解锁进度动态摆放，见 _rebuild_sign()

func _add_fence(seg: Dictionary) -> void:
	var tex := _texture("props/fence_segment.png")
	if tex == null:
		return
	var start := Vector2.ZERO
	var end := Vector2.ZERO
	var screen: Array = seg.get("screen", [])
	if screen.size() >= 2:
		start = Vector2(float(screen[0][0]), float(screen[0][1]))
		end = Vector2(float(screen[1][0]), float(screen[1][1]))
	else:
		var a: Array = seg.get("a", [0, 0])
		var b: Array = seg.get("b", [0, 0])
		start = Vector2(float(a[0]), float(a[1]))
		end = Vector2(float(b[0]), float(b[1]))
	var thick := float(seg.get("h", 56.0))
	var length := start.distance_to(end)
	if length <= 1.0:
		return
	var sprite := Sprite2D.new()
	sprite.texture = tex
	sprite.centered = true
	sprite.position = (start + end) * 0.5 - Vector2(0, thick * 0.5)
	sprite.rotation = (end - start).angle()
	sprite.scale = Vector2(length / float(tex.get_width()), thick / float(tex.get_height()))
	fence_layer.add_child(sprite)

## persp2 前景草带：manifest 给三条带的 y，横向铺满并交叠，压住底边
func _add_fg_bands(config: Dictionary) -> void:
	var tex := _texture(str(config.get("file", "props/fg_grass_strip.png")))
	if tex == null:
		return
	var bands: Array = config.get("bands_y", [648, 682, 709])
	var widths := [1360.0, 1200.0, 1100.0]
	var heights := [110.0, 96.0, 88.0]
	var xs := [-80.0, 260.0, 820.0]
	for i in mini(bands.size(), 3):
		var sprite := Sprite2D.new()
		sprite.texture = tex
		sprite.centered = false
		sprite.position = Vector2(xs[i], float(bands[i]))
		sprite.scale = Vector2(widths[i] / float(tex.get_width()), heights[i] / float(tex.get_height()))
		sprite.flip_h = i == 1
		fg_layer.add_child(sprite)

func _add_fg_strip(strip: Dictionary) -> void:
	var tex := _texture(str(strip.get("file", "props/fg_grass_strip.png")))
	if tex == null:
		return
	var rect: Array = strip.get("rect", [0, 0, tex.get_width(), tex.get_height()])
	var sprite := Sprite2D.new()
	sprite.texture = tex
	sprite.centered = false
	sprite.position = Vector2(float(rect[0]), float(rect[1]))
	sprite.scale = Vector2(float(rect[2]) / float(tex.get_width()), float(rect[3]) / float(tex.get_height()))
	sprite.flip_h = bool(strip.get("flip", false))
	fg_layer.add_child(sprite)

# ---------------------------------------------------------------- 索引映射

## 唯一的 cell → plotIndex（1 基）映射：1–6 为最远一排，自上而下递增
func plot_index_for(cell: Vector2i) -> int:
	# 网格 row 0 = 最远一排 = plotIndex 1–6，因此直接按行优先展开
	return cell.y * columns + cell.x + 1

## plotIndex（1 基）→ cell，点击、文案、高亮全走这一对函数，禁止各处各算
func cell_for_plot(index_1based: int) -> Vector2i:
	var zero := maxi(index_1based - 1, 0)
	return Vector2i(zero % columns, zero / columns)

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

func cell_center(cell: Vector2i) -> Vector2:
	return grid_to_screen(Vector2((float(cell.x) + 0.5) * TILE_SIZE, (float(cell.y) + 0.5) * TILE_SIZE))

## 作物/木牌落位：manifest 的逐砖底心锚点；缺数据时退回单格底边中点
func cell_crop_anchor(cell: Vector2i) -> Vector2:
	var info: Dictionary = _tile_info.get(cell, {})
	if info.has("crop_anchor"):
		return info["crop_anchor"]
	var polygon := cell_polygon(cell)
	return (polygon[2] + polygon[3]) * 0.5

func cell_crop_scale(cell: Vector2i) -> float:
	return float((_tile_info.get(cell, {}) as Dictionary).get("crop_scale", 1.0))

func cell_bounds(cell: Vector2i) -> Rect2:
	var polygon := cell_polygon(cell)
	var rect := Rect2(polygon[0], Vector2.ZERO)
	for point in polygon:
		rect = rect.expand(point)
	return rect

func content_rect() -> Rect2:
	return _content

func measured_corners() -> Dictionary:
	var corners := _field_corners()
	return {
		"near_left": corners.get("near_left", Vector2.ZERO),
		"near_right": corners.get("near_right", Vector2.ZERO),
		"far_left": corners.get("far_left", Vector2.ZERO),
		"far_right": corners.get("far_right", Vector2.ZERO),
		"near": corners.get("near", Vector2.ZERO),
		"far": corners.get("far", Vector2.ZERO),
		"bbox": _content,
	}

# ---------------------------------------------------------------- 渲染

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
	_rebuild_events()
	_stage_key = _crop_signature()
	_sync_highlights()

func refresh_crops() -> void:
	var key := _crop_signature()
	if key == _stage_key:
		return
	_stage_key = key
	_rebuild_crops()
	_rebuild_tiles()
	_rebuild_events()

func _clear_children(node: Node) -> void:
	for child in node.get_children():
		node.remove_child(child)
		child.queue_free()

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
	# 砖面状态也随生长变化，一并进签名
	for plot_any in _plots:
		if typeof(plot_any) != TYPE_DICTIONARY:
			continue
		var plot: Dictionary = plot_any
		parts.append("%d:%s" % [int(plot.get("index", 0)), _tile_state(plot)])
	parts.append("ev:" + _event_signature())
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
	var xf := get_viewport().get_canvas_transform()
	barn.global_position = xf.affine_inverse() * BARN_TOPLEFT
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

# ---------------------------------------------------------------- 砖与作物

## 砖面状态：locked / grass（空地）/ tilled（刚种下）/ growing / mature
func _tile_state(plot: Dictionary) -> String:
	if plot.is_empty():
		return "grass"
	if not bool(plot.get("unlocked", true)):
		return "locked"
	var state := _display_state(plot)
		if state == "empty":
			return "tilled"
	if state == "ripe":
		return "mature"
	return "tilled" if _stage_of(plot) <= 1 else "growing"

func _rebuild_tiles() -> void:
	for cell_any in _tile_info.keys():
		var cell: Vector2i = cell_any
		var info: Dictionary = _tile_info[cell]
		var plot := get_plot(cell)
		var suffix := _tile_state(plot) if not plot.is_empty() else "grass"
		var path := str(info.get("sprite", "")).replace("<state>", suffix).replace("{state}", suffix)
		var tex := _texture(path)
		if tex == null:
			continue
		var sprite: Sprite2D = _tile_sprites.get(cell)
		if sprite == null:
			sprite = Sprite2D.new()
			sprite.centered = false
			sprite.texture_filter = CanvasItem.TEXTURE_FILTER_LINEAR_WITH_MIPMAPS
			sprite.position = info["pos"]
			sprite.scale = Vector2(ART_SCALE, ART_SCALE)
			tile_layer.add_child(sprite)
			_tile_sprites[cell] = sprite
		sprite.texture = tex

## 作物：直立图层，按 manifest 的逐砖底心锚点落位并按 crop_scale 缩放，屏幕 y 排序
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
		var sprite := Sprite2D.new()
		sprite.texture = frames[clampi(stage - 1, 0, CROP_STAGE_COUNT - 1)]
		sprite.centered = false
		# 画布 128×160，底心锚点：offset 让贴图底边中点落在 position
		sprite.offset = Vector2(-CROP_ANCHOR.x, -CROP_ANCHOR.y)
		var feet := cell_crop_anchor(cell)
		var factor := cell_crop_scale(cell)
		sprite.position = feet
		sprite.scale = Vector2(factor, factor)
		actors.add_child(sprite)
		_crop_nodes.append(sprite)
		_crop_shadows.append(_add_shadow(feet, CROP_SHADOW_RADIUS * factor))

# ---------------------------------------------------------------- 生长事件

## 事件类型：needs_water / needs_pest，两者都没有返回空串
func plot_event(plot: Dictionary) -> String:
	var kind := str(plot.get("event_type", ""))
	if kind != "":
		return kind
	if bool(plot.get("needs_water", false)):
		return "water"
	if bool(plot.get("needs_pest", false)):
		return "pest"
	return ""

## 需要处理的格子：kind = water / pest；邻居视角用同一份数据
func event_cells(kind: String) -> Array:
	var cells: Array = []
	for cell_any in _by_cell.keys():
		var cell: Vector2i = cell_any
		var plot: Dictionary = _by_cell[cell]
		if not bool(plot.get("unlocked", true)):
			continue
		if plot_event(plot) != kind:
			continue
		cells.append(cell)
	cells.sort_custom(func(a: Vector2i, b: Vector2i) -> bool:
		return plot_index_for(a) < plot_index_for(b)
	)
	return cells

## 事件标记：地块描边（水滴蓝 / 除虫橙）+ 顶部气泡「需浇水 · 剩 mm:ss」
func _rebuild_events() -> void:
	_clear_nodes(_event_nodes)
	_event_marks.clear()
	for cell_any in _by_cell.keys():
		var cell: Vector2i = cell_any
		var plot: Dictionary = _by_cell[cell]
		if not bool(plot.get("unlocked", true)):
			continue
		var kind := plot_event(plot)
		if kind == "":
			continue
		var tint := EVENT_WATER_COLOR if kind == "water" else EVENT_PEST_COLOR
		var marker := FarmHighlight.new()
		marker.configure_polygon(cell_polygon(cell), Color(tint.r, tint.g, tint.b, 0.14), tint, 3)
		events_layer.add_child(marker)
		_event_nodes.append(marker)

		var bounds := cell_bounds(cell)
		var bubble := Panel.new()
		bubble.mouse_filter = Control.MOUSE_FILTER_IGNORE
		bubble.size = Vector2(132, 22)
		bubble.position = Vector2(bounds.get_center().x - 66.0, bounds.position.y - 26.0)
		var style := StyleBoxFlat.new()
		style.bg_color = Color(0.09, 0.11, 0.08, 0.86)
		style.border_color = tint
		style.set_border_width_all(1)
		style.set_corner_radius_all(11)
		bubble.add_theme_stylebox_override("panel", style)
		var label := Label.new()
		label.set_anchors_preset(Control.PRESET_FULL_RECT)
		label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
		label.vertical_alignment = VERTICAL_ALIGNMENT_CENTER
		label.add_theme_font_size_override("font_size", 11)
		label.add_theme_color_override("font_color", Color(1, 1, 1, 1))
		label.add_theme_color_override("font_outline_color", Color(0, 0, 0, 0.85))
		label.add_theme_constant_override("outline_size", 2)
		bubble.add_child(label)
		events_layer.add_child(bubble)
		_event_nodes.append(bubble)
		_event_marks.append({
			"label": label,
			"kind": kind,
			"expires_at": int(plot.get("event_expires_at", 0)),
			"window": int(plot.get("event_window_seconds", 0)),
		})
	_refresh_event_text()

## 只更新倒计时文案，不重建节点（每秒调用）
func _refresh_event_text() -> void:
	if _event_marks.is_empty():
		return
	var now := Net.server_now_ms()
	for mark_any in _event_marks:
		var mark: Dictionary = mark_any
		var label: Label = mark.get("label")
		if label == null or not is_instance_valid(label):
			continue
		var name := "需浇水" if str(mark.get("kind", "")) == "water" else "需除虫"
		var glyph := "水" if str(mark.get("kind", "")) == "water" else "虫"
		var expires_at := int(mark.get("expires_at", 0))
		var text := "%s %s" % [glyph, name]
		if expires_at > 0:
			var left := maxi(int(ceil((expires_at - now) / 1000.0)), 0)
			text += " · 剩 %02d:%02d" % [left / 60, left % 60]
		label.text = text

func refresh_events() -> void:
	_refresh_event_text()

## 前景草带只服务横屏近景；竖屏视口更高，会露出草带上边缘，直接隐藏
func set_foreground_visible(value: bool) -> void:
	if fg_layer != null:
		fg_layer.visible = value

## 作物签名带上事件状态，事件出现/消失时 refresh_crops 也能重建标记
func _event_signature() -> String:
	var parts := PackedStringArray()
	for cell_any in _by_cell.keys():
		var cell: Vector2i = cell_any
		var plot: Dictionary = _by_cell[cell]
		var kind := plot_event(plot)
		if kind == "":
			continue
		parts.append("%d:%s" % [plot_index_for(cell), kind])
	return ",".join(parts)

func _add_shadow(feet: Vector2, radius: Vector2) -> FarmShadow:
	var shadow := FarmShadow.new()
	shadow.position = feet + Vector2(0, 2)
	shadows.add_child(shadow)
	shadow.configure(radius, SHADOW_STRENGTH)
	return shadow

## 木牌/栅栏/前景草带等需要按落点摆的摆件：贴图底心落在屏幕坐标，自动带阴影并进 y 排序层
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
func _rebuild_locked() -> void:
	_clear_children(locked_layer)
	_next_unlock = next_locked_cell()
	for cell_any in _by_cell.keys():
		var cell: Vector2i = cell_any
		if bool(_by_cell[cell].get("unlocked", true)):
			continue
		_add_locked_marker(cell, show_unlock_signs and cell == _next_unlock)
	_rebuild_sign()

## 解锁木牌：插在「下一块可解锁」的那块地中心，其余锁定格不放牌
func _rebuild_sign() -> void:
	_clear_nodes(_sign_nodes)
	if not show_unlock_signs:
		return
	if _next_unlock.x < 0 or not _by_cell.has(_next_unlock):
		return
	var offset := _sign_offset()
	var tex := _sign_texture()
	if tex == null:
		return
	var sprite := Sprite2D.new()
	sprite.texture = tex
	sprite.centered = false
	sprite.offset = Vector2(-tex.get_width() * 0.5, -tex.get_height())
	sprite.position = cell_center(_next_unlock) + offset
	actors.add_child(sprite)
	_sign_nodes.append(sprite)
	_sign_nodes.append(_add_shadow(sprite.position, Vector2(26, 8)))

func _sign_texture() -> Texture2D:
	for sign_any in _manifest.get("props", {}).get("signs", []):
		var sign: Dictionary = sign_any
		if str(sign.get("state", "")) == "ready" or str(sign.get("file", "")).ends_with("sign_ready.png"):
			var tex := _texture(str(sign.get("file", "")))
			if tex != null:
				return tex
	return _texture("props/sign_ready.png")

func _sign_offset() -> Vector2:
	for sign_any in _manifest.get("props", {}).get("signs", []):
		var sign: Dictionary = sign_any
		if str(sign.get("file", "")).ends_with("sign_ready.png"):
			var offset: Array = sign.get("offset_from_tile_center", [0, 10.6])
			return Vector2(float(offset[0]), float(offset[1]))
	return Vector2(0, 10.6)

func _add_locked_marker(cell: Vector2i, is_next: bool) -> void:
	if is_next:
		_add_polygon_marker(locked_layer, cell, NEXT_FILL, NEXT_LINE, 4)
	else:
		# 非「下一块」的锁定砖只做很轻的压暗，砖面本身已有锁图
		_add_polygon_marker(locked_layer, cell, Color(0.03, 0.06, 0.04, 0.18), Color(0, 0, 0, 0), 0)

	var bounds := cell_bounds(cell)
	if is_next:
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

		var plot := get_plot(cell)
		var info := Label.new()
		info.text = "Lv.%d · %s金币" % [
			int(plot.get("required_level", 1)),
			_str_coins(int(plot.get("unlock_cost", 0))),
		]
		info.position = bounds.position + Vector2(0, bounds.size.y * 0.62)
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

## 点命中：manifest 逐砖四角 point-in-polygon；无 quad 时退回单应逆变换。
## 返回 (-1,-1) 表示点在田外。
func cell_at_point(point: Vector2) -> Vector2i:
	for cell_any in _tile_info.keys():
		var cell: Vector2i = cell_any
		var quad: PackedVector2Array = _tile_info[cell].get("quad", PackedVector2Array())
		if quad.size() >= 3 and Geometry2D.is_point_in_polygon(point, quad):
			return cell
	# 兜底：旧 manifest 或落在砖缝里，走逆单应
	var grid_pos := screen_to_grid(point)
	if grid_pos.x < 0.0 or grid_pos.y < 0.0:
		return Vector2i(-1, -1)
	var fallback := Vector2i(floori(grid_pos.x / TILE_SIZE), floori(grid_pos.y / TILE_SIZE))
	if fallback.x >= columns or fallback.y >= rows:
		return Vector2i(-1, -1)
	return fallback

func _unhandled_input(event: InputEvent) -> void:
	if not (event is InputEventMouseButton):
		return
	var mouse_event := event as InputEventMouseButton
	if not mouse_event.pressed or mouse_event.button_index != MOUSE_BUTTON_LEFT:
		return

	# 点击命中：优先用 manifest 逐砖四角做多边形判定（不做运行时变形）；
	# 旧 manifest 没有 quad 时（或未命中）退回单应逆变换
	var world_point := get_global_mouse_position()
	var cell := cell_at_point(world_point)
	if cell.x < 0:
		return
	if not _by_cell.has(cell):
		return

	var additive := mouse_event.ctrl_pressed or Input.is_key_pressed(KEY_CTRL)
	select_cell(cell, additive, mouse_event.shift_pressed)
	get_viewport().set_input_as_handled()
