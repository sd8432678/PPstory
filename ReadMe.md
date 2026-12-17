# PPstory 服务端

农场游戏 MVP 服务端骨架，技术栈 **Go 1.25 + MySQL 8.x（线上 8.4.13）**。当前可运行的核心链路：
游客登录、农场快照、播种、收获、拜访、偷菜、偷菜流水、订单交付与补单、WebSocket 事件推送。

客户端为 Godot 2D，协议与数据契约见文档。

## 快速开始

```bash
# 1. 编译
make build            # 产物 bin/ppstory-server
# 或
go build -o bin/ppstory-server ./cmd/server

# 2. 启动（默认使用内存仓储，便于本地联调）
./bin/ppstory-server -config config/config.json
# 或
make run

# 3. 健康检查
curl http://127.0.0.1:8080/healthz
```

默认监听 `:8080`，作物生长时间在 `config/config.json` 中按开发节奏配置（20s/45s/90s/180s），上线前需调整。

切换 MySQL：

```bash
# 先执行建表脚本：deploy/sql/0001_init.sql
export PPSTORY_STORAGE_DRIVER=mysql
export PPSTORY_MYSQL_DSN='ppstory:ppstory@tcp(127.0.0.1:3306)/ppstory?charset=utf8mb4&collation=utf8mb4_0900_ai_ci'
./bin/ppstory-server -config config/config.json
```

配置优先级：`config/config.json` < 环境变量（`PPSTORY_HTTP_ADDR`、`PPSTORY_STORAGE_DRIVER`、`PPSTORY_MYSQL_DSN`）。

## 文档

- [工程结构与选型](docs/architecture.md)：分层、存储/缓存建议、启动与部署、一致性与回滚
- [接口与协议初稿](docs/api.md)：HTTP/WebSocket 取舍、接口清单、错误码、Godot 接入建议
- [数据模型初稿](docs/data-model.md)：核心结构、结算不变量、MySQL 表与索引
- [云服务器 MySQL/Redis 部署记录](docs/server-provision.md)：盘点、安装、验证、凭据路径与回滚
- [服务部署与客户端联调](docs/deployment.md)：systemd、日志、备份回滚、API Base 与注意事项
- 建表脚本：[deploy/sql/0001_init.sql](deploy/sql/0001_init.sql)

## 验证状态

| 项目 | 结果 |
| --- | --- |
| `go build ./...` | 通过 |
| `go vet ./...` | 通过 |
| `go test ./...` | 通过（服务层结算流 + HTTP 幂等/鉴权） |
| 实际启动 + curl 全链路 | 通过（登录/种植/收获/偷菜/订单/记录/邻居） |
| WebSocket | 通过（hello / ping-pong / farm.updated / steal.received） |
| MySQL 仓储实机验证 | 通过：150.158.110.58 上 MySQL 8.4.13 完成建表、注册/播种/收获/订单落库验证 |
| Redis 7.2 实机验证 | 通过：会话、幂等、偷菜冷却、在线状态与跨实例事件均已接入 |
| systemd 部署 | 通过：服务 active+enabled，8080 可访问，日志 `journalctl -u ppstory-server` |

真实 MySQL 联调前需要确认实例、账号权限与备份策略。

## 尚未实现（等确认后再做）

- Redis（会话、分布式限流/冷却、在线状态、排行榜）
- 好友关系与真实邻居推荐（当前 `/players` 临时返回其他玩家）
- 支付/渠道回调、发货与签名校验
- 地块解锁、商店购买种子、等级成长曲线
- 指标监控、容器化与 CI 部署脚本
