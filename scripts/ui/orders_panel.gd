extends Control
## 订单面板：按「可交付 / 筹备中 / 已结束」分组展示，已交付与过期订单置灰。

signal order_delivered
## 交付成功：由农场场景刷新金币/仓库

const GROUP_DELIVER := "deliver"
const GROUP_PENDING := "pending"
const GROUP_CLOSED := "closed"

@onready var _list: VBoxContainer = %OrderList
@onready var _status: Label = %OrderStatus

var _refresh_seq: int = 0

func _ready() -> void:
	%RefreshBtn.pressed.connect(refresh)
	%CloseBtn.pressed.connect(func() -> void: visible = false)

## 立即清空，避免多次刷新（手动 / 交付 / 推送）在同一帧残留旧行
func _clear_list() -> void:
	for child in _list.get_children():
		_list.remove_child(child)
		child.queue_free()

func refresh() -> void:
	_refresh_seq += 1
	var seq := _refresh_seq
	_status.text = "加载中…"
	_clear_list()

	var result: Dictionary = await Net.fetch_orders()
	if seq != _refresh_seq:
		return
	if not bool(result.get("ok", false)):
		_status.text = "加载失败：" + str(result.get("msg", ""))
		return

	var orders := Protocol.orders(result.get("data", {}))
	_clear_list()
	if orders.is_empty():
		_status.text = "暂无订单"
		return

	var deliver: Array = []
	var pending: Array = []
	var closed: Array = []
	for order_any in orders:
		var order: Dictionary = order_any
		var status := str(order.get("status", "open"))
		if status != "open":
			closed.append(order)
		elif bool(order.get("can_complete", false)):
			deliver.append(order)
		else:
			pending.append(order)

	_status.text = "可交 %d · 筹备 %d · 结束 %d" % [deliver.size(), pending.size(), closed.size()]
	_add_group("可交付", deliver, GROUP_DELIVER)
	_add_group("筹备中", pending, GROUP_PENDING)
	_add_group("已交付 / 已过期", closed, GROUP_CLOSED)

func _add_group(title: String, orders: Array, kind: String) -> void:
	if orders.is_empty():
		return
	var header := Label.new()
	header.text = "%s（%d）" % [title, orders.size()]
	header.custom_minimum_size = Vector2(0, 20)
	header.add_theme_font_size_override("font_size", 13)
	header.add_theme_color_override("font_color", Color(0.431373, 0.498039, 0.207843, 1) if kind == GROUP_DELIVER else Color(0.45, 0.38, 0.28, 0.8))
	_list.add_child(header)
	for order_any in orders:
		_list.add_child(_make_row(order_any, kind))

## 单行高度对齐夹板上的三行装饰线（行距 88，内容 66 居中），左侧留出画好的 34×34 方槽
func _make_row(order: Dictionary, kind: String) -> Control:
	var row := HBoxContainer.new()
	row.custom_minimum_size = Vector2(0, 88)
	row.add_theme_constant_override("separation", 8)

	var gutter := Control.new()
	gutter.custom_minimum_size = Vector2(34, 0)
	gutter.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	row.add_child(gutter)

	var label := Label.new()
	label.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	label.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	label.add_theme_font_size_override("font_size", 14)
	label.text = "需求：%s　奖励 %d 金币" % [str(order.get("requirement_text", "—")), int(order.get("reward_coins", 0))]
	label.text_overrun_behavior = TextServer.OVERRUN_TRIM_ELLIPSIS
	row.add_child(label)

	var order_id := str(order.get("id", ""))
	var button := Button.new()
	button.custom_minimum_size = Vector2(88, 60)
	button.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	match kind:
		GROUP_DELIVER:
			button.text = "交付"
			button.add_theme_color_override("font_color", Color(0.329412, 0.431373, 0.156863, 1))
			button.pressed.connect(_on_submit_pressed.bind(order_id, button))
		GROUP_PENDING:
			button.text = "材料不足"
			button.disabled = true
		_:
			button.text = "已交付" if str(order.get("status", "")) == "completed" else "已过期"
			button.disabled = true
			row.modulate = Color(1, 1, 1, 0.55)
	row.add_child(button)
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
