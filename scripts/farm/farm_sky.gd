extends Node2D
## 天空动态层：云 + 鸟 + 视差。
## - 数据驱动：manifest 有 sky 段就按其中的图层顺序/速度/高度带/循环方式生成；
##   没有（美术图集未到）时用占位云/鸟，接口形状不变，图集到了只换纹理。
## - 天空是屏幕空间层：不随相机 zoom 放大，只按相机位移做视差；高度限制在地平线以上，
##   永远不压田、不压顶栏。

const MANIFEST_PATH := "res://assets/art/farm_rect/persp2/farm_persp2_manifest.json"
const DEFAULT_HORIZON := 183.0
const CLOUD_SPEED := 9.0
const BIRD_SPEED := 26.0
const CLOUD_MIN_Y := 42.0
const HORIZON_GAP := 56.0
## 鸟：2–3 只一群，20–40 秒一次，8–12 帧循环（占位 3 个姿态）
const BIRD_INTERVAL_MIN := 20.0
const BIRD_INTERVAL_MAX := 40.0
## 鸟的 3 个占位姿态（美术 8–12 帧图集到位后替换）
var _bird_frames: Array = [
	PackedVector2Array([Vector2(-11, 0), Vector2(0, -7), Vector2(11, 0)]),
	PackedVector2Array([Vector2(-11, -3), Vector2(0, 2), Vector2(11, -3)]),
	PackedVector2Array([Vector2(-11, 2), Vector2(0, -2), Vector2(11, 2)]),
]

var _cloud_layer: Node2D
var _bird_layer: Node2D
var _clouds: Array = []     # {node, speed, half_width}
var _flocks: Array = []     # {node, speed, birds:Array, flap, dir}
var _bird_timer := 8.0
var _camera: Camera2D = null
var _camera_last := Vector2.ZERO
var _parallax_cloud := Vector2.ZERO
var _parallax_bird := Vector2.ZERO
var _horizon := DEFAULT_HORIZON
var _sky_cfg: Dictionary = {}
var _cloud_speed := CLOUD_SPEED
var _bird_speed := BIRD_SPEED

func _ready() -> void:
	_load_config()
	_cloud_layer = Node2D.new()
	_cloud_layer.name = "Clouds"
	add_child(_cloud_layer)
	_bird_layer = Node2D.new()
	_bird_layer.name = "Birds"
	add_child(_bird_layer)
	_build_placeholder_clouds()
	set_process(true)

func _load_config() -> void:
	if not ResourceLoader.exists(MANIFEST_PATH):
		return
	var file := FileAccess.open(MANIFEST_PATH, FileAccess.READ)
	if file == null:
		return
	var parsed: Variant = JSON.parse_string(file.get_as_text())
	file.close()
	if typeof(parsed) != TYPE_DICTIONARY:
		return
	_sky_cfg = (parsed as Dictionary).get("sky", {})
	var camera_cfg: Dictionary = (parsed as Dictionary).get("camera", {})
	_horizon = float(camera_cfg.get("horizon_y", DEFAULT_HORIZON))
	_cloud_speed = float(_sky_cfg.get("cloud_speed", CLOUD_SPEED))
	_bird_speed = float(_sky_cfg.get("bird_speed", BIRD_SPEED))

func _process(delta: float) -> void:
	if _camera == null:
		_camera = get_viewport().get_camera_2d()
	if _camera == null:
		return
	var viewport_size := get_viewport_rect().size
	var zoom := maxf(_camera.zoom.x, 0.01)
	# 屏幕空间：反向抵消相机缩放与位移，天空不跟着田一起放大
	scale = Vector2.ONE / zoom
	position = _camera.position - viewport_size * 0.5 / zoom
	var moved := _camera.position - _camera_last
	_camera_last = _camera.position
	# 视差：云最慢、鸟稍快（相机移动时按层位移）
	_parallax_cloud -= moved * 0.12
	_parallax_bird -= moved * 0.32
	_cloud_layer.position = _parallax_cloud
	_bird_layer.position = _parallax_bird

	var horizon_screen := (_horizon - _camera.position.y) * zoom + viewport_size.y * 0.5
	var cloud_floor := maxf(CLOUD_MIN_Y, horizon_screen - HORIZON_GAP)
	for cloud_any in _clouds:
		var cloud: Dictionary = cloud_any
		var node: Node2D = cloud["node"]
		node.position.x += float(cloud["speed"]) * delta
		if node.position.x - float(cloud["half_width"]) > viewport_size.x:
			node.position.x = -float(cloud["half_width"])
		node.position.y = clampf(node.position.y, CLOUD_MIN_Y, cloud_floor)

	_bird_timer -= delta
	if _bird_timer <= 0.0:
		_bird_timer = randf_range(BIRD_INTERVAL_MIN, BIRD_INTERVAL_MAX)
		_spawn_flock(viewport_size, horizon_screen)
	_update_flocks(delta, viewport_size, horizon_screen)

# ---------------------------------------------------------------- 云（占位图元）

func _build_placeholder_clouds() -> void:
	var groups: Array = _sky_cfg.get("clouds", [])
	var count := maxi(int(_sky_cfg.get("cloud_count", 5)), 4)
	for i in count:
		var group := Node2D.new()
		var width := randf_range(120.0, 200.0)
		var height := width * randf_range(0.32, 0.42)
		var cfg: Dictionary = groups[i] if i < groups.size() and typeof(groups[i]) == TYPE_DICTIONARY else {}
		width = float(cfg.get("width", width))
		height = float(cfg.get("height", height))
		# 每组 3 个椭圆拼一朵云；美术图集到位后把这里换成 Sprite2D
		for j in 3:
			var puff := Polygon2D.new()
			var radius := height * (0.5 if j == 1 else 0.36)
			var offset := Vector2((j - 1) * width * 0.26, (0.16 if j != 1 else 0.0) * height)
			puff.polygon = _circle_points(radius, 20)
			puff.position = offset
			puff.color = Color(1, 1, 1, float(_sky_cfg.get("cloud_alpha", 0.78)))
			group.add_child(puff)
		var band: Array = _sky_cfg.get("cloud_height_band", [60.0, 150.0])
		group.position = Vector2(
			randf_range(0.0, 1280.0),
			randf_range(float(band[0]), maxf(float(band[0]) + 8.0, float(band[1])))
		)
		group.scale = Vector2.ONE * randf_range(0.8, 1.25)
		_cloud_layer.add_child(group)
		_clouds.append({
			"node": group,
			"speed": randf_range(6.0, 12.0) * (_cloud_speed / CLOUD_SPEED),
			"half_width": width * 0.5,
		})

func _circle_points(radius: float, segments: int) -> PackedVector2Array:
	var points := PackedVector2Array()
	for i in segments:
		var angle := TAU * float(i) / float(segments)
		points.append(Vector2(cos(angle), sin(angle) * 0.72) * radius)
	return points

# ---------------------------------------------------------------- 鸟（占位图元）

func _spawn_flock(viewport_size: Vector2, horizon_screen: float) -> void:
	if horizon_screen < 140.0:
		return
	var flock := Node2D.new()
	var direction := 1.0 if randf() < 0.5 else -1.0
	var top := randf_range(60.0, maxf(70.0, horizon_screen - 90.0))
	flock.position = Vector2(-40.0 if direction > 0.0 else viewport_size.x + 40.0, top)
	var birds: Array = []
	var count := randi_range(2, 3)
	for i in count:
		var bird := Line2D.new()
		bird.width = 2.0
		bird.default_color = Color(0.16, 0.2, 0.18, 0.85)
		bird.points = _bird_frames[0]
		bird.position = Vector2(-i * 18.0 * direction, i * 10.0 + randf_range(-4.0, 4.0))
		flock.add_child(bird)
		birds.append(bird)
	_bird_layer.add_child(flock)
	_flocks.append({
		"node": flock,
		"speed": direction * randf_range(18.0, 30.0) * (_bird_speed / BIRD_SPEED),
		"birds": birds,
		"flap": 0.0,
		"dir": direction,
	})

func _update_flocks(delta: float, viewport_size: Vector2, horizon_screen: float) -> void:
	var finished: Array = []
	for flock_any in _flocks:
		var flock: Dictionary = flock_any
		var node: Node2D = flock["node"]
		node.position.x += float(flock["speed"]) * delta
		flock["flap"] = float(flock["flap"]) + delta
		var frame := int(float(flock["flap"]) / 0.11) % _bird_frames.size()
		for bird_any in flock["birds"]:
			(bird_any as Line2D).points = _bird_frames[frame]
		if node.position.x < -120.0 or node.position.x > viewport_size.x + 120.0:
			finished.append(flock)
	for flock_any in finished:
		var node: Node2D = (flock_any as Dictionary)["node"]
		node.queue_free()
		_flocks.erase(flock_any)
	# 鸟不得越过地平线
	for flock_any in _flocks:
		var node: Node2D = (flock_any as Dictionary)["node"]
		node.position.y = clampf(node.position.y, 40.0, maxf(48.0, horizon_screen - 60.0))
