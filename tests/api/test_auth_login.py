"""登录与鉴权。对应用例 TC-AUTH-*。"""
import uuid

import pytest

from support import ApiClient, assert_err, assert_ok, fetch_profile


@pytest.mark.p0
def test_login_new_device_auto_register():
    """TC-AUTH-001 新设备首次登录自动注册，返回 uid/token/初始资产。"""
    client = ApiClient()
    data = client.login(nickname="新玩家")
    assert data["is_new"] is True
    assert data["uid"].startswith("u_")
    assert len(data["token"]) > 20
    assert data["level"] == 1

    profile = fetch_profile(client)
    assert profile["uid"] == data["uid"]
    assert profile["level"] == 1
    assert profile["exp"] == 0
    client.close()


@pytest.mark.p0
def test_login_same_device_returns_same_uid():
    """TC-AUTH-002 同一 device_id 重复登录返回同一账号，不重复建档。"""
    device = f"dev-fixed-{uuid.uuid4().hex[:8]}"
    first = ApiClient()
    d1 = first.login(device_id=device)
    first.close()

    second = ApiClient()
    d2 = second.login(device_id=device)
    second.close()

    assert d1["uid"] == d2["uid"]
    assert d1["is_new"] is True
    assert d2["is_new"] is False


@pytest.mark.p1
def test_login_missing_device_id():
    """TC-AUTH-003 缺少 device_id → 1002，HTTP 400。"""
    client = ApiClient()
    status, body = client.post("/auth/login", {"nickname": "无设备号"})
    assert status == 400
    assert body["code"] == 1002
    client.close()


@pytest.mark.p2
def test_login_device_id_too_long():
    """TC-AUTH-004 device_id 超长 → 1002。"""
    client = ApiClient()
    status, body = client.post("/auth/login", {"device_id": "x" * 129})
    assert status == 400
    assert body["code"] == 1002
    client.close()


@pytest.mark.p0
def test_request_without_token_rejected():
    """TC-AUTH-005 未携带 token 访问受保护接口 → 1001，HTTP 401。"""
    client = ApiClient()
    status, body = client.get("/profile")
    assert status == 401
    assert body["code"] == 1001
    client.close()


@pytest.mark.p0
def test_invalid_token_rejected():
    """TC-AUTH-006 伪造 token → 1001。"""
    client = ApiClient(token="u_fake.123.deadbeef")
    status, body = client.get("/profile")
    assert status == 401
    assert body["code"] == 1001
    client.close()


@pytest.mark.p0
def test_profile_returns_server_time():
    """TC-AUTH-007 个人信息返回服务端时间戳，供客户端校时。"""
    client = ApiClient()
    client.login()
    profile = fetch_profile(client)
    assert isinstance(profile.get("server_time"), int)
    assert abs(profile["server_time"] - __import__("time").time()) < 120
    client.close()


@pytest.mark.p2
def test_login_body_not_object():
    """TC-AUTH-008 请求体不是 JSON 对象 → 1002。"""
    client = ApiClient()
    status, body = client.post("/auth/login", ["not", "an", "object"])
    assert status == 400
    assert body["code"] == 1002
    client.close()
