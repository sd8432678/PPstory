# 真实服务端联调问题清单（客户端 → 服务端）

| 项目 | 内容 |
| --- | --- |
| 联调时间 | 2026-12-17 |
| 服务端 | `http://150.158.110.58:8080`，`/healthz` 联调期间由 `0.4.0` 升级到 `0.4.1` 再到 `0.4.3`（新增种子商店），`/api/v1/catalog` → `server.version 0.4.3` |
| 客户端 | Godot 4.5.1 stable，分支 `trae/agent-ff5bcaf7bc3c985e` |
| 协议依据 | 仓库分支 `trae/agent-6c14666572681060` 的 `docs/api.md`（**v0.3.0**，365 行） |
| 结论 | 登录 / 农场 / 播种 / 成熟 / 收获 / 订单 / 偷菜 / WS 推送 / 断线重连全部实测通过；**解锁第 7 块被服务端进度卡住，未跑通** |

## P0-1 解锁第 7 块在真实服务端不可达（阻塞验收）

实测链路：

1. `/api/v1/catalog` 的 `rules.plot_unlocks` 给出第 7 块 `unlock_level=3`、`price=300`；`rules.levels` 中 Lv.2 需 `cumulative_xp=200`、Lv.3 需 `450`。
2. 新账号初始资源固定为 `8 小麦种子 + 4 胡萝卜种子`（`initial_inventory`），且**没有种子商店/补种接口**（`/api/v1/shop`、`/api/v1/seeds`、`/api/v1/warehouse` 均 404）。
3. 实测经验产出：收获小麦每块 `+3~5 exp`，完成订单 `+10 exp`。把初始种子全部种完，最高只能到约 `44 exp`（账号 A0 实测 64 exp，含 2 单订单），**无法达到 Lv.3 的 450 exp**。
4. 客户端把金币刷到 347（>300）后点击解锁：弹窗条件满足金币，但等级 Lv.1 < Lv.3，按钮按条件置灰；直接调接口返回
   `HTTP 403 {"code":1003,"msg":"当前等级最多拥有 6 块地块，请先升级"}`（金币并未扣除）。
5. 结论：当前服务端经济/经验闭环下，任何新账号都无法解锁第 7 块，客户端无法完成该验收项。

建议（任选其一，需服务端/策划定）：
- 提供种子补充途径（商店、任务奖励、订单奖励种子，或收获返还种子）；
- 调整经验曲线或初始种子数量，使首个解锁周期可完成；
- 联调期给测试账号直接发放等级/金币（如内部接口），客户端按正式规则联调。

## P0-2 部署版本 0.4.0 与仓库 `docs/api.md`（0.3.0）不一致

`docs/api.md` 最新可见版本为 0.3.0，但部署服务端是 0.4.0，实测差异：

| 项 | docs/api.md（0.3.0） | 部署 0.4.0 实测 |
| --- | --- | --- |
| 作物 | 4 种（wheat/carrot/corn/tomato） | 6 种，新增 `potato`（Lv.4 / 300s）、`pumpkin`（Lv.12 / 600s）；`carrot` 改 Lv.2、`corn` Lv.6、`tomato` Lv.9 |
| 等级 | `levels[].exp_required`（Lv.2=10、Lv.10=320） | `levels[].cumulative_xp` + `xp_to_next` + `plot_cap`（Lv.2=200 … Lv.16=21940） |
| 第 7 块门槛 | Lv.2（`max_plots` 推导） | Lv.3（`rules.plot_unlocks`） |
| rules | 单一 `levels` 表 | 新增 `plot_unlocks[]`（含每块等级/价格）、`max_level`、`xp_to_next`、`plot_cap` |
| 订单 | 需求来自 4 种作物 | 订单会出现 `potato`/`pumpkin` 等当前等级种不了的作物 |

客户端已按**实测字段**实现（锁定地块读 `required_level` / `unlock_cost`，不硬编码数值），但文档需要更新，否则后续无法按文档验收。

## P1-1 错误码 2018 / 2019 / 3002 在真实服务端不存在

- `docs/api.md` 的错误码表只有 1001–1007、1500；
- 部署 0.4.0 实测：
  - 锁定地块播种 → `1003 地块尚未解锁`（不是 2019）；
  - 等级不足解锁 → `1003 当前等级最多拥有 6 块地块，请先升级`（不是 3002）；
  - 金币不足解锁 → `1006 金币不足，解锁需要 300 金币`；
  - 重复解锁 / 并发解锁因无法达到解锁条件，本轮未能构造。
- 这三个码只出现在 QA 分支 `trae/agent-1099b8c98fe2f612` 的桩服务基线（`tests/api/stub_server.py`）里，与真实服务端不一致。
- 客户端已做防御性中文映射（`Protocol.ERROR_TEXT` 的 2018/2019/3002），但需要服务端确认最终码表，否则 UI 无法区分“重复解锁/锁定地播种/等级不足”。

## P1-2 订单可完成性依赖未解锁作物

新账号 3 个订单随机生成，实测多次出现 `potato`（Lv.4）、`pumpkin`（Lv.12）、`corn`（Lv.6）、`tomato`（Lv.9）需求，而账号只有 Lv.1 和初始种子，订单会长期不可交付。建议订单生成时按玩家等级过滤作物，或明确“先升级再接单”的玩法口径。

## P1-3 文档缺经验/金币来源说明

`docs/api.md` 未写明收获经验公式（实测 = 产量）、订单经验（实测 +10）、金币来源（实测仅订单，收获不给金币）。客户端倒计时/展示不受影响，但数值验收需要文档口径。

## P2-1 推送事件字段补充确认

本轮实测收到（均已按 `data` 直接消费）：

- `farm.updated`：`{reason, plots}`，`reason` 实测有 `plant` / `harvest` / `unlock`；
- `account.updated`：`{player, inventory}`；
- `orders.updated`：`{orders}`；
- `steal.received`：本轮未构造“被偷”场景（偷菜成功一侧已验证），字段 `{record, plots}` 待服务端确认（文档 5 节有写，实测未覆盖）。

## P2-5 服务端 0.4.3 商店接口未写入 `docs/api.md`

0.4.3 新增的种子商店接口目前只在客户端实测确认，文档（0.3.0）中没有：

- `GET /api/v1/shop/seeds` → `{items:[{crop_id,crop_name,seed_item_id,seed_name,unlock_level,price,owned}], total}`，服务端已按玩家等级过滤；
- `POST /api/v1/shop/seeds/buy`，body `{crop_id, qty}`，需 `Idempotency-Key`，返回 `{player, inventory, bought:{crop_id,item_id,qty,unit_price,cost}}`；
- 错误：`1001`（缺 crop_id / qty≤0）、`1003`（等级不足，msg 会带所需等级）、`1006`（金币不足）。

注意 `1006` 在文档里写作“种子或物品不足”，实测同时用于 **金币不足**；建议在文档中补一句说明，或拆分独立码，便于客户端区分文案。

## P2-2 WS 401 与 token 生命周期

token 失效时 `/ws` 返回 401；客户端已改为“未登录不建连、重连时按当前 token 重算地址”。另：文档写服务端 25s ping、60s 无 pong 断开，实测连接稳定；客户端 20s 应用层 ping + 50s 无 pong 主动重连，重连后退避 1s 起、上限 30s，重连成功先拉 `/farm`、`/orders`，已实测通过。

## P2-3 服务端 0.4.1 作物配置变更未同步文档

联调期间服务端从 0.4.0 升到 0.4.1，`/catalog` 数值变化（实测）：

| 作物 | 生长秒数 | 解锁等级 | 产量 |
| --- | --- | --- | --- |
| wheat | 120 | 1 | 3 |
| carrot | 900 | 2 | 4 |
| potato | 3600 | 4 | 5 |
| corn | 14400 | 6 | 6 |
| tomato | 28800 | 9 | 8 |
| pumpkin | 57600 | 12 | 8 |

`docs/api.md`（0.3.0）仍写 wheat 20s、carrot 45s 等旧值。客户端只用 `ripe_at` / `remain_seconds` 倒计时，不硬编码生长时间，因此不受影响；但数值验收需要文档同步。

## P2-4 作物清单已对齐（美术 `203bc4c`）

`bdec17d` 用 `crop_potato_s1..s4` 替换白菜，`cccb280` 校正土豆基线，`203bc4c` 修正 `crop_pumpkin_s1`。客户端按 `offset=(−64,−156)`、`scale=0.398` 接入，服务端 0.4.1 的 6 种作物均有美术。

复核 24 张作物帧的不透明收边行：全部为 `y=156`，相对格心偏差 0。

## 实测通过项（供服务端对照）

| 项 | 结果 |
| --- | --- |
| 游客登录（`device_id` 同设备复用账号） | 通过，`created/expires_at` 正常 |
| 农场快照 24 格：`plot_count=6`、18 格 `unlocked=false` | 通过 |
| 锁定地块 `required_level` / `unlock_cost`（第 7 块 Lv.3 / 300） | 通过 |
| 解锁失败错误码与中文 `msg`（1003 / 1006） | 通过 |
| 播种 → `growing` + `ripe_at` 倒计时（server_time 校准，剩 16s 截图） | 通过 |
| 成熟（`ripe`）→ 收获 `gained` / 经验 | 通过（6/6 块） |
| 订单列表与交付：金币 200 → 347，2 单完成 | 通过 |
| 邻居农场拜访 + 偷菜 `gained` | 通过（小麦 ×1） |
| WebSocket `hello` / `farm.updated` / `account.updated` / `orders.updated` | 通过（29 条事件） |
| 断线重连：强制断开 → 1s 重连 → 全量刷新（断线期间 HTTP 写入的生长状态回显） | 通过 |
| 请求重试：网络失败同幂等键重试 2 次 | 通过 |
