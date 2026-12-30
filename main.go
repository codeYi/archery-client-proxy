package main

import (
	"context"
	"embed"
	"fmt"
	"os"

	desktop "archery-desktop/internal"
	"archery-desktop/internal/mcpcli"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed wails.json
var buildConfig []byte

func main() {
	app := desktop.New()
	if err := desktop.ConfigureBuild(app, buildConfig); err != nil {
		println("版本配置错误", err.Error())
		return
	}
	// Windows 便携版复用同一可执行文件。启动 stdio 时不创建窗口或获取桌面单实例锁。
	if len(os.Args) > 1 && os.Args[1] == "--mcp-stdio" {
		if err := mcpcli.Run(app.UpdateSettings().Version, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	err := wails.Run(&options.App{
		Title: "Archery Desktop", Width: 1360, Height: 880, MinWidth: 1000, MinHeight: 660,
		BackgroundColour:   &options.RGBA{R: 248, G: 250, B: 253, A: 255},
		DragAndDrop:        &options.DragAndDrop{DisableWebViewDrop: true},
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "cc2d13a2-4aa1-4aef-b65a-2d271fb1dcec"},
		AssetServer:        &assetserver.Options{Assets: assets},
		OnStartup:          func(ctx context.Context) { desktop.Startup(app, ctx) },
		OnShutdown:         func(context.Context) { desktop.Shutdown(app) },
		Bind:               []interface{}{app},
		Mac:                &mac.Options{About: &mac.AboutInfo{Title: "Archery Desktop", Message: "MySQL 查询、变更与审批客户端"}},
	})
	if err != nil {
		println("启动失败", err.Error())
	}
}
