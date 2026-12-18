extends Node
## 阶段 2 客户端服务门面（Autoload 名：Stage2）
## A 批全部走 Stage2Mock，不接真服务端；接口形状见 docs/stage2-api-contract.md。
## B 批接真实 HTTP 时，只需把本文件的实现换成 Net 请求，页面脚本不改。

const MOCK_DELAY_SECONDS := 0.06

func _delay() -> void:
	if MOCK_DELAY_SECONDS > 0.0 and is_inside_tree():
		await get_tree().create_timer(MOCK_DELAY_SECONDS).timeout

# ---------------------------------------------------------------- 部落大厅

func fetch_tribe() -> Dictionary:
	await _delay()
	return Stage2Mock.get_tribe()

func list_tribes() -> Dictionary:
	await _delay()
	return Stage2Mock.list_tribes()

func create_tribe(tribe_name: String, tag: String) -> Dictionary:
	await _delay()
	return Stage2Mock.create_tribe(tribe_name, tag)

func join_tribe(tribe_id: String) -> Dictionary:
	await _delay()
	return Stage2Mock.join_tribe(tribe_id)

func leave_tribe() -> Dictionary:
	await _delay()
	return Stage2Mock.leave_tribe()

func disband_tribe() -> Dictionary:
	await _delay()
	return Stage2Mock.disband_tribe()

func transfer_leadership(account_id: String) -> Dictionary:
	await _delay()
	return Stage2Mock.transfer_leadership(account_id)

# ---------------------------------------------------------------- 成员列表

func fetch_members() -> Dictionary:
	await _delay()
	return Stage2Mock.get_members()

func kick_member(account_id: String) -> Dictionary:
	await _delay()
	return Stage2Mock.kick_member(account_id)

# ---------------------------------------------------------------- 互助面板

func fetch_aid() -> Dictionary:
	await _delay()
	return Stage2Mock.get_aid()

func aid_harvest(target_account_id: String, plot_index: int) -> Dictionary:
	await _delay()
	return Stage2Mock.aid_harvest(target_account_id, plot_index)

func aid_water(target_account_id: String, plot_index: int) -> Dictionary:
	await _delay()
	return Stage2Mock.aid_water(target_account_id, plot_index)

func aid_guard(target_account_id: String) -> Dictionary:
	await _delay()
	return Stage2Mock.aid_guard(target_account_id)

# ---------------------------------------------------------------- 部落订单

func fetch_orders(week_start_at: int = 0) -> Dictionary:
	await _delay()
	return Stage2Mock.get_orders(week_start_at)

## 定稿交付体：items 为 [{"item_id": "wheat", "qty": 24}] 批量请求，原子校验
func deliver_order(order_id: String, items: Array) -> Dictionary:
	await _delay()
	return Stage2Mock.deliver_order(order_id, items)

# ---------------------------------------------------------------- 部落仓库

func fetch_warehouse() -> Dictionary:
	await _delay()
	return Stage2Mock.get_warehouse()

func warehouse_deposit(item_id: String, qty: int) -> Dictionary:
	await _delay()
	return Stage2Mock.deposit_warehouse(item_id, qty)

func warehouse_withdraw(item_id: String, qty: int) -> Dictionary:
	await _delay()
	return Stage2Mock.withdraw_warehouse(item_id, qty)

func fetch_warehouse_logs(limit: int = 50) -> Dictionary:
	await _delay()
	return Stage2Mock.get_warehouse_logs(limit)

# ---------------------------------------------------------------- 通用工具

func error_text(code: int, fallback: String = "") -> String:
	return Stage2Codes.text(code, fallback)

func now_ms() -> int:
	return int(Time.get_unix_time_from_system() * 1000.0)

## 每日 04:00（UTC+8）跨日判定，页面可据此自动刷新余额
func day_index_now() -> int:
	var local_seconds := float(now_ms()) / 1000.0 + 8.0 * 3600.0 - 4.0 * 3600.0
	return int(floor(local_seconds / 86400.0))

func format_remaining(seconds: int) -> String:
	var total := maxi(seconds, 0)
	var days := total / 86400
	var hours := (total % 86400) / 3600
	var minutes := (total % 3600) / 60
	var secs := total % 60
	if days > 0:
		return "剩 %d 天 %d 小时" % [days, hours]
	if hours > 0:
		return "剩 %d 小时 %02d 分" % [hours, minutes]
	if minutes > 0:
		return "剩 %d 分 %02d 秒" % [minutes, secs]
	return "剩 %d 秒" % secs

func format_remaining_ms(ms: int) -> String:
	return format_remaining(maxi(0, int(ceil(float(ms) / 1000.0))))

func format_timestamp(ms: int) -> String:
	var dt := Time.get_datetime_dict_from_unix_time(int(ms / 1000) + 8 * 3600)
	return "%02d-%02d %02d:%02d" % [int(dt.get("month", 1)), int(dt.get("day", 1)), int(dt.get("hour", 0)), int(dt.get("minute", 0))]

# ---------------------------------------------------------------- 仅供预览/自测

func set_mock_scenario(scenario_name: String) -> void:
	Stage2Mock.set_scenario(scenario_name)

func reset_mock() -> void:
	Stage2Mock.reset()
