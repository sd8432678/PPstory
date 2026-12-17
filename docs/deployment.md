# 部署与联调环境

- 服务器：`150.158.110.58`（OpenCloudOS 9.6）
- 部署方式：systemd（非容器）
- 版本：线上 `0.4.6`（2026-12-17 21:06 部署）
- MySQL `8.4.13`，Redis `7.2.15`
- 部署时间：2026-12-17（CST）

## 1. 目录与文件

| 路径 | 说明 |
| --- | --- |
| `/opt/ppstory/bin/ppstory-server` | 当前运行二进制 |
| `/opt/ppstory/bin/ppstory-server.prev` | 上一版本，用于回滚 |
| `/etc/ppstory/config.json` | 生产配置（storage=mysql，redis=127.0.0.1:6379，地块 24） |
| `/etc/ppstory/ppstory.env` | 服务环境变量（root:ppstory 640，含 MySQL DSN、Redis 密码） |
| `/etc/systemd/system/ppstory-server.service` | systemd 单元 |
| `/root/ppstory-deploy/` | 部署记录、SQL、备份目录 |
| `/root/ppstory-deploy/backups/` | 部署前 MySQL 备份（mysqldump） |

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
| 8080 | 0.0.0.0 | 游戏 API + WebSocket，供客户端联调 |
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
