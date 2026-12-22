// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"slices"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// importCall implements EvaluateImportCall for the phase after the evaluation of the specifier
// and the options.
func (cx *ExecutionContext) importCall(specifier, options heap.Value, phase bytecode.Phase) heap.Value {
	ref := cx.activeScriptOrModule()
	c := cx.newIntrinsicCapability()
	var req ModuleRequest
	ok := cx.IfAbruptRejectPromise(c, func() {
		req.Specifier = cx.ToString(specifier)
		if options.IsUndefined() {
			return
		}
		if !options.IsObject() {
			cx.ThrowTypeError("the options of import() must be an object")
		}
		attrs := cx.Get(heap.ValueRawObject(options), heap.NamedKey(cx.Intern("with")))
		if attrs.IsUndefined() {
			return
		}
		if !attrs.IsObject() {
			cx.ThrowTypeError("the attributes of import() must be an object")
		}
		req.Attributes = cx.dynamicImportAttributes(heap.ValueRawObject(attrs))
	})
	if !ok {
		return heap.RawObjectValue(c.promise)
	}
	if cx.hasDetachedGlobal(cx.realm) {
		cx.RejectCapability(c, cx.NewError(ErrorKindError, "Cannot import module from an inactive context"))
		return heap.RawObjectValue(c.promise)
	}
	m, e, ok := cx.loadImportedModule(ref, req)
	if !ok {
		cx.RejectCapability(c, e)
		return heap.RawObjectValue(c.promise)
	}
	cx.continueDynamicImport(c, m, phase, false)
	return heap.RawObjectValue(c.promise)
}

// dynamicImportAttributes reads and validates the attributes of an import() call.
func (cx *ExecutionContext) dynamicImportAttributes(o *heap.Object) []bytecode.ImportAttribute {
	type entry struct {
		key   wtf8.String
		value heap.Value
	}
	var entries []entry
	for i, k := range cx.OwnKeys(o) {
		cx.pollAt(i)
		if k.IsSymbol() {
			continue
		}
		d, ok := cx.GetOwnProperty(o, k)
		if !ok || !d.Enumerable() {
			continue
		}
		entries = append(entries, entry{
			key:   cx.KeyString(k),
			value: cx.Get(o, k),
		})
	}
	// All attribute getters run before their values are checked.
	var attrs []bytecode.ImportAttribute
	for i, e := range entries {
		cx.pollAt(i)
		if !e.value.IsString() {
			cx.ThrowTypeError("the value of the import attribute '" + wtf8.DisplayUTF8(e.key) + "' must be a string")
		}
		attrs = append(attrs, bytecode.ImportAttribute{
			Key:   e.key,
			Value: e.value.String(),
		})
	}
	if !allImportAttributesSupported(attrs) {
		cx.ThrowTypeError("unsupported import attribute")
	}
	slices.SortFunc(attrs, func(a, b bytecode.ImportAttribute) int {
		return wtf8.Compare(cx, a.Key, b.Key)
	})
	return attrs
}

// continueDynamicImport implements ContinueDynamicImport for a module of the phase that loaded.
func (cx *ExecutionContext) continueDynamicImport(c *PromiseCapability, m *Module, phase bytecode.Phase, forShadowRealm bool) {
	if phase == bytecode.PhaseSource {
		if v, ok := cx.getModuleSource(m); ok {
			cx.ResolveCapability(c, v)
		} else {
			cx.RejectCapability(c, v)
		}
		return
	}
	load := cx.loadRequestedModules(m)
	cx.addNativeReaction(heap.ValueRawObject(load), func(cx *ExecutionContext, v heap.Value, rejected bool) {
		if rejected {
			cx.RejectCapability(c, v)
			return
		}
		if e, ok := cx.linkModule(m); !ok {
			cx.RejectCapability(c, e)
			return
		}
		var p heap.Value
		if phase == bytecode.PhaseDefer {
			deps := m.asyncTransitiveDependencies(cx, nil)
			if len(deps) == 0 {
				var ns *heap.Object
				if !cx.protect(func() {
					ns = m.getDeferredNamespace()
				}) {
					cx.RejectCapability(c, cx.takeThrown())
					return
				}
				cx.ResolveCapability(c, heap.RawObjectValue(ns))
				return
			}
			p = cx.evaluateAll(deps)
		} else {
			p = cx.evaluateModule(m)
		}
		cx.addNativeReaction(heap.ValueRawObject(p), func(cx *ExecutionContext, v heap.Value, rejected bool) {
			if rejected {
				cx.RejectCapability(c, v)
				return
			}
			var ns *heap.Object
			if !cx.protect(func() {
				if phase == bytecode.PhaseDefer {
					ns = m.getDeferredNamespace()
				} else {
					ns = m.getNamespace()
				}
			}) {
				cx.RejectCapability(c, cx.takeThrown())
				return
			}
			if forShadowRealm {
				// ExportGetter must receive the namespace even when it exports a callable then.
				cx.fulfillPromise(c.promise, heap.RawObjectValue(ns))
				return
			}
			cx.ResolveCapability(c, heap.RawObjectValue(ns))
		})
	})
}

// importMeta returns the object import.meta of the running module.
func (cx *ExecutionContext) importMeta() heap.Value {
	m := scriptOrModuleOf(cx.frames[len(cx.frames)-1].fp).module
	if m.meta == nil {
		// Reentrant reads during the host callback see the same object.
		mcx := &m.ref.realm.context
		m.meta = mcx.NewObject(nil)
		if f := cx.modules.meta; f != nil {
			keys, values := f(cx, m)
			cx.ResumeInterruption()
			for i, key := range keys {
				cx.PollAt(int64(i))
				mcx.CreateDataProperty(m.meta, key, values[i])
			}
		}
	}
	return heap.RawObjectValue(m.meta)
}

// importOp performs the instruction i, an [bytecode.OpImport] or an [bytecode.OpImportMeta], on
// the registers regs.
func (cx *ExecutionContext) importOp(regs []heap.Value, i *bytecode.Instr) heap.Value {
	if i.Op == bytecode.OpImportMeta {
		return cx.importMeta()
	}
	return cx.importCall(regs[i.B], regs[i.C], bytecode.Phase(regs[i.C+1].Number()))
}
