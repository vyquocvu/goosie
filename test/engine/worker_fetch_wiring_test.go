package engine_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
)

func TestEngineSessionWiresWorkerScriptFetchFromScriptFetcher(t *testing.T) {
	const pageURL = "https://example.test/app/page.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatalf("New runtime: %v", err)
	}
	defer rt.Close()
	scriptFetch := func(base, rawURL string) ([]byte, error) {
		if rawURL != "https://example.test/app/worker.js" {
			return []byte(""), fmt.Errorf("unexpected script fetch %q from %q", rawURL, base)
		}
		return []byte(`onmessage = function(event) { postMessage('worker:' + event.data); };`), nil
	}
	html := `<html><body><script>
		var worker = new Worker('worker.js');
		worker.onmessage = function(event) { document.body.setAttribute('data-worker', event.data); };
		worker.onerror = function(event) { document.body.setAttribute('data-worker', 'error:' + event.message); };
		worker.postMessage('ping');
	</script></body></html>`
	sess, err := engine.NewSession(html, nil, 800, engine.WithJS(rt), engine.WithScripts(pageURL, scriptFetch))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		sess.PumpJS(800)
		value, evalErr := sess.EvaluateJS(`document.body.getAttribute('data-worker')`)
		if evalErr == nil && value == "worker:ping" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	value, _ := sess.EvaluateJS(`document.body.getAttribute('data-worker')`)
	t.Fatalf("worker result = %q, want %q", value, "worker:ping")
}
