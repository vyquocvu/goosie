// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"slices"
	"strings"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/cache"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// maxEvalCache is the number of compiled eval codes that evalCache keeps.
const maxEvalCache = 256

// maxEvalCacheBytes is the maximum total compiled byte size retained by an evalCache.
const maxEvalCacheBytes = 512 << 10

// maxEvalCacheSource is the maximum source byte length cached in evalCache.
const maxEvalCacheSource = 128 << 10

// maxAgentCompiledCacheBytes is the agent-wide byte budget across all eval and Function caches.
const maxAgentCompiledCacheBytes = 8 << 20

// A surviving closure must not keep its cache or the rest of the tree alive.
type literalBudget[K comparable] struct {
	owner weak.Pointer[cache.SizedFIFO[K, *heap.FuncProto]]
	root  weak.Pointer[heap.FuncProto]
	limit int
}

func (b *literalBudget[K]) chargeRegExp(size, available int) int {
	c, root := b.owner.Value(), b.root.Value()
	if c == nil || root == nil {
		return 0
	}
	return cache.Grow(c, root, size, min(available, b.limit-c.Bytes()))
}

// compiledFuncBytes accounts for the tree and registers its lazy literal costs.
func compiledFuncBytes[K comparable](poller poll.Poller, fp *heap.FuncProto, owner *cache.SizedFIFO[K, *heap.FuncProto], limit int) int {
	var total int
	var budget *literalBudget[K]
	seenShapes := make(map[*heap.Shape]bool)
	work := []*heap.FuncProto{fp}
	var pacer poll.Pacer
	for len(work) > 0 {
		pacer.Step(poller)
		p := work[len(work)-1]
		work = work[:len(work)-1]
		total += p.DynamicCodeBytes(poller, limit-total, p == fp || p.Lines != fp.Lines, seenShapes)
		if total > limit {
			return total
		}
		for i := range p.RegExps() {
			pacer.Step(poller)
			site := &p.RegExps()[i]
			literal := site.Literal()
			total += len(literal.Pattern) + len(literal.Flags)
			if budget == nil {
				budget = &literalBudget[K]{
					owner: weak.Make(owner),
					root:  weak.Make(fp),
					limit: limit,
				}
			}
			site.SetBudget(budget)
		}
		if total > limit {
			return total
		}
		work = append(work, p.Protos()...)
	}
	return total
}

func funcProtoHasTemplates(fp *heap.FuncProto) bool {
	if len(fp.Templates()) > 0 {
		return true
	}
	return slices.ContainsFunc(fp.Protos(), funcProtoHasTemplates)
}

// maxFuncCache is the number of compiled dynamic functions that funcCache keeps.
const maxFuncCache = 256

// maxFuncCacheBytes is the maximum total compiled byte size retained by a funcCache.
const maxFuncCacheBytes = 512 << 10

// maxFuncCacheSource is the maximum combined byte length of params and body cached in funcCache.
const maxFuncCacheSource = 128 << 10

type dynamicCache[K comparable] struct {
	cache   cache.SizedFIFO[K, *heap.FuncProto]
	tracked bool
}

func (c *dynamicCache[K]) bytes() int               { return c.cache.Bytes() }
func (c *dynamicCache[K]) evictOldest(need int) int { return c.cache.EvictOldest(need) }
func (c *dynamicCache[K]) clearTracked()            { c.tracked = false }

func (c *dynamicCache[K]) get(k K) *heap.FuncProto {
	p, _ := c.cache.Get(k)
	return p
}

func (c *dynamicCache[K]) clearInlineCaches(poller poll.Poller) {
	var pacer poll.Pacer
	var work []*heap.FuncProto
	for root := range c.cache.Values() {
		pacer.Step(poller)
		work = append(work, root)
		for len(work) > 0 {
			pacer.Step(poller)
			p := work[len(work)-1]
			work = work[:len(work)-1]
			p.ClearInlineCaches(poller)
			work = append(work, p.Protos()...)
		}
	}
}

type budgetCache interface {
	bytes() int
	evictOldest(need int) int
	clearTracked()
	clearInlineCaches(poll.Poller)
}

func sweepWeakCaches[T any, PT interface {
	*T
	budgetCache
}](poller poll.Poller, list []weak.Pointer[T], clearInline bool) ([]weak.Pointer[T], int) {
	var pacer poll.Pacer
	var total int
	w := 0
	for _, wp := range list {
		pacer.Step(poller)
		if c := wp.Value(); c != nil {
			if n := PT(c).bytes(); n > 0 {
				if clearInline {
					PT(c).clearInlineCaches(poller)
				}
				list[w] = wp
				w++
				total += n
			} else {
				PT(c).clearTracked()
			}
		}
	}
	poll.Clear(poller, list[w:])
	return poll.ShrinkSlice(poller, list[:w], 64), total
}

func evictWeakCaches[T any, PT interface {
	*T
	budgetCache
}](poller poll.Poller, list []weak.Pointer[T], bytes *int, size int) []weak.Pointer[T] {
	var pacer poll.Pacer
	r := 0
	for r < len(list) && *bytes+size > maxAgentCompiledCacheBytes {
		pacer.Step(poller)
		c := list[r].Value()
		if c == nil {
			list[r] = weak.Pointer[T]{}
			r++
			continue
		}
		need := *bytes + size - maxAgentCompiledCacheBytes
		*bytes -= PT(c).evictOldest(need)
		if PT(c).bytes() == 0 {
			PT(c).clearTracked()
			list[r] = weak.Pointer[T]{}
			r++
		}
	}
	if r > 0 {
		n := len(list) - r
		if n == 0 {
			list = nil
		} else if cap(list) > 64 && n <= cap(list)/4 {
			compact := poll.MakeSlice[weak.Pointer[T]](poller, n)
			poll.Copy(poller, compact, list[r:])
			list = compact
		} else {
			poll.Copy(poller, list, list[r:])
			poll.Clear(poller, list[n:])
			list = list[:n]
		}
	}
	return list
}

// compiledCacheBudget bounds the total compiled bytes cached across an agent's eval and Function
// caches without pinning unreachable Modules or FuncProtos.
type compiledCacheBudget struct {
	bytes   int
	deleted int
	sweepAt int
	epoch   uint32
	evals   []weak.Pointer[evalCache]
	funcs   []weak.Pointer[funcCache]
	direct  []weak.Pointer[directEvalCache]
}

func (b *compiledCacheBudget) needsEpochSweep() bool {
	if len(b.evals)+len(b.funcs)+len(b.direct) == 0 {
		return false
	}
	return heap.CurrentGCEpoch() != b.epoch
}

func (b *compiledCacheBudget) sweep(poller poll.Poller) {
	epoch := heap.CurrentGCEpoch()
	clearInline := epoch != b.epoch
	var evalBytes, funcBytes, directBytes int
	b.evals, evalBytes = sweepWeakCaches(poller, b.evals, clearInline)
	b.funcs, funcBytes = sweepWeakCaches(poller, b.funcs, clearInline)
	b.direct, directBytes = sweepWeakCaches(poller, b.direct, clearInline)
	b.bytes = evalBytes + funcBytes + directBytes
	b.deleted = 0
	b.epoch = epoch
	b.sweepAt = max(64, (len(b.evals)+len(b.funcs)+len(b.direct))*2)
}

func (b *compiledCacheBudget) maybeSweep(poller poll.Poller) {
	total := len(b.evals) + len(b.funcs) + len(b.direct)
	if b.deleted >= 32 || total >= max(64, b.sweepAt) {
		b.sweep(poller)
	}
}

func (b *compiledCacheBudget) reserve(poller poll.Poller, size int) bool {
	if size > maxAgentCompiledCacheBytes {
		return false
	}
	if b.bytes+size <= maxAgentCompiledCacheBytes {
		return true
	}
	// Sweep collected caches and recompute live bytes before evicting.
	b.sweep(poller)
	if b.bytes+size <= maxAgentCompiledCacheBytes {
		return true
	}
	// Evict oldest entries FIFO across caches until the new entry fits.
	b.direct = evictWeakCaches(poller, b.direct, &b.bytes, size)
	b.evals = evictWeakCaches(poller, b.evals, &b.bytes, size)
	b.funcs = evictWeakCaches(poller, b.funcs, &b.bytes, size)
	return b.bytes+size <= maxAgentCompiledCacheBytes
}

type funcKey struct {
	kind   functionKind
	params wtf8.String
	body   wtf8.String
	script *scriptOrModule
}

type funcCache struct {
	dynamicCache[funcKey]
}

func (c *funcCache) add(cx *ExecutionContext, k funcKey, p *heap.FuncProto) {
	b := &cx.compiledCaches
	size := len(k.params) + len(k.body) + compiledFuncBytes(cx, p, &c.cache, maxFuncCacheBytes)
	if k.script != nil {
		size += len(k.script.file)
	}
	if size > maxFuncCacheBytes || !b.reserve(cx, size) {
		return
	}
	k.params = wtf8.Clone(cx, k.params)
	k.body = wtf8.Clone(cx, k.body)
	delta := c.cache.Add(k, p, size, maxFuncCache, maxFuncCacheBytes)
	b.bytes += delta
	if !c.tracked && c.cache.Bytes() > 0 {
		c.tracked = true
		b.funcs = append(b.funcs, weak.Make(c))
		b.maybeSweep(cx)
	}
}

func (c *funcCache) deleteScript(b *compiledCacheBudget, script *scriptOrModule) {
	if removed := c.cache.DeleteFunc(func(k funcKey) bool {
		return k.script == script
	}); removed > 0 {
		b.bytes -= removed
		b.deleted++
	}
}

// evalKey identifies the eval code of an indirect eval or ShadowRealm.prototype.evaluate
// whose referrer is script.
type evalKey struct {
	src    wtf8.String
	script *scriptOrModule
}

// evalCache holds the compiled code of indirect evals and of ShadowRealm.prototype.evaluate.
type evalCache struct {
	dynamicCache[evalKey]
}

func (c *evalCache) add(cx *ExecutionContext, k evalKey, p *heap.FuncProto) {
	b := &cx.compiledCaches
	size := len(k.src) + compiledFuncBytes(cx, p, &c.cache, maxEvalCacheBytes)
	if k.script != nil {
		size += len(k.script.file)
	}
	if size > maxEvalCacheBytes || !b.reserve(cx, size) {
		return
	}
	delta := c.cache.Add(k, p, size, maxEvalCache, maxEvalCacheBytes)
	b.bytes += delta
	if !c.tracked && c.cache.Bytes() > 0 {
		c.tracked = true
		b.evals = append(b.evals, weak.Make(c))
		b.maybeSweep(cx)
	}
}

func (c *evalCache) deleteScript(b *compiledCacheBudget, script *scriptOrModule) {
	if removed := c.cache.DeleteFunc(func(k evalKey) bool {
		return k.script == script
	}); removed > 0 {
		b.bytes -= removed
		b.deleted++
	}
}

// directEvalKey identifies the eval code of a source text at a call site of a direct eval
// inside its enclosing FuncProto.
type directEvalKey struct {
	site int
	src  wtf8.String
}

type directEvalCache struct {
	dynamicCache[directEvalKey]
}

func (c *directEvalCache) add(cx *ExecutionContext, k directEvalKey, p *heap.FuncProto) {
	b := &cx.compiledCaches
	size := len(k.src) + compiledFuncBytes(cx, p, &c.cache, maxEvalCacheBytes)
	if size > maxEvalCacheBytes || !b.reserve(cx, size) {
		return
	}
	delta := c.cache.Add(k, p, size, maxEvalCache, maxEvalCacheBytes)
	b.bytes += delta
	if !c.tracked && c.cache.Bytes() > 0 {
		c.tracked = true
		b.direct = append(b.direct, weak.Make(c))
		b.maybeSweep(cx)
	}
}

// evalCacheFor returns the indirect-eval cache for script, or nil when caching would
// retain a foreign realm or dynamically loaded modules of a script. When create is false,
// a module without an allocated cache returns nil.
func (cx *ExecutionContext) evalCacheFor(script *scriptOrModule, create bool) *evalCache {
	if script.realm != cx.realm {
		return nil
	}
	if script.module != nil {
		if script.module.caches == nil {
			if !create {
				return nil
			}
			script.module.caches = &moduleCaches{}
		}
		return &script.module.caches.evals
	}
	if script != cx.realm.referrer && len(script.loaded) > 0 {
		return nil
	}
	return &cx.realm.evals
}

// funcCacheFor returns the dynamic-function cache for script, or nil when caching would
// retain a foreign realm or dynamically loaded modules of a script. When create is false,
// a module without an allocated cache returns nil.
func (cx *ExecutionContext) funcCacheFor(script *scriptOrModule, create bool) *funcCache {
	if script.realm != cx.realm {
		return nil
	}
	if script.module != nil {
		if script.module.caches == nil {
			if !create {
				return nil
			}
			script.module.caches = &moduleCaches{}
		}
		return &script.module.caches.funcs
	}
	if script != cx.realm.referrer && len(script.loaded) > 0 {
		return nil
	}
	return &cx.realm.funcs
}

// evalArg returns the first argument of a direct eval: args holds the argc arguments, or the
// array of the arguments when argc is negative.
func evalArg(args []heap.Value, argc int) heap.Value {
	switch {
	case argc > 0:
		return args[0]
	case argc < 0:
		if v, ok := heap.ObjectElementAt(heap.ValueRawObject(args[0]), 0); ok {
			return v
		}
	}
	return heap.Undefined
}

// callEval performs the call instruction i of a function named eval as a direct eval with the
// call site site, when the callee is the eval function, and reports whether it did. argc is as
// for evalArg. The registers may move when it returns.
func (cx *ExecutionContext) callEval(regs []heap.Value, i *bytecode.Instr, site, argc int) (heap.Value, bool) {
	if argc < 0 && heap.ObjectElemCount(heap.ValueRawObject(regs[i.B+2])) > MaxCallArgs {
		cx.ThrowRangeError("too many arguments")
	}
	if heap.ValueRawObject(regs[i.B]) != cx.Intrinsic(heap.IntrinsicEval) {
		return heap.Undefined, false
	}
	return cx.directEval(evalArg(regs[i.B+2:], argc), site), true
}

// directEval implements PerformEval for a direct eval of x by the running function at its
// call site site.
func (cx *ExecutionContext) directEval(x heap.Value, site int) heap.Value {
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	if !x.IsString() {
		return x
	}
	fr := &cx.frames[len(cx.frames)-1]
	p := cx.evalCode(fr.fp, site, x)
	if es := &fr.fp.EvalScopes[site]; es.LazyArguments {
		cx.createLazyArguments(fr, es, p)
	}

	// The eval code is a closure of the calling function, made at the call.
	var upvals []*heap.Upvalue
	if n := len(p.Upvals); n > 0 {
		upvals = make([]*heap.Upvalue, n)
		for j, d := range p.Upvals {
			cx.PollAt(int64(j))
			if d.Local {
				upvals[j] = cx.captureRegister(fr, int(d.Index))
			} else {
				upvals[j] = heap.ObjectFn(fr.cl).Upvals()[d.Index]
			}
		}
	}
	return cx.Call(heap.NewScriptFunction(heap.RealmFunctionShape(&cx.realm.realmPart), p, upvals, cx.openScopes(fr.cl)), heap.Undefined)
}

// PerformEval implements PerformEval for an indirect eval.
func (cx *ExecutionContext) PerformEval(x heap.Value) heap.Value {
	if !x.IsString() {
		return x
	}
	return cx.Call(cx.newScriptFunction(cx.evalCode(nil, 0, x)), heap.RawObjectValue(heap.RealmGlobalThis(&cx.realm.realmPart)))
}

// createLazyArguments creates the arguments object of the frame fr, whose direct eval at the
// call site es runs the eval code p, when p refers to the register that waits for it.
func (cx *ExecutionContext) createLazyArguments(fr *frame, es *bytecode.EvalScope, p *heap.FuncProto) {
	i, ok := slices.BinarySearchFunc(es.Vars, "arguments", func(v bytecode.EvalVar, name string) int {
		return strings.Compare(v.Name, name)
	})
	if !ok || !es.Vars[i].Local {
		return
	}
	reg := es.Vars[i].Index
	for i, d := range p.Upvals {
		cx.PollAt(int64(i))
		if !d.Local || d.Index != reg {
			continue
		}
		regs := cx.frameRegs(fr)
		if heap.ValueRawObject(regs[reg]) == tdzObject {
			regs[reg] = heap.RawObjectValue(cx.newArguments(fr, true))
		}
		return
	}
}

// indirectEvalScope is what the eval code of an indirect eval sees.
var indirectEvalScope bytecode.EvalScope

// evalCode returns the compiled code of the eval code x at the call site site of fp,
// or of an indirect eval when fp is nil.
func (cx *ExecutionContext) evalCode(fp *heap.FuncProto, site int, x heap.Value) *heap.FuncProto {
	src, backingLen := heap.ValueStringWithBacking(x)
	// The eval code has the ScriptOrModule of the code that calls eval: the caller of a direct
	// eval, and the active one for an indirect eval.
	if fp != nil {
		script := scriptOrModuleOf(fp)
		cacheable := len(src) <= maxEvalCacheSource
		var k directEvalKey
		if cacheable {
			k = directEvalKey{
				site: site,
				src:  src,
			}
			if dc, ok := fp.DirectEvals().(*directEvalCache); ok {
				if p := dc.get(k); p != nil {
					return p
				}
			}
		}
		bc, owned := cx.compileEval(fp, site, src, backingLen)
		p := cx.link(cx, bc, script)
		// Every evaluation of a tagged template in new eval code has template objects of its own.
		if cacheable && !funcProtoHasTemplates(p) {
			dc, ok := fp.DirectEvals().(*directEvalCache)
			if !ok {
				dc = &directEvalCache{}
				fp.SetDirectEvals(dc)
			}
			k.src = owned
			dc.add(cx, k, p)
		}
		return p
	}
	script := cx.activeScriptOrModule()
	cacheable := len(src) <= maxEvalCacheSource && (script.realm == cx.realm && (script.module != nil || script == cx.realm.referrer || len(script.loaded) == 0))
	var k evalKey
	if cacheable {
		k = evalKey{
			src:    src,
			script: script,
		}
		if cache := cx.evalCacheFor(script, false); cache != nil {
			if p := cache.get(k); p != nil {
				return p
			}
		}
	}
	bc, owned := cx.compileEval(nil, 0, src, backingLen)
	p := cx.link(cx, bc, script)
	// Every evaluation of a tagged template in new eval code has template objects of its own.
	if cacheable && !funcProtoHasTemplates(p) {
		if cache := cx.evalCacheFor(script, true); cache != nil {
			k.src = owned
			cache.add(cx, k, p)
		}
	}
	return p
}

// compileEval compiles the eval code src of the call site site of fp, or of an indirect eval
// when fp is nil. It throws a SyntaxError when src is not valid.
func (cx *ExecutionContext) compileEval(fp *heap.FuncProto, site int, src wtf8.String, backingLen int) (*bytecode.Func, wtf8.String) {
	es := &indirectEvalScope
	if fp != nil {
		es = &fp.EvalScopes[site]
	}
	opts := parser.Options{
		Strict:             es.Strict,
		AllowNewTarget:     es.NewTarget,
		AllowSuperProperty: es.SuperProperty,
		AllowSuperCall:     es.SuperCall,
		InClassFieldInit:   es.InFieldInit,
		Poll:               cx,
	}
	for i, v := range es.Vars {
		cx.PollAt(int64(i))
		if name, ok := strings.CutPrefix(v.Name, "#"); ok {
			opts.PrivateNames = append(opts.PrivateNames, name)
		}
	}
	prog, err := parser.ParseScript(src, opts)
	if err != nil {
		cx.throwCompileError("<eval>", err)
	}
	bc, err := compiler.CompileEval(cx, prog, backingLen, "<eval>", es)
	if err != nil {
		cx.throwCompileError("<eval>", err)
	}
	// Cache keys share the root source table, including its detached copy for slices.
	return bc, bc.Lines.Slice(0, int32(len(src)))
}

// pushEvalScope opens a new scope for the variables that direct evals declare in the running function.
func (cx *ExecutionContext) pushEvalScope() {
	o := heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, nil), heap.ClassEvalScope, nil)
	cur := &cx.frames[len(cx.frames)-1]
	cur.pushScope(o)
}

// scopeThis returns the this value of a call of a function found in the dynamic scope s.
func scopeThis(s heap.Value) heap.Value {
	if heap.ObjectClass(heap.ValueRawObject(s)) == heap.ClassEvalScope {
		return heap.Undefined
	}
	return s
}

// declareEvalVar declares the variable key of eval code in the depth-th innermost dynamic
// scope of the running function cl. With fn not -1, the variable is a function, which the
// register fn of regs holds.
func (cx *ExecutionContext) declareEvalVar(cl *heap.Object, key *heap.Object, depth int, regs []heap.Value, fn int) {
	var o *heap.Object
	for _, scopes := range [...][]*heap.Object{cx.frames[len(cx.frames)-1].scopes, heap.ObjectFn(cl).CapturedScopes()} {
		if depth <= len(scopes) {
			o = scopes[len(scopes)-depth]
			break
		}
		depth -= len(scopes)
	}
	k := heap.NamedKey(key)
	switch {
	case !cx.HasOwnProperty(o, k):
		v := heap.Undefined
		if fn >= 0 {
			v = regs[fn]
		}
		cx.DefinePropertyOrThrow(o, k, heap.DataDesc(v, heap.FlagsData))
	case fn >= 0:
		cx.setProp(o, k, regs[fn], heap.RawObjectValue(o))
	}
}

// functionKind is the kind of function that CreateDynamicFunction creates.
type functionKind uint8

const (
	NormalFunction functionKind = iota
	GeneratorFunction
	AsyncFunction
	AsyncGeneratorFunction
)

// CreateDynamicFunction implements CreateDynamicFunction for the running native constructor.
// The last of args is the body.
func (cx *ExecutionContext) CreateDynamicFunction(kind functionKind, args []heap.Value) heap.Value {
	newTarget := cx.GetNewTarget()
	if newTarget == nil {
		newTarget = cx.activeNative()
	}
	var params, body wtf8.String
	if len(args) > 0 {
		switch len(args) {
		case 1:
			body = cx.ToString(args[0])
		case 2:
			params = cx.ToString(args[0])
			body = cx.ToString(args[1])
		default:
			b := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
			for i, a := range args[:len(args)-1] {
				cx.PollAt(int64(i))
				if i > 0 {
					if !b.TryWriteByte(cx, ',') {
						cx.ThrowRangeError("invalid string length")
					}
				}
				p := cx.ToString(a)
				if !b.TryWriteString(cx, p) {
					cx.ThrowRangeError("invalid string length")
				}
			}
			params, _ = b.OwnString(cx)
			body = cx.ToString(args[len(args)-1])
		}
	}

	var pkind parser.FunctionKind
	fallback := heap.IntrinsicFunctionPrototype
	switch kind {
	case GeneratorFunction:
		pkind = parser.GeneratorFunction
		fallback = heap.IntrinsicGeneratorFunctionPrototype
	case AsyncFunction:
		pkind = parser.AsyncFunction
		fallback = heap.IntrinsicAsyncFunctionPrototype
	case AsyncGeneratorFunction:
		pkind = parser.AsyncGeneratorFunction
		fallback = heap.IntrinsicAsyncGeneratorFunctionPrototype
	}
	var fp *heap.FuncProto
	script := cx.activeScriptOrModule()
	cacheable := len(params) <= maxFuncCacheSource && len(body) <= maxFuncCacheSource-len(params) &&
		(script.realm == cx.realm && (script.module != nil || script == cx.realm.referrer || len(script.loaded) == 0))
	var k funcKey
	if cacheable {
		k = funcKey{
			kind:   kind,
			params: params,
			body:   body,
			script: script,
		}
		if cache := cx.funcCacheFor(script, false); cache != nil {
			fp = cache.get(k)
		}
	}
	if fp != nil {
		if heap.PollerInterrupted(&cx.space.Poller) {
			cx.Poll()
		}
	} else {
		var err error
		fp, err = cx.compileFunction("<anonymous>", params, body, pkind, script)
		if err != nil {
			cx.throwCompileError("<anonymous>", err)
		}
		if cacheable && !funcProtoHasTemplates(fp) {
			if cache := cx.funcCacheFor(script, true); cache != nil {
				cache.add(cx, k, fp)
			}
		}
	}
	proto := cx.GetPrototypeFromConstructor(newTarget, fallback)
	if len(fp.Protos()) == 1 {
		inner := fp.Protos()[0]
		if len(inner.Upvals) == 0 && inner.Realm() == cx.realmPart {
			o := cx.newClosure(inner, nil)
			if proto != cx.Intrinsic(fallback) {
				cx.SetPrototypeOf(o, proto)
			}
			return heap.RawObjectValue(o)
		}
	}
	f := cx.Call(cx.newScriptFunction(fp), heap.RawObjectValue(heap.RealmGlobalThis(&cx.realm.realmPart)))
	if proto != cx.Intrinsic(fallback) {
		cx.SetPrototypeOf(heap.ValueRawObject(f), proto)
	}
	return f
}
