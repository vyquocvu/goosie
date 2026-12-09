package engine_test

import "testing"

func TestCSSImportRuleInLinkedSheetExposesFetchedChild(t *testing.T) {
	srv := newCSSOMServer()
	srv.text["https://example.test/b.css"] = `@import url("theme.css"); p.b { color: #000a00; }`
	srv.text["https://example.test/theme.css"] = "p.theme { color: #000100; }"
	rt := newCSSRuntime(t)
	html := `<html><head><link id="L1" rel="stylesheet" href="/b.css"></head>
<body><p class="b">x</p><p class="theme">y</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `
		var sheet = document.styleSheets[0];
		var imp = sheet.cssRules[0];
		[sheet.cssRules.length, imp.type, imp.href, imp.cssText,
		 imp.styleSheet.href, String(imp.styleSheet.ownerNode),
		 imp.styleSheet.cssRules.length, imp.styleSheet.cssRules[0].selectorText,
		 imp.styleSheet.parentStyleSheet === sheet,
		 sheet.cssRules[1].selectorText].join('|')
	`, "2|3|theme.css|@import url(\"theme.css\");|https://example.test/theme.css|null|1|p.theme|true|p.b")

	if got := srv.count("https://example.test/theme.css"); got != 1 {
		t.Errorf("theme.css requested %d times, want 1 (CSSOM reads must not refetch)", got)
	}
	if got := srv.count("https://example.test/b.css"); got != 1 {
		t.Errorf("b.css requested %d times, want 1", got)
	}
	if r, g, b := colorOfClass(t, sess, "b"); r != 0 || g != 10 || b != 0 {
		t.Errorf("p.b color = (%d,%d,%d), want (0,10,0) from the sheet owning the import", r, g, b)
	}
	if r, g, b := colorOfClass(t, sess, "theme"); r != 0 || g != 1 || b != 0 {
		t.Errorf("p.theme color = (%d,%d,%d), want (0,1,0) from the imported sheet", r, g, b)
	}
}

func TestCSSImportRuleInStyleSheetExposesFetchedChild(t *testing.T) {
	srv := newCSSOMServer()
	srv.text["https://example.test/imp.css"] = "p.imp { color: #010101; }"
	rt := newCSSRuntime(t)
	html := `<html><head><style>@import url("imp.css") screen; p.imp { color: #040404; }</style></head>
<body><p class="imp">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `
		var sheet = document.styleSheets[0];
		var imp = sheet.cssRules[0];
		[sheet.cssRules.length, imp.type, imp.href, imp.media.mediaText, imp.cssText,
		 imp.styleSheet.href, imp.styleSheet.cssRules.length, imp.styleSheet.cssRules[0].selectorText,
		 sheet.cssRules[1].selectorText].join('|')
	`, "2|3|imp.css|screen|@import url(\"imp.css\") screen;|https://example.test/imp.css|1|p.imp|p.imp")

	if got := srv.count("https://example.test/imp.css"); got != 1 {
		t.Errorf("imp.css requested %d times, want 1 (CSSOM reads must not refetch)", got)
	}
	if r, g, b := colorOfClass(t, sess, "imp"); r != 4 || g != 4 || b != 4 {
		t.Errorf("p.imp color = (%d,%d,%d), want (4,4,4) from the owning sheet after its import", r, g, b)
	}
}

func TestCSSImportRuleWithMissingSheetKeepsEmptyChild(t *testing.T) {
	srv := newCSSOMServer()
	rt := newCSSRuntime(t)
	html := `<html><head><style>@import url("missing.css"); p.x { color: #020202; }</style></head>
<body><p class="x">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `
		var imp = document.styleSheets[0].cssRules[0];
		[imp.type, imp.href, imp.styleSheet === null, imp.styleSheet.href,
		 imp.styleSheet.cssRules.length, document.styleSheets[0].cssRules.length].join('|')
	`, "3|missing.css|false|https://example.test/missing.css|0|2")

	if r, g, b := colorOfClass(t, sess, "x"); r != 2 || g != 2 || b != 2 {
		t.Errorf("p.x color = (%d,%d,%d), want (2,2,2)", r, g, b)
	}
}
