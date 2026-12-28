package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	m "archery-desktop/internal/model"
	"github.com/xuri/excelize/v2"
)

func csvRequest(name string) ExportRequest {
	return ExportRequest{Name: name, Format: "csv", Scope: "all", ColumnIDs: []int{0, 1}}
}

func readyExport(t *testing.T) (*App, *controlled, Response, string) {
	t.Helper()
	dir := t.TempDir()
	a, s := setup(t)
	a.saveDialog = func(name, format string, split bool) (string, error) {
		return filepath.Join(dir, name+"."+format), nil
	}
	r, err := a.Query("a", orderQuery)
	if err != nil || r.ExportReason != "" || r.ID == "" || len(r.Data.Rows) != 3 {
		t.Fatalf("准备查询快照失败，%v，%s", err, r.ExportReason)
	}
	return a, s, r, dir
}

func startTask(t *testing.T, a *App, r Response, req ExportRequest) string {
	t.Helper()
	id, err := a.StartExport("a", r.ID, req)
	if err != nil || id == "" {
		t.Fatalf("未能创建任务 %q，%v", req.Name, err)
	}
	return id
}

// 在首次任务开始校验会话时暂停。通过通道同步，避免靠等待固定时长模拟排队。
func blockedTask(t *testing.T, a *App, s *controlled, r Response) (string, func()) {
	t.Helper()
	started, release := make(chan struct{}), make(chan struct{})
	var hit atomic.Bool
	s.onRefresh = func(ctx context.Context) error {
		if hit.Swap(true) {
			return nil
		}
		close(started)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}
	id := startTask(t, a, r, csvRequest("first"))
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("后台任务未开始")
	}
	assertTask(t, a, id, "running")
	return id, func() { close(release) }
}

func assertTask(t *testing.T, a *App, id, want string) TaskInfo {
	t.Helper()
	list, err := a.ExportTasks()
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range list {
		if task.ID == id {
			if task.Status != want {
				t.Fatalf("期望任务状态 %s，得到 %+v", want, task)
			}
			return task
		}
	}
	t.Fatalf("找不到任务 %q", id)
	return TaskInfo{}
}

func assertCache(t *testing.T, a *App, want int) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if n := a.current.cachedBytes(); n != want {
		t.Fatalf("结果缓存应为 %d 字节，实际为 %d", want, n)
	}
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("不应留下文件，%v，%v", files, err)
	}
}

func TestUnfilteredQueryCannotExport(t *testing.T) {
	a, _, _, _ := readyExport(t)
	q := orderQuery
	q.SQL = "SELECT order_id, amount FROM orders LIMIT 3"
	r, err := a.Query("a", q)
	if err != nil || len(r.Data.Rows) != 3 || r.ID == "" || !strings.Contains(r.ExportReason, "WHERE") {
		t.Fatalf("无筛选时应允许查询并提示不能导出，%v，%s", err, r.ExportReason)
	}
	a.saveDialog = func(string, string, bool) (string, error) { t.Fatal("不应进入保存窗口"); return "", nil }
	req := csvRequest("no-where")
	req.Scope, req.RowIDs = "selected", []int{0}
	if id, err := a.StartExport("a", r.ID, req); id != "" || err == nil || !strings.Contains(err.Error(), "WHERE") {
		t.Fatalf("选中行不应改变 SQL 的导出资格，%v", err)
	}
}

func TestInvalidSelectionNeverFallsBackToAll(t *testing.T) {
	a, _, r, _ := readyExport(t)
	a.saveDialog = func(string, string, bool) (string, error) { t.Fatal("不应进入保存窗口"); return "", nil }
	for _, tc := range []struct {
		scope         string
		rows, columns []int
	}{
		{"selected", nil, []int{0}}, {"selected", []int{}, []int{0}},
		{"filtered", nil, []int{0}}, {"filtered", []int{}, []int{0}},
		{"all", []int{}, []int{0}}, {"all", []int{1, 2}, []int{0}},
		{"", nil, []int{0}}, {"all", nil, nil}, {"all", nil, []int{}},
		{"selected", []int{1, 1}, []int{0}}, {"selected", []int{3}, []int{0}},
		{"filtered", []int{0}, []int{2}}, {"all", nil, []int{0, 0}},
	} {
		req := csvRequest("invalid")
		req.Scope, req.RowIDs, req.ColumnIDs = tc.scope, tc.rows, tc.columns
		if id, err := a.StartExport("a", r.ID, req); id != "" || err == nil {
			t.Errorf("非法范围未拦截 %+v", tc)
		}
	}
	for _, name := range []string{"", "../unsafe", "bad:name", "trailing.", " x"} {
		if _, err := a.StartExport("a", r.ID, csvRequest(name)); err == nil {
			t.Errorf("非法文件名未拦截 %q", name)
		}
	}
	if list, err := a.ExportTasks(); err != nil || len(list) != 0 {
		t.Fatal("不应创建任务", err)
	}
}

func TestExportQueueFreezesSnapshot(t *testing.T) {
	a, s, r, dir := readyExport(t)
	// 此用例按字节比对关闭水印时的选行、选列和分件结果。
	if err := a.SetWatermark(false); err != nil {
		t.Fatal(err)
	}
	first, resume := blockedTask(t, a, s, r)
	req := csvRequest("selected")
	req.Scope, req.RowIDs, req.ColumnIDs, req.NoHeader = "selected", []int{2, 0}, []int{1}, true
	selected := startTask(t, a, r, req)
	// 入队后即使调用方重用索引缓冲区，已有任务的顺序也不会发生变化。
	req.RowIDs[0], req.ColumnIDs[0] = 1, 0
	req = csvRequest("filtered")
	req.Scope, req.RowIDs, req.PartSize = "filtered", []int{1, 0}, 1
	filtered := startTask(t, a, r, req)
	assertTask(t, a, selected, "queued")
	if state := assertTask(t, a, filtered, "queued"); state.Total != 2 || state.Parts != 2 || state.Started != 0 {
		t.Fatal(state)
	}
	assertCache(t, a, size(r.Data))
	a.Release("a")
	assertCache(t, a, size(r.Data))
	q := orderQuery
	q.SQL = "SELECT amount FROM orders WHERE amount > 1000 LIMIT 1"
	next, err := a.Query("a", q)
	if err != nil || next.ID == r.ID {
		t.Fatal("新查询未替换快照", err)
	}
	assertCache(t, a, size(r.Data)+size(next.Data))
	resume()
	a.workers.Wait()
	assertTask(t, a, first, "completed")
	state := assertTask(t, a, selected, "completed")
	if state.Done != 2 || state.Total != 2 || state.Started == 0 || state.Ended == 0 {
		t.Fatal(state)
	}
	data, err := os.ReadFile(state.Path)
	if err != nil || string(data) != "\ufeff"+*r.Data.Rows[2][1]+"\n"+*r.Data.Rows[0][1]+"\n" {
		t.Fatalf("应按选中顺序只导出金额列且不含表头，%q，%v", data, err)
	}
	split := assertTask(t, a, filtered, "completed")
	if split.Path != filepath.Join(dir, "filtered_parts") || split.Done != 2 {
		t.Fatal(split)
	}
	for i, row := range []int{1, 0} {
		part, err := os.ReadFile(filepath.Join(split.Path, fmt.Sprintf("filtered_%03d.csv", i+1)))
		if err != nil || string(part) != "\ufefforder_id,amount\n"+*r.Data.Rows[row][0]+","+*r.Data.Rows[row][1]+"\n" {
			t.Fatalf("分件内容与原快照不符，%q，%v", part, err)
		}
	}
	assertCache(t, a, size(next.Data))
	if s.calls.Load() != 2 {
		t.Fatal("导出不得额外查询数据")
	}
}

func TestExportRefreshFailurePreservesSessionAndFile(t *testing.T) {
	a, s, r, dir := readyExport(t)
	s.onRefresh = func(context.Context) error { return errors.New("会话检查失败") }
	id := startTask(t, a, r, csvRequest("offline"))
	a.workers.Wait()
	state := assertTask(t, a, id, "failed")
	if state.Error != "会话检查失败" || state.Done != 0 {
		t.Fatal(state)
	}
	assertEmptyDir(t, dir)
	s.onRefresh = nil
	id = startTask(t, a, r, csvRequest("online"))
	a.workers.Wait()
	assertTask(t, a, id, "completed")
	if s.calls.Load() != 1 {
		t.Fatal("导出已有结果不应重放 SQL")
	}
}

func TestSelectedExcelKeepsLongIDsAndColumnOrder(t *testing.T) {
	a, _, r, _ := readyExport(t)
	req := ExportRequest{Name: "订单", Format: "xlsx", Scope: "selected", RowIDs: []int{2}, ColumnIDs: []int{1, 0}}
	id := startTask(t, a, r, req)
	a.workers.Wait()
	task := assertTask(t, a, id, "completed")
	book, err := excelize.OpenFile(task.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	sheet := book.GetSheetName(0)
	rows, err := book.GetRows(sheet)
	if err != nil || len(rows) != 2 || len(rows[0]) != 2 || len(rows[1]) != 2 ||
		rows[0][0] != "amount" || rows[0][1] != "order_id" ||
		rows[1][0] != *r.Data.Rows[2][1] || rows[1][1] != *r.Data.Rows[2][0] {
		t.Fatalf("Excel 内容与所选行列不符，%v，%v", rows, err)
	}
	kind, err := book.GetCellType(sheet, "B2")
	if err != nil || kind != excelize.CellTypeInlineString && kind != excelize.CellTypeSharedString {
		t.Fatalf("长订单号未按文本写入，%v，%v", kind, err)
	}
}

func TestCancelRunningAndQueuedExports(t *testing.T) {
	a, s, r, dir := readyExport(t)
	first, _ := blockedTask(t, a, s, r)
	queued := startTask(t, a, r, csvRequest("next"))
	a.Release("a")
	if err := a.CancelExport(queued); err != nil {
		t.Fatal(err)
	}
	if info := assertTask(t, a, queued, "canceled"); info.Started != 0 || info.Ended == 0 {
		t.Fatal(info)
	}
	assertCache(t, a, size(r.Data))
	if err := a.CancelExport(first); err != nil {
		t.Fatal(err)
	}
	a.workers.Wait()
	if info := assertTask(t, a, first, "canceled"); info.Started == 0 || info.Ended == 0 {
		t.Fatal(info)
	}
	assertCache(t, a, 0)
	assertEmptyDir(t, dir)
	if a.CancelExport("unknown") == nil {
		t.Fatal("未知任务不可取消")
	}
}

func TestQueuedTargetChangesPreserveFiles(t *testing.T) {
	a, s, r, dir := readyExport(t)
	first, resume := blockedTask(t, a, s, r)
	if _, err := a.StartExport("a", r.ID, csvRequest("FIRST")); err == nil {
		t.Fatal("排队期间不能重复使用同一路径")
	}
	existing := filepath.Join(dir, "existing.csv")
	if err := os.WriteFile(existing, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	changed := startTask(t, a, r, csvRequest("existing"))
	appeared := startTask(t, a, r, csvRequest("appeared"))
	for _, p := range []string{existing, filepath.Join(dir, "appeared.csv")} {
		if err := os.WriteFile(p, []byte("external change"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	split := csvRequest("existing")
	split.PartSize = 1
	if err := os.Mkdir(filepath.Join(dir, "existing_parts"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := a.StartExport("a", r.ID, split); err == nil {
		t.Fatal("不能覆盖同名分件目录")
	}
	resume()
	a.workers.Wait()
	assertTask(t, a, first, "completed")
	for _, id := range []string{changed, appeared} {
		task := assertTask(t, a, id, "failed")
		data, err := os.ReadFile(task.Path)
		if !strings.Contains(task.Error, "变化") || err != nil || string(data) != "external change" {
			t.Fatal("排队期间的外部改动必须保留", task, err)
		}
	}
}

func TestLogoutCancelsExportQueue(t *testing.T) {
	a, s, r, dir := readyExport(t)
	first, _ := blockedTask(t, a, s, r)
	queued := startTask(t, a, r, csvRequest("queued"))
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ExportTasks(); !errors.Is(err, m.ErrExpired) {
		t.Fatal("退出后仍能读取历史", err)
	}
	if _, err := a.Demo(); err != nil {
		t.Fatal(err)
	}
	a.workers.Wait()
	assertEmptyDir(t, dir)
	if list, err := a.ExportTasks(); err != nil || len(list) != 0 {
		t.Fatal("新会话泄漏任务历史", list, err)
	}
	for _, id := range []string{first, queued} {
		if a.CancelExport(id) == nil {
			t.Fatal("新会话能够操作旧任务")
		}
	}
	assertCache(t, a, 0)
}

func TestExportLimitsKeepRunningTasks(t *testing.T) {
	a, s, r, dir := readyExport(t)
	first, _ := blockedTask(t, a, s, r)
	var queued []string
	for i := 1; i < maxActiveExports; i++ {
		queued = append(queued, startTask(t, a, r, csvRequest(fmt.Sprint(i))))
	}
	if id, err := a.StartExport("a", r.ID, csvRequest("overflow")); id != "" || err == nil {
		t.Fatal("超出队列上限仍可入队")
	}
	for _, id := range queued {
		if err := a.CancelExport(id); err != nil {
			t.Fatal(err)
		}
	}
	// 让记录数超过上限。最早的任务仍在运行，只允许淘汰已结束的记录。
	for range maxExportHistory {
		id := startTask(t, a, r, csvRequest("reused"))
		if err := a.CancelExport(id); err != nil {
			t.Fatal(err)
		}
	}
	list, err := a.ExportTasks()
	if err != nil || len(list) != maxExportHistory || list[len(list)-1].ID != first {
		t.Fatalf("历史裁剪后未保留活跃任务，%d 条，%v", len(list), err)
	}
	if err := a.CancelExport(first); err != nil {
		t.Fatal(err)
	}
	a.workers.Wait()
	assertEmptyDir(t, dir)
}

func TestExportRechecksAfterDialog(t *testing.T) {
	for _, action := range []string{"取消保存", "释放标签", "切换登录会话"} {
		t.Run(action, func(t *testing.T) {
			a, _, r, dir := readyExport(t)
			a.saveDialog = func(name, format string, split bool) (string, error) {
				if name == "nested" {
					t.Fatal("重复打开了保存窗口")
				}
				if _, err := a.StartExport("a", r.ID, csvRequest("nested")); err == nil {
					t.Fatal("不允许重复打开保存窗口")
				}
				switch action {
				case "取消保存":
					return "", nil
				case "释放标签":
					a.Release("a")
				case "切换登录会话":
					if err := a.Logout(); err != nil {
						t.Fatal(err)
					}
					if _, err := a.Demo(); err != nil {
						t.Fatal(err)
					}
				}
				return filepath.Join(dir, name+"."+format), nil
			}
			id, err := a.StartExport("a", r.ID, csvRequest("original"))
			if id != "" || (err == nil) != (action == "取消保存") {
				t.Fatalf("保存期间的状态变化未正确处理，任务 %q，错误 %v", id, err)
			}
			if list, err := a.ExportTasks(); err != nil || len(list) != 0 {
				t.Fatal("不应入队", list, err)
			}
			assertEmptyDir(t, dir)
		})
	}
}

func TestExportRefreshExpiresSession(t *testing.T) {
	a, s, r, dir := readyExport(t)
	s.expired = true
	startTask(t, a, r, csvRequest("expired"))
	a.workers.Wait()
	if _, err := a.ExportTasks(); !errors.Is(err, m.ErrExpired) {
		t.Fatal("后台下载发现会话过期后应要求重新登录", err)
	}
	if err := a.CancelExport("any"); !errors.Is(err, m.ErrExpired) {
		t.Fatal("过期会话不能取消任务", err)
	}
	assertEmptyDir(t, dir)
}
