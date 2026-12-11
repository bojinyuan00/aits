# PostgreSQL 持久化

> 状态：设计中，尚未实施。本文按主题持续维护，V1 的账户、试用开通和用量上限等数据在后续里程碑增补到本文。业务要求以[路线图](../roadmap.md)为准，运行拓扑见[运行环境](runtime.md)，转发实现见[转发链路](relay.md)。状态标注约定见 [AGENTS.md](../../AGENTS.md)。

## 已确认的前提

- PostgreSQL 从 M01 起用于持久化（[ADR-0002](../adr/0002-postgresql-from-m01.md)），数据访问层使用 GORM（[ADR-0003](../adr/0003-gorm-data-access.md)）。
- M01 的持久化与用量要求见[路线图 M01](../roadmap.md#m01--单上游请求转发)，包括重启后可查、每次上游调用尝试最多一份用量、区分缺失与真实的 `0`，以及转发前被拦截的请求只记请求结果。

本文的网关请求、上游调用尝试、用量和用量状态等术语，以[术语表](../../GLOSSARY.md)为准。

## 数据模型（M01）

**【建议】** 三张表。字段名使用下划线命名，状态值使用英文枚举，中文只作展示映射。主键统一用 `BIGINT GENERATED ALWAYS AS IDENTITY`，时间统一用 `TIMESTAMPTZ`，状态列加 `CHECK` 约束限定取值。

### `access_keys` 访问 Key

| 字段 | 类型与约束 | 说明 |
| --- | --- | --- |
| `id` | 主键 | |
| `key_prefix` | `TEXT NOT NULL` | 展示用前缀，不要求唯一 |
| `key_digest` | `BYTEA NOT NULL UNIQUE` | 明文的 SHA-256 摘要 |
| `name` | `TEXT NOT NULL` | 备注名 |
| `status` | `TEXT NOT NULL` | `active` 可用、`revoked` 已撤销 |
| `created_at` | `TIMESTAMPTZ NOT NULL` | 创建时间 |
| `revoked_at` | `TIMESTAMPTZ NULL` | 撤销时间 |

- **【已确认】** 摘要使用 SHA-256，不加服务端密钥。前提是 Key 的随机部分不少于 256 位，由 `crypto/rand` 生成。高熵随机 Key 无法靠离线穷举还原，不需要 bcrypt 这类慢哈希，也就不会拖慢每次鉴权。
- **【建议】** Key 格式为 `aits_<8 位随机可见段>_<高熵随机体>`。`key_prefix` 存 `aits_` 加可见段，用于在列表中区分不同的 Key。如果只截取明文的前 8 位，所有 Key 都会以相同的固定前缀开头，失去区分度。
- V1 增加所属用户。M01 的测试 Key 到 V1 时归属哪个账户或直接撤销，到时再定。

### `gateway_requests` 网关请求

| 字段 | 类型与约束 | 说明 |
| --- | --- | --- |
| `id` | 主键 | |
| `request_id` | `TEXT NOT NULL UNIQUE` | AITS 的 `x-request-id`，建议带前缀的 UUIDv7，在网关内生成 |
| `endpoint` | `TEXT NOT NULL` | 调用的接口，M01 固定为 `/v1/chat/completions`，以后增加接口时无需回填 |
| `access_key_id` | `BIGINT NULL`，外键 | 鉴权失败时为空 |
| `model` | `TEXT NULL` | 客户端请求的对外模型名，解析失败时为空 |
| `is_stream` | `BOOLEAN NULL` | 是否流式，请求体解析失败时为空 |
| `status` | `TEXT NOT NULL` | 见状态枚举 |
| `error_code` | `TEXT NULL` | 失败、取消或拦截时的错误码 |
| `http_status` | `SMALLINT NULL` | AITS 返回给客户端的状态码。流开始后才出错时仍是 `200`；提交响应前客户端就取消时为空 |
| `started_at` | `TIMESTAMPTZ NOT NULL` | 开始时间 |
| `finished_at` | `TIMESTAMPTZ NULL` | 结束时间 |

AITS 始终自己生成 `x-request-id`，不采用客户端传入的值，避免冲突和伪造。V1 建议把所属用户冗余到这张表，便于按用户查询历史和统计用量上限。

### `upstream_attempts` 上游调用尝试

| 字段 | 类型与约束 | 说明 |
| --- | --- | --- |
| `id` | 主键 | |
| `gateway_request_id` | `BIGINT NOT NULL`，外键 | 关联 `gateway_requests.id` |
| `attempt_no` | `SMALLINT NOT NULL` | 第几次上游调用尝试，M01 恒为 `1`。与 `gateway_request_id` 组成唯一约束 |
| `upstream_name` | `TEXT NOT NULL` | 配置中的上游名称，不记录地址 |
| `upstream_model` | `TEXT NOT NULL` | 实际发给上游的模型名 |
| `upstream_request_id` | `TEXT NULL` | 上游返回的请求标识，便于对账 |
| `status_code` | `SMALLINT NULL` | 上游返回的 HTTP 状态码，未收到响应时为空 |
| `outcome` | `TEXT NOT NULL` | 见状态枚举 |
| `started_at`、`response_header_at`、`first_event_at`、`finished_at` | `TIMESTAMPTZ`，除 `started_at` 外可空 | 各阶段时间，用于排查首段延迟和超时 |
| `usage_status` | `TEXT NOT NULL` | 见状态枚举 |
| `prompt_tokens`、`completion_tokens`、`total_tokens` | `BIGINT NULL`，`CHECK (>= 0)` | 上游报告的数值。`NULL` 表示未报告，`0` 表示上游报告为 0 |
| `usage_detail` | `JSONB NULL` | 最后一份有效 `usage` 对象原样保存，包括缓存和推理 Token 等细分项。超过 16 KB 时置空并记警告日志 |
| `usage_chunk_count` | `SMALLINT NOT NULL DEFAULT 0` | 收到的有效用量份数，用于核对重复分片 |

用量直接作为上游调用尝试的字段，一次上游调用尝试只有一行，“最多一份用量”由表结构保证。以后的扣费另建账目，不复用这张表。

### 索引

- `access_keys (key_digest)` 唯一索引，用于鉴权。
- `gateway_requests (request_id)` 唯一索引，用于查验。
- `gateway_requests (access_key_id, started_at DESC)`，用于按 Key 查询近期请求。
- `gateway_requests (started_at) WHERE status = 'in_progress'` 部分索引，用于启动清扫。
- `upstream_attempts (gateway_request_id, attempt_no)` 唯一索引。

### 路线图规则的落实方式

| 路线图规则 | 数据层落实 |
| --- | --- |
| 转发前被拦截的请求只记请求结果 | `gateway_requests.status = rejected`，不写上游调用尝试 |
| 一次上游调用尝试最多一份用量 | 用量是上游调用尝试行的字段，终态只更新一次 |
| 区分缺失与真实的 `0` | `usage_status` 加上 Token 字段的 `NULL` 与 `0`。GORM 映射用指针类型，见 [AGENTS.md 技术约定](../../AGENTS.md#技术约定) |
| 单次上游尝试 | 验收检查每个网关请求的上游调用尝试数为 1。表结构保留 `attempt_no`，以后支持重试时不必改表 |

## 状态枚举

**【建议】**

`gateway_requests.status`：`in_progress` 是处理中的过渡值，其余四个终态即[术语表](../../GLOSSARY.md)中的请求结果。

| 值 | 中文 | 含义 |
| --- | --- | --- |
| `in_progress` | 处理中 | 已开始转发，尚未结束 |
| `succeeded` | 成功 | 完整返回给客户端 |
| `failed` | 失败 | 上游错误、超时、断流、网关内部错误或网关中断 |
| `cancelled` | 已取消 | 客户端主动断开 |
| `rejected` | 已拦截 | 转发前拦截，例如 Key 无效或模型未开放 |

`upstream_attempts.outcome`：`in_progress`、`completed`、`http_error`、`invalid_response`（上游响应不符合协议，例如流式请求返回的不是 SSE；【已确认】，见[验收草稿](../../.scratch/request-relay/spec-notes.md#已确认的验收范围)）、`timeout`、`connection_error`、`stream_interrupted`、`cancelled`、`gateway_interrupted`。

`upstream_attempts.usage_status`：`pending` 是调用进行中的过渡值；终态只能是 `upstream_reported`（上游已报告）或 `missing`（没有收到有效用量），**任何终态都不能停留在 `pending`**。估算用量以后引入时再增加 `estimated`，M01 不用。

`gateway_requests.error_code` 与客户端看到的错误码一致，完整列表以 SSE 与错误验收草稿中的错误映射为准，正式规格落地后改为链接规格。

## 用量提取规则

**【建议】** 流式和非流式使用同一套规则：

- `usage` 为 `null` 或空对象时忽略。开启 `include_usage` 后，除最后一个分片外，每个分片都带 `"usage": null`（依据：openai-python 3.66.0 `types/chat/chat_completion_chunk.py` 的字段说明）。
- `usage` 是非空对象，且 `prompt_tokens`、`completion_tokens`、`total_tokens` 中至少一项为非负整数时，才算一份有效用量，`usage_chunk_count` 加一。
- 收到多份有效用量时，取最后一份，以兼容累计式上报。后到的无效值不覆盖已有的有效值。
- 单项缺失时该字段写 `NULL`，不自行相加推算。
- 只要收到过至少一份有效用量，终态就记 `upstream_reported`，不论请求成功、失败还是被取消；否则记 `missing`，三项 Token 都为 `NULL`。
- **【待验证】** 公司网关的流式用量是只发一次还是累计上报，需要联调确认。

## 写入时机

**【建议】**

1. **鉴权查库失败**：数据库不可用时返回 503 `service_unavailable`，不能误报为 401。这种情况写不了记录，只记结构化错误日志。
2. **转发前拦截**：鉴权或参数校验不通过时，写一行 `rejected` 的网关请求，不写上游调用尝试。这次写库失败时，仍返回原来的 4xx，并记结构化错误日志，因为请求没有转发，不涉及用量。
3. **开始转发前**：在同一事务中写入 `in_progress` 的网关请求和上游调用尝试。**写入失败就返回 503，不调用上游**，不能记录的调用不转发。
4. **结束时**：在同一事务中更新上游调用尝试的结果、用量和网关请求的终态。这次写库使用与客户端连接解绑的上下文（Go 的 `context.WithoutCancel` 加独立超时），客户端取消后仍能完成写入。失败时短暂退避重试 2 到 3 次，总耗时控制在约 500 毫秒；仍然失败就记 ERROR 日志，包含 `x-request-id`、结果和用量数值，不含正文。
5. **终态可查的时限**：终态在响应结束后写入，客户端收到最后一个字节时，库里可能还没到终态。时限以验收草稿为准。
6. **启动清扫**：网关启动时，在同一事务中把上次异常退出遗留的 `in_progress` 网关请求标为 `failed`，错误码为 `gateway_interrupted`；对应的上游调用尝试 `outcome` 标为 `gateway_interrupted`，`usage_status` 标为 `missing`，并写入 `finished_at`。清扫由配置开关控制，M01 默认开启。它只适用于单实例部署，V1 多实例时要改成按实例标识和租约超时巡检。
7. **排空超时**：网关停止时排空超时被强制结束的请求，按第 6 条同样的值记录，见[运行环境](runtime.md#数据卷与重启验收)。

鉴权失败也写记录，会让无效请求刷库。M01 只在本地运行，可以接受。拦截请求的落库封装成可替换的策略，V1 公开注册前，再决定是否改为限流或抽样记录。

## 访问层与迁移

- **【已确认】** 使用 GORM，配 pgx 驱动（[ADR-0003](../adr/0003-gorm-data-access.md)）。使用规则见 [AGENTS.md 技术约定](../../AGENTS.md#技术约定)：不使用 `AutoMigrate`，可空列用指针，更新时显式指定列，`NULL` 与 `0` 的读写有测试覆盖。终态写入建议用显式 SQL。
- **【建议】** 迁移工具用 goose，Antigravity 评审也同意。迁移用编号的 SQL 文件管理，与代码一起入库，嵌入网关二进制，作为 `aits migrate up` 子命令，由一次性的 `migrate` 服务执行，不在网关启动时自动迁移。goose 迁移失败时不会像 golang-migrate 那样留下需要手动解除的 dirty 标记。
- **【建议】** PostgreSQL 锁定主版本，例如 18。M01 连接池保持较小的上限。

## 数据保留与隐私

**【建议】**

- 不保存请求和响应正文，只保存元数据和用量。
- 访问 Key 只保存摘要和前缀，上游凭据不进数据库（见[运行环境](runtime.md#配置与密钥)）。
- M01 不做过期清理。

## 查验输出

**【建议】** 查验入口（见[运行环境](runtime.md#请求查验入口)）按 `x-request-id` 输出以下字段：网关请求的 `status`、`error_code`、`http_status`、`endpoint`、`is_stream`、`model`、开始与结束时间、上游调用尝试次数；每次上游调用尝试的 `outcome`、`status_code`、`usage_status`、三项 Token 数和 `usage_chunk_count`。
