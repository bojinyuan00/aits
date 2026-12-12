# AITS · AI Transit Station

AITS 是面向开发者的 Web AI 中转站。开发者把统一的地址和自己的访问 Key 填进客户端或脚本，就能调用已开放的模型。AITS 负责转发，记录每次请求的结果和用量。

第一阶段（M01）先在 Mac 上验证转发、流式响应和重启后查验。V1 再提供注册、登录、访问 Key 管理和网页查询。实施状态见[当前进度](docs/progress.md)。

## 在 Mac 上启动隔离验收

启动 Docker Desktop，安装 uv 0.12.17。在仓库根目录执行以下命令。首次运行会下载依赖和镜像，验收使用合成配置，无需准备 `.env`。

```sh
uv run --project acceptance --locked python acceptance/harness/compose.py up
```

入口检查通过并且服务就绪后输出 `up 通过`。任务 01 只提供工程骨架，尚不能调用模型。可用以下命令验证网关内部就绪路径返回 204、Nginx 不转发该路径，以及迁移失败时网关不能启动。

```sh
uv run --project acceptance --locked pytest -q acceptance
```

测试会重启验收服务，串行运行。结束后可用 `uv run --project acceptance --locked python acceptance/harness/compose.py down` 下线，保留验收卷。端口、数据卷和故障场景见[验收环境](docs/architecture/runtime.md#验收环境)。

Go 改动在 `backend/` 下运行 `./check.sh`。需要 Go 1.27.5 和支持 cgo 的 C 编译器，首次运行会在本地安装锁定版本的检查工具。

## 从哪里开始

- 想看前后端怎么配合，先看[两条访问路径](docs/architecture/layout.md#一次调用和一次网页查询)。
- 想知道一张任务要改哪些文件，查[任务与代码对照表](docs/architecture/layout.md#按任务找代码)。
- 想看具体目录，读[后端工程约定](docs/architecture/backend.md#后端目录)或 [V1 前端设计建议](docs/architecture/frontend.md#按功能组织页面)。

## 文档入口

全部文档的目录层级和作用见[文档地图](docs/README.md)。

| 文档 | 内容 |
| --- | --- |
| [AGENTS.md](AGENTS.md) | 协作规则、文档维护规则和技术约定 |
| [路线图](docs/roadmap.md) | 产品范围、阶段目标和里程碑 |
| [当前进度](docs/progress.md) | 当前阶段、待拍板事项、验证结论和下一步 |
| [术语表](GLOSSARY.md) | 项目术语 |
