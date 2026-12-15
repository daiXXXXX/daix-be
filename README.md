# daix-be

## 注册和登录

在目标 MySQL 库执行一次 [用户表脚本](src/database/sql/002_create_user.sql)。配置根目录的 `MYSQL_DSN` 和 `JWT_SECRET`，然后执行 `go run ./src`。首次配置时用 `openssl rand -hex 32` 生成密钥，保存到本机 `.env` 的 `JWT_SECRET`。更换密钥会使旧令牌失效。

用户名长度为 1 到 64 个字符，忽略首尾空格和大小写。密码至少 8 个字符，最多 72 字节，服务端使用 bcrypt 存储哈希。

```sh
curl -i http://127.0.0.1:8080/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"username":"demo","password":"demo-pass-123"}'

curl http://127.0.0.1:8080/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"demo","password":"demo-pass-123"}'

# 将下方占位符替换为登录响应中的 access_token
curl http://127.0.0.1:8080/user/me -H 'Authorization: Bearer <access_token>'
```

注册成功返回 201，重名返回 409。登录成功返回 `access_token`、`token_type` 和以秒为单位的 `expires_in`。令牌 24 小时后过期，重新登录即可获取新令牌。缺少数据库或密钥配置时，账号接口返回 503。

执行 `go test ./...` 运行常规测试。执行 `TEST_AUTH_MYSQL=1 go test -count=1 ./...` 还会使用本机 `.env` 里的数据库连接，用临时表测试注册和登录，需要创建临时表的权限。

## 本地连接 MySQL

从项目根目录启动时，服务会读取同目录的 `.env`。首次克隆后可用 `cp -n .env.example .env` 创建本地配置。编辑 `.env`，取消 `MYSQL_DSN` 行开头的注释，填入实际的账号、密码、地址和库名，然后启动服务。

```bash
go run ./src
```

另开终端运行 `curl -i http://127.0.0.1:8080/health/mysql`。连接成功返回 HTTP 200 和 `{"status":"ok"}`。未配置时返回 503 和 `not_configured`，连接或认证失败时返回 503 和 `unavailable`。原有 `GET /health` 用于检查 Go 服务本身。

`src/database/mysql.go` 读取 `MYSQL_DSN` 并创建共享连接池。首次访问数据库时才建立连接。`src/server.go` 加载 `.env`、组装服务并管理连接池的生命周期。`src/route.go` 注册路由并向 `service` 注入依赖。
