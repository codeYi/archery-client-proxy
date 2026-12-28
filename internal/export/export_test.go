package export

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func ptr(s string) *string { return &s }

func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text, ok := bytes.CutPrefix(raw, []byte("\uFEFF"))
	if !ok {
		t.Fatal("缺少 UTF-8 BOM")
	}
	rows, err := csv.NewReader(bytes.NewReader(text)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestCSV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "结果.CSV")
	header := []string{"列", " =1+1", "空", "NULL", "文本"}
	rows := [][]*string{
		{ptr("000021234567890123456789"), ptr("\t+1"), ptr(""), nil, ptr("原始内容,含\"引号\"\n和换行")},
		{ptr("001"), ptr("\ufeff@SUM(A1)"), ptr(""), nil, ptr("-2.77e-02")},
	}
	var events [][2]int
	err := Write(t.Context(), path, "csv", header, rows, func(done, total int) {
		events = append(events, [2]int{done, total})
		if done == total {
			if _, err := os.Stat(path); err != nil {
				t.Fatal("完成事件先于目标文件生成")
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"列", "' =1+1", "空", "NULL", "文本"},
		{"000021234567890123456789", "'\t+1", "", "\\N", "原始内容,含\"引号\"\n和换行"},
		{"001", "'\ufeff@SUM(A1)", "", "\\N", "-2.77e-02"},
	}
	if got := readCSV(t, path); !reflect.DeepEqual(got, want) {
		t.Errorf("CSV 结果不符：%q", got)
	}
	if !reflect.DeepEqual(events, [][2]int{{0, 2}, {1, 2}, {2, 2}}) {
		t.Errorf("进度：%v", events)
	}
	if header[1] != " =1+1" || *rows[0][1] != "\t+1" {
		t.Fatal("修改了原始结果")
	}
}

func TestCSVEmptyRowAndOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.csv")
	if err := os.WriteFile(path, []byte("旧文件"), 0600); err != nil {
		t.Fatal(err)
	}
	rows := [][]*string{{ptr("a")}, {ptr("")}, {nil}, {ptr("")}}
	if err := Write(t.Context(), path, "csv", []string{"列"}, rows, nil); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"列"}, {"a"}, {""}, {"\\N"}, {""}}
	if got := readCSV(t, path); !reflect.DeepEqual(got, want) {
		t.Errorf("CSV 单列空行丢失：%q", got)
	}
	if err := Write(t.Context(), path, "csv", []string{"列"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := readCSV(t, path); !reflect.DeepEqual(got, want[:1]) {
		t.Errorf("空结果：%q", got)
	}
}

func TestCSVText(t *testing.T) {
	for _, v := range []string{"=2+2", "@X", "  +value", " －9", "＝A1", "\r\n1", "\u200b＋1", "\u00a0＠X", "-A1", "-2+2", "\t1", "\u200b -1/2"} {
		if got := csvText(v); got != "'"+v {
			t.Errorf("危险前缀未处理 %q", v)
		}
	}
	for _, v := range []string{"", "  ", "中文", "100000000000000000", "0", "-2", "-1.01E-7", "-.5", "x=5", "小计,1", "'@X"} {
		if got := csvText(v); got != v {
			t.Errorf("意外修改 %q", v)
		}
	}
}

func TestXLSXTextRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "文本.xlsx")
	values := []string{"9223372036854775807", "000001", "2026-12-25", "=1+1", " +数字", "\t中文 & <XML>\r\n", "😀", "\\N", ""}
	row := make([]*string, len(values))
	cols := make([]string, len(values))
	for i := range row {
		cols[i] = "同名列"
		if i != 7 {
			row[i] = &values[i]
		}
	}
	cols[1] = "=A2"
	if err := Write(t.Context(), path, "xlsx", cols, [][]*string{row}, nil); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for y, record := range [][]string{cols, values} {
		for x, want := range record {
			cell, _ := excelize.CoordinatesToCellName(x+1, y+1)
			val, err := f.GetCellValue("Sheet1", cell)
			if err != nil || val != want {
				t.Errorf("%s 值 %q，期望 %q，错误 %v", cell, val, want, err)
			}
			kind, err := f.GetCellType("Sheet1", cell)
			if err != nil || kind != excelize.CellTypeInlineString {
				t.Errorf("%s 类型 %v，错误 %v", cell, kind, err)
			}
			formula, err := f.GetCellFormula("Sheet1", cell)
			if err != nil || formula != "" {
				t.Errorf("%s 含公式 %q，错误 %v", cell, formula, err)
			}
		}
	}
}

func TestWritePreservesDestination(t *testing.T) {
	for _, format := range []string{"csv", "xlsx"} {
		for _, scenario := range []string{"已取消", "写入时取消", "行结构错误", "目标被修改", "不支持的文本"} {
			t.Run(format+"/"+scenario, func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "已有."+format)
				expected := "保留原始内容"
				if err := os.WriteFile(path, []byte(expected), 0600); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				rows := [][]*string{{ptr("1")}, {ptr("2")}, {ptr("3")}}
				switch scenario {
				case "已取消":
					cancel()
				case "行结构错误":
					rows[1] = nil
				case "不支持的文本":
					rows[2][0] = ptr("a\x00b")
				}
				err := Write(ctx, path, format, []string{"列"}, rows, func(done, total int) {
					if done == total {
						t.Error("失败时不应收到完成事件")
					}
					if done != 1 {
						return
					}
					switch scenario {
					case "写入时取消":
						cancel()
					case "目标被修改":
						expected = "用户刚刚另存的内容"
						if err := os.WriteFile(path, []byte(expected), 0600); err != nil {
							t.Fatal(err)
						}
					}
				})
				if err == nil {
					t.Fatal("应返回错误")
				}
				if strings.Contains(scenario, "取消") && !errors.Is(err, context.Canceled) {
					t.Errorf("应识别取消：%v", err)
				}
				got, e := os.ReadFile(path)
				if e != nil || string(got) != expected {
					t.Errorf("目标文件被污染：%q %v", got, e)
				}
				files, e := os.ReadDir(dir)
				if e != nil || len(files) != 1 {
					t.Errorf("存在残留文件：%v %v", files, e)
				}
			})
		}
	}
}

func TestRejectInvalidInput(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "result.xlsx")
	folder := filepath.Join(dir, "文件夹.csv")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	cols := []string{"列"}
	for _, tc := range []struct {
		name, path, format string
		cols               []string
		rows               [][]*string
	}{
		{"格式", dest, "xlsm", cols, nil},
		{"无表头", dest, "xlsx", nil, nil},
		{"相对路径", "result.csv", "csv", cols, nil},
		{"后缀不匹配", dest, "csv", cols, nil},
		{"空名称", filepath.Join(dir, ".xlsx"), "xlsx", cols, nil},
		{"目录", folder, "csv", cols, nil},
		{"无效 UTF-8", dest, "xlsx", []string{"\xff"}, nil},
		{"表头过长", dest, "xlsx", []string{strings.Repeat("a", excelize.TotalCellChars+1)}, nil},
		{"文字过长", dest, "xlsx", cols, [][]*string{{ptr(strings.Repeat("😀", 16384))}}},
		{"控制字符", dest, "xlsx", cols, [][]*string{{ptr("x\x01z")}}},
		{"列过多", dest, "xlsx", make([]string, excelize.MaxColumns+1), nil},
		{"行过多", dest, "xlsx", cols, make([][]*string, excelize.TotalRows)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := Write(t.Context(), tc.path, tc.format, tc.cols, tc.rows, nil); err == nil {
				t.Fatal("应拒绝")
			}
		})
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || !files[0].IsDir() {
		t.Errorf("残留文件 %v %v", files, err)
	}
}
