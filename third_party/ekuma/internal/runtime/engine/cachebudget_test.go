// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func TestCompiledCacheBudget(t *testing.T) {
	engine.CheckCompiledCacheBudgetOversizedAndDelete(t)
	engine.CheckCompiledCacheBudgetNoDuplicates(t)
	engine.CheckCompiledCacheBudgetCompactsDeadEntries(t)
}

func TestLazyRegExpCacheBudget(t *testing.T) {
	cx := newTestContext(t)
	evalHelperTestScript(t, cx, "lazy.js", `var f = new Function("return () => /a{1000}/")();`)
	before := engine.CompiledCacheBytes(cx)
	evalHelperTestScript(t, cx, "run.js", "f()")
	after := engine.CompiledCacheBytes(cx)
	if after <= before {
		t.Errorf("cache charge after lazy compilation = %d, want more than %d", after, before)
	}
	evalHelperTestScript(t, cx, "again.js", "f()")
	if got := engine.CompiledCacheBytes(cx); got != after {
		t.Errorf("cache bytes after reuse = %d, want %d", got, after)
	}
	evalHelperTestScript(t, cx, "large.js", `(0, eval)("/" + "(a|b)".repeat(5000) + "/")`)
	if got := engine.EvalCacheLen(cx); got != 0 {
		t.Errorf("eval cache retained %d oversized entries", got)
	}
}

func TestDynamicCacheFilenameBudget(t *testing.T) {
	cx := newTestContext(t)
	if _, err := runScript(cx, strings.Repeat("x", 513<<10), `new Function("return 1"); (0, eval)("1")`); err != nil {
		t.Fatal(err)
	}
	if got := engine.CompiledCacheBytes(cx); got != 0 {
		t.Errorf("cached %d bytes for oversized script filename", got)
	}
}

func TestCompiledFuncBytesFields(t *testing.T) {
	check := func(typ reflect.Type, fields string) {
		t.Helper()
		want := strings.Fields(fields)
		got := make([]string, typ.NumField())
		for i := range got {
			got[i] = typ.Field(i).Name
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%v fields changed, update compiledFuncBytes and its field list\ngot  %v\nwant %v", typ, got, want)
		}
	}
	check(reflect.TypeFor[bytecode.Func](), `
		Name File Source SourceBackingLen Code Consts Handlers Upvals Protos Keys
		NumCaches NumGlobalCaches Templates ObjectLits RegExps EvalScopes Positions Lines
		Length NumParams ShadowedParams ClearFrom NumClear NumRegs Shortcuts Strict IsArrow
		IsEval IsGenerator IsAsync IsMethod IsScript IsConstructor IsClassConstructor IsDerived NeedsExtra`)
	proto := reflect.TypeFor[heap.FuncProto]()
	for field := range proto.Fields() {
		if field.Type.Kind() != reflect.Slice || field.Type.Elem().Kind() != reflect.Pointer {
			continue
		}
		switch field.Name {
		case "keys": // Interned text in DynamicCodeBytes.
		case "objectLitShapes": // Shared prefix chains in DynamicCodeBytes.
		case "protos": // Child prototypes visited by compiledFuncBytes.
		default:
			t.Errorf("account for the graph retained by FuncProto.%s (%v)", field.Name, field.Type)
		}
	}
	check(proto, `
		Func name code consts keys caches protos templates regExps objectLitShapes ncopied
		length nparams nclear nregs clearFrom strict isGenerator isAsync isConstructor
		isClassConstructor isDerived needsExtra legacyCallerArguments script realm thisReg
		thisSloppy heapRegs inlineFrames inlineNew plainReturn returnedProperty simpleCtor
		forwardCtor simpleNewWrapper leaf globals plainFunction directEvals`)
}

func TestDynamicCacheReleasesOversizedCode(t *testing.T) {
	var locals strings.Builder
	for i := range 300 {
		fmt.Fprintf(&locals, "let x%d;", i)
	}
	for name, body := range map[string]string{
		// Calls in the same lexical scope share one EvalScope.
		"scopes": locals.String() + strings.Repeat(`{ let y; eval(""); }`, 80),
		"caches": "let x = {};" + strings.Repeat("x.y;", 6000),
	} {
		for kind, expr := range map[string]string{
			"direct":   `eval("(function(){" + body + "})")`,
			"indirect": `(0, eval)("(function(){" + body + "})")`,
			"Function": "new Function(body)",
		} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				cx := newTestContext(t)
				// Keep the direct eval site alive independently of the returned function.
				src := fmt.Sprintf("function compile(body) { return %s } compile(%q)", expr, body)
				v := evalHelperTestScript(t, cx, "cache.js", src)
				code := weak.Make(heap.ObjectFn(v.Object()).Code())
				for range 3 {
					runtime.GC()
				}
				if code.Value() != nil {
					t.Error("cache retained oversized function prototype")
				}
				runtime.KeepAlive(cx)
			})
		}
	}
}

func TestDynamicObjectLiteralBudget(t *testing.T) {
	for i, suffix := range []string{"", ",a:0", ",a:0,b:0", ",a:0,b:0,c:0"} {
		keys := i + 1
		var body strings.Builder
		for j := range 3200 / keys {
			fmt.Fprintf(&body, "({k%d:0%s});", j, suffix)
		}
		for name, expr := range map[string]string{
			"eval":        "eval(%q)",
			"Function":    "new Function(\"return \" + %q)",
			"ShadowRealm": "new ShadowRealm().evaluate(%q)",
		} {
			t.Run(fmt.Sprintf("%s/%d", name, keys), func(t *testing.T) {
				cx := newTestContext(t)
				src := fmt.Sprintf(expr, "(function(){"+body.String()+"})")
				evalHelperTestScript(t, cx, "shapes.js", src)
				if got := engine.CompiledCacheBytes(cx); got != 0 {
					t.Errorf("cached %d bytes for oversized shape chains", got)
				}
			})
		}
	}
}

func TestDynamicObjectLiteralAgentBudget(t *testing.T) {
	cx := newTestContext(t)
	// Each direct eval site owns a separate cache. Keep all the sites alive
	// while the shared budget evicts the first site's compiled code.
	var first weak.Pointer[heap.FuncProto]
	for site := range 48 {
		var src strings.Builder
		fmt.Fprintf(&src, "function compile%d() { return eval('(function(){", site)
		for i := range 320 {
			fmt.Fprintf(&src, "({k%d_%d:0,a:0,b:0,c:0});", site, i)
		}
		fmt.Fprintf(&src, "})') } compile%d()", site)
		fn := evalHelperTestScript(t, cx, "shapes.js", src.String())
		if site == 0 {
			first = weak.Make(heap.ObjectFn(fn.Object()).Code())
			if engine.CompiledCacheBytes(cx) == 0 {
				t.Fatal("first entry did not fit in its own cache")
			}
		}
	}
	if got := engine.CompiledCacheBytes(cx); got > 8<<20 {
		t.Errorf("agent retained %d bytes, want at most 8 MiB", got)
	}
	for range 3 {
		runtime.GC()
	}
	if first.Value() != nil {
		t.Error("first eval prototype survived agent-wide eviction")
	}
	runtime.KeepAlive(cx)
}
