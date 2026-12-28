package chromecompat_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
)

type blinkManifest struct {
	Source     string           `json:"source"`
	Commit     string           `json:"commit"`
	PathPrefix string           `json:"path_prefix"`
	Tests      []blinkTestEntry `json:"tests"`
}

type blinkTestEntry struct {
	Path    string `json:"path"`
	Harness string `json:"harness"`
	SHA256  string `json:"sha256"`
	URL     string `json:"url"`
}

type blinkResult struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Message string `json:"message"`
}

const testharnessShimJS = `
(function() {
  window.__goosieBlinkResults = window.__goosieBlinkResults || [];
  function record(name, passed, msg) {
    window.__goosieBlinkResults.push({ name: String(name || "test"), passed: !!passed, message: String(msg || "") });
  }
  function fmt(v) {
    try { return JSON.stringify(v); } catch (e) { return String(v); }
  }
  function sameValue(a, b) {
    if (a === b) return true;
    if (typeof a === "number" && typeof b === "number" && isNaN(a) && isNaN(b)) return true;
    return false;
  }
  window.assert_equals = function(actual, expected, desc) {
    if (!sameValue(actual, expected)) {
      throw new Error((desc ? desc + ": " : "") + "expected " + fmt(expected) + " but got " + fmt(actual));
    }
  };
  window.assert_not_equals = function(actual, expected, desc) {
    if (sameValue(actual, expected)) {
      throw new Error((desc ? desc + ": " : "") + "expected value not equal to " + fmt(expected));
    }
  };
  window.assert_true = function(actual, desc) {
    if (actual !== true) {
      throw new Error((desc ? desc + ": " : "") + "expected true but got " + fmt(actual));
    }
  };
  window.assert_false = function(actual, desc) {
    if (actual !== false) {
      throw new Error((desc ? desc + ": " : "") + "expected false but got " + fmt(actual));
    }
  };
  window.assert_array_equals = function(actual, expected, desc) {
    if (!actual || !expected || actual.length !== expected.length) {
      throw new Error((desc ? desc + ": " : "") + "array lengths differ: got " + fmt(actual) + " want " + fmt(expected));
    }
    for (var i = 0; i < expected.length; i++) {
      if (!sameValue(actual[i], expected[i])) {
        throw new Error((desc ? desc + ": " : "") + "index " + i + " got " + fmt(actual[i]) + " want " + fmt(expected[i]));
      }
    }
  };
  window.assert_throws_js = function(ctor, fn, desc) {
    var threw = false;
    try { fn(); } catch (e) {
      threw = true;
      if (ctor && !(e instanceof ctor)) {
        throw new Error((desc ? desc + ": " : "") + "threw wrong error type: " + e);
      }
    }
    if (!threw) {
      throw new Error((desc ? desc + ": " : "") + "expected function to throw");
    }
  };
  window.assert_throws_dom = function(name, fn, desc) {
    var threw = false;
    try { fn(); } catch (e) {
      threw = true;
      if (e && e.name && e.name !== name) {
        throw new Error((desc ? desc + ": " : "") + "threw " + e.name + " want " + name);
      }
    }
    if (!threw) {
      throw new Error((desc ? desc + ": " : "") + "expected DOMException " + name);
    }
  };
  window.assert_unreached = function(desc) {
    throw new Error("Reached unreachable code" + (desc ? ": " + desc : ""));
  };
  window.test = function(fn, name) {
    try {
      fn();
      record(name, true, "");
    } catch (e) {
      record(name, false, e && e.message ? e.message : String(e));
    }
  };
  window.async_test = function(fn, name) {
    var t = {
      step: function(cb) { try { cb(); } catch (e) { record(name, false, e.message || String(e)); } },
      step_func: function(cb) { return function() { try { return cb.apply(this, arguments); } catch (e) { record(name, false, e.message || String(e)); } }; },
      step_func_done: function(cb) { return function() { try { if (cb) cb.apply(this, arguments); record(name, true, ""); } catch (e) { record(name, false, e.message || String(e)); } }; },
      done: function() { record(name, true, ""); }
    };
    if (fn) {
      try { fn(t); } catch (e) { record(name, false, e.message || String(e)); }
    }
    return t;
  };
  window.setup = function() {};
  window.done = function() {};
})();
`

const jsTestShimJS = `
(function() {
  window.__goosieBlinkResults = window.__goosieBlinkResults || [];
  function record(name, passed, msg) {
    window.__goosieBlinkResults.push({ name: String(name || "assertion"), passed: !!passed, message: String(msg || "") });
  }
  function evalExpr(expr) {
    return (0, eval)(expr);
  }
  window.description = function() {};
  window.debug = function() {};
  window.finishJSTest = function() {};
  window.jsTestIsAsync = false;
  window.shouldBe = function(a, b) {
    try {
      var va = evalExpr(a);
      var vb = evalExpr(b);
      if (va === vb || (typeof va === "number" && typeof vb === "number" && isNaN(va) && isNaN(vb))) {
        record(a + " === " + b, true, "");
      } else {
        record(a + " === " + b, false, "got " + String(va) + ", want " + String(vb));
      }
    } catch (e) {
      record(a + " === " + b, false, e && e.message ? e.message : String(e));
    }
  };
  window.shouldBeEqualToString = function(a, b) {
    try {
      var va = evalExpr(a);
      if (va === b) {
        record(a + " === " + JSON.stringify(b), true, "");
      } else {
        record(a + " === " + JSON.stringify(b), false, "got " + JSON.stringify(va) + ", want " + JSON.stringify(b));
      }
    } catch (e) {
      record(a + " === " + JSON.stringify(b), false, e && e.message ? e.message : String(e));
    }
  };
  window.shouldBeTrue = function(a) { window.shouldBe(a, "true"); };
  window.shouldBeFalse = function(a) { window.shouldBe(a, "false"); };
  window.shouldBeNull = function(a) { window.shouldBe(a, "null"); };
  window.shouldBeUndefined = function(a) { window.shouldBe(a, "undefined"); };
  window.shouldThrow = function(a, expected) {
    try {
      evalExpr(a);
      record("shouldThrow(" + a + ")", false, "did not throw");
    } catch (e) {
      if (expected && typeof expected === "string" && String(e).indexOf(expected) === -1) {
        record("shouldThrow(" + a + ")", false, "threw " + String(e) + ", want " + expected);
      } else {
        record("shouldThrow(" + a + ")", true, "");
      }
    }
  };
  window.shouldNotThrow = function(a) {
    try {
      evalExpr(a);
      record("shouldNotThrow(" + a + ")", true, "");
    } catch (e) {
      record("shouldNotThrow(" + a + ")", false, e && e.message ? e.message : String(e));
    }
  };
})();
`

func newBlinkTestServer(t *testing.T, root string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		clean := filepath.Clean(r.URL.Path)
		switch filepath.Base(clean) {
		case "testharness.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = io.WriteString(w, testharnessShimJS)
			return
		case "testharnessreport.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = io.WriteString(w, "")
			return
		case "js-test.js", "js-test-pre.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = io.WriteString(w, jsTestShimJS)
			return
		case "js-test-post.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = io.WriteString(w, "")
			return
		}
		target := filepath.Join(root, strings.TrimPrefix(clean, "/"))
		if !strings.HasPrefix(target, filepath.Clean(root)) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, target)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestChromiumBlinkWebTests(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "chromium-blink-tests")
	manifestBytes, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var m blinkManifest
	if err := json.Unmarshal(manifestBytes, &m); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if len(m.Tests) == 0 {
		t.Fatal("manifest contains no Blink tests")
	}

	srv := newBlinkTestServer(t, root)
	passedFiles := 0
	totalAssertions := 0
	passedAssertions := 0

	for _, entry := range m.Tests {
		entry := entry
		t.Run(entry.Path, func(t *testing.T) {
			htmlBytes, err := os.ReadFile(filepath.Join(root, entry.Path))
			if err != nil {
				t.Fatalf("read test %s: %v", entry.Path, err)
			}
			pageURL := srv.URL + "/" + entry.Path
			resolve := func(base, ref string) string {
				bu, err := url.Parse(base)
				if err != nil {
					return ref
				}
				ru, err := url.Parse(ref)
				if err != nil {
					return ref
				}
				return bu.ResolveReference(ru).String()
			}
			rt, err := js.New(js.Options{URL: pageURL})
			if err != nil {
				t.Fatalf("js.New: %v", err)
			}
			sess, err := engine.NewSession(string(htmlBytes), nil, 800,
				engine.WithJS(rt),
				engine.WithLinkedCSS(pageURL, func(base, href string) (string, error) {
					resp, err := srv.Client().Get(resolve(base, href))
					if err != nil {
						return "", err
					}
					defer resp.Body.Close()
					if resp.StatusCode != http.StatusOK {
						return "", io.EOF
					}
					b, err := io.ReadAll(resp.Body)
					return string(b), err
				}),
				engine.WithScripts(pageURL, func(base, src string) ([]byte, error) {
					resp, err := srv.Client().Get(resolve(base, src))
					if err != nil {
						return nil, err
					}
					defer resp.Body.Close()
					if resp.StatusCode != http.StatusOK {
						return nil, io.EOF
					}
					return io.ReadAll(resp.Body)
				}),
			)
			if err != nil {
				t.Fatalf("NewSession: %v", err)
			}
			t.Cleanup(sess.Close)
			sess.PumpJS(50)

			rawJSON, err := sess.EvaluateJS(`JSON.stringify(window.__goosieBlinkResults || [])`)
			if err != nil {
				t.Fatalf("read results: %v", err)
			}
			var results []blinkResult
			if err := json.Unmarshal([]byte(rawJSON), &results); err != nil {
				t.Fatalf("decode results (%s): %v", rawJSON, err)
			}
			if len(results) == 0 {
				t.Logf("WARN: 0 assertions recorded for %s", entry.Path)
				return
			}
			filePass := true
			for _, res := range results {
				totalAssertions++
				if res.Passed {
					passedAssertions++
				} else {
					filePass = false
					t.Logf("FAIL assertion [%s]: %s", res.Name, res.Message)
				}
			}
			if filePass {
				passedFiles++
			}
		})
	}

	t.Logf("Chromium Blink summary (commit %s): %d/%d files fully passed, %d/%d assertions passed",
		m.Commit[:12], passedFiles, len(m.Tests), passedAssertions, totalAssertions)
}
