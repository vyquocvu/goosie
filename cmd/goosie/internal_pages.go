package main

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/perms"
	"github.com/vyquocvu/goosie/internal/tabs"
)

func buildVersionPageHTML(f *framePath) (string, string) {
	tabCount := 0
	closedCount := 0
	if f.tabMgr != nil {
		tabCount = f.tabMgr.Count()
		closedCount = f.tabMgr.ClosedTabCount()
	}
	bmCount := 0
	if f.bookmarks != nil {
		bmCount = len(f.bookmarks.List())
	}
	histCount := 0
	if f.history != nil {
		histCount = len(f.history.Entries())
	}
	return browser.BuildVersionPageHTML(browser.VersionPageData{
		TabCount: tabCount, ClosedCount: closedCount, BookmarkCount: bmCount, HistoryCount: histCount,
		Theme: f.theme, DarkMode: f.isDarkMode(), HighContrast: f.isHighContrast(), MaxDocumentBytes: engine.MaxDocumentBytes,
	})
}

func buildBookmarksPageHTML(f *framePath, rawURL string) (string, string) {
	return browser.BuildBookmarksPageHTML(f.bookmarks, rawURL)
}

func buildHistoryPageHTML(f *framePath, rawURL string) (string, string) {
	return browser.BuildHistoryPageHTML(f.history, rawURL)
}

func buildDownloadsPageHTML(f *framePath, rawURL string) (string, string) {
	return browser.BuildDownloadsPageHTML(f.downloads, f.downloadDirectory(), rawURL)
}

func buildSettingsPageHTML(f *framePath, rawURL string) (title, htmlContent string) {
	return browser.BuildSettingsPageHTML(browser.SettingsPageDeps{
		Current:         browser.SettingsWithDefaults(f.currentPreferences(), f.downloadDirectory()),
		Private:         f.config.private,
		PreferencesFile: f.config.preferencesFile,
		SetPreferences:  f.setPreferences,
		Privacy: browser.PrivacyCardDeps{
			Private:          f.config.private,
			Client:           f.client,
			CookieFile:       f.config.cookieFile,
			ClearProfileData: f.clearProfileData,
		},
	}, rawURL)
}

func (f *framePath) buildInternalPageHTML(rawURL string) (title, htmlContent string) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "Error", browser.PageTemplate("", "Error", `<div class="card"><h1>Invalid URL</h1><p>Malformed goosie:// URL.</p></div>`)
	}

	host := strings.ToLower(u.Host)
	path := strings.Trim(strings.ToLower(u.Path), "/")
	page := host
	if page == "" {
		page = path
	}

	switch page {
	case "blank":
		return "", `<!DOCTYPE html><html><head><meta charset="utf-8"><title></title></head><body></body></html>`
	case "version", "about":
		return buildVersionPageHTML(f)
	case "bookmarks":
		return buildBookmarksPageHTML(f, rawURL)
	case "history":
		return buildHistoryPageHTML(f, rawURL)
	case "downloads":
		return buildDownloadsPageHTML(f, rawURL)
	case "inspect", "devtools":
		return buildInspectPageHTML(f, rawURL)
	case "reader":
		return buildReaderPageHTML(f, rawURL)
	case "restore":
		return buildRestorePageHTML(f, rawURL)
	case "extensions", "userscripts":
		return buildExtensionsPageHTML(f, rawURL)
	case "flags":
		return buildFlagsPageHTML(f, rawURL)
	case "settings":
		return buildSettingsPageHTML(f, rawURL)
	case "unresponsive":
		return buildUnresponsivePageHTML(rawURL)
	default:
		body := `<div class="card">
      <h1>Goosie Internal Pages</h1>
      <p style="color: #5f6368;">Available system and management pages:</p>
      <ul style="line-height: 2; font-size: 15px;">
        <li><a class="list-link" href="goosie://version">goosie://version</a> &mdash; About and engine diagnostics</li>
        <li><a class="list-link" href="goosie://bookmarks">goosie://bookmarks</a> &mdash; Manage saved bookmarks</li>
        <li><a class="list-link" href="goosie://history">goosie://history</a> &mdash; Browsing history</li>
        <li><a class="list-link" href="goosie://downloads">goosie://downloads</a> &mdash; Downloaded files</li>
        <li><a class="list-link" href="goosie://inspect">goosie://inspect</a> &mdash; Web Inspector &amp; DOM/CSS Tree Explorer (Cmd+Option+I)</li>
        <li><a class="list-link" href="goosie://extensions">goosie://extensions</a> &mdash; Extensions &amp; User Scripts Manager</li>
        <li><a class="list-link" href="goosie://flags">goosie://flags</a> &mdash; Experiments &amp; Feature Flags</li>
        <li><a class="list-link" href="goosie://settings">goosie://settings</a> &mdash; Browser preferences</li>
        <li><a class="list-link" href="goosie://reader">goosie://reader</a> &mdash; Distraction-Free Reader Mode (Cmd+Shift+R)</li>
        <li><a class="list-link" href="goosie://restore">goosie://restore</a> &mdash; Session Crash Recovery &amp; Restore Prompt</li>
      </ul>
    </div>`
		return "Goosie Pages", browser.PageTemplate("", "Goosie Pages", body)
	}
}

func buildInspectPageHTML(f *framePath, rawURL string) (title, htmlContent string) {
	u, _ := url.Parse(rawURL)
	targetIDStr := ""
	evalExpr := ""
	action := ""
	device := ""
	sel := ""
	if u != nil {
		targetIDStr = u.Query().Get("tab")
		evalExpr = u.Query().Get("eval")
		action = u.Query().Get("action")
		device = u.Query().Get("device")
		sel = u.Query().Get("select")
	}

	if action == "emulate" {
		if device == "reset" || device == "" {
			f.SetDeviceEmulation(nil)
		} else if preset := DevicePresetByID(device); preset != nil {
			f.SetDeviceEmulation(preset)
		}
	}

	var targetTab *tabs.Tab
	var allTabs []*tabs.Tab
	if f.tabMgr != nil {
		allTabs = f.tabMgr.Tabs()
	}

	if targetIDStr != "" && f.tabMgr != nil {
		if id, err := strconv.ParseUint(targetIDStr, 10, 64); err == nil {
			targetTab = f.tabMgr.TabByID(id)
		}
	}
	if targetTab == nil && f.tabMgr != nil {
		active := f.tabMgr.Active()
		if active != nil && !strings.HasPrefix(strings.ToLower(active.URL()), "goosie://inspect") {
			targetTab = active
		} else {
			for _, t := range allTabs {
				if !strings.HasPrefix(strings.ToLower(t.URL()), "goosie://") {
					targetTab = t
					break
				}
			}
		}
	}

	if targetTab != nil {
		switch action {
		case "toggle_shields":
			targetTab.SetShieldsEnabled(!targetTab.ShieldsEnabled())
		case "storage_del":
			key := u.Query().Get("key")
			origin := js.OriginOf(targetTab.URL())
			if f.storage != nil && key != "" {
				f.storage.RemoveLocalStorageItem(origin, key)
			}
		case "storage_clear":
			origin := js.OriginOf(targetTab.URL())
			if f.storage != nil {
				f.storage.ClearLocalStorage(origin)
			}
		case "cookies_clear":
			if f.client != nil && f.client.Jar() != nil {
				f.client.Jar().Clear()
			}
		case "set_theme":
			t := u.Query().Get("theme")
			if t != "" {
				f.setTheme(t)
			}
		case "toggle_standalone":
			targetTab.SetStandaloneApp(!targetTab.IsStandaloneApp())
			if cw, ok := f.window.(*chromeWindow); ok {
				cw.notifyContentResize()
			}
		case "perm_set":
			p := perms.Permission(u.Query().Get("perm"))
			st := perms.PermissionState(u.Query().Get("state"))
			orig := u.Query().Get("origin")
			if orig == "" {
				orig = perms.NormalizeOrigin(targetTab.URL())
			}
			if f.perms != nil && p != "" && st != "" {
				f.perms.Set(orig, p, st)
				_ = f.perms.Save()
			}
		case "console_clear":
			if targetTab != nil && targetTab.Session() != nil {
				targetTab.Session().ClearConsoleLogs()
			}
		}
	}

	if targetTab == nil || targetTab.Session() == nil {
		return browser.BuildInspectPageHTML(browser.InspectPageDeps{})
	}

	sess := targetTab.Session()
	nodeCount, maxDepth := sess.DOMStats()

	var selectedID dom.NodeID
	if sess.Doc != nil {
		switch {
		case sel == "clear":
			sess.ClearInspectHighlight()
			f.scheduleInspectRepaint(targetTab)
		case sel != "":
			if id, err := strconv.ParseUint(sel, 10, 32); err == nil {
				selectedID = dom.NodeID(id)
				var found *dom.Node
				sess.Doc.Node.Walk(func(n *dom.Node) bool {
					if n.ID == selectedID {
						found = n
						return false
					}
					return true
				})
				if found != nil {
					sess.SetInspectHighlight(found)
					f.scheduleInspectRepaint(targetTab)
				}
			}
		}
	}

	deps := browser.InspectPageDeps{
		HasSession:      true,
		Doc:             sess.Doc,
		TabID:           targetTab.ID(),
		TabTitle:        targetTab.Title(),
		TabURL:          targetTab.URL(),
		SelectedID:      selectedID,
		NodeCount:       nodeCount,
		MaxDepth:        maxDepth,
		Client:          f.client,
		Storage:         f.storage,
		Perms:           f.perms,
		Theme:           f.theme,
		EmulationPreset: f.emulationPreset,
		Presets:         DevicePresets,
		ShieldsEnabled:  targetTab.ShieldsEnabled(),
		BlockedTrackers: targetTab.BlockedTrackers(),
		StandaloneApp:   targetTab.IsStandaloneApp(),
		ConsoleLogs:     sess.ConsoleLogs(),
		EvalExpr:        evalExpr,
		EvaluateJS:      sess.EvaluateJS,
	}
	for _, t := range allTabs {
		deps.Tabs = append(deps.Tabs, browser.InspectTabRef{ID: t.ID(), Title: t.Title(), URL: t.URL()})
	}
	for _, sh := range sess.Stylesheets() {
		deps.StylesheetRuleCounts = append(deps.StylesheetRuleCounts, len(sh.Rules))
	}
	if m := targetTab.Manifest(); m != nil {
		deps.Manifest = browser.InspectManifestInfo{
			Present: true, Name: m.EffectiveName(), ShortName: m.ShortName, Description: m.Description,
			StartURL: m.ResolveStartURL(targetTab.URL()), Display: string(m.Display),
			ThemeColor: m.ThemeColor, BackgroundColor: m.BackgroundColor, IconCount: len(m.Icons),
		}
	}
	return browser.BuildInspectPageHTML(deps)
}

func buildReaderPageHTML(f *framePath, rawURL string) (title, htmlContent string) {
	u, _ := url.Parse(rawURL)
	targetURL := ""
	if u != nil {
		targetURL = u.Query().Get("url")
	}
	var doc *dom.Document
	if f.tabMgr != nil {
		var targetTab *tabs.Tab
		if targetURL != "" {
			for _, t := range f.tabMgr.Tabs() {
				if t.URL() == targetURL {
					targetTab = t
					break
				}
			}
		}
		if targetTab == nil {
			active := f.tabMgr.Active()
			if active != nil && !strings.HasPrefix(strings.ToLower(active.URL()), "goosie://reader") {
				targetTab = active
				if targetURL == "" {
					targetURL = active.URL()
				}
			}
		}
		if targetTab != nil && targetTab.Session() != nil {
			doc = targetTab.Session().Doc
		}
	}
	return browser.BuildReaderPageHTML(doc, rawURL, targetURL)
}

func buildRestorePageHTML(f *framePath, rawURL string) (title, htmlContent string) {
	return browser.BuildRestorePageHTML(browser.RestorePageDeps{
		Crashed:           f.crashedSessionState(),
		SessionActiveFile: f.config.sessionActiveFile,
		ClearCrashed:      func() { f.setCrashedSession(nil) },
		RestoreCrashed:    f.restoreCrashedSession,
	}, rawURL)
}

func buildExtensionsPageHTML(f *framePath, rawURL string) (title, htmlContent string) {
	return browser.BuildExtensionsPageHTML(f.userscripts, rawURL)
}

func buildFlagsPageHTML(f *framePath, rawURL string) (title, htmlContent string) {
	return browser.BuildFlagsPageHTML(f.flags, rawURL)
}

func (f *framePath) renderInternalPage(ctx context.Context, rawURL string, viewportW, viewportH int, scale float32) (*frame.Layer, paint.SceneSpec, frame.Color, *engine.Session, string, error) {
	if err := engine.ValidateViewport(viewportW, viewportH, float64(scale)); err != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", fmt.Errorf("goosie: viewport: %w", err)
	}
	if ctx.Err() != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", ctx.Err()
	}

	title, htmlStr := f.buildInternalPageHTML(rawURL)

	var opts []engine.Option
	if f.fonts != nil {
		opts = append(opts, engine.WithMetrics(f.fonts))
	}
	opts = append(opts,
		engine.WithViewportH(float32(viewportH)),
		engine.WithDarkMode(f.isDarkMode()),
		engine.WithHighContrast(f.isHighContrast()),
	)

	sess, err := engine.NewSession(htmlStr, nil, float32(viewportW), opts...)
	if err != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", fmt.Errorf("goosie: build internal session: %w", err)
	}

	list, err := sess.PaintChecked(scale)
	if err != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", fmt.Errorf("goosie: paint internal page: %w", err)
	}

	dl := list.Build(1)
	extent, err := sess.DocumentLayerBounds(dl.Extent(), scale, documentDeviceViewport(viewportW, viewportH, scale))
	if err != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", fmt.Errorf("goosie: size internal document bounds: %w", err)
	}
	budgetTiles, budgetBytes, err := engine.TileCacheBudget(extent)
	if err != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", fmt.Errorf("goosie: size internal cache: %w", err)
	}

	pool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, budgetTiles)
	layer := frame.NewLayer(1, extent, budgetBytes, pool)
	layer.SetContent(dl)

	_ = title
	return layer, paint.SceneSpec{DocHeight: extent.H()}, sess.BackgroundColor(), sess, rawURL, nil
}
