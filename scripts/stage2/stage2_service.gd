extends Node
## 阶段 2 客户端服务门面（Autoload 名：Stage2）
## B 批：默认走真实 HTTP（复用 Net 的 base_url / Bearer token / 幂等键 / 重试 / 信封与错误透传），
## 并对服务端实际字段做兼容归一化；Stage2Mock 仅保留给离线预览/自测（set_mock_scenario 开启）。
## 接口形状见 docs/stage2-api-contract.md（v2 + 0.2.1 补充）。

const MOCK_DELAY_SECONDS := 0.06

const PATH_TRIBE := "/api/v1/tribe"
const PATH_TRIBES := "/api/v1/tribes"
const PATH_TRIBE_MEMBERS := "/api/v1/tribe/members"
const PATH_TRIBE_AID := "/api/v1/tribe/aid"
const PATH_TRIBE_ORDERS := "/api/v1/tribe/orders"
const PATH_TRIBE_WAREHOUSE := "/api/v1/tribe/warehouse"
const PATH_TRIBE_WAREHOUSE_LOGS := "/api/v1/tribe/warehouse/logs"

const DEFAULT_MAX_CONTRIBUTORS := 5
const DEFAULT_MIN_CONTRIBUTORS := 3
const DEFAULT_MIN_SHARE_FOR_CONTRIBUTOR := 0.20
const DEFAULT_MAX_SHARE_PER_MEMBER := 0.60
const DEFAULT_HISTORY_WEEKS := 4
const DEFAULT_GUARD_SECONDS := 7200
const DEFAULT_BLOCK_CHANCE := 0.5
const DEFAULT_FORBIDDEN_ITEMS := ["troops"]

## true 时全部走 Stage2Mock（仅预览/离线自测）；默认 false = 真实 HTTP
var use_mock: bool = false

func is_mock() -> bool:
	return use_mock

func use_real_backend() -> void:
	use_mock = false

func _delay() -> void:
	if MOCK_DELAY_SECONDS > 0.0 and is_inside_tree():
		await get_tree().create_timer(MOCK_DELAY_SECONDS).timeout

# ---------------------------------------------------------------- 部落大厅

func fetch_tribe() -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.get_tribe()
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_GET, PATH_TRIBE)
	return _normalize_overview(result)

func list_tribes() -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.list_tribes()
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_GET, PATH_TRIBES)
	result = _payload(result)
	if not _is_ok(result):
		return result
	var data: Dictionary = result.get("data", {})
	var items: Array = []
	if typeof(data.get("items", [])) == TYPE_ARRAY:
		for item_any in data["items"]:
			if typeof(item_any) == TYPE_DICTIONARY:
				items.append(_normalize_tribe(item_any))
	data["items"] = items
	data["total"] = int(data.get("total", items.size()))
	result["data"] = data
	return result

func create_tribe(tribe_name: String, tag: String) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.create_tribe(tribe_name, tag)
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, PATH_TRIBE + "/create", {
		"name": tribe_name,
		"tag": tag,
	})
	return _normalize_overview(result)

func join_tribe(tribe_id: String) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.join_tribe(tribe_id)
	var path := "%s/%s/join" % [PATH_TRIBES, str(tribe_id).uri_encode()]
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, path, {})
	return _normalize_overview(result)

func leave_tribe() -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.leave_tribe()
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, PATH_TRIBE + "/leave", {})
	return _payload(result)

func disband_tribe() -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.disband_tribe()
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, PATH_TRIBE + "/disband", {})
	return _payload(result)

func transfer_leadership(account_id: String) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.transfer_leadership(account_id)
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, PATH_TRIBE + "/transfer", {
		"account_id": account_id,
	})
	return _payload(result)

# ---------------------------------------------------------------- 成员列表

func fetch_members() -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.get_members()
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_GET, PATH_TRIBE_MEMBERS)
	result = _payload(result)
	if not _is_ok(result):
		return result
	var data: Dictionary = result.get("data", {})
	var members: Array = []
	if typeof(data.get("members", [])) == TYPE_ARRAY:
		for member_any in data["members"]:
			if typeof(member_any) != TYPE_DICTIONARY:
				continue
			var member: Dictionary = (member_any as Dictionary).duplicate(true)
			member["account_id"] = str(member.get("account_id", ""))
			member["name"] = str(member.get("name", member.get("nickname", "成员")))
			member["level"] = int(member.get("level", 1))
			member["role"] = str(member.get("role", "member"))
			# online = 最近一次登录在 5 分钟内的近似，不是实时在线
			member["online"] = bool(member.get("online", false))
			member["joined_at"] = int(member.get("joined_at", 0))
			member["is_me"] = bool(member.get("is_me", false))
			members.append(member)
	if typeof(data.get("tribe", null)) == TYPE_DICTIONARY:
		var tribe: Dictionary = _normalize_tribe(data["tribe"])
		if int(tribe.get("member_count", 0)) <= 0:
			tribe["member_count"] = members.size()
		data["tribe"] = tribe
	data["members"] = members
	result["data"] = data
	return result

func kick_member(account_id: String) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.kick_member(account_id)
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, PATH_TRIBE + "/kick", {
		"account_id": account_id,
	})
	result = _payload(result)
	if _is_ok(result):
		var data: Dictionary = result.get("data", {})
		if not data.has("member_count"):
			data["member_count"] = 0
		if not data.has("active"):
			data["active"] = int(data.get("member_count", 0)) >= 3
		result["data"] = data
	return result

# ---------------------------------------------------------------- 互助面板

func fetch_aid() -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.get_aid()
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_GET, PATH_TRIBE_AID)
	result = _payload(result)
	if not _is_ok(result):
		return result
	var data: Dictionary = result.get("data", {})
	var daily: Dictionary = _dict(data.get("daily", {}))
	var xp: Dictionary = _dict(daily.get("xp", {}))
	# 服务端 A 批 daily.xp 用 limit，契约 v2 用 cap；两者都补齐
	if not xp.has("cap"):
		xp["cap"] = int(xp.get("limit", data.get("xp_daily_cap", 30)))
	if not xp.has("used"):
		xp["used"] = 0
	daily["xp"] = xp
	data["daily"] = daily
	if not data.has("xp_daily_cap"):
		data["xp_daily_cap"] = int(xp.get("cap", 30))
	var targets: Array = []
	if typeof(data.get("targets", [])) == TYPE_ARRAY:
		for target_any in data["targets"]:
			if typeof(target_any) != TYPE_DICTIONARY:
				continue
			var target: Dictionary = (target_any as Dictionary).duplicate(true)
			target["guard"] = _normalize_guard(target.get("guard", {}))
			var plots: Array = []
			if typeof(target.get("plots", [])) == TYPE_ARRAY:
				for plot_any in target["plots"]:
					if typeof(plot_any) != TYPE_DICTIONARY:
						continue
					var plot: Dictionary = (plot_any as Dictionary).duplicate(true)
					plot["plot_index"] = int(plot.get("plot_index", 0))
					plot["state"] = str(plot.get("state", "empty"))
					plot["reward_preview_qty"] = int(plot.get("reward_preview_qty", 0))
					if not plot.has("harvested_today"):
						plot["harvested_today"] = false
					if not plot.has("watered_today"):
						plot["watered_today"] = false
					plots.append(plot)
			target["plots"] = plots
			targets.append(target)
	data["targets"] = targets
	result["data"] = data
	return result

func aid_harvest(target_account_id: String, plot_index: int) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.aid_harvest(target_account_id, plot_index)
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, PATH_TRIBE_AID + "/harvest", {
		"target_account_id": target_account_id,
		"plot_index": plot_index,
	})
	return _payload(result)

func aid_water(target_account_id: String, plot_index: int) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.aid_water(target_account_id, plot_index)
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, PATH_TRIBE_AID + "/water", {
		"target_account_id": target_account_id,
		"plot_index": plot_index,
	})
	return _payload(result)

func aid_guard(target_account_id: String) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.aid_guard(target_account_id)
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, PATH_TRIBE_AID + "/guard", {
		"target_account_id": target_account_id,
	})
	result = _payload(result)
	if _is_ok(result):
		var data: Dictionary = result.get("data", {})
		data["guard"] = _normalize_guard(data.get("guard", {}))
		if not data.has("blocked"):
			data["blocked"] = false
		result["data"] = data
	return result

# ---------------------------------------------------------------- 部落订单

func fetch_orders(week_start_at: int = 0) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.get_orders(week_start_at)
	var path := PATH_TRIBE_ORDERS
	if week_start_at > 0:
		path += "?week_start_at=%d" % week_start_at
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_GET, path)
	result = _payload(result)
	if not _is_ok(result):
		return result
	return _normalize_orders_result(result)

## 定稿交付体：items 为 [{"item_id": "wheat", "qty": 24}] 批量请求，原子校验
func deliver_order(order_id: String, items: Array) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.deliver_order(order_id, items)
	var path := "%s/%s/deliver" % [PATH_TRIBE_ORDERS, str(order_id).uri_encode()]
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, path, {"items": items})
	result = _payload(result)
	if not _is_ok(result):
		return result
	var data: Dictionary = result.get("data", {})
	if typeof(data.get("order", null)) == TYPE_DICTIONARY:
		var order: Dictionary = _normalize_order(data["order"], data["order"])
		data["order"] = order
		if not data.has("settlement_block_reason"):
			data["settlement_block_reason"] = str(order.get("settlement_block_reason", ""))
		if not data.has("contributor_count"):
			data["contributor_count"] = int(order.get("contributor_count", 0))
		if not data.has("max_contributors"):
			data["max_contributors"] = int(order.get("max_contributors", DEFAULT_MAX_CONTRIBUTORS))
		if typeof(data.get("allocations", null)) != TYPE_ARRAY:
			data["allocations"] = order.get("allocations", [])
	result["data"] = data
	return result

# ---------------------------------------------------------------- 部落仓库

func fetch_warehouse() -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.get_warehouse()
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_GET, PATH_TRIBE_WAREHOUSE)
	result = _payload(result)
	if not _is_ok(result):
		return result
	var data: Dictionary = result.get("data", {})
	if typeof(data.get("items", null)) != TYPE_ARRAY:
		data["items"] = []
	if typeof(data.get("my_inventory", null)) != TYPE_ARRAY:
		data["my_inventory"] = []
	if typeof(data.get("forbidden_items", null)) != TYPE_ARRAY:
		data["forbidden_items"] = DEFAULT_FORBIDDEN_ITEMS.duplicate()
	else:
		data["forbidden_items"] = data["forbidden_items"].duplicate()
	# 服务端 my_inventory 是完整背包（含种子等不可存物品）；仓库仅可存作物，
	# 过滤掉种子与 forbidden_items，避免页面给出必然返回 2127 的存入按钮。
	var forbidden: Array = data["forbidden_items"]
	var storeable: Array = []
	for item_any in data["my_inventory"]:
		if typeof(item_any) != TYPE_DICTIONARY:
			continue
		var item: Dictionary = (item_any as Dictionary).duplicate(true)
		var item_id := str(item.get("item_id", ""))
		if item_id == "" or item_id.ends_with("_seed") or forbidden.has(item_id):
			continue
		storeable.append(item)
	data["my_inventory"] = storeable
	result["data"] = data
	return result

func warehouse_deposit(item_id: String, qty: int) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.deposit_warehouse(item_id, qty)
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, PATH_TRIBE_WAREHOUSE + "/deposit", {
		"item_id": item_id,
		"qty": qty,
	})
	return _payload(result)

func warehouse_withdraw(item_id: String, qty: int) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.withdraw_warehouse(item_id, qty)
	var result: Dictionary = await Net.api_request(HTTPClient.METHOD_POST, PATH_TRIBE_WAREHOUSE + "/withdraw", {
		"item_id": item_id,
		"qty": qty,
	})
	return _payload(result)

func fetch_warehouse_logs(limit: int = 50) -> Dictionary:
	if use_mock:
		await _delay()
		return Stage2Mock.get_warehouse_logs(limit)
	var result: Dictionary = await Net.api_request(
		HTTPClient.METHOD_GET, "%s?limit=%d" % [PATH_TRIBE_WAREHOUSE_LOGS, clampi(limit, 1, 100)]
	)
	result = _payload(result)
	if _is_ok(result):
		var data: Dictionary = result.get("data", {})
		if typeof(data.get("items", null)) != TYPE_ARRAY:
			data["items"] = []
		result["data"] = data
	return result

# ---------------------------------------------------------------- 归一化

func _is_ok(result: Dictionary) -> bool:
	return bool(result.get("ok", false))

func _dict(value: Variant) -> Dictionary:
	return value if typeof(value) == TYPE_DICTIONARY else {}

func _payload(result: Dictionary) -> Dictionary:
	if _is_ok(result) and typeof(result.get("data", null)) != TYPE_DICTIONARY:
		result["data"] = {}
	return result

func _normalize_player(raw: Dictionary) -> Dictionary:
	var player: Dictionary = raw.duplicate(true)
	if str(player.get("name", "")) == "":
		player["name"] = str(player.get("nickname", "农夫"))
	player["id"] = str(player.get("id", ""))
	player["level"] = int(player.get("level", 1))
	player["coins"] = int(player.get("coins", 0))
	player["exp"] = int(player.get("exp", 0))
	return player

func _normalize_tribe(raw: Dictionary) -> Dictionary:
	var tribe: Dictionary = raw.duplicate(true)
	tribe["id"] = str(tribe.get("id", ""))
	tribe["name"] = str(tribe.get("name", "部落"))
	tribe["tag"] = str(tribe.get("tag", ""))
	tribe["level"] = int(tribe.get("level", 1))
	tribe["contribution_points"] = int(tribe.get("contribution_points", 0))
	tribe["member_count"] = int(tribe.get("member_count", 0))
	tribe["max_members"] = int(tribe.get("max_members", 10))
	return tribe

func _normalize_guard(raw_any: Variant) -> Dictionary:
	var raw: Dictionary = _dict(raw_any)
	return {
		"active": bool(raw.get("active", false)),
		"expires_at": int(raw.get("expires_at", 0)),
		"remaining_seconds": int(raw.get("remaining_seconds", 0)),
		"duration_seconds": int(raw.get("duration_seconds", DEFAULT_GUARD_SECONDS)),
		"steal_block_chance": float(raw.get("steal_block_chance", DEFAULT_BLOCK_CHANCE)),
	}

func _normalize_overview(result: Dictionary) -> Dictionary:
	var res: Dictionary = _payload(result)
	if not _is_ok(res):
		return res
	var data: Dictionary = res.get("data", {})
	if typeof(data.get("player", null)) == TYPE_DICTIONARY:
		data["player"] = _normalize_player(data["player"])
	else:
		data["player"] = _normalize_player({})
	if typeof(data.get("tribe", null)) == TYPE_DICTIONARY:
		data["tribe"] = _normalize_tribe(data["tribe"])
	else:
		data["tribe"] = null
	if not data.has("in_tribe"):
		data["in_tribe"] = data.get("tribe") != null
	if typeof(data.get("eligibility", null)) != TYPE_DICTIONARY:
		data["eligibility"] = {}
	if typeof(data.get("cooldown", null)) != TYPE_DICTIONARY:
		data["cooldown"] = {"active": false, "scope": "", "expires_at": 0, "remaining_seconds": 0}
	res["data"] = data
	return res

func _normalize_orders_result(result: Dictionary) -> Dictionary:
	var data: Dictionary = result.get("data", {})
	var week_start_at := int(data.get("week_start_at", 0))
	if week_start_at <= 0:
		week_start_at = int(Time.get_unix_time_from_system() * 1000.0)
	data["week_start_at"] = week_start_at
	if not data.has("week_no"):
		data["week_no"] = _iso_week_no(week_start_at)
	data["min_contributors"] = int(data.get("min_contributors", DEFAULT_MIN_CONTRIBUTORS))
	data["max_contributors"] = int(data.get("max_contributors", DEFAULT_MAX_CONTRIBUTORS))
	data["min_share_for_contributor"] = float(data.get("min_share_for_contributor", DEFAULT_MIN_SHARE_FOR_CONTRIBUTOR))
	data["max_share_per_member"] = float(data.get("max_share_per_member", DEFAULT_MAX_SHARE_PER_MEMBER))
	data["history_weeks"] = int(data.get("history_weeks", DEFAULT_HISTORY_WEEKS))
	var orders: Array = []
	if typeof(data.get("orders", [])) == TYPE_ARRAY:
		for order_any in data["orders"]:
			if typeof(order_any) == TYPE_DICTIONARY:
				orders.append(_normalize_order(order_any, data))
	data["orders"] = orders
	result["data"] = data
	return result

func _normalize_order(raw: Dictionary, top: Dictionary) -> Dictionary:
	var order: Dictionary = raw.duplicate(true)
	var min_contributors := int(order.get("min_contributors", top.get("min_contributors", DEFAULT_MIN_CONTRIBUTORS)))
	var max_contributors := int(order.get("max_contributors", top.get("max_contributors", DEFAULT_MAX_CONTRIBUTORS)))
	var min_share := float(order.get("min_share_for_contributor", top.get("min_share_for_contributor", DEFAULT_MIN_SHARE_FOR_CONTRIBUTOR)))
	var max_share := float(order.get("max_share_per_member", top.get("max_share_per_member", DEFAULT_MAX_SHARE_PER_MEMBER)))
	var week_start_at := int(order.get("week_start_at", top.get("week_start_at", 0)))
	order["week_start_at"] = week_start_at
	if not order.has("week_no"):
		order["week_no"] = int(top.get("week_no", _iso_week_no(week_start_at)))
	order["min_contributors"] = min_contributors
	order["max_contributors"] = max_contributors
	order["min_share_for_contributor"] = min_share
	order["max_share_per_member"] = max_share

	var reqs: Array = []
	var required_total := 0
	var delivered_total := 0
	if typeof(order.get("requirements", [])) == TYPE_ARRAY:
		for req_any in order["requirements"]:
			if typeof(req_any) != TYPE_DICTIONARY:
				continue
			var req: Dictionary = (req_any as Dictionary).duplicate(true)
			var qty := int(req.get("qty", 0))
			var delivered := int(req.get("delivered", 0))
			req["qty"] = qty
			req["delivered"] = delivered
			if not req.has("remaining"):
				req["remaining"] = maxi(0, qty - delivered)
			required_total += qty
			delivered_total += delivered
			reqs.append(req)
	order["requirements"] = reqs
	var progress: Dictionary = _dict(order.get("progress", {})).duplicate(true)
	if not progress.has("delivered_qty"):
		progress["delivered_qty"] = delivered_total
	if not progress.has("required_qty"):
		progress["required_qty"] = required_total
	if not progress.has("percent"):
		progress["percent"] = clampi(int(round(100.0 * float(delivered_total) / float(required_total))), 0, 100) if required_total > 0 else 0
	if not progress.has("complete"):
		progress["complete"] = required_total > 0 and delivered_total >= required_total
	order["progress"] = progress

	var share_threshold := int(ceil(float(required_total) * min_share)) if required_total > 0 else 0
	var max_member_qty := int(floor(float(required_total) * max_share)) if required_total > 0 else 0
	order["share_threshold_qty"] = int(order.get("share_threshold_qty", share_threshold))
	order["max_member_qty"] = int(order.get("max_member_qty", max_member_qty))

	var contributors: Array = []
	var contrib_sum := 0
	if typeof(order.get("contributors", [])) == TYPE_ARRAY:
		for contrib_any in order["contributors"]:
			if typeof(contrib_any) == TYPE_DICTIONARY:
				var contrib: Dictionary = (contrib_any as Dictionary).duplicate(true)
				contrib["delivered_qty"] = int(contrib.get("delivered_qty", 0))
				contrib_sum += int(contrib["delivered_qty"])
				contributors.append(contrib)
	var qualified_count := 0
	for contrib_any in contributors:
		var contrib: Dictionary = contrib_any
		var delivered := int(contrib.get("delivered_qty", 0))
		# 服务端当前只返回达标者；若返回未达标者则以门槛判定
		var qualified := bool(contrib.get("qualified", delivered >= share_threshold))
		contrib["qualified"] = qualified
		contrib["ratio"] = float(delivered) / float(contrib_sum) if contrib_sum > 0 else 0.0
		if qualified:
			qualified_count += 1
	order["contributors"] = contributors
	if not order.has("contributor_count"):
		order["contributor_count"] = qualified_count
	else:
		order["contributor_count"] = int(order["contributor_count"])

	var me: Dictionary = _dict(order.get("me", {})).duplicate(true)
	var me_id := str(me.get("account_id", ""))
	if me_id == "":
		me_id = str(Net.player.get("id", "")) if not use_mock else ""
		me["account_id"] = me_id
	var me_delivered := int(me.get("delivered_qty", 0))
	me["delivered_qty"] = me_delivered
	me["contributed"] = bool(me.get("contributed", me_delivered > 0))
	if not me.has("qualified"):
		me["qualified"] = share_threshold > 0 and me_delivered >= share_threshold
	me["share"] = float(me_delivered) / float(delivered_total) if delivered_total > 0 else 0.0
	order["me"] = me

	if not order.has("can_deliver"):
		var remaining := maxi(0, required_total - delivered_total)
		order["can_deliver"] = str(order.get("status", "open")) == "open" and remaining > 0 and me_delivered < int(order["max_member_qty"])
	if not order.has("settlement_block_reason"):
		order["settlement_block_reason"] = ""
	if typeof(order.get("allocations", null)) != TYPE_ARRAY:
		order["allocations"] = []
	if typeof(order.get("reward_preview", null)) != TYPE_DICTIONARY:
		order["reward_preview"] = {"total_coins": 0, "total_xp": 0, "tp_on_settlement": 0}
	return order

# ---------------------------------------------------------------- 通用工具

func error_text(code: int, fallback: String = "") -> String:
	return Stage2Codes.text(code, fallback)

func now_ms() -> int:
	if use_mock:
		return int(Time.get_unix_time_from_system() * 1000.0)
	return Net.server_now_ms()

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

## ISO 周序号（按 UTC+8 本地日期），仅展示用
func _iso_week_no(ms: int) -> int:
	var dt := Time.get_datetime_dict_from_unix_time(int(ms / 1000) + 8 * 3600)
	var year := int(dt.get("year", 1970))
	var month := int(dt.get("month", 1))
	var day := int(dt.get("day", 1))
	var weekday := int(dt.get("weekday", 0))  # 0=周日，1=周一
	var days_before := [0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334]
	var doy := int(days_before[clampi(month - 1, 0, 11)]) + day
	var leap := (year % 4 == 0 and year % 100 != 0) or year % 400 == 0
	if month > 2 and leap:
		doy += 1
	var monday_index := (weekday + 6) % 7
	var iso_week := int((doy - monday_index + 10) / 7)
	if iso_week < 1:
		iso_week = 52
	elif iso_week > 53:
		iso_week = 1
	return iso_week

# ---------------------------------------------------------------- 仅供预览/自测

func set_mock_scenario(scenario_name: String) -> void:
	use_mock = true
	Stage2Mock.set_scenario(scenario_name)

func reset_mock() -> void:
	Stage2Mock.reset()
