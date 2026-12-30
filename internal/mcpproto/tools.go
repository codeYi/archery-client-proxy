// Package mcpproto 实现 Archery 只读工具的 stdio 协议，不持有桌面登录态。
package mcpproto

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"unicode/utf8"
)

type schema map[string]any
type fields map[string]schema

func object(props fields, required ...string) schema {
	if required == nil {
		required = []string{}
	}
	return schema{"type": "object", "additionalProperties": false, "properties": props, "required": required}
}

func array(item schema, max int) schema {
	return schema{"type": "array", "items": item, "minItems": 1, "maxItems": max}
}

func str(max int) schema {
	return schema{"type": "string", "minLength": 1, "maxLength": max}
}

func integer(min, max int) schema {
	return schema{"type": "integer", "minimum": min, "maximum": max}
}

func enum(values ...string) schema {
	return schema{"type": "string", "enum": values}
}

func where(field schema) schema {
	scalar := schema{"anyOf": []schema{str(512), {"type": "number"}}}
	return array(object(fields{
		"field":    field,
		"operator": enum("eq", "ne", "gt", "gte", "lt", "lte", "in", "between", "not_blank", "is_null", "not_null"),
		"value": schema{
			"anyOf":       []schema{scalar, array(scalar, 32)},
			"description": "in 和 between 传数组，空值判断不传值，其余比较传数字或字符串。",
		},
	}, "field", "operator"), 12)
}

func order(field schema) schema {
	return array(object(fields{"field": field, "direction": enum("asc", "desc")}, "field"), 5)
}

type tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Input       schema          `json:"inputSchema"`
	Annotations map[string]bool `json:"annotations"`
}

var tools = catalog()

func catalog() []tool {
	var list []tool
	add := func(name, description string, input schema) {
		list = append(list, tool{name, description, input, map[string]bool{"readOnlyHint": true, "idempotentHint": false}})
	}
	add("agent_readme", "先读取规则、授权范围和 policy_ref。任务之间使用不同的随机 session_id。同一任务重读时沿用该标识。仅在用户明确环境时指定 environment，生产还需确认完整实例名。", object(fields{
		"environment":     enum("TEST", "UAT", "DEV", "PROD"),
		"target_instance": str(256),
		"session_id":      {"type": "string", "minLength": 8, "maxLength": 64, "pattern": "^[a-zA-Z0-9_-]{8,64}$"},
		"known_rules_digest": {"type": "string", "minLength": 64, "maxLength": 64, "pattern": "^[0-9a-f]{64}$",
			"description": "已保留完整规则时可回传其 rules_digest，后续仍使用新签发的 policy_ref。"},
	}))
	add("wait_for_pairing", "收到配对码后展示给用户，在本连接等待一次，最长 15 秒。超时请等待用户确认，再调用 agent_readme。", object(fields{}))

	// 同一份输入定义同时用于协议发现与桌面端校验。
	query := func(name, description string, extra fields, required ...string) {
		props := fields{"policy_ref": str(256)}
		for _, key := range required {
			props[key] = str(256)
		}
		for key, value := range extra {
			props[key] = value
		}
		add(name, description, object(props, append([]string{"policy_ref"}, required...)...))
	}
	query("get_connection_status", "查看当前连接的只读状态。", nil)
	query("list_instances", "查看已开放的实例。", nil)
	query("list_databases", "查看实例中已开放的库。", nil, "instance")
	query("list_tables", "列出当前库可访问的表。", nil, "instance", "database")
	query("search_tables", "按表名片段检索可访问的表。", nil, "instance", "database", "keyword")
	query("describe_table", "查看字段、类型和键。", nil, "instance", "database", "table")
	query("get_table_ddl", "读取结构摘要，省略原始建表语句。", nil, "instance", "database", "table")
	query("get_table_indexes", "查看索引及索引列顺序。", nil, "instance", "database", "table")
	sql := fields{"sql": str(8192)}
	query("validate_sql", "校验 SELECT 是否满足只读及范围要求，不运行该语句。", sql, "instance", "database", "sql")
	query("explain_sql", "获取带 WHERE 的 SELECT 的普通执行计划。", sql, "instance", "database", "sql")
	query("query_sql", "运行带 WHERE 和明确字段的只读 SELECT，禁止分页和导出。", sql, "instance", "database", "sql")

	field, qualified, limit := str(64), str(129), integer(1, 1000000)
	group := array(object(fields{
		"field": field, "alias": field,
		"normalize": enum("none", "trim", "upper", "lower", "upper_trim", "date", "year", "month"),
	}, "field"), 5)
	query("aggregate_query", "对筛选后的记录分组计算指标，having 按指标别名比较数值。", fields{
		"group_by": group, "where": where(field), "order_by": order(field), "limit": limit,
		"metrics": array(object(fields{
			"function": enum("count", "count_distinct", "sum", "avg", "min", "max"),
			"field":    field, "alias": field, "precision": integer(0, 8),
		}, "function"), 8),
		"having": array(object(fields{
			"field": field, "operator": enum("eq", "ne", "gt", "gte", "lt", "lte"), "value": {"type": "number"},
		}, "field", "operator", "value"), 8),
	}, "instance", "database", "table", "where", "group_by", "metrics")
	query("find_duplicates", "按业务字段查重。明细需额外授权并明确 fields。", fields{
		"group_by": group, "where": where(field), "order_by": order(field), "limit": limit,
		"min_count": integer(2, 2147483647), "include_details": {"type": "boolean"}, "fields": array(field, 32),
	}, "instance", "database", "table", "where", "group_by")
	query("join_query", "同库等值关联。字段格式为 别名.字段，主表别名 base 且须有筛选条件。on 左边引用已有别名，右边引用本次新增别名。", fields{
		"where": where(qualified), "order_by": order(qualified), "limit": limit, "fields": array(qualified, 32),
		"joins": array(object(fields{
			"table": field, "alias": field, "join_type": enum("inner", "left"),
			"on": array(object(fields{"left": qualified, "right": qualified}, "left", "right"), 3),
		}, "table", "alias", "on"), 5),
	}, "instance", "database", "table", "where", "joins", "fields")
	return list
}

const maxFrame = 256 << 10

// Validate 检查完整 JSON 对象。登录、配对、策略和 SQL 校验由桌面进程负责。
func Validate(name string, args json.RawMessage) error {
	if len(args) > maxFrame || !utf8.Valid(args) || !json.Valid(args) {
		return errors.New("工具参数格式或大小无效")
	}
	for _, t := range tools {
		if name == t.Name {
			return t.Input.check(args, "arguments")
		}
	}
	return errors.New("不支持该工具")
}

func (s schema) check(raw json.RawMessage, path string) error {
	invalid := fmt.Errorf("%s 不符合工具参数要求", path)
	if options, ok := s["anyOf"].([]schema); ok {
		for _, option := range options {
			if option.check(raw, path) == nil {
				return nil
			}
		}
		return invalid
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return invalid
	}
	switch s["type"] {
	case "object":
		// 逐键读取，避免重复键在策略检查和执行时被不同方式解释。
		d := json.NewDecoder(bytes.NewReader(raw))
		if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
			return invalid
		}
		seen := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			name, ok := key.(string)
			child := s["properties"].(fields)[name]
			if err != nil || !ok || seen[name] || child == nil {
				return invalid
			}
			seen[name] = true
			var value json.RawMessage
			if d.Decode(&value) != nil {
				return invalid
			}
			if err := child.check(value, path+"."+name); err != nil {
				return err
			}
		}
		for _, name := range s["required"].([]string) {
			if !seen[name] {
				return fmt.Errorf("%s 缺少 %s", path, name)
			}
		}
	case "array":
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil || len(items) < s["minItems"].(int) || len(items) > s["maxItems"].(int) {
			return invalid
		}
		for i, item := range items {
			if err := s["items"].(schema).check(item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case "string":
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return invalid
		}
		if choices, ok := s["enum"].([]string); ok {
			if !slices.Contains(choices, value) {
				return invalid
			}
			return nil
		}
		if n := utf8.RuneCountInString(value); n < s["minLength"].(int) || n > s["maxLength"].(int) {
			return invalid
		}
		if pattern, ok := s["pattern"].(string); ok {
			if matches, _ := regexp.MatchString(pattern, value); !matches {
				return invalid
			}
		}
	case "integer":
		var n int
		if json.Unmarshal(raw, &n) != nil || n < s["minimum"].(int) || n > s["maximum"].(int) {
			return invalid
		}
	case "number":
		var n float64
		if json.Unmarshal(raw, &n) != nil {
			return invalid
		}
	case "boolean":
		var b bool
		if json.Unmarshal(raw, &b) != nil {
			return invalid
		}
	default:
		return invalid
	}
	return nil
}
