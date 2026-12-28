package export

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"regexp"
	"slices"
	"unicode"
)

// WriteCSVStream 依次写入各页，只保留第一批的列定义。produce 应同步、按顺序
// 调用 appendPage，遇错即返回。即使查询为空，也需提交带列名的空页。
// 仅在 produce 和全部页面均成功后发布文件。
func WriteCSVStream(ctx context.Context, path string, produce func(appendPage func(columns []string, rows [][]*string) error) error) error {
	return (Plan{}).WriteCSVStream(ctx, path, produce)
}

// WriteCSVStream 为同一文件的所有分页复用同一个水印进度。
func (p Plan) WriteCSVStream(ctx context.Context, path string, produce func(appendPage func(columns []string, rows [][]*string) error) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if produce == nil {
		return errors.New("未提供 CSV 数据来源")
	}
	dest, err := Destination(path, "csv", 0, Plan{})
	if err != nil {
		return err
	}
	return writeOne(ctx, dest, func(dst io.Writer) error {
		mark, e := p.newCSVMark()
		if e != nil {
			return e
		}
		var header []string
		var ids []int
		var pageErr error
		err := produce(func(columns []string, rows [][]*string) error {
			if pageErr != nil {
				return pageErr
			}
			if pageErr = ctx.Err(); pageErr != nil {
				return pageErr
			}
			first := header == nil
			if len(columns) == 0 {
				pageErr = errors.New("导出结果缺少列定义")
			} else if first {
				header = slices.Clone(columns)
				ids = allColumns(header)
			} else if !slices.Equal(columns, header) {
				pageErr = errors.New("分页结果的列名或顺序发生变化，已停止导出")
			}
			if pageErr == nil {
				page := table{columns: header, rows: rows, end: len(rows), plan: Plan{ColumnIDs: ids, NoHeader: !first}}
				pageErr = page.csv(ctx, dst, first, mark)
			}
			return pageErr
		})
		if err != nil {
			return err
		}
		if pageErr != nil {
			return pageErr
		}
		if header == nil {
			return errors.New("未收到任何查询结果页")
		}
		p.finishCSV(dst, mark)
		return nil
	})
}

func (t table) csv(ctx context.Context, dst io.Writer, bom bool, mark *csvMark) error {
	// Excel 依赖 BOM 判断 UTF-8。保留 CSV 默认换行，启用 UseCRLF 会丢失字段内的独立 CR。
	if bom {
		if _, err := io.WriteString(dst, "\uFEFF"); err != nil {
			return err
		}
	}
	buffer := bufio.NewWriter(dst)
	w := csv.NewWriter(buffer)
	flush := func() error {
		w.Flush()
		if err := w.Error(); err != nil {
			return err
		}
		return buffer.Flush()
	}
	err := t.each(ctx, func(line int, row []string) error {
		for i, v := range row {
			row[i] = csvText(v)
		}
		if mark != nil && mark.bit < len(mark.packet)*8 {
			// 固定跳过文件首条记录，保留表头原文，并避免 BOM 紧接可选引号。
			return mark.row(buffer, row, !bom || line > 1)
		}
		// 编码器把仅含一个空字符串的行写成空白行，部分读取器会跳过它。
		if len(row) == 1 && row[0] == "" {
			if err := flush(); err != nil {
				return err
			}
			_, err := io.WriteString(dst, "\"\"\n")
			return err
		}
		return w.Write(row)
	})
	if err != nil {
		return err
	}
	return flush()
}

var negativeNumber = regexp.MustCompile("^-([0-9]+(\\.[0-9]*)?|\\.[0-9]+)([Ee][+-]?[0-9]+)?$")

// CSV 无法指定列类型。表头和数据同样处理，忽略公式前的空白及零宽格式符。
// 单引号作为安全前缀会改变这些字段的字面量。需要保持原文时使用 XLSX。
func csvText(s string) string {
	for i, r := range s {
		switch r {
		case '-':
			if negativeNumber.MatchString(s[i:]) {
				return s
			}
			return "'" + s
		case '=', '+', '@', '＝', '＋', '－', '＠', '\t', '\r', '\n':
			return "'" + s
		}
		if !unicode.IsSpace(r) && !unicode.IsControl(r) && !unicode.Is(unicode.Cf, r) {
			break
		}
	}
	return s
}
