# daix-be

## 本地连接 MySQL

从项目根目录启动时，服务会读取同目录的 `.env`。首次克隆后可用 `cp -n .env.example .env` 创建本地配置。编辑 `.env`，取消 `MYSQL_DSN` 行开头的注释，填入实际的账号、密码、地址和库名，然后启动服务。

```bash
go run ./src
```

另开终端运行 `curl -i http://127.0.0.1:8080/health/mysql`。连接成功返回 HTTP 200 和 `{"status":"ok"}`。未配置时返回 503 和 `not_configured`，连接或认证失败时返回 503 和 `unavailable`。原有 `GET /health` 用于检查 Go 服务本身。

`src/database/mysql.go` 读取 `MYSQL_DSN` 并创建共享连接池。首次访问数据库时才建立连接。`src/server.go` 加载 `.env`、组装服务并管理连接池的生命周期。`src/route.go` 注册路由并向 `service` 注入依赖。
