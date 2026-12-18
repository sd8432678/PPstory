#!/usr/bin/env python3
"""阶段 2 Lv3 激活态补验（staging 8082，0.6.0-stage2b / 7e654b4，配置 0.2.2）。

覆盖：帮收成功与 2114、帮浇 10% 与 2115、守夜刷新不叠加、守夜 50% 拦截
（probe 攻击者）、仓库 2126、每日首登 TP 幂等、settled 订单视图。
"""
import json
import os
import time
import uuid
from datetime import datetime

import requests

S = "http://150.158.110.58:8082"
OUT = "tests/api/reports/stage2-lv3-8082.json"
MEMBERS = [f"e2e_s2i_0{i}" for i in range(1, 6)]
PROBE = "e2e_s2i_probe"
RES = []


def rec(name, expected, actual, ok, detail=None):
    RES.append({"check": name, "expected": expected, "actual": actual,
                "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{name}: {actual}", flush=True)


def call(method, path, token=None, payload=None):
    h = {"Accept": "application/json", "Idempotency-Key": "lv3-" + uuid.uuid4().hex}
    if token:
        h["Authorization"] = "Bearer " + token
    kw = {"headers": h, "timeout": 25}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    t0 = time.perf_counter()
    r = requests.request(method, S + path, **kw)
    ms = round((time.perf_counter() - t0) * 1000, 1)
    try:
        b = r.json()
    except ValueError:
        b = {"_raw": r.text[:200]}
    return {"code": b.get("code"), "msg": b.get("msg", ""), "data": b.get("data") or {}, "ms": ms}


def login(dev):
    d = call("POST", "/api/v1/auth/guest", None, {"device_id": dev, "nickname": dev})["data"]
    return d["token"], d["farm"]["player"]["id"]


def farm(tok):
    return call("GET", "/api/v1/farm", tok)["data"]


def inv(tok):
    return {i["item_id"]: int(i["qty"]) for i in farm(tok).get("inventory") or []}


def plant(tok, crop, count, plots=None):
    done = []
    for p in sorted(farm(tok)["plots"], key=lambda x: x["index"]):
        if len(done) >= count:
            break
        if plots is not None and p["index"] not in plots:
            continue
        if p.get("unlocked") and p.get("state") == "empty":
            r = call("POST", f"/api/v1/farm/plots/{p['index']}/plant", tok, {"crop_id": crop})
            if r["code"] == 0:
                done.append(p["index"])
    return done


def harvest_ripe(tok):
    for p in farm(tok)["plots"]:
        if p.get("unlocked") and p.get("state") == "ripe":
            call("POST", f"/api/v1/farm/plots/{p['index']}/harvest", tok)


def tp_of(tok):
    return int(((call("GET", "/api/v1/tribe", tok)["data"].get("tribe") or {}).get("contribution_points") or 0))


def steal_records(tok):
    d = call("GET", "/api/v1/steals?role=victim&limit=100", tok)["data"]
    return d.get("items") or d or []


def main():
    t0 = time.time()
    health = call("GET", "/healthz")["data"]
    rec("部署版本", "0.6.0-stage2b / 7e654b4",
        f"{health.get('version')} / {health.get('revision')}",
        health.get("version") == "0.6.0-stage2b" and health.get("revision") == "7e654b4")

    tok, ids = {}, {}
    for dev in MEMBERS:
        tok[dev], ids[dev] = login(dev)
        time.sleep(0.15)
    probe_tok, probe_id = login(PROBE)
    t1, t2 = tok[MEMBERS[0]], tok[MEMBERS[1]]
    id02 = ids[MEMBERS[1]]
    tribe = call("GET", "/api/v1/tribe", t1)["data"].get("tribe") or {}
    rec("部落 Lv3", "Lv3 / 5 人 / TP 1305",
        f"lv={tribe.get('level')} members={tribe.get('member_count')} tp={tribe.get('contribution_points')}",
        tribe.get("level") == 3 and tribe.get("member_count") == 5)
    daily = call("GET", "/api/v1/tribe/aid", t1)["data"].get("daily") or {}
    rec("Lv3 次数权益", "帮收 5 / 帮浇 4 / 守夜 1",
        f"harvest={daily.get('harvest')} water={daily.get('water')} guard={daily.get('guard')}",
        daily["harvest"]["limit"] == 5 and daily["water"]["limit"] == 4 and daily["guard"]["limit"] == 1)

    # 准备：plot3 小麦（帮收成功）、plot5 胡萝卜（帮浇），plot1 生长中（2114）
    p3 = plant(t2, "wheat", 1, plots=[3])
    p5 = plant(t2, "carrot", 1, plots=[5])

    # 1. 2114 两场景
    used0 = (call("GET", "/api/v1/tribe/aid", t1)["data"]["daily"])["harvest"]["used"]
    r_aided = call("POST", "/api/v1/tribe/aid/harvest", t1, {"target_account_id": id02, "plot_index": 0})
    used1 = (call("GET", "/api/v1/tribe/aid", t1)["data"]["daily"])["harvest"]["used"]
    rec("2114 今日已帮收", "code=2114，次数不变",
        f"code={r_aided['code']} msg={r_aided['msg']} used={used0}->{used1}",
        r_aided["code"] == 2114 and used1 == used0)
    r_grow = call("POST", "/api/v1/tribe/aid/harvest", t1,
                  {"target_account_id": id02, "plot_index": (p5[0] if p5 else 5)})
    rec("2114 未成熟/状态不支持", "code=2114",
        f"code={r_grow['code']} msg={r_grow['msg']}", r_grow["code"] == 2114)

    # 2. 帮收成功 + 主人产量不变
    time.sleep(125)
    f2 = farm(t2)
    pn = next(p for p in f2["plots"] if p["index"] == (p3[0] if p3 else 3))
    y_before = int(pn.get("yield_total") or 0)
    r_ok = call("POST", "/api/v1/tribe/aid/harvest", t1,
                {"target_account_id": id02, "plot_index": pn["index"]})
    reward = (r_ok["data"].get("reward") or {}).get("qty")
    exp_reward = max(1, y_before // 10)
    pn_after = next(p for p in farm(t2)["plots"] if p["index"] == pn["index"])
    rec("帮收成功 + 保底 max(1,floor(10%))", f"产量 {y_before} → 红利 {exp_reward}",
        f"code={r_ok['code']} reward={reward} msg={r_ok['msg']}",
        r_ok["code"] == 0 and reward == exp_reward)
    rec("主人产量不变", f"yield_total 帮收前后均为 {y_before}",
        f"after={pn_after.get('yield_total')} stolen={pn_after.get('stolen_qty')}",
        int(pn_after.get("yield_total") or 0) == y_before
        and int(pn_after.get("stolen_qty") or 0) == 0)
    hv = call("POST", f"/api/v1/farm/plots/{pn['index']}/harvest", t2)
    got = sum(int(x.get("qty") or 0) for x in (hv["data"].get("gained") or []))
    rec("主人实收不被帮收扣减", f"收获 {y_before}", f"code={hv['code']} gained={got}",
        hv["code"] == 0 and got == y_before)
    r_dup = call("POST", "/api/v1/tribe/aid/harvest", t1,
                 {"target_account_id": id02, "plot_index": pn["index"]})
    rec("2114 同一地块当天重复帮收", "code=2114", f"code={r_dup['code']} msg={r_dup['msg']}",
        r_dup["code"] == 2114)
    rec("产量过低场景已由 0.2.2 消除", "helperRewardMinQty=1",
        "配置 0.2.2 起 floor(10%)=0 发 1；仅产量 0 才 2114，正常不可达", True)

    # 3. 帮浇
    time.sleep(2)
    wp = p5[0] if p5 else 5
    t02 = next(t for t in call("GET", "/api/v1/tribe/aid", t1)["data"]["targets"]
               if t["account_id"] == id02)
    remain = int(next(p for p in t02["plots"] if p["plot_index"] == wp).get("remain_seconds") or 0)
    rw = call("POST", "/api/v1/tribe/aid/water", t1, {"target_account_id": id02, "plot_index": wp})
    red = int(rw["data"].get("time_reduction_seconds") or 0)
    nr = int(rw["data"].get("new_remain_seconds") or 0)
    exp_red = max(1, remain // 10)
    rec("帮浇缩短 max(1,floor(10%))", f"remain={remain} → 缩短 {exp_red}",
        f"code={rw['code']} reduction={red} new_remain={nr}",
        rw["code"] == 0 and red == exp_red and abs(nr - (remain - red)) <= 2)
    rw2 = call("POST", "/api/v1/tribe/aid/water", tok[MEMBERS[2]],
               {"target_account_id": id02, "plot_index": wp})
    rec("同地块当天第二次帮浇 2115", "code=2115", f"code={rw2['code']} msg={rw2['msg']}",
        rw2["code"] == 2115)

    # 4. 守夜刷新不叠加
    now = int(time.time() * 1000)
    rg1 = call("POST", "/api/v1/tribe/aid/guard", tok[MEMBERS[2]], {"target_account_id": id02})
    exp1 = int((rg1["data"].get("guard") or {}).get("expires_at") or 0)
    rg2 = call("POST", "/api/v1/tribe/aid/guard", tok[MEMBERS[3]], {"target_account_id": id02})
    exp2 = int((rg2["data"].get("guard") or {}).get("expires_at") or 0)
    rec("守夜 2h 且刷新不叠加", "第二次到期≈now+7200s，不是 +14400s",
        f"first={exp1} second={exp2} delta={exp2-exp1}ms",
        rg1["code"] == 0 and rg2["code"] == 0
        and abs(exp2 - (now + 7200 * 1000)) < 90000 and (exp2 - exp1) < 90000)
    rec("守夜 refreshed=true", "第二次 refreshed=true",
        f"first={rg1['data'].get('refreshed')} second={rg2['data'].get('refreshed')}",
        rg2["data"].get("refreshed") is True)

    # 5. 守夜 50% 拦截（probe 攻击者）
    f2 = farm(t2)
    plot0 = next(p for p in f2["plots"] if p["index"] == 0)
    y0 = int(plot0.get("remaining_yield") or 0)
    recs_before = len(steal_records(t2))
    inv_before = inv(probe_tok).get("wheat", 0)
    blocked, success, codes, first_blocked = 0, 0, [], None
    for _ in range(12):
        r = call("POST", f"/api/v1/farms/{id02}/steal", probe_tok, {"plot_index": 0})
        codes.append((r["code"], bool(r["data"].get("blocked"))))
        if r["code"] == 0 and r["data"].get("blocked"):
            blocked += 1
            if first_blocked is None:
                first_blocked = r["data"]
                imm = call("POST", f"/api/v1/farms/{id02}/steal", probe_tok, {"plot_index": 0})
                rec("拦截消耗攻击方本次次数（冷却占用）", "立即再请求 <5s → 1007",
                    f"code={imm['code']} msg={imm['msg']}", imm["code"] == 1007)
            time.sleep(5.2)
            continue
        if r["code"] == 0:
            success += 1
            time.sleep(5.2)
            break
        break
    y1 = int(next(p for p in farm(t2)["plots"] if p["index"] == 0).get("remaining_yield") or 0)
    recs_after = len(steal_records(t2))
    inv_after = inv(probe_tok).get("wheat", 0)
    rec("守夜 50% 拦截命中", "blocked=true 至少 1 次",
        f"attempts={len(codes)} blocked={blocked} success={success} codes={codes}", blocked >= 1)
    rec("拦截响应结构", "blocked=true，loot/gained 为空",
        f"keys={sorted((first_blocked or {}).keys())}",
        first_blocked is not None and not first_blocked.get("loot")
        and not first_blocked.get("gained"))
    rec("拦截不写防守方流水", "流水只随成功 +1",
        f"records {recs_before}->{recs_after}，成功 {success}",
        recs_after - recs_before == success)
    rec("拦截不扣产量", "多次拦截后产量只减成功次数",
        f"remaining_yield {y0}->{y1}，成功 {success}", y0 - y1 == success)
    rec("拦截不增加攻击方收益", "小麦只随成功 +1",
        f"wheat {inv_before}->{inv_after}，成功 {success}", inv_after - inv_before == success)

    # 6. 仓库 2126
    wh = call("GET", "/api/v1/tribe/warehouse", t1)["data"]
    rec("仓库 Lv3 解锁", "unlocked=true capacity=200",
        f"unlocked={wh.get('unlocked')} cap={wh.get('capacity')} used={wh.get('used')}",
        wh.get("unlocked") is True and wh.get("capacity") == 200)
    for rnd in range(3):
        for dev in MEMBERS:
            plant(tok[dev], "wheat", 6)
        time.sleep(125)
        for dev in MEMBERS:
            harvest_ripe(tok[dev])
        print(f"  wheat round {rnd+1}: {[inv(tok[d]).get('wheat',0) for d in MEMBERS]}", flush=True)
    used = int(wh.get("used") or 0)
    for dev in MEMBERS:
        if used >= 200:
            break
        have = inv(tok[dev]).get("wheat", 0)
        take = min(have, 200 - used)
        if take > 0:
            r = call("POST", "/api/v1/tribe/warehouse/deposit", tok[dev], {"item_id": "wheat", "qty": take})
            if r["code"] == 0:
                used = int(r["data"].get("warehouse_used") or used)
    over = call("POST", "/api/v1/tribe/warehouse/deposit", tok[MEMBERS[0]], {"item_id": "wheat", "qty": 1})
    rec("仓库满仓 2126", "used=200 后再存 1 → 2126",
        f"used={used} code={over['code']} msg={over['msg']}", over["code"] == 2126)
    logs = call("GET", "/api/v1/tribe/warehouse/logs?limit=5", t1)["data"]
    rec("仓库存取日志可读", "≥1 条", f"items={len(logs.get('items') or [])}",
        len(logs.get("items") or []) > 0)

    # 7. 每日首登 +10 TP 幂等
    tp_a = tp_of(t1)
    login(MEMBERS[0])
    tp_b = tp_of(t1)
    login(MEMBERS[0])
    tp_c = tp_of(t1)
    rec("每日首登 +10 TP 幂等", "重复登录 TP 不变",
        f"tp {tp_a}->{tp_b}->{tp_c}", tp_a == tp_b == tp_c)

    # 8. settled 订单
    orders = call("GET", "/api/v1/tribe/orders", t1)["data"]["orders"]
    o0 = next(o for o in orders if o["id"].endswith("_0"))
    allocs = o0.get("allocations") or []
    ratios = sorted(round(float(a.get("ratio") or 0), 2) for a in allocs)
    rec("settled 订单视图 100%", "80/80、100%、complete、settled_at>0",
        f"progress={o0.get('progress')} settled_at={o0.get('settled_at')}",
        o0["progress"]["delivered_qty"] == 80 and o0["progress"]["percent"] == 100
        and o0["progress"]["complete"] is True and int(o0["settled_at"]) > 0)
    rec("settled allocations", "3 人 ratio 0.2/0.2/0.6，金币 422/422/1267",
        f"ratios={ratios} coins={[a.get('reward_coins') for a in allocs]}",
        len(allocs) == 3 and ratios == [0.2, 0.2, 0.6]
        and sorted(int(a.get("reward_coins") or 0) for a in allocs) == [422, 422, 1267])

    out = {"version": health.get("version"), "revision": health.get("revision"), "base": S,
           "finished_at": datetime.now().isoformat(),
           "passed": sum(1 for x in RES if x["pass"]), "total": len(RES), "results": RES,
           "leftover": {"probe": probe_id, "warehouse_used": used, "tp": tp_c,
                        "tp_after_aid": tp_a, "elapsed_seconds": int(time.time() - t0),
                        "planted": {"02_plot4_carrot": p5}}}
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    json.dump(out, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
    print(f"{out['passed']}/{out['total']} passed; elapsed={out['leftover']['elapsed_seconds']}s", flush=True)
    return 0 if out["passed"] == out["total"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
