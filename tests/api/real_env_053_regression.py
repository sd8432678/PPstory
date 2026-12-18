#!/usr/bin/env python3
"""0.5.3 线上回归（8080/8081，8082 短 TTL 补充验证）。

覆盖：七系统主流程、订单 TTL 结构、短 TTL 过期、偷菜与列表缓存延迟、
跨实例会话/库存一致性、幂等。全部使用全新 e2e_ 账号，不碰 D1 冻结账号。

依赖：requests；网络需能访问 150.158.110.58:8080/8081/8082
（沙箱内可设置 HTTP_PROXY=http://127.0.0.1:18080）。
"""
import json
import os
import statistics
import time
import uuid
from datetime import datetime

import requests

A = "http://150.158.110.58:8080"
B = "http://150.158.110.58:8081"
TTL = "http://150.158.110.58:8082"
STAMP = datetime.now().strftime("%m%d%H%M%S")
OUT = "tests/api/reports/real-env-0.5.3-regression.json"
RES = []
SKIP = []


def rec(name, expected, actual, ok, detail=None):
    RES.append({"check": name, "expected": expected, "actual": actual,
                "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{name}: {actual}", flush=True)


def call(base, method, path, token=None, payload=None, key=None):
    h = {"Accept": "application/json", "Idempotency-Key": key or ("e2e-" + uuid.uuid4().hex)}
    if token:
        h["Authorization"] = "Bearer " + token
    kw = {"headers": h, "timeout": 25}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    t0 = time.perf_counter()
    r = requests.request(method, base + path, **kw)
    ms = (time.perf_counter() - t0) * 1000
    try:
        body = r.json()
    except ValueError:
        body = {"_raw": r.text[:200]}
    return {"status": r.status_code, "body": body, "ms": ms}


def data(r):
    return (r["body"] or {}).get("data") or {}


def code(r):
    return (r["body"] or {}).get("code")


def msg(r):
    return (r["body"] or {}).get("msg", "")


def login(base, dev, nick):
    d = data(call(base, "POST", "/api/v1/auth/guest", None,
                  {"device_id": dev, "nickname": nick}))
    return d.get("token"), d


def inv(farm_data):
    return {i.get("item_id"): int(i.get("qty", 0)) for i in farm_data.get("inventory") or []}


def main():
    # 0) 版本
    va = data(call(A, "GET", "/healthz")).get("version")
    vb = data(call(B, "GET", "/healthz")).get("version")
    vt = data(call(TTL, "GET", "/healthz")).get("version")
    rec("三实例版本 0.5.3", "8080/8081/8082 = 0.5.3",
        f"A={va} B={vb} TTL={vt}", va == vb == vt == "0.5.3")

    tag = "e2e_053_main_" + STAMP
    tok, d = login(A, tag, "053主号")
    player = d["farm"]["player"]
    farm = d["farm"]
    rec("游客登录 + 新手礼包", "新号 exp=60（starter_xp）",
        f"level={player['level']} exp={player['exp']} coins={player['coins']} starter_xp={d.get('starter_xp')}",
        int(player["exp"]) == 60 and d.get("starter_xp") == 60)
    rec("24 格 / 开局 6 解锁", "plots=24 unlocked=6",
        f"plots={len(farm['plots'])} unlocked={sum(1 for p in farm['plots'] if p.get('unlocked'))}",
        len(farm["plots"]) == 24 and sum(1 for p in farm["plots"] if p.get("unlocked")) == 6)

    nb = data(call(A, "GET", "/api/v1/newbie", tok))
    steps = nb.get("steps") or []
    rec("新手链 7 步", "steps=7，completed=0",
        f"steps={len(steps)} completed={nb.get('completed_steps')}",
        len(steps) == 7 and int(nb.get("completed_steps") or 0) == 0)

    # 1) 播种 6 块 → 等成熟 → 收获
    planted = []
    for i in range(6):
        r = call(A, "POST", f"/api/v1/farm/plots/{i}/plant", tok, {"crop_id": "wheat"})
        if code(r) == 0:
            planted.append(i)
    rec("六块地播种", "6 块全部成功", f"planted={planted}", len(planted) == 6)

    deadline = time.time() + 200
    harvested = 0
    while time.time() < deadline and harvested < len(planted):
        farm = data(call(A, "GET", "/api/v1/farm", tok))
        ripe = [int(p["index"]) for p in farm.get("plots") or []
                if int(p["index"]) in planted and p.get("state") == "ripe"]
        for idx in sorted(ripe):
            r = call(A, "POST", f"/api/v1/farm/plots/{idx}/harvest", tok)
            if code(r) == 0:
                harvested += 1
        if harvested >= len(planted):
            break
        time.sleep(5)
    farm = data(call(A, "GET", "/api/v1/farm", tok))
    got_wheat = inv(farm).get("wheat", 0)
    rec("按 ripe_at 成熟并收获", "6 块全收，小麦 ≥18",
        f"harvested={harvested}/{len(planted)} wheat={got_wheat}",
        harvested == len(planted) and got_wheat >= 18)

    # 2) 订单：结构 + 交付
    orders = data(call(A, "GET", "/api/v1/orders", tok)).get("items") or []
    ttl_list = [(int(o["expires_at"]) - int(o["created_at"])) / 1000
                for o in orders if int(o.get("expires_at") or 0) > 0]
    first_zero = [o for o in orders if int(o.get("expires_at") or 0) == 0]
    rec("订单 TTL 结构", "非首单 86400s；首单 expires_at=0",
        f"ttls={ttl_list} first_zero={len(first_zero)}",
        bool(first_zero) and all(abs(t - 86400) <= 2 for t in ttl_list))
    SKIP.append({"check": "4:00 每日刷新",
                 "reason": "非 4:00 窗口，不构造伪数据；本轮仅验证 TTL=24h 与首单不过期",
                 "need": "4:00 前后各一次观测"})

    target = next((o for o in orders if o.get("status") == "open"
                   and all(inv(farm).get(r["item_id"], 0) >= int(r["qty"])
                           for r in o.get("requirements") or [])), None)
    coins_before_order = int(data(call(A, "GET", "/api/v1/profile", tok))["coins"])
    if target:
        r = call(A, "POST", f"/api/v1/orders/{target['id']}/complete", tok)
        coins_after_order = int(data(call(A, "GET", "/api/v1/profile", tok))["coins"])
        rec("订单交付", "code=0，金币按奖励增加",
            f"order={target['id']} code={code(r)} coins {coins_before_order}->{coins_after_order}",
            code(r) == 0 and coins_after_order > coins_before_order,
            {"reward": target.get("reward_coins")})
    else:
        rec("订单交付", "存在可交订单", "无可交订单", False)

    # 3) 仓库出售：部分 / 卖光 / 超卖 1006 / 卖种子 1001
    farm = data(call(A, "GET", "/api/v1/farm", tok))
    wheat_now = inv(farm).get("wheat", 0)
    coins0 = int(data(call(A, "GET", "/api/v1/profile", tok))["coins"])
    part = max(1, wheat_now // 3)
    r1 = call(A, "POST", "/api/v1/warehouse/sell", tok, {"item_id": "wheat", "qty": part})
    coins1 = int(data(call(A, "GET", "/api/v1/profile", tok))["coins"])
    rest = wheat_now - part
    r2 = call(A, "POST", "/api/v1/warehouse/sell", tok, {"item_id": "wheat", "qty": rest})
    coins2 = int(data(call(A, "GET", "/api/v1/profile", tok))["coins"])
    r3 = call(A, "POST", "/api/v1/warehouse/sell", tok, {"item_id": "wheat", "qty": 1})
    r4 = call(A, "POST", "/api/v1/warehouse/sell", tok, {"item_id": "wheat_seed", "qty": 1})
    rec("出售部分扣减", f"卖 {part} 个，金币增加 3*{part}",
        f"code={code(r1)} coins {coins0}->{coins1}",
        code(r1) == 0 and int(coins1 - coins0) == 3 * part)
    rec("卖光剩余", f"卖 {rest} 个，金币增加 3*{rest}",
        f"code={code(r2)} coins {coins1}->{coins2}",
        code(r2) == 0 and int(coins2 - coins1) == 3 * rest)
    rec("超库存出售 1006", "code=1006", f"code={code(r3)} msg={msg(r3)}", code(r3) == 1006)
    rec("卖种子 1001", "code=1001", f"code={code(r4)} msg={msg(r4)}", code(r4) == 1001)

    # 4) 商店：列表 / 购买 / 未解锁作物
    shop = data(call(A, "GET", "/api/v1/shop/seeds", tok)).get("items") or []
    coins_b = int(data(call(A, "GET", "/api/v1/profile", tok))["coins"])
    seed_b = inv(data(call(A, "GET", "/api/v1/farm", tok))).get("wheat_seed", 0)
    rb = call(A, "POST", "/api/v1/shop/seeds/buy", tok, {"crop_id": "wheat", "qty": 1})
    coins_a = int(data(call(A, "GET", "/api/v1/profile", tok))["coins"])
    seed_a = inv(data(call(A, "GET", "/api/v1/farm", tok))).get("wheat_seed", 0)
    locked = [s["crop_id"] for s in shop if int(s.get("unlock_level", 1)) > 1]
    rl = call(A, "POST", "/api/v1/shop/seeds/buy", tok, {"crop_id": "carrot", "qty": 1})
    rec("商店列表按等级过滤", "Lv1 不含未解锁作物",
        f"items={[s['crop_id'] for s in shop]} locked={locked}",
        "carrot" not in [s["crop_id"] for s in shop])
    rec("购买扣费加库存", "金币 -6，小麦种子 +1",
        f"code={code(rb)} coins {coins_b}->{coins_a} seed {seed_b}->{seed_a}",
        code(rb) == 0 and coins_b - coins_a == 6 and seed_a - seed_b == 1)
    rec("购买未解锁作物 1003", "code=1003",
        f"code={code(rl)} msg={msg(rl)}", code(rl) == 1003)

    # 5) 等级解锁门槛（Lv1 尝试第 7 块）
    ru = call(A, "POST", "/api/v1/farm/plots/6/unlock", tok)
    rec("第 7 块等级门槛", "Lv1 尝试 → 1003",
        f"code={code(ru)} msg={msg(ru)}", code(ru) == 1003)

    # 6) 偷菜 + 列表缓存延迟
    thief_tok, _ = login(A, "e2e_053_thief_" + STAMP, "053小偷")
    p1 = call(A, "GET", "/api/v1/players?limit=20", thief_tok)
    p2 = call(A, "GET", "/api/v1/players?limit=20", thief_tok)
    p3 = call(A, "GET", "/api/v1/players?limit=20", thief_tok)
    npcs = [p for p in (data(p1).get("items") or []) if p.get("npc")]
    lat = [round(p1["ms"], 1), round(p2["ms"], 1), round(p3["ms"], 1)]
    rec("邻居列表缓存延迟", "返回 3 NPC；后续请求不慢于首次",
        f"npc={len(npcs)} latency_ms={lat}",
        len(npcs) == 3 and lat[2] <= lat[0] * 1.5 + 50,
        {"samples": lat, "avg": round(statistics.mean(lat), 1)})

    steal = {"ok": None, "cooldown": None, "ms": None}
    if npcs:
        npc = npcs[0]
        f = data(call(A, "GET", f"/api/v1/farms/{npc['id']}", thief_tok))
        ripe = [int(p["index"]) for p in f.get("plots") or [] if p.get("state") == "ripe"]
        if ripe:
            rs = call(A, "POST", f"/api/v1/farms/{npc['id']}/steal", thief_tok,
                      {"plot_index": ripe[0]})
            steal["ok"], steal["ms"] = code(rs), round(rs["ms"], 1)
            rc = call(A, "POST", f"/api/v1/farms/{npc['id']}/steal", thief_tok,
                      {"plot_index": ripe[0]})
            steal["cooldown"] = code(rc)
    rec("NPC 偷菜与冷却", "首次 0，立刻再偷 1007",
        f"code={steal['ok']} cooldown={steal['cooldown']} ms={steal['ms']}",
        steal["ok"] == 0 and steal["cooldown"] == 1007, steal)

    # 7) 跨实例会话与库存一致性
    pB = call(B, "GET", "/api/v1/profile", tok)
    rec("会话跨实例有效", "8080 的 token 在 8081 可读 profile",
        f"http={pB['status']} code={code(pB)} level={data(pB).get('level')}",
        code(pB) == 0)
    invA = inv(data(call(A, "GET", "/api/v1/farm", tok)))
    invB = inv(data(call(B, "GET", "/api/v1/farm", tok)))
    rec("库存跨实例一致", "同账号 A/B 库存一致",
        f"wheat_seed A={invA.get('wheat_seed')} B={invB.get('wheat_seed')}",
        invA.get("wheat_seed") == invB.get("wheat_seed"))
    key = "e2e-ci-" + uuid.uuid4().hex
    seed0 = invB.get("wheat_seed", 0)
    rA = call(A, "POST", "/api/v1/farm/plots/1/plant", tok, {"crop_id": "wheat"}, key)
    rB = call(B, "POST", "/api/v1/farm/plots/1/plant", tok, {"crop_id": "wheat"}, key)
    seed1 = inv(data(call(A, "GET", "/api/v1/farm", tok))).get("wheat_seed", 0)
    rec("跨实例幂等重放", "同 key 两次均 0，种子只扣 1",
        f"codes=[{code(rA)},{code(rB)}] seed {seed0}->{seed1}",
        code(rA) == 0 and code(rB) == 0 and seed0 - seed1 == 1)

    # 8) 8082 短 TTL 过期（0.5.3 仍为 120s）
    ttl_tok, _ = login(TTL, "e2e_053_ttl_" + STAMP, "053TTL")
    o0 = data(call(TTL, "GET", "/api/v1/orders", ttl_tok)).get("items") or []
    ttl_s = [(int(o["expires_at"]) - int(o["created_at"])) / 1000 for o in o0 if int(o.get("expires_at") or 0) > 0]
    open0 = sum(1 for o in o0 if o.get("status") == "open")
    time.sleep(132)
    o1 = data(call(TTL, "GET", "/api/v1/orders", ttl_tok)).get("items") or []
    open1 = sum(1 for o in o1 if o.get("status") == "open" and int(o.get("expires_at") or 0) > 0)
    rec("8082 短 TTL 过期", "TTL=120s；过期后 TTL 订单槽位清空且不立即补",
        f"ttl={ttl_s} open {open0}->{open1}",
        bool(ttl_s) and all(abs(t - 120) <= 2 for t in ttl_s) and open1 == 0,
        {"orders_after": [(o.get("id"), o.get("status")) for o in o1]})

    for t in (tok, thief_tok, ttl_tok):
        call(A, "POST", "/api/v1/auth/logout", t)

    summary = {"version": va, "instances": [A, B, TTL],
               "accounts": [tag, "e2e_053_thief_" + STAMP, "e2e_053_ttl_" + STAMP],
               "finished_at": datetime.now().isoformat(),
               "total": len(RES), "passed": sum(1 for x in RES if x["pass"]),
               "failed": sum(1 for x in RES if not x["pass"]), "results": RES,
               "skipped": SKIP}
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(summary, fh, ensure_ascii=False, indent=2)
    print(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")
    return 0 if summary["failed"] == 0 else 1


if __name__ == "__main__":
    raise SystemExit(main())
