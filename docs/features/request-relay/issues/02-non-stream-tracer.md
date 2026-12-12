# 02: 非流式最短链路

**Milestone:** M01

**Blocked by:** 01 工程骨架与验收环境

**Status:** ready-for-agent

**What to build:** 开发者用 `aits key create` 签发本地测试访问 Key，用 OpenAI Python SDK 经 Nginx 发起非流式请求，网关把对外模型换成上游模型后转发给假上游，客户端拿到与上游一致的响应和 `x-request-id`；按这个 `x-request-id` 用 `aits request show` 查到网关请求的终态、上游调用尝试和用量。Key 撤销后不能再用。本任务同时交付后续任务共用的基础：写出适配器、终态写入的主路径、用量提取的公共部分和出站连接的安全默认值。

- [ ] 按[签发访问 Key 的包分工](../../../architecture/backend.md#签发访问-key)，`app` 直接调用 `accesskey` 生成访问 Key，通过 `store` 保存记录，签发不经过 `relay`。
- [ ] 按[本地管理命令约定](../../../architecture/runtime.md#本地测试访问-key)验证 B3。用 `aits key create --name local-test --json` 返回的 `id` 执行 `aits key revoke <id>`，确认该 Key 失效、其他有效 Key 仍可用。展示前缀不能作为撤销参数。
- [ ] [A1、A7](../spec.md#a-正常与用量)，[B1–B3](../spec.md#b-转发前拦截与数据库) 通过。
- [ ] 请求处理链按[转发链路的处理顺序](../../../architecture/relay.md#处理顺序)执行：鉴权、读取请求体（10 MiB 上限）、解析校验、只改写 `model`、写入处理中记录、发送；`x-request-id` 在入口生成一次，客户端传入的同名头不采用。
- [ ] 出站连接采用已确认的默认值：只用 HTTP/1.1，不读环境变量中的代理，请求体不可重放，不跟随重定向，不转发客户端的凭据、幂等头和逐跳头。
- [ ] 写出适配器按后端约定接入 Gin：Flush 的错误能报告，Gin 的提交状态与实际路径一致；非流式响应以分块传输写出，终态写库完成后再结束响应。
- [ ] 终态写入在一个事务中更新两张表，核对两条更新各自的影响行数；“提交结果不明”的完整处理由 11 补齐。
- [ ] 三项 Token 精确解析为整数。A1 按[用量明细规则](../../../architecture/persistence.md#用量提取规则)核对 `usage_detail`，覆盖允许的父对象下的整数和零值、非整数、额外父对象以及过滤后无明细的情况。
- [ ] 鉴权和转发前写库受 `db_op_timeout` 约束，出站建连使用 `upstream_dial_timeout`。二者归入本任务的基础路径，07 再验证与整体时限的配合。
- [ ] `aits request show` 按[持久化的查验输出](../../../architecture/persistence.md#查验输出)输出，没有值的字段显式为 `null`；退出状态 0、2、3、1 可区分；每一轮读取两张表来自同一个快照；`--wait` 每轮取新快照。
- [ ] 每个网关请求在收尾处写一条汇总日志，不含正文、完整请求头、Key 明文、上游凭据和上游地址。

## 实施与验证

## Comments
