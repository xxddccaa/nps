package main

import (
	"embed"
	"log"
	"os"
	"runtime"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var trayIcon []byte

// mainApp is read from the single-instance callback, which can fire before NewApp has run.
var mainApp atomic.Pointer[App]

func main() {
	// Both must run before application.New, whose single-instance check exits a second launch at once.
	// The wait comes first because a restarting predecessor still holds the instance lock.
	waitForPredecessor(os.Args[1:])
	lockOrExit()
	allowForegroundHandover()
	refreshStartupCommand()

	options := application.Options{
		Name: "NPS 客户端",
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Linux: application.LinuxOptions{
			DisableQuitOnLastWindowClosed: true,
		},
	}
	// The Linux backend needs a D-Bus session and aborts startup without one, so only Windows opts in.
	if runtime.GOOS == "windows" {
		options.SingleInstance = newSingleInstanceOptions(func(args []string) {
			// A second autostart-style launch must not pop the window up over the user's work.
			if hasHiddenFlag(args) {
				return
			}
			if instance := mainApp.Load(); instance != nil {
				instance.showMainWindow()
			}
		})
	}
	app := application.New(options)

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "NPS 客户端",
		Width:            1000,
		Height:           600,
		MinWidth:         760,
		MinHeight:        520,
		BackgroundColour: startupBackgroundColour(savedThemeMode(), systemUsesDarkMode()),
		Hidden:           hasHiddenFlag(os.Args[1:]),
	})

	instance := NewApp(app, window)
	mainApp.Store(instance)

	// 点击关闭按钮时隐藏窗口而不是退出（托盘应用常驻）
	window.RegisterHook(events.Common.WindowClosing, instance.handleWindowClosing)

	app.RegisterService(application.NewService(instance))

	if runErr := app.Run(); runErr != nil {
		log.Fatal(runErr)
	}
}
