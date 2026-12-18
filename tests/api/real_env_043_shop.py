#!/usr/bin/env python3
"""0.4.3 种子商店验收 + 仓库出售复核。

覆盖：Lv1/Lv3 列表过滤、购买扣费加库存、金币不足 1006、未解锁 1003、
非法数量 1001、同 Idempotency-Key 重放；并复核仓库出售非 404。
"""
import json
import uuid
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
S1_DEVICE = "e2e_8iim11uh_043s1"
D1_DEVICE = "e2e_8iim11uh_042d2"
OUT = "tests/api/reports/real-env-0.4.3-shop.json"
RES = []


def rec(check, expected, actual, ok, detail=None):
    RES.append({"check": check, "expected": expected, "actual": actual,
                "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{check}: {actual}")


def call(method, path, token=None, payload=None, key=None):
    h = {"Accept": "application/json"}
    if token:
        h["Authorization"] = "Bearer " + token
    if key:
        h["Idempotency-Key"] = key
    kw = {"headers": h, "timeout": 20}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    r = requests.request(method, BASE + path, **kw)
    try:
        b = r.json()
    except ValueError:
        b = {"_raw": r.text[:200]}
    return {"status": r.status_code, "body": b,
            "replayed": r.headers.get("Idempotent-Replayed") == "true"}


def code(r):
    return (r["body"] or {}).get("code")


def data(r):
    return (r["body"] or {}).get("data") or {}


def login(device, nick):
    return data(call("POST", "/api/v1/auth/guest", None,
                     {"device_id": device, "nickname": nick})).get("token")


def snap(tok):
    p = data(call("GET", "/api/v1/profile", tok))
    f = data(call("GET", "/api/v1/farm", tok))
    return p, {i["item_id"]: i["qty"] for i in f.get("inventory") or []}


def shop(tok):
    r = call("GET", "/api/v1/shop/seeds", tok)
    return r, data(r).get("items") or []


def buy(tok, payload, key=None):
    return call("POST", "/api/v1/shop/seeds/buy", tok, payload, key)


def main():
    health = requests.get(BASE + "/healthz", timeout=10).json()
    version = (health.get("data") or {}).get("version")
    if version != "0.4.3":
        rec("版本检查", "0.4.3", str(version), False, health)
        return

    s1 = login(S1_DEVICE, "S1")
    d1 = login(D1_DEVICE, "D1")
    p1, inv1 = snap(s1)
    p3, inv3 = snap(d1)

    r1, items1 = shop(s1)
    r3, items3 = shop(d1)
    rec("Lv1 商店列表", "200/0，仅小麦，total=1",
        f"{r1['status']}/{code(r1)} total={len(items1)} "
        f"crops={[x['crop_id'] for x in items1]}",
        r1["status"] == 200 and code(r1) == 0 and len(items1) == 1
        and items1[0]["crop_id"] == "wheat" and items1[0]["unlock_level"] == 1,
        {"items": items1})
    rec("Lv3 商店列表", "含小麦/胡萝卜，不含 Lv4 土豆，全部 unlock_level<=3",
        f"crops={[x['crop_id'] for x in items3]}",
        {x["crop_id"] for x in items3} == {"wheat", "carrot"}
        and all(x["unlock_level"] <= 3 for x in items3),
        {"items": items3})
    rec("列表字段", "crop_id/crop_name/seed_item_id/price/owned/unlock_level",
        json.dumps(sorted(items1[0].keys())) if items1 else "无",
        bool(items1) and {"crop_id", "seed_item_id", "price", "owned",
                          "unlock_level"}.issubset(items1[0].keys()),
        {"first": items1[0] if items1 else None})

    # 购买成功：优先 crop_id，失败再尝试 seed_item_id
    price = items1[0]["price"]
    chosen = None
    for body in ({"crop_id": "wheat", "qty": 1},
                 {"seed_item_id": "wheat_seed", "qty": 1},
                 {"item_id": "wheat_seed", "qty": 1}):
        r = buy(s1, body)
        if code(r) == 0:
            chosen = body
            break
    pa, inva = snap(s1)
    rec("购买小麦种子×1", f"200/0，金币 -{price}，wheat_seed +1",
        f"{r['status']}/{code(r)} body={chosen} coins {p1['coins']}->{pa['coins']} "
        f"seed {inv1.get('wheat_seed', 0)}->{inva.get('wheat_seed', 0)}",
        chosen is not None and pa["coins"] == p1["coins"] - price
        and inva.get("wheat_seed", 0) == inv1.get("wheat_seed", 0) + 1,
        {"body": chosen, "resp": r["body"]})

    # 金币不足
    poor_qty = pa["coins"] // price + 100
    r = buy(s1, {"crop_id": "wheat", "qty": poor_qty})
    pb, invb = snap(s1)
    rec("金币不足", "400/1006，金币/库存不变",
        f"{r['status']}/{code(r)} coins {pa['coins']}->{pb['coins']}",
        r["status"] == 400 and code(r) == 1006
        and pb["coins"] == pa["coins"] and invb == inva,
        {"qty": poor_qty, "msg": (r["body"] or {}).get("msg")})

    # 未解锁：Lv1 买胡萝卜
    r = buy(s1, {"crop_id": "carrot", "qty": 1})
    pc, invc = snap(s1)
    rec("未解锁作物", "403/1003，金币/库存不变",
        f"{r['status']}/{code(r)} coins {pb['coins']}->{pc['coins']}",
        r["status"] == 403 and code(r) == 1003
        and pc["coins"] == pb["coins"] and invc == invb,
        {"msg": (r["body"] or {}).get("msg")})

    # 非法数量
    for qty in (0, -1):
        r = buy(s1, {"crop_id": "wheat", "qty": qty})
        pd, invd = snap(s1)
        rec(f"非法数量 qty={qty}", "400/1001，金币/库存不变",
            f"{r['status']}/{code(r)}",
            r["status"] == 400 and code(r) == 1001
            and pd["coins"] == pc["coins"] and invd == invc,
            {"msg": (r["body"] or {}).get("msg")})
        pc, invc = pd, invd

    # 幂等重放：同 key 买 2 个
    before_p, before_inv = snap(s1)
    key = "e2e-" + uuid.uuid4().hex
    first = buy(s1, {"crop_id": "wheat", "qty": 2}, key)
    mid_p, mid_inv = snap(s1)
    second = buy(s1, {"crop_id": "wheat", "qty": 2}, key)
    after_p, after_inv = snap(s1)
    rec("同 key 幂等重放", "两次 200，第二次 replayed=true，只扣 2×price、只加 2",
        f"{first['status']}/{second['status']} replayed={second['replayed']} "
        f"coins {before_p['coins']}->{after_p['coins']} "
        f"seed {before_inv.get('wheat_seed', 0)}->{after_inv.get('wheat_seed', 0)}",
        code(first) == 0 and code(second) == 0 and second["replayed"]
        and before_p["coins"] - after_p["coins"] == 2 * price
        and after_inv.get("wheat_seed", 0) - before_inv.get("wheat_seed", 0) == 2,
        {"first": first["body"], "second": second["body"]})

    # 顺手复核仓库出售（0.4.2 已验，0.4.3 再验非 404）
    sell_before_p, sell_before_inv = snap(d1)
    sr = call("POST", "/api/v1/warehouse/sell", d1,
              {"item_id": "wheat", "qty": 5}, "e2e-" + uuid.uuid4().hex)
    sell_after_p, sell_after_inv = snap(d1)
    rec("仓库出售非 404", "200/0，金币 +15，小麦 -5",
        f"{sr['status']}/{code(sr)} coins {sell_before_p['coins']}->{sell_after_p['coins']}",
        sr["status"] == 200 and code(sr) == 0
        and sell_after_p["coins"] - sell_before_p["coins"] == 15
        and sell_before_inv.get("wheat", 0) - sell_after_inv.get("wheat", 0) == 5,
        {"msg": (sr["body"] or {}).get("msg")})
    over = call("POST", "/api/v1/warehouse/sell", d1,
                {"item_id": "wheat", "qty": 99999}, "e2e-" + uuid.uuid4().hex)
    seed_sell = call("POST", "/api/v1/warehouse/sell", d1,
                     {"item_id": "wheat_seed", "qty": 1}, "e2e-" + uuid.uuid4().hex)
    rec("出售异常码", "超库存 1006 / 卖种子 1001",
        f"{code(over)} / {code(seed_sell)}",
        code(over) == 1006 and code(seed_sell) == 1001)

    for tok in (s1, d1):
        call("POST", "/api/v1/auth/logout", tok)
    summary = {"version": version, "finished_at": datetime.now().isoformat(),
               "total": len(RES), "passed": sum(1 for x in RES if x["pass"]),
               "failed": sum(1 for x in RES if not x["pass"]), "results": RES}
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(summary, fh, ensure_ascii=False, indent=2)
    print(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")


if __name__ == "__main__":
    main()
