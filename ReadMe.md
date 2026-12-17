# PPstory

农场游戏客户端工程（Godot 4.x 骨架）。

当前阶段：**最小可运行工程骨架**。主场景只有一个占位农场地块网格，没有任何玩法逻辑，所有美术与 UI 均为占位资源。

## 环境要求

| 项目 | 说明 |
| --- | --- |
| 引擎 | Godot **4.5.1 stable**（`project.godot` 中 `config/features` 为 `4.5`，建议 ≥ 4.5） |
| 脚本 | GDScript |
| 目标平台 | PC Windows（x86_64）优先，后续扩 Android |
| 画面 | 2D，视口 1280×720，拉伸模式 `canvas_items` / `expand` |
| 渲染后端 | `gl_compatibility`（2D 项目，兼容性优先，便于后续覆盖低端机与 Android） |

## 启动方式

1. **编辑器**：打开 Godot 4.5.1 → 导入 → 选择本目录下的 `project.godot` → 按 F5（或右上角 ▶）运行主场景。
2. **命令行**（在工程根目录执行）：
   ```bash
   godot --path .            # 运行主场景 scenes/main.tscn
   godot --editor --path .   # 直接打开编辑器
   ```
3. **导出 Windows 包**：需先在编辑器里安装 4.5.1 的导出模板（编辑器 → 管理导出模板 → 下载并安装），
   然后执行 `godot --headless --path . --export-release "Windows Desktop" build/windows/PPstory.exe`，
   或在编辑器中「项目 → 导出」使用已配置好的 `Windows Desktop` 预设。
   > 当前环境未安装导出模板，因此**出包流程尚未实测**，只验证了预设可被引擎正常读取。

首次打开时会自动导入资源（SVG 转纹理）并生成 `.godot/` 缓存目录，该目录已在 `.gitignore` 中忽略，不要提交。
如果不想先开编辑器、直接用命令行运行，请先执行一次导入，否则贴图与 `class_name` 缓存缺失会导致场景解析失败：

```bash
godot --headless --path . --import
```

## 目录结构

```
PPstory/
├─ project.godot              # 工程配置：主场景、窗口、渲染后端、占位资源说明
├─ export_presets.cfg         # Windows Desktop 导出预设（出包路径 build/windows/）
├─ icon.svg                   # 占位工程图标（PLACEHOLDER）
├─ assets/                    # 美术与音频等资源（按类别分目录）
│  └─ art/
│     └─ placeholder/         # 占位美术，全部标注 PLACEHOLDER
│        ├─ PLACEHOLDER.txt   # 占位资源说明与正式资源替换约定
│        ├─ soil_tile_PLACEHOLDER.svg    # 占位泥土地块 96×96
│        └─ plot_frame_PLACEHOLDER.svg   # 占位地块边框 96×96
├─ docs/
│  └─ verification_main_scene.png       # 本次运行验证截图（占位画面，非最终效果）
├─ scenes/                    # 游戏场景（.tscn）
│  ├─ main.tscn               # 主场景：FarmGrid + Camera2D + HUD
│  └─ farm/
│     ├─ farm_grid.tscn       # 农场网格容器
│     └─ plot_tile.tscn       # 单个地块（泥土底 + 边框 + 编号）
├─ scripts/                   # 游戏逻辑脚本
│  ├─ main.gd                 # 主场景装配：相机取景，为 HUD 顶部留空
│  └─ farm/
│     ├─ farm_grid.gd         # 按行列实例化地块（FarmGrid，含 columns/rows/tile_size/spacing 导出参数）
│     └─ plot_tile.gd         # 地块编号显示（PlotTile）
└─ ui/                        # UI 场景与主题
   ├─ hud.tscn                # 占位 HUD：标题 + 占位资源提示 + 分辨率提示
   └─ theme/
      └─ ppstory_ui_theme.tres  # UI 主题，使用 SystemFont 以支持中文显示
```

约定：场景放 `scenes/`，脚本放 `scripts/` 且与场景目录结构保持一致，UI 单独放 `ui/`，
美术资源放 `assets/art/<类别>/`。正式资源接入前先与美术确认命名规范，再统一调整，避免返工。

## 占位资源说明

- 目录名、文件名（`_PLACEHOLDER` 后缀）、贴图右上角的洋红角标、HUD 文案均已标注为占位。
- 占位贴图为 **SVG 源文件**，由引擎导入为 96×96 纹理，与地块尺寸一致；替换正式美术时：
  保持同名同尺寸（或同步修改 `FarmGrid.tile_size`），去掉 `_PLACEHOLDER` 后缀并删除洋红角标。
- 占位 UI 使用引擎默认主题样式，只保证信息可读，不代表最终视觉。

## 已完成范围（本次）

- 工程配置、目录结构、主场景与启动链路。
- 占位地块网格：默认 6 列 × 4 行，编号 A1–F4，仅静态展示。
- 占位 HUD：标题、占位资源提示、窗口分辨率提示。

## 验证记录

使用 Godot 4.5.1 stable（Linux 版，Xvfb 软件渲染）实测：

| 验证项 | 结果 |
| --- | --- |
| `godot --headless --path . --import` 资源导入 | 通过，无报错 |
| `godot --headless --path . --quit-after 20` 启动主场景 | 通过，无脚本/场景错误 |
| 实际渲染一帧并截图 | 通过：24 个地块（A1–F4）正确生成、网格完整可见、HUD 中文正常显示 |
| 运行时节点检查 | `TILE_COUNT=24`，网格内容尺寸 `636×420`，首尾地块编号 `A1` / `F4` |
| Windows 导出预设读取 | 通过（预设 "Windows Desktop" 能被识别）；导出模板未安装，出包未实测 |

运行时渲染截图见 [docs/verification_main_scene.png](docs/verification_main_scene.png)（Xvfb + llvmpipe 软件渲染，非最终画面）。

## 未包含（后续）

- 玩法逻辑（种植、浇水、生长、收获）、交互与输入映射。
- 与服务端的协议、数据契约、断线重连。
- 正式 UI / 美术资源接入、音频、存档。
- Android 平台适配与出包、热更方案。
