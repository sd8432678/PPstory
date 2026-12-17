#!/usr/bin/env python3
"""0.4.2 收尾：用 D1 剩余订单补到 Lv3，验证第 7 块并发解锁。"""
import json
import uuid
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
DEVICE = "e2e_8iim11uh_042d2"
OUT = "tests/api/reports/real-env-0.4.2-unlock.json"
RES = []


def rec(check, expected, actual, ok, detail=None):
    RES.append({"check": check, "expected": expected, "actual": actual,
                "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{check}: {actual}")


def call(method, path, token=None, payload=None):
    h = {"Accept": "application/json"}
    if token:
        h["Authorization"] = "Bearer " + token
    kw = {"headers": h, "timeout": 20}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    kw["headers"]["Idempotency-Key"] = "e2e-" + uuid.uuid4().hex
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


def main():
    tok = data(call("POST", "/api/v1/auth/guest", None,
                     {"device_id": DEVICE, "nickname": "D1"})).get("token")
    p = data(call("GET", "/api/v1/profile", tok))
    print("start", p)
    done = []
    for _ in range(6):
        if p["level"] >= 3:
            break
        r = call("GET", "/api/v1/orders", tok)
        cand = next((o for o in data(r).get("items") or []
                     if o.get("status") == "open" and o.get("can_complete")), None)
        if not cand:
            break
        before = data(call("GET", "/api/v1/profile", tok))
        r = call("POST", f"/api/v1/orders/{cand['id']}/complete", tok, None)
        after = data(call("GET", "/api/v1/profile", tok))
        done.append({"id": cand["id"], "status": r["status"], "code": code(r),
                     "exp_before": before["exp"], "exp_after": after["exp"],
                     "coins_before": before["coins"], "coins_after": after["coins"]})
        p = after
        print("order", cand["id"], r["status"], code(r), "exp", p["exp"], "level", p["level"])

    rec("补单后达到 Lv3", "level>=3", f"level={p['level']} exp={p['exp']} coins={p['coins']}",
        p["level"] >= 3, {"orders": done})

    f = data(call("GET", "/api/v1/farm", tok))
    seventh = next((x for x in f["plots"] if x["index"] == 6), None)
    coins_before = p["coins"]
    keys = ["e2e-" + uuid.uuid4().hex for _ in range(2)]
    with ThreadPoolExecutor(max_workers=2) as pool:
        fs = [pool.submit(call, "POST", "/api/v1/farm/plots/6/unlock", tok, None) for _ in range(2)]
        pair = [x.result(timeout=30) for x in fs]
    codes = [code(x) for x in pair]
    after = data(call("GET", "/api/v1/profile", tok))
    f2 = data(call("GET", "/api/v1/farm", tok))
    p7 = next((x for x in f2["plots"] if x["index"] == 6), None)
    cost = (seventh or {}).get("unlock_cost")
    rec("第 7 块并发解锁", "1 次 200/0 + 1 次 1005",
        f"codes={codes} status={[x['status'] for x in pair]}",
        sum(1 for c in codes if c == 0) == 1 and sum(1 for c in codes if c == 1005) == 1,
        {"bodies": [x["body"] for x in pair]})
    rec("并发解锁金币扣减", f"只扣 {cost}",
        f"{coins_before}->{after['coins']}",
        cost is not None and coins_before - after["coins"] == cost,
        {"codes": codes})
    rec("第 7 块解锁后状态", "unlocked=true / plot_count=7",
        f"unlocked={p7.get('unlocked') if p7 else None} plot_count={after.get('plot_count')}",
        bool(p7 and p7.get("unlocked")) and after.get("plot_count") == 7,
        {"plot": p7, "profile": after})
    dup = call("POST", "/api/v1/farm/plots/6/unlock", tok, None)
    rec("重复解锁", "再次解锁返回 1005", f"code={code(dup)}", code(dup) == 1005)

    call("POST", "/api/v1/auth/logout", tok)
    summary = {"device_id": DEVICE, "finished_at": datetime.now().isoformat(),
               "total": len(RES), "passed": sum(1 for x in RES if x["pass"]),
               "failed": sum(1 for x in RES if not x["pass"]),
               "orders": done, "results": RES}
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(summary, fh, ensure_ascii=False, indent=2)
    print(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")


if __name__ == "__main__":
    main()
