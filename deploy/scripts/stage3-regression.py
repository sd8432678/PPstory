#!/usr/bin/env python3
"""阶段3 staging 实库回归（8082）。"""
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

BASE = "http://127.0.0.1:8082/api/v1"
DB = "ppstory_staging"
CONF = "/tmp/.s3.cnf"
R = []


def check(name, ok, detail=""):
    R.append((name, ok))
    print(("PASS " if ok else "FAIL ") + name + (("  " + json.dumps(detail, ensure_ascii=False)) if detail else ""))


def init_db():
    line = [x for x in open("/etc/ppstory/ppstory-staging.env", encoding="utf-8") if x.startswith("PPSTORY_MYSQL_DSN=")][0]
    dsn = line.split("=", 1)[1].strip().strip("'")
    u, p, h, po, db = re.match(r"([^:]+):([^@]*)@tcp\(([^:)]+)(?::(\d+))?\)/([^?]+)", dsn).groups()
    open(CONF, "w").write(f"[client]\nuser={u}\npassword={p}\nhost={h}\nport={po or '3306'}\n")
    os.chmod(CONF, 0o600)


def sql(q):
    out = subprocess.check_output(["mysql", "--defaults-extra-file=" + CONF, "-N", "-B", DB, "-e", q], text=True)
    return [x.split("\t") for x in out.splitlines() if x]


def api(method, path, body=None, token=None, idem=None, timeout=20):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    if idem:
        req.add_header("Idempotency-Key", idem)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return json.loads(r.read())
    except urllib.error.HTTPError as e:
        return json.loads(e.read())


def login(dev, nick="阶段3"):
    r = api("POST", "/auth/guest", {"device_id": dev, "nickname": nick})
    assert r["code"] == 0, r
    return r["data"]["token"], r["data"]["farm"]["player"]["id"]


def now_ms():
    return int(time.time() * 1000)


def setup(ids, coins=5000):
    IN = "(" + ",".join("'%s'" % i for i in ids) + ")"
    sql(f"UPDATE accounts SET exp=1700, level=6, coins={coins} WHERE id IN {IN}")


def planted_at(acct, idx):
    return sql(f"SELECT planted_at FROM plots WHERE account_id='{acct}' AND plot_index={idx}")[0][0]


def set_plot(acct, idx, unix_s, crop="wheat", yield_total=10, ripe_delta_s=120, stolen=0):
    """state=growing，planted_at/ripe_at 相对当前时间。"""
    now = now_ms()
    planted = now - int(unix_s * 1000)
    ripe = planted + int(ripe_delta_s * 1000)
    sql(f"UPDATE plots SET unlocked=1,state='growing',crop_id='{crop}',planted_at={planted},ripe_at={ripe},yield_total={yield_total},stolen_qty={stolen},steal_count=0 WHERE account_id='{acct}' AND plot_index={idx}")


def clear_events(acct):
    sql(f"DELETE FROM plot_events WHERE account_id='{acct}'")


def reset(prefix):
    rows = sql(f"SELECT id FROM accounts WHERE device_id LIKE '{prefix}%'")
    ids = [r[0] for r in rows]
    if not ids:
        return ids
    IN = "(" + ",".join("'%s'" % i for i in ids) + ")"
    tribes = [r[0] for r in sql(f"SELECT DISTINCT tribe_id FROM tribe_member WHERE account_id IN {IN}")]
    tin = "(" + ",".join(tribes) + ")" if tribes else "(0)"
    stmts = [
        f"DELETE FROM plot_events WHERE account_id IN {IN}",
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
        f"DELETE FROM tribe_aid_daily WHERE tribe_id IN {tin} OR account_id IN {IN}",
        f"DELETE FROM tribe_guard WHERE tribe_id IN {tin}",
        f"DELETE FROM tribe_daily_login WHERE tribe_id IN {tin} OR account_id IN {IN}",
        f"DELETE FROM tribe_member WHERE tribe_id IN {tin} OR account_id IN {IN}",
        f"DELETE FROM tribe WHERE id IN {tin}",
        f"DELETE FROM accounts WHERE id IN {IN}",
    ]
    sql("START TRANSACTION; " + ";".join(stmts) + "; COMMIT;")
    return ids


def concurrent(fns):
    import threading
    barrier = threading.Barrier(len(fns))

    def run(f):
        barrier.wait()
        return f()

    with ThreadPoolExecutor(max_workers=len(fns)) as ex:
        return list(ex.map(run, fns))


def farm(token):
    return api("GET", "/farm", token=token)


def guard_patch(chance):
    f = "/etc/ppstory/stage2_config.json"
    c = json.load(open(f))
    g = c["aid"]["guard"]
    g.pop("steal_block_chance", None)
    g["stealBlockChance"] = chance
    json.dump(c, open(f, "w"), ensure_ascii=False, indent=2)
    subprocess.check_call(["systemctl", "restart", "ppstory-server-staging"])
    for _ in range(60):
        try:
            with urllib.request.urlopen("http://127.0.0.1:8082/healthz", timeout=1) as r:
                if r.status == 200:
                    return
        except Exception:
            pass
        time.sleep(0.5)
    raise SystemExit("服务重启后 healthz 未恢复")


def main():
    init_db()
    reset("e2e_s3_")
    ta, a = login("e2e_s3_a", "阶段3主")
    tb, b = login("e2e_s3_b", "阶段3助")
    tc, c = login("e2e_s3_c", "阶段3三")
    tx, x = login("e2e_s3_x", "阶段3偷")
    t13, t13id = login("e2e_s3_t13", "阶段3引导")
    setup([a, b, c, x, t13])
    now = now_ms()

    # ---------- T1 概率可复现 ----------
    clear_events(a)
    set_plot(a, 0, 60, yield_total=20)           # 50% 窗口
    set_plot(a, 1, 10, yield_total=20)           # 8% 窗口，不应生成
    r1 = farm(ta)["data"]["plots"]
    time.sleep(1.2)
    r2 = farm(ta)["data"]["plots"]
    e1 = {p["index"]: p.get("event") for p in r1}
    e2 = {p["index"]: p.get("event") for p in r2}
    def _norm(m):
        out = {}
        for k, v in m.items():
            if v:
                v = dict(v); v.pop("remaining_seconds", None)
            out[k] = v
        return out
    check("T1 两次读取事件一致（可复现）", _norm(e1) == _norm(e2), {"first": e1, "second": e2})
    check("T1 窗口外地块不生成事件", e1.get(1) is None, e1.get(1))
    natural = e1.get(0)
    found = natural is not None
    tried = []
    if natural is not None:
        check("T1 事件字段完整", {"kind", "deadline_at", "remaining_seconds", "resolved"} <= set(natural), natural)
    else:
        # 小麦 10%：换多个 planted_at 直到命中，命中后仍要求两次读取一致。
        for off in (62, 64, 66, 68, 70, 72, 58, 56):
            clear_events(a)
            set_plot(a, 0, off, yield_total=20)
            g1 = {p["index"]: p.get("event") for p in farm(ta)["data"]["plots"]}
            g2 = {p["index"]: p.get("event") for p in farm(ta)["data"]["plots"]}
            tried.append(off)
            if g1 == g2:
                pass
            if g1.get(0) is not None:
                found = True
                check("T1b 命中后字段完整且两次一致", g1 == g2 and {"kind", "deadline_at", "remaining_seconds", "resolved"} <= set(g1[0]), {"offset": off, "event": g1[0]})
                break
    check("T1 概率窗口内可产出事件（可复现）", found, {"tried": tried, "event": natural})

    # ---------- T2 减产 20% ----------
    now = now_ms()
    set_plot(a, 2, 130, yield_total=10, ripe_delta_s=120)  # 已成熟
    cyc = f"{a}:2:{planted_at(a, 2)}"
    sql(f"INSERT INTO plot_events (id,account_id,plot_index,cycle_key,kind,spawn_at,deadline_at,spawn_day_start_at,resolved,resolved_by,resolved_at) VALUES ('pev_reg1','{a}',2,'{cyc}','water',{now-60000},{now-1000},{now-3600000},0,'',0)")
    h = api("POST", "/farm/plots/2/harvest", {}, ta, uuid.uuid4().hex)
    qty = sum(g["qty"] for g in h["data"].get("gained", []))
    ev = sql(f"SELECT resolved,resolved_by FROM plot_events WHERE id='pev_reg1'")[0]
    check("T2 未处理减产 20%（10→8）", h["code"] == 0 and qty == 8, {"code": h["code"], "qty": qty, "gained": h["data"].get("gained")})
    check("T2 收获落库 resolved", ev[0] == "1" and ev[1] == a, ev)

    # 最低 1：产量 1 → max(1,floor(0.8))=1
    set_plot(a, 3, 130, yield_total=1, ripe_delta_s=120)
    cyc3 = f"{a}:3:{planted_at(a, 3)}"
    sql(f"INSERT INTO plot_events (id,account_id,plot_index,cycle_key,kind,spawn_at,deadline_at,spawn_day_start_at,resolved,resolved_by,resolved_at) VALUES ('pev_reg2','{a}',3,'{cyc3}','pest',{now-60000},{now-1000},{now-3600000},0,'',0)")
    h2 = api("POST", "/farm/plots/3/harvest", {}, ta, uuid.uuid4().hex)
    qty2 = sum(g["qty"] for g in h2["data"].get("gained", []))
    check("T2b 保底 1（1→1）", qty2 == 1, {"qty": qty2})

    # ---------- T3 并发处理一次 ----------
    clear_events(a)
    for i in range(4):
        set_plot(a, i, 5, yield_total=20)   # 窗口外，避免自动补生成干扰
    set_plot(a, 4, 10, yield_total=20)
    cyc4 = f"{a}:4:{planted_at(a, 4)}"
    sql(f"INSERT INTO plot_events (id,account_id,plot_index,cycle_key,kind,spawn_at,deadline_at,spawn_day_start_at,resolved,resolved_by,resolved_at) VALUES ('pev_reg3','{a}',4,'{cyc4}','water',{now-60000},{now+600000},{now-3600000},0,'',0)")
    exp_before = int(sql(f"SELECT exp FROM accounts WHERE id='{b}'")[0][0])
    r1c, r2c = concurrent([
        lambda: api("POST", f"/farms/{a}/care", {"kind": "water"}, tb, uuid.uuid4().hex),
        lambda: api("POST", f"/farms/{a}/care", {"kind": "water"}, tb, uuid.uuid4().hex),
    ])
    handled = r1c.get("data", {}).get("handled", 0) + r2c.get("data", {}).get("handled", 0)
    exp_after = int(sql(f"SELECT exp FROM accounts WHERE id='{b}'")[0][0])
    check("T3 并发照顾同一事件只结算一次", handled == 1 and exp_after - exp_before == 2, {"handled": handled, "exp_delta": exp_after - exp_before, "codes": [r1c["code"], r2c["code"]]})

    # ---------- T4 一键偷菜上限 ----------
    for i in range(5):
        set_plot(a, 10 + i, 130, yield_total=5, ripe_delta_s=120)
    sql(f"DELETE FROM tribe_guard WHERE target_id='{a}'")
    sql(f"DELETE FROM steal_records WHERE victim_id='{a}'")
    sql(f"DELETE FROM steal_attempts_daily WHERE account_id='{x}'")
    br = api("POST", f"/farms/{a}/steal/batch", {}, tx, uuid.uuid4().hex)
    s = br.get("data", {}).get("summary", {})
    check("T4 上限 3（min 次数/每日被偷/可偷）", br["code"] == 0 and s.get("stolen") == 3, {"code": br["code"], "summary": s})

    time.sleep(6)
    sql(f"DELETE FROM steal_records WHERE victim_id='{a}'")
    sql(f"DELETE FROM steal_attempts_daily WHERE account_id='{x}'")
    sql(f"UPDATE plots SET stolen_qty=0,steal_count=0 WHERE account_id='{a}' AND plot_index BETWEEN 10 AND 14")
    for i in range(2):
        sql(f"INSERT INTO steal_records (id,thief_id,thief_nickname,victim_id,victim_nickname,victim_plot_index,crop_id,qty,cycle_key,created_at) VALUES ('stl_reg{i}','{c}','三','{a}','主',{20+i},'wheat',1,'reg{i}',{now_ms()})")
    br2 = api("POST", f"/farms/{a}/steal/batch", {}, tx, uuid.uuid4().hex)
    s2 = br2.get("data", {}).get("summary", {})
    check("T4b 今日已被偷 2 次时只能再偷 1 块", br2["code"] == 0 and s2.get("stolen") == 1, {"code": br2["code"], "summary": s2})

    # 守夜必拦（临时把拦截率改为 1.0）
    sql(f"DELETE FROM steal_records WHERE victim_id='{a}'")
    time.sleep(6)
    sql(f"DELETE FROM steal_attempts_daily WHERE account_id='{x}'")
    sql(f"UPDATE plots SET stolen_qty=0,steal_count=0 WHERE account_id='{a}' AND plot_index BETWEEN 10 AND 14")
    sql(f"INSERT INTO tribe_guard (target_id,tribe_id,helper_id,expires_at,updated_at) VALUES ('{a}',0,'',{now_ms()+7200000},{now_ms()}) ON DUPLICATE KEY UPDATE expires_at=VALUES(expires_at), updated_at=VALUES(updated_at)")
    guard_patch(1.0)
    tb1 = api("POST", f"/farms/{a}/steal/batch", {}, tx, uuid.uuid4().hex)
    sb = tb1.get("data", {}).get("summary", {})
    used = int(sql(f"SELECT used FROM steal_attempts_daily WHERE account_id='{x}'")[0][0])
    check("T4c 守夜必拦：blocked=3 且扣 3 次", tb1["code"] == 0 and sb.get("blocked") == 3 and sb.get("stolen") == 0 and used == 3, {"summary": sb, "used": used})
    guard_patch(0.5)
    sql(f"DELETE FROM tribe_guard WHERE target_id='{a}'")

    # ---------- T5 care 配额与帮浇共用 ----------
    # 建部落：a 创建，b/c 加入，Lv3
    tr = api("POST", "/tribe/create", {"name": "阶段3验证", "tag": "S3T1"}, ta, uuid.uuid4().hex)
    tid = tr["data"]["tribe"]["id"]
    for tk in (tb, tc):
        api("POST", f"/tribes/{tid}/join", {}, tk, uuid.uuid4().hex)
    sql(f"UPDATE tribe SET contribution_points=1200, level=3, member_count=3 WHERE id={tid.replace('tribe_','')}")
    # b 帮浇 c 的 4 块地（Lv3 帮浇上限 4）
    for i in range(4):
        set_plot(c, 10 + i, 10, yield_total=20)
        api("POST", "/tribe/aid/water", {"target_account_id": c, "plot_index": 10 + i}, tb, uuid.uuid4().hex)
    used_water = int(sql(f"SELECT water_used FROM tribe_aid_daily WHERE tribe_id={tid.replace('tribe_','')} AND account_id='{b}'")[0][0])
    # b 照顾 a 的 2 个事件：第 1 个成功，第 2 个因配额（5-4=1）不足
    now = now_ms()
    for idx, eid in ((5, "pev_reg4"), (6, "pev_reg5")):
        set_plot(a, idx, 10, yield_total=20)
        cyc = f"{a}:{idx}:{planted_at(a, idx)}"
        sql(f"INSERT INTO plot_events (id,account_id,plot_index,cycle_key,kind,spawn_at,deadline_at,spawn_day_start_at,resolved,resolved_by,resolved_at) VALUES ('{eid}','{a}',{idx},'{cyc}','water',{now-60000},{now+600000},{now-3600000},0,'',0)")
    cr = api("POST", f"/farms/{a}/care", {}, tb, uuid.uuid4().hex)
    cr2 = api("POST", f"/farms/{a}/care", {}, tb, uuid.uuid4().hex)
    q = cr.get("data", {}).get("care_quota", {})
    check("T5 与帮浇共用配额（帮浇 4 次后只能照顾 1 次）", used_water == 4 and cr["code"] == 0 and cr["data"]["handled"] == 1 and cr2["code"] == 2112 and q.get("used") == 5 and q.get("remaining") == 0,
          {"used_water": used_water, "care": cr.get("data", {}).get("handled"), "second": cr2["code"], "quota": q})

    # ---------- T6 第 13 步强制事件 ----------
    sql(f"UPDATE accounts SET quest_step=12, quest_counters='{{}}' WHERE id='{t13id}'")
    clear_events(t13id)
    set_plot(t13id, 0, 10, yield_total=20)
    f1 = farm(t13).get("data", {}).get("plots", [])
    time.sleep(0.5)
    f2 = farm(t13).get("data", {}).get("plots", [])
    ev1 = next((p.get("event") for p in f1 if p["index"] == 0), None)
    cnt = int(sql(f"SELECT COUNT(*) FROM plot_events WHERE account_id='{t13id}' AND resolved=0")[0][0])
    check("T6 第13步强制生成事件且不重复", ev1 is not None and ev1.get("kind") == "water" and cnt == 1, {"event": ev1, "pending": cnt})

    bad = [n for n, ok in R if not ok]
    print("SUMMARY:", "ALL PASS" if not bad else "FAIL " + ",".join(bad))
    sys.exit(0 if not bad else 1)


if __name__ == "__main__":
    try:
        main()
    finally:
        if os.path.exists(CONF):
            os.remove(CONF)
