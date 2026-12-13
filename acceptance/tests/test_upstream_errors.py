"""C1–C9 经 Nginx 独立验证原始 HTTP 和关闭重试的 SDK。"""

from http.client import HTTPConnection
import json
import time
from uuid import uuid4

import openai
import pytest

from harness.relay import command, control, lookup, request_summary


BOTH = pytest.mark.parametrize("stream", [False, True], ids=["json", "sse"])
ERRORS = {
    400: ("invalid_request_error", "upstream_invalid_request", openai.BadRequestError),
    422: ("invalid_request_error", "upstream_invalid_request", openai.UnprocessableEntityError),
    429: ("rate_limit_error", "upstream_rate_limited", openai.RateLimitError),
    502: ("server_error", "upstream_error", openai.InternalServerError),
    504: ("server_error", "upstream_timeout", openai.InternalServerError),
}


def raw_request(key, params):
    conn = HTTPConnection("127.0.0.1", 18080, timeout=10)
    try:
        start = time.monotonic()
        conn.request("POST", "/v1/chat/completions", json.dumps(params),
                     {"Authorization": "Bearer " + key, "Content-Type": "application/json"})
        with conn.getresponse() as response:
            body = response.read()
            elapsed = time.monotonic() - start
            if response.status == 200:
                assert response.chunked, response.headers.get("x-request-id")
            return response.status, response.getheaders(), body, elapsed
    finally:
        conn.close()


def sdk_error(key, params, status, run):
    with openai.OpenAI(base_url="http://127.0.0.1:18080/v1", api_key=key, max_retries=0, timeout=10) as sdk:
        try:
            sdk.chat.completions.create(**params)
        except openai.APIStatusError as err:
            assert isinstance(err, ERRORS[status][2]), (err.status_code, err.request_id, control("/runs/" + run))
            assert err.request_id and err.request_id == err.response.headers["x-request-id"]
            return err.status_code, err.response.headers.multi_items(), err.response.content, None
        pytest.fail(f"SDK 未在提交前报错，upstream={control('/runs/' + run)}")


def check(stack, key, scenario, stream, upstream, status=502, outcome="http_error", retry=None, sdk=False):
    run = uuid4().hex
    params = dict(model="aits-text", messages=command(run, scenario), stream=stream)
    if stream:
        params["stream_options"] = {"include_usage": True}
    if sdk:
        actual, headers, body, elapsed = sdk_error(key, params, status, run)
    else:
        actual, headers, body, elapsed = raw_request(key, params)
    fields = {}
    for name, value in headers:
        fields.setdefault(name.lower(), []).append(value)
    ids = fields.get("x-request-id", [])
    if len(ids) != 1 or not ids[0].startswith("req_"):
        pytest.fail(f"HTTP {actual}, 无唯一网关标识，upstream={control('/runs/' + run)}")
    request_id = ids[0]
    data, _ = lookup(stack, request_id, wait=sdk)
    seen = control("/runs/" + run)
    if scenario.endswith("_open") or scenario in {"c6_slow", "c6_upgrade", "c6_drip", "c6_drip_gzip"}:
        deadline = time.monotonic() + 0.5
        while not seen["cancelled"] and time.monotonic() < deadline:
            time.sleep(0.02)
            seen = control("/runs/" + run)
        assert seen["cancelled"], (request_id, seen, data)
    report = request_id, seen, data
    assert actual == status and fields["content-type"] == ["application/json"], report
    assert fields.get("retry-after") == ([retry] if retry is not None else None), report
    assert fields.get("x-should-retry") == (["false"] if status == 504 else None), report
    assert fields.keys() <= {"date", "server", "connection", "transfer-encoding", "content-length",
                             "content-type", "x-request-id", "x-should-retry", "retry-after"}, report
    assert "private-marker" not in str(fields), report
    code = None
    if status == 200:
        # 正好 1 MiB 的字节边界只用普通 HTTP 检查，SDK 反序列化后会丢掉尾部空白。
        assert len(body) == 1 << 20 and json.loads(body) == dict(choices=[], error=False, model="text"), report
    else:
        kind, code, _ = ERRORS[status]
        message = f"{code.replace('_', ' ')} (request id: {request_id})"
        assert json.loads(body) == {"error": dict(message=message, type=kind, code=code, param=None)}, report
    assert seen["gzip_accepted"] and seen["credential_ok"] and seen["stream_accept"] is stream and seen["include_usage"] is stream, report
    assert seen["model"] == "text" and seen["protocol"] == "HTTP/1.1", report
    assert data["request_id"] == request_id and data["is_stream"] is stream and data["model"] == "aits-text", report
    assert data["status"] == ("succeeded" if status == 200 else "failed"), report
    assert data["http_status"] == status and data["error_code"] == code, report
    assert data["attempt_count"] == len(data["attempts"]) == seen["calls"] == 1, report
    attempt = data["attempts"][0]
    assert attempt["outcome"] == outcome and attempt["status_code"] == upstream, report
    assert attempt["started_at"] and attempt["response_header_at"] and attempt["finished_at"], report
    assert attempt["first_event_at"] is None and attempt["usage_status"] == "missing", report
    assert attempt["usage_chunk_count"] == 0, report
    for name in ("prompt_tokens", "completion_tokens", "total_tokens", "usage_detail"):
        assert attempt[name] is None, report
    summary = request_summary(stack, request_id, key, run)
    assert summary["status"] == data["status"] and summary["http_status"] == status, report
    assert summary["outcome"] == outcome and summary.get("error_code") == code, report
    assert summary["is_stream"] is stream and summary["upstream_name"] == "primary", report
    if scenario.endswith("_gzip") and scenario != "c6_drip_gzip" and not scenario.startswith("c9_"):
        assert 0 < seen["wire_bytes"] < 64 * 1024, report
    if outcome == "http_error":
        if scenario in {"c4_empty", "c6_bad_gzip_body", "c6_upgrade", "c6_br_open", "c6_bad_open"}:
            assert summary["error_body_bytes"] == 0, report
        elif scenario.startswith("c6_drip"):
            assert 1 < summary["error_body_bytes"] < 60, report
        elif scenario == "c6_slow":
            assert summary["error_body_bytes"] == 1, report
        elif scenario in {"c6_limit_open", "c6_large", "c6_large_gzip"}:
            assert summary["error_body_bytes"] == 64 * 1024, report
        else:
            assert summary["error_body_bytes"] == seen["wire_bytes"] > 0, report
    else:
        assert "error_body_bytes" not in summary, report
    return elapsed


def both_clients(*args, **kwargs):
    check(*args, **kwargs)
    check(*args, **kwargs, sdk=True)


@BOTH
@pytest.mark.parametrize("scenario,upstream,status", [
    ("c1_400", 400, 400), ("c1_422", 422, 422), ("c2_401", 401, 502), ("c2_403", 403, 502),
    ("c4_404", 404, 502), ("c4_418", 418, 502), ("c4_500", 500, 502), ("c4_503", 503, 502),
    ("c4_empty", 500, 502), ("c5_408", 408, 504),
])
def test_c1_c2_c4_c5_mapping(stack, key, stream, scenario, upstream, status):
    both_clients(stack, key, scenario, stream, upstream, status)


@BOTH
@pytest.mark.parametrize("case,retry", [
    ("128", "1" * 128), ("129", None), ("4096", None), ("16384", None),
    ("zero", "0"), ("120", "120"), ("121", "121"), ("600", "600"), ("3601", "3601"),
    ("future", "Sun, 06 Nov 2050 08:49:37 GMT"), ("past", "Sun, 06 Nov 1994 08:49:37 GMT"),
    ("long", "00018446744073709551616"), ("obsolete", "Sunday, 06-Nov-94 08:49:37 GMT"),
    ("asctime", "Sun Nov  6 08:49:37 1994"), ("invalid", None), ("fraction", None),
    ("combined", None), ("bad_date", None), ("absent", None), ("duplicate", None),
    ("weekday", None), ("timezone", None), ("empty", None),
])
def test_c3_retry_after(stack, key, stream, case, retry):
    both_clients(stack, key, "c3_" + case, stream, 429, 429, retry=retry)


@BOTH
@pytest.mark.parametrize("scenario", ["c6_large", "c6_large_gzip", "c6_bad_gzip_body"])
def test_c6_limit(stack, key, stream, scenario):
    both_clients(stack, key, scenario, stream, 500)


@BOTH
def test_c6_upgrade(stack, key, stream):
    both_clients(stack, key, "c6_upgrade", stream, 101)


@BOTH
@pytest.mark.parametrize("scenario", ["c6_slow", "c6_drip", "c6_drip_gzip", "c6_limit_open"])
def test_c6_slow(stack, key, stream, scenario):
    check(stack, key, scenario, stream, 500)
    # 早于上游发头就开始计时，得到保守上界。不混用宿主和容器时钟。
    times = [check(stack, key, scenario, stream, 500) for _ in range(5)]
    print(scenario, stream, [round(t * 1000, 1) for t in times])
    if scenario == "c6_limit_open":
        assert max(times) < 0.5
    else:
        assert all(0.45 <= t <= 0.5 + 0.25 for t in times)
    check(stack, key, scenario, stream, 500, sdk=True)


@pytest.mark.parametrize("scenario,upstream", [("c7_json", 200), ("c7_created", 201), ("c7_empty", 204),
                                               ("c7_double_gzip", 200)])
def test_c7_stream(stack, key, scenario, upstream):
    both_clients(stack, key, scenario, True, upstream, outcome="invalid_response")


@pytest.mark.parametrize("case", ["empty", "array", "error", "missing", "choices", "utf8", "malformed",
                                  "media", "duplicate", "encoding", "created", "over", "over_gzip",
                                  "bad_header", "checksum_gzip", "deflate_gzip", "short_header", "short_gzip",
                                  "no_tail_gzip", "double_gzip", "combined_gzip"])
def test_c8_invalid_response(stack, key, case):
    both_clients(stack, key, "c8_" + case, False, 201 if case == "created" else 200, outcome="invalid_response")


@pytest.mark.parametrize("scenario", ["c8_exact", "c8_exact_gzip"])
def test_c8_exact_limit(stack, key, scenario):
    check(stack, key, scenario, False, 200, 200, "completed")


@pytest.mark.parametrize("scenario", ["c9_length", "c9_chunked", "c9_length_gzip", "c9_chunked_gzip"])
def test_c9_incomplete(stack, key, scenario):
    both_clients(stack, key, scenario, False, 200, outcome="connection_error")

@pytest.mark.parametrize("sdk", [False, True], ids=["http", "sdk"])
def test_c7_gzip_stream_control(stack, key, sdk):
    run = uuid4().hex
    params = dict(model="aits-text", stream=True, stream_options={"include_usage": True},
                  messages=command(run, "c7_stream_gzip"))
    if sdk:
        with openai.OpenAI(base_url="http://127.0.0.1:18080/v1", api_key=key, max_retries=0, timeout=10) as client:
            with client.chat.completions.create(**params) as stream:
                request_id = stream.response.headers["x-request-id"]
                assert [c.choices[0].delta.content for c in stream] == ["ok"], request_id
    else:
        status, headers, body, _ = raw_request(key, params)
        fields = {name.lower(): value for name, value in headers}
        request_id = fields["x-request-id"]
        assert status == 200 and fields["content-type"] == "text/event-stream", request_id
        assert "content-encoding" not in fields and "private-marker" not in str(fields), request_id
        event, done, tail = body.split(b"\n\n")
        assert event.startswith(b"data: ") and done == b"data: [DONE]" and not tail, request_id
        assert json.loads(event[6:])["choices"][0]["delta"]["content"] == "ok", request_id
    data, _ = lookup(stack, request_id, wait=sdk)
    seen = control("/runs/" + run)
    report = request_id, seen, data
    assert seen["gzip_accepted"] and seen["stream_accept"] and seen["include_usage"], report
    assert seen["calls"] == data["attempt_count"] == 1 and data["status"] == "succeeded", report
    attempt = data["attempts"][0]
    assert attempt["outcome"] == "completed" and attempt["usage_status"] == "missing", report
    assert request_summary(stack, request_id, key, run)["http_status"] == 200, report


@pytest.mark.parametrize("scenario,stream,upstream", [
    ("c6_br_open", False, 500), ("c6_br_open", True, 500),
    ("c6_bad_open", False, 500), ("c6_bad_open", True, 500),
    ("c7_media_open", True, 200), ("c8_over_open", False, 200),
])
def test_c6_c7_c8_early_close(stack, key, scenario, stream, upstream):
    outcome = "http_error" if upstream == 500 else "invalid_response"
    check(stack, key, scenario, stream, upstream, outcome=outcome)
    times = [check(stack, key, scenario, stream, upstream, outcome=outcome) for _ in range(5)]
    print(scenario, stream, [round(t * 1000, 1) for t in times])
    assert max(times) < 0.5
    check(stack, key, scenario, stream, upstream, outcome=outcome, sdk=True)
