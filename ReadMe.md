# PPstory

农场游戏客户端工程（Godot 4.5.1 / 2D 等距 / PC Windows 优先）。

当前阶段：**阶段 1（协议 v1，真实服务端联调）+ 美术批次 1 + 种子商店 + 新手引导/背包 + UI 皮肤 v1**——游客登录 → 农场快照（24 格：6 格解锁 / 18 格锁定）→ 锁定地块解锁购买 → 种子商店 → 播种 → 成熟 → 收获 → 背包出售 → 订单交付 → 邻居农场偷菜 → WebSocket 推送 / 断线重连；顶栏展示经验条与新手链当前目标。
地块与作物已替换为美术批次 1 正式资源；种子商店、新手链与出售对接服务端 0.4.6 线上接口；HUD、弹窗、商店、背包、订单、引导卡已换 UI 皮肤（`trae/art-batch1`），批次 2 的 @2x 与关闭控件已接入。客户端 UI 回归入口：`tools/ui_smoke.sh`。

> 真实服务端联调结论与阻塞项见 [docs/integration_issues.md](docs/integration_issues.md)：除“解锁第 7 块”外全部跑通；该步骤被服务端经验/种子经济卡住（新账号无法达到 Lv.3）。

## 环境要求

| 项目 | 说明 |
| --- | --- |
| 引擎 | **Godot 4.5.1 stable（团队锁定，不随平台侧升级）**：本工程与 `tools/ui_smoke.sh` 都固定 `4.5.1-stable`（`4.5.1.stable.official.f62fdbde1`）。平台/工具链侧若要用其他版本（含 4.6+ 或 4.5.2），需单独评估并走回归，不允许顺手升级 |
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
5. 顶栏「种子商店」→ 显示当前等级可购买的种子（名称 / 单价 / 持有量），选择数量后「购买」；
   成功即时刷新面板金币、持有量与顶栏金币；等级不足的种子服务端不下发（客户端保留置灰兜底），金币不足按 1008 提示差额。
6. 顶栏经验条显示当前等级进度（按 `/catalog` 等级表 + `player.exp` 计算）；「下一目标」优先显示 `/newbie` 当前步骤与还差数量，奖励同时展示经验与金币。
7. 左侧新手引导卡展示服务端步骤文案、进度与奖励；每次播种/收获/出售/交付后自动拉取 `/newbie` 刷新，完成后自动切到下一步（客户端不自行判定完成）。
8. 顶栏「背包」→ 查看种子与产物数量；产物可填写数量出售（单价取自 `/catalog`，实际金额由服务端计算），种子不可出售。
9. 顶栏「订单」→ 按「可交付 / 筹备中 / 已过期 / 已交付」分组：可交付按钮高亮，材料不足置灰，过期整行置灰。
   - 0.4.7 起订单有 24 小时 TTL（测试实例 120 秒）：每行显示剩余时间（按 `expires_at` + `server_time` 本地倒计时，面板开着时每秒刷新）；剩余不足 3 小时变红并标「即将过期」。
   - 倒计时归零自动刷新，订单落进「已过期」分组；面板没打开时每分钟对一次 `/orders`，有订单进入 3 小时窗口会主动弹提示（每个订单只提示一次）。
10. 顶栏「邻居」→ 直接按服务端返回顺序展示推荐列表（四因子加权由服务端算，客户端**不再排序**），昵称 / 等级 / 地块数；20 人时列表内滚动查看，点「去串门」进入对方农场偷菜，不再手输账号 ID。
11. 顶栏显示连接异常提示（正常时不显示）；断线自动重连（1/2/4…上限 30s），重连成功先拉 `/farm`、`/orders` 全量校准。

## 协议与网络层

已按服务端 `docs/api.md`（v1，0.3.0 文档）+ 部署 0.4.0 实测接入：

- Base URL + `/api/v1` 前缀；信封 `{code,msg,data,server_time}`；`code=0` 成功；
- 鉴权 `Authorization: Bearer <token>`；写请求自动带 `Idempotency-Key`；
- 地块按 `index`（0–23），`index` ↔ `(x,y)` 按 4 列换算；`state` 取 `empty/growing/ripe`；
- 玩家字段 `nickname/level/coins/exp/plot_count`；订单 `requirements/reward_coins/can_complete`；
- 种子商店（0.4.3 起）：`GET /api/v1/shop/seeds`（按等级过滤，含 `seed_name/price/owned`）、
  `POST /api/v1/shop/seeds/buy`（`{crop_id, qty}`，幂等，返回 `{player, inventory, bought}`；1003 等级不足 / 1008 金币不足 / 1001 参数错误）；
- 锁定地块字段 `required_level` / `unlock_cost`（旧名 `unlock_level` / `unlock_coins` 仅作 fallback）；
- 错误码按文档映射为中文提示（1001–1007、1500），1002 自动回登录页；
- **倒计时**：`ripe_at - Net.server_now_ms()`，每个 HTTP/WS 响应都用 `server_time` 校准本地偏差，不用本地时间判定成熟；
- **请求重试**：网络失败 / HTTP 5xx 用同一 `Idempotency-Key` 重试 2 次（间隔 0.5s、1.5s），业务错误不重试；
- **WebSocket**：`WebSocketPeer` 每帧 `poll()`，20s 应用层 ping，50s 无 pong 主动重连，指数退避 1→30s；
  事件 `farm.updated` / `account.updated` / `steal.received` / `orders.updated`，场景收到后以服务端快照为准刷新。

待服务端确认（见问题清单）：

| 项 | 现状 |
| --- | --- |
| 错误码 `2018/2019/3002` | 真实服务端 0.4.x 未使用（统一 1003/1006/1008）；客户端已做防御性映射 |
| 第 7 块解锁条件 | 部署实测 Lv.3 + 300 金币；新账号无种子补给，等级不可达 |
| `docs/api.md` 版本 | 仓库为 0.3.0，部署为 0.4.0（作物/等级/解锁规则均有差异） |

客户端分层：`Net`（HTTP/token/幂等/重试/校时）→ `Ws`（推送/心跳/重连）→ `Protocol`（字段归一化）→ 场景/UI。**URL 只出现在 `api_client.gd`**，UI 不拼接任何接口路径。

## 目录结构

```
PPstory/
├─ project.godot              # 主场景、窗口、ppstory 网络配置、Net/Ws 自动加载
├─ export_presets.cfg         # Windows Desktop 导出预设
├─ assets/
│  ├─ art/
│  │  ├─ tiles/               # 地块 176×116（144×84 菱形 + 16px 透明外扩）
│  │  │  └─ tiles_atlas.png   # 8 格图集：plow/dry/grass/wet × 2 变体
│  │  ├─ crops/               # 6 作物 × 4 阶段，128×160，底部基线 (64,157)
│  │  ├─ props/               # 装饰 34 件（批次 1 交付，暂未接入场景）
│  │  ├─ ui/                  # UI 图标 10 件（暂未接入 HUD）
│  │  │  ├─ skin/             # UI 皮肤 v1：资源条/按钮三态/弹窗/订单/商店/背包底板+单格/引导卡 + ui_skin.tres
│  │  │  ├─ ui_skin_manifest.json
│  │  │  └─ typography.md      # 字号/颜色/描边/间距规格
│  │  └─ manifest.json        # 美术交付清单（尺寸/锚点/说明）
│  └─ tiles/farm_tileset.tres # TileSet isometric，tile_size 144×84，region 176×116
├─ scenes/
│  ├─ login/login.tscn        # 游客登录页
│  └─ farm/
│     ├─ farm.tscn            # 农场：网格 + 顶栏（含 WS 状态）+ 经验/目标条 + 引导卡 + 解锁/订单/商店/背包/邻居面板
│     └─ farm_grid.tscn       # 网格：Soil(TileMapLayer) + Locked + Crops + Highlight
├─ scripts/
│  ├─ net/api_client.gd       # HTTP 层（Net）：端点、token、幂等键、重试、server_time 校时
│  ├─ net/ws_client.gd        # WebSocket（Ws）：心跳、事件分发、指数退避重连
│  ├─ net/protocol.gd         # 协议适配层：v1 字段归一化、错误码文案
│  ├─ login/login_screen.gd   # 游客登录流程
│  ├─ farm/farm_scene.gd      # 农场流程：快照/解锁/播种/收获/订单/商店/推送刷新
│  ├─ farm/farm_grid.gd       # 等距网格渲染（含锁定态/作物四阶段）、选中、取景包围盒
│  ├─ ui/orders_panel.gd      # 订单列表与交付
│  ├─ ui/seed_shop_panel.gd   # 种子商店：列表/数量/购买/错误码文案
│  └─ ui/inventory_panel.gd   # 背包/仓库：数量展示与出售
├─ ui/
│  ├─ orders_panel.tscn
│  ├─ seed_shop_panel.tscn
│  ├─ inventory_panel.tscn
│  ├─ theme/ppstory_ui_theme.tres  # 全局主题：按钮三态（皮肤九宫格）、字体、输入框
│  └─ theme/panel_skin.tres        # 面板主题：按钮三态 + 紧凑按钮 BtnSm + 木面文字 OnWood + 弹窗九宫格 + 进度条
├─ tools/mock_server.py       # 本地 mock 服务端（仅离线自测，非正式后端）
├─ docs/integration_issues.md # 真实服务端联调问题清单（给服务端）
└─ docs/verification_*.png    # 实跑验证截图（Godot 忽略该目录）
```

## 美术资源（批次 1）

来源：分支 `trae/art-batch1`（commit `203bc4c`，80 张 PNG + `manifest.json`；`bdec17d` 用土豆四帧替换白菜，`cccb280` 校正土豆基线，`203bc4c` 修正最后一帧南瓜 s1，24 帧收边行统一为 156）。

- **地块**：源图 176×116 = 144×84 菱形 + 四周 16px 透明外扩；菱形在贴图内居中，因此 TileSet 的 `texture_origin` 保持 `(0,0)`（manifest 的 `spec.godot_tileset` 已明确 `texture_origin=(0,0)`；“+16”指外扩像素，不是偏移量）。
- **TileSet**：`assets/tiles/farm_tileset.tres`，`tile_shape = isometric`、`tile_size = 144×84`、`texture_region_size = 176×116`；8 格图集 `tiles_atlas.png`（plow/dry/grass/wet × a/b）。
  - 已解锁：`plow`（a/b 按格交替）；锁定：`grass`（a/b 交替）+ 半透明压暗 + “锁”字标记。
- **作物**：128×160，底部锚点 `(64,156)`；`Sprite2D.centered = false`、`offset = (-64,-156)`、`scale = 0.398`，落点为地块菱形中心。
  - 四阶段按 `planted_at → ripe_at` 进度切帧（1..4），成熟固定第 4 帧；拜访他人农场缺 `planted_at` 时用第 2 帧。
  - 帧表在 `scripts/farm/farm_grid.gd` 的 `CROP_STAGES`，覆盖服务端 0.4.1 全部 6 种作物（wheat/carrot/corn/tomato/pumpkin/potato）。
  - 实测基线（0.398 缩放后相对格心）：24 帧收边行全部为 156，偏差 0。
- **导入参数**：Lossless（`compress/mode=0`）、关闭 mipmap、Fix Alpha Border 开启、`detect_3d/compress_to=0`、Filter 采用清单要求的 Linear（项目默认）。
- **未接入**：`props`（34 件装饰）、`ui` 下的 10 件图标（UI 皮肤 v1 已单独接入，见下节）；选中高亮改为 `Polygon2D + Line2D` 菱形描边，不依赖占位贴图。
- **阶段 1 无角色**：农夫四向静帧（`assets/art/characters/`）已移除，工程内无角色 Sprite/AnimatedSprite 与相关导出配置；场景只保留地块、作物、装饰、建筑和 UI。

## 验证记录

Godot 4.5.1（Linux + Xvfb 软件渲染）对**真实服务端**实跑（联调期间服务端 0.4.0 → 0.4.1 → 0.4.3 → 0.4.4 → 0.4.5：作物时长调整、种子商店、拆分 1008、新手链改版与登录礼包；客户端倒计时只依赖 `ripe_at`，新手链只渲染服务端数据）：

- 主流程 **33 项断言全部通过**（登录 → 6/18 → 锁定弹窗 → 播种 → 成熟 → 收获 6 块 → 订单交付 2 单 → 偷菜 → WS 推送）；
- 断线重连专项 **10 项断言全部通过**（强制断开 → 自动重连 → 重连后全量刷新 → 校时偏差 0ms）；
- 请求重试专项通过（断网端口：3 次尝试、同幂等键、约 2s 后返回“已重试 2 次”）。

| 验证项 | 结果 |
| --- | --- |
| 游客登录（同设备复用账号） | 通过 |
| 24 格中 6 格解锁 / 18 格锁定带锁标记 | 通过 |
| 点击锁定地块弹出真实条件（第 7 块 Lv.3 / 300 金币） | 通过 |
| 等级不足时确认按钮置灰并提示原因 | 通过 |
| 播种 → 倒计时（server_time）→ 成熟 → 收获 6/6 | 通过 |
| 订单交付 2 单：金币 200 → 347 | 通过 |
| 邻居农场偷菜：获得小麦 ×1 | 通过 |
| WS 已连接，收到 `farm.updated` / `account.updated` / `orders.updated` | 通过 |
| 断线重连 + 重连后全量校准 | 通过 |
| **解锁第 7 块成功** | **阻塞**：新账号种子耗尽仍只有 64 exp < Lv.3 的 450，服务端返回 1003 |

截图：[农场 6/18 锁定](docs/verification_real_01_farm_locked.png)、[解锁弹窗](docs/verification_real_02_unlock_dialog.png)、[播种倒计时](docs/verification_real_03_planted_countdown.png)、[成熟](docs/verification_real_04_ripe.png)、[收获](docs/verification_real_05_harvested.png)、[订单](docs/verification_real_06_orders.png)、[订单交付](docs/verification_real_07_order_delivered.png)、[解锁被等级阻塞](docs/verification_real_08_unlock_blocked_by_level.png)、[偷菜](docs/verification_real_09_steal.png)、[WS 推送](docs/verification_real_10_ws_events.png)、[断线重连](docs/verification_real_11_ws_reconnect.png)。

> 以上 `verification_real_*` 截图拍摄于占位美术阶段，仅作流程存档；当前美术见下方批次 1 验收图。

### 种子商店验收（服务端 0.4.4）

| 验证项 | 结果 |
| --- | --- |
| `GET /api/v1/shop/seeds` 列表：名称 / 单价 / 持有量，按等级过滤（Lv.1 仅小麦） | 通过 |
| 购买 2 份：金币 200 → 188，持有 30 → 32，面板与顶栏同步 | 通过 |
| 数量超出：服务端 `1008 金币不足，需要 228，当前 188`，面板提示“还差 40 金币（单价 6 × 38）” | 通过 |
| 等级不足（直接购买胡萝卜）：服务端 1003，文案“等级不足：该种子需要 Lv2 解锁” | 通过 |
| 参数错误（qty=0 / 缺 crop_id）：服务端 1001，文案按 1001 提示 | 通过 |
| `1006` 仅表示物品不足，与 `1008` 金币不足互斥 | 通过（映射核对） |

截图：[商店列表](docs/verification_shop_01_list.png)、[购买成功](docs/verification_shop_02_bought.png)、[金币不足](docs/verification_shop_03_coins_error.png)、[等级不足](docs/verification_shop_04_level_error.png)。

### P2 与出售链复验（服务端 0.4.6）

| 验证项 | 结果 |
| --- | --- |
| 订单分组：可交付 / 筹备中 / 已交付·已过期 | 通过（可交付 2 / 筹备中 1 / 已结束 1，交付后 0/3/2） |
| 已交付整行置灰、按钮显示「已交付」；材料不足显示「材料不足」 | 通过 |
| 多次刷新（手动/交付/推送）不重复渲染订单行 | 通过（刷新序号 + 立即清空） |
| 邻居推荐列表：昵称/等级/地块数 + 去串门 | 通过（20 位，不展示账号 ID） |
| 顶栏/登录页开发文案清理（账号 ID、WS 状态、阶段 1、占位 UI、设备号、协议） | 通过 |
| 出售部分扣减：卖 1 个，库存 3→2 | 通过 |
| 卖光：剩余 2 个卖出，库存为空 | 通过（0.4.6 修复后不再回滚） |
| 再卖：返回 `1006`（物品不足），库存不变 | 通过 |

截图：[订单分组](docs/verification_p2_02_orders_grouped.png)、[已交付置灰](docs/verification_p2_03_orders_delivered.png)、[邻居推荐](docs/verification_p2_04_neighbors.png)、[登录页](docs/verification_p2_05_login_clean.png)、[部分出售](docs/verification_sell_01_partial.png)、[卖光](docs/verification_sell_02_sold_out.png)。

### 打磨验收（服务端 0.4.5，AI 试玩反馈 P0/P1）

| 验证项 | 结果 |
| --- | --- |
| P0 收获后作物贴图立即消失、点刷新不叠加 | 通过（收获后 `Crops` 子节点 0；连续刷新 2 次仍 0，地块为「空地」） |
| P1 新手引导卡：步骤文案/进度/奖励全部来自 `/newbie` | 通过（“收获 3 次小麦”0/3 → 1/3，奖励「+40 经验 +20 金币」） |
| P1 顶栏经验条与「下一目标」 | 通过（登录礼包 60 XP → 60/200；收获后 61/200，目标还差 2 次） |
| P1 背包：种子/产物数量可见，产物可出售 | 通过（小麦 ×3 出售，+9 金币，金币 200 → 209） |
| 出售后库存扣减 | **服务端缺陷**：出售响应库存正确，但随后读取又恢复，详见问题清单 P0-1 |

截图：[引导与经验条](docs/verification_polish_01_newbie.png)、[播种](docs/verification_polish_02_planted.png)、[成熟](docs/verification_polish_03_ripe.png)、[收获后无残留](docs/verification_polish_04_harvested.png)、[连续刷新无叠加](docs/verification_polish_05_refresh_no_ghost.png)、[背包](docs/verification_polish_06_inventory.png)、[出售](docs/verification_polish_07_sold.png)。

### 美术批次 1 验收

| 验证项 | 结果 |
| --- | --- |
| 24 格拼装：4×6、6 格耕地 + 18 格草地锁定，无透明缝隙/错位 | 通过（含 2× 放大接缝检查） |
| TileSet：region 176×116、tile 144×84、菱形居中，`texture_origin=(0,0)` 对齐 | 通过 |
| 6 种作物 × 4 阶段同基线（锚点 (64,156)、offset -156、scale 0.398） | 通过（24 帧收边行均 156，偏差 0） |
| 实机（真实服务端）：6 块小麦同屏出现阶段 4/3/3/2/1/1 | 通过 |
| 无网络写操作时作物阶段自动推进（1→2，每秒按 `ripe_at` 刷新） | 通过 |
| 锁定地块：草地 + 压暗 + “锁”字标记；点击弹出真实解锁条件 | 通过 |

截图：[24 格拼装](docs/verification_art_01_tiles_24.png)、[6 作物 × 4 阶段](docs/verification_art_02_crop_stages.png)、[实机锁定地块](docs/verification_art_03_farm_locked_tiles.png)、[实机四阶段](docs/verification_art_04_farm_stages_ingame.png)、[阶段自动推进](docs/verification_art_05_farm_stage_progress.png)、[实机成熟](docs/verification_art_06_farm_ripe_ingame.png)、[解锁弹窗](docs/verification_art_07_unlock_dialog.png)。

## UI 皮肤 v1（`trae/art-batch1`）

来源：`trae/art-batch1` @ `03a3604`（资源条 / 按钮三态 / 弹窗底 / 引导卡 / 订单 / 商店 / 旧 12 格背包 + 新背包底板与单格九宫格 + `ui_skin.tres` + `ui_skin_manifest.json` + `typography.md`），图内无任何文字，所有文案由引擎 Label/Button 排版。

| 用途 | 资源 | 接入方式 |
| --- | --- | --- |
| 顶栏 / 状态栏资源条 | `ui_bar.png` 340×72 | 九宫格 96/0/40/0，内容边距 108/4/48/4；两条栏高 76 / 56，仅横向拉伸 |
| 按钮三态 | `ui_button(_hover/_pressed).png` 240×82 | 全局主题九宫格 40/30/40/30，内容边距 18/6，按下位移 10/6；标准按钮统一最小高 60，避免九宫格被压扁 |
| 小按钮 | 同三态图 | `BtnSm` 变体（22/12 九宫格），80×30～36，用于订单交付、商店买、背包卖出、去串门 |
| 弹窗底 | `ui_modal.png` 700×546 | 九宫格 104/104/104/104（解锁地块、邻居推荐两个弹窗） |
| 新手引导卡 | `ui_guide.png` 400×356 | 固定尺寸 1:1，正文自 (30,56) 起，避开顶部红绸带 |
| 订单面板 | `ui_order.png` 480×476 | 固定尺寸 1:1；标题 26 在顶部木沿，行高 89 对齐三行装饰线，左侧留出 44×44 方槽 |
| 种子商店 | `ui_shop.png` 620×443 | 固定尺寸 1:1；6 格 124×128（格心 136/309/480 × 172/338），滚动隐藏滚动条，底部木沿放状态、金币、刷新、关闭 |
| 背包 | `ui_inv_base.png` 660×525 + `ui_inv_slot.png` 101×94 | 底板 + 单格九宫格两层；起点 (110,106)、列距 119、行距 109，4 列 3 行 = 12 格，格数由 `inventory_panel.gd` 的 `COLUMNS × ROWS` 决定（旧 12 格版 `ui_inv.png` 保留未用） |

- **排版（按 `assets/art/ui/typography.md`）**：Noto Sans SC（标题/按钮 700，正文 400）；面板标题 26 `#2A241C`、副标题 17 `#6B5C49`、正文 15 `#3A2A18`（行高 1.6，Label line_spacing 5）、引导卡正文 14、按钮 16 700 `#3E2C18`（悬停/按下同色，只换底图）、小按钮 13 700、订单行标题 15 700 `#5A452E` / 副文案 14 `#6B5C49`（间距 4）、HUD 数值 20 700，字色按 typography 2.1 的背景明度判定（奶油底 `#3A2A18` 无描边 / 深底 `#FFF6E0` + 2px `#3E3020`）；资源数值千分位（`Protocol.group_digits`）。
- **字色按背景明度（typography.md 2.1，L 阈值 0.60）**：奶油底（资源条、纸面、背包底板，L≈0.94–0.96）用 `#3A2A18` 无描边；商店木质暗部等深底（L≈0.48）用奶白 `#FFF6E0` + 2px `#3E3020` 描边；任何压在草地上的文字（Toast）先铺 46% 暗衬（L≈0.37）再上奶白字。
- **背包含义变化**：101×94 的槽内放不下「名称 + 数量 + 单价 + 数量框 + 卖出」，改成**点产物格选中 → 底部工具条里选数量并卖出**，仍支持部分出售/卖光；格内只显示名称、数量、单价。
- **manifest 已按实测值更新**（商店列心 136/309/480、行心 172/338；订单方槽 y=144/233/324；背包列心 150/270/389/508），本轮已按新值复核，定位一致。
- **字体说明**：主题用 SystemFont 依次回退 `Noto Sans SC / Noto Sans CJK SC / Source Han Sans SC / 微软雅黑 / PingFang`；没装 Noto Sans SC 的机器会落到本机等价字体，字重仍按 400/700 取。
- **登录页**：沿用旧深色面板（不在本次清单内），按钮已自动套用皮肤三态。

### 皮肤接入验收（Godot 4.5.1 + Xvfb，真实服务端 0.4.6，1280×720）

| 验证项 | 结果 |
| --- | --- |
| 顶栏/状态栏：`ui_bar` 九宫格 96/0/40/0，数值 `#3A2A18` 无描边（奶油底 L≈0.95），经验条 brass 填充 | 通过 |
| 按钮三态：normal / hover / pressed 接入，标准按钮统一 60 高不再压扁 | 通过（主题引用核对 + 实跑渲染） |
| 新手引导卡：标题 26、正文 15、进度 14，红绸带不被遮挡 | 通过 |
| 订单面板：行高 89 对齐三行装饰线，44×44 方槽留空，交付按钮 80×36 | 通过 |
| 种子商店：6 格按新格心落位，木面文字奶白描边，底部工具条在木框内 | 通过 |
| 背包：底板 + 单格两层，12 格按 (110,106)/119/109 落位，点选后工具条出现数量与卖出 | 通过 |
| 弹窗底：解锁、邻居两个弹窗 104 九宫格，标题 26，按钮 60 高 | 通过 |

截图：[换皮前后对比](docs/verification_skin_00_compare.png)、[农场/顶栏/引导卡](docs/verification_skin_01_farm.png)、[订单](docs/verification_skin_02_orders.png)、[种子商店](docs/verification_skin_03_shop.png)、[背包](docs/verification_skin_04_inventory.png)、[解锁弹窗（ui_modal）](docs/verification_skin_05_unlock.png)、[邻居弹窗（ui_modal）](docs/verification_skin_06_neighbor.png)、[背包选中出售格](docs/verification_skin_07_inventory_sell.png)（布局检查：用 `/catalog` 的产物元数据补一格并选中，未真实出售）、[冒烟截图（去角色 + Toast 暗衬）](docs/verification_smoke_01_scene.png)。

> Lv.1 账号服务端只下发小麦 1 种种子，所以商店截图里其余 5 个木槽为空；格位与滚动已按 6 格以上验证。

## UI 皮肤批次 2（`trae/art-batch1` @ 027ec35）

- **@2x 对接方式（与美术文档不同，原因见下）**：Godot 4.5 的纹理导入没有 Scale 选项——实测 4.5.1 二进制的纹理导入参数只有 `process/size_limit`，`.import` 里写 `scale=0.5` / `process/scale=0.5` 均被忽略，导入后仍是 2x 像素。因此按资源类型分开处理：
  - **固定尺寸面板**（商店 620×443、订单 480×476、背包底板 660×525）改用 `TextureRect` + `@2x` 纹理：`expand_mode=IGNORE_SIZE`，默认 `SCALE` 拉伸回逻辑尺寸，高清屏下更清晰；
  - **九宫格资源**（`ui_bar` / `ui_button*` / `ui_modal` / `ui_inv_slot` / `ui_guide`）继续用 1x：九宫格按图片像素切边距，2x 图不做导入缩放会破坏 104/40 等边距；
  - 18 张 @2x 全部入库（含未使用的新控件），后续 Godot 若恢复导入缩放可直接切换。
- **新控件使用情况**：
  - `ui_close.png`：已用于解锁地块、邻居推荐两个弹窗右上角，72×72、内缩 24，替换原来的「取消 / 关闭」文字按钮；
  - `ui_tab.png` / `ui_tab_off.png`（220×96，切 60/30/60/20）、`ui_checkbox_off/on.png`（44×44）、`ui_slider_track.png`（300×48，切 34/0/34/0）+ `ui_slider_knob.png`（44×44）：已入库**暂未使用**——当前没有页签、勾选、滑条场景，等设置页/页签页落地再接。
- **谷仓（纯装饰，无玩法）**：`assets/art/buildings/` 6 张已入库，Lv1 420×379。已放进农场场景（`FarmGrid/Barn`）：
  - 位置按农田包围盒（`content_rect()`）右上角外侧计算，3×2 占地、`bottom_center` 锚点、`z_index=-1` 位于地块后方；
  - 贴图不可点击（Sprite2D 不接收输入），不影响地块选中与解锁；
  - 升级态接口：`FarmGrid.set_barn_level(level)` 支持 1/2/3 切换贴图，**数据暂未接**，当前固定 Lv1；
  - 位置常量在 `farm_grid.gd` 的 `_place_barn()`，策划定稿后只改锚点即可。
- **角色**：仍按阶段 1 从客户端分支移除；`art_spec.md` 里的角色文件只在美术分支保留，客户端不打包。

### 订单 TTL / 邻居 / 谷仓验收（服务端 0.4.7，1280×720）

| 项 | 结果 |
| --- | --- |
| 订单倒计时（真实接口） | 通过：标题独立一行，底部显示「可交 0 · 筹备 3 · 已过期 0 · 已交付 2」，每行「奖励 19 金币 · 剩 12 小时 56 分」 |
| 3 小时预警样式 | 通过：构造 2 小时/90 秒剩余，文字变红并追加「（即将过期）」——截图 `docs/verification_orders_ttl.png` |
| 过期归组 | 通过：倒计时归零自动刷新，落入「已过期」分组并置灰 |
| 邻居按服务端顺序 | 通过：客户端无排序逻辑，直接按 `/players` 返回顺序渲染 |
| 邻居 20 人滚动 | 通过：`可滚动 = max_value > 可视高度`，滚到底可见第 20 人（`smoke_06b_neighbors_bottom.png`） |
| 谷仓摆放 | 通过：缩放 0.6（约 252×227），紧贴农田包围盒右侧外侧、整只可见、不压任何地块；Sprite2D 不接输入，点击其覆盖范围内地块仍能正常弹解锁（实测 `in_barn=true` 时弹窗正常） |

### 播种 / 谷仓 / 列表修复（测试回归三项）

| 项 | 结果 |
| --- | --- |
| 只能种小麦（P1） | 已修：`DEFAULT_CROP_ID` 删除。点「播种」先弹种子选择（服务端当前等级可买 ∩ 背包库存 > 0，显示作物名 + 数量，默认第一个），按选中的 `cropId` 发请求；按钮文案去掉「（小麦）」 |
| `grow_horizontal = 3` | 已修：ToastBox 左右锚点对称，改为 `2`（BOTH），不再刷 `Index (int)p_direction = 3 is out of bounds` |
| 邻居末行被「换一批」压住 | 已修：列表末尾补 10px 空白、列表与按钮间距加到 12，20 条可滚到最后一位并点击；滚动条改为木色可见 |
| 订单倒计时（C-4） | 已覆盖：`c6f4f0b` 起行内倒计时 / 3 小时预警 / 过期归组均在，本轮又补了服务端阈值优先与「已过期」本地记忆 |

### staging 短 TTL + 整点补单实测（120s TTL / 整点刷新 / 60s 预警阈值，`:8082`，0.5.2）

首次观测（390 秒窗口）没跨整点，所以没看到补单；按「整点前建号」复验，流程完整通过：

| 时刻（CST） | 接口返回 | 客户端界面 |
| --- | --- | --- |
| 08:55:10.000 建号 | 3 单：`5914` 无期限（`expires_at=0`）+ `95b7`/`8e42` TTL=120s（`expires_at=created_at+120000`） | 筹备中（3），「剩 1 分 54 秒」 |
| 08:56:10.122 | 剩 59s，`expiring_soon=true`（60s 阈值） | 变红「剩 50 秒（即将过期）」 |
| 08:57:10.142 | 120s 到期，2 单从 `/orders` 消失，仅剩 `5914` | 筹备中（1）+ 已过期（2），整行置灰 |
| 08:57:15 ～ 08:59:58 | 空槽持续，无补单 | 状态栏「筹备 1 · 已过期 2」 |
| 09:00:00.191 | **跨整点一次补满**：新单 `1fe3`/`23b7`，`created_at=09:00:00.233`，`expires_at=+120s`，`remaining=120` | 面板 30s 轮询自动刷新为筹备中（3），已过期（2）保留 |
| 09:00:02 ～ 09:01:56 | 反复查询始终是同一对订单 ID，无重复补单 | 09:01:20 自动刷新为「剩 58 秒（即将过期）」 |
| 09:02:06 | 新单 120s 到期消失，仅剩无期限单；**09:02 不是整点，不补单** | — |

佐证：`POST /orders/refresh` 为 404（订单没有手动刷新接口，属预期）；`POST /players/refresh` 为 200（仅邻里换一批）。客户端依赖面板内每 30 秒轮询 `/orders`，无需手动点刷新。

截图：`docs/verification_refill_01_initial.png` ～ `06_after_second_poll.png`。

## 未包含（后续）

- 解锁第 7 块的完整成功链路：等服务端提供种子补给/经验曲线调整或测试账号等级后复测。
- 服务端 `docs/api.md` 升级到 0.4.x 后的逐字段对齐（作物/等级/`plot_unlocks`/错误码表）。
- `props`/`ui` 图标接入（批次 1 已交付，尚未接入场景）；页签/勾选/滑条控件（批次 2 已入库，暂无对应界面）；谷仓等建筑放置进农场。
- 邻居偷菜流水展示。
- 音频与存档；Android 适配与出包、热更。

---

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
