package config

import (
	"bytes"
	"github.com/zalando/go-keyring"
	"os"
	"testing"
)

func TestEncryptedAndIsolated(t *testing.T) {
	keyring.MockInit()
	s := New("https://test.invalid", "user")
	s.dir = t.TempDir()
	item := Favorite{Alias: "示例", SQL: "select 'sensitive'"}
	if e := s.Save([]Favorite{item}); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(s.file())
	if e != nil || bytes.Contains(b, []byte("sensitive")) {
		t.Fatal("收藏泄漏")
	}
	got, e := s.Load()
	if e != nil || len(got) != 1 || got[0] != item {
		t.Fatal(e)
	}
	other := New("https://test.invalid", "other")
	other.dir = s.dir
	if r, e := other.Load(); e != nil || len(r) != 0 {
		t.Fatal("账号未隔离")
	}
	b[0] ^= 1
	if e := os.WriteFile(s.file(), b, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Load(); e == nil {
		t.Fatal("应拒绝损坏的收藏")
	}
	if s.Save(nil) == nil {
		t.Fatal("不可覆盖损坏的收藏")
	}
}
