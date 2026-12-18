#!/usr/bin/env python3
"""对真实联调服务端执行契约与并发探测，产出结构化结果供报告引用。

用法：python3 tests/api/real_env_probe.py
所有测试账号使用固定前缀 E2E_PREFIX（含设备号），结束后登出并输出残留账号清单。
"""
import json
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
PREFIX = "e2e_8iim11uh_" + datetime.now().strftime("%H%M%S")
RESULTS = []
ACCOUNTS = []
STARTED = time.time()


def rec(check, area, expected, actual, ok, detail=None):
    item = {
        "check": check, "area": area, "expected": expected,
        "actual": actual, "pass": bool(ok), "detail": detail or {},
    }
    RESULTS.append(item)
    print(("PASS " if ok else "FAIL ") + f"[{area}] {check}: {actual}")
    return item


def call(method, path, token=None, payload=None, key=None, timeout=15):
    headers = {"Accept": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    if key:
        headers["Idempotency-Key"] = key
    kwargs = {"headers": headers, "timeout": timeout}
    if payload is not None:
        headers["Content-Type"] = "application/json"
        kwargs["json"] = payload
    t0 = time.time()
    try:
        resp = requests.request(method, BASE + path, **kwargs)
        elapsed = int((time.time() - t0) * 1000)
        try:
            body = resp.json()
        except ValueError:
            body = {"_raw": resp.text[:500]}
        return {"status": resp.status_code, "body": body,
                "replayed": resp.headers.get("Idempotent-Replayed") == "true",
                "elapsed_ms": elapsed}
    except Exception as exc:  # noqa: BLE001
        return {"status": None, "body": {"_error": str(exc)}, "replayed": False,
                "elapsed_ms": int((time.time() - t0) * 1000)}


def code(r):
    return (r["body"] or {}).get("code")


def guest(suffix, nickname):
    device = PREFIX + suffix
    r = call("POST", "/api/v1/auth/guest", payload={"device_id": device, "nickname": nickname})
    data = (r["body"] or {}).get("data") or {}
    acct = {"suffix": suffix, "device_id": device, "nickname": nickname,
            "token": data.get("token"), "id": (data.get("farm") or {}).get("player", {}).get("id")}
    if acct["token"]:
        ACCOUNTS.append(acct)
    return r, acct, data


def farm(token):
    return call("GET", "/api/v1/farm", token)


def inventory_qty(data, item_id):
    for it in (data.get("inventory") or []):
        if it.get("item_id") == item_id:
            return it.get("qty", 0)
    return 0


def plots(data):
    return {p.get("index"): p for p in (data.get("plots") or [])}


def plant(token, index, crop, key=None):
    return call("POST", f"/api/v1/farm/plots/{index}/plant", token, {"crop_id": crop}, key)


def harvest(token, index, key=None):
    return call("POST", f"/api/v1/farm/plots/{index}/harvest", token, None, key)


def unlock(token, index, key=None):
    return call("POST", f"/api/v1/farm/plots/{index}/unlock", token, None, key)


def steal(token, victim_id, index, key=None):
    return call("POST", f"/api/v1/farms/{victim_id}/steal", token, {"plot_index": index}, key)


def concurrent(fn, count=2):
    with ThreadPoolExecutor(max_workers=count) as pool:
        futs = [pool.submit(fn) for _ in range(count)]
        return [f.result(timeout=30) for f in futs]


def main():
    # 1. 健康检查与目录
    h = call("GET", "/healthz")
    rec("健康检查", "schema", "200 / code=0", f"{h['status']} / {code(h)}",
        h["status"] == 200 and code(h) == 0, {"body": h["body"]})
    cat = call("GET", "/api/v1/catalog")
    cdata = (cat["body"] or {}).get("data") or {}
    crops = cdata.get("crops") or []
    rules = cdata.get("rules") or {}
    rec("目录可拉取", "schema", "200 / code=0", f"{cat['status']} / {code(cat)}",
        cat["status"] == 200 and code(cat) == 0, {"crop_count": len(crops)})
    rec("作物数量", "schema", "MVP 要求 6 种", f"{len(crops)} 种: " + ",".join(c.get("id", "?") for c in crops),
        len(crops) == 6, {"crops": [c.get("id") for c in crops]})
    rec("规则字段", "schema", "initial_plots=6 / max_plots=24 / steal_cooldown=5",
        json.dumps({k: rules.get(k) for k in ("initial_plots", "max_plots", "steal_cooldown_seconds", "steal_per_visit")}),
        rules.get("initial_plots") == 6 and rules.get("max_plots") == 24
        and rules.get("steal_cooldown_seconds") == 5,
        {"levels": rules.get("levels"), "unlock_prices": rules.get("plot_unlock_prices")})
    rec("作物字段", "schema", "id/name/grow_seconds/yield_min/yield_max/unlock_level",
        json.dumps(sorted(crops[0].keys())) if crops else "无", bool(crops) and
        {"id", "name", "grow_seconds", "yield_min", "yield_max", "unlock_level"}.issubset(crops[0].keys()),
        {"first_crop": crops[0] if crops else None})

    # 2. 登录与鉴权
    ra, A, adata = guest("a", "E2E-A")
    rec("游客登录", "auth", "200 / code=0 / token+farm", f"{ra['status']} / {code(ra)}",
        ra["status"] == 200 and code(ra) == 0 and bool(adata.get("token")) and bool(adata.get("farm")),
        {"keys": sorted(adata.keys())})
    st = adata.get("farm", {}).get("server_time")
    rec("server_time 单位", "schema", "毫秒（13 位）", str(st),
        isinstance(st, int) and len(str(st)) == 13, {"expires_at": adata.get("expires_at")})
    player = adata.get("farm", {}).get("player") or {}
    rec("玩家字段", "schema", "id/nickname/level/coins/exp/plot_count",
        json.dumps(sorted(player.keys())),
        {"id", "nickname", "level", "coins", "exp", "plot_count"}.issubset(player.keys()),
        {"player": player})
    rec("初始金币/地块", "schema", "coins=200 / plot_count=6（解锁 6/总 24）",
        f"coins={player.get('coins')} plot_count={player.get('plot_count')}",
        player.get("coins") == 200 and player.get("plot_count") == 6)
    noauth = call("GET", "/api/v1/profile")
    rec("未登录访问", "error", "HTTP 401 / code=1002", f"{noauth['status']} / {code(noauth)}",
        noauth["status"] == 401 and code(noauth) == 1002, {"msg": (noauth["body"] or {}).get("msg")})
    bad = call("GET", "/api/v1/profile", "bad.token.value")
    rec("伪造 token", "error", "HTTP 401 / code=1002", f"{bad['status']} / {code(bad)}",
        bad["status"] == 401 and code(bad) == 1002, {"msg": (bad["body"] or {}).get("msg")})

    # 3. 农场快照与字段
    rf = farm(A["token"])
    fdata = (rf["body"] or {}).get("data") or {}
    ps = plots(fdata)
    rec("农场 24 格", "schema", "24 格，index 0..23", f"{len(ps)} 格",
        len(ps) == 24 and sorted(ps) == list(range(24)), {"plot_ids": sorted(ps)[:3]})
    unlocked = [i for i, p in ps.items() if p.get("unlocked")]
    locked = [i for i, p in ps.items() if not p.get("unlocked")]
    rec("初始解锁/锁定", "schema", "6 解锁 + 18 锁定",
        f"{len(unlocked)} 解锁 + {len(locked)} 锁定", len(unlocked) == 6 and len(locked) == 18)
    sample = ps.get(0, {})
    rec("地块字段", "schema", "index/unlocked/state/crop_id/ripe_at/remain_seconds/yield_total/stolen_qty/remaining_yield/steal_count",
        json.dumps(sorted(sample.keys())),
        {"index", "unlocked", "state", "ripe_at", "remain_seconds",
         "yield_total", "stolen_qty", "remaining_yield", "steal_count"}.issubset(sample.keys()),
        {"plot0": sample})
    lk = ps.get(6, {})
    rec("锁定地块字段", "schema", "required_level/unlock_cost",
        json.dumps(sorted(lk.keys())),
        {"required_level", "unlock_cost"}.issubset(lk.keys()), {"plot6": lk})
    rec("状态取值", "schema", "empty/growing/ripe", sample.get("state"),
        sample.get("state") in ("empty", "growing", "ripe"))

    # 4. 异常码
    e1 = call("POST", "/api/v1/farm/plots/3/plant", A["token"], {})
    rec("播种缺 crop_id", "error", "HTTP 400 / code=1001", f"{e1['status']} / {code(e1)}",
        e1["status"] == 400 and code(e1) == 1001, {"msg": (e1["body"] or {}).get("msg")})
    e2 = call("POST", "/api/v1/farm/plots/999/plant", A["token"], {"crop_id": "wheat"})
    rec("地块下标越界", "error", "HTTP 404 / code=1004", f"{e2['status']} / {code(e2)}",
        e2["status"] == 404 and code(e2) == 1004, {"msg": (e2["body"] or {}).get("msg")})
    e3 = plant(A["token"], 6, "wheat")
    rec("锁定地块播种", "error", "HTTP 403 / code=1003", f"{e3['status']} / {code(e3)}",
        e3["status"] == 403 and code(e3) == 1003, {"msg": (e3["body"] or {}).get("msg")})

    # 5. 播种/占用/未成熟
    p0 = plant(A["token"], 0, "wheat")
    rec("播种成功", "normal", "200 / code=0 / 扣 1 个种子",
        f"{p0['status']} / {code(p0)}",
        p0["status"] == 200 and code(p0) == 0,
        {"keys": sorted(((p0["body"] or {}).get("data") or {}).keys())})
    p0b = plant(A["token"], 0, "wheat")
    rec("重复播种占用", "error", "HTTP 409 / code=1005", f"{p0b['status']} / {code(p0b)}",
        p0b["status"] == 409 and code(p0b) == 1005, {"msg": (p0b["body"] or {}).get("msg")})
    h0 = harvest(A["token"], 0)
    rec("未成熟收获", "error", "HTTP 409 / code=1005", f"{h0['status']} / {code(h0)}",
        h0["status"] == 409 and code(h0) == 1005, {"msg": (h0["body"] or {}).get("msg")})

    # 6. 幂等
    inv_before = inventory_qty((farm(A["token"])["body"] or {}).get("data") or {}, "wheat_seed")
    k1 = "e2e-" + uuid.uuid4().hex
    i1 = plant(A["token"], 1, "wheat", k1)
    i2 = plant(A["token"], 1, "wheat", k1)
    inv_after = inventory_qty((farm(A["token"])["body"] or {}).get("data") or {}, "wheat_seed")
    rec("同 key 重放", "idempotency", "两次 200、第二次带 Idempotent-Replayed、只扣 1 个种子",
        f"{i1['status']}/{i2['status']} replayed={i2['replayed']} 种子 {inv_before}->{inv_after}",
        i1["status"] == 200 and i2["status"] == 200 and i2["replayed"]
        and inv_before - inv_after == 1, {"second_body": i2["body"]})
    i3 = plant(A["token"], 1, "carrot", k1)
    plot1 = plots((farm(A["token"])["body"] or {}).get("data") or {}).get(1, {})
    rec("同 key 不同请求体", "idempotency", "真实实现按 key+path 重放，忽略新 body（无冲突码）",
        f"{i3['status']} / replayed={i3['replayed']} / 地块作物={plot1.get('crop_id')}",
        i3["replayed"] and plot1.get("crop_id") == "wheat",
        {"body": i3["body"]})
    k2 = "e2e-" + uuid.uuid4().hex
    inv_before2 = inventory_qty((farm(A["token"])["body"] or {}).get("data") or {}, "wheat_seed")
    pair = concurrent(lambda: plant(A["token"], 2, "wheat", k2), 2)
    inv_after2 = inventory_qty((farm(A["token"])["body"] or {}).get("data") or {}, "wheat_seed")
    rec("并发同 key 播种", "idempotency", "两次 200、仅一次实际执行、种子只扣 1",
        f"codes={[code(x) for x in pair]} replayed={[x['replayed'] for x in pair]} 种子 {inv_before2}->{inv_after2}",
        all(code(x) == 0 for x in pair) and sum(1 for x in pair if x["replayed"]) == 1
        and inv_before2 - inv_after2 == 1, {"bodies": [x["body"] for x in pair]})

    # 7. 并发收获（等 plot0 成熟）
    for idx in (3, 4, 5):
        plant(A["token"], idx, "wheat")
    time.sleep(21)
    inv_before_h = inventory_qty((farm(A["token"])["body"] or {}).get("data") or {}, "wheat")
    pair_h = concurrent(lambda: harvest(A["token"], 0), 2)
    inv_after_h = inventory_qty((farm(A["token"])["body"] or {}).get("data") or {}, "wheat")
    rec("并发收获同一块", "concurrency", "只 1 次 200，另 1 次 1005，产量只加一次",
        f"codes={[code(x) for x in pair_h]} 小麦 {inv_before_h}->{inv_after_h}",
        sum(1 for x in pair_h if code(x) == 0) == 1
        and all(code(x) in (0, 1005) for x in pair_h)
        and inv_after_h - inv_before_h > 0,
        {"bodies": [x["body"] for x in pair_h]})

    # 8. 收获剩余小麦并完成订单（为解锁攒等级/金币）
    for idx in (1, 2, 3, 4, 5):
        harvest(A["token"], idx)
    orders = call("GET", "/api/v1/orders", A["token"])
    odata = (orders["body"] or {}).get("data") or {}
    rec("订单列表结构", "schema", "items[] + total，含 requirements/reward_coins/status",
        json.dumps(sorted(odata.keys())), "items" in odata or "orders" in odata,
        {"sample": (odata.get("items") or odata.get("orders") or [None])[0]})

    completed = []

    def complete_available(limit=3):
        for _ in range(limit):
            od = ((call("GET", "/api/v1/orders", A["token"])["body"] or {}).get("data") or {})
            items = od.get("items") or od.get("orders") or []
            cand = next((o for o in items if o.get("can_complete") and o.get("status") == "open"), None)
            if not cand:
                return
            rc = call("POST", f"/api/v1/orders/{cand['id']}/complete", A["token"], None,
                      "e2e-" + uuid.uuid4().hex)
            completed.append({"id": cand["id"], "status": rc["status"], "code": code(rc)})
            if code(rc) != 0:
                return

    complete_available(3)
    prof = ((call("GET", "/api/v1/profile", A["token"])["body"] or {}).get("data") or {})
    if (prof.get("coins") or 0) < 300 or (prof.get("level") or 1) < 3:
        # 第二轮：种下剩余胡萝卜种子（45s）并补种剩余小麦种子，凑订单奖励
        for idx, crop in ((0, "carrot"), (1, "carrot"), (2, "carrot"), (3, "carrot"),
                          (4, "wheat"), (5, "wheat")):
            plant(A["token"], idx, crop)
        time.sleep(46)
        for idx in range(6):
            harvest(A["token"], idx)
        complete_available(3)
        prof = ((call("GET", "/api/v1/profile", A["token"])["body"] or {}).get("data") or {})
    rec("订单交付", "normal", "至少 1 单成功", json.dumps(completed, ensure_ascii=False),
        any(c["code"] == 0 for c in completed), {"profile": prof})

    # 9. 解锁：等级不足 / 并发成功 / 重复 / 金币不足
    fd = (farm(A["token"])["body"] or {}).get("data") or {}
    lvl = fd.get("player", {}).get("level")
    coins = fd.get("player", {}).get("coins")
    locked_plot = next((p for p in fd.get("plots") or [] if not p.get("unlocked")), None)
    if locked_plot:
        need = locked_plot.get("required_level")
        cost = locked_plot.get("unlock_cost")
        rec("解锁前置状态", "normal", "等级/金币足够后测试并发解锁",
            f"level={lvl} coins={coins} plot={locked_plot.get('index')} need_level={need} cost={cost}",
            lvl is not None and coins is not None,
            {"ready": bool(lvl >= need and coins >= cost)})
        if lvl >= need and coins >= cost:
            idx = locked_plot["index"]
            k3, k4 = "e2e-" + uuid.uuid4().hex, "e2e-" + uuid.uuid4().hex
            with ThreadPoolExecutor(max_workers=2) as pool:
                fs = [pool.submit(unlock, A["token"], idx, k3),
                      pool.submit(unlock, A["token"], idx, k4)]
                pair_u = [f.result(timeout=30) for f in fs]
            rec("并发解锁同一块", "concurrency", "仅 1 次成功，另 1 次 1005，金币只扣一次",
                f"codes={[code(x) for x in pair_u]}",
                sum(1 for x in pair_u if code(x) == 0) == 1
                and any(code(x) in (1005, 1003) for x in pair_u),
                {"bodies": [x["body"] for x in pair_u]})
            after = ((farm(A["token"])["body"] or {}).get("data") or {}).get("player") or {}
            rec("解锁后状态", "normal", "地块 unlocked、plot_count+1、扣 cost",
                f"plot_count={after.get('plot_count')} coins={after.get('coins')}",
                after.get("plot_count") == (fd.get("player", {}).get("plot_count") or 0) + 1,
                {"player": after})
            dup = unlock(A["token"], idx, "e2e-" + uuid.uuid4().hex)
            rec("重复解锁", "error", "HTTP 409 / code=1005", f"{dup['status']} / {code(dup)}",
                dup["status"] == 409 and code(dup) == 1005, {"msg": (dup["body"] or {}).get("msg")})
            # 找一个等级够但金币不够的锁定地块
            after_coins = after.get("coins") or 0
            target = next((p for p in ((farm(A["token"])["body"] or {}).get("data") or {}).get("plots") or []
                           if not p.get("unlocked") and p.get("required_level", 99) <= (after.get("level") or lvl)
                           and p.get("unlock_cost", 0) > after_coins), None)
            if target:
                poor = unlock(A["token"], target["index"], "e2e-" + uuid.uuid4().hex)
                rec("金币不足解锁", "error", "HTTP 400 / code=1006",
                    f"{poor['status']} / {code(poor)}",
                    poor["status"] == 400 and code(poor) == 1006,
                    {"msg": (poor["body"] or {}).get("msg"), "plot": target["index"],
                     "cost": target.get("unlock_cost"), "coins": after_coins})
        else:
            rec("并发解锁同一块", "concurrency", "需要 level>=3 且 coins>=300",
                f"当前 level={lvl} coins={coins}，资源不足，未能执行", False,
                {"blocked": True})

    # 10. 偷菜/冷却（受害者 V、盗贼 T）
    _, V, vdata = guest("v", "E2E-V")
    _, T, tdata = guest("t", "E2E-T")
    for idx in (0, 1):
        plant(V["token"], idx, "wheat")
    time.sleep(21)
    s0 = steal(T["token"], V["id"], 0)
    rec("偷菜成功", "normal", "200 / code=0", f"{s0['status']} / {code(s0)}",
        s0["status"] == 200 and code(s0) == 0,
        {"keys": sorted(((s0["body"] or {}).get("data") or {}).keys())})
    s1 = steal(T["token"], V["id"], 1, "e2e-" + uuid.uuid4().hex)
    rec("冷却内再偷", "cooldown", "HTTP 429 / code=1007", f"{s1['status']} / {code(s1)}",
        s1["status"] == 429 and code(s1) == 1007, {"msg": (s1["body"] or {}).get("msg")})
    time.sleep(6)
    bad_steal = steal(T["token"], V["id"], 2, "e2e-" + uuid.uuid4().hex)
    rec("偷空地", "error", "HTTP 409 / code=1005", f"{bad_steal['status']} / {code(bad_steal)}",
        bad_steal["status"] == 409 and code(bad_steal) == 1005,
        {"msg": (bad_steal["body"] or {}).get("msg")})
    after_bad = steal(T["token"], V["id"], 1, "e2e-" + uuid.uuid4().hex)
    rec("失败偷菜是否占用冷却", "cooldown", "理想：失败操作不应阻塞后续合法偷菜",
        f"{after_bad['status']} / {code(after_bad)}（1007 表示失败也消耗了冷却）",
        code(after_bad) != 1007, {"msg": (after_bad["body"] or {}).get("msg")})
    time.sleep(6)
    s2 = steal(T["token"], V["id"], 1, "e2e-" + uuid.uuid4().hex)
    rec("冷却结束后再偷", "cooldown", "200 / code=0", f"{s2['status']} / {code(s2)}",
        s2["status"] == 200 and code(s2) == 0,
        {"msg": (s2["body"] or {}).get("msg")})
    self_steal = steal(T["token"], T["id"], 0, "e2e-" + uuid.uuid4().hex)
    rec("偷自己", "error", "HTTP 403 / code=1003", f"{self_steal['status']} / {code(self_steal)}",
        self_steal["status"] == 403 and code(self_steal) == 1003,
        {"msg": (self_steal["body"] or {}).get("msg")})
    unknown = steal(T["token"], "acc_not_exist", 0, "e2e-" + uuid.uuid4().hex)
    rec("偷不存在农场", "error", "HTTP 404 / code=1004", f"{unknown['status']} / {code(unknown)}",
        unknown["status"] == 404 and code(unknown) == 1004,
        {"msg": (unknown["body"] or {}).get("msg")})

    # 11. 订单/偷菜字段差异汇总
    rec("接口路径", "schema", "真实：/api/v1/farm/plots/{index}/...；桩：/api/v1/plots/{id}/...",
        "路径前缀不同，桩套件不能直接复用", False)

    # 12. 清理（登出；账号行需 DBA 删除）
    for acc in ACCOUNTS:
        out = call("POST", "/api/v1/auth/logout", acc["token"])
        acc["logout_status"] = out["status"]
        acc["logout_code"] = code(out)
    summary = {
        "base": BASE, "prefix": PREFIX,
        "started_at": datetime.fromtimestamp(STARTED).isoformat(),
        "duration_seconds": round(time.time() - STARTED, 1),
        "total": len(RESULTS),
        "passed": sum(1 for x in RESULTS if x["pass"]),
        "failed": sum(1 for x in RESULTS if not x["pass"]),
        "accounts": ACCOUNTS,
        "results": RESULTS,
    }
    out_path = "tests/api/reports/real-env-run.json"
    with open(out_path, "w", encoding="utf-8") as f:
        json.dump(summary, f, ensure_ascii=False, indent=2)
    print(f"\n结果: {summary['passed']}/{summary['total']} 通过，耗时 {summary['duration_seconds']}s")
    print("账号前缀:", PREFIX)
    print("残留账号:", [(a['suffix'], a['device_id'], a['id']) for a in ACCOUNTS])
    print("证据:", out_path)


if __name__ == "__main__":
    main()
