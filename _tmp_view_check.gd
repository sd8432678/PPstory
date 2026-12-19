extends SceneTree
## 验收脚本：7 种视口 × 24 格点击断言 + 自己农场/订单截图；一键收获并发计时。

const VIEWPORTS := [
	Vector2i(1280, 720), Vector2i(1920, 1080), Vector2i(2560, 1080),
	Vector2i(1024, 768), Vector2i(1280, 800),
	Vector2i(720, 1280), Vector2i(1080, 1920),
]

var _scene: Node = null
var _net: Node = null


func _initialize() -> void:
	_run()


func _run() -> void:
	await process_frame
	await process_frame
	_net = root.get_node("Net")
	_net.base_url = "http://127.0.0.1:18102"
	_net.device_id = "cam_preview_account"
	await _net.guest_login("镜头预览")
	_scene = load("res://scenes/farm/farm.tscn").instantiate()
	root.add_child(_scene)
	await create_timer(4.0).timeout

	for vp in VIEWPORTS:
		await _run_viewport(vp)

	await _harvest_timing()
	print("DONE")
	quit(0)


func _run_viewport(vp: Vector2i) -> void:
	DisplayServer.window_set_size(vp)
	await create_timer(0.9).timeout
	_close_modals()
	var grid: Node = _scene.get_node("FarmGrid")
	grid.call("clear_selection")
	await create_timer(0.2).timeout
	var viewport_size: Vector2 = root.get_visible_rect().size
	var portrait: bool = _scene.get("_layout_portrait")
	var ok := 0
	var fails := PackedStringArray()
	for cy in 4:
		for cx in 6:
			var cell := Vector2i(cx, cy)
			_close_modals()
			var expected: int = grid.call("plot_index_for", cell)
			await _click(grid, cell)
			var selected: Vector2i = grid.call("selected_cell")
			var got: int = grid.call("plot_index_for", selected) if selected.x >= 0 else -1
			var plot: Dictionary = grid.call("get_plot", cell)
			var unlocked := bool(plot.get("unlocked", true))
			var label: String = _scene.get_node("%SelectionLabel").text
			var bad := unlocked and label.contains("未解锁")
			if selected == cell and got == expected and not bad:
				ok += 1
			else:
				fails.append("cell(%d,%d)#%d got#%d label=%s" % [cx, cy, expected, got, label])
	print("[VIEW] %dx%d viewport=%dx%d portrait=%s clicks=%d/24" % [
		vp.x, vp.y, int(viewport_size.x), int(viewport_size.y), portrait, ok,
	])
	for line in fails:
		print("  [MISS] ", line)

	_close_modals()
	grid.call("clear_selection")
	_scene.set("_toast_left", 0.0)
	var toast: Control = _scene.find_child("ToastBox", true, false)
	if toast != null:
		toast.visible = false
	await create_timer(0.4).timeout
	_save("/tmp/vp_%dx%d_farm.png" % [vp.x, vp.y])

	_scene.call("_on_orders_pressed")
	await create_timer(1.4).timeout
	if vp == Vector2i(1280, 720):
		var scroll: ScrollContainer = _scene.find_child("Scroll", true, false)
		if scroll != null:
			var bar := scroll.get_v_scroll_bar()
			var max_scroll := int(maxf(bar.max_value - bar.page, 0))
			for idx in 3:
				scroll.scroll_vertical = [0, max_scroll / 2, max_scroll][idx]
				await create_timer(0.35).timeout
				_save("/tmp/vp_%dx%d_orders_s%d.png" % [vp.x, vp.y, idx])
				print("[ORDERS] vp=%dx%d pos=%d scroll=%d max=%d" % [vp.x, vp.y, idx, scroll.scroll_vertical, max_scroll])
	else:
		_save("/tmp/vp_%dx%d_orders.png" % [vp.x, vp.y])
	_close_modals()


func _harvest_timing() -> void:
	DisplayServer.window_set_size(Vector2i(1280, 720))
	await create_timer(0.6).timeout
	var farm_result: Dictionary = await _net.fetch_farm()
	var farm = load("res://scripts/net/protocol.gd").new()
	var view: Dictionary = farm.farm(farm_result.get("data", {}))
	var planted := 0
	for plot_any in view.get("plots", []):
		var plot: Dictionary = plot_any
		if planted >= 5:
			break
		if bool(plot.get("unlocked", true)) and str(plot.get("state", "empty")) == "empty":
			var res: Dictionary = await _net.plant(int(plot.get("index", 0)), "wheat")
			if bool(res.get("ok", false)):
				planted += 1
	print("[HARVEST_ALL] planted=%d, waiting for ripe" % planted)
	var waited := 0
	while waited < 160:
		await create_timer(5.0).timeout
		waited += 5
		var res: Dictionary = await _net.fetch_farm()
		var v: Dictionary = farm.farm(res.get("data", {}))
		var ripe := 0
		for plot_any in v.get("plots", []):
			var plot: Dictionary = plot_any
			if bool(plot.get("unlocked", true)) and str(plot.get("state", "")) == "ripe":
				ripe += 1
		if ripe > 0:
			print("[HARVEST_ALL] ripe=%d after %ds" % [ripe, waited])
			break
	_close_modals()
	await _scene.call("_load_farm", "")
	await create_timer(0.6).timeout
	var t0 := Time.get_ticks_msec()
	await _scene.call("_on_harvest_all_pressed")
	var elapsed := Time.get_ticks_msec() - t0
	print("[HARVEST_ALL] total_ms=%d" % elapsed)


func _save(path: String) -> void:
	var image: Image = root.get_texture().get_image()
	image.save_png(path)


func _close_modals() -> void:
	for name in ["SeedPicker", "UnlockPanel", "OrdersPanel", "InventoryPanel", "SeedShopPanel", "NeighborPanel", "TribePanel", "MorePanel", "MenuPanel"]:
		var node: Control = _scene.find_child(name, true, false)
		if node != null:
			node.visible = false


func _click(grid: Node, cell: Vector2i) -> void:
	var xf: Transform2D = root.get_canvas_transform()
	var screen: Vector2 = xf * (grid.call("cell_center", cell) as Vector2)
	Input.warp_mouse(screen)
	await create_timer(0.04).timeout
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
