# 客户端 UI 冒烟回归

> **引擎版本固定**：本脚本固定使用 **Godot 4.5.1-stable**（`4.5.1.stable.official.f62fdbde1`），与工程一致。
> 平台/CI 侧不要自行升级 Godot（含 4.5.2、4.6+）；升级需单独评估并跑完回归，先改 `GODOT_VERSION` 再全量复验。

测试同学按本文件跑即可，不需要再问客户端。入口只有一条命令：

```bash
tools/ui_smoke.sh
```

退出码 `0` = 全部通过，`1` = 有 FAIL 项，`2` = 环境/脚本本身起不来。

## 1. 依赖清单

| 依赖 | 版本 / 来源 | 说明 |
| --- | --- | --- |
| OS | Ubuntu 22.04+ / Debian 12，x86_64 | 其他发行版需自行装同名包 |
| Godot | 4.5.1-stable | 脚本缺省自动下载（见下方 URL）；也可用 `PPSTORY_GODOT_BIN` 指定已有二进制 |
| Godot 下载源 | `https://github.com/godotengine/godot/releases/download/4.5.1-stable/Godot_v4.5.1-stable_linux.x86_64.zip` | 缓存到 `~/.cache/ppstory-godot/`（`PPSTORY_GODOT_CACHE` 可改），**不入仓库** |
| Xvfb | `xvfb`（含 `xvfb-run`） | 无桌面环境时由脚本自动起 1280×720×24 虚拟屏 |
| curl / unzip | 发行版自带即可 | 下载、解压 Godot |
| Mesa 软件渲染 | `libgl1-mesa-dri`、`libglx-mesa0` | 无 GPU 的 CI 上需要，否则窗口起不来 |
| 中文字体 | `fonts-noto-cjk`（Noto Sans SC） | 缺字体会整屏豆腐块，冒烟截图无法验收 |
| bash | ≥ 4 | 脚本用了 `PIPESTATUS` |

一键安装（Debian/Ubuntu）：

```bash
sudo apt-get update
sudo apt-get install -y curl unzip xvfb libgl1-mesa-dri libglx-mesa0 fonts-noto-cjk
```

## 2. 指向真实服务端

默认连线上服务端 `http://150.158.110.58:8080`，可用环境变量覆盖：

```bash
PPSTORY_API_BASE_URL=http://<host>:8080 tools/ui_smoke.sh
```

注意：

- 冒烟走**游客登录**，每次运行会新建账号，不污染已有存档。
- 客户端用 Godot `HTTPClient` 直连，**不读 `HTTP_PROXY`/`HTTPS_PROXY`**。如果沙箱只能经由 HTTP 代理出网，需要先在本地转一条隧道再指过去，例如：
  ```bash
  # 本地 18100 → 代理 CONNECT → 目标 :8080，然后
  PPSTORY_API_BASE_URL=http://127.0.0.1:18100 tools/ui_smoke.sh
  ```
- 服务端不可达时，报告里第一条就是 `FAIL 登录`，退出码 1。

## 3. 它做了什么

1. 缺 Godot 就下载 4.5.1 到缓存目录；
2. `--headless --import` 生成 `.godot` 资源缓存（资源更新后必须，否则脚本类会解析失败）；
3. 没有 `DISPLAY` 时用 `xvfb-run` 起 1280×720 虚拟屏；
4. 以 `-s res://tools/ui_smoke.gd` 跑冒烟脚本：游客登录 → 农场 → 订单 → 商店 → 背包 → 解锁弹窗 → 邻居弹窗 → Toast；
5. 逐项打印 `PASS/FAIL`，有失败则退出码非 0。

## 4. 输出

都在 `tools/out/`（已 gitignore）：

| 文件 | 内容 |
| --- | --- |
| `report.txt` | 逐项 `PASS/FAIL` + `SUMMARY pass=N fail=M` |
| `smoke_01_farm.png` … `smoke_07_toast.png` | 1280×720 实跑截图：农场、订单、商店、背包、解锁弹窗、邻居弹窗、Toast |
| `run.log` | Godot 完整 stdout/stderr（含引擎报错） |
| `import.log` | 资源导入日志 |

常用环境变量：

| 变量 | 默认 | 用途 |
| --- | --- | --- |
| `PPSTORY_API_BASE_URL` | 线上地址 | 指定服务端 |
| `PPSTORY_GODOT_BIN` | 缓存路径 | 用已有的 Godot 二进制 |
| `PPSTORY_GODOT_CACHE` | `~/.cache/ppstory-godot` | Godot 下载缓存目录 |
| `PPSTORY_SMOKE_OUT` | `tools/out` | 输出目录 |
| `PPSTORY_SMOKE_SHOTS` | `1` | 设 `0` 只跑断言不截图 |
| `PPSTORY_GODOT_BIN` | 缓存里的 4.5.1 | **必须指向 4.5.1-stable**，版本不符会在报告首行提示引擎版本 |
| `PPSTORY_SMOKE_TIMEOUT` | `300` | 整轮超时（秒） |
| `PPSTORY_XVFB_DISPLAY` | `99` | 仅供调试，脚本实际用 `xvfb-run -a` 自动挑号 |

## 5. 阶段 2 部落面板冒烟

阶段 2 的 5 个部落页签单独一条入口，复用本文同一套 Godot/Xvfb/截图约定：

```bash
PPSTORY_API_BASE_URL=http://<staging>:8082 tools/ui_smoke_stage2.sh
```

它做两段：

1. **真实服务端（未加入态）**：新游客账号登录 → 农场 → 点「部落」→ 大厅显示「尚未加入部落」，互助/成员/仓库/订单四个页签均为未加入空态，入口无红点；
2. **Mock 已加入态**：`Stage2.set_mock_scenario("joined")` → 大厅 Lv.3/TP 1,450/5 人/权益、成员列表、互助次数徽章与倒计时、订单需求/状态/3 人门槛、仓库 35/200 格与禁存说明；再验证 C1 红点「有可交付订单显示、打开面板清除」。

输出在 `tools/out-stage2/`：`report.txt` + `s2_01…s2_14_*.png`（1280×720）。默认服务端是 staging `:8082`，退出码约定与阶段 1 一致（0 通过 / 1 有 FAIL / 2 环境起不来）。

## 6. 已知限制

- 冒烟只覆盖「能打开、有数据、能关闭」这一层；数值正确性、出售扣减等仍以功能用例为准。
- 背包当前 12 格（4×3），格数常量在 `scripts/ui/inventory_panel.gd`，改格数要同步 `smoke_04` 的断言。
- 截图依赖软件渲染，CI 上首帧较慢；超时默认 300s，机器慢可调 `PPSTORY_SMOKE_TIMEOUT`。
