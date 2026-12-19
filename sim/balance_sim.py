"""农场 MVP 数值验证模型。

用途：用参考玩家行为跑 14 天，验证等级节奏、金币收入、地块扩张、金币回收是否落在设计锚点上。
所有可调参数集中在下方配置区，改完直接运行即可复算：
    python3 sim/balance_sim.py
"""

from dataclasses import dataclass, field

# ---------------- 配置区 ----------------
START_COINS = 500
START_PLOTS = 6
SESSION_MIN = 6                            # 单次会话时长（分钟）
SESSIONS = [8 * 60, 13 * 60, 21 * 60]       # 每天三次会话（相对 0 点的分钟数）
DAYS = 14
LEVEL_CAP = 16

# 升级所需 XP：第 n 项 = 从 Lv n 升到 Lv n+1 所需
LEVEL_XP = [200, 250, 310, 390, 490, 610, 765, 955, 1190, 1490, 1865, 2330, 2910, 3640, 4545]

# 新手任务链（顺序完成，只有前一步完成后才检查下一步；奖励按步骤实发，不预先发放）
TUTORIAL_STEPS = [
    {"id": 1, "desc": "播种 3 块小麦",       "coins": 20, "xp": 40},
    {"id": 2, "desc": "收获 3 次小麦",       "coins": 30, "xp": 40},
    {"id": 3, "desc": "出售 10 个作物",      "coins": 50, "xp": 40},
    {"id": 4, "desc": "完成 1 个订单",       "coins": 80, "xp": 60},
    {"id": 5, "desc": "累计收获 12 次小麦",  "coins": 60, "xp": 50},
    {"id": 6, "desc": "播种胡萝卜",          "coins": 40, "xp": 40},
    {"id": 7, "desc": "收获 3 次胡萝卜",      "coins": 70, "xp": 30},
]  # 合计 350 币 / 300 XP；全链无等级条件，第 1–5 步在 Lv1 完成，累计 230 XP ≥ Lv2 的 200

# 初始种子礼包（免费，不计金币；用完后按 seedCost 购买）
SEED_KIT = {"小麦": 30, "胡萝卜": 10}

# 首单：新手保护订单，固定在第一个槽位，直到新手链第 4 步完成
FIRST_ORDER_CROP = "小麦"
FIRST_ORDER_QTY = 12

# 兼容旧口径的开关（用于复现 0.4.0 的死锁，做前后对比）
LEGACY_MODE = False          # True: 不发新手奖励、订单池不按等级过滤、旧种子礼包

# 作物: 名称, 解锁等级, 生长分钟, 种子价, 产量, 单价, 收获 XP
CROPS_RAW = [
    ("小麦", 1, 2, 6, 3, 3, 1),
    ("胡萝卜", 2, 15, 24, 4, 12, 5),
    ("土豆", 4, 60, 60, 5, 32, 10),
    ("玉米", 6, 240, 240, 6, 110, 24),
    ("番茄", 9, 480, 480, 8, 170, 36),
    ("南瓜", 12, 960, 960, 8, 350, 56),
]

# 农田 4×6 = 24 格，初始解锁 6 格
FARM_GRID = (4, 6)
TOTAL_PLOTS = 24

# 等级 -> 该等级解锁的地块总数
PLOT_UNLOCK = {1: 6, 3: 8, 5: 10, 7: 12, 9: 14, 11: 16, 12: 18, 13: 20, 14: 22, 15: 24}

# 地块价格：第 7 块起，逐块递增（≈ 1.5 倍，最后 8 块刻意放缓）
LAND_PRICES = [0] * 6 + [
    300, 450, 700, 1000, 1500, 2300, 3400, 5150, 7700, 11550,
    17300, 25950, 38900, 58400, 87550, 131350, 197050, 295600,
]

# 订单：3 槽，每 6 小时补满空槽，订单 12 小时过期
ORDER_SLOTS = 3
ORDER_REFRESH_MIN = 360
ORDER_TTL = 24 * 60
ORDER_PREMIUM = 1.6                      # 订单金币 = 市场价 × ORDER_PREMIUM
ORDER_XP_RATE = 0.6                      # 订单 XP = 作物 XP × 数量 × ORDER_XP_RATE

# —— 兜底方案开关（用于评估"玩家不跟新手链"时的首日经验）——
TUTORIAL_ON = True       # False: 完全不发新手链奖励，模拟不跟链的自然玩法
STARTER_XP = 60          # 方案 A: 新手礼包，登录即发的一次性 XP，与任务链解耦
LV1_HARVEST_XP = None    # 方案 C: Lv1 期间覆盖单次收获经验（None 表示用作物表）
ORDER_QTY = {"小麦": 20, "胡萝卜": 12, "土豆": 8, "玉米": 6, "番茄": 5, "南瓜": 4}
ORDER_QTY_SCALE = 0.12                   # 订单数量随等级放大：qty × (1 + 0.12 × (Lv-1))

# 仓库：容量 / 升级价格（容量与价格错一位：从 CAP[j] 升到 CAP[j+1] 花 PRICE[j]）
STORAGE_CAP = [60, 120, 180, 240, 300]
STORAGE_PRICE = [200, 600, 1800, 5400]

# 偷菜（阶段 1 的社交玩法）
THEFT_DAILY = 10                 # 攻方每日偷取次数
THEFT_PER_FARM_DAILY = 3         # 单个农场每日最多被偷次数
THEFT_UNIT = 1                   # 每次从一块成熟地偷走的作物单位数
THEFT_XP = 0                     # 偷菜不给 XP（避免把偷菜变成最优升级路径）
DOG_BLOCK = [0.0, 0.30, 0.50, 0.70]      # 看门狗 Lv0-3 的拦截概率
DOG_PRICE = [500, 2000, 8000]            # 升到 Lv1/Lv2/Lv3 的价格


@dataclass(frozen=True)
class Crop:
    name: str
    lv: int
    minutes: int
    seed: int
    yield_: int
    price: int
    xp: int

    @property
    def revenue(self) -> int:
        return self.yield_ * self.price

    @property
    def profit(self) -> int:
        return self.revenue - self.seed

    @property
    def profit_per_hour(self) -> float:
        return self.profit / (self.minutes / 60)

    @property
    def xp_per_hour(self) -> float:
        return self.xp / (self.minutes / 60)


CROPS = [Crop(*c) for c in CROPS_RAW]


def xp_to_next(level: int) -> int:
    return LEVEL_XP[level - 1] if level <= len(LEVEL_XP) else LEVEL_XP[-1]


@dataclass
class Plot:
    crop: Crop | None = None
    ready_at: int = 0


@dataclass
class Player:
    coins: int = START_COINS
    level: int = 1
    xp: int = 0
    total_xp: int = 0
    plots: list = field(default_factory=lambda: [Plot() for _ in range(START_PLOTS)])
    harvested: int = 0
    planted: int = 0
    spent_land: int = 0
    earned: int = 0
    level_days: dict = field(default_factory=dict)
    sessions: list = field(default_factory=lambda: list(SESSIONS))
    inventory: dict = field(default_factory=dict)
    orders: list = field(default_factory=list)
    order_income: int = 0
    orders_filled: int = 0
    last_refresh: int = -1
    free_seeds: dict = field(default_factory=lambda: dict({} if LEGACY_MODE else SEED_KIT))
    tut_done: list = field(default_factory=list)
    sold: int = 0
    harvest_by_crop: dict = field(default_factory=dict)
    plant_by_crop: dict = field(default_factory=dict)
    rng: object = field(default_factory=lambda: __import__("random").Random(7))

    def add_xp(self, n: int) -> None:
        self.xp += n
        self.total_xp += n
        while self.level < LEVEL_CAP and self.xp >= xp_to_next(self.level):
            self.xp -= xp_to_next(self.level)
            self.level += 1

    def plot_cap(self) -> int:
        cap = START_PLOTS
        for lv, n in PLOT_UNLOCK.items():
            if self.level >= lv:
                cap = max(cap, n)
        return cap

    def unlocked_crops(self) -> list:
        return [c for c in CROPS if c.lv <= self.level]

    def harvest(self, now: int) -> None:
        for p in self.plots:
            if p.crop and now >= p.ready_at:
                self.inventory[p.crop.name] = self.inventory.get(p.crop.name, 0) + p.crop.yield_
                self.harvest_by_crop[p.crop.name] = self.harvest_by_crop.get(p.crop.name, 0) + 1
                xp = p.crop.xp if not (LV1_HARVEST_XP and self.level == 1) else LV1_HARVEST_XP
                self.add_xp(xp)
                self.harvested += 1
                p.crop = None

    def tutorial_step(self) -> int:
        """返回下一个待完成的新手链步骤 id（1–7），全部完成返回 8。"""
        return len(self.tut_done) + 1

    def tutorial_checks(self) -> dict:
        return {
            1: self.plant_by_crop.get("小麦", 0) >= 3,
            2: self.harvest_by_crop.get("小麦", 0) >= 3,
            3: self.sold >= 10,
            4: self.orders_filled >= 1,
            5: self.harvest_by_crop.get("小麦", 0) >= 12,
            6: self.plant_by_crop.get("胡萝卜", 0) >= 1,
            7: self.harvest_by_crop.get("胡萝卜", 0) >= 3,
        }

    def tutorial_tick(self) -> None:
        """按顺序结算新手链：条件满足即发奖，不预发、不跳步。"""
        if LEGACY_MODE or not TUTORIAL_ON:
            return
        checks = self.tutorial_checks()
        while self.tutorial_step() <= len(TUTORIAL_STEPS):
            sid = self.tutorial_step()
            if not checks.get(sid):
                return
            st = TUTORIAL_STEPS[sid - 1]
            self.coins += st["coins"]
            self.add_xp(st["xp"])
            self.tut_done.append(sid)
            checks = self.tutorial_checks()

    def refresh_orders(self, now: int) -> bool:
        slot = now // ORDER_REFRESH_MIN
        if slot == self.last_refresh:
            return False
        self.last_refresh = slot
        self.orders = [o for o in self.orders if o["expire"] > now]
        # 首单：新手链第 4 步完成前，第一个槽位固定为小麦首单
        if self.tutorial_step() <= 4 and not LEGACY_MODE:
            if not any(o.get("first") for o in self.orders):
                self.orders.insert(0, {"name": FIRST_ORDER_CROP, "qty": FIRST_ORDER_QTY,
                                       "expire": now + ORDER_TTL, "first": True})
                self.orders = self.orders[:ORDER_SLOTS]
        pool = CROPS if LEGACY_MODE else self.unlocked_crops()
        while len(self.orders) < ORDER_SLOTS:
            c = self.rng.choice(pool)
            qty = round(ORDER_QTY[c.name] * (1 + ORDER_QTY_SCALE * (self.level - 1)))
            self.orders.append({"name": c.name, "qty": qty, "expire": now + ORDER_TTL})
        return True

    def fill_orders(self, now: int) -> None:
        by_name = {c.name: c for c in CROPS}
        for o in list(self.orders):
            if o["expire"] <= now:
                continue
            have = self.inventory.get(o["name"], 0)
            if have >= o["qty"]:
                c = by_name[o["name"]]
                reward = round(o["qty"] * c.price * ORDER_PREMIUM)
                self.inventory[o["name"]] = have - o["qty"]
                self.coins += reward
                self.order_income += reward
                self.earned += reward
                self.add_xp(round(o["qty"] * c.xp * ORDER_XP_RATE))
                self.orders_filled += 1
                self.orders.remove(o)

    def sell_all(self) -> None:
        """卖出库存，但为当前未完成订单留货。"""
        by_name = {c.name: c for c in CROPS}
        reserve = {}
        for o in self.orders:
            reserve[o["name"]] = reserve.get(o["name"], 0) + o["qty"]
        for name, qty in self.inventory.items():
            sell = max(0, qty - reserve.get(name, 0))
            if sell:
                gain = sell * by_name[name].price
                self.coins += gain
                self.earned += gain
                self.sold += sell
        self.inventory = {n: min(q, reserve.get(n, 0)) for n, q in self.inventory.items() if q}

    def buy_land(self) -> None:
        while True:
            nxt = len(self.plots)
            if nxt >= self.plot_cap() or nxt >= len(LAND_PRICES):
                return
            price = LAND_PRICES[nxt]
            empty = sum(1 for p in self.plots if p.crop is None)
            if self.coins >= price + 40 * (empty + 1):
                self.coins -= price
                self.spent_land += price
                self.plots.append(Plot())
            else:
                return

    def can_afford(self, c: "Crop") -> bool:
        return self.free_seeds.get(c.name, 0) > 0 or self.coins >= c.seed

    def plant(self, now: int, window: int) -> None:
        affordable = [c for c in self.unlocked_crops() if self.can_afford(c)]
        if not affordable:
            return
        fitting = [c for c in affordable if c.minutes <= window] or affordable
        best = max(fitting, key=lambda c: c.profit_per_hour)
        # 订单缺货优先级：先补订单需要的数量，其余地块种最优作物
        need = {}
        for o in self.orders:
            short = o["qty"] - self.inventory.get(o["name"], 0)
            if short > 0:
                need[o["name"]] = need.get(o["name"], 0) + short
        order_crops = [c for c in fitting if need.get(c.name, 0) > 0]
        for p in self.plots:
            if p.crop is not None:
                continue
            pick = None
            for c in order_crops:
                if need.get(c.name, 0) > 0 and self.can_afford(c):
                    pick = c
                    break
            if pick:
                need[pick.name] -= pick.yield_
            elif self.can_afford(best):
                pick = best
            if pick is None:
                return
            if self.free_seeds.get(pick.name, 0) > 0:
                self.free_seeds[pick.name] -= 1
            else:
                self.coins -= pick.seed
            p.crop = pick
            p.ready_at = now + pick.minutes
            self.planted += 1
            self.plant_by_crop[pick.name] = self.plant_by_crop.get(pick.name, 0) + 1

    def session(self, start: int) -> None:
        """start 为绝对分钟：收 -> 种 循环，直到本次会话内没有新动作。"""
        self.buy_land()
        end = start + SESSION_MIN
        now = start
        while now <= end:
            before = (self.harvested, self.planted)
            self.refresh_orders(now)
            self.harvest(now)
            self.fill_orders(now)
            self.sell_all()
            window = end - now
            if window < 15:  # 临近离开时，按"到下次会话"的时间挑作物
                window = self.gap_to_next_session(now) + SESSION_MIN
            self.plant(now, window)
            self.tutorial_tick()
            if (self.harvested, self.planted) == before:
                ready = [p.ready_at for p in self.plots if p.crop and p.ready_at > now]
                if ready and min(ready) <= end:
                    now = min(ready)
                    continue
                return
            now += 1

    def gap_to_next_session(self, now: int) -> int:
        day = now // 1440
        cands = [d * 1440 + s for d in (day, day + 1) for s in self.sessions]
        return min(c for c in cands if c > now) - now

    def run_day(self, day: int) -> dict:
        start_earned, start_land = self.earned, self.spent_land
        if day == 1 and STARTER_XP:
            self.add_xp(STARTER_XP)          # 引导礼包：与任务链无关，登录即得
        for s in self.sessions:
            self.session((day - 1) * 1440 + s)
            self.level_days.setdefault(self.level, day)
        self.buy_land()                      # 当天收尾再试一次买地（升级在会话末尾解锁格位时）
        return {
            "day": day,
            "level": self.level,
            "coins": self.coins,
            "plots": len(self.plots),
            "harvests": self.harvested,
            "income": self.earned - start_earned,
            "land": self.spent_land - start_land,
            "xp": self.total_xp,
        }


def crop_table() -> None:
    print("\n== 表 A 作物经济 ==")
    print(f"{'作物':<5}{'解锁':>4}{'分钟':>5}{'种子':>5}{'产量':>5}{'单价':>5}"
          f"{'收入':>6}{'净利':>6}{'净利/时':>8}{'XP':>4}{'XP/时':>7}")
    for c in CROPS:
        print(f"{c.name:<5}{c.lv:>4}{c.minutes:>5}{c.seed:>5}{c.yield_:>5}{c.price:>5}"
              f"{c.revenue:>6}{c.profit:>6}{c.profit_per_hour:>8.1f}{c.xp:>4}"
              f"{c.xp_per_hour:>7.1f}")


def level_table() -> None:
    print("\n== 表 B 等级 ==")
    total = 0
    for lv in range(1, LEVEL_CAP):
        need = xp_to_next(lv)
        total += need
        unlock = []
        for lvc, n in PLOT_UNLOCK.items():
            if lvc == lv + 1:
                unlock.append(f"地块{n}")
        for c in CROPS:
            if c.lv == lv + 1:
                unlock.append(c.name)
        print(f"Lv{lv:>2}->{lv+1:<2} 需 {need:>5} XP, 累计 {total:>6} XP, "
              f"解锁 {'/'.join(unlock) if unlock else '-'}")


def land_table() -> None:
    print("\n== 表 C 地块 / 仓库 ==")
    total = 0
    for i, p in enumerate(LAND_PRICES, start=1):
        if p:
            total += p
            print(f"第 {i:>2} 块地 {p:>6} 币, 累计 {total:>6}")
    print("仓库升级: " + ", ".join(
        f"{STORAGE_CAP[j]}→{STORAGE_CAP[j + 1]}格/{STORAGE_PRICE[j]}币"
        for j in range(len(STORAGE_PRICE))))


def offline_table() -> None:
    print("\n== 表 A-附 离线窗口单地块收益（只收一次，不能自动补种） ==")
    print(f"{'作物':<5}{'8h 是否成熟':>12}{'净利':>7}{'12h 是否成熟':>13}{'净利':>7}")
    for c in CROPS:
        ok8, ok12 = c.minutes <= 480, c.minutes <= 720
        print(f"{c.name:<5}{('是' if ok8 else '否'):>12}{c.profit if ok8 else 0:>7}"
              f"{('是' if ok12 else '否'):>13}{c.profit if ok12 else 0:>7}")


def tutorial_table() -> None:
    print("\n== 表 E 新手链（顺序完成，按步实发） ==")
    cx = cc = 0
    for st in TUTORIAL_STEPS:
        cc += st["coins"]
        cx += st["xp"]
        print(f'第{st["id"]}步 {st["desc"]:<14} {st["coins"]:>4}币 {st["xp"]:>4}XP   累计 {cc:>4}币 / {cx:>4}XP')
    print(f"合计 {cc} 币 / {cx} XP；Lv1→Lv2 需 200 XP，前 5 步累计 {sum(s['xp'] for s in TUTORIAL_STEPS[:5])} XP")


def simulate(sessions=None, quiet=False) -> Player:
    p = Player()
    if sessions:
        p.sessions = list(sessions)
    label = f"{len(p.sessions)} 次/天 × {SESSION_MIN} 分钟"
    if not quiet:
        print(f"\n== 表 F 参考玩家 14 天模拟（{label}，按订单缺口补种、其余种最优作物） ==")
        print(f"{'天':>3}{'等级':>5}{'地块':>5}{'当日收入':>9}{'当日买地':>9}"
              f"{'期末金币':>10}{'累计买地/累计收入':>18}")
    for d in range(1, DAYS + 1):
        r = p.run_day(d)
        if not quiet:
            ratio = p.spent_land / p.earned if p.earned else 0
            print(f"{r['day']:>3}{r['level']:>5}{r['plots']:>5}{r['income']:>9}"
                  f"{r['land']:>9}{r['coins']:>10}{ratio:>17.0%}")
            if d == 1:
                print(f"    ▸ D1 体检：Lv{r['level']}，新手链完成 {len(p.tut_done)}/7 步，"
                      f"下单 {p.orders_filled} 笔，胡萝卜可种={'是' if p.level >= 2 else '否'}")
    if not quiet:
        print(f"累计收入 {p.earned}（其中订单 {p.order_income}，占 "
              f"{p.order_income / p.earned:.0%}，完成 {p.orders_filled} 单），"
              f"买地 {p.spent_land}（占收入 {p.spent_land / p.earned:.0%}），"
              f"期末余额 {p.coins}（{p.coins / p.earned:.0%} 收入）")
        print("\n首次到达各等级的天数：")
        print("  " + "  ".join(f"Lv{k}:D{v}" for k, v in sorted(p.level_days.items())))
    return p


def sensitivity() -> None:
    print("\n== 表 H 会话频次敏感性（D1/D3/D7/D14 的等级与期末金币） ==")
    cases = {
        "2 次/天（轻度）": [8 * 60, 21 * 60],
        "3 次/天（基准）": [8 * 60, 13 * 60, 21 * 60],
        "4 次/天（重度）": [8 * 60, 13 * 60, 18 * 60, 22 * 60],
    }
    print(f"{'节奏':<16}{'D1':>10}{'D3':>10}{'D7':>11}{'D14':>12}")
    for name, sess in cases.items():
        p = Player()
        p.sessions = sess
        marks = {}
        for d in range(1, DAYS + 1):
            p.run_day(d)
            if d in (1, 3, 7, 14):
                marks[d] = (p.level, p.coins, len(p.plots))
        cells = [f"Lv{marks[d][0]}/{marks[d][1] / 1000:.1f}k/{marks[d][2]}地" for d in (1, 3, 7, 14)]
        print(f"{name:<16}" + "".join(f"{c:>16}" for c in cells))


def theft_report() -> None:
    """偷菜经济：按参考玩家各阶段的日收入，算偷满 10 次的收益占比。"""
    p = Player()
    marks = {}
    for d in range(1, DAYS + 1):
        r = p.run_day(d)
        if d in (1, 7, 14):
            best = max(p.unlocked_crops(), key=lambda c: c.price)
            marks[d] = (r["level"], r["income"], best)
    print("\n== 表 G 偷菜经济（每次偷 1 个单位，攻方 10 次/天，守方 3 次/天） ==")
    print(f"{'天':>3}{'等级':>5}{'当日收入':>10}{'可偷的最贵作物':>14}"
          f"{'单次价值':>9}{'攻方日上限':>11}{'占日收入':>9}{'守方日损':>9}{'占日收入':>9}")
    for d in (1, 7, 14):
        lv, income, crop = marks[d]
        unit = crop.price * THEFT_UNIT
        steal_max = unit * THEFT_DAILY
        loss = unit * THEFT_PER_FARM_DAILY
        print(f"{d:>3}{lv:>5}{income:>10}{crop.name:>14}{unit:>9}"
              f"{steal_max:>11}{steal_max / income:>8.0%}{loss:>9}{loss / income:>9.1%}")


# ===== 阶段 2（部落互助）—— 读取 config/stage2_config.json =====
import json as _json
import random
from pathlib import Path as _Path

S2 = _json.loads((_Path(__file__).resolve().parent.parent / "config/stage2_config.json").read_text())


def _top_crop(level: int):
    cand = [c for c in CROPS if c.lv <= level]
    return max(cand, key=lambda c: c.price)


def s2_impact(seeds=9):
    import statistics as _st
    rows = {d: [] for d in range(1, 15)}
    for seed in range(seeds):
        p = Player()
        p.rng = random.Random(seed)
        prev_o = prev_x = prev_p = 0
        for d in range(1, 15):
            r = p.run_day(d)
            o_val = (p.order_income - prev_o) / max(1, p.orders_filled - prev_p)
            prev_o, prev_p = p.order_income, p.orders_filled
            rows[d].append((r["level"], r["plots"], r["income"], o_val))
    members, week = 5, S2["tribeOrders"]["perWeek"]
    lv = S2["tribe"]["levels"][-1]
    # 按 TP 累计推部落等级（5 人满活跃，D4 建会）
    src = S2["contribution"]["sources"]
    thr = [x["contributionPoints"] for x in S2["tribe"]["levels"]]
    tp, tlvl = 0, 1
    tribe_lv_by_day = {}
    for d in range(1, 15):
        cur = S2["tribe"]["levels"][tlvl - 1]
        if d >= 4:
            tp += (cur["harvestAidPerDay"] * src["harvestAid"]
                   + cur["waterAidPerDay"] * src["waterAid"]
                   + cur["guardAidPerDay"] * src["guardAid"]
                   + members * src["memberDailyFirstLogin"]
                   + cur["tribeOrdersPerWeek"] * src["tribeOrderComplete"] / 7)
        while tlvl < 5 and tp >= thr[tlvl]:
            tlvl += 1
        tribe_lv_by_day[d] = tlvl
    print("\n== 表 M 阶段 2 互助对收入的影响（5 人部落，全员满次数） ==")
    print(f"{'天':>3}{'等级':>4}{'地块':>5}{'基准收入':>9}{'帮收':>7}{'帮浇':>7}{'部落订单':>9}{'合计':>8}{'占比':>7}")
    for d in (1, 3, 7, 10, 14):
        lvl = round(_st.median(x[0] for x in rows[d]))
        plots = round(_st.median(x[1] for x in rows[d]))
        inc = _st.mean(x[2] for x in rows[d])
        c = _top_crop(lvl)
        tlv = S2["tribe"]["levels"][tribe_lv_by_day[d] - 1]
        qty = max(S2["aid"]["harvest"].get("helperRewardMinQty", 1),
                  int(c.yield_ * S2["aid"]["harvest"]["helperRewardRate"]))
        harvest = tlv["harvestAidPerDay"] * qty * c.price
        water = tlv["waterAidPerDay"] * S2["aid"]["water"]["timeReductionRate"] * (inc / max(plots, 1))
        req = S2["tribeOrders"]["requirement"]
        pool = sorted([x for x in CROPS if x.lv <= lvl], key=lambda x: -x.price)[:3]
        vals = []
        for x in pool:
            q = round(req["targetValueCoins"] / x.price / req["quantityRoundTo"]) * req["quantityRoundTo"]
            q = max(req["quantityClamp"][0], min(req["quantityClamp"][1], q))
            vals.append(q * x.price * S2["tribeOrders"]["rewardRateVsPrice"])
        orders = 0.0 if d < 4 else week / 7 * _st.mean(vals) / members
        total = harvest + water + orders
        print(f"{d:>3}{lvl:>4}{plots:>5}{inc:>9,.0f}{harvest:>7,.0f}{water:>7,.0f}{orders:>9,.0f}{total:>8,.0f}{total/inc:>7.1%}")
    print(f"（帮收按 max(1, floor(产量×10%)) 单位 × 当日最高解锁作物售价 × 当日次数；帮浇按次数 × 10% × 单地块日均收入；"
          f"部落订单按每 {week} 单、2.2 倍、5 人分摊）")
    print(f"互助 XP 日上限 {S2['aid']['dailyXpCap']}，满 14 天累计上限 {S2['aid']['dailyXpCap']*14} XP")


# ===== 阶段 3（种兵 / 掠夺）—— 读取 config/stage3_config.json =====
import json as _json
from pathlib import Path as _Path

S3 = _json.loads((_Path(__file__).resolve().parent.parent / "config/stage3_config.json").read_text())
_CROP_NAME = {"wheat": "小麦", "carrot": "胡萝卜", "potato": "土豆",
              "corn": "玉米", "tomato": "番茄", "pumpkin": "南瓜"}
_BY_NAME = {c.name: c for c in CROPS}
BEST_NET_PER_HOUR = max((c.price * c.yield_ - c.seed) / (c.minutes / 60) for c in CROPS)
STORAGE_UNITS, STOCK_AVG_PRICE = 200, 170      # 仓库 200 格 × 均价，用于算掠夺基数


def _feed_value(t: dict) -> float:
    c = _BY_NAME[_CROP_NAME[t["feed"]["cropId"]]]
    return c.price * t["feed"]["qty"]


def _squad_cost(t: dict) -> float:
    return t["costCoins"] + _feed_value(t)


def s3_troop_table():
    print("\n== 表 J 兵种造价、训练与效率（阶段 3） ==")
    print(f"{'兵种':<10}{'时代':>3}{'定位':>5}{'金币':>7}{'饲料':>10}{'饲料值':>8}"
          f"{'总成本':>8}{'训练(分)':>9}{'战力':>6}{'币/战力':>8}{'战力/地块小时':>12}{'机会成本':>9}")
    for t in S3["troops"]:
        fv = _feed_value(t)
        total = t["costCoins"] + fv
        hours = t["trainSeconds"] / 3600
        print(f"{t['name']:<10}{t['era']:>3}{t['role']:>6}{t['costCoins']:>7}"
              f"{_CROP_NAME[t['feed']['cropId']]+'×'+str(t['feed']['qty']):>11}"
              f"{fv:>9.0f}{total:>8.0f}{t['trainSeconds']/60:>9.0f}{t['power']:>6}"
              f"{total / t['power']:>8.0f}{t['power'] / hours:>12.0f}{total + hours * BEST_NET_PER_HOUR:>9.0f}")
    print(f"（机会成本 = 总成本 + 训练小时 × 农场最优小时净利 {BEST_NET_PER_HOUR:.0f}）")


def s3_raid_table():
    print("\n== 表 K 掠夺结算（10 个近战兵为一队） ==")
    r = S3["raid"]
    stock = STORAGE_UNITS * STOCK_AVG_PRICE
    base = stock * (1 - r["protectedStockRatio"])
    print(f"假设目标仓库 {STORAGE_UNITS} 单位 × 均价 {STOCK_AVG_PRICE} = {stock:,.0f} 币，保护线 {r['protectedStockRatio']:.0%}，"
          f"可抢基数 {base:,.0f}")
    print(f"{'时代':>4}{'兵种':>8}{'小队成本':>9}{'战力':>7}{'场景':>12}{'P/D':>7}"
          f"{'结果':>6}{'掠夺':>8}{'兵损成本':>9}{'净收益':>8}{'文明点':>7}")
    for era in (1, 2, 3):
        t = [x for x in S3["troops"] if x["era"] == era and x["role"] == "melee"][0]
        cost = _squad_cost(t) * 10
        p = t["power"] * 10
        for name, d, wall in (("无守军", 0, 0), ("同战力", p, 0), ("同战力+墙Lv3", p, 3)):
            ratio = 99 if d == 0 else p / (d * (1 + r["wallBonusPerLevel"] * wall))
            tier = next((x for x in r["tiers"] if ratio >= x["minRatio"]), r["tiers"][-1])
            loot = base * tier["lootRatio"]
            loss = cost * tier["attackerLoss"]
            print(f"{era:>4}{t['name']:>8}{cost:>9,.0f}{p:>7}{name:>12}{ratio:>7.2f}"
                  f"{tier['name']:>6}{loot:>8,.0f}{loss:>9,.0f}{loot - loss:>8,.0f}"
                  f"{tier.get('civilizationPoints', 0):>7}")
        print()


def s3_era_table():
    p = Player()
    cum, rows = 0, []
    for d in range(1, 15):
        p.run_day(d)
        cum = p.earned
        rows.append((d, cum, p.level))
    print("\n== 表 L 时代推进（CP = 部落累计入库作物价值 / 100） ==")
    print(f"{'部落人数':>6}{'时代 II（5,000 CP）':>20}{'时代 III（25,000 CP）':>22}")
    for n in (1, 5, 10):
        d2 = d3 = ">D14"
        for d, c, _ in rows:
            if d2 == ">D14" and n * c / 100 >= 5000:
                d2 = f"D{d}"
            if d3 == ">D14" and n * c / 100 >= 25000:
                d3 = f"D{d}"
        print(f"{n:>6}{d2:>20}{d3:>22}")
    lv12 = next((d for d, _, lv in rows if lv >= 12), None)
    print(f"阶段 3 入场等级 Lv12 在基准玩家第 {lv12} 天达成；单兵营地块改造成本 "
          f"{S3['barracks']['convertCostCoins']:,} 币 + {S3['barracks']['convertSeconds']//60} 分钟")


if __name__ == "__main__":
    import sys as _sys
    if "--stage2" in _sys.argv:
        s2_impact()
        raise SystemExit
    if "--stage3" in _sys.argv:
        s3_troop_table(); s3_raid_table(); s3_era_table()
        raise SystemExit
    crop_table()
    level_table()
    land_table()
    offline_table()
    tutorial_table()
    simulate()
    theft_report()
    sensitivity()
