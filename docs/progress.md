# AITS 当前进度

> 本文记录当前阶段、已拍板和待拍板的事项、阻塞、验证结论和下一步，随工作推进持续更新。

## 当前阶段

**M01 已开工，任务 01 已通过本机运行验收，待独立复查。** [转发规格](features/request-relay/spec.md)已确认，13 张任务已拆好。项目负责人已在 WorkBuddy 验证公司网关可用，AITS 自己的转发、SSE 和用量仍待验收。

2026-12-12 两轮 Antigravity Carbon High 评审和 GPT 复核均未发现阻止任务 01 启动的规划问题。[工程目录复评](../.scratch/reviews/antigravity-carbon-m01-readiness-review.md#工程目录复评)保留了对包划分、启动清扫和验收分工的建议与分歧。运行证据见[任务 01 实施与验证](features/request-relay/issues/01-skeleton-and-acceptance-env.md#实施与验证)。

| 何时 | 先看什么 | 结论 |
| --- | --- | --- |
| 复查 01 | [01 工程骨架与验收环境](features/request-relay/issues/01-skeleton-and-acceptance-env.md) · [目录指南](architecture/layout.md) | 隔离环境 10 项验收通过，Cursor 的规则自动加载仍待验证 |
| 实现 02 时 | [签发的包依赖](architecture/backend.md#签发访问-key) · [本地管理命令](architecture/runtime.md#本地测试访问-key) | 签发和撤销方式均已确认，待实施 |
| 规划 V1 | [前端目录与控制台分工](architecture/frontend.md) | 前后端分离已确认，具体目录和框架尚未定稿 |

## 下一步

1. 通过 Orca Orchestration 交给 Antigravity 的 Claude Opus 5.5 High 独立复查，解决阻塞问题后进入 [02 非流式最短链路](features/request-relay/issues/02-non-stream-tracer.md)。
2. 后续以每张任务的 `Blocked by` 为准。02 完成后可并行做 03、04。04 完成后可并行做 05 至 09、11、12。10 需要 06 和 07 都完成。[按任务找代码](architecture/layout.md#按任务找代码)可以直接打开各张任务。
3. 01 至 12 完成且获得私有联调授权后，由人工执行 [13 真实上游联调](features/request-relay/issues/13-real-upstream-trial.md)。

## 评审与修订记录

- **范围和选型**　Cursor（Claude Opus 5.5 High）和 Antigravity（Gemini 4 Neon XHigh）的独立规划评审均已回传。[V1 和 M01 的范围](roadmap.md)已确认，技术选型见 [AGENTS.md](../AGENTS.md#技术约定)。
- **2026-12-11 设计**　依据 [Antigravity 评审](../.scratch/reviews/antigravity-m01-design-review.md)、[GPT 第二轮评审](../.scratch/reviews/gpt-m01-design-review-r2.md)和[复核](../.scratch/reviews/gpt-m01-design-recheck.md)，修订了[运行环境](architecture/runtime.md)、[持久化](architecture/persistence.md)和[转发链路](architecture/relay.md)，同时修复文档检查脚本的两处识别误差。
- **2026-12-11 规格**　验收草稿已并入正式规格。按[审阅简报](../.scratch/reviews/request-relay-spec-review-brief.md)和[审阅报告](../.scratch/reviews/gpt-request-relay-spec-review.md)修订了请求改写、SSE、超时与取消、写库验收、配置隔离五项，项目负责人确认后进入拆分任务阶段。
- **2026-12-11 工程约定**　[评审简报](../.scratch/reviews/backend-conventions-review-brief.md)、[评审报告](../.scratch/reviews/gpt-backend-conventions-review.md)和[复核](../.scratch/reviews/gpt-backend-conventions-recheck.md)涉及 Gin 写出、进程启停、查验快照、工具链和任务分工。补齐后 [ADR-0004](adr/0004-frontend-backend-separation.md) 和[后端工程约定](architecture/backend.md)定稿，13 张任务已写入仓库。
- **2026-12-12 目录复查**　补充了任务与目录对照、Go 包内分工、验收工程和 V1 前端建议。项目负责人随后确认了[任务 02 的两项决定](#访问-key-管理命令)，已同步到工程约定和任务清单。
  - **文档验证**　13 张任务均能从目录指南找到。更新后的包依赖表没有循环依赖。文档链接和地图检查通过。尚无代码编译或运行验收结果。
- **2026-12-12 开工前评审**　已把四项意见分别落实到 [02 用量明细](features/request-relay/issues/02-non-stream-tracer.md)、[04 慢客户端验证](features/request-relay/issues/04-stream-relay.md)、[11 写库顺序验收](features/request-relay/issues/11-db-faults-and-final-write.md)和 [12 停机收尾](features/request-relay/issues/12-restart-and-shutdown.md)。另补充了特殊场景的验收隔离。保留原规格、测试范围、任务依赖及状态，A 至 G 的 70 个场景编号均有对应任务，H 仍须单独授权。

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
- 前后端分离的方式见 [ADR-0004](adr/0004-frontend-backend-separation.md)。
- 项目负责人认可 ADR-0004、后端工程约定和 Cursor 规则的草稿，并确认按 GPT 评审意见修订。其中三项取舍：就绪检查由网关在同一监听端口提供内部路径，`aits healthcheck` 访问它；“提交结果不明”的处理写成纯函数，用窄测试覆盖，不做数据库替身；各工具的实际版本在第一张任务中实测并记录。复核后 ADR 改为 Accepted，工程约定改为【已确认】。
- [任务拆分](architecture/layout.md#按任务找代码)保留了两处重要分工。A4（保活注释）放在 07，因为它要验证空闲和总时长期限。写出适配器、终态主路径、用量公共部分和出站安全默认值由 02 先交付。

各项落实的位置见上面列出的设计稿，[规格](features/request-relay/spec.md#已确认的决定)汇总了与转发功能有关的已确认项。

### 访问 Key 管理命令

2026-12-12 项目负责人确认以下两项，归入[任务 02](features/request-relay/issues/02-non-stream-tracer.md)。

- [签发访问 Key](architecture/backend.md#签发访问-key) 时，允许 `app` 直接依赖 `accesskey`。
- [撤销访问 Key](architecture/runtime.md#本地测试访问-key) 时，使用签发命令返回的唯一记录 ID。前缀只用于展示。

## M01 待拍板

- **实测后定值**　首段送达、取消传播、终态可查的时限，以及非流式响应体、流式单行和单个事件的大小上限，见[规格未定事项](features/request-relay/spec.md#未定事项)。
- **待验证**　04 验证 Gin 能否报告写出失败和超时，09 验证断开能否及时传到上游，11 测量持锁查验所需时间，12 核对排空到期后的连接和用量，13 核对真实上游报告用量的方式。

### V1 规划时再定

V1 上线前还需明确首个管理员的初始化方式、停用后既有 Key 的行为、用量上限的统计口径、首个日常客户端依赖的接口、是否强制注入 `include_usage`，以及响应中的 `model` 是否改写为对外模型名。

- **前端技术选型**：V1 规划时确定并写 ADR，前后端分离的总体方式见 [ADR-0004](adr/0004-frontend-backend-separation.md)。M01 没有网页，不受影响。
- **是否引入 Redis**：V1 设计登录会话、用量上限和限流时评估，引入时写 ADR。M01 不使用。
