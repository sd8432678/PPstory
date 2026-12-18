# 订单过期 staging 与多实例联调环境

更新时间：2026-12-18（服务端 0.4.7）

## 1. 地址与隔离

| 环境 | 地址 | 数据库 / Redis | 用途 |
| --- | --- | --- | --- |
| 生产 A | `http://150.158.110.58:8080` | `ppstory` / Redis db0 | 线上 24h 订单，正常联调 |
| 生产 B | `http://150.158.110.58:8081` | `ppstory` / Redis db0 | 多实例并行验证，与 A 同数据 |
| 订单过期 staging | `http://150.158.110.58:8082` | `ppstory_staging` / Redis **db1** | 120 秒 TTL 过期用例，不动生产数据 |

WebSocket 同理：`ws://150.158.110.58:<端口>/ws?token=<token>`。

staging 配置（`/etc/ppstory/config-staging.json`）：

```json
"orders": { "ttlSeconds": 120, "refillIntervalSeconds": 120, "expiringSoonSeconds": 60 }
```

- 订单 120 秒到期；刷新点每 120 秒一个（按 Unix 时间对齐，即本机时间的偶数分钟 `:00/:02/:04…`）；
- 到期前 60 秒进入倒计时（`expiring_soon=true`）；
- 新手首单（`expires_at=0`）永不刷新，过期用例看其余 2 张普通单。

## 2. 测试账号

staging 是独立库，自己用游客登录建号即可，不要用生产账号：

```bash
BASE=http://150.158.110.58:8082
curl -s -X POST $BASE/api/v1/auth/guest \
  -H 'Content-Type: application/json' \
  -d '{"device_id":"e2e_ttl_你的名字","nickname":"TTL"}'
```

返回 `data.token` 放 `Authorization: Bearer <token>`。建议 `device_id` 统一用 `e2e_ttl_` 前缀，方便我后续清理。

## 3. 过期用例（约 4 分钟跑完）

建议在**偶数分钟刚过几秒**建号（例如 10:02:02），这样过期后到刷新点之间有接近 2 分钟观察窗口。

| 步骤 | 操作 | 期望 |
| --- | --- | --- |
| 1 | 建号后立刻 `GET /api/v1/orders` | 3 张，其中 2 张 `expires_at>0`、`remaining_seconds≈119`、`expiring_soon=false`；首单 `expires_at=0`、`remaining_seconds=0` |
| 2 | 等 ~65 秒再查订单 | 2 张普通单 `remaining_seconds≈50`、`expiring_soon=true` |
| 3 | 等过 120 秒再查 | 2 张普通单 `status=expired`、`remaining_seconds=0`；`open` 只剩首单（槽位移除，**没有立刻补单**） |
| 4 | 同时对比 `GET /api/v1/profile` 与 `/api/v1/inventory` | 金币、经验、仓库与过期前一致（已交付部分不处罚，不扣不回收） |
| 5 | 到下一个偶数分钟后（刷新点）再查 | `open` 恢复 3 张（统一补满），重复刷新不会变 4 张 |
| 6 | （可选）连续查两次订单 | 第二次 `open` 仍是 3，不重复补单 |

curl 参考：

```bash
curl -s $BASE/api/v1/orders -H "Authorization: Bearer $TOKEN"
curl -s $BASE/api/v1/profile -H "Authorization: Bearer $TOKEN"
curl -s $BASE/api/v1/inventory -H "Authorization: Bearer $TOKEN"
```

服务端已用 `e2e_stg_ttl_*` 账号完整跑过一遍：倒计时 51 秒时 `expiring_soon=true`；过期后 `open=1/expired=2` 且金币经验仓库未变；刷新点后 `open=3`，`accounts.last_refill_at` 落库为刷新点整点。

## 4. 多实例环境（8080 / 8081）

两个实例同一套数据库和 Redis，可直接验证跨实例行为，账号与生产共用（用 `e2e_` 前缀测试号即可）：

| 用例 | 操作 | 期望 |
| --- | --- | --- |
| 会话共享 | 在 8080 登录拿 token，用它请求 8081 `/api/v1/profile` | 200 |
| 幂等跨实例 | 在 8080 播种并带 `Idempotency-Key: k1`，再用同一个 key 请求 8081 同一路径 | 200，响应头 `Idempotent-Replayed: true`，种子只扣一次 |
| 偷菜冷却跨实例 | 在 8080 偷成功后立刻在 8081 偷同一块 | `1007`（5 秒冷却，Redis 共享） |
| 冷却后防重 | 等 5 秒后再在 8081 偷同一茬 | `1005`（已偷过） |
| 写后读一致 | 8080 解锁/收获/出售后，8081 读 `/farm`、`/inventory` | 状态一致 |

注意：8080/8081 的写操作会落到生产测试库，请只用自己的 `e2e_` 账号；不要动他人账号数据（尤其不要删账号）。

## 5. staging 维护：改 TTL / 重置 / 关闭

均在服务器执行（root）：

```bash
# 改 TTL（例：60 秒过期、60 秒刷新、30 秒倒计时），改完重启
python3 - <<'PY'
import json
p='/etc/ppstory/config-staging.json'
c=json.load(open(p))
c['orders']={'ttlSeconds':60,'refillIntervalSeconds':60,'expiringSoonSeconds':30}
json.dump(c,open(p,'w'),ensure_ascii=False,indent=2)
PY
systemctl restart ppstory-server-staging

# 看状态与日志
systemctl status ppstory-server-staging --no-pager
journalctl -u ppstory-server-staging -n 50 --no-pager

# 重置 staging 数据（从最新生产备份重建，会清空 staging 账号）
DUMP=$(ls -1t /root/ppstory-deploy/backups/ppstory_*.sql.gz | head -1)
mysql -uroot -e "DROP DATABASE ppstory_staging; CREATE DATABASE ppstory_staging CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
zcat "$DUMP" | mysql -uroot ppstory_staging
mysql -uroot ppstory_staging < /root/ppstory-deploy/0010_order_refill.sql
systemctl restart ppstory-server-staging

# 关闭（端口 8082 不再监听，生产 A/B 不受影响）
systemctl disable --now ppstory-server-staging

# 彻底移除（确认不再需要 staging 时）
systemctl disable --now ppstory-server-staging
rm -f /etc/systemd/system/ppstory-server-staging.service
systemctl daemon-reload
rm -f /etc/ppstory/config-staging.json /etc/ppstory/ppstory-staging.env
mysql -uroot -e "DROP DATABASE ppstory_staging;"
redis-cli -n 1 FLUSHDB
```

关闭 staging 不会影响 8080/8081 与每日备份；`ppstory_staging` 不在每日备份范围内。

## 6. 已知边界（等策划最终口径）

- 新手首单 `expires_at=0` 永不刷新，不参与 24h TTL；如果策划要求首单也过期，需要再改。
- 刷新点用固定间隔（线上 4 小时）对齐整点，而不是每日 04:00 定点；`mvp_config.json` 0.5.1 的 `orders` 字段到手后我再对齐字段名与间隔值。
- 交付订单只补本单槽位；过期空出的槽位一律等刷新点，交付时不会顺手补上。
