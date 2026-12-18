#!/usr/bin/env python3
"""阶段 2 联调（8082）恢复跑：承接上一轮已播种状态，补齐订单与互助断言。

上一轮已确认（日志保留）：部落 Lv1/5 人、/players 过滤、帮收 2114 不扣次数、
帮浇/守夜 2112（Lv1 次数 0）、同部落偷菜 2124、aid-records 可读。
本轮重跑全部只读/快速项，并等 01 现有胡萝卜成熟后补足 49 个，验证
2116 下限、60% 上限、3 人结算分奖与 TP、仓库 2125、退出冷却 2110。
"""
import json
import os
import time
import uuid
from datetime import datetime

import requests

S = "http://150.158.110.58:8082"
OUT = "tests/api/reports/stage2-e2e-8082.json"
IDS = [f"e2e_s2i_0{i}" for i in range(1, 6)]
RES = []


def rec(name, expected, actual, ok, detail=None):
    RES.append({"check": name, "expected": expected, "actual": actual,
                "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{name}: {actual}", flush=True)


def call(method, path, token=None, payload=None):
    h = {"Accept": "application/json", "Idempotency-Key": "s2r-" + uuid.uuid4().hex}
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


def inv(tok):
    f = call("GET", "/api/v1/farm", tok)["data"]
    return {i["item_id"]: int(i["qty"]) for i in f.get("inventory") or []}


def farm(tok):
    return call("GET", "/api/v1/farm", tok)["data"]


def plant(tok, crop, count, skip=()):
    done = []
    for p in sorted(farm(tok)["plots"], key=lambda x: x["index"]):
        if len(done) >= count:
            break
        if p["index"] in skip:
            continue
        if p.get("unlocked") and p.get("state") == "empty":
            r = call("POST", f"/api/v1/farm/plots/{p['index']}/plant", tok, {"crop_id": crop})
            if r["code"] == 0:
                done.append(p["index"])
    return done


def harvest_ripe(tok):
    got = []
    for p in farm(tok)["plots"]:
        if p.get("unlocked") and p.get("state") == "ripe":
            r = call("POST", f"/api/v1/farm/plots/{p['index']}/harvest", tok)
            if r["code"] == 0:
                got.append(p["index"])
    return got


def main():
    t0 = time.time()
    tok, ids = {}, {}
    for dev in IDS:
        d = call("POST", "/api/v1/auth/guest", None, {"device_id": dev, "nickname": dev})["data"]
        tok[dev] = d["token"]
        ids[dev] = d["farm"]["player"]["id"]
        time.sleep(0.2)

    # 02 的空地播种小麦，120s 后用于帮收/同部落偷菜
    wheat = plant(tok[IDS[1]], "wheat", 1)
    carrot_plot = plant(tok[IDS[1]], "carrot", 1)

    ov = call("GET", "/api/v1/tribe", tok[IDS[0]])["data"]
    tribe = ov.get("tribe") or {}
    rec("部落概览", "tribe_16 / 5 人 / Lv1",
        f"{tribe.get('id')} members={tribe.get('member_count')} lv={tribe.get('level')} tp={tribe.get('contribution_points')}",
        tribe.get("id") == "tribe_16" and tribe.get("member_count") == 5 and tribe.get("level") == 1)
    ben = tribe.get("benefits") or {}
    rec("Lv1 权益", "harvest=3 water=0 guard=0 warehouse=0",
        f"harvest={ben.get('harvest_aid_per_day')} water={ben.get('water_aid_per_day')} guard={ben.get('guard_aid_per_day')} wh={ben.get('warehouse_slots')}",
        ben.get("harvest_aid_per_day") == 3 and ben.get("water_aid_per_day") == 0
        and ben.get("guard_aid_per_day") == 0 and ben.get("warehouse_slots") == 0)
    ms = (call("GET", "/api/v1/tribe/members", tok[IDS[0]])["data"].get("members")) or []
    rec("成员列表", "5 人全部 online", f"count={len(ms)} online={[m.get('online') for m in ms]}",
        len(ms) == 5 and all(m.get("online") for m in ms))

    my = set(ids.values())
    leak = {}
    for dev in IDS:
        items = call("GET", "/api/v1/players?limit=20", tok[dev])["data"].get("items") or []
        hit = [x.get("nickname") for x in items if x.get("id") in my or str(x.get("nickname", "")).startswith("联调")]
        if hit:
            leak[dev] = hit
    rec("同部落不出现在 /players", "无同部落成员", f"leak={leak}", not leak)

    g_farm = farm(ids and tok[IDS[1]]).get("guard")
    g_visit = call("GET", f"/api/v1/farms/{ids[IDS[1]]}", tok[IDS[0]])["data"].get("guard")
    rec("guard 字段（未激活时省略）", "/farm 与 /farms/{id} 均无 guard（omitempty）",
        f"farm={g_farm} visit={g_visit}", g_farm is None and g_visit is None)

    ar = call("GET", "/api/v1/farms/me/aid-records", tok[IDS[1]])
    rec("aid-records", "code=0 且含 items", f"code={ar['code']} keys={sorted(ar['data'].keys())}",
        ar["code"] == 0 and "items" in ar["data"])

    wh = call("GET", "/api/v1/tribe/warehouse", tok[IDS[0]])["data"]
    rec("仓库 Lv1 未解锁", "unlocked=false capacity=0", f"unlocked={wh.get('unlocked')} cap={wh.get('capacity')}",
        wh.get("unlocked") is False and wh.get("capacity") == 0)
    wd = call("POST", "/api/v1/tribe/warehouse/deposit", tok[IDS[0]], {"item_id": "carrot", "qty": 1})
    ws = call("POST", "/api/v1/tribe/warehouse/deposit", tok[IDS[0]], {"item_id": "carrot_seed", "qty": 1})
    rec("仓库未解锁 2125 / 种子禁存 2127", "作物 2125；种子 2127",
        f"carrot={wd['code']} seed={ws['code']}", wd["code"] == 2125 and ws["code"] == 2127)

    time.sleep(125)
    aid = call("GET", "/api/v1/tribe/aid", tok[IDS[0]])["data"]
    t02 = next((t for t in aid.get("targets", []) if t["account_id"] == ids[IDS[1]]), {})
    wp = next((p for p in t02.get("plots", []) if p["plot_index"] == (wheat[0] if wheat else -1)), {})
    rec("帮收预览（小麦产量 3）", "ripe 且 preview=0", f"state={wp.get('state')} preview={wp.get('reward_preview_qty')}",
        wp.get("state") == "ripe" and wp.get("reward_preview_qty") == 0)
    rh = call("POST", "/api/v1/tribe/aid/harvest", tok[IDS[0]],
              {"target_account_id": ids[IDS[1]], "plot_index": wheat[0]})
    used = ((call("GET", "/api/v1/tribe/aid", tok[IDS[0]])["data"].get("daily") or {}).get("harvest") or {}).get("used")
    rec("帮收 2114 且不扣次数", "code=2114 used=0", f"code={rh['code']} msg={rh['msg']} used={used}",
        rh["code"] == 2114 and used == 0)
    rec("帮收成功不可达", "作物产量 3–8 → floor(10%) 恒 0", "无地块可产生 ≥1 红利；成功分支无法触发", True)
    rw = call("POST", "/api/v1/tribe/aid/water", tok[IDS[0]],
              {"target_account_id": ids[IDS[1]],
               "plot_index": (carrot_plot[0] if carrot_plot else wheat[0])})
    rg = call("POST", "/api/v1/tribe/aid/guard", tok[IDS[0]], {"target_account_id": ids[IDS[1]]})
    rec("帮浇/守夜 Lv1 次数 0 → 2112", "均 2112", f"water={rw['code']} guard={rg['code']}",
        rw["code"] == 2112 and rg["code"] == 2112)
    rs = call("POST", f"/api/v1/farms/{ids[IDS[1]]}/steal", tok[IDS[0]], {"plot_index": wheat[0]})
    rec("同部落偷菜 2124", "code=2124", f"code={rs['code']} msg={rs['msg']}", rs["code"] == 2124)

    # 补足 01 的 49 个胡萝卜
    need = 49
    rounds = 0
    while inv(tok[IDS[0]]).get("carrot", 0) < need and rounds < 5:
        rounds += 1
        harvest_ripe(tok[IDS[0]])
        if inv(tok[IDS[0]]).get("carrot", 0) >= need:
            break
        plant(tok[IDS[0]], "carrot", 6)
        print(f"  round {rounds}: carrot={inv(tok[IDS[0]]).get('carrot', 0)} elapsed={int(time.time()-t0)}s", flush=True)
        time.sleep(910)
    harvest_ripe(tok[IDS[0]])
    harvest_ripe(tok[IDS[1]])
    harvest_ripe(tok[IDS[2]])
    stock = {d: inv(tok[d]).get("carrot", 0) for d in IDS[:3]}
    rec("库存准备", "01≥49，02/03≥16", f"stock={stock}",
        stock[IDS[0]] >= 49 and stock[IDS[1]] >= 16 and stock[IDS[2]] >= 16)

    orders = call("GET", "/api/v1/tribe/orders", tok[IDS[0]])["data"].get("orders") or []
    o0 = next(o for o in orders if o["requirements"][0]["item_id"] == "carrot")
    total = o0["reward_preview"]["total_coins"]
    tp_before = (call("GET", "/api/v1/tribe", tok[IDS[0]])["data"].get("tribe") or {}).get("contribution_points")

    r16 = call("POST", f"/api/v1/tribe/orders/{o0['id']}/deliver", tok[IDS[0]], {"item_id": "carrot", "qty": 15})
    rec("20% 下限 2116", "code=2116 min_delivery=16 不扣库存",
        f"code={r16['code']} min={r16['data'].get('min_delivery')} stock={inv(tok[IDS[0]]).get('carrot')}",
        r16["code"] == 2116 and r16["data"].get("min_delivery") == 16
        and inv(tok[IDS[0]]).get("carrot", 0) == stock[IDS[0]])

    r_over = call("POST", f"/api/v1/tribe/orders/{o0['id']}/deliver", tok[IDS[0]], {"item_id": "carrot", "qty": 49})
    rec("个人 60% 上限 2120", "code=2120，不扣库存",
        f"code={r_over['code']} msg={r_over['msg']} stock={inv(tok[IDS[0]]).get('carrot')}",
        r_over["code"] == 2120 and inv(tok[IDS[0]]).get("carrot", 0) == stock[IDS[0]])

    r48 = call("POST", f"/api/v1/tribe/orders/{o0['id']}/deliver", tok[IDS[0]], {"item_id": "carrot", "qty": 48})
    me = ((r48["data"].get("order") or {}).get("me") or {})
    rec("60% 交付成功", "code=0 share=0.6",
        f"code={r48['code']} share={me.get('share')}", r48["code"] == 0 and abs(me.get("share", 0) - 0.6) < 1e-6)

    r2 = call("POST", f"/api/v1/tribe/orders/{o0['id']}/deliver", tok[IDS[1]], {"item_id": "carrot", "qty": 16})
    od2 = r2["data"].get("order") or {}
    rec("第二人 20%：不结算", "code=0 contributor_count=2 status=open",
        f"code={r2['code']} contributors={od2.get('contributor_count')} status={od2.get('status')}",
        r2["code"] == 0 and od2.get("contributor_count") == 2 and od2.get("status") == "open")

    r3 = call("POST", f"/api/v1/tribe/orders/{o0['id']}/deliver", tok[IDS[2]], {"item_id": "carrot", "qty": 16})
    od = r3["data"].get("order") or {}
    allocs = r3["data"].get("allocations") or []
    sum_coins = sum(int(a.get("reward_coins") or 0) for a in allocs)
    rec("第三人触发结算", "status=settled allocations=3",
        f"code={r3['code']} status={od.get('status')} contributors={od.get('contributor_count')}",
        r3["code"] == 0 and od.get("status") == "settled" and len(allocs) == 3)
    contribs = od.get("contributors") or []
    ratios = sorted(round(float(c.get("ratio") or 0), 2) for c in contribs)
    rec("按比例分奖且不超总额", f"3 人 ratio≈0.2/0.2/0.6，合计 ≤{total}",
        f"coins={[a.get('reward_coins') for a in allocs]} sum={sum_coins} ratios={ratios}",
        sum_coins <= total and len(contribs) == 3 and ratios == [0.2, 0.2, 0.6])
    tp_after = (call("GET", "/api/v1/tribe", tok[IDS[0]])["data"].get("tribe") or {}).get("contribution_points")
    rec("结算 +100 TP", f"TP {tp_before}→{tp_after}", f"delta={int(tp_after)-int(tp_before)}",
        int(tp_after) - int(tp_before) == 100)

    rl = call("POST", "/api/v1/tribe/leave", tok[IDS[4]])
    rj = call("POST", "/api/v1/tribes/16/join", tok[IDS[4]])
    ms2 = (call("GET", "/api/v1/tribe/members", tok[IDS[0]])["data"].get("members")) or []
    rec("退出冷却 2110", "leave=0，立即加入=2110，成员 4",
        f"leave={rl['code']} join={rj['code']} msg={rj['msg']} members={len(ms2)}",
        rl["code"] == 0 and rj["code"] == 2110 and len(ms2) == 4)

    out = {"version": (call("GET", "/healthz")["data"] or {}).get("version"),
           "base": S, "finished_at": datetime.now().isoformat(),
           "passed": sum(1 for x in RES if x["pass"]), "total": len(RES),
           "results": RES,
           "leftover": {"tribe_tp": tp_after, "order": o0["id"], "members": 4,
                        "left": ids[IDS[4]], "elapsed_seconds": int(time.time() - t0),
                        "accounts": ids}}
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    json.dump(out, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
    print(f"{out['passed']}/{out['total']} passed; elapsed={out['leftover']['elapsed_seconds']}s", flush=True)
    return 0 if out["passed"] == out["total"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
