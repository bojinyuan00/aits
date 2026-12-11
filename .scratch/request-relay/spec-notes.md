# request-relay 规格草稿：SSE 与错误验收

> 临时笔记，供 `/to-spec` 生成正式规格 `docs/features/request-relay/spec.md` 时使用（本地任务配置见 [issue-tracker](../../docs/agents/issue-tracker.md)）。正式规格写入后，本文件是否保留由项目负责人决定。网关内部实现见[转发链路](../../docs/architecture/relay.md)，运行拓扑和数据记录分别见[运行环境](../../docs/architecture/runtime.md)和[持久化](../../docs/architecture/persistence.md)。状态标注约定见 [AGENTS.md](../../AGENTS.md)。

## 已确认的验收范围

【已确认】见[路线图 M01](../../docs/roadmap.md#m01--单上游请求转发)：用 OpenAI Python SDK 验收文本 `POST /v1/chat/completions` 的非流式和 SSE。用可控假上游重复验收：正常转发、及时收到首段 SSE、鉴权失败、限流、超时、断流、取消、缺失用量和重复用量分片。响应提交前返回脱敏错误，流开始后发送脱敏错误帧再结束流。客户端取消要传到上游。首期只做单次上游尝试。

2026-12-10 项目负责人在 [Antigravity 评审](../reviews/antigravity-m01-design-review.md)后确认：

- 【已确认】错误体和错误帧的 `message` 附带 AITS 的 `x-request-id`。
- 【已确认】上游超时返回 504 时带 `x-should-retry: false`。

2026-12-11 项目负责人确认：

- 【已确认】上游 429 的 `Retry-After` 超过 120 秒时原样返回，不截断，规则见“重试相关的响应头”。这一条替代评审建议的 1 到 120 秒清洗。
- 【已确认】上游响应不符合协议时，上游调用尝试的结果记为 `invalid_response`。

## 已核对的 SDK 行为

以下内容在 openai-python 3.66.0 源码中核对过，开工时锁定 SDK 版本后再复核一次。

- 默认 `max_retries=2`，遇到 408、409、429、5xx、连接错误和超时都会自动重试，并遵从响应头 `x-should-retry`。每次重试都是一个新的网关请求，各自有自己的 `x-request-id` 和上游调用尝试。
- 响应头 `retry-after` 超过 120 秒时，SDK 直接放弃重试，这条判断优先于 `x-should-retry`（`_base_client.py` 的 `_should_retry`，`_constants.py` 的 `MAX_RETRY_AFTER_DELAY`）。
- SDK 默认不发送 `Idempotency-Key`，需要时通过 `extra_headers` 传入。
- 非流式响应的 `completion._request_id` 和 HTTP 错误对象的 `request_id` 都取自响应头 `x-request-id`。流内抛出的 `APIError` 不带这个字段，验收时从 `stream.response.headers` 读取。
- Chat Completions 默认使用 `legacy` 流模式。收到含 `error` 字段的 `data:` 行时，SDK 抛出 `APIError`，无论是否带 `event: error`。收到 `[DONE]` 则正常结束迭代。
- `data:` 行不是合法 JSON 时，SDK 抛出 `json.JSONDecodeError`，而不是 `APIError`。
- 连接正常结束但没有收到 `[DONE]` 时，SDK 的迭代静默结束，不报错。所以网关在上游截断时必须补发错误帧，否则客户端会把截断的流当成完整回答。

## 客户端可见的行为

### 响应提交点

**【建议】**

- **流式**：上游返回 2xx 且 `Content-Type` 为 `text/event-stream` 时，才向客户端发送 200 和 `x-request-id`。此前的错误都按 HTTP 错误返回。
- **非流式**：读完上游的完整响应体后再提交，读取中途失败或超时也能返回 HTTP 错误。
- 备选方案是流式等到上游第一个数据事件再提交，能把“200 后立刻在流内报错”也转成 HTTP 错误，但逻辑更复杂，M01 不采用。

### 错误体与错误帧

- **【建议】** 错误体沿用 OpenAI 的结构 `{"error": {"message", "type", "code", "param"}}`，`param` 一般为 `null`。
- **【已确认】** `message` 是通用说明加请求标识，例如 `"Upstream service error (request id: req_...)"`，不包含上游的原始错误信息、地址和凭据。
- **【建议】** 流内错误帧是一行不带 `event` 字段的 `data:`，内容同样是上述错误结构。发完后 Flush，正常结束响应体，不再发 `[DONE]`，也不强行断开 TCP。实现方式见[转发链路](../../docs/architecture/relay.md#流式响应)。

### 错误映射

**【建议】** `error.code` 同时写入网关请求的 `error_code`。

| 情形 | HTTP 状态 | `error.type` | `error.code` | 说明 |
| --- | --- | --- | --- | --- |
| AITS Key 缺失、无效或已撤销 | 401 | `invalid_request_error` | `invalid_api_key` | 沿用 OpenAI 协议的错误码名称 |
| 请求体不是合法 JSON，或缺少 `model`、`messages` | 400 | `invalid_request_error` | `invalid_request` | |
| 请求体超过上限 | 413 | `invalid_request_error` | `request_too_large` | 经过 Nginx 时通常由 Nginx 先返回，结构相同，但没有 `x-request-id`，也不写记录 |
| 模型未开放 | 404 | `invalid_request_error` | `model_not_found` | |
| 数据库不可用，或转发前写记录失败 | 503 | `server_error` | `service_unavailable` | 不能误报为 401 |
| 上游 400、422 | 原状态码 | `invalid_request_error` | `upstream_invalid_request` | M01 只用通用说明；V1 再考虑按白名单透传上游的错误码 |
| 上游 401、403、404、其他未列出的 4xx、3xx、5xx | 502 | `server_error` | `upstream_error` | 上游 401 不原样返回，否则客户端会误以为自己的 Key 有问题 |
| 上游 408、响应头前超时、非流式整体超时 | 504 | `server_error` | `upstream_timeout` | 带 `x-should-retry: false`【已确认】 |
| 上游 429 | 429 | `rate_limit_error` | `upstream_rate_limited` | 按下文规则返回 `Retry-After` |
| 连接上游失败或连接被重置 | 502 | `server_error` | `upstream_error` | |
| 上游响应不符合协议：流式请求返回 2xx 但不是 SSE，或非流式响应体不是合法 JSON | 502 | `server_error` | `upstream_error` | |
| 网关内部错误 | 500 | `server_error` | `internal_error` | |
| 流中空闲超时，或超过流最长时长 | 错误帧 | `server_error` | `upstream_timeout` | |
| 流被截断，包括没有 `[DONE]` 就结束 | 错误帧 | `server_error` | `stream_interrupted` | |
| 上游在流内发出错误事件 | 错误帧 | `server_error` | `upstream_error` | 不转发上游的原始错误内容 |

### 重试相关的响应头

- **【已确认】** 504 带 `x-should-retry: false`，避免 SDK 重发代价高的慢请求。
- **【建议】** 其他状态不设置 `x-should-retry`，交给 SDK 的默认规则。上游的 `x-should-retry` 不转发。
- **【已确认】** 上游 429 带 `Retry-After` 时，只接受正整数秒或 HTTP 日期（换算成秒），超过 3600 秒按 3600 返回，无法解析就不返回。超过 120 秒的值保持原样，不截断成 120：SDK 看到超过 120 秒会直接放弃重试，符合上游的要求；截断反而会让 SDK 提前重试，再次撞上限流。

## 验收约定

**【建议】**

- **关闭 SDK 重试。** 故障场景一律设 `max_retries=0`，否则一次失败会变成三个网关请求和三次上游调用尝试，“单次上游调用尝试”就无法判断。默认重试的行为由“单次调用防护”一组单独验证。
- **四层断言。** 每个场景从四个层面断言：经 Nginx 读到的原始 SSE 字节、SDK 的返回值或异常、假上游观察到的调用、按 `x-request-id` 查到的记录。
- **场景指令。** 测试脚本把场景指令写在最后一条用户消息里，例如 `{"scenario": "disconnect_mid_stream", "run_id": "..."}`。网关只改写 `model`，其余字段原样转发（见[转发链路](../../docs/architecture/relay.md#处理顺序)），所以指令能到达假上游。假上游据此选择行为，并按 `run_id` 记录收到的调用次数、请求头、请求参数和连接关闭时间，供脚本查询。
- **流式用量参数。** M01 由验收脚本显式设置 `stream_options.include_usage=true`，网关只透传。
- **超时配置。** 验收配置把各项超时缩短到秒级，具体值写在验收用的配置文件里。

### 时限的测量方法

**【建议】** 三个时限的建议初值分别为：首段送达 500 毫秒，取消传播到上游 1 秒，终态可查 2 秒。这些值基于本机环境，实测后再定。

- **预热。** 每组场景先发一次不计时的请求，排除连接建立和冷启动的抖动。
- **只用客户端时钟。** 宿主机和容器的时钟可能有偏差，计时都在验收脚本一侧完成。
- **首段送达**：假上游收到请求后立即发首段，然后停顿至少 3 秒。从 SDK 发出请求开始计时，到收到第一个分片为止。
- **取消传播**：从客户端关闭连接开始计时，脚本每 50 毫秒查询一次假上游，直到假上游报告连接已关闭。
- **终态可查**：客户端读完流或关闭连接后，执行 `aits request show --json --wait 2s`，命令在 2 秒内返回终态即为通过。`docker compose exec` 本身的启动耗时不计入。
- 每个计时场景连续执行 5 次，每次都要满足时限。

## 场景矩阵

**【建议】** “记录”一列依次为请求结果、上游调用尝试的结果、用量状态，术语见[术语表](../../GLOSSARY.md)。除特别说明外，假上游都只应观察到 1 次调用。

### 正常与用量

| # | 场景 | 假上游行为 | 客户端应看到 | 记录 |
| --- | --- | --- | --- | --- |
| A1 | 非流式正常 | 返回 200 和 `usage` | 200，内容一致，带 `x-request-id` | `succeeded` / `completed` / `upstream_reported` |
| A2 | 流式正常 | 若干分片、用量分片、`[DONE]` | 分片顺序与内容一致，以 `[DONE]` 结束；假上游收到的 `stream_options.include_usage=true` 未被改动 | `succeeded` / `completed` / `upstream_reported` |
| A3 | 首段及时送达 | 立即发首段，停顿至少 3 秒后继续 | 首段在时限内到达 | `succeeded` / `completed` / `upstream_reported` |
| A4 | 保活注释 | 首段后每秒发一行 `: keep-alive` 注释，总时长超过 `stream_idle_timeout`，然后正常结束 | 原始字节中能看到注释，没有触发空闲超时 | `succeeded` / `completed` / `upstream_reported` |
| A5 | 流式缺失用量 | 正常结束，没有用量分片 | 正常 | `succeeded` / `completed` / `missing`，三项 Token 为 `NULL` |
| A6 | 用量全为 `null` | 每个分片都带 `"usage": null`，没有有效用量 | 正常 | 同 A5，`usage_chunk_count=0` |
| A7 | 非流式缺失用量 | 200，没有 `usage` | 正常 | 同 A5 |
| A8 | 真实的 0 | 用量中 `completion_tokens=0` | 正常 | `upstream_reported`，该字段为 `0` 而非 `NULL` |
| A9 | 用量缺项 | 用量只有 `prompt_tokens` | 正常 | `upstream_reported`，`completion_tokens` 和 `total_tokens` 为 `NULL`，不推算 |
| A10 | 重复用量分片 | 分两种：两份相同，以及累计递增 | 正常，分片原样转发 | 一份用量，取最后一份，`usage_chunk_count=2` |

### 转发前拦截与数据库

假上游都应观察到 0 次调用。

| # | 场景 | 操作 | 客户端应看到 | 记录 |
| --- | --- | --- | --- | --- |
| B1 | Key 无效 | 使用不存在的 Key | 401 `invalid_api_key` | `rejected`，无上游调用尝试 |
| B2 | Key 已撤销 | 撤销后继续使用 | 401 `invalid_api_key` | 同 B1 |
| B3 | 请求体不是合法 JSON | 直接发送非法字节 | 400 `invalid_request` | 同 B1 |
| B4 | 模型未开放 | 请求未配置的对外模型 | 404 `model_not_found` | 同 B1 |
| B5 | 请求体过大 | 发送超过 10 MB 的请求体 | 413 JSON 错误体，没有 `x-request-id` | 由 Nginx 拦截，无记录 |
| B6 | 鉴权时数据库不可用 | 停止 `postgres` 后发请求 | 503 `service_unavailable`，不是 401 | 无记录，有错误日志 |
| B7 | 转发前写记录失败 | 用数据库权限或故障注入让写入失败、查询正常 | 503 `service_unavailable` | 无记录，有错误日志 |

### 上游 HTTP 错误

流式和非流式各跑一次。

| # | 场景 | 假上游行为 | 客户端应看到 | 记录 |
| --- | --- | --- | --- | --- |
| C1 | 上游参数错误 | 返回 400 | 400 `upstream_invalid_request`，通用说明 | `failed` / `http_error` / `missing` |
| C2 | 上游鉴权失败 | 返回 401 | 502 `upstream_error`，不暴露上游凭据问题 | `failed` / `http_error` / `missing` |
| C3 | 上游限流 | 返回 429，分别带 `Retry-After: 5`、`Retry-After: 600` 和非法值 | 429 `upstream_rate_limited`，`Retry-After` 依次为 5、600 和不返回 | `failed` / `http_error` / `missing` |
| C4 | 上游 5xx | 返回 500 | 502 `upstream_error` | `failed` / `http_error` / `missing` |
| C5 | 流式返回的不是 SSE | 流式请求返回 200 和 `application/json` | 502 `upstream_error` | `failed` / `invalid_response` / `missing` |
| C6 | 非流式响应体中途断开 | 返回响应头，发送一半响应体后关闭连接 | 502 `upstream_error` | `failed` / `connection_error` / `missing` |

### 超时与流中异常

| # | 场景 | 假上游行为 | 客户端应看到 | 记录 |
| --- | --- | --- | --- | --- |
| D1 | 响应头前超时 | 不返回响应头 | 超时后不久收到 504 `upstream_timeout`，带 `x-should-retry: false`；假上游观察到连接被关闭 | `failed` / `timeout` / `missing` |
| D2 | 非流式整体超时 | 返回响应头后慢速发送响应体，超过 `non_stream_timeout` | 504 `upstream_timeout` | `failed` / `timeout` / `missing` |
| D3 | 流中空闲超时 | 发出首段后不再发送 | 首段、错误帧 `upstream_timeout`，连接结束，无 `[DONE]`，SDK 抛 `APIError` | `failed` / `timeout` / `missing` |
| D4 | 超过流最长时长 | 持续慢速发送，超过 `stream_max_duration` | 部分分片、错误帧 `upstream_timeout` | `failed` / `timeout` / `missing` |
| D5 | 断流 | 发出部分分片后关闭连接 | 部分分片、错误帧 `stream_interrupted`，连接结束 | `failed` / `stream_interrupted` / `missing` |
| D6 | 缺少 `[DONE]` | 发完所有分片和用量分片后关闭连接，不发 `[DONE]` | 全部分片、错误帧 `stream_interrupted`，SDK 抛 `APIError` | `failed` / `stream_interrupted` / `upstream_reported` |
| D7 | 上游流内错误 | 返回 200 后在流内发出错误事件 | 错误帧 `upstream_error`，不含上游原文，连接结束 | `failed` / `stream_interrupted` / `missing` |

### 客户端取消

| # | 场景 | 假上游行为 | 客户端应看到 | 记录 |
| --- | --- | --- | --- | --- |
| E1 | 流中取消 | 慢速持续发送，客户端读到几个分片后关闭 | 假上游在时限内观察到连接关闭 | `cancelled` / `cancelled` / `missing`，`http_status=200` |
| E2 | 静默等待中取消 | 不返回响应头，客户端等 1 秒后关闭；流式和非流式各一次 | 假上游在时限内观察到连接关闭 | `cancelled` / `cancelled` / `missing`，`http_status` 为空 |

### 单次调用防护

| # | 场景 | 假上游行为 | 应观察到 | 记录 |
| --- | --- | --- | --- | --- |
| F1 | SDK 默认重试 | 返回 500，SDK 使用默认 `max_retries=2` | 假上游收到 3 次调用，SDK 最终抛出的错误带最后一次的 `x-request-id` | 3 个网关请求，`x-request-id` 各不相同，各有 1 次上游调用尝试，都是 `failed` / `http_error` / `missing` |
| F2 | 504 不被重试 | 不返回响应头，SDK 使用默认重试 | 假上游只收到 1 次调用 | `failed` / `timeout` / `missing` |
| F3 | 上游重定向 | 分别返回 301、302、307、308 | 502 `upstream_error`；假上游只收到 1 次调用，网关不跟随重定向 | `failed` / `http_error` / `missing` |
| F4 | 复用连接被重置 | 先完成一次正常请求，让网关与假上游建立长连接；下一次请求到达时重置该连接。客户端通过 `extra_headers` 发送 `Idempotency-Key` | 502 `upstream_error`；假上游只收到这次请求的 1 次调用，且请求头中没有 `Idempotency-Key` | `failed` / `connection_error` / `missing` |

HTTP/2 的自动重发（见[转发链路](../../docs/architecture/relay.md#单次上游调用尝试的防护)）在假上游上不好复现，用网关的单元测试检查发往上游的请求 `GetBody` 为空。

### 重启与中断

| # | 场景 | 操作 | 应观察到 |
| --- | --- | --- | --- |
| G1 | 正常重启 | 签发 Key，跑 A1 和 A2，然后执行 `docker compose restart` | 同一个 Key 仍可用，原 `x-request-id` 查到的记录不变 |
| G2 | 停止后启动 | 同 G1，改为 `docker compose down` 后再 `docker compose up -d` | 同 G1 |
| G3 | 网关异常退出 | 流进行中强制杀掉网关容器，再启动 | 启动清扫后记录为 `failed` / `gateway_interrupted` / `missing` |

## 仍待拍板

1. **V1 是否强制注入 `include_usage`。** WorkBuddy 等客户端不一定发这个参数，不注入就拿不到流式用量；注入的话，还要对没有请求用量的客户端过滤掉用量分片。V1 开工前决定。真实联调时记录 AITS 发往上游的参数和收到的用量分片，作为决策依据。
2. **时限阈值。** 上面的三个初值实测后确定。
3. **非流式响应体上限。** 具体值待定，需要参考真实上游的最大响应。

【待验证】公司网关的流式用量是只发一次还是累计上报，需要联调确认，取值规则见[持久化](../../docs/architecture/persistence.md#用量提取规则)。
