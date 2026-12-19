extends SceneTree
## 临时校验：新手面板 264 宽/折叠 44px/持久化、24 格真实点击、三张截图。

const CROPS := ["wheat", "carrot", "corn", "tomato", "pumpkin", "potato"]

var _scene: Node = null


func _initialize() -> void:
	_run()


func _run() -> void:
	await process_frame
	await process_frame
	var cfg_path := ProjectSettings.globalize_path("user://farm_ui.cfg")
	if FileAccess.file_exists(cfg_path):
		DirAccess.remove_absolute(cfg_path)
	var net = root.get_node("Net")
	net.base_url = "http://127.0.0.1:18102"
	net.device_id = "cam_preview_account"
	var login: Dictionary = await net.guest_login("镜头预览")
	print("LOGIN ok=", login.get("ok", false))

	_scene = load("res://scenes/farm/farm.tscn").instantiate()
	root.add_child(_scene)
	await create_timer(4.0).timeout
	_scene.set("_mode", 0)
	_scene.call("_apply_farm", _fake_farm(net.player))
	_scene.set("_refresh_pending", false)
	_scene.call("_frame_grid")
	await create_timer(0.8).timeout

	var grid: Node = _scene.get_node("FarmGrid")
	var panel: Control = _scene.find_child("NewbiePanel", true, false)
	print("NEWBIE_EXPANDED=", panel.get_global_rect(), " collapsed=", _scene.get("_newbie_collapsed"))
	print("BOARD_AABB=", grid.call("content_rect"))
	print("ACTIONBAR=", _scene.find_child("ActionBar", true, false).get_global_rect())

	print("CORNERS near=", grid.call("measured_corners")["near"], " left=", grid.call("measured_corners")["left"], " far=", grid.call("measured_corners")["far"], " right=", grid.call("measured_corners")["right"])

	var hit := 0
	for cy in 4:
		for cx in 6:
			_close_modals()
			if await _click(grid, Vector2i(cx, cy)):
				hit += 1
			else:
				print("CLICK_MISS ", Vector2i(cx, cy), " center=", grid.call("cell_center", Vector2i(cx, cy)), " selected=", grid.call("selected_cell"))
	print("CLICK_OK=", hit, "/24")

	_close_modals()
	grid.call("clear_selection")
	await create_timer(0.3).timeout
	_save("/tmp/newbie_expanded.png")

	# 折叠态
	_scene.call("_collapse_newbie_after_action")
	await create_timer(0.4).timeout
	print("NEWBIE_COLLAPSED=", panel.get_global_rect(), " collapsed=", _scene.get("_newbie_collapsed"))
	_save("/tmp/newbie_collapsed.png")

	# 模拟下次进农场：重新实例化，应保持折叠
	_scene.queue_free()
	await create_timer(0.4).timeout
	_scene = load("res://scenes/farm/farm.tscn").instantiate()
	root.add_child(_scene)
	await create_timer(3.0).timeout
	var panel2: Control = _scene.find_child("NewbiePanel", true, false)
	print("RELOAD_RECT=", panel2.get_global_rect(), " collapsed=", _scene.get("_newbie_collapsed"))

	# 邻居农场（真实流程会隐藏新手面板，这里同样隐藏）
	_scene.set("_mode", 1)
	panel2.visible = false
	_scene.call("_apply_farm", _fake_farm({"id": "n1", "name": "邻居测试", "level": 6, "coins": 0}))
	_scene.set("_refresh_pending", false)
	_scene.call("_frame_grid")
	await create_timer(0.5).timeout
	_save("/tmp/newbie_neighbor.png")
	print("SAVED 3 shots")
	quit(0)


func _save(path: String) -> void:
	var image: Image = root.get_texture().get_image()
	image.save_png(path)


func _close_modals() -> void:
	for name in ["SeedPicker", "UnlockPanel", "OrdersPanel", "InventoryPanel", "SeedShopPanel", "NeighborPanel", "TribePanel", "MorePanel"]:
		var node: Control = _scene.find_child(name, true, false)
		if node != null:
			node.visible = false


func _fake_farm(player: Dictionary) -> Dictionary:
	var plots: Array = []
	for y in 4:
		for x in 6:
			var filled := (x + y) % 4 != 3
			plots.append({
				"index": y * 6 + x + 1,
				"x": x,
				"y": y,
				"unlocked": true,
				"state": "ripe" if filled else "empty",
				"crop_id": CROPS[(x + y) % 6],
				"planted_at": 0,
				"ripe_at": 0,
				"required_level": 1,
				"unlock_cost": 0,
			})
	return {"width": 6, "height": 4, "plot_count": 24, "plots": plots, "player": player}


func _click(grid: Node, cell: Vector2i) -> bool:
	var xf: Transform2D = root.get_canvas_transform()
	var screen: Vector2 = xf * (grid.call("cell_center", cell) as Vector2)
	Input.warp_mouse(screen)
	await create_timer(0.06).timeout
	var motion := InputEventMouseMotion.new()
	motion.position = screen
	Input.parse_input_event(motion)
	await create_timer(0.06).timeout
	var press := InputEventMouseButton.new()
	press.button_index = MOUSE_BUTTON_LEFT
	press.pressed = true
	press.position = screen
	Input.parse_input_event(press)
	await create_timer(0.06).timeout
	var release := InputEventMouseButton.new()
	release.button_index = MOUSE_BUTTON_LEFT
	release.pressed = false
	release.position = screen
	Input.parse_input_event(release)
	await create_timer(0.06).timeout
	return grid.call("selected_cell") == cell
