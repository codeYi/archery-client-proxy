package mcpquery

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"archery-desktop/internal/readonly"

	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/format"
	"github.com/pingcap/tidb/pkg/parser/opcode"
)

// 使用和桌面查询相同的只读解析器，再限制为可核对的单表语法。发送重新生成的
// SQL，避免将客户端原文中的注释、转义及语句分隔符传给数据库。
func (s Scope) selectSQL(ctx context.Context, src Source, sql string) (string, int, error) {
	if utf8.RuneCountInString(sql) > 8192 {
		return "", 0, errSQL
	}
	stmt, target, err := readonly.Parse(sql)
	q, ok := stmt.(*ast.SelectStmt)
	if err != nil || !ok || q.Kind != ast.SelectStmtKindSelect || q.From == nil || q.From.TableRefs == nil || q.From.TableRefs.Right != nil ||
		q.Fields == nil || len(q.Fields.Fields) > 32 || q.Where == nil || q.With != nil || q.GroupBy != nil || q.Having != nil ||
		len(q.WindowSpecs) > 0 || q.SelectStmtOpts == nil || q.CalcFoundRows || q.SelectIntoOpt != nil || !s.permits(target.Table) ||
		(target.Database != "" && target.Database != s.Database) {
		return "", 0, errSQL
	}
	from, ok := q.From.TableRefs.Left.(*ast.TableSource)
	if !ok {
		return "", 0, errSQL
	}
	tn, ok := from.Source.(*ast.TableName)
	if !ok || tn.AsOf != nil || tn.TableSample != nil || len(tn.PartitionNames) > 0 || len(tn.IndexHints) > 0 {
		return "", 0, errSQL
	}
	limit := s.MaxRows
	if q.Limit != nil {
		count, ok := q.Limit.Count.(ast.ValueExpr)
		if !ok || q.Limit.Offset != nil {
			return "", 0, errSQL
		}
		n, err := strconv.Atoi(fmt.Sprint(count.GetValue()))
		if err != nil || n <= 0 {
			return "", 0, errSQL
		}
		limit = min(n, limit)
	}
	alias := cmp.Or(from.AsName.O, target.Table)
	var fields []string
	field := func(expr ast.ExprNode) bool {
		col, ok := expr.(*ast.ColumnNameExpr)
		if !ok || col.Name == nil || (col.Name.Schema.O != "" && col.Name.Schema.O != s.Database) ||
			(col.Name.Table.O != "" && col.Name.Table.O != alias) {
			return false
		}
		fields = append(fields, col.Name.Name.O)
		return true
	}
	if !validFilter(q.Where, field) {
		return "", 0, errSQL
	}
	for _, f := range q.Fields.Fields {
		if field(f.Expr) {
			continue
		}
		agg, ok := f.Expr.(*ast.AggregateFuncExpr)
		if !ok || len(agg.Args) != 1 || agg.Order != nil {
			return "", 0, errSQL
		}
		switch strings.ToLower(agg.F) {
		case "count":
			if x, ok := agg.Args[0].(ast.ValueExpr); ok && fmt.Sprint(x.GetValue()) == "1" {
				continue
			}
		case "sum", "avg", "min", "max":
		default:
			return "", 0, errSQL
		}
		if !field(agg.Args[0]) {
			return "", 0, errSQL
		}
	}
	if q.OrderBy != nil {
		for _, item := range q.OrderBy.Items {
			if !field(item.Expr) {
				return "", 0, errSQL
			}
		}
	}
	info, err := s.describe(ctx, src, target.Table)
	if err != nil {
		return "", 0, err
	}
	for _, name := range fields {
		if info.fields[name] == nil {
			return "", 0, errArgs
		}
	}
	q.Limit = &ast.Limit{Count: ast.NewValueExpr(int64(limit), "", "")}
	var b strings.Builder
	flags := format.DefaultRestoreFlags | format.RestoreStringEscapeBackslash | format.RestoreStringWithoutCharset | format.RestoreSpacesAroundBinaryOperation
	if q.Restore(format.NewRestoreCtx(flags, &b)) != nil {
		return "", 0, errSQL
	}
	return b.String(), limit, nil
}

// 每个筛选分支都须引用实际字段，禁止用常量、字段自比较或嵌套查询代替条件。
func validFilter(expr ast.ExprNode, field func(ast.ExprNode) bool) bool {
	literal := func(x ast.ExprNode) bool {
		if n, ok := x.(*ast.UnaryOperationExpr); ok && n.Op == opcode.Minus {
			x = n.V
		}
		value, ok := x.(ast.ValueExpr)
		return ok && value.GetValue() != nil
	}
	switch x := expr.(type) {
	case *ast.ParenthesesExpr:
		return validFilter(x.Expr, field)
	case *ast.BinaryOperationExpr:
		switch x.Op {
		case opcode.LogicAnd, opcode.LogicOr:
			return validFilter(x.L, field) && validFilter(x.R, field)
		case opcode.EQ, opcode.NE, opcode.GE, opcode.LE, opcode.GT, opcode.LT:
			return field(x.L) && literal(x.R)
		}
	case *ast.IsNullExpr:
		return field(x.Expr)
	case *ast.BetweenExpr:
		return field(x.Expr) && literal(x.Left) && literal(x.Right)
	case *ast.PatternInExpr:
		if x.Sel != nil || len(x.List) == 0 || len(x.List) > 32 || !field(x.Expr) {
			return false
		}
		for _, item := range x.List {
			if !literal(item) {
				return false
			}
		}
		return true
	}
	return false
}
