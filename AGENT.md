# daix-be 项目说明

`daix-be` 是一个 Go 1.24.6 + Gin 后端。它提供 HTTP 接口，通过 Temporal 向 `daix-code-agent` 的 Python Worker 提交 Agent 任务，并按 Workflow ID 查询执行结果。MySQL 是可选依赖，目前用于连通性检查。

## 代码组织

| 位置 | 职责 |
| --- | --- |
| `src/main.go` | 程序入口，调用 `run()` 并报告启动错误。 |
| `src/server.go` | 加载配置，初始化共享连接池和 Temporal 客户端，将依赖传给路由，管理资源关闭。 |
| `src/route.go` | 按 `/health` 和 `/agent` 注册路由组。新增接口也在这里注册。 |
| `src/service/` | 实现 HTTP 处理方法。`health.go` 负责健康检查，`agent.go` 负责启动和查询工作流。 |
| `src/database/mysql.go` | 读取 `MYSQL_DSN` 并配置 `database/sql` 连接池，首次访问数据库时建立连接。 |

## 本地运行

在项目根目录执行 `go run ./src`，服务监听 `127.0.0.1:8080`。执行 `curl http://127.0.0.1:8080/health` 可检查服务是否启动。项目检查命令为 `go test ./...`。

- **MySQL**：需要连接数据库时，参考 `.env.example` 在根目录的 `.env` 中填写 `MYSQL_DSN`。进程中已有的环境变量优先。`.env` 已加入 Git 忽略规则。
- **Temporal**：联调时，Go 后端和 Python Worker 使用同一服务地址 `localhost:7233` 和命名空间 `default`。Go 启动名为 `Agent_Workflow` 的工作流，Worker 需要注册该名称并监听任务队列 `daix-agent`。

## HTTP 接口

| 接口 | 行为 |
| --- | --- |
| `GET /health` | 检查 Go 服务，返回 200 和 `{"status":"ok"}`。 |
| `GET /health/mysql` | 检查数据库连接。成功返回 200，未配置或连接失败返回 503。 |
| `POST /agent/runs` | 接收 `{"prompt":"你好"}`，成功提交后返回 202，响应包含 `workflow_id`、`run_id` 和 `status`。 |
| `GET /agent/runs/:workflowID` | 使用提交时返回的 `workflow_id` 查询状态，工作流成功完成后响应包含 `result`。 |
