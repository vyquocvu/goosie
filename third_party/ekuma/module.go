// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma

import (
	"context"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Module is a module record of a [VM].
//
// Running a module involves three steps: [Module.LoadRequestedModules], [Module.Link] and
// [Module.Evaluate]. Each step first completes any unfinished prerequisites.
// [Module.Namespace] performs the first two steps. These methods may be called in any order;
// completed steps are not repeated. A call from inside the module loader that
// has to load a module that is still being loaded returns a [*ScriptError] holding a TypeError.
//
// Like [VM.AwaitJobs], [Module.Evaluate] returns [ErrRunning] if the VM is already
// running JavaScript. If a loader returns a module owned by another VM, the load
// panics and makes the loading VM unusable. The module's own VM remains usable.
//
// If a context stops a module operation, the VM becomes unusable.
// Only [Module.Name] remains available on the module.
type Module struct {
	vm    *VM
	realm *Realm
	m     *engine.Module
	name  string
}

// UnboundModule is a JavaScript source text module parsed for no particular VM.
// It is immutable and may be bound concurrently by separate VMs.
type UnboundModule struct {
	m    *engine.UnboundModule
	name string
}

// ParseUnboundModule parses src as the source text of a module for no particular VM.
// name identifies the bound module as in [Realm.ParseModule].
// The error is a [*SyntaxError] when src is not a valid module.
// If ctx stops parsing, the error is the cause of ctx.
func ParseUnboundModule(ctx context.Context, name, src string) (*UnboundModule, error) {
	name = strings.Clone(name)
	m, err := pollContext(ctx, nil, func(poller poll.Poller) (*engine.UnboundModule, error) {
		return engine.ParseUnboundModule(poller, name, src)
	})
	if err != nil {
		return nil, err
	}
	return &UnboundModule{
		m:    m,
		name: name,
	}, nil
}

// ModuleRequest is a request to load a module.
type ModuleRequest struct {
	// Realm is the realm of the code requesting the import.
	//
	// For import() in code that the indirect eval or the Function constructor of another
	// realm created, Realm and ReferrerName are those of the script or module that called
	// eval or Function, while the promise of import() belongs to the other realm.
	// For ShadowRealm.prototype.importValue, Realm is the realm of the ShadowRealm, which is
	// neither [VM.InitialRealm] nor a result of [VM.NewRealm].
	Realm *Realm

	// Referrer is the importing module, or nil if the import is not requested by a module.
	Referrer *Module

	// ReferrerName is the name of the importing script or module, or empty.
	ReferrerName string

	// Specifier is the module specifier of the import.
	Specifier string

	// Attributes are the import attributes of the with clause.
	Attributes map[string]string
}

// SetModuleLoader sets f as the implementation of HostLoadImportedModule, which import
// declarations and import() use. ctx is the context of the innermost active Go call into
// the VM. f must return a [*Module] belonging to vm and return the
// same [*Module] for repeated requests for the same module.
//
// If f returns an error, its other result is ignored. The loader throws the value of the
// first non-nil [*ScriptError] matched as for [Func]. A value from another VM causes a panic.
// Without a match, the first non-nil [*SyntaxError] found in the same order becomes
// a JavaScript SyntaxError. Other errors become Error objects as for [Func].
// Unwrap must not form cycles. import() rejects its promise with the exception, and
// [Module] methods return it as a [*ScriptError].
//
// Only the "type" import attribute is supported; unsupported attributes cause a SyntaxError when
// loading a static import and cause import() to reject its promise with a TypeError.
// Unpaired UTF-16 surrogates in Go string specifiers and attribute values in req are replaced with
// U+FFFD.
//
// An import fails with a TypeError when there is no loader, when f returns a nil [*Module]
// without an error, or when the module is being loaded by a call that has not finished.
// A nil f removes the loader. The loader applies to subsequent module loads. Already loaded
// modules retain their loaded dependencies.
func (vm *VM) SetModuleLoader(f func(ctx context.Context, req ModuleRequest) (*Module, error)) {
	vm.initIfNeeded()
	if f == nil {
		vm.e.SetHostLoadImportedModule(nil)
		return
	}
	vm.e.SetHostLoadImportedModule(func(cx *engine.ExecutionContext, referrer *engine.Module, file string, referrerContext *engine.ExecutionContext, req engine.ModuleRequest) (*engine.Module, error) {
		r := ModuleRequest{
			Realm:        vm.realmOf(referrerContext),
			ReferrerName: file,
			Specifier:    wtf8.ToClonedValidUTF8(cx, req.Specifier),
			Attributes:   map[string]string{},
		}
		if referrer != nil {
			r.Referrer = referrer.HostDefined().(*Module)
		}
		for _, a := range req.Attributes {
			r.Attributes[wtf8.ToClonedValidUTF8(cx, a.Key)] = wtf8.ToClonedValidUTF8(cx, a.Value)
		}
		var m *Module
		var err error
		vm.callHost(func(ctx context.Context) {
			m, err = f(ctx, r)
		})
		return vm.acceptLoadedModule(referrerContext, m, err)
	})
}

// SetImportMeta sets f as the implementation of HostGetImportMetaProperties. On first use of
// import.meta in a module, f supplies its properties, which are converted with [Realm.ValueOf]
// in the module's realm; a value that Realm.ValueOf does not accept panics. ctx is the context
// of the innermost active Go call into the VM. A nil f supplies no properties.
//
// f has no error result, as HostGetImportMetaProperties cannot fail in the specification. A value
// that can fail belongs in the module loader, which can fail the import, or in a function property
// that throws.
//
// Reentrant access during f sees the same object. It receives the properties
// after f returns, skipping any that cannot be defined.
func (vm *VM) SetImportMeta(f func(ctx context.Context, m *Module) map[string]any) {
	vm.initIfNeeded()
	if f == nil {
		vm.e.SetHostGetImportMetaProperties(nil)
		return
	}
	vm.e.SetHostGetImportMetaProperties(func(cx *engine.ExecutionContext, m *engine.Module) ([]value.PropKey, []value.Value) {
		pm := m.HostDefined().(*Module)
		var props map[string]any
		vm.callHost(func(ctx context.Context) {
			props = f(ctx, pm)
		})
		return vm.acceptImportMeta(pm.realm.cx, props)
	})
}

// ParseModule is [Realm.ParseModule] of the initial realm.
func (vm *VM) ParseModule(ctx context.Context, name, src string) (*Module, error) {
	vm.initIfNeeded()
	return vm.initialRealm.ParseModule(ctx, name, src)
}

// BindModule is [Realm.BindModule] of the initial realm.
func (vm *VM) BindModule(u *UnboundModule) *Module {
	vm.initIfNeeded()
	return vm.initialRealm.BindModule(u)
}

// ParseJSONModule is [Realm.ParseJSONModule] of the initial realm.
func (vm *VM) ParseJSONModule(ctx context.Context, name, src string) (*Module, error) {
	vm.initIfNeeded()
	return vm.initialRealm.ParseJSONModule(ctx, name, src)
}

// NewSyntheticModule is [Realm.NewSyntheticModule] of the initial realm.
func (vm *VM) NewSyntheticModule(name string, exports map[string]Value) *Module {
	r, names, vals := enterSyncValueMap(vm, nil, false, exports)
	return r.newSyntheticModule(name, names, vals)
}

// NewDefaultExportSyntheticModule is [Realm.NewDefaultExportSyntheticModule] of the initial realm.
func (vm *VM) NewDefaultExportSyntheticModule(name string, v Value) *Module {
	r := enterSyncValue(vm, nil, false, v)
	return r.newDefaultExportSyntheticModule(name, v)
}

func (m *Module) checkInit() {
	if m == nil || m.vm == nil || m.realm == nil || m.m == nil {
		panic("ekuma: uninitialized Module")
	}
}

// Name returns the name that m was created with.
func (m *Module) Name() string {
	m.checkInit()
	m.vm.checkReentry()
	return m.name
}

// LoadRequestedModules loads the modules that m and its dependencies import, with the loader
// of the VM. [Module.Link], [Module.Evaluate] and [Module.Namespace] call it, so calling it
// is needed only to load before linking. A failed import returns a [*ScriptError] holding
// the value thrown as described by [VM.SetModuleLoader]. When the loader returns an ordinary
// Go error, [errors.Is] matches that error through the returned [*ScriptError].
func (m *Module) LoadRequestedModules(ctx context.Context) error {
	m.checkInit()
	_, err := m.vm.runIn(ctx, m.realm.cx, func() (value.Value, error) {
		return value.Undefined, m.m.LoadRequestedModules()
	})
	return err
}

// Link links m and its dependencies: it resolves their imports without evaluating module code.
// It calls [Module.LoadRequestedModules] first. [Module.Evaluate] and [Module.Namespace] call
// it, so calling it is needed only to link before evaluating. The error is the error of
// [Module.LoadRequestedModules], or a [*ScriptError] holding a JavaScript SyntaxError for an import
// that does not resolve. Link may be retried after a JavaScript exception.
func (m *Module) Link(ctx context.Context) error {
	m.checkInit()
	_, err := m.vm.runIn(ctx, m.realm.cx, func() (value.Value, error) {
		return value.Undefined, m.m.Link()
	})
	return err
}

// Evaluate evaluates m and its dependencies and returns a promise for the evaluation.
// It calls [Module.Link] first. An exception thrown by a module rejects the promise.
// Evaluating a source text module again returns the same promise. A synthetic or JSON
// module returns a new fulfilled promise each time.
// Evaluate returns [ErrRunning] if JavaScript is running in the VM.
func (m *Module) Evaluate(ctx context.Context) (Value, error) {
	m.checkInit()
	m.vm.initIfNeeded()
	if err := m.vm.resume(); err != nil {
		return Value{}, err
	}
	if m.vm.e.Running() {
		return Value{}, ErrRunning
	}
	return m.vm.run(ctx, m.realm.cx, func() (value.Value, error) {
		return m.m.Evaluate()
	})
}

// Namespace returns the module namespace object of m. It calls [Module.Link] first, and the
// error is the error of [Module.Link]. Before m is evaluated, reading an export that is not
// initialized yet throws a ReferenceError.
func (m *Module) Namespace(ctx context.Context) (Value, error) {
	m.checkInit()
	return m.vm.runIn(ctx, m.realm.cx, func() (value.Value, error) {
		return m.m.GetModuleNamespace()
	})
}
