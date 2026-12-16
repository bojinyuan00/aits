# 转发链路

> 状态：M01 的设计已于 2026-12-11 随 [request-relay 规格](../features/request-relay/spec.md#已确认的决定)审阅确认，正在分任务实施，当前进度见[进度页](../progress.md)。本文按主题持续维护，记录网关转发一次网关请求的内部实现约束。客户端看得到的行为，包括错误体、错误帧、错误映射和验收场景，以 [request-relay 规格](../features/request-relay/spec.md)为准。部署拓扑见[运行环境](runtime.md)，记录方式见[持久化](persistence.md)。状态标注约定见 [AGENTS.md](../../AGENTS.md)。

本文的 Go 行为按 Go 1.27.5 标准库源码核对（版本选择见 [AGENTS.md 技术约定](../../AGENTS.md#技术约定)）。

## 任务 07 时的实现范围

- [转发入口](../../backend/internal/relay/forward.go)已区分非流式和 SSE，检查 200、媒体类型和内容编码。两种请求共用[提交前的上游错误](#提交前的上游错误)处理。非流式解压后响应暂限 1 MiB。
- [流式处理](../../backend/internal/relay/stream.go)已接入响应头、空闲和总时长计时器。阶段超时和保活见[任务 07](../features/request-relay/issues/07-timeouts.md#实施与验证)。流中故障、主动取消传播和单次调用防护仍需按[任务 08–10](layout.md#按任务找代码)逐项验收。提交前取消时的连接处理见[写出与恢复](backend.md#入口请求标识与写出)。
- 下文记录完整的 M01 设计要求。此前已执行的场景和实测数字见[任务 04](../features/request-relay/issues/04-stream-relay.md#实施与验证)和[任务 06](../features/request-relay/issues/06-upstream-http-errors.md#实施与验证)。

## 处理顺序

**【已确认】** 前一步失败就不再执行后面的步骤，错误码见[规格的错误映射](../features/request-relay/spec.md#网关返回的错误)。

1. **路由、方法和媒体类型。** 路径不存在返回 404，方法不对返回 405 并带 `Allow`，请求的 `Content-Type` 解析后不是 `application/json` 返回 415。这几类在 `/v1/` 下由网关返回，也记为已拦截的网关请求。
2. **鉴权。** 按[持久化](persistence.md#写入时机)的规则查访问 Key，查询受 `db_op_timeout` 约束。网关先鉴权，再读取和解析请求体，不为未授权的请求做这些工作。经过 Nginx 时，请求体已由 Nginx 先完整缓冲（`proxy_request_buffering on`），客户端上传停顿由 [Nginx 的上传检查](runtime.md#nginx-代理)处理。
3. **读取请求体。** 用 `http.MaxBytesReader` 限制为 10 MiB，与 Nginx 的 `client_max_body_size 10m` 一致（见[运行环境](runtime.md#nginx-代理)）。读取设单独期限 `request_body_read_timeout`，用 `http.ResponseController.SetReadDeadline` 实现。经过 Nginx 时，客户端上传停顿由 Nginx 判定，这个期限约束的是 Nginx 到网关这一跳；直连网关时它直接约束客户端。必须读到结尾：Go 的 HTTP/1.1 服务端在请求体读完后，才在后台监测客户端断开。
4. **解析和校验。** 顶层必须是 JSON 对象；`model` 是非空字符串；`stream` 缺省为 `false`，出现时必须是布尔值；`messages` 是非空数组，元素内容不校验。`model` 或 `stream` 在顶层重复出现时返回 400，避免网关和上游对同一请求理解不同。其他顶层键重复时不拒绝，统一取最后一个值，`messages` 也按最后一个值校验。校验和下一步改写用同一次解析的结果，保证网关校验过的值就是转发出去的值。然后检查对外模型是否开放。
5. **改写请求体。** 顶层解析成 `map[string]json.RawMessage`，只把 `model` 换成上游模型名，其余字段保留 JSON 值，包括网关不认识的扩展字段。重复的顶层键只剩最后一个。重新编码后，键的顺序和空白可能变化，值不变。不要反序列化成结构体再序列化，否则会丢字段。改写放在写库之前，写入处理中记录之后到发出上游请求之间就只剩构造请求这一步。
6. **写入处理中记录。** 见[持久化](persistence.md#写入时机)，受 `db_op_timeout` 约束。写入失败就返回 503，不调用上游。
7. **发送并转发响应。** 遵守下面的出站连接、请求头和单次调用规则，流式与非流式分别处理。

## 请求头

**【已确认】**

- **发往上游**：应用只主动设置 `Content-Type: application/json`、`Accept`（流式为 `text/event-stream`）、`Accept-Encoding: gzip`、`Authorization: Bearer <上游凭据>` 和固定的 `User-Agent`。`Host`、`Content-Length` 等由 Go 的 HTTP 层生成。客户端的 `Authorization`、`Cookie`、`Accept-Encoding`、`Idempotency-Key`、`X-Idempotency-Key` 和逐跳头一律不转发。
- **压缩**　2026-12-13 项目负责人确认改为[显式处理](../progress.md#任务-06-的编码与重试头)。[上游客户端](../../backend/internal/upstream/client.go)关闭 Transport 自动解压，自己声明接受 gzip。[响应体读取](../../backend/internal/relay/responsebody.go)只接受无编码头或单一 gzip（大小写不敏感），拒绝重复、合并和其他编码。第一次读取时才初始化解压器，确保流式提交和错误体计时不依赖首个压缩字节。解压器和 HTTP 响应体分别关闭。原因见[修正前实测](../features/request-relay/issues/06-upstream-http-errors.md#额外边界实测)。
- **返回客户端**：应用设置的业务响应头有 AITS 的 `x-request-id`、`Content-Type`、SSE 的 `Cache-Control: no-cache`，以及[规格](../features/request-relay/spec.md#重试相关的响应头)中规定的 `Retry-After`、`x-should-retry`、401 的 `WWW-Authenticate: Bearer` 和 405 的 `Allow`。`Date`、`Transfer-Encoding` 这类协议头由 HTTP 层生成。SSE 响应另带 `X-Accel-Buffering: no`，它是给 Nginx 的控制头，Nginx 默认不把 `X-Accel-*` 转给客户端（`proxy_hide_header` 的默认行为）。不直接复制上游的响应头，上游自己的请求标识只写入数据库。对于尚未读完请求体的 HTTP/1.1 拦截，网关另设 `Connection: close`，避免复用该连接。
- **响应中的 `model` 字段**：M01 原样返回上游模型名，不改写成对外模型名【已确认】。V1 前再决定是否改写。
- **【建议】** 从上游响应头 `x-request-id` 取值写入 `upstream_request_id`。缺失、空值或多个同名值时留空。该值仅供内部对账，客户端响应和查验命令始终使用 AITS 自己的请求标识。

## 出站连接

- **【已确认】M01 只用 HTTP/1.1 连接上游。** 网关使用专用的 `http.Transport`，把 `Protocols` 设为只含 HTTP/1（Go 1.24 起提供该字段）。HTTPS 上游照常可用，只是在 TLS 上走 HTTP/1.1。这只影响网关连接上游的一侧，与 Gin 和客户端一侧无关。以后开放 HTTP/2 的条件是：有可控的 TLS 加 HTTP/2 测试夹具，能验证下一节的单次发送边界。
- **【已确认】** `Proxy` 设为空，不读取环境变量中的代理设置；确需代理时显式配置。连接池上限和空闲超时在实测后确定。

## 单次上游调用尝试的防护

**【已确认】**

- **请求体不可重放。** 用 `http.NewRequest` 传入 `bytes.Reader` 时，Go 会自动设置 `GetBody`，所以创建后要把 `req.GetBody` 设为 `nil`。在 Go 1.27.5 的 HTTP/1.1 实现里（`transport.go` 的 `shouldRetryRequest`、`request.go` 的 `isReplayable`）：
  - 新建的连接出错时不重发。
  - 复用的连接上什么都没写出就失败时，只有请求体为空或 `GetBody` 不为空才重发。
  - 其他错误要求请求可重放：方法幂等，或者带 `Idempotency-Key`、`X-Idempotency-Key` 头，前提都是请求体为空或 `GetBody` 不为空。

  所以请求体非空且 `GetBody` 为空时，HTTP/1.1 不会自动重发。两个幂等头本来就不转发，这里多一层保险。
- **不跟随重定向。** `http.Client.CheckRedirect` 返回 `http.ErrUseLastResponse`。Go 默认会把 301、302、303 改成 GET 再发一次；307、308 在 `GetBody` 为空且有请求体时本来就不跟随（`client.go` 的 `redirectBehavior`）。3xx 统一按上游错误处理。
- **网关和 Nginx 都不重试。** 应用层不重试（见[路线图](../roadmap.md)）。Nginx 设置 `proxy_next_upstream off`，见[运行环境](runtime.md#nginx-代理)。
- **验收不能只靠单元测试。** 单元测试检查 `GetBody` 为空只能证明配置写对了，还要用规格中[单次调用防护](../features/request-relay/spec.md#f-单次调用防护)一组场景在真实连接上观察，包括复用连接被重置的情况。

## 超时与期限

**【已确认】** M01 目标是以下各项均可配置。最终默认值在实测真实上游后确定。

现有取值见[网关配置](../../backend/configs/aits.yaml)、[常规 Compose](../../compose.yaml) 和[隔离验收覆盖](../../compose.acceptance.yaml)。验收时流式响应头、空闲、总时长分别为 2、4、24 秒，拨号、TLS 握手和非流式整体分别为 1、0.75、3 秒，单次写出为 2 秒，终态写库为 500 毫秒。Nginx 读超时常规为 120 秒、验收为 16 秒（[D15](runtime.md#验收环境) 单独用 750 毫秒）。`error_body_read_timeout` 的常规初值为 2 秒，验收用 500 毫秒。按下方公式，常规环境三条路径的预算分别为 103、65、5.5 秒，验收为 10.5、6、2.5 秒。计入 5 秒余量后分别需至少 108 秒和 15.5 秒，两套配置均满足。

| 名称 | 起点 | 终点 | 实现方式 |
| --- | --- | --- | --- |
| `request_body_read_timeout` | 开始读请求体 | 读到结尾 | `ResponseController.SetReadDeadline` |
| `db_op_timeout` | 每次鉴权查询或转发前写库开始 | 该次数据库操作结束 | 带期限的上下文，超时按数据库不可用返回 503 |
| `upstream_dial_timeout` | 开始建立 TCP 连接 | 连接建立 | `net.Dialer.Timeout`，只是分项上限，总时间由 `stream_header_timeout` 或 `non_stream_timeout` 约束 |
| `upstream_tls_handshake_timeout` | TCP 连接建立后开始 TLS 握手 | 握手完成 | `Transport.TLSHandshakeTimeout`，必须短于 `stream_header_timeout` 和 `non_stream_timeout`，握手停住时由它先到期 |
| `stream_header_timeout` | 流式请求调用 `Do` | 收到上游响应头 | 每个请求一个计时器，覆盖连接池排队、建连、TLS 和写出请求，收到响应头后停止。不使用 `Transport.ResponseHeaderTimeout`，它不覆盖排队和建连 |
| `stream_idle_timeout` | 提交响应头并 Flush 的时刻；之后每次成功写出完整事件或独立注释时重新计时 | 下一次成功写出 | 按网关的输出计时，而不是按收到上游字节计时：上游一点点发送却迟迟凑不成完整事件时，同样会超时。首段到达之前也受它约束 |
| `stream_max_duration` | 流式请求调用 `Do` | 流结束 | 请求上下文的截止时间 |
| `non_stream_timeout` | 非流式请求调用 `Do` | 读完上游响应体 | `context.WithTimeoutCause` |
| `error_body_read_timeout` | 收到上游非 2xx 响应头 | 读完至多 64 KiB 错误响应体或放弃 | 只用于提取日志元数据，到期即关闭响应体 |
| `client_write_timeout` | 每次向客户端写出 | 写出并 Flush 完成 | `ResponseController.SetWriteDeadline`，每次写之前重新设置 |
| `final_write_budget` | 开始终态写库 | 写库完成或放弃，含重试 | 解绑客户端取消的独立上下文，建议 500 毫秒 |

**任务 07 的计时实现**　[出站客户端](../../backend/internal/upstream/client.go)先构造不可重放的请求。拨号和握手仍分别由 Dialer 和 Transport 限制，不设置 Client.Timeout 或 Transport.ResponseHeaderTimeout。[转发入口](../../backend/internal/relay/forward.go)紧邻 Do 设置非流式整体或流式总期限。非流式成功读完就解除上游期限，后续校验和写出不占用读取预算。流式等头另设[可停止的计时器](../../backend/internal/relay/timeout.go)，Do 返回即停。有效的 SSE 头提交并 Flush 成功后，[流式处理](../../backend/internal/relay/stream.go)才启动空闲计时。

计时回调只取消出站上下文。停止计时器时，若回调已开始则等它退出，不复用已触发的计时器。只有转发完整事件或独立注释并 Flush 成功才重置空闲时限，收到零散字节、解析未完成、丢弃事件都不重置。总期限不随之重置。请求协程在读取、解码和写出失败时检查取消原因，按[统一收尾](../../backend/internal/relay/finish.go)处理。普通帧写出阻塞时若出站上下文已先因期限到期取消，后续 Write 或 Flush 失败保留超时终态，写出失败信息单独记录，不能再补发错误帧。若先检测到写出超时则按 client_write_timeout 收尾。已判定的 HTTP 错误不受后续错误体读取超时影响。已正常结束的上游即使最后写出失败仍记 completed。

**结束原因只认第一个。** 客户端断开、网关期限到期、上游出错、客户端写失败和网关停止可能同时发生。网关在内存中为每个网关请求只记录第一个被检测到的结束原因，之后发生的不覆盖它，终态按这个原因写库。各种结束原因对应的终态见[规格的结束原因与终态](../features/request-relay/spec.md#结束原因与终态)。

**Nginx 的读超时必须长于网关的最长静默。** Nginx 的 `proxy_read_timeout` 只限制两次从网关读到数据的间隔。网关在 Nginx 写完请求之后，最长可能连续多久不输出，取以下几条路径的最大值，每条都算到网关的第一个字节写出为止：

- **提交前**：`request_body_read_timeout` 加两次 `db_op_timeout`（鉴权和预写库），再加 `stream_header_timeout` 与 `non_stream_timeout` 中较大的一个，再加 `error_body_read_timeout`，最后加一次 `client_write_timeout`（写出错误响应或非流式响应）。
- **流式提交后**：响应头写出后，首段之前和流进行中都受 `stream_idle_timeout` 约束，再加一次 `client_write_timeout`（写出错误帧）。
- **最后一帧之后**：`final_write_budget` 加一次 `client_write_timeout`（写出结束块）。

`proxy_read_timeout` 取上述最大值再加 5 秒余量。只有配置满足这个约束时，提交前的超时才由网关判定并返回带 `x-request-id` 的 JSON 错误；网关启动时检查不了 Nginx 的配置，所以验收配置和部署配置都要按这个公式取值。流开始后如果 Nginx 仍然超时，只能断开连接，无法再改成 504。流的总时长由网关的 `stream_max_duration` 控制，不计入这个预算。

**Go 服务端。** `http.Server` 设置秒级的 `ReadHeaderTimeout` 和 `IdleTimeout`。`WriteTimeout` 设为 0，否则长时间的 SSE 会被截断；写出的期限改由 `client_write_timeout` 按次控制，慢客户端不会无限拖住网关。

**写出失败的观察。** 判断“网关完整写出了响应”和“写给客户端失败”都依赖写出错误。Gin 的 `ResponseWriter.Flush` 不返回错误；`http.ResponseController.Flush` 遇到只实现了 `http.Flusher` 的包装器时直接返回 `nil`（Go 1.27.5 `responsecontroller.go`）。实现时要拿到能报告错误的写出路径，不能只凭 `Write` 不报错就认定写出成功，数据可能在 Flush 时才失败。写出适配器由 `httpserver` 提供，要求见[后端代码结构与工程约定](backend.md#入口请求标识与写出)。[任务 04](../features/request-relay/issues/04-stream-relay.md#实施与验证)在真实连接上从 Write 观察到断开和写超时，汇总日志用 `write_stage` 和 `write_failure` 区分失败阶段与分类。本轮没有单独触发 Flush 失败。

## 提交前的上游错误

任务 06 已实现[规格的错误映射](../features/request-relay/spec.md#网关返回的错误)和[重试头规则](../features/request-relay/spec.md#重试相关的响应头)。两条转发路径在提交前共用以下步骤。

1. [转发入口](../../backend/internal/relay/forward.go)记录上游原状态和响应头到达时间。非 2xx 由 [httpError](../../backend/internal/relay/httperror.go) 确定 `http_error` 和对外错误码。429 仅检查单个 `Retry-After` 值，去除两端空格和制表符后超过 128 字节即省略。纯数字按字符检查，避免整数溢出或丢失前导零。HTTP 日期按三种格式解析并回写比对，合法值沿用原文，由收尾逻辑统一写出。修改前超长数字头在 Nginx 的表现见[额外边界实测](../features/request-relay/issues/06-upstream-http-errors.md#额外边界实测)。
2. 对已确定的 HTTP 错误，最多读取 64 KiB，gzip 按解压后的字节计。达到读取上限时先取消出站请求再关闭响应体。计时器到期也取消出站请求，使阻塞的读取返回。`error_body_read_timeout` 是上限，非流式整体或流式总期限的剩余时间更短时，错误体读取也会提前结束。提交前的 Nginx 预算仍按公式保守相加。遇到 101 或编码不受支持时不读取错误体，保留根据 HTTP 状态确定的分类。读取失败、超时或达到上限都不改变分类。按[已确认的日志策略](../progress.md#任务-06-的编码与重试头)丢弃正文，汇总日志只增加实际读取字节数 `error_body_bytes`，不采信上游的错误消息、类型或错误码。
3. 返回前统一先取消上游请求再关闭 HTTP 响应体，覆盖错误体解码失败、编码不受支持、媒体类型不符和响应超限等提前退出路径。实测见[任务 06](../features/request-relay/issues/06-upstream-http-errors.md#增量复核与最终回归)。[统一收尾](../../backend/internal/relay/finish.go)通过 [apierror](../../backend/internal/apierror/error.go) 写出 JSON。400 和 422 共用错误码，HTTP 状态按原值写出。上游 408 对外为 504，尝试仍记录原状态。上游的重试指示头不参与网关决策。
4. 收到 2xx 时，要求 200、单一且匹配的媒体类型、编码符合[请求头约定](#请求头)。检查失败不提交成功响应，按 `invalid_response` 收尾。

## 流式响应

**【已确认】**

- **提交条件。** 上游状态码是 200，且 `Content-Type` 用 `mime.ParseMediaType` 解析后是 `text/event-stream`（大小写不敏感，允许参数），才向客户端发送 200、`x-request-id` 和防缓冲头，并立即 Flush。其他 2xx，例如 201、204、206，按上游响应不符合协议处理。非 2xx 按错误映射返回。只从错误体提取有界、非敏感的日志元数据，不记录原文。读取限制见[提交前的上游错误](#提交前的上游错误)。
- **分工。** `relay` 负责读取和关闭上游响应体，逐段把字节交给 `sse`，在读取结束或出错时通知它。`sse` 只做校验和分帧，返回可转发的内容、结束原因和用量。计时、取消、写出及写库由 `relay` 负责。它根据第一个结束原因统一写出至多一个错误帧，帧中带 AITS 的 `x-request-id`。
- **逐行校验。** `sse` 跨批次拼接不完整的行，识别 LF、CRLF 和 CR，包括 CR 与 LF 分两次到达的情况。单行和单个事件都设上限（任务 04 暂用 1 MiB，最终值待验证）。当前实现按 UTF-8 字节计，不含行尾和分隔空行。事件内的注释和未知字段计入事件总数。**每一行先检查是否为合法 UTF-8**，包括注释行和字段行，不合法就按坏事件处理。
- **按事件分帧。** 空行表示一个事件结束。**事件完整后才写给客户端**，半个事件不写出。否则上游截断后补发的错误帧会和半个事件拼在一起，SDK 会先报 JSON 解码错误。
- **只转发数据。** 写给客户端的正常事件只有 `data:` 行加事件分隔的空行；`event` 字段只用于识别上游错误，不转发；`id:`、`retry:` 和未知字段一律丢弃。原因：
  - openai-python 3.66.0 的解码器（`_streaming.py` 的 `SSEDecoder.decode`）会一直记住最近一次的 `id:`，之后每遇到一个空行都会产出一个数据为空的事件，迭代时对空字符串做 JSON 解码就会报错。
  - 它在 `legacy` 流模式下对某些事件名（例如 `thread.` 开头）会把数据包进另一层对象，得到的不再是 Chat Completions 分片的形状。
- **注释与保活。** 事件之间以冒号开头的注释行立即转发并 Flush，保活注释因此能及时到达客户端。出现在事件内部的注释随事件丢弃。
- **完整事件的处理顺序。** 多行 `data:` 按 SSE 规则用换行拼接，转发时按换行拆回多行 `data:`。完整事件按以下顺序判断，前一条命中就不再往下：
  1. 任一行不是合法 UTF-8，或行、事件超过上限：坏事件，结束原因 `invalid_response`。
  2. `event` 字段是 `error`，不论有没有数据、数据是什么：上游流内错误，结束原因 `stream_interrupted`，错误码 `upstream_error`。
  3. 没有 `data:` 行：整个事件丢弃，不转发，继续读下一个事件。
  4. 数据正好是 `[DONE]` 时不再读取后续数据。当前实现先取消上游读取，再向客户端写出 `[DONE]` 并 Flush。若写出失败，上游尝试仍记为已完成，网关请求按写出失败收尾。
  5. 数据不是合法 JSON 或不是对象：坏事件，结束原因 `invalid_response`。
  6. 数据是 JSON 对象且 `error` 字段为真值：上游流内错误，同第 2 条。
  7. 其他事件：提取用量（规则见[持久化](persistence.md#用量提取规则)），转发，Flush。
- **截断。** 上游连接结束时还没有收到 `[DONE]`，包括留有半个事件的情况：丢弃半个事件，结束原因 `stream_interrupted`。
- **不同结束原因的处理。** 如果首先发生的是[网关排空到期](backend.md#进程生命周期)，走停机分支。客户端已断开或写出已经失败时不再写错误帧。其余需要报错且连接仍可写的情况，先取消上游请求，再在 `client_write_timeout` 内写出错误帧并 Flush，然后按下一条正常结束，不劫持连接，也不强行断开 TCP。
- **结束顺序【已确认】。** 写完最后一帧并 Flush 后，先在 `final_write_budget` 内完成终态写库，再让处理函数返回，由 HTTP 层发送分块传输的结束块。最后一次 Flush 之后、写库之前，把写出期限重新设为写库预算加 `client_write_timeout`，避免结束块因为等写库而写出超时。
  - 这保证的是 **HTTP 响应在线路上完成时，终态已经入库**（写库成功的情况下）。用普通 HTTP 客户端读到结束块就能验证。
  - SDK 读到 `[DONE]` 或错误帧后会自行结束并关闭连接，不等结束块，所以从 SDK 一侧观察时，终态可能还差一个写库预算，按规格的[计时口径](../features/request-relay/spec.md#时限的测量方法)轮询。
  - 写库在预算内失败时，结束块照常发出，记录暂留处理中，处理方式见[持久化](persistence.md#写入时机)。
- **客户端取消。** 上游请求使用从请求上下文派生的上下文，客户端断开时上游调用尝试随之取消。终态写库使用解绑的上下文。HTTP/1.1 连接上，上游请求取消会关闭到上游的 TCP 连接；Docker Desktop 端口转发和 Nginx 会不会把断开及时传过去，仍【待验证】。

## 非流式响应

**【已确认】**

- **提交条件。** 上游状态码是 200 且媒体类型是 `application/json`，才读取响应体。响应体在解压后限制大小，具体上限待定，并受 `non_stream_timeout` 约束。读完后检查最小结构：顶层是 JSON 对象、没有真值 `error` 字段、`choices` 是数组。不满足时返回 502，上游调用尝试记为 `invalid_response`。缺少 `usage` 和出现扩展字段都允许。非 2xx 和其他 2xx 的处理与流式相同。
- **提交与结束顺序。** 检查通过后，不设置 `Content-Length`，写出完整响应体并 Flush，响应因此以分块传输发出。然后在 `final_write_budget` 内完成终态写库，再让处理函数返回，HTTP 层随后发送结束块。如果带 `Content-Length` 一次写完，客户端读够字节数就认为响应结束，无法保证终态先入库。写出期限的处理与流式相同。读取中途失败或超时时还没提交，可以返回干净的 502 或 504。
- **当前实现。** [非流式检查](../../backend/internal/relay/nonstream.go)在暂定的 1 MiB 上限外多读一个字节。恰好到达上限且读到正常结尾时继续检查，超限、gzip 头或校验和错误、压缩数据损坏、非法 UTF-8 或 JSON 结构错误记为 `invalid_response`。解压前单独记录 HTTP 读取错误。HTTP 正常结束、gzip 意外结束时记为 `invalid_response`。HTTP 本身提前断开时记为 `connection_error`，即使已经读到能单独解析的 JSON 也不提交成功或提取用量。正式上限仍[待拍板](../features/request-relay/spec.md#未定事项)。
- 用量从响应 JSON 的 `usage` 字段提取，规则与流式相同。
