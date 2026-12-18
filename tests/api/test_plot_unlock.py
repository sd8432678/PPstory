"""地块解锁。对应用例 TC-UNLOCK-*。"""
import pytest

from support import (
    assert_err, assert_ok, fetch_plots, fetch_profile, parallel, plant, rid, unlock,
)


def _first_locked(plots, predicate=None):
    candidates = [p for p in plots.values() if p["state"] == "locked"]
    if predicate:
        candidates = [p for p in candidates if predicate(p)]
    return sorted(candidates, key=lambda p: p["plot_id"])[0]


@pytest.mark.p0
def test_unlock_success_deducts_coins_and_opens_plot(api):
    """TC-UNLOCK-001 解锁成功：扣解锁费、状态由 locked 变 empty，解锁后可播种。"""
    plot = _first_locked(fetch_plots(api))
    before = fetch_profile(api)

    data = assert_ok(unlock(api, plot["plot_id"]), "解锁地块")
    assert data["cost"] == plot["unlock_cost"]
    assert data["coins"] == before["coins"] - plot["unlock_cost"]
    assert data["plot"]["state"] == "empty"
    assert data["plot"]["locked"] is False
    assert fetch_profile(api)["coins"] == before["coins"] - plot["unlock_cost"]

    plant_data = assert_ok(plant(api, plot["plot_id"], 1), "解锁后播种")
    assert plant_data["plot"]["state"] in ("growing", "mature")
    assert fetch_plots(api)[plot["plot_id"]]["state"] == plant_data["plot"]["state"]


@pytest.mark.p0
def test_plant_on_locked_plot_rejected(api):
    """TC-UNLOCK-002 锁定地块不可播种 → 2019，金币不变。"""
    plot = _first_locked(fetch_plots(api))
    coins = fetch_profile(api)["coins"]
    body = assert_err(plant(api, plot["plot_id"], 1), 2019, "锁定地播种")
    assert body["data"]["unlock_cost"] == plot["unlock_cost"]
    assert fetch_profile(api)["coins"] == coins
    assert fetch_plots(api)[plot["plot_id"]]["state"] == "locked"


@pytest.mark.p1
def test_unlock_level_insufficient(api):
    """TC-UNLOCK-003 等级不足解锁 → 3002，地块保持锁定、不扣费。"""
    level = fetch_profile(api)["level"]
    plot = _first_locked(fetch_plots(api), lambda p: p["unlock_level"] > level)
    coins = fetch_profile(api)["coins"]
    body = assert_err(unlock(api, plot["plot_id"]), 3002, "等级不足解锁")
    assert body["data"]["need_level"] == plot["unlock_level"]
    assert fetch_profile(api)["coins"] == coins
    assert fetch_plots(api)[plot["plot_id"]]["state"] == "locked"


@pytest.mark.p1
def test_unlock_coins_insufficient(api):
    """TC-UNLOCK-004 金币不足解锁 → 2005，地块保持锁定、不扣费。"""
    # 6 块可用地全部种胡萝卜：100 - 15×6 = 10 金币，低于 7 号地解锁费
    for plot_id in range(1, 7):
        assert_ok(plant(api, plot_id, 2), f"播种胡萝卜 plot={plot_id}")
    plot = _first_locked(fetch_plots(api))
    coins = fetch_profile(api)["coins"]
    assert coins < plot["unlock_cost"]

    assert_err(unlock(api, plot["plot_id"]), 2005, "金币不足解锁")
    assert fetch_profile(api)["coins"] == coins
    assert fetch_plots(api)[plot["plot_id"]]["state"] == "locked"


@pytest.mark.p0
def test_unlock_already_unlocked_rejected(api):
    """TC-UNLOCK-005 已解锁地块再次解锁（新 request_id）→ 2018，不重复扣费。"""
    plot = _first_locked(fetch_plots(api))
    assert_ok(unlock(api, plot["plot_id"]), "首次解锁")
    coins = fetch_profile(api)["coins"]
    assert_err(unlock(api, plot["plot_id"]), 2018, "重复解锁")
    assert fetch_profile(api)["coins"] == coins
    assert fetch_plots(api)[plot["plot_id"]]["state"] == "empty"


@pytest.mark.p0
def test_unlock_replay_same_request_id(api):
    """TC-UNLOCK-006 同一 request_id 重放解锁：返回首次结果，只扣一次费。"""
    plot = _first_locked(fetch_plots(api))
    request_id = rid()
    first = assert_ok(unlock(api, plot["plot_id"], request_id=request_id), "首次解锁")
    coins = fetch_profile(api)["coins"]
    second = assert_ok(unlock(api, plot["plot_id"], request_id=request_id), "解锁重放")
    assert second.get("replayed") is True
    assert second["cost"] == first["cost"]
    assert fetch_profile(api)["coins"] == coins


@pytest.mark.p0
def test_concurrent_unlock_same_plot_only_once(api):
    """TC-UNLOCK-007 并发解锁同一块：仅一次成功，另一次 2018，只扣一次费。"""
    plot = _first_locked(fetch_plots(api))
    before = fetch_profile(api)["coins"]
    c1, c2 = api.clone(), api.clone()
    results = parallel([
        lambda: unlock(c1, plot["plot_id"]),
        lambda: unlock(c2, plot["plot_id"]),
    ])
    codes = [body["code"] for _, body in results]
    assert codes.count(0) == 1, f"并发解锁只应成功一次，实际 {codes}"
    assert 2018 in codes, f"落败请求应返回 2018，实际 {codes}"
    assert fetch_profile(api)["coins"] == before - plot["unlock_cost"]
    assert fetch_plots(api)[plot["plot_id"]]["state"] == "empty"


@pytest.mark.p2
def test_unlock_unknown_plot(api):
    """TC-UNLOCK-008 解锁不存在的地块 → 1003。"""
    assert_err(unlock(api, 9999), 1003, "解锁未知地块")
