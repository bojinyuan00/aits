# 任务跟踪：本地 Markdown

AITS 的正式规格和实施任务以 Markdown 文件保存在 `docs/features/` 下，与代码一起纳入 Git。仓库虽然配置了 GitHub remote，但不使用 GitHub Issues。创建 GitHub Issue 须项目负责人明确授权，见 [AGENTS.md](../../AGENTS.md)。

## 路径覆盖

本节优先于技能正文。Matt 技能把正式规格或任务写到 `.scratch/<feature-slug>/` 时，一律改写到 `docs/features/<feature>/`。临时笔记和评审材料不受影响，仍放 `.scratch/`。

- 规格：`docs/features/<feature>/spec.md`
- 任务：`docs/features/<feature>/issues/<NN>-<slug>.md`，每张任务一份文件，从 `01` 开始编号，不合并成单个文件。
- 跨任务的联调、迁移或上线顺序较复杂时，可增加 `docs/features/<feature>/plan.md`。
- `<feature>` 用稳定的英文短名，例如 `request-relay`。目录按功能划分，不按里程碑划分，同一功能在后续里程碑继续演进时，修订同一份规格。
- `.scratch/` 只放临时笔记和评审材料，不放正式规格和任务。临时笔记的内容写入正式文档后，删除对应笔记，并把指向它的链接改到正式文档。评审材料作为决策依据保留。

## 技能要求“发布到任务跟踪”时

- **新功能的规格**：创建 `docs/features/<feature>/spec.md`，状态取值见下文“规格状态”。
- **已有规格**：不得整篇覆盖。先向项目负责人展示修订差异，确认后再修改。
- **任务**：按依赖顺序编号，被依赖的任务排在前面，写入 `issues/`。

## 规格状态

规格开头写 `**Milestone:**` 和 `**Status:**` 两行，`Status` 取值：

- `needs-review`：已写出或正在修订，等待项目负责人审阅。此时不拆任务，智能体也不按它开工。
- `ready-for-agent`：项目负责人已确认，可以用 `/to-tickets` 拆任务。确认的日期和范围记在规格的“已确认的决定”一节。

技能要求给新规格打 `ready-for-agent` 时，先写 `needs-review`，项目负责人确认后再改。确认后的规格又要修订时，先改回 `needs-review`，按“已有规格”的规则展示差异。规格正文的条目仍按 [AGENTS.md](../../AGENTS.md) 标注状态，确认前的方案按节标【建议】。

规格描述功能的当前行为和验收标准，不逐个里程碑抄录历史标准。某个里程碑当时按什么验收，通过进度页的验收记录查询，记录中链接当时规格的提交和对应任务。

## 任务文件格式

在 `to-tickets` 本地模板的基础上，增加必填的 `Milestone` 行：

```markdown
# <NN>: <任务标题>

**Milestone:** M01

**Blocked by:** 阻塞本任务的任务编号和标题，没有则写 "None (can start immediately)"

**Status:** ready-for-agent

**What to build:** 从使用者角度描述本任务打通的端到端行为。

- [ ] 验收条件 1
- [ ] 验收条件 2

## 实施与验证

## Comments
```

- `Status` 取值：`ready-for-agent`（可由智能体领取）、`ready-for-human`（需要人工处理）、`in-progress`、`done`、`wontfix`。当前未启用 `triage` 分类标签，以后启用时再补 `triage-labels.md`。
- `## 实施与验证` 记录实际改动、执行的检查命令、验证结果和相关提交。
- `## Comments` 按时间追加讨论记录。
- 任务拆分完成不等于开工。实施时间由项目负责人决定。

## 技能要求“获取相关任务”时

读取引用路径下的文件。通常由使用者直接给出路径或任务编号。

## 里程碑验收记录

一个里程碑的任务全部完成并通过验收后，在[进度页](../progress.md)记录验收结论，并链接当时规格的提交和相关任务。
