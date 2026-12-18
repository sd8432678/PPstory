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
	_check("邻居列表 20 条", rows.size() == 20, "rows=%d | %s" % [rows.size(), status.text])
	_check("状态文案 20 位", "推荐 20 位邻居" in status.text, status.text)
	if rows.size() < 20:
		_report()
		quit(1)
		return
	var first_label := str(rows[0].get_child(0).text)
	var last_label := str(rows[19].get_child(0).text)
	_check("真实玩家在前、NPC 在后", "测试邻居" in first_label and ("老张" in last_label or "小满" in last_label or "阿福" in last_label),
		"first=%s last=%s" % [first_label, last_label])
	await _shot("s01_neighbors_top.png")

	var scroll: ScrollContainer = panel.get_node("Margin/VBox/Scroll")
	var buttons_row: Control = panel.get_node("Margin/VBox/Buttons")
	var scroll_rect := scroll.get_global_rect()
	var btn_rect := buttons_row.get_global_rect()
	_check("列表与底部按钮不重叠", not scroll_rect.intersects(btn_rect),
		"scroll=%s buttons=%s" % [str(scroll_rect), str(btn_rect)])
	var scrollable := scroll.get_v_scroll_bar().max_value > scroll_rect.size.y
	_check("列表可滚动", scrollable,
		"content=%.0f view=%.0f" % [scroll.get_v_scroll_bar().max_value, scroll_rect.size.y])

	scroll.scroll_vertical = int(scroll.get_v_scroll_bar().max_value)
	await create_timer(0.5).timeout
	var last_btn: Button = rows[19].get_child(1)
	var btn_global := last_btn.get_global_rect()
	var in_view := scroll_rect.encloses(btn_global)
	_check("滚到底后最后一位按钮完整可见", in_view,
		"last=%s btn=%s scroll=%s" % [last_label, str(btn_global), str(scroll_rect)])
	await _shot("s02_neighbors_bottom.png")

	last_btn.pressed.emit()
	var entered := await _wait_until(func() -> bool:
		return int(farm.get("_mode")) == 1 and str(farm.get("_neighbor_name")) != "", 15.0)
	await create_timer(0.5).timeout
	var top_bar: Label = farm.get_node("%PlayerLabel")
	_check("点击最后一位可进入对方农场", entered and "邻居" in top_bar.text,
		"mode=%s name=%s top=%s" % [farm.get("_mode"), farm.get("_neighbor_name"), top_bar.text])
	_check("进入的是列表最后一位", str(farm.get("_neighbor_name")) == last_label.split(" · ")[0],
		"clicked=%s entered=%s" % [last_label, farm.get("_neighbor_name")])
	await _shot("s03_neighbor_farm.png")

	_report()
	quit(0 if _fail == 0 else 1)

func _wait_until_scene(scene_name: String, timeout: float) -> Node:
	var start := Time.get_ticks_msec()
	while Time.get_ticks_msec() - start < int(timeout * 1000.0):
		if current_scene != null and current_scene.name == scene_name:
			return current_scene
		await create_timer(0.1).timeout
	return null

func _report() -> void:
	DirAccess.make_dir_recursive_absolute(OUT)
	var f := FileAccess.open(OUT.path_join("report.txt"), FileAccess.WRITE)
	if f != null:
		f.store_string("\n".join(_lines) + "\n")
		f.close()
	print("SUMMARY  pass=%d fail=%d" % [_pass, _fail])
