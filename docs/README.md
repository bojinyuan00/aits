# 文档地图

本页按目录层级列出 AITS 仓库里的每份文档和它的作用，点击文件名即可跳转。新增、改名、搬移或删除文档时，在同一次变更中更新本页，维护规则见 [AGENTS.md](../AGENTS.md#文档与本地任务)。`python3 scripts/check-docs.py` 会检查本页是否漏列文档，以及全部文档的链接能否跳转。

## 从哪里开始

- **了解项目**：先读[路线图](roadmap.md)和[当前进度](progress.md)，遇到不确定的名词查[术语表](../GLOSSARY.md)。
- **参与协作**：先读 [AGENTS.md](../AGENTS.md)，里面有工作流程、状态标注、文档规则和技术约定。
- **实现某个功能**：读对应的功能规格和任务，再读 `architecture/` 下的相关设计。
- **想知道某个决定的理由**：查 `adr/`。

## 目录

标注“尚未创建”的位置是约定好的存放路径，用到时再建。

- **`aits/`** 仓库根目录
  - [`README.md`](../README.md)：仓库首页，项目简介和文档入口
  - [`AGENTS.md`](../AGENTS.md)：协作规则，包括工作流程、状态标注、文档维护规则、技术约定和保密要求。人和 AI 智能体都遵守
  - [`GLOSSARY.md`](../GLOSSARY.md)：术语表，业务名词的唯一定义
  - **`docs/`** 正式文档
    - [`README.md`](README.md)：文档地图，即本页
    - [`roadmap.md`](roadmap.md)：产品方向、V1 范围、里程碑和各里程碑的验收要求
    - [`progress.md`](progress.md)：当前阶段、已拍板和待拍板的事项、阻塞和下一步
    - **`adr/`** 架构决策记录：每项长期决策及理由一份，编号递增，被取代时标注而不删除
      - [`0001-self-built-go-gateway.md`](adr/0001-self-built-go-gateway.md)：自研 Go 网关加 Gin，不基于现成的中转项目
      - [`0002-postgresql-from-m01.md`](adr/0002-postgresql-from-m01.md)：M01 起使用 PostgreSQL
      - [`0003-gorm-data-access.md`](adr/0003-gorm-data-access.md)：数据访问层使用 GORM 加 pgx
    - **`architecture/`** 实现层设计，按主题持续修订
      - [`runtime.md`](architecture/runtime.md)：运行环境，包括 Compose 服务拓扑、配置与密钥、Nginx 代理、健康检查、重启验收和镜像构建
      - [`persistence.md`](architecture/persistence.md)：PostgreSQL 持久化，包括表结构、状态枚举、用量提取规则、写入时机和迁移方式
      - [`relay.md`](architecture/relay.md)：转发链路，包括请求改写、请求头白名单、单次调用防护、超时分层和 SSE 处理
    - **`agents/`** AI 技能的仓库级配置
      - [`issue-tracker.md`](agents/issue-tracker.md)：规格和任务的存放路径、任务模板和状态取值
      - [`domain.md`](agents/domain.md)：术语表和 ADR 的读取与维护方式
    - **`features/`** 正式功能规格和实施任务（尚未创建）
      - `<feature>/spec.md`：一个功能的业务行为和验收标准
      - `<feature>/issues/<NN>-<slug>.md`：实施任务，每张一份，注明所属里程碑
    - **`ops/`** 运维文档（尚未创建，首次共享部署前编写），例如 `deployment.md`
  - **`.scratch/`** 临时笔记、草稿和评审材料，纳入 Git，但不是正式来源
    - **`request-relay/`**
      - [`spec-notes.md`](../.scratch/request-relay/spec-notes.md)：SSE 与错误验收草稿，用 `/to-spec` 生成正式规格时使用
    - **`reviews/`** 评审材料存档
      - [`m01-design-review-brief.md`](../.scratch/reviews/m01-design-review-brief.md)：M01 设计稿的脱敏评审简报
      - [`antigravity-m01-design-review.md`](../.scratch/reviews/antigravity-m01-design-review.md)：Antigravity 对 M01 设计稿的评审报告
