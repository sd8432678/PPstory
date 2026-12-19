extends SceneTree
## 临时：检查斜铺田板布局、解锁高亮、多选与相机取景（不联网）
var _scene: Node = null

func _initialize() -> void:
	_run.call_deferred()

func _run() -> void:
	var grid_scene: PackedScene = load("res://scenes/farm/farm_grid.tscn")
	_scene = grid_scene.instantiate()
	root.add_child(_scene)
	var camera := Camera2D.new()
	root.add_child(camera)
	root.size = Vector2i(1280, 720)
	var plots: Array = []
	for i in 24:
		plots.append({
			"index": i, "x": i % 6, "y": i / 6,
			"unlocked": i < 6, "state": "empty", "crop_id": "", "crop_name": "",
			"planted_at": 0, "ripe_at": 0, "remain_seconds": 0,
			"stealable": false, "already_stolen": false,
			"required_level": 3 if i == 6 else 5,
			"unlock_cost": 300 if i == 6 else 700,
		})
	# 第 1 行放两种作物：空地 / 生长 / 成熟
	plots[0]["state"] = "growing"
	plots[0]["crop_id"] = "wheat"
	plots[0]["crop_name"] = "小麦"
	plots[0]["planted_at"] = 1000
	plots[0]["ripe_at"] = 9999999999999
	plots[1]["state"] = "ripe"
	plots[1]["crop_id"] = "carrot"
	plots[1]["crop_name"] = "胡萝卜"
	var farm := {"width": 6, "height": 4, "plots": plots}
	_scene.render_farm(farm)
	print("content_rect=", _scene.content_rect())
	print("next=", _scene.next_unlock_info())
	print("empty=", _scene.empty_unlocked_cells().size())
	var rect: Rect2 = _scene.content_rect()
	var viewport := root.get_visible_rect().size
	var available := Vector2(viewport.x - 432.0 - 300.0 - 20.0, viewport.y - 152.0 - 172.0)
	var zoom := clampf(minf(available.x / rect.size.x, available.y / rect.size.y), 0.5, 2.4)
	var center := Vector2(432.0 + available.x * 0.5, 152.0 + available.y * 0.5)
	camera.zoom = Vector2.ONE * zoom
	camera.position = rect.get_center() + (viewport * 0.5 - center) / zoom
	_scene.select_cell(Vector2i(1, 0))
	_scene.select_cell(Vector2i(2, 1), true)
	print("selected=", _scene.selected_cells())
	await process_frame
	await process_frame
	await create_timer(0.2).timeout
	root.get_texture().get_image().save_png("/tmp/layout_check.png")
	quit(0)
