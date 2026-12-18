"""错误码契约与边界。对应用例 TC-ERR-*。"""
import pytest

from support import assert_err, fetch_crops


@pytest.mark.p1
def test_error_envelope_fields(api):
    """TC-ERR-001 业务错误统一返回 code/msg/server_time/data 四段。"""
    status, body = api.post("/plots/1/harvest", {"request_id": "err-envelope-1"})
    assert status == 409 or status == 400
    assert set(["code", "msg", "server_time", "data"]).issubset(body.keys())
    assert body["code"] == 2003
    assert isinstance(body["server_time"], int)


@pytest.mark.p0
def test_auth_error_http_status(api):
    """TC-ERR-002 鉴权失败 HTTP 401 且 code=1001。"""
    from support import ApiClient
    client = ApiClient(token="bad.token.value")
    status, body = client.get("/profile")
    assert status == 401 and body["code"] == 1001
    client.close()


@pytest.mark.p1
def test_unknown_plot_id_zero(api):
    """TC-ERR-003 plot_id=0 视为不存在 → 1003。"""
    assert_err(api.post("/plots/0/plant", {"crop_id": 1, "request_id": "err-plot-0"}), 1003)


@pytest.mark.p1
def test_unknown_plot_id_huge(api):
    """TC-ERR-004 超大 plot_id → 1003，不触发服务端异常。"""
    assert_err(api.post("/plots/999999999/plant",
                        {"crop_id": 1, "request_id": "err-plot-huge"}), 1003)


@pytest.mark.p2
def test_crop_id_wrong_type(api):
    """TC-ERR-005 crop_id 为字符串 → 1002。"""
    assert_err(api.post("/plots/1/plant", {"crop_id": "1", "request_id": "err-crop-str"}), 1002)


@pytest.mark.p1
def test_negative_qty_sell(api):
    """TC-ERR-006 出售数量为负 → 1002。"""
    assert_err(api.post("/warehouse/sell",
                        {"crop_id": 1, "qty": -5, "request_id": "err-neg-qty"}), 1002)


@pytest.mark.p2
def test_all_six_crops_configured(api):
    """TC-ERR-007 作物配置固定 6 种，字段完整且可供客户端渲染。"""
    crops = fetch_crops(api)
    assert len(crops) == 6, f"应有 6 种作物，实际 {len(crops)}"
    required = {"crop_id", "name", "grow_seconds", "seed_cost", "sell_price",
                "yield", "exp", "unlock_level"}
    for crop in crops.values():
        assert required.issubset(crop.keys()), f"作物字段缺失: {crop}"
        assert crop["grow_seconds"] > 0 and crop["seed_cost"] > 0 and crop["sell_price"] > 0
