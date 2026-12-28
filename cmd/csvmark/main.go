// Command csvmark 在本机核对 Archery Desktop CSV 的姓名、账号和时间水印。
package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	fileexport "archery-desktop/internal/export"
)

// 只拆掉复制路径或拖放时的外层引号，不解释命令、参数或变量。
func inputPath(name string) string {
	name = strings.TrimSpace(strings.TrimPrefix(name, "\uFEFF"))
	if strings.HasPrefix(name, "& '") || strings.HasPrefix(name, "& \"") {
		name = strings.TrimSpace(name[1:])
	}
	if len(name) >= 2 && name[0] == name[len(name)-1] {
		switch name[0] {
		case '"':
			return name[1 : len(name)-1]
		case '\'':
			return strings.ReplaceAll(name[1:len(name)-1], "''", "'")
		}
	}
	return name
}

func describe(body string, bodyErr error, meta string, metaErr error) string {
	bodyNote, metaNote := "已读到完整水印", "已读到完整水印"
	if bodyErr != nil {
		bodyNote = bodyErr.Error()
	}
	switch {
	case errors.Is(metaErr, os.ErrNotExist):
		metaNote = "未找到附加水印，可能未写入或已丢失"
	case metaErr != nil:
		metaNote = metaErr.Error()
	}
	detail := "\n\nCSV 正文    " + bodyNote + "\n文件附加信息    " + metaNote
	switch {
	case bodyErr == nil && metaErr == nil && body != meta:
		return "两处水印不一致，无法确认，请核对导出原件。" + detail
	case bodyErr == nil:
		return "已读取水印\n" + body + detail
	case metaErr == nil:
		return "已从本机文件附加信息读取水印\n" + meta + detail +
			"\n请保留原件。只传输 CSV 正文时，这条附加水印不会随文件传递。"
	default:
		return "未能读取完整水印。" + detail +
			"\n\n请在“导出任务”中核对水印提示，并从导出目录选择未经另存的原件。"
	}
}

func inspect(name string) string {
	path, err := filepath.Abs(inputPath(name))
	if err != nil || !strings.EqualFold(filepath.Ext(path), ".csv") || strings.HasPrefix(path, "\\\\") {
		return "请选择本地 CSV 文件。"
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "找不到指定的普通 CSV 文件。"
	}
	f, err := os.Open(path)
	if err != nil {
		return "无法打开 CSV 文件。"
	}
	defer f.Close()
	body, bodyErr := fileexport.ReadCSVWatermark(f)
	meta, metaErr := fileexport.ReadCSVMetadata(path)
	return describe(body, bodyErr, meta, metaErr)
}

func main() {
	input := bufio.NewReader(os.Stdin)
	fmt.Println("Archery Desktop  ·  CSV 隐形水印查看器")
	fmt.Println("本机只读检查。用表格软件打开 CSV 时，隐形水印不会显示在单元格中。")
	fmt.Println()
	switch len(os.Args) {
	case 1:
		fmt.Println("请拖入一个 CSV 文件或输入完整路径，然后按回车。")
		path, _ := input.ReadString('\n')
		fmt.Println(inspect(path))
	case 2:
		fmt.Println(inspect(os.Args[1]))
	default:
		fmt.Println("一次只能查看一个 CSV 文件。")
	}
	fmt.Println("水印可编辑或移除，仅供核对，不能证明文件来源。")
	if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
		fmt.Println("按回车退出。")
		_, _ = input.ReadString('\n')
	}
}
