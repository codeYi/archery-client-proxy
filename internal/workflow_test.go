package desktop

import (
	"context"
	"errors"
	"slices"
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
		"INSERT INTO orders(id) VALUES(1); UPDATE orders SET amount=20 WHERE id=1",
		"CREATE TABLE orders_bak(id INT); CREATE INDEX idx_id ON orders_bak(id)",
	} {
		if check := a.CheckSQL(sql); check.Message != "" || !check.Change {
			t.Errorf("%s: %+v", sql, check)
		}
		if err := validateChange(sql, "commerce"); err != nil {
			t.Errorf("%s: %v", sql, err)
		}
	}
	for _, sql := range []string{
		"SELECT 1", "SELECT 'UPDATE orders'", "SELECT 1; UPDATE orders SET amount=1 WHERE id=1",
		"UPDATE reports.orders SET amount=0", "UPDATE orders SET x=1 /*! WHERE a=1 */",
		"DROP DATABASE commerce", "USE another", "UPDATE orders SET", "ALTER TABLE orders RENAME TO other.orders",
		"INSERT INTO orders(id) VALUES(1); UPDATE reports.orders SET id=2 WHERE id=1",
	} {
		if err := validateChange(sql, "commerce"); err == nil {
			t.Errorf("unexpected change: %s", sql)
		}
	}
	for _, sql := range []string{
		"UPDATE orders SET amount = 0",
		"UPDATE orders SET amount = 0 WHERE 1 = 1",
		"UPDATE orders SET amount = 0 WHERE id = id",
		"UPDATE orders SET amount = 0 WHERE id < 5 OR id >= 5",
		"DELETE FROM orders",
		"DELETE FROM orders WHERE city LIKE '%'",
		"DROP TABLE orders",
		"TRUNCATE TABLE orders",
		"ALTER TABLE orders DROP COLUMN legacy_code",
	} {
		check := a.CheckSQL(sql)
		if check.Risk == "" || !check.Change || !check.HighRisk {
			t.Fatalf("%s: expected high risk, got %+v", sql, check)
		}
	}
	prodAudit := a.InspectChangeSQL(
		"UPDATE orders SET status='paid'; ALTER TABLE orders DROP COLUMN old_flag;",
		"commerce",
		"PROD:AuroraMySQL-8.0-AWS",
		true,
	)
	if !prodAudit.Valid || !prodAudit.HighRisk || prodAudit.StatementCount != 2 || prodAudit.SQLType != "DDL+DML" {
		t.Fatalf("unexpected prod audit: %+v", prodAudit)
	}
	wantIDs := []string{"s1_update_no_where", "s2_alter_drop_col", "ticket_mixed_ddl_dml", "ticket_prod_env", "ticket_no_backup"}
	var gotIDs []string
	for _, r := range prodAudit.Risks {
		gotIDs = append(gotIDs, r.ID)
	}
	for _, want := range wantIDs {
		if !slices.Contains(gotIDs, want) {
			t.Fatalf("missing risk %s in %v", want, gotIDs)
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
	if err != nil || !d.CanReview || d.CanExecute || d.SQL != req.SQL || !d.Audit.Valid {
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

type brokenWorkAPI struct {
	*controlled
	detail m.WorkDetail
}

func (b *brokenWorkAPI) WorkDetail(_ context.Context, _ string, _ int, _ string) (m.WorkDetail, error) {
	return b.detail, nil
}

func (b *brokenWorkAPI) ActOnWork(_ context.Context, _ string, _ m.WorkDetail, _, _ string) error {
	return nil
}

func TestStrongReviewAndExecutionGates(t *testing.T) {
	a, _ := setup(t)
	// 1. 提交无 WHERE 更新且关闭备份，审核时必须逐项勾选全部风险才允许通过。
	risky := m.Change{
		Group:    "数据分析组",
		Instance: orderQuery.Instance,
		Database: "commerce",
		SQL:      "UPDATE orders SET status = 'archived'",
		Title:    "全表归档",
		NoBackup: true,
	}
	rev, err := a.ReviewChange(risky)
	if err != nil || !rev.Audit.Valid || !rev.Audit.HighRisk || len(rev.Audit.Risks) < 2 {
		t.Fatalf("expected high-risk review, got %+v, err=%v", rev, err)
	}
	id, err := a.SubmitChange(risky, true)
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	d, err := a.WorkDetail("sql", 0, id)
	if err != nil || !d.Audit.HighRisk || len(d.Audit.Risks) < 2 {
		t.Fatalf("expected risks on work detail: %+v, err=%v", d, err)
	}
	// 未勾选风险确认 -> 强门禁拒绝通过
	if err = a.ActOnWork("sql", 0, d, "approve", "直接点通过", true); err == nil {
		t.Fatal("approved high-risk SQL without confirming risks")
	}
	// 仅勾选部分风险 -> 强门禁仍拒绝通过
	partial := d
	partial.ConfirmedRisks = []string{d.Audit.Risks[0].ID}
	if err = a.ActOnWork("sql", 0, partial, "approve", "部分勾选", true); err == nil {
		t.Fatal("approved high-risk SQL with partial risk confirmation")
	}
	// 勾选全部风险项 -> 允许审批通过
	full := d
	for _, r := range d.Audit.Risks {
		full.ConfirmedRisks = append(full.ConfirmedRisks, r.ID)
	}
	if err = a.ActOnWork("sql", 0, full, "approve", "已逐项确认全表归档与无备份风险", true); err != nil {
		t.Fatalf("expected approval after confirming all risks: %v", err)
	}

	// 2. 服务端存在语法错误的待审或待执行工单时，审核通过和执行均被强门禁硬拦截，仅允许驳回。
	badApp := New()
	stub := &brokenWorkAPI{
		controlled: &controlled{Client: nil},
		detail: m.WorkDetail{
			Item:      m.WorkItem{Key: "99", Title: "异常工单", Status: "待审批"},
			ID:        "99",
			Instance:  "PROD:mysql",
			Database:  "commerce",
			SQL:       "UPDATE orders SET amount = WHERE id = 1",
			Backup:    "是",
			CanReview: true,
		},
	}
	badApp.mu.Lock()
	badApp.current = &connection{ctx: context.Background(), cancel: func() {}, api: stub, user: "reviewer", demo: true}
	badApp.mu.Unlock()

	invalidReview, err := badApp.WorkDetail("sql", 0, "99")
	if err != nil || invalidReview.Audit.Valid || invalidReview.Audit.Error == "" {
		t.Fatalf("expected syntax failure on review detail: %+v, err=%v", invalidReview, err)
	}
	if err = badApp.ActOnWork("sql", 0, invalidReview, "approve", "放行", true); err == nil {
		t.Fatal("approved ticket with invalid SQL syntax")
	}
	if err = badApp.ActOnWork("sql", 0, invalidReview, "reject", "SQL 语法错误请修正", true); err != nil {
		t.Fatalf("expected reject to succeed on invalid syntax ticket: %v", err)
	}

	stub.detail.CanReview = false
	stub.detail.CanExecute = true
	stub.detail.Item.Status = "待执行"
	invalidExec, err := badApp.WorkDetail("changes", 0, "99")
	if err != nil || invalidExec.Audit.Valid {
		t.Fatal(invalidExec, err)
	}
	if err = badApp.ActOnWork("changes", 0, invalidExec, "execute", "", true); err == nil {
		t.Fatal("executed ticket with invalid SQL syntax")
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
