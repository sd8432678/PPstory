# 数据模型初稿

数据库已确认 **MySQL 8.x**（线上实际 8.4.13，已在实机完成建表与业务联调）；建表脚本见 [deploy/sql/0001_init.sql](../deploy/sql/0001_init.sql)。
作物、道具、生长时间等静态配置**不入库**，放服务端配置，便于调参与灰度。

## 1. 聚合关系

```
Account 1 ── N Plot            地块（account_id + plot_index 主键）
Account 1 ── N InventoryItem   仓库（account_id + item_id 主键）
Account 1 ── N Order           订单（account_id + status + expires_at 索引）
Order   1 ── N OrderItem       订单条目（direction = require / reward）
Account 1 ── N StealRecord     偷菜流水（thief / victim 两个查询方向）
```

`Account` 是聚合根：农场、仓库、订单在同一个事务里读写；偷菜流水独立追加，靠唯一索引去重。

## 2. 核心结构

### Account 账号

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | string | `acc_` + 20 位 hex |
| device_id | string | 游客设备号，唯一；后续接渠道时另加 `channel + open_id` |
| nickname | string | 展示名，≤16 字符 |
| level | int | 等级，由 `levels` 表按累计经验推导，作物与地块解锁用 |
| coins | int64 | 金币（软货币） |
| exp | int64 | 经验；收获按作物 `exp` 单次结算（小麦 1 / 胡萝卜 5 / 土豆 10 / 玉米 24 / 番茄 36 / 南瓜 56），订单按封盘值发 |
| plot_count | int | 已解锁地块数，默认 **6**（总容量 24）；`Plots` 预置到最大地块数 |
| quest_step | int | 新手链已完成步数，按步发放 XP |
| quest_counters | json | 新手链计数器（`harvest_count` 类步骤），键为步骤 ID |
| inventory_items | 表 | 仓库物品与数量；种子通过 `POST /api/v1/shop/seeds/buy` 购买，价格取作物 `seed_price` |
| flags | uint64 | 账号标记位；`bit0 = STARTER_XP_GRANTED`，用于启动经验 60 XP 的一次性发放 |
| is_npc | bool | NPC 农场标记；NPC 不走 48h 新手保护、推荐排序永远在真实玩家之后、偷菜受每日上限硬拦 |
| last_refill_at | int64 | 0.4.7 的订单刷新点；0.5.2 起只做回滚兼容写入，权威值在 `order_slot_state.last_refill_point` |
| last_login_at | int64 | 最近登录时间（epoch 秒），服务端权威；邻居活跃度只看它，登录时刷新 |
| tribe_id | int64/null | 部落 ID；阶段 1 恒 NULL，索引留到阶段 2 |
| created_at / updated_at | int64 | Unix 毫秒 |

### Plot 地块

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| index | int | 0 基下标 |
| unlocked | bool | 是否已解锁；未解锁地块只读展示 |
| state | string | 持久化仅 `empty` / `growing`；`ripe` 由 `ripe_at` 推导 |
| crop_id | string | 作物 ID，空表示无作物 |
| planted_at | int64 | 播种时间（毫秒），同时参与偷菜茬标识 |
| ripe_at | int64 | 成熟时间 = planted_at + grow_seconds*1000 |
| yield_total | int | **播种时封盘**的产量，之后不再变化 |
| stolen_qty | int | 累计被偷数量 |
| steal_count | int | 被偷次数（展示用） |

### Order / OrderItem 订单

| 字段 | 说明 |
| --- | --- |
| id | `ord_` + 20 位 hex |
| account_id | 所属玩家 |
| status | `open` / `completed`；过期即从槽位移除（行也删除），等刷新点补新单 |
| reward_coins | 金币奖励（生成时封盘 = `round(Q × 售价 × 1.6)`；新手首单固定 58） |
| reward_exp | 经验奖励（生成时封盘 = `round(Q × 作物经验 × 0.6)`；新手首单固定 7） |
| requirements | 需求物品列表（拆表） |
| reward_items | 额外奖励物品（拆表，MVP 为空） |
| created_at / expires_at / completed_at | 毫秒时间戳；`expires_at = 0` 表示不参与 TTL/刷新（新手首单小麦 ×12） |

### StealRecord 偷菜记录

| 字段 | 说明 |
| --- | --- |
| id | `stl_` + 20 位 hex |
| thief_id / thief_nickname | 小偷账号与昵称快照 |
| victim_id / victim_nickname | 受害者账号与昵称快照 |
| plot_index | 被偷地块 |
| crop_id | 作物 |
| qty | 偷取数量（默认 1） |
| cycle_key | `victimID:plotIndex:plantedAt`，标识“某一茬” |
| created_at | 毫秒时间戳 |

昵称做快照，避免查询流水时回表关联账号，也保留历史展示。

## 3. 结算不变量

1. `0 ≤ stolen_qty ≤ yield_total`；`收获量 + 被偷量 = yield_total`（每茬闭合）。
2. `yield_total` 只在播种时写入，收获/偷菜均不改动，避免“先偷后收”改变产量口径。
3. 同一 `(thief_id, cycle_key)` 最多一条偷菜记录，是防重复结算的最终闸门。
4. 订单状态机：`open → completed`；`open` 到期直接移出槽位（等刷新点补新单），不可逆向；交付时重新校验库存。
5. 金币/仓库只在事务内增减，校验与扣减必须在同一事务，禁止先查后扣。
6. 地块 `ripe` 不是持久化状态，避免定时任务改状态导致漏结算；所有读写都按 `ripe_at` 现算。
7. 订单刷新只比较“已处理的刷新点”和“当前最近刷新点”，同一刷新点最多补一次；客户端断开再久也只补一次（single_refill）。
8. 邻居可偷价值必须与偷菜结算同源：只用 `yield_total − stolen_qty` 且已成熟的地块，不读背包、不读未成熟地块。

## 4. MySQL 表与索引

统一：InnoDB、`utf8mb4`、主键字符串、时间 `BIGINT` 毫秒。

### accounts

```sql
PRIMARY KEY (id),
UNIQUE KEY uk_accounts_device (device_id),
KEY idx_accounts_created (created_at),
KEY idx_accounts_last_login (last_login_at)
```

- `uk_accounts_device`：游客登录幂等，天然防并发重复建号。
- `idx_accounts_created`：注册时间排序（兼容旧查询）。
- `idx_accounts_last_login`：邻居候选按最近登录过滤/排序（0011 迁移）。

### plots

```sql
PRIMARY KEY (account_id, plot_index),
CONSTRAINT fk_plots_account FOREIGN KEY (account_id) REFERENCES accounts(id) ON DELETE CASCADE
```

- 账号创建时把 `0..max_plots-1` 全部预置，避免运行期插行与索引分裂；未解锁行 `unlocked=0`。
- `levels` 表字段：`level / cumulative_xp / xp_to_next / plot_cap`；判级只用 `cumulative_xp`，最高级 `xp_to_next=NULL`。
- 地块购买配置：`index(7..24) / unlock_level / price`；购买要求 `plot_count < 当前等级 plot_cap`、`level >= unlock_level`、金币足够。
- 作物解锁等级：小麦 1、胡萝卜 2、土豆 4、玉米 6、番茄 9、南瓜 12。
- 按 `account_id` 聚簇读取整块农场，读放大可控。
- 注意：如果以后调大 `max_plots`，需要写迁移给存量账号补地块行。

### inventory_items

```sql
PRIMARY KEY (account_id, item_id),
CONSTRAINT fk_inventory_account FOREIGN KEY (account_id) REFERENCES accounts(id) ON DELETE CASCADE
```

- 只存正数；读取过滤 `qty > 0`。
- 保存时按“全量覆盖”落库：同一事务内先 `DELETE FROM inventory_items WHERE account_id=?` 再写入当前快照。只做 upsert 的话，出售把物品卖到 0 后内存删了键、DB 旧行仍在，下次读取会把卖掉的产物还原（0.4.6 修复的 P0）。

### orders

```sql
PRIMARY KEY (id),
KEY idx_orders_account_status (account_id, status, expires_at),
CONSTRAINT fk_orders_account FOREIGN KEY (account_id) REFERENCES accounts(id) ON DELETE CASCADE
```

- `(account_id, status, expires_at)` 覆盖“我的待接订单”“过期扫描”两类查询。
- 0.5.2 起过期订单与新手机制移除的首单会从表里删除（`DELETE ... id NOT IN 当前聚合`），只保留 `open` 与 `completed` 历史。

### order_items

```sql
PRIMARY KEY (order_id, direction, item_id),
KEY idx_order_items_item (item_id),
CONSTRAINT fk_order_items_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE CASCADE
```

- `direction` 区分需求/奖励，主键天然防同一订单重复条目。
- `idx_order_items_item` 为后续“某道具被哪些订单需要”的活动统计预留。

### steal_records

```sql
PRIMARY KEY (id),
UNIQUE KEY uk_steal_thief_cycle (thief_id, cycle_key),
KEY idx_steal_victim (victim_id, created_at),
KEY idx_steal_thief (thief_id, created_at)
```

- `uk_steal_thief_cycle`：并发重复偷菜时，第二个事务提交会报 1062，服务端转成业务冲突，保证不会重复加物品。
- 两个方向索引分别服务“谁偷了我”“我偷了谁”，按时间倒序分页。

### NPC 农场

- `config.theft.npcFarms` 定义 3 个固定农场（key/nickname/level/plots），启动时按 `device_id = npc_<key>` 建号或对齐模板，账号标记 `accounts.is_npc = 1`；
- NPC 是普通账号：地块、封盘产量、偷菜流水、`neighbor_pair`、每日被偷统计全部走同一套表与结算，不做特殊分支（唯一差异是 `is_npc` 带来的新手保护豁免、排序与每日上限硬拦）；
- 地块模板写入 `plots`：`state=growing`、`ripe_at=now`、`yield_total` 取配置，`planted_at` 按作物生长时长回推；
- 恢复任务每 `npcRespawnSeconds`（线上 1800 秒）把配置地块重置为成熟满产（`stolen_qty=0`、新 `planted_at` 即新茬），NPC 自己不会收获；
- 因 NPC 是真实行，删号会级联清理 `plots` / `inventory_items` / `orders` / `neighbor_pair`；`steal_records` 无外键，测试数据需手工清理。

### neighbor_pair

```sql
PRIMARY KEY (player_id, target_id),
CONSTRAINT fk_neighbor_pair_player FOREIGN KEY (player_id) REFERENCES accounts(id) ON DELETE CASCADE,
CONSTRAINT fk_neighbor_pair_target FOREIGN KEY (target_id) REFERENCES accounts(id) ON DELETE CASCADE
```

- 只记“小偷→目标最近一次偷成功的时间”（毫秒），偷菜成功与 `steal_records` 在同一事务内 upsert。
- 无记录视为“7 天内没偷过”，新鲜度因子得 1.0；有记录且 7 天内则 0 分。
- 不参与偷菜去重（去重仍靠 `steal_records` 唯一键），只服务邻居推荐。

### order_slot_state

```sql
PRIMARY KEY (player_id),
CONSTRAINT fk_order_slot_state_player FOREIGN KEY (player_id) REFERENCES accounts(id) ON DELETE CASCADE
```

- `last_refill_point`（毫秒）是刷新幂等的唯一依据：`latest > last_refill_point` 才补满空槽并前移，**不累加时间**。
- `slots` 是当前订单 ID 的 JSON 快照，仅用于排查“哪个槽位空着”，订单内容仍以 `orders` 为准。
- 0011 迁移按 Asia/Shanghai 的 0/6/12/18 把存量账号初始化为当前最近刷新点，避免上线瞬间连补。

### schema_migrations

记录已执行脚本版本，便于上线核对与回滚。

## 5. 事务与并发

MySQL 仓储实现（`internal/store/mysql/mysql.go`）：

- `Update(fn)` 开启单事务；`tx.Account(id)` 用 `SELECT ... FOR UPDATE` 锁账号行，随后读取地块、仓库、订单。
- 结算函数返回 `nil` 才提交，返回错误整体回滚。
- 偷菜同时锁小偷与受害者两个账号；按固定顺序读取（先 thief 后 victim）降低死锁概率。
- 捕获 MySQL `1213`（死锁）/`1205`（锁等待超时）自动重试 3 次，业务函数必须可重放。
- 偷菜流水在提交前 `INSERT`，唯一键冲突直接回滚并返回 `ErrConflict`。

内存仓储语义相同：全局互斥锁 + 事务副本 + 成功才写回，便于单测覆盖结算逻辑。
MySQL 实现已在 150.158.110.58 的 MySQL 8.4.13 上完成实机联调（建表、注册、播种、收获、订单落库），测试数据已清理。

## 6. 落地步骤

1. 创建库与账号（示例，按实际环境改）：

```sql
CREATE DATABASE ppstory DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE USER 'ppstory'@'%' IDENTIFIED BY '<password>';
GRANT SELECT, INSERT, UPDATE, DELETE ON ppstory.* TO 'ppstory'@'%';
```

2. 执行建表：`mysql -h <host> -u ppstory -p ppstory < deploy/sql/0001_init.sql`。
3. 备份：`mysqldump --single-transaction --routines ppstory > ppstory_$(date +%F_%H%M).sql`。
4. 启动时切换驱动：`PPSTORY_STORAGE_DRIVER=mysql` + `PPSTORY_MYSQL_DSN`。
5. 验证：账号创建、播种/收获、偷菜唯一性、订单交付各跑一遍；核对 `plots` 行数 = 账号数 × `max_plots`。
6. 回滚：保留旧二进制，切换回 `memory` 只适用于演示环境；生产回滚需恢复备份并回退二进制。

## 7. 待确认的数据设计

| 议题 | 现状 | 建议 |
| --- | --- | --- |
| 会话存储 | 已迁移 Redis（`ppstory:session:*`） | 多实例共享，TTL 720h |
| 好友/拜访关系 | 邻居推荐已实现（四因子 + fallback + `neighbor_pair` 新鲜度）；尚无好友关系表 | 阶段 2 加 `friendships` 与 `tribe_id` 索引 |
| 支付订单 | 未实现 | 独立 `pay_orders` 表，渠道单号唯一，回调幂等发货，不复用游戏订单 |
| 道具/作物配置 | 配置文件 | 后续可入库并加版本，或接配置中心 |
| 地块解锁 | 已实现：6 格初始 + 18 格等级/金币解锁，见 `levels` 表、`plot_unlocks` 配置与 0003/0005 迁移 | 价格与门槛均在服务端配置，客户端只读下发值 |
| 偷菜冷却 | 已迁移 Redis（`SET NX EX`） | 多实例共享，无需额外表 |
| 数据归档 | 无 | 偷菜流水按月归档/分区，避免无限增长 |
| 软删除/合规 | 无 | 账号注销需脱敏 device_id、保留必要流水 |
