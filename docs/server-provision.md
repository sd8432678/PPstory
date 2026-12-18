# 云服务器 MySQL / Redis 部署记录

- 服务器：`150.158.110.58`（SSH root:22）
- 系统：OpenCloudOS 9.6，内核 6.6.119-52.9.oc9.x86_64
- 部署时间：2026-12-17（CST）
- 本文档不含任何密码；密码只存在于服务器 `/root/ppstory.env`（`chmod 600`，root 可读）

## 1. 安装前盘点

| 项目 | 结果 |
| --- | --- |
| 发行版 | OpenCloudOS 9.6（RHEL 9 兼容，dnf / AppStream） |
| CPU / 内存 / 磁盘 | 2 vCPU / 3.6 GiB（无 swap）/ 60 GiB xfs，已用 3.7 GiB |
| 监听端口 | 仅 sshd `0.0.0.0:22`、`[::]:22` |
| 3306 / 6379 | 未占用，无 mysqld / redis 进程 |
| 已装相关包 | 无 mysql / mariadb / redis |
| firewalld | inactive 且未安装 |
| iptables | INPUT/FORWARD/OUTPUT 均为 ACCEPT |
| SELinux | Disabled |
| 数据目录/配置 | `/var/lib/mysql`、`/var/lib/redis`、`/etc/redis` 均不存在 |

完整原始输出：服务器 `/root/ppstory-deploy/preinstall.txt`。

## 2. 安装结果

| 组件 | 版本 | 来源 | 配置 |
| --- | --- | --- | --- |
| MySQL | 8.4.13-1.oc9（8.x LTS） | AppStream 仓库 | `/etc/my.cnf.d/ppstory.cnf` |
| Redis | 7.2.15-5.oc9 | AppStream 仓库 | `/etc/redis/redis.conf` |

MySQL 关键项：

- `bind-address=127.0.0.1`、`mysqlx=0`（关闭 33060）
- `character-set-server=utf8mb4`、`collation-server=utf8mb4_0900_ai_ci`
- 数据目录 `/var/lib/mysql`，日志 `/var/log/mysql/mysqld.log`
- 库 `ppstory`（utf8mb4_0900_ai_ci），已导入 [0001_init.sql](../deploy/sql/0001_init.sql)，共 7 张表
- 账号：`ppstory@127.0.0.1`、`ppstory@localhost`，仅 `SELECT/INSERT/UPDATE/DELETE ON ppstory.*`
- `root@localhost` 仅本机密码登录；`/root/.my.cnf` 供运维使用（600）

Redis 关键项：

- `bind 127.0.0.1`、`protected-mode yes`、`requirepass`（随机 48 位 hex）
- 原始配置备份：`/root/ppstory-deploy/redis.conf.orig`

## 3. 验证记录

- `mysqld`、`redis` 均 `active` + `enabled`，重启后自启。
- `ss -lntp`：`127.0.0.1:3306`、`127.0.0.1:6379`，无 `0.0.0.0` 监听，无 33060；22 保持原状。
- MySQL：版本 8.4.13，`utf8mb4` / `utf8mb4_0900_ai_ci`；`SHOW TABLES` 7 张。
- 应用账号可连接并查询；`root` 空密码登录被拒绝（ERROR 1045）。
- Redis：带密码 `PING` 返回 `PONG`；不带密码返回 `NOAUTH`；`CONFIG GET bind` 为 `127.0.0.1`。
- **应用实机联调**：在服务器本机以 MySQL 驱动启动服务端（仅监听 `127.0.0.1:18080`），完成游客注册、播种、收获、订单查询；确认 `accounts/plots/orders/order_items/inventory_items` 正确落库，收获产量与仓库一致。测试账号与测试进程已删除，业务表已清空。
- 云安全组无法从主机内部读取；本次未修改安全组，公网暴露面需在控制台确认。

## 4. 凭据与读取方式

凭据文件：`/root/ppstory.env`（`600 root:root`），包含：

- `MYSQL_HOST` / `MYSQL_PORT` / `MYSQL_DATABASE` / `MYSQL_USER` / `MYSQL_PASSWORD` / `MYSQL_ROOT_PASSWORD`
- `PPSTORY_MYSQL_DSN`（业务直接用）
- `REDIS_HOST` / `REDIS_PORT` / `REDIS_PASSWORD` / `REDIS_URL`

读取方式（仅 root）：

```bash
cat /root/ppstory.env
# 或只取单个值
(. /root/ppstory.env; printf '%s' "$MYSQL_PASSWORD")
```

## 5. 日常运维

```bash
# MySQL 管理（root，依赖 /root/.my.cnf）
mysql
mysql ppstory -e "SHOW TABLES;"

# 应用账号连通性
mysql --no-defaults -h127.0.0.1 -u ppstory \
  -p"$(. /root/ppstory.env; printf '%s' "$MYSQL_PASSWORD")" ppstory

# Redis
REDISCLI_AUTH="$(. /root/ppstory.env; printf '%s' "$REDIS_PASSWORD")" \
  redis-cli -h 127.0.0.1 PING

# 备份（变更前执行）
mysqldump --single-transaction --routines ppstory \
  > /root/ppstory-deploy/backup_$(date +%F_%H%M).sql

# 恢复
systemctl stop mysqld
mysql ppstory < /root/ppstory-deploy/backup_YYYY-MM-DD_HHMM.sql
systemctl start mysqld
```

## 6. 卸载 / 回滚

先备份 `/var/lib/mysql`，再执行：

```bash
systemctl disable --now mysqld redis
dnf remove -y mysql-server redis
rm -rf /var/lib/mysql /var/log/mysql /etc/my.cnf.d/ppstory.cnf
rm -rf /etc/redis /root/.my.cnf /root/ppstory.env
```

仅回滚 Redis 配置（保留软件）：

```bash
cp -p /root/ppstory-deploy/redis.conf.orig /etc/redis/redis.conf
systemctl restart redis
```

回滚后检查：

```bash
systemctl status mysqld redis
ss -lntp | grep -E ':(3306|6379)\b' || echo "no db/redis listeners"
```

未变更项：SSH 配置、firewalld/iptables、SELinux、云安全组。

## 7. 服务器上的记录文件

- `/root/ppstory-deploy/preinstall.txt`：安装前完整状态
- `/root/ppstory-deploy/README-rollback.md`：同版本部署/回滚记录（600）
- `/root/ppstory-deploy/0001_init.sql`：已导入的建表脚本（sha256 与仓库一致）
- `/root/ppstory-deploy/config.json`：应用联调用的配置
- `/root/ppstory-deploy/app-test.log`：应用联调启动日志
- `/root/ppstory-deploy/redis.conf.orig`：Redis 原始配置备份
