package engine_test

import (
	"testing"
)

func TestParserScriptInsertedLinkIsFetchedAndApplied(t *testing.T) {
	srv := newCSSOMServer()
	rt := newCSSRuntime(t)
	html := `<html><head>
<link id="L1" rel="stylesheet" href="/a.css">
<script>
var l = document.createElement('link');
l.id = 'LATE'; l.rel = 'stylesheet'; l.href = 'late.css';
document.head.appendChild(l);
</script>
</head><body><p class="late">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	if got := srv.count("https://example.test/late.css"); got != 1 {
		t.Errorf("late.css requested %d times, want 1", got)
	}
	if r, g, b := colorOfClass(t, sess, "late"); r != 5 || g != 5 || b != 5 {
		t.Errorf("p.late color = (%d,%d,%d), want (5,5,5) from the script-inserted sheet", r, g, b)
	}
	cssomJS(t, sess, `
		var l = document.getElementById('LATE');
		[l.sheet === null, l.sheet ? l.sheet.cssRules.length : -1, document.styleSheets.length].join(',')
	`, "false,1,2")
}

func TestDOMContentLoadedInsertedLinkIsFetchedAndApplied(t *testing.T) {
	srv := newCSSOMServer()
	rt := newCSSRuntime(t)
	html := `<html><head>
<link id="L1" rel="stylesheet" href="/a.css">
<script>
document.addEventListener('DOMContentLoaded', function () {
	var l = document.createElement('link');
	l.id = 'LATE'; l.rel = 'stylesheet'; l.href = 'late.css';
	document.head.appendChild(l);
});
</script>
</head><body><p class="late">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	if got := srv.count("https://example.test/late.css"); got != 1 {
		t.Errorf("late.css requested %d times, want 1", got)
	}
	if r, g, b := colorOfClass(t, sess, "late"); r != 5 || g != 5 || b != 5 {
		t.Errorf("p.late color = (%d,%d,%d), want (5,5,5) from the DOMContentLoaded-inserted sheet", r, g, b)
	}
	cssomJS(t, sess, `
		var l = document.getElementById('LATE');
		[l.sheet === null, l.sheet ? l.sheet.cssRules.length : -1, document.styleSheets.length].join(',')
	`, "false,1,2")
}

func TestPostLoadInsertedLinkIsFetchedAndApplied(t *testing.T) {
	srv := newCSSOMServer()
	rt := newCSSRuntime(t)
	html := `<html><head><link id="L1" rel="stylesheet" href="/a.css"></head>
<body><p class="late">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `
		var l = document.createElement('link');
		l.id = 'LATE'; l.rel = 'stylesheet'; l.href = 'late.css';
		document.head.appendChild(l);
		'appended'
	`, "appended")
	sess.PumpJS(800)

	if got := srv.count("https://example.test/late.css"); got != 1 {
		t.Errorf("late.css requested %d times, want 1", got)
	}
	if r, g, b := colorOfClass(t, sess, "late"); r != 5 || g != 5 || b != 5 {
		t.Errorf("p.late color = (%d,%d,%d), want (5,5,5) from the post-load inserted sheet", r, g, b)
	}
	cssomJS(t, sess, `
		var l = document.getElementById('LATE');
		[l.sheet === null, l.sheet ? l.sheet.cssRules.length : -1, document.styleSheets.length].join(',')
	`, "false,1,2")
}

func TestPostLoadInsertedStyleIsApplied(t *testing.T) {
	srv := newCSSOMServer()
	rt := newCSSRuntime(t)
	html := `<html><head><link id="L1" rel="stylesheet" href="/a.css"></head>
<body><p class="late2">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `
		var s = document.createElement('style');
		s.id = 'LATE2'; s.textContent = 'p.late2 { color: #060606; }';
		document.head.appendChild(s);
		'appended'
	`, "appended")
	sess.PumpJS(800)

	if r, g, b := colorOfClass(t, sess, "late2"); r != 6 || g != 6 || b != 6 {
		t.Errorf("p.late2 color = (%d,%d,%d), want (6,6,6) from the post-load inserted style", r, g, b)
	}
}

func TestStyleTextContentChangeAfterLoadRecolors(t *testing.T) {
	srv := newCSSOMServer()
	rt := newCSSRuntime(t)
	html := `<html><head><style id="S">p.x { color: #0a0000; }</style></head>
<body><p class="x">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	if r, g, b := colorOfClass(t, sess, "x"); r != 10 || g != 0 || b != 0 {
		t.Fatalf("p.x initial color = (%d,%d,%d), want (10,0,0)", r, g, b)
	}

	cssomJS(t, sess, `document.getElementById('S').textContent = 'p.x { color: #090909; }'; 'edited'`, "edited")
	sess.PumpJS(800)
	if r, g, b := colorOfClass(t, sess, "x"); r != 9 || g != 9 || b != 9 {
		t.Errorf("p.x color after textContent edit = (%d,%d,%d), want (9,9,9)", r, g, b)
	}

	cssomJS(t, sess, `document.getElementById('S').textContent = ''; 'cleared'`, "cleared")
	sess.PumpJS(800)
	if r, g, b := colorOfClass(t, sess, "x"); r != 0 || g != 0 || b != 0 {
		t.Errorf("p.x color after textContent cleared = (%d,%d,%d), want (0,0,0)", r, g, b)
	}
}

func TestPostLoadHrefRewriteIsFetchedAndApplied(t *testing.T) {
	srv := newCSSOMServer()
	srv.text["https://example.test/late2.css"] = "p.a { color: #070707; }"
	rt := newCSSRuntime(t)
	html := `<html><head><link id="L1" rel="stylesheet" href="/a.css"></head>
<body><p class="a">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `document.getElementById('L1').href = 'late2.css'; 'rewritten'`, "rewritten")
	sess.PumpJS(800)

	if got := srv.count("https://example.test/late2.css"); got != 1 {
		t.Errorf("late2.css requested %d times, want 1", got)
	}
	if r, g, b := colorOfClass(t, sess, "a"); r != 7 || g != 7 || b != 7 {
		t.Errorf("p.a color = (%d,%d,%d), want (7,7,7) from the rewritten sheet", r, g, b)
	}
}

func TestRemoveStyleAfterLoadUnapplies(t *testing.T) {
	srv := newCSSOMServer()
	rt := newCSSRuntime(t)
	html := `<html><head><style id="S">p.x { color: #0a0000; }</style></head>
<body><p class="x">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `document.getElementById('S').remove(); 'removed'`, "removed")
	sess.PumpJS(800)

	if r, g, b := colorOfClass(t, sess, "x"); r != 0 || g != 0 || b != 0 {
		t.Errorf("p.x color after style removal = (%d,%d,%d), want (0,0,0)", r, g, b)
	}
	cssomJS(t, sess, `[document.styleSheets.length].join(',')`, "0")
}

func TestRemoveLinkAfterLoadUnapplies(t *testing.T) {
	srv := newCSSOMServer()
	rt := newCSSRuntime(t)
	html := `<html><head><link id="L1" rel="stylesheet" href="/a.css"></head>
<body><p class="a">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `document.getElementById('L1').remove(); 'removed'`, "removed")
	sess.PumpJS(800)

	if r, g, b := colorOfClass(t, sess, "a"); r != 0 || g != 0 || b != 0 {
		t.Errorf("p.a color after link removal = (%d,%d,%d), want (0,0,0)", r, g, b)
	}
	if got := srv.count("https://example.test/a.css"); got != 1 {
		t.Errorf("a.css requested %d times, want 1", got)
	}
}

func TestLinkMediaChangeAfterLoadUnapplies(t *testing.T) {
	srv := newCSSOMServer()
	rt := newCSSRuntime(t)
	html := `<html><head><link id="L1" rel="stylesheet" href="/a.css"></head>
<body><p class="a">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `document.getElementById('L1').media = 'print'; 'changed'`, "changed")
	sess.PumpJS(800)

	if r, g, b := colorOfClass(t, sess, "a"); r != 0 || g != 0 || b != 0 {
		t.Errorf("p.a color after media=print = (%d,%d,%d), want (0,0,0)", r, g, b)
	}
}

func TestLinkDisabledToggleAfterLoadUnapplies(t *testing.T) {
	srv := newCSSOMServer()
	rt := newCSSRuntime(t)
	html := `<html><head><link id="L1" rel="stylesheet" href="/a.css"></head>
<body><p class="a">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `document.getElementById('L1').setAttribute('disabled', ''); 'disabled'`, "disabled")
	sess.PumpJS(800)

	if r, g, b := colorOfClass(t, sess, "a"); r != 0 || g != 0 || b != 0 {
		t.Errorf("p.a color after disabled = (%d,%d,%d), want (0,0,0)", r, g, b)
	}
	cssomJS(t, sess, `[String(document.getElementById('L1').sheet)].join(',')`, "null")
}

func TestDynamicLinkedImportAfterLoadIsFetchedAndApplied(t *testing.T) {
	srv := newCSSOMServer()
	srv.text["https://example.test/late.css"] = `@import url("imp.css"); p.late { color: #050505; }`
	srv.text["https://example.test/imp.css"] = "p.imp { color: #010101; }"
	rt := newCSSRuntime(t)
	html := `<html><head><link id="L1" rel="stylesheet" href="/a.css"></head>
<body><p class="late">x</p><p class="imp">y</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `
		var l = document.createElement('link');
		l.id = 'LATE'; l.rel = 'stylesheet'; l.href = 'late.css';
		document.head.appendChild(l);
		'appended'
	`, "appended")
	sess.PumpJS(800)

	if got := srv.count("https://example.test/late.css"); got != 1 {
		t.Errorf("late.css requested %d times, want 1", got)
	}
	if got := srv.count("https://example.test/imp.css"); got != 1 {
		t.Errorf("imp.css requested %d times, want 1", got)
	}
	if r, g, b := colorOfClass(t, sess, "late"); r != 5 || g != 5 || b != 5 {
		t.Errorf("p.late color = (%d,%d,%d), want (5,5,5)", r, g, b)
	}
	if r, g, b := colorOfClass(t, sess, "imp"); r != 1 || g != 1 || b != 1 {
		t.Errorf("p.imp color = (%d,%d,%d), want (1,1,1) from the linked sheet's import", r, g, b)
	}
}

func TestStyleImportAtLoadIsFetchedAndAppliedBeforeOwnRules(t *testing.T) {
	srv := newCSSOMServer()
	srv.text["https://example.test/imp.css"] = "p.imp { color: #010101; }"
	rt := newCSSRuntime(t)
	html := `<html><head>
<style>@import url("imp.css"); p.imp { color: #040404; }</style>
</head><body><p class="imp">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	if got := srv.count("https://example.test/imp.css"); got != 1 {
		t.Errorf("imp.css requested %d times, want 1", got)
	}
	if r, g, b := colorOfClass(t, sess, "imp"); r != 4 || g != 4 || b != 4 {
		t.Errorf("p.imp color = (%d,%d,%d), want (4,4,4) from the owning sheet after its import", r, g, b)
	}
}

func TestDynamicStyleImportAfterLoadIsFetchedAndApplied(t *testing.T) {
	srv := newCSSOMServer()
	srv.text["https://example.test/imp.css"] = "p.imp { color: #010101; }"
	rt := newCSSRuntime(t)
	html := `<html><head><link id="L1" rel="stylesheet" href="/a.css"></head>
<body><p class="imp">x</p></body></html>`
	sess := newCSSSession(t, rt, html, srv.link)

	cssomJS(t, sess, `
		var s = document.createElement('style');
		s.id = 'IMPSTYLE'; s.textContent = '@import url("imp.css");';
		document.head.appendChild(s);
		'appended'
	`, "appended")
	sess.PumpJS(800)

	if got := srv.count("https://example.test/imp.css"); got != 1 {
		t.Errorf("imp.css requested %d times, want 1", got)
	}
	if r, g, b := colorOfClass(t, sess, "imp"); r != 1 || g != 1 || b != 1 {
		t.Errorf("p.imp color = (%d,%d,%d), want (1,1,1) from the dynamically imported sheet", r, g, b)
	}
}
