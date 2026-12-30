//go:build !windows

package mcpbridge

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

// 保持路径短以兼容 macOS 的 sockaddr_un。拒绝符号链接、共享目录和其他用户的目录。
func endpoint(create bool) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "", os.ErrPermission
	}
	dir := filepath.Join(home, ".archery-desktop")
	if create {
		if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode().Perm()&0077 != 0 || int(stat.Uid) != os.Geteuid() {
		return "", os.ErrPermission
	}
	return filepath.Join(dir, "mcp-v1.sock"), nil
}

func Listen() (net.Listener, error) {
	path, err := endpoint(true)
	if err != nil {
		return nil, err
	}
	// 崩溃遗留的 socket 可以清理，绝不覆盖普通文件或正在服务的端点。
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
		probe, e := net.DialTimeout("unix", path, handshakeTimeout)
		if e == nil {
			probe.Close()
			return nil, os.ErrExist
		}
		if errors.Is(e, syscall.ECONNREFUSED) {
			if now, e := os.Lstat(path); e == nil && os.SameFile(info, now) {
				if e = os.Remove(path); e != nil {
					return nil, e
				}
			}
		}
	}
	return net.Listen("unix", path)
}

func dial(ctx context.Context) (net.Conn, error) {
	path, err := endpoint(false)
	if err != nil {
		return nil, err
	}
	c, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err == nil && !localPeer(c) {
		c.Close()
		return nil, os.ErrPermission
	}
	return c, err
}

func localPeer(conn net.Conn) bool {
	raw, err := conn.(*net.UnixConn).SyscallConn()
	if err != nil {
		return false
	}
	ok := false
	err = raw.Control(func(fd uintptr) { ok = sameUser(int(fd)) })
	return err == nil && ok
}
