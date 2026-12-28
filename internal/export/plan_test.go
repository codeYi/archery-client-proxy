package export

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// JSON 中的空数组、空值和省略字段在这里需要不同的语义。
func TestPlanValidation(t *testing.T) {
	cols := []int{1, 0}
	for _, tc := range []struct {
		name  string
		p     Plan
		bound int
	}{
		{"没有列", Plan{}, 1},
		{"空行选择", Plan{ColumnIDs: cols, RowIDs: []int{}}, 3},
		{"没有结果", Plan{ColumnIDs: cols}, 0},
		{"负行数", Plan{ColumnIDs: cols}, -1},
		{"行索引越界", Plan{ColumnIDs: cols, RowIDs: []int{3}}, 3},
		{"负行索引", Plan{ColumnIDs: cols, RowIDs: []int{-1}}, 3},
		{"列索引越界", Plan{ColumnIDs: []int{3}}, 2},
		{"重复列", Plan{ColumnIDs: []int{1, 1}}, 2},
		{"重复行", Plan{ColumnIDs: cols, RowIDs: []int{127, 63, 0, 127}}, 128},
		{"重复稀疏行", Plan{ColumnIDs: cols, RowIDs: []int{math.MaxInt - 1, 0, math.MaxInt - 1}}, math.MaxInt},
		{"过多行索引", Plan{ColumnIDs: cols, RowIDs: []int{0, 1, 2}}, 2},
		{"分件过多", Plan{ColumnIDs: cols, PartSize: 1}, MaxParts + 1},
		{"分件行数为负", Plan{ColumnIDs: cols, PartSize: -1}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidatePlan("csv", 3, tc.bound, tc.p); err == nil {
				t.Errorf("未拒绝非法计划 %+v", tc.p)
			}
		})
	}
	p := Plan{ColumnIDs: cols, RowIDs: []int{63, 64, 0, 127}}
	if err := ValidatePlan("csv", 2, 128, p); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePlan("csv", 2, math.MaxInt, Plan{ColumnIDs: cols, PartSize: math.MaxInt}); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePlan("xlsx", 2, excelize.TotalRows, Plan{ColumnIDs: cols}); err == nil {
		t.Error("计算容量时未计入表头")
	}
	for _, p := range []Plan{
		{ColumnIDs: cols, NoHeader: true},
		{ColumnIDs: cols, PartSize: excelize.TotalRows - 1},
		{ColumnIDs: cols, RowIDs: []int{1, 0}},
	} {
		if err := ValidatePlan("xlsx", 2, excelize.TotalRows, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := ValidatePlan("csv", 2, MaxParts, Plan{ColumnIDs: cols, PartSize: 1}); err != nil {
		t.Fatal(err)
	}
}

func readOutput(t *testing.T, path, format string) [][]string {
	t.Helper()
	if format == "csv" {
		return readCSV(t, path)
	}
	book, err := excelize.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	data, err := book.GetRows("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestWritePlanSplitProjection(t *testing.T) {
	for _, format := range []string{"csv", "xlsx"} {
		for _, noHeader := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/无表头=%t", format, noHeader), func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "订单.v1."+format)
				dest := filepath.Join(dir, "订单.v1_parts")
				if err := os.WriteFile(path, []byte("旁边的原件"), 0600); err != nil {
					t.Fatal(err)
				}
				header := []string{"同名", "隐藏", "同名"}
				rows := [][]*string{
					{ptr("00000001"), ptr("不导出"), ptr("=1+1")},
					{ptr("未选中"), ptr("未选中"), ptr("未选中")},
					{ptr("202612250000000000000"), ptr("不导出"), nil},
					{ptr("第三个"), ptr("不导出"), ptr("内容")},
					{ptr("第四个"), ptr("不导出"), ptr("内容")},
					{ptr("第五个"), ptr("不导出"), ptr("内容")},
				}
				p := Plan{ColumnIDs: []int{2, 0}, RowIDs: []int{2, 0, 5, 4, 3}, PartSize: 2, NoHeader: noHeader}
				want := [][][]string{
					{{"\\N", "202612250000000000000"}, {"=1+1", "00000001"}},
					{{"内容", "第五个"}, {"内容", "第四个"}},
					{{"内容", "第三个"}},
				}
				if format == "csv" {
					want[0][1][0] = "'=1+1"
				}
				if p.Parts(len(rows)) != 3 || p.Count(len(rows)) != 5 {
					t.Fatal("计数不符合勾选范围")
				}
				var events []int
				actual, err := WritePlan(t.Context(), path, format, header, rows, p, func(done, total int) {
					if total != 5 {
						t.Errorf("错误进度总数 %d", total)
					}
					events = append(events, done)
					_, err := os.Stat(dest)
					if done < total && !errors.Is(err, os.ErrNotExist) {
						t.Error("目录不应在导出完成前发布")
					}
					if done == total && err != nil {
						t.Error("完成时未发布目录")
					}
				})
				if err != nil || actual != dest {
					t.Fatalf("路径 %s，错误 %v", actual, err)
				}
				if !reflect.DeepEqual(events, []int{0, 1, 2, 3, 4, 5}) {
					t.Errorf("进度 %v", events)
				}
				names, e := os.ReadDir(dest)
				if e != nil || len(names) != 3 {
					t.Fatalf("分件数量异常 %v %v", names, e)
				}
				for i, set := range want {
					if !noHeader {
						set = append([][]string{{"同名", "同名"}}, set...)
					}
					filename := filepath.Join(dest, fmt.Sprintf("订单.v1_%03d.%s", i+1, format))
					if got := readOutput(t, filename, format); !reflect.DeepEqual(got, set) {
						t.Errorf("第 %d 份，期望 %q，得到 %q", i+1, set, got)
					}
				}
				if got, e := os.ReadFile(path); e != nil || string(got) != "旁边的原件" {
					t.Fatal("分件期间不应改写单文件")
				}
				if *rows[0][2] != "=1+1" {
					t.Fatal("原始快照被修改")
				}
			})
		}
	}
}

func TestWritePlanSingleAndAll(t *testing.T) {
	for _, format := range []string{"csv", "xlsx"} {
		path := filepath.Join(t.TempDir(), "全部."+format)
		rows := [][]*string{{ptr("a"), ptr("1")}, {ptr("b"), ptr("2")}}
		p := Plan{ColumnIDs: []int{1}, PartSize: 2, NoHeader: true}
		got, e := WritePlan(t.Context(), path, format, []string{"省略", "标题"}, rows, p, nil)
		if e != nil || got != path {
			t.Fatalf("路径 %q，错误 %v", got, e)
		}
		if data := readOutput(t, path, format); !reflect.DeepEqual(data, [][]string{{"1"}, {"2"}}) {
			t.Errorf("选列或行序不符：%q", data)
		}
		p.RowIDs = []int{}
		if got, e = WritePlan(t.Context(), path, format, []string{"省略", "标题"}, rows, p, nil); got != "" || e == nil {
			t.Fatal("空选择应拒绝")
		}
		if data := readOutput(t, path, format); !reflect.DeepEqual(data, [][]string{{"1"}, {"2"}}) {
			t.Fatal("非法选择污染原件")
		}
	}
}

func TestSplitCancelErrorAndCollision(t *testing.T) {
	for _, format := range []string{"csv", "xlsx"} {
		for _, reason := range []string{"中途取消", "尾件数据异常", "同名目录", "写入中创建同名目录"} {
			t.Run(format+"/"+reason, func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "导出."+format)
				dest := filepath.Join(dir, "导出_parts")
				protected := filepath.Join(dest, "已有数据")
				insertDir := func() {
					if e := os.Mkdir(dest, 0700); e != nil {
						t.Fatal(e)
					}
					if e := os.WriteFile(protected, []byte("保留"), 0600); e != nil {
						t.Fatal(e)
					}
				}
				rows := [][]*string{{ptr("甲")}, {ptr("乙")}, {ptr("丙")}, {ptr("丁")}, {ptr("戊")}}
				if reason == "同名目录" {
					insertDir()
				}
				if reason == "尾件数据异常" {
					rows[4][0] = ptr("格式错误\x00")
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				plan := Plan{ColumnIDs: []int{0}, PartSize: 2}
				actual, err := WritePlan(ctx, path, format, []string{"列"}, rows, plan, func(done, total int) {
					if done == total {
						t.Error("不应触发完成事件")
					}
					if done != 3 {
						return
					}
					switch reason {
					case "中途取消":
						cancel()
					case "写入中创建同名目录":
						insertDir()
					}
				})
				if err == nil || actual != "" {
					t.Fatal("预期失败，且不返回产物")
				}
				if reason == "中途取消" && !errors.Is(err, context.Canceled) {
					t.Errorf("未识别为取消：%v", err)
				}
				entries, e := os.ReadDir(dir)
				if e != nil {
					t.Fatal(e)
				}
				if strings.Contains(reason, "同名目录") {
					if len(entries) != 1 {
						t.Errorf("有分件临时文件残留：%v", entries)
					}
					b, e := os.ReadFile(protected)
					if e != nil || string(b) != "保留" {
						t.Fatal("已存在目录被覆盖")
					}
				} else if len(entries) != 0 {
					t.Errorf("应清理所有临时文件：%v", entries)
				}
			})
		}
	}
}
