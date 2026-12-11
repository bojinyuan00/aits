# AITS 项目协作

> 本文是项目的协作规则，人和 AI 智能体都遵守，包括工作流程、状态标注、文档维护规则、技术约定和保密要求。状态：生效中，规则变化时直接修订本文。

## 开始工作

- 先读[路线图](docs/roadmap.md)和[当前进度](docs/progress.md)。涉及具体功能时，再读对应规格和任务。
- 区分已确认的决定、评审建议和待验证的事实。按本轮授权推进讨论、文档或实现，项目负责人决定是否采纳建议和何时开工。
- 设计稿逐条标注状态：**【已确认】** 项目负责人已确认，附正式来源；**【建议】** 评审或设计建议，尚未拍板；**【待拍板】** 有多个方案，需要项目负责人取舍；**【待验证】** 需要实测确认的事实。
- 重要方案由 Codex 整理。按约定交给项目负责人选定模型的 Cursor 和 Antigravity 独立评审，保留各自的依据和分歧，汇总后由项目负责人决策。

## 文档与本地任务

- 每类信息只在一处正式维护，其他文档用链接指向它，不复制内容：

  | 信息 | 正式位置 |
  | --- | --- |
  | 产品范围、阶段目标和里程碑 | `docs/roadmap.md` |
  | 当前阶段、阻塞、验证结论和下一步 | `docs/progress.md` |
  | 功能的业务行为与验收标准 | `docs/features/<feature>/spec.md` |
  | 实施步骤与验证记录 | `docs/features/<feature>/issues/`，每张任务一份，注明 `Milestone`，例如 `Milestone: M01` |
  | 实现层设计，如运行拓扑、持久化和转发链路 | `docs/architecture/<主题>.md`，业务要求链接到路线图和规格 |
  | 长期决策及理由 | `docs/adr/`，写成 ADR |
  | 术语 | 根目录 `GLOSSARY.md` |
  | 临时笔记、草稿和评审材料 | `.scratch/`，不作为正式来源 |

- [文档地图](docs/README.md)按目录层级列出全部文档及其作用。新增、改名、搬移或删除文档时，在同一次变更中更新文档地图。
- 改动文档后运行 `python3 scripts/check-docs.py`，检查断链、失效锚点和文档地图漏项，通过后再提交。克隆仓库后执行一次 `git config core.hooksPath .githooks`，提交时会对暂存区的快照自动运行这项检查，未通过就拦下提交。修改检查脚本时同步更新 `scripts/test_check_docs.py` 并运行它。
- 新内容先放进已有文档的对应章节。已有文档容纳不了一个新主题时，再新建文档。
- 文件名用小写英文单词加短横线，ADR 用四位编号，任务用两位编号，正文用中文。每份文档开头说明本文的作用；设计稿、规格和临时笔记还要写明状态，例如“设计中”“已确认”。
- 影响业务行为、接口或部署方式的改动，应在同一次变更中更新对应文档。
- 正式规格和任务按本地任务配置生成，见 `docs/agents/issue-tracker.md`。修订已有正式规格时先展示差异。删除、搬移或整篇覆盖正式文档前须经项目负责人确认。

## 技术约定

- 后端是 Go 自研网关，使用 Gin 框架（[ADR-0001](docs/adr/0001-self-built-go-gateway.md)）。Go 使用官方仍在支持的 1.27 版本线，锁定具体补丁版本，构建镜像、`go.mod` 和本机开发环境保持一致。持久化使用 PostgreSQL（[ADR-0002](docs/adr/0002-postgresql-from-m01.md)）。以 Docker Compose 运行，Nginx 作为统一入口。
- 前后端分离，前端只通过 JSON API 与后端交互，实现方式见 [ADR-0004](docs/adr/0004-frontend-backend-separation.md)。仓库布局、后端的目录结构、包依赖方向和编码约定见[后端代码结构与工程约定](docs/architecture/backend.md)，编写后端代码前先读；`.cursor/rules/go-backend.mdc` 是它的摘要，编辑 `backend/` 下的 Go 文件时自动加载。
- 数据访问层使用 GORM，配 pgx 驱动（[ADR-0003](docs/adr/0003-gorm-data-access.md)），遵守以下规则：
  - 表结构只由迁移文件管理，不使用 `AutoMigrate`。
  - 可空列用指针类型映射，例如 Token 数，`NULL` 与 `0` 必须能区分。
  - 更新时用 `Select` 指定列或用 `map`，不依赖 `Updates(struct)` 跳过零值的行为。终态写入等关键语句可以写显式 SQL。
  - 区分 `NULL` 与 `0` 的读写要有测试覆盖。

## 仓库与保密

- 正式文档与代码一起纳入 Git。任务使用仓库内的 Markdown。推送、修改 Git remote 和创建 GitHub Issue 由项目负责人明确授权。
- 密钥、敏感日志和内部截图留在获准的环境中。跨工具评审使用脱敏简报，省略内部网关地址和凭据。

## Agent skills

### Issue tracker

正式规格和任务以本地 Markdown 保存在 `docs/features/<feature>/`，不使用 GitHub Issues。See `docs/agents/issue-tracker.md`.

### Domain docs

单上下文：根目录 `GLOSSARY.md` 加 `docs/adr/`。See `docs/agents/domain.md`.
