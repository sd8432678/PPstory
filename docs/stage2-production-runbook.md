# 阶段 2 生产上线 Runbook（0.5.3 → 0.6.0-stage2b）

> 状态：**准备完成，未执行**。生产 8080/8081 仍为 0.5.3，本文所有命令只在确认窗口后执行。
> 发布物：二进制 `0.6.0-stage2b`（本次 commit `8261473`）+ 阶段 2 配置 `stage2_config.json` 0.2.2，
> 二者**成对发布**（`stage2.SupportedVersion=0.2.2`，版本不符时服务直接启动失败）。

## 1. 发布物与变更清单

| 类型 | 内容 | 说明 |
| --- | --- | --- |
| 二进制 | `/opt/ppstory/bin/ppstory-server` → `0.6.0-stage2b` | 两个实例共用同一文件 |
| 配置 A/B | `/etc/ppstory/config.json`、`config-b.json` 增加 `"stage2": {"config_path": "/etc/ppstory/stage2_config.json"}` | 不写则阶段 2 接口不启用 |
| 阶段 2 配置 | `/etc/ppstory/stage2_config.json` = 0.2.2 | 与二进制成对；0.2.2 含帮收保底与 TP 15/10 |
| 偷菜次数 | `theft.dailyAttempts=10`（可省略，代码默认 10） | 04:00 游戏日重置 |
| 数据库 | `0013`–`0017` 全部为**新增表/新列**，不改动阶段 1 既有表 | 旧二进制可忽略新表 |

DB 变更范围：`tribe`、`tribe_member`、`tribe_aid_daily`、`tribe_aid_log`、`tribe_order`、
`tribe_order_delivery`（0014 加 `items` 列）、`tribe_warehouse`、`tribe_warehouse_log`、`tribe_guard`、
`tribe_daily_login`、`steal_attempts_daily`。

## 2. 前置检查（窗口开始前 10 分钟）

```bash
# 当前两实例健康与版本
curl -s http://127.0.0.1:8080/healthz; curl -s http://127.0.0.1:8081/healthz
systemctl is-active ppstory-server ppstory-server-b
# 生产当前迁移版本（应为 0001–0012）
mysql -N -B ppstory -e "SELECT version FROM schema_migrations ORDER BY version"
# 磁盘与连接
df -h / /var/lib/mysql; mysql -N -B ppstory -e "SHOW STATUS LIKE 'Threads_connected'"
# 未来 10 分钟将成熟的地块数（避开收获高峰；建议 <30）
mysql -N -B ppstory -e "SELECT COUNT(*) FROM plots WHERE state='growing' AND ripe_at BETWEEN UNIX_TIMESTAMP()*1000 AND UNIX_TIMESTAMP()*1000+600000"
```

## 3. 备份（必须全部成功再继续）

```bash
TS=$(date +%Y%m%d-%H%M%S); mkdir -p /root/ppstory-deploy/backups
mysqldump --single-transaction --routines --triggers ppstory | gzip > /root/ppstory-deploy/backups/ppstory_before_stage2.$TS.sql.gz
cp -p /opt/ppstory/bin/ppstory-server /root/ppstory-deploy/backups/ppstory-server.prev.$TS
cp -p /etc/ppstory/config.json     /root/ppstory-deploy/backups/config.json.$TS
cp -p /etc/ppstory/config-b.json   /root/ppstory-deploy/backups/config-b.json.$TS
ls -lh /root/ppstory-deploy/backups/*stage2* /root/ppstory-deploy/backups/*.$TS
# 备份可恢复性：确认 gzip 完整
gzip -t /root/ppstory-deploy/backups/ppstory_before_stage2.$TS.sql.gz && echo BACKUP_OK
```

## 4. 迁移（顺序固定，跳过 `*_rollback.sql`）

生产当前到 `0012`，按下列顺序逐个执行，每步检查退出码：

```bash
cd /root/ppstory-deploy/sql      # 或仓库 deploy/sql
for f in 0013_tribe.sql 0014_tribe_delivery_items.sql 0015_tribe_aid_b.sql 0016_tribe_daily_login.sql 0017_steal_attempts_daily.sql; do
  echo "== $f"; mysql ppstory < "$f" || { echo "MIGRATION_FAILED $f"; break; }
done
```

执行后补记版本（生产以 `schema_migrations` 为准，便于后续核对）：

```bash
mysql ppstory -e "INSERT IGNORE INTO schema_migrations (version, applied_at) VALUES
 ('0013_tribe', UNIX_TIMESTAMP()*1000),
 ('0014_tribe_delivery_items', UNIX_TIMESTAMP()*1000),
 ('0015_tribe_aid_b', UNIX_TIMESTAMP()*1000),
 ('0016_tribe_daily_login', UNIX_TIMESTAMP()*1000),
 ('0017_steal_attempts_daily', UNIX_TIMESTAMP()*1000)"
```

校验：

```bash
mysql -N -B ppstory -e "SHOW TABLES LIKE 'tribe%'; SHOW TABLES LIKE 'steal_attempts_daily';
 SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='ppstory' AND table_name='tribe_order_delivery' AND column_name='items'"
mysql -N -B ppstory -e "SELECT version FROM schema_migrations WHERE version >= '0013' ORDER BY version"
```

> 迁移只建空表/加列，耗时应 <1s；旧实例（0.5.3）此时继续对外服务，不受影响。

## 5. 配置与二进制

```bash
# 5.1 阶段 2 配置（0.2.2）
cp -p /root/ppstory-deploy/stage2_config.json /etc/ppstory/stage2_config.json
python3 - <<'PY'
import json
for f in ("/etc/ppstory/config.json","/etc/ppstory/config-b.json"):
    c=json.load(open(f)); c.setdefault("stage2",{})["config_path"]="/etc/ppstory/stage2_config.json"
    c.setdefault("theft",{}).setdefault("dailyAttempts",10)
    json.dump(c,open(f,"w"),ensure_ascii=False,indent=2)
print("config ok")
PY

# 5.2 二进制（两实例同一文件，先落新文件再原子替换）
install -m 755 /root/ppstory-deploy/ppstory-server-0.6.0-stage2b /opt/ppstory/bin/ppstory-server.new
mv /opt/ppstory/bin/ppstory-server.new /opt/ppstory/bin/ppstory-server
```

## 6. 双实例滚动发布（先 B 后 A，保留一个实例在线）

```bash
# 6.1 升级 B（8081）
systemctl stop ppstory-server-b
systemctl start ppstory-server-b
sleep 3
curl -s http://127.0.0.1:8081/healthz        # 期望 version=0.6.0-stage2b、revision=8261473
journalctl -u ppstory-server-b -n 30 --no-pager | grep -E "阶段 2 配置已加载|服务端启动"
# 6.2 升级 A（8080）
systemctl stop ppstory-server
systemctl start ppstory-server
sleep 3
curl -s http://127.0.0.1:8080/healthz
journalctl -u ppstory-server -n 30 --no-pager | grep -E "阶段 2 配置已加载|服务端启动"
```

启动失败判定：`/healthz` 不通、日志出现 `阶段 2 配置` 相关错误（版本不符/缺字段）、
或 `curl` 返回非 0 → 立即执行第 9 节回滚。

## 7. 单实例自检（每个实例都做）

```bash
B=http://127.0.0.1:8080/api/v1   # B 实例换成 8081
curl -s $B/catalog | head -c 200                                  # code=0
TOKEN=$(curl -s -X POST $B/auth/guest -H 'Content-Type: application/json' -d '{"device_id":"prod_smoke_'$RANDOM'"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["data"]["token"])')
curl -s $B/farm -H "Authorization: Bearer $TOKEN" | head -c 300    # 有 steal_attempts 字段
curl -s $B/tribe  -H "Authorization: Bearer $TOKEN" | head -c 200  # code=0，in_tribe=false
curl -s $B/tribe/orders -H "Authorization: Bearer $TOKEN" | head -c 120  # 1003/未入部落属正常
```

自检清单：
- `/healthz` 两实例版本、revision 一致；
- 启动日志 `阶段 2 配置已加载 version=0.2.2`；
- `/farm` 含 `steal_attempts`、`guard` 字段；
- 登录 → 播种 → 收获 → 出售一笔写操作成功（证明 DB 写入正常）；
- 错误码抽查：同部落偷菜 `2124`、数量非法 `2123`、仓库未解锁 `2125`、物品不足 `1006`；
- 自检账号验证后按 `prod_smoke_%` 前缀清理。

## 8. 预计中断时长

| 动作 | 预计耗时 | 是否中断 |
| --- | --- | --- |
| 备份 | 1–3 分钟 | 否 |
| 0013–0017 迁移 | <1 秒（建空表） | 否 |
| 单实例重启 | 5–10 秒 | 该实例短暂不可用 |
| 双实例滚动 | 合计 30–60 秒（含自检） | 同一时刻至少 1 个实例在线；若客户端未做多实例重试，会命中一次连接失败 |

建议客户端侧把 8080/8081 配置为可切换地址（或前置 Nginx 负载均衡），发布窗口内不产生玩家可见报错。

## 9. 秒级回滚

```bash
# 9.1 二进制回滚（最常用，约 10 秒）
TS=<备份时间戳>
systemctl stop ppstory-server ppstory-server-b
cp -p /root/ppstory-deploy/backups/ppstory-server.prev.$TS /opt/ppstory/bin/ppstory-server
cp -p /root/ppstory-deploy/backups/config.json.$TS   /etc/ppstory/config.json
cp -p /root/ppstory-deploy/backups/config-b.json.$TS /etc/ppstory/config-b.json
systemctl start ppstory-server ppstory-server-b
sleep 3; curl -s http://127.0.0.1:8080/healthz; curl -s http://127.0.0.1:8081/healthz
```

- 新表可以保留：0.5.3 不读取 `tribe*` / `steal_attempts_daily`，无需删表。
- 数据库整体回滚仅在确认数据损坏时执行：
  ```bash
  systemctl stop ppstory-server ppstory-server-b
  mysql ppstory < /root/ppstory-deploy/backups/ppstory_before_stage2.$TS.sql
  systemctl start ppstory-server ppstory-server-b
  ```
- 禁止单独回滚配置或二进制其中之一（0.6.0 二进制 + 0.1.0 配置会因版本不符启动失败）。

## 10. 建议上线窗口

**首选：2026-12-22（周二）02:00–03:30（CST）**；备选 2026-12-23（周三）同时间段。

理由：
- 避开 04:00 游戏日重置（偷菜次数、互助次数、首登 TP、部落订单刷新）与 00/06/12/18 个人订单刷新点；
- 凌晨为低活跃时段，成熟作物收获请求最少；窗口内再跑一次“未来 10 分钟成熟地块数”SQL，>30 时推迟 30 分钟；
- 工作日凌晨可留出白天的观察与回滚余量，避免周五/周末上线。

## 11. 上线后验证清单

**0–5 分钟（必做）**
- [ ] 两实例 `/healthz`：`version=0.6.0-stage2b`、`revision=8261473`
- [ ] 两实例日志：`阶段 2 配置已加载 version=0.2.2`，无 panic / 1500
- [ ] 登录 + `/farm`：`steal_attempts`、`guard` 字段存在
- [ ] `/catalog` 正常；错误码 2123/2125/2116/1006 抽查
- [ ] 监控 `monitor.jsonl`、告警日志无异常

**5–30 分钟**
- [ ] 偷菜：正常偷 1 次 → `used+1`；第 11 次 `1007 今日偷菜次数已用完` 且带 `data.steal_attempts`；
      冷却期 `1007 偷菜太频繁` 且无 `data`
- [ ] 部落：创建 → 3 人加入 → 帮收/帮浇/守夜 → `/farm` 有 `guard`、`/farms/me/aid-records` 有记录
- [ ] 部落订单：交付 → 达标结算一次（TP +100、allocations 按比例）
- [ ] 仓库存取与流水正常
- [ ] MySQL 无 1213/1500 异常增长，连接数正常

**当天**
- [ ] 观察 1 个完整订单刷新点与 04:00 游戏日重置后的次数/首登 TP
- [ ] 备份任务（03:30 cron）正常，保留本次上线前备份至下一版本
- [ ] 记录发布时间、执行人、验证结果到 `docs/deployment.md`

## 12. 回滚触发条件

- 任一实例连续 2 次启动失败或 `/healthz` 5 分钟不可用；
- 出现阶段 1 写操作 5xx/1500 且 5 分钟内未恢复；
- 经济类数据异常（金币/道具重复发放、订单重复结算）；
- 达到任一条立即执行第 9 节回滚，再排查。
