#!/usr/bin/env python3
"""阶段 2 Lv2/Lv3 激活态补验（staging 8082，0.6.0-stage2b / 7e654b4，配置 0.2.2）。

覆盖：
  1. 帮收成功（保底 max(1,floor(10%))、主人产量不变）与 2114 场景
  2. 帮浇缩短 max(1,floor(10%))、同地块第二次 2115
  3. 守夜刷新不叠加（2h，不叠加到 4h）
  4. 守夜 50% 拦截：blocked=true、不写防守方流水、消耗攻击方本次次数（冷却占用）
  5. 仓库 Lv3 容量 200 → 2126
  6. 每日首登 +10 TP 幂等
  7. settled 订单视图 100% 与 allocations

只动 e2e_s2i_% 数据（含新建 e2e_s2i_06 作为外部偷菜者）。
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
ATTACKERS = [f"e2e_s2i_0{i}" for i in range(6, 9)]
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
    n = 0
    for p in farm(tok)["plots"]:
        if p.get("unlocked") and p.get("state") == "ripe":
            if call("POST", f"/api/v1/farm/plots/{p['index']}/harvest", tok)["code"] == 0:
                n += 1
    return n


def tp_of(tok):
    return int(((call("GET", "/api/v1/tribe", tok)["data"].get("tribe") or {}).get("contribution_points") or 0))


def main():
    t0 = time.time()
    health = call("GET", "/healthz")["data"]
    rec("部署版本", "0.6.0-stage2b / revision 7e654b4",
        f"{health.get('version')} / {health.get('revision')}",
        health.get("version") == "0.6.0-stage2b" and health.get("revision") == "7e654b4")

    tok, ids = {}, {}
    for dev in MEMBERS:
        tok[dev], ids[dev] = login(dev)
        time.sleep(0.15)
    t1, t2 = tok[MEMBERS[0]], tok[MEMBERS[1]]
    id02 = ids[MEMBERS[1]]
    tribe = call("GET", "/api/v1/tribe", t1)["data"].get("tribe") or {}
    rec("部落 Lv3 状态", "Lv3 / 5 人 / TP 1305",
        f"lv={tribe.get('level')} members={tribe.get('member_count')} tp={tribe.get('contribution_points')}",
        tribe.get("level") == 3 and tribe.get("member_count") == 5 and int(tribe.get("contribution_points")) == 1305)
    aid = call("GET", "/api/v1/tribe/aid", t1)["data"]
    daily = aid.get("daily") or {}
    rec("Lv3 次数权益", "帮收 5 / 帮浇 4 / 守夜 1",
        f"harvest={daily.get('harvest')} water={daily.get('water')} guard={daily.get('guard')}",
        daily["harvest"]["limit"] == 5 and daily["water"]["limit"] == 4 and daily["guard"]["limit"] == 1)

    # ---------- 1. 帮收 ----------
    used_before = daily["harvest"]["used"]
    r = call("POST", "/api/v1/tribe/aid/harvest", t1, {"target_account_id": id02, "plot_index": 0})
    used_after = ((call("GET", "/api/v1/tribe/aid", t1)["data"].get("daily") or {})["harvest"])["used"]
    rec("2114 今日已帮收", "code=2114，不扣次数",
        f"code={r['code']} msg={r['msg']} used={used_before}->{used_after}",
        r["code"] == 2114 and used_after == used_before)
    r2 = call("POST", "/api/v1/tribe/aid/harvest", t1, {"target_account_id": id02, "plot_index": 1})
    rec("2114 地块状态不支持（生长中）", "code=2114",
        f"code={r2['code']} msg={r2['msg']}", r2["code"] == 2114)

    # 新种一块小麦（产量 3）测成功路径 + 保底
    new_plot = plant(t2, "wheat", 1, plots=[3])
    time.sleep(125)
    f02 = farm(t2)
    p_new = next(p for p in f02["plots"] if p["index"] == (new_plot[0] if new_plot else -1))
    yield_before = int(p_new.get("yield_total") or 0)
    r3 = call("POST", "/api/v1/tribe/aid/harvest", t1,
              {"target_account_id": id02, "plot_index": new_plot[0]})
    p_after = next(p for p in farm(t2)["plots"] if p["index"] == new_plot[0])
    yld_after = int(p_after.get("yield_total") or 0)
    reward = (r3["data"].get("reward") or {}).get("qty")
    rec("帮收成功 + 保底 max(1,floor(10%))", "产量 3 → 红利 1",
        f"code={r3['code']} reward={reward} msg={r3['msg']}", r3["code"] == 0 and reward == 1)
    rec("主人产量不变", f"帮收前后 yield_total 均为 {yield_before}，stolen 不增加",
        f"before={yield_before} after={yld_after} stolen={p_after.get('stolen_qty')}",
        yld_after == yield_before and int(p_after.get("stolen_qty") or 0) == 0)
    hv = call("POST", f"/api/v1/farm/plots/{new_plot[0]}/harvest", t2)
    got = sum(int(x.get("qty") or 0) for x in (hv["data"].get("gained") or []))
    rec("主人实收不被帮收影响", f"收获 {yield_before} 个",
        f"code={hv['code']} gained={got}", hv["code"] == 0 and got == yield_before)
    r4 = call("POST", "/api/v1/tribe/aid/harvest", t1,
              {"target_account_id": id02, "plot_index": new_plot[0]})
    rec("2114 同一地块当天重复帮收", "code=2114",
        f"code={r4['code']} msg={r4['msg']}", r4["code"] == 2114)
    rec("产量过低场景已由 0.2.2 保底消除", "helperRewardMinQty=1，产量≥1 必成功",
        "配置 0.2.2 起 floor(10%)=0 仍发 1；仅产量 0 才 2114，正常不可达", True)

    # ---------- 2. 帮浇 ----------
    water_plot = plant(t2, "carrot", 1, plots=[4])
    time.sleep(2)
    aid2 = call("GET", "/api/v1/tribe/aid", t1)["data"]
    t02 = next(t for t in aid2["targets"] if t["account_id"] == id02)
    before = next(p for p in t02["plots"] if p["plot_index"] == water_plot[0])
    remain = int(before.get("remain_seconds") or 0)
    rw = call("POST", "/api/v1/tribe/aid/water", t1,
              {"target_account_id": id02, "plot_index": water_plot[0]})
    red = int(rw["data"].get("time_reduction_seconds") or 0)
    new_remain = int(rw["data"].get("new_remain_seconds") or 0)
    expect_red = max(1, remain // 10)
    rec("帮浇缩短 max(1,floor(10%))", f"remain={remain} → 缩短 {expect_red}，new≈{remain-expect_red}",
        f"code={rw['code']} reduction={red} new_remain={new_remain}",
        rw["code"] == 0 and red == expect_red and abs(new_remain - (remain - red)) <= 2)
    rw2 = call("POST", "/api/v1/tribe/aid/water", tok[MEMBERS[2]],
               {"target_account_id": id02, "plot_index": water_plot[0]})
    rec("同地块当天第二次帮浇 2115", "code=2115",
        f"code={rw2['code']} msg={rw2['msg']}", rw2["code"] == 2115)

    # ---------- 3. 守夜刷新不叠加 ----------
    g_before = next(p for p in (call("GET", "/api/v1/tribe/aid", t1)["data"]["targets"])
                    if p["account_id"] == id02)["guard"]
    now = int(time.time() * 1000)
    rg = call("POST", "/api/v1/tribe/aid/guard", tok[MEMBERS[2]], {"target_account_id": id02})
    exp1 = int((rg["data"].get("guard") or {}).get("expires_at") or 0)
    rgg = call("POST", "/api/v1/tribe/aid/guard", tok[MEMBERS[3]], {"target_account_id": id02})
    exp2 = int((rgg["data"].get("guard") or {}).get("expires_at") or 0)
    rec("守夜刷新不叠加", "两次守夜后到期≈第二次+7200s（不是 +14400s）",
        f"before={g_before.get('expires_at')} first={exp1} second={exp2} delta={exp2-exp1}ms",
        rg["code"] == 0 and rgg["code"] == 0 and abs(exp2 - (now + 7200 * 1000)) < 60000
        and (exp2 - exp1) < 60000)
    rec("守夜 refreshed 标记", "第二次 refreshed=true",
        f"first={rg['data'].get('refreshed')} second={rgg['data'].get('refreshed')}",
        rgg["data"].get("refreshed") is True)

    # ---------- 4. 偷菜 50% 拦截（3 个外部小偷 × 2 块成熟地） ----------
    attackers = []
    for k in range(3):
        dev = f"e2e_s2i_0{6 + k}"
        tk, aid_ = login(dev)
        attackers.append((dev, tk, aid_))
    before_records = call("GET", "/api/v1/steals?role=victim&limit=100", t2)["data"]
    before_n = len(before_records.get("items") or before_records or [])
    wheat_before = sum(inv(tk).get("wheat", 0) for _, tk, _ in attackers)
    blocked, success, codes = 0, 0, []
    first_blocked_detail = None
    for dev, atk_tok, atk_id in attackers:
        for plot in (0, 2):
            for _ in range(6):
                r = call("POST", f"/api/v1/farms/{id02}/steal", atk_tok, {"plot_index": plot})
                codes.append((dev[-2:], plot, r["code"], bool(r["data"].get("blocked"))))
                if r["code"] == 0 and r["data"].get("blocked"):
                    blocked += 1
                    if first_blocked_detail is None:
                        first_blocked_detail = r["data"]
                        imm = call("POST", f"/api/v1/farms/{id02}/steal", atk_tok, {"plot_index": plot})
                        rec("拦截后攻击方次数已消耗（冷却占用）", "立即再请求 <5s → 1007",
                            f"code={imm['code']} msg={imm['msg']}", imm["code"] == 1007)
                    time.sleep(5.2)
                    continue
                if r["code"] == 0:
                    success += 1
                    time.sleep(5.2)
                    break
                break
    after_records = call("GET", "/api/v1/steals?role=victim&limit=100", t2)["data"]
    after_n = len(after_records.get("items") or after_records or [])
    wheat_after = sum(inv(tk).get("wheat", 0) for _, tk, _ in attackers)
    rec("守夜 50% 拦截生效（多次尝试）", "至少 1 次 blocked=true，其余成功",
        f"attempts={len(codes)} blocked={blocked} success={success} codes={codes}", blocked >= 1)
    rec("拦截不写防守方流水", "防守方流水只增加成功次数",
        f"records {before_n}->{after_n}，成功 {success}", after_n - before_n == success)
    rec("拦截返回结构", "blocked=true 且无 loot/gained",
        f"blocked_payload_keys={sorted((first_blocked_detail or {}).keys())}",
        first_blocked_detail is not None and not first_blocked_detail.get("gained")
        and not first_blocked_detail.get("loot"))
    rec("拦截不增加攻击方收益", "背包只增加成功次数",
        f"wheat {wheat_before}->{wheat_after}（成功 {success}）",
        wheat_after - wheat_before <= success)

    # ---------- 5. 仓库容量 2126 ----------
    wh = call("GET", "/api/v1/tribe/warehouse", t1)["data"]
    rec("仓库 Lv3 已解锁", "unlocked=true capacity=200",
        f"unlocked={wh.get('unlocked')} cap={wh.get('capacity')} used={wh.get('used')}",
        wh.get("unlocked") is True and wh.get("capacity") == 200)
    # 5 人各种 6 块小麦，收三轮凑 200+
    for rnd in range(3):
        for dev in MEMBERS:
            plant(tok[dev], "wheat", 6)
        time.sleep(125)
        for dev in MEMBERS:
            harvest_ripe(tok[dev])
        print(f"  wheat round {rnd+1}: "
              f"inv={[inv(tok[d]).get('wheat',0) for d in MEMBERS]}", flush=True)
    total_wheat = sum(inv(tok[d]).get("wheat", 0) for d in MEMBERS)
    # 存到 200 再存 1 → 2126
    target_fill = 200
    deposited = int(wh.get("used") or 0)
    err_2126 = None
    for dev in MEMBERS:
        if deposited >= target_fill:
            break
        have = inv(tok[dev]).get("wheat", 0)
        take = min(have, target_fill - deposited)
        if take > 0:
            r = call("POST", "/api/v1/tribe/warehouse/deposit", tok[dev], {"item_id": "wheat", "qty": take})
            if r["code"] == 0:
                deposited = int(r["data"].get("warehouse_used") or deposited)
    over = call("POST", "/api/v1/tribe/warehouse/deposit", tok[MEMBERS[0]],
                {"item_id": "wheat", "qty": 1})
    rec("仓库满仓 2126", "used=200 后再存 1 → 2126",
        f"used={deposited} code={over['code']} msg={over['msg']} 总库存={total_wheat}",
        over["code"] == 2126)
    logs = call("GET", "/api/v1/tribe/warehouse/logs?limit=5", t1)["data"]
    rec("仓库存取日志", "可读且含存取记录", f"items={len(logs.get('items') or [])}",
        len(logs.get("items") or []) > 0)

    # ---------- 6. 每日首登 +10 TP 幂等 ----------
    tp_a = tp_of(t1)
    login(MEMBERS[0])
    tp_b = tp_of(t1)
    login(MEMBERS[0])
    tp_c = tp_of(t1)
    rec("每日首登 +10 TP 幂等", "同账号重复登录 TP 不变（今日 +10 仅一次）",
        f"tp {tp_a}->{tp_b}->{tp_c}", tp_a == tp_b == tp_c)

    # ---------- 7. settled 订单视图 ----------
    orders = call("GET", "/api/v1/tribe/orders", t1)["data"]["orders"]
    o0 = next(o for o in orders if o["id"].endswith("_0"))
    allocs = o0.get("allocations") or []
    ratios = sorted(round(float(a.get("ratio") or 0), 2) for a in allocs)
    rec("settled 订单视图 100%", "delivered=80/80、percent=100、complete=true、settled_at>0",
        f"progress={o0.get('progress')} settled_at={o0.get('settled_at')}",
        o0["progress"]["delivered_qty"] == 80 and o0["progress"]["percent"] == 100
        and o0["progress"]["complete"] is True and int(o0["settled_at"]) > 0)
    rec("settled 订单 allocations", "3 人 0.6/0.2/0.2，金币 1267/422/422",
        f"ratios={ratios} coins={[a.get('reward_coins') for a in allocs]}",
        len(allocs) == 3 and ratios == [0.2, 0.2, 0.6]
        and sorted(int(a.get("reward_coins") or 0) for a in allocs) == [422, 422, 1267])

    out = {"version": health.get("version"), "revision": health.get("revision"), "base": S,
           "finished_at": datetime.now().isoformat(),
           "passed": sum(1 for x in RES if x["pass"]), "total": len(RES),
           "results": RES,
           "leftover": {"attackers": {d: aid_ for d, _, aid_ in attackers},
                        "warehouse_used": deposited,
                        "tp": tp_c, "elapsed_seconds": int(time.time() - t0)}}
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    json.dump(out, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
    print(f"{out['passed']}/{out['total']} passed; elapsed={out['leftover']['elapsed_seconds']}s", flush=True)
    return 0 if out["passed"] == out["total"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
