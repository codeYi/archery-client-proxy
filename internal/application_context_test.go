package desktop

import (
	"context"
	"errors"
	"slices"
	"testing"

	"archery-desktop/internal/demo"
	m "archery-desktop/internal/model"
)

func TestManualApplicationContext(t *testing.T) {
	a, s := setup(t)
	for _, tc := range []struct{ sql, db, table string }{
		{"", "commerce", "orders"},
		{"select * from refunds r", "commerce", "refunds"},
		{"select * from `reports`.`Order_Log` x", "reports", "Order_Log"},
		{"select * from orders o join refunds r using (order_id)", "commerce", ""},
		{"with t as (select * from refunds) select * from t", "commerce", ""},
		{"select 1", "commerce", ""},
		{"select * from", "commerce", ""},
		{"select * from orders; select * from refunds", "commerce", ""},
	} {
		got, err := a.ApplicationContext(orderQuery.Instance, "commerce", "orders", tc.sql)
		if err != nil || got.Database != tc.db || got.Table != tc.table || got.Incomplete ||
			!slices.Equal(got.Groups, []string{"数据分析组"}) || !slices.Equal(got.Groups, got.Matching) {
			t.Errorf("解析 %q 得到 %+v，错误 %v", tc.sql, got, err)
		}
	}
	for _, instance := range []string{"", "missing"} {
		got, err := a.ApplicationContext(instance, "", "", "")
		if err != nil || len(got.Groups) != 1 || len(got.Matching) != 0 || got.Database != "" || got.Table != "" {
			t.Errorf("不应推断未匹配的实例 %q，%+v %v", instance, got, err)
		}
	}
	if apps, err := a.Applications(); err != nil || len(apps) != 1 || s.calls.Load() != 0 {
		t.Fatal("预填不应执行 SQL 或产生申请", err)
	}
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplicationContext(orderQuery.Instance, "commerce", "orders", ""); !errors.Is(err, m.ErrExpired) {
		t.Fatal("会话结束后仍可预填", err)
	}
}

func TestDeniedApplicationContext(t *testing.T) {
	a, s := setup(t)
	req := m.Query{Instance: orderQuery.Instance, Database: "commerce", SQL: "select * from refunds"}
	r, err := a.Query("denied", req)
	if err != nil || r.Denied == nil {
		t.Fatalf("未识别只读查询被拒绝 %+v %v", r, err)
	}
	options, err := a.ApplicationContext(req.Instance, r.Denied.Database, r.Denied.Table, "")
	if err != nil || options.Database != "commerce" || options.Table != "refunds" || len(options.Matching) != 1 || options.Incomplete {
		t.Fatalf("目标错误 %+v %v", options, err)
	}
	if names, err := a.GroupInstances(options.Matching[0]); err != nil || !slices.Contains(names, req.Instance) {
		t.Fatal("实例未匹配", names, err)
	}
	if names, err := a.Resources(req.Instance, options.Database, ""); err != nil || !slices.Contains(names, options.Table) {
		t.Fatal("数据表未匹配", names, err)
	}
	if apps, err := a.Applications(); err != nil || len(apps) != 1 || s.calls.Load() != 1 {
		t.Fatal("拒绝后不应重放查询或自动申请", err)
	}
}

type permissionDeniedService struct{ *demo.Client }

func (*permissionDeniedService) Query(context.Context, m.Query) (m.Result, error) {
	return m.Result{}, m.ErrDenied
}

func TestOnlyDataQueryOffersPermissionRequest(t *testing.T) {
	a := New()
	t.Cleanup(func() { Shutdown(a) })
	if _, err := a.connect(&permissionDeniedService{demo.New()}, "", "", "", true); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{"show create table orders", "show index from orders", "show tables", "desc orders", "explain select order_id from orders"} {
		req := orderQuery
		req.SQL = sql
		r, err := a.Query("info", req)
		if !errors.Is(err, m.ErrDenied) || r.Denied != nil {
			t.Errorf("结构和计划查询被拒时仅展示错误 %q，结果 %+v 错误 %v", sql, r, err)
		}
	}
	req := orderQuery
	req.SQL = "select * from reports.orders"
	r, err := a.Query("data", req)
	if err != nil || r.Denied == nil || r.Denied.Database != "reports" || r.Denied.Table != "orders" {
		t.Fatalf("应保留实际查询引用的目标 %+v %v", r, err)
	}
}
