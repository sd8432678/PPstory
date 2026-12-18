"""仓库出售。对应用例 TC-SELL-*。"""
import pytest

from support import (
    assert_err, assert_ok, fetch_inventory, fetch_profile, harvest, plant_and_mature,
    parallel, sell,
)


@pytest.mark.p0
def test_sell_partial(api, crops):
    """TC-SELL-001 部分出售：收入=数量×单价，库存正确扣减。"""
    plant_and_mature(api, 1, 1, crops)
    assert_ok(harvest(api, 1), "收获")
    before = fetch_profile(api)
    data = assert_ok(sell(api, 1, 2), "出售 2 个")
    assert data["unit_price"] == crops[1]["sell_price"]
    assert data["coins_gained"] == 2 * crops[1]["sell_price"]
    assert fetch_profile(api)["coins"] == before["coins"] + data["coins_gained"]
    assert fetch_inventory(api).get(1) == crops[1]["yield"] - 2


@pytest.mark.p1
def test_sell_all(api, crops):
    """TC-SELL-002 全部出售后库存清零。"""
    plant_and_mature(api, 2, 1, crops)
    assert_ok(harvest(api, 2), "收获")
    data = assert_ok(sell(api, 1, crops[1]["yield"]), "全部出售")
    assert data["coins_gained"] == crops[1]["yield"] * crops[1]["sell_price"]
    assert 1 not in fetch_inventory(api)


@pytest.mark.p0
def test_sell_more_than_inventory_rejected(api, crops):
    """TC-SELL-003 超量出售 → 2008，库存与金币不变。"""
    plant_and_mature(api, 3, 1, crops)
    assert_ok(harvest(api, 3), "收获")
    before = fetch_profile(api)
    assert_err(sell(api, 1, crops[1]["yield"] + 1), 2008, "超量出售")
    assert fetch_inventory(api).get(1) == crops[1]["yield"]
    assert fetch_profile(api)["coins"] == before["coins"]


@pytest.mark.p1
@pytest.mark.parametrize("qty", [0, -1, 10 ** 12])
def test_sell_invalid_qty_rejected(api, crops, qty):
    """TC-SELL-004 非法数量（0/负数/超大）→ 1002。"""
    plant_and_mature(api, 4, 1, crops)
    assert_ok(harvest(api, 4), "收获")
    assert_err(sell(api, 1, qty), 1002, f"非法数量 {qty}")


@pytest.mark.p2
def test_sell_unknown_crop_rejected(api):
    """TC-SELL-005 出售不存在的作物 → 2001。"""
    assert_err(sell(api, 999, 1), 2001, "未知作物出售")


@pytest.mark.p0
def test_concurrent_sell_no_oversell(api, crops):
    """TC-SELL-006 并发出售同一库存：不允许超卖，金币只加一次。"""
    plant_and_mature(api, 5, 1, crops)
    assert_ok(harvest(api, 5), "收获")
    qty = crops[1]["yield"]
    before = fetch_profile(api)
    c1, c2 = api.clone(), api.clone()
    results = parallel([
        lambda: sell(c1, 1, qty),
        lambda: sell(c2, 1, qty),
    ])
    codes = [body["code"] for _, body in results]
    assert codes.count(0) == 1, f"并发出售只应成功一次，实际 {codes}"
    assert 2008 in codes, f"落败请求应返回 2008，实际 {codes}"
    assert 1 not in fetch_inventory(api)
    expected = qty * crops[1]["sell_price"]
    assert fetch_profile(api)["coins"] == before["coins"] + expected
