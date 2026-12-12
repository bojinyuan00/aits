"""按模块启动隔离环境，每个用例单独签发和撤销访问 Key。"""

import pytest

from harness.compose import Compose
from harness.relay import issue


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
