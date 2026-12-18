#!/usr/bin/env python3
"""D1–D3 长周期观测：只读快照 + 固定每日例行。

两种用法：
  python3 tests/api/long_cycle_d1_d3.py --once
      只读快照（GET profile/farm/newbie/orders），不改任何游戏状态，不追加日曲线。
      用于验证输出格式、临时查看当天状态。

  python3 tests/api/long_cycle_d1_d3.py --routine
      执行 account.json 里定义的「当日例行操作」（播种→收获→交付订单→出售超出保留量），
      收尾快照追加到 tests/api/reports/long-cycle-d1-d3.jsonl。每天 10:00 由定时任务执行。

账号与口径来自 tests/api/long_cycle/account.json（不含 token / 密码）。
依赖：Python 3.10+、requests。
环境变量：PPSTORY_BASE（默认 http://150.158.110.58:8080，沙箱内可指向本地隧道）。
"""
import argparse
import json
import sys
import time
import uuid
from datetime import datetime, date
from pathlib import Path

import requests

HERE = Path(__file__).resolve().parent
CONFIG = HERE / "long_cycle" / "account.json"
REPORT_DIR = HERE / "reports" / "long_cycle"
JSONL = HERE / "reports" / "long-cycle-d1-d3.jsonl"
BASE = "http://150.158.110.58:8080"
TIMEOUT = 20


def load_config():
    with open(CONFIG, encoding="utf-8") as fh:
        return json.load(fh)


def call(method, path, token=None, payload=None, retries=2):
    headers = {"Accept": "application/json", "Idempotency-Key": "lc-" + uuid.uuid4().hex}
    if token:
        headers["Authorization"] = "Bearer " + token
    kwargs = {"headers": headers, "timeout": TIMEOUT}
    if payload is not None:
        headers["Content-Type"] = "application/json"
        kwargs["json"] = payload
    last = None
    for _ in range(retries + 1):
        try:
            r = requests.request(method, BASE + path, **kwargs)
            try:
                return r.json()
            except ValueError:
                return {"code": -1, "msg": f"HTTP {r.status_code} 非 JSON", "_raw": r.text[:200]}
        except requests.RequestException as exc:
            last = exc
            time.sleep(2)
    return {"code": -1, "msg": f"请求异常：{last}"}


def data(resp):
    return (resp or {}).get("data") or {}


def inventory(farm_data):
    return {i.get("item_id"): int(i.get("qty", 0)) for i in farm_data.get("inventory") or []}


def compute_day(cfg):
    start = date.fromisoformat(cfg["account"]["baseline_day"])
    return (date.today() - start).days + 1


def collect(token, day, kind):
    """只读采集：不产生任何写操作。"""
    prof = data(call("GET", "/api/v1/profile", token))
    farm = data(call("GET", "/api/v1/farm", token))
    newbie = data(call("GET", "/api/v1/newbie", token))
    orders = data(call("GET", "/api/v1/orders", token)).get("items") or []
    inv = inventory(farm)
    plots = farm.get("plots") or []
    row = {
        "day": day,
        "at": datetime.now().isoformat(timespec="seconds"),
        "kind": kind,
        "level": prof.get("level"),
        "exp": prof.get("exp"),
        "coins": prof.get("coins"),
        "plot_count": prof.get("plot_count"),
        "unlocked_plots": sum(1 for p in plots if p.get("unlocked")),
        "planted_plots": sum(1 for p in plots if p.get("state") in ("growing", "ripe")),
        "wheat_seed": inv.get("wheat_seed", 0),
        "carrot_seed": inv.get("carrot_seed", 0),
        "wheat": inv.get("wheat", 0),
        "carrot": inv.get("carrot", 0),
        "newbie_completed": newbie.get("completed_steps"),
        "newbie_xp": newbie.get("granted_xp"),
        "newbie_coins": newbie.get("granted_coins"),
        "open_orders": sum(1 for o in orders if o.get("status") == "open"),
        "expiring_soon_orders": sum(1 for o in orders if o.get("expiring_soon")),
        "order_total": len(orders),
    }
    return row


def snapshot_once(day, record=False):
    cfg = load_config()
    acct = cfg["account"]
    login = data(call("POST", "/api/v1/auth/guest", None,
                      {"device_id": acct["device_id"], "nickname": acct["nickname"]}))
    token = login.get("token")
    if not token:
        print(json.dumps({"ok": False, "msg": "登录失败", "login": login}, ensure_ascii=False))
        return 1
    row = collect(token, day, "readonly")
    row["account_id"] = (login.get("farm") or {}).get("player", {}).get("id") or acct["account_id"]
    REPORT_DIR.mkdir(parents=True, exist_ok=True)
    (REPORT_DIR / "readonly-snapshot.json").write_text(
        json.dumps(row, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    if record:
        JSONL.parent.mkdir(parents=True, exist_ok=True)
        with open(JSONL, "a", encoding="utf-8") as fh:
            fh.write(json.dumps(row, ensure_ascii=False) + "\n")
    print(json.dumps(row, ensure_ascii=False))
    return 0


def meet(requirements, inv):
    return all(inv.get(r.get("item_id"), 0) >= int(r.get("qty", 0)) for r in requirements)


def run_routine(day):
    cfg = load_config()
    acct = cfg["account"]
    counts = cfg["daily_routine"]["counts"]
    errors = []
    harvested, completed, sold = [], [], []

    login = data(call("POST", "/api/v1/auth/guest", None,
                      {"device_id": acct["device_id"], "nickname": acct["nickname"]}))
    token = login.get("token")
    if not token:
        print(json.dumps({"ok": False, "msg": "登录失败", "login": login}, ensure_ascii=False))
        return 1
    before = collect(token, day, "routine_before")

    def reload_farm():
        return data(call("GET", "/api/v1/farm", token))

    farm = reload_farm()
    level = int((data(call("GET", "/api/v1/profile", token)) or {}).get("level") or 1)
    planted = []
    for plot in sorted(farm.get("plots") or [], key=lambda p: int(p.get("index", 0))):
        idx = int(plot.get("index", 0))
        if len(planted) >= counts.get("plant_max_plots", 8):
            break
        if not plot.get("unlocked") or plot.get("state") != "empty":
            continue
        inv = inventory(farm)
        crop = None
        if inv.get("wheat_seed", 0) > 0:
            crop = "wheat"
        elif level >= 2 and inv.get("carrot_seed", 0) > 0:
            crop = "carrot"
        if crop is None:
            break
        res = call("POST", f"/api/v1/farm/plots/{idx}/plant", token, {"crop_id": crop})
        if res.get("code") == 0:
            planted.append(idx)
            farm = reload_farm()
        else:
            errors.append({"step": "plant", "plot": idx, "crop": crop,
                           "code": res.get("code"), "msg": res.get("msg")})

    if planted:
        deadline = time.time() + 900
        farm = reload_farm()
        while time.time() < deadline:
            ripe = [int(p["index"]) for p in farm.get("plots") or []
                    if int(p.get("index", -1)) in planted and p.get("state") == "ripe"]
            for idx in sorted(ripe):
                res = call("POST", f"/api/v1/farm/plots/{idx}/harvest", token)
                if res.get("code") == 0:
                    harvested.append({"plot": idx, "result": res.get("data")})
                else:
                    errors.append({"step": "harvest", "plot": idx,
                                   "code": res.get("code"), "msg": res.get("msg")})
            if len(harvested) >= len(planted):
                break
            time.sleep(5)
            farm = reload_farm()

    farm = reload_farm()
    inv = inventory(farm)
    orders = data(call("GET", "/api/v1/orders", token)).get("items") or []
    candidates = [o for o in orders
                  if o.get("status") == "open" and meet(o.get("requirements") or [], inv)]
    candidates.sort(key=lambda o: int(o.get("reward_coins", 0)), reverse=True)
    for order in candidates[: counts.get("orders_max_per_day", 3)]:
        res = call("POST", f"/api/v1/orders/{order['id']}/complete", token)
        if res.get("code") == 0:
            completed.append({"order_id": order["id"],
                              "reward_coins": order.get("reward_coins"),
                              "reward_exp": order.get("reward_exp")})
            inv = inventory(reload_farm())
        else:
            errors.append({"step": "order", "order_id": order["id"],
                           "code": res.get("code"), "msg": res.get("msg")})

    farm = reload_farm()
    inv = inventory(farm)
    for item_id, qty in sorted(inv.items()):
        if item_id.endswith("_seed") or qty <= 0:
            continue
        keep = counts.get("keep_wheat", 12) if item_id == "wheat" else 0
        sell_qty = qty - keep
        if sell_qty <= 0:
            continue
        res = call("POST", "/api/v1/warehouse/sell", token,
                   {"item_id": item_id, "qty": sell_qty})
        if res.get("code") == 0:
            sold.append({"item_id": item_id, "qty": sell_qty, "result": res.get("data")})
        else:
            errors.append({"step": "sell", "item_id": item_id, "qty": sell_qty,
                           "code": res.get("code"), "msg": res.get("msg")})

    after = collect(token, day, "routine_after")
    after.update({
        "harvested": harvested,
        "orders_completed": completed,
        "sold": sold,
        "order_income": sum(int(c.get("reward_coins") or 0) for c in completed),
        "sell_income": sum(int((s.get("result") or {}).get("coins_gained") or 0) for s in sold),
        "coins_delta": (int(after.get("coins") or 0) - int(before.get("coins") or 0)),
        "errors": errors,
    })
    REPORT_DIR.mkdir(parents=True, exist_ok=True)
    (REPORT_DIR / f"day{day}-routine.json").write_text(
        json.dumps(after, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    JSONL.parent.mkdir(parents=True, exist_ok=True)
    with open(JSONL, "a", encoding="utf-8") as fh:
        fh.write(json.dumps(after, ensure_ascii=False) + "\n")
    print(json.dumps(after, ensure_ascii=False))
    return 0 if not errors else 2


def main():
    global BASE
    ap = argparse.ArgumentParser(description="D1–D3 长周期快照 / 每日例行")
    ap.add_argument("--once", action="store_true", help="只读快照，不改游戏状态")
    ap.add_argument("--routine", action="store_true", help="执行每日例行并追加日曲线")
    ap.add_argument("--day", type=int, help="覆盖天数（默认按 baseline_day 计算）")
    ap.add_argument("--record", action="store_true", help="--once 时也追加到日曲线（默认不追加）")
    ap.add_argument("--base", help="服务端地址，默认取 PPSTORY_BASE 或线上 8080")
    args = ap.parse_args()
    import os
    BASE = args.base or os.environ.get("PPSTORY_BASE") or BASE
    cfg = load_config()
    day = args.day or compute_day(cfg)
    if args.routine:
        return run_routine(day)
    return snapshot_once(day, record=args.record)


if __name__ == "__main__":
    sys.exit(main())
