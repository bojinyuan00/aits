# AITS · AI Transit Station

AITS 是面向开发者的 Web AI 中转站。开发者把统一的地址和自己的访问 Key 填进客户端或脚本，就能调用已开放的模型。AITS 负责转发，记录每次请求的结果和用量。

第一阶段（M01）先在 Mac 上验证转发、流式响应和重启后查验。V1 再提供注册、登录、访问 Key 管理和网页查询。实施状态见[当前进度](docs/progress.md)。

## 在 Mac 上启动隔离验收

启动 Docker Desktop，准备 uv 0.12.17。从仓库根目录运行以下命令。验收使用合成配置，无需准备 `.env`。首次运行会下载依赖和镜像。

只想运行测试时可直接执行下方的 pytest 命令，用例会自行启动隔离环境。以下命令可单独检查服务能否启动。

```sh
uv run --project acceptance --locked python acceptance/harness/compose.py up
```

就绪后输出 `up 通过`。入口探测会产生一条带请求标识的 404 拦截记录，详见[验收环境](docs/architecture/runtime.md#验收环境)。

运行已有的全套黑盒用例，覆盖启动、迁移失败恢复、Key 管理、非流式转发、入口校验、上传边界、SSE、用量提取、上游错误处理和各阶段超时。测试会重启验收服务，请串行运行。

```sh
uv run --project acceptance --locked pytest -q acceptance
```

只看一次 SDK 调用和用量查验，可在仓库根目录运行 `uv run --project acceptance --locked pytest -q acceptance/tests/test_nonstream.py -k a1_sdk`。用例会签发临时 Key，经 Nginx 将 `aits-text` 转给假上游，核对返回的 `text`、请求标识和用量，结束后撤销 Key。

验证流式分片、首段延迟、错误帧和写出失败时，运行 `uv run --project acceptance --locked pytest -qs acceptance/tests/test_stream.py`。压力用例会让客户端暂停读取，使用有总量上限的合成数据。真实上游联调尚未执行。

核对缺失、零值、坏值和重复用量时，运行 `uv run --project acceptance --locked pytest -q acceptance/tests/test_usage.py`。用例逐项比对客户端收到的用量和 `aits request show` 的结果。非流式缺失用量 A7 仍在 `test_nonstream.py`。

核对上游 HTTP 错误、重试头、错误体读取和非流式响应边界时，运行 `uv run --project acceptance --locked pytest -qs acceptance/tests/test_upstream_errors.py`。C6 会打印静默、持续滴流、压缩滴流和达到上限后的实测耗时，单位为毫秒。测试方法和结果见[任务 06](docs/features/request-relay/issues/06-upstream-http-errors.md#实施与验证)。

验证保活与超时时，运行 `uv run --project acceptance --locked pytest -qs acceptance/tests/test_timeouts.py`。D3a、D3b 和 D15 自动切换配置并恢复，须独占隔离项目。单独复跑 D15 可指定 `'acceptance/tests/test_timeouts.py::test_timeout[d15]'`。计时输出列和应满足的区间见[任务 07](docs/features/request-relay/issues/07-timeouts.md#实施与验证)。若本机有多个 uv 版本，使用 `uv --version` 核对项目锁定版本。

测试结束后可用 `uv run --project acceptance --locked python acceptance/harness/compose.py down` 下线，保留验收卷。端口、数据卷和故障场景见[验收环境](docs/architecture/runtime.md#验收环境)。

Go 改动在 `backend/` 下运行 `./check.sh`。需要 Go 1.27.5 和支持 cgo 的 C 编译器，首次运行会在本地安装锁定版本的检查工具。

修改文档后在仓库根目录执行 `python3 scripts/check-docs.py`。如果修改了检查脚本，还需同步更新并执行 `python3 -B scripts/test_check_docs.py`。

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
