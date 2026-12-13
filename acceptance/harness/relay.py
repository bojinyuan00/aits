"""通过网关管理命令、假上游控制端口和汇总日志交叉验证。"""

from http.client import HTTPConnection
import json
import re
import time
from uuid import UUID

import pytest


def issue(stack):
    result = stack.execute("gateway", "aits", "key", "create", "--name", "local-test", "--json")
    pair = json.loads(result.stdout)
    if not re.fullmatch("aits_[a-zA-Z0-9]{8}_[a-zA-Z0-9]{43}", pair["key"]):
        pytest.fail("签发格式有误")
    return pair


def command(run, scenario):
    return [{"role": "user", "content": json.dumps({"run_id": run, "scenario": scenario})}]


def control(path):
    conn = HTTPConnection("127.0.0.1", 18082, timeout=3)
    try:
        conn.request("GET", path)
        response = conn.getresponse()
        assert response.status == 200
        return json.loads(response.read())
    finally:
        conn.close()


def calls():
    return control("/calls")["calls"]


def request_summary(stack, request_id, key, run):
    logs = stack.logs("gateway")
    for marker in (key, run, "private-marker", "secret-type", "secret-code",
                   "synthetic-only", "fake-upstream:8081",
                   "synthetic answer", "ignored-marker", "Authorization", "fake-stream",
                   "synthetic-stream-id", "stream-extension-marker", "chat.completion.chunk"):
        if marker and marker in logs:
            pytest.fail("汇总日志出现敏感内容")
    summaries = [json.loads(line) for line in logs.splitlines() if request_id in line]
    assert len(summaries) == 1
    return summaries[0]


def check_log(stack, request_id, key, run, status=200):
    summary = request_summary(stack, request_id, key, run)
    assert summary["http_status"] == status and summary["elapsed_ms"] >= 0
    if status != 200:
        assert summary["status"] == "rejected" and "outcome" not in summary
        return
    assert summary["status"] == "succeeded" and summary["upstream_name"] == "primary"
    assert summary["outcome"] == "completed" and summary["is_stream"] is False


def lookup(stack, request_id, wait=False):
    assert request_id.startswith("req_") and UUID(request_id[4:]).version == 7
    flags = ["--wait", "1500ms"] if wait else []
    result = stack.execute("gateway", "aits", "request", "show", "--json", *flags, request_id, check=False)
    elapsed = time.monotonic()
    assert result.returncode == 0, (request_id, result.returncode)
    return json.loads(result.stdout), elapsed
