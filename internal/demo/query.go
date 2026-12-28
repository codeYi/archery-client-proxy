package demo

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	m "archery-desktop/internal/model"

	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/opcode"
	_ "github.com/pingcap/tidb/pkg/parser/test_driver"
)

var errSQL = errors.New("离线演示支持单表 SELECT、简单比较、排序、COUNT(*) 和 LIMIT。可试 SELECT * FROM orders LIMIT 10")

// 只解释支持的语法树节点，不执行任何 SQL。无法模拟的表达式明确告知用户。
func (c *Client) Query(ctx context.Context, req m.Query) (result m.Result, err error) {
	if err = c.check(ctx); err != nil {
		return m.Result{}, err
	}
	if req.Instance != instanceName || (req.Database != "commerce" && req.Database != "reports") {
		return m.Result{}, errObject
	}
	if len(req.SQL) > 256<<10 || req.Limit < 0 {
		return m.Result{}, errSQL
	}
	start := time.Now()
	stmt, err := parser.New().ParseOneStmt(req.SQL, "utf8mb4", "")
	if err != nil {
		return m.Result{}, errSQL
	}
	switch q := stmt.(type) {
	case *ast.SelectStmt:
		result, err = preview(req.Database, q)
	case *ast.ShowStmt:
		result, err = show(req.Database, q)
	default:
		return m.Result{}, errSQL
	}
	if err != nil {
		return m.Result{}, err
	}
	if req.Limit > 0 && req.Limit < len(result.Rows) {
		result.Rows = result.Rows[:req.Limit]
	}
	result.Duration = fmt.Sprintf("%.4f", time.Since(start).Seconds())
	result.Delay = "0"
	return result, ctx.Err()
}

func show(db string, q *ast.ShowStmt) (m.Result, error) {
	if q.Where != nil || q.Pattern != nil || q.Full || q.Limit != nil {
		return m.Result{}, errSQL
	}
	if q.DBName != "" {
		db = q.DBName
	}
	switch q.Tp {
	case ast.ShowDatabases:
		return m.Result{Columns: []string{"Database"}, Rows: [][]*string{{ptr("commerce")}, {ptr("reports")}}}, nil
	case ast.ShowTables:
		r := m.Result{Columns: []string{"Tables_in_" + db}}
		for _, t := range catalog {
			if t.db == db {
				r.Rows = append(r.Rows, []*string{ptr(t.name)})
			}
		}
		if len(r.Rows) == 0 {
			return m.Result{}, errObject
		}
		return r, nil
	case ast.ShowCreateTable:
		if q.Table == nil {
			return m.Result{}, errSQL
		}
		t, err := lookup(cmp.Or(q.Table.Schema.L, db), q.Table.Name.L)
		if err != nil {
			return m.Result{}, err
		}
		return m.Result{Columns: []string{"Table", "Create Table"}, Rows: [][]*string{{ptr(t.name), ptr(t.structure())}}}, nil
	}
	return m.Result{}, errSQL
}

func ptr(s string) *string { return &s }

func preview(db string, q *ast.SelectStmt) (m.Result, error) {
	if q.Distinct || q.GroupBy != nil || q.Having != nil || q.With != nil || q.SelectIntoOpt != nil ||
		len(q.WindowSpecs) > 0 || q.Fields == nil || q.LockInfo != nil && q.LockInfo.LockType != ast.SelectLockNone {
		return m.Result{}, errSQL
	}
	var r m.Result
	if q.From == nil {
		if q.Where != nil || q.OrderBy != nil {
			return m.Result{}, errSQL
		}
		var row []*string
		for _, field := range q.Fields.Fields {
			value, ok := field.Expr.(ast.ValueExpr)
			if !ok {
				return m.Result{}, errSQL
			}
			name := "NULL"
			var cell *string
			if v := value.GetValue(); v != nil {
				name = fmt.Sprint(v)
				cell = ptr(name)
			}
			r.Columns = append(r.Columns, cmp.Or(field.AsName.O, name))
			row = append(row, cell)
		}
		r.Rows = [][]*string{row}
		return limit(r, q.Limit)
	}
	if q.From.TableRefs == nil || q.From.TableRefs.Right != nil {
		return m.Result{}, errSQL
	}
	source, ok := q.From.TableRefs.Left.(*ast.TableSource)
	if !ok {
		return m.Result{}, errSQL
	}
	name, ok := source.Source.(*ast.TableName)
	if !ok || name.AsOf != nil || name.TableSample != nil || len(name.PartitionNames) > 0 {
		return m.Result{}, errSQL
	}
	t, err := lookup(cmp.Or(name.Schema.L, db), name.Name.L)
	if err != nil {
		return m.Result{}, err
	}
	if t.restricted {
		return m.Result{}, m.ErrDenied
	}
	alias := cmp.Or(source.AsName.L, t.name)
	fields := func(expr ast.ExprNode) int {
		col, ok := expr.(*ast.ColumnNameExpr)
		if !ok || col.Name == nil || (col.Name.Table.L != "" && col.Name.Table.L != alias) || (col.Name.Schema.L != "" && col.Name.Schema.L != t.db) {
			return -1
		}
		return slices.IndexFunc(t.columns, func(f column) bool { return f.name == col.Name.Name.L })
	}
	rows := slices.Clone(t.rows)
	if q.Where != nil {
		cond, ok := q.Where.(*ast.BinaryOperationExpr)
		if !ok {
			return m.Result{}, errSQL
		}
		i := fields(cond.L)
		val, ok := cond.R.(ast.ValueExpr)
		if i < 0 || !ok || val.GetValue() == nil {
			return m.Result{}, errSQL
		}
		expected := fmt.Sprint(val.GetValue())
		if !t.columns[i].valid(expected) {
			return m.Result{}, errSQL
		}
		match := map[opcode.Op]func(int) bool{
			opcode.EQ: func(n int) bool { return n == 0 }, opcode.NE: func(n int) bool { return n != 0 },
			opcode.LT: func(n int) bool { return n < 0 }, opcode.LE: func(n int) bool { return n <= 0 },
			opcode.GT: func(n int) bool { return n > 0 }, opcode.GE: func(n int) bool { return n >= 0 },
		}[cond.Op]
		if match == nil {
			return m.Result{}, errSQL
		}
		rows = slices.DeleteFunc(rows, func(row []string) bool { return !match(t.columns[i].compare(row[i], expected)) })
	}
	if q.OrderBy != nil {
		if len(q.OrderBy.Items) != 1 {
			return m.Result{}, errSQL
		}
		by := q.OrderBy.Items[0]
		i := fields(by.Expr)
		if i < 0 {
			return m.Result{}, errSQL
		}
		slices.SortStableFunc(rows, func(a, b []string) int {
			order := t.columns[i].compare(a[i], b[i])
			if by.Desc {
				return -order
			}
			return order
		})
	}
	var indices []int
	for _, field := range q.Fields.Fields {
		if star := field.WildCard; star != nil {
			if star.Table.L != "" && star.Table.L != alias || star.Schema.L != "" && star.Schema.L != t.db {
				return m.Result{}, errSQL
			}
			for i, col := range t.columns {
				indices = append(indices, i)
				r.Columns = append(r.Columns, col.name)
			}
			continue
		}
		if agg, ok := field.Expr.(*ast.AggregateFuncExpr); ok {
			if len(q.Fields.Fields) != 1 || !strings.EqualFold(agg.F, "count") || agg.Distinct || len(agg.Args) != 1 {
				return m.Result{}, errSQL
			}
			value, ok := agg.Args[0].(ast.ValueExpr)
			if !ok || fmt.Sprint(value.GetValue()) != "1" {
				return m.Result{}, errSQL
			}
			r.Columns = []string{cmp.Or(field.AsName.O, "COUNT(*)")}
			r.Rows = [][]*string{{ptr(strconv.Itoa(len(rows)))}}
			return limit(r, q.Limit)
		}
		i := fields(field.Expr)
		if i < 0 {
			return m.Result{}, errors.New("演示表未找到相应字段，或表达式超出演示范围")
		}
		indices = append(indices, i)
		r.Columns = append(r.Columns, cmp.Or(field.AsName.O, t.columns[i].name))
	}
	r.Rows = make([][]*string, len(rows))
	for i, row := range rows {
		line := make([]*string, len(indices))
		for j, index := range indices {
			line[j] = ptr(row[index])
		}
		r.Rows[i] = line
	}
	return limit(r, q.Limit)
}

func (c column) valid(value string) bool {
	if strings.HasPrefix(c.kind, "decimal") {
		_, e := strconv.ParseFloat(value, 64)
		return e == nil
	}
	if strings.Contains(c.kind, "int") {
		_, e := strconv.ParseInt(value, 10, 64)
		return e == nil
	}
	return true
}

func (c column) compare(a, b string) int {
	if strings.HasPrefix(c.kind, "decimal") {
		x, _ := strconv.ParseFloat(a, 64)
		y, _ := strconv.ParseFloat(b, 64)
		return cmp.Compare(x, y)
	}
	if strings.Contains(c.kind, "int") {
		x, _ := strconv.ParseInt(a, 10, 64)
		y, _ := strconv.ParseInt(b, 10, 64)
		return cmp.Compare(x, y)
	}
	return strings.Compare(a, b)
}

func limit(r m.Result, clause *ast.Limit) (m.Result, error) {
	if clause == nil {
		return r, nil
	}
	integer := func(expr ast.ExprNode) (int, error) {
		if expr == nil {
			return 0, nil
		}
		val, ok := expr.(ast.ValueExpr)
		if !ok {
			return 0, errSQL
		}
		value, err := strconv.Atoi(fmt.Sprint(val.GetValue()))
		if err != nil || value < 0 {
			return 0, errSQL
		}
		return value, nil
	}
	skip, err := integer(clause.Offset)
	if err != nil {
		return m.Result{}, err
	}
	take, err := integer(clause.Count)
	if err != nil {
		return m.Result{}, err
	}
	r.Rows = r.Rows[min(skip, len(r.Rows)):]
	r.Rows = r.Rows[:min(take, len(r.Rows))]
	return r, nil
}
