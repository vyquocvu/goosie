// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hajimehoshi/ekuma"
)

func TestRunOpValueErrorUnderOuterCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var vm ekuma.VM
		sym, err := runScript(t.Context(), &vm, "sym.js", `Symbol("s")`)
		if err != nil {
			t.Fatal(err)
		}
		obj, err := runScript(t.Context(), &vm, "obj.js", `({})`)
		if err != nil {
			t.Fatal(err)
		}

		outerCause := errors.New("outer done")
		outerCtx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)

		var symErr, objErr error
		trigger := vm.FuncOf("trigger", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			cancel(outerCause)
			synctest.Wait()
			_, symErr = sym.Get(context.Background(), "x")
			_, objErr = obj.Invoke(context.Background())
			return nil, nil
		})

		_, err = trigger.Invoke(outerCtx)
		if !errors.Is(err, outerCause) {
			t.Errorf("outer Invoke err = %v, want %v", err, outerCause)
		}
		var ve *ekuma.ValueError
		if !errors.As(symErr, &ve) || ve.Type != ekuma.TypeSymbol {
			t.Errorf("sym.Get err = %v, want *ValueError with TypeSymbol", symErr)
		}
		ve = nil
		if !errors.As(objErr, &ve) || ve.Type != ekuma.TypeObject {
			t.Errorf("obj.Invoke err = %v, want *ValueError with TypeObject", objErr)
		}
	})
}

func TestArrayBufferNonNilBytes(t *testing.T) {
	var vm ekuma.VM
	for _, tc := range []struct {
		name string
		buf  ekuma.Value
	}{
		{
			name: "VMNewArrayBufferNil",
			buf:  vm.NewArrayBuffer(nil),
		},
		{
			name: "RealmNewArrayBufferNil",
			buf:  vm.NewRealm().NewArrayBuffer(nil),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := ekuma.ArrayBufferBytes(tc.buf)
			if b == nil {
				t.Error("ArrayBufferBytes = nil, want non-nil empty slice")
			}
			if len(b) != 0 {
				t.Errorf("len(ArrayBufferBytes) = %d, want 0", len(b))
			}
		})
	}

	t.Run("SliceToImmutableEmpty", func(t *testing.T) {
		v, err := runScript(t.Context(), &vm, "ab.js", `new ArrayBuffer(4).sliceToImmutable(2, 2)`)
		if err != nil {
			t.Fatal(err)
		}
		b := ekuma.ArrayBufferBytes(v)
		if b == nil {
			t.Error("sliceToImmutable(2, 2) ArrayBufferBytes = nil, want non-nil empty slice")
		}
		if len(b) != 0 {
			t.Errorf("len(ArrayBufferBytes) = %d, want 0", len(b))
		}
	})
}

type nilHostError struct{}

func (*nilHostError) Error() string { panic("unexpected Error") }
func (*nilHostError) As(any) bool   { panic("unexpected As") }
func (*nilHostError) Unwrap() error { panic("unexpected Unwrap") }

// wrappedNilPathError wraps a nil *os.PathError without calling its Error method.
type wrappedNilPathError struct{}

func (wrappedNilPathError) Error() string { return "wrap: <nil>" }
func (wrappedNilPathError) Unwrap() error { return (*os.PathError)(nil) }

func TestTypedNilHostError(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name    string
		err     error
		message string
		wrapped bool
	}{
		{
			name:    "PathError",
			err:     (*os.PathError)(nil),
			message: "<nil>",
		},
		{
			name:    "As",
			err:     (*nilHostError)(nil),
			message: "<nil>",
		},
		{
			name:    "Wrapped",
			err:     wrappedNilPathError{},
			message: "wrap: <nil>",
			wrapped: true,
		},
		{
			name:    "Joined",
			err:     errors.Join(errors.New("first"), (*os.PathError)(nil)),
			message: "first\n<nil>",
			wrapped: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			check := func(method string, err error) {
				t.Helper()
				se, ok := errors.AsType[*ekuma.ScriptError](err)
				if !ok {
					t.Errorf("%s returned %T, want *ScriptError", method, err)
					return
				}
				if se.Unwrap() != tc.err {
					t.Errorf("%s lost the original error", method)
				}
				if got := toString(t, &vm, se.Value); got != "Error: "+tc.message {
					t.Errorf("%s threw %q, want %q", method, got, "Error: "+tc.message)
				}
			}
			f := vm.FuncOf("f", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				return nil, tc.err
			})
			_, err := f.Invoke(ctx)
			check("Invoke", err)

			vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
				return nil, tc.err
			})
			m, err := vm.ParseModule(ctx, "main", "import 'dep'")
			if err != nil {
				t.Fatal(err)
			}
			check("LoadRequestedModules", m.LoadRequestedModules(ctx))

			if tc.wrapped {
				p, r := vm.NewPromise()
				if err := r.Reject(ctx, tc.err); err != nil {
					t.Fatal(err)
				}
				_, reason := p.PromiseState()
				check("Reject", &ekuma.ScriptError{
					Value: reason,
				})
			}
		})
	}
}

func TestCallbackErrorMatch(t *testing.T) {
	var vm, other ekuma.VM
	local := vm.Global()
	foreign := other.Global()
	f := vm.FuncOf("fail", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		return foreign, errors.Join((*ekuma.ScriptError)(nil), asScriptError{}, &ekuma.ScriptError{
			Value: local,
		}, &ekuma.ScriptError{
			Value: foreign,
		})
	})
	_, err := f.Invoke(t.Context())
	if se, ok := errors.AsType[*ekuma.ScriptError](err); !ok || !se.Value.Equal(local) {
		t.Errorf("Invoke returned %v, want first exception", err)
	}
	dep := other.NewSyntheticModule("dep", nil)
	vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
		return dep, errors.Join((*ekuma.SyntaxError)(nil), &ekuma.SyntaxError{
			Message: "invalid",
		})
	})
	m, err := vm.ParseModule(t.Context(), "main", "import 'dep'")
	if err != nil {
		t.Fatal(err)
	}
	err = m.LoadRequestedModules(t.Context())
	se, ok := errors.AsType[*ekuma.ScriptError](err)
	if !ok {
		t.Fatalf("LoadRequestedModules returned %v", err)
	}
	ctor, err := vm.Global().Get(t.Context(), "SyntaxError")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := se.Value.InstanceOf(t.Context(), ctor); !ok || err != nil {
		t.Errorf("expected SyntaxError, got %v (%v)", se.Value, err)
	}
}

func TestForeignExceptionUnwindsOnlyCallee(t *testing.T) {
	var caller, callee ekuma.VM
	foreign := caller.Global()
	fail := callee.FuncOf("fail", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		return nil, errors.Join((*ekuma.ScriptError)(nil), asScriptError{
			se: &ekuma.ScriptError{
				Value: foreign,
			},
		})
	})
	f := caller.FuncOf("f", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		assertForeignPanic(t, recoverHostPanic(func() { fail.Invoke(ctx) }))
		return 42, nil
	})
	if v, err := f.Invoke(t.Context()); err != nil || v.Float() != 42 {
		t.Errorf("Invoke = %v, %v", v, err)
	}
	checkUnusable(t, func() { callee.Global() })
}

func TestJoinedForeignScriptError(t *testing.T) {
	var owner ekuma.VM
	joined := errors.Join((*ekuma.ScriptError)(nil), &ekuma.ScriptError{
		Value: owner.Global(),
	})
	var vm ekuma.VM
	vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
		return nil, joined
	})
	m, err := vm.ParseModule(t.Context(), "main", "import 'dep'")
	if err != nil {
		t.Fatal(err)
	}
	assertForeignPanic(t, recoverHostPanic(func() { m.LoadRequestedModules(t.Context()) }))
	checkUnusable(t, func() { vm.Global() })
	assertVMUsable(t, &owner)
}

func TestPromiseRejectForeignBeforeCancellation(t *testing.T) {
	var vm, other ekuma.VM
	_, r := vm.NewPromise()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	se := &ekuma.ScriptError{
		Value: other.Global(),
	}
	assertForeignPanic(t, recoverHostPanic(func() { r.Reject(ctx, se) }))
	assertVMUsable(t, &vm)
}

func TestPromiseRejectForeignScriptError(t *testing.T) {
	var owner, bad ekuma.VM
	foreign, unusable := owner.Global(), bad.Global()
	poisonVM(t, &bad)
	for _, tc := range []struct {
		name  string
		value ekuma.Value
		want  string
	}{
		{
			name:  "foreign",
			value: foreign,
			want:  "ekuma: value belongs to another VM: <object>",
		},
		{
			name:  "unusable",
			value: unusable,
			want:  "ekuma: VM is unusable",
		},
	} {
		for _, form := range []string{"direct", "joined"} {
			var reason error = &ekuma.ScriptError{
				Value: tc.value,
			}
			if form == "joined" {
				reason = errors.Join((*ekuma.ScriptError)(nil), reason)
			}
			for _, state := range []string{"pending", "settled"} {
				t.Run(tc.name+"/"+form+"/"+state, func(t *testing.T) {
					var vm ekuma.VM
					p, r := vm.NewPromise()
					if state == "settled" {
						if err := r.Resolve(t.Context(), 1); err != nil {
							t.Fatal(err)
						}
					}
					before, _ := p.PromiseState()
					if got := recoverHostPanic(func() { r.Reject(t.Context(), reason) }); got != tc.want {
						t.Errorf("idle Reject panic = %v, want %q", got, tc.want)
					}
					if after, _ := p.PromiseState(); after != before {
						t.Errorf("Reject changed promise state from %v to %v", before, after)
					}
					assertVMUsable(t, &vm)

					f := vm.FuncOf("reject", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
						return nil, r.Reject(ctx, reason)
					})
					if got := recoverHostPanic(func() { f.Invoke(t.Context()) }); got != tc.want {
						t.Errorf("nested Reject panic = %v, want %q", got, tc.want)
					}
					checkUnusable(t, func() { vm.Global() })
				})
			}
		}
	}
	assertVMUsable(t, &owner)
}

func TestContainerValidationOrder(t *testing.T) {
	var vm, other, bad ekuma.VM
	first, last := other.Global(), bad.Global()
	poisonVM(t, &bad)
	assertForeignPanic(t, recoverHostPanic(func() { vm.ValueOf([]any{first, last}) }))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := vm.Global().Set(ctx, "x", []any{first}); !errors.Is(err, context.Canceled) {
		t.Errorf("Set returned %v", err)
	}
	assertVMUsable(t, &other)
}

type callbackError func()

func (e callbackError) Error() string {
	e()
	return "host error"
}

type callbackSyntaxError func()

func (e callbackSyntaxError) Error() string { return "syntax error" }

func (e callbackSyntaxError) As(target any) bool {
	if p, ok := target.(**ekuma.SyntaxError); ok {
		e()
		*p = &ekuma.SyntaxError{}
		return true
	}
	return false
}

func TestHostErrorInterrupt(t *testing.T) {
	for _, method := range []string{"Func", "Loader", "LoaderSyntax"} {
		t.Run(method, func(t *testing.T) {
			var vm ekuma.VM
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			cause := errors.New("stop")
			stop := func() { cancel(cause) }
			data := []byte{0}
			if err := vm.Global().Set(ctx, "buf", vm.NewArrayBuffer(data)); err != nil {
				t.Fatal(err)
			}
			var src string
			if method == "Func" {
				fail := vm.FuncOf("fail", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					return nil, callbackError(stop)
				})
				if err := vm.Global().Set(ctx, "fail", fail); err != nil {
					t.Fatal(err)
				}
				src = `const bytes = new Uint8Array(buf); try { fail(); } catch { bytes[0] = 1; }`
			} else {
				vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
					if method == "LoaderSyntax" {
						return nil, callbackSyntaxError(stop)
					}
					return nil, callbackError(stop)
				})
				src = `const bytes = new Uint8Array(buf); import("dep"); bytes[0] = 1;`
			}
			if _, err := evalScript(ctx, &vm, src); !errors.Is(err, cause) {
				t.Errorf("evaluation returned %v, want %v", err, cause)
			}
			if data[0] != 0 {
				t.Error("JavaScript continued after cancellation in the host error")
			}
			checkUnusable(t, func() { vm.Global() })
		})
	}
}

type callbackWrapper func()

func (e callbackWrapper) Error() string { return "wrapper" }

func (e callbackWrapper) Unwrap() error {
	e()
	return nil
}

func TestPromiseRejectInterrupt(t *testing.T) {
	for _, state := range []string{"pending", "settled"} {
		for _, source := range []string{"outer", "nested"} {
			t.Run(state+"/"+source, func(t *testing.T) {
				var vm ekuma.VM
				p, r := vm.NewPromise()
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)
				if state == "settled" {
					if err := r.Resolve(ctx, 1); err != nil {
						t.Fatal(err)
					}
				}
				cause := errors.New("stop")
				var reason error = callbackError(func() { cancel(cause) })
				if source == "nested" {
					child, stop := context.WithCancelCause(ctx)
					stop(cause)
					reason = callbackWrapper(func() {
						if _, err := vm.Global().Get(child, "x"); !errors.Is(err, cause) {
							t.Errorf("nested Get returned %v, want %v", err, cause)
						}
					})
				}
				if err := r.Reject(ctx, reason); !errors.Is(err, cause) {
					t.Errorf("Reject returned %v, want %v", err, cause)
				}
				if st, _ := p.PromiseState(); st == ekuma.PromiseRejected {
					t.Error("interrupted rejection settled the promise")
				}
				checkUnusable(t, func() { vm.Global() })
			})
		}
	}
}

func TestOwnerlessReceiverDuringStop(t *testing.T) {
	var vm ekuma.VM
	obj := vm.Global()
	child, cancel := context.WithCancel(t.Context())
	cancel()
	f := vm.FuncOf("f", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		if _, err := obj.Get(child, "x"); !errors.Is(err, context.Canceled) {
			t.Fatalf("nested Get returned %v", err)
		}
		if _, err := obj.InstanceOf(ctx, ekuma.Undefined()); !errors.Is(err, context.Canceled) {
			t.Errorf("InstanceOf returned %v, want cancellation", err)
		}
		buf := vm.NewArrayBuffer(nil)
		vm.DetachArrayBuffer(vm.ValueOf(buf))
		vm.NewSyntheticModule("named", map[string]ekuma.Value{"x": obj})
		vm.NewDefaultExportSyntheticModule("default", obj)
		return nil, nil
	})
	if _, err := f.Invoke(t.Context()); !errors.Is(err, context.Canceled) {
		t.Errorf("Invoke returned %v, want cancellation", err)
	}
}

func TestOwnerlessReceiverInPureCallback(t *testing.T) {
	for _, operand := range []string{"key", "argument"} {
		t.Run(operand, func(t *testing.T) {
			var vm ekuma.VM
			obj := vm.Global()
			vm.SetClock(func() time.Time {
				if operand == "key" {
					ekuma.Undefined().GetWithValueKey(t.Context(), obj)
				} else {
					ekuma.Null().Invoke(t.Context(), nil, obj)
				}
				return time.Time{}
			})
			if p := recoverHostPanic(func() { evalScript(t.Context(), &vm, "Date.now()") }); p == nil {
				t.Error("reentry did not panic")
			}
			checkUnusable(t, func() { vm.Global() })
		})
	}
}

func TestForeignOwnerInPureCallback(t *testing.T) {
	var owner, other ekuma.VM
	obj := owner.Global()
	dep := owner.NewSyntheticModule("dep", nil)
	other.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
		return dep, nil
	})
	m, err := other.ParseModule(t.Context(), "main", "import 'dep'")
	if err != nil {
		t.Fatal(err)
	}
	owner.SetClock(func() time.Time {
		assertForeignPanic(t, recoverHostPanic(func() { other.ValueOf(obj) }))
		if p := recoverHostPanic(func() { m.LoadRequestedModules(t.Context()) }); p != "ekuma: module loader returned a Module of another VM" {
			t.Errorf("unexpected loader panic %v", p)
		}
		return time.Unix(0, 0)
	})
	run(t, &owner, "Date.now()")
	assertVMUsable(t, &owner)
	checkUnusable(t, func() { other.Global() })
}
