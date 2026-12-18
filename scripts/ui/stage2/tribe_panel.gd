extends Control
## 阶段 2 部落面板外壳：5 个页签（部落大厅 / 互助面板 / 成员列表 / 部落仓库 / 部落订单）
## B 批由主界面「部落」入口打开，数据走 Stage2 真实 HTTP 门面（预览场景可切 Mock）。

signal closed

const PAGE_TITLES := ["部落大厅", "互助面板", "成员列表", "部落仓库", "部落订单"]
const PAGE_SCENES := [
	preload("res://ui/stage2/tribe_lobby.tscn"),
	preload("res://ui/stage2/tribe_aid.tscn"),
	preload("res://ui/stage2/tribe_members.tscn"),
	preload("res://ui/stage2/tribe_warehouse.tscn"),
	preload("res://ui/stage2/tribe_orders.tscn"),
]

@onready var _subtitle: Label = %Subtitle
@onready var _tabs_box: HBoxContainer = %Tabs
@onready var _pages_box: MarginContainer = %Pages

var _tabs: Array[Button] = []
var _pages: Array[Control] = []
var _current: int = 0
var _opened: bool = false
var _last_day: int = -1
var _day_tick: float = 0.0

func _ready() -> void:
	%CloseBtn.pressed.connect(_on_close)
	for i in range(PAGE_SCENES.size()):
		var tab := Button.new()
		tab.text = PAGE_TITLES[i]
		tab.custom_minimum_size = Vector2(150, 44)
		tab.pressed.connect(_on_tab_pressed.bind(i))
		_tabs_box.add_child(tab)
		_tabs.append(tab)
		var page: Control = PAGE_SCENES[i].instantiate()
		_pages_box.add_child(page)
		_pages.append(page)
		if page.has_signal("tribe_changed"):
			page.connect("tribe_changed", _on_tribe_changed)
	_last_day = Stage2.day_index_now()
	set_process(false)

func _process(delta: float) -> void:
	if not _opened or not visible:
		return
	_day_tick -= delta
	if _day_tick > 0.0:
		return
	_day_tick = 5.0
	# 跨 04:00 自动刷新余额，不等玩家重进（任务拆分 §2 前端统一要求）
	var today: int = Stage2.day_index_now()
	if today != _last_day:
		_last_day = today
		await reload()

func open() -> void:
	visible = true
	_opened = true
	_day_tick = 5.0
	set_process(true)
	await reload()

func reload() -> void:
	await _refresh_header()
	await _select_tab(_current)

func show_tab(index: int) -> void:
	await _select_tab(index)

func _on_close() -> void:
	_opened = false
	visible = false
	set_process(false)
	closed.emit()

func _on_tab_pressed(index: int) -> void:
	await _select_tab(index)

func _select_tab(index: int) -> void:
	_current = clampi(index, 0, _pages.size() - 1)
	for i in range(_pages.size()):
		var page: Control = _pages[i]
		page.visible = i == _current
		Stage2Ui.apply_tab_style(_tabs[i], i == _current)
	var current_page: Control = _pages[_current]
	if current_page.has_method("refresh"):
		await current_page.call("refresh")

func _refresh_header() -> void:
	_subtitle.text = "加载中…"
	var result: Dictionary = await Stage2.fetch_tribe()
	if not bool(result.get("ok", false)):
		_subtitle.text = "加载失败：" + Stage2.error_text(int(result.get("code", 0)), str(result.get("msg", "")))
		return
	var prefix := "Mock 预览 · " if Stage2.is_mock() else ""
	var data: Dictionary = result.get("data", {})
	if bool(data.get("in_tribe", false)):
		var tribe: Dictionary = data.get("tribe", {})
		_subtitle.text = "%s%s [%s] · Lv.%d · %d/%d 人" % [
			prefix,
			str(tribe.get("name", "")),
			str(tribe.get("tag", "")),
			int(tribe.get("level", 1)),
			int(tribe.get("member_count", 0)),
			int(tribe.get("max_members", 10)),
		]
	else:
		_subtitle.text = "%s尚未加入部落" % prefix

func _on_tribe_changed() -> void:
	await _refresh_header()
