package browser

import (
	"fmt"
	"html"
	"net/url"
	"os"
	"strings"

	"github.com/vyquocvu/goosie/internal/session"
)

type RestorePageDeps struct {
	Crashed           *session.State
	SessionActiveFile string
	ClearCrashed      func()
	RestoreCrashed    func(session.State)
}

func BuildRestorePageHTML(deps RestorePageDeps, rawURL string) (title, htmlContent string) {
	u, _ := url.Parse(rawURL)
	action := ""
	if u != nil {
		action = u.Query().Get("action")
	}

	crashedSession := deps.Crashed
	if action == "restore" {
		if crashedSession != nil && len(crashedSession.Tabs) > 0 {
			crashed := *crashedSession
			deps.ClearCrashed()
			if deps.SessionActiveFile != "" {
				_ = os.Remove(deps.SessionActiveFile)
			}
			deps.RestoreCrashed(crashed)
			body := fmt.Sprintf(`<div class="card">
      <h1 style="color: #137333;">Session Restored</h1>
      <p style="color: #5f6368; font-size: 15px;">Successfully restored %d tabs from your previous session.</p>
      <p style="margin-top: 16px;"><a class="list-link" href="goosie://version">About Goosie</a> &bull; <a class="list-link" href="goosie://history">History</a></p>
    </div>`, len(crashed.Tabs))
			return "Session Restored - Goosie", PageTemplate("restore", "Session Restored - Goosie", body)
		}
	} else if action == "dismiss" {
		deps.ClearCrashed()
		if deps.SessionActiveFile != "" {
			_ = os.Remove(deps.SessionActiveFile)
		}
		body := `<div class="card">
      <h1>Session Dismissed</h1>
      <p style="color: #5f6368; font-size: 15px;">Previous session data has been discarded.</p>
      <p style="margin-top: 16px;"><a class="list-link" href="goosie://version">About Goosie</a> &bull; <a class="list-link" href="goosie://bookmarks">Bookmarks</a></p>
    </div>`
		return "Session Dismissed - Goosie", PageTemplate("restore", "Session Dismissed - Goosie", body)
	}

	if crashedSession == nil || len(crashedSession.Tabs) == 0 {
		body := `<div class="card">
      <h1>Session Restore</h1>
      <p style="color: #5f6368; font-size: 15px;">No crashed session was detected. All tabs were closed normally.</p>
      <p style="margin-top: 16px;"><a class="list-link" href="goosie://version">About Goosie</a> &bull; <a class="list-link" href="goosie://history">History</a></p>
    </div>`
		return "Session Restore - Goosie", PageTemplate("restore", "Session Restore - Goosie", body)
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<div class="card" style="border-left: 4px solid #ea4335;">
      <h1 style="color: #d93025;">Goosie did not shut down cleanly</h1>
      <p style="color: #5f6368; font-size: 15px; line-height: 1.5;">
        Goosie closed unexpectedly while tabs were open. You can restore your open tabs and navigation history below, or start fresh.
      </p>
      <div style="margin: 20px 0 10px 0;">
        <a class="btn-action" href="goosie://restore?action=restore" style="padding: 8px 16px; font-size: 14px;">Restore %d Tabs</a>
        <a class="btn-action secondary" href="goosie://restore?action=dismiss" style="padding: 8px 16px; font-size: 14px;">Don't Restore</a>
      </div>
    </div>
    <div class="card">
      <h2>Tabs to restore (%d):</h2>`, len(crashedSession.Tabs), len(crashedSession.Tabs)))

	for i, t := range crashedSession.Tabs {
		titleText := t.Title
		if titleText == "" {
			titleText = t.URL
		}
		if titleText == "" {
			titleText = "Untitled Tab"
		}
		activeBadge := ""
		if i == crashedSession.Active {
			activeBadge = ` <span class="badge badge-active" style="margin-left: 6px;">Active</span>`
		}
		b.WriteString(fmt.Sprintf(`
      <div class="list-item">
        <div class="list-title">%s%s</div>
        <div class="list-meta" style="word-break: break-all;">%s</div>
      </div>`, html.EscapeString(titleText), activeBadge, html.EscapeString(t.URL)))
	}
	b.WriteString(`</div>`)

	return "Restore Session - Goosie", PageTemplate("restore", "Restore Session - Goosie", b.String())
}
