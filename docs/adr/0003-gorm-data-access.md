# 数据访问层使用 GORM

Status: Accepted · 2026-12-10

AITS 的数据访问层使用 GORM，配 PostgreSQL 的 pgx 驱动。项目负责人的理由是后端要用 Gin 框架开发，所以与 Gin 搭配使用 GORM，后续的账户、Key 和用量等功能都按这一组合开发。

## 已考虑方案

- **pgx 加 sqlc。** Antigravity 评审推荐这一方案：直接根据迁移 SQL 生成强类型查询，没有 ORM 的隐式行为，M01 只有三张表，更贴合精确的数据层。项目负责人选择了与 Gin 搭配的 GORM。

## 后果与代价

- GORM 的 `Updates(struct)` 默认跳过零值，而 M01 必须区分 Token 数的 `NULL` 与 `0`。使用规则写在 [AGENTS.md](../../AGENTS.md#技术约定)：不使用 `AutoMigrate`，可空列用指针，更新时显式指定列，并用测试覆盖。

## 重新评估的条件

- 数据层出现多次因 ORM 隐式行为导致的记账错误，或者关键查询大多只能用原生 SQL 编写。
