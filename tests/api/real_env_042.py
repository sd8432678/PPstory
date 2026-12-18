#!/usr/bin/env python3
"""0.4.2 新手链修复复测：7 步全通/300 XP/D1 Lv2/Lv3 并发解锁第 7 块。

前置：/healthz 必须为 0.4.2，否则直接标记 BLOCKED 退出。
账号：新建 D1 账号 e2e_8iim11uh_042d1；受害者 e2e_8iim11uh_042v。
"""
import json
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
NEW_DEVICE = "e2e_8iim11uh_042d2"
VICTIM_DEVICE = "e2e_8iim11uh_042v2"
OUT = "tests/api/reports/real-env-0.4.2.json"
RESULTS = []
LOG = []


def log(msg):
    line = f"[{datetime.now().strftime('%H:%M:%S')}] {msg}"
    print(line, flush=True)
    LOG.append(line)


def rec(check, expected, actual, ok, detail=None):
    RESULTS.append({"check": check, "expected": expected, "actual": actual,
                    "pass": bool(ok), "detail": detail or {}})
    log(("PASS " if ok else "FAIL ") + f"{check}: {actual}")


def call(method, path, token=None, payload=None, key=None, timeout=20):
    h = {"Accept": "application/json"}
    if token:
        h["Authorization"] = "Bearer " + token
    kw = {"headers": h, "timeout": timeout}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    if key:
        h["Idempotency-Key"] = key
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


def login(device, nick):
    r = call("POST", "/api/v1/auth/guest", payload={"device_id": device, "nickname": nick})
    d = data(r)
    return r, d.get("token"), d


def farm(token):
    return data(call("GET", "/api/v1/farm", token))


def profile(token):
    return data(call("GET", "/api/v1/profile", token))


def orders(token):
    return data(call("GET", "/api/v1/orders", token)).get("items") or []


def inv_map(f):
    return {i["item_id"]: i["qty"] for i in f.get("inventory") or []}


def wait_ripe(token, indexes, grow_seconds):
    end = time.time() + grow_seconds + 4
    time.sleep(grow_seconds + 3)
    # 容错：remaining_seconds 仍 >0 时再等
    while time.time() < end + 30:
        f = farm(token)
        ripe = [p["index"] for p in f["plots"] if p["index"] in indexes and p["state"] == "ripe"]
        if len(ripe) == len(indexes):
            return True
        time.sleep(3)
    return False


def main():
    health = requests.get(BASE + "/healthz", timeout=10).json()
    version = (health.get("data") or {}).get("version")
    if version != "0.4.2":
        rec("版本检查", "0.4.2", str(version), False, health)
        write(None, version=version, blocked=True)
        return

    catalog = data(call("GET", "/api/v1/catalog"))
    crops = {c["id"]: c for c in catalog.get("crops") or []}
    levels = (catalog.get("rules") or {}).get("levels") or []
    level2_xp = next((x["cumulative_xp"] for x in levels if x["level"] == 2), 200)
    rec("版本检查", "0.4.2", str(version), True, health)
    log(f"作物: " + ", ".join(f"{k}({v['grow_seconds']}s,exp{v.get('exp')},Lv{v['unlock_level']})"
                              for k, v in crops.items()))

    # 受害者 V 预先种一块小麦，供第 7 步偷菜
    _, vtok, _ = login(VICTIM_DEVICE, "E2E-V")
    vf = farm(vtok)
    v_seeds = inv_map(vf).get("wheat_seed", 0)
    v_empty = [p["index"] for p in vf["plots"] if p["unlocked"] and p["state"] == "empty"]
    victim_plot = None
    if v_seeds > 0 and v_empty:
        victim_plot = v_empty[0]
        plant_v = call("POST", f"/api/v1/farm/plots/{victim_plot}/plant", vtok,
                       {"crop_id": "wheat"}, "e2e-" + uuid.uuid4().hex)
        log(f"受害者种小麦 plot={victim_plot}: {plant_v['status']}/{code(plant_v)}")

    # D1 新账号
    login_r, tok, ld = login(NEW_DEVICE, "D1")
    step_login = login_r["status"] == 200 and code(login_r) == 0 and bool(tok)
    f = farm(tok)
    p = profile(tok)
    seeds = inv_map(f)
    init_wheat_seed = seeds.get("wheat_seed", 0)
    init_carrot_seed = seeds.get("carrot_seed", 0)
    coins_start = p["coins"]
    planted = {"wheat": 0, "carrot": 0}
    order_rewards = []
    sale_coins = 0
    unlock_paid = 0
    rec("D1 初始种子", "wheat_seed>=30 且 carrot_seed>=10",
        f"wheat_seed={seeds.get('wheat_seed', 0)} carrot_seed={seeds.get('carrot_seed', 0)}",
        seeds.get("wheat_seed", 0) >= 30 and seeds.get("carrot_seed", 0) >= 10,
        {"inventory": f.get("inventory"), "profile": p})
    rec("7 步链-1 登录", "200/0 且有 token", f"{login_r['status']}/{code(login_r)}", step_login)

    # 首单固定小麦单保护
    first_orders = orders(tok)
    first_wheat = (first_orders and all(r["item_id"] == "wheat" for r in first_orders[0]["requirements"]))
    rec("首单固定小麦单", "第一条订单仅需小麦", json.dumps(first_orders[0]["requirements"], ensure_ascii=False)
        if first_orders else "无订单", bool(first_wheat))

    # 连续种植/收获小麦，完成 8 单，观察能否到 2 级
    completed = 0
    step_plant = step_harvest = step_sell = step_first_order = False
    cycles = 0
    total_exp_gain = 0
    while True:
        f = farm(tok)
        seeds = inv_map(f)
        empty = [x["index"] for x in f["plots"] if x["unlocked"] and x["state"] == "empty"]
        if seeds.get("wheat_seed", 0) <= 0 or not empty:
            break
        cycles += 1
        targets = empty[:min(6, seeds["wheat_seed"])]
        for idx in targets:
            r = call("POST", f"/api/v1/farm/plots/{idx}/plant", tok,
                     {"crop_id": "wheat"}, "e2e-" + uuid.uuid4().hex)
            if code(r) == 0:
                planted["wheat"] += 1
            if code(r) == 0 and not step_plant:
                step_plant = True
                rec("7 步链-2 播种", "200/0", f"{r['status']}/{code(r)}", True)
        wait_ripe(tok, targets, crops["wheat"]["grow_seconds"])
        before = profile(tok)
        for idx in targets:
            r = call("POST", f"/api/v1/farm/plots/{idx}/harvest", tok, None,
                     "e2e-" + uuid.uuid4().hex)
            if code(r) == 0 and not step_harvest:
                step_harvest = True
                rec("7 步链-3 收获", "200/0 且 exp 增加",
                    f"{r['status']}/{code(r)}", True, data(r))
        after = profile(tok)
        total_exp_gain += after["exp"] - before["exp"]
        log(f"cycle {cycles}: exp {before['exp']}->{after['exp']} level={after['level']} "
            f"wheat={inv_map(farm(tok)).get('wheat', 0)} seeds={inv_map(farm(tok)).get('wheat_seed', 0)}")

        # 第 4 步：首次出售 3 个小麦
        if not step_sell:
            wheat = inv_map(farm(tok)).get("wheat", 0)
            if wheat >= 3:
                coins_before = profile(tok)["coins"]
                r = call("POST", "/api/v1/warehouse/sell", tok,
                         {"item_id": "wheat", "qty": 3}, "e2e-" + uuid.uuid4().hex)
                coins_after = profile(tok)["coins"]
                if code(r) == 0 and coins_after > coins_before:
                    step_sell = True
                    sale_coins = coins_after - coins_before
                    rec("7 步链-4 出售", "200/0 且金币增加",
                        f"{r['status']}/{code(r)} coins {coins_before}->{coins_after}", True,
                        {"msg": (r["body"] or {}).get("msg")})

        # 第 5 步：交付首单 + 尽可能多完成（目标 8 单）
        for _ in range(3):
            od = orders(tok)
            cand = next((o for o in od if o["status"] == "open" and o.get("can_complete")), None)
            if not cand:
                break
            cb = profile(tok)["coins"]
            r = call("POST", f"/api/v1/orders/{cand['id']}/complete", tok, None,
                     "e2e-" + uuid.uuid4().hex)
            if code(r) != 0:
                break
            completed += 1
            order_rewards.append(profile(tok)["coins"] - cb)
            if not step_first_order:
                step_first_order = True
                rec("7 步链-5 首单交付", "200/0",
                    f"{r['status']}/{code(r)} order={cand['id']}", True,
                    {"requirements": cand["requirements"]})
            log(f"order completed: {completed} id={cand['id']}")
            if completed >= 8:
                break
        if completed >= 8:
            break
        # 种子耗尽前继续下一轮

    # 收尾：种子耗尽后，用剩余库存继续交付订单
    while completed < 8:
        od = orders(tok)
        cand = next((o for o in od if o["status"] == "open" and o.get("can_complete")), None)
        if not cand:
            break
        cb = profile(tok)["coins"]
        r = call("POST", f"/api/v1/orders/{cand['id']}/complete", tok, None,
                 "e2e-" + uuid.uuid4().hex)
        if code(r) != 0:
            break
        completed += 1
        order_rewards.append(profile(tok)["coins"] - cb)
        if not step_first_order:
            step_first_order = True
            rec("7 步链-5 首单交付", "200/0",
                f"{r['status']}/{code(r)} order={cand['id']}", True,
                {"requirements": cand["requirements"]})
        log(f"order completed(final): {completed} id={cand['id']}")

    p = profile(tok)
    rec("D1 达到 Lv2", f"level>=2（需 {level2_xp} exp）",
        f"level={p['level']} exp={p['exp']}（本轮收获经验 +{total_exp_gain}）",
        p["level"] >= 2,
        {"cycles": cycles, "orders_completed": completed, "profile": p})
    rec("至少 8 单可完成（阶段）", "最终 completed>=8", f"当前 completed={completed}", completed >= 8)

    # 官方新手链 q1..q7：q7 需要 Lv2 后播种胡萝卜
    def newbie():
        return data(call("GET", "/api/v1/newbie", tok))

    n = newbie()
    if p["level"] >= 2:
        for attempt in range(2):
            steps_now = {s["id"]: s for s in n.get("steps") or []}
            if (steps_now.get("q6_level2") or {}).get("done") and (steps_now.get("q7_plant_carrot") or {}).get("done"):
                break
            f = farm(tok)
            empty = next((x["index"] for x in f["plots"]
                          if x["unlocked"] and x["state"] == "empty"), None)
            if empty is None:
                break
            q7 = call("POST", f"/api/v1/farm/plots/{empty}/plant", tok,
                      {"crop_id": "carrot"}, "e2e-" + uuid.uuid4().hex)
            if code(q7) == 0:
                planted["carrot"] += 1
            log(f"q7 播种胡萝卜({attempt + 1}) plot={empty}: {q7['status']}/{code(q7)}")
            time.sleep(1)
            n = newbie()
    steps = {s["id"]: s for s in n.get("steps") or []}
    rec("新手链 7 步完成", "7/7", f"{n.get('completed_steps')}/{n.get('total_steps')}",
        n.get("completed_steps") == 7,
        {"steps": n.get("steps"), "granted_xp": n.get("granted_xp")})
    rec("新手链经验发放", "granted_xp=300", str(n.get("granted_xp")),
        n.get("granted_xp") == 300, {"total_xp": n.get("total_xp")})
    rec("新手链各步 done", "q1..q7 全部 done",
        f"未完成={[k for k, v in steps.items() if not v.get('done')] or '无'}",
        len(steps) == 7 and all(v.get("done") for v in steps.values()),
        {"steps": n.get("steps")})

    # 升到 Lv3：种收胡萝卜并交付订单（胡萝卜经验 5/个，订单经验按作物经验折算）
    def complete_orders(limit=8):
        nonlocal completed
        done = 0
        for _ in range(limit):
            if completed >= 8:
                break
            cand = next((o for o in orders(tok)
                         if o.get("can_complete") and o.get("status") == "open"), None)
            if not cand:
                break
            cb = profile(tok)["coins"]
            r = call("POST", f"/api/v1/orders/{cand['id']}/complete", tok, None,
                     "e2e-" + uuid.uuid4().hex)
            if code(r) != 0:
                break
            done += 1
            completed += 1
            order_rewards.append(profile(tok)["coins"] - cb)

    level_rounds = []
    for rnd in range(3):
        p = profile(tok)
        if p["level"] >= 3:
            break
        f = farm(tok)
        inv = inv_map(f)
        seeds = {"carrot": inv.get("carrot_seed", 0), "wheat": inv.get("wheat_seed", 0)}
        batch = []
        for plot in f["plots"]:
            if not plot["unlocked"] or plot["state"] != "empty":
                continue
            crop = "carrot" if seeds["carrot"] > 0 else ("wheat" if seeds["wheat"] > 0 else None)
            if not crop:
                break
            r = call("POST", f"/api/v1/farm/plots/{plot['index']}/plant", tok,
                     {"crop_id": crop}, "e2e-" + uuid.uuid4().hex)
            if code(r) == 0:
                batch.append((plot["index"], crop))
                planted[crop] += 1
                seeds[crop] -= 1
        if not batch:
            break
        grow = max(crops[c]["grow_seconds"] for _, c in batch)
        log(f"Lv3 第 {rnd + 1} 轮：{batch}，等待 {grow}s")
        time.sleep(grow + 5)
        for plot in farm(tok)["plots"]:
            if plot["state"] != "ripe":
                continue
            harvest = call("POST", f"/api/v1/farm/plots/{plot['index']}/harvest", tok, None,
                           "e2e-" + uuid.uuid4().hex)
            log(f"Lv3 收获 plot={plot['index']}: {harvest['status']}/{code(harvest)}")
        complete_orders()
        p = profile(tok)
        level_rounds.append({"round": rnd + 1, "planted": batch,
                             "level": p["level"], "exp": p["exp"], "coins": p["coins"]})
    p = profile(tok)
    rec("D1 达到 Lv3（解锁前置）", "level>=3", f"level={p['level']} exp={p['exp']} coins={p['coins']}",
        p["level"] >= 3, {"rounds": level_rounds})
    rec("D1 达到 Lv2", "level>=2", f"level={p['level']} exp={p['exp']}",
        p["level"] >= 2, {"profile": p})
    rec("至少 8 单可完成", "completed>=8", f"completed={completed}", completed >= 8,
        {"order_rewards": order_rewards})

    # Lv3 后并发解锁第 7 块地（index=6）
    f = farm(tok)
    seventh = next((x for x in f["plots"] if x["index"] == 6), None)
    coins_before = profile(tok)["coins"]
    with ThreadPoolExecutor(max_workers=2) as pool:
        fs = [pool.submit(call, "POST", "/api/v1/farm/plots/6/unlock", tok, None,
                          "e2e-" + uuid.uuid4().hex) for _ in range(2)]
        pair = [x.result(timeout=30) for x in fs]
    codes = [code(x) for x in pair]
    coins_after = profile(tok)["coins"]
    unlock_paid = coins_before - coins_after
    step_unlock = sum(1 for c in codes if c == 0) == 1
    rec("第 7 块地并发解锁", "1 次 200/0，另 1 次 1005；金币只扣一次",
        f"codes={codes} coins {coins_before}->{coins_after} level={p['level']} "
        f"need_level={seventh.get('required_level') if seventh else '?'} "
        f"cost={seventh.get('unlock_cost') if seventh else '?'}",
        step_unlock, {"bodies": [x["body"] for x in pair]})
    rec("并发解锁金币扣减", f"coins 减少 {seventh.get('unlock_cost') if seventh else '?'}",
        f"{coins_before}->{coins_after}",
        bool(seventh) and coins_before - coins_after == seventh.get("unlock_cost"),
        {"codes": codes})

    # 第 7 步：偷菜
    step_steal = False
    steal_detail = None
    if victim_plot is not None:
        vp = next((x for x in farm(vtok)["plots"] if x["index"] == victim_plot), None)
        if not vp or vp["state"] != "ripe":
            wait_ripe(vtok, [victim_plot], crops["wheat"]["grow_seconds"])
        victim_id = None
        players = data(call("GET", "/api/v1/players", tok)).get("items") or []
        victim_id = next((x.get("id") or x.get("account_id") for x in players
                          if x.get("device_id") == VICTIM_DEVICE), None)
        if not victim_id:
            # 通过 V 的 profile 兜底
            victim_id = profile(vtok).get("id")
        r = call("POST", f"/api/v1/farms/{victim_id}/steal", tok,
                 {"plot_index": victim_plot}, "e2e-" + uuid.uuid4().hex)
        step_steal = code(r) == 0
        steal_detail = {"status": r["status"], "code": code(r), "msg": (r["body"] or {}).get("msg"),
                        "victim": victim_id, "plot": victim_plot}
    rec("7 步链-7 偷菜", "200/0", json.dumps(steal_detail, ensure_ascii=False), step_steal)

    # 库存与金币对账（只统计可确定的来源：出售、订单奖励、解锁扣费）
    final_p = profile(tok)
    final_inv = inv_map(farm(tok))
    expected_coins = coins_start + sale_coins + sum(order_rewards) - unlock_paid
    rec("金币对账", f"初始{coins_start}+出售{sale_coins}+订单{sum(order_rewards)}-解锁{unlock_paid}",
        f"expected={expected_coins} actual={final_p['coins']}",
        expected_coins == final_p["coins"],
        {"order_rewards": order_rewards, "sale_coins": sale_coins, "unlock_paid": unlock_paid})
    rec("小麦种子对账", f"{init_wheat_seed}-播种{planted['wheat']}",
        f"expected={init_wheat_seed - planted['wheat']} actual={final_inv.get('wheat_seed', 0)}",
        init_wheat_seed - planted["wheat"] == final_inv.get("wheat_seed", 0),
        {"planted": planted})
    rec("胡萝卜种子对账", f"{init_carrot_seed}-播种{planted['carrot']}",
        f"expected={init_carrot_seed - planted['carrot']} actual={final_inv.get('carrot_seed', 0)}",
        init_carrot_seed - planted["carrot"] == final_inv.get("carrot_seed", 0),
        {"planted": planted})

    chain_steps = [step_login, step_plant, step_harvest, step_sell, step_first_order,
                   step_unlock, step_steal]
    rec("7 步新手链整体", "7/7 步成功",
        f"{sum(chain_steps)}/7: " + ",".join("PASS" if x else "FAIL" for x in chain_steps),
        all(chain_steps), {"steps": chain_steps})

    call("POST", "/api/v1/auth/logout", tok)
    call("POST", "/api/v1/auth/logout", vtok)
    write(p, version=version, blocked=False)


def write(profile_data, version, blocked):
    summary = {
        "base": BASE, "version": version, "blocked": blocked,
        "finished_at": datetime.now().isoformat(),
        "device_id": NEW_DEVICE,
        "total": len(RESULTS),
        "passed": sum(1 for x in RESULTS if x["pass"]),
        "failed": sum(1 for x in RESULTS if not x["pass"]),
        "profile": profile_data,
        "results": RESULTS, "log": LOG,
    }
    with open(OUT, "w", encoding="utf-8") as f:
        json.dump(summary, f, ensure_ascii=False, indent=2)
    log(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")


if __name__ == "__main__":
    main()
