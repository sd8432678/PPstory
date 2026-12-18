"""重复提交、幂等与并发。对应用例 TC-IDEM-*。"""
import pytest

from support import (
    assert_err, assert_ok, fetch_inventory, fetch_plots, fetch_profile, harvest,
    parallel, plant, rid,
)


@pytest.mark.p0
def test_concurrent_same_request_id_lands_once(api, crops):
    """TC-IDEM-001 10 并发的相同 request_id：全部返回成功，但只落账一次。"""
    before = fetch_profile(api)["coins"]
    request_id = rid()
    clients = [api.clone() for _ in range(10)]
    results = parallel([
        (lambda c=c: plant(c, 1, 1, request_id=request_id)) for c in clients
    ])
    for status, body in results:
        assert status == 200 and body["code"] == 0, f"相同 request_id 应全部成功: {status} {body}"

    planted = {body["data"]["plot"]["planted_at"] for _, body in results}
    assert len(planted) == 1, "重放必须返回首次结果"
    assert sum(1 for _, b in results if b["data"].get("replayed")) == 9
    assert fetch_profile(api)["coins"] == before - crops[1]["seed_cost"]
    assert fetch_plots(api)[1]["state"] in ("growing", "mature")


@pytest.mark.p2
def test_request_id_too_long_rejected(api):
    """TC-IDEM-002 request_id 超长 → 1002。"""
    assert_err(plant(api, 2, 1, request_id="x" * 65), 1002, "request_id 超长")


@pytest.mark.p1
@pytest.mark.parametrize("action", ["plant", "harvest", "deliver", "steal"])
def test_post_without_request_id_rejected(api, other, action):
    """TC-IDEM-003 写接口缺少 request_id 一律 1002，避免不可重试的扣账。"""
    if action == "plant":
        result = api.post("/plots/1/plant", {"crop_id": 1})
    elif action == "harvest":
        result = api.post("/plots/1/harvest", {})
    elif action == "deliver":
        result = api.post("/orders/1/deliver", {})
    else:
        result = api.post(f"/friends/{other.uid}/plots/1/steal", {})
    assert_err(result, 1002, f"{action} 缺少 request_id")


@pytest.mark.p1
def test_malformed_json_rejected(api):
    """TC-IDEM-004 非法 JSON 请求体 → 1002 / HTTP 400。"""
    resp = api.session.post(
        api.base + "/plots/1/plant", data=b"{not-json",
        headers={"Authorization": f"Bearer {api.token}", "Content-Type": "application/json"})
    assert resp.status_code == 400
    assert resp.json()["code"] == 1002


@pytest.mark.p2
def test_unknown_route_returns_envelope(api):
    """TC-IDEM-005 未知路由 → 1004 / HTTP 404，仍返回统一响应体。"""
    status, body = api.get("/no-such-endpoint")
    assert status == 404
    assert body["code"] == 1004
    assert body["msg"]


@pytest.mark.p1
def test_different_request_ids_are_independent(api, crops):
    """TC-IDEM-006 不同 request_id 视为独立请求：正常产生两次业务结果。"""
    assert_ok(plant(api, 3, 1), "第一块地")
    assert_ok(plant(api, 4, 1), "第二块地")
    plots = fetch_plots(api)
    assert plots[3]["state"] in ("growing", "mature")
    assert plots[4]["state"] in ("growing", "mature")


@pytest.mark.p0
def test_duplicate_harvest_after_replay_keeps_inventory(api, crops):
    """TC-IDEM-007 收获重放后再用新 request_id 收获 → 2003，仓库不增加。"""
    from support import plant_and_mature
    plant_and_mature(api, 5, 1, crops)
    first_rid = rid()
    assert_ok(harvest(api, 5, request_id=first_rid), "首次收获")
    assert_ok(harvest(api, 5, request_id=first_rid), "重放收获")
    assert_err(harvest(api, 5), 2003, "新 request_id 二次收获")
    assert fetch_inventory(api).get(1) == crops[1]["yield"]
