"""新手任务链与等级解锁。对应用例 TC-TASK-* / TC-LEVEL-*。"""
import pytest

from support import (
    advance_time, assert_err, assert_ok, claim, fetch_crops, fetch_plots,
    fetch_profile, harvest, plant, sell,
)


@pytest.mark.p1
def test_task_chain_progress_and_claim(api):
    """TC-TASK-001 播种推进新手任务进度，领取后发奖，重复领取 → 2017。"""
    tasks_before = assert_ok(api.get("/tasks"), "任务列表")["tasks"]
    assert len(tasks_before) >= 1
    task = tasks_before[0]
    assert task["progress"] == 0 and task["status"] == "open"

    before = fetch_profile(api)
    assert_ok(plant(api, 1, 1), "播种推进任务")
    tasks = assert_ok(api.get("/tasks"), "任务列表")["tasks"]
    assert tasks[0]["progress"] == task["target"]

    data = assert_ok(claim(api, task["task_id"]), "领取任务奖励")
    assert data["reward_coins"] == task["reward_coins"]
    assert fetch_profile(api)["coins"] == before["coins"] - 10 + task["reward_coins"]

    assert_err(claim(api, task["task_id"]), 2017, "重复领取任务")
    assert fetch_profile(api)["coins"] == before["coins"] - 10 + task["reward_coins"]


@pytest.mark.p1
def test_claim_unfinished_task_rejected(api):
    """TC-TASK-002 未完成任务领取 → 2016。"""
    tasks = assert_ok(api.get("/tasks"), "任务列表")["tasks"]
    unfinished = next(t for t in tasks if t["progress"] < t["target"])
    assert_err(claim(api, unfinished["task_id"]), 2016, "未完成任务领取")


@pytest.mark.p0
def test_level_up_unlocks_crop(api, crops):
    """TC-LEVEL-001 经验达到阈值升到 2 级后，可播种 2 级解锁的土豆（数值可复算）。"""
    profile = fetch_profile(api)
    assert profile["level"] == 1
    locked_crop = crops[3]
    assert locked_crop["unlock_level"] == 2
    assert_err(plant(api, 12, 3), 3001, "1 级播种土豆")

    # 小麦每次收获 2 经验，10 次 = 20 经验，正好达到 2 级阈值
    cycles = 10
    for i in range(1, cycles + 1):
        assert_ok(plant(api, i, 1), f"第 {i} 次播种")
        advance_time(api, crops[1]["grow_seconds"] + 1)
        assert_ok(harvest(api, i), f"第 {i} 次收获")

    profile = fetch_profile(api)
    assert profile["exp"] == cycles * crops[1]["exp"], "经验累计不正确"
    assert profile["level"] == 2, f"经验 {profile['exp']} 应升到 2 级"

    total_wheat = cycles * crops[1]["yield"]
    assert_ok(sell(api, 1, total_wheat), "出售小麦换取金币")
    data = assert_ok(plant(api, 12, 3), "2 级播种土豆")
    assert data["plot"]["crop_id"] == 3
    assert fetch_plots(api)[12]["state"] in ("growing", "mature")
