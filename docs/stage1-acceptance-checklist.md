# 阶段 1 完整验收清单（服务端 0.4.6 · 客户端 af75c6c）

> 结论口径：**API 层 7/7 通过；客户端 UI 8/8 项已实跑（官方冒烟 12/12、补充断言 27/27）；长周期仅 D1；订单 24h 过期与多实例并发仍等外部环境。**
> UI 层另有 4 条客户端缺陷（1 条功能性待需求确认、2 条体验/布局、1 条日志报错），其中“只能播种小麦”直接影响“6 种作物”系统在客户端的可用性。

## 0. 环境与阻塞

- 服务端：`http://150.158.110.58:8080`，`/healthz` = **0.4.6**。
- 客户端：`PPstory` 仓库分支 `trae/agent-ff5bcaf7bc3c985e`，本轮实测提交 **`af75c6c`**（2026-12-18 08:11，弹窗改 Panel / 冒烟脚本落库）。
  - 运行方式：客户端自带 `tools/ui_smoke.sh`（Godot 4.5.1 + 已有 `DISPLAY=:99`，无需 Xvfb 新装）。
  - 沙箱限制：Godot `HTTPClient` 不读 `HTTP_PROXY`，直连 `150.158.110.58:8080` 被沙箱阻断；已在本地建 TCP CONNECT 隧道 `127.0.0.1:19081 -> 150.158.110.58:8080`（经 `127.0.0.1:18080` 代理），客户端指向隧道地址。
  - 证据：`tests/ui/reports/ui-20261218/smoke/run.log`、`tests/ui/reports/ui-20261218/extra/run.log`。
- 长周期：D1 已完成并记录；D2/D3 需真实 24h 间隔。
  - 工具：`tests/api/long_cycle_d1_d3.py`（`--loop` 每 24h 记一次，共 3 天）
  - 证据：`tests/api/reports/long-cycle-d1-d3.jsonl`
- 策划 D1–D3 定稿区间已提供：D1 → Lv3 / 8 块地 / 可完成订单 ≥1；D3 → Lv5 / 10 块地；日均订单 4–8 单、订单收入占比约 18%。D2/D3 到点后按此判定。

## 1. 七个系统逐项验收

| # | 系统 | API 验证方式 | API 结论 | 客户端 UI 验证方式（af75c6c 实跑） | UI 结论 | 证据 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 地块种植 | D1 种/收 32 次，含 6 块并发收；重复收 1005；无 500/1500 | ✅ 通过 | 真实按钮播种 → 等 `ripe_at` 成熟（120s）→ 收获入仓（小麦 4 个，含上次余量） | ✅ 通过 | `extra/x05_planted.png`、`extra/report.txt` |
| 2 | 6 种作物 | 目录 6 种、解锁等级/生长/售价/经验齐全；小麦/胡萝卜真实种植收获 | ✅ 配置通过；4 种长周期作物未实种 | 背包已有胡萝卜种子 ×10，但播种按钮固定“播种（小麦）”，无作物选择入口；Lv1 商店只上架小麦种子 | ❌ **客户端缺口 C-1** | `extra/x06_inventory_selected.png`、`smoke/smoke_03_shop.png` |
| 3 | 仓库出售 | 部分扣减、卖光、再卖 1006；卖种子 1001；卖 10 小麦账实一致 | ✅ 通过 | 背包点产物格（真实鼠标事件）→ 数量 2 → 卖出：`小麦 4→2`、金币 `306→312`、文案“出售成功：小麦 ×2，+6 金币” | ✅ 部分出售通过；1006 提示在 UI 不可达（数量框上限=库存） | `extra/x06_inventory_selected.png`、`extra/x07_inventory_sold.png` |
| 4 | 订单板 | 三分组、交付 12 单、重复 1005、两并发同单 [0,1005] | ✅ 通过 | 订单面板显示“可交 0 · 筹备 3 · 结束 2”，7 行，需求/奖励/“材料不足”正确 | ✅ 分组展示通过；交付按钮/置灰本轮无可交订单，**未验** | `extra/x04_orders.png` |
| 5 | 等级解锁 | D1 Lv3/exp513，index6/7 解锁后 8 块地；并发解锁 1005/0、只扣一次 | ✅ 通过 | 点第 7 块：`地块 #7 · 需要等级 Lv.3 · 花费 300 金币`、`当前 Lv.1 · 金币 276（等级不足，金币不足）`，确认按钮 `disabled=true`，右上 X 可关闭 | ✅ 门槛/禁用/关闭通过；成功解锁后 8 格本轮账号 Lv1，**未验**（API 已验） | `extra/x03_unlock.png` |
| 6 | 新手任务链 | 7/7、300 XP、350 金币；q1–q7 全 done；登录礼包 60 XP | ✅ 通过 | 卡显示“新手引导 1/7 / 当前：播种 6 块地 / 进度 5/6”，下一目标含“奖励 +40 经验 +30 金币”；播满 6 块后第 1 步完成并切到 2/7（出售 10 个产物 8/10），经验 108→149、金币 276→306 | ✅ 通过 | `extra/x02_farm.png`、`extra/x07_inventory_sold.png`、`extra/report.txt` |
| 7 | 偷菜 | D1 偷 C1 成熟小麦 200/0，库存 +1 | ✅ 通过 | 邻居弹窗 20 位推荐、“去串门”按钮；**拜访/偷菜动作未点** | ⚠️ 列表通过，偷菜动作未验 | `extra/x08_neighbors.png` |

## 2. 客户端 UI 回归（8 项，实跑）

| UI 用例 | 验证方式 | 结果 | 证据 |
| --- | --- | --- | --- |
| 登录 | 实例化登录页 → 填服务端地址/昵称 → 点登录 → 等待 Farm 场景 | ✅ 通过 | `extra/x01_login.png`、`smoke/smoke_01_farm.png` |
| 24 格与 6/18 解锁 | 读 `farm.plots` 统计 | ✅ 通过：`plots=24`、`unlocked=6`、`locked=18` | `extra/x02_farm.png`、`extra/report.txt` |
| 解锁弹窗 | 点第 7 块锁定地，校验文案/钱包/按钮禁用/关闭 | ✅ 通过（见系统 5） | `extra/x03_unlock.png` |
| 新手链卡与经验条 | 读 `%NewbieStep/%NextGoalLabel/%ExpLabel`，并在播种满 6 块后复查 | ✅ 通过：进度 5/6 → 第 1 步完成切到 2/7，经验 108→149/200、金币 276→306 | `extra/x02_farm.png`、`extra/x07_inventory_sold.png` |
| 背包选中出售 | 打开背包 → 对产物格发真实 `gui_input` 鼠标事件 → 改数量为 2 → 点卖出 → 查库存与金币 | ✅ 通过：`小麦 4→2`、`金币 306→312`（+6） | `extra/x06_inventory_selected.png`、`extra/x07_inventory_sold.png` |
| 订单三分组 | 打开订单面板读 `%OrderStatus` 与列表行数 | ✅ 通过：可交 0 / 筹备 3 / 结束 2，7 行 | `extra/x04_orders.png` |
| 邻居弹窗 | 打开邻居面板读列表与状态 | ✅ 通过：20 位；但列表末行被「换一批」按钮遮挡（C-3） | `extra/x08_neighbors.png` |
| 断线重连 | 模拟网络中断（保留 url/token）→ 观察提示 → 等自动重连 → 查 Toast 与数据 | ✅ 通过：`网络中断，正在重连…` → `open=true` → Toast「连接已恢复，正在同步…」，农场数据仍在 | `extra/x09_ws_offline.png`、`extra/x10_ws_reconnected.png` |

官方冒烟（客户端自带 `tools/ui_smoke.sh`）：**12/12 通过**，`tests/ui/reports/ui-20261218/smoke/report.txt`。
补充断言（`tests/ui/ui_extra.gd`，覆盖上表 8 项中冒烟未测的部分）：**27/27 通过**，`tests/ui/reports/ui-20261218/extra/report.txt`。

## 3. 客户端缺陷（按严重度）

| ID | 严重度 | 问题 | 复现步骤 | 证据 |
| --- | --- | --- | --- | --- |
| C-1 | **P1（功能性，待需求确认）** | 客户端只能种小麦：播种按钮文案固定“播种（小麦）”，`DEFAULT_CROP_ID := "wheat"` 硬编码，无作物选择入口；背包里有胡萝卜种子也种不下去 → 阶段 1“6 种作物”在客户端只覆盖 1 种 | 1) 登录任意账号 → 2) 打开背包确认有胡萝卜种子（本轮 ×10）→ 3) 选一块空地，操作栏只有“播种（小麦）”，无种子/作物选择 | `extra/x02_farm.png`（提示文案）、`extra/x06_inventory_selected.png`（胡萝卜种子 ×10）；代码 `scripts/farm/farm_scene.gd:6`、`:474` |
| C-2 | P2 | 每次进入农场刷引擎报错：`Index (int)p_direction = 3 is out of bounds`，来源 `scenes/farm/farm.tscn:225` 的 `grow_horizontal = 3`（合法值仅 0/1/2） | 启动客户端进入农场，看 stdout | `smoke/run.log` 第 21–24 行 |
| C-3 | P2 | 邻居推荐列表末行被底部「换一批」按钮遮挡、文字截断，无法看到/点到最后一位邻居 | 登录 → 邻居 → 观察列表底部 | `extra/x08_neighbors.png`。**c6f4f0b 已把列表改入 `ScrollContainer`（代码已核对），待服务端恢复后复测截图** |
| C-4 | P3（体验建议） | 订单行不展示剩余有效期；服务端 24h TTL 有 `expires_at`，玩家无法预知即将过期 | 登录 → 订单 → 观察每行只有需求/奖励 | `extra/x04_orders.png`；`scripts/ui/orders_panel.gd` 无 `expires_at` 引用。**c6f4f0b 已加倒计时/3 小时预警/已过期分组（代码已核对），待服务端恢复后复测** |

数值口径（2026-12-18 策划已确认）：

- 小麦生长时间实测 `ripe_at - planted_at = 120000ms`（120s）为**准确值**，旧文档 60s 作废；6 种作物生长时间已补全到 `docs/test-cases.md`：小麦 120 / 胡萝卜 900 / 土豆 3600 / 玉米 14400 / 番茄 28800 / 南瓜 57600 秒（仅小麦经服务端实测，其余为策划定稿，待账号升级后逐项复核）。

## 4. 长周期 D1–D3

| 日期 | 等级 | 地块 | 金币 | 新手链 | 对照策划区间 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| D1 | Lv3 / exp513 | 8 | 580 | 7/7，300 XP/350 币 | Lv3 / 8 块 / 可完成订单 ≥1 → **达标** | ✅ 实测 |
| D2 | 待 24h | 待 | 待 | 待 | 中间点无硬指标 | ⏳ 未到期 |
| D3 | 待 48h | 待 | 待 | 待 | Lv5 / 10 块 → **待判定** | ⏳ 未到期 |

- D1 曲线（同会话）：Lv1/200 币 → Lv2/448 → Lv2/585 → Lv3/1264 → 解锁 8 格/562 → 偷菜/580。
- 日均订单 4–8 单、订单收入占比约 18%：需 D2/D3 数据累计后计算，当前只有 D1。
- 工具：`long_cycle_d1_d3.py --loop`，每天登录快照，不新建账号、不写库。

## 5. 补未覆盖项

| 项目 | 结果 | 说明/证据 |
| --- | --- | --- |
| 订单 24h 过期 | ⏳ 待短 TTL 实例 | 首单 `expires_at=0`；其余 `expires_at-created_at=86400000`（TTL 正确）。等 120s TTL 测试实例验证“过期后槽位移除且不立即补单”。`real-env-0.4.6-concurrent-order.json` |
| 并发交付同一订单 | ✅ 通过 | 两并发不同 key：`[0,1005]`，物品只扣一次、金币/经验只发一次。`real-env-0.4.6-concurrent-order.json` |
| 多实例并发 | ⏳ 待双实例环境 | 现只有单一入口；已用 2 并发同单、6 并发收获作代理，均正确。 |
| 0.4.6 收获 500/1500 | ✅ 通过 | 32 次收获全部 200/0，无 500/1500。`real-env-0.4.6-regression.json` |
| UI 偷菜动作 | ⚠️ 未验 | 邻居列表已验，未点“去串门/偷菜”（需另一账号成熟作物配合）。 |

## 6. 最终判定

| 层级 | 结果 |
| --- | --- |
| 服务端/API 七系统 | **7/7 通过**（6 种作物仅 2 种实种） |
| 客户端 UI 八项 | **8/8 已执行**；官方冒烟 12/12、补充断言 27/27 |
| 客户端缺陷 | C-1（只能种小麦，P1，待需求确认）、C-2 日志报错、C-3 邻居列表遮挡、C-4 无过期倒计时 |
| 长周期 D1–D3 | D1 达标；D2/D3 未到期 |
| 订单过期/多实例 | 待短 TTL 实例 / 待双实例环境 |
| 阶段 1 放行 | **有条件放行**：UI 主链路可用；C-1 若确认为 MVP 要求则阻塞（6 种作物只剩 1 种可种），C-2/C-3/C-4 不阻塞上线但需排期修 |

## 7. 证据索引

- 0.4.6 回归：`docs/real-env-report-0.4.6.md`、`tests/api/reports/real-env-0.4.6-regression.json`
- 订单：`tests/api/reports/real-env-0.4.6-orders.json`
- 并发订单/TTL：`tests/api/reports/real-env-0.4.6-concurrent-order.json`
- 偷菜：`tests/api/reports/real-env-0.4.6-steal.json`
- 长周期：`tests/api/reports/long-cycle-d1-d3.jsonl`
- 客户端 UI 冒烟（官方脚本）：`tests/ui/reports/ui-20261218/smoke/report.txt`、`smoke/smoke_01..07.png`
- 客户端 UI 补充断言：`tests/ui/reports/ui-20261218/extra/report.txt`、`extra/x01..x10.png`
- UI 自动化脚本：`tests/ui/ui_extra.gd`、`tests/ui/run_ui_extra.sh`
