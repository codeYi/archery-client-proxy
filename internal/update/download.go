package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var errHash = errors.New("更新包校验失败，请重新检查版本")

// 只匹配完整的附件名，拒绝同名、多义或缺失的校验项。
func (r Result) checksum(data []byte) (string, error) {
	var hash string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[1] != r.File {
			continue
		}
		if hash != "" || len(fields[0]) != sha256.Size*2 {
			return "", errHash
		}
		if _, err := hex.DecodeString(fields[0]); err != nil {
			return "", errHash
		}
		hash = strings.ToLower(fields[0])
	}
	if hash == "" || (r.digest != "" && r.digest != "sha256:"+hash) {
		return "", errHash
	}
	return hash, nil
}

// Download 的来源固定为刚刚检查过的 GitHub 仓库、正式标签与平台附件。
// 校验通过后才在用户选择的目录发布可见文件，绝不覆盖已有文件。
func (r Result) Download(ctx context.Context, dir string) (string, error) {
	return r.DownloadWithProgress(ctx, dir, nil)
}

func (r Result) DownloadWithProgress(ctx context.Context, dir string, notify func(Progress)) (string, error) {
	if !r.Ready || r.repository == "" || r.File == "" || r.Size <= 0 {
		return "", errors.New("请先检查可用更新")
	}
	base := "https://github.com/" + r.repository + "/releases/download/" + r.Tag + "/"
	progress := &reporter{notify: notify}
	progress.report("checksum", 0)
	var data []byte
	err := retry(ctx, progress, func() error {
		check, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		var err error
		data, err = read(check, base+"SHA256SUMS", 16<<10)
		return err
	})
	if err != nil {
		return "", err
	}
	expected, err := r.checksum(data)
	if err != nil {
		return "", err
	}
	ext := filepath.Ext(r.File)
	name := strings.TrimSuffix(r.File, ext) + "-" + r.Tag + ext
	dest := filepath.Join(dir, name)
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return "", errors.New("目标文件已存在或无法访问，请选择其他文件夹")
	}
	tmp, err := os.CreateTemp(dir, ".archery-update-*.part")
	if err != nil {
		return "", errors.New("无法写入所选目录")
	}
	defer os.Remove(tmp.Name())
	err = downloadFile(ctx, base+r.File, tmp, r.Size, progress)
	if err == nil {
		progress.report("verifying", 0)
		hash := sha256.New()
		n, readErr := io.Copy(hash, io.NewSectionReader(tmp, 0, r.Size+1))
		if readErr != nil {
			err = errors.New("无法读取更新包，请检查磁盘")
		}
		if err == nil && (n != r.Size || hex.EncodeToString(hash.Sum(nil)) != expected) {
			err = errHash
		}
	}
	closeErr := tmp.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", errDisk
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err := os.Link(tmp.Name(), dest); err != nil {
		return "", fmt.Errorf("无法保存 %s，请换用本地磁盘上的空文件夹", name)
	}
	return dest, nil
}
