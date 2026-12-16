"""任务 01 的入口隔离、就绪、启动清扫和迁移失败验收。"""

import json
from urllib.error import HTTPError
from urllib.request import ProxyHandler, build_opener
from uuid import uuid4

import pytest

from harness.compose import Compose, SCHEMA_VERSION, validate


def get(port, path, timeout=3):
    client = build_opener(ProxyHandler({}))
    try:
        with client.open(f"http://127.0.0.1:{port}{path}", timeout=timeout) as response:
            return response.status, response.read()
    except HTTPError as error:
        return error.code, error.read()


def test_preflight(monkeypatch):
    for name in ("COMPOSE_FILE", "COMPOSE_PROJECT_NAME", "AITS_DB_PASSWORD",
                 "AITS_UPSTREAM_PRIMARY_BASE_URL", "AITS_HTTP_PORT"):
        monkeypatch.setenv(name, "invalid-override")
    normal = Compose()
    normal.preflight()
    config = json.loads(normal._run("config", "--format", "json").stdout)
    services = config["services"]
    for target, key, value in [
        (services["gateway"]["environment"], "AITS_UPSTREAM_PRIMARY_BASE_URL", "http://fake-upstream.invalid"),
        (services["nginx"]["ports"][0], "host_ip", "0.0.0.0"),
        (config["volumes"]["pgdata"], "name", "wrong_pgdata"),
        (config["networks"]["default"], "name", "other_default"),
        (services["postgres"]["volumes"][0], "type", "bind"),
    ]:
        original = target[key]
        target[key] = value
        with pytest.raises(RuntimeError):
            validate(config, normal.project)
        target[key] = original


def check_ready(stack):
    stack.wait_ready()
    stack.execute("gateway", "aits", "healthcheck")
    assert get(18081, "/healthz")[0] == 204
    assert get(18080, "/healthz")[0] == 404
    assert get(18080, "/v1/acceptance-probe")[0] == 404
    assert get(18082, "/healthz")[0] == 200
    assert stack.query("SELECT max(version_id) FROM goose_db_version WHERE is_applied") == str(SCHEMA_VERSION)
    assert stack.query("""
        SELECT count(*) FROM information_schema.tables WHERE table_schema='public'
        AND table_name IN ('access_keys','gateway_requests','upstream_attempts')
    """) == "3"


def test_services(stack):
    check_ready(stack)
    settings = stack.execute("nginx", "nginx", "-T").stdout
    assert "proxy_read_timeout 16s;" in settings
    assert "client_max_body_size 10m;" in settings
    assert "client_body_timeout 4s;" in settings
    assert "set $upload_idle_ms 2000;" in settings
    assert "$upstream_http_x_request_id" in settings
    calls = json.loads(get(18082, "/calls")[1])["calls"]
    stack.execute("fake-upstream", "wget", "-qO-", "http://127.0.0.1:8081/v1/test", check=False)
    assert json.loads(get(18082, "/calls")[1])["calls"] == calls + 1


@pytest.mark.parametrize(("name", "value", "reason"), [
    ("AITS_DB_PASSWORD", "", "missing AITS_DB_PASSWORD"),
    ("AITS_UPSTREAM_PRIMARY_API_KEY", "", "missing upstream credential"),
    ("AITS_UPSTREAM_PRIMARY_BASE_URL", "invalid-private-url", "invalid upstream base url"),
    ("AITS_DB_OP_TIMEOUT", "0s", "invalid db_op_timeout"),
    ("AITS_ERROR_BODY_READ_TIMEOUT", "0s", "invalid error_body_read_timeout"),
    ("AITS_LOG_LEVEL", "invalid-private-level", "invalid log_level"),
])
def test_config_rejected(stack, name, value, reason):
    run = stack.execute("gateway", "env", f"{name}={value}", "aits", "serve", check=False, timeout=5)
    assert run.returncode != 0
    assert reason in json.loads(run.stdout)["reason"]
    for marker in ("invalid-private", "synthetic-only", "acceptance-db-only"):
        assert marker not in run.stdout + run.stderr


def test_unknown_yaml_field(stack):
    # 临时目录只供新进程使用，不改运行中网关的配置。
    run = stack.execute("gateway", "sh", "-ec", """
        temp=$(mktemp -d)
        trap 'rm -rf "$temp"' EXIT
        cd "$temp"
        mkdir configs
        cp /app/configs/aits.yaml configs/
        echo 'unknown_field: private-marker' >> configs/aits.yaml
        aits serve
    """, check=False, timeout=5)
    assert run.returncode != 0
    assert "unknown field" in json.loads(run.stdout)["reason"]
    assert "private-marker" not in run.stdout + run.stderr


def test_shutdown_and_sweep(stack):
    request_id = "req_" + str(uuid4())
    try:
        stack.query(f"""
            WITH interrupted AS (
                INSERT INTO gateway_requests(request_id, endpoint, status, started_at)
                VALUES ('{request_id}', '/v1/chat/completions', 'in_progress', now()) RETURNING id
            )
            INSERT INTO upstream_attempts(gateway_request_id, attempt_no, upstream_name,
                upstream_model, outcome, started_at, usage_status)
            SELECT id, 1, 'primary', 'text', 'in_progress', now(), 'pending' FROM interrupted
        """)
        lookup = ("aits", "request", "show", "--json", "--wait", "100ms", request_id)
        pending = stack.execute("gateway", *lookup, check=False)
        assert pending.returncode == 3
        snapshot = json.loads(pending.stdout)
        assert snapshot["status"] == "in_progress" and snapshot["finished_at"] is None
        assert snapshot["attempts"][0]["usage_status"] == "pending"
        # 只改变本例合成记录。试启动必须在监听前因两表不一致而失败。
        try:
            stack.query(f"""
                UPDATE gateway_requests SET status='failed', finished_at=now()
                WHERE request_id='{request_id}'
            """)
            probe = stack.execute("gateway", "aits", "serve", check=False, timeout=12)
            assert probe.returncode != 0 and "inconsistent unfinished records" in probe.stdout
        finally:
            stack.query(f"""
                UPDATE gateway_requests SET status='in_progress', finished_at=NULL
                WHERE request_id='{request_id}'
            """)
        stack.stop("gateway")
        gateway = stack.states()["gateway"]
        assert gateway["State"] == "exited" and gateway["ExitCode"] == 0
        status, body = get(18080, "/v1/chat/completions", timeout=10)
        assert status == 502 and json.loads(body)["error"]["code"] == "gateway_unavailable"
    finally:
        stack.up(build=False)
    check_ready(stack)
    assert json.loads(stack.execute("gateway", *lookup).stdout)["error_code"] == "gateway_interrupted"
    assert stack.query(f"""
        SELECT status, error_code, outcome, usage_status, total_tokens IS NULL,
            r.finished_at IS NOT NULL, a.finished_at IS NOT NULL
        FROM gateway_requests r JOIN upstream_attempts a ON r.id = a.gateway_request_id
        WHERE request_id = '{request_id}'
    """) == "failed|gateway_interrupted|gateway_interrupted|missing|t|t|t"


def test_g6_failed_migration(stack):
    check_ready(stack)
    failing = Compose(g6=True)
    try:
        stack.down()
        assert failing.start_g6() != 0
        states = failing.states()
        assert states["migrate"]["State"] == "exited"
        assert states["migrate"]["ExitCode"] != 0
        assert f"migration failed at version {SCHEMA_VERSION + 1}" in failing.logs("migrate")
        assert states.get("gateway", {}).get("State") in (None, "created")
        assert failing.query("SELECT max(version_id) FROM goose_db_version WHERE is_applied") == str(SCHEMA_VERSION)
        assert failing.query("SELECT to_regclass('public.must_roll_back') IS NULL") == "t"
    finally:
        try:
            failing.remove_g6()
        finally:
            stack.up(build=False)
    check_ready(stack)
