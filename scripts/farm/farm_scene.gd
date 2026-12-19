extends Node2D
## 农场场景：登录态校验 → 农场快照 → 播种/收获/解锁 → 订单 → 邻居农场偷菜。
## 协议字段解析在 Protocol，请求在 Net；本场景只做流程与表现。

const LOGIN_SCENE := "res://scenes/login/login.tscn"
const DEFAULT_CROP_NAME := "小麦"
const TOAST_SECONDS := 2.5
## 新手引导面板：宽 264、左贴 16（右边界 280，让开田板左角 x=298）；
## 折叠成 44px 横卡，折叠状态存 user://farm_ui.cfg，下次进农场保持
const NEWBIE_PANEL_LEFT := 16.0
const NEWBIE_PANEL_TOP := 156.0
const NEWBIE_PANEL_WIDTH := 264.0
const NEWBIE_PANEL_HEIGHT := 356.0
const NEWBIE_COLLAPSED_HEIGHT := 44.0
const UI_PREFS_PATH := "user://farm_ui.cfg"
## 响应式：世界固定 1280×720，宽高比 < 1.2 切竖屏布局；相机只调 zoom/中心，不做整体拉伸
const DESIGN_SIZE := Vector2(1280, 720)
const PORTRAIT_ASPECT := 1.2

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
@onready var _newbie_panel: PanelContainer = %NewbiePanel
@onready var _newbie_body: Control = %Body
@onready var _newbie_collapsed_row: Control = %CollapsedRow
@onready var _newbie_summary: Label = %NewbieSummary
@onready var _newbie_collapse_button: Button = %NewbieCollapseBtn
@onready var _newbie_expand_button: Button = %NewbieExpandBtn
@onready var _neighbor_panel: Control = %NeighborPanel
@onready var _neighbor_list: VBoxContainer = %NeighborList
@onready var _neighbor_status: Label = %NeighborStatus
@onready var _more_button: Button = %MoreBtn
@onready var _more_panel: Control = %MorePanel
@onready var _plant_button: Button = %PlantBtn
@onready var _batch_plant_button: Button = %BatchPlantBtn
@onready var _harvest_button: Button = %HarvestBtn
@onready var _harvest_all_button: Button = %HarvestAllBtn
@onready var _unlock_next_button: Button = %UnlockNextBtn
@onready var _batch_all_check: CheckBox = %BatchAllCheck
@onready var _seed_picker_title: Label = %Title
@onready var _seed_picker_hint: Label = %Hint
@onready var _steal_button: Button = %StealBtn
@onready var _back_button: Button = %BackBtn
@onready var _unlock_panel: Control = %UnlockPanel
@onready var _unlock_info: Label = %UnlockInfo
@onready var _unlock_wallet: Label = %UnlockWallet
@onready var _unlock_confirm: Button = %UnlockConfirmBtn
@onready var _hud_root: Control = $HUD/Root
@onready var _top_bar: Control = $HUD/Root/TopBar
@onready var _top_hbox: HBoxContainer = $HUD/Root/TopBar/Margin/HBox
@onready var _menu_button: Button = %MenuBtn
@onready var _menu_panel: Control = %MenuPanel
@onready var _menu_grid: GridContainer = %MenuGrid
@onready var _action_bar: Control = $HUD/Root/ActionBar
@onready var _bar_h: HBoxContainer = %BarH
@onready var _bar_p: VBoxContainer = %BarP
@onready var _bar_grid: GridContainer = %BarGrid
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
var _newbie_collapsed: bool = false
var _collapsed_style: StyleBoxFlat = null
## 展开态：沿用 ui_guide 九宫格，但把内容边距归零，让 264 宽的固定框不被贴图最小尺寸顶大
var _expanded_style: StyleBox = null
var _plant_index: int = -1       # 待播种地块（种子选择弹窗用）
var _plant_targets: Array = []   # 本次播种目标（支持多选/全部空地）
var _camera_key: String = ""     # 相机取景签名，自己/邻居农场共用同一套参数
var _order_watch_left: float = 60.0  # 订单 TTL 盯梢（面板没开也要能提示）
var _barn_place_pending: bool = false
var _order_watch_busy: bool = false
var _expiring_notified: Dictionary = {}  # 已提示过的订单 id
var _aid_records_busy: bool = false       # C6 被帮助记录请求中
var _layout_portrait := false
var _layout_applied := false
var _panel_snapshots: Dictionary = {}     # 面板原始锚点/偏移，切回横屏时还原
var _harvest_pending: int = 0             # 一键收获并发计数
var _harvest_ok: int = 0
var _harvest_fail: int = 0
var _harvest_gained: int = 0
var _harvest_first_error: String = ""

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
	var guide := _newbie_panel.get_theme_stylebox("panel")
	if guide != null:
		_expanded_style = guide.duplicate()
		_expanded_style.content_margin_left = 0.0
		_expanded_style.content_margin_top = 0.0
		_expanded_style.content_margin_right = 0.0
		_expanded_style.content_margin_bottom = 0.0
	_newbie_collapse_button.pressed.connect(_set_newbie_collapsed.bind(true))
	_newbie_expand_button.pressed.connect(_set_newbie_collapsed.bind(false))
	_load_ui_prefs()
	_set_newbie_collapsed(_newbie_collapsed, false)
	_menu_button.pressed.connect(_on_menu_pressed)
	get_viewport().size_changed.connect(_apply_responsive_layout)
	_apply_responsive_layout()
	_more_button.pressed.connect(_on_more_pressed)
	_plant_button.pressed.connect(_on_plant_pressed)
	_batch_plant_button.pressed.connect(_on_batch_plant_pressed)
	_harvest_button.pressed.connect(_on_harvest_pressed)
	_harvest_all_button.pressed.connect(_on_harvest_all_pressed)
	_unlock_next_button.pressed.connect(_on_unlock_next_pressed)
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
	_grid.show_unlock_signs = _mode == Mode.MY_FARM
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

## 折叠/展开新手引导：折叠后 44px 横卡；persist=true 时写入本地偏好
func _set_newbie_collapsed(collapsed: bool, persist: bool = true) -> void:
	_newbie_collapsed = collapsed
	_newbie_body.visible = not collapsed
	_newbie_collapsed_row.visible = collapsed
	_newbie_panel.offset_left = NEWBIE_PANEL_LEFT
	_newbie_panel.offset_top = NEWBIE_PANEL_TOP
	_newbie_panel.offset_right = NEWBIE_PANEL_LEFT + NEWBIE_PANEL_WIDTH
	_newbie_panel.offset_bottom = NEWBIE_PANEL_TOP + (NEWBIE_COLLAPSED_HEIGHT if collapsed else NEWBIE_PANEL_HEIGHT)
	if _collapsed_style == null:
		_collapsed_style = StyleBoxFlat.new()
		_collapsed_style.bg_color = Color(0.157, 0.208, 0.118, 0.94)
		_collapsed_style.border_color = Color(0.792, 0.647, 0.318, 0.9)
		_collapsed_style.set_border_width_all(2)
		_collapsed_style.set_corner_radius_all(10)
		_collapsed_style.anti_aliasing = true
	if collapsed:
		_newbie_panel.add_theme_stylebox_override("panel", _collapsed_style)
	elif _expanded_style != null:
		_newbie_panel.add_theme_stylebox_override("panel", _expanded_style)
	if persist:
		_save_ui_prefs()

## 第一次播种或收获成功后自动折叠一次
func _collapse_newbie_after_action() -> void:
	if _newbie_collapsed:
		return
	_set_newbie_collapsed(true)

func _load_ui_prefs() -> void:
	var config := ConfigFile.new()
	if config.load(UI_PREFS_PATH) != OK:
		return
	_newbie_collapsed = bool(config.get_value("newbie", "collapsed", false))

func _save_ui_prefs() -> void:
	var config := ConfigFile.new()
	config.load(UI_PREFS_PATH)
	config.set_value("newbie", "collapsed", _newbie_collapsed)
	config.save(UI_PREFS_PATH)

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
		_newbie_summary.text = "新手引导 · 已完成"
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
	_newbie_summary.text = "新手 %d/%d · %s" % [completed, total, str(current.get("title", ""))]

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
	# 世界固定 1280×720（田板/砖/作物锚点都是这套坐标），相机只调 zoom 与中心点。
	# 相机放在设计画布中心，zoom=1 时 1280×720 的设计画布正好居中；视口更大时四周多露背景。
	var viewport_size := get_viewport_rect().size
	if viewport_size.y <= 0.0:
		return
	var rect := _grid.content_rect()
	if rect.size.x <= 0.0 or rect.size.y <= 0.0:
		return
	var portrait := viewport_size.x / viewport_size.y < PORTRAIT_ASPECT
	var safe_top := 132.0 if portrait else 150.0
	var safe_bottom := 248.0 if portrait else 96.0
	var safe_side := 16.0 if portrait else 24.0
	var available := Vector2(viewport_size.x - safe_side * 2.0, viewport_size.y - safe_top - safe_bottom)
	# 底图 1920×1440 可裁切：zoom 至少要能把底图铺满视口（cover），同时保证田板完整可见（fit）
	var cover_min := maxf(viewport_size.x / 1920.0, viewport_size.y / 1440.0)
	var fit_max := minf(available.x / rect.size.x, available.y / rect.size.y)
	var zoom := clampf(minf(maxf(1.0, cover_min), fit_max), 0.25, 4.0)
	var key := "v4|%s|%.3f|%s" % [viewport_size, zoom, rect.size]
	if key == _camera_key:
		return
	_camera_key = key
	_camera.zoom = Vector2.ONE * zoom
	_camera.rotation = 0.0
	_camera.position = DESIGN_SIZE * 0.5
	# 田板若因安全区越界，按差值把相机推到刚好可见
	var screen_center := viewport_size * 0.5 + (rect.get_center() - DESIGN_SIZE * 0.5) * zoom
	var half := rect.size * zoom * 0.5
	var lo := Vector2(safe_side, safe_top) + half
	var hi := Vector2(viewport_size.x - safe_side, viewport_size.y - safe_bottom) - half
	var clamped := screen_center
	if lo.x <= hi.x:
		clamped.x = clampf(screen_center.x, lo.x, hi.x)
	if lo.y <= hi.y:
		clamped.y = clampf(screen_center.y, lo.y, hi.y)
	_camera.position += (screen_center - clamped) / zoom
	# 相机变换要下一帧生效，谷仓在 _process 里补摆一次（屏幕坐标定位）
	_barn_place_pending = true

# ---------------------------------------------------------------- 选中与解锁

func _on_plot_selected(_cell: Vector2i) -> void:
	var plot := _grid.get_plot(_cell)
	if plot.is_empty():
		return
	if _mode == Mode.MY_FARM and not bool(plot.get("unlocked", true)):
		var info := _grid.next_unlock_info()
		if not info.is_empty() and Vector2i(info.get("cell", Vector2i(-1, -1))) == _cell:
			_open_unlock_dialog(plot)
		elif not info.is_empty():
			_toast("请先解锁地块 #%d（Lv.%d · %d 金币）" % [
				int(info.get("index", 0)) + 1,
				int(info.get("required_level", 1)),
				int(info.get("unlock_cost", 0)),
			])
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

## 操作栏「解锁下一块」：条件满足时直接解锁；不足时打开详情弹窗说明门槛
func _on_unlock_next_pressed() -> void:
	if _busy:
		return
	var info := _grid.next_unlock_info()
	if info.is_empty():
		_toast("所有地块都已解锁")
		return
	var index := int(info.get("index", 0))
	var required_level := int(info.get("required_level", 1))
	var cost := int(info.get("unlock_cost", 0))
	if int(_player.get("level", 1)) < required_level or int(_player.get("coins", 0)) < cost:
		_open_unlock_dialog({
			"index": index,
			"required_level": required_level,
			"unlock_cost": cost,
		})
		return
	_set_busy(true)
	var result: Dictionary = await Net.unlock_plot(index)
	if not bool(result.get("ok", false)):
		_set_busy(false)
		if int(result.get("code", 0)) == 1008:
			_toast("解锁失败：金币不足，还差 %d 金币" % maxi(cost - int(_player.get("coins", 0)), 0))
		else:
			_toast("解锁失败：" + str(result.get("msg", "")))
		await _load_farm("")
		return
	var data: Dictionary = result.get("data", {}) if typeof(result.get("data", {})) == TYPE_DICTIONARY else {}
	var paid := int(data.get("cost", cost))
	await _load_farm("")
	_toast("地块 #%d 已解锁（花费 %d 金币）" % [index + 1, paid])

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

## 播种：按背包实际库存 + 已解锁种子弹选择框，再按选中的 cropId 发请求。
## 单选地块直接种；Ctrl/Shift 多选或勾选「种满全部空地」时逐块发请求，
## 每块都走 Net.plant → api_client 为每次请求生成独立 Idempotency-Key。
func _on_menu_pressed() -> void:
	_menu_panel.visible = not _menu_panel.visible


## 响应式：横屏 / 竖屏两套 UI；只重排容器与面板，不重建场景、不动选中状态
func _apply_responsive_layout() -> void:
	var viewport_size := get_viewport_rect().size
	if viewport_size.y <= 0.0:
		return
	var portrait := viewport_size.x / viewport_size.y < PORTRAIT_ASPECT
	_layout_portrait = portrait
	_layout_applied = true

	# 顶栏：竖屏把次要入口收进「菜单」，只留等级/金币/菜单
	_menu_button.visible = portrait
	if not portrait:
		_menu_panel.visible = false
	var top_buttons: Array = [%WsLabel, %RefreshBtn, %OrdersBtn, %ShopBtn, %InventoryBtn, %NeighborBtn, _tribe_btn, %LogoutBtn]
	for node_any in top_buttons:
		var button: Control = node_any
		var target: Node = _menu_grid if portrait else _top_hbox
		if button.get_parent() != target:
			button.reparent(target, false)

	# 底部操作栏：竖屏 2 列大按钮，选中信息单独一行
	var bar_buttons: Array = [_more_button, _batch_plant_button, _harvest_all_button, _unlock_next_button, _steal_button, _back_button]
	for node_any in bar_buttons:
		var button: Control = node_any
		var target: Node = _bar_grid if portrait else _bar_h
		if button.get_parent() != target:
			button.reparent(target, false)
	var label_target: Node = _bar_p if portrait else _bar_h
	if _selection_label.get_parent() != label_target:
		_selection_label.reparent(label_target, false)
		label_target.move_child(_selection_label, 0)
	_bar_h.visible = not portrait
	_bar_p.visible = portrait
	if portrait:
		_action_bar.anchor_left = 0.0
		_action_bar.anchor_right = 1.0
		_action_bar.offset_left = 8.0
		_action_bar.offset_right = -8.0
		_action_bar.offset_top = -236.0
		_action_bar.offset_bottom = -8.0
	else:
		_action_bar.anchor_left = 0.5
		_action_bar.anchor_right = 0.5
		_action_bar.offset_left = -400.0
		_action_bar.offset_right = 400.0
		_action_bar.offset_top = -80.0
		_action_bar.offset_bottom = -8.0

	# 面板：竖屏改全屏覆盖，横屏还原浮层
	for panel in [%OrdersPanel, %InventoryPanel, %SeedShopPanel, %SeedPicker, %UnlockPanel, %NeighborPanel, _tribe_panel, %MenuPanel]:
		_apply_panel_layout(panel, portrait)

	_frame_grid()
	_settle_selection_label()

func _apply_panel_layout(panel: Control, portrait: bool) -> void:
	if not _panel_snapshots.has(panel):
		_panel_snapshots[panel] = {
			"anchor_left": panel.anchor_left, "anchor_top": panel.anchor_top,
			"anchor_right": panel.anchor_right, "anchor_bottom": panel.anchor_bottom,
			"offset_left": panel.offset_left, "offset_top": panel.offset_top,
			"offset_right": panel.offset_right, "offset_bottom": panel.offset_bottom,
		}
	var snap: Dictionary = _panel_snapshots[panel]
	if portrait:
		panel.anchor_left = 0.0
		panel.anchor_top = 0.0
		panel.anchor_right = 1.0
		panel.anchor_bottom = 1.0
		panel.offset_left = 6.0
		panel.offset_top = 6.0
		panel.offset_right = -6.0
		panel.offset_bottom = -6.0
	else:
		panel.anchor_left = float(snap["anchor_left"])
		panel.anchor_top = float(snap["anchor_top"])
		panel.anchor_right = float(snap["anchor_right"])
		panel.anchor_bottom = float(snap["anchor_bottom"])
		panel.offset_left = float(snap["offset_left"])
		panel.offset_top = float(snap["offset_top"])
		panel.offset_right = float(snap["offset_right"])
		panel.offset_bottom = float(snap["offset_bottom"])

## 布局切换后刷新一次选中信息（不改变选中状态）
func _settle_selection_label() -> void:
	_update_action_bar()


func _on_more_pressed() -> void:
	_more_panel.visible = not _more_panel.visible


func _on_plant_pressed() -> void:
	_more_panel.visible = false
	var targets := _plant_targets_from_selection()
	if targets.is_empty():
		_toast("请先选中空地（Ctrl+点击可多选）")
		return
	await _open_seed_picker_for(targets, false)

## 批量播种：默认目标是全部已解锁空地
func _on_batch_plant_pressed() -> void:
	var targets := _grid.empty_unlocked_cells()
	if targets.is_empty():
		_toast("没有可播种的空地")
		return
	await _open_seed_picker_for(targets, true)

func _plant_targets_from_selection() -> Array:
	var targets: Array = []
	for cell_any in _grid.selected_cells():
		var cell: Vector2i = cell_any
		var plot := _grid.get_plot(cell)
		if plot.is_empty() or not bool(plot.get("unlocked", true)) or _plot_state(plot) != "empty":
			continue
		targets.append(cell)
	if not targets.is_empty():
		return targets
	var plot := _selected_plot()
	if not plot.is_empty() and bool(plot.get("unlocked", true)) and _plot_state(plot) == "empty":
		targets.append(Vector2i(int(plot.get("x", 0)), int(plot.get("y", 0))))
	return targets

func _open_seed_picker_for(targets: Array, batch_all: bool) -> void:
	_plant_targets = targets.duplicate()
	_plant_button.disabled = true
	var options: Array = await _seed_options()
	if options.is_empty():
		_plant_button.disabled = false
		_toast("背包里没有可播种的种子，先去种子商店购买")
		return
	var empty_total := _grid.empty_unlocked_cells().size()
	_batch_all_check.visible = empty_total > 0
	_batch_all_check.button_pressed = batch_all
	_batch_all_check.text = "种满全部空地（%d 块）" % empty_total
	_seed_picker_title.text = "选择种子 · 将播种 %d 块" % (empty_total if batch_all else targets.size())
	_seed_picker_hint.text = "Ctrl+点击可多选 / Shift 连选；勾选下方可一次种满全部空地"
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

func _on_batch_check_toggled(pressed: bool) -> void:
	if not _seed_picker.visible:
		return
	var count := _grid.empty_unlocked_cells().size() if pressed else _plant_targets.size()
	_seed_picker_title.text = "选择种子 · 将播种 %d 块" % count

func _on_seed_chosen(crop_id: String, crop_name: String) -> void:
	_seed_picker.visible = false
	var targets: Array = _plant_targets.duplicate()
	if _batch_all_check.button_pressed:
		targets = _grid.empty_unlocked_cells()
	if targets.is_empty():
		_toast("没有可播种的空地")
		return
	if targets.size() <= 1:
		var cell: Vector2i = targets[0]
		_plant_index = _plot_index(cell)
		_set_busy(true)
		var result: Dictionary = await Net.plant(_plant_index, crop_id)
		await _handle_write_result(result, "已在地块 #%d 播种 %s" % [_plant_index + 1, crop_name])
		if bool(result.get("ok", false)):
			_collapse_newbie_after_action()
		return
	await _plant_many(targets, crop_id, crop_name)

## 0 基服务端 index：唯一来源是 FarmGrid.plot_index_for()，点击/文案/高亮共用
func _plot_index(cell: Vector2i) -> int:
	return _grid.plot_index_for(cell) - 1

## 批量播种：逐块串行请求（每块独立幂等键），最后统一刷新一次
func _plant_many(targets: Array, crop_id: String, crop_name: String) -> void:
	_set_busy(true)
	var ok := 0
	var fail := 0
	var first_error := ""
	for cell_any in targets:
		var index := _plot_index(cell_any)
		var result: Dictionary = await Net.plant(index, crop_id)
		if bool(result.get("ok", false)):
			ok += 1
		else:
			fail += 1
			if first_error == "":
				first_error = str(result.get("msg", ""))
			if int(result.get("code", 0)) == 1006:
				break  # 种子不足，后续地块必然失败
	await _load_farm("")
	await _refresh_newbie()
	_set_busy(false)
	if ok > 0:
		_collapse_newbie_after_action()
	var text := "批量播种 %s：成功 %d 块" % [crop_name, ok]
	if fail > 0:
		text += "，失败 %d 块（%s）" % [fail, first_error]
	_toast(text)

func _on_harvest_pressed() -> void:
	_more_panel.visible = false
	var plot := _selected_plot()
	if plot.is_empty() or _plot_state(plot) != "ripe":
		return
	_set_busy(true)
	var result: Dictionary = await Net.harvest(int(plot.get("index", 0)))
	await _handle_write_result(result, "收获成功%s" % _gained_text(result))
	if bool(result.get("ok", false)):
		_collapse_newbie_after_action()

## 一键收获：逐块收获所有成熟地块（每块独立幂等键），最后统一刷新一次
func _on_harvest_all_pressed() -> void:
	if _busy:
		return
	var targets := _ripe_plots()
	if targets.is_empty():
		_toast("没有已成熟的地块")
		return
	_set_busy(true)
	# 全部并发发出（每次 Net.harvest 内部各自生成 Idempotency-Key），等齐后统一刷新
	var started := Time.get_ticks_msec()
	_harvest_pending = targets.size()
	_harvest_ok = 0
	_harvest_fail = 0
	_harvest_gained = 0
	_harvest_first_error = ""
	for plot_any in targets:
		var plot: Dictionary = plot_any
		_harvest_concurrent(int(plot.get("index", 0)))
	while _harvest_pending > 0:
		await get_tree().process_frame
	var elapsed := Time.get_ticks_msec() - started
	print("[HARVEST_ALL] plots=%d ok=%d fail=%d elapsed_ms=%d" % [targets.size(), _harvest_ok, _harvest_fail, elapsed])
	var ok := _harvest_ok
	var fail := _harvest_fail
	var gained := _harvest_gained
	var first_error := _harvest_first_error
	# 本地先落地（地块置空 + 重绘），网络对账放后台，保证点击到反馈 ≤600ms
	for plot_any in targets:
		var plot: Dictionary = plot_any
		plot["state"] = "empty"
		plot["crop_id"] = ""
		plot["crop_name"] = ""
		plot["ripe_at"] = 0
		plot["planted_at"] = 0
	_grid.render_farm(_farm)
	_refresh_pending = true
	_refresh_newbie()
	_set_busy(false)
	if ok > 0:
		_collapse_newbie_after_action()
	var text := "一键收获：成功 %d 块" % ok
	if gained > 0:
		text += "，获得 %d 份作物" % gained
	if fail > 0:
		text += "，失败 %d 块（%s）" % [fail, first_error]
	_toast(text)

## 单块收获协程：不 await 调用即并发；各自完成后退回计数，失败不整批回滚
func _harvest_concurrent(index: int) -> void:
	var result: Dictionary = await Net.harvest(index)
	if bool(result.get("ok", false)):
		_harvest_ok += 1
		var data: Dictionary = result.get("data", {}) if typeof(result.get("data", {})) == TYPE_DICTIONARY else {}
		if typeof(data.get("gained", [])) == TYPE_ARRAY:
			for item_any in data["gained"]:
				if typeof(item_any) == TYPE_DICTIONARY:
					_harvest_gained += int(item_any.get("qty", 0))
	else:
		_harvest_fail += 1
		if _harvest_first_error == "":
			_harvest_first_error = str(result.get("msg", ""))
	_harvest_pending -= 1

func _ripe_plots() -> Array:
	var targets: Array = []
	for plot_any in _farm.get("plots", []):
		if typeof(plot_any) != TYPE_DICTIONARY:
			continue
		var plot: Dictionary = plot_any
		if not bool(plot.get("unlocked", true)):
			continue
		if _plot_state(plot) == "ripe":
			targets.append(plot)
	return targets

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
	var selected_count := _grid.selected_cells().size()
	var ripe_total := _ripe_plots().size()
	var empty_total := _grid.empty_unlocked_cells().size()
	var next_info := _grid.next_unlock_info()

	if selected_count > 1:
		var plantable_count := _plant_targets_from_selection().size()
		var ripe_selected := 0
		for cell_any in _grid.selected_cells():
			var picked := _grid.get_plot(cell_any)
			if not picked.is_empty() and _plot_state(picked) == "ripe":
				ripe_selected += 1
		_selection_label.text = "已选 %d 块 · 可播种 %d · 可收获 %d" % [selected_count, plantable_count, ripe_selected]
	elif not has_plot:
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

	_more_button.visible = not in_neighbor
	if in_neighbor:
		_more_panel.visible = false
	_plant_button.visible = not in_neighbor
	_batch_plant_button.visible = not in_neighbor
	_harvest_button.visible = not in_neighbor
	_harvest_all_button.visible = not in_neighbor
	_unlock_next_button.visible = not in_neighbor
	_steal_button.visible = in_neighbor
	_back_button.visible = in_neighbor

	var plantable: bool = has_plot and not locked and state == "empty"
	var harvestable: bool = has_plot and not locked and state == "ripe"
	var stealable: bool = has_plot and state == "ripe" and bool(plot.get("stealable", true)) and not bool(plot.get("already_stolen", false))

	_plant_button.disabled = _busy or not plantable
	_batch_plant_button.disabled = _busy or empty_total <= 0
	_harvest_button.disabled = _busy or not harvestable
	_harvest_all_button.disabled = _busy or ripe_total <= 0
	_unlock_next_button.disabled = _busy or next_info.is_empty()
	_steal_button.disabled = _busy or not stealable
	if not next_info.is_empty():
		_unlock_next_button.tooltip_text = "地块 #%d · Lv.%d · %d 金币" % [
			int(next_info.get("index", 0)) + 1,
			int(next_info.get("required_level", 1)),
			int(next_info.get("unlock_cost", 0)),
		]
	else:
		_unlock_next_button.tooltip_text = "所有地块都已解锁"

	if in_neighbor:
		_hint_label.text = "偷菜模式：%s · 仅成熟的未偷地块可偷" % _neighbor_name
	elif locked:
		_hint_label.text = "锁定地块：点击可查看解锁条件并购买"
	elif selected_count > 1:
		_hint_label.text = "已多选 %d 块：点「批量播种」或「一键收获」逐块执行" % selected_count
	elif not next_info.is_empty():
		_hint_label.text = "下一块可解锁：地块 #%d · Lv.%d · %d 金币；Ctrl+点击可多选" % [
			int(next_info.get("index", 0)) + 1,
			int(next_info.get("required_level", 1)),
			int(next_info.get("unlock_cost", 0)),
		]
	else:
		_hint_label.text = "选中空地 → 播种；作物成熟后 → 收获（Ctrl+点击可多选）"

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
