"""验收专用的 Compose 入口。只允许仓库内的两份配置和合成环境文件。"""

import argparse
from contextlib import contextmanager
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import time
from http.client import HTTPConnection, HTTPException
from urllib.parse import urlsplit
from uuid import uuid4

ROOT = Path(__file__).resolve().parents[2]
PROJECT = "aits-acceptance"
PORTS = {"nginx": (18080, 80), "gateway": (18081, 8080), "fake-upstream": (18082, 9090)}
MIGRATIONS = ROOT / "backend/internal/migrations"
SCHEMA_VERSION = max(int(path.name.split("_")[0]) for path in MIGRATIONS.glob("*.sql"))


SCENARIOS = {
    "d3a": {"AITS_ACCEPTANCE_URL": "https://fake-upstream:8082/v1"},
    "d3b": {"AITS_ACCEPTANCE_URL": "http://fake-upstream:8083/v1"},
    "d15": {"AITS_ACCEPTANCE_READ": "750ms"},
}


def docker(*args, check=True, timeout=120, scenario=None):
    env = {key: os.environ[key] for key in ("HOME", "PATH")}
    env["COMPOSE_DISABLE_ENV_FILE"] = "1"
    if scenario is not None:
        env.update(SCENARIOS[scenario])
    try:
        result = subprocess.run(
            ["docker", *args], cwd=ROOT, env=env, capture_output=True,
            text=True, timeout=timeout,
        )
    except (OSError, subprocess.TimeoutExpired):
        raise RuntimeError("Docker 不可用或操作超时") from None
    if check and result.returncode:
        # config、exec、logs 的内容和命令行都可能带有敏感值。
        raise RuntimeError(f"Docker {args[0]} 失败，退出码 {result.returncode}")
    return result


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def milliseconds(value):
    match = re.fullmatch(r"([1-9][0-9]*)(ms|s|m)", value)
    require(match, "验收时长须用正整数和 ms、s 或 m")
    return int(match[1]) * {"ms": 1, "s": 1000, "m": 60000}[match[2]]


def read_budget(env):
    def ms(key):
        return milliseconds(env["AITS_" + key])

    write = ms("CLIENT_WRITE_TIMEOUT")
    before = (ms("REQUEST_BODY_READ_TIMEOUT") + 2 * ms("DB_OP_TIMEOUT")
              + max(ms("STREAM_HEADER_TIMEOUT"), ms("NON_STREAM_TIMEOUT"))
              + ms("ERROR_BODY_READ_TIMEOUT"))
    return max(before, ms("STREAM_IDLE_TIMEOUT"), ms("FINAL_WRITE_BUDGET")) + write + 5000


def validate_timeouts(env, read, scenario):
    header = milliseconds(env["AITS_STREAM_HEADER_TIMEOUT"])
    idle = milliseconds(env["AITS_STREAM_IDLE_TIMEOUT"])
    limit = milliseconds(env["AITS_STREAM_MAX_DURATION"])
    tls = milliseconds(env["AITS_UPSTREAM_TLS_HANDSHAKE_TIMEOUT"])
    require(tls < min(header, milliseconds(env["AITS_NON_STREAM_TIMEOUT"])), "TLS 握手时限不符")
    proxy = milliseconds(read)
    if scenario == "d15":
        require(proxy == 750 and proxy < header, "D15 读超时不符")
    else:
        require(proxy >= read_budget(env), "Nginx 读超时预算不足")
        require(3000 < idle and 1000 < min(idle, proxy) and proxy < 17000 < limit - 5000,
                "A3 停顿或 A4 保活不符合验收预算")


def validate(config, project, scenario=None):
    services = config["services"]
    require(config["name"] == project and set(services) == {*PORTS, "postgres", "migrate"},
            "验收项目或服务不符")
    networks = config["networks"]
    require(set(networks) == {"default"} and not networks["default"].get("external")
            and networks["default"]["name"] == f"{project}_default", "验收网络不符")
    env = services["gateway"]["environment"]
    require(scenario is None or scenario in SCENARIOS, "未知验收场景")
    expected = SCENARIOS.get(scenario, {}).get("AITS_ACCEPTANCE_URL", "http://fake-upstream:8081/v1")
    url = env["AITS_UPSTREAM_PRIMARY_BASE_URL"]
    require(urlsplit(url).hostname == "fake-upstream" and url == expected
            and env["AITS_UPSTREAM_PRIMARY_API_KEY"] == "synthetic-only",
            "假上游配置不符")
    validate_timeouts(env, services["nginx"]["environment"]["AITS_NGINX_PROXY_READ_TIMEOUT"], scenario)
    for service in ("gateway", "migrate"):
        require(services[service]["image"] == f"{project}-gateway:local"
                and services[service]["environment"]["AITS_DB_PASSWORD"] == "acceptance-db-only",
                "验收镜像或数据库配置不符")
    require(services["postgres"]["environment"]["POSTGRES_PASSWORD"] == "acceptance-db-only",
            "验收数据库配置不符")
    volumes = config["volumes"]
    require(set(volumes) == {"pgdata"} and volumes["pgdata"] == {"name": f"{project}_pgdata"},
            "数据卷不属于验收项目")
    mounts = services["postgres"]["volumes"]
    require(len(mounts) == 1 and mounts[0]["type"] == "volume"
            and mounts[0]["source"] == "pgdata" and mounts[0]["target"] == "/var/lib/postgresql",
            "数据库挂载不符")
    for name, service in services.items():
        ports = service.get("ports", [])
        require(not any(service.get(key) for key in ("network_mode", "extra_hosts", "dns"))
                and service.get("networks") == {"default": None} and len(ports) == int(name in PORTS),
                "验收端口或网络模式不符")
        for port in ports:
            require(port.get("host_ip") == "127.0.0.1"
                    and (int(port["published"]), port["target"]) == PORTS[name],
                    "验收端口绑定不符")


class Compose:
    def __init__(self, *, g6=False, scenario=None):
        require(scenario is None or (not g6 and scenario in SCENARIOS), "不允许的验收组合")
        self.scenario = scenario
        self.g6 = g6
        self.project = PROJECT + (f"-g6-{uuid4().hex}" if g6 else "")
        self.volume = self.project + "_pgdata"

    def _run(self, *args, **options):
        return docker(
            "compose", "--project-directory", ROOT, "--project-name", self.project,
            "--env-file", ROOT / "compose.acceptance.env",
            "-f", ROOT / "compose.yaml", "-f", ROOT / "compose.acceptance.yaml",
            *args, scenario=self.scenario, **options,
        )

    def _owned_volume(self):
        if self.volume not in docker("volume", "ls", "-q").stdout.splitlines():
            return False
        labels = json.loads(docker("volume", "inspect", "--format", "{{json .Labels}}", self.volume).stdout)
        require(labels and labels.get("com.docker.compose.project") == self.project
                and labels.get("com.docker.compose.volume") == "pgdata", "已有卷归属不符")
        return True

    def preflight(self):
        try:
            validate(json.loads(self._run("config", "--format", "json").stdout), self.project, self.scenario)
        except (KeyError, TypeError, ValueError, IndexError):
            raise RuntimeError("无法核实验收配置") from None
        exists = self._owned_volume()
        require(not (self.g6 and exists), "G6 要求全新卷")

    def states(self):
        lines = self._run("ps", "--all", "--format", "json").stdout.splitlines()
        return {row["Service"]: row for row in map(json.loads, lines)}

    def _through_nginx(self):
        # 仅在环境切换时做一次端到端探测，避免定期健康检查产生网关请求。
        conn = HTTPConnection("127.0.0.1", PORTS["nginx"][0], timeout=3)
        try:
            conn.request("GET", "/v1/acceptance-probe")
            response = conn.getresponse()
            response.read()
            return response.status == 404 and response.getheader("x-request-id", "").startswith("req_")
        except (OSError, HTTPException):
            return False
        finally:
            conn.close()

    def wait_ready(self):
        deadline = time.monotonic() + 60
        while time.monotonic() < deadline:
            states = self.states()
            if (all(states.get(s, {}).get("Health") == "healthy"
                    for s in ("nginx", "gateway", "fake-upstream", "postgres"))
                    and states.get("migrate", {}).get("State") == "exited"
                    and states["migrate"]["ExitCode"] == 0 and self._through_nginx()):
                return
            time.sleep(0.5)
        raise RuntimeError("验收环境未如期就绪")

    def up(self, *, build=True):
        require(not self.g6, "请使用 G6 专用入口")
        self.preflight()
        if build:
            self._run("build", "gateway", "fake-upstream", timeout=900)
        self._run("up", "-d", "--no-build")
        self.wait_ready()

    @contextmanager
    def special(self, scenario):
        require(not self.g6 and self.scenario is None and scenario in SCENARIOS, "只能从普通验收环境切换")
        other = Compose(scenario=scenario)
        try:
            other.up(build=False)
            yield other
        finally:
            self.up(build=False)

    def restart(self):
        self.preflight()
        # restart 会沿用旧容器。逐一核对所有实例，不能只检查渲染结果。
        expected = dict(line.split() for line in self._run("config", "--hash", "*").stdout.splitlines())
        rows = self._run("ps", "--all", "--format", "json").stdout.splitlines()
        for row in map(json.loads, rows):
            service = row["Service"]
            digest = expected.pop(service, None)
            require(digest and f"com.docker.compose.config-hash={digest}" in row["Labels"].split(","),
                    "验收容器配置不符，请用 up 重建")
        require(not expected, "验收容器不全，请先执行 up")
        self._run("restart")
        self.wait_ready()

    def stop(self, *services):
        self._run("stop", *services)

    def down(self):
        self._run("down")

    def execute(self, service, *args, **options):
        return self._run("exec", "-T", service, *args, **options)

    def query(self, sql):
        return self.execute("postgres", "psql", "-XAt", "-v", "ON_ERROR_STOP=1",
                            "-U", "aits", "-d", "aits", "-c", sql).stdout.strip()

    def logs(self, service, *, since=None):
        flags = ["--since", since] if since else []
        return self._run("logs", "--no-log-prefix", "--no-color", *flags, service).stdout

    def start_g6(self):
        require(self.g6, "G6 需要独立项目")
        self.preflight()
        with tempfile.TemporaryDirectory() as tmp:
            for name in ("cmd", "internal", "configs"):
                shutil.copytree(ROOT / "backend" / name, Path(tmp) / name)
            for name in ("go.mod", "go.sum", ".dockerignore", "Dockerfile"):
                shutil.copy(ROOT / "backend" / name, tmp)
            destination = Path(tmp) / "internal/migrations" / f"{SCHEMA_VERSION + 1:05d}_fail.sql"
            shutil.copy(ROOT / "acceptance/fixtures/fail.sql", destination)
            docker("build", "--target", "gateway", "-t", self.project + "-gateway:local", tmp, timeout=900)
        docker("image", "tag", PROJECT + "-fake-upstream:local", self.project + "-fake-upstream:local")
        self.preflight()
        result = self._run("up", "-d", "--no-build", check=False)
        require(self._owned_volume(), "G6 卷未创建")
        return result.returncode

    def remove_g6(self):
        require(self.g6, "只清理本轮 G6 资源")
        self.down()
        if self._owned_volume():
            docker("volume", "rm", self.volume)
        for tag in ("gateway", "fake-upstream"):
            image = f"{self.project}-{tag}:local"
            if docker("image", "inspect", image, check=False).returncode == 0:
                docker("image", "rm", image)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("action", choices=["preflight", "up", "restart", "stop", "down"])
    action = parser.parse_args().action
    try:
        getattr(Compose(), action)()
    except RuntimeError as exc:
        parser.exit(1, f"{action} 失败，{exc}\n")
    print(f"{action} 通过")
