package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"archery-desktop/internal/config"
	"archery-desktop/internal/demo"
	m "archery-desktop/internal/model"
)

var orderQuery = m.Query{Instance: "analytics-mysql", Database: "commerce", SQL: "SELECT order_id, amount FROM orders WHERE amount >= 100 LIMIT 3"}

type controlled struct {
	*demo.Client
	expired   bool
	calls     atomic.Int32
	entered   chan struct{}
	onRefresh func(context.Context) error
}

func (c *controlled) Refresh(ctx context.Context) (m.Session, error) {
	if c.onRefresh != nil {
		if err := c.onRefresh(ctx); err != nil {
			return m.Session{}, err
		}
	}
	if c.expired {
		return m.Session{}, m.ErrExpired
	}
	return m.Session{User: "demo"}, nil
}
func (c *controlled) Query(ctx context.Context, req m.Query) (m.Result, error) {
	c.calls.Add(1)
	if c.entered != nil {
		close(c.entered)
		<-ctx.Done()
		return m.Result{}, ctx.Err()
	}
	return c.Client.Query(ctx, req)
}
func setup(t *testing.T) (*App, *controlled) {
	t.Helper()
	a := New()
	s := &controlled{Client: demo.New()}
	if _, e := a.connect(s, "", "", "", true); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { Shutdown(a) })
	return a, s
}

func TestSessionAndResultOwnership(t *testing.T) {
	a, s := setup(t)
	path := filepath.Join(t.TempDir(), "data.csv")
	a.saveDialog = func(string, string, bool) (string, error) { return path, nil }
	req := csvRequest("data")
	r, e := a.Query("a", orderQuery)
	if e != nil || len(r.Data.Rows) != 3 {
		t.Fatalf("读取失败 %v", e)
	}
	if _, e = a.StartExport("other", r.ID, req); e == nil {
		t.Fatal("跨标签导出")
	}
	id, e := a.StartExport("a", r.ID, req)
	if e != nil || id == "" {
		t.Fatal(e)
	}
	a.workers.Wait()
	assertTask(t, a, id, "completed")
	data, e := os.ReadFile(path)
	if e != nil || !strings.Contains(string(data), *r.Data.Rows[0][0]) {
		t.Fatal("导出原文丢失")
	}
	if s.calls.Load() != 1 {
		t.Fatal("导出不应重放查询")
	}
	a.Release("a")
	if _, e = a.StartExport("a", r.ID, req); e == nil {
		t.Fatal("快照未清除")
	}
	r, e = a.Query("a", orderQuery)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.Query("a", m.Query{Instance: orderQuery.Instance, Database: orderQuery.Database, SQL: "DROP TABLE t"}); e == nil || s.calls.Load() != 2 {
		t.Fatal("写语句发往服务端")
	}
	if _, e = a.StartExport("a", r.ID, req); e == nil {
		t.Fatal("失败查询不应沿用旧结果")
	}
}
func TestSessionInvalidation(t *testing.T) {
	a, s := setup(t)
	r, e := a.Query("a", orderQuery)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := a.Demo(); e == nil {
		t.Fatal("不允许在登录期间切换用户")
	}
	s.expired = true
	if _, e = a.Refresh(); !errors.Is(e, m.ErrExpired) {
		t.Fatal(e)
	}
	if _, e = a.Instances(); !errors.Is(e, m.ErrExpired) {
		t.Fatal(e)
	}
	if _, e = a.Demo(); e != nil {
		t.Fatal(e)
	}
	if _, e = a.StartExport("a", r.ID, csvRequest("old")); e == nil || !strings.Contains(e.Error(), "结果已失效") {
		t.Fatal("跨会话复用了结果")
	}
}
func TestCancel(t *testing.T) {
	a, s := setup(t)
	s.entered = make(chan struct{})
	done := make(chan error, 1)
	go func() { _, e := a.Query("a", orderQuery); done <- e }()
	select {
	case <-s.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("查询未开始")
	}
	if _, e := a.Query("a", orderQuery); e == nil {
		t.Fatal("同一标签重复提交")
	}
	a.Release("a")
	select {
	case e := <-done:
		if e == nil || !strings.Contains(e.Error(), "停止等待") {
			t.Fatal(e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("请求未取消")
	}
}
func TestDemoFlow(t *testing.T) {
	a := New()
	if _, e := a.Login("https://example.invalid", "u", "", false); e == nil {
		t.Fatal("缺少只读确认")
	}
	if _, e := a.Demo(); e != nil {
		t.Fatal(e)
	}
	if r, e := a.Query("a", m.Query{Instance: orderQuery.Instance, Database: orderQuery.Database, SQL: "select * from refunds"}); e != nil || r.Denied == nil || r.Denied.Table != "refunds" || r.ID != "" {
		t.Fatalf("权限判断 %v", e)
	}
	inst, e := a.Instances()
	if e != nil || len(inst) != 1 {
		t.Fatal(e)
	}
	if list, e := a.Resources(inst[0], "", ""); e != nil || len(list) != 2 {
		t.Fatal(e)
	}
	if ddl, e := a.Describe(inst[0], "commerce", "orders"); e != nil || !strings.Contains(ddl, "PRIMARY KEY") {
		t.Fatal(e)
	}
	g, e := a.Groups()
	if e != nil || len(g) == 0 {
		t.Fatal(e)
	}
	if names, err := a.GroupInstances(g[0]); err != nil || !reflect.DeepEqual(names, inst) {
		t.Fatal("演示组实例不匹配", names, err)
	}
	if names, err := a.GroupInstances("未知组"); err == nil || len(names) != 0 {
		t.Fatal("不应显示其他组的实例", names, err)
	}
	req := m.Application{Group: g[0], Instance: inst[0], Database: "commerce", Table: "refunds", Title: "核对退款", Limit: 10, Expires: time.Now().AddDate(0, 0, 2).Format(time.DateOnly)}
	if receipt, err := a.Apply(req, false); err == nil || receipt != (m.ApplicationReceipt{}) {
		t.Fatal("未经确认提交")
	}
	receipt, err := a.Apply(req, true)
	if err != nil || receipt.DetailURL == "" || receipt.ListURL == "" {
		t.Fatal(receipt, err)
	}
	items, e := a.Applications()
	if e != nil || len(items) != 2 || items[0].Title != req.Title || items[0].DetailURL != receipt.DetailURL {
		t.Fatal(e)
	}
	if progress, err := a.ApplicationProgress(items[0].ApplyID); err != nil || progress.Status != "待审核" || progress.Flow == "" {
		t.Fatalf("演示申请进度不正确 %+v %v", progress, err)
	}
	if items, e := a.Privileges(); e != nil || len(items) == 0 {
		t.Fatal(e)
	}
	if e = a.SaveFavorites([]config.Favorite{{Alias: "别名", SQL: "SELECT 1"}}); e != nil {
		t.Fatal(e)
	}
	if got, e := a.Favorites(); e != nil || len(got) != 1 {
		t.Fatal(e)
	}
	if e = a.Logout(); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Demo(); e != nil {
		t.Fatal(e)
	}
	if got, e := a.Favorites(); e != nil || len(got) != 0 {
		t.Fatal("演示收藏不应落盘")
	}
	if _, err := a.ApplicationProgress(items[0].ApplyID); err == nil {
		t.Fatal("新会话不应读取上次演示的申请")
	}
}

func TestDemoDatabasePreferences(t *testing.T) {
	a, _ := setup(t)
	check := func(instance string, want []string) {
		t.Helper()
		got, err := a.DatabasePreferences(instance)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("实例 %q 期望 %#v，得到 %#v，错误 %v", instance, want, got, err)
		}
	}
	if _, err := a.DatabasePreferences(""); err == nil || a.SaveDatabasePreferences(" ", nil) == nil {
		t.Fatal("不可接受空实例")
	}
	check("a", nil)
	names := []string{"commerce"}
	if err := a.SaveDatabasePreferences("a", names); err != nil {
		t.Fatal(err)
	}
	names[0] = "reports"
	check("a", []string{"commerce"})
	copyOfNames, err := a.DatabasePreferences("a")
	if err != nil {
		t.Fatal(err)
	}
	copyOfNames[0] = "reports"
	if err := a.SaveDatabasePreferences("b", []string{}); err != nil {
		t.Fatal(err)
	}
	check("b", []string{})
	check("a", []string{"commerce"})
	if err := a.SaveDatabasePreferences("a", nil); err != nil {
		t.Fatal(err)
	}
	check("a", nil)
	check("b", []string{})
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DatabasePreferences("b"); !errors.Is(err, m.ErrExpired) {
		t.Fatal("登出后还可读取偏好")
	}
	if _, err := a.Demo(); err != nil {
		t.Fatal(err)
	}
	check("b", nil)
}
