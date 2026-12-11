# 05: 用量提取的完整用例

**Milestone:** M01

**Blocked by:** 04 流式转发与流处理模块

**Status:** ready-for-agent

**What to build:** 上游以各种形态报告用量时，包括缺失、全为 `null`、真实的 0、缺项、重复、坏值、后到的份数字段更少或无效，查验结果都与规格一致：区分 `NULL` 与 `0`，坏项不推算，取最后一份有效用量。规则见[持久化的用量提取规则](../../../architecture/persistence.md#用量提取规则)。

- [ ] [A5、A6、A8–A13](../spec.md#a-正常与用量) 通过，流式和非流式共用同一套规则。
- [ ] 显式的 `null`、整数 `0` 和字段缺失分别单独断言，查验命令不补默认值。
- [ ] 整数按原值记录，不经过浮点数转换；超出 BIGINT 的值记为 `NULL`。
- [ ] `usage_chunk_count` 与规格一致。

## 实施与验证

## Comments
