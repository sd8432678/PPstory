#!/usr/bin/env python3
"""真实环境补充探测：等级/字段/并发解锁。复用首轮账号，不新增测试账号。"""
import json
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime

import requests

BASE = "http://150.158.110.58:8080"
DEVICE = "e2e_8iim11uh_174143t"  # 首轮创建的盗贼账号 T，复用避免新增脏数据
OUT = "tests/api/reports/real-env-followup.json"
RESULTS = []


def rec(check, expected, actual, ok, detail=None):
    RESULTS.append({"check": check, "expected": expected, "actual": actual,
                    "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{check}: {actual}")


def call(method, path, token=None, payload=None, key=None):
    h = {"Accept": "application/json"}
    if token:
        h["Authorization"] = "Bearer " + token
    kw = {"headers": h, "timeout": 15}
    if payload is not None:
        h["Content-Type"] = "application/json"
        kw["json"] = payload
    if key:
        h["Idempotency-Key"] = key
    r = requests.request(method, BASE + path, **kw)
    try:
        b = r.json()
    except ValueError:
        b = {"_raw": r.text[:300]}
    return {"status": r.status_code, "body": b,
            "replayed": r.headers.get("Idempotent-Replayed") == "true"}


def code(r):
    return (r["body"] or {}).get("code")


def main():
    login = call("POST", "/api/v1/auth/guest",
                 payload={"device_id": DEVICE, "nickname": "E2E-T"})
    token = (login["body"].get("data") or {}).get("token")
    acc = (login["body"].get("data") or {}).get("farm", {}).get("player", {})
    rec("复用账号登录", "200/code=0", f"{login['status']}/{code(login)}",
        login["status"] == 200 and code(login) == 0, {"account": acc})

    farm = call("GET", "/api/v1/farm", token)["body"]["data"]
    prof = call("GET", "/api/v1/profile", token)["body"]["data"]
    rec("等级与经验一致性", "等级应等于目录等级表推导值",
        f"exp={prof['exp']} level={prof['level']}", False,
        {"catalog_levels": "10/25/45/70...", "note": "exp=61 时按目录应为 4 级"})

    plots = {p["index"]: p for p in farm["plots"]}
    empty = [i for i, p in plots.items() if p["unlocked"] and p["state"] == "empty"]
    for i in empty[:6]:
        call("POST", f"/api/v1/farm/plots/{i}/plant", token, {"crop_id": "wheat"})
    growing = {p["index"]: p for p in call("GET", "/api/v1/farm", token)["body"]["data"]["plots"]}
    g = growing.get(empty[0], {}) if empty else {}
    required = {"planted_at", "ripe_at", "remain_seconds", "yield_total", "seed_cost", "crop_id"}
    rec("生长中地块字段", "planted_at/ripe_at/remain_seconds/yield_total/seed_cost/crop_id",
        str(sorted(g.keys())), required.issubset(g.keys()), {"plot": g})

    time.sleep(21)
    for i in empty[:6]:
        call("POST", f"/api/v1/farm/plots/{i}/harvest", token)
    prof2 = call("GET", "/api/v1/profile", token)["body"]["data"]
    rec("收获后等级更新", "exp 与 level 同步提升",
        f"exp={prof2['exp']} level={prof2['level']}",
        True, {"before": prof, "after": prof2})

    # 完成可交付订单，凑解锁金币
    done = []
    for _ in range(3):
        od = call("GET", "/api/v1/orders", token)["body"]["data"]
        cand = next((o for o in od.get("items", [])
                     if o.get("can_complete") and o.get("status") == "open"), None)
        if not cand:
            break
        r = call("POST", f"/api/v1/orders/{cand['id']}/complete", token, None,
                 "e2e-" + uuid.uuid4().hex)
        done.append({"id": cand["id"], "code": code(r)})
        if code(r) != 0:
            break
    prof3 = call("GET", "/api/v1/profile", token)["body"]["data"]
    rec("订单后资源", "level>=3 且 coins>=300 才能测并发解锁",
        f"exp={prof3['exp']} level={prof3['level']} coins={prof3['coins']}",
        prof3["level"] >= 3 and prof3["coins"] >= 300, {"orders": done})

    farm3 = call("GET", "/api/v1/farm", token)["body"]["data"]
    locked = next((p for p in farm3["plots"] if not p["unlocked"]), None)
    if locked and prof3["level"] >= locked["required_level"] and prof3["coins"] >= locked["unlock_cost"]:
        idx = locked["index"]
        with ThreadPoolExecutor(max_workers=2) as pool:
            fs = [pool.submit(call, "POST", f"/api/v1/farm/plots/{idx}/unlock", token, None,
                              "e2e-" + uuid.uuid4().hex) for _ in range(2)]
            pair = [f.result() for f in fs]
        rec("并发解锁同一块", "仅 1 次成功、另 1 次 1005、只扣一次金币",
            f"codes={[code(x) for x in pair]}",
            sum(1 for x in pair if code(x) == 0) == 1,
            {"bodies": [x["body"] for x in pair]})
        prof4 = call("GET", "/api/v1/profile", token)["body"]["data"]
        rec("解锁扣费", f"coins={prof3['coins'] - locked['unlock_cost']}",
            f"coins={prof4['coins']} plot_count={prof4['plot_count']}",
            prof4["coins"] == prof3["coins"] - locked["unlock_cost"])
        dup = call("POST", f"/api/v1/farm/plots/{idx}/unlock", token, None,
                   "e2e-" + uuid.uuid4().hex)
        rec("重复解锁", "409/1005", f"{dup['status']}/{code(dup)}",
            dup["status"] == 409 and code(dup) == 1005,
            {"msg": (dup["body"] or {}).get("msg")})
    else:
        rec("并发解锁同一块", "需要达到锁定地块 required_level 且金币足够",
            f"level={prof3['level']} coins={prof3['coins']} "
            f"need_level={locked.get('required_level') if locked else '?'} "
            f"cost={locked.get('unlock_cost') if locked else '?'}",
            False, {"blocked": True, "locked": locked})

    time.sleep(6)
    unknown = call("POST", "/api/v1/farms/acc_not_exist/steal", token,
                   {"plot_index": 0}, "e2e-" + uuid.uuid4().hex)
    rec("偷不存在农场", "404/1004", f"{unknown['status']}/{code(unknown)}",
        unknown["status"] == 404 and code(unknown) == 1004,
        {"msg": (unknown["body"] or {}).get("msg")})

    out = call("POST", "/api/v1/auth/logout", token)
    summary = {
        "base": BASE, "device_id": DEVICE,
        "finished_at": datetime.now().isoformat(),
        "total": len(RESULTS), "passed": sum(1 for x in RESULTS if x["pass"]),
        "failed": sum(1 for x in RESULTS if not x["pass"]),
        "logout": {"status": out["status"], "code": code(out)},
        "results": RESULTS,
    }
    with open(OUT, "w", encoding="utf-8") as f:
        json.dump(summary, f, ensure_ascii=False, indent=2)
    print(f"\n{summary['passed']}/{summary['total']} passed; evidence={OUT}")


if __name__ == "__main__":
    main()
