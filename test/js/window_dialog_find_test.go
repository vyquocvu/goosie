package js_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

type recordingDialogHandler struct {
	alerts       []string
	confirmValue bool
	confirmMsgs  []string
	promptValue  string
	promptOK     bool
	promptMsgs   []string
	promptDefs   []string
}

func (h *recordingDialogHandler) Alert(message string) {
	h.alerts = append(h.alerts, message)
}

func (h *recordingDialogHandler) Confirm(message string) bool {
	h.confirmMsgs = append(h.confirmMsgs, message)
	return h.confirmValue
}

func (h *recordingDialogHandler) Prompt(message, def string) (string, bool) {
	h.promptMsgs = append(h.promptMsgs, message)
	h.promptDefs = append(h.promptDefs, def)
	return h.promptValue, h.promptOK
}

func newWindowDialogRuntime(t *testing.T, opts js.Options) *js.Runtime {
	t.Helper()
	if opts.Timeout == 0 {
		opts.Timeout = 5 * time.Second
	}
	if opts.URL == "" {
		opts.URL = "https://example.test/"
	}
	if opts.DOM == nil {
		opts.DOM = domtest.Parse(`<!doctype html><html><body><p>hello World hello</p></body></html>`)
	}
	rt, err := js.New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { rt.Close() })
	return rt
}

func evalWindowDialog(t *testing.T, rt *js.Runtime, expr, want string) {
	t.Helper()
	got, err := rt.Evaluate(expr)
	if err != nil {
		t.Fatalf("Evaluate %s: %v", expr, err)
	}
	if got != want {
		t.Fatalf("Evaluate %s = %q, want %q", expr, got, want)
	}
}

func TestWindowAlertConfirmPromptAutoDismissWithoutProvider(t *testing.T) {
	rt := newWindowDialogRuntime(t, js.Options{})
	evalWindowDialog(t, rt, `JSON.stringify([typeof alert, typeof confirm, typeof prompt, typeof print, typeof find, typeof window.alert, typeof window.confirm, typeof window.prompt, typeof window.print, typeof window.find, window.alert === alert, window.find === find])`, `["function","function","function","function","function","function","function","function","function","function",true,true]`)
	evalWindowDialog(t, rt, `String(alert("heads up"))`, "undefined")
	evalWindowDialog(t, rt, `String(alert())`, "undefined")
	evalWindowDialog(t, rt, `String(confirm("proceed?"))`, "false")
	evalWindowDialog(t, rt, `JSON.stringify(prompt("name?"))`, "null")
	evalWindowDialog(t, rt, `JSON.stringify(prompt("name?", "Ada"))`, "null")
	evalWindowDialog(t, rt, `String(window.print())`, "undefined")
	evalWindowDialog(t, rt, `String(window.alert === alert)`, "true")
}

func TestWindowDialogWithHandlerProvider(t *testing.T) {
	handler := &recordingDialogHandler{confirmValue: true, promptValue: "typed", promptOK: true}
	rt := newWindowDialogRuntime(t, js.Options{DialogHandler: handler})
	evalWindowDialog(t, rt, `String(alert("heads up"))`, "undefined")
	evalWindowDialog(t, rt, `alert()`, "undefined")
	if len(handler.alerts) != 2 || handler.alerts[0] != "heads up" || handler.alerts[1] != "" {
		t.Fatalf("alert messages = %q, want [heads up \"\"]", handler.alerts)
	}
	evalWindowDialog(t, rt, `String(confirm("proceed?"))`, "true")
	handler.confirmValue = false
	evalWindowDialog(t, rt, `String(confirm())`, "false")
	if len(handler.confirmMsgs) != 2 || handler.confirmMsgs[0] != "proceed?" || handler.confirmMsgs[1] != "" {
		t.Fatalf("confirm messages = %q, want [proceed? \"\"]", handler.confirmMsgs)
	}
	evalWindowDialog(t, rt, `prompt("Your name?", "Ada")`, "typed")
	if len(handler.promptMsgs) != 1 || handler.promptMsgs[0] != "Your name?" || handler.promptDefs[0] != "Ada" {
		t.Fatalf("prompt args messages=%q defaults=%q, want [Your name?] [Ada]", handler.promptMsgs, handler.promptDefs)
	}
	handler.promptOK = false
	evalWindowDialog(t, rt, `JSON.stringify(prompt("Your name?"))`, "null")
}

func TestWindowDialogWithProviderSetter(t *testing.T) {
	handler := &recordingDialogHandler{confirmValue: true, promptValue: "", promptOK: true}
	rt := newWindowDialogRuntime(t, js.Options{})
	evalWindowDialog(t, rt, `String(confirm("before"))`, "false")
	rt.SetDialogProvider(handler)
	evalWindowDialog(t, rt, `String(confirm("after"))`, "true")
	evalWindowDialog(t, rt, `JSON.stringify(prompt("empty ok?"))`, `""`)
	handler.promptOK = false
	evalWindowDialog(t, rt, `JSON.stringify(prompt("cancelled?"))`, "null")
	rt.SetDialogHandler(nil)
	evalWindowDialog(t, rt, `String(confirm("after clear"))`, "false")
}

func TestWindowPrintCallsProviderBetweenPrintEvents(t *testing.T) {
	prints := 0
	rt := newWindowDialogRuntime(t, js.Options{
		PrintProvider: func() { prints++ },
	})
	if err := rt.Run(`
		var printOrder = [];
		window.addEventListener("beforeprint", function() { printOrder.push("beforeprint"); });
		window.addEventListener("afterprint", function() { printOrder.push("afterprint"); });
	`, "window-print.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	evalWindowDialog(t, rt, `String(window.print())`, "undefined")
	if prints != 1 {
		t.Fatalf("print provider calls = %d, want 1", prints)
	}
	evalWindowDialog(t, rt, `JSON.stringify(printOrder)`, `["beforeprint","afterprint"]`)
	evalWindowDialog(t, rt, `String(print())`, "undefined")
	if prints != 2 {
		t.Fatalf("print provider calls after global print = %d, want 2", prints)
	}
}

func TestWindowFindInDocument(t *testing.T) {
	doc := domtest.Parse(`<!doctype html><html><body><p id="first">hello World hello</p><p id="second">hel<b>lo</b> again</p><script>var needleInScript = "hello";</script></body></html>`)
	rt := newWindowDialogRuntime(t, js.Options{DOM: doc})
	evalWindowDialog(t, rt, `String(window.find("World"))`, "true")
	evalWindowDialog(t, rt, `String(window.getSelection().toString())`, "World")
	evalWindowDialog(t, rt, `String(window.find("world", true))`, "false")
	evalWindowDialog(t, rt, `String(window.find("world"))`, "true")
	evalWindowDialog(t, rt, `String(window.getSelection().toString())`, "World")
	evalWindowDialog(t, rt, `String(window.find("hello"))`, "true")
	evalWindowDialog(t, rt, `String(window.getSelection().anchorOffset)`, "12")
	evalWindowDialog(t, rt, `String(window.find("hello"))`, "true")
	evalWindowDialog(t, rt, `String(window.getSelection().anchorOffset)`, "0")
	evalWindowDialog(t, rt, `String(window.find("hello", false, true))`, "true")
	evalWindowDialog(t, rt, `String(window.find(""))`, "false")
	evalWindowDialog(t, rt, `String(window.find("absent"))`, "false")
	evalWindowDialog(t, rt, `String(window.find("needleInScript"))`, "false")
	evalWindowDialog(t, rt, `String(window.find("hello"))`, "true")
	evalWindowDialog(t, rt, `String(window.getSelection().toString())`, "hello")
}

func TestWindowFindUsesProviderWhenSet(t *testing.T) {
	var calls []string
	rt := newWindowDialogRuntime(t, js.Options{
		FindProvider: func(text string, caseSensitive, preventScroll bool) bool {
			calls = append(calls, text)
			if caseSensitive {
				calls = append(calls, "case")
			}
			if preventScroll {
				calls = append(calls, "noscroll")
			}
			return text == "from-provider"
		},
	})
	evalWindowDialog(t, rt, `String(window.find("hello"))`, "false")
	evalWindowDialog(t, rt, `String(window.find("from-provider", true, true))`, "true")
	if len(calls) != 4 || calls[0] != "hello" || calls[1] != "from-provider" || calls[2] != "case" || calls[3] != "noscroll" {
		t.Fatalf("find provider calls = %q, want [hello from-provider case noscroll]", calls)
	}
}

func TestWindowDialogFunctionsAbsentInWorker(t *testing.T) {
	rt := newWindowDialogRuntime(t, js.Options{})
	if err := rt.Run(`
		var workerDialogTypes = '';
		var dialogWorker = new Worker('data:,onmessage%3Dfunction()%7BpostMessage([typeof alert,typeof confirm,typeof prompt,typeof print,typeof find].join("/"))%7D');
		dialogWorker.onmessage = function(event) { workerDialogTypes = event.data; };
		dialogWorker.postMessage('start');
	`, "worker-dialog-page.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rt.Tick()
		if value, ok := rt.Global("workerDialogTypes"); ok && value.Str == "undefined/undefined/undefined/undefined/undefined" {
			return
		}
		time.Sleep(time.Millisecond)
	}
	value, _ := rt.Global("workerDialogTypes")
	t.Fatalf("worker dialog types = %q, want all undefined", value.Str)
}

func TestWindowBeforeUnloadHandlerStillPreventsDefault(t *testing.T) {
	rt := newWindowDialogRuntime(t, js.Options{})
	if err := rt.Run(`
		window.onbeforeunload = function() { return "unsaved changes"; };
		var beforeUnloadEvent = new Event("beforeunload", { cancelable: true });
		var dispatched = window.dispatchEvent(beforeUnloadEvent);
		var prevented = beforeUnloadEvent.defaultPrevented;
	`, "beforeunload.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, _ := rt.Global("prevented"); !got.Bool {
		t.Fatalf("beforeunload defaultPrevented = %v, want true", got)
	}
	if got, _ := rt.Global("dispatched"); got.Bool {
		t.Fatalf("dispatchEvent return = %v, want false when default prevented", got)
	}
}
