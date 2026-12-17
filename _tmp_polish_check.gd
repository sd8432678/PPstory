extends SceneTree
## 临时：0.4.5 P0/P1 验收（收获贴图 / 新手链 / 经验条 / 背包出售），不提交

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

func crops_count() -> int:
	return _scene.get_node("FarmGrid/Crops").get_child_count()

func step0() -> Dictionary:
	var steps: Array = _scene._newbie.get("steps", [])
	return steps[0] if not steps.is_empty() else {}

func _run() -> void:
	await process_frame
	var net := root.get_node("Net")
	var login: Dictionary = await net.guest_login("打磨验收")
	print("LOGIN=", login.get("ok"), " device=", net.device_id, " coins=", int(net.player.get("coins", 0)), " exp=", int(net.player.get("exp", 0)))
	_scene = load("res://scenes/farm/farm.tscn").instantiate()
	root.add_child(_scene)
	await wait_until(func() -> bool:
		return not _scene._farm.is_empty() and not _scene._newbie.is_empty(), 20.0)

	var nb: Dictionary = _scene._newbie
	print("newbie_initial=", int(nb.get("completed", 0)), "/", int(nb.get("total", 0)),
		" current=", str(nb.get("current", {}).get("title", "")),
		" progress=", int(step0().get("progress", 0)), "/", int(step0().get("target", 0)),
		" exp_bar=", _scene.get_node("%ExpLabel").text,
		" goal=", _scene.get_node("%NextGoalLabel").text)
	await shot("verification_polish_01_newbie.png")

	_scene._grid.select_cell(Vector2i(0, 0))
	await process_frame
	_scene.get_node("%PlantBtn").pressed.emit()
	var planted: bool = await wait_until(func() -> bool:
		return str(_scene._grid.get_plot(Vector2i(0, 0)).get("state", "")) == "growing", 15.0)
	print("planted=", planted, " crops=", crops_count())
	await shot("verification_polish_02_planted.png")

	var ripe: bool = await wait_until(func() -> bool:
		var plot: Dictionary = _scene._grid.get_plot(Vector2i(0, 0))
		return not plot.is_empty() and _scene._plot_state(plot) == "ripe", 150.0)
	print("ripe=", ripe, " selection=", _scene.get_node("%SelectionLabel").text)
	await shot("verification_polish_03_ripe.png")

	# 等按钮可用再收获，避免与后台刷新撞车
	await wait_until(func() -> bool: return not _scene.get_node("%HarvestBtn").disabled, 10.0)
	_scene._grid.select_cell(Vector2i(0, 0))
	await process_frame
	_scene.get_node("%HarvestBtn").pressed.emit()
	var harvested: bool = await wait_until(func() -> bool:
		var plot: Dictionary = _scene._grid.get_plot(Vector2i(0, 0))
		return not plot.is_empty() and str(plot.get("state", "")) == "empty" and crops_count() == 0, 20.0)
	await wait_until(func() -> bool: return int(step0().get("progress", 0)) >= 1, 10.0)
	print("harvested=", harvested, " state=", _scene._grid.get_plot(Vector2i(0, 0)).get("state"),
		" crops_after=", crops_count(), " toast=", _scene.get_node("%Toast").text)
	print("newbie_step0_progress=", int(step0().get("progress", 0)), "/", int(step0().get("target", 0)),
		" exp_bar=", _scene.get_node("%ExpLabel").text)
	await shot("verification_polish_04_harvested.png")

	for i in 2:
		_scene.get_node("%RefreshBtn").pressed.emit()
		await create_timer(1.2).timeout
	print("crops_after_refresh=", crops_count(), " state=", _scene._grid.get_plot(Vector2i(0, 0)).get("state"))
	await shot("verification_polish_05_refresh_no_ghost.png")

	_scene.get_node("%InventoryBtn").pressed.emit()
	var inv := _scene.get_node("%InventoryPanel")
	var inv_loaded: bool = await wait_until(func() -> bool:
		return inv.visible and inv.get_node("%InvList").get_child_count() > 0, 12.0)
	print("inventory_loaded=", inv_loaded, " status=", inv.get_node("%InvStatus").text)
	await shot("verification_polish_06_inventory.png")

	var sold := false
	for row in inv.get_node("%InvList").get_children():
		var spin: SpinBox = null
		var button: Button = null
		for child in row.get_children():
			if child is SpinBox:
				spin = child
			elif child is Button:
				button = child
		if spin != null and button != null:
			button.pressed.emit()
			sold = await wait_until(func() -> bool:
				return inv.get_node("%InvStatus").text.contains("出售成功"), 12.0)
			break
	print("sold=", sold, " status=", inv.get_node("%InvStatus").text,
		" coins=", int(_scene._player.get("coins", 0)), " rows=", inv.get_node("%InvList").get_child_count(),
		" exp_bar=", _scene.get_node("%ExpLabel").text)
	await shot("verification_polish_07_sold.png")
	print("RESULT newbie=", int(_scene._newbie.get("completed", 0)), "/", int(_scene._newbie.get("total", 0)),
		" step0=", int(step0().get("progress", 0)), " crops=", crops_count())
	quit()
