package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	fileexport "archery-desktop/internal/export"
)

func TestViewerPaths(t *testing.T) {
	const want = "C:\\模拟文件夹\\测试 1.csv"
	for _, input := range []string{want, "\uFEFF" + want + "\r\n", "\"" + want + "\"", "& '" + want + "'", "'" + want + "'"} {
		if got := inputPath(input); got != want {
			t.Fatalf("文件路径解析错误 %q", got)
		}
	}
}

func TestViewerReportsBothSources(t *testing.T) {
	const stamp = "测试员 000001 2026-12-26 16:20:30"
	result := describe("", os.ErrInvalid, "", os.ErrNotExist)
	if !strings.Contains(result, "CSV 正文") || !strings.Contains(result, "未找到附加水印") {
		t.Fatal(result)
	}
	if result = describe("", os.ErrInvalid, stamp, nil); !strings.Contains(result, stamp) {
		t.Fatal(result)
	}
	if result = describe(stamp, nil, "另一个用户", nil); !strings.Contains(result, "不一致") || strings.Contains(result, stamp) {
		t.Fatal(result)
	}
}

func TestInspect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "订单.csv")
	stamp := "示例账号 2026-12-26 17:57:02"
	value := "示例值"
	rows := make([][]*string, 256)
	for i := range rows {
		rows[i] = []*string{&value}
	}
	if _, err := fileexport.WritePlan(t.Context(), path, "csv", []string{"值"}, rows, fileexport.Plan{Watermark: stamp, ColumnIDs: []int{0}}, nil); err != nil {
		t.Fatal(err)
	}
	if note := inspect(path); !strings.Contains(note, stamp) {
		t.Fatal(note)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(t.TempDir(), "仅正文.csv")
	if err := os.WriteFile(copyPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	if note := inspect(copyPath); !strings.Contains(note, stamp) {
		t.Fatal(note)
	}
	if err := os.WriteFile(copyPath, []byte("值\n示例值\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if note := inspect(copyPath); !strings.Contains(note, "未能读取完整水印") {
		t.Fatal(note)
	}
}
