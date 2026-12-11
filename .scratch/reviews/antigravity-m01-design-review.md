# AITS M01 设计稿独立评审报告

> 本文是 Antigravity 对 M01 设计稿第一轮评审的报告存档，作为决策依据保留，不是正式来源。状态：已归档，正文保持原样。文中提到的验收草稿 `.scratch/request-relay/spec-notes.md` 已并入[正式规格](../../docs/features/request-relay/spec.md)并删除。

## 结论先行

本轮评审对照 `AGENTS.md`、`docs/roadmap.md`、`docs/progress.md`、`GLOSSARY.md` 及两份 ADR，审阅了 `docs/architecture/runtime.md`、`docs/architecture/persistence.md`、`.scratch/request-relay/spec-notes.md` 与文档体系，并以 `openai==3.66.0`（PyPI 实测 wheel 源码）、Go `1.23.12` 标准库源码、Nginx 官方文档与 `ngx_http_upstream.c` 源码、Docker Compose `pkg/compose/restart.go`（本机 v5.4.0）以及 PostgreSQL 官方文档作为一手依据完成事实核对。

**总体结论：设计方向扎实，但当前有 7 项阻断性问题尚未闭环，暂不建议直接落盘正式规格或开工实现。** 阻断点集中在：Go 底层重试防护不完整导致场景 18 存在假通过缺陷、超时分层自相矛盾且与 `http.Transport` 机制冲突、非流式与异常流终态边界未闭环、数据契约与异常重启清扫缺口、请求体改写与头转发/真实上游地址保密红线缺失、`docker compose restart` 与 `depends_on` 行为不符、以及核心故障验收场景漏项。

**与设计稿推荐方案最主要的分歧有 4 处**：反对数据访问层选 GORM（建议改选 `pgx/v5` + `sqlc`）、反对将“响应提交点 = 收到上游 2xx 响应头”一刀切套用于非流式请求、反对场景 18 用新建连接测重置及仅靠剥离 `Idempotency-Key` 防 Go 重试（须在复用连接上测试并同时置 `req.GetBody = nil`）、反对只锁 Nginx 主版本 `nginx:1` 与缺少 `upstream { keepalive }` 显式配置。待项目负责人拍板阻断项与待决策项后，即可高质量产出 `docs/features/request-relay/spec.md` 并拆单开工。

---

## 一、阻断（不解决就不能写正式规格或开工）

### B1. Go 单次上游尝试防护不完整，且场景 18 存在“假通过”缺陷

- **位置**：`.scratch/request-relay/spec-notes.md`「验收约定」（L24）与「场景矩阵 #17、#18」（L50-51）
- **问题**：
  1. 设计稿只建议“不转发 `Idempotency-Key` / `X-Idempotency-Key` 并关闭自动重定向”，未覆盖 Go HTTP/2 无需幂等头即可自动重发 `POST` 的路径，也未覆盖 `301/302/303` 重定向将 `POST` 转为 `GET` 发起第二次调用的路径。
  2. 场景 18 设计为“假上游接受连接后立即重置，验证带 `Idempotency-Key` 时也不重发”。如果测试只在**新建连接**上重置，Go HTTP/1.1 客户端天生不会重发，哪怕网关忘了剥离 `Idempotency-Key`，用例也会**假通过**。
- **依据**：
  - Go `1.23.12` `src/net/http/request.go:941-947`：`http.NewRequestWithContext(..., bytes.NewReader(body))` 会自动填充 `req.GetBody`。
  - Go `src/net/http/request.go:1543-1557` (`isReplayable`)：当 `r.GetBody != nil` 且带 `Idempotency-Key` 或 `X-Idempotency-Key` 时，`POST` 被判定可重放。
  - Go `src/net/http/transport.go:756-801` (`persistConn.shouldRetryRequest`)：第 770 行明确 `if !pc.isReused() { return false }`，HTTP/1.1 **仅在复用 keep-alive 连接上**才重试；且第 780-784 行对 `nothingWrittenError` 只要 `req.GetBody != nil` 就重试。
  - Go `src/net/http/h2_bundle.go:7789-7833` (`http2shouldRetryRequest` / `http2canRetryError`)：HTTP/2（连真实 HTTPS 上游极易协商到）遇到 `GOAWAY`、`REFUSED_STREAM`、`ErrCodeProtocol` 时，只要 `req.GetBody != nil`，**无需 `Idempotency-Key` 也会自动重发 `POST`**。
  - Go `src/net/http/client.go:510-538` (`redirectBehavior`)：默认除跟随 `307/308`（重发 `POST`）外，还会跟随 `301/302/303` 并将 `POST` 改为 `GET` 发起第二次请求。
- **建议**：
  1. 网关构造发往上游的 `*http.Request` 时，采取三道纵深防护：① 请求头采用白名单构造，绝不透传 `Idempotency-Key` / `X-Idempotency-Key`；② **显式置 `req.GetBody = nil`**（或用 `io.NopCloser(bytes.NewReader(b))` 并显式设 `req.ContentLength = int64(len(b))`），同时封堵 HTTP/1.1 与 HTTP/2 的底层重发；③ `http.Client.CheckRedirect` 返回 `http.ErrUseLastResponse`，禁止所有 3xx（含 301/302/303/307/308）重定向。
  2. 修正场景 18 的前置条件：先通过同一上游连接池完成一次正常请求建立 keep-alive 空闲连接，再发送带 `Idempotency-Key` 的请求，由假上游在该**复用连接**收到请求后立即重置/关闭（不回首字节），才算真正验证防重发有效；场景 17 建议补充覆盖 `302` 与 `307/308`。

### B2. 超时分层表自相矛盾，且与 Go `http.Transport` 及 Nginx 流式保活机制冲突

- **位置**：`docs/architecture/runtime.md`「Nginx 流式代理」（L57）与「超时分层」（L67-76）
- **问题**：
  1. L72 写“非流式请求的上游往往生成完才返回响应头，所以这个值（上游响应头超时）等同于整体时限”，L74 又写“非流式整体时限：大于上游响应头超时”，两行直接矛盾。
  2. Go 的 `http.Transport.ResponseHeaderTimeout` 是 Transport 级共享字段，无法在同一实例上给流式设短值、给非流式设长值。
  3. L73 说“上游发送的 SSE 注释行（keep-alive）也算收到数据”，但未要求网关把注释行透传（或定期向客户端写保活注释并 Flush）给 Nginx；如果网关吞掉注释行不写给 Nginx，推理停顿超过 Nginx `proxy_read_timeout` 时仍会被 Nginx 截断。
  4. L57/L75 称 `proxy_read_timeout` 须“大于以上所有超时”，若后续加入流总时长上限，这种表述会误导配置。
- **依据**：
  - Go `net/http` `Transport.ResponseHeaderTimeout` 官方定义（`pkg.go.dev/net/http#Transport`）：字段挂在 `http.Transport` 上，计时从写完请求体到读完响应头，不覆盖响应体读取。
  - Nginx 官方文档 `https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_read_timeout`：`proxy_read_timeout` 计时仅适用于“连续两次从被代理服务器读数据之间的间隔”，不限制总时长。
- **建议**：
  1. 重新定义清晰、无矛盾的四层超时：
     - `upstream_dial_timeout`（建连 + TLS 握手超时，秒级）
     - `stream_response_header_timeout`（仅流式请求等待上游响应头超时；可通过流式/非流式双 `Transport` 或单次请求 `context` 阶段计时器实现）
     - `stream_idle_timeout`（流式两次读到上游有效数据或 SSE 注释行的最大间隔）
     - `non_stream_timeout`（非流式单次上游尝试从发出到读完响应体的整体上限，用 `context.WithTimeout` 控制；非流式不套用短 `ResponseHeaderTimeout`）
  2. 明确要求网关在收到上游 SSE 注释行时**透传并立即 Flush 给 Nginx**（或按配置发送保活注释），避免 Nginx `proxy_read_timeout` 误断流。
  3. 将 Nginx 约束修正为：`proxy_read_timeout > max(stream_response_header_timeout, stream_idle_timeout, non_stream_timeout)`。

### B3. 响应提交点、流式异常终止及“部分已收用量后失败”的终态规则未闭环

- **位置**：`.scratch/request-relay/spec-notes.md`「场景矩阵 #9-#12」（L42-45）、「待拍板 #1、#2」（L55-56）；`docs/architecture/persistence.md`「状态枚举」（L90-92）
- **问题**：
  1. **非流式误套流式提交点**：待拍板 #1 笼统建议“收到上游 2xx 响应头后提交 200”，若直接用于非流式请求，一旦读上游响应体中途断流或收到损坏 JSON，网关已发出 200 无法改写 HTTP 错误，也拿不到 `usage`。
  2. **流式收到 `200` 但非 `text/event-stream` 未定义**：部分兼容上游在出错时仍返回 HTTP `200` + `application/json` 错误体；若不校验 `Content-Type` 直接提交为 SSE，流解析和错误语义全乱（推断：实际中转站常见现象）。
  3. **发完错误帧“直接关闭连接”的实现语义危险**：待拍板 #2 写“发完直接关闭连接”。如果实现者通过 hijacking 或 `panic(http.ErrAbortHandler)` 粗暴断开 TCP，而未发送 HTTP/1.1 chunked 终止块 `0\r\n\r\n`，客户端 `httpx2` 可能抛出 `APIConnectionError` 覆盖错误帧，而非解析出预期的 `APIError`（推断，依据 `openai/_streaming.py:55-61` 对底层流异常直接转 `APIConnectionError`）。
  4. **未见 `[DONE]` 就正常 EOF 未定义**：若上游正常结束 HTTP 响应（发了 `0\r\n\r\n`）却既没发错误帧也没发 `data: [DONE]`，`openai-python` 会静默正常结束而不抛异常；规格未规定网关此时应判定成功还是补发 `stream_interrupted` 错误帧。
  5. **失败/取消前已收到用量时的 `usage_status` 留空**：场景矩阵 #9（流中空闲超时）、#11（流内错误）、#12（客户端取消）故意留空了第三列（用量状态），未定“如果故障前已收到有效用量分片，终态记 `upstream_reported` 还是 `missing`”，若实现漏处理会导致终态残留 `pending`。
- **依据**：
  - `openai==3.66.0` `openai/_streaming.py:55-61`（底层读异常抛 `APIConnectionError`/`APITimeoutError`）、`71-73`（仅 `sse.data.startswith("[DONE]")` 才 `break`，无 `[DONE]` 正常 EOF 时 `for` 循环静默退出不报错）、`95-108`（JSON 含 `error` 才抛 `APIError`；若 `data:` 非 JSON 则 `sse.json()` 抛 `json.JSONDecodeError`）。
- **建议**：
  1. 区分流式与非流式提交点：**流式**在收到上游 2xx **且** `Content-Type` 为 `text/event-stream` 时提交 200 + `x-request-id` 并 Flush 响应头（若上游对流式请求返回 200 非 SSE，读完体后按脱敏 `502 upstream_error` 返回）；**非流式**须在读完完整响应体（受长度与超时上限约束）后，再提交 200 与正文。
  2. 明确写错误帧后必须 **Flush 并正常返回 handler 让 HTTP 层发送 chunked 结束帧正常关闭响应体**，严禁强断 TCP，且不发 `[DONE]`。
  3. 明确 Chat Completions SSE 协议下，若上游 EOF 时未出现 `[DONE]` 且未出现上游错误事件，视为异常截断：向客户端补发 `stream_interrupted` 错误帧并记 `failed / stream_interrupted`（如后续真实联调发现某上游正常结束不发 `[DONE]`，再以配置项例外处理）。
  4. 明确终态用量兜底规则：**任何终态下 `usage_status` 不得为 `pending`**；若失败/取消前已收到有效非空 `usage` 分片，如实保留数值并记 `upstream_reported`，否则记 `missing`（三项 Token 置 `NULL`）。同时补全场景 9/11/12 的第三列预期。

### B4. 持久化与错误映射存在 4 处硬缺口，会直接阻塞建表与写规格

- **位置**：`docs/architecture/persistence.md`「数据模型」（L14-66）、「状态枚举」（L76-95）、「写入时机」（L96-106）；`.scratch/request-relay/spec-notes.md`「待拍板 #3」（L57）
- **问题**：
  1. **忽略流式 `"usage": null` 常规分片**：OpenAI 开启 `include_usage=true` 时每个普通内容分片都显式携带 `"usage": null`。`persistence.md` 与 `spec-notes.md` 均未界定有效用量分片判定规则，也未定义“部分 Token 字段缺失（如缺 `total_tokens`）”时如何判定 `usage_status`。
  2. **异常重启清扫漏掉 `upstream_attempts`**：`persistence.md` L104 仅将上次异常退出遗留的 `gateway_requests` 标为 `failed / gateway_interrupted`，完全漏掉了对应的 `upstream_attempts`（导致其 `outcome` 永久卡在 `in_progress`、`usage_status` 永久卡在 `pending`），且枚举表 L90 没有对应的中断 outcome 值。
  3. **鉴权查库失败与写库失败边界不清**：`persistence.md` L100-101 未区分“查 `access_keys` 时 DB 不可用”与“Key 不存在”。若未在规格中明示，实现极易将 DB 故障误返回为 `401 invalid_api_key`。
  4. **对外错误映射表与 `error_code` / `error.type` 枚举不完整**：漏掉了已撤销 Key、上游 404/408/413/422/3xx、请求体超限（413）、非法方法/路径、非 JSON `Content-Type`，且 400/404/503/cancelled 的具体 `error_code` 与 `error.type` 未定全。
- **依据**：
  - `openai==3.66.0` `openai/types/chat/chat_completion_chunk.py:376-385`：明确注明开启 `stream_options: {"include_usage": true}` 时，除最后一个分片外，前面所有分片的 `usage` 字段均存在且值为 `null`。
  - `docs/roadmap.md` L22：“记录上游报告的数值，区分缺失与真实的 `0`”。
- **建议**：
  1. 明确有效用量分片判定：**忽略 `"usage": null` 与空对象 `{}`**；仅当 `usage` 为非空对象且至少包含 `prompt_tokens` / `completion_tokens` / `total_tokens` 之一的非负整数值时，才计入 `usage_chunk_count` 并更新用量；单项缺失写 `NULL`、**不自行加总估算**；只要曾收到至少一份有效用量，终态 `usage_status = upstream_reported`，否则为 `missing`。
  2. 补齐 `upstream_attempts.outcome` 增加 `gateway_interrupted`（或 `aborted`），要求启动清扫（及 `SIGTERM` 排空超时强停）在**同一事务**中同时更新 `gateway_requests` 与 `upstream_attempts`，将 `usage_status` 置为 `missing`（若尚未收到有效用量）并写入 `finished_at`。
  3. 明确鉴权查询数据库失败必须返回 `503 service_unavailable`（不返回 `401`），并明确 `rejected` 写库本身失败时的降级策略（例如对鉴权查库失败直接 503；对已鉴权后的 400/404 若 `rejected` 落库失败可记结构化错误日志或统一 503，二者选一写死）。
  4. 写正式规格前补全完整的错误映射表（含 `HTTP 状态码 / error.type / error.code / gateway_requests.error_code`），至少补齐：已撤销 Key -> `401 invalid_api_key`、上游 404 -> `502 upstream_error`（绝不透传 404）、上游 3xx -> `502 upstream_error`、上游 408 -> `504 upstream_timeout`、上游 422 -> 按 400/422 脱敏规则处理、请求体超限 -> `413 request_too_large`、缺/错路径与方法 -> 统一 OpenAI JSON 格式（不吐 Gin/Nginx 默认纯文本或 HTML）。

### B5. 请求体“原样转发”与模型映射自相矛盾、头转发边界未定，且存在真实上游地址入库与无 `.gitignore` 的保密风险

- **位置**：`.scratch/request-relay/spec-notes.md`「验收约定」（L26）；`docs/architecture/runtime.md`「配置与密钥」（L40-42）；仓库根目录
- **问题**：
  1. `spec-notes.md` L26 写“网关原样转发请求体”，但 `GLOSSARY.md` L32 与 `persistence.md` L55 规定网关须把客户端请求的**对外模型**映射替换为上游的 `upstream_model`。如果实现按强类型 struct 反序列化再序列化，会静默丢弃 `tools`、`reasoning_effort`、扩展字段；若真字节级原样转发，模型映射又无法生效。
  2. 除剥离 `Idempotency-Key` 外，未定义发往上游与返回客户端的 HTTP 头白名单。若误透传 `Authorization` 会把用户访问 Key 泄露给上游；若误透传客户端 `Accept-Encoding: gzip`，Go `http.Transport` 将停止自动解压，导致网关无法解析压缩的 SSE 流与用量！
  3. `runtime.md` L41 仅把“上游凭据和数据库密码”放进 `.env`，却未明确**真实上游的 Base URL（内部网关地址）也必须走 `.env` / 环境变量**；且仓库根目录**目前没有 `.gitignore` 文件**（`.env` 与 `.scratch/` 均未被忽略），极易违反 `AGENTS.md` L19“省略内部网关地址和凭据”的保密红线。
- **依据**：
  - Go `net/http` `Transport` 源码/文档（`pkg.go.dev/net/http#Transport`：`DisableCompression` 说明当请求手动设置了 `Accept-Encoding` 时，`Transport` 不会自动解压响应体）。
  - `AGENTS.md` L19：“密钥、敏感日志和内部截图留在获准的环境中。跨工具评审使用脱敏简报，省略内部网关地址和凭据。”
  - 仓库实测：`ls -la .gitignore` 不存在；`git check-ignore -v .env` 无匹配（仅 `.DS_Store` 命中全局 `~/.gitignore_global`）。
- **建议**：
  1. 在规格中明确请求体改写规则：以 `map[string]json.RawMessage`（或保留未知字段的 JSON 处理）解析顶层，提取并校验 `model`、`stream`，仅将 `model` 替换为 `upstream_model`，**其余字段字节级原样保留**。
  2. 明确 HTTP 头最小白名单策略：发往上游仅构造必要头（`Content-Type: application/json`、`Authorization: Bearer <upstream_secret>`、`Accept` 等，绝不透传 `Authorization`、`Cookie`、`Host`、`Accept-Encoding`、`Idempotency-Key`、`X-Idempotency-Key` 及 hop-by-hop 头）；返回客户端仅发 AITS 自己的 `x-request-id`、`Content-Type`、流式防缓冲头及经清洗的 `Retry-After`（绝不透传上游 `Set-Cookie`、内部追踪头或 `x-should-retry`）。
  3. 在 `runtime.md` 明确真实上游 `base_url` 与凭据一样通过 `.env` 注入，绝不写入入库的 YAML；并在正式开工前第一时间补建仓库 `.gitignore`（忽略 `.env`、`.env.*`、保留 `!.env.example`，并明确 `.scratch/` 的版本控制策略）。

### B6. `docker compose restart` 默认丢弃 `depends_on` 依赖顺序，导致重启验收存在竞态

- **位置**：`docs/architecture/runtime.md`「健康检查与启动顺序」（L82-87）与「数据卷与重启验收」（L93）
- **问题**：L85-86 规定 `migrate` 依赖 `postgres` 健康、`gateway` 依赖 `postgres` 健康且 `migrate` 成功完成，L93 将 `docker compose restart` 列为必测的正常重启方式之一。但 Docker Compose 执行 `docker compose restart` 时，默认会**删除所有未显式声明 `restart: true` 的 `depends_on` 关系**，并把已退出的 `migrate` 容器与 `postgres`、`gateway` 并发重启，导致 `migrate` / `gateway` 在 `postgres` 就绪前抢跑报错。
- **依据**：
  - Docker Compose 源码 `github.com/docker/compose/blob/main/pkg/compose/restart.go:39, 79-87`（本机实测为 `Docker Compose version v5.4.0`）：第 39 行 `getContainers(..., true)` 包含已退出容器；第 79-87 行 `for name, r := range s.DependsOn { if !r.Restart { delete(s.DependsOn, name) } }` 显式移除未配 `restart: true` 的依赖。
- **建议**：
  1. 在 Compose 的 `depends_on` 长语法中为关键依赖链合理配置 `restart: true`（例如 `gateway` 对 `postgres` 的健康依赖、以及 `nginx` 对 `gateway` 的健康依赖），并验证 `docker compose restart` 下 `migrate` 与 `gateway` 的实际行为；或明确 `restart` 验收命令针对服务重启（如 `docker compose restart postgres gateway`），并在 `gateway` 与 `migrate` 启动连接数据库时内置短时有界重试退避（如 5-10 秒内重试建连），双保险消除竞态。

### B7. 场景矩阵漏掉了多项核心故障与边界场景

- **位置**：`.scratch/request-relay/spec-notes.md`「场景矩阵」（L32-51）
- **问题**：矩阵虽有 18 项，但缺少多个直接决定 M01 设计正确性的核心场景：
  1. **数据库不可用返回 503**（覆盖两个点：鉴权查库失败返回 `503` 而非 `401`；开始转发前写 `in_progress` 失败返回 `503` 且假上游收到 `0` 次调用）。
  2. **其余转发前拦截场景**：请求体非法 JSON（`400`）、模型未开放（`404`）、已撤销访问 Key（`401`）、请求体超限（`413`），均须验证 `0` 次上游调用与 `rejected` 记录。
  3. **客户端在“上游静默等待期”取消**（例如发完首段后停顿 5 秒，或尚未返回响应头时取消）：当前场景 12 仅测“慢速持续发送”，若假上游频繁发字节，即便 Nginx/Docker 没及时传递 TCP FIN，也可能靠写失败触发 RST 掩盖被动断连检测失效！
  4. **SSE 注释行（`: keep-alive`）保活**：`runtime.md` L73 已提出该需求，矩阵未覆盖（须验证注释行重置流空闲超时且不会触发 Nginx `proxy_read_timeout`）。
  5. **流式常规分片含 `"usage": null`**：验证不会误计 `usage_chunk_count` 或覆盖真实用量。
  6. **流式未发 `[DONE]` 静默 EOF** 与 **流式收到上游 `200 application/json` 非 SSE 响应**。
  7. **非流式读响应体中途断连/超时**（验证因未提交响应，仍能干净返回 `502`/`504`）。
- **依据**：`docs/architecture/persistence.md` L100-101；`docs/architecture/runtime.md` L73；`openai/types/chat/chat_completion_chunk.py:376-385`；`openai/_streaming.py:71-73`。
- **建议**：在写入 `docs/features/request-relay/spec.md` 时补齐上述场景（并与现有场景合理合并编号，避免冗余），同时明确“重启验收”作为独立端到端验收场景写进规格（涵盖 `docker compose restart` 与 `down` + `up -d` 后，原 Key 可继续调用且历史 `x-request-id` 可查）。

---

## 二、建议（值得采纳的改进）

### S1. 预控 Go 网关实现层的三个经典陷阱

- **位置**：`docs/architecture/runtime.md`「超时分层」（L76）；`.scratch/request-relay/spec-notes.md`「验收约定」
- **问题**：
  1. Go `http.Server` 只有在 `r.Body` 读至 **EOF** 后才会启动后台读 goroutine 感知客户端断开并取消 `r.Context()`；若用 `json.NewDecoder(r.Body).Decode(...)` 而客户端请求体带尾随换行/空格，未触发 EOF 会导致取消传播失效！
  2. Go `bufio.Scanner` 默认单行上限仅 **64KB**；遇到长文本或大型 tool call 的单行 SSE `data:` 时会报错中断流。
  3. `runtime.md` L76 未提及 `http.Server.IdleTimeout`；在 `ReadTimeout == 0` 且 `IdleTimeout == 0` 时，空闲 keep-alive 连接永不回收。
- **依据**：
  - Go `1.23.12` `src/net/http/server.go:675-690, 2078-2082` (`registerOnHitEOF(req.Body, w.conn.r.startBackgroundRead)`)。
  - Go `src/bufio/scan.go` (`MaxScanTokenSize = 64 * 1024`)。
  - Go `src/net/http/server.go:2927-2931` (`IdleTimeout` 注释：若 `IdleTimeout` 与 `ReadTimeout` 均为 0 则无超时)。
- **建议**：在 `runtime.md` 或实现约束中明确：① 读请求体使用 `io.ReadAll(http.MaxBytesReader(...))` 读完至 EOF 再 `Close`；② SSE 解析使用 `bufio.Reader.ReadBytes('\n')`（配合合理的单行最大字节上限如 4-8MB）替代默认 `bufio.Scanner`；③ `http.Server` 显式设置 `ReadHeaderTimeout`（如 10s）、`IdleTimeout`（如 60s）与 `WriteTimeout: 0`；④ 增加 `stream_max_duration`（如 10-15 分钟）作为流总时长安全阀，防止异常上游永续保活导致连接泄露。

### S2. 补齐 Nginx 代理细节、版本锁定与网关故障统一 JSON 响应

- **位置**：`docs/architecture/runtime.md`「Nginx 流式代理」（L50-59）与「镜像与构建」（L105）
- **问题**：
  1. L54 只写 `proxy_http_version 1.1` 和清空 `Connection`，未显式定义 `upstream { keepalive N; }`（在 Nginx < 1.29.7 版本下无法开启到网关的长连接复用）。
  2. L105 写“Nginx 锁定主版本标签”，但 Nginx 长期停留在 `1.x`，`nginx:1` 会漂移到最新 mainline（截至 2026-12 已到 `1.31.11`，stable 为 `1.30.9`）。
  3. L59 未定 `client_max_body_size`（Nginx 默认仅 `1m`，长上下文纯文本 JSON 请求很容易超 1MB），且 Nginx 自身触发 `413/502/503/504` 时默认吐出 HTML 页面（而非 OpenAI JSON 错误体），且 `$upstream_http_x_request_id` 为空。
- **依据**：
  - Nginx 官方文档 `ngx_http_upstream_module.html#keepalive`（1.29.7 才默认 `keepalive 32 local`，之前必须显式配置）、`ngx_http_core_module.html#client_max_body_size`（默认 `1m`）、`https://nginx.org/en/download.html`（当前 Mainline `1.31.11`、Stable `1.30.9`、Legacy `1.28.3`）。
- **建议**：
  1. 显式配置 `upstream aits_gateway { server gateway:8080; keepalive 32; }`，并保留 `proxy_http_version 1.1` 与 `proxy_set_header Connection ""`。
  2. Nginx 锁定稳定分支次版本，如 `nginx:1.30-alpine`（PostgreSQL 锁定主版本如 `postgres:18-alpine`）。
  3. 明确 M01 的 `client_max_body_size`（建议 `10m` 或 `20m`，且网关侧 `MaxBytesReader` 保持一致），并在 `/v1/` location 为 `413/502/503/504` 配置 `error_page` 返回脱敏 OpenAI JSON 错误体，同时标注 Nginx 拦截产生的响应不含 `$upstream_http_x_request_id`。

### S3. 优化 CLI 管理子命令、健康检查与优雅关闭细节

- **位置**：`docs/architecture/runtime.md`「服务拓扑」（L32）、「本地测试访问 Key」（L47）、「健康检查与启动顺序」（L84-87）、「数据卷与重启验收」（L94）、「请求查验入口」（L100）
- **问题**：
  1. `pg_isready` 不带 `-U` 和 `-d` 默认以 `root` 探测，会在 PostgreSQL 日志中高频刷 `FATAL: role "root" does not exist`，且初始化阶段需 `start_period` 避开临时重启窗口。
  2. 若 `gateway` 多阶段构建采用极简镜像（如 `distroless`/`scratch`），Compose `healthcheck` 缺少 `curl`/`wget`。
  3. 验收脚本若高频 `docker compose exec gateway aits request show --json <id>` 轮询终态，在 Mac Docker Desktop 上每次 `exec` 额外开销约 150-400ms（推断），会挤压 2 秒终态阈值。
  4. `SIGTERM` 排空超时强制取消在途请求时，未明确其落库终态（容易误标为客户端 `cancelled`）。
- **依据**：PostgreSQL 官方文档 `https://www.postgresql.org/docs/current/app-pg-isready.html`（默认使用当前系统用户和库名）。
- **建议**：
  1. `postgres` 健康检查用 `pg_isready -U "$POSTGRES_USER" -d "$POSTGRES_DB"` 并配 `start_period`。
  2. `migrate` 服务直接复用 `gateway` 镜像运行 `aits migrate up`；`gateway` 增加 `aits healthcheck` 子命令供 Compose `HEALTHCHECK` 调用。
  3. `aits key create` 支持 `--json` 输出；`aits request show` 增加可选 `--wait 2s`（单次 `exec` 进程内在本地轮询至终态或超时），大幅提升验收脚本稳定性与测时精度。
  4. 明确 `SIGTERM` 排空超时强制终止的请求落库为 `failed` + `gateway_interrupted`（绝不记为 `cancelled`），且 `stop_grace_period >= drain_timeout + db_write_timeout + 2s`。

### S4. 补齐数据表字段类型、索引、防卫约束及 V1 防返工设计

- **位置**：`docs/architecture/persistence.md`「数据模型」（L18-66）、「写入时机」（L102-106）；`docs/architecture/runtime.md`「配置与密钥」（L42）
- **问题**：
  1. 三张表未注明主键类型（建议 `BIGINT GENERATED ALWAYS AS IDENTITY` 或 PG 18 原生 `uuidv7()`）、时间类型（必须 `TIMESTAMPTZ`）、Token 数值类型（建议 `BIGINT` + `CHECK (>= 0)`）及外键/索引。
  2. `access_keys.key_prefix` 若存“明文前 8 位”，而明文带固定前缀如 `sk-aits-`（占 8 位），则所有 Key 的展示前缀完全一样失去区分度！
  3. `gateway_requests` 缺 `endpoint` 字段（V1/后续加 `/v1/responses`、`/v1/models`、`/v1/embeddings` 时需回填），且未明确解析失败时 `is_stream` 和未提交即取消时 `http_status` 均可为 `NULL`。
  4. `usage_detail` 原样存 `jsonb` 缺乏体积上限防卫；终态写库（步骤 3）失败时缺乏短退避重试与告警日志约定。
  5. `runtime.md` L42 写 M01 单模型单上游，但未要求配置文件 Schema 采用列表/映射结构，易导致 V1 配置格式破坏性重构。
  6. `persistence.md` L104 单实例启动清扫若直接写死在启动流程里，V1 扩双实例时会误杀另一实例正在执行的流式请求。
- **依据**：PostgreSQL 18 发布说明（2025-09-25 发布，原生提供 `uuidv7()`）；`docs/adr/0002-postgresql-from-m01.md`（明确 V1 可能需要多实例共享写入）。
- **建议**：
  1. 在 `persistence.md` 补充显式列类型（`TIMESTAMPTZ`、`BIGINT`、可空性、`CHECK`）与必需索引：`access_keys(key_digest)` 唯一索引、`gateway_requests(request_id)` 唯一索引、`gateway_requests(access_key_id, started_at DESC)`、`gateway_requests(status) WHERE status = 'in_progress'` 部分索引、`upstream_attempts(gateway_request_id, attempt_no)` 唯一索引。
  2. 明确 Key 格式为 `<固定前缀>_<8位随机可见段>_<高熵随机体>`（总随机熵 >= 256 bit），`key_prefix` 存固定前缀 + 随机可见段（约 12-16 字符），注明仅用于展示不要求唯一。
  3. `gateway_requests` 现阶段即加上 `endpoint TEXT NOT NULL`（M01 填 `/v1/chat/completions`）；明确 `is_stream`、`http_status` 可空语义；在 `persistence.md` 备注 V1 扩展 `user_id`（建议冗余到 `gateway_requests` 便于按用户查历史和用量上限）与 M01 测试 Key 的迁移方式。
  4. 对 `usage_detail` 设上限（如 16KB，超限则置 `NULL` 并打警告日志）；对步骤 3 终态写库增加 2-3 次短退避重试（总耗时控制在 500ms 内），最终失败则打结构化 ERROR 日志（含 `x-request-id` 与用量，不含正文）。
  5. YAML 配置从 M01 起使用列表/映射结构（`upstreams`、`models`），仅填 1 条；`acceptance` profile 通过环境变量覆盖上游地址指向 `fake-upstream`；启动清扫加显式配置开关（M01 默认开启，标注 V1 多实例须改为按 `instance_id` + 租约超时巡检）；将转发前 `rejected` 落库封装为可替换策略，方便 V1 上公网后切限流/抽样。

### S5. 梳理文档体系：消除重复、修正过时表述与缺口、统一 ADR 与术语口径

- **位置**：`AGENTS.md`、`docs/progress.md`、`docs/agents/issue-tracker.md`、`GLOSSARY.md`、`docs/adr/0001-*.md`、`docs/adr/0002-*.md`、`.scratch/request-relay/spec-notes.md`、`docs/architecture/*.md`
- **问题**：
  1. **位置与目录说明小缺口**：所有现有文档路径整体符合 `AGENTS.md` 与 `docs/agents/` 规范，但 `AGENTS.md` 正文未提及 `docs/architecture/`（仅在 `docs/agents/domain.md` 和 `README.md` 出现）；根目录缺 `.gitignore`。
  2. **多处重复与潜在漂移**：
     - 标注约定在 `runtime.md` L5-9、`persistence.md` L5、`spec-notes.md` L5 重复出现，且 `persistence.md` L110 使用了 `【待拍板】` 却未在 L5 标注说明中列出。
     - 终态轮询时限（2 秒）在 `persistence.md` L103 与 `spec-notes.md` L62 双写；错误码分散在 `persistence.md` L94/L104 与 `spec-notes.md` 多处。
  3. **过时表述、本机耦合与链接瑕疵**：
     - `.scratch/request-relay/spec-notes.md` L3 仍写“须在 Matt 仓库级配置完成后”，但 `docs/progress.md` L8 已说明配置已完成。
     - `docs/agents/issue-tracker.md` L46 写了强耦合单机环境的“本机未安装 `triage` 技能，因此没有 `triage-labels.md`”，不适合长期入库。
     - `docs/progress.md` L8 链接 `[docs/agents/](agents/issue-tracker.md)` 文字写目录却只指向单文件（漏了 `domain.md`）；L17 “见临时草稿”未加链接。
  4. **术语表（`GLOSSARY.md`）取舍与对齐**：整体切分极佳（尤其是网关请求 vs 上游调用尝试、用量 vs 扣费、缺失 vs `0`），但有 4 处小缺口：
     - 缺少已在设计稿高频出现的 **响应提交点**、**错误帧**、**上游模型**。
     - **请求结果**（L45-47）只含四个终态、**用量状态**（L53-54）只含两态，而 `persistence.md` 把 `gateway_requests.status`（含 `in_progress`）直接等同于“请求结果”、把 `usage_status` 增加了 `pending`，口径略有出入。
     - **访问 Key** 列了 `_Avoid_: API Key`，而对外错误码使用 `invalid_api_key`，建议注明“仅 OpenAI 兼容对外协议字段/错误码除外”。
     - **网关请求**（L38）写“发到 AITS 的一次 HTTP 调用”，建议限定为“发到 AITS 模型 API（如 `/v1/...`）的一次 HTTP 调用”，避免与 V1 控制台/健康检查接口混淆。
  5. **两份 ADR 写法不统一**：
     - 均缺少 `Status: Accepted` 与 `Date:` 元数据（与 `domain.md` L41 约定变更时加 `Status: Superseded by ...` 不成体系）。
     - 章节结构与中英文标题混用：ADR-0001 用了 `## Considered Options` + `## 重新评估的条件`，缺 `后果`；ADR-0002 用了 `## Consequences`，缺 `已考虑方案` 和 `重新评估条件`。
     - ADR-0002 L8 写了阶段性进度事实（“没有评审过 PostgreSQL 相关的设计”），本轮评审结束后即会过时，不宜留在永久 ADR 正文中。
- **依据**：`AGENTS.md` L11-14、L19；`docs/agents/domain.md` L14、L27-41；各文档实际行文。
- **建议**：
  1. 在 `AGENTS.md` 补一句明确 `docs/architecture/` 与 `docs/features/<feature>/spec.md` 的职责边界，并建好 `.gitignore`。
  2. 正式规格落地后，将错误码、验收时限统一以 `docs/features/request-relay/spec.md` 为单一事实源，`runtime.md` 与 `persistence.md` 仅链接引用；统一标注体系。
  3. 修正 `progress.md` L8/L17 链接，清理 `issue-tracker.md` L46 本机耦合表述（改为“当前未启用 `triage` 分类标签，如后续启用再补 `triage-labels.md`”）。
  4. 按上述 4 点微调 `GLOSSARY.md`；给两份 ADR 统一中文模板并补 `Status`、`Date`、`已考虑方案`、`后果与代价`、`重新评估条件`，将 ADR-0002 L8 改写为截至决策时的背景或移入 `progress.md`。

---

## 三、待决策（需要项目负责人在几个方案之间取舍）

### D1. 数据访问层选型：GORM + pgx vs `pgx/v5` + `sqlc`【与设计稿存在明确分歧】

- **位置**：`docs/architecture/persistence.md`「访问层与迁移」（L110-112）
- **问题**：设计稿推荐方案 A（GORM + pgx），理由是“与项目现有的 Go 约定一致”，同时又规定“不使用 `AutoMigrate`，条件更新和事务内写入用显式 SQL”。但仓内目前没有任何 Go 代码或约定记录，且在禁用 AutoMigrate + 核心路径手写 SQL 的前提下，引入 GORM 收益极小、坑点明显。
- **依据**：
  - GORM 官方行为（`gorm.io/docs/update.html`）：`Updates(struct)` 默认跳过 Go 零值（`0`、`false`、`""`），而 M01 核心验收点正是严格区分 Token 的 `NULL` 与 `0`，极易在无意更新时踩坑（需额外靠指针/`Select`/`map` 防范）。
  - `sqlc` + `pgx/v5` 直接基于迁移 SQL 生成强类型 Go 查询代码，编译期检查字段与类型，原生对接 `pgxpool` 与 `jsonb`/`TIMESTAMPTZ`/`NULL` vs `0`，零隐式 SQL 魔法，对多 AI 工具协作尤其友好。
- **建议**：**推荐改选方案 B（`pgx/v5` + `sqlc`）**。除非项目负责人确有仓外既成的公司/个人 GORM 脚手架要复用（且将在仓内补文档说明并写死指针/`0` vs `NULL` 单测规范），否则不建议为了兼容不存在的“现有约定”引入 GORM。

### D2. 数据库迁移工具：`goose` vs `golang-migrate`

- **位置**：`docs/architecture/persistence.md`「访问层与迁移」（L113）
- **问题**：在 `goose` 与 `golang-migrate` 之间择一。
- **依据**：`pressly/goose` v3+ 支持单文件 `-- +goose Up/Down`、原生极简 `embed.FS` 集成（可直接编进 `aits migrate up`，让 `migrate` 服务复用 `gateway` 镜像）、已支持 PostgreSQL advisory lock，且不会像 `golang-migrate` 那样在迁移失败后留下阻塞性的 `dirty` 标记必须人工执行 `force` 解锁。
- **建议**：**同意设计稿推荐，选 `goose`**，并约定内嵌为 `aits migrate up` 子命令，由一次性 `migrate` 容器执行。

### D3. 访问 Key 摘要算法：纯 SHA-256 vs HMAC-SHA256（带服务端 pepper）

- **位置**：`docs/architecture/persistence.md`「`access_keys` 访问 Key」（L24、L29）
- **问题**：设计稿将“是否加服务端密钥做 HMAC”留作待拍板。
- **依据**：密码学常识（标准原理）：当访问 Key 本身由 `crypto/rand` 生成且具备 >= 256-bit 随机熵时，纯 SHA-256 已抗离线暴力破解/彩虹表；加独立于数据库的 pepper 做 HMAC-SHA256 可在仅数据库快照泄露时增加一层纵深防御，但会引入 pepper 托管与未来轮换成本（需 `digest_version` 字段）。
- **建议**：若优先保持 M01/V1 运维简洁，**选高熵（>= 256-bit 随机）Key + 纯 SHA-256 即可**（但须在规格中写死随机熵与生成方式）；若预期进入严格合规企业环境，可现在就采用 HMAC-SHA256（`AITS_KEY_PEPPER` 走 `.env`）并预留 `digest_version SMALLINT NOT NULL DEFAULT 1`。

### D4. 错误体附带 `x-request-id`、上游 400/422 脱敏、`Retry-After` 与 `x-should-retry`

- **位置**：`.scratch/request-relay/spec-notes.md`「待拍板 #2、#4、#5」（L56、L58-59）
- **问题**：四个对外响应细节待拍板。
- **依据**：
  - `openai==3.66.0` `openai/_exceptions.py:78-112` 与 `openai/_streaming.py:104-108`：流内 `APIError` 不含 `request_id` 属性，调用方通常只打印 `err.message`。
  - `openai/_base_client.py:869-895, 917-920, 933-951, 969-971`：SDK 优先解析 `retry-after-ms` / `retry-after`（上限 `MAX_RETRY_AFTER_DELAY = 120s`，超时上限直接放弃重试且优先于 `x-should-retry`），并默认对所有 `>= 500`（含 `504`）重试 2 次，精准遵从 `x-should-retry: "false"`。
- **建议**：
  1. **`message` 附带 `x-request-id`**：**建议开启**（尤其解决流内 `APIError` 缺少 `request_id` 的排障盲区，无敏感信息风险）。
  2. **上游 400（及 422）消息**：**同意 M01 透传状态码 + 通用脱敏文案附 `x-request-id`**，服务端日志保留脱敏摘要，V1 再做安全白名单错误码透传。
  3. **`Retry-After`**：**建议对上游 429 的合法 `Retry-After` 做格式校验与合理上限清洗（如 1-120 秒合法整数）后透传**，不盲传原始畸形头，并在场景 6 中明确断言。
  4. **`x-should-retry: false`**：**建议对上游超时（`504`）返回 `x-should-retry: false`** 防止 SDK 重试高代价慢请求；对 `429/502/503` 不强加 `false`（且默认重试验收用例改用 `429` 或 `502` 触发）。

### D5. 流式用量参数 `stream_options.include_usage`：M01 仅透传 vs 按上游配置自动注入

- **位置**：`.scratch/request-relay/spec-notes.md`「待拍板 #6」（L60）与「场景矩阵 #2」（L35）
- **问题**：M01 建议仅由验收脚本显式传 `include_usage`、网关透传；但 V1 的 WorkBuddy 等客户端可能不传该参数，且并非所有兼容上游都支持 `stream_options`（推断）。
- **依据**：`docs/roadmap.md` L16、L25；且网关因模型映射已必须局部改写请求体 JSON。
- **建议**：**有条件同意 M01 先仅透传**（降低 M01 范围膨胀），但同时满足两项前置要求：① 请求体处理采用保留未知字段的局部 JSON 改写、SSE 转发采用按事件帧流式解析（为 V1 按上游配置开关 `inject_stream_usage` 零返工铺路）；② 调整场景 2 说明——不要把“假上游收到脚本自己传的 `include_usage=true`”误当成网关主动注入能力，明确其仅验证透传未破坏字段。

### D6. 重复用量分片取值、三项验收时限及其他待拍板项逐条表态汇总

为便于项目负责人逐项拍板，下表汇总设计稿中**全部** `【建议】` 与 `【待拍板】` 条目的评审意见：

| 位置 | 条目 | 态度 | 简要理由与补充 |
| --- | --- | --- | --- |
| `runtime.md` L29 | M01 端到端验收经过 Nginx | **同意** | 必须端到端实测缓冲、断连、日志对齐与超时分层 |
| `runtime.md` L31 | `postgres` 不暴露宿主机端口 | **同意** | 安全且免端口冲突，调试用 `docker compose exec` 足够 |
| `runtime.md` L32 | `migrate` 作为一次性服务完成后退出 | **有条件同意** | 建议复用 `gateway` 镜像跑 `aits migrate up`，并处理 B6 重启竞态 |
| `runtime.md` L33-36 | `fake-upstream` 服务形态 + `acceptance` profile + 默认网络 | **有条件同意** | 须明确 `acceptance` profile 用环境变量覆盖上游地址，避免污染 YAML |
| `runtime.md` L41-42 | YAML 非敏感配置 + `.env` 密钥 + 单模型单上游（只记名称） | **有条件同意** | **须补充**：真实上游 `base_url` 走 `.env`（B5），YAML 采用列表/映射结构防 V1 返工（S4） |
| `runtime.md` L47-48 | 测试访问 Key 用管理子命令签发，不启动自动写入 | **同意** | 真实检验重启持久化且与 V1 演进一致；建议加 `--json` 输出（S3） |
| `runtime.md` L52-59 | Nginx 流式代理配置要点 | **有条件同意** | 补显式 `upstream { keepalive }`、`client_max_body_size` 具体值、413/50x JSON 错误页与保活透传（B2、S2） |
| `runtime.md` L67-78 | 超时分层与验收缩短到秒级 | **不同意原表拆分，同意秒级验收** | 原表 L72/L74 矛盾，按 B2 重分为四层并补 `IdleTimeout`/`stream_max_duration`（B2、S1） |
| `runtime.md` L82-87 | 健康检查与启动顺序 | **有条件同意** | 补 `pg_isready -U -d`、`aits healthcheck` 及 `restart: true` 依赖顺序（B6、S3） |
| `runtime.md` L92-95 | PG 命名卷 + 两种重启验收 + `SIGTERM` 排空 | **有条件同意** | 明确 `SIGTERM` 超时强停记 `failed/gateway_interrupted` 及 `stop_grace_period` 余量（B6、S3） |
| `runtime.md` L100 | 按 `x-request-id` 查验用管理子命令 `aits request show` | **同意** | M01 避免暴露无鉴权内部 HTTP 接口最干净；建议加 `--wait 2s`（S3） |
| `runtime.md` L105 | 多阶段构建 + 锁定官方镜像主版本 | **部分不同意** | PG 锁主版本（如 `postgres:18`）同意；**Nginx 不能只锁 `nginx:1`**，须锁稳定次版本如 `nginx:1.30-alpine`（S2） |
| `persistence.md` L16-66 | 三张表结构 + 用量作为 `upstream_attempts` 字段 | **有条件同意** | 同意三表及内联用量（天然保证最多一份）；须补列类型、索引、`endpoint`、`key_prefix` 规则与 `usage: null` 判定（B4、S4） |
| `persistence.md` L78-94 | 状态枚举 | **有条件同意** | `upstream_attempts.outcome` 补 `gateway_interrupted`；与术语表对齐 `in_progress`/`pending`（B4、S5） |
| `persistence.md` L98-106 | 写入时机（含**写库失败不转发直接 503**、终态独立上下文、启动清扫） | **同意核心策略，须补边界** | 同意 fail-closed 返回 503；须补鉴权查库失败 503、终态写库短重试、启动清扫同步更新 `upstream_attempts` 及多实例演进开关（B4、S4） |
| `persistence.md` L112 | 访问层选 GORM + pgx | **不同意** | 建议改选 `pgx/v5` + `sqlc`（见 D1） |
| `persistence.md` L113 | 迁移工具选 `goose` | **同意** | 见 D2 |
| `persistence.md` L118-126 | 数据保留与隐私 + 查验输出字段 | **同意** | 补充 `usage_detail` 体积防卫，并在查验输出中核对 `usage_status` 绝不为 `pending` |
| `spec-notes.md` L23-26 | `max_retries=0`、四层断言、消息内嵌场景指令、Go 防重试重定向 | **有条件同意** | 补 `req.GetBody = nil`、301-303 禁跟、场景 18 改复用连接、修正“原样转发”与 `model` 改写矛盾（B1、B5） |
| `spec-notes.md` L55 | 响应提交点（收到上游 2xx 响应头后提交） | **部分不同意** | 仅同意用于**流式**（且须校验 `Content-Type: text/event-stream`）；**非流式**须读完响应体后再提交（B3） |
| `spec-notes.md` L56 | OpenAI 错误体 + 无 `event:` 错误帧 + 不再发 `[DONE]` | **同意** | 须明确写错误帧后 Flush + 正常结束 HTTP 响应体（严禁强断 TCP），建议 `message` 附带 `x-request-id`（B3、D4） |
| `spec-notes.md` L57 | 错误映射表 | **有条件同意** | 现有条目合理，须补齐已撤销 Key、上游 404/408/422/3xx、413 及完整 `error_code`/`type` 映射表（B4） |
| `spec-notes.md` L58-60 | 上游 400 脱敏、`Retry-After`/`x-should-retry`、`include_usage` | **详见 D4、D5** | 见上 |
| `spec-notes.md` L61 | 重复用量分片取最后一份 | **同意** | 兼容重复相同与累计递增；须明确忽略 `"usage": null` 与空对象，且不让后到的空值覆盖前值（B4） |
| `spec-notes.md` L62 | 时限建议值：首段 `500ms` / 取消 `1s` / 终态 `2s` | **同意作为初值，须定测法** | 量级合理；须规定热身消除冷启动抖动、首段场景停顿 >= 3s、取消场景覆盖静默等待期、明确 2s 计时起点并建议 `aits request show --wait` 避免 `exec` 抖动（B7、S3） |

---

## 四、事实核对清单（含一手来源与“推断”甄别）

| 位置 | 设计稿陈述 | 核对结论 | 一手来源 / 核对细节 |
| --- | --- | --- | --- |
| `spec-notes.md` L13, L15 | `openai-python 3.66.0` 默认 `max_retries=2`，遇到 408/409/429/5xx 和连接错误自动重试，遵从 `x-should-retry` | **部分准确（遗漏 2 点）** | PyPI `openai==3.66.0` 存在；`openai/_constants.py:8` (`DEFAULT_MAX_RETRIES = 2`)；`openai/_base_client.py:943-971, 1215-1228` 确认 408/409/429/`>=500`/连接错误与 `x-should-retry`（精确小写 `"true"`/`"false"`）。**遗漏**：① `timeout_exceptions()` 同样自动重试（`_base_client.py:1198-1208`）；② `retry-after-ms`/`retry-after` 超过 `MAX_RETRY_AFTER_DELAY = 120s`（`_constants.py:15`）会**先于 `x-should-retry`** 直接拒绝重试（`_base_client.py:933-940`）。另注：3.66.0 底层为 `httpx2`，且 `_idempotency_header` 默认 `None`（`_base_client.py:470`），测试场景 18 须手动通过 `extra_headers` 发送 `Idempotency-Key`。 |
| `spec-notes.md` L16 | 非流式 `completion._request_id` 与 HTTP 错误 `request_id` 取自 `x-request-id`；流内 `APIError` 无此字段，从 `stream.response.headers` 读 | **准确** | `openai/_response.py:278,329` + `_models.py:154,885-886`（`_request_id`）；`_exceptions.py:129,135`（`APIStatusError.request_id`）；`_streaming.py:29,41,104-108` + `_exceptions.py:78-112`（流内抛基类 `APIError` 无 `request_id`，`Stream.response` 暴露 `httpx2.Response`）。 |
| `spec-notes.md` L17 | Chat Completions 默认 `legacy` 流模式；含 `error` 字段的 `data:` 行均抛 `APIError`（无论是否带 `event: error`）；收到 `[DONE]` 正常结束 | **准确（隐含 2 处边界）** | `openai/_models.py:986`（`stream_mode = "legacy"`）、`completions.py:1611-1667` 未覆写、`_streaming.py:68,72-73,76,94-108` 核实完全一致。**补充边界**：① `data:` 非合法 JSON 时 `sse.json()` 抛 `json.JSONDecodeError` 而非 `APIError`；② 未收到 `[DONE]` 正常 HTTP 结束时循环静默退出不报错。 |
| `spec-notes.md` L24 | Go HTTP 客户端带 `Idempotency-Key`/`X-Idempotency-Key` 时可能在连接错误后重发 POST；默认跟随 307/308 | **不完整（漏 HTTP/2、复用连接前提与 301-303）** | Go `1.23.12` `src/net/http/request.go:941-947, 1543-1557`；`transport.go:756-801`（HTTP/1.1 仅在 `pc.isReused()==true` 时重试，新建连接不重试！）；`h2_bundle.go:7789-7833`（HTTP/2 只要 `req.GetBody != nil`，无需 `Idempotency-Key` 也会在 `GOAWAY`/`REFUSED_STREAM` 等错误后重发 POST）；`client.go:510-538`（默认还跟随 `301/302/303` 将 POST 转为 GET）。 |
| `runtime.md` L54 | `proxy_http_version 1.1` + 清空 `Connection` 保持到网关长连接 | **依版本而不完整** | Nginx 官方文档 `ngx_http_proxy_module.html#proxy_http_version` 与 `ngx_http_upstream_module.html#keepalive`：1.29.7 起才默认启用 `keepalive 32 local` 与 HTTP/1.1；1.29.7 之前（如 1.28）缺少 `upstream { keepalive N; }` 不会复用长连接。 |
| `runtime.md` L55 | `proxy_buffering off`、`proxy_cache off`、关 `gzip`，网关返回 `X-Accel-Buffering: no` | **准确** | Nginx 官方文档 `ngx_http_proxy_module.html#proxy_buffering`、`#proxy_cache`。 |
| `runtime.md` L56, L61 | `proxy_ignore_client_abort` 默认 `off`，客户端断开后 Nginx 关网关连接；整条链路含 Docker Desktop 标为【待验证】 | **Nginx 内准确；整链依赖额外条件（标待验证恰当）** | Nginx `src/http/ngx_http_upstream.c:655-667, 1466-1515, 3348-3367`：Linux `epoll`（`EPOLLRDHUP`）+ HTTP/1.1 且 `proxy_buffering off` 下，客户端断开确实关闭上游连接（注：第 1409-1413 行 HTTP/2 下游不走此路径）。但 Go 侧须读完 `r.Body` 到 EOF 才启动 `startBackgroundRead`（Go `src/net/http/server.go:675-690, 2078-2082`），且 Docker Desktop 端口转发行为仍须实测。 |
| `runtime.md` L57, L75 | `proxy_read_timeout` 为 Nginx 两次读到网关数据的最长间隔 | **L75 准确，L57 表述略宽泛** | `ngx_http_proxy_module.html#proxy_read_timeout`（默认 `60s`，仅计两次连续读间隔，非整响应总时长）。 |
| `runtime.md` L76 | Go `http.Server` 设 `ReadHeaderTimeout`，`WriteTimeout` 为 0 或远大于最长流时长 | **准确（漏 `IdleTimeout`）** | Go `src/net/http/server.go:2918-2931`；若 `ReadTimeout` 与 `IdleTimeout` 均为 0，空闲 keep-alive 连接永不超时。 |
| `runtime.md` L85-86, L93 | 隐含假设 `docker compose restart` 遵守 `depends_on` 的健康检查与迁移顺序 | **与源码不符（错误推断）** | `docker/compose` `pkg/compose/restart.go:39, 79-87`（本机 v5.4.0）：未设 `restart: true` 的 `depends_on` 会在 `restart` 计划中被删除。 |
| `runtime.md` L92 | Docker Desktop 宿主目录共享有性能开销和权限问题 | **合理工程经验（无仓内/一手实测来源，属推断）** | 在 macOS Docker Desktop + PostgreSQL 上使用命名卷确为常见推荐，但文档未给实测依据，应标明经验原则。 |
| `persistence.md` L62 | 上游 `usage` 原样存 `jsonb`，“只有计数，没有正文” | **对标准 OpenAI 成立，对第三方上游属推断** | `openai/types/completion_usage.py:10-60` 确为计数结构，但第三方兼容上游无协议强约束，需设体积上限防卫。 |
| `persistence.md` L102 | Go `context.WithoutCancel` 加独立超时用于终态写库 | **准确** | Go `src/context/context.go:571`（Go 1.21+ 引入，不继承父 cancel 与 deadline）。 |
| `persistence.md` L112 | “方案 A 是 GORM 搭配 pgx 驱动，与项目现有的 Go 约定一致” | **仓内无依据（未落盘的外部推断/假设）** | 全仓尚无任何 Go 代码、规范或 ADR 提及 GORM。 |

---

## 五、与设计稿推荐方案的分歧汇总

1. **数据访问层选型（`persistence.md` L112）**
   - **设计稿推荐**：方案 A（GORM + pgx，但禁 `AutoMigrate`、核心写入用显式 SQL）。
   - **本评审立场**：**反对 GORM，强烈建议改选方案 B（`pgx/v5` + `sqlc`）**。仓内并无“现有 Go 约定”；既已禁用 `AutoMigrate` 并手写显式 SQL，GORM 反而带来零值跳过（`0` vs `NULL` 踩坑风险）与多余抽象层，而 `sqlc` + `pgx/v5` 编译期强类型检查、原生适配 PostgreSQL 特性，更适合 M01 的 3 张表与 AI 协作开发。
2. **响应提交点适用范围（`spec-notes.md` L55）**
   - **设计稿推荐**：笼统建议“收到上游 2xx 响应头后，再向客户端发送 200 和 `x-request-id`”。
   - **本评审立场**：**仅同意用于流式请求（且须校验 `Content-Type: text/event-stream`）；反对用于非流式请求**。非流式请求必须读完上游完整响应体后再提交 200，否则读体断流/超时无法返回干净的 502/504 且拿不到用量。
3. **Go 防自动重试与场景 18 测法（`spec-notes.md` L24、L51）**
   - **设计稿推荐**：不转发 `Idempotency-Key` / `X-Idempotency-Key` 并关闭重定向；场景 18 接受连接后立即重置。
   - **本评审立场**：**不够充分且场景 18 会假通过**。必须同时显式置 `req.GetBody = nil`（才能封堵 HTTP/2 无需幂等头的自动重发）并禁用全部 3xx（含 301-303）；场景 18 必须改在**复用的 keep-alive 空闲连接**上触发重置。
4. **超时分层定义（`runtime.md` L69-76）**
   - **设计稿推荐**：将“上游响应头超时”与“非流式整体时限”并列，却又注明非流式响应头超时等同整体时限、整体时限大于响应头超时。
   - **本评审立场**：**反对原表自相矛盾的划分**，建议拆为建连超时、流式响应头超时、流空闲超时、非流式整体时限四项（并补 `stream_max_duration`、`http.Server.IdleTimeout` 与 SSE 注释行透传 Flush 约束）。
5. **Nginx 镜像版本锁定与长连接配置（`runtime.md` L54、L105）**
   - **设计稿推荐**：Nginx 锁定主版本标签，且只写 `proxy_http_version 1.1` + 清空 `Connection`。
   - **本评审立场**：**反对 Nginx 只锁主版本 `nginx:1`**（会随 mainline 漂移），建议锁定稳定次版本（如 `nginx:1.30-alpine`）并显式配置 `upstream { keepalive 32; }` 及 `/v1/` 的 JSON 错误页。
6. **错误体 `message` 附带 `x-request-id`、`Retry-After` 与 `x-should-retry`（`spec-notes.md` L56、L59）**
   - **设计稿状态**：待定（未给倾向）。
   - **本评审明确建议**：`message` 附带 `x-request-id`；上游 429 的 `Retry-After` 经格式与 1-120s 上限清洗后透传；上游超时 `504` 返回 `x-should-retry: false`。
