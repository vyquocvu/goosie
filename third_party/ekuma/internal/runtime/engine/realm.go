// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// executionContextOf returns the execution context of the realm that embeds r.
func executionContextOf(r *heap.RealmPart) *ExecutionContext {
	// The two-value form compiles to no call, so that the interpreter loop makes none at a change of
	// realm.
	cx, _ := heap.RealmOwner(r).(*ExecutionContext)
	return cx
}

// contextOf returns the execution context of the realm that embeds r.
func (cx *ExecutionContext) contextOf(r *heap.RealmPart) *ExecutionContext {
	if r == cx.realmPart {
		return cx
	}
	return executionContextOf(r)
}

// realm is a Realm Record.
type realm struct {
	realmPart

	// context is shared by jobs bound to this realm.
	context ExecutionContext

	builtinInit   func(*ExecutionContext, heap.BuiltinFamily)
	builtinInited uint64

	parseJSON func(*ExecutionContext, wtf8.String) heap.Value

	initBinaryBuiltins func(*ExecutionContext)

	exceptionReporter func(heap.Value, ExceptionLocation)

	// globalProxyHandler is the private empty handler shared by realms that
	// can access each other's global objects.
	globalProxyHandler *heap.Object

	// defaultGlobalProxyHandler is the realm's own access group, restored on detachment.
	defaultGlobalProxyHandler *heap.Object

	// foreignGlobalView handles this realm's property access on foreign global proxies.
	foreignGlobalView *heap.Object

	// regExpBorrowers are the functions marked by [ExecutionContext.LendRegExpLiterals], and
	// regExpReceiverBorrowers those marked by [ExecutionContext.LendRegExpLiteralReceivers].
	regExpBorrowers, regExpReceiverBorrowers []*heap.Object

	// evals caches the compiled code of eval.
	evals evalCache

	// funcs caches the compiled code of CreateDynamicFunction.
	funcs funcCache

	// referrer is the referrer of the code of the realm that has no ScriptOrModule.
	referrer *scriptOrModule

	// isShadow reports whether the realm was created as a ShadowRealm.
	isShadow bool

	// hostDefined is the [[HostDefined]] field of the realm.
	hostDefined any

	// intlFallbackSymbol is the [[FallbackSymbol]] of %Intl%, or nil until it is needed.
	intlFallbackSymbol *heap.Object

	// concatMemo holds the last strings that concatenations of the realm made.
	concatMemo concatMemo

	// intlCache holds the per-realm Intl formatter cache.
	intlCache any
}

func (ag *agent) newRealm() *realm {
	r := &realm{}
	r.context = ExecutionContext{
		agent:     ag,
		realm:     r,
		realmPart: &r.realmPart,
		space:     &ag.space,
	}
	heap.RealmSetOwner(&r.realmPart, &r.context)
	r.Space = &ag.space
	r.referrer = &scriptOrModule{
		realm: r,
	}
	return r
}

// initRealmPrototypes creates the prototypes of the current realm that the strings, the keys
// and the other objects of the agent depend on.
func (cx *ExecutionContext) initRealmPrototypes() {
	heap.RealmInitCorePrototypes(cx.realmPart, nativeFunctionPrototype)
}

// initRealmGlobals finishes the prototypes of the current realm and creates its global object.
func (cx *ExecutionContext) initRealmGlobals() {
	r := cx.realm
	stringProto := heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicStringPrototype)
	heap.SpaceAdd(cx.space, stringProto, cx.Key(heap.KeyLength), heap.Number(0), 0)
	g := heap.NewGlobalObject(heap.RealmShapeFor(cx.realmPart, heap.RealmIntrinsic(&r.realmPart, heap.IntrinsicObjectPrototype)), heap.PrivateShapeThreshold)
	heap.RealmSetGlobal(&r.realmPart, g)
	heap.RealmSetGlobalThis(&r.realmPart, g)
	heap.RealmSetGlobalLex(&r.realmPart, heap.NewGlobalObject(heap.RealmShapeFor(cx.realmPart, nil), 0))
}

// CreateRealm returns the context of a new realm after calling install with that context active.
func (ag *agent) CreateRealm(install func(*ExecutionContext)) *ExecutionContext {
	return ag.createRealm(false, install)
}

func (ag *agent) createRealm(isShadow bool, install func(*ExecutionContext)) *ExecutionContext {
	ag.trackJobRealms = true
	r := ag.newRealm()
	r.isShadow = isShadow
	cx := &r.context
	cx.Run(func() {
		cx.initRealmPrototypes()
		cx.initRealmGlobals()
		install(cx)
		if ag.realmExtension != nil {
			if heap.SpaceStartBuiltins(cx.space) {
				defer heap.SpaceFinishBuiltins(cx.space)
			}
			ag.realmExtension(cx)
		}
	})
	return cx
}

// IsIntrinsicOfOtherRealm reports whether the function f is the intrinsic id of
// GetFunctionRealm(f), and that realm is not the current one.
func (cx *ExecutionContext) IsIntrinsicOfOtherRealm(f *heap.Object, id heap.Intrinsic) bool {
	r := cx.functionContext(f).realm
	return r != cx.realm && heap.RealmIntrinsic(&r.realmPart, id) == f
}

// CreationContext returns the creation realm's context for the JavaScript object o,
// or nil for a detached global proxy.
func CreationContext(o *heap.Object) *ExecutionContext {
	if r := heap.ObjectCreationRealm(o); r != nil {
		return executionContextOf(r)
	}
	return nil
}

// ValueCreationContext returns the creation realm's context for the object or string v,
// or nil if v has none.
func ValueCreationContext(v heap.Value) *ExecutionContext {
	if !v.IsObject() && !v.IsString() {
		return nil
	}
	return CreationContext(heap.ValueRawObject(v))
}

// IsEnteredRealm reports whether the execution realm is the agent's entered realm.
func (cx *ExecutionContext) IsEnteredRealm() bool {
	return cx.realm == cx.enteredRealm
}

// SetRealmHostDefined sets the [[HostDefined]] field of the execution realm to v.
func (cx *ExecutionContext) SetRealmHostDefined(v any) {
	cx.realm.hostDefined = v
}

// RealmHostDefined returns the [[HostDefined]] field of the execution realm.
func (cx *ExecutionContext) RealmHostDefined() any {
	return cx.realm.hostDefined
}
