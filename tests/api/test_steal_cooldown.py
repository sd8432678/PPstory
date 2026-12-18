"""偷菜、冷却与每日上限。对应用例 TC-STEAL-*。"""
import pytest

from support import (
    advance_time, assert_err, assert_ok, fetch_inventory, fetch_limits, harvest,
    parallel, plant, steal, rid,
)


def _friend_plots(api, target_uid):
    data = assert_ok(api.get(f"/friends/{target_uid}/plots"), "查看好友地块")
    return {p["plot_id"]: p for p in data["plots"]}


def _prepare_target(other, crops, count=2):
    """在好友地块 1..count 种满小麦并推进到成熟。"""
    for plot_id in range(1, count + 1):
        assert_ok(plant(other, plot_id, 1), f"好友播种 plot={plot_id}")
    advance_time(other, crops[1]["grow_seconds"] + 1)


@pytest.mark.p0
def test_steal_success(api, other, crops):
    """TC-STEAL-001 偷取好友成熟作物：本人入仓、目标剩余产量减少。"""
    _prepare_target(other, crops, 2)
    before = fetch_inventory(api)
    data = assert_ok(steal(api, other.uid, 1), "偷菜")
    assert data["amount"] > 0
    assert data["crop_id"] == 1
    assert fetch_inventory(api).get(1, 0) == before.get(1, 0) + data["amount"]
    target_plot = _friend_plots(api, other.uid)[1]
    assert target_plot["remaining_yield"] == crops[1]["yield"] - data["amount"]


@pytest.mark.p0
def test_steal_self_rejected(api, crops):
    """TC-STEAL-002 偷自己的菜 → 2012。"""
    assert_ok(plant(api, 1, 1), "自己播种")
    advance_time(api, crops[1]["grow_seconds"] + 1)
    assert_err(steal(api, api.uid, 1), 2012, "偷自己")


@pytest.mark.p1
def test_steal_not_mature_rejected(api, other, crops):
    """TC-STEAL-003 偷未成熟作物 → 2013。"""
    assert_ok(plant(other, 1, 1), "好友播种")
    assert_err(steal(api, other.uid, 1), 2013, "偷未成熟")


@pytest.mark.p1
def test_steal_nonexistent_target(api):
    """TC-STEAL-004 偷不存在用户 → 1003。"""
    assert_err(steal(api, "u_not_exist", 1), 1003, "目标用户不存在")


@pytest.mark.p0
def test_steal_cooldown_enforced(api, other, crops, limits):
    """TC-STEAL-005 冷却期内二次偷菜 → 2011，返回 retry_after。"""
    _prepare_target(other, crops, 3)
    assert_ok(steal(api, other.uid, 1), "首次偷菜")
    body = assert_err(steal(api, other.uid, 2), 2011, "冷却期内偷菜")
    assert body["data"]["retry_after"] > 0
    assert body["data"]["retry_after"] <= limits["steal_cooldown_seconds"]

    advance_time(api, limits["steal_cooldown_seconds"] + 1)
    assert_ok(steal(api, other.uid, 2), "冷却结束后偷菜")


@pytest.mark.p0
def test_steal_daily_limit(api, other, crops, limits):
    """TC-STEAL-006 达到每日偷菜上限后 → 2010。"""
    daily = limits["steal_daily_limit"]
    need = daily + 1
    if need > 8:
        pytest.skip(f"每日上限 {daily} 需要 {need} 块成熟地，超出用例准备上限，改用低上限环境验证")
    _prepare_target(other, crops, need)
    for i in range(1, daily + 1):
        advance_time(api, limits["steal_cooldown_seconds"] + 1)
        assert_ok(steal(api, other.uid, i), f"第 {i} 次偷菜")
    advance_time(api, limits["steal_cooldown_seconds"] + 1)
    body = assert_err(steal(api, other.uid, need), 2010, "超出每日上限")
    assert body["data"]["limit"] == daily


@pytest.mark.p0
def test_steal_replay_same_request_id(api, other, crops):
    """TC-STEAL-007 同一 request_id 重放偷菜：只入仓一次，不计二次次数/冷却。"""
    _prepare_target(other, crops, 2)
    request_id = rid()
    first = assert_ok(steal(api, other.uid, 1, request_id=request_id), "首次偷菜")
    inv_after = fetch_inventory(api).get(1, 0)
    count_after = assert_ok(api.get("/profile"), "个人信息")["steal_count_today"]

    second = assert_ok(steal(api, other.uid, 1, request_id=request_id), "偷菜重放")
    assert second.get("replayed") is True
    assert second["amount"] == first["amount"]
    assert fetch_inventory(api).get(1, 0) == inv_after
    assert assert_ok(api.get("/profile"), "个人信息")["steal_count_today"] == count_after


@pytest.mark.p1
def test_concurrent_steal_same_plot_not_overdrawn(api, other, crops):
    """TC-STEAL-008 并发偷同一地块：最多一次成功，不超偷。"""
    _prepare_target(other, crops, 1)
    clients = [api.clone() for _ in range(4)]
    results = parallel([
        (lambda c=c: steal(c, other.uid, 1)) for c in clients
    ])
    codes = [body["code"] for _, body in results]
    assert codes.count(0) == 1, f"并发偷同一地块只应成功一次，实际 {codes}"
    assert all(c in (2011, 2013) for c in codes if c != 0), f"落败码异常 {codes}"
    assert fetch_inventory(api).get(1, 0) == 1
    assert _friend_plots(api, other.uid)[1]["remaining_yield"] == crops[1]["yield"] - 1


@pytest.mark.p1
def test_owner_keeps_remaining_yield_after_steal(api, other, crops):
    """TC-STEAL-009 被偷后主人收获剩余产量，不出现产出为负/翻倍。"""
    _prepare_target(other, crops, 2)
    stolen = assert_ok(steal(api, other.uid, 1), "偷菜")["amount"]
    data = assert_ok(harvest(other, 1), "主人收获")
    assert data["amount"] == crops[1]["yield"] - stolen
