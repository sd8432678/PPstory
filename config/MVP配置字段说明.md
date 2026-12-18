# MVP 配置字段说明（v0.5.2）

配置文件：[mvp_config.json](./mvp_config.json)
对应设计文档：[MVP-玩法与数值框架 v0.2](../design/MVP-玩法与数值框架.md)

## 0. 使用约定

| 约定 | 说明 |
|---|---|
| 权威方 | **服务端**。客户端只读取用于展示（倒计时、按钮可用状态、解锁预览），任何结算都不以客户端数值为准 |
| 时间单位 | 全文件统一为**秒**（字段名带 `Seconds`），`refreshAtHours` / `dailyResetHour` 例外，单位是"小时" |
| 金额单位 | 整数金币；不做小数，所有除法结果在服务端取整 |
| 取整规则 | 四舍五入到整数（`round`），与脚本 `balance_sim.py` 一致 |
| 版本 | `version` 变更时双端必须同步；服务端启动时校验版本号，不一致拒绝启动 |
| 派生值 | 收入、净利、小时收益等**不写进配置**，两端按 §4 公式自行计算，避免同一数值出现两份 |

---

## 1. 全局字段

| 字段 | 类型 | 说明 |
|---|---|---|
| `version` | string | 配置版本，当前 `0.2.0` |
| `description` | string | 用途备注 |
| `timeUnit` | string | 固定 `"second"` |
| `maxLevel` | int | 等级上限 16；`levels` 里不重复记录满级 |
| `dailyResetHour` | int | 每日重置时刻（服务器时区）04:00，作用于偷菜次数与每日类计数 |

---

## 2. `crops[]` 作物

| 字段 | 类型 | 单位 | 说明 |
|---|---|---|---|
| `id` | string | — | 作物唯一 ID，存档与订单只存 ID，不存中文名 |
| `name` | string | — | 中文显示名 |
| `unlockLevel` | int | 级 | 解锁所需等级，需与 `levels[].unlocks` 中的 crop 项一致 |
| `growSeconds` | int | 秒 | 从播种到成熟的时长 |
| `seedCost` | int | 金币 | 单次播种成本，播种时立即扣除 |
| `yieldMin` | int | 个 | 单次收获产出下限 |
| `yieldMax` | int | 个 | 单次收获产出上限。**当前设计为确定产量，恒有 `yieldMin == yieldMax`**，不是随机区间 |
| `sellPrice` | int | 金币/个 | 商店收购价（也是订单计价基准） |
| `harvestXp` | int | XP | 单次收获获得的经验（按"次"给，不按产量乘） |

> 若实现里保留了随机产量，必须先把 `yieldMin != yieldMax` 的区间按期望值重算净利/小时，否则表 A 的"跨作物差距 ≤ 28%"不成立。MVP 阶段一律取确定值。

**由本表推出的关键值（不需要配置，供核对）：**

| 作物 | 收入 | 净利 | 净利/小时 | XP/小时 |
|---|---:|---:|---:|---:|
| 小麦 | 9 | 3 | 90.0 | 30.0 |
| 胡萝卜 | 48 | 24 | 96.0 | 20.0 |
| 土豆 | 160 | 100 | 100.0 | 10.0 |
| 玉米 | 660 | 420 | 105.0 | 6.0 |
| 番茄 | 1,360 | 880 | 110.0 | 4.5 |
| 南瓜 | 2,800 | 1,840 | 115.0 | 3.5 |

改动作物表时必须守住两条：净利/小时单调递增且总差 ≤ 28%；XP/小时单调递减且差距 ≥ 8 倍。

---

## 3. `levels[]` 等级

| 字段 | 类型 | 单位 | 说明 |
|---|---|---|---|
| `level` | int | 级 | 等级 1–16，共 16 条（满级也要有记录） |
| `cumulativeXp` | int | XP | **达到该等级所需的累计经验**，服务端用它判级（`xp >= cumulativeXp` 取最大满足的 level） |
| `xpToNext` | int | XP | 从本级升到下一级所需经验；满级为 `null`。仅供客户端画进度条 |
| `plotCap` | int | 块 | 该等级允许拥有的地块上限（绝对值）；购买时校验 `已购数量 < plotCap` |
| `unlocks` | array | — | 达到该等级时解锁的**内容**（目前只有作物），可为空 |

`unlocks[]` 的元素：

| `type` | 附加字段 | 说明 |
|---|---|---|
| `crop` | `id` | 解锁作物，`id` 必须存在于 `crops[]` |

> 地块不再写在 `unlocks` 里，统一由 `plotCap` 表达；购买价格与门槛在 `economy.land.plots[]`。

累计经验：Lv1→16 共 21,940 XP。等级曲线等价于 `xpToNext = round(200 × 1.25^(level−1) / 5) × 5`，表中数值为唯一权威，公式仅供核对。

服务端加载时必须断言两条，否则会出现静默的等级错位：

1. `cumulativeXp[n] − cumulativeXp[n−1] == xpToNext[n−1]`，且 `cumulativeXp` 严格递增；
2. `cumulativeXp` 与 `xpToNext` 只取一份做判级（推荐 `cumulativeXp`），另一份只用于展示。

> 服务端要求：升级判定只读本表，不使用公式现算，避免浮点误差导致两端差一级。

---

## 4. `orders` 订单

| 字段 | 类型 | 单位 | 说明 |
|---|---|---|---|
| `slotCount` | int | 个 | 同时存在的订单上限 3 |
| `refreshMode` | string | — | `absolute_hour`：按绝对时点刷新，**不要用固定间隔累加**，否则服务重启后刷新点会漂 |
| `refreshAtHours` | int[] | 小时 | **服务端权威**：每天 0/6/12/18 点把空槽补满，按 `refreshTimezone` 解释 |
| `refreshTimezone` | string | — | `Asia/Shanghai`；跨服部署时必须显式配置，不能用进程默认时区 |
| `refillIntervalSeconds` | int | 秒 | 6 小时，**仅供客户端画倒计时**，服务端禁止用它推导刷新时点 |
| `refillIntervalUsage` | string | — | `client_countdown_only`，给实现的显式约束 |
| `missedRefreshPolicy` | string | — | `single_refill`：服务停机跳过了 N 个刷新点时，恢复后只补一次，不补 N 次 |
| `ttlSeconds` | int | 秒 | 订单有效期 **24 小时（86,400）**，过期自动移除；`firstOrder.expires=false` 的首单不受此限 |
| `expiryWarningSeconds` | int | 秒 | 过期前 10,800 秒（3 小时）在订单卡片上显示倒计时与红点 |
| `expireRule` | string | — | 到期即移除槽位，不立即补单，等下一个刷新点（0/6/12/18 点）统一补满；已交付部分不处罚 |
| `coinMultiplier` | float | 倍 | 订单金币 = 市场价 × 1.6 |
| `xpMultiplier` | float | 倍 | 订单经验 = 作物 XP × 数量 × 0.6 |
| `maxOrdersPerCrop` | int | 个 | 同一作物同时最多 1 单，防止刷同一种作物 |
| `quantityMode` | string | — | 固定 `"level_scaled"`：数量由等级公式算出，**不是区间随机** |
| `quantityGrowthPerLevel` | float | — | 数量随等级放大系数 0.12 |
| `baseQuantity[]` | array | — | 各作物基础订单量：`cropId` + `qty`（公式里的 qty_base）+ `orderQtyMin` / `orderQtyMax` |
| `firstOrder` | object | — | 新手保护订单：固定小麦 ×12，奖励写死 58 币 / 7 XP，不参与等级放大 |

`orderQtyMin` / `orderQtyMax` 的含义：**该作物订单量在允许等级区间内的下界与上界**（下界 = 解锁等级时的数量，上界 = 满级 16 时的数量），仅用于服务端校验与压测，不参与随机。

| 作物 | qty_base | 首个可下单等级 | orderQtyMin | 满级 | orderQtyMax |
|---|---:|---:|---:|---:|---:|
| 小麦 | 20 | Lv1 | 20 | Lv16 | 56 |
| 胡萝卜 | 12 | Lv2 | 13 | Lv16 | 34 |
| 土豆 | 8 | Lv4 | 11 | Lv16 | 22 |
| 玉米 | 6 | Lv6 | 10 | Lv16 | 17 |
| 番茄 | 5 | Lv9 | 10 | Lv16 | 14 |
| 南瓜 | 4 | Lv12 | 9 | Lv16 | 11 |

> 如果服务端把 min/max 当成随机区间，Lv4 就会出现 22 个土豆的订单，订单收入会偏离已验证的 19% 占比。必须按 `Q = round(qty_base × (1 + 0.12 × (Lv − 1)))` 现算。

生成与结算公式：

```
可用作物池 = crops 中 unlockLevel ≤ 玩家等级 的作物
Q       = round(qty_base × (1 + 0.12 × (Lv − 1)))
金币奖励 = round(1.6 × Q × sellPrice)
XP 奖励  = round(0.6 × Q × harvestXp)
```

单笔订单奖励（核对用）：

| 作物 | Lv1 订单金币 | Lv12 订单金币 | Lv1 同量直售 | 溢价 |
|---|---:|---:|---:|---:|
| 小麦 | 96 | 221 | 60 | +60% |
| 胡萝卜 | 230 | 538 | 144 | +60% |
| 土豆 | 410 | 973 | 256 | +60% |
| 玉米 | 1,056 | 2,464 | 660 | +60% |
| 番茄 | 1,360 | 3,264 | 850 | +60% |
| 南瓜 | 2,240 | 5,040 | 1,400 | +60% |

---

## 5. `tutorial` 新手任务链

| 字段 | 类型 | 说明 |
|---|---|---|
| `steps[]` | array | 7 步，按 `step` 升序，**必须顺序完成** |
| `steps[].condition` | object | 完成条件，见下表 |
| `steps[].reward` | object | `coins` + `xp`，完成即发 |
| `starterXp` | int | **登录礼包：60 XP，首次进入农场时一次性发放，不属于链条**，不受顺序影响、不计入 `totalReward` |
| `totalReward` | object | 350 币 / 300 XP，仅用于链条核对，不参与结算（礼包 60 XP 另计） |
| `repeatable` | bool | `false`：每个账号只发一次，服务端按账号记录已完成步骤 |
| `orderingRule` | string | 给实现的硬约束说明，服务端不需要读，但加载校验要按它检查 |

**单步 XP 分配（权威值，以 `steps[].reward.xp` 为准）：**

| 步骤 | 内容 | XP | 累计 XP | 该步之后的状态 |
|---|---|---:|---:|---|
| — | 登录礼包（不进链） | 60 | 60 | 首次进入即发，30% Lv1 进度 |
| 1 | 收获 3 次小麦 | 40 | 100 | 50% |
| 2 | 播种 6 块地 | 40 | 140 | 70% |
| 3 | 出售 10 个作物 | 40 | 180 | 90%，差 20 XP |
| 4 | 完成 1 个订单 | 60 | 240 | **越过 Lv2 门槛 200，胡萝卜解锁** |
| 5 | 累计收获 12 次小麦 | 50 | 290 | 145/250 |
| 6 | 播种胡萝卜 | 40 | 330 | 纯行为条件，不依赖等级 |
| 7 | 收获 3 次胡萝卜 | 30 | 360 | 7/7 完成 |

链条 XP 合计 300，加上礼包共 360，D1 自然落到 Lv3（450 需要更多收获，通常 D1 末或 D2 初）。

为什么不是"把最大一笔给第 5 步"：第 5 步是重复劳作的收尾（再收 9 次小麦），不是新机制；给 50 是为了让它承担"把进度推到 230"的角色，而不是靠高额奖励吸引玩家刷。前 3 步各 40 是刻意的——它们都发生在第一次会话的前 2 分钟，40/40/40 让经验条在这 2 分钟里连续跳三次，比 30/30/40 更容易建立"升级很快"的第一印象。

**为什么链条里不再有 `reach_level` 条件**：礼包 60 XP 会让玩家在第 4 步就越过 Lv2，原来第 6 步"达到 Lv2"会变成轮到即自动完成的空奖励。改成"播种胡萝卜 / 收获 3 次胡萝卜"后，链条只依赖"胡萝卜在 Lv2 解锁"这一层，而 Lv2 由礼包 + 前 4 步的 240 XP 保证；以后调整任何 XP 都不会再造出空步骤或等级自锁。


`condition.type` 枚举：

| `type` | 字段 | 语义 |
|---|---|---|
| `harvest_count` | `cropId`, `count` | 累计收获指定作物达到 count 次 |
| `plant_count` | `cropId`（可为 null）, `count` | 累计播种次数；`cropId` 为 null 表示任意作物 |
| `sell_count` | `cropId`（可为 null）, `count` | 累计出售个数 |
| `complete_order` | `count` | 累计完成订单数 |
| `buy_plot` | `count` | 累计购买地块数 |
| `reach_level` | `level` | 达到指定等级 |

三条顺序约束，服务端在加载配置时要断言，否则会出现"步骤已出现但玩家做不到"的死步骤：

1. 第 4 步依赖 `orders.firstOrder`：新账号的第一个订单必须是那笔固定小麦单，且在第 4 步完成前不能被刷新掉。
2. **`starterXp` 必须在读取账号的第一帧发放，且与 `steps` 完全独立**：不占步骤、不受 `repeatable` 影响、不写进 `totalReward`。它同时兼任"客户端没渲染出任务链"时的兜底——不跟链的玩家靠它 + 自然玩法可在 35 分钟内到 Lv2。
3. **链条内禁止出现 `reach_level` 条件**。礼包 60 XP 已让玩家在第 4 步越过 Lv2，任何"达到某级"的步骤都会自动完成、奖励变空。
4. **任何"播种 X / 收获 X"的步骤，X 的解锁等级不能高于此前累计 XP（含礼包）所能达到的等级**。当前顺序：`收获 3 次小麦 → 播种 6 块 → 出售 10 个 → 完成订单（累计 240 XP，已到 Lv2，胡萝卜解锁）→ 累计收获 12 次小麦 → 播种胡萝卜 → 收获 3 次胡萝卜`。

---

## 6. `theft` 偷菜

| 字段 | 类型 | 单位 | 说明 |
|---|---|---|---|
| `enabled` | bool | — | 总开关，可整体关闭偷菜（空服或内测期） |
| `dailyAttempts` | int | 次 | 攻方每天最多偷 10 次，每日 04:00 重置 |
| `perFarmDailyCap` | int | 次 | 同一个农场每天最多被偷 3 次（所有攻方合计） |
| `perPlotCooldownSeconds` | int | 秒 | 同一地块 24 小时内最多被偷 1 次 |
| `stealQuantity` | int | 个 | 每次从一块成熟地偷走 1 个单位 |
| `stealXp` | int | XP | 固定 0：偷菜不产出经验，防止变成最优升级路径 |
| `matchLevelRange` | int | 级 | 匹配 ±3 级 |
| `newbieProtectionSeconds` | int | 秒 | 注册 24 小时内不可被偷 |
| `logRetentionSeconds` | int | 秒 | 偷菜日志保留 7 天 |
| `npcFarms.count` | int | 个 | 3 个 NPC 农场，保证低 DAU 也有偷菜对象 |
| `npcFarms.levelOffset` | int | 级 | NPC 农场等级 = 玩家等级 + 0 |
| `npcFarms.refillSeconds` | int | 秒 | 被偷后 30 分钟补满 |
| `dogTiers[]` | array | — | 看门狗：`level` 档位、`blockRate` 拦截概率、`upgradeCost` 升到该档的价格 |

看门狗：Lv1 拦截 30%（500 币）、Lv2 50%（2,000 币）、Lv3 70%（8,000 币）。被拦截时**攻方次数照扣、不给货**。

单次偷取价值 = 目标地块作物的 `sellPrice` × `stealQuantity`：小麦 3 / 胡萝卜 12 / 土豆 32 / 玉米 110 / 番茄 170 / 南瓜 350 金币。

**v0.2 没有"同一攻方对同一农场"的冷却**。当前防刷依靠三条上限（攻方 10 次/天、单农场 3 次/天、单地块 24h 1 次）。如果需要更严，新增 `thiefPerFarmDailyCap` 即可，服务端只加一个计数。

---

## 7. `economy` 初始状态、地块、仓库

| 字段 | 类型 | 说明 |
|---|---|---|
| `startingState.coins` | int | 初始金币 500 |
| `startingState.level` / `xp` | int | 初始 Lv1 / 0 XP |
| `startingState.plotCount` | int | 初始 6 块地 |
| `startingState.storageLevel` | int | 初始仓库档位 1（60 格） |
| `startingState.dogLevel` | int | 初始无看门狗（0 档，拦截率 0） |
| `startingState.seeds[]` | array | 初始种子礼包：小麦 30、胡萝卜 10（免费，不计金币）。服务端需要种子库存；用完后按 `seedCost` 购买 |
| `land.freePlotCount` | int | 前 6 块免费 |
| `land.plots[]` | array | 第 7–24 块的价格与等级门槛，`plotIndex` / `unlockLevel` / `price`；合计 886,150 金币 |
| `storage.tiers[]` | array | 容量 60/120/180/240/300，升级价 0/200/600/1,800/5,400 |
| `storage.overflowBehavior` | string | 固定 `"auto_sell"`：仓库满时收获溢出部分按市价直接结算 |

`land.plots[]` 的字段：

| 字段 | 类型 | 说明 |
|---|---|---|
| `plotIndex` | int | 地块序号 7–24，必须连续且等于 `freePlotCount + 1` 起 |
| `unlockLevel` | int | 购买该地块所需等级；必须与 `levels[].plotCap` 自洽（该等级起 `plotCap ≥ plotIndex`） |
| `price` | int | 一次性购买价，金币 |

地块价格等价于 `price = round(300 × 1.5^(plotIndex−7) / 50) × 50`，表中数值为唯一权威。

新增顶层 `farm` 段描述农田网格，服务端据此校验 `plotIndex ≤ totalPlots`、客户端据此渲染 4×6 布局：

| 字段 | 类型 | 说明 |
|---|---|---|
| `farm.rows` / `farm.cols` | int | 4 行 × 6 列 |
| `farm.totalPlots` | int | 24 格；必须等于 `land.prices` 最后一项的 `plotIndex`，且不超过 `levels` 里最大的 `plot.count` |

---

## 8. 两端职责边界

| 计算 | 客户端 | 服务端 |
|---|---|---|
| 成熟倒计时 | ✅ 可用于展示 | ✅ 唯一判定 |
| 一键收获结算 | ❌ 只发请求 | ✅ 按 `crops[]` 结算并幂等判重 |
| 订单奖励 | ❌ 只做预览 | ✅ 按 §4 公式生成与发奖 |
| 新手任务进度 | ✅ 本地打勾 | ✅ 发奖以服务端为准 |
| 偷菜次数 / 被偷次数 / 冷却 | ❌ 不信任 | ✅ 两份计数 + 唯一索引 |
| 升级判定 | ✅ 进度条 | ✅ 只读 `levels[]` |

## 8.1 `social.neighbors`（邻居推荐，阶段 1 收尾）

| 字段 | 说明 |
|---|---|
| `candidateFilter.minAccountAgeSeconds` | 172,800（48 小时）以下为新手保护，不进推荐池 |
| `candidateFilter.lastLoginWithinSeconds` | 604,800（7 天）内登录过才入池 |
| `candidateFilter.excludeDailyStolenMax` | 当日已被本人偷满 3 次的目标不入选 |
| `candidateFilter.excludeTruce` | 休战（离线 ≥72h）账号不入选，因为它不可被攻击 |
| `candidateFilter.excludeSameTribe` | 阶段 1 配 `false`：没有 `tribe_id` 数据，服务端按配置**直接跳过该条**，不要查表；阶段 2 改 `true` 即可，代码不动 |
| `weights` | 可偷价值 0.40 / 等级接近 0.30 / 活跃度 0.20 / 新鲜度 0.10 |
| `valueBasis` | `mature_on_plot`：只算**田里已成熟**的作物数量 × 售价，不算背包、不算未成熟 |
| `valueNormalizeCoins` | 4,000：单块南瓜封盘价值 2,800，用 2,000 会让所有南瓜目标顶格，失去区分度 |
| `scoreFormula` | 服务端按此实现；`levelDiff` = abs(自己等级 − 目标等级) |
| `levelGapNormalizeLevels` | 10：等级差 ≥10 视为完全无交集记 0；16 级上限下 ±3 级得 0.7 |
| `activityBasis` | `last_login_at`：用最近登录，不用最近收获（收获时间依赖客户端上报，不可靠） |
| `freshBasis` | `last_stolen_pair_at`：最近一次"我偷他"的时间，不是账号注册时长 |
| `fallbackTiers` | 候选不足 20 时的降级顺序：放宽登录窗口到 30 天 → 去掉"当日偷满"过滤 → 取消未成熟降权 → 返回实际数量 |
| `activityScore` | 24h 内 1.0、72h 内 0.6、7 天内 0.2 |
| `freshScore` | 最近 7 天未被本人偷过 1.0，否则 0 |
| `unripeOnlyPenalty` | 只有未成熟作物的目标分数 ×0.5 |
| `tieBreaker` | 先比等级差、再比账号 ID |
| `resultCount` / `resetHour` / `manualRefreshPerDay` | 20 个 / 每日 4 点重置 / 手动刷新 1 次 |

## 8.2 服务端需要的字段与迁移

阶段 1 落地这两条规则，需要以下字段。改动都是加列 / 建表，不改现有列，可在业务低峰直接执行。

| 字段 / 表 | 类型 | 用途 | 迁移方式 |
|---|---|---|---|
| `account.last_login_at` | BIGINT (epoch s) | 活跃度因子；缺失时活跃分记 0 | 加列；回填 `GREATEST(last_logout_at, created_at)`；索引 `(last_login_at)` |
| `account.tribe_id` | BIGINT NULL | 阶段 2 的"排除同部落"，阶段 1 恒为 NULL | 加列，默认 NULL；阶段 2 上线时再建索引 |
| `account.created_at` | BIGINT | 48h 新手保护；已有则复用 | 若字段名不同（如 `create_time`）做一层映射，不改表 |
| `neighbor_pair(player_id, target_id)` | PK + `last_stolen_at` BIGINT | 新鲜度因子（最近 7 天是否偷过对方） | 新建表；无需回填，无记录即视为"没偷过"（分数 1.0） |
| `order_slot_state(player_id)` | `last_refill_point` BIGINT + `slots` JSON | 绝对时点刷新的幂等键 | 新建表；上线时初始化为"当前最近一个刷新点"，避免上线瞬间补 3 次 |

**绝对时点刷新的实现口径**（服务端 tick）：

```
now = 当前时间
latest = max{ t | t 的时:分 == refreshAtHours 中的某个整点，且 t <= now }
if state.last_refill_point < latest:
    补满空槽（只补一次）
    state.last_refill_point = latest
```

这样重启、跨天、NTP 回拨都不会漂；`refillIntervalSeconds` 只用于客户端计算"距下次刷新还有多久"的展示，服务端不读。

**阶段 1 不做的部分**：`excludeSameTribe` 配成 `false`，服务端按配置跳过该条，不要因为 `tribe_id` 为空去查表；阶段 2 把配置改成 `true` 即可，代码不用改。

## 9. 版本变化与差异说明

> 阶段 2 / 阶段 3 的数值不在本文件：见 [stage2_config.json](./stage2_config.json)（`--stage2`）与 [stage3_config.json](./stage3_config.json)（`--stage3`）。阶段 1 不读取这两个文件，本文件 0.5.2 的内容未因它们改动。

### v0.5.2（订单改绝对时点刷新 + 邻居推荐字段定稿）

`orders` 删除 `refreshIntervalSeconds`、新增 `refreshMode/refreshTimezone/refillIntervalSeconds/refillIntervalUsage/missedRefreshPolicy`，首单补 `persistentUntilTutorialStep/expires/exemptFromRefresh`；`social.neighbors` 补齐四项因子的基准字段、降级档位与归一化分母。同时补充服务端字段与迁移清单（§8.2）。

### v0.5.1（阶段 1 收尾：订单 24h 过期 + 邻居推荐）

`orders.ttlSeconds` 12h → 24h，新增 `expiryWarningSeconds`、`expireRule`；新增 `social.neighbors` 整套排序规则，替换线上的"最新账号优先"。数值核对：TTL 改动对 D1–D14 无系统性影响（9 次种子均值 D14 收入 51.6k → 54.7k，在 ±15% 波动内）。

### v0.5.0（登录礼包 + 链条去等级化）

新增 `tutorial.starterXp = 60`（登录即发、不进链）；第 6 步由"达到 Lv2"改为"播种胡萝卜"（40 XP），第 7 步由"播种胡萝卜"改为"收获 3 次胡萝卜"（30 XP），链条 XP 合计仍为 300、金币 350 不变。原因：AI 实测不跟链的玩家 31 分钟只有 120 XP，自然玩法到 Lv2 要 52–67 分钟；礼包把这条压到 35 分钟，同时删掉链条里唯一的等级条件，避免礼包把"达到 Lv2"变成空奖励。


### v0.4.1（修复 0.4.0 的 D1 进度死锁）

| 变更 | 内容 |
|---|---|
| `tutorial.steps` | 重排为 `收获 → 播种 → 出售 → 完成订单 → 累计收获 12 次小麦 → 达到 Lv2 → 播种胡萝卜`；XP 从 250 提到 300，前 5 步累计 230 ≥ Lv2 门槛 200 |
| `tutorial.orderingRule` | 新增，写明"前 5 步必须能在 Lv1 完成" |
| `economy.startingState.seeds` | 新增初始种子礼包：小麦 30、胡萝卜 10 |
| `orders.poolRule` | 新增 `unlocked_crops_only`，订单池只出已解锁作物 |

根因：旧链第 5 步要求"播种胡萝卜"，而胡萝卜要 Lv2、Lv2 只能靠后续步骤的 XP 去凑，形成等级自锁；D1 只能拿到 90 XP 左右，永远到不了 Lv2，第 7 块地（Lv3）也就永远解不开。改法是调整顺序与 XP 分布，而不是降低胡萝卜的解锁等级——后者会把"Lv2 解锁第二种作物"这个教学节奏打乱。

### v0.3.3（作物字段对齐服务端区间式表结构）

| 变更 | 内容 |
|---|---|
| `crops[].yield` | 拆成 `yieldMin` / `yieldMax`，当前两者恒相等（确定产量） |
| `orders.baseQuantity[]` | 每项补 `orderQtyMin` / `orderQtyMax`（该作物在可下单等级区间的上下界） |
| `orders.quantityMode` | 新增，固定 `"level_scaled"`，明确数量按等级公式算而不是区间随机 |

数值一个都没变。之所以拆字段：服务端的占位表是区间式结构，直接给单值需要它自己塞 `min = max`，容易在土豆、南瓜这类新作物上漏改；同时显式写下"不是随机"可以避免两套订单经济。

### v0.3.2（levels 段改成可直接替换服务端占位表的 16 级结构）

| 变更 | 内容 |
|---|---|
| `levels[]` | 补到 16 条（含满级）；新增 `cumulativeXp`（累计阈值）与 `plotCap`（地块上限） |
| `levels[].unlocks` | 移除 `plot` 项，只保留作物解锁；地块上限统一看 `plotCap` |
| `economy.land.prices` | 改名为 `land.plots[]`，每项补 `unlockLevel` |

原因：服务端现有的是"等级 + 累计阈值"结构的 10 级占位表，只给 `xpToNext` 需要服务端自己累加，容易错一位；地块门槛也散在 `unlocks` 里，不便于写购买校验。数值本身一个都没变。

### v0.3.1（新手链步骤重排）

第 5–7 步由"购买地块 → 播种胡萝卜 → 达到 Lv3"改为"播种胡萝卜 → 达到 Lv3 → 购买地块"。原因：第 7 块地要 Lv3 才解锁，原顺序会让"购买地块"这一步在 D1 无法执行。奖励总额不变（350 币 / 250 XP），其余字段未动。

### v0.3.0（农田扩到 4×6 = 24 格）

| 变更 | 内容 |
|---|---|
| `farm` 段 | 新增：4 行 × 6 列 × 24 格 |
| `levels[].unlocks` | Lv12/13/14/15 各补 1 个 plot 解锁，依次到 18/20/22/24 格；等级表与 XP 曲线未动 |
| `economy.land.prices` | 由 10 项扩到 18 项（第 7–24 块），公式从 1.85 倍改为 1.5 倍；7–16 块价格同步下调 |
| 未改动 | `crops`、`levels[].xpToNext`、`orders`、`tutorial`、`theft`、`storage`、`startingState` |

同步复核：等级总量仍 21,940 XP、新手链 350 币 / 250 XP、地块合计 886,150、看门狗 10,500、仓库 8,000。

### v0.2.0 为实现新增的字段（数值未变）

| 新增字段 | 理由 |
|---|---|
| `orders.refreshAtHours` | 订单按每天 0/6/12/18 点补槽，是绝对时间对齐，不能只靠"间隔 6 小时"，否则服务重启后会漂移 |
| `orders.firstOrder` | 新手链第 4 步要求"完成 1 个订单"，必须有固定订单兜底，否则新账号可能刷不出可完成的单 |
| `theft.npcFarms.*` | 低 DAU 时真实玩家池不足，NPC 农场是阶段 1 社交体验的兜底，需要可配置 |
| `storage.overflowBehavior` | 明确"溢出自动按市价结算"，避免客户端实现时做成"收获失败" |

改数值的流程：改 `mvp_config.json` → 跑 `python3 sim/balance_sim.py` 复核 D1–D14 → 更新 `version` → 双端同步。
