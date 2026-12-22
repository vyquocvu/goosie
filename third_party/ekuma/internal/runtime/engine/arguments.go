// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// argumentsMap is the parameter map of a mapped arguments object.
type argumentsMap struct {
	// params holds, by index, the storage of the parameter that the index property is mapped to,
	// or nil for a property that is not mapped. The slot of a mapped property holds undefined, so
	// that it does not keep a value alive that the parameter no longer has.
	params []*heap.Upvalue
}

// forwardedArguments returns the arguments object shared by forwarding calls in the running frame.
func (cx *ExecutionContext) forwardedArguments(argsReg int32) heap.Value {
	fr := &cx.frames[len(cx.frames)-1]
	regs := cx.frameRegs(fr)
	if regs[argsReg].IsUndefined() {
		// Only functions with a simple parameter list forward their arguments.
		regs[argsReg] = heap.RawObjectValue(cx.newArguments(fr, !fr.fp.Strict()))
	}
	return regs[argsReg]
}

// newArguments returns the arguments object of the frame fr.
// A mapped object links the indices below both the argument count and the parameter count to the parameters.
func (cx *ExecutionContext) newArguments(fr *frame, mapped bool) *heap.Object {
	cx.Intrinsic(heap.IntrinsicArrayPrototypeValues)
	o := heap.RealmNewArgumentsObject(cx.realmPart, cx.frameRegs(fr)[:min(fr.argc, fr.fp.Nparams())], cx.extraArgs(fr))
	if !mapped {
		if heap.RealmStrictCallee(&cx.realm.realmPart).IsUndefined() {
			// An accessor pair is never changed in place, so the objects share it.
			throwTypeError := cx.Intrinsic(heap.IntrinsicThrowTypeError)
			heap.RealmSetStrictCallee(&cx.realm.realmPart, heap.NewAccessor(throwTypeError, throwTypeError))
		}
		heap.SpaceAdd(cx.space, o, cx.Key(heap.KeyCallee), heap.RealmStrictCallee(&cx.realm.realmPart), heap.FlagAccessor)
		return o
	}
	if n := min(fr.argc, fr.fp.Nparams()); n > 0 {
		m := &argumentsMap{
			params: make([]*heap.Upvalue, n),
		}
		shadowed := fr.fp.ShadowedParams
		for i := range n {
			cx.PollAt(int64(i))
			if i < len(shadowed) && shadowed[i] {
				continue
			}
			m.params[i] = cx.captureRegister(fr, i)
			heap.RealmAddMappedElement(cx.realmPart, o, uint32(i))
		}
		heap.ObjectSetExtState(o, m)
	}
	heap.SpaceAdd(cx.space, o, cx.Key(heap.KeyCallee), heap.RawObjectValue(fr.cl), heap.FlagsHidden)
	return o
}

// mappedParam returns the storage of the parameter that the index property i of o is mapped to,
// or nil when o is not an arguments object that maps i.
func mappedParam(o *heap.Object, i uint32) *heap.Upvalue {
	if heap.ObjectClass(o) != heap.ClassArguments {
		return nil
	}
	m, _ := heap.ObjectExtState(o).(*argumentsMap)
	if m == nil || int64(i) >= int64(len(m.params)) {
		return nil
	}
	return m.params[i]
}

// defineMappedArgument implements [[DefineOwnProperty]] of an arguments exotic object
// for the index i, which is mapped to the parameter u.
func (cx *ExecutionContext) defineMappedArgument(o *heap.Object, i uint32, u *heap.Upvalue, d heap.PropDesc) bool {
	m := heap.ObjectExtState(o).(*argumentsMap)
	// The ordinary definition validates against the value in the slot.
	p, ok := heap.ObjectShape(o).Lookup(heap.RealmIndexName(cx.realmPart, i))
	if validateExec && !ok {
		panic("engine: mapped argument missing from shape")
	}
	heap.ObjectStoreMapped(o, p, u.Get())
	readOnly := d.HasWritable() && !d.Writable()
	if d.IsData() && !d.HasValue() && readOnly {
		d.SetValue(u.Get())
	}
	m.params[i] = nil
	if !cx.defineOwnProperty(o, heap.IndexKey(i), d) {
		m.params[i] = u
		heap.ObjectStoreMapped(o, p, heap.Undefined)
		return false
	}
	if d.IsAccessor() {
		return true
	}
	if d.HasValue() {
		u.Set(d.Value())
	}
	if !readOnly {
		m.params[i] = u
		heap.ObjectStoreMapped(o, p, heap.Undefined)
	}
	return true
}

// deleteMappedArgument implements [[Delete]] of an arguments exotic object for the index i,
// which is mapped to a parameter.
func (cx *ExecutionContext) deleteMappedArgument(o *heap.Object, i uint32) bool {
	key := heap.RealmIndexName(cx.realmPart, i)
	p, ok := heap.ObjectShape(o).Lookup(key)
	if validateExec && !ok {
		panic("engine: mapped argument missing from shape")
	}
	if p.Flags()&heap.FlagConfigurable == 0 {
		return false
	}
	heap.SpaceRemove(cx.space, o, key)
	heap.ObjectExtState(o).(*argumentsMap).params[i] = nil
	return true
}
