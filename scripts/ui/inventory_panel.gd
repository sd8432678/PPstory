extends Control
## 背包 / 仓库（UI 皮肤 v1：ui_inv_base 底板 + ui_inv_slot 单格九宫格，格数由代码决定）
## 槽位按 manifest 实测值：起点 (110,106)、列距 119、行距 109、单格 101×94，4 列 3 行 = 12 格。
## 格子只显示名称/数量/单价；点产物格选中后，在底部工具条里填数量并卖出（保留部分出售）。

signal sold(player: Dictionary)

const COLUMNS := 4
const ROWS := 3
const SLOTS := COLUMNS * ROWS
const SLOT_SIZE := Vector2(101, 94)
const SLOT_ORIGIN := Vector2(110, 106)
const SLOT_STEP := Vector2(119, 109)

@onready var _slots: Control = %SlotLayer
@onready var _status: Label = %InvStatus
@onready var _coins: Label = %InvCoins
@onready var _qty: SpinBox = %InvQty
@onready var _sell_btn: Button = %InvSellBtn

var _item_meta: Dictionary = {}
var _sell_prices: Dictionary = {}
var _coins_value: int = 0
var _busy: bool = false
var _selected_cell: Control = null
var _selected_item: Dictionary = {}
var _selected_price: int = 0
var _idle_status: String = ""

func _ready() -> void:
	%InvRefreshBtn.pressed.connect(refresh)
	%InvCloseBtn.pressed.connect(_on_close)
	_sell_btn.pressed.connect(_on_sell_clicked)
	_reset_selection()

func _on_close() -> void:
	_reset_selection()
	visible = false

func open(player: Dictionary, item_meta: Dictionary, sell_prices: Dictionary) -> void:
	_item_meta = item_meta
	_sell_prices = sell_prices
	_coins_value = int(player.get("coins", 0))
	visible = true
	await refresh()

func refresh() -> void:
	_reset_selection()
	_status.text = "加载中…"
	_coins.text = "金币 %s" % Protocol.group_digits(_coins_value)
	_clear_grid()

	var result: Dictionary = await Net.fetch_inventory()
	if not bool(result.get("ok", false)):
		_status.text = "读取仓库失败：" + str(result.get("msg", ""))
		return
	var items: Array = Protocol.inventory(result.get("data", {}))
	for i in SLOTS:
		var cell := _make_cell(items[i] if i < items.size() else {})
		cell.position = SLOT_ORIGIN + Vector2(SLOT_STEP.x * float(i % COLUMNS), SLOT_STEP.y * float(i / COLUMNS))
		cell.size = SLOT_SIZE
		_slots.add_child(cell)
	if items.is_empty():
		_idle_status = "仓库是空的，收获后产物会出现在这里"
	elif items.size() > SLOTS:
		_idle_status = "仓库已满（仅显示前 %d 格）" % SLOTS
	else:
		_idle_status = "点产物格选中，再选数量卖出"
	_status.text = _idle_status

func _clear_grid() -> void:
	for child in _slots.get_children():
		_slots.remove_child(child)
		child.queue_free()

## 单格 = ui_inv_slot 九宫格 + 名称/数量/单价（文字不压边）
func _make_cell(item: Dictionary) -> Control:
	var cell := PanelContainer.new()
	cell.theme_type_variation = &"InvSlot"

	var box := VBoxContainer.new()
	box.alignment = BoxContainer.ALIGNMENT_CENTER
	box.add_theme_constant_override("separation", 0)
	cell.add_child(box)

	if item.is_empty():
		var empty := Label.new()
		empty.text = "空"
		empty.theme_type_variation = &"RowNote"
		empty.add_theme_font_size_override("font_size", 12)
		empty.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
		box.add_child(empty)
		return cell

	var item_id := str(item.get("item_id", ""))
	var meta: Dictionary = _item_meta.get(item_id, {})
	var is_product := str(meta.get("type", "")) == "product"
	var price := int(_sell_prices.get(item_id, 0))

	var name_label := Label.new()
	name_label.text = str(item.get("name", item_id))
	name_label.theme_type_variation = &"RowTitle"
	name_label.add_theme_font_size_override("font_size", 13)
	name_label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	name_label.text_overrun_behavior = TextServer.OVERRUN_TRIM_ELLIPSIS
	box.add_child(name_label)

	var qty_label := Label.new()
	qty_label.text = "×%d" % int(item.get("qty", 0))
	qty_label.theme_type_variation = &"RowNote"
	qty_label.add_theme_font_size_override("font_size", 12)
	qty_label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	box.add_child(qty_label)

	var price_label := Label.new()
	price_label.text = "%d 金/个" % price if is_product else "种子"
	price_label.theme_type_variation = &"RowNote"
	price_label.add_theme_font_size_override("font_size", 11)
	price_label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	box.add_child(price_label)

	if is_product:
		cell.mouse_default_cursor_shape = Control.CURSOR_POINTING_HAND
		cell.gui_input.connect(_on_cell_input.bind(item, price, cell))
	return cell

func _on_cell_input(event: InputEvent, item: Dictionary, price: int, cell: Control) -> void:
	if event is InputEventMouseButton and event.pressed and event.button_index == MOUSE_BUTTON_LEFT:
		_select(item, price, cell)

func _select(item: Dictionary, price: int, cell: Control) -> void:
	_reset_selection()
	_selected_item = item
	_selected_price = price
	_selected_cell = cell
	cell.modulate = Color(1.12, 1.1, 1.0)
	_coins.visible = false
	_qty.visible = true
	_sell_btn.visible = true
	_qty.max_value = maxi(int(item.get("qty", 1)), 1)
	_qty.value = _qty.max_value
	_status.text = "%s ×%d · %d 金/个" % [
		str(item.get("name", "产物")), int(item.get("qty", 0)), price,
	]

func _reset_selection() -> void:
	if _selected_cell != null and is_instance_valid(_selected_cell):
		_selected_cell.modulate = Color.WHITE
	_selected_cell = null
	_selected_item = {}
	_selected_price = 0
	_qty.visible = false
	_sell_btn.visible = false
	_coins.visible = true
	if _idle_status != "":
		_status.text = _idle_status

func _on_sell_clicked() -> void:
	if _selected_item.is_empty():
		return
	await _on_sell_pressed(_selected_item, _selected_price, _qty, _sell_btn)

func _on_sell_pressed(item: Dictionary, price: int, qty: SpinBox, button: Button) -> void:
	if _busy:
		return
	_busy = true
	button.disabled = true
	var count := int(qty.value)
	_status.text = "出售中…"

	var result: Dictionary = await Net.sell_item(str(item.get("item_id", "")), count)
	_busy = false
	if not bool(result.get("ok", false)):
		var code := int(result.get("code", 0))
		var server_msg := str(result.get("msg", ""))
		match code:
			1006:
				_status.text = "物品不足：%s" % (server_msg if server_msg != "" else "仓库数量不够")
			1001:
				_status.text = "该物品不可出售" + ("：%s" % server_msg if server_msg != "" else "")
			_:
				_status.text = "出售失败：%s" % (server_msg if server_msg != "" else Protocol.error_text(code))
		button.disabled = false
		return

	var sale := Protocol.sell_result(result.get("data", {}))
	var player: Dictionary = sale.get("player", {})
	if not player.is_empty():
		_coins_value = int(player.get("coins", _coins_value))
		_coins.text = "金币 %s" % Protocol.group_digits(_coins_value)
		sold.emit(player)
	var sold_qty := int(sale.get("qty", count))
	var coins := int(sale.get("coins", price * count))
	await refresh()
	_status.text = "出售成功：%s ×%d，+%d 金币" % [str(sale.get("name", "产物")), sold_qty, coins]
