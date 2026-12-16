"""04 经 Nginx 核对 SSE 字节、SDK 迭代、上游连接与唯一终态。"""

from contextlib import contextmanager
from http.client import HTTPConnection
import json
import socket
import time
from uuid import uuid4

from openai import APIError, OpenAI
import pytest

from harness.relay import command, control, lookup, request_summary


EXTENSION = {"marker": "stream-extension-marker", "values": [None, True, 9007199254740993]}


def params(run, scenario):
    return dict(model="aits-text", stream=True, stream_options={"include_usage": True},
                messages=command(run, scenario))


@contextmanager
def raw(key, run, scenario):
    conn = HTTPConnection("127.0.0.1", 18080, timeout=10)
    try:
        conn.connect()
        if scenario == "pressure":
            conn.sock.setsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF, 8192)
        conn.request("POST", "/v1/chat/completions", json.dumps({**params(run, scenario), "extension": EXTENSION}),
                     {"Authorization": "Bearer " + key, "Content-Type": "application/json"})
        with conn.getresponse() as response:
            yield response
    finally:
        conn.close()


def verify(stack, key, run, request_id, *, wait=False, outcome="completed", status="succeeded",
           code=None, http_status=200):
    data, end = lookup(stack, request_id, wait)
    assert data["request_id"] == request_id and data["is_stream"] is True
    assert data["model"] == "aits-text" and data["endpoint"] == "/v1/chat/completions"
    assert data["status"] == status and data["error_code"] == code and data["http_status"] == http_status
    assert data["attempt_count"] == len(data["attempts"]) == 1
    attempt = data["attempts"][0]
    assert attempt["outcome"] == outcome and attempt["finished_at"] and attempt["response_header_at"]
    if http_status == 200:
        assert attempt["first_event_at"] and attempt["status_code"] == 200
    if status == "succeeded":
        assert attempt["usage_status"] == "upstream_reported" and attempt["usage_chunk_count"] == 1
        assert [attempt[k] for k in ("prompt_tokens", "completion_tokens", "total_tokens")] == [7, 0, 7]
        assert attempt["usage_detail"] == {"prompt_tokens_details": {"cached_tokens": 0},
                                           "completion_tokens_details": {"reasoning_tokens": 2}}
    else:
        assert attempt["usage_status"] == "missing" and attempt["usage_chunk_count"] == 0
    seen = control("/runs/" + run)
    assert seen["calls"] == 1 and seen["model"] == "text" and seen["include_usage"] and seen["stream_accept"]
    assert seen["credential_ok"] and seen["protocol"] == "HTTP/1.1"
    assert seen["extension"] == EXTENSION
    summary = request_summary(stack, request_id, key, run)
    assert summary["upstream_name"] == "primary" and summary["elapsed_ms"] >= 0
    assert summary["status"] == status and summary["outcome"] == outcome and summary.get("error_code") == code
    assert summary["is_stream"] is True and summary["http_status"] == http_status
    return end, summary


@pytest.mark.parametrize("scenario", ["a2", "a3", "d13"])
def test_a2_a3_d13_sdk(stack, key, scenario):
    with OpenAI(base_url="http://127.0.0.1:18080/v1", api_key=key, max_retries=0, timeout=10) as sdk:
        for i in range(6):
            run = uuid4().hex
            start = time.monotonic()
            with sdk.chat.completions.create(**params(run, scenario), extra_body={"extension": EXTENSION}) as stream:
                header = time.monotonic()
                request_id = stream.response.headers["x-request-id"]
                first = next(stream)
                arrival = time.monotonic()
                rest = list(stream)
                ended = time.monotonic()
            terminal, _ = verify(stack, key, run, request_id, wait=True)
            assert all(chunk.model == "text" for chunk in [first, *rest])
            assert first.choices[0].delta.content == "你" and first.usage is None
            assert len(rest) == 2 and rest[0].choices[0].delta.content == "好"
            assert rest[1].choices == [] and rest[1].usage.total_tokens == 7
            if i:
                print(f"{scenario} header_ms={(header-start)*1000:.1f} first_ms={(arrival-start)*1000:.1f} "
                      f"terminal_ms={(terminal-ended)*1000:.1f}")
                assert terminal - ended < 2
                if scenario == "a3":
                    assert arrival - start <= 0.5 and ended - start >= 3


@pytest.mark.parametrize("scenario", ["a2", "d11", "d13"])
def test_a2_d11_d13_raw(stack, key, scenario):
    run = uuid4().hex
    start = time.monotonic()
    with raw(key, run, scenario) as response:
        assert response.status == 200 and response.chunked
        assert response.headers.get_content_type() == "text/event-stream"
        assert response.headers["cache-control"] == "no-cache"
        assert "x-accel-buffering" not in response.headers
        body = response.read()
        elapsed = time.monotonic() - start
        verify(stack, key, run, response.headers["x-request-id"])
    if scenario == "d11":
        assert elapsed < 4 and control("/runs/" + run)["cancelled"]
    if scenario == "d13":
        assert body.startswith(b": keepalive\n\n")
        body = body.removeprefix(b": keepalive\n\n")
    frames = body.split(b"\n\n")
    assert len(frames) == 5 and frames[-2:] == [b"data: [DONE]", b""]
    assert all(frame.startswith(b"data: ") and b"\n" not in frame for frame in frames[:3])
    chunks = [json.loads(frame[6:]) for frame in frames[:3]]
    assert all(chunk["model"] == "text" for chunk in chunks)
    assert [v["choices"][0]["delta"]["content"] for v in chunks[:2]] == ["你", "好"]
    assert chunks[2]["usage"]["total_tokens"] == 7


def test_headers_before_first_event(stack, key):
    run = uuid4().hex
    with raw(key, run, "headers_first") as response:
        assert response.status == 200 and control("/runs/" + run)["waiting"]
        assert response.read().endswith(b"data: [DONE]\n\n")
        verify(stack, key, run, response.headers["x-request-id"])


@pytest.mark.parametrize("scenario", ["wrong_status", "wrong_type"])
def test_stream_before_commit(stack, key, scenario):
    run = uuid4().hex
    with raw(key, run, scenario) as response:
        assert response.status == 502
        assert json.loads(response.read())["error"]["code"] == "upstream_error"
        verify(stack, key, run, response.headers["x-request-id"], status="failed",
               outcome="invalid_response", code="upstream_error", http_status=502)


@pytest.mark.parametrize("scenario,code", [("bad_event", "upstream_error"), ("partial", "stream_interrupted")])
def test_stream_after_commit(stack, key, scenario, code):
    run = uuid4().hex
    with raw(key, run, scenario) as response:
        request_id = response.headers["x-request-id"]
        data = response.read()
        frames = data.split(b"\n\n")
        assert len(frames) == 3 and not frames[-1] and b"private" not in data and b"[DONE]" not in data
        error = json.loads(frames[1].removeprefix(b"data: "))["error"]
        assert error["code"] == code and request_id in error["message"]
        verify(stack, key, run, request_id, status="failed", outcome="stream_interrupted", code=code)
    run = uuid4().hex
    with OpenAI(base_url="http://127.0.0.1:18080/v1", api_key=key, max_retries=0, timeout=10) as sdk:
        with sdk.chat.completions.create(**params(run, scenario), extra_body={"extension": EXTENSION}) as stream:
            request_id = stream.response.headers["x-request-id"]
            with pytest.raises(APIError) as caught:
                list(stream)
            assert code in str(caught.value.body) and request_id in str(caught.value)
    verify(stack, key, run, request_id, wait=True, status="failed", outcome="stream_interrupted", code=code)


@pytest.mark.parametrize("disconnect", [True, False], ids=["disconnect", "slow"])
def test_real_write_error(stack, key, disconnect):
    code = "client_cancelled" if disconnect else "client_write_timeout"
    for i in range(6):
        run = uuid4().hex
        with raw(key, run, "pressure") as response:
            request_id = response.headers["x-request-id"]
            assert response.readline().startswith(b"data: ")
            time.sleep(0.8 if disconnect else 3.5)
            if not disconnect:
                assert control("/runs/" + run)["cancelled"]
        _, summary = verify(stack, key, run, request_id, wait=True, status="cancelled", outcome="cancelled", code=code)
        assert summary["write_stage"] in ("write", "flush") and summary["write_failure"] == code
        if i:
            print(code, summary["write_stage"], summary["elapsed_ms"])
