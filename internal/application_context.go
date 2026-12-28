package desktop

import (
	"strings"

	"archery-desktop/internal/readonly"
)

// ApplicationOptions 仅提供填写建议。选择后仍须逐级核实实例、库和表。
type ApplicationOptions struct {
	Groups     []string `json:"groups"`
	Matching   []string `json:"matching"`
	Incomplete bool     `json:"incomplete"`
	Database   string   `json:"database"`
	Table      string   `json:"table"`
}

// ApplicationContext 仅在用户主动申请时调用。手动申请在本地解析编辑器中的
// 当前语句。由拒绝提示进入时，沿用已执行语句的目标，不重新执行查询。
func (a *App) ApplicationContext(instance, database, table, sql string) (ApplicationOptions, error) {
	return call(a, func(c *connection) (ApplicationOptions, error) {
		if strings.TrimSpace(sql) != "" {
			// 编辑过 SQL 后，侧栏最后选中的表可能已经过时。
			table = ""
			if target, err := readonly.Inspect(sql); err == nil {
				table = target.Table
				if target.Database != "" {
					database = target.Database
				}
			}
		}
		groups, err := c.api.GroupsForInstance(c.ctx, instance)
		if err != nil {
			return ApplicationOptions{}, err
		}
		return ApplicationOptions{
			Groups: groups.Groups, Matching: groups.Matching, Incomplete: groups.Incomplete,
			Database: database, Table: table,
		}, nil
	})
}
