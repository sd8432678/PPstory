class_name Protocol
extends RefCounted
## 协议适配层（按服务端 docs/api.md v1）
##
## 职责：把服务端 JSON 归一化成客户端视图模型，所有字段名/取值映射只出现在本文件。
## 服务端字段调整时只改这里，场景与 UI 不感知。
##
## 已按 v1 约定的部分：路径前缀 /api/v1、信封 {code,msg,data,server_time}、
## 地块按 index、state 取 empty/growing/ripe、player 字段 nickname/coins/level、
## 锁定地块字段 required_level / unlock_cost（真实服务端 0.3.0 实测一致）。
## 旧名 unlock_level / unlock_coins 保留为 fallback，兼容早期 mock 数据。

## 0.6.0 起农田为正矩形：6 列 × 4 行，index 0..5 为第一行（展示为地块 #1–#6）
const FARM_WIDTH := 6
const FARM_HEIGHT := 4
const PLOT_COUNT := FARM_WIDTH * FARM_HEIGHT

## 服务端错误码 -> 客户端提示（docs/api.md 错误码表）
const ERROR_TEXT := {
	1001: "请求参数有误",
	1002: "登录状态已失效，请重新登录",
	1003: "无权限：等级不足或地块未解锁",
	1004: "账号 / 地块 / 订单不存在",
	1005: "当前状态不允许该操作",
	1006: "物品不足（种子/产物）",
	1007: "操作太频繁，请稍后再试",
	1008: "金币不足",
	1500: "服务端错误，请稍后重试",
	# ASSUMED：以下三个码不在 docs/api.md v1 与真实服务端源码中（已核对 0.3.0），
	# 先做防御性映射避免 UI 出现裸码；语义待服务端确认。
	2018: "解锁条件未满足，请检查等级与金币",
	2019: "解锁失败，请刷新农场后重试",
	3002: "地块解锁状态异常，请稍后重试",
}

## 资源数值千分位（typography.md §5）：12480 -> "12,480"
static func group_digits(value: int) -> String:
	var text := str(absi(value))
	var out := ""
	var count := 0
	for i in range(text.length() - 1, -1, -1):
		out = text[i] + out
		count += 1
		if count % 3 == 0 and i > 0:
			out = "," + out
	return ("-" if value < 0 else "") + out

static func error_text(code: int, fallback: String = "") -> String:
	if fallback != "":
		return fallback
	return str(ERROR_TEXT.get(code, "请求失败（code %d）" % code))

## 解析 HTTP 响应包体为信封结构
static func envelope(body_text: String) -> Dictionary:
	var json := JSON.new()
	if json.parse(body_text) != OK or typeof(json.data) != TYPE_DICTIONARY:
		return {"ok": false, "code": -1, "msg": "响应格式异常", "data": {}, "server_time": 0}
	var response: Dictionary = json.data
	var code := int(response.get("code", 0))
	var data_any: Variant = response.get("data", {})
	return {
		"ok": code == 0,
		"code": code,
		"msg": str(response.get("msg", "")),
		"data": data_any if typeof(data_any) == TYPE_DICTIONARY else {},
		"server_time": int(response.get("server_time", 0)),
	}

static func player(data: Dictionary) -> Dictionary:
	var raw: Dictionary = data.get("player", {}) if typeof(data.get("player", {})) == TYPE_DICTIONARY else {}
	var name := str(raw.get("nickname", raw.get("name", "农夫")))
	if name == "":
		name = "农夫"
	return {
		"id": str(raw.get("id", "")),
		"name": name,
		"level": int(raw.get("level", 1)),
		"coins": int(raw.get("coins", 0)),
		"exp": int(raw.get("exp", 0)),
		"plot_count": int(raw.get("plot_count", 0)),
	}

## 单个地块：index -> x/y 由客户端按 4 列换算
static func plot(raw: Dictionary) -> Dictionary:
	var index := int(raw.get("index", 0))
	return {
		"index": index,
		"x": index % FARM_WIDTH,
		"y": index / FARM_WIDTH,
		"unlocked": bool(raw.get("unlocked", true)),
		# 服务端邻家农场不回 unlocked 字段，需按 plot_count 推断，不能默认全开
		"unlocked_explicit": raw.has("unlocked"),
		"state": str(raw.get("state", "empty")),
		"crop_id": str(raw.get("crop_id", "")),
		"crop_name": str(raw.get("crop_name", "")),
		"planted_at": int(raw.get("planted_at", 0)),
		"ripe_at": int(raw.get("ripe_at", 0)),
		"remain_seconds": int(raw.get("remain_seconds", 0)),
		"stealable": bool(raw.get("stealable", false)),
		"already_stolen": bool(raw.get("already_stolen", false)),
		"yield_total": int(raw.get("yield_total", 0)),
		"stolen_qty": int(raw.get("stolen_qty", 0)),
		"remaining_yield": int(raw.get("remaining_yield", 0)),
		"steal_count": int(raw.get("steal_count", 0)),
		# 真实服务端字段：required_level / unlock_cost（旧名仅作 fallback）
		"required_level": int(raw.get("required_level", raw.get("unlock_level", 1))),
		"unlock_cost": int(raw.get("unlock_cost", raw.get("unlock_coins", 0))),
		# 生长事件（stage3a）：服务端下发 event 对象，客户端只展示，不本地推算概率
		"needs_water": bool(raw.get("needs_water", false)),
		"needs_pest": bool(raw.get("needs_pest", false)),
		"event_type": _event_kind(raw),
		"event_expires_at": _event_deadline(raw),
		"event_window_seconds": _event_remaining(raw),
	}

## 事件类型：优先 plot.event.kind，其次 event_type / needs_*；resolved 视为无事件
static func _event_kind(raw: Dictionary) -> String:
	var event_any: Variant = raw.get("event", {})
	if typeof(event_any) == TYPE_DICTIONARY:
		var event: Dictionary = event_any
		if bool(event.get("resolved", false)):
			return ""
		var kind := str(event.get("kind", ""))
		if kind != "":
			return kind
	var event_type_any: Variant = raw.get("event_type", "")
	var kind2 := str(event_type_any) if typeof(event_type_any) == TYPE_STRING else ""
	if kind2 != "":
		return kind2
	if bool(raw.get("needs_water", false)):
		return "water"
	if bool(raw.get("needs_pest", false)):
		return "pest"
	return ""

## 处理窗口截止（毫秒）：deadline_at 兼容秒/毫秒；缺省用 remaining_seconds 推算
static func _event_deadline(raw: Dictionary) -> int:
	var event_any: Variant = raw.get("event", {})
	var box: Dictionary = event_any if typeof(event_any) == TYPE_DICTIONARY else raw
	var deadline := int(box.get("deadline_at", box.get("event_expires_at", box.get("treat_before", 0))))
	if deadline > 0 and deadline < 100000000000:
		deadline *= 1000
	if deadline > 0:
		return deadline
	var remain := int(box.get("remaining_seconds", box.get("event_window_seconds", 0)))
	if remain > 0:
		return Net.server_now_ms() + remain * 1000
	return 0

static func _event_remaining(raw: Dictionary) -> int:
	var event_any: Variant = raw.get("event", {})
	var box: Dictionary = event_any if typeof(event_any) == TYPE_DICTIONARY else raw
	return int(box.get("remaining_seconds", box.get("event_window_seconds", 0)))

## 农场视图：补齐 24 格，避免服务端只回部分地块时客户端缺格
static func farm(data: Dictionary) -> Dictionary:
	var player_view := player(data)
	var plots: Array = []
	plots.resize(PLOT_COUNT)
	for i in PLOT_COUNT:
		plots[i] = {
			"index": i,
			"x": i % FARM_WIDTH,
			"y": i / FARM_WIDTH,
			"unlocked": true,
			"state": "empty",
			"crop_id": "",
			"crop_name": "",
			"planted_at": 0,
			"ripe_at": 0,
			"remain_seconds": 0,
			"stealable": false,
			"already_stolen": false,
			"yield_total": 0,
			"stolen_qty": 0,
			"remaining_yield": 0,
			"steal_count": 0,
			"required_level": 1,
			"unlock_cost": 0,
			"unlocked_explicit": false,
			"needs_water": false,
			"needs_pest": false,
			"event_type": "",
			"event_expires_at": 0,
			"event_window_seconds": 0,
		}
	var raw_plots: Variant = data.get("plots", [])
	if typeof(raw_plots) == TYPE_ARRAY:
		for raw_any in raw_plots:
			if typeof(raw_any) != TYPE_DICTIONARY:
				continue
			var view := plot(raw_any)
			var index: int = view.get("index", -1)
			if index < 0 or index >= plots.size():
				continue
			plots[index] = view
	# 以服务端 plot_count 为准；缺字段时回退为“实际解锁的地块数”
	var plot_count := int(player_view.get("plot_count", 0))
	if plot_count <= 0:
		for plot_view in plots:
			if bool(plot_view.get("unlocked", true)):
				plot_count += 1
	# 未显式给 unlocked 的地块按 plot_count 推断：index < plot_count 才是已开垦
	for i in plots.size():
		var view: Dictionary = plots[i]
		if bool(view.get("unlocked", true)) and not bool(view.get("unlocked_explicit", false)):
			view["unlocked"] = i < plot_count
	player_view["plot_count"] = clampi(plot_count, 0, PLOT_COUNT)
	return {
		"player": player_view,
		"plot_count": player_view["plot_count"],
		"width": FARM_WIDTH,
		"height": int(ceil(PLOT_COUNT / float(FARM_WIDTH))),
		"plots": plots,
		"inventory": data.get("inventory", []),
		"guard": guard(data.get("guard", {})),
		# 串门配额：服务端未上线时缺省 -1 表示「未知」，客户端按上限兜底
		"steal": steal_quota(data.get("steal", data.get("steal_attempts", data))),
		"care": care_quota(data.get("care_quota", {})),
		"server_time": int(data.get("server_time", 0)),
	}

## 阶段 2 C6：守夜 buff（GET /farms/{id} 可选字段，缺省视为无守夜）
static func guard(raw_any: Variant) -> Dictionary:
	var raw: Dictionary = raw_any if typeof(raw_any) == TYPE_DICTIONARY else {}
	return {
		"active": bool(raw.get("active", false)),
		"expires_at": int(raw.get("expires_at", 0)),
		"remaining_seconds": int(raw.get("remaining_seconds", 0)),
		"duration_seconds": int(raw.get("duration_seconds", 7200)),
		"steal_block_chance": float(raw.get("steal_block_chance", 0.5)),
	}

## 串门次数配额：stage3a 用 steal_attempts{remaining_attempts,daily_limit,...}；
## 兼容嵌套 {"steal":{...}} 与农场顶层扁平字段。remaining=-1 表示服务端未下发。
static func steal_quota(raw_any: Variant) -> Dictionary:
	var raw: Dictionary = raw_any if typeof(raw_any) == TYPE_DICTIONARY else {}
	var box: Dictionary = raw
	for key in ["steal_attempts", "steal"]:
		var nested: Variant = raw.get(key, {})
		if typeof(nested) == TYPE_DICTIONARY:
			box = nested
			break
	var remaining := int(box.get("remaining_attempts", box.get("remaining", box.get("remaining_times", -1))))
	var today := int(box.get("today_stolen", box.get("today_count", box.get("steal_today_count", 0))))
	var limit := maxi(int(box.get("per_visit", box.get("limit", box.get("steal_per_visit", 3)))), 1)
	var daily := maxi(int(box.get("daily_limit", box.get("steal_daily_limit", 3))), 1)
	return {
		"remaining": remaining,
		"today_count": today,
		"limit": limit,
		"daily_limit": daily,
	}

## 照顾配额（stage3a）：{used,limit,remaining,resets_at}
static func care_quota(raw_any: Variant) -> Dictionary:
	var raw: Dictionary = raw_any if typeof(raw_any) == TYPE_DICTIONARY else {}
	return {
		"used": int(raw.get("used", 0)),
		"limit": maxi(int(raw.get("limit", 5)), 1),
		"remaining": int(raw.get("remaining", maxi(int(raw.get("limit", 5)) - int(raw.get("used", 0)), 0))),
		"resets_at": int(raw.get("resets_at", 0)),
	}

## 每日目标（策划 0.6.0）：04:00 重置；缺字段时返回空数组，UI 不显示
static func daily_goals(raw_any: Variant) -> Array:
	var raw: Dictionary = raw_any if typeof(raw_any) == TYPE_DICTIONARY else {}
	var defaults := [
		{"key": "harvest", "title": "收获 12 个作物", "target": 12},
		{"key": "order", "title": "完成 2 个订单", "target": 2},
		{"key": "social", "title": "社交 1 次", "target": 1},
	]
	var out: Array = []
	for entry_any in defaults:
		var entry: Dictionary = entry_any
		var key := str(entry["key"])
		var item: Variant = raw.get(key, {})
		if typeof(item) != TYPE_DICTIONARY:
			continue
		var box: Dictionary = item
		out.append({
			"key": key,
			"title": str(box.get("title", entry["title"])),
			"progress": int(box.get("progress", 0)),
			"target": maxi(int(box.get("target", entry["target"])), 1),
			"done": bool(box.get("done", false)),
		})
	return out

## 订单条目（需求 / 奖励物品）：{item_id, name, qty}
static func order_items(raw_any: Variant) -> Array:
	var items: Array = []
	if typeof(raw_any) != TYPE_ARRAY:
		return items
	for item_any in raw_any:
		if typeof(item_any) != TYPE_DICTIONARY:
			continue
		var item: Dictionary = item_any
		items.append({
			"item_id": str(item.get("item_id", "")),
			"name": str(item.get("name", item.get("item_id", ""))),
			"qty": int(item.get("qty", 0)),
		})
	return items

static func order(raw: Dictionary) -> Dictionary:
	var parts := PackedStringArray()
	var requirements := order_items(raw.get("requirements", []))
	for item_any in requirements:
		var item: Dictionary = item_any
		parts.append("%s × %d" % [str(item.get("name", item.get("item_id", "?"))), int(item.get("qty", 0))])
	return {
		"id": str(raw.get("id", "")),
		"requirements": requirements,
		"requirement_text": "、".join(parts) if not parts.is_empty() else "（无需求）",
		"reward_coins": int(raw.get("reward_coins", 0)),
		"reward_items": order_items(raw.get("reward_items", [])),
		"status": str(raw.get("status", "open")),
		"can_complete": bool(raw.get("can_complete", false)),
		# 0.4.7 订单 TTL：expires_at 毫秒时间戳（0 = 无期限），remaining_seconds 为服务端算好的剩余秒数
		"created_at": int(raw.get("created_at", 0)),
		"expires_at": int(raw.get("expires_at", 0)),
		"remaining_seconds": int(raw.get("remaining_seconds", 0)),
		"expiring_soon": bool(raw.get("expiring_soon", false)),
		# 字段存在时以服务端阈值（线上 3h / staging 60s）为准，缺失才退回客户端 3h 兜底
		"expiring_soon_from_server": raw.has("expiring_soon"),
	}

static func orders(data: Dictionary) -> Array:
	var items: Variant = data.get("items", [])
	var result: Array = []
	if typeof(items) == TYPE_ARRAY:
		for item_any in items:
			if typeof(item_any) == TYPE_DICTIONARY:
				result.append(order(item_any))
	return result

## 种子商店（0.4.3）：服务端已按等级过滤，客户端仍保留 unlock_level 以便置灰兜底
static func seed_shop(data: Dictionary) -> Dictionary:
	var items: Array = []
	var raw_items: Variant = data.get("items", [])
	if typeof(raw_items) == TYPE_ARRAY:
		for item_any in raw_items:
			if typeof(item_any) != TYPE_DICTIONARY:
				continue
			var item: Dictionary = item_any
			items.append({
				"crop_id": str(item.get("crop_id", "")),
				"crop_name": str(item.get("crop_name", item.get("crop_id", ""))),
				"seed_item_id": str(item.get("seed_item_id", "")),
				"seed_name": str(item.get("seed_name", "")),
				"unlock_level": int(item.get("unlock_level", 1)),
				"price": int(item.get("price", 0)),
				"owned": int(item.get("owned", 0)),
			})
	return {
		"items": items,
		"total": int(data.get("total", items.size())),
	}

## 购买结果：{player, inventory, bought}；bought 为 {crop_id, item_id, qty, unit_price, cost}
static func seed_purchase(data: Dictionary) -> Dictionary:
	var bought: Dictionary = data.get("bought", {}) if typeof(data.get("bought", {})) == TYPE_DICTIONARY else {}
	return {
		"player": player(data),
		"inventory": data.get("inventory", []),
		"crop_id": str(bought.get("crop_id", "")),
		"qty": int(bought.get("qty", 0)),
		"unit_price": int(bought.get("unit_price", 0)),
		"cost": int(bought.get("cost", 0)),
	}

## 仓库：{items:[{item_id,name,qty}], total}
static func inventory(data: Dictionary) -> Array:
	var result: Array = []
	var raw_items: Variant = data.get("items", [])
	if typeof(raw_items) == TYPE_ARRAY:
		for item_any in raw_items:
			if typeof(item_any) != TYPE_DICTIONARY:
				continue
			var item: Dictionary = item_any
			result.append({
				"item_id": str(item.get("item_id", "")),
				"name": str(item.get("name", item.get("item_id", ""))),
				"qty": int(item.get("qty", 0)),
			})
	return result

## 出售结果：{player, inventory, sold:{item_id, name, qty, unit_price, coins}}
static func sell_result(data: Dictionary) -> Dictionary:
	var sold: Dictionary = data.get("sold", {}) if typeof(data.get("sold", {})) == TYPE_DICTIONARY else {}
	return {
		"player": player(data),
		"inventory": data.get("inventory", []),
		"item_id": str(sold.get("item_id", "")),
		"name": str(sold.get("name", sold.get("item_id", ""))),
		"qty": int(sold.get("qty", 0)),
		"unit_price": int(sold.get("unit_price", 0)),
		"coins": int(sold.get("coins", 0)),
	}

## 新手链：{enabled, completed_steps, total_steps, granted_xp, total_xp, steps}
static func newbie(data: Dictionary) -> Dictionary:
	var steps: Array = []
	var raw_steps: Variant = data.get("steps", [])
	if typeof(raw_steps) == TYPE_ARRAY:
		for step_any in raw_steps:
			if typeof(step_any) != TYPE_DICTIONARY:
				continue
			var step: Dictionary = step_any
			steps.append({
				"id": str(step.get("id", "")),
				"title": str(step.get("title", "")),
				"condition": str(step.get("condition", step.get("condition_text", ""))),
				"type": str(step.get("type", "")),
				"target": int(step.get("target", 1)),
				"progress": int(step.get("progress", 0)),
				"done": bool(step.get("done", false)),
				"xp": int(step.get("xp", 0)),
				"coins": int(step.get("coins", 0)),
			})
	var current: Dictionary = {}
	for step_any in steps:
		var step_view: Dictionary = step_any
		if not bool(step_view.get("done", false)):
			current = step_view
			break
	return {
		"enabled": bool(data.get("enabled", true)),
		"completed": int(data.get("completed_steps", 0)),
		"total": int(data.get("total_steps", steps.size())),
		"granted_xp": int(data.get("granted_xp", 0)),
		"total_xp": int(data.get("total_xp", 0)),
		"granted_coins": int(data.get("granted_coins", 0)),
		"total_coins": int(data.get("total_coins", 0)),
		"steps": steps,
		"current": current,
		# 每日目标与完成时间：完成时间用于「收起后 30 天消失」的本地判定
		"daily": daily_goals(data.get("daily", {})),
		"done_at": int(data.get("done_at", data.get("completed_at", 0))),
	}

## 邻居列表（/players，临时实现）：[{id, name, level, plot_count}]
static func players(data: Dictionary) -> Array:
	var result: Array = []
	var raw_items: Variant = data.get("items", [])
	if typeof(raw_items) == TYPE_ARRAY:
		for item_any in raw_items:
			if typeof(item_any) != TYPE_DICTIONARY:
				continue
			var item: Dictionary = item_any
			result.append({
				"id": str(item.get("id", "")),
				"name": str(item.get("nickname", "农夫")),
				"level": int(item.get("level", 1)),
				"plot_count": int(item.get("plot_count", 0)),
			})
	return result

## 目录：等级表、物品类型、产物售价（客户端只做展示，价格仍以服务端计算为准）
static func catalog(data: Dictionary) -> Dictionary:
	var levels: Array = []
	var raw_levels: Variant = data.get("rules", {}).get("levels", []) if typeof(data.get("rules", {})) == TYPE_DICTIONARY else []
	if typeof(raw_levels) == TYPE_ARRAY:
		for entry_any in raw_levels:
			if typeof(entry_any) != TYPE_DICTIONARY:
				continue
			var entry: Dictionary = entry_any
			levels.append({
				"level": int(entry.get("level", 1)),
				"cumulative_xp": int(entry.get("cumulative_xp", 0)),
				"xp_to_next": entry.get("xp_to_next", null),
			})
	var items: Dictionary = {}
	var raw_items: Variant = data.get("items", [])
	if typeof(raw_items) == TYPE_ARRAY:
		for item_any in raw_items:
			if typeof(item_any) != TYPE_DICTIONARY:
				continue
			var item: Dictionary = item_any
			items[str(item.get("id", ""))] = {
				"name": str(item.get("name", "")),
				"type": str(item.get("type", "")),
			}
	var sell_prices: Dictionary = {}
	var raw_crops: Variant = data.get("crops", [])
	if typeof(raw_crops) == TYPE_ARRAY:
		for crop_any in raw_crops:
			if typeof(crop_any) != TYPE_DICTIONARY:
				continue
			var crop: Dictionary = crop_any
			sell_prices[str(crop.get("id", ""))] = int(crop.get("sell_price", 0))
	levels.sort_custom(func(a: Dictionary, b: Dictionary) -> bool: return int(a.get("level", 0)) < int(b.get("level", 0)))
	var rules: Dictionary = data.get("rules", {}) if typeof(data.get("rules", {})) == TYPE_DICTIONARY else {}
	return {"levels": levels, "items": items, "sell_prices": sell_prices, "rules": rules}
