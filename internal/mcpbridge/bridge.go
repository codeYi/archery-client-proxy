// Package mcpbridge 连接 stdio 助手和当前系统用户的桌面进程。连接即配对边界。
package mcpbridge

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"time"
)

const (
	handshakeTimeout = 3 * time.Second
	maxRequest       = 256 << 10
	maxReply         = 2 << 20
	challengePrefix  = "ArcheryDesktop/mcp/v1/"
)

type Request struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
}

type response struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type proof struct {
	Public    []byte `json:"public,omitempty"`
	Signature []byte `json:"signature,omitempty"`
}

func scanner(c net.Conn, limit int) *bufio.Scanner {
	s := bufio.NewScanner(c)
	s.Buffer(make([]byte, 4096), limit+1)
	return s
}

func read(s *bufio.Scanner, v any) error {
	if !s.Scan() {
		return io.ErrUnexpectedEOF
	}
	return json.Unmarshal(s.Bytes(), v)
}

// Identify 只有显式配置客户端密钥时才返回可复用的公钥指纹。私钥不离开助手。
func Identify(conn net.Conn) (string, *bufio.Scanner, error) {
	if !localPeer(conn) {
		return "", nil, errConnection
	}
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	challenge := rand.Text()
	if err := json.NewEncoder(conn).Encode(challenge); err != nil {
		return "", nil, err
	}
	s := scanner(conn, maxRequest)
	var p *proof
	if read(s, &p) != nil || p == nil {
		return "", nil, errConnection
	}
	if len(p.Public) == 0 && len(p.Signature) == 0 {
		return "", s, nil
	}
	if len(p.Public) != ed25519.PublicKeySize || !ed25519.Verify(p.Public, []byte(challengePrefix+challenge), p.Signature) {
		return "", nil, errConnection
	}
	sum := sha256.Sum256(p.Public)
	return hex.EncodeToString(sum[:]), s, nil
}

// Serve 每条连接串行处理请求。并行读下一帧，以便助手退出时立即取消在途查询。
func Serve(ctx context.Context, c net.Conn, s *bufio.Scanner, idle time.Duration, call func(context.Context, Request) (any, error)) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetDeadline(time.Time{})
	requests := make(chan Request)
	go func() {
		defer cancel()
		for {
			var req Request
			c.SetReadDeadline(time.Now().Add(idle))
			if read(s, &req) != nil {
				return
			}
			select {
			case requests <- req:
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case req := <-requests:
			if ctx.Err() != nil {
				return
			}
			value, err := call(ctx, req)
			if ctx.Err() != nil {
				return
			}
			var reply response
			if err != nil {
				reply.Error = err.Error()
			} else {
				data, err := json.Marshal(value)
				if err != nil || len(data) > maxReply-1024 {
					reply.Error = "RESULT_TOO_LARGE 请减少查询列数和行数"
				} else {
					reply.Result = data
				}
			}
			c.SetWriteDeadline(time.Now().Add(handshakeTimeout))
			if json.NewEncoder(c).Encode(reply) != nil {
				return
			}
		}
	}
}

var (
	errConnection = errors.New("CONNECTION_CLOSED 连接已结束，请确认桌面服务状态并重新调用 agent_readme")
	errKey        = errors.New("ARCHERY_MCP_CLIENT_KEY 配置无效")
)

func fingerprint(key ed25519.PrivateKey) string {
	sum := sha256.Sum256(key.Public().(ed25519.PublicKey))
	return hex.EncodeToString(sum[:])
}

func GenerateKey() (string, string) {
	seed := make([]byte, ed25519.SeedSize)
	rand.Read(seed)
	return base64.RawURLEncoding.EncodeToString(seed), fingerprint(ed25519.NewKeyFromSeed(seed))
}

type Client struct {
	gate   chan struct{}
	key    ed25519.PrivateKey
	conn   net.Conn
	reader *bufio.Scanner
}

func NewClient(encoded string) (*Client, error) {
	c := &Client{gate: make(chan struct{}, 1)}
	if encoded != "" {
		seed, err := base64.RawURLEncoding.DecodeString(encoded)
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, errKey
		}
		c.key = ed25519.NewKeyFromSeed(seed)
	}
	return c, nil
}

func (c *Client) connect(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	conn, err := dial(ctx)
	if err != nil {
		return errors.New("SERVICE_UNAVAILABLE 请先登录 Archery Desktop，保存访问范围并启用 MCP 服务")
	}
	conn.SetDeadline(time.Now().Add(handshakeTimeout))
	reader := scanner(conn, maxReply)
	var challenge string
	if read(reader, &challenge) != nil || len(challenge) < 26 || len(challenge) > 128 {
		conn.Close()
		return errConnection
	}
	var p proof
	if c.key != nil {
		p.Public = c.key.Public().(ed25519.PublicKey)
		p.Signature = ed25519.Sign(c.key, []byte(challengePrefix+challenge))
	}
	if json.NewEncoder(conn).Encode(p) != nil {
		conn.Close()
		return errConnection
	}
	c.conn, c.reader = conn, reader
	return nil
}

func (c *Client) closeLocked() {
	if c.conn != nil {
		c.conn.Close()
		c.conn = nil
		c.reader = nil
	}
}

func (c *Client) Close() {
	c.gate <- struct{}{}
	c.closeLocked()
	<-c.gate
}

func (c *Client) Call(ctx context.Context, name string, args json.RawMessage) (any, error) {
	select {
	case c.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-c.gate }()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if c.conn == nil {
		if name != "agent_readme" {
			return nil, errors.New("POLICY_REQUIRED 请先调用 agent_readme")
		}
		if err := c.connect(ctx); err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(Request{Tool: name, Args: args})
	if err != nil || len(data) > maxRequest {
		return nil, errors.New("工具参数过长或格式不正确")
	}
	conn := c.conn
	conn.SetDeadline(time.Now().Add(19 * time.Second))
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	var reply response
	_, err = conn.Write(append(data, '\n'))
	if err == nil {
		err = read(c.reader, &reply)
	}
	if !stop() || err != nil {
		c.closeLocked()
		return nil, errConnection // 不重放任何请求
	}
	if reply.Error != "" {
		return nil, errors.New(reply.Error)
	}
	var result any
	if json.Unmarshal(reply.Result, &result) != nil {
		return nil, errConnection
	}
	return result, nil
}
