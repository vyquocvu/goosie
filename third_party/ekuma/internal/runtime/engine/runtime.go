// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"math"
	"math/big"
	"slices"
	"strconv"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func (cx *ExecutionContext) throwTDZ(name *heap.Object) {
	if heap.ObjectRawString(name) == "this" {
		cx.ThrowReferenceError("must call super constructor in derived class before accessing 'this' or returning from derived constructor")
	}
	cx.ThrowReferenceError("cannot access '" + wtf8.DisplayUTF8(heap.ObjectRawString(name)) + "' before initialization")
}

func (cx *ExecutionContext) throwReadOnly(v heap.Value, k heap.PropKey) {
	cx.ThrowTypeError("cannot assign to read only property '" + wtf8.DisplayUTF8(cx.KeyString(k)) + "' of " + cx.DisplayString(v))
}

// callAt returns the index of the call instruction of fp that ends before pc, past its extra.
func callAt(fp *heap.FuncProto, pc int) int {
	pc--
	for fp.Code()[pc].Op == bytecode.OpExtra {
		pc--
	}
	return pc
}

// calleeName names the function that the call instruction at pc calls, for an error message.
func (ag *agent) calleeName(fp *heap.FuncProto, pc int) wtf8.String {
	target := fp.Code()[pc].B
	for j := pc - 1; j >= 0 && j >= pc-64; j-- {
		in := fp.Code()[j]
		if in.Op == bytecode.OpExtra || in.A != target {
			continue
		}
		switch in.Op {
		case bytecode.OpGetProp, bytecode.OpGetPropChain, bytecode.OpGetPropAdd, bytecode.OpGetMethod:
			return heap.ObjectRawString(fp.Keys()[in.C])
		case bytecode.OpGetGlobal:
			return heap.ObjectRawString(fp.Keys()[in.B])
		}
		break
	}
	return ""
}

// throwNotCallable throws the TypeError for the call instruction of fp that ends before pc,
// whose callee is not a function.
func (cx *ExecutionContext) throwNotCallable(fp *heap.FuncProto, pc int, regs []heap.Value) {
	pc = callAt(fp, pc)
	name := wtf8.DisplayUTF8(cx.calleeName(fp, pc))
	if name == "" {
		name = cx.DisplayString(regs[fp.Code()[pc].B])
	}
	cx.ThrowTypeError(name + " is not a function")
}

// throwNotConstructor throws the TypeError for the call instruction of fp that ends before pc,
// whose callee is not a constructor.
func (cx *ExecutionContext) throwNotConstructor(fp *heap.FuncProto, pc int, regs []heap.Value) {
	pc = callAt(fp, pc)
	name := wtf8.DisplayUTF8(cx.calleeName(fp, pc))
	if name == "" {
		name = cx.DisplayString(regs[fp.Code()[pc].B])
	}
	cx.ThrowTypeError(name + " is not a constructor")
}

// getGlobal reads the global variable key, as strict code does when strict is set. When it does
// not exist, it throws a ReferenceError unless orUndef is set.
func (cx *ExecutionContext) getGlobal(key *heap.Object, c *heap.GlobalCache, orUndef, strict bool) heap.Value {
	r := cx.realmPart
	g := heap.RealmGlobal(r)
	if v, ok := cx.getGlobalLexical(key, c); ok {
		return v
	}
	if p, ok := heap.ObjectShape(g).Lookup(key); ok && p.Flags()&heap.FlagAccessor == 0 {
		v := heap.ObjectSlotValue(g, p)
		if heap.ValueIsPendingGlobal(v) {
			v = cx.readPendingGlobal(g, p, heap.ValuePendingGlobalFamily(v))
		}
		c.Remember(g, g, p)
		return v
	}
	if _, id, ok := heap.RealmPendingBuiltinGlobal(r, key); ok {
		heap.RealmMaterializePendingGlobalSlot(r, id, key)
		return cx.getGlobal(key, c, orUndef, strict)
	}
	switch l := quiet.ContextOf(r).LookupNamed(g, key); l.Kind() {
	case heap.LookupAbsent, heap.LookupNumericMiss:
		if orUndef {
			return heap.Undefined
		}
		cx.ThrowReferenceError(wtf8.DisplayUTF8(heap.ObjectRawString(key)) + " is not defined")
	case heap.LookupSlot:
		v, getter, _ := cx.readNamedSlot(g, l.Holder(), l.Prop(), nil)
		if getter != nil {
			return cx.Call(getter, heap.RawObjectValue(heap.RealmGlobalThis(r)))
		}
		return v
	}
	k := heap.NamedKey(key)
	if !cx.HasProperty(g, k) {
		if orUndef {
			return heap.Undefined
		}
		cx.ThrowReferenceError(wtf8.DisplayUTF8(heap.ObjectRawString(key)) + " is not defined")
	}
	// HasBinding can create a lexical binding or remove the property or its prototype.
	// GetBindingValue selects the binding again in the same global environment.
	if v, ok := cx.getGlobalLexical(key, c); ok {
		return v
	}
	if !cx.HasProperty(g, k) {
		if strict {
			cx.ThrowReferenceError(wtf8.DisplayUTF8(heap.ObjectRawString(key)) + " is not defined")
		}
		return heap.Undefined
	}
	return cx.getProp(g, k, heap.RawObjectValue(heap.RealmGlobalThis(r)))
}

func (cx *ExecutionContext) getGlobalLexical(key *heap.Object, c *heap.GlobalCache) (heap.Value, bool) {
	r := cx.realmPart
	p, ok := heap.ObjectShape(heap.RealmGlobalLex(r)).Lookup(key)
	if !ok {
		return heap.Undefined, false
	}
	v := heap.ObjectSlotValue(heap.RealmGlobalLex(r), p)
	if heap.ValueRawObject(v) == tdzObject {
		cx.throwTDZ(key)
	}
	// Only initialized bindings enter the cache, and they stay initialized.
	c.Remember(heap.RealmGlobal(r), heap.RealmGlobalLex(r), p)
	return v, true
}

// resolveGlobal returns undefined for a global binding and null for an unresolvable name.
func (cx *ExecutionContext) resolveGlobal(key *heap.Object, c *heap.GlobalCache) heap.Value {
	g := heap.RealmGlobal(&cx.realm.realmPart)
	_, lex := heap.ObjectShape(heap.RealmGlobalLex(&cx.realm.realmPart)).Lookup(key)
	if _, own := heap.ObjectShape(g).Lookup(key); lex || own {
		if c != nil {
			c.SetGlobal(g, heap.ObjectShape(g))
		}
		return heap.Undefined
	}
	if _, _, ok := heap.RealmPendingBuiltinGlobal(cx.realmPart, key); ok {
		return heap.Undefined
	}
	if cx.HasProperty(g, heap.NamedKey(key)) {
		return heap.Undefined
	}
	return heap.Null
}

// setGlobal writes a resolved binding in the global environment.
func (cx *ExecutionContext) setGlobal(key *heap.Object, val heap.Value, c *heap.GlobalCache, strict bool) {
	r := cx.realm
	g := heap.RealmGlobal(&r.realmPart)
	if p, ok := heap.ObjectShape(heap.RealmGlobalLex(&r.realmPart)).Lookup(key); ok {
		if heap.ValueRawObject(heap.ObjectSlotValue(heap.RealmGlobalLex(&r.realmPart), p)) == tdzObject {
			cx.throwTDZ(key)
		}
		if !heap.ObjectStoreData(heap.RealmGlobalLex(&r.realmPart), p, val) {
			cx.ThrowTypeError("assignment to constant variable '" + wtf8.DisplayUTF8(heap.ObjectRawString(key)) + "'")
		}
		// As in getGlobal, c refers only to initialized bindings.
		c.Remember(g, heap.RealmGlobalLex(&r.realmPart), p)
		return
	}
	if p, ok := heap.ObjectShape(g).Lookup(key); ok {
		if heap.ObjectStoreData(g, p, val) {
			c.Remember(g, g, p)
			return
		}
	} else if spec, id, pending := heap.RealmPendingBuiltinGlobal(cx.realmPart, key); pending {
		if spec.Flags&heap.FlagWritable == 0 {
			if strict {
				cx.throwReadOnly(heap.RawObjectValue(g), heap.NamedKey(key))
			}
			return
		}
		heap.RealmClearPendingGlobal(cx.realmPart, id)
		heap.SpaceAdd(cx.space, g, key, val, spec.Flags)
		return
	}
	k := heap.NamedKey(key)
	// SetMutableBinding checks whether the binding still exists. A proxy can observe
	// the check even in sloppy code.
	if !cx.HasProperty(g, k) && strict {
		cx.ThrowReferenceError(wtf8.DisplayUTF8(heap.ObjectRawString(key)) + " is not defined")
	}
	if !cx.setProp(g, k, val, heap.RawObjectValue(heap.RealmGlobalThis(&r.realmPart))) && strict {
		cx.throwReadOnly(heap.RawObjectValue(g), k)
	}
}

// putGlobal resolves the global variable key and assigns val to it, as PutValue does
// right after ResolveBinding.
func (cx *ExecutionContext) putGlobal(key *heap.Object, val heap.Value, c *heap.GlobalCache, strict bool) {
	// The resolution does not fill c, which holds the slot only for the store.
	if cx.resolveGlobal(key, nil).IsNull() {
		cx.setScoped(heap.ValueRawObject(heap.Null), key, val, strict)
		return
	}
	cx.setGlobal(key, val, c, strict)
}

// checkGlobalDecl throws when declaring key at the top level of a script would conflict
// with an existing declaration. what is a bytecode Decl kind.
func (cx *ExecutionContext) checkGlobalDecl(key *heap.Object, what int) {
	r := cx.realm
	switch what {
	case bytecode.DeclVarName, bytecode.DeclLexical:
		if _, lex := heap.ObjectShape(heap.RealmGlobalLex(&r.realmPart)).Lookup(key); lex {
			cx.ThrowSyntaxError("identifier '" + wtf8.DisplayUTF8(heap.ObjectRawString(key)) + "' has already been declared")
		}
		if what == bytecode.DeclLexical {
			if d, ok := cx.getOwnPropertyAttrs(heap.RealmGlobal(&r.realmPart), heap.NamedKey(key)); ok && !d.configurable {
				cx.ThrowSyntaxError("identifier '" + wtf8.DisplayUTF8(heap.ObjectRawString(key)) + "' has already been declared")
			}
		}
	case bytecode.DeclVar:
		if !cx.HasOwnProperty(heap.RealmGlobal(&r.realmPart), heap.NamedKey(key)) && !cx.IsExtensible(heap.RealmGlobal(&r.realmPart)) {
			cx.ThrowTypeError("cannot declare global variable '" + wtf8.DisplayUTF8(heap.ObjectRawString(key)) + "'")
		}
	case bytecode.DeclFunction:
		d, ok := cx.getOwnPropertyAttrs(heap.RealmGlobal(&r.realmPart), heap.NamedKey(key))
		switch {
		case !ok:
			if !cx.IsExtensible(heap.RealmGlobal(&r.realmPart)) {
				cx.ThrowTypeError("cannot declare global function '" + wtf8.DisplayUTF8(heap.ObjectRawString(key)) + "'")
			}
		case d.configurable:
		case d.accessor || !d.writable || !d.enumerable:
			cx.ThrowTypeError("cannot declare global function '" + wtf8.DisplayUTF8(heap.ObjectRawString(key)) + "'")
		}
	}
}

// declareGlobalVar implements CreateGlobalVarBinding, and CreateGlobalFunctionBinding when
// flags has [bytecode.GlobalVarFunc]. flags is a set of the bytecode GlobalVar flags.
func (cx *ExecutionContext) declareGlobalVar(key *heap.Object, flags int, fn heap.Value) {
	g := heap.RealmGlobal(&cx.realm.realmPart)
	k := heap.NamedKey(key)
	d, ok := cx.getOwnPropertyAttrs(g, k)
	attrs := heap.FlagEnumerable | heap.FlagWritable
	if flags&bytecode.GlobalVarDeletable != 0 {
		attrs |= heap.FlagConfigurable
	}
	if flags&bytecode.GlobalVarFunc == 0 {
		if !ok {
			cx.DefinePropertyOrThrow(g, k, heap.DataDesc(heap.Undefined, attrs))
		}
		return
	}
	if !ok || d.configurable {
		cx.DefinePropertyOrThrow(g, k, heap.DataDesc(fn, attrs))
		return
	}
	cx.DefinePropertyOrThrow(g, k, heap.ValueDesc(fn))
}

// declareGlobalAnnexB declares the global variable key of a block-level function of sloppy
// code, as Annex B.3.2.2 and B.3.2.3 do, and reports whether it is declared. It declares
// nothing when a global lexical declaration of key exists or CanDeclareGlobalVar(key) is false.
// flags is a set of the bytecode GlobalVar flags.
func (cx *ExecutionContext) declareGlobalAnnexB(key *heap.Object, flags int) bool {
	r := cx.realm
	if _, lex := heap.ObjectShape(heap.RealmGlobalLex(&r.realmPart)).Lookup(key); lex {
		return false
	}
	if !cx.HasOwnProperty(heap.RealmGlobal(&r.realmPart), heap.NamedKey(key)) && !cx.IsExtensible(heap.RealmGlobal(&r.realmPart)) {
		return false
	}
	cx.declareGlobalVar(key, flags&^bytecode.GlobalVarFunc, heap.Undefined)
	return true
}

// declareGlobalLex creates the uninitialized global lexical binding key.
func (cx *ExecutionContext) declareGlobalLex(key *heap.Object, isConst bool) {
	r := cx.realm
	flags := heap.FlagsData
	if isConst {
		flags = heap.FlagEnumerable | heap.FlagConfigurable
	}
	heap.SpaceAdd(cx.space, heap.RealmGlobalLex(&r.realmPart), key, tdz, flags)
	// The binding may hide a property of the global object, and the bindings may have moved,
	// so the global variable caches must not apply any longer.
	heap.ObjectRenewShape(heap.RealmGlobal(&r.realmPart))
}

func (cx *ExecutionContext) initGlobalLex(key *heap.Object, val heap.Value) {
	r := cx.realm
	heap.ObjectInitBinding(heap.RealmGlobalLex(&r.realmPart), key, val)
}

// getValue returns v[k], or the getter to call.
func (cx *ExecutionContext) getValue(v, k heap.Value) (heap.Value, *heap.Object) {
	if k.IsNumber() {
		if i, ok := heap.NumberIndex(k.Number()); ok {
			if o := heap.ValueRawObject(v); o != nil && heap.ObjectClass(o) == heap.ClassTypedArray {
				return cx.typedArrayGet(o, i), nil
			}
			return cx.getIndex(v, i)
		}
	} else if k.IsString() {
		// An element in elems is an own data property, whatever object v is.
		if i, ok := heap.ValueKnownArrayIndex(k); ok {
			if o := heap.ValueRawObject(v); o != nil {
				if e, ok := heap.ObjectElementAt(o, i); ok {
					return e, nil
				}
			}
		}
	}
	// The receiver is checked before the key is converted.
	if v.IsNullish() {
		cx.ThrowTypeError("cannot read properties of " + cx.DisplayString(v) + " (reading '" + cx.DisplayString(k) + "')")
	}
	key := cx.QueryKey(k)
	if key.Key() == nil {
		return cx.getIndex(v, key.Idx())
	}
	if key.Idx() == heap.MissingKey {
		return cx.getMissing(v, key)
	}
	return cx.getNamed(v, key.Key(), nil)
}

// setValue stores v[k] = val and returns the setter to call, if any. A store that fails throws
// a TypeError in strict mode.
func (cx *ExecutionContext) setValue(v, k, val heap.Value, strict bool) *heap.Object {
	setter, ok, key := cx.storeValue(v, k, val)
	if !ok && strict {
		cx.throwReadOnly(v, key)
	}
	return setter
}

// storeValue stores v[k] = val. The first two results are those of setNamed, and the last is k
// converted to a property key when the store fails.
func (cx *ExecutionContext) storeValue(v, k, val heap.Value) (*heap.Object, bool, heap.PropKey) {
	if k.IsNumber() {
		if i, ok := heap.NumberIndex(k.Number()); ok {
			if o := heap.ValueRawObject(v); o != nil && heap.ObjectClass(o) == heap.ClassTypedArray {
				return nil, cx.typedArraySet(o, i, val), heap.IndexKey(i)
			}
			setter, ok := cx.setIndex(v, i, val)
			return setter, ok, heap.IndexKey(i)
		}
	} else if k.IsString() {
		// An element in elems is a writable own data property, whatever object v is.
		if i, ok := heap.ValueKnownArrayIndex(k); ok {
			if o := heap.ValueRawObject(v); o != nil && heap.ObjectHasProperties(o) && heap.ObjectHasElementAt(o, i) {
				if heap.ObjectElemOverflows(o, i, val, heap.FlagsData) {
					cx.ThrowRangeError("invalid array length")
				}
				heap.ObjectStoreElement(o, i, val)
				return nil, true, heap.PropKey{}
			}
		}
	}
	if v.IsNullish() {
		cx.ThrowTypeError("cannot set properties of " + cx.DisplayString(v) + " (setting '" + cx.DisplayString(k) + "')")
	}
	key := cx.ToPropertyKey(k)
	if key.Key() == nil {
		setter, ok := cx.setIndex(v, key.Idx(), val)
		return setter, ok, key
	}
	setter, ok := cx.setNamed(v, key.Key(), val, nil)
	return setter, ok, key
}

// deleteValue implements the delete operator on a property.
func (cx *ExecutionContext) deleteValue(v, k heap.Value, strict bool) heap.Value {
	if v.IsNullish() {
		cx.ThrowTypeError("cannot convert undefined or null to object")
	}
	key := cx.ToPropertyKey(k)
	o := cx.ToObject(v)
	ok := cx.DeleteProp(o, key)
	if !ok && strict {
		cx.ThrowTypeError("cannot delete property '" + wtf8.DisplayUTF8(cx.KeyString(key)) + "' of " + cx.DisplayString(v))
	}
	return heap.Bool(ok)
}

// superBase implements GetSuperBase for the home object home.
func (cx *ExecutionContext) superBase(home heap.Value) heap.Value {
	if !home.IsObject() {
		cx.ThrowSyntaxError("'super' keyword unexpected here")
	}
	if p := cx.ProtoOf(heap.ValueRawObject(home)); p != nil {
		return heap.ObjectValue(p)
	}
	return heap.Null
}

// superObject returns the object that a super property access with the super base base starts from.
func (cx *ExecutionContext) superObject(base heap.Value) *heap.Object {
	if base.IsNull() {
		cx.ThrowTypeError("cannot access a property of a null prototype through 'super'")
	}
	return heap.ValueRawObject(base)
}

// getSuper reads the property k of the super base base with the this value this,
// and returns the property key as well.
func (cx *ExecutionContext) getSuper(base, k, this heap.Value) (heap.Value, heap.PropKey) {
	o := cx.superObject(base)
	key := cx.ToPropertyKey(k)
	return cx.getProp(o, key, this), key
}

func (cx *ExecutionContext) setSuper(base, k, val, this heap.Value, strict bool) {
	o := cx.superObject(base)
	key := cx.ToPropertyKey(k)
	if !cx.setProp(o, key, val, this) && strict {
		cx.throwReadOnly(this, key)
	}
}

// instanceOf implements InstanceofOperator with cx active. site is the inline cache of the
// OpInstanceof that evaluates it, or nil.
func (cx *ExecutionContext) instanceOf(v, c heap.Value, site *heap.PropCache) bool {
	if !c.IsObject() {
		cx.ThrowTypeError("right-hand side of 'instanceof' is not an object")
	}
	defaultMethod := cx.Intrinsic(heap.IntrinsicFunctionPrototypeHasInstance)
	for i := int64(0); ; i++ {
		cx.PollAt(i)
		method := defaultMethod
		if !heap.RealmInheritsHasInstance(cx.realmPart, heap.ValueRawObject(c)) {
			site = nil
			method = cx.GetMethod(c, cx.WellKnownSymbol(heap.SymbolHasInstance))
		}
		if method == nil {
			if !c.IsCallable() {
				cx.ThrowTypeError("right-hand side of 'instanceof' is not callable")
			}
			// OrdinaryHasInstance of a bound function is InstanceofOperator of its target.
			if b := heap.ObjectFn(heap.ValueRawObject(c)).Bound(); b != nil {
				c = heap.RawObjectValue(b.Target())
				continue
			}
			return cx.OrdinaryHasInstance(c, v)
		}
		if method == defaultMethod && !heap.PollerInterrupted(&cx.space.Poller) {
			call := defaultHasInstanceCall{
				method:   method,
				receiver: heap.ValueRawObject(c),
			}
			return call.run(cx, v, site)
		}
		return heap.ToBoolean(cx.Call(method, c, v))
	}
}

// defaultHasInstanceCall is a selected call of the current realm's default @@hasInstance.
type defaultHasInstanceCall struct {
	method   *heap.Object
	receiver *heap.Object
}

// enterThrough records the selected calls from the receiver through last. Each intervening
// bound target was proved to inherit the same method before any observable operation.
func (call defaultHasInstanceCall) enterThrough(cx *ExecutionContext, last *heap.Object) int {
	depth := len(cx.natives)
	for ctor := call.receiver; ; ctor = heap.ObjectFn(ctor).Bound().Target() {
		cx.pushNative(call.method, heap.RawObjectValue(ctor), nil)
		if ctor == last {
			return depth
		}
	}
}

func (call defaultHasInstanceCall) run(cx *ExecutionContext, v heap.Value, site *heap.PropCache) bool {
	ctor := call.receiver
	for i := int64(0); heap.ObjectFn(ctor) != nil && heap.ObjectFn(ctor).Bound() != nil; i++ {
		cx.PollAt(i)
		target := heap.ObjectFn(ctor).Bound().Target()
		if heap.PollerInterrupted(&cx.space.Poller) || !heap.RealmInheritsHasInstance(cx.realmPart, target) {
			// Looking up the target's method can observe the enclosing calls.
			depth := call.enterThrough(cx, ctor)
			result := cx.instanceOf(v, heap.RawObjectValue(target), nil)
			cx.truncateNatives(depth)
			return result
		}
		ctor, site = target, nil
	}
	if heap.ObjectFn(ctor) == nil || !v.IsObject() {
		return false
	}
	slot := heap.RealmOwnFunctionPrototypeSlot(cx.realmPart, ctor, site)
	h := heap.ValueRawObject(v)
	if slot != nil && slot.IsObject() {
		for i := int64(0); heap.ObjectClass(h) != heap.ClassProxy; i++ {
			cx.PollAt(i)
			h = heap.ObjectShape(h).Proto()
			if h == heap.ValueRawObject(*slot) {
				return true
			}
			if h == nil {
				return false
			}
		}
	}
	depth := call.enterThrough(cx, ctor)
	result := cx.hasPrototype(h, cx.readInstancePrototype(ctor, slot))
	cx.truncateNatives(depth)
	return result
}

// OrdinaryHasInstance implements OrdinaryHasInstance.
func (cx *ExecutionContext) OrdinaryHasInstance(c, v heap.Value) bool {
	if !c.IsCallable() {
		return false
	}
	if b := heap.ObjectFn(heap.ValueRawObject(c)).Bound(); b != nil {
		var result bool
		cx.Run(func() {
			result = cx.instanceOf(v, heap.RawObjectValue(b.Target()), nil)
		})
		return result
	}
	if !v.IsObject() {
		return false
	}
	slot := heap.RealmOwnFunctionPrototypeSlot(cx.realmPart, heap.ValueRawObject(c), nil)
	return cx.hasPrototype(heap.ValueRawObject(v), cx.readInstancePrototype(heap.ValueRawObject(c), slot))
}

func (cx *ExecutionContext) readInstancePrototype(ctor *heap.Object, slot *heap.Value) *heap.Object {
	var p heap.Value
	if slot == nil {
		p = cx.GetV(heap.RawObjectValue(ctor), cx.Key(heap.KeyPrototype))
	} else {
		p = *slot
		if !p.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(p)) == heap.KindAccessor {
			if getter := heap.ValueAccessor(p).Getter(); getter != nil {
				p = cx.Call(getter, heap.RawObjectValue(ctor))
			}
		}
	}
	if !p.IsObject() {
		cx.ThrowTypeError("function has non-object prototype in instanceof check")
	}
	return heap.ValueRawObject(p)
}

func (cx *ExecutionContext) hasPrototype(o, proto *heap.Object) bool {
	for i, h := int64(0), cx.ProtoOf(o); h != nil; i, h = i+1, cx.ProtoOf(h) {
		cx.PollAt(i)
		if h == proto {
			return true
		}
	}
	return false
}

// privateStorage returns the object holding o's private elements.
func (cx *ExecutionContext) privateStorage(o *heap.Object) *heap.Object {
	if heap.ObjectClass(o) == heap.ClassProxy {
		st := heap.ObjectExtState(o).(*heap.ProxyState)
		if st.IsGlobal() {
			if !st.AllowsGlobalAccess(cx.realm.globalProxyHandler) {
				cx.ThrowTypeError("no access")
			}
			return st.Target()
		}
	}
	return o
}

// hasPrivate reports whether o has the private element name.
func (cx *ExecutionContext) hasPrivate(o, name *heap.Object) bool {
	_, ok := heap.ObjectShape(cx.privateStorage(o)).Lookup(name)
	return ok
}

// getPrivate returns the private element name of v, or the getter to call.
func (cx *ExecutionContext) getPrivate(v heap.Value, name *heap.Object) (heap.Value, *heap.Object) {
	if v.IsObject() {
		o := cx.privateStorage(heap.ValueRawObject(v))
		if p, ok := heap.ObjectShape(o).Lookup(name); ok {
			val := heap.ObjectSlotValue(o, p)
			if p.Flags()&heap.FlagAccessor != 0 {
				g := heap.ValueAccessor(val).Getter()
				if g == nil {
					cx.ThrowTypeError("'#" + wtf8.DisplayUTF8(heap.ObjectRawString(name)) + "' was defined without a getter")
				}
				return heap.Undefined, g
			}
			return val, nil
		}
	}
	cx.ThrowTypeError("cannot read private member #" + wtf8.DisplayUTF8(heap.ObjectRawString(name)) + " from an object whose class did not declare it")
	return heap.Undefined, nil
}

// setPrivate stores val as the private element name of v, or returns the setter to call.
func (cx *ExecutionContext) setPrivate(v heap.Value, name *heap.Object, val heap.Value) *heap.Object {
	if v.IsObject() {
		o := cx.privateStorage(heap.ValueRawObject(v))
		if p, ok := heap.ObjectShape(o).Lookup(name); ok {
			if p.Flags()&heap.FlagAccessor != 0 {
				s := heap.ValueAccessor(heap.ObjectSlotValue(o, p)).Setter()
				if s == nil {
					cx.ThrowTypeError("'#" + wtf8.DisplayUTF8(heap.ObjectRawString(name)) + "' was defined without a setter")
				}
				return s
			}
			if !heap.ObjectStoreData(o, p, val) {
				cx.ThrowTypeError("private method '#" + wtf8.DisplayUTF8(heap.ObjectRawString(name)) + "' is not writable")
			}
			return nil
		}
	}
	cx.ThrowTypeError("cannot write private member #" + wtf8.DisplayUTF8(heap.ObjectRawString(name)) + " to an object whose class did not declare it")
	return nil
}

// definePrivate adds the private element name to v. val is the field value, a method, or an accessor.
func (cx *ExecutionContext) definePrivate(v heap.Value, name *heap.Object, val heap.Value) {
	if !v.IsObject() {
		cx.ThrowTypeError("cannot define a private member on a non-object")
	}
	o := cx.privateStorage(heap.ValueRawObject(v))
	if _, ok := heap.ObjectShape(o).Lookup(name); ok {
		cx.ThrowTypeError("cannot initialize #" + wtf8.DisplayUTF8(heap.ObjectRawString(name)) + " twice on the same object")
	}
	if !cx.IsExtensible(o) {
		cx.ThrowTypeError("cannot define private member #" + wtf8.DisplayUTF8(heap.ObjectRawString(name)) + " on an object that is not extensible")
	}
	// Re-check after IsExtensible, which may run a proxy trap that adds the same private element.
	if _, ok := heap.ObjectShape(o).Lookup(name); ok {
		cx.ThrowTypeError("cannot initialize #" + wtf8.DisplayUTF8(heap.ObjectRawString(name)) + " twice on the same object")
	}
	flags := heap.FlagWritable
	switch {
	case !val.IsUndefined() && heap.ObjectKind(heap.ValueRawObject(val)) == heap.KindAccessor:
		flags = heap.FlagAccessor
	case heap.ObjectIsPrivateMethod(name):
		// The name stands for a method, which cannot be assigned to.
		flags = 0
	}
	heap.SpaceAdd(cx.space, o, name, val, flags)
}

// bigIntOp maps a binary arithmetic or bitwise opcode to its [heap.BigIntOp].
func bigIntOp(op bytecode.Opcode) (heap.BigIntOp, bool) {
	switch op {
	case bytecode.OpSub:
		return heap.BigIntSub, true
	case bytecode.OpMul:
		return heap.BigIntMul, true
	case bytecode.OpDiv:
		return heap.BigIntDiv, true
	case bytecode.OpMod:
		return heap.BigIntMod, true
	case bytecode.OpExp:
		return heap.BigIntExp, true
	case bytecode.OpBitOr:
		return heap.BigIntBitOr, true
	case bytecode.OpBitAnd:
		return heap.BigIntBitAnd, true
	case bytecode.OpBitXor:
		return heap.BigIntBitXor, true
	case bytecode.OpShl:
		return heap.BigIntShl, true
	case bytecode.OpShr:
		return heap.BigIntShr, true
	default:
		return 0, false
	}
}

// arith implements the binary arithmetic operators other than + for operands that are not both numbers.
func (cx *ExecutionContext) arith(op bytecode.Opcode, x, y heap.Value) heap.Value {
	if xi, ok := x.BigInt64(); ok && heap.SpaceMaxBigIntResultBits(cx.space) >= heap.MaxBigInt64Bits {
		if yi, ok := y.BigInt64(); ok {
			if bop, ok := bigIntOp(op); ok {
				if r, ok := heap.ArithBigInt64(bop, xi, yi); ok {
					return r
				}
			}
		}
	}
	x = cx.ToNumeric(x)
	y = cx.ToNumeric(y)
	if x.IsNumber() && y.IsNumber() {
		a, b := x.Number(), y.Number()
		switch op {
		case bytecode.OpSub:
			return heap.Number(a - b)
		case bytecode.OpMul:
			return heap.Number(a * b)
		case bytecode.OpDiv:
			return heap.Number(a / b)
		case bytecode.OpMod:
			return heap.Number(math.Mod(a, b))
		case bytecode.OpExp:
			return heap.Number(numconv.NumberPow(a, b))
		case bytecode.OpBitOr:
			return heap.Number(float64(numconv.ToInt32(a) | numconv.ToInt32(b)))
		case bytecode.OpBitAnd:
			return heap.Number(float64(numconv.ToInt32(a) & numconv.ToInt32(b)))
		case bytecode.OpBitXor:
			return heap.Number(float64(numconv.ToInt32(a) ^ numconv.ToInt32(b)))
		case bytecode.OpShl:
			return heap.Number(float64(numconv.ToInt32(a) << (numconv.ToUint32(b) & 31)))
		case bytecode.OpShr:
			return heap.Number(float64(numconv.ToInt32(a) >> (numconv.ToUint32(b) & 31)))
		case bytecode.OpUShr:
			return heap.Number(float64(numconv.ToUint32(a) >> (numconv.ToUint32(b) & 31)))
		}
		panic("engine: not an arithmetic opcode")
	}
	if x.IsNumber() || y.IsNumber() {
		cx.ThrowTypeError("cannot mix BigInt and other types, use explicit conversions")
	}
	switch op {
	case bytecode.OpSub:
		return cx.subBigInts(x, y)
	case bytecode.OpMul:
		return cx.mulBigInts(x, y)
	}
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	a, b := x.BigInt(), y.BigInt()
	r := new(big.Int)
	switch op {
	case bytecode.OpDiv:
		if b.Sign() == 0 {
			cx.ThrowRangeError("division by zero")
		}
		r, _ = numconv.QuoRemBigInt(cx, a, b)
	case bytecode.OpMod:
		if b.Sign() == 0 {
			cx.ThrowRangeError("division by zero")
		}
		_, r = numconv.QuoRemBigInt(cx, a, b)
	case bytecode.OpExp:
		if b.Sign() < 0 {
			cx.ThrowRangeError("exponent must be non-negative")
		}
		if a.CmpAbs(big.NewInt(1)) <= 0 {
			r.Exp(a, b, nil)
			break
		}
		// The result of a base other than 0, 1 and -1 has more bits than the exponent.
		if !b.IsInt64() || b.Int64() >= maxBigIntBits {
			cx.ThrowRangeError("maximum BigInt size exceeded")
		}
		n := b.Int64()
		size := numconv.PowBitLen(a, n)
		cx.CheckBigIntBits(size)
		if size > bigExpStepBits {
			numconv.ExpBigInt(cx, r, a, n)
		} else {
			r.Exp(a, b, nil)
		}
		cx.CheckBigIntBits(int64(r.BitLen()))
	case bytecode.OpBitOr, bytecode.OpBitAnd, bytecode.OpBitXor:
		if max(len(a.Bits()), len(b.Bits())) > poll.Interval {
			return cx.linearBigInt(op, a.Bits(), b.Bits(), a.Sign() < 0, b.Sign() < 0)
		}
		switch op {
		case bytecode.OpBitOr:
			r.Or(a, b)
		case bytecode.OpBitAnd:
			r.And(a, b)
		case bytecode.OpBitXor:
			r.Xor(a, b)
		}
		cx.CheckBigIntBits(int64(r.BitLen()))
	case bytecode.OpShl, bytecode.OpShr:
		return cx.shiftBigInt(a, b, op == bytecode.OpShr)
	case bytecode.OpUShr:
		cx.ThrowTypeError("BigInts have no unsigned right shift, use >> instead")
	default:
		panic("engine: not an arithmetic opcode")
	}
	return heap.NewBigInt(cx, r)
}

func (cx *ExecutionContext) negate(x heap.Value) heap.Value {
	if i, ok := x.BigInt64(); ok && i != math.MinInt64 {
		return heap.BigIntFromInt64(-i)
	}
	x = cx.ToNumeric(x)
	if x.IsNumber() {
		return heap.Number(-x.Number())
	}
	cx.PollStep()
	a := x.BigInt()
	if len(a.Bits()) > poll.Interval {
		cx.Poll()
		z := make([]big.Word, len(a.Bits()))
		for start, end := range poll.Ranges(cx, len(z), poll.Interval) {
			poll.Copy(cx, z[start:end], a.Bits()[start:end])
		}
		r := new(big.Int).SetBits(z)
		if a.Sign() > 0 {
			r.Neg(r)
		}
		return heap.NewBigInt(cx, r)
	}
	return heap.NewBigInt(cx, new(big.Int).Neg(a))
}

func (cx *ExecutionContext) bitNot(x heap.Value) heap.Value {
	if i, ok := x.BigInt64(); ok && heap.SpaceMaxBigIntResultBits(cx.space) >= heap.MaxBigInt64Bits {
		return heap.BigIntFromInt64(^i)
	}
	x = cx.ToNumeric(x)
	if x.IsNumber() {
		return heap.Number(float64(^numconv.ToInt32(x.Number())))
	}
	cx.PollStep()
	a := x.BigInt()
	if len(a.Bits()) > poll.Interval {
		return cx.linearBigInt(bytecode.OpBitNot, a.Bits(), nil, a.Sign() < 0, false)
	}
	r := new(big.Int).Not(a)
	cx.CheckBigIntBits(int64(r.BitLen()))
	return heap.NewBigInt(cx, r)
}

// step implements ++ and -- for an operand that is not a number: it adds d to x.
func (cx *ExecutionContext) step(x heap.Value, d int64) heap.Value {
	if i, ok := x.BigInt64(); ok && heap.SpaceMaxBigIntResultBits(cx.space) >= heap.MaxBigInt64Bits {
		if s, ok := heap.Add64(i, d); ok {
			return heap.BigIntFromInt64(s)
		}
	}
	x = cx.ToNumeric(x)
	if x.IsNumber() {
		return heap.Number(x.Number() + float64(d))
	}
	return cx.addBigInts(x, heap.BigIntFromInt64(d))
}

// appendPrivateAccessor merges a private getter/setter half into an existing [bytecode.ElemAccessor]
// entry with the same private name at its first position, or appends a new entry.
func (cx *ExecutionContext) appendPrivateAccessor(elems []heap.ClassElement, key heap.Value, getter, setter *heap.Object) []heap.ClassElement {
	pk := heap.ValueRawObject(key)
	for i := range elems {
		cx.PollAt(int64(i))
		if elems[i].Kind == bytecode.ElemAccessor && heap.ValueRawObject(elems[i].Key) == pk {
			if getter != nil {
				elems[i].Val = getter
			}
			if setter != nil {
				elems[i].Setter = setter
			}
			return elems
		}
	}
	return append(elems, heap.ClassElement{
		Kind:   bytecode.ElemAccessor,
		Key:    key,
		Val:    getter,
		Setter: setter,
	})
}

// addClassElementOp performs the [bytecode.OpAddField] instruction i with its [bytecode.OpExtra] x.
func (cx *ExecutionContext) addClassElementOp(regs []heap.Value, i, x *bytecode.Instr) {
	var v, v2 heap.Value
	if i.C >= 0 {
		v = regs[i.C]
	}
	if x.B >= 0 {
		v2 = regs[x.B]
	}
	cx.addClassElement(heap.ValueRawObject(regs[i.A]), regs[i.B], v, v2, int(x.A))
}

// addClassElement registers an instance element of the class ctor, or defines a static element at once.
// For a field, v is the function that computes the initial value, or with [bytecode.ElemValue]
// in kind, the initial value itself. For an accessor, v is the getter and v2 is the setter (either
// may be undefined).
func (cx *ExecutionContext) addClassElement(ctor *heap.Object, key, v, v2 heap.Value, kind int) {
	base := kind &^ (bytecode.ElemStatic | bytecode.ElemValue)
	var e heap.ClassElement
	switch base {
	case bytecode.ElemGetter:
		e = heap.ClassElement{
			Kind: bytecode.ElemAccessor,
			Key:  key,
			Val:  heap.ValueRawObject(v),
		}
	case bytecode.ElemSetter:
		e = heap.ClassElement{
			Kind:   bytecode.ElemAccessor,
			Key:    key,
			Setter: heap.ValueRawObject(v),
		}
	case bytecode.ElemAccessor:
		e = heap.ClassElement{
			Kind:   bytecode.ElemAccessor,
			Key:    key,
			Val:    heap.ValueRawObject(v),
			Setter: heap.ValueRawObject(v2),
		}
	default:
		e = heap.ClassElement{
			Kind: base,
			Key:  key,
		}
		if kind&bytecode.ElemValue != 0 {
			e.Init = v
		} else {
			e.Val = heap.ValueRawObject(v)
		}
	}
	if kind&bytecode.ElemStatic != 0 {
		cx.defineClassElement(heap.RawObjectValue(ctor), &e)
		return
	}
	if e.Kind == bytecode.ElemAccessor {
		pk := heap.ValueRawObject(e.Key)
		fields := heap.ObjectOwnFunction(ctor).Fields()
		for i := range fields {
			cx.PollAt(int64(i))
			if fields[i].Kind == bytecode.ElemAccessor && heap.ValueRawObject(fields[i].Key) == pk {
				if e.Val != nil {
					fields[i].Val = e.Val
				}
				if e.Setter != nil {
					fields[i].Setter = e.Setter
				}
				return
			}
		}
	}
	heap.ObjectOwnFunction(ctor).AddField(e)
}

// initFields defines the instance elements of the class ctor on this.
func (cx *ExecutionContext) initFields(ctor *heap.Object, this heap.Value) {
	fields := heap.ObjectFn(ctor).Fields()
	// Private methods and accessors exist before any field initializer runs.
	for i := range fields {
		cx.PollAt(int64(i))
		if e := &fields[i]; e.Kind != bytecode.ElemField && e.Kind != elemInitializer {
			cx.defineClassElement(this, e)
		}
	}
	for i := range fields {
		cx.PollAt(int64(i))
		switch e := &fields[i]; e.Kind {
		case bytecode.ElemField:
			cx.defineClassElement(this, e)
		case elemInitializer:
			cx.Call(e.Val, this)
		}
	}
}

func (cx *ExecutionContext) defineClassElement(this heap.Value, e *heap.ClassElement) {
	private := !e.Key.IsUndefined() && heap.ObjectClass(heap.ValueRawObject(e.Key)) == heap.ClassPrivateName
	switch e.Kind {
	case bytecode.ElemField:
		v := e.Init
		if e.Val != nil {
			v = cx.Call(e.Val, this)
		}
		if e.Dec != nil {
			for _, init := range e.Dec.Initializers {
				v = cx.Call(init, this, v)
			}
		}
		if private {
			cx.definePrivate(this, heap.ValueRawObject(e.Key), v)
		} else {
			cx.definePublicField(heap.ValueRawObject(this), e.Key, v, &e.Cache)
		}
		if e.Dec != nil {
			for _, init := range e.Dec.Extra {
				cx.Call(init, this)
			}
		}
	case bytecode.ElemMethod:
		cx.definePrivate(this, heap.ValueRawObject(e.Key), heap.RawObjectValue(e.Val))
	case bytecode.ElemAccessor:
		cx.definePrivate(this, heap.ValueRawObject(e.Key), heap.NewAccessor(e.Val, e.Setter))
	}
}

// defineField implements CreateDataPropertyOrThrow for a computed key, as object literals
// and public class fields use it.
func (cx *ExecutionContext) defineField(o *heap.Object, k, val heap.Value) {
	cx.CreateDataPropertyOrThrow(o, cx.ToPropertyKey(k), val)
}

// defineFieldK defines the enumerable data property key of o.
func (cx *ExecutionContext) defineFieldK(o *heap.Object, key *heap.Object, val heap.Value, c *heap.PropCache) {
	if heap.ObjectIsPlainFieldTarget(o) {
		if _, ok := heap.ObjectShape(o).Lookup(key); !ok {
			old := heap.ObjectShape(o)
			heap.SpaceAdd(cx.space, o, key, val, heap.FlagsData)
			if !old.Private() && !heap.ObjectShape(o).Private() && heap.RealmCanCacheShape(cx.realmPart, old) && heap.RealmCanCacheShape(cx.realmPart, heap.ObjectShape(o)) {
				c.SetAdd(old, heap.ObjectShape(o), 0)
			}
			return
		}
	}
	cx.CreateDataPropertyOrThrow(o, heap.NamedKey(key), val)
}

// definePublicField implements CreateDataPropertyOrThrow for the public class field k of o.
// c caches the shape transition of the field, whose key is always k.
func (cx *ExecutionContext) definePublicField(o *heap.Object, k, val heap.Value, c *heap.PropCache) {
	if heap.ObjectIsPlainFieldTarget(o) && heap.ObjectShape(o) == c.Shape() && c.Kind() == heap.CacheAdd {
		if validateExec {
			cx.checkDefineHit(nil, 0, o, cx.ToPropertyKey(k).Key(), c.Next())
		}
		c.AddTo(o, val)
		return
	}
	if pk := cx.ToPropertyKey(k); pk.Key() != nil {
		cx.defineFieldK(o, pk.Key(), val, c)
		return
	}
	cx.defineField(o, k, val)
}

// defineMethod defines the method f under the key k of o.
func (cx *ExecutionContext) defineMethod(o *heap.Object, k, f heap.Value) {
	heap.ObjectOwnFunction(heap.ValueRawObject(f)).SetHome(o)
	cx.DefinePropertyOrThrow(o, cx.ToPropertyKey(k), heap.DataDesc(f, heap.FlagsHidden))
}

// defineAccessor defines the getter or setter f under the key k of o.
func (cx *ExecutionContext) defineAccessor(o *heap.Object, k heap.Value, f *heap.Object, isSetter, enumerable bool) {
	heap.ObjectOwnFunction(f).SetHome(o)
	var d heap.PropDesc
	d.SetEnumerable(enumerable)
	d.SetConfigurable(true)
	if isSetter {
		d.SetSetter(f)
	} else {
		d.SetGetter(f)
	}
	cx.DefinePropertyOrThrow(o, cx.ToPropertyKey(k), d)
}

// funcNameOfKey returns the name that SetFunctionName gives a function for the property key or private name k.
func (cx *ExecutionContext) funcNameOfKey(k heap.Value) wtf8.String {
	switch {
	case k.IsSymbol():
		if heap.ObjectClass(heap.ValueRawObject(k)) == heap.ClassPrivateName {
			return cx.AffixString("#", heap.ObjectRawString(heap.ValueRawObject(k)), "")
		}
		if heap.ObjectExtState(heap.ValueRawObject(k)) != nil {
			return cx.AffixString("[", heap.ObjectRawString(heap.ValueRawObject(k)), "]")
		}
		return ""
	case k.IsString():
		return k.String()
	}
	return cx.ToString(k)
}

// setFuncName implements SetFunctionName for the function or class f, which must be anonymous.
func (cx *ExecutionContext) setFuncName(f, k heap.Value, prefix int) {
	if !f.IsCallable() {
		return
	}
	var nameVal heap.Value
	if prefix == bytecode.NamePrefixNone && !k.IsSymbol() {
		nameVal = cx.CopyString(cx.ToStringValue(k))
		if nameVal.StringByteLength() > limits.MaxStringLength {
			cx.ThrowRangeError("invalid string length")
		}
	} else {
		name := cx.funcNameOfKey(k)
		switch prefix {
		case bytecode.NamePrefixGet:
			name = cx.AffixString("get ", name, "")
		case bytecode.NamePrefixSet:
			name = cx.AffixString("set ", name, "")
		default:
			if len(name) > limits.MaxStringLength {
				cx.ThrowRangeError("invalid string length")
			}
		}
		nameVal = cx.NewString(name)
	}
	o := heap.ValueRawObject(f)
	if heap.ObjectFn(o).IsMaterialized() {
		if _, ok := heap.ObjectShape(o).Lookup(cx.Key(heap.KeyName)); ok {
			if d, _ := cx.GetOwnProperty(o, heap.NamedKey(cx.Key(heap.KeyName))); d.IsAccessor() || !d.Value().IsString() || heap.ValueRawString(d.Value()) != "" {
				return
			}
		}
		cx.defineOwnProperty(o, heap.NamedKey(cx.Key(heap.KeyName)), heap.DataDesc(nameVal, heap.FlagConfigurable))
		return
	}
	// The name is part of the code of an unmaterialized function, which closures share,
	// so give this one its properties now.
	cx.materializeFunction(o)
	cx.Define(o, cx.Key(heap.KeyName), nameVal, heap.FlagConfigurable)
}

// copyDataProperties implements CopyDataProperties.
func (cx *ExecutionContext) copyDataProperties(dst *heap.Object, src heap.Value, excluded []heap.Value) {
	if src.IsNullish() {
		return
	}
	from := cx.ToObject(src)
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	if len(excluded) == 0 && (heap.ObjectTakeDataProperties(dst, from) || heap.RealmMergeDataProperties(cx.realmPart, dst, from)) {
		return
	}
	var skip []heap.PropKey
	for i, e := range excluded {
		cx.PollAt(int64(i))
		skip = append(skip, cx.ToPropertyKey(e))
	}
	ks := cx.OwnKeys(from)
	if !heap.ObjectIsExotic(dst) {
		// The keys of the elements come first, and the other keys usually get slots.
		elems := 0
		for elems < len(ks) && ks[elems].IsIndex() {
			cx.PollAt(int64(elems))
			elems++
		}
		heap.ObjectReserveSlots(dst, len(ks)-elems)
	}
	var pacer poll.Pacer
keys:
	for _, k := range ks {
		pacer.Steps(cx, 1+len(skip))
		for i, s := range skip {
			cx.PollAt(int64(i))
			if s == k {
				continue keys
			}
		}
		d, ok := cx.GetOwnProperty(from, k)
		if !ok || !d.Enumerable() {
			continue
		}
		val := d.Value()
		if d.IsAccessor() || heap.ObjectClass(from) == heap.ClassProxy {
			val = cx.getProp(from, k, heap.RawObjectValue(from))
		}
		cx.CreateDataPropertyOrThrow(dst, k, val)
	}
}

// setupClass makes the function ctor a class constructor that extends parent,
// which is hole for a class without an extends clause. It returns the prototype object.
func (cx *ExecutionContext) setupClass(ctor *heap.Object, parent heap.Value) *heap.Object {
	protoParent := cx.Intrinsic(heap.IntrinsicObjectPrototype)
	ctorParent := cx.Intrinsic(heap.IntrinsicFunctionPrototype)
	if !parent.IsHole() {
		switch {
		case parent.IsNull():
			protoParent = nil
		case !parent.IsCallable() || !cx.IsConstructor(heap.ValueRawObject(parent)):
			cx.ThrowTypeError("class extends value " + cx.DisplayString(parent) + " is not a constructor or null")
		default:
			p := cx.GetV(parent, cx.Key(heap.KeyPrototype))
			switch {
			case p.IsObject():
				protoParent = heap.ValueRawObject(p)
			case p.IsNull():
				protoParent = nil
			default:
				cx.ThrowTypeError("class extends value does not have valid prototype property")
			}
			ctorParent = heap.ValueRawObject(parent)
		}
	}
	proto := cx.NewObject(protoParent)
	fn := heap.ObjectStartMaterialized(ctor, heap.RealmShapeFor(cx.realmPart, ctorParent))
	fn.SetHome(proto)
	code := fn.Code()
	heap.SpaceAdd(cx.space, ctor, cx.Key(heap.KeyLength), heap.Number(float64(code.Length())), heap.FlagConfigurable)
	heap.SpaceAdd(cx.space, ctor, cx.Key(heap.KeyName), cx.NewString(code.Name()), heap.FlagConfigurable)
	heap.SpaceAdd(cx.space, ctor, cx.Key(heap.KeyPrototype), heap.RawObjectValue(proto), 0)
	heap.SpaceAdd(cx.space, proto, cx.Key(heap.KeyConstructor), heap.RawObjectValue(ctor), heap.FlagsHidden)
	return proto
}

// IsConstructor implements IsConstructor.
func (cx *ExecutionContext) IsConstructor(f *heap.Object) bool {
	return heap.ObjectFn(f) != nil && heap.ObjectFn(f).IsConstructor()
}

// Call calls the callable object f.
func (cx *ExecutionContext) Call(f *heap.Object, this heap.Value, args ...heap.Value) heap.Value {
	return cx.callOnStack(f, this, args)
}

// CallElementList returns a copy of the elements of arr if they can all be read directly,
// throwing RangeError when a provably side-effect-free array exceeds MaxCallArgs.
func (cx *ExecutionContext) CallElementList(arr heap.Value) ([]heap.Value, bool) {
	if !arr.IsObject() {
		return nil, false
	}
	o := heap.ValueRawObject(arr)
	if heap.ObjectElementsPlain(o) {
		if heap.ObjectElemCount(o) > MaxCallArgs {
			cx.ThrowRangeError("too many arguments")
		}
		return o.ElementList()
	}
	if !heap.ObjectIsSparse(o) && heap.ObjectHolesAreAbsent(o) && heap.ObjectLength(o) > MaxCallArgs {
		cx.ThrowRangeError("too many arguments")
	}
	return nil, false
}

// CallWithArray calls f with a snapshot of the elements of arr if they can all be read directly.
func (cx *ExecutionContext) CallWithArray(f *heap.Object, this, arr heap.Value) (heap.Value, bool) {
	if !arr.IsObject() {
		return heap.Undefined, false
	}
	var ta *heap.TypedArray
	var n int
	if heap.ObjectClass(heap.ValueRawObject(arr)) == heap.ClassTypedArray {
		lr := heap.RealmLookup(cx.realmPart, heap.ValueRawObject(arr), cx.Key(heap.KeyLength))
		if lr.Kind() != heap.LookupSlot {
			return heap.Undefined, false
		}
		_, getter, _ := heap.SpaceReadNamedSlot(cx.space, heap.ValueRawObject(arr), lr.Holder(), lr.Prop(), nil)
		if getter != cx.Intrinsic(heap.IntrinsicTypedArrayPrototypeLengthGetter) {
			return heap.Undefined, false
		}
		ta = heap.ObjectExtState(heap.ValueRawObject(arr)).(*heap.TypedArray)
		if ta.ElementType().IsBigInt() {
			return heap.Undefined, false
		}
		n, _ = ta.Length()
		if n > MaxCallArgs {
			cx.ThrowRangeError("too many arguments")
		}
		if heap.PollerInterrupted(&cx.space.Poller) {
			cx.Poll()
		}
	} else {
		o := heap.ValueRawObject(arr)
		if heap.ObjectElementsPlain(o) {
			n = heap.ObjectElemCount(o)
			if n > MaxCallArgs {
				cx.ThrowRangeError("too many arguments")
			}
		} else if !heap.ObjectIsSparse(o) && heap.ObjectHolesAreAbsent(o) {
			if heap.ObjectLength(o) > MaxCallArgs {
				cx.ThrowRangeError("too many arguments")
			}
			return heap.Undefined, false
		} else {
			return heap.Undefined, false
		}
	}
	base := cx.sp
	if fn := heap.ObjectFn(f); fn != nil && fn.Bound() == nil && fn.Info() == nil && !fn.IsClassConstructor() &&
		!fn.Code().IsGenerator() && !fn.Code().IsAsync() && !heap.PollerInterrupted(&cx.space.Poller) && len(cx.frames) < maxFrames {
		// A plain closure gets its arguments written once, where its frame starts.
		cx.ensureStack(base + n + fn.Code().Nregs() + 1)
		if ta != nil {
			heap.RealmCopyTypedArrayTo(cx.realmPart, cx.stack[base:base+n], ta)
		} else {
			heap.PollerCopyElementsTo(&cx.space.Poller, cx.stack[base:base+n], heap.ValueRawObject(arr))
		}
		cx.pushFrame(f, this, base, n, 0, false, nil)
		r := cx.run(len(cx.frames)-1, fn.Code().Realm())
		cx.sp = base
		return r, true
	}
	cx.ensureStack(base + n)
	if ta != nil {
		heap.RealmCopyTypedArrayTo(cx.realmPart, cx.stack[base:base+n], ta)
	} else {
		heap.PollerCopyElementsTo(&cx.space.Poller, cx.stack[base:base+n], heap.ValueRawObject(arr))
	}
	cx.sp = base + n
	var r heap.Value
	if fn := heap.ObjectFn(f); fn != nil && fn.Info() != nil && !heap.PollerInterrupted(&cx.space.Poller) {
		// A native function needs none of the other checks of callSlow.
		r = cx.callNative(f, this, cx.stack[base:base+n:base+n], nil)
	} else {
		r = cx.callSlow(f, this, cx.stack[base:base+n:base+n], false, nil)
	}
	cx.sp = base
	return r, true
}

// CallValue calls f, which must be callable, or throws a TypeError.
func (cx *ExecutionContext) CallValue(f, this heap.Value, args ...heap.Value) heap.Value {
	if !f.IsCallable() {
		cx.ThrowTypeError(cx.DisplayString(f) + " is not a function")
	}
	return cx.callOnStack(heap.ValueRawObject(f), this, args)
}

// callOnStack calls f with a copy of args on the agent stack, so that args does not escape.
func (cx *ExecutionContext) callOnStack(f *heap.Object, this heap.Value, args []heap.Value) heap.Value {
	n := len(args)
	if n > MaxCallArgs {
		cx.ThrowRangeError("too many arguments")
	}
	base := cx.sp
	if fn := heap.ObjectFn(f); fn != nil && fn.Bound() == nil && fn.Info() == nil && !fn.IsClassConstructor() &&
		!fn.Code().IsGenerator() && !fn.Code().IsAsync() && !heap.PollerInterrupted(&cx.space.Poller) && len(cx.frames) < maxFrames {
		// A plain closure gets its arguments written once, where its frame starts.
		cx.ensureStack(base + n + fn.Code().Nregs() + 1)
		Copy(cx, cx.stack[base:], args)
		cx.pushFrame(f, this, base, n, 0, false, nil)
		r := cx.run(len(cx.frames)-1, fn.Code().Realm())
		cx.sp = base
		return r
	}
	cx.ensureStack(base + n)
	Copy(cx, cx.stack[base:], args)
	cx.sp = base + n
	var r heap.Value
	if fn := heap.ObjectFn(f); fn != nil && fn.Info() != nil && !heap.PollerInterrupted(&cx.space.Poller) {
		// A native function needs none of the other checks of callSlow.
		r = cx.callNative(f, this, cx.stack[base:base+n:base+n], nil)
	} else {
		r = cx.callSlow(f, this, cx.stack[base:base+n:base+n], false, nil)
	}
	cx.sp = base
	return r
}

// callSlow calls f with any kind of callee. With isNew set, this is the object under construction.
func (cx *ExecutionContext) callSlow(f *heap.Object, this heap.Value, args []heap.Value, isNew bool, newTarget *heap.Object) heap.Value {
	if validateExec {
		defer cx.releaseArgs(cx.holdArgs(args))
	}
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	fn := heap.ObjectFn(f)
	if fn == nil {
		cx.ThrowTypeError(cx.DisplayString(heap.RawObjectValue(f)) + " is not a function")
	}
	if fn.Bound() != nil {
		return cx.callBound(f, args)
	}
	if fn.Info() != nil {
		return cx.callNative(f, this, args, nil)
	}
	c := fn.Code()
	if fn.IsClassConstructor() && !isNew && newTarget == nil {
		executionContextOf(c.Realm()).ThrowTypeError("class constructor " + wtf8.DisplayUTF8(c.Name()) + " cannot be invoked without 'new'")
	}
	if c.IsGenerator() || c.IsAsync() {
		return cx.callCoroutine(f, this, args)
	}
	if len(cx.frames) >= maxFrames {
		cx.ThrowRangeError("maximum call stack size exceeded")
	}
	base := cx.sp
	cx.ensureStack(base + len(args) + c.Nregs() + 1)
	Copy(cx, cx.stack[base:], args)
	cx.pushFrame(f, this, base, len(args), 0, isNew, newTarget)
	r := cx.run(len(cx.frames)-1, c.Realm())
	cx.sp = base
	return r
}

// callBound calls the bound function f, unwrapping a chain of bound functions without recursion.
func (cx *ExecutionContext) callBound(f *heap.Object, args []heap.Value) heap.Value {
	head := f
	var this heap.Value
	boundTotal := 0
	for i, b := int64(0), heap.ObjectFn(f).Bound(); b != nil; i, b = i+1, heap.ObjectFn(f).Bound() {
		cx.PollAt(i)
		if k := len(b.Args()); k > MaxCallArgs-boundTotal {
			cx.ThrowRangeError("too many arguments")
		} else {
			boundTotal += k
		}
		f, this = b.Target(), b.This()
	}
	if boundTotal == 0 {
		return cx.callSlow(f, this, args, false, nil)
	}
	if len(args) > MaxCallArgs-boundTotal {
		cx.ThrowRangeError("too many arguments")
	}
	// The combined arguments go on the stack above its top in a single allocation.
	// args may start at base, so move it up before the bound arguments are written.
	base := cx.sp
	total := boundTotal + len(args)
	cx.ensureStack(base + total)
	s := cx.stack[base : base+total : base+total]
	if len(args) > 0 && &args[0] == &s[0] {
		CopyWithin(cx, s[boundTotal:], args, true)
	} else {
		Copy(cx, s[boundTotal:], args)
	}
	pos := boundTotal
	for i, cur := int64(0), head; cur != f; i++ {
		cx.PollAt(i)
		b := heap.ObjectFn(cur).Bound()
		if k := len(b.Args()); k > 0 {
			pos -= k
			Copy(cx, s[pos:], b.Args())
		}
		cur = b.Target()
	}
	cx.sp = base + total
	if validateExec {
		defer cx.releaseArgs(cx.holdArgs(s))
	}
	r := cx.callSlow(f, this, s, false, nil)
	cx.sp = base
	return r
}

// Construct implements Construct: new f(...args) with the given new.target.
func (cx *ExecutionContext) Construct(f *heap.Object, args []heap.Value, newTarget *heap.Object) *heap.Object {
	if len(args) > MaxCallArgs {
		cx.ThrowRangeError("too many arguments")
	}
	if validateExec {
		defer cx.releaseArgs(cx.holdArgs(args))
	}
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	head := f
	fn := heap.ObjectFn(f)
	boundTotal := 0
	for i, b := int64(0), fn.Bound(); b != nil; i, b = i+1, fn.Bound() {
		cx.PollAt(i)
		if k := len(b.Args()); k > MaxCallArgs-boundTotal {
			cx.ThrowRangeError("too many arguments")
		} else {
			boundTotal += k
		}
		if newTarget == f {
			newTarget = b.Target()
		}
		f = b.Target()
		fn = heap.ObjectFn(f)
	}
	if boundTotal > 0 {
		if len(args) > MaxCallArgs-boundTotal || int64(boundTotal)+int64(len(args)) > heap.MaxValueSliceLen() {
			cx.ThrowRangeError("too many arguments")
		}
		combined := MakeValues(cx, int64(boundTotal)+int64(len(args)))
		Copy(cx, combined[boundTotal:], args)
		pos := boundTotal
		for i, cur := int64(0), head; cur != f; i++ {
			cx.PollAt(i)
			b := heap.ObjectFn(cur).Bound()
			if k := len(b.Args()); k > 0 {
				pos -= k
				Copy(cx, combined[pos:], b.Args())
			}
			cur = b.Target()
		}
		args = combined
	}
	if fn.Info() != nil {
		r := cx.callNative(f, heap.Undefined, args, newTarget)
		if !r.IsObject() {
			cx.ThrowTypeError("constructor did not return an object")
		}
		return heap.ValueRawObject(r)
	}
	this := tdz
	if !fn.IsDerived() {
		proto := cx.GetPrototypeFromConstructor(newTarget, heap.IntrinsicObjectPrototype)
		this = heap.RawObjectValue(heap.NewInstance(heap.SpaceShapeForRealm(cx.space, proto, fn.Code().Realm())))
	}
	r := cx.callSlow(f, this, args, !fn.IsDerived(), newTarget)
	if !r.IsObject() {
		cx.ThrowTypeError("constructor did not return an object")
	}
	return heap.ValueRawObject(r)
}

// GetPrototypeFromConstructor implements GetPrototypeFromConstructor.
// A nil ctor selects defaultProto in the current realm.
func (cx *ExecutionContext) GetPrototypeFromConstructor(ctor *heap.Object, defaultProto heap.Intrinsic) *heap.Object {
	r := cx.realm
	if ctor != nil {
		if f := heap.ObjectFn(ctor); f != nil && f.Info() != nil && f.Info().HasFixedPrototype() {
			return heap.RealmIntrinsic(f.Info().Realm(), f.Info().Prototype())
		}
		if p := cx.GetV(heap.RawObjectValue(ctor), cx.Key(heap.KeyPrototype)); p.IsObject() {
			return heap.ValueRawObject(p)
		}
		r = cx.functionContext(ctor).realm
	}
	if heap.IntrinsicTemporalInstantPrototype <= defaultProto && defaultProto <= heap.IntrinsicIntlSegmenterPrototype {
		ns := r.context.Intrinsic(heap.IntrinsicTemporal)
		if defaultProto >= heap.IntrinsicIntlCollatorPrototype {
			ns = r.context.Intrinsic(heap.IntrinsicIntl)
		}
		if ns != nil {
			cx.InitLazyObject(ns)
		}
	}
	if proto := r.context.Intrinsic(defaultProto); proto != nil {
		return proto
	}
	panic("engine: uninitialized intrinsic prototype " + strconv.Itoa(int(defaultProto)))
}

// NewNative returns a function object of the native function f.
func (cx *ExecutionContext) NewNative(name wtf8.String, length int, f heap.Native) *heap.Object {
	return cx.NewNativeWithState(name, length, f, nil)
}

// NewNativeWithState returns a function object of the native function f whose internal slots are state.
// f finds them with [agent.ActiveNativeState].
func (cx *ExecutionContext) NewNativeWithState(name wtf8.String, length int, f heap.Native, state any) *heap.Object {
	return heap.RealmNewNativeWithState(cx.realmPart, name, length, f, state)
}

// shortcutFrame states how a shortcut accounts for the frame that calls of its function show.
type shortcutFrame uint8

const (
	// frameUndeclared is not a valid statement.
	frameUndeclared shortcutFrame = iota

	// FrameUnobservable says that nothing that the shortcut does can observe the frame: it
	// neither throws nor runs JavaScript or host code, and declines where the function may.
	FrameUnobservable

	// frameRecorded says that the selected method records its frame around what can observe it.
	frameRecorded
)

// shortcutPace states how a shortcut accounts for the interruptions that its function takes.
type shortcutPace uint8

const (
	// paceUndeclared is not a valid statement.
	paceUndeclared shortcutPace = iota

	// PaceShort says that the function takes no interruption where the shortcut does not
	// decline: it does a bounded number of operations on its operands.
	PaceShort

	// PacePolled says that the shortcut can run for a time that depends on the script, and
	// checks for an interruption as often as the function.
	PacePolled
)

// ShortcutContract states what the forms of a native function that its callers use instead of
// calling it preserve of the call. The function shows a frame.
type ShortcutContract struct {
	Frame shortcutFrame
	Pace  shortcutPace
}

// numberKernel1 and numberKernel2 compute a function of one or two numbers. They neither throw
// nor run code.
type (
	numberKernel1 func(x float64) float64
	numberKernel2 func(x, y float64) float64
)

const (
	extremumNone heap.Extremum = iota
	ExtremumMin
	ExtremumMax
)

// SetExtremum says that the native function f is Math.min or Math.max, as e names. The contract of
// its number kernels holds for what the interpreter computes.
func (ag *agent) SetExtremum(f *heap.Object, e heap.Extremum) {
	heap.ObjectFn(f).SetExtremum(e)
}

// SetFrameless makes calls of the native function f show no frame: stack traces leave them out,
// and the caller of a function that f calls is the one that called f.
func (ag *agent) SetFrameless(f *heap.Object) {
	heap.ObjectFn(f).SetFrameless()
}

// methodKernel0, methodKernel1 and methodKernel2 compute a function for its this value and no,
// one or two arguments. They neither throw nor run code, and report false when the function has
// to be called instead.
type (
	methodKernel0 func(q quiet.Context, this heap.Value) (heap.Value, bool)
	methodKernel1 func(q quiet.Context, this, x heap.Value) (heap.Value, bool)
	methodKernel2 func(q quiet.Context, this, x, y heap.Value) (heap.Value, bool)
)

// NewNativeConstructor returns a function object of the native function f that can be called with new.
// f learns the constructor it is constructing for from [agent.GetNewTarget].
func (cx *ExecutionContext) NewNativeConstructor(name wtf8.String, length int, f heap.Native) *heap.Object {
	return cx.NewNativeConstructorWithState(name, length, f, nil)
}

// NewNativeConstructorWithState returns a constructor function object of the native function f
// whose internal slots are state.
func (cx *ExecutionContext) NewNativeConstructorWithState(name wtf8.String, length int, f heap.Native, state any) *heap.Object {
	o := cx.NewNativeWithState(name, length, f, state)
	heap.ObjectFn(o).SetConstructor(true)
	return o
}

// NewNativeConstructorWithProto returns a constructor function object of the native function f
// whose prototype is proto.
func (cx *ExecutionContext) NewNativeConstructorWithProto(proto *heap.Object, name wtf8.String, length int, f heap.Native) *heap.Object {
	return cx.NewNativeConstructorWithProtoAndState(proto, name, length, f, nil)
}

// NewNativeConstructorWithProtoAndState returns a constructor function object of the native
// function f whose prototype is proto and whose internal slots are state.
func (cx *ExecutionContext) NewNativeConstructorWithProtoAndState(proto *heap.Object, name wtf8.String, length int, f heap.Native, state any) *heap.Object {
	o := heap.RealmNewNativeWithProtoAndState(cx.realmPart, proto, name, length, f, state)
	heap.ObjectFn(o).SetConstructor(true)
	return o
}

// DefineConstructorPrototype defines the property prototype of the constructor c, which
// NewNativeConstructor returned in the current realm, as the intrinsic id, which the property
// then holds for good.
func (cx *ExecutionContext) DefineConstructorPrototype(c *heap.Object, id heap.Intrinsic) {
	cx.Define(c, cx.Key(heap.KeyPrototype), heap.RawObjectValue(cx.Intrinsic(id)), 0)
	heap.ObjectFn(c).SetFixedPrototype(id)
}

// GetNewTarget implements GetNewTarget for the running native function: it returns the
// constructor the function is being constructed for, or nil when it was called.
func (ag *agent) GetNewTarget() *heap.Object {
	if n := len(ag.natives); n > 0 {
		return ag.natives[n-1].newTarget
	}
	return nil
}

// activeNative returns the active function object of the running native code, which is a native
// function or a proxy. It is another one while that code calls functions.
func (ag *agent) activeNative() *heap.Object {
	return ag.natives[len(ag.natives)-1].f
}

// ActiveNativeState returns the internal slots of the active native function.
func (ag *agent) ActiveNativeState() any {
	return heap.ObjectExtState(ag.activeNative())
}

// findScope returns the innermost of the depth innermost dynamic scopes of the running
// function cl that has the variable key, or nil.
func (cx *ExecutionContext) findScope(cl *heap.Object, key *heap.Object, depth int) *heap.Object {
	k := heap.NamedKey(key)
	for _, scopes := range [...][]*heap.Object{cx.frames[len(cx.frames)-1].scopes, heap.ObjectFn(cl).CapturedScopes()} {
		for _, o := range slices.Backward(scopes) {
			if depth == 0 {
				return nil
			}
			depth--
			if !cx.HasProperty(o, k) {
				continue
			}
			if heap.ObjectClass(o) == heap.ClassEvalScope {
				return o
			}
			if u := cx.getProp(o, heap.NamedKey(cx.WellKnownSymbol(heap.SymbolUnscopables)), heap.RawObjectValue(o)); u.IsObject() {
				if heap.ToBoolean(cx.getProp(heap.ValueRawObject(u), k, u)) {
					continue
				}
			}
			return o
		}
	}
	return nil
}

// openScopes returns a copy of the dynamic scopes that are open in the running function cl,
// innermost last, or nil when none are.
func (ag *agent) openScopes(cl *heap.Object) *[]*heap.Object {
	scopes := slices.Concat(heap.ObjectFn(cl).CapturedScopes(), ag.frames[len(ag.frames)-1].scopes)
	if len(scopes) == 0 {
		return nil
	}
	return &scopes
}

// getScoped implements GetBindingValue of the object environment record of the dynamic scope o.
func (cx *ExecutionContext) getScoped(o *heap.Object, key *heap.Object, strict bool) heap.Value {
	k := heap.NamedKey(key)
	if !cx.HasProperty(o, k) {
		if strict {
			cx.ThrowReferenceError(wtf8.DisplayUTF8(heap.ObjectRawString(key)) + " is not defined")
		}
		return heap.Undefined
	}
	return cx.getProp(o, k, heap.RawObjectValue(o))
}

// setScoped writes to a dynamic scope or performs PutValue on an unresolvable reference.
func (cx *ExecutionContext) setScoped(o *heap.Object, key *heap.Object, val heap.Value, strict bool) {
	k := heap.NamedKey(key)
	if o == heap.ValueRawObject(heap.Null) {
		if strict {
			cx.ThrowReferenceError(wtf8.DisplayUTF8(heap.ObjectRawString(key)) + " is not defined")
		}
		r := cx.realm
		cx.setProp(heap.RealmGlobal(&r.realmPart), k, val, heap.RawObjectValue(heap.RealmGlobalThis(&r.realmPart)))
		return
	}
	if !cx.HasProperty(o, k) && strict {
		cx.ThrowReferenceError(wtf8.DisplayUTF8(heap.ObjectRawString(key)) + " is not defined")
	}
	if !cx.setProp(o, k, val, heap.RawObjectValue(o)) && strict {
		cx.throwReadOnly(heap.RawObjectValue(o), k)
	}
}

// deleteName deletes the global variable key.
func (cx *ExecutionContext) deleteName(key *heap.Object) bool {
	r := cx.realm
	if _, ok := heap.ObjectShape(heap.RealmGlobalLex(&r.realmPart)).Lookup(key); ok {
		return false
	}
	g := heap.RealmGlobal(&r.realmPart)
	if p, ok := heap.ObjectShape(g).Lookup(key); ok {
		if !cx.deleteOwnSlot(g, key, p) {
			return false
		}
		heap.RealmClearCanonicalGlobal(cx.realmPart, key)
		return true
	}
	if spec, id, pending := heap.RealmPendingBuiltinGlobal(cx.realmPart, key); pending {
		if spec.Flags&heap.FlagConfigurable == 0 {
			return false
		}
		heap.RealmClearCanonicalGlobalID(cx.realmPart, id)
		return true
	}
	// An inherited HasBinding check can create a lexical binding or an own global property.
	k := heap.NamedKey(key)
	if !cx.Quiet().Delegates(g) || !cx.HasProperty(g, k) {
		return true
	}
	if _, ok := heap.ObjectShape(heap.RealmGlobalLex(&r.realmPart)).Lookup(key); ok {
		return false
	}
	return cx.DeleteProp(g, k)
}

// BoundFunctionCreate implements BoundFunctionCreate. It copies args.
func (cx *ExecutionContext) BoundFunctionCreate(target *heap.Object, this heap.Value, args []heap.Value) *heap.Object {
	s := heap.SpaceShapeForRealm(cx.space, cx.ProtoOf(target), heap.ObjectShape(target).Realm())
	return heap.NewBoundFunction(s, target, this, args)
}
