package main

import "github.com/wailsapp/wails/v3/pkg/application"

// These mirror --background in frontend/src/App.vue (dark: hsl(240 10% 3.9%), light: white). The
// window is painted before the page loads, so any other colour shows as a flash on startup.
var (
	darkWindowBackground  = application.NewRGB(9, 9, 11)
	lightWindowBackground = application.NewRGB(255, 255, 255)
)

// startupBackgroundColour follows the saved theme mode and, for "auto" or an unreadable setting,
// the system theme, matching how the page resolves prefers-color-scheme once it loads.
func startupBackgroundColour(themeMode string, systemDark bool) application.RGBA {
	switch themeMode {
	case "dark":
		return darkWindowBackground
	case "light":
		return lightWindowBackground
	}
	if systemDark {
		return darkWindowBackground
	}
	return lightWindowBackground
}

func savedThemeMode() string {
	store, err := loadPersistentStore()
	if err != nil {
		return ""
	}
	return store.Settings.ThemeMode
}
