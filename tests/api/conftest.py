import os
import socket
import sys
from urllib.parse import urlparse

import pytest

sys.path.insert(0, os.path.dirname(__file__))

from support import API_BASE, MODE, ApiClient  # noqa: E402


@pytest.fixture(scope="session", autouse=True)
def server_alive():
    """执行前先确认本地服务端可达，避免全量用例变成一串连接错误。"""
    parsed = urlparse(API_BASE)
    host, port = parsed.hostname, parsed.port or 80
    try:
        with socket.create_connection((host, port), timeout=3):
            pass
    except OSError as exc:
        pytest.exit(f"无法连接服务端 {API_BASE}（{exc}），请先启动服务端", returncode=3)


@pytest.fixture
def api():
    client = ApiClient()
    client.login()
    yield client
    client.close()


@pytest.fixture
def other(api):
    client = ApiClient()
    client.login(nickname="邻居农场主")
    yield client
    client.close()


@pytest.fixture
def crops(api):
    from support import fetch_crops
    return fetch_crops(api)


@pytest.fixture
def limits(api):
    from support import fetch_limits
    return fetch_limits(api)


def pytest_report_header(config):
    return [f"API_BASE={API_BASE}", f"API_TEST_MODE={MODE}"]
