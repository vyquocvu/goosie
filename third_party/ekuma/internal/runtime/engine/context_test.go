// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine_test

import (
	"errors"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

func TestExecutionContextHostReentry(t *testing.T) {
	a, host := engine.NewExecutionContext(nil)
	builtin.Install(a)
	b := a.CreateRealm(builtin.Install)
	c := a.CreateRealm(builtin.Install)
	stop := errors.New("stop")

	for _, outcome := range []string{"return", "allocate", "throw", "iterator step", "interrupt"} {
		t.Run(outcome, func(t *testing.T) {
			var outer *engine.ExecutionContext
			var inner heap.Value
			c.Run(func() {
				probe := c.NewFunction("probe", func(cx *engine.ExecutionContext, _ heap.Value, args []heap.Value) heap.Value {
					if host.ActiveContext() != c || !a.IsEnteredRealm() {
						t.Error("expected running C and entered A during reentry")
					}
					switch outcome {
					case "allocate":
						return outer.NewArrayOf(nil)
					case "throw":
						outer.ThrowTypeError("from B")
					case "iterator step":
						defer func() {
							if host.ActiveContext() != c {
								t.Error("iterator step did not restore C on throw")
							}
						}()
						outer.IteratorStepValue(heap.Undefined, args[0])
					case "interrupt":
						cx.Interrupt(stop)
						cx.Poll()
					}
					return heap.Undefined
				})
				c.Define(c.GlobalObject().Object(), c.Intern("probe"), probe, heap.FlagsData)
				var err error
				inner, err = runScript(c, "C", "(function () { return probe(() => 0) ?? []; })")
				if err != nil {
					t.Fatal(err)
				}
			})

			var ctor *heap.Object
			b.Run(func() {
				ctor = engine.NewGoConstructor(b, "Bridge", func(cx *engine.ExecutionContext, _ heap.Value, _ []heap.Value) heap.Value {
					outer = cx
					defer func() {
						if host.ActiveContext() != b || !a.IsEnteredRealm() {
							t.Error("return from C did not restore running B and entered A")
						}
					}()
					v, err := cx.HostCall(inner, heap.Undefined, nil)
					if ex, ok := errors.AsType[*heap.Error](err); ok {
						cx.Throw(ex.Value)
					}
					if err != nil {
						t.Fatalf("unexpected error from C: %v", err)
					}
					return v
				})
			})
			v, err := a.HostConstruct(heap.ObjectValue(ctor), nil)
			switch outcome {
			case "return", "allocate":
				if err != nil {
					t.Fatal(err)
				}
				want := c
				if outcome == "allocate" {
					want = b
				}
				if a.ProtoOf(v.Object()) != want.Intrinsic(heap.IntrinsicArrayPrototype) {
					t.Error("array has the wrong prototype")
				}
			case "throw", "iterator step":
				ex, ok := errors.AsType[*heap.Error](err)
				if !ok {
					t.Fatalf("got %v, want a JavaScript throw", err)
				}
				if a.ProtoOf(ex.Value.Object()) != b.Intrinsic(heap.IntrinsicTypeErrorPrototype) {
					t.Error("B's context threw an error with the wrong prototype while C was running")
				}
			case "interrupt":
				if !errors.Is(err, stop) {
					t.Errorf("got %v, want an interruption carrying %v", err, stop)
				}
			}
			if host.ActiveContext() != a || a.IsEnteredRealm() {
				t.Error("outer host boundary did not restore A and clear the entered realm")
			}
		})
	}
	var unusablePanic any
	func() {
		defer func() {
			unusablePanic = recover()
		}()
		_, _ = runScript(a, "after interruption", "[]")
	}()
	if unusablePanic != "ekuma: VM is unusable" {
		t.Errorf("after interruption: panic = %v, want %q", unusablePanic, "ekuma: VM is unusable")
	}
}

func TestSameRealmContextCallAllocations(t *testing.T) {
	if engine.ValidateExec {
		t.Skip("the checks of the interpreter allocate")
	}
	cx, _ := engine.NewExecutionContext(nil)
	f := cx.NewFunction("noop", func(*engine.ExecutionContext, heap.Value, []heap.Value) heap.Value {
		return heap.Undefined
	}).Object()
	if got := testing.AllocsPerRun(100, func() { cx.Call(f, heap.Undefined) }); got != 0 {
		t.Errorf("same-realm native call allocated %v times, want 0", got)
	}
}
