package engine

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
)

func pumpModuleTicks(rt *js.Runtime) {
	for i := 0; i < 8; i++ {
		rt.Tick()
	}
}

func evalWindowString(t *testing.T, rt *js.Runtime, expr, want string) {
	t.Helper()
	got, err := rt.Evaluate(expr)
	if err != nil || got != want {
		t.Fatalf("%s = %q, err = %v; want %q", expr, got, err, want)
	}
}

func TestModuleImportMetaURLAndResolve(t *testing.T) {
	const pageURL = "https://example.test/dir/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		if target != "https://example.test/dir/dep.js" {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		return []byte(`export const depMeta = import.meta.url;`), nil
	}
	s, err := NewSession(`<!doctype html><script type="module">
import { depMeta } from "./dep.js";
window.depMeta = depMeta;
window.metaURL = import.meta.url;
window.metaResolved = import.meta.resolve("./other.js");
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `window.metaURL`, pageURL)
	evalWindowString(t, rt, `window.depMeta`, "https://example.test/dir/dep.js")
	evalWindowString(t, rt, `window.metaResolved`, "https://example.test/dir/other.js")
}

func TestDynamicImportFromClassicScriptResolvesOnTick(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		if base != pageURL || target != "https://example.test/chunk.js" {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		return []byte(`export const msg = "hello-chunk";`), nil
	}
	s, err := NewSession(`<!doctype html><div id="out"></div><script>
window.afterImportCall = "sync";
import("./chunk.js").then(function(m){
	window.chunkMsg = m.msg;
	document.getElementById("out").textContent = m.msg;
});
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `window.afterImportCall`, "sync")
	evalWindowString(t, rt, `typeof window.chunkMsg`, "undefined")
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `window.chunkMsg`, "hello-chunk")
	evalWindowString(t, rt, `document.getElementById("out").textContent`, "hello-chunk")
}

func TestDynamicImportFromExternalModuleAsyncAwait(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		switch target {
		case "https://example.test/dir/main.js":
			return []byte(`async function load(){ const m = await import("./chunk.js"); document.getElementById("out").textContent = m.msg; window.loadedDefault = m.default; } load(); window.moduleRan = true;`), nil
		case "https://example.test/dir/chunk.js":
			if base != "https://example.test/dir/main.js" {
				t.Fatalf("dynamic import base = %q, want calling module url", base)
			}
			return []byte(`export const msg = "async-chunk"; export default "def-value";`), nil
		}
		t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		return nil, nil
	}
	s, err := NewSession(`<!doctype html><div id="out"></div><script type="module" src="/dir/main.js"></script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `window.moduleRan`, "true")
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `document.getElementById("out").textContent`, "async-chunk")
	evalWindowString(t, rt, `window.loadedDefault`, "def-value")
}

func TestDynamicImportSharesInstanceWithStaticImport(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetches := 0
	fetch := func(base, target string) ([]byte, error) {
		if target != "https://example.test/counter.js" {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		fetches++
		return []byte(`export let count = 0; export function inc(){ count++; }`), nil
	}
	s, err := NewSession(`<!doctype html><script>
import("./counter.js").then(function(m){
	window.sameFn = window.staticInc === m.inc;
	m.inc();
	window.staticInc();
	window.sharedCount = String(m.count);
});
</script><script type="module">
import { inc } from "./counter.js";
window.staticInc = inc;
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `window.sharedCount`, "2")
	evalWindowString(t, rt, `window.sameFn`, "true")
	if fetches != 1 {
		t.Fatalf("counter module fetched %d times, want 1", fetches)
	}
}

func TestDynamicImportFailureRejectsWithoutKillingScript(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		return nil, errors.New("missing chunk")
	}
	s, err := NewSession(`<!doctype html><script>
import("./missing.js").then(function(){ window.badThen = true; }, function(e){
	window.rejectedName = e && e.name;
	window.rejectedText = String(e);
});
window.afterImport = "continued";
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `window.afterImport`, "continued")
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `window.rejectedName`, "TypeError")
	evalWindowString(t, rt, `typeof window.badThen`, "undefined")
	got, evalErr := rt.Evaluate(`window.rejectedText`)
	if evalErr != nil || !strings.Contains(got, "missing.js") {
		t.Fatalf("rejected text = %q, err = %v; want it to name the missing module", got, evalErr)
	}
	evalWindowString(t, rt, `window.afterImport`, "continued")
}

func TestImportMapBareSpecifierAndPrefix(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetches := map[string]int{}
	var fetchMu sync.Mutex
	fetch := func(base, target string) ([]byte, error) {
		fetchMu.Lock()
		fetches[target]++
		fetchMu.Unlock()
		switch target {
		case "https://example.test/vendor/bare.js":
			return []byte(`export const v = "bare-value";`), nil
		case "https://example.test/vendor/lib/thing.js":
			return []byte(`export const v = "prefixed-value";`), nil
		}
		t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		return nil, nil
	}
	s, err := NewSession(`<!doctype html><script type="importmap">{"imports":{"bare-lib":"/vendor/bare.js","lib/":"/vendor/lib/"}}</script><script type="module">
import { v as bareV } from "bare-lib";
import { v as prefV } from "lib/thing.js";
window.bareV = bareV;
window.prefV = prefV;
import("bare-lib").then(function(m){ window.dynBare = m.v; });
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `window.bareV`, "bare-value")
	evalWindowString(t, rt, `window.prefV`, "prefixed-value")
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `window.dynBare`, "bare-value")
	if fetches["https://example.test/vendor/bare.js"] != 1 {
		t.Fatalf("bare module fetches = %v, want exactly one fetch of the mapped url", fetches)
	}
}

func TestImportMapAfterFirstModuleHasNoEffect(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetchedBare := false
	fetch := func(base, target string) ([]byte, error) {
		if target == "https://example.test/vendor/bare.js" {
			fetchedBare = true
		}
		return nil, errors.New("unexpected fetch " + target)
	}
	s, err := NewSession(`<!doctype html><script type="module">
import { v } from "bare-lib";
window.lateMapV = v;
</script><script type="importmap">{"imports":{"bare-lib":"/vendor/bare.js"}}</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `typeof window.lateMapV`, "undefined")
	if fetchedBare {
		t.Fatalf("importmap placed after the first module script was applied")
	}
	if s.ScriptErrorCount() == 0 {
		t.Fatalf("bare import without an effective importmap should record a script error")
	}
}

func TestImportMapInvalidJSONSkippedForLaterValidBlock(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		if target != "https://example.test/vendor/bare.js" {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		return []byte(`export const v = "valid-after-invalid";`), nil
	}
	s, err := NewSession(`<!doctype html><script type="importmap">{"imports":{</script><script type="importmap">{"imports":{"bare-lib":"/vendor/bare.js"}}</script><script type="module">
import { v } from "bare-lib";
window.validAfterInvalid = v;
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `window.validAfterInvalid`, "valid-after-invalid")
}

func TestModuleNamespaceSpreadOfRenamedReExportShim(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		switch target {
		case "https://example.test/impl.js":
			return []byte(`const implValue = "shimmed-value"; export { implValue as t };`), nil
		case "https://example.test/shim.js":
			return []byte(`export { t as default } from "./impl.js";`), nil
		case "https://example.test/chain.js":
			return []byte(`export { default as renamed } from "./shim.js";`), nil
		}
		t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		return nil, nil
	}
	s, err := NewSession(`<!doctype html><script type="module">
import * as routeMain from "./shim.js";
import * as chained from "./chain.js";
import def from "./shim.js";
import { renamed } from "./chain.js";
window.directDefault = def;
window.directRenamed = renamed;
const route1 = {...routeMain};
const route2 = {...chained};
window.spreadDefault = route1.default;
window.spreadRenamed = route2.renamed;
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := s.ScriptErrorCount(); got != 0 {
		t.Fatalf("script errors = %d, want 0: %v", got, s.ScriptErrors())
	}
	evalWindowString(t, rt, `window.directDefault`, "shimmed-value")
	evalWindowString(t, rt, `window.directRenamed`, "shimmed-value")
	evalWindowString(t, rt, `window.spreadDefault`, "shimmed-value")
	evalWindowString(t, rt, `window.spreadRenamed`, "shimmed-value")
}

func TestModuleMissingExportStillLinkError(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		switch target {
		case "https://example.test/impl.js":
			return []byte(`export const t = "impl-value";`), nil
		case "https://example.test/badshim.js":
			return []byte(`export { nope as default } from "./impl.js";`), nil
		}
		t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		return nil, nil
	}
	s, err := NewSession(`<!doctype html><script type="module">
import { missing } from "./impl.js";
window.missingValue = missing;
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `typeof window.missingValue`, "undefined")
	foundMissing := false
	for _, scriptErr := range s.ScriptErrors() {
		if strings.Contains(scriptErr.Message, `module does not provide export "missing"`) {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatalf("script errors = %v, want missing export link error", s.ScriptErrors())
	}
	rt2, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := NewSession(`<!doctype html><script type="module">
import def from "./badshim.js";
window.badDefault = def;
</script>`, nil, 320, WithJS(rt2), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	evalWindowString(t, rt2, `typeof window.badDefault`, "undefined")
	foundReexport := false
	for _, scriptErr := range s2.ScriptErrors() {
		if strings.Contains(scriptErr.Message, `module does not provide re-export "nope"`) {
			foundReexport = true
		}
	}
	if !foundReexport {
		t.Fatalf("script errors = %v, want missing re-export link error", s2.ScriptErrors())
	}
}
