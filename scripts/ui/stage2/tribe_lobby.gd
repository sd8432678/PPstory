extends VBoxContainer
## 部落大厅（C2）：未加入（创建 / 加入列表）与已加入（TP、等级、权益、成员数）
## A 批仅使用 Stage2Mock 数据；所有数值展示均来自接口返回，不在本地推导结算。

signal tribe_changed

var _body: VBoxContainer
var _status: Label

func _ready() -> void:
	var scroll := ScrollContainer.new()
	scroll.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	scroll.size_flags_vertical = Control.SIZE_EXPAND_FILL
	scroll.horizontal_scroll_mode = ScrollContainer.SCROLL_MODE_DISABLED
	scroll.vertical_scroll_mode = ScrollContainer.SCROLL_MODE_AUTO
	add_child(scroll)
	_body = Stage2Ui.vbox(10)
	_body.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	scroll.add_child(_body)
	_status = Stage2Ui.wrapped_label("", &"RowNote", 13, Stage2Ui.MUTED)
	add_child(_status)

func refresh() -> void:
	Stage2Ui.clear(_body)
	_status.text = "加载中…"
	var result: Dictionary = await Stage2.fetch_tribe()
	if not bool(result.get("ok", false)):
		_status.text = "加载失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
		return
	var data: Dictionary = result.get("data", {})
	if bool(data.get("in_tribe", false)):
		_render_joined(data)
	else:
		await _render_unjoined(data)

# ---------------------------------------------------------------- 已加入

func _render_joined(data: Dictionary) -> void:
	var tribe: Dictionary = data.get("tribe", {})
	var player: Dictionary = data.get("player", {})
	var benefits: Dictionary = tribe.get("benefits", {})
	var my_role := str(tribe.get("my_role", "member"))
	var level := int(tribe.get("level", 1))
	var active := bool(tribe.get("active", false))
	var member_count := int(tribe.get("member_count", 0))
	var max_members := int(tribe.get("max_members", 10))

	var overview := Stage2Ui.card()
	var box := Stage2Ui.vbox(8)
	var head := Stage2Ui.hbox(10)
	head.add_child(Stage2Ui.label(str(tribe.get("name", "部落")), &"RowTitle", 20, Stage2Ui.DARK))
	head.add_child(Stage2Ui.badge("标签 %s" % str(tribe.get("tag", "")), Stage2Ui.MUTED_BG, Stage2Ui.DARK))
	head.add_child(Stage2Ui.badge("Lv.%d" % level, Stage2Ui.BRASS, Stage2Ui.DARK))
	if active:
		head.add_child(Stage2Ui.badge("互助已激活", Stage2Ui.GREEN, Stage2Ui.CREAM))
	else:
		head.add_child(Stage2Ui.badge("互助未激活（需 3 人）", Stage2Ui.RED, Stage2Ui.CREAM))
	head.add_child(Stage2Ui.spacer())
	head.add_child(Stage2Ui.badge("我的身份：%s" % ("族长" if my_role == "leader" else "成员"), Stage2Ui.MUTED_BG, Stage2Ui.DARK))
	box.add_child(head)
	box.add_child(Stage2Ui.label("成员 %d / %d · 部落贡献（TP）只增不减，成员退出不扣 TP" % [member_count, max_members], &"RowNote", 13, Stage2Ui.MUTED))

	var tp := int(tribe.get("contribution_points", 0))
	var next_points: Variant = tribe.get("next_level_points", null)
	var tp_row := Stage2Ui.hbox(10)
	if next_points == null:
		tp_row.add_child(Stage2Ui.progress_bar(float(tp), float(tp), 320.0))
		tp_row.add_child(Stage2Ui.label("TP %s · 已满级" % Protocol.group_digits(tp), &"RowNote", 14, Stage2Ui.DARK))
	else:
		var next_tp := int(next_points)
		tp_row.add_child(Stage2Ui.progress_bar(float(tp), float(maxi(next_tp, 1)), 320.0))
		tp_row.add_child(Stage2Ui.label(
			"TP %s / %s · 距 Lv.%d 还差 %s" % [
				Protocol.group_digits(tp),
				Protocol.group_digits(next_tp),
				level + 1,
				Protocol.group_digits(maxi(next_tp - tp, 0)),
			],
			&"RowNote", 14, Stage2Ui.DARK
		))
	box.add_child(tp_row)
	box.add_child(Stage2Ui.label(
		"当前账号：%s · Lv.%d · 金币 %s" % [
			str(player.get("name", "农夫")),
			int(player.get("level", 1)),
			Protocol.group_digits(int(player.get("coins", 0))),
		],
		&"RowNote", 13, Stage2Ui.MUTED
	))
	overview.add_child(box)
	_body.add_child(overview)

	var perks := Stage2Ui.card()
	var perk_box := Stage2Ui.vbox(8)
	perk_box.add_child(Stage2Ui.label("当前等级权益（Lv.%d）" % level, &"RowTitle", 16, Stage2Ui.TITLE))
	var grid := HBoxContainer.new()
	grid.add_theme_constant_override("separation", 26)
	var items := [
		["每日帮收", "%d 次" % int(benefits.get("harvest_aid_per_day", 0))],
		["每日帮浇", "%d 次" % int(benefits.get("water_aid_per_day", 0))],
		["每日守夜", "%d 次" % int(benefits.get("guard_aid_per_day", 0))],
		["仓库格数", "%d 格" % int(benefits.get("warehouse_slots", 0)) if int(benefits.get("warehouse_slots", 0)) > 0 else "未解锁"],
		["每周部落订单", "%d 单" % int(benefits.get("tribe_orders_per_week", 0))],
	]
	for item_any in items:
		var item: Array = item_any
		var cell := Stage2Ui.vbox(2)
		cell.add_child(Stage2Ui.label(str(item[0]), &"RowNote", 12, Stage2Ui.MUTED))
		cell.add_child(Stage2Ui.label(str(item[1]), &"RowTitle", 16, Stage2Ui.DARK))
		grid.add_child(cell)
	perk_box.add_child(grid)
	var next_benefits: Variant = tribe.get("next_benefits", null)
	if next_benefits != null and typeof(next_benefits) == TYPE_DICTIONARY:
		var nb: Dictionary = next_benefits
		perk_box.add_child(Stage2Ui.wrapped_label(
			"下一级 Lv.%d 权益：每日帮收 %d / 帮浇 %d / 守夜 %d，仓库 %d 格，周订单 %d 单（需 %s TP）" % [
				int(nb.get("level", level + 1)),
				int(nb.get("harvest_aid_per_day", 0)),
				int(nb.get("water_aid_per_day", 0)),
				int(nb.get("guard_aid_per_day", 0)),
				int(nb.get("warehouse_slots", 0)),
				int(nb.get("tribe_orders_per_week", 0)),
				Protocol.group_digits(int(nb.get("required_points", 0))),
			],
			&"RowNote", 13, Stage2Ui.MUTED
		))
	else:
		perk_box.add_child(Stage2Ui.wrapped_label("已达最高部落等级", &"RowNote", 13, Stage2Ui.MUTED))
	perks.add_child(perk_box)
	_body.add_child(perks)

	var actions := Stage2Ui.hbox(10)
	var refresh_btn := Stage2Ui.button("刷新", Vector2(96, 40))
	refresh_btn.pressed.connect(refresh)
	actions.add_child(refresh_btn)
	actions.add_child(Stage2Ui.spacer())
	if my_role == "leader":
		var disband_btn := Stage2Ui.button("解散部落", Vector2(120, 40))
		disband_btn.pressed.connect(_on_disband_pressed.bind(disband_btn))
		actions.add_child(disband_btn)
	else:
		var leave_btn := Stage2Ui.button("退出部落", Vector2(120, 40))
		leave_btn.pressed.connect(_on_leave_pressed.bind(leave_btn))
		actions.add_child(leave_btn)
	_body.add_child(actions)
	_body.add_child(Stage2Ui.wrapped_label(
		"退出 / 解散后 24 小时内不能创建或加入部落；成员不足 3 人时互助停用，已发放次数不回收。",
		&"RowNote", 12, Stage2Ui.MUTED
	))
	_status.text = "Mock 数据 · 已加入部落"

# ---------------------------------------------------------------- 未加入

func _render_unjoined(data: Dictionary) -> void:
	var player: Dictionary = data.get("player", {})
	var eligibility: Dictionary = data.get("eligibility", {})
	var cooldown: Dictionary = data.get("cooldown", {})
	var cooldown_active := bool(cooldown.get("active", false))

	var intro := Stage2Ui.card()
	var intro_box := Stage2Ui.vbox(8)
	intro_box.add_child(Stage2Ui.label("尚未加入部落", &"PanelSub", 18, Stage2Ui.DARK))
	intro_box.add_child(Stage2Ui.label(
		"当前账号：%s · Lv.%d · 金币 %s" % [
			str(player.get("name", "农夫")),
			int(player.get("level", 1)),
			Protocol.group_digits(int(player.get("coins", 0))),
		],
		&"RowNote", 14, Stage2Ui.DARK
	))
	intro_box.add_child(Stage2Ui.wrapped_label(
		"创建部落：Lv.%d 解锁 · 花费 %s 金币 · 名称 2-8 字且全局唯一、标签恰 4 位中文/英文字母/数字（标签不要求唯一）\n加入部落：Lv.%d 解锁 · 免费 · 每部落最多 10 人；成员满 3 人互助才激活" % [
			int(eligibility.get("create_min_level", 5)),
			Protocol.group_digits(int(eligibility.get("create_cost_coins", 3000))),
			int(eligibility.get("join_min_level", 3)),
		],
		&"RowNote", 13, Stage2Ui.MUTED
	))
	if cooldown_active:
		intro_box.add_child(Stage2Ui.wrapped_label(
			"操作冷却中：%s（退出 / 解散后 24 小时内不可创建或加入）" % Stage2.format_remaining(int(cooldown.get("remaining_seconds", 0))),
			&"RowNote", 14, Stage2Ui.RED
		))
	intro.add_child(intro_box)
	_body.add_child(intro)

	# 创建部落
	var create_card := Stage2Ui.card()
	var create_box := Stage2Ui.vbox(8)
	create_box.add_child(Stage2Ui.label("创建部落", &"RowTitle", 16, Stage2Ui.TITLE))
	var create_row := Stage2Ui.hbox(10)
	var name_edit := LineEdit.new()
	name_edit.placeholder_text = "部落名称（2-8 字）"
	name_edit.max_length = 8
	name_edit.custom_minimum_size = Vector2(240, 36)
	name_edit.add_theme_color_override("placeholder_color", Stage2Ui.MUTED)
	create_row.add_child(name_edit)
	var tag_edit := LineEdit.new()
	tag_edit.placeholder_text = "标签（4 位中文/字母/数字）"
	tag_edit.max_length = 4
	tag_edit.custom_minimum_size = Vector2(140, 36)
	tag_edit.add_theme_color_override("placeholder_color", Stage2Ui.MUTED)
	create_row.add_child(tag_edit)
	var create_btn := Stage2Ui.button("创建（%s 金币）" % Protocol.group_digits(int(eligibility.get("create_cost_coins", 3000))), Vector2(180, 40))
	create_btn.disabled = not bool(eligibility.get("create_ok", false))
	create_btn.pressed.connect(_on_create_pressed.bind(name_edit, tag_edit, create_btn))
	create_row.add_child(create_btn)
	create_box.add_child(create_row)
	if not bool(eligibility.get("create_ok", false)):
		create_box.add_child(Stage2Ui.wrapped_label(
			"暂不可创建：%s" % _blockers_text(eligibility.get("create_blockers", []), true),
			&"RowNote", 13, Stage2Ui.RED
		))
	create_card.add_child(create_box)
	_body.add_child(create_card)

	# 可加入列表
	var join_card := Stage2Ui.card()
	var join_box := Stage2Ui.vbox(8)
	join_box.add_child(Stage2Ui.label("可加入的部落", &"RowTitle", 16, Stage2Ui.TITLE))
	var list_result: Dictionary = await Stage2.list_tribes()
	if not bool(list_result.get("ok", false)):
		join_box.add_child(Stage2Ui.wrapped_label(
			"部落列表加载失败：" + Stage2.error_text(int(list_result.get("code", 0)), str(list_result.get("msg", ""))),
			&"RowNote", 13, Stage2Ui.RED
		))
	else:
		var items: Array = list_result.get("data", {}).get("items", [])
		if items.is_empty():
			join_box.add_child(Stage2Ui.wrapped_label("暂无可加入的部落", &"RowNote", 14, Stage2Ui.MUTED))
		var join_ok := bool(eligibility.get("join_ok", false))
		if not join_ok:
			join_box.add_child(Stage2Ui.wrapped_label(
				"暂不可加入：%s" % _blockers_text(eligibility.get("join_blockers", []), false),
				&"RowNote", 13, Stage2Ui.RED
			))
		for item_any in items:
			var item: Dictionary = item_any
			var row := Stage2Ui.hbox(10)
			row.add_child(Stage2Ui.label("%s [%s]" % [str(item.get("name", "")), str(item.get("tag", ""))], &"RowTitle", 15, Stage2Ui.TITLE))
			row.add_child(Stage2Ui.label("Lv.%d" % int(item.get("level", 1)), &"RowNote", 13, Stage2Ui.MUTED))
			row.add_child(Stage2Ui.label("%d/%d 人" % [int(item.get("member_count", 0)), int(item.get("max_members", 10))], &"RowNote", 13, Stage2Ui.MUTED))
			row.add_child(Stage2Ui.label("族长 %s" % str(item.get("leader_name", "—")), &"RowNote", 13, Stage2Ui.MUTED))
			var full := int(item.get("member_count", 0)) >= int(item.get("max_members", 10))
			if full:
				row.add_child(Stage2Ui.badge("已满", Stage2Ui.RED, Stage2Ui.CREAM))
			row.add_child(Stage2Ui.spacer())
			var join_btn := Stage2Ui.button("已满" if full else "加入", Vector2(88, 36))
			join_btn.disabled = full or not join_ok
			join_btn.pressed.connect(_on_join_pressed.bind(str(item.get("id", "")), join_btn))
			row.add_child(join_btn)
			join_box.add_child(row)
	join_card.add_child(join_box)
	_body.add_child(join_card)
	_status.text = "Mock 数据 · 未加入部落"

func _blockers_text(blockers: Array, is_create: bool) -> String:
	var parts := PackedStringArray()
	for blocker_any in blockers:
		var blocker := str(blocker_any)
		match blocker:
			"level":
				parts.append("等级不足（需 Lv.%d）" % (5 if is_create else 3))
			"coins":
				parts.append("金币不足（需 3,000）")
			"cooldown":
				parts.append("操作冷却中")
			_:
				parts.append(blocker)
	return "、".join(parts) if not parts.is_empty() else "不满足条件"

# ---------------------------------------------------------------- 操作

func _is_valid_tag(tag: String) -> bool:
	# 定稿：恰好 4 个字符（中文算 1），仅中文/英文字母/数字
	if tag.length() != 4:
		return false
	for i in tag.length():
		var code := tag.unicode_at(i)
		var is_ascii_alnum := (code >= 48 and code <= 57) or (code >= 65 and code <= 90) or (code >= 97 and code <= 122)
		var is_cjk := code >= 0x4E00 and code <= 0x9FFF
		if not is_ascii_alnum and not is_cjk:
			return false
	return true

func _on_create_pressed(name_edit: LineEdit, tag_edit: LineEdit, button: Button) -> void:
	var clean_name := name_edit.text.strip_edges()
	var clean_tag := tag_edit.text.strip_edges()
	if clean_name.length() < 2 or clean_name.length() > 8:
		_status.text = "创建失败：部落名称需为 2-8 个字"
		return
	if not _is_valid_tag(clean_tag):
		_status.text = "创建失败：部落标签需恰为 4 位中文、英文字母或数字"
		return
	button.disabled = true
	_status.text = "创建中…"
	var result: Dictionary = await Stage2.create_tribe(clean_name, clean_tag)
	if not bool(result.get("ok", false)):
		_status.text = "创建失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
		button.disabled = false
		return
	var data: Dictionary = result.get("data", {})
	var tribe: Dictionary = data.get("tribe", {})
	var message := "创建成功：%s [%s]，已扣除 3,000 金币" % [str(tribe.get("name", "")), str(tribe.get("tag", ""))]
	tribe_changed.emit()
	await refresh()
	_status.text = message

func _on_join_pressed(tribe_id: String, button: Button) -> void:
	button.disabled = true
	_status.text = "加入中…"
	var result: Dictionary = await Stage2.join_tribe(tribe_id)
	if not bool(result.get("ok", false)):
		_status.text = "加入失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
		button.disabled = false
		return
	var data: Dictionary = result.get("data", {})
	var tribe: Dictionary = data.get("tribe", {})
	var message := "已加入部落：%s [%s]" % [str(tribe.get("name", "")), str(tribe.get("tag", ""))]
	tribe_changed.emit()
	await refresh()
	_status.text = message

func _on_leave_pressed(button: Button) -> void:
	button.disabled = true
	var result: Dictionary = await Stage2.leave_tribe()
	if not bool(result.get("ok", false)):
		_status.text = "退出失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
		button.disabled = false
		return
	var message := "已退出部落，24 小时内不可创建或加入"
	tribe_changed.emit()
	await refresh()
	_status.text = message

func _on_disband_pressed(button: Button) -> void:
	button.disabled = true
	var result: Dictionary = await Stage2.disband_tribe()
	if not bool(result.get("ok", false)):
		_status.text = "解散失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
		button.disabled = false
		return
	var message := "部落已解散，24 小时内不可创建或加入"
	tribe_changed.emit()
	await refresh()
	_status.text = message
