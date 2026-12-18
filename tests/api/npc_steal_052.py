#!/usr/bin/env python3
"""0.5.2 NPC 农场偷菜验收。

口径（服务端 docs/api.md 4.6/4.7 + 本轮需求）：
- 新号 /players 至少能看到 3 个 NPC（老张的农场 / 小满的果园 / 阿福的菜地），npc=true；
- 真实玩家永远排在 NPC 前，NPC 只在不足 20 时补位；
- NPC 走同一偷菜结算，同样有 5s 冷却（1007）与每日被偷上限（默认 3 次/农场/天，
  超限 1005「这个农场今天已经被偷满了，明天再来」）；
- 同一小偷同一地块同一茬只能成功一次，重复 1005「这块地你已经偷过了」。
"""
import json
import sys
import time
import uuid
from datetime import datetime

import requests

BASE = "http://127.0.0.1:19080"   # -> 8080
STAMP = datetime.now().strftime("%m%d%H%M%S")
OUT = "tests/api/reports/npc-steal-0.5.2.json"
RES = []
NPC_NAMES = {"老张的农场", "小满的果园", "阿福的菜地"}


def rec(check, expected, actual, ok, detail=None):
    RES.append({"check": check, "expected": expected, "actual": actual,
                "pass": bool(ok), "detail": detail or {}})
    print(("PASS " if ok else "FAIL ") + f"{check}: {actual}", flush=True)


def call(method, path, token=None, payload=None):
    h = {"Accept": "application/json", "Idempotency-Key": "e2e-" + uuid.uuid4().hex}
    if token:
        h["Authorization"] = "Bearer " + token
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


def code(r):
    return (r["body"] or {}).get("code")


def msg(r):
    return (r["body"] or {}).get("msg", "")


def main():
    dev = "e2e_npc_" + STAMP
    login = data(call("POST", "/api/v1/auth/guest", None,
                      {"device_id": dev, "nickname": "NPC验收"}))
    tok = login["token"]
    me = login["farm"]["player"]["id"]

    players = data(call("GET", "/api/v1/players?limit=20", tok)).get("items") or []
    npcs = [p for p in players if p.get("npc")]
    names = {p["nickname"] for p in npcs}
    real = [p for p in players if not p.get("npc")]
    rec("NPC-01 新号可见 3 个 NPC", "3 个 NPC，npc=true，名称齐全",
        f"total={len(players)} real={len(real)} npc={len(npcs)} names={sorted(names)}",
        len(npcs) == 3 and names == NPC_NAMES, {"players": players})
    real_idx = [i for i, p in enumerate(players) if not p.get("npc")]
    npc_idx = [i for i, p in enumerate(players) if p.get("npc")]
    rec("NPC-02 真实玩家排在 NPC 前", "所有真实玩家索引都小于最靠前的 NPC 索引",
        f"real={real_idx[:5]} npc={npc_idx[:5]}",
        (not real_idx) or (not npc_idx) or max(real_idx) < min(npc_idx))

    farms = {}
    for p in npcs:
        f = data(call("GET", f"/api/v1/farms/{p['id']}", tok))
        farms[p["id"]] = {"name": p["nickname"], "plots": f.get("plots") or []}

    def ripe_idx(aid):
        return [p["index"] for p in farms[aid]["plots"]
                if p.get("state") == "ripe" and p.get("stealable", True)]

    def pick(name):
        for aid, info in farms.items():
            if info["name"] == name:
                return aid
        return None

    # 1) 成功偷一次（优先额度最可能未满的老张）
    order = [pick("老张的农场"), pick("阿福的菜地"), pick("小满的果园")]
    order = [x for x in order if x]
    stolen_ok = None
    attempts = []
    for aid in order:
        idxs = ripe_idx(aid)
        if not idxs:
            continue
        r = call("POST", f"/api/v1/farms/{aid}/steal", tok, {"plot_index": idxs[0]})
        attempts.append({"npc": farms[aid]["name"], "plot": idxs[0], "code": code(r), "msg": msg(r)})
        if code(r) == 0:
            stolen_ok = (aid, idxs[0], r)
            break
        time.sleep(6)
    rec("NPC-03 NPC 农场可偷且成功一次", "code=0，背包获得作物",
        json.dumps(attempts, ensure_ascii=False)[:300],
        stolen_ok is not None, {"attempts": attempts})
    if stolen_ok is None:
        finish(dev, me, tok, players)
        return 1

    aid, plot, r = stolen_ok
    gained = data(r).get("gained") or []
    rec("NPC-04 偷菜结算与真实玩家同源", "gained 非空，背包数量增加",
        f"gained={gained} inv={data(r).get('inventory')}",
        bool(gained), {"result": r["body"]})

    # 2) 冷却：成功后立刻换一块偷 → 1007
    idxs = [i for i in ripe_idx(aid) if i != plot]
    if idxs:
        r2 = call("POST", f"/api/v1/farms/{aid}/steal", tok, {"plot_index": idxs[0]})
        rec("NPC-05 5 秒冷却 1007", "冷却内 code=1007",
            f"code={code(r2)} msg={msg(r2)}", code(r2) == 1007, {"result": r2["body"]})
    else:
        rec("NPC-05 5 秒冷却 1007", "冷却内 code=1007", "同农场无第二块可偷", False)

    # 3) 重复偷同一块（换一个未满额度的 NPC，避免被“农场偷满”抢先拦截）
    dup = None
    for aid2 in order:
        if aid2 == aid:
            continue
        idxs2 = ripe_idx(aid2)
        for i in idxs2[:2]:
            time.sleep(6)
            first = call("POST", f"/api/v1/farms/{aid2}/steal", tok, {"plot_index": i})
            if code(first) != 0:
                continue
            time.sleep(6)
            again = call("POST", f"/api/v1/farms/{aid2}/steal", tok, {"plot_index": i})
            dup = {"npc": farms[aid2]["name"], "plot": i,
                   "first": code(first), "again": code(again), "msg": msg(again)}
            break
        if dup:
            break
    rec("NPC-06 同块重复偷 1005", "code=1005「这块地你已经偷过了」",
        json.dumps(dup, ensure_ascii=False) if dup else "无可用地块",
        bool(dup) and dup["again"] == 1005 and "偷过" in dup["msg"], {"dup": dup})

    # 4) 每日上限：把同一 NPC 偷到满（默认 3 次/天/农场），下一次应为 1005「偷满了」
    cap_hit = None
    seq = []
    for aid2 in order:
        for i in ripe_idx(aid2):
            if aid2 == aid and i == plot:
                continue
            time.sleep(6)
            rr = call("POST", f"/api/v1/farms/{aid2}/steal", tok, {"plot_index": i})
            seq.append({"npc": farms[aid2]["name"], "plot": i, "code": code(rr), "msg": msg(rr)})
            if code(rr) == 1005 and "偷满" in msg(rr):
                cap_hit = {"npc": farms[aid2]["name"], "plot": i, "msg": msg(rr)}
                break
            if len(seq) >= 6:
                break
        if cap_hit:
            break
    rec("NPC-07 偷满后返回 1005", "出现 1005「这个农场今天已经被偷满了」",
        json.dumps(seq, ensure_ascii=False)[:400],
        cap_hit is not None,
        {"sequence": seq, "cap_hit": cap_hit,
         "note": "若未出现，说明该 NPC 当天额度已被前序用例消耗或未达上限"})

    finish(dev, me, tok, players)
    return 0 if all(x["pass"] for x in RES) else 1


def finish(dev, me, tok, players):
    call("POST", "/api/v1/auth/logout", tok)
    summary = {"base": BASE, "device_id": dev, "account_id": me,
               "finished_at": datetime.now().isoformat(),
               "npc_players": [p for p in players if p.get("npc")],
               "total": len(RES), "passed": sum(1 for x in RES if x["pass"]),
               "failed": sum(1 for x in RES if not x["pass"]), "results": RES}
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(summary, fh, ensure_ascii=False, indent=2)
    print(f"{summary['passed']}/{summary['total']} passed; evidence={OUT}")


if __name__ == "__main__":
    sys.exit(main())
