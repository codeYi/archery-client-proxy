package archery

import (
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	m "archery-desktop/internal/model"
)

func TestApplicationProgress(t *testing.T) {
	const id = "9007199254740993"
	var reads atomic.Int32
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/query/applylist/":
			if r.Method != http.MethodPost || r.PostFormValue("limit") != "100" {
				t.Error("应先核对可见申请")
			}
			fmt.Fprint(w, `{"rows":[{"apply_id":9007199254740993,"status":2},{"apply_id":null}]}`)
		case "/archery/queryapplydetail/" + id + "/":
			if r.Method != http.MethodGet {
				t.Errorf("详情仅允许 GET，实际 %s", r.Method)
			}
			reads.Add(1)
			fmt.Fprint(w, `<h4>审批流</h4>
				<h5><span class="text-success">分析组</span>
				<span class="glyphicon glyphicon-arrow-right"></span>
				<u class="text-danger">审计组(<span>张三</span>)</u><script>secret</script>
				<h4>其他信息</h4>
				<table><tr><th>组</th></tr><tr><td>其他组</td></tr></table>
				<table><tr><th>操作信息</th></tr>
				<tr><td>原因为 A &amp; B<input name="token" value="secret"></td></tr></table>
				<form action="/query/privaudit/"></form>`)
		default:
			t.Errorf("意外请求 %s", r.URL.Path)
		}
	})
	for _, invalid := range []string{"", "2", "../1", "https://other.invalid/"} {
		if _, err := c.ApplicationProgress(t.Context(), invalid); err == nil {
			t.Fatalf("不应读取未授权编号 %q", invalid)
		}
	}
	rows, err := c.Applications(t.Context())
	if err != nil || len(rows) != 2 || rows[0].ApplyID != id || rows[1].ApplyID != "" {
		t.Fatalf("申请编号错误 %v %v", rows, err)
	}
	got, err := c.ApplicationProgress(t.Context(), rows[0].ApplyID)
	if err != nil || got.Status != "审核不通过" || got.Flow != "分析组 → 审计组(张三)" ||
		got.LastOperation != "原因为 A & B" || reads.Load() != 1 {
		t.Fatalf("审批信息错误 %+v %v，详情读取 %d 次", got, err, reads.Load())
	}
}

func TestApplicationProgressExpired(t *testing.T) {
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/query/applylist/":
			fmt.Fprint(w, `{"rows":[{"apply_id":"12","status":0}]}`)
		case "/archery/queryapplydetail/12/":
			fmt.Fprint(w, loginPage)
		default:
			t.Errorf("意外请求 %s", r.URL.Path)
		}
	})
	if got, err := c.ApplicationProgress(t.Context(), "12"); !errors.Is(err, m.ErrExpired) || got != (m.ApplicationProgress{}) {
		t.Fatalf("过期会话不应返回信息 %+v %v", got, err)
	}
}

func TestApplicationProgressUnknownPage(t *testing.T) {
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/query/applylist/":
			fmt.Fprint(w, `{"rows":[{"apply_id":"12","status":0}]}`)
		case "/archery/queryapplydetail/12/":
			fmt.Fprint(w, `<h4>服务异常</h4><h5>内部异常</h5><table><tr><td>错误详情</td></tr></table>`)
		default:
			t.Errorf("意外请求 %s", r.URL.Path)
		}
	})
	if got, err := c.ApplicationProgress(t.Context(), "12"); err == nil || got != (m.ApplicationProgress{}) {
		t.Fatalf("未知模板不应当作审批进度 %+v %v", got, err)
	}
}
