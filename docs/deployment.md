# 部署与联调环境

- 服务器：`150.158.110.58`（OpenCloudOS 9.6）
- 部署方式：systemd（非容器）
- 版本：线上 `0.4.0`；代码 `0.4.1` 待部署（SSH 22 端口当前不可达，见第 7 节）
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

- 游客登录创建账号：24 块总容量、开局 6 块解锁、18 块锁定，3 个订单，MySQL 落库正确。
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

## 7. 0.4.1 待部署（当前阻塞）

代码已提交（commit `f6bc786`，分支 `trae/agent-6c14666572681060`），单测全绿，二进制已按 `0.4.1` 构建。
**当前 SSH `150.158.110.58:22` 从自动部署环境连接超时**（8080 正常返回 0.4.0），因此以下步骤尚未执行：

1. 备份：`mysqldump --single-transaction --routines ppstory > /root/ppstory-deploy/backups/ppstory_before_0.4.1_$(date +%F_%H%M).sql`，并 `cp -p /opt/ppstory/bin/ppstory-server{,.prev}`。
2. 迁移（按序）：`0006_order_reward_exp.sql`、`0007_recalc_account_level.sql`、`0008_newbie_chain.sql`。
3. 替换二进制（`-ldflags "-X main.version=0.4.1"`）→ `systemctl restart ppstory-server`。
4. 核对：`curl 127.0.0.1:8080/healthz` 应为 `0.4.1`；`journalctl -u ppstory-server -n 50` 无断言失败。
5. 清理测试账号：`device_id LIKE 'e2e_8iim11uh_%'`，先删 `steal_records` 再删 `accounts`，复核残留 0。

SSH 恢复后按上述顺序执行即可；断言失败会直接拒绝启动，不会带错误配置上线。
