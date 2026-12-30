package browser

import (
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/preferences"
)

type PrivacyCardDeps struct {
	Private          bool
	Client           net.HTTP
	CookieFile       string
	ClearProfileData func(req ClearDataRequest) (removed, problems []string)
}

type SettingsPageDeps struct {
	Current         preferences.Settings
	Private         bool
	PreferencesFile string
	SetPreferences  func(preferences.Settings)
	Privacy         PrivacyCardDeps
}

func BuildPrivacySettingsCard(deps PrivacyCardDeps, values url.Values) string {
	var b strings.Builder
	b.WriteString(`<div class="card"><h1>Privacy &amp; browsing data</h1>`)
	if deps.Private {
		b.WriteString(`<p class="empty-state">Private sessions keep browsing data in memory only; they never write browsing data to this profile. There is nothing to clear here.</p></div>`)
		return b.String()
	}

	b.WriteString(`<p>Clear data stored in this profile. Bookmarks and settings are kept.</p>`)
	req := ClearDataRequestFromValues(values)
	if values.Get("action") == "clear-data" {
		switch {
		case !req.Any():
			b.WriteString(NoticeHTML("err", "Select at least one type of data to clear."))
		case values.Get("confirm") == "1":
			removed, problems := deps.ClearProfileData(req)
			switch {
			case len(problems) > 0 && len(removed) > 0:
				b.WriteString(NoticeHTML("err", "Cleared: "+strings.Join(removed, ", ")+". Could not clear: "+strings.Join(problems, "; ")+"."))
			case len(problems) > 0:
				b.WriteString(NoticeHTML("err", "Could not clear: "+strings.Join(problems, "; ")+"."))
			default:
				b.WriteString(NoticeHTML("ok", "Cleared: "+strings.Join(removed, ", ")+"."))
			}
		default:
			b.WriteString(PrivacyConfirmHTML(req))
		}
	}

	if values.Get("action") == "clear-site-cookies" {
		site := strings.TrimSpace(values.Get("site"))
		switch {
		case site == "":
			b.WriteString(NoticeHTML("err", "No site was selected."))
		case values.Get("confirm") == "1":
			removed, problem := ClearSiteCookies(deps.Client, deps.Private, deps.CookieFile, site)
			switch {
			case problem != "":
				b.WriteString(NoticeHTML("err", problem))
			case removed == 0:
				b.WriteString(NoticeHTML("err", "No cookies were found for "+site+"."))
			default:
				b.WriteString(NoticeHTML("ok", fmt.Sprintf("Cleared %d cookie(s) for %s.", removed, site)))
			}
		default:
			if count := SiteCookieCount(deps.Client, site); count == 0 {
				b.WriteString(NoticeHTML("err", "No cookies were found for "+site+"."))
			} else {
				b.WriteString(SiteCookieConfirmHTML(site, count))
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
	b.WriteString(CookieSitesHTML(deps.Client))
	b.WriteString(`</div>`)
	return b.String()
}

func BuildSettingsPageHTML(deps SettingsPageDeps, rawURL string) (title, htmlContent string) {
	settings := deps.Current
	notice := ""
	u, err := url.Parse(rawURL)
	values := url.Values{}
	if u != nil {
		values = u.Query()
	}
	if err != nil {
		notice = NoticeHTML("err", "The settings request could not be parsed.")
	} else if u.Query().Get("save") == "1" {
		if deps.Private {
			notice = NoticeHTML("err", "Private sessions cannot change profile settings.")
		} else {
			candidate := SettingsFromValues(u.Query(), settings)
			if err := preferences.ValidateSearchURLTemplate(candidate.SearchURLTemplate); err != nil {
				notice = NoticeHTML("err", "Search URL was not saved: "+err.Error()+".")
			} else if err := preferences.ValidateDownloadDir(candidate.DownloadDir); err != nil {
				notice = NoticeHTML("err", "Download directory was not saved: "+err.Error()+".")
			} else if err := preferences.ValidateStartupMode(candidate.StartupMode); err != nil {
				notice = NoticeHTML("err", "Startup behavior was not saved: "+err.Error()+".")
			} else if err := preferences.Save(deps.PreferencesFile, candidate); err != nil {
				notice = NoticeHTML("err", "Search URL could not be saved: "+err.Error()+".")
			} else {
				settings = candidate
				deps.SetPreferences(candidate)
				notice = NoticeHTML("ok", "Settings saved for this profile.")
			}
		}
	}

	var b strings.Builder
	b.WriteString(`<div class="card"><h1>Settings</h1><p>Choose the search URL Goosie uses for address bar queries, where new downloads are saved, and what to open on startup. The URL must use <code>{query}</code> exactly once.</p>`)
	b.WriteString(notice)
	if deps.Private {
		b.WriteString(`<p class="empty-state">Profile settings are read-only in a private session.</p>`)
	} else {
		b.WriteString(`<form method="GET" action="goosie://settings" style="max-width:640px;">`)
		b.WriteString(`<input type="hidden" name="save" value="1">`)
		b.WriteString(`<div style="margin-bottom:12px;"><label for="search-url" style="display:block;margin-bottom:6px;">Search URL template</label><input id="search-url" name="searchURLTemplate" value="`)
		b.WriteString(html.EscapeString(settings.SearchURLTemplate))
		b.WriteString(`" required autocomplete="off" style="display:block;width:100%;padding:8px;border:1px solid #dadce0;border-radius:5px;"></div>`)
		b.WriteString(`<div style="margin-bottom:12px;"><label for="download-directory" style="display:block;margin-bottom:6px;">Download directory</label><input id="download-directory" name="downloadDir" value="`)
		b.WriteString(html.EscapeString(settings.DownloadDir))
		b.WriteString(`" required autocomplete="off" style="display:block;width:100%;padding:8px;border:1px solid #dadce0;border-radius:5px;"></div>`)
		if settings.AskDownloadLocation {
			b.WriteString(`<div style="margin-bottom:12px;"><label><input id="ask-download-location" type="checkbox" name="askDownloadLocation" value="1" checked> Ask where to save each download</label></div>`)
		} else {
			b.WriteString(`<div style="margin-bottom:12px;"><label><input id="ask-download-location" type="checkbox" name="askDownloadLocation" value="1"> Ask where to save each download</label></div>`)
		}
		b.WriteString(`<div style="margin-bottom:12px;"><div style="margin-bottom:6px;">On startup</div>`)
		if settings.StartupMode == preferences.StartupNewTab {
			b.WriteString(`<label style="margin-right:16px;"><input id="startup-restore" type="radio" name="startupMode" value="restore"> Continue where you left off</label><label><input id="startup-newtab" type="radio" name="startupMode" value="newtab" checked> Open a new tab</label>`)
		} else {
			b.WriteString(`<label style="margin-right:16px;"><input id="startup-restore" type="radio" name="startupMode" value="restore" checked> Continue where you left off</label><label><input id="startup-newtab" type="radio" name="startupMode" value="newtab"> Open a new tab</label>`)
		}
		b.WriteString(`</div><button id="save-search" class="btn-action" type="submit">Save</button></form>`)
	}
	b.WriteString(`<p style="color:#5f6368;font-size:13px;margin-top:12px;">Example: <code>https://www.google.com/search?q={query}</code></p></div>`)
	b.WriteString(BuildPrivacySettingsCard(deps.Privacy, values))
	return "Settings", PageTemplate("settings", "Settings", b.String())
}
