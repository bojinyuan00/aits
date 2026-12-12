"""02 通过 SDK、原始 HTTP、假上游和本地命令核对同一请求。"""

from http.client import HTTPConnection
import json
import time
from uuid import uuid4

from openai import AuthenticationError, OpenAI
import pytest

from harness.relay import calls, check_log, command, control, issue, lookup


def raw(run, scenario, key=None):
    body = {"model": "aits-text", "messages": command(run, scenario),
            "extension": {"id": 9007199254740993, "extra": [None, True]}}
    headers = {"Content-Type": "application/json", "X-Request-Id": "ignored-marker",
               "Cookie": "private-marker", "Idempotency-Key": run, "X-Idempotency-Key": run}
    if key is not None:
        headers["Authorization"] = "Bearer " + key
    conn = HTTPConnection("127.0.0.1", 18080, timeout=12)
    try:
        conn.request("POST", "/v1/chat/completions", body=json.dumps(body), headers=headers)
        response = conn.getresponse()
        return response.status, response.headers, json.loads(response.read())
    finally:
        conn.close()


def verify(stack, run, request_id, forwarded, wait=False):
    data, elapsed = lookup(stack, request_id, wait)
    seen = control("/runs/" + run)
    report = request_id, seen, data
    assert data["request_id"] == request_id and data["endpoint"] == "/v1/chat/completions", report
    assert data["started_at"] and data["finished_at"], report
    assert data["attempt_count"] == len(data["attempts"]) == seen["calls"] == int(forwarded), report
    if forwarded:
        assert seen["model"] == "text" and seen["protocol"] == "HTTP/1.1" and seen["credential_ok"], report
        assert not {"cookie", "idempotency-key", "x-idempotency-key", "x-request-id"}.intersection(
            header.lower() for header in seen["headers"]), report
        assert data["status"] == "succeeded" and data["http_status"] == 200 and data["error_code"] is None, report
        assert data["model"] == "aits-text" and data["is_stream"] is False, report
        attempt = data["attempts"][0]
        assert attempt["status_code"] == 200 and attempt["outcome"] == "completed", report
        assert attempt["started_at"] and attempt["response_header_at"] and attempt["finished_at"], report
        assert attempt["first_event_at"] is None, report
    else:
        assert data["status"] == "rejected" and data["http_status"] == 401, report
        assert data["error_code"] == "invalid_api_key", report
        assert data["model"] is None and data["is_stream"] is None, report
    return data, seen, elapsed


def test_a1_sdk(stack, key):
    with OpenAI(base_url="http://127.0.0.1:18080/v1", api_key=key, max_retries=0, timeout=12) as sdk:
        for i in range(6):  # 首次预热，随后连续五次计入终态可查耗时。
            run = uuid4().hex
            response = sdk.chat.completions.create(model="aits-text", messages=command(run, "a1"),
                                                   extra_body={"extension": {"flag": True}})
            start = time.monotonic()
            data, seen, end = verify(stack, run, response._request_id, True, wait=True)
            if i:
                print(f"A1 terminal_ms={(end - start)*1000:.1f}")
                assert end - start <= 2, (response._request_id, end - start)
            assert response.model == "text" and response.choices[0].message.content == "synthetic answer"
            assert response.usage.total_tokens == 7 and seen["extension"] == {"flag": True}
            attempt = data["attempts"][0]
            assert attempt["usage_status"] == "upstream_reported" and attempt["usage_chunk_count"] == 1
            assert [attempt[k] for k in ("prompt_tokens", "completion_tokens", "total_tokens")] == [7, 0, 7]
            assert attempt["usage_detail"] == {"prompt_tokens_details": {"cached_tokens": 0, "other": 5},
                                                "completion_tokens_details": {"reasoning_tokens": 2}}
            check_log(stack, response._request_id, key, run)


@pytest.mark.parametrize("scenario", ["a1_empty", "a7"])
def test_a1_a7_raw(stack, key, scenario):
    run = uuid4().hex
    status, headers, response = raw(run, scenario, key)
    data, seen, _ = verify(stack, run, headers["x-request-id"], True)
    check_log(stack, headers["x-request-id"], key, run)
    assert status == 200 and headers["transfer-encoding"] == "chunked"
    assert "content-length" not in headers and "x-private" not in headers
    assert response["model"] == "text" and response["choices"][0]["message"]["content"] == "synthetic answer"
    assert seen["extension"] == {"id": 9007199254740993, "extra": [None, True]}
    attempt = data["attempts"][0]
    assert attempt["usage_detail"] is None and attempt["completion_tokens"] is None
    if scenario == "a7":
        assert "usage" not in response
        assert attempt["usage_status"] == "missing" and attempt["usage_chunk_count"] == 0
        assert attempt["prompt_tokens"] is None and attempt["total_tokens"] is None
    else:
        assert attempt["prompt_tokens"] == response["usage"]["prompt_tokens"] == 9007199254740993
        assert attempt["total_tokens"] == 0


@pytest.mark.parametrize("invalid", [None, "aits_abcdefgh_" + "x" * 43], ids=["b1", "b2"])
def test_b1_b2(stack, invalid):
    run = uuid4().hex
    before = calls()
    status, headers, response = raw(run, "a1", invalid)
    assert calls() == before
    assert status == 401 and headers["WWW-Authenticate"] == "Bearer"
    error = response["error"]
    assert error["code"] == "invalid_api_key" and error["type"] == "invalid_request_error"
    assert error["param"] is None and headers["x-request-id"] in error["message"]
    verify(stack, run, headers["x-request-id"], False)
    check_log(stack, headers["x-request-id"], invalid, run, 401)


def test_b3(stack, key):
    pair = issue(stack)
    prefix = pair["key"][:13]
    assert stack.execute("gateway", "aits", "key", "revoke", prefix, check=False).returncode == 1
    assert raw(uuid4().hex, "a1", pair["key"])[0] == 200
    stack.execute("gateway", "aits", "key", "revoke", str(pair["id"]))
    run = uuid4().hex
    with OpenAI(base_url="http://127.0.0.1:18080/v1", api_key=pair["key"], max_retries=0) as sdk:
        before = calls()
        with pytest.raises(AuthenticationError) as error:
            sdk.chat.completions.create(model="aits-text", messages=command(run, "a1"))
        assert calls() == before
        check_log(stack, error.value.request_id, pair["key"], run, 401)
        assert error.value.code == "invalid_api_key"
        verify(stack, run, error.value.request_id, False)
    assert raw(uuid4().hex, "a1", key)[0] == 200


def test_lookup_exit_codes(stack):
    args = ("aits", "request", "show", "--json")
    result = stack.execute("gateway", *args, "req_" + str(uuid4()), check=False)
    assert result.returncode == 2 and result.stdout.strip() == "null"
    result = stack.execute("gateway", "env", "AITS_DB_PASSWORD=", *args, "unknown", check=False)
    assert result.returncode == 1
