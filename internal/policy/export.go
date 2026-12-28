// Package policy 定义导出的附加条件。登录会话与快照归属由应用服务核验。
package policy

import (
	"errors"
	"fmt"

	"github.com/pingcap/tidb/pkg/parser/ast"
)

var (
	errSelect = errors.New("只能导出包含有效 WHERE 条件的单条只读 SELECT 查询")
	errWhere  = errors.New("请在外层 WHERE 中添加有效的字段筛选条件，重新查询后再导出")
)

// CheckExport 只检查已通过 readonly.Parse 的语法树，不能使用编辑器里的新文本。
// 不执行 SQL，不根据结果条数、网格搜索或选中的行判断是否允许导出。
// 每个结果分支必须有外层字段筛选，单独的表关联、子查询内部筛选均不计入。
// 这是语法约束，只识别常见谓词和同一边界的互补比较，无法判断任意表达式
// 是否恒真，也无法确保条件在实际数据中能减少行数，不能替代权限和行数上限。
func CheckExport(stmt ast.StmtNode) (err error) {
	defer func() {
		if recover() != nil {
			err = errSelect
		}
	}()
	return checkBranch(stmt)
}

// 仅沿结果集分支检查。CTE、派生表、标量子查询中的条件不能替代外层 WHERE。
func checkBranch(n ast.Node) error {
	switch q := n.(type) {
	case *ast.SelectStmt:
		if q.Kind != ast.SelectStmtKindSelect || q.From == nil || q.Where == nil || !filtered(q.Where, false, nil) {
			return errWhere
		}
		return nil
	case *ast.SetOprStmt:
		return checkBranch(q.SelectList)
	case *ast.SetOprSelectList:
		if q == nil || len(q.Selects) == 0 {
			return errSelect
		}
		for i, s := range q.Selects {
			if e := checkBranch(s); e != nil {
				return fmt.Errorf("集合查询第 %d 个分支缺少有效 WHERE，请逐个分支检查", i+1)
			}
		}
		return nil
	default:
		return errSelect
	}
}
