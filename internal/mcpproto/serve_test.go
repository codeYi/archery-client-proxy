package mcpproto

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const hello = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"test","version":"1"},"capabilities":{}}}`
const initializedNotice = `{"jsonrpc":"2.0","method":"notifications/initialized"}`

type received struct {
	ID      json.RawMessage `json:"id"`
	Version string          `json:"jsonrpc"`
	Result  struct {
		Protocol   string                         `json:"protocolVersion"`
		Server     struct{ Name, Version string } `json:"serverInfo"`
		Tools      []tool                         `json:"tools"`
		Content    []struct{ Type, Text string }  `json:"content"`
		Structured json.RawMessage                `json:"structuredContent"`
		IsError    bool                           `json:"isError"`
	} `json:"result"`
	Error *rpcError `json:"error"`
}

func exchange(t *testing.T, call func(context.Context, string, json.RawMessage) (any, error), lines ...string) []received {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var out bytes.Buffer
	if err := Serve(ctx, strings.NewReader(strings.Join(lines, "\n")), &out, "test", call); err != nil {
		t.Fatal(err)
	}
	var replies []received
	for line := range strings.Lines(out.String()) {
		var got received
		if err := json.Unmarshal([]byte(line), &got); err != nil || got.Version != "2.0" {
			t.Fatalf("非 JSON-RPC 帧 %v %s", err, line)
		}
		replies = append(replies, got)
	}
	return replies
}

func TestInitializeAndList(t *testing.T) {
	replies := exchange(t, nil, hello, initializedNotice, `{"jsonrpc":"2.0","id":"catalog","method":"tools/list"}`)
	if len(replies) != 2 {
		t.Fatal(len(replies))
	}
	init := replies[0].Result
	if init.Protocol != "2025-06-18" || init.Server.Name != "archery-desktop" || init.Server.Version != "test" {
		t.Fatal(init)
	}
	catalog := replies[1]
	if string(catalog.ID) != `"catalog"` || len(catalog.Result.Tools) != 16 {
		t.Fatal(catalog.ID, len(catalog.Result.Tools))
	}
	for _, tool := range catalog.Result.Tools {
		if tool.Description == "" || tool.Input["type"] != "object" || tool.Input["additionalProperties"] != false || !tool.Annotations["readOnlyHint"] {
			t.Fatalf("发现信息不完整 %s", tool.Name)
		}
	}
}

func TestToolResult(t *testing.T) {
	replies := exchange(t, func(ctx context.Context, name string, args json.RawMessage) (any, error) {
		if name == "agent_readme" && string(args) == "{}" {
			return nil, errors.New("PAIRING_REQUIRED 123456")
		}
		if name != "list_instances" || string(args) != `{"policy_ref":"foo"}` {
			t.Errorf("意外工具 %s %s", name, args)
		}
		return map[string]int64{"id": 9223372036854775807}, nil
	}, hello, initializedNotice,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"agent_readme"}}`,
		`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"list_instances","arguments":{"policy_ref":"foo"}}}`)
	if len(replies) != 3 {
		t.Fatal(replies)
	}
	for _, r := range replies[1:] {
		if r.Error != nil || len(r.Result.Content) != 1 || r.Result.Content[0].Type != "text" {
			t.Fatal(r)
		}
		text := r.Result.Content[0].Text
		switch string(r.ID) {
		case "1":
			if !r.Result.IsError || text != "PAIRING_REQUIRED 123456" || r.Result.Structured != nil {
				t.Fatal(r)
			}
		case `"1"`:
			if r.Result.IsError || text != `{"id":9223372036854775807}` || string(r.Result.Structured) != text {
				t.Fatal(r)
			}
		default:
			t.Fatal(r)
		}
	}
}

func TestProtocolErrors(t *testing.T) {
	lines := []string{`{`, `[]`, `{"jsonrpc":"2.0","id":null,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, hello, hello,
		`{"jsonrpc":"2.0","id":2,"method":"other"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_tables","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"write_sql","arguments":{}}}`,
		`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"agent_readme"}}`}
	want := []int{-32700, -32600, -32600, -32002, 0, -32602, -32601, -32602, -32602}
	replies := exchange(t, nil, lines...)
	if len(replies) != len(want) {
		t.Fatal(replies)
	}
	for i, r := range replies {
		if r.Error == nil && want[i] != 0 || r.Error != nil && r.Error.Code != want[i] {
			t.Errorf("第 %d 个响应 %v", i, r.Error)
		}
	}
	if err := Serve(t.Context(), strings.NewReader(strings.Repeat("x", maxFrame+1)), &bytes.Buffer{}, "test", nil); err == nil {
		t.Fatal("未限制消息大小")
	}
}

func TestWaitDoesNotBlockCancellation(t *testing.T) {
	replies := exchange(t, func(ctx context.Context, name string, args json.RawMessage) (any, error) {
		if name != "wait_for_pairing" {
			t.Error(name)
		}
		<-ctx.Done()
		if ctx.Err() != context.Canceled {
			t.Error(ctx.Err())
		}
		return nil, ctx.Err()
	}, hello,
		`{"jsonrpc":"2.0","id":"wait","method":"tools/call","params":{"name":"wait_for_pairing"}}`,
		`{"jsonrpc":"2.0","id":9,"method":"ping"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"\u0077ait"}}`)
	if len(replies) != 2 || string(replies[1].ID) != "9" || replies[1].Error != nil {
		t.Fatal(replies)
	}
}

func TestPendingLimit(t *testing.T) {
	lines := []string{hello}
	for i := 1; i <= maxPending+1; i++ {
		lines = append(lines, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"agent_readme"}}`, i))
	}
	for i := 1; i <= maxPending; i++ {
		lines = append(lines, fmt.Sprintf(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":%d}}`, i))
	}
	replies := exchange(t, func(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, lines...)
	if len(replies) != 2 || replies[1].Error == nil || replies[1].Error.Code != -32000 {
		t.Fatal(replies)
	}
}
