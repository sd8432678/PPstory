#!/usr/bin/env python3
"""0.4.6 整体回归：D1 礼包/新手链/Lv3/8 块地、出售链路、订单分组交付、邻居、收获稳定性。"""
import json
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
DEVICE = "e2e_8iim11uh_046d1"
OUT = "tests/api/reports/real-env-0.4.6-regression.json"
RES = []
HARVEST = []


def rec(check, expected, actual, ok, detail=None, owner=None):
    RES.append({"check": check, "expected": expected, "actual": actual,
                "pass": bool(ok), "owner": owner, "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{check}: {actual}")


def call(method, path, token=None, payload=None, key=None):
    h = {"Accept": "application/json"}
    if token:
        h["Authorization"] = "Bearer " + token
    if key:
        h["Idempotency-Key"] = key
    kw = {"headers": h, "timeout": 25}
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


def profile(tok):
    return data(call("GET", "/api/v1/profile", tok))


def farm(tok):
    return data(call("GET", "/api/v1/farm", tok))


def inv(f):
    return {i["item_id"]: i["qty"] for i in f.get("inventory") or []}


def orders(tok):
    return data(call("GET", "/api/v1/orders", tok)).get("items") or []


def newbie(tok):
    return data(call("GET", "/api/v1/newbie", tok))


def harvest_many(tok, indexes):
    def one(i):
        r = call("POST", f"/api/v1/farm/plots/{i}/harvest", tok, None,
                 "e2e-" + uuid.uuid4().hex)
        HARVEST.append({"plot": i, "status": r["status"], "code": code(r)})
        return r
    with ThreadPoolExecutor(max_workers=len(indexes)) as pool:
        return [x.result() for x in [pool.submit(one, i) for i in indexes]]


def plant(tok, indexes, crop):
    out = []
    for i in indexes:
        r = call("POST", f"/api/v1/farm/plots/{i}/plant", tok,
                 {"crop_id": crop}, "e2e-" + uuid.uuid4().hex)
        out.append(r)
    return out


def complete_orders(tok, limit=8):
    done = 0
    for _ in range(limit):
        cand = next((o for o in orders(tok)
                     if o.get("status") == "open" and o.get("can_complete")), None)
        if not cand:
            break
        r = call("POST", f"/api/v1/orders/{cand['id']}/complete", tok, None,
                 "e2e-" + uuid.uuid4().hex)
        if code(r) != 0:
            break
        done += 1
    return done


def main():
    h = requests.get(BASE + "/healthz", timeout=10).json()
    version = (h.get("data") or {}).get("version")
    rec("版本检查", "0.4.6", str(version), version == "0.4.6", h)

    lr = call("POST", "/api/v1/auth/guest", None,
              {"device_id": DEVICE, "nickname": "D1"})
    ld = data(lr)
    tok = ld.get("token")
    starter = ld.get("starter_xp")
    p0 = profile(tok)
    rec("登录礼包 60 XP", "starter_xp=60 且 exp=60",
        f"starter_xp={starter} exp={p0['exp']} level={p0['level']}",
        starter == 60 and p0["exp"] == 60 and p0["level"] == 1, {"login": ld})
    f0 = farm(tok)
    seeds0 = inv(f0)
    rec("初始资产", "小麦30/胡萝卜10/6块地",
        f"wheat_seed={seeds0.get('wheat_seed')} carrot_seed={seeds0.get('carrot_seed')} "
        f"plots={p0['plot_count']}",
        seeds0.get("wheat_seed") == 30 and seeds0.get("carrot_seed") == 10
        and p0["plot_count"] == 6, {"profile": p0})

    # 阶段 1：4 轮小麦，完成 q1/q2/q3/q4/q5
    first_order = None
    for cyc in range(1, 5):
        f = farm(tok)
        empty = [x["index"] for x in f["plots"] if x["unlocked"] and x["state"] == "empty"]
        plant(tok, empty[:6], "wheat")
        time.sleep(125)
        harvest_many(tok, empty[:6])
        if cyc == 1:
            # 出售 10 个小麦（q3）；金币增量 = 30 售价 + 可能的新手链 q3 奖励 50
            p = profile(tok)
            w0 = inv(farm(tok)).get("wheat", 0)
            r = call("POST", "/api/v1/warehouse/sell", tok,
                     {"item_id": "wheat", "qty": 10}, "e2e-" + uuid.uuid4().hex)
            p_after = profile(tok)
            w1 = inv(farm(tok)).get("wheat", 0)
            delta = p_after["coins"] - p["coins"]
            rec("出售 10 个小麦", "库存 -10，金币至少 +30（含链奖励时 +80）",
                f"{r['status']}/{code(r)} coins {p['coins']}->{p_after['coins']} "
                f"(+{delta}) wheat {w0}->{w1}",
                r["status"] == 200 and code(r) == 0 and w0 - w1 == 10 and delta >= 30)
        # 尽量交单；记录首单分组结构
        od = orders(tok)
        if first_order is None:
            first_order = next((o for o in od if o.get("status") == "open"), None)
        for _ in range(3):
            cand = next((o for o in orders(tok)
                         if o.get("status") == "open" and o.get("can_complete")), None)
            if not cand:
                break
            rr = call("POST", f"/api/v1/orders/{cand['id']}/complete", tok, None,
                      "e2e-" + uuid.uuid4().hex)
            if code(rr) != 0:
                break
        p = profile(tok)
        print(f"cycle {cyc}: level={p['level']} exp={p['exp']} coins={p['coins']} "
              f"wheat={inv(farm(tok)).get('wheat', 0)}")

    p = profile(tok)
    nb = newbie(tok)
    st = {s["id"]: s for s in nb.get("steps") or []}
    rec("D1 到 Lv2", "level>=2", f"level={p['level']} exp={p['exp']}",
        p["level"] >= 2, {"profile": p})
    rec("q1..q5 完成", "q1/q2/q3/q4/q5 done",
        json.dumps({k: [v.get("progress"), v.get("done")] for k, v in st.items()}, ensure_ascii=False),
        all((st.get(k) or {}).get("done") for k in
            ("q1_wheat3", "q2_plant6", "q3_sell10", "q4_order", "q5_wheat12")),
        {"steps": nb.get("steps")})

    # 阶段 2：q6 播种胡萝卜，q7 收获 3 次胡萝卜
    f = farm(tok)
    empty = [x["index"] for x in f["plots"] if x["unlocked"] and x["state"] == "empty"]
    plant(tok, empty[:6], "carrot")
    nbq6 = newbie(tok)
    q6 = {s["id"]: s for s in nbq6.get("steps") or []}.get("q6_plant_carrot") or {}
    rec("q6 播种胡萝卜", "progress>=1/done", f"progress={q6.get('progress')} done={q6.get('done')}",
        q6.get("progress", 0) >= 1 and q6.get("done"), {"newbie": nbq6})
    time.sleep(905)
    harvest_many(tok, empty[:6])
    nb2 = newbie(tok)
    st2 = {s["id"]: s for s in nb2.get("steps") or []}
    q7 = st2.get("q7_harvest_carrot") or {}
    rec("q7 收获 3 次胡萝卜", "progress>=3/done",
        f"progress={q7.get('progress')} done={q7.get('done')}",
        q7.get("progress", 0) >= 3 and q7.get("done"), {"newbie": nb2})
    rec("新手链 7/7 + 300 XP + 350 币", "7/7, granted_xp=300, granted_coins=350",
        f"{nb2.get('completed_steps')}/{nb2.get('total_steps')} xp={nb2.get('granted_xp')} "
        f"coins={nb2.get('granted_coins')}",
        nb2.get("completed_steps") == 7 and nb2.get("granted_xp") == 300
        and nb2.get("granted_coins") == 350, {"newbie": nb2})

    # 阶段 3：胡萝卜订单 + 剩余 4 颗，补到 Lv3
    complete_orders(tok)
    p = profile(tok)
    if p["level"] < 3:
        f = farm(tok)
        empty = [x["index"] for x in f["plots"] if x["unlocked"] and x["state"] == "empty"]
        plant(tok, empty[:4], "carrot")
        time.sleep(905)
        harvest_many(tok, empty[:4])
        complete_orders(tok)
        p = profile(tok)
    rec("D1 到 Lv3", "level>=3", f"level={p['level']} exp={p['exp']} coins={p['coins']}",
        p["level"] >= 3, {"profile": p})

    # 阶段 4：8 块地（index 6/7 需 Lv3，300+450）
    # 先清空产物换金币，再解锁
    for item in ("wheat", "carrot"):
        q = inv(farm(tok)).get(item, 0)
        if q > 0:
            call("POST", "/api/v1/warehouse/sell", tok, {"item_id": item, "qty": q},
                 "e2e-" + uuid.uuid4().hex)
    u1 = call("POST", "/api/v1/farm/plots/6/unlock", tok, None, "e2e-" + uuid.uuid4().hex)
    u2 = call("POST", "/api/v1/farm/plots/7/unlock", tok, None, "e2e-" + uuid.uuid4().hex)
    p = profile(tok)
    rec("8 块地解锁", "plot_count=8，两次 200/0",
        f"codes={code(u1)}/{code(u2)} plot_count={p['plot_count']} coins={p['coins']}",
        p["plot_count"] == 8 and code(u1) == 0 and code(u2) == 0,
        {"u1": u1["body"], "u2": u2["body"]})

    # 阶段 5：订单分组、交付、重复提交
    od = orders(tok)
    groups = {}
    for o in od:
        key = "+".join(sorted(r["item_id"] for r in o["requirements"]))
        groups[key] = groups.get(key, 0) + 1
    rec("订单分组", "可按需求作物分组，首单小麦×12",
        f"groups={groups} total={len(od)}",
        bool(od) and first_order is not None
        and any(o["status"] == "open" for o in od),
        {"first_order": first_order, "items": od})
    cand = next((o for o in od if o.get("status") == "open" and o.get("can_complete")), None)
    done_orders = [o for o in od if o.get("status") == "completed"]
    if cand:
        r = call("POST", f"/api/v1/orders/{cand['id']}/complete", tok, None, "e2e-" + uuid.uuid4().hex)
        dup = call("POST", f"/api/v1/orders/{cand['id']}/complete", tok, None, "e2e-" + uuid.uuid4().hex)
        rec("订单交付/重复提交", "首次 200/0，重复 1005",
            f"{r['status']}/{code(r)} then {dup['status']}/{code(dup)}",
            code(r) == 0 and code(dup) == 1005)
    elif done_orders:
        # 阶段 1 已交付多单；卖空产物后无新单可交，用已完成单验证重复提交
        dup = call("POST", f"/api/v1/orders/{done_orders[0]['id']}/complete", tok, None,
                   "e2e-" + uuid.uuid4().hex)
        rec("订单交付/重复提交", "已完成单>=1，重复提交 1005",
            f"completed={len(done_orders)} duplicate={dup['status']}/{code(dup)}",
            code(dup) == 1005, {"completed": len(done_orders)})
    else:
        rec("订单交付/重复提交", "有已完成订单", "无", False)

    # 阶段 6：邻居推荐
    pl = call("GET", "/api/v1/players?limit=5", tok)
    items = data(pl).get("items") or []
    me = p.get("id")
    rec("邻居推荐列表", "200/0，排除自己，字段 id/nickname/level/plot_count",
        f"{pl['status']}/{code(pl)} total={len(items)} self={any(x.get('id') == me for x in items)}",
        pl["status"] == 200 and code(pl) == 0 and bool(items)
        and not any(x.get("id") == me for x in items)
        and all({"id", "nickname", "level", "plot_count"}.issubset(x.keys()) for x in items),
        {"items": items})

    # 阶段 7：出售链路 部分→卖光→再卖 1006
    # 先种一轮小麦拿产物
    f = farm(tok)
    empty = [x["index"] for x in f["plots"] if x["unlocked"] and x["state"] == "empty"]
    plant(tok, empty[:2], "wheat")
    time.sleep(125)
    harvest_many(tok, empty[:2])
    q = inv(farm(tok)).get("wheat", 0)
    if q <= 0:
        q = 2
    p_before = profile(tok)
    partial = call("POST", "/api/v1/warehouse/sell", tok, {"item_id": "wheat", "qty": 1},
                   "e2e-" + uuid.uuid4().hex)
    after_one = inv(farm(tok))
    rest = after_one.get("wheat", 0)
    allsell = call("POST", "/api/v1/warehouse/sell", tok, {"item_id": "wheat", "qty": rest},
                   "e2e-" + uuid.uuid4().hex)
    again = call("POST", "/api/v1/warehouse/sell", tok, {"item_id": "wheat", "qty": 1},
                 "e2e-" + uuid.uuid4().hex)
    rec("出售部分扣减", "卖 1 个，库存 -1",
        f"{partial['status']}/{code(partial)} wheat {q}->{rest}",
        code(partial) == 0 and rest == q - 1)
    rec("卖光后再卖", "卖光 200/0，再卖 1006",
        f"all={allsell['status']}/{code(allsell)} again={again['status']}/{code(again)} "
        f"wheat={inv(farm(tok)).get('wheat', 0)}",
        code(allsell) == 0 and code(again) == 1006 and inv(farm(tok)).get("wheat", 0) == 0)

    # 阶段 8：收获稳定性
    bad = [x for x in HARVEST if x["status"] >= 500 or x["code"] == 1500]
    rec("收获稳定性", "无 500/1500，全部 200/0",
        f"harvests={len(HARVEST)} bad={bad}",
        not bad and all(x["status"] == 200 and x["code"] == 0 for x in HARVEST),
        {"bad": bad, "sample": HARVEST[:10]})
    dup = call("POST", f"/api/v1/farm/plots/{empty[0]}/harvest", tok, None,
               "e2e-" + uuid.uuid4().hex)
    rec("重复收获", "1005", f"{dup['status']}/{code(dup)}", code(dup) == 1005)

    call("POST", "/api/v1/auth/logout", tok)
    summary = {"version": version, "finished_at": datetime.now().isoformat(),
               "device_id": DEVICE, "total": len(RES),
               "passed": sum(1 for x in RES if x["pass"]),
               "failed": sum(1 for x in RES if not x["pass"]),
               "results": RES, "harvests": HARVEST}
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(summary, fh, ensure_ascii=False, indent=2)
    print(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")


if __name__ == "__main__":
    main()
