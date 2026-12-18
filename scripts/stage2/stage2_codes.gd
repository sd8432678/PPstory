class_name Stage2Codes
extends RefCounted
## 阶段 2「部落互助」业务错误码与文案（与 docs/stage2-api-contract.md 定稿一致）
## 21xx 为阶段 2 新增域错误码，已按 docs/阶段2-契约裁决.md（d554c67）定稿；1xxx 沿用阶段 1 通用码。

const OK := 0

# 通用（沿用阶段 1）
const BAD_REQUEST := 1001
const UNAUTHORIZED := 1002
const NOT_FOUND := 1004
const STATE_NOT_ALLOWED := 1005
const ITEM_NOT_ENOUGH := 1006
const TOO_FREQUENT := 1007
const SERVER_ERROR := 1500

# 阶段 2 新增：部落与成员
const TRIBE_NOT_FOUND := 2101
const TRIBE_NAME_INVALID := 2102
const TRIBE_NAME_TAKEN := 2103
const LEVEL_TOO_LOW := 2104
const COINS_NOT_ENOUGH := 2105
const ALREADY_IN_TRIBE := 2106
const NOT_IN_TRIBE := 2107
const TRIBE_FULL := 2108
const PERMISSION_DENIED := 2109
const COOLDOWN_ACTIVE := 2110

# 阶段 2 新增：互助
const AID_NOT_ACTIVE := 2111
const AID_QUOTA_EXHAUSTED := 2112
const AID_TARGET_INVALID := 2113
const AID_PLOT_STATE_INVALID := 2114
const AID_PLOT_ALREADY_WATERED := 2115

# 阶段 2 新增：互助（帮收产量过低）与部落订单（定稿 2116–2119）
const ORDER_DELIVERY_BELOW_MIN := 2116
const ORDER_DELIVERY_OVER_REMAINING := 2117
const AID_HARVEST_YIELD_TOO_LOW := 2118
const ORDER_CONTRIBUTOR_LIMIT := 2119

# 阶段 2 新增：部落仓库
const WAREHOUSE_FULL := 2120
const WAREHOUSE_FORBIDDEN_ITEM := 2121
const WAREHOUSE_ITEM_SHORT := 2122
const WAREHOUSE_QTY_INVALID := 2123

# 阶段 2 新增：阶段 1 联动（B 批冻结）
const SAME_TRIBE_STEAL_FORBIDDEN := 2124

# 仓库未解锁：原 2119 与定稿「贡献人数上限」冲突，顺延为 2125
const WAREHOUSE_LOCKED := 2125

const ERROR_TEXT := {
	1001: "请求参数有误",
	1002: "登录状态已失效，请重新登录",
	1004: "账号 / 地块 / 订单 / 成员不存在",
	1005: "当前状态不允许该操作",
	1006: "物品不足",
	1007: "操作太频繁，请稍后再试",
	1500: "服务端错误，请稍后重试",
	2101: "部落不存在或已解散",
	2102: "部落名称或标签不合法（名称 2-8 字，标签恰 4 位中文/字母/数字）",
	2103: "部落名称或标签已被占用",
	2104: "等级不足（创建需 Lv.5，加入需 Lv.3）",
	2105: "金币不足（创建部落需 3,000 金币）",
	2106: "你已在部落中",
	2107: "尚未加入部落",
	2108: "部落人数已满（上限 10 人）",
	2109: "权限不足，或族长不能直接退出（需先转让或解散）",
	2110: "操作冷却中，请稍后再试",
	2111: "部落成员不足 3 人，互助尚未激活",
	2112: "今日该类互助次数已用完",
	2113: "互助目标无效：仅可帮助同部落的其他成员",
	2114: "该地块当前状态不支持此互助",
	2115: "该地块今日已被浇水",
	2116: "单次交付量低于下限（至少交付总需求的 20% 与剩余需求中的较小值）",
	2117: "交付量超过剩余需求",
	2118: "该地块产量过低，无法帮收",
	2119: "贡献人数已达上限 5 人，无法再计入",
	2120: "仓库容量不足",
	2121: "该物品禁止存入部落仓库（兵种不可存入）",
	2122: "仓库中该物品不足",
	2123: "存取数量无效",
	2124: "同部落成员之间不可偷菜",
	2125: "部落等级不足，仓库需部落 Lv.2 解锁",
}

static func text(code: int, fallback: String = "") -> String:
	if fallback != "":
		return fallback
	return str(ERROR_TEXT.get(code, "操作失败（code %d）" % code))
