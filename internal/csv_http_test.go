package desktop

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	m "archery-desktop/internal/model"
)

// 仅使用回环 HTTP 与合成数据。直接从登录进入后台导出，不经过交互查询或本地配置读写。
func TestCSVExportHTTP(t *testing.T) {
	const sql = "SELECT customer AS 客户, order_id AS 订单号, note AS 备注 FROM orders WHERE amount >= 100 ORDER BY order_id"
	for _, tc := range []struct {
		name   string
		status string
		calls  int32
	}{
		{"短页后继续查询到空页", "completed", 3},
		{"中途撤销查询权限", "denied", 2},
		{"中途登录失效", "expired", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				route := r.Method + " " + r.URL.Path
				switch route {
				case "GET /archery/login/":
					http.SetCookie(w, &http.Cookie{Name: "csrftoken", Value: "login", Path: "/"})
					fmt.Fprint(w, `<form id="login"></form>`)
					return
				case "POST /archery/authenticate/":
					if r.PostFormValue("username") != "reader" || r.Header.Get("X-CSRFToken") != "login" {
						t.Error("登录参数错误")
					}
					http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "active", Path: "/"})
					http.SetCookie(w, &http.Cookie{Name: "csrftoken", Value: "fresh", Path: "/"})
					fmt.Fprint(w, `{"status":0,"data":null}`)
					return
				}
				if ck, err := r.Cookie("sessionid"); err != nil || ck.Value != "active" {
					t.Error("未沿用登录会话")
				}
				switch route {
				case "GET /archery/sqlquery/":
					// 查询页不提供旧版下载按钮标记。
					fmt.Fprint(w, `<select id="instance_name"></select><select id="limit_num"></select>`)
				case "GET /archery/group/user_all_instances/":
					if q := r.URL.Query(); q.Get("db_type[]") != "mysql" || q.Get("tag_codes[]") != "can_read" {
						t.Error("缺少只读 MySQL 实例筛选")
					}
					fmt.Fprint(w, `{"status":0,"data":[{"db_type":"mysql","instance_name":"ro"}]}`)
				case "POST /archery/query/":
					i := calls.Add(1)
					if i > tc.calls {
						t.Error("导出中止或到达空页后不应继续请求")
						http.Error(w, "unexpected", http.StatusBadRequest)
						return
					}
					// 服务端至多返回两行。后续偏移必须按实际返回数递增，保留原 SQL 的偏移。
					offset := []int{7, 9, 10}[i-1]
					if r.Header.Get("X-CSRFToken") != "fresh" || r.PostFormValue("instance_name") != "ro" ||
						r.PostFormValue("db_name") != "commerce" || r.PostFormValue("limit_num") != "5" ||
						r.PostFormValue("sql_content") != fmt.Sprintf("%s\nLIMIT %d, 5", sql, offset) {
						t.Errorf("第 %d 批查询参数错误：%v", i, r.PostForm)
					}
					if i == 2 {
						switch tc.status {
						case "denied":
							fmt.Fprint(w, `{"status":2,"msg":"sensitive-detail"}`)
							return
						case "expired":
							http.Error(w, "expired", http.StatusUnauthorized)
							return
						}
					}
					rows := []string{
						`[["张*",9223372036854775807,null],["李*",9223372036854775808,""]]`,
						`[["陈*",9223372036854775809,"上海,杭州"]]`,
						`[]`,
					}
					fmt.Fprintf(w, `{"status":0,"data":{"column_list":["客户","订单号","备注"],"rows":%s,"is_masked":%t}}`, rows[i-1], i != 3)
				case "GET /archery/logout/":
					w.WriteHeader(http.StatusOK)
				default:
					t.Errorf("未预期的请求 %s", route)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			a := New()
			defer Shutdown(a)
			if _, err := a.Login(srv.URL+"/archery/", "reader", "test", true); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			dest := filepath.Join(dir, "orders.csv")
			a.saveDialog = func(string, string, bool) (string, error) { return dest, nil }
			req := m.Query{Instance: "ro", Database: "commerce", SQL: sql + " LIMIT 20 OFFSET 7;"}
			id, err := a.StartCSVExport(req, "orders", 5, 100)
			if err != nil || id == "" {
				t.Fatalf("未创建导出任务：%v", err)
			}
			a.workers.Wait()
			if calls.Load() != tc.calls {
				t.Fatalf("收到 %d 次查询，预期 %d 次", calls.Load(), tc.calls)
			}
			tasks, err := a.ExportTasks()
			if tc.status != "completed" {
				if files, e := os.ReadDir(dir); e != nil || len(files) != 0 {
					t.Fatal("中止后残留部分文件", files, e)
				}
			}
			if tc.status == "expired" {
				if !errors.Is(err, m.ErrExpired) {
					t.Fatalf("登录失效后仍可查看任务：%v", err)
				}
				return
			}
			if err != nil || len(tasks) != 1 || tasks[0].ID != id || tasks[0].Status != tc.status || !tasks[0].Direct {
				t.Fatal("导出状态异常", tasks, err)
			}
			task := tasks[0]
			if tc.status == "denied" {
				if !strings.Contains(task.Error, "查询权限") || strings.Contains(task.Error, "sensitive-detail") {
					t.Fatal("查询权限拒绝提示异常", task.Error)
				}
				return
			}
			if task.Path != dest || task.Batches != 2 || task.Done != 3 || task.Total != 3 || !task.Masked || task.Capped {
				t.Fatal("导出统计异常", task)
			}
			content, err := os.ReadFile(dest)
			if err != nil || !bytes.HasPrefix(content, []byte("\ufeff")) {
				t.Fatal("CSV 文件缺失或没有 BOM", err)
			}
			got, err := csv.NewReader(bytes.NewReader(content[3:])).ReadAll()
			want := [][]string{
				{"客户", "订单号", "备注"},
				{"张*", "9223372036854775807", "\\N"},
				{"李*", "9223372036854775808", ""},
				{"陈*", "9223372036854775809", "上海,杭州"},
			}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("回读 CSV 不一致：%q，%v", got, err)
			}
		})
	}
}
