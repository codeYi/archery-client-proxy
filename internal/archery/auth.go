package archery

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	m "archery-desktop/internal/model"
	"golang.org/x/net/html"
)

var (
	sessionKey     = regexp.MustCompile(`^[a-zA-Z0-9]{16,64}$`)
	otpCode        = regexp.MustCompile(`^[0-9]{6}$`)
	totpOption     = regexp.MustCompile(`(?m)\blet\s+auth_types\s*=\s*\[[^\]]*["']code["']\s*:\s*["']totp["']`)
	smsOption      = regexp.MustCompile(`(?m)\blet\s+auth_types\s*=\s*\[[^\]]*["']code["']\s*:\s*["']sms["']`)
	phoneNumber    = regexp.MustCompile(`^[0-9]{7,15}$`)
	totpKey        = regexp.MustCompile(`^[A-Z2-7]{32}$`)
	resultFunction = regexp.MustCompile(`(?m)^\s*function\s+display_data\s*\(`)
)

// 仅在持有 auth 锁的临时会话中使用。手机号与绑定密钥不从前端接收。
type otpChallenge struct {
	setup, totp bool
	phone, key  string
	resendAt    time.Time
}

func (c *Client) Login(ctx context.Context, username, password string) (m.Session, error) {
	if !c.auth.TryLock() {
		return m.Session{}, errBusy
	}
	defer c.auth.Unlock()
	if c.active.Load() != nil {
		return m.Session{}, errors.New("请先退出当前账号")
	}
	c.discardPending()
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return m.Session{}, errors.New("请输入用户名和密码")
	}
	s, err := c.newSession(username)
	if err != nil {
		return m.Session{}, err
	}
	defer func() {
		if c.pending != s && c.active.Load() != s {
			s.close()
		}
	}()
	page, err := s.request(ctx, http.MethodGet, "login/", nil)
	if err != nil {
		return m.Session{}, err
	}
	if !isLoginPage(page) {
		return m.Session{}, errors.New("未识别到 Archery 本地账号登录页，请检查地址")
	}
	var temporary string
	if err := s.api(ctx, http.MethodPost, "authenticate/", url.Values{
		"username": {username}, "password": {password},
	}, &temporary); err != nil {
		return m.Session{}, err
	}
	if temporary == "" {
		return c.activate(ctx, s)
	}

	// 两步验证仅接收服务端提供的临时会话，不把临时会话当作登录成功。
	if !sessionKey.MatchString(temporary) {
		return m.Session{}, errProtocol
	}
	s.http.Jar.SetCookies(&s.base, []*http.Cookie{{
		Name: "sessionid", Value: temporary, Path: "/", Secure: s.base.Scheme == "https", HttpOnly: true,
	}})
	page, err = s.request(ctx, http.MethodGet, "login/2fa/", nil)
	if err != nil {
		return m.Session{}, err
	}
	p := inspectPage(page)
	sms := p.sms && phoneNumber.MatchString(p.phone)
	if p.enroll && (p.totp || p.sms) || !p.enroll && !p.totp && !sms {
		return m.Session{}, errors.New("未能识别此账号的两步验证方式，请联系管理员")
	}
	c.challenge = otpChallenge{setup: p.enroll, totp: p.totp}
	if sms {
		c.challenge.phone = p.phone
	}
	c.pending = s
	return m.Session{User: s.user, NeedOTP: true, SetupTOTP: p.enroll, CanTOTP: p.totp, CanSMS: sms}, nil
}

func (c *Client) PrepareTOTP(ctx context.Context) (string, error) {
	if !c.auth.TryLock() {
		return "", errBusy
	}
	defer c.auth.Unlock()
	s := c.pending
	if s == nil {
		return "", m.ErrExpired
	}
	if !c.challenge.setup || c.challenge.key != "" {
		return "", errors.New("当前登录无需获取绑定二维码")
	}
	var data struct {
		Key string `json:"key"`
	}
	if err := s.api(ctx, http.MethodPost, "api/v1/user/2fa/", url.Values{
		"engineer": {s.user}, "enable": {"true"}, "auth_type": {"totp"}, "phone": {""},
	}, &data); err != nil {
		return "", err
	}
	if !totpKey.MatchString(data.Key) {
		return "", errProtocol
	}
	body, err := s.request(ctx, http.MethodGet, "user/qrcode/"+data.Key+"/", nil)
	if err != nil {
		return "", err
	}
	// 校验尺寸并重新编码图片，避免将原始响应或 PNG 附加文本传给界面。
	config, err := png.DecodeConfig(bytes.NewReader(body))
	if err != nil || config.Width != config.Height || config.Width > 1024 {
		return "", errProtocol
	}
	img, err := png.Decode(bytes.NewReader(body))
	if err != nil {
		return "", errProtocol
	}
	var clean bytes.Buffer
	if err := png.Encode(&clean, img); err != nil {
		return "", errProtocol
	}
	c.challenge.key = data.Key
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(clean.Bytes()), nil
}

func (c *Client) SendLoginSMS(ctx context.Context) error {
	if !c.auth.TryLock() {
		return errBusy
	}
	defer c.auth.Unlock()
	s := c.pending
	if s == nil {
		return m.ErrExpired
	}
	if c.challenge.phone == "" {
		return errors.New("该账号未提供已绑定的短信验证方式")
	}
	if time.Now().Before(c.challenge.resendAt) {
		return errors.New("验证码已发送，请稍后再试")
	}
	if err := s.api(ctx, http.MethodPost, "api/v1/user/2fa/", url.Values{
		"engineer": {s.user}, "enable": {"true"}, "auth_type": {"sms"}, "phone": {c.challenge.phone},
	}, nil); err != nil {
		return err
	}
	c.challenge.resendAt = time.Now().Add(time.Minute)
	return nil
}

func (c *Client) Verify(ctx context.Context, code string) (m.Session, error) {
	return c.VerifyOTP(ctx, "totp", code, false)
}

func (c *Client) VerifyOTP(ctx context.Context, method, code string, confirmBinding bool) (m.Session, error) {
	if !c.auth.TryLock() {
		return m.Session{}, errBusy
	}
	defer c.auth.Unlock()
	s := c.pending
	if s == nil {
		return m.Session{}, m.ErrExpired
	}
	if !otpCode.MatchString(code) {
		return m.Session{}, errors.New("请输入六位动态验证码")
	}
	form := url.Values{"engineer": {s.user}, "auth_type": {method}, "otp": {code}}
	switch {
	case method == "totp" && c.challenge.setup:
		if !confirmBinding || c.challenge.key == "" {
			return m.Session{}, errors.New("请扫码后确认绑定身份验证器")
		}
		form.Set("key", c.challenge.key)
	case method == "sms" && c.challenge.phone != "":
		form.Set("phone", c.challenge.phone)
	case method != "totp" || !c.challenge.totp:
		return m.Session{}, errors.New("该账号不支持此验证方式")
	}
	if err := s.api(ctx, http.MethodPost, "api/v1/user/2fa/verify/", form, nil); err != nil {
		if errors.Is(err, m.ErrExpired) {
			c.discardPending()
		}
		return m.Session{}, err
	}
	if c.challenge.setup {
		form.Del("otp")
		if err := s.api(ctx, http.MethodPost, "api/v1/user/2fa/save/", form, nil); err != nil {
			// 验证已经成功，保存结果未知。丢弃本次会话，禁止重复绑定。
			c.discardPending()
			return m.Session{}, fmt.Errorf("未能确认身份验证器绑定结果，%w", m.ErrExpired)
		}
	}
	info, err := c.activate(ctx, s)
	if err != nil {
		c.discardPending()
		return m.Session{}, fmt.Errorf("无法确认登录状态，%w", m.ErrExpired)
	}
	return info, err
}

func (c *Client) activate(ctx context.Context, s *session) (m.Session, error) {
	info, err := s.refresh(ctx)
	if err != nil {
		return m.Session{}, err
	}
	c.pending = nil
	c.challenge = otpChallenge{}
	c.active.Store(s)
	return info, nil
}

func (c *Client) Refresh(ctx context.Context) (m.Session, error) {
	return c.active.Load().refresh(ctx)
}

func (s *session) refresh(ctx context.Context) (m.Session, error) {
	if s == nil || s.cookie(&s.base, "sessionid") == "" {
		return m.Session{}, m.ErrExpired
	}
	page, err := s.request(ctx, http.MethodGet, "sqlquery/", nil)
	if err != nil {
		return m.Session{}, err
	}
	p := inspectPage(page)
	if !p.query {
		return m.Session{}, errProtocol
	}
	// Users.__str__ 在未设置显示名时回退到登录名。
	if strings.EqualFold(p.displayName, s.user) {
		p.displayName = ""
	}
	return m.Session{User: s.user, DisplayName: p.displayName}, nil
}

func (c *Client) discardPending() {
	c.challenge = otpChallenge{}
	if c.pending != nil {
		c.pending.close()
		c.pending = nil
	}
}

func (c *Client) Logout(ctx context.Context) error {
	if !c.auth.TryLock() {
		return errBusy
	}
	defer c.auth.Unlock()
	c.discardPending()
	s := c.active.Swap(nil)
	if s == nil {
		return nil
	}
	s.cancel()
	defer s.http.CloseIdleConnections()
	_, err := s.request(ctx, http.MethodGet, "logout/", nil)
	return err
}

func attr(token html.Token, k string) string {
	for _, a := range token.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}

func isLoginPage(page []byte) bool {
	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return false
		case html.StartTagToken:
			name, _ := z.TagName()
			if string(name) == "form" {
				for {
					k, v, more := z.TagAttr()
					if string(k) == "id" && string(v) == "login" {
						return true
					}
					if !more {
						break
					}
				}
			}
		}
	}
}

type pageInfo struct {
	enroll, totp, sms bool
	phone             string
	query             bool
	groups            []string
	displayName       string
}

// v1.12.0 的 Users.display 最多 50 个字符。拒绝不可见控制符及损坏的文本。
func greetingName(text string) string {
	name, ok := strings.CutPrefix(strings.TrimSpace(text), "你好，")
	name = strings.TrimSpace(name)
	if !ok || utf8.RuneCountInString(name) > 50 {
		return ""
	}
	for _, r := range name {
		if !unicode.IsGraphic(r) || r == utf8.RuneError {
			return ""
		}
	}
	return strings.Clone(name)
}

// 部分信息只在 v1.12.0 的模板里出现。只解析标签和脚本固定片段，绝不执行脚本。
// 查询页兼用于确认会话和读取当前用户的显示名，不依赖旧模板的导出按钮。
func inspectPage(page []byte) pageInfo {
	var p pageInfo
	z := html.NewTokenizer(bytes.NewReader(page))
	inGroups, inScript := false, false
	seenInstance, seenLimit := false, false
	var topLinks, firstItem, greeting, ambiguous bool
	var name string
	for {
		switch z.Next() {
		case html.ErrorToken:
			p.query = p.query || (seenInstance && seenLimit)
			if ambiguous {
				p.displayName = ""
			}
			return p
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			id := attr(t, "id")
			// base.html 只在顶栏首项的无属性链接中呈现当前用户。
			// 按顺序识别 ul.navbar-top-links > li > a，忽略正文、列表和脚本中的姓名。
			topLinks, firstItem, greeting =
				t.Data == "ul" && slices.Contains(strings.Fields(attr(t, "class")), "navbar-top-links"),
				topLinks && t.Data == "li",
				firstItem && t.Data == "a" && len(t.Attr) == 0
			name = ""
			switch t.Data {
			case "img":
				p.enroll = p.enroll || id == "qrcode-img"
			case "input":
				if id == "phone" {
					p.phone = attr(t, "value")
				}
			case "select":
				seenInstance = seenInstance || id == "instance_name"
				seenLimit = seenLimit || id == "limit_num"
				inGroups = id == "group_name"
			case "option":
				if v := attr(t, "value"); inGroups && strings.TrimSpace(v) != "" {
					p.groups = append(p.groups, v)
				}
			case "script":
				inScript = attr(t, "src") == ""
			}
		case html.CommentToken:
			greeting = false
		case html.TextToken:
			if (topLinks || firstItem) && len(bytes.TrimSpace(z.Text())) != 0 {
				topLinks, firstItem = false, false
			}
			if greeting {
				name = greetingName(string(z.Text()))
				continue
			}
			if !inScript {
				continue
			}
			js := z.Text()
			p.totp = p.totp || totpOption.Match(js)
			p.sms = p.sms || smsOption.Match(js)
			p.query = p.query || resultFunction.Match(js)
		case html.EndTagToken:
			end := z.Token().Data
			if greeting && end == "a" && name != "" {
				ambiguous = ambiguous || p.displayName != "" && p.displayName != name
				p.displayName = name
			}
			topLinks, firstItem, greeting = false, false, false
			switch end {
			case "select":
				inGroups = false
			case "script":
				inScript = false
			}
		}
	}
}
