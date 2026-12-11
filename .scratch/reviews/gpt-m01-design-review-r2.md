# AITS M01 修订稿第二轮独立评审

> 本文是 GPT（GPT-6.2-Sol）对 M01 修订稿第二轮评审的报告存档，作为决策依据保留，不是正式来源。状态：已归档，正文保持原样。文中提到的验收草稿已并入[正式规格](../../docs/features/request-relay/spec.md)并删除。

已完成对 M01 验收草稿、三份架构文档及文档体系的独立只读评审，并在得出独立结论后与 Antigravity 首轮报告对照。**结论是暂缓生成正式规格与开工**，阻断集中在响应提交与协议错误、错误映射、超时及取消、终态记账、单次调用与验收拓扑。项目负责人补齐下列行为、结果和验收口径后即可生成规格，真实上游联调和 Mac 端到端数据仍按待验证管理。

本轮核对了 openai-python 3.66.0、Go 1.23.12、Compose 指定版本源码及官方文档。仓库检查命令通过，共 18 份 Markdown，另用仓库外临时样例复现锚点和链接解析问题。实际取消传播、全栈时限、底层重发及数据库故障恢复仍无运行证据。本轮未修改仓库，未读取凭据，未启动容器或调用真实上游。

## 阻断

**1. 把响应提交点写成可执行的协议契约**  
位置  .scratch/request-relay/spec-notes.md「响应提交点」「错误体与错误帧」「C、D 组」，docs/architecture/relay.md「流式响应」「非流式响应」。有条件同意流式验证响应头后立即提交 200 和请求标识并 Flush，以及非流式完整读体后提交。流式须按解析后的媒体类型比较，明确参数、编码及 204/205、206 等与普通完整响应不等价的 2xx 如何处理。建议 M01 以 200 加合法媒体类型作为成功头部条件，或写明兼容状态及依据。非流式成功还应在解压限长后验证最小 Chat Completion JSON 对象，拒绝空体、标量、数组、错误包和明显不符的结构，允许缺失用量和扩展字段。2xx 协议错误记 `invalid_response`。已知的上游失败状态或错误媒体类型应在头部即可判定，关闭或有限读取响应体，避免恶意慢体改变已明确的错误分类。依据是 [RFC 9110 的成功状态语义](https://www.rfc-editor.org/rfc/rfc9110.html#name-successful-2xx)。

**2. SSE 解析单位是完整事件，半帧不可先写出**  
位置  relay.md「流式响应」，spec-notes.md「D5–D7」。同意 Reader、事件 Flush、保活透传、缺少完整 `[DONE]` 视为截断，以及代理自己的错误帧用 `data: {…}\n\n`、Flush 后正常结束响应体。反对仅逐个 `data:` 行解析 JSON 或只设 8 MiB 单行上限。SSE 以空行分帧，多条 data 以换行拼合，行尾可能是 LF、CRLF 或 CR，注释可以出现在事件中。若先写半帧，后续补发的错误帧可能被合并到半帧，SDK 就会先报 JSON 解码错误。用有界逐行分帧和事件总上限，校验完整事件后发送，独立保活及时 Flush。明确严格匹配完整 `[DONE]`、空数据、错误事件、坏 JSON、坏 UTF-8、超限、截断及终止后的数据策略。建议显式上游错误用现有脱敏 `upstream_error`，坏帧记 `invalid_response`，截断记 `stream_interrupted`。读取失败或超时时先关闭上游，再用独立可写的下游发送期限补发错误帧。依据是 [WHATWG SSE](https://html.spec.whatwg.org/multipage/server-sent-events.html#parsing-an-event-stream)及 [SDK 解码与异常](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/_streaming.py#L55-L119)。

**3. 错误表需要补齐，并使对外错误与内部记录可对应**  
位置  spec-notes.md「错误映射」「重试相关的响应头」，runtime.md「Nginx 代理」，persistence.md「状态枚举」。逐行意见如下。

- 同意缺失、无效、撤销访问 Key 为 401 `invalid_request_error/invalid_api_key`，非法 JSON 或必要字段不合法为 400 `invalid_request_error/invalid_request`，体超限为 413 `invalid_request_error/request_too_large`，模型未开放为 404 `invalid_request_error/model_not_found`。补顶层必须是对象、`model` 非空字符串、`stream` 缺省及错类型、`messages` 的基本形状，明确重复关键字段、请求媒体类型、`/v1/` 下错路径及错方法的边界。建议错媒体类型 415 `invalid_request_error/unsupported_media_type`，错路径 404 `invalid_request_error/route_not_found`，错方法 405 `invalid_request_error/method_not_allowed` 并带 Allow。401 若作为 HTTP Bearer 鉴权挑战，应明确 `WWW-Authenticate: Bearer`，加入响应头白名单。
- 同意查库故障和转发前记账失败为 503 `server_error/service_unavailable`。同意上游 400、422 保留状态码并用 `invalid_request_error/upstream_invalid_request`，上游 429 用 `rate_limit_error/upstream_rate_limited`，其他列举的 3xx、4xx、5xx 脱敏为 502 `server_error/upstream_error`。HTTP 上游错误记录 `http_error` 和原 HTTP 状态。上游回 HTTP 408 映射为带已确认重试头的 504，仍建议记录 `http_error` 和 408。网关自身检测到的超时才记 `timeout`。连接拒绝或重置用 502 `server_error/upstream_error`、内部 `connection_error`。坏协议和超限用同一 502 外码及内部 `invalid_response`。同意提交前内部错误 500 `server_error/internal_error`，补已提交后相同 error code 的 SSE 处理。
- 同意流空闲或总时限用 `server_error/upstream_timeout`，截断用 `server_error/stream_interrupted`，明确识别出的上游错误用 `server_error/upstream_error`。后两类允许沿用同一个 `stream_interrupted` 内部状态，但须定义该状态涵盖显式上游错误。补坏 SSE 与缓慢客户端写失败分类。取消、排空及进程退出没有客户端错误码时，数据库仍可记内部原因 `client_cancelled`、`gateway_interrupted`，将“error_code 与对外码一致”限定为已发送 AITS 错误时。HTTP 状态仅表示网关提交状态，不能证明客户端完整收到。
- 同意 OpenAI 四字段结构、`param` 默认 null、网关错误体和错误帧附请求标识。明确 Nginx 自产 413/502/503/504 是入口异常，分别写固定状态、类型、错误码，说明没有 AITS 请求标识和相应记录保证。Nginx 的 504 是否也带禁止重试头需明示，已确认项适用于 AITS 上游超时。代理必须保持 `proxy_intercept_errors off`，以免网关 503/504 的 JSON、ID 及重试头被覆盖。一并验证 Nginx 自产错误和网关原样通过的错误。
- 同意其它状态默认采用 SDK 策略，且不转发上游自定义重试头。草稿第 73 行“超过 3600 截断、日期换成秒”和已确认的“超过 120 原样”冲突。保留所有合法值的原语义，建议合法非负十进制和合法 HTTP 日期均原样，去除非法、重复值，不转发非标准毫秒头。RFC 允许 0。至少覆盖 0、120、121、600、3601、未来/过期日期、非法值，并单测默认 SDK 对长延迟只发一次，不等待真实的长延迟。依据是 [HTTP Retry-After](https://www.rfc-editor.org/rfc/rfc9110.html#name-retry-after)、[RFC 9110 鉴权及方法](https://www.rfc-editor.org/rfc/rfc9110.html#name-client-error-4xx)、[SDK 重试实现](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/_base_client.py#L859-L974)及 [Nginx 错误拦截](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_intercept_errors)。

**4. 终态、重试和清扫需要同一份状态转换约定**  
位置  persistence.md「数据模型」「写入时机」，runtime.md「数据卷与重启验收」「请求查验入口」，GLOSSARY.md「上游调用尝试」。同意查库失败 503、已确定的拦截写失败返回原 4xx 并记录结构化错误、同事务建立请求/尝试后才调用上游、终态双表原子写、解绑客户端取消并设独立期限。问题包括提交事务成功但未执行 Do 的崩溃窗口、数据库 COMMIT 结果不明、终态重试耗尽以及排空与正常结束竞争。建议明确尝试行是发起前保留的审计记录，Do 交付输送层与假上游收到请求是不同观测点。预写失败绝不调用上游，只有能确定回滚的场景才断言“无记录”，结果不明可留下待清扫记录。终态更新用事务和条件状态更新，协调同一次结束原因，提交应答丢失后按 ID 查已提交的终态，避免覆盖结果或重复计数。明确“2 到 3 次”是额外重试还是总次数，约 500 ms 是整个预算，遵守独立上下文条件。
  
“响应结束后写库”必须选择可落地的顺序。Go 的 HTTP/1.1 在 handler 返回后才结束响应，若保留此承诺，应用须有受限、可等待关闭的终态任务，规定入队、饱和与关闭行为。更小的 M01 方案是写并 Flush 最终事件、做有界终态写入，再让 handler 正常返回，明确 HTTP EOF 可能等到写库预算走完。已发出的响应无法撤回。终态写尽失败时，明确 2 秒只承诺数据库可用及约定可恢复故障，持久故障下保留已知未完成记录和脱敏诊断，说明恢复后是否在线重扫、重启清扫或明确接受损失。冷启动清扫只处理已无活动所有者的记录，事务失败不应继续就绪，单实例声明及排空与清扫的互斥条件须明确。正常排空超时应尽量保留进程内已收到的有效用量，硬退出仅能恢复已持久化的快照，缺失要与真实 0 区分。补拦截写失败、终态瞬断/持续断库、COMMIT 结果不明、优雅排空和强杀用例。依据是 [Go handler 返回和收尾顺序](https://github.com/golang/go/blob/go1.23.12/src/net/http/server.go#L2076-L2098)及 [context.WithoutCancel](https://pkg.go.dev/context#WithoutCancel)。

**5. 超时和取消按整条链路排序**  
位置  relay.md「处理顺序」「超时分层」，runtime.md「Nginx 代理」，spec-notes.md「D、E 组」。同意分层、可配置、验收缩短、非流式整体计时、流总时限和注释保活。需定义每个钟的开始、结束及优先级。Dialer 与 TLS 各设置 T 不代表合计上限 T，连接池排队和请求写入也要纳入响应头期限。建议流式从 Do 开始至读完响应头用一个阶段预算，收到头后停止旧计时器，给读取/写出分别限时，明确过界竞争及对外错误。空闲若按收到原始字节重置，同时约束完整事件形成时间，或用可控下游心跳保证 Nginx 仍有数据。Nginx 读时限应覆盖代理写请求完成后网关最长无输出区间，包括网关读体、鉴权/初写库、建连/写上游请求、读取头/体、发帧或写库收尾及余量中落在该区间的部分。现有只取三项最大值未涵盖这些串行阶段。流总时限仍由网关控制。Nginx 超时发生在提交后不能改成 504 JSON。
  
同意 ReadHeaderTimeout/IdleTimeout 和取消全局 WriteTimeout 以支持长流，同时补请求体读取期限、独立的响应写出期限与 Flush 错误处理，避免慢客户端拖住终态。Go HTTP/1.1 读取完整请求体后可开始后台探测，读体过程中也能通过读错误发现断开，HTTP/2 另走流取消路径。用客户端取消、内部截止、读写失败、停机分别分类，定义竞争优先级。Docker Desktop 到假上游的实际关闭、HTTP/2 流取消是否伴随 TCP 关闭仍要实测。依据是 [Nginx 读时限](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_read_timeout)、[Go HTTP/1.1 服务端](https://github.com/golang/go/blob/go1.23.12/src/net/http/server.go#L2076-L2082)及 [Go ResponseController](https://pkg.go.dev/net/http#ResponseController)。

**6. 单次上游调用的保证及验收须覆盖实际协议**  
位置  relay.md「单次上游调用尝试的防护」，spec-notes.md「F 组」。同意非空 POST、`GetBody=nil`、剥离两种幂等头、`ErrUseLastResponse` 和不在应用层重试。Go 1.23.12 的 HTTP/1.1 有复用连接“什么也没写”而在有可重放体时不靠幂等头重试的分支，另有两种幂等头触发的可重放判定。HTTP/2 对 GOAWAY、REFUSED_STREAM 和部分对端 PROTOCOL_ERROR 可重放，请求体可重放时无需幂等头，连接尚不可用、还未开始读体时，`GetBody=nil` 仍可再次挑选连接。区分“未发出 HTTP 请求而重新选连接”和“第二次发送”。301/302/303 可改 GET，307/308 保留 POST 但非空体无 GetBody 时默认不跟。建议专用 Transport，明确代理和协议配置，禁止 Nginx 切换重试。若仅承诺单次实际发送而仍启用 H2，用本地可控 TLS/H2 录制 HTTP 请求/流验证关键边界。若 M01 无此夹具，建议先限制出站 HTTP/1.1，以锁定版本验证，并明示后续加 H2 的条件。F3 的 Location 要有效且有单独可观察的目标，补 303，F4 断言相同连接 ID、收到请求后重置及无二次发送，覆盖两种幂等头。只断言 `GetBody=nil` 的单测不足以证明线上行为。依据是 [Go HTTP/1.1 重试](https://github.com/golang/go/blob/go1.23.12/src/net/http/transport.go#L753-L800)、[请求可重放判定](https://github.com/golang/go/blob/go1.23.12/src/net/http/request.go#L1543-L1557)、[HTTP/2 重试](https://github.com/golang/go/blob/go1.23.12/src/net/http/h2_bundle.go#L7785-L7833)、[Go 重定向](https://github.com/golang/go/blob/go1.23.12/src/net/http/client.go#L508-L537)及 [Nginx next_upstream](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_next_upstream)。

**7. 给验收拓扑一条可复现的启动和重启路径**  
位置  runtime.md「服务拓扑」「配置与密钥」「健康检查与启动顺序」「数据卷与重启验收」，spec-notes.md「G 组」。同意经 Nginx、本机回环入口、数据库不发布端口、假上游控制口仅验收、默认网络、独立 migrate、应用健康检查和连接退避。Compose profile 只启用服务，不能改 gateway 的环境值。建议 profile 加显式验收覆盖文件或明确参数的包装入口，固定目标为 fake，隔离验收项目/卷并省略真实联调配置。常规配置缺上游输入时显式失败，.env 参与变量插值，容器注入需通过 environment 或 env_file。健康检查在 Compose YAML 用 `$$` 保留容器变量，建议明确 TCP 探测，网关就绪验证自己的 DB 连接和预期 schema。带用户/库选项可避免不正确的探测登录，但 pg_isready 本身不验证认证成功。
  
同意两类正常重启都验收。建议 G1 明确对已有 schema 重启 `postgres gateway` 及依赖服务，验证健康恢复，并说明 migrate 如何跳过或安全重入，G2 以相同验收配置 down/up 走完整迁移依赖。全栈 restart 若仍保留，显式验收已退出的 migrate 是否重跑以及失败是否被发现，不能只依靠两个 restart 依赖。源码证实指定版本删除未标记 restart 的依赖且可纳入已退出容器。配 PostgreSQL 18 官方镜像时命名卷挂 `/var/lib/postgresql`，避免容器重建时实际数据落在匿名卷。若单独重建 gateway，Nginx 还须重新解析服务名或随之重建。依据是 [Compose profiles](https://docs.docker.com/compose/how-tos/profiles/)、[覆盖文件](https://docs.docker.com/compose/how-tos/multiple-compose-files/merge/)、[容器环境注入](https://docs.docker.com/compose/how-tos/environment-variables/set-environment-variables/)、[变量插值](https://docs.docker.com/reference/compose-file/interpolation/)、[启动顺序](https://docs.docker.com/compose/how-tos/startup-order/)、[Compose v2.40.3 restart 源码](https://github.com/docker/compose/blob/v2.40.3/pkg/compose/restart.go#L37-L99)、[官方 PGDATA 说明](https://github.com/docker-library/docs/blob/master/postgres/README.md#pgdata)及 [pg_isready](https://www.postgresql.org/docs/18/app-pg-isready.html)。

## 建议

**8. 接受三表、状态和用量内联，补齐可检查的不变量**  
位置  persistence.md「数据模型」「索引」「状态枚举」「用量提取规则」「查验输出」。同意 identity BIGINT、TIMESTAMPTZ、外键、唯一请求标识和摘要、按 Key/时间索引、处理中部分索引、用量放在一次尝试行，以及 GORM 沿用 ADR-0003 和显式 SQL 的终态更新。UNIQUE 已创建唯一索引，无需重复创建。建议为 M01 加 `CHECK (attempt_no=1)`，后续迁移放宽，补 32 字节摘要检查、撤销时间一致性、终态时间及 pending/NULL/计数约束，明确外键删除政策和复合索引是否满足查验。确认 `key_prefix` 的随机展示段格式、随机体独立保留 256 位，前缀只作展示。固定前缀占满截取窗口时才会完全相同，当前 `aits_` 五字符的例子截 8 位仍含三位随机字符。UUIDv7 可接受，前缀和生成位置固定，外部传入的 ID 不参与生成。查验 CLI 的未找到、处理中超时、DB 错误应有可断言的不同退出状态，JSON 保留字段显式 null。
  
同意只取最后一个有效对象，不跨分片合并或自行推算。有效项应为可精确表示的非负 BIGINT JSON 整数，写明负数、字符串、浮点、越界、null/空对象、重复属性及部分坏字段政策。建议坏单项视为缺失，只要同一对象尚有合法项仍计一份，后到无效对象不覆盖，最后有效对象省去的字段清成 NULL。计数用更宽定长或饱和计数，防异常流使 SMALLINT 溢出。成功、失败、取消都保留已确认的用量，适用阻断 4 的故障边界。`usage_detail` 只保存已允许的数值细项，16 KiB 控制体积而无法保证隐私，JSONB 也不保留原字节。假上游增加用量后断流/取消、无效对象晚到、后份有效但字段更少及 0/NULL 单元和数据库回归。依据是 [PG 约束与唯一索引](https://www.postgresql.org/docs/18/ddl-constraints.html)、[JSONB 语义](https://www.postgresql.org/docs/18/datatype-json.html)、[GORM 更新](https://gorm.io/docs/update.html)及 [GORM pgx 驱动](https://gorm.io/docs/connecting_to_the_database.html#PostgreSQL)。

**9. 逐项认可转发、Nginx 和运维默认方案，明确边界**  
位置  relay.md「处理顺序」「请求头白名单」，runtime.md「配置与密钥」「本地测试访问 Key」「Nginx 代理」「镜像与构建」，persistence.md「数据保留与隐私」。同意限长读体、鉴权/校验、map[string]json.RawMessage 仅替换 model、请求/响应头白名单、Nginx 关闭响应缓冲/缓存/gzip、SSE 防缓冲头、日志关联、CLI 一次性签发与查验、多阶段同一镜像、配置用上游/模型列表、环境值覆盖 YAML、日志记录上游名称、当前不做过期清理和备份。请求体保留字段语义和未知扩展，map 重编码可能改顺序/空白并处理重复键，文档宜改“语义保留”。明确限长、鉴权和解析失败的优先级，防慢上传。Nginx 的 `10m` 与网关按同一 10 MiB 计数并测边界。白名单是应用主动设置的头，Host、Content-Length 等由 HTTP 层生成，Go 自动协商的是 gzip，且依赖 Transport 自行请求 gzip 等条件，手动编码需按实现解压或拒绝。建议明确成功响应 `model` 是保留上游值还是对外别名，再测请求与响应方向。数据库上游请求标识和未知字段应限长，日志不打印正文、完整 header、可含地址的传输错误或配置。
  
Nginx 1.29.7 起默认代理 HTTP/1.1 和 `keepalive 32 local`，显式 `keepalive 32` 改为允许跨 location 复用，当前单路径可接受，扩展路径前决定是否加 local。官方文档支持 `proxy_ignore_client_abort off`、读取间隔与缓冲配置，本机链路传播时间和挂载性能属待验证或经验。入口 JSON 错误分支测试证实状态保持且不拦截已代理错误。稳定次版本标签和 PG 主版本标签可跟随补丁，验收报告记录实际 patch/digest 和架构。Go 构建镜像与实际工具链都应固定，`go.mod` 的 go 行主要是最小版本，工具链可自动切换。依据是 [Go JSON 解码](https://pkg.go.dev/encoding/json#Unmarshal)、[Go 自动 gzip](https://github.com/golang/go/blob/go1.23.12/src/net/http/transport.go#L2680-L2703)、[Nginx 1.29.7](https://blog.nginx.org/blog/keep-alive-to-upstreams-is-now-default-in-nginx-1-29-7)、[Nginx 代理指令](https://nginx.org/en/docs/http/ngx_http_proxy_module.html)、[Nginx 核心指令](https://nginx.org/en/docs/http/ngx_http_core_module.html)、[Go Toolchains](https://go.dev/doc/toolchain)及 [Docker Desktop 网络](https://docs.docker.com/desktop/features/networking/)。

**10. A–G 矩阵保留，逐组修订可测条件**  
位置  spec-notes.md「验收约定」「时限的测量方法」「场景矩阵」。同意故障测试关闭 SDK 重试、F 组单验重试、四层交叉断言、在测试消息放合成 run_id、include_usage 仅透传及测试配置缩短超时。原始 SSE 与 SDK 是两个调用面，分开的运行用不同 run_id 和 ID，每次 HTTP 请求各自断言次数，非流式只验 HTTP/JSON。只在假上游记录合成消息和头，敏感头用已去值的存在性断言。各组需补充：

- **A 正常与用量**：A1/A2 指明对外模型到上游模型及扩展字段语义保持，A3/A4 明列假上游发送用量才能期待 reported。A4 注释周期短于空闲阈值，总静默数据区间跨过 Nginx 读时限并低于流总时限，确认注释原始字节和 SDK 不产出内容。A5–A10 保留，增加坏值、最后有效但缺字段、较早有效后无效及累计之外的分次报告证据。
- **B 转发前拦截**：保留现有 0 次上游期望，补未带 Key、无效字段、入口和应用两类 413、已拦截写失败。B6 保证网关进程仍可响应，断库等待要有界。B7 用确定失败的注入验证事务无半行，另验 COMMIT 结果不明。B2 指定可操作的本地撤销入口或受控数据库夹具，避免引入公开 Key 管理接口。
- **C 上游 HTTP**：C1/C2/C4 同意，覆盖 422、404、408、未知 4xx 的映射，C3 补重试头边界，C5 仅流式，C6 仅非流式，前者和后者分别加错误编码、超限、错误 JSON/结构。对固定错误状态加慢速或无限体，确保无二次错误语义。
- **D 超时异常**：D1–D7 同意作为基本组。明确 D1 是流式头部计时，D2 是非流式整体且断言确认的重试头。补拨号/TLS、半帧、坏 JSON、超大事件、发送 `[DONE]` 后保持连接不关等用例，检查故障状态、原 HTTP 状态、最终 SDK 异常、错误帧脱敏和无 `[DONE]`。
- **E 取消**：E1/E2 同意，E2 明确客户端时点早于网关任何超时，SDK 尚未取得 Stream 时用可取消的异步客户端或可控原始 HTTP 客户端断开。补发一帧后上游全静默再取消、已收有效用量后取消。观察假上游请求上下文取消或协议流关闭，TCP 断开只在选定 HTTP/1.1 条件下断言。
- **F 单次调用**：F1/F2 保留。F1 通过 SDK 底层 response hook 或等价测试夹具拿到中间 502 的 AITS ID，逐个查三条记录，最后异常只提供末次 ID。F3/F4 按阻断 6。新增默认 SDK 对 429 长延迟只发一次。
- **G 重启与中断**：G1/G2 保留，比较全部终态和用量并实际再用原 Key 成功调用。G3 强杀前先同步观察 `in_progress/pending`，恢复就绪后按原 ID 验证双表终态，并把 G3 与优雅排空分开。增加 DB 恢复和迁移失败阻断就绪。

同意用宿主单调时钟、预热和五次重复作为本地验收起点。首段从发请求前到收到首个完整内容事件，明确停顿低于其余限时并另记请求头耗时。取消用 50 ms 轮询，记录从发出关闭动作到宿主看到假上游取消的上界，关联 run_id，与容器时钟不做差。终态的 `--wait 2s` 从命令启动计时，不能证明“客户端完成后 2 秒内可查”。若验收承诺是端到端，从客户端读到终点或发起关闭起计时，用已预启动的观察器或计入 exec 开销，若只约束命令内部轮询，改名并另报端到端实测结果。

**11. SDK 源码逐项核对**  
位置  spec-notes.md「已核对的 SDK 行为」，persistence.md「用量提取规则」。① 默认 2 次，连接及超时重试和 408/409/429/≥500 状态重试成立，受剩余次数和请求体可重放约束。流开始后迭代异常不回到该请求重试循环，有些连接失败未到达网关，每次真正到达网关的重试才可能形成新记录。② 先解析毫秒头，再按非标准数值秒或 HTTP 日期解析，已解析且有限的延迟 >120 秒优先于 `x-should-retry` 直接禁重。③ 默认不发送幂等头成立，可通过 extra_headers 设置。④ completion._request_id 与 APIStatusError.request_id 来自响应头，流内普通 APIError 无此属性，可从 stream.response.headers 取。⑤ 默认 legacy 成立，判断的是完整 SSE 事件解析后的映射有真值 error，不是任意含 error 字段或任意 data 行，有无 `event: error` 的合法错误包均可触发。SDK 对数据用 startswith 匹配 `[DONE]`，网关可规定更严格的终止标记。⑥ 完整、可解码事件数据若为非法 JSON 才有 JSONDecodeError，坏 UTF-8 或底层连接错误是不同异常。⑦ 无 DONE 的干净 HTTP EOF 可能静默结束，不等同于传输截断。include_usage 的前段 null/末段对象来自官方类型说明，对兼容上游的实际行为仍待联调。依据是 [SDK 常量](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/_constants.py#L5-L15)、[请求重试](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/_base_client.py#L1170-L1268)、[幂等头](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/_base_client.py#L449-L553)、[请求标识和 legacy 模式](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/_models.py#L885-L986)、[异常类型](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/_exceptions.py#L78-L145)、[SSE 流](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/_streaming.py#L55-L119)及 [用量类型](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/types/chat/chat_completion_chunk.py#L376-L385)。

**12. 文档职责清楚，解决重复维护和检查器误报漏报**  
位置  AGENTS.md「文档与本地任务」，docs/README.md，docs/progress.md，docs/agents/issue-tracker.md、domain.md，GLOSSARY.md，三份 ADR，scripts/check-docs.py 和 .githooks/pre-commit。赞成路线图管范围、规格管行为和验收、架构管落地、任务管实施证据、进度指向对应提交、ADR 保留长期决策和术语表集中定义。地图已有按角色入口、架构与草稿入口，正式规格生成时在同次加入实际链接。需处理 issue-tracker 第 13 行“写入后删除临时笔记”与 progress 第 46 行、草稿开头“负责人决定是否保留”的冲突，建议由负责人决定保留为带状态的历史资料或删除并迁移链接。其路径覆盖“一律替换”也宜只限正式输出。把 progress 的拍板阈值和设计正文重复处改成链接，业务错误/时限/场景定稿后由 spec 维护，CLI 的具体 wait 参数可作为运行示例并链接。relay 流式/非流式提交点可以引用 spec 并只保留实现约束。明确 GLOSSARY M01 的“网关请求”是否从到达网关才计，入口 Nginx 拒绝单独说明，把“已尝试、发送与被上游收到”术语对齐。补响应提交点、错误帧定义或链接，ADR 写法统一现有 Status/日期，文档开头作用和状态规则适用于路线图、进度、地图等时应有明确例外或补状态。

脚本目前适用于现有简单标题，不能宣称与 GitHub 等价。第 51–75 行未解析 Markdown，`# _italics_` 实测生成 `_italics_`，GitHub 文档示例生成 `italics`，显式标题与重复标题生成的后缀冲突未做全局唯一分配，`foo/foo/foo-1` 在样例只生成两个值。Setext 标题、单引号自定义锚点会漏。第 79–112 行漏掉引用式链接，平衡括号目标被截断，查询串被当路径，GitHub 行锚点会被误报，围栏关闭检测还需校验行尾，避免把代码后的伪链接当正文。第 115–124 行地图任意位置有链接即算列入，无法检查目录清单或重复。钩子可执行，但读工作树，部分暂存时可能使待提交快照漏检，也可能因无关未暂存草稿误阻断。建议先明确支持的 Markdown 子集并加入边界样例，再择轻量解析与 GitHub 风格全局 slug 分配，地图检查按约定的目录清单，提交或 CI 验证提交快照。现有 18 份通过只证明当前检查覆盖。依据是 [GitHub 标题锚点和相对链接说明](https://docs.github.com/en/get-started/writing-on-github/getting-started-with-writing-and-formatting-on-github/basic-writing-and-formatting-syntax#section-links)及 [CommonMark 规范](https://spec.commonmark.org/0.31.2/)。

## 待决策

- **迁移工具与版本**。persistence.md「访问层与迁移」。同意 goose、编号 SQL 内嵌、一次性迁移、默认事务、应用启动不迁移。事务模式下变更和版本行同事务，没有 golang-migrate 的 dirty 流程，并不意味着 goose 在 NO TRANSACTION 或提交状态不明时天然安全。明确迁移锁/唯一执行者和失败后重新启动流程。Go 1.23.12 仅用于本轮源码核对，已超官方支持窗口，goose v3.29.0 要求 Go 1.26。建议先选受支持的 Go patch 与兼容的 goose，然后重核 HTTP 行为并锁定依赖，小连接池按并发验收确认。依据是 [Go 发布政策](https://go.dev/doc/devel/release#policy)、[goose v3.29.0 版本要求](https://github.com/pressly/goose/blob/v3.29.0/go.mod#L1-L5)、[goose SQL 事务](https://github.com/pressly/goose/blob/v3.29.0/migration_sql.go#L18-L89)及 [golang-migrate 版本流程](https://github.com/golang-migrate/migrate/blob/master/migrate.go)。
- **响应体和时限指标**。relay.md「超时分层」和 spec-notes.md「仍待拍板」。同意 500 ms、1 s、2 s 用作可调初值。负责人确认测量起止、超时层级、网关成功语义及非流式解压后字节/流式事件上限。用假上游先验证大小边界和算法，真实上游只用于校准初值。头部提交与首事件提交均可定义清楚，推荐头部满足协议后提交并 Flush，接受其后立即出现 SSE 错误帧的合同。
- **用量与未来持久性**。persistence.md「用量提取规则」「写入时机」，spec-notes.md「仍待拍板」。M01 保持客户端自行传 include_usage。V1 用真实样本在按上游能力注入、维持透传之间取舍，注入时定下对客户端的附加用量分片策略。累计取末份的适用性是推断，若上游实际报告增量，按配置演进统计协议。V1 上线前再定跨实例所有权/租约、运行中恢复、用户及 Key 归属、统计索引和配额口径、拦截持久性及日志留存。如无持久终态队列，进程硬退出时有用量但未记账的窗口是已知代价，需由负责人明确接受或追加存储可靠性要求。

## 与修订稿推荐方案的分歧

- **提交及解析**。接受流式头部提交、非流式完整接收，要求先确认有效媒体类型和相应最小协议形状。反对将 SSE 的 JSON 解析单位设为单行，或在上游失败状态确定后无界读体。替代方案见阻断 1、2。
- **重试头及错误口径**。反对对 429 合法长延迟再设 3600 秒封顶，按已确认决定保留原值。客户端错误码与内部故障原因应允许明确例外。替代方案见阻断 3。
- **持久性与测时**。反对把日志兜底和下一次启动清扫描述为无条件 2 秒终态保证，也反对排空时把已经读到的用量一律改 missing。用有界、幂等终态写入并定义无损恢复成本。替代方案见阻断 4、建议 10。
- **超时与单次发送**。反对仅依赖三项超时最大值保护 Nginx，以及仅通过 `GetBody=nil` 单测宣称覆盖 HTTP/2。替代方案见阻断 5、6。
- **验收拓扑及隐私**。反对把环境切换归因于 Compose profile，或认为原样保存上游 usage 只需体积阈值即可满足隐私约定。使用明确的验收覆盖和数据字段白名单，见阻断 7、建议 8。

## 与 Antigravity 首轮报告的分歧及遗留事项

- **选型与重试**。GORM/pgx 已由 ADR-0003 确认，维持 AGENTS.md 的约束。首轮建议将 Retry-After 洗成 1–120 秒，我支持已确认的合法长延迟原样返回。首轮把部分带 `error` 字段的流式行概括为均抛 APIError，源码实际上在完整事件上判断真值。首轮把普通上游错误流与截断都按正常发送错误帧收尾的方向正确，二轮还需覆盖半帧、坏协议和事件上限。
- **复用与 Nginx**。首轮 Go 重发、重定向及复用重置的纠正大部分已落实。其“封堵 HTTP/2 底层重发”的措辞仍须细化为阻断 6 的发送界限，F4 增加真实复用观察，F3 补 303。首轮推荐 Nginx 取三个阶段时限的最大值，我建议按实际最长下游无输出预算校核串行耗时和 Flush。首轮推荐复用的 `keepalive 32` 已写入，1.29.7 的默认值另带 local。
- **请求改写和边界**。请求头白名单、访问 Key 展示区分、真实上游地址从外部环境注入、.gitignore、E2 静默取消、A4 保活、A6 null 用量、C5/C6 和 D6 已补。首轮的“非 model 字节级原样”与 RawMessage map 重编码不兼容，应订为字段值语义保留。首轮提的错方法、错路径和非 JSON Content-Type 仍没落实，入口自产 413 的记录要求应按入口边界明示，不能期待网关有拒绝记录。
- **部署和记账**。首轮迁移、数据库可用性、拒绝写入、清扫双表、排空、CLI 和数据模型建议已基本落实。验收 profile 仍缺实际覆盖配置，restart 对 migrate 的行为未定、PG18 卷挂载位置和终态失败恢复缺失。首轮同意使用单次 exec 内部轮询，我支持 CLI 方案，但它只控制内部等待，不能作为客户端结束起测的 2 秒证据。首轮建议用量原样 JSONB 加 16 KiB 防卫，我建议同时限制能入库的字段。
- **文档**。首轮提的地图、职责、GORM ADR、术语中访问 Key 的协议例外、过渡状态与请求结果等已有落实。错误表和阈值的正式来源链接仍待切换，临时草稿是否删除的规则还冲突。新增检查脚本的覆盖偏差是本轮发现，现有文档检查通过不能替代 GitHub 渲染兼容测试。
