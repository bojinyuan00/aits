# AITS 当前进度

> 本文记录当前阶段、已拍板和待拍板的事项、阻塞、验证结论和下一步，随工作推进持续更新。

## 当前阶段

- [V1 与 M01 的业务范围](roadmap.md)已确认。Cursor（Claude Opus 5.5 High）和 Antigravity（Gemini 4 Neon XHigh）的独立规划评审均已回传。
- 技术方向已确认：Go 自研网关加 Gin 框架，见 [ADR-0001](adr/0001-self-built-go-gateway.md)；PostgreSQL 从 M01 起用于持久化，见 [ADR-0002](adr/0002-postgresql-from-m01.md)；数据访问层用 GORM，见 [ADR-0003](adr/0003-gorm-data-access.md)；以 Docker Compose 运行，Nginx 作统一入口。使用约定汇总在 [AGENTS.md 技术约定](../AGENTS.md#技术约定)。
- 项目负责人已在 WorkBuddy 验证公司网关可用。AITS 尚未实施，真实转发、SSE 和用量仍待联调验收。
- 文档体系已按 Matt 的仓库级配置建立：任务与规格约定见 [docs/agents/issue-tracker.md](agents/issue-tracker.md)，术语见 [GLOSSARY.md](../GLOSSARY.md)，长期决策见 [docs/adr/](adr/)，全部文档见[文档地图](README.md)。
- M01 设计稿经过两轮独立评审：Antigravity 第一轮（[评审报告](../.scratch/reviews/antigravity-m01-design-review.md)），GPT（GPT-6.2-Sol）第二轮（[评审报告](../.scratch/reviews/gpt-m01-design-review-r2.md)）。第二轮结论是暂缓生成正式规格，2026-12-11 已按其意见和项目负责人的决定修订：
  - [运行环境与部署拓扑](architecture/runtime.md)
  - [PostgreSQL 持久化](architecture/persistence.md)
  - [转发链路](architecture/relay.md)
- 2026-12-11 GPT 对修订稿做了复核（[复核报告](../.scratch/reviews/gpt-m01-design-recheck.md)），认为仍有 5 项部分解决，给出了写正式规格前的最小修改。这些修改已在同日落实：SSE 的 UTF-8 全行校验与无数据事件过滤、Nginx 自产错误的记录归属与 408、非流式分块结束和写库失败的例外、网关期限先于 Nginx 读超时、验收环境的环境文件与重启语义，以及文档检查脚本的两处识别误差。
- 2026-12-11 已用 `/to-spec` 写出正式规格 [request-relay](features/request-relay/spec.md)，验收草稿的内容已全部并入并删除草稿。规格已交 GPT 审阅（[评审简报](../.scratch/reviews/request-relay-spec-review-brief.md)）。审阅结论是暂缓拆任务（[审阅报告](../.scratch/reviews/gpt-request-relay-spec-review.md)），有 5 项阻断：请求改写的承诺、SSE 事件分类与错误帧的写出方、超时与取消的终态映射、写库原子性与先后顺序的验收方法、验收环境的配置隔离。项目负责人确认修订方案后，规格和三份设计稿已于同日修订。项目负责人随后审阅确认，规格状态改为 `ready-for-agent`。
- 2026-12-11 按项目负责人的前后端分离要求，起草了 [ADR-0004](adr/0004-frontend-backend-separation.md) 和[后端代码结构与工程约定](architecture/backend.md)，并制定了项目专用的 Cursor 规则 `.cursor/rules/go-backend.mdc`。项目负责人对草稿没有异议，要求先交 GPT 评审一轮（[评审简报](../.scratch/reviews/backend-conventions-review-brief.md)）。评审结论是保留总体方案，先补 4 项约定（[评审报告](../.scratch/reviews/gpt-backend-conventions-review.md)）：Gin 入口与能报告 Flush 错误的写出适配器、进程启停与就绪检查的所有者、提交结果不明时的读写接口、Go 检查的工具链与 race 环境。项目负责人确认全部改法后，工程约定、ADR-0004、Cursor 规则和三份设计稿的相关段落已于同日修订。GPT 复核（[复核报告](../.scratch/reviews/gpt-backend-conventions-recheck.md)）认为方案和 13 张拆分可以保留，没有新的待决策事项，要求补齐写出适配器与 Gin 提交状态的衔接、排空到期后的等待与回收、查验的一致快照，并写明各任务的交付边界。补齐后工程约定定稿，ADR-0004 改为 Accepted，13 张任务已写入 [issues/](features/request-relay/issues/01-skeleton-and-acceptance-env.md)。

## M01 已拍板

2026-12-10：

- 数据访问层用 GORM 加 pgx，见 [ADR-0003](adr/0003-gorm-data-access.md)。
- 访问 Key 用纯 SHA-256 摘要，Key 的随机部分不少于 256 位。
- 错误体和错误帧的 `message` 附带 `x-request-id`。
- 上游超时返回 504 时带 `x-should-retry: false`。
- `.scratch/` 纳入 Git；密钥只忽略 `.env` 类文件，其余忽略项只针对生成文件。

2026-12-11：

- 上游 429 的 `Retry-After` 合法值原样返回，不设上限，替代第一轮评审建议的 1 到 120 秒清洗。
- 上游响应不符合协议时，上游调用尝试记为 `invalid_response`。
- 新增[文档地图](README.md)，文档维护规则固定在 [AGENTS.md](../AGENTS.md#文档与本地任务)。断链、失效锚点和地图漏项由 `scripts/check-docs.py` 检查，并通过提交钩子自动执行。
- Go 使用 1.27 版本线并锁定补丁版本，原定的 Go 1.23 已超出官方支持期，见 [AGENTS.md 技术约定](../AGENTS.md#技术约定)。迁移工具 goose 选与之兼容的版本。
- M01 网关只用 HTTP/1.1 连接上游，开放 HTTP/2 需先有可控的验证夹具。
- 写完最后一帧后先在写库预算内写入终态，再结束响应，不引入后台写库队列。
- M01 响应中的 `model` 字段原样返回上游模型名，V1 前再定是否改写。
- 终态可查时限的计时起点：客户端读到响应结尾或发起断开。时限数值仍是待实测的初值，见下一节。
- 正式规格生成后删除验收草稿，评审材料保留。
- 网关被强行终止时未入库的用量丢失，M01 接受；正常停止时已收到的用量照常入库。
- request-relay 的测试切入点：从 Nginx 入口做黑盒验收为主，流处理模块单独测试，写库故障用验收库里的测试专用触发器注入。
- 原有的通用 Go 开发规则已由项目负责人移除，项目专用的规则在确定代码目录结构与工程约定时一并制定。
- 按 GPT 规格审阅修订规格的方向，详见[规格的已确认决定](features/request-relay/spec.md#已确认的决定)。规格状态先标 `needs-review`，确认后改为 `ready-for-agent`，取值见[任务跟踪配置](agents/issue-tracker.md#规格状态)。
- 拆任务的顺序：规格确认后，先确定 M01 的代码目录结构、工程约定和项目专用的 Go 规则，再运行 `/to-tickets`。
- 项目负责人审阅确认修订后的 request-relay 规格，其中全部【建议】条目改为【已确认】，包括 `internal_error`、改写请求体先于写入处理中记录、TLS 握手单独设时限；规格状态改为 `ready-for-agent`。[运行环境](architecture/runtime.md)、[持久化](architecture/persistence.md)和[转发链路](architecture/relay.md)三份设计稿中的【建议】条目随之确认。
- 前后端分离：前端是独立的构建产物，只通过 JSON API 与后端交互。仓库布局等实现方式见下一节的 ADR-0004。
- 项目负责人认可 ADR-0004、后端工程约定和 Cursor 规则的草稿，并确认按 GPT 评审意见修订。其中三项取舍：就绪检查由网关在同一监听端口提供内部路径，`aits healthcheck` 访问它；“提交结果不明”的处理写成纯函数，用窄测试覆盖，不做数据库替身；各工具的实际版本在第一张任务中实测并记录。复核后 ADR 改为 Accepted，工程约定改为【已确认】。
- `/to-tickets` 的拆分：13 张任务，依次为工程骨架与验收环境、非流式最短链路、入口拦截与请求校验、流式转发与流处理模块、用量提取的完整用例、上游 HTTP 错误与非流式响应检查、超时、流中异常、客户端取消、单次调用防护、写库故障与终态写入、重启强杀与优雅停止、真实上游联调。按复核意见，A4（保活注释）从流式转发移到超时任务，因为它要验证空闲和总时长期限；写出适配器、终态主路径、用量公共部分和出站安全默认值由非流式最短链路先交付。

各项落实的位置见上面列出的设计稿，[规格](features/request-relay/spec.md#已确认的决定)汇总了与转发功能有关的已确认项。

## M01 待拍板

仍待实测确定的有：首段送达、取消传播和终态可查的时限（初值 500 毫秒、1 秒、2 秒），以及非流式响应体和流式事件的大小上限。

待验证的事实：客户端断开能否经 Docker Desktop 端口转发和 Nginx 及时传到上游；Gin 的写出路径能否报告 Flush 失败；公司网关的流式用量是只发一次、累计上报还是分次上报。

V1 上线前还需明确首个管理员的初始化方式、停用后既有 Key 的行为、用量上限的统计口径、首个日常客户端依赖的接口、是否强制注入 `include_usage`，以及响应中的 `model` 是否改写为对外模型名。

技术规划的时间节点：

- **M01 代码目录结构与工程约定**：已确认，见[后端代码结构与工程约定](architecture/backend.md)。
- **前端技术选型**：V1 规划时确定并写 ADR，前后端分离的总体方式见 [ADR-0004](adr/0004-frontend-backend-separation.md)。M01 没有网页，不受影响。
- **是否引入 Redis**：V1 设计登录会话、用量上限和限流时评估，引入时写 ADR。M01 不使用。

## 下一步

1. 项目负责人决定开工时间。M01 任务从 [01 工程骨架与验收环境](features/request-relay/issues/01-skeleton-and-acceptance-env.md)开始，之后按各任务的 `Blocked by` 推进：02 完成后 03 和 04 可以并行，04 完成后 05 至 09、11、12 可以并行，10 等 06 和 07，13 在其余全部完成并获得联调授权后由人工执行。
