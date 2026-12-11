# M01 起使用 PostgreSQL

Status: Accepted · 2026-12-10

AITS 从 M01 起用 PostgreSQL 持久化访问 Key、网关请求和用量，以容器方式和网关一起部署。选型初稿曾建议 M01 先用 SQLite，因为单文件、无外部依赖，最便于在 Mac 本地验收。项目负责人改选 PostgreSQL，理由有三：团队用得熟，适合企业级的安全和运维要求，AITS 本来就按 Docker Compose 加 Nginx 的容器化方式部署。V1 开放公开注册后，还可能需要多实例共享写入，从一开始就用 PostgreSQL，可以省掉之后从 SQLite 迁移数据和改写存储层。

## 已考虑方案

- **M01 先用 SQLite。** 单文件，没有外部依赖，本地验收最简单。但 V1 很可能要换库，届时需要迁移数据并改写存储层。决策时的两路技术选型评审是在 SQLite 假设下做出的。

## 后果与代价

- M01 的本地环境多了一个数据库容器，需要处理迁移、健康检查和数据卷，见[运行环境](../architecture/runtime.md)和[持久化](../architecture/persistence.md)。
