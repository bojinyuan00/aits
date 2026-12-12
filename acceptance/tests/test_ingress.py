"""03 串行核对客户端响应、网关请求记录和假上游的全局计数。"""

from contextlib import closing
from http.client import HTTPConnection
import json
import socket
import time
from urllib.parse import quote
from uuid import uuid4

from openai import NotFoundError, OpenAI
import pytest

from harness.relay import calls, check_log, command, control, lookup


PATH = "/v1/chat/completions"
LIMIT = 10 << 20
NGINX = 18080
GATEWAY = 18081


def request(key, body, *, port=NGINX, path=PATH, method="POST", media="application/json",
            stall=False, slow=False, leave_incomplete=False, chunked_stall=False):
    headers = {"X-Request-Id": "ignored-marker"}
    if key:
        headers["Authorization"] = "Bearer " + key
    if media:
        headers["Content-Type"] = media
    with closing(HTTPConnection("127.0.0.1", port, timeout=10)) as conn:
        if chunked_stall:
            headers["Transfer-Encoding"] = "chunked"
            conn.request(method, path, b"1\r\n{\r\n", headers)
        elif stall or slow:
            headers["Content-Length"] = str(len(body))
            conn.request(method, path, body[:1], headers)
            if slow:
                # 总时长超过空闲时限，每次写入的间隔都短于时限。
                time.sleep(1.25)
                conn.send(body[1:4])
                time.sleep(1.25)
                conn.send(body[4:])
        else:
            conn.request(method, quote(path, safe="/?"), body, headers)
        response = conn.getresponse()
        payload = response.read()
        if leave_incomplete:
            # 持续到原生读体超时之后，检查只收到一次 408，且不会转发。
            assert conn.sock is not None
            assert conn.sock.recv(1) == b""
        elif stall and port == NGINX and conn.sock is not None:
            # 即使客户端在 408 后补齐请求体，也不能触发转发。
            try:
                conn.sock.sendall(body[1:])
            except OSError:
                pass
        assert response.headers.get_content_type() == "application/json"
        return response.status, response.headers, json.loads(payload)


def rows(stack):
    return int(stack.query("SELECT count(*) FROM gateway_requests"))


def rejected(stack, key, body, status, code, *, edge=False, **options):
    count = rows(stack)
    before = calls()
    start = time.monotonic()
    actual, headers, payload = request(key, body, **options)
    elapsed = time.monotonic() - start
    assert actual == status
    assert calls() == before
    assert rows(stack) == count + int(not edge)
    error = payload["error"]
    assert set(payload) == {"error"} and set(error) == {"type", "code", "param", "message"}
    assert error["type"] == "invalid_request_error" and error["code"] == code
    assert error["param"] is None and error["message"] and "ignored-marker" not in error["message"]
    if edge:
        assert "x-request-id" not in headers and "req_" not in error["message"]
        return None, elapsed
    if status == 405:
        assert headers.get_all("Allow") == ["POST"]
    request_id = headers["x-request-id"]
    assert headers.get_all("x-request-id") == [request_id]
    assert request_id in error["message"]
    data, _ = lookup(stack, request_id)
    assert data["request_id"] == request_id and data["status"] == "rejected"
    assert data["error_code"] == code and data["http_status"] == status
    assert data["attempt_count"] == 0 and data["attempts"] == [] and data["finished_at"]
    assert data["endpoint"] == options.get("path", PATH).split("?")[0][:256]
    check_log(stack, request_id, key, None, status)
    return data, elapsed


def valid(run, size=None):
    body = json.dumps({"model": "aits-text", "messages": command(run, "a1"), "padding": ""}).encode()
    if size:
        body = body[:-2] + b"x" * (size - len(body)) + body[-2:]
        assert len(body) == size
    return body


def forwarded(stack, key, run, body, **options):
    before = calls()
    status, headers, payload = request(key, body, **options)
    assert status == 200 and payload["model"] == "text"
    data, _ = lookup(stack, headers["x-request-id"])
    assert data["status"] == "succeeded" and data["attempt_count"] == 1
    seen = control("/runs/" + run)
    assert seen["calls"] == calls() - before == 1
    assert seen["model"] == "text"
    return seen


@pytest.mark.parametrize("body", [b'{"model":', b'{"model":"aits-text","messages":["\xff"]}',
                                   b'{}{}', b'[]', b'null', b''])
def test_b4_bad_json(stack, key, body):
    rejected(stack, key, body, 400, "invalid_request")


@pytest.mark.parametrize("fields", [
    '"messages":[1]', '"model":"","messages":[1]', '"model":null,"messages":[1]',
    '"model":1,"messages":[1]', '"model":"aits-text","messages":[1],"stream":"false"',
    '"model":"aits-text","messages":[1],"stream":null', '"model":"aits-text"',
    '"model":"aits-text","messages":[]', '"model":"aits-text","messages":{}',
    '"model":"aits-text","messages":[1],"model":"other"',
    r'"model":"aits-text","messages":[1],"mod\u0065l":"aits-text"',
    '"model":"aits-text","messages":[1],"stream":false,"stream":false',
    '"model":"aits-text","messages":[1],"messages":[]',
])
def test_b5_invalid_fields(stack, key, fields):
    rejected(stack, key, ("{" + fields + "}").encode(), 400, "invalid_request")


def test_b5_last_value_forwarded(stack, key):
    run = uuid4().hex
    body = ('{"model":"aits-text","messages":[],"extension":false,"messages":'
            + json.dumps(command(run, "a1")) + ',"extension":9007199254740993}').encode()
    seen = forwarded(stack, key, run, body, media="Application/JSON; charset=utf-8")
    assert seen["extension"] == 9007199254740993


@pytest.mark.parametrize("model", ["not-open", "aits-text\x00"])
def test_b6_unknown_model(stack, key, model):
    body = json.dumps({"model": model, "messages": [None]}).encode()
    data, _ = rejected(stack, key, body, 404, "model_not_found")
    assert data["model"] == model.replace("\x00", "�") and data["is_stream"] is False


def test_b6_sdk(stack, key):
    before = calls()
    with OpenAI(base_url="http://127.0.0.1:18080/v1", api_key=key, max_retries=0) as sdk:
        with pytest.raises(NotFoundError) as error:
            sdk.chat.completions.create(model="not-open", messages=command(uuid4().hex, "a1"))
    assert error.value.code == "model_not_found" and calls() == before
    data, _ = lookup(stack, error.value.request_id)
    assert data["status"] == "rejected" and data["attempt_count"] == 0


@pytest.mark.parametrize("path,method,media,status,code", [
    ("/v1/不存在?private-marker", "GET", "text/plain", 404, "route_not_found"),
    (PATH + "/", "POST", None, 404, "route_not_found"),
    ("/v1/Chat/Completions", "POST", None, 404, "route_not_found"),
    ("/v1/" + "a" * 270, "POST", None, 404, "route_not_found"),
    (PATH, "GET", "text/plain", 405, "method_not_allowed"),
    (PATH, "POST", "text/plain", 415, "unsupported_media_type"),
    (PATH, "POST", None, 415, "unsupported_media_type"),
])
def test_b7_routing_before_auth(stack, path, method, media, status, code):
    data, _ = rejected(stack, None, b"bad", status, code, path=path, method=method, media=media)
    assert data["model"] is None and data["is_stream"] is None


@pytest.mark.parametrize("path,method,status", [("/missing", "GET", 404), ("/healthz", "POST", 405)])
def test_non_model_route(stack, path, method, status):
    count, before = rows(stack), calls()
    with closing(HTTPConnection("127.0.0.1", GATEWAY, timeout=5)) as conn:
        conn.request(method, path)
        response = conn.getresponse()
        response.read()
        assert response.status == status and "x-request-id" not in response.headers
    assert rows(stack) == count and calls() == before


@pytest.mark.parametrize("chunked", [False, True])
def test_b8_nginx_size(stack, key, chunked):
    body = valid(uuid4().hex, LIMIT + 1)
    chunks = (body[i:i + 65536] for i in range(0, len(body), 65536))
    rejected(stack, key, chunks if chunked else body, 413, "request_too_large", edge=True)


def test_b9_gateway_size(stack, key):
    run = uuid4().hex
    forwarded(stack, key, run, valid(run, LIMIT), port=GATEWAY)
    rejected(stack, key, valid(uuid4().hex, LIMIT + 1), 413, "request_too_large", port=GATEWAY)


def test_b8_nginx_exact_limit(stack, key):
    run = uuid4().hex
    forwarded(stack, key, run, valid(run, LIMIT))


@pytest.mark.parametrize("port,seconds", [(NGINX, 2), (GATEWAY, 3)], ids=["b13", "b14"])
def test_b13_b14_stalled_upload(stack, key, port, seconds):
    for i in range(6):
        _, elapsed = rejected(stack, key, valid(uuid4().hex), 408, "request_timeout",
                              port=port, edge=port == NGINX, stall=True)
        if i:
            print(f"port={port} stall_ms={elapsed*1000:.1f}")
            assert seconds <= elapsed < seconds + 2


def test_gateway_cancel_before_commit(stack, key):
    # 直连读体边界。客户端只关闭写端，仍然能观察到框架是否补发了空的 200。
    before = calls()
    count = rows(stack)
    offset = len(stack.logs("gateway").splitlines())
    with closing(HTTPConnection("127.0.0.1", GATEWAY, timeout=5)) as conn:
        conn.request("POST", PATH, b"{", {"Content-Type": "application/json",
                     "Content-Length": "10", "Authorization": "Bearer " + key})
        conn.sock.shutdown(socket.SHUT_WR)
        assert conn.sock.recv(1024) == b""
    assert calls() == before and rows(stack) == count
    entries = [json.loads(line) for line in stack.logs("gateway").splitlines()[offset:]]
    summaries = [entry for entry in entries if entry.get("msg") == "request finished"]
    assert len(summaries) == 1
    assert summaries[0]["status"] == "cancelled" and summaries[0]["error_code"] == "client_cancelled"
    assert "http_status" not in summaries[0]


def test_b13_upload_with_progress(stack, key):
    run = uuid4().hex
    forwarded(stack, key, run, valid(run), slow=True)


def test_b13_no_more_bytes(stack, key):
    rejected(stack, key, valid(uuid4().hex), 408, "request_timeout",
             edge=True, stall=True, leave_incomplete=True)


def test_b13_chunked_stall(stack, key):
    rejected(stack, key, b"", 408, "request_timeout", edge=True, chunked_stall=True)
