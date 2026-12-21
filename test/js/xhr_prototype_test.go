package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestXMLHttpRequestPrototypeAndSubclassing(t *testing.T) {
	rt, err := js.New(js.Options{URL: "https://example.test/"})
	if err != nil {
		t.Fatalf("js.New: %v", err)
	}
	defer rt.Close()

	got, err := rt.Evaluate(`(function() {
		var out = [];
		out.push(typeof XMLHttpRequest.prototype.open);
		out.push(typeof XMLHttpRequest.prototype.send);
		out.push(typeof XMLHttpRequest.prototype.setRequestHeader);
		out.push(XMLHttpRequest.prototype.constructor === XMLHttpRequest);
		out.push(XMLHttpRequest.UNSENT === 0 && XMLHttpRequest.prototype.DONE === 4);

		var plainErr = "";
		try {
			XMLHttpRequest();
		} catch (e) {
			plainErr = e.name + ":" + (e.message.indexOf("new") >= 0);
		}
		out.push(plainErr);

		var x = new XMLHttpRequest();
		out.push(x instanceof XMLHttpRequest);
		out.push(Object.prototype.toString.call(x));
		out.push(x.readyState);

		var intercepted = "";
		var origOpen = XMLHttpRequest.prototype.open;
		XMLHttpRequest.prototype.open = function(m, u) {
			intercepted = m + " " + u;
			return origOpen.apply(this, arguments);
		};
		x.open("GET", "/api/v1");
		out.push(intercepted);
		out.push(x.readyState);
		XMLHttpRequest.prototype.open = origOpen;

		class SubXHR extends XMLHttpRequest {
			constructor() {
				super();
				this.tag = "sub";
			}
		}
		var sub = new SubXHR();
		sub.open("POST", "/sub");
		out.push(sub instanceof SubXHR && sub instanceof XMLHttpRequest);
		out.push(sub.tag + ":" + sub.readyState);

		var badErr = "";
		try {
			XMLHttpRequest.prototype.open.call({}, "GET", "/bad");
		} catch (e) {
			badErr = e.name;
		}
		out.push(badErr);

		return out.join("|");
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	want := "function|function|function|true|true|TypeError:true|true|[object XMLHttpRequest]|0|GET /api/v1|1|true|sub:1|TypeError"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
