package export

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/xuri/excelize/v2"
)

// MaxParts 防止误将大结果集按每行一个文件拆分。
const MaxParts = 1000

// Plan 中的索引从 0 开始，写入顺序与索引顺序相同。RowIDs 为 nil 表示
// 按原序写入全部数据，非 nil 空切片表示无匹配行，绝不能退回全量。
// PartSize 是单个文件的数据行数，不计表头。0 表示不拆分。
type Plan struct {
	RowIDs    []int               `json:"rowIDs"`
	ColumnIDs []int               `json:"columnIDs"`
	PartSize  int                 `json:"partSize"`
	NoHeader  bool                `json:"noHeader"`
	Watermark string              `json:"-"` // 由桌面端在任务入队时固定，不从导出请求接受。
	CSVReport *CSVWatermarkReport `json:"-"`
}

func (p Plan) Count(rowCount int) int {
	if p.RowIDs == nil {
		return rowCount
	}
	return len(p.RowIDs)
}

func (p Plan) Parts(rowCount int) int {
	n := p.Count(rowCount)
	if p.PartSize <= 0 || n <= 0 {
		return 1
	}
	return 1 + (n-1)/p.PartSize
}

// ValidatePlan 在弹出保存对话框前检查索引、分片和工作表容量。
// WritePlan 发布前还会独立校验，避免仅依赖前端控件的约束。
func ValidatePlan(format string, columnCount, rowCount int, p Plan) error {
	return p.validate(format, columnCount, rowCount, false)
}

func (p Plan) validate(format string, columnCount, rowCount int, allowHeaderOnly bool) error {
	if format != "csv" && format != "xlsx" {
		return errors.New("导出格式仅支持 CSV 和 XLSX")
	}
	if columnCount < 1 || len(p.ColumnIDs) == 0 {
		return errors.New("请至少选择一列")
	}
	if rowCount < 0 || (p.Count(rowCount) == 0 && !allowHeaderOnly) {
		return errors.New("没有可导出的记录，请调整筛选或勾选范围")
	}
	if p.PartSize < 0 {
		return errors.New("每个文件的行数不能为负数")
	}
	if p.Parts(rowCount) > MaxParts {
		return fmt.Errorf("最多拆分为 %d 个文件，请增大单个文件的行数", MaxParts)
	}
	if format == "xlsx" {
		maxRows := excelize.TotalRows
		if !p.NoHeader {
			maxRows--
		}
		if len(p.ColumnIDs) > excelize.MaxColumns {
			return fmt.Errorf("XLSX 最多支持 %d 列，请减少字段或选择 CSV", excelize.MaxColumns)
		}
		if p.Count(rowCount) > maxRows && (p.PartSize == 0 || p.PartSize > maxRows) {
			return fmt.Errorf("XLSX 单表最多写入 %d 行数据，请分文件或选择 CSV", maxRows)
		}
	}
	if err := checkIDs("列", p.ColumnIDs, columnCount); err != nil {
		return err
	}
	return checkIDs("行", p.RowIDs, rowCount)
}

func checkIDs(kind string, ids []int, bound int) error {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) > bound {
		return fmt.Errorf("所选%s数超出结果范围", kind)
	}
	// 稠密选择按每个位置一比特查重，稀疏选择按实际勾选数分配。
	var seen []uint64
	var sparse map[int]struct{}
	if bound/len(ids) > 256 {
		sparse = make(map[int]struct{}, len(ids))
	} else {
		seen = make([]uint64, 1+(bound-1)/64)
	}
	for _, i := range ids {
		if i < 0 || i >= bound {
			return fmt.Errorf("所选%s索引超出结果范围", kind)
		}
		var duplicate bool
		if sparse != nil {
			_, duplicate = sparse[i]
			sparse[i] = struct{}{}
		} else {
			bit := uint64(1) << uint(i%64)
			duplicate = seen[i/64]&bit != 0
			seen[i/64] |= bit
		}
		if duplicate {
			return fmt.Errorf("所选%s索引重复", kind)
		}
	}
	return nil
}

// Destination 将保存对话框的文件名映射到实际文件或分件目录，不读写磁盘。
func Destination(path, format string, rowCount int, p Plan) (string, error) {
	if format != "csv" && format != "xlsx" {
		return "", errors.New("导出格式仅支持 CSV 和 XLSX")
	}
	ext := filepath.Ext(path)
	if !filepath.IsAbs(path) || !filepath.IsLocal(filepath.Base(path)) || strings.ContainsRune(path, 0) ||
		!strings.EqualFold(ext, "."+format) || strings.TrimSpace(strings.TrimSuffix(filepath.Base(path), ext)) == "" {
		return "", fmt.Errorf("请选择有效的 .%s 文件路径", format)
	}
	if p.Parts(rowCount) > 1 {
		return strings.TrimSuffix(path, ext) + "_parts", nil
	}
	return path, nil
}
