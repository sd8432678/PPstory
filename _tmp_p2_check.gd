extends SceneTree
## 临时：P2 验收（订单分组 / 邻居推荐 / 开发文案清理），不提交

var _scene: Node = null

func _initialize() -> void:
	_run.call_deferred()

func wait_until(cond: Callable, timeout: float) -> bool:
	var start := Time.get_ticks_msec()
	while Time.get_ticks_msec() - start < int(timeout * 1000.0):
		if cond.call():
			return true
		await create_timer(0.1).timeout
	return false

func shot(name: String) -> void:
	await process_frame
	await process_frame
	print("SHOT ", name, " -> ", error_string(root.get_texture().get_image().save_png("res://docs/" + name)))

func _run() -> void:
	await process_frame
	var net := root.get_node("Net")
	var login: Dictionary = await net.guest_login("打磨验收")
	print("LOGIN=", login.get("ok"), " device=", net.device_id)
	_scene = load("res://scenes/farm/farm.tscn").instantiate()
	root.add_child(_scene)
	await wait_until(func() -> bool: return not _scene._farm.is_empty() and not _scene._newbie.is_empty(), 20.0)
	print("player_label=", _scene.get_node("%PlayerLabel").text, " ws_visible=", _scene.get_node("%WsLabel").visible)
	await shot("verification_p2_01_farm_clean.png")

	# 收一块小麦，凑够 4 个订单需求
	_scene._grid.select_cell(Vector2i(0, 0))
	await process_frame
	_scene.get_node("%PlantBtn").pressed.emit()
	await wait_until(func() -> bool: return str(_scene._grid.get_plot(Vector2i(0, 0)).get("state", "")) == "growing", 15.0)
	var ripe := await wait_until(func() -> bool:
		var plot: Dictionary = _scene._grid.get_plot(Vector2i(0, 0))
		return not plot.is_empty() and _scene._plot_state(plot) == "ripe", 150.0)
	await wait_until(func() -> bool: return not _scene.get_node("%HarvestBtn").disabled, 10.0)
	_scene._grid.select_cell(Vector2i(0, 0))
	await process_frame
	_scene.get_node("%HarvestBtn").pressed.emit()
	await wait_until(func() -> bool: return _scene.get_node("%Toast").text.contains("收获成功"), 15.0)
	print("ripe=", ripe, " toast=", _scene.get_node("%Toast").text)

	# 订单分组
	_scene.get_node("%OrdersBtn").pressed.emit()
	var panel := _scene.get_node("%OrdersPanel")
	await wait_until(func() -> bool: return panel.get_node("%OrderList").get_child_count() > 0, 12.0)
	await create_timer(0.5).timeout
	print("orders_status=", panel.get_node("%OrderStatus").text)
	await shot("verification_p2_02_orders_grouped.png")

	# 交付一个可交付订单
	var delivered := false
	for row in panel.get_node("%OrderList").get_children():
		if not (row is HBoxContainer):
			continue
		for child in row.get_children():
			if child is Button and not child.disabled and child.text == "交付":
				child.pressed.emit()
				delivered = await wait_until(func() -> bool:
					return panel.get_node("%OrderStatus").text.contains("订单已交付"), 15.0)
				break
		if delivered:
			break
	await create_timer(0.5).timeout
	print("delivered=", delivered, " status=", panel.get_node("%OrderStatus").text)
	await shot("verification_p2_03_orders_delivered.png")
	panel.visible = false

	# 邻居推荐
	_scene.get_node("%NeighborBtn").pressed.emit()
	var listed := await wait_until(func() -> bool:
		return _scene.get_node("%NeighborList").get_child_count() > 0, 12.0)
	print("neighbors=", _scene.get_node("%NeighborList").get_child_count(), " status=", _scene.get_node("%NeighborStatus").text)
	await shot("verification_p2_04_neighbors.png")

	# 登录页文案
	change_scene_to_file("res://scenes/login/login.tscn")
	await create_timer(1.0).timeout
	await shot("verification_p2_05_login_clean.png")
	print("RESULT listed=", listed)
	quit()
