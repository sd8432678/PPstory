class_name Protocol
extends RefCounted
## 协议适配层（按服务端 docs/api.md v1）
##
## 职责：把服务端 JSON 归一化成客户端视图模型，所有字段名/取值映射只出现在本文件。
## 服务端字段调整时只改这里，场景与 UI 不感知。
##
## 已按 v1 约定的部分：路径前缀 /api/v1、信封 {code,msg,data,server_time}、
## 地块按 index、state 取 empty/growing/ripe、player 字段 nickname/coins/level。
## 尚未在 v1 文档中的部分（标注 ASSUMED，待服务端确认后只改本文件）：
##   - 锁定地块用 plot.unlocked 表示；
##   - 锁定地块附带 unlock_level / unlock_coins 作为解锁条件；
##   - 解锁接口 POST /api/v1/farm/plots/{index}/unlock，返回 {player, farm}。

const FARM_WIDTH := 4
const FARM_HEIGHT := 6
const PLOT_COUNT := FARM_WIDTH * FARM_HEIGHT

## 服务端错误码 -> 客户端提示（docs/api.md 错误码表）
const ERROR_TEXT := {
	1001: "请求参数有误",
	1002: "登录状态已失效，请重新登录",
	1003: "无权限：等级不足或地块未解锁",
	1004: "账号 / 地块 / 订单不存在",
	1005: "当前状态不允许该操作",
	1006: "种子或物品不足",
	1007: "操作太频繁，请稍后再试",
	1500: "服务端错误，请稍后重试",
}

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
		"plot_count": int(raw.get("plot_count", PLOT_COUNT)),
	}

## 单个地块：index -> x/y 由客户端按 4 列换算
static func plot(raw: Dictionary) -> Dictionary:
	var index := int(raw.get("index", 0))
	return {
		"index": index,
		"x": index % FARM_WIDTH,
		"y": index / FARM_WIDTH,
		"unlocked": bool(raw.get("unlocked", true)),
		"state": str(raw.get("state", "empty")),
		"crop_id": str(raw.get("crop_id", "")),
		"crop_name": str(raw.get("crop_name", "")),
		"ripe_at": int(raw.get("ripe_at", 0)),
		"remain_seconds": int(raw.get("remain_seconds", 0)),
		"stealable": bool(raw.get("stealable", false)),
		"already_stolen": bool(raw.get("already_stolen", false)),
		"unlock_level": int(raw.get("unlock_level", 1)),
		"unlock_coins": int(raw.get("unlock_coins", 0)),
	}

## 农场视图：补齐 24 格，避免服务端只回部分地块时客户端缺格
static func farm(data: Dictionary) -> Dictionary:
	var player_view := player(data)
	var plot_count := maxi(int(player_view.get("plot_count", PLOT_COUNT)), PLOT_COUNT)
	var plots: Array = []
	plots.resize(plot_count)
	for i in plot_count:
		plots[i] = {
			"index": i,
			"x": i % FARM_WIDTH,
			"y": i / FARM_WIDTH,
			"unlocked": true,
			"state": "empty",
			"crop_id": "",
			"crop_name": "",
			"ripe_at": 0,
			"remain_seconds": 0,
			"stealable": false,
			"already_stolen": false,
			"unlock_level": 1,
			"unlock_coins": 0,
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
	return {
		"player": player_view,
		"width": FARM_WIDTH,
		"height": int(ceil(plot_count / float(FARM_WIDTH))),
		"plots": plots,
		"inventory": data.get("inventory", []),
		"server_time": int(data.get("server_time", 0)),
	}

static func order(raw: Dictionary) -> Dictionary:
	var parts := PackedStringArray()
	var requirements: Variant = raw.get("requirements", [])
	if typeof(requirements) == TYPE_ARRAY:
		for item_any in requirements:
			if typeof(item_any) != TYPE_DICTIONARY:
				continue
			parts.append("%s × %d" % [str(item_any.get("name", item_any.get("item_id", "?"))), int(item_any.get("qty", 0))])
	return {
		"id": str(raw.get("id", "")),
		"requirement_text": "、".join(parts) if not parts.is_empty() else "（无需求）",
		"reward_coins": int(raw.get("reward_coins", 0)),
		"status": str(raw.get("status", "open")),
		"can_complete": bool(raw.get("can_complete", false)),
	}

static func orders(data: Dictionary) -> Array:
	var items: Variant = data.get("items", [])
	var result: Array = []
	if typeof(items) == TYPE_ARRAY:
		for item_any in items:
			if typeof(item_any) == TYPE_DICTIONARY:
				result.append(order(item_any))
	return result
