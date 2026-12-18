package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func TestProxyTrapArgumentsAreStable(t *testing.T) {
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	rt := newRuntime(t, js.Options{URL: "https://example.test/", DOM: doc})
	runJSCases(t, rt, []jsCase{
		{"apply args stay the value saved at call time", `(function(){
			var saved;
			var p = new Proxy(function(){}, { apply: function(t, th, args){ saved = args; } });
			p([]);
			(function overwrite(){ return 'x'; })();
			return Object.prototype.toString.call(saved[0]);
		})()`, "[object Array]"},
		{"construct args stay the value saved at call time", `(function(){
			var saved;
			var p = new Proxy(function(){}, { construct: function(t, args){ saved = args; return {}; } });
			new p(1, 2);
			(function overwrite(){ return 'x'; })();
			return saved.length + ':' + saved.join(',');
		})()`, "2:1,2"},
	})
}
