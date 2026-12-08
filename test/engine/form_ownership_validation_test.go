package engine_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
)

func TestFormValidationBarsReadonlyAndHiddenRequiredControls(t *testing.T) {
	s := newFormSession(t, `<form id="f" action="/send"><input id="ro" name="ro" readonly required><input id="hid" type="hidden" name="hid" required><button type="submit">go</button></form>`)
	form := s.Doc.ElementByID("f")
	s.SubmitForm(form, nil)
	sub := popForm(t, s)
	if sub.Encoded != "ro=&hid=" {
		t.Fatalf("payload=%q, want ro=&hid=", sub.Encoded)
	}
}

func TestFormSubmissionIncludesFormAttributeAssociatedControls(t *testing.T) {
	s := newFormSession(t, `<form id="f" action="/send"><input id="inside" name="inside" value="1"></form><input id="outside" form="f" name="outside" value="2"><button id="send" form="f" type="submit" name="action" value="go">go</button>`)
	form, submitter := s.Doc.ElementByID("f"), s.Doc.ElementByID("send")
	var pairs []string
	for _, d := range engine.CollectFormData(form, submitter) {
		pairs = append(pairs, d.Name+"="+d.Value)
	}
	joined := ""
	for i, pair := range pairs {
		if i > 0 {
			joined += "&"
		}
		joined += pair
	}
	if joined != "inside=1&outside=2&action=go" {
		t.Fatalf("form-associated payload=%q, want inside=1&outside=2&action=go", joined)
	}
}

func TestInvalidSelectorSeesPatternMismatchInLaterInlineScript(t *testing.T) {
	_, rt := newJSSession(t, `<html><head><script>window.firstScript = true;</script></head><body><input id="bad" name="bad" value="12z" pattern="[0-9]+"><script>window.invalidSeen = document.querySelectorAll(":invalid").length;</script></body></html>`)
	got, err := rt.Evaluate(`window.invalidSeen`)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if got != "1" {
		t.Fatalf(":invalid matches during inline script = %q, want 1", got)
	}
}

func TestFormSubmissionExcludesControlsOwnedByAnotherForm(t *testing.T) {
	s := newFormSession(t, `<form id="a"><input name="foreign" form="b" value="1"><input name="mine" value="2"></form><form id="b"></form>`)
	var pairs []string
	for _, d := range engine.CollectFormData(s.Doc.ElementByID("a"), nil) {
		pairs = append(pairs, d.Name+"="+d.Value)
	}
	if len(pairs) != 1 || pairs[0] != "mine=2" {
		t.Fatalf("payload=%v, want [mine=2]", pairs)
	}
}
