// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"container/list"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/modulegraph"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// scriptOrModule is what a Script Record or a Module Record is as the referrer of an import,
// and what the realm is for code that has no ScriptOrModule.
type scriptOrModule struct {
	// file names the script or source text module, and is empty for a synthetic module and for
	// the realm.
	file string

	// module is the Module Record, or nil for a script and for the realm.
	module *Module

	// realm is the [[Realm]] of the script or module, or the realm itself.
	realm *realm

	// loaded is the [[LoadedModules]], by requestKey.
	loaded map[string]*Module
}

// ModuleRequest is a ModuleRequest Record. [ModuleRequest.Attributes] are sorted by key.
type ModuleRequest struct {
	Specifier  wtf8.String
	Attributes []bytecode.ImportAttribute
}

// requestKey returns the key of r in [[LoadedModules]]: requests are equal when their keys are.
func requestKey(r ModuleRequest) string {
	var b strings.Builder
	add := func(s wtf8.String) {
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte(':')
		b.WriteString(string(s))
	}
	add(r.Specifier)
	for _, a := range r.Attributes {
		add(a.Key)
		add(a.Value)
	}
	return b.String()
}

// hostLoadImportedModuleFunc implements HostLoadImportedModule synchronously: it returns the
// module that the request req of the referrer resolves to. cx is the executing context.
// referrerContext is the context of the importing script, module, or realm. referrer is the
// importing module, or nil for a script or realm. file is the name of the script or module,
// or empty. The engine calls the loader at most once per successfully resolved request
// for a given referrer.
//
// The error is an [*heap.Error] for a thrown value, a [*SyntaxError], or any other error, which is
// thrown as an Error with its message.
type hostLoadImportedModuleFunc func(cx *ExecutionContext, referrer *Module, file string, referrerContext *ExecutionContext, req ModuleRequest) (*Module, error)

// hostGetImportMetaPropertiesFunc implements HostGetImportMetaProperties: it returns the
// properties of the object import.meta of the module m, which is created then.
type hostGetImportMetaPropertiesFunc func(cx *ExecutionContext, m *Module) (keys []heap.PropKey, values []heap.Value)

// moduleHost holds the host functions of the agent for modules.
type moduleHost struct {
	load hostLoadImportedModuleFunc
	meta hostGetImportMetaPropertiesFunc
}

// SetHostLoadImportedModule sets the implementation of HostLoadImportedModule. Without one,
// every import fails with a TypeError.
func (ag *agent) SetHostLoadImportedModule(f hostLoadImportedModuleFunc) {
	ag.modules.load = f
}

// SetHostGetImportMetaProperties sets the implementation of HostGetImportMetaProperties.
// Without one, import.meta has no properties.
func (ag *agent) SetHostGetImportMetaProperties(f hostGetImportMetaPropertiesFunc) {
	ag.modules.meta = f
}

type moduleStatus uint8

const (
	moduleNew moduleStatus = iota
	moduleUnlinked
	moduleLinking
	moduleLinked
	moduleEvaluating
	moduleEvaluatingAsync
	moduleEvaluated
)

// The special values of Module.asyncOrder besides the positive orders.
const (
	asyncOrderUnset = 0
	asyncOrderDone  = -1
)

// Module is a Source Text Module Record or a Synthetic Module Record.
type Module struct {
	ref         scriptOrModule
	hostDefined any

	// node is the node of m in the graph of modules. Its Code() describes a source text module, and
	// is nil for a synthetic module.
	node modulegraph.Node[*Module]

	body *heap.FuncProto

	// env holds the bindings of the top level, in the order of node.Code().Bindings or
	// node.SyntheticExportNames(). An import shares the exporting module's binding.
	env []*heap.Upvalue
	fn  *heap.Object

	status moduleStatus

	// loading reports whether a walk of loadModuleGraph has visited m and not finished.
	loading bool

	// evalError is the [[EvaluationError]] when hasError is set.
	evalError heap.Value
	hasError  bool

	dfsIndex           int
	dfsAncestorIndex   int
	cycleRoot          *Module
	topLevelCapability *PromiseCapability

	// asyncOrder is the [[AsyncEvaluationOrder]]: asyncOrderUnset, asyncOrderDone or a positive order.
	asyncOrder int

	// cycleAsync holds the non-root async members until the cycle root settles.
	cycleAsync []*Module

	// asyncParents entries become weak when the parent's cycle fails.
	asyncParents asyncParentList
	// asyncDeps maps each pending dependency to this module's entry in its parent list.
	asyncDeps map[*Module]*list.Element

	// evalEnv is the job envelope captured when evaluation begins.
	evalEnv jobEnvelope

	namespace         *heap.Object
	deferredNamespace *heap.Object
	meta              *heap.Object

	// source is the [[ModuleSource]], or nil when m has none.
	source *heap.Object

	// caches lazily holds compiled indirect eval and dynamic function caches whose
	// referrer is this module, so the realm cache does not retain the module.
	caches *moduleCaches
}

type moduleCaches struct {
	evals evalCache
	funcs funcCache
}

// HostDefined returns the [[HostDefined]] of m.
func (m *Module) HostDefined() any {
	return m.hostDefined
}

// newCell returns a binding that holds v and refers to no register.
func newCell(v heap.Value) *heap.Upvalue {
	return heap.NewClosedUpvalue(v)
}

// UnboundModule is a compiled source text module that can be bound by multiple agents.
type UnboundModule struct {
	body *bytecode.Func
	code *bytecode.Module
}

// ParseModule implements ParseModule for the source text src. file names the module in error
// messages and stack traces, and hostDefined is the [[HostDefined]]. The error is a [*SyntaxError]
// when src is not a valid module. poller is called now and then during a long parse, and may stop
// it by panicking. While JavaScript is running, an interruption also stops the parse.
func (cx *ExecutionContext) ParseModule(poller poll.Poller, file, src string, hostDefined any) (*Module, error) {
	p := cx.parsePoll(poller)
	u, err := compileModuleCode(p, file, src)
	if err != nil {
		return nil, err
	}
	return cx.newSourceTextModule(p, u, hostDefined, true), nil
}

// ParseUnboundModule parses src as a source text module for no particular agent. poller, when not
// nil, is called now and then during a long parse, and may stop it by panicking.
func ParseUnboundModule(poller poll.Poller, file, src string) (*UnboundModule, error) {
	u, err := compileModuleCode(poller, file, src)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// BindModule creates a fresh module record of u in the current realm.
func (cx *ExecutionContext) BindModule(u *UnboundModule, hostDefined any) *Module {
	return cx.newSourceTextModule(nil, *u, hostDefined, false)
}

// compileModuleCode parses and compiles the module src. The error is a [*SyntaxError] when src
// is not a valid module. poller, when not nil, is called now and then during a long parse or
// compilation, and may stop it by panicking.
func compileModuleCode(poller poll.Poller, file, src string) (UnboundModule, error) {
	file = strings.Clone(file)
	prog, err := parser.ParseModule(wtf8.FromValidUTF8(poller, src), parser.Options{
		Poll: poller,
	})
	if err != nil {
		return UnboundModule{}, toSyntaxError(file, err)
	}
	bc, code, err := compiler.CompileModule(poller, prog, file)
	if err != nil {
		return UnboundModule{}, toSyntaxError(file, err)
	}
	return UnboundModule{
		body: bc,
		code: code,
	}, nil
}

func (cx *ExecutionContext) newSourceTextModule(poller poll.Poller, u UnboundModule, hostDefined any, consume bool) *Module {
	m := &Module{
		hostDefined: hostDefined,
		env:         make([]*heap.Upvalue, len(u.code.Bindings)),
	}
	m.node = modulegraph.NewSourceNode(m, u.code)
	m.ref = scriptOrModule{
		file:   u.body.File,
		module: m,
		realm:  cx.realm,
	}
	m.body = cx.linkFunc(poller, u.body, &m.ref, consume)
	var pacer poll.Pacer
	for i, b := range u.code.Bindings {
		pacer.Step(poller)
		switch b.Kind {
		case bytecode.ModuleVar, bytecode.ModuleLexical, bytecode.ModuleFunction, bytecode.ModuleDeferredNamespace:
			m.env[i] = newCell(tdz)
		}
	}
	return m
}

// SyntheticExport is an export name and its value in a synthetic module.
type SyntheticExport struct {
	Name  string
	Value heap.Value
}

// CreateSyntheticModule returns a synthetic module with the given exports and [[HostDefined]].
// The export names must be unique. It may reorder exports.
func (cx *ExecutionContext) CreateSyntheticModule(exports []SyntheticExport, hostDefined any) *Module {
	m := &Module{
		hostDefined: hostDefined,
		env:         make([]*heap.Upvalue, len(exports)),
		status:      moduleEvaluated,
	}
	exportNames := make([]string, len(exports))
	slices.SortFunc(exports, func(a, b SyntheticExport) int {
		return strings.Compare(a.Name, b.Name)
	})
	for binding, e := range exports {
		exportNames[binding] = strings.Clone(e.Name)
		m.env[binding] = newCell(e.Value)
	}
	m.node = modulegraph.NewSyntheticNode(m, exportNames)
	m.ref = scriptOrModule{
		module: m,
		realm:  cx.realm,
	}
	return m
}

// CreateDefaultExportSyntheticModule returns a synthetic module whose only export is default.
func (cx *ExecutionContext) CreateDefaultExportSyntheticModule(v heap.Value, hostDefined any) *Module {
	return cx.CreateSyntheticModule([]SyntheticExport{
		{
			Name:  "default",
			Value: v,
		},
	}, hostDefined)
}

// SetModuleSource makes source, a module source object, the [[ModuleSource]] of m, which
// source phase imports of m give. m must not be a source text module.
func (m *Module) SetModuleSource(source *heap.Object) {
	if m.isCyclic() {
		panic("engine: a source text module cannot have a module source")
	}
	m.source = source
}

// getModuleSource implements GetModuleSource. ok is false when m has no module source, and
// the result is the error to throw then.
func (cx *ExecutionContext) getModuleSource(m *Module) (heap.Value, bool) {
	if m.source == nil {
		return cx.NewError(ErrorKindSyntax, "a source phase import is not available for this module"), false
	}
	return heap.RawObjectValue(m.source), true
}

// isCyclic reports whether m is a Cyclic Module Record.
func (m *Module) isCyclic() bool {
	return m.node.Code() != nil
}

func (m *Module) markEvaluated() {
	m.status = moduleEvaluated
	m.cycleAsync = nil
	m.releaseExecution()
}

func (m *Module) releaseExecution() {
	m.evalEnv = jobEnvelope{}
	m.fn = nil
	m.body = nil
}

// LoadRequestedModules implements LoadRequestedModules for a host whose loading completes
// synchronously: it loads the modules that m and its dependencies request. Once it has
// completed for m, it does nothing. A thrown exception is reported as an [*heap.Error].
func (m *Module) LoadRequestedModules() error {
	cx := &m.ref.realm.context
	_, err := cx.enter(func() heap.Value {
		if e, ok := cx.loadModuleGraph(m); !ok {
			cx.Throw(e)
		}
		return heap.Undefined
	})
	return err
}

// Link implements Link, after [Module.LoadRequestedModules] when m is not loaded. Once m is
// linked, it does nothing. A thrown exception is reported as an [*heap.Error].
func (m *Module) Link() error {
	cx := &m.ref.realm.context
	_, err := cx.enter(func() heap.Value {
		cx.loadAndLink(m)
		return heap.Undefined
	})
	return err
}

// loadAndLink loads and links m unless that is done, and throws the error of a failure.
func (cx *ExecutionContext) loadAndLink(m *Module) {
	if e, ok := cx.loadModuleGraph(m); !ok {
		cx.Throw(e)
	}
	if e, ok := cx.linkModule(m); !ok {
		cx.Throw(e)
	}
}

// GetModuleNamespace implements GetModuleNamespace for the evaluation phase, after [Module.Link]
// when m is not linked. A thrown exception is reported as an [*heap.Error].
func (m *Module) GetModuleNamespace() (heap.Value, error) {
	cx := &m.ref.realm.context
	return cx.enter(func() heap.Value {
		cx.loadAndLink(m)
		return heap.RawObjectValue(m.getNamespace())
	})
}

// ParseJSONModule implements ParseJSONModule for the source text src. hostDefined is the
// [[HostDefined]]. A src that is not JSON is reported as an [*heap.Error] holding the JavaScript
// SyntaxError.
func (cx *ExecutionContext) ParseJSONModule(src string, hostDefined any) (*Module, error) {
	v, err := cx.enterNoJobs(func() heap.Value {
		if len(src) > limits.MaxStringLength {
			cx.ThrowRangeError("invalid string length")
		}
		if cx.realm.parseJSON != nil {
			w := wtf8.FromValidUTF8(cx, src)
			if len(w) > limits.MaxStringLength {
				cx.ThrowRangeError("invalid string length")
			}
			return cx.realm.parseJSON(cx, w)
		}
		return cx.Call(cx.Intrinsic(heap.IntrinsicJSONParse), heap.Undefined, cx.HostString(src, true))
	})
	if err != nil {
		return nil, err
	}
	return cx.CreateDefaultExportSyntheticModule(v, hostDefined), nil
}

// activeScriptOrModule implements GetActiveScriptOrModule, with the realm standing for null.
func (cx *ExecutionContext) activeScriptOrModule() *scriptOrModule {
	minFrame, minNative := 0, 0
	if n := len(cx.entryFrames); n > 0 {
		minFrame = cx.entryFrames[n-1]
		minNative = cx.entryNatives[n-1]
	}
	j := len(cx.natives) - 1
	for i := len(cx.frames); i >= minFrame; i-- {
		for ; j >= minNative && cx.natives[j].frames >= i; j-- {
			if fn := heap.ObjectFn(cx.natives[j].f); fn != nil {
				if info := fn.Info(); info != nil {
					if r := info.Realm(); r != nil {
						nr := cx.contextOf(r).realm
						if nr != cx.realm && (cx.realm.isShadow || nr.isShadow) {
							return cx.realm.referrer
						}
					}
				}
			}
		}
		if i == minFrame {
			break
		}
		fp := cx.frames[i-1].fp
		frRealm := cx.contextOf(fp.Realm()).realm
		if frRealm != cx.realm && (cx.realm.isShadow || frRealm.isShadow) {
			return cx.realm.referrer
		}
		if ref := scriptOrModuleOf(fp); ref != ref.realm.referrer {
			return ref
		}
	}
	return cx.realm.referrer
}

// errorValue returns the value to throw for an error of the host.
func (cx *ExecutionContext) errorValue(r *realm, err error) heap.Value {
	if e, ok := errors.AsType[*heap.Error](err); ok {
		return e.Value
	}
	if e, ok := errors.AsType[*SyntaxError](err); ok {
		return r.context.NewError(ErrorKindSyntax, e.messageWithPosition())
	}
	return r.context.NewGoError(err, err.Error())
}

// loadImportedModule returns the module of the request req of the referrer ref from its
// [[LoadedModules]], or loads it with HostLoadImportedModule and records it. ok is false
// when loading fails, and the result is the error to throw then.
func (cx *ExecutionContext) loadImportedModule(ref *scriptOrModule, req ModuleRequest) (m *Module, e heap.Value, ok bool) {
	k := requestKey(req)
	if m := ref.loaded[k]; m != nil {
		return m, heap.Undefined, true
	}
	r := ref.realm
	if cx.modules.load == nil {
		return nil, r.context.NewError(ErrorKindType, "cannot import '"+wtf8.DisplayUTF8(req.Specifier)+"': there is no module loader"), false
	}
	m, err := cx.modules.load(cx, ref.module, ref.file, &r.context, req)
	cx.ResumeInterruption()
	if err != nil {
		return nil, cx.errorValue(r, err), false
	}
	if m == nil {
		return nil, r.context.NewError(ErrorKindType, "cannot import '"+wtf8.DisplayUTF8(req.Specifier)+"'"), false
	}
	if (r.isShadow || m.ref.realm.isShadow) && m.ref.realm != r {
		return nil, r.context.NewError(ErrorKindType, "cannot import module from another realm across a ShadowRealm boundary"), false
	}
	if prev := ref.loaded[k]; prev != nil {
		if prev != m {
			return nil, r.context.NewError(ErrorKindType, "module loader returned a different module for '"+wtf8.DisplayUTF8(req.Specifier)+"'"), false
		}
		return prev, heap.Undefined, true
	}
	if ref.loaded == nil {
		ref.loaded = map[string]*Module{}
		if ref.module == nil && ref != ref.realm.referrer {
			ref.realm.evals.deleteScript(&ref.realm.context.compiledCaches, ref)
			ref.realm.funcs.deleteScript(&ref.realm.context.compiledCaches, ref)
		}
	}
	ref.loaded[k] = m
	return m, heap.Undefined, true
}

// allImportAttributesSupported implements AllImportAttributesSupported.
func allImportAttributesSupported(attrs []bytecode.ImportAttribute) bool {
	for _, a := range attrs {
		if a.Key != "type" {
			return false
		}
	}
	return true
}

// moduleRequest converts the request of compiled code to a [ModuleRequest].
func moduleRequest(r bytecode.ModuleRequest) ModuleRequest {
	return ModuleRequest{
		Specifier:  r.Specifier,
		Attributes: r.Attributes,
	}
}

// modulePollStep advances a Pacer so module-graph loops call Poll every 1024 steps.
const modulePollStep = poll.Interval / 1024

// loadModuleGraph implements LoadRequestedModules and InnerModuleLoading for a host whose
// loading completes synchronously. ok is false when loading fails, and the result is the
// error that rejects the promise of LoadRequestedModules then.
//
// Loading fails when it reaches a module that an unfinished call, such as one that the
// module loader of the host entered from, is loading.
func (cx *ExecutionContext) loadModuleGraph(root *Module) (heap.Value, bool) {
	type frame struct {
		m *Module
		i int
	}
	visited := map[*Module]bool{}
	var order []*Module
	defer func() {
		for _, m := range order {
			m.loading = false
		}
	}()
	var stack []frame
	visit := func(m *Module) bool {
		if !m.isCyclic() || m.status != moduleNew || visited[m] {
			return true
		}
		if m.loading {
			return false
		}
		visited[m] = true
		m.loading = true
		order = append(order, m)
		stack = append(stack, frame{m: m})
		return true
	}
	if !visit(root) {
		return cx.loadingError(root.ref.realm, root), false
	}
	var pacer poll.Pacer
	for len(stack) > 0 {
		cx.PollStep()
		pacer.Steps(cx, modulePollStep)
		top := &stack[len(stack)-1]
		if top.i == len(top.m.node.Code().Requests) {
			stack = stack[:len(stack)-1]
			continue
		}
		m, i := top.m, top.i
		top.i++
		req := moduleRequest(m.node.Code().Requests[i])
		if !allImportAttributesSupported(req.Attributes) {
			return m.ref.realm.context.NewError(ErrorKindSyntax, "unsupported import attribute"), false
		}
		dep, e, ok := cx.loadImportedModule(&m.ref, req)
		if !ok {
			return e, false
		}
		m.node.Requested()[i] = &dep.node
		if m.node.Code().Requests[i].Phase == bytecode.PhaseSource {
			continue
		}
		if !visit(dep) {
			return cx.loadingError(m.ref.realm, dep), false
		}
	}
	for _, m := range order {
		cx.PollStep()
		pacer.Steps(cx, modulePollStep)
		if m.status == moduleNew {
			m.status = moduleUnlinked
		}
	}
	return heap.Undefined, true
}

// loadingError returns the TypeError of loading m while an unfinished call is loading it.
func (cx *ExecutionContext) loadingError(r *realm, m *Module) heap.Value {
	return r.context.NewError(ErrorKindType, "cannot load '"+m.ref.file+"' while it is being loaded")
}

// loadRequestedModules implements LoadRequestedModules: it returns its promise.
func (cx *ExecutionContext) loadRequestedModules(m *Module) heap.Value {
	c := cx.newIntrinsicCapability()
	if e, ok := cx.loadModuleGraph(m); ok {
		cx.ResolveCapability(c, heap.Undefined)
	} else {
		cx.RejectCapability(c, e)
	}
	return heap.RawObjectValue(c.promise)
}

// linkModule implements Link and InnerModuleLinking. ok is false when linking fails, and the
// result is the error to throw then.
func (cx *ExecutionContext) linkModule(root *Module) (heap.Value, bool) {
	if !root.isCyclic() {
		return heap.Undefined, true
	}
	type frame struct {
		m *Module
		i int
	}
	var stack []*Module
	var frames []frame
	index := 0
	enter := func(m *Module) {
		if !m.isCyclic() || m.status != moduleUnlinked {
			return
		}
		m.status = moduleLinking
		m.dfsIndex = index
		m.dfsAncestorIndex = index
		index++
		stack = append(stack, m)
		frames = append(frames, frame{m: m})
	}
	enter(root)
	var pacer poll.Pacer
	for len(frames) > 0 {
		cx.PollStep()
		pacer.Steps(cx, modulePollStep)
		top := &frames[len(frames)-1]
		m := top.m
		if top.i < len(m.node.Requested()) {
			i := top.i
			top.i++
			if m.node.Code().Requests[i].Phase == bytecode.PhaseSource {
				continue
			}
			dep := m.node.Requested()[i].Module()
			if dep.isCyclic() && dep.status == moduleUnlinked {
				enter(dep)
				continue
			}
			if dep.isCyclic() && dep.status == moduleLinking {
				m.dfsAncestorIndex = min(m.dfsAncestorIndex, dep.dfsAncestorIndex)
			}
			continue
		}
		frames = frames[:len(frames)-1]
		if e, ok := m.initializeEnvironment(); !ok {
			for _, s := range stack {
				pacer.Steps(cx, modulePollStep)
				s.status = moduleUnlinked
			}
			return e, false
		}
		if m.dfsAncestorIndex == m.dfsIndex {
			for {
				cx.PollStep()
				pacer.Steps(cx, modulePollStep)
				s := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				s.status = moduleLinked
				if s == m {
					break
				}
			}
		}
		// The caller continues with the minimum of the ancestor indices, as after the
		// recursive call of InnerModuleLinking.
		if n := len(frames); n > 0 {
			if p := frames[n-1].m; m.status == moduleLinking {
				p.dfsAncestorIndex = min(p.dfsAncestorIndex, m.dfsAncestorIndex)
			}
		}
	}
	return heap.Undefined, true
}

// initializeEnvironment implements InitializeEnvironment for the source text module m.
func (m *Module) initializeEnvironment() (heap.Value, bool) {
	cx := &m.ref.realm.context
	code := m.node.Code()
	var pacer poll.Pacer
	for _, e := range code.IndirectExports {
		cx.PollStep()
		pacer.Step(cx)
		if r := m.node.ResolveExport(cx, e.Name); r.Kind != modulegraph.Found {
			return cx.resolutionError(m, e.Name, r), false
		}
	}
	// The bindings of the module itself are those that importers already refer to.
	for i, b := range code.Bindings {
		cx.PollStep()
		pacer.Step(cx)
		switch b.Kind {
		case bytecode.ModuleVar:
			m.env[i].Set(heap.Undefined)
		case bytecode.ModuleLexical, bytecode.ModuleFunction:
			m.env[i].Set(tdz)
		}
	}
	for _, ie := range code.Imports {
		cx.PollStep()
		pacer.Step(cx)
		r := m.node.Requested()[ie.Request].ResolveExport(cx, ie.ImportName)
		if r.Kind != modulegraph.Found {
			return cx.resolutionError(m, ie.ImportName, r), false
		}
		switch r.Binding {
		case modulegraph.BindingNamespace:
			m.env[ie.Binding] = newCell(heap.RawObjectValue(r.Module.getNamespace()))
		case modulegraph.BindingDeferredNamespace:
			m.env[ie.Binding] = newCell(heap.RawObjectValue(r.Module.getDeferredNamespace()))
		case modulegraph.BindingSource:
			v, ok := cx.getModuleSource(r.Module)
			if !ok {
				return v, false
			}
			m.env[ie.Binding] = newCell(v)
		default:
			m.env[ie.Binding] = r.Module.env[r.Binding]
		}
	}
	for i, b := range code.Bindings {
		cx.PollStep()
		pacer.Step(cx)
		switch b.Kind {
		case bytecode.ModuleNamespace:
			m.env[i] = newCell(heap.RawObjectValue(m.node.Requested()[b.Request].Module().getNamespace()))
		case bytecode.ModuleDeferredNamespace:
			// A circular importer may already refer to this cell.
			m.env[i].Set(heap.RawObjectValue(m.node.Requested()[b.Request].Module().getDeferredNamespace()))
		case bytecode.ModuleSource:
			v, ok := cx.getModuleSource(m.node.Requested()[b.Request].Module())
			if !ok {
				return v, false
			}
			m.env[i] = newCell(v)
		}
	}

	upvals := make([]*heap.Upvalue, len(m.body.Upvals))
	for j, d := range m.body.Upvals {
		cx.PollAt(int64(j))
		upvals[j] = m.env[d.Index]
	}
	m.fn = heap.NewScriptFunction(heap.RealmFunctionShape(&cx.realm.realmPart), m.body, upvals, nil)
	for _, f := range code.Funcs {
		cx.PollStep()
		pacer.Step(cx)
		m.env[f.Binding].Set(heap.RawObjectValue(cx.newClosure(m.body.Protos()[f.Proto], upvals)))
	}
	return heap.Undefined, true
}

// resolutionError returns the SyntaxError for the import or export name n of m, whose
// resolution r failed.
func (cx *ExecutionContext) resolutionError(m *Module, n string, r modulegraph.Resolution[*Module]) heap.Value {
	if r.Kind == modulegraph.Ambiguous {
		return m.ref.realm.context.NewError(ErrorKindSyntax, "the export '"+n+"' is ambiguous ("+m.ref.file+")")
	}
	return m.ref.realm.context.NewError(ErrorKindSyntax, "the export '"+n+"' cannot be resolved ("+m.ref.file+")")
}

// newClosure returns a closure of p whose enclosing function has the upvalues upvals. p must
// not refer to registers of the enclosing function.
func (cx *ExecutionContext) newClosure(p *heap.FuncProto, upvals []*heap.Upvalue) *heap.Object {
	s := heap.RealmFunctionShape(&cx.realm.realmPart)
	if p.IsGenerator() || p.IsAsync() {
		s = heap.RealmFunctionShapeFor(cx.realmPart, cx.contextOf(p.Realm()).Intrinsic(p.ClosurePrototypeIntrinsic()))
	}
	var fnUpvals []*heap.Upvalue
	if n := len(p.Upvals); n > 0 {
		fnUpvals = make([]*heap.Upvalue, n)
		for j, d := range p.Upvals {
			cx.PollAt(int64(j))
			fnUpvals[j] = upvals[d.Index]
		}
	}
	return heap.NewModuleClosure(s, p, fnUpvals)
}
