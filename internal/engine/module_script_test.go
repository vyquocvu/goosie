package engine

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
)

func TestStaticDefaultImportModuleRunsWithModuleScope(t *testing.T) {
	const pageURL = "https://example.test/forms/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(base, target string) ([]byte, error) {
		if base != pageURL || target != "https://example.test/forms/types.js" {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		return []byte(`export default ["text", "email"];`), nil
	}
	s, err := NewSession(`<!doctype html><script type="module">
import types from "./types.js";
const moduleOnly = types.join(",");
window.moduleResult = moduleOnly;
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := rt.Evaluate(`window.moduleResult`); err != nil || got != "text,email" {
		t.Fatalf("module result = %q, err = %v", got, err)
	}
	if got, evalErr := rt.Evaluate(`typeof moduleOnly`); evalErr != nil || got != "undefined" {
		t.Fatalf("module binding escaped its scope: %q, err=%v", got, evalErr)
	}
}

func TestNamespaceReExportImportKeepsNamespaceFlag(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]string{
		"https://example.test/named.js":    `export const named = "named";`,
		"https://example.test/reexport.js": `export * as bag from "./named.js";`,
	}
	fetch := func(base, target string) (ModuleFetchResult, error) {
		body, ok := modules[target]
		if !ok {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		return ModuleFetchResult{
			Body:       []byte(body),
			Headers:    map[string]string{"Content-Type": "text/javascript"},
			StatusCode: 200,
		}, nil
	}
	s, err := NewSession(`<!doctype html><script type="module">
import { bag } from "./reexport.js";
window.moduleBag = bag.named;
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, nil), WithModuleFetcher(fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := rt.Evaluate(`window.moduleBag`); err != nil || got != "named" {
		t.Fatalf("namespace re-export import = %q, err = %v; want %q", got, err, "named")
	}
}

func TestDynamicImportModuleExecutesAfterTick(t *testing.T) {
	rt, err := js.New(js.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	s := &Session{scriptRuntimeState: scriptRuntimeState{jsRT: rt}, scriptSourceState: scriptSourceState{scriptFetch: func(base, target string) ([]byte, error) {
		if target != "https://example.test/chunk.js" {
			t.Fatalf("unexpected module fetch base=%q url=%q", base, target)
		}
		return []byte(`export const msg = "chunked";`), nil
	}}}
	graphBytes, moduleCount := 0, 0
	err = s.executeDefaultImportModule(rt, `import("./chunk.js").then(function(m){ window.chunkMsg = m.msg; });`, "https://example.test/runtime.js", "runtime.js", time.Now().Add(time.Second), &graphBytes, &moduleCount)
	if err != nil {
		t.Fatalf("dynamic import error = %v", err)
	}
	rt.Tick()
	if got, evalErr := rt.Evaluate(`window.chunkMsg`); evalErr != nil || got != "chunked" {
		t.Fatalf("dynamic import result = %q, err = %v", got, evalErr)
	}
}

func TestModuleScriptSupportsNamedExportSyntax(t *testing.T) {
	rt, err := js.New(js.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	s := &Session{scriptRuntimeState: scriptRuntimeState{jsRT: rt}, scriptSourceState: scriptSourceState{scriptFetch: func(base, target string) ([]byte, error) {
		if target != "https://example.test/a.js" {
			t.Fatalf("unexpected module fetch %q", target)
		}
		return []byte(`export const answer = 42;`), nil
	}}}
	graphBytes, moduleCount := 0, 0
	deadline := time.Now().Add(time.Second)
	if err := s.executeDefaultImportModule(rt, `import { answer } from "./a.js"; window.moduleAnswer = answer;`, "https://example.test/main.js", "main.js", deadline, &graphBytes, &moduleCount); err != nil {
		t.Fatalf("named export was refused: %v", err)
	}
	got, err := rt.Evaluate(`window.moduleAnswer`)
	if err != nil || got != "42" {
		t.Fatalf("named import result = %q, err = %v", got, err)
	}
}

func moduleStarImports(prefix string, deps int) (string, string) {
	var imports strings.Builder
	aliases := make([]string, deps)
	for i := 0; i < deps; i++ {
		fmt.Fprintf(&imports, "import { v as a%d } from \"./%s%d.js\";\n", i, prefix, i)
		aliases[i] = fmt.Sprintf("a%d", i)
	}
	return imports.String(), strings.Join(aliases, "+")
}

func moduleStarFetch(t *testing.T, prefix string, deps int, counts map[string]int) func(string, string) ([]byte, error) {
	t.Helper()
	base := "https://example.test/"
	var mu sync.Mutex
	return func(_ string, target string) ([]byte, error) {
		mu.Lock()
		counts[target]++
		mu.Unlock()
		text := strings.TrimSuffix(strings.TrimPrefix(target, base+prefix), ".js")
		index, err := strconv.Atoi(text)
		if err != nil || index < 0 || index >= deps {
			t.Fatalf("unexpected star module fetch %q", target)
			return nil, nil
		}
		return []byte(`export const v = 1;`), nil
	}
}

func TestModuleGraphAdmissionAllows45And99Modules(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	for _, total := range []int{45, 99} {
		deps := total - 1
		counts := map[string]int{}
		imports, sum := moduleStarImports("m", deps)
		html := "<!doctype html><script type=\"module\">\n" + imports + "window.moduleTotal = " + sum + ";\n</script>"
		rt, err := js.New(js.Options{URL: pageURL})
		if err != nil {
			t.Fatal(err)
		}
		s, err := NewSession(html, nil, 320, WithJS(rt), WithScripts(pageURL, moduleStarFetch(t, "m", deps, counts)))
		if err != nil {
			t.Fatal(err)
		}
		evalWindowString(t, rt, `window.moduleTotal`, strconv.Itoa(deps))
		if s.ScriptErrorCount() != 0 {
			t.Fatalf("total %d script errors = %v", total, s.ScriptErrors())
		}
		if len(counts) != deps {
			t.Fatalf("total %d fetched %d modules, want %d", total, len(counts), deps)
		}
		for target, count := range counts {
			if count != 1 {
				t.Fatalf("total %d module %s fetched %d times, want 1", total, target, count)
			}
		}
		s.Close()
	}
}

func TestModuleGraphAdmissionRejects129thStaticModule(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	const deps = 128
	counts := map[string]int{}
	imports, sum := moduleStarImports("m", deps)
	html := "<!doctype html><script type=\"module\">\n" + imports + "window.moduleTotal = " + sum + ";\n</script>"
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSession(html, nil, 320, WithJS(rt), WithScripts(pageURL, moduleStarFetch(t, "m", deps, counts)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `typeof window.moduleTotal`, "undefined")
	found := false
	for _, scriptErr := range s.ScriptErrors() {
		if strings.Contains(scriptErr.Message, "128-module admission limit") {
			found = true
		}
	}
	if !found {
		t.Fatalf("script errors = %v, want 128-module admission limit", s.ScriptErrors())
	}
	if got := counts["https://example.test/m127.js"]; got != 0 {
		t.Fatalf("129th module fetched %d times, want 0", got)
	}
	if len(counts) != 127 {
		t.Fatalf("fetched %d modules before rejection, want 127", len(counts))
	}
}

func TestModuleGraphAdmissionRejects129thDynamicModule(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	const deps = 128
	counts := map[string]int{}
	bigImports, sum := moduleStarImports("d", deps)
	big := bigImports + "export const total = " + sum + ";"
	var fetchMu sync.Mutex
	fetch := func(_ string, target string) ([]byte, error) {
		fetchMu.Lock()
		counts[target]++
		fetchMu.Unlock()
		if target == "https://example.test/big.js" {
			return []byte(big), nil
		}
		text := strings.TrimSuffix(strings.TrimPrefix(target, "https://example.test/d"), ".js")
		index, err := strconv.Atoi(text)
		if err != nil || index < 0 || index >= deps || strings.HasPrefix(target, "https://example.test/dyn") {
			t.Fatalf("unexpected dynamic module fetch %q", target)
			return nil, nil
		}
		return []byte(`export const v = 1;`), nil
	}
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSession(`<!doctype html><script>
window.afterImport = "continued";
import("./big.js").then(function(){ window.dynOK = true; }, function(e){ window.dynErr = String(e); window.dynAlive = window.afterImport; });
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `window.afterImport`, "continued")
	evalWindowString(t, rt, `typeof window.dynErr`, "undefined")
	for i := 0; i < 100; i++ {
		rt.Tick()
		if got, evalErr := rt.Evaluate(`typeof window.dynErr`); evalErr == nil && got == "string" {
			break
		}
	}
	got, evalErr := rt.Evaluate(`window.dynErr`)
	if evalErr != nil || !strings.Contains(got, "128-module admission limit") {
		t.Fatalf("dynamic rejection = %q, err = %v; want 128-module admission limit", got, evalErr)
	}
	evalWindowString(t, rt, `typeof window.dynOK`, "undefined")
	evalWindowString(t, rt, `window.dynAlive`, "continued")
	if got := counts["https://example.test/d127.js"]; got != 0 {
		t.Fatalf("129th module fetched %d times, want 0", got)
	}
	if counts["https://example.test/big.js"] != 1 || len(counts) != 128 {
		t.Fatalf("fetched modules = %v, want big plus 127 deps", counts)
	}
}

func TestModuleDynamicImportExecutesLoadedModuleAfterStaticFailure(t *testing.T) {
	const pageURL = "https://example.test/index.html"
	counts := map[string]int{}
	var fetchMu sync.Mutex
	fetch := func(_ string, target string) ([]byte, error) {
		fetchMu.Lock()
		counts[target]++
		fetchMu.Unlock()
		switch target {
		case "https://example.test/a.js":
			return []byte(`throw new Error("a-boom");`), nil
		case "https://example.test/b.js":
			return []byte(`import { v } from "./shared.js"; window.bRan = v; export const bv = v;`), nil
		case "https://example.test/shared.js":
			return []byte(`export const v = "shared-value";`), nil
		}
		t.Fatalf("unexpected module fetch %q", target)
		return nil, nil
	}
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSession(`<!doctype html><script>
import("./b.js").then(function(m){ window.dynB = m.bv; });
</script><script type="module">
import "./a.js";
import "./b.js";
window.entryRan = true;
</script>`, nil, 320, WithJS(rt), WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evalWindowString(t, rt, `typeof window.entryRan`, "undefined")
	evalWindowString(t, rt, `typeof window.bRan`, "undefined")
	linker := s.moduleLinkers[rt]
	if linker == nil || linker.preparedRecords != len(linker.records) || len(linker.records) != 4 {
		t.Fatalf("linker prepared state = %#v, want prepared graph of 4 records", linker)
	}
	pumpModuleTicks(rt)
	evalWindowString(t, rt, `window.bRan`, "shared-value")
	evalWindowString(t, rt, `window.dynB`, "shared-value")
	if counts["https://example.test/shared.js"] != 1 || counts["https://example.test/b.js"] != 1 {
		t.Fatalf("module fetches = %v, want b and shared fetched once", counts)
	}
}
