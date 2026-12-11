# AITS M01 修订稿复核

> 本文是 GPT 对第二轮修订的复核报告存档，作为决策依据保留，不是正式来源。状态：已归档，正文保持原样；其中的 5 项最小修改已于 2026-12-11 落实，见[当前进度](../../docs/progress.md)。文中提到的验收草稿已并入[正式规格](../../docs/features/request-relay/spec.md)并删除。

本轮按负责人已确认的决定逐条复核第二轮阻断，并运行了文档检查和回归测试。**结论是暂缓运行 /to-spec**，第 1、6 项已解决，第 2、3、4、5、7 项部分解决，尚有会改变客户端结果或验收判定的冲突。最小修订见第 3 节，修改后可以定稿，容器和真实上游验证仍留在实施验收阶段。

## 1. 第二轮 7 项阻断逐项判定

| # | 判定 | 位置与理由 |
| --- | --- | --- |
| 1 响应提交与成功协议 | **已解决** | relay.md 72、90–91 行，spec-notes.md 40–42 行及 C6–C9。流式头部提交条件、非流式解压限长和成功结构有了可执行口径，错误状态也可先确定。终态与 HTTP 响应体结束的先后见第 4 项。 |
| 2 SSE 完整事件与异常终止 | **部分解决** | relay.md 73–83 行及 D7、D10。半帧不出站，边界、拼接与异常收尾已写清。第 79 行把无 data 事件直接转发，第 74 行允许注释直接转发，这两条绕过了 SDK 兼容性和 UTF-8 检查。 |
| 3 对外错误与内部记录 | **部分解决** | spec-notes.md 50–101 行，runtime.md 61–66 行，persistence.md 90–120 行。主要映射以及 Retry-After 已对齐。入口自产 50x 被一概写成“未到网关、无记录”，与读取已收到请求的网关超时冲突。另有 400 重复键范围和错误表收尾字段不一致。 |
| 4 终态写入、重试与清扫 | **部分解决** | relay.md 83、91 行，persistence.md 137–143 行，spec-notes.md 121 行及 G3–G5。写前建档、条件写入、提交结果读回及清扫已写清。非流式 Content-Length、SSE 的 SDK 结束点、写库耗尽的例外和矩阵仍无法共同验证已确认的顺序与可查承诺。 |
| 5 超时与取消 | **部分解决** | relay.md 49–66、73–74 行及 spec-notes.md D3–D5、E1–E4。出站阶段与慢客户端写期限已经分开，但 Nginx 间隔预算漏掉流中字节持续到达而完整事件迟迟未形成的路径，也未给鉴权和预写库独立上限。D3 的不可达地址无法稳定触发超时而非立即连接失败。 |
| 6 单次上游调用 | **已解决** | relay.md 5、28–45 行，runtime.md 62 行和 F1–F5。Go 1.27.5 HTTP/1.1 重放分支与稿件表述相符，F4/F5 可观察重定向目标和真实复用连接。这是源码和验收设计结论，实际单次发送仍待集成测试。[Go 1.27.5 重发源码](https://github.com/golang/go/blob/go1.27.5/src/net/http/transport.go#L844-L888) |
| 7 验收启动与重启拓扑 | **部分解决** | runtime.md 31–44、71–88 行及 G1、G2、G5、G6。覆盖文件、项目隔离、迁移门槛和 PG18 数据卷位置均已覆盖。独立项目名与覆盖文件不保证跳过默认 .env 加载。G5 的操作也未排除当前 restart 依赖把网关一起重启。 |

## 2. 修订后仍存在的矛盾和事实错误

- **无 data 的 SSE 事件可能让 SDK 报错。** relay.md 74–80 行。WHATWG 的事件派发在 data 缓冲为空时直接返回，openai-python 3.66.0 的解码器却可为含 event 或 id 的无 data 事件产生对象，流迭代随后对空字符串做 JSON 解码。原样透传此类事件可能得到 JSONDecodeError。注释行和元数据行也先经过 UTF-8 解码，不能只校验拼接后的 data。显式 event: error 没有嵌套 error 包时也不能按普通 JSON 对象原样转发，否则错误内容有机会绕开脱敏。[WHATWG SSE 解释规则](https://html.spec.whatwg.org/multipage/server-sent-events.html#event-stream-interpretation) · [SDK 流迭代](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/_streaming.py#L63-L119) · [SDK 事件解码](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/_streaming.py#L363-L423)
- **读取网关超时仍可能留下网关记录。** spec-notes.md 88–95 行和 runtime.md 65 行。Nginx 已把请求发送给网关、等不到响应头时也会自己生成 504。客户端没有收到 AITS ID，库中仍可能有已建档请求。这与 GLOSSARY.md 42 行排除“没有到达网关”的定义不同。另按 Nginx 默认配置，入口先缓冲请求体，上传停顿可由入口直接产生 408。relay.md 12 行的“不占用读取资源”只能限定为网关业务不主动读取和解析，spec-notes.md 61、88–95 行需写明两种 408 的归属及入口对外契约。[Nginx 请求缓冲与读时限](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_request_buffering) · [Nginx 入口请求体超时](https://nginx.org/en/docs/http/ngx_http_core_module.html#client_body_timeout) · [Nginx error_page](https://nginx.org/en/docs/http/ngx_http_core_module.html#error_page)
- **字段校验、状态和矩阵需小幅对齐。** spec-notes.md 62 行的“顶层重复”可读成拒绝所有重复键，relay.md 14 行和 B5 只规定 model、stream。persistence.md 39 行称 endpoint 固定为已存在的接口，relay.md 11 行却要求为不存在的路径存记录，应说明这种记录的 endpoint 表示什么。spec-notes.md B 组总则 148 行要求假上游始终 0 次，而 B9 正好 10 MiB 的合法正例应调用 1 次。D3、D11 也应明列例外和完整记录，用量及终态断言分别保持一致。[Go JSON 对重复键的默认解码](https://pkg.go.dev/encoding/json#Unmarshal)
- **响应体完成和最后一帧被读到是不同事件。** relay.md 91 行带 Content-Length 写出完整非流式响应时，HTTP/1.1 客户端读够 N 字节就完成，不能依赖 handler 稍后 return 来推迟客户端结束。SSE 的 HTTP 结束块则在 handler 返回后写出，但 SDK 读到 DONE 就会退出并关闭响应，收到错误帧时也可先抛出并关闭。所以 relay.md 83 行与 persistence.md 141 行的“客户端读到结尾时已经入库”须限定为线上的 HTTP 完成及写库成功，SDK 观测结束后应按已经确认的起点轮询。最后一次 Flush 后应清除该次写期限或给 HTTP 收尾留单独期限，否则写库等待可能耗尽最后一块的写期限。[HTTP/1.1 消息体长度](https://www.rfc-editor.org/rfc/rfc9112.html#name-message-body-length) · [Go handler 的响应体收尾](https://github.com/golang/go/blob/go1.27.5/src/net/http/server.go#L1718-L1744) · [Go 写期限](https://github.com/golang/go/blob/go1.27.5/src/net/http/responsecontroller.go#L99-L116) · [SDK DONE 和 close](https://github.com/openai/openai-python/blob/v3.66.0/src/openai/_streaming.py#L63-L119)
- **清扫和验收仍有矛盾。** persistence.md 139–140 行列出预写提交结果不明和终态库故障耗尽预算，两类都可能留下处理中记录，与 143 行“只有强杀才会留下”冲突。提交结果不明且读回失败时也只能说终态未能确认。G5 仅验证断库期间的新请求，不覆盖一次已发上游的请求在终态写入时遇到可恢复或持续断库。另将 persistence.md 99 行成功定义写成网关可观测的正常写完，与 45 行的提交状态边界保持一致。
- **隔离及重启需要落实成命令语义。** runtime.md 35–37 行的 -p 只隔离项目，Compose 仍会默认读 .env 作插值，并在合并前逐文件插值。G5 如果把“重启 postgres”执行为 docker compose restart postgres，runtime.md 86 行的 restart: true 会触发依赖服务重启，与“无需重启网关”冲突。全栈 G1 中，当前两条 restart:true 也未保护 migrate→postgres 的启动顺序。另 runtime.md 75 行的 pg_isready 未固定 TCP，可以探到官方 PostgreSQL 镜像初始化期间只监听 Unix socket 的临时实例，“不指定用户必然反复报角色不存在”也应改为有条件。[Compose 环境来源](https://docs.docker.com/compose/how-tos/environment-variables/variable-interpolation/) · [Compose 逐文件插值](https://docs.docker.com/reference/compose-file/interpolation/) · [Compose restart 传播](https://docs.docker.com/compose/how-tos/startup-order/) · [v5.4.0 restart 源码](https://github.com/docker/compose/blob/v5.4.0/pkg/compose/restart.go#L37-L98) · [PostgreSQL 官方镜像启动脚本](https://github.com/docker-library/postgres/blob/master/docker-entrypoint.sh) · [pg_isready](https://www.postgresql.org/docs/18/app-pg-isready.html)
- **检查工具与文档状态有局部误差，不单独阻断本次规格。** 文档检查通过 19 份，脚本 7 项测试全通过。钩子按暂存快照执行的方向可保留，本轮未执行真实仓库钩子。仓库外临时样例复现了 scripts/check-docs.py 78–87、118–134 行的新差异：链接式标题 `## [a](b(1).md)` 实际生成 `amd`，应从渲染文字 `a` 生成，虽然普通正文链接已支持一层成对括号。多行 Setext 标题目前只取最后一行。修正正则或缩窄声称支持的子集，并补回归即可。spec-notes.md 21 行的“2 秒”与 115、235 行及 progress.md 34、42 行的“计时口径已定、阈值为实测初值”宜统一状态，把 Go 版本决策链接到 AGENTS.md。正式规格生成时按已确认的安排同次替换草稿引用和地图项。[CommonMark Setext 标题及链接](https://spec.commonmark.org/0.31.2/#setext-headings) · [GitHub 标题锚点](https://docs.github.com/en/get-started/writing-on-github/getting-started-with-writing-and-formatting-on-github/basic-writing-and-formatting-syntax#section-links) · [Git checkout-index](https://git-scm.com/docs/git-checkout-index) · [Go 1.27.5 发布记录](https://go.dev/doc/devel/release#go1.27.0-released-2026-08-19)

## 3. /to-spec 前的最小修改

1. **修齐 SSE 的两条旁路。** relay.md 对全部输入行先验 UTF-8，只立即转发合法的独立注释，丢弃无 data 的元数据空事件，显式 error 事件始终用现有脱敏帧替换。D9/D10 追加这些变体，并断言 SDK 收到预期 APIError 或继续读取正常内容。
2. **固定入口故障和校验边界。** 将 Nginx 自产错误统一定义为不返回 AITS ID，只有确认未到网关的情形才断言无记录。明确入口 408 是否纳入 JSON 契约及验收，补一个先到网关、入口再超时的用例。同时统一重复键范围、未知路径 endpoint 字段和 B9 正例计数。
3. **让 HTTP 完成顺序和故障断言可测。** 非流式先发送无固定长度的分块响应体，写库预算完成后再结束 HTTP 响应，或采用能让完整固定长度响应在终态后才到达客户端的实现。SSE 以原始 HTTP 验证线上结束顺序，用 SDK 单独从迭代结束、抛错或客户端关闭起算可查时限。同步写预算耗尽及提交不明的例外统一写进架构和验收，补可恢复与持续失败两例，清楚写明后者不承诺 2 秒并按既定清扫规则收尾。
4. **使网关超时先于代理超时。** 给鉴权、预写库及已知失败响应的收尾设置可累加上限。流中给事件形成单独限时，或把已有流总期限纳入最长静默预算，再包含客户端写和终态收尾的余量。D3 用受控测试连接或可控 TLS 停顿验证相应期限，区分立即拒绝连接的 502 和期限耗尽的 504，按是否实际收到 HTTP 请求确定次数。
5. **落实名字相同但语义不同的重启。** 验收包装入口显式传只含合成配置的 env 文件，常规 .env 不参与，并保证基文件能用验收输入独立完成插值。G1 若保留全栈 restart，明确 migrate 等数据库恢复并记录 Compose 版本，G5 只中断数据库连接或只重启数据库容器并断言 gateway 进程未变。健康探测固定 TCP 目标以跨过镜像初始化期。
