package js_test

import (
	"errors"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func newLoadedRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	r, err := js.New(js.Options{
		DOM:     domtest.Parse(`<!doctype html><html><head></head><body></body></html>`),
		URL:     "https://page.example.test/index.html",
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	r.FireDocumentDOMContentLoaded()
	r.FireDocumentLoad()
	return r
}

func tickUntil(t *testing.T, r *js.Runtime, expr string, want string) {
	t.Helper()
	got := ""
	for i := 0; i < 64; i++ {
		if got, _ = r.Evaluate(expr); got == want {
			return
		}
		r.Tick()
	}
	t.Fatalf("%s = %q after ticks; want %q", expr, got, want)
}

func TestDynamicModuleScriptLoadEventAfterDocumentLoad(t *testing.T) {
	r := newLoadedRuntime(t)
	var specs []string
	var referrers []string
	r.SetDynamicImportHandler(func(spec, referrer string) (string, error) {
		specs = append(specs, spec)
		referrers = append(referrers, referrer)
		return "({ ok: true })", nil
	})
	if err := r.Run(`
		window.events = [];
		var s = document.createElement('script');
		s.type = 'module';
		s.src = 'https://cdn.example.test/chunk.js';
		s.onload = function() { window.events.push('load'); };
		s.onerror = function() { window.events.push('error'); };
		document.body.appendChild(s);
	`, "dynamic-module.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	tickUntil(t, r, `window.events.join(',')`, "load")
	if len(specs) != 1 || specs[0] != "https://cdn.example.test/chunk.js" {
		t.Fatalf("import specs = %v", specs)
	}
	if len(referrers) != 1 || referrers[0] != "https://page.example.test/index.html" {
		t.Fatalf("import referrers = %v", referrers)
	}
}

func TestDynamicModuleScriptErrorEvent(t *testing.T) {
	r := newLoadedRuntime(t)
	r.SetDynamicImportHandler(func(spec, referrer string) (string, error) {
		return "", errors.New("chunk unavailable")
	})
	if err := r.Run(`
		window.events = [];
		var s = document.createElement('script');
		s.type = 'module';
		s.src = 'https://cdn.example.test/missing.js';
		s.onload = function() { window.events.push('load'); };
		s.onerror = function() { window.events.push('error'); };
		document.body.appendChild(s);
	`, "dynamic-module-error.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	tickUntil(t, r, `window.events.join(',')`, "error")
}

func TestDynamicModuleScriptPendingImportRetries(t *testing.T) {
	r := newLoadedRuntime(t)
	calls := 0
	r.SetDynamicImportHandler(func(spec, referrer string) (string, error) {
		calls++
		if calls < 3 {
			return "", js.ErrDynamicImportPending
		}
		return "({ ok: true })", nil
	})
	if err := r.Run(`
		window.events = [];
		var s = document.createElement('script');
		s.type = 'module';
		s.src = 'https://cdn.example.test/slow.js';
		s.onload = function() { window.events.push('load'); };
		s.onerror = function() { window.events.push('error'); };
		document.body.appendChild(s);
	`, "dynamic-module-pending.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	tickUntil(t, r, `window.events.join(',')`, "load")
	if calls < 3 {
		t.Fatalf("handler calls = %d, want at least 3", calls)
	}
}

func TestDynamicModuleScriptBeforeDocumentLoadStaysWithParser(t *testing.T) {
	r, err := js.New(js.Options{
		DOM:     domtest.Parse(`<!doctype html><html><head></head><body></body></html>`),
		URL:     "https://page.example.test/index.html",
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer r.Close()
	imported := 0
	r.SetDynamicImportHandler(func(spec, referrer string) (string, error) {
		imported++
		return "({ ok: true })", nil
	})
	if err := r.Run(`
		var s = document.createElement('script');
		s.type = 'module';
		s.src = 'https://cdn.example.test/early.js';
		document.body.appendChild(s);
	`, "dynamic-module-early.js"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for i := 0; i < 16; i++ {
		r.Tick()
	}
	if imported != 0 {
		t.Fatalf("module imported %d times before document load; parser owns it", imported)
	}
}
