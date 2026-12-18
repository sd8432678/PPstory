#!/usr/bin/env python3
"""补验：守夜拦截消耗次数（blocked=true）与同部落 2124 不消耗（fixture e2e_steal2_*）。"""
import json
import os
import time
import uuid
from datetime import datetime

import requests

S = "http://150.158.110.58:8082"
OUT = "tests/api/reports/steal-blocked-2124-ff736ce.json"
RES = []


def rec(name, expected, actual, ok, detail=None):
    RES.append({"check": name, "expected": expected, "actual": actual, "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{name}: {actual}", flush=True)


def call(method, path, token=None, payload=None):
    h = {"Accept": "application/json", "Idempotency-Key": "sb-" + uuid.uuid4().hex}
    if token:
        h["Authorization"] = "Bearer " + token
    kw = {"headers": h, "timeout": 25}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    r = requests.request(method, S + path, **kw)
    try:
        b = r.json()
    except ValueError:
        b = {"_raw": r.text[:200]}
    return {"code": b.get("code"), "msg": b.get("msg", ""), "data": b.get("data")}


def login(dev, nick):
    d = call("POST", "/api/v1/auth/guest", None, {"device_id": dev, "nickname": nick})["data"]
    return d["token"], d["farm"]["player"]["id"]


def attempts(tok):
    return (call("GET", "/api/v1/farm", tok)["data"] or {}).get("steal_attempts") or {}


def main():
    tx, idx = login("e2e_steal2_x", "steal2x")
    tm, idm = login("e2e_steal2_m", "steal2m")
    tv, idv = login("e2e_steal2_v", "steal2v")
    rec("攻击号初始次数", "used=0 remaining=10", f"{attempts(tx)}",
        attempts(tx).get("used") == 0 and attempts(tx).get("remaining") == 10)

    # 同部落 2124，不消耗 M 的次数
    same = call("POST", f"/api/v1/farms/{idv}/steal", tm, {"plot_index": 0})
    m_after = attempts(tm)
    rec("同部落偷菜 2124", "code=2124，M used=0 remaining=10",
        f"code={same['code']} msg={same['msg']} M={m_after}",
        same["code"] == 2124 and m_after.get("used") == 0 and m_after.get("remaining") == 10)

    # 外部攻击号 X 偷 V，命中守夜拦截
    guard = (call("GET", f"/api/v1/farms/{idv}", tx)["data"] or {}).get("guard") or {}
    rec("受害者守夜生效", "active=true", f"{guard}", guard.get("active") is True)
    blocked_detail = None
    attempts_log = []
    for plot in range(10):
        r = call("POST", f"/api/v1/farms/{idv}/steal", tx, {"plot_index": plot})
        d = r["data"] or {}
        att = d.get("steal_attempts") or {}
        attempts_log.append((plot, r["code"], bool(d.get("blocked")), att.get("used"), att.get("remaining")))
        if r["code"] == 0 and d.get("blocked"):
            blocked_detail = {"plot": plot, "used": att.get("used"), "remaining": att.get("remaining"),
                              "loot": d.get("loot"), "keys": sorted(d.keys())}
            break
        if r["code"] == 0:
            time.sleep(5.2)
            continue
        break
    rec("命中守夜拦截 blocked=true", "至少 1 次 blocked",
        f"log={attempts_log} blocked={blocked_detail}", blocked_detail is not None)
    rec("拦截 loot=null", "loot 字段为 null", f"loot={blocked_detail and blocked_detail['loot']}",
        blocked_detail is not None and blocked_detail["loot"] is None)
    used = int((blocked_detail or {}).get("used") or 0)
    rec("拦截消耗次数", "used=尝试次数，remaining=10-used",
        f"used={used} remaining={(blocked_detail or {}).get('remaining')} 尝试={len(attempts_log)}",
        blocked_detail is not None and used == len(attempts_log)
        and int(blocked_detail["remaining"]) == 10 - used)
    x_farm = attempts(tx)
    rec("拦截后 /farm 次数一致", "used/remaining 与响应一致",
        f"farm={x_farm}", x_farm.get("used") == used and x_farm.get("remaining") == 10 - used)

    out = {"finished_at": datetime.now().isoformat(),
           "passed": sum(1 for x in RES if x["pass"]), "total": len(RES), "results": RES,
           "leftover": {"blocked": blocked_detail, "x_attempts": x_farm, "log": attempts_log,
                        "fixtures": {"x": idx, "m": idm, "v": idv}}}
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    json.dump(out, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
    print(f"{out['passed']}/{out['total']} passed", flush=True)
    return 0 if out["passed"] == out["total"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
