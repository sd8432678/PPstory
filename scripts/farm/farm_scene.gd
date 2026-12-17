extends Node2D
## 农场场景（阶段 1 核心闭环）：登录态校验 → 查询农场 → 播种 → 收获。
## 附带订单查询/提交与邻居农场偷菜入口。所有网络请求统一走 Net 单例。

const LOGIN_SCENE := "res://scenes/login/login.tscn"
const DEFAULT_CROP_ID := "wheat"
const DEFAULT_CROP_NAME := "小麦"
const TOAST_SECONDS := 2.5

enum Mode { MY_FARM, NEIGHBOR }

@onready var _grid: FarmGrid = $FarmGrid
@onready var _camera: Camera2D = $Camera2D
@onready var _player_label: Label = %PlayerLabel
@onready var _gold_label: Label = %GoldLabel
@onready var _selection_label: Label = %SelectionLabel
@onready var _hint_label: Label = %HintLabel
@onready var _toast_label: Label = %Toast
@onready var _orders_panel: Control = %OrdersPanel
@onready var _neighbor_panel: PanelContainer = %NeighborPanel
@onready var _neighbor_edit: LineEdit = %NeighborEdit
@onready var _plant_button: Button = %PlantBtn
@onready var _harvest_button: Button = %HarvestBtn
@onready var _steal_button: Button = %StealBtn
@onready var _back_button: Button = %BackBtn

var _mode: Mode = Mode.MY_FARM
var _neighbor_id: String = ""
var _busy: bool = false
var _toast_left: float = 0.0

func _ready() -> void:
	Net.unauthorized.connect(_on_unauthorized)
	_grid.plot_selected.connect(_on_plot_selected)
	%RefreshBtn.pressed.connect(_on_refresh_pressed)
	%OrdersBtn.pressed.connect(_on_orders_pressed)
	%NeighborBtn.pressed.connect(_on_neighbor_pressed)
	%LogoutBtn.pressed.connect(_on_logout_pressed)
	%LoadNeighborBtn.pressed.connect(_on_load_neighbor_pressed)
	%CancelNeighborBtn.pressed.connect(func() -> void: _neighbor_panel.visible = false)
	_plant_button.pressed.connect(_on_plant_pressed)
	_harvest_button.pressed.connect(_on_harvest_pressed)
	_steal_button.pressed.connect(_on_steal_pressed)
	_back_button.pressed.connect(_on_back_pressed)

	_toast_label.visible = false
	_neighbor_panel.visible = false
	_update_action_bar()

	if not Net.is_logged_in():
		_go_login()
		return
	await _enter_my_farm()

func _process(delta: float) -> void:
	if _toast_left > 0.0:
		_toast_left -= delta
		if _toast_left <= 0.0:
			_toast_label.visible = false

# ---------------------------------------------------------------- 流程

func _enter_my_farm() -> void:
	_mode = Mode.MY_FARM
	_neighbor_id = ""
	await _load_farm("")

func _load_farm(target_id: String) -> void:
	_set_busy(true)
	var result: Dictionary = await Net.fetch_farm(target_id)
	if not bool(result.get("ok", false)):
		_set_busy(false)
		_toast("查询农场失败：" + str(result.get("message", "")))
		if target_id != "":
			await _enter_my_farm()
		return
	_apply_farm(result.get("data", {}))
	_frame_grid()
	_set_busy(false)

func _apply_farm(farm: Dictionary) -> void:
	var player: Dictionary = farm.get("player", {})
	if player.is_empty():
		player = Net.player
	var player_name := str(player.get("name", "未知玩家"))
	var player_id := str(player.get("id", "-"))
	var prefix := "邻居 · " if _mode == Mode.NEIGHBOR else ""
	_player_label.text = "%s%s（%s）" % [prefix, player_name, player_id]
	_gold_label.text = "金币 %d" % int(player.get("gold", 0))
	_grid.render_farm(farm)
	_update_action_bar()

## 相机对准网格内容，按视野大小自适应缩放（避开顶部栏与底部操作栏）
func _frame_grid() -> void:
	var rect := _grid.content_rect()
	if rect.size.x <= 0.0 or rect.size.y <= 0.0:
		return

	var viewport_size := get_viewport_rect().size
	# 顶部栏底边 ~90px，底部操作栏顶边 ~560px（720 视口下），取中间安全区居中
	var safe_top := 96.0
	var safe_bottom := 176.0
	var available := Vector2(viewport_size.x - 120.0, viewport_size.y - safe_top - safe_bottom)
	var zoom := clampf(minf(available.x / rect.size.x, available.y / rect.size.y), 0.5, 2.4)
	var safe_center_y := safe_top + available.y * 0.5
	# 安全区中心高于屏幕中心时，相机下移，让内容在屏幕上整体上移
	var shift := (viewport_size.y * 0.5 - safe_center_y) / zoom

	_camera.zoom = Vector2.ONE * zoom
	_camera.position = rect.get_center() + Vector2(0.0, shift)

# ---------------------------------------------------------------- 交互

func _on_plot_selected(_cell: Vector2i) -> void:
	_update_action_bar()

func _on_refresh_pressed() -> void:
	await _load_farm(_neighbor_id if _mode == Mode.NEIGHBOR else "")

func _on_orders_pressed() -> void:
	_orders_panel.visible = true
	await _orders_panel.refresh()

func _on_neighbor_pressed() -> void:
	_neighbor_panel.visible = true
	_neighbor_edit.grab_focus()

func _on_load_neighbor_pressed() -> void:
	var target := _neighbor_edit.text.strip_edges()
	if target == "":
		_toast("请输入邻居玩家 ID")
		return
	if target == str(Net.player.get("id", "")):
		_toast("不能偷自己的菜")
		return
	_neighbor_panel.visible = false
	_mode = Mode.NEIGHBOR
	_neighbor_id = target
	_grid.clear_selection()
	await _load_farm(target)
	_toast("已进入邻居 %s 的农场" % target)

func _on_back_pressed() -> void:
	await _enter_my_farm()
	_toast("已返回我的农场")

func _on_plant_pressed() -> void:
	var cell := _grid.selected_cell()
	var plot := _grid.get_plot(cell)
	if plot.is_empty() or str(plot.get("state", "")) != "empty":
		return
	_set_busy(true)
	var result: Dictionary = await Net.plant(cell.x, cell.y, DEFAULT_CROP_ID)
	await _handle_action_result(result, "已在地块 %s 播种 %s" % [_plot_name(cell), DEFAULT_CROP_NAME])

func _on_harvest_pressed() -> void:
	var cell := _grid.selected_cell()
	var plot := _grid.get_plot(cell)
	if plot.is_empty() or str(plot.get("stage", "")) != "mature":
		return
	_set_busy(true)
	var result: Dictionary = await Net.harvest(cell.x, cell.y)
	await _handle_action_result(result, "收获成功%s" % _reward_text(result))

func _on_steal_pressed() -> void:
	var cell := _grid.selected_cell()
	var plot := _grid.get_plot(cell)
	if plot.is_empty() or str(plot.get("stage", "")) != "mature":
		return
	_set_busy(true)
	var result: Dictionary = await Net.steal(_neighbor_id, cell.x, cell.y)
	await _handle_action_result(result, "偷菜成功%s" % _reward_text(result))

func _handle_action_result(result: Dictionary, success_message: String) -> void:
	_set_busy(false)
	if not bool(result.get("ok", false)):
		_toast("操作失败：" + str(result.get("message", "")))
		return
	var data: Dictionary = result.get("data", {})
	if typeof(data.get("farm", null)) == TYPE_DICTIONARY:
		_apply_farm(data.get("farm", {}))
	else:
		await _load_farm(_neighbor_id if _mode == Mode.NEIGHBOR else "")
	_toast(success_message)

func _on_logout_pressed() -> void:
	Net.logout()
	_go_login()

func _on_unauthorized() -> void:
	_toast("登录状态失效，请重新登录")
	_go_login()

func _go_login() -> void:
	get_tree().change_scene_to_file(LOGIN_SCENE)

# ---------------------------------------------------------------- UI 状态

func _update_action_bar() -> void:
	var cell := _grid.selected_cell()
	var plot := _grid.get_plot(cell)
	var has_plot: bool = not plot.is_empty()
	var state := str(plot.get("state", "empty")) if has_plot else "empty"
	var stage := str(plot.get("stage", ""))

	if not has_plot:
		_selection_label.text = "未选中地块（点击地块查看）"
	elif state == "empty":
		_selection_label.text = "地块 %s · 空地" % _plot_name(cell)
	else:
		var stage_text := str({"seed": "刚播种", "growing": "生长中", "mature": "已成熟"}.get(stage, stage))
		var crop_name := str(plot.get("crop_name", DEFAULT_CROP_NAME))
		_selection_label.text = "地块 %s · %s · %s" % [_plot_name(cell), crop_name, stage_text]

	var in_neighbor := _mode == Mode.NEIGHBOR
	_plant_button.visible = not in_neighbor
	_harvest_button.visible = not in_neighbor
	_steal_button.visible = in_neighbor
	_back_button.visible = in_neighbor

	_plant_button.disabled = _busy or not has_plot or state != "empty"
	_harvest_button.disabled = _busy or not has_plot or state == "empty" or stage != "mature"
	_steal_button.disabled = _busy or not has_plot or state == "empty" or stage != "mature"

	if in_neighbor:
		_hint_label.text = "偷菜模式：邻居 %s · 仅成熟地块可偷" % _neighbor_id
	else:
		_hint_label.text = "选中空地 → 播种（%s）；作物成熟后 → 收获" % DEFAULT_CROP_NAME

func _plot_name(cell: Vector2i) -> String:
	const LETTERS := "ABCDEFGHIJ"
	return LETTERS.substr(cell.x % LETTERS.length(), 1) + str(cell.y + 1)

func _reward_text(result: Dictionary) -> String:
	var data: Dictionary = result.get("data", {})
	var reward: Variant = data.get("reward", null)
	if typeof(reward) != TYPE_DICTIONARY:
		return ""
	var parts := PackedStringArray()
	if reward.has("gold"):
		parts.append("金币 +%d" % int(reward.get("gold", 0)))
	if reward.has("exp"):
		parts.append("经验 +%d" % int(reward.get("exp", 0)))
	if parts.is_empty():
		return ""
	return "（%s）" % "，".join(parts)

func _set_busy(value: bool) -> void:
	_busy = value
	_update_action_bar()

func _toast(message: String) -> void:
	_toast_label.text = message
	_toast_label.visible = true
	_toast_left = TOAST_SECONDS
