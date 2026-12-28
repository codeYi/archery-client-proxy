package desktop

import (
	"context"
	"errors"
	"sync"

	"archery-desktop/internal/update"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type updateState struct {
	build     update.Build
	mu        sync.Mutex
	last      update.Result
	directory string
	cancel    context.CancelFunc
	done      chan struct{}
	closed    bool
}

var errUpdateBusy = errors.New("正在处理版本更新，请稍后再试")

// ConfigureBuild 在启动 Wails 之前读取编译时嵌入的版本和发布仓库。
func ConfigureBuild(a *App, data []byte) error {
	build, err := update.ParseBuild(data)
	if err != nil {
		return err
	}
	a.updates.build = build
	return nil
}

func (a *App) UpdateSettings() update.Build {
	return a.updates.build
}

func (state *updateState) begin(root context.Context) (context.Context, error) {
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.closed || state.cancel != nil {
		return nil, errUpdateBusy
	}
	ctx, cancel := context.WithCancel(root)
	state.cancel = cancel
	state.done = make(chan struct{})
	return ctx, nil
}

func (state *updateState) finish() {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.cancel()
	state.cancel = nil
	close(state.done)
	state.done = nil
}

func (a *App) CheckUpdate(repository string) (update.Result, error) {
	state := &a.updates
	ctx, err := state.begin(a.root)
	if err != nil {
		return update.Result{}, err
	}
	defer state.finish()
	result, err := state.build.Check(ctx, repository)
	state.last = result
	return result, err
}

func (a *App) DownloadUpdate(tag string) (string, error) {
	state := &a.updates
	ctx, err := state.begin(a.root)
	if err != nil {
		return "", err
	}
	defer state.finish()
	if !state.last.Ready || state.last.Tag != tag {
		return "", errors.New("请重新检查可用更新")
	}
	result := state.last
	if !a.picker.TryLock() {
		return "", errors.New("请先关闭其他文件选择窗口")
	}
	dir, err := runtime.OpenDirectoryDialog(a.root, runtime.OpenDialogOptions{
		Title: "选择更新包保存位置", CanCreateDirectories: true,
	})
	a.picker.Unlock()
	if err != nil {
		return "", errors.New("无法选择保存位置")
	}
	if dir == "" {
		return "", nil
	}
	dest, err := result.DownloadWithProgress(ctx, dir, func(progress update.Progress) {
		runtime.EventsEmit(a.root, "update:progress", progress)
	})
	if err == nil {
		state.mu.Lock()
		state.directory = dir
		state.mu.Unlock()
	}
	return dest, err
}

func (state *updateState) shutdown() {
	state.mu.Lock()
	state.closed = true
	done := state.done
	if state.cancel != nil {
		state.cancel()
	}
	state.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (a *App) CancelUpdate() {
	state := &a.updates
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.cancel != nil {
		state.cancel()
	}
}

func (a *App) OpenUpdateFolder() error {
	state := &a.updates
	state.mu.Lock()
	dir := state.directory
	state.mu.Unlock()
	if dir == "" || openFolder(dir) != nil {
		return errors.New("无法打开更新包所在目录")
	}
	return nil
}
