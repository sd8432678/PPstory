# PPstory

农场游戏客户端工程（Godot 4.5.1 / 2D 等距 / PC Windows 优先）。

当前阶段：**阶段 1（协议 v1）+ 农田解锁**——游客登录 → 农场快照（24 格：6 格解锁 / 18 格锁定）→ 锁定地块解锁购买 → 播种 → 成熟 → 收获 → 订单交付 → 邻居农场偷菜。
所有美术与 UI 仍为占位资源，标注 `PLACEHOLDER`。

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
3. **本地联调**（无需真实服务端）：
   ```bash
   python3 tools/mock_server.py 8099
   PPSTORY_API_BASE_URL=http://127.0.0.1:8099 godot --path .
   ```
   mock 规则：账号 `acc_p1`（Lv.1 / 200 金币，前 6 格已解锁），邻居 `acc_p2`（带成熟作物）；登录用游客登录，设备号自动生成并存在 `user://device_id`。

## 服务端地址配置

优先级从低到高：

1. `project.godot` → `[ppstory] network/api_base_url`（默认 `http://127.0.0.1:8080`；服务端联调环境见 `docs/api.md` 的 Base URL）；
2. 环境变量 `PPSTORY_API_BASE_URL`；
3. 登录页「服务端地址」输入框（运行时修改）。

超时：`[ppstory] network/request_timeout`（默认 10 秒）。

## 阶段 1 操作说明

1. 登录页填服务端地址（昵称可空）→「游客登录」→ 进入农场；
2. 农场固定 **4 列 × 6 行 = 24 格**（144×84 等距）：开局 6 格解锁、18 格灰色带锁；
3. 点击锁定地块 → 弹出解锁条件（地块号 / 需要等级 / 花费金币 / 当前等级与金币）→「确认购买」；
   - 等级或金币不足时按钮置灰并提示原因；
   - 购买成功自动刷新农场与金币（当前为前端预判 + 服务端二次校验）；
4. 点击已解锁空地 →「播种（小麦）」；成熟后 →「收获」，提示获得作物；
5. 顶栏「订单」→ 查看需求与奖励，`can_complete` 为真才可「交付」；
6. 顶栏「邻居农场」→ 输入邻居账号 ID（如 `acc_p2`）→ 选中成熟地块 →「偷菜」→「返回我的农场」。

## 协议状态

已按服务端 `docs/api.md`（v1）接入：
- Base URL + `/api/v1` 前缀；信封 `{code,msg,data,server_time}`；`code=0` 成功；
- 鉴权 `Authorization: Bearer <token>`；写请求自动带 `Idempotency-Key`；
- 地块按 `index`（0–23），`index` ↔ `(x,y)` 按 4 列换算；`state` 取 `empty/growing/ripe`；
- 玩家字段 `nickname/level/coins/exp/plot_count`；订单 `requirements/reward_coins/can_complete`；
- 错误码按文档映射为中文提示（1001–1007、1500），1002 自动回登录页。

**未在 v1 文档中的部分（ASSUMED，待服务端确认）**：

| 约定 | 位置 |
| --- | --- |
| 地块字段 `unlocked`（锁定/解锁） | `scripts/net/protocol.gd` `plot()` |
| 锁定地块附带 `unlock_level` / `unlock_coins` | 同上 |
| `POST /api/v1/farm/plots/{index}/unlock`，返回 `{player, farm}` | `scripts/net/api_client.gd` `unlock_plot()` |

客户端分层：`Net`（HTTP/token/幂等/错误码）→ `Protocol`（字段归一化）→ 场景/UI。**URL 只出现在 `api_client.gd`**，UI 不拼接任何接口路径；服务端定稿后只需改这两个文件。

## 目录结构

```
PPstory/
├─ project.godot              # 主场景、窗口、ppstory 网络配置、Net 自动加载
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
│     ├─ farm.tscn            # 农场：网格 + 顶栏 + 操作栏 + 解锁/订单/邻居面板
│     └─ farm_grid.tscn       # 网格：Soil(TileMapLayer) + Locked + Crops + Highlight
├─ scripts/
│  ├─ net/api_client.gd       # HTTP 层（Net 自动加载）：端点、token、幂等键、错误码
│  ├─ net/protocol.gd         # 协议适配层：v1 字段归一化 + 解锁假设字段
│  ├─ login/login_screen.gd   # 游客登录流程
│  ├─ farm/farm_scene.gd      # 农场流程：快照/解锁/播种/收获/订单/偷菜
│  ├─ farm/farm_grid.gd       # 等距网格渲染（含锁定态）、选中、取景包围盒
│  └─ ui/orders_panel.gd      # 订单列表与交付
├─ ui/
│  ├─ orders_panel.tscn
│  └─ theme/ppstory_ui_theme.tres
├─ tools/mock_server.py       # 本地 mock 服务端（v1，非正式后端）
└─ docs/verification_*.png    # 实跑验证截图（Godot 忽略该目录）
```

## 美术规格与占位资源

- 等距 2D：格子 **144×84**，半格 **72×42**，TileSet `tile_shape = isometric`；24 格固定网格。
- 锁定地块使用独立占位贴图（灰底 + 锁图标），与解锁地块形态一致，仅外观区分。
- 占位识别：目录名、`_PLACEHOLDER` 文件名、洋红小三角、HUD/登录页文案、`PLACEHOLDER.txt`。
- 替换正式美术：保持同名同尺寸（或同步改 TileSet `tile_size`），去掉 `_PLACEHOLDER` 后缀与洋红角标。

## 验证记录

Godot 4.5.1（Linux + Xvfb 软件渲染）+ `tools/mock_server.py` 端到端实跑，**22 项断言全部通过**：

| 验证项 | 结果 |
| --- | --- |
| 游客登录（设备号）进入农场 | 通过 |
| 24 格中 6 格解锁 / 18 格锁定带锁标记 | 通过 |
| 点击锁定地块弹出条件（地块 #7 / Lv.1 / 50 金币） | 通过 |
| 购买成功：金币 200 → 150，该地块解锁，锁定数 18 → 17 | 通过 |
| 等级不足（Lv.2 地块）时确认按钮置灰并提示 | 通过 |
| 锁定地块不能播种；解锁后可播种 | 通过 |
| 成熟刷新后收获，提示获得小麦 | 通过 |
| 订单列表加载与交付（`can_complete` 驱动） | 通过 |
| 邻居农场（金币显示 —）、偷菜成功 | 通过 |

截图：[登录](docs/verification_01_login.png)、[6 解锁 + 18 锁定](docs/verification_02_farm_locked.png)、[解锁弹窗](docs/verification_03_unlock_dialog.png)、[成熟收获](docs/verification_04_farm_ripe.png)、[订单](docs/verification_05_orders.png)、[偷菜](docs/verification_06_neighbor_steal.png)。

> 验证基于 mock 服务端；真实服务端联调、解锁接口定稿、断线重连与 Windows 出包尚未实测。

## 未包含（后续）

- 解锁接口定稿后的字段/返回结构对齐（当前 ASSUMED）。
- 断线重连、请求重试、WebSocket 推送（`farm.updated` / `account.updated` 等）。
- 完整作物/仓库/成长时间表、等级经验成长。
- 正式 UI 与美术资源、音频、存档。
- Android 适配与出包、热更。
