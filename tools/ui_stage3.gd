extends SceneTree
## 阶段 3 客户端验收：七视口截图 + 24 格点击断言 + 订单滚动三项截图
## 用法（每个视口一次进程）：
##   PPSTORY_VP=1280x720 PPSTORY_SHOT_DIR=/abs/out PPSTORY_MODE=all \
##   PPSTORY_API_BASE_URL=http://127.0.0.1:18086 \
##   godot --path . -s res://tools/ui_stage3.gd
## 说明：点击走 Input.warp_mouse + InputEventMouseButton 真实事件，和玩家点击同一条路径；
## 输出 report-<vp>.txt / farm-<vp>.png / orders-<vp>-{top,mid,bottom}.png

const DEFAULT_VP := "1280x720"

var _pass := 0
var _fail := 0
var _lines: PackedStringArray = []
var _out_dir := "user://stage3"
var _vp := Vector2i(1280, 720)
var _scene: Node = null
var _grid: Node2D = null
var _sub: SubViewport = null

func _initialize() -> void:
	var env_vp := OS.get_environment("PPSTORY_VP").strip_edges()
	if env_vp != "":
		var parts := env_vp.split("x")
		if parts.size() == 2:
			_vp = Vector2i(int(parts[0]), int(parts[1]))
	var env_out := OS.get_environment("PPSTORY_SHOT_DIR").strip_edges()
	if env_out != "":
		_out_dir = env_out
	DirAccess.make_dir_recursive_absolute(_out_dir)
	root.size = _vp
	_run.call_deferred()

func _log(text: String) -> void:
	print(text)
	_lines.append(text)

func _check(name: String, ok: bool, detail: String = "") -> void:
	if ok:
		_pass += 1
		_log("PASS  %s%s" % [name, "" if detail == "" else "  · " + detail])
	else:
		_fail += 1
		_log("FAIL  %s%s" % [name, "" if detail == "" else "  · " + detail])

func _shot(name: String) -> void:
	await process_frame
	await process_frame
	var img: Image = _sub.get_texture().get_image() if _sub != null else root.get_texture().get_image()
	var path := _out_dir.path_join(name)
	var err := img.save_png(path)
	_log("SHOT  %s（%dx%d，%s）" % [path, img.get_width(), img.get_height(), error_string(err)])

func _click(pos: Vector2) -> void:
	Input.warp_mouse(pos)
	await process_frame
	await process_frame
	var down := InputEventMouseButton.new()
	down.button_index = MOUSE_BUTTON_LEFT
	down.pressed = true
	down.position = pos
	down.global_position = pos
	Input.parse_input_event(down)
	await process_frame
	var up := InputEventMouseButton.new()
	up.button_index = MOUSE_BUTTON_LEFT
	up.pressed = false
	up.position = pos
	up.global_position = pos
	Input.parse_input_event(up)
	await process_frame

func _wait_until(cond: Callable, timeout: float = 15.0) -> bool:
	var start := Time.get_ticks_msec()
	while Time.get_ticks_msec() - start < int(timeout * 1000.0):
		if cond.call():
			return true
		await create_timer(0.1).timeout
	return false

func _run() -> void:
	var vp_name := "%dx%d" % [_vp.x, _vp.y]
	_log("== PPstory 阶段 3 客户端验收 · %s · Godot %s ==" % [
		vp_name, Engine.get_version_info().get("string", "?")])
	var net := root.get_node("Net")
	var api := OS.get_environment("PPSTORY_API_BASE_URL").strip_edges()
	if api != "":
		net.set_base_url(api)
	var device := OS.get_environment("PPSTORY_DEVICE_ID").strip_edges()
	if device == "":
		device = "stage3-%d" % int(Time.get_unix_time_from_system())
	net.device_id = device
	var login: Dictionary = await net.guest_login("验收员")
	_check("登录", bool(login.get("ok", false)), str(login.get("msg", "")) if not bool(login.get("ok", false)) else "device=" + device)
	if not bool(login.get("ok", false)):
		_report(vp_name)
		quit(1)
		return

	_scene = load("res://scenes/farm/farm.tscn").instantiate()
	if OS.get_environment("PPSTORY_SUBVIEWPORT") == "1":
		# 窗口超过 X11 屏幕时用 SubViewport 精确出图；输入改走等价路径（select_cell）
		_sub = SubViewport.new()
		_sub.size = _vp
		_sub.render_target_update_mode = SubViewport.UPDATE_ALWAYS
		_sub.disable_3d = true
		root.add_child(_sub)
		_sub.add_child(_scene)
	else:
		root.size = _vp
		root.add_child(_scene)
	var loaded := await _wait_until(func() -> bool: return not _scene.get("_farm").is_empty())
	_check("农场数据", loaded)
	await create_timer(0.4).timeout
	_grid = _scene.get_node("FarmGrid")
	_log("VP root=%s window=%s viewport=%s" % [
		root.size, DisplayServer.window_get_size(), _scene.get_viewport_rect().size])
	_log_camera()
	# 横屏任务卡展开拍一张；竖屏默认折叠（展开会压住田板）
	if _vp.x >= _vp.y:
		_scene._set_newbie_collapsed(false, false)
	await create_timer(0.3).timeout
	await _shot("farm-%s.png" % vp_name)
	if OS.get_environment("PPSTORY_EXTRA") == "1":
		_scene._set_newbie_collapsed(true, false)
		await create_timer(0.3).timeout
		await _shot("farm-collapsed-%s.png" % vp_name)
		_scene._set_newbie_collapsed(false, false)
		await process_frame
	if OS.get_environment("PPSTORY_GUIDE") == "1":
		await _guide_states(vp_name)

	var mode := OS.get_environment("PPSTORY_MODE").strip_edges()
	if mode == "" or mode == "all" or mode == "farm":
		await _click_all_cells(vp_name)
	if mode == "" or mode == "all" or mode == "orders":
		await _orders_shots(vp_name)
	if mode == "steal":
		await _steal_test(vp_name)
	if mode == "events":
		await _events_test(vp_name)
	_report(vp_name)
	quit(0 if _fail == 0 else 1)

## 24 格逐格点击：真实鼠标事件；断言 selected 与点击位置一致、已解锁格不显示「未解锁」
func _click_all_cells(vp_name: String) -> void:
	var mismatch := 0
	var locked_bad := 0
	var rows: PackedStringArray = []
	var direct := _sub != null
	if not direct:
		# 首击可能因窗口尚未获得焦点而丢失，先热一次
		await _click(Vector2(4, 4))
		await create_timer(0.2).timeout
	for y in 4:
		for x in 6:
			var cell := Vector2i(x, y)
			var expected_index := y * 6 + x + 1
			var pos: Vector2 = _grid.get_global_transform_with_canvas() * _grid.cell_center(cell)
			if direct:
				# SubViewport：X11 无法把光标移出屏幕，走与点击共用的 select_cell 等价路径
				_grid.select_cell(cell, false, false)
				await process_frame
			else:
				if pos.x < 0.0 or pos.y < 0.0 or pos.x >= _vp.x or pos.y >= _vp.y:
					rows.append("cell(%d,%d) plot#%d SKIP 屏幕外 %s" % [x, y, expected_index, pos])
					mismatch += 1
					continue
				await _click(pos)
			await create_timer(0.05).timeout
			# 偶发首击被窗口焦点/上一帧弹窗吞掉：弹窗先关掉，再补一次真实点击
			var unlock_now: Control = _scene.get_node("%UnlockPanel")
			if unlock_now.visible:
				_scene.get_node("%UnlockCloseBtn").pressed.emit()
				await process_frame
			var selected: Vector2i = _grid.selected_cell()
			if selected != cell and not direct:
				await _click(pos)
				await create_timer(0.05).timeout
				selected = _grid.selected_cell()
			var label: String = _scene.get_node("%SelectionLabel").text
			var got_index := selected.y * 6 + selected.x + 1
			var plot: Dictionary = _grid.get_plot(cell)
			var unlocked := bool(plot.get("unlocked", true))
			var ok := selected == cell and label.contains("#%d" % expected_index)
			if not ok:
				mismatch += 1
			if unlocked and label.contains("未解锁"):
				locked_bad += 1
				ok = false
			rows.append("cell(%d,%d) plot#%d selected=(%d,%d)#%d unlocked=%s label=%s %s%s" % [
				x, y, expected_index, selected.x, selected.y, got_index, unlocked, label,
				"OK" if ok else "BAD", "（等价路径）" if direct else "（鼠标事件）"])
			# 锁定格点击会弹出解锁确认框，点掉以免挡住下一次点击
			var unlock_panel: Control = _scene.get_node("%UnlockPanel")
			if unlock_panel.visible:
				_scene.get_node("%UnlockCloseBtn").pressed.emit()
				await process_frame
	for row in rows:
		_log("CLICK " + row)
	_check("24/24 点击索引一致", mismatch == 0, "mismatch=%d" % mismatch)
	_check("已解锁格不出现「未解锁」", locked_bad == 0, "bad=%d" % locked_bad)
	await _shot("farm-selected-%s.png" % vp_name)

## 订单面板：默认 / 中段 / 滚到底 三张；检查标题、行高、图标尺寸与状态行
func _orders_shots(vp_name: String) -> void:
	_scene.get_node("%OrdersBtn").pressed.emit()
	await process_frame
	await process_frame
	_scene.get_node("%ToastBox").visible = false
	var panel: Control = _scene.get_node("%OrdersPanel")
	var opened := await _wait_until(func() -> bool: return panel.visible)
	_check("订单面板打开", opened)
	await create_timer(0.6).timeout
	var scroll: ScrollContainer = panel.get_node("Panel/Scroll")
	var list: VBoxContainer = panel.get_node("%OrderList")
	var title: Label = panel.get_node("Panel/Title")
	var status: Label = panel.get_node("%OrderStatus")
	_check("订单标题不超框", title.size.x <= 166.0 + 1.0 and title.text.length() <= 3, "title=%s size=%.0f" % [title.text, title.size.x])
	var rows := list.get_children()
	var order_rows: Array = []
	for row_any in rows:
		var row: Control = row_any
		if is_equal_approx(row.custom_minimum_size.y, 89.0):
			order_rows.append(row)
	_log("ORDER rows=%d order_rows=%d scroll_max=%d page=%d status=%s" % [
		rows.size(), order_rows.size(), int(scroll.get_v_scroll_bar().max_value), int(scroll.size.y), status.text])
	var expect_orders := int(OS.get_environment("PPSTORY_EXPECT_ORDERS"))
	if expect_orders > 0:
		_check("订单行数 ≥ %d" % expect_orders, order_rows.size() >= expect_orders, "order_rows=%d" % order_rows.size())
	else:
		_log("ORDER 行数 %d（staging 默认 3 槽）" % order_rows.size())
	var fixed := true
	var icon_ok := true
	for row_any in order_rows:
		var row: Control = row_any
		if not is_equal_approx(row.size.y, 89.0):
			fixed = false
		for child in row.get_children():
			if child is TextureRect:
				var icon := child as TextureRect
				if icon.size.x <= 0.0 or icon.size.x > 44.0 or icon.size.y > 48.0:
					icon_ok = false
	_check("订单行高固定（89px）", fixed, "order_rows=%d" % order_rows.size())
	_check("图标不随行拉伸", icon_ok)
	_check("底部状态行不截断", not status.clip_text or status.size.x >= 200.0, status.text.replace("\n", " / "))
	await _shot("orders-%s-1-top.png" % vp_name)
	var bar := scroll.get_v_scroll_bar()
	var max_scroll := maxi(int(bar.max_value - scroll.size.y), 0)
	scroll.scroll_vertical = max_scroll / 2
	await create_timer(0.3).timeout
	await _shot("orders-%s-2-mid.png" % vp_name)
	scroll.scroll_vertical = max_scroll
	await create_timer(0.3).timeout
	await _shot("orders-%s-3-bottom.png" % vp_name)

	# 交付 2 单（真实按钮点击），把「已交付」分组也造出来；面板刷新会重建行，每次重新找按钮
	if OS.get_environment("PPSTORY_QUICK") != "1":
		var delivered := 0
		while delivered < 2:
			var button := _first_button(list, "交付")
			if button == null:
				break
			button.pressed.emit()
			delivered += 1
			await create_timer(1.6).timeout
		_check("交付 2 单", delivered == 2, "delivered=%d" % delivered)
		await create_timer(0.5).timeout
		scroll.scroll_vertical = 0
		await _shot("orders-%s-4-delivered.png" % vp_name)

		# 等 TTL 到期（staging/本地测试实例 TTL 很短），过期分组由客户端记忆保留
		var waited := 0.0
		while waited < 200.0:
			if _find_label(list, "已过期") != "":
				break
			await create_timer(2.0).timeout
			waited += 2.0
		scroll.scroll_vertical = maxi(int(scroll.get_v_scroll_bar().max_value - scroll.size.y), 0)
		await create_timer(0.5).timeout
		await _shot("orders-%s-5-expired.png" % vp_name)
		_log("ORDER 过期等待 %.0fs status=%s" % [waited, status.text])
	var after: Vector2i = _grid.selected_cell()
	_log("ORDER 滚动后选中状态 selected=(%d,%d)" % [after.x, after.y])
	panel.visible = false

func _first_button(node: Node, text: String) -> Button:
	for child in node.get_children():
		if not is_instance_valid(child):
			continue
		if child is Button and (child as Button).text == text:
			return child as Button
		var found := _first_button(child, text)
		if found != null:
			return found
	return null

func _find_label(node: Node, needle: String) -> String:
	for child in node.get_children():
		if child is Label and needle in (child as Label).text:
			return (child as Label).text
		var found := _find_label(child, needle)
		if found != "":
			return found
	return ""

## 真实生长事件：进入邻居农场 → 标记/气泡/按钮 → 一键处理
func _events_test(vp_name: String) -> void:
	var target_id := OS.get_environment("PPSTORY_TARGET_ID").strip_edges()
	if target_id == "":
		return
	_scene._on_neighbor_chosen({"id": target_id, "name": "邻居"})
	var entered := await _wait_until(func() -> bool:
		return int(_scene.get("_mode")) == 1 and str(_scene.get("_farm").get("player", {}).get("id", "")) == target_id, 12.0)
	_check("进入邻居农场", entered)
	await create_timer(0.5).timeout
	_scene.get_node("%ToastBox").visible = false
	var water: Array = _grid.call("event_cells", "water")
	var pest: Array = _grid.call("event_cells", "pest")
	_log("EVENT 真实事件：浇水 %d 块 · 除虫 %d 块" % [water.size(), pest.size()])
	_check("事件标记驱动按钮", (water.size() > 0) == _scene.get_node("%WaterBtn").visible)
	await _shot("events-%s-real.png" % vp_name)
	if pest.size() > 0:
		_scene.get_node("%PestBtn").pressed.emit()
	elif water.size() > 0:
		_scene.get_node("%WaterBtn").pressed.emit()
	await _wait_until(func() -> bool: return not bool(_scene.get("_busy")), 15.0)
	await create_timer(0.5).timeout
	_log("EVENT 处理结果：%s" % _scene.get_node("%Toast").text)
	_check("一键照顾有结果", _scene.get_node("%Toast").text.contains("处理"), _scene.get_node("%Toast").text)
	await _shot("events-%s-done.png" % vp_name)

## 串门：一键偷菜前后对比；可注入生长事件做 UI 验证（服务端事件接口未上线）
func _steal_test(vp_name: String) -> void:
	var net := root.get_node("Net")
	var my_id := str(net.player.get("id", ""))
	var players: Dictionary = await net.fetch_players()
	var target_id := OS.get_environment("PPSTORY_TARGET_ID").strip_edges()
	var target_name := "指定邻居"
	if target_id == "" and bool(players.get("ok", false)):
		var data: Dictionary = players.get("data", {}) if typeof(players.get("data", {})) == TYPE_DICTIONARY else {}
		for item_any in data.get("items", []):
			if typeof(item_any) != TYPE_DICTIONARY:
				continue
			var item: Dictionary = item_any
			if str(item.get("id", "")) != "" and str(item.get("id", "")) != my_id:
				target_id = str(item.get("id", ""))
				target_name = str(item.get("name", "邻居"))
				break
	_check("找到邻居", target_id != "", target_id)
	if target_id == "":
		return
	_scene._on_neighbor_chosen({"id": target_id, "name": target_name})
	var entered := await _wait_until(func() -> bool:
		return int(_scene.get("_mode")) == 1 and str(_scene.get("_farm").get("player", {}).get("id", "")) == target_id, 12.0)
	_check("进入邻居农场", entered)
	await create_timer(0.5).timeout
	_scene.get_node("%ToastBox").visible = false
	var targets: Array = _scene.call("_stealable_plots")
	var cap: int = _scene.call("_steal_cap", targets.size())
	_log("STEAL 可偷 %d 块 · 本次上限 %d · 按钮=%s" % [
		targets.size(), cap, _scene.get_node("%StealAllBtn").text])
	_check("一键偷菜按钮按上限显示", _scene.get_node("%StealAllBtn").visible and cap > 0,
		_scene.get_node("%StealAllBtn").text)
	await _shot("steal-%s-before.png" % vp_name)
	_scene.get_node("%StealAllBtn").pressed.emit()
	await _wait_until(func() -> bool: return not bool(_scene.get("_busy")), 30.0)
	await create_timer(0.6).timeout
	_log("STEAL 结果 toast=%s" % _scene.get_node("%Toast").text)
	_check("一键偷菜给汇总", _scene.get_node("%Toast").text.contains("偷到"), _scene.get_node("%Toast").text)
	await _shot("steal-%s-after.png" % vp_name)

	if OS.get_environment("PPSTORY_EVENTS") == "1":
		# 服务端事件字段未上线：本地注入 needs_water/needs_pest 验证标记、气泡与按钮显隐
		var farm: Dictionary = _scene.get("_farm")
		var plots: Array = farm.get("plots", [])
		var now := int(root.get_node("Net").server_now_ms())
		var injected := 0
		for i in mini(plots.size(), 6):
			var plot: Dictionary = plots[i]
			if not bool(plot.get("unlocked", true)):
				continue
			if injected == 0:
				plot["needs_water"] = true
				plot["event_type"] = "water"
				plot["event_expires_at"] = now + 180000
			elif injected == 1:
				plot["needs_pest"] = true
				plot["event_type"] = "pest"
				plot["event_expires_at"] = now + 120000
			elif injected == 2:
				plot["needs_water"] = true
				plot["event_type"] = "water"
				plot["event_expires_at"] = now + 300000
			else:
				break
			injected += 1
		_scene.get_node("FarmGrid").render_farm(farm)
		_scene.call("_update_action_bar")
		await create_timer(0.4).timeout
		_log("EVENT 注入 %d 块；浇水按钮=%s 除虫按钮=%s" % [
			injected, _scene.get_node("%WaterBtn").visible, _scene.get_node("%PestBtn").visible])
		_check("有需求才显示一键浇水", _scene.get_node("%WaterBtn").visible)
		_check("有需求才显示一键除虫", _scene.get_node("%PestBtn").visible)
		await _shot("events-%s.png" % vp_name)
		_scene.get_node("%WaterBtn").pressed.emit()
		await _wait_until(func() -> bool: return not bool(_scene.get("_busy")), 15.0)
		await create_timer(0.4).timeout
		_log("EVENT 一键浇水返回：%s" % _scene.get_node("%Toast").text)

## 新手链第二阶段（8–16 步）与完成隐藏：注入服务端形状的 16 步数据验证 UI
func _guide_states(vp_name: String) -> void:
	var steps: Array = []
	for i in 16:
		var done := i < 11
		steps.append({
			"id": "q%d" % (i + 1),
			"title": ["收获 3 次小麦", "播种 6 块", "出售 10 个产物", "完成 1 个订单",
				"累计收获 12 次小麦", "播种胡萝卜", "收获 3 次胡萝卜", "一键收获 6 块",
				"卖出 40 个作物", "解锁第 7 块", "完成 2 个订单", "收货 6 个胡萝卜",
				"处理 1 次生长事件", "偷菜 1 次", "帮邻居浇水/除虫", "累计收获 25 次"][i],
			"type": "harvest_count",
			"target": 6 if i == 7 else 1,
			"progress": 6 if done else (2 if i == 11 else 0),
			"done": done,
			"xp": 0,
			"coins": [40, 60, 100, 80, 0, 40, 30, 30, 120][i] if i < 9 else 0,
		})
	var daily: Array = [
		{"key": "harvest", "title": "收获 12 个作物", "progress": 7, "target": 12, "done": false},
		{"key": "order", "title": "完成 2 个订单", "progress": 1, "target": 2, "done": false},
		{"key": "social", "title": "社交 1 次", "progress": 1, "target": 1, "done": true},
	]
	_scene.set("_newbie", {
		"enabled": true, "total": 16, "completed": 11, "current": steps[11],
		"steps": steps, "daily": daily, "done_at": int(Time.get_unix_time_from_system()),
	})
	_scene.call("_update_newbie_ui")
	_scene.get_node("%NewbiePanel").visible = true
	await create_timer(0.4).timeout
	await _shot("guide-steps-%s.png" % vp_name)
	# 全部完成：面板收起，只剩右下角悬浮入口
	var finished: Array = steps.duplicate(true)
	for step_any in finished:
		(step_any as Dictionary)["done"] = true
		(step_any as Dictionary)["progress"] = (step_any as Dictionary)["target"]
	_scene.set("_newbie", {
		"enabled": true, "total": 16, "completed": 16, "current": {},
		"steps": finished, "daily": daily, "done_at": int(Time.get_unix_time_from_system()),
	})
	_scene.call("_update_newbie_ui")
	_scene.call("_apply_guide_visibility")
	await create_timer(0.4).timeout
	var panel: Control = _scene.get_node("%NewbiePanel")
	var fab: Control = _scene.get_node("%NewbieFab")
	_check("引导完成后隐藏面板", not panel.visible)
	_check("引导完成后保留小入口", fab.visible)
	await _shot("guide-complete-%s.png" % vp_name)
	fab.pressed.emit()
	await create_timer(0.4).timeout
	_check("点小入口可重新展开", panel.visible)
	await _shot("guide-reopened-%s.png" % vp_name)

## 相机与田四角实测：给美术回报「竖屏可视区世界坐标范围 + 田在竖屏里的实际四角」
func _log_camera() -> void:
	var cam: Camera2D = _scene.get_node("Camera2D")
	var zoom := cam.zoom.x
	var viewport_size: Vector2 = _scene.get_viewport_rect().size
	var top_left := cam.position - viewport_size * 0.5 / zoom
	var bottom_right := cam.position + viewport_size * 0.5 / zoom
	_log("CAMERA zoom=%.4f pos=(%.2f,%.2f) visible_world=(%.2f,%.2f)-(%.2f,%.2f)" % [
		zoom, cam.position.x, cam.position.y, top_left.x, top_left.y, bottom_right.x, bottom_right.y])
	var corners: Dictionary = _grid.call("measured_corners")
	for key in ["near_left", "near_right", "far_left", "far_right"]:
		var point: Vector2 = corners.get(key, Vector2.ZERO)
		var screen := (point - cam.position) * zoom + viewport_size * 0.5
		_log("FIELD %s world=(%.2f,%.2f) screen=(%.1f,%.1f)" % [
			key, point.x, point.y, screen.x, screen.y])
	var bbox: Rect2 = corners.get("bbox", Rect2())
	_log("FIELD bbox world=(%.2f,%.2f) size=(%.2f,%.2f)" % [bbox.position.x, bbox.position.y, bbox.size.x, bbox.size.y])

func _report(vp_name: String) -> void:
	var path := _out_dir.path_join("report-%s.txt" % vp_name)
	var f := FileAccess.open(path, FileAccess.WRITE)
	if f != null:
		f.store_string("\n".join(_lines) + "\n")
		f.close()
	_log("SUMMARY %s pass=%d fail=%d report=%s" % [vp_name, _pass, _fail, path])
