#!/usr/bin/env python3
"""复核 0.4.x 仓库出售接口：卖 5 小麦、超库存、卖种子。"""
import json
import uuid
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
DEVICE = "e2e_8iim11uh_042d2"
OUT = "tests/api/reports/real-env-sell-check.json"
RES = []


def rec(check, expected, actual, ok, detail=None):
    RES.append({"check": check, "expected": expected, "actual": actual,
                "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{check}: {actual}")


def call(method, path, token, payload=None):
    h = {"Accept": "application/json",
         "Idempotency-Key": "e2e-" + uuid.uuid4().hex}
    if token:
        h["Authorization"] = "Bearer " + token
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


def data(r):
    return (r["body"] or {}).get("data") or {}


def code(r):
    return (r["body"] or {}).get("code")


def snap(tok):
    p = data(call("GET", "/api/v1/profile", tok))
    f = data(call("GET", "/api/v1/farm", tok))
    return p, {i["item_id"]: i["qty"] for i in f.get("inventory") or []}


def main():
    tok = data(call("POST", "/api/v1/auth/guest", None,
                    {"device_id": DEVICE, "nickname": "D1"})).get("token")
    p0, inv0 = snap(tok)
    print("before", p0["coins"], inv0)

    r = call("POST", "/api/v1/warehouse/sell", tok, {"item_id": "wheat", "qty": 5})
    p1, inv1 = snap(tok)
    rec("卖 5 小麦", "HTTP 200/code=0，金币 +15，小麦 -5",
        f"{r['status']}/{code(r)} coins {p0['coins']}->{p1['coins']} "
        f"wheat {inv0.get('wheat', 0)}->{inv1.get('wheat', 0)}",
        r["status"] == 200 and code(r) == 0
        and p1["coins"] - p0["coins"] == 15
        and inv0.get("wheat", 0) - inv1.get("wheat", 0) == 5,
        {"msg": (r["body"] or {}).get("msg")})

    r2 = call("POST", "/api/v1/warehouse/sell", tok, {"item_id": "wheat", "qty": 99999})
    p2, inv2 = snap(tok)
    rec("超库存出售", "HTTP 400/code=1006，金币与库存不变",
        f"{r2['status']}/{code(r2)} coins {p1['coins']}->{p2['coins']}",
        r2["status"] == 400 and code(r2) == 1006
        and p2["coins"] == p1["coins"] and inv2 == inv1,
        {"msg": (r2["body"] or {}).get("msg")})

    r3 = call("POST", "/api/v1/warehouse/sell", tok, {"item_id": "wheat_seed", "qty": 1})
    p3, inv3 = snap(tok)
    rec("出售种子", "HTTP 400/code=1001，金币与库存不变",
        f"{r3['status']}/{code(r3)} coins {p2['coins']}->{p3['coins']}",
        r3["status"] == 400 and code(r3) == 1001
        and p3["coins"] == p2["coins"] and inv3 == inv2,
        {"msg": (r3["body"] or {}).get("msg")})

    call("POST", "/api/v1/auth/logout", tok)
    summary = {"device_id": DEVICE, "finished_at": datetime.now().isoformat(),
               "total": len(RES), "passed": sum(1 for x in RES if x["pass"]),
               "failed": sum(1 for x in RES if not x["pass"]), "results": RES}
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(summary, fh, ensure_ascii=False, indent=2)
    print(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")


if __name__ == "__main__":
    main()
