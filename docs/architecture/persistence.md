# PostgreSQL 持久化

> 状态：M01 的设计已于 2026-12-11 随 [request-relay 规格](../features/request-relay/spec.md#已确认的决定)审阅确认，正在分任务实施，进展见[当前进度](../progress.md)。本文按主题持续维护，V1 的账户、试用开通和用量上限等数据在后续里程碑增补到本文。业务要求以[路线图](../roadmap.md)为准，运行拓扑见[运行环境](runtime.md)，转发实现见[转发链路](relay.md)。状态标注约定见 [AGENTS.md](../../AGENTS.md)。

## 已确认的前提

- PostgreSQL 从 M01 起用于持久化（[ADR-0002](../adr/0002-postgresql-from-m01.md)），数据访问层使用 GORM（[ADR-0003](../adr/0003-gorm-data-access.md)）。
- M01 的持久化与用量要求见[路线图 M01](../roadmap.md#m01--单上游请求转发)，包括重启后可查、每次上游调用尝试最多一份用量、区分缺失与真实的 `0`，以及转发前被拦截的请求只记请求结果。
- 【已确认】网关进程被强行终止时，已经收到但还没写入数据库的用量会丢失，M01 接受这一代价，不引入持久化的写库队列。正常停止时已收到的用量照常入库。

本文的网关请求、上游调用尝试、用量和用量状态等术语，以[术语表](../../GLOSSARY.md)为准。

## 数据模型（M01）

**【已确认】** 三张表。字段名使用下划线命名，状态值使用英文枚举，中文只作展示映射。主键统一用 `BIGINT GENERATED ALWAYS AS IDENTITY`，时间统一用 `TIMESTAMPTZ`，状态列加 `CHECK` 约束限定取值。外键都是 `ON DELETE RESTRICT`，M01 不删除任何记录。

### `access_keys` 访问 Key

| 字段 | 类型与约束 | 说明 |
| --- | --- | --- |
| `id` | 主键 | |
| `key_prefix` | `TEXT NOT NULL` | 展示用前缀，不要求唯一 |
| `key_digest` | `BYTEA NOT NULL UNIQUE`，`CHECK (octet_length(key_digest) = 32)` | 明文的 SHA-256 摘要 |
| `name` | `TEXT NOT NULL` | 备注名 |
| `status` | `TEXT NOT NULL` | `active` 可用、`revoked` 已撤销 |
| `created_at` | `TIMESTAMPTZ NOT NULL` | 创建时间 |
| `revoked_at` | `TIMESTAMPTZ NULL` | 撤销时间。`CHECK`：`status = 'revoked'` 时不为空，否则为空 |

- **【已确认】** 摘要使用 SHA-256，不加服务端密钥。前提是 Key 的随机部分不少于 256 位，由 `crypto/rand` 生成。高熵随机 Key 无法靠离线穷举还原，不需要 bcrypt 这类慢哈希，也就不会拖慢每次鉴权。
- **【已确认】** Key 格式为 `aits_<8 位 base62 展示段>_<43 位 base62 随机体>`。随机体单独提供不少于 256 位的熵，展示段另外随机生成，只用于在列表中区分不同的 Key，不计入安全强度。`key_prefix` 存 `aits_` 加展示段。
- V1 增加所属用户。M01 的测试 Key 到 V1 时归属哪个账户或直接撤销，到时再定。

### `gateway_requests` 网关请求

| 字段 | 类型与约束 | 说明 |
| --- | --- | --- |
| `id` | 主键 | |
| `request_id` | `TEXT NOT NULL UNIQUE` | AITS 的 `x-request-id`，格式为 `req_` 加 UUIDv7，在网关内生成 |
| `endpoint` | `TEXT NOT NULL` | 客户端请求的路径，不含查询串，超过 256 字符时截断。M01 正常转发的只有 `/v1/chat/completions`；路径不存在或方法不对而被拦截时，记录实际请求的路径。以后增加接口时无需回填 |
| `access_key_id` | `BIGINT NULL`，外键 | 鉴权失败时为空 |
| `model` | `TEXT NULL` | 客户端请求的对外模型名，解析失败时为空。PostgreSQL 文本不能保存 NUL，记录时替换为 U+FFFD，模型匹配使用原值 |
| `is_stream` | `BOOLEAN NULL` | 是否流式，请求体解析失败时为空 |
| `status` | `TEXT NOT NULL` | 见状态枚举 |
| `error_code` | `TEXT NULL` | 失败、取消或拦截的原因，见状态枚举 |
| `http_status` | `SMALLINT NULL` | AITS 提交给客户端的状态码，只表示网关提交了什么，不代表客户端完整收到。流开始后才出错时仍是 `200`；提交前客户端就取消时为空 |
| `started_at` | `TIMESTAMPTZ NOT NULL` | 开始时间 |
| `finished_at` | `TIMESTAMPTZ NULL` | 结束时间。`CHECK`：处理中时为空，终态时不为空 |

AITS 始终自己生成 `x-request-id`，不采用客户端传入的值，避免冲突和伪造。V1 建议把所属用户冗余到这张表，便于按用户查询历史和统计用量上限。

### `upstream_attempts` 上游调用尝试

| 字段 | 类型与约束 | 说明 |
| --- | --- | --- |
| `id` | 主键 | |
| `gateway_request_id` | `BIGINT NOT NULL`，外键 | 关联 `gateway_requests.id` |
| `attempt_no` | `SMALLINT NOT NULL`，M01 加 `CHECK (attempt_no = 1)` | 第几次上游调用尝试，与 `gateway_request_id` 组成唯一约束。以后支持重试时用迁移放宽检查 |
| `upstream_name` | `TEXT NOT NULL` | 配置中的上游名称，不记录地址 |
| `upstream_model` | `TEXT NOT NULL` | 实际发给上游的模型名 |
| `upstream_request_id` | `TEXT NULL`，最长 256 字符 | 上游返回的请求标识，便于对账，超长时截断。取值见[响应头处理](relay.md#请求头)，不列入本地查验输出 |
| `status_code` | `SMALLINT NULL` | 上游返回的 HTTP 状态码，未收到响应时为空 |
| `outcome` | `TEXT NOT NULL` | 见状态枚举 |
| `started_at`、`response_header_at`、`first_event_at`、`finished_at` | `TIMESTAMPTZ`，除 `started_at` 外可空 | `started_at` 是记录创建时间。`response_header_at` 在收到上游响应头后记录。`first_event_at` 在准备写出首个正常数据事件时记录，排除独立注释和 `[DONE]`，不表示客户端已收到首段 |
| `usage_status` | `TEXT NOT NULL` | 见状态枚举 |
| `prompt_tokens`、`completion_tokens`、`total_tokens` | `BIGINT NULL`，`CHECK (>= 0)` | 上游报告的数值。`NULL` 表示未报告，`0` 表示上游报告为 0 |
| `usage_detail` | `JSONB NULL` | 最后一份有效用量中允许保存的数值细项，过滤与空明细处理见[用量提取规则](#用量提取规则) |
| `usage_chunk_count` | `INTEGER NOT NULL DEFAULT 0`，`CHECK (>= 0)` | 收到的有效用量份数，用于核对重复分片。计数到上限后不再增加 |

**【已确认】** 跨字段的检查约束：`usage_status = 'pending'` 当且仅当 `outcome = 'in_progress'`；`usage_status = 'missing'` 时三项 Token 都为空、`usage_detail` 为空、`usage_chunk_count = 0`；`outcome` 为终态时 `finished_at` 不为空。

用量直接作为上游调用尝试的字段，一次上游调用尝试只有一行，“最多一份用量”由表结构保证。以后的扣费另建账目，不复用这张表。

### 索引

唯一约束会自动建立唯一索引，不再重复创建。另外需要：

- `gateway_requests (access_key_id, started_at DESC)`，用于按 Key 查询近期请求。
- `gateway_requests (started_at) WHERE status = 'in_progress'` 部分索引，用于启动清扫。
- 按 `x-request-id` 查验走 `request_id` 的唯一索引，再按 `gateway_request_id` 走 `upstream_attempts` 的唯一索引。

### 路线图规则的落实方式

| 路线图规则 | 数据层落实 |
| --- | --- |
| 转发前被拦截的请求只记请求结果 | `gateway_requests.status = rejected`，不写上游调用尝试 |
| 一次上游调用尝试最多一份用量 | 用量是上游调用尝试行的字段，终态只更新一次 |
| 区分缺失与真实的 `0` | `usage_status` 加上 Token 字段的 `NULL` 与 `0`。GORM 映射用指针类型，见 [AGENTS.md 技术约定](../../AGENTS.md#技术约定) |
| 单次上游尝试 | M01 用 `CHECK (attempt_no = 1)` 加唯一约束保证；验收另外观察假上游只收到一次调用 |

## 状态枚举

**【已确认】**

`gateway_requests.status`：`in_progress` 是处理中的过渡值，其余四个终态即[术语表](../../GLOSSARY.md)中的请求结果。

| 值 | 中文 | 含义 |
| --- | --- | --- |
| `in_progress` | 处理中 | 已开始转发，尚未结束 |
| `succeeded` | 成功 | 网关完整写出了响应：流式写到 `[DONE]`，非流式写完响应体。不代表客户端一定完整收到 |
| `failed` | 失败 | 上游错误、超时、断流、网关内部错误或网关中断 |
| `cancelled` | 已取消 | 客户端主动断开，或客户端接收过慢导致写出超时 |
| `rejected` | 已拦截 | 转发前拦截，例如 Key 无效或模型未开放 |

`upstream_attempts.outcome`：

| 值 | 含义 |
| --- | --- |
| `in_progress` | 进行中 |
| `completed` | 正常结束 |
| `http_error` | 上游返回非 2xx，包括 3xx 和 408，原状态码记在 `status_code` |
| `invalid_response` | 上游响应不符合协议，例如流式请求返回的不是 SSE、事件不是合法 JSON 或超过大小上限【已确认】 |
| `timeout` | 网关自己的期限到期 |
| `connection_error` | 连接失败、被重置，或非流式响应体读取中断 |
| `stream_interrupted` | 流被截断，或上游在流内发出错误事件 |
| `cancelled` | 客户端断开或写出超时，网关取消了上游调用 |
| `internal_error` | 网关内部错误，上游调用没有发出或被网关中止 |
| `gateway_interrupted` | 网关停止或异常退出时调用仍在进行 |

上游已经正常结束（流式收到 `[DONE]`、非流式读完并通过检查）之后，写给客户端时才失败的，上游调用尝试仍记 `completed`，用量照常记录；失败只体现在网关请求上。各种结束原因的完整对应关系见[规格的结束原因与终态](../features/request-relay/spec.md#结束原因与终态)。

`upstream_attempts.usage_status`：`pending` 是调用进行中的过渡值；终态只能是 `upstream_reported`（上游已报告）或 `missing`（没有收到有效用量），**任何终态都不能停留在 `pending`**。估算用量以后引入时再增加 `estimated`，M01 不用。

`gateway_requests.error_code`：网关向客户端发送了 AITS 错误时，与客户端看到的 `error.code` 一致，完整列表以[规格的错误映射](../features/request-relay/spec.md#网关返回的错误)为准。客户端没有收到错误时，记录内部原因：`client_cancelled`（客户端断开）、`client_write_timeout`（写出超时）、`gateway_interrupted`（网关停止或异常退出）。

## 用量提取规则

**【已确认】** 流式和非流式使用同一套规则：

- **有效的单项。** `prompt_tokens`、`completion_tokens`、`total_tokens` 必须是 JSON 整数（没有小数和指数部分），取值在 0 到 2^63−1 之间。负数、字符串、浮点数、越界值和 `null` 都视为该项缺失。
- **有效的一份用量。** `usage` 是对象，且三项中至少一项有效。`usage` 为 `null`、空对象或三项都无效时忽略。开启 `include_usage` 后，除最后一个分片外，每个分片都带 `"usage": null`（依据：openai-python 3.66.0 `types/chat/chat_completion_chunk.py` 的字段说明；兼容上游的实际行为仍【待验证】）。同一对象里的重复属性，以 JSON 解码后的结果为准。
- **取最后一份有效用量。** 每份有效用量都让 `usage_chunk_count` 加一。最终取值整体采用最后一份有效用量：其中缺失的项写 `NULL`，不从更早的分片补，也不自行相加推算。后到的无效对象不覆盖已有的有效值。
- **用量状态。** 只要收到过至少一份有效用量，终态就记 `upstream_reported`，不论请求成功、失败还是被取消；否则记 `missing`。
- **用量明细。** [A1](../features/request-relay/spec.md#a-正常与用量) 的白名单限定两个父对象，分别是 `prompt_tokens_details` 和 `completion_tokens_details`。只保留最后一份有效用量中这两个对象的直接子项，值必须是非负整数。保留原有层级和真实的 `0`，丢弃其他父对象、嵌套对象、数组和非整数值。保存后的对象超过 16 KiB 时置空并记警告日志。
- **【已确认】空明细。** 过滤后省略没有有效子项的父对象。两个父对象都没有可保留的项时，`usage_detail` 写入 SQL `NULL`，[查验命令](#查验输出)保留该字段并输出 JSON `null`。明细为空不影响三项 Token 数、`usage_status` 和 `usage_chunk_count` 的判定。见[项目负责人 2026-12-13 的确认记录](../progress.md#空明细的表示)。
- **【待验证】** 公司网关的流式用量是只发一次、累计上报还是分次上报，需要联调确认。取最后一份适用于只发一次和累计上报；如果实际是分次的增量，再按上游能力调整统计方式。

## 写入时机

**截至任务 05。** [store](../../backend/internal/store/requests.go)已经实现拒绝记录、双表预写、一次终态事务和单条 SQL 快照查验。终态先更新尝试，再更新请求，任一步未命中恰好一行都回滚。[收尾入口](../../backend/internal/relay/finish.go)给这次事务独立预算，失败记 ERROR。下文第 4 条的重试、提交结果不明时的读回和故障验收属于[任务 11](../features/request-relay/issues/11-db-faults-and-final-write.md)，第 7 条的排空超时处理属于[任务 12](../features/request-relay/issues/12-restart-and-shutdown.md)。

[启动清扫](../../backend/internal/store/store.go)在同一条 SQL 中比较清扫的请求数、尝试数与更新前全部在途尝试数。数量不一致时回滚并拒绝启动，包括请求已结束而尝试仍在处理的情形。

**【已确认】**

1. **鉴权查库失败。** 数据库不可用或查询超过 `db_op_timeout` 时返回 503 `service_unavailable`，不能误报为 401。这种情况写不了记录，只记结构化错误日志。
2. **转发前拦截。** 路由、方法、媒体类型、鉴权或参数校验不通过时，写一行 `rejected` 的网关请求，不写上游调用尝试。这次写库失败时，仍返回原来的 4xx，并记结构化错误日志，因为请求没有转发，不涉及用量。
3. **开始转发前。** 在同一事务中写入 `in_progress` 的网关请求和上游调用尝试。**写入失败就返回 503，不调用上游**，不能记录的调用不转发。事务确定回滚时没有记录；提交结果不明时可能留下一条处理中的记录，由启动清扫处理。所以这类故障只断言“上游没有被调用”，不断言“没有记录”。上游调用尝试的记录在发出请求前创建，记录存在不代表请求已到达上游。
4. **结束时。** 结束原因确定后（见[转发链路](relay.md#超时与期限)），在同一事务中更新上游调用尝试的结果、用量和网关请求的终态。两条更新都带条件 `status = 'in_progress'`（上游调用尝试为 `outcome = 'in_progress'`），已经是终态的记录不会被覆盖，也不会重复计入用量。这次写库使用与客户端连接解绑的上下文，在 `final_write_budget`（建议 500 毫秒）内完成，首次写入失败后最多再重试 2 次。每次写入的结果分三种：
   - **确定提交**：写库成功。
   - **确定未提交**：数据库明确报错、事务回滚，记录仍是处理中，可以重试。
   - **结果不明**：例如发出 COMMIT 后连接断开。上一次提交可能已生效，也可能仍在完成中，普通读回看到处理中并不能断定没有提交。做法是在预算内重试同一组条件更新：上一次提交如果仍在完成，条件更新会等它结束后重新判断条件。两条更新都没命中时按 `request_id` 用一致快照读回，已是本次写入的同一终态和用量就算成功；只命中一条时回滚，按写入失败处理并记 ERROR 日志说明数据不一致，不只补写其中一张表。读回也失败时，记录可能已是终态，也可能仍是处理中。

   预算用完仍未确定提交时，记 ERROR 日志，包含 `x-request-id`、结束原因和用量数值，不含正文。仍是处理中的记录等下次启动清扫；已经提交但网关没能确认的记录本来就是终态，清扫不会碰它。
5. **终态可查的时限。** 终态在 HTTP 响应结束前写入（见[转发链路](relay.md#流式响应)），写库成功时，响应在线路上完成的那一刻库里已是终态。2 秒的时限只在数据库可用、或只出现可在写库预算内恢复的短暂故障时成立；数据库持续不可用时不承诺，记录按第 8 条处理。计时口径见[规格](../features/request-relay/spec.md#时限的测量方法)。
6. **启动清扫。** 网关启动时、开始监听之前，在同一事务中把遗留的 `in_progress` 网关请求标为 `failed`，`error_code` 为 `gateway_interrupted`；对应的上游调用尝试 `outcome` 标为 `gateway_interrupted`，`usage_status` 标为 `missing`，并写入 `finished_at`。清扫失败时网关不就绪。清扫只适用于单实例部署：Compose 中只有一个网关容器，新进程启动时旧进程已经退出，不会误清扫别的进程正在处理的请求。清扫由配置开关控制，M01 默认开启。V1 多实例时要改成按实例标识和租约超时巡检。
7. **排空超时。** 网关停止时，排空时限内没有结束的请求被取消，结束原因为 `gateway_interrupted`，按第 4 条正常写入终态，已经收到的有效用量照常记为 `upstream_reported`。
8. **会留下处理中记录的情况。** 只有三种：进程被强行终止；转发前写库的提交结果不明（此时上游没有被调用）；终态写库用完预算仍未确定提交，且记录确实没有写成终态。三种都由下次启动清扫，用量记为 `missing`；第三种的用量数值保留在 ERROR 日志里，可以人工核对。

鉴权失败也写记录，会让无效请求刷库。M01 只在本地运行，可以接受。拦截请求的落库封装成可替换的策略，V1 公开注册前，再决定是否改为限流或抽样记录。

## 访问层与迁移

- **【已确认】** 使用 GORM，配 pgx 驱动（[ADR-0003](../adr/0003-gorm-data-access.md)）。使用规则见 [AGENTS.md 技术约定](../../AGENTS.md#技术约定)：不使用 `AutoMigrate`，可空列用指针，更新时显式指定列，`NULL` 与 `0` 的读写有测试覆盖。终态写入用显式 SQL，便于写清条件更新。
- **【已确认】** 迁移工具用 goose，版本与 Go 1.27 兼容，[go.mod](../../backend/go.mod) 锁定 v3.30.2。迁移用编号的 SQL 文件管理，与代码一起入库，嵌入网关二进制，作为 `aits migrate up` 子命令，由一次性的 `migrate` 服务执行，不在网关启动时自动迁移。
- **【已确认】** 每个迁移文件都在事务中执行，变更和版本记录一起提交或一起回滚；M01 不使用 `NO TRANSACTION` 迁移。启用 goose 的 PostgreSQL 会话锁（`lock.NewPostgresSessionLocker`），同一时间只有一个迁移进程执行。迁移失败时修正迁移文件后重新执行 `up`。
- **【已确认】** PostgreSQL 锁定主版本 18。[连接池](../../backend/internal/app/database.go)当前最多打开 8 个连接、保留 2 个空闲连接。并发下是否合适仍【待验证】。

## 数据保留与隐私

**【已确认】**

- 不保存请求和响应正文，只保存元数据和用量。用量明细只保存白名单内的数值项。
- 访问 Key 只保存摘要和前缀，上游凭据不进数据库（见[运行环境](runtime.md#配置与密钥)）。
- 日志不打印正文、完整请求头、配置内容，以及可能包含上游地址的传输错误原文。
- M01 不做过期清理。

## 查验输出

任务 02 的 `aits request show --json [--wait 2s] <x-request-id>` 输出中，网关请求字段位于顶层，`attempt_count` 为尝试次数，`attempts` 按 `attempt_no` 排列。拦截记录的尝试次数为 0，数组为空。退出码见[查验入口](runtime.md#请求查验入口)。

**【已确认】** 查验入口（见[运行环境](runtime.md#请求查验入口)）按 `x-request-id` 输出 JSON，没有值的字段显式输出 `null`：网关请求的 `status`、`error_code`、`http_status`、`endpoint`、`is_stream`、`model`、开始与结束时间、上游调用尝试次数；每次上游调用尝试的 `outcome`、`status_code`、`usage_status`、三项 Token 数、`usage_chunk_count`、`usage_detail` 和各阶段时间。

记录仍是处理中时（退出状态 3），同样输出两张表的当前快照，`status` 为 `in_progress`、`usage_status` 为 `pending`，验收据此断言“记录保持处理中”，不需要直接查询数据库。没有记录时（退出状态 2）输出 `null`。每一轮查询的两张表都来自同一个快照，不会把一次提交前后的数据拼在一起；`--wait` 轮询时每一轮取新的快照，做法见[后端代码结构与工程约定](backend.md#存储与流处理的接口)。
