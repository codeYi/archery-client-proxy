// Package readonly 在请求发送前解析单条 SQL，防止误执行写入或带副作用的语句。
// 最终权限边界仍是 Archery 和其绑定的只读数据库账号。
package readonly

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	_ "github.com/pingcap/tidb/pkg/parser/test_driver"
)

var errUnsafe = errors.New("只允许单条只读 SELECT、表结构 SHOW 或 EXPLAIN 查询，不支持写入、加锁、变量及自定义函数")

// 只接受常见无副作用的内置函数，未识别的函数不会发往服务端。
var functions = func() map[string]bool {
	out := map[string]bool{}
	for _, name := range strings.Fields(`
 abs acos asin atan atan2 ceil ceiling cos cot degrees div exp floor ln log log2 log10 mod pi pow power radians rand round sign sin sqrt tan truncate
 ascii bin bit_length char char_length character_length concat concat_ws elt field find_in_set format from_base64 hex instr lcase left length locate lower lpad ltrim mid oct octet_length ord position regexp_like regexp_replace regexp_substr repeat replace reverse right rpad rtrim space strcmp substr substring substring_index trim ucase unhex upper
 adddate addtime curdate current_date current_time current_timestamp curtime date datediff date_add date_format date_sub day dayname dayofmonth dayofweek dayofyear extract from_days from_unixtime hour last_day localtime localtimestamp makedate maketime microsecond minute month monthname now period_add period_diff quarter sec_to_time second str_to_date subdate subtime sysdate time timediff timestamp timestampadd timestampdiff time_format time_to_sec to_days unix_timestamp utc_date utc_time utc_timestamp week weekday weekofyear year yearweek convert_tz
 coalesce if ifnull nullif greatest least isnull any_value convert cast database schema version
 json_array json_arrayagg json_contains json_contains_path json_depth json_extract json_keys json_length json_object json_objectagg json_quote json_search json_type json_unquote json_valid
 count sum avg min max group_concat rank dense_rank row_number lag lead first_value last_value
 `) {
		out[name] = true
	}
	return out
}()

// Target 是单表查询的申请提示。多表或 CTE 查询由用户在表单里选择目标。
type Target struct {
	Database string `json:"database"`
	Table    string `json:"table"`
}

func Validate(sql string) error {
	_, err := Inspect(sql)
	return err
}
func Inspect(sql string) (Target, error) {
	_, target, e := Parse(sql)
	return target, e
}

// IsDataQuery 只识别顶层数据查询。查看结构和执行计划时不引导申请数据权限。
func IsDataQuery(stmt ast.StmtNode) bool {
	switch stmt.(type) {
	case *ast.SelectStmt, *ast.SetOprStmt:
		return true
	default:
		return false
	}
}

// SourceColumns 对已定位到唯一表的查询，按结果顺序还原原始字段名。
// 表头可能是别名，表达式、派生表和集合查询不能据此推断写入字段。
func SourceColumns(stmt ast.StmtNode, headers []string) []string {
	q, ok := stmt.(*ast.SelectStmt)
	if !ok || q.From == nil || q.From.TableRefs == nil || q.From.TableRefs.Right != nil ||
		q.Fields == nil || q.GroupBy != nil || q.With != nil {
		return nil
	}
	source, ok := q.From.TableRefs.Left.(*ast.TableSource)
	if !ok {
		return nil
	}
	if _, ok := source.Source.(*ast.TableName); !ok {
		return nil
	}
	fields := q.Fields.Fields
	if len(fields) == 1 && fields[0].WildCard != nil {
		return headers
	}
	if len(fields) != len(headers) {
		return nil
	}
	columns := make([]string, len(fields))
	for i, field := range fields {
		col, ok := field.Expr.(*ast.ColumnNameExpr)
		if !ok || col.Name == nil {
			return nil
		}
		columns[i] = col.Name.Name.O
		label := field.AsName.O
		if label == "" {
			label = columns[i]
		}
		if !strings.EqualFold(label, headers[i]) {
			return nil
		}
	}
	return columns
}

// Parse 一次解析并完成只读检查，同一个语法树供查询权限提示和导出条件检查使用。
func Parse(sql string) (stmt ast.StmtNode, target Target, err error) {
	if len(sql) > 256*1024 || !utf8.ValidString(sql) || strings.ContainsAny(sql, "\x00") || strings.Contains(sql, "/*!") || strings.Contains(strings.ToLower(sql), "/*m!") || strings.Contains(sql, "/*+") {
		return nil, Target{}, errUnsafe
	}
	defer func() {
		if recover() != nil {
			err = errUnsafe
		}
	}()
	stmt, e := parser.New().ParseOneStmt(sql, "utf8mb4", "")
	if e != nil {
		return nil, Target{}, errors.New("请检查 MySQL 语法，每次只能执行一条完整的只读语句")
	}
	v := &visitor{}
	if _, ok := stmt.Accept(v); !ok || v.invalid {
		return nil, Target{}, errUnsafe
	}
	if v.refs == 1 {
		return stmt, v.target, nil
	}
	return stmt, Target{}, nil
}

type visitor struct {
	invalid bool
	refs    int
	target  Target
}

func (v *visitor) Enter(n ast.Node) (ast.Node, bool) {
	switch t := n.(type) {
	case *ast.TableName:
		v.refs++
		v.target = Target{Database: t.Schema.O, Table: t.Name.O}
	case *ast.CommonTableExpression:
		v.refs += 2
	case *ast.SelectStmt:
		v.invalid = t.SelectIntoOpt != nil || t.LockInfo != nil && t.LockInfo.LockType != ast.SelectLockNone
	case *ast.SetOprStmt:
	case *ast.ShowStmt:
		switch t.Tp {
		case ast.ShowDatabases, ast.ShowTables, ast.ShowTableStatus, ast.ShowColumns, ast.ShowCreateTable, ast.ShowCreateView, ast.ShowIndex, ast.ShowCreateDatabase:
		default:
			v.invalid = true
		}
	case *ast.ExplainStmt:
		v.invalid = t.Analyze
	case *ast.FuncCallExpr:
		v.invalid = t.Schema.O != "" || !functions[t.FnName.L]
	case *ast.VariableExpr, ast.StmtNode:
		v.invalid = true
	}
	return n, v.invalid
}
func (v *visitor) Leave(n ast.Node) (ast.Node, bool) { return n, !v.invalid }
