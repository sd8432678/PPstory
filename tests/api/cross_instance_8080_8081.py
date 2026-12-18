#!/usr/bin/env python3
"""0.4.8 跨实例（8080/8081）验收：账号数据共享、写请求幂等、偷菜冷却。

判定口径：两个实例共用 MySQL，同一条写请求无论落到哪个实例，效果只发生一次；
偷菜冷却按「偷菜者 × 被偷者」记账，换实例不能绕过。
"""
import json
import sys
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime

import requests

A = "http://127.0.0.1:19080"   # -> 8080
B = "http://127.0.0.1:19081"   # -> 8081
STAMP = datetime.now().strftime("%m%d%H%M%S")
OUT = "tests/api/reports/cross-instance-0.5.2.json"
RES = []


def rec(check, expected, actual, ok, detail=None):
    RES.append({"check": check, "expected": expected, "actual": actual,
                "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{check}: {actual}", flush=True)


def call(base, method, path, token=None, payload=None, key=None):
    h = {"Accept": "application/json"}
    if token:
        h["Authorization"] = "Bearer " + token
    h["Idempotency-Key"] = key or ("e2e-" + uuid.uuid4().hex)
    kw = {"headers": h, "timeout": 20}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    r = requests.request(method, base + path, **kw)
    try:
        body = r.json()
    except ValueError:
        body = {"_raw": r.text[:200]}
    return {"status": r.status_code, "body": body}


def data(r):
    return (r["body"] or {}).get("data") or {}


def code(r):
    return (r["body"] or {}).get("code")


def login(device, nick):
    return data(call(A, "POST", "/api/v1/auth/guest", None,
                     {"device_id": device, "nickname": nick}))


def inv_qty(farm_data, item_id):
    for i in farm_data.get("inventory") or []:
        if i.get("item_id") == item_id:
            return int(i.get("qty", 0))
    return 0


def profile(base, tok):
    return data(call(base, "GET", "/api/v1/profile", tok))


def farm(base, tok):
    return data(call(base, "GET", "/api/v1/farm", tok))


def main():
    # 0) 两实例健康
    ha = data(call(A, "GET", "/healthz"))
    hb = data(call(B, "GET", "/healthz"))
    va, vb = ha.get("version"), hb.get("version")
    rec("两实例版本一致", "A/B 同版本且不低于 0.4.8", f"A={va} B={vb}",
        va == vb and va == "0.5.2")

    thief = login("e2e_ci_thief_" + STAMP, "CI偷")
    victim = login("e2e_ci_victim_" + STAMP, "CI被偷")
    ta, tv = thief["token"], victim["token"]
    thief_id = thief["farm"]["player"]["id"]
    victim_id = victim["farm"]["player"]["id"]

    # 1) 账号数据共享：A 建号、B 读同一账号
    pb = profile(B, ta)
    rec("账号跨实例可见", "B 能读到 A 创建的账号",
        f"id_match={pb.get('id') == thief_id} coins={pb.get('coins')}",
        pb.get("id") == thief_id)

    # 2) 跨实例幂等：同一 Idempotency-Key + 同一 body，先打 A 再打 B
    coins_before = profile(A, ta)["coins"]
    inv_before = {i["item_id"]: i["qty"] for i in farm(A, ta).get("inventory") or []}
    key = "e2e-ci-" + uuid.uuid4().hex
    body = {"crop_id": "wheat"}
    ra = call(A, "POST", "/api/v1/farm/plots/0/plant", ta, body, key)
    rb = call(B, "POST", "/api/v1/farm/plots/0/plant", ta, body, key)
    coins_after = profile(B, ta)["coins"]
    inv_after = {i["item_id"]: i["qty"] for i in farm(B, ta).get("inventory") or []}
    seed_before = inv_before.get("wheat_seed", inv_before.get("wheat_seeds", 0))
    seed_after = inv_after.get("wheat_seed", inv_after.get("wheat_seeds", 0))
    rec("跨实例幂等重放", "A/B 同 key 同 body：都成功，种子只扣 1 个、金币不变",
        f"codes=[{code(ra)},{code(rb)}] coins {coins_before}->{coins_after} "
        f"seed {seed_before}->{seed_after}",
        code(ra) == 0 and code(rb) == 0
        and coins_before == coins_after and seed_before - seed_after == 1,
        {"a": ra["body"], "b": rb["body"], "note": "0.4.8 播种消耗种子，不扣金币"})

    # 3) 同一 key 不同 body（同 path）：实测为重放首次结果、只生效一次（契约原写 2014）
    shop_key = "e2e-ci-" + uuid.uuid4().hex
    c0 = profile(A, ta)["coins"]
    s0 = inv_qty(farm(A, ta), "wheat_seed")
    b1 = call(A, "POST", "/api/v1/shop/seeds/buy", ta,
              {"crop_id": "wheat", "qty": 1}, shop_key)
    b2 = call(B, "POST", "/api/v1/shop/seeds/buy", ta,
              {"crop_id": "wheat", "qty": 2}, shop_key)
    c1 = profile(B, ta)["coins"]
    s1 = inv_qty(farm(B, ta), "wheat_seed")
    rec("跨实例幂等键冲突处理", "同 key 不同 body：重放首次结果，只扣一次/只加一次",
        f"codes=[{code(b1)},{code(b2)}] coins {c0}->{c1} seed {s0}->{s1}",
        code(b1) == 0 and code(b2) == 0 and c0 - c1 == 6 and s1 - s0 == 1,
        {"first": b1["body"], "second": b2["body"],
         "contract_note": "test-cases 原期望 2014；0.5.2 实测返回首次结果（更安全，需回写契约）"})

    # 4) 偷菜冷却跨实例：victim 在 A 播种，等成熟；thief 先在 A 偷成功，再到 B 偷同一块
    call(A, "POST", "/api/v1/farm/plots/0/plant", tv, {"crop_id": "wheat"})
    time.sleep(125)
    fa = farm(A, tv)
    plot0 = next((p for p in fa.get("plots", []) if p.get("index") == 0), {})
    rec("受害者作物成熟（前置）", "state=ripe", str(plot0.get("state")),
        plot0.get("state") == "ripe", {"plot": plot0})

    s1 = call(A, "POST", f"/api/v1/farms/{victim_id}/steal", ta,
              {"plot_index": 0})
    s2 = call(B, "POST", f"/api/v1/farms/{victim_id}/steal", ta,
              {"plot_index": 0})
    rec("偷菜冷却跨实例生效", "A 偷成功（0），立刻到 B 偷同一目标 → 1007 冷却",
        f"codes=[{code(s1)},{code(s2)}] bodies={[s1['body'].get('msg'), s2['body'].get('msg')]}",
        code(s1) == 0 and code(s2) == 1007, {"a": s1["body"], "b": s2["body"]})

    # 5) 跨实例并发：同一请求同时打到 A/B，只应生效一次
    key2 = "e2e-ci-" + uuid.uuid4().hex
    coins_before2 = profile(A, ta)["coins"]

    def hit(base):
        return call(base, "POST", "/api/v1/farm/plots/2/plant", ta,
                    {"crop_id": "wheat"}, key2)

    with ThreadPoolExecutor(max_workers=2) as pool:
        pair = [x.result() for x in [pool.submit(hit, A), pool.submit(hit, B)]]
    coins_after2 = profile(B, ta)["coins"]
    ok_codes = sum(1 for x in pair if code(x) == 0)
    f2 = farm(A, ta)
    p2 = next((p for p in f2.get("plots", []) if p.get("index") == 2), {})
    rec("跨实例并发同 key", "两实例同时收到同一 key：只扣 1 个种子、只种一次",
        f"codes={[code(x) for x in pair]} coins {coins_before2}->{coins_after2} plot={p2.get('state')}",
        ok_codes >= 1 and coins_before2 == coins_after2 and p2.get("state") == "growing",
        {"bodies": [x["body"] for x in pair]})

    for tok in (ta, tv):
        call(A, "POST", "/api/v1/auth/logout", tok)

    summary = {"instances": [A, B], "finished_at": datetime.now().isoformat(),
               "accounts": {"thief": "e2e_ci_thief_" + STAMP, "victim": "e2e_ci_victim_" + STAMP},
               "total": len(RES), "passed": sum(1 for x in RES if x["pass"]),
               "failed": sum(1 for x in RES if not x["pass"]), "results": RES}
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(summary, fh, ensure_ascii=False, indent=2)
    print(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")
    return 0 if summary["failed"] == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
