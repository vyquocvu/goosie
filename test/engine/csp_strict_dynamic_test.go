package engine_test

import (
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
)

func TestCSPStrictDynamicTrustsScriptsInsertedByNoncedScript(t *testing.T) {
	const (
		pageURL     = "https://page.example/"
		nonce       = "knownNonce"
		parserURL   = "https://cross.example/parser.js"
		insertedURL = "https://cross.example/inserted.js"
	)
	policy := js.ParseCSP("script-src 'self' 'strict-dynamic' 'nonce-" + nonce + "'")
	rt, err := js.New(js.Options{URL: pageURL, CSP: policy})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })

	var refused, served atomic.Int64
	fetcher := func(base, src string) ([]byte, error) {
		admitted := policy.AllowsScript(src, pageURL)
		if src == insertedURL {
			admitted = policy.AllowsDynamicScript(src, pageURL)
		}
		if !admitted {
			refused.Add(1)
			return nil, fmt.Errorf("script %q blocked by Content-Security-Policy", src)
		}
		served.Add(1)
		switch src {
		case parserURL:
			return []byte("window.parserRan = true;"), nil
		case insertedURL:
			return []byte("window.insertedRan = true;"), nil
		}
		return nil, fmt.Errorf("unexpected script %q from %q", src, base)
	}
	html := `<html><body>
		<script src="` + parserURL + `"></script>
		<script type="module" nonce="` + nonce + `">
			var s = document.createElement('script');
			s.src = '` + insertedURL + `';
			document.body.appendChild(s);
		</script>
	</body></html>`
	sess, err := engine.NewSession(html, nil, 800, engine.WithJS(rt), engine.WithScripts(pageURL, fetcher))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Close() })

	for i := 0; i < 16; i++ {
		if v, ok := rt.Global("insertedRan"); ok && v.Bool {
			break
		}
		sess.PumpJS(800)
	}
	if got := refused.Load(); got != 1 {
		t.Fatalf("refused fetches = %d, want 1 (the parser-inserted script without a nonce)", got)
	}
	if got := served.Load(); got != 1 {
		t.Fatalf("served fetches = %d, want 1 (the script inserted by the nonced script)", got)
	}
	if _, ok := rt.Global("parserRan"); ok {
		t.Error("a parser-inserted script without a nonce ran under 'strict-dynamic'")
	}
	if v, ok := rt.Global("insertedRan"); !ok || !v.Bool {
		t.Error("a script inserted by the nonce-authorized script did not run")
	}
	if policy.AllowsScript("https://cross.example/late-parser.js", pageURL) {
		t.Error("the parser path admitted a host source after the nonce-authorized script ran")
	}
	if !policy.AllowsDynamicScript("https://cross.example/late-dynamic.js", pageURL) {
		t.Error("the dynamic path stopped trusting insertions after the nonce-authorized script ran")
	}
}
