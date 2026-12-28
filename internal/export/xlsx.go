package export

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

func (t table) xlsx(ctx context.Context, dst io.Writer) (err error) {
	book := excelize.NewFile()
	defer func() {
		if closeErr := book.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	// 流式写入前设置工作表背景，Excel 自动平铺图片，不占用任何单元格。
	if len(t.background) > 0 {
		if e := book.SetSheetBackgroundFromBytes("Sheet1", ".png", t.background); e != nil {
			return fmt.Errorf("无法设置 Excel 水印：%w", e)
		}
	}
	sheet, err := book.NewStreamWriter("Sheet1")
	if err != nil {
		return err
	}
	cells := make([]any, len(t.plan.ColumnIDs))
	err = t.each(ctx, func(n int, row []string) error {
		for j, value := range row {
			// excelize 对超长文本会静默裁剪，在写入前按 Excel 的 UTF-16 单位检查。
			units := 0
			for _, r := range value {
				if (r < 32 && r != '\t' && r != '\n' && r != '\r') || r == 0xfffe || r == 0xffff {
					return fmt.Errorf("文件第 %d 行第 %d 列含 XLSX 无法保存的字符，请使用 CSV", n, j+1)
				}
				units += utf16.RuneLen(r)
				if units > excelize.TotalCellChars {
					return fmt.Errorf("文件第 %d 行第 %d 列超过 %d 个字符，请使用 CSV", n, j+1, excelize.TotalCellChars)
				}
			}
			// string 对应 inlineStr，日期、长 ID 和以等号开头的内容都不参与自动转换。
			cells[j] = value
		}
		return sheet.SetRow("A"+strconv.Itoa(n), cells)
	})
	if err != nil {
		return err
	}
	if err = sheet.Flush(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// v2.9.1 在 Write 内部完成 ZIP 打包，提交前还会检查一次取消状态。
	return book.Write(dst)
}
