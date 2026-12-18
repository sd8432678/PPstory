class_name Stage2Mock
extends RefCounted
## 阶段 2 客户端 A 批 · 纯本地 Mock 数据源（不接真服务端）
## 所有返回值按 docs/stage2-api-contract.md 的「服务端信封 + data」组织，
## 页面只依赖 Stage2 服务门面，后续切真实 HTTP 时无需重写页面。
## 数值口径来自 config/stage2_config.json 0.1.0（只读）。

const MAX_MEMBERS := 10
const MIN_MEMBERS_ACTIVE := 3
const CREATE_MIN_LEVEL := 5
const CREATE_COST_COINS := 3000
const JOIN_MIN_LEVEL := 3
const JOIN_COST_COINS := 0
const LEAVE_COOLDOWN_SECONDS := 86400
const DISSOLVE_COOLDOWN_SECONDS := 86400
const SOON_XP_DAILY_CAP := 30
const AID_DAILY_XP_CAP := 30
const GUARD_DURATION_SECONDS := 7200
const WAREHOUSE_UNLOCK_LEVEL := 2
const WAREHOUSE_LOG_RETENTION_SECONDS := 604800
const FORBIDDEN_WAREHOUSE_ITEMS := ["troops"]
const TRIBE_ORDER_MIN_CONTRIBUTORS := 3
const TRIBE_ORDER_REWARD_MULTIPLIER := 2.2
const TRIBE_ORDER_XP_MULTIPLIER := 2.2
const TRIBE_ORDER_TP := 100

## 与 stage2_config.json tribe.levels 对齐
const LEVEL_TABLE := [
	{"level": 1, "contribution_points": 0, "harvest_aid_per_day": 3, "water_aid_per_day": 0, "guard_aid_per_day": 0, "warehouse_slots": 0, "tribe_orders_per_week": 3},
	{"level": 2, "contribution_points": 400, "harvest_aid_per_day": 4, "water_aid_per_day": 4, "guard_aid_per_day": 0, "warehouse_slots": 100, "tribe_orders_per_week": 3},
	{"level": 3, "contribution_points": 1200, "harvest_aid_per_day": 5, "water_aid_per_day": 4, "guard_aid_per_day": 1, "warehouse_slots": 200, "tribe_orders_per_week": 3},
	{"level": 4, "contribution_points": 3000, "harvest_aid_per_day": 5, "water_aid_per_day": 4, "guard_aid_per_day": 1, "warehouse_slots": 300, "tribe_orders_per_week": 4},
	{"level": 5, "contribution_points": 6000, "harvest_aid_per_day": 5, "water_aid_per_day": 5, "guard_aid_per_day": 2, "warehouse_slots": 400, "tribe_orders_per_week": 4},
]

const CONTRIBUTION_SOURCES := {
	"harvest_aid": 10,
	"water_aid": 10,
	"guard_aid": 15,
	"tribe_order_complete": 100,
	"member_daily_first_login": 5,
}

static var _ready := false
static var _in_tribe := true
static var _tribe: Dictionary = {}
static var _members: Array = []
static var _player: Dictionary = {}
static var _cooldown: Dictionary = {}
static var _daily: Dictionary = {}
static var _targets: Array = []
static var _orders: Array = []
static var _warehouse_items: Array = []
static var _warehouse_logs: Array = []
static var _my_inventory: Array = []
static var _next_log_id := 1005
static var _day_key := -1
static var _joinable: Array = []

# ---------------------------------------------------------------- 门面数据

static func get_tribe() -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	_refresh_cooldown()
	var player_view := _player_view()
	var data := {
		"in_tribe": _in_tribe,
		"player": player_view,
		"tribe": _tribe_view() if _in_tribe else null,
		"eligibility": _eligibility(),
		"cooldown": _cooldown_view(),
	}
	return _ok(data)

static func list_tribes() -> Dictionary:
	_ensure_ready()
	var items: Array = []
	for item_any in _joinable:
		var item: Dictionary = item_any
		if _in_tribe and str(item.get("id", "")) == str(_tribe.get("id", "")):
			continue
		items.append(item.duplicate(true))
	return _ok({"items": items, "total": items.size()})

static func create_tribe(name: String, tag: String) -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	_refresh_cooldown()
	var now := _now_ms()
	var clean_name := name.strip_edges()
	var clean_tag := tag.strip_edges()
	if _in_tribe:
		return _err(Stage2Codes.ALREADY_IN_TRIBE)
	if _cooldown.get("active", false):
		return _err(Stage2Codes.COOLDOWN_ACTIVE, "", {"cooldown": _cooldown_view()})
	if clean_name.length() < 2 or clean_name.length() > 8:
		return _err(Stage2Codes.TRIBE_NAME_INVALID, "部落名称需为 2-8 个字")
	if clean_tag.length() != 4:
		return _err(Stage2Codes.TRIBE_NAME_INVALID, "部落标签需为 4 个字")
	for item_any in _joinable:
		var item: Dictionary = item_any
		if str(item.get("name", "")) == clean_name:
			return _err(Stage2Codes.TRIBE_NAME_TAKEN)
	if int(_player.get("level", 1)) < CREATE_MIN_LEVEL:
		return _err(Stage2Codes.LEVEL_TOO_LOW, "创建部落需要 Lv.%d" % CREATE_MIN_LEVEL)
	if int(_player.get("coins", 0)) < CREATE_COST_COINS:
		return _err(Stage2Codes.COINS_NOT_ENOUGH)
	_player["coins"] = int(_player.get("coins", 0)) - CREATE_COST_COINS
	_in_tribe = true
	_tribe = _make_tribe("tribe_user_%d" % now, clean_name, clean_tag, 1, 0, 1, "leader", now)
	_members = [_member_view_from_player(now)]
	_tribe["member_count"] = _members.size()
	_tribe["active"] = _members.size() >= MIN_MEMBERS_ACTIVE
	_targets = []
	_orders = _make_fresh_orders(now)
	_warehouse_items = []
	_warehouse_logs = []
	_reset_daily_for_level(1)
	return _ok({"tribe": _tribe_view(), "player": _player_view()})

static func join_tribe(tribe_id: String) -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	_refresh_cooldown()
	var now := _now_ms()
	if _in_tribe:
		return _err(Stage2Codes.ALREADY_IN_TRIBE)
	if _cooldown.get("active", false):
		return _err(Stage2Codes.COOLDOWN_ACTIVE, "", {"cooldown": _cooldown_view()})
	var picked: Dictionary = {}
	for item_any in _joinable:
		var item: Dictionary = item_any
		if str(item.get("id", "")) == tribe_id:
			picked = item
			break
	if picked.is_empty():
		return _err(Stage2Codes.TRIBE_NOT_FOUND)
	if int(_player.get("level", 1)) < JOIN_MIN_LEVEL:
		return _err(Stage2Codes.LEVEL_TOO_LOW, "加入部落需要 Lv.%d" % JOIN_MIN_LEVEL)
	if int(picked.get("member_count", 0)) >= int(picked.get("max_members", MAX_MEMBERS)):
		return _err(Stage2Codes.TRIBE_FULL)
	var level := int(picked.get("level", 1))
	var points := int(_level_row(level).get("contribution_points", 0))
	var count := int(picked.get("member_count", 0)) + 1
	_tribe = _make_tribe(str(picked.get("id", "")), str(picked.get("name", "")), str(picked.get("tag", "")), level, points, count, "member", now)
	_in_tribe = true
	_members = _make_joined_members(str(picked.get("leader_name", "族长")), count, now)
	_tribe["member_count"] = _members.size()
	_tribe["active"] = _members.size() >= MIN_MEMBERS_ACTIVE
	_targets = _build_targets(now)
	_orders = _make_fresh_orders(now)
	_warehouse_items = []
	_warehouse_logs = []
	_reset_daily_for_level(level)
	return _ok({"tribe": _tribe_view(), "player": _player_view()})

static func leave_tribe() -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	if str(_tribe.get("my_role", "member")) == "leader":
		return _err(Stage2Codes.PERMISSION_DENIED, "族长不能直接退出，请使用解散部落")
	_in_tribe = false
	_set_cooldown("leave", LEAVE_COOLDOWN_SECONDS)
	return _ok({"in_tribe": false, "cooldown": _cooldown_view()})

static func disband_tribe() -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	if str(_tribe.get("my_role", "member")) != "leader":
		return _err(Stage2Codes.PERMISSION_DENIED)
	_in_tribe = false
	_set_cooldown("disband", DISSOLVE_COOLDOWN_SECONDS)
	return _ok({"in_tribe": false, "cooldown": _cooldown_view()})

static func kick_member(account_id: String) -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	if str(_tribe.get("my_role", "member")) != "leader":
		return _err(Stage2Codes.PERMISSION_DENIED)
	if account_id == str(_player.get("id", "")):
		return _err(Stage2Codes.PERMISSION_DENIED, "族长不能踢出自己")
	var idx := -1
	for i in range(_members.size()):
		var member: Dictionary = _members[i]
		if str(member.get("account_id", "")) == account_id:
			idx = i
			break
	if idx < 0:
		return _err(Stage2Codes.NOT_FOUND, "成员不存在")
	_members.remove_at(idx)
	var kept_targets: Array = []
	for target_any in _targets:
		var target: Dictionary = target_any
		if str(target.get("account_id", "")) == account_id:
			continue
		kept_targets.append(target)
	_targets = kept_targets
	_sync_tribe_counts()
	return _ok({
		"account_id": account_id,
		"member_count": int(_tribe.get("member_count", 0)),
		"active": bool(_tribe.get("active", false)),
	})

static func get_members() -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	var view_members: Array = []
	for member_any in _members:
		var member: Dictionary = member_any
		view_members.append(member.duplicate(true))
	return _ok({
		"tribe": {
			"id": str(_tribe.get("id", "")),
			"name": str(_tribe.get("name", "")),
			"tag": str(_tribe.get("tag", "")),
			"level": int(_tribe.get("level", 1)),
			"member_count": int(_tribe.get("member_count", view_members.size())),
			"max_members": int(_tribe.get("max_members", MAX_MEMBERS)),
			"active": bool(_tribe.get("active", false)),
			"min_members_to_activate": MIN_MEMBERS_ACTIVE,
		},
		"members": view_members,
	})

static func get_aid() -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	_sync_daily_limits()
	var now := _now_ms()
	var targets_view: Array = []
	for target_any in _targets:
		var target: Dictionary = target_any
		targets_view.append(_aid_view(target, now))
	return _ok({
		"active": bool(_tribe.get("active", false)),
		"tribe": {
			"id": str(_tribe.get("id", "")),
			"name": str(_tribe.get("name", "")),
			"level": int(_tribe.get("level", 1)),
			"member_count": int(_tribe.get("member_count", 0)),
			"min_members_to_activate": MIN_MEMBERS_ACTIVE,
		},
		"daily": _daily.duplicate(true),
		"xp_daily_cap": AID_DAILY_XP_CAP,
		"targets": targets_view,
	})

static func aid_harvest(target_account_id: String, plot_index: int) -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	if not bool(_tribe.get("active", false)):
		return _err(Stage2Codes.AID_NOT_ACTIVE)
	_sync_daily_limits()
	if int(_daily["harvest"]["used"]) >= int(_daily["harvest"]["limit"]):
		return _err(Stage2Codes.AID_QUOTA_EXHAUSTED, "今日帮收次数已用完")
	var target := _find_target(target_account_id)
	if target.is_empty() or target_account_id == str(_player.get("id", "")):
		return _err(Stage2Codes.AID_TARGET_INVALID)
	var plot := _find_plot(target, plot_index)
	if plot.is_empty():
		return _err(Stage2Codes.AID_TARGET_INVALID)
	if str(plot.get("state", "")) != "ripe":
		return _err(Stage2Codes.AID_PLOT_STATE_INVALID, "帮收需要目标地块已成熟")
	if bool(plot.get("harvested_today", false)):
		return _err(Stage2Codes.AID_PLOT_STATE_INVALID, "该地块今日已被帮收")
	plot["harvested_today"] = true
	_daily["harvest"]["used"] = int(_daily["harvest"]["used"]) + 1
	var crop_id := str(plot.get("crop_id", ""))
	var crop_name := str(plot.get("crop_name", crop_id))
	var qty := int(floor(float(int(plot.get("yield_total", 0))) * 0.10))
	if qty < 0:
		qty = 0
	if qty > 0:
		_add_inventory(crop_id, crop_name, qty)
	var tp_added := int(CONTRIBUTION_SOURCES.get("harvest_aid", 10))
	_add_tp(tp_added)
	var xp_granted := _grant_xp(4)
	var message := "帮收成功：获得 %s ×%d（+%d TP，+%d 经验）" % [crop_name, qty, tp_added, xp_granted]
	return _ok({
		"action": "harvest",
		"target_account_id": target_account_id,
		"plot_index": plot_index,
		"reward": {"item_id": crop_id, "item_name": crop_name, "qty": qty},
		"contribution": {"tp_added": tp_added, "tp_total": int(_tribe.get("contribution_points", 0))},
		"xp": {"granted": xp_granted, "daily_used": int(_daily["xp"]["used"]), "daily_cap": int(_daily["xp"]["cap"])},
		"daily": {"used": int(_daily["harvest"]["used"]), "limit": int(_daily["harvest"]["limit"])},
		"message": message,
	})

static func aid_water(target_account_id: String, plot_index: int) -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	if not bool(_tribe.get("active", false)):
		return _err(Stage2Codes.AID_NOT_ACTIVE)
	_sync_daily_limits()
	if int(_daily["water"]["used"]) >= int(_daily["water"]["limit"]):
		return _err(Stage2Codes.AID_QUOTA_EXHAUSTED, "今日帮浇次数已用完")
	var target := _find_target(target_account_id)
	if target.is_empty() or target_account_id == str(_player.get("id", "")):
		return _err(Stage2Codes.AID_TARGET_INVALID)
	var plot := _find_plot(target, plot_index)
	if plot.is_empty():
		return _err(Stage2Codes.AID_TARGET_INVALID)
	if str(plot.get("state", "")) != "growing":
		return _err(Stage2Codes.AID_PLOT_STATE_INVALID, "帮浇需要目标地块处于生长中")
	if bool(plot.get("watered_today", false)):
		return _err(Stage2Codes.AID_PLOT_ALREADY_WATERED)
	var now := _now_ms()
	var remain := maxi(0, int(ceil((int(plot.get("ripe_at", 0)) - now) / 1000.0)))
	if remain <= 0:
		return _err(Stage2Codes.AID_PLOT_STATE_INVALID, "该地块已成熟，无法帮浇")
	var reduction := maxi(1, int(floor(float(remain) * 0.10)))
	var new_remain := maxi(0, remain - reduction)
	plot["watered_today"] = true
	plot["ripe_at"] = now + new_remain * 1000
	_daily["water"]["used"] = int(_daily["water"]["used"]) + 1
	var tp_added := int(CONTRIBUTION_SOURCES.get("water_aid", 10))
	_add_tp(tp_added)
	var xp_granted := _grant_xp(3)
	var message := "帮浇成功：剩余时间缩短 %d 秒（+%d TP，+%d 经验）" % [reduction, tp_added, xp_granted]
	return _ok({
		"action": "water",
		"target_account_id": target_account_id,
		"plot_index": plot_index,
		"time_reduction_seconds": reduction,
		"new_remain_seconds": new_remain,
		"contribution": {"tp_added": tp_added, "tp_total": int(_tribe.get("contribution_points", 0))},
		"xp": {"granted": xp_granted, "daily_used": int(_daily["xp"]["used"]), "daily_cap": int(_daily["xp"]["cap"])},
		"daily": {"used": int(_daily["water"]["used"]), "limit": int(_daily["water"]["limit"])},
		"message": message,
	})

static func aid_guard(target_account_id: String) -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	if not bool(_tribe.get("active", false)):
		return _err(Stage2Codes.AID_NOT_ACTIVE)
	_sync_daily_limits()
	if int(_daily["guard"]["limit"]) <= 0:
		return _err(Stage2Codes.AID_QUOTA_EXHAUSTED, "守夜需部落 Lv.3 解锁")
	if int(_daily["guard"]["used"]) >= int(_daily["guard"]["limit"]):
		return _err(Stage2Codes.AID_QUOTA_EXHAUSTED, "今日守夜次数已用完")
	var target := _find_target(target_account_id)
	if target.is_empty() or target_account_id == str(_player.get("id", "")):
		return _err(Stage2Codes.AID_TARGET_INVALID)
	var now := _now_ms()
	var guard: Dictionary = target.get("guard", {})
	var was_active := bool(guard.get("active", false)) and int(guard.get("expires_at", 0)) > now
	# 同一目标不叠加，只刷新为「当前时间 + 2 小时」
	guard["active"] = true
	guard["expires_at"] = now + GUARD_DURATION_SECONDS * 1000
	target["guard"] = guard
	_daily["guard"]["used"] = int(_daily["guard"]["used"]) + 1
	var tp_added := int(CONTRIBUTION_SOURCES.get("guard_aid", 15))
	_add_tp(tp_added)
	var xp_granted := _grant_xp(3)
	var message := "守夜已生效：2 小时内被偷量减半（+%d TP，+%d 经验）" % [tp_added, xp_granted]
	if was_active:
		message = "守夜已续期：到期时间刷新为 2 小时后（+%d TP，+%d 经验）" % [tp_added, xp_granted]
	return _ok({
		"action": "guard",
		"target_account_id": target_account_id,
		"guard": {
			"active": true,
			"expires_at": int(guard.get("expires_at", 0)),
			"remaining_seconds": GUARD_DURATION_SECONDS,
			"duration_seconds": GUARD_DURATION_SECONDS,
			"stolen_loss_reduction": 0.50,
		},
		"refreshed": was_active,
		"contribution": {"tp_added": tp_added, "tp_total": int(_tribe.get("contribution_points", 0))},
		"xp": {"granted": xp_granted, "daily_used": int(_daily["xp"]["used"]), "daily_cap": int(_daily["xp"]["cap"])},
		"daily": {"used": int(_daily["guard"]["used"]), "limit": int(_daily["guard"]["limit"])},
		"message": message,
	})

static func get_orders() -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	var now := _now_ms()
	var views: Array = []
	for order_any in _orders:
		var order: Dictionary = order_any
		views.append(_order_view(order))
	return _ok({
		"week_no": _week_no(now),
		"refresh_weekday": 1,
		"refresh_hour": 4,
		"per_week": int(_benefits_for_level(int(_tribe.get("level", 1))).get("tribe_orders_per_week", 3)),
		"min_contributors": TRIBE_ORDER_MIN_CONTRIBUTORS,
		"min_share_per_member": 0.20,
		"slot_exempt": true,
		"next_refresh_at": _next_monday_4am_ms(now),
		"orders": views,
	})

static func deliver_order(order_id: String, item_id: String, qty: int) -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	var now := _now_ms()
	var order: Dictionary = {}
	for order_any in _orders:
		var candidate: Dictionary = order_any
		if str(candidate.get("id", "")) == order_id:
			order = candidate
			break
	if order.is_empty() or str(order.get("status", "")) != "open":
		return _err(Stage2Codes.ORDER_NOT_FOUND)
	if qty <= 0:
		return _err(Stage2Codes.ORDER_QTY_INVALID)
	var requirements: Array = order.get("requirements", [])
	var req: Dictionary = {}
	for req_any in requirements:
		var candidate_req: Dictionary = req_any
		if str(candidate_req.get("item_id", "")) == item_id:
			req = candidate_req
			break
	if req.is_empty():
		return _err(Stage2Codes.ORDER_QTY_INVALID, "该订单不需要此物品")
	var remaining := int(req.get("qty", 0)) - int(req.get("delivered", 0))
	if qty > remaining:
		return _err(Stage2Codes.ORDER_QTY_INVALID, "交付数量超过剩余需求（剩 %d）" % remaining)
	var inv_qty := _inventory_qty(_my_inventory, item_id)
	if inv_qty < qty:
		return _err(Stage2Codes.ORDER_ITEM_SHORT)
	_change_inventory(_my_inventory, item_id, str(req.get("name", item_id)), -qty, true)
	req["delivered"] = int(req.get("delivered", 0)) + qty
	var contributors: Array = order.get("contributors", [])
	var me_id := str(_player.get("id", ""))
	var found := false
	for contributor_any in contributors:
		var contributor: Dictionary = contributor_any
		if str(contributor.get("account_id", "")) == me_id:
			contributor["delivered_qty"] = int(contributor.get("delivered_qty", 0)) + qty
			found = true
			break
	if not found:
		contributors.append({"account_id": me_id, "name": str(_player.get("name", "我")), "delivered_qty": qty})
	order["contributors"] = contributors

	var required_total := 0
	var delivered_total := 0
	for req_any in requirements:
		var r: Dictionary = req_any
		required_total += int(r.get("qty", 0))
		delivered_total += int(r.get("delivered", 0))
	var message := ""
	if delivered_total >= required_total:
		var min_c := int(order.get("min_contributors", TRIBE_ORDER_MIN_CONTRIBUTORS))
		if contributors.size() >= min_c:
			var preview: Dictionary = order.get("reward_preview", {})
			var allocations := _make_allocations(
				int(preview.get("total_coins", 0)),
				int(preview.get("total_xp", 0)),
				contributors
			)
			order["status"] = "settled"
			order["settled_at"] = now
			order["allocations"] = allocations
			_add_tp(TRIBE_ORDER_TP)
			for alloc_any in allocations:
				var alloc: Dictionary = alloc_any
				if str(alloc.get("account_id", "")) == me_id:
					_player["coins"] = int(_player.get("coins", 0)) + int(alloc.get("reward_coins", 0))
			message = "部落订单已交满且贡献人数达标，已结算并发放奖励"
		else:
			message = "进度已满，但贡献人数 %d/%d 未达门槛，奖励暂不发放（进度保留）" % [contributors.size(), min_c]
	else:
		message = "已交付 %s ×%d（进度 %d/%d）" % [str(req.get("name", item_id)), qty, delivered_total, required_total]
	return _ok({"order": _order_view(order), "message": message})

static func get_warehouse() -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	var level := int(_tribe.get("level", 1))
	var capacity := int(_benefits_for_level(level).get("warehouse_slots", 0))
	var used := _items_total(_warehouse_items)
	return _ok({
		"tribe_id": str(_tribe.get("id", "")),
		"tribe_level": level,
		"unlock_tribe_level": WAREHOUSE_UNLOCK_LEVEL,
		"unlocked": capacity > 0,
		"capacity": capacity,
		"used": used,
		"items": _items_view(_warehouse_items),
		"my_inventory": _items_view(_my_inventory),
		"forbidden_items": FORBIDDEN_WAREHOUSE_ITEMS.duplicate(),
		"log_retention_seconds": WAREHOUSE_LOG_RETENTION_SECONDS,
	})

static func deposit_warehouse(item_id: String, qty: int) -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	var capacity := int(_benefits_for_level(int(_tribe.get("level", 1))).get("warehouse_slots", 0))
	if capacity <= 0:
		return _err(Stage2Codes.WAREHOUSE_LOCKED)
	if qty <= 0:
		return _err(Stage2Codes.WAREHOUSE_QTY_INVALID)
	if _is_forbidden_warehouse_item(item_id):
		return _err(Stage2Codes.WAREHOUSE_FORBIDDEN_ITEM)
	var mine := _find_item(_my_inventory, item_id)
	if mine.is_empty() or int(mine.get("qty", 0)) < qty:
		return _err(Stage2Codes.ITEM_NOT_ENOUGH, "背包中该物品不足")
	var used := _items_total(_warehouse_items)
	if used + qty > capacity:
		return _err(Stage2Codes.WAREHOUSE_FULL, "", {
			"capacity": capacity,
			"used": used,
			"remaining": maxi(0, capacity - used),
		})
	var item_name := str(mine.get("name", item_id))
	_change_inventory(_my_inventory, item_id, item_name, -qty, true)
	_change_inventory(_warehouse_items, item_id, item_name, qty, true)
	var item_total := _inventory_qty(_warehouse_items, item_id)
	var now := _now_ms()
	_append_log("deposit", item_id, item_name, qty, item_total, now)
	return _ok({
		"action": "deposit",
		"item_id": item_id,
		"name": item_name,
		"qty": qty,
		"warehouse_used": _items_total(_warehouse_items),
		"warehouse_capacity": capacity,
		"warehouse_item_qty": item_total,
		"my_item_qty": _inventory_qty(_my_inventory, item_id),
	})

static func withdraw_warehouse(item_id: String, qty: int) -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	var capacity := int(_benefits_for_level(int(_tribe.get("level", 1))).get("warehouse_slots", 0))
	if capacity <= 0:
		return _err(Stage2Codes.WAREHOUSE_LOCKED)
	if qty <= 0:
		return _err(Stage2Codes.WAREHOUSE_QTY_INVALID)
	var stored := _find_item(_warehouse_items, item_id)
	if stored.is_empty() or int(stored.get("qty", 0)) < qty:
		return _err(Stage2Codes.WAREHOUSE_ITEM_SHORT)
	var item_name := str(stored.get("name", item_id))
	_change_inventory(_warehouse_items, item_id, item_name, -qty, true)
	_change_inventory(_my_inventory, item_id, item_name, qty, true)
	var item_total := _inventory_qty(_warehouse_items, item_id)
	var now := _now_ms()
	_append_log("withdraw", item_id, item_name, qty, item_total, now)
	return _ok({
		"action": "withdraw",
		"item_id": item_id,
		"name": item_name,
		"qty": qty,
		"warehouse_used": _items_total(_warehouse_items),
		"warehouse_capacity": capacity,
		"warehouse_item_qty": item_total,
		"my_item_qty": _inventory_qty(_my_inventory, item_id),
	})

static func get_warehouse_logs(limit: int = 50) -> Dictionary:
	_ensure_ready()
	_ensure_daily_reset()
	if not _in_tribe:
		return _err(Stage2Codes.NOT_IN_TRIBE)
	var now := _now_ms()
	var cutoff := now - WAREHOUSE_LOG_RETENTION_SECONDS * 1000
	var out: Array = []
	var max_items := clampi(limit, 1, 100)
	for log_any in _warehouse_logs:
		var entry: Dictionary = log_any
		if int(entry.get("created_at", 0)) < cutoff:
			continue
		out.append(entry.duplicate(true))
		if out.size() >= max_items:
			break
	return _ok({"items": out, "next_before_id": ""})

# ---------------------------------------------------------------- 场景切换（预览/自测）

static func reset() -> void:
	_ready = false
	_ensure_ready()

static func set_scenario(scenario_name: String) -> void:
	_ready = false
	_ensure_ready()
	if scenario_name == "none":
		_in_tribe = false
		_cooldown = {"active": false, "scope": "", "expires_at": 0}
	elif scenario_name == "joined":
		pass
	# 其它未知场景保持默认已加入

static func day_index_now() -> int:
	return _day_index(_now_ms())

# ---------------------------------------------------------------- 初始化与派生

static func _ensure_ready() -> void:
	if _ready:
		return
	_reset_state()

static func _reset_state() -> void:
	var now := _now_ms()
	_player = {"id": "acc_me", "name": "老白", "level": 6, "coins": 5200, "exp": 620}
	_in_tribe = true
	_cooldown = {"active": false, "scope": "", "expires_at": 0}
	_tribe = _make_tribe("tribe_1001", "麦田守望", "麦田互助", 3, 1450, 5, "leader", now - 6 * 86400000)
	_members = _make_default_members(now)
	_sync_tribe_counts()
	_targets = _build_targets(now)
	_orders = _make_default_orders(now)
	_my_inventory = _default_inventory()
	_warehouse_items = _default_warehouse_items()
	_warehouse_logs = _default_warehouse_logs(now)
	_next_log_id = 1005
	_joinable = _default_joinable()
	_reset_daily_for_level(int(_tribe.get("level", 1)))
	# 示例初始余额：帮收 2/5、帮浇 1/4、守夜 0/1、互助 XP 18/30
	_daily["harvest"]["used"] = 2
	_daily["water"]["used"] = 1
	_daily["xp"]["used"] = 18
	_day_key = _day_index(now)
	_ready = true

static func _default_joinable() -> Array:
	return [
		{"id": "tribe_2001", "name": "晨露合作社", "tag": "晨露合作", "level": 2, "member_count": 4, "max_members": MAX_MEMBERS, "leader_name": "阿禾", "join_min_level": JOIN_MIN_LEVEL},
		{"id": "tribe_2002", "name": "南瓜同好会", "tag": "南瓜同好", "level": 1, "member_count": 2, "max_members": MAX_MEMBERS, "leader_name": "小穗", "join_min_level": JOIN_MIN_LEVEL},
		{"id": "tribe_2003", "name": "麦浪联盟", "tag": "麦浪联盟", "level": 4, "member_count": 7, "max_members": MAX_MEMBERS, "leader_name": "大麦", "join_min_level": JOIN_MIN_LEVEL},
		{"id": "tribe_2004", "name": "满仓农场", "tag": "满仓农场", "level": 3, "member_count": 10, "max_members": MAX_MEMBERS, "leader_name": "谷子", "join_min_level": JOIN_MIN_LEVEL},
	]

static func _default_inventory() -> Array:
	return [
		{"item_id": "wheat", "name": "小麦", "qty": 80},
		{"item_id": "corn", "name": "玉米", "qty": 35},
		{"item_id": "carrot", "name": "胡萝卜", "qty": 20},
		{"item_id": "pumpkin", "name": "南瓜", "qty": 12},
	]

static func _default_warehouse_items() -> Array:
	return [
		{"item_id": "wheat", "name": "小麦", "qty": 25},
		{"item_id": "corn", "name": "玉米", "qty": 8},
		{"item_id": "carrot", "name": "胡萝卜", "qty": 2},
	]

static func _default_warehouse_logs(now: int) -> Array:
	return [
		{"id": "wlog_1004", "action": "deposit", "account_id": "acc_ahe", "member_name": "阿禾", "item_id": "wheat", "item_name": "小麦", "qty": 15, "balance_after": 25, "created_at": now - 3600 * 1000},
		{"id": "wlog_1003", "action": "withdraw", "account_id": "acc_xiaosui", "member_name": "小穗", "item_id": "corn", "item_name": "玉米", "qty": 2, "balance_after": 8, "created_at": now - 5 * 3600 * 1000},
		{"id": "wlog_1002", "action": "deposit", "account_id": "acc_damai", "member_name": "大麦", "item_id": "carrot", "item_name": "胡萝卜", "qty": 2, "balance_after": 2, "created_at": now - 26 * 3600 * 1000},
		{"id": "wlog_1001", "action": "deposit", "account_id": "acc_me", "member_name": "老白", "item_id": "wheat", "item_name": "小麦", "qty": 10, "balance_after": 10, "created_at": now - 50 * 3600 * 1000},
	]

static func _make_default_members(now: int) -> Array:
	return [
		{"account_id": "acc_me", "name": "老白", "level": 6, "role": "leader", "online": true, "joined_at": now - 6 * 86400000, "is_me": true},
		{"account_id": "acc_ahe", "name": "阿禾", "level": 4, "role": "member", "online": true, "joined_at": now - 5 * 86400000, "is_me": false},
		{"account_id": "acc_xiaosui", "name": "小穗", "level": 3, "role": "member", "online": true, "joined_at": now - 4 * 86400000, "is_me": false},
		{"account_id": "acc_damai", "name": "大麦", "level": 4, "role": "member", "online": false, "joined_at": now - 3 * 86400000, "is_me": false},
		{"account_id": "acc_doudou", "name": "豆豆", "level": 2, "role": "member", "online": false, "joined_at": now - 2 * 86400000, "is_me": false},
	]

static func _member_view_from_player(now: int) -> Dictionary:
	return {
		"account_id": str(_player.get("id", "acc_me")),
		"name": str(_player.get("name", "老白")),
		"level": int(_player.get("level", 1)),
		"role": "leader",
		"online": true,
		"joined_at": now,
		"is_me": true,
	}

static func _make_joined_members(leader_name: String, count: int, now: int) -> Array:
	var result: Array = []
	var leader_id := "acc_leader_" + leader_name
	result.append({
		"account_id": leader_id,
		"name": leader_name,
		"level": 5,
		"role": "leader",
		"online": true,
		"joined_at": now - 8 * 86400000,
		"is_me": false,
	})
	var pool := ["阿禾", "小穗", "大麦", "豆豆", "谷子", "麦芽"]
	var idx := 0
	while result.size() < maxi(count - 1, 1):
		var pool_name := str(pool[idx % pool.size()])
		result.append({
			"account_id": "acc_join_%d" % idx,
			"name": pool_name,
			"level": 3 + idx % 3,
			"role": "member",
			"online": idx < 2,
			"joined_at": now - (idx + 1) * 86400000,
			"is_me": false,
		})
		idx += 1
	result.append({
		"account_id": str(_player.get("id", "acc_me")),
		"name": str(_player.get("name", "老白")),
		"level": int(_player.get("level", 1)),
		"role": "member",
		"online": true,
		"joined_at": now,
		"is_me": true,
	})
	return result

static func _build_targets(now: int) -> Array:
	var templates := [
		[
			{"plot_index": 4, "crop_id": "wheat", "crop_name": "小麦", "state": "ripe", "remain_seconds": 0, "yield_total": 20, "harvested_today": false, "watered_today": false},
			{"plot_index": 5, "crop_id": "corn", "crop_name": "玉米", "state": "growing", "remain_seconds": 260, "yield_total": 16, "harvested_today": false, "watered_today": false},
		],
		[
			{"plot_index": 1, "crop_id": "carrot", "crop_name": "胡萝卜", "state": "ripe", "remain_seconds": 0, "yield_total": 12, "harvested_today": false, "watered_today": false},
			{"plot_index": 2, "crop_id": "pumpkin", "crop_name": "南瓜", "state": "growing", "remain_seconds": 520, "yield_total": 10, "harvested_today": false, "watered_today": true},
		],
		[
			{"plot_index": 7, "crop_id": "wheat", "crop_name": "小麦", "state": "ripe", "remain_seconds": 0, "yield_total": 18, "harvested_today": false, "watered_today": false},
			{"plot_index": 8, "crop_id": "carrot", "crop_name": "胡萝卜", "state": "growing", "remain_seconds": 410, "yield_total": 14, "harvested_today": false, "watered_today": false},
		],
		[
			{"plot_index": 10, "crop_id": "corn", "crop_name": "玉米", "state": "ripe", "remain_seconds": 0, "yield_total": 22, "harvested_today": false, "watered_today": false},
		],
	]
	var targets: Array = []
	var idx := 0
	for member_any in _members:
		var member: Dictionary = member_any
		if bool(member.get("is_me", false)) or str(member.get("account_id", "")) == str(_player.get("id", "")):
			continue
		var template: Array = templates[idx % templates.size()]
		var plots: Array = []
		for plot_any in template:
			var src: Dictionary = plot_any
			var plot: Dictionary = src.duplicate(true)
			var remaining := int(plot.get("remain_seconds", 0))
			if str(plot.get("state", "")) == "growing":
				plot["ripe_at"] = now + remaining * 1000
			else:
				plot["ripe_at"] = 0
			plots.append(plot)
		var guard := {"active": false, "expires_at": 0}
		if idx == 1:
			guard = {"active": true, "expires_at": now + 5400 * 1000}
		targets.append({
			"account_id": str(member.get("account_id", "")),
			"name": str(member.get("name", "成员")),
			"level": int(member.get("level", 1)),
			"guard": guard,
			"plots": plots,
		})
		idx += 1
	return targets

static func _make_default_orders(now: int) -> Array:
	var settled_contributors: Array = [
		{"account_id": "acc_ahe", "name": "阿禾", "delivered_qty": 8},
		{"account_id": "acc_xiaosui", "name": "小穗", "delivered_qty": 8},
		{"account_id": "acc_damai", "name": "大麦", "delivered_qty": 8},
		{"account_id": "acc_doudou", "name": "豆豆", "delivered_qty": 8},
		{"account_id": "acc_me", "name": "老白", "delivered_qty": 48},
	]
	var settled_preview := {"total_coins": 880, "total_xp": 132, "tp_on_settlement": TRIBE_ORDER_TP}
	return [
		{
			"id": "tord_%d_01" % _week_no(now),
			"week_no": _week_no(now),
			"status": "open",
			"requirements": [{"item_id": "wheat", "name": "小麦", "qty": 120, "delivered": 70}],
			"reward_preview": {"total_coins": 660, "total_xp": 110, "tp_on_settlement": TRIBE_ORDER_TP},
			"min_contributors": TRIBE_ORDER_MIN_CONTRIBUTORS,
			"contributors": [
				{"account_id": "acc_ahe", "name": "阿禾", "delivered_qty": 40},
				{"account_id": "acc_me", "name": "老白", "delivered_qty": 30},
			],
			"settled_at": 0,
			"allocations": [],
		},
		{
			"id": "tord_%d_02" % _week_no(now),
			"week_no": _week_no(now),
			"status": "open",
			"requirements": [{"item_id": "corn", "name": "玉米", "qty": 60, "delivered": 0}],
			"reward_preview": {"total_coins": 440, "total_xp": 66, "tp_on_settlement": TRIBE_ORDER_TP},
			"min_contributors": TRIBE_ORDER_MIN_CONTRIBUTORS,
			"contributors": [],
			"settled_at": 0,
			"allocations": [],
		},
		{
			"id": "tord_%d_03" % _week_no(now),
			"week_no": _week_no(now),
			"status": "settled",
			"requirements": [{"item_id": "carrot", "name": "胡萝卜", "qty": 80, "delivered": 80}],
			"reward_preview": settled_preview.duplicate(true),
			"min_contributors": TRIBE_ORDER_MIN_CONTRIBUTORS,
			"contributors": settled_contributors.duplicate(true),
			"settled_at": now - 2 * 86400000,
			"allocations": _make_allocations(880, 132, settled_contributors),
		},
	]

static func _make_fresh_orders(now: int) -> Array:
	var week := _week_no(now)
	var recipes := [
		{"id": "tord_%d_01" % week, "item_id": "wheat", "name": "小麦", "qty": 120, "coins": 660, "xp": 110},
		{"id": "tord_%d_02" % week, "item_id": "corn", "name": "玉米", "qty": 60, "coins": 440, "xp": 66},
		{"id": "tord_%d_03" % week, "item_id": "carrot", "name": "胡萝卜", "qty": 80, "coins": 880, "xp": 132},
	]
	var out: Array = []
	for recipe_any in recipes:
		var recipe: Dictionary = recipe_any
		out.append({
			"id": str(recipe.get("id", "")),
			"week_no": week,
			"status": "open",
			"requirements": [{
				"item_id": str(recipe.get("item_id", "")),
				"name": str(recipe.get("name", "")),
				"qty": int(recipe.get("qty", 0)),
				"delivered": 0,
			}],
			"reward_preview": {
				"total_coins": int(recipe.get("coins", 0)),
				"total_xp": int(recipe.get("xp", 0)),
				"tp_on_settlement": TRIBE_ORDER_TP,
			},
			"min_contributors": TRIBE_ORDER_MIN_CONTRIBUTORS,
			"contributors": [],
			"settled_at": 0,
			"allocations": [],
		})
	return out

static func _make_allocations(total_coins: int, total_xp: int, contributors: Array) -> Array:
	var sum := 0
	for contributor_any in contributors:
		var contributor: Dictionary = contributor_any
		sum += int(contributor.get("delivered_qty", 0))
	var allocations: Array = []
	for contributor_any in contributors:
		var contributor: Dictionary = contributor_any
		var delivered := int(contributor.get("delivered_qty", 0))
		var ratio := float(delivered) / float(sum) if sum > 0 else 0.0
		allocations.append({
			"account_id": str(contributor.get("account_id", "")),
			"name": str(contributor.get("name", "成员")),
			"delivered_qty": delivered,
			"ratio": ratio,
			"reward_coins": int(floor(float(total_coins) * ratio)),
			"reward_xp": int(floor(float(total_xp) * ratio)),
		})
	return allocations

# ---------------------------------------------------------------- 视图转换与校验

static func _tribe_view() -> Dictionary:
	var view := _tribe.duplicate(true)
	view["benefits"] = _benefits_for_level(int(view.get("level", 1))).duplicate(true)
	var next_benefits := _next_benefits_for_level(int(view.get("level", 1)))
	view["next_benefits"] = next_benefits.duplicate(true) if not next_benefits.is_empty() else null
	view["next_level_points"] = int(next_benefits.get("required_points", 0)) if not next_benefits.is_empty() else null
	return view

static func _player_view() -> Dictionary:
	return {
		"id": str(_player.get("id", "")),
		"name": str(_player.get("name", "")),
		"level": int(_player.get("level", 1)),
		"coins": int(_player.get("coins", 0)),
		"exp": int(_player.get("exp", 0)),
	}

static func _eligibility() -> Dictionary:
	var create_blockers: Array = []
	if int(_player.get("level", 1)) < CREATE_MIN_LEVEL:
		create_blockers.append("level")
	if int(_player.get("coins", 0)) < CREATE_COST_COINS:
		create_blockers.append("coins")
	if bool(_cooldown.get("active", false)):
		create_blockers.append("cooldown")
	var join_blockers: Array = []
	if int(_player.get("level", 1)) < JOIN_MIN_LEVEL:
		join_blockers.append("level")
	if bool(_cooldown.get("active", false)):
		join_blockers.append("cooldown")
	return {
		"create_ok": create_blockers.is_empty(),
		"create_blockers": create_blockers,
		"join_ok": join_blockers.is_empty(),
		"join_blockers": join_blockers,
		"create_min_level": CREATE_MIN_LEVEL,
		"create_cost_coins": CREATE_COST_COINS,
		"join_min_level": JOIN_MIN_LEVEL,
		"join_cost_coins": JOIN_COST_COINS,
	}

static func _cooldown_view() -> Dictionary:
	_refresh_cooldown()
	var active := bool(_cooldown.get("active", false))
	var expires_at := int(_cooldown.get("expires_at", 0))
	var remaining := 0
	if active:
		remaining = maxi(0, int(ceil((expires_at - _now_ms()) / 1000.0)))
	return {
		"active": active,
		"scope": str(_cooldown.get("scope", "")),
		"expires_at": expires_at,
		"remaining_seconds": remaining,
	}

static func _refresh_cooldown() -> void:
	if not bool(_cooldown.get("active", false)):
		return
	if int(_cooldown.get("expires_at", 0)) <= _now_ms():
		_cooldown = {"active": false, "scope": "", "expires_at": 0}

static func _set_cooldown(scope: String, seconds: int) -> void:
	_cooldown = {
		"active": true,
		"scope": scope,
		"expires_at": _now_ms() + seconds * 1000,
	}

static func _aid_view(target: Dictionary, now: int) -> Dictionary:
	var view := target.duplicate(true)
	var guard: Dictionary = view.get("guard", {})
	var guard_active := bool(guard.get("active", false)) and int(guard.get("expires_at", 0)) > now
	guard["active"] = guard_active
	guard["remaining_seconds"] = maxi(0, int(ceil((int(guard.get("expires_at", 0)) - now) / 1000.0))) if guard_active else 0
	guard["duration_seconds"] = GUARD_DURATION_SECONDS
	guard["stolen_loss_reduction"] = 0.50
	view["guard"] = guard
	for plot_any in view.get("plots", []):
		var plot: Dictionary = plot_any
		if str(plot.get("state", "")) == "growing":
			plot["remain_seconds"] = maxi(0, int(ceil((int(plot.get("ripe_at", 0)) - now) / 1000.0)))
		else:
			plot["remain_seconds"] = 0
	return view

static func _order_view(order: Dictionary) -> Dictionary:
	var view := order.duplicate(true)
	var required_total := 0
	var delivered_total := 0
	for req_any in view.get("requirements", []):
		var req: Dictionary = req_any
		var qty := int(req.get("qty", 0))
		var delivered := int(req.get("delivered", 0))
		required_total += qty
		delivered_total += delivered
		req["remaining"] = maxi(0, qty - delivered)
	var percent := 0
	if required_total > 0:
		percent = clampi(int(round(100.0 * float(delivered_total) / float(required_total))), 0, 100)
	view["progress"] = {
		"delivered_qty": delivered_total,
		"required_qty": required_total,
		"percent": percent,
		"complete": delivered_total >= required_total,
	}
	var contributors: Array = view.get("contributors", [])
	var contrib_sum := 0
	for contributor_any in contributors:
		var contributor: Dictionary = contributor_any
		contrib_sum += int(contributor.get("delivered_qty", 0))
	for contributor_any in contributors:
		var contributor: Dictionary = contributor_any
		var delivered := int(contributor.get("delivered_qty", 0))
		contributor["ratio"] = float(delivered) / float(contrib_sum) if contrib_sum > 0 else 0.0
	view["contributors"] = contributors
	view["contributor_count"] = contributors.size()
	var min_c := int(view.get("min_contributors", TRIBE_ORDER_MIN_CONTRIBUTORS))
	var status := str(view.get("status", "open"))
	var me_id := str(_player.get("id", ""))
	var me := {"account_id": me_id, "contributed": false, "delivered_qty": 0, "share": 0.0}
	for contributor_any in contributors:
		var contributor: Dictionary = contributor_any
		if str(contributor.get("account_id", "")) == me_id:
			me["contributed"] = true
			me["delivered_qty"] = int(contributor.get("delivered_qty", 0))
			me["share"] = float(contributor.get("ratio", 0.0))
			break
	view["me"] = me
	view["can_deliver"] = status == "open" and delivered_total < required_total
	var block_reason := ""
	if status == "open" and delivered_total >= required_total and contributors.size() < min_c:
		block_reason = "min_contributors"
	view["settlement_block_reason"] = block_reason
	return view

static func _benefits_for_level(level: int) -> Dictionary:
	var row := _level_row(level)
	return {
		"level": level,
		"required_points": int(row.get("contribution_points", 0)),
		"harvest_aid_per_day": int(row.get("harvest_aid_per_day", 0)),
		"water_aid_per_day": int(row.get("water_aid_per_day", 0)),
		"guard_aid_per_day": int(row.get("guard_aid_per_day", 0)),
		"warehouse_slots": int(row.get("warehouse_slots", 0)),
		"tribe_orders_per_week": int(row.get("tribe_orders_per_week", 3)),
	}

static func _next_benefits_for_level(level: int) -> Dictionary:
	if level >= LEVEL_TABLE.size():
		return {}
	return _benefits_for_level(level + 1)

static func _level_row(level: int) -> Dictionary:
	for row_any in LEVEL_TABLE:
		var row: Dictionary = row_any
		if int(row.get("level", 0)) == level:
			return row
	return LEVEL_TABLE[0]

static func _make_tribe(id: String, name: String, tag: String, level: int, points: int, member_count: int, my_role: String, created_at: int) -> Dictionary:
	var next_benefits := _next_benefits_for_level(level)
	return {
		"id": id,
		"name": name,
		"tag": tag,
		"level": level,
		"contribution_points": points,
		"next_level_points": int(next_benefits.get("required_points", 0)) if not next_benefits.is_empty() else null,
		"member_count": member_count,
		"max_members": MAX_MEMBERS,
		"min_members_to_activate": MIN_MEMBERS_ACTIVE,
		"active": member_count >= MIN_MEMBERS_ACTIVE,
		"my_role": my_role,
		"created_at": created_at,
		"benefits": _benefits_for_level(level),
		"next_benefits": next_benefits if not next_benefits.is_empty() else null,
	}

static func _sync_tribe_counts() -> void:
	_tribe["member_count"] = _members.size()
	_tribe["active"] = _members.size() >= MIN_MEMBERS_ACTIVE

static func _sync_daily_limits() -> void:
	if not _daily.has("harvest"):
		_reset_daily_for_level(int(_tribe.get("level", 1)))
		return
	var b := _benefits_for_level(int(_tribe.get("level", 1)))
	_daily["harvest"]["limit"] = int(b.get("harvest_aid_per_day", 0))
	_daily["water"]["limit"] = int(b.get("water_aid_per_day", 0))
	_daily["guard"]["limit"] = int(b.get("guard_aid_per_day", 0))
	_daily["xp"]["cap"] = AID_DAILY_XP_CAP

static func _reset_daily_for_level(level: int) -> void:
	var b := _benefits_for_level(level)
	_daily = {
		"harvest": {"used": 0, "limit": int(b.get("harvest_aid_per_day", 0))},
		"water": {"used": 0, "limit": int(b.get("water_aid_per_day", 0))},
		"guard": {"used": 0, "limit": int(b.get("guard_aid_per_day", 0))},
		"xp": {"used": 0, "cap": AID_DAILY_XP_CAP},
	}

static func _ensure_daily_reset() -> void:
	if not _ready:
		return
	var key := _day_index(_now_ms())
	if key == _day_key:
		return
	_day_key = key
	_daily = {
		"harvest": {"used": 0, "limit": int(_benefits_for_level(int(_tribe.get("level", 1))).get("harvest_aid_per_day", 0))},
		"water": {"used": 0, "limit": int(_benefits_for_level(int(_tribe.get("level", 1))).get("water_aid_per_day", 0))},
		"guard": {"used": 0, "limit": int(_benefits_for_level(int(_tribe.get("level", 1))).get("guard_aid_per_day", 0))},
		"xp": {"used": 0, "cap": AID_DAILY_XP_CAP},
	}
	for target_any in _targets:
		var target: Dictionary = target_any
		for plot_any in target.get("plots", []):
			var plot: Dictionary = plot_any
			plot["harvested_today"] = false
			plot["watered_today"] = false

static func _add_tp(points: int) -> void:
	_tribe["contribution_points"] = int(_tribe.get("contribution_points", 0)) + points
	var new_level := _level_for_points(int(_tribe["contribution_points"]))
	if new_level != int(_tribe.get("level", 1)):
		_tribe["level"] = new_level
		_tribe["benefits"] = _benefits_for_level(new_level)
		var next_benefits := _next_benefits_for_level(new_level)
		_tribe["next_benefits"] = next_benefits if not next_benefits.is_empty() else null
		_tribe["next_level_points"] = int(next_benefits.get("required_points", 0)) if not next_benefits.is_empty() else null
		_sync_daily_limits()

static func _level_for_points(points: int) -> int:
	var level := 1
	for row_any in LEVEL_TABLE:
		var row: Dictionary = row_any
		if points >= int(row.get("contribution_points", 0)):
			level = int(row.get("level", 1))
	return level

static func _grant_xp(amount: int) -> int:
	var cap := int(_daily.get("xp", {}).get("cap", AID_DAILY_XP_CAP))
	var used := int(_daily.get("xp", {}).get("used", 0))
	var granted := clampi(amount, 0, maxi(cap - used, 0))
	_daily["xp"]["used"] = used + granted
	return granted

static func _find_target(account_id: String) -> Dictionary:
	for target_any in _targets:
		var target: Dictionary = target_any
		if str(target.get("account_id", "")) == account_id:
			return target
	return {}

static func _find_plot(target: Dictionary, plot_index: int) -> Dictionary:
	for plot_any in target.get("plots", []):
		var plot: Dictionary = plot_any
		if int(plot.get("plot_index", -1)) == plot_index:
			return plot
	return {}

static func _add_inventory(item_id: String, item_name: String, qty: int) -> void:
	if qty <= 0:
		return
	_change_inventory(_my_inventory, item_id, item_name, qty, true)

static func _change_inventory(list: Array, item_id: String, item_name: String, delta: int, create_if_missing: bool) -> void:
	for item_any in list:
		var item: Dictionary = item_any
		if str(item.get("item_id", "")) == item_id:
			item["qty"] = maxi(0, int(item.get("qty", 0)) + delta)
			return
	if create_if_missing and delta > 0:
		list.append({"item_id": item_id, "name": item_name, "qty": delta})

static func _find_item(list: Array, item_id: String) -> Dictionary:
	for item_any in list:
		var item: Dictionary = item_any
		if str(item.get("item_id", "")) == item_id:
			return item
	return {}

static func _inventory_qty(list: Array, item_id: String) -> int:
	var item := _find_item(list, item_id)
	return int(item.get("qty", 0)) if not item.is_empty() else 0

static func _items_total(list: Array) -> int:
	var total := 0
	for item_any in list:
		var item: Dictionary = item_any
		total += maxi(0, int(item.get("qty", 0)))
	return total

static func _items_view(list: Array) -> Array:
	var out: Array = []
	for item_any in list:
		var item: Dictionary = item_any
		if int(item.get("qty", 0)) <= 0:
			continue
		out.append({
			"item_id": str(item.get("item_id", "")),
			"name": str(item.get("name", item.get("item_id", ""))),
			"qty": int(item.get("qty", 0)),
		})
	return out

static func _is_forbidden_warehouse_item(item_id: String) -> bool:
	for forbidden_any in FORBIDDEN_WAREHOUSE_ITEMS:
		if item_id == str(forbidden_any) or item_id.begins_with(str(forbidden_any)):
			return true
	return false

static func _append_log(action: String, item_id: String, item_name: String, qty: int, balance_after: int, now: int) -> void:
	var entry := {
		"id": "wlog_%d" % _next_log_id,
		"action": action,
		"account_id": str(_player.get("id", "")),
		"member_name": str(_player.get("name", "")),
		"item_id": item_id,
		"item_name": item_name,
		"qty": qty,
		"balance_after": balance_after,
		"created_at": now,
	}
	_next_log_id += 1
	_warehouse_logs.push_front(entry)

# ---------------------------------------------------------------- 时间与信封

static func _ok(data: Dictionary) -> Dictionary:
	return {"ok": true, "code": Stage2Codes.OK, "msg": "", "data": data, "server_time": _now_ms()}

static func _err(code: int, msg: String = "", extra: Dictionary = {}) -> Dictionary:
	return {
		"ok": false,
		"code": code,
		"msg": Stage2Codes.text(code, msg),
		"data": extra.duplicate(true),
		"server_time": _now_ms(),
	}

static func _now_ms() -> int:
	return int(Time.get_unix_time_from_system() * 1000.0)

static func _day_index(ms: int) -> int:
	# 每日 04:00（UTC+8）切换
	var local_seconds := float(ms) / 1000.0 + 8.0 * 3600.0 - 4.0 * 3600.0
	return int(floor(local_seconds / 86400.0))

static func _week_no(ms: int) -> int:
	# ISO 周序号（按 UTC+8 本地日期），用于展示「第 N 周」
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

static func _next_monday_4am_ms(now: int) -> int:
	# 以 UTC+8 计算下一个周一 04:00
	var local: float = float(now) / 1000.0 + 8.0 * 3600.0
	var day_start: float = floorf(local / 86400.0) * 86400.0
	var day_of_week: int = int(floorf(local / 86400.0)) % 7
	var monday_offset: int = (day_of_week + 3) % 7  # 1970-01-01 是周四，映射到周一=0
	var days_until_monday: int = (7 - monday_offset) % 7
	var candidate: float = day_start + float(days_until_monday) * 86400.0 + 4.0 * 3600.0
	if candidate <= local:
		candidate += 7.0 * 86400.0
	return int((candidate - 8.0 * 3600.0) * 1000.0)
