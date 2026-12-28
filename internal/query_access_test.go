package desktop

import (
	"errors"
	"testing"

	m "archery-desktop/internal/model"
)

func TestQueryAccessMetadataOnly(t *testing.T) {
	a, s := setup(t)
	list, err := a.QueryAccess()
	if err != nil || !list.Complete || len(list.Grants) == 0 || s.calls.Load() != 0 {
		t.Fatalf("授权读取不应执行 SQL %+v %v", list, err)
	}
	orders := false
	for _, g := range list.Grants {
		if g.Instance != orderQuery.Instance || g.Limit < 1 || g.Expires == "" || g.Table == "refunds" {
			t.Errorf("错误授权 %+v", g)
		}
		if g.Database == "commerce" && g.Table == "orders" {
			orders = true
		}
	}
	if !orders {
		t.Fatal("缺少 orders 授权")
	}
	if err = a.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err = a.QueryAccess(); !errors.Is(err, m.ErrExpired) {
		t.Fatal(err)
	}
}

func TestQueryAccessOnlyRecordsData(t *testing.T) {
	a, _ := setup(t)
	for _, tc := range []struct{ sql, table string }{
		{"SHOW CREATE TABLE orders", ""},
		{"SHOW TABLES", ""},
		{"SELECT 1", ""},
		{"SELECT order_id FROM orders LIMIT 1", "orders"},
		{"SELECT order_id FROM commerce.orders LIMIT 1", "orders"},
	} {
		req := orderQuery
		req.SQL = tc.sql
		r, err := a.Query("sample", req)
		if err != nil {
			t.Fatal(err)
		}
		if tc.table == "" && r.Queried != nil || tc.table != "" && (r.Queried == nil || r.Queried.Database != "commerce" || r.Queried.Table != tc.table) {
			t.Errorf("查询目标错误 %q %+v", tc.sql, r.Queried)
		}
	}
}
