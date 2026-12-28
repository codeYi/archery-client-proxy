package export

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const metadataStamp = "测试账号 01 2026-12-26 17:39:15"

func TestCSVMetadataStamp(t *testing.T) {
	account, at, ok := parseCSVStamp(metadataStamp)
	if !ok || account != "测试账号 01" || at.Format(time.DateTime) != "2026-12-26 17:39:15" {
		t.Fatal("未正确识别水印账号和时间")
	}
	for _, invalid := range []string{
		"", " 2026-12-26 17:39:15", "a 2026-02-29 17:39:15", "a 1969-12-31 23:59:59",
		"a 2106-02-07 06:28:16", "a 2026-12-26 25:00:00", "a 2026-12-26T17:39:15",
		"a\nb 2026-12-26 17:39:15", "\x00" + metadataStamp, "\xff" + metadataStamp,
		"\u202e" + metadataStamp, " " + metadataStamp, strings.Repeat("a", 256) + " 2026-12-26 17:39:15",
	} {
		if _, _, valid := parseCSVStamp(invalid); valid {
			t.Errorf("不应接受异常水印 %q", invalid)
		}
	}
}

func TestCSVMetadataAfterRename(t *testing.T) {
	dir := t.TempDir()
	temp, err := os.CreateTemp(dir, ".archery-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	defer temp.Close()
	const csv = "\ufeff编号,名称\n123,测试\n"
	if _, err = temp.WriteString(csv); err != nil {
		t.Fatal(err)
	}
	if saveCSVMetadata(temp, "bad") || saveCSVMetadata(io.Discard, metadataStamp) {
		t.Fatal("不应写入无效水印或非文件目标")
	}
	saved := saveCSVMetadata(temp, metadataStamp)
	if saved && saveCSVMetadata(temp, "other 2026-12-26 18:00:00") {
		t.Fatal("不可覆盖已有附属流")
	}
	if err = temp.Close(); err != nil {
		t.Fatal(err)
	}
	if saveCSVMetadata(temp, metadataStamp) {
		t.Fatal("已关闭的临时文件不能写入水印")
	}
	file := filepath.Join(dir, "测试.CSV")
	if err = os.Rename(temp.Name(), file); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(file); err != nil || string(body) != csv {
		t.Fatal("CSV 正文被改变", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal("水印不应产生独立文件", err)
	}
	got, err := ReadCSVMetadata(file)
	if runtime.GOOS != "windows" {
		if saved || got != "" || err == nil {
			t.Fatal("非 Windows 平台应显式报告不支持")
		}
		return
	}
	if !saved {
		if err == nil || got != "" {
			t.Fatal("未写入成功却返回了水印")
		}
		// 仅在测试卷本身无法创建附属流时跳过。
		if e := os.WriteFile(file+":Archery.Watermark", []byte(metadataStamp), 0600); e != nil {
			t.Skipf("临时目录不支持 NTFS 附属流，%v", e)
		}
		t.Fatal("临时目录支持附属流，但水印未成功写入")
	}
	if err != nil || got != metadataStamp {
		t.Fatalf("改名后未能读取水印，%q，%v", got, err)
	}
	if raw, err := os.ReadFile(file + ":Archery.Watermark"); err != nil || string(raw) != metadataStamp {
		t.Fatal("附属流应只含原始 UTF-8 文本", err)
	}
}

func TestCSVMetadataInvalidFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "sample.csv")
	if err := os.WriteFile(file, []byte(metadataStamp), 0600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "folder.csv")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{folder, file + ":other.csv", "relative.csv", filepath.Join(dir, "absent.csv")} {
		if got, err := ReadCSVMetadata(path); err == nil || got != "" {
			t.Errorf("不应读取 %q", path)
		}
	}
	if runtime.GOOS != "windows" {
		return
	}
	got, missing := ReadCSVMetadata(file)
	if got != "" || missing == nil {
		t.Fatal("不可将 CSV 正文当作水印")
	}
	for _, invalid := range []string{"", "bad", metadataStamp + "\n", strings.Repeat("x", 5000) + metadataStamp} {
		if err := os.WriteFile(file+csvMetadataSuffix, []byte(invalid), 0600); err != nil {
			t.Skipf("测试卷不支持 NTFS 附属流，%v", err)
		}
		if !errors.Is(missing, os.ErrNotExist) {
			t.Fatal("文件没有水印时应明确报告不存在", missing)
		}
		if got, err := ReadCSVMetadata(file); err == nil || got != "" {
			t.Fatal("不应显示无效或过大的附属水印")
		}
	}
}
