package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	fileexport "archery-desktop/internal/export"
	m "archery-desktop/internal/model"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	maxActiveExports = 5
	maxExportHistory = 30
)

type ExportRequest struct {
	Format    string `json:"format"`
	Scope     string `json:"scope"`
	Name      string `json:"name"`
	RowIDs    []int  `json:"rowIds"`
	ColumnIDs []int  `json:"columnIds"`
	NoHeader  bool   `json:"noHeader"`
	PartSize  int    `json:"partSize"`
}

type TaskInfo struct {
	ID            string `json:"id"`
	Path          string `json:"path"`
	Format        string `json:"format"`
	Parts         int    `json:"parts"`
	Done          int    `json:"done"`
	Total         int    `json:"total"`
	Direct        bool   `json:"direct"`
	Capped        bool   `json:"capped"`
	Batches       int    `json:"batches"`
	Masked        bool   `json:"masked"`
	Watermarked   bool   `json:"watermarked"`
	WatermarkNote string `json:"watermarkNote,omitempty"`
	Started       int64  `json:"started"`
	Ended         int64  `json:"ended"`
	Status        string `json:"status"`
	Error         string `json:"error"`
}

type exportTask struct {
	info   TaskInfo
	ctx    context.Context
	cancel context.CancelFunc
	snap   snapshot
	plan   fileexport.Plan
	direct *csvQuery
	path   string
	before os.FileInfo
}

func dialog(ctx context.Context) func(string, string, bool) (string, error) {
	return func(name, format string, split bool) (string, error) {
		file := name + "." + format
		if split {
			parent, e := runtime.OpenDirectoryDialog(ctx, runtime.OpenDialogOptions{Title: "选择保存位置，将新建 " + name + "_parts 文件夹", CanCreateDirectories: true})
			if e != nil || parent == "" {
				return "", e
			}
			return filepath.Join(parent, file), nil
		}
		return runtime.SaveFileDialog(ctx, runtime.SaveDialogOptions{
			Title: "保存查询结果", DefaultFilename: file,
			Filters: []runtime.FileFilter{{DisplayName: strings.ToUpper(format), Pattern: "*." + format}},
		})
	}
}

// 同一个结果可能同时出现在多个任务和一个标签里，只计算一次。调用者持有 App.mu。
func (c *connection) cachedBytes() int {
	seen := make(map[string]bool)
	total := 0
	add := func(s snapshot) {
		if s.id != "" && !seen[s.id] {
			total += s.bytes
			seen[s.id] = true
		}
	}
	for _, s := range c.results {
		add(s)
	}
	for _, t := range c.tasks {
		add(t.snap)
	}
	return total
}

func (r ExportRequest) validate(s snapshot) (fileexport.Plan, error) {
	var p fileexport.Plan
	if !s.eligible {
		return p, errors.New("本次查询缺少有效的 WHERE 条件，请添加字段筛选后重新执行")
	}
	n := len(s.data.Rows)
	switch r.Scope {
	case "all":
		if r.RowIDs != nil && len(r.RowIDs) != n {
			return p, errors.New("全部结果的行数不一致")
		}
	case "selected", "filtered":
		if len(r.RowIDs) == 0 {
			return p, errors.New("勾选或筛选的结果为空")
		}
	default:
		return p, errors.New("请选择导出范围")
	}
	p = fileexport.Plan{RowIDs: slices.Clone(r.RowIDs), ColumnIDs: slices.Clone(r.ColumnIDs), PartSize: r.PartSize, NoHeader: r.NoHeader}
	return p, fileexport.ValidatePlan(r.Format, len(s.data.Columns), n, p)
}

func inspectDestination(dest string, parts int) (os.FileInfo, error) {
	f, e := os.Lstat(dest)
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if parts > 1 {
		return nil, errors.New("同名分件目录已存在，请修改文件名")
	}
	if !f.Mode().IsRegular() {
		return nil, errors.New("目标必须是普通文件")
	}
	return f, nil
}

// StartExport 仅接受当前会话的快照编号和位置索引。路径来自系统对话框。
// 选好目标并入队后冻结快照，即使用户切换标签、重新查询也不改变待写入的行。
func (a *App) StartExport(tab, id string, r ExportRequest) (string, error) {
	c, e := a.session()
	if e != nil {
		return "", e
	}
	a.mu.Lock()
	s, ok := c.results[tab]
	a.mu.Unlock()
	if !ok || id == "" || s.id != id {
		return "", errors.New("结果已失效，请重新查询")
	}
	p, e := r.validate(s)
	if e != nil {
		return "", e
	}
	task := &exportTask{snap: s, plan: p, info: TaskInfo{
		Format: r.Format, Total: p.Count(len(s.data.Rows)), Masked: s.data.Masked,
	}}
	return a.enqueue(c, tab, r.Name, task)
}

// 两种导出共用文件选择、会话隔离和任务队列。直接导出只保存查询计划，不持有结果快照。
func (a *App) enqueue(c *connection, tab, name string, task *exportTask) (string, error) {
	if !filepath.IsLocal(name) || name != strings.TrimSpace(name) || strings.HasSuffix(name, ".") ||
		len([]rune(name)) > 72 || strings.ContainsAny(name, `\/:*?"<>|`) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", errors.New("请输入有效的文件名，不能包含路径或特殊字符")
	}
	if !a.picker.TryLock() {
		return "", errors.New("已有保存窗口打开")
	}
	defer a.picker.Unlock()
	a.mu.Lock()
	active := 0
	for _, t := range c.tasks {
		if t.info.Ended == 0 {
			active++
		}
	}
	a.mu.Unlock()
	if active >= maxActiveExports {
		return "", errors.New("最多同时保留 5 个待完成的任务，请稍后再试")
	}
	if a.saveDialog == nil {
		return "", errors.New("保存窗口尚未准备好")
	}
	n := len(task.snap.data.Rows)
	parts := task.plan.Parts(n)
	path, e := a.saveDialog(name, task.info.Format, parts > 1)
	if e != nil || path == "" {
		return "", e
	}
	dest, e := fileexport.Destination(path, task.info.Format, n, task.plan)
	if e != nil {
		return "", e
	}
	before, e := inspectDestination(dest, parts)
	if e != nil {
		return "", e
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != c || c.ctx.Err() != nil {
		return "", m.ErrExpired
	}
	if task.direct == nil && c.results[tab].id != task.snap.id {
		return "", errors.New("结果已变更，请重新选择导出")
	}
	for _, t := range c.tasks {
		if t.info.Ended == 0 && strings.EqualFold(filepath.Clean(t.info.Path), filepath.Clean(dest)) {
			return "", errors.New("该路径已有未完成的任务，请更换文件名")
		}
	}
	// 始终保留活跃任务，完成记录仅在本次登录内保存。
	if len(c.tasks) >= maxExportHistory {
		i := slices.IndexFunc(c.tasks, func(t *exportTask) bool { return t.info.Ended != 0 })
		if i >= 0 {
			c.tasks = slices.Delete(c.tasks, i, i+1)
		}
	}
	task.ctx, task.cancel = context.WithCancel(c.ctx)
	task.path, task.before = path, before
	task.info.ID, task.info.Path = rand.Text(), dest
	task.info.Parts, task.info.Status = parts, "queued"
	if c.watermark {
		task.plan.Watermark = c.watermarkUser + " " + time.Now().Format(time.DateTime)
		task.info.Watermarked = true
		if task.info.Format == "csv" {
			task.plan.CSVReport = &fileexport.CSVWatermarkReport{}
		}
	}
	c.tasks = append(c.tasks, task)
	if !c.processing {
		c.processing = true
		a.workers.Add(1)
		go a.processQueue(c)
	}
	return task.info.ID, nil
}

func (a *App) processQueue(c *connection) {
	defer a.workers.Done()
	for {
		a.mu.Lock()
		i := slices.IndexFunc(c.tasks, func(t *exportTask) bool { return t.info.Status == "queued" })
		if i < 0 || c.ctx.Err() != nil {
			c.processing = false
			a.mu.Unlock()
			return
		}
		t := c.tasks[i]
		t.info.Status = "running"
		t.info.Started = time.Now().UnixMilli()
		a.mu.Unlock()
		err := a.writeTask(c, t)
		a.mu.Lock()
		t.finish(err)
		a.mu.Unlock()
	}
}

// 每项任务开始时核对当前身份。已有快照不重放 SQL，直接导出逐批走查询接口。
func (a *App) writeTask(c *connection, t *exportTask) error {
	info, e := c.api.Refresh(t.ctx)
	if e == nil && (info.User != c.user || info.NeedOTP) {
		e = m.ErrExpired
	}
	if e = a.check(c, e); e != nil {
		return e
	}
	if t.ctx.Err() != nil {
		return t.ctx.Err()
	}
	before := t.before
	after, e := inspectDestination(t.info.Path, t.info.Parts)
	if e != nil {
		return e
	}
	if (before == nil) != (after == nil) || before != nil && (!os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime())) {
		return errors.New("排队期间目标文件已发生变化，请重新选择保存位置")
	}
	if t.direct != nil {
		return a.writeCSVQuery(c, t)
	}
	_, e = fileexport.WritePlan(t.ctx, t.path, t.info.Format, t.snap.data.Columns, t.snap.data.Rows, t.plan, func(done, total int) {
		a.mu.Lock()
		t.info.Done = done
		a.mu.Unlock()
	})
	return e
}

// 调用者持有 App.mu。结束后立即释放对结果及行列索引的引用。
func (t *exportTask) finish(e error) {
	t.info.Ended = time.Now().UnixMilli()
	switch {
	case e == nil:
		t.info.Status = "completed"
		t.info.WatermarkNote = t.plan.CSVReport.Note()
		if r := t.plan.CSVReport; r != nil && r.Empty == r.Files {
			t.info.Watermarked = false
		}
		if t.info.Direct {
			t.info.Total = t.info.Done
		}
	case errors.Is(e, m.ErrDenied):
		t.info.Status = "denied"
		t.info.Error = e.Error()
	case errors.Is(e, context.Canceled) || t.ctx.Err() != nil:
		t.info.Status = "canceled"
	default:
		t.info.Status = "failed"
		t.info.Error = e.Error()
	}
	t.cancel()
	t.snap = snapshot{}
	t.plan = fileexport.Plan{}
	t.direct = nil
	t.before = nil
	t.cancel = nil
	t.ctx = nil
}

func (a *App) ExportTasks() ([]TaskInfo, error) {
	return call(a, func(c *connection) ([]TaskInfo, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		out := make([]TaskInfo, len(c.tasks))
		for i, t := range c.tasks {
			out[len(out)-1-i] = t.info
		}
		return out, nil
	})
}

func (a *App) CancelExport(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current == nil || a.current.pending {
		return m.ErrExpired
	}
	for _, t := range a.current.tasks {
		if t.info.ID != id {
			continue
		}
		switch t.info.Status {
		case "queued":
			t.finish(context.Canceled)
		case "running":
			t.info.Status = "canceling"
			t.cancel()
		}
		return nil
	}
	return errors.New("没有找到该导出任务")
}

func (a *App) OpenExportFolder(id string) error {
	list, e := a.ExportTasks()
	if e != nil {
		return e
	}
	for _, t := range list {
		if t.ID == id && t.Status == "completed" {
			dir := t.Path
			if t.Parts == 1 {
				dir = filepath.Dir(dir)
			}
			if f, e := os.Lstat(dir); e != nil || !f.IsDir() {
				return errors.New("找不到导出目录")
			}
			return openFolder(dir)
		}
	}
	return errors.New("请先完成导出")
}
