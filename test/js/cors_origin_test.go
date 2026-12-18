package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestOriginHeaderDoesNotForcePreflight(t *testing.T) {
	if js.NeedsPreflight("GET", map[string]string{"Origin": "https://example.test"}) {
		t.Error("an Origin header alone forced a preflight; the user agent owns that header")
	}
	if js.NeedsPreflight("GET", map[string]string{"Origin": "https://example.test", "Accept": "text/html"}) {
		t.Error("Origin plus a safelisted header forced a preflight")
	}
	if !js.NeedsPreflight("GET", map[string]string{"X-Custom": "1"}) {
		t.Error("a non-safelisted header must still force a preflight")
	}
	if !js.NeedsPreflight("PUT", nil) {
		t.Error("a non-simple method must still force a preflight")
	}
	ok := js.CheckPreflightResponse("https://origin.test", "GET",
		map[string]string{"Origin": "https://origin.test"},
		map[string]string{"Access-Control-Allow-Origin": "https://origin.test"}, false)
	if !ok {
		t.Error("preflight response rejected only because Origin was in the request headers")
	}
}
