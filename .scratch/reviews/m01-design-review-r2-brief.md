# AITS M01 设计稿第二轮独立评审

> 本文是 M01 修订稿第二轮评审的脱敏简报存档，交 GPT 评审。状态：已归档，正文保持发出时的原样。文中提到的验收草稿已并入[正式规格](../../docs/features/request-relay/spec.md)并删除。

你是 AITS 项目的独立评审者。M01 设计稿已经过一轮 Antigravity 评审，并按评审意见和项目负责人的决定修订。请在它写入正式规格之前，独立评审修订后的设计稿和文档体系。你的结论会交给项目负责人决策。

## 约束

- **只读。** 不修改、新建或删除本仓库的任何文件，不提交，不推送，不运行 `git config` 或安装依赖到仓库内。
- 不连接任何真实上游，不读取 `.env` 或任何凭据，不启动项目容器。
- 可以查阅公开文档，也可以把开源依赖的源码下载到仓库外的临时目录阅读，例如 openai-python 3.66.0、Go 1.23 标准库、Nginx 文档、Docker Compose 源码。
- 可以在仓库内运行只读检查 `python3 scripts/check-docs.py`。
- 引用事实时给出一手来源（官方文档链接或源码文件与行号）。没有来源的判断标为“推断”。

## 项目背景

AITS 是面向开发者的 Web AI 中转站：用户用 AITS 的统一地址和自己的访问 Key，经 OpenAI 兼容接口调用 AITS 开放的模型，AITS 转发到上游并记录用量。M01 只做单上游文本 `POST /v1/chat/completions` 的转发，包括非流式和 SSE，在 Mac 本地用 OpenAI Python SDK 和可控假上游验收。

先读 `docs/README.md`（文档地图），再读 `AGENTS.md`、`docs/roadmap.md`、`docs/progress.md`、`GLOSSARY.md` 和 `docs/adr/` 下的三份 ADR。

## 已确认，不需要重新论证

除非你有足以推翻它的强证据，以下各项不再讨论：

- M01 范围；Go + Gin 自研网关；从 M01 起使用 PostgreSQL；Docker Compose 运行，Nginx 作为统一入口；Mac 本地验收。
- 数据访问层使用 GORM 加 pgx（ADR-0003），使用规则见 `AGENTS.md` 技术约定。
- 访问 Key 用纯 SHA-256 摘要，随机部分不少于 256 位。
- 错误体和错误帧的 `message` 附带 `x-request-id`。
- 上游超时返回 504 时带 `x-should-retry: false`。
- 上游 429 的 `Retry-After` 超过 120 秒时原样返回，不截断。
- 上游响应不符合协议时，上游调用尝试记为 `invalid_response`。
- `.scratch/` 纳入 Git。

## 评审对象

1. `docs/architecture/relay.md`：转发链路，本轮新增
2. `docs/architecture/runtime.md`：运行环境与部署拓扑
3. `docs/architecture/persistence.md`：PostgreSQL 持久化
4. `.scratch/request-relay/spec-notes.md`：SSE 与错误验收草稿，下一步会用 `/to-spec` 写入正式规格 `docs/features/request-relay/spec.md`
5. 文档体系：`docs/README.md`、`AGENTS.md` 的文档规则、`docs/agents/`、`GLOSSARY.md`、ADR、`scripts/check-docs.py` 和 `.githooks/pre-commit`

文中的 **【已确认】**、**【建议】**、**【待拍板】**、**【待验证】** 标注表示条目状态，含义见 `AGENTS.md`。

## 请重点回答

1. **能否写入正式规格。** 验收草稿和三份架构文档是否已经足够清楚、一致，可以生成正式规格？如果不能，缺什么。
2. **【建议】条目。** 对设计稿中每个【建议】条目给出同意与否、理由和依据，不同意时给出替代方案。至少覆盖：
   - 响应提交点（流式要求 2xx 加 SSE 内容类型，非流式读完响应体再提交）
   - 错误映射全表，包括 `error.type` 与 `error.code` 的取值
   - 写入时机与失败边界：鉴权查库失败返回 503，拦截记录写失败仍返回原 4xx，终态写入重试，启动清扫
   - 用量提取规则：有效用量的判定，取最后一份，缺项写 `NULL`
   - 表结构、索引和状态枚举
   - 超时分层与 Nginx `proxy_read_timeout` 的约束
   - 单次上游调用尝试的防护（`GetBody = nil`、不跟随重定向）
   - 场景矩阵 A 到 G 组，以及三项时限的测量方法
   - 迁移工具用 goose
3. **一致性。** 四份设计文档之间、设计文档与路线图和术语表之间，有没有互相矛盾、重复维护同一信息或术语不一致的地方。
4. **事实核对。** 逐条核对当作事实陈述的内容，特别是验收草稿“已核对的 SDK 行为”、`relay.md` 中关于 Go HTTP 客户端重发和重定向的说法、`runtime.md` 中关于 Nginx 和 Docker Compose 的说法。指出哪些其实只是推断。
5. **遗漏与风险。** 还缺哪些会影响 M01 验收或实现的场景、约束或决定？哪些设计会让 V1 返工？
6. **文档体系与检查脚本。** 文档规则是否清楚、可执行？文档地图是否好用？`scripts/check-docs.py` 的锚点生成规则与 GitHub 是否一致，有没有漏报或误报的情况？

## 与第一轮评审的关系

先独立完成评审，再阅读 `.scratch/reviews/antigravity-m01-design-review.md`，单独列出你与 Antigravity 评审结论的分歧，以及修订稿中没有落实或落实有误的第一轮意见。

## 交付格式

用中文写完整评审，结论先行，然后按以下三级列出：

- **阻断**：不解决就不能写正式规格或开工
- **建议**：值得采纳的改进
- **待决策**：需要项目负责人在几个方案之间取舍

每条写明位置（文件和章节）、问题、依据和建议。最后单独列出你与设计稿推荐方案的分歧，以及与 Antigravity 评审的分歧。完成后，把完整评审作为结果回报。
