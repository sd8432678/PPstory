extends Control
## 订单面板：按「可交付 / 筹备中 / 已过期 / 已交付」分组。
## 0.4.7 起订单有 24 小时 TTL（测试实例 120 秒）：按服务端 expires_at 与 server_time 本地倒计时，
## 剩余不足 3 小时标红提示；归零后自动刷新，订单自动落到「已过期」分组。

signal order_delivered
## 交付成功：由农场场景刷新金币/仓库

const GROUP_DELIVER := "deliver"
const GROUP_PENDING := "pending"
const GROUP_EXPIRED := "expired"
const GROUP_DONE := "done"
## 过期前 3 小时提示（服务端 expiring_soon 同步兜底）
const SOON_SECONDS := 3 * 3600
## 订单需求/奖励图标：复用美术已有的 6 种成熟作物图（种子自动映射到对应作物）
const CROP_ICONS := {
	"wheat": preload("res://assets/art/crops/crop_wheat_s4.png"),
	"carrot": preload("res://assets/art/crops/crop_carrot_s4.png"),
	"corn": preload("res://assets/art/crops/crop_corn_s4.png"),
	"tomato": preload("res://assets/art/crops/crop_tomato_s4.png"),
	"pumpkin": preload("res://assets/art/crops/crop_pumpkin_s4.png"),
	"potato": preload("res://assets/art/crops/crop_potato_s4.png"),
}
const COIN_ICON := preload("res://assets/art/ui/ui_badge_coin.png")
## 作物原图 128×160 四周留白较多，裁掉留白后再当图标，避免需求行图标过小
const CROP_ICON_REGION := Rect2(16, 12, 96, 140)
## 图标固定绘制尺寸（不随容器拉伸）；作物按裁切后 96×140 的等比换算
const CROP_ICON_SIZE := Vector2(30, 44)
const REWARD_ICON_SIZE := Vector2(20, 29)
const COIN_ICON_SIZE := Vector2(20, 20)
## 固定行高与左侧槽宽：行内容一律裁剪，滚动后不会互相挤压
const ROW_HEIGHT := 89
const GUTTER_WIDTH := 73

@onready var _list: VBoxContainer = %OrderList
@onready var _status: Label = %OrderStatus

var _refresh_seq: int = 0
## 每个进行中的订单一行，用于每秒刷新倒计时：{label, expires_at, order_id}
var _rows: Array = []
var _tick_left: float = 0.0
var _expired_refresh_pending: bool = false
## 服务端过期后会直接从 /orders 删除，客户端留一份本地记忆，保证「已过期」分组可见
var _known_open: Dictionary = {}
var _expired_memory: Array = []
var _delivered_ids: Dictionary = {}
var _poll_left: float = 30.0
var _poll_busy: bool = false
var _icon_cache: Dictionary = {}

func _ready() -> void:
	%RefreshBtn.pressed.connect(refresh)
	%CloseBtn.pressed.connect(func() -> void: visible = false)
	set_process(false)

func _process(delta: float) -> void:
	if not visible:
		set_process(false)
		return
	_tick_left -= delta
	if _tick_left > 0.0:
		return
	_tick_left = 1.0
	_tick_countdowns()
	_poll_left -= 1.0
	if _poll_left <= 0.0 and not _poll_busy:
		_poll()

## 立即清空，避免多次刷新（手动 / 交付 / 推送）在同一帧残留旧行
func _clear_list() -> void:
	for child in _list.get_children():
		_list.remove_child(child)
		child.queue_free()
	_rows.clear()

func refresh() -> void:
	_refresh_seq += 1
	var seq := _refresh_seq
	_status.text = "加载中…"
	_clear_list()
	_expired_refresh_pending = false

	var result: Dictionary = await Net.fetch_orders()
	if seq != _refresh_seq:
		return
	if not bool(result.get("ok", false)):
		_status.text = "加载失败：" + str(result.get("msg", ""))
		return

	var orders := Protocol.orders(result.get("data", {}))
	_remember_disappeared(orders)
	_clear_list()

	var deliver: Array = []
	var pending: Array = []
	var expired: Array = []
	var done: Array = []
	var soon := 0
	for order_any in orders:
		var order: Dictionary = order_any
		var status := str(order.get("status", "open"))
		if status == "expired":
			expired.append(order)
			continue
		if status != "open":
			done.append(order)
			continue
		if _is_expiring_soon(order):
			soon += 1
		if bool(order.get("can_complete", false)):
			deliver.append(order)
		else:
			pending.append(order)

	# 服务端已删除的过期订单补进「已过期」
	for old_any in _expired_memory:
		var old: Dictionary = old_any
		var dup := false
		for item_any in expired:
			if str((item_any as Dictionary).get("id", "")) == str(old.get("id", "")):
				dup = true
				break
		if not dup:
			expired.append(old)

	if deliver.is_empty() and pending.is_empty() and expired.is_empty() and done.is_empty():
		_status.text = "暂无订单"
		return

	var summary := "可交 %d · 筹备 %d" % [deliver.size(), pending.size()]
	if soon > 0:
		# 底部状态区可用宽度约 236px：带预警计数时拆两行，避免「已过期 / 已交付」被省略号截断
		summary += " · 3 小时内过期 %d\n已过期 %d · 已交付 %d" % [soon, expired.size(), done.size()]
	else:
		summary += " · 已过期 %d · 已交付 %d" % [expired.size(), done.size()]
	_status.text = summary

	_add_group("可交付", deliver, GROUP_DELIVER)
	_add_group("筹备中", pending, GROUP_PENDING)
	_add_group("已过期", expired, GROUP_EXPIRED)
	_add_group("已交付", done, GROUP_DONE)
	set_process(true)
	_tick_left = 1.0

func _add_group(title: String, orders: Array, kind: String) -> void:
	if orders.is_empty():
		return
	var header := Label.new()
	header.text = "%s（%d）" % [title, orders.size()]
	header.custom_minimum_size = Vector2(0, 22)
	header.clip_text = true
	header.theme_type_variation = &"PanelSub"
	header.add_theme_font_size_override("font_size", 15)
	if kind == GROUP_DELIVER:
		header.add_theme_color_override("font_color", Color(0.431373, 0.498039, 0.207843, 1))
	elif kind == GROUP_EXPIRED:
		header.add_theme_color_override("font_color", Color(0.752941, 0.27451, 0.227451, 1))
	_list.add_child(header)
	for order_any in orders:
		_list.add_child(_make_row(order_any, kind))

## 单行：左侧留出画好的 44×44 方槽，行距 89 对齐夹板三行装饰线
## 单行：固定 89px 高、内容裁剪；左侧固定 73px 槽放需求作物图标（尺寸固定不拉伸）
func _make_row(order: Dictionary, kind: String) -> Control:
	var row := Control.new()
	row.custom_minimum_size = Vector2(0, ROW_HEIGHT)
	row.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	row.clip_contents = true

	var hbox := HBoxContainer.new()
	hbox.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
	hbox.add_theme_constant_override("separation", 8)
	row.add_child(hbox)

	var gutter := HBoxContainer.new()
	gutter.custom_minimum_size = Vector2(GUTTER_WIDTH, 0)
	gutter.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	gutter.alignment = BoxContainer.ALIGNMENT_CENTER
	gutter.add_theme_constant_override("separation", 3)
	var requirements: Array = order.get("requirements", [])
	for i in mini(requirements.size(), 2):
		var req: Dictionary = requirements[i]
		var slot_icon := _crop_icon(str(req.get("item_id", "")))
		if slot_icon != null:
			gutter.add_child(_icon_rect(slot_icon, CROP_ICON_SIZE))
	hbox.add_child(gutter)

	var text_box := VBoxContainer.new()
	text_box.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	text_box.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	text_box.add_theme_constant_override("separation", 2)
	text_box.clip_contents = true
	hbox.add_child(text_box)

	# 需求行：单行省略，绝不撑宽行
	var req_row := HBoxContainer.new()
	req_row.add_theme_constant_override("separation", 3)
	req_row.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	var title := Label.new()
	title.theme_type_variation = &"RowTitle"
	title.text = "需求：%s" % str(order.get("requirement_text", "—"))
	title.text_overrun_behavior = TextServer.OVERRUN_TRIM_ELLIPSIS
	title.clip_text = true
	title.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	req_row.add_child(title)
	text_box.add_child(req_row)

	# 奖励行：金币图标 + 金币/物品文字（倒计时复用这个 Label）
	var reward_row := HBoxContainer.new()
	reward_row.add_theme_constant_override("separation", 4)
	reward_row.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	reward_row.add_child(_icon_rect(COIN_ICON, COIN_ICON_SIZE))
	for reward_any in order.get("reward_items", []):
		var reward: Dictionary = reward_any
		var icon := _crop_icon(str(reward.get("item_id", "")))
		if icon != null:
			reward_row.add_child(_icon_rect(icon, REWARD_ICON_SIZE))
	var sub := Label.new()
	sub.theme_type_variation = &"RowNote"
	sub.text = _reward_text(order)
	sub.text_overrun_behavior = TextServer.OVERRUN_TRIM_ELLIPSIS
	sub.clip_text = true
	sub.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	reward_row.add_child(sub)
	text_box.add_child(reward_row)

	var order_id := str(order.get("id", ""))
	var expires_at := int(order.get("expires_at", 0))
	var button := Button.new()
	button.theme_type_variation = &"BtnSm"
	button.custom_minimum_size = Vector2(80, 36)
	button.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	hbox.add_child(button)
	match kind:
		GROUP_DELIVER:
			button.text = "交付"
			button.add_theme_color_override("font_color", Color(0.329412, 0.431373, 0.156863, 1))
			button.pressed.connect(_on_submit_pressed.bind(order_id, button))
		GROUP_PENDING:
			button.text = "材料不足"
			button.disabled = true
		GROUP_EXPIRED:
			button.text = "已过期"
			button.disabled = true
			row.modulate = Color(1, 1, 1, 0.55)
			sub.text = _reward_text(order) + " · 已过期"
			sub.add_theme_color_override("font_color", Color(0.752941, 0.27451, 0.227451, 0.8))
		_:
			button.text = "已交付"
			button.disabled = true
			row.modulate = Color(1, 1, 1, 0.55)

	if kind == GROUP_DELIVER or kind == GROUP_PENDING:
		if expires_at > 0:
			var threshold := _soon_threshold_ms(order)
			_rows.append({"label": sub, "expires_at": expires_at, "threshold": threshold, "order_id": order_id})
			_apply_countdown(sub, expires_at, threshold)
	return row

func _remaining_ms(expires_at: int) -> int:
	return expires_at - Net.server_now_ms()

## 奖励行文字：金币 + 可选奖励物品（用「、」分隔，避免与倒计时的「 · 」冲突）
func _reward_text(order: Dictionary) -> String:
	var parts := PackedStringArray(["奖励 %d 金币" % int(order.get("reward_coins", 0))])
	for reward_any in order.get("reward_items", []):
		if typeof(reward_any) != TYPE_DICTIONARY:
			continue
		var reward: Dictionary = reward_any
		parts.append("%s ×%d" % [str(reward.get("name", reward.get("item_id", "物品"))), int(reward.get("qty", 0))])
	return "、".join(parts)

func _crop_icon(item_id: String) -> Texture2D:
	var key := item_id
	if key.ends_with("_seed"):
		key = key.trim_suffix("_seed")
	if not CROP_ICONS.has(key):
		return null
	if not _icon_cache.has(key):
		var atlas := AtlasTexture.new()
		atlas.atlas = CROP_ICONS[key]
		atlas.region = CROP_ICON_REGION
		_icon_cache[key] = atlas
	return _icon_cache[key]

func _icon_rect(texture: Texture2D, size: Vector2) -> TextureRect:
	var icon := TextureRect.new()
	icon.texture = texture
	icon.custom_minimum_size = size
	icon.expand_mode = TextureRect.EXPAND_IGNORE_SIZE
	icon.stretch_mode = TextureRect.STRETCH_KEEP_ASPECT_CENTERED
	icon.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	icon.mouse_filter = Control.MOUSE_FILTER_IGNORE
	return icon

func _is_expiring_soon(order: Dictionary) -> bool:
	if bool(order.get("expiring_soon_from_server", false)):
		return bool(order.get("expiring_soon", false))
	var expires_at := int(order.get("expires_at", 0))
	if expires_at <= 0:
		return false
	return _remaining_ms(expires_at) <= SOON_SECONDS * 1000

## 每秒刷新倒计时；归零后自动刷新一次，让订单落进「已过期」分组
func _tick_countdowns() -> void:
	if _rows.is_empty():
		return
	var any_expired := false
	for entry_any in _rows:
		var entry: Dictionary = entry_any
		var label: Label = entry.get("label")
		if label == null or not is_instance_valid(label):
			continue
		var expires_at := int(entry.get("expires_at", 0))
		if _apply_countdown(label, expires_at, int(entry.get("threshold", SOON_SECONDS * 1000))):
			any_expired = true
	if any_expired and not _expired_refresh_pending:
		_expired_refresh_pending = true
		_status.text = "有订单已过期，正在刷新…"
		await refresh()

## 预警阈值：服务端下发 expiring_soon 时以它为准（线上 3h / staging 60s）；
## 本地兜底取 min(3h, 总 TTL 的一半)，这样 120 秒的测试实例不会一开局就标红。
func _soon_threshold_ms(order: Dictionary) -> int:
	var created := int(order.get("created_at", 0))
	var expires_at := int(order.get("expires_at", 0))
	if created > 0 and expires_at > created:
		return mini(SOON_SECONDS * 1000, (expires_at - created) / 2)
	return SOON_SECONDS * 1000

## 返回 true 表示该订单已过期
func _apply_countdown(label: Label, expires_at: int, threshold_ms: int = SOON_SECONDS * 1000) -> bool:
	if not is_instance_valid(label):
		return false
	var left := _remaining_ms(expires_at)
	var reward := label.text.split(" · ")[0]
	if left <= 0:
		label.text = reward + " · 已过期"
		label.add_theme_color_override("font_color", Color(0.752941, 0.27451, 0.227451, 1))
		return true
	var text := reward + " · " + _format_left(left)
	if left <= threshold_ms:
		label.text = text + "（即将过期）"
		label.add_theme_color_override("font_color", Color(0.752941, 0.27451, 0.227451, 1))
	else:
		label.text = text
		label.remove_theme_color_override("font_color")
	return false

func _format_left(ms: int) -> String:
	var total := maxi(ms, 0) / 1000
	var days := total / 86400
	var hours := (total % 86400) / 3600
	var minutes := (total % 3600) / 60
	var seconds := total % 60
	if days > 0:
		return "剩 %d 天 %d 小时" % [days, hours]
	if hours > 0:
		return "剩 %d 小时 %02d 分" % [hours, minutes]
	if minutes > 0:
		return "剩 %d 分 %02d 秒" % [minutes, seconds]
	return "剩 %d 秒" % seconds

## 记录上一轮还在、这一轮消失的进行中订单（服务端到期删除），并清掉已交付的
func _remember_disappeared(orders: Array) -> void:
	var current: Dictionary = {}
	for order_any in orders:
		var order: Dictionary = order_any
		if str(order.get("status", "")) == "open":
			current[str(order.get("id", ""))] = order
	for order_id in _known_open.keys():
		if current.has(order_id) or _delivered_ids.has(order_id):
			continue
		_expired_memory.append(_known_open[order_id])
		if _expired_memory.size() > 5:
			_expired_memory.pop_front()
	_known_open = current

## 面板打开时每 30 秒对一次服务端，接住刷新点补进来的新订单
func _poll() -> void:
	_poll_left = 30.0
	_poll_busy = true
	var result: Dictionary = await Net.fetch_orders()
	_poll_busy = false
	if not bool(result.get("ok", false)):
		return
	var ids: Dictionary = {}
	for order_any in Protocol.orders(result.get("data", {})):
		var order: Dictionary = order_any
		if str(order.get("status", "")) == "open":
			ids[str(order.get("id", ""))] = true
	if ids.size() != _known_open.size() or not _same_ids(ids):
		await refresh()

func _same_ids(ids: Dictionary) -> bool:
	for order_id in ids.keys():
		if not _known_open.has(order_id):
			return false
	return true

func _on_submit_pressed(order_id: String, button: Button) -> void:
	_delivered_ids[order_id] = true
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
