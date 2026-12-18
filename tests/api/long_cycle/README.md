# D1–D3 长周期观测

用于按真实时间记录 D1/D2/D3 的等级、地块、金币、订单曲线，并和策划定稿区间对比。

## 文件

| 文件 | 作用 |
| --- | --- |
| `account.json` | D1 账号（device_id / account_id / 昵称）、D1 基线快照、**当日例行操作定义**、判定口径。不含 token / 密码 |
| `../long_cycle_d1_d3.py` | 执行入口：`--once` 只读快照；`--routine` 跑每日例行并追加日曲线 |
| `../reports/long-cycle-d1-d3.jsonl` | 日曲线（每个游戏日一行，只由 `--routine` 追加） |
| `../reports/long_cycle/readonly-snapshot.json` | 最近一次 `--once` 的只读快照 |
| `../reports/long_cycle/day{N}-routine.json` | 第 N 天例行的完整明细（收获/订单/出售/错误） |

## 依赖

- Python 3.10+
- `requests`（`pip install requests`）
- 能访问服务端：线上 `http://150.158.110.58:8080`；沙箱内直连被阻断时，用 `PPSTORY_BASE` 指向本地隧道（如 `http://127.0.0.1:19080`）

## 命令

```bash
# 只读快照（不改任何游戏状态，默认不写日曲线）
python3 tests/api/long_cycle_d1_d3.py --once

# 只读快照并写入日曲线（一般不用）
python3 tests/api/long_cycle_d1_d3.py --once --record

# 每日例行：播种 → 等成熟收获 → 交付订单 → 出售超出保留量 → 收尾快照
python3 tests/api/long_cycle_d1_d3.py --routine

# 指定服务端 / 天数
PPSTORY_BASE=http://127.0.0.1:19080 python3 tests/api/long_cycle_d1_d3.py --routine
python3 tests/api/long_cycle_d1_d3.py --routine --day 2
```

退出码：`0` 成功；`2` 例行完成但有错误（错误明细在输出 JSON 的 `errors` 里）；`1` 登录失败。

## 参数

| 参数 | 说明 |
| --- | --- |
| `--once` | 只读快照，`GET /profile`、`/farm`、`/newbie`、`/orders`，不播种/不收获/不交付/不出售 |
| `--routine` | 执行 `account.json` 的 `daily_routine.steps`，结果追加到 `reports/long-cycle-d1-d3.jsonl` |
| `--day N` | 覆盖天数；默认 `day = 今天 - account.baseline_day + 1`（D1=2026-12-18，D2=12-19，D3=12-20） |
| `--record` | 配合 `--once`，把只读快照也写进日曲线 |
| `--base URL` | 覆盖服务端地址（等价于环境变量 `PPSTORY_BASE`） |

## 当日例行（定义在 `account.json`）

1. 登录 D1 账号（固定 `device_id`，不新建账号）
2. 采集基线快照
3. 对已解锁空地按 index 升序播种：优先小麦，小麦种子用完后用胡萝卜（Lv2+），最多 8 块
4. 按服务端 `ripe_at` 轮询（最长 15 分钟），成熟一块收一块
5. 交付 `requirements` 已满足的订单，按奖励金币从高到低，最多 3 单
6. 出售超出保留量的产物（小麦至少留 12 个；种子不卖）
7. 采集收尾快照并追加日曲线

> 同一天不要重复执行 `--routine`，否则会把当天的订单/金币提前消耗，D2/D3 曲线失真。
> 需要看状态请用 `--once`。

## 采集字段

`day, at, kind, level, exp, coins, plot_count, unlocked_plots, planted_plots, wheat_seed, carrot_seed, wheat, carrot, newbie_completed, newbie_xp, newbie_coins, open_orders, expiring_soon_orders, order_total`；
`--routine` 另加 `harvested, orders_completed, sold, order_income, sell_income, coins_delta, errors`。

## 判定口径（策划定稿）

| 节点 | 目标 |
| --- | --- |
| D1（2026-12-18） | Lv3、8 块地、可完成订单 ≥1 |
| D2（2026-12-19） | 无硬指标，看等级/金币是否单调增长、订单是否被正常消耗 |
| D3（2026-12-20） | Lv5、10 块地 |
| 全程 | 日均订单 4–8 单；订单收入占总收入约 18% |

`order_income / (order_income + sell_income)` 即为当日订单收入占比，D3 时按三天累计计算。

## 定时任务

每天 10:00（Asia/Shanghai）执行一次：

```bash
python3 tests/api/long_cycle_d1_d3.py --routine
```

采集会话只读 `account.json`，账号凭据由游客登录临时获取，不落盘、不写回仓库。
