#!/usr/bin/env python3
"""PPstory 客户端联调用的本地 mock 服务端（对应服务端 docs/api.md v1，仅用于客户端自测，非正式后端）。

已实现 v1 文档内的接口：
  POST /api/v1/auth/guest
  POST /api/v1/auth/logout
  GET  /api/v1/farm
  GET  /api/v1/farms/<account_id>
  POST /api/v1/farm/plots/<index>/plant
  POST /api/v1/farm/plots/<index>/harvest
  GET  /api/v1/orders
  POST /api/v1/orders/<id>/complete
  POST /api/v1/farms/<account_id>/steal
  GET  /api/v1/catalog

v1 文档暂缺、客户端按假设接入（ASSUMED，待服务端确认后同步调整）：
  POST /api/v1/farm/plots/<index>/unlock   锁定地块附带 unlock_level / unlock_coins
"""
import hashlib
import json
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse, parse_qs

GROW_SECONDS = 2.0
PORT = int(sys.argv[1]) if len(sys.argv) > 1 else 8099
FARM_WIDTH = 4
FARM_HEIGHT = 6
PLOT_COUNT = FARM_WIDTH * FARM_HEIGHT
INITIAL_UNLOCKED = 6

TOKENS = {}


def now_ms():
    return int(time.time() * 1000)


def make_plots(unlocked_count):
    plots = []
    for index in range(PLOT_COUNT):
        unlocked = index < unlocked_count
        plot = {
            "index": index,
            "unlocked": unlocked,
            "state": "empty",
            "stolen_qty": 0,
            "remaining_yield": 0,
            "steal_count": 0,
        }
        if not unlocked:
            # ASSUMED：解锁条件字段，v1 文档暂无
            plot["unlock_level"] = 1 if index == INITIAL_UNLOCKED else 2 + (index - INITIAL_UNLOCKED - 1) // 5
            plot["unlock_coins"] = 50 if index == INITIAL_UNLOCKED else 100 + (index - INITIAL_UNLOCKED) * 20
        plots.append(plot)
    return plots


PLAYERS = {
    "acc_p1": {"id": "acc_p1", "nickname": "老白", "level": 1, "coins": 200, "exp": 0, "plot_count": PLOT_COUNT},
    "acc_p2": {"id": "acc_p2", "nickname": "小王", "level": 3, "coins": 80, "exp": 30, "plot_count": PLOT_COUNT},
}

FARMS = {
    "acc_p1": {"plots": make_plots(INITIAL_UNLOCKED), "inventory": {"wheat_seed": 10}},
    "acc_p2": {"plots": make_plots(PLOT_COUNT), "inventory": {}},
}

# 邻居两块成熟作物，便于验证偷菜
for idx in (1, 2):
    plot = FARMS["acc_p2"]["plots"][idx]
    plot.update({
        "state": "growing", "crop_id": "wheat", "crop_name": "小麦",
        "planted_at": now_ms() - 60000, "ripe_at": now_ms() - 30000,
        "yield_total": 5, "stolen_qty": 0, "remaining_yield": 5,
    })

ORDERS = [
    {"id": "ord_w1", "requirements": [{"item_id": "wheat", "name": "小麦", "qty": 2}],
     "reward_coins": 10, "reward_items": [], "status": "open", "created_at": now_ms(),
     "expires_at": now_ms() + 86400000},
    {"id": "ord_w2", "requirements": [{"item_id": "wheat", "name": "小麦", "qty": 5}],
     "reward_coins": 24, "reward_items": [], "status": "open", "created_at": now_ms(),
     "expires_at": now_ms() + 86400000},
]

STEALS = {}

CROPS = [{
    "id": "wheat", "name": "小麦", "seed_item_id": "wheat_seed", "yield_item_id": "wheat",
    "grow_seconds": GROW_SECONDS, "yield_min": 3, "yield_max": 5, "unlock_level": 1,
    "order_qty_min": 4, "order_qty_max": 8,
}]


def refresh_plot(plot):
    """按 ripe_at 推导 state（服务端不存 ripe）"""
    if plot["state"] == "empty":
        return plot
    remain = max(0, int(round((plot["ripe_at"] - now_ms()) / 1000.0)))
    plot["remain_seconds"] = remain
    plot["state"] = "ripe" if remain <= 0 else "growing"
    return plot


def own_plot_view(plot):
    refresh_plot(plot)
    view = {
        "index": plot["index"],
        "unlocked": plot["unlocked"],
        "state": plot["state"],
        "stolen_qty": plot.get("stolen_qty", 0),
        "remaining_yield": plot.get("remaining_yield", 0),
        "steal_count": plot.get("steal_count", 0),
    }
    if not plot["unlocked"]:
        view["unlock_level"] = plot.get("unlock_level", 1)
        view["unlock_coins"] = plot.get("unlock_coins", 0)
    if plot["state"] != "empty":
        view.update({
            "crop_id": plot.get("crop_id", ""),
            "crop_name": plot.get("crop_name", ""),
            "planted_at": plot.get("planted_at", 0),
            "ripe_at": plot.get("ripe_at", 0),
            "remain_seconds": plot.get("remain_seconds", 0),
            "yield_total": plot.get("yield_total", 0),
        })
    return view


def inventory_view(acc):
    return [{"item_id": k, "name": "小麦种子" if k.endswith("_seed") else "小麦", "qty": v}
            for k, v in FARMS[acc]["inventory"].items() if v > 0]


def player_view(acc):
    return dict(PLAYERS[acc])


def farm_snapshot(acc):
    return {
        "player": player_view(acc),
        "plots": [own_plot_view(p) for p in FARMS[acc]["plots"]],
        "inventory": inventory_view(acc),
        "server_time": now_ms(),
    }


def visit_snapshot(acc, viewer):
    plots = []
    for plot in FARMS[acc]["plots"]:
        refresh_plot(plot)
        plots.append({
            "index": plot["index"],
            "state": plot["state"],
            "crop_id": plot.get("crop_id", ""),
            "crop_name": plot.get("crop_name", ""),
            "ripe_at": plot.get("ripe_at", 0),
            "remain_seconds": plot.get("remain_seconds", 0),
            "stealable": plot["state"] == "ripe" and plot.get("remaining_yield", 0) > 0,
            "already_stolen": STEALS.get((viewer, acc, plot["index"]), False),
        })
    return {"player": {"id": acc, "nickname": PLAYERS[acc]["nickname"], "level": PLAYERS[acc]["level"]},
            "plots": plots, "server_time": now_ms()}


def order_view(order, acc):
    inventory = FARMS[acc]["inventory"]
    can_complete = order["status"] == "open" and all(
        inventory.get(req["item_id"], 0) >= req["qty"] for req in order["requirements"])
    view = dict(order)
    view["can_complete"] = can_complete
    return view


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        sys.stderr.write("[mock] " + fmt % args + "\n")

    def _send(self, status, payload, extra_headers=None):
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        for key, value in (extra_headers or {}).items():
            self.send_header(key, value)
        self.end_headers()
        self.wfile.write(body)

    def _ok(self, data):
        self._send(200, {"code": 0, "msg": "", "data": data, "server_time": now_ms()})

    def _fail(self, http_status, code, msg):
        self._send(http_status, {"code": code, "msg": msg, "data": {}, "server_time": now_ms()})

    def _body(self):
        length = int(self.headers.get("Content-Length", "0") or 0)
        if length <= 0:
            return {}
        try:
            return json.loads(self.rfile.read(length).decode("utf-8"))
        except json.JSONDecodeError:
            return {}

    def _account(self):
        header = self.headers.get("Authorization", "")
        if not header.startswith("Bearer "):
            return None
        return TOKENS.get(header[7:])

    def do_GET(self):
        parsed = urlparse(self.path)
        path = parsed.path
        if path == "/healthz":
            return self._ok({"status": "ok"})

        if path == "/api/v1/catalog":
            return self._ok({
                "crops": CROPS,
                "items": [{"id": "wheat_seed", "name": "小麦种子", "type": "seed"},
                          {"id": "wheat", "name": "小麦", "type": "crop"}],
                "rules": {"steal_cooldown_seconds": 5, "steal_per_visit": 1,
                          "initial_plots": INITIAL_UNLOCKED, "max_plots": PLOT_COUNT,
                          "order_ttl_seconds": 86400, "open_order_count": len(ORDERS)},
                "server": {"version": "mock-0.1.0"},
            })

        acc = self._account()
        if acc is None:
            return self._fail(401, 1002, "未登录或令牌失效")

        if path == "/api/v1/farm":
            return self._ok(farm_snapshot(acc))
        if path.startswith("/api/v1/farms/"):
            target = path.strip("/").split("/")[3]
            if target not in FARMS:
                return self._fail(404, 1004, "账号不存在")
            return self._ok(visit_snapshot(target, acc))
        if path == "/api/v1/orders":
            return self._ok({"items": [order_view(o, acc) for o in ORDERS], "total": len(ORDERS)})
        return self._fail(404, 1004, "未知接口")

    def do_POST(self):
        parsed = urlparse(self.path)
        path = parsed.path
        body = self._body()

        if path == "/api/v1/auth/guest":
            device_id = str(body.get("device_id", "")).strip()
            if device_id == "":
                return self._fail(400, 1001, "device_id 必填")
            acc = "acc_" + hashlib.sha1(device_id.encode()).hexdigest()[:8]
            created = acc not in PLAYERS
            if created:
                PLAYERS[acc] = {"id": acc, "nickname": str(body.get("nickname", "")) or "农夫" + acc[-4:],
                                "level": 1, "coins": 200, "exp": 0, "plot_count": PLOT_COUNT}
                FARMS[acc] = {"plots": make_plots(INITIAL_UNLOCKED), "inventory": {"wheat_seed": 10}}
            token = "tok_" + hashlib.sha1(("%s%d" % (acc, now_ms())).encode()).hexdigest()[:24]
            TOKENS[token] = acc
            return self._ok({"token": token, "expires_at": now_ms() + 7 * 86400000,
                             "created": created, "farm": farm_snapshot(acc)})

        acc = self._account()
        if acc is None:
            return self._fail(401, 1002, "未登录或令牌失效")

        if path == "/api/v1/auth/logout":
            for token, owner in list(TOKENS.items()):
                if owner == acc:
                    TOKENS.pop(token, None)
            return self._ok({})

        parts = path.strip("/").split("/")   # api v1 farm plots <idx> <action>

        if path.startswith("/api/v1/farm/plots/") and len(parts) == 6:
            try:
                index = int(parts[4])
            except ValueError:
                return self._fail(400, 1001, "地块下标非法")
            plot = FARMS[acc]["plots"][index] if 0 <= index < PLOT_COUNT else None
            if plot is None:
                return self._fail(404, 1004, "地块不存在")
            action = parts[5]

            if action == "plant":
                if not plot["unlocked"]:
                    return self._fail(403, 1003, "地块未解锁")
                if plot["state"] != "empty":
                    return self._fail(409, 1005, "地块已有作物")
                inventory = FARMS[acc]["inventory"]
                if inventory.get("wheat_seed", 0) <= 0:
                    return self._fail(400, 1006, "种子不足")
                inventory["wheat_seed"] -= 1
                plot.update({
                    "state": "growing", "crop_id": "wheat", "crop_name": "小麦",
                    "planted_at": now_ms(), "ripe_at": now_ms() + int(GROW_SECONDS * 1000),
                    "yield_total": 4, "stolen_qty": 0, "remaining_yield": 4, "steal_count": 0,
                })
                return self._ok({"player": player_view(acc), "farm": farm_snapshot(acc)})

            if action == "harvest":
                if not plot["unlocked"]:
                    return self._fail(403, 1003, "地块未解锁")
                refresh_plot(plot)
                if plot["state"] != "ripe":
                    return self._fail(409, 1005, "作物尚未成熟")
                qty = max(0, plot.get("remaining_yield", 0))
                if qty > 0:
                    FARMS[acc]["inventory"]["wheat"] = FARMS[acc]["inventory"].get("wheat", 0) + qty
                PLAYERS[acc]["coins"] += 12
                PLAYERS[acc]["exp"] += 4
                plot.update({"state": "empty", "crop_id": "", "crop_name": "", "ripe_at": 0,
                             "remaining_yield": 0, "stolen_qty": 0, "steal_count": 0})
                gained = [{"item_id": "wheat", "name": "小麦", "qty": qty}] if qty > 0 else []
                return self._ok({"player": player_view(acc), "farm": farm_snapshot(acc), "gained": gained})

            if action == "unlock":  # ASSUMED：v1 文档暂无
                if plot["unlocked"]:
                    return self._fail(409, 1005, "地块已解锁")
                if PLAYERS[acc]["level"] < plot.get("unlock_level", 1):
                    return self._fail(403, 1003, "等级不足")
                price = int(plot.get("unlock_coins", 0))
                if PLAYERS[acc]["coins"] < price:
                    return self._fail(400, 1006, "金币不足")
                PLAYERS[acc]["coins"] -= price
                plot["unlocked"] = True
                return self._ok({"player": player_view(acc), "farm": farm_snapshot(acc)})

            return self._fail(404, 1004, "未知地块操作")

        if path.startswith("/api/v1/orders/") and path.endswith("/complete"):
            order_id = parts[3]
            order = next((o for o in ORDERS if o["id"] == order_id), None)
            if order is None:
                return self._fail(404, 1004, "订单不存在")
            if order["status"] != "open":
                return self._fail(409, 1005, "订单已结束")
            inventory = FARMS[acc]["inventory"]
            for req in order["requirements"]:
                if inventory.get(req["item_id"], 0) < req["qty"]:
                    return self._fail(400, 1006, "物品不足")
            for req in order["requirements"]:
                inventory[req["item_id"]] -= req["qty"]
            PLAYERS[acc]["coins"] += order["reward_coins"]
            order["status"] = "completed"
            return self._ok({"player": player_view(acc), "inventory": inventory_view(acc),
                             "order": {"id": order["id"], "status": "completed",
                                       "reward_coins": order["reward_coins"]}})

        if path.startswith("/api/v1/farms/") and path.endswith("/steal"):
            target = parts[3]
            if target not in FARMS:
                return self._fail(404, 1004, "账号不存在")
            if target == acc:
                return self._fail(403, 1003, "不能偷自己的菜")
            try:
                index = int(body.get("plot_index", -1))
            except (TypeError, ValueError):
                index = -1
            if not 0 <= index < PLOT_COUNT:
                return self._fail(400, 1001, "地块下标非法")
            plot = FARMS[target]["plots"][index]
            refresh_plot(plot)
            if plot["state"] != "ripe" or plot.get("remaining_yield", 0) <= 0:
                return self._fail(409, 1005, "不可偷")
            if STEALS.get((acc, target, index)):
                return self._fail(409, 1005, "这块地已偷过")
            STEALS[(acc, target, index)] = True
            plot["stolen_qty"] = plot.get("stolen_qty", 0) + 1
            plot["remaining_yield"] = max(0, plot.get("remaining_yield", 0) - 1)
            plot["steal_count"] = plot.get("steal_count", 0) + 1
            FARMS[acc]["inventory"]["wheat"] = FARMS[acc]["inventory"].get("wheat", 0) + 1
            return self._ok({"player": player_view(acc), "inventory": inventory_view(acc),
                             "gained": [{"item_id": "wheat", "name": "小麦", "qty": 1}]})

        return self._fail(404, 1004, "未知接口")


if __name__ == "__main__":
    server = ThreadingHTTPServer(("127.0.0.1", PORT), Handler)
    print("mock server (v1) listening on http://127.0.0.1:%d" % PORT, flush=True)
    server.serve_forever()
