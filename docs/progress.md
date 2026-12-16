# AITS 当前进度

> 本文记录当前阶段、已拍板和待拍板的事项、阻塞、验证结论和下一步，随工作推进持续更新。

## 当前阶段

**截至 2026-12-16，M01 任务 01–07 已完成，当前暂停，等待项目负责人下一步指令。** [转发规格](features/request-relay/spec.md)已确认，13 张任务已拆好。项目负责人已在 WorkBuddy 验证公司网关可用，AITS 已用假上游验证非流式、SSE 基础链路、用量提取、上游错误处理和超时，真实上游仍待联调。

本轮授权止于[任务 07](features/request-relay/issues/07-timeouts.md)。项目负责人已确认[空明细的表示](#空明细的表示)。`ready-for-agent` 仅表示任务可领取。

| 阶段 | 验证结论与证据 |
| --- | --- |
| [01 工程骨架](features/request-relay/issues/01-skeleton-and-acceptance-env.md#实施与验证) | 启动、隔离、迁移失败恢复与清扫通过。Cursor 规则自动加载仍待验证 |
| [02 非流式](features/request-relay/issues/02-non-stream-tracer.md#实施与验证) | 访问 Key 签发和撤销、非流式转发与查验通过，已补全局调用计数和日志脱敏断言 |
| [03 入口拦截](features/request-relay/issues/03-ingress-rejections.md#实施与验证) | 路由、校验、上传大小和停顿响应通过。B13 由 njs 提前返回 408，与规格所写的触发条件有差异 |
| [04 流式转发](features/request-relay/issues/04-stream-relay.md#实施与验证) | SSE、错误帧、断开与慢读写出检查通过。独立复查意见已处理，01–04 回归 72 个 pytest 用例全部通过 |
| [05 用量提取](features/request-relay/issues/05-usage-cases.md#复查后验证) | A5、A6、A8–A13 复查后专项 50 项通过，覆盖普通 HTTP 和 SDK。01–05 回归 122 项全部通过 |
| [06 上游错误](features/request-relay/issues/06-upstream-http-errors.md#增量复核与最终回归) | C1–C9 和配置校验通过。两轮只读复查意见已处理，01–06 末轮 244 项全部通过 |
| [07 超时](features/request-relay/issues/07-timeouts.md#实施与验证) | A4、D1–D5、D14–D16 通过。复查修正后[01–07 全量 263 项](features/request-relay/issues/07-timeouts.md#修正后复测)全部通过，其中原有 244 项、07 专项 19 项 |

以上记录以本机隔离验收环境为准。[规格](features/request-relay/spec.md)随任务 06 纳入了项目负责人于 2026-12-13 确认的重试头与 C3 修订。pytest 用例含参数化变体、环境检查和回归测试，不能据此认定规格 A–G 的 70 个场景已全部验收。

## 新会话交接

1. **核对工作区。** 任务 07 基于 `main` 的 `9719cb4`（任务 06）开发。先执行 `git status -sb` 和 `git log -1 --oneline`，用 `git log --oneline --diff-filter=A -- backend/internal/relay/timeout.go` 定位任务 07 的提交。还要读取新增的 [relay 计时器](../backend/internal/relay/timeout.go)、[假上游夹具](../backend/internal/fakeupstream/timeout.go)和[超时验收](../acceptance/tests/test_timeouts.py)。接手时已有的未跟踪目录 `graphify-out/` 不属于本轮改动。其报告导致直接扫描文档地图失败，含本轮改动的 44 份项目文档快照通过，见[收尾检查](features/request-relay/issues/07-timeouts.md#收尾检查)。
2. **核对复查与回归。** 先读[任务 07 的逐项处理](features/request-relay/issues/07-timeouts.md#独立复查与处理)、[复测](features/request-relay/issues/07-timeouts.md#修正后复测)、[各阶段期限](architecture/relay.md#超时与期限)和[配置切换](architecture/runtime.md#验收环境)。继续沿用[空明细规则](#空明细的表示)、[任务 06 的决定](#任务-06-的编码与重试头)和[先取消再关闭](features/request-relay/issues/06-upstream-http-errors.md#增量复核与最终回归)。按[仓库说明](../README.md#在-mac-上启动隔离验收)串行复跑，使用锁定的 uv 0.12.17 和合成配置。不要运行真实上游。验收服务已下线，原卷 `aits-acceptance_pgdata` 保留。
3. **确认授权边界。** 先核对[待拍板事项](#m01-待拍板)。项目负责人已授权将任务 07 提交并推送至 `main`，推送后暂停。任务 08 及后续工作需另行授权，任何规格调整均须先展示差异并取得项目负责人确认。
4. **沿用阶段复查流程。** 按项目负责人最近的安排，阶段完成后用 Orca 的 `orchestration` 技能调用 Antigravity Gemini 4 Neon High 独立只读复查。GPT 逐项核对反馈，在对应任务中记录处理结果、复测证据和未验证项，再更新本页。

## 下一步

1. [任务 08](features/request-relay/issues/08-stream-failures.md)依赖的 04 已完成，尚未授权。待明确指令再开工。[B13 触发条件](#m01-待拍板)仍待确认，[Cursor 自动加载](features/request-relay/issues/01-skeleton-and-acceptance-env.md#实施与验证)仍待验证。
2. 09、11、12 均依赖 04，10 依赖 06 和 07。多项任务共用转发、假上游和验收代码，排期时需协调修改范围。
3. 01 至 12 完成且获得私有联调授权后，由人工执行 [13 真实上游联调](features/request-relay/issues/13-real-upstream-trial.md)。

## 评审与修订记录

- **2026-12-16 任务 07**　Antigravity Gemini 4 Neon High 经 Orca 两次独立只读复查，无生产代码阻断。GPT 逐项处理七项建议，增加 TLS 和拒连的非流式对照、临近总期限的 HTTP 错误、并行观察和响应头检查。原复查人复核通过。关单前验证要求、处理理由与待拍板项见[复查记录](features/request-relay/issues/07-timeouts.md#独立复查与处理)。

- **2026-12-13 任务 06**　Antigravity Gemini 4 Neon High 经 Orca 独立只读复查，未提出阻断项。GPT 逐项核对五项建议，补充了错误体读取、脱敏、编码、响应头和断开观察验证。原复查人增量复核确认三类边界问题已修正，新增的清理顺序建议已采纳并复测。两项修订和日志处理方式见[已确认的决定](#任务-06-的编码与重试头)，证据见[实测与处理](features/request-relay/issues/06-upstream-http-errors.md#独立复查与处理)。

- **2026-12-13 任务 05**　Antigravity Gemini 4 Neon High 经 Orca 独立只读复查，无阻断项。GPT 已处理 SDK 覆盖、未知场景、用量边界和失败诊断四项建议。见[逐项处理](features/request-relay/issues/05-usage-cases.md#独立复查与处理)及[复测证据](features/request-relay/issues/05-usage-cases.md#复查后验证)。

- **2026-12-13 任务 01–04**　01 由 Antigravity Claude Opus 5.5 High 复查，02–04 由 Antigravity Gemini 4 Neon High 复查。各次均未提出阻断项。04 通过 Orca 收到三项中等、三项低优先级意见，GPT 修正后重新执行本机验收。见[逐项处理](features/request-relay/issues/04-stream-relay.md#2026-12-13-独立复查与修正)及[回归证据](features/request-relay/issues/04-stream-relay.md#2026-12-13-修正后回归)。

- **范围和选型**　Cursor（Claude Opus 5.5 High）和 Antigravity（Gemini 4 Neon XHigh）的独立规划评审均已回传。[V1 和 M01 的范围](roadmap.md)已确认，技术选型见 [AGENTS.md](../AGENTS.md#技术约定)。
- **2026-12-11 设计**　依据 [Antigravity 评审](../.scratch/reviews/antigravity-m01-design-review.md)、[GPT 第二轮评审](../.scratch/reviews/gpt-m01-design-review-r2.md)和[复核](../.scratch/reviews/gpt-m01-design-recheck.md)，修订了[运行环境](architecture/runtime.md)、[持久化](architecture/persistence.md)和[转发链路](architecture/relay.md)，同时修复文档检查脚本的两处识别误差。
- **2026-12-11 规格**　验收草稿已并入正式规格。按[审阅简报](../.scratch/reviews/request-relay-spec-review-brief.md)和[审阅报告](../.scratch/reviews/gpt-request-relay-spec-review.md)修订了请求改写、SSE、超时与取消、写库验收、配置隔离五项，项目负责人确认后进入拆分任务阶段。
- **2026-12-11 工程约定**　[评审简报](../.scratch/reviews/backend-conventions-review-brief.md)、[评审报告](../.scratch/reviews/gpt-backend-conventions-review.md)和[复核](../.scratch/reviews/gpt-backend-conventions-recheck.md)涉及 Gin 写出、进程启停、查验快照、工具链和任务分工。补齐后 [ADR-0004](adr/0004-frontend-backend-separation.md) 和[后端工程约定](architecture/backend.md)定稿，13 张任务已写入仓库。
- **2026-12-12 目录复查**　补充了任务与目录对照、Go 包内分工、验收工程和 V1 前端建议。项目负责人随后确认了[任务 02 的两项决定](#访问-key-管理命令)，已同步到工程约定和任务清单。
  - **文档验证**　13 张任务均能从目录指南找到。更新后的包依赖表没有循环依赖。文档链接和地图检查通过。当时尚未开始编码。
- **2026-12-12 开工前评审**　两轮 Antigravity Carbon High 评审和 GPT 复核均未发现阻止任务 01 启动的规划问题。[工程目录复评](../.scratch/reviews/antigravity-carbon-m01-readiness-review.md#工程目录复评)保留了对包划分、启动清扫和验收分工的建议与分歧。已把四项意见分别落实到 [02 用量明细](features/request-relay/issues/02-non-stream-tracer.md)、[04 慢客户端验证](features/request-relay/issues/04-stream-relay.md)、[11 写库顺序验收](features/request-relay/issues/11-db-faults-and-final-write.md)和 [12 停机收尾](features/request-relay/issues/12-restart-and-shutdown.md)。另补充了特殊场景的验收隔离。保留原规格、测试范围、任务依赖及状态，A 至 G 的 70 个场景编号均有对应任务，H 仍须单独授权。

- **2026-12-13 文档核对**　核对了 13 张任务的状态、依赖、目录指南与文档地图。`python3 scripts/check-docs.py` 检查 44 份文档通过，`python3 -B scripts/test_check_docs.py` 的 9 项测试通过。该次文档核对未改动正式规格，任务 06 的后续修订见[任务 06 的编码与重试头](#任务-06-的编码与重试头)。

## M01 已拍板

2026-12-10：

- 数据访问层用 GORM 加 pgx，见 [ADR-0003](adr/0003-gorm-data-access.md)。
- 访问 Key 用纯 SHA-256 摘要，Key 的随机部分不少于 256 位。
- 错误体和错误帧的 `message` 附带 `x-request-id`。
- 上游超时返回 504 时带 `x-should-retry: false`。
- `.scratch/` 纳入 Git；密钥只忽略 `.env` 类文件，其余忽略项只针对生成文件。

2026-12-11：

- 上游 429 的 `Retry-After` 合法值原样返回，不设秒数上限，替代第一轮评审建议的 1 到 120 秒清洗。字段长度见 2026-12-13 的修订。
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

### 任务 06 的编码与重试头

2026-12-13，项目负责人核对[额外边界实测](features/request-relay/issues/06-upstream-http-errors.md#额外边界实测)后确认两项改动。

- 上游响应改为[显式校验和解压](architecture/relay.md#请求头)，拒绝重复编码并区分 gzip 损坏与传输中断，取代原来的透明解压方案。
- 按已展示并确认的[规格差异](features/request-relay/spec.md#重试相关的响应头)，`Retry-After` 去除两端 HTTP 可选空白后最多 128 字节。更长时省略该头，保留 429、错误码与请求标识。秒数仍不设数值上限。

同日，项目负责人授权沿用 GPT 建议的[错误体日志策略](architecture/relay.md#提交前的上游错误)。从错误体只记录读取字节数，不保存上游自报的错误类型、代码或消息。需要原状态码时使用查验命令。

### 访问 Key 管理命令

2026-12-12 项目负责人确认以下两项，归入[任务 02](features/request-relay/issues/02-non-stream-tracer.md)。

- [签发访问 Key](architecture/backend.md#签发访问-key) 时，允许 `app` 直接依赖 `accesskey`。
- [撤销访问 Key](architecture/runtime.md#本地测试访问-key) 时，使用签发命令返回的唯一记录 ID。前缀只用于展示。

### 空明细的表示

2026-12-13，项目负责人确认沿用[用量提取规则](architecture/persistence.md#用量提取规则)中的空明细处理。这样即使用量没有可保存的明细，仍能区分上游是否报告了有效的 Token 数。现有行为的验证见[任务 02 的过滤用例](features/request-relay/issues/02-non-stream-tracer.md#实施与验证)和[任务 05 的复测](features/request-relay/issues/05-usage-cases.md#复查后验证)。

## M01 待拍板

- **是否增加启动限制**　[任务 07 复查](features/request-relay/issues/07-timeouts.md#独立复查与处理)建议要求流式等头和空闲分别短于总时长，并考虑要求空闲长于单次写出。GPT 建议暂作部署提醒，保留现有校验和最先观察到的结束原因。新增限制会拒绝部分原可启动的配置，尚未采纳。

- **实测后定值**　[任务 07 末轮回归](features/request-relay/issues/07-timeouts.md#修正后复测)中，A3 首段送达和终态可查均满足初值。任务 06 中间一次首段超时的记录见[复查后验证](features/request-relay/issues/06-upstream-http-errors.md#复查后验证)。正式时限、取消传播时限以及非流式响应体、流式单行和单个事件的大小上限仍待确定，见[规格未定事项](features/request-relay/spec.md#未定事项)。
- **规格与实测差异**　[规格 B13](features/request-relay/spec.md#b-转发前拦截与数据库)写的是超过原生 `client_body_timeout`。[当前实现](architecture/runtime.md#nginx-代理)在它到期前主动返回 JSON。是否调整规格中的触发条件待项目负责人确认。
- **待验证**　04 已观察到 Write 失败和超时，未单独触发 Flush 失败。09 验证断开能否及时传到上游，11 测量持锁查验所需时间，12 核对排空到期后的连接和用量，13 核对真实上游报告用量的方式。

### V1 规划时再定

V1 上线前还需明确首个管理员的初始化方式、停用后既有 Key 的行为、用量上限的统计口径、首个日常客户端依赖的接口、是否强制注入 `include_usage`，以及响应中的 `model` 是否改写为对外模型名。

- **前端技术选型**：V1 规划时确定并写 ADR，前后端分离的总体方式见 [ADR-0004](adr/0004-frontend-backend-separation.md)。M01 没有网页，不受影响。
- **是否引入 Redis**：V1 设计登录会话、用量上限和限流时评估，引入时写 ADR。M01 不使用。
