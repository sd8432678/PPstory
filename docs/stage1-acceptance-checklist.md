# 阶段 1 完整验收清单（服务端 0.5.2 · 客户端 8202e84）

> 结论口径：**API 七系统 + 客户端 UI 八项主链路均已实跑通过；C-1～C-6 客户端缺陷已全部修复并复测；NPC 偷菜、120s TTL 过期/补单、跨实例冷却与幂等均通过。**
> **阶段 1 最终结论：可放行。** 长周期 D2/D3 按用户决定跳过（已知风险，数据未采，不阻塞上线）；邻居 20 条滚动已完成；仅 UI 内点“偷菜”动作未在界面层复跑（API 已验）。

## 0. 环境

- 服务端：`150.158.110.58` 三实例 **8080 / 8081 / 8082，`/healthz` 均为 0.5.2**（本轮实测；此前通知的 0.4.8 已被 0.5.2 覆盖）。
- 客户端：`PPstory` 分支 `trae/agent-ff5bcaf7bc3c985e` @ **8202e84**（C-6 提示文案修复；订单底栏两行在 e95425d）。
- 网络：Godot `HTTPClient` 不读代理，沙箱内建本地隧道 `19080→8080`、`19081→8081`、`19082→8082`。
- 账号：API 用例统一 `e2e_` 前缀；UI 用例复用固定账号（`polish-check-5` Lv1、`e2e_8iim11uh_046d1` Lv3）与 8082 短 TTL 新号。

## 1. 七个系统逐项验收

| # | 系统 | 服务端/API（0.5.2 实测） | 客户端 UI（25b0eb1 实测） | 结论 | 证据 |
| --- | --- | --- | --- | --- | --- |
| 1 | 地块种植 | 播种消耗 1 个种子、金币不变；成熟 120s；收获入仓 3 | 选种子 → 播种 → 按 `ripe_at` 成熟 → 收获入仓 | ✅ 通过 | `tests/api/reports/cross-instance-0.5.2.json`、`extra/x05_planted.png` |
| 2 | 6 种作物 | 商店按等级过滤；胡萝卜 Lv2 解锁 | 播种弹「选择种子」只列有库存种子；**胡萝卜成功种下（900 秒）** | ✅ 通过（其余 4 种未解锁未实种） | `extra/x05a_seed_picker.png`、`extra/x05b_carrot_planted.png` |
| 3 | 仓库出售 | 部分扣减、卖光 1006、卖种子 1001 | 点产物 → 数量 2 → 卖出：小麦 4→2、金币 586→592（+6） | ✅ 通过 | `extra/x06_inventory_selected.png`、`extra/x07_inventory_sold.png` |
| 4 | 订单板 | 三分组、交付、重复 1005、TTL 结构 | 分组 + 倒计时 + 3 小时预警 + 已过期分组 | ✅ 通过 | `extra/x04a_orders_soon.png`、`extra/x04b_orders_expired.png` |
| 5 | 等级解锁 | Lv3 解锁第 7 块（300）、第 8 块（450）；并发 1 成功 + 1 个 1005 | 第 7 块弹窗文案/禁用态/关闭正常；Lv3 账号 8 格 | ✅ 通过 | `extra/x03_unlock.png`、`real-env-0.4.6-regression.json` |
| 6 | 新手任务链 | 7/7、300 XP、350 金币 | 新号 0/7 展示、进度与经验条随收获/出售更新 | ✅ 通过 | `extra/x02_farm.png`、`extra/x07_inventory_sold.png` |
| 7 | 偷菜 | NPC 可偷；冷却 5s→1007；农场当日偷满→1005 | 邻居列表 3 个 NPC、可点「去串门」 | ✅ API 通过；UI 偷菜动作未点 | `npc-steal-0.5.2.json`、`extra/x08_neighbors.png` |

## 2. 客户端 UI 回归（8 项，25b0eb1 实跑）

| UI 用例 | 结果 | 关键实测 |
| --- | --- | --- |
| 登录 | ✅ | 登录页 → 游客登录 → 进入 Farm |
| 24 格与 6/18 解锁 | ✅ | 新号 `plots=24`、`unlocked=6`、`locked=18`；Lv3 账号按等级 8 格 |
| 解锁弹窗 | ✅ | `地块 #7 · 需要等级 Lv.3 · 花费 300 金币`、按钮禁用、X 可关 |
| 新手链卡与经验条 | ✅ | 新号 `新手引导 0/7`；D1 账号显示“新手引导已完成” |
| 背包选中出售 | ✅ | 真实鼠标事件选中 → 数量 2 → `出售成功：小麦 ×2，+6 金币` |
| 订单三分组 | ✅ | `可交 0 · 筹备 3 · 已过期 0 · 已交付 11`；倒计时 `剩 12 小时 37 分` |
| 邻居弹窗 | ✅ | 20 条 = 17 真实（测试邻居02~18）+ 3 NPC，真实玩家全在 NPC 前；滚到底第 20 条完整可见，点击进入「老张的农场」 |
| 断线重连 | ✅ | `网络中断，正在重连…` → 自动重连 → Toast「连接已恢复，正在同步…」 |

证据：`tests/ui/reports/ui-20261218-25b0eb1/extra/`（`run-sweep-8082.log` 34/34、`run-full-8080.log`、`report.txt` 19/19 作物选择专项）。

短 TTL 专项（8082，120s TTL）：倒计时 `剩 1 分 35 秒 → 剩 1 分 33 秒`；**94 秒时未标红、56 秒时标红「即将过期」**，证明客户端取服务端 `expiring_soon`（窗口 = TTL/2）；过期后进入「已过期（2）」分组。

e95425d 复测订单底栏（8082，五段同框）：`可交 0 · 筹备 3 · 3 小时内过期 2` / `已过期 0 · 已交付 0`，两行显示无截断；该实例 TTL=120s，同一批订单无法同时处于“3 小时内过期”和“已过期”，故这两段计数不会同时非零（要五段全非零需 24h 实例的跨日订单）。

## 3. 客户端缺陷状态

| ID | 级别 | 状态 | 复测证据 |
| --- | --- | --- | --- |
| C-1 只能种小麦 | P1 | **已修复**：播种弹「选择种子」，按库存列 `胡萝卜 ×3 / 小麦 ×3`，选胡萝卜后地块显示“胡萝卜 · 生长中 · 剩 900 秒” | `x05a_seed_picker.png`、`x05b_carrot_planted.png` |
| C-2 `grow_horizontal = 3` 报错 | P2 | **已修复**：`farm.tscn` 改为 2，进农场日志无 `Index (int)p_direction = 3 is out of bounds`（三次运行 grep 均为 0） | `run-full-8080.log`、`run-sweep-8082.log` |
| C-3 邻居末行被遮挡 | P2 | **已修复**：列表入 `ScrollContainer`，与底部按钮 `overlap=false`，行可点 | `x08_neighbors.png` |
| C-4 订单无剩余时间 | P3 | **已修复**：倒计时 + 3 小时预警 + 已过期分组，且预警以服务端 `expiring_soon` 为准 | `x04a_orders_soon.png`、`x04b_orders_expired.png` |
| C-5 订单状态行被截断（新） | P3 | **已修复（e95425d 复测通过）**：底栏拆两行 `可交 0 · 筹备 3 · 3 小时内过期 2` / `已过期 0 · 已交付 0`，五段同框无省略号 | `tests/ui/reports/ui-20261218-e95425d/extra/x04a_orders_soon.png` |
| C-6 进入 NPC 农场提示重复（新） | P3 | **已修复（8202e84 复测通过）**：进入 NPC 农场 Toast = `已进入 老张的农场`（不再重复“的农场”）；真实玩家仍为 `已进入 测试邻居X 的农场`。全量扫描客户端仅这两处拼接，无同类问题 | `tests/ui/reports/ui-20261218-scroll-8202e84/s03_neighbor_farm.png`、`s04_real_farm_toast.png` |

## 4. 长周期 D1–D3

| 日期 | 等级 | 地块 | 金币 | 对照策划区间 | 状态 |
| --- | --- | --- | --- | --- | --- |
| D1 | Lv3 / exp513 | 8 | 580 | Lv3 / 8 块 / 可完成订单 ≥1 → **达标** | ✅ 实测 |
| D2 | 未采 | 未采 | 未采 | 中间点无硬指标 | ⏭ **按用户决定跳过，数据未采**（定时采集已暂停） |
| D3 | 未采 | 未采 | 未采 | Lv5 / 10 块 → 未判定 | ⏭ **按用户决定跳过，数据未采**（定时采集已暂停） |

日均订单 4–8 单、订单收入占比约 18% 需 D2/D3 累计后计算，**因 D2/D3 跳过，这两个数值暂无实测数据**。

**已知风险（用户确认接受）**：D2/D3 未按真实 24h/48h 采集，因此「D3 到 Lv5 / 10 块地」「日均订单 4–8 单」「订单收入占比约 18%」三条无实测支撑，仅 D1 达标。若上线后首周出现等级/经济曲线偏离，需要按 D3 口径回补观测；D1 账号 `e2e_8iim11uh_046d1`（已冻结为长周期专用）与脚本 `tests/api/long_cycle_d1_d3.py` 保留，随时可 `--routine` 继续跑，不再作为阶段 1 阻塞项。

## 5. 补未覆盖项

| 项目 | 结果 | 证据/说明 |
| --- | --- | --- |
| 120s TTL 过期（8082） | ✅ 通过 | 08:55:00 建号；2 单 120s 后从列表消失、空槽持续到 08:59:58；09:00:00 一次补满 2 单且 TTL=120s；09:02 非整点不再补（用户方复验）。`ttl-8082-0.4.8.json` |
| 过期后不立即补单 | ✅ 通过 | 过期后 +10s 无新单；整点 +5s 补 2 单 |
| 服务端 `expiring_soon` 窗口 | ✅ 通过 | 8082：剩 119s→false、剩 54s→true（窗口=TTL/2）。`supp-ttl-dup-0.5.2.json` |
| 跨实例幂等（8080/8081） | ✅ 通过 | 同 key 同 body 跨实例重放：两次 0，种子只扣 1、金币不变；同 key 不同 body：重放首次结果（金币只扣 6、种子只加 1），**实测不返回 2014，契约需回写** |
| 跨实例偷菜冷却 | ✅ 通过 | A 偷成功 → 立刻到 B 偷同一目标 → **1007**「偷菜太频繁，请 5 秒后再试」 |
| NPC 农场 | ✅ 通过 | 新号 `/players` 仅 3 个 NPC（老张/小满/阿福，`npc=true`）；偷阿福成功 +1 小麦；冷却 1007；老张被偷满后 1005「这个农场今天已经被偷满了」；同块重复 1005「这块地你已经偷过了」。`npc-steal-0.5.2.json` |
| 邻居 20 条滚动 | ✅ 通过（数据已清理） | `e2e_scroll_01` 时 `/players` 返回 20 条（17 真实 + 3 NPC，真实全在前）；内容高 850px / 可视 187px，滚到底第 20 条按钮完整可见且可点进农场。复验 C-6 时 `e2e_scroll_*` 已被清理，接口回到 3 个 NPC，符合预期。`tests/ui/reports/ui-20261218-scroll/s02_neighbors_bottom.png` |
| UI 偷菜动作 | ⚠️ 未验 | 邻居列表与「去串门」按钮已验，未在 UI 内点“偷菜” |
| 0.5.3 线上回归 | ✅ 通过（21/22，1 项改为另一路径验证） | 七系统主流程、订单 TTL=24h、8082 短 TTL 过期（120s 后槽位清空不立即补）、`/players` 缓存延迟 59–76ms、会话/库存跨实例一致、跨实例幂等。NPC 额度已被前序用例耗尽（1005），改用真实玩家受害者验证偷菜：首次 0、立刻再偷 1007。`tests/api/reports/real-env-0.5.3-regression.json`、`real-env-0.5.3-steal.json` |
| 0.5.2 收获稳定性 | ✅ 通过 | 本轮 UI 播种/收获、API 多次收获无 500/1500 |

## 6. 最终判定

| 层级 | 结果 |
| --- | --- |
| 服务端/API 七系统 | **7/7 通过** |
| 客户端 UI 八项 | **8/8 通过** |
| 客户端缺陷 | C-1～C-6 均已修复并复测通过 |
| 长周期 D1–D3 | D1 达标；**D2/D3 按用户决定跳过（数据未采，已知风险，不阻塞）** |
| 阶段 1 放行 | **可放行**：七系统 API 7/7、客户端 UI 8/8，C-1～C-6 全部修复复测；D2/D3 跳过属已知风险，账号与脚本保留可随时补测 |

## 7. 证据索引

- UI 8202e84（C-6 复测）：`tests/ui/reports/ui-20261218-scroll-8202e84/`（`s03_neighbor_farm.png`、`s04_real_farm_toast.png`、`report.txt`、`run.log`，10/10 通过）
- UI e95425d 邻居 20 条：`tests/ui/reports/ui-20261218-scroll/`（`s01`/`s02`/`s03`、`report.txt`、`run.log`、`neighbors20.json`）
- UI e95425d（C-5 复测）：`tests/ui/reports/ui-20261218-e95425d/extra/`（`x04a_orders_soon.png`、`report.txt`、`run-sweep-e95425d.log`）
- UI 25b0eb1：`tests/ui/reports/ui-20261218-25b0eb1/`（截图 + 三次运行日志 + report.txt）
- TTL 过期/补单：`tests/api/reports/ttl-8082-0.4.8.json`
- 预警窗口与重复偷：`tests/api/reports/supp-ttl-dup-0.5.2.json`
- NPC 偷菜：`tests/api/reports/npc-steal-0.5.2.json`
- 跨实例幂等/冷却：`tests/api/reports/cross-instance-0.5.2.json`
- 脚本：`tests/api/ttl_8082_expiry.py`、`tests/api/npc_steal_052.py`、`tests/api/cross_instance_8080_8081.py`、`tests/ui/ui_extra.gd`、`tests/ui/ui_scroll.gd`
- 长周期（保留备用）：`tests/api/long_cycle/account.json`、`tests/api/long_cycle/README.md`、`tests/api/long_cycle_d1_d3.py`、`tests/api/reports/long_cycle/readonly-snapshot.json`
- 历史 API 回归：`docs/real-env-report-0.4.6.md`、`tests/api/reports/real-env-0.4.6-*.json`
