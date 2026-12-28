package demo

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	m "archery-desktop/internal/model"
)

func TestOfflineQuery(t *testing.T) {
	c := New()
	session, err := c.Login(t.Context(), "", "")
	if err != nil || session.User != "demo" {
		t.Fatal(session, err)
	}
	run := func(sql string) (m.Result, error) {
		return c.Query(t.Context(), m.Query{Instance: "analytics-mysql", Database: "commerce", SQL: sql})
	}
	initial, err := run("SELECT order_id, customer, city, status, amount, created_at FROM orders ORDER BY created_at DESC LIMIT 100;")
	if err != nil || len(initial.Rows) != 24 || len(initial.Columns) != 6 || *initial.Rows[0][0] != "2026122500000836291" {
		t.Fatal(err, initial)
	}
	for _, test := range []struct {
		sql   string
		count int
		first string
	}{
		{"SELECT * FROM `commerce`.`orders` LIMIT 10", 10, "2026122500000836291"},
		{"SELECT order_id FROM orders WHERE order_id = 2026122500000836254", 1, "2026122500000836254"},
		{"SELECT o.status FROM orders AS o WHERE o.status = '已付款' LIMIT 3", 3, "已付款"},
		{"SELECT amount FROM orders WHERE amount >= 1000 ORDER BY amount DESC LIMIT 1 OFFSET 1", 1, "2399.00"},
		{"SELECT amount FROM orders WHERE amount > 99990", 0, ""},
		{"SELECT COUNT(*) AS total FROM orders", 1, "24"},
		{"SELECT * FROM products LIMIT 0", 0, ""},
		{"SELECT * FROM customers LIMIT 1", 1, "61001"},
		{"SELECT 1 AS ping", 1, "1"},
		{"SHOW TABLES", 4, "orders"},
		{"SHOW DATABASES", 2, "commerce"},
		{"SHOW CREATE TABLE products", 1, "products"},
	} {
		r, err := run(test.sql)
		if err != nil || len(r.Rows) != test.count || test.count > 0 && (r.Rows[0][0] == nil || *r.Rows[0][0] != test.first) {
			t.Errorf("查询 %s 未符合预期，行数 %d，错误 %v", test.sql, len(r.Rows), err)
		}
	}
	for _, sql := range []string{"SELECT * FROM orders JOIN products", "SELECT * FROM invalid", "SELECT * FROM orders WHERE status LIKE '已%'", "SELECT fake FROM orders", "DELETE FROM orders", "SELECT * FROM orders GROUP BY city", "SELECT 1; SELECT 2"} {
		if _, err := run(sql); err == nil {
			t.Errorf("不应静默忽略不支持的语法 %s", sql)
		}
	}
	if _, err := run("SELECT * FROM refunds"); !errors.Is(err, m.ErrDenied) {
		t.Fatal(err)
	}
}

func TestOfflineCatalogAndGrant(t *testing.T) {
	c := New()
	ctx := t.Context()
	if _, err := c.Login(ctx, "", ""); err != nil {
		t.Fatal(err)
	}
	dbs, err := c.Resources(ctx, instanceName, "", "")
	if err != nil || !slices.Contains(dbs, "commerce") {
		t.Fatal(dbs, err)
	}
	for _, db := range dbs {
		tables, err := c.Resources(ctx, instanceName, db, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, table := range tables {
			cols, err := c.Resources(ctx, instanceName, db, table)
			if err != nil {
				t.Fatal(err)
			}
			ddl, err := c.Describe(ctx, instanceName, db, table)
			if err != nil || !strings.Contains(ddl, "PRIMARY KEY") {
				t.Fatal(ddl, err)
			}
			for _, name := range cols {
				if !strings.Contains(ddl, name) {
					t.Fatal(name)
				}
			}
		}
	}
	grants, err := c.Privileges(ctx)
	if err != nil || len(grants) != 4 {
		t.Fatal(grants, err)
	}
	groups, err := c.Groups(ctx)
	if err != nil || len(groups) == 0 {
		t.Fatal(err)
	}
	req := m.Application{Group: groups[0], Instance: instanceName, Database: "commerce", Table: "refunds", Title: "演示", Limit: 100, Expires: time.Now().AddDate(0, 1, 0).Format(time.DateOnly)}
	receipt, err := c.Apply(ctx, req)
	if err != nil || receipt.DetailURL != "https://archery.example.invalid/queryapplydetail/2/" || receipt.ListURL != "https://archery.example.invalid/queryapplylist/" {
		t.Fatal(receipt, err)
	}
	if _, err := c.Apply(ctx, req); err == nil {
		t.Fatal("不应接受重复演示申请")
	}
	list, err := c.Applications(ctx)
	if err != nil || len(list) != 2 || list[0].DetailURL != receipt.DetailURL || list[0].Status != "待审核" || list[0].Table != "refunds" {
		t.Fatal(list, err)
	}
	if err := c.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Applications(ctx); !errors.Is(err, m.ErrExpired) {
		t.Fatal("登出后不可见申请")
	}
	if _, err := c.Login(ctx, "", ""); err != nil {
		t.Fatal(err)
	}
	if l, _ := c.Applications(ctx); len(l) != 1 {
		t.Fatal("模拟申请不应保留到下一次会话")
	}
}
