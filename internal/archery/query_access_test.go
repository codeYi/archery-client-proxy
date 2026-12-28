package archery

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	m "archery-desktop/internal/model"
)

const (
	accessTable  = `<select id="user_display"><option value="all">全部</option><option value="张三">张三</option></select><table id="privileges-list"></table>`
	accessColumn = `field: 'privilege_id', formatter: function (value, row, index) {
	}`
	ownAccess   = accessTable + `<script>$('#privileges-list').bootstrapTable({url:'/query/userprivileges/',columns:[{` + accessColumn + `}]})</script>`
	adminAccess = accessTable + `<script>var col={field: 'privilege_id', formatter: function (value,row,index) {return '管理';}}</script>`
	dbAccess    = `{"privilege_id":"9007199254740993","user_display":"张三","instance__instance_name":"mysql","db_name":"db","table_name":"","priv_type":1,"valid_date":"2099-12-31","limit_num":100}`
	tableAccess = `{"privilege_id":42,"user_display":"张三","instance__instance_name":"mysql","db_name":"db","table_name":"orders","priv_type":"2","valid_date":"2099-12-31","limit_num":"50"}`
)

func TestPersonalAccessPage(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		own        bool
	}{
		{"本人", ownAccess, true},
		{"管理", adminAccess, false},
		{"无表格", "<script>" + accessColumn + "</script>", false},
		{"外部脚本", accessTable + `<script src="other.js">` + accessColumn + "</script>", false},
		{"脚本注释", accessTable + "<script>/* " + accessColumn + " */</script>", false},
		{"脚本字符串", accessTable + `<script>var text="` + accessColumn + `"</script>`, false},
		{"操作列冲突", adminAccess + "<script>" + accessColumn + "</script>", false},
		{"用户范围混合", strings.Replace(ownAccess, "</select>", `<option value="李四"></select>`, 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if own, _ := personalAccessPage([]byte(tc.body)); own != tc.own {
				t.Fatalf("错误识别为本人范围 %v", own)
			}
		})
	}
}

func accessList(total int, rows ...string) string {
	return fmt.Sprintf(`{"total":%d,"rows":[%s]}`, total, strings.Join(rows, ","))
}

// 仅允许两个权限元数据路由。禁止通过试跑 SQL 判断权限。
func accessClient(t *testing.T, page string, list func(http.ResponseWriter, int)) *Client {
	t.Helper()
	return withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/queryuserprivileges/":
			if r.Method != http.MethodGet {
				t.Error("权限页应使用 GET")
			}
			fmt.Fprint(w, page)
		case "/archery/query/userprivileges/":
			offset, err := strconv.Atoi(r.PostFormValue("offset"))
			if r.Method != http.MethodPost || r.PostFormValue("limit") != "100" || err != nil || offset < 0 {
				t.Error("权限分页参数异常")
			}
			list(w, offset)
		default:
			t.Errorf("意外请求 %s", r.URL.Path)
		}
	})
}

func TestQueryAccessPages(t *testing.T) {
	wildcard := strings.NewReplacer("9007199254740993", "41", `"db_name":"db"`, `"db_name":"*"`).Replace(dbAccess)
	c := accessClient(t, ownAccess, func(w http.ResponseWriter, offset int) {
		switch offset {
		case 0:
			fmt.Fprint(w, accessList(3, dbAccess, tableAccess))
		case 2:
			fmt.Fprint(w, accessList(3, wildcard))
		default:
			t.Errorf("错误的翻页位置 %d", offset)
		}
	})
	out, err := c.QueryAccess(t.Context())
	want := []m.AccessGrant{
		{Instance: "mysql", Database: "db", Limit: 100, Expires: "2099-12-31"},
		{Instance: "mysql", Database: "db", Table: "orders", Limit: 50, Expires: "2099-12-31"},
		{Instance: "mysql", Database: "*", Limit: 100, Expires: "2099-12-31"},
	}
	if err != nil || !out.Complete || !slices.Equal(out.Grants, want) {
		t.Fatal(out, err)
	}
}

func TestQueryAccessIdentityAndPagination(t *testing.T) {
	named := strings.Replace(tableAccess, "{", `{"user_name":"alice",`, 1)
	other := strings.Replace(dbAccess, "{", `{"user_name":"Alice",`, 1)
	for _, tc := range []struct {
		name, page, first, next string
		want, complete          bool
	}{
		{"标准空列表", ownAccess, accessList(0), "", false, true},
		{"错误响应不是空授权", ownAccess, `{"status":1,"total":0,"rows":[]}`, "", false, false},
		{"管理账号显示名相同", adminAccess, accessList(999, dbAccess), "", false, false},
		{"未知页不可凭显示名判断", "<html/>", accessList(1, dbAccess), "", false, false},
		{"管理列表严格匹配登录名", adminAccess, accessList(999, other, named), "", true, false},
		{"未知页仅保留明确登录名", "自定义", accessList(2, named, dbAccess), "", true, false},
		{"第二页出现其他人", ownAccess, accessList(2, tableAccess), accessList(2, other), false, false},
		{"混合显示名", ownAccess, accessList(2, tableAccess, strings.Replace(dbAccess, "张三", "李四", 1)), "", false, false},
		{"混合标识", ownAccess, accessList(2, named, dbAccess), "", true, false},
		{"无总数", ownAccess, `{"rows":[` + tableAccess + `]}`, "", true, false},
		{"总数变化", ownAccess, accessList(2, tableAccess), accessList(1), true, false},
		{"重复页面", ownAccess, accessList(2, tableAccess), accessList(2, tableAccess), true, false},
		{"提前结束", ownAccess, accessList(2, tableAccess), accessList(2), true, false},
		{"后续页面失败", ownAccess, accessList(2, tableAccess), "503", true, false},
		{"列表格式异常", ownAccess, `{"total":0,"rows":null}`, "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := accessClient(t, tc.page, func(w http.ResponseWriter, offset int) {
				switch calls.Add(1) {
				case 1:
					fmt.Fprint(w, tc.first)
				case 2:
					if tc.next == "" {
						t.Error("不应继续翻页")
					}
					if tc.next == "503" {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					fmt.Fprint(w, tc.next)
				default:
					t.Error("不应重试或继续读取")
				}
			})
			out, err := c.QueryAccess(t.Context())
			if err != nil || out.Complete != tc.complete || out.Grants == nil || len(out.Grants) > 1 || (len(out.Grants) == 1) != tc.want || tc.want && out.Grants[0].Table != "orders" {
				t.Fatal(out, err)
			}
		})
	}
}

func TestQueryAccessInvalidRows(t *testing.T) {
	var bad []string
	for _, pair := range [][2]string{
		{"2099-12-31", "2000-01-01"}, {"2099-12-31", "2099-02-29"}, {"100", "0"}, {"100", "-2"},
		{`"priv_type":1`, `"priv_type":2`}, {`"priv_type":1`, `"priv_type":3`},
		{`"mysql"`, `""`}, {`"db"`, `""`}, {"{", `{"is_deleted":1,`},
	} {
		row := strings.Replace(dbAccess, pair[0], pair[1], 1)
		bad = append(bad, strings.Replace(row, "9007199254740993", strconv.Itoa(len(bad)+1), 1))
	}
	c := accessClient(t, ownAccess, func(w http.ResponseWriter, offset int) {
		fmt.Fprint(w, accessList(len(bad)+1, append(bad, tableAccess)...))
	})
	out, err := c.QueryAccess(t.Context())
	if err != nil || out.Complete || len(out.Grants) != 1 || out.Grants[0].Table != "orders" {
		t.Fatal(out, err)
	}
}

func TestQueryAccessStops(t *testing.T) {
	for _, reason := range []string{"超出页数", "过期", "取消"} {
		t.Run(reason, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var calls atomic.Int32
			c := accessClient(t, ownAccess, func(w http.ResponseWriter, offset int) {
				calls.Add(1)
				if offset > 0 {
					switch reason {
					case "过期":
						w.WriteHeader(http.StatusUnauthorized)
						return
					case "取消":
						cancel()
						return
					}
				}
				fmt.Fprint(w, accessList(999, strings.Replace(dbAccess, "9007199254740993", strconv.Itoa(999-offset), 1)))
			})
			out, err := c.QueryAccess(ctx)
			if reason == "超出页数" {
				if err != nil || out.Complete || calls.Load() != accessMaxPages || len(out.Grants) != accessMaxPages {
					t.Fatal(out, err)
				}
				return
			}
			want := m.ErrExpired
			if reason == "取消" {
				want = context.Canceled
			}
			if !errors.Is(err, want) || len(out.Grants) != 0 || calls.Load() != 2 {
				t.Fatal(out, err)
			}
		})
	}
}
