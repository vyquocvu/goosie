// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"unsafe"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

type LeafKind = bytecode.LeafKind

const (
	LeafNone                  = bytecode.LeafNone
	leafReturnConst           = bytecode.LeafReturnConst
	LeafReturnParam           = bytecode.LeafReturnParam
	LeafStepUpval             = bytecode.LeafStepUpval
	LeafBinaryNum             = bytecode.LeafBinaryNum
	LeafParamProp             = bytecode.LeafParamProp
	LeafParamInstanceof       = bytecode.LeafParamInstanceof
	LeafThisPropLength        = bytecode.LeafThisPropLength
	LeafThisPropIndex         = bytecode.LeafThisPropIndex
	LeafThisPropSetGlobal     = bytecode.LeafThisPropSetGlobal
	LeafThisPropBitGlobal     = bytecode.LeafThisPropBitGlobal
	LeafThisPropBitOrEqGlobal = bytecode.LeafThisPropBitOrEqGlobal
	LeafThisPropCmpGlobalProp = bytecode.LeafThisPropCmpGlobalProp
	LeafThisPropSelect        = bytecode.LeafThisPropSelect
	LeafThisPropSetConst      = bytecode.LeafThisPropSetConst
)

// LeafInfo holds runtime-resolved metadata for a frameless leaf function shortcut.
type LeafInfo struct {
	kind    LeafKind
	op      bytecode.Opcode
	index   int32
	index2  int32
	cache   *PropCache
	cache2  *PropCache
	cache3  *PropCache
	cache4  *PropCache
	global  *GlobalCache
	global2 *GlobalCache
	value   Value
	step    float64
}

func (l *LeafInfo) Kind() LeafKind        { return l.kind }
func (l *LeafInfo) Op() bytecode.Opcode   { return l.op }
func (l *LeafInfo) Index() int32          { return l.index }
func (l *LeafInfo) Index2() int32         { return l.index2 }
func (l *LeafInfo) Cache() *PropCache     { return l.cache }
func (l *LeafInfo) Cache2() *PropCache    { return l.cache2 }
func (l *LeafInfo) Cache3() *PropCache    { return l.cache3 }
func (l *LeafInfo) Cache4() *PropCache    { return l.cache4 }
func (l *LeafInfo) Global() *GlobalCache  { return l.global }
func (l *LeafInfo) Global2() *GlobalCache { return l.global2 }
func (l *LeafInfo) Value() Value          { return l.value }
func (l *LeafInfo) Step() float64         { return l.step }

type ctorFieldKind uint8

const (
	ctorFieldParam ctorFieldKind = iota
	ctorFieldConst
	ctorFieldParamOrDefault
	ctorFieldParamOrFalsyDefault
)

type ctorField struct {
	key   *Object
	kind  ctorFieldKind
	param int32
	val   Value
}

const (
	simpleCtorGeneral uint8 = iota
	simpleCtorDirectParams
	simpleCtorFalsyDefaultParams
)

// simpleCtor describes a plain constructor that only assigns parameters or constants to own
// properties of this and then returns this or nothing. The field initializers of a class
// constructor are not part of what it describes.
type simpleCtor struct {
	fields      []ctorField
	fastKind    uint8
	cachedRoot  *Shape
	cachedOut   *Shape
	cachedEpoch uint64
}

func (sc *simpleCtor) CachedRoot() *Shape     { return sc.cachedRoot }
func (sc *simpleCtor) CachedOut() *Shape      { return sc.cachedOut }
func (sc *simpleCtor) CachedEpoch() uint64    { return sc.cachedEpoch }
func (sc *simpleCtor) FieldCount() int        { return len(sc.fields) }
func (sc *simpleCtor) FieldKey(i int) *Object { return sc.fields[i].key }

func newSimpleCtor(fields []ctorField) *simpleCtor {
	sc := &simpleCtor{fields: fields}
	if len(fields) >= 1 && len(fields) <= 4 {
		allDirect, allFalsy := true, true
		for i, f := range fields {
			if f.param != int32(i) {
				allDirect, allFalsy = false, false
				break
			}
			if f.kind != ctorFieldParam {
				allDirect = false
			}
			if f.kind != ctorFieldParamOrFalsyDefault {
				allFalsy = false
			}
		}
		switch {
		case allDirect:
			sc.fastKind = simpleCtorDirectParams
		case allFalsy:
			sc.fastKind = simpleCtorFalsyDefaultParams
		}
	}
	return sc
}

// simpleNewWrapper describes a function whose body is `return new GlobalCtor(arg0, ...)`.
type simpleNewWrapper struct {
	global         *GlobalCache
	site           *PropCache
	params         []int32
	identityParams bool
}

func (w *simpleNewWrapper) Global() *GlobalCache { return w.global }
func (w *simpleNewWrapper) Site() *PropCache     { return w.site }
func (w *simpleNewWrapper) Params() []int32      { return w.params }
func (w *simpleNewWrapper) IdentityParams() bool { return w.identityParams }

// forwardCtorEntry caches one resolved forwarding target and optional simpleCtor final shape
// keyed by the instance root shape.
type forwardCtorEntry struct {
	root   *Shape
	final  *Shape
	target *Object
	ref    *Value
	epoch  uint64
}

// forwardCtor describes a constructor whose body is `this.<methodKey>.apply(this, arguments)`
// followed by returning `this` (or `undefined`).
type forwardCtor struct {
	methodKey  *Object
	applyKey   *Object
	applyRef   *Value
	applyEpoch uint64
	entries    [8]forwardCtorEntry
	entryCount int
	nextSlot   int
}

func (fc *forwardCtor) MethodKey() *Object { return fc.methodKey }
func (fc *forwardCtor) ApplyKey() *Object  { return fc.applyKey }

// FuncProto is the compiled code of a function in the form the interpreter runs,
// shared by all closures made from it.
type FuncProto struct {
	*bytecode.Func

	name   wtf8.String
	code   []bytecode.Instr
	consts []Value
	keys   []*Object

	// caches holds the inline caches, and is nil until a frame of the function is pushed.
	caches []PropCache
	protos []*FuncProto

	templates       []TemplateSite
	regExps         []RegExpSite
	objectLitShapes []*Shape

	// ncopied is the number of the upvalues that are copies of the variables, by
	// [bytecode.UpvalDesc.ByValue].
	ncopied int

	length  int
	nparams int
	nclear  int
	nregs   int

	// clearFrom is the first register from nparams on that a new frame clears. The first
	// instructions write the registers between nparams and clearFrom before anything reads them.
	clearFrom int

	strict             bool
	isGenerator        bool
	isAsync            bool
	isConstructor      bool
	isClassConstructor bool
	isDerived          bool
	needsExtra         bool

	// legacyCallerArguments says whether the functions have the own properties caller and arguments
	// that implementations add to non-strict ordinary functions.
	legacyCallerArguments bool

	// script is the [[ScriptOrModule]] of the functions. Only scriptOrModuleOf reads it.
	script any

	// realm is the [[Realm]] of the functions. Each frame enters the context of the realm of its
	// linked code, including a replacement tail frame.
	realm *RealmPart

	// thisReg is the register that the first instruction loads this into, or -1 when the
	// first instruction does not load this. thisSloppy says whether it converts this the way
	// a non-strict function sees it.
	thisReg    int32
	thisSloppy bool

	// heapRegs says whether the frames of the functions keep their registers in their
	// generator instead of on the stack.
	heapRegs bool

	// inlineFrames says whether the fast paths of the interpreter loop may push frames of the
	// functions: the inline caches exist, and the functions are neither generators, async
	// functions nor class constructors.
	inlineFrames bool

	// inlineNew says whether OpNew may push frames of the constructor without re-entering exec.
	inlineNew bool

	// plainReturn says whether returns from frames of the function may skip polling interrupts.
	plainReturn bool

	// returnedProperty is the cache for x when the function starts with return this.x.
	returnedProperty *PropCache

	// simpleCtor is non-nil when the function is a simple field-initializing constructor.
	simpleCtor *simpleCtor

	// forwardCtor is non-nil when the function forwards construction to this.<method>.apply(this, arguments).
	forwardCtor *forwardCtor

	// simpleNewWrapper is non-nil when the function returns `new GlobalCtor(arg0, ...)`.
	simpleNewWrapper *simpleNewWrapper

	// leaf is non-nil when the function has a frameless leaf shortcut.
	leaf *LeafInfo

	// globals holds the inline caches of global variables, which Prepare allocates with
	// caches. It comes after the fields that calls read.
	globals []GlobalCache

	// plainFunction is the initial state of ordinary closures without upvalues.
	plainFunction *Function

	// directEvals caches compiled direct-eval code keyed by call site and source.
	directEvals any
}

// NewFuncProto returns a linked function prototype initialized from f for realm.
func NewFuncProto(poller poll.Poller, f *bytecode.Func, realm *RealmPart) *FuncProto {
	legacy := f.LegacyCallerArguments()
	p := &FuncProto{
		Func:                  f,
		name:                  wtf8.Clone(poller, f.Name),
		code:                  f.Code,
		consts:                poll.MakeSlice[Value](poller, len(f.Consts)),
		keys:                  make([]*Object, len(f.Keys)),
		protos:                make([]*FuncProto, len(f.Protos)),
		templates:             make([]TemplateSite, len(f.Templates)),
		regExps:               make([]RegExpSite, len(f.RegExps)),
		length:                f.Length,
		nparams:               f.NumParams,
		nclear:                f.NumClear,
		nregs:                 f.NumRegs,
		strict:                f.Strict,
		isGenerator:           f.IsGenerator,
		isAsync:               f.IsAsync,
		isConstructor:         f.IsConstructor,
		isClassConstructor:    f.IsClassConstructor,
		isDerived:             f.IsDerived,
		needsExtra:            f.NeedsExtra || legacy,
		legacyCallerArguments: legacy,
		realm:                 realm,
		thisReg:               -1,
		heapRegs:              f.IsGenerator || f.IsAsync,
	}
	if len(f.ObjectLits) > 0 {
		p.objectLitShapes = make([]*Shape, len(f.ObjectLits))
	}
	if len(f.Code) > 0 {
		switch i := f.Code[0]; i.Op {
		case bytecode.OpLoadThis:
			p.thisReg = i.A
		case bytecode.OpLoadThisSloppy:
			p.thisReg, p.thisSloppy = i.A, true
		}
	}
	p.clearFrom = f.ClearFrom
	var pacer poll.Pacer
	for _, d := range f.Upvals {
		pacer.Step(poller)
		if d.ByValue {
			p.ncopied++
		}
	}
	return p
}

func (p *FuncProto) Name() wtf8.String                   { return p.name }
func (p *FuncProto) Code() []bytecode.Instr              { return p.code }
func (p *FuncProto) SetCode(code []bytecode.Instr)       { p.code = code }
func (p *FuncProto) Consts() []Value                     { return p.consts }
func (p *FuncProto) Keys() []*Object                     { return p.keys }
func (p *FuncProto) Caches() []PropCache                 { return p.caches }
func (p *FuncProto) Protos() []*FuncProto                { return p.protos }
func (p *FuncProto) Templates() []TemplateSite           { return p.templates }
func (p *FuncProto) RegExps() []RegExpSite               { return p.regExps }
func (p *FuncProto) ObjectLitShapes() []*Shape           { return p.objectLitShapes }
func (p *FuncProto) Length() int                         { return p.length }
func (p *FuncProto) Nparams() int                        { return p.nparams }
func (p *FuncProto) ClearFrom() int                      { return p.clearFrom }
func (p *FuncProto) Nclear() int                         { return p.nclear }
func (p *FuncProto) Nregs() int                          { return p.nregs }
func (p *FuncProto) Strict() bool                        { return p.strict }
func (p *FuncProto) IsGenerator() bool                   { return p.isGenerator }
func (p *FuncProto) IsAsync() bool                       { return p.isAsync }
func (p *FuncProto) NeedsExtra() bool                    { return p.needsExtra }
func (p *FuncProto) LegacyCallerArguments() bool         { return p.legacyCallerArguments }
func (p *FuncProto) Script() any                         { return p.script }
func (p *FuncProto) SetScript(script any)                { p.script = script }
func (p *FuncProto) DirectEvals() any                    { return p.directEvals }
func (p *FuncProto) SetDirectEvals(v any)                { p.directEvals = v }
func (p *FuncProto) Realm() *RealmPart                   { return p.realm }
func (p *FuncProto) ThisReg() int32                      { return p.thisReg }
func (p *FuncProto) ThisSloppy() bool                    { return p.thisSloppy }
func (p *FuncProto) HeapRegs() bool                      { return p.heapRegs }
func (p *FuncProto) InlineFrames() bool                  { return p.inlineFrames }
func (p *FuncProto) InlineNew() bool                     { return p.inlineNew }
func (p *FuncProto) PlainReturn() bool                   { return p.plainReturn }
func (p *FuncProto) ReturnedProperty() *PropCache        { return p.returnedProperty }
func (p *FuncProto) SimpleCtor() *simpleCtor             { return p.simpleCtor }
func (p *FuncProto) ForwardCtor() *forwardCtor           { return p.forwardCtor }
func (p *FuncProto) SimpleNewWrapper() *simpleNewWrapper { return p.simpleNewWrapper }
func (p *FuncProto) Leaf() *LeafInfo                     { return p.leaf }
func (p *FuncProto) LeafKind() LeafKind {
	if p.leaf == nil {
		return LeafNone
	}
	return p.leaf.kind
}
func (p *FuncProto) Globals() []GlobalCache { return p.globals }

func sliceBytes[T any](s []T) int {
	return cap(s) * int(unsafe.Sizeof(s[0]))
}

// DynamicCodeBytes estimates the cache charge for p, sharing seenShapes
// across the compiled tree. It may stop once the charge exceeds limit.
func (p *FuncProto) DynamicCodeBytes(poller poll.Poller, limit int, includeLines bool, seenShapes map[*Shape]bool) int {
	f := p.Func
	n := int(unsafe.Sizeof(*p)+unsafe.Sizeof(*f)) + len(f.Name) + len(f.File)
	n += len(p.name)
	// Code shares storage with f. The prepared shortcuts and
	// returnedProperty point into the same inline caches.
	n += sliceBytes(p.code) + sliceBytes(p.consts) + sliceBytes(p.keys)
	n += sliceBytes(p.protos) + sliceBytes(p.objectLitShapes) + sliceBytes(p.regExps)
	n += sliceBytes(f.Handlers) + sliceBytes(f.Positions) + sliceBytes(f.Upvals)
	n += sliceBytes(f.ShadowedParams) + sliceBytes(f.EvalScopes)
	n += f.NumCaches*int(unsafe.Sizeof(PropCache{})) + f.NumGlobalCaches*int(unsafe.Sizeof(GlobalCache{}))
	// A nested Source is a span of its enclosing or detached line table.
	if f.Lines == nil {
		n += max(len(f.Source), f.SourceBackingLen)
	} else if includeLines {
		n += int(unsafe.Sizeof(*f.Lines)) + f.Lines.CacheBytes(poller)
	}
	n += p.shortcutBytes()
	if len(f.Upvals) == 0 && !f.IsMethod && !f.IsClassConstructor {
		n += int(unsafe.Sizeof(Function{}))
	}
	if n > limit {
		return limit + 1
	}
	var pacer poll.Pacer
	// Each literal keeps its entire prefix chain alive. The realm owns the
	// root, and the keys are charged separately below.
	for _, shape := range p.objectLitShapes {
		pacer.Step(poller)
		for s := shape; s.parent != nil && !seenShapes[s]; s = s.parent {
			pacer.Step(poller)
			seenShapes[s] = true
			n += int(unsafe.Sizeof(*s)) + sliceBytes(s.small)
			// Charge the incoming transition's weak handle. Branching
			// parents also store it in a swept table with spare capacity.
			n += int(unsafe.Sizeof(uintptr(0)))
			if s.parent.transitions.rest.entries != nil {
				n += 2 * int(unsafe.Sizeof(transitionKey{})+unsafe.Sizeof(sweptRef[Shape]{}))
			}
			if n > limit {
				return limit + 1
			}
		}
	}
	// A consuming link drops these slices. Charge any that remain with
	// the linked prototype, including the payloads replaced by heap values.
	n += sliceBytes(f.Consts) + sliceBytes(f.Keys) + sliceBytes(f.ObjectLits)
	n += sliceBytes(f.Protos) + sliceBytes(f.RegExps)
	for _, c := range f.Consts {
		pacer.Step(poller)
		n += len(c.Str) + cap(c.Bytes)
	}
	for _, k := range f.Keys {
		pacer.Step(poller)
		n += len(k)
	}
	for _, keys := range f.ObjectLits {
		pacer.Step(poller)
		n += sliceBytes(keys)
	}
	for _, scope := range f.EvalScopes {
		pacer.Step(poller)
		n += sliceBytes(scope.Vars)
		if n > limit {
			return limit + 1
		}
		// Detachment can clone each name independently of Source.
		for _, v := range scope.Vars {
			pacer.Step(poller)
			n += len(v.Name)
			if n > limit {
				return limit + 1
			}
		}
	}
	for _, v := range p.consts {
		pacer.Step(poller)
		switch {
		case v.IsString():
			n += int(unsafe.Sizeof(keyTextObject{})) + len(v.String())
		case v.IsBigInt() && !ValueIsBigInt64(v):
			n += int(unsafe.Sizeof(bigIntObject{})) + sliceBytes(v.BigInt().Bits())
		}
	}
	// Each property access has its own site, but sites for the same
	// property share the interned key.
	seenKeys := make(map[*Object]bool)
	for _, key := range p.keys {
		pacer.Step(poller)
		if seenKeys[key] {
			continue
		}
		seenKeys[key] = true
		n += int(unsafe.Sizeof(keyTextObject{})) + len(key.String())
		if n > limit {
			return limit + 1
		}
	}
	return n
}

func (p *FuncProto) shortcutBytes() int {
	sc := p.Shortcuts
	if sc == nil {
		return 0
	}
	n := int(unsafe.Sizeof(*sc))
	if sc.Leaf != nil {
		n += int(unsafe.Sizeof(*sc.Leaf) + unsafe.Sizeof(LeafInfo{}))
	}
	if len(sc.SimpleCtor) != 0 {
		n += sliceBytes(sc.SimpleCtor) + int(unsafe.Sizeof(simpleCtor{})) + len(sc.SimpleCtor)*int(unsafe.Sizeof(ctorField{}))
	}
	if sc.ForwardCtor != nil {
		n += int(unsafe.Sizeof(*sc.ForwardCtor) + unsafe.Sizeof(forwardCtor{}))
	}
	if w := sc.SimpleNewWrapper; w != nil {
		n += int(unsafe.Sizeof(*w)+unsafe.Sizeof(simpleNewWrapper{})) + sliceBytes(w.Params)
	}
	return n
}

// ClearInlineCaches releases speculative references held by p.
func (p *FuncProto) ClearInlineCaches(poller poll.Poller) {
	// Leaf and constructor shortcuts point into these slices.
	poll.Clear(poller, p.caches)
	poll.Clear(poller, p.globals)
	if sc := p.simpleCtor; sc != nil {
		sc.cachedRoot, sc.cachedOut, sc.cachedEpoch = nil, nil, 0
	}
	if fc := p.forwardCtor; fc != nil {
		fc.applyRef, fc.applyEpoch = nil, 0
		clear(fc.entries[:])
		fc.entryCount, fc.nextSlot = 0, 0
	}
}

// ClearShortcuts clears the frameless call shortcuts on p and its nested prototypes.
func (p *FuncProto) ClearShortcuts() {
	p.Prepare()
	p.leaf = nil
	p.returnedProperty = nil
	p.simpleCtor = nil
	p.forwardCtor = nil
	p.simpleNewWrapper = nil
	for _, q := range p.protos {
		q.ClearShortcuts()
	}
}

type TemplateSite struct {
	cooked []Value
	raw    []Value
	object *Object
}

func NewTemplateSite(cooked, raw []Value) TemplateSite {
	return TemplateSite{
		cooked: cooked,
		raw:    raw,
	}
}

func (t *TemplateSite) Cooked() []Value     { return t.cooked }
func (t *TemplateSite) Raw() []Value        { return t.raw }
func (t *TemplateSite) Object() *Object     { return t.object }
func (t *TemplateSite) SetObject(o *Object) { t.object = o }

// FirstCleared returns the first register that a new frame of p for argc arguments clears.
func (p *FuncProto) FirstCleared(argc int) int {
	if argc < p.nparams {
		return argc
	}
	return p.clearFrom
}

// PollReturnCodeLen is the smallest bytecode length of a function whose returns to a JavaScript
// caller check for a pending interruption.
const PollReturnCodeLen = 1024

// Prepare allocates the inline caches of p, which a frame of p needs.
func (p *FuncProto) Prepare() {
	if p.caches == nil {
		var poller poll.Poller
		if p.realm != nil {
			poller = p.realm
		}
		// A non-nil cache slice marks the prototype prepared. Either allocation can interrupt.
		caches := poll.MakeSlice[PropCache](poller, p.NumCaches)
		p.globals = poll.MakeSlice[GlobalCache](poller, p.NumGlobalCaches)
		p.caches = caches
		p.inlineFrames = !p.heapRegs && !p.isClassConstructor
		p.inlineNew = !p.heapRegs
		p.plainReturn = len(p.code) < PollReturnCodeLen
		if sc := p.Shortcuts; sc != nil {
			if sc.Leaf != nil {
				d := sc.Leaf
				li := &LeafInfo{
					kind:   d.Kind,
					op:     d.Op,
					index:  d.Index,
					index2: d.Index2,
					value:  p.resolveConstSpec(d.Const),
					step:   d.Step,
				}
				if d.Cache >= 0 {
					li.cache = &p.caches[d.Cache]
				}
				if d.Cache2 >= 0 {
					li.cache2 = &p.caches[d.Cache2]
				}
				if d.Cache3 >= 0 {
					li.cache3 = &p.caches[d.Cache3]
				}
				if d.Cache4 >= 0 {
					li.cache4 = &p.caches[d.Cache4]
				}
				if d.Global >= 0 {
					li.global = &p.globals[d.Global]
				}
				if d.Global2 >= 0 {
					li.global2 = &p.globals[d.Global2]
				}
				p.leaf = li
			}
			if sc.ReturnedPropertySite >= 0 {
				p.returnedProperty = &p.caches[sc.ReturnedPropertySite]
			}
			if len(sc.SimpleCtor) > 0 {
				fields := make([]ctorField, len(sc.SimpleCtor))
				for i, spec := range sc.SimpleCtor {
					fields[i] = ctorField{
						key:   p.keys[spec.Key],
						kind:  ctorFieldKind(spec.Kind),
						param: spec.Param,
						val:   p.resolveConstSpec(spec.Default),
					}
				}
				p.simpleCtor = newSimpleCtor(fields)
			}
			if sc.ForwardCtor != nil {
				p.forwardCtor = &forwardCtor{
					methodKey: p.keys[sc.ForwardCtor.MethodKey],
					applyKey:  p.keys[sc.ForwardCtor.ApplyKey],
				}
			}
			if sc.SimpleNewWrapper != nil {
				p.simpleNewWrapper = &simpleNewWrapper{
					global:         &p.globals[sc.SimpleNewWrapper.Global],
					site:           &p.caches[sc.SimpleNewWrapper.Site],
					params:         sc.SimpleNewWrapper.Params,
					identityParams: sc.SimpleNewWrapper.IdentityParams,
				}
			}
		}
	}
}

func (p *FuncProto) resolveConstSpec(spec bytecode.ConstSpec) Value {
	switch spec.Kind {
	case bytecode.ConstSpecNull:
		return Null
	case bytecode.ConstSpecTrue:
		return True
	case bytecode.ConstSpecFalse:
		return False
	case bytecode.ConstSpecInt:
		return Number(float64(spec.Value))
	case bytecode.ConstSpecPool:
		return p.consts[spec.Value]
	default:
		return Undefined
	}
}

// ClosurePrototypeIntrinsic returns the intrinsic prototype of closures of p.
func (p *FuncProto) ClosurePrototypeIntrinsic() Intrinsic {
	switch {
	case p.isGenerator && p.isAsync:
		return IntrinsicAsyncGeneratorFunctionPrototype
	case p.isGenerator:
		return IntrinsicGeneratorFunctionPrototype
	case p.isAsync:
		return IntrinsicAsyncFunctionPrototype
	}
	return IntrinsicFunctionPrototype
}
