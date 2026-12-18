# 阶段 2「部落互助」客户端 / 服务端接口契约（评审稿）

> 状态：**待服务端评审**（客户端 A 批按本契约 Mock 开发，不改阶段 1 服务端与客户端实现）
> 依据：`trae/design-stage3` 的 `config/stage2_config.json` **0.1.0**、`docs/阶段2-开发任务拆分.md`（`e93b3e2`）
> 客户端分支：`trae/stage2-client`（A 批页面骨架 + Mock + 本契约）
> 数值与权益一律以 `stage2_config.json` 0.1.0 为准；客户端只展示服务端下发值，不在本地判定结算/发奖。

## 0. 范围与批次

| 批次 | 客户端本批交付 | 接口状态 |
|---|---|---|
| A 批 | 部落大厅、互助面板、成员列表、部落仓库、部落订单 5 个页面骨架（Mock 数据）+ 通用组件 C7 | 本契约 §3 全部接口按 Mock 形状冻结 |
| A 批 | 无真实 HTTP 接入；`Stage2` 服务门面统一走 `Stage2Mock` | §3 为服务端实现依据 |
| B 批 | 帮收 / 帮浇 / 守夜结算、同部落偷菜拒绝、邻居过滤、主界面入口、农场页 buff 与帮助记录 | §4 **只冻结接口与错误码**，阶段 1 实现与客户端农场页本轮均不改动 |

- 阶段 1（`mvp_config.json` 0.5.2）已有接口、字段与错误码保持不变；本阶段只做**加法**（新增 `/tribe/*`、`/tribes/*`、可选字段、21xx 错误码）。
- 本文档中标注 **【B 批冻结】** 的接口只约定请求/响应/错误码，客户端 A 批没有调用，服务端 B 批再落地。

## 1. 通用约定

1. **前缀与认证**：所有新接口前缀 `/api/v1`；认证沿用阶段 1 `Authorization: Bearer <token>`，失效返回 `1002`（HTTP 401 兼容）。
2. **响应信封**：与阶段 1 一致，HTTP 200 + JSON：

```json
{
  "code": 0,
  "msg": "",
  "data": {},
  "server_time": 1797560000000
}
```

- `code == 0` 成功，`msg` 可省略为空串；业务失败 `code != 0`，`msg` 为可直接展示的中文文案，`data` 允许带结构化补充（如冷却剩余秒数、容量）。
- `server_time` 为服务端毫秒时间戳，客户端用于校准倒计时。
3. **时间与单位**：配置中 `timeUnit = "second"`；接口中所有 `*_at` 字段为 **毫秒时间戳**（UTC，客户端自行 +8 时区展示），所有 `*_seconds` 为 **秒**。每日次数与互助 XP 在 **04:00（UTC+8）** 跨日重置（按 `stage2_config.json` 的 4:00 刷新点口径）。
4. **写接口幂等**：所有产生结算 / 扣次数的写接口（创建、加入、退出、踢人、解散、交付、存取、帮收/帮浇/守夜）必须支持 `Idempotency-Key` 请求头；同一键重放返回同一结果，不重复扣次数/物品/发奖。阶段 1 客户端网络层已按此发送重试。
5. **状态实时性**：所有权益、次数余额、冷却、进度均以接口返回为准；客户端本地只做展示与乐观 UI 回滚（失败时按错误码提示并刷新）。
6. **配置字段命名映射**：配置用 camelCase，接口用 snake_case，语义一一对应，不改数值：

| `stage2_config.json` | API 字段 |
|---|---|
| `tribe.levels[].contributionPoints` | `benefits.required_points`（该等级门槛） |
| `harvestAidPerDay / waterAidPerDay / guardAidPerDay` | `harvest_aid_per_day / water_aid_per_day / guard_aid_per_day` |
| `warehouseSlots / tribeOrdersPerWeek` | `warehouse_slots / tribe_orders_per_week` |
| `tribe.nameRule.minLength/maxLength/tagLength/unique` | `2 ≤ name 长度 ≤ 8`、`tag 长度 == 4`、名称唯一（标签唯一性见 §6 待确认） |
| `contribution.sources.*` | 接口 `contribution.tp_added`（帮收 10 / 帮浇 10 / 守夜 15 / 部落订单 100 / 成员每日首登 5） |
| `aid.harvest.helperRewardRate` | `0.10`（帮收红利向下取整；主人 `ownerLossRate=0` 不减产） |
| `aid.water.timeReductionRate` | `0.10`（缩短剩余成熟时间 10%，每地块每日 1 次、不叠加） |
| `aid.guard.durationSeconds / stolenLossReduction` | `7200` 秒 / `0.50`；同目标不叠加，只刷新到期时间 |
| `aid.dailyXpCap` | `xp_daily_cap = 30`；超上限仍给 TP，XP 为 0，不报错 |
| `tribeOrders.perWeek/minContributors/minSharePerMember` | `per_week / min_contributors=3 / min_share_per_member=0.20`（语义见 §6） |
| `rewardMultiplierVsPersonal / xpMultiplierVsPersonal` | 客户端只展示 `reward_preview.total_coins / total_xp`，倍率由服务端计算 |
| `warehouse.unlockTribeLevel / slotsPerTribeLevel / logRetentionSeconds / forbiddenItems` | `unlock_tribe_level=2 / capacity 按等级 / log_retention_seconds=604800 / forbidden_items=["troops"]` |
| `integration.steal.sameTribeStealable / neighborsExcludeSameTribe` | 同部落偷菜返回 `2124`；`/api/v1/players` 按配置过滤同部落（不改接口形状） |

## 2. 公共对象

### 2.1 `Tribe`（部落概览）

```json
{
  "id": "tribe_1001",
  "name": "麦田守望",
  "tag": "麦田互助",
  "level": 3,
  "contribution_points": 1450,
  "next_level_points": 3000,
  "member_count": 5,
  "max_members": 10,
  "min_members_to_activate": 3,
  "active": true,
  "my_role": "leader",
  "created_at": 1797500000000,
  "benefits": {
    "level": 3,
    "required_points": 1200,
    "harvest_aid_per_day": 5,
    "water_aid_per_day": 4,
    "guard_aid_per_day": 1,
    "warehouse_slots": 200,
    "tribe_orders_per_week": 3
  },
  "next_benefits": {
    "level": 4,
    "required_points": 3000,
    "harvest_aid_per_day": 5,
    "water_aid_per_day": 4,
    "guard_aid_per_day": 1,
    "warehouse_slots": 300,
    "tribe_orders_per_week": 4
  }
}
```

- `contribution_points` 为部落累计 TP（只增不减，成员退出不扣）；`next_level_points` / `next_benefits` 满级时为 `null`。
- `active = member_count >= min_members_to_activate`（3）；`my_role ∈ {"leader","member"}`。
- `max_members` 当前固定 10（配置 `pending` 未定）。

### 2.2 成员 `Member`

```json
{
  "account_id": "acc_23",
  "name": "阿禾",
  "level": 4,
  "role": "member",
  "online": true,
  "joined_at": 1797000000000,
  "is_me": false
}
```

### 2.3 每日互助余额 `DailyAid`

```json
{
  "harvest": {"used": 2, "limit": 5},
  "water": {"used": 1, "limit": 4},
  "guard": {"used": 0, "limit": 1},
  "xp": {"used": 18, "cap": 30}
}
```

- `limit` 按当前部落等级权益下发；`limit=0` 表示未解锁（如 Lv.1 帮浇、Lv.1–2 守夜），客户端置灰显示「未解锁」。
- 次数与 XP 每日 04:00 重置；`active=false` 时仍返回余额，已发放次数不回收。

### 2.4 部落订单 `TribeOrder`

```json
{
  "id": "tord_51_01",
  "week_no": 51,
  "status": "open",
  "requirements": [
    {"item_id": "wheat", "name": "小麦", "qty": 120, "delivered": 70, "remaining": 50}
  ],
  "progress": {"delivered_qty": 70, "required_qty": 120, "percent": 58, "complete": false},
  "contributors": [
    {"account_id": "acc_23", "name": "阿禾", "delivered_qty": 40, "ratio": 0.5714},
    {"account_id": "acc_me", "name": "老白", "delivered_qty": 30, "ratio": 0.4286}
  ],
  "contributor_count": 2,
  "min_contributors": 3,
  "reward_preview": {"total_coins": 660, "total_xp": 110, "tp_on_settlement": 100},
  "me": {"account_id": "acc_me", "contributed": true, "delivered_qty": 30, "share": 0.4286},
  "can_deliver": true,
  "settlement_block_reason": "",
  "settled_at": 0,
  "allocations": []
}
```

- `status ∈ {"open","settled","expired"}`；`ratio` / `me.share` 为占「已交付总量」比例（`delivered_ratio` 口径）。
- `settlement_block_reason == "min_contributors"` 表示需求已交满但贡献人数不足 3 人：进度保留、奖励暂不发放、`can_deliver=false`（对应测试 T5）。
- 已结算订单 `status="settled"`，`settled_at` 非 0，`allocations` 形状：

```json
{
  "account_id": "acc_me",
  "name": "老白",
  "delivered_qty": 48,
  "ratio": 0.6,
  "reward_coins": 528,
  "reward_xp": 79
}
```

- `reward_coins / reward_xp` 按比例向下取整，合计不超过 `reward_preview` 总额；未交付者不出现在 `allocations`。

## 3. A 批接口（Mock 已按此形状实现）

### 3.1 大厅与部落 CRUD

#### GET `/api/v1/tribe` — 我的部落概览（含未加入态）

- 批次：A（S3）· 客户端页面：部落大厅
- 未加入部落时**不报错**，返回 `code=0` + `in_tribe=false`，便于大厅直接渲染创建/加入入口与条件拦截：

```json
{
  "in_tribe": true,
  "player": {"id": "acc_me", "name": "老白", "level": 6, "coins": 5200, "exp": 620},
  "tribe": { "...Tribe..." },
  "eligibility": {
    "create_ok": true,
    "create_blockers": [],
    "join_ok": true,
    "join_blockers": [],
    "create_min_level": 5,
    "create_cost_coins": 3000,
    "join_min_level": 3,
    "join_cost_coins": 0
  },
  "cooldown": {"active": false, "scope": "", "expires_at": 0, "remaining_seconds": 0}
}
```

- 未加入时 `tribe: null`；`create_blockers / join_blockers` 取值 `"level" | "coins" | "cooldown"` 供客户端置灰按钮并提示。
- `cooldown.scope ∈ {"leave","disband"}`；退出/解散后 24 小时内 `active=true`（见 §6 待确认）。
- 错误码：`1002` 登录失效、`1500` 服务端错误。

#### GET `/api/v1/tribes` — 可加入部落列表

- 批次：A（S3）· 客户端页面：部落大厅（未加入）
- 查询参数（可选）：`?name=<关键字>&limit=20`
- 响应：

```json
{
  "items": [
    {
      "id": "tribe_2001",
      "name": "晨露合作社",
      "tag": "晨露合作",
      "level": 2,
      "member_count": 4,
      "max_members": 10,
      "leader_name": "阿禾",
      "join_min_level": 3
    }
  ],
  "total": 1
}
```

- 已加入时不再展示本部落或客户端直接不调用；客户端按 `member_count >= max_members` 显示「已满」并禁用加入。
- 错误码：`1001` 参数错误、`1002`。

#### POST `/api/v1/tribe/create` — 创建部落

- 批次：A（S3）· 客户端页面：部落大厅（未加入）
- 请求：`{"name": "新星农场", "tag": "新星互助"}`
  - `name` 去首尾空白后长度 2–8；`tag` 长度 4；名称唯一。
  - 扣除 `createCostCoins=3000`，检查 `createMinLevel=5` 与冷却。
- 响应 `data`：

```json
{
  "tribe": { "...Tribe（Lv.1，member_count=1，active=false，my_role=leader）..." },
  "player": {"id": "acc_me", "name": "老白", "level": 6, "coins": 2200, "exp": 620}
}
```

- 错误码：`2102` 名称/标签不合法、`2103` 名称已占用、`2104` 等级不足、`2105` 金币不足、`2106` 已在部落、`2110` 冷却中（`data.cooldown` 同 §3.1）。

#### POST `/api/v1/tribes/{tribe_id}/join` — 加入部落

- 批次：A（S3）· 客户端页面：部落大厅（未加入）
- 请求：`{}`（`tribe_id` 在路径）
- 规则：等级 ≥ `joinMinLevel=3`、人数 < 10、未在部落、不在冷却。
- 响应 `data`：`{"tribe": {...Tribe（my_role="member"）...}, "player": {...}}`
- 错误码：`2101` 部落不存在、`2104` 等级不足、`2106` 已在部落、`2108` 人数已满、`2110` 冷却中。

#### POST `/api/v1/tribe/leave` — 退出部落

- 批次：A（S3）· 客户端页面：部落大厅（已加入·成员）
- 请求：`{}`
- 规则：普通成员退出后进入 24h 冷却；族长不可直接退出（须解散，见 §6 待确认）。
- 响应 `data`：

```json
{"in_tribe": false, "cooldown": {"active": true, "scope": "leave", "expires_at": 1797646400000, "remaining_seconds": 86400}}
```

- 错误码：`2107` 未加入、`2109` 权限不足（族长退出）、`2110` 已在冷却。

#### POST `/api/v1/tribe/disband` — 解散部落

- 批次：A（S3）· 客户端页面：部落大厅（已加入·族长）
- 请求：`{}`；仅族长可调用；解散后族长进入 24h 冷却（`scope="disband"`）。
- 响应 `data`：`{"in_tribe": false, "cooldown": {...}}`
- 错误码：`2107`、`2109`（非族长）、`2110`。

#### POST `/api/v1/tribe/kick` — 踢出成员

- 批次：A（S3）· 客户端页面：成员列表
- 请求：`{"account_id": "acc_doudou"}`
- 响应 `data`：`{"account_id": "acc_doudou", "member_count": 4, "active": true}`
- 错误码：`2107` 未加入、`2109` 非族长或踢自己、`1004` 成员不存在。
- 规则：成员降到 3 人以下时 `active=false`，互助入口停用，已发放次数不回收（T7）。

#### GET `/api/v1/tribe/members` — 成员列表

- 批次：A（S3）· 客户端页面：成员列表
- 响应 `data`：

```json
{
  "tribe": {
    "id": "tribe_1001",
    "name": "麦田守望",
    "tag": "麦田互助",
    "level": 3,
    "member_count": 5,
    "max_members": 10,
    "active": true,
    "min_members_to_activate": 3
  },
  "members": [ { "...Member..." } ]
}
```

- 错误码：`2107` 未加入。

### 3.2 互助面板

#### GET `/api/v1/tribe/aid` — 每日余额 + 互助目标

- 批次：A（S5 次数；目标列表依赖成员农场地块，可先按 Mock/阶段 1 只读视图）· 客户端页面：互助面板
- 响应 `data`：

```json
{
  "active": true,
  "tribe": {
    "id": "tribe_1001",
    "name": "麦田守望",
    "level": 3,
    "member_count": 5,
    "min_members_to_activate": 3
  },
  "daily": { "...DailyAid..." },
  "xp_daily_cap": 30,
  "targets": [
    {
      "account_id": "acc_23",
      "name": "阿禾",
      "level": 4,
      "guard": {
        "active": true,
        "expires_at": 1797565400000,
        "remaining_seconds": 5400,
        "duration_seconds": 7200,
        "stolen_loss_reduction": 0.5
      },
      "plots": [
        {
          "plot_index": 4,
          "crop_id": "wheat",
          "crop_name": "小麦",
          "state": "ripe",
          "ripe_at": 0,
          "remain_seconds": 0,
          "yield_total": 20,
          "harvested_today": false,
          "watered_today": false
        },
        {
          "plot_index": 5,
          "crop_id": "corn",
          "crop_name": "玉米",
          "state": "growing",
          "ripe_at": 1797560800000,
          "remain_seconds": 260,
          "yield_total": 16,
          "harvested_today": false,
          "watered_today": false
        }
      ]
    }
  ]
}
```

- `plots[].state` 沿用阶段 1 枚举 `empty | growing | ripe`（配置 `aid.harvest.targetState="mature_plot"` 在接口中映射为 `ripe`）；客户端按 `ripe` 显示可帮收、`growing` 显示可帮浇。
- `plots[].ripe_at` 为成熟时间（毫秒），`remain_seconds` 为服务端算好的剩余秒数；`harvested_today / watered_today` 为该成员地块今日是否已被互助过（每地块每日 1 次，日志表为权威）。
- `active=false`（成员 < 3）时仍返回 `daily` 与 `targets`，客户端置灰全部操作按钮并提示；操作接口返回 `2111`。
- 错误码：`2107` 未加入。

#### POST `/api/v1/tribe/aid/harvest` — 帮收 **【B 批冻结】**

- 批次：**B**（S6，依赖阶段 1 地块状态机）· 客户端 A 批仅 Mock 调通页面；契约此时冻结
- 请求：`{"target_account_id": "acc_23", "plot_index": 4}` + `Idempotency-Key`
- 规则：目标为同部落其他成员；地块 `state="ripe"` 且当日未被帮收；校验当日次数并原子扣减；帮助者获得该地块本次产量 10%（向下取整）的作物，主人收获量不变（`ownerLossRate=0`）；写日志 + TP +10 + XP（受每日 30 上限约束，超限 XP=0 仍给 TP）。
- 响应 `data`：

```json
{
  "action": "harvest",
  "target_account_id": "acc_23",
  "plot_index": 4,
  "reward": {"item_id": "wheat", "item_name": "小麦", "qty": 2},
  "contribution": {"tp_added": 10, "tp_total": 1460},
  "xp": {"granted": 4, "daily_used": 22, "daily_cap": 30},
  "daily": {"used": 3, "limit": 5},
  "message": "帮收成功：获得 小麦 ×2（+10 TP，+4 经验）"
}
```

- 错误码：`2107` 未加入、`2111` 互助未激活（<3 人）、`2112` 今日帮收次数用完、`2113` 目标无效（非本部落/自己/不存在）、`2114` 地块状态不支持或今日已帮收（幂等键重放不重复结算）。

#### POST `/api/v1/tribe/aid/water` — 帮浇 **【B 批冻结】**

- 批次：**B**（S7，依赖阶段 1 地块状态机）· 客户端 A 批仅 Mock
- 请求：`{"target_account_id": "acc_23", "plot_index": 5}` + `Idempotency-Key`
- 规则：目标地块 `state="growing"`；每地块每日 1 次，第 2 次返回 `2115`；不叠加；剩余成熟时间缩短 10%（取整规则需与阶段 1 一致，见 §6）。
- 响应 `data`：

```json
{
  "action": "water",
  "target_account_id": "acc_23",
  "plot_index": 5,
  "time_reduction_seconds": 26,
  "new_remain_seconds": 234,
  "contribution": {"tp_added": 10, "tp_total": 1470},
  "xp": {"granted": 3, "daily_used": 7, "daily_cap": 30},
  "daily": {"used": 1, "limit": 4},
  "message": "帮浇成功：剩余时间缩短 26 秒（+10 TP，+3 经验）"
}
```

- 错误码：`2107`、`2111`、`2112`、`2113`、`2114`（非生长中/已成熟）、`2115`（该地块今日已浇水）。

#### POST `/api/v1/tribe/aid/guard` — 守夜

- 批次：A（S8 写 buff 本身不依赖阶段 1）· 客户端 A 批仅 Mock
- 请求：`{"target_account_id": "acc_xiaosui"}` + `Idempotency-Key`
- 规则：给同部落成员农场挂 2 小时守夜（`stolen_loss_reduction=0.50`）；同一目标不叠加，只刷新为「本次时间 + 2 小时」（`refreshed=true`）；受每日守夜次数限制；TP +15、XP +3。
- 响应 `data`：

```json
{
  "action": "guard",
  "target_account_id": "acc_xiaosui",
  "guard": {
    "active": true,
    "expires_at": 1797567200000,
    "remaining_seconds": 7200,
    "duration_seconds": 7200,
    "stolen_loss_reduction": 0.5
  },
  "refreshed": false,
  "contribution": {"tp_added": 15, "tp_total": 1485},
  "xp": {"granted": 3, "daily_used": 10, "daily_cap": 30},
  "daily": {"used": 1, "limit": 1},
  "message": "守夜已生效：2 小时内被偷量减半（+15 TP，+3 经验）"
}
```

- 错误码：`2107`、`2111`、`2112`（次数用完或等级未解锁 `limit=0`）、`2113`。
- 守夜对偷菜结算的减半属于 **B 批**（S9），见 §4.2。

### 3.3 部落订单

#### GET `/api/v1/tribe/orders` — 本周部落订单

- 批次：A（S10/S11）· 客户端页面：部落订单
- 响应 `data`：

```json
{
  "week_no": 51,
  "refresh_weekday": 1,
  "refresh_hour": 4,
  "per_week": 3,
  "min_contributors": 3,
  "min_share_per_member": 0.2,
  "slot_exempt": true,
  "next_refresh_at": 1797782400000,
  "orders": [ { "...TribeOrder..." } ]
}
```

- 刷新规则：每周一 04:00（UTC+8）绝对时点，按 `(tribe_id, week_no)` 幂等生成；`tribeOrdersPerWeek` 随部落等级即时变化（Lv.4–5 为 4 单）；不占个人 3 个订单槽。
- `week_no` 为整数 ISO 周序号（用于展示与幂等键）。
- 错误码：`2107` 未加入。

#### POST `/api/v1/tribe/orders/{order_id}/deliver` — 交付部落订单

- 批次：A（S11）· 客户端页面：部落订单
- 请求：`{"item_id": "wheat", "qty": 10}` + `Idempotency-Key`
  - 也可扩展为多物品批量交付 `{"items":[{"item_id","qty"}]}`（见 §6 待确认）；本轮客户端 Mock 按单物品请求。
- 规则：从交付者背包扣物品并累加到该订单进度与贡献者交付量；需求交满时：
  - 贡献人数 ≥ `minContributors`（3）→ 立即结算：按 `delivered_ratio` 分配 `reward_preview.total_coins / total_xp`（向下取整，合计 ≤ 总额），未交付者不分；部落 TP +100；`status="settled"`。
  - 贡献人数 < 3 → **不发奖、进度保留**（T5），订单保持 `open`，`settlement_block_reason="min_contributors"`、`can_deliver=false`。
- 响应 `data`：

```json
{
  "order": { "...TribeOrder（更新后的完整视图）..." },
  "message": "已交付 小麦 ×10（进度 80/120）"
}
```

- 错误码：`2107`、`2116` 交付物品不足、`2117` 订单不存在/已结束/已过期、`2118` 数量无效或超过剩余需求。

### 3.4 部落仓库

#### GET `/api/v1/tribe/warehouse` — 仓库概览

- 批次：A（S12）· 客户端页面：部落仓库
- 响应 `data`：

```json
{
  "tribe_id": "tribe_1001",
  "tribe_level": 3,
  "unlock_tribe_level": 2,
  "unlocked": true,
  "capacity": 200,
  "used": 35,
  "items": [
    {"item_id": "wheat", "name": "小麦", "qty": 25},
    {"item_id": "corn", "name": "玉米", "qty": 8},
    {"item_id": "carrot", "name": "胡萝卜", "qty": 2}
  ],
  "my_inventory": [
    {"item_id": "wheat", "name": "小麦", "qty": 80},
    {"item_id": "corn", "name": "玉米", "qty": 35}
  ],
  "forbidden_items": ["troops"],
  "log_retention_seconds": 604800
}
```

- 仓库按部落等级：Lv.2 = 100 格、Lv.3 = 200 格、Lv.4 = 300 格、Lv.5 = 400 格；Lv.1 `unlocked=false, capacity=0, items=[]`。
- 只存作物，不存兵种（`forbidden_items=["troops"]`）；全成员可存取，靠日志追责；日志保留 7 天。
- 错误码：`2107`。

#### POST `/api/v1/tribe/warehouse/deposit` — 存入

- 批次：A（S12）· 客户端页面：部落仓库
- 请求：`{"item_id": "wheat", "qty": 10}` + `Idempotency-Key`
- 响应 `data`：

```json
{
  "action": "deposit",
  "item_id": "wheat",
  "name": "小麦",
  "qty": 10,
  "warehouse_used": 45,
  "warehouse_capacity": 200,
  "warehouse_item_qty": 35,
  "my_item_qty": 70
}
```

- 错误码：`2107`、`2119` 仓库未解锁（部落 Lv.<2）、`2120` 容量不足（`data:{capacity,used,remaining}`）、`2121` 禁止存入该类物品（兵种，T8）、`2123` 数量无效、`1006` 背包物品不足。

#### POST `/api/v1/tribe/warehouse/withdraw` — 取出

- 批次：A（S12）· 客户端页面：部落仓库
- 请求：`{"item_id": "wheat", "qty": 10}` + `Idempotency-Key`
- 响应 `data` 同存入结构（`action="withdraw"`，数量与余额为操作后的值）。
- 错误码：`2107`、`2119`、`2122` 仓库中该物品不足、`2123` 数量无效。

#### GET `/api/v1/tribe/warehouse/logs` — 存取日志

- 批次：A（S12）· 客户端页面：部落仓库
- 查询参数：`?limit=50&before_id=<log_id>`（游标可选）
- 响应 `data`：

```json
{
  "items": [
    {
      "id": "wlog_1004",
      "action": "deposit",
      "account_id": "acc_23",
      "member_name": "阿禾",
      "item_id": "wheat",
      "item_name": "小麦",
      "qty": 15,
      "balance_after": 25,
      "created_at": 1797556400000
    }
  ],
  "next_before_id": ""
}
```

- 按时间倒序；仅返回 `log_retention_seconds=604800`（7 天）内的记录；`action ∈ {"deposit","withdraw"}`；`balance_after` 为该物品操作后仓库余量，可追溯到人。
- 错误码：`2107`。

## 4. B 批冻结接口（只冻结，不改阶段 1 实现）

> 以下内容本轮**不修改**客户端农场页、阶段 1 偷菜结算、邻居推荐与主界面，仅冻结结构供服务端与测试对齐。

### 4.1 帮收 / 帮浇 / 守夜写入

- 见 §3.2 的 `POST /tribe/aid/harvest`、`POST /tribe/aid/water`、`POST /tribe/aid/guard`；其中帮收（S6）、帮浇（S7）为 B 批实现，守夜写入（S8）为 A 批实现。
- **幂等与每日一次权威**：帮收/帮浇的「每地块每日 1 次」以服务端日志表为权威判定，不靠内存计数；`Idempotency-Key` 重放不重复结算。
- **错误码冻结**：`2107 / 2111 / 2112 / 2113 / 2114 / 2115`。

### 4.2 守夜接入偷菜结算（S9）

- 复用阶段 1 现有偷菜接口 `POST /api/v1/farms/{account_id}/steal`，**不新增接口**，仅在同一结算路径上应用 buff：
  - 目标农场存在生效守夜（`guard.active=true && guard.expires_at > now`）时，单次被偷量 = `floor(原被偷量 × (1 - 0.50))`；`stolen_loss_reduction=0.50`。
  - 与阶段 1 偷菜结算必须同一条路径，不能各写一份；无守夜时行为与阶段 1 完全一致。
- 响应结构保持阶段 1 偷菜响应不变（如有 `stolen_qty` 字段，返回减半后的实际值）。

### 4.3 同部落偷菜拒绝与邻居过滤（S14）

- `POST /api/v1/farms/{account_id}/steal`：当目标账号与自己同部落且配置 `integration.steal.sameTribeStealable=false` 时，返回业务错误码 **`2124`**（「同部落成员之间不可偷菜」），不扣任何资源。**【B 批冻结】**
- `GET /api/v1/players`（邻居推荐）：接口路径、字段与排序不变；阶段 2 上线时按配置 `integration.steal.neighborsExcludeSameTribe` 从 `false` 切 `true`，过滤掉同部落成员，客户端不感知（无需改代码）。**【B 批冻结】**

### 4.4 农场页守夜 buff / 被帮助记录（C6）

- 阶段 1 现有 `GET /api/v1/farms/{account_id}` 响应**新增可选字段**（向后兼容，缺省视为无守夜）：

```json
{
  "guard": {
    "active": true,
    "expires_at": 1797567200000,
    "remaining_seconds": 5400,
    "duration_seconds": 7200,
    "stolen_loss_reduction": 0.5
  }
}
```

- 被帮助记录新增只读接口（【B 批冻结】，A 批客户端未接）：

`GET /api/v1/farms/me/aid-records?limit=20`

```json
{
  "items": [
    {
      "id": "aid_9001",
      "action": "harvest",
      "helper_account_id": "acc_23",
      "helper_name": "阿禾",
      "plot_index": 4,
      "crop_id": "wheat",
      "crop_name": "小麦",
      "qty": 2,
      "created_at": 1797558000000
    }
  ]
}
```

- 用途：C6 在农场页显示「守夜中」角标 + 剩余时间（倒计时以 `server_time` 校准），以及被帮收/帮浇记录。客户端 B 批实现时再接入，本批不改 `farm_scene.gd` / `farm.tscn`。

### 4.5 主界面入口（C1）

- 纯客户端 B 批任务（农场主界面按钮 + 红点），无新增接口；本批不修改阶段 1 主界面，A 批页面通过独立 Mock 预览场景 `scenes/stage2/tribe_preview.tscn` 验证。

## 5. 错误码表

通用码沿用阶段 1；21xx 为阶段 2 新增（**待服务端评审确认不冲突后冻结**）。业务失败统一 HTTP 200 + 信封 `code != 0`；`1002` 可同时配合 HTTP 401。

| code | 名称 | 触发条件 | `data` 补充 |
|---|---|---|---|
| 1001 | 请求参数有误 | 缺字段、类型错误、非法路径 | 无 |
| 1002 | 登录失效 | token 过期/无效 | 无 |
| 1004 | 资源不存在 | 成员/记录等不存在（含踢出不存在的成员） | 无 |
| 1006 | 物品不足 | 存仓时背包该物品不足 | 无 |
| 1007 | 操作太频繁 | 网关/全局频控 | 无 |
| 1500 | 服务端错误 | 未捕获异常/存储失败 | 无 |
| 2101 | 部落不存在或已解散 | 加入/查看不存在的部落 | 无 |
| 2102 | 部落名称不合法 | 名称长度不在 2–8 或标签长度 ≠ 4 | 无 |
| 2103 | 部落名称已占用 | 创建重名 | 无 |
| 2104 | 等级不足 | 创建 < Lv.5 / 加入 < Lv.3 | 无 |
| 2105 | 金币不足 | 创建金币 < 3000 | 无 |
| 2106 | 已在部落中 | 已加入时再创建/加入 | 无 |
| 2107 | 未加入部落 | 未加入时访问成员/互助/订单/仓库/退出/解散 | 无 |
| 2108 | 部落人数已满 | 加入时人数 ≥ 10 | 无 |
| 2109 | 权限不足 | 非族长踢人/解散、族长直接退出、踢自己 | 无 |
| 2110 | 操作冷却中 | 退出/解散后 24h 内创建或加入 | `cooldown:{scope,expires_at,remaining_seconds}` |
| 2111 | 互助未激活 | 成员数 < 3 时发起帮收/帮浇/守夜 | 无 |
| 2112 | 今日次数已用完 | 当日次数用尽或该玩法未解锁（`limit=0`） | `limit/used`（可选） |
| 2113 | 互助目标无效 | 非本部落成员、对自己、目标不存在 | 无 |
| 2114 | 地块状态不支持 | 帮收非成熟/已帮收、帮浇非生长中 | 无 |
| 2115 | 该地块今日已浇水 | 同地块当天第 2 次帮浇（T3） | 无 |
| 2116 | 交付物品不足 | 交付时背包该物品不足 | 无 |
| 2117 | 部落订单不存在或已结束 | 订单 ID 不存在/已结算/已过期 | 无 |
| 2118 | 交付数量无效 | qty ≤ 0、超过剩余需求、物品不在需求内 | 无 |
| 2119 | 仓库未解锁 | 部落 Lv.<2 时存取 | `unlock_tribe_level` |
| 2120 | 仓库容量不足 | 存入后 used > capacity | `capacity/used/remaining` |
| 2121 | 仓库禁止存入该物品 | 物品属于 `forbidden_items`（兵种，T8） | `item_id` |
| 2122 | 仓库物品不足 | 取出数量 > 仓库现有 | `available` |
| 2123 | 存取数量无效 | qty ≤ 0 或非整数 | 无 |
| 2124 | 同部落成员不可偷菜 | 偷菜目标与自己同部落（B 批冻结） | 无 |

## 6. 待服务端 / 策划确认

以下各条已在 Mock 中按「暂定口径」实现，评审确认后同步更新本文件与 Mock/测试：

1. **`minSharePerMember = 0.20` 的语义**：配置未说明，且任务拆分测试 T6 给出 5 人交付比例 `1:1:1:1:6`（对应占比 10%/10%/10%/10%/60%），与「每人至少 20%」冲突。暂定：该字段下发给客户端仅用于展示，不参与客户端计算；结算以服务端 `allocations` 为准，具体规则待策划确认。
2. **满额但不足 3 人的处理**：T5 要求「交付 2 人 → 不发奖，进度保留」。暂定：需求交满且贡献人数 < 3 时订单保持 `open`、`can_deliver=false`、`settlement_block_reason="min_contributors"`；之后如何补足第 3 位贡献者（追加交付是否允许超额、或周结束作废）待定。
3. **族长退出规则**：当前 `POST /tribe/leave` 对族长返回 `2109`（须先解散）；是否需要「转让族长」或「最后一人自动解散」待确认。
4. **冷却范围与共享**：暂定退出/解散后 24h 内该账号既不能创建也不能加入；两者冷却是否共享、是否只限制加入待确认。
5. **`tag` 规则**：配置仅给 `tagLength=4`，暂定必须恰好 4 个字符且不校验唯一；字符集（中文/字母数字）与是否唯一待确认。
6. **`week_no` 与周刷新时区**：暂定 ISO 周序号、周一 04:00（UTC+8）为界；`/tribe/orders` 是否支持 `?week_no=` 查询历史周待确认。
7. **部落订单交付体**：当前客户端 Mock 用 `{"item_id","qty"}` 单物品交付；是否需要一次性多物品 `items[]` 与「只交付需求剩余量」原子校验待确认。
8. **帮收 10% 向下取整为 0**：地块产量过低导致 `floor(yield×0.10)=0` 时，是否仍消耗次数/给 TP/XP，暂定消耗次数并给 TP/XP、`reward.qty=0`，待确认。
9. **帮浇取整规则**：暂定缩短 `max(1, floor(remain_seconds×0.10))`，与阶段 1 剩余时间取整需统一（配置未写明）。
10. **仓库容量口径**：按配置表 `warehouseSlots` 直接作为「部落等级对应总容量」（Lv.2=100、Lv.3=200…），确认是否为累计值而非逐级增量。
11. **`GET /tribe` 未加入返回**：暂定 `code=0 + in_tribe=false`（非错误），若服务端统一用 `2107` 需同步调整大厅页面分支。
12. **通知与红点（S13 / C8）**：本批未落页面；预留 `GET /api/v1/notifications?since_id=&limit=20` → `{items:[{id,type,title,body,created_at,read}],unread_count,next_since_id}` 与 WS 事件 `tribe_aid_received / tribe_guard_started / tribe_guard_expired / tribe_order_refreshed / tribe_order_settled`，待服务端排期时一并评审。

## 7. 客户端本批实现与自测对照

- 页面与 Mock 入口：
  - 弹窗外壳：`ui/stage2/tribe_panel.tscn`（5 页签：部落大厅 / 互助面板 / 成员列表 / 部落仓库 / 部落订单）
  - 预览场景（不接真服务端、不改阶段 1 农场）：`scenes/stage2/tribe_preview.tscn`，左上角可切换「已加入示例 / 未加入示例 / 重置 Mock」
  - 服务门面：`Stage2`（`scripts/stage2/stage2_service.gd`）→ 当前全部转发 `Stage2Mock`（`scripts/stage2/stage2_mock.gd`）；B 批切真实 HTTP 时只改门面。
  - 通用组件 C7：`scripts/stage2/stage2_ui.gd`（次数徽章、进度条、卡片、空态、错误文案、页签样式）；错误码文案 `scripts/stage2/stage2_codes.gd` 与本契约 §5 一致。
  - 跨日刷新：弹窗每 5 秒检查 04:00（UTC+8）日界，跨日后自动重新拉取当前页余额与订单。
- Mock 断言覆盖：帮收/帮浇/守夜次数与重复拒绝（2114/2115/2112）、成员不足 3 人停用（2111）、仓库容量/禁存兵种/不足（2120/2121/2122）、订单交付/满额不足 3 人保留进度（T5 行为）、创建校验/解散冷却（2102/2110）、加入满员/退出冷却（2108/2110）、未加入访问（2107），共 36 项全部通过；模拟点击帮收、踢出、存入、订单交付、创建部落的页面回调共 9 项通过；并在 1280×720 下截取 5 个页签与未加入空态截图检查排版；阶段 1 UI 冒烟回归（staging）仍为 `pass=17 fail=0`。
