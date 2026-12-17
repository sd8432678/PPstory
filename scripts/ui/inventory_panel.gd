extends Control
## 背包 / 仓库（UI 皮肤 v1：固定 12 格，4 列 × 3 行）
## 格子按底图像素定位（槽 100×90，起点 (100,62)，列距 119.5、行距 109）；
## 只展示服务端库存；产物可卖（单价来自 /catalog，仅展示），种子不可出售。

signal sold(player: Dictionary)

const SLOTS := 12
const COLUMNS := 4
const SLOT_SIZE := Vector2(100, 90)
const SLOT_ORIGIN := Vector2(100, 62)
const SLOT_STEP := Vector2(119.5, 109.0)

@onready var _slots: Control = %SlotLayer
@onready var _status: Label = %InvStatus
@onready var _coins: Label = %InvCoins

var _item_meta: Dictionary = {}
var _sell_prices: Dictionary = {}
var _coins_value: int = 0
var _busy: bool = false

func _ready() -> void:
	%InvRefreshBtn.pressed.connect(refresh)
	%InvCloseBtn.pressed.connect(func() -> void: visible = false)

func open(player: Dictionary, item_meta: Dictionary, sell_prices: Dictionary) -> void:
	_item_meta = item_meta
	_sell_prices = sell_prices
	_coins_value = int(player.get("coins", 0))
	visible = true
	await refresh()

func refresh() -> void:
	_status.text = "加载中…"
	_coins.text = "金币 %d" % _coins_value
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
		_status.text = "仓库是空的，收获后产物会出现在这里"
	elif items.size() > SLOTS:
		_status.text = "产物可出售 · 仓库已满（仅显示前 %d 格）" % SLOTS
	else:
		_status.text = "产物可出售，种子不可出售"

func _clear_grid() -> void:
	for child in _slots.get_children():
		_slots.remove_child(child)
		child.queue_free()

func _make_cell(item: Dictionary) -> Control:
	var cell := VBoxContainer.new()
	cell.alignment = BoxContainer.ALIGNMENT_CENTER
	cell.add_theme_constant_override("separation", 1)

	if item.is_empty():
		var empty := Label.new()
		empty.text = "空"
		empty.add_theme_color_override("font_color", Color(0.45, 0.38, 0.28, 0.5))
		empty.add_theme_font_size_override("font_size", 12)
		empty.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
		cell.add_child(empty)
		return cell

	var item_id := str(item.get("item_id", ""))
	var meta: Dictionary = _item_meta.get(item_id, {})
	var is_product := str(meta.get("type", "")) == "product"
	var price := int(_sell_prices.get(item_id, 0))

	var name_label := Label.new()
	name_label.text = str(item.get("name", item_id))
	name_label.add_theme_font_size_override("font_size", 13)
	name_label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	name_label.text_overrun_behavior = TextServer.OVERRUN_TRIM_ELLIPSIS
	cell.add_child(name_label)

	var sub_label := Label.new()
	sub_label.text = "×%d · 种子" % int(item.get("qty", 0))
	sub_label.add_theme_font_size_override("font_size", 11)
	sub_label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	sub_label.add_theme_color_override("font_color", Color(0.45, 0.38, 0.28, 0.8))
	cell.add_child(sub_label)

	if not is_product:
		return cell

	sub_label.text = "×%d · %d 金/个" % [int(item.get("qty", 0)), price]
	sub_label.add_theme_color_override("font_color", Color(0.541176, 0.352941, 0.219608, 1))

	var qty := SpinBox.new()
	qty.min_value = 1
	qty.max_value = maxi(int(item.get("qty", 1)), 1)
	qty.step = 1
	qty.value = qty.max_value
	qty.custom_minimum_size = Vector2(0, 26)
	qty.get_line_edit().add_theme_font_size_override("font_size", 12)
	qty.get_line_edit().alignment = HORIZONTAL_ALIGNMENT_CENTER
	cell.add_child(qty)

	var button := Button.new()
	button.text = "卖出"
	button.theme_type_variation = &"BtnSm"
	button.custom_minimum_size = Vector2(0, 26)
	button.pressed.connect(_on_sell_pressed.bind(item, price, qty, button))
	cell.add_child(button)
	return cell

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
		_coins.text = "金币 %d" % _coins_value
		sold.emit(player)
	var sold_qty := int(sale.get("qty", count))
	var coins := int(sale.get("coins", price * count))
	await refresh()
	_status.text = "出售成功：%s ×%d，+%d 金币" % [str(sale.get("name", "产物")), sold_qty, coins]
