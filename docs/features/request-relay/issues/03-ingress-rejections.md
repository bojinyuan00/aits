# 03: 入口拦截与请求校验

**Milestone:** M01

**Blocked by:** 02 非流式最短链路

**Status:** ready-for-agent

**What to build:** 客户端请求的路径、方法、媒体类型、请求体格式或字段不对，或者请求体过大、上传停顿时，收到规格规定的 JSON 错误，而不是 HTML 页面。网关返回的错误带 `x-request-id`，并记为已拦截的网关请求；Nginx 自产的错误没有 `x-request-id`，也不产生记录。错误码见规格的[网关返回的错误](../spec.md#网关返回的错误)和 [Nginx 返回的错误](../spec.md#nginx-返回的错误)。

- [ ] [B4–B9、B13、B14](../spec.md#b-转发前拦截与数据库) 通过。
- [ ] Gin 的路由设置符合后端约定：关闭尾斜杠和路径修正的重定向，405 带 `Allow`；路由层的 404、405 与处理链内的拦截走同一个拦截入口，每个请求只写一次响应、一条记录。
- [ ] 顶层重复的 `model` 或 `stream` 返回 400，其他重复键取最后一个值；校验和改写用同一次解析的结果。
- [ ] 本任务负责 `request_body_read_timeout`：直连网关时上传停顿返回 408 `request_timeout`。
- [ ] Nginx 对规格列出的自产错误返回 OpenAI 格式的 JSON 错误体，`client_max_body_size` 为 10 MiB。

## 实施与验证

## Comments
