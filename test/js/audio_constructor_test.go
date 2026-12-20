package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func TestAudioConstructor(t *testing.T) {
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	rt := newRuntime(t, js.Options{URL: "https://example.test/dir/page.html", DOM: doc})
	runJSCases(t, rt, []jsCase{
		{"Audio is a function", `typeof Audio`, "function"},
		{"prototype is the audio interface", `Audio.prototype === HTMLAudioElement.prototype`, "true"},
		{"instance of", `new Audio() instanceof HTMLAudioElement`, "true"},
		{"tag name", `new Audio().tagName`, "AUDIO"},
		{"constructor name", `new Audio().constructor.name`, "HTMLAudioElement"},
		{"src from argument", `new Audio('/sound.mp3').src`, "/sound.mp3"},
		{"getAttribute keeps raw src", `new Audio('/sound.mp3').getAttribute('src')`, "/sound.mp3"},
		{"no argument leaves src absent", `new Audio().getAttribute('src')`, "null"},
		{"calling without new throws", `(function(){try{Audio()}catch(e){return e.name}})()`, "TypeError"},
		{"not attached to the document", `new Audio().isConnected`, "false"},
		{"can be appended", `(function(){var a=new Audio();document.body.appendChild(a);return a.isConnected})()`, "true"},
	})
}
