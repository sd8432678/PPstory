extends VBoxContainer
## 成员列表（C3）：部落名 / 成员数 / 在线状态 / 身份 / 加入时间；族长可踢人

var _body: VBoxContainer
var _status: Label

func _ready() -> void:
	var scroll := ScrollContainer.new()
	scroll.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	scroll.size_flags_vertical = Control.SIZE_EXPAND_FILL
	scroll.horizontal_scroll_mode = ScrollContainer.SCROLL_MODE_DISABLED
	scroll.vertical_scroll_mode = ScrollContainer.SCROLL_MODE_AUTO
	add_child(scroll)
	_body = Stage2Ui.vbox(8)
	_body.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	scroll.add_child(_body)
	_status = Stage2Ui.wrapped_label("", &"RowNote", 13, Stage2Ui.MUTED)
	add_child(_status)

func refresh() -> void:
	Stage2Ui.clear(_body)
	_status.text = "加载中…"
	var result: Dictionary = await Stage2.fetch_members()
	if not bool(result.get("ok", false)):
		var code := int(result.get("code", 0))
		if code == Stage2Codes.NOT_IN_TRIBE:
			_body.add_child(Stage2Ui.empty_state("尚未加入部落，请先在「部落大厅」创建或加入部落。"))
			_status.text = ""
		else:
			_status.text = "加载失败：" + Stage2.error_text(code, str(result.get("msg", "")))
		return
	var data: Dictionary = result.get("data", {})
	var tribe: Dictionary = data.get("tribe", {})
	var members: Array = data.get("members", [])
	var my_role := ""
	var member_count := int(tribe.get("member_count", members.size()))
	var max_members := int(tribe.get("max_members", 10))
	var active := bool(tribe.get("active", false))
	for member_any in members:
		var member: Dictionary = member_any
		if bool(member.get("is_me", false)):
			my_role = str(member.get("role", "member"))
			break

	var header := Stage2Ui.card()
	var header_box := Stage2Ui.vbox(6)
	var head_row := Stage2Ui.hbox(10)
	head_row.add_child(Stage2Ui.label("%s · 成员列表" % str(tribe.get("name", "部落")), &"RowTitle", 17, Stage2Ui.DARK))
	head_row.add_child(Stage2Ui.badge("%d / %d 人" % [member_count, max_members], Stage2Ui.BRASS, Stage2Ui.DARK))
	if active:
		head_row.add_child(Stage2Ui.badge("互助已激活", Stage2Ui.GREEN, Stage2Ui.CREAM))
	else:
		head_row.add_child(Stage2Ui.badge("互助未激活（需 3 人）", Stage2Ui.RED, Stage2Ui.CREAM))
	head_row.add_child(Stage2Ui.spacer())
	head_row.add_child(Stage2Ui.badge("部落 Lv.%d" % int(tribe.get("level", 1)), Stage2Ui.MUTED_BG, Stage2Ui.DARK))
	header_box.add_child(head_row)
	header_box.add_child(Stage2Ui.wrapped_label(
		"成员达到 3 人互助才激活；不足 3 人时互助入口停用，已发放次数不回收。在线状态为「最近 5 分钟内登录」的近似口径，不是实时在线。",
		&"RowNote", 12, Stage2Ui.MUTED
	))
	header.add_child(header_box)
	_body.add_child(header)

	for member_any in members:
		var member: Dictionary = member_any
		_body.add_child(_make_member_row(member, my_role))
	_status.text = "共 %d 位成员 · 在线按最近 5 分钟内登录近似" % members.size()

func _make_member_row(member: Dictionary, my_role: String) -> PanelContainer:
	var card := Stage2Ui.card()
	var row := Stage2Ui.hbox(10)
	var is_me := bool(member.get("is_me", false))
	var role := str(member.get("role", "member"))
	var account_id := str(member.get("account_id", ""))
	row.add_child(Stage2Ui.label(str(member.get("name", "成员")), &"RowTitle", 15, Stage2Ui.TITLE))
	if is_me:
		row.add_child(Stage2Ui.badge("我", Stage2Ui.BRASS, Stage2Ui.DARK))
	if role == "leader":
		row.add_child(Stage2Ui.badge("族长", Stage2Ui.BRASS, Stage2Ui.DARK))
	else:
		row.add_child(Stage2Ui.badge("成员", Stage2Ui.MUTED_BG, Stage2Ui.DARK))
	row.add_child(Stage2Ui.label("Lv.%d" % int(member.get("level", 1)), &"RowNote", 13, Stage2Ui.MUTED))
	if bool(member.get("online", false)):
		var online_badge := Stage2Ui.badge("5 分钟内登录", Stage2Ui.GREEN, Stage2Ui.CREAM)
		online_badge.tooltip_text = "最近 5 分钟内登录（近似在线，非实时）"
		row.add_child(online_badge)
	else:
		var offline_badge := Stage2Ui.badge("近期未登录", Stage2Ui.MUTED_BG, Stage2Ui.DARK)
		offline_badge.tooltip_text = "最近 5 分钟内没有登录记录（近似离线，非实时）"
		row.add_child(offline_badge)
	var joined := Stage2.format_timestamp(int(member.get("joined_at", 0)))
	var joined_day := joined.substr(0, 5) if joined.length() >= 5 else joined
	row.add_child(Stage2Ui.label("加入于 %s" % joined_day, &"RowNote", 12, Stage2Ui.MUTED))
	row.add_child(Stage2Ui.spacer())
	if my_role == "leader" and not is_me and role != "leader":
		var transfer_btn := Stage2Ui.button("转让", Vector2(64, 32))
		transfer_btn.pressed.connect(_on_transfer_pressed.bind(account_id, str(member.get("name", "成员")), transfer_btn))
		row.add_child(transfer_btn)
		var kick_btn := Stage2Ui.button("踢出", Vector2(64, 32))
		kick_btn.pressed.connect(_on_kick_pressed.bind(account_id, str(member.get("name", "成员")), kick_btn))
		row.add_child(kick_btn)
	card.add_child(row)
	return card

func _on_transfer_pressed(account_id: String, member_name: String, button: Button) -> void:
	if button.disabled:
		return
	button.disabled = true
	_status.text = "正在转让族长给 %s…" % member_name
	var result: Dictionary = await Stage2.transfer_leadership(account_id)
	if not bool(result.get("ok", false)):
		var message := "转让失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
		await refresh()
		_status.text = message
		return
	var message := "已将族长转让给 %s，当前身份为成员" % member_name
	await refresh()
	_status.text = message

func _on_kick_pressed(account_id: String, member_name: String, button: Button) -> void:
	if button.disabled:
		return
	button.disabled = true
	_status.text = "正在踢出 %s…" % member_name
	var result: Dictionary = await Stage2.kick_member(account_id)
	if not bool(result.get("ok", false)):
		var message := "踢出失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
		await refresh()
		_status.text = message
		return
	var data: Dictionary = result.get("data", {})
	var count := int(data.get("member_count", 0))
	var message := "已踢出 %s（当前 %d 人）" % [member_name, count]
	if not bool(data.get("active", false)):
		message += " · 成员不足 3 人，互助已停用"
	await refresh()
	_status.text = message
