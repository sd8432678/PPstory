#!/usr/bin/env python3
"""0.4.6 并发交付同一订单 + 订单 TTL 结构检查。"""
import json
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
DEVICE = "e2e_8iim11uh_046c1"
OUT = "tests/api/reports/real-env-0.4.6-concurrent-order.json"
RES = []


def rec(check, expected, actual, ok, detail=None):
    RES.append({"check": check, "expected": expected, "actual": actual,
                "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{check}: {actual}")


def call(method, path, token=None, payload=None):
    h = {"Accept": "application/json"}
    if token:
        h["Authorization"] = "Bearer " + token
    h["Idempotency-Key"] = "e2e-" + uuid.uuid4().hex
    kw = {"headers": h, "timeout": 20}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    r = requests.request(method, BASE + path, **kw)
    try:
        b = r.json()
    except ValueError:
        b = {"_raw": r.text[:200]}
    return {"status": r.status_code, "body": b}


def code(r):
    return (r["body"] or {}).get("code")


def data(r):
    return (r["body"] or {}).get("data") or {}


def profile(tok):
    return data(call("GET", "/api/v1/profile", tok))


def farm(tok):
    return data(call("GET", "/api/v1/farm", tok))


def inv(tok):
    return {i["item_id"]: i["qty"] for i in farm(tok).get("inventory") or []}


def main():
    d = data(call("POST", "/api/v1/auth/guest", None,
                  {"device_id": DEVICE, "nickname": "C1"}))
    tok = d["token"]
    f = farm(tok)
    plots = [x["index"] for x in f["plots"] if x["unlocked"]][:6]
    for i in plots:
        call("POST", f"/api/v1/farm/plots/{i}/plant", tok, {"crop_id": "wheat"})
    time.sleep(125)
    for i in plots:
        call("POST", f"/api/v1/farm/plots/{i}/harvest", tok)

    items = data(call("GET", "/api/v1/orders", tok)).get("items") or []
    order = next((o for o in items if o.get("can_complete")), None)
    if not order:
        rec("并发交付前置", "有可交付首单", "无", False)
        return
    before_p = profile(tok)
    before_i = inv(tok)
    req = sum(r["qty"] for r in order["requirements"])

    def complete(_):
        return call("POST", f"/api/v1/orders/{order['id']}/complete", tok, None)

    with ThreadPoolExecutor(max_workers=2) as pool:
        pair = [x.result() for x in [pool.submit(complete, 0), pool.submit(complete, 1)]]
    codes = [code(x) for x in pair]
    after_p = profile(tok)
    after_i = inv(tok)
    after_orders = data(call("GET", "/api/v1/orders", tok)).get("items") or []
    od = next((o for o in after_orders if o["id"] == order["id"]), {})
    rec("并发交付同单", "1 次 200/0 + 1 次 1005",
        f"codes={codes} status={[x['status'] for x in pair]}",
        sum(1 for c in codes if c == 0) == 1 and sum(1 for c in codes if c == 1005) == 1,
        {"bodies": [x["body"] for x in pair]})
    rec("并发交付幂等效果", "需求物品只扣一次，金币/经验只发一次",
        f"inv {before_i.get('wheat')}->{after_i.get('wheat')} "
        f"coins {before_p['coins']}->{after_p['coins']} exp {before_p['exp']}->{after_p['exp']}",
        before_i.get("wheat", 0) - after_i.get("wheat", 0) == req
        and after_p["coins"] - before_p["coins"] == order["reward_coins"]
        and od.get("status") == "completed",
        {"requirements": order["requirements"], "reward_coins": order["reward_coins"],
         "reward_exp": order.get("reward_exp")})

    first = next((o for o in after_orders if o.get("expires_at") == 0), None)
    normal = [o for o in after_orders if o.get("expires_at", 0) > 0]
    ttl_ok = all(abs((o["expires_at"] - o["created_at"]) - 86400000) < 5000 for o in normal[:3])
    rec("订单 TTL 结构", "首单 expires_at=0；其余 24h",
        f"first_zero={bool(first)} normal={len(normal)} ttl_ok={ttl_ok}",
        bool(first) and (not normal or ttl_ok), {"normal": normal[:3]})

    call("POST", "/api/v1/auth/logout", tok)
    summary = {"device_id": DEVICE, "finished_at": datetime.now().isoformat(),
               "total": len(RES), "passed": sum(1 for x in RES if x["pass"]),
               "failed": sum(1 for x in RES if not x["pass"]), "results": RES}
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(summary, fh, ensure_ascii=False, indent=2)
    print(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")


if __name__ == "__main__":
    main()
