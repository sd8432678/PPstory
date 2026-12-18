# 接口与协议初稿

文档版本：`0.4.7`（对应服务端 `0.4.7`，路径前缀 `/api/v1`，MVP 不保证向后兼容，联调期有问题直接改）

## 1. HTTP 与 WebSocket 取舍

**结论：所有读写在 HTTP，WebSocket 只做服务端推送 + 心跳。**

| 维度 | HTTP | WebSocket |
| --- | --- | --- |
| 用途 | 登录、查询、种植、收获、偷菜、订单 | 农场变化、被偷提醒、订单变化、心跳 |
| 校验/幂等/限流 | 每接口独立处理，简单清晰 | 不承载写操作，避免两套校验逻辑 |
| 弱网/重连 | 无状态，重试简单 | 需重连 + 全量快照校准 |
| 客户端实现 | Godot `HTTPRequest` 即可 | 需 `WebSocketPeer` 轮询 |
| 排查问题 | curl 可直接复现 | 需要 WS 客户端 |

写操作走 HTTP 的原因：结算必须幂等可重放，HTTP + `Idempotency-Key` 是最省事且可观测的方案；WS 推送只作为“状态已变化”的通知，客户端收到后以服务端快照为准。

## 2. 通用约定

- 联调环境 Base URL：`http://150.158.110.58:8080`；WebSocket：`ws://150.158.110.58:8080/ws?token=<token>`。
- 传输：`Content-Type: application/json; charset=utf-8`。
- 时间：所有时间戳为 **Unix 毫秒**（`int64`），客户端倒计时用 `server_time` 校时，但结算永远以服务端为准。
- 鉴权：`Authorization: Bearer <token>`；`/ws` 额外支持 `?token=`（原生客户端握手头不便时使用）。
- 响应包体（HTTP 与 WS 共用字段）：

```json
{
  "code": 0,
  "msg": "",
  "data": {},
  "server_time": 1797486512312
}
```

`code=0` 表示成功，`msg` 成功时省略；业务失败 HTTP 状态与 `code` 同时表达（见错误码表）。

- 列表接口统一返回 `{"items": [...], "total": N}`。
- 写接口建议带 `Idempotency-Key: <客户端生成的唯一串>`：
  - 作用域：账号 + 路径 + key；有效期 10 分钟；
  - 重放时返回首次结果并带响应头 `Idempotent-Replayed: true`；
  - **同一 key 只生效一次，且不校验请求体**：同一个 key 换了 body 不会重新执行，也不会返回 2014/冲突码，而是原样重放首次的 HTTP 状态与响应体（带 `Idempotent-Replayed: true`）。所以每笔新业务必须生成新 key，key 只用于同一请求的重试；
  - 5xx 不缓存，允许用同一个 key 重试；
  - 幂等结果与处理锁存放在 Redis，多实例共享；Redis 不可用时写接口会直接报错（失败关闭），不会降级为无幂等。
- 偷菜默认冷却 5 秒（`/catalog` 的 `rules.steal_cooldown_seconds`），冷却内返回 `1007`；只有偷菜成功才进入冷却，失败不消耗。

### 错误码

| code | HTTP | 含义 |
| --- | --- | --- |
| 0 | 200 | 成功 |
| 1001 | 400 | 参数错误/请求体非法 |
| 1002 | 401 | 未登录或令牌失效 |
| 1003 | 403 | 无权限（偷自己、地块未解锁等） |
| 1004 | 404 | 账号/地块/订单不存在 |
| 1005 | 409 | 状态不允许（未成熟、已偷过、订单已结束） |
| 1006 | 400 | 种子/产物等物品不足（**只表示物品**，不含金币） |
| 1007 | 429 | 操作过于频繁 |
| 1008 | 400 | 金币不足（解锁地块、购买种子等扣金币的操作） |
| 1500 | 500 | 服务端内部错误（详情只进日志，不回传客户端） |

金币与物品的判定顺序（两个码互斥，客户端可直接按 `code` 分流）：

1. 参数/状态类错误先返回（`1001`/`1003`/`1005`）；
2. 扣金币的操作先判金币：`coins < cost` → `1008`；
3. 扣物品的操作判物品：库存 < 需求 → `1006`；
4. 守护顺序固定为「先金币后物品」的接口目前只有解锁地块（只有金币）与购买种子（只有金币），不存在同时扣两者的接口。

## 3. 接口清单

| 方法 | 路径 | 鉴权 | 幂等 | 说明 |
| --- | --- | --- | --- | --- |
| GET | `/healthz` | 否 | - | 健康检查 |
| GET | `/api/v1/catalog` | 否 | - | 作物/道具/规则，启动拉一次 |
| POST | `/api/v1/auth/guest` | 否 | - | 游客登录/注册 |
| POST | `/api/v1/auth/logout` | 是 | - | 登出，令牌立即失效 |
| GET | `/api/v1/profile` | 是 | - | 玩家基础信息 |
| GET | `/api/v1/farm` | 是 | - | 自己的农场快照 |
| GET | `/api/v1/inventory` | 是 | - | 仓库列表 |
| POST | `/api/v1/warehouse/sell` | 是 | 支持 | 出售仓库产物 `{item_id, qty}` |
| GET | `/api/v1/shop/seeds` | 是 | - | 种子商店（按等级过滤） |
| POST | `/api/v1/shop/seeds/buy` | 是 | 支持 | 购买种子 `{crop_id, qty}` |
| POST | `/api/v1/farm/plots/{index}/plant` | 是 | 支持 | 播种 `{crop_id}` |
| POST | `/api/v1/farm/plots/{index}/harvest` | 是 | 支持 | 收获，无请求体 |
| POST | `/api/v1/farm/plots/{index}/unlock` | 是 | 支持 | 解锁锁定地块，无请求体 |
| GET | `/api/v1/players` | 是 | - | 邻居推荐（四因子加权 + fallback） |
| POST | `/api/v1/players/refresh` | 是 | 支持 | 手动刷新邻居（每日 1 次） |
| GET | `/api/v1/farms/{account_id}` | 是 | - | 拜访他人农场 |
| POST | `/api/v1/farms/{account_id}/steal` | 是 | 支持 | 偷菜 `{plot_index}` |
| GET | `/api/v1/steals` | 是 | - | 偷菜流水 `role=victim|thief` |
| GET | `/api/v1/orders` | 是 | - | 订单列表 |
| GET | `/api/v1/newbie` | 是 | - | 新手链进度 |
| POST | `/api/v1/orders/{id}/complete` | 是 | 支持 | 交付订单 |
| GET | `/ws` | token | - | WebSocket 推送 |

## 4. 接口详情

### 4.1 游客登录

`POST /api/v1/auth/guest`

```json
{ "device_id": "godot-device-uuid", "nickname": "小白" }
```

- `device_id`：必填，同设备重复登录返回同一账号；建议客户端首次启动生成 UUID 存 `user://`。
- `npc_` 前缀保留给 NPC 农场（低 DAU 兜底），客户端用该前缀登录会返回 `1003 该设备号不可用`。
- `nickname`：可选，最多 16 字符，缺省为 `农夫` + ID 后 4 位。

响应 `data`：

```json
{
  "token": "b0c7...",
  "expires_at": 1799988512312,
  "created": true,
  "starter_xp": 60,
  "farm": { "player": {}, "plots": [], "inventory": [], "server_time": 1797486512312 }
}
```

`farm` 结构与 `GET /farm` 相同，登录后可直接渲染，无需二次请求。

`starter_xp`：新手启动经验（60），在**账号创建时**写入，用账号 `flags` 的 `STARTER_XP_GRANTED` 位保证幂等；只有创建账号的那次登录返回，老账号重复登录不出现。它不占 `tutorial.steps`、不计入步骤合计，客户端即使不渲染任务链也会拿到。

### 4.2 农场快照

`GET /api/v1/farm`

```json
{
  "code": 0,
  "data": {
    "player": { "id": "acc_5b45...", "nickname": "Alice", "level": 1, "coins": 200, "exp": 4, "plot_count": 6 },
    "plots": [
      {
        "index": 0,
        "unlocked": true,
        "state": "ripe",
        "crop_id": "wheat",
        "crop_name": "小麦",
        "planted_at": 1797486512472,
        "ripe_at": 1797486532472,
        "remain_seconds": 0,
        "yield_total": 5,
        "stolen_qty": 1,
        "remaining_yield": 4,
        "steal_count": 1
      },
      { "index": 6, "unlocked": false, "state": "empty", "stolen_qty": 0, "remaining_yield": 0,
        "steal_count": 0, "required_level": 3, "unlock_cost": 300 }
    ],
    "inventory": [
      { "item_id": "wheat", "name": "小麦", "qty": 8 },
      { "item_id": "wheat_seed", "name": "小麦种子", "qty": 6 }
    ],
    "steal_attempts": { "used": 3, "limit": 10, "remaining": 7, "resets_at": 1797624000000 },
    "server_time": 1797486552312
  }
}
```

`state` 取值：`empty` / `growing` / `ripe`（`ripe` 由 `ripe_at` 推导，服务端不存该状态）。
农场为 **4×6=24 块**总容量，开局解锁 6 块（`index 0..5`，`plot_count=6`），其余 18 块锁定。
锁定地块额外返回 `required_level`（等级门槛）与 `unlock_cost`（当前解锁价格），客户端直接展示即可。
`yield_total`、`remaining_yield` 只在自己的农场返回。

### 4.3 播种

`POST /api/v1/farm/plots/0/plant`

```json
{ "crop_id": "wheat" }
```

成功 `data`：

```json
{
  "player": { "id": "acc_...", "coins": 200, "exp": 4, "plot_count": 24 },
  "farm": { "player": {}, "plots": [], "inventory": [], "server_time": 1797486512472 }
}
```

服务端行为：校验地块空闲/已解锁/等级、扣 1 个种子、写入 `ripe_at = now + grow_seconds`、封盘产量。
`yield_min == yield_max` 的作物（策划定稿的 6 种全部如此）产量是确定值，服务端不做随机。
错误：地块被占用 `1005`、未解锁 `1003`、种子不足 `1006`。

### 4.4 收获

`POST /api/v1/farm/plots/0/harvest`（无请求体）

```json
{
  "player": { "coins": 200, "exp": 1 },
  "farm": { "plots": [] },
  "gained": [ { "item_id": "wheat", "name": "小麦", "qty": 3 } ]
}
```

产量 = `yield_total - stolen_qty`；收获后地块清空。未成熟返回 `1005`。
`gained` 为空表示产量已被偷光，但地块仍会清空。
经验按作物配置的 `exp` 单次结算，与产量多少无关（小麦 1、胡萝卜 5、土豆 10、玉米 24、番茄 36、南瓜 56）。

### 4.5 解锁地块

`POST /api/v1/farm/plots/6/unlock`（无请求体，建议带 `Idempotency-Key`）

```json
{
  "player": { "id": "acc_...", "level": 3, "coins": 200, "plot_count": 7 },
  "farm": { "plots": [ { "index": 6, "unlocked": true, "state": "empty" } ] },
  "cost": 300
}
```

解锁规则（价格与门槛均由服务端下发，客户端不要自行计算）：

- 前 6 块免费；第 7..24 块价格与 `unlock_level` 见 `/catalog` 的 `rules.plot_unlocks`。
- 校验顺序：`plot_count < 当前等级 plot_cap` → `level >= unlock_level` → `coins >= price`，任一不满足即失败且不扣费。
- 达到当前等级 `plot_cap` 时必须先升级，不能用金币绕过容量上限。
- 价格表：7-8 级门槛 Lv3，300/450；9-10 Lv5，700/1000；11-12 Lv7，1500/2300；13-14 Lv9，3400/5150；15-16 Lv11，7700/11550；17-18 Lv12，17300/25950；19-20 Lv13，38900/58400；21-22 Lv14，87550/131350；23-24 Lv15，197050/295600。
- 不要求按顺序解锁；价格只与地块序号有关。
- 失败返回：重复解锁 `1005`、容量/等级不足 `1003`、金币不足 `1008`、下标越界 `1004`。
- 成功后服务端扣金币、`plot_count+1`，返回最新农场；WS 推送 `farm.updated`（`reason=unlock`）。

### 4.6 拜访他人农场

`GET /api/v1/farms/{account_id}`

```json
{
  "player": { "id": "acc_5b45...", "nickname": "Alice", "level": 1 },
  "plots": [
    { "index": 0, "state": "ripe", "crop_id": "wheat", "crop_name": "小麦",
      "ripe_at": 1797486532472, "remain_seconds": 0, "stealable": true, "already_stolen": false },
    { "index": 2, "state": "empty", "remain_seconds": 0, "stealable": false, "already_stolen": false }
  ],
  "server_time": 1797486552312
}
```

拜访视图**不返回产量**，只返回 `stealable`（可偷）与 `already_stolen`（本次种植周期内我已偷过），避免客户端做任何产量推断。

### 4.7 偷菜

`POST /api/v1/farms/{account_id}/steal`

```json
{ "plot_index": 0 }
```

```json
{
  "player": { "id": "acc_bob", "coins": 200 },
  "inventory": [ { "item_id": "wheat", "name": "小麦", "qty": 7 } ],
  "gained": [ { "item_id": "wheat", "name": "小麦", "qty": 1 } ],
  "steal": {
    "id": "stl_90be...", "thief_id": "acc_bob", "thief_nickname": "Bob",
    "victim_id": "acc_alice", "victim_nickname": "Alice",
    "plot_index": 0, "crop_id": "wheat", "crop_name": "小麦", "qty": 1, "created_at": 1797486552252
  },
  "steal_attempts": { "used": 3, "limit": 10, "remaining": 7, "resets_at": 1797624000000 }
}
```

规则：

- 数量 = `min(steal_per_visit, 剩余产量)`，默认 1；
- 同一小偷对同一地块同一茬只能成功一次，重复返回 `1005`；
- 不能偷自己 `1003`；未成熟/已偷光 `1005`；冷却中 `1007`；
- **冷却只在偷菜成功时生效**：偷空地、未成熟、重复偷等失败请求会立即退还冷却名额，不会白锁 5 秒；
- 攻方每日最多 `theft.dailyAttempts` 次（默认 10），按游戏日 04:00（`social.neighbors.reset_hour`）重置；通过合法性校验的偷窃都计数（被守夜拦截也算），同部落 `2124`、地块非法不计数；
- 次数用完返回 `1007`，`data.steal_attempts` 与成功响应同名字段一致；`used/limit/remaining/resets_at` 同时出现在 `/farm`、`/farms/{account_id}` 视图里，客户端据此展示剩余次数；
- 受害者收获时拿剩余产量，被偷部分不可追回。

### 4.8 偷菜流水

`GET /api/v1/steals?role=victim&limit=50`

- `role=victim`（默认）：谁偷了我；`role=thief`：我偷了谁。
- 返回 `{"items":[StealRecordView...],"total":N}`，按时间倒序。

### 4.8.1 仓库出售

`POST /api/v1/warehouse/sell`（建议带 `Idempotency-Key`）

```json
{ "item_id": "potato", "qty": 5 }
```

```json
{
  "player": { "id": "acc_...", "coins": 360, "exp": 12, "plot_count": 6 },
  "inventory": [ { "item_id": "wheat_seed", "name": "小麦种子", "qty": 8 } ],
  "sold": { "item_id": "potato", "name": "土豆", "qty": 5, "unit_price": 32, "coins": 160 }
}
```

- 只接受 `item_id` + `qty`；单价取服务端作物配置的 `sell_price`，总额 = `qty × sell_price`，客户端传任何价格字段都会被忽略。
- 只有作物产物可出售（种子不可出售，返回 `1001`）；`qty <= 0` 返回 `1001`。
- `qty` 超过仓库数量返回 `1006`，不扣物品。
- 成功后 WS 推送 `account.updated`。

### 4.8.2 种子商店

`GET /api/v1/shop/seeds`

```json
{
  "items": [
    { "crop_id": "wheat", "crop_name": "小麦", "seed_item_id": "wheat_seed", "seed_name": "小麦种子",
      "unlock_level": 1, "price": 6, "owned": 30 }
  ],
  "total": 1
}
```

- 只返回当前等级已解锁作物（`unlock_level <= 玩家等级`）；未解锁的种子不出现，也不可购买。
- `price` 取服务端作物配置的种子价，客户端不要自己算价格。

`POST /api/v1/shop/seeds/buy`（建议带 `Idempotency-Key`）

```json
{ "crop_id": "wheat", "qty": 5 }
```

```json
{
  "player": { "id": "acc_...", "coins": 70, "level": 1 },
  "inventory": [ { "item_id": "wheat_seed", "name": "小麦种子", "qty": 35 } ],
  "bought": { "crop_id": "wheat", "item_id": "wheat_seed", "name": "小麦种子",
              "qty": 5, "unit_price": 6, "cost": 30 },
  "cost": 30
}
```

- 扣费 = `qty × 服务端种子价`，成功后加库存并推送 `account.updated`。
- 失败：数量 ≤ 0 或作物不存在 `1001`、等级不足 `1003`、金币不足 `1008`，均不扣费不加库存。

### 4.8.3 邻居推荐

`GET /api/v1/players`（需要登录，无参数）

```json
{
  "items": [
    { "id": "acc_...", "nickname": "农夫ab12", "level": 2, "plot_count": 6,
      "stealable_value_coins": 30, "level_gap": 1, "score": 0.576, "tier": 0,
      "last_login_at": 1797560000, "npc": false }
  ],
  "total": 20
}
```

- 排序分 = `0.40×min(1,可偷价值/4000) + 0.30×(1−min(1,|等级差|/10)) + 0.20×活跃度 + 0.10×新鲜度`，全部按 `social.neighbors` 配置读；
- **真实玩家永远排在 NPC 农场之前**；真实候选不足 20 时由 3 个 NPC 农场补足（`npc=true`），NPC 之间按同一公式排序；
- 可偷价值与偷菜结算同源：只算田里**已成熟且未被偷满**的地块，`Σ(封盘产量−已被偷数量)×sell_price`；背包库存、未成熟/已收完的地块都不算；
- 活跃度看服务端 `last_login_at`（24h/72h/7d 分段）；新鲜度看 `neighbor_pair`（我 7 天内偷过 → 0 分）；
- 硬过滤：创建不足 48h（新手保护）、7 天未登录、当日被偷满 3 次；NPC 农场不受新手保护，但同样计入当日被偷上限（每个 NPC 每天最多被偷 3 次，服务端在偷菜结算里硬拦）；
- 新手保护与休战账号在 fallback 任何一级都不放开；同分先比等级差（小者优先），再比账号 ID（升序）；候选不足 20 时按 fallbackTiers 逐级放宽（7d→30d 登录窗口、放开当日被偷满、取消“只有未成熟作物”的 0.5 折），仍不足返回实际数量，不填假数据；`tier=4` 表示已用尽 fallback；
- 阶段 1 没有部落数据，`excludeSameTribe=false` 时完全不查 tribe，不因 `tribe_id` 为空做 join。

`POST /api/v1/players/refresh`（建议带 `Idempotency-Key`，无请求体）

- 消耗当日手动刷新配额（`social.neighbors.manualRefreshPerDay=1`），每日 4:00（`resetHour`）重置；
- 配额用 Redis 共享，8080/8081 跨实例同一份；用尽返回 `1007`，`msg` 里带下次重置时间；
- 返回结构与 `GET /api/v1/players` 相同，按当前田地状态重新计算。

### 4.9 订单列表

`GET /api/v1/orders`

```json
{
  "items": [
    {
      "id": "ord_ba2a...",
      "requirements": [ { "item_id": "wheat", "name": "小麦", "qty": 20 } ],
      "reward_coins": 96,
      "reward_items": [],
      "status": "open",
      "created_at": 1797486512312,
      "expires_at": 1797572912312,
      "remaining_seconds": 86399,
      "expiring_soon": false,
      "can_complete": true
    }
  ],
  "total": 3
}
```

`status` 包含 `open` / `completed`；过期订单在下次读取时直接从槽位移除，不再返回 `expired` 行。

过期与刷新（策划 0.5.2 口径）：

- 订单有效期 `rules.order_ttl_seconds`（线上 86400 秒）；到期即移除槽位，**不立即补单**；
- 补单只发生在绝对刷新点：`rules.order_refresh_at_hours`（线上 `[0,6,12,18]`，时区 `rules.order_refresh_timezone=Asia/Shanghai`）。服务端只记 `last_refill_point`，`latest > last_refill_point` 时补满一次并前移，**不累加时间**，重复读取不会补第二次；
- `rules.order_refill_interval_seconds`（21600 秒）只给客户端算倒计时，服务端不用它做刷新；
- 到期前 `rules.order_expiring_soon_seconds`（线上 10800 秒 = 3 小时）内，`expiring_soon=true`，客户端用 `remaining_seconds` 显示倒计时；
- 过期不扣金币/经验、不回收仓库，已交付部分不受处罚；
- 交付订单会立即补本单槽位；因过期空出的槽位仍等刷新点，不在交付时顺手补上；
- 新手首单固定在 0 号槽位：小麦 ×12、固定 58 币 / 7 XP，`expires_at=0`、`remaining_seconds=0`，不受 TTL 与刷新替换；新手链第 4 步完成后移除。

订单只在生成时计算一次，`requirements` / `reward_coins` / `reward_exp` 全部由服务端封盘：

- 每张订单只有一种作物，只出当前等级已解锁的作物（`rules.order_pool_rules = unlocked_crops_only`）；
- 同一作物同时最多 1 张（`rules.order_max_orders_per_crop`）；所有已解锁作物都占满时才允许重复；
- 下单量按等级现算，**不是随机区间**：`Q = round(baseQty × (1 + 0.12 × (Lv−1)))`，再夹到 `baseQuantity.orderQtyMin..orderQtyMax`（基数与上下界在 `orders.baseQuantity` 配置）；
- 金币奖励 = `round(Q × 作物售价 × rules.order_coin_multiplier)`，经验奖励 = `round(Q × 作物单次经验 × rules.order_xp_multiplier)`；
- 参考值：小麦 Lv1 `Q=20` → 96 币；土豆 Lv4 `Q=11` → 563 币 / 66 XP；南瓜 Lv12 `Q=9` → 5,040 币 / 302 XP。

### 4.10 交付订单

`POST /api/v1/orders/{id}/complete`（无请求体）

```json
{
  "player": { "coins": 264, "exp": 28 },
  "inventory": [ { "item_id": "wheat", "name": "小麦", "qty": 10 } ],
  "order": { "id": "ord_ba2a...", "status": "completed", "reward_coins": 64, "reward_exp": 10 }
}
```

服务端在同一事务内：校验状态与过期 → 校验并扣除需求物品 → 发金币/经验/奖励物品 → 标记完成 → 补一张同槽位新单。
因过期空出的槽位不在交付时补，等刷新点统一补满；过期订单交付返回 `1005`，物品不足 `1006`。

### 4.11 目录与规则

`GET /api/v1/catalog`

```json
{
  "crops": [ { "id": "wheat", "name": "小麦", "seed_item_id": "wheat_seed", "yield_item_id": "wheat",
               "grow_seconds": 120, "yield_min": 3, "yield_max": 3,
               "seed_price": 6, "sell_price": 3, "exp": 1, "unlock_level": 1 } ],
  "items": [ { "id": "wheat_seed", "name": "小麦种子", "type": "seed" } ],
  "rules": { "steal_cooldown_seconds": 5, "steal_per_visit": 1, "initial_plots": 6,
             "max_plots": 24, "order_ttl_seconds": 86400,
             "order_refill_interval_seconds": 21600,
             "order_expiring_soon_seconds": 10800,
             "open_order_count": 3,
             "order_refresh_mode": "absolute_hour",
             "order_refresh_at_hours": [0, 6, 12, 18],
             "order_refresh_timezone": "Asia/Shanghai",
             "order_max_orders_per_crop": 1,
             "order_coin_multiplier": 1.6,
             "order_xp_multiplier": 0.6,
             "neighbor_result_count": 20,
             "neighbor_reset_hour": 4,
             "neighbor_manual_refresh_per_day": 1,
             "max_level": 16,
             "starter_xp": 60,
             "tutorial": [
               { "id": "q1_wheat3", "title": "收获 3 次小麦", "type": "harvest_count", "target": 3, "crop_id": "wheat", "coins": 20, "xp": 40 },
               { "id": "q2_plant6", "title": "播种 6 块地", "type": "plant", "target": 6, "coins": 30, "xp": 40 },
               { "id": "q3_sell10", "title": "出售 10 个产物", "type": "sell", "target": 10, "coins": 50, "xp": 40 },
               { "id": "q4_order", "title": "完成 1 个订单", "type": "order", "target": 1, "coins": 80, "xp": 60 },
               { "id": "q5_wheat12", "title": "累计收获 12 次小麦", "type": "harvest_count", "target": 12, "crop_id": "wheat", "coins": 60, "xp": 50 },
               { "id": "q6_plant_carrot", "title": "播种胡萝卜", "type": "plant", "target": 1, "crop_id": "carrot", "coins": 40, "xp": 40 },
               { "id": "q7_harvest_carrot", "title": "收获 3 次胡萝卜", "type": "harvest_count", "target": 3, "crop_id": "carrot", "coins": 70, "xp": 30 }
             ],
             "plot_unlocks": [
               { "index": 7, "unlock_level": 3, "price": 300 },
               { "index": 8, "unlock_level": 3, "price": 450 },
               { "index": 24, "unlock_level": 15, "price": 295600 }
             ],
             "levels": [
               { "level": 1, "cumulative_xp": 0, "xp_to_next": 200, "plot_cap": 6 },
               { "level": 2, "cumulative_xp": 200, "xp_to_next": 250, "plot_cap": 6 },
               { "level": 3, "cumulative_xp": 450, "xp_to_next": 310, "plot_cap": 8 },
               { "level": 16, "cumulative_xp": 21940, "xp_to_next": null, "plot_cap": 24 }
             ] },
  "server": { "version": "0.4.7" }
}
```

作物定稿表（6 种）：

| 作物 | 解锁 | 生长 | 种子价 | 产量 | 售价 | XP | 订单量 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 小麦 | Lv1 | 120s | 6 | 3 | 3 | 1 | 4–11 |
| 胡萝卜 | Lv2 | 900s | 24 | 4 | 12 | 5 | 3–8 |
| 土豆 | Lv4 | 3600s | 60 | 5 | 32 | 10 | 11–22 |
| 玉米 | Lv6 | 14400s | 240 | 6 | 110 | 24 | 2–4 |
| 番茄 | Lv9 | 28800s | 480 | 8 | 170 | 36 | 3–4 |
| 南瓜 | Lv12 | 57600s | 960 | 8 | 350 | 56 | 9–11 |

`yield_min == yield_max` 表示确定产量，服务端不做随机。
判级只使用 `cumulative_xp`；`xp_to_next` 仅供客户端画进度条。
等级永远按累计 XP 现算，老账号在登录或任意一次读写时都会按新表校正（只升不降已修复）。

### 4.12 新手链

`GET /api/v1/newbie`

```json
{
  "enabled": true,
  "completed_steps": 3,
  "total_steps": 7,
  "granted_xp": 100,
  "granted_coins": 50,
  "total_xp": 300,
  "total_coins": 350,
  "steps": [
    { "id": "q1_wheat3", "title": "收获 3 次小麦", "type": "harvest_count", "target": 3, "crop_id": "wheat",
      "coins": 20, "xp": 40, "progress": 3, "done": true },
    { "id": "q5_wheat12", "title": "累计收获 12 次小麦", "type": "harvest_count", "target": 12, "crop_id": "wheat",
      "coins": 60, "xp": 50, "progress": 5, "done": false }
  ]
}
```

- 7 步按顺序推进，每步完成即实发金币与 XP：40/40/40/60/50/40/30 = 300 XP，20/30/50/80/60/40/70 = 350 金币。
- 前 3 步各 40，首场会话经验条连跳；第 4 步后停在 180，第 5 步 50 XP 跨过 200 到 Lv2。
- 链条里没有“达到等级”条件，全部是行为条件：收获 3 次小麦 → 播种 6 块 → 出售 10 个 → 完成 1 单 → 累计收获 12 次小麦 → 播种胡萝卜 → 收获 3 次胡萝卜。
- 收获类步骤按**收获事件次数**计数（一次收 3 块地算 3 次），不按单位数；出售按件数累计（`qty` 累加），播种按次数累计。
- 启动经验 60 XP 在账号创建时发放，不占新手链步骤；`starter_xp` 只出现在创建账号的那次登录响应里。
- 步骤类型：`plant` / `sell` / `order` / `harvest_count`（`harvest`、`reach_level` 保留兼容，当前配置未使用）。
- 发放全部在服务端动作事务内完成（收获、播种、出售、交付订单触发），客户端只展示进度，不上报完成。
- 初始种子：小麦 30、胡萝卜 10。

## 5. WebSocket 协议

连接：`ws://<host>/ws?token=<token>`。连接成功后先收到 `hello`，之后只接收推送。

```json
{ "type": "hello", "code": 0, "data": { "account_id": "acc_..." }, "server_time": 1797486526516 }
```

客户端可发心跳（也可依赖 WS 协议层 ping）：

```json
{ "type": "ping", "req_id": "r1" }
```

```json
{ "type": "pong", "req_id": "r1", "code": 0, "server_time": 1797486526516 }
```

服务端事件：

| type | 发送对象 | data |
| --- | --- | --- |
| `farm.updated` | 农场主 | `{ "reason": "plant|harvest|steal", "plots": [OwnerPlotView...] }` |
| `account.updated` | 本人 | `{ "player": {...}, "inventory": [...] }` |
| `steal.received` | 被偷者 | `{ "record": StealRecordView, "plots": [OwnerPlotView...] }` |
| `orders.updated` | 本人 | `{ "orders": [OrderView...] }` |

约束：

- WS 不处理业务写操作，发送其他 `type` 会收到 `{"type":"error","code":1001}`。
- 单账号支持多连接（多端同时在线），事件广播到该账号所有连接。
- 推送经 Redis Pub/Sub 跨实例转发，客户端连到任意实例都能收到自己账号的事件。
- 在线状态写入 Redis（账号+实例维度，90s 心跳续期），供后续在线人数/好友在线展示使用。
- 推送队列满时丢弃事件，客户端重连后应调用 `GET /farm` / `GET /orders` 做全量校准。
- 服务端 25s 发一次 WS ping，60s 无 pong 断开；建议客户端 30s 内主动重连并退避。

## 6. Godot 客户端接入建议

1. **登录**：首次启动生成 UUID 存 `user://device_id`，调 `/auth/guest`，token 与 `expires_at` 存本地；收到 `1002` 重新游客登录。
2. **HTTP 封装**：`HTTPRequest` 统一处理 Envelope，`code != 0` 走错误提示；写请求自动生成 `Idempotency-Key`（如 `Time.get_unix_time_from_system()_随机数`）。
3. **倒计时**：用 `ripe_at - server_time` 计算，定期用响应里的 `server_time` 修正本地偏差；不要用客户端时间判断能否收获，最终以服务端返回为准。
4. **WebSocket**：`WebSocketPeer` 每帧 `poll()`；断线后指数退避重连（1s/2s/4s，上限 30s），重连成功先拉一次 `/farm` 和 `/orders`。
5. **状态更新**：写操作以 HTTP 返回的 `farm`/`inventory` 覆盖本地；WS 事件用于其他端/他人操作引起的变更。
6. **弱网**：写请求失败且无法确认结果时，用同一 `Idempotency-Key` 重试，避免重复种植/重复领奖。

## 7. 版本与兼容

- MVP 阶段以 `v1` 直接迭代，字段只增不删；删改字段需同步客户端并升版本。
- 后续若协议变动较大，改为 `/api/v2`，服务端并行一段时间。
