"""按模块启动隔离环境，每个用例单独签发和撤销访问 Key。"""

import pytest

from harness.compose import Compose
from harness.relay import issue


@pytest.fixture(autouse=True)
def direct_loopback(monkeypatch):
    # SDK 默认读取系统代理。隔离验收的回环请求须直连本地入口，避免代理接收测试 Key。
    for name in ("NO_PROXY", "no_proxy"):
        monkeypatch.setenv(name, "127.0.0.1,localhost")


@pytest.fixture(scope="module")
def stack():
    project = Compose()
    project.up()
    return project


@pytest.fixture
def key(stack):
    pair = issue(stack)
    try:
        yield pair["key"]
    finally:
        stack.execute("gateway", "aits", "key", "revoke", str(pair["id"]))
