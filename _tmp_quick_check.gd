extends SceneTree
## 临时校验（快速）：1280×720 下 24 格点击与索引断言。

var _scene: Node = null

func _initialize() -> void:
	_run()

func _run() -> void:
	await process_frame
	await process_frame
	var net = root.get_node("Net")
	net.base_url = "http://127.0.0.1:18102"
	net.device_id = "cam_preview_account"
	var login: Dictionary = await net.guest_login("镜头预览")
	print("LOGIN ok=", login.get("ok", false))
	_scene = load("res://scenes/farm/farm.tscn").instantiate()
	root.add_child(_scene)
	await create_timer(4.0).timeout
	var grid: Node = _scene.get_node("FarmGrid")
	var ok := 0
	for cy in 4:
		for cx in 6:
			var cell := Vector2i(cx, cy)
			_close()
			await _click(grid, cell)
			var sel: Vector2i = grid.call("selected_cell")
			var expect: int = grid.call("plot_index_for", cell)
			var got: int = grid.call("plot_index_for", sel) if sel.x >= 0 else -1
			var plot: Dictionary = grid.call("get_plot", cell)
			var label: String = _scene.get_node("%SelectionLabel").text
			var bad := bool(plot.get("unlocked", true)) and label.contains("未解锁")
			if sel == cell and got == expect and not bad:
				ok += 1
			else:
				print("MISS cell=", cell, " expect#", expect, " got#", got, " plot=", plot.get("index", -1), " label=", label)
	print("CLICKS=", ok, "/24")
	quit(0)

func _close() -> void:
	for n in ["SeedPicker", "UnlockPanel", "OrdersPanel", "InventoryPanel", "SeedShopPanel", "NeighborPanel", "TribePanel", "MorePanel", "MenuPanel"]:
		var node: Control = _scene.find_child(n, true, false)
		if node != null:
			node.visible = false

func _click(grid: Node, cell: Vector2i) -> void:
	var screen: Vector2 = root.get_canvas_transform() * (grid.call("cell_center", cell) as Vector2)
	Input.warp_mouse(screen)
	await create_timer(0.05).timeout
	var motion := InputEventMouseMotion.new()
	motion.position = screen
	Input.parse_input_event(motion)
	await create_timer(0.05).timeout
	var press := InputEventMouseButton.new()
	press.button_index = MOUSE_BUTTON_LEFT
	press.pressed = true
	press.position = screen
	Input.parse_input_event(press)
	await create_timer(0.05).timeout
	var release := InputEventMouseButton.new()
	release.button_index = MOUSE_BUTTON_LEFT
	release.pressed = false
	release.position = screen
	Input.parse_input_event(release)
	await create_timer(0.05).timeout
