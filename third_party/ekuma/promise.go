// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma

import (
	"context"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
)

// PromiseResolver resolves or rejects the promise that [Realm.NewPromise] returns with it, as
// the resolving functions of the promise do: once the promise is resolved, later calls of
// [PromiseResolver.Resolve] and [PromiseResolver.Reject] have no effect. A PromiseResolver
// must not be used while its VM is used on another goroutine.
type PromiseResolver struct {
	realm   *Realm
	c       *engine.PromiseCapability
	settled bool
}

// NewPromise is [Realm.NewPromise] of the initial realm.
func (vm *VM) NewPromise() (Value, *PromiseResolver) {
	vm.initIfNeeded()
	return vm.initialRealm.NewPromise()
}

// Resolve resolves the promise with [VM.ValueOf](v), or with [Realm.ValueOf](v) of its realm for
// a promise of another realm. A thenable is adopted, and reading its then property can run
// JavaScript. The pending jobs run before Resolve returns, unless it is called from a host
// callback.
// If ctx stops resolution or its jobs, the VM becomes unusable.
func (r *PromiseResolver) Resolve(ctx context.Context, v any) error {
	return enterPromiseSettle(ctx, r, v, false)
}

// Reject is like [PromiseResolver.Resolve], but rejects the promise with v.
// For an error, Reject uses the value of the first non-nil [*ScriptError] matched as
// for [Func]. If there is no match, it uses a new Error object of the promise's realm
// whose [ScriptError.Unwrap] returns v. Reject panics if v itself is a typed-nil error
// or if the matched [*ScriptError] holds a value from another VM.
//
// If the promise still has no handler after the jobs run, the callback set by
// [VM.SetUnhandledRejection] receives the rejection unless ctx stops the jobs.
func (r *PromiseResolver) Reject(ctx context.Context, v any) error {
	return enterPromiseSettle(ctx, r, v, true)
}

func (r *PromiseResolver) checkInit() {
	if r == nil || r.realm == nil || r.realm.vm == nil || r.realm.cx == nil || (!r.settled && r.c == nil) {
		panic("ekuma: uninitialized PromiseResolver")
	}
}

func checkRejection(x any) {
	if err, ok := x.(error); ok && isNilError(err) {
		panic("ekuma: PromiseResolver.Reject: nil error")
	}
}

func (r *PromiseResolver) settle(x any, reject bool) error {
	vm, cx := r.realm.vm, r.realm.cx
	// Validate ordinary Go values before entering the engine. Error methods can
	// reenter the VM and must run inside the same boundary as the settlement.
	var v value.Value
	err, isError := x.(error)
	if !reject || !isError {
		v = vm.valueOf(cx, x)
	}
	var invalid Value
	settleErr := cx.HostSettlePromise(func() {
		if reject && isError {
			se := findHostError[*ScriptError](vm, cx, err)
			if se != nil {
				// An ownership panic must unwind outside the engine so that
				// an idle VM remains usable.
				if owner := se.Value.owner(); owner != nil && (owner != vm || owner.e.Unusable()) {
					invalid = se.Value
					return
				}
			}
			v = vm.thrownValue(cx, se, err)
		}
		vm.checkInterrupt()
		if r.settled {
			return
		}
		c := r.c
		r.settled = true
		r.c = nil
		if reject {
			cx.RejectCapability(c, v)
		} else {
			cx.ResolveCapability(c, v)
		}
	})
	if settleErr == nil && invalid.owner() != nil {
		vm.acceptValue(invalid)
	}
	return settleErr
}
