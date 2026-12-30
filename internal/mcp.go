package desktop

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"time"

	"archery-desktop/internal/config"
	"archery-desktop/internal/mcpbridge"
	"archery-desktop/internal/model"
)

type MCPState struct {
	Enabled  bool               `json:"enabled"`
	Settings config.MCPSettings `json:"settings"`
	Config   string             `json:"config"`
	Clients  []MCPClient        `json:"clients"`
	Logs     []MCPLog           `json:"logs"`
}

type MCPClient struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Fingerprint string `json:"fingerprint"`
	Paired      bool   `json:"paired"`
	Expires     string `json:"expires"`
}

type MCPLog struct {
	Time     string `json:"time"`
	Tool     string `json:"tool"`
	Status   string `json:"status"`
	Instance string `json:"instance"`
	Database string `json:"database"`
}

// 生命周期绑定登录会话。锁只保护设置、连接与日志，调用 Archery 前必须释放。
type mcpService struct {
	mu       sync.Mutex
	loaded   bool
	settings config.MCPSettings
	run      *mcpRun
	logs     []MCPLog
}

type mcpRun struct {
	ctx      context.Context
	cancel   context.CancelFunc
	listener net.Listener
	peers    map[string]*mcpPeer
	trusted  map[string]bool
	settings config.MCPSettings // 启用期间不可改
}

type mcpPeer struct {
	MCPClient
	cancel   context.CancelFunc
	deadline time.Time
	ready    chan struct{}
	// 以下字段仅由此连接的串行工具处理函数使用
	waited   bool
	policies map[string]mcpPolicy
}

func mcpCommand() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	path := filepath.Join(filepath.Dir(exe), "archery-mcp")
	args := ""
	if runtime.GOOS == "windows" {
		path = exe
		args = "args = [\"--mcp-stdio\"]\n"
	}
	return "[mcp_servers.archery]\ncommand = " + strconv.Quote(path) + "\n" + args + "tool_timeout_sec = 20"
}

func (s *mcpService) snapshot() MCPState {
	st := MCPState{Enabled: s.run != nil, Config: mcpCommand(), Settings: s.settings, Clients: []MCPClient{}, Logs: append([]MCPLog{}, s.logs...)}
	if s.run != nil {
		for _, p := range s.run.peers {
			st.Clients = append(st.Clients, p.MCPClient)
		}
		slices.SortFunc(st.Clients, func(a, b MCPClient) int {
			if a.Paired != b.Paired {
				if a.Paired {
					return 1
				}
				return -1
			}
			return cmp.Compare(a.ID, b.ID)
		})
	}
	return st
}

func (a *App) mcpUpdate(update func(*connection, *mcpService) error) (MCPState, error) {
	return call(a, func(c *connection) (MCPState, error) {
		s := &c.mcp
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.loaded {
			settings := config.DefaultMCP()
			if !c.demo {
				var err error
				settings, err = c.store.LoadMCP()
				if err != nil {
					return MCPState{}, err
				}
			}
			s.settings, s.loaded = settings, true
		}
		if c.ctx.Err() != nil {
			return MCPState{}, model.ErrExpired
		}
		if update != nil {
			if err := update(c, s); err != nil {
				return MCPState{}, err
			}
		}
		return s.snapshot(), nil
	})
}

func (a *App) MCPStatus() (MCPState, error) { return a.mcpUpdate(nil) }

func (a *App) SaveMCPSettings(settings config.MCPSettings) (MCPState, error) {
	return a.mcpUpdate(func(c *connection, s *mcpService) error {
		if s.run != nil {
			return errors.New("请先停用 MCP 服务")
		}
		if err := settings.Validate(); err != nil {
			return err
		}
		if !c.demo {
			if err := c.store.SaveMCP(settings); err != nil {
				return err
			}
		}
		s.settings = settings
		return nil
	})
}

func (s *mcpService) stop() {
	if s.run != nil {
		s.run.cancel()
		s.run.listener.Close()
		s.run = nil
	}
}

func (a *App) SetMCPEnabled(enabled bool) (MCPState, error) {
	return a.mcpUpdate(func(c *connection, s *mcpService) error {
		if !enabled {
			s.stop()
			return nil
		}
		if s.run != nil {
			return nil
		}
		if len(s.settings.Scopes) == 0 {
			return errors.New("请先保存允许访问的库表")
		}
		l, err := mcpbridge.Listen()
		if err != nil {
			return errors.New("无法创建本机 MCP 连接，请检查目录权限和其他桌面实例")
		}
		ctx, cancel := context.WithCancel(c.ctx)
		r := &mcpRun{ctx: ctx, cancel: cancel, listener: l, peers: map[string]*mcpPeer{}, trusted: map[string]bool{}, settings: s.settings}
		s.run = r
		// 登出、登录失效、应用退出均通过 c.ctx 回收监听和全部在途请求。
		context.AfterFunc(ctx, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.run == r {
				s.stop()
			}
		})
		go a.acceptMCP(c, r)
		return nil
	})
}

func (a *App) DecideMCPClient(id, action string) (MCPState, error) {
	return a.mcpUpdate(func(_ *connection, s *mcpService) error {
		r := s.run
		if r == nil || r.peers[id] == nil {
			return errors.New("连接已结束")
		}
		p := r.peers[id]
		switch action {
		case "allow", "trust":
			if p.Paired || !time.Now().Before(p.deadline) {
				return errors.New("配对请求已处理或已过期")
			}
			if action == "trust" {
				if p.Fingerprint == "" {
					return errors.New("没有可核对的公钥指纹")
				}
				r.trusted[p.Fingerprint] = true
			}
			p.Paired, p.Code, p.Expires = true, "", ""
			close(p.ready)
		case "deny", "disconnect":
			delete(r.trusted, p.Fingerprint)
			delete(r.peers, id)
			p.cancel()
		default:
			return errors.New("无效的配对操作")
		}
		status := map[string]string{"allow": "允许本次", "trust": "信任至退出", "deny": "已拒绝", "disconnect": "已断开"}
		s.record("配对", status[action], "", "")
		return nil
	})
}

func (s *mcpService) record(tool, status, instance, database string) {
	entry := MCPLog{time.Now().Format(time.DateTime), tool, status, instance, database}
	s.logs = append([]MCPLog{entry}, s.logs[:min(len(s.logs), 199)]...)
}

func (a *App) acceptMCP(c *connection, r *mcpRun) {
	defer r.cancel()
	slots := make(chan struct{}, r.settings.MaxClients+4)
	for {
		conn, err := r.listener.Accept()
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				defer conn.Close()
				a.serveMCP(c, r, conn)
			}()
		default:
			conn.Close()
		}
	}
}

func (a *App) serveMCP(c *connection, r *mcpRun, conn net.Conn) {
	fingerprint, reader, err := mcpbridge.Identify(conn)
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	s := &c.mcp
	s.mu.Lock()
	if ctx.Err() != nil || len(r.peers) >= r.settings.MaxClients {
		s.mu.Unlock()
		return
	}
	p := &mcpPeer{MCPClient: MCPClient{ID: rand.Text(), Fingerprint: fingerprint}, cancel: cancel, ready: make(chan struct{}), policies: map[string]mcpPolicy{}}
	r.peers[p.ID] = p
	if r.trusted[fingerprint] {
		p.Paired = true
		close(p.ready)
	} else {
		for {
			n, err := rand.Int(rand.Reader, big.NewInt(1000000))
			if err != nil {
				delete(r.peers, p.ID)
				s.mu.Unlock()
				return
			}
			code := fmt.Sprintf("%06d", n)
			duplicate := false
			for _, other := range r.peers {
				if code == other.Code {
					duplicate = true
					break
				}
			}
			if !duplicate {
				p.Code = code
				break
			}
		}
		p.deadline = time.Now().Add(time.Duration(r.settings.PairMinutes) * time.Minute)
		p.Expires = p.deadline.Format(time.TimeOnly)
		timer := time.AfterFunc(time.Until(p.deadline), func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if !p.Paired {
				cancel()
			}
		})
		defer timer.Stop()
	}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(r.peers, p.ID); s.mu.Unlock() }()
	mcpbridge.Serve(ctx, conn, reader, time.Duration(r.settings.IdleMinutes)*time.Minute, func(ctx context.Context, req mcpbridge.Request) (any, error) {
		return a.mcpCall(ctx, c, r, p, req)
	})
}
