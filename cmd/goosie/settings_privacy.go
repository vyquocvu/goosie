package main

import (
	"net/url"
	"os"

	"github.com/vyquocvu/goosie/internal/browser"
)

type clearDataRequest = browser.ClearDataRequest

func (f *framePath) buildPrivacySettingsCard(values url.Values) string {
	return browser.BuildPrivacySettingsCard(browser.PrivacyCardDeps{
		Private:          f.config.private,
		Client:           f.client,
		CookieFile:       f.config.cookieFile,
		ClearProfileData: f.clearProfileData,
	}, values)
}

func (f *framePath) clearProfileData(req clearDataRequest) (removed, problems []string) {
	return browser.ClearProfileData(req, f.clearDataDeps())
}

func (f *framePath) clearDataDeps() browser.ClearDataDeps {
	return browser.ClearDataDeps{
		History:      f.history,
		Client:       f.client,
		Storage:      f.storage,
		Private:      f.config.private,
		CookieFile:   f.config.cookieFile,
		SessionFiles: []string{f.config.sessionFile, f.config.sessionActiveFile},
		ClearSession: func(files []string) []string {
			f.sessionMu.Lock()
			defer f.sessionMu.Unlock()
			f.sessionDisabled.Store(true)
			var failed []string
			for _, path := range files {
				if path == "" {
					continue
				}
				if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
					failed = append(failed, err.Error())
				}
			}
			f.setCrashedSession(nil)
			return failed
		},
	}
}
