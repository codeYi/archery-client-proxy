package archery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	m "archery-desktop/internal/model"
)

func TestCatalog(t *testing.T) {
	// 主库只有两张表，其中一张有 216 个字段。切到归档库后，同名表的字段也不同。
	dbs := []string{"db", "归档 + 备份"}
	tables := []string{"表", "orders"}
	columns := make([]string, 216)
	for i := range columns {
		columns[i] = fmt.Sprintf("field_%03d", i+1)
	}
	steps := []struct {
		kind, db, table string
		want            []string
	}{
		{"database", "", "", dbs},
		{"table", "db", "", tables},
		{"column", "db", "表", columns},
		{"column", "db", "orders", []string{"order_id", "amount", "status"}},
		{"table", "归档 + 备份", "", []string{"表"}},
		{"column", "归档 + 备份", "表", []string{"archived_at"}},
		{"table", "db", "", tables},
		{"database", "", "", dbs},
	}
	var requests atomic.Int32
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/archery/group/user_all_instances/":
			if q.Get("tag_codes[]") != "can_read" || q.Get("db_type[]") != "mysql" {
				t.Error("未指定 MySQL 查询实例筛选")
			}
			fmt.Fprint(w, `{"status":0,"data":[{"db_type":"mysql","instance_name":"reports"},{"db_type":"pgsql","instance_name":"pg"}]}`)
		case "/archery/instance/instance_resource/":
			i := int(requests.Add(1)) - 1
			if i >= len(steps) {
				t.Errorf("收到多余的目录请求 %v", q)
				http.Error(w, "未知请求", http.StatusBadRequest)
				return
			}
			step := steps[i]
			want := url.Values{
				"instance_name": {"reports"}, "resource_type": {step.kind},
				"db_name": {step.db}, "tb_name": {step.table},
			}
			if r.Method != http.MethodGet || q.Encode() != want.Encode() {
				t.Errorf("第 %d 次请求应为 GET %v，实际为 %s %v", i+1, want, r.Method, q)
			}
			if err := json.NewEncoder(w).Encode(map[string]any{"status": 0, "data": step.want}); err != nil {
				t.Error(err)
			}
		case "/archery/instance/describetable/":
			if r.PostFormValue("db_name") != "db" || r.PostFormValue("tb_name") != "表" {
				t.Error("表结构参数错误")
			}
			fmt.Fprint(w, `{"status":0,"data":{"rows":[["表","DDL example"]]}}`)
		default:
			t.Errorf("未知路径 %s", r.URL.Path)
		}
	})
	if items, err := c.Instances(t.Context()); err != nil || !slices.Equal(items, []string{"reports"}) {
		t.Fatal(items, err)
	}
	if _, err := c.Resources(t.Context(), "reports", "", "表"); err == nil || requests.Load() != 0 {
		t.Fatal("不能跳过库直接请求字段")
	}
	results := make([][]string, len(steps))
	for i, step := range steps {
		got, err := c.Resources(t.Context(), "reports", step.db, step.table)
		if err != nil {
			t.Fatalf("第 %d 次请求失败，%v", i+1, err)
		}
		results[i] = got
	}
	if int(requests.Load()) != len(steps) {
		t.Fatalf("应请求 %d 次目录，实际 %d 次", len(steps), requests.Load())
	}
	// 在所有请求完成后检查，确保后续展开节点不会改写先前返回的列表。
	for i, step := range steps {
		if !slices.Equal(results[i], step.want) {
			t.Errorf("第 %d 次 %s 请求的列表不符，期望 %d 项，实际 %d 项", i+1, step.kind, len(step.want), len(results[i]))
		}
	}
	if ddl, err := c.Describe(t.Context(), "reports", "db", "表"); err != nil || ddl != "DDL example" {
		t.Fatal(ddl, err)
	}
}

func TestResultFidelityAndErrors(t *testing.T) {
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/archery/group/user_all_instances/" {
			fmt.Fprint(w, `{"status":0,"data":[{"db_type":"mysql","instance_name":"mysql"}]}`)
			return
		}
		if r.URL.Path != "/archery/query/" || r.PostFormValue("instance_name") != "mysql" ||
			r.PostFormValue("db_name") != "db" || r.PostFormValue("limit_num") != "0" {
			t.Error("查询参数不正确")
		}
		switch r.PostFormValue("sql_content") {
		case "SELECT a FROM t":
			fmt.Fprint(w, `{"status":0,"data":{"column_list":["id","id","a","b","c","d","e"],"rows":[[9223372036854775807,"000123",12.3400,"",null,true,"***"]],"query_time":0.123,"seconds_behind_master":0,"is_masked":true,"mask_rule_hit":true}}`)
		case "SELECT b FROM t":
			fmt.Fprint(w, `{"status":2,"msg":"raw-secret"}`)
		case "SELECT c FROM t":
			fmt.Fprint(w, `{"status":1,"msg":"raw-secret"}`)
		case "SELECT d FROM t":
			fmt.Fprint(w, `{"status":0,"data":{"column_list":["d"],"rows":[[]]}}`)
		default:
			t.Error("SQL 被改写")
		}
	})
	req := m.Query{Instance: "mysql", Database: "db", SQL: "SELECT a FROM t"}
	result, err := c.Query(t.Context(), req)
	if err != nil || len(result.Rows) != 1 || result.Delay != "0" || result.Duration != "0.123" || !result.Masked || !result.RuleHit {
		t.Fatal(result, err)
	}
	expected := []string{"9223372036854775807", "000123", "12.3400", "", "", "true", "***"}
	for i, v := range result.Rows[0] {
		if (v == nil) != (i == 4) || v != nil && *v != expected[i] {
			t.Errorf("第 %d 列精度或空值异常", i)
		}
	}
	for _, col := range []string{"b", "c", "d"} {
		req.SQL = "SELECT " + col + " FROM t"
		if _, err := c.Query(t.Context(), req); err == nil || strings.Contains(err.Error(), "raw-secret") || errors.Is(err, m.ErrDenied) != (col == "b") {
			t.Fatal(err)
		}
	}
}

func TestPrivilegeApplicationAndLists(t *testing.T) {
	var received atomic.Int32
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/group/user_all_instances/":
			fmt.Fprint(w, `{"status":0,"data":[{"db_type":"mysql","instance_name":"a"},{"db_type":"mysql","instance_name":"other"}]}`)
		case "/archery/queryapplylist/":
			fmt.Fprint(w, `<select id="group_name"><option value="运营&amp;分析">test</option></select><option value="other">not a group</option>`)
		case "/archery/group/instances/":
			if r.PostFormValue("group_name") != "运营&分析" || r.PostFormValue("tag_code") != "can_read" {
				t.Error("实例过滤不匹配")
			}
			fmt.Fprint(w, `{"status":0,"data":[{"instance_name":"a","db_type":"mysql"}]}`)
		case "/archery/group/auditors/":
			if r.PostFormValue("workflow_type") != "1" {
				t.Error("错误的流程类型")
			}
			fmt.Fprint(w, `{"status":0,"data":{"auditors":"1,2"}}`)
		case "/archery/query/applyforprivileges/":
			get := r.PostFormValue
			if get("title") != "测试" || get("group_name") != "运营&分析" || get("limit_num") != "50" ||
				get("workflow_auditors") != "1,2" || get("valid_date") != "2099-01-01" {
				t.Error("申请参数不正确")
			}
			switch get("priv_type") {
			case "1":
				if get("db_list[]") != "db" || get("table_list[]") != "" {
					t.Error("库级申请内容不正确")
				}
			case "2":
				if get("db_name") != "db" || get("table_list[]") != "orders" || get("db_list[]") != "" {
					t.Error("表级申请内容不正确")
				}
			default:
				t.Error("申请类型不正确")
			}
			received.Add(1)
			fmt.Fprint(w, `{"status":0,"data":[]}`)
		case "/archery/query/applylist/":
			fmt.Fprint(w, `{"total":1,"rows":[{"apply_id":"42","title":"测试","user_display":"李四","instance__instance_name":"a","db_list":"db","table_list":"orders","limit_num":50,"status":0}]}`)
		case "/archery/query/userprivileges/":
			fmt.Fprint(w, `{"total":1,"rows":[{"apply_id":42,"user_display":"王五","instance__instance_name":"a","db_name":"db","table_name":"other","limit_num":50}]}`)
		default:
			t.Errorf("未知请求 %s", r.URL.Path)
		}
	})
	groups, err := c.Groups(t.Context())
	if err != nil || !slices.Equal(groups, []string{"运营&分析"}) {
		t.Fatal(groups, err)
	}
	req := m.Application{Group: groups[0], Instance: "a", Database: "db", Title: "测试", Limit: 50, Expires: "2099-01-01"}
	if _, err := c.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	req.Table = "orders"
	if _, err := c.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	req.Instance = "other"
	if _, err := c.Apply(t.Context(), req); err == nil {
		t.Error("不得申请组外实例")
	}
	req.Group = "unknown"
	if _, err := c.Apply(t.Context(), req); err == nil {
		t.Error("不得使用不可见组")
	}
	if received.Load() != 2 {
		t.Error("申请次数异常")
	}
	list, err := c.Applications(t.Context())
	if err != nil || len(list) != 1 || list[0].Status != "待审核" || list[0].Table != "orders" || list[0].Owner != "李四" {
		t.Fatal(list, err)
	}
	if list[0].DetailURL != c.base.String()+"queryapplydetail/42/" {
		t.Fatalf("申请详情地址不正确 %q", list[0].DetailURL)
	}
	list, err = c.Privileges(t.Context())
	if err != nil || len(list) != 1 || list[0].Table != "other" || list[0].Owner != "王五" || list[0].DetailURL != "" {
		t.Fatal(list, err)
	}
}

func TestBoundedRequest(t *testing.T) {
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "999999999")
		w.WriteHeader(200)
	})
	if _, err := c.Instances(t.Context()); err == nil || !strings.Contains(err.Error(), "内存") || errors.Is(err, m.ErrResultTooLarge) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Instances(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestQueryResponseLimits(t *testing.T) {
	var requests atomic.Int32
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/archery/group/user_all_instances/" {
			fmt.Fprint(w, `{"status":0,"data":[{"db_type":"mysql","instance_name":"mysql"}]}`)
			return
		}
		if r.URL.Path != "/archery/query/" || r.UserAgent() != userAgent {
			t.Errorf("查询请求不正确 %s %s", r.URL.Path, r.UserAgent())
		}
		switch requests.Add(1) {
		case 1:
			w.Header().Set("Content-Length", fmt.Sprint(queryBytes+1))
			w.WriteHeader(http.StatusOK)
		case 2:
			// 分块传输没有 Content-Length，必须检查实际读取字节数。
			w.(http.Flusher).Flush()
			block := make([]byte, 64<<10)
			for n := queryBytes + 1; n > 0; n -= len(block) {
				if _, err := w.Write(block[:min(n, len(block))]); err != nil {
					t.Errorf("发送分块响应失败 %v", err)
					return
				}
			}
		case 3:
			fmt.Fprint(w, `{"status":0,"data":{"column_list":["id","别名"],"rows":[["00001","原文"],[null,"换行\n\"引号\""],[123.00,"\u4e2d文"]]}}`)
		default:
			t.Error("不应自动重新发起查询")
		}
	})
	req := m.Query{Instance: "mysql", Database: "db", SQL: "SELECT id, name FROM t"}
	for i := int32(1); i <= 2; i++ {
		out, err := c.Query(t.Context(), req)
		if !errors.Is(err, m.ErrResultTooLarge) || !strings.Contains(err.Error(), "32 MiB") || out.Rows != nil || requests.Load() != i {
			t.Fatalf("第 %d 次请求未正确识别超限，错误 %v，次数 %d", i, err, requests.Load())
		}
	}
	// 上一页超限不应使会话失效。行之间不得共用可修改的单元格。
	out, err := c.Query(t.Context(), req)
	if err != nil || len(out.Rows) != 3 || requests.Load() != 3 {
		t.Fatal(out, err)
	}
	if *out.Rows[0][0] != "00001" || *out.Rows[0][1] != "原文" || out.Rows[1][0] != nil ||
		*out.Rows[1][1] != "换行\n\"引号\"" || *out.Rows[2][0] != "123.00" || *out.Rows[2][1] != "中文" {
		t.Fatal("多个结果行的取值、精度或转义处理错误")
	}
}

func TestQueryDecodeBudget(t *testing.T) {
	var requests atomic.Int32
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch requests.Add(1) {
		case 1, 2:
			fmt.Fprint(w, `{"status":0,"data":{"column_list":["id"],"rows":[[1],[2]]}}`)
		case 3:
			fmt.Fprint(w, `{"data":{"column_list":["id"],"rows":[[1],[2]]},"status":2,"msg":"raw-secret"}`)
		case 4:
			fmt.Fprint(w, `{"status":0}`)
		default:
			t.Error("不应重试")
		}
	})
	ctx := t.Context()
	// 仅在测试中使用小预算，避免分配 128 MiB 的临界样本。
	const exact = 2 * (24 + 24 + 1)
	for i, tc := range []struct {
		budget int
		want   error
	}{
		{exact, nil}, {exact - 1, m.ErrResultTooLarge}, {exact - 1, m.ErrDenied}, {exact, errProtocol},
	} {
		data := queryData{Rows: wireRows{ctx: ctx, budget: tc.budget}}
		err := c.active.Load().api(ctx, http.MethodPost, "query/", nil, &data)
		if !errors.Is(err, tc.want) || requests.Load() != int32(i+1) {
			t.Fatalf("第 %d 次请求应返回 %v，得到 %v", i+1, tc.want, err)
		}
		if tc.want == m.ErrDenied && data.Rows.values != nil {
			t.Fatal("拒绝查询的响应不应解码 data")
		}
	}
}

func TestInstanceAuthorizationScope(t *testing.T) {
	var calls atomic.Int32
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/group/user_all_instances/":
			if calls.Add(1) == 1 {
				fmt.Fprint(w, `{"status":0,"data":[{"db_type":"mysql","instance_name":"reports"}]}`)
			} else {
				fmt.Fprint(w, `{"status":0,"data":[]}`)
			}
		case "/archery/instance/instance_resource/":
			if r.URL.Query().Get("instance_name") != "reports" || calls.Load() != 1 {
				t.Error("不应请求无权实例")
			}
			fmt.Fprint(w, `{"status":0,"data":["db"]}`)
		default:
			t.Error("不应请求无权实例")
		}
	})
	ctx := t.Context()
	names, err := c.Instances(ctx)
	if err != nil {
		t.Fatal(err)
	}
	names[0] = "other"
	if _, err := c.Resources(ctx, "other", "", ""); err == nil {
		t.Error("调用方不能篡改会话快照")
	}
	if _, err := c.Resources(ctx, "reports", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Describe(ctx, "reports", "db", "bad\x60"); err == nil {
		t.Error("不应提交特殊标识符")
	}
	if _, err := c.Query(ctx, m.Query{Instance: "other", Database: "test", SQL: "SELECT 1"}); err == nil {
		t.Error("不应请求无权实例")
	}
	if _, err := c.Instances(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Resources(ctx, "reports", "", ""); err == nil {
		t.Error("不应继续使用已撤销授权")
	}
	if calls.Load() != 2 {
		t.Error("重复请求了实例列表")
	}
}
