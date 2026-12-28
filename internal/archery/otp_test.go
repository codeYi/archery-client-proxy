package archery

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	m "archery-desktop/internal/model"
)

const setupPage = `<img id="qrcode-img" src="" key=""><script>let auth_types = [];</script>`
const testKey = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"

func pendingClient(t *testing.T, page string, handler http.HandlerFunc) (*Client, m.Session) {
	t.Helper()
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/login/":
			cookie(w, "csrftoken", "csrf")
			fmt.Fprint(w, loginPage)
		case "/archery/authenticate/":
			fmt.Fprint(w, `{"status":0,"data":"0123456789abcdef0123456789abcdef"}`)
		case "/archery/login/2fa/":
			fmt.Fprint(w, page)
		case "/archery/sqlquery/":
			assertCookie(t, r, "sessionid", "verified")
			fmt.Fprint(w, queryPage(1))
		default:
			if r.Method == "POST" && (r.PostFormValue("engineer") != "alice" || r.Header.Get("X-CSRFToken") != "csrf") {
				t.Error("两步验证请求缺少用户或 CSRF")
			}
			handler(w, r)
		}
	})
	info, err := c.Login(t.Context(), "alice", "secret")
	if err != nil || !info.NeedOTP {
		t.Fatal("未进入两步验证", err)
	}
	return c, info
}

func TestTOTPEnrollment(t *testing.T) {
	for _, saveOK := range []bool{true, false} {
		t.Run(fmt.Sprintf("save=%t", saveOK), func(t *testing.T) {
			var verified, saved atomic.Bool
			c, info := pendingClient(t, setupPage, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/archery/api/v1/user/2fa/":
					if r.PostFormValue("auth_type") != "totp" || r.PostFormValue("enable") != "true" {
						t.Error("未请求身份验证器配置")
					}
					fmt.Fprintf(w, `{"status":0,"data":{"key":"%s"}}`, testKey)
				case "/archery/user/qrcode/" + testKey + "/":
					w.Header().Set("Content-Type", "image/png")
					if err := png.Encode(w, image.NewGray(image.Rect(0, 0, 120, 120))); err != nil {
						t.Error(err)
					}
					fmt.Fprint(w, testKey)
				case "/archery/api/v1/user/2fa/verify/":
					if r.PostFormValue("key") != testKey || r.PostFormValue("otp") != "012345" || r.PostFormValue("auth_type") != "totp" {
						t.Error("身份验证码参数错误")
					}
					verified.Store(true)
					cookie(w, "sessionid", "verified")
					fmt.Fprint(w, `{"status":0}`)
				case "/archery/api/v1/user/2fa/save/":
					if !verified.Load() || r.PostFormValue("key") != testKey || r.PostFormValue("otp") != "" {
						t.Error("仅允许验证成功后单独保存配置")
					}
					saved.Store(true)
					if saveOK {
						fmt.Fprint(w, `{"status":0}`)
					} else {
						fmt.Fprint(w, `{"status":1,"msg":"private server error"}`)
					}
				default:
					t.Error("发生了非预期请求")
				}
			})
			if !info.SetupTOTP || info.CanSMS || c.SendLoginSMS(t.Context()) == nil {
				t.Fatal("首次配置不应发送短信")
			}
			qr, err := c.PrepareTOTP(t.Context())
			if err != nil || !strings.HasPrefix(qr, "data:image/png;base64,") {
				t.Fatal("未返回安全的内嵌二维码", err)
			}
			raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(qr, "data:image/png;base64,"))
			if err != nil || bytes.Contains(raw, []byte(testKey)) {
				t.Fatal("PNG 包含额外数据")
			}
			if _, err := c.Verify(t.Context(), "012345"); err == nil || verified.Load() || saved.Load() {
				t.Fatal("未确认绑定就提交了验证请求")
			}
			result, err := c.VerifyOTP(t.Context(), "totp", "012345", true)
			if !saved.Load() || c.challenge.key != "" || c.pending != nil {
				t.Fatal("绑定后应清理临时数据")
			}
			if saveOK {
				if err != nil || result.User != "alice" || c.active.Load() == nil {
					t.Fatal("绑定后未激活登录", err)
				}
			} else if !errors.Is(err, m.ErrExpired) || c.active.Load() != nil || strings.Contains(err.Error(), "private") {
				t.Fatal("保存失败不得激活会话或向界面转发错误原文")
			}
		})
	}
}

func TestRejectInvalidQRCode(t *testing.T) {
	for _, mime := range []string{"image/svg+xml", "image/png"} {
		c, _ := pendingClient(t, setupPage, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/archery/api/v1/user/2fa/" {
				fmt.Fprintf(w, `{"status":0,"data":{"key":"%s"}}`, testKey)
				return
			}
			w.Header().Set("Content-Type", mime)
			fmt.Fprint(w, "<svg/>")
		})
		if _, err := c.PrepareTOTP(t.Context()); err == nil || c.challenge.key != "" {
			t.Fatal("接受了非 PNG 的绑定二维码")
		}
	}
}

func TestBoundSMS(t *testing.T) {
	var sends atomic.Int32
	const phone = "13900000000"
	page := `<input id="phone" value="` + phone + `"><script>let auth_types = [{'code': 'sms'}];</script>`
	c, info := pendingClient(t, page, func(w http.ResponseWriter, r *http.Request) {
		if r.PostFormValue("phone") != phone || r.PostFormValue("auth_type") != "sms" || r.PostFormValue("key") != "" {
			t.Error("短信验证未使用已绑定号码")
		}
		switch r.URL.Path {
		case "/archery/api/v1/user/2fa/":
			sends.Add(1)
			if r.PostFormValue("enable") != "true" {
				t.Error("短信验证码参数不匹配")
			}
		case "/archery/api/v1/user/2fa/verify/":
			if r.PostFormValue("otp") != "098765" {
				t.Error("短信验证码不匹配")
			}
			cookie(w, "sessionid", "verified")
		default:
			t.Error("发生了非预期请求")
		}
		fmt.Fprint(w, `{"status":0}`)
	})
	data, err := json.Marshal(info)
	if err != nil || bytes.Contains(data, []byte(phone)) || info.CanTOTP || !info.CanSMS || sends.Load() != 0 {
		t.Fatal("未经点击就发送短信、泄露手机号或可用方式不正确")
	}
	if _, err := c.Verify(t.Context(), "012345"); err == nil {
		t.Fatal("短信账号不允许切换为未绑定的 TOTP")
	}
	if err := c.SendLoginSMS(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := c.SendLoginSMS(t.Context()); err == nil || sends.Load() != 1 {
		t.Fatal("短时间内重复发送验证码")
	}
	info, err = c.VerifyOTP(t.Context(), "sms", "098765", false)
	if err != nil || info.NeedOTP || info.User != "alice" || c.challenge.phone != "" {
		t.Fatal("短信验证登录失败", err)
	}
	if err := c.SendLoginSMS(t.Context()); !errors.Is(err, m.ErrExpired) {
		t.Fatal("完成登录后不应继续发送短信")
	}
}
