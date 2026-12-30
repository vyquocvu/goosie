package browser

import (
	"fmt"
	"html"
	"net/url"
	"runtime"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/perms"
)

type InspectTabRef struct {
	ID    uint64
	Title string
	URL   string
}

type InspectManifestInfo struct {
	Present         bool
	Name            string
	ShortName       string
	Description     string
	StartURL        string
	Display         string
	ThemeColor      string
	BackgroundColor string
	IconCount       int
}

type InspectPageDeps struct {
	HasSession           bool
	Doc                  *dom.Document
	TabID                uint64
	TabTitle             string
	TabURL               string
	Tabs                 []InspectTabRef
	SelectedID           dom.NodeID
	NodeCount            int
	MaxDepth             int
	StylesheetRuleCounts []int
	Client               net.HTTP
	Storage              *js.OriginStorageRegistry
	Perms                *perms.Manager
	Theme                string
	EmulationPreset      *DevicePreset
	Presets              []DevicePreset
	ShieldsEnabled       bool
	BlockedTrackers      int
	StandaloneApp        bool
	Manifest             InspectManifestInfo
	ConsoleLogs          []js.ConsoleEntry
	EvalExpr             string
	EvaluateJS           func(expr string) (string, error)
}

func BuildInspectPageHTML(deps InspectPageDeps) (title, htmlContent string) {
	if !deps.HasSession {
		body := `<div class="card">
      <h1>Web Inspector</h1>
      <p style="color: #5f6368;">No active web document found to inspect.</p>
      <p>Navigate to any webpage (e.g. <code>https://news.ycombinator.com</code>) in a browser tab, then press <code>Cmd+Option+I</code> to inspect its live DOM tree, computed CSS box model, and JavaScript runtime.</p>
    </div>`
		return "Web Inspector", PageTemplate("inspect", "Web Inspector", body)
	}

	var b strings.Builder

	b.WriteString(`<div class="card">`)
	b.WriteString(fmt.Sprintf(`<h1>Web Inspector &mdash; %s</h1>`, html.EscapeString(deps.TabTitle)))
	b.WriteString(fmt.Sprintf(`<p style="color: #5f6368; word-break: break-all;">Inspecting: <a href="%s" style="color: #1a73e8;">%s</a></p>`, html.EscapeString(deps.TabURL), html.EscapeString(deps.TabURL)))

	if len(deps.Tabs) > 0 {
		b.WriteString(`<div style="margin-top: 12px; margin-bottom: 8px;"><b style="font-size: 13px;">Open Tabs:</b> `)
		for _, t := range deps.Tabs {
			if strings.HasPrefix(strings.ToLower(t.URL), "goosie://inspect") {
				continue
			}
			activeStyle := "background-color: #e8f0fe; color: #1a73e8; border: 1px solid #1a73e8; font-weight: bold;"
			if t.ID != deps.TabID {
				activeStyle = "background-color: #f1f3f4; color: #3c4043; border: 1px solid #dadce0;"
			}
			b.WriteString(fmt.Sprintf(`<a href="goosie://inspect?tab=%d" style="display: inline-block; padding: 4px 10px; margin-right: 6px; margin-bottom: 4px; border-radius: 12px; text-decoration: none; font-size: 12px; %s">%s</a> `, t.ID, activeStyle, html.EscapeString(t.Title)))
		}
		b.WriteString(`</div>`)
	}

	b.WriteString(`<div style="display: flex; gap: 16px; margin-top: 16px;">`)
	b.WriteString(fmt.Sprintf(`<div style="flex: 1; background: #f8f9fa; border: 1px solid #e8eaed; border-radius: 6px; padding: 12px; text-align: center;"><div style="font-size: 20px; font-weight: 700; color: #1a73e8;">%d</div><div style="font-size: 12px; color: #5f6368;">DOM Nodes</div></div>`, deps.NodeCount))
	b.WriteString(fmt.Sprintf(`<div style="flex: 1; background: #f8f9fa; border: 1px solid #e8eaed; border-radius: 6px; padding: 12px; text-align: center;"><div style="font-size: 20px; font-weight: 700; color: #188038;">%d</div><div style="font-size: 12px; color: #5f6368;">Tree Depth</div></div>`, deps.MaxDepth))
	b.WriteString(fmt.Sprintf(`<div style="flex: 1; background: #f8f9fa; border: 1px solid #e8eaed; border-radius: 6px; padding: 12px; text-align: center;"><div style="font-size: 20px; font-weight: 700; color: #e37400;">%d</div><div style="font-size: 12px; color: #5f6368;">Stylesheets</div></div>`, len(deps.StylesheetRuleCounts)))
	b.WriteString(`</div></div>`)

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	allocMB := float64(mem.Alloc) / (1024 * 1024)
	sysMB := float64(mem.Sys) / (1024 * 1024)
	gcPauseUS := float64(0)
	if mem.NumGC > 0 {
		gcPauseUS = float64(mem.PauseNs[(mem.NumGC+255)%256]) / 1000.0
	}
	numGoroutines := runtime.NumGoroutine()
	numCPU := runtime.NumCPU()

	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Performance &amp; Memory Meter</h2>`)
	b.WriteString(`<div style="display: flex; gap: 12px; margin-bottom: 12px;">`)
	b.WriteString(fmt.Sprintf(`<div style="flex: 1; background: #e8f0fe; border-radius: 6px; padding: 12px; text-align: center;"><div style="font-size: 18px; font-weight: 700; color: #1a73e8;">%.2f MB</div><div style="font-size: 11px; color: #5f6368;">Heap In-Use</div></div>`, allocMB))
	b.WriteString(fmt.Sprintf(`<div style="flex: 1; background: #e6f4ea; border-radius: 6px; padding: 12px; text-align: center;"><div style="font-size: 18px; font-weight: 700; color: #188038;">%.2f MB</div><div style="font-size: 11px; color: #5f6368;">OS Reserved</div></div>`, sysMB))
	b.WriteString(fmt.Sprintf(`<div style="flex: 1; background: #fef7e0; border-radius: 6px; padding: 12px; text-align: center;"><div style="font-size: 18px; font-weight: 700; color: #b06000;">%.1f &mu;s</div><div style="font-size: 11px; color: #5f6368;">Last GC Pause</div></div>`, gcPauseUS))
	b.WriteString(fmt.Sprintf(`<div style="flex: 1; background: #f1f3f4; border-radius: 6px; padding: 12px; text-align: center;"><div style="font-size: 18px; font-weight: 700; color: #3c4043;">%d / %d</div><div style="font-size: 11px; color: #5f6368;">Goroutines / CPUs</div></div>`, numGoroutines, numCPU))
	b.WriteString(`</div>`)
	b.WriteString(fmt.Sprintf(`<div style="font-size: 12px; color: #5f6368;">Total GC Cycles: <b>%d</b> &bull; Cumulative Allocated: <b>%.2f MB</b></div>`, mem.NumGC, float64(mem.TotalAlloc)/(1024*1024)))
	b.WriteString(`</div>`)

	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Elements (DOM Tree)</h2>`)
	b.WriteString(fmt.Sprintf(`<p style="font-size: 12px; color: #5f6368;">Click a tag name to highlight that node in the inspected tab. <a href="goosie://inspect?tab=%d&amp;select=clear" style="color: #1a73e8;">Clear highlight</a></p>`, deps.TabID))
	b.WriteString(`<div style="background-color: #282c34; color: #abb2bf; font-family: monospace; font-size: 13px; padding: 16px; border-radius: 6px; overflow-x: auto; line-height: 1.6;">`)
	if deps.Doc != nil {
		renderDOMTreeHTML(&b, &deps.Doc.Node, 0, 150, deps.SelectedID, deps.TabID)
	} else {
		b.WriteString(`<em>Empty Document</em>`)
	}
	b.WriteString(`</div></div>`)

	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Computed CSS Box Model</h2>`)
	b.WriteString(`<div style="margin: 16px auto; max-width: 480px; background-color: #fce8b2; border: 1px dashed #f29900; border-radius: 6px; padding: 14px; text-align: center; font-family: monospace; font-size: 12px;">
      <div style="color: #b06000; font-weight: bold; margin-bottom: 6px;">margin (auto)</div>
      <div style="background-color: #fef7e0; border: 1px solid #f9ab00; border-radius: 4px; padding: 12px;">
        <div style="color: #b06000; font-weight: bold; margin-bottom: 6px;">border (1px)</div>
        <div style="background-color: #e6f4ea; border: 1px solid #34a853; border-radius: 4px; padding: 12px;">
          <div style="color: #137333; font-weight: bold; margin-bottom: 6px;">padding (16px)</div>
          <div style="background-color: #c2e7ff; border: 1px solid #1a73e8; border-radius: 4px; padding: 14px; color: #0b57d0; font-weight: bold;">
            content (viewport)
          </div>
        </div>
      </div>
    </div></div>`)

	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Active Stylesheets</h2>`)
	if len(deps.StylesheetRuleCounts) == 0 {
		b.WriteString(`<p style="color: #5f6368;">No external or inline stylesheets found (Default User-Agent styling applies).</p>`)
	} else {
		b.WriteString(`<table><thead><tr><th>#</th><th>Origin</th><th>Rules</th></tr></thead><tbody>`)
		for i, ruleCount := range deps.StylesheetRuleCounts {
			b.WriteString(fmt.Sprintf(`<tr><td>%d</td><td>%s</td><td>%d rules</td></tr>`, i+1, "Author Stylesheet", ruleCount))
		}
		b.WriteString(`</tbody></table>`)
	}
	b.WriteString(`</div>`)

	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Device Emulation (Cmd+Shift+M)</h2>`)
	b.WriteString(`<p style="color: #5f6368;">Test responsive layouts across mobile and tablet viewports.</p>`)
	b.WriteString(`<div style="display: flex; gap: 10px; margin-top: 12px; flex-wrap: wrap;">`)
	activeDevID := ""
	if deps.EmulationPreset != nil {
		activeDevID = deps.EmulationPreset.ID
	}
	resetClass := "btn-action secondary"
	if activeDevID == "" {
		resetClass = "btn-action"
	}
	b.WriteString(fmt.Sprintf(`<a class="%s" href="goosie://inspect?action=emulate&device=reset">Desktop (Responsive)</a>`, resetClass))
	for _, p := range deps.Presets {
		btnClass := "btn-action secondary"
		if activeDevID == p.ID {
			btnClass = "btn-action"
		}
		b.WriteString(fmt.Sprintf(`<a class="%s" href="goosie://inspect?action=emulate&device=%s">%s (%d &times; %d @ %.1fx)</a>`,
			btnClass, url.QueryEscape(p.ID), html.EscapeString(p.Name), p.Width, p.Height, p.DPR))
	}
	b.WriteString(`</div>`)
	if deps.EmulationPreset != nil {
		b.WriteString(fmt.Sprintf(`<p style="margin-top: 10px; font-size: 13px; color: #1a73e8;"><b>Active Emulation:</b> %s (%d &times; %d px, DPR %.2f)</p>`,
			html.EscapeString(deps.EmulationPreset.Name), deps.EmulationPreset.Width, deps.EmulationPreset.Height, deps.EmulationPreset.DPR))
	} else {
		b.WriteString(`<p style="margin-top: 10px; font-size: 13px; color: #5f6368;"><b>Active Emulation:</b> Desktop (Window Native)</p>`)
	}
	b.WriteString(`</div>`)

	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Shields &amp; Privacy</h2>`)
	shieldsBadge := `<span class="badge badge-completed">Protection Active</span>`
	toggleActionText := "Disable for this tab"
	toggleBtnClass := "btn-action secondary"
	if !deps.ShieldsEnabled {
		shieldsBadge = `<span class="badge badge-failed">Protection Disabled</span>`
		toggleActionText = "Enable Protection"
		toggleBtnClass = "btn-action"
	}
	b.WriteString(fmt.Sprintf(`
      <div style="display: flex; justify-content: space-between; align-items: center;">
        <div>
          %s
          <span style="margin-left: 10px; font-size: 14px; color: #5f6368;">Blocked Trackers / Ads: <b>%d</b></span>
        </div>
        <a class="%s" href="goosie://inspect?action=toggle_shields&tab=%d">%s</a>
      </div>`, shieldsBadge, deps.BlockedTrackers, toggleBtnClass, deps.TabID, toggleActionText))
	b.WriteString(`</div>`)

	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Appearance &amp; Theme Mode</h2>`)
	b.WriteString(`<p style="color: #5f6368; font-size: 13px;">Toggle browser theme and CSS <code>prefers-color-scheme</code> / <code>prefers-contrast</code> media query resolution.</p>`)
	activeTheme := deps.Theme
	if activeTheme == "" {
		activeTheme = "system"
	}
	pillStyle := func(thm string) string {
		if strings.EqualFold(activeTheme, thm) {
			return "background-color: #1a73e8; color: #ffffff; font-weight: bold; padding: 6px 14px; border-radius: 4px; text-decoration: none; font-size: 13px; display: inline-block;"
		}
		return "background-color: #f1f3f4; color: #3c4043; border: 1px solid #dadce0; padding: 6px 14px; border-radius: 4px; text-decoration: none; font-size: 13px; display: inline-block;"
	}
	b.WriteString(`<div style="display: flex; gap: 10px; margin-top: 12px;">`)
	b.WriteString(fmt.Sprintf(`<a style="%s" href="goosie://inspect?action=set_theme&theme=system&tab=%d">System Default</a> `, pillStyle("system"), deps.TabID))
	b.WriteString(fmt.Sprintf(`<a style="%s" href="goosie://inspect?action=set_theme&theme=light&tab=%d">Light Mode</a> `, pillStyle("light"), deps.TabID))
	b.WriteString(fmt.Sprintf(`<a style="%s" href="goosie://inspect?action=set_theme&theme=dark&tab=%d">Dark Mode</a> `, pillStyle("dark"), deps.TabID))
	b.WriteString(fmt.Sprintf(`<a style="%s" href="goosie://inspect?action=set_theme&theme=high-contrast&tab=%d">High Contrast</a> `, pillStyle("high-contrast"), deps.TabID))
	b.WriteString(`</div></div>`)

	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Web Storage (localStorage)</h2>`)
	origin := js.OriginOf(deps.TabURL)
	b.WriteString(fmt.Sprintf(`<p style="color: #5f6368; font-size: 13px;">Origin: <code>%s</code></p>`, html.EscapeString(origin)))
	var localEntries []js.StorageEntry
	if deps.Storage != nil {
		localEntries = deps.Storage.DumpLocalStorage(origin)
	}
	if len(localEntries) == 0 {
		b.WriteString(`<p style="color: #5f6368;">No localStorage keys stored for this origin.</p>`)
	} else {
		b.WriteString(`<table><thead><tr><th>Key</th><th>Value</th><th>Action</th></tr></thead><tbody>`)
		for _, e := range localEntries {
			delLink := fmt.Sprintf(`goosie://inspect?action=storage_del&key=%s&tab=%d`, url.QueryEscape(e.Key), deps.TabID)
			b.WriteString(fmt.Sprintf(`<tr><td style="font-family: monospace; font-weight: bold;">%s</td><td style="font-family: monospace; word-break: break-all;">%s</td><td><a class="btn-action danger" href="%s">Delete</a></td></tr>`,
				html.EscapeString(e.Key), html.EscapeString(e.Value), delLink))
		}
		b.WriteString(`</tbody></table>`)
		clearLink := fmt.Sprintf(`goosie://inspect?action=storage_clear&tab=%d`, deps.TabID)
		b.WriteString(fmt.Sprintf(`<div style="margin-top: 12px;"><a class="btn-action danger" href="%s">Clear All LocalStorage</a></div>`, clearLink))
	}
	b.WriteString(`</div>`)

	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Cookies (Active Jar)</h2>`)
	var docHost string
	if parsedU, err := url.Parse(deps.TabURL); err == nil {
		docHost = parsedU.Hostname()
	}
	var cookies []net.Cookie
	if deps.Client != nil && deps.Client.Jar() != nil {
		if docHost != "" {
			cookies = deps.Client.Jar().CookiesForHost(docHost)
		} else {
			cookies = deps.Client.Jar().AllCookies()
		}
	}
	if len(cookies) == 0 {
		b.WriteString(`<p style="color: #5f6368;">No active cookies found for this host.</p>`)
	} else {
		b.WriteString(`<table><thead><tr><th>Name</th><th>Value</th><th>Domain</th><th>Path</th><th>Expires</th><th>Flags</th></tr></thead><tbody>`)
		for _, c := range cookies {
			flags := ""
			if c.HttpOnly {
				flags += `<span class="badge" style="background:#e8f0fe; color:#1a73e8; margin-right:4px;">HttpOnly</span>`
			}
			if c.Secure {
				flags += `<span class="badge" style="background:#e6f4ea; color:#137333;">Secure</span>`
			}
			expStr := "Session"
			if !c.Expires.IsZero() {
				expStr = c.Expires.Format("Jan 02, 2006 15:04")
			}
			b.WriteString(fmt.Sprintf(`<tr><td style="font-family: monospace; font-weight: bold;">%s</td><td style="font-family: monospace; word-break: break-all;">%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
				html.EscapeString(c.Name), html.EscapeString(c.Value), html.EscapeString(c.Domain), html.EscapeString(c.Path), expStr, flags))
		}
		b.WriteString(`</tbody></table>`)
		clearCookiesLink := fmt.Sprintf(`goosie://inspect?action=cookies_clear&tab=%d`, deps.TabID)
		b.WriteString(fmt.Sprintf(`<div style="margin-top: 12px;"><a class="btn-action danger" href="%s">Clear All Cookies</a></div>`, clearCookiesLink))
	}
	b.WriteString(`</div>`)

	b.WriteString(`<div class="card">`)

	b.WriteString(`<h2>Network Activity</h2>`)
	var traces []net.RequestTrace
	if deps.Client != nil && deps.Client.NetworkLog() != nil {
		traces = deps.Client.NetworkLog().List()
	}
	if len(traces) == 0 {
		b.WriteString(`<p style="color: #5f6368;">No HTTP requests recorded in session yet.</p>`)
	} else {
		b.WriteString(`<table><thead><tr><th>Status</th><th>Method</th><th>URL</th><th>Type</th><th>Size</th><th>Time</th></tr></thead><tbody>`)
		for i := len(traces) - 1; i >= 0 && i >= len(traces)-50; i-- {
			tr := traces[i]
			statusBadge := fmt.Sprintf(`<span style="display: inline-block; padding: 2px 8px; border-radius: 4px; font-weight: bold; font-size: 11px; background-color: #e6f4ea; color: #137333;">%d</span>`, tr.StatusCode)
			if tr.Blocked {
				statusBadge = `<span style="display: inline-block; padding: 2px 8px; border-radius: 4px; font-weight: bold; font-size: 11px; background-color: #fce8e6; color: #c5221f;">BLOCKED</span>`
			} else if tr.StatusCode >= 400 {
				statusBadge = fmt.Sprintf(`<span style="display: inline-block; padding: 2px 8px; border-radius: 4px; font-weight: bold; font-size: 11px; background-color: #fce8e6; color: #c5221f;">%d</span>`, tr.StatusCode)
			} else if tr.StatusCode == 304 {
				statusBadge = `<span style="display: inline-block; padding: 2px 8px; border-radius: 4px; font-weight: bold; font-size: 11px; background-color: #e8f0fe; color: #1a73e8;">304</span>`
			}
			sizeStr := fmt.Sprintf("%.1f KB", float64(tr.Bytes)/1024.0)
			if tr.Bytes < 1024 {
				sizeStr = fmt.Sprintf("%d B", tr.Bytes)
			}
			timeStr := fmt.Sprintf("%.1f ms", float64(tr.Duration.Microseconds())/1000.0)
			shortURL := tr.URL
			if len(shortURL) > 50 {
				shortURL = shortURL[:47] + "..."
			}
			b.WriteString(fmt.Sprintf(`<tr><td>%s</td><td><b>%s</b></td><td title="%s" style="word-break: break-all; font-family: monospace; font-size: 12px;">%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
				statusBadge, html.EscapeString(tr.Method), html.EscapeString(tr.URL), html.EscapeString(shortURL), html.EscapeString(tr.ContentType), sizeStr, timeStr))
		}
		b.WriteString(`</tbody></table>`)
	}
	b.WriteString(`</div>`)

	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Console &amp; REPL</h2>`)
	logs := deps.ConsoleLogs
	if len(logs) == 0 {
		b.WriteString(`<p style="color: #5f6368; font-size: 13px;">No console messages recorded yet.</p>`)
	} else {
		b.WriteString(`<div style="background: #f8f9fa; border: 1px solid #e8eaed; border-radius: 6px; padding: 8px 12px; margin-bottom: 12px; max-height: 220px; overflow-y: auto; font-family: monospace; font-size: 12px;">`)
		for _, entry := range logs {
			badgeBg, badgeFg := "#e8eaed", "#3c4043"
			switch entry.Level {
			case "warn":
				badgeBg, badgeFg = "#fef7e0", "#b06000"
			case "error":
				badgeBg, badgeFg = "#fce8e6", "#c5221f"
			case "info":
				badgeBg, badgeFg = "#e8f0fe", "#1a73e8"
			}
			b.WriteString(fmt.Sprintf(`<div style="padding: 3px 0; border-bottom: 1px solid #f1f3f4;"><span style="display: inline-block; min-width: 44px; text-align: center; padding: 1px 5px; border-radius: 3px; font-weight: bold; font-size: 10px; background: %s; color: %s; margin-right: 8px;">%s</span><span style="color: #80868b; margin-right: 8px;">%s</span><span>%s</span></div>`,
				badgeBg, badgeFg, html.EscapeString(strings.ToUpper(entry.Level)), entry.Timestamp.Format("15:04:05"), html.EscapeString(entry.Message)))
		}
		b.WriteString(`</div>`)
		b.WriteString(fmt.Sprintf(`<div style="margin-bottom: 12px;"><a class="btn-action secondary" href="goosie://inspect?action=console_clear&tab=%d">Clear Console</a></div>`, deps.TabID))
	}
	if deps.EvalExpr != "" {
		res, err := deps.EvaluateJS(deps.EvalExpr)
		b.WriteString(fmt.Sprintf(`<div style="background: #f1f3f4; padding: 10px; border-radius: 4px; font-family: monospace; margin-bottom: 12px;"><b>&gt;</b> %s</div>`, html.EscapeString(deps.EvalExpr)))
		if err != nil {
			b.WriteString(fmt.Sprintf(`<div style="color: #d93025; font-family: monospace; margin-bottom: 12px;"><b>Error:</b> %s</div>`, html.EscapeString(err.Error())))
		} else {
			b.WriteString(fmt.Sprintf(`<div style="color: #188038; font-family: monospace; margin-bottom: 12px;"><b>&lt;</b> %s</div>`, html.EscapeString(res)))
		}
	}
	b.WriteString(fmt.Sprintf(`
      <form action="goosie://inspect" method="GET">
        <input type="hidden" name="tab" value="%d">
        <div style="display: flex; gap: 8px;">
          <input type="text" name="eval" placeholder="document.title, location.href, 2 + 2..." style="flex: 1; padding: 8px 12px; border: 1px solid #dadce0; border-radius: 4px; font-family: monospace;" value="%s">
          <button type="submit" class="btn-action" style="border: none; cursor: pointer;">Execute</button>
        </div>
      </form>
    </div>`, deps.TabID, html.EscapeString(deps.EvalExpr)))

	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Progressive Web App (PWA) &amp; Manifest</h2>`)
	if !deps.Manifest.Present {
		b.WriteString(`<p style="color: #5f6368;">No W3C Web App Manifest detected for this page (no <code>&lt;link rel="manifest"&gt;</code>).</p>`)
		isStandalone := deps.StandaloneApp
		statusText := "Browser Mode"
		actionBtnText := "Switch to Standalone Mode"
		if isStandalone {
			statusText = "Standalone App Mode (Chromeless)"
			actionBtnText = "Switch to Browser Mode"
		}
		b.WriteString(fmt.Sprintf(`<p style="font-size: 13px; color: #3c4043; margin-top: 8px;">Current Presentation: <b>%s</b></p>`, statusText))
		toggleLink := fmt.Sprintf(`goosie://inspect?action=toggle_standalone&tab=%d`, deps.TabID)
		b.WriteString(fmt.Sprintf(`<div style="margin-top: 10px;"><a class="btn-action secondary" href="%s">%s</a></div>`, toggleLink, actionBtnText))
	} else {
		b.WriteString(`<table><tbody>`)
		b.WriteString(fmt.Sprintf(`<tr><td style="width: 140px; font-weight: bold;">App Name</td><td>%s</td></tr>`, html.EscapeString(deps.Manifest.Name)))
		if deps.Manifest.ShortName != "" {
			b.WriteString(fmt.Sprintf(`<tr><td style="font-weight: bold;">Short Name</td><td>%s</td></tr>`, html.EscapeString(deps.Manifest.ShortName)))
		}
		if deps.Manifest.Description != "" {
			b.WriteString(fmt.Sprintf(`<tr><td style="font-weight: bold;">Description</td><td>%s</td></tr>`, html.EscapeString(deps.Manifest.Description)))
		}
		b.WriteString(fmt.Sprintf(`<tr><td style="font-weight: bold;">Start URL</td><td><code>%s</code></td></tr>`, html.EscapeString(deps.Manifest.StartURL)))
		b.WriteString(fmt.Sprintf(`<tr><td style="font-weight: bold;">Display Mode</td><td><code>%s</code></td></tr>`, html.EscapeString(deps.Manifest.Display)))
		if deps.Manifest.ThemeColor != "" {
			b.WriteString(fmt.Sprintf(`<tr><td style="font-weight: bold;">Theme Color</td><td><span style="display:inline-block;width:12px;height:12px;background:%s;border:1px solid #ccc;vertical-align:middle;margin-right:6px;"></span><code>%s</code></td></tr>`, html.EscapeString(deps.Manifest.ThemeColor), html.EscapeString(deps.Manifest.ThemeColor)))
		}
		if deps.Manifest.BackgroundColor != "" {
			b.WriteString(fmt.Sprintf(`<tr><td style="font-weight: bold;">Background Color</td><td><span style="display:inline-block;width:12px;height:12px;background:%s;border:1px solid #ccc;vertical-align:middle;margin-right:6px;"></span><code>%s</code></td></tr>`, html.EscapeString(deps.Manifest.BackgroundColor), html.EscapeString(deps.Manifest.BackgroundColor)))
		}
		if deps.Manifest.IconCount > 0 {
			b.WriteString(fmt.Sprintf(`<tr><td style="font-weight: bold;">Icons</td><td>%d icon(s) declared</td></tr>`, deps.Manifest.IconCount))
		}
		isStandalone := deps.StandaloneApp
		statusText := "Browser Mode"
		actionBtnText := "Switch to Standalone App Mode"
		if isStandalone {
			statusText = "Standalone App Mode (Chromeless)"
			actionBtnText = "Switch to Browser Tab Mode"
		}
		b.WriteString(fmt.Sprintf(`<tr><td style="font-weight: bold;">Current Presentation</td><td><b>%s</b></td></tr>`, statusText))
		b.WriteString(`</tbody></table>`)

		toggleLink := fmt.Sprintf(`goosie://inspect?action=toggle_standalone&tab=%d`, deps.TabID)
		b.WriteString(fmt.Sprintf(`<div style="margin-top: 12px;"><a class="btn-action" href="%s">%s</a></div>`, toggleLink, actionBtnText))
	}
	b.WriteString(`</div>`)

	origin = perms.NormalizeOrigin(deps.TabURL)
	b.WriteString(`<div class="card">`)
	b.WriteString(`<h2>Site Permissions &amp; Content Settings</h2>`)
	b.WriteString(fmt.Sprintf(`<p style="color: #5f6368; font-size: 13px;">Permissions for origin: <code>%s</code></p>`, html.EscapeString(origin)))
	b.WriteString(`<table><thead><tr><th style="text-align: left;">Capability</th><th style="text-align: left;">Status</th><th style="text-align: right;">Action</th></tr></thead><tbody>`)

	capabilities := []struct {
		perm perms.Permission
		name string
	}{
		{perms.PermissionJavaScript, "JavaScript Execution"},
		{perms.PermissionImages, "Image Loading"},
		{perms.PermissionCookies, "Cookie Storage"},
		{perms.PermissionClipboardRead, "Clipboard Read"},
		{perms.PermissionClipboardWrite, "Clipboard Write"},
	}

	for _, cap := range capabilities {
		currState := perms.StateDefault
		if deps.Perms != nil {
			currState = deps.Perms.State(origin, cap.perm)
		}
		var statusLabel string
		var nextState perms.PermissionState
		var btnLabel string
		btnClass := "btn-action danger"

		switch currState {
		case perms.StateBlock:
			statusLabel = `<span style="color:#c5221f; font-weight:bold;">Blocked</span>`
			nextState = perms.StateAllow
			btnLabel = "Allow"
			btnClass = "btn-action secondary"
		case perms.StateAllow:
			statusLabel = `<span style="color:#137333; font-weight:bold;">Allowed (Explicit)</span>`
			nextState = perms.StateBlock
			btnLabel = "Block"
			btnClass = "btn-action danger"
		default:
			if cap.perm == perms.PermissionClipboardRead || cap.perm == perms.PermissionClipboardWrite {
				statusLabel = `<span style="color:#8a5a00;">Prompt on user activation (Default)</span>`
			} else {
				statusLabel = `<span style="color:#137333;">Allowed (Default)</span>`
			}
			nextState = perms.StateBlock
			btnLabel = "Block"
			btnClass = "btn-action danger"
		}

		toggleURL := fmt.Sprintf(`goosie://inspect?action=perm_set&origin=%s&perm=%s&state=%s&tab=%d`,
			url.QueryEscape(origin), url.QueryEscape(string(cap.perm)), url.QueryEscape(string(nextState)), deps.TabID)
		resetURL := fmt.Sprintf(`goosie://inspect?action=perm_set&origin=%s&perm=%s&state=%s&tab=%d`,
			url.QueryEscape(origin), url.QueryEscape(string(cap.perm)), url.QueryEscape(string(perms.StateDefault)), deps.TabID)

		actionsHTML := fmt.Sprintf(`<a class="%s" style="padding:2px 8px;font-size:11px;" href="%s">%s</a>`, btnClass, toggleURL, btnLabel)
		if currState == perms.StateDefault && (cap.perm == perms.PermissionClipboardRead || cap.perm == perms.PermissionClipboardWrite) {
			allowURL := fmt.Sprintf(`goosie://inspect?action=perm_set&origin=%s&perm=%s&state=%s&tab=%d`,
				url.QueryEscape(origin), url.QueryEscape(string(cap.perm)), url.QueryEscape(string(perms.StateAllow)), deps.TabID)
			actionsHTML = fmt.Sprintf(`<a class="btn-action secondary" style="padding:2px 8px;font-size:11px;" href="%s">Allow</a> %s`, allowURL, actionsHTML)
		}
		if currState != perms.StateDefault {
			actionsHTML += fmt.Sprintf(` <a class="btn-action secondary" style="padding:2px 8px;font-size:11px;" href="%s">Reset</a>`, resetURL)
		}

		b.WriteString(fmt.Sprintf(`<tr><td><b>%s</b></td><td>%s</td><td style="text-align: right;">%s</td></tr>`, html.EscapeString(cap.name), statusLabel, actionsHTML))
	}
	b.WriteString(`</tbody></table></div>`)

	return "Web Inspector", PageTemplate("inspect", "Web Inspector", b.String())
}

func renderDOMTreeHTML(b *strings.Builder, n *dom.Node, depth, limit int, selected dom.NodeID, tabID uint64) int {
	if n == nil || limit <= 0 {
		return limit
	}
	indent := strings.Repeat("&nbsp;&nbsp;", depth)

	switch n.Type {
	case dom.NodeElement:
		b.WriteString(indent)
		href := fmt.Sprintf("goosie://inspect?tab=%d&select=%d", tabID, n.ID)
		style := "color: #e06c75; font-weight: bold;"
		if selected != 0 && n.ID == selected {
			style += " background-color: #1a73e8; color: #ffffff;"
		}
		b.WriteString(fmt.Sprintf(`&lt;<a href="%s" style="text-decoration:none;"><span style="%s">%s</span></a>`, href, style, html.EscapeString(n.Data)))
		if len(n.Attr) > 0 {
			for _, a := range n.Attr {
				b.WriteString(fmt.Sprintf(` <span style="color: #d19a66;">%s</span>=<span style="color: #98c379;">&quot;%s&quot;</span>`, html.EscapeString(a.Name), html.EscapeString(a.Value)))
			}
		}
		if n.FirstChild == nil {
			b.WriteString(` /&gt;<br>`)
			return limit - 1
		}
		b.WriteString(`&gt;<br>`)
		limit--
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if limit <= 0 {
				b.WriteString(indent + `&nbsp;&nbsp;<span style="color: #5c6370;">... (more child nodes truncated)</span><br>`)
				break
			}
			limit = renderDOMTreeHTML(b, child, depth+1, limit, selected, tabID)
		}
		b.WriteString(fmt.Sprintf(`%s&lt;/<span style="color: #e06c75; font-weight: bold;">%s</span>&gt;<br>`, indent, html.EscapeString(n.Data)))
	case dom.NodeText:
		text := strings.TrimSpace(n.Data)
		if text == "" {
			text = strings.TrimSpace(n.DataContent)
		}
		if text != "" {
			if len(text) > 80 {
				text = text[:80] + "..."
			}
			b.WriteString(fmt.Sprintf(`%s<span style="color: #5c6370;">&quot;%s&quot;</span><br>`, indent, html.EscapeString(text)))
			limit--
		}
	case dom.NodeDocument:
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			limit = renderDOMTreeHTML(b, child, depth, limit, selected, tabID)
		}
	}
	return limit
}
