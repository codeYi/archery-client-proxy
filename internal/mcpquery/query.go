// Package mcpquery 在桌面端核对 MCP 查询范围，所有数据仍由当前 Archery 会话读取。
package mcpquery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"archery-desktop/internal/model"
	"archery-desktop/internal/readonly"
)

type Source interface {
	Resources(context.Context, string, string, string) ([]string, error)
	Describe(context.Context, string, string, string) (string, error)
	Query(context.Context, model.Query) (model.Result, error)
}

// Scope 由桌面端依据当前配对、策略和授权得出。空表列表不表示整库。
type Scope struct {
	Instance, Database string
	Tables             []string
	MaxRows            int
	AllowDetails       bool
}

var (
	errScope  = errors.New("目标不在已核实的 MCP 访问范围内")
	errArgs   = errors.New("参数或字段无效，请核对工具说明和表结构")
	errSQL    = errors.New("仅支持带字段筛选条件的单表 SELECT，请明确列名，不使用分页或子查询。分组和关联请使用对应工具")
	errSource = errors.New("Archery 未能返回可用结果，请在桌面端检查权限和查询")
)

type request struct {
	Instance, Database, Table, SQL, Keyword string
	PolicyRef                               string `json:"policy_ref"`
	Limit                                   int
	Where, Having                           []condition
	GroupBy                                 []struct{ Field, Normalize, Alias string } `json:"group_by"`
	Metrics                                 []struct {
		Function, Field, Alias string
		Precision              *int
	}
	OrderBy        []struct{ Field, Direction string } `json:"order_by"`
	MinCount       int                                 `json:"min_count"`
	IncludeDetails bool                                `json:"include_details"`
	Fields         []string
	Joins          []struct {
		Table, Alias string
		JoinType     string `json:"join_type"`
		On           []struct{ Left, Right string }
	}
}

type condition struct {
	Field, Operator string
	Value           any
}

// Call 的入参已通过工具 schema 和 policy_ref 校验，仍须在执行前核对每一个实际对象。
func Call(ctx context.Context, src Source, scope Scope, name string, args json.RawMessage) (any, error) {
	var req request
	decoder := json.NewDecoder(bytes.NewReader(args))
	decoder.UseNumber() // 不把长订单号转成 float64
	decoder.DisallowUnknownFields()
	if !json.Valid(args) || decoder.Decode(&req) != nil {
		return nil, errArgs
	}
	if scope.Instance == "" || scope.Database == "" || req.Instance != scope.Instance || req.Database != scope.Database || len(scope.Tables) == 0 || scope.MaxRows <= 0 {
		return nil, errScope
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limit := scope.MaxRows
	if req.Limit < 0 {
		return nil, errArgs
	}
	if req.Limit > 0 {
		limit = min(req.Limit, limit)
	}
	var sql string
	var err error
	switch name {
	case "list_tables", "search_tables":
		return scope.tables(ctx, src, req.Keyword, name == "search_tables")
	case "describe_table", "get_table_ddl", "get_table_indexes":
		meta, err := scope.describe(ctx, src, req.Table)
		if err != nil {
			return nil, err
		}
		if name == "get_table_indexes" {
			meta.Columns = nil
		}
		return meta, nil
	case "validate_sql", "query_sql", "explain_sql":
		sql, limit, err = scope.selectSQL(ctx, src, req.SQL)
		if err != nil {
			return nil, err
		}
		if name == "validate_sql" {
			return map[string]any{"valid": true, "limit": limit}, nil
		}
		if name == "explain_sql" {
			sql = "EXPLAIN " + sql
			limit = scope.MaxRows
		}
	case "aggregate_query", "find_duplicates", "join_query":
		if req.IncludeDetails && !scope.AllowDetails {
			return nil, errors.New("桌面端尚未允许查重明细")
		}
		sql, err = scope.structured(ctx, src, name, req, limit)
		if err != nil {
			return nil, err
		}
	default:
		return nil, errArgs
	}
	if readonly.Validate(sql) != nil {
		return nil, errSQL
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := src.Query(ctx, model.Query{Instance: scope.Instance, Database: scope.Database, SQL: sql, Limit: limit})
	if err != nil {
		return nil, sourceError(err)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if result.RuleHit && !result.Masked {
		return nil, errors.New("命中脱敏规则但未确认结果已脱敏")
	}
	if len(result.Rows) > limit {
		result.Rows = result.Rows[:limit]
	}
	// 在序列化前拒绝明显过大的单元格，避免把桌面端大结果在桥接层反复复制。
	budget := 2 << 20
	for _, row := range result.Rows {
		for _, cell := range row {
			if cell != nil {
				budget -= len(*cell)
				if budget < 0 {
					return nil, model.ErrResultTooLarge
				}
			}
		}
	}
	return result, nil
}

// 不透传可能含 SQL、站点及业务数据的服务端错误。
func sourceError(err error) error {
	for _, e := range []error{model.ErrExpired, model.ErrDenied, model.ErrResultTooLarge, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, e) {
			return e
		}
	}
	return errSource
}
