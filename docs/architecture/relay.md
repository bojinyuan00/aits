# 转发链路

> 状态：设计中，尚未实施。本文按主题持续维护，记录网关转发一次网关请求的内部实现约束。客户端看得到的行为，包括响应提交点、错误体、错误帧和错误映射，以 request-relay 规格为准，规格落地前见 [SSE 与错误验收草稿](../../.scratch/request-relay/spec-notes.md)。部署拓扑见[运行环境](runtime.md)，记录方式见[持久化](persistence.md)。状态标注约定见 [AGENTS.md](../../AGENTS.md)。

## 处理顺序

**【建议】**

1. **读取请求体。** 用 `http.MaxBytesReader` 限制大小，上限与 Nginx 的 `client_max_body_size` 一致（见[运行环境](runtime.md#nginx-代理)），并用 `io.ReadAll` 读到结尾。Go 的 HTTP 服务端在请求体读到结尾后，才开始在后台监测客户端断开；不读完，客户端取消就传不到请求上下文。
2. **鉴权与校验。** 按[持久化](persistence.md#写入时机)的规则处理鉴权、拦截和记录。
3. **改写请求体。** 把顶层解析成 `map[string]json.RawMessage`，校验 `model` 和 `stream`，只把 `model` 换成上游模型名，其余字段原样保留。不要反序列化成结构体再序列化，否则会丢掉 `tools` 等网关不认识的字段。
4. **构造上游请求并发送。** 遵守下面的请求头白名单和单次调用防护。
5. **转发响应。** 流式与非流式分别处理，见后两节。

## 请求头白名单

**【建议】**

- **发往上游**：只设置 `Content-Type: application/json`、`Accept`（流式为 `text/event-stream`）、`Authorization: Bearer <上游凭据>` 和固定的 `User-Agent`。客户端的 `Authorization`、`Cookie`、`Host`、`Accept-Encoding`、`Idempotency-Key`、`X-Idempotency-Key` 和逐跳头一律不转发。
- **不转发 `Accept-Encoding`**：Go 的 `http.Transport` 在请求没有手动设置该头时，会自动协商压缩并解压响应。手动设置后就不再自动解压，网关将无法解析压缩过的流和用量。
- **返回客户端**：只发送 AITS 的 `x-request-id`、`Content-Type`、流式防缓冲头、经过清洗的 `Retry-After`，以及规格规定的 `x-should-retry`。上游的 `Set-Cookie`、追踪头和上游自己的请求标识都不转发，上游请求标识只写入数据库。

## 单次上游调用尝试的防护

**【建议】**

- **请求体不可重放。** 发往上游的请求设置 `req.GetBody = nil`。Go 1.23 的 `net/http` 在两种情况下会自动重发带请求体的 POST：HTTP/1.1 在复用的连接上出错，且请求带 `Idempotency-Key` 头；HTTP/2 遇到 `GOAWAY`、`REFUSED_STREAM` 等错误，此时不需要幂等头，只要 `GetBody` 不为空。依据见 Go 源码 `net/http/request.go` 的 `isReplayable`、`transport.go` 的 `shouldRetryRequest`、`h2_bundle.go` 的 `http2shouldRetryRequest`。HTTP/2 这几类重发，按协议语义上游通常没处理过请求，但统一禁止更容易验证。
- **不跟随重定向。** `http.Client.CheckRedirect` 返回 `http.ErrUseLastResponse`。Go 默认会跟随 307/308 重发 POST，也会跟随 301/302/303 改成 GET 再发一次。
- **网关不做重试。** M01 只做单次上游尝试（见[路线图](../roadmap.md)）。
- **【待验证】** 在锁定的 Go 版本上，用验收草稿中“单次调用防护”一组场景实测。

## 超时分层

**【建议】** 以下超时都可配置。默认值在实测真实上游后确定，验收配置把它们缩短到秒级。

| 超时 | 含义 | 实现方式 |
| --- | --- | --- |
| `upstream_dial_timeout` | 与上游建立 TCP 连接和完成 TLS 握手 | `net.Dialer.Timeout` 和 `TLSHandshakeTimeout` |
| `stream_response_header_timeout` | 流式请求发出后，等待上游响应头 | 每个请求单独计时，收到响应头后停止。不用 `Transport.ResponseHeaderTimeout`，它是流式和非流式共用的 |
| `stream_idle_timeout` | 流式响应中，两次收到上游数据的最长间隔 | 每次读到数据就重置计时。SSE 注释行也算收到数据 |
| `stream_max_duration` | 单个流的最长持续时间，防止异常上游无限保活 | 请求上下文的截止时间 |
| `non_stream_timeout` | 非流式请求从发出到读完响应体的整体上限 | `context.WithTimeout`，不使用响应头超时 |

约束：

- Nginx 的 `proxy_read_timeout` 只限制两次读取之间的间隔，必须大于 `stream_response_header_timeout`、`stream_idle_timeout` 和 `non_stream_timeout` 中的最大值，这样超时错误才由网关返回。流的总时长由网关的 `stream_max_duration` 控制。
- Go 的 `http.Server` 设置秒级的 `ReadHeaderTimeout` 和 `IdleTimeout`。`WriteTimeout` 设为 0，否则长时间的 SSE 会被截断。
- 上游超时返回 504 时带 `x-should-retry: false`【已确认】，客户端可见的规则见验收草稿。

## 流式响应

**【建议】**

- **提交前检查。** 上游返回 2xx，且 `Content-Type` 是 `text/event-stream`，才向客户端提交 200。否则读完响应体，按上游错误返回。
- **按行解析。** 用 `bufio.Reader` 逐行读取，单行设上限（建议 8 MB）。不用 `bufio.Scanner`，它默认单行上限 64 KB，遇到很长的 `data:` 行会报错中断。
- **逐事件转发。** 每收到一个上游事件，包括以冒号开头的注释行，立即写给客户端并 Flush。保活注释也要转发，否则 Nginx 可能把长时间没有数据的流当成超时。
- **提取用量。** 从 `data:` 行 JSON 的 `usage` 字段提取，有效用量的判定规则见[持久化](persistence.md#用量提取规则)。
- **结束判定。** 收到 `data: [DONE]` 是正常结束。上游连接结束时既没有 `[DONE]` 也没有错误事件，按截断处理。
- **出错结束。** 写完错误帧并 Flush 后，处理函数正常返回，由 HTTP 层发送分块传输的结束块。不要劫持连接或强行断开 TCP，否则 SDK 可能报连接错误，而解析不到错误帧。
- **客户端取消。** 上游请求使用从请求上下文派生的上下文，客户端断开时上游调用尝试随之取消。终态写库使用解绑的上下文，见[持久化](persistence.md#写入时机)。

## 非流式响应

**【建议】**

- 读完上游的完整响应体后，再向客户端提交。响应体大小设上限，具体值待定。读取中途失败或超时，仍可以返回干净的 502 或 504。
- 从响应 JSON 的 `usage` 字段提取用量，规则与流式相同。
