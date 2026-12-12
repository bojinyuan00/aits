# 01: 工程骨架与验收环境

**Milestone:** M01

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

**What to build:** 开发者在仓库根目录通过验收入口，用一条命令启动隔离的验收环境。迁移任务成功退出，网关核对迁移版本、完成启动清扫后才报告就绪。Nginx、网关、PostgreSQL 和假上游可用。Go 改动有统一的检查入口。本任务还不转发模型请求。

先看[仓库布局和本任务涉及的包](../../../architecture/layout.md#按任务找代码)，再对照[后端工程约定](../../../architecture/backend.md)、[运行环境](../../../architecture/runtime.md)和[规格](../spec.md)。G6 的失败迁移放置建议见[验收工程](../../../architecture/backend.md#验收工程)。

- [ ] 后端的模块、目录和包的依赖方向符合后端约定；统一检查入口从后端目录运行，确认 Go 为 1.27.5，依次执行格式检查、`go vet`、`golangci-lint` 和开启 cgo 的 `go test -race`，并核对 `goimports`、`golangci-lint` 的实际版本。
- [ ] 实测并在“实施与验证”中记录 Gin、GORM 及其 PostgreSQL 驱动、goose、YAML 库、UUIDv7 的来源、`goimports`、`golangci-lint`、Python 和 uv 的实际版本。
- [ ] 常规与验收的 Compose 文件、入库的合成环境文件和 `.env.example` 按运行环境设计编写；`gateway` 的上游值只经 `environment` 插值取得。
- [ ] 包装入口以白名单环境变量运行 Compose，固定项目名、配置文件和环境文件；启动前预检最终配置（上游指向假上游、数据卷属于验收项目、暴露的端口只绑定 `127.0.0.1`），不满足就拒绝启动，只输出结论、不打印配置内容。
- [ ] 迁移建好三张表，由一次性迁移服务以会话锁执行；网关先清扫再监听；`aits healthcheck` 经内部就绪路径判断，Nginx 不转发这个路径；`gateway` 依赖 `migrate` 成功，`nginx` 依赖 `gateway` 健康。
- [ ] 配置在启动时加载并校验，缺少当前子命令所需的配置时立即失败，错误信息不含配置值；收到 `SIGTERM` 能关闭监听并正常退出（带原因的排空由 12 实现）。
- [ ] Nginx 只为 `/v1/` 写一个 `location`，带运行环境要求的代理参数。
- [ ] 假上游能启动，有控制接口，能报告收到的调用次数，后续任务在此基础上扩展行为。
- [ ] 验收工程用 uv 锁定依赖（`uv run --locked`），pytest 用例能启动环境并断言各服务健康；虚拟环境和缓存目录加入 `.gitignore`。
- [ ] [G6](../spec.md#g-重启与中断) 先证明正常迁移后服务能就绪。再用独立的干净验收卷和一个故意失败、尚未应用过的迁移启动，确认失败来自预期迁移，`migrate` 非零退出，`gateway` 不启动或不就绪。复位后验证正常配置可再次启动。见[验收环境隔离](../../../architecture/runtime.md#验收环境)。
- [ ] Cursor 规则的加载：分别打开一个后端 Go 文件和一个不匹配的文件，记录规则是否按预期加载。

## 实施与验证

## Comments

- 2026-12-12 评审建议。先在配置设计中对齐[各时限名称与职责](../../../architecture/relay.md#超时与期限)和[两阶段停止](../../../architecture/backend.md#进程生命周期)，让并行任务共用同一套字段。各阶段按任务实现和校验，01 不提前实现转发或要求填写尚未使用的参数。
