package archery

import (
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	m "archery-desktop/internal/model"
)

func TestGroupInstances(t *testing.T) {
	var detached atomic.Bool
	c := withLogin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archery/queryapplylist/":
			fmt.Fprint(w, `<select id="group_name"><option value="UAT">UAT</option><option value="PROD">PROD</option><option value="无实例">无实例</option></select>`)
		case "/archery/group/user_all_instances/":
			fmt.Fprint(w, `{"status":0,"data":[{"db_type":"mysql","instance_name":"测试库"},{"db_type":"mysql","instance_name":"生产库"},{"db_type":"mysql","instance_name":"共享库"}]}`)
		case "/archery/group/instances/":
			if r.Method != "POST" || r.PostFormValue("db_type") != "mysql" || r.PostFormValue("tag_code") != "can_read" {
				t.Error("未请求可读 MySQL 实例")
			}
			switch r.PostFormValue("group_name") {
			case "UAT":
				if detached.Load() {
					fmt.Fprint(w, `{"status":0,"data":[]}`)
					return
				}
				fmt.Fprint(w, `{"status":0,"data":[
					{"db_type":"mysql","instance_name":"测试库"},
					{"db_type":"mysql","instance_name":"不可见"},
					{"db_type":"pgsql","instance_name":"生产库"},
					{"db_type":"mysql","instance_name":"共享库"},
					{"db_type":"mysql","instance_name":"测试库"}]}`)
			case "PROD":
				fmt.Fprint(w, `{"status":0,"data":[{"db_type":"mysql","instance_name":"生产库"}]}`)
			case "无实例":
				fmt.Fprint(w, `{"status":0,"data":[]}`)
			default:
				t.Error("请求了不可见资源组")
			}
		default:
			t.Errorf("切组不应申请或读取审批流程 %s", r.URL.Path)
		}
	})
	for _, tc := range []struct {
		group string
		names []string
	}{
		{"UAT", []string{"测试库", "共享库"}},
		{"PROD", []string{"生产库"}},
		{"无实例", []string{}},
	} {
		names, err := c.GroupInstances(t.Context(), tc.group)
		if err != nil || names == nil || !slices.Equal(names, tc.names) {
			t.Fatalf("资源组 %s 返回 %v，%v", tc.group, names, err)
		}
	}
	for _, group := range []string{" ", "不可见组"} {
		if names, err := c.GroupInstances(t.Context(), group); err == nil || len(names) > 0 {
			t.Fatal("不应读取无效资源组")
		}
	}
	detached.Store(true)
	_, err := c.Apply(t.Context(), m.Application{Title: "核对状态", Instance: "测试库", Group: "UAT", Database: "db", Limit: 10, Expires: "2099-01-01"})
	if err == nil {
		t.Fatal("实例已移出资源组，不能提交申请")
	}
}
