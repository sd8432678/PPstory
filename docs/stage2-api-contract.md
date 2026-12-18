# 阶段 2「部落互助」客户端 / 服务端接口契约（定稿）

> 状态：**定稿 v2 + 0.2.2 补充**（已按 `trae/design-stage3` @ `4b1e660` 的 `docs/阶段2-契约裁决.md` v4 补充与 `config/stage2_config.json` **0.2.2** 同步；`release/stage2` 合并后的配置同为 0.2.2；客户端 B 批已切真实 HTTP 并接入 C1/C6）
> 依据：`trae/design-stage3` @ `4b1e660` 的 `config/stage2_config.json` **0.2.2**、`docs/阶段2-开发任务拆分.md`、`docs/阶段2-契约裁决.md`（v2 @ `19b14bb` + v3 @ `945d16a` + v4 @ `4b1e660`）
> 客户端分支：`trae/stage2-client`（A 批页面骨架 + Mock，B 批 C1/C6 + 真实 HTTP）
> 数值与权益一律以 `stage2_config.json` 0.2.2 为准；客户端只展示服务端下发值，不在本地判定结算/发奖。

## 0. 范围与批次

| 批次 | 客户端本批交付 | 接口状态 |
|---|---|---|
| A 批 | 部落大厅、互助面板、成员列表、部落仓库、部落订单 5 个页面骨架（Mock 数据）+ 通用组件 C7 | 本契约 §3 全部接口按 Mock 形状冻结 |
| A 批 | 无真实 HTTP 接入；`Stage2` 服务门面统一走 `Stage2Mock` | §3 为服务端实现依据 |
| B 批（客户端已完成） | `Stage2` 门面切真实 HTTP（信封/幂等键/错误透传）；C1 主界面部落入口 + 红点；C6 农场页守夜 buff / 帮浇与被帮助记录；偷菜 `blocked` 拦截提示 | §4 接口按冻结结构与错误码对接；服务端未上线的 B 批接口（守夜/帮收/帮浇写入、aid-records）客户端按缺省/错误兜底 |

- 阶段 1（`mvp_config.json` 0.5.2）已有接口、字段与错误码保持不变；本阶段只做**加法**（新增 `/tribe/*`、`/tribes/*`、可选字段、21xx 错误码）。
- 本文档中标注 **【B 批冻结】** 的接口约定请求/响应/错误码；客户端 B 批已按此对接，服务端未上线时页面按错误/缺省字段优雅降级。
- 真实 HTTP 联调约定：`Stage2` 复用 `Net`（`Authorization: Bearer`、写接口自动 `Idempotency-Key`、失败重试同一幂等键、`server_time` 校时）；对服务端当前字段做兼容归一化（如 `player.nickname → name`、`daily.xp.limit → cap`、订单 `week_no` / `share_threshold_qty` / `max_member_qty` / `me.qualified` 缺省时由客户端按 0.2.2 口径补齐展示字段，最终结算仍以服务端返回为准）。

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
| `tribe.nameRule.minLength/maxLength/tagLength/unique/tagUnique` | `2 ≤ name 长度 ≤ 8`、名称全局唯一；`tag` 恰 4 个字符（仅中文/英文字母/数字 + 敏感词过滤，**tagUnique=false 不要求唯一**，见 §6.1） |
| `contribution.sources.*` | 接口 `contribution.tp_added`（0.2.2：帮收 15 / 帮浇 10 / 守夜 15 / 部落订单 100 / 成员每日首登 10） |
| `aid.harvest.helperRewardRate / helperRewardMinQty` | `0.10 / 1`（0.2.2：服务端先算好 `reward_preview_qty = max(1, floor(yield × 0.10))` 下发，接口**不暴露 `yield_total`**；作物产量 3–8 时至少给 1，不再出现 0 收益；`2114` 仅表示目标地块当前不可帮收（未成熟/已被收获/今日已被帮收），不消耗次数、不结算；主人 `ownerLossRate=0` 不减产） |
| `aid.water.timeReductionRate` | `0.10`（缩短 `max(1, floor(remain_seconds × 0.10))` 秒且至少保留 1 秒；每地块每日 1 次、不叠加） |
| `aid.guard.durationSeconds / stealBlockChance` | `7200` 秒 / `steal_block_chance=0.50`（替代原 `stolenLossReduction`，语义改为**每次偷窃独立 50% 概率拦截**）；同目标不叠加，只刷新到期时间 |
| `aid.dailyXpCap` | `xp_daily_cap = 30`；超上限仍给 TP，XP 为 0，不报错 |
| `tribeOrders.perWeek/minContributors/minShareForContributor/maxSharePerMember/weekKey` | `per_week / min_contributors=3 / min_share_for_contributor=0.20`（**计入贡献人数的累计门槛，不是奖励分配比例**）/ `max_share_per_member=0.60`（个人累计交付上限）/ `week_start_at`（周次幂等与查询键；`week_no` 仅展示），规则见 §6.2；`minSharePerMember` 自 0.2.0 起废弃 |
| `tribeOrders.rewardRateVsPrice / xpRateVsBase`（0.2.1 起替代已删除的 `rewardMultiplierVsPersonal / xpMultiplierVsPersonal`） | 0.2.1 定稿（0.2.2 未变）：金币奖励 `数量 × 售价 × 2.2`，XP 奖励 `数量 × 作物XP × 1.32`；客户端只展示 `reward_preview.total_coins / total_xp`，不本地计算倍率 |
| `tribeOrders.requirement`（0.2.1 起） | `hash(tribe_id, week_start_at, slot)` 从当前已解锁作物按售价前 3 种选 1 种；数量 `clamp(round_to_5(3000 / 售价), 15, 80)`；单作物；退款按 `items[]` 逐项原路退回（见 §6.5） |
| `warehouse.unlockTribeLevel / slotsPerTribeLevel / logRetentionSeconds / forbiddenItems` | `unlock_tribe_level=2 / capacity 为该等级总容量（Lv.2=100、Lv.3=200…，非逐级增量）/ log_retention_seconds=604800 / forbidden_items=["troops"]` |
| `integration.steal.sameTribeStealable / neighborsExcludeSameTribe` | 同部落偷菜返回 `2124`；`/api/v1/players` 按配置过滤同部落（接口形状不变，但实现需查询+索引+缓存失效，见 §4.3） |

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
- 成员 `online` 为**最近一次登录在 5 分钟内的近似在线**（不是实时在线）；客户端成员页展示为「5 分钟内登录」并注明近似口径，不宣称实时。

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
  "week_start_at": 1797547200000,
  "status": "open",
  "requirements": [
    {"item_id": "wheat", "name": "小麦", "qty": 120, "delivered": 70, "remaining": 50}
  ],
  "progress": {"delivered_qty": 70, "required_qty": 120, "percent": 58, "complete": false},
  "contributors": [
    {"account_id": "acc_23", "name": "阿禾", "delivered_qty": 40, "qualified": true, "ratio": 0.5714},
    {"account_id": "acc_xiaosui", "name": "小穗", "delivered_qty": 24, "qualified": true, "ratio": 0.3429},
    {"account_id": "acc_me", "name": "老白", "delivered_qty": 6, "qualified": false, "ratio": 0.0857}
  ],
  "contributor_count": 2,
  "min_contributors": 3,
  "max_contributors": 5,
  "min_share_for_contributor": 0.2,
  "max_share_per_member": 0.6,
  "share_threshold_qty": 24,
  "max_member_qty": 72,
  "reward_preview": {"total_coins": 660, "total_xp": 110, "tp_on_settlement": 100},
  "me": {"account_id": "acc_me", "contributed": true, "qualified": false, "delivered_qty": 6, "share": 0.0857},
  "can_deliver": true,
  "settlement_block_reason": "",
  "settled_at": 0,
  "allocations": []
}
```

- `week_no` 仅用于展示；**`week_start_at` 为该周周一 04:00（UTC+8）的毫秒时间戳**，是周次唯一索引与查询键。
- `status ∈ {"open","settled","voided","expired"}`（v2 已移除 `pending_contributors`）：
  - `open`：进行中，可交付；
  - `settled`：已结算；
  - `voided`：兜底态——成员交付后退出/被踢导致达标人数跌破 3 人时，周结算作废并**原路退回**已交付物品；`expired`：兼容旧口径的过期态。
- 60% 个人上限让「交满 100% 但计入贡献人数不足 3 人」在定稿口径下不可达（`pending_contributors` 已删除）；`can_deliver` 只由三件事决定：个人上限、库存、剩余需求。
- `share_threshold_qty = ceil(min_share_for_contributor × 总需求)`：成员**累计**交付达到该值才计入贡献人数并参与分配；未达门槛者仍占需求但不计入人数、不参与分配。`contributor_count` 只统计 `qualified=true` 的成员；`max_contributors` 固定为 **5**。
- `max_member_qty = floor(max_share_per_member × 总需求)`：单成员累计交付上限，超过返回 `2120`；`min_share_for_contributor=0.20` 是**计入人数门槛**，不是奖励分配比例。
- `contributors[].ratio` / `me.share` 为占「已交付总量」比例（`delivered_ratio` 口径）。
- 已结算订单 `status="settled"`，`settled_at` 非 0，`allocations` 形状：

```json
{
  "account_id": "acc_me",
  "name": "老白",
  "delivered_qty": 24,
  "ratio": 0.3,
  "reward_coins": 264,
  "reward_xp": 39
}
```

- `allocations[].ratio` 为「该成员累计交付 / 达标成员累计交付之和」；`reward_coins / reward_xp` 按该比例向下取整，合计不超过 `reward_preview` 总额；未达门槛者不出现在 `allocations`。定稿示例 T6：4 人 `3:3:2:2`（如 80 件需求交 24/24/16/16，门槛 16）；T6b：5 人 `2:2:2:2:2`；T6c `1:1:1:1:6` 为无效用例（前 4 次交付低于 20% 门槛，且 60% 已是个人上限，返回 `2116`/`2120`）。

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
- 定稿：`GET /tribe` 未加入返回 `code=0 + in_tribe=false`（不是错误）；`2107` 只用于「已加入但数据缺失」。
- 定稿：退出与解散共用同一枚 24h 冷却，期间既不能创建也不能加入；`cooldown.scope` 固定为 `"leave"`。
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
  - `name` 去首尾空白后长度 2–8，且**全局唯一**；`tag` 去首尾空白后**恰为 4 个字符（按字素，中文算 1）**，仅允许中文、英文字母、数字，含敏感词过滤；**tag 不要求唯一**（`tagUnique=false`）。客户端同步做相同格式校验。
  - 扣除 `createCostCoins=3000`，检查 `createMinLevel=5` 与共享冷却；金币不足沿用阶段 1 的 `1008`。
- 响应 `data`：

```json
{
  "tribe": { "...Tribe（Lv.1，member_count=1，active=false，my_role=leader）..." },
  "player": {"id": "acc_me", "name": "老白", "level": 6, "coins": 2200, "exp": 620}
}
```

- 错误码：`2102` 名称/标签不合法、`2103` 名称已被占用、`2104` 等级不足、`1008` 金币不足（沿用阶段 1，`2105` 已废弃）、`2106` 已在部落、`2110` 冷却中（`data.cooldown` 同 §3.1）。

#### POST `/api/v1/tribes/{tribe_id}/join` — 加入部落

- 批次：A（S3）· 客户端页面：部落大厅（未加入）
- 请求：`{}`（`tribe_id` 在路径）
- 规则：等级 ≥ `joinMinLevel=3`、人数 < 10、未在部落、不在冷却。
- 响应 `data`：`{"tribe": {...Tribe（my_role="member"）...}, "player": {...}}`
- 错误码：`2101` 部落不存在、`2104` 等级不足、`2106` 已在部落、`2108` 人数已满、`2110` 冷却中。

#### POST `/api/v1/tribe/leave` — 退出部落

- 批次：A（S3）· 客户端页面：部落大厅（已加入·成员）
- 请求：`{}`
- 定稿规则：
  - 普通成员退出后进入 24h 冷却，返回 `dissolved=false`；
  - 族长**不能直接退出**（多人部落返回 `2109`，需先 `POST /tribe/transfer` 转让族长或解散）；
  - **唯一成员退出 = 自动解散**，返回 `dissolved=true`；
  - 退出与解散共用同一枚 24h 冷却，`cooldown.scope` 固定为 `"leave"`。
- 响应 `data`：

```json
{"in_tribe": false, "dissolved": false, "cooldown": {"active": true, "scope": "leave", "expires_at": 1797646400000, "remaining_seconds": 86400}}
```

- 错误码：`2107` 未加入、`2109` 族长在多人部落直接退出。

#### POST `/api/v1/tribe/disband` — 解散部落

- 批次：A（S3）· 客户端页面：部落大厅（已加入·族长）
- 请求：`{}`；仅族长可调用；解散后族长进入 24h 冷却（`scope="leave"`，与退出共享）。
- 响应 `data`：`{"in_tribe": false, "dissolved": true, "cooldown": {...}}`
- 错误码：`2107`、`2109`（非族长）。

#### POST `/api/v1/tribe/transfer` — 转让族长（定稿新增）

- 批次：A（S3）· 客户端页面：成员列表（族长操作）
- 请求：`{"account_id": "acc_ahe"}` + `Idempotency-Key`
- 规则：仅当前族长可调用；目标须为本部落其他成员；成功后原族长变为普通成员、目标变为族长。
- 响应 `data`：

```json
{
  "tribe": { "...Tribe（my_role=\"member\"；新族长 my_role=\"leader\"）..." },
  "new_leader": {"account_id": "acc_ahe", "name": "阿禾"}
}
```

- 错误码：`2107` 未加入、`2109` 非族长或转让给自己、`1004` 目标成员不存在。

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
        "steal_block_chance": 0.5
      },
      "plots": [
        {
          "plot_index": 4,
          "crop_id": "wheat",
          "crop_name": "小麦",
          "state": "ripe",
          "ripe_at": 0,
          "remain_seconds": 0,
          "reward_preview_qty": 2,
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
          "reward_preview_qty": 1,
          "harvested_today": false,
          "watered_today": false
        }
      ]
    }
  ]
}
```

- `plots[].state` 沿用阶段 1 枚举 `empty | growing | ripe`（配置 `aid.harvest.targetState="mature_plot"` 在接口中映射为 `ripe`）；客户端按 `ripe` 显示可帮收、`growing` 显示可帮浇。
- **v2 定稿 + 0.2.2（v4）：任何接口都不下发 `yield_total`**；只下发服务端算好的 `reward_preview_qty = max(1, floor(yield × 0.10))`（`helperRewardMinQty=1`），客户端只展示「我能拿多少」。产量 3–8 时红利至少 1，不再出现 0 收益按钮；目标地块当前不可帮收时按钮置灰并提示「当前不可帮收」，服务端返回 `2114`。
- `plots[].ripe_at` 为成熟时间（毫秒），`remain_seconds` 为服务端算好的剩余秒数；`harvested_today / watered_today` 为该成员地块今日是否已被互助过（每地块每日 1 次，日志表为权威）。
- `active=false`（成员 < 3）时仍返回 `daily` 与 `targets`，客户端置灰全部操作按钮并提示；操作接口返回 `2111`。
- 错误码：`2107` 未加入。

#### POST `/api/v1/tribe/aid/harvest` — 帮收 **【B 批冻结】**

- 批次：**B**（S6，依赖阶段 1 地块状态机）· 客户端 A 批仅 Mock 调通页面；契约此时冻结
- 请求：`{"target_account_id": "acc_23", "plot_index": 4}` + `Idempotency-Key`
- 规则：目标为同部落其他成员；地块 `state="ripe"` 且当日未被帮收；帮助者获得 `reward_preview_qty`（即 `max(1, floor(yield × 0.10))`，0.2.2）的作物，主人收获量不变（`ownerLossRate=0`）；写日志 + TP **+15**（0.2.2 由 10 调为 15）+ XP（受每日 30 上限约束，超限 XP=0 仍给 TP）。
- v4 定稿（0.2.2）：帮收红利下限 1，`floor(yield × 0.10)` 恒为 0 的问题已修复，不再因产量过低返回 `2114`；**目标地块当前不可帮收**（未成熟 / 已被收获 / 今日已被帮收）时**不消耗次数、不写日志、不给 TP/XP、不结算**，直接返回 **`2114`**「这块地现在不能帮收」（原 `2118` **废弃、不复用**）；次数扣减在目标地块可用校验通过后原子执行。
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

- 错误码：`2107` 未加入、`2111` 互助未激活（<3 人）、`2112` 今日帮收次数用完、`2113` 目标无效（非本部落/自己/不存在）、`2114` 目标地块当前不可帮收（未成熟/已被收获/今日已被帮收；幂等键重放不重复结算）。

#### POST `/api/v1/tribe/aid/water` — 帮浇 **【B 批冻结】**

- 批次：**B**（S7，依赖阶段 1 地块状态机）· 客户端 A 批仅 Mock
- 请求：`{"target_account_id": "acc_23", "plot_index": 5}` + `Idempotency-Key`
- 规则：目标地块 `state="growing"`；每地块每日 1 次，第 2 次返回 `2115`；不叠加；定稿取整：`time_reduction_seconds = max(1, floor(remain_seconds × 0.10))`，缩短后的 `ripe_at` 不得早于当前时间（`new_remain_seconds ≥ 1`），与阶段 1 秒级整数时间戳一致。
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
- 规则：给同部落成员农场挂 2 小时守夜（`steal_block_chance=0.50`，语义为**每次偷窃独立 50% 概率拦截**，不是数值减半）；同一目标不叠加，只刷新为「本次时间 + 2 小时」（`refreshed=true`）；受每日守夜次数限制；TP +15、XP +3。
- 响应 `data`（v2 增加 `blocked`；守夜写入本身不拦截，固定 `blocked=false`，即使被拦截也是 `code=0` 成功响应，见 §4.2）：

```json
{
  "action": "guard",
  "target_account_id": "acc_xiaosui",
  "guard": {
    "active": true,
    "expires_at": 1797567200000,
    "remaining_seconds": 7200,
    "duration_seconds": 7200,
    "steal_block_chance": 0.5
  },
  "blocked": false,
  "refreshed": false,
  "contribution": {"tp_added": 15, "tp_total": 1485},
  "xp": {"granted": 3, "daily_used": 10, "daily_cap": 30},
  "daily": {"used": 1, "limit": 1},
  "message": "守夜已生效：2 小时内每次被偷 50% 概率拦截（+15 TP，+3 经验）"
}
```

- 错误码：`2107`、`2111`、`2112`（次数用完或等级未解锁 `limit=0`）、`2113`。
- 守夜对偷菜结算的拦截属于 **B 批**（S9），见 §4.2。

### 3.3 部落订单

#### GET `/api/v1/tribe/orders` — 部落订单（本周 / 历史周查询）

- 批次：A（S10/S11）· 客户端页面：部落订单
- 查询参数（可选）：`?week_start_at=1797547200000`（该周周一 04:00 UTC+8 的毫秒时间戳；不传为当前周）
- 响应 `data`：

```json
{
  "week_no": 51,
  "week_start_at": 1797547200000,
  "refresh_weekday": 1,
  "refresh_hour": 4,
  "per_week": 3,
  "min_contributors": 3,
  "max_contributors": 5,
  "min_share_for_contributor": 0.2,
  "max_share_per_member": 0.6,
  "history_weeks": 4,
  "slot_exempt": true,
  "next_refresh_at": 1797782400000,
  "orders": [ { "...TribeOrder..." } ]
}
```

- v2 刷新规则：每周一 04:00（UTC+8）绝对时点，按 **`(tribe_id, week_start_at)`** 幂等生成（唯一索引与查询键改为 `week_start_at`，`week_no` 只用于展示）；`week_no` 为 ISO-8601 周序号仅作展示，`week_start_at` 为该周周一 04:00（UTC+8）的毫秒时间戳；支持 `?week_start_at=` 查询，**只保留最近 4 周**，更早或未命中的周返回空数组 `orders=[]`（`code=0`）。`tribeOrdersPerWeek` 随部落等级即时变化（Lv.4–5 为 4 单）；不占个人 3 个订单槽。
- `min_share_for_contributor=0.2` 为计入贡献人数的累计门槛，客户端仅用于提示「每人至少交多少」，不参与本地分配计算；`max_share_per_member=0.6` 为单成员累计交付上限。
- 错误码：`2107` 未加入。

#### POST `/api/v1/tribe/orders/{order_id}/deliver` — 交付部落订单

- 批次：A（S11）· 客户端页面：部落订单
- **定稿请求体（批量 `items[]`）**：

```json
{"items": [{"item_id": "wheat", "qty": 24}]}
```

  - 另带 `Idempotency-Key`；`items` 非空，每项 `qty` 为正整数，同一 `item_id` 不得重复出现（合并为一项）；`item_id` 必须在订单需求内，否则 `1001`。
  - 一次请求内**原子校验**「请求总量 ≤ 当前剩余需求」、「请求总量 ≥ 单次交付下限」与「个人累计交付 ≤ 60% 总需求」；任一失败整单不扣物品、不改进度。
- v2 定稿规则：
  - 单次交付下限 = `min(ceil(20% × 总需求), 当前剩余需求)`；低于下限返回 `2116`；超过剩余需求返回 `2117`（**不做静默截断**）；背包不足返回 `1006`。
  - 计入贡献人数：该成员**累计**交付 ≥ `ceil(20% × 总需求)`；未达门槛者仍占需求但不计入人数、不参与分配。最大贡献人数 **5 人**：新成员本次交付后将达到计入门槛且已有 5 人达标时返回 `2119`（不再计入）。
  - **个人累计交付上限 = `floor(60% × 总需求)`**：超过返回 **`2120`**「个人累计交付已达总需求 60% 上限，需要其他成员参与」；该上限使「满额不足 3 人」在定稿口径下不可达，`pending_contributors` 已删除。
  - `can_deliver` 只由三件事决定：个人上限、库存、剩余需求。
  - 需求交满且计入贡献人数 ≥ 3 → 立即结算：按**达标成员累计交付量占比**分配 `reward_preview.total_coins / total_xp`（向下取整，合计 ≤ 总额），未达门槛者不分；部落 TP +100；`status="settled"`。
  - 兜底：`voided` 保留——成员交付后退出/被踢导致达标人数跌破 3 人时，周结算（下周一 04:00）作废并**原路退回**已交付物品（写退款事务）。
  - 测试口径：T6 = 4 人 `3:3:2:2`（全部达标）；T6b = 5 人 `2:2:2:2:2`；T6c = `1:1:1:1:6` 必须被拒（前 4 次交付低于 20% 门槛返回 `2116`，60% 已是个人上限返回 `2120`）。
- 响应 `data`：

```json
{
  "order": { "...TribeOrder（更新后的完整视图，含 max_contributors=5、max_share_per_member=0.6）..." },
  "settlement_block_reason": "",
  "contributor_count": 3,
  "max_contributors": 5,
  "message": "已交付 小麦 ×24（进度 94/120）"
}
```

- 响应同时带回 `settlement_block_reason`、`contributor_count`、`max_contributors=5`；`order` 内同名字段保持一致。
- 错误码：`2107` 未加入、`1001` 请求体/物品/数量格式非法、`1004` 订单不存在、`1006` 背包物品不足、`2116` 单次交付量低于下限、`2117` 交付量超过剩余需求、`2119` 贡献人数已达上限 5 人、`2120` 个人累计交付已达 60% 上限、`2121` 订单已结算或已作废（状态机保护）。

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

- 仓库按部落等级：`warehouseSlots` 是该等级的**总容量**（Lv.2 = 100 格、Lv.3 = 200 格、Lv.4 = 300 格、Lv.5 = 400 格，不是逐级增量）；TP 只增不减，不存在缩容溢出；Lv.1 `unlocked=false, capacity=0, items=[]`。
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

- 错误码：`2107`、`2125` 仓库未解锁（部落 Lv.<2）、`2126` 容量不足（`data:{capacity,used,remaining}`，原 2120 顺延）、`2127` 禁止存入该类物品（兵种，T8，原 2121 顺延）、`2123` 数量无效、`1006` 背包物品不足。

#### POST `/api/v1/tribe/warehouse/withdraw` — 取出

- 批次：A（S12）· 客户端页面：部落仓库
- 请求：`{"item_id": "wheat", "qty": 10}` + `Idempotency-Key`
- 响应 `data` 同存入结构（`action="withdraw"`，数量与余额为操作后的值）。
- 错误码：`2107`、`2125`、`2122` 仓库中该物品不足、`2123` 数量无效。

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
- **错误码冻结**：`2107 / 2111 / 2112 / 2113 / 2114 / 2115`（0.2.2 起 `2114` 表示目标地块当前不可帮收；`2118` 已废弃不复用）。

### 4.2 守夜接入偷菜结算（S9）

- 复用阶段 1 现有偷菜接口 `POST /api/v1/farms/{account_id}/steal`，**不新增接口**，仅在同一结算路径上应用守夜 buff。
- **v2 定稿：守夜 = 每次偷窃独立 50% 概率拦截，不是数值减半**（阶段 1 单次 `steal_per_visit=1`，`floor(1×0.5)=0` 会变成完全免疫且写 0 收益流水，已废弃该实现）：
  - 目标农场存在生效守夜（`guard.active=true && guard.expires_at > now`）时，每次偷窃独立按 `steal_block_chance=0.50` 判定：
    - **拦截（50%）**：本次偷窃失败；**不写防守方被偷流水、不占防守方冷却**；**消耗攻击方当日偷窃次数**；响应为成功信封 **`code=0`、`blocked=true`、`loot=null`**（拦截不是攻击者的操作错误，不返回错误码）。
    - **通过（50%）**：按阶段 1 原规则结算，数量不变（1 单位）。
  - 与阶段 1 偷菜结算必须同一条路径；无守夜时行为与阶段 1 完全一致。守夜响应（含 `blocked`）不弹错误提示，客户端按 `blocked` 展示「被守夜拦截」。
- 响应结构在阶段 1 偷菜响应上增加 `blocked`（bool）与 `loot`（未拦截时沿用原掉落，拦截时为 `null`）；`stolen_qty` 等原字段无守夜时保持兼容。

### 4.3 同部落偷菜拒绝与邻居过滤（S14）

- `POST /api/v1/farms/{account_id}/steal`：当目标账号与自己同部落且配置 `integration.steal.sameTribeStealable=false` 时，返回业务错误码 **`2124`**（「同部落成员之间不可偷菜」），不扣任何资源。**【B 批冻结】**
- `GET /api/v1/players`（邻居推荐）：接口路径、字段与排序不变；**v2 撤回「只切配置」说法**——候选查询需加入 `WHERE (a.tribe_id IS NULL OR a.tribe_id <> :my_tribe_id)`，补索引 `tribe_member(tribe_id, player_id)`、`account(tribe_id)`，`/players` 缓存键包含 `tribe_id`，并在加入、退出、踢人、解散四个事件失效缓存（失效失败按「宁可多推同部落也不报错」兜底，下一轮自愈）；四个事件各跑一次回归。客户端不感知（无需改代码）。**【B 批冻结】**

### 4.4 农场页守夜 buff / 被帮助记录（C6）

- 阶段 1 现有 `GET /api/v1/farms/{account_id}` 响应**新增可选字段**（向后兼容，缺省视为无守夜）：

```json
{
  "guard": {
    "active": true,
    "expires_at": 1797567200000,
    "remaining_seconds": 5400,
    "duration_seconds": 7200,
    "steal_block_chance": 0.5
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

- 用途：C6 在农场页显示「守夜中」角标 + 剩余时间（倒计时以 `server_time` 校准），以及被帮收/帮浇记录。
- **B 批客户端实现**：`Protocol.farm` 透传 `guard`（缺省视为未守夜）；农场顶栏展示「守夜中 · 剩余时间 · 每次被偷/偷窃 50% 概率拦截」，邻居农场同样显示对方守夜状态；我的农场加载时请求 `GET /farms/me/aid-records?limit=20`，展示被帮收/帮浇次数与最近记录（接口不可用时隐藏，不影响阶段 1）。偷菜响应 `blocked=true` 时提示「偷菜被守夜拦截」且不按成功偷菜文案展示。

### 4.5 主界面入口（C1）

- 纯客户端 B 批任务（农场主界面按钮 + 红点），无新增接口。
- **B 批客户端实现**：主界面顶栏新增「部落」按钮，点击打开 `ui/stage2/tribe_panel.tscn`（5 页签）；有可交付部落订单时按钮显示红点，打开部落面板后清除；不改变阶段 1 既有按钮/布局与冒烟检查。A 批的独立 Mock 预览场景 `scenes/stage2/tribe_preview.tscn` 保留用于离线自测。

## 5. 错误码表

通用码沿用阶段 1；21xx 为阶段 2 新增域错误码（已按 `docs/阶段2-契约裁决.md` v2 @ `19b14bb` 同步）。业务失败统一 HTTP 200 + 信封 `code != 0`；`1002` 可同时配合 HTTP 401；守夜拦截走 `code=0` 成功响应。

> v2 错误码调整说明：
> - `2105`（金币不足）删除，所有余额不足沿用阶段 1 **`1008`**；
> - `2114` 合并用于「**目标地块当前不可帮收**（未成熟 / 已被收获 / 今日已被帮收）」；0.2.2 起帮收红利下限为 1，不再有「产量过低红利为 0」分支；
> - `2118` **废弃，不得使用**（历史 Mock 兼容已移除）；
> - `2120` 定义为**个人累计交付已达 60% 上限**、`2121` 定义为**订单已结算或已作废**；原仓库语义顺延为 **`2126` 仓库容量不足**、**`2127` 禁止存入该类物品**（`2122/2123/2125` 不变）；
> - 交付物品不足沿用 `1006`、订单不存在 `1004`、参数非法 `1001`。

| code | 名称 | 触发条件 | `data` 补充 |
|---|---|---|---|
| 1001 | 请求参数有误 | 缺字段、类型错误、非法路径、交付 items 格式非法/物品不在需求内 | 无 |
| 1002 | 登录失效 | token 过期/无效 | 无 |
| 1004 | 资源不存在 | 订单/成员/记录等不存在（含踢出不存在的成员、转让目标不存在） | 无 |
| 1005 | 当前状态不允许该操作 | 阶段 1 通用状态保护（阶段 2 订单状态保护用 `2121`） | 无 |
| 1006 | 物品不足 | 存仓或交付时背包该物品不足 | 无 |
| 1007 | 操作太频繁 | 网关/全局频控 | 无 |
| 1008 | 金币不足 | 沿用阶段 1；覆盖创建部落等所有扣费（`2105` 已废弃） | 无 |
| 1500 | 服务端错误 | 未捕获异常/存储失败 | 无 |
| 2101 | 部落不存在或已解散 | 加入/查看不存在的部落 | 无 |
| 2102 | 部落名称或标签不合法 | 名称长度不在 2–8，或标签非恰 4 位中文/英文字母/数字/含敏感词 | 无 |
| 2103 | 部落名称已占用 | 创建名称重名（tag 不要求唯一） | 无 |
| 2104 | 等级不足 | 创建 < Lv.5 / 加入 < Lv.3 | 无 |
| 2106 | 已在部落中 | 已加入时再创建/加入 | 无 |
| 2107 | 未加入部落 | 未加入时访问成员/互助/订单/仓库/退出/转让；`GET /tribe` 的 2107 仅表示已加入但数据缺失 | 无 |
| 2108 | 部落人数已满 | 加入时人数 ≥ 10 | 无 |
| 2109 | 权限不足 / 族长不能直接退出 | 非族长踢人/解散/转让、族长在多人部落直接退出、踢自己、转让给自己 | 无 |
| 2110 | 操作冷却中 | 退出/解散后 24h 内创建或加入（同一枚冷却，scope 固定 `leave`） | `cooldown:{scope,expires_at,remaining_seconds}` |
| 2111 | 互助未激活 | 成员数 < 3 时发起帮收/帮浇/守夜 | 无 |
| 2112 | 今日次数已用完 | 当日次数用尽或该玩法未解锁（`limit=0`） | `limit/used`（可选） |
| 2113 | 互助目标无效 | 非本部落成员、对自己、目标不存在 | 无 |
| 2114 | 目标地块当前不可帮收（未成熟 / 已被收获 / 今日已被帮收） | 帮收目标地块当前不可帮收；不消耗次数、不结算、不写日志（0.2.2 起红利 `max(1, floor(产量×10%))` 恒 ≥ 1） | 无 |
| 2115 | 该地块今日已浇水 | 同地块当天第 2 次帮浇（T3） | 无 |
| 2116 | 单次交付量低于下限 | 交付总量 < `min(ceil(20% 总需求), 当前剩余需求)` | `min_delivery` |
| 2117 | 交付量超过剩余需求 | 任一项或总量超过剩余需求（直接拒绝，不静默截断） | `remaining` |
| 2118 | **已废弃** | 不得使用（帮收不可帮收改用 2114） | — |
| 2119 | 贡献人数已达上限 5 人 | 新成员交付后将达到计入门槛且已有 5 人达标，拒绝再计入 | 无 |
| 2120 | 个人累计交付已达 60% 上限 | 该成员累计交付 + 本次 > `floor(60% × 总需求)`；需其他成员参与 | `max_share_per_member`,`max_qty` |
| 2121 | 订单已结算或已作废 | 交付已结算/已作废/已过期的订单（状态机保护） | 无 |
| 2122 | 仓库物品不足 | 取出数量 > 仓库现有 | `available` |
| 2123 | 存取数量无效 | qty ≤ 0 或非整数 | 无 |
| 2124 | 同部落成员不可偷菜 | 偷菜目标与自己同部落（B 批冻结） | 无 |
| 2125 | 仓库未解锁 | 部落 Lv.<2 时存取 | `unlock_tribe_level` |
| 2126 | 仓库容量不足 | 存入后 used > capacity（原 2120 顺延） | `capacity/used/remaining` |
| 2127 | 仓库禁止存入该物品 | 物品属于 `forbidden_items`（兵种，T8，原 2121 顺延） | `item_id` |

## 6. 定稿口径（v2 · 8 条冲突裁决）

> 依据：`trae/design-stage3` @ `4b1e660` 的 `docs/阶段2-契约裁决.md`（v2 @ `19b14bb` + v3 @ `945d16a` + v4 @ `4b1e660`）与 `config/stage2_config.json` **0.2.2**；阶段 1 `mvp_config.json` 0.5.2 未改动。Mock、真实 HTTP 适配与本契约已同步；无待确认项。

### 6.1 八条冲突最终口径

| # | 议题 | 定稿口径 |
|---|---|---|
| 1 | 守夜语义 | **改为概率拦截，不是数值减半**：守夜期间对目标农场的每次偷窃独立按 `steal_block_chance=0.5` 判定。拦截时本次偷窃失败，不写防守方被偷流水、不占防守方冷却，但**消耗攻击方当日偷窃次数**，响应 `code=0, blocked=true, loot=null`（拦截是成功响应，不是错误码）；通过时按阶段 1 原规则结算（数量不变）。配置字段 `aid.guard.stealBlockChance=0.5` 替代 `stolenLossReduction`（语义已变）。 |
| 2 | 满额不足 3 人 | **个人累计交付上限 = `maxSharePerMember=0.60`**（API `max_share_per_member=0.6`），超过返回 `2120`「个人交付已达上限，需要其他成员参与」；60% 上限让「满额不足 3 人」在定稿口径下不可达，**删除 `pending_contributors`**，不采用补位接口或少量超额；`can_deliver` 只由个人上限、库存、剩余需求决定。保留 `voided` 作为兜底：成员交付后退出/被踢导致达标人数跌破 3 人时，周结算作废并**原路退回**已交付物品。 |
| 3 | 不下发产量 | **任何接口都不返回 `yield_total`**；只下发服务端算好的 `reward_preview_qty = max(1, floor(yield × 0.10))`（0.2.2 下限 1），客户端只展示「我能拿多少」；目标地块当前不可帮收时按钮置灰并提示「当前不可帮收」。 |
| 4 | 命名统一 | 配置 `minSharePerMember` → **`minShareForContributor`**（0.20，计入贡献人数的累计门槛）；新增 **`maxSharePerMember`**（0.60，个人累计交付上限）；API 同步为 `min_share_for_contributor` 与 `max_share_per_member`。`minSharePerMember` 自 0.2.0 起废弃（破坏性改名，客户端映射表已同步）。它不是展示字段，也不是奖励分配比例。 |
| 5 | `tag` 规则 | 部落名全局唯一；**tag 不要求唯一**（`tagUnique=false`），只校验「恰好 4 字符 + 中文/英文字母/数字 + 敏感词」。tag 仅用于界面展示，不参与结算/查询。 |
| 6 | 周次幂等键 | **改用 `week_start_at`**（该周周一 04:00 UTC+8 的毫秒时间戳）；唯一索引 `(tribe_id, week_start_at)`；查询 `GET /api/v1/tribe/orders?week_start_at=`；`week_no` 仅展示。历史查询仍只保留最近 4 周，更早返回空数组。 |
| 7 | 帮收不可帮收 | 改用 **`2114`**：目标地块当前不可帮收（未成熟/已被收获/今日已被帮收）时不扣次数、不结算、不写日志；0.2.2 起帮收红利改为 `max(1, floor(产量×10%))`（不再出现 0 收益），`2114` 语义同步改为「目标地块当前不可帮收」；原 **`2118` 废弃，不复用**。 |
| 8 | 金币不足 | 沿用阶段 1 **`1008`**；删除新增的 `2105`；创建部落扣 3,000 币失败也返回 `1008`。 |

### 6.2 订单贡献、上限与分配口径

- **门槛 ≠ 分配比例**：`min_share_for_contributor=0.20` 只决定谁计入贡献人数（累计交付 ≥ `ceil(20% × 总需求)`），奖励按**达标成员的累计交付量占比**分配；`allocations[].ratio = 该达标成员累计交付 / 达标成员累计交付之和`，金币/经验向下取整且合计 ≤ 总额；未达门槛者仍占需求但不计入人数、不参与分配。
- **单次下限**：`min(ceil(20% × 总需求), 当前剩余需求)`，低于返回 `2116`；超过剩余需求返回 `2117`（不静默截断）。
- **个人上限**：`max_member_qty = floor(60% × 总需求)`，单成员累计交付超过返回 `2120`；`max_contributors=5`，第 6 位新成员若本次交付后将达标返回 `2119`。
- **状态机**：`open → settled`（交满且计入贡献人数 ≥ 3）；`voided` 仅作为成员退出/被踢导致周结算跌破 3 人的兜底（作废 + 原路退回）；`pending_contributors` 已移除；交付已结算/已作废/已过期返回 `2121`。
- **T6 系列**：T6 `3:3:2:2`（4 人，达标结算）；T6b `2:2:2:2:2`（5 人，达标结算）；T6c `1:1:1:1:6` 必须被拒（前 4 次低于 20% 门槛返回 `2116`，60% 为个人上限返回 `2120`）。

### 6.3 同部落过滤（S14 更正）

- v1「改 `excludeSameTribe` 一个布尔值即可」的判断错误：0.5.3 候选查询没有 `tribe` 维度，只切配置会得到永远为 `true` 的无效过滤器。
- v2 真正改动面：`/players` 候选集加 `WHERE (a.tribe_id IS NULL OR a.tribe_id <> :my_tribe_id)`（未加入部落时条件恒真）；补索引 `tribe_member(tribe_id, player_id)`、`account(tribe_id)`；`/players` 缓存键包含 `tribe_id`；加入/退出/踢人/解散四个事件都要失效缓存（失效失败按「宁可多推同部落也不报错」兜底，下一轮自愈）；四个事件各跑一次回归。接口形状不变，客户端不感知。已并入 B 批 S14。

### 6.4 沿用 v1 仍有效的结论

- 新增 `POST /api/v1/tribe/transfer`；族长不能直接退出（`2109`）；唯一成员退出 = 自动解散（`dissolved=true`）。
- 退出与解散共用 24h 冷却，`cooldown.scope` 固定 `leave`；`GET /tribe` 未加入返回 `code=0 + in_tribe=false`（`2107` 仅用于已加入但数据缺失）。
- 帮浇 `max(1, floor(remain_seconds × 0.10))` 且至少保留 1 秒；帮收 `max(1, floor(产量 × 10%))`（0.2.2 下限 1）、主人不减产；互助 XP 日上限 30，超限仍给 TP。
- 仓库容量为等级总容量（Lv.2=100/Lv.3=200…）；订单 2.2 倍奖励、3 人门槛、批量 `items[]` 原子交付；通知接口与 WS 事件形状保留、B 批排期；`stage2_config.json` 0.2.2 与 `mvp_config.json` 0.5.2。


### 6.5 v3 补充：部落订单需求生成与退款（0.2.1 引入，0.2.2 沿用）

- 需求生成：`hash(tribe_id, week_start_at, slot)` 从当前已解锁作物按售价取前 3 种中选 1 种；数量 `clamp(round_to_5(3000 / 售价), 15, 80)`；一单只要求一种作物（`items[]` 仍为批量接口形状）。
- 奖励：金币 `数量 × 售价 × 2.2`；XP `数量 × 作物XP × 1.32`。配置删除 `rewardMultiplierVsPersonal` / `xpMultiplierVsPersonal`，改用 `rewardRateVsPrice=2.2`、`xpRateVsBase=1.32`。
- 退款：成员退出/被踢导致周结算达标人数跌破 3 人时订单 `voided`，按 `items[]` 逐项原路退回已交付物品（实现必须遍历 `items[]`，不能写死取第一项）。
- 上线前验证：同一 `(tribe_id, week_start_at)` 重放生成任务，订单集合完全一致；单物品订单作废退款数量与交付记录一致，需求改为两项时退款仍正确。


### 6.6 v4 补充：帮收红利下限 1 与 TP 节奏（0.2.2）

- 问题：六种作物单块产量 3/4/5/6/8/8，`floor(产量 × 10%)` 恒为 0，帮收永远拿不到作物并返回 `2114`，Lv2/Lv3 的 TP 来源被卡死。
- 红利公式：`reward_preview_qty = max(helperRewardMinQty, floor(yield × helperRewardRate)) = max(1, floor(yield × 0.10))`（`helperRewardMinQty=1`），不改动作物产量、售价、经验与阶段 1 配置；接口仍不下发 `yield_total`。
- `2114` 语义：改为**目标地块当前不可帮收**（未成熟 / 已被收获 / 今日已被帮收），返回时仍不消耗次数、不结算、不写日志、不给 TP/XP；`2118` 继续废弃不复用。客户端 2114 文案同步为「这块地现在不能帮收」，不可帮收按钮文案为「当前不可帮收」。
- TP 来源：帮收 `harvestAid` 10 → **15**；成员每日首登 `memberDailyFirstLogin` 5 → **10**；帮浇 10 / 守夜 15 / 部落订单 100 不变，Lv1–Lv5 门槛 0/400/1200/3000/6000 不变。
- 阶段 1 零改动：`mvp_config.json` 0.5.2 不变，产量、售价、经验、订单数量与偷菜参数均未动。

## 7. 客户端本批实现与自测对照

- 页面与 Mock 入口：
  - 弹窗外壳：`ui/stage2/tribe_panel.tscn`（5 页签：部落大厅 / 互助面板 / 成员列表 / 部落仓库 / 部落订单）
  - 预览场景（不接真服务端、不改阶段 1 农场）：`scenes/stage2/tribe_preview.tscn`，左上角可切换「已加入示例 / 未加入示例 / 重置 Mock」
  - 服务门面：`Stage2`（`scripts/stage2/stage2_service.gd`）默认走真实 HTTP（复用 `Net.api_request`：Bearer 认证、写接口幂等键与重试、信封/错误透传，并对服务端字段做归一化）；`Stage2Mock`（`scripts/stage2/stage2_mock.gd`）保留为离线/预览自测后端（`set_mock_scenario` 开启）。
  - HTTP 接口映射：`GET /tribe`、`GET /tribes`、`POST /tribe/create`、`POST /tribes/{id}/join`、`POST /tribe/leave`、`POST /tribe/disband`、`POST /tribe/transfer`、`GET /tribe/members`（外层 `tribe`/`members`，成员 `online` 5 分钟近似）、`GET /tribe/aid`、`POST /tribe/aid/{harvest,water,guard}`、`GET /tribe/orders`、`POST /tribe/orders/{id}/deliver`、`GET /tribe/warehouse`、`POST /tribe/warehouse/{deposit,withdraw}`、`GET /tribe/warehouse/logs`；C6 额外使用 `GET /farms/me/aid-records` 与农场响应 `guard`。
  - C1：农场顶栏「部落」按钮打开部落面板；有可交付订单时显示红点，打开后清除。
  - C6：农场顶栏展示守夜倒计时与拦截概率（我的农场/邻居农场），我的农场展示被帮收/帮浇记录；偷菜 `blocked=true` 展示「被守夜拦截」。
  - 通用组件 C7：`scripts/stage2/stage2_ui.gd`（次数徽章、进度条、卡片、空态、错误文案、页签样式）；错误码文案 `scripts/stage2/stage2_codes.gd` 与本契约 §5 一致。
  - 跨日刷新：弹窗每 5 秒检查 04:00（UTC+8）日界，跨日后自动重新拉取当前页余额与订单。
- v2 同步自测（`docs/阶段2-契约裁决.md` v2 @ `19b14bb` / config 0.2.0）：73 项 Mock 断言全部通过，覆盖 `items[]` 批量交付与原子校验（低于下限 2116、超额 2117、个人 60% 上限 2120、参数/物品 1001、不存在 1004、已结算/作废 2121、背包不足 1006）、5 人贡献上限 2119、3 人达标结算、帮收产量过低 2114 不扣次数（0.2.2 起 2114 语义已改为目标地块当前不可帮收）、不下发 `yield_total` 只下发 `reward_preview_qty`、帮浇至少保留 1 秒、部落 `tag` 不唯一（重复可用）与 4 位字符集校验、转让族长、唯一成员退出自动解散、共享冷却 `scope="leave"`、仓库未解锁 2125/容量 2126/禁存 2127、金币不足 1008、`week_start_at` 历史查询空数组、守夜响应 `blocked` 与 `steal_block_chance`、未加入 `GET /tribe` 返回 `in_tribe=false`。另在 1280×720 下切换 5 个页签与未加入态无脚本错误；阶段 1 UI 冒烟回归（staging）仍为 `pass=17 fail=0`。
- B 批真实 HTTP 联调（staging 18102，服务端未加入账号）：`Stage2.fetch_tribe/list_tribes` 成功，`fetch_members/aid/orders/warehouse/logs` 未加入返回 2107 并正确透传文案，`create_tribe` 低等级返回 2104；未加入态 5 页签渲染正常，17 项断言通过。
- B 批本地契约桩（服务端真实字段形状：外层 `tribe`/`members` + `online`、`daily.xp.limit`、订单缺省阈值字段、`guard`、aid-records、`blocked=true` 偷菜）：37 项 UI/门面断言全部通过（C1 入口/红点/面板、C6 守夜倒计时与帮收帮浇记录、成员 5 分钟近似标注、订单派生阈值 24/72、写接口 Bearer + Idempotency-Key + `items[]` 请求体）。
- 阶段 1 UI 冒烟回归（staging 18102 与线上 18100）：均 `pass=17 fail=0`。
- staging 8082 真实联调（`e2e_s2i_05` / `tribe_16`，只读）：主界面「部落」入口与红点、5 页签真实数据（部落 Lv.1 / 5 人 / 当周第 51 周 3 单 / 仓库未解锁 / 4 位互助目标）、成员 5 分钟近似 `online` 全部渲染正常；真实订单缺省 `week_no` 派生 51、门槛 16 / 上限 48 派生正确；实际修复：`GuardBuffLabel`/`AidBuffLabel` 补 `mouse_filter=PASS`，否则 Label 默认 IGNORE 导致 `tooltip_text` 无法悬浮显示。当前 staging 数据下农场 `guard` 未激活（`omitempty` 省略）、`/farms/me/aid-records` 返回空数组、成员地块为空且部落 Lv.1（帮浇/守夜次数上限 0），守夜倒计时/帮助记录/偷菜被拦的激活态未能在真实数据上触发（客户端按缺省降级已实测，激活态由本地契约桩覆盖）。
- Lv3 激活态 staging 8082 联调（`e2e_s2i_01` 主查 + `e2e_s2i_02` 自身农场只读）：02 农场 `guard.active=true` 倒计时与 `50%拦截` 正常（每秒递减）；02 自身守夜标签与真实 aid-records（帮收 2 / 帮浇 1）tooltip 内容/悬浮正常；互助页 Lv3 徽章 `帮收 2/5`、`帮浇 1/4`、`守夜 1/1` 与目标 02 守夜倒计时正常；仓库 Lv3 `0 / 200 格` 解锁展示正常。实际修复两处：1）互助页倒计时前缀与 `format_remaining_ms()` 自带的「剩」重复（`守夜中 · 剩 剩 …`）；2）仓库 `my_inventory` 为完整背包含 `*_seed`，客户端按「仅作物可存」过滤种子与 `forbidden_items`，避免出现必然 2127 的存入按钮；仓库文案同步注明种子不可存。另：01 与 02 同属 `tribe_16`，01 偷 02 被 `2124 同部落成员之间不可偷菜` 前置拦截（提示「操作失败：同部落成员之间不可偷菜」），无法用 01→02 触发 `blocked=true` 守夜拦截；拦截提示由本地契约桩覆盖，真实激活态需非本部落的守夜目标。
- 守夜拦截真实链路（探测号 `e2e_s2i_probe` 偷 `e2e_s2i_02`，8082）：第 1 次偷地块 #1 未拦（小麦 +1，防守方 stolen_qty 0→1 / remaining 23→22），第 2 次偷地块 #2 未拦（胡萝卜 +1，防守方 20→19），第 3 次偷地块 #3 命中 `blocked=true`，toast 显示「偷菜被守夜拦截：对方农场处于守夜保护中（每次偷窃 50% 概率拦截）」，该次防守方地块数值与探测号背包前后完全一致（不扣防守方资源、不给战利品）。实测同时修复：邻居农场模式 `GuardBuffLabel` 文案较长会被截断，按模式动态宽度（邻居 202px / 自己 184px）并隐藏空的被帮助标签，确认 `对方守夜中 HH:MM:SS · 50%拦截` 完整显示；同部落 01→02 仍按 §4.3 返回 `2124`。
- 0.2.2 配置/契约同步（`release/stage2` 合并配置 0.2.2 / 裁决 v4 @ `4b1e660`）：`config/stage2_config.json` 更新为 0.2.2（`helperRewardMinQty=1`、`harvestAid=15`、`memberDailyFirstLogin=10`）；契约 §1/§3.2/§5/§6/§7 同步 `reward_preview_qty = max(1, floor(产量×10%))`、TP 帮收 15/首登 10、`2114` 语义（目标地块当前不可帮收）；客户端 `Stage2Codes` 2114 文案改为「这块地现在不能帮收」、互助不可帮收按钮改为「当前不可帮收」、`Stage2Mock` TP 常量同步 15/10。
