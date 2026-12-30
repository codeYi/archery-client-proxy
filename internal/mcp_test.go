package desktop

import (
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"archery-desktop/internal/config"
	"archery-desktop/internal/mcpbridge"
	"archery-desktop/internal/model"
)

func demoMCP(t *testing.T) (*App, *controlled) {
	t.Helper()
	if runtime.GOOS != "windows" {
		// 缩短 macOS Unix socket 路径，且不接触用户自己的监听端点。
		home, err := os.MkdirTemp("/tmp", "archery-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(home) })
		t.Setenv("HOME", home)
	}
	a, source := setup(t)
	initial, err := a.MCPStatus()
	if err != nil || initial.Enabled || len(initial.Settings.Scopes) != 0 {
		t.Fatal(initial, err)
	}
	if _, err := a.SetMCPEnabled(true); err == nil {
		t.Fatal("空范围不可启用")
	}
	settings := initial.Settings
	settings.MaxRows = 3
	settings.Scopes = []config.MCPScope{{Instance: orderQuery.Instance, Database: orderQuery.Database, Environment: "TEST", Tables: []string{"orders", "refunds"}}}
	if _, err := a.SaveMCPSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetMCPEnabled(true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveMCPSettings(initial.Settings); err == nil {
		t.Fatal("运行中不可换范围")
	}
	return a, source
}

func assistant(t *testing.T, key string) *mcpbridge.Client {
	t.Helper()
	client, err := mcpbridge.NewClient(key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

func invoke(t *testing.T, client *mcpbridge.Client, name string, args map[string]any, wantError string) map[string]any {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	value, err := client.Call(t.Context(), name, raw)
	if wantError != "" {
		if err == nil || !strings.Contains(err.Error(), wantError) {
			t.Fatalf("%s 期望 %s，得到 %v", name, wantError, err)
		}
		return nil
	}
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return value.(map[string]any)
}

func pair(t *testing.T, a *App, client *mcpbridge.Client, fingerprint string) string {
	t.Helper()
	_, err := client.Call(t.Context(), "agent_readme", json.RawMessage("{}"))
	if err == nil || !strings.HasPrefix(err.Error(), "PAIRING_REQUIRED") {
		t.Fatal(err)
	}
	st, e := a.MCPStatus()
	if e != nil || len(st.Clients) != 1 {
		t.Fatal(st, e)
	}
	p := st.Clients[0]
	if p.Paired || len(p.Code) != 6 || !strings.Contains(err.Error(), p.Code) || p.Fingerprint != fingerprint {
		t.Fatal("配对数据不符")
	}
	invoke(t, client, "list_instances", map[string]any{"policy_ref": "invalid"}, "POLICY_REQUIRED")
	action := "trust"
	if fingerprint == "" {
		if _, err := a.DecideMCPClient(p.ID, "trust"); err == nil {
			t.Fatal("不可信任匿名连接")
		}
		action = "allow"
	}
	waited := make(chan error, 1)
	go func() {
		_, err := client.Call(t.Context(), "wait_for_pairing", json.RawMessage("{}"))
		waited <- err
	}()
	if _, err := a.DecideMCPClient(p.ID, action); err != nil {
		t.Fatal(err)
	}
	if err := <-waited; err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func TestMCPReadOnlySession(t *testing.T) {
	a, source := demoMCP(t)
	client := assistant(t, "")
	id := pair(t, a, client, "")
	args := map[string]any{"session_id": "task-one", "environment": "TEST"}
	info := invoke(t, client, "agent_readme", args, "")
	if info["target_instance"] != orderQuery.Instance || info["rules"] == nil {
		t.Fatal("未绑定唯一测试实例")
	}
	scope := info["scopes"].([]any)[0].(map[string]any)
	if scope["pending_count"] != float64(1) || len(scope["verified_tables"].([]any)) != 1 {
		t.Fatal(scope)
	}
	query := map[string]any{"policy_ref": info["policy_ref"], "instance": orderQuery.Instance, "database": "commerce", "sql": "SELECT order_id, amount FROM orders WHERE amount >= 100"}
	invoke(t, client, "validate_sql", query, "")
	if source.calls.Load() != 0 {
		t.Fatal("校验阶段运行了 SQL")
	}
	rows := invoke(t, client, "query_sql", query, "")["rows"].([]any)
	if len(rows) != 3 || source.calls.Load() != 1 {
		t.Fatal(rows)
	}
	query["sql"] = "DELETE FROM orders WHERE order_id=1"
	invoke(t, client, "query_sql", query, "SELECT")
	query["sql"] = "SELECT amount FROM refunds WHERE amount > 0"
	invoke(t, client, "query_sql", query, "SELECT")
	other := invoke(t, client, "agent_readme", map[string]any{"session_id": "task-two", "environment": "TEST"}, "")
	args["known_rules_digest"] = info["rules_digest"]
	changed := invoke(t, client, "agent_readme", args, "")
	if changed["rules"] != nil || info["policy_ref"] == changed["policy_ref"] {
		t.Fatal("策略未刷新")
	}
	invoke(t, client, "query_sql", query, "POLICY_REQUIRED")
	invoke(t, client, "list_instances", map[string]any{"policy_ref": other["policy_ref"]}, "")
	if source.calls.Load() != 1 {
		t.Fatal("拒绝的请求触发了额外查询")
	}
	state, err := a.DecideMCPClient(id, "disconnect")
	if err != nil || len(state.Clients) != 0 {
		t.Fatal(err)
	}
	log, _ := json.Marshal(state.Logs)
	if strings.Contains(string(log), "SELECT") || strings.Contains(string(log), info["policy_ref"].(string)) {
		t.Fatal("日志包含敏感参数")
	}
	invoke(t, client, "list_instances", map[string]any{"policy_ref": other["policy_ref"]}, "CONNECTION_CLOSED")
}

func TestMCPTrustAndStop(t *testing.T) {
	a, _ := demoMCP(t)
	key, id := mcpbridge.GenerateKey()
	first := assistant(t, key)
	pair(t, a, first, id)
	initial := invoke(t, first, "agent_readme", nil, "")
	second := assistant(t, key)
	invoke(t, second, "agent_readme", nil, "")
	invoke(t, second, "list_instances", map[string]any{"policy_ref": initial["policy_ref"]}, "POLICY_REQUIRED")
	if _, err := a.SetMCPEnabled(false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetMCPEnabled(true); err != nil {
		t.Fatal(err)
	}
	third := assistant(t, key)
	invoke(t, third, "agent_readme", nil, "PAIRING_REQUIRED")
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.MCPStatus(); !errors.Is(err, model.ErrExpired) {
		t.Fatal(err)
	}
	invoke(t, third, "agent_readme", nil, "CONNECTION_CLOSED")
}

func TestMCPRevokeInFlight(t *testing.T) {
	a, source := demoMCP(t)
	source.entered = make(chan struct{})
	c := assistant(t, "")
	id := pair(t, a, c, "")
	ref := invoke(t, c, "agent_readme", map[string]any{"environment": "TEST"}, "")["policy_ref"]
	raw, _ := json.Marshal(map[string]any{"instance": orderQuery.Instance, "database": orderQuery.Database, "sql": orderQuery.SQL, "policy_ref": ref})
	done := make(chan error, 1)
	go func() { _, err := c.Call(t.Context(), "query_sql", raw); done <- err }()
	select {
	case <-source.entered:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(3 * time.Second):
		t.Fatal("未发起查询")
	}
	if _, err := a.DecideMCPClient(id, "disconnect"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("断开后仍返回了结果")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("未取消查询")
	}
}

func TestMCPBindingAndExpiry(t *testing.T) {
	p := mcpPeer{policies: map[string]mcpPolicy{}}
	scopes := []mcpAccess{{Instance: "prod-a", Environment: "PROD"}}
	if _, err := p.readme(config.DefaultMCP(), mcpArgs{Target: "prod-a"}, scopes); err == nil {
		t.Fatal("生产缺少环境确认")
	}
	if _, err := p.readme(config.DefaultMCP(), mcpArgs{Environment: "PROD", Target: "prod-a"}, scopes); err != nil {
		t.Fatal(err)
	}
	policy := p.policies[""]
	if policy.target != "prod-a" {
		t.Fatal("生产实例未绑定")
	}
	policy.expires = time.Now().Add(-time.Minute)
	p.policies[""] = policy
	if _, ok := p.policy(policy.ref); ok {
		t.Fatal("令牌已过期")
	}
	scopes = []mcpAccess{{Instance: "test-one", Environment: "TEST"}, {Instance: "test-two", Environment: "TEST"}}
	if _, err := p.readme(config.DefaultMCP(), mcpArgs{Environment: "TEST"}, scopes); err != nil || p.policies[""].target != "" {
		t.Fatal("测试实例不唯一时不可自动绑定")
	}
}
