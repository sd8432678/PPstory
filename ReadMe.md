# PPstory

农场游戏客户端工程（Godot 4.5.1 / 2D 等距 / PC Windows 优先）。

当前阶段：**阶段 1（协议 v1，真实服务端联调）**——游客登录 → 农场快照（24 格：6 格解锁 / 18 格锁定）→ 锁定地块解锁购买 → 播种 → 成熟 → 收获 → 订单交付 → 邻居农场偷菜 → WebSocket 推送 / 断线重连。
所有美术与 UI 仍为占位资源，标注 `PLACEHOLDER`。

> 真实服务端联调结论与阻塞项见 [docs/integration_issues.md](docs/integration_issues.md)：除“解锁第 7 块”外全部跑通；该步骤被服务端经验/种子经济卡住（新账号无法达到 Lv.3）。

## 环境要求

| 项目 | 说明 |
| --- | --- |
| 引擎 | **Godot 4.5.1 stable**（团队统一版本） |
| 脚本 | GDScript |
| 目标平台 | PC Windows（x86_64）优先，后续扩 Android |
| 画面 | 2D 等距 4 列 × 6 行，视口 1280×720，`canvas_items`/`expand`，`gl_compatibility` |

## 启动方式

1. **编辑器**：Godot 4.5.1 导入本目录 `project.godot` → F5。
2. **命令行**：
   ```bash
   godot --path .                       # 启动主场景（登录页）
   godot --headless --path . --import   # 新克隆未开过编辑器时先导入资源
   ```
3. **本地 mock（仅离线自测，联调以真实服务端为准）**：
   ```bash
   python3 tools/mock_server.py 8099
   PPSTORY_API_BASE_URL=http://127.0.0.1:8099 godot --path .
   ```

## 服务端地址配置

优先级从低到高：

1. `project.godot` → `[ppstory] network/api_base_url`（默认联调环境 `http://150.158.110.58:8080`）；
2. 环境变量 `PPSTORY_API_BASE_URL`（代理/隧道场景用）；
3. 登录页「服务端地址」输入框（运行时修改）。

请求超时：`[ppstory] network/request_timeout`（默认 10 秒）。
WebSocket 地址由 `api_client.gd` 的 `ws_url()` 从同一 Base URL 推导（`http→ws`、`https→wss`，token 走 `?token=`），也可用 `PPSTORY_WS_URL` 覆盖。

## 阶段 1 操作说明

1. 登录页填服务端地址（昵称可空）→「游客登录」→ 进入农场；
   设备号自动生成并保存在 `user://device_id`，同设备重复登录复用同一账号。
2. 农场固定 **4 列 × 6 行 = 24 格**（144×84 等距）：服务端 `plot_count` 决定解锁格数（开局 6 格），其余灰色带锁。
3. 点击锁定地块 → 弹出解锁条件（地块号 / `required_level` / `unlock_cost` / 当前等级与金币）→「确认购买」；
   - 等级或金币不足时按钮置灰并提示原因；
   - 购买成功自动刷新农场与金币，服务端会推送 `farm.updated(reason=unlock)`。
4. 点击已解锁空地 →「播种（小麦）」；生长中显示按 `server_time` 校准的剩余秒数；成熟后 →「收获」。
5. 顶栏「订单」→ 查看需求与奖励，`can_complete` 为真才可「交付」；交付后金币/仓库即时刷新。
6. 顶栏「邻居农场」→ 输入邻居账号 ID → 选中成熟地块 →「偷菜」→「返回我的农场」。
7. 顶栏显示 `WS 已连接 / 重连中`；断线自动重连（1/2/4…上限 30s），重连成功先拉 `/farm`、`/orders` 全量校准。

## 协议与网络层

已按服务端 `docs/api.md`（v1，0.3.0 文档）+ 部署 0.4.0 实测接入：

- Base URL + `/api/v1` 前缀；信封 `{code,msg,data,server_time}`；`code=0` 成功；
- 鉴权 `Authorization: Bearer <token>`；写请求自动带 `Idempotency-Key`；
- 地块按 `index`（0–23），`index` ↔ `(x,y)` 按 4 列换算；`state` 取 `empty/growing/ripe`；
- 玩家字段 `nickname/level/coins/exp/plot_count`；订单 `requirements/reward_coins/can_complete`；
- 锁定地块字段 `required_level` / `unlock_cost`（旧名 `unlock_level` / `unlock_coins` 仅作 fallback）；
- 错误码按文档映射为中文提示（1001–1007、1500），1002 自动回登录页；
- **倒计时**：`ripe_at - Net.server_now_ms()`，每个 HTTP/WS 响应都用 `server_time` 校准本地偏差，不用本地时间判定成熟；
- **请求重试**：网络失败 / HTTP 5xx 用同一 `Idempotency-Key` 重试 2 次（间隔 0.5s、1.5s），业务错误不重试；
- **WebSocket**：`WebSocketPeer` 每帧 `poll()`，20s 应用层 ping，50s 无 pong 主动重连，指数退避 1→30s；
  事件 `farm.updated` / `account.updated` / `steal.received` / `orders.updated`，场景收到后以服务端快照为准刷新。

待服务端确认（见问题清单）：

| 项 | 现状 |
| --- | --- |
| 错误码 `2018/2019/3002` | 真实服务端 0.4.0 未使用（统一 1003/1006）；客户端已做防御性映射 |
| 第 7 块解锁条件 | 部署实测 Lv.3 + 300 金币；新账号无种子补给，等级不可达 |
| `docs/api.md` 版本 | 仓库为 0.3.0，部署为 0.4.0（作物/等级/解锁规则均有差异） |

客户端分层：`Net`（HTTP/token/幂等/重试/校时）→ `Ws`（推送/心跳/重连）→ `Protocol`（字段归一化）→ 场景/UI。**URL 只出现在 `api_client.gd`**，UI 不拼接任何接口路径。

## 目录结构

```
PPstory/
├─ project.godot              # 主场景、窗口、ppstory 网络配置、Net/Ws 自动加载
├─ export_presets.cfg         # Windows Desktop 导出预设
├─ assets/
│  ├─ art/placeholder/        # 占位美术（PLACEHOLDER 标注 + PLACEHOLDER.txt）
│  │  ├─ soil_iso_PLACEHOLDER.svg       # 解锁地块 144×84
│  │  ├─ locked_iso_PLACEHOLDER.svg     # 锁定地块 144×84（灰色 + 锁）
│  │  ├─ plot_highlight_PLACEHOLDER.svg # 选中描边 144×84
│  │  ├─ crop_seedling_PLACEHOLDER.svg  # 幼苗 48×56
│  │  └─ crop_mature_PLACEHOLDER.svg    # 成熟作物 56×64
│  └─ tiles/farm_tileset_PLACEHOLDER.tres  # TileSet isometric，tile_size 144×84
├─ scenes/
│  ├─ login/login.tscn        # 游客登录页
│  └─ farm/
│     ├─ farm.tscn            # 农场：网格 + 顶栏（含 WS 状态）+ 操作栏 + 解锁/订单/邻居面板
│     └─ farm_grid.tscn       # 网格：Soil(TileMapLayer) + Locked + Crops + Highlight
├─ scripts/
│  ├─ net/api_client.gd       # HTTP 层（Net）：端点、token、幂等键、重试、server_time 校时
│  ├─ net/ws_client.gd        # WebSocket（Ws）：心跳、事件分发、指数退避重连
│  ├─ net/protocol.gd         # 协议适配层：v1 字段归一化、错误码文案
│  ├─ login/login_screen.gd   # 游客登录流程
│  ├─ farm/farm_scene.gd      # 农场流程：快照/解锁/播种/收获/订单/偷菜/推送刷新
│  ├─ farm/farm_grid.gd       # 等距网格渲染（含锁定态）、选中、取景包围盒
│  └─ ui/orders_panel.gd      # 订单列表与交付
├─ ui/
│  ├─ orders_panel.tscn
│  └─ theme/ppstory_ui_theme.tres
├─ tools/mock_server.py       # 本地 mock 服务端（仅离线自测，非正式后端）
├─ docs/integration_issues.md # 真实服务端联调问题清单（给服务端）
└─ docs/verification_*.png    # 实跑验证截图（Godot 忽略该目录）
```

## 美术规格与占位资源

- 等距 2D：格子 **144×84**，半格 **72×42**，TileSet `tile_shape = isometric`；24 格固定网格。
- 锁定地块使用独立占位贴图（灰底 + 锁图标），与解锁地块形态一致，仅外观区分。
- 占位识别：目录名、`_PLACEHOLDER` 文件名、洋红小三角、HUD/登录页文案、`PLACEHOLDER.txt`。
- 替换正式美术：保持同名同尺寸（或同步改 TileSet `tile_size`），去掉 `_PLACEHOLDER` 后缀与洋红角标。

## 验证记录

Godot 4.5.1（Linux + Xvfb 软件渲染）对**真实服务端 0.4.0**实跑：

- 主流程 **33 项断言全部通过**（登录 → 6/18 → 锁定弹窗 → 播种 → 成熟 → 收获 6 块 → 订单交付 2 单 → 偷菜 → WS 推送）；
- 断线重连专项 **10 项断言全部通过**（强制断开 → 自动重连 → 重连后全量刷新 → 校时偏差 0ms）；
- 请求重试专项通过（断网端口：3 次尝试、同幂等键、约 2s 后返回“已重试 2 次”）。

| 验证项 | 结果 |
| --- | --- |
| 游客登录（同设备复用账号） | 通过 |
| 24 格中 6 格解锁 / 18 格锁定带锁标记 | 通过 |
| 点击锁定地块弹出真实条件（第 7 块 Lv.3 / 300 金币） | 通过 |
| 等级不足时确认按钮置灰并提示原因 | 通过 |
| 播种 → 倒计时（server_time，剩 16 秒）→ 成熟 → 收获 6/6 | 通过 |
| 订单交付 2 单：金币 200 → 347 | 通过 |
| 邻居农场偷菜：获得小麦 ×1 | 通过 |
| WS 已连接，收到 `farm.updated` / `account.updated` / `orders.updated` | 通过 |
| 断线重连 + 重连后全量校准 | 通过 |
| **解锁第 7 块成功** | **阻塞**：新账号种子耗尽仍只有 64 exp < Lv.3 的 450，服务端返回 1003 |

截图：[农场 6/18 锁定](docs/verification_real_01_farm_locked.png)、[解锁弹窗](docs/verification_real_02_unlock_dialog.png)、[播种倒计时](docs/verification_real_03_planted_countdown.png)、[成熟](docs/verification_real_04_ripe.png)、[收获](docs/verification_real_05_harvested.png)、[订单](docs/verification_real_06_orders.png)、[订单交付](docs/verification_real_07_order_delivered.png)、[解锁被等级阻塞](docs/verification_real_08_unlock_blocked_by_level.png)、[偷菜](docs/verification_real_09_steal.png)、[WS 推送](docs/verification_real_10_ws_events.png)、[断线重连](docs/verification_real_11_ws_reconnect.png)。

> 历史 mock 截图：`docs/verification_01..06_*.png`（仅存档，结论以真实服务端截图为准）。

## 未包含（后续）

- 解锁第 7 块的完整成功链路：等服务端提供种子补给/经验曲线调整或测试账号等级后复测。
- 服务端 `docs/api.md` 升级到 0.4.0 后的逐字段对齐（作物、等级、`plot_unlocks`、错误码表）。
- 完整作物/仓库/出售、成长时间表、等级经验展示。
- 正式 UI 与美术资源、音频、存档。
- Android 适配与出包、热更。
