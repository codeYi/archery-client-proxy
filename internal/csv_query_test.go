package desktop

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	m "archery-desktop/internal/model"
)

func csvSource() m.Query {
	return m.Query{Instance: orderQuery.Instance, Database: orderQuery.Database,
		SQL: "SELECT order_id AS 订单号, amount AS 金额 FROM orders WHERE amount >= 100 ORDER BY order_id DESC"}
}

func queueCSV(t *testing.T, a *App, q m.Query, batch, limit int) string {
	t.Helper()
	id, err := a.StartCSVExport(q, "报表", batch, limit)
	if err != nil || id == "" {
		t.Fatal("未能提交后台导出", err)
	}
	return id
}

func csvTarget(t *testing.T, a *App) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "报表.csv")
	a.saveDialog = func(name, format string, split bool) (string, error) {
		if name != "报表" || format != "csv" || split {
			t.Fatal(name, format, split)
		}
		return path, nil
	}
	return path
}

func TestCSVDirectBoundsAndHeaders(t *testing.T) {
	for _, tc := range []struct {
		suffix                string
		maxRows, count, calls int
		capped                bool
	}{
		{" LIMIT 0", 40, 0, 1, false},
		{" LIMIT 5 OFFSET 2;", 40, 5, 2, false},
		{" LIMIT 2, 6", 6, 6, 2, false},
		{" LIMIT 9", 5, 5, 2, true},
		{"", 6, 6, 3, true},
		{"", 19, 19, 8, false},
		{"", 30, 19, 8, false},
		{" LIMIT 10 OFFSET 99", 10, 0, 1, false},
	} {
		t.Run(fmt.Sprintf("%s-上限%d", tc.suffix, tc.maxRows), func(t *testing.T) {
			a, s := setup(t)
			// 关闭水印时，字节级兼容原有 CSV 输出。
			if err := a.SetWatermark(false); err != nil {
				t.Fatal(err)
			}
			path := csvTarget(t, a)
			q := csvSource()
			q.SQL += tc.suffix
			expected, err := s.Client.Query(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			id := queueCSV(t, a, q, 3, tc.maxRows)
			a.workers.Wait()
			got := assertTask(t, a, id, "completed")
			if !got.Direct || got.Total != tc.count || got.Done != tc.count || got.Capped != tc.capped ||
				got.Batches != (tc.count+2)/3 || int(s.calls.Load()) != tc.calls {
				t.Fatalf("任务不符合预期 %+v，请求 %d 次", got, s.calls.Load())
			}
			var want strings.Builder
			want.WriteString("\ufeff订单号,金额\n")
			for _, row := range expected.Rows[:tc.count] {
				fmt.Fprintln(&want, *row[0]+","+*row[1])
			}
			b, err := os.ReadFile(path)
			if err != nil || string(b) != want.String() {
				t.Fatalf("分页内容不符 %s，%v", b, err)
			}
			assertCache(t, a, 0)
			if len(a.current.slots) > 0 || a.current.tasks[0].direct != nil {
				t.Fatal("任务完成后未释放查询槽或 SQL")
			}
		})
	}
}

func TestCSVPreflightAndPicker(t *testing.T) {
	a, s := setup(t)
	opened := false
	a.saveDialog = func(string, string, bool) (string, error) { opened = true; return "", nil }
	for _, sql := range []string{
		"DELETE FROM orders", "SELECT * FROM orders ORDER BY order_id",
		"SELECT order_id FROM orders WHERE amount > 10", csvSource().SQL + "; SELECT 1",
	} {
		q := csvSource()
		q.SQL = sql
		if id, err := a.StartCSVExport(q, "报表", 1, 2); id != "" || err == nil {
			t.Fatal("未拦截", sql)
		}
	}
	for _, sizes := range [][2]int{{0, 1}, {1, 0}, {5001, 1000}, {1, 10000001}} {
		if _, err := a.StartCSVExport(csvSource(), "报表", sizes[0], sizes[1]); err == nil {
			t.Fatal(sizes)
		}
	}
	if _, err := a.StartCSVExport(csvSource(), "../out", 1, 2); err == nil || opened {
		t.Fatal("参数校验失败")
	}
	id, err := a.StartCSVExport(csvSource(), "报表", 100, 500)
	if err != nil || id != "" || !opened || s.calls.Load() != 0 || len(a.current.tasks) > 0 {
		t.Fatal("取消选址时不应发起查询", err)
	}
}

func TestCSVAdaptiveBatch(t *testing.T) {
	var calls int
	requests := [][2]int{{0, 8}, {0, 4}, {0, 2}, {2, 2}, {4, 2}, {6, 2}, {8, 1}}
	a := setupCounts(t, func(ctx context.Context, req m.Query) (m.Result, error) {
		i := calls
		calls++
		if i >= len(requests) {
			return m.Result{}, errors.New("多余的重试")
		}
		at, limit := requests[i][0], requests[i][1]
		if req.Limit != limit || !strings.HasSuffix(req.SQL, fmt.Sprintf("LIMIT %d, %d", at, limit)) {
			return m.Result{}, errors.New("错误的起点或批次大小")
		}
		if limit > 2 {
			return m.Result{}, fmt.Errorf("超出范围 %w", m.ErrResultTooLarge)
		}
		out := m.Result{Columns: []string{"编号"}}
		for j := range limit {
			cell := strconv.Itoa(at + j)
			out.Rows = append(out.Rows, []*string{&cell})
		}
		return out, nil
	})
	path := csvTarget(t, a)
	q := csvSource()
	q.SQL += " LIMIT 9"
	id := queueCSV(t, a, q, 8, 100)
	a.workers.Wait()
	assertTask(t, a, id, "completed")
	b, err := os.ReadFile(path)
	if err != nil || calls != len(requests) {
		t.Fatal(string(b), calls, err)
	}
	lines, err := csv.NewReader(strings.NewReader(string(b))).ReadAll()
	if err != nil || len(lines) != 10 || lines[0][0] != "\ufeff编号" {
		t.Fatal(lines, err)
	}
	for i, row := range lines[1:] {
		if len(row) != 1 || row[0] != strconv.Itoa(i) {
			t.Fatal(i, row)
		}
	}
}

func TestCSVInterrupted(t *testing.T) {
	for _, mode := range []string{"取消", "重复页", "列变化", "网络错误", "超量返回", "单行超限"} {
		t.Run(mode, func(t *testing.T) {
			started := make(chan struct{})
			var calls int
			a := setupCounts(t, func(ctx context.Context, q m.Query) (m.Result, error) {
				calls++
				cell := "001"
				row := []*string{&cell}
				out := m.Result{Columns: []string{"id"}, Rows: [][]*string{row}}
				if calls == 2 {
					switch mode {
					case "取消":
						close(started)
						<-ctx.Done()
						return m.Result{}, ctx.Err()
					case "列变化":
						cell = "002"
						out.Columns = []string{"id2"}
					case "网络错误":
						return m.Result{}, io.ErrUnexpectedEOF
					case "超量返回":
						out.Rows = append(out.Rows, row)
					case "单行超限":
						return m.Result{}, m.ErrResultTooLarge
					}
				}
				return out, nil
			})
			path := csvTarget(t, a)
			if err := os.WriteFile(path, []byte("原文件"), 0600); err != nil {
				t.Fatal(err)
			}
			id := queueCSV(t, a, csvSource(), 1, 100)
			want := "failed"
			if mode == "取消" {
				select {
				case <-started:
				case <-time.After(3 * time.Second):
					t.Fatal("未开始第二批")
				}
				progress := assertTask(t, a, id, "running")
				if progress.Done != 1 || progress.Total != 0 || progress.Batches != 1 {
					t.Fatal(progress)
				}
				assertCache(t, a, 0)
				if err := a.CancelExport(id); err != nil {
					t.Fatal(err)
				}
				want = "canceled"
			}
			a.workers.Wait()
			assertTask(t, a, id, want)
			files, e := os.ReadDir(filepath.Dir(path))
			b, err := os.ReadFile(path)
			if calls != 2 || len(files) != 1 || err != nil || e != nil || string(b) != "原文件" {
				t.Fatal(calls, files, e, err)
			}
		})
	}
}

func TestCSVQueueIndependentOfTab(t *testing.T) {
	a, s, r, dir := readyExport(t)
	first, resume := blockedTask(t, a, s, r)
	id := queueCSV(t, a, csvSource(), 4, 1000)
	if _, err := a.StartCSVExport(csvSource(), "first", 1, 1); err == nil {
		t.Fatal("跨导出模式复用了同一路径")
	}
	assertTask(t, a, id, "queued")
	a.Release("a")
	if s.calls.Load() != 1 {
		t.Fatal("尚未轮到直接导出时不应查询")
	}
	resume()
	a.workers.Wait()
	assertTask(t, a, first, "completed")
	if got := assertTask(t, a, id, "completed"); got.Done != 19 || got.Path != filepath.Join(dir, "报表.csv") {
		t.Fatal(got)
	}
	assertCache(t, a, 0)
}

func TestCSVWaitForQuerySlot(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		t.Run(fmt.Sprintf("等待期间取消-%t", cancel), func(t *testing.T) {
			a, s := setup(t)
			path := csvTarget(t, a)
			c := a.current
			var busy []*job
			for range cap(c.slots) {
				j, err := a.beginQuery(c, "")
				if err != nil {
					t.Fatal(err)
				}
				busy = append(busy, j)
			}
			refreshed := make(chan struct{})
			s.onRefresh = func(context.Context) error {
				close(refreshed)
				return nil
			}
			id := queueCSV(t, a, csvSource(), 100, 50)
			select {
			case <-refreshed:
			case <-time.After(3 * time.Second):
				t.Fatal("后台任务没有开始")
			}
			if s.calls.Load() != 0 {
				t.Fatal("后台导出绕过查询并发上限")
			}
			if cancel {
				if err := a.CancelExport(id); err != nil {
					t.Fatal(err)
				}
			} else {
				a.finishQuery(c, busy[0])
				busy = busy[1:]
			}
			done := make(chan struct{})
			go func() { a.workers.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("等待查询名额时无法继续或取消")
			}
			for _, j := range busy {
				a.finishQuery(c, j)
			}
			if len(c.slots) != 0 {
				t.Fatal("未归还查询名额")
			}
			if cancel {
				assertTask(t, a, id, "canceled")
				assertEmptyDir(t, filepath.Dir(path))
				if s.calls.Load() != 0 {
					t.Fatal("取消后仍发起查询")
				}
			} else if task := assertTask(t, a, id, "completed"); task.Done != 19 {
				t.Fatal(task)
			}
		})
	}
}

// 分批构造模拟响应，模拟端和回读端均不在内存中存放全部数据。
func TestCSVStreamingMillion(t *testing.T) {
	if testing.Short() {
		t.Skip("跳过百万行导出回读")
	}
	const count = 1_000_003
	const batch = 1000
	const base = 9007199254740993000
	const region = "华东,一区"
	var next, calls int
	var heap uint64
	a := setupCounts(t, func(_ context.Context, q m.Query) (m.Result, error) {
		calls++
		if q.Limit != batch || !strings.HasSuffix(q.SQL, fmt.Sprintf("LIMIT %d, %d", next, batch)) {
			return m.Result{}, errors.New("分页推进错误")
		}
		r := m.Result{Columns: []string{"订单号", "地区"}, Rows: make([][]*string, min(batch, count-next))}
		for i := range r.Rows {
			id := strconv.FormatInt(base+int64(next), 10)
			area := region
			r.Rows[i] = []*string{&id, &area}
			next++
		}
		if calls%10 == 1 {
			var stats runtime.MemStats
			runtime.ReadMemStats(&stats)
			heap = max(heap, stats.HeapAlloc)
		}
		return r, nil
	})
	path := csvTarget(t, a)
	q := csvSource()
	q.SQL = "SELECT order_id AS 订单号, city AS 地区 FROM orders WHERE amount >= 100 ORDER BY order_id"
	id := queueCSV(t, a, q, batch, count+batch)
	a.workers.Wait()
	info := assertTask(t, a, id, "completed")
	assertCache(t, a, 0)
	if info.Done != count || info.Batches != 1001 || info.Capped || calls != 1002 {
		t.Fatal(info, calls)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	reader := csv.NewReader(f)
	reader.ReuseRecord = true
	if head, err := reader.Read(); err != nil || len(head) != 2 || head[0] != "\ufeff订单号" || head[1] != "地区" {
		t.Fatal(head, err)
	}
	for i := range count {
		line, err := reader.Read()
		if err != nil || line[0] != strconv.FormatInt(base+int64(i), 10) || line[1] != region {
			t.Fatalf("第 %d 行不匹配 %v，%v", i+1, line, err)
		}
	}
	if _, err := reader.Read(); err != io.EOF {
		t.Fatal("数据行数错误", err)
	}
	t.Logf("回读 %d 行，%d 个数据批次，文件 %.2f MiB，写入时每 10 批采样的 Go 测试进程 HeapAlloc 最高 %.2f MiB", count, info.Batches, float64(reader.InputOffset())/(1<<20), float64(heap)/(1<<20))
}
