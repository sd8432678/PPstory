extends Node2D
## 农场场景：登录态校验 → 农场快照 → 播种/收获/解锁 → 订单 → 邻居农场偷菜。
## 协议字段解析在 Protocol，请求在 Net；本场景只做流程与表现。

const LOGIN_SCENE := "res://scenes/login/login.tscn"
const DEFAULT_CROP_NAME := "小麦"
const TOAST_SECONDS := 2.5

enum Mode { MY_FARM, NEIGHBOR }

@onready var _grid: FarmGrid = $FarmGrid
@onready var _camera: Camera2D = $Camera2D
@onready var _player_label: Label = %PlayerLabel
@onready var _gold_label: Label = %GoldLabel
@onready var _ws_label: Label = %WsLabel
@onready var _selection_label: Label = %SelectionLabel
@onready var _hint_label: Label = %HintLabel
@onready var _toast_box: PanelContainer = %ToastBox
@onready var _toast_label: Label = %Toast
@onready var _orders_panel: Control = %OrdersPanel
@onready var _seed_picker: Control = %SeedPicker
@onready var _seed_options_box: VBoxContainer = %SeedOptions
@onready var _shop_panel: Control = %SeedShopPanel
@onready var _inventory_panel: Control = %InventoryPanel
@onready var _exp_bar: ProgressBar = %ExpBar
@onready var _exp_label: Label = %ExpLabel
@onready var _next_goal_label: Label = %NextGoalLabel
@onready var _newbie_title: Label = %NewbieTitle
@onready var _newbie_step: Label = %NewbieStep
@onready var _newbie_progress: Label = %NewbieProgress
@onready var _newbie_bar: ProgressBar = %NewbieBar
@onready var _neighbor_panel: Control = %NeighborPanel
@onready var _neighbor_list: VBoxContainer = %NeighborList
@onready var _neighbor_status: Label = %NeighborStatus
@onready var _plant_button: Button = %PlantBtn
@onready var _harvest_button: Button = %HarvestBtn
@onready var _steal_button: Button = %StealBtn
@onready var _back_button: Button = %BackBtn
@onready var _unlock_panel: Control = %UnlockPanel
@onready var _unlock_info: Label = %UnlockInfo
@onready var _unlock_wallet: Label = %UnlockWallet
@onready var _unlock_confirm: Button = %UnlockConfirmBtn
@onready var _tribe_btn: Button = %TribeBtn
@onready var _tribe_dot: Label = %TribeDot
@onready var _tribe_panel: Control = %TribePanel
@onready var _guard_buff_label: Label = %GuardBuffLabel
@onready var _aid_buff_label: Label = %AidBuffLabel

var _mode: Mode = Mode.MY_FARM
var _neighbor_id: String = ""
var _neighbor_name: String = ""
var _farm: Dictionary = {}
var _player: Dictionary = {}
var _busy: bool = false
var _toast_left: float = 0.0
var _unlock_index: int = -1
var _unlock_level: int = 1
var _unlock_coins: int = 0
var _refresh_pending: bool = false
var _last_tick_second: int = -1
var _levels: Array = []          # /catalog 等级表（cumulative_xp / xp_to_next）
var _item_meta: Dictionary = {}  # item_id -> {name, type}
var _sell_prices: Dictionary = {}# 产物 item_id -> 单价（仅展示）
var _catalog_ready: bool = false
var _newbie: Dictionary = {}     # 新手链视图（Protocol.newbie）
var _plant_index: int = -1       # 待播种地块（种子选择弹窗用）
var _order_watch_left: float = 60.0  # 订单 TTL 盯梢（面板没开也要能提示）
var _barn_place_pending: bool = false
var _order_watch_busy: bool = false
var _expiring_notified: Dictionary = {}  # 已提示过的订单 id
var _aid_records_busy: bool = false       # C6 被帮助记录请求中

func _ready() -> void:
	Net.unauthorized.connect(_on_unauthorized)
	Ws.connected.connect(_on_ws_connected)
	Ws.disconnected.connect(_on_ws_disconnected)
	Ws.ws_event.connect(_on_ws_event)
	_grid.plot_selected.connect(_on_plot_selected)
	%RefreshBtn.pressed.connect(_on_refresh_pressed)
	%OrdersBtn.pressed.connect(_on_orders_pressed)
	%ShopBtn.pressed.connect(_on_shop_pressed)
	%InventoryBtn.pressed.connect(_on_inventory_pressed)
	%NeighborBtn.pressed.connect(_on_neighbor_pressed)
	_tribe_btn.pressed.connect(_on_tribe_pressed)
	_tribe_panel.connect("closed", _on_tribe_panel_closed)
	%LogoutBtn.pressed.connect(_on_logout_pressed)
	%NeighborRefreshBtn.pressed.connect(_refresh_neighbors)
	%NeighborCloseBtn.pressed.connect(func() -> void: _neighbor_panel.visible = false)
	%UnlockCloseBtn.pressed.connect(func() -> void: _unlock_panel.visible = false)
	_unlock_confirm.pressed.connect(_on_unlock_confirm_pressed)
	%SeedPickerCloseBtn.pressed.connect(func() -> void: _seed_picker.visible = false)
	_plant_button.pressed.connect(_on_plant_pressed)
	_harvest_button.pressed.connect(_on_harvest_pressed)
	_steal_button.pressed.connect(_on_steal_pressed)
	_back_button.pressed.connect(_on_back_pressed)
	_orders_panel.order_delivered.connect(_on_order_delivered)
	_shop_panel.purchased.connect(_merge_player)
	_inventory_panel.sold.connect(_on_items_sold)

	_toast_box.visible = false
	_neighbor_panel.visible = false
	_unlock_panel.visible = false
	_tribe_dot.visible = false
	_guard_buff_label.text = ""
	_guard_buff_label.visible = false
	_aid_buff_label.text = ""
	_ws_label.text = Ws.status_text()
	_ws_label.visible = not Ws.is_open()
	_update_action_bar()

	if not Net.is_logged_in():
		_go_login()
		return
	Ws.ensure_connected()
	await _enter_my_farm()

func _process(delta: float) -> void:
	if _toast_left > 0.0:
		_toast_left -= delta
		if _toast_left <= 0.0:
			_toast_box.visible = false

	_ws_label.text = Ws.status_text()
	_ws_label.visible = not Ws.is_open()

	# 倒计时只用 server_time 校准后的时间；每秒推进一次成熟判定与文案
	var second := int(Net.server_now_ms() / 1000)
	if second != _last_tick_second:
		_last_tick_second = second
		if _mark_ripened_plots():
			_grid.render_farm(_farm)
		else:
			_grid.refresh_crops()
		_update_action_bar()
		_update_farm_buffs()

	if _refresh_pending and not _busy:
		_refresh_pending = false
		await _load_farm(_neighbor_id if _mode == Mode.NEIGHBOR else "")

	_watch_order_expiry(delta)
	if _barn_place_pending:
		_barn_place_pending = false
		_grid.place_barn()

## 把 ripe_at 已到的生长中地块切到 ripe（服务端状态由 ripe_at 推导）
func _mark_ripened_plots() -> bool:
	var changed := false
	var now := Net.server_now_ms()
	for plot_any in _farm.get("plots", []):
		if typeof(plot_any) != TYPE_DICTIONARY:
			continue
		var plot: Dictionary = plot_any
		if str(plot.get("state", "")) != "growing":
			continue
		var ripe_at := int(plot.get("ripe_at", 0))
		if ripe_at > 0 and now >= ripe_at:
			plot["state"] = "ripe"
			changed = true
	return changed

## 地块显示状态：服务端可能只给 growing + ripe_at，客户端按校时后的时间推导
func _plot_state(plot: Dictionary) -> String:
	var state := str(plot.get("state", "empty"))
	if state == "growing":
		var ripe_at := int(plot.get("ripe_at", 0))
		if ripe_at > 0 and Net.server_now_ms() >= ripe_at:
			return "ripe"
	return state

## 剩余秒数：优先 ripe_at 与 server_time 的差值；缺字段时退回服务端 remain_seconds
func _remain_seconds(plot: Dictionary) -> int:
	var ripe_at := int(plot.get("ripe_at", 0))
	if ripe_at <= 0:
		return maxi(int(plot.get("remain_seconds", 0)), 0)
	return maxi(int(ceil((ripe_at - Net.server_now_ms()) / 1000.0)), 0)

# ---------------------------------------------------------------- 流程

func _enter_my_farm() -> void:
	_mode = Mode.MY_FARM
	_neighbor_id = ""
	%NewbiePanel.visible = true
	await _ensure_catalog()
	await _load_farm("")
	await _refresh_newbie()
	_refresh_tribe_dot()

func _load_farm(target_id: String) -> void:
	_refresh_pending = false
	_set_busy(true)
	var result: Dictionary
	if target_id == "":
		result = await Net.fetch_farm()
	else:
		result = await Net.fetch_farm_of(target_id)
	if not bool(result.get("ok", false)):
		_set_busy(false)
		_toast("查询农场失败：" + str(result.get("msg", "")))
		if target_id != "":
			await _enter_my_farm()
		return
	_apply_farm(Protocol.farm(result.get("data", {})))
	_frame_grid()
	_set_busy(false)

func _apply_farm(farm: Dictionary) -> void:
	_farm = farm
	var player: Dictionary = farm.get("player", {})
	if _mode == Mode.MY_FARM:
		if str(player.get("id", "")) == "":
			player = Net.player
		_player = player
		_player_label.text = "%s · Lv.%d" % [
			str(player.get("name", "农夫")),
			int(player.get("level", 1)),
		]
		_gold_label.text = "金币 %s · 地块 %d/%d" % [
			Protocol.group_digits(int(player.get("coins", 0))),
			int(farm.get("plot_count", 0)),
			Protocol.PLOT_COUNT,
		]
	else:
		_player_label.text = "邻居 · %s · Lv.%d" % [str(player.get("name", "邻居")), int(player.get("level", 1))]
		_gold_label.text = "金币 —"
	_grid.render_farm(farm)
	_update_progress_ui()
	_update_action_bar()
	_update_farm_buffs()
	if _mode == Mode.MY_FARM:
		_refresh_aid_records()
	else:
		_aid_buff_label.text = ""
		_aid_buff_label.tooltip_text = ""
		_aid_buff_label.visible = false

## /catalog 只需拉一次：等级表、物品类型、产物单价（展示用）
func _ensure_catalog() -> void:
	if _catalog_ready:
		return
	var result: Dictionary = await Net.fetch_catalog()
	if not bool(result.get("ok", false)):
		return
	var cat := Protocol.catalog(result.get("data", {}))
	_levels = cat.get("levels", [])
	_item_meta = cat.get("items", {})
	_sell_prices = cat.get("sell_prices", {})
	_catalog_ready = not _levels.is_empty()
	_update_progress_ui()

## 新手链进度由服务端结算，客户端每次动作后拉取最新（不自行判定完成）
func _refresh_newbie() -> void:
	var result: Dictionary = await Net.fetch_newbie()
	if not bool(result.get("ok", false)):
		_newbie_title.text = "新手引导"
		_newbie_step.text = "引导进度加载失败"
		_newbie_progress.text = str(result.get("msg", ""))
		return
	_newbie = Protocol.newbie(result.get("data", {}))
	_update_newbie_ui()
	_update_progress_ui()

func _update_newbie_ui() -> void:
	var total := int(_newbie.get("total", 0))
	var completed := int(_newbie.get("completed", 0))
	var current: Dictionary = _newbie.get("current", {})
	if not bool(_newbie.get("enabled", false)) or total == 0 or current.is_empty():
		_newbie_title.text = "新手引导"
		_newbie_step.text = "新手引导已完成"
		_newbie_progress.text = "自由经营你的农场吧"
		_newbie_bar.max_value = 1.0
		_newbie_bar.value = 1.0
		return
	_newbie_title.text = "新手引导 %d/%d" % [completed, total]
	var target := maxi(int(current.get("target", 1)), 1)
	var progress := clampi(int(current.get("progress", 0)), 0, target)
	_newbie_step.text = "当前：%s" % str(current.get("title", ""))
	var condition := str(current.get("condition", ""))
	var condition_text := condition + " · " if condition != "" else ""
	_newbie_progress.text = "%s进度 %d/%d · %s" % [
		condition_text, progress, target, _reward_text(current),
	]
	_newbie_bar.max_value = float(target)
	_newbie_bar.value = float(progress)

## 奖励只展示服务端给的数值（0.4.5 起可能同时有经验与金币）
func _reward_text(step: Dictionary) -> String:
	var parts := PackedStringArray()
	if int(step.get("xp", 0)) > 0:
		parts.append("+%d 经验" % int(step.get("xp", 0)))
	if int(step.get("coins", 0)) > 0:
		parts.append("+%d 金币" % int(step.get("coins", 0)))
	if parts.is_empty():
		return "无额外奖励"
	return "奖励 " + " ".join(parts)

## 顶栏经验条：按 /catalog 等级表与 player.exp（累计经验）计算
func _update_progress_ui() -> void:
	var level := int(_player.get("level", 1))
	var exp := int(_player.get("exp", 0))
	var info: Dictionary = {}
	for entry_any in _levels:
		var entry: Dictionary = entry_any
		if int(entry.get("level", 0)) == level:
			info = entry
			break
	if info.is_empty():
		_exp_bar.max_value = 1.0
		_exp_bar.value = 0.0
		_exp_label.text = "Lv.%d · 经验 %d" % [level, exp]
		_update_next_goal()
		return
	var base := int(info.get("cumulative_xp", 0))
	var to_next: Variant = info.get("xp_to_next", null)
	if to_next == null:
		_exp_bar.max_value = 1.0
		_exp_bar.value = 1.0
		_exp_label.text = "Lv.%d · 已满级" % level
	else:
		var need := maxi(int(to_next), 1)
		var gained := clampi(exp - base, 0, need)
		_exp_bar.max_value = float(need)
		_exp_bar.value = float(gained)
		_exp_label.text = "Lv.%d · %d/%d（还差 %d）" % [level, gained, need, maxi(need - gained, 0)]
	_update_next_goal()

## 下一目标优先显示新手链当前步骤，否则显示升级所需经验
func _update_next_goal() -> void:
	var current: Dictionary = _newbie.get("current", {})
	if not current.is_empty() and bool(_newbie.get("enabled", true)):
		var target := maxi(int(current.get("target", 1)), 1)
		var progress := clampi(int(current.get("progress", 0)), 0, target)
		_next_goal_label.text = "下一目标：%s（%d/%d，还差 %d）· %s" % [
			str(current.get("title", "")), progress, target, maxi(target - progress, 0), _reward_text(current),
		]
		return
	_next_goal_label.text = "下一目标：%s" % _level_goal_text()

func _level_goal_text() -> String:
	var level := int(_player.get("level", 1))
	var exp := int(_player.get("exp", 0))
	for entry_any in _levels:
		var entry: Dictionary = entry_any
		if int(entry.get("level", 0)) != level:
			continue
		var to_next: Variant = entry.get("xp_to_next", null)
		if to_next == null:
			return "已达最高等级"
		var base := int(entry.get("cumulative_xp", 0))
		var remain := maxi(base + int(to_next) - exp, 0)
		return "升到 Lv.%d（还差 %d 经验）" % [level + 1, remain]
	return "继续经营农场"

## 相机对准网格内容，按视野大小自适应缩放（避开顶部状态区与底部操作栏）
## 订单 TTL 盯梢：面板没打开也每分钟对一次服务端，3 小时内到期的订单主动提示（每个订单只提示一次）
func _watch_order_expiry(delta: float) -> void:
	if not Net.is_logged_in() or _mode != Mode.MY_FARM:
		return
	_order_watch_left -= delta
	if _order_watch_left > 0.0:
		return
	_order_watch_left = 60.0
	if _orders_panel.visible or _order_watch_busy:
		return
	_order_watch_busy = true
	var result: Dictionary = await Net.fetch_orders()
	_order_watch_busy = false
	if not bool(result.get("ok", false)):
		return
	var now := Net.server_now_ms()
	var fresh: Array = []
	for order_any in Protocol.orders(result.get("data", {})):
		var order: Dictionary = order_any
		if str(order.get("status", "")) != "open":
			continue
		var expires_at := int(order.get("expires_at", 0))
		var soon := bool(order.get("expiring_soon", false))
		if bool(order.get("expiring_soon_from_server", false)):
			soon = bool(order.get("expiring_soon", false))
		elif not soon and expires_at > 0:
			soon = expires_at - now <= 3 * 3600 * 1000
		if not soon:
			continue
		var order_id := str(order.get("id", ""))
		if order_id != "" and not _expiring_notified.has(order_id):
			_expiring_notified[order_id] = true
			fresh.append(order_id)
	if not fresh.is_empty():
		_toast("有 %d 个订单不足 3 小时，记得尽早交付" % fresh.size())

func _frame_grid() -> void:
	var rect := _grid.content_rect()
	if rect.size.x <= 0.0 or rect.size.y <= 0.0:
		return
	var viewport_size := get_viewport_rect().size
	var safe_top := 152.0
	var safe_bottom := 172.0
	var safe_left := 432.0 if _mode == Mode.MY_FARM else 40.0
	# 右侧给谷仓留出完整可见的空间（谷仓不压地块、不出屏，见 farm_grid.place_barn）
	var safe_right := 300.0
	var available := Vector2(viewport_size.x - safe_left - safe_right - 20.0, viewport_size.y - safe_top - safe_bottom)
	var zoom := clampf(minf(available.x / rect.size.x, available.y / rect.size.y), 0.5, 2.4)
	var safe_center := Vector2(safe_left + available.x * 0.5, safe_top + available.y * 0.5)
	var shift := (viewport_size * 0.5 - safe_center) / zoom
	_camera.zoom = Vector2.ONE * zoom
	_camera.position = rect.get_center() + shift
	# 相机变换要下一帧才生效，谷仓在 _process 里补摆一次（屏幕坐标定位）
	_barn_place_pending = true

# ---------------------------------------------------------------- 选中与解锁

func _on_plot_selected(_cell: Vector2i) -> void:
	var plot := _grid.get_plot(_cell)
	if plot.is_empty():
		return
	if _mode == Mode.MY_FARM and not bool(plot.get("unlocked", true)):
		_open_unlock_dialog(plot)
	_update_action_bar()

func _open_unlock_dialog(plot: Dictionary) -> void:
	_unlock_index = int(plot.get("index", -1))
	_unlock_level = int(plot.get("required_level", 1))
	_unlock_coins = int(plot.get("unlock_cost", 0))
	_unlock_info.text = "地块 #%d · 需要等级 Lv.%d · 花费 %d 金币" % [_unlock_index + 1, _unlock_level, _unlock_coins]

	var level_now := int(_player.get("level", 1))
	var coins_now := int(_player.get("coins", 0))
	var blockers := PackedStringArray()
	if level_now < _unlock_level:
		blockers.append("等级不足")
	if coins_now < _unlock_coins:
		blockers.append("金币不足")
	var suffix := "" if blockers.is_empty() else "（%s）" % "，".join(blockers)
	_unlock_wallet.text = "当前 Lv.%d · 金币 %d%s" % [level_now, coins_now, suffix]
	_unlock_confirm.disabled = not blockers.is_empty()
	_unlock_panel.visible = true

func _on_unlock_confirm_pressed() -> void:
	var index := _unlock_index
	_unlock_panel.visible = false
	if index < 0:
		return
	_set_busy(true)
	var result: Dictionary = await Net.unlock_plot(index)
	if not bool(result.get("ok", false)):
		_set_busy(false)
		# 服务端会返回具体原因：1003 等级不足 / 1008 金币不足 / 1005 重复解锁 / 1004 越界
		if int(result.get("code", 0)) == 1008:
			_toast("解锁失败：金币不足，还差 %d 金币" % maxi(_unlock_coins - int(_player.get("coins", 0)), 0))
		else:
			_toast("解锁失败：" + str(result.get("msg", "")))
		await _load_farm("")
		return
	var data: Dictionary = result.get("data", {})
	var cost := int(data.get("cost", _unlock_coins))
	await _load_farm("")
	_toast("地块 #%d 已解锁（花费 %d 金币）" % [index + 1, cost])

# ---------------------------------------------------------------- 交互

func _on_refresh_pressed() -> void:
	await _load_farm(_neighbor_id if _mode == Mode.NEIGHBOR else "")

func _on_orders_pressed() -> void:
	_orders_panel.visible = true
	await _orders_panel.refresh()

func _on_shop_pressed() -> void:
	var view: Dictionary = _player if not _player.is_empty() else Net.player
	await _shop_panel.open(view)

func _on_inventory_pressed() -> void:
	await _ensure_catalog()
	var view: Dictionary = _player if not _player.is_empty() else Net.player
	await _inventory_panel.open(view, _item_meta, _sell_prices)

func _on_items_sold(player: Dictionary) -> void:
	_merge_player(player)
	await _refresh_newbie()
	if _orders_panel.visible:
		await _orders_panel.refresh()

func _on_neighbor_pressed() -> void:
	_neighbor_panel.visible = true
	await _refresh_neighbors()

## 邻居推荐：直接读服务端列表，客户端不暴露账号 ID
func _refresh_neighbors() -> void:
	for child in _neighbor_list.get_children():
		child.queue_free()
	_neighbor_status.text = "加载中…"
	var result: Dictionary = await Net.fetch_players()
	if not bool(result.get("ok", false)):
		_neighbor_status.text = "邻居列表加载失败：" + str(result.get("msg", ""))
		return
	var my_id := str(_player.get("id", Net.player.get("id", "")))
	var rows := 0
	for player_any in Protocol.players(result.get("data", {})):
		var neighbor: Dictionary = player_any
		if str(neighbor.get("id", "")) == "" or str(neighbor.get("id", "")) == my_id:
			continue
		_neighbor_list.add_child(_make_neighbor_row(neighbor))
		rows += 1
	# 末尾留 10px 空白，保证最后一位能滚到按钮上方、不被「换一批」压住
	var spacer := Control.new()
	spacer.custom_minimum_size = Vector2(0, 10)
	_neighbor_list.add_child(spacer)
	_neighbor_status.text = "推荐 %d 位邻居 · 点击「去串门」查看对方农场" % rows if rows > 0 else "暂时没有其他玩家，稍后再来"

func _make_neighbor_row(neighbor: Dictionary) -> Control:
	var row := HBoxContainer.new()
	row.add_theme_constant_override("separation", 10)
	var label := Label.new()
	label.size_flags_horizontal = Control.SIZE_EXPAND_FILL
	label.text = "%s · Lv.%d · 地块 %d" % [
		str(neighbor.get("name", "农夫")), int(neighbor.get("level", 1)), int(neighbor.get("plot_count", 0)),
	]
	row.add_child(label)
	var visit := Button.new()
	visit.text = "去串门"
	visit.theme_type_variation = &"BtnSm"
	visit.custom_minimum_size = Vector2(80, 36)
	visit.size_flags_vertical = Control.SIZE_SHRINK_CENTER
	visit.pressed.connect(_on_neighbor_chosen.bind(neighbor))
	row.add_child(visit)
	return row

func _on_neighbor_chosen(neighbor: Dictionary) -> void:
	var target := str(neighbor.get("id", ""))
	if target == "" or target == str(Net.player.get("id", "")):
		_toast("不能偷自己的菜")
		return
	_neighbor_panel.visible = false
	_mode = Mode.NEIGHBOR
	_neighbor_id = target
	_neighbor_name = str(neighbor.get("name", "邻居"))
	%NewbiePanel.visible = false
	_grid.clear_selection()
	await _load_farm(target)
	# NPC 名称可能自带「农场」后缀（如「老张的农场」），避免拼出「老张的农场 的农场」
	var guest_name := str(neighbor.get("name", "邻居"))
	if guest_name.ends_with("农场"):
		_toast("已进入 %s" % guest_name)
	else:
		_toast("已进入 %s 的农场" % guest_name)

func _on_back_pressed() -> void:
	await _enter_my_farm()
	_toast("已返回我的农场")

## 播种：先按背包实际库存 + 已解锁种子弹选择框，再按选中的 cropId 发请求（不再写死小麦）
func _on_plant_pressed() -> void:
	var plot := _selected_plot()
	if plot.is_empty() or not bool(plot.get("unlocked", true)) or _plot_state(plot) != "empty":
		return
	_plant_index = int(plot.get("index", 0))
	_plant_button.disabled = true
	var options: Array = await _seed_options()
	if options.is_empty():
		_plant_button.disabled = false
		_toast("背包里没有可播种的种子，先去种子商店购买")
		return
	_show_seed_picker(options)

## 可播种种子 = 服务端当前等级可买（已解锁）∩ 背包库存 > 0
func _seed_options() -> Array:
	var shop: Dictionary = await Net.fetch_seed_shop()
	var inv: Dictionary = await Net.fetch_inventory()
	if not bool(shop.get("ok", false)) or not bool(inv.get("ok", false)):
		return []
	var stock: Dictionary = {}
	for item_any in Protocol.inventory(inv.get("data", {})):
		var item: Dictionary = item_any
		stock[str(item.get("item_id", ""))] = int(item.get("qty", 0))
	var options: Array = []
	for shop_any in Protocol.seed_shop(shop.get("data", {})).get("items", []):
		var seed: Dictionary = shop_any
		var seed_item_id := str(seed.get("seed_item_id", ""))
		var qty := int(stock.get(seed_item_id, 0))
		if qty <= 0:
			continue
		options.append({
			"crop_id": str(seed.get("crop_id", "")),
			"crop_name": str(seed.get("crop_name", seed.get("seed_name", "种子"))),
			"qty": qty,
		})
	return options

func _show_seed_picker(options: Array) -> void:
	for child in _seed_options_box.get_children():
		_seed_options_box.remove_child(child)
		child.queue_free()
	var first: Button = null
	for option_any in options:
		var option: Dictionary = option_any
		var button := Button.new()
		button.text = "%s ×%d" % [str(option.get("crop_name", "作物")), int(option.get("qty", 0))]
		button.custom_minimum_size = Vector2(0, 56)
		button.pressed.connect(_on_seed_chosen.bind(str(option.get("crop_id", "")), str(option.get("crop_name", "作物"))))
		_seed_options_box.add_child(button)
		if first == null:
			first = button
	_seed_picker.visible = true
	if first != null:
		first.grab_focus()

func _on_seed_chosen(crop_id: String, crop_name: String) -> void:
	_seed_picker.visible = false
	if _plant_index < 0:
		return
	_set_busy(true)
	var result: Dictionary = await Net.plant(_plant_index, crop_id)
	await _handle_write_result(result, "已在地块 #%d 播种 %s" % [_plant_index + 1, crop_name])

func _on_harvest_pressed() -> void:
	var plot := _selected_plot()
	if plot.is_empty() or _plot_state(plot) != "ripe":
		return
	_set_busy(true)
	var result: Dictionary = await Net.harvest(int(plot.get("index", 0)))
	await _handle_write_result(result, "收获成功%s" % _gained_text(result))

func _on_steal_pressed() -> void:
	var plot := _selected_plot()
	if plot.is_empty() or _plot_state(plot) != "ripe":
		return
	_set_busy(true)
	var result: Dictionary = await Net.steal(_neighbor_id, int(plot.get("index", 0)))
	var data: Dictionary = result.get("data", {}) if typeof(result.get("data", {})) == TYPE_DICTIONARY else {}
	# 阶段 2 S9：守夜拦截是成功响应（code=0, blocked=true, loot=null），不是错误
	if bool(result.get("ok", false)) and bool(data.get("blocked", false)):
		_set_busy(false)
		await _load_farm(_neighbor_id)
		_toast("偷菜被守夜拦截：对方农场处于守夜保护中（每次偷窃 50% 概率拦截）")
		return
	await _handle_write_result(result, "偷菜成功%s" % _gained_text(result))

func _handle_write_result(result: Dictionary, success_message: String) -> void:
	_set_busy(false)
	if not bool(result.get("ok", false)):
		_toast("操作失败：" + str(result.get("msg", "")))
		return
	await _load_farm(_neighbor_id if _mode == Mode.NEIGHBOR else "")
	if _mode == Mode.MY_FARM:
		await _refresh_newbie()
	_toast(success_message)
func _on_order_delivered() -> void:
	# 交付后金币/仓库变化：拉一次自己的农场（邻居视图下不打断当前画面）
	if _mode == Mode.MY_FARM:
		await _load_farm("")
		await _refresh_newbie()
		var player: Dictionary = _farm.get("player", {})
		_toast("订单已交付 · 金币 %d" % int(player.get("coins", 0)))

func _on_logout_pressed() -> void:
	Ws.disconnect_ws()
	await Net.logout()
	_go_login()

func _on_unauthorized() -> void:
	Ws.disconnect_ws()
	_toast("登录状态失效，请重新登录")
	_go_login()

func _go_login() -> void:
	get_tree().change_scene_to_file(LOGIN_SCENE)

# ---------------------------------------------------------------- WebSocket 推送

func _on_ws_connected(reconnected: bool) -> void:
	_ws_label.text = Ws.status_text()
	_ws_label.visible = not Ws.is_open()
	if not reconnected:
		return
	# 推送队列可能丢弃事件，重连成功必须按文档做全量校准
	_toast("连接已恢复，正在同步…")
	if _mode == Mode.MY_FARM:
		_queue_refresh()
	if _orders_panel.visible:
		await _orders_panel.refresh()

func _on_ws_disconnected() -> void:
	_ws_label.text = Ws.status_text()
	_ws_label.visible = not Ws.is_open()

func _on_ws_event(type: String, data: Dictionary) -> void:
	match type:
		"farm.updated":
			# 自己的写操作也会收到推送；忙碌时只排队，等当前请求结束再拉快照
			if _mode == Mode.MY_FARM:
				_queue_refresh()
		"steal.received":
			var record: Dictionary = data.get("record", {}) if typeof(data.get("record", {})) == TYPE_DICTIONARY else {}
			_toast("%s 偷了你 %d 份作物" % [
				str(record.get("thief_nickname", "邻居")), int(record.get("qty", 0)),
			])
			if _mode == Mode.MY_FARM:
				_queue_refresh()
		"account.updated":
			_merge_player(data.get("player", {}))
		"orders.updated":
			if _orders_panel.visible:
				await _orders_panel.refresh()

func _queue_refresh() -> void:
	_refresh_pending = true

## account.updated / 种子购买只带 player，直接合并到顶栏（邻居视图只更新数据）
func _merge_player(player_data: Variant) -> void:
	if typeof(player_data) != TYPE_DICTIONARY:
		return
	var raw: Dictionary = player_data
	if raw.is_empty():
		return
	for key in ["coins", "level", "exp", "plot_count"]:
		if raw.has(key):
			_player[key] = raw[key]
	if raw.has("nickname"):
		_player["name"] = raw["nickname"]
	if _mode == Mode.MY_FARM:
		_apply_player_labels()

func _apply_player_labels() -> void:
	_player_label.text = "%s · Lv.%d" % [
		str(_player.get("name", "农夫")),
		int(_player.get("level", 1)),
	]
	_gold_label.text = "金币 %s · 地块 %d/%d" % [
		Protocol.group_digits(int(_player.get("coins", 0))),
		int(_farm.get("plot_count", _player.get("plot_count", 0))),
		Protocol.PLOT_COUNT,
	]
	_update_progress_ui()

# ---------------------------------------------------------------- UI 状态

func _selected_plot() -> Dictionary:
	return _grid.get_plot(_grid.selected_cell())

func _update_action_bar() -> void:
	var cell := _grid.selected_cell()
	var plot := _grid.get_plot(cell)
	var has_plot := not plot.is_empty()
	var locked := has_plot and not bool(plot.get("unlocked", true))
	var state := _plot_state(plot) if has_plot else "empty"
	var index := int(plot.get("index", -1))
	var in_neighbor := _mode == Mode.NEIGHBOR

	if not has_plot:
		_selection_label.text = "未选中地块（点击地块查看）"
	elif locked:
		_selection_label.text = "地块 #%d · 未解锁（Lv.%d / %d 金币）" % [
			index + 1, int(plot.get("required_level", 1)), int(plot.get("unlock_cost", 0)),
		]
	elif state == "empty":
		_selection_label.text = "地块 #%d · 空地" % (index + 1)
	else:
		var crop_name := str(plot.get("crop_name", DEFAULT_CROP_NAME))
		var stage_text := "生长中"
		if state == "ripe":
			stage_text = "已成熟"
		else:
			stage_text = "生长中 · 剩 %d 秒" % _remain_seconds(plot)
		_selection_label.text = "地块 #%d · %s · %s" % [index + 1, crop_name, stage_text]

	_plant_button.visible = not in_neighbor
	_harvest_button.visible = not in_neighbor
	_steal_button.visible = in_neighbor
	_back_button.visible = in_neighbor

	var plantable: bool = has_plot and not locked and state == "empty"
	var harvestable: bool = has_plot and not locked and state == "ripe"
	var stealable: bool = has_plot and state == "ripe" and bool(plot.get("stealable", true)) and not bool(plot.get("already_stolen", false))

	_plant_button.disabled = _busy or not plantable
	_harvest_button.disabled = _busy or not harvestable
	_steal_button.disabled = _busy or not stealable

	if in_neighbor:
		_hint_label.text = "偷菜模式：%s · 仅成熟的未偷地块可偷" % _neighbor_name
	elif locked:
		_hint_label.text = "锁定地块：点击可查看解锁条件并购买"
	else:
		_hint_label.text = "选中空地 → 播种（先选种子）；作物成熟后 → 收获"

func _gained_text(result: Dictionary) -> String:
	var data: Dictionary = result.get("data", {})
	var gained: Variant = data.get("gained", [])
	var parts := PackedStringArray()
	if typeof(gained) == TYPE_ARRAY:
		for item_any in gained:
			if typeof(item_any) != TYPE_DICTIONARY:
				continue
			parts.append("%s ×%d" % [str(item_any.get("name", item_any.get("item_id", "?"))), int(item_any.get("qty", 0))])
	if parts.is_empty():
		return ""
	return "（获得 %s）" % "、".join(parts)

func _set_busy(value: bool) -> void:
	_busy = value
	_update_action_bar()

func _toast(message: String) -> void:
	_toast_label.text = message
	_toast_box.visible = true
	_toast_left = TOAST_SECONDS

# ---------------------------------------------------------------- C1 部落入口 / C6 农场 buff

func _on_tribe_pressed() -> void:
	_tribe_dot.visible = false
	await _tribe_panel.open()

func _on_tribe_panel_closed() -> void:
	# 面板内加入/退出部落或交付订单后刷新入口红点
	_refresh_tribe_dot()

## 红点：已加入部落且有可交付的部落订单时显示；打开面板后清除
func _refresh_tribe_dot() -> void:
	if not Net.is_logged_in():
		_tribe_dot.visible = false
		return
	var overview: Dictionary = await Stage2.fetch_tribe()
	if not bool(overview.get("ok", false)):
		_tribe_dot.visible = false
		return
	var overview_data: Dictionary = overview.get("data", {}) if typeof(overview.get("data", {})) == TYPE_DICTIONARY else {}
	if not bool(overview_data.get("in_tribe", false)):
		_tribe_dot.visible = false
		return
	var orders_result: Dictionary = await Stage2.fetch_orders()
	if not bool(orders_result.get("ok", false)):
		_tribe_dot.visible = false
		return
	var data: Dictionary = orders_result.get("data", {}) if typeof(orders_result.get("data", {})) == TYPE_DICTIONARY else {}
	var can := false
	var orders_any: Variant = data.get("orders", [])
	if typeof(orders_any) == TYPE_ARRAY:
		for order_any in orders_any:
			if typeof(order_any) == TYPE_DICTIONARY and bool(order_any.get("can_deliver", false)):
				can = true
				break
	_tribe_dot.visible = can

## C6：守夜 buff 角标与倒计时（我的农场 / 邻居农场），倒计时以 server_time 校准
func _update_farm_buffs() -> void:
	var guard: Dictionary = _farm.get("guard", {}) if typeof(_farm.get("guard", {})) == TYPE_DICTIONARY else {}
	var active := bool(guard.get("active", false))
	var expires_at := int(guard.get("expires_at", 0))
	var left_ms := expires_at - Net.server_now_ms() if expires_at > 0 else int(guard.get("remaining_seconds", 0)) * 1000
	if active and expires_at > 0 and left_ms <= 0:
		active = false
	if active:
		var chance := int(round(float(guard.get("steal_block_chance", 0.5)) * 100.0))
		if _mode == Mode.NEIGHBOR:
			_guard_buff_label.custom_minimum_size = Vector2(202, 0)
			_guard_buff_label.text = "对方守夜中 %s · %d%%拦截" % [_format_hms(left_ms), chance]
			_guard_buff_label.tooltip_text = "对方农场守夜保护中：每次偷窃独立 %d%% 概率拦截" % chance
		else:
			_guard_buff_label.custom_minimum_size = Vector2(184, 0)
			_guard_buff_label.text = "守夜中 %s · %d%%拦截" % [_format_hms(left_ms), chance]
			_guard_buff_label.tooltip_text = "守夜保护中：每次被偷独立 %d%% 概率拦截" % chance
		_guard_buff_label.add_theme_color_override("font_color", Stage2Ui.GREEN)
		_guard_buff_label.visible = true
	elif _mode == Mode.NEIGHBOR:
		_guard_buff_label.custom_minimum_size = Vector2(202, 0)
		_guard_buff_label.text = "对方未守夜"
		_guard_buff_label.tooltip_text = ""
		_guard_buff_label.add_theme_color_override("font_color", Stage2Ui.MUTED)
		_guard_buff_label.visible = true
	else:
		_guard_buff_label.text = ""
		_guard_buff_label.tooltip_text = ""
		_guard_buff_label.visible = false

func _format_hms(ms: int) -> String:
	var total := maxi(0, int(ceil(float(ms) / 1000.0)))
	var hours := total / 3600
	var minutes := (total % 3600) / 60
	var secs := total % 60
	return "%02d:%02d:%02d" % [hours, minutes, secs]

## C6：被帮收 / 帮浇记录（我的农场）；接口未上线时隐藏，不影响阶段 1 流程
func _refresh_aid_records() -> void:
	if _aid_records_busy or _mode != Mode.MY_FARM:
		return
	_aid_records_busy = true
	var result: Dictionary = await Net.fetch_aid_records(20)
	_aid_records_busy = false
	if _mode != Mode.MY_FARM or not is_inside_tree():
		return
	if not bool(result.get("ok", false)):
		_aid_buff_label.text = ""
		_aid_buff_label.tooltip_text = ""
		_aid_buff_label.visible = false
		return
	var data: Dictionary = result.get("data", {}) if typeof(result.get("data", {})) == TYPE_DICTIONARY else {}
	var items_any: Variant = data.get("items", [])
	var items: Array = items_any if typeof(items_any) == TYPE_ARRAY else []
	if items.is_empty():
		_aid_buff_label.text = "被帮助 暂无"
		_aid_buff_label.tooltip_text = "暂无被帮收/帮浇记录"
		_aid_buff_label.visible = true
		return
	var harvest_count := 0
	var water_count := 0
	var lines := PackedStringArray()
	for item_any in items:
		if typeof(item_any) != TYPE_DICTIONARY:
			continue
		var item: Dictionary = item_any
		var action := str(item.get("action", ""))
		if action == "harvest":
			harvest_count += 1
		elif action == "water":
			water_count += 1
		var helper := str(item.get("helper_name", "成员"))
		var crop := str(item.get("crop_name", item.get("crop_id", "作物")))
		var plot_no := int(item.get("plot_index", 0)) + 1
		var line := ""
		if action == "harvest":
			line = "帮收 地块 #%d %s ×%d（%s）" % [plot_no, crop, int(item.get("qty", 0)), helper]
		elif action == "water":
			var reduction := int(item.get("time_reduction_seconds", 0))
			var suffix := " 缩短 %d 秒" % reduction if reduction > 0 else ""
			line = "帮浇 地块 #%d %s%s（%s）" % [plot_no, crop, suffix, helper]
		else:
			line = "%s 地块 #%d（%s）" % [action, plot_no, helper]
		var ts := Stage2.format_timestamp(int(item.get("created_at", 0)))
		lines.append("%s · %s" % [ts, line])
	if harvest_count + water_count > 0:
		_aid_buff_label.text = "被帮助 收%d/浇%d" % [harvest_count, water_count]
	else:
		_aid_buff_label.text = "被帮助 %d 条" % items.size()
	_aid_buff_label.tooltip_text = "\n".join(lines.slice(0, mini(lines.size(), 8)))
	_aid_buff_label.visible = true
