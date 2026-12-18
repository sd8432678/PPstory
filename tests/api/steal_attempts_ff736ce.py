#!/usr/bin/env python3
"""偷菜每日次数 steal_attempts 契约复验（staging 8082，0.6.0-stage2b / ff736ce）。

覆盖：/farm 与 /farms/{id} 的 steal_attempts、resets_at 为下一个 04:00、
第 11 次 1007（每日上限，带 data）、5 秒冷却 1007（无 data）、非法地块不计数。
同部落 2124 与 blocked 消耗次数需要 Lv3 部落+守夜目标，另附说明。
"""
import json
import os
import time
import uuid
from datetime import datetime, timedelta, timezone

import requests

S = "http://150.158.110.58:8082"
OUT = "tests/api/reports/steal-attempts-ff736ce.json"
TZ = timezone(timedelta(hours=8))
RES = []


def rec(name, expected, actual, ok, detail=None):
    RES.append({"check": name, "expected": expected, "actual": actual, "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{name}: {actual}", flush=True)


def call(method, path, token=None, payload=None):
    h = {"Accept": "application/json", "Idempotency-Key": "sa-" + uuid.uuid4().hex}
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
    return {"code": b.get("code"), "msg": b.get("msg", ""),
            "data": b.get("data"), "server_time": b.get("server_time")}


def login(dev, nick=None):
    d = call("POST", "/api/v1/auth/guest", None,
             {"device_id": dev, "nickname": (nick or dev)[-16:]})["data"]
    return d["token"], d["farm"]["player"]["id"]


def farm(tok):
    return call("GET", "/api/v1/farm", tok)["data"]


def plant_all(tok, crop="wheat", n=6):
    done = []
    for p in sorted(farm(tok)["plots"], key=lambda x: x["index"]):
        if len(done) >= n:
            break
        if p.get("unlocked") and p.get("state") == "empty":
            if call("POST", f"/api/v1/farm/plots/{p['index']}/plant", tok, {"crop_id": crop})["code"] == 0:
                done.append(p["index"])
    return done


def expect_reset(now_s):
    t = datetime.fromtimestamp(now_s, TZ)
    target = t.replace(hour=4, minute=0, second=0, microsecond=0)
    if t >= target:
        target += timedelta(days=1)
    return int(target.timestamp() * 1000)


def main():
    ts = datetime.now().strftime("%H%M%S")
    ta, ida = login(f"e2e_steal_atta_{ts}", "atta")
    tb, idb = login(f"e2e_steal_vb_{ts}", "vb")
    tc, idc = login(f"e2e_steal_vc_{ts}", "vc")
    health = call("GET", "/healthz")["data"]
    rec("部署版本", "0.6.0-stage2b / ff736ce", f"{health.get('version')} / {health.get('revision')}",
        health.get("revision") == "ff736ce")

    pb, pc = plant_all(tb), plant_all(tc)
    time.sleep(125)

    fa = farm(ta)
    sa = fa.get("steal_attempts") or {}
    now_s = int(time.time())
    exp_reset = expect_reset(now_s)
    rec("/farm 含 steal_attempts", "used=0 limit=10 remaining=10 resets_at=下一个04:00",
        f"{sa}（期望 resets_at={exp_reset}）",
        sa.get("used") == 0 and sa.get("limit") == 10 and sa.get("remaining") == 10
        and int(sa.get("resets_at") or 0) == exp_reset)
    rec("resets_at 是 04:00", "Asia/Shanghai 04:00:00",
        datetime.fromtimestamp(int(sa.get("resets_at") or 0) / 1000, TZ).strftime("%Y-%m-%d %H:%M:%S"),
        datetime.fromtimestamp(int(sa.get("resets_at") or 0) / 1000, TZ).strftime("%H:%M:%S") == "04:00:00")
    fvb = call("GET", f"/api/v1/farms/{idb}", ta)["data"]
    svb = fvb.get("steal_attempts") or {}
    rec("/farms/{id} 含 steal_attempts", "与 /farm 一致",
        f"{svb}", svb.get("limit") == 10 and svb.get("used") == 0
        and int(svb.get("resets_at") or 0) == exp_reset)

    bad = call("POST", f"/api/v1/farms/{idb}/steal", ta, {"plot_index": 99})
    used_after_bad = (farm(ta).get("steal_attempts") or {}).get("used")
    rec("非法地块不消耗次数", "code≠0 且 used 仍为 0",
        f"code={bad['code']} msg={bad['msg']} used={used_after_bad}",
        bad["code"] != 0 and used_after_bad == 0)

    r1 = call("POST", f"/api/v1/farms/{idb}/steal", ta, {"plot_index": pb[0]})
    s1 = (r1["data"] or {}).get("steal_attempts") or {}
    rec("成功偷菜返回 steal_attempts", "used=1 remaining=9，且带 gained",
        f"code={r1['code']} attempts={s1} gained={len((r1['data'] or {}).get('gained') or [])}",
        r1["code"] == 0 and s1.get("used") == 1 and s1.get("remaining") == 9
        and bool((r1["data"] or {}).get("gained")))
    imm = call("POST", f"/api/v1/farms/{idb}/steal", ta, {"plot_index": pb[1]})
    rec("5 秒冷却 1007", "msg=偷菜太频繁，请 5 秒后再试，data 为空",
        f"code={imm['code']} msg={imm['msg']} data={imm['data']}",
        imm["code"] == 1007 and "偷菜太频繁" in imm["msg"] and imm["data"] is None)

    time.sleep(5.2)
    plan = [(idb, pb[i]) for i in range(1, 6)] + [(idc, pc[i]) for i in range(0, 4)]
    codes = []
    for vid, plot in plan:
        r = call("POST", f"/api/v1/farms/{vid}/steal", ta, {"plot_index": plot})
        codes.append((plot, r["code"]))
        time.sleep(5.2)
    s_mid = farm(ta).get("steal_attempts") or {}
    rec("第 10 次后次数用尽", "used=10 remaining=0",
        f"{s_mid} codes={codes}", s_mid.get("used") == 10 and s_mid.get("remaining") == 0)

    r11 = call("POST", f"/api/v1/farms/{idc}/steal", ta, {"plot_index": pc[4]})
    d11 = r11["data"] or {}
    a11 = d11.get("steal_attempts") or {}
    rec("第 11 次每日上限 1007", "msg=今日偷菜次数已用完（每日 10 次），明天再来，带 data.steal_attempts",
        f"code={r11['code']} msg={r11['msg']} attempts={a11}",
        r11["code"] == 1007 and r11["msg"] == "今日偷菜次数已用完（每日 10 次），明天再来"
        and a11.get("used") == 10 and a11.get("limit") == 10 and a11.get("remaining") == 0
        and int(a11.get("resets_at") or 0) == exp_reset)
    fa2 = farm(ta).get("steal_attempts") or {}
    fvb2 = (call("GET", f"/api/v1/farms/{idb}", ta)["data"].get("steal_attempts")) or {}
    rec("次数用尽后视图一致", "/farm 与 /farms/{id} 均 used=10 remaining=0",
        f"farm={fa2} visit={fvb2}", fa2.get("used") == 10 and fvb2.get("used") == 10)

    out = {"version": health.get("version"), "revision": health.get("revision"),
           "finished_at": datetime.now().isoformat(),
           "passed": sum(1 for x in RES if x["pass"]), "total": len(RES), "results": RES,
           "leftover": {"accounts": [f"e2e_steal_atta_{ts}", f"e2e_steal_vb_{ts}", f"e2e_steal_vc_{ts}"],
                        "used": 10, "resets_at": exp_reset}}
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    json.dump(out, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
    print(f"{out['passed']}/{out['total']} passed", flush=True)
    return 0 if out["passed"] == out["total"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
