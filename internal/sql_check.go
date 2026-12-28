package desktop

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	m "archery-desktop/internal/model"
	"archery-desktop/internal/policy"

	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	_ "github.com/pingcap/tidb/pkg/parser/test_driver"
)

// SQLCheck 只返回编辑器需要的定位和风险摘要，不把解析器的原始 SQL 片段写到日志或错误中。
type SQLCheck struct {
	Line           int         `json:"line"`
	Column         int         `json:"column"`
	Message        string      `json:"message"`
	Change         bool        `json:"change"`
	Risk           string      `json:"risk"`
	HighRisk       bool        `json:"highRisk"`
	StatementCount int         `json:"statementCount"`
	SQLType        string      `json:"sqlType,omitempty"`
	Risks          []m.SQLRisk `json:"risks,omitempty"`
}

var syntaxAt = regexp.MustCompile(`line (\d+) column (\d+)`)
var prodPattern = regexp.MustCompile(`(?i)(?:^|[^a-z])(prod|production|online|master)(?:$|[^a-z])`)

func parseSQL(text string) (nodes []ast.StmtNode, result SQLCheck) {
	result.Line, result.Column = 1, 1
	if len(text) > 256*1024 || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		result.Message = "SQL 需为有效文本且不超过 256 KiB"
		return
	}
	defer func() {
		if recover() != nil {
			nodes = nil
			result.Message = "无法解析，请检查 MySQL 语法"
		}
	}()
	nodes, _, err := parser.New().Parse(text, "utf8mb4", "")
	if err != nil {
		result.Message = "请检查此处的 MySQL 语法、引号或括号"
		if match := syntaxAt.FindStringSubmatch(err.Error()); match != nil {
			line, _ := strconv.Atoi(match[1])
			column, _ := strconv.Atoi(match[2])
			lines := strings.Split(text, "\n")
			if line > 0 && line <= len(lines) {
				// TiDB 扫描器按字节计数，Monaco 按 UTF-16 代码单元计数。
				if line > 1 {
					column--
				}
				part := lines[line-1][:max(0, min(column, len(lines[line-1])))]
				result.Line, result.Column = line, max(1, len(utf16.Encode([]rune(part))))
			}
		}
		return nil, result
	}
	result.StatementCount = len(nodes)
	if len(nodes) > 0 && allChangeStatements(nodes) {
		result.Change = true
		audit := auditParsedNodes(nodes, "", "", "", 0, nil)
		result.SQLType = audit.SQLType
		result.HighRisk = audit.HighRisk
		result.Risks = audit.Risks
		if len(audit.Risks) > 0 {
			result.Risk = audit.Risks[0].Detail
		}
	}
	return
}

func classifyChangeStmt(stmt ast.StmtNode) (kind, opName string, ok bool) {
	switch s := stmt.(type) {
	case *ast.InsertStmt:
		if s.IsReplace {
			return "DML", "REPLACE", true
		}
		return "DML", "INSERT", true
	case *ast.UpdateStmt:
		return "DML", "UPDATE", true
	case *ast.DeleteStmt:
		return "DML", "DELETE", true
	case *ast.CreateTableStmt:
		return "DDL", "CREATE TABLE", true
	case *ast.AlterTableStmt:
		return "DDL", "ALTER TABLE", true
	case *ast.DropTableStmt:
		if s.IsView {
			return "DDL", "DROP VIEW", true
		}
		return "DDL", "DROP TABLE", true
	case *ast.TruncateTableStmt:
		return "DDL", "TRUNCATE TABLE", true
	case *ast.RenameTableStmt:
		return "DDL", "RENAME TABLE", true
	case *ast.CreateIndexStmt:
		return "DDL", "CREATE INDEX", true
	case *ast.DropIndexStmt:
		return "DDL", "DROP INDEX", true
	default:
		return "", "", false
	}
}

func allChangeStatements(nodes []ast.StmtNode) bool {
	for _, n := range nodes {
		if _, _, ok := classifyChangeStmt(n); !ok {
			return false
		}
	}
	return len(nodes) > 0
}

// CheckSQL 在本地校验编辑器文本，识别语法错误位置以及单条或多条 SQL 上线变更风险。
func (a *App) CheckSQL(text string) SQLCheck {
	_, check := parseSQL(text)
	return check
}

// InspectChangeSQL 供前端上线面板在切换目标实例、数据库或备份开关时实时评估语法与风险。
func (a *App) InspectChangeSQL(text, database, instance string, noBackup bool) m.SQLAudit {
	backup := "是"
	if noBackup {
		backup = "否"
	}
	return auditChangeSQL(text, database, instance, backup, 0, nil)
}

type tableCollector struct {
	database      string
	mismatch      bool
	mismatchName  string
	tables        []string
}

func (v *tableCollector) Enter(n ast.Node) (ast.Node, bool) {
	if table, ok := n.(*ast.TableName); ok {
		if v.database != "" && table.Schema.O != "" && table.Schema.O != v.database {
			v.mismatch = true
			v.mismatchName = table.Schema.O + "." + table.Name.O
			return n, true
		}
		name := table.Name.O
		if name != "" && !slices.Contains(v.tables, name) {
			v.tables = append(v.tables, name)
		}
	}
	return n, false
}

func (v *tableCollector) Leave(n ast.Node) (ast.Node, bool) { return n, !v.mismatch }

func hasConditionalComment(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "/*!") || strings.Contains(lower, "/*m!") || strings.Contains(lower, "/*t!")
}

func isProdInstance(name string) bool {
	return name != "" && (prodPattern.MatchString(name) || strings.Contains(name, "生产"))
}

func appendUnique(list []string, items ...string) []string {
	for _, item := range items {
		if item != "" && !slices.Contains(list, item) {
			list = append(list, item)
		}
	}
	return list
}

func formatTables(names []string) string {
	if len(names) == 0 {
		return "目标表"
	}
	return strings.Join(names, "、")
}

func auditChangeSQL(text, database, instance, backup string, affected int64, serverAdvices []string) m.SQLAudit {
	var out m.SQLAudit
	if strings.TrimSpace(text) == "" {
		out.Line, out.Column = 1, 1
		out.Error = "请输入至少一条 DML 或 DDL 上线 SQL 语句"
		return out
	}
	nodes, check := parseSQL(text)
	if check.Message != "" {
		out.Line, out.Column, out.Error = check.Line, check.Column, check.Message
		return out
	}
	if len(nodes) == 0 {
		out.Line, out.Column = 1, 1
		out.Error = "请输入至少一条有效的 DML 或 DDL 上线 SQL 语句"
		return out
	}
	if hasConditionalComment(text) {
		out.Line, out.Column = 1, 1
		out.Error = "禁止包含 MySQL 条件可执行注释（/*! ... */），请改为标准语句"
		return out
	}
	for i, node := range nodes {
		if _, _, ok := classifyChangeStmt(node); !ok {
			out.Line, out.Column = int(max(1, node.OriginTextPosition())), 1
			out.Error = fmt.Sprintf("第 %d 条语句不是受支持的上线语句，仅允许 INSERT、REPLACE、UPDATE、DELETE 及表或索引 DDL", i+1)
			return out
		}
		col := &tableCollector{database: database}
		if _, ok := node.Accept(col); !ok || col.mismatch {
			out.Line, out.Column = 1, 1
			if col.mismatchName != "" {
				out.Error = fmt.Sprintf("第 %d 条语句引用的库表 %s 与目标库 %s 不一致", i+1, col.mismatchName, database)
			} else {
				out.Error = "SQL 中的库名与变更目标不一致，请检查所选数据库"
			}
			return out
		}
	}
	return auditParsedNodes(nodes, database, instance, backup, affected, serverAdvices)
}

func auditParsedNodes(nodes []ast.StmtNode, _, instance, backup string, affected int64, serverAdvices []string) m.SQLAudit {
	out := m.SQLAudit{
		Valid:          true,
		StatementCount: len(nodes),
	}
	addRisk := func(id, level string, stmt int, title, detail string) {
		if level == "high" {
			out.HighRisk = true
		}
		out.Risks = append(out.Risks, m.SQLRisk{
			ID:        id,
			Level:     level,
			Statement: stmt,
			Title:     title,
			Detail:    detail,
		})
	}

	for i, node := range nodes {
		idx := i + 1
		kind, opName, _ := classifyChangeStmt(node)
		if kind == "DML" {
			out.DMLCount++
		} else if kind == "DDL" {
			out.DDLCount++
		}
		out.Operations = appendUnique(out.Operations, opName)

		col := &tableCollector{}
		node.Accept(col)
		out.Tables = appendUnique(out.Tables, col.tables...)
		tbl := formatTables(col.tables)

		switch op := node.(type) {
		case *ast.UpdateStmt:
			if len(col.tables) > 1 {
				addRisk(fmt.Sprintf("s%d_multi_update", idx), "high", idx, "多表关联更新",
					fmt.Sprintf("第 %d 条语句：UPDATE 涉及多表关联（%s），锁范围难预估，请核实关联键唯一性", idx, tbl))
			}
			switch policy.ClassifyWhere(op.Where) {
			case "missing":
				addRisk(fmt.Sprintf("s%d_update_no_where", idx), "high", idx, "无条件全表更新",
					fmt.Sprintf("第 %d 条语句：UPDATE 表 %s 缺少 WHERE 条件，执行后将更新全表所有记录", idx, tbl))
			case "tautology":
				addRisk(fmt.Sprintf("s%d_update_tautology", idx), "high", idx, "恒真条件全表更新",
					fmt.Sprintf("第 %d 条语句：UPDATE 表 %s 的 WHERE 条件恒真或无实质过滤（如 1=1 / 全通配），将更新全表数据", idx, tbl))
			case "complex":
				addRisk(fmt.Sprintf("s%d_update_complex_where", idx), "medium", idx, "复杂条件更新",
					fmt.Sprintf("第 %d 条语句：UPDATE 表 %s 的 WHERE 为跨列或子查询表达式，请核实实际命中行数", idx, tbl))
			}
		case *ast.DeleteStmt:
			if op.IsMultiTable || len(col.tables) > 1 {
				addRisk(fmt.Sprintf("s%d_multi_delete", idx), "high", idx, "多表关联删除",
					fmt.Sprintf("第 %d 条语句：DELETE 涉及多表关联（%s），请严格核对目标表及关联条件", idx, tbl))
			}
			switch policy.ClassifyWhere(op.Where) {
			case "missing":
				addRisk(fmt.Sprintf("s%d_delete_no_where", idx), "high", idx, "无条件全表删除",
					fmt.Sprintf("第 %d 条语句：DELETE 表 %s 缺少 WHERE 条件，执行后将删除全表所有记录", idx, tbl))
			case "tautology":
				addRisk(fmt.Sprintf("s%d_delete_tautology", idx), "high", idx, "恒真条件全表删除",
					fmt.Sprintf("第 %d 条语句：DELETE 表 %s 的 WHERE 条件恒真或无实质过滤（如 1=1 / 全通配），将清空全表数据", idx, tbl))
			case "complex":
				addRisk(fmt.Sprintf("s%d_delete_complex_where", idx), "medium", idx, "复杂条件删除",
					fmt.Sprintf("第 %d 条语句：DELETE 表 %s 的 WHERE 为跨列或子查询表达式，请核实实际删除范围", idx, tbl))
			}
		case *ast.InsertStmt:
			if op.IsReplace {
				addRisk(fmt.Sprintf("s%d_replace_into", idx), "medium", idx, "REPLACE 覆盖写入",
					fmt.Sprintf("第 %d 条语句：REPLACE INTO 表 %s 在唯一键冲突时会先删旧行再插入，可能改变自增主键", idx, tbl))
			}
			if op.Select != nil {
				addRisk(fmt.Sprintf("s%d_insert_select", idx), "medium", idx, "查询导入写入",
					fmt.Sprintf("第 %d 条语句：INSERT INTO %s ... SELECT 从查询批量写入，可能持有源表读锁并产生大事务", idx, tbl))
			} else if len(op.Lists) >= 200 {
				addRisk(fmt.Sprintf("s%d_bulk_insert", idx), "medium", idx, "大批量写入",
					fmt.Sprintf("第 %d 条语句：单条 INSERT 向表 %s 批量写入 %d 行，请评估事务大小与主从延迟", idx, tbl, len(op.Lists)))
			}
		case *ast.DropTableStmt:
			kindLabel := "表"
			if op.IsView {
				kindLabel = "视图"
			}
			addRisk(fmt.Sprintf("s%d_drop_table", idx), "high", idx, "高危删表操作",
				fmt.Sprintf("第 %d 条语句：DROP 将永久删除%s %s，结构与数据不可通过常规备份回滚", idx, kindLabel, tbl))
		case *ast.TruncateTableStmt:
			addRisk(fmt.Sprintf("s%d_truncate_table", idx), "high", idx, "高危清空整表",
				fmt.Sprintf("第 %d 条语句：TRUNCATE 将立即清空整张表 %s 并重置自增主键，无法生成行级回滚语句", idx, tbl))
		case *ast.RenameTableStmt:
			addRisk(fmt.Sprintf("s%d_rename_table", idx), "high", idx, "重命名数据表",
				fmt.Sprintf("第 %d 条语句：RENAME TABLE 重命名表（%s），请确认线上读写服务已同步兼容", idx, tbl))
		case *ast.DropIndexStmt:
			addRisk(fmt.Sprintf("s%d_drop_index", idx), "high", idx, "删除索引风险",
				fmt.Sprintf("第 %d 条语句：删除表 %s 的索引 %s，请确认线上查询已不依赖该索引，防止慢查询激增", idx, tbl, op.IndexName))
		case *ast.CreateIndexStmt:
			addRisk(fmt.Sprintf("s%d_create_index", idx), "medium", idx, "新建索引锁评估",
				fmt.Sprintf("第 %d 条语句：在表 %s 上新建索引 %s，大表执行可能引起 MDL 锁等待或主从延迟", idx, tbl, op.IndexName))
		case *ast.AlterTableStmt:
			inspectAlterSpecs(idx, tbl, op, addRisk)
		}
	}

	switch {
	case out.DMLCount > 0 && out.DDLCount > 0:
		out.SQLType = "DDL+DML"
		addRisk("ticket_mixed_ddl_dml", "high", 0, "DDL 与 DML 混合提交",
			fmt.Sprintf("工单同时包含 DDL（%d 条）与 DML（%d 条）语句，DDL 会触发隐式提交且无法整体原子回滚，建议拆分为独立工单", out.DDLCount, out.DMLCount))
	case out.DDLCount > 0:
		out.SQLType = "DDL"
	case out.DMLCount > 0:
		out.SQLType = "DML"
	}

	if isProdInstance(instance) {
		addRisk("ticket_prod_env", "medium", 0, "生产环境变更",
			fmt.Sprintf("目标实例 %s 属于生产环境，请确认执行窗口、上下游影响及应急回滚方案", instance))
	}
	if out.DMLCount > 0 && (backup == "否" || strings.EqualFold(backup, "false") || strings.EqualFold(backup, "no")) {
		addRisk("ticket_no_backup", "high", 0, "未开启执行备份",
			"当前工单包含 DML 数据变更但未开启备份（备份：否），执行后将无法自动生成回滚 SQL")
	}
	if len(nodes) >= 5 {
		addRisk("ticket_batch_count", "medium", 0, "多语句批量变更",
			fmt.Sprintf("单次工单包含 %d 条 SQL 语句，请核对语句执行顺序与中途失败恢复策略", len(nodes)))
	}
	if affected >= 10000 {
		addRisk("ticket_affected_rows", "high", 0, "预计影响行数极高",
			fmt.Sprintf("服务端预检预计影响 %d 行数据，可能引发长时间锁等待及主从延迟，请考虑分批执行", affected))
	} else if affected >= 1000 {
		addRisk("ticket_affected_rows", "medium", 0, "预计影响行数较大",
			fmt.Sprintf("服务端预检预计影响 %d 行数据，请评估行锁持有时长与主从复制延迟", affected))
	}
	for i, adv := range serverAdvices {
		if adv != "" {
			addRisk(fmt.Sprintf("server_advice_%d", i+1), "medium", 0, "服务端审核规则提醒", adv)
		}
	}
	return out
}

func inspectAlterSpecs(idx int, tbl string, op *ast.AlterTableStmt, addRisk func(id, level string, stmt int, title, detail string)) {
	var dropCols, modCols, dropIdx []string
	renamed := false
	dropPartition := false
	generalDDL := false
	for _, spec := range op.Specs {
		if spec == nil {
			continue
		}
		switch spec.Tp {
		case ast.AlterTableDropColumn:
			name := ""
			if spec.OldColumnName != nil {
				name = spec.OldColumnName.Name.O
			}
			dropCols = appendUnique(dropCols, maxString(name, "字段"))
		case ast.AlterTableModifyColumn, ast.AlterTableChangeColumn:
			name := ""
			if spec.OldColumnName != nil {
				name = spec.OldColumnName.Name.O
			} else if len(spec.NewColumns) > 0 && spec.NewColumns[0].Name != nil {
				name = spec.NewColumns[0].Name.Name.O
			}
			modCols = appendUnique(modCols, maxString(name, "字段"))
		case ast.AlterTableDropIndex, ast.AlterTableDropForeignKey:
			dropIdx = appendUnique(dropIdx, maxString(spec.Name, "索引"))
		case ast.AlterTableDropPrimaryKey:
			dropIdx = appendUnique(dropIdx, "PRIMARY KEY")
		case ast.AlterTableRenameTable:
			renamed = true
		case ast.AlterTableDropPartition, ast.AlterTableTruncatePartition:
			dropPartition = true
		default:
			generalDDL = true
		}
	}
	if len(dropCols) > 0 {
		addRisk(fmt.Sprintf("s%d_alter_drop_col", idx), "high", idx, "删除表字段",
			fmt.Sprintf("第 %d 条语句：ALTER TABLE %s 删除字段（%s），历史数据将永久丢失，请确认应用代码已移除引用", idx, tbl, strings.Join(dropCols, "、")))
	}
	if len(dropIdx) > 0 {
		addRisk(fmt.Sprintf("s%d_alter_drop_idx", idx), "high", idx, "删除主键或索引",
			fmt.Sprintf("第 %d 条语句：ALTER TABLE %s 删除主键或索引（%s），可能导致线上查询退化为全表扫描", idx, tbl, strings.Join(dropIdx, "、")))
	}
	if len(modCols) > 0 {
		addRisk(fmt.Sprintf("s%d_alter_mod_col", idx), "high", idx, "变更字段类型或定义",
			fmt.Sprintf("第 %d 条语句：ALTER TABLE %s 修改字段定义（%s），可能触发锁表重建及历史数据截断风险", idx, tbl, strings.Join(modCols, "、")))
	}
	if renamed {
		addRisk(fmt.Sprintf("s%d_alter_rename_tbl", idx), "high", idx, "表重命名变更",
			fmt.Sprintf("第 %d 条语句：ALTER TABLE %s 包含重命名表操作，请确认线上服务读写已兼容切换", idx, tbl))
	}
	if dropPartition {
		addRisk(fmt.Sprintf("s%d_alter_drop_part", idx), "high", idx, "删除或清空表分区",
			fmt.Sprintf("第 %d 条语句：ALTER TABLE %s 删除或清空分区，分区数据将不可恢复", idx, tbl))
	}
	if generalDDL {
		addRisk(fmt.Sprintf("s%d_alter_ddl", idx), "medium", idx, "表结构变更锁评估",
			fmt.Sprintf("第 %d 条语句：ALTER TABLE %s 新增字段或约束，大表执行前请评估表数据量、Online DDL 与 MDL 元数据锁等待", idx, tbl))
	}
}

func maxString(val, fallback string) string {
	if val != "" {
		return val
	}
	return fallback
}

func validateChange(text, database string) error {
	audit := auditChangeSQL(text, database, "", "", 0, nil)
	if !audit.Valid {
		return errors.New(audit.Error)
	}
	return nil
}
