package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/raster"
)

type testStatus string

const (
	statusPass                  testStatus = "pass"
	statusFail                  testStatus = "fail"
	statusError                 testStatus = "error"
	statusExpectedSecurityBlock testStatus = "expected_security_block"
	statusPanic                 testStatus = "panic"
	statusTimeout               testStatus = "timeout"
	statusNoAssert              testStatus = "no_assertions"
	statusSkipBlinkAPI          testStatus = "skip_blink_api"
	statusSkipNonHarness        testStatus = "skip_non_harness"
)

type assertionResult struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Message string `json:"message"`
}

type fileResult struct {
	Path             string     `json:"path"`
	Dir              string     `json:"dir"`
	Harness          string     `json:"harness,omitempty"`
	Status           testStatus `json:"status"`
	SkipReason       string     `json:"skip_reason,omitempty"`
	AssertionsPassed int        `json:"assertions_passed,omitempty"`
	AssertionsTotal  int        `json:"assertions_total,omitempty"`
	Error            string     `json:"error,omitempty"`
	DurationMS       int64      `json:"duration_ms,omitempty"`
}

type dirSummary struct {
	Dir                    string `json:"dir"`
	Total                  int    `json:"total"`
	Runnable               int    `json:"runnable"`
	Pass                   int    `json:"pass"`
	Fail                   int    `json:"fail"`
	Error                  int    `json:"error"`
	ExpectedSecurityBlocks int    `json:"expected_security_blocks"`
	Panic                  int    `json:"panic"`
	Timeout                int    `json:"timeout"`
	NoAssertions           int    `json:"no_assertions"`
	SkipBlinkAPI           int    `json:"skip_blink_api"`
	SkipNonHarness         int    `json:"skip_non_harness"`
	AssertionsPassed       int    `json:"assertions_passed"`
	AssertionsTotal        int    `json:"assertions_total"`
}

type report struct {
	Root                   string       `json:"root"`
	Started                string       `json:"started"`
	Finished               string       `json:"finished"`
	DurationSec            float64      `json:"duration_sec"`
	TotalFiles             int          `json:"total_files"`
	Runnable               int          `json:"runnable"`
	Pass                   int          `json:"pass"`
	Fail                   int          `json:"fail"`
	Error                  int          `json:"error"`
	ExpectedSecurityBlocks int          `json:"expected_security_blocks"`
	Panic                  int          `json:"panic"`
	Timeout                int          `json:"timeout"`
	NoAssertions           int          `json:"no_assertions"`
	SkipBlinkAPI           int          `json:"skip_blink_api"`
	SkipNonHarness         int          `json:"skip_non_harness"`
	AssertionsPassed       int          `json:"assertions_passed"`
	AssertionsTotal        int          `json:"assertions_total"`
	Dirs                   []dirSummary `json:"dirs"`
	Failures               []fileResult `json:"failures,omitempty"`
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
  window.assert_idl_attribute = function(obj, name, desc) {
    if (obj === null || obj === undefined || !(name in Object(obj))) {
      throw new Error((desc ? desc + ": " : "") + "expected object to have IDL attribute " + name);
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
  window.assert_in_array = function(actual, expected, desc) {
    for (var i = 0; i < expected.length; i++) {
      if (sameValue(actual, expected[i])) return;
    }
    throw new Error((desc ? desc + ": " : "") + fmt(actual) + " not in " + fmt(expected));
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
  window.assert_object_equals = function(actual, expected, desc) {
    if (fmt(actual) !== fmt(expected)) {
      throw new Error((desc ? desc + ": " : "") + "expected " + fmt(expected) + " got " + fmt(actual));
    }
  };
  window.assert_approx_equals = function(actual, expected, epsilon, desc) {
    if (typeof actual !== "number" || Math.abs(actual - expected) > epsilon) {
      throw new Error((desc ? desc + ": " : "") + "expected " + expected + " +/- " + epsilon + " got " + actual);
    }
  };
  window.assert_between_inclusive = function(actual, min, max, desc) {
    if (typeof actual !== "number" || actual < min || actual > max) {
      throw new Error((desc ? desc + ": " : "") + "expected " + min + " <= " + actual + " <= " + max);
    }
  };
  window.assert_greater_than = function(a, b, desc) {
    if (!(a > b)) throw new Error((desc ? desc + ": " : "") + "expected " + a + " > " + b);
  };
  window.assert_less_than = function(a, b, desc) {
    if (!(a < b)) throw new Error((desc ? desc + ": " : "") + "expected " + a + " < " + b);
  };
  window.assert_greater_than_equal = function(a, b, desc) {
    if (!(a >= b)) throw new Error((desc ? desc + ": " : "") + "expected " + a + " >= " + b);
  };
  window.assert_less_than_equal = function(a, b, desc) {
    if (!(a <= b)) throw new Error((desc ? desc + ": " : "") + "expected " + a + " <= " + b);
  };
  window.assert_throws_js = function(ctor, fn, desc) {
    var threw = false;
    try { fn(); } catch (e) {
      threw = true;
      if (ctor && !(e instanceof ctor)) {
        throw new Error((desc ? desc + ": " : "") + "threw wrong error type: " + e);
      }
    }
    if (!threw) throw new Error((desc ? desc + ": " : "") + "expected function to throw");
  };
  window.assert_throws_dom = function(name, fn, desc) {
    var threw = false;
    try { fn(); } catch (e) {
      threw = true;
      if (e && e.name && e.name !== name) {
        throw new Error((desc ? desc + ": " : "") + "threw " + e.name + " want " + name);
      }
    }
    if (!threw) throw new Error((desc ? desc + ": " : "") + "expected DOMException " + name);
  };
  window.assert_throws_exactly = function(val, fn, desc) {
    var threw = false;
    try { fn(); } catch (e) {
      threw = true;
      if (!sameValue(e, val)) throw new Error((desc ? desc + ": " : "") + "threw " + e + " want " + val);
    }
    if (!threw) throw new Error((desc ? desc + ": " : "") + "expected function to throw");
  };
  window.assert_unreached = function(desc) {
    throw new Error("Reached unreachable code" + (desc ? ": " + desc : ""));
  };
  window.assert_own_property = function(obj, prop, desc) {
    if (!Object.prototype.hasOwnProperty.call(obj, prop)) {
      throw new Error((desc ? desc + ": " : "") + "missing own property " + prop);
    }
  };
  window.assert_regexp_match = function(actual, re, desc) {
    if (!re.test(String(actual))) {
      throw new Error((desc ? desc + ": " : "") + fmt(actual) + " did not match " + re);
    }
  };
  window.assert_readonly = function(obj, prop, desc) {
    var prev = obj[prop];
    try { obj[prop] = "changed"; } catch (e) {}
    if (obj[prop] !== prev) {
      throw new Error((desc ? desc + ": " : "") + prop + " was writable");
    }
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
    var finished = false;
    var t = {
      step: function(cb) { try { cb(); } catch (e) { if (!finished) { finished = true; record(name, false, e.message || String(e)); } } },
      step_func: function(cb) { return function() { try { return cb.apply(this, arguments); } catch (e) { if (!finished) { finished = true; record(name, false, e.message || String(e)); } } }; },
      step_func_done: function(cb) { return function() { try { if (cb) cb.apply(this, arguments); if (!finished) { finished = true; record(name, true, ""); } } catch (e) { if (!finished) { finished = true; record(name, false, e.message || String(e)); } } }; },
      unreached_func: function(msg) { return function() { if (!finished) { finished = true; record(name, false, msg || "unreached"); } }; },
      add_cleanup: function() {},
      step_timeout: function(cb, ms) { return setTimeout(cb, ms || 0); },
      done: function() { if (!finished) { finished = true; record(name, true, ""); } }
    };
    if (typeof fn === "string") {
      name = fn;
      return t;
    }
    if (fn) {
      try { fn(t); } catch (e) { if (!finished) { finished = true; record(name, false, e.message || String(e)); } }
    }
    return t;
  };
  window.promise_test = function(fn, name) {
    try {
      var p = fn({});
      if (p && typeof p.then === "function") {
        p.then(
          function() { record(name, true, ""); },
          function(e) { record(name, false, e && e.message ? e.message : String(e)); }
        );
      } else {
        record(name, true, "");
      }
    } catch (e) {
      record(name, false, e && e.message ? e.message : String(e));
    }
  };
  window.setup = function(fn) { if (typeof fn === "function") { try { fn(); } catch (e) {} } };
  window.add_completion_callback = function() {};
  window.done = function() {};
  window.format_value = fmt;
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
  window.testPassed = function(msg) { record(msg || "pass", true, ""); };
  window.testFailed = function(msg) { record(msg || "fail", false, String(msg || "")); };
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
  window.shouldBeDefined = function(a) {
    try {
      var va = evalExpr(a);
      record("shouldBeDefined(" + a + ")", va !== undefined, va === undefined ? "got undefined" : "");
    } catch (e) {
      record("shouldBeDefined(" + a + ")", false, e && e.message ? e.message : String(e));
    }
  };
  window.shouldBeType = function(a, t) {
    try {
      var va = evalExpr(a);
      var ok = typeof va === t;
      record("typeof " + a + " === " + t, ok, ok ? "" : "got " + typeof va);
    } catch (e) {
      record("typeof " + a + " === " + t, false, e && e.message ? e.message : String(e));
    }
  };
  window.shouldBeNaN = function(a) {
    try {
      var va = evalExpr(a);
      record("isNaN(" + a + ")", typeof va === "number" && isNaN(va), "got " + String(va));
    } catch (e) {
      record("isNaN(" + a + ")", false, e && e.message ? e.message : String(e));
    }
  };
  window.shouldNotBe = function(a, b) {
    try {
      var va = evalExpr(a);
      var vb = evalExpr(b);
      record(a + " !== " + b, va !== vb, va === vb ? "equal to " + String(va) : "");
    } catch (e) {
      record(a + " !== " + b, false, e && e.message ? e.message : String(e));
    }
  };
  window.shouldThrow = function(a, expected) {
    try {
      evalExpr(a);
      record("shouldThrow(" + a + ")", false, "did not throw");
    } catch (e) {
      if (expected !== undefined) {
        var expVal = expected;
        if (typeof expected === "string") {
          try { expVal = evalExpr(expected); } catch (ignore) {}
        }
        if (typeof expVal === "string" && String(e).indexOf(expVal) === -1) {
          record("shouldThrow(" + a + ")", false, "threw " + String(e) + ", want " + expVal);
          return;
        }
      }
      record("shouldThrow(" + a + ")", true, "");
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
  window.successfullyParsed = true;
})();
`

func newServer(root string) *httptest.Server {
	cleanRoot := filepath.Clean(root)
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
		target := filepath.Join(cleanRoot, strings.TrimPrefix(clean, "/"))
		if !strings.HasPrefix(target, cleanRoot+string(filepath.Separator)) && target != cleanRoot {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, target)
	})
	return httptest.NewServer(mux)
}

func resolveRef(base, ref string) string {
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

func isExpectedSecurityBlock(errMsg string) bool {
	return strings.Contains(errMsg, "CSS numeric value outside safe geometry range") ||
		strings.Contains(errMsg, "must be finite with absolute value <=") ||
		strings.Contains(errMsg, "CSS nesting limit exceeded") ||
		strings.Contains(errMsg, "HTML byte limit exceeded") ||
		strings.Contains(errMsg, "node limit exceeded") ||
		strings.Contains(errMsg, "depth limit exceeded")
}

func classifyBlinkTest(text string) (harness string, status testStatus, skipReason string) {
	hasTestharness := strings.Contains(text, "testharness.js")
	hasJSTest := strings.Contains(text, "js-test.js") || strings.Contains(text, "js-test-pre.js")
	if !hasTestharness && !hasJSTest {
		return "", statusSkipNonHarness, "non_js_harness"
	}
	blinkGlobals := []string{
		"internals.",
		"window.internals",
		"testRunner.",
		"window.testRunner",
		"eventSender.",
		"window.eventSender",
		"GCController.",
		"chrome.gpuBenchmarking",
		"accessibilityController",
		"gamepadController",
		"test_driver",
		"gc(",
	}
	for _, tok := range blinkGlobals {
		if strings.Contains(text, tok) {
			return "", statusSkipBlinkAPI, "blink_api:" + strings.TrimSuffix(tok, ".")
		}
	}
	if hasTestharness {
		return "testharness", "", ""
	}
	return "js-test", "", ""
}

func runSingleTest(srv *httptest.Server, root, rel string, timeout time.Duration, fonts *raster.Fonts) (res fileResult) {
	start := time.Now()
	parts := strings.SplitN(filepath.ToSlash(rel), "/", 2)
	dir := parts[0]
	res = fileResult{Path: filepath.ToSlash(rel), Dir: dir}

	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		res.Status = statusError
		res.Error = err.Error()
		res.DurationMS = time.Since(start).Milliseconds()
		return res
	}
	if len(data) > 512*1024 {
		res.Status = statusError
		res.Error = fmt.Sprintf("file exceeds 512KB runner cap (%d bytes)", len(data))
		res.DurationMS = time.Since(start).Milliseconds()
		return res
	}
	harness, skipStatus, skipReason := classifyBlinkTest(string(data))
	if skipStatus != "" {
		res.Status = skipStatus
		res.SkipReason = skipReason
		res.DurationMS = time.Since(start).Milliseconds()
		return res
	}
	res.Harness = harness

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var rtMu sync.Mutex
	var activeRT *js.Runtime
	stopWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			rtMu.Lock()
			r := activeRT
			rtMu.Unlock()
			if r != nil {
				r.Interrupt()
			}
		case <-stopWatch:
		}
	}()
	defer close(stopWatch)

	defer func() {
		if r := recover(); r != nil {
			res.Status = statusPanic
			res.Error = fmt.Sprintf("panic: %v", r)
			res.DurationMS = time.Since(start).Milliseconds()
		}
	}()

	pageURL := srv.URL + "/" + filepath.ToSlash(rel)
	rt, err := js.New(js.Options{URL: pageURL, Timeout: timeout})
	if err != nil {
		res.Status = statusError
		res.Error = err.Error()
		res.DurationMS = time.Since(start).Milliseconds()
		return res
	}
	rtMu.Lock()
	activeRT = rt
	rtMu.Unlock()

	client := srv.Client()
	sess, err := engine.NewSession(string(data), nil, 800,
		engine.WithJS(rt),
		engine.WithMetrics(fonts),
		engine.WithLinkedCSS(pageURL, func(base, href string) (string, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolveRef(base, href), nil)
			if err != nil {
				return "", err
			}
			resp, err := client.Do(req)
			if err != nil {
				return "", err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return "", io.EOF
			}
			b, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
			return string(b), err
		}),
		engine.WithScripts(pageURL, func(base, src string) ([]byte, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolveRef(base, src), nil)
			if err != nil {
				return nil, err
			}
			resp, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return nil, io.EOF
			}
			return io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		}),
		engine.WithCustomFontLoading(pageURL, func(base, src string) (engine.FontResult, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolveRef(base, src), nil)
			if err != nil {
				return engine.FontResult{}, err
			}
			resp, err := client.Do(req)
			if err != nil {
				return engine.FontResult{}, err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return engine.FontResult{}, io.EOF
			}
			b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			return engine.FontResult{Data: b}, err
		}, fonts),
	)
	if err != nil {
		if ctx.Err() != nil {
			res.Status = statusTimeout
			res.Error = "timeout exceeded"
		} else if isExpectedSecurityBlock(err.Error()) {
			res.Status = statusExpectedSecurityBlock
			res.Error = err.Error()
		} else {
			res.Status = statusError
			res.Error = err.Error()
		}
		res.DurationMS = time.Since(start).Milliseconds()
		return res
	}
	defer sess.Close()

	if ctx.Err() != nil {
		res.Status = statusTimeout
		res.Error = "timeout exceeded"
		res.DurationMS = time.Since(start).Milliseconds()
		return res
	}
	sess.PumpJS(20)

	rawJSON, err := sess.EvaluateJS(`JSON.stringify(window.__goosieBlinkResults || [])`)
	if err != nil {
		if ctx.Err() != nil {
			res.Status = statusTimeout
			res.Error = "timeout exceeded"
		} else {
			res.Status = statusError
			res.Error = err.Error()
		}
		res.DurationMS = time.Since(start).Milliseconds()
		return res
	}
	var asserts []assertionResult
	if err := json.Unmarshal([]byte(rawJSON), &asserts); err != nil {
		res.Status = statusError
		res.Error = err.Error()
		res.DurationMS = time.Since(start).Milliseconds()
		return res
	}
	if len(asserts) == 0 {
		res.Status = statusNoAssert
		res.DurationMS = time.Since(start).Milliseconds()
		return res
	}
	passed := 0
	firstFail := ""
	for _, a := range asserts {
		if a.Passed {
			passed++
		} else if firstFail == "" {
			firstFail = a.Name + ": " + a.Message
		}
	}
	res.AssertionsPassed = passed
	res.AssertionsTotal = len(asserts)
	if passed == len(asserts) {
		res.Status = statusPass
	} else {
		res.Status = statusFail
		res.Error = firstFail
	}
	res.DurationMS = time.Since(start).Milliseconds()
	return res
}

func main() {
	root := flag.String("root", "/tmp/chromium-blink/third_party/blink/web_tests", "path to blink web_tests directory")
	sub := flag.String("sub", "", "optional top-level subdirectory to run")
	outPath := flag.String("out", "/tmp/blink-results.json", "path to JSON report")
	workers := flag.Int("workers", runtime.NumCPU(), "parallel workers")
	timeout := flag.Duration("timeout", 2*time.Second, "per-test timeout")
	maxFailures := flag.Int("max-failures", 500, "max failure entries stored in JSON")
	flag.Parse()

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "blink-runner: %v\n", err)
		os.Exit(1)
	}

	walkRoot := absRoot
	if *sub != "" {
		walkRoot = filepath.Join(absRoot, *sub)
	}

	var files []string
	skipDirs := map[string]bool{
		"external": true, "platform": true, "wpt_internal": true,
		"virtual": true, "FlagExpectations": true, "flag-specific": true,
		"http": true, "inspector-protocol": true, "resources": true,
	}
	err = filepath.WalkDir(walkRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		rel, err := filepath.Rel(absRoot, path)
		if err != nil || rel == "." {
			return nil
		}
		if d.IsDir() {
			if !strings.Contains(rel, string(filepath.Separator)) && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			if d.Name() == "resources" || d.Name() == "support" {
				return filepath.SkipDir
			}
			return nil
		}
		name := strings.ToLower(d.Name())
		if !strings.HasSuffix(name, ".html") && !strings.HasSuffix(name, ".htm") {
			return nil
		}
		if strings.Contains(name, "-expected") || strings.Contains(name, "-ref.") {
			return nil
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "blink-runner: walk failed: %v\n", err)
		os.Exit(1)
	}
	sort.Strings(files)
	fmt.Printf("blink-runner: discovered %d HTML test candidates under %s (workers=%d timeout=%s)\n", len(files), absRoot, *workers, *timeout)

	srv := newServer(absRoot)
	defer srv.Close()
	fonts, _ := raster.NewFonts()

	started := time.Now()
	jobs := make(chan string, 256)
	results := make(chan fileResult, 256)

	var wg sync.WaitGroup
	var doneCount atomic.Int64
	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for rel := range jobs {
				r := runSingleTest(srv, absRoot, rel, *timeout, fonts)
				results <- r
				n := doneCount.Add(1)
				if n%2000 == 0 {
					fmt.Printf("blink-runner: progress %d/%d (%.1f%%)\n", n, len(files), float64(n)*100/float64(len(files)))
					runtime.GC()
				}
			}
		}()
	}

	go func() {
		for _, f := range files {
			jobs <- f
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()

	rep := report{
		Root:       absRoot,
		Started:    started.UTC().Format(time.RFC3339),
		TotalFiles: len(files),
	}
	dirMap := make(map[string]*dirSummary)
	for r := range results {
		ds := dirMap[r.Dir]
		if ds == nil {
			ds = &dirSummary{Dir: r.Dir}
			dirMap[r.Dir] = ds
		}
		ds.Total++
		switch r.Status {
		case statusPass:
			rep.Runnable++
			rep.Pass++
			ds.Runnable++
			ds.Pass++
		case statusFail:
			rep.Runnable++
			rep.Fail++
			ds.Runnable++
			ds.Fail++
			if len(rep.Failures) < *maxFailures {
				rep.Failures = append(rep.Failures, r)
			}
		case statusError:
			rep.Runnable++
			rep.Error++
			ds.Runnable++
			ds.Error++
			if len(rep.Failures) < *maxFailures {
				rep.Failures = append(rep.Failures, r)
			}
		case statusExpectedSecurityBlock:
			rep.ExpectedSecurityBlocks++
			ds.ExpectedSecurityBlocks++
		case statusPanic:
			rep.Runnable++
			rep.Panic++
			ds.Runnable++
			ds.Panic++
			if len(rep.Failures) < *maxFailures {
				rep.Failures = append(rep.Failures, r)
			}
		case statusTimeout:
			rep.Runnable++
			rep.Timeout++
			ds.Runnable++
			ds.Timeout++
			if len(rep.Failures) < *maxFailures {
				rep.Failures = append(rep.Failures, r)
			}
		case statusNoAssert:
			rep.Runnable++
			rep.NoAssertions++
			ds.Runnable++
			ds.NoAssertions++
		case statusSkipBlinkAPI:
			rep.SkipBlinkAPI++
			ds.SkipBlinkAPI++
		case statusSkipNonHarness:
			rep.SkipNonHarness++
			ds.SkipNonHarness++
		}
		rep.AssertionsPassed += r.AssertionsPassed
		rep.AssertionsTotal += r.AssertionsTotal
		ds.AssertionsPassed += r.AssertionsPassed
		ds.AssertionsTotal += r.AssertionsTotal
	}

	finished := time.Now()
	rep.Finished = finished.UTC().Format(time.RFC3339)
	rep.DurationSec = finished.Sub(started).Seconds()

	dirs := make([]dirSummary, 0, len(dirMap))
	for _, ds := range dirMap {
		dirs = append(dirs, *ds)
	}
	sort.Slice(dirs, func(i, j int) bool {
		if dirs[i].Runnable != dirs[j].Runnable {
			return dirs[i].Runnable > dirs[j].Runnable
		}
		return dirs[i].Dir < dirs[j].Dir
	})
	rep.Dirs = dirs

	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "blink-runner: marshal failed: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*outPath, b, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "blink-runner: write %s: %v\n", *outPath, err)
		os.Exit(1)
	}

	fmt.Printf("\n=== FULL BLINK WEB_TESTS SUMMARY ===\n")
	fmt.Printf("Total HTML files:     %d\n", rep.TotalFiles)
	fmt.Printf("Runnable (JS harness): %d\n", rep.Runnable)
	fmt.Printf("  PASS:               %d\n", rep.Pass)
	fmt.Printf("  FAIL:               %d\n", rep.Fail)
	fmt.Printf("  ERROR:              %d\n", rep.Error)
	fmt.Printf("  PANIC:              %d\n", rep.Panic)
	fmt.Printf("  TIMEOUT:            %d\n", rep.Timeout)
	fmt.Printf("  NO ASSERTIONS:      %d\n", rep.NoAssertions)
	fmt.Printf("Expected T7 block:    %d\n", rep.ExpectedSecurityBlocks)
	fmt.Printf("Skipped (Blink API):  %d\n", rep.SkipBlinkAPI)
	fmt.Printf("Skipped (non-JS):     %d\n", rep.SkipNonHarness)
	if rep.AssertionsTotal > 0 {
		fmt.Printf("Assertions passed:    %d/%d (%.2f%%)\n", rep.AssertionsPassed, rep.AssertionsTotal, float64(rep.AssertionsPassed)*100/float64(rep.AssertionsTotal))
	}
	if rep.Pass+rep.Fail+rep.Error+rep.Panic+rep.Timeout > 0 {
		denom := rep.Pass + rep.Fail + rep.Error + rep.Panic + rep.Timeout
		fmt.Printf("File pass rate:       %d/%d (%.2f%%)\n", rep.Pass, denom, float64(rep.Pass)*100/float64(denom))
	}
	fmt.Printf("Duration:             %.1fs\n", rep.DurationSec)
	fmt.Printf("Report:               %s\n\n", *outPath)
	fmt.Printf("%-26s %7s %7s %7s %7s %7s %7s\n", "DIR", "RUN", "PASS", "FAIL", "ERR", "PANIC", "TOUT")
	for i, d := range rep.Dirs {
		if i >= 25 || d.Runnable == 0 {
			break
		}
		fmt.Printf("%-26s %7d %7d %7d %7d %7d %7d\n", d.Dir, d.Runnable, d.Pass, d.Fail, d.Error, d.Panic, d.Timeout)
	}
}
