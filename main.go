package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

// main 创建后端应用实例，并把前后端资源交给 Wails 运行。
func main() {
	app := NewApp()

	// 这里配置的是原生窗口外壳；真正页面内容来自 frontend/dist 中的前端资源。
	err := wails.Run(&options.App{
		Title:     "SZU校园网自动登录",
		Width:     1120,
		Height:    760,
		MinWidth:  920,
		MinHeight: 680,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		// OnStartup 启动后会把运行时 context 注入到 App，后续事件和日志都依赖它。
		BackgroundColour: &options.RGBA{R: 16, G: 24, B: 34, A: 1},
		OnStartup:        app.startup,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
