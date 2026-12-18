extends VBoxContainer
## 部落仓库（C5）：容量条、存取、日志；Lv.2 解锁，Lv.3 容量 200
## A 批仅用 Mock 数据；容量/禁存等校验以服务端错误码为准。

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
	var result: Dictionary = await Stage2.fetch_warehouse()
	if not bool(result.get("ok", false)):
		var code := int(result.get("code", 0))
		if code == Stage2Codes.NOT_IN_TRIBE:
			_body.add_child(Stage2Ui.empty_state("尚未加入部落，请先在「部落大厅」创建或加入部落。"))
			_set_status("", false)
		else:
			_set_status("加载失败：" + Stage2.error_text(code, str(result.get("msg", ""))), true)
		return
	var data: Dictionary = result.get("data", {})
	if not bool(data.get("unlocked", false)):
		var locked := Stage2Ui.card()
		var locked_box := Stage2Ui.vbox(6)
		locked_box.add_child(Stage2Ui.label("部落仓库未解锁", &"RowTitle", 17, Stage2Ui.DARK))
		locked_box.add_child(Stage2Ui.wrapped_label(
			"部落达到 Lv.%d 解锁仓库（当前部落 Lv.%d）。解锁后按部落等级提供格数：Lv.2 为 100 格，Lv.3 为 200 格。" % [
				int(data.get("unlock_tribe_level", 2)),
				int(data.get("tribe_level", 1)),
			],
			&"RowNote", 13, Stage2Ui.MUTED
		))
		locked.add_child(locked_box)
		_body.add_child(locked)
		_set_status("Mock 数据 · 仓库未解锁", false)
		return

	var logs: Array = []
	var logs_result: Dictionary = await Stage2.fetch_warehouse_logs(30)
	if bool(logs_result.get("ok", false)):
		logs = logs_result.get("data", {}).get("items", [])

	var used := int(data.get("used", 0))
	var capacity := int(data.get("capacity", 0))
	var items: Array = data.get("items", [])
	var my_inventory: Array = data.get("my_inventory", [])

	var capacity_card := Stage2Ui.card()
	var cap_box := Stage2Ui.vbox(6)
	var cap_head := Stage2Ui.hbox(10)
	cap_head.add_child(Stage2Ui.label("部落仓库容量", &"RowTitle", 17, Stage2Ui.DARK))
	cap_head.add_child(Stage2Ui.spacer())
	cap_head.add_child(Stage2Ui.badge("%d / %d 格" % [used, capacity], Stage2Ui.BRASS, Stage2Ui.DARK))
	cap_box.add_child(cap_head)
	cap_box.add_child(Stage2Ui.progress_bar(float(used), float(maxi(capacity, 1)), 420.0))
	cap_box.add_child(Stage2Ui.wrapped_label(
		"部落 Lv.%d · 仅可存取作物，兵种禁止存入；存取日志保留 7 天（可追溯到人）。" % int(data.get("tribe_level", 1)),
		&"RowNote", 12, Stage2Ui.MUTED
	))
	capacity_card.add_child(cap_box)
	_body.add_child(capacity_card)

	var columns := Stage2Ui.hbox(12)
	columns.alignment = BoxContainer.ALIGNMENT_BEGIN
	columns.size_flags_vertical = Control.SIZE_EXPAND_FILL

	var wh_card := Stage2Ui.card()
	wh_card.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	var wh_box := Stage2Ui.vbox(6)
	wh_box.add_child(Stage2Ui.label("部落仓库", &"RowTitle", 15, Stage2Ui.TITLE))
	if items.is_empty():
		wh_box.add_child(Stage2Ui.label("仓库暂无物品", &"RowNote", 13, Stage2Ui.MUTED))
	else:
		for item_any in items:
			var item: Dictionary = item_any
			var qty := int(item.get("qty", 0))
			if qty <= 0:
				continue
			var row := Stage2Ui.hbox(8)
			row.add_child(Stage2Ui.label("%s ×%d" % [str(item.get("name", "")), qty], &"", 14, Stage2Ui.DARK))
			row.add_child(Stage2Ui.spacer())
			var take := mini(10, qty)
			var take_btn := Stage2Ui.button("取 %d" % take, Vector2(72, 30))
			take_btn.pressed.connect(_on_withdraw_pressed.bind(str(item.get("item_id", "")), take, take_btn))
			row.add_child(take_btn)
			wh_box.add_child(row)
	wh_card.add_child(wh_box)
	columns.add_child(wh_card)

	var mine_card := Stage2Ui.card()
	mine_card.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	var mine_box := Stage2Ui.vbox(6)
	mine_box.add_child(Stage2Ui.label("我的库存", &"RowTitle", 15, Stage2Ui.TITLE))
	if my_inventory.is_empty():
		mine_box.add_child(Stage2Ui.label("背包里没有可存入的作物", &"RowNote", 13, Stage2Ui.MUTED))
	else:
		for item_any in my_inventory:
			var item: Dictionary = item_any
			var qty := int(item.get("qty", 0))
			if qty <= 0:
				continue
			var row := Stage2Ui.hbox(8)
			row.add_child(Stage2Ui.label("%s ×%d" % [str(item.get("name", "")), qty], &"", 14, Stage2Ui.DARK))
			row.add_child(Stage2Ui.spacer())
			var put := mini(10, qty)
			var put_btn := Stage2Ui.button("存 %d" % put, Vector2(72, 30))
			put_btn.pressed.connect(_on_deposit_pressed.bind(str(item.get("item_id", "")), put, put_btn))
			row.add_child(put_btn)
			mine_box.add_child(row)
	mine_card.add_child(mine_box)
	columns.add_child(mine_card)
	_body.add_child(columns)

	var logs_card := Stage2Ui.card()
	var logs_box := Stage2Ui.vbox(5)
	logs_box.add_child(Stage2Ui.label("存取日志（近 7 天）", &"RowTitle", 15, Stage2Ui.TITLE))
	if logs.is_empty():
		logs_box.add_child(Stage2Ui.label("暂无存取记录", &"RowNote", 13, Stage2Ui.MUTED))
	else:
		for log_any in logs:
			var entry: Dictionary = log_any
			var action := str(entry.get("action", "deposit"))
			var action_text := "存入" if action == "deposit" else "取出"
			var line := "%s · %s %s %s ×%d · 仓库余 %d" % [
				Stage2.format_timestamp(int(entry.get("created_at", 0))),
				str(entry.get("member_name", "成员")),
				action_text,
				str(entry.get("item_name", entry.get("item_id", ""))),
				int(entry.get("qty", 0)),
				int(entry.get("balance_after", 0)),
			]
			logs_box.add_child(Stage2Ui.label(line, &"RowNote", 13, Stage2Ui.GREEN if action == "deposit" else Stage2Ui.DARK))
	logs_card.add_child(logs_box)
	_body.add_child(logs_card)
	_set_status("Mock 数据 · 存取后容量与日志立即刷新", false)

func _set_status(message: String, is_error: bool) -> void:
	_status.text = message
	_status.add_theme_color_override("font_color", Stage2Ui.RED if is_error else Stage2Ui.MUTED)

func _on_deposit_pressed(item_id: String, qty: int, button: Button) -> void:
	if button.disabled:
		return
	button.disabled = true
	_set_status("存入中…", false)
	var result: Dictionary = await Stage2.warehouse_deposit(item_id, qty)
	var is_error := not bool(result.get("ok", false))
	var message := ""
	if is_error:
		message = "存入失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
	else:
		var data: Dictionary = result.get("data", {})
		message = "已存入 %s ×%d（仓库余 %d，容量 %d/%d）" % [
			str(data.get("name", "")),
			int(data.get("qty", 0)),
			int(data.get("warehouse_item_qty", 0)),
			int(data.get("warehouse_used", 0)),
			int(data.get("warehouse_capacity", 0)),
		]
	await refresh()
	_set_status(message, is_error)

func _on_withdraw_pressed(item_id: String, qty: int, button: Button) -> void:
	if button.disabled:
		return
	button.disabled = true
	_set_status("取出中…", false)
	var result: Dictionary = await Stage2.warehouse_withdraw(item_id, qty)
	var is_error := not bool(result.get("ok", false))
	var message := ""
	if is_error:
		message = "取出失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
	else:
		var data: Dictionary = result.get("data", {})
		message = "已取出 %s ×%d（仓库余 %d，容量 %d/%d）" % [
			str(data.get("name", "")),
			int(data.get("qty", 0)),
			int(data.get("warehouse_item_qty", 0)),
			int(data.get("warehouse_used", 0)),
			int(data.get("warehouse_capacity", 0)),
		]
	await refresh()
	_set_status(message, is_error)
