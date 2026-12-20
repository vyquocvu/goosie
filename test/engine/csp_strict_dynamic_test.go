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

func TestCSPStrictDynamicDynamicFetchCarriesContext(t *testing.T) {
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

	var parserRefused, dynamicServed atomic.Int64
	staticFetch := func(base, src string) ([]byte, error) {
		if !policy.AllowsScript(src, pageURL) {
			parserRefused.Add(1)
			return nil, fmt.Errorf("script %q blocked by Content-Security-Policy", src)
		}
		return []byte("window.parserRan = true;"), nil
	}
	dynamicFetch := func(fetchCtx engine.ScriptFetchContext, base, src string) ([]byte, error) {
		if !fetchCtx.Dynamic {
			t.Errorf("dynamic insertion fetched %q without the dynamic context", src)
		}
		if !policy.AllowsDynamicScript(src, pageURL) {
			return nil, fmt.Errorf("script %q blocked by Content-Security-Policy", src)
		}
		dynamicServed.Add(1)
		return []byte("window.insertedRan = true;"), nil
	}
	html := `<html><body>
		<script src="` + parserURL + `"></script>
		<script type="module" nonce="` + nonce + `">
			var s = document.createElement('script');
			s.src = '` + insertedURL + `';
			document.body.appendChild(s);
		</script>
	</body></html>`
	sess, err := engine.NewSession(html, nil, 800,
		engine.WithJS(rt),
		engine.WithScripts(pageURL, staticFetch),
		engine.WithScriptFetchContext(dynamicFetch))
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
	if got := parserRefused.Load(); got != 1 {
		t.Fatalf("refused parser fetches = %d, want 1", got)
	}
	if got := dynamicServed.Load(); got != 1 {
		t.Fatalf("served dynamic fetches = %d, want 1", got)
	}
	if _, ok := rt.Global("parserRan"); ok {
		t.Error("a parser-inserted script without a nonce ran under 'strict-dynamic'")
	}
	if v, ok := rt.Global("insertedRan"); !ok || !v.Bool {
		t.Error("a script inserted by the nonce-authorized script did not run")
	}
}

func TestCSPStrictDynamicDynamicModuleFetchCarriesContext(t *testing.T) {
	const (
		pageURL = "https://page.example/"
		nonce   = "knownNonce"
		chunk   = "https://page.example/chunk.js"
	)
	policy := js.ParseCSP("script-src 'self' 'strict-dynamic' 'nonce-" + nonce + "'")
	rt, err := js.New(js.Options{URL: pageURL, CSP: policy})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })

	var served atomic.Int64
	staticFetch := func(base, src string) ([]byte, error) {
		return nil, fmt.Errorf("unexpected static fetch %q from %q", src, base)
	}
	dynamicFetch := func(fetchCtx engine.ScriptFetchContext, base, src string) ([]byte, error) {
		if !fetchCtx.Dynamic {
			t.Errorf("dynamic module insertion fetched %q without the dynamic context", src)
		}
		if !policy.AllowsDynamicScript(src, pageURL) {
			return nil, fmt.Errorf("module %q blocked by Content-Security-Policy", src)
		}
		served.Add(1)
		return []byte("window.chunkRan = true;"), nil
	}
	html := `<html><body>
		<script type="module" nonce="` + nonce + `">
			setTimeout(function(){
				var s = document.createElement('script');
				s.type = 'module';
				s.src = '` + chunk + `';
				document.body.appendChild(s);
			}, 0);
		</script>
	</body></html>`
	sess, err := engine.NewSession(html, nil, 800,
		engine.WithJS(rt),
		engine.WithScripts(pageURL, staticFetch),
		engine.WithScriptFetchContext(dynamicFetch))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Close() })

	for i := 0; i < 16; i++ {
		if v, ok := rt.Global("chunkRan"); ok && v.Bool {
			break
		}
		sess.PumpJS(800)
	}
	if got := served.Load(); got != 1 {
		t.Fatalf("served dynamic module fetches = %d, want 1", got)
	}
	if v, ok := rt.Global("chunkRan"); !ok || !v.Bool {
		t.Error("a module inserted by the nonce-authorized module did not run")
	}
}

func TestCSPDynamicInsertWithoutTrustIsRefused(t *testing.T) {
	const (
		pageURL = "https://page.example/"
		nonce   = "knownNonce"
		cross   = "https://cross.example/blocked.js"
		same    = "https://page.example/allowed.js"
	)
	policy := js.ParseCSP("script-src 'self' 'nonce-" + nonce + "'")
	rt, err := js.New(js.Options{URL: pageURL, CSP: policy})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })

	var dynamicCalls atomic.Int64
	staticFetch := func(base, src string) ([]byte, error) {
		return nil, fmt.Errorf("unexpected static fetch %q from %q", src, base)
	}
	dynamicFetch := func(fetchCtx engine.ScriptFetchContext, base, src string) ([]byte, error) {
		if !fetchCtx.Dynamic {
			t.Errorf("inserted script fetched %q without the dynamic context", src)
		}
		dynamicCalls.Add(1)
		if !policy.AllowsDynamicScript(src, pageURL) {
			return nil, fmt.Errorf("script %q blocked by Content-Security-Policy", src)
		}
		return []byte("window.allowedRan = true;"), nil
	}
	html := `<html><body>
		<script type="module" nonce="` + nonce + `">
			var cross = document.createElement('script');
			cross.src = '` + cross + `';
			document.body.appendChild(cross);
			var same = document.createElement('script');
			same.src = '` + same + `';
			document.body.appendChild(same);
		</script>
	</body></html>`
	sess, err := engine.NewSession(html, nil, 800,
		engine.WithJS(rt),
		engine.WithScripts(pageURL, staticFetch),
		engine.WithScriptFetchContext(dynamicFetch))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Close() })

	for i := 0; i < 16; i++ {
		if v, ok := rt.Global("allowedRan"); ok && v.Bool {
			break
		}
		sess.PumpJS(800)
	}
	if got := dynamicCalls.Load(); got != 1 {
		t.Fatalf("dynamic fetches = %d, want 1 (only the same-origin insertion)", got)
	}
	if _, ok := rt.Global("blockedRan"); ok {
		t.Error("a cross-origin dynamic insertion ran without a trusted source")
	}
	if v, ok := rt.Global("allowedRan"); !ok || !v.Bool {
		t.Error("a same-origin dynamic insertion did not run")
	}
}
