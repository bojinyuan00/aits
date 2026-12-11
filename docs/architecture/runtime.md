# 运行环境与部署拓扑

> 状态：设计中，尚未实施。本文按主题持续维护，后续里程碑在原文上修订。业务要求以[路线图](../roadmap.md)为准，本文只写实现层面的拓扑和约束。转发实现见[转发链路](relay.md)，持久化见[PostgreSQL 持久化](persistence.md)。状态标注约定见 [AGENTS.md](../../AGENTS.md)。

## 适用范围

M01 只覆盖 Mac 本地验收。本机当前为 Docker Desktop，容器运行在 linux/arm64。首次部署到共享环境前，再写 `docs/ops/deployment.md`，并在本文补充共享环境的拓扑差异。

## 服务拓扑

```text
客户端（OpenAI Python SDK、WorkBuddy 等）
        │  HTTP / SSE
        ▼
     nginx ──/v1/──▶ gateway ──▶ 上游（fake-upstream 或真实上游）
                        │
                        ▼
                    postgres
```

| 服务 | 作用 | 对宿主机暴露 | 标注 |
| --- | --- | --- | --- |
| `nginx` | 统一入口，`/v1/` 反向代理到 `gateway` | 仅 `127.0.0.1` 上的一个端口 | 统一入口【已确认】（[路线图](../roadmap.md)）。M01 端到端验收经过 Nginx【建议】 |
| `gateway` | Go 自研网关，Gin 框架 | 不暴露 | 【已确认】（[ADR-0001](../adr/0001-self-built-go-gateway.md)） |
| `postgres` | 持久化访问 Key、网关请求和用量 | 不暴露，调试用 `docker compose exec` | 使用 PostgreSQL【已确认】（[ADR-0002](../adr/0002-postgresql-from-m01.md)），不暴露端口【建议】 |
| `migrate` | 一次性迁移任务，复用 `gateway` 镜像执行 `aits migrate up`，完成后退出 | 不暴露 | 【建议】，迁移方式见[持久化](persistence.md#访问层与迁移) |
| `fake-upstream` | 可控假上游，模拟正常与异常响应 | 仅验收时在 `127.0.0.1` 暴露控制端口 | 使用假上游【已确认】（[路线图](../roadmap.md)），服务形态【建议】 |

- **【建议】** 用 Compose profile 区分组合：默认启动 `nginx`、`gateway`、`postgres` 和 `migrate`，`acceptance` profile 再加 `fake-upstream`。`acceptance` profile 通过环境变量把上游地址指向 `fake-upstream`，代码里不区分真假上游。
- **【建议】** M01 使用 Compose 默认网络，暂不做网络隔离。

## 配置与密钥

- **【已确认】** 密钥留在获准的环境中，不进 Git（[AGENTS.md](../../AGENTS.md)）。仓库的 `.gitignore` 忽略 `.env` 和 `.env.*`，保留 `.env.example`。
- **【建议】** 非敏感配置放在仓库内的 YAML 文件，包括对外模型名到上游的映射、超时和日志级别。真实上游的地址、上游凭据和数据库密码都通过 `.env` 注入环境变量，不写进入库的 YAML。环境变量的优先级高于 YAML。
- **【建议】** YAML 从 M01 起就用列表结构描述 `upstreams` 和 `models`，M01 各只填一条，V1 增加上游和模型时不必改格式。上游用名称标识，日志和数据库只记录名称，不记录地址。

## 本地测试访问 Key

- **【已确认】** M01 提供一个本地测试访问 Key（[路线图](../roadmap.md)）。Key 的格式和摘要方式见[持久化](persistence.md#access_keys-访问-key)。
- **【建议】** 通过网关二进制的管理子命令签发，例如 `docker compose exec gateway aits key create --name local-test --json`。明文只输出一次，数据库只存摘要和前缀。
- **【建议】** 不在启动时从环境变量自动写入 Key。如果每次启动都重新写入，就验证不了“重启后已签发的 Key 仍可用”。

## Nginx 代理

**【建议】** `/v1/` 的代理配置要点：

- 镜像锁定稳定分支的次版本，例如 `nginx:1.30-alpine`，不只锁 `nginx:1`，否则会跟着主线版本漂移。
- 显式配置 `upstream` 块和 `keepalive 32`，并设置 `proxy_http_version 1.1`、清空 `Connection` 请求头，保持到网关的长连接。Nginx 1.29.7 起这些已是默认行为，显式写出可以不依赖版本。
- 设置 `proxy_buffering off`、`proxy_cache off`，并在该路径关闭 `gzip`。网关在 SSE 响应上同时返回 `X-Accel-Buffering: no`、`Cache-Control: no-cache` 和 `Content-Type: text/event-stream`。
- `proxy_ignore_client_abort` 保持默认的 `off`，客户端断开后由 Nginx 关闭到网关的连接，网关据此取消上游调用尝试。
- `proxy_read_timeout` 的取值约束见[转发链路的超时分层](relay.md#超时分层)。
- `client_max_body_size` 建议设为 10 MB，与网关的请求体上限一致。Nginx 默认只有 1 MB，长上下文的请求很容易超过。
- 对 Nginx 自己产生的 413、502、503、504 配置 `error_page`，返回 OpenAI 格式的 JSON 错误体，而不是默认的 HTML 页面。这类响应没有经过网关，不带 `x-request-id`。
- 访问日志记录 `$upstream_http_x_request_id`，Nginx 日志就能和网关请求的记录对上。Nginx 不自行生成请求标识。

**【待验证】** 客户端在 Mac 上断开后，连接关闭需要依次经过 Docker Desktop 的端口转发、Nginx 和网关，最后到达上游。不能只测单段就推断整条链路，要从端到端测量：客户端断开后，假上游在时限内观察到连接关闭。验收场景要覆盖上游在静默等待时客户端取消的情况。

## 健康检查与启动顺序

**【建议】**

- `postgres` 用 `pg_isready -U "$POSTGRES_USER" -d "$POSTGRES_DB"` 做健康检查，并设置 `start_period`。不指定用户和库时，它会以容器内的当前用户探测，数据库日志会反复报角色不存在。
- `migrate` 在 `postgres` 健康后运行，成功后退出。
- `gateway` 依赖 `postgres` 健康且 `migrate` 成功完成，健康检查调用 `aits healthcheck` 子命令，因为精简镜像里通常没有 `curl`。就绪检查要确认数据库可连接。
- `nginx` 依赖 `gateway` 健康。健康检查路径不经 Nginx 对外开放。
- `gateway` 和 `migrate` 连接数据库时做有限次数的重试退避，例如 10 秒内重试，不完全依赖启动顺序。

## 数据卷与重启验收

- **【已确认】** 网关和数据库正常重启后，已签发的访问 Key 仍可用，已完成的请求和用量仍能按原 `x-request-id` 查询（[路线图](../roadmap.md)）。
- **【建议】** PostgreSQL 数据放在 Compose 命名卷里，不绑定宿主目录。这是 Docker Desktop 上的常见做法，宿主目录共享有性能开销，也容易遇到文件权限问题，本项目没有实测对比。
- **【建议】** “正常重启”的验收覆盖两种操作：`docker compose restart`，以及 `docker compose down` 后再 `docker compose up -d`。`down -v` 会删除数据卷，不算正常重启。
- **【建议】** `docker compose restart` 会去掉没有标记 `restart: true` 的 `depends_on` 关系，所有容器可能并发重启（依据：Docker Compose `pkg/compose/restart.go`）。所以 `gateway` 对 `postgres`、`nginx` 对 `gateway` 的依赖都标记 `restart: true`，并配合上一节的连接重试。验收时实测 `restart` 后 `migrate` 和 `gateway` 的行为。
- **【建议】** 网关收到 `SIGTERM` 后不再接收新请求，在排空时限内等待在途请求结束。超时仍未结束的请求，记为 `failed`，错误码为 `gateway_interrupted`，不记为客户端取消。Compose 的 `stop_grace_period` 不小于排空时限、终态写库时限与 2 秒之和。
- M01 不做备份和恢复，首次共享部署前在运维文档里确定。

## 请求查验入口

- **【已确认】** 请求按 AITS 的 `x-request-id` 在本地查验（[路线图](../roadmap.md)）。
- **【建议】** M01 用网关的管理子命令查询，例如 `aits request show --json --wait 2s <x-request-id>`，验收脚本通过 `docker compose exec` 调用。`--wait` 在命令内部轮询到终态或超时，避免脚本反复 `exec` 带来的额外延迟。这样不新增对外 HTTP 接口，M01 也就不用设计管理鉴权。V1 用户在网页查询自己的请求时，再设计正式的 HTTP 接口。
- 输出字段见[持久化](persistence.md#查验输出)。

## 镜像与构建

**【建议】** 网关用多阶段 Dockerfile 构建，同一个镜像提供 `serve`、`migrate up`、`healthcheck`、`key create` 和 `request show` 等子命令。Go 版本锁定在 `go.mod` 和构建镜像中，以容器内构建为准，本机 Go 只给编辑器和本地测试使用。PostgreSQL 锁定主版本，例如 `postgres:18-alpine`；Nginx 锁定稳定分支的次版本，见上文。
