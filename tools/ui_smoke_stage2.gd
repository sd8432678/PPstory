extends SceneTree
## PPstory 阶段 2 部落面板 UI 冒烟（1280×720）
## 由 tools/ui_smoke_stage2.sh 调起：
##   1) 真实服务端：游客登录 → 农场 → 部落入口（未加入态）→ 5 个页签空态
##   2) Mock 已加入：大厅/成员/互助（次数+倒计时）/订单（状态+门槛）/仓库（容量+禁存）
##   3) C1 入口红点：有可交付订单时显示，打开面板后清除
## 输出：tools/out-stage2/s2_*.png + report.txt；有 FAIL 时退出码 1

const DEFAULT_OUT := "res://tools/out-stage2"
const WAIT_SECONDS := 20.0

var _pass := 0
var _fail := 0
var _lines: PackedStringArray = []
var _out_dir := DEFAULT_OUT
var _scene: Node = null
var _panel: Control = null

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

func _find_label(node: Node, needle: String) -> String:
	for child in node.get_children():
		if child is Label and needle in (child as Label).text:
			return (child as Label).text
		var found := _find_label(child, needle)
		if found != "":
			return found
	return ""

func _has_text(node: Node, needle: String) -> bool:
	return _find_label(node, needle) != ""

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

func _tab(index: int) -> void:
	await _panel.show_tab(index)
	await create_timer(0.35).timeout

func _run() -> void:
	DirAccess.make_dir_recursive_absolute(_out_dir)
	_log("PPstory 阶段 2 UI 冒烟 · Godot %s · 输出 %s" % [Engine.get_version_info().get("string", "?"), _out_dir])

	var api := OS.get_environment("PPSTORY_API_BASE_URL").strip_edges()
	var net := root.get_node("Net")
	var stage2 := root.get_node("Stage2")
	_log("服务端：%s" % (api if api != "" else net.get("base_url")))

	# 1) 真实服务端：新游客账号（未加入部落）
	net.device_id = "ui-s2-smoke-%d" % int(Time.get_unix_time_from_system())
	var login: Dictionary = await net.guest_login("S2回归")
	var logged_in := bool(login.get("ok", false))
	_check("登录", logged_in, str(login.get("msg", "")) if not logged_in else "token=" + str(net.get("token")).left(6) + "…")
	if not logged_in:
		_report()
		quit(1)
		return

	_scene = load("res://scenes/farm/farm.tscn").instantiate()
	root.add_child(_scene)
	var loaded := await _wait_until(func() -> bool: return not _scene.get("_farm").is_empty())
	_check("农场数据", loaded)
	await create_timer(0.3).timeout
	var size := root.get_texture().get_image().get_size()
	_check("分辨率 1280×720", size == Vector2i(1280, 720), str(size))
	_check("C1 部落入口存在", _scene.get_node("%TribeBtn") != null, "按钮「部落」")
	_check("未加入时入口无红点", not _scene.get_node("%TribeDot").visible)
	await _shot("s2_01_farm_entry.png")

	_scene.get_node("%TribeBtn").pressed.emit()
	_panel = _scene.get_node("%TribePanel")
	var opened := await _wait_until(func() -> bool: return _panel.visible)
	_check("部落面板打开", opened)
	# 真实 staging 首次请求较慢，等大厅内容真正渲染后再断言，避免截到「加载中…」
	var lobby_loaded := await _wait_until(func() -> bool: return _has_text(_panel, "创建部落"), 8.0)
	if not lobby_loaded:
		await create_timer(0.3).timeout
	_check("大厅未加入态", _has_text(_panel, "尚未加入部落"), _find_label(_panel, "尚未加入部落"))
	_check("大厅创建/加入入口", lobby_loaded, "创建部落卡片")
	await _shot("s2_02_lobby_unjoined.png")

	await _tab(1)
	_check("互助面板未加入空态", _has_text(_panel, "尚未加入部落"))
	await _shot("s2_03_aid_unjoined.png")
	await _tab(2)
	_check("成员面板未加入空态", _has_text(_panel, "尚未加入部落"))
	await _shot("s2_04_members_unjoined.png")
	await _tab(3)
	_check("仓库面板未加入空态", _has_text(_panel, "尚未加入部落"))
	await _shot("s2_05_warehouse_unjoined.png")
	await _tab(4)
	_check("订单面板未加入空态", _has_text(_panel, "尚未加入部落"))
	await _shot("s2_06_orders_unjoined.png")
	await _tab(0)
	_panel.get_node("%CloseBtn").pressed.emit()
	await create_timer(0.3).timeout
	_check("面板关闭", not _panel.visible)

	# 2) Mock 已加入：五个页签 + 红点
	stage2.set_mock_scenario("joined")
	await _panel.open()
	var joined := await _wait_until(func() -> bool: return _has_text(_panel, "麦田守望"), 10.0)
	_check("大厅已加入态", joined, _find_label(_panel, "麦田守望"))
	_check("大厅等级与 TP", _has_text(_panel, "Lv.3") and _has_text(_panel, "TP 1,450"),
		_find_label(_panel, "TP "))
	_check("大厅成员数与激活状态", _has_text(_panel, "成员 5 / 10") and _has_text(_panel, "互助已激活"))
	_check("大厅权益：帮收/帮浇/守夜/仓库", _has_text(_panel, "每日帮收") and _has_text(_panel, "5 次"))
	await _shot("s2_07_lobby_joined.png")

	await _tab(2)
	_check("成员列表 5 人", _has_text(_panel, "阿禾") and _has_text(_panel, "小穗"), _find_label(_panel, "成员列表"))
	_check("成员身份与在线状态", _has_text(_panel, "族长") and _has_text(_panel, "在线"))
	await _shot("s2_08_members.png")

	await _tab(1)
	_check("互助次数徽章", _has_text(_panel, "帮收 2/5") and _has_text(_panel, "帮浇 1/4")
		and _has_text(_panel, "守夜 0/1") and _has_text(_panel, "互助 XP 18/30"),
		_find_label(_panel, "帮收 "))
	_check("互助倒计时（服务端剩余时间）", _has_text(_panel, "剩"), _find_label(_panel, "剩"))
	await _shot("s2_09_aid.png")

	await _tab(4)
	_check("订单需求展示", _has_text(_panel, "需求：小麦 ×120"), _find_label(_panel, "需求："))
	_check("订单状态：进行中/已结算", _has_text(_panel, "进行中") and _has_text(_panel, "已结算"))
	_check("3 人门槛提示", _has_text(_panel, "计入贡献人数") and _has_text(_panel, "至少 3 人"),
		_find_label(_panel, "计入贡献人数"))
	_check("本周订单数", _has_text(_panel, "本周 3 单"))
	await _shot("s2_10_orders.png")

	await _tab(3)
	_check("仓库容量 35/200", _has_text(_panel, "35 / 200 格"), _find_label(_panel, "格"))
	_check("仓库禁存说明", _has_text(_panel, "仅可存取作物"))
	_check("仓库物品与日志", _has_text(_panel, "小麦 ×25") and _has_text(_panel, "存取日志"))
	await _shot("s2_11_warehouse.png")

	await _tab(0)
	_panel.get_node("%CloseBtn").pressed.emit()
	await create_timer(0.3).timeout
	await _scene._refresh_tribe_dot()
	await create_timer(0.2).timeout
	_check("C1 红点：有可交付订单时显示", _scene.get_node("%TribeDot").visible)
	await _shot("s2_12_red_dot.png")
	_scene.get_node("%TribeBtn").pressed.emit()
	await create_timer(0.3).timeout
	_check("C1 红点：打开面板后清除", not _scene.get_node("%TribeDot").visible)
	await _shot("s2_13_red_dot_cleared.png")
	_panel.get_node("%CloseBtn").pressed.emit()
	await create_timer(0.2).timeout

	# 3) Mock 未加入（与真实未加入态对齐）
	stage2.set_mock_scenario("none")
	await _panel.open()
	await _wait_until(func() -> bool: return _has_text(_panel, "尚未加入部落"), 10.0)
	_check("Mock 未加入态", _has_text(_panel, "尚未加入部落"))
	await _shot("s2_14_lobby_none.png")
	_panel.get_node("%CloseBtn").pressed.emit()
	stage2.reset_mock()
	stage2.use_real_backend()

	_report()
	quit(0 if _fail == 0 else 1)
