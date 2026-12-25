# daix-be 项目说明

`daix-be` 是一个 Go 1.24.6 + Gin 后端。它通过 Temporal 向 `daix-code-agent` 的 Python Worker 提交 Agent 任务，接收 Worker 的 HTTP 回调，通过 SSE 向前端推送分片和最终结果。用户系统使用 MySQL 和 JWT。

## 代码规范

所有代码注释都必须使用中文。
测试文件与对应实现放在同一目录，按 `文件名_test.go` 命名。包内共用的测试辅助函数放在该目录的 `helpers_test.go`。

## 代码组织

| 位置 | 职责 |
| --- | --- |
| `src/main.go` | 程序入口，调用 `run()` 并报告启动错误。 |
| `src/server.go` | 加载配置，初始化共享连接池和 Temporal 客户端，将依赖传给路由，管理资源关闭。 |
| `src/router/route.go` | 集中注册路由组及中间件。 |
| `src/repository/` | 封装用户和项目数据的读写，按当前用户的 ID 限定项目访问范围。 |
| `src/auth/`、`src/middleware/` | 签发和校验 JWT，向 Gin 上下文注入用户 ID。 |
| `src/service/` | 实现 HTTP 处理方法。`agent.go` 处理会话和工作流请求，`chunks.go` 接收 Worker 回调，`stream.go` 管理每轮消息流和 SSE 订阅。 |
| `src/database/mysql.go` | 读取 `MYSQL_DSN` 并配置 `database/sql` 连接池，首次访问数据库时建立连接。 |

## 本地运行

在项目根目录执行 `go run ./src`，服务监听 `127.0.0.1:8080`。执行 `curl http://127.0.0.1:8080/health` 可检查服务是否启动。项目检查命令为 `go test ./...`。

- **MySQL**：需要连接数据库时，参考 `.env.example` 在根目录的 `.env` 中填写 `MYSQL_DSN`。进程中已有的环境变量优先。`.env` 已加入 Git 忽略规则。
- **Temporal**：联调时，Go 后端和 Python Worker 使用同一服务地址 `localhost:7233` 和命名空间 `default`。Go 启动名为 `Agent_Workflow` 的工作流，Worker 需要注册该名称并监听任务队列 `daix-agent`。
- **Worker 回调**：Go 和 Worker 都要配置相同的独立环境变量 `AGENT_CALLBACK_TOKEN`（由启动环境注入同一份 32 字节随机密钥的 64 位十六进制串，不读取 .env，不复用 JWT 密钥）。仅内部回调使用此令牌，不传给前端。Go 缺少有效配置时回调返回 503，签名缺失、错误或过期时返回 401。

## HTTP 接口

| 接口 | 行为 |
| --- | --- |
| `POST /auth/register` | 接收 `username` 和 `password`，创建用户。需要配置 `MYSQL_DSN` 和 `JWT_SECRET`。 |
| `POST /auth/login` | 校验用户名和密码，返回有效期 24 小时的 JWT。 |
| `GET /user/me` | 使用 `Authorization: Bearer <access_token>` 获取当前用户信息。 |
| `GET /projects`、`POST /projects` | 获取当前用户的项目列表、创建项目。归属由 JWT 决定。 |
| `GET /projects/:id`、`PUT /projects/:id`、`DELETE /projects/:id` | 查询、全量更新或删除当前用户的项目，跨用户访问返回 404。 |
| `GET /health` | 检查 Go 服务，返回 200 和 `{"status":"ok"}`。 |
| `GET /health/mysql` | 检查数据库连接。成功返回 200，未配置或连接失败返回 503。 |
| `POST /agent/runs` | 接收 `{"prompt":"你好"}`，成功提交后返回 202，续聊时在请求中回传 `session_id`。响应包含 `session_id`、`workflow_id`、`run_id` 和 `status`。 |
| `GET /agent/streams/:runID` | 用提交时返回的 `run_id` 建立 SSE 连接，按序推送 `chunk`，最后发送 `done` 或 `failed` 并关闭连接。 |
| `POST /internal/agent/runs/:runID/chunks` | Worker 对 POST 方法、路径、Unix 秒时间戳和原始请求体用换行分隔后计算 HMAC-SHA256，通过 `X-Agent-Timestamp` 和 `X-Agent-Signature` 发送。允许时钟偏差 10 秒，按 Run、尝试次数和序号去重。按序回传 `attempt`、`seq` 和 `text`，成功返回 204。 |
| `GET /agent/runs/:workflowID` | 使用提交时返回的 `workflow_id` 查询状态，工作流成功完成后响应包含 `result`。 |

## Agent 连续对话

`POST /agent/runs` 的请求字段 `session_id` 是可选的。每次省略它，Go 服务都会创建新会话，生成并返回 `session_id`。

1. **开始新对话**：发送 `{"prompt":"项目代号是青竹"}`。响应包含 `session_id`、`workflow_id` 和 `run_id`。调用方保存 `session_id` 供后续对话使用。
2. **订阅本轮回复**：用本轮响应中的 `run_id` 请求 `GET /agent/streams/{run_id}`。前端追加每个 `chunk.text`，在 `attempt` 变化时清空旧内容，收到 `done` 时用 `result` 覆盖临时文本。连接中断后可以重新订阅，分片会从头回放。
3. **继续同一段对话**：上一轮结束后，再次调用 `POST /agent/runs`，原样回传服务端生成的 ID，例如 `{"session_id":"<上次返回的 session_id>","prompt":"项目代号是什么？"}`。

Go 在单进程内保存最近 5 轮成功的用户消息和最终回复，重启后会话失效。
同一会话正在运行时返回 409，未知会话返回 404。
Go 将历史消息通过可选的 `history` 数组传给 worker，worker 按历史消息、当前 prompt 的顺序调用模型。

Worker 默认回调 `http://127.0.0.1:8080`，可通过 `GO_API_BASE_URL` 修改，非本机地址要求 HTTPS。启动、回调和 SSE 订阅需要命中同一个 Go 进程。首块先到时按 Run ID 暂存，30 秒内未注册的流会回收。未注册或已过期的流订阅时返回 404。Temporal 工作流执行上限为 24 小时，已注册的流额外等待 1 分钟接收终态，结束后保留 2 分钟供重连。每轮最多缓存 4 MiB 文本和 65536 个分片，超限回调返回 413，最终结果仍由 Temporal 提供。
