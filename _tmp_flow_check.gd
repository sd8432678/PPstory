extends SceneTree
## 真实服务端联调驱动脚本（临时，不提交）
## 用真实 UI 走：登录 → 农场 6/18 → 锁定地块弹窗 → 播种 → 成熟 → 收获 → 订单交付 → 偷菜 → WS 推送

var _failures: int = 0
var _passes: int = 0
var _ws_events: Array[String] = []
var _ws_frames: Array[String] = []
var _scene: Node = null

func _initialize() -> void:
	_run.call_deferred()

func check(label: String, ok: bool, detail: String = "") -> void:
	if ok:
		_passes += 1
		print("PASS  ", label, ("  | " + detail) if detail != "" else "")
	else:
		_failures += 1
		print("FAIL  ", label, ("  | " + detail) if detail != "" else "")

func wait_until(cond: Callable, timeout: float) -> bool:
	var start := Time.get_ticks_msec()
	while Time.get_ticks_msec() - start < int(timeout * 1000.0):
		if cond.call():
			return true
		await create_timer(0.05).timeout
	return false

func shot(name: String) -> void:
	await process_frame
	await process_frame
	var image := root.get_texture().get_image()
	var path := "res://docs/" + name
	var err := image.save_png(path)
	print("SHOT  ", path, " -> ", error_string(err))

func _run() -> void:
	await process_frame
	var net := root.get_node("Net")
	var ws := root.get_node("Ws")
	ws.ws_event.connect(func(type: String, _data: Dictionary) -> void:
		_ws_events.append(type)
	)

	print("SERVER=", net.base_url, " DEVICE=", net.device_id)
	var login: Dictionary = await net.guest_login("联调小麦")
	check("游客登录", bool(login.get("ok", false)), str(login.get("msg", "")))
	if not bool(login.get("ok", false)):
		_finish()
		return

	ws.connect_ws()
	check("WS 建连中", ws.status_text() != "WS 未连接", ws.status_text())
	check("WS hello 收到 account_id", await wait_until(func() -> bool: return ws.account_id != "", 8.0), ws.account_id)
	check("WS 已连接", await wait_until(func() -> bool: return ws.is_open(), 8.0), ws.status_text())

	_scene = load("res://scenes/farm/farm.tscn").instantiate()
	root.add_child(_scene)
	check("农场加载", await wait_until(func() -> bool: return not _scene._farm.is_empty(), 15.0))
	await create_timer(0.6).timeout

	var farm: Dictionary = _scene._farm
	var plots: Array = farm.get("plots", [])
	var locked := 0
	for p in plots:
		if not bool(p.get("unlocked", true)):
			locked += 1
	check("农场总格数 24", plots.size() == 24, "size=%d" % plots.size())
	check("解锁 6 格", int(farm.get("plot_count", 0)) == 6, "plot_count=%d" % int(farm.get("plot_count", 0)))
	check("锁定 18 格", locked == 18, "locked=%d" % locked)
	var locked_plot: Dictionary = _scene._grid.get_plot(Vector2i(2, 1))
	check("第 7 块锁定且带真实解锁字段", not bool(locked_plot.get("unlocked", true))
		and int(locked_plot.get("required_level", 0)) == 3
		and int(locked_plot.get("unlock_cost", 0)) == 300,
		"required_level=%d unlock_cost=%d" % [int(locked_plot.get("required_level", 0)), int(locked_plot.get("unlock_cost", 0))])
	await shot("verification_real_01_farm_locked.png")

	# 锁定地块 → 解锁弹窗（真实 required_level / unlock_cost）
	_scene._grid.select_cell(Vector2i(2, 1))
	await create_timer(0.3).timeout
	var unlock_panel: Control = _scene.get_node("%UnlockPanel")
	var unlock_info: Label = _scene.get_node("%UnlockInfo")
	var unlock_confirm: Button = _scene.get_node("%UnlockConfirmBtn")
	check("点击锁定地块弹出解锁弹窗", unlock_panel.visible)
	check("弹窗展示真实等级与价格", unlock_info.text.contains("Lv.3") and unlock_info.text.contains("300"), unlock_info.text)
	check("等级不足时购买按钮置灰", unlock_confirm.disabled, str(unlock_confirm.disabled))
	await shot("verification_real_02_unlock_dialog.png")
	_scene.get_node("%UnlockCancelBtn").pressed.emit()
	await create_timer(0.2).timeout

	# 播种 → 倒计时（server_time）
	_scene._grid.select_cell(Vector2i(0, 0))
	await create_timer(0.2).timeout
	var plant_btn: Button = _scene.get_node("%PlantBtn")
	check("空地播种按钮可用", not plant_btn.disabled)
	plant_btn.pressed.emit()
	check("播种成功（growing）", await wait_until(func() -> bool:
		return _scene._plot_state(_scene._grid.get_plot(Vector2i(0, 0))) == "growing", 10.0))
	await create_timer(1.2).timeout
	var remain: int = _scene._remain_seconds(_scene._grid.get_plot(Vector2i(0, 0)))
	var selection_label: Label = _scene.get_node("%SelectionLabel")
	check("倒计时按 server_time 计算", remain > 0 and remain <= 20, "remain=%d" % remain)
	check("操作栏显示剩余秒数", selection_label.text.contains("剩"), selection_label.text)
	await shot("verification_real_03_planted_countdown.png")

	# 成熟
	check("等待成熟（≤25s）", await wait_until(func() -> bool:
		return _scene._plot_state(_scene._grid.get_plot(Vector2i(0, 0))) == "ripe", 25.0))
	await create_timer(0.4).timeout
	var harvest_btn: Button = _scene.get_node("%HarvestBtn")
	check("成熟后收获按钮可用", not harvest_btn.disabled)
	await shot("verification_real_04_ripe.png")

	harvest_btn.pressed.emit()
	check("收获成功", await wait_until(func() -> bool:
		return str(_scene.get_node("%Toast").text).begins_with("收获成功"), 10.0), str(_scene.get_node("%Toast").text))
	check("收获后地块清空", _scene._plot_state(_scene._grid.get_plot(Vector2i(0, 0))) == "empty")
	await shot("verification_real_05_harvested.png")

	# 订单交付
	_scene.get_node("%OrdersBtn").pressed.emit()
	await wait_until(func() -> bool: return _scene.get_node("%OrdersPanel").visible, 3.0)
	await create_timer(1.5).timeout
	await shot("verification_real_06_orders.png")
	var coins_before: int = int(_scene._player.get("coins", 0))
	var delivered := 0
	for i in 3:
		var panel: Node = _scene.get_node("%OrdersPanel")
		var button: Button = _find_enabled_deliver(panel)
		if button == null:
			break
		var before := int(_scene._player.get("coins", 0))
		button.pressed.emit()
		var ok: bool = await wait_until(func() -> bool:
			return int(_scene._player.get("coins", 0)) > before, 12.0)
		check("订单交付 #%d 成功" % (i + 1), ok)
		if ok:
			delivered += 1
		await create_timer(1.2).timeout
	await shot("verification_real_07_order_delivered.png")
	check("订单交付累计 %d 单" % delivered, delivered >= 1, "delivered=%d" % delivered)
	check("交付后金币增加", int(_scene._player.get("coins", 0)) > coins_before,
		"%d -> %d" % [coins_before, int(_scene._player.get("coins", 0))])
	var orders_panel: Node = _scene.get_node("%OrdersPanel")
	orders_panel.visible = false

	# 解锁尝试（金币够、等级不够 → 服务端 1003；客户端按钮仍按条件置灰）
	_scene._grid.select_cell(Vector2i(2, 1))
	await create_timer(0.3).timeout
	check("解锁弹窗刷新金币", _scene.get_node("%UnlockWallet").text.contains(str(int(_scene._player.get("coins", 0)))),
		_scene.get_node("%UnlockWallet").text)
	await shot("verification_real_08_unlock_blocked_by_level.png")
	_scene.get_node("%UnlockCancelBtn").pressed.emit()

	# 邻居偷菜
	var neighbor_id: String = OS.get_environment("PPSTORY_NEIGHBOR_ID")
	_scene.get_node("%NeighborBtn").pressed.emit()
	await create_timer(0.3).timeout
	_scene.get_node("%NeighborEdit").text = neighbor_id
	_scene.get_node("%NeighborPanel").visible = true
	_scene.get_node("%LoadNeighborBtn").pressed.emit()
	check("进入邻居农场", await wait_until(func() -> bool: return _scene._mode == 1, 12.0))
	await create_timer(0.6).timeout
	var steal_target := _find_stealable(_scene._farm)
	check("邻居存在可偷地块", not steal_target.is_empty(), str(steal_target))
	if not steal_target.is_empty():
		_scene._grid.select_cell(Vector2i(int(steal_target.get("x", 0)), int(steal_target.get("y", 0))))
		await create_timer(0.3).timeout
		var steal_btn: Button = _scene.get_node("%StealBtn")
		check("偷菜按钮可用", not steal_btn.disabled)
		steal_btn.pressed.emit()
		check("偷菜成功", await wait_until(func() -> bool:
			return str(_scene.get_node("%Toast").text).begins_with("偷菜成功"), 12.0), str(_scene.get_node("%Toast").text))
		await shot("verification_real_09_steal.png")
	_scene.get_node("%BackBtn").pressed.emit()
	await create_timer(1.0).timeout

	# WS 推送验证
	check("WS 收到推送事件", _ws_events.size() > 0, "events=%s" % str(_ws_events))
	check("推送包含 farm.updated", _ws_events.has("farm.updated"), str(_ws_events))
	check("WS 仍在线", ws.is_open(), ws.status_text())
	await shot("verification_real_10_ws_events.png")

	print("---- WS 事件序列：", str(_ws_events))
	_finish()

func _find_enabled_deliver(panel: Node) -> Button:
	var list := panel.get_node("%OrderList")
	for row in list.get_children():
		for child in row.get_children():
			if child is Button and not (child as Button).disabled:
				return child as Button
	return null

func _find_stealable(farm: Dictionary) -> Dictionary:
	for plot_any in farm.get("plots", []):
		if typeof(plot_any) != TYPE_DICTIONARY:
			continue
		var plot: Dictionary = plot_any
		if str(plot.get("state", "")) == "ripe" and bool(plot.get("stealable", false)) and not bool(plot.get("already_stolen", false)):
			return plot
	return {}

func _finish() -> void:
	print("==== 结果：PASS=%d FAIL=%d ====" % [_passes, _failures])
	quit(1 if _failures > 0 else 0)
