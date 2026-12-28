package archery

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	m "archery-desktop/internal/model"
)

const loginPage = `<form method="post" id="login"></form>`

func queryPage(grant int) string {
	return fmt.Sprintf(`<select id="instance_name"></select><select id="limit_num"></select>
    <script>
    function get_querylog(query_log_id){
        var showExport = %[1]d===1
    }
    </script>
    <script>
    function display_data(data, target='') {
        var showExport = %[1]d===1
        var query_result_id = 'result';
        return {showExport: showExport};
    }
    </script>`, grant)
}

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := New(server.URL + "/archery/")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func cookie(w http.ResponseWriter, name, value string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/"})
}

func assertCookie(t *testing.T, r *http.Request, name, value string) {
	t.Helper()
	ck, err := r.Cookie(name)
	if err != nil || ck.Value != value {
		t.Errorf("%s Cookie 未按预期传递", name)
	}
}

func withLogin(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/login/":
			cookie(w, "csrftoken", "oldCSRF")
			fmt.Fprint(w, loginPage)
		case "/archery/authenticate/":
			if r.Method != "POST" || r.PostFormValue("username") != "alice" || r.PostFormValue("password") != "test + &" ||
				r.Header.Get("X-CSRFToken") != "oldCSRF" || r.Header.Get("Origin") != "http://"+r.Host {
				t.Error("登录请求参数或 CSRF 错误")
			}
			cookie(w, "sessionid", "active")
			cookie(w, "csrftoken", "newCSRF")
			fmt.Fprint(w, `{"status":0,"data":null}`)
		case "/archery/sqlquery/":
			assertCookie(t, r, "sessionid", "active")
			fmt.Fprint(w, queryPage(1))
		default:
			assertCookie(t, r, "sessionid", "active")
			if r.Method == "POST" && r.Header.Get("X-CSRFToken") != "newCSRF" {
				t.Error("未采用登录后更新的 CSRF")
			}
			handler(w, r)
		}
	})
	info, err := c.Login(t.Context(), "alice", "test + &")
	if err != nil || info.NeedOTP || info.User != "alice" {
		t.Fatalf("登录状态异常 %+v %v", info, err)
	}
	return c
}

func TestBaseURL(t *testing.T) {
	for _, addr := range []string{"", "archery.test", "http://archery.test", "https://user:p@archery.test", "https://example.test?password=test", "https://example.test/#a", "https://example.test/../x", "https://example.test:99999", "http://127.0.0.1.example.test", "ftp://localhost"} {
		if _, err := New(addr); err == nil {
			t.Errorf("应拒绝 %s", addr)
		}
	}
	for _, addr := range []string{"https://archery.example.test/", "http://localhost:8000", "http://[::1]:3000/prefix", "http://127.0.0.1:8000/archery"} {
		if _, err := New(addr); err != nil {
			t.Errorf("不应拒绝 %s: %v", addr, err)
		}
	}
}

func TestRejectCredentialsWithoutLoginPageOrCSRF(t *testing.T) {
	for _, body := range []string{loginPage, "<h1>not archery</h1>"} {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" {
				t.Error("不应发送密码")
			}
			if body != loginPage {
				cookie(w, "csrftoken", "token")
			}
			fmt.Fprint(w, body)
		})
		if _, err := c.Login(t.Context(), "alice", "secret"); err == nil {
			t.Fatal("未拒绝缺失登录页或 CSRF 的站点")
		}
	}
}

func userGreeting(name string) string {
	return `<nav><ul class="nav navbar-top-links navbar-right">
		<li><a>你好，` + name + `</a></li>
		<li><a href="/workflow/">待办</a></li>
	</ul></nav>`
}

func TestLoginDisplayNameFromQueryPage(t *testing.T) {
	var reads atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/login/":
			cookie(w, "csrftoken", "token")
			fmt.Fprint(w, loginPage, userGreeting("登录页访客"))
		case "/archery/authenticate/":
			cookie(w, "sessionid", "active")
			fmt.Fprint(w, `{"status":0,"data":null}`)
		case "/archery/sqlquery/":
			assertCookie(t, r, "sessionid", "active")
			switch reads.Add(1) {
			case 1:
				fmt.Fprint(w, userGreeting(" 张三 &amp; O&#x27;Neil 42 "), `<script>var user = '张三123456';</script>`)
			case 2:
				fmt.Fprint(w, userGreeting("李四"))
			case 3:
				fmt.Fprint(w, userGreeting("Alice"))
			}
			fmt.Fprint(w, queryPage(0))
		default:
			t.Errorf("获取显示名不应额外发起请求 %s", r.URL.Path)
		}
	})
	info, err := c.Login(t.Context(), "alice", "secret")
	for i, want := range []string{"张三 & O'Neil 42", "李四", "", ""} {
		if i > 0 {
			info, err = c.Refresh(t.Context())
		}
		if err != nil || info.User != "alice" || info.DisplayName != want || reads.Load() != int32(i+1) {
			t.Fatalf("第 %d 次会话检查得到 %+v %v，期望显示名 %q", i+1, info, err, want)
		}
	}
}

func TestDisplayNameIgnoresUntrustedText(t *testing.T) {
	for _, body := range []string{
		`<a>你好，其他人</a><script>var row = {"user_display":"申请人"};</script>`,
		`<ul class="not-navbar-top-links"><li><a>你好，其他人</a></li></ul>`,
		`<ul class="navbar-top-links"><li><a href="/profile/">你好，其他人</a></li></ul>`,
		`<ul class="navbar-top-links"><li>菜单</li><li><a>你好，其他人</a></li></ul>`,
		`<!--` + userGreeting("其他人") + `-->`,
		userGreeting("甲") + userGreeting("乙"),
		userGreeting("姓<span>名</span>"),
		userGreeting("姓<!--注释-->你好，其他人"),
		userGreeting("姓&#10;名"),
		userGreeting("姓\u202e名"),
		userGreeting("姓\xff名"),
		userGreeting(strings.Repeat("姓", 51)),
	} {
		if got := inspectPage([]byte(body + queryPage(1))).displayName; got != "" {
			t.Errorf("不应从 %q 认定当前用户姓名为 %q", body, got)
		}
	}
}

func TestTwoFactor(t *testing.T) {
	var allowed atomic.Bool
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/login/":
			cookie(w, "csrftoken", "csrf")
			fmt.Fprint(w, loginPage)
		case "/archery/authenticate/":
			fmt.Fprint(w, `{"status":0,"data":"0123456789abcdef0123456789abcdef"}`)
		case "/archery/login/2fa/":
			assertCookie(t, r, "sessionid", "0123456789abcdef0123456789abcdef")
			fmt.Fprint(w, userGreeting("未验证"), `<script>let auth_types = [{'code': 'sms'}, {'code': 'totp'}];</script>`)
		case "/archery/api/v1/user/2fa/verify/":
			if r.PostFormValue("engineer") != "alice" || r.PostFormValue("auth_type") != "totp" || r.PostFormValue("otp") != "012345" {
				t.Error("TOTP 请求不匹配")
			}
			cookie(w, "sessionid", "verified")
			fmt.Fprint(w, `{"status":0}`)
		case "/archery/sqlquery/":
			assertCookie(t, r, "sessionid", "verified")
			fmt.Fprint(w, userGreeting("张三"))
			if allowed.Load() {
				fmt.Fprint(w, queryPage(1))
			} else {
				fmt.Fprint(w, queryPage(0))
			}
		default:
			t.Errorf("未知请求 %s", r.URL.Path)
		}
	})
	s, err := c.Login(t.Context(), "alice", "secret")
	if err != nil || !s.NeedOTP || s.DisplayName != "" {
		t.Fatalf("临时登录状态异常 %+v %v", s, err)
	}
	if _, err := c.Instances(t.Context()); !errors.Is(err, m.ErrExpired) {
		t.Fatal("临时会话不应可用于访问业务接口")
	}
	if _, err := c.Verify(t.Context(), "123"); err == nil {
		t.Fatal("未校验位数")
	}
	info, err := c.Verify(t.Context(), "012345")
	if err != nil || info.NeedOTP || info.User != "alice" || info.DisplayName != "张三" {
		t.Fatalf("二次确认异常 %+v %v", info, err)
	}
	// 旧页面按钮标记变化不影响已登录身份。
	for _, enabled := range []bool{true, false} {
		allowed.Store(enabled)
		if info, err = c.Refresh(t.Context()); err != nil || info.User != "alice" || info.NeedOTP {
			t.Fatal("刷新会话失败", err)
		}
	}
}

func TestLockAndNoUnsafeRedirect(t *testing.T) {
	var captured atomic.Bool
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { captured.Store(true) }))
	defer receiver.Close()
	for _, mode := range []string{"locked", "redirect", "missing_status"} {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				cookie(w, "csrftoken", "token")
				fmt.Fprint(w, loginPage)
				return
			}
			switch mode {
			case "locked":
				fmt.Fprint(w, `{"status":3,"msg":"sensitive-test-value"}`)
			case "redirect":
				http.Redirect(w, r, receiver.URL, 307)
			default:
				fmt.Fprint(w, `{"data":null}`)
			}
		})
		_, err := c.Login(t.Context(), "alice", "sensitive-test-value")
		if err == nil || strings.Contains(err.Error(), "sensitive-test-value") || (mode == "locked" && !strings.Contains(err.Error(), "锁定")) {
			t.Errorf("错误处理异常 %v", err)
		}
	}
	if captured.Load() {
		t.Error("不应跟随跨域重定向")
	}
}

func TestQueryPageIndependentOfLegacyExportFlag(t *testing.T) {
	for _, body := range []string{
		queryPage(0), queryPage(1),
		strings.ReplaceAll(queryPage(1), "showExport", "customFlag"),
		`<select id="instance_name"></select><select id="limit_num"></select>`,
	} {
		if !inspectPage([]byte(body)).query {
			t.Error("未正确识别查询页")
		}
	}
	for _, body := range []string{"<script>var showExport = 1===1</script>", "<!--" + queryPage(1) + "-->", loginPage} {
		if inspectPage([]byte(body)).query {
			t.Error("不能仅凭旧导出标记识别查询页")
		}
	}
}

func TestExpiredAndStatus(t *testing.T) {
	for _, code := range []int{200, 302, 401, 403, 503} {
		c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
			switch code {
			case 200:
				fmt.Fprint(w, loginPage)
			case 302:
				http.Redirect(w, r, "/archery/login/", 302)
			default:
				http.Error(w, "sensitive-detail", code)
			}
		})
		_, err := c.Instances(t.Context())
		if err == nil || strings.Contains(err.Error(), "sensitive-detail") || errors.Is(err, m.ErrExpired) != (code <= 401) {
			t.Errorf("HTTP %d，错误映射异常 %v", code, err)
		}
	}
}

func TestLogoutCancelsInflight(t *testing.T) {
	started := make(chan struct{})
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/archery/logout/" {
			http.Redirect(w, r, "/login/", 302)
			return
		}
		close(started)
		select {
		case <-r.Context().Done():
		case <-time.After(4 * time.Second):
		}
	})
	done := make(chan error, 1)
	go func() { _, err := c.Instances(context.Background()); done <- err }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("请求未启动")
	}
	if err := c.Logout(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("在途操作没有取消 %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("退出时没有释放请求")
	}
	if _, err := c.Refresh(t.Context()); !errors.Is(err, m.ErrExpired) {
		t.Fatal("已注销会话仍在活动")
	}
}
