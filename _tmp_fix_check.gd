extends SceneTree
## 临时校验：24 格索引断言、自己/邻居对比图、订单面板三个滚动位置。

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
	var login: Dictionary = await _net.guest_login("镜头预览")
	print("LOGIN ok=", login.get("ok", false))

	_scene = load("res://scenes/farm/farm.tscn").instantiate()
	root.add_child(_scene)
	await create_timer(4.0).timeout

	var grid: Node = _scene.get_node("FarmGrid")
	# 24 格逐格点击，断言 selected 的 plotIndex 与点击位置一致
	var ok := 0
	var lines := PackedStringArray()
	for cy in 4:
		for cx in 6:
			var cell := Vector2i(cx, cy)
			_close_modals()
			var expected: int = grid.call("plot_index_for", cell)
			var clicked := await _click(grid, cell)
			var selected: Vector2i = grid.call("selected_cell")
			var got: int = grid.call("plot_index_for", selected) if selected.x >= 0 else -1
			var plot: Dictionary = grid.call("get_plot", cell)
			var unlocked := bool(plot.get("unlocked", true))
			var label: String = _scene.get_node("%SelectionLabel").text
			var bad_unlock_text := unlocked and label.contains("未解锁")
			var pass_cell := clicked and got == expected and not bad_unlock_text
			if pass_cell:
				ok += 1
			lines.append("cell(%d,%d) expect#%d got#%d unlocked=%s label=%s %s" % [
				cx, cy, expected, got, unlocked, label, "PASS" if pass_cell else "FAIL",
			])
	for line in lines:
		print("[CLICK] ", line)
	print("CLICK_SUMMARY=%d/24" % ok)

	_close_modals()
	grid.call("clear_selection")
	_scene.set("_toast_left", 0.0)
	var toast: Control = _scene.find_child("ToastBox", true, false)
	if toast != null:
		toast.visible = false
	await create_timer(0.4).timeout
	_save("/tmp/fix_my_farm.png")

	# 邻居农场：真实邻居数据，同样锁定态
	_scene.set("_mode", 1)
	_scene.set("_neighbor_id", "acc_6659f1e09cb7e24261fb")
	await _scene.call("_load_farm", "acc_6659f1e09cb7e24261fb")
	_scene.set("_toast_left", 0.0)
	if toast != null:
		toast.visible = false
	await create_timer(0.6).timeout
	_save("/tmp/fix_neighbor_farm.png")

	# 订单面板三个滚动位置
	_scene.set("_mode", 0)
	await _scene.call("_load_farm", "")
	await create_timer(0.5).timeout
	_scene.call("_on_orders_pressed")
	await create_timer(1.6).timeout
	var scroll: ScrollContainer = _scene.find_child("Scroll", true, false)
	if scroll != null:
		var bar := scroll.get_v_scroll_bar()
		var max_scroll := int(maxf(bar.max_value - bar.page, 0))
		for idx in 3:
			var target := [0, max_scroll / 2, max_scroll][idx]
			scroll.scroll_vertical = target
			await create_timer(0.4).timeout
			print("[ORDERS] pos=%d scroll=%d max=%d" % [idx, scroll.scroll_vertical, max_scroll])
			_save("/tmp/fix_orders_%d.png" % idx)
	else:
		print("ORDERS scroll not found")
	print("DONE")
	quit(0)


func _save(path: String) -> void:
	var image: Image = root.get_texture().get_image()
	image.save_png(path)


func _close_modals() -> void:
	for name in ["SeedPicker", "UnlockPanel", "OrdersPanel", "InventoryPanel", "SeedShopPanel", "NeighborPanel", "TribePanel", "MorePanel"]:
		var node: Control = _scene.find_child(name, true, false)
		if node != null:
			node.visible = false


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
	return true
