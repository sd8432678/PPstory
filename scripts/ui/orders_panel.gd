extends Control
## 订单面板：读取 v1 订单列表并交付（需求文案与可交付状态由 Protocol 归一化）。

signal order_delivered
## 交付成功：由农场场景刷新金币/仓库

@onready var _list: VBoxContainer = %OrderList
@onready var _status: Label = %OrderStatus

func _ready() -> void:
	%RefreshBtn.pressed.connect(refresh)
	%CloseBtn.pressed.connect(func() -> void: visible = false)

func refresh() -> void:
	_status.text = "加载中…"
	for child in _list.get_children():
		child.queue_free()

	var result: Dictionary = await Net.fetch_orders()
	if not bool(result.get("ok", false)):
		_status.text = "加载失败：" + str(result.get("msg", ""))
		return

	var orders := Protocol.orders(result.get("data", {}))
	_status.text = "共 %d 个订单" % orders.size() if not orders.is_empty() else "暂无订单"
	for order_any in orders:
		_list.add_child(_make_row(order_any))

func _make_row(order: Dictionary) -> Control:
	var row := HBoxContainer.new()
	row.add_theme_constant_override("separation", 10)

	var label := Label.new()
	label.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	label.text = "需求：%s　奖励 %d 金币" % [str(order.get("requirement_text", "—")), int(order.get("reward_coins", 0))]
	row.add_child(label)

	var order_id := str(order.get("id", ""))
	var status := str(order.get("status", "open"))
	var submit := Button.new()
	submit.text = "已交付" if status == "completed" else "交付"
	submit.disabled = order_id == "" or status != "open" or not bool(order.get("can_complete", false))
	submit.pressed.connect(_on_submit_pressed.bind(order_id, submit))
	row.add_child(submit)
	return row

func _on_submit_pressed(order_id: String, button: Button) -> void:
	button.disabled = true
	_status.text = "交付中…"
	var result: Dictionary = await Net.complete_order(order_id)
	if not bool(result.get("ok", false)):
		_status.text = "交付失败：" + str(result.get("msg", ""))
		button.disabled = false
		return
	_status.text = "订单已交付"
	order_delivered.emit()
	await refresh()
