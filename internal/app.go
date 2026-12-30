// Package desktop 暴露给 Wails 的窄接口。Session、授权和结果生命周期只由 Go 持有。
package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"time"

	"archery-desktop/internal/config"
	"archery-desktop/internal/demo"
	m "archery-desktop/internal/model"
	"archery-desktop/internal/policy"
	"archery-desktop/internal/readonly"
)

type connection struct {
	mcp           mcpService
	prepared      *preparedChange
	ctx           context.Context
	cancel        context.CancelFunc
	api           service
	user          string
	store         *config.Store
	demo          bool
	pending       bool
	pendingLogin  *loginCredential
	watermark     bool
	watermarkUser string
	favorites     []config.Favorite
	databases     map[string][]string
	workFilters   map[string]config.WorkTabFilters
	tasks         []*exportTask
	processing    bool
	queries       map[string]*job
	slots         chan struct{}
	results       map[string]snapshot
}
type job struct {
	ctx    context.Context
	cancel context.CancelFunc
	key    string
}
type snapshot struct {
	data     m.Result
	id       string
	bytes    int
	eligible bool
}
type QuerySource struct {
	Instance string   `json:"instance"`
	Database string   `json:"database"`
	Table    string   `json:"table"`
	Columns  []string `json:"columns,omitempty"`
}
type Response struct {
	ExportReason string           `json:"exportReason"`
	Denied       *readonly.Target `json:"denied,omitempty"`
	Queried      *QuerySource     `json:"queried,omitempty"`
	Data         m.Result         `json:"data"`
	ID           string           `json:"id"`
}
type App struct {
	updates                updateState
	mu, auth, files, apply sync.Mutex
	root                   context.Context
	current                *connection
	picker                 sync.Mutex
	workers                sync.WaitGroup
	saveDialog             func(string, string, bool) (string, error)
}

func New() *App { return &App{root: context.Background()} }
func Startup(a *App, ctx context.Context) {
	a.root = ctx
	a.saveDialog = dialog(ctx)
}
func Shutdown(a *App) {
	a.updates.shutdown()
	_ = a.Logout()
	a.workers.Wait()
}

func (a *App) Demo() (m.Session, error) { return a.connect(demo.New(), "", "demo", "", true) }
func (a *App) connect(s service, server, user, password string, offline bool) (m.Session, error) {
	return a.startConnection(s, loginCredential{LoginProfile{server, user}, password}, offline, false)
}

func (a *App) startConnection(s service, login loginCredential, offline, remember bool) (m.Session, error) {
	if !a.auth.TryLock() {
		return m.Session{}, errors.New("登录操作正在进行")
	}
	defer a.auth.Unlock()
	a.mu.Lock()
	active := a.current != nil
	a.mu.Unlock()
	if active {
		return m.Session{}, errors.New("请先退出当前会话")
	}
	save := remember && login.Password != ""
	if remember && !save {
		saved, err := readLogin()
		if err != nil {
			return m.Session{}, err
		}
		if saved.LoginProfile != login.LoginProfile || saved.Password == "" {
			return m.Session{}, errors.New("没有匹配的本机密码，请重新输入")
		}
		login.Password = saved.Password
	}
	ctx, cancel := context.WithCancel(a.root)
	info, e := s.Login(ctx, login.User, login.Password)
	if e != nil {
		cancel()
		return m.Session{}, e
	}
	c := &connection{ctx: ctx, cancel: cancel, api: s, user: info.User, pending: info.NeedOTP, demo: offline,
		queries: map[string]*job{}, slots: make(chan struct{}, 3), results: map[string]snapshot{}}
	if !offline {
		c.store = config.New(login.Server, info.User)
	}
	if save {
		c.pendingLogin = &login
	}
	if !info.NeedOTP {
		c.finishLogin(&info)
	}
	a.mu.Lock()
	a.current = c
	a.mu.Unlock()
	return info, nil
}

// 仅在线临时会话提供额外的验证操作，不向界面暴露手机号或绑定密钥。
type otpService interface {
	PrepareTOTP(context.Context) (string, error)
	SendLoginSMS(context.Context) error
	VerifyOTP(context.Context, string, string, bool) (m.Session, error)
}

func (a *App) pendingLogin() (*connection, otpService, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.current
	if c == nil || !c.pending {
		return nil, nil, m.ErrExpired
	}
	otp, ok := c.api.(otpService)
	if !ok {
		return nil, nil, errors.New("当前登录不支持两步验证")
	}
	return c, otp, nil
}

func (a *App) PrepareTOTP() (string, error) {
	a.auth.Lock()
	defer a.auth.Unlock()
	c, otp, err := a.pendingLogin()
	if err != nil {
		return "", err
	}
	image, err := otp.PrepareTOTP(c.ctx)
	return image, a.check(c, err)
}

func (a *App) SendLoginSMS() error {
	a.auth.Lock()
	defer a.auth.Unlock()
	c, otp, err := a.pendingLogin()
	if err != nil {
		return err
	}
	return a.check(c, otp.SendLoginSMS(c.ctx))
}

func (a *App) Verify(code string) (m.Session, error) {
	return a.VerifyOTP("totp", code, false)
}

func (a *App) VerifyOTP(method, code string, confirmBinding bool) (m.Session, error) {
	a.auth.Lock()
	defer a.auth.Unlock()
	c, otp, err := a.pendingLogin()
	if err != nil {
		return m.Session{}, err
	}
	info, e := otp.VerifyOTP(c.ctx, method, code, confirmBinding)
	if e != nil {
		if errors.Is(e, m.ErrExpired) {
			a.check(c, e)
			return m.Session{}, e
		}
		return m.Session{}, a.check(c, e)
	}
	if !info.NeedOTP && info.User == c.user {
		c.finishLogin(&info)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != c || info.User != c.user || info.NeedOTP {
		return m.Session{}, m.ErrExpired
	}
	c.pending = false
	return info, nil
}
func (a *App) Logout() error {
	a.auth.Lock()
	defer a.auth.Unlock()
	a.mu.Lock()
	c := a.current
	a.current = nil
	if c != nil {
		c.pendingLogin = nil
		c.cancel()
	}
	a.mu.Unlock()
	if c == nil {
		return nil
	}
	c.mcp.mu.Lock()
	c.mcp.stop()
	c.mcp.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return c.api.Logout(ctx)
}
func (a *App) check(c *connection, e error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != c {
		return m.ErrExpired
	}
	if errors.Is(e, m.ErrExpired) {
		c.pendingLogin = nil
		c.cancel()
		a.current = nil
		return m.ErrExpired
	}
	return e
}
func (a *App) session() (*connection, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current == nil || a.current.pending {
		return nil, m.ErrExpired
	}
	return a.current, nil
}
func call[T any](a *App, work func(*connection) (T, error)) (T, error) {
	var zero T
	c, e := a.session()
	if e != nil {
		return zero, e
	}
	out, e := work(c)
	if e = a.check(c, e); e != nil {
		return zero, e
	}
	return out, nil
}
func (a *App) Refresh() (m.Session, error) {
	return call(a, func(c *connection) (m.Session, error) {
		info, e := c.api.Refresh(c.ctx)
		if e == nil && (info.User != c.user || info.NeedOTP) {
			return m.Session{}, m.ErrExpired
		}
		a.mu.Lock()
		info.Watermark = c.watermark
		info.WatermarkUser = c.watermarkUser
		a.mu.Unlock()
		return info, e
	})
}
func (a *App) Instances() ([]string, error) {
	return call(a, func(c *connection) ([]string, error) { return c.api.Instances(c.ctx) })
}
func (a *App) Resources(instance, db, table string) ([]string, error) {
	return call(a, func(c *connection) ([]string, error) { return c.api.Resources(c.ctx, instance, db, table) })
}
func (a *App) Describe(instance, db, table string) (string, error) {
	return call(a, func(c *connection) (string, error) { return c.api.Describe(c.ctx, instance, db, table) })
}
func (a *App) Groups() ([]string, error) {
	return call(a, func(c *connection) ([]string, error) { return c.api.Groups(c.ctx) })
}
func (a *App) GroupInstances(group string) ([]string, error) {
	return call(a, func(c *connection) ([]string, error) {
		return c.api.GroupInstances(c.ctx, group)
	})
}
func (a *App) Applications() ([]m.Grant, error) {
	return call(a, func(c *connection) ([]m.Grant, error) { return c.api.Applications(c.ctx) })
}

func (a *App) ApplicationProgress(applyID string) (m.ApplicationProgress, error) {
	return call(a, func(c *connection) (m.ApplicationProgress, error) {
		return c.api.ApplicationProgress(c.ctx, applyID)
	})
}

func (a *App) Privileges() ([]m.Grant, error) {
	return call(a, func(c *connection) ([]m.Grant, error) { return c.api.Privileges(c.ctx) })
}

// QueryAccess 仅供目录显示，不作为执行 SQL 的放行依据。
func (a *App) QueryAccess() (m.AccessSnapshot, error) {
	return call(a, func(c *connection) (m.AccessSnapshot, error) {
		return c.api.QueryAccess(c.ctx)
	})
}

// Apply 是创建远端查询权限申请的入口。只有表单二次确认调用，不自动重试。
func (a *App) Apply(req m.Application, confirmed bool) (m.ApplicationReceipt, error) {
	if !confirmed {
		return m.ApplicationReceipt{}, errors.New("请确认申请范围")
	}
	if !a.apply.TryLock() {
		return m.ApplicationReceipt{}, errors.New("已有申请正在提交")
	}
	defer a.apply.Unlock()
	return call(a, func(c *connection) (m.ApplicationReceipt, error) {
		if strings.TrimSpace(req.Title) == "" || len([]rune(req.Title)) > 100 || req.Database == "" || req.Instance == "" || req.Group == "" || req.Limit <= 0 || req.Expires < time.Now().Format(time.DateOnly) {
			return m.ApplicationReceipt{}, errors.New("请检查申请信息及有效期")
		}
		return c.api.Apply(c.ctx, req)
	})
}

func (a *App) Favorites() ([]config.Favorite, error) {
	return call(a, func(c *connection) ([]config.Favorite, error) {
		a.files.Lock()
		defer a.files.Unlock()
		if c.demo {
			return c.favorites, nil
		}
		return c.store.Load()
	})
}
func (a *App) SaveFavorites(items []config.Favorite) error {
	if len(items) > 500 {
		return errors.New("最多保存 500 个收藏")
	}
	for _, f := range items {
		if strings.TrimSpace(f.Alias) == "" || len([]rune(f.Alias)) > 80 || len(f.SQL) > 256*1024 {
			return errors.New("收藏名称或语句长度无效")
		}
	}
	_, e := call(a, func(c *connection) (bool, error) {
		a.files.Lock()
		defer a.files.Unlock()
		if c.ctx.Err() != nil {
			return false, m.ErrExpired
		}
		if c.demo {
			c.favorites = items
			return true, nil
		}
		return true, c.store.Save(items)
	})
	return e
}

func size(r m.Result) int {
	n := len(r.Rows) * 24
	for _, row := range r.Rows {
		n += len(row) * 24
		for _, v := range row {
			if v != nil {
				n += len(*v)
			}
		}
	}
	return n
}

// 编辑器、手动表数核对和 CSV 分批查询共用并发额度。空标签用于独立统计，保留现有查询快照。
func (a *App) beginQuery(c *connection, tab string) (*job, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != c || c.ctx.Err() != nil {
		return nil, m.ErrExpired
	}
	if c.queries[tab] != nil {
		return nil, errors.New("查询正在运行，请稍后再试")
	}
	select {
	case c.slots <- struct{}{}:
	default:
		return nil, errors.New("查询正在运行，请稍后再试")
	}
	if tab == "" {
		tab = "table-count/" + rand.Text()
	} else {
		delete(c.results, tab)
	}
	ctx, cancel := context.WithCancel(c.ctx)
	j := &job{ctx: ctx, cancel: cancel, key: tab}
	c.queries[tab] = j
	return j, nil
}
func (a *App) finishQuery(c *connection, j *job) {
	j.cancel()
	<-c.slots
	a.mu.Lock()
	defer a.mu.Unlock()
	if c.queries[j.key] == j {
		delete(c.queries, j.key)
	}
}

// 每次运行都替换本标签的快照。取消后的迟到响应不能覆盖后续结果。
func (a *App) Query(tab string, req m.Query) (Response, error) {
	if tab == "" || len(tab) > 96 || req.Instance == "" || req.Database == "" || req.Limit < 0 {
		return Response{}, errors.New("请选择实例和数据库")
	}
	c, e := a.session()
	if e != nil {
		return Response{}, e
	}
	j, e := a.beginQuery(c, tab)
	if e != nil {
		return Response{}, e
	}
	defer a.finishQuery(c, j)
	ctx := j.ctx
	stmt, target, e := readonly.Parse(req.SQL)
	if e != nil {
		return Response{}, e
	}
	data, e := c.api.Query(ctx, req)
	if e = a.check(c, e); e != nil {
		if ctx.Err() != nil && c.ctx.Err() == nil {
			return Response{}, errors.New("已停止等待，服务端可能仍在执行")
		}
		if errors.Is(e, m.ErrDenied) && readonly.IsDataQuery(stmt) {
			if target.Database == "" {
				target.Database = req.Database
			}
			return Response{Denied: &target}, nil
		}
		return Response{}, e
	}
	// 只信任服务端已成功执行的语句。编辑器后续修改不能改变快照的导出资格。
	reason := ""
	if err := policy.CheckExport(stmt); err != nil {
		reason = err.Error()
	}
	snap := snapshot{data: data, id: rand.Text(), bytes: size(data), eligible: reason == ""}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != c {
		return Response{}, m.ErrExpired
	}
	if c.queries[tab] != j || ctx.Err() != nil {
		return Response{}, errors.New("已停止等待")
	}
	if c.cachedBytes()+snap.bytes > m.SnapshotBytes || len(c.results) >= 20 {
		return Response{}, errors.New("结果缓存空间不足，请关闭其他结果或缩小查询范围")
	}
	c.results[tab] = snap
	response := Response{Data: data, ID: snap.id, ExportReason: reason}
	// 只有实际成功的单表数据查询能说明本次可查，展示 DDL 或计划不能作为证据。
	if readonly.IsDataQuery(stmt) && target.Table != "" {
		if target.Database == "" {
			target.Database = req.Database
		}
		response.Queried = &QuerySource{
			Instance: req.Instance, Database: target.Database, Table: target.Table,
			Columns: readonly.SourceColumns(stmt, data.Columns),
		}
	}
	return response, nil
}
func (a *App) Release(tab string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.current; c != nil {
		if j := c.queries[tab]; j != nil {
			j.cancel()
			delete(c.queries, tab)
		}
		delete(c.results, tab)
	}
}
