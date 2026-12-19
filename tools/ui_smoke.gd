extends SceneTree
## PPstory 客户端 UI 冒烟回归（1280×720）
## 由 tools/ui_smoke.sh 调起：登录真实服务端 → 农场 → 订单 → 商店 → 背包 → 弹窗 → Toast
## 输出：tools/out/smoke_*.png 截图 + report.txt 报告；有 FAIL 时退出码 1

const DEFAULT_OUT := "res://tools/out"
const WAIT_SECONDS := 20.0

var _pass := 0
var _fail := 0
var _lines: PackedStringArray = []
var _out_dir := DEFAULT_OUT
var _scene: Node = null

func _initialize() -> void:
	var env_out := OS.get_environment("PPSTORY_SMOKE_OUT").strip_edges()
	if env_out != "":
		_out_dir = env_out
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

func _wait_until(cond: Callable, timeout: float = WAIT_SECONDS) -> bool:
	var start := Time.get_ticks_msec()
	while Time.get_ticks_msec() - start < int(timeout * 1000.0):
		if cond.call():
			return true
		await create_timer(0.1).timeout
	return false

## 在控件树里找第一个包含指定文字的 Label，用于断言文案（倒计时等）
func _find_label(node: Node, needle: String) -> String:
	for child in node.get_children():
		if child is Label and needle in (child as Label).text:
			return (child as Label).text
		var found := _find_label(child, needle)
		if found != "":
			return found
	return ""

func _shot(name: String) -> void:
	if OS.get_environment("PPSTORY_SMOKE_SHOTS") == "0":
		return
	await process_frame
	await process_frame
	var img := root.get_texture().get_image()
	var err := img.save_png(_out_dir.path_join(name))
	_log("SHOT  %s（%s）" % [name, error_string(err)])

func _report() -> void:
	var path := _out_dir.path_join("report.txt")
	var f := FileAccess.open(path, FileAccess.WRITE)
	if f != null:
		f.store_string("\n".join(_lines) + "\n")
		f.close()
	_log("SUMMARY  pass=%d fail=%d  report=%s" % [_pass, _fail, path])

func _run() -> void:
	DirAccess.make_dir_recursive_absolute(_out_dir)
	_log("PPstory UI 冒烟 · Godot %s · 输出 %s" % [Engine.get_version_info().get("string", "?"), _out_dir])

	var api := OS.get_environment("PPSTORY_API_BASE_URL").strip_edges()
	var net := root.get_node("Net")
	_log("服务端：%s" % (api if api != "" else net.get("base_url")))

	# 1) 登录（每次新建游客账号，保证有初始种子/订单，不依赖历史数据）
	net.device_id = "ui-smoke-%d" % int(Time.get_unix_time_from_system())
	var login: Dictionary = await net.guest_login("UI回归")
	var logged_in := bool(login.get("ok", false))
	_check("登录", logged_in, str(login.get("msg", "")) if not logged_in else "account=" + str(net.get("token")).left(6) + "…")
	if not logged_in:
		_report()
		quit(1)
		return

	# 2) 农场主界面
	_scene = load("res://scenes/farm/farm.tscn").instantiate()
	root.add_child(_scene)
	var loaded := await _wait_until(func() -> bool:
		return not _scene.get("_farm").is_empty() and not _scene.get("_newbie").is_empty())
	_check("农场数据", loaded)
	await create_timer(0.3).timeout
	await _shot("smoke_01_farm.png")

	var top_bar: Label = _scene.get_node("%PlayerLabel")
	_check("顶栏玩家/等级", "Lv." in top_bar.text, top_bar.text)
	var step: Label = _scene.get_node("%NewbieStep")
	_check("新手引导步骤", step.text.strip_edges() != "", step.text)

	# 3) 订单
	_scene.get_node("%OrdersBtn").pressed.emit()
	var orders_panel: Control = _scene.get_node("%OrdersPanel")
	var orders: Control = orders_panel.get_node("%OrderList")
	var orders_ok := await _wait_until(func() -> bool: return orders.get_child_count() > 0)
	_check("订单列表", orders_ok, "行数 %d" % orders.get_child_count())
	var ttl_label := _find_label(orders, "剩 ")
	_check("订单剩余时间", ttl_label != "", ttl_label)
	await create_timer(0.3).timeout
	await _shot("smoke_02_orders.png")
	orders_panel.visible = false

	# 4) 种子商店
	_scene.get_node("%ShopBtn").pressed.emit()
	var shop_panel: Control = _scene.get_node("%SeedShopPanel")
	var seeds: Control = shop_panel.get_node("%SeedGrid")
	var shop_ok := await _wait_until(func() -> bool: return seeds.get_child_count() > 0)
	_check("种子商店", shop_ok, "种子 %d 种" % seeds.get_child_count())
	await create_timer(0.3).timeout
	await _shot("smoke_03_shop.png")
	shop_panel.visible = false

	# 5) 背包（12 格）
	_scene.get_node("%InventoryBtn").pressed.emit()
	var inv_panel: Control = _scene.get_node("%InventoryPanel")
	var slots: Control = inv_panel.get_node("%SlotLayer")
	var inv_ok := await _wait_until(func() -> bool: return slots.get_child_count() > 0)
	_check("背包格子", inv_ok and slots.get_child_count() == 12, "格数 %d" % slots.get_child_count())
	await create_timer(0.3).timeout
	await _shot("smoke_04_inventory.png")
	inv_panel.visible = false

	# 6) 解锁弹窗（含新增圆形关闭按钮）
	_scene._open_unlock_dialog({"index": 7, "required_level": 3, "unlock_cost": 120})
	await create_timer(0.3).timeout
	var unlock: Control = _scene.get_node("%UnlockPanel")
	_check("解锁弹窗", unlock.visible and unlock.get_node("%UnlockInfo").text.strip_edges() != "")
	await _shot("smoke_05_unlock.png")
	_scene.get_node("%UnlockCloseBtn").pressed.emit()
	await process_frame
	_check("弹窗关闭按钮", not unlock.visible)

	# 7) 邻居弹窗
	_scene.get_node("%NeighborBtn").pressed.emit()
	var neighbor_panel: Control = _scene.get_node("%NeighborPanel")
	var neighbors: Control = neighbor_panel.get_node("%NeighborList")
	var neighbor_ok := await _wait_until(func() -> bool: return neighbors.get_child_count() > 0)
	_check("邻居推荐", neighbor_ok, "推荐 %d 位" % neighbors.get_child_count())
	await create_timer(0.3).timeout
	await _shot("smoke_06_neighbor.png")
	var scroll: ScrollContainer = neighbor_panel.get_node("Margin/VBox/Scroll")
	var rows := neighbors.get_child_count()
	if rows > 8:
		var can_scroll := scroll.get_v_scroll_bar().max_value > scroll.size.y
		_check("邻居列表可滚动", can_scroll, "%d 项 / 可视 %.0f" % [rows, scroll.size.y])
	else:
		_check("邻居列表可滚动", true, "%d 项（不足一屏，无需滚动）" % rows)
	scroll.scroll_vertical = 100000
	await process_frame
	await process_frame
	await _shot("smoke_06b_neighbors_bottom.png")
	_scene.get_node("%NeighborCloseBtn").pressed.emit()
	await process_frame
	_check("邻居弹窗关闭", not neighbor_panel.visible)

	# 8) 播种：选中空地 → 种子选择弹窗（只列有库存的已解锁种子）
	var empty_cell := Vector2i(-1, -1)
	for cy in 4:
		for cx in 6:
			var cell := Vector2i(cx, cy)
			_scene.get_node("FarmGrid").select_cell(cell)
			var plot: Dictionary = _scene._selected_plot()
			if not plot.is_empty() and _scene._plot_state(plot) == "empty":
				empty_cell = cell
				break
		if empty_cell.x >= 0:
			break
	_check("存在可播种空地", empty_cell.x >= 0, str(empty_cell))
	await process_frame
	_scene.get_node("%PlantBtn").pressed.emit()
	var picker: Control = _scene.get_node("%SeedPicker")
	var options: Control = picker.get_node("%SeedOptions")
	var picker_ok := await _wait_until(func() -> bool: return picker.visible and options.get_child_count() > 0, 8.0)
	await create_timer(0.2).timeout
	await _shot("smoke_08_seed_picker.png")
	_check("种子选择弹窗", picker_ok, "可选 %d 种" % options.get_child_count())
	if picker_ok:
		(options.get_child(0) as Button).pressed.emit()
		await create_timer(1.0).timeout
		_check("按选中种子播种", not picker.visible, _scene.get_node("%SelectionLabel").text)

	# 9) 场景内文字（暗衬 + 奶白）
	_scene._toast("冒烟检查：场景与 UI 正常")
	await create_timer(0.2).timeout
	_check("Toast 暗衬", _scene.get_node("%ToastBox").visible)
	await _shot("smoke_07_toast.png")

	_report()
	quit(0 if _fail == 0 else 1)
