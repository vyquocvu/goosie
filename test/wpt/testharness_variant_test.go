package wpt

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDiscoverTestsCollectsSubsetMetaVariants(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "dom", "events")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fixtures := map[string]string{
		"multi.html": `<!doctype html>
<meta name="variant" content="?include=alpha"/>
<meta content="?include=beta" name="variant"/>
<meta name="variant" content="?include=alpha"/>
<meta name="variant" content="?file=plain"/>
<meta name="variant" content='?exclude=gamma'/>
<meta name="viewport" content="?include=not-a-variant"/>
<script src="/resources/testharness.js"></script>`,
		"single.html": `<!doctype html>
<meta name="variant" content="?exclude=only"/>
<script src="/resources/testharness.js"></script>`,
		"plain.html": `<!doctype html>
<meta name="variant" content="?file=adoption01"/>
<script src="/resources/testharness.js"></script>`,
		"ref.html": `<!doctype html>
<meta name="variant" content="?include=alpha"/>
<meta name="variant" content="?include=beta"/>
<link rel="match" href="ref-ref.html">`,
		"ref-ref.html": `<!doctype html><p>reference</p>`,
	}
	for name, source := range fixtures {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tests, err := DiscoverTests(root, filepath.Join("dom", "events"), nil)
	if err != nil {
		t.Fatal(err)
	}
	byBase := make(map[string]DiscoveredTest, len(tests))
	for _, test := range tests {
		byBase[filepath.Base(test.Path)] = test
	}
	wantMulti := []string{"?include=alpha", "?include=beta", "?exclude=gamma"}
	if got := byBase["multi.html"].Variants; !reflect.DeepEqual(got, wantMulti) {
		t.Errorf("multi.html variants = %v, want %v", got, wantMulti)
	}
	if got := byBase["single.html"].Variants; !reflect.DeepEqual(got, []string{"?exclude=only"}) {
		t.Errorf("single.html variants = %v, want one discovered variant", got)
	}
	if got := byBase["plain.html"].Variants; len(got) != 0 {
		t.Errorf("plain.html variants = %v, want none for a non-subset query", got)
	}
	if got := byBase["ref.html"].Variants; len(got) != 0 {
		t.Errorf("ref.html variants = %v, want none for a reftest", got)
	}
}

func TestTestHarnessVariantQueriesPrecedence(t *testing.T) {
	configured := []string{"?configured-a", "?configured-b"}
	discovered := []string{"?include=alpha", "?include=beta"}
	for _, tc := range []struct {
		name       string
		configured []string
		discovered []string
		want       []string
	}{
		{name: "configured wins", configured: configured, discovered: discovered, want: configured},
		{name: "discovered multi", discovered: discovered, want: discovered},
		{name: "discovered single stays bare", discovered: discovered[:1]},
		{name: "discovered empty stays bare"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := testHarnessVariantQueries(tc.configured, tc.discovered); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("testHarnessVariantQueries(%v, %v) = %v, want %v", tc.configured, tc.discovered, got, tc.want)
			}
		})
	}
}

func TestWPTTestHarnessRunnerRunsEachIncludeVariantOnFreshLoad(t *testing.T) {
	root := t.TempDir()
	testDir := filepath.Join(root, "dom", "events")
	resourceDir := filepath.Join(root, "resources")
	if err := os.MkdirAll(testDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(resourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	harness := `var __tests = [];
function assert_equals(actual, expected, message) {
  if (actual !== expected) throw new Error(message + ": got " + actual + ", want " + expected);
}
function test(callback, name) {
  var result = {name: name, status: 0, message: ""};
  try { callback(); } catch (error) { result.status = 1; result.message = String(error); }
  __tests.push(result);
}
function add_completion_callback(callback) {
  window.addEventListener("load", function () { callback(__tests, {status: 0}); });
}`
	if err := os.WriteFile(filepath.Join(resourceDir, "testharness.js"), []byte(harness), 0o644); err != nil {
		t.Fatal(err)
	}
	page := `<!doctype html>
<meta name="variant" content="?include=alpha"/>
<meta name="variant" content="?include=beta"/>
<script src="/resources/testharness.js"></script>
<script>
var seen = false;
function sub(key) {
  test(function () {
    assert_equals(seen, false, key + " runs on a fresh page");
    seen = true;
    assert_equals(location.search.indexOf("include=" + key) >= 0, true, key + " query is applied");
  }, key);
}
var match = /include=(alpha|beta)/.exec(location.search);
if (match) {
  sub(match[1]);
} else {
  sub("alpha");
  sub("beta");
}
</script>`
	if err := os.WriteFile(filepath.Join(testDir, "variants.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := NewRunner(Config{
		WPTDir:         root,
		Directories:    []string{"dom/events"},
		OutputDir:      filepath.Join(root, "results"),
		Timeout:        3,
		ViewportWidth:  800,
		ViewportHeight: 600,
	}).Run()
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || result.Passed != 1 {
		t.Fatalf("variant page result = total %d, passed %d; want 1, 1; results: %+v", result.Total, result.Passed, result.Results)
	}
	got := result.Results[0]
	if len(got.Variants) != 2 {
		t.Fatalf("variant page variants = %+v, want two per-variant loads", got.Variants)
	}
	wantQueries := []string{"?include=alpha", "?include=beta"}
	for i, variant := range got.Variants {
		if variant.Query != wantQueries[i] || variant.Status != "pass" {
			t.Errorf("variant %d = %+v, want query %q with status pass", i, variant, wantQueries[i])
		}
	}
}
