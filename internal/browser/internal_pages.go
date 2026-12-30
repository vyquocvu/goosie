package browser

import (
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/bookmarks"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/download"
	"github.com/vyquocvu/goosie/internal/flags"
	"github.com/vyquocvu/goosie/internal/history"
	"github.com/vyquocvu/goosie/internal/userscript"
)

type VersionPageData struct {
	TabCount         int
	ClosedCount      int
	BookmarkCount    int
	HistoryCount     int
	Theme            string
	DarkMode         bool
	HighContrast     bool
	MaxDocumentBytes int
}

func BuildVersionPageHTML(data VersionPageData) (string, string) {
	body := fmt.Sprintf(`
  <div class="card">
    <h1>About Goosie</h1>
    <p style="color: #5f6368; font-size: 14px;">An independent, modern, high-performance web browser written in Go.</p>
    <h2>Environment & Runtime</h2>
    <table>
      <tr><td class="label">Version</td><td class="val">Goosie v0.2.0-dev (Phase M1)</td></tr>
      <tr><td class="label">Go Version</td><td class="val">%s</td></tr>
      <tr><td class="label">Platform / Arch</td><td class="val">%s / %s</td></tr>
      <tr><td class="label">CPU Cores</td><td class="val">%d</td></tr>
    </table>

    <h2>Engine Architecture</h2>
    <table>
      <tr><td class="label">Pipeline</td><td class="val">Parse → Style → Layout → Paint</td></tr>
      <tr><td class="label">Frame Path</td><td class="val">256px Tile Rasterizer, Damage-Blit Composer, Vsync UI Loop</td></tr>
      <tr><td class="label">Layout Arena</td><td class="val">Block, Inline, Float, Flex, Grid, Table, Positioning</td></tr>
      <tr><td class="label">JavaScript Engine</td><td class="val">Per-document Goja Runtime</td></tr>
    </table>

    <h2>Resource Caps (Modern Standard)</h2>
    <table>
      <tr><td class="label">MaxDocumentBytes</td><td class="val">%d MiB (%d bytes)</td></tr>
      <tr><td class="label">MaxDocumentNodes</td><td class="val">%s</td></tr>
      <tr><td class="label">MaxLayoutObjects</td><td class="val">%s</td></tr>
      <tr><td class="label">MaxDocumentTiles</td><td class="val">%s tiles</td></tr>
    </table>

    <h2>Network & Security Posture</h2>
    <table>
      <tr><td class="label">Ad & Tracker Shield</td><td class="val"><span class="badge badge-completed">Active</span></td></tr>
      <tr><td class="label">DNS-over-HTTPS</td><td class="val">RFC 8484 Compliant Resolver</td></tr>
      <tr><td class="label">Cookie Security</td><td class="val">RFC 6265 with HttpOnly & SameSite Isolation</td></tr>
      <tr><td class="label">Web Storage API</td><td class="val">Origin-Scoped Atomic Persistence</td></tr>
    </table>

    <h2>Appearance &amp; Theme Mode</h2>
    <table>
      <tr><td class="label">Configured Theme</td><td class="val"><span class="badge badge-completed">%s</span></td></tr>
      <tr><td class="label">Dark Scheme Active</td><td class="val">%t</td></tr>
      <tr><td class="label">High Contrast Active</td><td class="val">%t</td></tr>
    </table>

    <h2>Active Session Metrics</h2>
    <table>
      <tr><td class="label">Open Tabs</td><td class="val">%d</td></tr>
      <tr><td class="label">Reopen Stack</td><td class="val">%d closed tab(s)</td></tr>
      <tr><td class="label">Saved Bookmarks</td><td class="val">%d</td></tr>
      <tr><td class="label">History Records</td><td class="val">%d visits</td></tr>
    </table>
  </div>
`, runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.NumCPU(),
		data.MaxDocumentBytes/(1024*1024), data.MaxDocumentBytes,
		"1,000,000", "4,194,304", "524,288",
		data.Theme, data.DarkMode, data.HighContrast,
		data.TabCount, data.ClosedCount, data.BookmarkCount, data.HistoryCount)

	return "About Goosie", PageTemplate("version", "About Goosie", body)
}

func BuildBookmarksPageHTML(store *bookmarks.Store, rawURL string) (string, string) {
	u, _ := url.Parse(rawURL)
	action, targetURL, newTitle, query := "", "", "", ""
	if u != nil {
		action = u.Query().Get("action")
		targetURL = u.Query().Get("url")
		newTitle = u.Query().Get("title")
		query = strings.TrimSpace(u.Query().Get("q"))
	}

	var b strings.Builder
	b.WriteString(`<div class="card"><h1>Bookmarks</h1>`)

	if store == nil {
		b.WriteString(`<div class="empty-state">Bookmark storage is unavailable in this session.<br><small style="margin-top: 8px; display:inline-block;">Private sessions never read or write your profile's bookmarks.</small></div></div>`)
		return "Bookmarks", PageTemplate("bookmarks", "Bookmarks", b.String())
	}

	notice := ""
	switch action {
	case "delete":
		if targetURL == "" {
			notice = NoticeHTML("err", "Delete failed: no bookmark URL was provided.")
		} else if store.Delete(targetURL) {
			if err := store.Save(); err != nil {
				notice = NoticeHTML("err", fmt.Sprintf("Bookmark removed for this session, but saving to disk failed: %v", err))
			} else {
				notice = NoticeHTML("ok", "Bookmark removed and saved.")
			}
		} else {
			notice = NoticeHTML("err", "Bookmark not found; it may already have been removed.")
		}
	case "rename":
		trimmed := strings.TrimSpace(newTitle)
		if targetURL == "" || trimmed == "" {
			notice = NoticeHTML("err", "Rename failed: a bookmark URL and a non-empty title are required.")
		} else if store.Rename(targetURL, trimmed) {
			if err := store.Save(); err != nil {
				notice = NoticeHTML("err", fmt.Sprintf("Title updated for this session, but saving to disk failed: %v", err))
			} else {
				notice = NoticeHTML("ok", "Bookmark title updated and saved.")
			}
		} else {
			notice = NoticeHTML("err", "Bookmark not found; it may already have been removed.")
		}
	case "add":
		trimmedURL := strings.TrimSpace(targetURL)
		trimmedTitle := strings.TrimSpace(newTitle)
		lowerURL := strings.ToLower(trimmedURL)
		if trimmedURL == "" {
			notice = NoticeHTML("err", "Add failed: a bookmark URL is required.")
		} else if !strings.HasPrefix(lowerURL, "http://") && !strings.HasPrefix(lowerURL, "https://") && !strings.HasPrefix(lowerURL, "goosie://") {
			notice = NoticeHTML("err", "Add failed: only http://, https://, and goosie:// URLs can be bookmarked.")
		} else {
			if trimmedTitle == "" {
				trimmedTitle = trimmedURL
			}
			if store.Contains(trimmedURL) {
				store.Rename(trimmedURL, trimmedTitle)
			} else {
				store.Toggle(trimmedURL, trimmedTitle)
			}
			if err := store.Save(); err != nil {
				notice = NoticeHTML("err", fmt.Sprintf("Bookmark added for this session, but saving to disk failed: %v", err))
			} else {
				notice = NoticeHTML("ok", "Bookmark added and saved.")
			}
		}
	}
	b.WriteString(notice)

	b.WriteString(`<form action="goosie://bookmarks" method="GET" style="display:flex;gap:8px;margin-bottom:14px;flex-wrap:wrap;">
      <input type="hidden" name="action" value="add">
      <input type="text" name="url" placeholder="https://example.com" aria-label="Bookmark URL" style="flex:2;min-width:200px;padding:8px 10px;border:1px solid #dadce0;border-radius:4px;font-size:13px;">
      <input type="text" name="title" placeholder="Title (optional)" aria-label="Bookmark Title" style="flex:1;min-width:140px;padding:8px 10px;border:1px solid #dadce0;border-radius:4px;font-size:13px;">
      <button type="submit" class="btn-action" style="border:none;cursor:pointer;">Add Bookmark</button>
    </form>`)

	b.WriteString(SearchFormHTML("bookmarks", "Search bookmarks by title or URL...", query))
	if query != "" {
		b.WriteString(fmt.Sprintf(`<p style="font-size:13px;color:#5f6368;margin:-8px 0 14px 0;">Filtered by "%s" &bull; <a class="list-link" href="goosie://bookmarks">Clear search</a></p>`, html.EscapeString(query)))
	}

	entries := store.Search(query)
	if len(entries) == 0 {
		if query != "" {
			b.WriteString(`<div class="empty-state">No bookmarks match your search.</div>`)
		} else {
			b.WriteString(`<div class="empty-state">No bookmarks saved yet.<br><small style="margin-top: 8px; display:inline-block;">Tip: Press <b>Cmd+D</b> while browsing to star your favorite pages.</small></div>`)
		}
	}

	qSuffix := ""
	if query != "" {
		qSuffix = "&q=" + url.QueryEscape(query)
	}
	for _, bm := range entries {
		title := bm.Title
		if title == "" {
			title = bm.URL
		}
		dateStr := bm.Added.Format("Jan 02, 2006 15:04")
		delLink := fmt.Sprintf(`goosie://bookmarks?action=delete&url=%s%s`, url.QueryEscape(bm.URL), qSuffix)
		qHidden := ""
		if query != "" {
			qHidden = fmt.Sprintf(`<input type="hidden" name="q" value="%s">`, html.EscapeString(query))
		}
		b.WriteString(fmt.Sprintf(`
      <div class="list-item">
        <div style="display:flex;justify-content:space-between;align-items:flex-start;gap:12px;">
          <div style="min-width:0;flex:1;">
            <div class="list-title">%s</div>
            <div class="list-meta" style="word-break:break-all;">★ Starred on %s &bull; <span style="font-family: monospace;">%s</span></div>
            <form action="goosie://bookmarks" method="GET" style="display:flex;gap:6px;margin-top:8px;max-width:420px;">
              <input type="hidden" name="action" value="rename">
              <input type="hidden" name="url" value="%s">
              %s
              <input type="text" name="title" value="%s" aria-label="Title for %s" style="flex:1;padding:4px 8px;border:1px solid #dadce0;border-radius:4px;font-size:12px;">
              <button type="submit" class="btn-action secondary" style="border:1px solid #dadce0;cursor:pointer;">Rename</button>
            </form>
          </div>
          <div style="white-space:nowrap;"><a class="btn-action danger" href="%s">Delete</a></div>
        </div>
      </div>`,
			EntryTitleHTML(bm.URL, title),
			dateStr, html.EscapeString(bm.URL),
			html.EscapeString(bm.URL),
			qHidden,
			html.EscapeString(bm.Title), html.EscapeString(bm.URL),
			delLink))
	}
	b.WriteString(`</div>`)
	return "Bookmarks", PageTemplate("bookmarks", "Bookmarks", b.String())
}

func BuildHistoryPageHTML(store *history.Store, rawURL string) (string, string) {
	u, _ := url.Parse(rawURL)
	action, targetURL, atParam, confirm, query := "", "", "", "", ""
	if u != nil {
		action = u.Query().Get("action")
		targetURL = u.Query().Get("url")
		atParam = u.Query().Get("at")
		confirm = u.Query().Get("confirm")
		query = strings.TrimSpace(u.Query().Get("q"))
	}

	var b strings.Builder
	b.WriteString(`<div class="card">
    <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:12px;">
      <h1 style="margin:0;">Browsing History</h1>`)
	if store != nil {
		b.WriteString(`<a class="btn-action danger" href="goosie://history?action=clear">Clear All History</a>`)
	}
	b.WriteString(`</div>`)

	if store == nil {
		b.WriteString(`<div class="empty-state">History storage is unavailable in this session.<br><small style="margin-top: 8px; display:inline-block;">Private sessions never read or write your profile's history.</small></div></div>`)
		return "Browsing History", PageTemplate("history", "Browsing History", b.String())
	}

	notice := ""
	switch action {
	case "delete":
		at, err := time.Parse(time.RFC3339Nano, atParam)
		switch {
		case targetURL == "" || atParam == "" || err != nil:
			notice = NoticeHTML("err", "Delete failed: the history entry reference was missing or malformed.")
		case store.DeleteEntry(targetURL, at):
			if err := store.Save(); err != nil {
				notice = NoticeHTML("err", fmt.Sprintf("Entry removed for this session, but saving to disk failed: %v", err))
			} else {
				notice = NoticeHTML("ok", "History entry removed and saved.")
			}
		default:
			notice = NoticeHTML("err", "History entry not found; it may already have been removed.")
		}
	case "clear":
		if confirm == "1" {
			store.Clear()
			if err := store.Save(); err != nil {
				notice = NoticeHTML("err", fmt.Sprintf("History cleared for this session, but saving to disk failed: %v", err))
			} else {
				notice = NoticeHTML("ok", "Browsing history cleared and saved.")
			}
		} else {
			count := len(store.Entries())
			b.WriteString(fmt.Sprintf(`<div role="alertdialog" aria-label="Confirm clearing history" style="background:#fef7e0;border:1px solid #f9ab00;border-radius:6px;padding:12px 16px;margin-bottom:16px;font-size:13px;color:#b06000;">
        <b>Clear all browsing history?</b> This permanently removes %d visit(s) from this profile. Bookmarks are kept.
        <div style="margin-top:10px;">
          <a class="btn-action danger" href="goosie://history?action=clear&confirm=1">Yes, Clear History</a>
          <a class="btn-action secondary" href="goosie://history">Cancel</a>
        </div>
      </div>`, count))
		}
	}
	b.WriteString(notice)

	b.WriteString(SearchFormHTML("history", "Search history by title or URL...", query))
	if query != "" {
		b.WriteString(fmt.Sprintf(`<p style="font-size:13px;color:#5f6368;margin:-8px 0 14px 0;">Filtered by "%s" &bull; <a class="list-link" href="goosie://history">Clear search</a></p>`, html.EscapeString(query)))
	}

	entries := store.Search(query)
	if len(entries) == 0 {
		if query != "" {
			b.WriteString(`<div class="empty-state">No history entries match your search.</div>`)
		} else {
			b.WriteString(`<div class="empty-state">Your browsing history is currently empty.</div>`)
		}
	}

	qSuffix := ""
	if query != "" {
		qSuffix = "&q=" + url.QueryEscape(query)
	}
	for i := len(entries) - 1; i >= 0; i-- {
		h := entries[i]
		title := h.Title
		if title == "" {
			title = h.URL
		}
		dateStr := h.At.Format("Jan 02, 2006 15:04:05")
		delLink := fmt.Sprintf(`goosie://history?action=delete&url=%s&at=%s%s`,
			url.QueryEscape(h.URL), url.QueryEscape(h.At.Format(time.RFC3339Nano)), qSuffix)
		b.WriteString(fmt.Sprintf(`
      <div class="list-item">
        <div style="display:flex;justify-content:space-between;align-items:flex-start;gap:12px;">
          <div style="min-width:0;flex:1;">
            <div class="list-title">%s</div>
            <div class="list-meta" style="word-break:break-all;">Visited at %s &bull; <span style="font-family: monospace;">%s</span></div>
          </div>
          <div style="white-space:nowrap;"><a class="btn-action danger" href="%s">Delete</a></div>
        </div>
      </div>`,
			EntryTitleHTML(h.URL, title),
			dateStr, html.EscapeString(h.URL),
			delLink))
	}
	b.WriteString(`</div>`)
	return "Browsing History", PageTemplate("history", "Browsing History", b.String())
}

func BuildDownloadsPageHTML(mgr *download.Manager, configuredDir string, rawURL string) (string, string) {
	notice := ""
	if u, err := url.Parse(rawURL); err == nil {
		notice = RunDownloadPageAction(mgr, u)
	}

	var b strings.Builder
	b.WriteString(`<div class="card">
    <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 12px;">
      <h1 style="margin: 0;">Downloads</h1>
      <div>
        <a class="btn-action secondary" href="goosie://downloads?action=clear">Clear Finished</a>
      </div>
    </div>`)
	b.WriteString(notice)

	managerDir := ""
	if mgr != nil {
		managerDir = mgr.Dir()
	}
	dir := DownloadPageDir(managerDir, configuredDir)
	b.WriteString(fmt.Sprintf(`<p style="color: #5f6368; font-size: 13px; margin-bottom: 18px;">Save directory: <code style="background: #f1f3f4; padding: 2px 6px; border-radius: 3px;">%s</code></p>`, html.EscapeString(dir)))

	renderedFiles := make(map[string]bool)
	hasItems := false

	if mgr != nil {
		items := mgr.Items()
		for i := len(items) - 1; i >= 0; i-- {
			it := items[i]
			hasItems = true
			if it.LocalPath != "" {
				renderedFiles[it.LocalPath] = true
			}

			badgeClass := "badge-completed"
			switch it.Status {
			case download.StatusActive:
				badgeClass = "badge-active"
			case download.StatusPaused:
				badgeClass = "badge-paused"
			case download.StatusFailed:
				badgeClass = "badge-failed"
			case download.StatusCanceled:
				badgeClass = "badge-canceled"
			}

			b.WriteString(`<div class="list-item">`)
			b.WriteString(fmt.Sprintf(`<div style="display: flex; justify-content: space-between; align-items: flex-start;">
        <div>
          <span class="list-title">%s</span>
          <span class="badge %s" style="margin-left: 8px;">%s</span>
        </div>`, html.EscapeString(it.Filename), badgeClass, html.EscapeString(string(it.Status))))

			b.WriteString(`<div>`)
			if it.Status == download.StatusActive {
				if mgr.Pausable(it.ID) {
					b.WriteString(fmt.Sprintf(`<a class="btn-action secondary" href="goosie://downloads?action=pause&id=%s">Pause</a>`, html.EscapeString(it.ID)))
				}
				b.WriteString(fmt.Sprintf(`<a class="btn-action danger" href="goosie://downloads?action=cancel&id=%s">Cancel</a>`, html.EscapeString(it.ID)))
			} else if it.Status == download.StatusPaused {
				if mgr.Resumable(it.ID) {
					b.WriteString(fmt.Sprintf(`<a class="btn-action" href="goosie://downloads?action=resume&id=%s">Resume</a>`, html.EscapeString(it.ID)))
				}
				b.WriteString(fmt.Sprintf(`<a class="btn-action danger" href="goosie://downloads?action=cancel&id=%s">Cancel</a>`, html.EscapeString(it.ID)))
			} else if it.Status == download.StatusCompleted && it.LocalPath != "" {
				b.WriteString(fmt.Sprintf(`<a class="btn-action" href="goosie://downloads?action=open&id=%s">Open</a>`, url.QueryEscape(it.ID)))
				b.WriteString(fmt.Sprintf(`<a class="btn-action secondary" href="goosie://downloads?action=reveal&id=%s">Show in Finder</a>`, url.QueryEscape(it.ID)))
			}
			b.WriteString(`</div></div>`)

			meta := it.FormattedSize()
			if it.Status == download.StatusActive || it.Status == download.StatusPaused {
				if it.Speed() > 0 {
					meta += fmt.Sprintf(" &bull; %s", it.FormattedSpeed())
				}
				if pct := it.Percent(); pct >= 0 {
					meta += fmt.Sprintf(" &bull; %.0f%%", pct)
				} else {
					meta += " &bull; size unknown"
				}
			} else if !it.EndTime.IsZero() {
				meta += fmt.Sprintf(" &bull; %s", it.EndTime.Format("Jan 02, 2006 15:04"))
			}
			if it.Error != "" {
				meta += fmt.Sprintf(" &bull; <span style='color: #c5221f;'>%s</span>", html.EscapeString(it.Error))
			}
			b.WriteString(fmt.Sprintf(`<div class="list-meta">%s</div>`, meta))

			if it.Status == download.StatusActive || it.Status == download.StatusPaused {
				if pct := it.Percent(); pct < 0 {
					b.WriteString(`<div class="progress-track indeterminate"><div class="progress-bar"></div></div>`)
				} else {
					b.WriteString(fmt.Sprintf(`<div class="progress-track"><div class="progress-bar" style="width: %.1f%%;"></div></div>`, pct))
				}
			}
			b.WriteString(`</div>`)
		}
	}

	files, _ := os.ReadDir(dir)
	for _, fi := range files {
		if fi.IsDir() || strings.HasPrefix(fi.Name(), ".") || strings.Contains(fi.Name(), ".goosie-download") {
			continue
		}
		fullPath := filepath.Join(dir, fi.Name())
		if renderedFiles[fullPath] {
			continue
		}
		info, err := fi.Info()
		if err != nil {
			continue
		}
		hasItems = true
		sizeStr := FormatFileSize(info.Size())
		modStr := info.ModTime().Format("Jan 02, 2006 15:04")
		b.WriteString(fmt.Sprintf(`
      <div class="list-item">
        <div style="display: flex; justify-content: space-between; align-items: flex-start;">
          <div>
            <span class="list-title">%s</span>
            <span class="badge badge-completed" style="margin-left: 8px;">Saved</span>
          </div>
          <div>
            <a class="btn-action" href="goosie://downloads?action=open&path=%s">Open</a>
            <a class="btn-action secondary" href="goosie://downloads?action=reveal&path=%s">Show in Finder</a>
          </div>
        </div>
        <div class="list-meta">%s &bull; Modified %s &bull; <span style="font-family: monospace;">%s</span></div>
      </div>`, html.EscapeString(fi.Name()), url.QueryEscape(fullPath), url.QueryEscape(fullPath), sizeStr, modStr, html.EscapeString(fullPath)))
	}

	if !hasItems {
		b.WriteString(`<div class="empty-state">No downloaded files found.</div>`)
	}
	b.WriteString(`</div>`)
	return "Downloads", PageTemplate("downloads", "Downloads", b.String())
}

func BuildExtensionsPageHTML(mgr *userscript.Manager, rawURL string) (title, htmlContent string) {
	u, _ := url.Parse(rawURL)
	action := ""
	id := ""
	if u != nil {
		action = u.Query().Get("action")
		id = u.Query().Get("id")
	}

	if action == "toggle" && id != "" && mgr != nil {
		s := mgr.ScriptByID(id)
		if s != nil {
			mgr.SetEnabled(id, !s.Enabled)
		}
	}

	var scripts []*userscript.Script
	dir := ""
	if mgr != nil {
		scripts = mgr.Scripts()
		dir = mgr.Dir()
	}

	var b strings.Builder
	b.WriteString(`<div class="card">
      <h1>Extensions &amp; User Scripts</h1>
      <p style="color: #5f6368; font-size: 14px;">
        Manage custom user scripts and extensions. Drop <code>*.user.js</code> scripts into your profile's scripts folder to automatically inject custom styling and behavior.
      </p>`)

	if dir != "" {
		b.WriteString(fmt.Sprintf(`<p style="font-size: 13px; color: #5f6368; margin-top: 8px;">Folder: <code>%s</code></p>`, html.EscapeString(dir)))
	}
	b.WriteString(`</div>`)

	if len(scripts) == 0 {
		b.WriteString(`<div class="card empty-state">
      <p style="font-size: 16px; font-weight: 500; margin-bottom: 8px;">No User Scripts Installed</p>
      <p style="color: #5f6368; font-size: 13px;">Save Greasemonkey / Tampermonkey compatible <code>.user.js</code> files to your userscripts directory to customize any website.</p>
    </div>`)
		return "Extensions - Goosie", PageTemplate("extensions", "Extensions - Goosie", b.String())
	}

	b.WriteString(`<div class="card">
      <h2>Installed Scripts (` + strconv.Itoa(len(scripts)) + `)</h2>`)

	for _, s := range scripts {
		statusBadge := `<span class="badge badge-completed">Enabled</span>`
		toggleBtn := fmt.Sprintf(`<a class="btn-action secondary" href="goosie://extensions?action=toggle&id=%s">Disable</a>`, url.QueryEscape(s.ID))
		if !s.Enabled {
			statusBadge = `<span class="badge badge-canceled">Disabled</span>`
			toggleBtn = fmt.Sprintf(`<a class="btn-action" href="goosie://extensions?action=toggle&id=%s">Enable</a>`, url.QueryEscape(s.ID))
		}

		desc := s.Description
		if desc == "" {
			desc = "No description provided."
		}

		matchSummary := strings.Join(s.Matches, ", ")
		if matchSummary == "" {
			matchSummary = strings.Join(s.Includes, ", ")
		}
		if matchSummary == "" {
			matchSummary = "All URLs (<all_urls>)"
		}

		b.WriteString(fmt.Sprintf(`
      <div class="list-item" style="padding: 16px 0;">
        <div style="display: flex; justify-content: space-between; align-items: flex-start;">
          <div>
            <div class="list-title" style="font-size: 16px;">%s <span style="font-size: 12px; font-weight: normal; color: #5f6368;">v%s</span> %s</div>
            <div style="font-size: 13px; color: #3c4043; margin-top: 4px;">%s</div>
            <div class="list-meta" style="margin-top: 6px;">
              <strong>Matches:</strong> <code>%s</code> &bull; <strong>Run-at:</strong> <code>%s</code>
            </div>
          </div>
          <div style="margin-left: 16px; white-space: nowrap;">
            %s
          </div>
        </div>
      </div>`,
			html.EscapeString(s.Name),
			html.EscapeString(s.Version),
			statusBadge,
			html.EscapeString(desc),
			html.EscapeString(matchSummary),
			html.EscapeString(string(s.RunAt)),
			toggleBtn,
		))
	}
	b.WriteString(`</div>`)

	return "Extensions - Goosie", PageTemplate("extensions", "Extensions - Goosie", b.String())
}

func BuildFlagsPageHTML(mgr *flags.Manager, rawURL string) (title, htmlContent string) {
	u, _ := url.Parse(rawURL)
	action := ""
	id := ""
	query := ""
	if u != nil {
		action = u.Query().Get("action")
		id = u.Query().Get("id")
		query = strings.ToLower(strings.TrimSpace(u.Query().Get("q")))
	}

	if mgr != nil {
		switch action {
		case "toggle":
			if id != "" {
				mgr.SetEnabled(id, !mgr.IsEnabled(id))
				_ = mgr.Save()
			}
		case "reset":
			mgr.ResetAll()
			_ = mgr.Save()
		}
	}

	var allFlags []flags.Flag
	hasModified := false
	if mgr != nil {
		allFlags = mgr.Flags()
		hasModified = mgr.HasNonDefault()
	}

	var b strings.Builder
	b.WriteString(`<div class="card">
      <h1>Experiments &amp; Feature Flags</h1>
      <p style="color: #5f6368; font-size: 14px; margin-top: 4px;">
        Configure advanced engine capabilities and experimental features. Use caution: experimental features may impact browser performance, stability, or web compatibility.
      </p>`)

	if hasModified {
		b.WriteString(`<div style="background-color: #fef7e0; border: 1px solid #f9ab00; border-radius: 6px; padding: 12px 16px; margin-top: 14px; color: #b06000; font-size: 13px; font-weight: 500;">
        <strong>Warning:</strong> You have modified experimental feature flags. Your changes will take full effect after restarting Goosie.
      </div>`)
	}

	b.WriteString(`<div style="display: flex; justify-content: space-between; align-items: center; margin-top: 16px;">
        <form action="goosie://flags" method="GET" style="display: flex; gap: 8px; flex: 1; max-width: 400px;">
          <input type="text" name="q" placeholder="Search flags..." value="` + html.EscapeString(query) + `" style="flex: 1; padding: 6px 10px; border: 1px solid #dadce0; border-radius: 4px; font-size: 13px;">
          <button type="submit" class="btn-action" style="cursor: pointer; border: none;">Search</button>
        </form>
        <div>
          <a class="btn-action secondary" href="goosie://flags?action=reset">Reset All to Default</a>
        </div>
      </div>
    </div>`)

	var filtered []flags.Flag
	for _, fl := range allFlags {
		if query == "" || strings.Contains(strings.ToLower(fl.Name), query) || strings.Contains(strings.ToLower(fl.Description), query) || strings.Contains(strings.ToLower(fl.ID), query) {
			filtered = append(filtered, fl)
		}
	}

	if len(filtered) == 0 {
		b.WriteString(`<div class="card empty-state">
        <p style="font-size: 15px; font-weight: 500;">No flags match your search query.</p>
        <p style="color: #5f6368; font-size: 13px; margin-top: 6px;"><a href="goosie://flags" style="color: #1a73e8;">Clear search</a> to view all available feature flags.</p>
      </div>`)
		return "Experiments - Goosie", PageTemplate("flags", "Experiments - Goosie", b.String())
	}

	b.WriteString(`<div class="card">
      <h2>Available Feature Flags (` + strconv.Itoa(len(filtered)) + `)</h2>`)

	for _, fl := range filtered {
		statusBadge := `<span class="badge" style="background:#f1f3f4; color:#5f6368;">Default</span>`
		if fl.Enabled != fl.Default {
			if fl.Enabled {
				statusBadge = `<span class="badge badge-completed">Enabled</span>`
			} else {
				statusBadge = `<span class="badge badge-canceled">Disabled</span>`
			}
		}

		toggleText := "Disable"
		btnCls := "secondary"
		if !fl.Enabled {
			toggleText = "Enable"
			btnCls = ""
		}
		toggleLink := fmt.Sprintf(`goosie://flags?action=toggle&id=%s`, url.QueryEscape(fl.ID))
		if query != "" {
			toggleLink += "&q=" + url.QueryEscape(query)
		}

		defaultDesc := "Default: Enabled"
		if !fl.Default {
			defaultDesc = "Default: Disabled"
		}

		b.WriteString(fmt.Sprintf(`
      <div class="list-item" style="padding: 16px 0;">
        <div style="display: flex; justify-content: space-between; align-items: flex-start;">
          <div>
            <div class="list-title" style="font-size: 15px;">%s %s</div>
            <div style="font-size: 13px; color: #3c4043; margin-top: 4px;">%s</div>
            <div class="list-meta" style="margin-top: 6px;">
              <code>#%s</code> &bull; <span style="color: #5f6368;">%s</span>
            </div>
          </div>
          <div style="margin-left: 16px; white-space: nowrap;">
            <a class="btn-action %s" href="%s">%s</a>
          </div>
        </div>
      </div>`,
			html.EscapeString(fl.Name),
			statusBadge,
			html.EscapeString(fl.Description),
			html.EscapeString(fl.ID),
			defaultDesc,
			btnCls,
			toggleLink,
			toggleText,
		))
	}

	b.WriteString(`</div>`)
	return "Experiments - Goosie", PageTemplate("flags", "Experiments - Goosie", b.String())
}

func BuildReaderPageHTML(doc *dom.Document, rawURL, targetURL string) (title, htmlContent string) {
	u, _ := url.Parse(rawURL)
	theme := "light"
	if u != nil {
		if t := u.Query().Get("theme"); t != "" {
			theme = t
		}
	}

	if doc == nil {
		body := `<div class="card">
      <h1>Reader Mode</h1>
      <p style="color: #5f6368;">No readable document is currently available.</p>
      <p>Navigate to an article or blog post in any tab and press <code>Cmd+Shift+R</code> to view it in distraction-free Reader Mode.</p>
    </div>`
		return "Reader Mode", PageTemplate("", "Reader Mode", body)
	}

	art := ExtractArticle(doc, targetURL, theme)
	return art.Title + " - Reader Mode", RenderReaderPageHTML(art)
}
