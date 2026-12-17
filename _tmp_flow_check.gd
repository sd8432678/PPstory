extends SceneTree
## 临时联调脚本：v1 协议 + 锁定地块解锁（验证后删除）

const LOGIN_SCENE := "res://scenes/login/login.tscn"
const SHOT_DIR := "/tmp/shots"

var _errors := 0

func _initialize() -> void:
	DirAccess.make_dir_recursive_absolute(SHOT_DIR)
	_run()

func _check(label: String, condition: bool) -> void:
	print(("PASS  " if condition else "FAIL  ") + label)
	if not condition:
		_errors += 1

func _wait(seconds: float) -> void:
	await create_timer(seconds).timeout

func _shot(file_name: String) -> void:
	await process_frame
	await process_frame
	var image := root.get_texture().get_image()
	print("SHOT  ", file_name, " save_err=", image.save_png("%s/%s.png" % [SHOT_DIR, file_name]))

func _unlocked_count(grid: FarmGrid) -> int:
	var count := 0
	for y in grid.rows:
		for x in grid.columns:
			if not grid.is_locked(Vector2i(x, y)):
				count += 1
	return count

func _run() -> void:
	await process_frame
	var login: Control = load(LOGIN_SCENE).instantiate()
	root.add_child(login)
	current_scene = login
	await _wait(0.4)
	login.get_node("%ServerEdit").text = "http://127.0.0.1:8099"
	print("device=", Net.device_id)
	await _shot("01_login")

	login.get_node("%LoginBtn").pressed.emit()
	await _wait(1.6)
	var farm: Node = current_scene
	_check("游客登录后进入农场", farm != null and String(farm.name) == "Farm")
	if farm == null or String(farm.name) != "Farm":
		quit(1)
		return

	var grid: FarmGrid = farm.get_node("FarmGrid")
	print("玩家=", farm.get_node("%PlayerLabel").text, " | ", farm.get_node("%GoldLabel").text)
	print("地块 total=", grid.get("_plots").size(), " unlocked=", _unlocked_count(grid), " locked=", grid.get_node("Locked").get_child_count())
	_check("总格数 24", grid.get("_plots").size() == 24)
	_check("开局解锁 6 格", _unlocked_count(grid) == 6)
	_check("锁定 18 格有锁标记", grid.get_node("Locked").get_child_count() == 18)
	_check("金币初始 200", String(farm.get_node("%GoldLabel").text).contains("200"))
	await _shot("02_farm_locked")

	# 锁定地块 index=6 -> cell(2,1)：点击弹解锁条件
	grid.select_cell(Vector2i(2, 1))
	await process_frame
	var unlock_panel: PanelContainer = farm.get_node("%UnlockPanel")
	print("解锁弹窗=", unlock_panel.visible, " | ", farm.get_node("%UnlockInfo").text, " | ", farm.get_node("%UnlockWallet").text)
	_check("点击锁定地块弹出解锁面板", unlock_panel.visible)
	_check("面板显示等级与价格", String(farm.get_node("%UnlockInfo").text).contains("Lv.1") and String(farm.get_node("%UnlockInfo").text).contains("50"))
	_check("等级/金币足够时可购买", not farm.get_node("%UnlockConfirmBtn").disabled)
	_check("锁定地块不能播种", farm.get_node("%PlantBtn").disabled)
	await _shot("03_unlock_dialog")

	farm.get_node("%UnlockConfirmBtn").pressed.emit()
	await _wait(1.4)
	print("解锁后金币=", farm.get_node("%GoldLabel").text, " | toast=", farm.get_node("%Toast").text)
	_check("购买后金币扣到 150", String(farm.get_node("%GoldLabel").text).contains("150"))
	_check("购买后该地块已解锁", not grid.is_locked(Vector2i(2, 1)))
	_check("锁定数变为 17", grid.get_node("Locked").get_child_count() == 17)
	await _shot("04_after_unlock")

	# 等级不足的地块 index=7 -> cell(3,1)：确认按钮应置灰
	grid.select_cell(Vector2i(3, 1))
	await process_frame
	print("Lv 不足面板=", farm.get_node("%UnlockInfo").text, " | ", farm.get_node("%UnlockWallet").text)
	_check("等级不足时禁止购买", farm.get_node("%UnlockConfirmBtn").disabled)
	_check("钱包提示等级不足", String(farm.get_node("%UnlockWallet").text).contains("等级不足"))
	await _shot("05_unlock_blocked")
	farm.get_node("%UnlockCancelBtn").pressed.emit()
	await process_frame

	# 已解锁地块 index=0 -> cell(0,0)：播种 -> 成熟 -> 收获
	grid.select_cell(Vector2i(0, 0))
	await process_frame
	_check("已解锁空地可播种", not farm.get_node("%PlantBtn").disabled)
	farm.get_node("%PlantBtn").pressed.emit()
	await _wait(1.0)
	print("播种 toast=", farm.get_node("%Toast").text)
	await _shot("06_planted")
	await _wait(2.0)
	farm.get_node("%RefreshBtn").pressed.emit()
	await _wait(1.0)
	print("刷新后 selection=", farm.get_node("%SelectionLabel").text)
	_check("作物成熟可收获", not farm.get_node("%HarvestBtn").disabled)
	await _shot("07_ripe")
	farm.get_node("%HarvestBtn").pressed.emit()
	await _wait(1.2)
	print("收获 toast=", farm.get_node("%Toast").text, " | ", farm.get_node("%GoldLabel").text)
	_check("收获有获得物提示", String(farm.get_node("%Toast").text).contains("小麦"))
	await _shot("08_harvested")

	# 订单
	farm.get_node("%OrdersBtn").pressed.emit()
	await _wait(1.2)
	var orders_panel: Control = farm.get_node("%OrdersPanel")
	var rows: Node = orders_panel.get_node("%OrderList")
	print("订单数=", rows.get_child_count(), " | ", orders_panel.get_node("%OrderStatus").text)
	_check("订单列表加载", rows.get_child_count() > 0)
	await _shot("09_orders")
	var submit: Button = rows.get_child(0).get_child(1)
	print("首个订单可交付=", not submit.disabled)
	submit.pressed.emit()
	await _wait(1.2)
	print("交付后状态=", orders_panel.get_node("%OrderStatus").text)
	_check("订单交付成功", String(orders_panel.get_node("%OrderStatus").text).contains("已交付"))
	await _shot("10_order_done")
	orders_panel.get_node("%CloseBtn").pressed.emit()
	await process_frame

	# 邻居农场 + 偷菜
	farm.get_node("%NeighborBtn").pressed.emit()
	await process_frame
	farm.get_node("%NeighborEdit").text = "acc_p2"
	await _shot("11_neighbor_dialog")
	farm.get_node("%LoadNeighborBtn").pressed.emit()
	await _wait(1.4)
	print("邻居顶栏=", farm.get_node("%PlayerLabel").text, " | ", farm.get_node("%GoldLabel").text)
	_check("进入邻居农场（金币显示 —）", String(farm.get_node("%GoldLabel").text).contains("—"))
	grid.select_cell(Vector2i(1, 0))
	await process_frame
	print("邻居选中=", farm.get_node("%SelectionLabel").text)
	_check("邻居成熟地块可偷", not farm.get_node("%StealBtn").disabled)
	await _shot("12_neighbor_farm")
	farm.get_node("%StealBtn").pressed.emit()
	await _wait(1.2)
	print("偷菜 toast=", farm.get_node("%Toast").text)
	_check("偷菜成功提示", String(farm.get_node("%Toast").text).contains("偷菜成功"))
	await _shot("13_steal")
	farm.get_node("%BackBtn").pressed.emit()
	await _wait(1.2)
	await _shot("14_back")

	print("TOTAL_FAILURES=", _errors)
	quit(0 if _errors == 0 else 1)
