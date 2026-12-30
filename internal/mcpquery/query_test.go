package mcpquery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"archery-desktop/internal/demo"
	"archery-desktop/internal/model"
)

type recorder struct {
	*demo.Client
	queries []model.Query
	result  model.Result
	err     error
}

func (r *recorder) Query(_ context.Context, q model.Query) (model.Result, error) {
	r.queries = append(r.queries, q)
	return r.result, r.err
}

func example(t *testing.T) (Scope, *recorder) {
	t.Helper()
	client := demo.New()
	if _, err := client.Login(t.Context(), "", ""); err != nil {
		t.Fatal(err)
	}
	return Scope{Instance: "analytics-mysql", Database: "commerce", Tables: []string{"orders", "customers"}, MaxRows: 3}, &recorder{Client: client}
}

func args(extra string) json.RawMessage {
	return json.RawMessage(`{"policy_ref":"test","instance":"analytics-mysql","database":"commerce"` + extra + "}")
}

func TestDemoRead(t *testing.T) {
	scope, src := example(t)
	for _, tc := range []struct{ tool, extra, expected, excluded string }{
		{"list_tables", "", "customers", "refunds"},
		{"search_tables", `,"keyword":"OrD"`, "orders", "customers"},
		{"get_table_ddl", `,"table":"orders"`, "decimal", "COMMENT"},
		{"describe_table", `,"table":"orders"`, "PRIMARY", "订单金额"},
		{"get_table_indexes", `,"table":"orders"`, "idx_created_at", "amount"},
		{"validate_sql", `,"sql":"SELECT COUNT(*) FROM commerce.orders WHERE amount > 10"`, `"valid":true`, "SELECT"},
	} {
		got, err := Call(t.Context(), src, scope, tc.tool, args(tc.extra))
		data, _ := json.Marshal(got)
		if err != nil || !strings.Contains(string(data), tc.expected) || strings.Contains(string(data), tc.excluded) {
			t.Errorf("%s = %s, %v", tc.tool, data, err)
		}
	}
	if len(src.queries) != 0 {
		t.Fatal("校验或元数据工具运行了查询")
	}
	got, err := Call(t.Context(), src.Client, scope, "query_sql", args(`,"sql":"SELECT o.order_id, o.amount FROM orders o WHERE amount >= 100 ORDER BY amount DESC LIMIT 999"`))
	if err != nil {
		t.Fatal(err)
	}
	result := got.(model.Result)
	if len(result.Rows) != 3 || *result.Rows[0][1] != "2399.00" {
		t.Fatal(result)
	}
}

func TestRejectSQL(t *testing.T) {
	scope, src := example(t)
	for _, sql := range []string{
		"DELETE FROM orders WHERE amount = 2",
		"SELECT amount FROM orders WHERE amount = 2; SELECT 1",
		"SELECT amount FROM orders WHERE amount = 2 FOR UPDATE",
		"SELECT amount FROM orders WHERE amount = 2 LIMIT 3 OFFSET 1",
		"SELECT amount FROM orders WHERE amount = 2 LIMIT 0, 1",
		"SELECT * FROM orders WHERE amount = 2",
		"SELECT o.* FROM orders o WHERE o.amount = 2",
		"SELECT amount FROM orders",
		"SELECT amount FROM orders WHERE 1=1",
		"SELECT amount FROM orders WHERE amount=amount",
		"SELECT amount FROM orders WHERE amount=1 OR 1=1",
		"SELECT amount FROM orders WHERE amount IN (SELECT amount FROM orders)",
		"SELECT amount FROM orders WHERE amount=1 UNION SELECT amount FROM refunds",
		"SELECT amount FROM orders WHERE amount=1 ORDER BY (SELECT 1)",
		"SELECT amount FROM orders WHERE amount=1 INTO OUTFILE 'out'",
		"SELECT amount FROM orders WHERE amount=1 /*! UNION SELECT amount FROM refunds */",
		"SELECT amount FROM other.orders WHERE amount=1",
		"SELECT amount FROM Orders WHERE amount=1",
		"SELECT amount FROM refunds WHERE amount=1",
		"SELECT unknown_column FROM orders WHERE amount=1",
		"SELECT SLEEP(1) FROM orders WHERE amount=1",
		"SELECT GROUP_CONCAT(city) FROM orders WHERE amount=1",
		"EXPLAIN ANALYZE SELECT city FROM orders WHERE amount=1",
	} {
		extra, _ := json.Marshal(sql)
		if _, err := Call(t.Context(), src, scope, "query_sql", args(`,"sql":`+string(extra))); err == nil {
			t.Error(sql)
		}
	}
	if len(src.queries) != 0 {
		t.Fatal(src.queries)
	}
}

const groupArgs = `,"table":"orders","group_by":[{"field":"city","normalize":"upper_trim"}],"where":[{"field":"amount","operator":"between","value":[100,200]}]`
const joinArgs = `,"table":"orders","joins":[{"table":"customers","alias":"c","join_type":"left","on":[{"left":"base.customer","right":"c.customer"}]}],"where":[{"field":"base.order_id","operator":"eq","value":2026122500000836291}],"fields":["base.city","c.tier"]`

func TestBoundedPlan(t *testing.T) {
	for _, tc := range []struct{ tool, extra, expected string }{
		{"query_sql", `,"sql":"SELECT count(*) FROM orders WHERE (amount > 10 AND amount < 50) OR status IN ('x', 'y')"`, "COUNT("},
		{"explain_sql", `,"sql":"SELECT amount FROM orders WHERE city='杭州'"`, "EXPLAIN SELECT"},
		{"aggregate_query", groupArgs + `,"metrics":[{"function":"avg","field":"amount","precision":2,"alias":"avg_amount"}],"having":[{"field":"avg_amount","operator":"gt","value":1}],"order_by":[{"field":"avg_amount","direction":"desc"}]`, "HAVING ROUND(AVG("},
		{"find_duplicates", groupArgs, "HAVING COUNT(*) >= 2"},
		{"find_duplicates", groupArgs + `,"include_details":true,"fields":["order_id"]`, "OVER (PARTITION BY"},
		{"join_query", joinArgs, "2026122500000836291"},
		{"join_query", strings.Replace(joinArgs, "2026122500000836291", `"it's"`, 1), "'it''s'"},
	} {
		scope, src := example(t)
		scope.AllowDetails = true
		_, err := Call(t.Context(), src, scope, tc.tool, args(tc.extra))
		if err != nil || len(src.queries) != 1 {
			t.Errorf("%s = %v (%d calls)", tc.tool, err, len(src.queries))
			continue
		}
		q := src.queries[0]
		if q.Limit != 3 || !strings.HasSuffix(q.SQL, "LIMIT 3") || !strings.Contains(q.SQL, tc.expected) {
			t.Error(q)
		}
	}
}

func TestStructuredRefusals(t *testing.T) {
	scope, src := example(t)
	for _, tc := range []struct{ tool, extra string }{
		{"find_duplicates", groupArgs + `,"include_details":true,"fields":["order_id"]`},
		{"find_duplicates", strings.Replace(groupArgs, "[100,200]", "[100]", 1)},
		{"aggregate_query", groupArgs + `,"metrics":[{"function":"sum","field":"amount; SELECT 1"}]`},
		{"join_query", strings.Replace(joinArgs, "customers", "refunds", 1)},
		{"join_query", strings.Replace(joinArgs, "c.customer", "c.customer_id", 1)},
		{"join_query", strings.Replace(joinArgs, "base.order_id", "c.customer_id", 1)},
		{"join_query", strings.Replace(joinArgs, "base.customer", "c.customer", 1)},
		{"join_query", strings.Replace(joinArgs, "c.tier", "c.*", 1)},
	} {
		if _, err := Call(t.Context(), src, scope, tc.tool, args(tc.extra)); err == nil {
			t.Error(tc.extra)
		}
	}
	if len(src.queries) != 0 {
		t.Fatal(src.queries)
	}
}

func TestMetadataAndErrors(t *testing.T) {
	for _, ddl := range []string{"CREATE VIEW orders AS SELECT * FROM other", "CREATE TABLE other(id int)", "CREATE TABLE other.orders(id int)"} {
		if _, err := parseDDL("commerce", "orders", ddl); err == nil {
			t.Error(ddl)
		}
	}
	info, err := parseDDL("commerce", "orders", "CREATE TABLE orders (id INT PRIMARY KEY, state ENUM('hidden') DEFAULT 'hidden' COMMENT 'hidden')")
	data, _ := json.Marshal(info)
	if err != nil || strings.Contains(string(data), "hidden") {
		t.Fatal(string(data), err)
	}
	scope, src := example(t)
	a := args(`,"sql":"SELECT amount FROM orders WHERE amount > 0"`)
	for _, cause := range []error{model.ErrExpired, model.ErrDenied, errors.New("hidden")} {
		src.err = fmt.Errorf("hidden: %w", cause)
		_, err := Call(t.Context(), src, scope, "query_sql", a)
		if err == nil || strings.Contains(err.Error(), "hidden") || cause == model.ErrExpired && err != cause {
			t.Fatalf("%v", err)
		}
	}
	src.err = nil
	src.result = model.Result{RuleHit: true}
	if _, err := Call(t.Context(), src, scope, "query_sql", a); err == nil {
		t.Fatal("未确认脱敏仍返回结果")
	}
}

func TestScopeAndResultLimits(t *testing.T) {
	scope, src := example(t)
	a := args(`,"sql":"SELECT amount FROM orders WHERE amount > 0 LIMIT 1"`)
	for _, change := range []func(*Scope){
		func(s *Scope) { s.Tables = nil },
		func(s *Scope) { s.Instance = "elsewhere" },
		func(s *Scope) { s.Database = "other" },
		func(s *Scope) { s.MaxRows = 0 },
	} {
		denied := scope
		change(&denied)
		if _, err := Call(t.Context(), src, denied, "query_sql", a); !errors.Is(err, errScope) {
			t.Errorf("意外的校验结果 %v", err)
		}
	}
	if len(src.queries) != 0 {
		t.Fatal(src.queries)
	}
	src.result = model.Result{Columns: []string{"amount"}, Rows: [][]*string{{nil}, {nil}}}
	value, err := Call(t.Context(), src, scope, "query_sql", a)
	if err != nil || len(value.(model.Result).Rows) != 1 || src.queries[0].Limit != 1 {
		t.Fatal(value, err)
	}
	huge := strings.Repeat("0", (2<<20)+1)
	src.result.Rows[0][0] = &huge
	if _, err := Call(t.Context(), src, scope, "query_sql", a); !errors.Is(err, model.ErrResultTooLarge) {
		t.Fatal(err)
	}
}

func TestCompositePrimaryKey(t *testing.T) {
	info, err := parseDDL("commerce", "orders", "CREATE TABLE orders (a INT, b INT, PRIMARY KEY (b, a))")
	if err != nil || info.Columns[0].Nullable || info.Columns[1].Nullable || strings.Join(info.Indexes[0].Columns, ",") != "b,a" {
		t.Fatal(info, err)
	}
}
