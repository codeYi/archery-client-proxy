package desktop

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	_ "github.com/pingcap/tidb/pkg/parser/test_driver"
)

// SQLCheck 只返回编辑器需要的定位信息，不把解析器的 SQL 片段写到日志或错误中。
type SQLCheck struct {
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
	Change  bool   `json:"change"`
	Risk    string `json:"risk"`
}

var syntaxAt = regexp.MustCompile(`line (\d+) column (\d+)`)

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
	if len(nodes) == 1 {
		switch nodes[0].(type) {
		case *ast.InsertStmt, *ast.UpdateStmt, *ast.DeleteStmt,
			*ast.CreateTableStmt, *ast.AlterTableStmt, *ast.DropTableStmt,
			*ast.TruncateTableStmt, *ast.RenameTableStmt, *ast.CreateIndexStmt, *ast.DropIndexStmt:
			result.Change = true
		}
		switch op := nodes[0].(type) {
		case *ast.UpdateStmt:
			if op.Where == nil {
				result.Risk = "UPDATE 缺少 WHERE，请确认更新范围"
			}
		case *ast.DeleteStmt:
			if op.Where == nil {
				result.Risk = "DELETE 缺少 WHERE，请确认删除范围"
			}
		case *ast.TruncateTableStmt:
			result.Risk = "TRUNCATE 将清空整张表"
		case *ast.DropTableStmt:
			result.Risk = "DROP 将删除表或视图"
		}
	}
	return
}

// CheckSQL 在本地校验整个编辑器。运行或预检时再校验光标或选区对应的单条语句。
func (a *App) CheckSQL(text string) SQLCheck {
	_, check := parseSQL(text)
	return check
}

type schemaCheck struct {
	database string
	mismatch bool
}

func (v *schemaCheck) Enter(n ast.Node) (ast.Node, bool) {
	if table, ok := n.(*ast.TableName); ok && table.Schema.O != "" && table.Schema.O != v.database {
		v.mismatch = true
	}
	return n, v.mismatch
}
func (v *schemaCheck) Leave(n ast.Node) (ast.Node, bool) { return n, !v.mismatch }

func validateChange(text, database string) error {
	nodes, check := parseSQL(text)
	if check.Message != "" {
		return errors.New(check.Message)
	}
	lower := strings.ToLower(text)
	if !check.Change || strings.Contains(lower, "/*!") || strings.Contains(lower, "/*m!") || strings.Contains(lower, "/*t!") {
		return errors.New("请选中一条 INSERT、REPLACE、UPDATE、DELETE 或表、索引变更语句")
	}
	v := &schemaCheck{database: database}
	if _, ok := nodes[0].Accept(v); !ok || v.mismatch {
		return errors.New("SQL 中的库名与变更目标不一致，请检查所选数据库")
	}
	return nil
}
