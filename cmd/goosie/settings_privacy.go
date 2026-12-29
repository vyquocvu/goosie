package main

import (
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/vyquocvu/goosie/internal/browser"
)

type clearDataRequest = browser.ClearDataRequest

func (f *framePath) buildPrivacySettingsCard(values url.Values) string {
	var b strings.Builder
	b.WriteString(`<div class="card"><h1>Privacy &amp; browsing data</h1>`)
	if f.config.private {
		b.WriteString(`<p class="empty-state">Private sessions keep browsing data in memory only; they never write browsing data to this profile. There is nothing to clear here.</p></div>`)
		return b.String()
	}

	b.WriteString(`<p>Clear data stored in this profile. Bookmarks and settings are kept.</p>`)
	req := browser.ClearDataRequestFromValues(values)
	if values.Get("action") == "clear-data" {
		switch {
		case !req.Any():
			b.WriteString(browser.NoticeHTML("err", "Select at least one type of data to clear."))
		case values.Get("confirm") == "1":
			removed, problems := f.clearProfileData(req)
			switch {
			case len(problems) > 0 && len(removed) > 0:
				b.WriteString(browser.NoticeHTML("err", "Cleared: "+strings.Join(removed, ", ")+". Could not clear: "+strings.Join(problems, "; ")+"."))
			case len(problems) > 0:
				b.WriteString(browser.NoticeHTML("err", "Could not clear: "+strings.Join(problems, "; ")+"."))
			default:
				b.WriteString(browser.NoticeHTML("ok", "Cleared: "+strings.Join(removed, ", ")+"."))
			}
		default:
			b.WriteString(browser.PrivacyConfirmHTML(req))
		}
	}

	if values.Get("action") == "clear-site-cookies" {
		site := strings.TrimSpace(values.Get("site"))
		switch {
		case site == "":
			b.WriteString(browser.NoticeHTML("err", "No site was selected."))
		case values.Get("confirm") == "1":
			removed, problem := browser.ClearSiteCookies(f.client, f.config.private, f.config.cookieFile, site)
			switch {
			case problem != "":
				b.WriteString(browser.NoticeHTML("err", problem))
			case removed == 0:
				b.WriteString(browser.NoticeHTML("err", "No cookies were found for "+site+"."))
			default:
				b.WriteString(browser.NoticeHTML("ok", fmt.Sprintf("Cleared %d cookie(s) for %s.", removed, site)))
			}
		default:
			if count := browser.SiteCookieCount(f.client, site); count == 0 {
				b.WriteString(browser.NoticeHTML("err", "No cookies were found for "+site+"."))
			} else {
				b.WriteString(browser.SiteCookieConfirmHTML(site, count))
			}
		}
	}

	b.WriteString(`<form method="GET" action="goosie://settings" style="max-width:640px;margin-top:16px;">
      <input type="hidden" name="action" value="clear-data">
      <div style="margin-bottom:12px;">
        <label for="clear-history"><input id="clear-history" type="checkbox" name="history" value="1"> Browsing history</label>
        <span style="margin-left:8px;">from</span>
        <select id="history-scope" name="historyScope" aria-label="History time range">
          <option value="hour">last hour</option>
          <option value="today">today</option>
          <option value="all" selected>all time</option>
        </select>
      </div>
      <div style="margin-bottom:12px;"><label for="clear-cookies"><input id="clear-cookies" type="checkbox" name="cookies" value="1"> Cookies for all sites</label></div>
      <div style="margin-bottom:12px;"><label for="clear-storage"><input id="clear-storage" type="checkbox" name="storage" value="1"> Local storage for all sites</label></div>
      <div style="margin-bottom:12px;"><label for="clear-cache"><input id="clear-cache" type="checkbox" name="cache" value="1"> Cached page resources</label></div>
      <div style="margin-bottom:12px;"><label for="clear-session"><input id="clear-session" type="checkbox" name="session" value="1"> Saved tabs and the crash-recovery journal</label></div>
      <p style="color:#5f6368;font-size:13px;">Selected data is removed from memory and from this profile's files. Bookmarks and settings are kept.</p>
      <button id="clear-browsing-data" class="btn-action danger" type="submit">Clear selected data</button>
    </form>`)
	b.WriteString(browser.CookieSitesHTML(f.client))
	b.WriteString(`</div>`)
	return b.String()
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
