package desktop

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"archery-desktop/internal/demo"
	m "archery-desktop/internal/model"
)

// 用内存服务走普通会话分支，测试中不创建 HTTP 客户端或连接数据库。
type countsService struct {
	*demo.Client
	query func(context.Context, m.Query) (m.Result, error)
}

func (c *countsService) Query(ctx context.Context, q m.Query) (m.Result, error) {
	return c.query(ctx, q)
}

func setupCounts(t *testing.T, query func(context.Context, m.Query) (m.Result, error)) *App {
	t.Helper()
	a := New()
	if _, err := a.connect(&countsService{demo.New(), query}, "https://example.invalid", "", "", false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown(a) })
	return a
}

func countsResult(db, tables, views string) m.Result {
	return m.Result{Columns: []string{"current_db", "base_tables", "views"}, Rows: [][]*string{{&db, &tables, &views}}}
}

func TestTableCountsQueryAndSnapshotIsolation(t *testing.T) {
	const database = "订单'汇总"
	const wantSQL = `SELECT DATABASE() AS current_db, COUNT(CASE WHEN TABLE_TYPE='BASE TABLE' THEN 1 END) AS base_tables, COUNT(CASE WHEN TABLE_TYPE IN ('VIEW','SYSTEM VIEW') THEN 1 END) AS views FROM information_schema.TABLES WHERE TABLE_SCHEMA=DATABASE()`
	var calls int
	a := setupCounts(t, func(_ context.Context, q m.Query) (m.Result, error) {
		if q == orderQuery {
			return countsResult("commerce", "10", "20"), nil
		}
		calls++
		if q != (m.Query{Instance: "analytics-mysql", Database: database, SQL: wantSQL, Limit: 1}) {
			t.Fatalf("核对请求未按约定发送，%+v", q)
		}
		return countsResult(database, "2", "1"), nil
	})
	r, err := a.Query("a", orderQuery)
	if err != nil || r.ID == "" || calls != 0 {
		t.Fatal("普通查询不应自动核对表数", err)
	}
	for _, args := range [][2]string{{" ", "db"}, {"instance", ""}} {
		if _, err := a.TableCounts(args[0], args[1]); err == nil {
			t.Fatal("实例和库名不能为空")
		}
	}
	got, err := a.TableCounts("analytics-mysql", database)
	if err != nil || got != (TableCounts{Tables: 2, Views: 1}) || calls != 1 {
		t.Fatalf("表数或请求次数异常，%+v，%d，%v", got, calls, err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.current
	if len(c.queries) != 0 || len(c.results) != 1 || c.results["a"].id != r.ID || c.cachedBytes() != size(r.Data) {
		t.Fatal("核对占用了查询位置、改写了标签或创建了额外快照")
	}
}

func TestTableCountsRejectUnreliableResults(t *testing.T) {
	cases := []struct {
		name   string
		modify func(*m.Result)
	}{
		{"脱敏", func(r *m.Result) { r.Masked = true }},
		{"命中脱敏规则", func(r *m.Result) { r.RuleHit = true }},
		{"库名大小写不同", func(r *m.Result) { *r.Rows[0][0] = "DB" }},
		{"列次序错误", func(r *m.Result) { r.Columns[1], r.Columns[2] = r.Columns[2], r.Columns[1] }},
		{"无行", func(r *m.Result) { r.Rows = nil }},
		{"多行", func(r *m.Result) { r.Rows = append(r.Rows, r.Rows[0]) }},
		{"缺列", func(r *m.Result) { r.Rows[0] = r.Rows[0][:2] }},
		{"库名为空", func(r *m.Result) { r.Rows[0][0] = nil }},
		{"表数为空", func(r *m.Result) { r.Rows[0][1] = nil }},
		{"视图数为空", func(r *m.Result) { r.Rows[0][2] = nil }},
		{"空文本", func(r *m.Result) { *r.Rows[0][2] = "" }},
		{"负数", func(r *m.Result) { *r.Rows[0][1] = "-1" }},
		{"小数", func(r *m.Result) { *r.Rows[0][2] = "1.5" }},
		{"遮蔽文本", func(r *m.Result) { *r.Rows[0][1] = "***" }},
		{"整数超出范围", func(r *m.Result) { *r.Rows[0][1] = "18446744073709551616" }},
		{"总数超出前端精度", func(r *m.Result) { *r.Rows[0][1] = "9007199254740991" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := countsResult("db", "2", "1")
			tc.modify(&r)
			a := setupCounts(t, func(context.Context, m.Query) (m.Result, error) { return r, nil })
			if got, err := a.TableCounts("instance", "db"); err == nil || got != (TableCounts{}) {
				t.Fatalf("无效响应不能视为有效统计，%+v，%v", got, err)
			}
		})
	}
}

func TestTableCountsFailuresAndZero(t *testing.T) {
	var responseErr error
	a := setupCounts(t, func(context.Context, m.Query) (m.Result, error) { return countsResult("db", "0", "0"), responseErr })
	for _, failure := range []error{m.ErrDenied, context.DeadlineExceeded, nil, m.ErrExpired} {
		responseErr = failure
		got, err := a.TableCounts("instance", "db")
		if !errors.Is(err, failure) || got != (TableCounts{}) {
			t.Fatalf("期望 %v，实际 %+v，%v", failure, got, err)
		}
		if failure != m.ErrExpired && len(a.current.queries) != 0 {
			t.Fatal("核对失败后未归还查询位置")
		}
	}
	responseErr = nil
	if _, err := a.TableCounts("instance", "db"); !errors.Is(err, m.ErrExpired) {
		t.Fatal("会话失效后不能继续查询", err)
	}
}

func TestTableCountsDemoUsesOnlyLocalResources(t *testing.T) {
	a, s := setup(t)
	for db, want := range map[string]int{"commerce": 4, "reports": 1} {
		got, err := a.TableCounts(orderQuery.Instance, db)
		if err != nil || got != (TableCounts{Tables: want}) {
			t.Fatalf("演示库 %q 得到 %+v，%v", db, got, err)
		}
	}
	if _, err := a.TableCounts(orderQuery.Instance, "missing"); err == nil {
		t.Fatal("不存在的演示库不能返回零")
	}
	if s.calls.Load() != 0 {
		t.Fatal("演示核对应只读取目录")
	}
}

func TestTableCountsSharesConcurrencyAndDiscardsLateResults(t *testing.T) {
	entered := make(chan struct{}, 3)
	done := make(chan error, 3)
	var calls atomic.Int32
	a := setupCounts(t, func(ctx context.Context, q m.Query) (m.Result, error) {
		if calls.Add(1) > 3 {
			return m.Result{}, errors.New("超出上限的请求到达服务")
		}
		entered <- struct{}{}
		<-ctx.Done()
		// 即使服务忽略取消并返回成功，旧会话也不得向新会话交付结果。
		return countsResult(q.Database, "2", "1"), nil
	})
	for _, tab := range []string{"a", "b"} {
		go func() { _, err := a.Query(tab, orderQuery); done <- err }()
	}
	go func() { _, err := a.TableCounts("instance", "db"); done <- err }()
	for range 3 {
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			t.Fatal("未同时运行两次标签查询和一次核对")
		}
	}
	if _, err := a.TableCounts("instance", "db"); err == nil {
		t.Fatal("核对未遵守并发上限")
	}
	if _, err := a.Query("c", orderQuery); err == nil || calls.Load() != 3 {
		t.Fatal("核对未与标签查询共用并发上限")
	}
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Demo(); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		select {
		case err := <-done:
			if !errors.Is(err, m.ErrExpired) {
				t.Fatal("旧会话结果仍可用", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("登出未取消请求")
		}
	}
	if len(a.current.queries) != 0 || len(a.current.results) != 0 {
		t.Fatal("新会话继承了旧查询")
	}
}
