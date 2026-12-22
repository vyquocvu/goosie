// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/compiler"
	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/parser"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/runtime/quiet"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// NewExecutionContextWithBigIntResultLimit limits checked BigInt results to maxBits bits.
func NewExecutionContextWithBigIntResultLimit(maxBits int64) *ExecutionContext {
	cx, _ := NewExecutionContext(nil)
	heap.SpaceSetMaxBigIntResultBits(cx.space, maxBits)
	return cx
}

// InternedCount returns the number of entries in the table of interned strings of cx.
func InternedCount(cx *ExecutionContext) int {
	return heap.SpaceInternedStringCount(cx.space)
}

// ObjectTransitionCount returns the number of transitions from the empty shape of the objects
// whose prototype is %Object.prototype%.
func ObjectTransitionCount(cx *ExecutionContext) int {
	return heap.RealmObjectShape(&cx.realm.realmPart).TransitionCount()
}

// ElementStorage returns the number of values that the storage of the elements of the object
// v has room for, including those that removing its first elements left unused.
func ElementStorage(v heap.Value) int {
	return heap.ObjectElemsStorage(heap.ValueRawObject(v))
}

// StackSize returns the number of slots of the stack of cx.
func StackSize(cx *ExecutionContext) int {
	return len(cx.stack)
}

// JobStorage returns the number of jobs that the storage of the job queue of cx has room for.
func JobStorage(cx *ExecutionContext) int {
	return cap(cx.jobs.jobs)
}

// TraceShortcut records the distance to the next dispatched instruction of f after each
// execution of its single op site. bypass forces that site to take its generic path.
func TraceShortcut(t *testing.T, f heap.Value, op bytecode.Opcode, bypass bool, distances *[]int) {
	t.Helper()
	fp := heap.ObjectFn(heap.ValueRawObject(f)).Code()
	code := fp.Code()
	site := -1
	for pc, i := range code {
		if i.Op == op {
			if site >= 0 {
				t.Fatalf("multiple %v sites in %s", op, fp.Name())
			}
			site = pc
		}
	}
	if site < 0 {
		t.Fatalf("no %v site in %s", op, fp.Name())
	}

	switch op {
	case bytecode.OpCopyPropToGlobal:
		if code[site+1].Op != bytecode.OpGetProp {
			t.Fatal("expected the source property read after OpCopyPropToGlobal")
		}
	case bytecode.OpGetPropChain:
		if code[site+1].Op != bytecode.OpGetProp {
			t.Fatal("expected a second named read after OpGetPropChain")
		}
	case bytecode.OpGetMethod:
		call := code[site+1]
		if call.Op != bytecode.OpCall || call.B != code[site].A {
			t.Fatal("expected a call of the loaded method after OpGetMethod")
		}
	case bytecode.OpMulAdd:
		if add := code[site+1]; add.Op != bytecode.OpAdd || (add.B == code[site].A) == (add.C == code[site].A) {
			t.Fatal("expected an addition of the product after OpMulAdd")
		}
		if bypass {
			code = slices.Clone(code)
			code[site].Op = bytecode.OpMul
			fp.SetCode(code)
		}
	case bytecode.OpIncGetIndex, bytecode.OpPostIncGetIndex:
		read := code[site+1]
		if read.Op != bytecode.OpGetIndex || read.C != code[site].A {
			t.Fatalf("expected an index read with the key of %v after it", op)
		}
		if bypass {
			// Give this VM its own copy, where the increment does not run the read.
			code = slices.Clone(code)
			if op == bytecode.OpIncGetIndex {
				code[site].Op = bytecode.OpInc
			} else {
				code[site].Op = bytecode.OpPostInc
			}
			fp.SetCode(code)
		}
	case bytecode.OpIterNextPair:
		if code[site+1].Op != bytecode.OpExtra || code[site+2].Op != bytecode.OpIterNext {
			t.Fatal("expected the extra word and ordinary iterator step after OpIterNextPair")
		}
		if bypass {
			// Give this VM its own copy and keep the offsets of handlers and jumps.
			code = slices.Clone(code)
			jump := bytecode.Instr{
				Op: bytecode.OpJump,
				A:  int32(site + 2),
			}
			code[site], code[site+1] = jump, jump
			fp.SetCode(code)
		}
	default:
		t.Fatalf("unsupported shortcut %v", op)
	}

	var stepping bool
	executionContextOf(fp.Realm()).checks.observeSteps(func(current *heap.FuncProto, pc int) {
		if current != fp {
			return
		}
		if stepping {
			*distances = append(*distances, pc-site)
		}
		stepping = pc == site
		if stepping && bypass && op == bytecode.OpCopyPropToGlobal {
			store := code[code[site].C-1]
			fp.Globals()[store.C] = heap.GlobalCache{}
		}
		if stepping && bypass && (op == bytecode.OpGetPropChain || op == bytecode.OpGetMethod) {
			// A cold lookup dispatches the following read or call separately.
			fp.Caches()[code[site].C] = heap.PropCache{}
		}
	})
}

// ValidateExec reports whether the interpreter checks the code that it runs.
const ValidateExec = validateExec

// TraceQuietMultiplications counts annotated multiplies of f dispatched by execQuiet.
func TraceQuietMultiplications(f heap.Value, count *int) {
	fp := heap.ObjectFn(heap.ValueRawObject(f)).Code()
	executionContextOf(fp.Realm()).checks.observeSteps(func(current *heap.FuncProto, pc int) {
		if current != fp || fp.Code()[pc].Op != bytecode.OpMulAdd {
			return
		}
		var callers [8]uintptr
		frames := runtime.CallersFrames(callers[:runtime.Callers(1, callers[:])])
		for {
			frame, more := frames.Next()
			if strings.HasSuffix(frame.Function, ".(*agent).execQuiet") {
				*count += 1
				return
			}
			if !more {
				return
			}
		}
	})
}

// TierStepCounts records how many instructions each interpreter loop dispatched.
type TierStepCounts struct {
	Fast  int
	Quiet int
	Slow  int
}

// TraceTierSteps counts instructions of f dispatched by execFast, execQuiet, and exec.
func TraceTierSteps(f heap.Value, counts *TierStepCounts) {
	fp := heap.ObjectFn(heap.ValueRawObject(f)).Code()
	executionContextOf(fp.Realm()).checks.observeSteps(func(current *heap.FuncProto, pc int) {
		if current != fp {
			return
		}
		var callers [8]uintptr
		frames := runtime.CallersFrames(callers[:runtime.Callers(1, callers[:])])
		for {
			frame, more := frames.Next()
			switch {
			case strings.HasSuffix(frame.Function, ".(*agent).execFast"):
				counts.Fast++
				return
			case strings.HasSuffix(frame.Function, ".(*agent).execQuiet"):
				counts.Quiet++
				return
			case strings.HasSuffix(frame.Function, ".(*agent).exec"):
				counts.Slow++
				return
			}
			if !more {
				return
			}
		}
	})
}

// Registers is the registers of a running frame, loaded when it was created or last reloaded.
type Registers struct {
	ag   *agent
	fp   *heap.FuncProto
	regs []heap.Value
}

// NewRegisters starts a frame of f and loads its registers.
func NewRegisters(f *bytecode.Func) *Registers {
	fp := heap.NewFuncProto(nil, f, nil)
	ag := &agent{
		frames: []frame{{
			fp: fp,
		}},
		active:        &ExecutionContext{},
		maxStackSlots: limits.DefaultMaxStackSlots,
	}
	ag.ensureStack(fp.Nregs() + 1)
	return &Registers{
		ag:   ag,
		fp:   fp,
		regs: ag.stack[:fp.Nregs()+1],
	}
}

// Step checks the instruction at pc as the interpreter loop does before running it.
func (r *Registers) Step(pc int) {
	r.ag.checkStep(r.fp, pc, r.regs)
}

// EnsureStack makes room on the stack as a call does, without reloading the registers.
func (r *Registers) EnsureStack() {
	r.ag.ensureStack(r.fp.Nregs() + 1)
}

// Reload loads the registers as the interpreter loop does after a call.
func (r *Registers) Reload() {
	r.regs = r.ag.reload(r.regs, 0, r.fp)
}

// Set stores v in the register i of the registers loaded last.
func (r *Registers) Set(i int, v heap.Value) {
	r.regs[i] = v
}

// Get returns the register i of the registers loaded last.
func (r *Registers) Get(i int) heap.Value {
	return r.regs[i]
}

// CheckDispatchSequence checks successive instruction offsets in a frame of f.
func CheckDispatchSequence(f *bytecode.Func, pcs ...int) {
	fp := heap.NewFuncProto(nil, f, nil)
	ag := &agent{
		frames: []frame{{
			fp: fp,
		}},
		active:        &ExecutionContext{},
		stack:         make([]heap.Value, fp.Nregs()+1),
		maxStackSlots: limits.DefaultMaxStackSlots,
	}
	for _, pc := range pcs {
		ag.checkStep(fp, pc, ag.stack)
	}
}

// SetDisableQuietKernels disables quiet native fast kernels on cx for differential tests.
func SetDisableQuietKernels(cx *ExecutionContext, disable bool) {
	cx.disableQuietKernels = disable
}

// UnfuseFunc clones f and its nested Protos into an unoptimized reference form that still passes
// [bytecode.Func.Validate]: it clears fusion, discard, and accumulate flags, demotes optional
// fused opcodes to their base forms, and restores full register clear.
func UnfuseFunc(f *bytecode.Func) *bytecode.Func {
	cp := *f
	cp.Shortcuts = nil
	cp.Code = slices.Clone(f.Code)
	cp.Consts = slices.Clone(f.Consts)
	cp.Keys = slices.Clone(f.Keys)
	cp.ClearFrom = cp.NumParams
	cp.NumClear = cp.NumRegs
	for i := 0; i < len(cp.Code); i++ {
		in := &cp.Code[i]
		in.Flags &^= bytecode.FlagFuseNext | bytecode.FlagFuseCompound | bytecode.FlagUnrollIncGetIndex |
			bytecode.FlagAccumulate | bytecode.FlagDiscard
		if base, ok := in.Op.UnfuseTo(); ok {
			in.Op = base
			continue
		}
		switch in.Op {
		case bytecode.OpCopyPropToGlobal:
			store := cp.Code[in.C-1]
			in.Op = bytecode.OpResolveGlobal
			in.B = store.B
			in.C = int32(cp.NumGlobalCaches)
			cp.NumGlobalCaches++
		case bytecode.OpIterNextPair:
			target := int32(i + 2)
			cp.Code[i] = bytecode.Instr{
				Op: bytecode.OpJump,
				A:  target,
			}
			cp.Code[i+1] = bytecode.Instr{
				Op: bytecode.OpJump,
				A:  target,
			}
			i++
		}
	}
	if len(f.Protos) > 0 {
		cp.Protos = make([]*bytecode.Func, len(f.Protos))
		for i, p := range f.Protos {
			cp.Protos[i] = UnfuseFunc(p)
		}
	}
	return &cp
}

// DisableScriptShortcuts prepares every FuncProto in s and clears its frameless call/new shortcuts
// (LeafKind, ReturnedProperty, SimpleCtor, ForwardCtor, SimpleNewWrapper).
func DisableScriptShortcuts(s *Script) {
	s.code.ClearShortcuts()
}

// BindUnfusedScript clones u's bytecode into its unfused reference form, validates it, binds it to
// cx, and disables all FuncProto frameless shortcuts.
func BindUnfusedScript(cx *ExecutionContext, u *UnboundScript) (*Script, error) {
	unfused := UnfuseFunc(u.code)
	if err := unfused.Validate(); err != nil {
		return nil, err
	}
	s := &Script{
		code: cx.linkShared(unfused, &scriptOrModule{
			file:  u.file,
			realm: cx.realm,
		}),
	}
	DisableScriptShortcuts(s)
	return s, nil
}

// BindScriptFunc binds a caller-constructed bytecode function to cx as a Script without
// running compiler optimization or validation, for negative runtime validation tests.
func BindScriptFunc(cx *ExecutionContext, f *bytecode.Func) *Script {
	return &Script{
		code: cx.linkShared(f, &scriptOrModule{
			file:  f.File,
			realm: cx.realm,
		}),
	}
}

// ParseUnoptimizedScript compiles src with compiler optimizations disabled, validates it,
// and binds it to cx with all FuncProto frameless shortcuts disabled.
func ParseUnoptimizedScript(cx *ExecutionContext, file string, src wtf8.String) (*Script, error) {
	prog, err := parser.ParseScript(src, parser.Options{})
	if err != nil {
		return nil, err
	}
	bc, err := compiler.CompileScriptUnoptimized(nil, prog, file)
	if err != nil {
		return nil, err
	}
	if err := bc.Validate(); err != nil {
		return nil, err
	}
	s := &Script{
		code: cx.linkShared(bc, &scriptOrModule{
			file:  file,
			realm: cx.realm,
		}),
	}
	DisableScriptShortcuts(s)
	return s, nil
}

// ParseUnfusedScript compiles src, rewrites the compiled bytecode into its unfused reference form,
// validates it, binds it to cx, and disables all FuncProto frameless shortcuts.
func ParseUnfusedScript(cx *ExecutionContext, file string, src wtf8.String) (*Script, error) {
	bc, err := compileScriptCode(nil, file, src)
	if err != nil {
		return nil, err
	}
	unfused := UnfuseFunc(bc)
	if err := unfused.Validate(); err != nil {
		return nil, err
	}
	s := &Script{
		code: cx.linkShared(unfused, &scriptOrModule{
			file:  file,
			realm: cx.realm,
		}),
	}
	DisableScriptShortcuts(s)
	return s, nil
}

// CorruptCaches makes every filled cache of the function f answer wrongly for the receivers that
// it already answers for.
func CorruptCaches(f heap.Value) {
	fp := heap.ObjectFn(heap.ValueRawObject(f)).Code()
	fp.CorruptCaches(heap.ValueRawObject(f))
}

// BuiltinHolders returns the objects that have got a private shape since the creation of the
// built-in objects of cx started. It is empty once their creation has ended.
func BuiltinHolders(cx *ExecutionContext) []*heap.Object {
	return heap.SpaceBuiltinHolders(cx.space)
}

// InitAllBuiltins initializes all lazy built-in families of cx.
func InitAllBuiltins(cx *ExecutionContext) {
	for f := heap.BuiltinFamily(1); f < heap.FamilyCount; f++ {
		cx.initBuiltinFamily(f)
	}
}

// RunningFunction returns the innermost running function written in JavaScript, or undefined.
func RunningFunction(cx *ExecutionContext) heap.Value {
	if n := len(cx.frames); n > 0 {
		return heap.RawObjectValue(cx.frames[n-1].cl)
	}
	return heap.Undefined
}

// Shortcut is a native function of a realm that has forms that its callers use instead of calling it.
type Shortcut struct {
	// Name is the name of the function, qualified with that of the object that holds it.
	Name string

	Func      heap.Value
	Contract  ShortcutContract
	Frameless bool

	// Forms are the names of the forms.
	Forms []string
}

// Shortcuts returns the native functions with forms that holders, the global object and the
// intrinsics of cx lead to. It calls observe for what happens to them from then on: "start" when
// a form or, as the form "native", the function starts, and "taken" or "declined" when a form ends.
func Shortcuts(t *testing.T, cx *ExecutionContext, holders []*heap.Object, observe func(s *Shortcut, form, event string)) ([]*Shortcut, func()) {
	return shortcutsMatching(t, cx, holders, "", observe)
}

// ShortcutFor returns the single shortcut named name in holders and wraps only it with observe.
func ShortcutFor(t *testing.T, cx *ExecutionContext, holders []*heap.Object, name string, observe func(s *Shortcut, form, event string)) (*Shortcut, func()) {
	list, cleanup := shortcutsMatching(t, cx, holders, name, observe)
	if len(list) != 1 {
		cleanup()
		t.Fatalf("shortcut %q: found %d matches, want 1", name, len(list))
	}
	return list[0], cleanup
}

func shortcutsMatching(t *testing.T, cx *ExecutionContext, holders []*heap.Object, only string, observe func(s *Shortcut, form, event string)) ([]*Shortcut, func()) {
	t.Helper()
	var objects []*heap.Object
	names := map[*heap.Object]string{}
	visit := func(o *heap.Object, name string) {
		if o == nil || heap.ObjectClass(o) == heap.ClassProxy {
			return
		}
		if old, ok := names[o]; !ok {
			names[o] = name
			objects = append(objects, o)
		} else if old == "" {
			names[o] = name
		}
	}
	for _, o := range holders {
		visit(o, "")
	}
	visit(heap.RealmGlobal(&cx.realm.realmPart), "")
	for _, o := range heap.RealmAllIntrinsics(&cx.realm.realmPart) {
		visit(o, "")
	}
	// The slice grows while it is visited.
	for i := 0; i < len(objects); i++ {
		o := objects[i]
		visit(cx.ProtoOf(o), "")
		for _, k := range cx.OwnKeys(o) {
			if d, ok := cx.GetOwnProperty(o, k); ok {
				name := holderName(cx, o) + string(cx.KeyString(k))
				visit(d.Value().Object(), name)
				visit(d.Getter(), name)
				visit(d.Setter(), name)
			}
		}
	}
	count := nativeFastCount
	var cleaned bool
	cleanup := func() {
		if cleaned {
			return
		}
		cleaned = true
		clear(nativeTable.fasts[count+1:])
		nativeFastCount = count
	}
	t.Cleanup(cleanup)
	var shortcuts []*Shortcut
	for _, o := range objects {
		if heap.ObjectFn(o) == nil || heap.ObjectFn(o).Info() == nil || nativeFastOf(heap.ObjectFn(o).Info().Native()) == nil && heap.ObjectFn(o).Info().Extremum() == extremumNone {
			continue
		}
		s := &Shortcut{
			Name:      names[o],
			Func:      heap.RawObjectValue(o),
			Frameless: heap.ObjectFn(o).Frameless(),
		}
		if s.Name == "" {
			s.Name = string(heap.ObjectFn(o).NativeName())
		}
		if only != "" && s.Name != only {
			continue
		}
		s.wrap(t, observe)
		if o == heap.RealmIntrinsic(&cx.realm.realmPart, heap.IntrinsicArrayPrototypePush) || o == heap.RealmIntrinsic(&cx.realm.realmPart, heap.IntrinsicArrayPrototypePop) {
			// The interpreter runs calls of the function itself.
			s.Forms = append(s.Forms, "intrinsic")
		}
		shortcuts = append(shortcuts, s)
	}
	return shortcuts, cleanup
}

// holderName returns the prefix for the names of the properties of the built-in object o.
func holderName(cx *ExecutionContext, o *heap.Object) string {
	if heap.ObjectFn(o) != nil {
		return string(heap.ObjectFn(o).NativeName()) + "."
	}
	if v, ok := heap.DiagnosticDataProperty(o, cx.Key(heap.KeyConstructor)); ok && heap.ObjectFn(heap.ValueRawObject(v)) != nil {
		if d, ok := cx.GetOwnProperty(heap.ValueRawObject(v), heap.NamedKey(cx.Key(heap.KeyPrototype))); ok && heap.ValueRawObject(d.Value()) == o {
			return string(heap.ObjectFn(heap.ValueRawObject(v)).NativeName()) + ".prototype."
		}
	}
	if v, ok := heap.DiagnosticDataProperty(o, cx.WellKnownSymbol(heap.SymbolToStringTag)); ok && v.IsString() {
		return string(v.String()) + "."
	}
	return ""
}

// wrap fills in the forms of s and makes them call observe.
func (s *Shortcut) wrap(t *testing.T, observe func(s *Shortcut, form, event string)) {
	t.Helper()
	fn := heap.ObjectFn(heap.ValueRawObject(s.Func))
	ObserveNative(s.Func, func() {
		observe(s, "native", "start")
	})
	if fn.Info().Extremum() != extremumNone {
		s.Forms = append(s.Forms, "extremum")
	}
	fast := nativeFastOf(fn.Info().Native())
	if fast == nil {
		return
	}
	s.Contract = fast.contract
	ended := func(form string, taken bool) {
		if taken {
			observe(s, form, "taken")
		} else {
			observe(s, form, "declined")
		}
	}
	wrapped := *fast
	for field, value := range reflect.ValueOf(*fast).Fields() {
		if value.Kind() != reflect.Func || value.IsNil() {
			continue
		}
		form := field.Name
		s.Forms = append(s.Forms, form)
		switch form {
		case "step":
			wrapped.step = func(cx *ExecutionContext, this heap.Value) (heap.Value, iteratorStepStatus) {
				observe(s, form, "start")
				v, st := fast.step(cx, this)
				ended(form, st != iteratorStepDeclined)
				return v, st
			}
		case "framedStep":
			wrapped.framedStep = func(cx *ExecutionContext, this heap.Value) (heap.Value, iteratorStepStatus) {
				observe(s, form, "start")
				v, st := fast.framedStep(cx, this)
				ended(form, true)
				return v, st
			}
		case "arrayIndex":
			wrapped.arrayIndex = func(cx *ExecutionContext, o *heap.Object, i uint32) heap.Value {
				observe(s, form, "start")
				v := fast.arrayIndex(cx, o, i)
				ended(form, true)
				return v
			}
		case "pairStep":
			wrapped.pairStep = func(state any) (heap.Value, heap.Value, quiet.PairStep) {
				observe(s, form, "start")
				a, b, st := fast.pairStep(state)
				ended(form, st != quiet.PairDeclined)
				return a, b, st
			}
		case "number1":
			wrapped.number1 = func(x float64) float64 {
				observe(s, form, "start")
				defer ended(form, true)
				return fast.number1(x)
			}
		case "number2":
			wrapped.number2 = func(x, y float64) float64 {
				observe(s, form, "start")
				defer ended(form, true)
				return fast.number2(x, y)
			}
		case "method0":
			wrapped.method0 = func(q quiet.Context, this heap.Value) (heap.Value, bool) {
				observe(s, form, "start")
				v, ok := fast.method0(q, this)
				ended(form, ok)
				return v, ok
			}
		case "method1":
			wrapped.method1 = func(q quiet.Context, this, x heap.Value) (heap.Value, bool) {
				observe(s, form, "start")
				v, ok := fast.method1(q, this, x)
				ended(form, ok)
				return v, ok
			}
		case "method2":
			wrapped.method2 = func(q quiet.Context, this, x, y heap.Value) (heap.Value, bool) {
				observe(s, form, "start")
				v, ok := fast.method2(q, this, x, y)
				ended(form, ok)
				return v, ok
			}
		default:
			t.Fatalf("%s has a form %s that the test does not know", s.Name, form)
		}
	}
	fn.SetNative(heap.NewNative(fn.Info().Native().Index(), addNativeFast(&wrapped)))
}

// observers maps the functions of [ObserveNative] to functions that observe the calls of the code
// that they had, which keep nothing alive longer.
var observers = heap.NewWeakTable()

var nativeObserved = RegisterNative(func(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
	return observer(cx.activeNative())(cx, this, args)
})

func observer(f *heap.Object) NativeFunc {
	v, _ := observers.Get(heap.RawObjectValue(f))
	return heap.ObjectExtState(heap.ValueRawObject(v)).(NativeFunc)
}

// ObserveNative makes the native function f call observe whenever it starts.
func ObserveNative(f heap.Value, observe func()) {
	fn := heap.ObjectFn(heap.ValueRawObject(f))
	info := fn.Info()
	code := nativeCodeOf(info.Native())
	if info.Native().Index() == nativeObserved.Index() {
		code = observer(heap.ValueRawObject(f))
	}
	observers.Set(f, executionContextOf(info.Realm()).NewFunction("", func(cx *ExecutionContext, this heap.Value, args []heap.Value) heap.Value {
		observe()
		return code(cx, this, args)
	}))
	fn.SetNative(heap.NewNative(nativeObserved.Index(), info.Native().FastIndex()))
}

// NewGoConstructor returns a function with the code f that can be called with new.
func NewGoConstructor(cx *ExecutionContext, name string, f NativeFunc) *heap.Object {
	o := heap.ValueRawObject(cx.NewFunction(name, f))
	heap.ObjectFn(o).SetConstructor(true)
	return o
}

// NewArrayAtMaxLength returns a new array without elements whose length is the largest array
// length.
func NewArrayAtMaxLength(cx *ExecutionContext) heap.Value {
	a := cx.NewArray(nil)
	heap.ObjectGrowLength(a, heap.MaxArrayIndex+1)
	return heap.RawObjectValue(a)
}

// ArrayLiteralStep evaluates an element of an array literal that builds the array a: the value v
// when kind is "element", a hole when kind is "hole", and a spread of v when kind is "spread". It
// returns the exception that the step throws and false, or true when it throws none.
func ArrayLiteralStep(cx *ExecutionContext, a heap.Value, kind string, v heap.Value) (heap.Value, bool) {
	ok := cx.protect(func() {
		switch kind {
		case "element":
			cx.arrayAppend(heap.ValueRawObject(a), v, heap.Undefined)
		case "hole":
			cx.arrayHole(heap.ValueRawObject(a))
		case "spread":
			cx.appendIterable(heap.ValueRawObject(a), v, -1)
		default:
			panic("engine: unknown array literal step " + kind)
		}
	})
	if !ok {
		return cx.thrown, false
	}
	return heap.Undefined, true
}

// ArraysPlain reports whether new arrays of cx meet what the shortcuts for arrays require of the
// prototypes and the constructor of arrays.
func ArraysPlain(cx *ExecutionContext) bool {
	a := cx.NewArray(nil)
	return heap.RealmArrayProtoPlain(cx.realmPart) && heap.ObjectHolesAreAbsent(a) && heap.RealmArrayCtorPlain(cx.realmPart, a) &&
		heap.RealmArrayIterationPlain(cx.realmPart, a) && heap.SpacePairDestructuringPlain(cx.space, cx.realmPart)
}

// The thresholds of the gate of the memo of concatenations.
const (
	MemoWindow = memoWindow
	MemoSkip   = memoSkip
)

// EvalCacheLen returns the number of entries in the realm's eval cache.
func EvalCacheLen(cx *ExecutionContext) int {
	return cx.realm.evals.cache.Len()
}

// FuncCacheLen returns the number of entries in the realm's dynamic function cache.
func FuncCacheLen(cx *ExecutionContext) int {
	return cx.realm.funcs.cache.Len()
}

// RegExpCacheLen returns the number of entries in the agent's compiled RegExp cache.
func RegExpCacheLen(cx *ExecutionContext) int {
	return cx.regExps.cache.Len()
}

// RegExpCacheBytes returns the total accounted byte size in the agent's compiled RegExp cache.
func RegExpCacheBytes(cx *ExecutionContext) int {
	return cx.regExps.cache.Bytes()
}

// MaxRegExpCacheBytes is the maximum byte budget of the compiled RegExp cache.
const MaxRegExpCacheBytes = maxRegExpCacheBytes

// PrivateOrderCap returns the capacity of the Order slice of a private-shaped object.
func PrivateOrderCap(v heap.Value) int {
	return heap.ObjectShape(heap.ValueRawObject(v)).OrderCap()
}

// SetBinaryInitializer registers the initializer for the binary built-ins of cx.
// The initializer must run without calling guest or host code.
func (cx *ExecutionContext) SetBinaryInitializer(init func(*ExecutionContext)) {
	cx.realm.initBinaryBuiltins = init
}

// ReserveBinaryGlobal reserves the position of a binary constructor on the global object.
func (cx *ExecutionContext) ReserveBinaryGlobal(name wtf8.String) {
	heap.RealmReserveGlobal(cx.realmPart, cx.Intern(name), heap.FamilyBinary)
}

func (cx *ExecutionContext) Prepend(a, b heap.Value) heap.Value {
	return cx.prependString(a, b)
}

// NewPlainObject returns a new empty object.
func (cx *ExecutionContext) NewPlainObject() heap.Value {
	return heap.RawObjectValue(cx.NewOrdinaryObject())
}

const (
	FrameRecorded   = frameRecorded
	FrameUndeclared = frameUndeclared
	PaceUndeclared  = paceUndeclared
)

// WaitForSyncSuspend waits until cx has entered suspend on a synchronous wait.
func WaitForSyncSuspend(cx *ExecutionContext) {
	for cx.mailbox.wake.Load() == nil {
		runtime.Gosched()
	}
}

// RunFinalizationCleanups runs pending finalization cleanups and dead-token removals on cx.
func RunFinalizationCleanups(cx *ExecutionContext) bool {
	return cx.runFinalizationCleanups()
}

// FinalizationRegistryStats returns internal table counts and peak sizes of r.
func FinalizationRegistryStats(r *FinalizationRegistry) (cells, tokens, tokenCleanups, peakCells, peakTokens int) {
	return len(r.cells), len(r.tokens), len(r.cleanups.tokens), r.peakCells, r.peakTokens
}

// FinalizationQueueDeadCap returns the backing capacity of cx's dead-cell queue.
func FinalizationQueueDeadCap(cx *ExecutionContext) int {
	if cx.finalization == nil {
		return 0
	}
	cx.finalization.mu.Lock()
	defer cx.finalization.mu.Unlock()
	return cap(cx.finalization.dead)
}

// FinalizationQueueActiveRegistries returns the number of active registries tracked on cx's queue.
func FinalizationQueueActiveRegistries(cx *ExecutionContext) int {
	if cx.finalization == nil {
		return 0
	}
	cx.finalization.mu.Lock()
	defer cx.finalization.mu.Unlock()
	return len(cx.finalization.registries)
}

// DiscardAgent discards cx's agent.
func DiscardAgent(cx *ExecutionContext) {
	cx.Discard()
}

// DrainFinalizationBurst returns the remaining capacity after draining n dead cells.
func DrainFinalizationBurst(n int) int {
	// An exact capacity leaves a suffix at the idle limit after half the burst.
	q := &finalizationQueue{
		dead: make([]deadCell, 0, n),
	}
	for i := range n {
		q.push(deadCell{
			id: uint64(i + 1),
		})
	}
	for {
		if _, ok := q.pop(); !ok {
			return cap(q.dead)
		}
	}
}

// PromisePending re-exports promisePending for external engine tests.
const PromisePending = promisePending

// SetModuleLoaderForTest installs a synchronous module loader on cx's agent.
func SetModuleLoaderForTest(cx *ExecutionContext, f func(cx *ExecutionContext, referrer *Module, file string, referrerContext *ExecutionContext, req ModuleRequest) (*Module, error)) {
	cx.SetHostLoadImportedModule(f)
}

// CheckModuleEvaluatedInvariants checks internal post-evaluation invariants on m.
// It returns a non-empty diagnostic message if any invariant is violated.
func CheckModuleEvaluatedInvariants(m *Module) string {
	if m.status == moduleEvaluating {
		return "module remained in moduleEvaluating status"
	}
	if m.status == moduleEvaluatingAsync {
		return "module remained in moduleEvaluatingAsync status after jobs drained"
	}
	if m.status == moduleEvaluated {
		if m.evalEnv != (jobEnvelope{}) {
			return "evaluated module has non-zero evalEnv"
		}
		if m.cycleAsync != nil || len(m.asyncDeps) != 0 {
			return "evaluated module retained async dependencies or cycle members"
		}
		if AsyncParentCount(m) != 0 {
			return "evaluated module has non-empty asyncParents"
		}
	}
	if m.status == moduleEvaluated && m.topLevelCapability != nil {
		state, _ := PromiseStateOf(heap.RawObjectValue(m.topLevelCapability.promise))
		if state == PromisePending {
			return "evaluated module has pending topLevelCapability"
		}
	}
	return ""
}

// IsModuleEvaluated reports whether m has reached moduleEvaluated status.
func IsModuleEvaluated(m *Module) bool {
	return m.status == moduleEvaluated
}

// ModuleCycleRoot returns the canonical SCC root of m, or nil if m has no SCC.
func ModuleCycleRoot(m *Module) *Module {
	return m.cycleRoot
}

// WeakModuleBodyAndFn returns weak pointers to m's top-level FuncProto and function object.
func WeakModuleBodyAndFn(m *Module) (weak.Pointer[heap.FuncProto], weak.Pointer[heap.Object]) {
	return weak.Make(m.body), weak.Make(m.fn)
}

func AsyncParentCount(m *Module) int {
	return m.asyncParents.order.Len()
}

func AsyncParentSweep(cx *ExecutionContext, strong, retired, remove int) (before, after int) {
	var l asyncParentList
	var m Module
	for range strong {
		l.push(&m)
	}
	for range retired {
		l.weaken(cx, l.push(&m))
	}
	before = l.sweepAt
	for range remove {
		l.remove(l.order.Back())
	}
	runtime.KeepAlive(&m)
	return before, l.sweepAt
}

func PromiseReactionStorage(p heap.Value) (int, int, weak.Pointer[pendingReaction]) {
	r := promiseOf(heap.ValueRawObject(p)).reactions
	var backing weak.Pointer[pendingReaction]
	if len(r) > 0 {
		backing = weak.Make(&r[0])
	}
	return len(r), cap(r), backing
}

// AddReaction attaches a native fulfillment/rejection callback to promise p.
func (cx *ExecutionContext) AddReaction(p *heap.Object, fn func(*ExecutionContext, heap.Value, bool)) {
	cx.addNativeReaction(p, fn)
}

// NewPromise creates a new intrinsic promise and its capability for tests.
func (cx *ExecutionContext) NewPromise() (heap.Value, *PromiseCapability) {
	c := cx.newIntrinsicCapability()
	return heap.RawObjectValue(c.promise), c
}

// AsyncWaitersStats returns internal sizing metrics of cx's asyncWaiters.
func AsyncWaitersStats(cx *ExecutionContext) (allLen, allPeak, timedLen, timedCap int, hasAllMap bool) {
	return len(cx.asyncWaiters.all), cx.asyncWaiters.allPeak, len(cx.asyncWaiters.timed), cap(cx.asyncWaiters.timed), cx.asyncWaiters.all != nil
}

// SetMaxStackSlots sets the value-stack slot ceiling for cx's agent.
func SetMaxStackSlots(cx *ExecutionContext, n int) {
	cx.maxStackSlots = n
}

// StackState returns the current length and stackHigh watermark of cx's value stack.
func StackState(cx *ExecutionContext) (stackLen, stackHigh int) {
	return len(cx.stack), cx.stackHigh
}

// FrameCaps returns the backing capacities of cx's JS frame and native call stacks.
func FrameCaps(cx *ExecutionContext) (framesCap, nativesCap int) {
	return cap(cx.frames), cap(cx.natives)
}

// Execution tier constants for differential testing.
const (
	ExecTierDefault = execTierDefault
	ExecTierQuiet   = execTierQuiet
	ExecTierSlow    = execTierSlow
)

// SetExecTier sets the interpreter dispatch tier of cx's agent.
func SetExecTier(cx *ExecutionContext, tier uint8) {
	cx.execTier = tier
}

// CheckConcatLengthSlow calls checkConcatLengthSlow on parts.
func CheckConcatLengthSlow(cx *ExecutionContext, parts []heap.Value) {
	cx.checkConcatLengthSlow(parts)
}

// FinalizationQueueRegistriesPeak returns the high-water mark of cx's finalizationQueue.registries.
func FinalizationQueueRegistriesPeak(cx *ExecutionContext) int {
	if cx.finalization == nil {
		return 0
	}
	cx.finalization.mu.Lock()
	defer cx.finalization.mu.Unlock()
	return cx.finalization.registriesPeak
}

// ParseScriptWithTrailingReturnUndef compiles src, appends an unreachable OpReturnUndef to the
// named nested function (re-running shortcut analysis and validation), and binds the script to cx.
func ParseScriptWithTrailingReturnUndef(cx *ExecutionContext, file string, src wtf8.String, fnName string) (*Script, error) {
	bc, err := compileScriptCode(nil, file, src)
	if err != nil {
		return nil, err
	}
	var walk func(f *bytecode.Func) bool
	walk = func(f *bytecode.Func) bool {
		if string(f.Name) == fnName {
			f.Code = append(f.Code, bytecode.Instr{
				Op: bytecode.OpReturnUndef,
			})
			f.AnalyzeShortcuts(nil)
			return true
		}
		return slices.ContainsFunc(f.Protos, walk)
	}
	if !walk(bc) {
		return nil, &SyntaxError{
			File:    file,
			Message: "function not found: " + fnName,
		}
	}
	if err := bc.Validate(); err != nil {
		return nil, err
	}
	return &Script{
		code: cx.linkShared(bc, &scriptOrModule{
			file:  file,
			realm: cx.realm,
		}),
	}, nil
}

// CheckCompiledCacheBudgetOversizedAndDelete exercises B-10: oversized entries must not evict
// existing cached entries, and deleteScript must subtract freed bytes from compiledCacheBudget.
func CheckCompiledCacheBudgetOversizedAndDelete(t *testing.T) {
	t.Helper()
	cx, _ := NewExecutionContext(nil)
	budget := &cx.compiledCaches
	var ec1, ec2 evalCache
	var fc funcCache
	scriptA := &scriptOrModule{file: "a.js"}
	scriptB := &scriptOrModule{file: "b.js"}
	smallProto := heap.NewFuncProto(nil, &bytecode.Func{Source: wtf8.String(strings.Repeat("x", 1024))}, nil)
	// Fill budget near maxAgentCompiledCacheBytes using ec1 and fc.
	ec1.add(cx, evalKey{src: "s1", script: scriptA}, smallProto)
	fc.add(cx, funcKey{params: "a", body: "return a", script: scriptA}, smallProto)
	beforeBytes := budget.bytes
	if beforeBytes <= 0 || ec1.cache.Len() != 1 || fc.cache.Len() != 1 {
		t.Fatalf("unexpected initial cache state: bytes=%d ec1=%d fc=%d", beforeBytes, ec1.cache.Len(), fc.cache.Len())
	}
	// Make budget look nearly full so b.reserve would evict ec1/fc if called for an oversized entry.
	budget.bytes = maxAgentCompiledCacheBytes - 100
	oversizedProto := heap.NewFuncProto(nil, &bytecode.Func{Source: wtf8.String(strings.Repeat("y", maxEvalCacheBytes+1024))}, nil)
	ec2.add(cx, evalKey{src: "big", script: scriptB}, oversizedProto)
	if ec1.cache.Len() != 1 || fc.cache.Len() != 1 {
		t.Errorf("oversized evalCache entry evicted other caches: ec1=%d fc=%d, want 1, 1", ec1.cache.Len(), fc.cache.Len())
	}
	fc.add(cx, funcKey{params: "", body: "big", script: scriptB}, oversizedProto)
	if ec1.cache.Len() != 1 || fc.cache.Len() != 1 {
		t.Errorf("oversized funcCache entry evicted other caches: ec1=%d fc=%d, want 1, 1", ec1.cache.Len(), fc.cache.Len())
	}

	// Reset budget.bytes to the true live bytes and verify deleteScript decrements budget.bytes.
	budget.bytes = beforeBytes
	ec1.deleteScript(budget, scriptA)
	fc.deleteScript(budget, scriptA)
	if budget.bytes != 0 {
		t.Errorf("budget.bytes after deleteScript = %d, want 0", budget.bytes)
	}
}

// CheckCompiledCacheBudgetNoDuplicates exercises F-12: repeated add + deleteScript + add cycles
// must not register duplicate weak.Pointers or inflate budget.bytes across sweeps and evictions.
func CheckCompiledCacheBudgetNoDuplicates(t *testing.T) {
	t.Helper()
	cx, _ := NewExecutionContext(nil)
	budget := &cx.compiledCaches
	var ec evalCache
	var fc funcCache
	script := &scriptOrModule{
		file: "dup.js",
	}
	proto := heap.NewFuncProto(nil, &bytecode.Func{
		Source: wtf8.String(strings.Repeat("x", 4096)),
	}, nil)

	for i := range 10 {
		ec.add(cx, evalKey{
			src:    wtf8.String(strings.Repeat("a", 16)),
			script: script,
		}, proto)
		fc.add(cx, funcKey{
			params: "a",
			body:   "return a",
			script: script,
		}, proto)
		if len(budget.evals) != 1 || len(budget.funcs) != 1 {
			t.Fatalf("cycle %d: len(evals)=%d len(funcs)=%d, want 1, 1", i, len(budget.evals), len(budget.funcs))
		}
		if i < 9 {
			ec.deleteScript(budget, script)
			fc.deleteScript(budget, script)
		}
	}

	wantBytes := ec.cache.Bytes() + fc.cache.Bytes()
	if budget.bytes != wantBytes {
		t.Errorf("budget.bytes before sweep = %d, want %d", budget.bytes, wantBytes)
	}

	// Trigger a sweep (without evicting) by reserving a size that exceeds maxAgentCompiledCacheBytes - budget.bytes
	// after temporarily inflating budget.bytes, then verify the sweep recomputes exact live bytes.
	budget.bytes = maxAgentCompiledCacheBytes
	if !budget.reserve(nil, 1) {
		t.Fatal("reserve(1) failed after sweep")
	}
	if budget.bytes != wantBytes {
		t.Errorf("budget.bytes after sweep = %d, want %d", budget.bytes, wantBytes)
	}
	if len(budget.evals) != 1 || len(budget.funcs) != 1 {
		t.Errorf("after sweep: len(evals)=%d len(funcs)=%d, want 1, 1", len(budget.evals), len(budget.funcs))
	}

	// Empty both caches, trigger sweep to drop them and clear tracked, then re-add and verify tracking resumes.
	ec.deleteScript(budget, script)
	fc.deleteScript(budget, script)
	budget.bytes = maxAgentCompiledCacheBytes
	if !budget.reserve(nil, 1) {
		t.Fatal("reserve(1) failed after emptying")
	}
	if budget.bytes != 0 || len(budget.evals) != 0 || len(budget.funcs) != 0 {
		t.Errorf("after empty sweep: bytes=%d evals=%d funcs=%d, want 0, 0, 0", budget.bytes, len(budget.evals), len(budget.funcs))
	}
	ec.add(cx, evalKey{
		src:    "readded",
		script: script,
	}, proto)
	fc.add(cx, funcKey{
		params: "b",
		body:   "return b",
		script: script,
	}, proto)
	if len(budget.evals) != 1 || len(budget.funcs) != 1 {
		t.Errorf("after re-add: len(evals)=%d len(funcs)=%d, want 1, 1", len(budget.evals), len(budget.funcs))
	}
}

// CheckCompiledCacheBudgetCompactsDeadEntries verifies that compiledCacheBudget compacts dead
// weak.Pointer entries across many short-lived caches even when deleteScript reduces bytes to 0.
func CheckCompiledCacheBudgetCompactsDeadEntries(t *testing.T) {
	t.Helper()
	cx, _ := NewExecutionContext(nil)
	budget := &cx.compiledCaches
	proto := heap.NewFuncProto(nil, &bytecode.Func{
		Source: "x",
	}, nil)
	for range 300 {
		var ec evalCache
		var fc funcCache
		script := &scriptOrModule{
			file: "short.js",
		}
		ec.add(cx, evalKey{
			src:    "1",
			script: script,
		}, proto)
		fc.add(cx, funcKey{
			params: "a",
			body:   "return a",
			script: script,
		}, proto)
		ec.deleteScript(budget, script)
		fc.deleteScript(budget, script)
	}
	if len(budget.evals) > 64 || len(budget.funcs) > 64 {
		t.Errorf("unbounded weak pointer accumulation: len(evals)=%d len(funcs)=%d, want <= 64", len(budget.evals), len(budget.funcs))
	}
}

// FunctionSourceTextLimited calls functionSourceTextLimited with an explicit byte limit for testing.
func FunctionSourceTextLimited(cx *ExecutionContext, f *heap.Object, limit int) wtf8.String {
	s, _ := functionSourceTextLimited(cx, f, limit)
	return s
}

func RealmPartOf(cx *ExecutionContext) *heap.RealmPart { return cx.realmPart }
func SpaceOf(cx *ExecutionContext) *heap.Space         { return cx.space }
func PollerOf(cx *ExecutionContext) *heap.Poller       { return &cx.space.Poller }

func InterruptCacheSweep(cx *ExecutionContext, cause error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = cx.RecoverInterrupt(r)
		}
	}()
	_, err = cx.enterNoJobs(func() heap.Value {
		cx.compiledCaches.evals = make([]weak.Pointer[evalCache], poll.Interval)
		cx.compiledCaches.epoch = ^heap.CurrentGCEpoch()
		cx.Interrupt(cause)
		return heap.Undefined
	})
	return err
}

func CompiledCacheBytes(cx *ExecutionContext) int {
	return cx.compiledCaches.bytes
}

func IndefiniteWaiterPeak(cx *ExecutionContext, block *heap.SharedDataBlock) int {
	if ws := cx.asyncWaiters.indefiniteByBlock[weak.Make(block)]; ws != nil {
		return ws.peak
	}
	return 0
}

func CombinatorCount(reject heap.Value) int {
	s := heap.ObjectExtState(reject.Object()).(*promiseResolvingState)
	n := len(s.combinators)
	if s.firstCombinator != (weak.Pointer[PromiseCapability]{}) {
		n++
	}
	return n
}

func CombinatorStorage(reject heap.Value) (int, weak.Pointer[weak.Pointer[PromiseCapability]]) {
	s := heap.ObjectExtState(reject.Object()).(*promiseResolvingState)
	return cap(s.combinators) - len(s.combinators), weak.Make(&s.combinators[0])
}

func DisposeStackStorage(dc *DisposeCapability) weak.Pointer[disposableResource] {
	return weak.Make(&dc.stack[0])
}

func RejectionStorage(cx *ExecutionContext) weak.Pointer[*heap.Object] {
	return weak.Make(&cx.rejections.promises[0])
}
