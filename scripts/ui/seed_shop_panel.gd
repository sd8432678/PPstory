extends Control
## 种子商店（服务端 0.4.3）：GET /api/v1/shop/seeds、POST /api/v1/shop/seeds/buy
## UI 皮肤 v1：木柜 6 槽（3 列 × 2 行），槽位按底图像素对齐；文案全部引擎排版。

signal purchased(player: Dictionary)
## 购买成功：把最新 player（金币）回传给农场顶栏

@onready var _grid: GridContainer = %SeedGrid
@onready var _status: Label = %ShopStatus
@onready var _coins: Label = %ShopCoins

var _player_level: int = 1
var _coins_value: int = 0
var _busy: bool = false

func _ready() -> void:
	%RefreshBtn.pressed.connect(refresh)
	%CloseBtn.pressed.connect(func() -> void: visible = false)

func open(player: Dictionary) -> void:
	_player_level = int(player.get("level", 1))
	_coins_value = int(player.get("coins", 0))
	visible = true
	await refresh()

func refresh() -> void:
	_status.text = "加载中…"
	_coins.text = "金币 %s" % Protocol.group_digits(_coins_value)
	_clear_grid()

	var result: Dictionary = await Net.fetch_seed_shop()
	if not bool(result.get("ok", false)):
		_status.text = _error_text(int(result.get("code", 0)), str(result.get("msg", "")), 0, 0)
		return

	var shop := Protocol.seed_shop(result.get("data", {}))
	var items: Array = shop.get("items", [])
	_coins.text = "金币 %s" % Protocol.group_digits(_coins_value)
	if items.is_empty():
		_status.text = "当前等级没有可购买的种子"
		return
	_status.text = "共 %d 种种子 · 购买后自动刷新" % items.size()
	for item_any in items:
		_grid.add_child(_make_cell(item_any))

func _clear_grid() -> void:
	for child in _grid.get_children():
		_grid.remove_child(child)
		child.queue_free()

## 单格 = 一个木槽：种子名 / 单价与持有 / 数量 + 购买（排版按 typography.md）
func _make_cell(item: Dictionary) -> Control:
	var cell := VBoxContainer.new()
	cell.custom_minimum_size = Vector2(124, 128)
	cell.alignment = BoxContainer.ALIGNMENT_CENTER
	cell.add_theme_constant_override("separation", 2)

	var name_label := Label.new()
	name_label.text = str(item.get("seed_name", "种子"))
	name_label.theme_type_variation = &"HudNote"
	name_label.add_theme_font_size_override("font_size", 15)
	name_label.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	name_label.text_overrun_behavior = TextServer.OVERRUN_TRIM_ELLIPSIS
	cell.add_child(name_label)

	var locked := int(item.get("unlock_level", 1)) > _player_level
	if locked:
		var hint := Label.new()
		hint.text = "Lv.%d 解锁" % int(item.get("unlock_level", 1))
		hint.theme_type_variation = &"HudNote"
		hint.add_theme_font_size_override("font_size", 13)
		hint.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
		cell.add_child(hint)
		return cell

	var info := Label.new()
	info.text = "%d 金 · 持有 %d" % [int(item.get("price", 0)), int(item.get("owned", 0))]
	info.theme_type_variation = &"HudNote"
	info.add_theme_font_size_override("font_size", 13)
	info.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
	cell.add_child(info)

	var qty := SpinBox.new()
	qty.min_value = 1
	qty.max_value = 99
	qty.step = 1
	qty.value = 1
	qty.custom_minimum_size = Vector2(0, 26)
	qty.get_line_edit().add_theme_font_size_override("font_size", 12)
	qty.get_line_edit().alignment = HORIZONTAL_ALIGNMENT_CENTER
	cell.add_child(qty)

	var buy := Button.new()
	buy.text = "买"
	buy.theme_type_variation = &"BtnSm"
	buy.custom_minimum_size = Vector2(80, 34)
	buy.size_flags_horizontal = Control.SIZE_SHRINK_CENTER
	buy.pressed.connect(_on_buy_pressed.bind(item, qty, buy))
	cell.add_child(buy)

	return cell

func _on_buy_pressed(item: Dictionary, qty: SpinBox, button: Button) -> void:
	if _busy:
		return
	_busy = true
	button.disabled = true
	var count := int(qty.value)
	var price := int(item.get("price", 0))
	var crop_id := str(item.get("crop_id", ""))
	_status.text = "购买中…"

	var result: Dictionary = await Net.buy_seeds(crop_id, count)
	_busy = false
	if not bool(result.get("ok", false)):
		_status.text = _error_text(int(result.get("code", 0)), str(result.get("msg", "")), price, count)
		button.disabled = false
		return

	var purchase := Protocol.seed_purchase(result.get("data", {}))
	var player: Dictionary = purchase.get("player", {})
	if not player.is_empty():
		_coins_value = int(player.get("coins", _coins_value))
		_coins.text = "金币 %s" % Protocol.group_digits(_coins_value)
		purchased.emit(player)
	await refresh()
	_status.text = "购买成功：%s ×%d，花费 %d 金币（持有 %d）" % [
		str(item.get("seed_name", "种子")),
		int(purchase.get("qty", count)),
		int(purchase.get("cost", price * count)),
		int(item.get("owned", 0)) + int(purchase.get("qty", count)),
	]

## 错误码文案（0.4.3 起）：1008 金币不足 / 1006 物品不足 / 1003 等级不足 / 1001 参数有误
func _error_text(code: int, server_msg: String, price: int, qty: int) -> String:
	match code:
		1008:
			var need: int = maxi(price * qty - _coins_value, 0)
			return "金币不足：还差 %d 金币（单价 %d × %d）" % [need, price, qty]
		1006:
			return "物品不足：%s" % (server_msg if server_msg != "" else "背包容量或物品数量不足")
		1003:
			return "等级不足：%s" % (server_msg if server_msg != "" else "该种子尚未解锁")
		1001:
			return "购买参数有误：%s" % (server_msg if server_msg != "" else "数量必须大于 0")
		_:
			return "购买失败：%s" % (server_msg if server_msg != "" else Protocol.error_text(code))
