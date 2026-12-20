package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func hintReflectionRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	doc := domtest.Parse("<!DOCTYPE html><html><body><input id=i><div id=d></div></body></html>")
	return newRuntime(t, js.Options{URL: "https://example.test/hints", DOM: doc})
}

func TestHTMLElementHintReflectionDefaults(t *testing.T) {
	rt := hintReflectionRuntime(t)
	got := evalString(t, rt, `
		var input = document.getElementById('i');
		var div = document.getElementById('d');
		JSON.stringify({
			input: [input.inputMode, input.enterKeyHint, input.autocapitalize],
			div: [div.inputMode, div.enterKeyHint, div.autocapitalize],
			onProto: ['inputMode', 'enterKeyHint', 'autocapitalize'].every(function(name) {
				return Object.getOwnPropertyDescriptor(HTMLElement.prototype, name) !== undefined;
			})
		})
	`)
	want := `{"input":["","",""],"div":["","",""],"onProto":true}`
	if got != want {
		t.Fatalf("hint defaults = %s, want %s", got, want)
	}
}

func TestHTMLElementHintReflectionRoundTrips(t *testing.T) {
	rt := hintReflectionRuntime(t)
	got := evalString(t, rt, `
		var input = document.getElementById('i');
		input.inputMode = 'numeric';
		input.enterKeyHint = 'search';
		input.autocapitalize = 'words';
		var set = [input.inputMode, input.enterKeyHint, input.autocapitalize,
			input.getAttribute('inputmode'), input.getAttribute('enterkeyhint'), input.getAttribute('autocapitalize')];
		input.inputMode = '';
		input.enterKeyHint = '';
		input.autocapitalize = '';
		var cleared = [input.inputMode, input.enterKeyHint, input.autocapitalize];
		JSON.stringify({set: set, cleared: cleared})
	`)
	want := `{"set":["numeric","search","words","numeric","search","words"],"cleared":["","",""]}`
	if got != want {
		t.Fatalf("hint round trip = %s, want %s", got, want)
	}
}

func TestHTMLElementHintReflectionInvalidValues(t *testing.T) {
	rt := hintReflectionRuntime(t)
	got := evalString(t, rt, `
		var input = document.getElementById('i');
		input.setAttribute('inputmode', 'bogus');
		input.setAttribute('enterkeyhint', 'bogus');
		input.setAttribute('autocapitalize', 'bogus');
		JSON.stringify({
			values: [input.inputMode, input.enterKeyHint, input.autocapitalize],
			attrs: [input.getAttribute('inputmode'), input.getAttribute('enterkeyhint'), input.getAttribute('autocapitalize')]
		})
	`)
	want := `{"values":["","","sentences"],"attrs":["bogus","bogus","bogus"]}`
	if got != want {
		t.Fatalf("hint invalid values = %s, want %s", got, want)
	}
}

func TestAutocapitalizeKeywordMapping(t *testing.T) {
	rt := hintReflectionRuntime(t)
	got := evalString(t, rt, `
		var input = document.getElementById('i');
		var out = [];
		['off', 'none', 'on', 'sentences', 'words', 'characters', 'WORDS', ''].forEach(function(value) {
			input.setAttribute('autocapitalize', value);
			out.push(input.autocapitalize);
		});
		input.removeAttribute('autocapitalize');
		out.push(input.autocapitalize);
		out.join(',')
	`)
	want := "none,none,sentences,sentences,words,characters,words,,"
	if got != want {
		t.Fatalf("autocapitalize mapping = %s, want %s", got, want)
	}
}

func TestInputModeAndEnterKeyHintKeywordCase(t *testing.T) {
	rt := hintReflectionRuntime(t)
	got := evalString(t, rt, `
		var input = document.getElementById('i');
		var modes = [];
		['none', 'text', 'tel', 'url', 'email', 'numeric', 'decimal', 'search'].forEach(function(value) {
			input.setAttribute('inputmode', value.toUpperCase());
			modes.push(input.inputMode);
		});
		var hints = [];
		['enter', 'done', 'go', 'next', 'previous', 'search', 'send'].forEach(function(value) {
			input.setAttribute('enterkeyhint', value.toUpperCase());
			hints.push(input.enterKeyHint);
		});
		modes.join(',') + '|' + hints.join(',')
	`)
	want := "none,text,tel,url,email,numeric,decimal,search|enter,done,go,next,previous,search,send"
	if got != want {
		t.Fatalf("hint keyword case = %s, want %s", got, want)
	}
}
