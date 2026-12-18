"""API 测试客户端与通用断言辅助。"""
import json
import os
import time
import uuid

import pytest
import requests

API_BASE = os.environ.get("API_BASE", "http://127.0.0.1:18099/api/v1")
MODE = os.environ.get("API_TEST_MODE", "stub").lower()


def rid():
    return uuid.uuid4().hex


class ApiClient:
    def __init__(self, base=None, token=None):
        self.base = (base or API_BASE).rstrip("/")
        self.token = token
        self.session = requests.Session()
        self.uid = None
        self.device_id = None

    # ---- 基础请求 ----
    def request(self, method, path, json_body=None, headers=None, timeout=10):
        h = {"Accept": "application/json"}
        if self.token:
            h["Authorization"] = f"Bearer {self.token}"
        if headers:
            h.update(headers)
        resp = self.session.request(
            method, self.base + path, json=json_body, headers=h, timeout=timeout)
        try:
            body = resp.json()
        except ValueError:
            body = None
        return resp.status_code, body

    def get(self, path, **kw):
        return self.request("GET", path, **kw)

    def post(self, path, json_body=None, **kw):
        return self.request("POST", path, json_body=json_body, **kw)

    # ---- 业务快捷方法 ----
    def login(self, device_id=None, nickname="测试农场主"):
        device_id = device_id or f"dev-{uuid.uuid4().hex}"
        status, body = self.post(
            "/auth/login", {"device_id": device_id, "nickname": nickname})
        assert status == 200 and body and body["code"] == 0, \
            f"登录失败 status={status} body={body}"
        self.token = body["data"]["token"]
        self.uid = body["data"]["uid"]
        self.device_id = device_id
        return body["data"]

    def clone(self):
        """并发场景使用独立 Session，共享 token。"""
        return ApiClient(base=self.base, token=self.token)

    def close(self):
        self.session.close()


def code_of(body):
    assert isinstance(body, dict), f"响应不是 JSON 对象: {body!r}"
    return body.get("code")


def assert_ok(result, msg=""):
    status, body = result
    assert status == 200, f"{msg} 期望 HTTP 200，实际 {status}，body={body}"
    assert body and body["code"] == 0, f"{msg} 期望 code=0，实际 body={body}"
    return body["data"]


def assert_err(result, expected_code, msg=""):
    status, body = result
    assert body is not None, f"{msg} 响应不是 JSON"
    assert body["code"] == expected_code, \
        f"{msg} 期望错误码 {expected_code}，实际 {body['code']} body={body}"
    assert body.get("msg"), f"{msg} 错误响应缺少 msg"
    return body


def fetch_crops(api):
    return {c["crop_id"]: c for c in assert_ok(api.get("/config/crops"), "拉取作物配置")["crops"]}


def fetch_limits(api):
    return assert_ok(api.get("/config/limits"), "拉取限流配置")


def fetch_profile(api):
    return assert_ok(api.get("/profile"), "拉取个人信息")


def fetch_plots(api):
    return {p["plot_id"]: p for p in assert_ok(api.get("/plots"), "拉取地块")["plots"]}


def fetch_inventory(api):
    items = assert_ok(api.get("/warehouse"), "拉取仓库")["items"]
    return {i["crop_id"]: i["qty"] for i in items}


def fetch_orders(api):
    return assert_ok(api.get("/orders"), "拉取订单")["orders"]


def advance_time(api, seconds):
    """stub 模式通过测试钩子推进服务器时钟；真实服务端只能等待。"""
    if MODE == "stub":
        assert_ok(api.post("/__test__/advance", {"seconds": seconds}), "推进服务器时间")
        return
    if seconds > 90:
        pytest.skip(f"真实服务端模式下需要等待 {seconds}s，超过 90s 上限，跳过")
    time.sleep(seconds)


def grow_seconds(crops, crop_id):
    return crops[crop_id]["grow_seconds"]


def plant(api, plot_id, crop_id, request_id=None, extra=None):
    payload = {"crop_id": crop_id, "request_id": request_id or rid()}
    if extra:
        payload.update(extra)
    return api.post(f"/plots/{plot_id}/plant", payload)


def unlock(api, plot_id, request_id=None):
    return api.post(f"/plots/{plot_id}/unlock", {"request_id": request_id or rid()})


def harvest(api, plot_id, request_id=None):
    return api.post(f"/plots/{plot_id}/harvest", {"request_id": request_id or rid()})


def plant_and_mature(api, plot_id, crop_id=1, crops=None):
    """播种并推进到成熟，返回作物配置。"""
    crops = crops or fetch_crops(api)
    assert_ok(plant(api, plot_id, crop_id), f"播种 plot={plot_id} crop={crop_id}")
    advance_time(api, crops[crop_id]["grow_seconds"] + 1)
    return crops[crop_id]


def sell(api, crop_id, qty, request_id=None):
    return api.post("/warehouse/sell", {
        "crop_id": crop_id, "qty": qty, "request_id": request_id or rid()})


def deliver(api, order_id, request_id=None):
    return api.post(f"/orders/{order_id}/deliver", {"request_id": request_id or rid()})


def steal(api, target_uid, plot_id, request_id=None):
    return api.post(f"/friends/{target_uid}/plots/{plot_id}/steal",
                    {"request_id": request_id or rid()})


def claim(api, task_id, request_id=None):
    return api.post(f"/tasks/{task_id}/claim", {"request_id": request_id or rid()})


def parallel(calls):
    """并发执行一组无参函数，返回结果列表（保持顺序）。"""
    from concurrent.futures import ThreadPoolExecutor
    with ThreadPoolExecutor(max_workers=len(calls)) as pool:
        futures = [pool.submit(fn) for fn in calls]
        return [f.result(timeout=30) for f in futures]


def json_dumps(obj):
    return json.dumps(obj, ensure_ascii=False)
