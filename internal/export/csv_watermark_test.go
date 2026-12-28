package export

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const watermarkTestText = "测试人员 demo 2026-12-26 17:42:39"

func TestCSVWatermarkEndToEnd(t *testing.T) {
	columns := []string{"订单号", "单位", "客户", "空值", "公式", "换行", "引号", "特殊", "备注"}
	rows := make([][]*string, 225)
	for i := range rows {
		rows[i] = []*string{ptr("00012345678901234567890"), ptr(" 华南"), ptr("李,张"), nil, ptr("=A1"), ptr("上\n下\r"), ptr("多\"号"), ptr("\\."), ptr("")}
	}
	for _, header := range []bool{true, false} {
		plan := Plan{ColumnIDs: allColumns(columns), NoHeader: !header}
		write := func(name string) []byte {
			path := filepath.Join(t.TempDir(), name+".csv")
			if _, err := WritePlan(t.Context(), path, "csv", columns, rows, plan, nil); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
		plain := write("原始")
		plan.Watermark = watermarkTestText
		report := &CSVWatermarkReport{}
		plan.CSVReport = report
		marked := write("带水印")
		decode := func(b []byte) [][]string {
			result, err := csv.NewReader(bytes.NewReader(b[3:])).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			return result
		}
		if bytes.Equal(plain, marked) || !reflect.DeepEqual(decode(plain), decode(marked)) || report.Full != 1 {
			t.Fatalf("可见字段有变化或未写入 %+v", report)
		}
		if value, err := ReadCSVWatermark(bytes.NewReader(marked)); err != nil || value != watermarkTestText {
			t.Fatalf("未回读标记 %q %v", value, err)
		}
		if _, err := ReadCSVWatermark(bytes.NewReader(plain)); err == nil {
			t.Fatal("错误识别原始文件")
		}
	}
}

func TestCSVMarkPagesAndParts(t *testing.T) {
	rows := make([][]*string, 300)
	for i := range rows {
		rows[i] = []*string{ptr("123"), ptr("abc")}
	}
	columns := []string{"编号", "客户"}
	p := Plan{Watermark: watermarkTestText, CSVReport: &CSVWatermarkReport{}, ColumnIDs: []int{1, 0}}
	path := filepath.Join(t.TempDir(), "账单.csv")
	if err := p.WriteCSVStream(t.Context(), path, func(appendPage func([]string, [][]*string) error) error {
		for i := 0; i < len(rows); i += 5 {
			if err := appendPage(columns, rows[i:i+5]); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check := func(path string) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := ReadCSVWatermark(bytes.NewReader(data)); err != nil || got != watermarkTestText {
			t.Fatal(got, err)
		}
	}
	check(path)
	p.PartSize = 150
	folder, err := WritePlan(t.Context(), path, "csv", columns, rows, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := os.ReadDir(folder)
	if err != nil || len(parts) != 2 || p.CSVReport.Full != 3 {
		t.Fatal(parts, err, p.CSVReport)
	}
	for _, part := range parts {
		check(filepath.Join(folder, part.Name()))
	}
}

func TestCSVWatermarkSmallFileNotice(t *testing.T) {
	plan := Plan{Watermark: watermarkTestText, CSVReport: &CSVWatermarkReport{}}
	m, err := plan.newCSVMark()
	if err != nil {
		t.Fatal(err)
	}
	plan.finishCSV(&bytes.Buffer{}, m)
	m.bit = 5
	plan.finishCSV(&bytes.Buffer{}, m)
	if plan.CSVReport.Empty != 1 || plan.CSVReport.Partial != 1 || plan.CSVReport.Note() == "" {
		t.Fatal(plan.CSVReport)
	}
}
