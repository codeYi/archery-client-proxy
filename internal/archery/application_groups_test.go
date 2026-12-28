package archery

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	m "archery-desktop/internal/model"
)

const groupTarget = `{"status":0,"data":[{"instance_name":"reports","db_type":"mysql"}]}`

func TestGroupsForInstance(t *testing.T) {
	var pages, accounts, calls, running atomic.Int32
	third := make(chan struct{})
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/queryapplylist/":
			pages.Add(1)
			fmt.Fprint(w, `<select id="group_name"><option value="乙"><option value="甲"><option value="乙">
				<option value="共享"><option value="空"><option value="甲"><option value="同名"></select>`)
		case "/archery/group/user_all_instances/":
			accounts.Add(1)
			if r.URL.Query().Get("tag_codes[]") != "can_read" || r.URL.Query().Get("db_type[]") != "mysql" {
				t.Error("未限制账号可读 MySQL 实例")
			}
			fmt.Fprint(w, groupTarget)
		case "/archery/group/instances/":
			if r.Method != http.MethodPost || r.PostFormValue("tag_code") != "can_read" || r.PostFormValue("db_type") != "mysql" {
				t.Error("未限制组内可读 MySQL 实例")
			}
			if running.Add(1) > 3 {
				t.Error("组内读取并发超限")
			}
			defer running.Add(-1)
			if calls.Add(1) == 3 {
				close(third)
			}
			select {
			case <-third:
			case <-r.Context().Done():
				return
			}
			switch r.PostFormValue("group_name") {
			case "乙", "共享":
				fmt.Fprint(w, groupTarget)
			case "甲":
				fmt.Fprint(w, `{"status":0,"data":[{"db_type":"mysql","instance_name":"REPORTS"}]}`)
			case "同名":
				fmt.Fprint(w, `{"status":0,"data":[{"db_type":"pgsql","instance_name":"reports"}]}`)
			case "空":
				fmt.Fprint(w, `{"status":0,"data":[]}`)
			default:
				t.Error("不应读取不可见组")
			}
		default:
			t.Errorf("不应请求 %s", r.URL.Path)
		}
	})
	out, err := c.GroupsForInstance(t.Context(), "reports")
	if err != nil || out.Incomplete || !slices.Equal(out.Groups, []string{"乙", "甲", "共享", "空", "同名"}) ||
		!slices.Equal(out.Matching, []string{"乙", "共享"}) {
		t.Fatalf("匹配结果异常 %+v %v", out, err)
	}
	if pages.Load() != 1 || accounts.Load() != 1 || calls.Load() != 5 {
		t.Fatalf("请求次数异常，页面 %d，实例 %d，组内实例 %d", pages.Load(), accounts.Load(), calls.Load())
	}
}

func TestGroupsForInstanceFallback(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		partial      bool
		wantErr      error
	}{
		{"没有实例", "", false, nil},
		{"实例不可见", "hidden", false, nil},
		{"唯一匹配", "reports", false, nil},
		{"账号实例不可用", "reports", true, nil},
		{"部分组不可用", "reports", true, nil},
		{"组响应异常", "reports", true, nil},
		{"组内实例字段缺失", "reports", true, nil},
		{"会话过期", "reports", false, m.ErrExpired},
		{"调用方取消", "reports", false, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/archery/queryapplylist/":
					fmt.Fprint(w, `<select id="group_name"><option value="甲"><option value="乙"></select>`)
				case "/archery/group/user_all_instances/":
					if tc.target == "" {
						t.Error("空实例不应加载实例列表")
					}
					if tc.name == "账号实例不可用" {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					fmt.Fprint(w, groupTarget)
				case "/archery/group/instances/":
					if tc.target != "reports" || tc.name == "账号实例不可用" {
						t.Error("不应加载组内实例")
					}
					if r.PostFormValue("group_name") == "甲" {
						fmt.Fprint(w, groupTarget)
						return
					}
					switch tc.name {
					case "部分组不可用":
						w.WriteHeader(http.StatusForbidden)
					case "组响应异常":
						fmt.Fprint(w, `{"status":0,"data":null}`)
					case "组内实例字段缺失":
						fmt.Fprint(w, `{"status":0,"data":[{"instance_name":"reports"}]}`)
					case "会话过期":
						w.WriteHeader(http.StatusUnauthorized)
					case "调用方取消":
						cancel()
					default:
						fmt.Fprint(w, `{"status":0,"data":[]}`)
					}
				default:
					t.Errorf("不应请求 %s", r.URL.Path)
				}
			})
			out, err := c.GroupsForInstance(ctx, tc.target)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("期望错误 %v，实际 %v", tc.wantErr, err)
			}
			if err != nil {
				if len(out.Groups)+len(out.Matching) != 0 {
					t.Fatal("取消或会话过期后不应保留匹配")
				}
				return
			}
			want := []string{}
			if tc.target == "reports" && tc.name != "账号实例不可用" {
				want = []string{"甲"}
			}
			if out.Incomplete != tc.partial || !slices.Equal(out.Groups, []string{"甲", "乙"}) ||
				out.Matching == nil || !slices.Equal(out.Matching, want) {
				t.Fatalf("分组结果异常 %+v", out)
			}
		})
	}
}

func TestGroupMatchDeadline(t *testing.T) {
	var calls atomic.Int32
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/group/user_all_instances/":
			fmt.Fprint(w, groupTarget)
		case "/archery/group/instances/":
			r.PostFormValue("group_name")
			calls.Add(1)
			<-r.Context().Done()
		default:
			t.Errorf("不应请求 %s", r.URL.Path)
		}
	})
	// 以较短的内部时限模拟总预算耗尽，无需等待实际的五秒。
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	out := m.ApplicationGroups{Groups: []string{"甲", "乙", "丙", "丁", "戊"}}
	if err := c.active.Load().matchGroups(ctx, "reports", &out); err != nil || !out.Incomplete || calls.Load() != 3 {
		t.Fatalf("超时后应停止读取剩余组，结果 %+v，错误 %v，读取 %d 组", out, err, calls.Load())
	}
}
