package archery

import (
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	m "archery-desktop/internal/model"
)

const auditItem = `{"total":1,"rows":[{"audit_id":9007199254740993,"workflow_title":"变更订单","workflow_type":2,"create_user_display":"李明","group_name":"商城","current_status":0,"current_audit":"5"}]}`
const changeHTML = `<input type="hidden" id="editSqlContent" value="UPDATE orders SET amount=10 WHERE id &lt; 3;">
<h4>审批流</h4><h5><span>DBA</span></h5>
<table><tr class="success"><td>李明</td><td>write</td><td>shop</td><td></td><td></td><td></td><td>是</td><td><span id="workflow_detail_status">%s</span></td><td>商城</td><td>DML</td></tr></table>`

func TestWorkflowRoutes(t *testing.T) {
	for _, action := range []string{"approve", "reject", "execute"} {
		t.Run(action, func(t *testing.T) {
			kind, key, status := "sql", "9007199254740993", "workflow_manreviewing"
			if action == "execute" {
				kind, key, status = "changes", "37", "workflow_review_pass"
			}
			var posts atomic.Int32
			c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/archery/workflow/list/":
					if kind != "sql" || r.PostFormValue("workflow_type") != "2" || r.PostFormValue("offset") != "20" {
						t.Error("invalid personal work page")
					}
					fmt.Fprint(w, auditItem)
				case "/archery/sqlworkflow_list/":
					if kind != "changes" {
						t.Error("wrong list")
					}
					fmt.Fprint(w, `{"total":1,"rows":[{"id":37,"workflow_name":"变更订单","status":"workflow_review_pass"}]}`)
				case "/archery/workflow/9007199254740993/":
					http.Redirect(w, r, "/detail/37/", 302)
				case "/archery/detail/37/":
					fmt.Fprintf(w, changeHTML, status)
					for _, op := range []string{"passed", "cancel", "execute"} {
						fmt.Fprintf(w, `<form method="post" action="/%s/"><input type="hidden" name="workflow_id" value="37"><input type="hidden" name="mode" value="auto"></form>`, op)
					}
				case "/archery/passed/", "/archery/cancel/", "/archery/execute/":
					posts.Add(1)
					if r.Header.Get("X-CSRFToken") != "newCSRF" || r.PostFormValue("workflow_id") != "37" {
						t.Error("wrong business id or missing CSRF")
					}
					switch action {
					case "approve":
						if r.URL.Path != "/archery/passed/" || r.PostFormValue("audit_remark") != "核对" {
							t.Error("wrong approval")
						}
					case "reject":
						if r.URL.Path != "/archery/cancel/" || r.PostFormValue("cancel_remark") != "核对" {
							t.Error("wrong rejection")
						}
					case "execute":
						if r.URL.Path != "/archery/execute/" || r.PostFormValue("mode") != "auto" {
							t.Error("wrong execution")
						}
					}
					http.Redirect(w, r, "/archery/detail/37/", 302)
				default:
					t.Errorf("unexpected request %s", r.URL)
				}
			})
			d, e := c.WorkDetail(t.Context(), kind, 20, key)
			if e != nil || d.ID != "37" || d.Database != "shop" || d.SQL != "UPDATE orders SET amount=10 WHERE id < 3;" || d.CanReview != (kind == "sql") || d.CanExecute != (kind == "changes") {
				t.Fatal(d, e)
			}
			if err := c.ActOnWork(t.Context(), kind, d, action, "核对"); err != nil || posts.Load() != 1 {
				t.Fatal(err, posts.Load())
			}
		})
	}
}

func TestAccessApprovalUsesFullScope(t *testing.T) {
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/workflow/list/":
			if r.PostFormValue("workflow_type") != "1" {
				t.Error("wrong filter")
			}
			fmt.Fprint(w, `{"total":1,"rows":[{"audit_id":20,"workflow_title":"查订单","workflow_type":1,"current_status":0}]}`)
		case "/archery/workflow/20/":
			http.Redirect(w, r, "/queryapplydetail/53/", 302)
		case "/archery/queryapplydetail/53/":
			for _, state := range []string{"1", "2"} {
				fmt.Fprintf(w, `<form method="post" action="/query/privaudit/"><input type="hidden" name="apply_id" value="53"><input type="hidden" name="audit_status" value="%s"></form>`, state)
			}
		case "/archery/query/applylist/":
			if r.PostFormValue("search") != "查订单" {
				t.Error("missing title")
			}
			fmt.Fprint(w, `{"total":1,"rows":[{"apply_id":"53","title":"查订单","instance__instance_name":"read","priv_type":2,"db_list":"shop","table_list":"orders,products","valid_date":"2030-12-31","limit_num":100,"status":0}]}`)
		case "/archery/query/privaudit/":
			if r.PostFormValue("apply_id") != "53" || r.PostFormValue("audit_status") != "2" || r.PostFormValue("audit_remark") != "缩小范围" {
				t.Error("wrong fields")
			}
			http.Redirect(w, r, "/queryapplydetail/53/", 302)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	d, err := c.WorkDetail(t.Context(), "access", 0, "20")
	if err != nil || d.Tables != "orders,products" || !d.CanReview || d.ID != "53" || d.Limit != 100 {
		t.Fatal(d, err)
	}
	if err = c.ActOnWork(t.Context(), "access", d, "reject", "缩小范围"); err != nil {
		t.Fatal(err)
	}
}

func TestActionFailsClosed(t *testing.T) {
	for _, target := range []string{"https://other.invalid/detail/37/", "/detail/11/", "/queryapplydetail/37/", "/login/", "", "broken"} {
		t.Run(target, func(t *testing.T) {
			var calls atomic.Int32
			c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/archery/execute/" {
					t.Error("followed redirect")
				}
				calls.Add(1)
				switch target {
				case "":
					fmt.Fprint(w, `<h4>内部错误</h4>`)
				case "broken":
					w.Header().Set("Content-Length", "256")
					fmt.Fprint(w, "partial")
				default:
					http.Redirect(w, r, target, 302)
				}
			})
			err := c.ActOnWork(t.Context(), "changes", m.WorkDetail{ID: "37", CanExecute: true}, "execute", "")
			if calls.Load() != 1 || err == nil || errors.Is(err, m.ErrExpired) != (target == "/login/") {
				t.Fatal(err, calls.Load())
			}
		})
	}
}

func TestCannotUseUnlistedApprovalOrWrongForms(t *testing.T) {
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/workflow/list/":
			fmt.Fprint(w, auditItem)
		case "/archery/workflow/9007199254740993/":
			http.Redirect(w, r, "/detail/37/", 302)
		case "/archery/detail/37/":
			fmt.Fprintf(w, changeHTML, "workflow_manreviewing")
			fmt.Fprint(w, `<form method="post" action="/passed/"><input type="hidden" name="workflow_id" value="38"></form><form method="post" action="/cancel/"><input type="hidden" name="workflow_id" value="37"></form>`)
		default:
			t.Errorf("unexpected endpoint %s", r.URL)
		}
	})
	if _, err := c.WorkDetail(t.Context(), "sql", 0, "../1"); err == nil {
		t.Fatal("unlisted key")
	}
	d, err := c.WorkDetail(t.Context(), "sql", 0, "9007199254740993")
	if err != nil || d.CanReview || d.CanExecute {
		t.Fatal(d, err)
	}
}
