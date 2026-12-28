package desktop

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	m "archery-desktop/internal/model"
	"archery-desktop/internal/readonly"
)

// 实例和库名仅作为 Archery 的查询参数传递，不写入 SQL。
const tableCountsSQL = `SELECT DATABASE() AS current_db, COUNT(CASE WHEN TABLE_TYPE='BASE TABLE' THEN 1 END) AS base_tables, COUNT(CASE WHEN TABLE_TYPE IN ('VIEW','SYSTEM VIEW') THEN 1 END) AS views FROM information_schema.TABLES WHERE TABLE_SCHEMA=DATABASE()`

type TableCounts struct {
	Tables int `json:"tables"`
	Views  int `json:"views"`
}

var errInvalidCounts = errors.New("表数核对结果不完整或格式异常，无法确认数量")

// TableCounts 仅供用户主动核对所选库。与编辑器共享并发额度，不创建、替换或导出结果快照。
func (a *App) TableCounts(instance, database string) (TableCounts, error) {
	if strings.TrimSpace(instance) == "" || strings.TrimSpace(database) == "" {
		return TableCounts{}, errors.New("请选择实例和数据库")
	}
	return call(a, func(c *connection) (TableCounts, error) {
		j, err := a.beginQuery(c, "")
		if err != nil {
			return TableCounts{}, err
		}
		defer a.finishQuery(c, j)
		ctx := j.ctx
		if c.demo {
			names, err := c.api.Resources(ctx, instance, database, "")
			if err != nil {
				return TableCounts{}, err
			}
			if names == nil {
				return TableCounts{}, errInvalidCounts
			}
			return TableCounts{Tables: len(names)}, nil
		}
		if err := readonly.Validate(tableCountsSQL); err != nil {
			return TableCounts{}, err
		}
		result, err := c.api.Query(ctx, m.Query{Instance: instance, Database: database, SQL: tableCountsSQL, Limit: 1})
		if err != nil {
			return TableCounts{}, err
		}
		return parseTableCounts(database, result)
	})
}

func parseTableCounts(database string, r m.Result) (TableCounts, error) {
	if r.Masked || r.RuleHit {
		return TableCounts{}, errors.New("核对结果已脱敏，无法确认表和视图数量")
	}
	if !slices.EqualFunc(r.Columns, []string{"current_db", "base_tables", "views"}, strings.EqualFold) || len(r.Rows) != 1 || len(r.Rows[0]) != 3 {
		return TableCounts{}, errInvalidCounts
	}
	row := r.Rows[0]
	if row[0] == nil || row[1] == nil || row[2] == nil {
		return TableCounts{}, errInvalidCounts
	}
	if *row[0] != database {
		return TableCounts{}, errors.New("当前数据库与所选库不一致，无法核对表数")
	}
	// Wails 通过 JSON 将整数交给前端，单项和总数都应能精确表示。
	const bits = min(53, strconv.IntSize-1)
	tables, err := strconv.ParseUint(*row[1], 10, bits)
	if err != nil {
		return TableCounts{}, errInvalidCounts
	}
	views, err := strconv.ParseUint(*row[2], 10, bits)
	if err != nil || tables+views >= 1<<bits {
		return TableCounts{}, errInvalidCounts
	}
	return TableCounts{Tables: int(tables), Views: int(views)}, nil
}
