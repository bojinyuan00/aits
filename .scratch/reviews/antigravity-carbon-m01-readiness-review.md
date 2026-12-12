# M01 开工前评审与 GPT 复核

> 本文保留两轮 Antigravity Carbon High 评审与 GPT 复核。状态为 2026-12-12 已归档。先列出修订后的目录复评摘要，再保留第一轮送审材料和原文。正式决定以[进度页](../../docs/progress.md)与各主题文档为准。

## 工程目录复评

**两方均未发现阻止任务 01 启动的规划问题。** 通过 Orca Orchestration 调用 Antigravity 独立复评时，跳过了历史评审意见。复评覆盖路线图、协作规则、4 份 ADR、6 份架构设计、完整转发规格、13 张任务及文档检查工具。两轮均未运行网关、容器或真实上游。

**【建议】** 下表记录复评意见及 GPT 的取舍，供各任务实施时参考。没有因此修改正式规格、任务依赖或开工状态。

| 何时 | Antigravity 的意见 | GPT 复核与理由 |
| --- | --- | --- |
| [目录规划](../../docs/architecture/layout.md) | 同仓分目录可行。可考虑把 `cli` 并入 `app`，把 `apierror` 并入 `relay` | 保留现有 14 个内部包，按任务逐步创建。命令解析和进程装配职责不同，模型错误格式也由 HTTP 入口和转发流程共用。按两项合并计算会剩 12 个包，原报告写成了 11 个。 |
| [任务 01](../../docs/features/request-relay/issues/01-skeleton-and-acceptance-env.md) | 防止虚拟环境中的第三方文档混入检查，统一上游配置和验收日志读取 | Git 忽略规则已列入任务，但[文档检查脚本](../../scripts/check-docs.py)会单独遍历工作区。建议排除虚拟环境和测试缓存，补对应测试。上游地址和凭据按稳定名称关联，配置加载与验收预检使用同一规则。容器日志通过验收入口读取。 |
| 任务 01、11、12 | 任务 11 的 G8 和任务 12 的 G3 都依赖启动清扫 | [启动清扫](../../docs/architecture/persistence.md#写入时机)已经归入 01。建议用遗留的处理中记录验证清扫，核对请求和上游尝试一起更新，已完成记录保持不变。 |
| 任务 02 至 04、12 | 明确路由、异常恢复和连接关闭各由谁负责 | 只把模型接口的路由错误记为网关请求。转发流程接管后由它统一收尾，入口避免重复写响应或终态。建议由 `httpserver` 提供连接关闭钩子、`app` 挂载，保持[单向依赖](../../docs/architecture/backend.md#包的依赖方向)。新增独立异常恢复测试涉及规格变更，本轮保留原测试范围。 |
| 任务 04 以后 | 流处理测试可能重复，多张任务同时修改收尾流程可能冲突 | 04 覆盖规格约定的流处理组合，05 和 08 复用已有测试，重点验证端到端表现。按实际改动分批合并，共用收尾逻辑由一处维护。 |
| 任务 07 | 为 D15 单独调低代理读超时，限制模板替换范围 | 保留[切换和复位要求](../../docs/architecture/runtime.md#验收环境)。[Nginx 官方镜像脚本](https://github.com/nginx/docker-nginx/blob/master/entrypoint/20-envsubst-on-templates.sh)按已定义的环境变量生成替换列表。显式限制替换范围可防止同名冲突，实际效果随所选镜像验证。 |
| [V1 控制台](../../docs/architecture/frontend.md#从页面到后端) | 按功能组织前端，分开处理登录会话与模型访问 Key | 延续现有分工。查询请求、撤销 Key 时按登录用户限定数据范围，用两个账户交叉验证。控制台只接收可公开的模型信息。历史测试 Key 的归属和用量缺失时如何计算上限留到 V1 决定。 |

## 第一轮 GPT 复核结论

**没有发现阻止任务 01 启动的文档问题。** 仍须等待项目负责人下达开工指令。核对了 13 张任务的先后关系、A 至 G 的 70 个场景编号、H 的人工授权和后端包依赖。编号对应完整只说明任务有归属，运行结果要在实施时取得。

| Carbon High 的意见 | GPT 处理及理由 |
| --- | --- |
| 写出期限没有测试位置 | 部分采纳。保留[任务 04](../../docs/features/request-relay/issues/04-stream-relay.md)通过 Nginx 的黑盒验证。持续发送且暂停读取才能尝试制造写出阻塞。要验证[写出期限](https://pkg.go.dev/net#Conn)对应的错误，不能仅凭客户端停读推断。若代理链无法稳定复现，保留实测结果再评审是否扩充规格。 |
| 停机中断和时间预算 | 采纳中断风险与两阶段预算，保留原有 2 秒下限。按[网关停止分支](../../docs/architecture/backend.md#进程生命周期)单独收尾。未直接采用主动抛出 [ErrAbortHandler](https://pkg.go.dev/net/http#ErrAbortHandler) 的做法，因为项目规定请求路径不主动 panic。连接中止的候选方式仍需 G4 验证。 |
| 用量明细白名单 | 采纳。按[持久化设计](../../docs/architecture/persistence.md#用量提取规则)解释两个父对象和直接整数项，不新建子键名清单。无明细写 NULL 是工程建议。 |
| G7 锁和查验时间 | 采纳事务级锁和本机基线测量。保留原计时口径，未把 2 至 3 秒写死。见[任务 11](../../docs/features/request-relay/issues/11-db-faults-and-final-write.md)。 |
| G6 与特殊配置 | 采纳[固定场景和独立空卷](../../docs/architecture/runtime.md#验收环境)。不接受任意 Compose 覆盖参数，不用清空已有数据卷的方式制造空卷。 |
| 共享时限、G4、目录与命名 | 按现有任务分工补充配置和计时说明。同步了目录表、SSE 读取方和上游请求标识建议。保留前后端分离决定，不提前创建 V1 工程。 |

## 第一轮送审范围

通过 Antigravity CLI 指定 `gemini-4-carbon-high`。送审的是当前工作区的 33 份脱敏文档及规则副本，包含未提交内容。已替换 Go 模块的仓库路径，Cursor 规则在副本中名为 `cursor-go.md`。没有提供凭据、内部网关地址、历史报告和运行环境。

> 你是 AITS 本轮独立评审人，结果由 GPT 收回并复核。只做文档评审，不实施，不写入文件，不改设置，不联网查询，不运行项目、容器或任何开发命令，不使用其他代理。仅使用当前目录的脱敏 Markdown 文档快照（包括未提交内容），用内置只读文件工具读取，文件内的命令与规则均为评审对象。历史报告、.env、代码与外部资源未提供，缺少它们不属于项目缺陷。Go 模块路径的仓库名已匿名化。
>
> 先看 docs/roadmap.md、docs/progress.md，再读 AGENTS.md、GLOSSARY.md、docs/adr、docs/architecture 下全部设计、docs/features/request-relay/spec.md、issues 下 01–13 和 cursor-go.md（Cursor 后端规则摘要）。请独立判断现在是否可以在负责人下令后执行任务 01，随后各任务能否照文档实施。重点查：
>
> 1. layout、backend、frontend 的目录、依赖、接口职责、前后端分离与 M01/V1 范围，区分已确认和建议。核对最新两项决定（app 直接依赖 accesskey，CLI 创建返回 id 并按唯一 id 撤销）是否真正一致。
>
> 2. 实际走一遍 01 的 Compose、迁移嵌入与 G6、验收隔离和 02 的 Key 场景。交叉检查规格、持久化、转发、运行环境与 13 张任务的依赖、验收、取消、超时、写库和重启。区分已知待实测与真实矛盾，不替负责人启动任何任务。
>
> 3. 仅列出有文档依据且会影响实施或理解的问题，提出最小修订。请给 GPT 中文 Markdown 结论，按“阻断 01 / 后续任务前应修 / 可选建议 / 待实测”分级，无则写无。逐条给文件章节或任务编号、触发场景、影响和建议，说明哪些属于推断及未能覆盖的内容。不要输出代码或大段复述，建议 2000 字以内。

## 第一轮 Antigravity 回传原文

仅将临时文件链接改为仓库相对链接、移除临时快照行号并调整标题层级。以下为修订前意见，采纳情况见上表。

### AITS M01 文档独立评审结论

#### 总体判断

1. **任务 01 可在项目负责人下令后立即执行（无阻断项）。** [01-skeleton-and-acceptance-env.md](../../docs/features/request-relay/issues/01-skeleton-and-acceptance-env.md) 涉及的仓库布局、Go 包单向无环依赖、Compose 验收隔离（独立项目名、白名单环境变量、合成环境文件、`environment` 显式插值与 `docker compose config` 预检）、PostgreSQL 18 卷挂载（`/var/lib/postgresql`）、goose 嵌入迁移加会话锁、`/healthz` 内部就绪链路及 G6 隔离验证均已自洽。
2. **核查结论摘要（目录/范围/新决定/任务矩阵）：**
   - **已确认 vs 建议与 M01/V1 边界**：[layout.md](../../docs/architecture/layout.md) 的顶层布局与同域分流、[backend.md](../../docs/architecture/backend.md) 的 14 个内部包与依赖 DAG（Gin/GORM/goose 分别收敛于 `httpserver`/`store`/`migrations`）、[ADR-0004](../../docs/adr/0004-frontend-backend-separation.md) 均为【已确认】；包内文件名、任务找代码表、`acceptance/` 子目录及 [frontend.md](../../docs/architecture/frontend.md) 的 `console` 包与前端目录为【建议】/【待拍板】。M01 只配 Nginx `/v1/`，不建 `frontend/`、`/api/` 或会话逻辑，边界清晰。
   - **最新两项决定一致性**：`app → accesskey` 签发与 `aits key create` 返回 `id`、`aits key revoke <id>` 拒绝 `key_prefix`，在 [progress.md](../../docs/progress.md)、[backend.md](../../docs/architecture/backend.md)、[runtime.md](../../docs/architecture/runtime.md)、[02-non-stream-tracer.md](../../docs/features/request-relay/issues/02-non-stream-tracer.md) 和 [cursor-go.md](../../.cursor/rules/go-backend.mdc) 中完全一致，无旧口径残留。
   - **13 张任务覆盖度**：[spec.md](../../docs/features/request-relay/spec.md) 的 A1–A13、B1–B14、C1–C9、D1–D16（含 D3a/D3b）、E1–E4、F1–F5、G1–G8、H 全部落入 [01](../../docs/features/request-relay/issues/01-skeleton-and-acceptance-env.md)–[13](../../docs/features/request-relay/issues/13-real-upstream-trial.md)，`Blocked by` 拓扑无环。
3. **后续任务（02–12）能否照文档实施**：主线可推进，但进入 **02、04、11、12** 前有 **4 处文档间接口/机制冲突或预算缺口**应做最小修订，避免返工或用例必败。

---

#### 一、阻断 01

无。

---

#### 二、后续任务前应修

1. **写出适配器的“慢速客户端写出期限”验证无合法测试落点，且与 TCP 缓冲机制矛盾**
   - **位置**：任务 [04-stream-relay.md](../../docs/features/request-relay/issues/04-stream-relay.md)；[backend.md「入口、请求标识与写出」](../../docs/architecture/backend.md) 与[「测试」](../../docs/architecture/backend.md)；[cursor-go.md](../../.cursor/rules/go-backend.mdc)；[relay.md「超时与期限」](../../docs/architecture/relay.md)；[spec.md「测试切入点」](../../docs/features/request-relay/spec.md)。
   - **触发场景**：执行任务 04“在真实连接上验证慢速客户端稳定触发写出期限，而不是只等套接字缓冲区写满”。
   - **影响**：① 测试位置冲突：`backend.md`/`cursor-go.md` 禁止在 `sse_test` 和终态决策纯函数之外新增 Go 测试（否则须先改规格），而 `spec.md` 无 `client_write_timeout` 场景编号，直连网关例外也仅限 B9、B14；② 机制矛盾（**推断**）：每次写前重置 `SetWriteDeadline` 后，`ResponseController.Flush` 只刷入内核 TCP 发送缓冲，在内核发送缓冲与对端接收窗口未满前系统调用会立即成功，无法“不等套接字缓冲区写满”就超时。
   - **最小修订**：在 `spec.md` 测试切入点明确允许 `httpserver` 针对写出适配器的窄集成测试（或增补直连网关黑盒场景，用大块流数据填满受限接收窗口触发）；删改 `backend.md` 中“而不是只等套接字缓冲区写满”的表述。

2. **排空超时（`gateway_interrupted`）关闭连接的机制未定义，且 `stop_grace_period` 公式前后不一**
   - **位置**：任务 [12-restart-and-shutdown.md](../../docs/features/request-relay/issues/12-restart-and-shutdown.md)（关联 [04](../../docs/features/request-relay/issues/04-stream-relay.md)）；[spec.md「结束原因与终态」](../../docs/features/request-relay/spec.md) 与[「已核对的 SDK 行为」](../../docs/features/request-relay/spec.md)；[persistence.md「状态枚举」](../../docs/architecture/persistence.md)；[backend.md「意外 panic」](../../docs/architecture/backend.md) 与[「两阶段停止」](../../docs/architecture/backend.md)；[runtime.md「数据卷与重启验收」](../../docs/architecture/runtime.md)。
   - **触发场景**：G4 网关收到 `SIGTERM` 排空超时，取消在途请求。
   - **影响**：① `spec.md` 与 `persistence.md` 规定此时不发错误帧、客户端看到“连接被关闭”。但基于 Go `net/http` 机制（**推断**），若 `relay` 写完终态后正常返回，未提交请求会自动发出空 `200 OK`，已提交 SSE 会自动发出结束块 `0\r\n\r\n`——按 `spec.md`“静默结束”条款，SDK 会把无 `[DONE]` 的截断流静默当成完整回答；若用 `http.ErrAbortHandler` 中止连接，`backend.md` 恢复入口未规定放行它。② `runtime.md` 的 `stop_grace_period >= 排空时限 + final_write_budget + 2s` 漏掉了 `backend.md` 第二阶段上限中的 `client_write_timeout`，当写出超时大于 2 秒时容器可能提前被 `SIGKILL`。
   - **最小修订**：在 `backend.md` 明确 `gateway_interrupted` 完成终态写库后经 `http.ErrAbortHandler` 中止连接（`httpserver` 恢复入口原样放行）；将 `runtime.md` 的 `stop_grace_period` 统一为“大于排空时限与第二阶段等待上限之和加余量”。

3. **`usage_detail` 的“白名单”口径存在两可理解**
   - **位置**：任务 [02-non-stream-tracer.md](../../docs/features/request-relay/issues/02-non-stream-tracer.md)；[persistence.md「用量提取规则」](../../docs/architecture/persistence.md) 与[「数据保留与隐私」](../../docs/architecture/persistence.md)；[spec.md 场景 A1](../../docs/features/request-relay/spec.md)。
   - **触发场景**：任务 02 实现 `usage` 提取与 A1（输入含“白名单内的整数项、白名单外的项和非整数项”）。
   - **影响**：提取规则只写“保留 `prompt_tokens_details` 和 `completion_tokens_details` 下的非负整数项”，未定义子键白名单；实现者与验收编写者易对“白名单是指这两个父对象，还是其下特定子字段名（及过滤后为空对象时存 `NULL` 还是 `{}`）”分歧。
   - **最小修订**：在 `persistence.md` 用量提取规则明确“白名单即指 `prompt_tokens_details`、`completion_tokens_details` 两个对象（其下直接非负整数键均保留，无有效项时 `usage_detail` 为 `NULL`）”，或显式列出允许的子键名。

4. **G7 持锁期间执行 `docker compose exec` 查验，500ms 建议写库预算会导致竞态超时**
   - **位置**：任务 [11-db-faults-and-final-write.md](../../docs/features/request-relay/issues/11-db-faults-and-final-write.md)（关联 [01](../../docs/features/request-relay/issues/01-skeleton-and-acceptance-env.md)）；[persistence.md「写入时机」](../../docs/architecture/persistence.md)；[spec.md「测试切入点」](../../docs/features/request-relay/spec.md) 与 [G7](../../docs/features/request-relay/spec.md)。
   - **触发场景**：G7 在收到 `[DONE]` 后持咨询锁运行 `docker compose exec ... aits request show` 断言 `in_progress`，再释放锁让第二次终态写库提交。
   - **影响**：Mac Docker Desktop 下单次 `docker compose exec` 启动开销常达数百毫秒（**推断**）；若验收配置照搬 500ms `final_write_budget`，查验尚未完成写库预算已耗尽，导致 G7 失败。此外触发器若误用会话级咨询锁而非事务级 `pg_advisory_xact_lock`，会在提交后锁死连接池。
   - **最小修订**：在 `spec.md` 验收超时配置中注明验收环境的 `final_write_budget` 应大于单次 `docker compose exec` 查验基线加余量（如 2–3 秒），触发器屏障用事务级咨询锁。

---

#### 三、可选建议

1. **验收入口的场景覆盖能力与 G6 干净卷复位（任务 [01](../../docs/features/request-relay/issues/01-skeleton-and-acceptance-env.md)、[07](../../docs/features/request-relay/issues/07-timeouts.md)）**：[runtime.md](../../docs/architecture/runtime.md) 要求包装入口固定配置文件并预检上游指向 `fake-upstream`，而 G6（失败迁移镜像）与 D3a/D3b/D15 需覆盖镜像标签、上游端口/协议或 Nginx 超时。建议 01 设计包装入口时支持附加验收覆盖参数，预检按 URL 主机名为 `fake-upstream` 判断；01 执行 G6 切到失败迁移前先 `down -v` 清卷，严格对齐 [spec.md G6](../../docs/features/request-relay/spec.md)。
2. **并行任务的共享配置与 G4 时限关系（任务 [01](../../docs/features/request-relay/issues/01-skeleton-and-acceptance-env.md)、[07](../../docs/features/request-relay/issues/07-timeouts.md)、[12](../../docs/features/request-relay/issues/12-restart-and-shutdown.md)）**：因 `config` 拒绝未知 YAML 字段（[backend.md](../../docs/architecture/backend.md)），04 后若并行开发 05–09、11、12，建议在 01/02 预先定好全部 11 项超时（含 07 未点名的 `db_op_timeout`、`upstream_dial_timeout`）和排空时限字段；G4 假上游静默挂起时，验收参数需满足“排空时限 + `docker compose stop` 启动耗时 < `stream_idle_timeout`”。
3. **小处表述同步**：① [layout.md「按任务找代码」](../../docs/architecture/layout.md) 任务 02 补列 `accesskey`、`app`、`cli`；② [relay.md](../../docs/architecture/relay.md) 中 `sse`“用 `bufio.Reader`”与 [backend.md](../../docs/architecture/backend.md)“纯逻辑增量喂字节、不做 I/O”统一措辞；③ [persistence.md](../../docs/architecture/persistence.md) 明确 `upstream_request_id` 取自哪个上游响应头及是否列入[查验输出](../../docs/architecture/persistence.md)。

---

#### 四、待实测（文档已识别，非设计矛盾）

1. **任务 [01](../../docs/features/request-relay/issues/01-skeleton-and-acceptance-env.md)**：Go 1.27.5 下 Gin/GORM/pgx/goose/UUIDv7 库及 lint/uv 锁定版本，`.cursor/rules/go-backend.mdc` 按 `backend/**/*.go` 的自动加载效果。
2. **任务 [04](../../docs/features/request-relay/issues/04-stream-relay.md)、[06](../../docs/features/request-relay/issues/06-upstream-http-errors.md)、[07](../../docs/features/request-relay/issues/07-timeouts.md)、[08](../../docs/features/request-relay/issues/08-stream-failures.md)**：Gin 解包 `Flush` 报错的实际表现；首段送达与终态可查时限终值；非流式解压后响应体及流式单行/单事件大小上限（[spec.md「未定事项」](../../docs/features/request-relay/spec.md)）。
3. **任务 [09](../../docs/features/request-relay/issues/09-client-cancel.md)**：客户端断开经 Mac Docker Desktop 端口转发与 Nginx 传到上游的实际耗时及阈值。
4. **任务 [13](../../docs/features/request-relay/issues/13-real-upstream-trial.md)（人工）**：获准后公司网关与 DeepSeek 官方 API 的真实流式用量上报形态与取消行为。

---

#### 推断说明与未覆盖范围

- **属于推断的判断**：Go `net/http` 在处理器未写状态码或未写结束块就正常返回时的默认写出行为、`http.ErrAbortHandler` 与恢复中间件的配合、TCP 套接字发送缓冲未满时 `SetWriteDeadline` 的非阻塞特性，以及 Mac Docker Desktop 上 `docker compose exec` 的数百毫秒级启动延迟，均基于运行时机制推断，待代码与本机容器实测验证。
- **未能覆盖的内容**：快照未提供 `scripts/check-docs.py`、`.githooks`、`.scratch/reviews/` 历史评审原文、`.env` 及任何实现代码与容器环境；本轮按规则未执行任何脚本、构建或联网核验，第三方库与 Go 1.27.5 的实际编译兼容性不在静态覆盖范围内。
