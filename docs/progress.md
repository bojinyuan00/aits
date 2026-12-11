# AITS 当前进度

## 当前阶段

- [V1 与 M01 的业务范围](roadmap.md)已确认。Cursor（Claude Opus 5.5 High）和 Antigravity（Gemini 4 Neon XHigh）的独立规划评审均已回传。
- 技术方向已确认：Go 自研网关加 Gin 框架，见 [ADR-0001](adr/0001-self-built-go-gateway.md)；PostgreSQL 从 M01 起用于持久化，见 [ADR-0002](adr/0002-postgresql-from-m01.md)；数据访问层用 GORM，见 [ADR-0003](adr/0003-gorm-data-access.md)；以 Docker Compose 运行，Nginx 作统一入口。使用约定汇总在 [AGENTS.md 技术约定](../AGENTS.md#技术约定)。
- 项目负责人已在 WorkBuddy 验证公司网关可用。AITS 尚未实施，真实转发、SSE 和用量仍待联调验收。
- 文档体系已按 Matt 的仓库级配置建立：任务与规格约定见 [docs/agents/issue-tracker.md](agents/issue-tracker.md)，术语见 [GLOSSARY.md](../GLOSSARY.md)，长期决策见 [docs/adr/](adr/)。
- M01 设计稿已经过 Antigravity 评审（[评审报告](../.scratch/reviews/antigravity-m01-design-review.md)），并按评审意见修订：
  - [运行环境与部署拓扑](architecture/runtime.md)
  - [PostgreSQL 持久化](architecture/persistence.md)
  - [转发链路](architecture/relay.md)，本轮新增
  - [SSE 与错误验收草稿](../.scratch/request-relay/spec-notes.md)，待写入正式规格
- GPT 一路的评审由项目负责人另行安排。

## M01 已拍板

2026-12-10：

- 数据访问层用 GORM 加 pgx，见 [ADR-0003](adr/0003-gorm-data-access.md)。
- 访问 Key 用纯 SHA-256 摘要，Key 的随机部分不少于 256 位。
- 错误体和错误帧的 `message` 附带 `x-request-id`。
- 上游超时返回 504 时带 `x-should-retry: false`。
- `.scratch/` 纳入 Git，`.gitignore` 只忽略 `.env` 类密钥文件。

2026-12-11：

- 上游 429 的 `Retry-After` 超过 120 秒时原样返回，不截断，替代评审建议的 1 到 120 秒清洗。
- 上游响应不符合协议时，上游调用尝试记为 `invalid_response`。
- 新增[文档地图](README.md)，文档维护规则固定在 [AGENTS.md](../AGENTS.md#文档与本地任务)。断链、失效锚点和地图漏项由 `scripts/check-docs.py` 检查，并通过提交钩子自动执行。

## M01 待拍板

设计稿中标为【建议】的条目，在写正式规格前统一确认，细节见各设计稿。其中需要特别留意的：

- **迁移工具用 goose。** 见[持久化](architecture/persistence.md#访问层与迁移)。
- **时限阈值与非流式响应体上限。** 首段送达、取消传播和终态可查的初值分别为 500 毫秒、1 秒和 2 秒，实测后确定。

待验证的事实：客户端断开能否经 Docker Desktop 端口转发和 Nginx 及时传到上游；公司网关的流式用量是只发一次还是累计上报；锁定的 Go 版本下单次调用防护是否生效。

V1 上线前还需明确首个管理员的初始化方式、停用后既有 Key 的行为、用量上限的统计口径、首个日常客户端依赖的接口，以及是否强制注入 `include_usage`。

## 下一步

1. 项目负责人确认设计稿中的【建议】条目，GPT 评审结果到达后一并汇总分歧。
2. 用 `/to-spec` 写出 `docs/features/request-relay/spec.md`，把设计稿中已拍板的条目改标为已确认，验收草稿是否保留由项目负责人决定。
3. 规格审过后用 `/to-tickets` 拆分 M01 任务。首张实施任务拟用假上游跑通一条可调用、可查用量的链路。
