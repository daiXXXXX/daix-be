# daix-be

## 注册和登录

在目标 MySQL 库依次执行 [002 用户表](src/database/sql/002_create_user.sql)、[004 用户角色](src/database/sql/004_add_user_role.sql)、[005 积分账户与流水](src/database/sql/005_create_credits.sql) 和 [006 Run 计费](src/database/sql/006_agent_run.sql)。已完成 005 的库只需执行一次 006。配置根目录的 `MYSQL_DSN` 和 `JWT_SECRET`，然后执行 `go run ./src`。首次配置时用 `openssl rand -hex 32` 生成密钥，保存到本机 `.env` 的 `JWT_SECRET`。更换密钥会使旧令牌失效。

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

注册和 `GET /user/me` 返回用户的 `role`。注册固定为 `user`，初始管理员需核对账号后按用户 ID 单独设为 `admin`。管理员路由依次使用 `RequireLogin` 和 `RequireAdmin`，后者每次从数据库读取当前角色，角色变更在下次请求生效。

执行 `go test ./...` 运行常规测试。执行 `TEST_AUTH_MYSQL=1 go test -count=1 ./...` 会使用本机 `.env` 的数据库连接，用临时表测试角色迁移、登录、积分和项目隔离。需要已完成项目表和积分表迁移，并具备创建临时表的权限。

## 积分

005 只给缺少账户的用户补建零余额账户，重复执行保留已有余额。注册时在同一个事务内创建用户和积分账户，开户失败则回滚注册。开户不产生流水。

以下接口通过 `Authorization: Bearer <access_token>` 查询当前用户自己的积分。

| 接口 | 成功响应 |
| --- | --- |
| `GET /credits/balance` | 当前余额，例如 `{"balance":0}` |
| `GET /credits/ledger` | 按 ID 降序返回最多 50 条流水，空列表返回 `[]`。下一页传入 `?before_id=上一页最后一条的ID` |

每条流水包含 `id`、类型 `type`、变动值 `amount`、变动后余额 `balance_after` 和记账时间 `created_at`。管理员发放（`grant`）记录 `operator_id`。Run 消费（`consume`）记录负数金额，操作管理员为空。

### 管理员发放积分

```sh
curl -i http://127.0.0.1:8080/admin/credits/grant \
  -H 'Authorization: Bearer <admin_access_token>' \
  -H 'Content-Type: application/json' \
  -d '{"user_id":2,"amount":100,"request_id":"grant-001"}'
```

`amount` 必须是正整数，`request_id` 去除首尾空白后为 1 到 128 个字符。操作人由登录身份确定。成功返回 200 和本次流水，包含目标 `user_id` 和 `request_id`。

每次新发放使用新编号，超时重试沿用原编号。同一管理员用相同编号重试会返回原流水和当时的余额，修改用户或金额会返回 409。未登录返回 401，普通用户返回 403，目标账户不存在返回 404。

### Agent Run 积分消耗

`/agent` 路由需要 JWT。每次 `POST /agent/runs` 在启动 Temporal 工作流前扣 10 分。余额不足返回 402，不启动任务。扣款、写入消费流水和在 `agent_run` 注册退款任务在同一事务内完成。流水的 `request_id` 为工作流 ID，重新提交会再次计费。

Temporal 明确拒绝启动、确认工作流失败或达到 24 小时执行超时后，立即按原扣款金额退款。退款流水通过 `related_ledger_id` 关联原扣款，重复通知最多退一次。成功、取消、终止、SSE 断开和本地等待超时均不触发退款。

服务启动时及每分钟核对未完成任务，重试已确认失败但未到账的退款。若提交结果未知且 Temporal 始终没有对应记录，任务保持 `starting`，需要按工作流 ID 人工核查。

## 项目管理

新库按顺序执行 [001 项目表](src/database/sql/001_create_code_project.sql)、[002 用户表](src/database/sql/002_create_user.sql)、[003 项目归属](src/database/sql/003_add_code_project_owner.sql)、[004 用户角色](src/database/sql/004_add_user_role.sql)、[005 积分账户与流水](src/database/sql/005_create_credits.sql)、[006 Run 计费](src/database/sql/006_agent_run.sql)。003、004 和 006 各执行一次。已有项目数据的旧库需先为每个项目指定有效用户，再启用非空约束和外键。

以下接口都使用 `Authorization: Bearer <access_token>`。服务端从 JWT 确定项目归属，访问其他用户的项目和访问不存在的项目均返回 404。

| 接口 | 成功响应 |
| --- | --- |
| `POST /projects` | 201，返回新项目 |
| `GET /projects` | 200，按 ID 降序返回当前用户的项目数组 |
| `GET /projects/:id` | 200，返回项目详情 |
| `PUT /projects/:id` | 200，返回替换后的项目 |
| `DELETE /projects/:id` | 204，删除项目记录 |

创建和更新都需要 `name`，长度为 1 到 128 个字符。PUT 全量替换可编辑字段，省略的 `description` 和 `repo_url` 会清空。

```sh
curl http://127.0.0.1:8080/projects \
  -H 'Authorization: Bearer <access_token>' \
  -H 'Content-Type: application/json' \
  -d '{"name":"example","description":"示例项目","repo_url":"https://github.com/example/repo"}'
```

## 本地连接 MySQL

从项目根目录启动时，服务会读取同目录的 `.env`。首次克隆后可用 `cp -n .env.example .env` 创建本地配置。编辑 `.env`，取消 `MYSQL_DSN` 行开头的注释，填入实际的账号、密码、地址和库名，然后启动服务。

```bash
go run ./src
```

另开终端运行 `curl -i http://127.0.0.1:8080/health/mysql`。连接成功返回 HTTP 200 和 `{"status":"ok"}`。未配置时返回 503 和 `not_configured`，连接或认证失败时返回 503 和 `unavailable`。原有 `GET /health` 用于检查 Go 服务本身。

`src/database/mysql.go` 读取 `MYSQL_DSN` 并创建共享连接池。首次访问数据库时才建立连接。`src/server.go` 加载 `.env`、组装服务并管理连接池的生命周期。`src/router/route.go` 注册路由并向 `service` 注入依赖。
