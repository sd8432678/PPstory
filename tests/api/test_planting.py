"""地块播种。对应用例 TC-PLANT-*。"""
import pytest

from support import (
    advance_time, assert_err, assert_ok, fetch_crops, fetch_plots, fetch_profile,
    plant, rid,
)


@pytest.mark.p0
def test_plant_success_deducts_coins_and_sets_growth(api, crops):
    """TC-PLANT-001 播种成功：扣种子费、地块进入 growing、成熟时刻=服务端时间+生长时长。"""
    before = fetch_profile(api)
    crop = crops[1]
    data = assert_ok(plant(api, 1, 1), "播种")

    assert data["cost"] == crop["seed_cost"]
    assert data["coins"] == before["coins"] - crop["seed_cost"]
    plot = data["plot"]
    assert plot["state"] in ("growing", "mature")
    assert plot["crop_id"] == 1
    assert plot["planted_at"] == data["server_time"]
    assert plot["mature_at"] - plot["planted_at"] == crop["grow_seconds"]

    stored = fetch_plots(api)[1]
    assert stored["crop_id"] == 1
    assert stored["mature_at"] == plot["mature_at"]
    assert fetch_profile(api)["coins"] == before["coins"] - crop["seed_cost"]


@pytest.mark.p0
def test_plant_occupied_plot_rejected(api):
    """TC-PLANT-002 已占用地块重复播种 → 2002，且不重复扣费。"""
    assert_ok(plant(api, 2, 1), "首次播种")
    coins = fetch_profile(api)["coins"]
    assert_err(plant(api, 2, 1), 2002, "重复播种")
    assert fetch_profile(api)["coins"] == coins


@pytest.mark.p0
def test_plant_locked_crop_rejected(api, crops):
    """TC-PLANT-003 等级不足播种未解锁作物 → 3001，字段返回所需等级。"""
    profile = fetch_profile(api)
    locked = [c for c in crops.values() if c["unlock_level"] > profile["level"]]
    assert locked, "配置中应存在高于初始等级的作物"
    crop = sorted(locked, key=lambda c: c["unlock_level"])[0]
    body = assert_err(plant(api, 3, crop["crop_id"]), 3001, "播种未解锁作物")
    assert body["data"]["need_level"] == crop["unlock_level"]
    assert fetch_plots(api)[3]["state"] == "empty"


@pytest.mark.p1
def test_plant_unknown_crop_rejected(api):
    """TC-PLANT-004 不存在的作物 ID → 2001。"""
    assert_err(plant(api, 3, 999), 2001, "未知作物")


@pytest.mark.p1
def test_plant_unknown_plot_rejected(api):
    """TC-PLANT-005 不存在的地块 ID → 1003。"""
    assert_err(plant(api, 9999, 1), 1003, "未知地块")


@pytest.mark.p1
def test_plant_missing_request_id_rejected(api):
    """TC-PLANT-006 缺少 request_id → 1002（幂等键必填）。"""
    assert_err(api.post("/plots/3/plant", {"crop_id": 1}), 1002, "缺少 request_id")


@pytest.mark.p1
def test_plant_insufficient_coins(api, crops):
    """TC-PLANT-007 金币不足 → 2005，金币与地块状态不变。"""
    # 初始 100 金币：6 块胡萝卜(15×6=90) + 1 块小麦(10) 后余额为 0
    for plot_id in range(1, 7):
        assert_ok(plant(api, plot_id, 2), f"播种胡萝卜 plot={plot_id}")
    assert_ok(plant(api, 7, 1), "播种小麦")
    profile = fetch_profile(api)
    assert profile["coins"] == 0

    assert_err(plant(api, 8, 1), 2005, "金币不足播种")
    assert fetch_profile(api)["coins"] == 0
    assert fetch_plots(api)[8]["state"] == "empty"


@pytest.mark.p0
def test_plant_ignores_client_timestamps(api, crops):
    """TC-PLANT-008 防改时间：客户端伪造 planted_at/mature_at/server_time 一律被忽略。"""
    crop = crops[1]
    data = assert_ok(plant(api, 4, 1, extra={
        "planted_at": 1, "mature_at": 1, "server_time": 1, "now": 1}), "带伪造时间播种")
    assert data["plot"]["planted_at"] == data["server_time"]
    assert data["plot"]["planted_at"] > 1_600_000_000
    assert data["plot"]["mature_at"] - data["plot"]["planted_at"] == crop["grow_seconds"]


@pytest.mark.p0
def test_plant_idempotent_replay(api):
    """TC-PLANT-009 同一 request_id 重放：返回首次结果，只扣一次费用。"""
    request_id = rid()
    first = assert_ok(plant(api, 5, 1, request_id=request_id), "首次播种")
    coins_after_first = fetch_profile(api)["coins"]

    second = assert_ok(plant(api, 5, 1, request_id=request_id), "幂等重放")
    assert second.get("replayed") is True
    assert second["plot"]["planted_at"] == first["plot"]["planted_at"]
    assert fetch_profile(api)["coins"] == coins_after_first
    assert fetch_plots(api)[5]["crop_id"] == 1


@pytest.mark.p1
def test_same_request_id_different_payload_conflict(api):
    """TC-PLANT-010 相同 request_id 携带不同内容 → 2014，不产生二次播种。"""
    request_id = rid()
    assert_ok(plant(api, 6, 1, request_id=request_id), "首次播种")
    assert_err(plant(api, 6, 2, request_id=request_id), 2014, "request_id 冲突")
    assert fetch_plots(api)[6]["crop_id"] == 1


@pytest.mark.p1
def test_initial_plots_are_24(api, limits):
    """TC-PLANT-012 新账号初始化 24 块地（4×6），plot_id 1..24 且全部为空。"""
    plots = assert_ok(api.get("/plots"), "拉取初始地块")["plots"]
    assert len(plots) == 24, f"初始地块应为 24 块（4×6），实际 {len(plots)}"
    assert [p["plot_id"] for p in plots] == list(range(1, 25))
    assert all(p["state"] == "empty" for p in plots), "初始地块应全部为空"
    assert all(p["crop_id"] is None for p in plots), "初始地块不应带作物"
    assert limits["plots_per_user"] == 24, "配置接口的地块总数应与初始化一致"


@pytest.mark.p0
def test_offline_growth_matures_without_client(api, crops):
    """TC-PLANT-011 离线生长：客户端离线期间服务端按时间推进成熟，不依赖上线心跳。"""
    crop = crops[1]
    assert_ok(plant(api, 7, 1), "播种")
    advance_time(api, crop["grow_seconds"] + 30)
    plot = fetch_plots(api)[7]
    assert plot["state"] == "mature"
    assert plot["remaining_seconds"] == 0
    assert plot["remaining_yield"] == crop["yield"]
