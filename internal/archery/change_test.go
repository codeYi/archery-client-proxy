package archery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	m "archery-desktop/internal/model"
)

func TestWriteTargetCheckAndCreate(t *testing.T) {
	var submits atomic.Int32
	var changed, blocked atomic.Bool
	req := m.Change{Group: "A&B", Instance: "write", Database: "shop", Title: "订单", SQL: "UPDATE orders SET amount=20 WHERE id=1"}
	client := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.Header.Get("X-CSRFToken") != "newCSRF" {
			t.Error("missing CSRF")
		}
		switch r.URL.Path {
		case "/archery/submitsql/":
			fmt.Fprint(w, `<select id="other"><option value="hidden" group-id="1"></option></select>
				<select id="group_name"><option value="A&amp;B" group-id="42">AB</option></select>`)
		case "/archery/group/user_all_instances/":
			if r.URL.Query().Get("tag_codes[]") != "can_write" {
				t.Error("used query scope")
			}
			fmt.Fprint(w, `{"status":0,"data":[{"id":17,"db_type":"mysql","instance_name":"write"},{"id":18,"db_type":"mysql","instance_name":"other"}]}`)
		case "/archery/group/instances/":
			if r.PostFormValue("group_name") != "A&B" || r.PostFormValue("tag_code") != "can_write" {
				t.Error("wrong scope")
			}
			id := 17
			if changed.Load() {
				id = 99
			}
			fmt.Fprintf(w, `{"status":0,"data":[{"id":%d,"db_type":"mysql","instance_name":"write"},{"id":18,"db_type":"mysql","instance_name":"hidden"}]}`, id)
		case "/archery/instance/instance_resource/":
			if r.URL.Query().Get("instance_name") != "write" || r.URL.Query().Get("resource_type") != "database" {
				t.Error("wrong instance")
			}
			fmt.Fprint(w, `{"status":0,"data":["shop"]}`)
		case "/archery/group/auditors/":
			if r.PostFormValue("workflow_type") != "2" {
				t.Error("wrong type")
			}
			fmt.Fprint(w, `{"status":0,"data":{"auditors_display":"DBA"}}`)
		case "/archery/api/v1/workflow/sqlcheck/":
			var check struct {
				SQL string `json:"full_sql"`
				ID  int    `json:"instance_id"`
				DB  string `json:"db_name"`
			}
			if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&check) != nil || check.SQL != req.SQL || check.ID != 17 || check.DB != "shop" {
				t.Error("invalid review")
			}
			level := 1
			if blocked.Load() {
				level = 2
			}
			fmt.Fprintf(w, `{"error_count":0,"warning_count":0,"affected_rows":0,"rows":[{"errlevel":%d,"affected_rows":3,"errormessage":"secret missing WHERE"}]}`, level)
		case "/archery/api/v1/workflow/":
			submits.Add(1)
			var payload struct {
				Workflow map[string]any `json:"workflow"`
				SQL      string         `json:"sql_content"`
			}
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.SQL != req.SQL || payload.Workflow["group_id"] != float64(42) || payload.Workflow["instance"] != float64(17) || payload.Workflow["is_backup"] != true || payload.Workflow["engineer"] != nil {
				t.Error("invalid submission")
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"workflow_id":9007199254740993}`)
		default:
			t.Errorf("unexpected endpoint %s", r.URL)
		}
	})
	ctx := t.Context()
	if groups, e := client.ChangeGroups(ctx); e != nil || !slices.Equal(groups, []string{"A&B"}) {
		t.Fatal(groups, e)
	}
	if names, e := client.ChangeInstances(ctx, req.Group); e != nil || !slices.Equal(names, []string{"write"}) {
		t.Fatal(names, e)
	}
	if _, e := client.ChangeDatabases(ctx, "hidden", "write"); e == nil {
		t.Fatal("invisible group")
	}
	if _, e := client.ChangeDatabases(ctx, "A&B", "hidden"); e == nil {
		t.Fatal("invisible instance")
	}
	review, e := client.ReviewChange(ctx, req)
	if e != nil || review.Errors != 0 || review.Warnings != 1 || review.Affected != 3 || review.Flow != "DBA" || strings.Contains(review.Advice, "secret") {
		t.Fatal(review, e)
	}
	if id, e := client.SubmitChange(ctx, req, review); e != nil || id != "9007199254740993" {
		t.Fatal(id, e)
	}
	blocked.Store(true)
	failed, e := client.ReviewChange(ctx, req)
	if e != nil || failed.Errors == 0 {
		t.Fatal(failed, e)
	}
	if _, e = client.SubmitChange(ctx, req, failed); e == nil {
		t.Fatal("review error ignored")
	}
	changed.Store(true)
	if _, e = client.SubmitChange(ctx, req, review); e == nil || submits.Load() != 1 {
		t.Fatal("did not recheck target")
	}
}
