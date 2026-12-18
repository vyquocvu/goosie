package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func TestCheckVisibility(t *testing.T) {
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body>
		<div id="plain">a</div>
		<div id="gone">b</div>
		<div id="invis">c</div>
		<div id="faint">d</div>
		<div id="cvv">e</div>
		<span id="inline">f</span>
	</body></html>`)
	rt := newRuntime(t, js.Options{URL: "https://example.test/", DOM: doc})
	rt.SetComputedStyleProvider(func(n *dom.Node) map[string]string {
		id := ""
		if n != nil {
			id = n.GetAttribute("id")
		}
		values := map[string]string{"display": "block", "visibility": "visible", "opacity": "1", "content-visibility": "visible"}
		switch id {
		case "gone":
			values["display"] = "none"
		case "invis":
			values["visibility"] = "hidden"
		case "faint":
			values["opacity"] = "0"
		case "cvv":
			values["content-visibility"] = "hidden"
		case "inline":
			values["display"] = "inline"
		}
		return values
	})
	runJSCases(t, rt, []jsCase{
		{"plain visible", `document.getElementById('plain').checkVisibility()`, "true"},
		{"display none", `document.getElementById('gone').checkVisibility()`, "false"},
		{"visibility ignored by default", `document.getElementById('invis').checkVisibility()`, "true"},
		{"visibility checked on request", `document.getElementById('invis').checkVisibility({visibilityProperty:true})`, "false"},
		{"opacity ignored by default", `document.getElementById('faint').checkVisibility()`, "true"},
		{"opacity checked on request", `document.getElementById('faint').checkVisibility({opacityProperty:true})`, "false"},
		{"legacy option names", `document.getElementById('invis').checkVisibility({checkVisibilityCSS:true, checkOpacity:true})`, "false"},
		{"content-visibility hidden", `document.getElementById('cvv').checkVisibility()`, "false"},
		{"inline box", `document.getElementById('inline').checkVisibility()`, "true"},
	})
}
