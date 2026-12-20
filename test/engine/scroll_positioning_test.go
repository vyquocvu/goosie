package engine_test

import (
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

const scrollIntoViewViewportPage = `<!doctype html><html><head></head><body style="margin:0">
<div style="width:2000px;height:1200px"></div>
<div id="target" style="margin-left:900px;width:100px;height:100px"></div>
<div style="width:2000px;height:1200px"></div>
</body></html>`

const scrollIntoViewAncestorPage = `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow:scroll;width:200px;height:200px">
<div style="width:600px;height:500px"></div>
<div id="target" style="margin-left:150px;width:100px;height:100px"></div>
<div style="width:600px;height:500px"></div>
</div>
</body></html>`

const scrollIntoViewNestedPage = `<!doctype html><html><head></head><body style="margin:0">
<div id="outer" style="overflow:scroll;width:200px;height:200px">
<div style="width:600px;height:300px"></div>
<div id="inner" style="overflow:scroll;width:200px;height:200px">
<div style="width:600px;height:400px"></div>
<div id="target" style="margin-left:150px;width:100px;height:100px"></div>
<div style="width:600px;height:400px"></div>
</div>
<div style="width:600px;height:1000px"></div>
</div>
</body></html>`

func windowOffsets(t *testing.T, s *engine.Session) string {
	t.Helper()
	return scrollReport(t, s, `String(window.scrollX) + ',' + String(window.scrollY)`)
}

func boxOffsets(t *testing.T, s *engine.Session, id string) string {
	t.Helper()
	return scrollReport(t, s, `String(document.getElementById('`+id+`').scrollLeft) + ',' + String(document.getElementById('`+id+`').scrollTop)`)
}

func pumpUntilWindowScrollY(t *testing.T, s *engine.Session, want float64) *engine.Session {
	t.Helper()
	for i := 0; i < 40; i++ {
		s.PumpJS(800)
		if v := scrollOffsetValue(t, s, `String(window.scrollY)`); v == want {
			break
		}
	}
	return s
}

func TestScrollIntoViewViewportAlignmentsFromScrolledPosition(t *testing.T) {
	cases := []struct {
		name   string
		pre    string
		block  string
		inline string
		want   string
	}{
		{name: "start", pre: "window.scrollTo(200, 300);", block: "start", inline: "start", want: "900,1200"},
		{name: "center", pre: "window.scrollTo(1100, 100);", block: "center", inline: "center", want: "550,950"},
		{name: "end", pre: "window.scrollTo(0, 0);", block: "end", inline: "end", want: "200,700"},
		{name: "nearest-below", pre: "window.scrollTo(0, 0);", block: "nearest", inline: "nearest", want: "200,700"},
		{name: "nearest-above", pre: "window.scrollTo(1200, 1900);", block: "nearest", inline: "nearest", want: "900,1200"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := scrollSession(t, scrollIntoViewViewportPage)
			scrollWrite(t, s, tc.pre)
			scrollWrite(t, s, `document.getElementById('target').scrollIntoView({block: '`+tc.block+`', inline: '`+tc.inline+`'});`)
			if got := windowOffsets(t, s); got != tc.want {
				t.Fatalf("window offsets after scrollIntoView %s/%s = %q, want %q", tc.block, tc.inline, got, tc.want)
			}
		})
	}
}

func TestScrollIntoViewNearestKeepsVisibleTargetStill(t *testing.T) {
	s := scrollSession(t, scrollIntoViewViewportPage)
	if _, err := s.EvaluateJS(`
		window.__turnLog = [];
		document.addEventListener('scrollend', function () { window.__turnLog.push('document:scrollend'); });
	`); err != nil {
		t.Fatal(err)
	}
	scrollWrite(t, s, `window.scrollTo(550, 950);`)
	s.PumpJS(800)
	s.PumpJS(800)
	before := turnLog(t, s)
	scrollWrite(t, s, `document.getElementById('target').scrollIntoView({block: 'nearest', inline: 'nearest'});`)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := windowOffsets(t, s); got != "550,950" {
		t.Fatalf("window offsets after nearest on a visible target = %q, want 550,950", got)
	}
	if got := turnLog(t, s); got != before {
		t.Fatalf("log after nearest on a visible target = %q, want unchanged %q", got, before)
	}
}

func TestScrollIntoViewAncestorAlignmentsFromScrolledPosition(t *testing.T) {
	cases := []struct {
		name     string
		pre      string
		block    string
		inline   string
		want     string
		wantEnds int
	}{
		{name: "start", pre: "box.scrollTo({left: 100, top: 700});", block: "start", inline: "start", want: "150,500", wantEnds: 2},
		{name: "center", pre: "box.scrollTo({left: 0, top: 0});", block: "center", inline: "center", want: "100,450", wantEnds: 1},
		{name: "end", pre: "box.scrollTo({left: 0, top: 0});", block: "end", inline: "end", want: "50,400", wantEnds: 1},
		{name: "nearest-below", pre: "box.scrollTo({left: 0, top: 0});", block: "nearest", inline: "nearest", want: "50,400", wantEnds: 1},
		{name: "nearest-above", pre: "box.scrollTo({left: 400, top: 900});", block: "nearest", inline: "nearest", want: "150,500", wantEnds: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := scrollSession(t, scrollIntoViewAncestorPage)
			watchScrollEndTurns(t, s)
			scrollWrite(t, s, tc.pre)
			s.PumpJS(800)
			s.PumpJS(800)
			scrollWrite(t, s, `document.getElementById('target').scrollIntoView({block: '`+tc.block+`', inline: '`+tc.inline+`'});`)
			if got := boxOffsets(t, s, "box"); got != tc.want {
				t.Fatalf("box offsets after scrollIntoView %s/%s = %q, want %q", tc.block, tc.inline, got, tc.want)
			}
			s.PumpJS(800)
			s.PumpJS(800)
			if got := strings.Count(turnLog(t, s), "box:scrollend"); got != tc.wantEnds {
				t.Fatalf("box scrollend count = %d, log = %q, want %d", got, turnLog(t, s), tc.wantEnds)
			}
		})
	}
}

func TestScrollIntoViewNestedAncestorsAlignments(t *testing.T) {
	cases := []struct {
		name   string
		block  string
		inline string
		inner  string
		outer  string
	}{
		{name: "start", block: "start", inline: "start", inner: "150,400", outer: "150,700"},
		{name: "center", block: "center", inline: "center", inner: "100,350", outer: "100,650"},
		{name: "end", block: "end", inline: "end", inner: "50,300", outer: "50,600"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := scrollSession(t, scrollIntoViewNestedPage)
			scrollWrite(t, s, `
				document.getElementById('inner').scrollTo({left: 50, top: 600});
				document.getElementById('outer').scrollTo({left: 20, top: 1000});
			`)
			scrollWrite(t, s, `document.getElementById('target').scrollIntoView({block: '`+tc.block+`', inline: '`+tc.inline+`'});`)
			if got := boxOffsets(t, s, "inner"); got != tc.inner {
				t.Fatalf("inner offsets after scrollIntoView %s/%s = %q, want %q", tc.block, tc.inline, got, tc.inner)
			}
			if got := boxOffsets(t, s, "outer"); got != tc.outer {
				t.Fatalf("outer offsets after scrollIntoView %s/%s = %q, want %q", tc.block, tc.inline, got, tc.outer)
			}
		})
	}
}

func TestWindowScrollClampsToDocumentExtent(t *testing.T) {
	s := scrollSession(t, viewportPage)
	scrollWrite(t, s, `window.scrollTo(10000, 10000);`)
	if got := windowOffsets(t, s); got != "400,1400" {
		t.Fatalf("window offsets after an overshooting scrollTo = %q, want 400,1400", got)
	}
	scrollWrite(t, s, `window.scrollBy(100, 100);`)
	if got := windowOffsets(t, s); got != "400,1400" {
		t.Fatalf("window offsets after an overshooting scrollBy = %q, want 400,1400", got)
	}
	scrollWrite(t, s, `window.scrollTo(0, 0); document.documentElement.scrollTop = 10000; document.documentElement.scrollLeft = 10000;`)
	if got := windowOffsets(t, s); got != "400,1400" {
		t.Fatalf("window offsets after overshooting scrollingElement writes = %q, want 400,1400", got)
	}
	scrollWrite(t, s, `document.scrollingElement.scrollTo({top: 10000, left: 10000});`)
	if got := windowOffsets(t, s); got != "400,1400" {
		t.Fatalf("window offsets after an overshooting scrollingElement scrollTo = %q, want 400,1400", got)
	}
}

func TestWindowSmoothScrollClampsToDocumentExtent(t *testing.T) {
	s := scrollSession(t, viewportPage)
	if _, err := s.EvaluateJS(`
		window.__turnLog = [];
		document.addEventListener('scrollend', function () { window.__turnLog.push('document:scrollend'); });
	`); err != nil {
		t.Fatal(err)
	}
	scrollWrite(t, s, `window.scrollTo({left: 10000, top: 10000, behavior: 'smooth'});`)
	if got := windowOffsets(t, s); got != "0,0" {
		t.Fatalf("window offsets immediately after an overshooting smooth scrollTo = %q, want 0,0", got)
	}
	frames := 0
	for i := 0; i < 40; i++ {
		s.PumpJS(800)
		frames++
		if v := scrollOffsetValue(t, s, `String(window.scrollY)`); v == 1400 {
			break
		}
	}
	if frames < 3 {
		t.Fatalf("frames for the clamped smooth scroll = %d, want at least 3", frames)
	}
	s.PumpJS(800)
	if got := windowOffsets(t, s); got != "400,1400" {
		t.Fatalf("window offsets after the clamped smooth scroll = %q, want 400,1400", got)
	}
	if got := turnLog(t, s); got != "document:scrollend" {
		t.Fatalf("log after the clamped smooth scroll = %q, want one document scrollend", got)
	}
}

func TestScrollBehaviorComputedCascade(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head><style>
html { scroll-behavior: smooth; }
#mid { scroll-behavior: smooth; }
#other { scroll-behavior: auto; }
.inh { scroll-behavior: inherit; }
.ini { scroll-behavior: initial; }
.uns { scroll-behavior: unset; }
</style></head><body style="margin:0">
<div id="mid"><div id="plain"></div><div id="inh" class="inh"></div><div id="ini" class="ini"></div><div id="uns" class="uns"></div></div>
<div id="other"></div>
</body></html>`)
	got := scrollReport(t, s, `
		var cs = function (id) { return getComputedStyle(document.getElementById(id)).scrollBehavior; };
		[
			getComputedStyle(document.documentElement).scrollBehavior,
			getComputedStyle(document.documentElement).getPropertyValue('scroll-behavior'),
			getComputedStyle(document.body).scrollBehavior,
			cs('mid'),
			cs('plain'),
			cs('other'),
			cs('inh'),
			cs('ini'),
			cs('uns')
		].join(',');
	`)
	want := "smooth,smooth,auto,smooth,auto,auto,smooth,auto,auto"
	if got != want {
		t.Fatalf("computed scroll-behavior values = %q, want %q", got, want)
	}
}

func TestCSSScrollBehaviorSmoothAppliesToElementScrollTo(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow:scroll;width:100px;height:100px;scroll-behavior:smooth"><div style="width:200px;height:200px"></div></div>
</body></html>`)
	watchScrollEndTurns(t, s)
	if got := scrollReport(t, s, `getComputedStyle(box).scrollBehavior`); got != "smooth" {
		t.Fatalf("computed scroll-behavior = %q, want smooth", got)
	}
	scrollWrite(t, s, `box.scrollTo({top: 80, left: 40});`)
	if got := boxOffsets(t, s, "box"); got != "0,0" {
		t.Fatalf("box offsets immediately after a plain scrollTo under CSS smooth = %q, want 0,0", got)
	}
	var frames []float64
	for i := 0; i < 20; i++ {
		s.PumpJS(800)
		v := scrollOffsetValue(t, s, `String(box.scrollTop)`)
		frames = append(frames, v)
		if v == 80 {
			break
		}
	}
	if len(frames) < 3 {
		t.Fatalf("frames for the CSS-smooth scrollTo = %d, want at least 3 (%v)", len(frames), frames)
	}
	s.PumpJS(800)
	if got := boxOffsets(t, s, "box"); got != "40,80" {
		t.Fatalf("box offsets after the CSS-smooth scrollTo = %q, want 40,80", got)
	}
	if got := strings.Count(turnLog(t, s), "box:scrollend"); got != 1 {
		t.Fatalf("box scrollend count = %d, log = %q, want 1", got, turnLog(t, s))
	}
	scrollWrite(t, s, `box.scrollTo({top: 0, left: 0, behavior: 'auto'});`)
	if got := boxOffsets(t, s, "box"); got != "40,80" {
		t.Fatalf("box offsets immediately after behavior auto under CSS smooth = %q, want 40,80 (still animating)", got)
	}
	pumpUntilScrollTop(t, s, 0)
	s.PumpJS(800)
	if got := strings.Count(turnLog(t, s), "box:scrollend"); got != 2 {
		t.Fatalf("box scrollend count after behavior auto = %d, log = %q, want 2", got, turnLog(t, s))
	}
	scrollWrite(t, s, `box.scrollTo({top: 80, left: 40, behavior: 'instant'});`)
	if got := boxOffsets(t, s, "box"); got != "40,80" {
		t.Fatalf("box offsets immediately after behavior instant under CSS smooth = %q, want 40,80", got)
	}
}

func pumpUntilScrollTop(t *testing.T, s *engine.Session, want float64) {
	t.Helper()
	for i := 0; i < 40; i++ {
		s.PumpJS(800)
		if v := scrollOffsetValue(t, s, `String(box.scrollTop)`); v == want {
			break
		}
	}
}

func TestCSSScrollBehaviorAutoKeepsElementScrollInstant(t *testing.T) {
	s := scrollSession(t, scrollPage)
	watchScrollEndTurns(t, s)
	if got := scrollReport(t, s, `getComputedStyle(box).scrollBehavior`); got != "auto" {
		t.Fatalf("computed scroll-behavior = %q, want auto", got)
	}
	scrollWrite(t, s, `box.scrollTo({top: 80, left: 40, behavior: 'auto'});`)
	if got := boxOffsets(t, s, "box"); got != "40,80" {
		t.Fatalf("box offsets immediately after behavior auto under CSS auto = %q, want 40,80", got)
	}
	scrollWrite(t, s, `box.scrollTop = 10;`)
	if got := scrollOffsetValue(t, s, `String(box.scrollTop)`); got != 10 {
		t.Fatalf("box scrollTop immediately after a setter under CSS auto = %v, want 10", got)
	}
}

func TestCSSScrollBehaviorSmoothAppliesToScrollTopSetter(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow:scroll;width:100px;height:100px;scroll-behavior:smooth"><div style="width:200px;height:200px"></div></div>
</body></html>`)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `box.scrollTop = 60;`)
	if got := scrollOffsetValue(t, s, `String(box.scrollTop)`); got != 0 {
		t.Fatalf("box scrollTop immediately after a setter under CSS smooth = %v, want 0", got)
	}
	pumpUntilScrollTop(t, s, 60)
	s.PumpJS(800)
	if got := strings.Count(turnLog(t, s), "box:scrollend"); got != 1 {
		t.Fatalf("box scrollend count = %d, log = %q, want 1", got, turnLog(t, s))
	}
	scrollWrite(t, s, `box.style.scrollBehavior = 'auto'; box.scrollTop = 10;`)
	if got := scrollOffsetValue(t, s, `String(box.scrollTop)`); got != 10 {
		t.Fatalf("box scrollTop after switching style.scrollBehavior to auto = %v, want 10", got)
	}
}

func TestCSSScrollBehaviorSmoothAppliesToWindowScrollAndScrollIntoView(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html style="scroll-behavior:smooth"><head></head><body style="margin:0">
<div style="width:1200px;height:1000px"></div>
<div id="target" style="width:100px;height:100px"></div>
<div style="width:1200px;height:1000px"></div>
</body></html>`)
	if _, err := s.EvaluateJS(`
		window.__turnLog = [];
		document.addEventListener('scrollend', function () { window.__turnLog.push('document:scrollend'); });
	`); err != nil {
		t.Fatal(err)
	}
	if got := scrollReport(t, s, `getComputedStyle(document.documentElement).getPropertyValue('scroll-behavior')`); got != "smooth" {
		t.Fatalf("computed root scroll-behavior = %q, want smooth", got)
	}
	scrollWrite(t, s, `window.scrollTo(0, 500);`)
	if got := scrollOffsetValue(t, s, `String(window.scrollY)`); got != 0 {
		t.Fatalf("window scrollY immediately after a numeric scrollTo under CSS smooth = %v, want 0", got)
	}
	pumpUntilWindowScrollY(t, s, 500)
	s.PumpJS(800)
	if got := turnLog(t, s); got != "document:scrollend" {
		t.Fatalf("log after the CSS-smooth window scroll = %q, want one document scrollend", got)
	}
	scrollWrite(t, s, `document.getElementById('target').scrollIntoView({block: 'start', behavior: 'instant'});`)
	if got := scrollOffsetValue(t, s, `String(window.scrollY)`); got != 1000 {
		t.Fatalf("window scrollY immediately after instant scrollIntoView under CSS smooth = %v, want 1000", got)
	}
	scrollWrite(t, s, `window.scrollTo({top: 0});`)
	if got := scrollOffsetValue(t, s, `String(window.scrollY)`); got != 1000 {
		t.Fatalf("window scrollY immediately after a plain scrollTo under CSS smooth = %v, want 1000 (still animating)", got)
	}
	pumpUntilWindowScrollY(t, s, 0)
	s.PumpJS(800)
	s.PumpJS(800)
	if got := strings.Count(turnLog(t, s), "document:scrollend"); got != 2 {
		t.Fatalf("document scrollend count = %d, log = %q, want 2 (the instant jump and the following smooth scroll share one turn)", got, turnLog(t, s))
	}
}

func TestCSSScrollBehaviorSmoothAppliesToAncestorScrollIntoView(t *testing.T) {
	s := scrollSession(t, `<!doctype html><html><head></head><body style="margin:0">
<div id="box" style="overflow:scroll;width:200px;height:200px;scroll-behavior:smooth">
<div style="width:600px;height:500px"></div>
<div id="target" style="margin-left:150px;width:100px;height:100px"></div>
<div style="width:600px;height:500px"></div>
</div>
</body></html>`)
	watchScrollEndTurns(t, s)
	scrollWrite(t, s, `document.getElementById('target').scrollIntoView({block: 'start', inline: 'start'});`)
	if got := boxOffsets(t, s, "box"); got != "0,0" {
		t.Fatalf("box offsets immediately after scrollIntoView under CSS smooth = %q, want 0,0", got)
	}
	for i := 0; i < 40; i++ {
		s.PumpJS(800)
		if v := scrollOffsetValue(t, s, `String(box.scrollTop)`); v == 500 {
			break
		}
	}
	pumpUntilScrollTop(t, s, 500)
	s.PumpJS(800)
	if got := boxOffsets(t, s, "box"); got != "150,500" {
		t.Fatalf("box offsets after the CSS-smooth scrollIntoView = %q, want 150,500", got)
	}
	if got := strings.Count(turnLog(t, s), "box:scrollend"); got != 1 {
		t.Fatalf("box scrollend count = %d, log = %q, want 1", got, turnLog(t, s))
	}
}

func TestFragmentNavigationHonorsCSSScrollBehavior(t *testing.T) {
	s, _ := newJSSession(t, `<!doctype html><html style="scroll-behavior:smooth"><head></head><body style="margin:0">
<div style="height:2000px"></div>
<div id="target" style="height:100px">target</div>
</body></html>`)
	scrollWrite(t, s, `window.location.hash = '#target';`)
	if got := scrollOffsetValue(t, s, `String(window.scrollY)`); got != 0 {
		t.Fatalf("window scrollY immediately after fragment navigation under CSS smooth = %v, want 0", got)
	}
	pumpUntilWindowScrollY(t, s, 1500)
	if got := scrollOffsetValue(t, s, `String(window.scrollY)`); got != 1500 {
		t.Fatalf("window scrollY after smooth fragment navigation = %v, want clamped 1500", got)
	}
}
