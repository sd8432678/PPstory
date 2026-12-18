extends VBoxContainer
## 互助面板（C3）：帮收 / 帮浇 / 守夜，次数余额、服务端倒计时与结果提示
## A 批用 Mock 数据；B 批接真实结算时页面保持「只展示服务端返回值」的约束。

var _badges: HFlowContainer
var _info: Label
var _content: VBoxContainer
var _status: Label
var _countdowns: Array = []
var _tick_left: float = 0.0

func _ready() -> void:
	_badges = HFlowContainer.new()
	_badges.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	_badges.add_theme_constant_override("h_separation", 8)
	_badges.add_theme_constant_override("v_separation", 4)
	add_child(_badges)
	_info = Stage2Ui.wrapped_label("", &"RowNote", 12, Stage2Ui.MUTED)
	add_child(_info)
	var scroll := ScrollContainer.new()
	scroll.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	scroll.size_flags_vertical = Control.SIZE_EXPAND_FILL
	scroll.horizontal_scroll_mode = ScrollContainer.SCROLL_MODE_DISABLED
	scroll.vertical_scroll_mode = ScrollContainer.SCROLL_MODE_AUTO
	add_child(scroll)
	_content = Stage2Ui.vbox(8)
	_content.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	scroll.add_child(_content)
	_status = Stage2Ui.wrapped_label("", &"RowNote", 13, Stage2Ui.MUTED)
	add_child(_status)
	set_process(true)

func _process(delta: float) -> void:
	if not visible:
		return
	_tick_left -= delta
	if _tick_left > 0.0:
		return
	_tick_left = 1.0
	_update_countdowns()

func refresh() -> void:
	Stage2Ui.clear(_badges)
	Stage2Ui.clear(_content)
	_countdowns.clear()
	_set_status("加载中…", false)
	_info.text = ""
	var result: Dictionary = await Stage2.fetch_aid()
	if not bool(result.get("ok", false)):
		var code := int(result.get("code", 0))
		if code == Stage2Codes.NOT_IN_TRIBE:
			_content.add_child(Stage2Ui.empty_state("尚未加入部落，请先在「部落大厅」创建或加入部落。"))
			_set_status("", false)
		else:
			_set_status("加载失败：" + Stage2.error_text(code, str(result.get("msg", ""))), true)
		return
	var data: Dictionary = result.get("data", {})
	var daily: Dictionary = data.get("daily", {})
	var active := bool(data.get("active", false))
	var tribe: Dictionary = data.get("tribe", {})
	_render_badges(daily)
	if active:
		_info.text = "部落 %s · 成员 %d/%d · 每日 04:00 重置；互助 XP 计入等级，每日上限 %d" % [
			str(tribe.get("name", "")),
			int(tribe.get("member_count", 0)),
			int(tribe.get("min_members_to_activate", 3)),
			int(data.get("xp_daily_cap", 30)),
		]
		_info.add_theme_color_override("font_color", Stage2Ui.MUTED)
	else:
		_info.text = "成员不足 %d 人，互助入口暂不可用（当前 %d 人）；已发放次数不回收" % [
			int(tribe.get("min_members_to_activate", 3)),
			int(tribe.get("member_count", 0)),
		]
		_info.add_theme_color_override("font_color", Stage2Ui.RED)

	var targets: Array = data.get("targets", [])
	if targets.is_empty():
		_content.add_child(Stage2Ui.empty_state(
			"暂无需要帮助的成员地块\n成员达到 3 人并种下作物后，互助目标会出现在这里"
		))
	else:
		for target_any in targets:
			var target: Dictionary = target_any
			_content.add_child(_make_target_card(target, daily, active))
	_update_countdowns()
	_set_status("Mock 数据 · 帮收按服务端下发的可得数量结算、主人不减产；帮浇缩短 10% 剩余时间；守夜 2 小时内每次被偷 50% 概率拦截", false)

func _render_badges(daily: Dictionary) -> void:
	var harvest: Dictionary = daily.get("harvest", {})
	var water: Dictionary = daily.get("water", {})
	var guard: Dictionary = daily.get("guard", {})
	var xp: Dictionary = daily.get("xp", {})
	_add_quota_badge("帮收", int(harvest.get("used", 0)), int(harvest.get("limit", 0)))
	_add_quota_badge("帮浇", int(water.get("used", 0)), int(water.get("limit", 0)))
	_add_quota_badge("守夜", int(guard.get("used", 0)), int(guard.get("limit", 0)))
	var xp_used := int(xp.get("used", 0))
	var xp_cap := int(xp.get("cap", 30))
	_badges.add_child(Stage2Ui.badge(
		"互助 XP %d/%d" % [xp_used, xp_cap],
		Stage2Ui.BRASS if xp_used < xp_cap else Stage2Ui.MUTED_BG,
		Stage2Ui.DARK
	))

func _add_quota_badge(caption: String, used: int, limit: int) -> void:
	if limit <= 0:
		_badges.add_child(Stage2Ui.badge("%s 未解锁" % caption, Stage2Ui.MUTED_BG, Stage2Ui.DARK))
		return
	var exhausted := used >= limit
	_badges.add_child(Stage2Ui.badge(
		"%s %d/%d" % [caption, used, limit],
		Stage2Ui.RED if exhausted else Stage2Ui.GREEN,
		Stage2Ui.CREAM
	))

func _make_target_card(target: Dictionary, daily: Dictionary, active: bool) -> PanelContainer:
	var card := Stage2Ui.card()
	var box := Stage2Ui.vbox(6)
	var target_id := str(target.get("account_id", ""))
	var now := Stage2.now_ms()
	var guard: Dictionary = target.get("guard", {})
	var guard_active := bool(guard.get("active", false)) and int(guard.get("expires_at", 0)) > now

	var head := Stage2Ui.hbox(10)
	head.add_child(Stage2Ui.label("%s · Lv.%d" % [str(target.get("name", "成员")), int(target.get("level", 1))], &"RowTitle", 15, Stage2Ui.TITLE))
	if guard_active:
		var guard_label := Stage2Ui.label("", &"RowNote", 12, Stage2Ui.GREEN)
		head.add_child(guard_label)
		_add_countdown(guard_label, int(guard.get("expires_at", 0)), "守夜中 · 剩 ", "", "守夜已到期")
	else:
		head.add_child(Stage2Ui.label("未守夜", &"RowNote", 12, Stage2Ui.MUTED))
	head.add_child(Stage2Ui.spacer())

	var guard_used := int(daily.get("guard", {}).get("used", 0))
	var guard_limit := int(daily.get("guard", {}).get("limit", 0))
	var guard_btn := Stage2Ui.button("守夜（2 小时）", Vector2(132, 34))
	if guard_limit <= 0:
		guard_btn.text = "守夜（需 Lv.3）"
		guard_btn.disabled = true
	elif guard_used >= guard_limit:
		guard_btn.text = "今日守夜已用完"
		guard_btn.disabled = true
	else:
		guard_btn.text = "续守夜（2 小时）" if guard_active else "守夜（2 小时）"
		guard_btn.disabled = not active
	guard_btn.pressed.connect(_on_guard_pressed.bind(target_id, guard_btn))
	head.add_child(guard_btn)
	box.add_child(head)

	var harvest_used := int(daily.get("harvest", {}).get("used", 0))
	var harvest_limit := int(daily.get("harvest", {}).get("limit", 0))
	var water_used := int(daily.get("water", {}).get("used", 0))
	var water_limit := int(daily.get("water", {}).get("limit", 0))
	for plot_any in target.get("plots", []):
		var plot: Dictionary = plot_any
		var state := str(plot.get("state", "empty"))
		if state != "ripe" and state != "growing":
			continue
		var plot_index := int(plot.get("plot_index", 0))
		var crop_name := str(plot.get("crop_name", plot.get("crop_id", "作物")))
		if state == "ripe":
			var harvested := bool(plot.get("harvested_today", false))
			var row := Stage2Ui.hbox(8)
			var text := "地块 #%d · %s · 已成熟" % [plot_index + 1, crop_name]
			if harvested:
				text += "（今日已帮收）"
			row.add_child(Stage2Ui.label(text, &"", 14, Stage2Ui.DARK))
			row.add_child(Stage2Ui.spacer())
			var preview_qty := int(plot.get("reward_preview_qty", 0))
			var h_btn := Stage2Ui.button("帮收（可得 ×%d）" % preview_qty, Vector2(132, 32))
			if harvested:
				h_btn.text = "今日已帮收"
				h_btn.disabled = true
			elif preview_qty <= 0:
				h_btn.text = "产量过低"
				h_btn.disabled = true
			elif harvest_limit <= 0 or harvest_used >= harvest_limit:
				h_btn.text = "今日帮收已用完"
				h_btn.disabled = true
			else:
				h_btn.disabled = not active
			h_btn.pressed.connect(_on_harvest_pressed.bind(target_id, plot_index, h_btn))
			row.add_child(h_btn)
			box.add_child(row)
		else:
			var watered := bool(plot.get("watered_today", false))
			var row := Stage2Ui.hbox(8)
			var status_label := Stage2Ui.label("", &"", 14, Stage2Ui.DARK)
			var suffix := "（今日已浇水）" if watered else ""
			var prefix := "地块 #%d · %s · 生长中 · 剩 " % [plot_index + 1, crop_name]
			var expired_text := "地块 #%d · %s · 已成熟" % [plot_index + 1, crop_name]
			row.add_child(status_label)
			_add_countdown(status_label, int(plot.get("ripe_at", 0)), prefix, suffix, expired_text)
			row.add_child(Stage2Ui.spacer())
			var w_btn := Stage2Ui.button("帮浇（-10%）", Vector2(120, 32))
			if watered:
				w_btn.text = "今日已浇水"
				w_btn.disabled = true
			elif water_limit <= 0 or water_used >= water_limit:
				w_btn.text = "今日帮浇已用完"
				w_btn.disabled = true
			else:
				w_btn.disabled = not active
			w_btn.pressed.connect(_on_water_pressed.bind(target_id, plot_index, w_btn))
			row.add_child(w_btn)
			box.add_child(row)
	card.add_child(box)
	return card

func _add_countdown(label_node: Label, expires_at: int, prefix: String, suffix: String, expired_text: String) -> void:
	_countdowns.append({
		"label": label_node,
		"expires_at": expires_at,
		"prefix": prefix,
		"suffix": suffix,
		"expired": expired_text,
	})
	var entry: Dictionary = _countdowns.back()
	_apply_countdown(entry)

func _apply_countdown(entry: Dictionary) -> void:
	var label_node: Label = entry.get("label")
	if label_node == null or not is_instance_valid(label_node):
		return
	var left_ms := int(entry.get("expires_at", 0)) - Stage2.now_ms()
	if left_ms <= 0:
		label_node.text = str(entry.get("expired", "已到期"))
	else:
		label_node.text = str(entry.get("prefix", "")) + Stage2.format_remaining_ms(left_ms) + str(entry.get("suffix", ""))

func _update_countdowns() -> void:
	var alive: Array = []
	for entry_any in _countdowns:
		var entry: Dictionary = entry_any
		var label_node: Label = entry.get("label")
		if label_node == null or not is_instance_valid(label_node):
			continue
		_apply_countdown(entry)
		alive.append(entry)
	_countdowns = alive

func _set_status(message: String, is_error: bool) -> void:
	_status.text = message
	_status.add_theme_color_override("font_color", Stage2Ui.RED if is_error else Stage2Ui.MUTED)

func _on_harvest_pressed(target_id: String, plot_index: int, button: Button) -> void:
	if button.disabled:
		return
	button.disabled = true
	_set_status("帮收中…", false)
	var result: Dictionary = await Stage2.aid_harvest(target_id, plot_index)
	var is_error := not bool(result.get("ok", false))
	var message := ""
	if is_error:
		message = "帮收失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
	else:
		message = str(result.get("data", {}).get("message", "帮收成功"))
	await refresh()
	_set_status(message, is_error)

func _on_water_pressed(target_id: String, plot_index: int, button: Button) -> void:
	if button.disabled:
		return
	button.disabled = true
	_set_status("帮浇中…", false)
	var result: Dictionary = await Stage2.aid_water(target_id, plot_index)
	var is_error := not bool(result.get("ok", false))
	var message := ""
	if is_error:
		message = "帮浇失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
	else:
		message = str(result.get("data", {}).get("message", "帮浇成功"))
	await refresh()
	_set_status(message, is_error)

func _on_guard_pressed(target_id: String, button: Button) -> void:
	if button.disabled:
		return
	button.disabled = true
	_set_status("守夜中…", false)
	var result: Dictionary = await Stage2.aid_guard(target_id)
	var is_error := not bool(result.get("ok", false))
	var message := ""
	if is_error:
		message = "守夜失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
	else:
		message = str(result.get("data", {}).get("message", "守夜已生效"))
	await refresh()
	_set_status(message, is_error)
