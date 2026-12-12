"""05 每例分两次请求。原始 HTTP 核对字段形态和数值，SDK 核对文本和正常结束。

SDK 可能把缺失与 null 都映射为 None，也可能转换坏值，因此不以 SDK 模型判断原始用量类型。
"""

from http.client import HTTPConnection
import json
from uuid import uuid4

from openai import OpenAI
import pytest

from harness.relay import command, control, lookup, request_summary


pytestmark = pytest.mark.parametrize("client", ["http", "sdk"])

LARGE = 2**53 + 1
MAX_INT = 2**63 - 1
MISSING = (None, None, None)
FIRST_DETAIL = {"prompt_tokens_details": {"cached_tokens": 1}}
FIRST = {"prompt_tokens": 3, "completion_tokens": 2, "total_tokens": 5, **FIRST_DETAIL}
LAST_DETAIL = {"completion_tokens_details": {"reasoning_tokens": 0}}
LAST = {"prompt_tokens": 6, "completion_tokens": 4, "total_tokens": 10, **LAST_DETAIL}
ALL_BAD = {"prompt_tokens": -1, "completion_tokens": "2", "total_tokens": 1.5,
           "prompt_tokens_details": {"cached_tokens": 99}}


def check_response(body, scenario, stream, expected, report):
    if stream:
        frames = body.split(b"\n\n")
        assert frames[-2:] == [b"data: [DONE]", b""], report
        assert len(frames) == 4 + len(expected), report
        assert all(f.startswith(b"data: ") for f in frames[:-2]), report
        chunks = [json.loads(f[6:]) for f in frames[:-2]]
        assert all(c["model"] == "text" for c in chunks), report
        assert [c["choices"][0]["delta"]["content"] for c in chunks[:2]] == ["你", "好"], report
        assert chunks[1]["choices"][0]["finish_reason"] == "stop", report
        for chunk in chunks[:2]:
            if scenario == "a5":
                assert "usage" not in chunk, report
            else:
                assert chunk["usage"] is None, report
        assert all(c["choices"] == [] for c in chunks[2:]), report
        actual = [c["usage"] for c in chunks[2:]]
        if scenario.startswith("a10_"):
            for frame, usage in zip(frames[2:-2], expected, strict=True):
                packet = dict(id="fake-stream", model="text", object="chat.completion.chunk",
                              created=1, choices=[], usage=usage)
                assert frame == b"data: " + json.dumps(packet, separators=(",", ":")).encode(), report
    else:
        data = json.loads(body)
        assert data["model"] == "text" and data["choices"][0]["message"]["content"] == "synthetic answer", report
        actual = [data["usage"]]
    # Python 的相等比较会把 False、0.0 和 0 视为相等。
    assert json.dumps(actual, sort_keys=True) == json.dumps(expected, sort_keys=True), report
    if scenario == "a11_exponent":
        assert b'"completion_tokens":1e2' in body, report


def raw_request(stack, key, run, params):
    conn = HTTPConnection("127.0.0.1", 18080, timeout=10)
    try:
        conn.request("POST", "/v1/chat/completions", json.dumps(params),
                     {"Authorization": "Bearer " + key, "Content-Type": "application/json"})
        with conn.getresponse() as response:
            request_id = response.headers.get("x-request-id")
            body = response.read()
            if response.status != 200 or not request_id:
                pytest.fail(f"HTTP {response.status}, request_id={request_id}, upstream={control('/runs/' + run)}")
            assert response.chunked, request_id
            media = "text/event-stream" if params["stream"] else "application/json"
            assert response.headers.get_content_type() == media, request_id
            data, _ = lookup(stack, request_id)
            return request_id, data, body
    finally:
        conn.close()


def sdk_request(stack, key, params, expected):
    with OpenAI(base_url="http://127.0.0.1:18080/v1", api_key=key, max_retries=0, timeout=10) as sdk:
        result = sdk.chat.completions.create(**params)
        if params["stream"]:
            with result as stream:
                request_id = stream.response.headers["x-request-id"]
                chunks = list(stream)
            assert len(chunks) == 2 + len(expected), request_id
            assert all(c.model == "text" for c in chunks), request_id
            assert [c.choices[0].delta.content for c in chunks[:2]] == ["你", "好"], request_id
            assert chunks[1].choices[0].finish_reason == "stop", request_id
            assert all(c.choices == [] for c in chunks[2:]), request_id
        else:
            request_id = result._request_id
            assert result.model == "text" and result.choices[0].message.content == "synthetic answer", request_id
            assert result.choices[0].finish_reason == "stop", request_id
    assert request_id
    data, _ = lookup(stack, request_id, wait=True)
    return request_id, data


def verify(stack, key, client, scenario, stream, expected, tokens, count, detail=None):
    run = uuid4().hex
    params = dict(model="aits-text", messages=command(run, scenario), stream=stream)
    if stream:
        params["stream_options"] = {"include_usage": True}
    if client == "http":
        request_id, data, body = raw_request(stack, key, run, params)
    else:
        request_id, data = sdk_request(stack, key, params, expected)
    seen = control("/runs/" + run)
    report = request_id, seen, data
    if client == "http":
        check_response(body, scenario, stream, expected, report)
    assert seen["model"] == "text" and seen["credential_ok"] and seen["include_usage"] is stream, report
    assert seen["stream_accept"] is stream, report
    assert data["request_id"] == request_id and data["model"] == "aits-text" and data["is_stream"] is stream, report
    assert data["status"] == "succeeded" and data["http_status"] == 200 and data["error_code"] is None, report
    assert data["attempt_count"] == len(data["attempts"]) == seen["calls"] == 1, report
    attempt = data["attempts"][0]
    assert attempt["outcome"] == "completed" and attempt["status_code"] == 200, report
    assert attempt["started_at"] and attempt["response_header_at"] and attempt["finished_at"], report
    if stream:
        assert attempt["first_event_at"], report
    else:
        assert attempt["first_event_at"] is None, report
    assert attempt["usage_status"] == ("upstream_reported" if count else "missing"), report
    assert type(attempt["usage_chunk_count"]) is int and attempt["usage_chunk_count"] == count, report
    for field, value in zip(("prompt_tokens", "completion_tokens", "total_tokens"), tokens, strict=True):
        assert type(attempt[field]) is type(value) and attempt[field] == value, report
    assert json.dumps(attempt["usage_detail"], sort_keys=True) == json.dumps(detail, sort_keys=True), report
    summary = request_summary(stack, request_id, key, run)
    assert summary["http_status"] == 200 and summary["upstream_name"] == "primary", report
    assert "error_code" not in summary and summary["elapsed_ms"] >= 0, report
    assert summary["is_stream"] is stream and summary["status"] == "succeeded", report
    assert summary["outcome"] == "completed", report


@pytest.mark.parametrize("scenario", ["a5", "a6"])
def test_a5_a6_missing(stack, key, client, scenario):
    verify(stack, key, client, scenario, True, [], MISSING, 0)


def test_a6_nonstream_null(stack, key, client):
    verify(stack, key, client, "a6_nonstream", False, [None], MISSING, 0)


@pytest.mark.parametrize("stream", [False, True], ids=["json", "sse"])
@pytest.mark.parametrize("scenario,usage,tokens", [
    ("a8", {"prompt_tokens": 7, "completion_tokens": 0, "total_tokens": 7}, (7, 0, 7)),
    ("a9", {"prompt_tokens": 7}, (7, None, None)),
])
def test_a8_a9_zero_and_absent(stack, key, client, stream, scenario, usage, tokens):
    verify(stack, key, client, scenario, stream, [usage], tokens, 1)


@pytest.mark.parametrize("stream", [False, True], ids=["json", "sse"])
@pytest.mark.parametrize("scenario,bad", [
    ("a11_negative", -1), ("a11_string", "2"), ("a11_fraction", 1.5),
    ("a11_exponent", 1e2), ("a11_overflow", MAX_INT + 1), ("a11_null", None),
])
def test_a11_bad_field(stack, key, client, stream, scenario, bad):
    usage = {"prompt_tokens": LARGE, "completion_tokens": bad, "total_tokens": MAX_INT}
    verify(stack, key, client, scenario, stream, [usage], (LARGE, None, MAX_INT), 1)


@pytest.mark.parametrize("stream", [False, True], ids=["json", "sse"])
def test_a11_all_bad(stack, key, client, stream):
    verify(stack, key, client, "a11_all_bad", stream, [ALL_BAD], MISSING, 0)


@pytest.mark.parametrize("scenario,usages,tokens,count,detail", [
    ("a10_same", [FIRST, FIRST], (3, 2, 5), 2, FIRST_DETAIL),
    ("a10_increasing", [FIRST, LAST], (6, 4, 10), 2, LAST_DETAIL),
    ("a12", [FIRST, {"total_tokens": 9}], (None, None, 9), 2, None),
    ("a13", [FIRST, {}, ALL_BAD], (3, 2, 5), 1, FIRST_DETAIL),
])
def test_a10_a12_a13_last_valid(stack, key, client, scenario, usages, tokens, count, detail):
    verify(stack, key, client, scenario, True, usages, tokens, count, detail)
