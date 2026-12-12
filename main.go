package main

import (
	"embed"
	"os"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// Вторая копия не нужна: она делит профиль Chrome с первой. Вместо
	// этого просим работающий экземпляр показать окно — это выручает,
	// если иконка трея перестала отвечать.
	if !acquireSingleInstance() {
		requestShowExisting()
		return
	}

	app := NewApp()

	// --minimized: запуск при старте Windows свёрнутым, чтобы не мешать.
	// --scan: сразу запустить быстрый скан (удобно проверить работу без мыши).
	// --full: вместо быстрого скана сделать полный сбор (восстановить отчёт).
	minimized := false
	for _, arg := range os.Args[1:] {
		switch {
		case strings.EqualFold(arg, "--minimized"):
			minimized = true
		case strings.EqualFold(arg, "--scan"):
			app.scanOnStart = true
		case strings.EqualFold(arg, "--full"):
			app.scanOnStart = true
			app.scanFull = true
		}
	}
	app.startMinimized = minimized

	// Иконка в трее: поднимается параллельно окну. Нужна, чтобы крестик
	// мог «свернуть в трей», а автозапуск — стартовать скрытым.
	go app.runTray()

	err := wails.Run(&options.App{
		Title:     "Avitoparser",
		Width:     1180,
		Height:    820,
		MinWidth:  940,
		MinHeight: 600,
		Frameless: false,
		// При автозапуске окно создаётся скрытым (в трее), а не поверх
		// всех окон. Обычный запуск показывает окно сразу.
		StartHidden: minimized,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 10, G: 12, B: 24, A: 1},
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableWindowIcon:    false,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
