package mcpquery

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/parser/types"
)

type tableInfo struct {
	Table   string   `json:"table"`
	Columns []column `json:"columns,omitempty"`
	Indexes []index  `json:"indexes"`
	fields  map[string]*types.FieldType
}

type column struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
}

type index struct {
	Name    string   `json:"name"`
	Unique  bool     `json:"unique"`
	Columns []string `json:"columns"`
}

var errMetadata = errors.New("无法核实基础表结构，视图和未识别的定义不可查询")

func (s Scope) permits(table string) bool {
	return table != "" && !strings.ContainsAny(table, "\x00\r\n`") && slices.Contains(s.Tables, table)
}

func (s Scope) tables(ctx context.Context, src Source, query string, search bool) (any, error) {
	if search && strings.TrimSpace(query) == "" {
		return nil, errArgs
	}
	names, err := src.Resources(ctx, s.Instance, s.Database, "")
	if err != nil {
		return nil, sourceError(err)
	}
	allowed := make(map[string]bool, len(s.Tables))
	for _, table := range s.Tables {
		allowed[table] = true
	}
	tables := []string{}
	keyword := strings.ToLower(query)
	for _, table := range names {
		if allowed[table] && strings.Contains(strings.ToLower(table), keyword) {
			if len(tables) == 100 {
				return map[string]any{"tables": tables, "truncated": true}, nil
			}
			tables = append(tables, table)
		}
	}
	return map[string]any{"tables": tables, "truncated": false}, nil
}

func (s Scope) describe(ctx context.Context, src Source, table string) (tableInfo, error) {
	if !s.permits(table) {
		return tableInfo{}, errScope
	}
	ddl, err := src.Describe(ctx, s.Instance, s.Database, table)
	if err != nil {
		return tableInfo{}, sourceError(err)
	}
	return parseDDL(s.Database, table, ddl)
}

// 白名单输出基础表字段和索引，丢弃视图、注释、默认值、枚举值和外键引用。
func parseDDL(database, table, ddl string) (info tableInfo, err error) {
	defer func() {
		if recover() != nil {
			info, err = tableInfo{}, errMetadata
		}
	}()
	if len(ddl) > 1<<20 {
		return tableInfo{}, errMetadata
	}
	stmt, err := parser.New().ParseOneStmt(ddl, "utf8mb4", "")
	create, ok := stmt.(*ast.CreateTableStmt)
	if err != nil || !ok || create.Table == nil || create.Table.Name.O != table ||
		(create.Table.Schema.O != "" && create.Table.Schema.O != database) || len(create.Cols) == 0 ||
		create.Select != nil || create.ReferTable != nil {
		return tableInfo{}, errMetadata
	}
	info = tableInfo{Table: table, fields: map[string]*types.FieldType{}, Indexes: []index{}}
	for _, col := range create.Cols {
		name := col.Name.Name.O
		typ := col.Tp
		info.fields[name] = typ
		field := column{Name: name, Nullable: true}
		if typ.GetType() == mysql.TypeEnum || typ.GetType() == mysql.TypeSet {
			field.Type = types.TypeToStr(typ.GetType(), typ.GetCharset())
		} else {
			field.Type = typ.InfoSchemaStr()
		}
		for _, opt := range col.Options {
			switch opt.Tp {
			case ast.ColumnOptionPrimaryKey:
				info.Indexes = append(info.Indexes, index{"PRIMARY", true, []string{name}})
				field.Nullable = false
			case ast.ColumnOptionUniqKey:
				info.Indexes = append(info.Indexes, index{name, true, []string{name}})
			case ast.ColumnOptionNotNull:
				field.Nullable = false
			}
		}
		info.Columns = append(info.Columns, field)
	}
	for _, key := range create.Constraints {
		item := index{Name: key.Name}
		switch key.Tp {
		case ast.ConstraintPrimaryKey:
			item.Name = "PRIMARY"
			item.Unique = true
		case ast.ConstraintUniq, ast.ConstraintUniqKey, ast.ConstraintUniqIndex:
			item.Unique = true
		case ast.ConstraintKey, ast.ConstraintIndex, ast.ConstraintFulltext:
		default:
			continue
		}
		for _, part := range key.Keys {
			if part.Column == nil {
				item.Columns = append(item.Columns, "(expression)")
				continue
			}
			item.Columns = append(item.Columns, part.Column.Name.O)
		}
		if key.Tp == ast.ConstraintPrimaryKey {
			for i, c := range info.Columns {
				if slices.Contains(item.Columns, c.Name) {
					info.Columns[i].Nullable = false
				}
			}
		}
		info.Indexes = append(info.Indexes, item)
	}
	return info, nil
}
