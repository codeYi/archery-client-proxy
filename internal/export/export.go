// Package export 只接收已获授权的内存结果，不接触网络、会话和数据库。
package export

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// table 只保留指向原始结果和顺序索引的切片。范围是导出顺序中的 [start, end)。
type table struct {
	columns    []string
	rows       [][]*string
	plan       Plan
	start, end int
	progress   func(int, int)
	background []byte // XLSX 分件复用一次渲染的图像。
}

func allColumns(columns []string) []int {
	ids := make([]int, len(columns))
	for i := range ids {
		ids[i] = i
	}
	return ids
}

// Write 为旧调用方保留，写入原始行列顺序，空结果输出表头。
func Write(ctx context.Context, path, format string, columns []string, rows [][]*string, progress func(done, total int)) error {
	t := table{columns: columns, rows: rows, plan: Plan{ColumnIDs: allColumns(columns)}, progress: progress}
	_, err := t.write(ctx, path, format, true)
	return err
}

// WritePlan 投影当前快照并保存到用户选择的路径，返回最终文件或目录的绝对路径。
// 调用方需保证写入期间列、行及索引只读。NULL 记作 \N，空字符串仍为空。
// 分件写入先暂存到同一父目录，成功后再统一发布，进度按累计数据行统计。
func WritePlan(ctx context.Context, path, format string, columns []string, rows [][]*string, plan Plan, progress func(done, total int)) (string, error) {
	t := table{columns: columns, rows: rows, plan: plan, progress: progress}
	return t.write(ctx, path, format, false)
}

func (t table) write(ctx context.Context, path, format string, allowHeaderOnly bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := t.plan.validate(format, len(t.columns), len(t.rows), allowHeaderOnly); err != nil {
		return "", err
	}
	dest, err := Destination(path, format, len(t.rows), t.plan)
	if err != nil {
		return "", err
	}
	t.end = t.plan.Count(len(t.rows))
	if format == "xlsx" && t.plan.Watermark != "" {
		t.background, err = watermarkPNG(t.plan.Watermark)
		if err != nil {
			return "", fmt.Errorf("无法生成 Excel 水印：%w", err)
		}
	}
	if t.plan.Parts(len(t.rows)) > 1 {
		base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		err = t.writeParts(ctx, dest, base, format)
	} else {
		err = writeOne(ctx, dest, t.encoder(ctx, format))
	}
	if err != nil {
		return "", err
	}
	if t.progress != nil {
		t.progress(t.end, t.end)
	}
	return dest, nil
}

func writeOne(ctx context.Context, path string, encode func(io.Writer) error) (err error) {
	before, err := target(path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".archery-*.tmp")
	if err != nil {
		return fmt.Errorf("无法在目标目录创建临时文件：%w", err)
	}
	tmp := f.Name()
	defer func() {
		if tmp != "" {
			err = clean(tmp, err)
		}
	}()
	if err = encodeFile(ctx, f, encode); err != nil {
		return err
	}
	after, err := target(path)
	if err != nil {
		return err
	}
	if (before == nil) != (after == nil) || (before != nil && (!os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()))) {
		return errors.New("导出期间目标文件已变更，请重新选择保存路径")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return fmt.Errorf("无法保存结果，请检查文件是否被占用：%w", err)
	}
	tmp = ""
	return nil
}

func (t table) writeParts(ctx context.Context, dest, base, format string) (err error) {
	if err = unusedDirectory(dest); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dest), ".archery-parts-*")
	if err != nil {
		return fmt.Errorf("无法在目标位置创建临时目录：%w", err)
	}
	count := t.plan.Parts(len(t.rows))
	width := 3
	if count >= 1000 {
		width = 4
	}
	partPath := func(i int) string { return filepath.Join(stage, fmt.Sprintf("%s_%0*d.%s", base, width, i, format)) }
	// 仅清理本任务独占创建的分件，不递归删除用户选择的目录。
	created := 0
	defer func() {
		if stage == "" {
			return
		}
		for i := 1; i <= created; i++ {
			err = clean(partPath(i), err)
		}
		err = clean(stage, err)
	}()
	for i := 1; i <= count; i++ {
		if err = ctx.Err(); err != nil {
			return err
		}
		part := t
		part.start = (i - 1) * t.plan.PartSize
		part.end = part.start + min(t.plan.PartSize, t.end-part.start)
		file, e := os.OpenFile(partPath(i), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return fmt.Errorf("无法创建第 %d 个文件：%w", i, e)
		}
		created = i
		if e = encodeFile(ctx, file, part.encoder(ctx, format)); e != nil {
			return fmt.Errorf("第 %d 个文件写入失败：%w", i, e)
		}
	}
	if err = unusedDirectory(dest); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Rename(stage, dest); err != nil {
		return fmt.Errorf("无法保存分件目录：%w", err)
	}
	stage = ""
	return nil
}

func unusedDirectory(dest string) error {
	_, err := os.Lstat(dest)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("检查分件目录失败：%w", err)
	}
	return errors.New("同名分件目录已存在，请重新选择文件名")
}

func clean(path string, cause error) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Join(cause, fmt.Errorf("清理临时文件失败：%w", err))
	}
	return cause
}

func (t table) encoder(ctx context.Context, format string) func(io.Writer) error {
	return func(dst io.Writer) error {
		if format == "csv" {
			mark, err := t.plan.newCSVMark()
			if err != nil {
				return err
			}
			if err = t.csv(ctx, dst, true, mark); err != nil {
				return err
			}
			t.plan.finishCSV(dst, mark)
			return nil
		}
		return t.xlsx(ctx, dst)
	}
}

func encodeFile(ctx context.Context, f *os.File, encode func(io.Writer) error) (err error) {
	defer func() {
		if e := f.Close(); e != nil {
			err = errors.Join(err, fmt.Errorf("关闭临时文件失败：%w", e))
		}
	}()
	if err = encode(f); err != nil {
		return fmt.Errorf("导出失败：%w", err)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("文件写入磁盘失败：%w", err)
	}
	return nil
}

func target(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("检查导出路径失败：%w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("导出目标必须是普通文件，不能是目录或符号链接")
	}
	return info, nil
}

// each 复用一行缓冲。回调不得持有行引用，也不要修改源结果。
func (t table) each(ctx context.Context, write func(int, []string) error) error {
	row := make([]string, len(t.plan.ColumnIDs))
	line := 0
	emit := func() error {
		line++
		for j, s := range row {
			if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
				return fmt.Errorf("文件第 %d 行第 %d 列不是有效文本", line, j+1)
			}
		}
		return write(line, row)
	}
	if !t.plan.NoHeader {
		for j, col := range t.plan.ColumnIDs {
			row[j] = t.columns[col]
		}
		if err := emit(); err != nil {
			return err
		}
	}
	total := t.plan.Count(len(t.rows))
	step := max(1, (total+99)/100)
	for i := t.start; i < t.end; i++ {
		if t.progress != nil && i%step == 0 {
			t.progress(i, total)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		id := i
		if t.plan.RowIDs != nil {
			id = t.plan.RowIDs[i]
		}
		data := t.rows[id]
		if len(data) != len(t.columns) {
			return fmt.Errorf("第 %d 行有 %d 列，与表头的 %d 列不一致", id+1, len(data), len(t.columns))
		}
		for j, col := range t.plan.ColumnIDs {
			if cell := data[col]; cell == nil {
				row[j] = "\\N"
			} else {
				row[j] = *cell
			}
		}
		if err := emit(); err != nil {
			return err
		}
	}
	return ctx.Err()
}
