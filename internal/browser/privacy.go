package browser

import (
	"fmt"
	"html"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/history"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
)

type ClearDataRequest struct {
	History      bool
	HistoryScope string
	Cookies      bool
	Cache        bool
	Session      bool
	Storage      bool
}

func ClearDataRequestFromValues(values url.Values) ClearDataRequest {
	req := ClearDataRequest{
		History:      values.Get("history") == "1",
		HistoryScope: values.Get("historyScope"),
		Cookies:      values.Get("cookies") == "1",
		Cache:        values.Get("cache") == "1",
		Session:      values.Get("session") == "1",
		Storage:      values.Get("storage") == "1",
	}
	switch req.HistoryScope {
	case "hour", "today", "all":
	default:
		req.HistoryScope = "all"
	}
	return req
}

func (r ClearDataRequest) Any() bool {
	return r.History || r.Cookies || r.Cache || r.Session || r.Storage
}

func (r ClearDataRequest) HistoryScopeLabel() string {
	switch r.HistoryScope {
	case "hour":
		return "last hour"
	case "today":
		return "today"
	default:
		return "all time"
	}
}

func (r ClearDataRequest) Labels() []string {
	var labels []string
	if r.History {
		labels = append(labels, "browsing history ("+r.HistoryScopeLabel()+")")
	}
	if r.Cookies {
		labels = append(labels, "cookies for all sites")
	}
	if r.Storage {
		labels = append(labels, "local storage for all sites")
	}
	if r.Cache {
		labels = append(labels, "cached page resources")
	}
	if r.Session {
		labels = append(labels, "saved tabs and the crash-recovery journal")
	}
	return labels
}

type CookieSite struct {
	Domain string
	Count  int
}

func SiteCookieCount(client net.HTTP, site string) int {
	if client == nil || client.Jar() == nil {
		return 0
	}
	count := 0
	for _, c := range client.Jar().AllCookies() {
		if strings.EqualFold(c.Domain, strings.TrimSpace(site)) {
			count++
		}
	}
	return count
}

func CookieSites(client net.HTTP) []CookieSite {
	if client == nil || client.Jar() == nil {
		return nil
	}
	counts := make(map[string]int)
	for _, c := range client.Jar().AllCookies() {
		if c.Domain == "" {
			continue
		}
		counts[strings.ToLower(c.Domain)]++
	}
	sites := make([]CookieSite, 0, len(counts))
	for domain, count := range counts {
		sites = append(sites, CookieSite{Domain: domain, Count: count})
	}
	sort.Slice(sites, func(i, j int) bool { return sites[i].Domain < sites[j].Domain })
	return sites
}

func CookieSitesHTML(client net.HTTP) string {
	sites := CookieSites(client)
	if len(sites) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<h2 style="font-size:16px;margin-top:24px;">Cookies by site</h2>
      <p style="color:#5f6368;font-size:13px;">Clear one site without touching cookies stored by the others.</p>
      <table><thead><tr><th>Site</th><th>Cookies</th><th>Action</th></tr></thead><tbody>`)
	for _, site := range sites {
		link := "goosie://settings?action=clear-site-cookies&site=" + url.QueryEscape(site.Domain)
		b.WriteString(fmt.Sprintf(`<tr><td style="font-family:monospace;word-break:break-all;">%s</td><td>%d</td><td><a id="clear-site-%s" class="btn-action danger" href="%s">Clear</a></td></tr>`,
			html.EscapeString(site.Domain), site.Count, html.EscapeString(site.Domain), html.EscapeString(link)))
	}
	b.WriteString(`</tbody></table>`)
	return b.String()
}

func SiteCookieConfirmHTML(site string, count int) string {
	var b strings.Builder
	b.WriteString(`<div role="alertdialog" aria-label="Confirm clearing site cookies" style="background:#fef7e0;border:1px solid #f9ab00;border-radius:6px;padding:12px 16px;margin:16px 0;font-size:13px;color:#b06000;">
      <b>Clear cookies for <code>`)
	b.WriteString(html.EscapeString(site))
	b.WriteString(`</code>?</b> This permanently removes `)
	b.WriteString(fmt.Sprintf("%d cookie(s)", count))
	b.WriteString(` from memory and this profile. Cookies for other sites are kept.
      <form method="GET" action="goosie://settings" style="margin-top:10px;">
        <input type="hidden" name="action" value="clear-site-cookies">
        <input type="hidden" name="site" value="`)
	b.WriteString(html.EscapeString(site))
	b.WriteString(`">
        <input type="hidden" name="confirm" value="1">
        <button id="confirm-clear-site-cookies" class="btn-action danger" type="submit">Yes, clear cookies for this site</button>
        <a class="btn-action secondary" href="goosie://settings">Cancel</a>
      </form>
    </div>`)
	return b.String()
}

func PrivacyConfirmHTML(req ClearDataRequest) string {
	var b strings.Builder
	b.WriteString(`<div role="alertdialog" aria-label="Confirm clearing browsing data" style="background:#fef7e0;border:1px solid #f9ab00;border-radius:6px;padding:12px 16px;margin:16px 0;font-size:13px;color:#b06000;">
      <b>Clear selected browsing data?</b> This permanently removes:
      <ul style="margin:8px 0 8px 18px;padding:0;">`)
	for _, label := range req.Labels() {
		b.WriteString("<li>" + html.EscapeString(label) + "</li>")
	}
	b.WriteString(`</ul>Bookmarks and settings are kept.
      <form method="GET" action="goosie://settings" style="margin-top:10px;">
        <input type="hidden" name="action" value="clear-data">
        <input type="hidden" name="confirm" value="1">`)
	if req.History {
		b.WriteString(`<input type="hidden" name="history" value="1"><input type="hidden" name="historyScope" value="` + html.EscapeString(req.HistoryScope) + `">`)
	}
	if req.Cookies {
		b.WriteString(`<input type="hidden" name="cookies" value="1">`)
	}
	if req.Storage {
		b.WriteString(`<input type="hidden" name="storage" value="1">`)
	}
	if req.Cache {
		b.WriteString(`<input type="hidden" name="cache" value="1">`)
	}
	if req.Session {
		b.WriteString(`<input type="hidden" name="session" value="1">`)
	}
	b.WriteString(`<button id="confirm-clear-data" class="btn-action danger" type="submit">Yes, clear selected data</button>
        <a class="btn-action secondary" href="goosie://settings">Cancel</a>
      </form>
    </div>`)
	return b.String()
}

func ClearSiteCookies(client net.HTTP, private bool, cookieFile, site string) (removed int, problem string) {
	if client == nil || client.Jar() == nil {
		return 0, "cookies are unavailable in this session"
	}
	removed = client.Jar().RemoveForDomain(site)
	if removed == 0 {
		return 0, ""
	}
	if !private && cookieFile != "" {
		if err := client.Jar().Save(cookieFile); err != nil {
			return removed, fmt.Sprintf("cookies for %s were cleared in memory but the profile file could not be updated (%v)", site, err)
		}
	}
	return removed, ""
}

type ClearDataDeps struct {
	History      *history.Store
	Client       net.HTTP
	Storage      *js.OriginStorageRegistry
	Private      bool
	CookieFile   string
	SessionFiles []string
	ClearSession func(files []string) []string
}

func ClearProfileData(req ClearDataRequest, deps ClearDataDeps) (removed, problems []string) {
	if req.History {
		if deps.History == nil {
			problems = append(problems, "browsing history is unavailable in this session")
		} else {
			now := time.Now()
			var count int
			switch req.HistoryScope {
			case "hour":
				count = deps.History.DeleteLastHour(now)
			case "today":
				count = deps.History.DeleteToday(now)
			default:
				count = len(deps.History.Entries())
				deps.History.Clear()
			}
			if err := deps.History.Save(); err != nil {
				problems = append(problems, fmt.Sprintf("browsing history was cleared in memory but could not be saved (%v)", err))
			} else {
				removed = append(removed, fmt.Sprintf("browsing history (%s, %d visits)", req.HistoryScopeLabel(), count))
			}
		}
	}

	if req.Cookies {
		if deps.Client == nil || deps.Client.Jar() == nil {
			problems = append(problems, "cookies are unavailable in this session")
		} else {
			deps.Client.Jar().Clear()
			if !deps.Private && deps.CookieFile != "" {
				if err := os.Remove(deps.CookieFile); err != nil && !os.IsNotExist(err) {
					problems = append(problems, fmt.Sprintf("cookies were cleared in memory but the profile file could not be removed (%v)", err))
				} else {
					removed = append(removed, "cookies for all sites")
				}
			} else {
				removed = append(removed, "cookies")
			}
		}
	}

	if req.Storage {
		switch {
		case deps.Private:
			problems = append(problems, "private sessions do not store profile site data")
		case deps.Storage == nil:
			problems = append(problems, "local storage is unavailable in this session")
		default:
			origins, files, err := deps.Storage.ClearAllLocalStorage()
			if err != nil {
				problems = append(problems, fmt.Sprintf("local storage was cleared in memory but some profile files could not be removed (%v)", err))
			} else {
				removed = append(removed, fmt.Sprintf("local storage (%d origins, %d files)", origins, files))
			}
		}
	}

	if req.Cache {
		if clearer, ok := deps.Client.(net.CacheClearingHTTP); ok {
			clearer.ClearCache()
			removed = append(removed, "cached page resources")
		} else {
			problems = append(problems, "the network client cannot clear its cache")
		}
	}

	if req.Session {
		switch {
		case deps.Private:
			problems = append(problems, "private sessions do not store a profile session")
		case deps.ClearSession == nil:
			problems = append(problems, "saved session files could not be removed: session clearing is unavailable")
		default:
			failed := deps.ClearSession(deps.SessionFiles)
			if len(failed) > 0 {
				problems = append(problems, "saved session files could not be removed: "+strings.Join(failed, "; "))
			} else {
				removed = append(removed, "saved tabs and the crash-recovery journal")
			}
		}
	}
	return removed, problems
}
