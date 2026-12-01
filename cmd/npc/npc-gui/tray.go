package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
)

// startTray 初始化系统托盘（使用 Wails v3 内置托盘，三平台统一）
func (a *App) startTray() {
	tray := a.app.SystemTray.New()

	// 使用 PNG 图标（wails3 各平台均支持）
	if len(trayIcon) > 0 {
		tray.SetIcon(trayIcon)
	}
	tray.SetTooltip(trayTitle)

	menu := a.app.NewMenu()
	menu.Add("显示").OnClick(func(_ *application.Context) {
		a.showMainWindow()
	})
	menu.Add("退出").OnClick(func(_ *application.Context) {
		if !isQuitting() {
			setQuitting()
			a.app.Quit()
		}
	})
	tray.SetMenu(menu)

	// 左键单击托盘图标也显示主窗口
	tray.OnClick(func() {
		a.showMainWindow()
	})

	a.tray = tray

	// The closure captures tray instead of reading a.tray: ServiceShutdown nils that field without a lock.
	go runTooltipUpdater(a.app.Context(), trayTooltipInterval, a.connectedClients, func(text string) {
		if !isQuitting() {
			tray.SetTooltip(text)
		}
	})
}

// showMainWindow 显示主窗口
func (a *App) showMainWindow() {
	if isQuitting() || a.window == nil {
		return
	}
	a.app.Event.Emit("tray-show")
	a.window.Show()
	a.window.UnMinimise()
	a.window.Focus()
}

// handleWindowClosing keeps the process alive in the tray when the close button is pressed.
func (a *App) handleWindowClosing(event *application.WindowEvent) {
	if isQuitting() {
		return
	}
	event.Cancel()
	a.window.Hide()
	// The hint runs on its own goroutine: the modal box would otherwise stall the window-event loop
	// that is currently executing this hook.
	if trayHintMarker().claim() {
		go a.showTrayHint()
	}
}

func (a *App) showTrayHint() {
	a.app.Dialog.Info().
		SetTitle("NPS 客户端").
		SetMessage("窗口已关闭，程序仍在系统托盘中运行，已启动的客户端不会断开。\n\n单击托盘图标可重新打开窗口；要彻底退出，请右键托盘图标选择“退出”。").
		Show()
}
