// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"weak"

	"github.com/hajimehoshi/ekuma"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func TestForeignValueEntry(t *testing.T) {
	for _, name := range []string{
		"ValueOf", "RealmValueOf", "Nested", "Set", "SetIndex", "Invoke", "InvokeWithThis", "InvokeWithThisArg", "Call", "New",
		"Result", "Exception", "SyntheticModule", "DefaultExportSyntheticModule", "InstanceOf", "LoaderException", "ImportMeta",
		"GetWithValueKey", "SetWithValueKey", "DeleteWithValueKey", "CallWithValueKey",
	} {
		t.Run(name, func(t *testing.T) {
			var a, b ekuma.VM
			foreign := a.ValueOf(map[string]any{"x": 42})
			f := b.FuncOf("identity", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
				return args[0], nil
			})
			defer func() {
				if got := recover(); got != nil {
					if _, ok := got.(string); !ok {
						t.Errorf("panic = %v (%T), want a string", got, got)
					}
				} else {
					t.Error("foreign value was accepted without a panic")
				}
			}()
			switch name {
			case "ValueOf":
				b.ValueOf(foreign)
			case "RealmValueOf":
				b.NewRealm().ValueOf(foreign)
			case "Nested":
				b.ValueOf([]any{map[string]any{"nested": foreign}})
			case "Set":
				_ = b.Global().Set(t.Context(), "foreign", foreign)
			case "SetIndex":
				_ = b.ValueOf([]any{}).SetIndex(t.Context(), 0, foreign)
			case "Invoke":
				_, _ = f.Invoke(t.Context(), 1, foreign)
			case "InvokeWithThis":
				_, _ = f.InvokeWithThis(t.Context(), foreign, 1)
			case "InvokeWithThisArg":
				_, _ = f.InvokeWithThis(t.Context(), ekuma.Undefined(), 1, foreign)
			case "Call":
				_, _ = b.ValueOf(map[string]any{"f": f}).Call(t.Context(), "f", foreign)
			case "New":
				ctor, err := b.Global().Get(t.Context(), "Object")
				if err != nil {
					t.Fatal(err)
				}
				_, _ = ctor.New(t.Context(), foreign)
			case "Result", "Exception":
				callback := b.FuncOf("foreign", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
					if name == "Exception" {
						return nil, fmt.Errorf("wrapped: %w", &ekuma.ScriptError{Value: foreign})
					}
					return foreign, nil
				})
				_, _ = callback.Invoke(t.Context())
			case "SyntheticModule":
				b.NewSyntheticModule("native", map[string]ekuma.Value{
					"foreign": foreign,
				})
			case "DefaultExportSyntheticModule":
				b.NewRealm().NewDefaultExportSyntheticModule("foreign", foreign)
			case "InstanceOf":
				ctor, err := b.Global().Get(t.Context(), "Object")
				if err != nil {
					t.Fatal(err)
				}
				_, _ = foreign.InstanceOf(t.Context(), ctor)
			case "LoaderException":
				b.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
					return nil, &ekuma.ScriptError{Value: foreign}
				})
				m, err := b.ParseModule(t.Context(), "main", `import "foreign"`)
				if err != nil {
					t.Fatal(err)
				}
				_ = m.LoadRequestedModules(t.Context())
			case "ImportMeta":
				b.SetImportMeta(func(_ context.Context, m *ekuma.Module) map[string]any {
					return map[string]any{"foreign": foreign}
				})
				m, err := b.ParseModule(t.Context(), "main", `import.meta.foreign`)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = m.Evaluate(t.Context())
			case "GetWithValueKey":
				_, _ = b.Global().GetWithValueKey(t.Context(), foreign)
			case "SetWithValueKey":
				_ = b.Global().SetWithValueKey(t.Context(), foreign, 1)
			case "DeleteWithValueKey":
				_ = b.Global().DeleteWithValueKey(t.Context(), foreign)
			case "CallWithValueKey":
				_, _ = b.Global().CallWithValueKey(t.Context(), foreign)
			}
		})
	}
}

func TestForeignValueKinds(t *testing.T) {
	for _, src := range []string{`"key"`, `Symbol("key")`, `(() => {})`, `new SharedArrayBuffer(4)`} {
		t.Run(src, func(t *testing.T) {
			var a, b ekuma.VM
			v, err := runScript(t.Context(), &a, "", src)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if got := recover(); got != nil {
					if _, ok := got.(string); !ok {
						t.Errorf("panic = %v (%T), want a string", got, got)
					}
				} else {
					t.Error("foreign value was accepted without a panic")
				}
			}()
			b.ValueOf(v)
		})
	}
}

func TestVMIndependentValues(t *testing.T) {
	var a, b ekuma.VM
	values, err := runScript(t.Context(), &a, "", `[undefined, null, true, 42, 3n, 2n ** 100n]`)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		v, err := values.Index(t.Context(), i)
		if err != nil {
			t.Fatal(err)
		}
		if err := b.Global().Set(t.Context(), "value", v); err != nil {
			t.Fatal(err)
		}
		got, err := runScript(t.Context(), &b, "", `({[value]: value})[value]`)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Equal(v) {
			t.Errorf("value %d did not survive transfer", i)
		}
	}
}

// TestSharedStringValues tests that a string that all VMs share reaches the host as a value of the
// VM that hands it over.
func TestSharedStringValues(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name  string
		value func(t *testing.T, vm *ekuma.VM) ekuma.Value
		want  int
	}{
		{
			name: "ValueOf",
			value: func(t *testing.T, vm *ekuma.VM) ekuma.Value {
				return vm.ValueOf("")
			},
			want: 0,
		},
		{
			name: "RealmValueOf",
			value: func(t *testing.T, vm *ekuma.VM) ekuma.Value {
				return vm.NewRealm().ValueOf("a")
			},
			want: 1,
		},
		{
			name: "Result",
			value: func(t *testing.T, vm *ekuma.VM) ekuma.Value {
				v, err := runScript(ctx, vm, "", `"length"`)
				if err != nil {
					t.Fatal(err)
				}
				return v
			},
			want: 6,
		},
		{
			name: "Argument",
			value: func(t *testing.T, vm *ekuma.VM) ekuma.Value {
				var arg ekuma.Value
				if err := vm.Global().Set(ctx, "f", vm.FuncOf("f", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
					arg = args[0]
					return nil, nil
				})); err != nil {
					t.Fatal(err)
				}
				if _, err := runScript(ctx, vm, "", `f("constructor")`); err != nil {
					t.Fatal(err)
				}
				return arg
			},
			want: 11,
		},
		{
			name: "This",
			value: func(t *testing.T, vm *ekuma.VM) ekuma.Value {
				var this ekuma.Value
				if err := vm.Global().Set(ctx, "f", vm.FuncOf("f", func(_ context.Context, v ekuma.Value, args []ekuma.Value) (any, error) {
					this = v
					return nil, nil
				})); err != nil {
					t.Fatal(err)
				}
				if _, err := runScript(ctx, vm, "", `f.call("a")`); err != nil {
					t.Fatal(err)
				}
				return this
			},
			want: 1,
		},
		{
			name: "Exception",
			value: func(t *testing.T, vm *ekuma.VM) ekuma.Value {
				_, err := runScript(ctx, vm, "", `throw typeof 1`)
				se, ok := errors.AsType[*ekuma.ScriptError](err)
				if !ok {
					t.Fatalf("got %v, want a ScriptError", err)
				}
				return se.Value
			},
			want: 6,
		},
		{
			name: "PromiseState",
			value: func(t *testing.T, vm *ekuma.VM) ekuma.Value {
				p, err := runScript(ctx, vm, "", `Promise.resolve("a")`)
				if err != nil {
					t.Fatal(err)
				}
				_, v := p.PromiseState()
				return v
			},
			want: 1,
		},
		{
			name: "UnhandledRejection",
			value: func(t *testing.T, vm *ekuma.VM) ekuma.Value {
				var reason ekuma.Value
				vm.SetUnhandledRejection(func(_ context.Context, _, r ekuma.Value) {
					reason = r
				})
				if _, err := runScript(ctx, vm, "", `Promise.reject("")`); err != nil {
					t.Fatal(err)
				}
				return reason
			},
			want: 0,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			n, err := tc.value(t, &vm).Get(ctx, "length")
			if err != nil {
				t.Errorf("Get: %v", err)
				return
			}
			if got := n.Int(); got != tc.want {
				t.Errorf("length = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestStringsOfAnotherRealmToGo covers the strings that a realm other than the initial one
// returns, throws or settles its promises with: each one, including the strings that all VMs
// share, belongs to that realm, and a host callback of that realm reads its String.prototype.
func TestStringsOfAnotherRealmToGo(t *testing.T) {
	ctx := t.Context()
	settled := func(t *testing.T, p ekuma.Value, want ekuma.PromiseState) ekuma.Value {
		t.Helper()
		state, v := p.PromiseState()
		if state != want {
			t.Fatalf("PromiseState: got %v, want %v", state, want)
		}
		return v
	}
	scriptResult := func(src string) func(t *testing.T, vm *ekuma.VM, r *ekuma.Realm) ekuma.Value {
		return func(t *testing.T, vm *ekuma.VM, r *ekuma.Realm) ekuma.Value {
			v, err := runScriptInRealm(ctx, r, "result", src)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
	}
	jsPromise := func(src string, want ekuma.PromiseState) func(t *testing.T, vm *ekuma.VM, r *ekuma.Realm) ekuma.Value {
		return func(t *testing.T, vm *ekuma.VM, r *ekuma.Realm) ekuma.Value {
			p, err := runScriptInRealm(ctx, r, "promise", src)
			if err != nil {
				t.Fatal(err)
			}
			return settled(t, p, want)
		}
	}
	hostPromise := func(x string, reject bool) func(t *testing.T, vm *ekuma.VM, r *ekuma.Realm) ekuma.Value {
		return func(t *testing.T, vm *ekuma.VM, r *ekuma.Realm) ekuma.Value {
			p, res := r.NewPromise()
			settle, want := res.Resolve, ekuma.PromiseFulfilled
			if reject {
				settle, want = res.Reject, ekuma.PromiseRejected
			}
			if err := settle(ctx, x); err != nil {
				t.Fatal(err)
			}
			return settled(t, p, want)
		}
	}
	for _, tc := range []struct {
		name  string
		value func(t *testing.T, vm *ekuma.VM, r *ekuma.Realm) ekuma.Value
		want  string
	}{
		{
			name:  "empty result",
			value: scriptResult(`""`),
			want:  "",
		},
		{
			name:  "character result",
			value: scriptResult(`"a"`),
			want:  "a",
		},
		{
			name:  "common key result",
			value: scriptResult(`"length"`),
			want:  "length",
		},
		{
			name:  "typeof result",
			value: scriptResult(`typeof 1`),
			want:  "number",
		},
		{
			name:  "unshared result",
			value: scriptResult(`"hello"`),
			want:  "hello",
		},
		{
			name:  "index string result",
			value: scriptResult(`Object.keys({42: 1})[0]`),
			want:  "42",
		},
		{
			name: "script exception",
			value: func(t *testing.T, vm *ekuma.VM, r *ekuma.Realm) ekuma.Value {
				_, err := runScriptInRealm(ctx, r, "throw", `throw ""`)
				se, ok := errors.AsType[*ekuma.ScriptError](err)
				if !ok {
					t.Fatalf("got %v, want a ScriptError", err)
				}
				return se.Value
			},
			want: "",
		},
		{
			name: "module exception",
			value: func(t *testing.T, vm *ekuma.VM, r *ekuma.Realm) ekuma.Value {
				m, err := r.ParseModule(t.Context(), "throw", `throw "a";`)
				if err != nil {
					t.Fatal(err)
				}
				p, err := m.Evaluate(ctx)
				if err != nil {
					t.Fatal(err)
				}
				return settled(t, p, ekuma.PromiseRejected)
			},
			want: "a",
		},
		{
			name:  "fulfilled promise",
			value: jsPromise(`Promise.resolve("a")`, ekuma.PromiseFulfilled),
			want:  "a",
		},
		{
			name:  "rejected promise",
			value: jsPromise(`Promise.reject("")`, ekuma.PromiseRejected),
			want:  "",
		},
		{
			name:  "rejected promise with an unshared string",
			value: jsPromise(`Promise.reject("hello")`, ekuma.PromiseRejected),
			want:  "hello",
		},
		{
			name:  "resolved NewPromise",
			value: hostPromise("a", false),
			want:  "a",
		},
		{
			name:  "rejected NewPromise",
			value: hostPromise("", true),
			want:  "",
		},
		{
			name:  "resolved NewPromise with an unshared string",
			value: hostPromise("hello", false),
			want:  "hello",
		},
		{
			name: "unhandled rejection",
			value: func(t *testing.T, vm *ekuma.VM, r *ekuma.Realm) ekuma.Value {
				var reason ekuma.Value
				vm.SetUnhandledRejection(func(_ context.Context, _, v ekuma.Value) {
					reason = v
				})
				if err := vm.Global().Set(ctx, "other", r.Global()); err != nil {
					t.Fatal(err)
				}
				// The initial realm runs the jobs and reports the promise of r.
				if _, err := runScript(ctx, vm, "reject", `other.Promise.reject("a")`); err != nil {
					t.Fatal(err)
				}
				return reason
			},
			want: "a",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			r := vm.NewRealm()
			for realm, name := range map[*ekuma.Realm]string{
				vm.InitialRealm(): "initial",
				r:                 "other",
			} {
				src := fmt.Sprintf(`String.prototype.marker = %[1]q; String.prototype.which = function() { return %[1]q; };`, name)
				if _, err := runScriptInRealm(ctx, realm, "marker", src); err != nil {
					t.Fatal(err)
				}
			}
			v := tc.value(t, &vm, r)
			if got := v.String(); v.Type() != ekuma.TypeString || got != tc.want {
				t.Errorf("got %v, want %q", v, tc.want)
			}
			if ekuma.ObjectCreationRealm(v) != r {
				t.Errorf("the string does not belong to the realm that made it")
			}
			var marker, which ekuma.Value
			read := r.FuncOf("read", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
				var err error
				if marker, err = v.Get(ctx, "marker"); err != nil {
					return nil, err
				}
				which, err = v.Call(ctx, "which")
				return nil, err
			})
			if _, err := read.Invoke(ctx); err != nil {
				t.Errorf("Get or Call in the realm: %v", err)
				return
			}
			if marker.String() != "other" || which.String() != "other" {
				t.Errorf("Get and Call in the realm: got %v and %v, want other", marker, which)
			}
		})
	}
}

// TestCrossRealmValueSharedStrings verifies that shared strings returned or thrown by Value
// methods on objects and functions of a non-initial realm are localized to that realm.
func TestCrossRealmValueSharedStrings(t *testing.T) {
	ctx := t.Context()
	sharedStrings := []struct {
		name string
		expr string
		goV  string
	}{
		{"empty", `""`, ""},
		{"ascii", `"a"`, "a"},
		{"commonKey", `"length"`, "length"},
		{"typeof", `typeof 1`, "number"},
		{"unshared", `"hello"`, "hello"},
	}

	for _, sc := range sharedStrings {
		t.Run(sc.name, func(t *testing.T) {
			var vm ekuma.VM
			r := vm.NewRealm()

			obj, err := runScriptInRealm(ctx, r, "setup", fmt.Sprintf(`({
				prop: %[1]s,
				0: %[1]s,
				m() { return %[1]s; },
				throwM() { throw %[1]s; },
				get throwGet() { throw %[1]s; },
				set throwSet(_) { throw %[1]s; },
			})`, sc.expr))
			if err != nil {
				t.Fatal(err)
			}
			fn, err := runScriptInRealm(ctx, r, "fn", fmt.Sprintf(`(function() { return %s; })`, sc.expr))
			if err != nil {
				t.Fatal(err)
			}
			throwFn, err := runScriptInRealm(ctx, r, "throwFn", fmt.Sprintf(`(function() { throw %s; })`, sc.expr))
			if err != nil {
				t.Fatal(err)
			}
			ctor, err := runScriptInRealm(ctx, r, "ctor", fmt.Sprintf(`(function() { throw %s; })`, sc.expr))
			if err != nil {
				t.Fatal(err)
			}
			hostFn := r.FuncOf("hostFn", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				return sc.goV, nil
			})
			hostThrowFn := r.FuncOf("hostThrowFn", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				return nil, &ekuma.ScriptError{Value: r.ValueOf(sc.goV)}
			})

			check := func(name string, v ekuma.Value) {
				t.Helper()
				if v.Type() != ekuma.TypeString || v.String() != sc.goV {
					t.Errorf("%s: got %v, want %q", name, v, sc.goV)
					return
				}
				if ekuma.ObjectCreationRealm(v) != r {
					t.Errorf("%s: ObjectCreationRealm = %p, want non-initial realm %p", name, ekuma.ObjectCreationRealm(v), r)
				}
			}
			checkThrown := func(name string, err error) {
				t.Helper()
				se, ok := errors.AsType[*ekuma.ScriptError](err)
				if !ok {
					t.Fatalf("%s: got %v, want *ScriptError", name, err)
				}
				check(name, se.Value)
			}

			v, err := fn.Invoke(ctx)
			if err != nil {
				t.Fatal(err)
			}
			check("Invoke", v)

			v, err = fn.InvokeWithThis(ctx, obj)
			if err != nil {
				t.Fatal(err)
			}
			check("InvokeWithThis", v)

			v, err = hostFn.Invoke(ctx)
			if err != nil {
				t.Fatal(err)
			}
			check("Realm.FuncOf Invoke", v)

			v, err = obj.Call(ctx, "m")
			if err != nil {
				t.Fatal(err)
			}
			check("Call", v)

			v, err = obj.CallWithValueKey(ctx, vm.ValueOf("m"))
			if err != nil {
				t.Fatal(err)
			}
			check("CallWithValueKey", v)

			v, err = obj.Get(ctx, "prop")
			if err != nil {
				t.Fatal(err)
			}
			check("Get", v)

			v, err = obj.GetWithValueKey(ctx, vm.ValueOf("prop"))
			if err != nil {
				t.Fatal(err)
			}
			check("GetWithValueKey", v)

			v, err = obj.Index(ctx, 0)
			if err != nil {
				t.Fatal(err)
			}
			check("Index", v)

			_, err = throwFn.Invoke(ctx)
			checkThrown("Invoke throw", err)

			_, err = throwFn.InvokeWithThis(ctx, obj)
			checkThrown("InvokeWithThis throw", err)

			_, err = ctor.New(ctx)
			checkThrown("New throw", err)

			_, err = hostThrowFn.Invoke(ctx)
			checkThrown("Realm.FuncOf throw", err)

			_, err = obj.Call(ctx, "throwM")
			checkThrown("Call throw", err)

			_, err = obj.CallWithValueKey(ctx, vm.ValueOf("throwM"))
			checkThrown("CallWithValueKey throw", err)

			_, err = obj.Get(ctx, "throwGet")
			checkThrown("Get throw", err)

			_, err = obj.GetWithValueKey(ctx, vm.ValueOf("throwGet"))
			checkThrown("GetWithValueKey throw", err)

			err = obj.Set(ctx, "throwSet", 1)
			checkThrown("Set throw", err)
		})
	}
}

// TestSharedStringsInParallelVMs tests that VMs running at the same time each read their own
// prototypes through the strings that all VMs share.
func TestSharedStringsInParallelVMs(t *testing.T) {
	script, err := ekuma.ParseUnboundScript(t.Context(), "parallel", `
		String.prototype.vm = id;
		Object.prototype[1] = id;
		const keys = [];
		for (const d of "0123456789") {
			keys[d] = d;
		}
		[""["vm"], "a".vm, "length".vm, "constructor".vm, (typeof 1).vm, ""[1], "a"[1], keys.length].join();
	`)
	if err != nil {
		t.Fatal(err)
	}
	// No VM runs before the goroutines start, so that the race detector sees the first uses of the
	// shared strings in every goroutine.
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			id := strconv.Itoa(g)
			want := strings.Repeat(id+",", 7) + "10"
			for range 10 {
				var vm ekuma.VM
				if err := vm.Global().Set(t.Context(), "id", id); err != nil {
					t.Error(err)
					return
				}
				v, err := vm.InitialRealm().BindScript(script).Evaluate(t.Context())
				if err != nil {
					t.Error(err)
					return
				}
				if got := v.String(); got != want {
					t.Errorf("VM %d: got %q, want %q", g, got, want)
					return
				}
			}
		})
	}
	wg.Wait()
}

// TestValueIntOutOfRange checks the int of the numbers that an int cannot hold.
func TestValueIntOutOfRange(t *testing.T) {
	var vm ekuma.VM
	for _, tt := range []struct {
		x    float64
		want int
	}{
		{
			x:    math.NaN(),
			want: 0,
		},
		{
			x:    math.Inf(1),
			want: math.MaxInt,
		},
		{
			x:    -1e300,
			want: math.MinInt,
		},
	} {
		if got := vm.ValueOf(tt.x).Int(); got != tt.want {
			t.Errorf("Int() of %v = %d, want %d", tt.x, got, tt.want)
		}
	}
}

// TestNilFunc checks that a nil Func panics when the function is created.
func TestNilFunc(t *testing.T) {
	for name, f := range map[string]func(vm *ekuma.VM){
		"ValueOf": func(vm *ekuma.VM) { vm.ValueOf(ekuma.Func(nil)) },
		"FuncOf":  func(vm *ekuma.VM) { vm.FuncOf("f", nil) },
	} {
		t.Run(name, func(t *testing.T) {
			var vm ekuma.VM
			defer func() {
				if recover() == nil {
					t.Error("a nil Func was accepted without a panic")
				}
			}()
			f(&vm)
		})
	}
}

func TestValueSize(t *testing.T) {
	// A Value is as large as its number and its pointer alone.
	type storageLayout struct {
		n float64
		o *byte
	}
	if got, want := reflect.TypeFor[value.Value]().Size(), reflect.TypeFor[storageLayout]().Size(); got != want {
		t.Errorf("value.Value size = %d, want %d", got, want)
	}
	type valueLayout struct {
		n float64
		o *byte
		r *byte
	}
	if got, want := reflect.TypeFor[ekuma.Value]().Size(), reflect.TypeFor[valueLayout]().Size(); got != want {
		t.Errorf("ekuma.Value size = %d, want %d", got, want)
	}
}

func TestValueNotComparable(t *testing.T) {
	for _, typ := range []reflect.Type{reflect.TypeFor[ekuma.Value](), reflect.TypeFor[value.Value]()} {
		if typ.Comparable() {
			t.Errorf("%v must not be comparable", typ)
		}
	}
}

func TestZeroValue(t *testing.T) {
	ctx := t.Context()
	var zero ekuma.Value
	if !zero.IsUndefined() {
		t.Errorf("the zero Value is not undefined")
	}
	if !zero.Equal(ekuma.Undefined()) {
		t.Errorf("the zero Value is not equal to Undefined")
	}
	var vm ekuma.VM
	f := vm.FuncOf("f", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		if len(args) == 0 {
			// Nothing is returned explicitly.
			return ekuma.Value{}, nil
		}
		return args[0], nil
	})
	if err := vm.Global().Set(ctx, "f", f); err != nil {
		t.Fatalf("Set: %v", err)
	}
	v, err := runScript(ctx, &vm, "zero", `[typeof f(), f(0) === 0, f(undefined) === undefined, f(null) === null, f("s"), f(1.5)].join()`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got, want := v.String(), "undefined,true,true,true,s,1.5"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUndefinedAndNull(t *testing.T) {
	u := ekuma.Undefined()
	if !u.IsUndefined() {
		t.Error("Undefined().IsUndefined() = false, want true")
	}
	if !u.Equal(ekuma.Value{}) {
		t.Error("Undefined().Equal(Value{}) = false, want true")
	}
	if got := u.Type(); got != ekuma.TypeUndefined {
		t.Errorf("Undefined().Type() = %v, want %v", got, ekuma.TypeUndefined)
	}
	if got := u.String(); got != "<undefined>" {
		t.Errorf("Undefined().String() = %q, want %q", got, "<undefined>")
	}

	n := ekuma.Null()
	if !n.IsNull() {
		t.Error("Null().IsNull() = false, want true")
	}
	if got := n.Type(); got != ekuma.TypeNull {
		t.Errorf("Null().Type() = %v, want %v", got, ekuma.TypeNull)
	}
	if got := n.String(); got != "<null>" {
		t.Errorf("Null().String() = %q, want %q", got, "<null>")
	}
}

func TestVMCopy(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	// A copy of an unused VM is a VM of its own.
	unused := ekuma.CopyVMForTest(&vm)
	if _, err := runScript(ctx, unused, "unused", "1"); err != nil {
		t.Errorf("runScript on a copy of an unused VM: %v", err)
	}
	if _, err := runScript(ctx, &vm, "used", "1"); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	used := ekuma.CopyVMForTest(&vm)
	func() {
		defer func() {
			if p := recover(); p != "ekuma: VM used through a copy" {
				t.Errorf("runScript on a copy of a used VM: panic = %v, want %q", p, "ekuma: VM used through a copy")
			}
		}()
		_, _ = runScript(ctx, used, "copy", "1")
	}()

	// A copy of an unusable VM still reports copy misuse first.
	var poisoned ekuma.VM
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, _ = runScript(canceled, &poisoned, "cancel", "1")
	poisonedCopy := ekuma.CopyVMForTest(&poisoned)
	func() {
		defer func() {
			if p := recover(); p != "ekuma: VM used through a copy" {
				t.Errorf("copy of unusable VM: panic = %v, want %q", p, "ekuma: VM used through a copy")
			}
		}()
		_, _ = runScript(ctx, poisonedCopy, "copy-unusable", "1")
	}()
}

func TestValueString(t *testing.T) {
	var vm ekuma.VM
	tests := []struct {
		in   ekuma.Value
		want string
	}{
		{in: vm.ValueOf("s"), want: "s"},
		{in: vm.ValueOf(42), want: "<number: 42>"},
		{in: vm.ValueOf(true), want: "<boolean: true>"},
		{in: ekuma.Undefined(), want: "<undefined>"},
		{in: ekuma.Null(), want: "<null>"},
		{in: vm.Global(), want: "<object>"},
		{in: vm.FuncOf("f", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) { return nil, nil }), want: "<function>"},
	}
	for _, tt := range tests {
		if got := tt.in.String(); got != tt.want {
			t.Errorf("String() = %q, want %q", got, tt.want)
		}
	}
}

func TestHTMLDDAType(t *testing.T) {
	var vm ekuma.VM
	dda := ekuma.NewHTMLDDA(vm.InitialRealm())
	if got := dda.Type(); got != ekuma.TypeFunction {
		t.Errorf("HTMLDDA.Type() = %v, want %v", got, ekuma.TypeFunction)
	}
}

func TestValues(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	global := vm.Global()
	if _, err := runScript(ctx, &vm, "setup", `
		var obj = { n: 1, get twice() { return this.n * 2; }, add(a, b) { return this.n + a + b; } };
		function Point(x, y) { this.x = x; this.y = y; }
		function sum(...a) { return a.reduce((s, v) => s + v, 0); }
		const lexical = 1;`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	obj, err := global.Get(ctx, "obj")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if err := obj.Set(ctx, "n", 5); err != nil {
		t.Errorf("Set: %v", err)
	}
	if v, err := obj.Get(ctx, "twice"); err != nil || v.Int() != 10 {
		t.Errorf("twice = %v, %v, want 10", v, err)
	}
	if v, err := obj.Call(ctx, "add", 1, 2); err != nil || v.Int() != 8 {
		t.Errorf("add = %v, %v, want 8", v, err)
	}

	sum, err := global.Get(ctx, "sum")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if v, err := sum.Invoke(ctx, 1, 2.5, int8(3)); err != nil || v.Float() != 6.5 {
		t.Errorf("sum = %v, %v, want 6.5", v, err)
	}

	point, err := global.Get(ctx, "Point")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	p, err := point.New(ctx, 3, 4)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if v, err := p.Get(ctx, "y"); err != nil || v.Int() != 4 {
		t.Errorf("y = %v, %v, want 4", v, err)
	}
	if ok, err := p.InstanceOf(ctx, point); err != nil || !ok {
		t.Errorf("InstanceOf = %v, %v, want true", ok, err)
	}
	if err := p.Delete(ctx, "y"); err != nil {
		t.Errorf("Delete: %v", err)
	}
	if v, err := p.Get(ctx, "y"); err != nil || !v.IsUndefined() {
		t.Errorf("y after Delete = %v, %v, want undefined", v, err)
	}

	// Go values convert to JavaScript values, including nested ones.
	arr := vm.ValueOf([]any{"a", nil, map[string]any{"k": true}})
	if n, err := arr.Get(ctx, "length"); err != nil || n.Int() != 3 {
		t.Errorf("length = %v, %v, want 3", n, err)
	}
	if err := arr.SetIndex(ctx, 3, "z"); err != nil {
		t.Errorf("SetIndex: %v", err)
	}
	json, err := runScript(ctx, &vm, "describe", `(function(a) { return a.map(x => x === null ? "null" : typeof x === "object" ? "k=" + x.k : x).join(); })`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if v, err := json.Invoke(ctx, arr); err != nil || v.String() != "a,null,k=true,z" {
		t.Errorf("describe = %v, %v, want a,null,k=true,z", v, err)
	}
	if v, err := arr.Index(ctx, 0); err != nil || !v.Equal(vm.ValueOf("a")) {
		t.Errorf("Index(0) = %v, %v, want a", v, err)
	}

	// A string has properties too, and its length counts UTF-16 code units.
	if n, err := vm.ValueOf("h\u00e9\U0001F600").Get(ctx, "length"); err != nil || n.Int() != 4 {
		t.Errorf("length of a string = %v, %v, want 4", n, err)
	}

	// The refusals of JavaScript come back as exceptions, and a value of the wrong type as a ValueError.
	ex := (*ekuma.ScriptError)(nil)
	if _, err := obj.Call(ctx, "missing"); !errors.As(err, &ex) {
		t.Errorf("calling a missing method: got %v, want *ekuma.ScriptError", err)
	}
	ve := (*ekuma.ValueError)(nil)
	if _, err := obj.Invoke(ctx); !errors.As(err, &ve) {
		t.Errorf("invoking an object: got %v, want *ekuma.ValueError", err)
	}
	if err := ekuma.Undefined().Set(ctx, "x", 1); !errors.As(err, &ve) {
		t.Errorf("setting a property of undefined: got %v, want *ekuma.ValueError", err)
	}
	if _, err := vm.ValueOf(1).Get(ctx, "x"); !errors.As(err, &ve) {
		t.Errorf("getting a property of a number: got %v, want *ekuma.ValueError", err)
	}
	// A lexical declaration is not a property of the global object.
	if v, err := global.Get(ctx, "lexical"); err != nil || !v.IsUndefined() {
		t.Errorf("Get(lexical) = %v, %v, want undefined", v, err)
	}
}

func TestValueLargeIndex(t *testing.T) {
	const key = "9007199254740993"
	index, err := strconv.Atoi(key)
	if errors.Is(err, strconv.ErrRange) {
		t.Skip("index requires a 64-bit int")
	}
	if err != nil {
		t.Fatal(err)
	}
	var vm ekuma.VM
	obj := vm.ValueOf(map[string]any{key: "original"})
	if got, err := obj.Index(t.Context(), index); err != nil || got.String() != "original" {
		t.Errorf("Index(%d) = %v, %v, want original", index, got, err)
	}
	if err := obj.SetIndex(t.Context(), index, "updated"); err != nil {
		t.Errorf("SetIndex(%d): %v", index, err)
	}
	if got, err := obj.Get(t.Context(), key); err != nil || got.String() != "updated" {
		t.Errorf("Get(%q) = %v, %v, want updated", key, got, err)
	}
}

func TestValueKeys(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	keys, err := runScript(ctx, &vm, "keys", `({ sym: Symbol("k"), obj: { toString() { return "n"; } }, iter: Symbol.iterator })`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	sym, err := keys.Get(ctx, "sym")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	o := vm.ValueOf(map[string]any{"n": 1})
	if err := o.SetWithValueKey(ctx, sym, 2); err != nil {
		t.Errorf("SetWithValueKey: %v", err)
	}
	if v, err := o.GetWithValueKey(ctx, sym); err != nil || v.Int() != 2 {
		t.Errorf("o[sym] = %v, %v, want 2", v, err)
	}
	if err := o.DeleteWithValueKey(ctx, sym); err != nil {
		t.Errorf("DeleteWithValueKey: %v", err)
	}
	if v, err := o.GetWithValueKey(ctx, sym); err != nil || !v.IsUndefined() {
		t.Errorf("o[sym] after DeleteWithValueKey = %v, %v, want undefined", v, err)
	}

	// An object key is converted the way o[key] converts it.
	obj, err := keys.Get(ctx, "obj")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if v, err := o.GetWithValueKey(ctx, obj); err != nil || v.Int() != 1 {
		t.Errorf("o[obj] = %v, %v, want 1", v, err)
	}

	// A store that fails converts its key once.
	counted, err := runScript(ctx, &vm, "counted", `var n = 0; ({ frozen: Object.freeze({}), key: { toString() { n++; return "x"; } }, count() { return n; } })`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	frozen, err := counted.Get(ctx, "frozen")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	key, err := counted.Get(ctx, "key")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	var serr *ekuma.ScriptError
	if err := frozen.SetWithValueKey(ctx, key, 1); !errors.As(err, &serr) {
		t.Errorf("SetWithValueKey on a frozen object: got %v, want *ekuma.ScriptError", err)
	}
	if v, err := counted.Call(ctx, "count"); err != nil || v.Int() != 1 {
		t.Errorf("key conversions = %v, %v, want 1", v, err)
	}

	iter, err := keys.Get(ctx, "iter")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	it, err := vm.ValueOf([]any{"a"}).CallWithValueKey(ctx, iter)
	if err != nil {
		t.Fatalf("CallWithValueKey: %v", err)
	}
	next, err := it.Call(ctx, "next")
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if v, err := next.Get(ctx, "value"); err != nil || v.String() != "a" {
		t.Errorf("first value = %v, %v, want a", v, err)
	}
}

func TestFloatNaN(t *testing.T) {
	var vm ekuma.VM
	// The NaNs differ in their bits.
	for _, src := range []string{
		`0/0`,
		`NaN`,
		`new Float64Array(new Uint32Array([1, 0xfff80000]).buffer)[0]`,
	} {
		v, err := runScript(t.Context(), &vm, "nan", src)
		if err != nil {
			t.Fatalf("runScript(%q): %v", src, err)
		}
		if got, want := math.Float64bits(v.Float()), uint64(0x7ff8000000000000); got != want {
			t.Errorf("%s: got %#x, want %#x", src, got, want)
		}
	}
}

// TestBigIntTooLarge checks that a Go BigInt beyond the largest BigInt of 2^30 bits does not
// enter the VM.
func TestBigIntTooLarge(t *testing.T) {
	var vm ekuma.VM
	tooLarge := new(big.Int).Lsh(big.NewInt(1), 1<<30)
	if got := recoverHostPanic(func() { vm.ValueOf(tooLarge) }); got == nil {
		t.Errorf("ValueOf of a BigInt of 2^30+1 bits did not panic")
	}
	if err := vm.Global().Set(t.Context(), "tooLarge", vm.FuncOf("tooLarge", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		return tooLarge, nil
	})); err != nil {
		t.Fatal(err)
	}
	if got := run(t, &vm, `try { tooLarge(); "no error"; } catch (e) { e instanceof RangeError; }`); got != "true" {
		t.Errorf("a Func result of 2^30+1 bits: got %s, want a RangeError", got)
	}
}

func TestBigInt(t *testing.T) {
	var vm ekuma.VM
	for _, want := range []string{
		"1180591620717411303425",
		"-36893488147419103232",
		// The ends of the range of int64 and the values just outside it.
		"9223372036854775807",
		"-9223372036854775808",
		"9223372036854775808",
		"-9223372036854775809",
	} {
		x, _ := new(big.Int).SetString(want, 10)
		v := vm.ValueOf(x)
		x.SetInt64(0)
		js, err := runScript(t.Context(), &vm, "bigint", want+"n")
		if err != nil {
			t.Fatalf("runScript: %v", err)
		}
		if !v.Equal(js) {
			t.Errorf("ValueOf(%s) is not equal to %sn", want, want)
		}
		if got := js.BigInt(); got.String() != want {
			t.Errorf("BigInt() of %sn = %v, want %s", want, got, want)
		}
		if got := js.Type(); got != ekuma.TypeBigInt {
			t.Errorf("Type() of %sn = %v, want %v", want, got, ekuma.TypeBigInt)
		}
		got := v.BigInt()
		if got.String() != want {
			t.Errorf("BigInt() = %v, want %s", got, want)
		}
		got.SetInt64(0)
		if got := v.BigInt(); got.String() != want {
			t.Errorf("BigInt() after modifying a previous result = %v, want %s", got, want)
		}
	}

	defer func() {
		ve, ok := recover().(*ekuma.ValueError)
		if !ok || ve.Method != "Value.BigInt" || ve.Type != ekuma.TypeNumber {
			t.Errorf("BigInt() of a number panicked with %v, want a *ekuma.ValueError", ve)
		}
	}()
	vm.ValueOf(1).BigInt()
}

// TestCopyBytes tests CopyBytesToGo and CopyBytesToJS.
func TestCopyBytes(t *testing.T) {
	var vm ekuma.VM
	run := func(src string) ekuma.Value {
		t.Helper()
		v, err := runScript(t.Context(), &vm, "test", src)
		if err != nil {
			t.Fatalf("runScript: %v", err)
		}
		return v
	}

	// The copy is truncated to the shorter side.
	dst := make([]byte, 2)
	if n := ekuma.CopyBytesToGo(dst, run("new Uint8Array([1, 2, 3])")); n != 2 || !slices.Equal(dst, []byte{1, 2}) {
		t.Errorf("CopyBytesToGo: got %d, %v, want 2, [1 2]", n, dst)
	}
	dst = make([]byte, 3)
	if n := ekuma.CopyBytesToGo(dst, run("new Uint8ClampedArray([4, 5])")); n != 2 || !slices.Equal(dst, []byte{4, 5, 0}) {
		t.Errorf("CopyBytesToGo with a Uint8ClampedArray: got %d, %v, want 2, [4 5 0]", n, dst)
	}

	a := run("var a = new Uint8ClampedArray(3); a")
	if n := ekuma.CopyBytesToJS(a, []byte{6, 7, 8, 9}); n != 3 {
		t.Errorf("CopyBytesToJS: got %d, want 3", n)
	}
	if got := run("a.join()").String(); got != "6,7,8" {
		t.Errorf("CopyBytesToJS: got %s, want 6,7,8", got)
	}

	// A view on a detached buffer has no bytes.
	d := run("var d = new Uint8Array(2); d.buffer.transfer(); d")
	if n := ekuma.CopyBytesToGo(make([]byte, 2), d); n != 0 {
		t.Errorf("CopyBytesToGo with a detached buffer: got %d, want 0", n)
	}
	if n := ekuma.CopyBytesToJS(d, []byte{1, 2}); n != 0 {
		t.Errorf("CopyBytesToJS with a detached buffer: got %d, want 0", n)
	}

	expectValueError := func(name string, f func()) {
		t.Helper()
		defer func() {
			t.Helper()
			r := recover()
			var verr *ekuma.ValueError
			if err, ok := r.(error); !ok || !errors.As(err, &verr) {
				t.Errorf("%s: got panic %v, want a *ValueError", name, r)
			}
		}()
		f()
	}
	expectValueError("CopyBytesToGo with an Int8Array", func() {
		ekuma.CopyBytesToGo(make([]byte, 1), run("new Int8Array(1)"))
	})
	im := run("var im = new Uint8Array(new Uint8Array([1]).buffer.transferToImmutable()); im")
	expectValueError("CopyBytesToJS with an immutable buffer", func() {
		ekuma.CopyBytesToJS(im, []byte{2})
	})
	if got := run("im[0]").Int(); got != 1 {
		t.Errorf("immutable element: got %d, want 1", got)
	}
	// An immutable buffer can still be read.
	dst = make([]byte, 1)
	if n := ekuma.CopyBytesToGo(dst, im); n != 1 || dst[0] != 1 {
		t.Errorf("CopyBytesToGo with an immutable buffer: got %d, %v, want 1, [1]", n, dst)
	}
}

// TestNewArrayBuffer tests that Go and JavaScript see the writes of each other at once through
// views of an ArrayBuffer over a Go slice at different byte offsets.
func TestNewArrayBuffer(t *testing.T) {
	var vm ekuma.VM
	b := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	if err := vm.Global().Set(t.Context(), "buf", vm.NewArrayBuffer(b)); err != nil {
		t.Fatalf("Set: %v", err)
	}
	// poke writes b while JavaScript runs, as WebAssembly code does.
	poke := vm.FuncOf("poke", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		b[args[0].Int()] = byte(args[1].Int())
		return nil, nil
	})
	if err := vm.Global().Set(t.Context(), "poke", poke); err != nil {
		t.Fatalf("Set: %v", err)
	}
	b[0] = 99
	got := run(t, &vm, `
		var u8 = new Uint8Array(buf);
		var tail = new Uint8Array(buf, 4, 2);
		var dv = new DataView(buf, 2);
		u8[1] = 88;
		tail[1] = 77;
		dv.setUint16(4, 0x0102, true);
		poke(3, 66);
		[buf.byteLength, u8[0], dv.getUint8(1)].join()`)
	if want := "8,99,66"; got != want {
		t.Errorf("JavaScript reads: got %s, want %s", got, want)
	}
	if want := []byte{99, 88, 3, 66, 5, 77, 2, 1}; !slices.Equal(b, want) {
		t.Errorf("Go reads: got %v, want %v", b, want)
	}

	// A view created before a write from Go sees it.
	b[4] = 55
	if got, want := run(t, &vm, "tail[0]"), "55"; got != want {
		t.Errorf("tail[0]: got %s, want %s", got, want)
	}
}

func TestDataViewBounds(t *testing.T) {
	var vm ekuma.VM
	if err := vm.Global().Set(t.Context(), "hostBuffer", vm.NewArrayBuffer(nil)); err != nil {
		t.Fatal(err)
	}
	run(t, &vm, `const hostView = new DataView(hostBuffer);`)
	for _, tc := range []struct {
		src  string
		want string
	}{
		{
			src:  "hostView.getUint8(0)",
			want: "RangeError",
		},
		{
			src:  "hostView.setUint8(0, 1)",
			want: "RangeError",
		},
	} {
		got := run(t, &vm, "try { "+tc.src+" } catch (e) { e.constructor.name }")
		if got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.src, got, tc.want)
		}
	}
}

// TestRealmNewArrayBuffer tests that an ArrayBuffer of a realm is an instance of the ArrayBuffer
// of that realm, and that an empty one is not detached.
func TestRealmNewArrayBuffer(t *testing.T) {
	var vm ekuma.VM
	r := vm.NewRealm()
	buf := r.NewArrayBuffer(nil)
	ctor, err := r.Global().Get(t.Context(), "ArrayBuffer")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if ok, err := buf.InstanceOf(t.Context(), ctor); err != nil || !ok {
		t.Errorf("InstanceOf: got %v, %v, want true", ok, err)
	}
	if got, err := buf.Get(t.Context(), "detached"); err != nil || got.Bool() {
		t.Errorf("detached: got %v, %v, want false", got, err)
	}
}

// TestDetachArrayBuffer tests that detaching an ArrayBuffer over a Go slice from a Go function,
// as WebAssembly memory grows, leaves every view without bytes, and that the replacement buffer
// has the new value.
func TestDetachArrayBuffer(t *testing.T) {
	var vm ekuma.VM
	mem := []byte{1, 2, 3, 4}
	buf := vm.NewArrayBuffer(mem)
	if err := vm.Global().Set(t.Context(), "buf", buf); err != nil {
		t.Fatalf("Set: %v", err)
	}
	grow := vm.FuncOf("grow", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		vm.DetachArrayBuffer(buf)
		// Detaching a detached buffer does nothing.
		vm.DetachArrayBuffer(buf)
		mem = append(mem, 0, 0, 0, 0)
		buf = vm.NewArrayBuffer(mem)
		return buf, nil
	})
	if err := vm.Global().Set(t.Context(), "grow", grow); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got := run(t, &vm, `
		var old = buf;
		var u8 = new Uint8Array(old);
		var tracking = new Uint8Array(old, 1);
		var dv = new DataView(old);
		u8[0] = 10;
		var nu = grow();
		u8[1] = 20;
		var dvError;
		try {
			dv.getUint8(0);
		} catch (e) {
			dvError = e.constructor.name;
		}
		new Uint8Array(nu)[4] = 30;
		[old.detached, old.byteLength, u8.length, u8[0], tracking.length, dvError, nu.detached, nu.byteLength].join()`)
	if want := "true,0,0,,0,TypeError,false,8"; got != want {
		t.Errorf("JavaScript reads: got %s, want %s", got, want)
	}
	if want := []byte{10, 2, 3, 4, 30, 0, 0, 0}; !slices.Equal(mem, want) {
		t.Errorf("Go reads: got %v, want %v", mem, want)
	}

	// An immutable buffer cannot be detached.
	im, err := runScript(t.Context(), &vm, "test", "new ArrayBuffer(1).transferToImmutable()")
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	func() {
		defer func() {
			if x := recover(); x == nil {
				t.Errorf("DetachArrayBuffer of an immutable buffer: got no panic")
			} else if _, ok := x.(*ekuma.ValueError); !ok {
				t.Errorf("DetachArrayBuffer of an immutable buffer: got panic %v, want a *ValueError", x)
			}
		}()
		vm.DetachArrayBuffer(im)
	}()
	if got, err := im.Get(t.Context(), "detached"); err != nil || got.Bool() {
		t.Errorf("detached: got %v, %v, want false", got, err)
	}
}

func TestDetachArrayBufferCopiedVM(t *testing.T) {
	var vm ekuma.VM
	buf := vm.NewArrayBuffer([]byte{1})
	copied := ekuma.CopyVMForTest(&vm)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("DetachArrayBuffer on a copy of a used VM did not panic")
			}
		}()
		copied.DetachArrayBuffer(buf)
	}()
	if got, err := buf.Get(t.Context(), "detached"); err != nil || got.Bool() {
		t.Errorf("detached after using the copy: got %v, %v, want false", got, err)
	}
}

// TestNewArrayBufferTransfer tests that JavaScript can neither transfer nor resize an ArrayBuffer
// over a Go slice, and that its views keep the slice.
func TestNewArrayBufferTransfer(t *testing.T) {
	var vm ekuma.VM
	b := []byte{1, 2}
	if err := vm.Global().Set(t.Context(), "buf", vm.NewArrayBuffer(b)); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got := run(t, &vm, `
		var u8 = new Uint8Array(buf);
		var errors = [];
		for (const f of [
			() => buf.transfer(),
			() => buf.transferToFixedLength(),
			() => buf.transferToImmutable(),
			() => buf.resize(1),
		]) {
			try {
				f();
				errors.push("none");
			} catch (e) {
				errors.push(e.constructor.name);
			}
		}
		u8[1] = 3;
		[errors, buf.detached, buf.resizable].join()`)
	if want := "TypeError,TypeError,TypeError,TypeError,false,false"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if want := []byte{1, 3}; !slices.Equal(b, want) {
		t.Errorf("Go reads: got %v, want %v", b, want)
	}
}

// TestNewArrayBufferAliasedSet tests that %TypedArray%.prototype.set does not corrupt data when
// two host-created ArrayBuffers alias the same Go slice, on both the converting and same-type paths.
func TestNewArrayBufferAliasedSet(t *testing.T) {
	t.Run("converting", func(t *testing.T) {
		var vm ekuma.VM
		b := make([]byte, 8)
		if err := vm.Global().Set(t.Context(), "x", vm.NewArrayBuffer(b)); err != nil {
			t.Fatalf("Set x: %v", err)
		}
		if err := vm.Global().Set(t.Context(), "y", vm.NewArrayBuffer(b)); err != nil {
			t.Fatalf("Set y: %v", err)
		}
		got := run(t, &vm, `
			new Uint8Array(x).set([1, 2, 3, 4]);
			const d = new Uint16Array(y);
			d.set(new Uint8Array(x, 0, 4));
			[...d].join()`)
		if want := "1,2,3,4"; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
		if want := []byte{1, 0, 2, 0, 3, 0, 4, 0}; !slices.Equal(b, want) {
			t.Errorf("backing bytes: got %v, want %v", b, want)
		}
	})

	t.Run("same-type", func(t *testing.T) {
		var vm ekuma.VM
		n := value.PollChunk + 16
		b := make([]byte, n+1)
		for i := range b {
			b[i] = byte(i%251 + 1)
		}
		want := slices.Clone(b[:n])
		if err := vm.Global().Set(t.Context(), "x", vm.NewArrayBuffer(b)); err != nil {
			t.Fatalf("Set x: %v", err)
		}
		if err := vm.Global().Set(t.Context(), "y", vm.NewArrayBuffer(b)); err != nil {
			t.Fatalf("Set y: %v", err)
		}
		run(t, &vm, fmt.Sprintf(`new Uint8Array(y, 1, %d).set(new Uint8Array(x, 0, %d))`, n, n))
		if !slices.Equal(b[1:], want) {
			t.Errorf("same-type aliased set corrupted data at poll boundary: got %v, want %v",
				b[value.PollChunk:value.PollChunk+8],
				want[value.PollChunk-1:value.PollChunk+7])
		}
	})
}

func TestNewArrayBufferAliasedSlice(t *testing.T) {
	t.Run("TypedArray", func(t *testing.T) {
		var vm ekuma.VM
		b := []byte{1, 2, 3, 4, 5, 6, 7, 8}
		if err := vm.Global().Set(t.Context(), "buf1", vm.NewArrayBuffer(b)); err != nil {
			t.Fatalf("Set buf1: %v", err)
		}
		if err := vm.Global().Set(t.Context(), "buf2", vm.NewArrayBuffer(b)); err != nil {
			t.Fatalf("Set buf2: %v", err)
		}
		got := run(t, &vm, `
			var a = new Uint8Array(buf1, 0, 6);
			a.constructor = { [Symbol.species]: function (n) { return new Uint8Array(buf2, 2, n); } };
			a.slice();
			new Uint8Array(buf1).join()`)
		if want := "1,2,1,2,1,2,1,2"; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})

	t.Run("ArrayBuffer", func(t *testing.T) {
		var vm ekuma.VM
		b := []byte{1, 2, 3, 4, 5, 6, 7, 8}
		if err := vm.Global().Set(t.Context(), "buf1", vm.NewArrayBuffer(b[:6])); err != nil {
			t.Fatalf("Set buf1: %v", err)
		}
		if err := vm.Global().Set(t.Context(), "buf2", vm.NewArrayBuffer(b[2:8])); err != nil {
			t.Fatalf("Set buf2: %v", err)
		}
		got := run(t, &vm, `
			buf1.constructor = { [Symbol.species]: function () { return buf2; } };
			buf1.slice();
			new Uint8Array(buf1).join() + "|" + new Uint8Array(buf2).join()`)
		if want := "1,2,1,2,1,2|1,2,1,2,1,2"; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})
}

func TestFuncErrors(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	var caught ekuma.Value
	funcs := map[string]ekuma.Func{
		"goError": func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			return nil, errors.New("from Go")
		},
		"typeError": func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			c, err := vm.Global().Get(ctx, "TypeError")
			if err != nil {
				return nil, err
			}
			e, err := c.New(ctx, "bad type")
			if err != nil {
				return nil, err
			}
			return nil, &ekuma.ScriptError{Value: e}
		},
		"throwValue": func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			return nil, &ekuma.ScriptError{Value: args[0]}
		},
		"rethrow": func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			// The error of a nested script passes through unchanged, even when it is wrapped.
			_, err := runScript(ctx, &vm, "inner", `throw globalThis.marker = {}`)
			return nil, fmt.Errorf("wrapped: %w", err)
		},
		"keep": func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			caught = args[0]
			return ekuma.Undefined(), nil
		},
	}
	for name, f := range funcs {
		if err := vm.Global().Set(ctx, name, vm.FuncOf(name, f)); err != nil {
			t.Fatalf("Set: %v", err)
		}
	}
	v, err := runScript(ctx, &vm, "errors", `
		function attempt(f, ...a) { try { f(...a); } catch (e) { return e; } }
		var g = attempt(goError), t = attempt(typeError), s = attempt(throwValue, "str"), r = attempt(rethrow);
		keep(t);
		[g instanceof Error, g.constructor === Error, g.message, t instanceof TypeError, t.message, s, r === marker].join()`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got, want := v.String(), "true,true,from Go,true,bad type,str,true"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := caught.Type(); got != ekuma.TypeObject {
		t.Errorf("the thrown TypeError reached the function as %v, want object", got)
	}

	// An error that no script catches comes back from Script.Evaluate as a *ScriptError.
	_, err = runScript(ctx, &vm, "uncaught", `typeError()`)
	if ex := (*ekuma.ScriptError)(nil); !errors.As(err, &ex) {
		t.Errorf("got %T, want *ekuma.ScriptError", err)
	}

	// A ScriptError describes any thrown value, including one that belongs to no VM.
	for _, v := range []ekuma.Value{ekuma.Undefined(), vm.ValueOf(1), vm.ValueOf("s"), vm.Global()} {
		if msg := (&ekuma.ScriptError{Value: v}).Error(); msg == "" {
			t.Errorf("the message of a ScriptError for %v is empty", v)
		}
	}
}

// TestErrorUnwrap checks that an exception made from a Go error unwraps to that error.
func TestErrorUnwrap(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	fail := vm.FuncOf("fail", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		return nil, fmt.Errorf("fail: %w", io.EOF)
	})
	if err := vm.Global().Set(ctx, "fail", fail); err != nil {
		t.Fatalf("Set: %v", err)
	}
	for _, tc := range []struct {
		name   string
		src    string
		wantIs bool
	}{
		{
			name:   "uncaught",
			src:    `fail()`,
			wantIs: true,
		},
		{
			name:   "rejected promise",
			src:    `(async () => fail())()`,
			wantIs: true,
		},
		{
			name:   "rethrown",
			src:    `try { fail(); } catch (e) { throw e; }`,
			wantIs: true,
		},
		{
			name:   "thrown by script",
			src:    `try { fail(); } catch (e) { throw new Error(e.message); }`,
			wantIs: false,
		},
	} {
		v, err := runScript(ctx, &vm, tc.name, tc.src)
		if err == nil {
			st, r := v.PromiseState()
			if st != ekuma.PromiseRejected {
				t.Errorf("%s: got %v, want rejected", tc.name, st)
				continue
			}
			err = &ekuma.ScriptError{Value: r}
		}
		ex, ok := errors.AsType[*ekuma.ScriptError](err)
		if !ok {
			t.Errorf("%s: got %T, want *ekuma.ScriptError", tc.name, err)
			continue
		}
		if got := errors.Is(err, io.EOF); got != tc.wantIs {
			t.Errorf("%s: errors.Is(err, io.EOF) = %v, want %v", tc.name, got, tc.wantIs)
		}
		if !tc.wantIs && ex.Unwrap() != nil {
			t.Errorf("%s: Unwrap() = %v, want nil", tc.name, ex.Unwrap())
		}
	}
}

func TestErrors(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	if _, err := runScript(ctx, &vm, "syntax", `var = 1`); err == nil {
		t.Errorf("a syntax error was not reported")
	} else if se := (*ekuma.SyntaxError)(nil); !errors.As(err, &se) {
		t.Errorf("got %T, want *ekuma.SyntaxError", err)
	}
	if _, err := runScript(ctx, &vm, "throw", `null.x`); err == nil {
		t.Errorf("an exception was not reported")
	} else if ex := (*ekuma.ScriptError)(nil); !errors.As(err, &ex) {
		t.Errorf("got %T, want *ekuma.ScriptError", err)
	}
	// The VM stays usable after an exception.
	v, err := runScript(ctx, &vm, "after", `1 + 1`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if n := v.Float(); n != 2 {
		t.Errorf("got %v, want 2", n)
	}
}

func TestSyntaxErrorColumn(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	t.Run("parser error", func(t *testing.T) {
		// 'é' (2 UTF-8 bytes) and '😀' (4 UTF-8 bytes, 2 UTF-16 code units) each count as 1 column.
		// Column 21 is '=' in "var = 1;".
		_, err := vm.ParseScript(ctx, "minified.js", `const s = "é😀"; var = 1;`)
		se, ok := errors.AsType[*ekuma.SyntaxError](err)
		if !ok {
			t.Fatalf("got %v, want *ekuma.SyntaxError", err)
		}
		if se.File != "minified.js" || se.Line != 1 || se.Column != 21 {
			t.Errorf("got %s:%d:%d, want minified.js:1:21", se.File, se.Line, se.Column)
		}
		if wantSuffix := " (minified.js:1:21)"; !strings.HasSuffix(se.Error(), wantSuffix) {
			t.Errorf("Error() = %q, want suffix %q", se.Error(), wantSuffix)
		}
	})

	t.Run("compiler error", func(t *testing.T) {
		// Direct eval redeclaring an enclosing lexical variable is rejected by the compiler.
		// Inside the eval string, column 21 is 'x' in "var x = 2".
		_, err := runScript(ctx, &vm, "eval.js", `{ let x = 1; eval('const s = "é😀"; var x = 2'); }`)
		ex, ok := errors.AsType[*ekuma.ScriptError](err)
		if !ok {
			t.Fatalf("got %v, want *ekuma.ScriptError", err)
		}
		msg, err := ex.Value.Get(ctx, "message")
		if err != nil {
			t.Fatal(err)
		}
		if wantSuffix := " (<eval>:1:21)"; !strings.HasSuffix(msg.String(), wantSuffix) {
			t.Errorf("message = %q, want suffix %q", msg.String(), wantSuffix)
		}
	})

	t.Run("Function constructor", func(t *testing.T) {
		_, err := runScript(ctx, &vm, "fn.js", `new Function('const s = "é😀"; var = 1;')`)
		ex, ok := errors.AsType[*ekuma.ScriptError](err)
		if !ok {
			t.Fatalf("got %v, want *ekuma.ScriptError", err)
		}
		msg, err := ex.Value.Get(ctx, "message")
		if err != nil {
			t.Fatal(err)
		}
		// Function wraps body after "function anonymous(\n) {\n", so the body is on line 3.
		if wantSuffix := " (<anonymous>:3:21)"; !strings.HasSuffix(msg.String(), wantSuffix) {
			t.Errorf("message = %q, want suffix %q", msg.String(), wantSuffix)
		}
	})

	t.Run("zero column omitted", func(t *testing.T) {
		se := &ekuma.SyntaxError{
			File:    "app.js",
			Line:    4,
			Message: "bad syntax",
		}
		want := "SyntaxError: bad syntax (app.js:4)"
		if got := se.Error(); got != want {
			t.Errorf("Error() = %q, want %q", got, want)
		}
	})
}

func TestHostJobBoundary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		src   string
		call  func(context.Context, ekuma.Value) error
		throw bool
	}{
		{
			name: "getter",
			src:  `({ get x() { queue(); return 1; } })`,
			call: func(ctx context.Context, v ekuma.Value) error {
				_, err := v.Get(ctx, "x")
				return err
			},
		},
		{
			name: "setter",
			src:  `({ set x(v) { queue(); } })`,
			call: func(ctx context.Context, v ekuma.Value) error {
				return v.Set(ctx, "x", 1)
			},
		},
		{
			name: "delete trap",
			src:  `new Proxy({}, { deleteProperty() { queue(); return true; } })`,
			call: func(ctx context.Context, v ekuma.Value) error {
				return v.Delete(ctx, "x")
			},
		},
		{
			name: "instanceof",
			src:  `({ [Symbol.hasInstance]() { queue(); return true; } })`,
			call: func(ctx context.Context, v ekuma.Value) error {
				_, err := ekuma.Undefined().InstanceOf(ctx, v)
				return err
			},
		},
		{
			name: "throwing function",
			src:  `(function() { queue(); throw sentinel; })`,
			call: func(ctx context.Context, v ekuma.Value) error {
				_, err := v.Invoke(ctx)
				return err
			},
			throw: true,
		},
		{
			name: "throwing method",
			src:  `({ x() { queue(); throw sentinel; } })`,
			call: func(ctx context.Context, v ekuma.Value) error {
				_, err := v.Call(ctx, "x")
				return err
			},
			throw: true,
		},
		{
			name: "throwing method getter",
			src:  `({ get x() { queue(); throw sentinel; } })`,
			call: func(ctx context.Context, v ekuma.Value) error {
				_, err := v.Call(ctx, "x")
				return err
			},
			throw: true,
		},
		{
			name: "throwing constructor",
			src:  `(function() { queue(); throw sentinel; })`,
			call: func(ctx context.Context, v ekuma.Value) error {
				_, err := v.New(ctx)
				return err
			},
			throw: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			sentinel, err := runScript(t.Context(), &vm, "setup", `
				var sentinel = {};
				function queue() { Promise.resolve().then(() => { throw sentinel; }); }
				sentinel;
			`)
			if err != nil {
				t.Fatal(err)
			}
			v, err := runScript(t.Context(), &vm, "target", tc.src)
			if err != nil {
				t.Fatal(err)
			}
			var reports int
			vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
				reports++
				if !reason.Equal(sentinel) {
					t.Error("rejection lost its identity")
				}
			})
			err = tc.call(t.Context(), v)
			if tc.throw {
				var ex *ekuma.ScriptError
				if !errors.As(err, &ex) || !ex.Value.Equal(sentinel) {
					t.Errorf("got %v, want the original thrown value", err)
				}
			} else if err != nil {
				t.Error(err)
			}
			if reports != 1 {
				t.Errorf("rejection reports before return = %d, want 1", reports)
			}
		})
	}
}

func TestReentrantGetterJobs(t *testing.T) {
	var vm ekuma.VM
	read := vm.FuncOf("read", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		_, err := args[0].Get(t.Context(), "x")
		return nil, err
	})
	if err := vm.Global().Set(t.Context(), "read", read); err != nil {
		t.Fatal(err)
	}
	v, err := runScript(t.Context(), &vm, "nested", `
		var ran = false;
		var sentinel = {};
		try {
			read({ get x() { Promise.resolve().then(() => ran = true); throw sentinel; } });
		} catch (e) {
			if (e !== sentinel) throw new Error("wrong exception");
		}
		ran;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if v.Truthy() {
		t.Error("jobs ran during the reentrant getter")
	}
	v, err = vm.Global().Get(t.Context(), "ran")
	if err != nil {
		t.Fatal(err)
	}
	if !v.Truthy() {
		t.Error("jobs did not run at the outermost return")
	}
}

func TestGetCancellation(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{
			name: "getter",
			body: `stop(); for (let i = 0; i < 2; i++) {}`,
		},
		{
			name: "promise job",
			body: `Promise.resolve().then(() => { stop(); for (let i = 0; i < 2; i++) {} });`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)
				cause := errors.New("stop property read")
				stop := vm.FuncOf("stop", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					cancel(cause)
					synctest.Wait()
					return nil, nil
				})
				if err := vm.Global().Set(t.Context(), "stop", stop); err != nil {
					t.Fatal(err)
				}
				obj, err := runScript(t.Context(), &vm, "setup", `({ get result() { `+tc.body+` return 1; }, stable: 42 })`)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := obj.Get(ctx, "result"); !errors.Is(err, cause) {
					t.Errorf("Get(result): got %v, want %v", err, cause)
				}
				checkUnusable(t, func() { obj.Get(t.Context(), "stable") })
			})
		})
	}
}

func TestThrowingCallJobInterruption(t *testing.T) {
	var vm ekuma.VM
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := vm.Global().Set(t.Context(), "cancel", vm.FuncOf("cancel", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		cancel()
		return nil, nil
	})); err != nil {
		t.Fatal(err)
	}
	v, err := runScript(t.Context(), &vm, "setup", `
		var ran = false;
		(function() {
			Promise.resolve().then(() => { cancel(); for (;;) {} });
			Promise.resolve().then(() => ran = true);
			throw {};
		});
	`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Invoke(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Invoke: got %v, want context.Canceled", err)
	}
	checkUnusable(t, func() { v.Invoke(t.Context()) })
}

// TestJobOrder checks when the jobs run relative to the script and to calls from Go.
func TestJobOrder(t *testing.T) {
	var vm ekuma.VM
	call := vm.FuncOf("call", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		// The jobs do not run while the script that called this is still running.
		return args[0].Invoke(context.Background())
	})
	if err := vm.Global().Set(t.Context(), "call", call); err != nil {
		t.Fatalf("Set: %v", err)
	}
	_, err := runScript(t.Context(), &vm, "order", `
		var log = [];
		Promise.resolve().then(() => log.push("job"));
		call(() => log.push("call"));
		log.push("script");
		throw new Error("thrown");
	`)
	if err == nil {
		t.Errorf("got no error, want the thrown one")
	}
	// The jobs run after a script that throws.
	v, err := runScript(t.Context(), &vm, "log", `log.join()`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got, want := v.String(), "call,script,job"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCanceledValuePrecedence(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var vm, other ekuma.VM
	obj := vm.Global()
	var unsupported *ekuma.ValueError
	if _, err := ekuma.Undefined().Get(ctx, "x"); !errors.As(err, &unsupported) {
		t.Errorf("Undefined.Get: got %v, want ValueError", err)
	}
	if _, err := obj.Invoke(ctx); !errors.As(err, &unsupported) {
		t.Errorf("Invoke: got %v, want ValueError", err)
	}
	key := other.ValueOf("key")
	if got := recoverHostPanic(func() { obj.GetWithValueKey(ctx, key) }); got == nil {
		t.Error("foreign key did not panic")
	}
	vm.Global()
}

func TestDirectValueOperandPrecedence(t *testing.T) {
	var vm, other ekuma.VM
	obj, foreign := vm.Global(), other.Global()
	_, resolver := vm.NewPromise()
	sym, err := runScript(t.Context(), &vm, "symbol", "Symbol()")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for name, call := range map[string]func(){
		"SymbolKey":      func() { sym.GetWithValueKey(ctx, foreign) },
		"InstanceOf":     func() { foreign.InstanceOf(ctx, sym) },
		"InvokeWithThis": func() { obj.InvokeWithThis(ctx, foreign) },
		"Set":            func() { obj.Set(ctx, "x", foreign) },
		"Call":           func() { obj.Call(ctx, "f", foreign) },
		"Invoke":         func() { obj.Invoke(ctx, foreign) },
		"Resolve":        func() { resolver.Resolve(ctx, foreign) },
		"Reject":         func() { resolver.Reject(ctx, foreign) },
	} {
		t.Run(name, func(t *testing.T) {
			got, _ := recoverHostPanic(call).(string)
			if !strings.HasPrefix(got, "ekuma: value belongs to another VM") {
				t.Errorf("panic = %q, want a foreign value panic", got)
			}
		})
	}
	vm.Global()
	if _, err := foreign.Get(ctx, "x"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	checkUnusable(t, func() { ekuma.Undefined().GetWithValueKey(ctx, foreign) })
	checkUnusable(t, func() { ekuma.Undefined().SetWithValueKey(ctx, foreign, nil) })
	checkUnusable(t, func() { ekuma.Undefined().DeleteWithValueKey(ctx, foreign) })
	checkUnusable(t, func() { ekuma.Undefined().CallWithValueKey(ctx, foreign) })
	checkUnusable(t, func() { obj.InvokeWithThis(ctx, foreign) })
	checkUnusable(t, func() { resolver.Resolve(ctx, foreign) })
	checkUnusable(t, func() { resolver.Reject(ctx, foreign) })
	vm.Global()
}

func TestCanceledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, name := range []string{"Evaluate", "Get", "Invoke", "Module.Evaluate"} {
		t.Run(name, func(t *testing.T) {
			var vm ekuma.VM
			var err error
			switch name {
			case "Evaluate":
				var s *ekuma.Script
				s, err = vm.ParseScript(t.Context(), "test", "1")
				if err != nil {
					t.Fatal(err)
				}
				_, err = s.Evaluate(ctx)
			case "Get":
				_, err = vm.Global().Get(ctx, "x")
			case "Invoke":
				f := vm.FuncOf("f", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					t.Error("canceled call ran")
					return nil, nil
				})
				_, err = f.Invoke(ctx)
			case "Module.Evaluate":
				m := vm.NewSyntheticModule("test", nil)
				_, err = m.Evaluate(ctx)
			}
			if !errors.Is(err, context.Canceled) {
				t.Errorf("got %v, want context.Canceled", err)
			}
			checkUnusable(t, func() { vm.Global() })
		})
	}
}

func TestCancel(t *testing.T) {
	var vm ekuma.VM
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := runScript(ctx, &vm, "loop", `for (;;) {}`); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v, want context.DeadlineExceeded", err)
	}
	checkUnusable(t, func() { vm.Global() })
}

// TestCancelBeforeCalls checks that no call starts after a host callback cancels the evaluation,
// whichever way the call is made.
func TestCancelBeforeCalls(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "host function",
			src:  `step(); step();`,
		},
		{
			name: "function",
			src:  `step(); f();`,
		},
		{
			name: "apply of the arguments",
			src:  `function g() { step(); return f.apply(this, arguments); } g();`,
		},
		{
			// Compiling the code would throw a SyntaxError.
			name: "direct eval",
			src:  `step(); eval("(");`,
		},
		{
			name: "tail call",
			src:  `function g() { "use strict"; step(); return f(); } g();`,
		},
		{
			name: "callback of a built-in",
			src:  `[1, 2].forEach(function (x) { if (x === 1) step(); else ran[0] = 1; });`,
		},
		{
			name: "host function called back by a built-in",
			src:  `[1, 2].forEach(step);`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var steps int
				step := vm.FuncOf("step", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					steps++
					cancel()
					// Wait until the VM has received the cancellation.
					synctest.Wait()
					return nil, nil
				})
				if err := vm.Global().Set(t.Context(), "step", step); err != nil {
					t.Fatal(err)
				}
				// The fast paths take calls of functions that have run, when the VM has room for
				// more frames.
				var ran [1]byte
				if err := vm.Global().Set(t.Context(), "result", vm.NewArrayBuffer(ran[:])); err != nil {
					t.Fatal(err)
				}
				src := `const ran = new Uint8Array(result); function f() { ran[0] = 1; }
					(function nest(n) { if (n > 0) nest(n - 1); else f(); })(8);
					ran[0] = 0;` + tc.src
				if _, err := runScript(ctx, &vm, "cancel", src); !errors.Is(err, context.Canceled) {
					t.Errorf("got %v, want context.Canceled", err)
				}
				if ran[0] != 0 {
					t.Error("a function ran after cancellation")
				}
				if steps != 1 {
					t.Errorf("got %d calls of step, want 1", steps)
				}
			})
		})
	}
}

// TestCancelLoopConditions tests that a context stops the loops whose conditions jump back.
func TestCancelLoopConditions(t *testing.T) {
	for _, src := range []string{
		`var i = 0, n = 1; while (i < n) {}`,
		`var i = 0, n = 1; while (i <= n) {}`,
		`var i = 1, z = 0; while (i > z) {}`,
		`var i = 1, z = 0; while (i >= z) {}`,
		`var i = 0; while (i < 1) {}`,
		`var i = 0; while (i <= 1) {}`,
		`var i = 1; while (i > 0) {}`,
		`var i = 1; while (i >= 0) {}`,
		`var o = {}; while (o) {}`,
		`var o = {}; while (o !== null) {}`,
		`var u; while (u === undefined) {}`,
		`var u; while (u == null) {}`,
		`var o = {}; while (o != null) {}`,
		// Conditions that take the full comparison or ToBoolean.
		`var s = "a"; while (s < "b") {}`,
		`var x = 0n; while (x < 1) {}`,
		`var s = "s"; do {} while (s);`,
	} {
		var vm ekuma.VM
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		_, err := runScript(ctx, &vm, "loop", src)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: got %v, want context.DeadlineExceeded", src, err)
		}
	}
}

// TestCancelNested checks that a context stops what a Func does on behalf of the script.
func TestCancelNested(t *testing.T) {
	var vm ekuma.VM
	global := vm.Global()
	returned := false
	read := vm.FuncOf("read", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		// The getter inherits the deadline of the outer call.
		v, err := args[0].Get(context.Background(), "forever")
		returned = true
		return v, err
	})
	if err := global.Set(t.Context(), "read", read); err != nil {
		t.Fatalf("Set: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err := runScript(ctx, &vm, "nested", `
		var caught = false;
		try { read({ get forever() { for (;;) {} } }); } catch (e) { caught = true; }`)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v, want context.DeadlineExceeded", err)
	}
	if !returned {
		t.Error("nested call did not return")
	}
	checkUnusable(t, func() { global.Get(t.Context(), "caught") })
}

func checkArgumentStorage(t *testing.T, vm *ekuma.VM, wantArgs, wantCallArgs int) {
	t.Helper()
	args, callArgs, cleared := ekuma.ArgumentStorage(vm)
	if args != wantArgs || callArgs != wantCallArgs || !cleared {
		t.Errorf("argument storage = (%d, %d, cleared=%v), want (%d, %d, cleared=true)", args, callArgs, cleared, wantArgs, wantCallArgs)
	}
}

func TestArgumentStorageInterrupted(t *testing.T) {
	var vm ekuma.VM
	loop, err := runScript(t.Context(), &vm, "loop", `(object, cancel) => { cancel(); for (;;) {} }`)
	if err != nil {
		t.Fatal(err)
	}
	returned := false
	outer := vm.FuncOf("outer", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		v, err := loop.Invoke(ctx, args[0], ekuma.Func(func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			cancel()
			return nil, nil
		}))
		returned = true
		return v, err
	})
	if err := vm.Global().Set(t.Context(), "outer", outer); err != nil {
		t.Fatal(err)
	}
	_, _ = runScript(t.Context(), &vm, "outer", `outer({})`)
	if !returned {
		t.Error("host callback did not return after interruption")
	}
	checkArgumentStorage(t, &vm, 0, 0)
}

func TestArgumentStorageConversionPanicReentrant(t *testing.T) {
	var vm ekuma.VM
	inner := vm.FuncOf("inner", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		return args[0], nil
	})
	outer := vm.FuncOf("outer", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("invalid argument conversion did not panic")
				}
			}()
			_, _ = inner.Invoke(t.Context(), args[0], struct{}{})
		}()
		checkArgumentStorage(t, &vm, 1, 1)
		v, err := inner.Invoke(t.Context(), args[0])
		if err != nil {
			t.Fatal(err)
		}
		checkArgumentStorage(t, &vm, 1, 1)
		if !v.Equal(args[0]) {
			t.Error("nested call changed the outer argument")
		}
		return args[0], nil
	})
	object := vm.ValueOf(map[string]any{})
	v, err := outer.Invoke(t.Context(), object)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Equal(object) {
		t.Error("outer call did not preserve its argument")
	}
	checkArgumentStorage(t, &vm, 0, 0)
}

func TestCanceledGeneratorRequests(t *testing.T) {
	for _, name := range []string{"sync", "async"} {
		var vm ekuma.VM
		ctx, cancel := context.WithCancelCause(t.Context())
		cause := errors.New("stop generator")
		cancel(cause)
		if err := vm.Global().Set(t.Context(), "stop", vm.FuncOf("stop", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			return args[0].Invoke(ctx)
		})); err != nil {
			t.Fatal(err)
		}
		obj, err := runScript(t.Context(), &vm, "setup", `
		var g = (function* () { stop(() => {}); })();
		var ag = (async function* () {})();
		({
			get sync() { return g.next(); },
			get async() { return ag.return({ get then() { stop(() => {}); } }); }
		})`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := obj.Get(t.Context(), name); err != cause {
			t.Errorf("Get(%q) returned %T %v, want the cancellation cause", name, err, err)
		}
	}
}

func TestCancelNestedContext(t *testing.T) {
	for _, cause := range []error{context.DeadlineExceeded, errors.New("nested cancellation")} {
		t.Run(cause.Error(), func(t *testing.T) {
			var vm ekuma.VM
			var returned bool
			invoke := vm.FuncOf("invoke", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
				ctx, cancel := context.WithTimeoutCause(t.Context(), 20*time.Millisecond, cause)
				defer cancel()
				v, err := args[0].Invoke(ctx)
				returned = true
				return v, err
			})
			if err := vm.Global().Set(t.Context(), "invoke", invoke); err != nil {
				t.Fatalf("Set: %v", err)
			}
			_, err := runScript(context.Background(), &vm, "nested", `
				var caught = false;
				try { invoke(() => { while (true) {} }); } catch (e) { caught = true; }`)
			if !errors.Is(err, cause) {
				t.Errorf("got %v, want %v", err, cause)
			}
			if !returned {
				t.Error("nested call did not return")
			}
			checkUnusable(t, func() { vm.Global() })
		})
	}
}

// TestCancelNestedDoneContext checks that a nested call with a context that is already done
// stops everything, as a context that becomes done during the call does.
func TestCancelNestedDoneContext(t *testing.T) {
	cause := errors.New("done before the call")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)
	for _, call := range []func(ekuma.Value) error{
		func(f ekuma.Value) error {
			_, err := f.Invoke(ctx)
			return err
		},
		func(f ekuma.Value) error {
			_, err := f.Call(ctx, "toString")
			return err
		},
	} {
		var vm ekuma.VM
		var returned bool
		if err := vm.Global().Set(t.Context(), "h", vm.FuncOf("h", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			err := call(args[0])
			returned = true
			return nil, err
		})); err != nil {
			t.Fatalf("Set: %v", err)
		}
		v, err := runScript(t.Context(), &vm, "nested", `var caught = false; try { h(() => {}); } catch (e) { caught = true; } 1`)
		if !errors.Is(err, cause) {
			t.Errorf("got %v, %v, want %v", v, err, cause)
		}
		if !returned {
			t.Error("nested call did not return")
		}
		checkUnusable(t, func() { vm.Global() })
	}
}

// TestCancelNestedUnobserved checks that a nested call that returns without observing the
// cancellation of its context leaves the cancellation to the calls around it.
func TestCancelNestedUnobserved(t *testing.T) {
	var vm ekuma.VM
	global := vm.Global()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	slow := vm.FuncOf("slow", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		cancel()
		// The cancellation is requested on another goroutine.
		time.Sleep(50 * time.Millisecond)
		return nil, nil
	})
	if err := global.Set(t.Context(), "h", vm.FuncOf("h", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		return slow.Invoke(ctx)
	})); err != nil {
		t.Fatalf("Set: %v", err)
	}
	errTooLong := errors.New("the script was not stopped")
	var ticks int
	if err := global.Set(t.Context(), "tick", vm.FuncOf("tick", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		ticks++
		if ticks > 1_000_000 {
			return nil, errTooLong
		}
		return nil, nil
	})); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, err := runScript(ctx, &vm, "nested", `h(); for (;;) { tick(); }`); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
	checkUnusable(t, func() { vm.Global() })
}

// TestCancelNestedContextUnobserved checks that the context of a nested call that returned
// without observing that it was done does not stop the calls around it.
func TestCancelNestedContextUnobserved(t *testing.T) {
	var vm ekuma.VM
	// An engine-level clock without a context-cancellation check lets the nested call return
	// without observing its cancelled context.
	var cancelNested context.CancelFunc
	ekuma.SetUnobservedClock(&vm, func() time.Time {
		if cancelNested != nil {
			cancelNested()
			// The cancellation is requested on another goroutine.
			time.Sleep(50 * time.Millisecond)
		}
		return time.Now()
	})
	global := vm.Global()
	date, err := global.Get(t.Context(), "Date")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	now, err := date.Get(t.Context(), "now")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if err := global.Set(t.Context(), "h", vm.FuncOf("h", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cancelNested = cancel
		defer func() { cancelNested = nil }()
		return now.Invoke(ctx)
	})); err != nil {
		t.Fatalf("Set: %v", err)
	}
	v, err := runScript(t.Context(), &vm, "nested", `h(); var n = 0; for (var i = 0; i < 1000; i++) n += i; n`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got, want := v.Int(), 499500; got != want {
		t.Errorf("got %d, want %d", got, want)
	}
}

func TestCancelNestedIgnored(t *testing.T) {
	cause := errors.New("inner cancellation")
	for _, tc := range []struct {
		name     string
		outerCtx func(t *testing.T) context.Context
		innerCtx func(t *testing.T) context.Context
		want     error
	}{
		{
			name: "outer",
			outerCtx: func(t *testing.T) context.Context {
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
				t.Cleanup(cancel)
				return ctx
			},
			innerCtx: func(t *testing.T) context.Context { return t.Context() },
			want:     context.DeadlineExceeded,
		},
		{
			name:     "inner",
			outerCtx: func(t *testing.T) context.Context { return t.Context() },
			innerCtx: func(t *testing.T) context.Context {
				ctx, cancel := context.WithTimeoutCause(t.Context(), 20*time.Millisecond, cause)
				t.Cleanup(cancel)
				return ctx
			},
			want: cause,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			var ranAgain bool
			loop, err := runScript(t.Context(), &vm, "loop", `() => { for (;;) {} }`)
			if err != nil {
				t.Fatal(err)
			}
			again := vm.FuncOf("again", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				ranAgain = true
				return nil, nil
			})
			var other ekuma.VM
			invoke := vm.FuncOf("invoke", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				if v, err := loop.Invoke(tc.innerCtx(t)); !v.IsUndefined() || !errors.Is(err, tc.want) {
					t.Errorf("loop = %v, %v, want undefined, %v", v, err, tc.want)
				}
				if _, err := again.Invoke(t.Context()); !errors.Is(err, tc.want) {
					t.Errorf("again = %v, want %v", err, tc.want)
				}
				return other.Global(), nil
			})
			if err := vm.Global().Set(t.Context(), "invoke", invoke); err != nil {
				t.Fatal(err)
			}
			_, err = runScript(tc.outerCtx(t), &vm, "nested", `
				var caught = false, after = false;
				try { invoke(); } catch (e) { caught = true; }
				after = true;`)
			if !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
			if ranAgain {
				t.Error("a call after the interruption ran")
			}
			checkUnusable(t, func() { vm.Global() })
		})
	}
}

// TestCancelFillGeneric checks that Array.prototype.fill on an object that is not an array stops
// when its context is done.
func TestCancelFillGeneric(t *testing.T) {
	var vm ekuma.VM
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := vm.Global().Set(t.Context(), "cancel", vm.FuncOf("cancel", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		cancel()
		// The cancellation is requested on another goroutine.
		time.Sleep(50 * time.Millisecond)
		return nil, nil
	})); err != nil {
		t.Fatal(err)
	}
	// Writes through the typed array prototype store nothing, and the length is small enough
	// for the loop to end quickly when it does not stop.
	_, err := runScript(ctx, &vm, "fill", `
		var o = Object.create(new Uint8Array(0));
		Object.defineProperty(o, "length", { value: 4 * 65536 });
		var after = false;
		Array.prototype.fill.call(o, 0, { valueOf() { cancel(); return 0; } });
		after = true;`)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
}

// TestCancelSetMethod checks that a Set method that looks the elements up in the table of its Set
// argument, without calls, stops when its context is done.
func TestCancelSetMethod(t *testing.T) {
	var vm ekuma.VM
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := vm.Global().Set(t.Context(), "cancel", vm.FuncOf("cancel", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		cancel()
		// The cancellation is requested on another goroutine.
		time.Sleep(50 * time.Millisecond)
		return nil, nil
	})); err != nil {
		t.Fatal(err)
	}
	// The set is small enough for the method to end quickly when it does not stop.
	_, err := runScript(ctx, &vm, "set", `
		var s = new Set();
		for (let i = 0; i < 2 * 65536; i++) s.add(i);
		Object.defineProperty(s, "size", { get() { cancel(); return 2 * 65536; } });
		var after = false;
		s.isSubsetOf(s);
		after = true;`)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
}

// TestCancelSearches checks that a search or a sort stops when its context is done, also when it
// looks at few elements or finds few matches but reads many bytes.
func TestCancelSearches(t *testing.T) {
	// The inputs are small enough for the searches to end quickly when they do not stop.
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "long strings",
			src: `
				var x = "x".repeat(1 << 12), a = new Array(1 << 12).fill(x + "a");
				a.indexOf(x + "b", { valueOf() { cancel(); return 0; } });`,
		},
		{
			name: "long strings backward",
			src: `
				var x = "x".repeat(1 << 12), a = new Array(1 << 12).fill(x + "a");
				a.lastIndexOf(x + "b", { valueOf() { cancel(); return a.length - 1; } });`,
		},
		{
			name: "long strings between holes",
			src: `
				var x = "x".repeat(1 << 12), s = x + "a", a = [];
				for (let i = 0; i < 1 << 13; i += 2) a[i] = s;
				a.indexOf(x + "b", { valueOf() { cancel(); return 0; } });`,
		},
		{
			name: "long strings between holes backward",
			src: `
				var x = "x".repeat(1 << 12), s = x + "a", a = [];
				for (let i = 0; i < 1 << 13; i += 2) a[i] = s;
				a.lastIndexOf(x + "b", { valueOf() { cancel(); return a.length - 1; } });`,
		},
		{
			name: "large BigInts",
			src: `
				var x = 1n << 32768n, a = new Array(1 << 12).fill(x + 1n);
				a.indexOf(x + 2n, { valueOf() { cancel(); return 0; } });`,
		},
		{
			name: "split",
			src: `
				var s = ("x".repeat(1 << 12) + ",").repeat(64);
				s.split(",", { valueOf() { cancel(); return 100; } });`,
		},
		{
			name: "replaceAll",
			src: `
				var s = ("x".repeat(1 << 12) + ",").repeat(64);
				s.replaceAll(",", { toString() { cancel(); return ";"; } });`,
		},
		{
			name: "sort of long strings",
			src: `
				var x = "x".repeat(1 << 12), a = [x + "b", x + "a"];
				var o = { length: 1 << 10 };
				for (let i = 0; i < o.length; i++) o[i] = a[i % 2];
				// The last element is read right before the sort.
				Object.defineProperty(o, o.length - 1, { get() { cancel(); return x; } });
				Array.prototype.toSorted.call(o);`,
		},
		{
			name: "sort of long strings and numbers",
			src: `
				var x = "x".repeat(1 << 12), a = [x + "b", x + "a"];
				var o = { length: 1 << 10 };
				for (let i = 0; i < o.length; i++) o[i] = a[i % 2];
				// The last element is read right before the sort.
				Object.defineProperty(o, o.length - 1, { get() { cancel(); return 1; } });
				Array.prototype.toSorted.call(o);`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var canceled bool
			if err := vm.Global().Set(t.Context(), "cancel", vm.FuncOf("cancel", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				canceled = true
				cancel()
				// The cancellation is requested on another goroutine.
				time.Sleep(50 * time.Millisecond)
				return nil, nil
			})); err != nil {
				t.Fatal(err)
			}
			_, err := runScript(ctx, &vm, "search", tc.src+"\nvar after = true;")
			if !canceled {
				t.Fatal("the script did not cancel the context")
			}
			if !errors.Is(err, context.Canceled) {
				t.Errorf("got %v, want context.Canceled", err)
			}
		})
	}
}

// TestCancelScans checks that a loop of a built-in or of a for-in statement that looks for elements or
// properties stops at its next step when its context is done, however few steps it takes.
func TestCancelScans(t *testing.T) {
	// No step after the cancellation calls a function, which would stop the script.
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "for-in",
			src: `
				var o = Object.create({ a: 1 });
				for (var k in (cancel(), o)) var after = true;`,
		},
		{
			name: "holes",
			src:  `[1, , 2].indexOf(3, { valueOf() { cancel(); return 0; } });`,
		},
		{
			name: "holes backward",
			src:  `[1, , 2].lastIndexOf(3, { valueOf() { cancel(); return 2; } });`,
		},
		{
			name: "elements of nested arrays",
			src:  `[[1, 2], [3, 4]].flat({ valueOf() { cancel(); return 1; } });`,
		},
		{
			name: "push",
			src:  `Array.prototype.push.call({ get length() { cancel(); return 0; } }, 1, 2);`,
		},
		{
			name: "concat",
			src:  `[].concat({ get [Symbol.isConcatSpreadable]() { cancel(); } }, {});`,
		},
		{
			name: "Object.assign",
			src:  `Object.assign({}, { get a() { cancel(); }, b: 1 });`,
		},
		{
			name: "Object.assign of data properties",
			src: `
				var empty = new Proxy({}, { ownKeys() { cancel(); return []; } });
				Object.assign({}, empty, { a: 1 });`,
		},
		{
			name: "Object.defineProperties",
			src:  `Object.defineProperties({}, { get a() { cancel(); return {}; }, b: {} });`,
		},
		{
			name: "ownKeys trap",
			src: `
				var keys = { get 0() { cancel(); return "a"; }, 1: "b", length: 2 };
				Reflect.ownKeys(new Proxy({}, { ownKeys() { return keys; } }));`,
		},
		{
			name: "Iterator.concat",
			src:  `Iterator.concat({ get [Symbol.iterator]() { cancel(); return () => {}; } }, []);`,
		},
		{
			name: "Iterator.zipKeyed",
			src:  `Iterator.zipKeyed({ get a() { cancel(); }, b: undefined });`,
		},
		{
			name: "padding of Iterator.zipKeyed",
			src: `
				var it = { next() {} };
				Iterator.zipKeyed({ a: it, b: it }, { mode: "longest", padding: { get a() { cancel(); } } });`,
		},
		{
			name: "replacer array",
			src: `
				var keys = [, , ,];
				Object.defineProperty(keys, 0, { get() { cancel(); } });
				JSON.stringify(1, keys);`,
		},
		{
			name: "objects to serialize",
			src:  `JSON.stringify([{ toJSON() { cancel(); } }, []]);`,
		},
		{
			name: "properties to serialize",
			src:  `JSON.stringify({ get a() { cancel(); }, b: 1 });`,
		},
		{
			name: "holes to serialize",
			src: `
				var a = [, , ,];
				Object.defineProperty(a, 0, { get() { cancel(); } });
				JSON.stringify(a);`,
		},
		{
			name: "replace",
			src: `
				// The matcher checks for an interruption when it first runs.
				/x/.test("x");
				var re = /x/g, exec = re.exec;
				Object.defineProperty(re, "exec", {
					get() { Object.defineProperty(re, "exec", { value: exec }); cancel(); return exec; },
					configurable: true,
				});
				re[Symbol.replace]("xx", "y");`,
		},
		{
			name: "split",
			src: `
				/x/.test("x");
				class R extends RegExp {
					get exec() { Object.defineProperty(this, "exec", { value: undefined }); cancel(); }
				}
				new R("x")[Symbol.split]("yy");`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if err := vm.Global().Set(t.Context(), "cancel", vm.FuncOf("cancel", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					if ctx.Err() != nil {
						t.Errorf("the scan continued after the cancellation")
					}
					cancel()
					// Wait until the VM has received the cancellation.
					synctest.Wait()
					return nil, nil
				})); err != nil {
					t.Fatal(err)
				}
				_, err := runScript(ctx, &vm, "scan", tc.src+"\nvar after = true;")
				if !errors.Is(err, context.Canceled) {
					t.Errorf("got %v, want context.Canceled", err)
				}
			})
		})
	}
}

func TestInternalError(t *testing.T) {
	var vm ekuma.VM
	cause := errors.New("broken data")
	if err := vm.Global().Set(t.Context(), "fail", ekuma.InternalFailureFunc(&vm, cause)); err != nil {
		t.Fatal(err)
	}
	var ran [1]byte
	if err := vm.Global().Set(t.Context(), "result", vm.NewArrayBuffer(ran[:])); err != nil {
		t.Fatal(err)
	}
	_, err := runScript(t.Context(), &vm, "failure", `
		const ran = new Uint8Array(result);
		function* work() {
			try { fail(); } catch (e) { ran[0] = 1; } finally { ran[0] = 2; }
		}
		Promise.resolve().then(() => { ran[0] = 3; });
		work().next();
	`)
	if ran[0] != 0 {
		t.Errorf("JavaScript ran after internal failure, marker = %d", ran[0])
	}
	var internal *ekuma.InternalError
	if !errors.As(err, &internal) || !errors.Is(err, cause) {
		t.Errorf("Evaluate: %T %v, want InternalError wrapping cause", err, err)
	}
	if _, ok := errors.AsType[*ekuma.ScriptError](err); ok {
		t.Errorf("internal failure became a ScriptError: %v", err)
	}
	checkUnusable(t, func() { vm.Global() })
}

func TestInternalErrorReleasesVM(t *testing.T) {
	var internal *ekuma.InternalError
	wp := func() weak.Pointer[ekuma.VM] {
		vm := new(ekuma.VM)
		fail := ekuma.InternalFailureFunc(vm, errors.New("broken data"))
		_, err := fail.Invoke(t.Context())
		if !errors.As(err, &internal) {
			t.Fatalf("Invoke returned %v, want *ekuma.InternalError", err)
		}
		return weak.Make(vm)
	}()
	waitWeakCollected(t, wp, "VM retained by InternalError")
	runtime.KeepAlive(internal)
}

func TestInternalErrorReentrant(t *testing.T) {
	var vm, other ekuma.VM
	cause := errors.New("broken data")
	fail := ekuma.InternalFailureFunc(&vm, cause)
	check := func(v ekuma.Value, err error) {
		t.Helper()
		if _, ok := errors.AsType[*ekuma.InternalError](err); !ok || !errors.Is(err, cause) || !v.IsUndefined() {
			t.Errorf("got %v, %v, want undefined and InternalError wrapping cause", v, err)
		}
	}
	host := vm.FuncOf("host", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		check(fail.Invoke(ctx))
		check(vm.Global().Get(ctx, "Object"))
		return other.Global(), nil
	})
	check(host.Invoke(t.Context()))
	checkUnusable(t, func() { vm.Global() })
}

func TestInternalErrorJob(t *testing.T) {
	var vm ekuma.VM
	cause := errors.New("broken data")
	if err := vm.Global().Set(t.Context(), "fail", ekuma.InternalFailureFunc(&vm, cause)); err != nil {
		t.Fatal(err)
	}
	_, err := runScript(t.Context(), &vm, "job", `Promise.resolve().then(fail);`)
	if !errors.Is(err, cause) {
		t.Errorf("job failure: %v, want cause", err)
	}
}

func checkUnusable(t *testing.T, f func()) {
	t.Helper()
	if got := recoverHostPanic(f); got != "ekuma: VM is unusable" {
		t.Errorf("panic = %v, want ekuma: VM is unusable", got)
	}
}

func recoverHostPanic(f func()) (value any) {
	defer func() { value = recover() }()
	f()
	return nil
}

func TestHostPanicReentrantRecovery(t *testing.T) {
	var vm ekuma.VM
	marker := new(int)
	inner := vm.FuncOf("inner", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		panic(marker)
	})
	outer := vm.FuncOf("outer", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		if got := recoverHostPanic(func() { inner.Invoke(ctx) }); got != marker {
			t.Errorf("panic = %v, want original marker", got)
		}
		checkUnusable(t, func() { vm.ValueOf(1) })
		return nil, nil
	})
	checkUnusable(t, func() { outer.Invoke(t.Context()) })
}

func TestGoexitBeforeEntry(t *testing.T) {
	var vm ekuma.VM
	done := make(chan struct{})
	go func() {
		defer close(done)
		ekuma.RunBeforeEntry(t.Context(), &vm, runtime.Goexit)
		t.Error("run returned after Goexit")
	}()
	<-done
	checkUnusable(t, func() { vm.Global() })
}

func TestHostGoexit(t *testing.T) {
	var vm ekuma.VM
	f := vm.FuncOf("exit", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		runtime.Goexit()
		return nil, nil
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.Invoke(t.Context())
		t.Error("Invoke returned after Goexit")
	}()
	<-done
	checkUnusable(t, func() { vm.Global() })
}

func TestSubstitutionSuffix(t *testing.T) {
	var vm ekuma.VM
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	v, err := runScript(ctx, &vm, "suffix", `
		const match = "a".repeat(1 << 20);
		const suffixes = "$'".repeat(1 << 16);
		(match + "!").replace(match, suffixes).length;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.Int(), 1<<16+1; got != want {
		t.Errorf("length = %d, want %d", got, want)
	}
}

func TestCancelNamedSubstitution(t *testing.T) {
	var vm ekuma.VM
	// Each missing name costs less than a poll interval and produces no output.
	// The scans and lookups must accumulate across matches.
	f, err := runScript(t.Context(), &vm, "named", `
		const template = "$<" + "x".repeat(16384) + ">";
		const text = "a".repeat(256);
		() => /(?<group>a)/g[Symbol.replace](text, template);
	`)
	if err != nil {
		t.Fatal(err)
	}
	// Scanning alone accounts for 64 polls. Hashing the names doubles the work.
	ekuma.MeasureVMPoll(&vm, 96, func() {
		_, err = f.Invoke(t.Context())
	})
	if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
		t.Errorf("replace error = %v, want interruption", err)
	}
}

// TestCancelRegExp checks that a match that backtracks for too long can be stopped.
func TestCancelRegExp(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "backtrack",
			src:  `/^(a+)+$/.test("a".repeat(40) + "b")`,
		},
		{
			name: "global",
			src:  `"x".repeat(1 << 26).replace(/x/g, "y")`,
		},
		{
			name: "escape",
			src:  `RegExp.escape(",".repeat(1 << 26))`,
		},
		{
			name: "v-set-union",
			src:  `new RegExp("[" + "\\p{RGI_Emoji}".repeat(15000) + "]", "v")`,
		},
		{
			name: "v-set-sub",
			src:  `new RegExp("[\\p{RGI_Emoji}" + "--\\q{xy}".repeat(10000) + "]", "v")`,
		},
		{
			name: "subst-template",
			src:  `RegExp.prototype[Symbol.replace].call({ flags: "", exec: () => ({ 0: "a", index: 0, length: 1 }) }, "a", "$1".repeat(1 << 23))`,
		},
		{
			name: "named-subst",
			src:  `"a".repeat(32768).replace(/(?<group>a)/g, "$<" + "x".repeat(1 << 20) + ">")`,
		},
		{
			name: "quiet-subst",
			src:  `"a".repeat(16384).replace(/()a/g, "$1".repeat(8192))`,
		},
	} {
		var vm ekuma.VM
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		_, err := runScript(ctx, &vm, tc.name, tc.src)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: got %v, want context.DeadlineExceeded", tc.name, err)
		}
	}
	var vm ekuma.VM
	// Empty-match huge-min repeat and "$<" template without '>' must complete quickly.
	v, err := runScript(t.Context(), &vm, "fast-cases", `
		const r1 = /(?:){2147483647}/.exec("");
		const r2 = "a".replace(/a/, "$<".repeat(1 << 16));
		const r3 = new RegExp("(".repeat(300) + ".+" + ")".repeat(300)).exec("α" + "a".repeat(50000));
		[r1.length, r1[0], r2.length, r3[0].length, r3[300].length].join(",");
	`)
	if err != nil {
		t.Fatalf("fast-cases: %v", err)
	}
	if got, want := v.String(), "1,,131072,50001,50001"; got != want {
		t.Errorf("fast-cases: got %q, want %q", got, want)
	}
	v, err = runScript(t.Context(), &vm, "after", `"a1b22".replace(/\d+/g, function(m) { return "<" + m + ">"; })`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got, want := v.String(), "a<1>b<22>"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestCancelArrayIteration checks that iterating or filling a long array can be stopped.
func TestCancelArrayIteration(t *testing.T) {
	for _, src := range []string{
		`new Set(new Array(2 ** 32 - 1)).size`,
		`new Uint8Array(new Array(2 ** 32 - 1)).length`,
		// Keep the fill within the dense array limit on 32-bit platforms and Wasm.
		fmt.Sprintf(`new Array(%d).fill(0).length`, value.MaxValueSliceLen()),
	} {
		var vm ekuma.VM
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		_, err := runScript(ctx, &vm, "iterate", src)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: got %v, want context.DeadlineExceeded", src, err)
		}
	}
}

// TestCancelJSON checks that parsing a long text can be stopped.
func TestCancelJSON(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `var text = "[" + "[0],".repeat(5000000) + "0]";`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := runScript(ctx, &vm, "parse", `JSON.parse(text)`); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v, want context.DeadlineExceeded", err)
	}
	checkUnusable(t, func() { vm.Global() })
}

// TestCancelBuiltins checks that a long call of a built-in function that runs no script code
// stops soon after its context is done.
func TestCancelBuiltins(t *testing.T) {
	t.Run("bulk copy", testCancelBulkCopy)
	for _, tc := range []struct {
		name  string
		setup string
		src   string
	}{
		{
			name:  "sort",
			setup: `var a = []; for (let i = 0; i < 1 << 20; i++) a.push(Math.random());`,
			src:   `a.sort()`,
		},
		{
			name:  "sort in runs",
			setup: `var a = new Float64Array(1 << 23); for (let i = 0; i < a.length; i++) a[i] = Math.random();`,
			src:   `a.sort()`,
		},
		{
			name:  "string building",
			setup: `var s = "x".repeat(1 << 24);`,
			src:   `s.replaceAll("x", "yy")`,
		},
		{
			name:  "BigInt conversion",
			setup: `var s = "9".repeat(2e6);`,
			src:   `BigInt(s)`,
		},
		{
			// The marks have no boundary of a normalization form between them.
			name:  "normalization of a run of marks",
			setup: `var s = "a" + "\u0327\u0328\u0301".repeat(2 ** 22);`,
			src:   `s.normalize()`,
		},
		{
			name:  "property enumeration",
			setup: `var o = {}; for (let i = 0; i < 1 << 20; i++) o["k" + i] = i;`,
			src:   `Object.assign({}, o)`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			if _, err := runScript(t.Context(), &vm, "setup", tc.setup); err != nil {
				t.Fatalf("runScript: %v", err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer cancel()
			start := time.Now()
			_, err := runScript(ctx, &vm, "call", tc.src)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("got %v, want context.DeadlineExceeded", err)
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("the call stopped after %v", d)
			}
		})
	}
}

func testCancelBulkCopy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var vm ekuma.VM
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		getter := vm.FuncOf("spreadable", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			cancel()
			// Wait until the VM has received the cancellation.
			synctest.Wait()
			return true, nil
		})
		if err := vm.Global().Set(t.Context(), "spreadable", getter); err != nil {
			t.Fatal(err)
		}
		// The final operand's getter cancels after concat has copied the receiver.
		// The combined length crosses the bulk append's polling threshold.
		src := fmt.Sprintf(`
			var a = new Array(%d).fill(0), b = new Array(a.length + 1).fill(0);
			Object.defineProperty(b, Symbol.isConcatSpreadable, { get: spreadable });
			var result = a.concat(b);
		`, value.PollChunk/2)
		if _, err := runScript(ctx, &vm, "concat", src); !errors.Is(err, context.Canceled) {
			t.Errorf("got %v, want context.Canceled", err)
		}
	})
}

func TestCancelJobs(t *testing.T) {
	// The scripts cancel the context once their jobs are running.
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "then",
			src:  `var count = 0; function f() { if (++count === 10) cancel(); Promise.resolve().then(f); } f();`,
		},
		{
			name: "await",
			src:  `var count = 0; (async () => { for (;;) { if (++count === 10) cancel(); await null; } })();`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var vm ekuma.VM
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if err := vm.Global().Set(t.Context(), "cancel", vm.FuncOf("cancel", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				cancel()
				return nil, nil
			})); err != nil {
				t.Fatal(err)
			}
			if _, err := runScript(ctx, &vm, "endless", tt.src); !errors.Is(err, context.Canceled) {
				t.Errorf("got %v, want context.Canceled", err)
			}
			checkUnusable(t, func() { vm.Global() })
		})
	}
}

// TestProxyInterrupt checks that loops over the internal methods of proxies can be stopped.
func TestProxyInterrupt(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "a prototype chain that loops through a proxy without traps",
			src: `var t = {};
				var p = new Proxy(t, {});
				Object.setPrototypeOf(t, p);
				p instanceof Array`,
		},
		{
			name: "a trap that makes a proxy its own prototype",
			src: `var p = new Proxy({}, { getPrototypeOf() { return p; } });
				for (var k in p) {}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var vm ekuma.VM
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer cancel()
			if _, err := runScript(ctx, &vm, tt.name, tt.src); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("got %v, want context.DeadlineExceeded", err)
			}
		})
	}
}

// TestRepeatedCopyInterrupt checks that operations that read one object after another check for an
// interruption between the objects.
func TestRepeatedCopyInterrupt(t *testing.T) {
	// No source runs anything that checks for an interruption after the call of stop, not even at
	// its end.
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "Object.assign",
			src:  `Object.assign({}, { get a() { stop(); } }, { b: 1 })`,
		},
		{
			name: "concat",
			src:  `[].concat({ [Symbol.isConcatSpreadable]: true, get length() { stop(); return 0; } }, [,])`,
		},
		{
			name: "flat",
			src: `var holes = [0];
				while (holes.length < 70000) holes[Math.floor(holes.length * 1.4) + 1] = 0;
				for (var i in holes) delete holes[i];
				var nested = [0, holes];
				Object.defineProperty(nested, 0, { get() { stop(); } });
				nested.flat()`,
		},
		{
			name: "object spread",
			src:  `({ ...{ get a() { stop(); } }, ...{ b: 1 } })`,
		},
		{
			name: "object rest",
			src: `var source = { get a() { stop(); } };
				for (var i = 0; i < 300; i++) source["k" + i] = 0;
				var rest = new Function("source", "var { " + Array.from({ length: 300 }, (_, i) => "k" + i + ": v").join() + ", ...r } = source; done = true");
				rest(source)`,
		},
		{
			name: "JSON.stringify",
			src:  `JSON.stringify([{ get a() { stop(); } }, {}])`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var vm ekuma.VM
			cause := errors.New("interrupted")
			withdraw := func() {}
			if err := vm.Global().Set(t.Context(), "stop", vm.FuncOf("stop", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
				withdraw = ekuma.RequestInterrupt(vm.InitialRealm(), cause)
				return nil, nil
			})); err != nil {
				t.Fatal(err)
			}
			if _, err := runScript(t.Context(), &vm, tt.name, "var done = false; "+tt.src+"; done = true"); !errors.Is(err, cause) {
				t.Errorf("got %v, want %v", err, cause)
			}
			withdraw()
			checkUnusable(t, func() { vm.Global() })
		})
	}
}

func TestFillInterrupt(t *testing.T) {
	var vm ekuma.VM
	cause := errors.New("interrupted")
	withdraw := func() {}
	if err := vm.Global().Set(t.Context(), "stop", vm.FuncOf("stop", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		withdraw = ekuma.RequestInterrupt(vm.InitialRealm(), cause)
		return nil, nil
	})); err != nil {
		t.Fatal(err)
	}
	if _, err := runScript(t.Context(), &vm, "fill", `var a = new Array(200000).fill("x");
		a.fill(1, { valueOf() { stop(); return 0; } });`); !errors.Is(err, cause) {
		t.Errorf("got %v, want %v", err, cause)
	}
	withdraw()
	checkUnusable(t, func() { vm.Global() })
}

// TestBigIntInterrupt checks that a context stops long operations on huge BigInts promptly.
func TestBigIntInterrupt(t *testing.T) {
	if testing.Short() {
		t.Skip("huge BigInt arithmetic is slow in short mode")
	}
	// Each of these takes seconds in one step of math/big. On wasm, the steps between
	// polls take several times longer.
	limit := 500 * time.Millisecond
	if runtime.GOARCH == "wasm" {
		limit = 5 * time.Second
	}
	for _, src := range []string{
		`x * x`,
		`z / y`,
		`z % y`,
		`y ** 4n`,
		// The parser converts the decimal digits to binary.
		`eval("1" + "0".repeat(2 ** 23) + "n")`,
	} {
		var vm ekuma.VM
		// Powers of three have dense bits, which math/big takes long to multiply and divide.
		if _, err := runScript(t.Context(), &vm, "prefix", `var y = 3n ** 16000000n, x = y * y, z = (x << 25400000n) + y;`); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		start := time.Now()
		_, err := runScript(ctx, &vm, src, src)
		if elapsed := time.Since(start); elapsed > limit {
			t.Errorf("%s: stopped after %v", src, elapsed)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: got %v, want context.DeadlineExceeded", src, err)
		}
		cancel()
	}
}

func TestPromiseState(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		state  ekuma.PromiseState
		result string
	}{
		{
			name:   "pending",
			src:    `new Promise(() => {})`,
			state:  ekuma.PromisePending,
			result: "<undefined>",
		},
		{
			name:   "fulfilled",
			src:    `Promise.resolve("ok")`,
			state:  ekuma.PromiseFulfilled,
			result: "ok",
		},
		{
			name:   "rejected",
			src:    `Promise.reject("no")`,
			state:  ekuma.PromiseRejected,
			result: "no",
		},
		{
			name:   "subclass",
			src:    `class P extends Promise {}; P.resolve("sub")`,
			state:  ekuma.PromiseFulfilled,
			result: "sub",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var vm ekuma.VM
			p, err := runScript(t.Context(), &vm, tt.name, tt.src)
			if err != nil {
				t.Fatal(err)
			}
			if !p.IsPromise() {
				t.Fatalf("IsPromise is false")
			}
			state, result := p.PromiseState()
			if state != tt.state {
				t.Errorf("got state %v, want %v", state, tt.state)
			}
			if got := result.String(); got != tt.result {
				t.Errorf("got result %q, want %q", got, tt.result)
			}
		})
	}

	var vm ekuma.VM
	thenable, err := runScript(t.Context(), &vm, "thenable", `({ then(f) { f(1); } })`)
	if err != nil {
		t.Fatal(err)
	}
	if thenable.IsPromise() {
		t.Errorf("a thenable is a promise")
	}
	defer func() {
		if _, ok := recover().(*ekuma.ValueError); !ok {
			t.Errorf("PromiseState of a thenable did not panic with a *ValueError")
		}
	}()
	thenable.PromiseState()
}

func TestUnhandledRejection(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "reject",
			src:  `Promise.reject("a"); Promise.reject("b")`,
			want: []string{"a", "b"},
		},
		{
			name: "handled by a job",
			src:  `const p = Promise.reject("a"); Promise.resolve().then(() => p.catch(() => {}))`,
			want: nil,
		},
		{
			name: "state read",
			src:  `inspect(Promise.reject("a"))`,
			want: []string{"a"},
		},
		{
			name: "async function",
			src:  `(async () => { throw "a"; })()`,
			want: []string{"a"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var vm ekuma.VM
			var got []string
			vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
				got = append(got, reason.String())
			})
			inspect := vm.FuncOf("inspect", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
				args[0].PromiseState()
				return nil, nil
			})
			if err := vm.Global().Set(t.Context(), "inspect", inspect); err != nil {
				t.Fatal(err)
			}
			if _, err := runScript(t.Context(), &vm, tt.name, tt.src); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}

	// A report can run JavaScript that rejects another promise.
	var vm ekuma.VM
	var got []string
	vm.SetUnhandledRejection(func(_ context.Context, promise, reason ekuma.Value) {
		got = append(got, reason.String())
		if reason.String() == "a" {
			if _, err := runScript(t.Context(), &vm, "report", `Promise.resolve().then(() => { throw "b"; })`); err != nil {
				t.Error(err)
			}
		}
	})
	if _, err := runScript(t.Context(), &vm, "reentry", `Promise.reject("a")`); err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "b"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// isInstance reports whether v is an instance of the global constructor name.
func isInstance(t *testing.T, vm *ekuma.VM, v ekuma.Value, name string) bool {
	t.Helper()
	c, err := vm.Global().Get(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := v.InstanceOf(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestPrototypeCollected(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "make", `
		function make() {
			class C {}
			return new C();
		}
		var refs = [];
		for (let i = 0; i < 1000; i++) {
			refs.push(new WeakRef(Object.getPrototypeOf(make())));
		}
	`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "count", `refs.filter(r => r.deref() !== undefined).length`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	// The inline caches of make may keep the most recent prototypes alive.
	if got, max := v.Float(), 2.0; got > max {
		t.Errorf("got %v live prototypes, want at most %v", got, max)
	}
}

// TestTemporariesCollected checks that the objects of a call that returned to Go are not kept
// alive by the VM.
func TestTemporariesCollected(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "make", `
		function make() {
			return [new WeakRef({}), new WeakRef(this)];
		}
		var refs = make.call({});
	`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	runtime.GC()
	v, err := runScript(t.Context(), &vm, "deref", `refs.map(r => r.deref() === undefined).join()`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	// The first object was a register of make, and the second its this.
	if got, want := v.String(), "true,true"; got != want {
		t.Errorf("collected: got %s, want %s", got, want)
	}
}

// TestCancelTailCalls checks that a context stops endless tail recursion.
func TestCancelTailCalls(t *testing.T) {
	var vm ekuma.VM
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := runScript(ctx, &vm, "loop", `"use strict"; function f(n) { return g(n + 1); } function g(n) { return f(n); } f(0)`); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v, want context.DeadlineExceeded", err)
	}
}

// TestScriptRealm checks that a script evaluates in the realm that it was parsed in.
func TestScriptRealm(t *testing.T) {
	var vm ekuma.VM
	r := vm.NewRealm()
	other := r.Global()
	s, err := r.ParseScript(t.Context(), "other", `var inOther = 1; [globalThis, this, Object.getPrototypeOf([]) === Array.prototype]`)
	if err != nil {
		t.Fatalf("ParseScript: %v", err)
	}
	v, err := s.Evaluate(t.Context())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	for i, name := range []string{"globalThis", "this"} {
		got, err := v.Index(t.Context(), i)
		if err != nil {
			t.Fatalf("Index: %v", err)
		}
		if !got.Equal(other) {
			t.Errorf("%s is not the global object of the realm of the script", name)
		}
	}
	if got, err := v.Index(t.Context(), 2); err != nil || !got.Bool() {
		t.Errorf("an array literal does not get the Array.prototype of the realm of the script: %v, %v", got, err)
	}
	if got, err := other.Get(t.Context(), "inOther"); err != nil || got.Int() != 1 {
		t.Errorf("inOther in the realm of the script: got %v, %v, want 1", got, err)
	}
	if got, err := vm.Global().Get(t.Context(), "inOther"); err != nil || !got.IsUndefined() {
		t.Errorf("inOther in the realm of the VM: got %v, %v, want undefined", got, err)
	}
}

// TestRealmValues checks which realm the values that Go creates belong to.
func TestRealmValues(t *testing.T) {
	var vm ekuma.VM
	r := vm.NewRealm()
	g := vm.Global()
	if err := g.Set(t.Context(), "other", r.Global()); err != nil {
		t.Fatalf("Set: %v", err)
	}
	inner := r.FuncOf("inner", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		// The methods of the VM work in the initial realm even in a function of another realm.
		if err := g.Set(t.Context(), "fromVM", vm.ValueOf([]any{})); err != nil {
			return nil, err
		}
		if err := g.Set(t.Context(), "fromSet", []any{}); err != nil {
			return nil, err
		}
		return nil, errors.New("thrown")
	})
	values := map[string]ekuma.Value{
		"array":  r.ValueOf([]any{}),
		"object": r.ValueOf(map[string]any{}),
		"realmFn": r.ValueOf(ekuma.Func(func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			return []any{}, nil
		})),
		"inner": inner,
		"vmFn": vm.FuncOf("vmFn", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			return nil, nil
		}),
	}
	for name, v := range values {
		if err := g.Set(t.Context(), name, v); err != nil {
			t.Fatalf("Set: %v", err)
		}
	}
	v, err := runScript(t.Context(), &vm, "check", `
		let error;
		try { inner(); } catch (e) { error = e; }
		[
			other.Array !== Array,
			Object.getPrototypeOf(array) === other.Array.prototype,
			Object.getPrototypeOf(object) === other.Object.prototype,
			Object.getPrototypeOf(realmFn) === other.Function.prototype,
			Object.getPrototypeOf(realmFn()) === other.Array.prototype,
			Object.getPrototypeOf(inner) === other.Function.prototype,
			error instanceof other.Error,
			Object.getPrototypeOf(vmFn) === Function.prototype,
			Object.getPrototypeOf(fromVM) === Array.prototype,
			Object.getPrototypeOf(fromSet) === Array.prototype,
		].join()`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	if got, want := v.String(), "true,true,true,true,true,true,true,true,true,true"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestValueMethodsUseReceiverRealm(t *testing.T) {
	ctx := t.Context()

	assertProto := func(t *testing.T, vm *ekuma.VM, targetRealm *ekuma.Realm, v ekuma.Value, ctorName string) {
		t.Helper()
		ctor, err := targetRealm.Global().Get(ctx, ctorName)
		if err != nil {
			t.Fatalf("get %s: %v", ctorName, err)
		}
		ok, err := v.InstanceOf(ctx, ctor)
		if err != nil || !ok {
			t.Errorf("value instanceof target.%s = %v, %v, want true, nil", ctorName, ok, err)
		}
		otherRealm := vm.InitialRealm()
		if targetRealm == vm.InitialRealm() {
			return
		}
		initCtor, err := otherRealm.Global().Get(ctx, ctorName)
		if err != nil {
			t.Fatalf("get initial %s: %v", ctorName, err)
		}
		if initOK, err := v.InstanceOf(ctx, initCtor); err != nil || initOK {
			t.Errorf("value instanceof initial.%s = %v, %v, want false, nil", ctorName, initOK, err)
		}
	}

	t.Run("Set SetWithValueKey SetIndex", func(t *testing.T) {
		var vm ekuma.VM
		r := vm.NewRealm()

		sabVal, err := runScript(ctx, &vm, "sab.js", `new SharedArrayBuffer(4)`)
		if err != nil {
			t.Fatal(err)
		}
		sdb := sabVal.SharedDataBlock()
		longStr := strings.Repeat("x", 128)
		goErr := errors.New("boom")

		rObj := r.ValueOf(map[string]any{})
		setFunc := ekuma.Func(func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			if len(args) > 0 && args[0].Bool() {
				return nil, goErr
			}
			return []any{3}, nil
		})

		if err := rObj.Set(ctx, "arr", []any{1, 2}); err != nil {
			t.Fatalf("Set(arr): %v", err)
		}
		if err := rObj.Set(ctx, "obj", map[string]any{"k": 1}); err != nil {
			t.Fatalf("Set(obj): %v", err)
		}
		if err := rObj.Set(ctx, "fn", setFunc); err != nil {
			t.Fatalf("Set(fn): %v", err)
		}
		if err := rObj.Set(ctx, "sab", sdb); err != nil {
			t.Fatalf("Set(sab): %v", err)
		}
		if err := rObj.Set(ctx, "str", longStr); err != nil {
			t.Fatalf("Set(str): %v", err)
		}
		if err := rObj.SetWithValueKey(ctx, r.ValueOf("vkArr"), []any{4}); err != nil {
			t.Fatalf("SetWithValueKey: %v", err)
		}
		if err := rObj.SetIndex(ctx, 0, []any{5}); err != nil {
			t.Fatalf("SetIndex(0): %v", err)
		}
		largeIdx := -1
		if uint64(math.MaxInt) > 1<<32-2 {
			v := uint64(1) << 32
			largeIdx = int(v)
		}
		if err := rObj.SetIndex(ctx, largeIdx, map[string]any{"large": true}); err != nil {
			t.Fatalf("SetIndex(%d): %v", largeIdx, err)
		}

		for _, tc := range []struct {
			get  func() (ekuma.Value, error)
			ctor string
		}{
			{func() (ekuma.Value, error) { return rObj.Get(ctx, "arr") }, "Array"},
			{func() (ekuma.Value, error) { return rObj.Get(ctx, "obj") }, "Object"},
			{func() (ekuma.Value, error) { return rObj.Get(ctx, "fn") }, "Function"},
			{func() (ekuma.Value, error) { return rObj.Get(ctx, "sab") }, "SharedArrayBuffer"},
			{func() (ekuma.Value, error) { return rObj.Get(ctx, "vkArr") }, "Array"},
			{func() (ekuma.Value, error) { return rObj.Index(ctx, 0) }, "Array"},
			{func() (ekuma.Value, error) { return rObj.Index(ctx, largeIdx) }, "Object"},
		} {
			v, err := tc.get()
			if err != nil {
				t.Fatalf("get %s: %v", tc.ctor, err)
			}
			assertProto(t, &vm, r, v, tc.ctor)
		}

		gotStr, err := rObj.Get(ctx, "str")
		if err != nil {
			t.Fatalf("Get(str): %v", err)
		}
		if got := ekuma.ObjectCreationRealm(gotStr); got != r {
			t.Errorf("ObjectCreationRealm(str) = %v, want %v", got, r)
		}

		fnVal, err := rObj.Get(ctx, "fn")
		if err != nil {
			t.Fatal(err)
		}
		fnRes, err := fnVal.Invoke(ctx, false)
		if err != nil {
			t.Fatalf("fn(false): %v", err)
		}
		assertProto(t, &vm, r, fnRes, "Array")
		var se *ekuma.ScriptError
		if _, err := fnVal.Invoke(ctx, true); !errors.As(err, &se) {
			t.Fatalf("fn(true) = %v, want *ScriptError", err)
		}
		assertProto(t, &vm, r, se.Value, "Error")

		// Explicit Value retains its own realm when assigned to an object of r.
		if err := rObj.Set(ctx, "explicit", vm.ValueOf([]any{1})); err != nil {
			t.Fatalf("Set(explicit): %v", err)
		}
		explicit, err := rObj.Get(ctx, "explicit")
		if err != nil {
			t.Fatal(err)
		}
		assertProto(t, &vm, vm.InitialRealm(), explicit, "Array")
		rArrCtor, err := r.Global().Get(ctx, "Array")
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := explicit.InstanceOf(ctx, rArrCtor); err != nil || ok {
			t.Errorf("explicit instanceof r.Array = %v, %v, want false, nil", ok, err)
		}
	})

	t.Run("Call CallWithValueKey Invoke InvokeWithThis New InstanceOf", func(t *testing.T) {
		var vm ekuma.VM
		r := vm.NewRealm()

		s, err := r.ParseScript(ctx, "r.js", `
			globalThis.recv = {
				nonCallable: 42,
				check(arr, obj, fn) {
					return [
						Object.getPrototypeOf(arr) === Array.prototype,
						Object.getPrototypeOf(obj) === Object.prototype,
						Object.getPrototypeOf(fn) === Function.prototype,
					].join(",");
				},
			};
			globalThis.rFn = function(arr, obj, fn) {
				let errOK = false;
				try {
					fn(true);
				} catch (e) {
					errOK = e instanceof Error;
				}
				return [
					Object.getPrototypeOf(arr) === Array.prototype,
					Object.getPrototypeOf(obj) === Object.prototype,
					Object.getPrototypeOf(fn) === Function.prototype,
					errOK,
				].join(",");
			};
			globalThis.rArrow = () => {};
			globalThis.RCtor = function(arr, obj, fn) {
				this.ok = (
					Object.getPrototypeOf(arr) === Array.prototype &&
					Object.getPrototypeOf(obj) === Object.prototype &&
					Object.getPrototypeOf(fn) === Function.prototype
				);
			};
		`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Evaluate(ctx); err != nil {
			t.Fatal(err)
		}

		recv, err := r.Global().Get(ctx, "recv")
		if err != nil {
			t.Fatal(err)
		}
		rFn, err := r.Global().Get(ctx, "rFn")
		if err != nil {
			t.Fatal(err)
		}
		rArrow, err := r.Global().Get(ctx, "rArrow")
		if err != nil {
			t.Fatal(err)
		}
		rCtor, err := r.Global().Get(ctx, "RCtor")
		if err != nil {
			t.Fatal(err)
		}

		argFn := ekuma.Func(func(_ context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
			return nil, errors.New("arg err")
		})
		arrArg := []any{1}
		objArg := map[string]any{"a": 1}

		if got, err := recv.Call(ctx, "check", arrArg, objArg, argFn); err != nil || got.String() != "true,true,true" {
			t.Errorf("Call(check) = %v, %v, want true,true,true, nil", got, err)
		}
		if got, err := recv.CallWithValueKey(ctx, r.ValueOf("check"), arrArg, objArg, argFn); err != nil || got.String() != "true,true,true" {
			t.Errorf("CallWithValueKey(check) = %v, %v, want true,true,true, nil", got, err)
		}
		if got, err := rFn.Invoke(ctx, arrArg, objArg, argFn); err != nil || got.String() != "true,true,true,true" {
			t.Errorf("Invoke = %v, %v, want true,true,true,true, nil", got, err)
		}
		if got, err := rFn.InvokeWithThis(ctx, recv, arrArg, objArg, argFn); err != nil || got.String() != "true,true,true,true" {
			t.Errorf("InvokeWithThis = %v, %v, want true,true,true,true, nil", got, err)
		}
		inst, err := rCtor.New(ctx, arrArg, objArg, argFn)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if okVal, err := inst.Get(ctx, "ok"); err != nil || !okVal.Bool() {
			t.Errorf("inst.ok = %v, %v, want true, nil", okVal, err)
		}

		// Missing method, non-callable method, non-constructor New, and InstanceOf with non-callable
		// throw TypeError from r.
		for _, tc := range []struct {
			name string
			call func() error
		}{
			{"Call missing", func() error { _, err := recv.Call(ctx, "missing"); return err }},
			{"Call nonCallable", func() error { _, err := recv.Call(ctx, "nonCallable"); return err }},
			{"New non-constructor", func() error { _, err := rArrow.New(ctx); return err }},
			{"InstanceOf non-callable", func() error { _, err := vm.Global().InstanceOf(ctx, recv); return err }},
		} {
			var se *ekuma.ScriptError
			if err := tc.call(); !errors.As(err, &se) {
				t.Errorf("%s: got %v, want *ScriptError", tc.name, err)
				continue
			}
			assertProto(t, &vm, r, se.Value, "TypeError")
		}
	})

	t.Run("reentrant cross-realm callbacks", func(t *testing.T) {
		var vm ekuma.VM
		r := vm.NewRealm()

		rObj := r.ValueOf(map[string]any{})
		rFn := r.ValueOf(ekuma.Func(func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			return args[0], nil
		}))
		initFn := vm.ValueOf(ekuma.Func(func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			return args[0], nil
		}))

		var rGotFromInit, initGotFromR ekuma.Value
		fromInit := vm.FuncOf("fromInit", func(cbCtx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
			if err := rObj.Set(cbCtx, "reArr", []any{1}); err != nil {
				return nil, err
			}
			var err error
			rGotFromInit, err = rFn.Invoke(cbCtx, []any{2})
			return nil, err
		})
		fromR := r.FuncOf("fromR", func(cbCtx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
			if err := vm.Global().Set(cbCtx, "initArr", []any{1}); err != nil {
				return nil, err
			}
			var err error
			initGotFromR, err = initFn.Invoke(cbCtx, []any{2})
			return nil, err
		})

		if _, err := fromInit.Invoke(ctx); err != nil {
			t.Fatalf("fromInit: %v", err)
		}
		if _, err := fromR.Invoke(ctx); err != nil {
			t.Fatalf("fromR: %v", err)
		}

		reArr, err := rObj.Get(ctx, "reArr")
		if err != nil {
			t.Fatal(err)
		}
		assertProto(t, &vm, r, reArr, "Array")
		assertProto(t, &vm, r, rGotFromInit, "Array")

		initArr, err := vm.Global().Get(ctx, "initArr")
		if err != nil {
			t.Fatal(err)
		}
		assertProto(t, &vm, vm.InitialRealm(), initArr, "Array")
		assertProto(t, &vm, vm.InitialRealm(), initGotFromR, "Array")
	})

	t.Run("detached global proxy fallback", func(t *testing.T) {
		var vm ekuma.VM
		detached := vm.NewRealm()
		proxy := ekuma.InstallGlobalProxy(detached, ekuma.Undefined(), nil, false)
		ekuma.DetachGlobalProxy(detached)
		if got := ekuma.ObjectCreationRealm(proxy); got != nil {
			t.Fatalf("ObjectCreationRealm(detached proxy) = %v, want nil", got)
		}
		_ = proxy.Set(ctx, "x", []any{1})
		_, _ = proxy.Get(ctx, "x")
		_, _ = proxy.Index(ctx, -1)
		_, _ = proxy.Call(ctx, "missing")
	})
}

func TestValueOfMapOwnProperties(t *testing.T) {
	for _, name := range []string{"VM", "Realm"} {
		t.Run(name, func(t *testing.T) {
			var vm ekuma.VM
			r := vm.InitialRealm()
			valueOf := vm.ValueOf
			if name == "Realm" {
				r = vm.NewRealm()
				valueOf = r.ValueOf
			}
			if err := vm.Global().Set(t.Context(), "target", r.Global()); err != nil {
				t.Fatal(err)
			}
			run(t, &vm, `
				var setterCalls = 0;
				Object.defineProperty(target.Object.prototype, "blocked", {
					set() { setterCalls++; throw new Error("setter called"); }
				});
			`)
			v := valueOf(map[string]any{
				"z":       1,
				"blocked": 42,
				"__proto__": map[string]any{
					"injected": true,
				},
			})
			if err := vm.Global().Set(t.Context(), "converted", v); err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				src  string
				want string
			}{
				{
					src:  `Object.getPrototypeOf(converted) === target.Object.prototype`,
					want: "true",
				},
				{
					src:  `Object.keys(converted).join()`,
					want: "__proto__,blocked,z",
				},
				{
					src:  `converted.__proto__.injected`,
					want: "true",
				},
				{
					src:  `Object.getPrototypeOf(converted.__proto__) === target.Object.prototype`,
					want: "true",
				},
				{
					src:  `converted.blocked`,
					want: "42",
				},
				{
					src:  `setterCalls`,
					want: "0",
				},
				{
					src: `Object.keys(converted).every(key => {
						const d = Object.getOwnPropertyDescriptor(converted, key);
						return "value" in d && d.writable && d.enumerable && d.configurable;
					})`,
					want: "true",
				},
			} {
				if got := run(t, &vm, tc.src); got != tc.want {
					t.Errorf("%s = %s, want %s", tc.src, got, tc.want)
				}
			}
		})
	}
}

func TestValueOfUnnamedFunc(t *testing.T) {
	var vm ekuma.VM
	v := vm.ValueOf([]any{func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		return 7, nil
	}})
	f, err := v.Get(t.Context(), "0")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.Invoke(t.Context()); err != nil || got.Int() != 7 {
		t.Errorf("Invoke: %v, %v, want 7", got, err)
	}
}

func TestValueOfNilBigInt(t *testing.T) {
	var vm ekuma.VM
	r := recoverHostPanic(func() { vm.ValueOf((*big.Int)(nil)) })
	if r == nil {
		t.Fatal("ValueOf did not panic")
	}
	if _, ok := r.(runtime.Error); ok {
		t.Errorf("ValueOf panicked with a runtime error: %v", r)
	}
}

func TestValueOfCycles(t *testing.T) {
	var vm ekuma.VM
	cyclicMap := map[string]any{}
	cyclicMap["a"] = []any{cyclicMap}
	cyclicSlice := []any{1, nil}
	cyclicSlice[1] = map[string]any{"s": cyclicSlice}
	for _, tc := range []struct {
		name string
		x    any
	}{
		{
			name: "map",
			x:    cyclicMap,
		},
		{
			name: "slice",
			x:    cyclicSlice,
		},
	} {
		if recoverHostPanic(func() { vm.ValueOf(tc.x) }) == nil {
			t.Errorf("%s: ValueOf did not panic", tc.name)
		}
	}

	// A shared subtree, and a prefix of a slice inside that slice, are not cycles.
	shared := []any{1, 2}
	prefix := []any{3, nil}
	prefix[1] = prefix[:1]
	v := vm.ValueOf(map[string]any{
		"a":      shared,
		"b":      shared,
		"prefix": prefix,
	})
	if err := vm.Global().Set(t.Context(), "converted", v); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		src  string
		want string
	}{
		{
			src:  `converted.a.join() + ";" + converted.b.join() + ";" + (converted.a === converted.b)`,
			want: "1,2;1,2;false",
		},
		{
			src:  `JSON.stringify(converted.prefix)`,
			want: "[3,[3]]",
		},
	} {
		if got := run(t, &vm, tc.src); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.src, got, tc.want)
		}
	}
}

func TestRealmRestored(t *testing.T) {
	var vm ekuma.VM
	if err := vm.Global().Set(t.Context(), "other", vm.NewRealm().Global()); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, err := runScript(t.Context(), &vm, "setup", `var mark = 1;
		var throws = other.eval("(function() { throw new Error('x'); })");
		var loops = other.eval("(function() { for (;;) {} })");`); err != nil {
		t.Fatalf("runScript: %v", err)
	}
	check := func(what string) {
		t.Helper()
		v, err := runScript(t.Context(), &vm, "check", `typeof mark === "number" && Object.getPrototypeOf([]) === Array.prototype`)
		if err != nil {
			t.Fatalf("runScript after %s: %v", what, err)
		}
		if !v.Bool() {
			t.Errorf("after %s, the realm of the VM is not current", what)
		}
	}
	if _, err := runScript(t.Context(), &vm, "throw", `throws()`); err == nil {
		t.Errorf("got no error, want the error of the other realm")
	}
	check("an exception")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := runScript(ctx, &vm, "loop", `loops()`); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v, want context.DeadlineExceeded", err)
	}
	checkUnusable(t, func() { vm.Global() })
}

var inlineStringSink value.Value
var inlineTextSink wtf8.String

func BenchmarkInlineString(b *testing.B) {
	for _, text := range []wtf8.String{"abcdefgh", "abcdefghi"} {
		b.Run(fmt.Sprintf("construct/%d", len(text)), func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			b.ReportAllocs()
			for b.Loop() {
				inlineStringSink = cx.NewString(text)
			}
		})
		b.Run(fmt.Sprintf("roundtrip/%d", len(text)), func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			b.ReportAllocs()
			for b.Loop() {
				inlineTextSink = cx.ToString(cx.NewString(text))
			}
		})
	}
	for _, tc := range []struct{ name, body string }{
		{
			name: "retain",
			body: `let a = new Array(1000); for (let i=0;i<1000;i++) a[i] = "id" + i; return a[999] === "id999";`,
		},
		{
			name: "keys",
			body: `let o = {}; for (let i=0;i<1000;i++) o["id" + i] = i; let s=0; for (let i=0;i<1000;i++) s+=o["id" + i]; return s===499500;`,
		},
		{
			name: "slice",
			body: `let s="abcdefghijklmno", n=0; for (let i=0;i<1000;i++) n+=s.slice(i%8,i%8+4).length; return n===4000;`,
		},
		{
			name: "map",
			body: `let m=new Map(); for(let i=0;i<1000;i++) m.set("id"+i,i); let n=0; for(let i=0;i<1000;i++) n+=m.get("id"+i); return n===499500;`,
		},
		{
			name: "compare",
			body: `let n=0; for(let i=0;i<1000;i++) {let a="id"+i,b="id"+i; if(a===b) n++;} return n===1000;`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var vm ekuma.VM
			if _, err := runScript(b.Context(), &vm, "setup", "function runInline(){"+tc.body+"}"); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				v, err := vm.Global().Call(b.Context(), "runInline")
				if err != nil {
					b.Fatal(err)
				}
				if !v.Bool() {
					b.Error("incorrect result")
				}
			}
		})
	}
}

func TestInlineStringBoundaries(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	otherContext, _ := engine.NewExecutionContext(nil)
	for _, s := range []wtf8.String{"", "a", "ab", "abcdefgh", "abcdefghi", "ab\x00", "\x00\x00\x00\x00\x00\x00\xc2\x80", "日本", "\xed\xa0\x80"} {
		t.Run(fmt.Sprintf("%x", s), func(t *testing.T) {
			v := cx.NewString(s)
			if got := cx.ToString(v); got != s {
				t.Errorf("ToString = %q, want %q", got, s)
			}
			if !value.IsStrictlyEqual(cx, v, otherContext.NewString(s)) {
				t.Error("equal strings from different VMs differ")
			}
			if len(s) > 0 {
				different := []byte(s)
				different[0] ^= 1
				if value.IsStrictlyEqual(cx, v, cx.NewString(wtf8.String(different))) {
					t.Error("different payloads compare equal")
				}
			}
			boxed := value.ObjectValue(engine.MaterializeString(v))
			if !value.IsStrictlyEqual(cx, v, boxed) {
				t.Error("materialized value differs")
			}
			if value.IsStrictlyEqual(cx, v, cx.NewString(s+"\x00")) {
				t.Error("different lengths compare equal")
			}
			if got := value.ToBoolean(v); got != (s != "") {
				t.Errorf("ToBoolean = %v", got)
			}
		})
	}
}

func TestInlineStringIndexAllocations(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	s := cx.NewString("abc")
	if got := testing.AllocsPerRun(100, func() { cx.Index(s, 1) }); got != 0 {
		t.Errorf("packed string index allocations = %v, want 0", got)
	}
}

func TestInlineStringCodeUnits(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	for _, tc := range []struct {
		text  wtf8.String
		units []uint16
	}{
		{
			text:  "ab\x00defgh",
			units: []uint16{'a', 'b', 0, 'd', 'e', 'f', 'g', 'h'},
		},
		{
			text:  "ab😀cd",
			units: []uint16{'a', 'b', 0xd83d, 0xde00, 'c', 'd'},
		},
	} {
		t.Run(fmt.Sprintf("%x", tc.text), func(t *testing.T) {
			v := cx.NewString(tc.text)
			if got := v.StringLength(); got != len(tc.units) {
				t.Errorf("StringLength = %d, want %d", got, len(tc.units))
			}
			for i, want := range tc.units {
				if got := v.UnitAt(cx, i); got != want {
					t.Errorf("UnitAt(%d) = %#x, want %#x", i, got, want)
				}
			}
		})
	}
}

// TestBigIntPowerOfMoreThan2To25Bits checks a power below the size limit of 2^30 bits.
func TestBigIntPowerOfMoreThan2To25Bits(t *testing.T) {
	t.Parallel()
	var vm ekuma.VM
	expr, want := `(3n ** 22000000n).toString(16).length`, "8717294"
	if testing.Short() {
		expr, want = `(3n ** 220000n).toString(16).length`, "87173"
	}
	if got := run(t, &vm, expr); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestCancelTailCallApply(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "function-apply",
			src: `
				"use strict";
				function f() {
					const a = [Function.prototype.apply];
					a[1] = a;
					return Function.prototype.apply.apply(Function.prototype.apply, a);
				}
				f();
			`,
		},
		{
			name: "reflect-apply",
			src: `
				"use strict";
				function f() {
					const a = [Reflect.apply, null];
					a[2] = a;
					return Reflect.apply(Reflect.apply, null, a);
				}
				f();
			`,
		},
	} {
		var vm ekuma.VM
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		_, err := runScript(ctx, &vm, tc.name, tc.src)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: got %v, want context.DeadlineExceeded", tc.name, err)
		}
	}
}

func TestFuncOfToString(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM
	noop := func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		return nil, nil
	}
	const fallback = "function () { [native code] }"
	for _, tc := range []struct {
		name string
		want string
	}{
		{"foo", "function foo() { [native code] }"},
		{"0", "function 0() { [native code] }"},
		{"42", "function 42() { [native code] }"},
		{"1e5", "function 1e5() { [native code] }"},
		{"0x10", "function 0x10() { [native code] }"},
		{"0n", "function 0n() { [native code] }"},
		{"'ok'", "function 'ok'() { [native code] }"},
		{`"ok"`, `function "ok"() { [native code] }`},
		{`\u0061`, `function \u0061() { [native code] }`},
		{"[Symbol.iterator]", "function [Symbol.iterator]() { [native code] }"},
		{"get 0", "function get 0() { [native code] }"},
		{"set 42", "function set 42() { [native code] }"},
		{"get 'ok'", "function get 'ok'() { [native code] }"},
		{`set \u0061`, `function set \u0061() { [native code] }`},
		{"", fallback},
		{"get set foo", fallback},
		{"-1", fallback},
		{"a b", fallback},
		{"#priv", fallback},
		{"010", fallback},
		{`'\07'`, fallback},
		{" 0", fallback},
		{"0 ", fallback},
		{"[1] // ]", fallback},
		{
			name: "[010]",
			want: fallback,
		},
		{
			name: "get [delete x]",
			want: fallback,
		},
	} {
		fn := vm.FuncOf(tc.name, noop)
		got, err := fn.Call(ctx, "toString")
		if err != nil {
			t.Fatalf("FuncOf(%q).toString(): %v", tc.name, err)
		}
		if got.String() != tc.want {
			t.Errorf("FuncOf(%q).toString() = %q, want %q", tc.name, got.String(), tc.want)
		}
	}
}

func TestInvokeWithThis(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	// Function receives the given this and arguments.
	add, err := runScript(ctx, &vm, "add", `(function(a, b) { "use strict"; return this.base + a + b; })`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	receiver := vm.ValueOf(map[string]any{"base": 10})
	if got, err := add.InvokeWithThis(ctx, receiver, 2, 3); err != nil || got.Int() != 15 {
		t.Errorf("InvokeWithThis = %v, %v, want 15", got, err)
	}

	// Strict-mode function receives primitive and undefined/null this values as given.
	idThis, err := runScript(ctx, &vm, "idThis", `(function() { "use strict"; return this; })`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	for _, tc := range []struct {
		name string
		this ekuma.Value
	}{
		{"undefined", ekuma.Undefined()},
		{"null", ekuma.Null()},
		{"number", vm.ValueOf(42)},
		{"string", vm.ValueOf("hi")},
		{"otherRealmObj", vm.NewRealm().ValueOf(map[string]any{"k": 1})},
	} {
		got, err := idThis.InvokeWithThis(ctx, tc.this)
		if err != nil {
			t.Fatalf("InvokeWithThis(%s): %v", tc.name, err)
		}
		if !got.Equal(tc.this) {
			t.Errorf("InvokeWithThis(%s) = %v, want %v", tc.name, got, tc.this)
		}
	}

	// Go Func receives the given this and arguments.
	var gotThis ekuma.Value
	hostFn := vm.FuncOf("hostFn", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
		gotThis = this
		return args[0].Int() + 1, nil
	})
	if got, err := hostFn.InvokeWithThis(ctx, receiver, 41); err != nil || got.Int() != 42 {
		t.Errorf("hostFn.InvokeWithThis = %v, %v, want 42", got, err)
	}
	if !gotThis.Equal(receiver) {
		t.Errorf("hostFn this = %v, want receiver", gotThis)
	}

	// Works even after Function.prototype.call is deleted and shadowed on the function.
	if _, err := runScript(ctx, &vm, "deleteCall", `delete Function.prototype.call`); err != nil {
		t.Fatalf("delete Function.prototype.call: %v", err)
	}
	if err := add.Set(ctx, "call", nil); err != nil {
		t.Fatalf("add.Set(call): %v", err)
	}
	if got, err := add.InvokeWithThis(ctx, receiver, 4, 5); err != nil || got.Int() != 19 {
		t.Errorf("InvokeWithThis after deleting Function.prototype.call = %v, %v, want 19", got, err)
	}

	// Non-function returns *ValueError.
	var ve *ekuma.ValueError
	if _, err := receiver.InvokeWithThis(ctx, receiver); !errors.As(err, &ve) || ve.Method != "Value.InvokeWithThis" {
		t.Errorf("InvokeWithThis on object: got %v, want *ekuma.ValueError for Value.InvokeWithThis", err)
	}

	// Thrown exception returns *ScriptError.
	fail, err := runScript(ctx, &vm, "fail", `(function() { throw new Error("boom"); })`)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	var se *ekuma.ScriptError
	if _, err := fail.InvokeWithThis(ctx, receiver); !errors.As(err, &se) {
		t.Errorf("InvokeWithThis throwing: got %v, want *ekuma.ScriptError", err)
	}

	// Already-canceled context returns its cause without calling the function or converting args.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	called := false
	guard := vm.FuncOf("guard", func(_ context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		called = true
		return nil, nil
	})
	if _, err := guard.InvokeWithThis(canceled, receiver, struct{}{}); !errors.Is(err, context.Canceled) {
		t.Errorf("InvokeWithThis with canceled ctx: got %v, want context.Canceled", err)
	}
	if called {
		t.Error("InvokeWithThis with canceled ctx called the function")
	}
}

func TestStringHTMLChunkBoundary(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "html", `
		for (const [ch, size] of [["é", 2], ["あ", 3], ["😀", 4], ["\uD800", 3]]) {
			for (let i = 65536 - size + 1; i < 65536; i++) {
				const value = "a".repeat(i) + ch;
				if ("x".link(value + '"') !== '<a href="' + value + '&quot;">x</a>') {
					throw new Error("incorrect attribute at " + i);
				}
			}
		}
	`); err != nil {
		t.Error(err)
	}
}

func TestRegExpSourceChunkBoundary(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "regexp", `
		for (const ch of ["\u2028", "\u2029"]) {
			for (const i of [65534, 65535]) {
				const prefix = "a".repeat(i);
				const re = new RegExp(prefix + ch);
				const want = prefix + "\\u" + ch.charCodeAt(0).toString(16);
				if (re.source !== want || (0, eval)(re.toString()).source !== want) {
					throw new Error("incorrect source at " + i);
				}
			}
		}
	`); err != nil {
		t.Error(err)
	}
}

func TestURIChunkBoundarySurrogates(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	// unescape: escaped high surrogate (%uD800) ending 1 or 2 bytes before the 65536-byte
	// chunk boundary, followed by an unescaped lone low surrogate (\uDC00) straddling the
	// boundary, must merge into the canonical astral codepoint U+10000.
	for _, offset := range []int{1, 2} {
		v, err := runScript(ctx, &vm, "unescape_boundary.js", fmt.Sprintf(`(() => {
			const pad = "a".repeat(65536 - 6 - %d);
			const s = unescape(pad + "%%uD800" + "\uDC00" + "z");
			return [
				s.length === pad.length + 3,
				s.codePointAt(pad.length) === 0x10000,
				s.slice(pad.length) === "\u{10000}z",
				encodeURIComponent(s.slice(pad.length)) === "%%F0%%90%%80%%80z",
			].every(Boolean);
		})()`, offset))
		if err != nil {
			t.Fatalf("unescape offset %d: %v", offset, err)
		}
		if !v.Bool() {
			t.Errorf("unescape offset %d produced non-canonical WTF-8", offset)
		}
	}

	// decodeURI: multi-byte UTF-8 character straddling the 65536-byte chunk boundary
	// must not be sliced mid-codepoint.
	for _, offset := range []int{1, 2, 3} {
		v, err := runScript(ctx, &vm, "decodeuri_boundary.js", fmt.Sprintf(`(() => {
			const pad = "%%20" + "a".repeat(65536 - 3 - %d);
			const s = decodeURI(pad + "\u{10000}z");
			return [
				s.codePointAt(s.length - 3) === 0x10000,
				s.endsWith("\u{10000}z"),
				encodeURIComponent(s.slice(-3)) === "%%F0%%90%%80%%80z",
			].every(Boolean);
		})()`, offset))
		if err != nil {
			t.Fatalf("decodeURI offset %d: %v", offset, err)
		}
		if !v.Bool() {
			t.Errorf("decodeURI offset %d corrupted codepoint across chunk boundary", offset)
		}
	}
}

func TestValueOfInCanceledCallback(t *testing.T) {
	const largeSliceSize = 70000
	const largeMapSize = 8192
	largeSlice := make([]any, largeSliceSize)
	for i := range largeSliceSize {
		largeSlice[i] = i
	}
	largeMap := make(map[string]any, largeMapSize)
	for i := range largeMapSize {
		largeMap[strconv.Itoa(i)] = i
	}
	largeString := strings.Repeat("a\xff", 128<<10)

	for _, tc := range []struct {
		name     string
		realm    bool
		input    any
		wantType ekuma.Type
	}{
		{
			name:     "VM/Slice",
			input:    largeSlice,
			wantType: ekuma.TypeObject,
		},
		{
			name:     "VM/Map",
			input:    largeMap,
			wantType: ekuma.TypeObject,
		},
		{
			name:     "VM/String",
			input:    largeString,
			wantType: ekuma.TypeString,
		},
		{
			name:     "Realm/Slice",
			realm:    true,
			input:    largeSlice,
			wantType: ekuma.TypeObject,
		},
		{
			name:     "Realm/Map",
			realm:    true,
			input:    largeMap,
			wantType: ekuma.TypeObject,
		},
		{
			name:     "Realm/String",
			realm:    true,
			input:    largeString,
			wantType: ekuma.TypeString,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				r := vm.NewRealm()

				cause := errors.New("canceled in callback")
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)

				var converted ekuma.Value
				var afterValueOf bool
				var panicked any
				fn := vm.FuncOf("trigger", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					defer func() {
						panicked = recover()
					}()
					cancel(cause)
					synctest.Wait()
					if tc.realm {
						converted = r.ValueOf(tc.input)
					} else {
						converted = vm.ValueOf(tc.input)
					}
					afterValueOf = true
					return nil, nil
				})
				if err := vm.Global().Set(t.Context(), "trigger", fn); err != nil {
					t.Fatal(err)
				}
				s, err := vm.ParseScript(t.Context(), "main.js", `trigger(); globalThis.after = true;`)
				if err != nil {
					t.Fatal(err)
				}

				_, err = s.Evaluate(ctx)
				if !errors.Is(err, cause) {
					t.Errorf("Evaluate error = %v, want %v", err, cause)
				}
				if panicked != nil {
					t.Errorf("ValueOf panicked with %T (%v)", panicked, panicked)
				}
				if !afterValueOf {
					t.Error("host callback did not reach statement after ValueOf")
				}
				if converted.Type() != tc.wantType {
					t.Errorf("converted.Type() = %v, want %v", converted.Type(), tc.wantType)
				}
				checkUnusable(t, func() { vm.Global() })
			})
		})
	}
}

func TestHighArrayAndTypedArrayIndices(t *testing.T) {
	var vm ekuma.VM
	script := `
		// Sparse array at indices >= 0x80000000 and 0x7fffffff.
		let a = [];
		a[0x7fffffff] = 10;
		a[0x80000000] = 20;
		a[0x80000001] = 30;
		if (a.length !== 0x80000002) throw new Error("unexpected length: " + a.length);
		if (a[0x7fffffff] !== 10 || a[0x80000000] !== 20 || a[0x80000001] !== 30) throw new Error("read mismatch");

		// Array.prototype.push / pop at 0x7fffffff and 0x80000000 boundaries.
		let b = [];
		b.length = 0x7fffffff;
		if (b.push(99) !== 0x80000000) throw new Error("push at 0x7fffffff failed");
		if (b[0x7fffffff] !== 99) throw new Error("pushed value missing");
		if (b.pop() !== 99 || b.length !== 0x7fffffff) throw new Error("pop at 0x80000000 failed");

		let c = [];
		c.length = 0x80000000;
		if (c.push(77) !== 0x80000001 || c[0x80000000] !== 77) throw new Error("push at 0x80000000 failed");
		if (c.pop() !== 77 || c.length !== 0x80000000) throw new Error("pop at 0x80000001 failed");

		// SharedArrayBuffer-backed TypedArray out-of-bounds access at >= 0x80000000.
		let sab = new SharedArrayBuffer(16);
		let u8 = new Uint8Array(sab);
		u8[0] = 42;
		if (u8[0x80000000] !== undefined) throw new Error("u8[0x80000000] should be undefined");
		u8[0x80000000] = 99;
		if (u8[0] !== 42 || u8[0x80000000] !== undefined) throw new Error("u8[0x80000000] write corrupted buffer");

		// Multi-word BigInt keys in Map and Set.
		let m = new Map();
		let s = new Set();
		for (let i = 0; i < 20; i++) { m.set(i, i); s.add(i); }
		let big1 = (1n << 256n) + 123n;
		let big2 = (1n << 256n) + 123n;
		let bigNeg = -big1;
		m.set(big1, "pos");
		m.set(bigNeg, "neg");
		s.add(big1);
		s.add(bigNeg);
		if (m.get(big2) !== "pos" || m.get(-big2) !== "neg") throw new Error("BigInt Map lookup failed");
		if (!s.has(big2) || !s.has(-big2)) throw new Error("BigInt Set lookup failed");

		// String.fromCharCode and String.fromCodePoint round-trip.
		if (String.fromCharCode(65, 66, 0x3042) !== "AB\u3042") throw new Error("fromCharCode failed");
		if (String.fromCodePoint(65, 0x1f600) !== "A\u{1f600}") throw new Error("fromCodePoint failed");
		true;
	`
	s, err := vm.ParseScript(t.Context(), "highindices.js", script)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Evaluate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if v.Type() != ekuma.TypeBoolean || !v.Bool() {
		t.Errorf("result = %v, want true", v)
	}
}

func TestDefineFieldKFastPathBoundaries(t *testing.T) {
	var vm ekuma.VM
	const script = `
		class Base {
			constructor(o) {
				return o;
			}
		}
		class SubFast extends Base {
			x = 1;
		}
		class SubSlow extends Base {
			// Direct eval forces the field initializer to run in the slow interpreter (exec).
			x = (eval(""), 1);
		}

		function readX(o) {
			return o.x;
		}

		for (const Sub of [SubFast, SubSlow]) {
			// Warm CacheAdd on ordinary objects with the empty shape.
			for (let i = 0; i < 5; i++) {
				const o = {};
				new Sub(o);
				if (o.x !== 1) throw new Error("warm failed");
			}

			// 1. Prototype object (ObjIsProto set on shared empty shape):
			// defining x on p must invalidate the cached absent read on child.x.
			const p = {};
			const child = Object.create(p);
			for (let i = 0; i < 5; i++) {
				if (readX(child) !== undefined) throw new Error("expected undefined before define");
			}
			new Sub(p);
			if (p.x !== 1) throw new Error("p.x not defined");
			if (readX(child) !== 1) throw new Error("child.x returned stale cached miss: " + readX(child));

			// 2. Non-extensible object (ObjNotExtensible): must throw TypeError.
			const sealed = Object.preventExtensions({});
			let threw = false;
			try {
				new Sub(sealed);
			} catch (e) {
				threw = e instanceof TypeError;
			}
			if (!threw) throw new Error("expected TypeError on non-extensible object");

			// 3. Proxy target (ObjExotic): defineProperty trap must be invoked.
			let trappedKey = null;
			let trappedValue = null;
			const proxy = new Proxy({}, {
				defineProperty(target, key, desc) {
					trappedKey = key;
					trappedValue = desc.value;
					return Reflect.defineProperty(target, key, desc);
				},
			});
			new Sub(proxy);
			if (trappedKey !== "x" || trappedValue !== 1) {
				throw new Error("proxy trap missed: " + trappedKey + "=" + trappedValue);
			}

			// 4. globalThis (PinnedGlobalSlots): must define cleanly without corrupting caches.
			delete globalThis.x;
			new Sub(globalThis);
			if (globalThis.x !== 1) throw new Error("globalThis.x not defined");
			delete globalThis.x;
		}
		true;
	`
	s, err := vm.ParseScript(t.Context(), "definefieldk.js", script)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Evaluate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if v.Type() != ekuma.TypeBoolean || !v.Bool() {
		t.Errorf("result = %v, want true", v)
	}
}

func TestBigIntLocaleValidationOrder(t *testing.T) {
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "setup", `const big = 1n << 4000000n;`); err != nil {
		t.Fatal(err)
	}
	script, err := vm.ParseScript(t.Context(), "locale", `
		let caught;
		try { big.toLocaleString("en", {get style() { throw 42; }}); }
		catch (e) { caught = e; }
		caught;
	`)
	if err != nil {
		t.Fatal(err)
	}
	// Decimal conversion would interrupt the VM before the getter runs.
	var got ekuma.Value
	ekuma.MeasureVMPoll(&vm, 100, func() {
		got, err = script.Evaluate(t.Context())
	})
	if err != nil || !got.Equal(vm.ValueOf(42)) {
		t.Errorf("getter result = %v, %v, want 42, nil", got, err)
	}
}

func TestBigIntLocaleBeyondStringLimit(t *testing.T) {
	if strconv.IntSize != 32 {
		t.Skip("all supported BigInts fit in decimal strings on 64-bit platforms")
	}
	var vm ekuma.VM
	// On 32-bit platforms 2**446000000 has more than 2**27 decimal digits.
	if _, err := runScript(t.Context(), &vm, "setup", `
		const big = 1n << 446000000n;
		const format = new Intl.NumberFormat("en", {notation: "scientific"}).format;
	`); err != nil {
		t.Fatal(err)
	}
	script, err := vm.ParseScript(t.Context(), "format", "format(big)")
	if err != nil {
		t.Fatal(err)
	}
	// Stop while building the first powers of ten, before the large divisions.
	ekuma.MeasureVMPoll(&vm, 8, func() {
		_, err = script.Evaluate(t.Context())
	})
	if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
		t.Errorf("format(big) = %v, want interruption during conversion", err)
	}
}

func TestIntlPluralRulesIMVAndPoll(t *testing.T) {
	ctx := t.Context()

	t.Run("IMV", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "plural-imv", `
			const en = new Intl.PluralRules("en");
			if (en.select(1n) !== "one") throw new Error("en.select(1n) = " + en.select(1n));
			if (en.select(2n) !== "other") throw new Error("en.select(2n) = " + en.select(2n));
			if (en.selectRange(1n, 2n) !== "other") throw new Error("en.selectRange(1n, 2n) = " + en.selectRange(1n, 2n));
			if (en.selectRange(1n, 1n) !== "one") throw new Error("en.selectRange(1n, 1n) = " + en.selectRange(1n, 1n));

			// > 2^53 integer string: 18014398509481985 ends in 5 -> "many" in ru (float64 rounds to ...4 -> "few").
			const ru = new Intl.PluralRules("ru");
			if (ru.select("18014398509481985") !== "many") {
				throw new Error("ru.select(>2^53) = " + ru.select("18014398509481985"));
			}
			if (ru.select(18014398509481985n) !== "many") {
				throw new Error("ru.select(BigInt >2^53) = " + ru.select(18014398509481985n));
			}

			// Sub-ULP fractional digit under directional rounding: ceil(1.00000000000000000001) -> 2 -> "other".
			const ceilPR = new Intl.PluralRules("en", { roundingMode: "ceil", maximumFractionDigits: 0 });
			if (ceilPR.select("1.00000000000000000001") !== "other") {
				throw new Error("ceil select = " + ceilPR.select("1.00000000000000000001"));
			}

			// Distinct decimal string endpoints in selectRange must not collapse via float64 rounding.
			const sl = new Intl.PluralRules("sl", { maximumFractionDigits: 20 });
			if (sl.selectRange("1", "1.00000000000000000001") !== "few") {
				throw new Error("sl selectRange = " + sl.selectRange("1", "1.00000000000000000001"));
			}

			// NaN and Infinity handling.
			if (en.select(undefined) !== "other") throw new Error("select(undefined)");
			if (en.select("Infinity") !== "other") throw new Error("select(Infinity)");
			let threw = false;
			try {
				en.selectRange("NaN", 1);
			} catch (e) {
				threw = e instanceof RangeError;
			}
			if (!threw) throw new Error("selectRange(NaN, 1) must throw RangeError");
		`); err != nil {
			t.Errorf("IMV checks failed: %v", err)
		}
	})

	t.Run("Poll", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup", `
			var pr = new Intl.PluralRules("en");
			var big = "1" + "0".repeat(200000);
		`); err != nil {
			t.Fatal(err)
		}
		var runErr error
		polls, _ := ekuma.MeasureVMPoll(&vm, 2, func() {
			_, runErr = runScript(ctx, &vm, "select", `pr.select(big);`)
		})
		if !errors.Is(runErr, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("pr.select(big) err = %v (polls=%d), want ErrPollBudgetExceeded", runErr, polls)
		}
	})
}

func TestDensifyInterrupt(t *testing.T) {
	ctx := t.Context()

	t.Run("prototype", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup", `
			const proto = { hot: 123 };
			for (let i = 0; i < 66000; i++) {
				proto["p" + i] = i;
			}
			Object.defineProperty(proto, "locked", {
				value: 42,
				writable: false,
				enumerable: true,
				configurable: false,
			});
			const child = Object.create(proto);
			function readHot(o) { return o.hot; }
			function readLocked(o) { return o.locked; }
			for (let i = 0; i < 16; i++) {
				if (readHot(child) !== 123 || readLocked(child) !== 42) {
					throw new Error("warmup failed");
				}
			}
			proto[1000] = 1;
			delete proto[1000];
		`); err != nil {
			t.Fatal(err)
		}

		// Interrupt mid-densify (poll 1 is the initial key scan, poll 2 is inside the migration loop).
		var runErr error
		ekuma.MeasureVMPoll(&vm, 2, func() {
			_, runErr = runScript(ctx, &vm, "interrupt", `proto[0] = 7;`)
		})
		if !errors.Is(runErr, ekuma.ErrPollBudgetExceeded) {
			t.Fatalf("interrupted densify err = %v, want ErrPollBudgetExceeded", runErr)
		}
	})

	t.Run("globalThis", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup", `
			var hotGlobal = 123;
			for (let i = 0; i < 66000; i++) {
				globalThis["g" + i] = i;
			}
			Object.defineProperty(globalThis, "lockedGlobal", {
				value: 42,
				writable: false,
				enumerable: true,
				configurable: false,
			});
			function readGlobal() { return hotGlobal; }
			function writeGlobal(v) { hotGlobal = v; }
			for (let i = 0; i < 16; i++) {
				if (readGlobal() !== 123) {
					throw new Error("warmup failed");
				}
			}
			globalThis[1000] = 1;
			delete globalThis[1000];
		`); err != nil {
			t.Fatal(err)
		}

		var runErr error
		ekuma.MeasureVMPoll(&vm, 2, func() {
			_, runErr = runScript(ctx, &vm, "interrupt", `globalThis[0] = 7;`)
		})
		if !errors.Is(runErr, ekuma.ErrPollBudgetExceeded) {
			t.Fatalf("interrupted densify err = %v, want ErrPollBudgetExceeded", runErr)
		}
	})
}

func TestPackedArrayLimits(t *testing.T) {
	if !value.SmallAddressSpace {
		t.Skip("requires a 32-bit address space")
	}
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "packed-fill", `
		const a = Array(256).fill(1);
		a.length = 1 << 28;
		try {
			a.fill(0.5);
			throw new Error("expected RangeError");
		} catch (e) {
			if (!(e instanceof RangeError)) throw e;
		}
		if (a[0] !== 1 || 256 in a) throw new Error("partial fill");
	`); err != nil {
		t.Error(err)
	}
}

func TestMaxValueSliceLenGuards(t *testing.T) {
	ctx := t.Context()

	const assertRangeError = `
		function assertRangeError(label, fn) {
			try {
				fn();
			} catch (e) {
				if (e instanceof RangeError) return;
				throw new Error(label + ": got " + e + ", want RangeError");
			}
			throw new Error(label + ": expected RangeError");
		}
	`

	t.Run("pending_replacements", func(t *testing.T) {
		var vm ekuma.VM
		prev := ekuma.SetMaxValueSliceLenForTest(64)
		defer ekuma.SetMaxValueSliceLenForTest(prev)
		if _, err := runScript(ctx, &vm, "pending", assertRangeError+`
			let calls = 0;
			function replace() { calls++; return ""; }
			assertRangeError("captures", () => "abcdef".replace(/()()()()/g, replace));
			const custom = /a/g;
			let left = 17;
			custom.exec = () => left-- ? {0: "a", length: 1, index: 0} : null;
			assertRangeError("custom matches", () => "a".replace(custom, replace));
			if (calls) throw new Error("premature replacement");
			const s = "a".repeat(128);
			if (s.replaceAll("", replace) !== s || calls !== 129) throw new Error("streamed positions");
		`); err != nil {
			t.Error(err)
		}
	})

	t.Run("split_and_iterator_and_builder", func(t *testing.T) {
		prev := ekuma.SetMaxValueSliceLenForTest(5)
		defer ekuma.SetMaxValueSliceLenForTest(prev)

		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "guards", assertRangeError+`
			// String.prototype.split: empty separator, ASCII separator, lone-surrogate separator, RegExp separator.
			if ("abcde".split("").length !== 5) throw new Error("exact limit empty split failed");
			assertRangeError("split-empty", () => "abcdef".split(""));
			if ("a,b,c,d,e".split(",").length !== 5) throw new Error("exact limit ascii split failed");
			assertRangeError("split-ascii", () => "a,b,c,d,e,f".split(","));
			assertRangeError("split-surrogate", () => ("\uD800,".repeat(6)).split(","));
			if ("a,b,c,d,e".split(/,/).length !== 5) throw new Error("exact limit regexp split failed");
			assertRangeError("split-regexp", () => "a,b,c,d,e,f".split(/,/));

			// Iterator.prototype.chunks / windows: huge size on short iterator must succeed.
			const shortChunks = [1, 2, 3].values().chunks(0xffffffff).toArray();
			if (shortChunks.length !== 1 || shortChunks[0].length !== 3) {
				throw new Error("short chunks(0xffffffff) failed");
			}
			const shortWindows = [1, 2, 3].values().windows(0xffffffff, "allow-partial").toArray();
			if (shortWindows.length !== 1 || shortWindows[0].length !== 3) {
				throw new Error("short windows(0xffffffff) failed");
			}

			// chunks / windows exceeding limit must close iterator and throw RangeError.
			let closedChunks = false;
			const genChunks = {
				i: 0,
				[Symbol.iterator]() { return this; },
				next() { return { value: this.i++, done: false }; },
				return() { closedChunks = true; return { value: undefined, done: true }; },
			};
			assertRangeError("chunks-limit", () => Iterator.from(genChunks).chunks(10).next());
			if (!closedChunks) throw new Error("chunks did not close iterator on RangeError");

			let closedWindows = false;
			const genWindows = {
				i: 0,
				[Symbol.iterator]() { return this; },
				next() { return { value: this.i++, done: false }; },
				return() { closedWindows = true; return { value: undefined, done: true }; },
			};
			assertRangeError("windows-limit", () => Iterator.from(genWindows).windows(10).next());
			if (!closedWindows) throw new Error("windows did not close iterator on RangeError");

			// ArrayBuilder paths: Iterator.prototype.toArray, Array.from, Array.prototype.flat.
			let closed = false;
			function* boxed() {
				try { for (let i = 0; i < 6; i++) yield "x"; }
				finally { closed = true; }
			}
			assertRangeError("toArray", () => boxed().toArray());
			if (!closed) throw new Error("toArray did not close boxed iterator");
			assertRangeError("array-from-iter", () => Array.from(["a", "b", "c", "d", "e", "f"].values()));
			assertRangeError("array-from-like", () => Array.from({ length: 20 }));
			assertRangeError("array-flat", () => [["a", "b", "c"], ["d", "e", "f"]].flat());
		`); err != nil {
			t.Errorf("guard script failed: %v", err)
		}
	})

	t.Run("json_and_captures", func(t *testing.T) {
		prev := ekuma.SetMaxValueSliceLenForTest(5)
		defer ekuma.SetMaxValueSliceLenForTest(prev)
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "limits", assertRangeError+`
			const revive = (k,v) => v;
			if (JSON.parse("[1,2,3,4,5]",revive).length !== 5) throw new Error("at limit");
			assertRangeError("array", () => JSON.parse("[1,2,3,4,5,6]"));
			assertRangeError("object", () => JSON.parse('{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6}',revive));
			if (/()()()()/d.exec("").indices.length !== 5) throw new Error("indices at limit");
			assertRangeError("exec", () => /()()()()()/.exec(""));
			assertRangeError("indices", () => /()()()()()/d.exec(""));
			assertRangeError("replace", () => "".replace(/()()()()()()/, () => ""));
			assertRangeError("arguments", () => "".replace(/()()()/, () => ""));
		`); err != nil {
			t.Error(err)
		}
	})

	t.Run("array_elements", func(t *testing.T) {
		prev := ekuma.SetMaxValueSliceLenForTest(5)
		defer ekuma.SetMaxValueSliceLenForTest(prev)

		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "array-elements", assertRangeError+`
			assertRangeError("spread-string", () => [..."abcdef"]);
			assertRangeError("rest-string", () => { const [...r] = "abcdef"; });
			assertRangeError("spread-arrays", () => [...["a", "b", "c"], ...["d", "e", "f"]]);
			const a = ["a", "b", "c", "d", "e"];
			assertRangeError("push", () => a.push("f"));
			if (a.length !== 5 || Object.keys(a).length !== 5) {
				throw new Error("push changed the array: " + Object.keys(a));
			}
			assertRangeError("concat", () => ["a"].concat(["b", "c", "d", "e", "f"]));
		`); err != nil {
			t.Errorf("array element script failed: %v", err)
		}
	})

	t.Run("packed_ints_to_boxed_transition", func(t *testing.T) {
		prev := ekuma.SetMaxValueSliceLenForTest(140)
		defer ekuma.SetMaxValueSliceLenForTest(prev)

		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "packed-transition", assertRangeError+`
			let closed = false;
			function* intsThenString() {
				try {
					for (let i = 0; i < 150; i++) yield i;
					yield "boom";
				} finally { closed = true; }
			}
			assertRangeError("boxed transition", () => intsThenString().toArray());
			if (!closed) throw new Error("toArray did not close packed iterator");

			const packed = [];
			for (let i = 0; i < 150; i++) packed.push(i);
			if ([...packed, 150].length !== 151) throw new Error("spreading numbers failed");
			assertRangeError("push", () => packed.push("x"));
			assertRangeError("spread", () => [...packed, "x"]);
			assertRangeError("delete first", () => delete packed[0]);
			assertRangeError("delete last", () => delete packed[packed.length - 1]);
			assertRangeError("delete in loop", () => {
				"use strict";
				for (let i = 1000; i >= 0; i--) delete packed[i * 150];
			});
			if (packed.length !== 150) throw new Error("packed length changed");
			for (let i = 0; i < packed.length; i++) {
				if (packed[i] !== i) throw new Error("packed element changed at " + i);
			}

			const exact = new Uint8Array(140);
			if (Object.keys(exact).length !== 140) throw new Error("lost indices");
			exact.extra = 1;
			assertRangeError("indices and name", () => Reflect.ownKeys(exact));

			const bytes = new Uint8Array(150);
			for (const source of [packed, bytes]) {
				for (const fn of [Object.keys, Object.values, Object.entries,
						Object.getOwnPropertyNames, Object.getOwnPropertySymbols, Reflect.ownKeys]) {
					assertRangeError(fn.name, () => fn(source));
				}
				const proxy = new Proxy(source, {});
				assertRangeError("proxy keys", () => Object.keys(proxy));
				assertRangeError("proxy ownKeys", () => Reflect.ownKeys(proxy));
			}
			assertRangeError("defineProperties", () => Object.defineProperties({}, bytes));
			assertRangeError("descriptors", () => Object.getOwnPropertyDescriptors(bytes));
			assertRangeError("for-in", () => { for (const k in bytes) break; });
			assertRangeError("spread properties", () => ({...bytes}));
			assertRangeError("assign", () => Object.assign({}, bytes));
			assertRangeError("ownKeys trap length", () => Reflect.ownKeys(new Proxy({}, {
				ownKeys() {
					return new Proxy({length: 141}, {
						get(t, k) { return k === "length" ? 141 : "k" + String(k); },
					});
				}
			})));
			Object.preventExtensions(bytes);
			assertRangeError("isFrozen", () => Object.isFrozen(bytes));
			assertRangeError("sort", () => bytes.sort((a, b) => a - b));
			assertRangeError("toSorted", () => bytes.toSorted((a, b) => a - b));
			assertRangeError("filter", () => bytes.filter(() => true));
			if (bytes.filter((_, i) => i < 140).length !== 140) throw new Error("filtered length");

			packed.length = 152;
			const copy = packed.slice();
			if (copy.length !== 152 || copy[149] !== 149 || 150 in copy || 151 in copy) {
				throw new Error("slice lost trailing holes");
			}
			// Supply a tail without boxing the source.
			Array.prototype[151] = 1;
			assertRangeError("slice after hole", () => packed.slice());
			assertRangeError("map after hole", () => packed.map(x => x + 0.5));
		`); err != nil {
			t.Errorf("packed transition test failed: %v", err)
		}
	})

	t.Run("toSorted", func(t *testing.T) {
		prev := ekuma.SetMaxValueSliceLenForTest(1025)
		defer ekuma.SetMaxValueSliceLenForTest(prev)

		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "toSorted", assertRangeError+`
			// A sparse source forces the generic path past its initial capacity.
			const source = {0: 2, 1: 1, length: 1025};
			const sorted = Array.prototype.toSorted.call(source);
			if (sorted.length !== 1025 || sorted[0] !== 1 || sorted[1] !== 2 ||
					!(1024 in sorted) || sorted[1024] !== undefined) {
				throw new Error("toSorted lost trailing undefined");
			}
			source.length++;
			assertRangeError("toSorted", () => Array.prototype.toSorted.call(source));
		`); err != nil {
			t.Errorf("toSorted failed: %v", err)
		}
	})

	t.Run("collectors", func(t *testing.T) {
		prev := ekuma.SetMaxValueSliceLenForTest(5)
		defer ekuma.SetMaxValueSliceLenForTest(prev)

		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "collectors", assertRangeError+`
			const obj = {a: 1, b: 2, c: 3, d: 4, e: 5, f: 6};
			assertRangeError("plain values", () => Object.values(obj));
			assertRangeError("plain keys", () => Object.keys(obj));
			delete obj.f;
			if (Object.values(obj).length !== 5) throw new Error("lost enumerable values");
			for (let i = 0; i < 6; i++) obj[Symbol()] = i;
			assertRangeError("symbols", () => Object.getOwnPropertySymbols(obj));
			assertRangeError("mixed keys", () => Object.getOwnPropertyNames(obj));
			assertRangeError("ownKeys", () => Reflect.ownKeys(obj));
			assertRangeError("match", () => "a".repeat(6).match(/a/g));
			assertRangeError("generic match", () => /a/g[Symbol.match]("aaaaaa"));

			const re = /a/;
			re.exec = () => ({0: "a", length: 7});
			assertRangeError("replace captures", () => "a".replace(re, "b"));

			let closed = 0;
			function* inputs() {
				try {
					for (let i = 0; i < 7; i++) yield i;
				} finally {
					closed++;
				}
			}
			assertRangeError("AggregateError", () => new AggregateError(inputs()));
			if (closed !== 1) throw new Error("AggregateError did not close input");

			let rejected = 0;
			for (const name of ["all", "allSettled", "any", "allKeyed", "allSettledKeyed"]) {
				Promise[name](name.endsWith("Keyed") ? obj : inputs()).catch(e => {
					if (e instanceof RangeError) rejected++;
				});
			}
			if (closed !== 4) throw new Error("promise combinators did not close inputs");

			let opened = 0, returned = 0;
			const item = {
				[Symbol.iterator]() {
					opened++;
					return {next() {}, return() { returned++; return {}; }};
				}
			};
			function* rows() {
				try {
					for (let i = 0; i < 7; i++) yield item;
				} finally {
					closed++;
				}
			}
			assertRangeError("zip", () => Iterator.zip(rows()));
			if (closed !== 5 || returned !== opened) throw new Error("zip left iterators open");
			assertRangeError("zipKeyed", () => Iterator.zipKeyed({
				a: item, b: item, c: item, d: item, e: item, f: item
			}));
			if (returned !== opened) throw new Error("zipKeyed left iterators open");
		`); err != nil {
			t.Errorf("collector script failed: %v", err)
			return
		}
		if _, err := runScript(ctx, &vm, "rejections", `
			if (rejected !== 5) throw new Error("expected 5 RangeError rejections, got " + rejected);
		`); err != nil {
			t.Errorf("promise rejection check failed: %v", err)
		}
	})
}

func TestCooperativeCancellationGaps(t *testing.T) {
	ctx := t.Context()

	t.Run("FunctionToStringLargeSymbolAccessor", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup", `
			const sym = Symbol("1" + " + 1".repeat(80000));
			class C {
				accessor [sym] = 1;
			}
			const desc = Object.getOwnPropertyDescriptor(C.prototype, sym);
			var getter = desc.get;
		`); err != nil {
			t.Fatal(err)
		}
		var runErr error
		polls, _ := ekuma.MeasureVMPoll(&vm, 2, func() {
			_, runErr = runScript(ctx, &vm, "toString", `Function.prototype.toString.call(getter);`)
		})
		if !errors.Is(runErr, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("err = %v (polls=%d), want ErrPollBudgetExceeded", runErr, polls)
		}
	})

	t.Run("HostWTF8InContextAPI", func(t *testing.T) {
		var vm ekuma.VM
		obj, err := runScript(ctx, &vm, "obj", `({})`)
		if err != nil {
			t.Fatal(err)
		}
		// Non-ASCII UTF-8 string (> 64 KiB) forces wtf8.FromValidUTF8 scanning.
		largeKey := strings.Repeat("あ", 40000)
		var setErr error
		polls, _ := ekuma.MeasureVMPoll(&vm, 1, func() {
			setErr = obj.Set(ctx, largeKey, 1)
		})
		if !errors.Is(setErr, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("obj.Set err = %v (polls=%d), want ErrPollBudgetExceeded", setErr, polls)
		}
	})

	t.Run("ObjectOfPolledLargeMap", func(t *testing.T) {
		var vm ekuma.VM
		obj, err := runScript(ctx, &vm, "obj", `({})`)
		if err != nil {
			t.Fatal(err)
		}
		bigMap := make(map[string]any, 70000)
		for i := range 70000 {
			bigMap[strconv.Itoa(i)] = i
		}
		var setErr error
		polls, _ := ekuma.MeasureVMPoll(&vm, 2, func() {
			setErr = obj.Set(ctx, "m", bigMap)
		})
		if !errors.Is(setErr, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("obj.Set(bigMap) err = %v (polls=%d), want ErrPollBudgetExceeded", setErr, polls)
		}
	})

	t.Run("IteratorWindowsPolled", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup", `
			const arr = new Array(70000).fill(1);
			var win = arr.values().windows(66000);
			win.next();
		`); err != nil {
			t.Fatal(err)
		}
		var runErr error
		polls, _ := ekuma.MeasureVMPoll(&vm, 1, func() {
			_, runErr = runScript(ctx, &vm, "step", `win.next();`)
		})
		if !errors.Is(runErr, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("win.next() err = %v (polls=%d), want ErrPollBudgetExceeded", runErr, polls)
		}
	})

	t.Run("ArrayBufferSliceToImmutablePolled", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "setup", `
			var ab = new ArrayBuffer(4 << 20);
		`); err != nil {
			t.Fatal(err)
		}
		var runErr error
		polls, _ := ekuma.MeasureVMPoll(&vm, 2, func() {
			_, runErr = runScript(ctx, &vm, "slice", `ab.sliceToImmutable();`)
		})
		if !errors.Is(runErr, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("sliceToImmutable err = %v (polls=%d), want ErrPollBudgetExceeded", runErr, polls)
		}
	})
}

func TestCollectionLimit(t *testing.T) {
	prev := ekuma.SetMaxValueSliceLenForTest(8)
	defer ekuma.SetMaxValueSliceLenForTest(prev)
	var vm ekuma.VM
	if _, err := runScript(t.Context(), &vm, "collection limit", `
		const m = new Map(), s = new Set();
		for (let i = 0; i < 8; i++) {
			m.set(i, i);
			s.add(i);
		}
		function overflow(fn) {
			try { fn(); } catch (e) {
				if (e instanceof RangeError) return;
				throw e;
			}
			throw new Error("expected RangeError");
		}
		overflow(() => m.set(8, 8));
		overflow(() => s.add({}));
		m.set(0, 42);
		s.add(0);
		if (m.size !== 8 || m.has(8) || m.get(0) !== 42 || s.size !== 8)
			throw new Error("failed insertion changed a full collection");
		m.delete(1);
		m.set(8, 8);
		if (!m.has(8)) throw new Error("could not reuse deleted entry");
	`); err != nil {
		t.Error(err)
	}
}

func TestCollectionIteratorReservation(t *testing.T) {
	for _, name := range []string{"Map", "Set"} {
		t.Run(name, func(t *testing.T) {
			var vm ekuma.VM
			if _, err := runScript(t.Context(), &vm, "array", `
				const a = new Array(131072).fill(1);
				a[Symbol.iterator] = function*() {
					for (let i = 0; i < 65536; i++) yield `+name+` === Map ? [i, i] : i;
				};
			`); err != nil {
				t.Fatal(err)
			}
			prev := ekuma.SetMaxValueSliceLenForTest(65536)
			defer ekuma.SetMaxValueSliceLenForTest(prev)
			src := "if (new " + name + "(a).size !== 65536) throw new Error('wrong size')"
			if _, err := runScript(t.Context(), &vm, "early stop", src); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
			defer cancel()
			start := time.Now()
			_, err := runScript(ctx, &vm, "cancel", "for (;;) { "+src+" }")
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("got %v, want deadline exceeded", err)
			}
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Errorf("cancellation took %v", elapsed)
			}
		})
	}
}

func TestJSONReviverDepth(t *testing.T) {
	var vm ekuma.VM
	_, err := runScript(t.Context(), &vm, "reviver", `
		const deep = "[".repeat(10001);
		// The depth check should precede scanning the missing value, with or without a reviver.
		try {
			JSON.parse(deep, (k,v) => v);
			throw new Error("reviver depth was not checked");
		} catch(e) { if (!(e instanceof RangeError)) throw e; }
		try {
			JSON.parse(deep + "0" + "]".repeat(deep.length));
			throw new Error("parse depth without reviver was not checked");
		} catch(e) { if (!(e instanceof RangeError)) throw e; }
		const ok = "[".repeat(1000) + "0" + "]".repeat(1000);
		if (!Array.isArray(JSON.parse(ok))) throw new Error("nested parse within maxDepth failed");
	`)
	if err != nil {
		t.Error(err)
	}
}

func TestStackMessageSurrogates(t *testing.T) {
	var vm ekuma.VM
	v, err := runScript(t.Context(), &vm, "stack", `new Error("\uD800").stack.charCodeAt(7)`)
	if err != nil {
		t.Fatal(err)
	}
	if v.Int() != 0xd800 {
		t.Errorf("stack message starts with %x, want d800", v.Int())
	}
}

func TestRegExpLiteralOversizedEarlyError(t *testing.T) {
	src := "if (false) /" + strings.Repeat(`\p{RGI_Emoji}`, 200) + "/v;"
	var vm ekuma.VM
	ctx := t.Context()

	if _, err := vm.ParseScript(ctx, "oversized.js", src); err == nil {
		t.Error("ParseScript accepted oversized RegExp literal, want *ekuma.SyntaxError")
	} else if _, ok := errors.AsType[*ekuma.SyntaxError](err); !ok {
		t.Errorf("ParseScript error = %T (%v), want *ekuma.SyntaxError", err, err)
	}

	if _, err := vm.ParseModule(ctx, "oversized.mjs", src); err == nil {
		t.Error("ParseModule accepted oversized RegExp literal, want *ekuma.SyntaxError")
	} else if _, ok := errors.AsType[*ekuma.SyntaxError](err); !ok {
		t.Errorf("ParseModule error = %T (%v), want *ekuma.SyntaxError", err, err)
	}

	if _, err := ekuma.ParseUnboundScript(ctx, "oversized-unbound.js", src); err == nil {
		t.Error("ParseUnboundScript accepted oversized RegExp literal, want *ekuma.SyntaxError")
	} else if _, ok := errors.AsType[*ekuma.SyntaxError](err); !ok {
		t.Errorf("ParseUnboundScript error = %T (%v), want *ekuma.SyntaxError", err, err)
	}
}

func TestCreateListFromArrayLikeIndexZeroBeforeLimit(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()
	other := vm.NewRealm()
	if err := vm.Global().Set(ctx, "other", other.Global()); err != nil {
		t.Fatal(err)
	}

	_, err := runScript(ctx, &vm, "create_list_order.js", `
		"use strict";

		function assertThrows(name, errCtor, fn) {
			let caught = null;
			try {
				fn();
			} catch (e) {
				caught = e;
			}
			if (!(caught instanceof errCtor)) {
				throw new Error(name + ": expected " + errCtor.name + ", got " + caught);
			}
		}

		function id() { return arguments.length; }
		class Ctor { constructor() {} }

		function tailApply(fn, argList) {
			return fn.apply(null, argList);
		}
		function tailReflectApply(fn, argList) {
			return Reflect.apply(fn, null, argList);
		}
		function tailCrossApply(fn, argList) {
			return other.Function.prototype.apply.call(fn, null, argList);
		}
		function tailCrossReflectApply(fn, argList) {
			return other.Reflect.apply(fn, null, argList);
		}

		function checkAll(label, makeList, errCtor) {
			assertThrows(label + " Function.prototype.apply", errCtor, () => id.apply(null, makeList()));
			assertThrows(label + " Reflect.apply", errCtor, () => Reflect.apply(id, null, makeList()));
			assertThrows(label + " Reflect.construct", errCtor, () => Reflect.construct(Ctor, makeList()));
			assertThrows(label + " tail Function.prototype.apply", errCtor, () => tailApply(id, makeList()));
			assertThrows(label + " tail Reflect.apply", errCtor, () => tailReflectApply(id, makeList()));
			assertThrows(label + " cross-realm tail Function.prototype.apply", errCtor, () => tailCrossApply(id, makeList()));
			assertThrows(label + " cross-realm tail Reflect.apply", errCtor, () => tailCrossReflectApply(id, makeList()));
		}

		// 1. Plain array-like objects with length > MaxCallArgs and throwing getter at 0.
		for (const len of [(1 << 24) + 1, 2 ** 40]) {
			checkAll("array-like len=" + len, () => ({
				length: len,
				get 0() { throw new TypeError("getter 0"); },
			}), TypeError);
		}

		// 2. Sparse Array with length > MaxCallArgs and own throwing getter at 0.
		checkAll("array own getter 0", () => {
			const a = new Array((1 << 24) + 1);
			Object.defineProperty(a, 0, {
				get() { throw new TypeError("own getter 0"); },
				configurable: true,
			});
			return a;
		}, TypeError);

		// 3. Sparse Array with length > MaxCallArgs and throwing getter on Array.prototype[0].
		Object.defineProperty(Array.prototype, 0, {
			get() { throw new TypeError("proto getter 0"); },
			configurable: true,
		});
		try {
			checkAll("Array.prototype[0] getter", () => new Array((1 << 24) + 1), TypeError);
		} finally {
			delete Array.prototype[0];
		}

		// Cross-realm RangeError prototype for unmodified holey array > MaxCallArgs.
		const bigHoley = new Array((1 << 24) + 1);
		assertThrows("cross-realm tail apply RangeError", other.RangeError, () => tailCrossApply(id, bigHoley));
		assertThrows("cross-realm tail Reflect.apply RangeError", other.RangeError, () => tailCrossReflectApply(id, bigHoley));
	`)
	if err != nil {
		t.Error(err)
	}
}

func TestProxyOwnKeysElementZeroBeforeSliceLimit(t *testing.T) {
	ctx := t.Context()

	t.Run("GetterAndTypeErrorBeforeLimit", func(t *testing.T) {
		var vm ekuma.VM
		_, err := runScript(ctx, &vm, "proxy_ownkeys_order.js", `
			"use strict";

			function assertThrows(name, errCtor, fn) {
				let caught = null;
				try {
					fn();
				} catch (e) {
					caught = e;
				}
				if (!(caught instanceof errCtor)) {
					throw new Error(name + ": expected " + errCtor.name + ", got " + caught);
				}
			}

			for (const len of [2 ** 27, 2 ** 32]) {
				const pGetter = new Proxy({}, {
					ownKeys() {
						return {
							length: len,
							get 0() { throw new URIError("trap0"); },
						};
					},
				});
				assertThrows("getter len=" + len + " Reflect.ownKeys", URIError, () => Reflect.ownKeys(pGetter));
				assertThrows("getter len=" + len + " Object.keys", URIError, () => Object.keys(pGetter));

				const pNum = new Proxy({}, {
					ownKeys() {
						return { length: len, 0: 123 };
					},
				});
				assertThrows("number len=" + len, TypeError, () => Reflect.ownKeys(pNum));

				const pEmpty = new Proxy({}, {
					ownKeys() {
						return { length: len };
					},
				});
				assertThrows("empty len=" + len, TypeError, () => Reflect.ownKeys(pEmpty));
			}
		`)
		if err != nil {
			t.Error(err)
		}
	})

	t.Run("SmallSliceLimitReadsPrecedingIndices", func(t *testing.T) {
		prev := ekuma.SetMaxValueSliceLenForTest(3)
		defer ekuma.SetMaxValueSliceLenForTest(prev)

		var vm ekuma.VM
		v, err := runScript(ctx, &vm, "proxy_ownkeys_small_limit.js", `
			"use strict";
			const seen = [];
			const p = new Proxy({}, {
				ownKeys() {
					return {
						length: 5,
						get 0() { seen.push(0); return "a"; },
						get 1() { seen.push(1); return "b"; },
						get 2() { seen.push(2); return "c"; },
						get 3() { seen.push(3); return "d"; },
						get 4() { seen.push(4); return "e"; },
					};
				},
			});
			let caught = null;
			try {
				Reflect.ownKeys(p);
			} catch (e) {
				caught = e;
			}
			if (!(caught instanceof RangeError)) {
				throw new Error("expected RangeError, got " + caught);
			}
			seen.join(",");
		`)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := v.String(), "0,1,2,3"; got != want {
			t.Errorf("seen indices = %q, want %q", got, want)
		}
	})
}

func TestIntlLocaleGetHourCyclesRGOverride(t *testing.T) {
	var vm ekuma.VM
	_, err := runScript(t.Context(), &vm, "intl_locale_hour_cycles.js", `
		"use strict";
		const cases = [
			["en-US-u-rg-aqzzzz", "h23"],
			["ar-EG-u-rg-aqzzzz", "h23"],
			["en-001", "h12"],
			["en-GB-u-rg-001zzzz", "h12"],
			["en-US-u-rg-gbzzzz", "h23"],
			["en-GB-u-rg-uszzzz", "h12"],
			["en-US-u-rg-xzzzzz", "h12"],
			["en-US-u-rg-zzzzzz", "h12"],
		];
		for (const [tag, want] of cases) {
			const got = new Intl.Locale(tag).getHourCycles().join(",");
			if (got !== want) {
				throw new Error(tag + ": got " + got + ", want " + want);
			}
		}
	`)
	if err != nil {
		t.Error(err)
	}
}

func TestGoStringDetachedFromVM(t *testing.T) {
	ctx := t.Context()
	waitVMCollected := func(t *testing.T, wp weak.Pointer[ekuma.VM], label string) {
		t.Helper()
		for range 30 {
			runtime.GC()
			if wp.Value() == nil {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Errorf("%s: dropped VM was not garbage-collected", label)
	}

	t.Run("ValueString", func(t *testing.T) {
		var held string
		var wp weak.Pointer[ekuma.VM]
		func() {
			vm := new(ekuma.VM)
			wp = weak.Make(vm)
			// 32-byte ASCII string allocated via inline asciiText32.
			v, err := runScript(ctx, vm, "str.js", `("a".repeat(16) + "b".repeat(16))`)
			if err != nil {
				t.Fatal(err)
			}
			held = v.String()
		}()
		waitVMCollected(t, wp, "Value.String()")
		if len(held) != 32 {
			t.Errorf("len(held) = %d, want 32", len(held))
		}
		runtime.KeepAlive(held)
	})

	t.Run("ErrorString", func(t *testing.T) {
		var heldStack, heldMsg string
		var wp weak.Pointer[ekuma.VM]
		func() {
			vm := new(ekuma.VM)
			wp = weak.Make(vm)
			_, err1 := runScript(ctx, vm, "err1.js", `throw { stack: "x".repeat(16) + "y".repeat(16) };`)
			if err1 == nil {
				t.Fatal("expected error from err1.js")
			}
			heldStack = err1.Error()

			_, err2 := runScript(ctx, vm, "err2.js", `throw new Error("m".repeat(16) + "n".repeat(16));`)
			if err2 == nil {
				t.Fatal("expected error from err2.js")
			}
			heldMsg = err2.Error()
		}()
		waitVMCollected(t, wp, "ScriptError.Error()")
		if len(heldStack) != 32 {
			t.Errorf("len(heldStack) = %d, want 32", len(heldStack))
		}
		if len(heldMsg) == 0 {
			t.Error("heldMsg is empty")
		}
		runtime.KeepAlive(heldStack)
		runtime.KeepAlive(heldMsg)
	})

	t.Run("ModuleRequest", func(t *testing.T) {
		var heldSpec, heldKey, heldVal string
		var wp weak.Pointer[ekuma.VM]
		func() {
			vm := new(ekuma.VM)
			wp = weak.Make(vm)
			vm.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
				heldSpec = req.Specifier
				for k, v := range req.Attributes {
					heldKey, heldVal = k, v
				}
				return vm.NewSyntheticModule(req.Specifier, nil), nil
			})
			// Dynamic import with 32-byte ASCII specifier and attribute value.
			if _, err := runScript(ctx, vm, "main.js", `
				const spec = "mod_" + "a".repeat(28);
				const val = "val_" + "v".repeat(28);
				import(spec, { with: { type: val } }).catch(() => {});
			`); err != nil {
				t.Fatal(err)
			}
		}()
		waitVMCollected(t, wp, "ModuleRequest")
		if len(heldSpec) != 32 || heldKey != "type" || len(heldVal) != 32 {
			t.Errorf("held = (len %d, %q, len %d), want (32, \"type\", 32)", len(heldSpec), heldKey, len(heldVal))
		}
		runtime.KeepAlive(heldSpec)
		runtime.KeepAlive(heldKey)
		runtime.KeepAlive(heldVal)
	})
}

func TestSparseArrayDroppedRealmCollected(t *testing.T) {
	var vm ekuma.VM
	ctx := t.Context()

	var weakBuf weak.Pointer[byte]
	func() {
		r := vm.NewRealm()
		buf := make([]byte, 1<<20)
		weakBuf = weak.Make(&buf[0])
		if err := r.Global().Set(ctx, "buf", r.NewArrayBuffer(buf)); err != nil {
			t.Fatal(err)
		}
		if _, err := runScriptInRealm(ctx, r, "sparse_realm.js", `
			const a = [];
			a[100000] = 1;
			a[200000] = 2;
			a.indexOf(2);
		`); err != nil {
			t.Fatal(err)
		}
	}()

	for range 20 {
		runtime.GC()
		if weakBuf.Value() == nil {
			break
		}
	}
	if weakBuf.Value() != nil {
		t.Error("dropped Realm with sparse array is still retained by Space.sparseIndices")
	}
	runtime.KeepAlive(&vm)
}

func TestPropCacheDoesNotRetainForeignRealms(t *testing.T) {
	const numRealms = 8

	assertNoRetained := func(t *testing.T, weaks []weak.Pointer[byte]) {
		t.Helper()
		var alive int
		for range 30 {
			runtime.GC()
			alive = 0
			for _, w := range weaks {
				if w.Value() != nil {
					alive++
				}
			}
			if alive == 0 {
				break
			}
		}
		if alive != 0 {
			t.Errorf("PropCache retained %d of %d dropped foreign realms, want 0", alive, len(weaks))
		}
	}

	t.Run("DirectForeignObject", func(t *testing.T) {
		var vm ekuma.VM
		ctx := t.Context()

		if _, err := runScript(ctx, &vm, "setup.js", `
			function read(o) { return o.x; }
			function write(o, v) { o.x = v; }
			function absent(o) { return o.missing; }
		`); err != nil {
			t.Fatal(err)
		}
		readFn, err := vm.Global().Get(ctx, "read")
		if err != nil {
			t.Fatal(err)
		}
		writeFn, err := vm.Global().Get(ctx, "write")
		if err != nil {
			t.Fatal(err)
		}
		absentFn, err := vm.Global().Get(ctx, "absent")
		if err != nil {
			t.Fatal(err)
		}

		weaks := make([]weak.Pointer[byte], numRealms)
		func() {
			for i := range numRealms {
				r := vm.NewRealm()
				buf := make([]byte, 64<<10)
				weaks[i] = weak.Make(&buf[0])
				if err := r.Global().Set(ctx, "sentinel", r.NewArrayBuffer(buf)); err != nil {
					t.Fatal(err)
				}
				obj, err := runScriptInRealm(ctx, r, "obj.js", `({ x: 42 })`)
				if err != nil {
					t.Fatal(err)
				}
				got, err := readFn.Invoke(ctx, obj)
				if err != nil || got.Int() != 42 {
					t.Fatalf("read(realm %d) = (%v, %v), want (42, nil)", i, got, err)
				}
				if _, err := writeFn.Invoke(ctx, obj, 99); err != nil {
					t.Fatalf("write(realm %d): %v", i, err)
				}
				if _, err := absentFn.Invoke(ctx, obj); err != nil {
					t.Fatalf("absent(realm %d): %v", i, err)
				}
			}
		}()

		assertNoRetained(t, weaks)
		runtime.KeepAlive(&vm)
		runtime.KeepAlive(readFn)
		runtime.KeepAlive(writeFn)
		runtime.KeepAlive(absentFn)
	})

	t.Run("ForeignPrototype", func(t *testing.T) {
		var vm ekuma.VM
		ctx := t.Context()

		if _, err := runScript(ctx, &vm, "setup.js", `
			function makeDerived(proto) {
				var o = Object.create(proto);
				o.x = 42;
				return o;
			}
			function readOwn(o) { return o.x; }
			function addProp(o, v) { o.y = v; }
			function writeOwn(o, v) { o.x = v; }
			function absent(o) { return o.missing; }
		`); err != nil {
			t.Fatal(err)
		}
		makeDerivedFn, err := vm.Global().Get(ctx, "makeDerived")
		if err != nil {
			t.Fatal(err)
		}
		readOwnFn, err := vm.Global().Get(ctx, "readOwn")
		if err != nil {
			t.Fatal(err)
		}
		addPropFn, err := vm.Global().Get(ctx, "addProp")
		if err != nil {
			t.Fatal(err)
		}
		writeOwnFn, err := vm.Global().Get(ctx, "writeOwn")
		if err != nil {
			t.Fatal(err)
		}
		absentFn, err := vm.Global().Get(ctx, "absent")
		if err != nil {
			t.Fatal(err)
		}

		weaks := make([]weak.Pointer[byte], numRealms)
		func() {
			for i := range numRealms {
				r := vm.NewRealm()
				buf := make([]byte, 64<<10)
				weaks[i] = weak.Make(&buf[0])
				if err := r.Global().Set(ctx, "sentinel", r.NewArrayBuffer(buf)); err != nil {
					t.Fatal(err)
				}
				foreignObj, err := runScriptInRealm(ctx, r, "proto.js", `({ p: 1 })`)
				if err != nil {
					t.Fatal(err)
				}
				derived, err := makeDerivedFn.Invoke(ctx, foreignObj)
				if err != nil {
					t.Fatalf("makeDerived(realm %d): %v", i, err)
				}
				got, err := readOwnFn.Invoke(ctx, derived)
				if err != nil || got.Int() != 42 {
					t.Fatalf("readOwn(realm %d) = (%v, %v), want (42, nil)", i, got, err)
				}
				if _, err := addPropFn.Invoke(ctx, derived, 7); err != nil {
					t.Fatalf("addProp(realm %d): %v", i, err)
				}
				if _, err := writeOwnFn.Invoke(ctx, derived, 99); err != nil {
					t.Fatalf("writeOwn(realm %d): %v", i, err)
				}
				if _, err := absentFn.Invoke(ctx, derived); err != nil {
					t.Fatalf("absent(realm %d): %v", i, err)
				}
			}
		}()

		assertNoRetained(t, weaks)
		runtime.KeepAlive(&vm)
		runtime.KeepAlive(makeDerivedFn)
		runtime.KeepAlive(readOwnFn)
		runtime.KeepAlive(addPropFn)
		runtime.KeepAlive(writeOwnFn)
		runtime.KeepAlive(absentFn)
	})
}

func TestTypedArraySortOrderingAndCounting(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	_, err := runScript(ctx, &vm, "typedarray_sort.js", `
		function assertEq(a, b, msg) {
			if (!Object.is(a, b)) {
				throw new Error(msg + ": got " + String(a) + ", want " + String(b));
			}
		}

		// Float16Array edge cases: -Inf, negative finite, negative subnormal, -0, +0,
		// positive subnormal, positive finite, +Inf, multiple NaN payloads.
		function testFloat16(shared, padCount) {
			const n = 11 + padCount;
			const buf = shared ? new SharedArrayBuffer(n * 2) : new ArrayBuffer(n * 2);
			const f16 = new Float16Array(buf);
			const u16 = new Uint16Array(buf);
			u16[0] = 0x7E01; // +NaN payload 1
			u16[1] = 0x7C00; // +Inf
			u16[2] = 0x0000; // +0
			u16[3] = 0x8000; // -0
			u16[4] = 0xFC00; // -Inf
			u16[5] = 0xFE02; // -NaN payload 2
			u16[6] = 0x0001; // smallest positive subnormal
			u16[7] = 0x8001; // largest negative subnormal (-min subnormal)
			u16[8] = 0x3C00; // +1.0
			u16[9] = 0xBC00; // -1.0
			u16[10] = 0x7FFF; // +NaN payload 3
			for (let i = 11; i < n; i++) {
				u16[i] = 0x3C00; // +1.0 padding
			}

			const sortedCopy = f16.toSorted();
			f16.sort();

			for (const arr of [f16, sortedCopy]) {
				assertEq(arr[0], -Infinity, "f16[0]");
				assertEq(arr[1], -1, "f16[1]");
				assertEq(arr[2] < 0 && arr[2] > -1, true, "f16[2] neg subnormal");
				assertEq(arr[3], -0, "f16[3] -0");
				assertEq(arr[4], +0, "f16[4] +0");
				assertEq(arr[5] > 0 && arr[5] < 1, true, "f16[5] pos subnormal");
				assertEq(arr[6], 1, "f16[6] 1");
				assertEq(arr[6 + padCount], 1, "f16[6+pad] 1");
				assertEq(arr[7 + padCount], Infinity, "f16[+Inf]");
				assertEq(Number.isNaN(arr[8 + padCount]), true, "f16[NaN 1]");
				assertEq(Number.isNaN(arr[9 + padCount]), true, "f16[NaN 2]");
				assertEq(Number.isNaN(arr[10 + padCount]), true, "f16[NaN 3]");
			}
		}
		testFloat16(false, 0);
		testFloat16(true, 0);
		testFloat16(false, 5000);
		testFloat16(true, 5000);

		// Float32Array edge cases (no float64 widening, -0 before +0, NaNs last).
		function testFloat32(shared) {
			const buf = shared ? new SharedArrayBuffer(9 * 4) : new ArrayBuffer(9 * 4);
			const f32 = new Float32Array(buf);
			const u32 = new Uint32Array(buf);
			u32[0] = 0x7FC00001; // +NaN
			u32[1] = 0x00000000; // +0
			u32[2] = 0x80000000; // -0
			u32[3] = 0xFF800000; // -Inf
			u32[4] = 0x7F800000; // +Inf
			u32[5] = 0xFFC00002; // -NaN
			u32[6] = 0x00000001; // +min subnormal
			u32[7] = 0x80000001; // -min subnormal
			u32[8] = 0x3F800000; // +1.0

			const copy = f32.toSorted();
			f32.sort();
			for (const arr of [f32, copy]) {
				assertEq(arr[0], -Infinity, "f32[0]");
				assertEq(arr[1] < 0 && arr[1] > -1, true, "f32[1] neg subnormal");
				assertEq(arr[2], -0, "f32[2] -0");
				assertEq(arr[3], +0, "f32[3] +0");
				assertEq(arr[4] > 0 && arr[4] < 1, true, "f32[4] pos subnormal");
				assertEq(arr[5], 1, "f32[5] 1");
				assertEq(arr[6], Infinity, "f32[6] +Inf");
				assertEq(Number.isNaN(arr[7]), true, "f32[7] NaN");
				assertEq(Number.isNaN(arr[8]), true, "f32[8] NaN");
			}
		}
		testFloat32(false);
		testFloat32(true);

		// Int16Array counting sort path (>= 4096) and small path.
		for (const shared of [false, true]) {
			for (const pad of [0, 5000]) {
				const n = 5 + pad;
				const buf = shared ? new SharedArrayBuffer(n * 2) : new ArrayBuffer(n * 2);
				const i16 = new Int16Array(buf);
				i16[0] = 32767;
				i16[1] = -32768;
				i16[2] = 0;
				i16[3] = -1;
				i16[4] = 1;
				for (let k = 5; k < n; k++) {
					i16[k] = 0;
				}
				const copy = i16.toSorted();
				i16.sort();
				for (const arr of [i16, copy]) {
					assertEq(arr[0], -32768, "i16[0]");
					assertEq(arr[1], -1, "i16[1]");
					assertEq(arr[2], 0, "i16[2]");
					assertEq(arr[2 + pad], 0, "i16[2+pad]");
					assertEq(arr[3 + pad], 1, "i16[3+pad]");
					assertEq(arr[4 + pad], 32767, "i16[4+pad]");
				}
			}
		}
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestRegExpNamedGroupManyParensNoPrealloc(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	_, err := runScript(ctx, &vm, "regexp_prealloc.js", `
		const tail = "(".repeat(200000);
		let err1 = null;
		try {
			new RegExp("(?<a>)" + tail);
		} catch (e) {
			err1 = e;
		}
		if (!(err1 instanceof SyntaxError)) {
			throw new Error("new RegExp expected SyntaxError, got " + err1);
		}
		let err2 = null;
		try {
			eval("/(?<a>)" + tail + "/");
		} catch (e) {
			err2 = e;
		}
		if (!(err2 instanceof SyntaxError)) {
			throw new Error("eval literal expected SyntaxError, got " + err2);
		}
		const re = /(?<a>x)(y)/;
		const m = re.exec("xy");
		if (!m || m.groups.a !== "x" || m[2] !== "y") {
			throw new Error("valid named+unnamed group failed");
		}
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestCollatorNumericBeforeNonNdZeros(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	_, err := runScript(ctx, &vm, "collator_numeric.js", `
		const decimals = ["0", "00", "1", "100", "\u0660"];
		const nonNdZeros = ["\u3007", "\u24EA", "\u24FF", "\u2070", "\u2080", "\u2189"];

		for (const loc of ["en", "ja", "cs-u-co-search"]) {
			const c = new Intl.Collator(loc, { numeric: true });
			for (const d of decimals) {
				if (!(c.compare("$", d) < 0)) {
					throw new Error(loc + ": expected '$' < " + JSON.stringify(d));
				}
				for (const z of nonNdZeros) {
					if (!(c.compare(d, z) < 0)) {
						throw new Error(loc + ": expected " + JSON.stringify(d) + " < " + JSON.stringify(z));
					}
				}
			}
		}
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestAutoAccessorStackTraceLineNumber(t *testing.T) {
	ctx := t.Context()
	var vm ekuma.VM

	_, err := runScript(ctx, &vm, "autoaccessor_pc.js", `
		function makeGetter(o) {
			class C {
				get [o.k]() { return 1; }
			}
			return C;
		}
		function makeAccessor(o) {
			class C {
				accessor [o.k] = 1;
			}
			return C;
		}
		const good = { k: "x" };
		const bad = { get k() { throw new RangeError("bad key"); } };

		function lineOf(fn, arg) {
			try {
				fn(arg);
			} catch (e) {
				const m = /:(\d+):/.exec(String(e.stack));
				return m ? Number(m[1]) : -1;
			}
			return -1;
		}

		const getterCold = lineOf(makeGetter, bad);
		const accessorCold = lineOf(makeAccessor, bad);
		for (let i = 0; i < 200; i++) {
			makeGetter(good);
			makeAccessor(good);
		}
		const getterWarm = lineOf(makeGetter, bad);
		const accessorWarm = lineOf(makeAccessor, bad);

		if (getterCold <= 0 || getterCold !== getterWarm) {
			throw new Error("getter line mismatch: cold=" + getterCold + " warm=" + getterWarm);
		}
		if (accessorCold <= 0 || accessorCold !== accessorWarm) {
			throw new Error("accessor line mismatch: cold=" + accessorCold + " warm=" + accessorWarm);
		}
	`)
	if err != nil {
		t.Fatal(err)
	}
}
