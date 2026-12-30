package mcpquery

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pingcap/tidb/pkg/parser/types"
)

// 用户输入的字段只能查表获得对应的、已引用的 SQL 标识符，不接受表达式。
type names map[string]string

func quote(name string) string { return "`" + strings.ReplaceAll(name, "`", "``") + "`" }

var aliasPattern = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_]{0,63}$`)

func (s Scope) structured(ctx context.Context, src Source, tool string, r request, limit int) (string, error) {
	if len(r.Where) == 0 || len(r.Where) > 12 {
		return "", errArgs
	}
	info, err := s.describe(ctx, src, r.Table)
	if err != nil {
		return "", err
	}
	cols := names{}
	from := quote(r.Table)
	if tool == "join_query" {
		from, cols, err = s.join(ctx, src, info, r)
		if err != nil {
			return "", err
		}
	} else {
		for name := range info.fields {
			cols[name] = quote(name)
		}
	}
	var filters []string
	for _, cond := range r.Where {
		clause := cond.sql(cols)
		if clause == "" {
			return "", errArgs
		}
		filters = append(filters, clause)
	}
	source := " FROM " + from + " WHERE " + strings.Join(filters, " AND ")
	var sql string
	sortFields := cols
	if tool == "join_query" {
		items := projection(cols, r.Fields)
		if items == "" {
			return "", errArgs
		}
		sql = "SELECT " + items + source
	} else {
		sql, sortFields, err = r.group(tool, source, cols)
		if err != nil {
			return "", err
		}
	}
	var order []string
	for _, o := range r.OrderBy {
		if sortFields[o.Field] == "" || (o.Direction != "" && o.Direction != "asc" && o.Direction != "desc") {
			return "", errArgs
		}
		order = append(order, sortFields[o.Field]+" "+strings.ToUpper(cmp.Or(o.Direction, "asc")))
	}
	if len(order) > 0 {
		sql += " ORDER BY " + strings.Join(order, ", ")
	}
	return sql + " LIMIT " + strconv.Itoa(limit), nil
}

func projection(cols names, fields []string) string {
	var selected []string
	for _, field := range fields {
		if cols[field] == "" {
			return ""
		}
		selected = append(selected, cols[field])
	}
	return strings.Join(selected, ", ")
}

// Archery 接口不提供参数绑定。数字保留 JSON 词法，文本只用双单引号转义，
// 拒绝反斜线，防止 MySQL 会话的转义模式影响解释。
func literal(value any) string {
	switch x := value.(type) {
	case json.Number:
		return x.String()
	case string:
		if x != "" && !strings.ContainsAny(x, "\x00\r\n\\") {
			return "'" + strings.ReplaceAll(x, "'", "''") + "'"
		}
	}
	return ""
}

var comparisons = map[string]string{"eq": "=", "ne": "<>", "lt": "<", "lte": "<=", "gt": ">", "gte": ">="}

func (c condition) sql(cols names) string {
	field := cols[c.Field]
	if field == "" {
		return ""
	}
	if op := comparisons[c.Operator]; op != "" {
		if value := literal(c.Value); value != "" {
			return field + " " + op + " " + value
		}
	}
	if c.Value == nil {
		switch c.Operator {
		case "not_blank":
			return "TRIM(" + field + ") <> ''"
		case "is_null":
			return field + " IS NULL"
		case "not_null":
			return field + " IS NOT NULL"
		}
	}
	if items, ok := c.Value.([]any); ok && len(items) > 0 && len(items) <= 32 {
		var values []string
		for _, item := range items {
			v := literal(item)
			if v == "" {
				return ""
			}
			values = append(values, v)
		}
		if c.Operator == "in" {
			return field + " IN (" + strings.Join(values, ", ") + ")"
		}
		if c.Operator == "between" && len(items) == 2 {
			return field + " BETWEEN " + values[0] + " AND " + values[1]
		}
	}
	return ""
}

var normalizers = map[string]string{
	"": "%s", "none": "%s", "trim": "TRIM(%s)", "upper": "UPPER(%s)", "lower": "LOWER(%s)", "upper_trim": "UPPER(TRIM(%s))",
	"date": "DATE(%s)", "year": "YEAR(%s)", "month": "MONTH(%s)",
}
var measures = map[string]string{
	"count": "COUNT(%s)", "count_distinct": "COUNT(DISTINCT %s)", "sum": "SUM(%s)", "avg": "AVG(%s)", "min": "MIN(%s)", "max": "MAX(%s)",
}

func (r request) group(tool, source string, cols names) (string, names, error) {
	outputs, metrics := names{}, names{}
	var groups, selects []string
	if len(r.GroupBy) == 0 {
		return "", nil, errArgs
	}
	for _, g := range r.GroupBy {
		alias := cmp.Or(g.Alias, g.Field)
		if cols[g.Field] == "" || normalizers[g.Normalize] == "" || outputs[alias] != "" || !aliasPattern.MatchString(alias) {
			return "", nil, errArgs
		}
		expr := fmt.Sprintf(normalizers[g.Normalize], cols[g.Field])
		groups = append(groups, expr)
		outputs[alias] = quote(alias)
		selects = append(selects, expr+" AS "+quote(alias))
		if tool == "find_duplicates" {
			source += " AND " + cols[g.Field] + " IS NOT NULL"
		}
	}
	partition := strings.Join(groups, ", ")
	if tool == "find_duplicates" {
		threshold := strconv.Itoa(max(2, r.MinCount))
		if outputs["duplicate_count"] != "" {
			return "", nil, errArgs
		}
		outputs["duplicate_count"] = quote("duplicate_count")
		if r.IncludeDetails {
			// 使用窗口函数，一次受限查询完成查重，不再逐组补查。
			detail := projection(cols, r.Fields)
			if detail == "" || slices.Contains(r.Fields, "duplicate_count") {
				return "", nil, errArgs
			}
			sortFields := names{"duplicate_count": quote("duplicate_count")}
			for _, name := range r.Fields {
				sortFields[name] = cols[name]
			}
			inner := "SELECT " + detail + ", COUNT(*) OVER (PARTITION BY " + partition + ") AS duplicate_count" + source
			return "SELECT " + detail + ", duplicate_count FROM (" + inner + ") AS matches_ WHERE duplicate_count >= " + threshold, sortFields, nil
		}
		return "SELECT " + strings.Join(selects, ", ") + ", COUNT(*) AS duplicate_count" + source + " GROUP BY " + partition + " HAVING COUNT(*) >= " + threshold, outputs, nil
	}
	if len(r.Metrics) == 0 {
		return "", nil, errArgs
	}
	for _, m := range r.Metrics {
		alias := cmp.Or(m.Alias, m.Function)
		field := cols[m.Field]
		if m.Field == "" && m.Function == "count" {
			field = "*"
		}
		if field == "" || measures[m.Function] == "" || outputs[alias] != "" || !aliasPattern.MatchString(alias) {
			return "", nil, errArgs
		}
		expr := fmt.Sprintf(measures[m.Function], field)
		if m.Precision != nil {
			if *m.Precision < 0 || *m.Precision > 8 {
				return "", nil, errArgs
			}
			expr = fmt.Sprintf("ROUND(%s, %d)", expr, *m.Precision)
		}
		selects = append(selects, expr+" AS "+quote(alias))
		outputs[alias] = quote(alias)
		metrics[alias] = expr
	}
	sql := "SELECT " + strings.Join(selects, ", ") + source + " GROUP BY " + partition
	var having []string
	for _, h := range r.Having {
		if _, ok := h.Value.(json.Number); !ok || comparisons[h.Operator] == "" || metrics[h.Field] == "" {
			return "", nil, errArgs
		}
		having = append(having, h.sql(metrics))
	}
	if len(having) > 0 {
		sql += " HAVING " + strings.Join(having, " AND ")
	}
	return sql, outputs, nil
}

func family(typ *types.FieldType) string {
	if typ == nil {
		return ""
	}
	switch typ.EvalType() {
	case types.ETInt, types.ETReal, types.ETDecimal:
		return "number"
	case types.ETDatetime, types.ETTimestamp, types.ETDuration:
		return "time"
	case types.ETString:
		if typ.GetCharset() != "binary" {
			return "text"
		}
	}
	return ""
}

// 每个等值条件左边来自已经核实的表，右边只能来自本次新增的表。
func (s Scope) join(ctx context.Context, src Source, base tableInfo, r request) (string, names, error) {
	if len(r.Joins) == 0 || len(r.Joins) > 5 || !slices.ContainsFunc(r.Where, func(c condition) bool { return strings.HasPrefix(c.Field, "base.") }) {
		return "", nil, errArgs
	}
	aliases := map[string]bool{}
	values := names{}
	kinds := names{}
	add := func(alias string, info tableInfo) {
		aliases[strings.ToLower(alias)] = true
		for name, typ := range info.fields {
			values[alias+"."+name] = quote(alias) + "." + quote(name)
			kinds[alias+"."+name] = family(typ)
		}
	}
	add("base", base)
	from := quote(base.Table) + " AS " + quote("base")
	for _, j := range r.Joins {
		if !aliasPattern.MatchString(j.Alias) || aliases[strings.ToLower(j.Alias)] || len(j.On) == 0 || len(j.On) > 3 ||
			(j.JoinType != "" && j.JoinType != "inner" && j.JoinType != "left") {
			return "", nil, errArgs
		}
		info, err := s.describe(ctx, src, j.Table)
		if err != nil {
			return "", nil, err
		}
		var on []string
		for _, pair := range j.On {
			right, ok := strings.CutPrefix(pair.Right, j.Alias+".")
			if !ok || kinds[pair.Left] == "" || kinds[pair.Left] != family(info.fields[right]) {
				return "", nil, errArgs
			}
			on = append(on, values[pair.Left]+" = "+quote(j.Alias)+"."+quote(right))
		}
		add(j.Alias, info)
		from += " " + strings.ToUpper(cmp.Or(j.JoinType, "inner")) + " JOIN " + quote(j.Table) + " AS " + quote(j.Alias) + " ON " + strings.Join(on, " AND ")
	}
	return from, values, nil
}
