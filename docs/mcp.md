# Archery Desktop 的本机 MCP 服务

这个服务把桌面端选定的只读能力提供给本机 MCP 客户端。桌面端持有 Archery 登录会话，助手进程通过标准输入输出与 Codex 等客户端通信。客户端能看到返回的库表名、业务说明、查询结果等内容。启用前请确认这些数据可以交给所用客户端和模型处理。

## 用演示数据试一次

1. 打开带有本功能的桌面构建，选择 **进入离线演示**。打开顶部 **MCP 服务 → 访问范围**，选择 `analytics-mysql`、`TEST`、`commerce`，只勾选 `orders`。
2. 保存设置，点击 **启用服务**。打开 **连接与配对**，复制配置到 Codex 的 `config.toml` 并重新加载 MCP。程序移动后需重新复制配置。
3. 让客户端调用 `agent_readme`，参数为 `{"environment":"TEST"}`。客户端会收到 `PAIRING_REQUIRED` 和六位配对码。核对客户端与桌面弹窗里的数字一致后，点击 **允许本次**。对意外出现的连接请选择 **拒绝**。
4. 客户端可在原连接调用一次 `wait_for_pairing`，最多等待 15 秒。超时后保留连接，等用户确认，再用原参数调用 `agent_readme`。不要自动重放查询。
5. 确认返回的 `target_instance`、`scopes` 和 `verified_tables`。用本次返回的 `policy_ref` 替换示例里的占位符，先调用 `validate_sql`，再以相同参数调用 `query_sql`。演示结果应有 3 行，订单号以字符串返回。

```json
{
  "policy_ref": "<本次连接返回的令牌>",
  "instance": "analytics-mysql",
  "database": "commerce",
  "sql": "SELECT order_id, amount FROM orders WHERE amount >= 100 ORDER BY amount DESC LIMIT 3"
}
```

断开连接可终止当前客户端请求。**停用服务** 会清除本次启用以来的所有连接和临时信任。退出登录、登录过期或关闭桌面端也会停止服务。已发送到 Archery 的 SQL 可能仍在服务端执行。

### 启动配置

macOS 示例假设应用位于“应用程序”中。打包脚本将独立的通用助手放在桌面程序旁边，并分别签名。

```toml
[mcp_servers.archery]
command = "/Applications/ArcheryDesktop.app/Contents/MacOS/archery-mcp"
tool_timeout_sec = 20
```

Windows 便携版复用同一个 EXE。把路径改为实际文件路径。下列配置与上方配置二选一。

```toml
[mcp_servers.archery]
command = 'C:\Apps\ArcheryDesktop-windows-amd64.exe'
args = ["--mcp-stdio"]
tool_timeout_sec = 20
```

从源码调试时，可用 `go build -o ./build/bin/archery-mcp ./cmd/archery-mcp` 编译助手，并让客户端指向它的绝对路径。助手可以在桌面端未启动时响应 `initialize` 和 `tools/list`。配对和业务调用需要正在运行且已启用服务的同一项目桌面构建。

### 可选的跨窗口信任

默认每条连接都需人工确认。如需同一客户端的多个窗口复用已确认的身份，在本机终端进入程序目录，macOS 运行 `./archery-mcp --new-client`。Windows 可在 PowerShell 运行 `.\ArcheryDesktop.exe --mcp-stdio --new-client | Out-String`，按实际文件名调整。

命令会生成一份包含 `[mcp_servers.archery.env]` 和 `ARCHERY_MCP_CLIENT_KEY` 的配置。只在对应客户端的私有配置中保存，勿发送给模型、写入项目、设为系统全局变量或在不同客户端间共享。首次连接时同时核对终端和桌面端的公钥指纹，选择 **信任至退出**。每个新连接仍要单独读取规则。断开已信任的连接会撤销该指纹对未来连接的信任，其他已配对窗口可通过停用服务一起断开。

## 工具和约束

| 工具 | 用途 |
| --- | --- |
| `agent_readme`、`wait_for_pairing`、`get_connection_status` | 配对、查看规范与范围、绑定目标、检查只读状态 |
| `list_instances`、`list_databases` | 按已选择的范围查看已核实表、待核实数量和有效行数 |
| `list_tables`、`search_tables` | 列出或检索表名，每次至多 100 项 |
| `describe_table`、`get_table_ddl`、`get_table_indexes` | 获取结构摘要与索引，省略原始 DDL、注释、默认值等内容 |
| `validate_sql`、`explain_sql`、`query_sql` | 校验、普通执行计划及单表只读查询。校验会请求授权和结构信息，不执行输入的查询 |
| `aggregate_query`、`find_duplicates`、`join_query` | 结构化分组、查重及同库等值关联。查重明细需额外开启，依赖 MySQL 8 窗口函数 |

- **任务与环境**。共享连接的独立任务可使用不同的随机 `session_id`。重新读取时沿用同一标识，旧令牌随即失效。每条连接最多保留 64 个任务，令牌有效期 15 分钟。遇到 `POLICY_REQUIRED` 应先重新读取原目标。`known_rules_digest` 可省去已保留的相同规范文本，仍须采用新返回的令牌和范围。
- **目标确认**。只有用户指定 `TEST` 且只匹配一个测试实例时才会自动绑定。多个候选需明确选择。生产必须传 `environment=PROD` 和用户确认的完整 `target_instance`。实例的环境在桌面端标注，带有独立 PROD、PRODUCTION 或“生产”标记的名称只能标为生产。请核对自定义实例名的实际用途。
- **实际权限**。每次读取前重新取得当前账号可核实的直接授权，与勾选表取交集。待核实表、仅有角色权限的表均不可读取。数据库授权不会自动开放以后新增的表。查询前还会核对基础表定义和字段。视图、跨库查询、写入、审批和导出均未开放。Archery 继续负责最终鉴权、脱敏与审计。
- **查询边界**。原始 SQL 仅接受单条单表 SELECT，需明确列或受支持的聚合函数，并提供字段筛选条件。拒绝偏移分页、子查询、锁定及多语句。分组与关联使用专门工具。每次最多 1–500 行，默认 100，另取同库已核实表授权额度中的最小值。助手限制响应约 2 MiB。行数限制不代表数据库扫描量限制。
- **本地数据**。首次登录后默认停用，未选择任何表。真实账号的范围、说明和策略使用项目现有的加密配置，按站点和账号隔离。演示设置只保留在内存。调用记录最多 200 条，仅含时间、工具、已选目标和状态，不记录原始 SQL、结果、密钥、配对码或策略令牌。

## 实现依据与差异

用本机 0.6.1 安装包的版本信息和内嵌 Go 模块信息确认了桌面程序与 `cmd/archery-mcp` 助手两个入口。在隔离目录向助手发送 `initialize` 和 `tools/list`，取得 16 个工具的名称、注解和参数定义。按这些公开接口独立实现，对照时忽略说明文字，核对参数类型、必填项、枚举和边界。未从安装包导入程序、资源或用户数据。

本项目的助手与桌面端使用配套的内部通信协议。macOS 使用当前用户私有目录中的 Unix 套接字，双向核对系统用户。Windows 使用按用户 SID 隔离的本地命名管道。没有 HTTP 监听端口。可选信任使用 Ed25519 签名核对一次性挑战，助手不会把私钥发给桌面端。

未使用原安装包的登录会话做配对或业务调用。内部通信、错误文本、返回对象和 SQL 子集按本项目实现，未验证与外部版本混用。工具目录固定，未声明动态工具变更或日志订阅。离线演示支持简单单表查询，复杂聚合、查重、关联和执行计划需要相应的 Archery 测试环境。

## 代码与验证

- `cmd/archery-mcp`、`internal/mcpcli` 和 `internal/mcpproto` 处理启动、JSON-RPC、工具目录、参数检查与取消。
- `internal/mcpbridge` 负责本机连接、可选身份核对、消息大小与超时。`internal/mcp.go`、`internal/mcp_policy.go` 负责启停、配对、环境绑定、授权和调用记录。
- `internal/mcpquery` 复用 TiDB 解析器和既有只读检查，核实表结构并生成受限查询。
- `frontend/src/components/MCPDialog.vue` 与 `MCPScopeEditor.vue` 提供管理界面。

```sh
go test -count=1 ./...
go test -race ./internal ./internal/mcpbridge ./internal/mcpproto ./internal/mcpquery
go vet ./...
npm --prefix frontend test
npm --prefix frontend run build
```
