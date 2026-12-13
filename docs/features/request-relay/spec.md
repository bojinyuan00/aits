# request-relay 规格：单上游请求转发

**Milestone:** M01

**Status:** ready-for-agent

> 本文是 request-relay 功能的正式规格，描述客户端看得到的转发行为、错误契约和验收标准。实现层面的约束见[转发链路](../../architecture/relay.md)、[持久化](../../architecture/persistence.md)和[运行环境](../../architecture/runtime.md)，业务范围以[路线图 M01](../../roadmap.md#m01--单上游请求转发)为准，术语以[术语表](../../../GLOSSARY.md)为准。
>
> 状态：2026-12-11 项目负责人审阅确认，可以拆分实施任务（状态取值见[任务跟踪配置](../../agents/issue-tracker.md#规格状态)）。正文按节标注，【已确认】条目的确认日期和来源集中列在[已确认的决定](#已确认的决定)；仍未定的数值标【待拍板】，需要实测的事实标【待验证】，都在对应条目处。规格确认不等于开工，实施时间由项目负责人决定。

## 问题陈述

项目负责人已经在 WorkBuddy 里验证过公司网关可用，但每个客户端、脚本都要单独配置上游地址和上游凭据，调用结果和 Token 用量也没有地方统一记录。AITS 的最终目标是让开发者只配置一个 AITS 地址和自己的访问 Key，就能调用 AITS 开放的模型，并能查到每次调用的结果和用量。

在做注册、控制台这些面向用户的功能之前，需要先证明最核心的一段可靠：一次模型调用经过 AITS 转发到上游，客户端拿到的结果与直连上游一致，SSE 能及时逐段送达，出错时客户端拿到的是可理解、不泄露上游细节的错误，并且每次调用的结果和用量都被准确记录，重启后仍可查。

难点在边界情况。上游可能限流、超时、断流、发出格式不对的事件，客户端可能中途取消，网关自己可能重启或写库失败。OpenAI SDK 对这些情况有各自的处理方式：哪些状态会自动重试、流断开时会不会报错、遇到坏事件抛什么异常。任何一处处理不当，客户端就可能把截断的回答当成完整回答、对慢请求重复发起昂贵的重试，或者账上漏记、多记用量。

## 方案

M01 交付一个本地运行的 AITS：Nginx 作为统一入口，Go 网关把文本 `POST /v1/chat/completions` 转发到一个已配置的上游，PostgreSQL 记录网关请求、上游调用尝试和用量。

从使用者角度看：

- 开发者用 OpenAI Python SDK，把 `base_url` 指向 AITS、`api_key` 设为本地测试访问 Key，即可发起非流式和流式调用，响应内容与上游一致。
- 网关生成的每个响应都带 AITS 的 `x-request-id`，错误信息里也带着它。项目负责人用一条本地命令按这个标识查到请求结果和用量。
- 响应开始之前出错，客户端收到 OpenAI 格式的脱敏错误；流已经开始后出错，客户端收到一个脱敏错误帧，流随后结束，SDK 抛出 `APIError`，不会把截断的流当成完整回答。
- 客户端取消调用时，取消及时传到上游。每个网关请求最多向上游发起一次调用，网关、Nginx 和 Go 的 HTTP 层都不会自动重发。
- 上游报告的用量原样记录，缺失与真实的 `0` 能区分，重复的用量分片不会重复计入。
- 网关和数据库正常重启后，已签发的访问 Key 仍可用，已完成的请求仍能按原 `x-request-id` 查到。
- 以上行为用一个可控的假上游在本机重复验收，再在获准后用真实上游联调。

## 用户故事

### 调用

1. 作为开发者，我想把 OpenAI SDK 的 `base_url` 指向 AITS、使用 AITS 的访问 Key，就能调用 AITS 开放的模型，这样我不用在每个工具里配置上游地址和上游凭据。
2. 作为开发者，我想用非流式方式调用 `POST /v1/chat/completions` 并拿到与上游一致的完整响应，这样现有代码不用改。
3. 作为开发者，我想用 SSE 流式调用，并按上游的顺序收到每个分片，最后以 `[DONE]` 结束，这样我能逐字显示回答。
4. 作为开发者，我想在上游开始输出后立即收到首段内容，而不是等整段回答生成完，这样交互不会卡顿。
5. 作为开发者，我想在上游只发保活注释、长时间没有内容时连接仍然保持，这样慢模型的长回答不会被中间层掐断。
6. 作为开发者，我想请求中除模型名以外的字段都以相同的 JSON 值到达上游，包括 AITS 不认识的扩展字段，这样我能使用上游支持的参数。
7. 作为开发者，我想用 AITS 的对外模型名发起调用，由 AITS 换成上游模型名，这样上游更换时我不用改代码。
8. 作为开发者，我想在网关生成的每个响应里拿到 AITS 的 `x-request-id`，这样出问题时我能把这个标识交给项目负责人排查。

### 拦截与错误

9. 作为开发者，我想在没带访问 Key、Key 无效或已撤销时收到 401 `invalid_api_key` 和 `WWW-Authenticate` 头，这样 SDK 抛出的是鉴权错误，我知道该检查 Key。
10. 作为开发者，我想在请求体不是 JSON 对象、缺少 `model`、`stream` 类型不对或 `messages` 为空时收到 400 `invalid_request`，这样我能在请求到达上游之前发现自己的错误。
11. 作为开发者，我想在请求的模型没有开放时收到 404 `model_not_found`，这样我知道是模型名的问题，而不是服务故障。
12. 作为开发者，我想在路径、方法或 `Content-Type` 不对时分别收到 404、405、415 的 JSON 错误，而不是 HTML 页面，这样 SDK 能正常解析错误。
13. 作为开发者，我想在请求体超过 10 MiB 时收到 413 `request_too_large`，这样我知道要缩短上下文。
14. 作为开发者，我想在上游拒绝我的参数时收到原状态码和 `upstream_invalid_request`，这样我知道问题出在请求内容上。
15. 作为开发者，我想在上游限流时收到 429 和符合[重试头条件](#重试相关的响应头)的 `Retry-After`，这样 SDK 能按上游的要求等待或放弃重试。
16. 作为开发者，我想在上游超时时收到 504 `upstream_timeout` 并带 `x-should-retry: false`，这样 SDK 不会自动重发代价很高的慢请求。
17. 作为开发者，我想在上游鉴权失败时收到 502 `upstream_error` 而不是 401，这样我不会误以为自己的访问 Key 有问题。
18. 作为开发者，我想在上游返回的内容不符合协议时，响应开始前收到 502 `upstream_error`，流开始后收到 `upstream_error` 错误帧，这样 SDK 抛出的是明确的错误，而不是解析失败。
19. 作为开发者，我想在 AITS 的数据库不可用时收到 503 `service_unavailable` 而不是 401，这样我知道是服务暂时不可用，可以稍后重试。
20. 作为开发者，我想网关返回的错误信息只包含通用说明和 `x-request-id`，这样我不会看到上游的地址、凭据或内部报错原文。

### 流中异常

21. 作为开发者，我想在流被截断时收到一个 `stream_interrupted` 错误帧，SDK 抛出 `APIError`，这样我不会把半截回答当成完整回答。
22. 作为开发者，我想在上游流内报错时收到一个脱敏的 `upstream_error` 错误帧，这样我能区分上游故障与网络中断。
23. 作为开发者，我想在流中超过空闲时限既没有新的完整内容、也没有保活输出时收到 `upstream_timeout` 错误帧，这样我不会一直等下去。
24. 作为开发者，我想永远不会收到半个事件、没有数据的事件，或带 `event:`、`id:`、`retry:` 字段的事件，这样 SDK 不会抛出 `JSONDecodeError` 这类与业务无关的异常，也不会改变分片的解析方式。
25. 作为开发者，我想在上游发出坏事件时收到错误帧，而坏事件本身不转发给我，这样我的解析代码不会因为上游的问题出错。
26. 作为开发者，我想在上游发出 `[DONE]` 后流立即正常结束，即使上游迟迟不关闭连接，这样我不用等到超时。

### 取消与单次调用

27. 作为开发者，我想在关闭连接后，AITS 及时把取消传到上游，这样上游有机会停止生成。上游收到取消后是否停止生成和计费，在真实上游联调时确认。
28. 作为开发者，我想每个网关请求最多只向上游发起一次调用，这样一次失败不会在我不知情时变成多次计费的调用。
29. 作为开发者，我想 SDK 的默认重试仍然按 SDK 自己的规则工作，每次重试都得到自己的 `x-request-id`，这样我能分辨每一次尝试。
30. 作为开发者，我想上游返回重定向时 AITS 不去跟随，这样请求不会被悄悄发到别的地址。

### 记录与查询

31. 作为项目负责人，我想用一条本地命令按 `x-request-id` 查到请求结果、上游调用尝试的结果和用量，这样我能核对每次调用。
32. 作为项目负责人，我想查验命令能等待到请求出现终态再返回，并用不同的退出状态区分“已是终态”“没有记录”“仍在处理中”和“查询失败”，仍在处理中时也输出当前记录，这样验收脚本能可靠地判断。
33. 作为项目负责人，我想用量按上游报告的数值记录，缺失时记为缺失、不记为 `0`，这样我能区分“上游没报”和“确实用了 0 个”。
34. 作为项目负责人，我想上游发送多份用量分片时只记一份，取最后一份有效的，并记下收到的份数，这样用量不会重复计入，也能核对上游的行为。
35. 作为项目负责人，我想上游报告的用量值不合法时对应项记为缺失，而不是猜一个值，这样记录里的数都来自上游。
36. 作为项目负责人，我想被拦截的请求也留下记录，但没有上游调用尝试；拦截记录写入失败时至少留下错误日志，这样我能看到有哪些无效调用。
37. 作为项目负责人，我想数据库正常时，客户端读到响应结尾后在约定的时限内就能查到终态，这样我调用完马上就能核对。
38. 作为项目负责人，我想转发前写不进记录就不调用上游，这样不会出现上游已经计费、AITS 却没有记录的调用。
39. 作为项目负责人，我想流中途失败或取消时，已经收到的用量照样入库，这样失败的调用产生的用量也能核对。
40. 作为项目负责人，我想数据库和日志里都不保存请求和响应的正文，访问 Key 只保存摘要和展示用前缀，这样记录本身不会泄露对话内容和密钥。
41. 作为项目负责人，我想终态写库在预算内始终失败时，响应仍然正常结束，结束原因和用量数值留在错误日志里，下次启动时记录被清扫，这样数据库故障不会拖住客户端，也不会让记录永远停在处理中。

### 运行与重启

42. 作为项目负责人，我想用网关自带的命令签发和撤销本地测试访问 Key，明文只显示一次，这样不用为 M01 做 Key 管理接口。
43. 作为项目负责人，我想网关和数据库正常重启后，已签发的 Key 仍可用、已完成的请求仍能按原 `x-request-id` 查到，这样本地环境可以放心重启。
44. 作为项目负责人，我想网关被强行终止后再启动时，遗留的处理中记录被标为网关中断，这样记录不会永远停在处理中。
45. 作为项目负责人，我想正常停止网关时，在途请求有一段排空时间，超时取消的请求仍保留已收到的用量，这样日常重启不会丢用量。
46. 作为项目负责人，我想数据库中断期间请求快速返回 503，数据库恢复后不用重启网关就能继续服务，这样数据库维护不会把网关拖垮。
47. 作为项目负责人，我想迁移失败时网关不启动，这样不会在表结构不对时接收请求。
48. 作为项目负责人，我想 Nginx 自己产生的 408、413、502、503、504 也是 OpenAI 格式的 JSON，这样客户端不会因为 HTML 错误页解析失败。
49. 作为项目负责人，我想在 Nginx 与网关的超时配置满足约定的预算时，响应开始前的超时都由网关判定，客户端拿到带 `x-request-id` 的网关错误，这样每个超时都能按标识排查。

### 验收

50. 作为验收者，我想用可控的假上游重复模拟正常响应和各类故障，这样不依赖真实上游就能验证所有边界情况。
51. 作为验收者，我想验收环境与日常环境的容器、数据卷和配置完全隔离，启动前自动确认最终配置里没有真实上游，这样验收不会碰到真实凭据，也不会污染日常数据。
52. 作为验收者，我想每个场景在适用的层面上断言原始字节、SDK 表现、假上游观察和记录，这样不会只验证了一面。
53. 作为验收者，我想计时场景有统一的测量口径，并在验收报告里记录环境和镜像版本，这样结果能复现、能对比。
54. 作为项目负责人，我想在获准后用真实上游分别验证非流式和 SSE，并核对文本和用量，这样能确认假上游之外的真实行为。

## 实现决定

### 已确认的决定

- 2026-12-10 项目负责人在 [Antigravity 评审](../../../.scratch/reviews/antigravity-m01-design-review.md)后确认：
  - 数据访问层使用 GORM 加 pgx（[ADR-0003](../../adr/0003-gorm-data-access.md)）。
  - 访问 Key 用纯 SHA-256 摘要，随机部分不少于 256 位。
  - 错误体和错误帧的 `message` 附带 AITS 的 `x-request-id`。
  - 上游超时返回 504 时带 `x-should-retry: false`。
- 2026-12-11 项目负责人在 [GPT 第二轮评审](../../../.scratch/reviews/gpt-m01-design-review-r2.md)后确认：
  - 上游 429 的 `Retry-After` 合法值原样返回，不设数值上限，替代第一轮评审建议的 1 到 120 秒清洗。字段长度按 2026-12-13 的修订执行。
  - 上游响应不符合协议时，上游调用尝试记为 `invalid_response`。
  - Go 使用 1.27 版本线并锁定补丁版本，见 [AGENTS.md 技术约定](../../../AGENTS.md#技术约定)。
  - M01 网关只用 HTTP/1.1 连接上游。
  - 写完最后一帧后，先在写库预算内写入终态，再结束 HTTP 响应。
  - M01 响应中的 `model` 字段原样返回上游模型名。
  - 终态可查时限从客户端读到响应结尾或发起断开时起算，时限数值是待实测的初值。
  - 网关进程被强行终止时，未入库的用量丢失，M01 接受。
  - 测试切入点按[测试切入点](#测试切入点)一节执行。
- 2026-12-11 项目负责人在 [GPT 规格审阅](../../../.scratch/reviews/gpt-request-relay-spec-review.md)后确认以下修订方向：
  - 请求中除 `model` 外的字段保留 JSON 值，不承诺字节不变；重复的顶层键取最后一个值。
  - SSE 只向客户端转发 `data` 行和独立注释，`event` 字段只用于识别上游错误；错误帧由请求处理链统一写出，每个请求至多一个。
  - 删掉“Nginx 504 后记录一定是客户端取消”的说法，按最先确定的结束原因记录。
  - 写库故障的验收用触发器、专用序列和受控屏障，分别证明两张表的原子写入和“先写库、再结束响应”。
  - 验收环境以白名单环境变量运行 Compose，并在启动前预检最终配置。
  - 规格先标 `needs-review`，确认后再改 `ready-for-agent`；确认前的方案按节标【建议】。
- 2026-12-11 项目负责人审阅修订后的规格，确认其中全部【建议】条目，规格状态改为 `ready-for-agent`。包括规格审阅后新增的三项：上游调用尝试的结果值 `internal_error`、改写请求体放在写入处理中记录之前、TLS 握手单独设时限。
- 2026-12-13 项目负责人确认[重试相关的响应头](#重试相关的响应头)与 [C3](#c-上游-http-错误) 修订。合法秒数不设数值上限，字段值超过 128 字节时省略该头，保留 429、错误码和请求标识。

### 模块划分

**【已确认】** 以下模块按外部行为划分，内部如何分层见[后端代码结构与工程约定](../../architecture/backend.md#后端目录)。

- **入口（Nginx）。** `/v1/` 反向代理到网关，不缓冲、不重试、不拦截网关的错误，自身错误返回 JSON。见[运行环境](../../architecture/runtime.md#nginx-代理)。
- **请求处理链。** 按“路由、方法和媒体类型，鉴权，读请求体，解析校验，改写，写处理中记录，发送”的顺序处理，前一步失败就不再往下。它还负责计时、取消、网关停止，以及根据第一个结束原因写出错误响应或错误帧、写入终态。见[转发链路的处理顺序](../../architecture/relay.md#处理顺序)。
- **上游客户端。** 每个网关请求最多发起一次上游调用尝试。见[转发链路](../../architecture/relay.md#单次上游调用尝试的防护)。
- **流处理模块。** 输入上游的 SSE 字节流，输出可以转发的内容（规范化后的数据事件和独立注释）、结束原因和提取到的用量。它不写错误帧，不计时，不写库。规则见[转发链路的流式响应](../../architecture/relay.md#流式响应)。这是本功能除黑盒验收外唯一单独测试的模块。
- **非流式响应检查。** 见[转发链路的非流式响应](../../architecture/relay.md#非流式响应)。
- **用量提取。** 流式和非流式共用一套规则，见[持久化的用量提取规则](../../architecture/persistence.md#用量提取规则)。
- **记录写入。** 访问 Key、网关请求、上游调用尝试三张表，用量是上游调用尝试的字段。见[持久化](../../architecture/persistence.md)。
- **管理子命令。** 网关二进制提供 `serve`、`migrate up`、`healthcheck`、`key create`、`key revoke` 和 `request show`，M01 不新增对外的管理 HTTP 接口。见[运行环境](../../architecture/runtime.md#请求查验入口)和[持久化的查验输出](../../architecture/persistence.md#查验输出)。
- **配置。** 见[运行环境的配置与密钥](../../architecture/runtime.md#配置与密钥)和[转发链路的超时与期限](../../architecture/relay.md#超时与期限)。
- **假上游。** 验收专用，见[验收约定](#验收约定)。

### 接口范围

**【已确认】**

- 对外只开放文本 `POST /v1/chat/completions`，请求和响应遵循 OpenAI Chat Completions 协议。
- 网关只校验 `model`（非空字符串）、`stream`（缺省为 `false`，出现时为布尔值）和 `messages`（非空数组，元素内容不校验）。
- 请求中只有顶层的 `model` 被换成上游模型名，其余字段以相同的 JSON 值转发，包括网关不认识的扩展字段。网关会重新编码请求体，键的顺序和空白可能变化。
- 顶层 `model` 或 `stream` 重复出现时返回 400。其他重复的顶层键不拒绝，统一取最后一个值，`messages` 也按最后一个值校验，转发出去的就是这个值。
- 流式用量由客户端在请求中设置 `stream_options.include_usage=true`，网关只透传，M01 不自动注入。
- 应用自己设置的响应头只有 AITS 的 `x-request-id`、`Content-Type`、SSE 的 `Cache-Control: no-cache`，以及下文规定的 `Retry-After`、`x-should-retry`、`WWW-Authenticate` 和 `Allow`。上游的响应头一律不转发。协议头由 HTTP 层生成；给 Nginx 的控制头不到达客户端。

### 响应提交点

**【已确认】**

- **流式。** 上游返回 200 且媒体类型是 `text/event-stream` 时，网关立即向客户端提交 200 和 `x-request-id`。此后的错误只能以错误帧报告。
- **非流式。** 网关读完并检查上游响应体后才提交。读取中途失败或超时，仍可返回干净的错误响应。
- 具体条件见[转发链路](../../architecture/relay.md#流式响应)。

### 错误体与错误帧

- **【已确认】** 错误体沿用 OpenAI 的结构 `{"error": {"message", "type", "code", "param"}}`，`param` 默认为 `null`。
- **【已确认】** `message` 是通用说明加请求标识，例如 `"Upstream service error (request id: req_...)"`，不包含上游的原始错误信息、地址和凭据。
- **【已确认】** 流内错误帧是一行 `data: {"error": {...}}`，后接空行，不带 `event` 字段。每个请求至多一个错误帧，发完后 Flush，正常结束响应体，不再发 `[DONE]`，也不强行断开 TCP。客户端已断开或写出已经失败时不再发。SDK 读到它会抛出 `APIError`。

### 网关返回的错误

**【已确认】** `error.code` 同时写入网关请求的 `error_code`。“内部记录”一列是上游调用尝试的 `outcome`，没有上游调用尝试的写“无”。

| 情形 | HTTP 状态 | `error.type` | `error.code` | 内部记录 | 说明 |
| --- | --- | --- | --- | --- | --- |
| `/v1/` 下路径不存在 | 404 | `invalid_request_error` | `route_not_found` | 无 | |
| 方法不对 | 405 | `invalid_request_error` | `method_not_allowed` | 无 | 带 `Allow` |
| `Content-Type` 不是 `application/json` | 415 | `invalid_request_error` | `unsupported_media_type` | 无 | |
| 访问 Key 缺失、无效或已撤销 | 401 | `invalid_request_error` | `invalid_api_key` | 无 | 带 `WWW-Authenticate: Bearer`；沿用 OpenAI 协议的错误码名称 |
| 请求体超过 10 MiB | 413 | `invalid_request_error` | `request_too_large` | 无 | 经过 Nginx 时通常由 Nginx 先返回，见下表 |
| 读取请求体超时 | 408 | `invalid_request_error` | `request_timeout` | 无 | 经过 Nginx 时客户端的上传停顿由 Nginx 判定，见下表；网关的期限约束 Nginx 到网关这一跳，直连网关时直接约束客户端 |
| 请求体不是 JSON 对象，`model`、`stream`、`messages` 不合法，或顶层重复出现 `model`、`stream` | 400 | `invalid_request_error` | `invalid_request` | 无 | |
| 模型未开放 | 404 | `invalid_request_error` | `model_not_found` | 无 | |
| 数据库不可用，或转发前写记录失败 | 503 | `server_error` | `service_unavailable` | 无 | 不能误报为 401 |
| 上游 400、422 | 原状态码 | `invalid_request_error` | `upstream_invalid_request` | `http_error` | M01 只用通用说明 |
| 上游 429 | 429 | `rate_limit_error` | `upstream_rate_limited` | `http_error` | 按[重试头条件](#重试相关的响应头)返回 `Retry-After` |
| 上游 408 | 504 | `server_error` | `upstream_timeout` | `http_error`，`status_code` 为 408 | 带 `x-should-retry: false`【已确认】 |
| 网关的上游期限到期：建连或 TLS 握手超时、等待响应头超时、非流式整体超时 | 504 | `server_error` | `upstream_timeout` | `timeout` | 带 `x-should-retry: false`【已确认】 |
| 上游 3xx、401、403、404、其他未列出的 4xx 和 5xx | 502 | `server_error` | `upstream_error` | `http_error` | 上游 401 不原样返回，否则客户端会误以为自己的 Key 有问题 |
| 连接上游失败、连接被重置、非流式响应体读取中断 | 502 | `server_error` | `upstream_error` | `connection_error` | |
| 上游响应不符合协议：200 以外的 2xx、媒体类型不对、结构不对、超过大小上限 | 502 | `server_error` | `upstream_error` | `invalid_response` | |
| 提交前的网关内部错误 | 500 | `server_error` | `internal_error` | 已写处理中记录时为 `internal_error`，否则无 | 见下文结束原因与终态 |

流开始后出错时发送错误帧，HTTP 状态已是 200：

| 情形 | `error.type` | `error.code` | 内部记录 |
| --- | --- | --- | --- |
| 流中空闲超时（包括首段之前），或超过流最长时长 | `server_error` | `upstream_timeout` | `timeout` |
| 流被截断，包括没有 `[DONE]` 就结束、留有半个事件 | `server_error` | `stream_interrupted` | `stream_interrupted` |
| 上游在流内发出错误：`event: error` 的事件（不论有没有数据、数据是什么），或数据是带真值 `error` 的 JSON 对象 | `server_error` | `upstream_error` | `stream_interrupted` |
| 上游事件的任一行（含注释行）不是合法 UTF-8，数据不是合法 JSON 或不是对象，或行、事件超过大小上限 | `server_error` | `upstream_error` | `invalid_response` |
| 提交后的网关内部错误 | `server_error` | `internal_error` | `internal_error` |

### 结束原因与终态

**【已确认】** 一个网关请求可能同时遇到几种结束原因，网关只认第一个被检测到的（见[转发链路](../../architecture/relay.md#超时与期限)）。上表覆盖了网关向客户端返回错误的情形；客户端收不到错误或收不到完整响应的情形如下。“上游已正常结束”指流式收到 `[DONE]`、非流式读完响应体并通过检查。

| 结束原因 | 客户端看到 | 网关请求 | 上游调用尝试 |
| --- | --- | --- | --- |
| 正常完成，网关完整写出了响应 | 完整响应 | `succeeded` | `completed` |
| 网关内部错误，上游请求还没发出 | 500 `internal_error` | `failed`，`internal_error` | `internal_error` |
| 网关内部错误，上游仍在进行（网关取消上游） | 提交前为 500，提交后为错误帧，都是 `internal_error` | `failed`，`internal_error` | `internal_error` |
| 客户端断开，上游仍在进行（网关取消上游） | 无 | `cancelled`，`client_cancelled` | `cancelled` |
| 写给客户端超时，上游仍在进行（网关取消上游） | 无 | `cancelled`，`client_write_timeout` | `cancelled` |
| 上游已正常结束，之后客户端断开或写给客户端失败 | 响应不完整 | `cancelled`，`client_cancelled` 或 `client_write_timeout` | `completed`，用量照常记录 |
| 网关停止，排空时限内没有结束 | 连接被关闭 | `failed`，`gateway_interrupted` | `gateway_interrupted`，已收到的用量照常记录 |
| 进程被强行终止，或终态写库在预算内始终没有确定提交 | 后者照常收到响应 | 下次启动清扫后为 `failed`，`gateway_interrupted` | `gateway_interrupted`，`missing` |

`http_status` 记录网关提交给客户端的状态码；提交前客户端就断开时为空。Nginx 返回 504 时的记录见下一节。

### Nginx 返回的错误

**【已确认】** 这些错误由 Nginx 自己产生，都不带 `x-request-id`。Nginx 不拦截网关返回的错误，网关的 502、503、504 原样到达客户端。

| 情形 | HTTP 状态 | `error.type` | `error.code` | 网关记录 | 说明 |
| --- | --- | --- | --- | --- | --- |
| 上传请求体停顿超过 `client_body_timeout` | 408 | `invalid_request_error` | `request_timeout` | 无 | Nginx 缓冲完请求体才转给网关 |
| 请求体超过 `client_max_body_size` | 413 | `invalid_request_error` | `request_too_large` | 无 | |
| 连不上网关 | 502 | `server_error` | `gateway_unavailable` | 无 | |
| Nginx 自身限制导致的不可用 | 503 | `server_error` | `gateway_unavailable` | 无 | M01 不配置限流，正常不会出现 |
| 读网关超时，且响应尚未开始 | 504 | `server_error` | `gateway_timeout` | 可能没有，也可能有 | 带 `x-should-retry: false`。网关已建的记录按网关最先确定的结束原因写终态，通常是看到连接断开后的 `cancelled`、`client_cancelled` |

Nginx 的读超时按[转发链路的预算公式](../../architecture/relay.md#超时与期限)取值时，响应开始前的超时都由网关先判定，客户端拿到的是带 `x-request-id` 的网关错误。流开始后 Nginx 超时只能断开连接。

### 重试相关的响应头

- **【已确认】** AITS 判定的上游超时返回 504 时带 `x-should-retry: false`，避免 SDK 重发代价高的慢请求。
- **【已确认】** Nginx 自己的 504 同样带 `x-should-retry: false`。其他状态不设置 `x-should-retry`，交给 SDK 的默认规则。上游的 `x-should-retry` 和非标准的 `retry-after-ms` 都不转发。
- **【已确认】** 上游 429 只有一个 `Retry-After`，去除两端 HTTP 可选空白后长度不超过 128 字节，且为非负十进制整数秒或合法 HTTP 日期时，按该值原样返回。秒数不设数值上限，不截断、不换算。超过 128 字节、非法或多值时省略该头，仍返回 429、`upstream_rate_limited` 和 AITS 的 `x-request-id`。包括 0 和超过 120 秒的合法秒数均适用（依据：RFC 9110 `Retry-After`）。超过 120 秒时 SDK 会直接放弃重试，截断反而会让 SDK 提前重试。

### 记录与查验

**【已确认】**

- 每个到达网关的模型接口请求写一行网关请求，`x-request-id` 为 `req_` 加 UUIDv7，由网关生成，不采用客户端传入的值。
- 转发前被拦截的请求记为 `rejected`，没有上游调用尝试。拦截记录写库失败时，仍返回原来的 4xx 并记错误日志。
- 开始转发前，网关请求和上游调用尝试在同一事务中写为处理中；写入失败就返回 503，不调用上游。
- 结束时在写库预算内写入终态，写库成功后才结束 HTTP 响应。写库在预算内始终没有确定提交时，响应照常结束，记 ERROR 日志；记录如果仍是处理中，由下次启动时清扫为 `gateway_interrupted`。写入结果的三种情况见[持久化的写入时机](../../architecture/persistence.md#写入时机)。
- 查验命令在记录仍是处理中时也输出两张表的当前快照。
- 不保存请求和响应正文，访问 Key 只保存摘要和展示用前缀。

## 测试决定

### 测试切入点

【已确认】2026-12-11 项目负责人确认以下三点，规格审阅后补充的实现细节也已在同日确认：

1. **主切入点：从 Nginx 入口做黑盒验收。** 场景矩阵 A 到 G 组都在这里验证，验收环境运行真实的 Nginx、网关、PostgreSQL 和假上游。例外有两类：B9、B14 绕过 Nginx 直连网关，验收环境为此在 `127.0.0.1` 上额外暴露网关端口，常规环境不暴露；D3a、D3b、D15 用单独的验收配置运行。它们仍然是黑盒测试。
2. **第二个切入点：流处理模块。** 直接用构造的字节流测试，覆盖黑盒验收难以穷举的组合：LF、CRLF、CR 三种行尾，同一事件被拆在多次读取之间，单个字节到达，UTF-8 的各种非法序列，行和事件的大小上限正好等于和超过一字节，多行 `data:` 的拼接和拆回，事件内外的注释，`event`、`id`、`retry` 和未知字段，事件处理顺序的每个分支，各类用量取值。黑盒验收只保留每类问题的代表性用例。
3. **写库故障注入：验收库里的测试专用触发器。** 网关代码里不加测试钩子。要求如下：
   - 验收脚本在迁移完成后安装触发器、一张开关表和一个专用序列。它们不进迁移文件，常规环境中不存在。脚本给网关使用的数据库角色授予读取开关表和使用序列的权限。
   - 开关表写明要拦截的操作（例如只拦截 `rejected` 记录的插入，或只拦截终态更新）和失败次数，在场景开始前单独提交。触发器报错时整个写入事务回滚，开关表的改动不会随之回滚。
   - 失败次数用序列计数。`nextval` 取出的值不会随事务回滚收回，所以“第一次失败、之后成功”能稳定构造。序列只用来计数，不用来判断记录何时可见。
   - **受控屏障。** 触发器还可以在终态更新时等待一个由验收脚本持有的 PostgreSQL 咨询锁，用来证明写库发生在 HTTP 响应结束之前。脚本持锁的时长短于 `final_write_budget`。
   - 每个场景结束后清空开关表、释放咨询锁；脚本异常退出时也要复位。G8 要在重启网关前关闭开关。
   - 触发器造成的是“确定回滚”。“提交结果不明”无法用触发器稳定构造，只在流处理以外的单项测试或代码评审中检查，不进黑盒验收。

### 什么是好的测试

**【已确认】**

- 只断言外部行为：客户端读到的字节和异常、假上游观察到的调用、查验命令输出的记录、结构化日志的字段。不断言内部函数的调用顺序、日志的具体措辞或数据库语句的写法。
- 流处理模块的测试只通过它的输入字节流和输出（可转发的内容、结束原因、用量）断言，不依赖它内部如何缓冲和解析。
- **只在适用的层面断言。** 规格要求的是客户端可见的状态、异常、脱敏、收尾和记录，不要求同一个请求同时经过 SDK 和普通 HTTP 客户端。原始字节用普通 HTTP 客户端发的请求断言，SDK 行为用 SDK 另发的请求断言，两者是不同的网关请求。数据库、迁移和 Nginx 自产错误这类场景，可以跳过不适用的客户端或查询方式，但要在用例里写明跳过的层面和原因。
- 失败要能定位：每个场景用独立的 `run_id`，断言失败时输出 `x-request-id`、假上游的观察记录和查验命令的输出。
- 区分 `NULL` 与 `0` 的读写要有测试覆盖，见 [AGENTS.md 技术约定](../../../AGENTS.md#技术约定)。A5 到 A13 是黑盒层面的覆盖。

### 先例

仓库里还没有业务代码和测试，本功能的验收框架就是先例。

### 验收约定

**【已确认】**

- **验收环境隔离。** 验收环境的组成见[运行环境](../../architecture/runtime.md#验收环境)：独立的 Compose 项目名和数据卷，以白名单环境变量运行，只读入库的合成环境文件，不连接真实上游。所有 Compose 操作都通过同一个包装入口执行，启动前预检最终配置。
- **关闭 SDK 重试。** 故障场景一律设 `max_retries=0`，否则一次失败会变成三个网关请求和三次上游调用尝试，“单次上游调用尝试”就无法判断。默认重试的行为由 F 组单独验证。
- **场景指令。** 测试脚本把场景指令写在最后一条用户消息里，例如 `{"scenario": "disconnect_mid_stream", "run_id": "..."}`。网关只改写 `model`，其余字段以相同的值转发，所以指令能到达假上游。假上游据此选择行为，并按 `run_id` 记录收到的调用次数、请求参数、请求头是否存在（不记录头的值）、连接标识、请求被取消的时间，以及场景中的同步信号（例如“已收到请求并进入静默”“已发送用量并挂起”），供脚本通过控制端口查询和等待。假上游只接收测试脚本构造的合成消息。
- **没有 `run_id` 的请求。** 请求体不是合法 JSON、没有请求体或在上传中断开的请求带不上 `run_id`。这类场景串行运行，用假上游的全局 HTTP 请求计数在场景前后的差值断言调用次数，不能只按 `run_id` 查询，否则查不到也会误判为通过。
- **流式用量参数。** 验收脚本显式设置 `stream_options.include_usage=true`。
- **超时配置。** 验收配置把各项超时缩短到秒级，写在验收覆盖文件里，并且必须满足：
  - A3 的首段停顿短于 `stream_idle_timeout`；
  - A4 的保活间隔同时短于 `stream_idle_timeout` 和 Nginx 的 `proxy_read_timeout`，保活总时长长于 `proxy_read_timeout`、短于 `stream_max_duration` 减去收尾余量；
  - TLS 握手时限短于 `stream_header_timeout` 和 `non_stream_timeout`；
  - Nginx 的 `proxy_read_timeout` 按[预算公式](../../architecture/relay.md#超时与期限)取值，D15 的单独配置除外。

  验收配置中的数值不等于正式阈值。所有实施任务共用同一份可运行的验收配置和假上游。
- **验收报告。** 记录 Compose 版本、各镜像的实际摘要和架构、`docker compose exec` 的基线耗时，以及每个计时场景的实测值。

### 时限的测量方法

**【已确认】** 三个时限的初值分别为：首段送达 500 毫秒，取消传播到上游 1 秒，终态可查 2 秒。【待拍板】这些值基于本机环境，实测后确定。

- **预热。** 每组场景先发一次不计时的请求，排除连接建立和冷启动的抖动。
- **只用宿主机的单调时钟。** 宿主机和容器的时钟可能有偏差，计时都在验收脚本一侧完成，不拿两边的时间戳相减。
- **首段送达。** 假上游收到请求后立即发首个内容事件，然后停顿 3 秒。从 SDK 发出请求前开始计时，到收到首个内容分片为止。另外记录收到响应头的耗时。
- **取消传播。** 从客户端执行关闭开始计时，脚本每 50 毫秒查询一次假上游，直到假上游报告这个 `run_id` 的请求已被取消。【待验证】客户端断开能否经 Docker Desktop 端口转发和 Nginx 及时传到上游。
- **终态可查。** 【已确认】从客户端读到响应结尾或执行关闭开始计时，到查验命令返回终态为止，`docker compose exec` 的启动耗时计入。分两种客户端验证：
  - **普通 HTTP 客户端检查顺序。** 在一条没有提前关闭的 HTTP/1.1 连接上读到分块传输的结束块后立即查询，第一次查询就应是终态。严格的先后顺序由 G7 的受控屏障证明，这里只做常规检查。
  - **SDK 计时。** SDK 读到 `[DONE]` 或错误帧就结束迭代，不等结束块，不能当作 HTTP 响应结束。从迭代结束或客户端关闭开始计时，按上面的口径轮询。
- 每个计时场景连续执行 5 次，每次都要满足时限。

### 场景矩阵

**【已确认】** “记录”一列依次为请求结果、上游调用尝试的结果、用量状态，术语见[术语表](../../../GLOSSARY.md)。除特别说明外，假上游都只应观察到 1 次调用；用量为 `upstream_reported` 的场景，假上游都确实发送了有效用量，查验时逐项核对三项 Token 数。

#### A 正常与用量

| # | 场景 | 假上游行为 | 客户端应看到 | 记录 |
| --- | --- | --- | --- | --- |
| A1 | 非流式正常 | 返回 200 和 `usage`，用量带合成的明细（白名单内的整数项、白名单外的项和非整数项各若干） | 200，内容一致，带 `x-request-id`；对外模型名与上游模型名取明显不同的值，假上游收到的是上游模型名，响应中的 `model` 是上游模型名；扩展字段的值未变 | `succeeded` / `completed` / `upstream_reported`；`usage_detail` 只含白名单内的整数项 |
| A2 | 流式正常 | 若干分片、带明细的用量分片、`[DONE]` | 分片顺序与内容一致，以 `[DONE]` 结束；假上游收到的 `stream_options.include_usage=true` 未被改动 | 同 A1 |
| A3 | 首段及时送达 | 立即发首段，停顿 3 秒后继续，最后发用量 | 首段在时限内到达 | `succeeded` / `completed` / `upstream_reported` |
| A4 | 保活注释 | 首段后只发 `: keep-alive` 注释，间隔和总时长按验收约定的关系取值，然后发用量正常结束 | 原始字节中能看到注释，SDK 没有产出额外内容，没有触发超时 | `succeeded` / `completed` / `upstream_reported` |
| A5 | 流式缺失用量 | 正常结束，没有用量分片 | 正常 | `succeeded` / `completed` / `missing`，三项 Token 为 `NULL` |
| A6 | 用量全为 `null` | 每个分片都带 `"usage": null` | 正常 | 同 A5，`usage_chunk_count=0` |
| A7 | 非流式缺失用量 | 200，没有 `usage` | 正常 | 同 A5 |
| A8 | 真实的 0 | 用量中 `completion_tokens=0` | 正常 | `upstream_reported`，该字段为 `0` 而非 `NULL` |
| A9 | 用量缺项 | 用量只有 `prompt_tokens` | 正常 | `upstream_reported`，另两项为 `NULL`，不推算 |
| A10 | 重复用量分片 | 分两种：两份完全相同；两份累计递增 | 正常，分片原样转发 | 取最后一份，逐项断言三项 Token 等于最后一份的值，`usage_chunk_count=2` |
| A11 | 坏的用量值 | 每种坏值单独一个用例：某一项分别为负数、字符串、浮点数、超出 BIGINT，另两项有效；再加一个三项全坏的用例 | 正常 | 坏项为 `NULL`，有效项按原整数值记录，不经过浮点数转换；三项全坏时为 `missing` |
| A12 | 最后一份字段更少 | 先发三项齐全的用量，再发只有 `total_tokens` 的用量 | 正常 | 取最后一份：只有 `total_tokens` 有值，`usage_chunk_count=2` |
| A13 | 有效后跟无效 | 先发有效用量，再发 `{}` 和全无效的用量 | 正常 | 保留先前的有效值，`usage_chunk_count=1` |

#### B 转发前拦截与数据库

除特别说明外，假上游都应观察到 0 次调用，用全局请求计数的差值断言。

| # | 场景 | 操作 | 客户端应看到 | 记录 |
| --- | --- | --- | --- | --- |
| B1 | 没带 Key | 不发 `Authorization` | 401 `invalid_api_key`，带 `WWW-Authenticate` 和 `x-request-id` | `rejected`，无上游调用尝试 |
| B2 | Key 无效 | 使用不存在的 Key | 401 `invalid_api_key` | 同 B1 |
| B3 | Key 已撤销 | 用 `aits key revoke` 撤销后继续使用 | 401 `invalid_api_key` | 同 B1 |
| B4 | 请求体不是合法 JSON | 直接发送非法字节 | 400 `invalid_request` | 同 B1 |
| B5 | 字段不合法 | 分别缺 `model`、`stream` 为字符串、`messages` 为空、顶层重复 `model`、顶层重复 `stream`；另有两个重复 `messages` 的用例：先合法后不合法，先不合法后合法 | 前面各项和“先合法后不合法”返回 400 `invalid_request`；“先不合法后合法”正常转发，假上游观察到 1 次调用，收到的是合法的那个值 | 400 的为 `rejected`，无上游调用尝试；正常转发的为 `succeeded` |
| B6 | 模型未开放 | 请求未配置的对外模型 | 404 `model_not_found` | 同 B1 |
| B7 | 路径、方法和媒体类型 | 请求 `/v1/不存在`、`GET /v1/chat/completions`、`Content-Type: text/plain` | 依次为 404 `route_not_found`、405 `method_not_allowed`、415 `unsupported_media_type` | 同 B1，`endpoint` 为实际请求的路径 |
| B8 | 请求体过大，经 Nginx | 发送超过 10 MiB 的请求体 | Nginx 返回 413 JSON 错误体，没有 `x-request-id` | 无记录 |
| B9 | 请求体过大，网关边界 | 用普通 HTTP 客户端绕过 Nginx 直连网关，使用合法 Key 和已开放的模型，分别发送正好 10 MiB 和多 1 字节的请求体。请求体是完整、合法的 UTF-8 JSON，靠填充一个扩展字段凑够长度 | 发送前核对两个请求体的字节数；前者 200，后者 413 `request_too_large`；两者都带 `x-request-id` | 前者 `succeeded`，假上游观察到 1 次调用；后者 `rejected`，0 次调用 |
| B10 | 鉴权时数据库不可用 | 停止数据库容器后发请求 | 有限时间内返回 503 `service_unavailable`，不是 401；网关进程仍能响应 | 无记录，有错误日志 |
| B11 | 转发前写记录失败 | 用触发器拦截处理中记录的写入，让同一事务中已执行的写入一起回滚 | 503 `service_unavailable`，带 `x-request-id` | 按这个 `x-request-id` 查不到网关请求，也没有上游调用尝试 |
| B12 | 拦截记录写失败 | 用触发器只拦截 `rejected` 记录的插入，再用无效 Key 请求 | 仍是 401 `invalid_api_key`，带 `x-request-id` | 按这个 `x-request-id` 查不到记录，有错误日志 |
| B13 | 上传停顿，经 Nginx | 声明的 `Content-Length` 大于已发送的字节数，发出一部分请求体后停顿，超过 `client_body_timeout` | Nginx 返回 408 JSON 错误体 `request_timeout`，没有 `x-request-id` | 无记录 |
| B14 | 上传停顿，直连网关 | 绕过 Nginx 直连网关，使用合法 Key，发出一部分请求体后停顿，超过 `request_body_read_timeout` | 408 `request_timeout`，带 `x-request-id` | `rejected`，无上游调用尝试 |

#### C 上游 HTTP 错误

除特别说明外，流式和非流式各跑一次。

| # | 场景 | 假上游行为 | 客户端应看到 | 记录 |
| --- | --- | --- | --- | --- |
| C1 | 上游参数错误 | 分别返回 400 和 422 | 原状态码，`upstream_invalid_request`，通用说明 | `failed` / `http_error` / `missing` |
| C2 | 上游鉴权失败 | 返回 401 | 502 `upstream_error`，不暴露上游凭据问题 | `failed` / `http_error` / `missing` |
| C3 | 上游限流 | 返回 429，`Retry-After` 分别为 0、120、121、600、3601、一个固定的未来 HTTP 日期、一个固定的过去 HTTP 日期（都用 RFC 9110 的首选格式）、非法值、两个独立的 `Retry-After` 头，以及 128、129、4096、16384 位纯数字 | 流式与非流式均返回 429 `upstream_rate_limited` 和 AITS 的 `x-request-id`。符合[重试头条件](#重试相关的响应头)的值（含 128 位）原样返回，129、4096、16384 位及非法值、多值均省略 | `failed` / `http_error` / `missing` |
| C4 | 其他上游错误 | 分别返回 404、未列出的 4xx（如 418）和 500 | 502 `upstream_error` | `failed` / `http_error` / `missing` |
| C5 | 上游 408 | 返回 408 | 504 `upstream_timeout`，带 `x-should-retry: false` | `failed` / `http_error` / `missing`，`status_code=408` |
| C6 | 错误响应体很慢 | 返回 500 的响应头后极慢地发送响应体 | 502 `upstream_error`，不会因为响应体慢而变成 504；从假上游发出响应头起，到客户端收到错误为止，不超过 `error_body_read_timeout` 加余量 | `failed` / `http_error` / `missing` |
| C7 | 流式返回的不是 SSE | 仅流式：分别返回 200 加 `application/json`、201 加 `text/event-stream`、204 | 502 `upstream_error` | `failed` / `invalid_response` / `missing` |
| C8 | 非流式响应体不对 | 仅非流式，都带 `application/json`：分别返回空体、数组、带 `error` 的对象、没有 `choices` 的对象、超过大小上限的响应体，以及 gzip 压缩后不超限、解压后超限的响应体 | 502 `upstream_error` | `failed` / `invalid_response` / `missing` |
| C9 | 非流式响应体中途断开 | 仅非流式，两个用例：声明完整的 `Content-Length` 后只发一半就关闭连接；分块传输发一半后关闭，没有结束块 | 502 `upstream_error` | `failed` / `connection_error` / `missing` |

#### D 超时与流中异常

| # | 场景 | 假上游行为 | 客户端应看到 | 记录 |
| --- | --- | --- | --- | --- |
| D1 | 流式等待响应头超时 | 不返回响应头 | 504 `upstream_timeout`，带 `x-should-retry: false` 和 `x-request-id`；假上游观察到请求被取消 | `failed` / `timeout` / `missing` |
| D2 | 非流式整体超时 | 返回响应头后慢速发送响应体，超过 `non_stream_timeout` | 504 `upstream_timeout`，带 `x-should-retry: false` | `failed` / `timeout` / `missing` |
| D3a | TLS 握手超时 | 用单独的验收配置运行：上游地址指向假上游的一个 `https` 端口，假上游接受 TCP 连接后在 TLS 握手中停住不回应 | 504 `upstream_timeout`，带 `x-should-retry: false`；耗时接近 TLS 握手时限，明显短于等待响应头的时限；假上游报告已接受 TCP 连接、收到 0 次 HTTP 请求 | `failed` / `timeout` / `missing` |
| D3b | 连接被拒绝 | 用单独的验收配置运行：上游地址指向假上游容器上一个固定的、确认没有监听的端口 | 502 `upstream_error`，不等到任何期限到期；假上游收到 0 次 HTTP 请求 | `failed` / `connection_error` / `missing` |
| D4 | 首段后空闲超时 | 发出首段后不再发送 | 首段、错误帧 `upstream_timeout`，无 `[DONE]`，SDK 抛 `APIError` | `failed` / `timeout` / `missing` |
| D5 | 超过流最长时长 | 按短于空闲时限的间隔持续发送完整分片，总时长超过 `stream_max_duration` | 部分分片、错误帧 `upstream_timeout`，空闲超时没有触发 | `failed` / `timeout` / `missing` |
| D6 | 断流 | 发出部分分片后关闭连接 | 部分分片、错误帧 `stream_interrupted` | `failed` / `stream_interrupted` / `missing` |
| D7 | 断在半个事件 | 发出半个事件后关闭连接 | 之前的完整分片、错误帧 `stream_interrupted`，原始字节中没有半个事件；SDK 抛 `APIError` 而不是 `JSONDecodeError` | `failed` / `stream_interrupted` / `missing` |
| D8 | 缺少 `[DONE]`，正常关闭 | 发完所有分片和用量后正常关闭连接 | 全部分片、错误帧 `stream_interrupted`，SDK 抛 `APIError` | `failed` / `stream_interrupted` / `upstream_reported` |
| D9 | 上游流内错误 | 发出部分分片后，分别发出：带真值 `error` 的 JSON 事件；`event: error` 加不带 `error` 字段的 JSON；`event: error` 加非 JSON 数据；只有 `event: error`、没有数据的事件 | 错误帧 `upstream_error`，原始字节中没有上游原文；SDK 抛 `APIError` | `failed` / `stream_interrupted` / `missing` |
| D10 | 坏事件 | 分别发出：数据不是 JSON 的事件；数据是 JSON 但不是对象；数据行含非法 UTF-8；注释行含非法 UTF-8；超过上限的行和事件 | 错误帧 `upstream_error`，坏事件和坏注释本身没有转发 | `failed` / `invalid_response` / `missing` |
| D11 | `[DONE]` 后不关连接 | 发出用量分片和 `[DONE]` 后保持连接不发数据 | 普通 HTTP 客户端在超时之前读到分块传输的结束块；假上游观察到网关在它发完之前关闭了连接 | `succeeded` / `completed` / `upstream_reported` |
| D12 | 用量后传输中断 | 发出用量分片后重置连接，没有 `[DONE]` | 错误帧 `stream_interrupted` | `failed` / `stream_interrupted` / `upstream_reported` |
| D13 | 需要丢弃的 SSE 内容 | 正常流中夹带：带 `id:` 或 `retry:` 字段的事件、只有 `event:` 没有 `data:` 的非错误事件、带非错误事件名（例如 `thread.run.created`）和正常分片数据的事件、事件内部的注释行 | 原始字节中没有 `event:`、`id:`、`retry:` 行和无数据事件，带事件名的分片只剩数据部分；SDK 正常迭代到结束，产出的都是正常分片，没有抛 `JSONDecodeError` | `succeeded` / `completed` / `upstream_reported` |
| D14 | 字节持续到达但凑不成事件 | 发出首段后，每隔一小段时间发一个字节并立即发出，始终不发空行；空闲时限到期前累计的字节数远小于单行和单事件上限 | 超过 `stream_idle_timeout` 后收到错误帧 `upstream_timeout`，半个事件没有转发 | `failed` / `timeout` / `missing` |
| D15 | Nginx 先超时 | 用单独的 Nginx 配置运行，`proxy_read_timeout` 短于网关的 `stream_header_timeout`；假上游收到请求后发出同步信号并保持静默，不返回响应头 | Nginx 的 504 `gateway_timeout`，没有 `x-request-id`；假上游观察到请求被取消。客户端拿不到请求标识，用场景前后新增的网关请求记录确定是哪一条（场景单独串行运行，新增的应恰好一条），并等待它进入终态 | `cancelled` / `cancelled` / `missing`，`error_code=client_cancelled` |
| D16 | 首段前空闲超时 | 返回 200 和 SSE 响应头后完全静默 | 收到响应头后，超过 `stream_idle_timeout` 收到错误帧 `upstream_timeout`，没有任何分片 | `failed` / `timeout` / `missing`，`http_status=200` |

#### E 客户端取消

客户端取消的时点要早于网关的任何超时。

| # | 场景 | 假上游行为 | 应观察到 | 记录 |
| --- | --- | --- | --- | --- |
| E1 | 流中取消 | 慢速持续发送，客户端读到几个分片后关闭 | 假上游在时限内观察到请求被取消 | `cancelled` / `cancelled` / `missing`，`http_status=200`，`error_code=client_cancelled` |
| E2 | 等待响应头时取消 | 不返回响应头；客户端等到假上游发出“已收到请求并进入静默”的信号后，再等 1 秒关闭（1 秒短于等待响应头和非流式整体的时限）。流式和非流式各一次。SDK 拿不到流对象时，用可取消的异步客户端或普通 HTTP 客户端断开 | 同 E1 | `cancelled` / `cancelled` / `missing`，`http_status` 为空 |
| E3 | 首段后静默时取消 | 发出首段后完全静默，客户端在空闲超时之前关闭 | 同 E1 | 同 E1 |
| E4 | 收到用量后取消 | 发出用量分片后慢速继续发送，不发 `[DONE]`；客户端确认收到用量分片后关闭 | 同 E1；客户端没有收到 `[DONE]` | `cancelled` / `cancelled` / `upstream_reported`，`http_status=200`，`error_code=client_cancelled`，Token 数等于收到的用量 |

#### F 单次调用防护

| # | 场景 | 假上游行为 | 应观察到 | 记录 |
| --- | --- | --- | --- | --- |
| F1 | SDK 默认重试 | 返回 500，SDK 使用默认 `max_retries=2` | 假上游收到 3 次调用；通过 SDK 的底层响应钩子或等价的测试夹具拿到每次 502 的 `x-request-id` | 3 个网关请求，各有 1 次上游调用尝试，都是 `failed` / `http_error` / `missing` |
| F2 | 504 不被重试 | 不返回响应头，SDK 使用默认重试 | SDK 最终抛出状态为 504 的错误；SDK 返回后再观察一段时间，假上游仍只收到 1 次调用 | `failed` / `timeout` / `missing` |
| F3 | 长延迟限流不被重试 | 返回 429 和 `Retry-After: 600`，SDK 使用默认重试 | SDK 立即抛出状态为 429 的错误，响应头中的 `Retry-After` 为 600；SDK 返回后再观察一段时间，假上游仍只收到 1 次调用 | `failed` / `http_error` / `missing` |
| F4 | 上游重定向 | 分别返回 301、302、303、307、308，`Location` 指向假上游上一个单独计数的地址 | 502 `upstream_error`；重定向目标收到 0 次调用 | `failed` / `http_error` / `missing` |
| F5 | 复用连接被重置 | 每个变体都先完成一次正常请求，让网关与假上游建立长连接；下一次请求到达后，假上游在同一连接上读完整个请求再重置连接。变体分别为：不带幂等头、通过 `extra_headers` 带 `Idempotency-Key`、带 `X-Idempotency-Key` | 502 `upstream_error`；假上游记录的连接标识与预热请求相同，这次请求只收到 1 次，且请求头中没有两种幂等头 | `failed` / `connection_error` / `missing` |

M01 只用 HTTP/1.1 连接上游，HTTP/2 的自动重发不在验收范围内；以后开放 HTTP/2 时，再补可控的 TLS 加 HTTP/2 场景。

#### G 重启与中断

所有操作都通过验收的包装入口执行。

| # | 场景 | 操作 | 应观察到 |
| --- | --- | --- | --- |
| G1 | 正常重启 | 签发 Key，跑 A1 和 A2，然后执行 `docker compose restart` | 各服务恢复健康，`migrate` 重新执行且最终退出码为 0；原 `x-request-id` 查到的终态和用量与重启前完全一致；用原 Key 实际再调用一次，成功 |
| G2 | 停止后启动 | 同 G1，改为 `docker compose down` 后再 `docker compose up -d` | 同 G1 |
| G3 | 网关被强杀 | 流进行中先查到网关请求和上游调用尝试都是处理中，再强制杀掉网关容器，然后启动 | 网关就绪后，原 `x-request-id` 的网关请求为 `failed` / `gateway_interrupted`，上游调用尝试为 `gateway_interrupted` / `missing` |
| G4 | 正常停止时排空超时 | 假上游发出“已发送有效用量并挂起、未发 `[DONE]`”的信号后，执行 `docker compose stop gateway`，排空时限短于流的剩余时长 | 记录为 `failed` / `gateway_interrupted` / `upstream_reported`，Token 数等于已发送的用量 |
| G5 | 数据库中断 | 网关运行中用 `docker stop` 停住数据库容器，在中断窗口内发请求，再用 `docker start` 恢复（不用 Compose 操作数据库，原因见[运行环境](../../architecture/runtime.md#数据卷与重启验收)） | 中断期间的请求返回 503 `service_unavailable`；恢复后正常调用成功；网关容器的启动时间不变，没有被重启 |
| G6 | 迁移失败 | 用干净的数据卷和一个故意失败、尚未应用过的迁移启动验收环境 | `migrate` 非零退出，`gateway` 不启动或不就绪 |
| G7 | 终态先于响应结束 | 用触发器让一次流式请求的第一次终态写库失败，并让后续的终态写库等待验收脚本持有的咨询锁。在一条 HTTP/1.1 连接上用普通 HTTP 客户端读取 | 客户端已收到 `[DONE]`、尚未收到分块传输的结束块时，查验结果仍是处理中；脚本释放锁后，客户端随即收到结束块，紧接着的第一次查询就是 `succeeded` / `completed` / `upstream_reported` |
| G8 | 终态写库持续失败 | 用触发器让一次流式请求的终态写库每次都失败 | 响应照常结束：从最后一帧到结束块的耗时不超过 `final_write_budget` 加余量；查验命令以“仍在处理中”返回，快照中两张表分别为 `in_progress` 和 `in_progress` / `pending`；ERROR 日志带 `x-request-id`、结束原因和用量数值，没有正文。关闭触发器、重启网关后，原 `x-request-id` 为 `failed` / `gateway_interrupted`，用量 `missing` |

#### H 真实上游联调

**【已确认】** 获准私有联调后进行，在单独授权的环境中执行，不进入自动验收。按[路线图 M01](../../roadmap.md#m01--单上游请求转发)的顺序：优先用公司网关分别验证正常的非流式和 SSE；如果公司网关的正常 SSE 能转发但没有最终有效用量，记录这个结果，再用 DeepSeek 官方 API 完成真实的流式计量验收。

- 每次联调记录：非流式和 SSE 的文本是否完整、响应中的 `model`、流是否以 `[DONE]` 结束、收到的用量分片份数和每份的三项 Token 数，以及上游是否在客户端取消后停止。
- 记录 AITS 发往上游的参数名，作为 V1 是否注入 `include_usage` 的依据。
- 联调证据只保留合成的请求内容、参数名和用量数值，不导出消息正文、完整请求头、上游地址和凭据。

## 不在范围内

- 公开注册、登录、账户、API 试用开通、用量上限和网页控制台，在 M01 之后交付（见[路线图](../../roadmap.md)）。
- 对外的 Key 管理接口和查询接口。M01 只用网关的管理子命令签发、撤销和查验。
- `/v1/chat/completions` 以外的接口，包括 Responses、Embeddings、图片和音频；多模态内容不专门校验，也不专门验收。
- 多个上游、按模型路由到不同上游、运行时切换、负载均衡和应用层重试。
- 网关连接上游时使用 HTTP/2。
- 自动注入 `stream_options.include_usage`，以及为没有请求用量的客户端过滤用量分片，留到 V1 前决定。
- 把响应中的 `model` 改写为对外模型名，留到 V1 前决定。
- 向客户端转发上游的 SSE `event` 字段，以及 Chat Completions 以外的流事件类型。
- 估算用量、扣费和账目。
- 透传上游的具体错误码。M01 只返回通用说明，V1 再考虑按白名单透传。
- 多实例部署、备份恢复、数据过期清理、限流和共享环境部署。
- 保存请求和响应正文。

## 补充说明

### 已核对的 SDK 行为

以下内容在 openai-python 3.66.0 源码中核对过，开工时锁定 SDK 版本后再复核一次。

- **重试。** 默认 `max_retries=2`。连接错误、超时，以及 408、409、429 和 5xx 状态都会自动重试，受剩余次数约束，并遵从响应头 `x-should-retry`。流开始以后迭代中出现的异常不会触发重试。只有真正到达网关的重试才产生新的网关请求，各自有自己的 `x-request-id`。
- **重试延迟。** SDK 先读 `retry-after-ms`，再按秒数或 HTTP 日期解析 `retry-after`。解析出的延迟超过 120 秒时直接放弃重试，这条判断优先于 `x-should-retry`（`_base_client.py` 的 `_should_retry`，`_constants.py` 的 `MAX_RETRY_AFTER_DELAY`）。
- **幂等头。** SDK 默认不发送 `Idempotency-Key`，需要时通过 `extra_headers` 传入。
- **请求标识。** 非流式响应的 `completion._request_id` 和 HTTP 错误对象的 `request_id` 都取自响应头 `x-request-id`。流内抛出的 `APIError` 不带这个字段，验收时从 `stream.response.headers` 读取。
- **流内错误。** Chat Completions 默认使用 `legacy` 流模式。SDK 解析完整的 SSE 事件后，数据是 JSON 对象且 `error` 字段为真值时抛出 `APIError`，无论是否带 `event: error`。
- **事件名。** `legacy` 模式下，事件名以 `thread.` 开头时，SDK 会把数据包进带事件名的外层对象，得到的不再是 Chat Completions 分片的形状。这是网关不转发 `event` 字段的原因之一。
- **结束标记。** SDK 用前缀匹配识别 `[DONE]`。网关采用更严格的规则，数据必须正好是 `[DONE]`。
- **坏数据。** 完整事件的数据不是合法 JSON 时，SDK 抛出 `json.JSONDecodeError`，而不是 `APIError`。非法 UTF-8 和底层连接错误是另外的异常。
- **空事件。** SDK 的解码器遇到空行时，只要当前事件带过 `event`、`id` 或 `retry` 字段就产出一个事件，即使没有数据；它记住的最近一次 `id` 不会清空，所以一旦出现 `id:`，之后每个空行都会产出数据为空的事件，迭代时对空字符串做 JSON 解码就报错。这是网关丢弃这些字段和无数据事件的原因。
- **静默结束。** HTTP 响应正常结束但没有收到 `[DONE]` 时，SDK 的迭代静默结束，不报错。所以网关在上游截断时必须补发错误帧，否则客户端会把截断的流当成完整回答。

### 未定事项

- 【待拍板】首段送达、取消传播和终态可查的时限数值，见[时限的测量方法](#时限的测量方法)。
- 【待拍板】非流式响应体（解压后）的大小上限，以及流式单行和单个事件的上限（建议 1 MiB）。先用假上游验证边界，再参考真实上游的最大响应调整。
- 【待验证】客户端断开能否经 Docker Desktop 端口转发和 Nginx 及时传到上游。
- 【待验证】Gin 的写出路径能否报告 Flush 失败，见[转发链路](../../architecture/relay.md#超时与期限)。
- 【待验证】公司网关的流式用量是只发一次、累计上报还是分次上报，取值规则见[持久化](../../architecture/persistence.md#用量提取规则)。
- V1 前要决定的事项见[当前进度](../../progress.md#m01-待拍板)。

### 评审依据

本规格来自 M01 设计稿和验收草稿，经过四轮评审：

- Antigravity 第一轮：[脱敏简报](../../../.scratch/reviews/m01-design-review-brief.md)，[评审报告](../../../.scratch/reviews/antigravity-m01-design-review.md)。
- GPT 第二轮：[脱敏简报](../../../.scratch/reviews/m01-design-review-r2-brief.md)，[评审报告](../../../.scratch/reviews/gpt-m01-design-review-r2.md)。
- GPT 对第二轮修订的复核：[复核报告](../../../.scratch/reviews/gpt-m01-design-recheck.md)。
- GPT 对正式规格的审阅：[评审简报](../../../.scratch/reviews/request-relay-spec-review-brief.md)，[审阅报告](../../../.scratch/reviews/gpt-request-relay-spec-review.md)。其中 5 项阻断和各组场景的补充已在本版落实。
