#!/usr/bin/env python3
"""0.4.8 短 TTL 实例（8082，120s）订单过期验收。

口径（2026-12-18 服务端/策划确认）：
- 非首单 TTL = 120s；首单（新手小麦×12）expires_at=0 不过期。
- 过期后订单槽位移除，且**不立即补单**；补单发生在整点。
- 为留出“空槽窗口”，建号时间选在整点前 3–5 分钟。

用法：
  python3 tests/api/ttl_8082_expiry.py            # 自动等到下一个整点前 5 分钟建号
  python3 tests/api/ttl_8082_expiry.py --now      # 立即建号（窗口不足仍记录实际时间）
"""
import argparse
import json
import sys
import time
import uuid
from datetime import datetime, timedelta

import requests

BASE = "http://127.0.0.1:19082"
OUT = "tests/api/reports/ttl-8082-0.4.8.json"
RES = []


def now():
    return datetime.now()


def rec(check, expected, actual, ok, detail=None):
    RES.append({"check": check, "expected": expected, "actual": actual,
                "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{check}: {actual}", flush=True)


def call(method, path, token=None, payload=None, key=None):
    h = {"Accept": "application/json"}
    if token:
        h["Authorization"] = "Bearer " + token
    h["Idempotency-Key"] = key or ("e2e-" + uuid.uuid4().hex)
    kw = {"headers": h, "timeout": 20}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    r = requests.request(method, BASE + path, **kw)
    try:
        body = r.json()
    except ValueError:
        body = {"_raw": r.text[:200]}
    return {"status": r.status_code, "body": body}


def data(r):
    return (r["body"] or {}).get("data") or {}


def orders(tok):
    return data(call("GET", "/api/v1/orders", tok)).get("items") or []


def snap(tok, label):
    items = orders(tok)
    rows = []
    for o in items:
        created = int(o.get("created_at") or 0)
        expires = int(o.get("expires_at") or 0)
        rows.append({
            "id": o.get("id"), "status": o.get("status"), "created_at": created,
            "expires_at": expires, "ttl_s": (expires - created) / 1000 if expires else 0,
            "remaining_seconds": o.get("remaining_seconds"),
            "expiring_soon": o.get("expiring_soon"),
            "requirements": o.get("requirements"),
        })
    print(f"[{label}] {datetime.now().strftime('%H:%M:%S')} items={len(rows)} "
          + ", ".join(f"{r['status']}/{r['ttl_s']:.0f}s" for r in rows), flush=True)
    return {"at": datetime.now().isoformat(), "items": rows}


def wait_until(ts):
    left = (ts - now()).total_seconds()
    if left > 0:
        print(f"等待 {left:.0f}s 到 {ts.strftime('%H:%M:%S')}", flush=True)
        time.sleep(left)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--now", action="store_true", help="立即建号，不等到整点前 5 分钟")
    args = ap.parse_args()

    # 建号时间：下一个整点前 5 分钟（现已在窗口内则立即建号）
    cur = now()
    nxt_hour = (cur + timedelta(hours=1)).replace(minute=0, second=0, microsecond=0)
    target = nxt_hour - timedelta(minutes=5)
    if cur >= nxt_hour - timedelta(minutes=5):
        target = cur
        print("已在整点前 5 分钟窗口内，立即建号", flush=True)
    if not args.now:
        wait_until(target)
    else:
        target = cur

    device = "e2e_ttl_" + target.strftime("%m%d%H%M%S")
    login = data(call("POST", "/api/v1/auth/guest", None,
                      {"device_id": device, "nickname": "TTL"}))
    tok = login["token"]
    print(f"账号 {device} 建于 {datetime.now().strftime('%H:%M:%S')}", flush=True)

    s0 = snap(tok, "t0 建号")
    ttl_orders = [o for o in s0["items"] if o["expires_at"] > 0]
    first = [o for o in s0["items"] if o["expires_at"] == 0]
    rec("TTL-01 短 TTL 配置", "8082 非首单 TTL=120s，首单 expires_at=0",
        f"ttl={[o['ttl_s'] for o in ttl_orders]} first_zero={len(first)}",
        bool(first) and len(ttl_orders) >= 1
        and all(abs(o["ttl_s"] - 120) <= 1 for o in ttl_orders),
        {"t0": s0})

    # 30s 后复查：剩余时间递减、3 小时预警标记
    wait_until(now() + timedelta(seconds=30))
    s1 = snap(tok, "t0+30s")
    olds = {o["id"]: o for o in s0["items"]}
    rem_drop = []
    soon_all = True
    for o in s1["items"]:
        old = olds.get(o["id"])
        if old and o["expires_at"] > 0:
            rem_drop.append((old["remaining_seconds"], o["remaining_seconds"]))
            soon_all = soon_all and bool(o["expiring_soon"])
    rec("TTL-02 倒计时与预警字段", "remaining_seconds 递减；短 TTL 下 expiring_soon=true",
        f"remaining={rem_drop} expiring_soon_all={soon_all}",
        bool(rem_drop) and all(b is not None and a is not None and b < a for a, b in rem_drop)
        and soon_all, {"t1": s1})

    # 过期时刻后 10s 观察：槽位移除 + 不立即补单
    expire_at = max(int(o["expires_at"]) for o in ttl_orders) / 1000.0
    wait_until(datetime.fromtimestamp(expire_at) + timedelta(seconds=10))
    s2 = snap(tok, "过期后+10s")
    open2 = [o for o in s2["items"] if o["status"] == "open" and o["expires_at"] > 0]
    expired_ids = {o["id"] for o in ttl_orders}
    still_open = [o for o in s2["items"] if o["id"] in expired_ids and o["status"] == "open"]
    rec("TTL-03 过期后槽位移除", "原订单不再处于 open（移除或转 expired）",
        f"still_open={len(still_open)} items={[(o['id'], o['status']) for o in s2['items']]}",
        not still_open, {"t2": s2})
    rec("TTL-04 过期后不立即补单", "过期后 10s 内不生成新订单",
        f"open_ttl_orders={len(open2)}",
        len(open2) == 0, {"t2": s2})

    # 整点后 5s：应补单
    boundary = (datetime.fromtimestamp(expire_at) + timedelta(hours=1)).replace(
        minute=0, second=0, microsecond=0)
    wait_until(boundary + timedelta(seconds=5))
    s3 = snap(tok, "整点+5s")
    refilled = [o for o in s3["items"]
                if o["status"] == "open" and o["created_at"] >= int(boundary.timestamp() * 1000) - 2000]
    rec("TTL-05 整点补单", "整点后出现新订单，TTL 仍为 120s",
        f"new={len(refilled)} ttl={[o['ttl_s'] for o in refilled]}",
        len(refilled) >= 1 and all(abs(o["ttl_s"] - 120) <= 1 for o in refilled), {"t3": s3})

    call("POST", "/api/v1/auth/logout", tok)
    summary = {"base": BASE, "device_id": device, "created_at": target.isoformat(),
               "finished_at": now().isoformat(), "total": len(RES),
               "passed": sum(1 for x in RES if x["pass"]),
               "failed": sum(1 for x in RES if not x["pass"]), "results": RES}
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(summary, fh, ensure_ascii=False, indent=2)
    print(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")
    return 0 if summary["failed"] == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
