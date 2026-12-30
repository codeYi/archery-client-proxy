package mcpproto

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"
	"unicode/utf8"
)

const instructions = "先用 agent_readme 获取规则和 policy_ref。遇 PAIRING_REQUIRED 请向用户展示配对码，在同一连接调用一次 wait_for_pairing，用户确认后重读规则。独立任务各用随机 session_id。遇 POLICY_REQUIRED 在原目标重读，不自动重放查询。仅查用户指定环境与已授权表，生产须先确认完整实例名。不可写入或导出。"

type message struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func rpcFailure(id json.RawMessage, code int, message string) *response {
	return &response{ID: id, Error: &rpcError{code, message}}
}

// 规范化字符串 ID 的转义形式，同时区分数字与字符串。
func requestKey(id json.RawMessage) string {
	if len(id) == 0 {
		return ""
	}
	if id[0] == '"' {
		var name string
		if json.Unmarshal(id, &name) == nil {
			return "s" + name
		}
	}
	if _, err := strconv.ParseInt(string(id), 10, 64); err == nil {
		return string(id)
	}
	return ""
}

func initialized(version, protocol string) any {
	switch protocol {
	case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
	default:
		protocol = "2025-06-18"
	}
	return map[string]any{
		"serverInfo":      map[string]string{"name": "archery-desktop", "version": version},
		"protocolVersion": protocol,
		"capabilities":    map[string]any{"tools": map[string]bool{"listChanged": false}},
		"instructions":    instructions,
	}
}

func toolResult(value any, err error) any {
	if err == nil {
		var raw []byte
		raw, err = json.Marshal(value)
		if err == nil {
			result := map[string]any{"content": []map[string]string{{"type": "text", "text": string(raw)}}}
			if len(raw) > 0 && raw[0] == '{' {
				result["structuredContent"] = json.RawMessage(raw)
			}
			return result
		}
		err = errors.New("无法序列化工具响应")
	}
	return map[string]any{"isError": true, "content": []map[string]string{{"type": "text", "text": err.Error()}}}
}

type frame struct {
	line []byte
	err  error
}

func readFrames(ctx context.Context, in io.Reader, frames chan<- frame) {
	defer close(frames)
	scan := bufio.NewScanner(in)
	scan.Buffer(make([]byte, 4096), maxFrame)
	for scan.Scan() {
		select {
		case frames <- frame{line: []byte(scan.Text())}:
		case <-ctx.Done():
			return
		}
	}
	if err := scan.Err(); err != nil {
		select {
		case frames <- frame{err: err}:
		case <-ctx.Done():
		}
	}
}

const maxPending = 8

type session struct {
	version string
	ready   bool
	call    func(context.Context, string, json.RawMessage) (any, error)
	pending map[string]context.CancelFunc
	done    chan *response
}

// Serve 每行收发一个 JSON-RPC 消息。工具在独立 goroutine 等待桌面响应，
// 主循环仍能接收取消通知和 ping，且只有主循环向 stdout 写入。
func Serve(ctx context.Context, in io.Reader, out io.Writer, version string, call func(context.Context, string, json.RawMessage) (any, error)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	frames := make(chan frame)
	go readFrames(ctx, in, frames)
	encoder := json.NewEncoder(out)
	s := session{version: version, call: call, pending: make(map[string]context.CancelFunc), done: make(chan *response, maxPending)}
	for frames != nil || len(s.pending) > 0 {
		var reply *response
		select {
		case <-ctx.Done():
			return ctx.Err()
		case reply = <-s.done:
			key := requestKey(reply.ID)
			cancel := s.pending[key]
			delete(s.pending, key)
			if cancel == nil {
				continue // 已取消的调用不再回复
			}
			cancel()
		case f, ok := <-frames:
			if !ok {
				frames = nil
				continue
			}
			if f.err != nil {
				return f.err
			}
			reply = s.handle(ctx, f.line)
			if reply == nil {
				continue
			}
		}
		reply.Version = "2.0"
		if err := encoder.Encode(reply); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) handle(ctx context.Context, line []byte) *response {
	if !utf8.Valid(line) || !json.Valid(line) {
		return rpcFailure(nil, -32700, "无法解析 JSON")
	}
	var req message
	if json.Unmarshal(line, &req) != nil || req.Version != "2.0" || req.Method == "" {
		return rpcFailure(nil, -32600, "无效的 JSON-RPC 请求")
	}
	if req.ID == nil {
		if req.Method == "notifications/cancelled" {
			var p struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			if json.Unmarshal(req.Params, &p) == nil {
				key := requestKey(p.RequestID)
				if cancel := s.pending[key]; cancel != nil {
					cancel()
					s.pending[key] = nil
				}
			}
		}
		return nil
	}
	key := requestKey(req.ID)
	if key == "" {
		return rpcFailure(nil, -32600, "无效的请求编号")
	}
	if _, exists := s.pending[key]; exists {
		return rpcFailure(req.ID, -32600, "请求编号重复")
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if s.ready || json.Unmarshal(req.Params, &p) != nil || p.ProtocolVersion == "" {
			return rpcFailure(req.ID, -32602, "请为此连接初始化一次，并提供协议版本")
		}
		s.ready = true
		return &response{ID: req.ID, Result: initialized(s.version, p.ProtocolVersion)}
	case "ping":
		return &response{ID: req.ID, Result: struct{}{}}
	case "tools/list", "tools/call":
		if !s.ready {
			return rpcFailure(req.ID, -32002, "请先完成初始化")
		}
		if req.Method == "tools/list" {
			return &response{ID: req.ID, Result: map[string]any{"tools": tools}}
		}
		return s.start(ctx, key, req)
	default:
		return rpcFailure(req.ID, -32601, "不支持该方法")
	}
}

func (s *session) start(ctx context.Context, key string, req message) *response {
	var p struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"arguments"`
	}
	if json.Unmarshal(req.Params, &p) != nil {
		return rpcFailure(req.ID, -32602, "请提供工具名与参数")
	}
	if p.Args == nil {
		p.Args = json.RawMessage("{}")
	}
	if err := Validate(p.Name, p.Args); err != nil {
		return rpcFailure(req.ID, -32602, err.Error())
	}
	if len(s.pending) >= maxPending {
		return rpcFailure(req.ID, -32000, "等待中的调用过多")
	}
	callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	s.pending[key] = cancel
	go func() {
		value, err := s.call(callCtx, p.Name, p.Args)
		if callCtx.Err() != nil {
			err = callCtx.Err()
		}
		s.done <- &response{ID: req.ID, Result: toolResult(value, err)}
	}()
	return nil
}
