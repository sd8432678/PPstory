# 部署与联调环境

- 服务器：`150.158.110.58`（OpenCloudOS 9.6）
- 部署方式：systemd（非容器）
- 版本：线上 `0.4.7`（2026-12-18 08:14 部署；8080/8081 双实例，8082 为订单过期 staging）
- MySQL `8.4.13`，Redis `7.2.15`
- 部署时间：2026-12-17（CST）

## 1. 目录与文件

| 路径 | 说明 |
| --- | --- |
| `/opt/ppstory/bin/ppstory-server` | 当前运行二进制（A，8080） |
| `/opt/ppstory/bin/ppstory-server-0.4.7` | staging（8082）使用的 0.4.7 二进制 |
| `/opt/ppstory/bin/ppstory-server.prev` | 上一版本，用于回滚 |
| `/etc/ppstory/config.json` | 生产配置 A（storage=mysql，redis=127.0.0.1:6379 db0，8080） |
| `/etc/ppstory/config-b.json` | 生产配置 B（同库同 Redis，仅端口 8081） |
| `/etc/ppstory/config-staging.json` | staging 配置（独立库、Redis db1、订单 TTL 120s） |
| `/etc/ppstory/ppstory.env` | A/B 环境变量（root:ppstory 640，含 MySQL DSN、Redis 密码） |
| `/etc/ppstory/ppstory-staging.env` | staging 环境变量（DSN 指向 ppstory_staging，Redis db1） |
| `/etc/systemd/system/ppstory-server.service` | A 单元 |
| `/etc/systemd/system/ppstory-server-b.service` | B 单元（8081） |
| `/etc/systemd/system/ppstory-server-staging.service` | staging 单元（8082） |
| `/root/ppstory-deploy/scripts/backup.sh` | 每日备份脚本（cron 03:30） |
| `/root/ppstory-deploy/scripts/restore-drill.sh` | 恢复演练脚本（导入临时库比对行数） |
| `/root/ppstory-deploy/scripts/monitor.sh` | 基础监控（cron 每分钟） |
| `/root/ppstory-deploy/` | 部署记录、SQL、备份目录 |
| `/root/ppstory-deploy/backups/` | 部署前/每日 MySQL 备份（mysqldump + 行数快照） |
| `/root/ppstory-deploy/logs/` | backup.log、alerts.log、restore_drill_*.log、incidents/ |
| `/root/ppstory-deploy/metrics/` | monitor.jsonl（每分钟每实例一行） |

服务以专用用户 `ppstory` 运行，日志走 journald；`ProtectSystem=strict`、`NoNewPrivileges=true` 等加固已开启。

## 2. 启停与日志

```bash
systemctl status ppstory-server
systemctl restart ppstory-server
systemctl stop ppstory-server
systemctl is-enabled ppstory-server

# 实时日志（JSON 结构化）
journalctl -u ppstory-server -f
journalctl -u ppstory-server -n 100 --no-pager
```

启动成功日志应包含：

```json
{"msg":"Redis 已接入","addr":"127.0.0.1:6379","instance_id":"inst_..."}
{"msg":"PPstory 服务端启动","addr":"0.0.0.0:8080","storage":"mysql","version":"0.4.0"}
```

健康检查：`curl http://127.0.0.1:8080/healthz`

## 3. 端口与安全

| 端口 | 监听 | 说明 |
| --- | --- | --- |
| 22 | 0.0.0.0 | SSH |
| 8080 | 0.0.0.0 | 游戏 API + WebSocket（实例 A） |
| 8081 | 0.0.0.0 | 游戏 API + WebSocket（实例 B，多实例并行验证） |
| 8082 | 0.0.0.0 | 订单过期 staging（独立库、短 TTL，勿当生产用） |
| 3306 | 127.0.0.1 | MySQL，仅本机 |
| 6379 | 127.0.0.1 | Redis，仅本机 |

- 未修改云安全组；8080 当前从公网可达（已用外部请求验证 `/healthz`）。
- 3306/6379 未对公网开放；MySQL/Redis 均只监听回环。
- 当前 API 为 **HTTP 明文**，仅用于联调；正式上线前应加域名与 HTTPS（或在 SLB/Nginx 终止 TLS）。

## 4. 备份与回滚

部署前已执行：

```bash
mysqldump --single-transaction --routines ppstory \
  > /root/ppstory-deploy/backups/ppstory_before_deploy_<时间戳>.sql
```

日常备份：`mysqldump --single-transaction --routines ppstory > /root/ppstory-deploy/backups/ppstory_$(date +%F_%H%M).sql`

**二进制回滚**：

```bash
systemctl stop ppstory-server
cp -p /opt/ppstory/bin/ppstory-server.prev /opt/ppstory/bin/ppstory-server
systemctl start ppstory-server
curl -s http://127.0.0.1:8080/healthz
```

**数据库回滚**（仅在确认数据损坏时）：

```bash
systemctl stop ppstory-server
mysql ppstory < /root/ppstory-deploy/backups/ppstory_before_deploy_<时间戳>.sql
systemctl start ppstory-server
```

**配置回滚**：`/etc/ppstory/config.json` 与 `/etc/ppstory/ppstory.env` 修改前先 `cp` 备份，回滚后 `systemctl restart`。

回滚检查清单：`systemctl is-active`、`ss -lntp | grep 8080`、`journalctl` 启动日志、`/healthz`、MySQL 表行数。

## 5. 已验证项（真实 MySQL + Redis）

- 游客登录创建账号：24 块总容量、开局 6 块解锁、18 块锁定，初始种子小麦 30 / 胡萝卜 10，3 个订单（首单固定小麦 ×12），MySQL 落库正确。
- 地块解锁：按策划 16 级表校验；Lv2 因 `plot_cap=6` 被拒（`1003`）；Lv3 + 500 金币解锁第 7 块，扣 300 后余 200、`plot_count=7`；同一幂等键重放不重复扣费。
- 第 24 块下发 `required_level=15, unlock_cost=295600`；`/catalog` 返回 `max_level=16` 与 16 级完整表。
- 幂等：同一 `Idempotency-Key` 重复播种，响应完全一致，种子只扣一次；Redis 中结果 TTL 600s。
- 偷菜：成功后立即重复请求返回 `1007`（Redis 冷却）；冷却结束再偷同一茬返回 `1005`（MySQL 唯一索引防重）；受害者收获产量 = 封盘产量 - 被偷数量。
- 会话：登录令牌存 Redis，登出即删除；未带令牌返回 `1002`。
- WebSocket：`hello` / `pong` 正常；在线状态键在连接期间存在、断开即删除。
- 公网：经外部请求 `http://150.158.110.58:8080/healthz` 返回 `code=0`。
- 验证完成后测试账号已删除，`accounts/plots` 为 0 行。

## 6. 客户端联调

- HTTP Base：`http://150.158.110.58:8080`
- WebSocket：`ws://150.158.110.58:8080/ws?token=<token>`
- 先 `GET /api/v1/catalog` 拉作物与规则；再 `POST /api/v1/auth/guest` 登录。
- 写接口建议带 `Idempotency-Key`；收到 `1007` 按提示秒数退避；收到 `1005` 视为状态冲突（未成熟/已偷/订单结束）。
- 倒计时用响应里的 `server_time` 校准，结算以服务端返回为准。
- 当前作物生长时间为联调值（20/45/90/180 秒），上线前需调整。
- WebSocket 断线后指数退避重连，重连成功先拉一次 `/farm` 与 `/orders` 校准。

## 7. 0.4.6 部署记录（2026-12-17 21:06）

修复线上 P0：出售把某个产物卖到 0 后，`inventory_items` 里旧行没有被删除（`saveAccount` 只做 upsert），下一次读取会把卖掉的产物“还原”回来。

- 现象：`POST /warehouse/sell {wheat,3}` 返回 200、金币 +9，紧接着 `GET /inventory` 小麦又是 3 个；只卖一部分时正常（upsert 覆盖了数量）。
- 修复：仓库改为“全量覆盖”落库 —— 同一事务内先 `DELETE FROM inventory_items WHERE account_id=?`，再写入当前快照（跳过 qty≤0）。同一处修复也覆盖交付订单扣物品的场景。
- 线上复验：卖光 3 个小麦 → 库存无小麦、`inventory_items` 行数 0；再卖 1 个返回 `1006 小麦 不足，当前 0 个`；补 5 个卖 2 个 → 剩 3 个。
- 影响面：0.4.2–0.4.5 期间把某个产物卖到 0 的账号，DB 里还留着旧行，表现为“幽灵库存”。没有出售流水，无法逐笔还原；当前 45 个账号基本都是测试账号，如需清除请策划确认后统一重置测试期仓库。

### 关于 0.4.5 切换窗口的 500/1500

那个窗口不是重启本身的问题，是我这次发布的一个事故：先跑迁移再换二进制，但换上的二进制里 `saveAccount` 仍引用已被替换的列名 `login_gift_claimed`，导致**所有账号写入**报 `Error 1054`，收获/播种/出售都返回 500/1500；重建并替换正确二进制后立即恢复（约 2 分钟）。

经验与约束：

- 迁移与二进制必须在同一维护窗口成对发布，且发布前用新二进制在本机跑一次启动 + 一次写接口自检，不要只看 `/healthz`。
- **避开有成熟作物的时段发布**：切换窗口内的写请求会失败，成熟作物地块的收获恰好是最容易被玩家触发的写操作；建议选整点前后低活跃期，或提前公告维护窗口。

## 7.1 0.4.5 部署记录（2026-12-17 20:58）

按策划 0.5.0 定稿实现：

- `tutorial.starter_xp = 60`：账号创建时写入，用 `accounts.flags` 的 `STARTER_XP_GRANTED`（bit0）幂等；不占 steps、不计入 steps 合计。
- 新手链 7 步改为全行为条件，每步发金币 + XP：收获 3 次小麦 20/40、播种 6 块 30/40、出售 10 个 50/40、完成 1 单 80/60、累计收获 12 次小麦 60/50、播种胡萝卜 40/40、收获 3 次胡萝卜 70/30，合计 350 金币 / 300 XP。
- 收获类步骤按**收获事件次数**计数（一次收 3 块地算 3 次），出售按件数累计。
- 启动断言覆盖 `plant` 与 `harvest_count` 两类作物步骤：作物解锁等级不得高于「启动经验 + 前序步骤 XP」对应等级。

迁移 `0009_account_flags_starter_xp.sql`：新增 `accounts.flags`，并对存量 40 个账号补发一次 60 XP 并置位。

线上复验：新建账号 `starter_xp=60、exp=60、Lv1`；重复登录不再返回 `starter_xp` 且 exp 仍 60；`/newbie` 7 步 / 350 币 / 300 XP；连收 3 块小麦后第 1 步 `progress=3/3`，实发 20 币 + 40 XP；catalog `rules.tutorial` 与 `starter_xp` 正常下发。验证账号已清理。

## 7.1 0.4.4 部署记录（2026-12-17 20:15）

拆分错误码：新增 `1008 金币不足`，`1006` 只保留“种子/产物等物品不足”语义。涉及解锁地块、购买种子两处扣金币的校验，无数据库变更。

线上复验：购买 1000 个小麦种子 → `400/1008 金币不足，需要 6000，当前 200`；出售 5 个小麦（库存 0）→ `400/1006 小麦 不足，当前 0 个`；未解锁作物 → `403/1003`。验证账号已清理。

## 7.1 0.4.3 部署记录（2026-12-17 19:59）

新增种子商店（`GET /api/v1/shop/seeds`、`POST /api/v1/shop/seeds/buy`），价格取作物配置 `seed_price`，无数据库变更。

部署：备份旧二进制 `backups/ppstory-server.prev_2026-12-17_1959` → 替换 0.4.3 → 重启 → `/healthz` 返回 `0.4.3`。

线上复验：Lv1 商店只有小麦种子（6 金币、持有 30）；买 5 个扣 30 金币、库存变 35；同 `Idempotency-Key` 重放不重复扣费；买胡萝卜（需 Lv2）`403/1003`；数量 0 `400/1001`；数量 1000 金币不足 `400/1006`。验证账号已清理。

## 7.1 0.4.2 部署记录（2026-12-17 18:57）

修复：新手链进度改为“按累计口径计数”，动作发生在轮到该步骤之前也照常计数，轮到该步骤时一次性补齐。

修复前故障：先收获→先出售→再播种，`q3 出售` 因出售时尚未轮到而永久 0/1；`q4 订单` 因此也永远不记；`q5` 计数到 12/12 但步骤未轮到，`done=false`，50 XP 不发。

部署：备份旧二进制 `backups/ppstory-server.prev_2026-12-17_1857` → 替换 0.4.2 → `systemctl restart` → `/healthz` 返回 `0.4.2`。

线上复验（真实 API + 数据库）：

| 动作 | 完成步数 | 已发 XP |
| --- | --- | --- |
| 收获一次 | 1 | 40 |
| 出售（此时轮到播种）→ 再播种 | 3 | 120 |
| 交付首单 | 4 | 180 |
| 第 12 次小麦收获 | 5 | 230（越过 Lv2 的 200） |
| 下一次动作（播种） | 6 | 260（Lv2 步骤不与 q5 同次连锁） |
| 播种胡萝卜 | 7 | 300 |

结束状态 `level=2, exp=309`（300 任务 XP + 收获经验），第 7 块地门槛仍为 Lv3。验证账号已清理。

## 7.2 0.4.1 部署记录（2026-12-17 18:32）

部署前：`mysqldump` 全库备份 `backups/ppstory_before_0.4.1_2026-12-17_1828.sql`（47KB），旧二进制备份 `backups/ppstory-server.prev_2026-12-17_1825`，旧配置备份 `backups/config.json.prev_2026-12-17_1830`。

执行顺序：`0006_order_reward_exp` → `0007_recalc_account_level` → `0008_newbie_chain` → 替换二进制（0.4.1）→ 替换 `/etc/ppstory/config.json` → `systemctl restart`。

启动日志：

```json
{"msg":"Redis 已接入","addr":"127.0.0.1:6379","instance_id":"inst_d4bb..."}
{"msg":"PPstory 服务端启动","addr":"0.0.0.0:8080","storage":"mysql","version":"0.4.1"}
```

线上验证（`127.0.0.1:8080`）：

- `/healthz` → `version 0.4.1`，8080 正常监听。
- `/catalog`：6 种作物参数（120/900/3600/14400/28800/57600 秒，确定产量，种子价/售价/XP 全对）；`max_level=16`；`order_pool_rules=unlocked_crops_only`；新手链 7 步 XP `[40,40,40,60,50,30,40]`。
- 新账号：6 块解锁、初始种子 30/10、首单小麦 ×12 且 `expires_at=0`（58 币）。
- 仓库出售：`POST /api/v1/warehouse/sell` 5 个小麦 → 15 币，单价来自服务端；超库存 `1006`；种子 `1001`（接口不再 404）。
- 偷菜冷却：连续三次偷未成熟地块均返回 `1005`，没有变成 `1007`，失败不消耗冷却。
- 老账号等级：`exp=61, level=2` 的账号登录后返回 `level=1`；迁移 0007 也把存量账号统一按累计 XP 重算（原 `exp=61` 账号落库为 1 级）。
- 测试账号清理：`e2e_8iim11uh_%` 三条已删（先删 `steal_records` 再删 `accounts`），`accounts/plots/orders/inventory_items/steal_records` 残留均为 0；本轮验证账号 `e2e_041_verify_%` 同样已清理。

回滚：二进制用 `backups/ppstory-server.prev_2026-12-17_1825`，配置用 `backups/config.json.prev_2026-12-17_1830`；0008/0007/0006 为向后兼容新增（多列/多表列），回滚旧二进制前建议先恢复备份库。

## 8. 每日备份与恢复演练（2026-12-18）

脚本（仓库内 `deploy/scripts/backup.sh`，服务器 `/root/ppstory-deploy/scripts/backup.sh`）：

- `mysqldump --single-transaction --quick --routines --triggers --events --set-gtid-purged=OFF` → `gzip -9`，文件 `backups/ppstory_<时间戳>.sql.gz`（600）；
- 校验 `gzip -t` 与 `-- Dump completed` 标记，失败写 `logs/backup.log` 并以非 0 退出；
- 同时落一份 `<dump>.counts`（逐表精确 `COUNT(*)`），供恢复演练比对；
- 保留策略：删除超过 7 天的 `ppstory_*.sql.gz` 与 `.counts`，删除路径写日志。

定时：`/etc/cron.d/ppstory-backup`

```cron
30 3 * * * root /root/ppstory-deploy/scripts/backup.sh
```

线上验证（改 `*/2` 观察 cron 实际调度后改回 03:30）：

```text
[2026-12-18 07:56:47] 开始备份 db=ppstory -> .../ppstory_2026-12-18_075646.sql.gz
[2026-12-18 07:56:47] 备份成功 size=15731
[2026-12-18 07:58:01] 开始备份 ...（cron 触发）
[2026-12-18 07:59:59] 保留策略：>7 天的已清理，现存 3 份
/root/ppstory-deploy/backups/ppstory_2026-12-08_033000.sql.gz  ← 造旧文件后确实被删除
```

恢复演练（`deploy/scripts/restore-drill.sh`，真实导入临时库再比对）：

```text
恢复演练开始 2026-12-18 08:00:03
备份文件: .../ppstory_2026-12-18_075959.sql.gz (15750 字节)
临时库: ppstory_restore_20261218_080003
TABLE                        SOURCE   RESTORED   EXPECTED RESULT
accounts                         47         47         47 OK
inventory_items                 104        104        104 OK
levels                           16         16         16 OK
order_items                     231        231        231 OK
orders                          192        192        192 OK
plots                          1128       1128       1128 OK
schema_migrations                 8          8          8 OK
steal_records                     5          5          5 OK
表数量: 源 8 / 恢复 8；索引数量: 源 15 / 恢复 15
临时库已删除
结果: 通过（行数快照一致，表/索引数量一致）
```

报告落盘：`/root/ppstory-deploy/logs/restore_drill_2026-12-18_080003.log`。
staging 的 `ppstory_staging` 不参与每日备份（临时环境，可随时从生产备份重建）。

回滚：`mysql -uroot ppstory < <dump 文件>`（先停服务）；演练脚本不写生产库，只建/删临时库。

## 9. 基础监控（2026-12-18）

`/root/ppstory-deploy/scripts/monitor.sh`，cron 每分钟：

```cron
PPSTORY_TARGETS=8080:ppstory-server 8081:ppstory-server-b 8082:ppstory-server-staging
* * * * * root /root/ppstory-deploy/scripts/monitor.sh
```

采集项与阈值：

| 项 | 方式 | 告警阈值 |
| --- | --- | --- |
| 服务存活 | `curl /healthz` + `systemctl is-active` | 健康检查失败或非 active → CRIT |
| 磁盘水位 | `df -P /` 使用率 | ≥80% WARN，≥90% CRIT |
| 5xx 比例 | journald 近 5 分钟 `"msg":"http"` 中 `"status":5xx` | 请求数 ≥20 且比例 ≥1% WARN，≥5% CRIT |

证据与降噪：

- 指标：`metrics/monitor.jsonl` 每实例每分钟一行（ts/port/unit/health/http_ms/active/version/disk_pct/req_total/req_5xx/ratio）；
- 告警：`logs/alerts.log`；每条告警同时生成 `logs/incidents/<时间>_<端口>_<类型>.log`，内含 `systemctl is-active`、`/healthz`、`df -h /`、`journalctl -n 60`；
- 同一实例同类异常 30 分钟内只留一份证据（`metrics/alert_state.tsv`）。

自测（证据保留在 `logs/selftest/`，生产 `alerts.log` 已清空）：

```text
[08:00:35] [CRIT] port=9999 kind=liveness health=0 http=000 active=active
[08:00:41] [WARN] port=8080 kind=disk disk_used=8%      ← 临时阈值 1% 触发
[08:00:49] [WARN] port=8080 kind=5xx ratio=0.0029 5xx=7 total=2382 window=1440m
```

cron 实际输出（三实例）：

```json
{"ts":1797552961159,"port":8080,"unit":"ppstory-server","health":1,"active":"active","version":"0.4.7","disk_pct":8,"req_total":24,"req_5xx":0,"ratio":0.0000}
{"ts":1797552961159,"port":8081,"unit":"ppstory-server-b","health":1,"active":"active","version":"0.4.7","disk_pct":8,"req_total":15,"req_5xx":0,"ratio":0.0000}
{"ts":1797552961159,"port":8082,"unit":"ppstory-server-staging","health":1,"active":"active","version":"0.4.7","disk_pct":8,"req_total":8,"req_5xx":0,"ratio":0.0000}
```

## 10. 多实例部署（8080/8081）

- 两个生产实例同一二进制、同一 MySQL、同一 Redis db0；会话、幂等结果、偷菜冷却、在线状态全部走 Redis，跨实例共享。
- 配置差异只有 `http.addr`：`config.json` 8080、`config-b.json` 8081；单元分别为 `ppstory-server` / `ppstory-server-b`。
- 事件推送走 Redis Pub/Sub（`ppstory:events`），任一实例收到写请求后两端在线客户端都能收到推送。
- 数据一致性靠 MySQL 事务 + `SELECT ... FOR UPDATE` 串行化同账号写入，两实例并发写同一账号不会丢更新。
- 公网 8080/8081/8082 当前均可达（安全组已放行，未做改动）；正式上线仍需在前面加 LB/Nginx 统一入口并终止 TLS。

跨实例验证（真实 API，A=8080 / B=8081，全部 PASS）：

| 用例 | 结果 |
| --- | --- |
| A 登录的 token 在 B 访问 `/profile` | 200，鉴权通过（Redis 会话共享） |
| A 播种 `Idempotency-Key=mi-plant-1`，B 用同键重放 | 200 且 `Idempotent-Replayed: true`，种子只扣一次 30→29 |
| B 收获，A 读 `/farm` | B 返回小麦 ×3；A 读到地块 `empty` |
| B 解锁第 7 块，A 读农场 | 扣 300 币，A 读到 `unlocked=true`、`plot_count=7` |
| A 卖 3 个小麦，B 读库存再卖 1 个 | B 库存无小麦；再卖返回 `1006`（无幽灵库存） |
| A 偷菜成功，B 立刻再偷 | `1007`（Redis 冷却跨实例生效）；6 秒后再偷同茬 `1005` |
| A/B 同时读同一账号农场 | player 与 plots 完全一致 |

## 11. 订单过期 staging（8082）

用途：不改线上 24 小时 TTL，给测试一个 120 秒即可观察过期/补单的实例。

- 独立库 `ppstory_staging`（从生产备份恢复，已应用 0010），Redis db1，`key_prefix=ppstory_stg`，不污染生产数据；
- `config-staging.json`：`orders.ttlSeconds=120`、`refillIntervalSeconds=120`、`expiringSoonSeconds=60`；
- 单元 `ppstory-server-staging.service`，二进制 `/opt/ppstory/bin/ppstory-server-0.4.7`；
- 地址 `http://150.158.110.58:8082`；测试自建账号即可（如 `device_id=e2e_ttl_<自取>`）。

线上实测（账号 `e2e_stg_ttl_*`，随后已清理）：

```text
T0   orders=3  two normal expires_in=119s expiring_soon=false
T+68 orders: remaining=51s expiring_soon=true   ← 倒计时窗口（60s）
过期后: open=1（首单不刷新）expired=2，coins/exp/仓库未变
刷新点后: open=3，重复读取仍为 3（不重复补单）
DB: last_refill_at=2026-12-18 08:14:00.0000，两张旧单 status=expired
```

给测试的使用/恢复/关闭步骤见 `docs/staging-order-ttl.md`。

## 12. 0.4.7 部署记录（2026-12-18 08:14）

订单过期机制按策划 0.5.1 落地：

- 配置改为顶层 `orders`：`ttlSeconds=86400`、`refillIntervalSeconds=14400`、`expiringSoonSeconds=10800`；移除 `game.order_ttl_seconds`；
- 迁移 `0010_order_refill.sql`：`accounts.last_refill_at`；
- 列表返回 `remaining_seconds` / `expiring_soon`；到期只置 `expired`，槽位等刷新点统一补满；交付只补本单槽位；过期不处罚；
- `catalog.rules` 新增 `order_refill_interval_seconds`、`order_expiring_soon_seconds`。

部署顺序（先 staging 后生产）：

1. `backup.sh` 全库备份 `backups/ppstory_2026-12-18_080740.sql.gz`；
2. 建 `ppstory_staging` 并从备份导入 + 0010，起 8082 验证短 TTL（STAGING TTL 用例全部通过）；
3. 生产：备份旧二进制 `backups/ppstory-server.prev_0.4.6_2026-12-18_0814`、旧配置 `backups/config.json.prev_2026-12-18_0814`；执行 0010；替换二进制与配置；`systemctl restart ppstory-server`；
4. 启动日志 `version":"0.4.7"`，`/healthz` 正常；`catalog.rules` 三项新值正确；
5. 线上新账号普通订单 `remaining_seconds=86399`；把测试单改为 2.5 小时后到期，`remaining_seconds=8999`、`expiring_soon=true`；
6. 起实例 B（8081）并完成跨实例用例；
7. 清理本轮 `e2e_mi_*` / `e2e_ops_ttl_*` / `e2e_stg_ttl_*` 账号。

回滚：二进制 `backups/ppstory-server.prev_0.4.6_2026-12-18_0814`，配置 `backups/config.json.prev_2026-12-18_0814`；0010 只加列，旧二进制可忽略该列，回滚无需回退迁移。

## 13. 0.4.8 部署记录（2026-12-18 08:31–08:35）

策划 0.5.2 定稿：订单改为绝对刷新点，邻居推荐改四因子加权。

改动：

- 配置：顶层 `orders` 补齐 `slotCount/refreshMode/refreshAtHours/refreshTimezone/expiringWarningSeconds/baseQuantity/firstOrder/...`，新增 `social.neighbors`；`game.order_*`、`open_order_count` 与作物上的 `order_qty_min/max` 移除（迁到 `orders.baseQuantity`）。配置仍用 `DisallowUnknownFields`，配置与二进制必须成对切换；
- 订单：`latest_refresh_point > last_refill_point` 才补满一次并前移（single_refill，不累加时间）；TTL 86400 与刷新独立；到期即移除槽位行，不立即补单；首单固定 0 槽、小麦 ×12 / 58 币 / 7 XP、不参与 TTL/刷新，新手链第 4 步后移除；`maxOrdersPerCrop=1`，订单量 `round(baseQty×(1+0.12×(Lv−1)))` 夹到区间；
- 邻居：四因子 `0.40/0.30/0.20/0.10`，硬过滤新手保护 48h、7 天未登录、当日被偷满 3 次；可偷价值与偷菜结算同源；同分先等级差再 accountId；返回 20，不足按 4 级 fallback 放宽，仍不足返回实际数；手动刷新每日 1 次（Redis 共享，4:00 重置）；
- 迁移 `0011_neighbors_order_slots.sql`：`accounts.last_login_at`（回填 created_at + 索引）、`accounts.tribe_id`（NULL）、`neighbor_pair`、`order_slot_state`（存量 55 个账号初始化为 2026-12-18 06:00 上海刷新点）。

部署顺序与实际结果：

1. 停三个服务（08:31:14）→ `backup.sh` 全库备份 `backups/ppstory_2026-12-18_083114.sql.gz`（17090 字节，带 `.counts`）；
2. 迁移应用到 `ppstory` 与 `ppstory_staging`：

```text
SHOW COLUMNS accounts LIKE 'last_login_at'  -> bigint NO MUL 0
SHOW COLUMNS accounts LIKE 'tribe_id'       -> bigint YES NULL
idx_accounts_last_login                     -> BTREE(accounts.last_login_at)
neighbor_pair / order_slot_state            -> 建表成功（PK 两列 / PK player_id）
SELECT COUNT(*) slot_rows ...               -> 55, min=max=1797544800000 (2026-12-18 06:00 上海)
```

3. 配置替换（保留 `.0.4.7.bak`）；staging 首次重启用到旧 0.4.7 二进制，报 `unknown field "slotCount"`，把 staging unit 指向 `ppstory-server-0.4.8` 并 `chmod 755`（SFTP 上传默认 644，systemd 报 203/EXEC）后恢复；
4. 启动顺序 staging(8082) → A(8080) → B(8081)，三个 `/healthz` 均为 `0.4.8`，journal 无 panic/断言失败；
5. staging 过期用例（TTL=120s、刷新点每小时）：

```text
t0        total=3  first expires_at=0 / 2 张普通单 remain=119 soon=false
t+65s     remain=54  soon=true                    ← 倒计时窗口（60s）
t+130s    total=1（只剩首单），普通单直接消失      ← 到期移除、不立即补单
回拨 last_refill_point 到 07:00 后：
          total=3  remain=120；再查仍是 3          ← 刷新点只补一次
          order_slot_state.last_refill_point=2026-12-18 08:00:00（上海）
```

6. 生产订单：新账号 `first 58 币/wheat×12` + 2 张 `wheat×20 / 96 币 / remain=86399 / soon=false`；`catalog.rules` 下发 `order_refresh_mode=absolute_hour`、`order_refresh_at_hours=[0,6,12,18]`、`neighbor_*` 参数；
7. 邻居线上验证（e2e 账号，验证后已清理）：3 个候选按 `0.603/0.576/0.369` 排序，新手保护账号未出现，不足 20 返回实际 3 个（`tier=4`）；8081 偷菜成功后 `neighbor_pair` 写入、该目标新鲜度归零分数下降；8080 重复偷同一茬返回 `1005`；8080 手动刷新后 8081 再刷新返回 `1007`（配额跨实例共享）；
8. 跨实例写路径：8081 播种 → 8080 读到 `growing`；8081 收获 → 8080 出售；8081 解锁第 7 块 → 8080 复查 `unlocked=true`；8081 交付首单 → 金币 +58 / 经验 +7，`orders` 保留 3 张 open。

回滚：二进制 `backups/ppstory-server.prev_0.4.7_2026-12-18_0831`（即 `/opt/ppstory/bin/ppstory-server-0.4.7`），配置 `/etc/ppstory/config*.json.0.4.7.bak`。0011 全是加列/建表，旧二进制不读新列；`accounts.last_refill_at` 在 0.4.8 里仍同步写入，回滚后不会立刻补单。

## 14. 0.5.2 部署记录（2026-12-18 08:43）——NPC 农场 + 版本号统一

**版本口径统一**：之前二进制自报 0.4.8、文档写“按策划 0.5.2 落地”，测试与客户端对不上。从本版起二进制版本号与策划口径统一为 **0.5.2**，`/healthz`、启动日志、部署记录三处一致；0.4.8 只作为内部过渡版本保留在回滚目录（`ppstory-server-0.4.8`）。

实现：

- `theft.npcFarms`：3 个固定 NPC 农场（老张的农场 Lv3 / 小满的果园 Lv6 / 阿福的菜地 Lv12），`device_id = npc_<key>`，启动时建号或对齐模板；`accounts.is_npc=1`；
- NPC 不走 48h 新手保护（候选 SQL：`is_npc=1 OR created_at<=now-48h`），但正常受 7 天未登录过滤、`neighbor_pair` 新鲜度和当日被偷上限约束；
- 推荐排序真实玩家永远在前，NPC 只在不足 20 时补足，NPC 之间按同一四因子公式排序；响应新增 `npc` 字段；
- NPC 地块按配置生成成熟作物（`ripe_at=now`、`planted_at` 按生长时长回推），偷菜走同一事务结算（`stolen_qty` 自增 + `neighbor_pair` + 冷却）；
- 每日上限硬拦：NPC 当日被偷次数 ≥ `candidateFilter.dailyStolenMax`（3）时，偷菜返回 `1005 这个农场今天已经被偷满了，明天再来`；
- 恢复任务每 `theft.npcRespawnSeconds`（线上 1800 秒）把 NPC 地块重置为成熟满产，staging 配 60 秒便于验证；
- 迁移 `0012_npc_farms.sql`：`accounts.is_npc`；
- 安全：NPC 的 `device_id` 可预测，游客登录对 `npc_` 前缀直接 `1003`，并二次校验 `is_npc`，避免客户端接管 NPC 账号。

部署与验证：

```text
backup: backups/ppstory_2026-12-18_084313.sql.gz (19944 字节)
migration: 0012_npc_farms applied -> ppstory / ppstory_staging；is_npc tinyint(1) NOT NULL DEFAULT 0
healthz: 8080/8081/8082 -> {"status":"ok","version":"0.5.2"}
启动日志: NPC 农场就绪 x3（acc_e880...老张 / acc_1381...小满 / acc_9e95...阿福，created=true）
```

```text
GET /api/v1/players（新账号，真实账号都在 48h 保护期）
0 npc=false e2e_npc_real  lv2  value60    score0.576
1 npc=true  阿福的菜地    lv12 value5420  score0.700
2 npc=true  小满的果园    lv6  value2130  score0.663
3 npc=true  老张的农场    lv3  value330   score0.573
→ 真实玩家排第一，NPC 分数更高也不越位

8081 连续偷小满的果园：
plot0 code0 qty1 / plot1 code0 qty1 / plot2 code0 qty1
plot3 code1005 这个农场今天已经被偷满了，明天再来（当日 stolen_today=3，硬拦生效）
地块 stolen_qty: 1/1/1/0（同一结算扣减，第 4 块未扣）

staging（npcRespawnSeconds=60）：
steal code0 -> stolen_qty=1
t+10s 恢复任务跑过 -> stolen_qty=0，ripe_at 前移到 08:44:14
journal: reason=respawn x3
```

清理：`e2e_npc_*` 账号已在两个库删除，NPC 农场保留。回滚：`/opt/ppstory/bin/ppstory-server-0.4.8`、`config*.json.0.4.8.bak`；`is_npc` 为加列，旧二进制不读，可直接回滚。

## 15. 0.5.3 部署记录（2026-12-18 12:28）——压测优化项上线

```text
备份: /root/ppstory-deploy/backups/ppstory_pre053_20261218_122847.sql.gz（30,493 字节）
保留: /opt/ppstory/bin/ppstory-server-0.5.2、/etc/ppstory/config.json.0.5.2.bak、config-b.json.0.5.2.bak
配置: config.json / config-b.json 的 storage.mysql_max_open_conns 20 -> 50（双实例 100 < max_connections 200）
迁移: 无（本轮只改代码与配置，表结构未变，二进制与配置成对发布）
8080 重启: stop->healthz 0.5.3 用时 0.24 秒
8081 重启: stop->healthz 0.5.3 用时 0.24 秒
启动日志: addr 0.0.0.0:8080 / 0.0.0.0:8081，version 0.5.3，ERROR 0 条
```

发布自检（8080 登录、8081 写入）：

```text
POST /auth/guest（8080） -> token 64 字符
POST /farm/plots/0/plant（8081，同 token） -> code 0
GET /farm（8080） -> plot0 growing wheat，种子 30 -> 29
GET /orders（8081） -> total 3 / open 3
GET /players（8080） -> total 3 / npc 3
自检账号 e2e_053_selfcheck 已删除
```

回滚（秒级）：`install -m 755 /opt/ppstory/bin/ppstory-server-0.5.2 /opt/ppstory/bin/ppstory-server && cp /etc/ppstory/config.json.0.5.2.bak /etc/ppstory/config.json && cp /etc/ppstory/config-b.json.0.5.2.bak /etc/ppstory/config-b.json && systemctl restart ppstory-server ppstory-server-b`，无需回退数据库。

## 8. 0.6.0-stage2b（阶段 2）生产上线记录（2026-12-18 22:08 CST）

- 版本：`0.6.0-stage2b` / revision `1fc0d55`，8080/8081 双实例
- 备份：`/root/ppstory-deploy/backups/ppstory_before_stage2.20261218-220807.sql.gz`（gzip 校验通过）、
  `ppstory-server.prev.20261218-220807`、`config.json.20261218-220807`、`config-b.json.20261218-220807`
- 迁移：`0013_tribe` → `0017_steal_attempts_daily`，生产 `schema_migrations` 已补记；校验 11 张新表 + `tribe_order_delivery.items`
- 发布顺序：迁移（旧实例在线）→ 配置 A/B（`stage2.config_path` + `theft.dailyAttempts=10`）→ 替换二进制 → 8081 重启 → 8080 重启
- 中断：8081 约 233ms、8080 约 237ms（滚动，无全站中断）
- 自检：`/healthz` 均为 `0.6.0-stage2b/1fc0d55`；启动日志 `阶段 2 配置已加载 version=0.2.2`；
  登录/播种写入成功；`/farm` 含 `steal_attempts`；跨实例 token 可用；`1006` 物品不足错误码正确；
  生产部落 创建→3 人加入→守夜→帮收 全部成功（TP 1230）
- 自检数据已清理：`prod_smoke%` 账号 0、阶段 2 各表 0 行，`accounts` 恢复 96
- 回滚点：上述备份目录（二进制 + A/B 配置 + 整库 dump）
