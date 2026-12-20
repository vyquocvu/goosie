package engine_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
)

func newModuleRuntime(t *testing.T, pageURL string) *js.Runtime {
	t.Helper()
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })
	return rt
}

func modulePage(moduleURL string) string {
	return `<!doctype html><script type="module" src="` + moduleURL + `"></script>`
}

func moduleErrorText(errs []engine.ScriptError) string {
	parts := make([]string, len(errs))
	for i, err := range errs {
		parts[i] = err.String()
	}
	return strings.Join(parts, "\n")
}

func TestCrossOriginModuleLoadsThroughOpaqueScriptFetch(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	const moduleURL = "https://sdk.example.net/statics/marfeel-sdk.js?id=8312"
	rt := newModuleRuntime(t, pageURL)
	fetched := false
	fetch := func(base, target string) ([]byte, error) {
		if target != moduleURL {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		fetched = true
		return []byte(`window.crossOriginModuleRan = "ran";`), nil
	}
	sess, err := engine.NewSession(modulePage(moduleURL), nil, 320, engine.WithJS(rt), engine.WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if errs := sess.ScriptErrors(); len(errs) != 0 {
		t.Fatalf("cross-origin module reported script errors: %s", moduleErrorText(errs))
	}
	if !fetched {
		t.Fatal("cross-origin module was not fetched")
	}
	if got, evalErr := rt.Evaluate(`window.crossOriginModuleRan`); evalErr != nil || got != "ran" {
		t.Fatalf("crossOriginModuleRan = %q, err = %v", got, evalErr)
	}
}

func httpHeaderModuleFetcher(t *testing.T) engine.ModuleFetcher {
	t.Helper()
	return func(base, target string) (engine.ModuleFetchResult, error) {
		resp, err := http.Get(target)
		if err != nil {
			return engine.ModuleFetchResult{}, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return engine.ModuleFetchResult{}, err
		}
		headers := make(map[string]string, len(resp.Header))
		for name, values := range resp.Header {
			if len(values) > 0 {
				headers[name] = values[0]
			}
		}
		return engine.ModuleFetchResult{Body: body, Headers: headers, URL: target, StatusCode: resp.StatusCode}, nil
	}
}

func TestModuleFetchChecksCORSResponseHeaders(t *testing.T) {
	const pageOrigin = "http://localhost"
	const pageURL = pageOrigin + "/index.html"
	cases := []struct {
		name        string
		allowOrigin string
		contentType string
		wantError   string
		wantRun     bool
	}{
		{name: "wildcard allow origin", allowOrigin: "*", contentType: "application/javascript; charset=utf-8", wantRun: true},
		{name: "matching allow origin", allowOrigin: pageOrigin, contentType: "text/javascript", wantRun: true},
		{name: "missing allow origin", contentType: "application/javascript", wantError: "CORS response refused"},
		{name: "foreign allow origin", allowOrigin: "https://other.example", contentType: "application/javascript", wantError: "CORS response refused"},
		{name: "non javascript mime", allowOrigin: "*", contentType: "text/html", wantError: "JavaScript MIME type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.allowOrigin != "" {
					w.Header().Set("Access-Control-Allow-Origin", tc.allowOrigin)
				}
				w.Header().Set("Content-Type", tc.contentType)
				fmt.Fprint(w, `window.crossOriginModuleRan = "ran";`)
			}))
			defer server.Close()
			rt := newModuleRuntime(t, pageURL)
			sess, err := engine.NewSession(modulePage(server.URL+"/marfeel-sdk.js?id=8312"), nil, 320,
				engine.WithJS(rt),
				engine.WithScripts(pageURL, nil),
				engine.WithModuleFetcher(httpHeaderModuleFetcher(t)))
			if err != nil {
				t.Fatal(err)
			}
			defer sess.Close()
			errs := sess.ScriptErrors()
			if tc.wantError != "" {
				if !strings.Contains(moduleErrorText(errs), tc.wantError) {
					t.Fatalf("script errors = %q, want %q", moduleErrorText(errs), tc.wantError)
				}
				return
			}
			if len(errs) != 0 {
				t.Fatalf("module reported script errors: %s", moduleErrorText(errs))
			}
			if !tc.wantRun {
				return
			}
			if got, evalErr := rt.Evaluate(`window.crossOriginModuleRan`); evalErr != nil || got != "ran" {
				t.Fatalf("crossOriginModuleRan = %q, err = %v", got, evalErr)
			}
		})
	}
}
