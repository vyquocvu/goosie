// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package bytecode defines the register-based instruction set that internal/compiler emits and
// internal/runtime/engine executes, along with function, module, exception handler, and
// liveness metadata.
//
// Key invariants:
//   - Each [Instr] is a fixed 16-byte word carrying an [Opcode], fusion hints ([Instr.FuseNext],
//     [Instr.FuseCompound]), per-instruction [InstrFlags] (such as [FlagStrict]), and three int32
//     operands (A, B, C). Instructions needing additional operands are followed by an [OpExtra] word.
//   - [Opcode.Operands] describes register reads, writes, and operand kinds as data for analysis,
//     disassembly, and validation.
//   - [TrimClear] computes the minimal register prefix that must be cleared on frame entry to
//     prevent observing stale registers from reused call windows.
//   - Static bytecode verification ([Func.Validate]) is exercised under the ekumavalidate build tag.
package bytecode

import (
	"math/big"
	"sort"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/srcpos"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

//go:generate go run gen.go

// Opcode is the operation of an instruction.
type Opcode uint16

// The comments of the opcodes give the meaning of the operands a, b and c, which
// [Opcode.Operands] describes as data, with these conventions:
//
//   - An operand is a register unless its comment says otherwise. An operand that may name no
//     register is -1 then.
//   - Consts[x] and Keys[x] are the elements of [Func.Consts] and [Func.Keys] at the index x.
//   - A site is an index into [Func.Keys] that also names an inline cache of its own.
//   - A global cache is an index of an inline cache of a global variable, which only its
//     instruction uses.
//   - A flag is 0 or 1.
//   - An instruction writes the value that it produces to a. A jump has its target in a, or in
//     c when it also produces a value. Some instructions also update registers that they read,
//     such as the variable of [OpPostInc] and the iterator of [OpIterNext].
//   - A property read takes the object and the key in b and c, and a property store takes the
//     object, the key and the value in a, b and c. A variable store takes the value in a.
//   - An instruction that behaves differently in strict code sets [FlagStrict] in [Instr.Flags].
//     [OpLoadThisSloppy] is a separate opcode for non-strict functions.
//   - An instruction whose operands do not fit in a, b and c is followed by an [OpExtra] with
//     the rest, written x.a and x.b.
//   - Some instructions work together with the next instruction. [OpResolveGlobal] and
//     [OpCopyPropToGlobal] may run a following [OpGetProp]. [OpGetPropChain] may run the
//     next named read and [OpGetMethod] may run the following [OpCall]. [OpIncGetIndex] and
//     [OpPostIncGetIndex] may run the following [OpGetIndex]. [OpMulAdd] may run the
//     following [OpAdd], [OpMulSub] may run the following [OpSub], and [OpGetPropAdd] may run
//     the following [OpAdd], [OpAddK], [OpInc]
//     or [OpDec] and its following [OpSetProp]. [OpIterNextPair]
//     may supply the value of the following [OpIterNext]. [OpRegExpArg] and [OpSpreadArgs]
//     prepare the call that follows them.
//
// The kinds of error that [OpThrowError] throws.
const (
	ThrowTypeError = iota
	ThrowReferenceError
)

// The values that [OpJumpNotSEqP], [OpJumpNotSNeP], [OpLoopSEqP] and [OpLoopSNeP] compare with.
const (
	PrimUndefined = iota
	PrimNull
	PrimFalse
	PrimTrue
)

// The flags of [OpDeclareGlobalVar] and [OpDeclareAnnexB].
const (
	// GlobalVarFunc declares a function.
	GlobalVarFunc = 1 << iota

	// GlobalVarDeletable declares a binding of eval code, which can be deleted.
	GlobalVarDeletable
)

// The kinds of top-level declaration that [OpCheckGlobalDecl] checks.
const (
	DeclVarName = iota // check a var or function name against global lexical declarations
	DeclVar
	DeclLexical
	DeclFunction
)

// The ways a generator is resumed, as [OpGenResumeMode] reports them.
const (
	ResumeNext = iota
	ResumeThrow
	ResumeReturn
)

// The prefixes that [OpSetFuncName] adds to a function name.
const (
	NamePrefixNone = iota
	NamePrefixGet  // "get "
	NamePrefixSet  // "set "
)

// The kinds of class element that [OpAddField] and [OpDecorateElement] add. [ElemStatic] may be
// combined with any of the others, and [ElemValue] with [ElemField].
const (
	ElemField = iota
	ElemMethod
	ElemGetter
	ElemSetter
	ElemStatic = 8
	// ElemValue makes c the initial value of the field instead of its initializer.
	ElemValue = 16
)

// Additional kinds of class element.
const (
	ElemAccessor = ElemSetter + 1 + iota
	ElemStaticBlock
)

// The hints of the resources that [OpUsing] adds.
const (
	DisposeSync = iota
	DisposeAsync
)

// The kinds of iterator that [OpGetIterator] gets.
const (
	IterSync     = iota // a sync iterator, or a plain array to be iterated by index
	IterAsync           // an async iterator
	IterSyncNext        // a sync iterator whose next method can be called directly
)

// InstrFlags are optional per-instruction hints set by the compiler.
type InstrFlags uint16

const (
	// FlagAccumulate allows an OpAdd with a == b to grow a BigInt owned by a in place.
	FlagAccumulate InstrFlags = 1 << iota

	// FlagDiscard says that the destination register a is never read after the instruction
	// (or its fused sequence): on OpCall, OpCallUndef, and OpCallCall with a == b, the call
	// result is unused; on OpPostIncGetIndex and FuseCompound OpPostInc, the pre-increment
	// value in a is consumed only by the fused indexing operation and need not be written
	// when the fused fast path runs; on OpGetIndex, the loaded element in a is consumed only
	// by the immediately following fused OpAdd, OpBitAndK, or OpShrK; on OpShlK and OpShrK,
	// the shifted value in a is consumed only by the immediately following fused OpAdd.
	FlagDiscard

	// FlagUnrollIncGetIndex allows an OpIncGetIndex with FuseCompound set to run two
	// immediately following OpIncGetIndex + OpGetIndex + OpAdd triples on the same array
	// in one unrolled fast path.
	FlagUnrollIncGetIndex

	// FlagStrict selects strict-mode semantics on opcodes where [Opcode.SupportsStrict] is true.
	FlagStrict

	// FlagFuseNext allows the interpreter to consume the next instruction as part of this one.
	FlagFuseNext

	// FlagFuseCompound allows the interpreter to fuse a 3-instruction sequence starting here.
	FlagFuseCompound
)

// Instr is one instruction.
type Instr struct {
	Op Opcode

	// Flags holds optional per-instruction hints and fusion flags.
	Flags   InstrFlags
	A, B, C int32
}

// FuseNext reports whether FlagFuseNext is set on i.
func (i Instr) FuseNext() bool {
	return i.Flags&FlagFuseNext != 0
}

// FuseCompound reports whether FlagFuseCompound is set on i.
func (i Instr) FuseCompound() bool {
	return i.Flags&FlagFuseCompound != 0
}

// Accumulate reports whether FlagAccumulate is set on i.
func (i Instr) Accumulate() bool {
	return i.Flags&FlagAccumulate != 0
}

// Discard reports whether FlagDiscard is set on i.
func (i Instr) Discard() bool {
	return i.Flags&FlagDiscard != 0
}

// Strict reports whether FlagStrict is set on i.
func (i Instr) Strict() bool {
	return i.Flags&FlagStrict != 0
}

// Handler is a region of code whose exceptions are caught.
type Handler struct {
	Start, End int32
	Target     int32

	// Reg receives the thrown value.
	Reg int32

	// Finally is set for a handler that also intercepts a generator being closed.
	Finally bool

	// Scopes is the number of dynamic scopes that are open at the target.
	Scopes int32
}

// UpvalDesc says where a closure finds a variable of an enclosing function.
type UpvalDesc struct {
	Index int32

	// Local says whether [UpvalDesc.Index] is a register of the enclosing function or one of its
	// upvalues.
	Local bool

	// ByValue says that the register [UpvalDesc.Index] of the enclosing function holds the
	// final value of the variable whenever the closure is created, so that the closure can keep
	// a copy instead of sharing the variable. It is only set with [UpvalDesc.Local].
	ByValue bool
}

// Pos says that the instructions from [Pos.PC] on belong to the source position at the byte offset
// [Pos.Offset] of the text of [Func.Lines].
type Pos struct {
	PC     int32
	Offset int32
}

// ConstKind is the type of a constant.
type ConstKind uint8

const (
	ConstUndefined ConstKind = iota
	ConstNull
	ConstFalse
	ConstTrue
	ConstNumber
	ConstString
	ConstBigInt
)

// Const is a constant of a function. A string is in [Const.Str], and the magnitude of a
// BigInt is in [Const.Bytes], which [BigIntConst] and [Const.BigInt] convert. The kinds before
// [ConstNumber] have no other fields.
type Const struct {
	Kind  ConstKind
	Num   float64
	Str   wtf8.String
	Bytes []byte
}

// BigIntConst returns the constant of the BigInt x, which is not negative.
func BigIntConst(x *big.Int) Const {
	return Const{
		Kind:  ConstBigInt,
		Bytes: x.Bytes(),
	}
}

// BigInt returns the value of c, a constant of [BigIntConst]. The result is a new integer.
func (c Const) BigInt() *big.Int {
	return new(big.Int).SetBytes(c.Bytes)
}

// Template is the site of a tagged template. A cooked string is absent where [Template.HasCooked]
// is false.
type Template struct {
	Cooked    []wtf8.String
	HasCooked []bool
	Raw       []wtf8.String
}

// RegExp is a regular expression literal.
type RegExp struct {
	Pattern wtf8.String
	Flags   wtf8.String
}

// Func is the compiled code of a function.
type Func struct {
	Name wtf8.String
	File string

	// Source is the text of the function.
	Source wtf8.String

	// SourceBackingLen is the byte length of the backing source buffer when Source may slice a
	// larger parent source.
	SourceBackingLen int

	Code     []Instr
	Consts   []Const
	Handlers []Handler
	Upvals   []UpvalDesc
	Protos   []*Func

	// Keys are the property names and variable names that instructions refer to.
	Keys []wtf8.String

	// NumCaches is the number of inline caches that the instructions refer to.
	NumCaches int

	// NumGlobalCaches is the number of inline caches of global variables that the
	// instructions refer to.
	NumGlobalCaches int

	Templates  []Template
	ObjectLits [][]int32

	RegExps []RegExp

	// EvalScopes describe the call sites of direct evals, which [OpCallEval] and its spread and tail-call forms refer to.
	EvalScopes []EvalScope

	// Positions maps instructions to source positions, ordered by PC.
	Positions []Pos

	// Lines converts the offsets of [Func.Positions] into lines and columns. It may be nil when
	// there are no positions.
	Lines *srcpos.Table

	// Length is the value of the length property of the function.
	Length int

	// NumParams is the number of leading registers that receive arguments.
	NumParams int

	// ShadowedParams marks, by index, the parameters whose name a later parameter repeats.
	// It is nil when no name repeats.
	ShadowedParams []bool

	// ClearFrom is the first register from [Func.NumParams] on that a new frame must clear.
	ClearFrom int

	// NumClear is the number of leading registers that must not hold stale values when the function starts.
	NumClear int
	NumRegs  int

	// Shortcuts holds static index-based shortcut descriptors, or nil when none apply.
	Shortcuts *FuncShortcuts

	Strict      bool
	IsArrow     bool
	IsEval      bool
	IsGenerator bool
	IsAsync     bool
	IsMethod    bool

	// IsScript says whether the code is the top level of a script.
	IsScript bool

	// IsConstructor says whether closures of the function can be called with new.
	IsConstructor      bool
	IsClassConstructor bool
	IsDerived          bool

	// NeedsExtra is set when the function reads the arguments beyond its parameters.
	NeedsExtra bool
}

// LegacyCallerArguments reports whether functions have own caller and arguments properties.
func (f *Func) LegacyCallerArguments() bool {
	return !f.Strict && !f.IsArrow && !f.IsMethod && !f.IsGenerator && !f.IsAsync && !f.IsClassConstructor
}

// EvalScope is what eval code sees at the call site of a direct eval.
type EvalScope struct {
	// Strict says whether the calling code is strict.
	Strict bool

	// The constructs that the calling context allows in eval code.
	NewTarget     bool
	SuperProperty bool
	SuperCall     bool
	InFieldInit   bool

	// Vars are the variables visible at the call, one for each name, sorted by name.
	Vars []EvalVar

	// Depth is the number of dynamic scopes open at the call.
	Depth int32

	// LazyArguments says whether the variable arguments, when it is a register of the calling
	// function, holds the TDZ marker until a direct eval that refers to it creates the mapped
	// arguments object of the calling function.
	LazyArguments bool

	// VarDepth says which of the dynamic scopes, counted from the innermost one starting at 1,
	// is the scope of [OpEvalScope] that the var declarations of non-strict eval code go to.
	// It is 0 when they go to the global object.
	VarDepth int32
}

// EvalVarKind is the kind of a variable that eval code sees.
type EvalVarKind uint8

const (
	EvalVarVar EvalVarKind = iota
	EvalVarLet
	EvalVarConst
	EvalVarClass
	EvalVarImport

	// EvalVarFuncName is the name of a named function expression inside that function.
	EvalVarFuncName

	// EvalVarPseudo is a value that the engine provides, such as this, or a private name.
	EvalVarPseudo
)

// EvalVar is a variable that eval code sees.
type EvalVar struct {
	Name string

	// Local and [EvalVar.Index] say where the variable is, as in [UpvalDesc].
	Index int32

	// VarLocal, [EvalVar.VarIndex], and [EvalVar.VarCheck] locate the binding in the
	// variable environment when InVarEnv is set. They differ from Local, Index, and Check
	// when a catch parameter shadows a binding of the variable environment.
	VarIndex int32

	// Depth is the number of dynamic scopes that a reference searches before the variable.
	Depth int32

	Kind EvalVarKind

	// InVarEnv says whether this binding belongs to the variable environment of non-strict eval.
	InVarEnv bool

	// BlocksVar says whether a lexical declaration between the call and its variable
	// environment forbids var declarations of this name, even if a catch parameter hides it.
	BlocksVar bool

	// Check says whether a read can find the variable uninitialized.
	Check bool

	Local    bool
	VarLocal bool
	VarCheck bool
}

// Position returns the 1-based source line and column of the instruction at pc,
// or zeros when it has none, calling a non-nil poller periodically during long scans.
func (f *Func) Position(poller poll.Poller, pc int) (line, column int) {
	offset := f.SourceOffset(pc)
	if offset < 0 {
		return 0, 0
	}
	return f.Lines.Position(poller, offset)
}

// SourceOffset returns the byte offset in the source for the instruction at pc, or -1 if unknown.
func (f *Func) SourceOffset(pc int) int32 {
	i := sort.Search(len(f.Positions), func(i int) bool {
		return int(f.Positions[i].PC) > pc
	}) - 1
	if i < 0 {
		return -1
	}
	return f.Positions[i].Offset
}

// Module describes what a module imports and exports, and the bindings of its top level.
//
// The compiled code of a module is a function that reaches every binding of the top level as an
// upvalue: an [UpvalDesc] of the module function with Local set refers to [Module.Bindings] by
// index.
type Module struct {
	// Requests are the [[RequestedModules]], in source order without duplicates.
	Requests []ModuleRequest

	// Bindings are the bindings of the top level, including the imported ones.
	Bindings []ModuleBinding

	// Imports are the import entries, except those of namespace and source-phase imports.
	Imports []ImportEntry

	// LocalExports, [Module.IndirectExports] and [Module.StarExports] are the export entries.
	LocalExports    []LocalExport
	IndirectExports []IndirectExport
	StarExports     []int32

	// Funcs are the function declarations of the top level, which are instantiated before the
	// module is evaluated.
	Funcs []ModuleFunc

	// HasTLA says whether the top level contains await.
	HasTLA bool
}

// ModuleRequest is a ModuleRequest Record. [ModuleRequest.Attributes] are sorted by key.
type ModuleRequest struct {
	Specifier  wtf8.String
	Attributes []ImportAttribute
	Phase      Phase
}

// Phase is the phase of an import.
type Phase uint8

const (
	PhaseEvaluation Phase = iota
	PhaseDefer
	PhaseSource
)

// ImportAttribute is an ImportAttribute Record.
type ImportAttribute struct {
	Key   wtf8.String
	Value wtf8.String
}

// ModuleBindingKind is the kind of a binding of the top level of a module.
type ModuleBindingKind uint8

const (
	// ModuleVar is a var declaration, initialized to undefined before evaluation.
	ModuleVar ModuleBindingKind = iota

	// ModuleLexical is a let, const, class or using declaration, or the default export of an
	// expression, which is uninitialized until its declaration is evaluated.
	ModuleLexical

	// ModuleFunction is a function declaration.
	ModuleFunction

	// ModuleImport is a binding of the binding that another module exports.
	ModuleImport

	// ModuleNamespace is a namespace import, initialized to the namespace object of Request.
	ModuleNamespace

	// ModuleDeferredNamespace is a deferred namespace import, initialized to the deferred
	// namespace object of Request.
	ModuleDeferredNamespace

	// ModuleSource is a source phase import, initialized to the module source of Request.
	ModuleSource
)

// ModuleBinding is a binding of the top level of a module.
type ModuleBinding struct {
	Name string
	Kind ModuleBindingKind

	// Request indexes [Module.Requests] for [ModuleNamespace], [ModuleDeferredNamespace] and
	// [ModuleSource].
	Request int32
}

// ImportEntry is an ImportEntry Record of a named or default import, which binds Bindings[Binding].
type ImportEntry struct {
	Request    int32
	ImportName string
	Binding    int32
}

// LocalExport exports Bindings[Binding] as [LocalExport.Name].
type LocalExport struct {
	Name    string
	Binding int32
}

// IndirectExport exports as [IndirectExport.Name] the export [IndirectExport.ImportName] of
// Requests[Request], its namespace object when [IndirectExport.All] is set, its deferred
// namespace object when [IndirectExport.DeferAll] is set, or its module source when
// [IndirectExport.Source] is set.
type IndirectExport struct {
	Name       string
	ImportName string
	Request    int32
	All        bool
	DeferAll   bool
	Source     bool
}

// MaxInlineObjectValues is the maximum number of inline property values an object allocation can hold.
const MaxInlineObjectValues = 16

// ModuleFunc says that the closure of Protos[Proto] of the module function initializes Bindings[Binding].
type ModuleFunc struct {
	Proto   int32
	Binding int32
}
