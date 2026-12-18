#!/usr/bin/env python3
"""阶段2 多实例并发验证（8090/8091 双实例，共享 MySQL ppstory_staging + Redis db1）。"""
import json
import os
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid
from concurrent.futures import ThreadPoolExecutor

A = "http://127.0.0.1:8090/api/v1"
B = "http://127.0.0.1:8091/api/v1"
CONF = "/tmp/.ppstory-conc.cnf"
RESULTS = []


def check(name, ok, detail=""):
    RESULTS.append((name, ok, detail))
    print(("PASS " if ok else "FAIL ") + name + (("  " + str(detail)) if detail else ""))


def prep_db():
    line = [x for x in open("/etc/ppstory/ppstory-staging.env", encoding="utf-8") if x.startswith("PPSTORY_MYSQL_DSN=")][0]
    dsn = line.split("=", 1)[1].strip().strip("'")
    u, p, h, po, db = re.match(r"([^:]+):([^@]*)@tcp\(([^:)]+)(?::(\d+))?\)/([^?]+)", dsn).groups()
    open(CONF, "w").write(f"[client]\nuser={u}\npassword={p}\nhost={h}\nport={po or '3306'}\n")
    os.chmod(CONF, 0o600)
    return db


def sql(db, q):
    out = subprocess.check_output(["mysql", "--defaults-extra-file=" + CONF, "-N", "-B", db, "-e", q], text=True)
    return [x.split("\t") for x in out.splitlines() if x]


def api(base, method, path, body=None, token=None, idem=None):
    data = json.dumps(body).encode() if body is not None else None
    url = base + path
    req = urllib.request.Request(url, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    if idem:
        req.add_header("Idempotency-Key", idem)
    try:
        with urllib.request.urlopen(req, timeout=20) as r:
            return json.loads(r.read())
    except urllib.error.HTTPError as e:
        return json.loads(e.read())


def login(base, dev, nick):
    r = api(base, "POST", "/auth/guest", {"device_id": dev, "nickname": nick})
    assert r["code"] == 0, r
    return r["data"]["token"], r["data"]["farm"]["player"]["id"]


def parallel(fns):
    barrier = __import__("threading").Barrier(len(fns))

    def run(f):
        barrier.wait()
        return f()

    with ThreadPoolExecutor(max_workers=len(fns)) as ex:
        return list(ex.map(lambda f: run(f), fns))


def reset_accounts(db, devices):
    rows = sql(db, "SELECT id FROM accounts WHERE device_id IN (" + ",".join(f"'{d}'" for d in devices) + ")")
    ids = [r[0] for r in rows]
    if not ids:
        return
    IN = "(" + ",".join(f"'{x}'" for x in ids) + ")"
    tribes = [r[0] for r in sql(db, f"SELECT DISTINCT tribe_id FROM tribe_member WHERE account_id IN {IN}")]
    tin = "(" + ",".join(tribes) + ")" if tribes else "(0)"
    stmts = [
        f"DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE account_id IN {IN})",
        f"DELETE FROM orders WHERE account_id IN {IN}",
        f"DELETE FROM order_slot_state WHERE player_id IN {IN}",
        f"DELETE FROM inventory_items WHERE account_id IN {IN}",
        f"DELETE FROM plots WHERE account_id IN {IN}",
        f"DELETE FROM steal_records WHERE thief_id IN {IN} OR victim_id IN {IN}",
        f"DELETE FROM steal_attempts_daily WHERE account_id IN {IN}",
        f"DELETE FROM neighbor_pair WHERE player_id IN {IN} OR target_id IN {IN}",
        f"DELETE FROM tribe_order_delivery WHERE order_id IN (SELECT id FROM tribe_order WHERE tribe_id IN {tin})",
        f"DELETE FROM tribe_order WHERE tribe_id IN {tin}",
        f"DELETE FROM tribe_warehouse_log WHERE tribe_id IN {tin}",
        f"DELETE FROM tribe_warehouse WHERE tribe_id IN {tin}",
        f"DELETE FROM tribe_aid_log WHERE tribe_id IN {tin}",
        f"DELETE FROM tribe_aid_daily WHERE tribe_id IN {tin}",
        f"DELETE FROM tribe_guard WHERE tribe_id IN {tin}",
        f"DELETE FROM tribe_daily_login WHERE tribe_id IN {tin} OR account_id IN {IN}",
        f"DELETE FROM tribe_member WHERE tribe_id IN {tin} OR account_id IN {IN}",
        f"DELETE FROM tribe WHERE id IN {tin}",
        f"DELETE FROM accounts WHERE id IN {IN}",
    ]
    sql(db, "START TRANSACTION; " + ";".join(stmts) + "; COMMIT;")


def main():
    db = prep_db()
    devs = ["e2e_conc_c1", "e2e_conc_c2", "e2e_conc_c3", "e2e_conc_x"]
    reset_accounts(db, devs)
    now = int(time.time() * 1000)

    t1, c1 = login(A, devs[0], "并发C1")
    t2, c2 = login(B, devs[1], "并发C2")
    t3, c3 = login(A, devs[2], "并发C3")
    tx, x = login(B, devs[3], "并发X")
    IN = f"('{c1}','{c2}','{c3}','{x}')"
    sql(db, f"UPDATE accounts SET exp=1700, level=6, coins=5000 WHERE id IN {IN}")
    sql(db, f"UPDATE plots SET unlocked=1,state='growing',crop_id='wheat',planted_at={now-180000},ripe_at={now-1000},yield_total=30,stolen_qty=0,steal_count=0 WHERE account_id='{c1}' AND plot_index BETWEEN 0 AND 9")
    sql(db, f"UPDATE plots SET unlocked=1,state='growing',crop_id='wheat',planted_at={now-60000},ripe_at={now+260000},yield_total=20,stolen_qty=0,steal_count=0 WHERE account_id='{c1}' AND plot_index=20")

    # 部落：c1 经实例 A 创建，c2/c3 经实例 B 加入（跨实例写）。
    r = api(A, "POST", "/tribe/create", {"name": "并发验证营", "tag": "CNC1"}, t1, uuid.uuid4().hex)
    assert r["code"] == 0, r
    tribe_path = r["data"]["tribe"]["id"]
    tid = tribe_path.replace("tribe_", "")
    for tok in (t2, t3):
        j = api(B, "POST", f"/tribes/{tribe_path}/join", {}, tok, uuid.uuid4().hex)
        assert j["code"] == 0, j
    sql(db, f"UPDATE tribe SET contribution_points=1200, level=3, member_count=3 WHERE id={tid}")
    sql(db, f"UPDATE accounts SET coins=5000 WHERE id IN {IN}")

    # ---------- A. 同部落跨实例写 ----------
    f1 = lambda: api(A, "POST", "/tribe/aid/harvest", {"target_account_id": c1, "plot_index": 0}, t2, uuid.uuid4().hex)
    f2 = lambda: api(B, "POST", "/tribe/aid/water", {"target_account_id": c1, "plot_index": 20}, t3, uuid.uuid4().hex)
    h, w = parallel([f1, f2])
    check("A1 跨实例帮收/帮浇同时成功", h["code"] == 0 and w["code"] == 0, {"harvest": h["code"], "water": w["code"]})
    tp = int(sql(db, f"SELECT contribution_points FROM tribe WHERE id={tid}")[0][0])
    check("A1 跨实例 TP 累加 15+10", tp == 1225, f"tp={tp}")
    logs = int(sql(db, f"SELECT COUNT(*) FROM tribe_aid_log WHERE tribe_id={tid}")[0][0])
    check("A1 互助流水两条", logs == 2, f"logs={logs}")

    # 同一地块跨实例并发帮收：只允许一次成功。
    f3 = lambda: api(A, "POST", "/tribe/aid/harvest", {"target_account_id": c1, "plot_index": 2}, t2, uuid.uuid4().hex)
    f4 = lambda: api(B, "POST", "/tribe/aid/harvest", {"target_account_id": c1, "plot_index": 2}, t3, uuid.uuid4().hex)
    r1, r2 = parallel([f3, f4])
    codes = sorted([r1["code"], r2["code"]])
    check("A2 同地块跨实例并发帮收仅一次成功", codes == [0, 2114], codes)
    tp = int(sql(db, f"SELECT contribution_points FROM tribe WHERE id={tid}")[0][0])
    check("A2 只加一次 TP（+15）", tp == 1240, f"tp={tp}")
    logs = int(sql(db, f"SELECT COUNT(*) FROM tribe_aid_log WHERE tribe_id={tid} AND action='harvest'")[0][0])
    check("A2 帮收流水仅 2 条（不同人不同地块）", logs == 2, f"harvest_logs={logs}")

    # 守夜：A 先挂，B 再刷新；跨实例只保留一行且刷新到期时间。
    g1 = api(A, "POST", "/tribe/aid/guard", {"target_account_id": c1}, t2, uuid.uuid4().hex)
    time.sleep(1)
    g2 = api(B, "POST", "/tribe/aid/guard", {"target_account_id": c1}, t3, uuid.uuid4().hex)
    check("A3 跨实例守夜可写", g1["code"] == 0 and g2["code"] == 0, {"first": g1["code"], "second": g2["code"]})
    check("A3 第二次为刷新而非叠加", g2.get("data", {}).get("refreshed") is True, g2.get("data", {}).get("refreshed"))
    grows = int(sql(db, f"SELECT COUNT(*) FROM tribe_guard WHERE target_id='{c1}'")[0][0])
    check("A3 守夜单行", grows == 1, f"rows={grows}")

    # ---------- B. 每日偷菜次数跨实例 ----------
    sql(db, f"DELETE FROM tribe_guard WHERE target_id='{c1}'")
    sql(db, f"DELETE FROM steal_attempts_daily WHERE account_id='{x}'")
    sql(db, f"UPDATE plots SET stolen_qty=0,steal_count=0 WHERE account_id='{c1}' AND plot_index BETWEEN 0 AND 9")
    bases = [A, B]
    # B1 跨实例冷却共享：同一攻击号 10 个并发请求，只有 1 个能进入业务。
    fns = []
    for i in range(10):
        base = bases[i % 2]
        fns.append((lambda b=base, p=i: api(b, "POST", f"/farms/{c1}/steal", {"plot_index": p}, tx, uuid.uuid4().hex)))
    burst = parallel(fns)
    ok = sum(1 for r in burst if r["code"] == 0)
    cool = sum(1 for r in burst if r["code"] == 1007 and "太频繁" in r.get("msg", ""))
    used = int(sql(db, f"SELECT used FROM steal_attempts_daily WHERE account_id='{x}'")[0][0])
    check("B1 跨实例冷却租约共享（10 并发仅 1 次进入结算）", ok == 1 and cool == 9 and used == 1, {"ok": ok, "cooldown": cool, "used": used})

    # B2 顺序跨实例偷 10 次，次数在 A/B 两侧一致累加。
    sql(db, f"DELETE FROM steal_records WHERE thief_id='{x}'")
    sql(db, f"UPDATE plots SET stolen_qty=0,steal_count=0,planted_at={now-240000},ripe_at={now-1000} WHERE account_id='{c1}' AND plot_index BETWEEN 0 AND 9")
    sql(db, f"DELETE FROM steal_attempts_daily WHERE account_id='{x}'")
    time.sleep(6)
    seq_ok = True
    for i in range(10):
        base = bases[i % 2]
        r = api(base, "POST", f"/farms/{c1}/steal", {"plot_index": i}, tx, uuid.uuid4().hex)
        if r["code"] != 0:
            seq_ok = False
            print("  steal", i, "->", r["code"], r.get("msg"))
        if i == 4:
            vb = api(B, "GET", "/farm", token=tx)["data"]["steal_attempts"]
            check("B2 第 5 次后另一实例已看到 used=5", vb["used"] == 5 and vb["remaining"] == 5, vb)
        time.sleep(5.6)
    used = int(sql(db, f"SELECT used FROM steal_attempts_daily WHERE account_id='{x}'")[0][0])
    fa = api(A, "GET", "/farm", token=tx)["data"]["steal_attempts"]
    fb = api(B, "GET", "/farm", token=tx)["data"]["steal_attempts"]
    check("B3 10 次跨实例偷窃全部成功", seq_ok, f"used={used}")
    check("B4 计数恰好 10 且两侧一致", used == 10 and fa == fb and fa["remaining"] == 0, {"used": used, "A": fa, "B": fb})

    sql(db, f"UPDATE plots SET unlocked=1,state='growing',crop_id='wheat',planted_at={now-300000},ripe_at={now-1000},yield_total=30,stolen_qty=0,steal_count=0 WHERE account_id='{c1}' AND plot_index=10")
    over = api(B, "POST", f"/farms/{c1}/steal", {"plot_index": 10}, tx, uuid.uuid4().hex)
    check("B5 次数用尽 1007 且带剩余次数", over["code"] == 1007 and "次数已用完" in over.get("msg", "") and over.get("data", {}).get("steal_attempts", {}).get("remaining") == 0,
          {"code": over["code"], "msg": over.get("msg"), "data": over.get("data")})

    # ---------- C. 部落订单结算行锁 ----------
    orders = api(A, "GET", "/tribe/orders", token=t1)["data"]
    open_orders = [o for o in orders["orders"] if o["status"] == "open"]
    check("C1 有可交付部落订单", len(open_orders) > 0, f"open={len(open_orders)}")
    o = open_orders[0]
    oid = o["id"]
    req = o["requirements"][0]
    item_id, Q = req["item_id"], req["qty"]
    share = Q // 5
    sql(db, f"INSERT INTO inventory_items (account_id,item_id,qty,updated_at) VALUES ('{c1}','{item_id}',500,{now}),('{c2}','{item_id}',500,{now}),('{c3}','{item_id}',500,{now}) ON DUPLICATE KEY UPDATE qty=500,updated_at=VALUES(updated_at)")
    coins_before = {a: int(sql(db, f"SELECT coins FROM accounts WHERE id='{a}'")[0][0]) for a in (c1, c2, c3)}
    tp_before = int(sql(db, f"SELECT contribution_points FROM tribe WHERE id={tid}")[0][0])

    def deliver(tok, base, qty):
        return api(base, "POST", f"/tribe/orders/{oid}/deliver", {"items": [{"item_id": item_id, "qty": qty}]}, tok, uuid.uuid4().hex)

    for tok, base in ((t1, A), (t2, B), (t3, A)):
        r = deliver(tok, base, share)
        assert r["code"] == 0, r
    mid = api(A, "GET", "/tribe/orders", token=t1)["data"]["orders"][0]
    check("C2 前三笔交付累计 3/5", mid["progress"]["delivered_qty"] == 3 * share, mid["progress"])

    rc2, rc3 = parallel([lambda: deliver(t2, A, Q - 3 * share), lambda: deliver(t3, B, Q - 3 * share)])
    codes = sorted([rc2["code"], rc3["code"]])
    fail_codes = [c for c in codes if c != 0]
    check("C3 两人同时补足 5/5 仅一个结算成功", codes.count(0) == 1 and all(c in (2117, 2120, 2121) for c in fail_codes),
          {"codes": codes, "msgs": [rc2.get("msg"), rc3.get("msg")]})

    after = api(B, "GET", "/tribe/orders", token=t1)["data"]["orders"][0]
    row = sql(db, f"SELECT status,settled_at FROM tribe_order WHERE id='{oid}'")[0]
    delivered = int(sql(db, f"SELECT COALESCE(SUM(delivered_qty),0) FROM tribe_order_delivery WHERE order_id='{oid}'")[0][0])
    contrib = int(sql(db, f"SELECT COUNT(*) FROM tribe_order_delivery WHERE order_id='{oid}'")[0][0])
    tp_after = int(sql(db, f"SELECT contribution_points FROM tribe WHERE id={tid}")[0][0])
    coins_after = {a: int(sql(db, f"SELECT coins FROM accounts WHERE id='{a}'")[0][0]) for a in (c1, c2, c3)}
    check("C4 订单只结算一次", after["status"] == "settled" and row[0] == "settled" and int(row[1]) > 0, {"api": after["status"], "db": row})
    check("C5 交付总量恰好等于需求（无重复入库）", delivered == Q, {"delivered": delivered, "need": Q})
    check("C6 贡献人数为 3 且分配按比例", contrib == 3 and len(after["allocations"]) == 3, {"contrib": contrib, "alloc": len(after["allocations"])})
    tp_delta = tp_after - tp_before
    check("C7 部落 TP 只加一次 100", tp_delta == 100, f"delta={tp_delta}")
    rew = o["reward_preview"]["total_coins"] if isinstance(o.get("reward_preview"), dict) else None
    coins_delta = {a: coins_after[a] - coins_before[a] for a in coins_after}
    alloc_coins = sum(a["reward_coins"] for a in after["allocations"])
    check("C8 奖励金币合计与分配一致", sum(coins_delta.values()) == alloc_coins, {"delta": coins_delta, "alloc": alloc_coins, "reward_preview": rew})

    bad = [n for n, ok, _ in RESULTS if not ok]
    print("SUMMARY:", "ALL PASS" if not bad else f"FAIL {len(bad)}: {bad}")
    sys.exit(0 if not bad else 1)


if __name__ == "__main__":
    try:
        main()
    finally:
        if os.path.exists(CONF):
            os.remove(CONF)
