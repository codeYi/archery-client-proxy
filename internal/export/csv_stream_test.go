package export

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWriteCSVStreamPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "订单.CSV")
	columns := []string{"订单编号", "别名", "别名", "=金额"}
	err := WriteCSVStream(t.Context(), path, func(appendPage func([]string, [][]*string) error) error {
		row := []*string{ptr("00012345678901234567890"), ptr("逗号,引号\"换行\n"), nil, ptr("-12.30")}
		if err := appendPage(columns, [][]*string{row}); err != nil {
			return err
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("第一页写完时不应发布文件")
		}
		// 生产方可以在下一页复用上一页的缓存。
		*row[0], *row[1], *row[3] = "0002", "", "+2"
		if err := appendPage(columns, [][]*string{row}); err != nil {
			return err
		}
		if *row[3] != "+2" || columns[3] != "=金额" {
			t.Fatal("导出不应改写原始值")
		}
		return appendPage(columns, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"订单编号", "别名", "别名", "'=金额"},
		{"00012345678901234567890", "逗号,引号\"换行\n", "\\N", "-12.30"},
		{"0002", "", "\\N", "'+2"},
	}
	if got := readCSV(t, path); !reflect.DeepEqual(got, want) {
		t.Fatalf("多页结果 %q，期望 %q", got, want)
	}
}

func TestWriteCSVStreamEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "单列.csv")
	cols := []string{"列"}
	for _, withData := range []bool{false, true} {
		err := WriteCSVStream(t.Context(), path, func(appendPage func([]string, [][]*string) error) error {
			if err := appendPage(cols, nil); err != nil || !withData {
				return err
			}
			return appendPage(cols, [][]*string{{ptr("")}, {nil}, {ptr("")}})
		})
		if err != nil {
			t.Fatal(err)
		}
		want := [][]string{{"列"}}
		if withData {
			want = append(want, []string{""}, []string{"\\N"}, []string{""})
		}
		if got := readCSV(t, path); !reflect.DeepEqual(got, want) {
			t.Fatalf("空页或单列空行处理错误 %q", got)
		}
	}
}

func TestWriteCSVStreamNoPartialFile(t *testing.T) {
	for _, reason := range []string{"没有结果页", "没有列", "查询失败", "换列", "少列", "列数不符", "无效文本", "忽略写入失败", "取数前取消", "页间取消", "提交前取消", "目标被修改"} {
		t.Run(reason, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "已有.csv")
			want := "保留原件"
			if err := os.WriteFile(path, []byte(want), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if reason == "取数前取消" {
				cancel()
			}
			queryErr := errors.New("第二页查询失败")
			err := WriteCSVStream(ctx, path, func(appendPage func([]string, [][]*string) error) error {
				switch reason {
				case "取数前取消":
					t.Fatal("已取消时不应调用生产方")
				case "没有结果页":
					return nil
				case "没有列":
					return appendPage(nil, nil)
				}
				cols := []string{"甲", "乙"}
				if err := appendPage(cols, [][]*string{{ptr("1"), nil}}); err != nil {
					t.Fatal(err)
				}
				switch reason {
				case "查询失败":
					return queryErr
				case "换列":
					cols[0], cols[1] = cols[1], cols[0]
					return appendPage(cols, nil)
				case "少列":
					return appendPage(cols[:1], nil)
				case "列数不符":
					return appendPage(cols, [][]*string{{ptr("1")}})
				case "无效文本":
					return appendPage(cols, [][]*string{{nil, ptr("a\x00b")}})
				case "忽略写入失败":
					_ = appendPage(cols, [][]*string{nil})
					if appendPage(cols, nil) == nil {
						t.Fatal("出现写入错误后不应再接受新页")
					}
				case "页间取消":
					cancel()
					return appendPage(cols, nil)
				case "提交前取消":
					cancel()
				case "目标被修改":
					want = "导出过程中修改过的文件"
					if err := os.WriteFile(path, []byte(want), 0600); err != nil {
						t.Fatal(err)
					}
				}
				return nil
			})
			if err == nil {
				t.Fatal("预期导出失败")
			}
			if reason == "查询失败" && !errors.Is(err, queryErr) {
				t.Errorf("查询错误未保留 %v", err)
			}
			if ctx.Err() != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("取消未识别 %v", err)
			}
			if data, e := os.ReadFile(path); e != nil || string(data) != want {
				t.Errorf("目标文件被覆盖 %q %v", data, e)
			}
			if files, e := os.ReadDir(dir); e != nil || len(files) != 1 {
				t.Errorf("临时文件未清理 %v %v", files, e)
			}
		})
	}
}
