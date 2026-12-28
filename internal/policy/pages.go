package policy

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"

	"archery-desktop/internal/readonly"
	"github.com/pingcap/tidb/pkg/parser/ast"
)

var (
	errPageOrder = errors.New("后台导出需要外层 ORDER BY，请按唯一键或包含唯一键的字段组合排序")
	errPageLimit = errors.New("无法安全分页，请检查外层 LIMIT、OFFSET 和导出行数")
)

// PagePlan 保留外层 LIMIT 之前的 SQL 原文。Limit 为 -1 表示没有指定行数，0 只导出表头。
type PagePlan struct {
	Offset int
	Limit  int
	prefix string
}

// PlanPages 固定一次任务的查询范围。语法树只能检查有无排序，无法证明排序列唯一。
func PlanPages(sql string) (PagePlan, error) {
	stmt, _, err := readonly.Parse(sql)
	if err != nil {
		return PagePlan{}, err
	}
	if err = CheckExport(stmt); err != nil {
		return PagePlan{}, err
	}
	order, limit := outerClauses(stmt)
	if !orderedByField(order) {
		return PagePlan{}, errPageOrder
	}
	var check pageCheck
	stmt.Accept(&check)
	if check.err != nil {
		return PagePlan{}, check.err
	}

	plan := PagePlan{Limit: -1}
	if limit != nil {
		var ok bool
		if plan.Limit, ok = pageInt(limit.Count); !ok {
			return PagePlan{}, errPageLimit
		}
		if limit.Offset != nil {
			if plan.Offset, ok = pageInt(limit.Offset); !ok || plan.Offset > math.MaxInt-plan.Limit {
				return PagePlan{}, errPageLimit
			}
		}
	}
	plan.prefix = pagePrefix(sql, limit != nil)
	if plan.prefix == "" {
		return PagePlan{}, errPageLimit
	}
	return plan, nil
}

func outerClauses(stmt ast.StmtNode) (*ast.OrderByClause, *ast.Limit) {
	switch q := stmt.(type) {
	case *ast.SelectStmt:
		if !q.IsInBraces {
			return q.OrderBy, q.Limit
		}
	case *ast.SetOprStmt:
		if !q.IsInBraces {
			return q.OrderBy, q.Limit
		}
	}
	return nil, nil
}

func orderedByField(order *ast.OrderByClause) bool {
	if order == nil {
		return false
	}
	for _, item := range order.Items {
		if pos, ok := item.Expr.(*ast.PositionExpr); ok && pos.N <= 0 {
			continue
		}
		if item.Expr.GetFlag()&ast.FlagHasReference != 0 {
			return true
		}
	}
	return false
}

type pageCheck struct{ err error }

func (v *pageCheck) Enter(n ast.Node) (ast.Node, bool) {
	switch x := n.(type) {
	case *ast.FuncCallExpr:
		if x.FnName.L == "rand" {
			v.err = errors.New("后台导出不支持 RAND()，请使用固定筛选条件并按唯一键排序")
		}
	case *ast.TableSample:
		v.err = errors.New("后台导出不支持随机抽样，请使用固定筛选条件")
	case ast.ParamMarkerExpr:
		v.err = errors.New("后台导出不支持未绑定的参数，请填写具体值")
	}
	return n, v.err != nil
}

func (v *pageCheck) Leave(n ast.Node) (ast.Node, bool) { return n, v.err == nil }

func pageInt(expr ast.ExprNode) (int, bool) {
	v, ok := expr.(ast.ValueExpr)
	if !ok {
		return 0, false
	}
	number, ok := v.GetValue().(uint64)
	return int(number), ok && number <= math.MaxInt
}

// SQL 的 done 只计入已写入的实际行数。再次解析生成的 SQL，确认 LIMIT 位于外层并且数值一致。
func (p PagePlan) SQL(done, take int) (string, error) {
	if p.prefix == "" || done < 0 || take < 0 || take == 0 && p.Limit != 0 ||
		p.Offset < 0 || done > math.MaxInt-p.Offset || take > math.MaxInt-p.Offset-done ||
		p.Limit >= 0 && (done > p.Limit || take > p.Limit-done) {
		return "", errPageLimit
	}
	offset := p.Offset + done
	sql := fmt.Sprintf("%s\nLIMIT %d, %d", p.prefix, offset, take)
	stmt, _, err := readonly.Parse(sql)
	if err != nil {
		return "", err
	}
	order, limit := outerClauses(stmt)
	if limit == nil || !orderedByField(order) || CheckExport(stmt) != nil {
		return "", errPageLimit
	}
	start, okStart := pageInt(limit.Offset)
	count, okCount := pageInt(limit.Count)
	if !okStart || !okCount || start != offset || count != take {
		return "", errPageLimit
	}
	return sql, nil
}

// TiDB 的 Limit 节点不记录关键字位置。仅在解析通过后定位外层 LIMIT 或结束符，
// 跳过引号、注释和子查询，避免重建整个 AST 改变字符串转义、表达式表头或别名。
func pagePrefix(sql string, hasLimit bool) string {
	end, depth, limit := len(sql), 0, -1
	for i := 0; i < end; {
		c := sql[i]
		switch {
		case c == '\'' || c == '"' || c == '`':
			i++
			for i < end {
				if sql[i] == '\\' && c != '`' {
					i += 2
				} else if sql[i] == c {
					i++
					if i == end || sql[i] != c {
						break
					}
					i++
				} else {
					i++
				}
			}
		case c == '#' || strings.HasPrefix(sql[i:], "--") && (i+2 == end || unicode.IsSpace(rune(sql[i+2]))):
			n := strings.IndexByte(sql[i:], '\n')
			if n < 0 {
				end = i
				continue
			}
			i += n + 1
		case strings.HasPrefix(sql[i:], "/*"):
			n := strings.Index(sql[i+2:], "*/")
			if n < 0 || strings.HasPrefix(sql[i:], "/*T!") {
				return ""
			}
			i += n + 4
		case c == '(':
			depth++
			i++
		case c == ')':
			depth--
			i++
		case c == ';':
			end = i
		case hasLimit && depth == 0 && wordByte(c):
			start := i
			for i < end && wordByte(sql[i]) {
				i++
			}
			// 两种写法在语法树中都对应同一个 ast.Limit。
			if strings.EqualFold(sql[start:i], "limit") || strings.EqualFold(sql[start:i], "fetch") {
				limit = start
			}
		default:
			i++
		}
	}
	if hasLimit {
		if limit < 0 {
			return ""
		}
		end = limit
	}
	return strings.TrimSpace(sql[:end])
}

func wordByte(c byte) bool {
	return 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '_' || c == '$' || c >= 128
}
