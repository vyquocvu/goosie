package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestDocumentReferrerAccessorDefaultsEmpty(t *testing.T) {
	r := newRuntime(t, js.Options{DOM: testDOM(t)})
	got, err := r.Evaluate(`(function(){
		var out = [];
		out.push(typeof document.referrer);
		out.push(document.referrer);
		out.push(Document.prototype.hasOwnProperty("referrer"));
		var desc = Object.getOwnPropertyDescriptor(Document.prototype, "referrer");
		out.push(typeof desc.get);
		out.push(desc.set === undefined);
		return out.join("|");
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	want := "string||true|function|true"
	if got != want {
		t.Errorf("document.referrer\ngot:  %s\nwant: %s", got, want)
	}
}

func TestDocumentReferrerConfigured(t *testing.T) {
	r := newRuntime(t, js.Options{DOM: testDOM(t), Referrer: "https://example.test/source"})
	got, err := r.Evaluate(`document.referrer`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if got != "https://example.test/source" {
		t.Errorf("document.referrer = %q, want %q", got, "https://example.test/source")
	}
}

func TestDocumentReferrerReadOnly(t *testing.T) {
	r := newRuntime(t, js.Options{DOM: testDOM(t), Referrer: "https://example.test/source"})
	got, err := r.Evaluate(`(function(){
		document.referrer = "https://attacker.test/";
		return document.referrer;
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if got != "https://example.test/source" {
		t.Errorf("document.referrer after assignment = %q, want unchanged", got)
	}
}

func TestDocumentReferrerArfRepro(t *testing.T) {
	r := newRuntime(t, js.Options{DOM: testDOM(t)})
	got, err := r.Evaluate(`(function(){
		var n = document.referrer;
		return n.replace('a', 'b');
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if got != "" {
		t.Errorf("document.referrer.replace on default = %q, want empty", got)
	}
}

func TestDocumentReferrerStringMethods(t *testing.T) {
	r := newRuntime(t, js.Options{DOM: testDOM(t), Referrer: "https://example.test/path"})
	got, err := r.Evaluate(`(function(){
		var n = document.referrer;
		var replaced = n.replace("example", "example2");
		return replaced + "|" + (document.referrer.indexOf("path") >= 0);
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	want := "https://example2.test/path|true"
	if got != want {
		t.Errorf("document.referrer string methods\ngot:  %s\nwant: %s", got, want)
	}
}
