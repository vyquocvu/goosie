package js_test

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestModuleWorkerReportsErrorInsteadOfRunningAsClassic(t *testing.T) {
	r, err := js.New(js.Options{
		URL: "https://example.com/page.html",
		WorkerScriptFetcher: func(string) ([]byte, error) {
			return []byte(`postMessage('classic ran');`), nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer r.Close()
	if err := r.Run(`
		var moduleWorkerError = '';
		var classicRan = '';
		var worker = new Worker('worker.js', {type: 'module'});
		worker.onerror = function(event) { moduleWorkerError = event.message; };
		worker.onmessage = function(event) { classicRan = event.data; };
	`, "page.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r.Tick()
		if value, ok := r.Global("moduleWorkerError"); ok && value.Str != "" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	errValue, _ := r.Global("moduleWorkerError")
	ranValue, _ := r.Global("classicRan")
	if errValue.Str == "" {
		t.Fatalf("module worker did not report an error; classicRan=%v", ranValue)
	}
	if ranValue.Str != "" {
		t.Fatalf("module worker ran as a classic worker: %q", ranValue.Str)
	}
}

func TestWorkerInheritsWebSocketDialer(t *testing.T) {
	conn := &mockWSConn{}
	r, err := js.New(js.Options{
		URL:             "https://example.com/page.html",
		WebSocketDialer: &mockWSDialer{conn: conn},
		WorkerScriptFetcher: func(string) ([]byte, error) {
			return []byte(`onmessage = function() { postMessage(typeof WebSocket); };`), nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer r.Close()
	if err := r.Run(`
		var wsTypeInWorker = '';
		var worker = new Worker('worker.js');
		worker.onmessage = function(event) { wsTypeInWorker = event.data; };
		worker.postMessage('start');
	`, "page.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r.Tick()
		if value, ok := r.Global("wsTypeInWorker"); ok && value.Str != "" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	value, _ := r.Global("wsTypeInWorker")
	if value.Str != "function" {
		t.Fatalf("typeof WebSocket inside worker = %q, want %q", value.Str, "function")
	}
}
