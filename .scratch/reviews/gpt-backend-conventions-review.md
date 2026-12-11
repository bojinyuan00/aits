# AITS M01 前后端分离与后端工程约定评审

> 本文是 GPT（GPT-6.2-Sol）对 ADR-0004、后端工程约定和 Cursor 规则的评审报告存档，评审要求见[评审简报](backend-conventions-review-brief.md)，作为决策依据保留，不是正式来源。状态：已归档，正文保持原样。

已审阅 ADR-0004、backend.md、Cursor 规则及其与 M01 规格、运行环境和持久化设计的接口。**建议保留现有总体方案，暂缓确认工程稿及进入 /to-tickets**，先明确 Gin 入口和可报告写出错误的适配器、进程启停与探针的所有者、事务提交结果不明时的读写接口，以及复现 Go 检查所需的工具链。以下阻断可用几段文档和一张首批任务的验证清单解决，定稿后即可拆任务，真正的 Gin 断开传播和端到端行为留给实施验证。

本轮只读，文档检查通过 25 份，回归测试 8 项通过，git diff --check 未报告问题。工作区在本轮测试前已有一个 Python 缓存文件，测试禁用字节码写入并核对前后未变，所以没有本轮生成的缓存可删。未运行项目容器、未连接真实上游，也未在 Cursor 客户端实测规则加载。

## 阻断

### 1. 把入口错误、请求标识、可观测写出和 panic 收尾写成同一个接口约定

**位置**  backend.md「包的依赖方向」75 行、「错误处理」105–106 行、「HTTP」136–138 行，relay.md「超时与期限」77 行，spec.md「网关返回的错误」「结束原因与终态」，Cursor 规则第 14、22、29 行。

**问题与依据**  `relay` 用 net/http 接口，可以独立于 Gin，但 Gin 的 WrapH 仍把 c.Writer 传给 handler。Gin writer 实现的 Flush 没有错误回报，Go 1.27.5 的 ResponseController 在找到 Flusher 时先执行它并返回 nil，不会再 Unwrap。只限定参数类型不会解决底层错误可见性。直接绕过 Gin writer 写底层也可能让 Gin 的状态和已提交判断失真。Gin.New 默认开启尾斜杠重定向并关闭 405 自动处理，如果只写 New 和显式中间件，规格要求的统一 404/405、Allow、请求标识及路由层拦截记录不会自然成立。默认恢复也只负责框架级响应，Gin 的恢复请求转储实现只遮蔽 Authorization，应用的正文和 header 日志限制不能委托给它。提交后若另有恢复中间件直接写 500 或 SSE 帧，还可能跳过或重复 relay 的一次收尾。独立的 requestid 模块本身合理，缺的是调用位置、上下文递交以及路由拒绝与 relay 如何共同记录。[Gin WrapH](https://github.com/gin-gonic/gin/blob/master/utils.go#L54-L59) · [Gin writer](https://github.com/gin-gonic/gin/blob/master/response_writer.go#L57-L59) · [Gin Flush](https://github.com/gin-gonic/gin/blob/master/response_writer.go#L135-L141) · [Go ResponseController](https://github.com/golang/go/blob/go1.27.5/src/net/http/responsecontroller.go#L46-L61) · [Gin 路由默认值](https://github.com/gin-gonic/gin/blob/master/gin.go#L206-L229) · [Gin 恢复](https://github.com/gin-gonic/gin/blob/master/recovery.go#L52-L109)

**建议改法**  在 backend.md 固定一个实现方向：由 httpserver 在路由分派前为到达模型路由范围的请求生成一次 ID，经同一 *http.Request 的 Context 交给 Gin 与 relay，模块只用私有类型 key，外来同名头不可信。关闭会绕过契约的自动重定向，显式配置 405、NoRoute/NoMethod 并保留 Allow。路由层经注入的拒绝处理入口复用同一 apierror 和拦截记录规则，禁止双重写入，Nginx 自产错误仍按规格。httpserver 提供保留 Gin 提交/写入跟踪、可传递 deadline 并可回传底层 Flush 错误的适配器，或明确定义另一条有相同保证的 net/http 写出路径。不要把只检查 Write 当成已验证的成功路径，缓冲区可能在 Flush 才遇到错误。panic 按未提交与已提交分流，已提交时复用 relay 的单次终态与写出可用性判断，日志通过脱敏入口。首批任务指定用锁定 Gin 版本在真实 HTTP 连接上验证提前断开和慢写超时，沿用已经批准的验收切入点。文档保留运行结果【待验证】，拆任务前只需敲定所有者、接口及证据。

### 2. 使组装、健康检查和优雅停止有明确所有者

**位置**  backend.md「后端目录」32–42 行、「包的依赖方向」74–80 行、「context 与并发」「依赖与构建」，runtime.md「健康检查与启动顺序」「数据卷与重启验收」「请求查验入口」「镜像与构建」。

**问题与依据**  图中 app 负责启停服务，cli 负责参数和输出，尚未明确每个二进制、子命令分别创建哪些资源。规则“cmd/ 只调用 app 和 cli”按字面覆盖专用假上游，新增 migrate 镜像目标也与后文 gateway/migrate 共用镜像相抵牾。healthcheck 是独立短进程，能连 DB 和看版本也不能获知服务进程是否完成启动清扫或正在排空。单靠 http.Server.Shutdown 超时也不会自动取消正在运行的 handler。直接使用收到 SIGTERM 即取消的根 context 作为所有请求父级，则会在排空前取消请求并破坏 G4。后两项都会影响规格已经确认的就绪与排空行为。[Go 1.27.5 Server.Shutdown](https://github.com/golang/go/blob/go1.27.5/src/net/http/server.go#L3260-L3327) · [Go context.WithoutCancel](https://pkg.go.dev/context#WithoutCancel)

**建议改法**  写出 `cmd/aits → cli → app` 或等价的单向链，并明确 `cmd/fake-upstream → fakeupstream` 独立入口。由 app 为各子命令装配最小依赖：库迁移、查验和 Key 管理用 DB 配置，不启动监听或上游客户端，服务启动才要求完整上游配置。统一 Dockerfile 为 gateway/migrate 共用同一镜像、副命令不同，假上游单独目标。探针 CLI 访问服务进程内部的有界就绪端点，服务在迁移版本匹配且清扫成功后才就绪，排空时退出就绪，恢复数据库后按 runtime 契约恢复，健康路径不在 Nginx 对外分流中。规定 SIGTERM 的两个阶段：拒接新请求、让在途请求按既定时限排空，期限到后用可辨认的停机原因取消剩余请求，在终态写库预算内等待处理器，最后关闭连接池。不要新增一个 M01 公共管理 API。

### 3. 给 store 和纯流解析写最小的单向接口，修正提交不明的读写保证

**位置**  backend.md「后端目录」「包的依赖方向」76–80 行、「数据访问」「测试」，persistence.md「写入时机」139–151 行、「查验输出」，spec.md「模块划分」「测试切入点」第三点及 G7/G8。

**问题与依据**  store 封装 GORM 和事务与持久化契约相容，但“事务在方法内开始和结束”还不足以区分一对事务内更新与两次独立更新，也没定义失败结果由谁分类、谁分配预算。persistence.md 146 行把非加锁读见 in_progress 当成确定未提交，PostgreSQL Read Committed 普通 SELECT 可能在前一次事务的 COMMIT 尚未对外可见时读到旧版本。CLI 如果先查请求再用另一条普通 SELECT 查尝试，也可能把提交前和提交后的字段拼在一起，G7/G8 的快照就不可靠。流模块无 I/O 但“输入字节流”容易被实现为拿住上游 Body，此时上游关闭、限时、EOF 处理的所有权需要说清。绝对禁止单一实现接口，与规格允许用单项测试模拟 COMMIT 结果不明存在冲突。[PostgreSQL Read Committed](https://www.postgresql.org/docs/18/transaction-iso.html#XACT-READ-COMMITTED) · [GORM 事务](https://gorm.io/docs/transactions.html) · [GORM 更新及影响行数](https://gorm.io/docs/update.html)

**建议改法**  在 backend.md 写一页内的调用契约：store 提供完整的拒绝建档、成对预写、成对终态写入、恢复清扫及双表查验。一次预写/终态各自只占一个事务，两次条件更新都校验行数，一边缺失就回滚，同一终态已经提交则读回验证，不按无影响行数直接当成功。由 store 对调用者报告已提交、确定未提交或未知，由 relay 持有终态预算和重试策略（也可由 store 持有此次整个预算，选择一处）。使用一致快照返回查验结果。UNKNOWN 后普通读得到处理中只能作为条件重试的输入，不能确认原提交失败。保留条件更新，让事务锁和条件重校验处理尚在完成的提交，超过预算仍记未确认。goose 由受控迁移入口用显式 Provider、嵌入的迁移 FS 和会话锁组合，应用包无需取得 GORM 句柄。sse 采用由 relay 喂字节与明确 EOF 的增量接口，或约定受控 Reader 由 relay 持有和关闭，处理器单独负责超时、落库、脱敏错误帧。接口规则改为“有实际替换需求时由使用方定义”，允许规格已有的提交不明单项测试使用私有窄接口或函数夹具，或用代码评审覆盖，保持黑盒不加故障钩子的已确认范围。[goose Provider](https://github.com/pressly/goose/blob/v3.29.0/provider.go) · [goose 会话锁选项](https://github.com/pressly/goose/blob/v3.29.0/provider_options.go)

### 4. 区分发布构建和 race 检查，让首张任务有可复现入口

**位置**  backend.md「格式与静态检查」88–90 行、「依赖与构建」169–171 行，runtime.md「镜像与构建」，Cursor 规则第 39 行。

**问题与依据**  发布镜像 CGO_ENABLED=0 合理，Go race detector 则要求启用 cgo，非 Darwin 环境还要求 C 编译器。当前稿件只要求跑 go test -race，没有说在何处、用哪套环境跑，直接复用镜像构建入口不会工作。go.mod 的 toolchain 是建议值，GOTOOLCHAIN=local 让 go 使用当前二进制，并不能强制本机和自动检查环境等于 Go 1.27.5。独立子模块下 vet/lint/race 也应明确从 backend/ 运行。golangci-lint 配置的 version 表示配置格式版本，不能锁定执行的 linter 二进制。[Go race 要求](https://go.dev/doc/articles/race_detector#Requirements) · [Go toolchain](https://go.dev/doc/toolchain) · [golangci-lint 配置](https://golangci-lint.run/docs/configuration/file/) · [golangci-lint Go 版本支持](https://golangci-lint.run/docs/welcome/faq/#which-go-versions-are-supported)

**建议改法**  在工程约定写一条统一检查入口的工作目录、环境和版本验收条件。从 backend/ 运行，预检实际 Go 精确版本，开发机或构建检查阶段用 CGO_ENABLED=1 的受支持环境跑 race，部署构建仍用 CGO_ENABLED=0。将 golangci-lint 工具版本、goimports 版本固定于可共享的安装/检查入口，在首张任务实际校验 binary 版本与 Go 1.27 支持，.golangci.yml 只存规则版本与选择。这里不要求拆任务前先建 CI 或安装依赖，要求任务能按一致环境完成。

## 建议

### 5. 把依赖方向变成一张短清单，保留对 M01 有价值的拆分

**位置**  backend.md「后端目录」「包的依赖方向」，spec.md「模块划分」。**问题与依据**  目录已覆盖规格的大部分模块，入口 Nginx 由 deploy/nginx、假上游与验收分别有归属。现有规则约束了 Gin/GORM 的引入点，但没明确容易反向依赖的状态和值类型。推断：如果 relay 和 store 分别定义状态枚举，或 sse 回头引用 relay 的结束类型，首次分工会发生循环或重复常量。**改法**  约定 cmd→cli→app，app 组装 httpserver/relay/config/store/upstream，httpserver 可持有注入的标准 handler 和拒绝/恢复入口，relay 消费 store/upstream/sse/usage/accesskey/requestid/apierror，sse→usage，store 可消费 migrations 的嵌入 FS。usage、requestid、accesskey、apierror 及持久化状态类型不反向依赖处理链。状态码归属按语义收敛到一个薄声明点，内部协议结束原因由处理链映射到持久化状态，避免为了共享常量再建泛用 common。首批任务不需给每个单包预造接口。保留独立的 SSE、usage、store 及上游客户端，apierror 和 requestid 有两个真实入口共享，合理。假上游应继续独立造原始响应和故障，不复用本方解析器，普通工具包共享可按实际需要判断，避免复制生产协议逻辑。此项粒度判断属于设计推断，以上述规格的交叉调用和本地工程稿为依据。

### 6. 编码约定需补少量可检查的契约

**位置**  backend.md 第 84–153、165–171 行，relay.md「处理顺序」「超时与期限」，persistence.md「数据保留与隐私」。**问题、依据和改法**  

- **格式与 lint。** goimports 可完成 gofmt 风格的格式化，独立本模块导入组要显式提供模块前缀。errcheck、govet、staticcheck、unused、ineffassign 适合作为基线，bodyclose、noctx、errorlint 对本项目有针对性。显式列 enabled/default 方案，避免升级后默认集合变化。对安全关闭、回滚和已有 sentinels 的少量例外写明原因，lint 不替代时限传播、异步结束和资源释放的验收。独立 go vet 与 golangci-lint 的 govet 有重叠，保留两条也可，统一执行时不要使配置不同而互相否定。[goimports](https://pkg.go.dev/golang.org/x/tools/cmd/goimports) · [golangci-lint 配置](https://golangci-lint.run/docs/configuration/file/)
- **错误与 context。** Go 源码能表达 %w 并使 errors.Is/As 可见，但“向上返回都包一层”会让内部驱动类型成为调用者依赖。约定在有实际操作上下文、且允许调用者判断底层原因时包装，其余直接返回或在包边界映射为类型化错误。保留 Context 首参并区分请求、停机、独立写库预算，谁创建派生 context 谁取消，谁启动计时器/worker 谁收回。注明上游分阶段超时和总体期限分别由哪一处管理，避免应用和 transport 双重覆盖。恢复仅在请求/worker 所属的 goroutine 范围内有效，受控 worker 返回错误交给 owner，继续遵守不在生产代码加测试钩子。[Go errors](https://pkg.go.dev/errors) · [Go context](https://pkg.go.dev/context#WithoutCancel)
- **日志与命名。** 结构字段比消息措辞更重要。明确汇总日志由唯一位置产生，DB 写失败或未能确认是诊断事件，不必取消已有的 ERROR，request_id、出站名称、已提交 HTTP 状态、持续时间及状态可空时约定省略或 null。日志不打印任意错误对象或用户可控 path/query 原值，涉及 endpoint 只用已经约定的受控、限长、经脱敏字段。若提取上游 error.type/code，也应走已允许的标签或脱敏限制，第三方字符串本身不保证无敏感信息（推断）。中文注释和导出注释保留，错误小写、不加句号可作 Go error 风格，日志固定英文可作为项目约定而非库行为要求。[Effective Go](https://go.dev/doc/effective_go) · [Go slog](https://pkg.go.dev/log/slog)
- **配置、时间和 ID。** 补 YAML/环境值映射、重复模型名、空值、未知项及非正时限的验证，常规和验收命令只要求各自所需配置，同一版本使用一个构建/日志的默认值来源。时间字段在服务端按 UTC 输出且数据库仍用 TIMESTAMPTZ，耗时和预算用同进程单调时钟，验收跨容器只用宿主时钟。requestid 生成 `req_+UUIDv7` 已确认，明确从入口生成，校验生成失败分支和串行化，若使用依赖应固定已实现 UUIDv7 的版本，避免自行实现。Key 生成独立保留已确认的随机强度。[PostgreSQL 时间类型](https://www.postgresql.org/docs/18/datatype-datetime.html#DATATYPE-TIMEZONES) · [Go 时间的单调时钟](https://pkg.go.dev/time#hdr-Monotonic_Clocks) · [RFC 9562 UUIDv7](https://www.rfc-editor.org/rfc/rfc9562.html#name-uuid-version-7)
- **HTTP 与 JSON。** 把 HTTP 协议边界继续引用 relay.md，以一次解析同时做顶层字段判重、校验和改写。默认 map 解码会折叠重复键，需在折叠前识别 model/stream，使用精确整数解析用量及做 EOF/字节上限判断，不要因技术约定转成强类型请求而丢弃扩展字段。配置好的出站客户端要共享、关闭响应体并按服务生命周期清理连接池。非 root 精简运行镜像保留系统 CA 供 HTTPS 验证，合法企业 CA 按环境授权配置。Go模块锁定、go.sum 和容器构建的只读模块模式在首张任务写明。[Go JSON](https://pkg.go.dev/encoding/json#Unmarshal) · [Go SystemCertPool](https://pkg.go.dev/crypto/x509#SystemCertPool) · [Go Modules](https://go.dev/doc/modules/managing-dependencies)
- **迁移与 Go 包状态。** 同意禁止应用包用 init 做业务注册，标准库或第三方生命周期不属于本仓库约束。采用 SQL 迁移和显式 goose Provider，已在任何环境成功执行的迁移以新文件演进。已执行成功的迁移不改，与失败迁移在回滚后修正并重新运行并不冲突。启用实际的会话锁并引用 persistence.md，避免两处各维护同一细节。[goose Provider](https://github.com/pressly/goose/blob/v3.29.0/provider.go) · [goose 选项](https://github.com/pressly/goose/blob/v3.29.0/provider_options.go)

### 7. 测试范围、验收工程与 Cursor 摘要

**位置**  backend.md「测试」「验收工程」「Agent 规则」，spec.md 262–284 行、A5–A13、G7/G8，runtime.md「验收环境」，.cursor/rules/go-backend.mdc 1–39 行。**问题、依据和改法**  

- 主验收、sse_test、测试专用触发器并继续禁止生产钩子，与规格一致。提交结果不明的例外应写“单项测试或代码评审”，限定读回/条件重试而非扩大到任意 store 单测。触发器只能证明已回滚，专用序列在回滚后仍消耗，G7 的屏障按规格证明 HTTP 完成次序。可取测试异常路径的私有函数或代码评审，Cursor 第 38 行补这一已确认例外。A5–A13 经 HTTP 请求→PostgreSQL→查验 CLI 已足以覆盖写入和读出 NULL/0，前提是 JSON 显式 null、整数 0 及字段缺失的断言各自独立。CLI 不计算或补默认 0，故无需新增生产层测试入口。[PostgreSQL 序列](https://www.postgresql.org/docs/18/functions-sequence.html) · [GORM 零值更新](https://gorm.io/docs/update.html)
- Python、pytest、uv、SDK 3.66.0 合适。该 tag 声明 Python ≥3.10，依赖 HTTPX2，验收脚本若直接使用额外 HTTP 客户端应声明为直接依赖，或用标准库构造 B9/G7 等原始 HTTP 用例。把 `acceptance/` 定为项目根，选择仍受支持的 CPython 版本并同时写入项目版本约束和 .python-version。固定 uv 工具版本，验收入口使用锁文件校验模式如 `uv run --locked`，临时虚拟环境/缓存按仓库规则忽略。触发器 SQL 放 acceptance/sql 合理，包装入口从文件位置定位仓库根、按 runtime 传白名单环境和固定 Compose 项目、配置、合成 env 文件，每个操作重复相同参数。G5 的 Engine stop/start 从这个项目解析容器 ID，禁止仅由服务名猜容器。触发器、开关和锁仅在迁移后安装于已确认的合成数据库，给测试角色必要权限，异常退出也要清理，G8 重启前复位。测试 SDK 传显式合成访问 Key 和假上游相关入口，线上联调另按已有授权路径。这里无需更改运行环境已经确认的隔离规则。[SDK tag 依赖](https://github.com/openai/openai-python/blob/v3.66.0/pyproject.toml#L5-L24) · [uv 锁定和同步](https://docs.astral.sh/uv/concepts/projects/sync/#automatic-lock-and-sync)
- Cursor 规则 39 行，长度合适，`globs: backend/**/*.go` 与后端 Go 目录对应。项目规则是匹配文件进入 Agent 上下文时应用，验证时应从仓库根打开，在 Cursor 里引用一个匹配文件和一个非匹配文件检查作用域，未实际验证时标预期。第 13 行“代码只放 internal、cmd 只调用 app/cli”遗漏两个 main 及假上游专用入口，第 16 行漏了 sse 可引用项目内部的 usage，第 18 行接口限制需同步上述窄测试例外，第 39 行“提交前必跑 Go 检查”增加了正式文档没设的时点，也可能让纯文档提交卡在尚无 Go 模块时，应改成 Go 改动的共享检查入口并标工作目录。其余摘要大体准确。可追加极短的提醒，引用 ingress/Flush 适配器、启动和关闭所有权、配置校验并指向正式章节，不需要复制业务细节。公开产品的现行规则帮助页说明 glob 匹配及上下文引用，仓库中没有实际加载证据。[项目规则与 glob](https://cursor.com/docs/rules)

### 8. 前后端分离和文档来源保持最小承诺

**位置**  ADR-0004 第 3–27 行，backend.md「仓库布局」「前端」，runtime.md「V1 入口」，AGENTS.md 37 行，docs/README.md、docs/progress.md。**问题、依据和改法**  

- 支持同仓按顶层目录划分、独立构建、同域分流及先共用一个网关进程。这里共用的是部署进程和可复用的底层存储，各组 handler 与鉴权独立。对当前规模，这减少横跨仓库和环境的协调，属于推断。明确同源要求 scheme、host、port 都一致，开发时若需要独立开发服务器，可以以后用同源代理，现阶段不定框架、CORS 策略或会话实现。ADR 中“跨仓库无法一次变更”宜说明缺少同一次原子提交，以保留技术上的可行性事实。[RFC 6454 同源](https://www.rfc-editor.org/rfc/rfc6454.html#section-4)
- M01 只固定已有 `/v1/` 和 gateway 名称，Nginx 用清晰的模型 API location 及对应 SSE 参数，保证 proxy_pass 的 URI 拼接保留前缀。为日后 `/api/` 和静态路由保留分开的 location 形态即可，不新增假控制台、Cookie、前端目录占位、前端容器或共享类型生成。V1 若引入 Cookie，会话入口范围、Path、SameSite、Secure、CSRF 处理届时按登录路由决定，Cookie Path 不是安全隔离边界。静态发布作为当前建议可接受，若 V1 需求选择 SSR，重审前端部署，避免误读为必须选 SPA 或禁止预生成页面。前端与后端不手工共享实现可保留，接口生成类型仍是 V1 的备选。[Nginx proxy_pass URI 规则](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_pass) · [RFC 6265 Cookie Path](https://www.rfc-editor.org/rfc/rfc6265.html#section-4.1.2.4)
- 地图已链接新增 ADR、工程稿、Cursor 规则和简报，路径符合命名。进度页正确区分规格已确认和工程稿待审，不过 AGENTS.md 已把 Proposed 的仓库布局说成当前强制约定。确认之前把已定的独立构建与待定的目录、同域和共进程分开表述，确认后再同步 ADR 状态、backend.md 标注、进度和地图。仓库与包布局由 backend.md 维护，ADR 写长期权衡，runtime 链接入口决策并只写运行细节，AGENTS.md 生效规则只链接工程稿。Cursor 摘要保留指向的正式来源。进度页第 27 行“.gitignore 只忽略 .env 类密钥”已与仓库生成文件忽略项口径不同，改成只说明密钥和草稿的版本控制决定。M01 以 specs 和设计链接为准，避免在工程草稿复写整个验收契约。

## 待决策

- **运行就绪接口的收口方式**。backend.md「后端目录」和 runtime.md「健康检查与启动顺序」。选择一个仅供容器内探针调用的服务端点或同等可观察进程状态的载体。推荐端点和现有 healthcheck CLI 配合，避免引入公共查询。判断条件按阻断 2，停止和恢复采用同一规则。
- **终态读回测试与存储字段类型落位**。backend.md「包的依赖方向」「测试」，persistence.md「写入时机」。采用已允许的窄单项测试，或由明确评审条目覆盖前一次 COMMIT 应答丢失和重复终态。保留 store 接口的小范围稳定类型和值映射。推荐私有函数/窄接口测试配既有 DB 黑盒验证，免引入可切换生产数据库假实现。
- **其余技术版本和 V1 细节的决定时机**。backend.md「依赖与构建」「验收工程」「前端」，ADR-0004「留待 V1 决定」。M01 首张任务按阻断 4 记录 Gin、GORM/pgx、goose、格式化器、lint、Python 和 uv 的实际版本、Go 模块路径及 UUIDv7 依赖，满足当前锁定 Go/SDK。对照 RFC 和源实现选择 UUID 库即可，是否调整路由分组等 V1 接口面留到会话与前端选型评审。前端框架及发布方式不作为 M01 拆任务前置条件。

## 与草稿方案的分歧

- 标准库 handler 接口可以保留，单靠 Gin WrapH 无法获得可报告错误的 Flush 语义，需要显式适配并沿用原验收切入点验证。
- 一次事务由 store 封装值得采纳，但提交不明时普通读到旧行，不能直接判成确定未提交，重试依靠有界、幂等条件更新及一致读回。
- 不建议把“没有第二个生产实现”写成一律禁止窄接口，规格允许的 COMMIT 结果不明有真实的测试替换需求。
- 依赖检查需要锁真实工具、工作目录和 race 环境。统一入口应覆盖 Go 相关改动，CGO_ENABLED=0 仍用于发布镜像。
- 建议确认 ADR 的同仓、同域分流和单进程方案前先修状态引用。M01 只预留已经确定的路径与服务边界，前端静态发布与会话细节仍可按 V1 的需求复核。
