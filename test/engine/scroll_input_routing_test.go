package engine_test

import (
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

const wheelChainPage = `<!doctype html><html><head></head><body style="margin:0">
<div id="outer" style="overflow:auto;width:100px;height:100px"><div id="innerBox" style="overflow:auto;width:100px;height:100px"><div id="inner" style="width:200px;height:200px"></div></div><div style="height:400px"></div></div>
<div style="width:1200px;height:2000px"></div>
</body></html>`

func TestWheelScrollsNestedScrollerAndChainsExcess(t *testing.T) {
	s := scrollSession(t, wheelChainPage)
	s.TestDriverWheelAction(10, 10, 0, 60)
	if got := scrollReport(t, s, `String(document.getElementById('innerBox').scrollTop)`); got != "60" {
		t.Fatalf("inner scroller after wheel = %q, want 60", got)
	}
	if got := scrollReport(t, s, `String(document.getElementById('outer').scrollTop)`); got != "0" {
		t.Fatalf("outer scroller after wheel within inner extent = %q, want 0", got)
	}
	s.TestDriverWheelAction(10, 10, 0, 80)
	got := scrollReport(t, s, `[document.getElementById('innerBox').scrollTop, document.getElementById('outer').scrollTop, document.documentElement.scrollTop].join(',')`)
	if got != "100,40,0" {
		t.Fatalf("scrollers after wheel past inner extent = %q, want 100,40,0", got)
	}
	s.TestDriverWheelAction(10, 10, 0, 500)
	got = scrollReport(t, s, `[document.getElementById('innerBox').scrollTop, document.getElementById('outer').scrollTop, document.documentElement.scrollTop].join(',')`)
	if !strings.HasPrefix(got, "100,") || strings.HasSuffix(got, ",0") {
		t.Fatalf("scrollers after wheel past outer extent = %q, want inner/outer clamped and document scrolled", got)
	}
}

func TestWheelPreventDefaultStopsChaining(t *testing.T) {
	s := scrollSession(t, wheelChainPage)
	scrollWrite(t, s, `document.getElementById('innerBox').addEventListener('wheel', function (e) { e.preventDefault(); });`)
	s.TestDriverWheelAction(10, 10, 0, 60)
	got := scrollReport(t, s, `[document.getElementById('innerBox').scrollTop, document.getElementById('outer').scrollTop, document.documentElement.scrollTop].join(',')`)
	if got != "0,0,0" {
		t.Fatalf("scrollers after prevented wheel = %q, want 0,0,0", got)
	}
}

func TestWheelPassiveListenerPreventDefaultStillScrolls(t *testing.T) {
	s := scrollSession(t, wheelChainPage)
	scrollWrite(t, s, `document.getElementById('innerBox').addEventListener('wheel', function (e) { e.preventDefault(); }, {passive: true});`)
	s.TestDriverWheelAction(10, 10, 0, 60)
	if got := scrollReport(t, s, `String(document.getElementById('innerBox').scrollTop)`); got != "60" {
		t.Fatalf("inner scroller after passive-prevented wheel = %q, want 60", got)
	}
}

func TestWheelEventIsComposed(t *testing.T) {
	s := scrollSession(t, wheelChainPage)
	scrollWrite(t, s, `
		window.__composed = [];
		document.addEventListener('wheel', function (e) { window.__composed.push(String(e.composed)); }, {passive: true});
	`)
	s.TestDriverWheelAction(150, 150, 0, 10)
	if got := scrollReport(t, s, `window.__composed.join(',')`); got != "true" {
		t.Fatalf("wheel composed values = %q, want true", got)
	}
}

func TestArrowKeyRepeatScrollsScrollerWithOneScrollEnd(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" tabindex="0" style="overflow:auto;width:100px;height:100px"><div style="width:200px;height:400px"></div></div>
</body></html>`)
	scrollWrite(t, s, `
		window.__keys = [];
		var box = document.getElementById('box');
		box.addEventListener('scrollend', function () { window.__keys.push('scrollend'); });
		box.focus();
	`)
	for i := 0; i < 3; i++ {
		s.KeyDown("ArrowDown", false, false, false, false)
	}
	s.KeyUp("ArrowDown", false, false, false, false)
	if got := scrollReport(t, s, `String(document.getElementById('box').scrollTop)`); got != "120" {
		t.Fatalf("box scrollTop after repeated ArrowDown = %q, want 120", got)
	}
	s.PumpJS(800)
	s.PumpJS(800)
	if got := scrollReport(t, s, `window.__keys.join(',')`); got != "scrollend" {
		t.Fatalf("box scrollend log = %q, want one scrollend", got)
	}
	s.KeyDown("PageDown", false, false, false, false)
	s.KeyUp("PageDown", false, false, false, false)
	if got := scrollReport(t, s, `String(document.getElementById('box').scrollTop)`); got != "210" {
		t.Fatalf("box scrollTop after PageDown = %q, want 210", got)
	}
	s.KeyDown("Home", false, false, false, false)
	s.KeyUp("Home", false, false, false, false)
	if got := scrollReport(t, s, `String(document.getElementById('box').scrollTop)`); got != "0" {
		t.Fatalf("box scrollTop after Home = %q, want 0", got)
	}
}

func TestArrowRightInTextInputScrollsCaretIntoView(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<input id="t" type="text" style="width:50px" value="Fooooooooooooooooooooooooooooooooooooooooooooooooo">
</body></html>`)
	scrollWrite(t, s, `
		window.__inputLog = [];
		var input = document.getElementById('t');
		input.addEventListener('scroll', function () { window.__inputLog.push('scroll:' + input.scrollLeft); });
		input.focus();
		input.setSelectionRange(input.value.length, input.value.length);
	`)
	s.Edit(engine.EditRight, 0)
	got := scrollReport(t, s, `[document.getElementById('t').scrollLeft, document.getElementById('t').scrollWidth].join(',')`)
	if got == "" || strings.HasPrefix(got, "0,") {
		t.Fatalf("input scrollLeft/scrollWidth after ArrowRight at end = %q, want scrollLeft > 0", got)
	}
	s.Edit(engine.EditHome, 0)
	if got := scrollReport(t, s, `String(document.getElementById('t').scrollLeft)`); got != "0" {
		t.Fatalf("input scrollLeft after Home = %q, want 0", got)
	}
}

func TestArrowRightInTextareaScrollsCaretIntoView(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<textarea id="t" rows="4" cols="4">
        Fooooooooooooooooooooooooooooooooooooooooooooooooo
    </textarea>
</body></html>`)
	scrollWrite(t, s, `
		window.__inputLog = [];
		var area = document.getElementById('t');
		area.addEventListener('scroll', function () { window.__inputLog.push('scroll'); });
		area.focus();
		area.setSelectionRange(0, 0);
	`)
	for i := 0; i < 80; i++ {
		s.Edit(engine.EditRight, 0)
		if got := scrollReport(t, s, `String(document.getElementById('t').scrollLeft)`); got != "0" {
			break
		}
		if i == 79 {
			t.Fatalf("textarea scrollLeft after 80 ArrowRight = %q, want > 0", scrollReport(t, s, `String(document.getElementById('t').scrollLeft)`))
		}
	}
	s.PumpJS(800)
	if got := scrollReport(t, s, `window.__inputLog.length`); got == "" || got == "0" {
		t.Fatalf("textarea scroll events after ArrowRight traversal = %q, want at least 1", got)
	}
}

func TestTextInputProgrammaticScrollFiresScrollEnd(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<input id="t" type="text" style="width:100px;height:50px" value="qwertyuiopasddfghjklzxcvbnmqwertyuiopasddfghjklzxcvbnmqwer">
</body></html>`)
	scrollWrite(t, s, `
		window.__inputLog = [];
		var input = document.getElementById('t');
		input.addEventListener('scrollend', function () { window.__inputLog.push('scrollend:' + input.scrollLeft); });
		input.scrollLeft = 10;
	`)
	if got := scrollReport(t, s, `String(document.getElementById('t').scrollLeft)`); got != "10" {
		t.Fatalf("input scrollLeft after assignment = %q, want 10", got)
	}
	s.PumpJS(800)
	s.PumpJS(800)
	if got := scrollReport(t, s, `window.__inputLog.join(',')`); got != "scrollend:10" {
		t.Fatalf("input scrollend log = %q, want scrollend:10", got)
	}
	scrollWrite(t, s, `document.getElementById('t').scrollBy({left: 10, behavior: 'smooth'});`)
	for i := 0; i < 20; i++ {
		s.PumpJS(800)
		if got := scrollReport(t, s, `String(document.getElementById('t').scrollLeft)`); got == "20" {
			break
		}
	}
	s.PumpJS(800)
	s.PumpJS(800)
	if got := scrollReport(t, s, `window.__inputLog.join(',')`); got != "scrollend:10,scrollend:20" {
		t.Fatalf("input scrollend log after smooth scrollBy = %q, want scrollend:10,scrollend:20", got)
	}
}
