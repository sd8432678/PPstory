extends SceneTree
## 邻居 20 条滚动验收：滚到最后一位、底部不被「换一批」遮挡、点击可进入对方农场。
## 运行：PPSTORY_API_BASE_URL=http://127.0.0.1:19080 Godot --path . -s res://ui_scroll.gd

const OUT := "res://ui_scroll_out"
const WAIT := 25.0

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
	DirAccess.make_dir_recursive_absolute(OUT)
	var err := root.get_texture().get_image().save_png(OUT.path_join(name))
	_lines.append("SHOT  %s（%s）" % [name, error_string(err)])

func _wait_until(cond: Callable, timeout: float = WAIT) -> bool:
	var start := Time.get_ticks_msec()
	while Time.get_ticks_msec() - start < int(timeout * 1000.0):
		if cond.call():
			return true
		await create_timer(0.1).timeout
	return false

func _run() -> void:
	var api := OS.get_environment("PPSTORY_API_BASE_URL").strip_edges()
	if api == "":
		api = str(root.get_node("Net").get("base_url"))
	_lines.append("邻居 20 条滚动验收 · 服务端 %s" % api)

	var login: Node = load("res://scenes/login/login.tscn").instantiate()
	root.add_child(login)
	await create_timer(0.4).timeout
	login.get_node("%ServerEdit").text = api
	login.get_node("%NickEdit").text = "滚动验收"
	login.get_node("%LoginBtn").pressed.emit()
	var farm: Node = await _wait_until_scene("Farm", 25.0)
	_check("游客登录进入农场", farm != null)
	if farm == null:
		_report()
		quit(1)
		return
	login.queue_free()
	await _wait_until(func() -> bool: return not farm.get("_farm").is_empty())

	farm.get_node("%NeighborBtn").pressed.emit()
	var panel: Control = farm.get_node("%NeighborPanel")
	var list: Control = farm.get_node("%NeighborList")
	var status: Label = farm.get_node("%NeighborStatus")
	await _wait_until(func() -> bool: return list.get_child_count() > 5, 15.0)
	await create_timer(0.4).timeout

	var rows: Array = []
	for child in list.get_children():
		if child is HBoxContainer and child.get_child_count() >= 2:
			rows.append(child)
	var expect_rows := int(OS.get_environment("PPSTORY_EXPECT_ROWS")) if OS.get_environment("PPSTORY_EXPECT_ROWS") != "" else 20
	_check("邻居列表条数", rows.size() == expect_rows, "rows=%d（期望 %d）| %s" % [rows.size(), expect_rows, status.text])
	if rows.size() < 3:
		_report()
		quit(1)
		return
	var last_row: Control = rows[rows.size() - 1]
	var last_label := str(last_row.get_child(0).text)
	var first_label := str(rows[0].get_child(0).text)
	_check("最后一位是 NPC 农场", "老张" in last_label or "小满" in last_label or "阿福" in last_label,
		"first=%s last=%s" % [first_label, last_label])
	await _shot("s01_neighbors_top.png")

	var scroll: ScrollContainer = panel.get_node("Margin/VBox/Scroll")
	var buttons_row: Control = panel.get_node("Margin/VBox/Buttons")
	var scroll_rect := scroll.get_global_rect()
	var btn_rect := buttons_row.get_global_rect()
	_check("列表与底部按钮不重叠", not scroll_rect.intersects(btn_rect),
		"scroll=%s buttons=%s" % [str(scroll_rect), str(btn_rect)])
	var scrollable := scroll.get_v_scroll_bar().max_value > scroll_rect.size.y
	_check("列表可滚动", scrollable or rows.size() < 6,
		"rows=%d content=%.0f view=%.0f" % [rows.size(), scroll.get_v_scroll_bar().max_value, scroll_rect.size.y])

	scroll.scroll_vertical = int(scroll.get_v_scroll_bar().max_value)
	await create_timer(0.5).timeout
	var last_btn: Button = last_row.get_child(1)
	var btn_global := last_btn.get_global_rect()
	var in_view := scroll_rect.encloses(btn_global)
	_check("滚到底后最后一位按钮完整可见", in_view,
		"last=%s btn=%s scroll=%s" % [last_label, str(btn_global), str(scroll_rect)])
	await _shot("s02_neighbors_bottom.png")

	var last_name := last_label.split(" · ")[0]
	last_btn.pressed.emit()
	var entered := await _wait_until(func() -> bool:
		return int(farm.get("_mode")) == 1 and str(farm.get("_neighbor_name")) != "", 15.0)
	var top_bar: Label = farm.get_node("%PlayerLabel")
	var npc_toast := await _wait_toast(farm, "已进入")
	_check("点击最后一位可进入对方农场", entered and "邻居" in top_bar.text,
		"mode=%s name=%s top=%s" % [farm.get("_mode"), farm.get("_neighbor_name"), top_bar.text])
	_check("进入的是列表最后一位", str(farm.get("_neighbor_name")) == last_label.split(" · ")[0],
		"clicked=%s entered=%s" % [last_label, farm.get("_neighbor_name")])
	_check("C-6 进入 NPC 农场提示不重复", npc_toast == "已进入 " + last_name,
		"toast=「%s」 期望「已进入 %s」" % [npc_toast, last_name])
	await _shot("s03_neighbor_farm.png")

	# 返回自己农场，再点一位真实玩家，验证非「农场」结尾名称仍补「的农场」
	# 真实玩家分支：直接调 _on_neighbor_chosen（列表里已无真实玩家，账号被清理）
	var real_id := OS.get_environment("PPSTORY_REAL_ID").strip_edges()
	if real_id != "":
		farm.get_node("HUD/Root/ActionBar/Margin/VBox/Buttons/BackBtn").pressed.emit()
		await _wait_until(func() -> bool: return int(farm.get("_mode")) == 0, 10.0)
		farm._on_neighbor_chosen({"id": real_id, "name": "测试邻居X"})
		var entered2 := await _wait_until(func() -> bool:
			return int(farm.get("_mode")) == 1 and str(farm.get("_neighbor_name")) != "", 15.0)
		var real_toast := await _wait_toast(farm, "已进入 测试邻居X")
		_check("进入真实玩家农场提示正常", entered2 and real_toast == "已进入 测试邻居X 的农场",
			"toast=「%s」" % real_toast)
		await _shot("s04_real_farm_toast.png")

	_report()
	quit(0 if _fail == 0 else 1)

func _wait_until_scene(scene_name: String, timeout: float) -> Node:
	var start := Time.get_ticks_msec()
	while Time.get_ticks_msec() - start < int(timeout * 1000.0):
		if current_scene != null and current_scene.name == scene_name:
			return current_scene
		await create_timer(0.1).timeout
	return null

func _wait_toast(farm: Node, prefix: String) -> String:
	var box: Control = _find(farm, "ToastBox")
	var label: Label = _find(farm, "Toast")
	for i in range(60):
		if box != null and box.visible and label != null and str(label.text).begins_with(prefix):
			return str(label.text)
		await create_timer(0.05).timeout
	return str(label.text) if label != null else ""

func _find(node: Node, target: String) -> Node:
	if node.name == target:
		return node
	for child in node.get_children():
		var hit := _find(child, target)
		if hit != null:
			return hit
	return null

func _report() -> void:
	DirAccess.make_dir_recursive_absolute(OUT)
	var f := FileAccess.open(OUT.path_join("report.txt"), FileAccess.WRITE)
	if f != null:
		f.store_string("\n".join(_lines) + "\n")
		f.close()
	print("SUMMARY  pass=%d fail=%d" % [_pass, _fail])
