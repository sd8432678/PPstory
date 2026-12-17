extends Control
## 背包 / 仓库：GET /api/v1/inventory、POST /api/v1/warehouse/sell
## 只展示服务端库存；产物可卖（单价来自 /catalog，仅展示），种子不可出售。

signal sold(player: Dictionary)

@onready var _list: VBoxContainer = %InvList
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
	for child in _list.get_children():
		child.queue_free()

	var result: Dictionary = await Net.fetch_inventory()
	if not bool(result.get("ok", false)):
		_status.text = "读取仓库失败：" + str(result.get("msg", ""))
		return
	var items: Array = Protocol.inventory(result.get("data", {}))
	if items.is_empty():
		_status.text = "仓库是空的，收获后产物会出现在这里"
		return
	_status.text = "产物可出售，种子不可出售"
	for item_any in items:
		_list.add_child(_make_row(item_any))

func _make_row(item: Dictionary) -> Control:
	var row := HBoxContainer.new()
	row.add_theme_constant_override("separation", 10)

	var item_id := str(item.get("item_id", ""))
	var meta: Dictionary = _item_meta.get(item_id, {})
	var is_product := str(meta.get("type", "")) == "product"
	var price := int(_sell_prices.get(item_id, 0))

	var label := Label.new()
	label.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	label.text = "%s × %d" % [str(item.get("name", item_id)), int(item.get("qty", 0))]
	row.add_child(label)

	if not is_product:
		var note := Label.new()
		note.text = "种子不可出售"
		note.add_theme_color_override("font_color", Color(0.75, 0.75, 0.7, 0.8))
		row.add_child(note)
		row.modulate = Color(1, 1, 1, 0.6)
		return row

	var price_label := Label.new()
	price_label.text = "单价 %d 金币" % price
	row.add_child(price_label)

	var qty := SpinBox.new()
	qty.min_value = 1
	qty.max_value = maxi(int(item.get("qty", 1)), 1)
	qty.step = 1
	qty.value = qty.max_value
	qty.custom_minimum_size = Vector2(76, 0)
	row.add_child(qty)

	var button := Button.new()
	button.text = "出售"
	button.pressed.connect(_on_sell_pressed.bind(item, price, qty, button))
	row.add_child(button)
	return row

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
