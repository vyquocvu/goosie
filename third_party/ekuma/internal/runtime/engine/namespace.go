// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"slices"

	"github.com/hajimehoshi/ekuma/internal/modulegraph"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// moduleNamespace holds the internal slots of a module namespace exotic object.
type moduleNamespace struct {
	module *Module

	// keys are the [[Exports]] as property keys, sorted in code unit order.
	keys []heap.PropKey

	// targets holds the resolved binding of each of keys.
	targets []modulegraph.Resolution[*Module]

	// index maps a key to its index in keys.
	index map[heap.PropKey]int

	// deferred is the [[Deferred]]: the module is evaluated when the exports are first used.
	deferred bool

	// evaluated caches that a deferred namespace's module has finished synchronous evaluation
	// without error, so subsequent export accesses skip evaluateModuleSync.
	evaluated bool
}

// getNamespace implements GetModuleNamespace for the evaluation phase.
func (m *Module) getNamespace() *heap.Object {
	if m.namespace == nil {
		m.namespace = m.newNamespace(false)
	}
	return m.namespace
}

// getDeferredNamespace implements GetModuleNamespace for the defer phase.
func (m *Module) getDeferredNamespace() *heap.Object {
	if m.deferredNamespace == nil {
		m.deferredNamespace = m.newNamespace(true)
	}
	return m.deferredNamespace
}

// newNamespace collects the exports for the requested phase and implements ModuleNamespaceCreate.
func (m *Module) newNamespace(deferred bool) *heap.Object {
	cx := &m.ref.realm.context
	var pacer poll.Pacer
	exports := m.node.Exports(cx)
	if deferred {
		exports = slices.DeleteFunc(exports, func(e modulegraph.Export[*Module]) bool {
			pacer.Step(cx)
			return e.Name == "then"
		})
	}
	if int64(len(exports))+1 > heap.MaxValueSliceLen() {
		cx.ThrowRangeError("invalid array length")
	}
	ns := &moduleNamespace{
		module:   m,
		keys:     make([]heap.PropKey, len(exports)),
		targets:  make([]modulegraph.Resolution[*Module], len(exports)),
		index:    make(map[heap.PropKey]int, len(exports)),
		deferred: deferred,
	}
	for i, e := range exports {
		pacer.Step(cx)
		k := cx.ToPropertyKey(heap.ObjectValue(cx.Intern(wtf8.String(e.Name))))
		ns.keys[i] = k
		ns.targets[i] = e.Resolution
		ns.index[k] = i
	}
	o := heap.NewNamespaceObject(heap.SpaceRootShape(cx.space, nil, cx.realmPart, heap.DelegatedRoot), ns)
	tag := wtf8.String("Module")
	if deferred {
		tag = "Deferred Module"
	}
	heap.SpaceAdd(cx.space, o, cx.WellKnownSymbol(heap.SymbolToStringTag), cx.NewString(tag), 0)
	return o
}

func namespaceOf(o *heap.Object) *moduleNamespace {
	return heap.ObjectExtState(o).(*moduleNamespace)
}

// isNamespaceExportKey reports whether k is a key that the module namespace object o
// handles as an export name, which is not what IsSymbolLikeNamespaceKey says.
func (ag *agent) isNamespaceExportKey(o *heap.Object, k heap.PropKey) bool {
	if k.IsSymbol() {
		return false
	}
	return !namespaceOf(o).deferred || k.Key() != ag.Key(heap.KeyThen)
}

// namespaceExports implements GetModuleExportsList: it returns the namespace data of the
// module namespace object o, evaluating the module of a deferred one.
func (cx *ExecutionContext) namespaceExports(o *heap.Object) *moduleNamespace {
	ns := namespaceOf(o)
	if ns.deferred && !ns.evaluated {
		cx.evaluateModuleSync(ns.module)
		if !ns.module.isCyclic() || ns.module.isSCCEvaluated() {
			ns.evaluated = true
		}
	}
	return ns
}

func (cx *ExecutionContext) namespaceBindingValue(ns *moduleNamespace, k heap.PropKey, i int) heap.Value {
	r := ns.targets[i]
	switch r.Binding {
	case modulegraph.BindingNamespace:
		return heap.RawObjectValue(r.Module.getNamespace())
	case modulegraph.BindingDeferredNamespace:
		return heap.RawObjectValue(r.Module.getDeferredNamespace())
	case modulegraph.BindingSource:
		if r.Module.source == nil {
			cx.ThrowReferenceError("the module source of '" + wtf8.DisplayUTF8(cx.KeyString(k)) + "' is not available")
		}
		return heap.RawObjectValue(r.Module.source)
	}
	v := r.Module.env[r.Binding].Get()
	if heap.ValueRawObject(v) == tdzObject {
		cx.ThrowReferenceError("cannot access '" + wtf8.DisplayUTF8(cx.KeyString(k)) + "' before initialization")
	}
	return v
}

// namespaceGet implements [[Get]] of the module namespace object o for an export key.
func (cx *ExecutionContext) namespaceGet(o *heap.Object, k heap.PropKey) heap.Value {
	ns := cx.namespaceExports(o)
	i, ok := ns.index[k]
	if !ok {
		return heap.Undefined
	}
	return cx.namespaceBindingValue(ns, k, i)
}

// namespaceHas implements [[HasProperty]] of the module namespace object o for an export key.
func (cx *ExecutionContext) namespaceHas(o *heap.Object, k heap.PropKey) bool {
	_, ok := cx.namespaceExports(o).index[k]
	return ok
}

// namespaceGetOwnProperty implements [[GetOwnProperty]] of the module namespace object o
// for an export key.
func (cx *ExecutionContext) namespaceGetOwnProperty(o *heap.Object, k heap.PropKey) (heap.PropDesc, bool) {
	ns := cx.namespaceExports(o)
	i, ok := ns.index[k]
	if !ok {
		return heap.PropDesc{}, false
	}
	return heap.DataDesc(cx.namespaceBindingValue(ns, k, i), heap.FlagEnumerable|heap.FlagWritable), true
}

// namespaceDefineOwnProperty implements [[DefineOwnProperty]] of the module namespace object o
// for an export key.
func (cx *ExecutionContext) namespaceDefineOwnProperty(o *heap.Object, k heap.PropKey, d heap.PropDesc) bool {
	cur, ok := cx.namespaceGetOwnProperty(o, k)
	if !ok {
		return false
	}
	if d.Configurable() {
		return false
	}
	if d.HasEnumerable() && !d.Enumerable() {
		return false
	}
	if d.IsAccessor() {
		return false
	}
	if d.HasWritable() && !d.Writable() {
		return false
	}
	if d.HasValue() {
		return heap.SameValue(cx, d.Value(), cur.Value())
	}
	return true
}

// namespaceOwnKeys implements [[OwnPropertyKeys]] of the module namespace object o.
func (cx *ExecutionContext) namespaceOwnKeys(o *heap.Object) []heap.PropKey {
	exports := cx.namespaceExports(o).keys
	n := int64(len(exports)) + int64(heap.ObjectShape(o).Count())
	if n > heap.MaxValueSliceLen() {
		cx.ThrowRangeError("invalid array length")
	}
	keys := make([]heap.PropKey, len(exports), n)
	Copy(cx, keys, exports)
	for i, k := range heap.ObjectShape(o).Keys() {
		cx.PollAt(int64(i))
		if heap.ObjectKind(k) == heap.KindSymbol && heap.ObjectClass(k) != heap.ClassPrivateName {
			keys = append(keys, heap.NamedKey(k))
		}
	}
	return keys
}

// namespaceDelete implements [[Delete]] of the module namespace object o for an export key.
func (cx *ExecutionContext) namespaceDelete(o *heap.Object, k heap.PropKey) bool {
	return !cx.namespaceHas(o, k)
}
