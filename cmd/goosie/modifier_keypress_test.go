package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/surface"
)

type lat5KeyLog struct {
	entries      []string
	pressCodes   []int
	preventDown  func(kb *dom.KeyboardEvent) bool
	preventPress func(kb *dom.KeyboardEvent) bool
}

func (l *lat5KeyLog) attach(node *dom.Node) {
	dom.AddEventListener(node, "keydown", func(e *dom.Event) {
		kb := e.AsKeyboard()
		if kb == nil {
			return
		}
		l.entries = append(l.entries, fmt.Sprintf("keydown:%s:%s:%d:%t:%t:%t:%t:%t", kb.Key, kb.Code, kb.Location, kb.Repeat, kb.ShiftKey, kb.CtrlKey, kb.AltKey, kb.MetaKey))
		if l.preventDown != nil && l.preventDown(kb) {
			e.PreventDefault()
		}
	}, false)
	dom.AddEventListener(node, "keypress", func(e *dom.Event) {
		kb := e.AsKeyboard()
		if kb == nil {
			return
		}
		l.entries = append(l.entries, fmt.Sprintf("keypress:%s:%s:%d:%d:%t", kb.Key, kb.Code, kb.Location, kb.CharCode, kb.Repeat))
		l.pressCodes = append(l.pressCodes, kb.CharCode)
		if l.preventPress != nil && l.preventPress(kb) {
			e.PreventDefault()
		}
	}, false)
	for _, name := range []string{"beforeinput", "input", "keyup"} {
		eventName := name
		dom.AddEventListener(node, eventName, func(e *dom.Event) {
			if eventName == "keyup" {
				kb := e.AsKeyboard()
				if kb != nil {
					l.entries = append(l.entries, fmt.Sprintf("keyup:%s:%s:%d", kb.Key, kb.Code, kb.Location))
					return
				}
			}
			l.entries = append(l.entries, eventName)
		}, false)
	}
}

func lat5HasPrefix(entries []string, prefix string) bool {
	for _, entry := range entries {
		if strings.HasPrefix(entry, prefix) {
			return true
		}
	}
	return false
}

func TestModifierOnlyKeydownFromKeyCode(t *testing.T) {
	for _, tc := range []struct {
		keyCode     uint16
		pressMods   surface.KeyMod
		releaseMods surface.KeyMod
		wantDown    string
		wantUp      string
	}{
		{56, surface.ModShift, 0, "keydown:Shift:ShiftLeft:1:false:true:false:false:false", "keyup:Shift:ShiftLeft:1"},
		{60, surface.ModShift, 0, "keydown:Shift:ShiftRight:2:false:true:false:false:false", "keyup:Shift:ShiftRight:2"},
		{59, surface.ModControl, 0, "keydown:Control:ControlLeft:1:false:false:true:false:false", "keyup:Control:ControlLeft:1"},
		{62, surface.ModControl, 0, "keydown:Control:ControlRight:2:false:false:true:false:false", "keyup:Control:ControlRight:2"},
		{58, surface.ModOption, 0, "keydown:Alt:AltLeft:1:false:false:false:true:false", "keyup:Alt:AltLeft:1"},
		{61, surface.ModOption, 0, "keydown:Alt:AltRight:2:false:false:false:true:false", "keyup:Alt:AltRight:2"},
		{55, surface.ModCommand, 0, "keydown:Meta:MetaLeft:1:false:false:false:false:true", "keyup:Meta:MetaLeft:1"},
		{54, surface.ModCommand, 0, "keydown:Meta:MetaRight:2:false:false:false:false:true", "keyup:Meta:MetaRight:2"},
	} {
		f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value="x"></body></html>`, "inp")
		log := &lat5KeyLog{}
		log.attach(sess.Doc.ElementByID("inp"))

		press := surface.Event{Kind: surface.EvKey, KeyCode: tc.keyCode, Mods: tc.pressMods}
		if !f.contentKeyAction(press) {
			t.Fatalf("keyCode %d press not consumed", tc.keyCode)
		}
		if !f.contentKeyAction(press) {
			t.Fatalf("keyCode %d repeat press not consumed", tc.keyCode)
		}
		release := surface.Event{Kind: surface.EvKey, KeyCode: tc.keyCode, KeyAction: surface.KeyRelease, Mods: tc.releaseMods}
		if !f.contentKeyAction(release) {
			t.Fatalf("keyCode %d release not consumed", tc.keyCode)
		}
		if f.contentKeyAction(release) {
			t.Fatalf("keyCode %d second release consumed without a press", tc.keyCode)
		}
		if len(log.entries) != 3 {
			t.Fatalf("keyCode %d entries = %v, want keydown, repeat keydown, keyup", tc.keyCode, log.entries)
		}
		if log.entries[0] != tc.wantDown {
			t.Fatalf("keyCode %d first entry = %q, want %q", tc.keyCode, log.entries[0], tc.wantDown)
		}
		if !strings.Contains(log.entries[1], ":true:") {
			t.Fatalf("keyCode %d repeat entry = %q, want repeat=true", tc.keyCode, log.entries[1])
		}
		if log.entries[2] != tc.wantUp {
			t.Fatalf("keyCode %d release entry = %q, want %q", tc.keyCode, log.entries[2], tc.wantUp)
		}
		if got := sess.FocusedText(); got != "x" {
			t.Fatalf("keyCode %d value = %q, want unchanged x", tc.keyCode, got)
		}
		if lat5HasPrefix(log.entries, "keypress") || lat5HasPrefix(log.entries, "beforeinput") || lat5HasPrefix(log.entries, "input") {
			t.Fatalf("keyCode %d entries = %v, modifier-only must not run text defaults", tc.keyCode, log.entries)
		}
	}
}

func TestModifierOnlyReleaseWithoutPressIsInert(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value=""></body></html>`, "inp")
	log := &lat5KeyLog{}
	log.attach(sess.Doc.ElementByID("inp"))
	if f.contentKeyAction(surface.Event{Kind: surface.EvKey, KeyCode: 56, KeyAction: surface.KeyRelease}) {
		t.Fatal("ShiftLeft release without press was consumed")
	}
	if len(log.entries) != 0 {
		t.Fatalf("entries = %v, want none", log.entries)
	}
}

func TestKeypressPrintablePrecedesInputEvents(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value=""></body></html>`, "inp")
	log := &lat5KeyLog{}
	log.attach(sess.Doc.ElementByID("inp"))

	if !f.contentKey('a', 0) {
		t.Fatal("printable press not consumed")
	}
	assertLat5Log(t, log.entries, "keydown:a:KeyA:0:false:false:false:false:false", "keypress:a:KeyA:0:97:false", "beforeinput", "input")
	if got := sess.FocusedText(); got != "a" {
		t.Fatalf("value = %q, want a", got)
	}
	if !f.contentKey('a', 0) {
		t.Fatal("repeat press not consumed")
	}
	if len(log.pressCodes) != 2 || log.pressCodes[1] != 97 {
		t.Fatalf("press char codes = %v, want [97 97]", log.pressCodes)
	}
	if last := log.entries[len(log.entries)-4]; last != "keydown:a:KeyA:0:true:false:false:false:false" {
		t.Fatalf("repeat keydown entry = %q", last)
	}
	if second := log.entries[len(log.entries)-3]; second != "keypress:a:KeyA:0:97:true" {
		t.Fatalf("repeat keypress entry = %q, want repeat=true", second)
	}
	if !f.releaseContentKey('a', 0) {
		t.Fatal("release not consumed")
	}
	if last := log.entries[len(log.entries)-1]; last != "keyup:a:KeyA:0" {
		t.Fatalf("last entry = %q, want keyup after repeat", last)
	}
}

func TestKeypressEnterInTextarea(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><textarea id="memo">line</textarea></body></html>`, "memo")
	log := &lat5KeyLog{}
	log.attach(sess.Doc.ElementByID("memo"))

	if !f.contentKey('\r', 0) {
		t.Fatal("Enter press not consumed")
	}
	if got := sess.FocusedText(); got != "line\n" {
		t.Fatalf("textarea = %q, want line newline", got)
	}
	if len(log.pressCodes) != 1 || log.pressCodes[0] != 13 {
		t.Fatalf("press char codes = %v, want [13]", log.pressCodes)
	}
	if len(log.entries) < 2 || log.entries[1] != "keypress:Enter:Enter:0:13:false" {
		t.Fatalf("entries = %v, want keypress Enter right after keydown", log.entries)
	}
}

func TestKeypressAbsentForBackspaceArrowEscapeAndF1Code(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value="ab"></body></html>`, "inp")
	log := &lat5KeyLog{}
	log.attach(sess.Doc.ElementByID("inp"))

	if !f.contentKey(0xF705, 0) {
		t.Fatal("End press not consumed")
	}
	if !f.releaseContentKey(0xF705, 0) {
		t.Fatal("End release not consumed")
	}
	if !f.contentKey('\b', 0) {
		t.Fatal("Backspace press not consumed")
	}
	if !f.releaseContentKey('\b', 0) {
		t.Fatal("Backspace release not consumed")
	}
	if got := sess.FocusedText(); got != "a" {
		t.Fatalf("value = %q, want a after one Backspace", got)
	}
	if !f.contentKey(0xF702, 0) {
		t.Fatal("ArrowLeft press not consumed")
	}
	if !f.releaseContentKey(0xF702, 0) {
		t.Fatal("ArrowLeft release not consumed")
	}
	before := len(log.entries)
	f.contentKeyAction(surface.Event{Kind: surface.EvKey, KeyCode: 122})
	if lat5HasPrefix(log.entries, "keypress") {
		t.Fatalf("entries = %v, Backspace/Arrow/F1-code must not fire keypress", log.entries)
	}
	if len(log.entries) != before+1 {
		t.Fatalf("entries = %v, want exactly one more entry from the F1-code press", log.entries)
	}
	if !f.contentKey(0x1b, 0) {
		t.Fatal("Escape press not consumed")
	}
	if !f.releaseContentKey(0x1b, 0) {
		t.Fatal("Escape release not consumed")
	}
	if lat5HasPrefix(log.entries, "keypress") {
		t.Fatalf("entries = %v, Escape must not fire keypress", log.entries)
	}
}

func TestKeypressPreventedBlocksEditButKeyupStillFires(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value=""></body></html>`, "inp")
	log := &lat5KeyLog{preventPress: func(kb *dom.KeyboardEvent) bool { return kb.Key == "a" }}
	log.attach(sess.Doc.ElementByID("inp"))

	if !f.contentKey('a', 0) {
		t.Fatal("press with prevented keypress not consumed")
	}
	assertLat5Log(t, log.entries, "keydown:a:KeyA:0:false:false:false:false:false", "keypress:a:KeyA:0:97:false")
	if got := sess.FocusedText(); got != "" {
		t.Fatalf("value = %q, want empty after prevented keypress", got)
	}
	if !f.releaseContentKey('a', 0) {
		t.Fatal("release not consumed")
	}
	assertLat5Log(t, log.entries, "keydown:a:KeyA:0:false:false:false:false:false", "keypress:a:KeyA:0:97:false", "keyup:a:KeyA:0")
	if got := sess.FocusedText(); got != "" {
		t.Fatalf("value after release = %q, want empty", got)
	}
}

func TestKeydownPreventedSkipsKeypress(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="inp" value=""></body></html>`, "inp")
	log := &lat5KeyLog{preventDown: func(kb *dom.KeyboardEvent) bool { return kb.Key == "a" }}
	log.attach(sess.Doc.ElementByID("inp"))

	if !f.contentKey('a', 0) {
		t.Fatal("prevented keydown press not consumed")
	}
	assertLat5Log(t, log.entries, "keydown:a:KeyA:0:false:false:false:false:false")
	if got := sess.FocusedText(); got != "" {
		t.Fatalf("value = %q, want empty", got)
	}
	if !f.releaseContentKey('a', 0) {
		t.Fatal("release not consumed")
	}
	assertLat5Log(t, log.entries, "keydown:a:KeyA:0:false:false:false:false:false", "keyup:a:KeyA:0")
}

func TestKeypressAbsentWhileComposing(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><form id="form" action="/results" method="GET"><input id="q" name="q" value="hi"></form></body></html>`, "q")
	if !sess.SetMarked("ab") {
		t.Fatal("SetMarked did not start composition")
	}
	log := &lat5KeyLog{}
	log.attach(sess.Doc.ElementByID("q"))

	if !f.contentKey('\r', 0) {
		t.Fatal("Enter press during composition not consumed")
	}
	if lat5HasPrefix(log.entries, "keypress") {
		t.Fatalf("entries = %v, composing Enter must not fire keypress", log.entries)
	}
	if got := sess.Marked(); got != "ab" {
		t.Fatalf("marked = %q, want ab untouched", got)
	}
	if sub, ok := sess.PopSubmittedForm(); ok {
		t.Fatalf("Enter during composition submitted %+v", sub)
	}
	if !f.releaseContentKey('\r', 0) {
		t.Fatal("Enter release not consumed")
	}

	if !sess.Composing() {
		t.Fatal("composition ended before printable probe")
	}
	log.entries = nil
	f.contentKey('a', 0)
	if lat5HasPrefix(log.entries, "keypress") {
		t.Fatalf("entries = %v, composing printable must not fire keypress", log.entries)
	}
}

func TestKeypressAbsentOnNonEditableTarget(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><div id="box" tabindex="0">box</div></body></html>`, "box")
	log := &lat5KeyLog{}
	log.attach(sess.Doc.ElementByID("box"))

	if !f.contentKey('k', 0) {
		t.Fatal("div press not consumed")
	}
	if lat5HasPrefix(log.entries, "keypress") {
		t.Fatalf("entries = %v, non-editable target must not fire keypress", log.entries)
	}
	if !lat5HasPrefix(log.entries, "keydown:k:KeyK") {
		t.Fatalf("entries = %v, want div keydown", log.entries)
	}
	if !f.releaseContentKey('k', 0) {
		t.Fatal("release not consumed")
	}
}

func TestKeypressAbsentForNumberInput(t *testing.T) {
	f, sess := dispatchKeyPath(t, `<html><body><input id="num" type="number" value=""></body></html>`, "num")
	log := &lat5KeyLog{}
	log.attach(sess.Doc.ElementByID("num"))

	f.contentKey('a', 0)
	if lat5HasPrefix(log.entries, "keypress") {
		t.Fatalf("entries = %v, number input is outside the keypress gate", log.entries)
	}
	if !lat5HasPrefix(log.entries, "keydown:a:KeyA") {
		t.Fatalf("entries = %v, want number keydown", log.entries)
	}
}

func TestKeypressLegacyCodesReachJS(t *testing.T) {
	rt, err := js.New(js.Options{Timeout: 5000000000, URL: "https://keyboard.example.test/"})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	t.Cleanup(func() { rt.Close() })
	html := `<html><body><input id="inp" value=""><textarea id="memo">x</textarea><script>
__press = '';
document.getElementById('inp').addEventListener('keypress', function(e){ __press = e.charCode + ',' + e.keyCode + ',' + e.which + ',' + e.key; });
document.getElementById('memo').addEventListener('keypress', function(e){ __press = e.charCode + ',' + e.keyCode + ',' + e.which + ',' + e.key; });
</script></body></html>`
	f, sess := dispatchKeyPath(t, html, "inp", engine.WithJS(rt))

	if !f.contentKey('a', 0) {
		t.Fatal("press not consumed")
	}
	v, _ := rt.Global("__press")
	if v.Str != "97,97,97,a" {
		t.Fatalf("__press = %q, want 97,97,97,a", v.Str)
	}
	if !f.releaseContentKey('a', 0) {
		t.Fatal("release not consumed")
	}
	memo := sess.Doc.ElementByID("memo")
	if memo == nil || !sess.FocusNode(memo) {
		t.Fatal("could not focus textarea")
	}
	if !f.contentKey('\r', 0) {
		t.Fatal("Enter press not consumed")
	}
	v, _ = rt.Global("__press")
	if v.Str != "13,13,13,Enter" {
		t.Fatalf("__press = %q, want 13,13,13,Enter", v.Str)
	}
}

func assertLat5Log(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("entries = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entries = %v, want %v", got, want)
		}
	}
}
