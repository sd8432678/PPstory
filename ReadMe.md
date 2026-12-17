# PPstory

农场游戏客户端工程（Godot 4.5.1 / 2D 等距 / PC Windows 优先）。

当前阶段：**阶段 1 客户端闭环** —— 登录 → 查询农场 → 播种 → 生长 → 收获，附带订单查询/提交与邻居农场偷菜入口。
场景内所有美术与 UI 仍为占位资源，标注 `PLACEHOLDER`。

## 环境要求

| 项目 | 说明 |
| --- | --- |
| 引擎 | **Godot 4.5.1 stable**（`config/features` 为 `4.5`，团队统一版本，不再混用） |
| 脚本 | GDScript |
| 目标平台 | PC Windows（x86_64）优先，后续扩 Android |
| 画面 | 2D 等距，视口 1280×720，拉伸 `canvas_items` / `expand`，渲染后端 `gl_compatibility` |

## 启动方式

1. **编辑器**：Godot 4.5.1 → 导入 → 选择本目录 `project.godot` → F5。
2. **命令行**（工程根目录）：
   ```bash
   godot --path .                    # 启动主场景（登录页）
   godot --headless --path . --import  # 新克隆未开过编辑器时，先导入一次资源
   ```
3. **本地联调（无需真实服务端）**：
   ```bash
   python3 tools/mock_server.py 8099         # 启动 mock 服务端
   PPSTORY_API_BASE_URL=http://127.0.0.1:8099 godot --path .
   ```
   mock 账号 `farmer / 123456`；`p2` 为自带成熟作物的邻居，用于验证偷菜。

## 服务端地址配置

三处可配，优先级从低到高：

1. `project.godot` → `[ppstory] network/api_base_url`（默认 `http://127.0.0.1:8080`）；
2. 环境变量 `PPSTORY_API_BASE_URL`（CI / 联调时覆盖）；
3. 登录页的「服务端地址」输入框（运行时直接改，保存在 `Net.base_url`）。

请求超时同样可配：`[ppstory] network/request_timeout`（默认 10 秒）。

## 阶段 1 操作说明

1. 登录页填地址/账号/密码 → 登录，成功后进入农场；
2. 农场为 **4 列 × 6 行 = 24 格等距地块**（格子 144×84，半格 72×42），点击地块选中（菱形描边）；
3. 选中空地 → 「播种（小麦）」；作物到成熟阶段 → 「收获」，金币与经验在顶栏与提示中反馈；
4. 顶栏「刷新农场」重新拉取农场数据；
5. 顶栏「订单」→ 查询订单列表 → 「提交」；
6. 顶栏「邻居农场」→ 输入邻居玩家 ID → 加载对方农场 → 选中成熟地块 → 「偷菜」→「返回我的农场」。

## 协议状态（重要）

服务端的接口文档目前**尚未同步到客户端**，`scripts/net/api_client.gd` 中的端点与字段是**按阶段 1 假设契约**实现的，所有映射都集中在该文件，与服务端对齐后只改这一个文件，场景与 UI 不需要改动。

| 端点 | 请求 | 响应 data |
| --- | --- | --- |
| `POST /api/auth/login` | `{username, password}` | `{token, player:{id,name,gold}}` |
| `GET /api/farm[?player_id=]` | 头 `Authorization: Bearer <token>` | `{player, width, height, plots[]}` |
| `POST /api/farm/plant` | `{x, y, crop_id}` | `{farm}` |
| `POST /api/farm/harvest` | `{x, y}` | `{farm, reward:{gold,exp}}` |
| `GET /api/orders` | — | `{orders:[{id,crop_id,crop_name,amount,reward_gold,status}]}` |
| `POST /api/orders/{id}/submit` | — | `{order, reward}` |
| `POST /api/farm/steal` | `{player_id, x, y}` | `{farm, reward}` |

- 统一信封：`{code: 0, message, data}`，`code == 0` 为成功；HTTP 4xx/5xx 或 `code != 0` 均按失败处理并展示 `message`；
- 地块字段：`{x, y, state: empty|occupied, crop_id, crop_name, stage: seed|growing|mature, remaining_seconds}`；
- 401 时客户端清空 token 并跳回登录页；
- **待服务端确认**：字段命名、错误码表、稻作成长时间、订单与偷菜的并发/幂等规则。

## 目录结构

```
PPstory/
├─ project.godot              # 主场景、窗口、渲染、ppstory 网络配置、Net 自动加载
├─ export_presets.cfg         # Windows Desktop 导出预设（build/windows/PPstory.exe）
├─ icon.svg                   # 占位工程图标
├─ assets/
│  ├─ art/placeholder/        # 占位美术（全部标注 PLACEHOLDER，含 PLACEHOLDER.txt 说明）
│  │  ├─ soil_iso_PLACEHOLDER.svg         # 等距地块 144×84
│  │  ├─ plot_highlight_PLACEHOLDER.svg   # 选中描边 144×84
│  │  ├─ crop_seedling_PLACEHOLDER.svg    # 幼苗 48×56
│  │  └─ crop_mature_PLACEHOLDER.svg      # 成熟作物 56×64
│  └─ tiles/farm_tileset_PLACEHOLDER.tres # TileSet：isometric，tile_size 144×84
├─ scenes/
│  ├─ login/login.tscn        # 登录页
│  └─ farm/
│     ├─ farm.tscn            # 农场场景：网格 + 顶栏 + 操作栏 + 订单/邻居面板
│     └─ farm_grid.tscn       # 网格：TileMapLayer(Soil) + Crops + Highlight
├─ scripts/
│  ├─ net/api_client.gd       # HTTP 协议层（Net 自动加载，端点/字段集中于此）
│  ├─ login/login_screen.gd   # 登录流程
│  ├─ farm/farm_scene.gd      # 农场流程：查询/播种/收获/订单/偷菜
│  ├─ farm/farm_grid.gd       # 等距网格渲染、选中、内容包围盒
│  └─ ui/orders_panel.gd      # 订单列表与提交
├─ ui/
│  ├─ orders_panel.tscn       # 订单面板
│  └─ theme/ppstory_ui_theme.tres  # UI 主题（SystemFont 中文 + 按钮/面板/输入框样式）
├─ tools/mock_server.py       # 仅用于客户端自测的 mock 服务端（非正式后端）
└─ docs/verification_*.png    # 实跑验证截图（Godot 已忽略该目录）
```

约定：场景 `scenes/`、脚本 `scripts/`（与场景同构）、UI `ui/`、美术 `assets/art/<类别>/`、TileSet 在 `assets/tiles/`。

## 美术规格与占位资源

- 等距 2D：格子 **144×84**，半格 **72×42**，TileSet `tile_shape = isometric`；旧的 96×96 方格方案已删除，不再保留。
- 地块锚点为菱形中心，作物以地块中心为锚点向上偏移 6px 绘制。
- 占位识别：目录名、`_PLACEHOLDER` 文件名、贴图上的洋红小三角、HUD/登录页文案与 `PLACEHOLDER.txt`。
- 替换正式美术时：保持同名同尺寸（或同步调整 TileSet 的 `tile_size` 与 tile 偏移），去掉 `_PLACEHOLDER` 后缀并删除洋红角标。
- 占位 UI 只保证可读可点击，不代表最终视觉；UI 主题与美术定稿后需重做。

## 验证记录

Godot 4.5.1 stable（Linux + Xvfb 软件渲染）+ `tools/mock_server.py` 端到端实跑，18 项断言全部通过：

| 验证项 | 结果 |
| --- | --- |
| 登录页加载、登录成功跳转农场 | 通过 |
| 初始农田 4 列 × 6 行、地块数据 24 个 | 通过 |
| TileSet 形状 isometric、tile_size 144×84 | 通过 |
| 相机取景与 HUD 不重叠（内容屏幕区 96~544px，顶栏底 75、操作栏顶 560） | 通过 |
| 选中地块 → 播种 → 服务端返回生长状态 | 通过 |
| 等待成熟 → 刷新 → 收获 → 金币/经验增加 | 通过 |
| 订单列表查询与提交 | 通过 |
| 邻居农场加载、偷菜、返回我的农场 | 通过 |
| 网络/业务错误提示（失败路径） | 通过 `_error` 统一处理，未做逐项断网测试 |

截图：[登录页](docs/verification_01_login.png)、[成熟与选中](docs/verification_02_farm_mature.png)、[订单](docs/verification_03_orders.png)、[偷菜](docs/verification_04_neighbor_steal.png)。

> 说明：验证使用的是 mock 服务端。真实服务端联调、异常网络（断线/超时/重连）与 Windows 出包尚未实测。

## 未包含（后续）

- 真实服务端联调与协议对齐后的字段修订（当前为假设契约）。
- 断线重连、请求重试、离线缓存。
- 完整作物系统（多作物、成长时间表、等级/背包）、正式订单与偷菜规则。
- 正式 UI / 美术资源接入、音频、存档。
- Android 适配与出包、热更方案。
