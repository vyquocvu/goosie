package main

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/preferences"
)

func (f *framePath) isDarkMode() bool {
	if f == nil {
		return false
	}
	switch strings.ToLower(f.theme) {
	case "dark":
		return true
	case "light", "high-contrast":
		return false
	default:
		return false
	}
}

func (f *framePath) isHighContrast() bool {
	if f == nil {
		return false
	}
	return strings.ToLower(f.theme) == "high-contrast"
}

func (f *framePath) chromeTabBG() frame.Color {
	switch {
	case f.isDarkMode():
		return frame.RGB(24, 24, 24)
	case f.isHighContrast():
		return frame.RGB(0, 0, 0)
	default:
		return frame.RGB(255, 255, 255)
	}
}

func (f *framePath) setTheme(theme string) {
	if f == nil {
		return
	}
	f.theme = strings.ToLower(strings.TrimSpace(theme))
	if f.toolbar != nil {
		f.toolbar.SetTheme(f.theme)
	}
	if f.tabMgr != nil {
		f.tabMgr.SetTheme(f.theme)
		for _, tab := range f.tabMgr.Tabs() {
			if tab.Incognito() {
				tab.SetBGColor(frame.RGB(40, 44, 52))
			} else {
				tab.SetBGColor(f.chromeTabBG())
			}
			if s := tab.Session(); s != nil {
				s.SetDarkMode(f.isDarkMode())
				s.SetHighContrast(f.isHighContrast())
			}
		}
	}
	if f.client != nil {
		f.reloadTab()
	}
}

func (f *framePath) currentPreferences() preferences.Settings {
	f.preferencesMu.RLock()
	defer f.preferencesMu.RUnlock()
	return f.preferences
}

func (f *framePath) setPreferences(settings preferences.Settings) {
	f.preferencesMu.Lock()
	f.preferences = settings
	f.preferencesMu.Unlock()
	if f.downloads != nil {
		f.downloads.SetDir(settings.DownloadDir)
	}
}

func (f *framePath) downloadDirectory() string {
	if dir := f.currentPreferences().DownloadDir; dir != "" {
		return dir
	}
	return f.config.downloadDir
}
