#!/usr/bin/env python3
"""D1-D3 长周期快照工具（真实 24h 间隔）。

用法：
  python3 long_cycle_d1_d3.py --once     # 立即记一条快照
  python3 long_cycle_d1_d3.py --loop     # 每 24h 记一次，共 3 个游戏日
账号复用 e2e_8iim11uh_046d1；不新建账号，不写库。
"""
import argparse
import json
import time
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
DEVICE = "e2e_8iim11uh_046d1"
OUT = "tests/api/reports/long-cycle-d1-d3.jsonl"


def call(method, path, token=None, payload=None):
    h = {"Accept": "application/json"}
    if token:
        h["Authorization"] = "Bearer " + token
    kw = {"headers": h, "timeout": 20}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    return requests.request(method, BASE + path, **kw).json()


def snapshot(day):
    d = call("POST", "/api/v1/auth/guest", None,
             {"device_id": DEVICE, "nickname": "D1"}).get("data") or {}
    tok = d.get("token")
    p = (call("GET", "/api/v1/profile", tok).get("data") or {})
    f = (call("GET", "/api/v1/farm", tok).get("data") or {})
    n = (call("GET", "/api/v1/newbie", tok).get("data") or {})
    o = (call("GET", "/api/v1/orders", tok).get("data") or {}).get("items") or []
    inv = {i["item_id"]: i["qty"] for i in f.get("inventory") or []}
    row = {
        "day": day,
        "at": datetime.now().isoformat(),
        "level": p.get("level"),
        "exp": p.get("exp"),
        "coins": p.get("coins"),
        "plot_count": p.get("plot_count"),
        "unlocked_plots": sum(1 for x in f.get("plots") or [] if x.get("unlocked")),
        "wheat_seed": inv.get("wheat_seed", 0),
        "carrot_seed": inv.get("carrot_seed", 0),
        "newbie_completed": n.get("completed_steps"),
        "newbie_xp": n.get("granted_xp"),
        "newbie_coins": n.get("granted_coins"),
        "open_orders": sum(1 for x in o if x.get("status") == "open"),
    }
    with open(OUT, "a", encoding="utf-8") as fh:
        fh.write(json.dumps(row, ensure_ascii=False) + "\n")
    print(json.dumps(row, ensure_ascii=False))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--once", action="store_true")
    ap.add_argument("--loop", action="store_true")
    args = ap.parse_args()
    if args.once or not args.loop:
        snapshot(1)
        return
    for day in (1, 2, 3):
        snapshot(day)
        if day < 3:
            time.sleep(86400)


if __name__ == "__main__":
    main()
