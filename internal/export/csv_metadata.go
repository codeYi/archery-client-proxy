package export

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	csvMetadataSuffix = ":Archery.Watermark"
	maxCSVMetadata    = 255 + 1 + len(time.DateTime)
)

// 水印仅为可编辑的单行 UTF-8 文本，不能用来验证文件来源。
func parseCSVStamp(stamp string) (string, time.Time, bool) {
	sep := len(stamp) - len(time.DateTime) - 1
	if sep < 1 || len(stamp) > maxCSVMetadata || stamp[sep] != ' ' || !utf8.ValidString(stamp) {
		return "", time.Time{}, false
	}
	account, date := stamp[:sep], stamp[sep+1:]
	if strings.TrimSpace(account) != account {
		return "", time.Time{}, false
	}
	for _, r := range account {
		if !unicode.IsPrint(r) {
			return "", time.Time{}, false
		}
	}
	at, err := time.Parse(time.DateTime, date)
	if err != nil || at.Format(time.DateTime) != date || at.Unix() < 0 || at.Unix() > 1<<32-1 {
		return "", time.Time{}, false
	}
	return account, at, true
}

// 只接受普通盘符绝对路径，拒绝 UNC、设备名、已有的流名、符号链接和目录联接。
// 其他平台必须在任何涉及冒号的文件操作之前返回。
func localCSVFile(path string) bool {
	if runtime.GOOS != "windows" || !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 {
		return false
	}
	path = filepath.FromSlash(path)
	if len(path) <= 3 || filepath.Clean(path) != path || !filepath.IsLocal(path[3:]) {
		return false
	}
	for i := 3; i < len(path); i++ {
		if os.IsPathSeparator(path[i]) {
			dir, err := os.Lstat(path[:i])
			if err != nil || !dir.IsDir() || dir.Mode()&os.ModeSymlink != 0 {
				return false
			}
		}
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// 附属流与 CSV 正文必须指向同一个文件。用已打开的句柄检查，避免把旁路文件当成附属流。
func sameCSVFile(data os.FileInfo, stream *os.File) bool {
	meta, err := stream.Stat()
	return err == nil && meta.Mode().IsRegular() && os.SameFile(data, meta)
}

// 在临时 CSV 改名前创建固定名称的附属流。失败时不改动正文，也不尝试另存文件。
func saveCSVMetadata(dst io.Writer, stamp string) bool {
	base, ok := dst.(*os.File)
	if !ok || base == nil || !localCSVFile(base.Name()) {
		return false
	}
	if _, _, valid := parseCSVStamp(stamp); !valid {
		return false
	}
	data, err := base.Stat()
	if err != nil || !data.Mode().IsRegular() {
		return false
	}
	path := base.Name() + csvMetadataSuffix
	stream, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return false
	}
	if !sameCSVFile(data, stream) {
		stream.Close()
		_ = os.Remove(path)
		return false
	}
	_, err = stream.WriteString(stamp)
	if err == nil {
		err = stream.Sync()
	}
	if closeErr := stream.Close(); err != nil || closeErr != nil {
		_ = os.Remove(path)
		return false
	}
	return true
}

// ReadCSVMetadata 只读取所选 CSV 的固定附属流，不读取或解析 CSV 正文。
func ReadCSVMetadata(path string) (string, error) {
	if runtime.GOOS != "windows" {
		return "", errors.New("仅 Windows 支持读取 CSV 附属水印")
	}
	if !strings.EqualFold(filepath.Ext(path), ".csv") || !localCSVFile(path) {
		return "", errors.New("请选择本地普通 CSV 文件")
	}
	base, err := os.Open(path)
	if err != nil {
		return "", errors.New("无法打开所选 CSV 文件")
	}
	defer base.Close()
	data, err := base.Stat()
	if err != nil || !data.Mode().IsRegular() {
		return "", errors.New("请选择本地普通 CSV 文件")
	}
	stream, err := os.Open(path + csvMetadataSuffix)
	if errors.Is(err, os.ErrNotExist) {
		return "", os.ErrNotExist
	}
	if err != nil {
		return "", errors.New("无法读取 CSV 附属水印")
	}
	defer stream.Close()
	if !sameCSVFile(data, stream) {
		return "", errors.New("无法确认水印属于所选文件")
	}
	b, err := io.ReadAll(io.LimitReader(stream, int64(maxCSVMetadata)+1))
	stamp := string(b)
	if _, _, valid := parseCSVStamp(stamp); err != nil || !valid {
		return "", errors.New("CSV 附属水印格式无效")
	}
	return stamp, nil
}
