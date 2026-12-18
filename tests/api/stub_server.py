#!/usr/bin/env python3
"""PPstory MVP API 参考桩服务（仅用于测试框架自校验，不是生产实现）。

背景：仓库当前只有 ReadMe.md，约定的 docs/api.md 尚未入库。
本文件实现的是测试用例清单 §0 中冻结的「契约基线」，用途有二：
1. 让自动化套件在真实 Go 服务端就绪前即可执行，验证用例与断言逻辑本身；
2. 作为协议契约的可执行说明，供服务端开发对齐字段、错误码与幂等语义。

真实服务端就绪后，用 API_BASE 指向真实服务、API_TEST_MODE=real 即可复用同一套用例。
"""
import argparse
import hashlib
import hmac
import json
import os
import re
import sqlite3
import threading
import time
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse

SECRET = b"ppstory-local-test-secret"
DB_LOCK = threading.RLock()
CLOCK_OFFSET = 0

START_COINS = int(os.environ.get("START_COINS", "100"))
STEAL_COOLDOWN = int(os.environ.get("STEAL_COOLDOWN_SECONDS", "30"))
STEAL_DAILY_LIMIT = int(os.environ.get("STEAL_DAILY_LIMIT", "20"))
PLOTS_PER_USER = int(os.environ.get("PLOTS_PER_USER", "24"))
INITIAL_UNLOCKED_PLOTS = int(os.environ.get("INITIAL_UNLOCKED_PLOTS", "6"))

# 6 种作物：生长秒数、种子价、售价、单次产量、经验、解锁等级
CROPS = [
    {"crop_id": 1, "name": "小麦", "grow_seconds": 60, "seed_cost": 10, "sell_price": 8, "yield": 3, "exp": 2, "unlock_level": 1},
    {"crop_id": 2, "name": "胡萝卜", "grow_seconds": 120, "seed_cost": 15, "sell_price": 12, "yield": 3, "exp": 3, "unlock_level": 1},
    {"crop_id": 3, "name": "土豆", "grow_seconds": 180, "seed_cost": 20, "sell_price": 18, "yield": 4, "exp": 5, "unlock_level": 2},
    {"crop_id": 4, "name": "玉米", "grow_seconds": 300, "seed_cost": 30, "sell_price": 28, "yield": 4, "exp": 8, "unlock_level": 3},
    {"crop_id": 5, "name": "番茄", "grow_seconds": 600, "seed_cost": 50, "sell_price": 45, "yield": 5, "exp": 12, "unlock_level": 4},
    {"crop_id": 6, "name": "草莓", "grow_seconds": 900, "seed_cost": 80, "sell_price": 70, "yield": 5, "exp": 20, "unlock_level": 5},
]
CROP_BY_ID = {c["crop_id"]: c for c in CROPS}
LEVELS = [(1, 0), (2, 20), (3, 60), (4, 150), (5, 300), (6, 600)]

TASKS = [
    {"task_id": 1, "kind": "plant", "title": "播种 1 次", "target": 1, "reward_coins": 20, "reward_exp": 5},
    {"task_id": 2, "kind": "harvest", "title": "收获 1 次", "target": 1, "reward_coins": 20, "reward_exp": 5},
    {"task_id": 3, "kind": "sell", "title": "出售 1 次", "target": 1, "reward_coins": 20, "reward_exp": 5},
    {"task_id": 4, "kind": "deliver", "title": "完成 1 个订单", "target": 1, "reward_coins": 50, "reward_exp": 10},
]
TASK_BY_KIND = {t["kind"]: t for t in TASKS}
TASK_BY_ID = {t["task_id"]: t for t in TASKS}

HTTP_STATUS = {
    0: 200, 1001: 401, 1002: 400, 1003: 404, 1004: 404, 1005: 405,
    2010: 429, 2011: 429, 2014: 409, 2015: 403, 2016: 409, 2017: 409,
    2018: 409, 2019: 409, 2020: 429, 3001: 403, 3002: 403,
}

CONN = None


class ApiError(Exception):
    def __init__(self, code, msg, extra=None):
        super().__init__(msg)
        self.code = code
        self.msg = msg
        self.extra = extra or {}


def now():
    return int(time.time() + CLOCK_OFFSET)


def day_key():
    # 以 UTC+8 自然日切分，跨日重置偷菜次数
    return time.strftime("%Y-%m-%d", time.gmtime(now() + 8 * 3600))


def connect(db_path):
    global CONN
    CONN = sqlite3.connect(db_path, check_same_thread=False, isolation_level=None)
    CONN.row_factory = sqlite3.Row
    CONN.executescript(
        """
        CREATE TABLE IF NOT EXISTS users(
            uid TEXT PRIMARY KEY, device_id TEXT UNIQUE, nickname TEXT,
            exp INTEGER NOT NULL DEFAULT 0, coins INTEGER NOT NULL DEFAULT 0,
            day_key TEXT, steal_count INTEGER NOT NULL DEFAULT 0, created_at INTEGER);
        CREATE TABLE IF NOT EXISTS plots(
            uid TEXT, plot_id INTEGER, state TEXT NOT NULL DEFAULT 'empty',
            crop_id INTEGER, planted_at INTEGER, mature_at INTEGER,
            stolen INTEGER NOT NULL DEFAULT 0,
            locked INTEGER NOT NULL DEFAULT 1, PRIMARY KEY(uid, plot_id));
        CREATE TABLE IF NOT EXISTS inventory(
            uid TEXT, crop_id INTEGER, qty INTEGER NOT NULL DEFAULT 0,
            PRIMARY KEY(uid, crop_id));
        CREATE TABLE IF NOT EXISTS orders(
            uid TEXT, order_id INTEGER, crop_id INTEGER, qty INTEGER,
            reward_coins INTEGER, reward_exp INTEGER,
            status TEXT NOT NULL DEFAULT 'open', PRIMARY KEY(uid, order_id));
        CREATE TABLE IF NOT EXISTS idem(
            request_id TEXT PRIMARY KEY, uid TEXT, method TEXT, path TEXT,
            payload_hash TEXT, data TEXT, created_at INTEGER);
        CREATE TABLE IF NOT EXISTS steal_cd(
            uid TEXT, target_uid TEXT, last_at INTEGER, PRIMARY KEY(uid, target_uid));
        CREATE TABLE IF NOT EXISTS tasks(
            uid TEXT, task_id INTEGER, progress INTEGER NOT NULL DEFAULT 0,
            status TEXT NOT NULL DEFAULT 'open', PRIMARY KEY(uid, task_id));
        """
    )


# ---------- 通用工具 ----------

def level_for(exp):
    level = 1
    for lv, need in LEVELS:
        if exp >= need:
            level = lv
    return level


def next_level_exp(exp):
    for lv, need in LEVELS:
        if need > exp:
            return need
    return None


def make_token(uid):
    ts = str(now())
    sig = hmac.new(SECRET, f"{uid}.{ts}".encode(), hashlib.sha256).hexdigest()[:24]
    return f"{uid}.{ts}.{sig}"


def auth(headers):
    raw = headers.get("Authorization") or ""
    if not raw.startswith("Bearer "):
        raise ApiError(1001, "未登录：缺少 Authorization")
    parts = raw[7:].strip().split(".")
    if len(parts) != 3:
        raise ApiError(1001, "token 非法")
    uid, ts, sig = parts
    expect = hmac.new(SECRET, f"{uid}.{ts}".encode(), hashlib.sha256).hexdigest()[:24]
    if not hmac.compare_digest(sig, expect):
        raise ApiError(1001, "token 签名非法")
    row = CONN.execute("SELECT uid FROM users WHERE uid=?", (uid,)).fetchone()
    if not row:
        raise ApiError(1001, "用户不存在")
    return uid


def payload_hash(method, path, body):
    raw = json.dumps({"method": method, "path": path, "body": body}, sort_keys=True, ensure_ascii=False)
    return hashlib.sha256(raw.encode()).hexdigest()


def user_row(uid):
    row = CONN.execute("SELECT * FROM users WHERE uid=?", (uid,)).fetchone()
    if not row:
        raise ApiError(1001, "用户不存在")
    return row


def ensure_day(uid):
    row = user_row(uid)
    if row["day_key"] != day_key():
        CONN.execute("UPDATE users SET day_key=?, steal_count=0 WHERE uid=?", (day_key(), uid))


def profile_data(uid):
    ensure_day(uid)
    u = user_row(uid)
    return {
        "uid": u["uid"], "nickname": u["nickname"],
        "level": level_for(u["exp"]), "exp": u["exp"],
        "next_level_exp": next_level_exp(u["exp"]), "coins": u["coins"],
        "steal_count_today": u["steal_count"], "steal_daily_limit": STEAL_DAILY_LIMIT,
        "server_time": now(),
    }


def plot_view(row):
    crop = CROP_BY_ID.get(row["crop_id"]) if row["crop_id"] else None
    t = now()
    state = "empty"
    remaining = 0
    if row["locked"]:
        state = "locked"
    elif row["state"] == "growing" and crop:
        if t >= row["mature_at"]:
            state = "mature"
        else:
            state = "growing"
            remaining = row["mature_at"] - t
    remaining_yield = 0
    if state == "mature" and crop:
        remaining_yield = max(0, crop["yield"] - row["stolen"])
    cost, need_level = plot_unlock_requirement(row["plot_id"])
    return {
        "plot_id": row["plot_id"], "state": state, "crop_id": row["crop_id"],
        "planted_at": row["planted_at"], "mature_at": row["mature_at"],
        "remaining_seconds": remaining, "remaining_yield": remaining_yield,
        "stolen": row["stolen"], "locked": bool(row["locked"]),
        "unlock_cost": cost, "unlock_level": need_level,
    }


def plot_unlock_requirement(plot_id):
    """7..24 号地可解锁：费用随序号递增，每 3 块提升 1 级门槛。"""
    offset = max(0, plot_id - INITIAL_UNLOCKED_PLOTS - 1)
    return 50 + offset * 20, 1 + (offset + 2) // 3


def get_plot(uid, plot_id):
    return CONN.execute("SELECT * FROM plots WHERE uid=? AND plot_id=?", (uid, plot_id)).fetchone()


def add_exp(uid, amount):
    u = user_row(uid)
    CONN.execute("UPDATE users SET exp=exp+? WHERE uid=?", (amount, uid))
    return level_for(u["exp"] + amount)


def add_item(uid, crop_id, qty):
    row = CONN.execute("SELECT qty FROM inventory WHERE uid=? AND crop_id=?", (uid, crop_id)).fetchone()
    if row:
        CONN.execute("UPDATE inventory SET qty=qty+? WHERE uid=? AND crop_id=?", (qty, uid, crop_id))
    elif qty != 0:
        CONN.execute("INSERT INTO inventory(uid, crop_id, qty) VALUES(?,?,?)", (uid, crop_id, qty))


def take_item(uid, crop_id, qty):
    row = CONN.execute("SELECT qty FROM inventory WHERE uid=? AND crop_id=?", (uid, crop_id)).fetchone()
    have = row["qty"] if row else 0
    if have < qty:
        raise ApiError(2008, "库存不足", {"crop_id": crop_id, "need": qty, "have": have})
    CONN.execute("UPDATE inventory SET qty=qty-? WHERE uid=? AND crop_id=?", (qty, uid, crop_id))
    return have - qty


def inventory_data(uid):
    rows = CONN.execute(
        "SELECT crop_id, qty FROM inventory WHERE uid=? AND qty>0 ORDER BY crop_id", (uid,)
    ).fetchall()
    return {"items": [{"crop_id": r["crop_id"], "qty": r["qty"]} for r in rows]}


def bump_task(uid, kind):
    task = TASK_BY_KIND[kind]
    CONN.execute(
        "UPDATE tasks SET progress=progress+1 WHERE uid=? AND task_id=? AND status='open'",
        (uid, task["task_id"]),
    )


def task_list(uid):
    rows = CONN.execute("SELECT * FROM tasks WHERE uid=? ORDER BY task_id", (uid,)).fetchall()
    result = []
    for r in rows:
        meta = TASK_BY_ID[r["task_id"]]
        result.append({
            "task_id": r["task_id"], "title": meta["title"], "target": meta["target"],
            "progress": r["progress"], "status": r["status"],
            "reward_coins": meta["reward_coins"], "reward_exp": meta["reward_exp"],
        })
    return result


# ---------- 业务服务 ----------

def login(body):
    dev = body.get("device_id")
    if not isinstance(dev, str) or not dev.strip():
        raise ApiError(1002, "device_id 必填且为字符串")
    if len(dev) > 128:
        raise ApiError(1002, "device_id 超长（>128）")
    nick = str(body.get("nickname") or "农场主")[:32]
    with DB_LOCK:
        CONN.execute("BEGIN IMMEDIATE")
        try:
            row = CONN.execute("SELECT * FROM users WHERE device_id=?", (dev,)).fetchone()
            is_new = False
            if row:
                uid = row["uid"]
                if body.get("nickname"):
                    CONN.execute("UPDATE users SET nickname=? WHERE uid=?", (nick, uid))
            else:
                uid = "u_" + uuid.uuid4().hex[:10]
                is_new = True
                CONN.execute(
                    "INSERT INTO users(uid, device_id, nickname, exp, coins, day_key, steal_count, created_at)"
                    " VALUES(?,?,?,0,?,?,0,?)",
                    (uid, dev, nick, START_COINS, day_key(), now()),
                )
                for i in range(1, PLOTS_PER_USER + 1):
                    CONN.execute(
                        "INSERT INTO plots(uid, plot_id, state, locked) VALUES(?,?, 'empty', ?)",
                        (uid, i, 0 if i <= INITIAL_UNLOCKED_PLOTS else 1))
                CONN.execute(
                    "INSERT INTO orders(uid, order_id, crop_id, qty, reward_coins, reward_exp, status)"
                    " VALUES(?,1,1,3,50,10,'open')", (uid,))
                CONN.execute(
                    "INSERT INTO orders(uid, order_id, crop_id, qty, reward_coins, reward_exp, status)"
                    " VALUES(?,2,2,3,60,12,'open')", (uid,))
                for t in TASKS:
                    CONN.execute(
                        "INSERT INTO tasks(uid, task_id, progress, status) VALUES(?,?,0,'open')",
                        (uid, t["task_id"]))
            CONN.execute("COMMIT")
        except Exception:
            CONN.execute("ROLLBACK")
            raise
    u = user_row(uid)
    return {
        "uid": uid, "token": make_token(uid), "nickname": u["nickname"],
        "level": level_for(u["exp"]), "exp": u["exp"], "coins": u["coins"],
        "is_new": is_new, "server_time": now(),
    }


def get_profile(uid):
    return profile_data(uid)


def get_plots(uid):
    rows = CONN.execute("SELECT * FROM plots WHERE uid=? ORDER BY plot_id", (uid,)).fetchall()
    return {"plots": [plot_view(r) for r in rows]}


def plant(uid, plot_id, body):
    crop_id = body.get("crop_id")
    if not isinstance(crop_id, int) or isinstance(crop_id, bool):
        raise ApiError(1002, "crop_id 必须为整数")
    crop = CROP_BY_ID.get(crop_id)
    if not crop:
        raise ApiError(2001, "作物不存在")
    p = get_plot(uid, plot_id)
    if not p:
        raise ApiError(1003, "地块不存在")
    if p["locked"]:
        cost, need_level = plot_unlock_requirement(plot_id)
        raise ApiError(2019, "地块未解锁", {"unlock_cost": cost, "unlock_level": need_level})
    if p["state"] != "empty":
        raise ApiError(2002, "地块已占用，请先收获")
    u = user_row(uid)
    if level_for(u["exp"]) < crop["unlock_level"]:
        raise ApiError(3001, f"作物未解锁，需要等级 {crop['unlock_level']}",
                       {"need_level": crop["unlock_level"], "level": level_for(u["exp"])})
    if u["coins"] < crop["seed_cost"]:
        raise ApiError(2005, "金币不足", {"need": crop["seed_cost"], "coins": u["coins"]})
    t = now()
    CONN.execute("UPDATE users SET coins=coins-? WHERE uid=?", (crop["seed_cost"], uid))
    CONN.execute(
        "UPDATE plots SET state='growing', crop_id=?, planted_at=?, mature_at=?, stolen=0"
        " WHERE uid=? AND plot_id=?",
        (crop_id, t, t + crop["grow_seconds"], uid, plot_id),
    )
    bump_task(uid, "plant")
    u = user_row(uid)
    return {
        "plot": plot_view(get_plot(uid, plot_id)),
        "cost": crop["seed_cost"], "coins": u["coins"], "server_time": t,
    }


def unlock_plot(uid, plot_id, body):
    p = get_plot(uid, plot_id)
    if not p:
        raise ApiError(1003, "地块不存在")
    if not p["locked"]:
        raise ApiError(2018, "地块已解锁，无需重复解锁")
    cost, need_level = plot_unlock_requirement(plot_id)
    u = user_row(uid)
    level = level_for(u["exp"])
    if level < need_level:
        raise ApiError(3002, f"解锁该地块需要等级 {need_level}",
                       {"need_level": need_level, "level": level})
    if u["coins"] < cost:
        raise ApiError(2005, "金币不足", {"need": cost, "coins": u["coins"]})
    CONN.execute("UPDATE users SET coins=coins-? WHERE uid=?", (cost, uid))
    CONN.execute("UPDATE plots SET locked=0 WHERE uid=? AND plot_id=?", (uid, plot_id))
    u = user_row(uid)
    return {
        "plot": plot_view(get_plot(uid, plot_id)),
        "cost": cost, "coins": u["coins"], "level": level,
    }


def harvest(uid, plot_id, body):
    p = get_plot(uid, plot_id)
    if not p:
        raise ApiError(1003, "地块不存在")
    if p["state"] == "empty" or not p["crop_id"]:
        raise ApiError(2003, "地块为空，无可收获作物")
    crop = CROP_BY_ID[p["crop_id"]]
    t = now()
    if t < p["mature_at"]:
        raise ApiError(2004, "作物未成熟", {"remaining_seconds": p["mature_at"] - t})
    amount = max(0, crop["yield"] - p["stolen"])
    add_item(uid, p["crop_id"], amount)
    level = add_exp(uid, crop["exp"])
    CONN.execute(
        "UPDATE plots SET state='empty', crop_id=NULL, planted_at=NULL, mature_at=NULL, stolen=0"
        " WHERE uid=? AND plot_id=?", (uid, plot_id))
    bump_task(uid, "harvest")
    u = user_row(uid)
    return {
        "plot_id": plot_id, "crop_id": crop["crop_id"], "amount": amount,
        "exp_gain": crop["exp"], "exp": u["exp"], "level": level,
        "coins": u["coins"], "inventory": inventory_data(uid)["items"],
    }


def sell(uid, body):
    crop_id = body.get("crop_id")
    qty = body.get("qty")
    if not isinstance(crop_id, int) or isinstance(crop_id, bool):
        raise ApiError(1002, "crop_id 必须为整数")
    if not isinstance(qty, int) or isinstance(qty, bool) or qty <= 0:
        raise ApiError(1002, "qty 必须为正整数")
    if qty > 10 ** 9:
        raise ApiError(1002, "qty 超过上限")
    crop = CROP_BY_ID.get(crop_id)
    if not crop:
        raise ApiError(2001, "作物不存在")
    row = CONN.execute("SELECT qty FROM inventory WHERE uid=? AND crop_id=?", (uid, crop_id)).fetchone()
    have = row["qty"] if row else 0
    if have < qty:
        raise ApiError(2008, "库存不足", {"crop_id": crop_id, "need": qty, "have": have})
    income = qty * crop["sell_price"]
    CONN.execute("UPDATE inventory SET qty=qty-? WHERE uid=? AND crop_id=?", (qty, uid, crop_id))
    CONN.execute("UPDATE users SET coins=coins+? WHERE uid=?", (income, uid))
    bump_task(uid, "sell")
    u = user_row(uid)
    return {
        "crop_id": crop_id, "qty": qty, "unit_price": crop["sell_price"],
        "coins_gained": income, "coins": u["coins"],
    }


def get_orders(uid):
    rows = CONN.execute("SELECT * FROM orders WHERE uid=? ORDER BY order_id", (uid,)).fetchall()
    orders = []
    for r in rows:
        orders.append({
            "order_id": r["order_id"], "crop_id": r["crop_id"], "qty": r["qty"],
            "reward_coins": r["reward_coins"], "reward_exp": r["reward_exp"],
            "status": r["status"],
        })
    return {"orders": orders}


def deliver(uid, order_id, body):
    row = CONN.execute("SELECT * FROM orders WHERE uid=? AND order_id=?", (uid, order_id)).fetchone()
    if not row:
        raise ApiError(2006, "订单不存在")
    if row["status"] == "delivered":
        raise ApiError(2007, "订单已交付，请勿重复提交")
    take_item(uid, row["crop_id"], row["qty"])
    CONN.execute("UPDATE orders SET status='delivered' WHERE uid=? AND order_id=?", (uid, order_id))
    CONN.execute("UPDATE users SET coins=coins+? WHERE uid=?", (row["reward_coins"], uid))
    level = add_exp(uid, row["reward_exp"])
    bump_task(uid, "deliver")
    u = user_row(uid)
    return {
        "order_id": order_id, "status": "delivered",
        "reward_coins": row["reward_coins"], "reward_exp": row["reward_exp"],
        "coins": u["coins"], "exp": u["exp"], "level": level,
    }


def get_friends(uid):
    rows = CONN.execute("SELECT uid, nickname, exp FROM users WHERE uid<>? ORDER BY created_at", (uid,)).fetchall()
    friends = []
    for r in rows:
        plots = CONN.execute("SELECT * FROM plots WHERE uid=?", (r["uid"],)).fetchall()
        stealable = sum(1 for p in plots if plot_view(p)["state"] == "mature" and plot_view(p)["remaining_yield"] > 0)
        friends.append({
            "uid": r["uid"], "nickname": r["nickname"],
            "level": level_for(r["exp"]), "stealable_count": stealable,
        })
    return {"friends": friends}


def friend_plots(uid, target_uid):
    if not CONN.execute("SELECT uid FROM users WHERE uid=?", (target_uid,)).fetchone():
        raise ApiError(1003, "好友不存在")
    if target_uid == uid:
        raise ApiError(2012, "不能查看自己的偷菜视图")
    rows = CONN.execute("SELECT * FROM plots WHERE uid=? ORDER BY plot_id", (target_uid,)).fetchall()
    return {"uid": target_uid, "plots": [plot_view(r) for r in rows]}


def steal(uid, target_uid, plot_id, body):
    if target_uid == uid:
        raise ApiError(2012, "不能偷自己的菜")
    if not CONN.execute("SELECT uid FROM users WHERE uid=?", (target_uid,)).fetchone():
        raise ApiError(1003, "好友不存在")
    p = get_plot(target_uid, plot_id)
    if not p:
        raise ApiError(1003, "目标地块不存在")
    view = plot_view(p)
    if view["state"] != "mature":
        raise ApiError(2013, "目标地块没有可偷的成熟作物", {"state": view["state"]})
    t = now()
    cd = CONN.execute("SELECT last_at FROM steal_cd WHERE uid=? AND target_uid=?", (uid, target_uid)).fetchone()
    if cd and t - cd["last_at"] < STEAL_COOLDOWN:
        raise ApiError(2011, "偷菜冷却中", {"retry_after": STEAL_COOLDOWN - (t - cd["last_at"])})
    ensure_day(uid)
    u = user_row(uid)
    if u["steal_count"] >= STEAL_DAILY_LIMIT:
        raise ApiError(2010, "今日偷菜次数已达上限",
                       {"steal_count_today": u["steal_count"], "limit": STEAL_DAILY_LIMIT})
    crop = CROP_BY_ID[p["crop_id"]]
    cap = max(1, crop["yield"] // 2)
    remaining = cap - p["stolen"]
    if remaining <= 0:
        raise ApiError(2013, "该地块已被偷完", {"remaining_yield": 0})
    amount = min(max(1, crop["yield"] // 3), remaining)
    add_item(uid, p["crop_id"], amount)
    CONN.execute("UPDATE plots SET stolen=stolen+? WHERE uid=? AND plot_id=?", (amount, target_uid, plot_id))
    CONN.execute(
        "INSERT INTO steal_cd(uid, target_uid, last_at) VALUES(?,?,?)"
        " ON CONFLICT(uid, target_uid) DO UPDATE SET last_at=excluded.last_at",
        (uid, target_uid, t))
    CONN.execute("UPDATE users SET steal_count=steal_count+1 WHERE uid=?", (uid,))
    u = user_row(uid)
    return {
        "target_uid": target_uid, "plot_id": plot_id, "crop_id": p["crop_id"],
        "amount": amount, "remaining_stealable": cap - p["stolen"] - amount,
        "steal_count_today": u["steal_count"], "steal_daily_limit": STEAL_DAILY_LIMIT,
        "cooldown_seconds": STEAL_COOLDOWN,
    }


def get_tasks(uid):
    return {"tasks": task_list(uid)}


def claim_task(uid, task_id, body):
    row = CONN.execute("SELECT * FROM tasks WHERE uid=? AND task_id=?", (uid, task_id)).fetchone()
    if not row:
        raise ApiError(1003, "任务不存在")
    if row["status"] == "claimed":
        raise ApiError(2017, "任务奖励已领取")
    meta = TASK_BY_ID[task_id]
    if row["progress"] < meta["target"]:
        raise ApiError(2016, "任务未完成", {"progress": row["progress"], "target": meta["target"]})
    CONN.execute("UPDATE tasks SET status='claimed' WHERE uid=? AND task_id=?", (uid, task_id))
    CONN.execute("UPDATE users SET coins=coins+? WHERE uid=?", (meta["reward_coins"], uid))
    level = add_exp(uid, meta["reward_exp"])
    u = user_row(uid)
    return {
        "task_id": task_id, "status": "claimed",
        "reward_coins": meta["reward_coins"], "reward_exp": meta["reward_exp"],
        "coins": u["coins"], "exp": u["exp"], "level": level,
    }


def config_limits():
    return {
        "steal_cooldown_seconds": STEAL_COOLDOWN,
        "steal_daily_limit": STEAL_DAILY_LIMIT,
        "plots_per_user": PLOTS_PER_USER,
        "initial_unlocked_plots": INITIAL_UNLOCKED_PLOTS,
        "request_id_required": True,
        "server_time_authoritative": True,
    }


# ---------- 幂等包装 ----------

def with_idempotency(uid, method, path, body, fn):
    rid = body.get("request_id") if isinstance(body, dict) else None
    if not isinstance(rid, str) or not rid.strip():
        raise ApiError(1002, "request_id 必填")
    if len(rid) > 64:
        raise ApiError(1002, "request_id 超长（>64）")
    ph = payload_hash(method, path, body)
    with DB_LOCK:
        CONN.execute("BEGIN IMMEDIATE")
        try:
            row = CONN.execute("SELECT * FROM idem WHERE request_id=?", (rid,)).fetchone()
            if row:
                if (row["uid"] != uid or row["method"] != method
                        or row["path"] != path or row["payload_hash"] != ph):
                    raise ApiError(2014, "request_id 冲突：相同 request_id 携带了不同请求内容")
                data = json.loads(row["data"])
                data["replayed"] = True
                CONN.execute("COMMIT")
                return data
            data = fn()
            CONN.execute(
                "INSERT INTO idem(request_id, uid, method, path, payload_hash, data, created_at)"
                " VALUES(?,?,?,?,?,?,?)",
                (rid, uid, method, path, ph, json.dumps(data, ensure_ascii=False), now()))
            CONN.execute("COMMIT")
            return data
        except Exception:
            CONN.execute("ROLLBACK")
            raise


# ---------- 路由 ----------

def dispatch(method, path, body, headers):
    if path == "/api/v1/auth/login":
        if method != "POST":
            raise ApiError(1005, "方法不被允许")
        return login(body)

    m = re.fullmatch(r"/api/v1/__test__/(advance|reset)", path)
    if m:
        global CLOCK_OFFSET
        if method != "POST":
            raise ApiError(1005, "方法不被允许")
        if m.group(1) == "reset":
            with DB_LOCK:
                CONN.execute("BEGIN IMMEDIATE")
                for t in ("users", "plots", "inventory", "orders", "idem", "steal_cd", "tasks"):
                    CONN.execute(f"DELETE FROM {t}")
                CONN.execute("COMMIT")
            CLOCK_OFFSET = 0
            return {"reset": True}
        seconds = body.get("seconds")
        if not isinstance(seconds, int) or isinstance(seconds, bool):
            raise ApiError(1002, "seconds 必须为整数")
        CLOCK_OFFSET += seconds
        return {"clock_offset": CLOCK_OFFSET, "server_time": now()}

    uid = auth(headers)

    if path == "/api/v1/profile" and method == "GET":
        return profile_data(uid)
    if path == "/api/v1/plots" and method == "GET":
        return get_plots(uid)
    if path == "/api/v1/warehouse" and method == "GET":
        return inventory_data(uid)
    if path == "/api/v1/orders" and method == "GET":
        return get_orders(uid)
    if path == "/api/v1/friends" and method == "GET":
        return get_friends(uid)
    if path == "/api/v1/tasks" and method == "GET":
        return get_tasks(uid)
    if path == "/api/v1/config/crops" and method == "GET":
        return {"crops": CROPS}
    if path == "/api/v1/config/limits" and method == "GET":
        return config_limits()

    m = re.fullmatch(r"/api/v1/plots/(\d+)/unlock", path)
    if m:
        if method != "POST":
            raise ApiError(1005, "方法不被允许")
        plot_id = int(m.group(1))
        return with_idempotency(uid, method, path, body, lambda: unlock_plot(uid, plot_id, body))

    m = re.fullmatch(r"/api/v1/plots/(\d+)/plant", path)
    if m:
        if method != "POST":
            raise ApiError(1005, "方法不被允许")
        plot_id = int(m.group(1))
        return with_idempotency(uid, method, path, body, lambda: plant(uid, plot_id, body))

    m = re.fullmatch(r"/api/v1/plots/(\d+)/harvest", path)
    if m:
        if method != "POST":
            raise ApiError(1005, "方法不被允许")
        plot_id = int(m.group(1))
        return with_idempotency(uid, method, path, body, lambda: harvest(uid, plot_id, body))

    if path == "/api/v1/warehouse/sell":
        if method != "POST":
            raise ApiError(1005, "方法不被允许")
        return with_idempotency(uid, method, path, body, lambda: sell(uid, body))

    m = re.fullmatch(r"/api/v1/orders/(\d+)/deliver", path)
    if m:
        if method != "POST":
            raise ApiError(1005, "方法不被允许")
        order_id = int(m.group(1))
        return with_idempotency(uid, method, path, body, lambda: deliver(uid, order_id, body))

    m = re.fullmatch(r"/api/v1/friends/([^/]+)/plots", path)
    if m:
        if method != "GET":
            raise ApiError(1005, "方法不被允许")
        return friend_plots(uid, m.group(1))

    m = re.fullmatch(r"/api/v1/friends/([^/]+)/plots/(\d+)/steal", path)
    if m:
        if method != "POST":
            raise ApiError(1005, "方法不被允许")
        target_uid, plot_id = m.group(1), int(m.group(2))
        return with_idempotency(
            uid, method, path, body, lambda: steal(uid, target_uid, plot_id, body))

    m = re.fullmatch(r"/api/v1/tasks/(\d+)/claim", path)
    if m:
        if method != "POST":
            raise ApiError(1005, "方法不被允许")
        return with_idempotency(
            uid, method, path, body, lambda: claim_task(uid, int(m.group(1)), body))

    raise ApiError(1004, "接口不存在")


# ---------- HTTP ----------

class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def _read_body(self):
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b""
        if not raw:
            return {}
        try:
            data = json.loads(raw)
        except json.JSONDecodeError:
            raise ApiError(1002, "请求体不是合法 JSON")
        if not isinstance(data, dict):
            raise ApiError(1002, "请求体必须是 JSON 对象")
        return data

    def _handle(self, method):
        try:
            body = self._read_body() if method in ("POST", "PUT") else {}
            data = dispatch(method, urlparse(self.path).path, body, self.headers)
            status, payload = 200, {"code": 0, "msg": "ok", "server_time": now(), "data": data}
        except ApiError as e:
            status = HTTP_STATUS.get(e.code, 409)
            payload = {"code": e.code, "msg": e.msg, "server_time": now(), "data": e.extra}
        except Exception as e:  # noqa: BLE001 - 桩服务需要把未知异常暴露给测试
            status = 500
            payload = {"code": 5000, "msg": f"internal error: {e}", "server_time": now(), "data": {}}
        raw = json.dumps(payload, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self):
        self._handle("GET")

    def do_POST(self):
        self._handle("POST")

    def log_message(self, fmt, *args):
        if os.environ.get("STUB_VERBOSE"):
            super().log_message(fmt, *args)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=18099)
    parser.add_argument("--db", default=":memory:")
    args = parser.parse_args()
    connect(args.db)
    server = ThreadingHTTPServer((args.host, args.port), Handler)
    print(f"PPstory stub server listening on http://{args.host}:{args.port}/api/v1", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass


if __name__ == "__main__":
    main()
