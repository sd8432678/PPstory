"""收获与离线结算。对应用例 TC-HARVEST-*。"""
import pytest

from support import (
    advance_time, assert_err, assert_ok, fetch_inventory, fetch_plots, fetch_profile,
    harvest, plant, plant_and_mature, parallel, rid,
)


@pytest.mark.p0
def test_harvest_mature_adds_inventory_and_exp(api, crops):
    """TC-HARVEST-001 收获成熟作物：产量入仓、经验增加、地块清空。"""
    crop = crops[1]
    before = fetch_profile(api)
    plant_and_mature(api, 1, 1, crops)
    data = assert_ok(harvest(api, 1), "收获")

    assert data["crop_id"] == 1
    assert data["amount"] == crop["yield"]
    assert data["exp_gain"] == crop["exp"]
    assert data["exp"] == before["exp"] + crop["exp"]
    assert fetch_inventory(api).get(1) == crop["yield"]
    assert fetch_plots(api)[1]["state"] == "empty"


@pytest.mark.p0
def test_harvest_not_mature_rejected(api, crops):
    """TC-HARVEST-002 未成熟收获 → 2004，返回剩余秒数，地块状态不变。"""
    assert_ok(plant(api, 2, 1), "播种")
    body = assert_err(harvest(api, 2), 2004, "未成熟收获")
    assert body["data"]["remaining_seconds"] > 0
    assert fetch_plots(api)[2]["state"] == "growing"


@pytest.mark.p0
def test_harvest_empty_plot_rejected(api):
    """TC-HARVEST-003 空地收获 → 2003。"""
    assert_err(harvest(api, 3), 2003, "空地收获")


@pytest.mark.p0
def test_double_harvest_does_not_duplicate(api, crops):
    """TC-HARVEST-004 成熟作物被收获后再次收获（新 request_id）→ 2003，仓库不重复增加。"""
    crop = crops[1]
    plant_and_mature(api, 4, 1, crops)
    assert_ok(harvest(api, 4), "首次收获")
    assert_err(harvest(api, 4), 2003, "二次收获")
    assert fetch_inventory(api).get(1) == crop["yield"]


@pytest.mark.p0
def test_harvest_replay_same_request_id(api, crops):
    """TC-HARVEST-005 同一 request_id 重放收获：返回首次结果，只结算一次。"""
    crop = crops[1]
    plant_and_mature(api, 5, 1, crops)
    request_id = rid()
    first = assert_ok(harvest(api, 5, request_id=request_id), "首次收获")
    second = assert_ok(harvest(api, 5, request_id=request_id), "收获重放")
    assert second.get("replayed") is True
    assert second["amount"] == first["amount"]
    assert fetch_inventory(api).get(1) == crop["yield"]


@pytest.mark.p0
def test_concurrent_double_harvest_only_one_succeeds(api, crops):
    """TC-HARVEST-006 并发双收获：仅一次成功，产出不翻倍。"""
    crop = crops[1]
    plant_and_mature(api, 6, 1, crops)
    c1, c2 = api.clone(), api.clone()
    results = parallel([
        lambda: harvest(c1, 6),
        lambda: harvest(c2, 6),
    ])
    codes = [body["code"] for _, body in results]
    assert codes.count(0) == 1, f"并发收获应只有一次成功，实际 {codes}"
    assert 2003 in codes, f"落败请求应返回 2003，实际 {codes}"
    assert fetch_inventory(api).get(1) == crop["yield"]


@pytest.mark.p0
def test_offline_long_absence_settlement(api, crops):
    """TC-HARVEST-007 长时间离线（3 倍生长周期）后收获：一次结算、产量不随离线时长叠加。"""
    crop = crops[1]
    assert_ok(plant(api, 1, 1), "播种")
    advance_time(api, crop["grow_seconds"] * 3)
    data = assert_ok(harvest(api, 1), "离线后收获")
    assert data["amount"] == crop["yield"]
    assert fetch_inventory(api).get(1) == crop["yield"]


@pytest.mark.p1
def test_replant_after_harvest(api, crops):
    """TC-HARVEST-008 收获后可立即在同一地块复种。"""
    plant_and_mature(api, 2, 1, crops)
    assert_ok(harvest(api, 2), "收获")
    data = assert_ok(plant(api, 2, 1), "复种")
    assert data["plot"]["crop_id"] == 1
    assert fetch_plots(api)[2]["state"] in ("growing", "mature")
