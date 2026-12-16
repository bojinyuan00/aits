# 运行环境与部署拓扑

> 本文说明各服务怎样启动、连接和验收。M01 的设计已于 2026-12-11 随 [request-relay 规格](../features/request-relay/spec.md#已确认的决定)审阅确认，2026-12-12 补充确认[访问 Key 管理命令](../progress.md#访问-key-管理命令)。正在分任务实施，进展见[当前进度](../progress.md)。业务范围见[路线图](../roadmap.md)，转发实现见[转发链路](relay.md)，记录方式见[持久化](persistence.md)。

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
| `nginx` | 统一入口，`/v1/` 反向代理到 `gateway` | 仅 `127.0.0.1` 上的一个端口 | 统一入口【已确认】（[路线图](../roadmap.md)）。M01 端到端验收经过 Nginx【已确认】 |
| `gateway` | Go 自研网关，Gin 框架 | 不暴露；验收环境在 `127.0.0.1` 暴露一个端口，只用于绕过 Nginx 的边界场景 | 【已确认】（[ADR-0001](../adr/0001-self-built-go-gateway.md)） |
| `postgres` | 持久化访问 Key、网关请求和用量 | 不暴露，调试用 `docker compose exec` | 使用 PostgreSQL【已确认】（[ADR-0002](../adr/0002-postgresql-from-m01.md)），不暴露端口【已确认】 |
| `migrate` | 一次性迁移任务，复用 `gateway` 镜像执行 `aits migrate up`，完成后退出 | 不暴露 | 【已确认】，迁移方式见[持久化](persistence.md#访问层与迁移) |
| `fake-upstream` | 可控假上游，模拟正常与异常响应 | 仅验收时在 `127.0.0.1` 暴露控制端口 | 使用假上游【已确认】（[路线图](../roadmap.md)），服务形态【已确认】 |

**【已确认】** M01 使用 Compose 默认网络，暂不做网络隔离。

**【已确认】** V1 起按[前后端分离](../adr/0004-frontend-backend-separation.md)扩展入口。Nginx 在同一域名下增加 `/api/`，反向代理到 `gateway` 的控制台 API。其余路径返回前端构建出的静态资源。M01 的 Nginx 只代理 `/v1/`，其余路径由入口兜底处理。两条访问路径和各服务的文件位置见[代码目录指南](layout.md)。

## 验收环境

[从仓库根目录启动](../../README.md#在-mac-上启动隔离验收)。入口位于 `acceptance/harness/compose.py`，支持 `preflight`、`up`、`restart`、`stop` 和 `down`。项目 `aits-acceptance` 仅在回环地址开放 18080（Nginx）、18081（网关）和 18082（假上游控制接口）。`down` 保留 `aits-acceptance_pgdata`。G6 会暂时下线该项目，用随机后缀的新项目创建全新卷，结束后只清理该次故障场景的资源并恢复原项目。

`restart` 比对的是 Compose 服务配置哈希，不校验挂载文件的内容。修改 [Nginx 模板](../../deploy/nginx/default.conf.template)、主配置或上传脚本后，通过包装入口先 `down` 再 `up`，以便容器重新加载配置。验收前后的记录数比较要避开启动探测。为避免 SDK 采用宿主机系统代理，[pytest 夹具](../../acceptance/tests/conftest.py)在每个用例内设置大小写两种 `NO_PROXY`，让回环地址直连，用例结束后自动恢复。

**【已确认】** Compose profile 只能决定启动哪些服务，不能修改其他服务的环境变量，所以验收环境用单独的覆盖文件，而不是 profile：

- 常规环境只用 `compose.yaml`，启动 `nginx`、`gateway`、`postgres` 和 `migrate`，上游配置来自 `.env`。
- 验收环境用 `compose.yaml` 加 `compose.acceptance.yaml`，覆盖文件增加 `fake-upstream`，把 `gateway` 的上游地址和凭据固定为假上游的值，并缩短各项超时。验收固定使用 `-p aits-acceptance`，数据卷与常规环境隔离。
- 项目名只隔离容器和数据卷，Compose 仍会默认读取项目目录下的 `.env` 做变量插值。所以验收用 `--env-file` 显式指定一份只含合成值的环境文件（`compose.acceptance.env`，已入库），常规的 `.env` 不参与。`compose.yaml` 本身必须能只靠这份合成文件完成插值。
- 宿主 shell 里的环境变量优先于 `--env-file` 参与插值。Mac 验收入口只继承 `PATH`、`HOME`，不传 `DOCKER_HOST`，使用本机 Docker Desktop 上下文。重启前逐一比对已有容器与渲染配置的哈希，不一致时拒绝重启。启动和重启后，通过 Nginx 探测 `/v1/acceptance-probe`，预期收到网关的 404 和请求标识，验收库会产生对应的拦截记录。
- `compose.yaml` 中 `gateway` 的上游地址和凭据只通过 `environment` 的变量插值取得，不用 `env_file` 直接引用 `.env`。否则验收时即使换了插值文件，服务仍会读到真实凭据。
- 验收脚本的所有 Compose 操作都通过同一个包装入口执行，包括启动、`exec` 查验和签发 Key、重启、停止和下线，固定项目名、两份配置文件和环境文件，避免手动拼命令时漏掉其中一项。
- **启动前预检。** 包装入口先运行 `docker compose config`，在脚本内检查最终生效的配置，只输出检查结论，不打印配置内容：网关的上游地址指向 `fake-upstream`；数据卷属于验收项目；所有对宿主机暴露的端口只绑定 `127.0.0.1`。任何一项不满足就拒绝启动。
- 验收报告记录 Compose 的版本。
- 常规环境缺少上游地址或凭据时，网关启动即失败并给出明确的错误，不回落到默认值。

G6 已有独立验收入口。任务 07 的[专项用例](../../acceptance/tests/test_timeouts.py)用 `Compose.special` 在同一隔离项目内切换配置。进入时预检并按差异重建容器，等服务就绪并完成入口探测。退出时在 `finally` 中恢复普通验收配置，同样预检并等待就绪。验收脚本若被强杀，重新用包装入口执行 `up` 恢复。不得并行或交叉运行其他用例。

[包装入口](../../acceptance/harness/compose.py)只接受预定义场景名，仍使用上述两份 Compose 文件和合成环境文件。由入口在内部选择该场景允许的值，每次切换后都重新预检最终配置。用例不能传入任意文件、地址、卷名或宿主环境变量。覆盖文件内的 `AITS_ACCEPTANCE_URL` 和 `AITS_ACCEPTANCE_READ` 由包装入口按场景注入，宿主同名变量不传入。D3a 和 D3b 只改变假上游 URL，D15 只改变代理读超时，三者不能与 G6 合并。

预检检查渲染后的 TLS 时限，普通验收还校验 [Nginx 预算](relay.md#超时与期限)、A3 的 3 秒停顿和 A4 的保活关系。A4 每秒发一次独立注释，共 17 秒，长于代理读超时，离总时限还有 7 秒。常规部署默认值由专项用例直接核对仓库文件，不启动常规项目。部署时若用环境变量改动任一时限，须按生效值重新计算预算。

**【建议】** 配置时让等头、空闲时限分别短于总时长，单次写出短于空闲，减少某项时限始终无法先到的情况。是否设为启动硬限制[待拍板](../progress.md#m01-待拍板)。网关仍按实际先观察到的原因记录。

| 场景 | 允许改变什么 | 如何隔离 |
| --- | --- | --- |
| [G6 迁移失败](../features/request-relay/issues/01-skeleton-and-acceptance-env.md) | [验收专用镜像](backend.md#验收工程)和本次验收专属的全新空卷 | 正常启动与失败启动分开，`gateway` 和 `migrate` 都指向本轮同一镜像。核实卷归属和空卷条件，常规卷和原验收卷保留 |
| [D3a、D3b](../features/request-relay/issues/07-timeouts.md) | 假上游的协议和测试端口 | 解析 URL 后核对主机名必须等于 `fake-upstream`，再精确匹配协议、端口和路径。D3a 用 HTTPS 8082 等待 ClientHello，D3b 用 HTTP 8083 并在容器内确认未监听。端口不映射到宿主机 |
| [D15](../features/request-relay/issues/07-timeouts.md) | 缩短 Nginx 读超时 | 750 毫秒短于网关等头的 2 秒。入口探测完成后串行比较每次请求前后的 ID 集合，检查静默、取消与新增记录的终态 |

## 配置与密钥

[配置加载器](../../backend/internal/config/config.go)按上游名称读取环境变量。虽然 YAML 使用列表，M01 启动时只接受一个上游和一个模型。`primary` 对应 `AITS_UPSTREAM_PRIMARY_BASE_URL` 和 `AITS_UPSTREAM_PRIMARY_API_KEY`。名称以小写英文字母开头，只含小写英文字母、数字和下划线。数据库密码使用 `AITS_DB_PASSWORD`。常规环境使用 `.env.example` 中列出的字段。可选的 `AITS_ERROR_BODY_READ_TIMEOUT` 覆盖 YAML 中的错误体读取时限，必须是正时长。改动后核对 [Nginx 读超时预算](relay.md#超时与期限)。命令行健康检查只访问本机，迁移只需要数据库配置。

- **【已确认】** 密钥留在获准的环境中，不进 Git（[AGENTS.md](../../AGENTS.md)）。仓库的 `.gitignore` 忽略 `.env` 和 `.env.*`，保留 `.env.example`。
- **【已确认】** 非敏感配置放在仓库内的 YAML 文件，包括对外模型名到上游的映射、超时和日志级别。真实上游的地址、上游凭据和数据库密码都放在 `.env`，不写进入库的 YAML。环境变量的优先级高于 YAML。
- **【已确认】** `.env` 只参与 Compose 文件的变量插值，不会自动进入容器。需要传给容器的值，在服务的 `environment` 中用变量插值显式声明；`gateway` 不用 `env_file`，原因见[验收环境](#验收环境)。
- **【已确认】** YAML 从 M01 起就用列表结构描述 `upstreams` 和 `models`，M01 各只填一条，V1 增加上游和模型时不必改格式。上游用名称标识，日志和数据库只记录名称，不记录地址。

## 本地测试访问 Key

- **【已确认】** M01 提供一个本地测试访问 Key（[路线图](../roadmap.md)）。Key 的格式和摘要方式见[持久化](persistence.md#access_keys-访问-key)。
- **【已确认】** 按[项目负责人 2026-12-12 的决定](../progress.md#访问-key-管理命令)，签发和撤销都用网关的本地管理命令，M01 不新增对外的 Key 管理接口。
  - **签发**　`aits key create --name local-test --json` 在保存成功后返回新记录的 `id` 和字段 `key` 中的访问 Key 明文。明文只显示一次，数据库仅保存 Key 的摘要和展示前缀。
  - **撤销**　`aits key revoke <id>` 使用签发时返回的 `access_keys.id`，只撤销该记录。[`key_prefix` 不保证唯一](persistence.md#access_keys-访问-key)，只用于展示，不接受它作为撤销参数。
- **【已确认】** 不在启动时从环境变量自动写入 Key。如果每次启动都重新写入，就验证不了“重启后已签发的 Key 仍可用”。

## Nginx 代理

**【已确认】** `/v1/` 的代理配置要点：

- 镜像锁定稳定分支的次版本，例如 `nginx:1.30-alpine`，不只锁 `nginx:1`，否则会跟着主线版本漂移。次版本标签仍会随补丁更新，验收报告记录实际的镜像摘要。
- 显式配置 `upstream` 块和 `keepalive 32`，并设置 `proxy_http_version 1.1`、清空 `Connection` 请求头，保持到网关的长连接。Nginx 1.29.7 起这些已是默认行为，默认的 `keepalive 32 local` 只在同一个 `location` 内复用连接；M01 只有一个路径，显式写 `keepalive 32` 即可，以后增加路径时再决定是否加 `local`。
- 设置 `proxy_buffering off`、`proxy_cache off`，并在该路径关闭 `gzip`。网关在 SSE 响应上同时返回 `X-Accel-Buffering: no`、`Cache-Control: no-cache` 和 `Content-Type: text/event-stream`。`X-Accel-Buffering` 是给 Nginx 的控制头，Nginx 默认不把它转给客户端。
- `proxy_ignore_client_abort` 保持默认的 `off`，客户端断开后由 Nginx 关闭到网关的连接，网关据此取消上游调用尝试。
- `proxy_intercept_errors` 保持默认的 `off`，网关返回的 JSON 错误、`x-request-id` 和重试相关的响应头原样传给客户端。前提是代理能读完网关响应头。修正前极长的数字 `Retry-After` 曾导致入口改报 502，现由网关按[规格](../features/request-relay/spec.md#重试相关的响应头)省略过长的值，详见[任务 06](../features/request-relay/issues/06-upstream-http-errors.md#额外边界实测)。
- 设置 `proxy_next_upstream off`，Nginx 不把请求转给其他上游服务器重试。
- `proxy_read_timeout` 的取值约束见[转发链路的超时与期限](relay.md#超时与期限)。
- 任务 01 设置 `proxy_connect_timeout 2s`。连接超时也会进入 Nginx 的 504 错误处理，模板按 `$upstream_connect_time` 是否已有数值区分。未建立连接返回 502，已经连接后等不到响应头才返回 504。实测见[任务 01](../features/request-relay/issues/01-skeleton-and-acceptance-env.md#实施与验证)。
- `client_max_body_size 10m`，即 10 MiB，与网关的请求体上限一致。Nginx 默认只有 1 MB，长上下文的请求很容易超过。
- Nginx 自产的 408、413、502、503、504 均返回不含 `x-request-id` 的 JSON，映射见[规格](../features/request-relay/spec.md#nginx-返回的错误)。413 和 5xx 由 `error_page` 处理。上传停顿、请求体超限和网关连接失败均不会产生网关记录。读网关超时的 504 带 `x-should-retry: false`，若网关已有记录，按最先确定的结束原因收尾。
- 访问日志记录 `$upstream_http_x_request_id`，Nginx 日志就能和网关请求的记录对上。Nginx 不自行生成请求标识。
- 网关容器重建后地址可能变化。模板使用共享内存区和 Docker 内置 DNS 动态解析 `gateway`，解析缓存为 1 秒。错误日志级别为 `crit`，避免输出原始 URL。定位连接故障时先查访问日志中的状态码、上游请求标识和耗时。

**任务 03 的上传超时实现。** 在验收镜像中，原生读体超时直接关闭连接，配置 `error_page 408` 时客户端仍然收不到响应。为返回约定的 JSON，[Nginx 主配置](../../deploy/nginx/nginx.conf)加载镜像自带的 HTTP njs 模块，[上传检查](../../deploy/nginx/upload.js)在访问阶段等待读体完成，按剩余时间安排检查，间隔最长 200 毫秒。上传有进展时重新计时。空闲达到 `AITS_NGINX_UPLOAD_IDLE_MS` 后返回 408，常规环境设为 60000 毫秒，验收为 2000 毫秒。原生 `client_body_timeout` 分别为 62 秒和 4 秒，为发送 JSON 留出余量，负责清理仍未完成上传的连接。改动这两个参数时应一起调整并运行 B13。该检查验证的是主动 408 响应，未证明原生超时本身能返回 JSON。阈值无效或读体失败且尚无响应时，脚本返回 503。

`proxy_request_buffering on` 保证完整读体后才转给网关。njs 通过 [readRequestArrayBuffer](https://nginx.org/en/docs/njs/reference.html) 读取字节，不解析或重新编码 JSON。更换镜像时须核对 `ngx_http_js_module.so` 和读体接口可用，并复测大请求的内存占用及超时路径。验收只覆盖单机串行请求。

**【待验证】** 客户端在 Mac 上断开后，连接关闭需要依次经过 Docker Desktop 的端口转发、Nginx 和网关，最后到达上游。不能只测单段就推断整条链路，要从端到端测量：客户端断开后，假上游在时限内观察到请求被取消。

## 健康检查与启动顺序

**【已确认】**

- `postgres` 用 `pg_isready -h 127.0.0.1 -p 5432 -U "$$POSTGRES_USER" -d "$$POSTGRES_DB"` 做健康检查，并设置 `start_period`。指定 `-h 127.0.0.1` 走 TCP：官方镜像首次初始化时会先启动一个只监听 Unix socket 的临时实例，走 socket 的探测可能在初始化完成前就报告健康。Compose 文件里写 `$$`，变量才会留到容器内展开。不指定用户和库时，探测会使用容器内的默认用户，在该用户不是数据库角色的情况下，数据库日志会反复报角色不存在。`pg_isready` 只检查服务能否接受连接，不验证认证。
- `migrate` 在 `postgres` 健康后运行，成功后退出，它对 `postgres` 的依赖同样标记 `restart: true`。迁移失败时 `migrate` 以非零状态退出，`gateway` 不会启动。
- `gateway` 依赖 `postgres` 健康且 `migrate` 成功完成。健康检查调用 `aits healthcheck` 子命令，因为精简镜像里通常没有 `curl`。就绪的条件是：能用自己的账号连上数据库，且数据库的迁移版本与网关期望的一致；启动清扫失败时不就绪。子命令是独立的短进程，看不到服务进程的状态，所以它访问网关在同一监听端口上提供的内部就绪路径，由服务进程按上述条件判断；网关开始停止后关闭监听，检查随之失败（2026-12-11 项目负责人确认）。这个路径不在 `/v1/` 和 `/api/` 下，Nginx 不转发，实现见[后端代码结构与工程约定](backend.md#进程生命周期)。
- `nginx` 依赖 `gateway` 健康。健康检查路径不经 Nginx 对外开放。
- `gateway` 和 `migrate` 连接数据库时做有限次数的重试退避，例如 10 秒内重试，不完全依赖启动顺序。

## 数据卷与重启验收

- **【已确认】** 网关和数据库正常重启后，已签发的访问 Key 仍可用，已完成的请求和用量仍能按原 `x-request-id` 查询（[路线图](../roadmap.md)）。
- **【已确认】** PostgreSQL 数据放在 Compose 命名卷里，不绑定宿主目录。使用 PostgreSQL 18 官方镜像时，命名卷挂载到 `/var/lib/postgresql`：18 版起镜像的 `PGDATA` 改为 `/var/lib/postgresql/18/docker`，卷的位置也随之改变，挂到旧的 `/var/lib/postgresql/data` 会让实际数据落进匿名卷，重建容器后丢失（依据：docker-library/postgres 18 的 Dockerfile）。
- **【已确认】** “正常重启”的验收覆盖两种操作，具体步骤见规格的[重启场景](../features/request-relay/spec.md#g-重启与中断)：
  - `docker compose restart`。它会去掉没有标记 `restart: true` 的 `depends_on` 关系，并且会重启已经退出的 `migrate` 容器（依据：Docker Compose `pkg/compose/restart.go`）。所以 `migrate` 和 `gateway` 对 `postgres`、`nginx` 对 `gateway` 的依赖都标记 `restart: true`，`migrate` 重复执行时没有待执行的迁移，直接成功退出。验收时检查 `migrate` 的退出状态。
  - `docker compose down` 后再 `docker compose up -d`，走完整的迁移和启动顺序。`down -v` 会删除数据卷，不算正常重启。
- **【已确认】** 反过来，`restart: true` 也意味着用 Compose 重启 `postgres` 时会连带重启 `gateway`。需要“只中断数据库、网关保持运行”的验收场景，直接用 Docker 命令操作数据库容器，绕过 Compose 的依赖处理：先 `docker stop` 停住数据库容器，在脚本控制的中断窗口内发请求，再 `docker start` 恢复。`docker restart` 可能在测试请求到达前就恢复完毕，无法稳定观察中断。验收断言网关容器没有重启。
当前已实现的停止步骤和后续两阶段停止目标见[进程生命周期](backend.md#进程生命周期)。

- **【已确认】** 网关收到 `SIGTERM` 后停止接收新请求，在排空时限内等待在途请求结束。超时仍未结束的请求被取消，结束原因记为 `gateway_interrupted`，已经收到的有效用量照常入库，规则见[持久化](persistence.md#写入时机)。
- **【已确认】** Compose 的 `stop_grace_period` 要同时满足两条约束。按[两阶段停止](backend.md#进程生命周期)和[任务 12](../features/request-relay/issues/12-restart-and-shutdown.md)，它必须大于排空时限与取消后等待上限之和。它还须不小于排空时限、终态写库预算与 2 秒之和。取消后可能还要写出错误帧并回收资源，只算写库时间会低估等待上限。
- M01 不做备份和恢复，首次共享部署前在运维文档里确定。

## 请求查验入口

- **【已确认】** 请求按 AITS 的 `x-request-id` 在本地查验（[路线图](../roadmap.md)）。
- **【已确认】** M01 用网关的管理子命令查询，例如 `aits request show --json <x-request-id>`，验收脚本通过 `docker compose exec` 调用。`--wait <时长>` 让命令在内部轮询到终态或超时。这样不新增对外 HTTP 接口，M01 也就不用设计管理鉴权。V1 用户在网页查询自己的请求时，再设计正式的 HTTP 接口。
- **【已确认】** 命令的退出状态可区分：0 表示找到且已是终态，2 表示没有这条记录，3 表示等到超时仍在处理中，1 表示数据库错误等其他失败。
- 输出字段见[持久化](persistence.md#查验输出)。终态可查时限的计时口径见[规格](../features/request-relay/spec.md#时限的测量方法)。

## 镜像与构建

**【已确认】**

- 网关用多阶段 Dockerfile 构建，同一个镜像提供 `serve`、`migrate up`、`healthcheck`、`key create`、`key revoke` 和 `request show` 等子命令。
- Go 使用 1.27 版本线【已确认】（见 [AGENTS.md](../../AGENTS.md#技术约定)），锁定具体补丁版本，例如 1.27.5：构建镜像用对应的 `golang:1.27.5` 标签，`go.mod` 写 `go 1.27` 和 `toolchain go1.27.5`，构建时设置 `GOTOOLCHAIN=local`，避免工具链自动切换。以容器内构建为准，本机 Go 只给编辑器和本地测试使用，版本需与之一致。
- PostgreSQL 锁定主版本，例如 `postgres:18-alpine`；Nginx 锁定稳定分支的次版本，见上文。验收报告记录各镜像的实际摘要和架构。
