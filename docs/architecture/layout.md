# 代码目录指南

> 从一项任务找到要改的代码、配置和测试。M01 正在实施。目录树展示目标位置，标有【建议】的部分供评审，项目负责人确认后才成为约定。

## 仓库布局

**【已确认】** [ADR-0004](../adr/0004-frontend-backend-separation.md) 规定前后端同仓、各自构建。下图除 `frontend/` 外均已创建。[任务 01](../features/request-relay/issues/01-skeleton-and-acceptance-env.md) 搭建后端、部署和验收环境。V1 开发网页时再创建 `frontend/`。

```text
aits/
├── backend/                   Go 网关、管理命令和验收用的假上游
├── frontend/                  V1 网页，M01 不建占位
├── acceptance/                从客户端角度验收整套环境的 Python 工程
├── deploy/nginx/              统一入口的代理配置
├── compose.yaml               常规环境
├── compose.acceptance.yaml    验收覆盖配置
├── compose.acceptance.env     只含合成值，纳入 Git
├── .env.example               常规环境变量清单，不填真实值
├── scripts/                   仓库维护脚本，例如文档检查
└── docs/                      规格、任务、设计和决策
```

要找具体文件，请看[后端目录](backend.md#后端目录)、[前端目录建议](frontend.md#按功能组织页面)和[验收工程](backend.md#验收工程)。环境文件如何生效见[运行环境](runtime.md#验收环境)。

## 一次调用和一次网页查询

**【已确认】** 按[路线图](../roadmap.md)和 [ADR-0004](../adr/0004-frontend-backend-separation.md)，两种访问共用一个域名。两处 `gateway` 是同一个 Go 进程。箭头表示请求去向，Go 包允许导入谁另见[依赖表](backend.md#包的依赖方向)。

```text
M01 起，客户端用访问 Key 调用模型
客户端 → Nginx /v1/  → gateway 模型转发 → 上游
                                    └→ PostgreSQL 记录结果和用量

V1 起，用户打开网页，再用登录会话查询用量
浏览器 → Nginx        → 前端静态资源
浏览器 → Nginx /api/ → gateway 控制台   → PostgreSQL 查询已有记录
```

例如，用户用客户端调用模型，再到网页查这次用量。模型转发负责记录用量，控制台读取已有记录，查一次用量不会再调用模型。M01 还没有网页，先用 [`aits request show`](runtime.md#请求查验入口) 查验。V1 的页面和后端如何配合见[前端设计](frontend.md#从页面到后端)。

## 按任务找代码

**【建议】** 下表列出每张任务主要会碰到的位置。短包名均相对 `backend/internal/`，例如 `relay` 指 `backend/internal/relay/`。01 至 12 的黑盒用例按任务逐步放入 `acceptance/`。下表兼列已实现和规划中的位置。依赖、验收条件和完成情况以各张任务为准。

| 任务 | 先看哪里 | 容易放错的部分 |
| --- | --- | --- |
| [01 工程骨架](../features/request-relay/issues/01-skeleton-and-acceptance-env.md) | `backend/cmd/` 的两个入口，`cli`、`app`、`config`、`httpserver`、`store`、`migrations`、`fakeupstream` | 同步建好 Compose、`deploy/nginx/`、`acceptance/` 和后端检查入口。先跑通启动与就绪，转发留给 02 |
| [02 非流式](../features/request-relay/issues/02-non-stream-tracer.md) | `cli`、`app`、`accesskey`、`httpserver`、`relay`、`requestid`、`apierror`、`upstream`、`usage`、`store` | 首次交付写出适配器。管理命令见[签发时的包分工](backend.md#签发访问-key)和[按 ID 撤销](runtime.md#本地测试访问-key) |
| [03 入口拦截](../features/request-relay/issues/03-ingress-rejections.md) | `deploy/nginx/`、`httpserver`、`relay` | 区分 Nginx 自己的响应和到达网关后的拦截 |
| [04 流式转发](../features/request-relay/issues/04-stream-relay.md) | `sse`、`relay`、`httpserver` | `sse` 解析字节，`relay` 写出和收尾，真实连接验证适配器 |
| [05 用量](../features/request-relay/issues/05-usage-cases.md) | `usage`、`sse`、`relay` | 流式和非流式共用提取规则，经查验命令核对结果 |
| [06 上游错误](../features/request-relay/issues/06-upstream-http-errors.md) | `relay`、`upstream`、`apierror`、`config`、`fakeupstream` | 错误体受时间和字节数双重限制，非流式响应按解压后的大小检查 |
| [07 超时](../features/request-relay/issues/07-timeouts.md) | `config`、`upstream`、`relay`、`deploy/nginx/` | 对照[各时限的起止点](relay.md#超时与期限)，避免两处计时 |
| [08 流中异常](../features/request-relay/issues/08-stream-failures.md) | `sse`、`relay` | 坏事件的识别和向客户端写错误帧分开 |
| [09 客户端取消](../features/request-relay/issues/09-client-cancel.md) | `relay`、`upstream`、`fakeupstream` | 在假上游观察取消，经过真实 Nginx 测量 |
| [10 单次调用](../features/request-relay/issues/10-single-attempt-guard.md) | `acceptance/`、`fakeupstream`、`upstream` | 用连接标识和次数验证 02 的出站设置 |
| [11 写库故障](../features/request-relay/issues/11-db-faults-and-final-write.md) | `store`、`relay`、`acceptance/sql/` | 测试触发器只装在验收库，不能放进正式迁移 |
| [12 重启和停止](../features/request-relay/issues/12-restart-and-shutdown.md) | `app`、`relay`、`store`、根目录 Compose | `app` 管进程，单个请求继续用 04 的收尾流程 |
| [13 真实联调](../features/request-relay/issues/13-real-upstream-trial.md) | 任务内的实施与验证记录 | 获准后人工执行，真实凭据和调用不进入自动验收 |

### 01–07 已有的验收入口

| 要核对的行为 | 用例 | 相关实现 |
| --- | --- | --- |
| 启动、预检、清扫、G6 迁移失败恢复 | [test_startup.py](../../acceptance/tests/test_startup.py) | [Compose 包装入口](../../acceptance/harness/compose.py)、[失败迁移夹具](../../acceptance/fixtures/fail.sql) |
| A1、A7、B1–B3 和查验命令 | [test_nonstream.py](../../acceptance/tests/test_nonstream.py) | [共用验收辅助函数](../../acceptance/harness/relay.py)、[非流式处理](../../backend/internal/relay/nonstream.go) |
| B4–B9、B13、B14 和提交前半关闭 | [test_ingress.py](../../acceptance/tests/test_ingress.py) | [Nginx 上传检查](../../deploy/nginx/upload.js)、[网关读体与校验](../../backend/internal/relay/request.go) |
| A2、A3、D11、D13 和真实连接写出 | [test_stream.py](../../acceptance/tests/test_stream.py) | [流式处理](../../backend/internal/relay/stream.go)、[统一收尾](../../backend/internal/relay/finish.go)、[分帧单测](../../backend/internal/sse/decoder_test.go) |
| A5、A6、A8–A13 的用量输入与查验 | [test_usage.py](../../acceptance/tests/test_usage.py) | [用量提取、写库与查验路径](#已有的用量处理路径) |
| C1–C9 上游错误与非流式响应检查 | [test_upstream_errors.py](../../acceptance/tests/test_upstream_errors.py) | [错误映射和受限读取](../../backend/internal/relay/httperror.go)、[错误体](../../backend/internal/apierror/error.go)、[编码检查与解压](../../backend/internal/relay/responsebody.go)、[非流式检查](../../backend/internal/relay/nonstream.go)、[假上游](../../backend/internal/fakeupstream/httperror.go) |
| A4、D1–D5、D14–D16 和超时配置 | [test_timeouts.py](../../acceptance/tests/test_timeouts.py) | [阶段计时](../../backend/internal/relay/timeout.go)、[出站客户端](../../backend/internal/upstream/client.go)、[假上游超时场景](../../backend/internal/fakeupstream/timeout.go)、[配置切换](../../acceptance/harness/compose.py) |

### 已有的用量处理路径

任务 02 和 04 已接通以下路径。验收范围以各任务的实施记录为准。

- [非流式处理](../../backend/internal/relay/nonstream.go)和 [SSE 解码器](../../backend/internal/sse/decoder.go)共用 [`usage.Parse`](../../backend/internal/usage/usage.go)。解码器通过 `Usage()` 返回最后一份有效用量及有效份数。
- [流式处理](../../backend/internal/relay/stream.go)在有效份数增加时更新请求结果。两条路径都经 [`setUsage`](../../backend/internal/relay/forward.go) 填入用量，再由[收尾逻辑](../../backend/internal/relay/finish.go)调用 [`store.Finish`](../../backend/internal/store/requests.go) 写入终态。
- 查验时，[管理命令](../../backend/internal/app/manage.go)调用同一存储包的 `Snapshot`。核对数据库字段和输出时看[查验输出](persistence.md#查验输出)，核对假上游输入和返回内容时看[场景分派](../../backend/internal/fakeupstream/scenario.go)和[流式事件构造](../../backend/internal/fakeupstream/stream.go)。

## 哪些改动要一起看

**【建议】** 同时修改几个目录时，沿用户能观察到的行为检查一遍。

- **改了模型转发**，按[规格场景编号](../features/request-relay/spec.md#场景矩阵)找验收用例。需要模拟新响应时，改 `fakeupstream`，让它独立构造数据。
- **改了数据表**，看 `migrations` 的 SQL、`store` 的读写和查验输出。V1 还要看这次变化是否影响账户归属、权限或网页展示。
- **改了控制台接口**，从对应功能规格核对请求、响应、权限和错误，再检查前后端及验收用例。控制台和模型 API 各有入口，改一边时检查另一边仍按原路径工作。
