package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/surface"
)

func auxContentEvent(cw *chromeWindow, action surface.PointerAction, button surface.Button, x, y int32) surface.Event {
	return surface.Event{
		Kind:   surface.EvPointer,
		Action: action,
		Button: button,
		Pos:    frame.Point{X: x, Y: y + cw.chromeHeight()},
	}
}

func TestInterceptRightPressPreventedSuppressesHostMenu(t *testing.T) {
	cw := &chromeWindow{scale: 1, events: make(chan surface.Event, 8)}
	var gotX, gotY int32
	cw.onRightPress = func(x, y int32) bool { gotX, gotY = x, y; return true }
	menuOpened := false
	cw.onContextMenu = func(contentX, contentY, winX, winY int32) { menuOpened = true }
	press := auxContentEvent(cw, surface.PointerPress, surface.ButtonRight, 40, 12)
	if !cw.intercept(press) {
		t.Fatal("right press not consumed")
	}
	if gotX != 40 || gotY != 12 {
		t.Fatalf("right press at (%d,%d), want (40,12)", gotX, gotY)
	}
	if menuOpened {
		t.Fatal("host menu opened despite contextmenu preventDefault")
	}
	released := false
	cw.onRightRelease = func(x, y int32) bool { released = true; return true }
	release := auxContentEvent(cw, surface.PointerRelease, surface.ButtonRight, 40, 12)
	if !cw.intercept(release) || !released {
		t.Fatalf("right release consumed=%v handler called=%v, want both true", cw.intercept(release), released)
	}
}

func TestInterceptRightPressUnpreventedOpensHostMenu(t *testing.T) {
	cw := &chromeWindow{scale: 1, events: make(chan surface.Event, 8)}
	cw.onRightPress = func(x, y int32) bool { return false }
	menuOpened := false
	cw.onContextMenu = func(contentX, contentY, winX, winY int32) { menuOpened = true }
	press := auxContentEvent(cw, surface.PointerPress, surface.ButtonRight, 10, 5)
	if !cw.intercept(press) {
		t.Fatal("right press not consumed")
	}
	if !menuOpened {
		t.Fatal("host menu not opened for unprevented contextmenu")
	}
}

func TestInterceptMiddlePressAndReleaseRouteToHandlers(t *testing.T) {
	cw := &chromeWindow{scale: 1, events: make(chan surface.Event, 8)}
	var pressAt, releaseAt [2]int32
	cw.onMiddlePress = func(x, y int32) bool { pressAt = [2]int32{x, y}; return true }
	cw.onMiddleRelease = func(x, y int32) bool { releaseAt = [2]int32{x, y}; return true }
	dragSeen := false
	cw.onDragSelect = func(a surface.PointerAction, x, y int32) bool { dragSeen = true; return true }
	press := auxContentEvent(cw, surface.PointerPress, surface.ButtonMiddle, 33, 7)
	if !cw.intercept(press) {
		t.Fatal("middle press not consumed")
	}
	if pressAt != [2]int32{33, 7} {
		t.Fatalf("middle press at %v, want [33 7]", pressAt)
	}
	release := auxContentEvent(cw, surface.PointerRelease, surface.ButtonMiddle, 33, 7)
	if !cw.intercept(release) {
		t.Fatal("middle release not consumed")
	}
	if releaseAt != [2]int32{33, 7} {
		t.Fatalf("middle release at %v, want [33 7]", releaseAt)
	}
	if dragSeen {
		t.Fatal("middle press or release reached drag select")
	}
}

func recordAuxEvents(node *dom.Node, events *[]string) {
	for _, typ := range []string{"pointerdown", "mousedown", "contextmenu", "pointerup", "mouseup", "auxclick", "click"} {
		typ := typ
		dom.AddEventListener(node, typ, func(e *dom.Event) {
			button := -99
			buttons := -99
			if me := e.AsMouse(); me != nil {
				button = me.Button
				buttons = me.Buttons
			}
			*events = append(*events, fmt.Sprintf("%s:%d:%d", typ, button, buttons))
		}, false)
	}
}

func TestRightPressDispatchesToPageAndMenuDecision(t *testing.T) {
	run := func(t *testing.T, prevent bool) ([]string, bool) {
		t.Helper()
		f, sess := newPointerDragFrame(t, `<html><body style="margin:0">
			<div id="target" style="position:absolute;left:10px;top:10px;width:120px;height:60px">x</div>
		</body></html>`)
		node := sess.Doc.ElementByID("target")
		if node == nil {
			t.Fatal("target missing")
		}
		var events []string
		recordAuxEvents(node, &events)
		if prevent {
			dom.AddEventListener(node, "contextmenu", func(e *dom.Event) { e.PreventDefault() }, false)
		}
		menuOpened := false
		cw := &chromeWindow{
			scale:          1,
			events:         make(chan surface.Event, 8),
			onRightPress:   f.rightPress,
			onRightRelease: f.rightRelease,
			onContextMenu:  func(contentX, contentY, winX, winY int32) { menuOpened = true },
		}
		x, y := pointerDragPoint(t, sess, "target")
		if !cw.intercept(auxContentEvent(cw, surface.PointerPress, surface.ButtonRight, x, y)) {
			t.Fatal("right press not consumed")
		}
		downEvents := append([]string(nil), events...)
		if !cw.intercept(auxContentEvent(cw, surface.PointerRelease, surface.ButtonRight, x, y)) {
			t.Fatal("right release not consumed")
		}
		if len(downEvents) != 3 {
			t.Fatalf("events at press = %v, want pointerdown mousedown contextmenu", downEvents)
		}
		return events, menuOpened
	}

	events, menuOpened := run(t, true)
	want := []string{"pointerdown:2:2", "mousedown:2:2", "contextmenu:2:2", "pointerup:2:0", "mouseup:2:0", "auxclick:2:0"}
	if fmt.Sprint(events) != fmt.Sprint(want) {
		t.Fatalf("prevented right sequence = %v, want %v", events, want)
	}
	if menuOpened {
		t.Fatal("host menu opened despite page preventDefault")
	}

	events, menuOpened = run(t, false)
	if fmt.Sprint(events) != fmt.Sprint(want) {
		t.Fatalf("unprevented right sequence = %v, want %v", events, want)
	}
	if !menuOpened {
		t.Fatal("host menu not opened for unprevented contextmenu")
	}
}

func TestMiddleReleaseOpensLinkInNewTab(t *testing.T) {
	run := func(t *testing.T, preventAuxclick bool) int {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`<html><body>target</body></html>`))
		}))
		t.Cleanup(server.Close)
		f := newNavTestPath(t)
		f.config = config{width: 800, height: 600, dpr: 1}
		f.client = net.DefaultClient()
		sess, err := engine.NewSession(`<html><body style="margin:0">
			<a id="lnk" href="`+server.URL+`/target" style="position:absolute;left:10px;top:10px;width:160px;height:40px;display:block">link</a>
		</body></html>`, nil, 800, engine.WithViewportH(600))
		if err != nil {
			t.Fatalf("NewSession: %v", err)
		}
		tab := f.tabMgr.Active()
		tab.SetSession(sess)
		t.Cleanup(func() {
			for _, tb := range f.tabMgr.Tabs() {
				releaseTabState(tb)
			}
		})
		if preventAuxclick {
			link := sess.Doc.ElementByID("lnk")
			if link == nil {
				t.Fatal("link missing")
			}
			dom.AddEventListener(link, "auxclick", func(e *dom.Event) { e.PreventDefault() }, false)
		}
		x, y := pointerDragPoint(t, sess, "lnk")
		if !f.middlePress(x, y) {
			t.Fatal("middle press not handled")
		}
		if !f.middleRelease(x, y) {
			t.Fatal("middle release not handled")
		}
		return f.tabMgr.Count()
	}

	if got := run(t, false); got != 2 {
		t.Fatalf("tab count after middle click on link = %d, want 2", got)
	}
	if got := run(t, true); got != 1 {
		t.Fatalf("tab count after prevented auxclick = %d, want 1", got)
	}
}
