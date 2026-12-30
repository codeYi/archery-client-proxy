//go:build darwin || linux

package mcpbridge

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateEndpoint(t *testing.T) {
	home, err := os.MkdirTemp("/tmp", "archery-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	t.Setenv("HOME", home)
	path, err := endpoint(true)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	if err = os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err = endpoint(true); err == nil {
		t.Fatal("共享目录不可用作本机服务端点")
	}
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	l, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if second, e := Listen(); e == nil {
		second.Close()
		t.Fatal("不可覆盖活动监听")
	}
	l.Close()
	if err = os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if l, e := Listen(); e == nil {
		l.Close()
		t.Fatal("不可覆盖普通文件")
	}
	if data, e := os.ReadFile(path); e != nil || string(data) != "keep" {
		t.Fatal("原文件被改动")
	}
}
