//go:build !windows

package desktop

import (
	"errors"
	"os/exec"
	"runtime"
)

func openFolder(dir string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("该系统不支持打开文件夹")
	}
	return exec.Command("/usr/bin/open", dir).Run()
}
