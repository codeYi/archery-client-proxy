package config

import (
	"bytes"
	"os"
	"reflect"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestMCPPreferences(t *testing.T) {
	s := preferenceStore(t)
	v, err := s.LoadMCP()
	if err != nil || !reflect.DeepEqual(v, DefaultMCP()) {
		t.Fatal(v, err)
	}
	v.Scopes = []MCPScope{{Instance: "prod:example", Database: "example-db", Tables: []string{"products"}, Environment: "TEST"}}
	if s.SaveMCP(v) == nil {
		t.Fatal("生产标签未拦截")
	}
	v.Scopes[0].Environment = "PROD"
	v.Rules = "example-private-rules"
	if err := s.SaveMCP(v); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LoadMCP(); err != nil || !reflect.DeepEqual(got, v) {
		t.Fatal(got, err)
	}
	before := readLocal(t, s.mcpFile())
	if bytes.Contains(before, []byte(v.Rules)) {
		t.Fatal("规范以明文保存")
	}
	if err := keyring.Delete(service, s.profile); err != nil {
		t.Fatal(err)
	}
	if s.Save(nil) == nil {
		t.Fatal("不可替换已有配置的密钥")
	}
	if err := os.WriteFile(s.mcpFile(), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if s.SaveMCP(v) == nil || string(readLocal(t, s.mcpFile())) != "broken" {
		t.Fatal("不可覆盖损坏配置")
	}
}
