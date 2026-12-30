package main

import (
	"fmt"
	"html"
	"net/url"
	"strconv"
	"time"

	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/tabs"
)

const unresponsiveRetryBudget = 30 * time.Second

type scriptPolicy struct {
	disabled bool
	timeout  time.Duration
}

func unresponsiveScriptPolicy(rawURL string) (target string, policy scriptPolicy, ok bool) {
	target, disabled, timeout, ok := browser.UnresponsiveScriptPolicy(rawURL, unresponsiveRetryBudget)
	if !ok {
		return "", scriptPolicy{}, false
	}
	return target, scriptPolicy{disabled: disabled, timeout: timeout}, true
}

func formatUnresponsivePageHTML(target string, count int) string {
	shown := "this page"
	if target != "" {
		shown = "<code>" + html.EscapeString(target) + "</code>"
	}
	lead := "Goosie stopped a script on " + shown + " after " + js.DefaultTimeout.String() + " because it did not return."
	if count > 1 {
		lead = fmt.Sprintf("Goosie stopped %d scripts on %s after %s because they did not return.", count, shown, js.DefaultTimeout.String())
	}
	stopHref := "goosie://unresponsive?action=stop&url=" + url.QueryEscape(target)
	waitHref := "goosie://unresponsive?action=wait&url=" + url.QueryEscape(target)
	body := fmt.Sprintf(`<div class="card">
      <h1>Unresponsive Script</h1>
      <p>%s</p>
      <p>Choose how to reload the page:</p>
      <p style="margin:20px 0;">
        <a id="stop-script" class="btn-action" href="%s">Reload without scripts</a>
        <a id="wait-script" class="btn-action secondary" href="%s">Reload with a %s script limit</a>
      </p>
      <p style="color:#5f6368;font-size:13px;">Reloading without scripts may leave parts of the page missing. The longer limit gives the page's own code more time to finish.</p>
    </div>`, lead, html.EscapeString(stopHref), html.EscapeString(waitHref), unresponsiveRetryBudget.String())
	return browser.PageTemplate("", "Unresponsive Script", body)
}

func buildUnresponsivePageHTML(rawURL string) (title, htmlContent string) {
	u, _ := url.Parse(rawURL)
	target := ""
	count := 0
	if u != nil {
		target = u.Query().Get("url")
		count, _ = strconv.Atoi(u.Query().Get("count"))
	}
	return "Unresponsive Script", formatUnresponsivePageHTML(target, count)
}

func (f *framePath) buildUnresponsivePage(target string, count int) (*frame.Layer, *engine.Session, frame.Color) {
	if f.fonts == nil || f.contentWidth() <= 0 {
		return nil, nil, frame.RGB(255, 255, 255)
	}
	w := f.contentWidth()
	h := f.contentHeight()
	if w <= 0 {
		w = 800
	}
	if h <= 0 {
		h = 600
	}
	scale := float32(f.config.dpr)
	if scale < 1 {
		scale = 1
	}
	callbacks := htmlPaintCallbacks(scale, w, h)
	callbacks.Bounds = func(sessAny any, painted frame.Rect) (frame.Rect, error) {
		return sessAny.(*engine.Session).DocumentLayerBounds(painted, scale, f.documentViewport())
	}
	var sess *engine.Session
	callbacks.Build = func(htmlText string, css []string, vw float32) (any, error) {
		s, err := engine.NewSession(htmlText, css, vw,
			engine.WithMetrics(f.fonts),
			engine.WithViewportH(float32(h)),
			engine.WithDarkMode(f.isDarkMode()),
			engine.WithHighContrast(f.isHighContrast()),
		)
		if err == nil {
			sess = s
		}
		return s, err
	}
	painted, paintErr := browser.PaintHTMLDocument(callbacks, browser.PaintStageNames{
		Build: "build unresponsive session", Paint: "paint unresponsive document", Bounds: "size unresponsive document bounds", Budget: "size unresponsive tile cache",
	}, formatUnresponsivePageHTML(target, count), nil, float32(w), "")
	if paintErr != nil {
		if sess != nil {
			sess.Close()
		}
		return nil, nil, frame.RGB(255, 255, 255)
	}
	return painted.Layer, painted.Session.(*engine.Session), painted.Background
}

func (f *framePath) installUnresponsivePrompt(tab *tabs.Tab, target string, count int, serial uint64, replaced *engine.Session) bool {
	layer, sess, bg := f.buildUnresponsivePage(target, count)
	if layer == nil || sess == nil {
		return false
	}
	current := tab.Session()
	tab.SetLayer(layer)
	tab.SetSession(sess)
	tab.SetBGColor(bg)
	tab.SetURL(target)
	tab.SetTitle("Unresponsive Script")
	tab.SetFavicon(nil)
	if current != nil && current != sess {
		current.Close()
	}
	if replaced != nil && replaced != sess && replaced != current {
		replaced.Close()
	}
	if f.tabMgr != nil && f.tabMgr.Active() == tab {
		if f.toolbar != nil {
			f.syncTabToToolbar()
		}
		f.sched.SetPlan(frame.FramePlan{
			Serial:     serial,
			Layers:     []*frame.Layer{layer},
			Background: bg,
		})
		f.sched.SetViewport(frame.Viewport{
			Offset: frame.Point{},
			Size:   f.devSize(),
		})
		f.publishAccessibility()
	}
	return true
}
