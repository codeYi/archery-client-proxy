package mcpbridge

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

func TestIdentityAndInvalidConfiguration(t *testing.T) {
	for _, key := range []string{"invalid", "not-a-client-key", "***"} {
		if _, err := NewClient(key); err == nil {
			t.Fatal("不可将无效的密钥降级为匿名配对")
		}
	}
	encoded, id := GenerateKey()
	c, err := NewClient(encoded)
	if err != nil || fingerprint(c.key) != id || len(id) != 64 {
		t.Fatal("客户端身份不一致")
	}
	defer c.Close()
	if _, err = c.Call(t.Context(), "list_instances", json.RawMessage("{}")); err == nil || !strings.Contains(err.Error(), "POLICY_REQUIRED") {
		t.Fatal(err)
	}
}

func TestBridgeCancellationAndIdle(t *testing.T) {
	for _, tc := range []string{"cancel", "idle", "oversize"} {
		t.Run(tc, func(t *testing.T) {
			server, conn := net.Pipe()
			defer conn.Close()
			c, _ := NewClient("")
			c.conn, c.reader = conn, scanner(conn, maxReply)
			defer c.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			started, done := make(chan struct{}), make(chan struct{})
			idle := time.Minute
			if tc == "idle" {
				idle = 20 * time.Millisecond
			}
			go func() {
				defer close(done)
				Serve(ctx, server, scanner(server, maxRequest), idle, func(ctx context.Context, req Request) (any, error) {
					close(started)
					if tc == "oversize" {
						return strings.Repeat("x", maxReply), nil
					}
					<-ctx.Done()
					return nil, ctx.Err()
				})
			}()
			if tc != "idle" {
				reqCtx, stop := context.WithCancel(ctx)
				defer stop()
				response := make(chan error, 1)
				go func() { _, e := c.Call(reqCtx, "agent_readme", json.RawMessage("{}")); response <- e }()
				select {
				case <-started:
				case <-ctx.Done():
					t.Fatal("助手未连接")
				}
				if tc == "cancel" {
					stop()
				}
				select {
				case err := <-response:
					if err == nil {
						t.Fatal("不应收到结果")
					}
					if tc == "oversize" && !strings.Contains(err.Error(), "RESULT_TOO_LARGE") {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal("请求未及时结束")
				}
				c.Close()
			}
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("未退出监听")
			}
		})
	}
}
