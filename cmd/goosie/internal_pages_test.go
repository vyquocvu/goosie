package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/bookmarks"
	"github.com/vyquocvu/goosie/internal/download"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/history"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/preferences"
	"github.com/vyquocvu/goosie/internal/raster"
	"github.com/vyquocvu/goosie/internal/surface"
)

func TestNormalizeURLInternalPages(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"goosie://version", "goosie://version"},
		{"GOOSIE://VERSION", "goosie://version"},
		{"  goosie://bookmarks  ", "goosie://bookmarks"},
		{"goosie://history", "goosie://history"},
		{"goosie://downloads", "goosie://downloads"},
		{"about:version", "goosie://version"},
		{"ABOUT:HISTORY", "goosie://history"},
		{"about:", "goosie://version"},
		{"about:blank", "goosie://blank"},
		{"ABOUT:BLANK", "goosie://blank"},
		{"about:settings", "goosie://settings"},
		{"about:bookmarks", "goosie://bookmarks"},
		{"about:downloads", "goosie://downloads"},
	}

	for _, tt := range tests {
		got := normalizeURL(tt.input)
		if got != tt.expected {
			t.Errorf("normalizeURL(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

func TestAboutBlankIsAnEmptyDocument(t *testing.T) {
	f := newNavTestPath(t)
	title, htmlContent := f.buildInternalPageHTML("goosie://blank")
	if title != "" {
		t.Errorf("blank page title = %q, want empty", title)
	}
	lower := strings.ToLower(htmlContent)
	if strings.Contains(lower, "<h1") || strings.Contains(lower, "internal pages") {
		t.Errorf("blank page rendered content: %q", htmlContent)
	}
	if !strings.Contains(lower, "<body") {
		t.Errorf("blank page is not a document: %q", htmlContent)
	}
}

// qc:BR-138
func TestBuildInternalPageHTML(t *testing.T) {
	tmpDir := t.TempDir()
	bmStore := bookmarks.NewStore(filepath.Join(tmpDir, "bookmarks.json"))
	bmStore.Toggle("https://golang.org", "Go Language")

	histStore, err := history.Load(filepath.Join(tmpDir, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	histStore.Record("https://example.com", "Example Domain")

	f := newNavTestPath(t)
	f.bookmarks = bmStore
	f.history = histStore

	title, htmlContent := f.buildInternalPageHTML("goosie://version")
	if title != "About Goosie" {
		t.Errorf("version title = %q, want 'About Goosie'", title)
	}
	if !strings.Contains(htmlContent, "16 MiB") {
		t.Error("version page missing 16 MiB limit")
	}
	if !strings.Contains(htmlContent, "Go Version") {
		t.Error("version page missing Go Version label")
	}

	title, htmlContent = f.buildInternalPageHTML("goosie://bookmarks")
	if title != "Bookmarks" {
		t.Errorf("bookmarks title = %q, want 'Bookmarks'", title)
	}
	if !strings.Contains(htmlContent, "https://golang.org") {
		t.Error("bookmarks page missing saved bookmark link")
	}

	title, htmlContent = f.buildInternalPageHTML("goosie://history")
	if title != "Browsing History" {
		t.Errorf("history title = %q, want 'Browsing History'", title)
	}
	if !strings.Contains(htmlContent, "https://example.com") {
		t.Error("history page missing visited entry")
	}

	title, htmlContent = f.buildInternalPageHTML("goosie://downloads")
	if title != "Downloads" {
		t.Errorf("downloads title = %q, want 'Downloads'", title)
	}

	title, htmlContent = f.buildInternalPageHTML("goosie://nonexistent")
	if title != "Goosie Pages" {
		t.Errorf("index title = %q, want 'Goosie Pages'", title)
	}
	if !strings.Contains(htmlContent, "goosie://version") {
		t.Error("index page missing goosie://version link")
	}

	title, htmlContent = f.buildInternalPageHTML("goosie://settings")
	if title != "Settings" || !strings.Contains(htmlContent, "searchURLTemplate") {
		t.Fatalf("settings page title/content missing: %q", title)
	}
}

func TestSettingsPagePersistsSearchEngineAndProtectsPrivateProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	f := newNavTestPath(t)
	f.config.preferencesFile = path
	f.config.downloadDir = filepath.Join(t.TempDir(), "downloads")
	f.setPreferences(preferences.Defaults())

	_, body := f.buildInternalPageHTML("goosie://settings?save=1&searchURLTemplate=https%3A%2F%2Fsearch.example%2F%3Fq%3D%7Bquery%7D")
	if !strings.Contains(body, "Settings saved") {
		t.Fatalf("valid search engine was not saved: %s", body)
	}
	if got := f.currentPreferences().SearchURLTemplate; got != "https://search.example/?q={query}" {
		t.Fatalf("active search template = %q", got)
	}
	loaded, err := preferences.Load(path)
	if err != nil || loaded.SearchURLTemplate != f.currentPreferences().SearchURLTemplate {
		t.Fatalf("persisted preferences = %+v, %v", loaded, err)
	}
	if loaded.DownloadDir != f.config.downloadDir {
		t.Fatalf("saved download directory = %q, want %q", loaded.DownloadDir, f.config.downloadDir)
	}
	if loaded.StartupMode != preferences.StartupRestore {
		t.Fatalf("saved startup mode = %q, want %q", loaded.StartupMode, preferences.StartupRestore)
	}
	if loaded.AskDownloadLocation {
		t.Fatal("save dialog preference should default off")
	}
	if got := normalizeAddress("goosie browser", f.currentPreferences().SearchURLTemplate); got != "https://search.example/?q=goosie+browser" {
		t.Fatalf("configured search destination = %q", got)
	}

	_, body = f.buildInternalPageHTML("goosie://settings?save=1&searchURLTemplate=https%3A%2F%2Fsearch.example%2F%3Fq%3D%7Bquery%7D&startupMode=newtab&askDownloadLocation=1")
	if !strings.Contains(body, "Settings saved") {
		t.Fatalf("new-tab startup setting was not saved: %s", body)
	}
	loaded, err = preferences.Load(path)
	if err != nil || loaded.StartupMode != preferences.StartupNewTab || !loaded.AskDownloadLocation {
		t.Fatalf("startup setting = %+v, %v; want newtab", loaded, err)
	}
	if shouldRestoreSession(false, loaded.StartupMode) {
		t.Fatal("newtab startup preference still restores the saved session")
	}

	_, body = f.buildInternalPageHTML("goosie://settings?save=1&searchURLTemplate=javascript%3Aalert%281%29%3Fq%3D%7Bquery%7D")
	if !strings.Contains(body, "was not saved") {
		t.Fatalf("invalid scheme was not rejected: %s", body)
	}
	loaded, err = preferences.Load(path)
	if err != nil || loaded.SearchURLTemplate != "https://search.example/?q={query}" || loaded.StartupMode != preferences.StartupNewTab || !loaded.AskDownloadLocation {
		t.Fatalf("invalid update changed persisted settings: %+v, %v", loaded, err)
	}

	f.config.private = true
	_, body = f.buildInternalPageHTML("goosie://settings?save=1&searchURLTemplate=https%3A%2F%2Fevil.example%2F%3Fq%3D%7Bquery%7D")
	if !strings.Contains(body, "cannot change profile settings") {
		t.Fatalf("private session did not explain read-only settings: %s", body)
	}
	loaded, err = preferences.Load(path)
	if err != nil || loaded.SearchURLTemplate != "https://search.example/?q={query}" || loaded.StartupMode != preferences.StartupNewTab || !loaded.AskDownloadLocation {
		t.Fatalf("private update changed persistent settings: %+v, %v", loaded, err)
	}
}

func TestRenderInternalPage(t *testing.T) {
	fonts, err := raster.NewFonts()
	if err != nil {
		t.Skipf("fonts unavailable: %v", err)
	}

	f := newNavTestPath(t)
	f.fonts = fonts
	f.config = config{width: 800, height: 600, dpr: 1}

	layer, _, bg, sess, finalURL, err := f.renderInternalPage(context.Background(), "goosie://version", 800, 600, 1.0)
	if err != nil {
		t.Fatalf("renderInternalPage error: %v", err)
	}
	if layer == nil {
		t.Fatal("renderInternalPage returned nil layer")
	}
	if sess == nil {
		t.Fatal("renderInternalPage returned nil session")
	}
	if bg == 0 {
		t.Fatal("renderInternalPage returned 0 background color")
	}
	if finalURL != "goosie://version" {
		t.Errorf("finalURL = %q, want 'goosie://version'", finalURL)
	}
}

// qc:BR-138
func TestNavigateToInternalPage(t *testing.T) {
	f := newNavTestPath(t)
	f.config = config{width: 800, height: 600, dpr: 1}

	resCh := make(chan navResult, 1)
	f.navResults = resCh

	f.navigateTab("goosie://version")

	res := <-resCh
	if res.err != nil {
		t.Fatalf("navigation error: %v", res.err)
	}
	if res.layer == nil {
		t.Fatal("navigation produced nil layer")
	}

	f.applyNavResult(res)

	tab := f.tabMgr.Active()
	if tab.URL() != "goosie://version" {
		t.Errorf("tab.URL() = %q, want 'goosie://version'", tab.URL())
	}
	if tab.Title() != "About Goosie" {
		t.Errorf("tab.Title() = %q, want 'About Goosie'", tab.Title())
	}
	if tab.Error() != "" {
		t.Errorf("tab.Error() = %q, want empty", tab.Error())
	}
}

// qc:BR-138
func TestNavigateToManagementInternalPagesByURL(t *testing.T) {
	dir := t.TempDir()
	f := newNavTestPath(t)
	f.config = config{width: 800, height: 600, dpr: 1}
	f.bookmarks = bookmarks.NewStore(filepath.Join(dir, "bookmarks.json"))
	f.bookmarks.Toggle("https://golang.org", "Go Language")
	hist, err := history.Load(filepath.Join(dir, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	f.history = hist
	f.history.Record("https://example.com", "Example Domain")
	f.downloads = download.NewManager(filepath.Join(dir, "downloads"))

	for _, tc := range []struct{ url, title string }{
		{"goosie://downloads", "Downloads"},
		{"goosie://history", "Browsing History"},
		{"goosie://bookmarks", "Bookmarks"},
	} {
		f.navigateTab(tc.url)
		res := <-f.navResults
		if res.err != nil {
			t.Fatalf("%s navigation error: %v", tc.url, res.err)
		}
		if res.layer == nil || res.session == nil {
			t.Fatalf("%s produced no document or layer", tc.url)
		}
		f.applyNavResult(res)

		tab := f.tabMgr.Active()
		if tab == nil || tab.Session() == nil {
			t.Fatalf("%s left the active tab without a session", tc.url)
		}
		if got := tab.URL(); got != tc.url {
			t.Fatalf("tab.URL() = %q, want %q", got, tc.url)
		}
		if got := tab.Title(); got != tc.title {
			t.Fatalf("tab.Title() = %q, want %q", got, tc.title)
		}
		if tab.Layer() == nil {
			t.Fatalf("%s rendered no layer", tc.url)
		}
		if got := tab.Error(); got != "" {
			t.Fatalf("%s reported error %q", tc.url, got)
		}
	}
}

func TestInspectPageHTMLWithoutTabs(t *testing.T) {
	f := newNavTestPath(t)
	title, htmlContent := f.buildInternalPageHTML("goosie://inspect")
	if title != "Web Inspector" {
		t.Errorf("title = %q, want 'Web Inspector'", title)
	}
	if !strings.Contains(htmlContent, "Web Inspector") {
		t.Errorf("HTML should contain 'Web Inspector'")
	}
	if !strings.Contains(htmlContent, "No active web document found to inspect") {
		t.Errorf("HTML should indicate no active document")
	}
}

func TestInspectPageHTMLWithActiveTab(t *testing.T) {
	f := newNavTestPath(t)
	f.config = config{width: 800, height: 600, dpr: 1}

	sampleHTML := `<!DOCTYPE html><html><head><title>Test Subject</title><style>h1 { color: red; }</style></head><body><h1 id="headline" class="title">Hello World</h1><p class="desc">A sample paragraph.</p></body></html>`
	sess, err := engine.NewSession(sampleHTML, nil, 800)
	if err != nil {
		t.Fatalf("NewSession failed: %v", err)
	}

	tab := f.tabMgr.NewTab()
	tab.SetURL("https://example.com/test")
	tab.SetTitle("Test Subject")
	tab.SetSession(sess)
	f.tabMgr.SwitchTo(tab.ID())

	title, htmlContent := f.buildInternalPageHTML("goosie://inspect")
	if title != "Web Inspector" {
		t.Errorf("title = %q, want 'Web Inspector'", title)
	}
	if !strings.Contains(htmlContent, "Test Subject") {
		t.Errorf("HTML should show title 'Test Subject'")
	}
	if !strings.Contains(htmlContent, "https://example.com/test") {
		t.Errorf("HTML should show URL 'https://example.com/test'")
	}
	if !strings.Contains(htmlContent, "headline") || !strings.Contains(htmlContent, "title") {
		t.Errorf("HTML should show DOM node attributes 'headline' and 'title'")
	}
	if !strings.Contains(htmlContent, "Hello World") {
		t.Errorf("HTML should show text content 'Hello World'")
	}
	if !strings.Contains(htmlContent, "DOM Nodes") || !strings.Contains(htmlContent, "Tree Depth") {
		t.Errorf("HTML should show DOM metrics summary")
	}
	if !strings.Contains(htmlContent, "Computed CSS Box Model") {
		t.Errorf("HTML should contain box model visualizer")
	}
}

func TestInspectPageHTMLEval(t *testing.T) {
	f := newNavTestPath(t)
	f.config = config{width: 800, height: 600, dpr: 1}

	tab := f.tabMgr.NewTab()
	tab.SetURL("https://example.com/eval")
	tab.SetTitle("Eval Tab")

	rt, err := js.New(js.Options{URL: "https://example.com/eval"})
	if err != nil {
		t.Fatalf("js.New failed: %v", err)
	}
	defer rt.Close()

	sess, err := engine.NewSession("<html><body><h1>JS</h1></body></html>", nil, 800, engine.WithJS(rt))
	if err != nil {
		t.Fatalf("NewSession with JS failed: %v", err)
	}
	tab.SetSession(sess)
	f.tabMgr.SwitchTo(tab.ID())

	_, htmlContent := f.buildInternalPageHTML(fmt.Sprintf("goosie://inspect?tab=%d&eval=10+%%2B+20", tab.ID()))
	if !strings.Contains(htmlContent, "10 + 20") {
		t.Errorf("HTML should contain eval expression '10 + 20'")
	}
	if !strings.Contains(htmlContent, "30") {
		t.Errorf("HTML should contain evaluated result '30'")
	}
}

func TestInspectShortcut(t *testing.T) {
	inspectCalls := 0
	cw := &chromeWindow{
		onInspect: func() { inspectCalls++ },
	}

	handled := cw.handleTabShortcut('i', surface.ModCommand|surface.ModOption)
	if !handled || inspectCalls != 1 {
		t.Fatalf("Cmd+Option+I ('i'): handled=%v, inspectCalls=%d", handled, inspectCalls)
	}

	handled = cw.handleTabShortcut('I', surface.ModCommand|surface.ModOption)
	if !handled || inspectCalls != 2 {
		t.Fatalf("Cmd+Option+I ('I'): handled=%v, inspectCalls=%d", handled, inspectCalls)
	}

	handled = cw.handleTabShortcut('i', surface.ModCommand)
	if handled || inspectCalls != 2 {
		t.Fatalf("Plain Cmd+I should not trigger inspect: handled=%v, inspectCalls=%d", handled, inspectCalls)
	}
}

func TestPerformanceMemoryMeter(t *testing.T) {
	f := newNavTestPath(t)
	f.config = config{width: 800, height: 600, dpr: 1}

	tab := f.tabMgr.NewTab()
	tab.SetURL("https://example.com/meter")
	tab.SetTitle("Meter Tab")

	sess, err := engine.NewSession("<html><body><h1>Stats</h1></body></html>", nil, 800)
	if err != nil {
		t.Fatalf("NewSession failed: %v", err)
	}
	tab.SetSession(sess)
	f.tabMgr.SwitchTo(tab.ID())

	_, htmlContent := f.buildInternalPageHTML(fmt.Sprintf("goosie://inspect?tab=%d", tab.ID()))
	if !strings.Contains(htmlContent, "Performance &amp; Memory Meter") {
		t.Errorf("HTML should contain Performance & Memory Meter section")
	}
	if !strings.Contains(htmlContent, "Heap In-Use") {
		t.Errorf("HTML should contain Heap In-Use metric")
	}
	if !strings.Contains(htmlContent, "OS Reserved") {
		t.Errorf("HTML should contain OS Reserved metric")
	}
	if !strings.Contains(htmlContent, "Goroutines / CPUs") {
		t.Errorf("HTML should contain Goroutines / CPUs metric")
	}
}

func TestReaderInternalPage(t *testing.T) {
	f := newNavTestPath(t)
	f.config = config{width: 800, height: 600, dpr: 1}

	tab := f.tabMgr.NewTab()
	tab.SetURL("https://example.com/article")
	tab.SetTitle("Sample Article")

	articleHTML := `<html><head><title>Article Title</title></head><body>
		<article>
			<h1>Article Title</h1>
			<p>First paragraph of the substantive article text here.</p>
			<p>Second paragraph expanding on the topic with key details.</p>
		</article>
	</body></html>`
	sess, err := engine.NewSession(articleHTML, nil, 800)
	if err != nil {
		t.Fatalf("NewSession failed: %v", err)
	}
	tab.SetSession(sess)
	f.tabMgr.SwitchTo(tab.ID())

	title, htmlContent := f.buildInternalPageHTML("goosie://reader?url=https%3A%2F%2Fexample.com%2Farticle&theme=dark")
	if !strings.Contains(title, "Article Title") {
		t.Errorf("reader title %q should contain Article Title", title)
	}
	if !strings.Contains(htmlContent, "#1e1e24") {
		t.Errorf("dark theme reader page should contain dark background #1e1e24")
	}
	if !strings.Contains(htmlContent, "substantive article text") {
		t.Errorf("reader page should contain article text")
	}
	if !strings.Contains(htmlContent, "Back to original page") {
		t.Errorf("reader page should contain Back to original page")
	}
}

func TestShortcutsDuplicateAndReader(t *testing.T) {
	dupCalls := 0
	readerCalls := 0
	cw := &chromeWindow{
		onDuplicateTab: func() { dupCalls++ },
		onReaderMode:   func() { readerCalls++ },
	}

	handled := cw.handleTabShortcut('d', surface.ModCommand|surface.ModShift)
	if !handled || dupCalls != 1 {
		t.Fatalf("Cmd+Shift+D ('d'): handled=%v, dupCalls=%d", handled, dupCalls)
	}

	handled = cw.handleTabShortcut('D', surface.ModCommand|surface.ModShift)
	if !handled || dupCalls != 2 {
		t.Fatalf("Cmd+Shift+D ('D'): handled=%v, dupCalls=%d", handled, dupCalls)
	}

	handled = cw.handleTabShortcut('r', surface.ModCommand|surface.ModShift)
	if !handled || readerCalls != 1 {
		t.Fatalf("Cmd+Shift+R ('r'): handled=%v, readerCalls=%d", handled, readerCalls)
	}

	handled = cw.handleTabShortcut('R', surface.ModCommand|surface.ModShift)
	if !handled || readerCalls != 2 {
		t.Fatalf("Cmd+Shift+R ('R'): handled=%v, readerCalls=%d", handled, readerCalls)
	}
}

// qc:BR-046
func TestBookmarkShortcutInvokesBookmarkCommand(t *testing.T) {
	bookmarkCalls := 0
	dupCalls := 0
	cw := &chromeWindow{
		onBookmark:     func() { bookmarkCalls++ },
		onDuplicateTab: func() { dupCalls++ },
	}

	if handled := cw.handleTabShortcut('d', surface.ModCommand); !handled || bookmarkCalls != 1 {
		t.Fatalf("Cmd+D: handled=%v bookmarkCalls=%d, want true/1", handled, bookmarkCalls)
	}
	if handled := cw.handleTabShortcut('D', surface.ModCommand); !handled || bookmarkCalls != 2 {
		t.Fatalf("Cmd+D uppercase: handled=%v bookmarkCalls=%d, want true/2", handled, bookmarkCalls)
	}
	if handled := cw.handleTabShortcut('d', surface.ModCommand|surface.ModShift); !handled || dupCalls != 1 || bookmarkCalls != 2 {
		t.Fatalf("Cmd+Shift+D: handled=%v dup=%d bookmark=%d, want true/1/2", handled, dupCalls, bookmarkCalls)
	}
}

// qc:BR-046 BR-048
func TestToggleBookmarkPersistsActivePage(t *testing.T) {
	f := newNavTestPath(t)
	path := filepath.Join(t.TempDir(), "bookmarks.json")
	store, err := bookmarks.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f.bookmarks = store

	tab := f.tabMgr.Active()
	const url = "https://example.com/article"
	const title = "Example Article"
	tab.SetURL(url)
	tab.SetTitle(title)

	f.toggleBookmark()
	got := store.List()
	if len(got) != 1 || got[0].URL != url || got[0].Title != title {
		t.Fatalf("after Cmd+D List() = %+v, want one %q/%q", got, url, title)
	}

	reloaded, err := bookmarks.Load(path)
	if err != nil {
		t.Fatalf("reload after Cmd+D: %v", err)
	}
	got = reloaded.List()
	if len(got) != 1 || got[0].URL != url || got[0].Title != title {
		t.Fatalf("after restart List() = %+v, want the saved bookmark", got)
	}

	f.toggleBookmark()
	if got := store.List(); len(got) != 0 {
		t.Fatalf("second Cmd+D List() = %+v, want the bookmark removed, not duplicated", got)
	}
}

// qc:BR-037 BR-170
func TestApplyNavResultForClosedTabDoesNotResurrect(t *testing.T) {
	f := newNavTestPath(t)
	keep := f.tabMgr.Active()
	keepSess, err := engine.NewSession("<html><body>keep</body></html>", nil, 256)
	if err != nil {
		t.Fatal(err)
	}
	defer keepSess.Close()
	keep.SetSession(keepSess)
	keep.SetURL("https://keep.example/")

	doomed := f.tabMgr.NewTab()
	doomedID := doomed.ID()
	f.tabMgr.SwitchTo(doomedID)
	f.tabMgr.CloseTab(doomedID)

	late, err := engine.NewSession("<html><body>late</body></html>", nil, 256)
	if err != nil {
		t.Fatal(err)
	}
	f.applyNavResult(navResult{tabID: doomedID, serial: 1, session: late, url: "https://late.example/"})

	if got := f.tabMgr.Count(); got != 1 {
		t.Fatalf("count = %d after a late result for a closed tab, want 1", got)
	}
	if got := f.tabMgr.Active(); got != keep {
		t.Fatalf("active = %v after a late result for a closed tab, want the surviving tab", got)
	}
	if got := keep.URL(); got != "https://keep.example/" {
		t.Fatalf("surviving tab URL = %q, want unchanged", got)
	}
	if got := keep.Session(); got != keepSess {
		t.Fatal("surviving tab document was replaced by a late result")
	}

	stale, err := engine.NewSession("<html><body>stale</body></html>", nil, 256)
	if err != nil {
		t.Fatal(err)
	}
	f.applyNavResult(navResult{tabID: keep.ID(), serial: 99, session: stale, url: "https://stale.example/"})
	if got := keep.URL(); got != "https://keep.example/" {
		t.Fatalf("live tab URL = %q after a superseded result, want unchanged", got)
	}
	if got := keep.Session(); got != keepSess {
		t.Fatal("live tab document was replaced by a superseded result")
	}
}

func TestInspectInternalPageNetworkActivity(t *testing.T) {
	f := newNavTestPath(t)
	f.config = config{width: 800, height: 600, dpr: 1}

	tab := f.tabMgr.Active()
	tab.SetURL("https://example.com")
	sess, err := engine.NewSession("<html><body>Hello Inspect</body></html>", nil, 800)
	if err != nil {
		t.Fatalf("NewSession failed: %v", err)
	}
	tab.SetSession(sess)

	netClient := net.DefaultClient()
	defer netClient.Close()
	netLog := netClient.NetworkLog()
	netLog.Record(net.RequestTrace{
		URL:         "https://example.com/api/data.json",
		Method:      "GET",
		StatusCode:  200,
		ContentType: "application/json",
		Bytes:       1234,
		Duration:    15 * time.Millisecond,
		Timestamp:   time.Now(),
	})
	netLog.Record(net.RequestTrace{
		URL:           "https://ad.tracker.com/track.js",
		Method:        "GET",
		Blocked:       true,
		BlockedReason: "ad-tracker",
		Timestamp:     time.Now(),
	})
	f.client = netClient

	title, htmlContent := f.buildInternalPageHTML("goosie://inspect")
	if !strings.Contains(title, "Web Inspector") {
		t.Errorf("expected title Web Inspector, got %q", title)
	}
	if !strings.Contains(htmlContent, "Network Activity") {
		t.Error("expected html to contain Network Activity card")
	}
	if !strings.Contains(htmlContent, "https://example.com/api/data.json") {
		t.Error("expected html to contain logged request URL")
	}
	if !strings.Contains(htmlContent, "BLOCKED") {
		t.Error("expected html to contain BLOCKED badge for blocked request")
	}
}

func TestInspectConsoleLogsAndClear(t *testing.T) {
	f := newNavTestPath(t)
	f.config = config{width: 800, height: 600, dpr: 1}

	tab := f.tabMgr.Active()
	tab.SetURL("https://example.com/app")
	rt, err := js.New(js.Options{})
	if err != nil {
		t.Fatalf("NewRuntime failed: %v", err)
	}
	sess, err := engine.NewSession(`<html><body><script>
		console.log("boot", 42);
		console.warn("slow query");
		console.error("failed fetch");
		console.info("ready");
	</script></body></html>`, nil, 800, engine.WithJS(rt))
	if err != nil {
		t.Fatalf("NewSession failed: %v", err)
	}
	t.Cleanup(sess.Close)
	tab.SetSession(sess)

	_, htmlContent := f.buildInternalPageHTML("goosie://inspect")
	for _, want := range []string{"LOG", "boot 42", "WARN", "slow query", "ERROR", "failed fetch", "INFO", "ready", "Clear Console"} {
		if !strings.Contains(htmlContent, want) {
			t.Errorf("expected inspect HTML to contain %q", want)
		}
	}

	_, clearedHTML := f.buildInternalPageHTML("goosie://inspect?action=console_clear")
	if !strings.Contains(clearedHTML, "No console messages recorded yet.") {
		t.Errorf("expected cleared console message, got: %s", clearedHTML)
	}
	if got := sess.ConsoleLogs(); len(got) != 0 {
		t.Errorf("expected 0 console logs after clear, got %d", len(got))
	}
}

func TestBrowserNavigationShortcuts(t *testing.T) {
	var reloaded, hist, dl, bm, settings bool
	cw := &chromeWindow{
		onReload:    func() { reloaded = true },
		onHistory:   func() { hist = true },
		onDownloads: func() { dl = true },
		onBookmarks: func() { bm = true },
		onSettings:  func() { settings = true },
	}
	if !cw.handleTabShortcut('r', surface.ModCommand) || !reloaded {
		t.Fatal("Cmd+R did not trigger onReload")
	}
	if !cw.handleTabShortcut('y', surface.ModCommand) || !hist {
		t.Fatal("Cmd+Y did not trigger onHistory")
	}
	if !cw.handleTabShortcut('j', surface.ModCommand) || !dl {
		t.Fatal("Cmd+J did not trigger onDownloads")
	}
	if !cw.handleTabShortcut('b', surface.ModCommand|surface.ModOption) || !bm {
		t.Fatal("Cmd+Option+B did not trigger onBookmarks")
	}
	if !cw.handleTabShortcut(',', surface.ModCommand) || !settings {
		t.Fatal("Cmd+, did not trigger onSettings")
	}
}

func TestBookmarksAddAction(t *testing.T) {
	f := newNavTestPath(t)
	f.bookmarks = bookmarks.NewStore(filepath.Join(t.TempDir(), "bookmarks.json"))
	_, htmlBad := f.buildInternalPageHTML("goosie://bookmarks?action=add&url=javascript%3Aalert%281%29")
	if !strings.Contains(htmlBad, "only http://, https://, and goosie:// URLs") {
		t.Fatalf("expected unsafe scheme rejection, got: %s", htmlBad)
	}
	_, htmlOK := f.buildInternalPageHTML("goosie://bookmarks?action=add&url=https%3A%2F%2Fgoosie.dev&title=Goosie+Home")
	if !strings.Contains(htmlOK, "Bookmark added and saved.") || !strings.Contains(htmlOK, "Goosie Home") {
		t.Fatalf("expected added bookmark in HTML, got: %s", htmlOK)
	}
	if !f.bookmarks.Contains("https://goosie.dev") {
		t.Fatal("expected bookmark store to contain https://goosie.dev")
	}
}
