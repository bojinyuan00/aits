# 文档地图

本页按目录层级列出 AITS 仓库里的每份文档和它的作用，点击文件名即可跳转。新增、改名、搬移或删除文档时，在同一次变更中更新本页，维护规则见 [AGENTS.md](../AGENTS.md#文档与本地任务)。`python3 scripts/check-docs.py` 会检查本页是否漏列文档，以及全部文档的链接能否跳转。

## 从哪里开始

- **了解项目**：先读[路线图](roadmap.md)和[当前进度](progress.md)，遇到不确定的名词查[术语表](../GLOSSARY.md)。
- **参与协作**：先读 [AGENTS.md](../AGENTS.md)，里面有工作流程、状态标注、文档规则和技术约定。
- **了解代码怎么放**，从[代码目录指南](architecture/layout.md)看前后端、部署和验收怎样配合。
- **实现某个功能**，读对应规格和任务，再[按任务找代码](architecture/layout.md#按任务找代码)，查看相关设计。
- **想知道某个决定的理由**：查 `adr/`。

## 目录

标注“尚未创建”的位置是约定好的存放路径，用到时再建。

- **`aits/`** 仓库根目录
  - [`README.md`](../README.md)：仓库首页，项目简介和文档入口
  - [`AGENTS.md`](../AGENTS.md)：协作规则，包括工作流程、状态标注、文档维护规则、技术约定和保密要求。人和 AI 智能体都遵守
  - [`GLOSSARY.md`](../GLOSSARY.md)：术语表，业务名词的唯一定义
  - **`.cursor/rules/`** Cursor 规则，是正式文档的摘要，与正式文档不一致时以正式文档为准
    - [`go-backend.mdc`](../.cursor/rules/go-backend.mdc)：后端规则摘要，匹配 `backend/**/*.go`，任务 01 已核对匹配模式，编辑器自动加载仍待验证
  - **`backend/`、`acceptance/`、`deploy/`** 已有工程骨架，`frontend/` 留到 V1，详见下文的 `architecture/layout.md`
  - **`docs/`** 正式文档
    - [`README.md`](README.md)：文档地图，即本页
    - [`roadmap.md`](roadmap.md)：产品方向、V1 范围、里程碑和各里程碑的验收要求
    - [`progress.md`](progress.md)：当前阶段、已拍板和待拍板的事项、阻塞和下一步
    - **`adr/`** 架构决策记录：每项长期决策及理由一份，编号递增，被取代时标注而不删除
      - [`0001-self-built-go-gateway.md`](adr/0001-self-built-go-gateway.md)：自研 Go 网关加 Gin，不基于现成的中转项目
      - [`0002-postgresql-from-m01.md`](adr/0002-postgresql-from-m01.md)：M01 起使用 PostgreSQL
      - [`0003-gorm-data-access.md`](adr/0003-gorm-data-access.md)：数据访问层使用 GORM 加 pgx
      - [`0004-frontend-backend-separation.md`](adr/0004-frontend-backend-separation.md)：前后端分离，同一仓库按目录划分，Nginx 同域按路径分流
    - **`architecture/`** 实现层设计，按主题持续修订
      - [`layout.md`](architecture/layout.md)：仓库布局、两条访问路径和 M01 任务与代码对照表
      - [`backend.md`](architecture/backend.md)：Go 包、依赖方向、关键接口、编码与测试约定、验收工程
      - [`frontend.md`](architecture/frontend.md)：V1 网页的目录建议、页面与控制台后端的分工、接口改动示例
      - [`runtime.md`](architecture/runtime.md)：运行环境，包括 Compose 服务拓扑、配置与密钥、Nginx 代理、健康检查、重启验收和镜像构建
      - [`persistence.md`](architecture/persistence.md)：PostgreSQL 持久化，包括表结构、状态枚举、用量提取规则、写入时机和迁移方式
      - [`relay.md`](architecture/relay.md)：转发链路，包括请求改写、请求头白名单、单次调用防护、超时分层和 SSE 处理
    - **`agents/`** AI 技能的仓库级配置
      - [`issue-tracker.md`](agents/issue-tracker.md)：规格和任务的存放路径、任务模板，以及规格和任务的状态取值
      - [`domain.md`](agents/domain.md)：术语表和 ADR 的读取与维护方式
    - **`features/`** 正式功能规格和实施任务。每个功能一个目录，`spec.md` 写业务行为和验收标准，`issues/<NN>-<slug>.md` 是实施任务，每张一份，注明所属里程碑
      - **`request-relay/`** 单上游请求转发
        - [`spec.md`](features/request-relay/spec.md)：M01 的转发规格，包括用户故事、错误契约、结束原因与终态、测试切入点和验收场景矩阵。当前状态 `ready-for-agent`
        - **`issues/`** M01 实施任务，按依赖顺序编号
          - [`01-skeleton-and-acceptance-env.md`](features/request-relay/issues/01-skeleton-and-acceptance-env.md)：工程骨架与验收环境
          - [`02-non-stream-tracer.md`](features/request-relay/issues/02-non-stream-tracer.md)：非流式最短链路
          - [`03-ingress-rejections.md`](features/request-relay/issues/03-ingress-rejections.md)：入口拦截与请求校验
          - [`04-stream-relay.md`](features/request-relay/issues/04-stream-relay.md)：流式转发与流处理模块
          - [`05-usage-cases.md`](features/request-relay/issues/05-usage-cases.md)：用量提取的完整用例
          - [`06-upstream-http-errors.md`](features/request-relay/issues/06-upstream-http-errors.md)：上游 HTTP 错误与非流式响应检查
          - [`07-timeouts.md`](features/request-relay/issues/07-timeouts.md)：超时
          - [`08-stream-failures.md`](features/request-relay/issues/08-stream-failures.md)：流中异常
          - [`09-client-cancel.md`](features/request-relay/issues/09-client-cancel.md)：客户端取消
          - [`10-single-attempt-guard.md`](features/request-relay/issues/10-single-attempt-guard.md)：单次调用防护
          - [`11-db-faults-and-final-write.md`](features/request-relay/issues/11-db-faults-and-final-write.md)：写库故障与终态写入
          - [`12-restart-and-shutdown.md`](features/request-relay/issues/12-restart-and-shutdown.md)：重启、强杀与优雅停止
          - [`13-real-upstream-trial.md`](features/request-relay/issues/13-real-upstream-trial.md)：真实上游联调，人工执行
    - **`ops/`** 运维文档（尚未创建，首次共享部署前编写），例如 `deployment.md`
  - **`.scratch/`** 临时笔记、草稿和评审材料，纳入 Git，但不是正式来源
    - **`reviews/`** 评审材料存档
      - [`m01-design-review-brief.md`](../.scratch/reviews/m01-design-review-brief.md)：M01 设计稿第一轮的脱敏评审简报
      - [`m01-design-review-r2-brief.md`](../.scratch/reviews/m01-design-review-r2-brief.md)：M01 修订稿第二轮的脱敏评审简报，交 GPT 评审
      - [`antigravity-m01-design-review.md`](../.scratch/reviews/antigravity-m01-design-review.md)：Antigravity 对 M01 设计稿的第一轮评审报告
      - [`gpt-m01-design-review-r2.md`](../.scratch/reviews/gpt-m01-design-review-r2.md)：GPT 对 M01 修订稿的第二轮评审报告
      - [`gpt-m01-design-recheck.md`](../.scratch/reviews/gpt-m01-design-recheck.md)：GPT 对第二轮修订的复核报告
      - [`request-relay-spec-review-brief.md`](../.scratch/reviews/request-relay-spec-review-brief.md)：request-relay 正式规格的脱敏评审简报，交 GPT 审阅
      - [`gpt-request-relay-spec-review.md`](../.scratch/reviews/gpt-request-relay-spec-review.md)：GPT 对 request-relay 正式规格的审阅报告
      - [`backend-conventions-review-brief.md`](../.scratch/reviews/backend-conventions-review-brief.md)：前后端分离 ADR 与后端工程约定的脱敏评审简报，交 GPT 评审
      - [`gpt-backend-conventions-review.md`](../.scratch/reviews/gpt-backend-conventions-review.md)：GPT 对前后端分离 ADR 与后端工程约定的评审报告
      - [`backend-conventions-recheck-brief.md`](../.scratch/reviews/backend-conventions-recheck-brief.md)：后端工程约定修订后的脱敏复核简报，交 GPT 复核
      - [`gpt-backend-conventions-recheck.md`](../.scratch/reviews/gpt-backend-conventions-recheck.md)：GPT 对修订后的后端工程约定和 13 张任务拆分的复核报告
      - [`antigravity-carbon-m01-readiness-review.md`](../.scratch/reviews/antigravity-carbon-m01-readiness-review.md)：Antigravity Carbon High 的开工前评审、工程目录复评摘要与 GPT 复核
