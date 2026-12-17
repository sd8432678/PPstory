# 工程结构与技术选型

## 1. 技术栈

| 组件 | 选型 | 说明 |
| --- | --- | --- |
| 语言 | Go 1.25 | 单二进制部署、并发模型简单、团队有 Go 背景 |
| HTTP | 标准库 `net/http`（Go 1.22 路由语法） | 不引第三方框架，减少依赖；`POST /api/v1/farm/plots/{index}/plant` 直接取 `PathValue` |
| WebSocket | `github.com/gorilla/websocket` | 成熟稳定，只做推送与心跳 |
| 数据库 | MySQL 8.x（已确认，线上 8.4.13） | InnoDB，utf8mb4；时间统一存 Unix 毫秒 `BIGINT` |
| 缓存 | Redis 7.2（已接入） | 会话、偷菜冷却、幂等结果、在线状态、跨实例事件 Pub/Sub |
| 日志 | 标准库 `log/slog` JSON 输出 | 便于后续接入采集 |
| 配置 | JSON + 环境变量覆盖 | 无额外依赖，启动时强校验 |

依赖只有两个：`gorilla/websocket`、`go-sql-driver/mysql`。

## 2. 工程结构

```
PPstory/
├── cmd/server/main.go              # 启动入口：装配依赖、启动 HTTP/WS、优雅退出
├── config/config.json              # 默认配置（开发用生长时间）
├── internal/
│   ├── config/config.go            # 配置加载、默认值、环境变量覆盖、启动校验
│   ├── domain/models.go            # 账号/地块/订单/偷菜记录等核心结构 + 深拷贝
│   ├── game/catalog.go             # 作物/道具目录、播种封盘产量、随机订单
│   ├── cache/                      # 会话/冷却/幂等/在线状态接口 + Redis/内存实现
│   ├── events/bus.go               # 事件总线（本地分发 + Redis Pub/Sub 跨实例）
│   ├── platform/idgen/idgen.go     # ID 与令牌生成
│   ├── protocol/protocol.go        # 响应码、统一 Envelope、分页结构
│   ├── service/
│   │   ├── auth.go                 # 游客登录、会话、登出、会话清理
│   │   ├── farm.go                 # 种植/收获/拜访/偷菜/流水/仓库
│   │   ├── order.go                # 订单生成、交付结算、过期与补单
│   │   ├── views.go                # 对外视图（自己/拜访两种地块视图）
│   │   ├── events.go               # 推送事件类型与负载
│   │   └── errors.go               # 业务错误 → 协议码/HTTP 状态
│   ├── store/
│   │   ├── store.go                # 仓储接口 + Tx 事务抽象
│   │   ├── memory/memory.go        # 内存实现（本地联调/单测）
│   │   └── mysql/mysql.go          # MySQL 实现（单事务 + 行锁 + 死锁重试）
│   └── transport/
│       ├── httpapi/                # 路由、鉴权、幂等、访问日志、CORS、handler
│       └── ws/hub.go               # 连接管理、事件路由、心跳、慢客户端丢弃
├── deploy/sql/0001_init.sql        # MySQL 建表、索引、迁移记录
├── docs/                           # 架构 / 接口 / 数据模型
├── Makefile
└── ReadMe.md
```

分层依赖方向：`transport → service → store/domain/game`，`store` 只依赖 `domain`，避免循环依赖。
WS 包通过 `Authenticator` 小接口复用认证，不反向依赖 service。

## 3. 一次写请求的链路

以“偷菜”为例：

1. `POST /api/v1/farms/{account_id}/steal` → CORS → 访问日志 → panic 恢复 → 路由。
2. 鉴权中间件解析 `Authorization: Bearer`，把账号 ID 放进上下文。
3. 幂等中间件：若带 `Idempotency-Key`，同账号同路径同 key 的请求串行化并复用首次结果。
4. Handler 只做参数解析，调用 `FarmService.Steal`。
5. Service 开启事务：
   - 读取小偷与受害者账号（MySQL 下 `SELECT ... FOR UPDATE`）；
   - 校验地块成熟、剩余产量、是否已偷过（小偷 + 地块 + 茬唯一）；
   - 扣减受害者产量、增加小偷仓库、写偷菜流水；
   - 全部成功才提交，任一步失败整体回滚。
6. 提交后通过事件总线推送：小偷收 `account.updated`，受害者收 `farm.updated` + `steal.received`。
7. 返回统一 `Envelope`。

## 4. 一致性与经济安全

| 风险 | 处理 |
| --- | --- |
| 客户端伪造作物/产量/收获时间 | 客户端只上报“意图”（作物 ID、地块下标），时间、产量、归属全部服务端计算 |
| 重复请求导致重复发奖 | ① 写接口支持 `Idempotency-Key` 结果缓存；② 偷菜 `(thief_id, cycle_key)` 唯一索引兜底；③ 订单状态机只允许 `open → completed` |
| 并发同时偷同一地块 | 内存实现全局锁；MySQL 单事务 + 行锁 + 唯一索引，冲突返回 1005 |
| 多账号结算不原子 | `Store.Update(fn)` 一次事务内读写多个账号；MySQL 死锁/锁等待自动重试 3 次 |
| 产量口径不一致 | 播种时用账号+地块+播种时间做种子封盘 `YieldTotal`，之后只增 `StolenQty` |
| 脚本高频刷接口 | 偷菜冷却（Redis `SET NX EX`，多实例共享）；写接口幂等 |
| 会话泄露 | 令牌 32 字节随机，服务端保存映射，可登出立即失效 |

已知边界（MVP 有意简化）：

- 会话、冷却、幂等、在线状态已迁 Redis；未配置 Redis 时退回进程内实现并告警，仅限单实例开发。
- 订单过期在读取时推导展示，不主动落库；下一次成功交付订单时统一补单/标记过期。
- 没有好友关系，“邻居列表”暂返回最近注册的其他玩家。

## 5. Redis 缓存（已接入）

Redis 7.2 已接入，配置见 `redis` 段（`addr` 为空时退回内存实现，仅限单实例开发）。键设计：

| 用途 | 键 | 结构/TTL |
| --- | --- | --- |
| 会话 | `ppstory:session:<token>` | string(account_id)，720h |
| 偷菜冷却 | `ppstory:cd:steal:<account_id>` | `SET NX EX 5s`，多实例共享 |
| 幂等结果 | `ppstory:idem:<account>:<pathHash>:<key>` | JSON 结果，10min |
| 幂等处理锁 | `ppstory:idem:lock:...` | `SET NX EX 30s`，防并发重复结算 |
| 在线状态 | `ppstory:presence:online` | ZSet，member=`account|instance`，score=过期时间，TTL 90s |
| 事件通道 | `ppstory:events` | Pub/Sub，跨实例推送 |

行为约定：

1. 幂等：先查结果，命中直接重放；未命中用 SETNX 抢锁，后到请求最多等待 5s；5xx 释放锁允许重试。
2. Redis 不可用时**失败关闭**：登录、写接口返回错误，不降级为无幂等/无冷却，以免重复结算。
3. 在线状态以心跳（25s ping）续期，连接断开即 ZREM；多实例按 `account|instance` 去重。
4. WebSocket 事件同时本地分发与 Redis 发布，Origin 相同的消息忽略，避免重复推送。
5. 后续如需排行榜、农场热缓存，可继续用 ZSet/string 扩展，键前缀统一 `ppstory:`。

容量与持久化建议：目前仅存小对象，AOF `everysec` 足够；如需重启不丢会话，可开启 RDB+AOF。Redis 与 MySQL 同机部署，仅监听 127.0.0.1。

## 6. 启动、部署与回滚

启动：

```bash
make build
./bin/ppstory-server -config config/config.json
```

启动日志会打印监听地址、存储驱动、版本；`/healthz` 返回 `{"status":"ok"}`。
进程收到 `SIGINT/SIGTERM` 后停止接收新请求、等待在途请求（默认 10s）、关闭 WS 连接与数据库连接池。

生产变更检查清单：

1. **先备份**：`mysqldump --single-transaction ppstory > backup_$(date +%F_%H%M).sql`。
2. **迁移**：按 `deploy/sql` 顺序执行，`schema_migrations` 记录版本；脚本只做增量，不删列。
3. **保留旧版本**：二进制按版本号存放（如 `ppstory-server-0.1.0`），软链 `current` 指向新版本。
4. **替换后核对**：`/healthz`、启动日志（addr/storage/version）、关键表行数、WS 连接数、错误日志。
5. **回滚**：软链切回旧版本并重启；数据库变更需准备反向脚本，禁止直接删表回滚。

日志目前为 JSON stdout，建议由 systemd/journald 或容器日志采集；指标（QPS、结算失败数、WS 连接数）尚未接入。

## 7. 后续演进建议

- 把作物/道具配置迁到配置中心或数据库并加版本号，支持热更与灰度。
- 多实例部署时验证 Redis Pub/Sub 推送与在线状态统计，必要时增加网关路由表。
- 增加好友/拜访关系表，替换临时邻居列表。
- 支付接入时单独建支付订单表，回调做签名校验与幂等发货，不复用游戏内订单。
- 增加管理后台/运维接口（补单、封号、发道具）时，必须单独鉴权并记录审计日志。
