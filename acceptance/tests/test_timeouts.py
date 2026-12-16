"""07 每组普通 HTTP 先预热再连续五次。SDK 独立重放，D15 全程独占验收环境。"""

from concurrent.futures import ThreadPoolExecutor
from contextlib import closing, nullcontext
from dataclasses import dataclass, field
from http.client import HTTPConnection
import json
import re
from time import monotonic, sleep
from uuid import uuid4

import openai
import pytest

from harness.compose import Compose, ROOT, read_budget, validate
from harness.relay import calls, command, control, lookup, request_summary


# 起点为发请求前，空闲用例从首帧或已提交的头算。额外 250ms 覆盖本机往返与写库。
LIMITS = {"a4": 17, "d1": 2, "d2": 3, "d2_late": 3, "d3a": .75, "d3b": 0,
          "d4": 4, "d5": 24, "d14": 4, "d15": .75, "d16": 4}
PHASE = {"d1": "stream_header", "d2": "non_stream", "d4": "stream_idle",
         "d5": "stream_max", "d14": "stream_idle", "d16": "stream_idle"}
NON_STREAM = {"d2", "d2_late", "d3a_json", "d3b_json"}
SSE = {"a4", "d4", "d5", "d14", "d16"}


@dataclass
class Sample:
    case: str
    run: str = field(default_factory=lambda: uuid4().hex)
    start: float = 0
    header: float = 0
    end: float = 0
    terminal: float = 0
    arrivals: list = field(default_factory=list)
    request_id: str | None = None
    data: dict = field(default_factory=dict)
    previous: set | None = None
    tls: dict | None = None
    closed: float | None = None
    waiting: float | None = None
    stream: bool = True

    def lookup(self, stack, wait):
        # 与查验命令并行，独立执行关闭观察的一秒上限。D15 在入口探测后逐次取差集。
        with ThreadPoolExecutor(max_workers=1) as pool:
            watch = None
            if self.case == "d3a":
                watch = pool.submit(wait_tls_close, self.tls, self.end + 1)
            elif self.case not in {"d3b", "a4"}:
                watch = pool.submit(wait_signal, self.run, "cancelled", self.end + 1)
            if self.case == "d15":
                assert self.request_id is None
                current = ids(stack)
                assert self.previous < current and len(current - self.previous) == 1
                self.request_id, = current - self.previous
            self.data, self.terminal = lookup(stack, self.request_id, wait or self.case == "d15")
            if watch:
                self.closed = watch.result()

    def error(self):
        codes = {"d2_late": "upstream_error", "d3b": "upstream_error", "d15": "gateway_timeout"}
        code = codes.get(self.case, "upstream_timeout")
        msg = code.replace("_", " ")
        if self.case != "d15":
            msg += f" (request id: {self.request_id})"
        return dict(message=msg, code=code, param=None, type="server_error")

    def check_headers(self, status, headers):
        expected = 200 if self.case in SSE else 502 if self.case in {"d3b", "d2_late"} else 504
        assert status == expected
        assert headers.get("content-type") == ("text/event-stream" if expected == 200 else "application/json")
        assert headers.get("x-should-retry") == ("false" if expected == 504 else None)
        assert ("x-request-id" in headers) == (self.case != "d15")
        assert headers.get("x-request-id") == self.request_id
        allowed = {"server", "connection", "date", "content-length", "transfer-encoding",
                   "content-type", "x-request-id", "x-should-retry"}
        if expected == 200:
            allowed.add("cache-control")
        assert {k.lower() for k in headers} <= allowed
        assert "private-marker" not in str(headers)
        if self.case != "d15":
            assert self.request_id and self.request_id.startswith("req_")
        if hasattr(headers, "get_all"):
            for name in ("x-request-id", "x-should-retry", "content-type", "cache-control"):
                assert len(headers.get_all(name, [])) <= 1
        if expected == 200:
            assert headers["cache-control"] == "no-cache"


def check_frames(sample, frames):
    case = sample.case
    if case == "a4":
        assert frames[1:-2] == [b": keep-alive"] * 17
        assert frames[-1] == b"data: [DONE]"
        usage = json.loads(frames[-2].removeprefix(b"data: "))
        assert usage["choices"] == [] and usage["usage"]["total_tokens"] == 7
        frames = frames[:1]
    else:
        assert frames[-1].startswith(b"data: ")
        assert json.loads(frames[-1][6:]) == {"error": sample.error()}
        frames = frames[:-1]
    if case == "d5":
        assert len(frames) >= 44
    else:
        assert len(frames) == int(case != "d16")
    for f in frames:
        assert f.startswith(b"data: ")
        chunk = json.loads(f[6:])
        assert chunk["model"] == "text" and chunk["choices"][0]["delta"]["content"] == "你"


def http_request(stack, key, params, sample):
    with closing(HTTPConnection("127.0.0.1", 18080, timeout=10)) as conn:
        sample.start = monotonic()
        conn.request("POST", "/v1/chat/completions", json.dumps(params),
                     {"Authorization": "Bearer " + key, "Content-Type": "application/json"})
        with conn.getresponse() as response:
            sample.header = monotonic()
            sample.request_id = response.headers.get("x-request-id")
            sample.check_headers(response.status, response.headers)
            if sample.case in SSE:
                assert response.chunked
                frames = []
                while line := response.readline():
                    assert line.endswith(b"\n") and response.readline() == b"\n"
                    sample.arrivals.append(monotonic())
                    frames.append(line[:-1])
                    assert len(frames) <= 80
            else:
                body = response.read()
            sample.end = monotonic()
            sample.lookup(stack, False)
            if sample.case in SSE:
                check_frames(sample, frames)
            else:
                assert json.loads(body) == {"error": sample.error()}


def sdk_request(stack, client, params, sample):
    sample.start = monotonic()
    if sample.case not in SSE:
        with pytest.raises(openai.InternalServerError) as caught:
            client.chat.completions.create(**params)
        sample.end = monotonic()
        exc = caught.value
        sample.request_id = exc.request_id
        sample.check_headers(exc.status_code, exc.response.headers)
        assert exc.response.json() == {"error": sample.error()}
    else:
        with client.chat.completions.create(**params) as stream:
            sample.header = monotonic()
            sample.request_id = stream.response.headers["x-request-id"]
            sample.check_headers(stream.response.status_code, stream.response.headers)
            chunks = []
            if sample.case == "a4":
                chunks = list(stream)
                sample.end = monotonic()
                assert len(chunks) == 2 and chunks.pop().usage.total_tokens == 7
            else:
                with pytest.raises(openai.APIError) as caught:
                    for chunk in stream:
                        chunks.append(chunk)
                sample.end = monotonic()
                assert type(caught.value) is openai.APIError
                assert caught.value.body == sample.error()
            assert all(c.choices[0].delta.content == "你" for c in chunks)
            if sample.case == "d5":
                assert len(chunks) >= 44
            else:
                assert len(chunks) == int(sample.case != "d16")
    sample.lookup(stack, True)


def wait_signal(run, name, deadline):
    while True:
        seen = control("/runs/" + run)
        now = monotonic()
        assert now <= deadline, (name, seen)
        if seen[name]:
            return now
        sleep(.05)


def wait_tls_close(before, deadline):
    while True:
        after = control("/tls")
        now = monotonic()
        assert now <= deadline, (before, after)
        if after["closed"] > before["closed"]:
            return now
        sleep(.05)


def ids(stack):
    return set(stack.query("SELECT request_id FROM gateway_requests").splitlines())


def verify(stack, key, sample, before):
    case, data = sample.case, sample.data
    seen = control("/runs/" + sample.run)
    received = case not in {"d3a", "d3b"}
    assert calls() - before == seen["calls"] == int(received)
    if received:
        assert seen["model"] == "text" and seen["credential_ok"]
        assert seen["include_usage"] == seen["stream_accept"] == sample.stream
        assert seen["cancelled"] == (case != "a4")
    if case == "d3a":
        after = control("/tls")
        assert {k: after[k] - sample.tls[k] for k in after} == {"accepted": 1, "hello": 1, "closed": 1}
    if case in {"d2", "d14"}:
        assert 20 <= seen["writes"] < 80
    if case == "d5":
        assert 43 <= seen["writes"] < 80
    assert data["request_id"] == sample.request_id and data["model"] == "aits-text"
    assert data["finished_at"] and data["is_stream"] == sample.stream
    assert data["attempt_count"] == len(data["attempts"]) == 1
    a = data["attempts"][0]
    assert a["attempt_no"] == 1 and a["finished_at"]
    upstream = case in SSE or case in {"d2", "d2_late"}
    assert a["status_code"] == (500 if case == "d2_late" else 200 if upstream else None)
    assert bool(a["response_header_at"]) == upstream
    assert bool(a["first_event_at"]) == (case in SSE and case != "d16")
    expected = {"a4": ("succeeded", "completed", None, 200),
                "d15": ("cancelled", "cancelled", "client_cancelled", None),
                "d2_late": ("failed", "http_error", "upstream_error", 502),
                "d3b": ("failed", "connection_error", "upstream_error", 502)}
    status = expected.get(case, ("failed", "timeout", "upstream_timeout", 200 if case in SSE else 504))
    assert (data["status"], a["outcome"], data["error_code"], data["http_status"]) == status
    tokens = [a[k] for k in ("prompt_tokens", "completion_tokens", "total_tokens")]
    if case == "a4":
        assert a["usage_status"] == "upstream_reported" and a["usage_chunk_count"] == 1
        assert tokens == [7, 0, 7]
        assert a["usage_detail"] == {"prompt_tokens_details": {"cached_tokens": 0},
                                     "completion_tokens_details": {"reasoning_tokens": 2}}
    else:
        assert a["usage_status"] == "missing" and a["usage_chunk_count"] == 0
        assert tokens == [None] * 3 and a["usage_detail"] is None
    log = request_summary(stack, sample.request_id, key, sample.run)
    assert (log["status"], log["outcome"], log.get("error_code"), log.get("http_status")) == status
    assert log.get("timeout_phase") == PHASE.get(case)
    if case == "d2_late":
        assert log["error_body_bytes"] == 1


def exercise(stack, key, variant, client=None):
    case = variant.removesuffix("_json")
    sample = Sample(case, stream=variant not in NON_STREAM)
    params = dict(model="aits-text", messages=command(sample.run, case), stream=sample.stream)
    if params["stream"]:
        params["stream_options"] = {"include_usage": True}
    sample.previous = ids(stack) if case == "d15" else None
    before = calls()
    sample.tls = control("/tls") if case == "d3a" else None
    try:
        with (ThreadPoolExecutor(max_workers=1) if case == "d15" else nullcontext()) as pool:
            if case == "d15":
                signal = pool.submit(wait_signal, sample.run, "waiting", monotonic() + .7)
            if client:
                sdk_request(stack, client, params, sample)
            else:
                http_request(stack, key, params, sample)
            if case == "d15":
                sample.waiting = signal.result()
                assert sample.start <= sample.waiting < sample.end
        verify(stack, key, sample, before)
        return sample
    except Exception:
        print(case, sample.run, sample.request_id, control("/runs/" + sample.run), sample.data)
        raise


def measure(sample):
    case = sample.case
    start = sample.start
    if case in {"d4", "d14"}:
        start = sample.arrivals[0]
    if case == "d16":
        start = sample.header
    elapsed = sample.end - start
    terminal = sample.terminal - sample.end
    metrics = [elapsed, terminal]
    if case in SSE:
        metrics.append(sample.header - sample.start)
        if case != "d16":
            metrics.append(sample.arrivals[0] - sample.start)
    if case in {"a4", "d5"}:
        gaps = [b - a for a, b in zip(sample.arrivals, sample.arrivals[1:])]
        metrics.append(max(gaps))
        assert max(gaps) < 4
    label = case + "_json" if not sample.stream and case in {"d3a", "d3b"} else case
    print("T07", label, *(f"{t*1000:.1f}" for t in metrics), flush=True)
    if sample.closed:
        signal = f"{(sample.waiting-sample.start)*1000:.1f}" if sample.waiting else "-"
        print("OBS", label, f"{(sample.closed-sample.end)*1000:.1f}", signal, flush=True)
    assert 0 <= terminal <= 2
    if case == "d3b":
        assert elapsed < .75
    else:
        limit = LIMITS[case]
        assert limit - .05 <= elapsed <= limit + .25
    if case == "d4":
        assert .55 <= start - sample.header < .85
    if case == "d5":
        assert .55 <= sample.header - sample.start < .85
    if case == "d16":
        assert sample.header - sample.start < .5


@pytest.mark.parametrize("case", ["d3a", "d3b", "d15", "d1", "d2", "d2_late", "d4", "d14", "d16", "a4", "d5"])
def test_timeout(stack, key, case):
    env = stack.special(case) if case in {"d3a", "d3b", "d15"} else nullcontext(stack)
    with env as active:
        settings = active.execute("nginx", "nginx", "-T").stdout
        assert f"proxy_read_timeout {'750ms' if case == 'd15' else '16s'};" in settings
        if case == "d3b":
            listeners = active.execute("fake-upstream", "netstat", "-lnt").stdout
            assert ":8081 " in listeners and ":8083 " not in listeners
        variants = (case, case + "_json") if case in {"d3a", "d3b"} else (case,)
        for variant in variants:
            exercise(active, key, variant)
            for _ in range(5):
                measure(exercise(active, key, variant))
            with openai.OpenAI(base_url="http://127.0.0.1:18080/v1", api_key=key,
                               max_retries=0, timeout=10) as client:
                sample = exercise(active, key, variant, client)
                assert sample.terminal - sample.end <= 2


def test_deployment_budget():
    # 只读已入库的默认时长，不解析 .env 或启动常规项目。
    yaml = (ROOT / "backend/configs/aits.yaml").read_text()
    env = {"AITS_" + name.upper(): duration for name, duration in
           re.findall(r"^([a-z_]+): ([0-9]+(?:ms|s|m))$", yaml, re.M)}
    template = (ROOT / "compose.yaml").read_text()
    reads = re.findall(r"^ +AITS_NGINX_PROXY_READ_TIMEOUT: ([0-9]+)s$", template, re.M)
    assert len(reads) == 1 and int(reads[0]) * 1000 >= read_budget(env) == 108000


def test_timeout_preflight(monkeypatch):
    for key in ("AITS_ACCEPTANCE_URL", "AITS_ACCEPTANCE_READ"):
        monkeypatch.setenv(key, "invalid-override")
    for scenario in (None, "d3a", "d3b", "d15"):
        stack = Compose(scenario=scenario)
        stack.preflight()
        config = json.loads(stack._run("config", "--format", "json").stdout)
        gateway = config["services"]["gateway"]["environment"]
        nginx = config["services"]["nginx"]["environment"]
        assert read_budget(gateway) == 15500
        for target, name, bad in [
            (gateway, "AITS_UPSTREAM_PRIMARY_BASE_URL", "http://fake-upstream.invalid:8081/v1"),
            (gateway, "AITS_UPSTREAM_PRIMARY_BASE_URL", "https://fake-upstream:8083/v1"),
            (gateway, "AITS_UPSTREAM_TLS_HANDSHAKE_TIMEOUT", "2s"),
            (nginx, "AITS_NGINX_PROXY_READ_TIMEOUT", "15s"),
        ]:
            value = target[name]
            target[name] = bad
            with pytest.raises(RuntimeError):
                validate(config, stack.project, scenario)
            target[name] = value
        if scenario:
            with pytest.raises(RuntimeError):
                validate(config, stack.project)
    with pytest.raises(RuntimeError):
        Compose(scenario="unknown")
    with pytest.raises(RuntimeError):
        Compose(g6=True, scenario="d15")


@pytest.mark.parametrize("name,value,reason", [
    ("UPSTREAM_TLS_HANDSHAKE_TIMEOUT", "2s", "upstream_tls_handshake_timeout"),
    ("NON_STREAM_TIMEOUT", "750ms", "upstream_tls_handshake_timeout"),
    ("STREAM_HEADER_TIMEOUT", "500ms", "upstream_tls_handshake_timeout"),
    ("STREAM_MAX_DURATION", "0s", "stream_max_duration"),
    ("STREAM_IDLE_TIMEOUT", "-1s", "stream_idle_timeout"),
    ("NON_STREAM_TIMEOUT", "invalid-private", "non_stream_timeout"),
])
def test_timeout_config(stack, name, value, reason):
    run = stack.execute("gateway", "env", f"AITS_{name}={value}", "aits", "serve", check=False, timeout=5)
    assert run.returncode != 0 and json.loads(run.stdout)["reason"] == "invalid " + reason
    assert "invalid-private" not in run.stdout + run.stderr
