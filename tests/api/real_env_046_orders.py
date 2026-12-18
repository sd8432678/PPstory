#!/usr/bin/env python3
"""0.4.6 订单收尾：确认交付成功记录、分组结构、重复提交 1005。"""
import json
import uuid
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
DEVICE = "e2e_8iim11uh_046d1"
OUT = "tests/api/reports/real-env-0.4.6-orders.json"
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


def main():
    d = data(call("POST", "/api/v1/auth/guest", None,
                  {"device_id": DEVICE, "nickname": "D1"}))
    tok = d["token"]
    items = data(call("GET", "/api/v1/orders", tok)).get("items") or []
    completed = [o for o in items if o["status"] == "completed"]
    groups = {}
    for o in items:
        key = "+".join(sorted(r["item_id"] for r in o["requirements"]))
        groups[key] = groups.get(key, 0) + 1
    rec("订单交付成功记录", "completed>=1", f"completed={len(completed)}", len(completed) >= 1,
        {"completed": completed})
    rec("订单分组结构", "至少 wheat / carrot+wheat 两组",
        json.dumps(groups, ensure_ascii=False), len(groups) >= 2, {"groups": groups})
    if completed:
        oid = completed[0]["id"]
        r = call("POST", f"/api/v1/orders/{oid}/complete", tok, None)
        rec("已完成订单重复提交", "1005", f"{r['status']}/{code(r)}", code(r) == 1005,
            {"order": oid, "msg": (r["body"] or {}).get("msg")})
    else:
        rec("已完成订单重复提交", "有已完成订单", "无", False)

    call("POST", "/api/v1/auth/logout", tok)
    summary = {"device_id": DEVICE, "finished_at": datetime.now().isoformat(),
               "total": len(RES), "passed": sum(1 for x in RES if x["pass"]),
               "failed": sum(1 for x in RES if not x["pass"]),
               "groups": groups, "results": RES}
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(summary, fh, ensure_ascii=False, indent=2)
    print(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")


if __name__ == "__main__":
    main()
