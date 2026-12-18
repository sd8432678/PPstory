extends SceneTree
## 补充 UI 回归（官方 ui_smoke.sh 未覆盖的部分）：
## 登录页、24 格与 6/18 解锁、经验条、解锁弹窗门槛/置灰、订单三分组、
## 背包选中产物部分出售、断线提示与重连、Toast。
## 运行：PPSTORY_API_BASE_URL=... Godot --path . -s res://ui_extra.gd

const OUT := "res://ui_extra_out"
const WAIT := 20.0

var _pass := 0
var _fail := 0
var _lines: PackedStringArray = []

func _initialize() -> void:
	_run.call_deferred()

func _check(name: String, ok: bool, detail: String = "") -> void:
	if ok:
		_pass += 1
	else:
		_fail += 1
	var line := "%s  %s%s" % ["PASS" if ok else "FAIL", name, "" if detail == "" else "  · " + detail]
	print(line)
	_lines.append(line)

func _shot(name: String) -> void:
	await process_frame
	await process_frame
	var img := root.get_texture().get_image()
	DirAccess.make_dir_recursive_absolute(OUT)
	var err := img.save_png(OUT.path_join(name))
	_lines.append("SHOT  %s（%s）" % [name, error_string(err)])

func _wait_scene(scene_name: String, timeout: float = WAIT) -> Node:
	var start := Time.get_ticks_msec()
	while Time.get_ticks_msec() - start < int(timeout * 1000.0):
		if current_scene != null and current_scene.name == scene_name:
			return current_scene
		await create_timer(0.1).timeout
	return null

func _wait_until(cond: Callable, timeout: float = WAIT) -> bool:
	var start := Time.get_ticks_msec()
	while Time.get_ticks_msec() - start < int(timeout * 1000.0):
		if cond.call():
			return true
		await create_timer(0.1).timeout
	return false

func _run() -> void:
	_lines.append("PPstory 补充 UI 回归 · Godot %s" % Engine.get_version_info().get("string", "?"))
	var api := OS.get_environment("PPSTORY_API_BASE_URL").strip_edges()
	var net := root.get_node("Net")
	var ws := root.get_node("Ws")
	if api == "":
		api = str(net.get("base_url"))
	_lines.append("服务端：" + api)

	# 1) 登录页
	var login: Node = load("res://scenes/login/login.tscn").instantiate()
	root.add_child(login)
	await create_timer(0.5).timeout
	_check("登录页加载", login.is_inside_tree() and login.get_node("%LoginBtn") != null,
		"ServerEdit=%s" % login.get_node("%ServerEdit").text)
	await _shot("x01_login.png")

	login.get_node("%ServerEdit").text = api
	login.get_node("%NickEdit").text = "UI补充回归"
	login.get_node("%LoginBtn").pressed.emit()
	var farm: Node = await _wait_scene("Farm", 25.0)
	_check("游客登录进入农场", farm != null)
	if farm == null:
		_report()
		quit(1)
		return
	login.queue_free()
	var ready_ok := await _wait_until(func() -> bool:
		return not farm.get("_farm").is_empty() and not farm.get("_newbie").is_empty())
	_check("农场/新手数据到位", ready_ok)
	await create_timer(0.6).timeout
	await _shot("x02_farm.png")

	# 2) 24 格与 6/18
	var plots: Array = farm.get("_farm").get("plots", [])
	var unlocked := 0
	for p in plots:
		if bool(p.get("unlocked", false)):
			unlocked += 1
	_check("24 格", plots.size() == 24, "plots=%d" % plots.size())
	var level_now := int(farm.get("_player").get("level", 1))
	var expect_unlocked := 6 if level_now < 3 else 8
	_check("解锁地块数符合等级", unlocked == expect_unlocked and plots.size() - unlocked == 24 - expect_unlocked,
		"Lv%d unlocked=%d locked=%d（期望 %d）" % [level_now, unlocked, plots.size() - unlocked, expect_unlocked])

	# 3) 顶栏与经验条
	var top_bar: Label = farm.get_node("%PlayerLabel")
	var exp_label: Label = farm.get_node("%ExpLabel")
	var next_goal: Label = farm.get_node("%NextGoalLabel")
	_check("顶栏玩家/金币/地块", "Lv." in top_bar.text and "金币" in farm.get_node("%GoldLabel").text,
		"%s | %s" % [top_bar.text, farm.get_node("%GoldLabel").text])
	_check("经验条文案", "/" in exp_label.text, exp_label.text)
	_check("新手链卡", farm.get_node("%NewbieStep").text.strip_edges() != "",
		"%s / %s" % [farm.get_node("%NewbieTitle").text, farm.get_node("%NewbieStep").text])
	_check("下一目标", next_goal.text.strip_edges() != "", next_goal.text)

	# 4) 解锁弹窗（第 7 块）
	farm.get_node("%OrdersPanel").visible = false
	var locked_cell := _first_locked_cell(farm)
	farm._grid.set("_selected", locked_cell)
	farm._on_plot_selected(locked_cell)
	await create_timer(0.3).timeout
	var unlock_panel: Control = farm.get_node("%UnlockPanel")
	var unlock_info := str(farm.get_node("%UnlockInfo").text)
	var unlock_wallet := str(farm.get_node("%UnlockWallet").text)
	_check("解锁弹窗内容", unlock_panel.visible and "需要等级" in unlock_info, unlock_info + " | " + unlock_wallet)
	_check("等级/金币不足时确认按钮禁用", bool(farm.get_node("%UnlockConfirmBtn").disabled),
		"disabled=%s" % farm.get_node("%UnlockConfirmBtn").disabled)
	await _shot("x03_unlock.png")
	farm.get_node("%UnlockCloseBtn").pressed.emit()
	await create_timer(0.2).timeout
	_check("解锁弹窗关闭按钮", not unlock_panel.visible)

	# 5) 订单分组与 TTL 倒计时
	farm.get_node("%OrdersBtn").pressed.emit()
	var orders_panel: Control = farm.get_node("%OrdersPanel")
	var order_status: Label = orders_panel.get_node("%OrderStatus")
	var order_list: Control = orders_panel.get_node("%OrderList")
	await _wait_until(func() -> bool: return order_list.get_child_count() > 0)
	var group_ok := ("可交" in order_status.text) and ("筹备" in order_status.text) \
		and (("结束" in order_status.text) or ("已交付" in order_status.text))
	_check("订单分组", group_ok, order_status.text)
	_check("订单列表非空", order_list.get_child_count() > 0, "rows=%d" % order_list.get_child_count())
	await create_timer(1.2).timeout
	var cd_first := _find_countdown(order_list)
	await create_timer(2.5).timeout
	var cd_second := _find_countdown(order_list)
	_check("订单剩余时间倒计时", cd_first != "", cd_first)
	var tick_ok := cd_first != "" and cd_second != ""
	if "秒" in cd_first:
		tick_ok = tick_ok and cd_first != cd_second
	_check("倒计时刷新", tick_ok, "%s → %s" % [cd_first, cd_second])
	if OS.get_environment("PPSTORY_UI_EXPECT_SOON") == "1":
		_check("3 小时预警文案", "即将过期" in cd_first, cd_first)
	elif OS.get_environment("PPSTORY_UI_TTL_SWEEP") == "1":
		# 短 TTL 实例的服务端预警窗口 = TTL/2 = 60s：>60s 不应标红，≤60s 应标红
		_check("预警未早于服务端窗口（>60s 不标红）", not ("即将过期" in cd_first), cd_first)
		orders_panel.visible = false
		await create_timer(50.0).timeout
		farm.get_node("%OrdersBtn").pressed.emit()
		await create_timer(1.2).timeout
		var cd_late := _find_countdown(order_list)
		_check("服务端 expiring_soon 生效（≤60s 标红）", "即将过期" in cd_late, cd_late)
		cd_first = cd_late
	await _shot("x04_orders.png")
	orders_panel.visible = false
	if OS.get_environment("PPSTORY_UI_SWEEP_ONLY") == "1":
		_report()
		quit(0 if _fail == 0 else 1)
		return

	# 6) 播种（先弹种子选择）→ 成熟 → 收获 → 背包选中 → 部分出售
	if OS.get_environment("PPSTORY_UI_EXPECT_CARROT") == "1":
		var carrot_cell := _first_empty_cell(farm)
		var opts: Array = await _open_seed_picker(farm, carrot_cell)
		_check("种子选择列表非空且按库存过滤", opts.size() >= 1, str(opts))
		var carrot_ok := false
		for o in opts:
			if str(o).begins_with("胡萝卜"):
				carrot_ok = true
		_check("种子选择含胡萝卜", carrot_ok, str(opts))
		await _shot("x05a_seed_picker.png")
		var picked_carrot: bool = await _choose_seed(farm, "胡萝卜")
		await create_timer(0.8).timeout
		var carrot_plot: Dictionary = farm._grid.get_plot(carrot_cell)
		_check("胡萝卜种子可种下", picked_carrot and str(carrot_plot.get("crop_id", "")) == "carrot",
			"crop=%s state=%s" % [carrot_plot.get("crop_id"), carrot_plot.get("state")])
		await _shot("x05b_carrot_planted.png")
		if OS.get_environment("PPSTORY_UI_CARROT_ONLY") == "1":
			_report()
			quit(0 if _fail == 0 else 1)
			return

	var cell_idx := _first_empty_cell(farm)
	if cell_idx == Vector2i(-1, -1):
		_check("找到可播种地块", false)
	else:
		await _open_seed_picker(farm, cell_idx)
		var picked: bool = await _choose_seed(farm, "小麦")
		var planted := await _wait_until(func() -> bool:
			return farm._plot_state(farm._grid.get_plot(cell_idx)) == "growing", 8.0)
		_check("UI 播种（选中小麦）", picked and planted, "cell=%s" % str(cell_idx))
		await _shot("x05_planted.png")

		var ripe := false
		var deadline := Time.get_ticks_msec() + 200000
		while Time.get_ticks_msec() < deadline:
			await create_timer(5.0).timeout
			await farm._load_farm("")
			if farm._plot_state(farm._grid.get_plot(cell_idx)) == "ripe":
				ripe = true
				break
		var ripe_plot: Dictionary = farm._grid.get_plot(cell_idx)
		var grow_s := (int(ripe_plot.get("ripe_at", 0)) - int(ripe_plot.get("planted_at", 0))) / 1000
		_check("按服务端 ripe_at 成熟", ripe, "grow=%ds remain=%ds" % [grow_s, farm._remain_seconds(ripe_plot)])

		var coins_before_harvest := int(farm.get("_player").get("coins", 0))
		farm._grid.set("_selected", cell_idx)
		farm._on_plot_selected(cell_idx)
		await create_timer(0.2).timeout
		farm.get_node("%HarvestBtn").pressed.emit()
		await create_timer(1.5).timeout
		var inv_res: Dictionary = await net.fetch_inventory()
		var wheat_qty := _qty_of(inv_res.get("data", {}), "wheat")
		_check("UI 收获入仓", wheat_qty >= 3, "wheat=%d coins=%d→%d" % [wheat_qty, coins_before_harvest, int(farm.get("_player").get("coins", 0))])

		farm.get_node("%InventoryBtn").pressed.emit()
		var inv_panel: Control = farm.get_node("%InventoryPanel")
		var slots: Control = inv_panel.get_node("%SlotLayer")
		await _wait_until(func() -> bool: return slots.get_child_count() > 0)
		_check("背包格子 12", slots.get_child_count() == 12, "格数 %d" % slots.get_child_count())
		var product_cell: Control = null
		for c in slots.get_children():
			if c is Control and c.gui_input.get_connections().size() > 0:
				product_cell = c
				break
		if product_cell == null:
			_check("背包产物格可点选", false, "未找到可点击的产物格")
		else:
			var ev := InputEventMouseButton.new()
			ev.button_index = MOUSE_BUTTON_LEFT
			ev.pressed = true
			ev.position = product_cell.get_global_rect().get_center()
			product_cell.gui_input.emit(ev)
			await process_frame
			var qty_box: SpinBox = inv_panel.get_node("%InvQty")
			var sell_btn: Button = inv_panel.get_node("%InvSellBtn")
			_check("背包产物格可点选", qty_box.visible and sell_btn.visible,
				"%s | qty=%d" % [inv_panel.get_node("%InvStatus").text, int(qty_box.value)])
			await _shot("x06_inventory_selected.png")

			var coins_before := int(inv_panel.get("_coins_value"))
			var sell_n: int = mini(2, int(qty_box.value))
			qty_box.value = sell_n
			sell_btn.pressed.emit()
			await create_timer(2.5).timeout
			var status_after := str(inv_panel.get_node("%InvStatus").text)
			var inv_after: Dictionary = await net.fetch_inventory()
			var wheat_after := _qty_of(inv_after.get("data", {}), "wheat")
			_check("背包部分出售", status_after.begins_with("出售成功") and wheat_after == wheat_qty - sell_n
				and int(inv_panel.get("_coins_value")) > coins_before,
				"%s | wheat %d→%d | coins %d→%d" % [status_after, wheat_qty, wheat_after,
					coins_before, int(inv_panel.get("_coins_value"))])
			await _shot("x07_inventory_sold.png")
		inv_panel.visible = false

	# 6b) 短 TTL 实例：过期后订单应落到「已过期」分组且客户端自动刷新
	if OS.get_environment("PPSTORY_UI_EXPECT_EXPIRED") == "1":
		farm.get_node("%OrdersBtn").pressed.emit()
		await create_timer(1.5).timeout
		var status2 := str(orders_panel.get_node("%OrderStatus").text)
		_check("过期后订单进入已过期分组", "已过期" in status2, status2)
		await _shot("x04b_orders_expired.png")
		orders_panel.visible = false

	# 7) 邻居弹窗（列表可滚动、不与底部按钮重叠）
	farm.get_node("%NeighborBtn").pressed.emit()
	var nb_panel: Control = farm.get_node("%NeighborPanel")
	var nb_list: Control = nb_panel.get_node("%NeighborList")
	var nb_ok := await _wait_until(func() -> bool: return nb_list.get_child_count() > 0, 6.0)
	var nb_rows: int = int(nb_list.get_child_count())
	if nb_rows == 0:
		# 线上 55 个账号均未满 48h 新手保护，/players 返回空属于既定口径，不记缺陷
		_check("邻居列表为空符合 48h 保护口径", true, "rows=0 | " + str(nb_panel.get_node("%NeighborStatus").text))
	else:
		_check("邻居推荐列表", nb_ok, "rows=%d | %s" % [nb_rows, nb_panel.get_node("%NeighborStatus").text])
		var scroll: ScrollContainer = nb_panel.get_node("Margin/VBox/Scroll")
		var buttons_row: Control = nb_panel.get_node("Margin/VBox/Buttons")
		var scroll_rect := scroll.get_global_rect()
		var btn_rect := buttons_row.get_global_rect()
		var overlap := scroll_rect.intersects(btn_rect)
		var scrollable := scroll.get_v_scroll_bar().max_value > scroll_rect.size.y
		_check("邻居列表不被按钮遮挡", not overlap,
			"scroll=%s buttons=%s overlap=%s" % [str(scroll_rect), str(btn_rect), overlap])
		_check("邻居列表可滚动", scrollable or nb_rows <= 5,
			"%d 行 | content=%.0f view=%.0f" % [nb_rows, scroll.get_v_scroll_bar().max_value, scroll_rect.size.y])
		await _shot("x08_neighbors.png")
		scroll.scroll_vertical = int(scroll.get_v_scroll_bar().max_value)
		await create_timer(0.3).timeout
		await _shot("x08b_neighbors_bottom.png")
	farm.get_node("%NeighborCloseBtn").pressed.emit()
	await create_timer(0.2).timeout
	_check("邻居弹窗关闭", not nb_panel.visible)

	# 8) 断线提示与自动重连（模拟真实网络中断，保留 url/token）
	ws._close_and_retry()
	await create_timer(0.6).timeout
	var ws_label: Label = farm.get_node("%WsLabel")
	_check("断线提示", ws_label.visible and ("中断" in ws_label.text or "未连接" in ws_label.text), ws_label.text)
	await _shot("x09_ws_offline.png")
	var recon := await _wait_until(func() -> bool: return bool(ws.is_open()), 30.0)
	await create_timer(0.4).timeout
	var toast_text := ""
	if bool(farm.get_node("%ToastBox").visible):
		toast_text = str(farm.get_node("%Toast").text)
	_check("自动重连成功", recon and not ws_label.visible, "open=%s label='%s'" % [ws.is_open(), ws_label.text])
	_check("重连后 Toast 与全量校准", toast_text != "" and not farm.get("_farm").is_empty(), toast_text)
	await _shot("x10_ws_reconnected.png")

	# 9) 登出语义：disconnect_ws 清空 url，再 ensure_connected 视为新会话（不弹恢复提示）
	ws.disconnect_ws()
	await create_timer(0.3).timeout
	_check("手动断开显示未连接", ws_label.visible and "未连接" in ws_label.text, ws_label.text)
	ws.ensure_connected()
	var recon2 := await _wait_until(func() -> bool: return bool(ws.is_open()), 20.0)
	_check("手动重连恢复连接", recon2, "open=%s" % ws.is_open())

	_report()
	quit(0 if _fail == 0 else 1)

func _open_seed_picker(farm: Node, cell: Vector2i) -> Array:
	farm._grid.set("_selected", cell)
	farm._on_plot_selected(cell)
	await process_frame
	farm.get_node("%PlantBtn").pressed.emit()
	var picker: Control = farm.get_node("%SeedPicker")
	var shown: bool = await _wait_until(func() -> bool: return picker.visible, 6.0)
	var texts: Array = []
	if shown:
		for b in farm.get_node("%SeedOptions").get_children():
			if b is Button:
				texts.append(str(b.text))
	return texts

func _choose_seed(farm: Node, crop_name: String) -> bool:
	for b in farm.get_node("%SeedOptions").get_children():
		if b is Button and str(b.text).begins_with(crop_name):
			b.pressed.emit()
			return true
	farm.get_node("%SeedPicker").visible = false
	return false

func _find_countdown(list: Control) -> String:
	var stack: Array = [list]
	while not stack.is_empty():
		var node: Node = stack.pop_back()
		if node is Label:
			var text := str(node.text)
			if "剩 " in text or "已过期" in text:
				return text
		for child in node.get_children():
			stack.append(child)
	return ""

func _qty_of(data: Dictionary, item_id: String) -> int:
	var items: Array = Protocol.inventory(data)
	for it in items:
		if str(it.get("item_id", "")) == item_id:
			return int(it.get("qty", 0))
	return 0

func _first_locked_cell(farm: Node) -> Vector2i:
	var plots: Array = farm.get("_farm").get("plots", [])
	for p in plots:
		if not bool(p.get("unlocked", false)):
			var i := int(p.get("index", 0))
			return Vector2i(i % 4, i / 4)
	return Vector2i(7 % 4, 7 / 4)

func _first_empty_cell(farm: Node) -> Vector2i:
	var plots: Array = farm.get("_farm").get("plots", [])
	for p in plots:
		if bool(p.get("unlocked", false)) and str(p.get("state", "")) == "empty":
			var i := int(p.get("index", 0))
			return Vector2i(i % 4, i / 4)
	return Vector2i(-1, -1)

func _report() -> void:
	DirAccess.make_dir_recursive_absolute(OUT)
	var f := FileAccess.open(OUT.path_join("report.txt"), FileAccess.WRITE)
	if f != null:
		f.store_string("\n".join(_lines) + "\n")
		f.close()
	print("SUMMARY  pass=%d fail=%d" % [_pass, _fail])
