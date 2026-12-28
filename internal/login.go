package desktop

import (
	"encoding/json"
	"errors"
	"strings"

	"archery-desktop/internal/archery"
	m "archery-desktop/internal/model"
	"github.com/zalando/go-keyring"
)

// 单条系统凭据同时绑定完整站点路径和用户名，避免覆盖本机偏好使用的密钥。
const loginService = "Archery Desktop Login"
const loginAccount = "last-login"

// LoginProfile 是登录页可见的全部信息。密码只在 Go 端读取和使用。
type LoginProfile struct {
	Server string `json:"server"`
	User   string `json:"user"`
}

type loginCredential struct {
	LoginProfile
	Password string `json:"password"`
}

func readLogin() (loginCredential, error) {
	raw, err := keyring.Get(loginService, loginAccount)
	if errors.Is(err, keyring.ErrNotFound) {
		return loginCredential{}, nil
	}
	var c loginCredential
	if err != nil || json.Unmarshal([]byte(raw), &c) != nil || c.Server == "" || c.User == "" || c.Password == "" {
		return loginCredential{}, errors.New("无法读取本机保存的密码，请手动输入")
	}
	return c, nil
}

func (a *App) SavedLogin() (LoginProfile, error) {
	a.auth.Lock()
	defer a.auth.Unlock()
	c, err := readLogin()
	return c.LoginProfile, err
}

func (a *App) ForgetLogin() error {
	a.auth.Lock()
	defer a.auth.Unlock()
	if err := keyring.Delete(loginService, loginAccount); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return errors.New("未能清除已保存的密码，请检查系统凭据库")
	}
	a.mu.Lock()
	if a.current != nil {
		a.current.pendingLogin = nil
	}
	a.mu.Unlock()
	return nil
}

func (a *App) Login(server, user, password string, confirmedReadOnly bool) (m.Session, error) {
	return a.archeryLogin(server, user, password, confirmedReadOnly, false)
}

// LoginAndRemember 仅在用户选择记住密码时调用。留空表示使用本机匹配的凭据。
func (a *App) LoginAndRemember(server, user, password string, confirmedReadOnly bool) (m.Session, error) {
	return a.archeryLogin(server, user, password, confirmedReadOnly, true)
}

func (a *App) archeryLogin(server, user, password string, confirmedReadOnly, remember bool) (m.Session, error) {
	if !confirmedReadOnly {
		return m.Session{}, errors.New("连接前请确认查询实例使用只读数据库账号")
	}
	server = strings.TrimSpace(server)
	api, err := archery.NewWithVersion(server, a.updates.build.Version)
	if err != nil {
		return m.Session{}, err
	}
	profile := LoginProfile{Server: strings.TrimRight(server, "/"), User: strings.TrimSpace(user)}
	return a.startConnection(api, loginCredential{profile, password}, false, remember)
}

// 普通登录与两步验证共用此出口。写入失败不撤销已经通过验证的会话。
func (c *connection) finishLogin(info *m.Session) {
	loadWatermark(c, info)
	login := c.pendingLogin
	c.pendingLogin = nil
	if login == nil || login.User != info.User {
		return
	}
	data, err := json.Marshal(login)
	if err != nil || keyring.Set(loginService, loginAccount, string(data)) != nil {
		info.LoginWarning = "登录成功，但密码未能保存在本机。请检查系统凭据库。"
	}
}
