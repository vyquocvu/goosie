package main

import (
	"slices"
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/platform"
	"github.com/vyquocvu/goosie/internal/surface"
)

type keyEventLog struct {
	entries  []string
	downKeys []string
	repeats  []bool
	metas    []bool
	ctrls    []bool
	shifts   []bool
	prevent  func(kb *dom.KeyboardEvent) bool
}

func (l *keyEventLog) attach(node *dom.Node) {
	dom.AddEventListener(node, "keydown", func(e *dom.Event) {
		l.entries = append(l.entries, "keydown")
		kb := e.AsKeyboard()
		if kb == nil {
			return
		}
		l.downKeys = append(l.downKeys, kb.Key)
		l.repeats = append(l.repeats, kb.Repeat)
		l.metas = append(l.metas, kb.MetaKey)
		l.ctrls = append(l.ctrls, kb.CtrlKey)
		l.shifts = append(l.shifts, kb.ShiftKey)
		if l.prevent != nil && l.prevent(kb) {
			e.PreventDefault()
		}
	}, false)
	dom.AddEventListener(node, "beforeinput", func(*dom.Event) {
		l.entries = append(l.entries, "beforeinput")
	}, false)
	dom.AddEventListener(node, "input", func(*dom.Event) {
		l.entries = append(l.entries, "input")
	}, false)
	dom.AddEventListener(node, "keyup", func(*dom.Event) {
		l.entries = append(l.entries, "keyup")
	}, false)
}

func assertKeyLog(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("event log = %v, want %v", got, want)
	}
}

func dispatchKeyPath(t *testing.T, html string, focusID string, opts ...engine.Option) (*framePath, *engine.Session) {
	t.Helper()
	f := newNavTestPath(t)
	f.config = config{width: 800, height: 600, dpr: 1}
	sess, err := engine.NewSession(html, nil, 800, opts...)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	t.Cleanup(func() { sess.Close() })
	tab := f.tabMgr.Active()
	tab.SetURL("https://keyboard.example.test/")
	tab.SetSession(sess)
	if focusID != "" {
		node := sess.Doc.ElementByID(focusID)
		if node == nil || !sess.FocusNode(node) {
			t.Fatalf("could not focus #%s", focusID)
		}
	}
	return f, sess
}

func TestContentKeyPreventedKeydownBlocksInputEdit(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value=""></body></html>`, "inp")
	node := sess.Doc.ElementByID("inp")
	log := &keyEventLog{prevent: func(kb *dom.KeyboardEvent) bool { return kb.Key == "a" }}
	log.attach(node)

	if !f.contentKey('a', 0) {
		t.Fatal("prevented keydown press was not consumed")
	}
	if got := sess.FocusedText(); got != "" {
		t.Fatalf("input value after prevented keydown = %q, want empty", got)
	}
	assertKeyLog(t, log.entries, "keydown")

	if !f.releaseContentKey('a', 0) {
		t.Fatal("release after prevented keydown was not consumed")
	}
	assertKeyLog(t, log.entries, "keydown", "keyup")
	if got := sess.FocusedText(); got != "" {
		t.Fatalf("input value after release = %q, want empty", got)
	}
}

func TestContentKeyUnpreventedKeydownPrecedesInputEvents(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value=""></body></html>`, "inp")
	node := sess.Doc.ElementByID("inp")
	log := &keyEventLog{}
	log.attach(node)

	if !f.contentKey('a', 0) {
		t.Fatal("unprevented keydown press was not consumed")
	}
	if got := sess.FocusedText(); got != "a" {
		t.Fatalf("input value = %q, want a", got)
	}
	assertKeyLog(t, log.entries, "keydown", "beforeinput", "input")

	if !f.releaseContentKey('a', 0) {
		t.Fatal("release was not consumed")
	}
	assertKeyLog(t, log.entries, "keydown", "beforeinput", "input", "keyup")
}

func TestContentKeyTextareaEnterPreventedAndUnprevented(t *testing.T) {
	html := `<html><body><textarea id="memo">line</textarea></body></html>`

	f, sess := dispatchKeyPath(t, html, "memo")
	log := &keyEventLog{prevent: func(kb *dom.KeyboardEvent) bool { return kb.Key == "Enter" }}
	log.attach(sess.Doc.ElementByID("memo"))
	if !f.contentKey('\r', 0) {
		t.Fatal("prevented Enter press was not consumed")
	}
	if got := sess.FocusedText(); got != "line" {
		t.Fatalf("textarea after prevented Enter = %q, want line", got)
	}
	assertKeyLog(t, log.entries, "keydown")
	if !f.releaseContentKey('\r', 0) {
		t.Fatal("Enter release was not consumed")
	}
	assertKeyLog(t, log.entries, "keydown", "keyup")

	f2, sess2 := dispatchKeyPath(t, html, "memo")
	if !f2.contentKey('\r', 0) {
		t.Fatal("unprevented Enter press was not consumed")
	}
	if got := sess2.FocusedText(); got != "line\n" {
		t.Fatalf("textarea after Enter = %q, want line newline", got)
	}
	if !f2.releaseContentKey('\r', 0) {
		t.Fatal("unprevented Enter release was not consumed")
	}
}

func TestContentKeyPreventedEnterBlocksContentEditableNewline(t *testing.T) {
	rt, err := js.New(js.Options{Timeout: 5000000000, URL: "https://keyboard.example.test/"})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	t.Cleanup(func() { rt.Close() })
	html := `<html><body><div id="ed" contenteditable="true">hello</div></body></html>`
	f, sess := dispatchKeyPath(t, html, "ed", engine.WithJS(rt))
	node := sess.Doc.ElementByID("ed")
	log := &keyEventLog{prevent: func(kb *dom.KeyboardEvent) bool { return kb.Key == "Enter" }}
	log.attach(node)

	if !f.contentKey('\r', 0) {
		t.Fatal("prevented Enter press was not consumed")
	}
	if got := node.TextContent(); got != "hello" {
		t.Fatalf("contenteditable after prevented Enter = %q, want hello", got)
	}
	assertKeyLog(t, log.entries, "keydown")
	if !f.releaseContentKey('\r', 0) {
		t.Fatal("Enter release was not consumed")
	}
	assertKeyLog(t, log.entries, "keydown", "keyup")
}

func TestContentKeyKeydownReachesDocumentWithoutFocus(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><p>body text</p></body></html>`, "")
	if sess.Focused() != nil {
		t.Fatal("setup unexpectedly focused an element")
	}
	log := &keyEventLog{}
	log.attach(&sess.Doc.Node)

	if f.contentKey('k', 0) {
		t.Fatal("unfocused letter press claimed a default action")
	}
	if !slices.Equal(log.downKeys, []string{"k"}) {
		t.Fatalf("document keydown keys = %v, want [k]", log.downKeys)
	}
	if !f.releaseContentKey('k', 0) {
		t.Fatal("release of dispatched key was not consumed")
	}
	assertKeyLog(t, log.entries, "keydown", "keyup")
}

func TestContentKeyPreventedSpaceDoesNotScrollBody(t *testing.T) {
	f := tallNavTestPath(t)
	tab := f.tabMgr.Active()
	sess, err := engine.NewSession("<html><body>long page</body></html>", nil, 256)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	tab.SetSession(sess)
	log := &keyEventLog{prevent: func(kb *dom.KeyboardEvent) bool { return kb.Key == " " }}
	log.attach(sess.Doc.Body)

	if !f.contentKey(' ', 0) {
		t.Fatal("prevented Space press was not consumed")
	}
	if got := f.sched.Viewport().Offset.Y; got != 0 {
		t.Fatalf("scroll offset after prevented Space = %d, want 0", got)
	}
	assertKeyLog(t, log.entries, "keydown")
	if !f.releaseContentKey(' ', 0) {
		t.Fatal("Space release was not consumed")
	}

	f2 := tallNavTestPath(t)
	tab2 := f2.tabMgr.Active()
	sess2, err := engine.NewSession("<html><body>long page</body></html>", nil, 256)
	if err != nil {
		t.Fatal(err)
	}
	defer sess2.Close()
	tab2.SetSession(sess2)
	if !f2.contentKey(' ', 0) {
		t.Fatal("unprevented Space press was not consumed")
	}
	if got, want := f2.sched.Viewport().Offset.Y, int32(230); got != want {
		t.Fatalf("scroll offset after Space = %d, want %d", got, want)
	}
}

func TestContentKeyPreventedCmdVDoesNotPaste(t *testing.T) {
	cb := platform.NewClipboard()
	if cb == nil {
		t.Skip("platform clipboard unavailable in test environment")
	}
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value="start:"></body></html>`, "inp")
	node := sess.Doc.ElementByID("inp")
	log := &keyEventLog{prevent: func(kb *dom.KeyboardEvent) bool { return kb.MetaKey && kb.Key == "v" }}
	log.attach(node)
	cb.Write("clipdata")

	if !f.contentKey('v', surface.ModCommand) {
		t.Fatal("prevented Cmd+V press was not consumed")
	}
	if got := sess.FocusedText(); got != "start:" {
		t.Fatalf("input value after prevented Cmd+V = %q, want start:", got)
	}
	if !slices.Equal(log.metas, []bool{true}) {
		t.Fatalf("keydown meta flags = %v, want [true]", log.metas)
	}
	if !f.releaseContentKey('v', surface.ModCommand) {
		t.Fatal("Cmd+V release was not consumed")
	}
	assertKeyLog(t, log.entries, "keydown", "keyup")
}

func TestContentKeyPreventedArrowLeavesCaret(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value="abcd"></body></html>`, "inp")
	node := sess.Doc.ElementByID("inp")
	log := &keyEventLog{prevent: func(kb *dom.KeyboardEvent) bool { return kb.Key == "ArrowLeft" }}
	log.attach(node)

	if !f.contentKey(0xF705, 0) {
		t.Fatal("End press was not consumed")
	}
	if !f.releaseContentKey(0xF705, 0) {
		t.Fatal("End release was not consumed")
	}
	if !f.contentKey(0xF702, 0) {
		t.Fatal("prevented ArrowLeft press was not consumed")
	}
	if !f.releaseContentKey(0xF702, 0) {
		t.Fatal("ArrowLeft release was not consumed")
	}
	if !f.contentKey('x', 0) {
		t.Fatal("x press was not consumed")
	}
	if got := sess.FocusedText(); got != "abcdx" {
		t.Fatalf("input value = %q, want abcdx with caret unmoved by prevented ArrowLeft", got)
	}
	if !slices.Equal(log.downKeys, []string{"End", "ArrowLeft", "x"}) {
		t.Fatalf("keydown keys = %v, want [End ArrowLeft x]", log.downKeys)
	}
}

func TestContentKeySecondPressWithoutReleaseRepeats(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value=""></body></html>`, "inp")
	log := &keyEventLog{}
	log.attach(sess.Doc.ElementByID("inp"))

	if !f.contentKey('a', 0) {
		t.Fatal("first press was not consumed")
	}
	if !f.contentKey('a', 0) {
		t.Fatal("second press was not consumed")
	}
	if !slices.Equal(log.repeats, []bool{false, true}) {
		t.Fatalf("keydown repeat flags = %v, want [false true]", log.repeats)
	}
	if got := sess.FocusedText(); got != "aa" {
		t.Fatalf("input value = %q, want aa", got)
	}
	if !f.releaseContentKey('a', 0) {
		t.Fatal("release was not consumed")
	}
	assertKeyLog(t, log.entries, "keydown", "beforeinput", "input", "keydown", "beforeinput", "input", "keyup")
}

func TestContentKeyReleaseWithoutPressFiresNoKeyUp(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value=""></body></html>`, "inp")
	log := &keyEventLog{}
	log.attach(sess.Doc.ElementByID("inp"))

	if f.releaseContentKey('x', 0) {
		t.Fatal("release without a press was consumed")
	}
	assertKeyLog(t, log.entries)
}

func TestContentKeyEnterDuringCompositionDoesNotSubmit(t *testing.T) {
	html := `<html><body><form id="form" action="/results" method="GET"><input id="q" name="q" value="hi"></form></body></html>`
	f, sess := dispatchKeyPath(t, html, "q")
	if !sess.SetMarked("ab") {
		t.Fatal("SetMarked did not start a composition")
	}
	if !sess.Composing() {
		t.Fatal("session does not report composing after SetMarked")
	}
	log := &keyEventLog{}
	log.attach(sess.Doc.ElementByID("q"))

	if !f.contentKey('\r', 0) {
		t.Fatal("Enter press during composition was not consumed")
	}
	if !slices.Equal(log.downKeys, []string{"Enter"}) {
		t.Fatalf("keydown keys during composition = %v, want [Enter]", log.downKeys)
	}
	if sub, ok := sess.PopSubmittedForm(); ok {
		t.Fatalf("Enter during composition submitted %+v", sub)
	}
	if got := sess.Marked(); got != "ab" {
		t.Fatalf("marked text after gated Enter = %q, want ab", got)
	}
	if !f.releaseContentKey('\r', 0) {
		t.Fatal("Enter release during composition was not consumed")
	}
	if sub, ok := sess.PopSubmittedForm(); ok {
		t.Fatalf("Enter release during composition submitted %+v", sub)
	}
}

func TestContentKeyPreventedButtonEnterDoesNotClick(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><button id="go">Go</button></body></html>`, "go")
	button := sess.Doc.ElementByID("go")
	clicks := 0
	dom.AddEventListener(button, "click", func(*dom.Event) { clicks++ }, false)
	log := &keyEventLog{prevent: func(*dom.KeyboardEvent) bool { return true }}
	log.attach(button)

	if !f.contentKey('\r', 0) {
		t.Fatal("prevented Enter press was not consumed")
	}
	if css.IsActive(button) {
		t.Fatal("button stayed :active after a prevented Enter")
	}
	if clicks != 0 {
		t.Fatalf("clicks after prevented Enter press = %d, want 0", clicks)
	}
	if !f.releaseContentKey('\r', 0) {
		t.Fatal("prevented Enter release was not consumed")
	}
	if clicks != 0 {
		t.Fatalf("clicks after prevented Enter release = %d, want 0", clicks)
	}
	assertKeyLog(t, log.entries, "keydown", "keyup")
}

func TestContentKeyDivTabIndexReceivesKeydown(t *testing.T) {
	html := `<html><body><div id="box" tabindex="0">box</div></body></html>`

	f, sess := dispatchKeyPath(t, html, "box")
	log := &keyEventLog{prevent: func(kb *dom.KeyboardEvent) bool { return kb.Key == "k" }}
	log.attach(sess.Doc.ElementByID("box"))
	if !f.contentKey('k', 0) {
		t.Fatal("prevented keydown on tabindex div was not consumed")
	}
	if !slices.Equal(log.downKeys, []string{"k"}) {
		t.Fatalf("div keydown keys = %v, want [k]", log.downKeys)
	}
	if !f.releaseContentKey('k', 0) {
		t.Fatal("div key release was not consumed")
	}
	assertKeyLog(t, log.entries, "keydown", "keyup")

	f2, sess2 := dispatchKeyPath(t, html, "box")
	log2 := &keyEventLog{}
	log2.attach(sess2.Doc.ElementByID("box"))
	if !f2.contentKey('k', 0) {
		t.Fatal("unprevented keydown on tabindex div was not consumed")
	}
	if !slices.Equal(log2.downKeys, []string{"k"}) {
		t.Fatalf("unprevented div keydown keys = %v, want [k]", log2.downKeys)
	}
	if !f2.releaseContentKey('k', 0) {
		t.Fatal("unprevented div key release was not consumed")
	}
}

func TestContentKeySelectArrowPreventedAndUnprevented(t *testing.T) {
	html := `<html><body><select id="sel"><option value="1">one</option><option value="2">two</option></select></body></html>`

	f, sess := dispatchKeyPath(t, html, "sel")
	log := &keyEventLog{prevent: func(kb *dom.KeyboardEvent) bool { return kb.Key == "ArrowDown" }}
	log.attach(sess.Doc.ElementByID("sel"))
	if !f.contentKey(0xF701, 0) {
		t.Fatal("prevented ArrowDown press was not consumed")
	}
	if got := sess.FocusedSelectValue(); got != "1" {
		t.Fatalf("select value after prevented ArrowDown = %q, want 1", got)
	}
	if !f.releaseContentKey(0xF701, 0) {
		t.Fatal("ArrowDown release was not consumed")
	}

	f2, sess2 := dispatchKeyPath(t, html, "sel")
	if !f2.contentKey(0xF701, 0) {
		t.Fatal("unprevented ArrowDown press was not consumed")
	}
	if got := sess2.FocusedSelectValue(); got != "2" {
		t.Fatalf("select value after ArrowDown = %q, want 2", got)
	}
	if !f2.releaseContentKey(0xF701, 0) {
		t.Fatal("unprevented ArrowDown release was not consumed")
	}
}

func TestContentKeyRangeArrowStepsOnceAndPreventedKeepsValue(t *testing.T) {
	html := `<html><body><input id="range" type="range" min="0" max="100" step="10" value="20"></body></html>`

	f, sess := dispatchKeyPath(t, html, "range")
	node := sess.Doc.ElementByID("range")
	if !f.contentKey(0xF703, 0) {
		t.Fatal("ArrowRight press was not consumed")
	}
	if got := node.InputControlValue(); got != "30" {
		t.Fatalf("range value after one ArrowRight = %q, want 30", got)
	}
	if !f.releaseContentKey(0xF703, 0) {
		t.Fatal("ArrowRight release was not consumed")
	}

	f2, sess2 := dispatchKeyPath(t, html, "range")
	node2 := sess2.Doc.ElementByID("range")
	log := &keyEventLog{prevent: func(kb *dom.KeyboardEvent) bool { return kb.Key == "ArrowRight" }}
	log.attach(node2)
	if !f2.contentKey(0xF703, 0) {
		t.Fatal("prevented ArrowRight press was not consumed")
	}
	if got := node2.InputControlValue(); got != "20" {
		t.Fatalf("range value after prevented ArrowRight = %q, want 20", got)
	}
	if !f2.releaseContentKey(0xF703, 0) {
		t.Fatal("prevented ArrowRight release was not consumed")
	}
}

func TestContentKeyDispatchesRealModifierFlags(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value="text"></body></html>`, "inp")
	log := &keyEventLog{}
	log.attach(sess.Doc.ElementByID("inp"))

	f.contentKey('c', surface.ModControl)
	if !slices.Equal(log.ctrls, []bool{true}) || !slices.Equal(log.metas, []bool{false}) {
		t.Fatalf("ctrl press flags ctrl=%v meta=%v, want [true]/[false]", log.ctrls, log.metas)
	}
	if !f.releaseContentKey('c', surface.ModControl) {
		t.Fatal("ctrl release was not consumed")
	}
	if !f.contentKey('a', surface.ModCommand) {
		t.Fatal("meta press was not consumed")
	}
	if !slices.Equal(log.metas, []bool{false, true}) {
		t.Fatalf("meta flags = %v, want [false true]", log.metas)
	}
	if !f.releaseContentKey('a', surface.ModCommand) {
		t.Fatal("meta release was not consumed")
	}
	assertKeyLog(t, log.entries, "keydown", "keyup", "keydown", "keyup")
}
