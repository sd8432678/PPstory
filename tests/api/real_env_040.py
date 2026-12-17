#!/usr/bin/env python3
"""0.4.0 真实环境复测：复用既有 3 个测试账号，不创建新账号。

覆盖：版本、6 作物、16 级表、等级/经验一致性、解锁门槛一致性、
7 号地解锁、订单可完成性、并发解锁可达性。
"""
import json
import time
import uuid
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
PREFIX = "e2e_8iim11uh_174143"
ACCOUNTS = [("a", "E2E-A"), ("v", "E2E-V"), ("t", "E2E-T")]
OUT = "tests/api/reports/real-env-0.4.0.json"
RESULTS = []


def rec(check, expected, actual, ok, detail=None):
    RESULTS.append({"check": check, "expected": expected, "actual": actual,
                    "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{check}: {actual}")


def call(method, path, token=None, payload=None, key=None):
    h = {"Accept": "application/json"}
    if token:
        h["Authorization"] = "Bearer " + token
    kw = {"headers": h, "timeout": 15}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    if key:
        h["Idempotency-Key"] = key
    r = requests.request(method, BASE + path, **kw)
    try:
        b = r.json()
    except ValueError:
        b = {"_raw": r.text[:200]}
    return {"status": r.status_code, "body": b,
            "replayed": r.headers.get("Idempotent-Replayed") == "true"}


def code(r):
    return (r["body"] or {}).get("code")


def data(r):
    return (r["body"] or {}).get("data") or {}


def expected_level(levels, exp):
    got = 1
    for lv in levels:
        if exp >= lv["cumulative_xp"]:
            got = lv["level"]
    return got


def main():
    health = requests.get(BASE + "/healthz", timeout=10)
    hb = health.json()
    rec("健康检查版本", "0.4.0", f"{health.status_code} / {hb.get('data', {}).get('version')}",
        health.status_code == 200 and hb.get("data", {}).get("version") == "0.4.0", hb)

    catalog = data(call("GET", "/api/v1/catalog"))
    rules = catalog.get("rules") or {}
    crops = catalog.get("crops") or []
    levels = rules.get("levels") or []
    rec("作物数量", "6 种", f"{len(crops)} 种: " + ",".join(c["id"] for c in crops),
        len(crops) == 6, {"crops": crops})
    expected_crops = {"wheat": 1, "carrot": 2, "potato": 4, "corn": 6, "tomato": 9, "pumpkin": 12}
    actual_crops = {c["id"]: c["unlock_level"] for c in crops}
    rec("作物解锁门槛", json.dumps(expected_crops, sort_keys=True),
        json.dumps(actual_crops, sort_keys=True), actual_crops == expected_crops)
    rec("等级表 16 级", "16 级且 cumulative_xp 单调递增", f"{len(levels)} 级",
        len(levels) == 16 and all(
            levels[i]["cumulative_xp"] < levels[i + 1]["cumulative_xp"] for i in range(len(levels) - 1)),
        {"first": levels[:3], "last": levels[-1]})

    sessions = {}
    for suffix, nick in ACCOUNTS:
        login = call("POST", "/api/v1/auth/guest",
                     payload={"device_id": PREFIX + suffix, "nickname": nick})
        token = data(login).get("token")
        sessions[suffix] = {"token": token, "device_id": PREFIX + suffix}
        prof = data(call("GET", "/api/v1/profile", token))
        farm = data(call("GET", "/api/v1/farm", token))
        orders = data(call("GET", "/api/v1/orders", token)).get("items") or []
        sessions[suffix].update({"profile": prof, "farm": farm, "orders": orders})
        want = expected_level(levels, prof["exp"])
        rec(f"等级与经验[{suffix}]", f"exp={prof['exp']} -> level={want}",
            f"level={prof['level']} exp={prof['exp']}",
            prof["level"] == want,
            {"id": prof["id"], "catalog_cumulative_xp": [x["cumulative_xp"] for x in levels[:5]]})

    a = sessions["a"]
    farm = a["farm"]
    locked = [p for p in farm["plots"] if not p["unlocked"]]
    rules_unlock = {r["index"]: r for r in rules.get("plot_unlocks") or []}
    mismatches = []
    cap_mismatches = []
    for p in locked:
        rule = rules_unlock.get(p["index"] + 1)
        if not rule:
            mismatches.append({"index": p["index"], "missing_rule": True})
            continue
        if p.get("required_level") != rule["unlock_level"] or p.get("unlock_cost") != rule["price"]:
            mismatches.append({"index": p["index"], "plot": [p.get("required_level"), p.get("unlock_cost")],
                               "rule": [rule["unlock_level"], rule["price"]]})
        cap = next((x["plot_cap"] for x in levels if x["level"] == rule["unlock_level"]), None)
        if cap is None or cap < p["index"] + 1:
            cap_mismatches.append({"index": p["index"], "unlock_level": rule["unlock_level"],
                                   "plot_cap": cap})
    rec("解锁门槛一致性（18 块）", "农场 required_level/price 与 rules.plot_unlocks 完全一致",
        f"mismatch={len(mismatches)} cap_mismatch={len(cap_mismatches)}",
        not mismatches and not cap_mismatches,
        {"mismatches": mismatches, "cap_mismatches": cap_mismatches})

    # 7 号地（index=6）解锁实测
    seventh = next((p for p in locked if p["index"] == 6), None)
    prof_a = a["profile"]
    unlock_a = call("POST", "/api/v1/farm/plots/6/unlock", a["token"], None,
                    "e2e-" + uuid.uuid4().hex)
    rec("7 号地解锁", "level>=3 且 coins>=300 时成功",
        f"level={prof_a['level']} coins={prof_a['coins']} need={seventh.get('required_level') if seventh else '?'}"
        f" -> {unlock_a['status']}/{code(unlock_a)}",
        code(unlock_a) == 0,
        {"plot": seventh, "msg": (unlock_a["body"] or {}).get("msg")})

    # 并发解锁当前是否可达
    eligible = []
    for suffix, s in sessions.items():
        p = s["profile"]
        if seventh and p["level"] >= seventh["required_level"] and p["coins"] >= seventh["unlock_cost"]:
            eligible.append(suffix)
    rec("并发解锁可达性", "至少 1 个账号满足 level/coins 前置",
        f"eligible={eligible or '无'}",
        bool(eligible),
        {"accounts": {k: {"level": v["profile"]["level"], "coins": v["profile"]["coins"]}
                      for k, v in sessions.items()},
         "need_level": seventh.get("required_level") if seventh else None,
         "cost": seventh.get("unlock_cost") if seventh else None})

    # 订单可完成性：初始种子只有 wheat/carrot，其余作物无获取途径
    seed_items = {"wheat": "wheat_seed", "carrot": "carrot_seed"}
    all_orders = []
    for suffix, s in sessions.items():
        inv = {i["item_id"]: i["qty"] for i in s["farm"].get("inventory") or []}
        for o in s["orders"]:
            if o["status"] != "open":
                continue
            missing = []
            for req in o["requirements"]:
                item = req["item_id"]
                if inv.get(item, 0) >= req["qty"]:
                    continue
                if item in seed_items and inv.get(seed_items[item], 0) > 0:
                    continue
                missing.append(f"{item}x{req['qty']}")
            all_orders.append({"account": suffix, "order": o["id"], "missing": missing,
                               "requirements": o["requirements"]})
    feasible = [o for o in all_orders if not o["missing"]]
    rec("订单可完成性", "所有 open 订单需求均可通过现有种子/库存满足",
        f"open={len(all_orders)} 可完成={len(feasible)} 缺料={len(all_orders) - len(feasible)}",
        len(feasible) == len(all_orders),
        {"orders": all_orders})

    # 实测：T 完成一单 carrot+wheat（可完成），A 缺料单返回 1006
    t = sessions["t"]
    t_inv = {i["item_id"]: i["qty"] for i in t["farm"].get("inventory") or []}
    target_order = next((o for o in t["orders"]
                         if o["status"] == "open"
                         and all(r["item_id"] in ("wheat", "carrot") for r in o["requirements"])
                         and t_inv.get("carrot_seed", 0) > 0), None)
    completed = None
    if target_order:
        empty = [p["index"] for p in t["farm"]["plots"]
                 if p["unlocked"] and p["state"] == "empty"][:4]
        for idx in empty:
            call("POST", f"/api/v1/farm/plots/{idx}/plant", t["token"],
                 {"crop_id": "carrot"}, "e2e-" + uuid.uuid4().hex)
        time.sleep(46)
        for idx in empty:
            call("POST", f"/api/v1/farm/plots/{idx}/harvest", t["token"], None,
                 "e2e-" + uuid.uuid4().hex)
        complete = call("POST", f"/api/v1/orders/{target_order['id']}/complete", t["token"], None,
                        "e2e-" + uuid.uuid4().hex)
        after = data(call("GET", "/api/v1/orders", t["token"]))
        completed = {"order": target_order["id"], "code": code(complete),
                     "reward": target_order["reward_coins"],
                     "status": complete["status"],
                     "open_after": sum(1 for x in after.get("items") or [] if x["status"] == "open"),
                     "msg": (complete["body"] or {}).get("msg")}
    rec("订单交付实测（carrot+wheat）", "200/0 且 completed、待接订单补回 3",
        json.dumps(completed, ensure_ascii=False),
        bool(completed) and completed["code"] == 0 and completed["open_after"] == 3)

    # A 缺料订单交付
    a_order = next((o for o in a["orders"] if o["status"] == "open"), None)
    before = data(call("GET", "/api/v1/profile", a["token"]))
    insufficient = call("POST", f"/api/v1/orders/{a_order['id']}/complete", a["token"], None,
                        "e2e-" + uuid.uuid4().hex) if a_order else None
    after = data(call("GET", "/api/v1/profile", a["token"]))
    rec("订单缺料交付", "400/1006 且金币不变",
        f"{insufficient['status']}/{code(insufficient)} coins {before['coins']}->{after['coins']}"
        if insufficient else "无 open 订单",
        bool(insufficient) and insufficient["status"] == 400 and code(insufficient) == 1006
        and before["coins"] == after["coins"],
        {"order": a_order, "msg": (insufficient["body"] or {}).get("msg") if insufficient else None})

    logout = {}
    for suffix, s in sessions.items():
        r = call("POST", "/api/v1/auth/logout", s["token"])
        logout[suffix] = {"status": r["status"], "code": code(r)}

    summary = {
        "base": BASE, "version": hb.get("data", {}).get("version"),
        "finished_at": datetime.now().isoformat(),
        "accounts_reused": [s["device_id"] for s in sessions.values()],
        "new_accounts_created": 0,
        "total": len(RESULTS),
        "passed": sum(1 for x in RESULTS if x["pass"]),
        "failed": sum(1 for x in RESULTS if not x["pass"]),
        "logout": logout,
        "results": RESULTS,
    }
    with open(OUT, "w", encoding="utf-8") as f:
        json.dump(summary, f, ensure_ascii=False, indent=2)
    print(f"\n{summary['passed']}/{summary['total']} passed; evidence={OUT}")


if __name__ == "__main__":
    main()
