#!/usr/bin/env python3
"""PPstory 客户端联调用的本地 mock 服务端（仅用于客户端自测，不入库）。

实现客户端 api_client.gd 里“阶段 1 假设契约”的端点：
  POST /api/auth/login
  GET  /api/farm[?player_id=]
  POST /api/farm/plant
  POST /api/farm/harvest
  GET  /api/orders
  POST /api/orders/<id>/submit
  POST /api/farm/steal
"""
import json
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse, parse_qs

GROW_SECONDS = 2.0
PORT = int(sys.argv[1]) if len(sys.argv) > 1 else 8099

PLAYERS = {
    "p1": {"id": "p1", "name": "老白", "gold": 120},
    "p2": {"id": "p2", "name": "邻居小王", "gold": 80},
}

FARMS = {
    "p1": {"width": 3, "height": 3, "plots": {}},
    "p2": {"width": 3, "height": 3, "plots": {}},
}

# 邻居初始有成熟作物，便于验证偷菜
FARMS["p2"]["plots"][(1, 1)] = {"x": 1, "y": 1, "state": "occupied", "crop_id": "wheat",
                                "crop_name": "小麦", "stage": "mature", "planted_at": time.time() - 60}
FARMS["p2"]["plots"][(2, 0)] = {"x": 2, "y": 0, "state": "occupied", "crop_id": "wheat",
                                "crop_name": "小麦", "stage": "mature", "planted_at": time.time() - 60}

ORDERS = [
    {"id": "o1", "crop_id": "wheat", "crop_name": "小麦", "amount": 5, "reward_gold": 60, "status": "open"},
    {"id": "o2", "crop_id": "corn", "crop_name": "玉米", "amount": 3, "reward_gold": 40, "status": "open"},
]

TOKENS = {}


def plot_stage(plot):
    if plot["state"] == "empty":
        return plot
    elapsed = time.time() - plot["planted_at"]
    if elapsed >= GROW_SECONDS:
        plot["stage"] = "mature"
        plot["remaining_seconds"] = 0
    else:
        plot["stage"] = "growing"
        plot["remaining_seconds"] = int(GROW_SECONDS - elapsed + 0.999)
    return plot


def farm_payload(player_id):
    farm = FARMS[player_id]
    plots = []
    for (x, y), plot in sorted(farm["plots"].items()):
        item = dict(plot)
        item.update({"x": x, "y": y})
        plots.append(plot_stage(item) if plot["state"] != "empty" else item)
    return {
        "player": PLAYERS[player_id],
        "width": farm["width"],
        "height": farm["height"],
        "plots": plots,
    }


def now_ms():
    return int(time.time() * 1000)


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        sys.stderr.write("[mock] " + fmt % args + "\n")

    def _send(self, status, payload):
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def _ok(self, data):
        self._send(200, {"code": 0, "message": "ok", "data": data})

    def _fail(self, status, code, message):
        self._send(status, {"code": code, "message": message, "data": {}})

    def _body(self):
        length = int(self.headers.get("Content-Length", "0") or 0)
        if length <= 0:
            return {}
        try:
            return json.loads(self.rfile.read(length).decode("utf-8"))
        except json.JSONDecodeError:
            return {}

    def _auth(self):
        header = self.headers.get("Authorization", "")
        if not header.startswith("Bearer "):
            return None
        return TOKENS.get(header[7:])

    def do_GET(self):
        parsed = urlparse(self.path)
        player_id = self._auth()
        if player_id is None:
            return self._fail(401, 401, "未登录或 token 失效")

        if parsed.path == "/api/farm":
            target = (parse_qs(parsed.query).get("player_id") or [player_id])[0]
            if target not in FARMS:
                return self._fail(404, 404, "玩家不存在")
            return self._ok(farm_payload(target))
        if parsed.path == "/api/orders":
            return self._ok({"orders": ORDERS})
        return self._fail(404, 404, "未知接口")

    def do_POST(self):
        parsed = urlparse(self.path)
        body = self._body()
        if parsed.path == "/api/auth/login":
            username = str(body.get("username", "")).strip()
            if not username:
                return self._fail(400, 400, "账号不能为空")
            player_id = "p1" if username == "farmer" else username
            PLAYERS.setdefault(player_id, {"id": player_id, "name": username, "gold": 0})
            FARMS.setdefault(player_id, {"width": 3, "height": 3, "plots": {}})
            token = "tok-" + str(now_ms())
            TOKENS[token] = player_id
            return self._ok({"token": token, "player": PLAYERS[player_id]})

        player_id = self._auth()
        if player_id is None:
            return self._fail(401, 401, "未登录或 token 失效")

        if parsed.path == "/api/farm/plant":
            x, y = int(body.get("x", 0)), int(body.get("y", 0))
            crop_id = str(body.get("crop_id", "wheat"))
            plots = FARMS[player_id]["plots"]
            if (x, y) in plots and plots[(x, y)]["state"] != "empty":
                return self._fail(409, 409, "该地块已有作物")
            plots[(x, y)] = {"x": x, "y": y, "state": "occupied", "crop_id": crop_id,
                             "crop_name": "小麦" if crop_id == "wheat" else crop_id,
                             "stage": "growing", "planted_at": time.time()}
            return self._ok({"farm": farm_payload(player_id)})

        if parsed.path == "/api/farm/harvest":
            x, y = int(body.get("x", 0)), int(body.get("y", 0))
            plots = FARMS[player_id]["plots"]
            plot = plots.get((x, y))
            if plot is None or plot["state"] == "empty":
                return self._fail(409, 409, "该地块没有作物")
            plot_stage(plot)
            if plot["stage"] != "mature":
                return self._fail(409, 409, "作物尚未成熟")
            plots.pop((x, y))
            PLAYERS[player_id]["gold"] += 12
            return self._ok({"farm": farm_payload(player_id), "reward": {"gold": 12, "exp": 5}})

        if parsed.path == "/api/farm/steal":
            target = str(body.get("player_id", ""))
            x, y = int(body.get("x", 0)), int(body.get("y", 0))
            if target not in FARMS or target == player_id:
                return self._fail(404, 404, "邻居不存在")
            plot = FARMS[target]["plots"].get((x, y))
            if plot is None or plot["state"] == "empty":
                return self._fail(409, 409, "该地块没有作物")
            plot_stage(plot)
            if plot["stage"] != "mature":
                return self._fail(409, 409, "作物尚未成熟")
            if plot.get("stolen"):
                return self._fail(409, 409, "已被偷过")
            plot["stolen"] = True
            PLAYERS[player_id]["gold"] += 5
            return self._ok({"farm": farm_payload(target), "reward": {"gold": 5}})

        if parsed.path.startswith("/api/orders/") and parsed.path.endswith("/submit"):
            order_id = parsed.path.split("/")[3]
            for order in ORDERS:
                if order["id"] == order_id:
                    if order["status"] != "open":
                        return self._fail(409, 409, "订单不可提交")
                    order["status"] = "done"
                    PLAYERS[player_id]["gold"] += int(order["reward_gold"])
                    return self._ok({"order": order, "reward": {"gold": order["reward_gold"]}})
            return self._fail(404, 404, "订单不存在")

        return self._fail(404, 404, "未知接口")


if __name__ == "__main__":
    server = ThreadingHTTPServer(("127.0.0.1", PORT), Handler)
    print("mock server listening on http://127.0.0.1:%d" % PORT, flush=True)
    server.serve_forever()
