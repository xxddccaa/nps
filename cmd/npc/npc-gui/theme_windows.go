//go:build windows

package main

import "golang.org/x/sys/windows/registry"

// systemUsesDarkMode reads the registry directly because app.Env.IsDarkMode() returns false until
// app.Run has created the platform app, which is after the window options are fixed.
func systemUsesDarkMode() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()

	appsUseLight, _, err := key.GetIntegerValue("AppsUseLightTheme")
	return err == nil && appsUseLight == 0
}
