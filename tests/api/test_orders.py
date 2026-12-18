"""订单板与交付。对应用例 TC-ORDER-*。"""
import pytest

from support import (
    assert_err, assert_ok, deliver, fetch_inventory, fetch_orders, fetch_profile,
    harvest, parallel, plant_and_mature, rid,
)


def _prepare_wheat(api, crops, plot_id=1):
    plant_and_mature(api, plot_id, 1, crops)
    assert_ok(harvest(api, plot_id), "备货收获")


@pytest.mark.p0
def test_order_list_contains_requirement_and_reward(api):
    """TC-ORDER-001 订单列表返回需求作物、数量与奖励。"""
    orders = fetch_orders(api)
    assert orders, "初始应有可接订单"
    order = orders[0]
    assert order["crop_id"] and order["qty"] > 0
    assert order["reward_coins"] > 0 and order["reward_exp"] > 0
    assert order["status"] == "open"


@pytest.mark.p0
def test_deliver_success(api, crops):
    """TC-ORDER-002 交付成功：扣库存、发金币与经验、订单置为 delivered。"""
    _prepare_wheat(api, crops)
    order = fetch_orders(api)[0]
    before = fetch_profile(api)
    data = assert_ok(deliver(api, order["order_id"]), "交付订单")

    assert data["status"] == "delivered"
    assert data["reward_coins"] == order["reward_coins"]
    assert data["reward_exp"] == order["reward_exp"]
    assert fetch_profile(api)["coins"] == before["coins"] + order["reward_coins"]
    assert fetch_profile(api)["exp"] == before["exp"] + order["reward_exp"]
    assert fetch_inventory(api).get(order["crop_id"], 0) == 0
    assert fetch_orders(api)[0]["status"] == "delivered"


@pytest.mark.p0
def test_deliver_twice_rejected(api, crops):
    """TC-ORDER-003 重复交付 → 2007，奖励不重复发放。"""
    _prepare_wheat(api, crops)
    order = fetch_orders(api)[0]
    assert_ok(deliver(api, order["order_id"]), "首次交付")
    coins = fetch_profile(api)["coins"]
    assert_err(deliver(api, order["order_id"]), 2007, "重复交付")
    assert fetch_profile(api)["coins"] == coins
    assert fetch_orders(api)[0]["status"] == "delivered"


@pytest.mark.p0
def test_deliver_without_items_rejected(api):
    """TC-ORDER-004 库存不足交付 → 2008，订单保持 open，不扣库存不发奖。"""
    order = fetch_orders(api)[0]
    before = fetch_profile(api)
    assert_err(deliver(api, order["order_id"]), 2008, "库存不足交付")
    assert fetch_orders(api)[0]["status"] == "open"
    assert fetch_profile(api)["coins"] == before["coins"]
    assert fetch_inventory(api).get(order["crop_id"], 0) == 0


@pytest.mark.p1
def test_deliver_unknown_order(api):
    """TC-ORDER-005 交付不存在的订单 → 2006。"""
    assert_err(deliver(api, 9999), 2006, "未知订单")


@pytest.mark.p0
def test_deliver_replay_same_request_id(api, crops):
    """TC-ORDER-006 同一 request_id 重放交付：奖励只发一次。"""
    _prepare_wheat(api, crops)
    order = fetch_orders(api)[0]
    request_id = rid()
    first = assert_ok(deliver(api, order["order_id"], request_id=request_id), "首次交付")
    coins = fetch_profile(api)["coins"]
    second = assert_ok(deliver(api, order["order_id"], request_id=request_id), "交付重放")
    assert second.get("replayed") is True
    assert second["reward_coins"] == first["reward_coins"]
    assert fetch_profile(api)["coins"] == coins


@pytest.mark.p0
def test_concurrent_deliver_only_once(api, crops):
    """TC-ORDER-007 并发双交付：仅一次成功，奖励不翻倍。"""
    _prepare_wheat(api, crops)
    order = fetch_orders(api)[0]
    before = fetch_profile(api)
    c1, c2 = api.clone(), api.clone()
    results = parallel([
        lambda: deliver(c1, order["order_id"]),
        lambda: deliver(c2, order["order_id"]),
    ])
    codes = [body["code"] for _, body in results]
    assert codes.count(0) == 1, f"并发交付只应成功一次，实际 {codes}"
    assert 2007 in codes, f"落败请求应返回 2007，实际 {codes}"
    assert fetch_profile(api)["coins"] == before["coins"] + order["reward_coins"]
