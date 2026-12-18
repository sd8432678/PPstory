# 订单过期 staging 与多实例联调环境

更新时间：2026-12-18（服务端 0.5.2，对应策划 0.5.2 口径）

## 1. 地址与隔离

| 环境 | 地址 | 数据库 / Redis | 用途 |
| --- | --- | --- | --- |
| 生产 A | `http://150.158.110.58:8080` | `ppstory` / Redis db0 | 线上 24h 订单、0/6/12/18 刷新，正常联调 |
| 生产 B | `http://150.158.110.58:8081` | `ppstory` / Redis db0 | 多实例并行验证，与 A 同数据 |
| 订单过期 staging | `http://150.158.110.58:8082` | `ppstory_staging` / Redis **db1** | 120 秒 TTL 过期用例，不动生产数据 |

WebSocket 同理：`ws://150.158.110.58:<端口>/ws?token=<token>`。

staging 配置（`/etc/ppstory/config-staging.json`，只改这一段，线上配置保持 24h）：

```json
"orders": {
  "slotCount": 3,
  "refreshMode": "absolute_hour",
  "refreshAtHours": [0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22,23],
  "refreshTimezone": "Asia/Shanghai",
  "ttlSeconds": 120,
  "expiryWarningSeconds": 60
}
```

- 订单 120 秒到期；到期即移除槽位，**不立即补单**；
- 刷新点改成每小时整点，只为让“下一个刷新点补满”能在 1 小时内观察到；线上仍是 `[0,6,12,18]`，代码同一份、按配置执行；
- NPC 农场恢复周期改成 60 秒（线上 1800 秒），方便一次用例内看到 `stolen_qty` 归零、作物重回成熟；
- 到期前 60 秒进入倒计时（`expiring_soon=true`）；
- 新手首单（`expires_at=0`）不参与 TTL 与刷新，过期用例看其余 2 张普通单。

**建号时机建议**：选在整点前 3~5 分钟，例如 `10:55:10` 建号。这样普通单在 `10:57:10` 过期，`10:57~11:00` 之间有约 3 分钟“空槽”窗口，`11:00` 刷新点统一补满。若在整点后建号，要等到下一个整点，观察窗口会拉长到接近 1 小时。

## 2. 测试账号

staging 是独立库，自己用游客登录建号即可，不要用生产账号：

```bash
BASE=http://150.158.110.58:8082
curl -s -X POST $BASE/api/v1/auth/guest \
  -H 'Content-Type: application/json' \
  -d '{"device_id":"e2e_ttl_你的名字","nickname":"TTL"}'
```

返回 `data.token` 放 `Authorization: Bearer <token>`。`device_id` 统一用 `e2e_ttl_` 前缀，方便后续清理。

## 3. 过期用例（约 5 分钟，建议整点前建号）

| 步骤 | 操作 | 期望 |
| --- | --- | --- |
| 1 | 建号后立刻 `GET /api/v1/orders` | 3 张，其中 2 张 `expires_at>0`、`remaining_seconds≈120`、`expiring_soon=false`；首单 `expires_at=0`、`remaining_seconds=0`、`reward_coins=58` |
| 2 | 等约 65 秒再查 | 2 张普通单 `remaining_seconds≈55`、`expiring_soon=true` |
| 3 | 等过 120 秒再查 | 只剩首单；2 张普通单**直接从列表消失**（槽位移除，没有立刻补单） |
| 4 | 同时对比 `GET /api/v1/profile` 与 `/api/v1/inventory` | 金币、经验、仓库与过期前一致（已交付部分不处罚，不扣不回收） |
| 5 | 到下一个整点后（刷新点）再查 | 恢复 3 张（统一补满），首单仍在 |
| 6 | 连续查两次 | 第二次仍是 3 张，不重复补单 |

curl 参考：

```bash
curl -s $BASE/api/v1/orders -H "Authorization: Bearer $TOKEN"
curl -s $BASE/api/v1/profile -H "Authorization: Bearer $TOKEN"
curl -s $BASE/api/v1/inventory -H "Authorization: Bearer $TOKEN"
```

服务端已用 `e2e_052_*` 账号完整跑过一遍（结果见 `docs/deployment.md` 0.5.2 记录）：
`t0` 3 张、`remain=119` → 65 秒后 `expiring_soon=true/remain=54` → 130 秒后只剩首单 → 把 `order_slot_state.last_refill_point` 回拨到上一个刷新点后补回 3 张、重复读取仍 3 张，`last_refill_point` 落库为刷新点整点。

> 回拨 `last_refill_point` 是运维验证手段，不开放给客户端；测试请按“整点前建号 + 等整点”的方式观察。

## 4. 多实例（8080 / 8081 同库）用法

两个实例共用 `ppstory` + Redis db0，会话、偷菜冷却、幂等、邻居手动刷新配额都跨实例共享：

| 场景 | 操作 | 期望 |
| --- | --- | --- |
| 会话共享 | 8080 登录拿 token，带同一 token 调 8081 `/api/v1/farm` | 200，数据一致 |
| 播种/收获/出售/解锁 | 8081 播种 → 8080 读农场；8081 收获 → 8080 出售；8081 解锁 → 8080 复查 | 读到的状态与结算结果一致 |
| 偷菜幂等 | 8081 偷某块地成功 → 5 秒后 8080 再偷同一块 | `1005 这块地你已经偷过了`（流水唯一键兜底） |
| 偷菜冷却 | 8081 偷成功后立刻在 8080 再偷任意地 | `1007 偷菜太频繁`（Redis 共享冷却） |
| 订单幂等 | 8081 交付某订单 → 8080 重复交付同一订单 | `1005`，不重复发奖 |
| 邻居手动刷新配额 | 8080 手动刷新一次 → 8081 再刷新 | 第二次 `1007 今日手动刷新次数已用完` |
| 订单刷新 | 两个实例交替 `GET /api/v1/orders` | 同一刷新点只补一次，不因实例切换多补 |

## 5. 恢复 / 关闭

- staging 只读独立库，随时可重启：`systemctl restart ppstory-server-staging`；
- 想把 staging 恢复成“刚部署”的状态（清空测试数据）：从生产备份导入 `ppstory_staging` 后重跑 `0011_neighbors_order_slots.sql`、`0012_npc_farms.sql`；
- 不需要短 TTL 时：`systemctl stop ppstory-server-staging` 即可，生产 8080/8081 不受影响；
- staging 配置备份在 `/etc/ppstory/config-staging.json.0.4.8.bak`，二进制回滚用 `/opt/ppstory/bin/ppstory-server-0.4.8` 或 `ppstory-server-0.4.7`。

## 6. 邻居 20 条滚屏测试数据（e2e_scroll_*）

线上真实账号都在 48h 新手保护期，`/players` 只有 3 个 NPC，滚不到 20 条。用 [backfill-neighbor-test-accounts.sh](../deploy/scripts/backfill-neighbor-test-accounts.sh) 在服务器上造一批测试邻居：

```bash
# 服务器上以 root 执行：建号（已存在则跳过）+ 把 created_at 回填到 3 天前
/root/ppstory-deploy/scripts/backfill-neighbor-test-accounts.sh
# 核对：18 个测试账号、3 个 NPC、创建时间都是 3 天前
/root/ppstory-deploy/scripts/backfill-neighbor-test-accounts.sh --verify
# 测完清理（只删 e2e_scroll_* 与其偷菜流水）
/root/ppstory-deploy/scripts/backfill-neighbor-test-accounts.sh --clean
```

- 交测账号：`device_id = e2e_scroll_01`，昵称 `测试邻居01`（游客登录即可，无密码）；
- 回填后该账号自己登录看到：17 个真实候选（其余 e2e_scroll）+ 3 个 NPC = **20 条**，可以滚到底并点击进入农场；
- 其余 17 个账号同样回填，等级 1~12、首块地成熟小麦（产量 5~90），用于让价值/等级差/活跃度分数有区分度；
- 全部 `tribe_id = NULL`、近 1 小时登录、无被偷记录，满足硬过滤；
- **只动 `device_id LIKE 'e2e_scroll_%'` 的测试账号**，不碰 NPC（`is_npc=1`）和其他账号。
