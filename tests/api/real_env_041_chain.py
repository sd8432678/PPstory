#!/usr/bin/env python3
"""0.4.1 新手链收尾校验：复用 D1 账号，完成 q7 并核对服务端 7 步链。"""
import json
import time
import uuid
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
DEVICE = "e2e_8iim11uh_174143n"
OUT = "tests/api/reports/real-env-0.4.1-chain.json"
RES = []


def rec(check, expected, actual, ok, detail=None):
    RES.append({"check": check, "expected": expected, "actual": actual,
                "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{check}: {actual}")


def call(method, path, token, payload=None):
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


def login():
    r = call("POST", "/api/v1/auth/guest", None,
             {"device_id": DEVICE, "nickname": "D1"})
    return data(r).get("token")


def main():
    tok = login()
    n = data(call("GET", "/api/v1/newbie", tok))
    steps = {s["id"]: s for s in n.get("steps") or []}
    print("before:", n.get("completed_steps"), [(k, v["progress"], v["done"]) for k, v in steps.items()])

    q7 = steps.get("q7_plant_carrot") or {}
    if not q7.get("done"):
        f = data(call("GET", "/api/v1/farm", tok))
        empty = next((p["index"] for p in f.get("plots") or []
                      if p["unlocked"] and p["state"] == "empty"), None)
        if empty is not None:
            r = call("POST", f"/api/v1/farm/plots/{empty}/plant", tok, {"crop_id": "carrot"})
            print("plant carrot", empty, r["status"], code(r), (r["body"] or {}).get("msg"))
            time.sleep(1)
            n = data(call("GET", "/api/v1/newbie", tok))
            steps = {s["id"]: s for s in n.get("steps") or []}

    p = data(call("GET", "/api/v1/profile", tok))
    rec("新手链 7 步完成", "completed_steps=7", f"{n.get('completed_steps')}/{n.get('total_steps')}",
        n.get("completed_steps") == 7 and n.get("total_steps") == 7,
        {"steps": n.get("steps"), "granted_xp": n.get("granted_xp"), "total_xp": n.get("total_xp")})
    rec("新手链经验发放", "granted_xp=300", str(n.get("granted_xp")),
        n.get("granted_xp") == 300, {"profile": p})
    missing = [k for k, v in steps.items() if not v.get("done")]
    rec("新手链各步状态", "q1..q7 全部 done", f"未完成={missing or '无'}",
        not missing, {"steps": n.get("steps")})
    rec("D1 等级", "level>=2", f"level={p.get('level')} exp={p.get('exp')} coins={p.get('coins')}",
        (p.get("level") or 0) >= 2, {"profile": p})

    call("POST", "/api/v1/auth/logout", tok)
    summary = {"device_id": DEVICE, "finished_at": datetime.now().isoformat(),
               "total": len(RES), "passed": sum(1 for x in RES if x["pass"]),
               "failed": sum(1 for x in RES if not x["pass"]),
               "newbie": n, "profile": p, "results": RES}
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(summary, fh, ensure_ascii=False, indent=2)
    print(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")


if __name__ == "__main__":
    main()
