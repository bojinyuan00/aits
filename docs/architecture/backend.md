# 后端代码结构与工程约定

> 本文规定 `backend/` 的包、依赖方向、关键接口和编码约定。项目负责人于 2026-12-11 确认 M01 工程约定，2026-12-12 确认[签发访问 Key 的依赖](../progress.md#访问-key-管理命令)。正在分任务实施，进展见[当前进度](../progress.md)。标为【建议】的条目尚未生效。原方案见[评审](../../.scratch/reviews/gpt-backend-conventions-review.md)和[复核](../../.scratch/reviews/gpt-backend-conventions-recheck.md)。

## 仓库布局

从[仓库布局](layout.md#仓库布局)看各工程的位置，或[按任务找代码](layout.md#按任务找代码)。开发时先核对 [request-relay 规格](../features/request-relay/spec.md)，按需查[转发链路](relay.md)、[持久化](persistence.md)和[运行环境](runtime.md)。

第一次参与后端任务，先看[后端目录](#后端目录)和[依赖表](#包的依赖方向)。交付前看[检查入口](#检查入口与工具版本)和[测试范围](#测试)。

## 后端目录

**【已确认】** Go 模块路径为 `github.com/bojinyuan00/aits/backend`。业务代码都放在 `internal/` 下，不对外提供可导入的包。

```text
backend/
├── go.mod / go.sum
├── Dockerfile               多阶段构建：gateway 目标（gateway 和 migrate 服务共用）和 fake-upstream 目标
├── check.sh                 Go 格式、静态检查和 race 测试入口
├── .golangci.yml
├── configs/aits.yaml        非敏感配置：模型映射、超时、日志级别
├── cmd/
│   ├── aits/                网关二进制，提供全部子命令
│   └── fake-upstream/       假上游，只用于验收
└── internal/
    ├── app/                 按子命令装配依赖，负责服务的启动、就绪和停止
    ├── cli/                 子命令的参数解析和输出
    ├── config/              配置结构、加载和校验
    ├── httpserver/          Gin 引擎、路由分组、写出适配器、拦截与恢复入口
    ├── requestid/           生成 x-request-id，在 context 中存取
    ├── apierror/            对外错误码，错误体和错误帧的格式
    ├── relay/               请求处理链，含非流式响应检查和终态收尾
    ├── upstream/            上游客户端
    ├── sse/                 流处理模块
    ├── usage/               用量提取
    ├── accesskey/           访问 Key 的生成、格式解析和摘要
    ├── store/               数据访问和持久化状态类型
    ├── migrations/          嵌入的 SQL 迁移文件和受控的迁移入口
    └── fakeupstream/        假上游的行为和控制接口
```

规格的模块与包的对应关系：

| 规格的模块 | 包 |
| --- | --- |
| 入口（Nginx） | `deploy/nginx/`，不在 Go 模块内 |
| 请求处理链、非流式响应检查 | `relay`，路由层的拦截和写出适配在 `httpserver` |
| 上游客户端 | `upstream` |
| 流处理模块 | `sse` |
| 用量提取 | `usage` |
| 记录写入 | `store`、`migrations` |
| 管理子命令 | `cli`，入口在 `cmd/aits` |
| 配置 | `config` |
| 假上游 | `fakeupstream`，入口在 `cmd/fake-upstream` |

V1 增加控制台 API 时，新建与 `relay` 平级的包，在 `httpserver` 中注册到 `/api/` 路由组。页面与 Go 包如何配合见[控制台分工建议](frontend.md#从页面到后端)。

### 包内怎样分文件

**【建议】** 保留上述包，先在包内按职责分文件。例如排查“流中断后用量没记上”，可以依次检查 `sse` 有没有通过 `usage` 识别出有效用量、`relay` 收尾时有没有带上它、`store` 的事务有没有提交。这三个位置对应三个独立的问题，额外套用一组通用分层目录对这次排查帮助有限。

以下是任务 07 时已有的文件，后续可随包内职责调整。

| 包 | 主要文件 | 分工 |
| --- | --- | --- |
| `app` | `serve.go`、`database.go`、`manage.go` | 启停与就绪、数据库连接、管理命令装配。`httpserver` 只负责把就绪结果转为 HTTP 响应 |
| `httpserver` | `router.go`、`writer.go` | Gin 路由与外层恢复、写出错误报告 |
| `relay` | `relay.go`、`request.go`、`forward.go`、`responsebody.go`、`httperror.go`、`nonstream.go`、`stream.go`、`timeout.go`、`finish.go` | 主流程、校验与改写、显式解压、提交前错误、两种响应、阶段计时、统一收尾。超时、断流和取消复用同一个收尾入口 |
| `store` | `store.go`、`keys.go`、`requests.go` | 启动清扫、访问 Key 读写、请求预写、终态事务、一致快照。一次操作跨两张表时，事务仍完整留在一个操作内 |
| `fakeupstream` | `server.go`、`scenario.go`、`httperror.go`、`stream.go`、`timeout.go` | 测试控制与观察、按场景构造响应，独立于生产转发逻辑 |

**【建议】** 文件名是定位示例。代码量小时可合并。只有一组逻辑有清晰的输入输出、能独立修改，且拆开后能减少调用方需要了解的细节时，才考虑新建包。新包要写清允许的依赖和现有测试如何覆盖它。

[任务 01](../features/request-relay/issues/01-skeleton-and-acceptance-env.md) 先接通迁移和就绪检查。02 接入 `relay`，04 加入 `sse`。

| 入口 | 先接通什么 | 保持依赖单向的做法 |
| --- | --- | --- |
| `aits migrate up` | `cli → app → migrations` | `app` 把数据库连接信息交给迁移入口，由它管理本次迁移的连接。`migrations` 无需导入 `store` |
| `aits serve` | `app` 组织数据库检查、启动清扫和监听 | `app` 调用 `migrations` 核对版本、调用 `store` 清扫，再把就绪检查函数传给 `httpserver`。路由无需反向导入 `app` |

## 包的依赖方向

**【已确认】** 左列可以直接导入右列的项目内包，不能反向导入或形成环。这里列的是允许范围，每个子命令只初始化自己需要的依赖。

| 包 | 可以依赖 |
| --- | --- |
| `cmd/aits` | `cli` |
| `cmd/fake-upstream` | `fakeupstream` |
| `cli` | `app`、`config` |
| `app` | `config`、`httpserver`、`relay`、`upstream`、`accesskey`、`store`、`migrations` |
| `httpserver` | `relay`、`requestid`、`apierror` |
| `relay` | `upstream`、`sse`、`usage`、`store`、`accesskey`、`requestid`、`apierror`、`config` |
| `sse` | `usage` |
| `store` | 无项目内依赖 |
| `usage`、`requestid`、`apierror`、`accesskey`、`config`、`upstream`、`migrations`、`fakeupstream` | 无项目内依赖 |

- `app` 是唯一知道全部依赖的地方，用构造函数显式传入依赖，不使用依赖注入框架。
- 只有 `httpserver` 引用 Gin，只有 `store` 引用 GORM，只有 `migrations` 引用 goose。`*gorm.DB` 不传出 `store`。
- 值的归属：网关请求状态、上游调用尝试结果和用量状态的取值定义在 `store`；对外错误码定义在 `apierror`；流的结束原因定义在 `sse`，由 `relay` 映射为持久化的结果值。不为共享常量另建 `common` 一类的包。
- `sse` 和 `usage` 是纯逻辑，只依赖标准库（`sse` 另可依赖 `usage`），不计时、不做 I/O、不写日志。
- `fakeupstream` 不引用网关的任何包，独立构造原始响应和故障，避免同一处协议错误在两端互相掩盖。
- 接口由使用方定义，只在有实际的替换需求时引入，例如规格允许的窄测试。不为每个包预先造接口。
- 本仓库的代码不使用包级可变状态，不在 `init()` 中做注册或初始化。

### 签发访问 Key

**【已确认】** 按[项目负责人 2026-12-12 的决定](../progress.md#访问-key-管理命令)，`aits key create` 由 `app` 直接调用 `accesskey` 生成访问 Key，再调用 `store` 保存记录。签发与鉴权共用格式和摘要算法。签发无需经过 `relay`，`accesskey` 不访问数据库。

```text
签发  cli → app ────→ accesskey   生成明文、前缀和摘要
                └──→ store       保存前缀和摘要，返回记录 ID
鉴权  httpserver → relay ──→ accesskey   解析并计算摘要
                       └──→ store       查询是否有效
```

撤销时怎样定位同一把 Key，见[本地测试访问 Key](runtime.md#本地测试访问-key)。

## 入口、请求标识与写出

**【已确认】** 这一节落实[转发链路的处理顺序](relay.md#处理顺序)和[超时与期限](relay.md#超时与期限)中与 Gin 有关的部分。

- **Gin 的路由设置。** 用 `gin.New()` 创建引擎，运行在 release 模式。关闭 `RedirectTrailingSlash` 和 `RedirectFixedPath`，打开 `HandleMethodNotAllowed`，由 `NoRoute`、`NoMethod` 返回规格规定的 404、405 和 `Allow`。不使用 `gin.Default()`、Gin 的绑定校验和 Gin 自带的恢复中间件。
- **请求标识。** `httpserver` 在路由分派之前，为到达 `/v1/` 的每个请求生成一次 `x-request-id`，存入同一个请求的 context，Gin 的处理器和 `relay` 都从 context 读取。context 的键是 `requestid` 包的私有类型。客户端传入的同名请求头一律不采用。
- **拦截入口。** 直连网关时，只有 `/v1` 和 `/v1/` 下的请求交给 `relay`，其他路径的错误不写网关请求记录。模型路由层的 404、405 和 `relay` 内的 415、401、400 等拦截，都经过 `relay` 提供的同一个拦截入口：用 `apierror` 写出错误体，按[持久化的写入时机](persistence.md#写入时机)写 `rejected` 记录。同一个请求只写一次响应、一条记录。网关不生成 Nginx 自产的错误体；Nginx 报错时网关已建的记录如何收尾，见规格的[结束原因与终态](../features/request-relay/spec.md#结束原因与终态)和 [Nginx 返回的错误](../features/request-relay/spec.md#nginx-返回的错误)。
- **写出适配器。** `relay` 的处理器只使用标准库的 `http.ResponseWriter` 和 `*http.Request`，由 `httpserver` 适配到 Gin。Gin 的写出器实现了不返回错误的 `Flush`，`http.ResponseController.Flush` 遇到它直接返回 `nil`，不会继续向下取底层写出器（Go 1.27.5 `net/http/responsecontroller.go`）。接法如下：
  - 响应头、`WriteHeader` 和 `Write` 委托给 Gin 的写出器，由 Gin 维护状态码和“已提交”标记。适配器在 `WriteHeader` 内同步调用 `WriteHeaderNow`，返回后 `relay` 才标记已提交。
  - 适配器自己实现 `FlushError() error`：先经 Gin 的 `WriteHeaderNow` 提交响应头，再对 Gin 写出器解包得到的标准库写出器调用 `http.ResponseController.Flush`，把真实的错误返回给 `relay`。
  - 适配器实现 `Unwrap`，读写期限经解包链设置到底层连接。中间的任何包装都不能只实现 `Flush` 而截断解包链。
  - “与实际一致”指 Gin 的逻辑提交状态、状态码与 `relay` 走过的路径一致，不表示对端已经收到字节。底层写出失败单独记录，此时响应仍视为已提交，不再改写成别的响应。

  不能只凭 `Write` 不报错就认定写出成功，数据可能在 Flush 时才失败。[任务 04 实测](../features/request-relay/issues/04-stream-relay.md#实施与验证)已覆盖正常写出、写出中断开和慢客户端触发写出期限，后两者均在 Write 返回错误。缓冲区写满能造成阻塞，是否超时看本次写出或 Flush 返回的错误。
- **意外 panic。** `httpserver` 和 `relay` 必须保证同一请求只收尾一次。`relay` 已经接管收尾的请求，恢复入口不再处理。提交前按规格的网关内部错误返回 500，错误码为 `internal_error`。提交后由 `relay` 判断是否还能写错误帧并写入终态。恢复时的日志走与普通日志相同的脱敏规则，不转储请求。`relay` 自己启动的 goroutine 由它自己恢复，把错误交回请求的处理流程。

**04 实现说明。** [请求处理器](../../backend/internal/relay/relay.go)在请求协程中保存 `exchange`，由[收尾逻辑](../../backend/internal/relay/finish.go)按顺序执行 `complete` 和 `finish`。前者恢复转发中的 panic，按 `committed` 和 `streaming` 决定是否还可写错误响应。后者在已预写时尝试更新终态，并输出汇总日志。[Gin 外层](../../backend/internal/httpserver/router.go)仅处理逃逸的异常，只在尚未提交时写 500，并带回已生成的请求标识。外层恢复和请求标识生成失败都只记脱敏错误，不记录 panic 原文。异常恢复分支只做了代码核对。

**提交前取消。** 如果模型处理器完成收尾后仍未提交响应，HTTP 层用 Gin 的 `Hijack` 接管并关闭当前 HTTP/1.1 连接，防止框架自动补发空的 200。已提交的响应不走这条路径。排空到期的处理仍归任务 12。

## 进程生命周期

**截至 04。** [服务入口](../../backend/internal/app/serve.go)收到停止信号后撤销就绪状态，调用 `Shutdown` 等待至多 5 秒，超时调用 `Close`。下文两阶段停止是[任务 12](../features/request-relay/issues/12-restart-and-shutdown.md)的交付目标。

**【已确认】**

- **按子命令装配。** `app` 为每个子命令只装配需要的依赖：`migrate up` 只需数据库；`key create`、`key revoke` 和 `request show` 需要数据库，不启动监听，也不创建上游客户端；`healthcheck` 只访问本机网关的就绪路径；只有 `serve` 要求完整的上游配置。缺少当前子命令所需的配置时立即失败。
- **迁移。** `migrations` 用 goose 的 `Provider`，配合嵌入的迁移文件和 PostgreSQL 会话锁，供 `migrate up` 调用，并提供网关期望的迁移版本。迁移规则见[持久化的访问层与迁移](persistence.md#访问层与迁移)。
- **就绪检查。** 网关在同一个监听端口提供内部就绪路径 `/healthz`，不在 `/v1/`、`/api/` 下，Nginx 不转发它。`aits healthcheck` 在容器内限时访问本机的这个路径，只把预期的成功状态当作就绪。就绪的条件见[运行环境的健康检查](runtime.md#健康检查与启动顺序)：启动清扫已成功，网关不在停止过程中，且每次检查时都能在短时限内连上数据库、迁移版本一致。启动时先完成清扫再开始监听。验收环境为边界场景暴露的网关端口只绑定 `127.0.0.1`，不是对外的安全边界。不新增对外的管理 API。
- **两阶段停止。** 服务进程持有一个平时不取消的请求父 context，并跟踪全部在途请求。请求的 context 不继承收到信号就取消的根 context，否则排空还没开始，在途请求就被取消了。收到 `SIGTERM` 后：
  1. **排空。** 标记为停止中，就绪检查从此失败，包括已经接入的检查请求。调用 `http.Server.Shutdown`，传入以排空时限为期限的 context：它关闭监听和空闲连接，等待活跃连接结束。在途请求继续，排空时限内结束的照常收尾。
  2. **取消剩余请求。** `Shutdown` 的期限到期只结束它自己的等待，不会取消仍在运行的处理器，所以要以“网关停止”为原因取消请求父 context，结束原因记为 `gateway_interrupted`。再单独等待这些处理器结束，等待上限覆盖最坏情况下的错误帧写出、终态写库预算和收尾。这期间数据库连接池和日志保持可用。
  3. **关闭资源。** 处理器全部结束，或等待上限用尽后强制关闭剩余连接，再关闭上游客户端的空闲连接和数据库连接池，进程退出。

  Compose 要为两个阶段留足时间，取值见[运行环境的数据卷与重启验收](runtime.md#数据卷与重启验收)。第一张任务实现启动、就绪和基本的停止，带原因的排空由重启与停止的任务实现。

**【已确认】** 若最先确定的原因是排空到期，按[规格的网关停止分支](../features/request-relay/spec.md#结束原因与终态)关闭连接。`relay` 保留已收到的有效用量，在预算内写入终态，不能补发 `[DONE]`，也不能把停机记成客户端取消。上游断流等其他原因仍按[流式响应](relay.md#流式响应)处理。

**【建议】** 对排空超时的请求，由 HTTP 层在处理器正常返回前中止对应的 HTTP/1.1 连接。若选用 [`Server.ConnContext`](https://pkg.go.dev/net/http#Server)，可由 `httpserver` 持有私有键和一次性关闭操作，`app` 负责挂载钩子。`httpserver` 收到收尾完成的信号后再执行关闭。避免请求处理链主动 `panic`，也避免提前关闭其他仍在收尾的连接。直接返回有让 [Go 的 `finishRequest`](https://go.dev/src/net/http/server.go) 补出成功状态或正常结束块的风险。**【待验证】** 经 Nginx 后客户端实际看到的结果由 [G4](../features/request-relay/issues/12-restart-and-shutdown.md) 核对。

## 存储与流处理的接口

当前事务、读回和重试的实施范围见[持久化的写入时机](persistence.md#写入时机)。

**【已确认】**

- **`store` 的操作。** 按[持久化的写入时机](persistence.md#写入时机)提供以下操作，每个操作内部完成自己的事务：写入 `rejected` 记录；在一个事务中写入两条处理中记录；在一个事务中写入终态；启动清扫；按 `x-request-id` 查验。
- **终态写入。** 两条条件更新放在同一个事务中，按固定的顺序执行，并核对各自影响的行数：
  - 两条都命中一行，并且提交得到确认，才算成功。
  - 两条都没命中时，用一致快照读回，确认库里已是本次写入的同一终态、同样的用量和关联标识，才算成功。
  - 只命中一条时回滚，按写入失败处理，记 ERROR 日志说明数据不一致，绝不只补写其中一张表。

  `store` 把每次写入的结果报告为已提交、确定未提交或结果不明三类，不把“没有影响行”直接当成功。“确定未提交”只说明这一次没有提交，不能抹掉之前某次结果不明的写入，所以后续仍用条件更新重试。终态写库预算和重试次数由 `relay` 持有。结果不明时的处理见[持久化的写入时机](persistence.md#写入时机)第 4 条。“根据写入结果和读回结果决定下一步”写成纯函数，测试见下文“测试”。
- **查验。** `request show` 的每一轮读取都让两张表来自同一个快照：用一条联表查询读取网关请求和上游调用尝试（没有上游调用尝试的 `rejected` 记录也能读出），或者用一个短的只读可重复读事务读完两张表后立即结束。只读本身不改变隔离级别。`--wait` 轮询时每一轮都取新的快照，不在整个等待过程中保持同一个事务，否则会一直看不到之后写入的终态。
- **流处理。** `sse` 提供增量接口：`relay` 从上游响应体读取字节，逐段交给 `sse`，读到结尾或出错时明确告知；`sse` 返回可转发的内容、结束原因和用量。上游响应体由 `relay` 持有、计时和关闭，错误帧由 `relay` 写出，见[转发链路的流式响应](relay.md#流式响应)。

## 编码约定

### 格式与静态检查

**【已确认】**

- 代码用 `goimports` 格式化，本模块的导入单独成组（`-local github.com/bojinyuan00/aits/backend`）。
- `golangci-lint` 的配置显式列出启用的检查器，不依赖默认集合：`errcheck`、`govet`、`staticcheck`、`unused`、`ineffassign`、`bodyclose`、`noctx`、`errorlint`。个别例外用 `//nolint:<检查器>` 加原因。静态检查不能代替对时限、取消和资源释放的验收。

### 检查入口与工具版本

**【已确认】**

- `backend/` 提供一个统一的检查入口，Go 相关的改动都用它检查，入口为 `./check.sh`。它从 `backend/` 运行，依次执行：确认实际的 Go 版本是 1.27.5；`goimports` 格式检查；`go vet`；`golangci-lint`；`go test -race ./...`。
- race 检测要求开启 cgo（[Go race detector](https://go.dev/doc/articles/race_detector#Requirements)），所以 `go test -race` 在开发机上以 `CGO_ENABLED=1` 运行。发布镜像仍以 `CGO_ENABLED=0` 构建，两者分开。
- `goimports` 和 `golangci-lint` 的版本锁定在检查入口中，入口运行时核对二进制的实际版本。`.golangci.yml` 的 `version` 字段只表示配置格式，不能锁定工具版本。
- `go.mod` 声明 `go 1.27` 和 `toolchain go1.27.5`，`go.sum` 入库，容器构建设置 `GOTOOLCHAIN=local` 并以只读模块模式构建。`GOTOOLCHAIN=local` 只会使用当前安装的 Go，不能保证版本正确，所以版本由检查入口和构建镜像的标签共同保证。

### 命名

**【已确认】**

- 包名用一个小写单词，不使用 `util`、`common`、`helper` 这类没有含义的名字。
- 领域标识符与[术语表](../../GLOSSARY.md)一致：访问 Key 写作 `AccessKey`，网关请求写作 `GatewayRequest`，上游调用尝试写作 `UpstreamAttempt`，用量和用量状态写作 `Usage`、`UsageStatus`。不使用同义词，例如 `APIKey`、`UpstreamRequest`。
- 状态值、结束原因和错误码在代码中定义为常量，取值与[持久化的状态枚举](persistence.md#状态枚举)和规格一致，定义位置见上文“包的依赖方向”。

### 错误处理

**【已确认】**

- 补充了操作上下文、且调用方需要判断底层原因时，用 `fmt.Errorf("...: %w", err)` 包装。不希望调用方依赖的内部错误（例如驱动的错误类型），在包的边界映射为本包定义的错误。判断错误用 `errors.Is` 和 `errors.As`，不比较错误字符串。
- 对外的错误响应和错误帧只由 `apierror` 生成，错误码与规格一致，内部错误原文不进响应体。
- 请求路径中不主动 `panic`，意外 panic 的处理见上文“入口、请求标识与写出”。

### context 与并发

**【已确认】**

- 需要 `context.Context` 的函数把它作为第一个参数，不存进结构体。谁创建派生的 context，谁负责取消；谁启动 goroutine 或计时器，谁负责回收。请求结束时不留下仍在运行的 goroutine。
- 请求、网关停止和终态写库是三种不同的 context：请求的 context 随客户端断开取消；停止时的取消见上文“两阶段停止”；终态写入用 `context.WithoutCancel` 脱离请求的取消，再加上终态写库预算，见[持久化的写入时机](persistence.md#写入时机)。
- 每次数据库访问和上游调用都有期限。各阶段时限的含义和所有者见[转发链路的超时与期限](relay.md#超时与期限)，同一个时限只在一处设置，不在 `http.Transport` 和处理链中重复叠加。
- 第一个结束原因只记录一次，并发写入要加锁或用 `sync.Once`。当前[阶段计时器](../../backend/internal/relay/timeout.go)只调用取消函数，终态只由请求协程写入。不得依靠停止计时器来推断已启动的回调已经退出。

### 日志

**【已确认】**

- 使用标准库 `log/slog`，以 JSON 格式输出到标准输出，级别由配置决定。字段名固定，没有值的字段省略。
- 每个网关请求在 `relay` 的收尾处写一条汇总日志，只在这一处写。字段包括 `request_id`、`endpoint`、`is_stream`、`status`、`http_status`、`outcome`、上游名称和耗时。终态写库失败或无法确认另写一条 ERROR 诊断日志，内容见持久化的写入时机。
- 日志的内容限制见[持久化的数据保留与隐私](persistence.md#数据保留与隐私)。另外：访问 Key 明文、上游凭据和上游地址不进日志；不直接打印上游返回的或可能包含上游地址的错误对象。来自客户端的路径不原样记录：匹配到路由时记录路由模板，例如 `/v1/chat/completions`；没有匹配时只记录去掉查询串、限制长度后的路径。上游错误对象中提取的元数据同样限制长度。当前[错误体读取](relay.md#提交前的上游错误)只在汇总日志增加 `error_body_bytes`，不记录上游提供的错误字段。

[任务 07](../features/request-relay/issues/07-timeouts.md)的汇总日志在能确定上下文超时来源时增加 `timeout_phase`，取值为 `stream_header`、`non_stream`、`stream_idle`、`stream_max`。拨号和 TLS 超时按传输错误类型判断，不从错误原文推断阶段。排查时同时核对 `outcome` 和上游原状态，例如上游 408 为 `http_error`。

### 配置

**【已确认】**

- 启动时一次性加载为一个配置结构并完成校验，之后显式传给需要的模块，不使用全局变量。校验失败时进程以非零状态退出，错误信息指明哪一项有问题，但不打印配置值。
- 校验至少包括：YAML 中的未知字段；必填项为空；对外模型名重复；模型引用了不存在的上游；时限不是正数；规格和设计稿要求的、网关自身各时限之间的大小关系。网关看不到 Nginx 的实际参数，不在启动时检查网关期限与 Nginx 读超时的关系，这个关系由验收配置和部署配置按[转发链路的超时与期限](relay.md#超时与期限)中的公式取值保证。
- 时长用 Go 的时长字符串表示，例如 `500ms`、`30s`。环境变量覆盖 YAML 的同名项，变量名统一以 `AITS_` 开头，YAML 路径到变量名的映射规则在配置包中统一实现。配置的来源和密钥的存放见[运行环境的配置与密钥](runtime.md#配置与密钥)。

### 时间与标识

**【已确认】**

- 写入数据库和查验输出的时间都用 UTC，数据库列为 `TIMESTAMPTZ`。耗时和预算用同一进程内的单调时钟计算，不用两个墙上时间相减。跨容器的时限由验收脚本用宿主机的时钟测量，见[规格的时限的测量方法](../features/request-relay/spec.md#时限的测量方法)。
- `x-request-id` 的格式是 `req_` 加 UUIDv7，只在入口生成一次。[任务 01](../features/request-relay/issues/01-skeleton-and-acceptance-env.md#实施与验证)已核实 Go 1.27.5 标准库提供 `uuid.NewV7()`，`requestid` 直接调用。生成失败时按网关内部错误处理。
- 访问 Key 的随机部分用 `crypto/rand` 生成，强度见[持久化的访问 Key](persistence.md#access_keys-访问-key)。

### HTTP 与 JSON

**【已确认】**

- 请求体的解析、判重、校验和改写按[转发链路的处理顺序](relay.md#处理顺序)，用同一次解析完成。解码成 map 会把重复的键合并掉，所以 `model`、`stream` 的重复要在合并之前识别。不把请求反序列化成结构体，以免丢掉扩展字段。
- 用量的整数按原值精确解析，不经过 `float64`，规则见[持久化的用量提取规则](persistence.md#用量提取规则)。
- 出站请求共用 `upstream` 中配置好的客户端，不使用 `http.DefaultClient`。响应体读完或出错后都要关闭，停止时关闭空闲连接。连接设置见[转发链路的出站连接](relay.md#出站连接)。
- 运行镜像带系统 CA 证书，用于验证上游的 HTTPS。企业内部 CA 按获准的环境另行配置，不进仓库。

### 数据访问

**【已确认】**

- 遵守 [AGENTS.md 技术约定](../../AGENTS.md#技术约定)中的 GORM 规则。终态写入等条件更新用显式 SQL。
- 迁移文件用 goose 的顺序编号命名，例如 `00001_init.sql`。已在任何环境中成功执行过的迁移不再修改，改动写成新的迁移；执行失败、已回滚的迁移可以修正后重新执行。

### 注释与语言

**【已确认】**

- 注释用中文，只写代码本身表达不了的约束，例如协议规定、规格条款或并发前提，必要时链接到规格或设计文档的章节。不写复述代码的注释。
- 导出标识符需要文档注释时，以标识符名开头。
- 错误字符串和日志消息用英文，小写开头，不加句号。这是本项目的约定，便于检索，并与第三方库的输出保持一致。

### 测试

**【已确认】**

- 测试切入点以规格为准，见[测试切入点](../features/request-relay/spec.md#测试切入点)：黑盒验收覆盖场景矩阵，`sse` 包单独测试，写库故障用验收库里的触发器注入，网关代码里不加测试钩子。
- `sse` 的测试放在外部测试包 `sse_test` 中，只通过公开接口输入字节流、断言输出，用表格驱动组织用例。
- 规格允许的例外只有“终态写入提交结果不明”的处理：把“根据写入结果和读回结果决定下一步”写成纯函数，用表格驱动的窄测试覆盖已提交、确定未提交、读回确认、读回失败、只命中一条和预算用完等分支，只测试决策，不做数据库替身。确定回滚和写库与响应的先后顺序由验收的 G7、G8 证明。其他包不单独编写单元测试；需要为新模块单独测试时，先修订规格的测试切入点。
- `NULL` 与 `0` 的区分由验收中的用量场景经查验输出覆盖：显式的 `null`、整数 `0` 和字段缺失各自单独断言，查验命令不补默认值。
- 测试不连接真实上游，不读取 `.env`。

## 验收工程

**【已确认】**

- `acceptance/` 是一个独立的 uv 项目，用 Python 编写，pytest 组织用例，OpenAI Python SDK 锁定为 3.66.0，与规格核对过的源码版本一致。`pyproject.toml` 写明 Python 版本约束和 uv 版本要求，`.python-version` 固定一个仍受支持的 CPython 版本，`uv.lock` 入库，运行时使用 `uv run --locked`。虚拟环境和缓存目录加入 `.gitignore`。
- 构造原始 HTTP 请求的用例（例如 B9、B14、G7）用标准库，或把所用的 HTTP 客户端声明为直接依赖，不依赖 SDK 间接引入的包。
- [验收环境](runtime.md#验收环境)要求的包装入口是 `acceptance/` 中的一个 Python 模块，测试和命令行共用它执行全部 Compose 操作。它从自身的文件位置定位仓库根目录；需要直接操作容器时（例如 G5 的 `docker stop`），先通过固定的 Compose 项目查出容器 ID，不按名字猜测。
- 写库故障注入用的触发器、开关表和序列，以 SQL 文件放在 `acceptance/sql/`，不进迁移目录。安装、授权和复位的要求见规格的测试切入点。
- 用例名带场景矩阵的编号，例如 `test_b9_...`，验收报告能直接对应到规格中的场景。

任务 07 时的验收工程如下。后续用例按对应任务加入，`sql/` 留到任务 11 创建。

```text
acceptance/
├── pyproject.toml / uv.lock / .python-version
├── harness/
│   ├── compose.py           测试和命令行共用的 Compose 包装入口
│   └── relay.py             签发 Key、控制假上游、查验记录和日志
├── tests/
│   ├── conftest.py          按模块启动环境，按用例签发和撤销临时 Key
│   ├── test_startup.py      隔离、迁移与就绪
│   ├── test_nonstream.py    非流式转发、鉴权与查验命令
│   ├── test_ingress.py      路由、请求校验与上传边界
│   ├── test_stream.py       SSE、错误帧和写出失败
│   ├── test_usage.py        流式与非流式用量、有效份数和整数边界
│   ├── test_upstream_errors.py  提交前错误、重试头、错误体与非流式响应边界
│   └── test_timeouts.py     保活、分阶段超时、专用配置与代理预算
└── fixtures/fail.sql        G6 故意失败的迁移内容
```

[G6](../features/request-relay/spec.md#g-重启与中断) 要验证故意失败的迁移。正式迁移嵌入网关二进制，验收入口把 `backend/` 的构建所需文件复制到临时目录，只在副本中按最高迁移版本加一生成失败迁移，用独立标签构建验收镜像。验收结束后恢复正常镜像并复位验收环境。这样不会把故障带进常规镜像，也不用在网关内增加测试开关。

## 前端

**【已确认】** V1 开工时创建 `frontend/`，技术栈另写 ADR 决定。已确认的分离方式见 [ADR-0004](../adr/0004-frontend-backend-separation.md)。前端目录、接口协作和分工示例见[前端设计](frontend.md)。

## Agent 规则

**【已确认】** [`.cursor/rules/go-backend.mdc`](../../.cursor/rules/go-backend.mdc) 是本文要点的摘要，匹配 `backend/**/*.go`。两者不一致时以本文为准，修改本文时同步更新这份规则。[任务 01](../features/request-relay/issues/01-skeleton-and-acceptance-env.md#实施与验证)已核对匹配与不匹配的文件。Cursor 是否实际附加规则仍【待验证】。
