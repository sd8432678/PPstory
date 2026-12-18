# 阶段 2 多实例并发验证（staging）

- 时间：2026-12-18
- 版本：`0.6.0-stage2b` / `8261473`
- 拓扑：两个进程实例 **8090、8091**，共享同一个 MySQL（`ppstory_staging`）与同一个 Redis（db1）；
  与线上 8080/8081 的“同库同 Redis 的多实例”口径一致。验证期间 8080/8081（0.5.3）未改动。
- 复现脚本：`deploy/scripts/stage2-concurrency-check.py`（在 staging 主机上执行，脚本内地址为 8090/8091）

## 1. 场景与结论

22 项断言全部通过（A 组 9、B 组 5、C 组 8）。

### A. 同部落跨实例写

| 断言 | 结果 |
| --- | --- |
| 实例 A 帮收 + 实例 B 帮浇同时提交，均成功 | PASS |
| 部落 TP 一次累加 15+10=25（1225） | PASS |
| 互助流水恰好 2 条 | PASS |
| 两个实例对同一地块并发帮收：仅 1 次成功，另 1 次 `2114` | PASS |
| 同一地块只加一次 TP（+15） | PASS |
| 跨实例守夜：A 先挂、B 再挂，第二次 `refreshed=true`，库里仅 1 行 | PASS |

结论：帮收/帮浇/守夜的结算依赖 MySQL 事务与 `plots`/`tribe_aid_daily` 行锁，跨实例不会重复结算；
守夜是“刷新而非叠加”，跨实例写同一行也正确。

### B. 每日偷菜次数（跨实例）

| 断言 | 结果 |
| --- | --- |
| 同一攻击号 10 个并发请求（两实例各 5）：仅 1 次进入结算，其余 9 次 `1007 偷菜太频繁` | PASS |
| 第 5 次后另一实例 `/farm` 已看到 `used=5/remaining=5` | PASS |
| 顺序跨实例偷 10 次全部成功 | PASS |
| DB `used=10`，两实例 `steal_attempts` 完全一致且 `remaining=0` | PASS |
| 第 11 次 `1007 今日偷菜次数已用完`，`data.steal_attempts.remaining=0` | PASS |

结论：
- 5 秒冷却由 Redis `SETNX` 租约实现，是**跨实例共享**的，所以同一攻击号的并发请求天然被串行化，
  不会出现“两个实例各自判断还有次数”的重复扣减。
- 每日次数落在 MySQL `steal_attempts_daily`，单事务内 `SELECT ... FOR UPDATE` + 自增，跨实例不会丢计数或超扣。

### C. 部落订单结算行锁

初始布局：3 名成员，需求总量 `Q`；先分别交付 `Q/5`（共 3/5），然后两个实例**同时提交同一笔剩余 `2Q/5`**
（任一笔单独提交都会让订单满额）。

| 断言 | 结果 |
| --- | --- |
| 两人同时补足：仅 1 笔成功，另 1 笔 `2121 订单已结算或已作废` | PASS |
| 订单只结算一次（`status=settled`、`settled_at>0`） | PASS |
| 交付总量恰好等于需求，无重复入库 | PASS |
| 贡献人数 3，`allocations` 3 条 | PASS |
| 部落 TP 只加一次 100 | PASS |
| 奖励金币合计与 `allocations` 一致（逐项 `floor` 会有 ≤2 金币的取整差，符合公式） | PASS |

## 2. 验证中发现并修复的 P1

**现象（修复前 `0c8d33c`）**：两实例同时提交“补足最后一笔”时，两笔都返回成功，
`tribe_order_delivery` 合计已达到需求总量（80/80），但订单仍是 `open`、`settled_at=0`、
`allocations=[]`、TP 与奖励都没发。原因：`DeliverTribeOrder` 只锁了账号行、交付行，
**没有锁订单行**；两个事务各自按旧快照判断“未满”，都只写入自己的交付，合计刚好满额却没人触发结算。

**修复（`8261473`）**：
- 交付事务开始时先 `SELECT status FROM tribe_order WHERE id=? FOR UPDATE`，把同一订单的交付串行化；
- 结算时 `UPDATE tribe_order SET status='settled', settled_at=? WHERE id=? AND status='open'`，
  `RowsAffected=0` 视为已被其他实例结算，整事务回滚（避免重复发奖）。
- 回归：`internal/store/mysql/tribe_order_concurrency_test.go`（需 `PPSTORY_TEST_MYSQL_DSN`，并发两笔整单交付，
  断言恰好 1 笔成功、`delivered=40`、TP 只 +100、已结算订单再交付返回 `ErrConflict`）。

修复后在 `8261473` 上重跑 22 项断言全部通过。

## 3. 结论与限制

- 阶段 2 的跨实例并发写入满足上线要求：同部落互助、每日偷菜次数、订单结算均无重复结算/丢计数。
- 每日次数的“并发”在业务上被 5 秒冷却先行串行化；极端情况下的计数原子性由 DB 行锁兜底。
- 本次临时实例为 8090/8091（同库同 Redis 的双实例口径），8080/8081 仍是 0.5.3；
  生产发布需按 runbook 滚动升级两个实例。
- 未覆盖：WebSocket 跨实例事件（阶段 1 已验证 Redis pub/sub）、MySQL 主从/网络分区场景。
