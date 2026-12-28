package policy

import (
	"strings"

	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/format"
	"github.com/pingcap/tidb/pkg/parser/opcode"
)

// 对同一字段、同一比较值，记录 OR 已覆盖的关系。三类都命中时，
// 条件对所有非 NULL 值都成立，例如 id < 5 OR id >= 5。
type relation uint8

const (
	less relation = 1 << iota
	equal
	greater
	all = less | equal | greater
)

var comparisons = map[opcode.Op]relation{
	opcode.LT: less, opcode.LE: less | equal, opcode.GT: greater, opcode.GE: greater | equal,
	opcode.EQ: equal, opcode.NullEQ: equal, opcode.NE: less | greater,
}

type pair struct{ field, value string }
type alternatives map[pair]relation

func unparen(e ast.ExprNode) ast.ExprNode {
	for {
		p, ok := e.(*ast.ParenthesesExpr)
		if !ok {
			return e
		}
		e = p.Expr
	}
}

// filtered 只认可能够辨认的筛选条件。AND 至少应有一项有效限制，
// OR 的每条路径都必须有限制。NOT 按德摩根律处理，防止反转后误放行。
func filtered(e ast.ExprNode, neg bool, seen alternatives) bool {
	switch p := unparen(e).(type) {
	case *ast.UnaryOperationExpr:
		return (p.Op == opcode.Not || p.Op == opcode.Not2) && filtered(p.V, !neg, seen)
	case *ast.BinaryOperationExpr:
		if p.Op == opcode.LogicAnd || p.Op == opcode.LogicOr {
			if (p.Op == opcode.LogicAnd) != neg {
				return filtered(p.L, neg, nil) || filtered(p.R, neg, nil)
			}
			if seen == nil {
				seen = make(alternatives)
			}
			return filtered(p.L, neg, seen) && filtered(p.R, neg, seen)
		}
		op, ok := comparisons[p.Op]
		if !ok {
			return false
		}
		left, right := unparen(p.L), unparen(p.R)
		if !field(left) {
			left, right = right, left
			op = (op & equal) | (op&less)<<2 | (op&greater)>>2
		}
		if !field(left) || !bound(right) {
			return false
		}
		return seen.add(left, right, op, neg)
	case *ast.ColumnNameExpr:
		return seen.add(p, nil, equal, neg)
	case *ast.IsNullExpr:
		return field(p.Expr) && seen.add(&ast.IsNullExpr{Expr: p.Expr}, nil, equal, neg != p.Not)
	case *ast.IsTruthExpr:
		inverted := p.Not != (p.True == 0)
		return field(p.Expr) && seen.add(p.Expr, nil, equal, neg != inverted)
	case *ast.BetweenExpr:
		positive := *p
		positive.Not = false
		return field(p.Expr) && bound(p.Left) && bound(p.Right) &&
			seen.add(&positive, nil, equal, neg != p.Not)
	case *ast.PatternInExpr:
		if !field(p.Expr) {
			return false
		}
		if p.Sel == nil {
			if len(p.List) == 0 {
				return false
			}
			for _, item := range p.List {
				if !bound(item) {
					return false
				}
			}
			if len(p.List) == 1 {
				return seen.add(p.Expr, p.List[0], equal, neg != p.Not)
			}
		}
		positive := *p
		positive.Not = false
		return seen.add(&positive, nil, equal, neg != p.Not)
	case *ast.PatternLikeOrIlikeExpr:
		v, ok := unparen(p.Pattern).(ast.ValueExpr)
		if !ok || !field(p.Expr) {
			return false
		}
		s, ok := v.GetValue().(string)
		positive := *p
		positive.Not = false
		return ok && (s == "" || strings.Trim(s, "%") != "") &&
			seen.add(&positive, nil, equal, neg != p.Not)
	default:
		return false
	}
}

func (a alternatives) add(col, val ast.ExprNode, op relation, neg bool) bool {
	if a == nil {
		return true
	}
	k := pair{field: canonical(col), value: canonical(val)}
	if k.field == "" || k.value == "" {
		return false
	}
	if neg {
		op = all ^ op
	}
	a[k] |= op
	return a[k] != all
}

func canonical(e ast.ExprNode) string {
	if e == nil {
		return "#bool"
	}
	var s strings.Builder
	ctx := format.NewRestoreCtx(format.DefaultRestoreFlags|format.RestoreNameLowercase, &s)
	if unparen(e).Restore(ctx) != nil {
		return ""
	}
	return s.String()
}

// 仅接受当前层的字段和常见字段转换。任意函数中出现字段并不能说明它参与限制。
func field(e ast.ExprNode) bool {
	switch f := unparen(e).(type) {
	case *ast.ColumnNameExpr:
		return true
	case *ast.FuncCastExpr:
		return field(f.Expr)
	case *ast.FuncCallExpr:
		switch f.FnName.L {
		case "date", "time", "year", "month", "day", "hour", "minute", "second", "lower", "upper", "trim", "length", "char_length", "abs":
			return len(f.Args) == 1 && field(f.Args[0])
		case "date_format", "json_extract":
			return len(f.Args) == 2 && field(f.Args[0]) && bound(f.Args[1])
		}
	}
	return false
}

// bound 比较边界不能重新引用查询层的字段。保守拒绝把同一字段或仅字段间关联当作导出筛选。
func bound(e ast.ExprNode) bool {
	switch b := unparen(e).(type) {
	case ast.ParamMarkerExpr:
		return false
	case ast.ValueExpr:
		return b.GetValue() != nil
	case *ast.TimeUnitExpr:
		return true
	case *ast.UnaryOperationExpr:
		return (b.Op == opcode.Minus || b.Op == opcode.Plus) && bound(b.V)
	case *ast.FuncCastExpr:
		return bound(b.Expr)
	case *ast.FuncCallExpr:
		for _, a := range b.Args {
			if !bound(a) {
				return false
			}
		}
		return true
	case *ast.BinaryOperationExpr:
		switch b.Op {
		case opcode.Plus, opcode.Minus, opcode.Mul, opcode.Div, opcode.Mod:
			return bound(b.L) && bound(b.R)
		}
	}
	return false
}

type whereInspector struct {
	cols       map[string]struct{}
	hasSubquery bool
}

func (w *whereInspector) Enter(n ast.Node) (ast.Node, bool) {
	switch x := n.(type) {
	case *ast.ColumnNameExpr:
		if x.Name != nil && x.Name.Name.L != "" {
			key := x.Name.Name.L
			if x.Name.Table.L != "" {
				key = x.Name.Table.L + "." + key
			}
			w.cols[key] = struct{}{}
		}
	case *ast.SubqueryExpr, *ast.ExistsSubqueryExpr:
		w.hasSubquery = true
	}
	return n, false
}

func (w *whereInspector) Leave(n ast.Node) (ast.Node, bool) { return n, true }

// ClassifyWhere 区分缺失条件、有效筛选、跨列/子查询复杂条件与恒真条件（如 1=1、id=id、全覆盖 OR）。
func ClassifyWhere(where ast.ExprNode) string {
	if where == nil {
		return "missing"
	}
	if filtered(where, false, nil) {
		return "effective"
	}
	ins := &whereInspector{cols: map[string]struct{}{}}
	where.Accept(ins)
	if ins.hasSubquery || len(ins.cols) >= 2 {
		return "complex"
	}
	return "tautology"
}
