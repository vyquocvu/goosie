package engine_test

import (
	"strings"
	"testing"
)

const iframeScrollerPage = `<!doctype html><html><head></head><body style="margin:0">
<iframe id="child" style="width:200px;height:100px;border:0" srcdoc='<!doctype html><body style="margin:0"><div id="box" tabindex="0" style="overflow:auto;width:100px;height:100px"><div style="width:200px;height:400px"></div></div></body>'></iframe>
<div style="height:3000px"></div>
</body></html>`

func TestWheelInsideIframeScrollsChildThenChainsToParent(t *testing.T) {
	s := scrollSession(t, iframeScrollerPage)
	s.TestDriverWheelAction(20, 20, 0, 50)
	if got := scrollReport(t, s, `String(document.getElementById('child').contentDocument.getElementById('box').scrollTop)`); got != "50" {
		t.Fatalf("child scroller after wheel = %q, want 50", got)
	}
	if got := scrollReport(t, s, `String(document.documentElement.scrollTop)`); got != "0" {
		t.Fatalf("parent scrolled while child had room: %q", got)
	}
	s.TestDriverWheelAction(20, 20, 0, 500)
	if got := scrollReport(t, s, `String(document.getElementById('child').contentDocument.getElementById('box').scrollTop)`); got != "300" {
		t.Fatalf("child scroller after wheel past extent = %q, want 300", got)
	}
	if got := scrollReport(t, s, `String(document.documentElement.scrollTop)`); got == "0" || got == "" {
		t.Fatalf("parent did not receive the chained remainder")
	}
}

func TestScrollendFromIframeWindowReachesChildDocument(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<iframe id="child" style="width:200px;height:100px;border:0" srcdoc='<!doctype html><body style="margin:0"><div style="height:600px"></div></body>'></iframe>
</body></html>`)
	scrollWrite(t, s, `
		window.__seen = [];
		var frame = document.getElementById('child');
		frame.contentDocument.addEventListener('scrollend', function () { window.__seen.push('document'); });
		frame.contentDocument.documentElement.addEventListener('scrollend', function () { window.__seen.push('element'); });
	`)
	s.TestDriverWheelAction(20, 20, 0, 50)
	for i := 0; i < 6; i++ {
		s.PumpJS(800)
	}
	if got := scrollReport(t, s, `String(document.getElementById('child').contentDocument.scrollingElement.scrollTop)`); got != "50" {
		t.Fatalf("child window scrollTop = %q, want 50", got)
	}
	if got := scrollReport(t, s, `window.__seen.join(',')`); got != "document" {
		t.Fatalf("child scrollend targets = %q, want document only", got)
	}
}

func TestIframeScrollOffsetSurvivesDisplayNone(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<iframe id="child" style="width:200px;height:100px;border:0" srcdoc='<!doctype html><body style="margin:0"><div style="height:600px"></div></body>'></iframe>
</body></html>`)
	s.TestDriverWheelAction(20, 20, 0, 120)
	read := func() string {
		return scrollReport(t, s, `String(document.getElementById('child').contentDocument.scrollingElement.scrollTop)`)
	}
	before := read()
	if before != "120" {
		t.Fatalf("child scrollTop before hiding = %q, want 120", before)
	}
	scrollWrite(t, s, `document.getElementById('child').style.display = 'none';`)
	s.PumpJS(800)
	scrollWrite(t, s, `document.getElementById('child').style.display = '';`)
	s.PumpJS(800)
	if after := read(); after != before {
		t.Fatalf("child scrollTop after display:none round trip = %q, want %q", after, before)
	}
}

func TestArrowKeyInIframeFocusScrollsChild(t *testing.T) {
	s := scrollSession(t, iframeScrollerPage)
	scrollWrite(t, s, `document.getElementById('child').contentDocument.getElementById('box').focus();`)
	s.KeyDown("ArrowDown", false, false, false, false)
	s.KeyUp("ArrowDown", false, false, false, false)
	got := scrollReport(t, s, `String(document.getElementById('child').contentDocument.getElementById('box').scrollTop)`)
	if got != "40" {
		box := scrollReport(t, s, `String(document.getElementById('child').contentDocument.getElementById('box').scrollTop)`)
		t.Fatalf("child box after ArrowDown = %q (%s), want 40", got, strings.TrimSpace(box))
	}
}
