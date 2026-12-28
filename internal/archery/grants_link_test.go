package archery

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	m "archery-desktop/internal/model"
)

func TestApplicationReceipt(t *testing.T) {
	const success = `{"status":0,"data":[]}`
	const longID = "9007199254740993"
	row := func(id, table string) string {
		scope := 2
		if table == "" {
			scope = 1
		}
		return fmt.Sprintf(`{"apply_id":%s,"title":"订单核查","user_name":"alice","user_display":"张三",
			"instance__instance_name":"reports","group_name":"运营","priv_type":%d,"db_list":"db",
			"table_list":%q,"limit_num":50,"valid_date":"2099-01-01","status":0}`, id, scope, table)
	}
	list := func(rows ...string) string {
		return fmt.Sprintf(`{"total":%d,"rows":[%s]}`, len(rows), strings.Join(rows, ","))
	}
	old, fresh := row("40", "orders"), row("41", "orders")
	for _, tc := range []struct {
		name, response, before, after, wantID string
		dbOnly, fail, expired                 bool
	}{
		{name: "唯一新申请", after: list(fresh, old), wantID: "41"},
		{name: "首次申请", before: list(), after: list(fresh), wantID: "41"},
		{name: "库级申请", dbOnly: true, after: list(row("41", ""), old), wantID: "41"},
		{name: "仅有旧记录", after: list(old)},
		{name: "并发同名同范围", after: list(row("42", "orders"), fresh, old)},
		{name: "同名不同表", after: list(row("41", "archive"), old)},
		{name: "其他账号同名申请", after: list(strings.Replace(fresh, "alice", "bob", 1), old)},
		{name: "仅提供中文显示名", after: list(strings.Replace(fresh, `"user_name":"alice",`, "", 1), old), wantID: "41"},
		{name: "无列表权限", before: "403", after: "403"},
		{name: "提交前会话过期", expired: true},
		{name: "无法确认基线", before: "非 JSON", after: list(fresh)},
		{name: "提交后列表异常", after: "非 JSON"},
		{name: "直接返回数字编号", response: `{"status":0,"data":{"apply_id":9007199254740993}}`, after: "403", wantID: longID},
		{name: "直接返回字符串编号", response: `{"status":0,"data":{"apply_id":"9007199254740993"}}`, before: "403", after: "403", wantID: longID},
		{name: "不接受任意路径", response: `{"status":0,"data":{"apply_id":"../42","url":"https://other.invalid/"}}`, after: list(old)},
		{name: "直接返回的编号冲突", response: `{"status":0,"apply_id":41,"data":{"apply_id":42}}`, after: list(fresh)},
		{name: "提交失败不重试", response: `{"status":1,"data":{"apply_id":41},"msg":"raw-secret"}`, after: list(fresh), fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.response == "" {
				tc.response = success
			}
			if tc.before == "" {
				tc.before = list(old)
			}
			var submits, baselines atomic.Int32
			c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/archery/group/user_all_instances/", "/archery/group/instances/":
					fmt.Fprint(w, `{"status":0,"data":[{"instance_name":"reports","db_type":"mysql"}]}`)
				case "/archery/queryapplylist/":
					fmt.Fprint(w, `<select id="group_name"><option value="运营">运营</option></select>`)
				case "/archery/group/auditors/":
					fmt.Fprint(w, `{"status":0,"data":{"auditors":"1,2"}}`)
				case "/archery/query/applylist/":
					body := tc.after
					if submits.Load() == 0 {
						baselines.Add(1)
						if tc.expired {
							w.WriteHeader(http.StatusUnauthorized)
							return
						}
						body = tc.before
					}
					if body == "403" {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					fmt.Fprint(w, body)
				case "/archery/query/applyforprivileges/":
					submits.Add(1)
					fmt.Fprint(w, tc.response)
				default:
					t.Errorf("意外请求 %s", r.URL.Path)
				}
			})
			req := m.Application{
				Title: "订单核查", Group: "运营", Instance: "reports", Database: "db",
				Table: "orders", Limit: 50, Expires: "2099-01-01",
			}
			if tc.dbOnly {
				req.Table = ""
			}
			got, err := c.Apply(t.Context(), req)
			if tc.expired {
				if !errors.Is(err, m.ErrExpired) || submits.Load() != 0 || baselines.Load() != 1 {
					t.Fatalf("会话失效时不应提交申请，错误 %v，提交次数 %d", err, submits.Load())
				}
				return
			}
			if submits.Load() != 1 || baselines.Load() != 1 {
				t.Fatalf("读取基线 %d 次，提交 %d 次", baselines.Load(), submits.Load())
			}
			if tc.fail {
				if err == nil || strings.Contains(err.Error(), "raw-secret") || got.DetailURL != "" {
					t.Fatalf("未正确报告申请失败 %+v %v", got, err)
				}
				return
			}
			detail := ""
			if tc.wantID != "" {
				detail = c.base.String() + "queryapplydetail/" + tc.wantID + "/"
			}
			if err != nil || got.ListURL != c.base.String()+"queryapplylist/" || got.DetailURL != detail {
				t.Fatalf("预期详情 %q，实际回执 %+v，错误 %v", detail, got, err)
			}
		})
	}
}

func TestApplicationInvalidIDs(t *testing.T) {
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/archery/query/applylist/" {
			t.Errorf("意外请求 %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"total":6,"rows":[{"apply_id":0},{"apply_id":-1},{"apply_id":"1/2"},
			{"apply_id":3.5},{"apply_id":"https://example.invalid/"},{"apply_id":null}]}`)
	})
	rows, err := c.Applications(t.Context())
	if err != nil || len(rows) != 6 {
		t.Fatal(rows, err)
	}
	for _, row := range rows {
		if row.DetailURL != "" {
			t.Fatalf("非法编号不应生成详情地址 %q", row.DetailURL)
		}
	}
}
