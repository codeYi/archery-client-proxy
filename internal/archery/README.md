# Archery v1.12.0 接口适配说明

本包只与用户明确选择的 Archery 站点通信。它不持有数据库凭据，不提供通用 HTTP 代理。接口约定来自 [v1.12.0 官方标签](https://github.com/hhyo/Archery/tree/v1.12.0)，用本机模拟 HTTP 响应做了契约测试，尚未在真实部署上联调。

## 认证和会话

- `New` 接收 HTTPS 站点地址，可以包含反向代理路径前缀。只在回环地址允许 HTTP。使用系统信任链、TLS 1.2 或更新版本，不跟随任何 HTTP 重定向。
- `GET /login/` 识别官方登录表单，接收 `csrftoken`。后续表单使用网站 Cookie、`X-CSRFToken`、同源 `Origin` 和 `Referer`。Go 端按次登录创建独立的内存 CookieJar。
- `POST /authenticate/` 提交 `username` 和 `password`。`status=3` 表示账号锁定。`status=0` 且 `data` 为空时继续检查登录会话，有临时会话标识时才进入两步验证。HTTP 客户端只在内存中处理认证。桌面端开启“在本机记住密码”时，在全部验证通过后将登录凭据保存在系统凭据库中。会话和动态口令不落盘。
- `GET /login/2fa/` 识别身份验证器、首次配置和已绑定手机的短信验证。用户主动请求二维码或短信后发送 `POST /api/v1/user/2fa/`。首次配置只从同源 `user/qrcode/{key}/` 获取和校验 PNG。
- `POST /api/v1/user/2fa/verify/` 验证六位口令。首次配置需用户确认，验证通过后再调用 `POST /api/v1/user/2fa/save/`。临时会话不能调用业务方法。
- 登录确认、会话刷新及导出前的身份复核读取 `GET /sqlquery/`。用查询页控件或 `display_data` 识别页面，不执行脚本，不再解析旧版 `showExport` 标记。复用同一响应中的[顶栏问候](https://github.com/hhyo/Archery/blob/v1.12.0/common/templates/base.html#L41-L45)读取当前用户显示名。显示名只用于展示和水印，不改变登录账号、凭据和授权归属。
- `GET /logout/` 前先撤销本地会话，取消在途操作。HTTP 401、返回登录表单、重定向到同站登录页均映射为会话过期。HTTP 403 单独提示权限或 CSRF 错误。

参考 [官方认证处理](https://github.com/hhyo/Archery/blob/v1.12.0/common/auth.py)、[两步验证页面](https://github.com/hhyo/Archery/blob/v1.12.0/common/templates/2fa.html)和[查询页模板](https://github.com/hhyo/Archery/blob/v1.12.0/sql/templates/sqlquery.html)。

## 资源和查询

| 路由 | 方法 | 约定 |
|---|---|---|
| `/group/user_all_instances/` | GET | `db_type[]=mysql` 与 `tag_codes[]=can_read`，使用 `data[].instance_name` |
| `/instance/instance_resource/` | GET | `instance_name`、`resource_type` 及对应层级的 `db_name`、`tb_name`。资源类型依次为 `database`、`table`、`column` |
| `/instance/describetable/` | POST | `instance_name`、`db_name`、`tb_name`、空 `schema_name`。MySQL 从 `data.rows[0][1]` 获得建表或视图定义，仅作文本展示 |
| `/query/` | POST | `instance_name`、`db_name`、`sql_content`、`limit_num`、空 `tb_name` 和 `schema_name`。仅发送业务层已通过只读校验的一条语句 |

可读实例列表按会话缓存 30 秒，过期时同一会话中的普通并发请求只核对一次实例列表。刷新时重新获取，过期后再次检查，失败时不复用过期名单。列出实例或元数据并不代表拥有库表查询权限。Archery 的 `can_read` 是实例标签，数据库账号是否为只读需由部署方独立确认。

编辑器运行数据查询且返回 `status=2` 时才在结果区提供手动申请入口。其他失败保留错误类别，不透传原始异常、SQL 或连接细节。成功结果保留 `column_list` 顺序、重复列名和 `rows` 内的空值。整数和小数原文以字符串传到前端，避免经过浮点数。耗时 `query_time` 和从库延迟 `seconds_behind_master` 按秒处理。`mask_rule_hit` 和 `is_masked` 是整个结果集的标志。客户端保留服务端脱敏结果。普通查询只发一次请求，后台 CSV 按用户确认的范围分批发起查询。精确的生效行数上限和是否截断不能仅从结果行数推断。

参考 [官方资源组逻辑](https://github.com/hhyo/Archery/blob/v1.12.0/sql/resource_group.py)、[实例资源路由](https://github.com/hhyo/Archery/blob/v1.12.0/sql/instance.py)和[查询处理](https://github.com/hhyo/Archery/blob/v1.12.0/sql/query.py)。

## 按需核对表数

[Archery 的资源接口](https://github.com/hhyo/Archery/blob/v1.12.0/sql/instance.py#L292-L351) 分别使用 `table` 获取表名、`column` 获取单表字段。客户端以实例、库、表三级键隔离缓存。[MySQL 适配器](https://github.com/hhyo/Archery/blob/v1.12.0/sql/engines/mysql.py#L188-L195) 用 [SHOW TABLES](https://dev.mysql.com/doc/refman/8.0/en/show-tables.html) 列出对象，可能含视图，目录也可能受缓存和过滤规则影响。目录统计使用未搜索的去重名称总数，字段只影响普通搜索的命中结果。

在用户主动点击 **核对表数** 后，`TableCounts` 通过现有 `POST /query/` 发送固定的只读语句，限制返回一行，不接收用户输入的 SQL。以 `DATABASE()` 确定当前库，在 `information_schema.TABLES` 分别汇总基础表和视图。返回库名须与所选库一致。缺列、脱敏或权限拒绝都不会显示为零。统计不改变编辑器快照，刷新对象树后失效。是否能访问系统目录取决于部署和账号权限。

## 后台 CSV 查询

- `StartCSVExport` 接收实例、库、所选 SQL、文件名、批次大小和导出上限。请求必须通过只读检查及导出筛选检查，并有外层排序。保留内层限制，提取原始外层偏移和行数边界，每批重建外层 `LIMIT offset, count` 后重新解析校验。每次均调用现有的 `POST /query/`，由服务端执行查询鉴权、限行及脱敏。分页写法参考 [Archery v1.12.0 MySQL 的行数处理](https://github.com/hhyo/Archery/blob/v1.12.0/sql/engines/mysql.py#L557-L585)。
- 接口返回的行数可能比申请的批次小。下一次从实际已写行数推进，读到空页或 SQL 边界停止。为确定文件有无截断，允许在原 SQL 范围内比文件上限多取一行，额外行不保存。不执行总数查询。只有明确的单批内存超限才会减半重取，最小为一行。请求失败或被拒绝则立即中止。
- 分页请求会产生多条审计记录。多批结果不共享事务快照，必须选择稳定的唯一排序和合适的筛选范围。客户端检测重复的相邻整批，但无法验证唯一性或检测任意漏行和重行。CSV 首批确定列名，后续批次校验列名和顺序。

## 仅在客户端处理的操作

数据库显示偏好随实例的库列表一起加载，按账号、站点与实例隔离。保存在本地的选择不会提交给 Archery，设置为空列表表示隐藏全部，恢复默认表示显示当前和将来返回的全部库。

结果区导出只引用当前会话内已通过 WHERE 检查的查询结果。前端传递结果编号、行列位置与写入选项。Go 校验快照、索引和目标路径，开始写入前复核登录身份。实际写入、分文件、进度、取消和打开目录均由本地处理，导出不会再次调用查询接口。

## 对象树的个人授权提示

对象树默认只根据实际单表查询的结果标记。下列权限明细接口仅在点击 **同步** 时触发，登录、刷新目录、展开库表和查看结构不会触发。

- 读取 `GET /queryuserprivileges/` 的权限管理表模板。标准版普通用户的操作列格式化函数为空，管理角色会显示变更操作。对照[权限管理页](https://github.com/hhyo/Archery/blob/v1.12.0/sql/templates/queryuserprivileges.html#L156-L171)和[服务端可见范围](https://github.com/hhyo/Archery/blob/v1.12.0/sql/query_privileges.py#L296-L359)判断是否为个人列表。遇到混合身份或未知模板，仅采纳明确返回登录名且与当前账号一致的记录，不能用同名显示昵称认领他人授权。
- `QueryAccess` 用 `POST /query/userprivileges/` 分页读取有效授权，普通个人列表每页最多 100 条，最多 20 页，总计 8 秒。管理或未知模板最多核对第一页。缺页、字段异常或归属不明确时，未能确认的对象标为待核实。申请记录和已有权限页的原有展示范围保持不变。
- 按[库表权限判定](https://github.com/hhyo/Archery/blob/v1.12.0/sql/query_privileges.py#L452-L500)处理实例通配、整库与精确表名。未列出直接授权时仍有[角色授权的可能](https://github.com/hhyo/Archery/blob/v1.12.0/sql/query_privileges.py#L44-L65)。只根据用户实际运行的单表数据查询补充成功或拒绝信息，不能将查看 DDL、执行计划、语法错误或待审批申请当作授权证据。标记不影响查询入口和服务端最终判定。

## 申请查询权限

- 只有打开申请表单时才调用 `ApplicationContext`。手动进入时在本地解析当前单条语句，结果区入口则使用原始请求的实例及服务端拒绝时保留的目标。仅顶层数据查询的明确拒绝提供申请入口。查看 DDL、执行计划或普通查询报错均不触发申请流程。
- `GroupsForInstance` 先读取页面中的可见资源组并去重，检查当前实例是否属于该账号的可读 MySQL 实例，再按组读取关联关系。最多并发 3 个组，总时间预算 5 秒。单个组失败或超时会保留已确认的候选并标记匹配不完整。只在全部核实且唯一匹配时自动选组，未提供实例时沿用手动流程。登录失效时丢弃结果。
- `GET /queryapplylist/` 从资源组选择框读取当前账号可用的组。申请表单切换资源组时，`GroupInstances` 核实该组对用户可见，再按 `group_name`、`db_type=mysql` 和 `tag_code=can_read` 请求 `POST /group/instances/`。与 `GET /group/user_all_instances/` 返回的当前账号可读 MySQL 实例取交集并去重。提交前再核对一次，使用 `POST /group/auditors/` 和 `workflow_type=1` 检查查询审批流程配置。
- 仅在用户确认后调用 `POST /query/applyforprivileges/`。共有字段为 `title`、`group_name`、`instance_name`、`valid_date`、`limit_num` 和 `workflow_auditors`。库级传 `priv_type=1` 与 `db_list[]`，表级传 `priv_type=2`、`db_name` 与 `table_list[]`。确认审批通过或驳回的接口见下节。
- `POST /query/applylist/` 与 `POST /query/userprivileges/` 分别查看可见申请和当前生效权限。列表页面请求最近 100 条记录，展示服务端返回的 `user_display`。审批员和管理员可能看到组内或更大范围的记录。申请状态码 0、1、2、3 依次为待审核、审核通过、审核不通过和审核取消。
- 确认提交后先读取最近一条申请编号。提交响应提供 `apply_id` 时直接使用该编号。标准版可能仅返回空数组，此时对照提交后最近 100 条申请记录，按新编号、申请标题、资源组、实例、库表、期限和行数匹配。若返回了登录名和权限类型也一并核对。仅当匹配唯一时返回具体工单链接。前后两次辅助读取分别限时 4 秒，不重放申请。
- 在客户端查看审批进度时，先从当前账号可见列表核对编号，再读取同源 `GET /queryapplydetail/{apply_id}/`，只提取审批流和最近操作的文本。
- 详情链接使用登录站点地址和原有代理前缀拼接 `queryapplydetail/{apply_id}/`，只接受正整数编号，保留长编号精度。未定位到详情时回执保留 `queryapplylist/` 链接。复制链接不向服务器发送请求。
- 真实提交可能创建审批记录并发送通知。请求中断时先刷新申请列表核实，避免重复提交。模拟客户端的申请只在当前会话中有效，不会调用这些路由。

参考 [申请模板](https://github.com/hhyo/Archery/blob/v1.12.0/sql/templates/queryapplylist.html)和[权限管理实现](https://github.com/hhyo/Archery/blob/v1.12.0/sql/query_privileges.py)。

## SQL 变更与个人审批

- 按[提交页](https://github.com/hhyo/Archery/blob/v1.12.0/sql/templates/sqlsubmit.html)从 `GET /submitsql/` 读取资源组及编号。以 `can_write` 标签按名称和编号核对用户与资源组的 MySQL 实例交集，单独读取目标库。下拉框最多复用 30 秒的会话内快照。预检和提交分别重新核对组、实例、库及 `workflow_type=2` 的审批流程。
- [工单 API](https://github.com/hhyo/Archery/blob/v1.12.0/sql_api/api_workflow.py) 使用原会话和 CSRF。先向 `POST /api/v1/workflow/sqlcheck/` 发送 JSON，内容为 `instance_id`、`db_name` 和 `full_sql`。有错误、被判定为高危或返回异常时不能提交。确认后向 `POST /api/v1/workflow/` 发送 `workflow` 和 `sql_content`，请求备份，使用返回的 `workflow_id`。预检仅供同一会话的同一份表单提交一次。
- 按[个人待办](https://github.com/hhyo/Archery/blob/v1.12.0/common/workflow.py)以 `workflow_type=1/2` 分别调用 `POST /workflow/list/`。角标读取两类总数，页面每次读取 20 条。变更记录来自 `POST /sqlworkflow_list/`，该列表可包含组内其他人的工单。
- 详情先重新核对列表。按[待办路由](https://github.com/hhyo/Archery/blob/v1.12.0/sql/views.py)读取 `GET /workflow/{audit_id}/` 返回的同源 302，仅提取预期详情路径中正整数业务编号，使用原站点前缀构造详情请求。SQL 从详情模板读取完整原文，权限从申请记录核实完整范围。操作前再次验证内容、审批节点、状态和对应表单。
- [SQL 审批与执行](https://github.com/hhyo/Archery/blob/v1.12.0/sql/sql_workflow.py)使用 `POST /passed/`、`POST /cancel/` 和 `POST /execute/`。只在已审核通过、拥有执行权限并另行确认时提交 `mode=auto`。[查询权限审批](https://github.com/hhyo/Archery/blob/v1.12.0/sql/query_privileges.py)使用 `POST /query/privaudit/` 和状态 1 或 2。仅将跳回对应业务编号详情的同源 302 作为受理回执。客户端不自动重放，也不执行响应中的脚本。

## 运行与验证

普通单次请求超时 20 秒，响应上限 4 MiB。查询请求超时 120 秒，解压后的响应上限 32 MiB。结果按行解码，预估占用不能超过所有标签和待完成导出任务共享的 128 MiB 快照预算。预览查询超过预算时整次操作失败，后台 CSV 按批次处理，不把大结果加入快照缓存。停止等待只能终止客户端请求，无法保证服务端 SQL 已终止。认证操作互斥，已登录会话允许并发读取。登录、普通查询和申请均无应用层自动重试。

在工程根目录运行下列命令，全部使用内存样本与本机回环 HTTP 服务。测试不需要测试账号或数据库连接。

```powershell
go test -count=1 -cover ./internal/archery ./internal/demo
go vet ./internal/archery ./internal/demo
```

真实环境验收时，应先确认实例绑定只读数据库账号，核实模板是否定制、查询范围是否获准及账号是否已绑定 TOTP。查询会留下服务端审计记录。真实审批申请需要独立授权的隔离环境和用户确认。
