package desktop

import (
	"errors"
	"strings"
	"testing"
	"time"

	m "archery-desktop/internal/model"
)

func TestCheckSQLAndChangeScope(t *testing.T) {
	a := New()
	for _, sql := range []string{
		"INSERT INTO orders(id) VALUES(1)", "REPLACE INTO orders(id) VALUES(2)",
		"UPDATE commerce.orders SET id=3 WHERE id=2", "DELETE FROM orders WHERE id=1",
		"CREATE TABLE orders(id INT)", "ALTER TABLE orders ADD COLUMN price INT",
		"CREATE INDEX idx_price ON orders(price)", "DROP INDEX idx_price ON orders",
	} {
		if check := a.CheckSQL(sql); check.Message != "" || !check.Change {
			t.Errorf("%s: %+v", sql, check)
		}
		if err := validateChange(sql, "commerce"); err != nil {
			t.Errorf("%s: %v", sql, err)
		}
	}
	for _, sql := range []string{
		"SELECT 1", "SELECT 'UPDATE orders'", "INSERT INTO orders VALUES (1); DELETE FROM orders",
		"UPDATE reports.orders SET amount=0", "UPDATE orders SET x=1 /*! WHERE a=1 */",
		"DROP DATABASE commerce", "USE another", "UPDATE orders SET", "ALTER TABLE orders RENAME TO other.orders",
	} {
		if err := validateChange(sql, "commerce"); err == nil {
			t.Errorf("unexpected change: %s", sql)
		}
	}
	for _, sql := range []string{"UPDATE orders SET amount = 0", "DELETE FROM orders", "DROP TABLE orders", "TRUNCATE TABLE orders"} {
		if check := a.CheckSQL(sql); check.Risk == "" || !check.Change {
			t.Fatal(sql, check)
		}
	}
	if check := a.CheckSQL("select '中文';\nselect * FRM orders"); check.Line != 2 || check.Column < 1 || check.Message == "" || strings.Contains(check.Message, "orders") {
		t.Fatal(check)
	}
	if check := a.CheckSQL("SELECT ';';\nSELECT 2"); check.Message != "" || check.Change {
		t.Fatal(check)
	}
	if check := a.CheckSQL(strings.Repeat("x", 256*1024+1)); check.Message == "" {
		t.Fatal("oversized text")
	}
}

func TestChangeLifecycle(t *testing.T) {
	a, s := setup(t)
	req := m.Change{Group: "数据分析组", Instance: orderQuery.Instance, Database: "commerce", SQL: "UPDATE orders SET amount=50 WHERE order_id=10", Title: "更新金额"}
	if _, err := a.Query("t", m.Query{Instance: req.Instance, Database: req.Database, SQL: req.SQL}); err == nil || s.calls.Load() != 0 {
		t.Fatal("write dispatched via query")
	}
	if _, err := a.SubmitChange(req, true); err == nil {
		t.Fatal("missing review")
	}
	if _, err := a.ReviewChange(req); err != nil {
		t.Fatal(err)
	}
	edited := req
	edited.SQL = "DELETE FROM orders"
	if _, err := a.SubmitChange(edited, true); err == nil {
		t.Fatal("submitted different SQL")
	}
	if _, err := a.ReviewChange(req); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SubmitChange(req, false); err == nil {
		t.Fatal("unconfirmed submit")
	}
	id, err := a.SubmitChange(req, true)
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	if _, err := a.SubmitChange(req, true); err == nil {
		t.Fatal("replayed submit")
	}
	count, err := a.WorkPage("sql", 0, true)
	if err != nil || count.Total != 2 || len(count.Rows) > 0 {
		t.Fatal(count, err)
	}
	d, err := a.WorkDetail("sql", 0, id)
	if err != nil || !d.CanReview || d.CanExecute || d.SQL != req.SQL {
		t.Fatal(d, err)
	}
	if err = a.ActOnWork("sql", 0, d, "execute", "", true); err == nil {
		t.Fatal("executed before approval")
	}
	if err = a.ActOnWork("sql", 0, d, "reject", " ", true); err == nil {
		t.Fatal("missing rejection reason")
	}
	if err = a.ActOnWork("sql", 0, d, "approve", "", false); err == nil {
		t.Fatal("unconfirmed approval")
	}
	changed := d
	changed.SQL = "different"
	if err = a.ActOnWork("sql", 0, changed, "approve", "", true); err == nil {
		t.Fatal("stale detail")
	}
	if err = a.ActOnWork("sql", 0, d, "approve", "已核对", true); err != nil {
		t.Fatal(err)
	}
	if err = a.ActOnWork("sql", 0, d, "approve", "", true); err == nil {
		t.Fatal("duplicate approval")
	}
	approved, err := a.WorkDetail("changes", 0, id)
	if err != nil || !approved.CanExecute || approved.CanReview || approved.Item.Status != "待执行" {
		t.Fatal(approved, err)
	}
	if err = a.ActOnWork("changes", 0, approved, "execute", "", true); err != nil {
		t.Fatal(err)
	}
	if err = a.ActOnWork("changes", 0, approved, "execute", "", true); err == nil {
		t.Fatal("duplicate execution")
	}
	completed, err := a.WorkDetail("changes", 0, id)
	if err != nil || completed.CanExecute || completed.Item.Status != "执行完成" {
		t.Fatal(completed, err)
	}
	if _, err = a.ReviewChange(req); err != nil {
		t.Fatal(err)
	}
	if err = a.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err = a.WorkPage("sql", 0, false); !errors.Is(err, m.ErrExpired) {
		t.Fatal(err)
	}
	if _, err = a.Demo(); err != nil {
		t.Fatal(err)
	}
	if _, err = a.SubmitChange(req, true); err == nil {
		t.Fatal("reused prior session review")
	}
}

func TestAccessReview(t *testing.T) {
	a, _ := setup(t)
	req := m.Application{Group: "数据分析组", Instance: orderQuery.Instance, Database: "commerce", Table: "orders", Title: "核对", Limit: 50, Expires: time.Now().AddDate(0, 0, 1).Format(time.DateOnly)}
	if _, err := a.Apply(req, true); err != nil {
		t.Fatal(err)
	}
	page, err := a.WorkPage("access", 0, false)
	if err != nil || page.Total != 1 {
		t.Fatal(page, err)
	}
	d, err := a.WorkDetail("access", 0, page.Rows[0].Key)
	if err != nil || !d.CanReview || d.Tables != "orders" || d.Limit != 50 {
		t.Fatal(d, err)
	}
	if err = a.ActOnWork("access", 0, d, "reject", "请缩小范围", true); err != nil {
		t.Fatal(err)
	}
	if page, err = a.WorkPage("access", 0, true); err != nil || page.Total != 0 {
		t.Fatal(page, err)
	}
	if p, err := a.ApplicationProgress(d.ID); err != nil || p.Status != "审核不通过" {
		t.Fatal(p, err)
	}
}
