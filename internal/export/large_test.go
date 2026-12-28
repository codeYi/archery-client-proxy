package export

import (
	"context"
	"encoding/csv"
	"fmt"
	"github.com/xuri/excelize/v2"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// 用不可整除的行数校验文件边界、倒序与长编号。只使用内存样本和临时目录。
func TestLargeSplitRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("跳过大结果回读")
	}
	const n = 100003
	const partSize = 50000
	rows := make([][]*string, n)
	ids := make([]int, n)
	for i := range rows {
		id := strconv.FormatInt(9007199254740993000+int64(i), 10)
		zone := "地区" + strconv.Itoa(i%3)
		rows[i] = []*string{&id, &zone}
		ids[i] = n - 1 - i
	}
	for _, format := range []string{"csv", "xlsx"} {
		t.Run(format, func(t *testing.T) {
			p := Plan{RowIDs: ids, ColumnIDs: []int{1, 0}, PartSize: partSize}
			progress := 0
			dir, e := WritePlan(context.Background(), filepath.Join(t.TempDir(), "sample."+format), format, []string{"id", "zone"}, rows, p, func(done, total int) {
				if done < progress || total != n {
					t.Fatal("进度错误", done, total)
				}
				progress = done
			})
			if e != nil || progress != n {
				t.Fatal(progress, e)
			}
			if files, e := os.ReadDir(dir); e != nil || len(files) != 3 {
				t.Fatal(files, e)
			}
			seen := 0
			for i := 1; i <= 3; i++ {
				path := filepath.Join(dir, fmt.Sprintf("sample_%03d.%s", i, format))
				lines := 0
				consume := func(fields []string) {
					if len(fields) != 2 {
						t.Fatal("列数不一致", fields)
					}
					if lines == 0 {
						if fields[0] != "zone" || fields[1] != "id" {
							t.Fatal("表头错误", fields)
						}
					} else {
						if seen >= n {
							t.Fatal("多余记录")
						}
						source := rows[ids[seen]]
						if fields[1] != *source[0] || fields[0] != *source[1] {
							t.Fatal("第", seen+1, "行不一致", fields)
						}
						seen++
					}
					lines++
				}
				if format == "csv" {
					readCSVPart(t, path, consume)
				} else {
					readXLSXPart(t, path, consume)
				}
				if lines != 1+min(partSize, n-(i-1)*partSize) {
					t.Fatal("分件长度不一致", i, lines)
				}
			}
			if seen != n {
				t.Fatal("行数不一致", seen)
			}
		})
	}
}
func readCSVPart(t *testing.T, path string, consume func([]string)) {
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	var bom [3]byte
	if _, e = io.ReadFull(f, bom[:]); e != nil || string(bom[:]) != "\ufeff" {
		t.Fatal("BOM 错误")
	}
	r := csv.NewReader(f)
	for {
		line, e := r.Read()
		if e == io.EOF {
			return
		}
		if e != nil {
			t.Fatal(e)
		}
		consume(line)
	}
}
func readXLSXPart(t *testing.T, path string, consume func([]string)) {
	f, e := excelize.OpenFile(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	r, e := f.Rows("Sheet1")
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	for r.Next() {
		line, e := r.Columns()
		if e != nil {
			t.Fatal(e)
		}
		consume(line)
	}
	if e = r.Error(); e != nil {
		t.Fatal(e)
	}
}
