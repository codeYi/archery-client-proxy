package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zalando/go-keyring"
)

const loginSecret = "  密 码+&/  "

// 使用真实客户端、回环站点和内存钥匙串，避免读取开发机上的登录信息。
func loginSite(t *testing.T, otp bool) (string, *atomic.Int32) {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	for _, env := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(env, t.TempDir())
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/site/login/":
			http.SetCookie(w, &http.Cookie{Name: "csrftoken", Value: "csrf", Path: "/"})
			fmt.Fprint(w, `<form id="login"></form>`)
		case "/site/authenticate/":
			if r.PostFormValue("username") != "alice" || r.PostFormValue("password") != loginSecret {
				fmt.Fprint(w, `{"status":1}`)
			} else if otp {
				fmt.Fprint(w, `{"status":0,"data":"0123456789abcdef"}`)
			} else {
				http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "active", Path: "/"})
				fmt.Fprint(w, `{"status":0,"data":null}`)
			}
		case "/site/login/2fa/":
			fmt.Fprint(w, `<script>let auth_types = [{"code":"totp"}];</script>`)
		case "/site/api/v1/user/2fa/verify/":
			switch r.PostFormValue("otp") {
			case "123456":
				fmt.Fprint(w, `{"status":0}`)
			case "000000":
				w.WriteHeader(http.StatusUnauthorized)
			default:
				fmt.Fprint(w, `{"status":1}`)
			}
		case "/site/sqlquery/":
			fmt.Fprint(w, `<select id="instance_name"></select><select id="limit_num"></select>`)
		case "/site/logout/":
			w.WriteHeader(http.StatusOK)
		default:
			t.Error("请求了其他站点路径")
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/site", &calls
}

func TestRememberedLogin(t *testing.T) {
	server, calls := loginSite(t, false)
	a := New()
	info, err := a.LoginAndRemember(" "+server+"/ ", " alice ", loginSecret, true)
	if err != nil || info.User != "alice" || info.LoginWarning != "" {
		t.Fatal("首次登录失败", err)
	}
	Shutdown(a)
	a = New()
	defer Shutdown(a)
	saved, err := a.SavedLogin()
	if err != nil || saved.Server != server || saved.User != "alice" {
		t.Fatal("重启后未恢复服务地址和用户名", err)
	}
	for _, v := range []any{info, saved} {
		raw, err := json.Marshal(v)
		if err != nil || strings.Contains(string(raw), "密 码") || strings.Contains(strings.ToLower(string(raw)), "password") {
			t.Fatal("登录信息不应向界面返回密码")
		}
	}
	before := calls.Load()
	for _, tc := range []struct {
		site, user string
		confirmed  bool
	}{
		{server, "alice", false}, {server, "Alice", true}, {server + "/other", "alice", true},
		{strings.Replace(server, "127.0.0.1", "localhost", 1), "alice", true},
	} {
		if _, err := a.LoginAndRemember(tc.site, tc.user, "", tc.confirmed); err == nil {
			t.Fatal("未确认只读或账号、站点不匹配时不应复用")
		}
	}
	if calls.Load() != before {
		t.Fatal("不匹配时不应发起请求")
	}
	if _, err := a.LoginAndRemember(server, "alice", "wrong", true); err == nil {
		t.Fatal("新密码错误时不应自动重试旧密码")
	}
	if _, err := a.LoginAndRemember(server, "alice", "", true); err != nil {
		t.Fatal("登录失败覆盖了已保存的密码", err)
	}
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	if err := a.ForgetLogin(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.LoginAndRemember(server, "alice", "", true); err == nil {
		t.Fatal("清除后仍可使用保存的密码")
	}
	if _, err := a.Login(server, "alice", loginSecret, true); err != nil {
		t.Fatal(err)
	}
	if saved, err := a.SavedLogin(); err != nil || saved.User != "" || saved.Server != "" {
		t.Fatal("仅本次登录不应保存凭据", err)
	}
}

func TestRememberedLoginWaitsForOTP(t *testing.T) {
	server, _ := loginSite(t, true)
	a := New()
	defer Shutdown(a)
	for _, code := range []string{"", "000000", "123456"} {
		if info, err := a.LoginAndRemember(server, "alice", loginSecret, true); err != nil || !info.NeedOTP {
			t.Fatal("应进入两步验证", err)
		}
		if _, err := a.Verify("999999"); err == nil {
			t.Fatal("接受了错误验证码")
		}
		if saved, err := a.SavedLogin(); err != nil || saved.User != "" {
			t.Fatal("验证前保存了密码", err)
		}
		if code == "" {
			if err := a.Logout(); err != nil {
				t.Fatal(err)
			}
		} else if _, err := a.Verify(code); (err == nil) != (code == "123456") {
			t.Fatal("两步验证结果异常", err)
		}
		saved, err := a.SavedLogin()
		if err != nil || (saved.User == "alice") != (code == "123456") {
			t.Fatal("仅完整验证成功才应保存", err)
		}
	}
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	if info, err := a.LoginAndRemember(server, "alice", "", true); err != nil || !info.NeedOTP {
		t.Fatal("复用密码仍需验证", err)
	}
}

func TestRememberedLoginKeyringUnavailable(t *testing.T) {
	server, _ := loginSite(t, false)
	keyring.MockInitWithError(errors.New("private-error"))
	a := New()
	defer Shutdown(a)
	if _, err := a.SavedLogin(); err == nil || strings.Contains(err.Error(), "private-error") {
		t.Fatal("应提示凭据读取失败，且隐藏系统错误原文")
	}
	if err := a.ForgetLogin(); err == nil {
		t.Fatal("未能清除密码时不应提示成功")
	}
	info, err := a.LoginAndRemember(server, "alice", loginSecret, true)
	if err != nil || info.User != "alice" || info.LoginWarning == "" || strings.Contains(info.LoginWarning, "private-error") {
		t.Fatal("存储异常应告知用户并保留已登录的会话", err)
	}
}

func TestForgetWhileVerifyingCancelsSave(t *testing.T) {
	server, _ := loginSite(t, true)
	a := New()
	defer Shutdown(a)
	if _, err := a.LoginAndRemember(server, "alice", loginSecret, true); err != nil {
		t.Fatal(err)
	}
	if err := a.ForgetLogin(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Verify("123456"); err != nil {
		t.Fatal(err)
	}
	if saved, err := a.SavedLogin(); err != nil || saved.User != "" {
		t.Fatal("清除后不应再保存待验证的凭据", err)
	}
}
