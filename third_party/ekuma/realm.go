// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
)

// Realm is a realm of a [VM]: a global object with its own standard built-in objects.
//
// The realms of a VM share its promise jobs, settings and other state, except for their
// global objects and built-in objects. Values may pass between realms. A realm is not a
// security boundary: an object of a realm gives access to the built-in objects of its realm.
type Realm struct {
	vm *VM
	cx *engine.ExecutionContext
}

// InitialRealm returns the realm created with vm, in which the methods of vm operate.
func (vm *VM) InitialRealm() *Realm {
	vm.initIfNeeded()
	return vm.initialRealm
}

// Global returns the global object of the initial realm.
func (vm *VM) Global() Value {
	vm.initIfNeeded()
	return vm.initialRealm.Global()
}

// NewRealm returns a new realm of vm.
func (vm *VM) NewRealm() *Realm {
	vm.initIfNeeded()
	return vm.realmOf(vm.e.CreateRealm(builtin.Install))
}

// realmOf returns the public realm for cx.
func (vm *VM) realmOf(cx *engine.ExecutionContext) *Realm {
	if pr, ok := cx.RealmHostDefined().(*Realm); ok {
		return pr
	}
	pr := &Realm{
		vm: vm,
		cx: cx,
	}
	cx.SetRealmHostDefined(pr)
	return pr
}

func (r *Realm) checkInit() {
	if r == nil || r.vm == nil || r.cx == nil {
		panic("ekuma: uninitialized Realm")
	}
}

func (r *Realm) context() *engine.ExecutionContext {
	r.checkInit()
	r.vm.initIfNeeded()
	return r.cx
}

// Global returns the global object of r.
func (r *Realm) Global() Value {
	return Value{
		value: r.context().GlobalObject(),
		realm: r,
	}
}

// ValueOf is like [VM.ValueOf], but the objects that it creates belong to r.
func (r *Realm) ValueOf(x any) Value {
	return enterValueOf(nil, r, true, x)
}

// FuncOf is like [VM.FuncOf], but the function belongs to and runs in r.
// Error objects created for errors returned by f as described in [Func] belong to r.
func (r *Realm) FuncOf(name string, f Func) Value {
	return Value{
		value: funcOf(r.context(), name, f),
		realm: r,
	}
}

// NewArrayBuffer is like [VM.NewArrayBuffer], but the ArrayBuffer belongs to r.
func (r *Realm) NewArrayBuffer(b []byte) Value {
	cx := r.context()
	if len(b) > limits.MaxBufferLength {
		panic("ekuma: NewArrayBuffer: the slice is too long for an ArrayBuffer")
	}
	proto := cx.Intrinsic(value.IntrinsicArrayBufferPrototype)
	return Value{
		value: value.ObjectValue(cx.NewHostArrayBufferObject(proto, b)),
		realm: r,
	}
}

// NewPromise returns a new pending promise of r and the resolver that settles it.
func (r *Realm) NewPromise() (Value, *PromiseResolver) {
	cx := r.context()
	c := cx.NewIntrinsicPromiseCapability()
	return Value{
		value: c.Promise(),
		realm: r,
	}, &PromiseResolver{
		realm: r,
		c:     c,
	}
}

// ParseScript parses src as the source text of a script of r. name identifies the script in error
// messages and stack traces, and in the [ModuleRequest.ReferrerName] of its import() calls.
// The error is a [*SyntaxError] when src is not a valid script.
// If ctx stops parsing or binding, the VM becomes unusable.
func (r *Realm) ParseScript(ctx context.Context, name, src string) (*Script, error) {
	r.checkInit()
	es, err := pollContext(ctx, r.vm, func(poller poll.Poller) (*engine.Script, error) {
		return r.cx.ParseUTF8Script(poller, name, src)
	})
	if err != nil {
		return nil, err
	}
	return &Script{
		vm:    r.vm,
		realm: r,
		s:     es,
	}, nil
}

// BindScript returns the script of u for r: the script that [Realm.ParseScript] of r returns
// for the name and source text of u. Binding takes no context and always runs to completion;
// the context of [ParseUnboundScript] covers only the parse of u.
// BindScript panics when u is nil or a zero-value [UnboundScript].
func (r *Realm) BindScript(u *UnboundScript) *Script {
	cx := r.context()
	if u == nil || u.s == nil {
		panic("ekuma: BindScript: nil UnboundScript")
	}
	es := cx.BindScript(u.s)
	return &Script{
		vm:    r.vm,
		realm: r,
		s:     es,
	}
}

// ParseModule parses src as the source text of a module of r. name identifies the module in error
// messages and stack traces, and in the [ModuleRequest.ReferrerName] of its imports.
// The error is a [*SyntaxError] when src is not a valid module.
// If ctx stops parsing, the VM becomes unusable.
func (r *Realm) ParseModule(ctx context.Context, name, src string) (*Module, error) {
	r.checkInit()
	m := r.newModule(name)
	em, err := pollContext(ctx, r.vm, func(poller poll.Poller) (*engine.Module, error) {
		return r.cx.ParseModule(poller, name, src, m)
	})
	if err != nil {
		return nil, err
	}
	m.m = em
	return m, nil
}

// BindModule creates a fresh module record of u in r.
// BindModule panics when u is nil or a zero-value [UnboundModule].
func (r *Realm) BindModule(u *UnboundModule) *Module {
	cx := r.context()
	if u == nil || u.m == nil {
		panic("ekuma: BindModule: nil UnboundModule")
	}
	m := r.newModule(u.name)
	m.m = cx.BindModule(u.m, m)
	return m
}

// ParseJSONModule returns a JSON module of r: a module whose only export is default, with the
// value of src parsed as JSON in r, as the built-in JSON.parse does. Changes to the JSON global
// of r do not affect the result. The error is a [*ScriptError] holding a JavaScript SyntaxError
// when src is not valid JSON, or a RangeError when src exceeds the maximum string length.
// If ctx stops parsing, the VM becomes unusable.
func (r *Realm) ParseJSONModule(ctx context.Context, name, src string) (*Module, error) {
	r.checkInit()
	m := r.newModule(name)
	var em *engine.Module
	_, err := r.vm.runIn(ctx, r.cx, func() (value.Value, error) {
		var err error
		em, err = r.cx.ParseJSONModule(src, m)
		return value.Undefined, err
	})
	if err != nil {
		return nil, err
	}
	m.m = em
	return m, nil
}

// NewSyntheticModule returns a module of r with the given exports, including a default
// export if exports contains "default". The bindings are fixed at construction.
// It panics if an export name is invalid UTF-8 or exceeds the maximum string length,
// or if an exported value belongs to another VM.
func (r *Realm) NewSyntheticModule(name string, exports map[string]Value) *Module {
	realm, names, vals := enterSyncValueMap(nil, r, true, exports)
	return realm.newSyntheticModule(name, names, vals)
}

func (r *Realm) newSyntheticModule(name string, names []string, vals []Value) *Module {
	for _, exportName := range names {
		if len(exportName) > limits.MaxStringLength {
			panic("ekuma: NewSyntheticModule: export name too long")
		}
		if !utf8.ValidString(exportName) {
			panic("ekuma: NewSyntheticModule: invalid UTF-8 export name")
		}
	}
	bindings := make([]engine.SyntheticExport, len(names))
	for i, exportName := range names {
		bindings[i] = engine.SyntheticExport{
			Name:  exportName,
			Value: vals[i].value,
		}
	}
	m := r.newModule(name)
	m.m = r.cx.CreateSyntheticModule(bindings, m)
	return m
}

// NewDefaultExportSyntheticModule returns a module of r whose only export is default, with the value v.
// It panics if v belongs to another VM.
func (r *Realm) NewDefaultExportSyntheticModule(name string, v Value) *Module {
	realm := enterSyncValue(nil, r, true, v)
	return realm.newDefaultExportSyntheticModule(name, v)
}

func (r *Realm) newDefaultExportSyntheticModule(name string, v Value) *Module {
	m := r.newModule(name)
	m.m = r.cx.CreateDefaultExportSyntheticModule(v.value, m)
	return m
}

// newModule returns a [Module] of r without its module record.
func (r *Realm) newModule(name string) *Module {
	return &Module{
		vm:    r.vm,
		realm: r,
		name:  strings.Clone(name),
	}
}
