# 01: 工程骨架与验收环境

**Milestone:** M01

**Blocked by:** None (can start immediately)

**Status:** done

工程与隔离验收部分已交付，基线提交 `04ca448`。下方 Cursor 编辑器自动加载一项仍未验证，保留未勾选状态。后续清扫修正见[任务 02 复查记录](02-non-stream-tracer.md#comments)。

**What to build:** 开发者在仓库根目录通过验收入口，用一条命令启动隔离的验收环境。迁移任务成功退出，网关核对迁移版本、完成启动清扫后才报告就绪。Nginx、网关、PostgreSQL 和假上游可用。Go 改动有统一的检查入口。本任务还不转发模型请求。

先看[仓库布局和本任务涉及的包](../../../architecture/layout.md#按任务找代码)，再对照[后端工程约定](../../../architecture/backend.md)、[运行环境](../../../architecture/runtime.md)和[规格](../spec.md)。G6 的失败迁移放置建议见[验收工程](../../../architecture/backend.md#验收工程)。

- [x] 后端的模块、目录和包的依赖方向符合后端约定；统一检查入口从后端目录运行，确认 Go 为 1.27.5，依次执行格式检查、`go vet`、`golangci-lint` 和开启 cgo 的 `go test -race`，并核对 `goimports`、`golangci-lint` 的实际版本。
- [x] 实测并在“实施与验证”中记录 Gin、GORM 及其 PostgreSQL 驱动、goose、YAML 库、UUIDv7 的来源、`goimports`、`golangci-lint`、Python 和 uv 的实际版本。
- [x] 常规与验收的 Compose 文件、入库的合成环境文件和 `.env.example` 按运行环境设计编写；`gateway` 的上游值只经 `environment` 插值取得。
- [x] 包装入口以白名单环境变量运行 Compose，固定项目名、配置文件和环境文件；启动前预检最终配置（上游指向假上游、数据卷属于验收项目、暴露的端口只绑定 `127.0.0.1`），不满足就拒绝启动，只输出结论、不打印配置内容。
- [x] 迁移建好三张表，由一次性迁移服务以会话锁执行；网关先清扫再监听；`aits healthcheck` 经内部就绪路径判断，Nginx 不转发这个路径；`gateway` 依赖 `migrate` 成功，`nginx` 依赖 `gateway` 健康。
- [x] 配置在启动时加载并校验，缺少当前子命令所需的配置时立即失败，错误信息不含配置值；收到 `SIGTERM` 能关闭监听并正常退出（带原因的排空由 12 实现）。
- [x] Nginx 只为 `/v1/` 写一个 `location`，带运行环境要求的代理参数。
- [x] 假上游能启动，有控制接口，能报告收到的调用次数，后续任务在此基础上扩展行为。
- [x] 验收工程用 uv 锁定依赖（`uv run --locked`），pytest 用例能启动环境并断言各服务健康；虚拟环境和缓存目录加入 `.gitignore`。
- [x] [G6](../spec.md#g-重启与中断) 先证明正常迁移后服务能就绪。再用独立的干净验收卷和一个故意失败、尚未应用过的迁移启动，确认失败来自预期迁移，`migrate` 非零退出，`gateway` 不启动或不就绪。复位后验证正常配置可再次启动。见[验收环境隔离](../../../architecture/runtime.md#验收环境)。
- [ ] Cursor 规则的加载：分别打开一个后端 Go 文件和一个不匹配的文件，记录规则是否按预期加载。

## 实施与验证

2026-12-12，Mac arm64。运行入口见[仓库说明](../../../../README.md#在-mac-上启动隔离验收)。本阶段只检查启动、隔离和恢复，不调用真实上游。

- 在仓库根目录运行 `uv run --project acceptance --locked pytest -q acceptance`，10 项通过。覆盖白名单和预检拒绝、四项服务健康、迁移退出码、内部就绪路径、假上游计数、配置失败脱敏、SIGTERM 停机与启动清扫。包装入口的 `up`、`restart`、`down` 也已分别运行，结束后保留原验收卷。
- G6 先确认正常启动，再用独立镜像和新卷故意让版本 2 失败。迁移非零退出，失败日志标明版本 2，库中最高版本仍为 1，临时表不存在，网关未启动。清理临时镜像和卷后，原项目再次就绪。
- 网关容器停止后，最初等待 3 秒和 10 秒均由验收客户端先超时。Nginx 到网关的连接期限改为 2 秒，连接未建立时返回 502 `gateway_unavailable`，复测通过。已连接后的 504 和读超时预算由任务 07 的 D15 验证。
- 在 `backend/` 执行 `./check.sh` 和 `go mod verify` 通过。Go 1.27.5，goimports v0.54.0，golangci-lint v2.16.0。9 个包的依赖方向经 `go list` 核对，race 模式编译通过，本阶段没有 Go 单测。用 `go doc uuid.NewV7` 核实标准库提供 UUIDv7，生成请求标识留给任务 02。
- 实际构建版本为 Gin v1.12.0、GORM v1.31.2、gorm.io/driver/postgres v1.6.3、pgx v5.12.0、goose v3.30.2、go.yaml.in/yaml/v3 v3.0.6。验收使用 uv 0.12.17、CPython 3.13.0、pytest 9.2.0、openai 3.66.0 和 Docker Compose v5.4.0。
- `python3 scripts/check-docs.py` 检查 44 份文档，`python3 -B scripts/test_check_docs.py` 通过 9 项。新增测试确认验收虚拟环境和缓存内的文档不会被误报。
- 【待验证】Cursor CLI 3.34.14。已分别打开 `backend/cmd/aits/main.go` 和根目录 `README.md`。用 Node 的 `path.matchesGlob` 读取规则中的模式核对，前者匹配、后者不匹配。两个编辑器窗口状态均未显示自动附加的规则，未向 Cursor 发送模型请求，不能据此确认模型实际收到的上下文。

本次镜像均为 linux/arm64。基础镜像记录仓库摘要，本地构建记录镜像 ID。

| 镜像 | SHA-256 |
| --- | --- |
| postgres:18-alpine（18.7） | `160c9d77c84f677c94b26bd4756374f9e5a482a2d225b727776e4d8ad864bf58` |
| nginx:1.30-alpine（1.30.9） | `f0727776f9401cbf050049551a438f4a5343b007220b14c9432af54a0bb9a849` |
| golang:1.27.5-alpine | `116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1` |
| alpine:3.23 | `469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2` |
| gateway 和 migrate | `0612deca9a2b172a29f924b574cd8288d73a7e107338531bdb475002d6788e6e` |
| fake-upstream | `fc9912139839365b49f5135075a2260028fa925b30fe4f86242da6777cc606d2` |

## Comments

- 2026-12-12 Antigravity Claude Opus 5.5 High 对 `04ca448` 做了只读复查，未发现阻塞任务 02 的技术问题。按阶段复查安排继续开发，Cursor 自动加载结果单列待验证，未认定通过。
- 复查后的改动包括重启前逐容器比对配置哈希、经 Nginx 探测网关路径、动态解析网关地址，以及按最高迁移版本加一生成 G6 失败迁移。清扫时若两表更新数不符，网关回滚并报告不一致，需先核查遗留记录，避免只修补一张表。仍未连接常规环境或真实上游。

- 2026-12-12 评审建议。先在配置设计中对齐[各时限名称与职责](../../../architecture/relay.md#超时与期限)和[两阶段停止](../../../architecture/backend.md#进程生命周期)，让并行任务共用同一套字段。各阶段按任务实现和校验，01 不提前实现转发或要求填写尚未使用的参数。
