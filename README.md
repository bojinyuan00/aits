# AITS · AI Transit Station

AITS 是面向开发者的 Web AI 中转站。开发者把统一的地址和自己的访问 Key 填进客户端或脚本，就能调用已开放的模型。AITS 负责转发，记录每次请求的结果和用量。

第一阶段（M01）先在 Mac 上验证转发、流式响应和重启后查验。V1 再提供注册、登录、访问 Key 管理和网页查询。实施状态见[当前进度](docs/progress.md)。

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
