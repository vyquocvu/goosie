// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"math"
	"strconv"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// CanAccessReceiver reports whether a non-strict host call may use receiver in the current realm.
func (cx *ExecutionContext) CanAccessReceiver(receiver heap.Value) bool {
	if receiver.IsNullish() {
		receiver = heap.ObjectValue(heap.RealmGlobalThis(&cx.realm.realmPart))
	}
	if !receiver.IsObject() || heap.ObjectClass(heap.ValueRawObject(receiver)) != heap.ClassProxy {
		return true
	}
	st := heap.ObjectExtState(heap.ValueRawObject(receiver)).(*heap.ProxyState)
	return !st.IsGlobal() || st.AllowsGlobalAccess(cx.realm.globalProxyHandler)
}

// ProxyCreate implements ProxyCreate.
func (cx *ExecutionContext) ProxyCreate(target, handler heap.Value) *heap.Object {
	if !target.IsObject() || !handler.IsObject() {
		cx.ThrowTypeError("cannot create proxy with a non-object as target or handler")
	}
	var fn *heap.Function
	if heap.ObjectFn(heap.ValueRawObject(target)) != nil {
		// The native function is the [[Call]] and [[Construct]] of the proxy, so that every way
		// of calling a function reaches them.
		fn = heap.NewProxyFunction(cx.IsConstructor(heap.ValueRawObject(target)))
	}
	return heap.NewProxyObject(heap.RealmProxyShape(&cx.realm.realmPart), heap.NewProxyState(heap.ValueRawObject(target), heap.ValueRawObject(handler)), fn)
}

// InstallGlobalProxy makes a proxy the global this value of the current realm.
// A previous realm supplies its proxy after detachment. If shareAccess is true,
// the realm joins the previous realm's group after detachment, or the entered
// realm's group when previous is nil.
// Property operations on globals outside the group use foreignView.
func (cx *ExecutionContext) InstallGlobalProxy(foreignView *heap.Object, previous *ExecutionContext, shareAccess bool) heap.Value {
	var proxy, handler *heap.Object
	if previous != nil {
		previous.Run(func() {
			previous.DetachGlobalProxy()
			proxy = heap.RealmGlobalThis(&previous.realm.realmPart)
			if shareAccess {
				handler = previous.realm.globalProxyHandler
			}
		})
	} else if shareAccess && cx.enteredRealm != nil {
		handler = cx.enteredRealm.globalProxyHandler
	}
	if handler == nil {
		handler = cx.defaultGlobalHandler()
	}
	cx.trackJobRealms = true
	cx.realm.globalProxyHandler = handler
	cx.realm.foreignGlobalView = foreignView
	if proxy == nil {
		// A global proxy can outlive its first realm and acquire a new target on navigation.
		proxy = heap.NewProxyObject(heap.SpaceRootShape(cx.space, nil, nil, heap.DelegatedRoot), heap.NewProxyState(heap.RealmGlobal(&cx.realm.realmPart), handler), nil)
	} else {
		state := heap.ObjectExtState(proxy).(*heap.ProxyState)
		state.SetTarget(heap.RealmGlobal(&cx.realm.realmPart))
		state.SetHandler(handler)
	}
	heap.RealmSetGlobalThis(&cx.realm.realmPart, proxy)
	cx.Define(heap.RealmGlobal(&cx.realm.realmPart), cx.Intern("globalThis"), heap.ObjectValue(proxy), heap.FlagsHidden)
	return heap.ObjectValue(proxy)
}

func (cx *ExecutionContext) defaultGlobalHandler() *heap.Object {
	if cx.realm.defaultGlobalProxyHandler == nil {
		cx.realm.defaultGlobalProxyHandler = heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, nil), heap.ClassGlobalProxyHandler, nil)
	}
	return cx.realm.defaultGlobalProxyHandler
}

// DetachGlobalProxy disconnects the current realm's installed global proxy.
func (cx *ExecutionContext) DetachGlobalProxy() {
	st := heap.ObjectExtState(heap.RealmGlobalThis(&cx.realm.realmPart)).(*heap.ProxyState)
	if st.Target() != heap.RealmGlobal(&cx.realm.realmPart) {
		return
	}
	st.SetTarget(nil)
	cx.realm.globalProxyHandler = cx.defaultGlobalHandler()
}

func (ag *agent) hasDetachedGlobal(r *realm) bool {
	return r != nil && r.globalProxyHandler != nil && heap.ObjectExtState(heap.RealmGlobalThis(&r.realmPart)).(*heap.ProxyState).Target() != heap.RealmGlobal(&r.realmPart)
}

// RevokeProxy revokes the proxy p: every internal method of p throws a TypeError from then on.
func RevokeProxy(p *heap.Object) {
	heap.ObjectExtState(p).(*heap.ProxyState).Revoke()
}

// IsArray implements IsArray.
func (cx *ExecutionContext) IsArray(v heap.Value) bool {
	o := heap.ValueRawObject(v)
	for i := int64(0); o != nil && heap.ObjectClass(o) == heap.ClassProxy; i++ {
		cx.PollAt(i)
		st := heap.ObjectExtState(o).(*heap.ProxyState)
		if st.Handler() == nil {
			cx.throwRevoked("IsArray")
		}
		o = st.Target()
	}
	return o != nil && heap.ObjectKind(o) == heap.KindArray
}

// functionContext returns the context of GetFunctionRealm(f).
func (cx *ExecutionContext) functionContext(f *heap.Object) *ExecutionContext {
	if r := cx.functionRealmOrNil(f); r != nil {
		return executionContextOf(r)
	}
	cx.throwRevoked("GetFunctionRealm")
	return nil
}

// FunctionRealm returns a [RealmRef] for GetFunctionRealm(f).
func (cx *ExecutionContext) FunctionRealm(f *heap.Object) RealmRef {
	return RealmRef{cx: cx.functionContext(f)}
}

// functionRealmOrNil returns the function's realm, or nil for a revoked proxy.
func (cx *ExecutionContext) functionRealmOrNil(f *heap.Object) *heap.RealmPart {
	for i := int64(0); ; i++ {
		cx.PollAt(i)
		switch {
		case heap.ObjectFn(f) != nil && heap.ObjectFn(f).Bound() != nil:
			f = heap.ObjectFn(f).Bound().Target()
		case heap.ObjectClass(f) == heap.ClassProxy:
			st := heap.ObjectExtState(f).(*heap.ProxyState)
			if st.Handler() == nil {
				return nil
			}
			f = st.Target()
		case heap.ObjectFn(f) != nil && heap.ObjectFn(f).Code() != nil:
			return heap.ObjectFn(f).Code().Realm()
		case heap.ObjectFn(f) != nil && heap.ObjectFn(f).Info() != nil:
			return heap.ObjectFn(f).Info().Realm()
		default:
			return cx.realmPart
		}
	}
}

func (cx *ExecutionContext) throwRevoked(op string) {
	cx.ThrowTypeError("cannot perform '" + op + "' on a proxy that has been revoked")
}

// proxyEnter starts an internal method of the proxy o and returns its target and handler.
// A global proxy outside the accessing realm's group uses its foreign view.
// The caller has to call proxyLeave when the method ends.
//
// The internal methods of a proxy whose target is a proxy call each other without running
// any JavaScript, so they count as nested interpreter loops and poll for interruptions.
func (cx *ExecutionContext) proxyEnter(o *heap.Object, op string) (target, handler *heap.Object) {
	st := heap.ObjectExtState(o).(*heap.ProxyState)
	if st.Handler() == nil {
		cx.throwRevoked(op)
	}
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	if cx.depth >= limits.MaxEngineDepth {
		cx.ThrowRangeError("maximum call stack size exceeded")
	}
	target = st.Target()
	if st.IsGlobal() && !st.AllowsGlobalAccess(cx.realm.globalProxyHandler) {
		target = cx.realm.foreignGlobalView
		if target == nil {
			cx.ThrowTypeError("no access")
		}
	}
	cx.depth++
	return target, st.Handler()
}

func (ag *agent) proxyLeave() {
	ag.depth--
}

// proxyTrap returns the trap key of handler, or nil when the operation forwards to the target.
func (cx *ExecutionContext) proxyTrap(handler *heap.Object, key heap.CommonKey) *heap.Object {
	return cx.GetMethod(heap.RawObjectValue(handler), cx.Key(key))
}

// callTrap calls trap with handler as this.
func (cx *ExecutionContext) callTrap(trap, handler *heap.Object, args ...heap.Value) heap.Value {
	return cx.callOnStack(trap, heap.RawObjectValue(handler), args)
}

func (cx *ExecutionContext) throwTrapError(trap, msg string) {
	cx.ThrowTypeError("'" + trap + "' on proxy: " + msg)
}

// proxyGetPrototypeOf implements [[GetPrototypeOf]] of a proxy.
func (cx *ExecutionContext) proxyGetPrototypeOf(o *heap.Object) *heap.Object {
	target, handler := cx.proxyEnter(o, "getPrototypeOf")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeyGetPrototypeOf)
	if trap == nil {
		return cx.ProtoOf(target)
	}
	r := cx.callTrap(trap, handler, heap.RawObjectValue(target))
	if !r.IsObject() && !r.IsNull() {
		cx.throwTrapError("getPrototypeOf", "trap returned neither object nor null")
	}
	var proto *heap.Object
	if r.IsObject() {
		proto = heap.ValueRawObject(r)
	}
	if cx.IsExtensible(target) {
		return proto
	}
	if cx.ProtoOf(target) != proto {
		cx.throwTrapError("getPrototypeOf", "proxy target is non-extensible but the trap did not return its actual prototype")
	}
	return proto
}

// proxySetPrototypeOf implements [[SetPrototypeOf]] of a proxy.
func (cx *ExecutionContext) proxySetPrototypeOf(o *heap.Object, proto *heap.Object) bool {
	target, handler := cx.proxyEnter(o, "setPrototypeOf")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeySetPrototypeOf)
	if trap == nil {
		return cx.SetPrototypeOf(target, proto)
	}
	v := heap.Null
	if proto != nil {
		v = heap.RawObjectValue(proto)
	}
	if !heap.ToBoolean(cx.callTrap(trap, handler, heap.RawObjectValue(target), v)) {
		return false
	}
	if cx.IsExtensible(target) {
		return true
	}
	if cx.ProtoOf(target) != proto {
		cx.throwTrapError("setPrototypeOf", "trap returned truish for setting a new prototype on the non-extensible proxy target")
	}
	return true
}

// proxyIsExtensible implements [[IsExtensible]] of a proxy.
func (cx *ExecutionContext) proxyIsExtensible(o *heap.Object) bool {
	target, handler := cx.proxyEnter(o, "isExtensible")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeyIsExtensible)
	if trap == nil {
		return cx.IsExtensible(target)
	}
	r := heap.ToBoolean(cx.callTrap(trap, handler, heap.RawObjectValue(target)))
	if r != cx.IsExtensible(target) {
		cx.throwTrapError("isExtensible", "trap result does not reflect extensibility of proxy target")
	}
	return r
}

// proxyPreventExtensions implements [[PreventExtensions]] of a proxy.
func (cx *ExecutionContext) proxyPreventExtensions(o *heap.Object) bool {
	target, handler := cx.proxyEnter(o, "preventExtensions")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeyPreventExtensions)
	if trap == nil {
		return cx.PreventExtensions(target)
	}
	r := heap.ToBoolean(cx.callTrap(trap, handler, heap.RawObjectValue(target)))
	if r && cx.IsExtensible(target) {
		cx.throwTrapError("preventExtensions", "trap returned truish but the proxy target is extensible")
	}
	return r
}

// proxyGetOwnProperty implements [[GetOwnProperty]] of a proxy.
func (cx *ExecutionContext) proxyGetOwnProperty(o *heap.Object, k heap.PropKey) (heap.PropDesc, bool) {
	target, handler := cx.proxyEnter(o, "getOwnPropertyDescriptor")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeyGetOwnPropertyDescriptor)
	if trap == nil {
		return cx.GetOwnProperty(target, k)
	}
	const name = "getOwnPropertyDescriptor"
	r := cx.callTrap(trap, handler, heap.RawObjectValue(target), cx.KeyValue(k))
	if !r.IsObject() && !r.IsUndefined() {
		cx.throwTrapError(name, "trap returned neither object nor undefined for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"'")
	}
	targetDesc, targetHas := cx.GetOwnProperty(target, k)
	if r.IsUndefined() {
		if !targetHas {
			return heap.PropDesc{}, false
		}
		if !targetDesc.Configurable() {
			cx.throwTrapError(name, "trap returned undefined for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' which is non-configurable in the proxy target")
		}
		if !cx.IsExtensible(target) {
			cx.throwTrapError(name, "trap returned undefined for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' which exists in the non-extensible proxy target")
		}
		return heap.PropDesc{}, false
	}
	extensible := cx.IsExtensible(target)
	d := cx.ToPropertyDescriptor(r)
	d.Complete()
	if !heap.IsCompatiblePropertyDescriptor(cx, extensible, &d, &targetDesc, targetHas) {
		cx.throwTrapError(name, "trap returned descriptor for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' that is incompatible with the existing property in the proxy target")
	}
	if !d.Configurable() {
		if !targetHas || targetDesc.Configurable() {
			cx.throwTrapError(name, "trap reported non-configurability for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' which is either non-existent or configurable in the proxy target")
		}
		if d.HasWritable() && !d.Writable() && targetDesc.Writable() {
			cx.throwTrapError(name, "trap reported non-configurable and non-writable for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' which is non-configurable, writable in the proxy target")
		}
	}
	return d, true
}

// proxyDefineOwnProperty implements [[DefineOwnProperty]] of a proxy.
func (cx *ExecutionContext) proxyDefineOwnProperty(o *heap.Object, k heap.PropKey, d heap.PropDesc) bool {
	target, handler := cx.proxyEnter(o, "defineProperty")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeyDefineProperty)
	if trap == nil {
		return cx.defineOwnProperty(target, k, d)
	}
	const name = "defineProperty"
	if !heap.ToBoolean(cx.callTrap(trap, handler, heap.RawObjectValue(target), cx.KeyValue(k), cx.FromPropertyDescriptor(d))) {
		return false
	}
	targetDesc, targetHas := cx.GetOwnProperty(target, k)
	extensible := cx.IsExtensible(target)
	settingConfigFalse := d.HasConfigurable() && !d.Configurable()
	if !targetHas {
		if !extensible {
			cx.throwTrapError(name, "trap returned truish for adding property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' to the non-extensible proxy target")
		}
		if settingConfigFalse {
			cx.throwTrapError(name, "trap returned truish for defining non-configurable property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' which is non-existent in the proxy target")
		}
		return true
	}
	if !heap.IsCompatiblePropertyDescriptor(cx, extensible, &d, &targetDesc, true) {
		cx.throwTrapError(name, "trap returned truish for adding property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' that is incompatible with the existing property in the proxy target")
	}
	if settingConfigFalse && targetDesc.Configurable() {
		cx.throwTrapError(name, "trap returned truish for defining non-configurable property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' which is configurable in the proxy target")
	}
	if !targetDesc.IsAccessor() && !targetDesc.Configurable() && targetDesc.Writable() && d.HasWritable() && !d.Writable() {
		cx.throwTrapError(name, "trap returned truish for defining non-configurable property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' which cannot be non-writable, unless there exists a corresponding non-configurable, non-writable own property of the target object")
	}
	return true
}

// proxyHas implements [[HasProperty]] of a proxy.
func (cx *ExecutionContext) proxyHas(o *heap.Object, k heap.PropKey) bool {
	target, handler := cx.proxyEnter(o, "has")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeyHas)
	if trap == nil {
		return cx.HasProperty(target, k)
	}
	if heap.ToBoolean(cx.callTrap(trap, handler, heap.RawObjectValue(target), cx.KeyValue(k))) {
		return true
	}
	if targetDesc, ok := cx.GetOwnProperty(target, k); ok {
		if !targetDesc.Configurable() {
			cx.throwTrapError("has", "trap returned falsish for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' which exists in the proxy target as non-configurable")
		}
		if !cx.IsExtensible(target) {
			cx.throwTrapError("has", "trap returned falsish for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' but the proxy target is not extensible")
		}
	}
	return false
}

// proxyGet implements [[Get]] of a proxy.
func (cx *ExecutionContext) proxyGet(o *heap.Object, k heap.PropKey, receiver heap.Value) heap.Value {
	target, handler := cx.proxyEnter(o, "get")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeyGet)
	if trap == nil {
		return cx.getProp(target, k, receiver)
	}
	r := cx.callTrap(trap, handler, heap.RawObjectValue(target), cx.KeyValue(k), receiver)
	if targetDesc, ok := cx.GetOwnProperty(target, k); ok && !targetDesc.Configurable() {
		if !targetDesc.IsAccessor() && !targetDesc.Writable() && !heap.SameValue(cx, r, targetDesc.Value()) {
			cx.throwTrapError("get", "property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' is a read-only and non-configurable data property on the proxy target but the proxy did not return its actual value")
		}
		if targetDesc.IsAccessor() && targetDesc.Getter() == nil && !r.IsUndefined() {
			cx.throwTrapError("get", "property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' is a non-configurable accessor property on the proxy target and does not have a getter function, but the trap did not return 'undefined'")
		}
	}
	return r
}

// proxySet implements [[Set]] of a proxy. It reports false when the store was refused.
func (cx *ExecutionContext) proxySet(o *heap.Object, k heap.PropKey, val, receiver heap.Value) bool {
	target, handler := cx.proxyEnter(o, "set")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeySet)
	if trap == nil {
		return cx.setProp(target, k, val, receiver)
	}
	if !heap.ToBoolean(cx.callTrap(trap, handler, heap.RawObjectValue(target), cx.KeyValue(k), val, receiver)) {
		return false
	}
	if targetDesc, ok := cx.GetOwnProperty(target, k); ok && !targetDesc.Configurable() {
		if !targetDesc.IsAccessor() && !targetDesc.Writable() && !heap.SameValue(cx, val, targetDesc.Value()) {
			cx.throwTrapError("set", "trap returned truish for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' which exists in the proxy target as a non-configurable and non-writable data property with a different value")
		}
		if targetDesc.IsAccessor() && targetDesc.Setter() == nil {
			cx.throwTrapError("set", "trap returned truish for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' which exists in the proxy target as a non-configurable and non-writable accessor property without a setter")
		}
	}
	return true
}

// proxyDelete implements [[Delete]] of a proxy. It reports false when the property is not deleted.
func (cx *ExecutionContext) proxyDelete(o *heap.Object, k heap.PropKey) bool {
	target, handler := cx.proxyEnter(o, "deleteProperty")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeyDeleteProperty)
	if trap == nil {
		return cx.DeleteProp(target, k)
	}
	if !heap.ToBoolean(cx.callTrap(trap, handler, heap.RawObjectValue(target), cx.KeyValue(k))) {
		return false
	}
	targetDesc, ok := cx.GetOwnProperty(target, k)
	if !ok {
		return true
	}
	if !targetDesc.Configurable() {
		cx.throwTrapError("deleteProperty", "trap returned truish for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' which is non-configurable in the proxy target")
	}
	if !cx.IsExtensible(target) {
		cx.throwTrapError("deleteProperty", "trap returned truish for property '"+wtf8.DisplayUTF8(cx.KeyString(k))+"' but the proxy target is non-extensible")
	}
	return true
}

// proxyOwnKeys implements [[OwnPropertyKeys]] of a proxy.
func (cx *ExecutionContext) proxyOwnKeys(o *heap.Object) []heap.PropKey {
	target, handler := cx.proxyEnter(o, "ownKeys")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeyOwnKeys)
	if trap == nil {
		return cx.OwnKeys(target)
	}
	const name = "ownKeys"
	keys := cx.propertyKeyList(cx.callTrap(trap, handler, heap.RawObjectValue(target)))
	var p poll.Pacer
	poll.BeforeAlloc(cx, len(keys))
	unchecked := make(map[heap.PropKey]struct{}, len(keys))
	for _, k := range keys {
		p.Step(cx)
		if _, dup := unchecked[k]; dup {
			cx.throwTrapError(name, "trap returned duplicate entries")
		}
		unchecked[k] = struct{}{}
	}
	extensible := cx.IsExtensible(target)
	var configurable, nonconfigurable []heap.PropKey
	for _, k := range cx.OwnKeys(target) {
		p.Step(cx)
		if d, ok := cx.GetOwnProperty(target, k); ok && !d.Configurable() {
			nonconfigurable = cx.appendKey(nonconfigurable, k)
		} else {
			configurable = cx.appendKey(configurable, k)
		}
	}
	if extensible && len(nonconfigurable) == 0 {
		return keys
	}
	for _, k := range nonconfigurable {
		p.Step(cx)
		if _, ok := unchecked[k]; !ok {
			cx.throwTrapError(name, "trap result did not include '"+wtf8.DisplayUTF8(cx.KeyString(k))+"'")
		}
		delete(unchecked, k)
	}
	if extensible {
		return keys
	}
	for _, k := range configurable {
		p.Step(cx)
		if _, ok := unchecked[k]; !ok {
			cx.throwTrapError(name, "trap result did not include '"+wtf8.DisplayUTF8(cx.KeyString(k))+"'")
		}
		delete(unchecked, k)
	}
	if len(unchecked) != 0 {
		cx.throwTrapError(name, "trap returned extra keys but proxy target is non-extensible")
	}
	return keys
}

// propertyKeyList implements CreateListFromArrayLike(v, property-key).
func (cx *ExecutionContext) propertyKeyList(v heap.Value) []heap.PropKey {
	if !v.IsObject() {
		cx.ThrowTypeError("CreateListFromArrayLike called on non-object")
	}
	n := cx.LengthOfArrayLike(heap.ValueRawObject(v))
	keys := make([]heap.PropKey, 0, InitialArrayLikeCap(min(n, heap.MaxValueSliceLen())))
	for i := range n {
		cx.PollStep()
		var k heap.PropKey
		if i < math.MaxUint32 {
			k = heap.IndexKey(uint32(i))
		} else {
			k = cx.KeyOfString(wtf8.FromValidUTF8(cx, strconv.FormatInt(i, 10)))
		}
		e := cx.getProp(heap.ValueRawObject(v), k, v)
		if !e.IsString() && !e.IsSymbol() {
			cx.ThrowTypeError(cx.DisplayString(e) + " is not a valid property name")
		}
		keys = cx.appendKey(keys, cx.ToPropertyKey(e))
	}
	return keys
}

// proxyFunction is the code of the proxies that can be called.
func proxyFunction(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	p := cx.activeNative()
	if nt := cx.GetNewTarget(); nt != nil {
		return heap.RawObjectValue(cx.proxyConstruct(p, args, nt))
	}
	return cx.proxyCall(p, this, args)
}

// proxyCall implements [[Call]] of a proxy.
func (cx *ExecutionContext) proxyCall(o *heap.Object, this heap.Value, args []heap.Value) heap.Value {
	target, handler := cx.proxyEnter(o, "apply")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeyApply)
	if trap == nil {
		return cx.Call(target, this, args...)
	}
	argArray := cx.NewArray(cloneValues(cx, args))
	return cx.callTrap(trap, handler, heap.RawObjectValue(target), this, heap.RawObjectValue(argArray))
}

// proxyConstruct implements [[Construct]] of a proxy.
func (cx *ExecutionContext) proxyConstruct(o *heap.Object, args []heap.Value, newTarget *heap.Object) *heap.Object {
	target, handler := cx.proxyEnter(o, "construct")
	defer cx.proxyLeave()
	trap := cx.proxyTrap(handler, heap.KeyConstruct)
	if trap == nil {
		return cx.Construct(target, args, newTarget)
	}
	argArray := cx.NewArray(cloneValues(cx, args))
	r := cx.callTrap(trap, handler, heap.RawObjectValue(target), heap.RawObjectValue(argArray), heap.RawObjectValue(newTarget))
	if !r.IsObject() {
		cx.throwTrapError("construct", "trap returned non-object ('"+cx.DisplayString(r)+"')")
	}
	return heap.ValueRawObject(r)
}

// ToPropertyDescriptor implements ToPropertyDescriptor.
func (cx *ExecutionContext) ToPropertyDescriptor(v heap.Value) heap.PropDesc {
	if !v.IsObject() {
		cx.ThrowTypeError("property description must be an object: " + cx.DisplayString(v))
	}
	o := heap.ValueRawObject(v)
	var d heap.PropDesc
	field := func(key heap.CommonKey) (heap.Value, bool) {
		k := heap.NamedKey(cx.Key(key))
		if !cx.HasProperty(o, k) {
			return heap.Undefined, false
		}
		return cx.getProp(o, k, v), true
	}
	if x, ok := field(heap.KeyEnumerable); ok {
		d.SetEnumerable(heap.ToBoolean(x))
	}
	if x, ok := field(heap.KeyConfigurable); ok {
		d.SetConfigurable(heap.ToBoolean(x))
	}
	if x, ok := field(heap.KeyValue); ok {
		d.SetValue(x)
	}
	if x, ok := field(heap.KeyWritable); ok {
		d.SetWritable(heap.ToBoolean(x))
	}
	if x, ok := field(heap.KeyGet); ok {
		if !x.IsUndefined() && !x.IsCallable() {
			cx.ThrowTypeError("getter must be a function: " + cx.DisplayString(x))
		}
		var f *heap.Object
		if x.IsObject() {
			f = heap.ValueRawObject(x)
		}
		d.SetGetter(f)
	}
	if x, ok := field(heap.KeySet); ok {
		if !x.IsUndefined() && !x.IsCallable() {
			cx.ThrowTypeError("setter must be a function: " + cx.DisplayString(x))
		}
		var f *heap.Object
		if x.IsObject() {
			f = heap.ValueRawObject(x)
		}
		d.SetSetter(f)
	}
	if d.IsAccessor() && d.IsData() {
		cx.ThrowTypeError("invalid property descriptor. Cannot both specify accessors and a value or writable attribute")
	}
	return d
}

// FromPropertyDescriptor implements FromPropertyDescriptor for a descriptor that is not undefined.
func (cx *ExecutionContext) FromPropertyDescriptor(d heap.PropDesc) heap.Value {
	o := heap.RealmNewEmptyObjectWithRoom(cx.realmPart, d.FieldCount())
	fn := func(f *heap.Object) heap.Value {
		if f == nil {
			return heap.Undefined
		}
		return heap.RawObjectValue(f)
	}
	if d.HasValue() {
		heap.SpaceAdd(cx.space, o, cx.Key(heap.KeyValue), d.Value(), heap.FlagsData)
	}
	if d.HasWritable() {
		heap.SpaceAdd(cx.space, o, cx.Key(heap.KeyWritable), heap.Bool(d.Writable()), heap.FlagsData)
	}
	if d.HasGet() {
		heap.SpaceAdd(cx.space, o, cx.Key(heap.KeyGet), fn(d.Getter()), heap.FlagsData)
	}
	if d.HasSet() {
		heap.SpaceAdd(cx.space, o, cx.Key(heap.KeySet), fn(d.Setter()), heap.FlagsData)
	}
	if d.HasEnumerable() {
		heap.SpaceAdd(cx.space, o, cx.Key(heap.KeyEnumerable), heap.Bool(d.Enumerable()), heap.FlagsData)
	}
	if d.HasConfigurable() {
		heap.SpaceAdd(cx.space, o, cx.Key(heap.KeyConfigurable), heap.Bool(d.Configurable()), heap.FlagsData)
	}
	return heap.RawObjectValue(o)
}
