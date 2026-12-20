package js_test

import (
	"errors"
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

type fontFaceCall struct {
	family, source string
	data           []byte
	weight, style  string
}

func fontFaceRuntime(t *testing.T, calls *[]fontFaceCall, fail bool) *js.Runtime {
	t.Helper()
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	return newRuntime(t, js.Options{
		URL: "https://example.test/", DOM: doc,
		FontFaceLoader: func(family, source string, data []byte, descriptors map[string]string) error {
			*calls = append(*calls, fontFaceCall{family: family, source: source, data: data, weight: descriptors["weight"], style: descriptors["style"]})
			if fail {
				return errors.New("test loader: cannot load")
			}
			return nil
		},
	})
}

func TestFontFaceConstructorAndLoading(t *testing.T) {
	var calls []fontFaceCall
	rt := fontFaceRuntime(t, &calls, false)
	runJSCases(t, rt, []jsCase{
		{"constructor", `typeof FontFace`, "function"},
		{"toStringTag", `Object.prototype.toString.call(new FontFace('x','url(https://example.test/f.ttf)'))`, "[object FontFace]"},
		{"family", `new FontFace('  My Family ','url(https://example.test/f.ttf)').family`, "My Family"},
		{"defaults", `(function(){var f=new FontFace('x','url(https://example.test/f.ttf)');return [f.style,f.weight,f.stretch,f.display,f.status].join('|')})()`, "normal|normal|normal|auto|unloaded"},
		{"descriptors", `(function(){var f=new FontFace('x','url(https://example.test/f.ttf)',{weight:'bold',style:'italic'});f.load();return f.weight+'|'+f.style})()`, "bold|italic"},
		{"descriptor mutation", `(function(){var f=new FontFace('x','url(https://example.test/f.ttf)');f.weight='700';return f.weight})()`, "700"},
		{"missing args throw", `(function(){try{new FontFace('x')}catch(e){return e.name}})()`, "TypeError"},
		{"empty family throws", `(function(){try{new FontFace('','url(https://example.test/f.ttf)')}catch(e){return e.name}})()`, "SyntaxError"},
		{"invalid source sets error status", `new FontFace('x','nonsense').status`, "error"},
		{"load resolves status", `(function(){var f=new FontFace('x','url(https://example.test/f.ttf)');f.load();return f.status})()`, "loaded"},
		{"load returns loaded promise", `(function(){var f=new FontFace('x','url(https://example.test/f.ttf)');return f.load() === f.loaded})()`, "true"},
		{"binary source load", `(function(){var f=new FontFace('b',new Uint8Array([1,2,3]).buffer);f.load();return f.status})()`, "loaded"},
		{"fonts add", `(function(){var f=new FontFace('x','url(https://example.test/f.ttf)');document.fonts.add(f);return document.fonts.size+'/'+[...document.fonts].length+'/'+document.fonts.has(f)})()`, "1/1/true"},
		{"fonts add rejects non-face", `(function(){try{document.fonts.add({})}catch(e){return e.name}})()`, "TypeError"},
	})
	if len(calls) == 0 {
		t.Fatal("loader was never called")
	}
	if calls[0].family != "x" || calls[0].source != "url(https://example.test/f.ttf)" {
		t.Errorf("loader args = %+v, want family x and the url source", calls[0])
	}
	var sawDescriptor, sawBinary bool
	for _, c := range calls {
		if c.weight == "bold" && c.style == "italic" {
			sawDescriptor = true
		}
		if len(c.data) == 3 {
			sawBinary = true
		}
	}
	if !sawDescriptor {
		t.Errorf("loader calls = %+v, want one bold italic descriptor call", calls)
	}
	if !sawBinary {
		t.Errorf("loader calls = %+v, want one binary source call", calls)
	}
}

func TestFontFaceLoadFailure(t *testing.T) {
	var calls []fontFaceCall
	rt := fontFaceRuntime(t, &calls, true)
	runJSCases(t, rt, []jsCase{
		{"failed load sets error status", `(function(){var f=new FontFace('x','url(https://example.test/f.ttf)');f.load();return f.status})()`, "error"},
	})
}

func TestFontFaceWithoutLoader(t *testing.T) {
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	rt := newRuntime(t, js.Options{URL: "https://example.test/", DOM: doc})
	runJSCases(t, rt, []jsCase{
		{"no loader sets error status", `(function(){var f=new FontFace('x','url(https://example.test/f.ttf)');f.load();return f.status})()`, "error"},
	})
}
