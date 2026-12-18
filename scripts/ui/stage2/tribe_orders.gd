extends VBoxContainer
## 部落订单（C4）：本周订单、交付进度、3 人门槛提示、奖励预览与结算分配
## A 批仅用 Mock 数据；结算规则以服务端返回为准，客户端不本地判定发奖。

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
	_set_status("加载中…", false)
	var result: Dictionary = await Stage2.fetch_orders()
	if not bool(result.get("ok", false)):
		var code := int(result.get("code", 0))
		if code == Stage2Codes.NOT_IN_TRIBE:
			_body.add_child(Stage2Ui.empty_state("尚未加入部落，请先在「部落大厅」创建或加入部落。"))
			_set_status("", false)
		else:
			_set_status("加载失败：" + Stage2.error_text(code, str(result.get("msg", ""))), true)
		return
	var data: Dictionary = result.get("data", {})
	var orders: Array = data.get("orders", [])
	var min_contributors := int(data.get("min_contributors", 3))
	var max_contributors := int(data.get("max_contributors", 5))
	var min_share := float(data.get("min_share_for_contributor", 0.2))
	var max_share := float(data.get("max_share_per_member", 0.6))

	var header := Stage2Ui.card()
	var header_box := Stage2Ui.vbox(6)
	var head_row := Stage2Ui.hbox(10)
	head_row.add_child(Stage2Ui.label("本周部落订单（第 %d 周）" % int(data.get("week_no", 0)), &"RowTitle", 17, Stage2Ui.DARK))
	head_row.add_child(Stage2Ui.badge("每周一 04:%02d 刷新" % int(data.get("refresh_hour", 4)), Stage2Ui.BRASS, Stage2Ui.DARK))
	if bool(data.get("slot_exempt", true)):
		head_row.add_child(Stage2Ui.badge("不占个人订单槽", Stage2Ui.MUTED_BG, Stage2Ui.DARK))
	head_row.add_child(Stage2Ui.badge("本周 %d 单" % orders.size(), Stage2Ui.MUTED_BG, Stage2Ui.DARK))
	header_box.add_child(head_row)
	var next_refresh := maxi(int(data.get("next_refresh_at", 0)) - Stage2.now_ms(), 0)
	header_box.add_child(Stage2Ui.wrapped_label(
		"下次刷新：%s · 结算需至少 %d 人计入贡献（最多 %d 人；每人累计交付 ≥ %d%% 总需求才计入，非分配比例；个人累计交付上限 %d%% 总需求）· 单次交付 ≥ min(%d%% 总需求, 剩余需求) 向上取整 · 奖励按达标成员累计交付占比分配，未达门槛者不参与。" % [
			Stage2.format_remaining_ms(next_refresh),
			min_contributors,
			max_contributors,
			int(round(min_share * 100.0)),
			int(round(max_share * 100.0)),
			int(round(min_share * 100.0)),
		],
		&"RowNote", 12, Stage2Ui.MUTED
	))
	header.add_child(header_box)
	_body.add_child(header)

	if orders.is_empty():
		_body.add_child(Stage2Ui.empty_state("本周暂无部落订单\n每周一 04:00 会刷新新一批部落订单"))
		_set_status("Mock 数据 · 本周无订单", false)
		return
	for order_any in orders:
		var order: Dictionary = order_any
		_body.add_child(_make_order_card(order, min_contributors))
	_set_status("Mock 数据 · 单次按达标下限试算交付；3 人计入且需求交满后由服务端结算；个人累计超 60% 返回 2120；成员退出/被踢导致周结算不足 3 人时作废并原路退回", false)

func _make_order_card(order: Dictionary, min_contributors: int) -> PanelContainer:
	var card := Stage2Ui.card()
	var box := Stage2Ui.vbox(6)
	var order_id := str(order.get("id", ""))
	var status := str(order.get("status", "open"))
	var progress: Dictionary = order.get("progress", {})
	var requirements: Array = order.get("requirements", [])
	var preview: Dictionary = order.get("reward_preview", {})
	var contributor_count := int(order.get("contributor_count", 0))

	var req_parts := PackedStringArray()
	for req_any in requirements:
		var req: Dictionary = req_any
		req_parts.append("%s ×%d" % [str(req.get("name", req.get("item_id", "?"))), int(req.get("qty", 0))])
	var head := Stage2Ui.hbox(10)
	head.add_child(Stage2Ui.label("需求：%s" % "、".join(req_parts), &"RowTitle", 16, Stage2Ui.TITLE))
	head.add_child(Stage2Ui.spacer())
	match status:
		"settled":
			head.add_child(Stage2Ui.badge("已结算", Stage2Ui.GREEN, Stage2Ui.CREAM))
		"voided":
			head.add_child(Stage2Ui.badge("已作废 · 已退回", Stage2Ui.RED, Stage2Ui.CREAM))
		"expired":
			head.add_child(Stage2Ui.badge("已过期", Stage2Ui.RED, Stage2Ui.CREAM))
		_:
			head.add_child(Stage2Ui.badge("进行中", Stage2Ui.BRASS, Stage2Ui.DARK))
	box.add_child(head)

	var delivered := int(progress.get("delivered_qty", 0))
	var required := int(progress.get("required_qty", 0))
	var percent := int(progress.get("percent", 0))
	var progress_row := Stage2Ui.hbox(10)
	progress_row.add_child(Stage2Ui.progress_bar(float(delivered), float(maxi(required, 1)), 320.0))
	progress_row.add_child(Stage2Ui.label("进度 %d / %d（%d%%）" % [delivered, required, percent], &"RowNote", 13, Stage2Ui.DARK))
	box.add_child(progress_row)

	var max_contributors := int(order.get("max_contributors", 5))
	var share_pct := int(round(float(order.get("min_share_for_contributor", 0.2)) * 100.0))
	var cap_pct := int(round(float(order.get("max_share_per_member", 0.6)) * 100.0))
	var threshold_qty := int(order.get("share_threshold_qty", 0))
	var max_member_qty := int(order.get("max_member_qty", 0))
	var threshold_text := "计入贡献人数 %d / %d（最多 %d 人，每人累计 ≥ %d 件；个人累计上限 %d 件 / %d%%）" % [
		contributor_count, min_contributors, max_contributors, threshold_qty, max_member_qty, cap_pct,
	]
	if status == "settled":
		threshold_text += " · 已满足门槛并完成结算"
		box.add_child(Stage2Ui.label(threshold_text, &"RowNote", 13, Stage2Ui.GREEN))
	elif status == "voided":
		threshold_text += " · 成员退出导致周结算不足 %d 人，已作废并原路退回" % min_contributors
		box.add_child(Stage2Ui.label(threshold_text, &"RowNote", 13, Stage2Ui.RED))
	elif contributor_count >= min_contributors:
		threshold_text += " · 已达门槛，需求交满后结算"
		box.add_child(Stage2Ui.label(threshold_text, &"RowNote", 13, Stage2Ui.GREEN))
	else:
		threshold_text += " · 未达门槛，%d%% 总需求为计入门槛（非分配比例）" % share_pct
		box.add_child(Stage2Ui.label(threshold_text, &"RowNote", 13, Stage2Ui.RED))
	if str(order.get("settlement_block_reason", "")) == "min_contributors":
		box.add_child(Stage2Ui.wrapped_label(
			"计入贡献人数不足 %d 人，奖励暂不发放；成员退出/被踢导致周结算仍不足时订单将作废并原路退回已交付物品。" % min_contributors,
			&"RowNote", 12, Stage2Ui.RED
		))

	var me: Dictionary = order.get("me", {})
	if bool(me.get("contributed", false)):
		var me_text := "我的交付：%d 件（占已交付 %.1f%%" % [int(me.get("delivered_qty", 0)), float(me.get("share", 0.0)) * 100.0]
		if not bool(me.get("qualified", false)):
			me_text += "，未达计入门槛 %d 件" % threshold_qty
		me_text += "）"
		box.add_child(Stage2Ui.label(me_text, &"RowNote", 13, Stage2Ui.DARK))
	else:
		box.add_child(Stage2Ui.label("我的交付：尚未参与", &"RowNote", 13, Stage2Ui.MUTED))

	box.add_child(Stage2Ui.wrapped_label(
		"奖励预览：+%d 金币 · +%d 经验 · +%d 部落贡献（相对个人订单 ×2.2；按实际交付比例分配，合计不超过总额）" % [
			int(preview.get("total_coins", 0)),
			int(preview.get("total_xp", 0)),
			int(preview.get("tp_on_settlement", 0)),
		],
		&"RowNote", 12, Stage2Ui.MUTED
	))

	var required_total := int(progress.get("required_qty", 0))
	var remaining_total := maxi(0, required_total - delivered)
	var min_delivery := mini(threshold_qty, remaining_total)
	for req_any in requirements:
		var req: Dictionary = req_any
		var remaining := int(req.get("remaining", 0))
		var req_row := Stage2Ui.hbox(8)
		req_row.add_child(Stage2Ui.label(
			"%s：已交 %d / %d，剩 %d" % [str(req.get("name", "")), int(req.get("delivered", 0)), int(req.get("qty", 0)), remaining],
			&"", 14, Stage2Ui.DARK
		))
		req_row.add_child(Stage2Ui.spacer())
		if status == "open" and bool(order.get("can_deliver", false)) and remaining > 0 and not bool(progress.get("complete", false)):
			# 定稿：单次交付量需达到 min(20% 总需求, 剩余需求)；Mock 订单为单物品需求，直接按达标下限交付
			var qty := mini(remaining, maxi(min_delivery, 1))
			var deliver_btn := Stage2Ui.button("交付 %s ×%d" % [str(req.get("name", "")), qty], Vector2(128, 32))
			deliver_btn.pressed.connect(_on_deliver_pressed.bind(order_id, str(req.get("item_id", "")), qty, deliver_btn))
			req_row.add_child(deliver_btn)
		elif status == "voided":
			req_row.add_child(Stage2Ui.label("已作废 · 已退回", &"RowNote", 12, Stage2Ui.RED))
		elif status == "expired":
			req_row.add_child(Stage2Ui.label("已过期", &"RowNote", 12, Stage2Ui.RED))
		box.add_child(req_row)

	var allocations: Array = order.get("allocations", [])
	if status == "settled" and not allocations.is_empty():
		box.add_child(Stage2Ui.label("结算分配（按实际交付比例）", &"RowNote", 12, Stage2Ui.MUTED))
		for alloc_any in allocations:
			var alloc: Dictionary = alloc_any
			var line := "%s · 交付 %d（%.0f%%）→ +%d 金币 / +%d 经验" % [
				str(alloc.get("name", "成员")),
				int(alloc.get("delivered_qty", 0)),
				float(alloc.get("ratio", 0.0)) * 100.0,
				int(alloc.get("reward_coins", 0)),
				int(alloc.get("reward_xp", 0)),
			]
			var me_account := str(order.get("me", {}).get("account_id", ""))
			var color := Stage2Ui.GREEN if str(alloc.get("account_id", "")) == me_account else Stage2Ui.MUTED
			box.add_child(Stage2Ui.label(line, &"RowNote", 13, color))
	card.add_child(box)
	return card

func _set_status(message: String, is_error: bool) -> void:
	_status.text = message
	_status.add_theme_color_override("font_color", Stage2Ui.RED if is_error else Stage2Ui.MUTED)

func _on_deliver_pressed(order_id: String, item_id: String, qty: int, button: Button) -> void:
	if button.disabled:
		return
	button.disabled = true
	_set_status("交付中…", false)
	var result: Dictionary = await Stage2.deliver_order(order_id, [{"item_id": item_id, "qty": qty}])
	var is_error := not bool(result.get("ok", false))
	var message := ""
	if is_error:
		message = "交付失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
	else:
		message = str(result.get("data", {}).get("message", "已交付"))
	await refresh()
	_set_status(message, is_error)
