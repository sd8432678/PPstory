extends Control
## 订单面板（阶段 1）：查询订单并提交，占位 UI。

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
		_status.text = "加载失败：" + str(result.get("message", ""))
		return

	var data: Dictionary = result.get("data", {})
	var orders_any: Variant = data.get("orders", [])
	var orders: Array = orders_any if typeof(orders_any) == TYPE_ARRAY else []
	_status.text = "共 %d 个订单" % orders.size() if not orders.is_empty() else "暂无订单"
	for order_any in orders:
		if typeof(order_any) == TYPE_DICTIONARY:
			_list.add_child(_make_row(order_any))

func _make_row(order: Dictionary) -> Control:
	var row := HBoxContainer.new()
	row.add_theme_constant_override("separation", 10)

	var label := Label.new()
	label.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	label.text = "%s × %d　奖励 %d 金币" % [
		str(order.get("crop_name", order.get("crop_id", "?"))),
		int(order.get("amount", 0)),
		int(order.get("reward_gold", 0)),
	]
	row.add_child(label)

	var order_id := str(order.get("id", ""))
	var submit := Button.new()
	submit.text = "提交"
	submit.disabled = order_id == "" or str(order.get("status", "open")) != "open"
	submit.pressed.connect(_on_submit_pressed.bind(order_id, submit))
	row.add_child(submit)
	return row

func _on_submit_pressed(order_id: String, button: Button) -> void:
	button.disabled = true
	_status.text = "提交中…"
	var result: Dictionary = await Net.submit_order(order_id)
	if not bool(result.get("ok", false)):
		_status.text = "提交失败：" + str(result.get("message", ""))
		button.disabled = false
		return
	_status.text = "订单已提交"
	await refresh()
