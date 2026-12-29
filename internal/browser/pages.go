package browser

import (
	"fmt"
	"html"
	"net/url"
	"strings"
)

func internalNavHeader(active string) string {
	links := []struct {
		ID   string
		Name string
		URL  string
	}{
		{"version", "About", "goosie://version"},
		{"bookmarks", "Bookmarks", "goosie://bookmarks"},
		{"history", "History", "goosie://history"},
		{"downloads", "Downloads", "goosie://downloads"},
		{"inspect", "Inspector", "goosie://inspect"},
		{"extensions", "Extensions", "goosie://extensions"},
		{"flags", "Flags", "goosie://flags"},
		{"settings", "Settings", "goosie://settings"},
	}

	var b strings.Builder
	b.WriteString(`<div class="header">
  <div class="logo">Goosie Browser</div>
  <div class="nav-links">`)
	for _, l := range links {
		cls := "nav-link"
		if l.ID == active {
			cls += " active"
		}
		b.WriteString(fmt.Sprintf(`<a class="%s" href="%s">%s</a>`, cls, l.URL, l.Name))
	}
	b.WriteString(`</div></div>`)
	return b.String()
}

func PageTemplate(activeTab, title, bodyHTML string) string {
	nav := internalNavHeader(activeTab)
	return fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<title>%s</title>
<style>
body {
  font-family: sans-serif;
  background-color: #f8f9fa;
  color: #202124;
  margin: 0;
  padding: 0;
}
.header {
  background-color: #ffffff;
  border-bottom: 1px solid #dadce0;
  padding: 16px 32px;
  margin-bottom: 24px;
}
.logo {
  font-size: 20px;
  font-weight: 700;
  color: #1a73e8;
  margin-bottom: 12px;
}
.nav-links {
  margin-top: 4px;
}
.nav-link {
  display: inline-block;
  color: #5f6368;
  text-decoration: none;
  font-size: 14px;
  font-weight: 500;
  margin-right: 20px;
  padding-bottom: 4px;
}
.nav-link.active {
  color: #1a73e8;
  border-bottom: 2px solid #1a73e8;
  font-weight: 700;
}
.container {
  max-width: 800px;
  margin: 0 auto;
  padding: 0 24px 48px 24px;
}
.card {
  background-color: #ffffff;
  border: 1px solid #dadce0;
  border-radius: 8px;
  padding: 24px;
  margin-bottom: 20px;
}
h1 {
  font-size: 22px;
  font-weight: 600;
  margin-top: 0;
  margin-bottom: 16px;
  color: #202124;
}
h2 {
  font-size: 16px;
  font-weight: 600;
  margin-top: 20px;
  margin-bottom: 12px;
  color: #3c4043;
}
table {
  width: 100%%;
  border-collapse: collapse;
}
td {
  padding: 8px 12px;
  font-size: 14px;
  border-bottom: 1px solid #f1f3f4;
}
td.label {
  color: #5f6368;
  width: 240px;
  font-weight: 500;
}
td.val {
  color: #202124;
  font-family: monospace;
}
.list-item {
  padding: 12px;
  border-bottom: 1px solid #f1f3f4;
}
.list-title {
  font-size: 15px;
  font-weight: 600;
  margin-bottom: 4px;
}
.list-link {
  color: #1a73e8;
  text-decoration: none;
}
.list-meta {
  font-size: 12px;
  color: #5f6368;
}
.empty-state {
  text-align: center;
  padding: 40px;
  color: #5f6368;
  font-size: 15px;
}
.btn-action {
  display: inline-block;
  background-color: #1a73e8;
  color: #ffffff;
  padding: 4px 10px;
  border-radius: 4px;
  text-decoration: none;
  font-size: 12px;
  font-weight: 500;
  margin-right: 6px;
}
.btn-action.secondary {
  background-color: #f1f3f4;
  color: #3c4043;
  border: 1px solid #dadce0;
}
.btn-action.danger {
  background-color: #fce8e6;
  color: #c5221f;
  border: 1px solid #fad2cf;
}
.badge {
  display: inline-block;
  padding: 2px 6px;
  border-radius: 4px;
  font-size: 11px;
  font-weight: 600;
  text-transform: uppercase;
}
.badge-active { background: #e8f0fe; color: #1a73e8; }
.badge-paused { background: #fef7e0; color: #b06000; }
.badge-completed { background: #e6f4ea; color: #137333; }
.badge-failed { background: #fce8e6; color: #c5221f; }
.badge-canceled { background: #f1f3f4; color: #5f6368; }
.progress-track {
  background-color: #e8eaed;
  height: 6px;
  border-radius: 3px;
  overflow: hidden;
  margin-top: 8px;
}
.progress-bar {
  background-color: #1a73e8;
  height: 100%%;
}
.progress-track.indeterminate .progress-bar {
  width: 35%%;
  animation: goosie-progress 1.2s linear infinite;
}
@keyframes goosie-progress {
  from { margin-left: -35%%; }
  to { margin-left: 100%%; }
}
@media (prefers-color-scheme: dark) {
  body { background-color: #121212; color: #e8eaed; }
  .header { background-color: #1e1e1e; border-bottom: 1px solid #333333; }
  .logo { color: #8ab4f8; }
  .nav-link { color: #9aa0a6; }
  .nav-link.active { color: #8ab4f8; border-bottom: 2px solid #8ab4f8; }
  .card { background-color: #1e1e1e; border: 1px solid #333333; }
  h1 { color: #e8eaed; }
  h2 { color: #bdc1c6; }
  td { border-bottom: 1px solid #2d2e30; }
  td.label { color: #9aa0a6; }
  td.val { color: #e8eaed; }
  .list-item { border-bottom: 1px solid #2d2e30; }
  .list-link { color: #8ab4f8; }
  .list-meta { color: #9aa0a6; }
  .empty-state { color: #9aa0a6; }
  .btn-action.secondary { background-color: #2d2e30; color: #e8eaed; border: 1px solid #3c4043; }
  .badge-paused { background: #3d2e00; color: #fdd663; }
  .badge-completed { background: #0d381e; color: #81c995; }
  .badge-failed { background: #441210; color: #f28b82; }
  .badge-canceled { background: #2d2e30; color: #9aa0a6; }
}
@media (prefers-contrast: more) {
  body { font-weight: 500; }
  .card { border: 2px solid #000000; }
}
</style>
</head>
<body>
%s
<div class="container">
%s
</div>
</body>
</html>`, html.EscapeString(title), nav, bodyHTML)
}
func NoticeHTML(kind, msg string) string {
	bg, border, fg := "#e6f4ea", "#34a853", "#137333"
	if kind == "err" {
		bg, border, fg = "#fce8e6", "#ea4335", "#c5221f"
	}
	return fmt.Sprintf(`<div role="status" style="background:%s;border:1px solid %s;color:%s;border-radius:6px;padding:10px 14px;margin-bottom:16px;font-size:13px;">%s</div>`,
		bg, border, fg, html.EscapeString(msg))
}

func SearchFormHTML(page, placeholder, query string) string {
	return fmt.Sprintf(`
      <form action="goosie://%s" method="GET" style="display:flex;gap:8px;margin-bottom:16px;max-width:480px;">
        <input type="text" name="q" value="%s" placeholder="%s" aria-label="%s" style="flex:1;padding:6px 10px;border:1px solid #dadce0;border-radius:4px;font-size:13px;">
        <button type="submit" class="btn-action" style="border:none;cursor:pointer;">Search</button>
      </form>`, page, html.EscapeString(query), placeholder, placeholder)
}

func isLinkableURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "file":
		return true
	}
	return false
}

func EntryTitleHTML(targetURL, title string) string {
	if isLinkableURL(targetURL) {
		return fmt.Sprintf(`<a class="list-link" href="%s">%s</a>`, html.EscapeString(targetURL), html.EscapeString(title))
	}
	return fmt.Sprintf(`<span>%s</span>`, html.EscapeString(title))
}
func FormatFileSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(bytes)/float64(div), "KMGTPE"[exp])
}
