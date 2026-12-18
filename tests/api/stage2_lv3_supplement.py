#!/usr/bin/env python3
"""补齐 Lv3 两项：仓库满仓 2126（先腾 1 格再存 2）与守夜 50% 拦截（probe 攻击者）。"""
import json
import time
import uuid
from datetime import datetime

import requests

S = "http://150.158.110.58:8082"
OUT = "tests/api/reports/stage2-lv3-8082-supplement.json"
RES = []


def rec(name, expected, actual, ok, detail=None):
    RES.append({"check": name, "expected": expected, "actual": actual, "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{name}: {actual}", flush=True)


def call(method, path, token=None, payload=None):
    h = {"Accept": "application/json", "Idempotency-Key": "sp-" + uuid.uuid4().hex}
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
    return {"code": b.get("code"), "msg": b.get("msg", ""), "data": b.get("data") or {}}


def login(dev):
    d = call("POST", "/api/v1/auth/guest", None, {"device_id": dev, "nickname": dev})["data"]
    return d["token"], d["farm"]["player"]["id"]


def farm(tok):
    return call("GET", "/api/v1/farm", tok)["data"]


def inv(tok):
    return {i["item_id"]: int(i["qty"]) for i in farm(tok).get("inventory") or []}


def records(tok):
    d = call("GET", "/api/v1/steals?role=victim&limit=100", tok)["data"]
    return d.get("items") or d or []


def main():
    t1, id1 = login("e2e_s2i_01")
    t2, id02 = login("e2e_s2i_02")
    wh = call("GET", "/api/v1/tribe/warehouse", t1)["data"]
    used = int(wh.get("used") or 0)
    w1 = call("POST", "/api/v1/tribe/warehouse/withdraw", t1, {"item_id": "wheat", "qty": 1})
    used_after_withdraw = int(w1["data"].get("warehouse_used") or used)
    t4, _ = login("e2e_s2i_04")
    stock = inv(t4).get("wheat", 0)
    over = call("POST", "/api/v1/tribe/warehouse/deposit", t4, {"item_id": "wheat", "qty": 2})
    rec("仓库满仓 2126", "used=199 时存 2 → 2126",
        f"withdraw={w1['code']} used={used}->{used_after_withdraw} 背包wheat={stock} deposit2={over['code']} {over['msg']}",
        w1["code"] == 0 and used_after_withdraw == 199 and over["code"] == 2126)
    back = call("POST", "/api/v1/tribe/warehouse/deposit", t4, {"item_id": "wheat", "qty": 1})
    rec("容量边界可继续存 1", "used 199→200", f"code={back['code']} used={back['data'].get('warehouse_used')}",
        back["code"] == 0 and int(back["data"].get("warehouse_used") or 0) == 200)

    # 守夜拦截：probe + 备用 06/07，扫 02 的成熟地块
    f2 = farm(t2)
    ripe = [p["index"] for p in f2["plots"] if p.get("state") == "ripe" and int(p.get("remaining_yield") or 0) > 0]
    recs_before = len(records(t2))
    yield_before = {p["index"]: int(p.get("remaining_yield") or 0) for p in f2["plots"]}
    blocked, success, codes, first_blocked = 0, 0, [], None
    thieves = ["e2e_s2i_probe", "e2e_s2i_06", "e2e_s2i_07"]
    atk = []
    for dev in thieves:
        tk, ai = login(dev)
        atk.append((dev, tk, ai))
    wheat_before = sum(inv(tk).get("wheat", 0) for _, tk, _ in atk)
    for dev, tk, ai in atk:
        for plot in ripe:
            if blocked >= 2 and success >= 1:
                break
            for _ in range(8):
                r = call("POST", f"/api/v1/farms/{id02}/steal", tk, {"plot_index": plot})
                codes.append((dev.split("_")[-1], plot, r["code"], bool(r["data"].get("blocked"))))
                if r["code"] == 0 and r["data"].get("blocked"):
                    blocked += 1
                    if first_blocked is None:
                        first_blocked = r["data"]
                        imm = call("POST", f"/api/v1/farms/{id02}/steal", tk, {"plot_index": plot})
                        rec("拦截消耗攻击方本次次数（冷却占用）", "立即再请求 <5s → 1007",
                            f"code={imm['code']} {imm['msg']}", imm["code"] == 1007)
                    time.sleep(5.2)
                    continue
                if r["code"] == 0:
                    success += 1
                    time.sleep(5.2)
                    break
                break
        time.sleep(0.3)
    f2_after = farm(t2)
    yield_after = {p["index"]: int(p.get("remaining_yield") or 0) for p in f2_after["plots"]}
    recs_after = len(records(t2))
    wheat_after = sum(inv(tk).get("wheat", 0) for _, tk, _ in atk)
    drop = sum(yield_before.get(i, 0) - yield_after.get(i, 0) for i in ripe)
    rec("守夜 50% 拦截命中（probe 等 3 个攻击者）", "blocked=true ≥1 次",
        f"ripe={ripe} attempts={len(codes)} blocked={blocked} success={success} codes={codes}", blocked >= 1)
    rec("拦截响应结构", "blocked=true，loot/gained 为空",
        f"keys={sorted((first_blocked or {}).keys())}",
        first_blocked is not None and not first_blocked.get("loot") and not first_blocked.get("gained"))
    rec("拦截不写防守方流水", "流水只随成功增加",
        f"records {recs_before}->{recs_after} success={success}", recs_after - recs_before == success)
    rec("拦截不扣产量", "产量只随成功减少",
        f"产量合计减少 {drop}，成功 {success}", drop == success)
    rec("拦截不增加攻击方收益", "小麦只随成功增加",
        f"wheat {wheat_before}->{wheat_after} success={success}", wheat_after - wheat_before == success)

    out = {"finished_at": datetime.now().isoformat(), "passed": sum(1 for x in RES if x["pass"]),
           "total": len(RES), "results": RES,
           "leftover": {"warehouse_used": 200, "blocked": blocked, "success": success,
                        "ripe_plots": ripe, "attackers": {d: a for d, _, a in atk}}}
    json.dump(out, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
    print(f"{out['passed']}/{out['total']} passed", flush=True)
    return 0 if out["passed"] == out["total"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
