// Package archery 封装 Archery v1.12.0 的同源会话和受控 HTTP 接口。
// 该包不直连数据库，也不将 Cookie、请求正文或服务端异常文本交给 WebView。
package archery

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	m "archery-desktop/internal/model"
	"golang.org/x/net/publicsuffix"
)

const (
	userAgent      = "ArcheryDesktop"
	requestTimeout = 20 * time.Second
	queryTimeout   = 120 * time.Second
	metadataBytes  = 4 << 20
	queryBytes     = 32 << 20
)

var (
	errProtocol  = errors.New("Archery 响应格式异常，请检查服务地址和版本")
	errForbidden = errors.New("操作被拒绝，请核对账号权限和 CSRF 配置")
	errBusy      = errors.New("正在处理登录或退出请求")
)

// Client 的认证操作互斥。普通请求使用已验证会话的快照，支持并发。
// 每次登录使用独立的 CookieJar，注销会取消该会话下所有在途请求。
type Client struct {
	agent     string
	base      url.URL
	auth      sync.Mutex
	pending   *session
	challenge otpChallenge
	active    atomic.Pointer[session]
}

type session struct {
	agent    string
	base     url.URL
	user     string
	http     *http.Client
	lifetime context.Context
	cancel   context.CancelFunc

	changes      atomic.Pointer[changeCatalog]
	instances    atomic.Pointer[instanceSet]
	instanceMu   sync.Mutex
	instanceCall *instanceRefresh
}

// New 接受 HTTPS 的站点根地址或代理前缀，明文 HTTP 仅供回环地址使用。
func New(baseURL string) (*Client, error) {
	return NewWithVersion(baseURL, "")
}

func NewWithVersion(baseURL, version string) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || u.Opaque != "" || u.RawPath != "" || strings.ContainsAny(u.Path, "\\\r\n") ||
		strings.Contains(baseURL, "#") {
		return nil, errors.New("请输入完整的 Archery 站点地址，不含凭据、参数或片段")
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			return nil, errors.New("Archery 端口无效")
		}
	}
	loopback := net.ParseIP(u.Hostname()).IsLoopback() || strings.EqualFold(u.Hostname(), "localhost")
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return nil, errors.New("请使用 HTTPS 地址，仅本机回环地址允许 HTTP")
	}
	if strings.TrimRight(u.Path, "/") != strings.TrimRight(path.Clean("/"+strings.TrimPrefix(u.Path, "/")), "/") {
		return nil, errors.New("Archery 地址路径无效")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/"
	agent := userAgent
	if version != "" {
		agent += "/" + version
	}
	return &Client{base: *u, agent: agent}, nil
}

func (c *Client) newSession(user string) (*session, error) {
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return nil, errors.New("无法创建登录会话")
	}
	t := &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		DialContext:     (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxConnsPerHost: 8, MaxIdleConnsPerHost: 4, IdleConnTimeout: 60 * time.Second,
		ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		MaxResponseHeaderBytes: 256 << 10,
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &session{
		base: c.base, agent: c.agent, user: user, lifetime: ctx, cancel: cancel,
		http: &http.Client{
			Jar: jar, Transport: t,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (s *session) close() {
	s.cancel()
	s.http.CloseIdleConnections()
}

func (s *session) cookie(u *url.URL, name string) string {
	for _, ck := range s.http.Jar.Cookies(u) {
		if ck.Name == name {
			return ck.Value
		}
	}
	return ""
}

// 仅接受包内固定路由，参数均通过 url.Values 编码。禁止自动重放任何表单。
func (s *session) request(ctx context.Context, method, route string, params url.Values) ([]byte, error) {
	return s.send(ctx, method, route, params, nil, "")
}

// redirectKind 只供工单使用，仅解析指定同源详情路径中的编号，不跟随跳转。
func (s *session) send(ctx context.Context, method, route string, params url.Values, payload []byte, redirectKind string) ([]byte, error) {
	if s == nil {
		return nil, m.ErrExpired
	}
	limit, timeout := int64(metadataBytes), requestTimeout
	if route == "query/" {
		limit, timeout = queryBytes, queryTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if route != "logout/" {
		if s.lifetime.Err() != nil {
			return nil, m.ErrExpired
		}
		stop := context.AfterFunc(s.lifetime, cancel)
		defer stop()
	}
	u := s.base
	u.Path += route
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	} else if method == http.MethodPost {
		body = strings.NewReader(params.Encode())
	} else {
		u.RawQuery = params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, errors.New("无法构建 Archery 请求")
	}
	req.Header.Set("User-Agent", s.agent)
	req.Header.Set("Cache-Control", "no-store, no-cache")
	if method == http.MethodPost {
		req.GetBody = nil // 即使连接失效，传输层也不应重放表单。
		token := s.cookie(&u, "csrftoken")
		if token == "" {
			return nil, errors.New("缺少 CSRF 信息，请重新登录")
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("X-CSRFToken", token)
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("Origin", u.Scheme+"://"+u.Host)
		req.Header.Set("Referer", s.base.String())
	}
	resp, err := s.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, requestError(ctx)
		}
		var certErr *tls.CertificateVerificationError
		if errors.As(err, &certErr) {
			return nil, errors.New("HTTPS 证书校验失败，请核对地址和证书信任链")
		}
		return nil, errors.New("无法连接 Archery，请检查网络和服务地址")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		// 不跟随重定向，避免凭据被带到其它站点或代理路径。
		to, e := resp.Location()
		if e == nil && strings.EqualFold(to.Host, u.Host) && to.Scheme == u.Scheme &&
			strings.HasSuffix(strings.TrimRight(to.Path, "/"), "/login") {
			if route == "logout/" {
				return nil, nil
			}
			return nil, m.ErrExpired
		}
		if redirectKind != "" && e == nil && resp.StatusCode == http.StatusFound &&
			strings.EqualFold(to.Host, u.Host) && to.Scheme == u.Scheme && to.User == nil &&
			to.RawQuery == "" && to.Fragment == "" && to.RawPath == "" {
			for _, prefix := range []string{s.base.Path + redirectKind, "/" + redirectKind} {
				id := strings.TrimSuffix(strings.TrimPrefix(to.Path, prefix), "/")
				if validID(id) && to.Path == prefix+id+"/" {
					return []byte(id), nil
				}
			}
		}
		return nil, errors.New("服务返回了未预期的重定向，请填写最终站点地址")
	case resp.StatusCode == 401:
		return nil, m.ErrExpired
	case resp.StatusCode == 403:
		return nil, errForbidden
	case resp.StatusCode == 429:
		return nil, errors.New("请求过于频繁，请稍后再试")
	case payload != nil && resp.StatusCode == http.StatusBadRequest:
		return nil, errors.New("Archery 校验失败，请检查 SQL、目标库、工单信息及审批配置")
	case resp.StatusCode != 200 && !(route == "api/v1/workflow/" && resp.StatusCode == http.StatusCreated):
		return nil, fmt.Errorf("Archery 请求失败（HTTP %d）", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return nil, sizeError(route, limit)
	}
	reader := io.LimitReader(resp.Body, limit+1)
	var b []byte
	if route == "query/" && resp.ContentLength > 0 {
		// 已知长度时直接读入一块缓冲区，避免 ReadAll 拼接多个片段时再分配整份响应。
		// 保留 ReadFrom 最后一次探测 EOF 的空间，声明长度始终不能替代实际字节上限。
		buf := bytes.NewBuffer(make([]byte, 0, resp.ContentLength+bytes.MinRead))
		_, err = buf.ReadFrom(reader)
		b = buf.Bytes()
	} else {
		b, err = io.ReadAll(reader)
	}
	if ctx.Err() != nil {
		return nil, requestError(ctx)
	}
	if err != nil {
		return nil, errors.New("Archery 响应未完整接收")
	}
	if int64(len(b)) > limit {
		return nil, sizeError(route, limit)
	}
	if strings.HasPrefix(route, "user/qrcode/") {
		mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if err != nil || mediaType != "image/png" {
			return nil, errProtocol
		}
		return b, nil
	}
	b = bytes.TrimSpace(b)
	if route != "login/" && route != "logout/" && bytes.HasPrefix(b, []byte("<")) && isLoginPage(b) {
		return nil, m.ErrExpired
	}
	if redirectKind != "" {
		return nil, errors.New("Archery 未确认操作，请刷新工单核对状态、权限和执行时间")
	}
	return b, nil
}

func requestError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("等待 Archery 响应超时")
	}
	return context.Canceled
}
func sizeError(route string, n int64) error {
	if route == "query/" {
		return fmt.Errorf("%w（响应上限 %d MiB），请缩小查询范围", m.ErrResultTooLarge, n>>20)
	}
	return fmt.Errorf("响应超过安全内存预算（%d MiB），请缩小查询范围", n>>20)
}

// 只记录 data 是否出现，区分缺失字段和合法的 null，不保留 JSON 切片。
type dataPresent bool

func (p *dataPresent) UnmarshalJSON(_ []byte) error {
	*p = true
	return nil
}

type envelope struct {
	Status *int        `json:"status"`
	Data   dataPresent `json:"data"`
	Msg    string      `json:"msg"`
}

func (s *session) api(ctx context.Context, method, route string, params url.Values, out any) error {
	body, err := s.request(ctx, method, route, params)
	if err != nil {
		return err
	}
	var r envelope
	if json.Unmarshal(body, &r) != nil || r.Status == nil {
		return errProtocol
	}
	if *r.Status != 0 {
		return serviceError(route, *r.Status, r.Msg)
	}
	if out != nil {
		if !r.Data {
			return errProtocol
		}
		// 先判定状态码，再从同一份响应直接解到调用方的具体指针。
		// 避免 json.RawMessage 为整页 data 再保留一份副本。
		var payload struct {
			Data any `json:"data"`
		}
		payload.Data = out
		if err := json.Unmarshal(body, &payload); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if route == "query/" && errors.Is(err, errSnapshot) {
				return errSnapshot
			}
			return errProtocol
		}
	}
	return nil
}

// 不透传服务端错误原文，其中可能包含 SQL、连接信息或内部路径。
func serviceError(route string, status int, msg string) error {
	switch route {
	case "authenticate/":
		if status == 3 {
			return errors.New("账号已锁定，请稍后重试或联系管理员")
		}
		if strings.Contains(msg, "服务异常") {
			return errors.New("认证服务异常，请联系管理员")
		}
		return errors.New("登录失败，请检查用户名和密码")
	case "api/v1/user/2fa/", "api/v1/user/2fa/verify/":
		if strings.Contains(msg, "先校验用户密码") {
			return m.ErrExpired
		}
		if route == "api/v1/user/2fa/" {
			if strings.Contains(msg, "频繁") {
				return errors.New("验证码请求过于频繁，请稍后再试")
			}
			return errors.New("无法获取两步验证码，请检查账号和服务配置")
		}
		return errors.New("动态验证码不正确或已过期")
	case "query/":
		switch {
		case status == 2:
			return m.ErrDenied
		case strings.Contains(msg, "含有 *"):
			return errors.New("服务端限制使用 *，请明确填写字段")
		case strings.Contains(msg, "脱敏"):
			return errors.New("服务端脱敏处理失败，请联系管理员")
		case strings.Contains(msg, "语法") || strings.Contains(msg, "1064"):
			return errors.New("SQL 语法错误或语句类型不受支持")
		case strings.Contains(msg, "1054"):
			return errors.New("查询字段不存在，请核对字段名")
		case strings.Contains(msg, "1146"):
			return errors.New("查询表不存在，请核对数据库和表名")
		case strings.Contains(msg, "超时") || strings.Contains(msg, "3024"):
			return errors.New("服务端查询超时，请缩小查询范围")
		}
		return errors.New("查询失败，请核对 SQL、实例及权限")
	case "query/applyforprivileges/":
		if strings.Contains(msg, "重复申请") {
			return errors.New("已拥有相应权限，请勿重复申请")
		}
		return errors.New("权限申请未通过校验，请核对申请信息和审批配置")
	default:
		return errors.New("Archery 未能完成操作，请检查资源和账号权限")
	}
}
