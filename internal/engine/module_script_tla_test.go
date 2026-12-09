package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestModuleTopLevelAwaitDetection(t *testing.T) {
	cases := []struct {
		src  string
		want bool
	}{
		{`await x;`, true},
		{`const v = await x;`, true},
		{`if (x) { await y; }`, true},
		{`while (x) { await y; }`, true},
		{"const s = `${await x}`;", true},
		{`for await (const x of y) {}`, true},
		{`try { await x; } catch (e) {}`, true},
		{`const f = () => {}; await x;`, true},
		{`async function f(){ await x; }`, false},
		{`const f = async () => { await x; };`, false},
		{`const f = async () => await x;`, false},
		{`const o = { async m(){ await x; } };`, false},
		{`const o = { m: async function(){ await x; } };`, false},
		{`class A { async m(){ await x; } }`, false},
		{`const y = x.await;`, false},
		{`const o = { await: 1 };`, false},
		{`const v = 1;`, false},
	}
	for _, tc := range cases {
		tokens, err := lexModule(tc.src)
		if err != nil {
			t.Fatalf("lex %q: %v", tc.src, err)
		}
		if got := moduleHasTopLevelAwait(tokens); got != tc.want {
			t.Fatalf("moduleHasTopLevelAwait(%q) = %v, want %v", tc.src, got, tc.want)
		}
	}
}

func TestStaticImportWaitsForTopLevelAwaitDependency(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		if target != "https://example.test/dep.js" {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		return []byte(`window.__order.push("dep-start");
await window.__depGate;
window.__order.push("dep-end");
export const value = "dep-value";`), nil
	}
	s, err := NewSession(`<!doctype html><script>
window.__order = [];
window.__depGate = new Promise(function(res){ window.__releaseDep = res; });
</script><script type="module">
import { value } from "./dep.js";
window.__order.push("importer");
window.depValue = value;
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `window.__order.join(",")`, "dep-start")
	evalWindowString(t, rt, `typeof window.depValue`, "undefined")
	if err := rt.Run(`window.__releaseDep();`, "test"); err != nil {
		t.Fatal(err)
	}
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `window.__order.join(",")`, "dep-start,dep-end,importer")
	evalWindowString(t, rt, `window.depValue`, "dep-value")
	if s.ScriptErrorCount() != 0 {
		t.Fatalf("script errors = %v, want none", s.ScriptErrors())
	}
}

func TestTopLevelAwaitRejectionFailsImporterButDocumentLives(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		if target != "https://example.test/boom.js" {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		return []byte(`window.__order.push("boom-start");
await Promise.resolve();
throw new Error("dep-boom");`), nil
	}
	s, err := NewSession(`<!doctype html><script>
window.__order = [];
</script><script type="module">
import "./boom.js";
window.__order.push("importer");
</script><script type="module">
window.__order.push("after-module");
window.afterRan = true;
</script><script>
window.__order.push("after-classic");
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `typeof window.afterRan`, "boolean")
	got, evalErr := rt.Evaluate(`window.__order.join(",")`)
	if evalErr != nil || strings.Contains(got, "importer") {
		t.Fatalf("order = %q, err = %v; importer must not run", got, evalErr)
	}
	if !strings.Contains(got, "boom-start") || !strings.Contains(got, "after-module") || !strings.Contains(got, "after-classic") {
		t.Fatalf("order = %q, want boom-start, after-module and after-classic", got)
	}
	if s.ScriptErrorCount() != 1 {
		t.Fatalf("script errors = %v, want exactly one dep-boom error", s.ScriptErrors())
	}
	if msg := s.ScriptErrors()[0].Message; !strings.Contains(msg, "dep-boom") {
		t.Fatalf("script error = %q, want dep-boom", msg)
	}
}

func TestDynamicImportWaitsForTopLevelAwaitTarget(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		if target != "https://example.test/dep.js" {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		return []byte(`window.__order.push("dep-start");
await window.__depGate;
window.__order.push("dep-end");
export const value = "dyn-dep-value";`), nil
	}
	s, err := NewSession(`<!doctype html><script>
window.__order = [];
window.__depGate = new Promise(function(res){ window.__releaseDep = res; });
import("./dep.js").then(function(m){
	window.__order.push("then");
	window.dynValue = m.value;
});
window.afterImportCall = "sync";
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `window.afterImportCall`, "sync")
	evalWindowString(t, rt, `window.__order.join(",")`, "")
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `window.__order.join(",")`, "dep-start")
	evalWindowString(t, rt, `typeof window.dynValue`, "undefined")
	if err := rt.Run(`window.__releaseDep();`, "test"); err != nil {
		t.Fatal(err)
	}
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `window.__order.join(",")`, "dep-start,dep-end,then")
	evalWindowString(t, rt, `window.dynValue`, "dyn-dep-value")
	if s.ScriptErrorCount() != 0 {
		t.Fatalf("script errors = %v, want none", s.ScriptErrors())
	}
}

func TestIndependentTopLevelAwaitModulesSettleInReleaseOrder(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSession(`<!doctype html><script>
window.__order = [];
window.__gateA = new Promise(function(r){ window.__releaseA = r; });
window.__gateB = new Promise(function(r){ window.__releaseB = r; });
</script><script type="module">
window.__order.push("start-a");
await window.__gateA;
window.__order.push("end-a");
</script><script type="module">
window.__order.push("start-b");
await window.__gateB;
window.__order.push("end-b");
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `window.__order.join(",")`, "start-a,start-b")
	if err := rt.Run(`window.__releaseB();`, "test"); err != nil {
		t.Fatal(err)
	}
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `window.__order.join(",")`, "start-a,start-b,end-b")
	if err := rt.Run(`window.__releaseA();`, "test"); err != nil {
		t.Fatal(err)
	}
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `window.__order.join(",")`, "start-a,start-b,end-b,end-a")
	if s.ScriptErrorCount() != 0 {
		t.Fatalf("script errors = %v, want none", s.ScriptErrors())
	}
}

func TestTopLevelAwaitNeverSettlingTimesOut(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL, Timeout: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		if target != "https://example.test/hang.js" {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		return []byte(`await new Promise(function(){});`), nil
	}
	s, err := NewSession(`<!doctype html><script type="module">
import "./hang.js";
window.importerRan = true;
</script><script type="module">
window.afterRan = true;
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `typeof window.importerRan`, "undefined")
	time.Sleep(300 * time.Millisecond)
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `typeof window.importerRan`, "undefined")
	evalWindowString(t, rt, `typeof window.afterRan`, "boolean")
	if s.ScriptErrorCount() != 1 {
		t.Fatalf("script errors = %v, want exactly one timeout error", s.ScriptErrors())
	}
	if msg := s.ScriptErrors()[0].Message; !strings.Contains(msg, "interrupted") {
		t.Fatalf("script error = %q, want interrupted", msg)
	}
}

func TestNestedAsyncAwaitKeepsModuleSynchronous(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		if target != "https://example.test/dep.js" {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		return []byte(`export async function load(){ await Promise.resolve(1); return "nested-value"; }
export const plain = "plain-value";`), nil
	}
	s, err := NewSession(`<!doctype html><script type="module">
import { load, plain } from "./dep.js";
window.plainValue = plain;
load().then(function(v){ window.nestedValue = v; });
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `window.plainValue`, "plain-value")
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `window.nestedValue`, "nested-value")
	if s.ScriptErrorCount() != 0 {
		t.Fatalf("script errors = %v, want none", s.ScriptErrors())
	}
}
