package engine_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
)

func largeModuleEntrySource(statements int) string {
	var source strings.Builder
	source.WriteString("import {base} from \"/dep.js\";\n")
	source.WriteString("if (base) {\n")
	for i := 0; i < statements; i++ {
		fmt.Fprintf(&source, "const box%d = {list: [%d, \"s\"], flag: true};\n", i, i)
	}
	source.WriteString("}\n")
	source.WriteString("window.__moduleGraphValue = base + 2;\n")
	return source.String()
}

func TestLargeModuleGraphStaysWithinFetchBudget(t *testing.T) {
	rt, err := js.New(js.Options{URL: "https://example.test/"})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	modules := map[string]string{
		"https://example.test/entry.js": largeModuleEntrySource(6000),
		"https://example.test/dep.js":   "export const base = 7;",
	}
	var mu sync.Mutex
	fetches := map[string]int{}
	fetcher := func(base, src string) ([]byte, error) {
		mu.Lock()
		fetches[src]++
		mu.Unlock()
		body, ok := modules[src]
		if !ok {
			return nil, fmt.Errorf("unexpected module fetch %q from %q", src, base)
		}
		return []byte(body), nil
	}
	html := `<html><body><script type="module" src="/entry.js"></script></body></html>`
	sess, err := engine.NewSession(html, nil, 800,
		engine.WithJS(rt), engine.WithScripts("https://example.test/", fetcher))
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	if errs := sess.ScriptErrors(); len(errs) != 0 {
		t.Fatalf("large module graph produced script errors: %v", errs)
	}
	value, ok := rt.Global("__moduleGraphValue")
	if !ok || value.Kind != js.KindNumber || value.Num != 9 {
		t.Fatalf("__moduleGraphValue = %+v (present %v), want 9", value, ok)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, url := range []string{"https://example.test/entry.js", "https://example.test/dep.js"} {
		if fetches[url] != 1 {
			t.Fatalf("module %s fetched %d times, want 1 (fetches: %v)", url, fetches[url], fetches)
		}
	}
}

func TestModuleFetchBudgetStartsAtFirstModuleRequest(t *testing.T) {
	if testing.Short() {
		t.Skip("spends the shared script deadline before the module phase")
	}
	const pageURL = "https://example.test/index.html"
	fetch := func(base, target string) ([]byte, error) {
		switch target {
		case "https://example.test/blocking.js":
			time.Sleep(engine.ScriptFetchBudget + 250*time.Millisecond)
			return []byte(`window.blockingRan = true;`), nil
		case "https://example.test/entry.js":
			return []byte(`import { label } from "./dep.js"; window.moduleLabel = label;`), nil
		case "https://example.test/dep.js":
			return []byte(`export const label = "module-ran";`), nil
		}
		return nil, fmt.Errorf("unexpected script fetch %q from %q", target, base)
	}
	html := `<!doctype html><html><body><script defer src="/blocking.js"></script><script type="module" src="/entry.js"></script></body></html>`
	rt, err := js.New(js.Options{URL: pageURL})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	sess, err := engine.NewSession(html, nil, 320, engine.WithJS(rt), engine.WithScripts(pageURL, fetch))
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if errs := sess.ScriptErrors(); len(errs) != 0 {
		t.Fatalf("module phase inherited an exhausted budget: %v", errs)
	}
	if got, evalErr := rt.Evaluate(`window.moduleLabel`); evalErr != nil || got != "module-ran" {
		t.Fatalf("moduleLabel = %q, err = %v", got, evalErr)
	}
}
