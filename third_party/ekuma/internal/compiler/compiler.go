// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package compiler translates an ECMAScript syntax tree from internal/ast into [bytecode.Func]
// and [bytecode.Module] units for scripts, modules, eval code, and function bodies.
//
// Key invariants:
//   - Compilation resolves lexical and var scopes, captures upvalues, lowers destructuring,
//     classes, generators, async functions, and explicit resource management, and emits inline
//     cache sites and pair/triple fusion hints.
//   - Before returning a compiled function, the compiler runs [bytecode.TrimClear] so frame entry
//     clears only registers that may be read before being defined.
//   - Long compilation passes accept a [poll.Poller] for cooperative cancellation.
//   - Compilation produces immutable bytecode that can be bound and reused across agents.
package compiler

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/hajimehoshi/ekuma/internal/ast"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/srcpos"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Error is a construct that the compiler cannot translate.
type Error struct {
	// Offset is the byte offset of the construct in the source.
	Offset int

	// Line is the 1-based line of the construct.
	Line int

	// Column is the 1-based column of the construct, counted in code points.
	Column int

	Message string
}

func (e *Error) Error() string {
	if e.Column > 0 {
		return fmt.Sprintf("line %d:%d: %s", e.Line, e.Column, e.Message)
	}
	return fmt.Sprintf("line %d: %s", e.Line, e.Message)
}

type bindKind uint8

const (
	bindVar bindKind = iota
	bindLet
	bindConst
	bindClass
	bindImport

	// bindFuncName is the name of a named function expression inside that function.
	bindFuncName

	// bindPseudo is a value that the engine provides, such as this.
	bindPseudo
)

// binding is a variable of the function being compiled.
type binding struct {
	name string
	reg  int32
	kind bindKind
	id   BindingID

	// sym is the symbol of name, and scope is the scope that declares the binding. Both are nil
	// for a binding that stands for a variable of the call site of eval code.
	sym   *symbol
	scope *scope

	// shadowed is the binding of the same name that this one hides, while scope is open.
	shadowed *binding

	// capFn is the innermost function being compiled that has an upvalue for the binding, and
	// capIndex is the index of that upvalue.
	capFn    *fn
	capIndex int32

	// tdz is set while the binding may be read before its declaration was evaluated.
	tdz bool

	// alwaysCheck is set for a binding whose declaration can be skipped by a jump.
	alwaysCheck bool

	// unset is set while tdz is set and the register does not hold the TDZ marker,
	// so that every access of the binding is known to throw.
	unset bool

	// catch marks a simple parameter of a catch clause.
	catch bool

	// initialized is set once the code compiled from then on always runs after the binding
	// got its first value.
	initialized bool

	// stringInit is set when the binding is initialized or assigned a string-valued expression.
	// nonStringWrite is set when a write to the binding is certainly not a string.
	// stringAppended is set when an append or prepend to the binding has a string-valued operand.
	stringInit     bool
	nonStringWrite bool
	stringAppended bool

	// appended is set once exclusive string growth to the binding was compiled.
	appended bool

	// loopSealed is set while a loop that has no appends to the binding is compiled, after an
	// OpSeal of its register before the loop.
	loopSealed bool
}

// symbol is a variable name of the program being compiled.
type symbol struct {
	name string

	// top is the innermost binding of the name among the open scopes, or nil.
	top *binding
}

// scope is a block scope.
type scope struct {
	fn     *fn
	parent *scope

	// binds are the bindings that the scope declares, in declaration order.
	binds  []*binding
	inline [4]*binding

	// firstReg is the first register of the scope's own variables.
	firstReg int32

	// captured is set when a closure refers to a variable of the scope or a direct eval is
	// in it.
	captured bool

	// withs is the number of with statements that the scope is nested in, within the function.
	withs int

	// dispose is the register of the dispose capability of the using declarations of the scope,
	// when hasDispose is set.
	dispose    int32
	hasDispose bool

	// used is set once a using declaration of the scope was compiled.
	used bool

	// sortedBindsCache caches binds sorted by name until binds is mutated.
	sortedBindsCache []*binding

	// evalSiteIdx caches the EvalScopes index for sibling direct eval calls in this scope.
	evalSiteIdx      int32
	evalSiteWith     int
	evalSiteLevel    int
	evalSiteBindsLen int
	evalSiteStrict   bool
	evalSiteValid    bool
}

type refKind uint8

const (
	refLocal refKind = iota
	refUpval
	refGlobal
)

// ref is a resolved variable reference.
type ref struct {
	kind refKind
	b    *binding

	// index is the upvalue index for refUpval.
	index int32

	// byValue reports whether this refUpval captures an already-final value by copy.
	byValue bool
}

type ctlKind uint8

const (
	// ctlLoop is a loop or another statement that break or continue can target.
	ctlLoop ctlKind = iota

	// ctlFinally is a try statement with a finally block, while its try or catch block is compiled.
	ctlFinally

	// ctlScope is a block scope that has variables.
	ctlScope

	// ctlWith is a with statement.
	ctlWith

	// ctlFinalizer is the finally block of a try statement in code that has a completion value.
	ctlFinalizer

	// ctlArrayPattern holds a destructuring iterator while its elements are evaluated.
	ctlArrayPattern
)

type exitKind uint8

const (
	exitBreak exitKind = iota
	exitContinue
	exitReturn
)

type pendingExitKey struct {
	kind   exitKind
	target *ctl
}

// pendingExit continues a jump or return after a finally block or iterator close.
type pendingExit struct {
	kind   exitKind
	target *ctl
	// For a for-of loop, jumps lists the instructions that branch to the close.
	jumps []int
}

// ctl is an entry of the stack of constructs that a jump can target or has to unwind.
type ctl struct {
	kind ctlKind

	labels    []string
	isLoop    bool
	isSwitch  bool
	hasIter   bool
	asyncIter bool
	breaks    []int
	continues []int

	// For ctlFinally: the registers of the completion and the jumps to the finally block.
	kindReg  int32
	valueReg int32
	toFinal  []int

	// Exits that leave a finally region or a for-of loop.
	pending    []pendingExit
	pendingIdx map[pendingExitKey]int

	// For ctlFinally: the scope whose using declarations it disposes, or nil for a try statement.
	disposes *scope

	// For ctlScope: the first register of the scope.
	// For ctlArrayPattern or ctlLoop with hasIter: the register holding the iterator.
	// The loop's valueReg holds temporary step results and return values carried out of it.
	// For ctlFinalizer: the register of the completion value of the finally block, and
	// valueReg is the register of the completion value of the code around the try statement.
	reg int32
}

// fn is the state of the function being compiled.
type fn struct {
	c      *compiler
	parent *fn
	f      *bytecode.Func
	node   *ast.Function

	scope *scope

	// varScope is the scope of the var and function declarations of the function or script.
	varScope *scope

	// depth is the number of functions around f.
	depth int

	// top is the first register that is not in use.
	top int32

	// firstEmptyObject is the instruction index plus one of the first object literal with no slot hint.
	firstEmptyObject int32

	upvals []*binding

	// upvalSaves holds, for every binding in upvals, its capFn and capIndex before f captured it.
	upvalSaves []capture

	// copyCands are the variables of f that closures capture as shared upvalues because the
	// variables were not known to hold their final values where the closures were compiled.
	copyCands []copyCandidate

	// numConsts and strConsts map the bits of the number constants and the strings of the string
	// constants to their indices. bigConsts does so for the magnitudes of the BigInt constants.
	// plainKeys holds non-caching key names (OperandKey), kept separate from inline-cache sites
	// in f.Keys during compilation and appended after sites in finish.
	numConsts     map[uint64]int32
	strConsts     map[wtf8.String]int32
	bigConsts     map[string]int32
	keys          map[wtf8.String]int32
	plainKeys     []wtf8.String
	control       []*ctl
	withDepth     int
	hoistedUpvals map[string]int32

	// Until a function has more than maxScanned plain keys, plainKeys is scanned linearly and
	// keys is empty. keysMapped is set once keys holds them all. The constants and their maps
	// go the same way.
	keysMapped       bool
	scannedConsts    [maxScanned]int32
	numScannedConsts int
	constsMapped     bool

	// outerWiths is the number of with statements and dynamic scopes of eval code around f,
	// outside its own code, which stays the same while f is compiled.
	outerWiths int

	// mutated holds the parameters that an arguments object can change.
	mutated map[string]bool

	// mapsPeak is the largest number of entries that one of the maps of this state held when a
	// function compiled with it finished.
	mapsPeak int

	isScript bool

	// module is set for the function of a module, whose top-level bindings are upvalues.
	module bool

	// completion is the register of the completion value of a script, or -1.
	completion int32

	// forwardedArgs holds the arguments object once a forwarding call or a read needs it.
	// Its register starts out undefined.
	forwardedArgs *binding

	// argsAlias is the variable whose declaration initializes it with the arguments that f
	// forwards, and whose reads read them through forwardedArgs, or nil. Its own register is
	// never written.
	argsAlias *binding

	// chains holds, for every optional chain being compiled, the jumps of its short circuits.
	chains [][]int

	// classDepth is the number of class bodies around the code being compiled, within the function.
	classDepth int

	// lazyArgs is the arguments binding when it holds the TDZ marker until a direct eval
	// creates the mapped arguments object.
	lazyArgs *binding

	// anyMutated is set when a direct eval can assign to any variable of the function.
	anyMutated bool

	// evalLevel is the withDepth at which the scope of OpEvalScope that the direct evals of
	// the code being compiled declare their variables in was pushed, or 0 when there is none.
	evalLevel int

	// eval describes the call site of the eval code being compiled, which is the outermost
	// function, and is nil otherwise.
	eval *evalOuter

	// annexBRegs holds, for every block-level function that the top-level code hoists to a
	// global variable only when it can be declared, the register that records whether it was.
	annexBRegs map[string]int32

	// catchDepth is the number of try blocks with a catch clause around the code being compiled.
	catchDepth int

	// tails are the calls in tail position of the expression being compiled.
	tails []ast.Expr

	// appendRegs holds the registers of the bindings that have appended set, and appendBindings
	// the bindings.
	appendRegs     []int32
	appendBindings []*binding
	accumRegs      []int32

	// loopSeals holds the bindings that loops being compiled set loopSealed of.
	loopSeals []*binding
	loopScan  loopScan

	// nonParamDecls indexes non-parameter declarations of f.node.Scope.Decls when there are many.
	nonParamDecls map[string]bool
}

type compiler struct {
	prog *ast.Program
	file string

	// conservativeAssignments compiles assignment tests with separate operand and destination registers.
	conservativeAssignments bool

	// disableOpts disables optional optimization passes and peephole promotions for differential tests.
	disableOpts bool

	// lines converts the offsets of prog into lines and columns, for the compiled code and for
	// errors.
	lines *srcpos.Table

	// AST strings still refer to the input when the root table owns a copy.
	detachedSource bool

	// sourceBudget bounds copying of overlapping source windows.
	sourceBudget int

	// A binding can appear in many eval scopes across detached functions.
	detachedEvalNames map[string]string

	// isExpression holds the named function expressions, whose names are bound inside them.
	isExpression map[*ast.Function]bool

	// fieldNames holds the names that the anonymous functions of class field initializers get.
	fieldNames map[*ast.Function]wtf8.String

	// fieldKeys holds the variables of the property keys whose names the anonymous functions
	// of class field initializers get, when the names are known only at run time.
	fieldKeys map[*ast.Function]string

	// dynamic is the function of a program from parser.ParseFunction, whose name is not bound inside it.
	dynamic *ast.Function

	scratch  *scratch
	resolved *scopeTable

	// evalCode is set while eval code is compiled, whose free names can be variables of
	// the call site.
	evalCode bool

	// lastSym is the most recent result of symbol.
	lastSym *symbol

	// topLexicals indexes top-level lexical declarations in programs with many declarations.
	topLexicals map[string]bool

	// poll, when not nil, is called every pollNodes nodes, and may stop the compilation by
	// panicking. nodes counts the nodes toward the next call.
	poll  poll.Poller
	nodes int
}

// pollNodes is the number of statements and expressions between two calls of the poll function
// of a compilation.
const pollNodes = 1 << 14

// step counts a statement or an expression toward the next call of the poll function.
func (c *compiler) step() {
	c.nodes++
	if c.nodes >= pollNodes {
		c.stepSlow()
	}
}

//go:noinline
func (c *compiler) stepSlow() {
	c.nodes = 0
	if c.poll != nil {
		c.poll.Poll()
	}
}

// scratch is the storage that compilations reuse.
type scratch struct {
	// The free buffers that the functions being compiled build their code, positions, keys
	// and constants in. A finished function gets copies of exactly the used length.
	codeBufs  [][]bytecode.Instr
	posBufs   [][]bytecode.Pos
	keyBufs   [][]wtf8.String
	constBufs [][]bytecode.Const

	// candBufs are the free buffers of [fn.copyCands].
	candBufs [][]copyCandidate

	// fns are the states of finished functions, with their maps emptied.
	fns []*fn

	// syms maps the names of the compilation to their symbols, which come from symChunks.
	// symsUsed is the number of symbols handed out, and symsPeak the most entries that syms
	// held when a compilation ended.
	syms      map[string]*symbol
	symChunks []*[chunkSize]symbol
	symsUsed  int
	symsPeak  int

	// bindChunks hold the bindings of the compilation, of which bindsUsed are handed out.
	bindChunks []*[chunkSize]binding
	bindsUsed  int

	copies   copyScratch
	resolved scopeTable
}

// Limits of what is kept for later compilations, so that compiling a large program does not keep
// its memory alive. A buffer limit counts the elements of all the buffers of its kind together.
const (
	maxFreeFns       = 16
	maxFreeMapLen    = 1024
	maxSparseMapLen  = 256
	maxFreeCode      = 1 << 15
	maxFreePositions = 1 << 15
	maxFreeKeys      = 1 << 14
	maxFreeConsts    = 1 << 12
	maxFreeCands     = 1 << 12
	maxFreeChunks    = 4
	maxFreeFnSlice   = 256
)

// chunkSize is the number of symbols or bindings that one allocation holds.
const chunkSize = 256

// scratchPool holds scratch sets for reuse across compilations.
var scratchPool sync.Pool

// getScratch returns a scratch set that no other compilation uses.
func getScratch() *scratch {
	if s, ok := scratchPool.Get().(*scratch); ok {
		return s
	}
	return &scratch{}
}

// putScratch gives back the scratch set s for reuse.
func putScratch(s *scratch) {
	s.trim()
	scratchPool.Put(s)
}

// capture is the upvalue of a binding in the innermost function that has one.
type capture struct {
	fn    *fn
	index int32
}

// symbol returns the symbol of name.
func (c *compiler) symbol(name string) *symbol {
	if s := c.lastSym; s != nil && s.name == name {
		return s
	}
	sc := c.scratch
	s, ok := sc.syms[name]
	if !ok {
		i := sc.symsUsed
		if i/chunkSize == len(sc.symChunks) {
			sc.symChunks = append(sc.symChunks, new([chunkSize]symbol))
		}
		s = &sc.symChunks[i/chunkSize][i%chunkSize]
		s.name = name
		sc.symsUsed++
		if sc.syms == nil {
			sc.syms = map[string]*symbol{}
		}
		sc.syms[name] = s
	}
	// The symbol knows its name, so the cache is a single pointer.
	c.lastSym = s
	return s
}

// newBinding returns a zero binding that lives until the compilation ends.
func (c *compiler) newBinding() *binding {
	sc := c.scratch
	i := sc.bindsUsed
	if i/chunkSize == len(sc.bindChunks) {
		sc.bindChunks = append(sc.bindChunks, new([chunkSize]binding))
	}
	b := &sc.bindChunks[i/chunkSize][i%chunkSize]
	sc.bindsUsed++
	return b
}

// trimChunks zeroes the first n elements of chunks, and drops the chunks beyond maxFreeChunks.
func trimChunks[T any](chunks []*[chunkSize]T, n int) []*[chunkSize]T {
	for _, ch := range chunks[:min(len(chunks), maxFreeChunks)] {
		if n <= 0 {
			break
		}
		clear(ch[:min(n, len(ch))])
		n -= len(ch)
	}
	if len(chunks) > maxFreeChunks {
		clear(chunks[maxFreeChunks:])
		chunks = chunks[:maxFreeChunks]
	}
	return chunks
}

// trim empties s for reuse and drops what it holds beyond the limits.
func (s *scratch) trim() {
	if n := len(s.syms); keepMaps(n, s.symsPeak) {
		clear(s.syms)
		s.symsPeak = max(s.symsPeak, n)
	} else {
		s.syms = nil
		s.symsPeak = 0
	}
	s.symChunks = trimChunks(s.symChunks, s.symsUsed)
	s.bindChunks = trimChunks(s.bindChunks, s.bindsUsed)
	s.copies.trim()
	rt := &s.resolved
	rn := max(len(rt.refs), len(rt.decls), len(rt.fnNames), len(rt.active))
	if keepMaps(rn, rt.refsPeak) {
		clear(rt.refs)
		clear(rt.decls)
		clear(rt.fnNames)
		clear(rt.active)
		rt.refsPeak = max(rt.refsPeak, rn)
	} else {
		rt.refs = nil
		rt.decls = nil
		rt.fnNames = nil
		rt.active = nil
		rt.refsPeak = 0
	}
	if cap(rt.bindings) > maxFreeCands {
		rt.bindings = nil
	} else {
		clear(rt.bindings)
		rt.bindings = rt.bindings[:0]
	}
	if cap(rt.links) > maxFreeCands {
		rt.links = nil
	} else {
		clear(rt.links)
		rt.links = rt.links[:0]
	}
	if cap(rt.scopes) > maxFreeCands {
		rt.scopes = nil
	} else {
		rt.scopes = rt.scopes[:0]
	}
	s.symsUsed = 0
	s.bindsUsed = 0
	s.codeBufs = trimBufs(s.codeBufs, maxFreeCode)
	s.posBufs = trimBufs(s.posBufs, maxFreePositions)
	s.keyBufs = trimBufs(s.keyBufs, maxFreeKeys)
	s.constBufs = trimBufs(s.constBufs, maxFreeConsts)
	s.candBufs = trimBufs(s.candBufs, maxFreeCands)
	if len(s.fns) > maxFreeFns {
		clear(s.fns[maxFreeFns:])
		s.fns = s.fns[:maxFreeFns]
	}
}

// trimBufs drops buffers from bufs so that their capacities add up to at most limit.
func trimBufs[T any](bufs [][]T, limit int) [][]T {
	kept := bufs[:0]
	var total int
	for _, b := range bufs {
		if total+cap(b) > limit {
			continue
		}
		total += cap(b)
		kept = append(kept, b)
	}
	clear(bufs[len(kept):])
	return kept
}

// keepMaps reports whether maps are kept for reuse when the fullest of them holds n entries and
// once held peak.
func keepMaps(n, peak int) bool {
	// A cleared map keeps its capacity. Clearing it takes time in proportion to that capacity,
	// unless it is empty.
	return n <= maxFreeMapLen && peak <= max(4*n, maxSparseMapLen)
}

// takeBuf removes a scratch buffer from bufs and returns it empty, or returns nil when bufs has none.
func takeBuf[T any](bufs *[][]T) []T {
	n := len(*bufs)
	if n == 0 {
		return nil
	}
	b := (*bufs)[n-1]
	(*bufs)[n-1] = nil
	*bufs = (*bufs)[:n-1]
	return b
}

// releaseBuf returns a copy of work with no spare capacity, or nil when work is empty, and
// puts work back into bufs for reuse.
func releaseBuf[T any](poller poll.Poller, bufs *[][]T, work []T) []T {
	if cap(work) == 0 {
		return nil
	}
	var out []T
	if len(work) > 0 {
		out = make([]T, len(work))
		poll.Copy(poller, out, work)
		// A free buffer must not keep what its elements point to alive.
		poll.Clear(poller, work)
	}
	*bufs = append(*bufs, work[:0])
	return out
}

// releasePlainBuf is releaseBuf for elements that hold no pointers.
func releasePlainBuf[T any](poller poll.Poller, bufs *[][]T, work []T) []T {
	if cap(work) == 0 {
		return nil
	}
	var out []T
	if len(work) > 0 {
		out = make([]T, len(work))
		poll.Copy(poller, out, work)
	}
	*bufs = append(*bufs, work[:0])
	return out
}

// CompileScript compiles the script prog. file names the source in stack traces. poller, when not
// nil, is called now and then during a long compilation, and may stop it by panicking.
func CompileScript(poller poll.Poller, prog *ast.Program, file string) (*bytecode.Func, error) {
	return newCompiler(prog, file).compile(poller, nil)
}

// CompileConservativeScript compiles a script with assignment shortcuts disabled, for tests that compare
// the result with that of [CompileScript].
func CompileConservativeScript(poller poll.Poller, prog *ast.Program, file string) (*bytecode.Func, error) {
	c := newCompiler(prog, file)
	c.conservativeAssignments = true
	return c.compile(poller, nil)
}

// CompileScriptUnoptimized compiles a script with optional optimization passes, peephole
// promotions, fusion hints, clear-prefix trimming, and shortcut analysis disabled.
func CompileScriptUnoptimized(poller poll.Poller, prog *ast.Program, file string) (*bytecode.Func, error) {
	c := newCompiler(prog, file)
	c.disableOpts = true
	return c.compile(poller, nil)
}

// CompileFunction compiles the program prog from parser.ParseFunction. The returned script
// evaluates to the function, which runs in the global scope and does not see its own name.
// poller, when not nil, is called now and then during a long compilation, and may stop it by
// panicking.
func CompileFunction(poller poll.Poller, prog *ast.Program, file string) (*bytecode.Func, error) {
	return newCompiler(prog, file).compile(poller, prog.Body[0].(*ast.ExprStmt).Expr.(*ast.Function))
}

func (c *compiler) compile(poller poll.Poller, dynamic *ast.Function) (f *bytecode.Func, err error) {
	defer c.release()
	c.dynamic = dynamic
	c.poll = poller
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(*Error)
			if !ok {
				panic(r)
			}
			f, err = nil, e
		}
	}()
	return validated(c.compileScript()), nil
}

// validated returns f. With the build tag ekumavalidate, it panics first when f is not valid.
func validated(f *bytecode.Func) *bytecode.Func {
	if validateCode {
		if err := f.Validate(); err != nil {
			panic(err)
		}
	}
	return f
}

// newCompiler returns a compiler of prog. The compiler must be released when it is done.
func newCompiler(prog *ast.Program, file string) *compiler {
	return &compiler{
		prog:         prog,
		file:         strings.Clone(file),
		lines:        srcpos.NewTable(prog.Source),
		scratch:      getScratch(),
		sourceBudget: len(prog.Source),
	}
}

// nameField records name as the name that the anonymous function of the class field
// initializer init gets.
func (c *compiler) nameField(init *ast.Function, name wtf8.String) {
	if c.fieldNames == nil {
		c.fieldNames = map[*ast.Function]wtf8.String{}
	}
	c.fieldNames[init] = name
}

// release gives back the storage of c for reuse.
func (c *compiler) release() {
	putScratch(c.scratch)
	c.scratch = nil
	c.lastSym = nil
}

// fail aborts the compilation with an error at the node n.
func (c *compiler) fail(n ast.Node, format string, args ...any) {
	line, col := c.lines.Position(c.poll, n.Start())
	panic(&Error{
		Offset:  int(n.Start()),
		Line:    line,
		Column:  col,
		Message: fmt.Sprintf(format, args...),
	})
}

// takeFn returns a zeroed fn state from the scratch pool without borrowing code or constant buffers.
func (c *compiler) takeFn() *fn {
	sc := c.scratch
	var f *fn
	if n := len(sc.fns); n > 0 {
		f = sc.fns[n-1]
		sc.fns[n-1] = nil
		sc.fns = sc.fns[:n-1]
		// finish reset the state for reuse.
		f.varScope = f.scope
	} else {
		f = &fn{
			scope: &scope{},
		}
		f.varScope = f.scope
	}
	f.scope.fn = f
	f.c = c
	f.completion = -1
	return f
}

// detachMinParent is the minimum backing source size before nested functions or classes detach
// their own line-aligned source window from their parent table.
const detachMinParent = 4096

// attachSource sets b.Source (and b.Lines when b.Lines is non-nil) for the AST span, detaching
// a copy from parent's source table when the span is significantly smaller than the parent
// backing source and fits within the linear copy budget. It reports whether b is detached from
// the root program's source table and therefore needs its AST string metadata cloned.
func (c *compiler) attachSource(b *bytecode.Func, parent *fn, span ast.Node) bool {
	parentTable := c.lines
	if parent != nil && parent.f.Lines != nil {
		parentTable = parent.f.Lines
	}
	start, end := span.Start(), span.End()
	spanLen := int(end - start)
	parentLen := parentTable.SourceLen()
	budget := c.sourceBudget
	// Once the window budget runs out, exact copies of bounded spans still
	// cost linear space in the number of functions.
	if spanLen <= detachMinParent && budget < spanLen {
		budget = spanLen
	}
	if parentLen >= detachMinParent && spanLen <= parentLen/2 && spanLen <= budget {
		if b.Lines == nil {
			b.Source = wtf8.Clone(c.poll, parentTable.Slice(start, end))
			b.SourceBackingLen = len(b.Source)
			c.sourceBudget = max(0, c.sourceBudget-len(b.Source))
			return true
		}
		if sub, subSrc, ok := parentTable.SubTable(c.poll, start, end, min(parentLen/2, budget)); ok {
			c.sourceBudget = max(0, c.sourceBudget-sub.SourceLen())
			b.Lines = sub
			b.Source = subSrc
			b.SourceBackingLen = sub.SourceLen()
			return true
		}
	}
	if b.Lines != nil {
		b.Lines = parentTable
	}
	b.Source = parentTable.Slice(start, end)
	b.SourceBackingLen = parentLen
	return c.detachedSource || parentTable != c.lines
}

// detachFuncStrings clones string metadata on a detached bytecode.Func so none of its strings
// pin the parent program's backing source buffer.
func (c *compiler) detachFuncStrings(b *bytecode.Func) {
	// Literal and key text belongs to individual source occurrences. Only
	// overlapping source windows need a separate byte budget.
	clone := func(s wtf8.String) wtf8.String {
		return wtf8.Clone(c.poll, s)
	}
	var pacer poll.Pacer
	for i := range b.Consts {
		pacer.Step(c.poll)
		if b.Consts[i].Kind == bytecode.ConstString {
			b.Consts[i].Str = clone(b.Consts[i].Str)
		}
	}
	for i := range b.Keys {
		pacer.Step(c.poll)
		b.Keys[i] = clone(b.Keys[i])
	}
	for i := range b.RegExps {
		pacer.Step(c.poll)
		b.RegExps[i].Pattern = clone(b.RegExps[i].Pattern)
		b.RegExps[i].Flags = clone(b.RegExps[i].Flags)
	}
	for i := range b.Templates {
		pacer.Step(c.poll)
		for j := range b.Templates[i].Cooked {
			pacer.Step(c.poll)
			b.Templates[i].Cooked[j] = clone(b.Templates[i].Cooked[j])
		}
		for j := range b.Templates[i].Raw {
			pacer.Step(c.poll)
			b.Templates[i].Raw[j] = clone(b.Templates[i].Raw[j])
		}
	}
	for i := range b.EvalScopes {
		pacer.Step(c.poll)
		for j := range b.EvalScopes[i].Vars {
			pacer.Step(c.poll)
			v := &b.EvalScopes[i].Vars[j]
			name, ok := c.detachedEvalNames[v.Name]
			if !ok {
				if c.detachedEvalNames == nil {
					c.detachedEvalNames = make(map[string]string)
				}
				name = wtf8.Clone(c.poll, v.Name)
				c.detachedEvalNames[name] = name
			}
			v.Name = name
		}
	}
}

func (c *compiler) newFn(parent *fn, node *ast.Function, name wtf8.String) *fn {
	sc := c.scratch
	f := c.takeFn()
	if f.copyCands == nil {
		f.copyCands = takeBuf(&sc.candBufs)
	}
	f.parent = parent
	if parent != nil {
		f.depth = parent.depth + 1
		f.outerWiths = parent.withsAround()
	}
	f.node = node
	f.f = &bytecode.Func{
		Name:      wtf8.Clone(c.poll, name),
		File:      c.file,
		Code:      takeBuf(&sc.codeBufs),
		Positions: takeBuf(&sc.posBufs),
		Lines:     c.lines,
		Keys:      takeBuf(&sc.keyBufs),
		Consts:    takeBuf(&sc.constBufs),
	}
	return f
}

// finish ends the compilation of f and returns its code. f must not be used afterwards.
func (f *fn) finish() *bytecode.Func {
	b := f.f
	sc := f.c.scratch
	if len(f.plainKeys) > 0 {
		numCaches := int32(len(b.Keys))
		if numCaches == 0 {
			if cap(b.Keys) > 0 {
				sc.keyBufs = append(sc.keyBufs, b.Keys[:0])
			}
			b.Keys = f.plainKeys
			f.plainKeys = nil
		} else {
			for pc := range b.Code {
				f.c.step()
				in := &b.Code[pc]
				mask := in.Op.Operands().KeyMask()
				if mask == 0 {
					continue
				}
				if mask&(1<<0) != 0 {
					in.A += numCaches
				}
				if mask&(1<<1) != 0 {
					in.B += numCaches
				}
				if mask&(1<<2) != 0 {
					in.C += numCaches
				}
				if mask&(1<<3) != 0 {
					b.Code[pc+1].A += numCaches
				}
				if mask&(1<<4) != 0 {
					b.Code[pc+1].B += numCaches
				}
			}
			for i := range b.ObjectLits {
				f.c.step()
				for j := range b.ObjectLits[i] {
					f.c.step()
					b.ObjectLits[i][j] += numCaches
				}
			}
			b.Keys = append(b.Keys, f.plainKeys...)
			poll.Clear(f.c.poll, f.plainKeys)
			sc.keyBufs = append(sc.keyBufs, f.plainKeys[:0])
			f.plainKeys = nil
		}
	} else if cap(f.plainKeys) > 0 {
		sc.keyBufs = append(sc.keyBufs, f.plainKeys[:0])
		f.plainKeys = nil
	}
	b.Code = releasePlainBuf(f.c.poll, &sc.codeBufs, b.Code)
	b.Positions = releasePlainBuf(f.c.poll, &sc.posBufs, b.Positions)
	b.Keys = releaseBuf(f.c.poll, &sc.keyBufs, b.Keys)
	b.Consts = releaseBuf(f.c.poll, &sc.constBufs, b.Consts)
	if !f.c.disableOpts {
		f.promoteCopies()
		if f.firstEmptyObject != 0 {
			f.presizeNewObjects()
		}
		appendSeals := f.settleAppends()
		accumSeals := f.settleAccums()
		f.insertSeals(appendSeals, accumSeals)
		f.pruneDeadOps()
		for pc := 0; pc+2 < len(b.Code); pc++ {
			f.c.step()
			if b.Code[pc].Op == bytecode.OpGetProp && bytecode.CanPromoteGetPropAdd(b.Code, pc) {
				first := &b.Code[pc]
				rewriteInstr(first, bytecode.OpGetPropAdd, first.A, first.B, first.C, 0)
			}
		}

		b.MarkFusions(f.c.poll)
		b.ClearFrom = bytecode.ClearFrom(f.c.poll, b)
		b.NumClear = bytecode.TrimClear(f.c.poll, b, b.ClearFrom)
		b.AnalyzeShortcuts(f.c.poll)
	} else {
		for i := range b.Code {
			f.c.step()
			b.Code[i].Flags &^= bytecode.FlagDiscard | bytecode.FlagAccumulate
		}
		b.ClearFrom = b.NumParams
		b.NumClear = b.NumRegs
	}

	// Give the upvalues of the bindings of outer functions back to those functions.
	for i, u := range slices.Backward(f.upvals) {
		f.c.step()
		if u.capFn == f {
			s := f.upvalSaves[i]
			u.capFn = s.fn
			u.capIndex = s.index
		}
	}

	// The scope that newFn created is the outermost one of the function.
	f.assertRootTop()
	root := f.scope
	for {
		root.close()
		if root.parent == nil {
			break
		}
		root = root.parent
	}
	poll.Clear(f.c.poll, f.copyCands)
	if cap(f.copyCands) > 0 {
		sc.candBufs = append(sc.candBufs, f.copyCands[:0])
		f.copyCands = nil
	}
	n := max(len(root.binds), len(f.numConsts), len(f.strConsts), len(f.bigConsts), len(f.keys), len(f.mutated), len(f.hoistedUpvals))
	if !keepMaps(n, f.mapsPeak) {
		return b
	}
	var rootBinds []*binding
	if cap(root.binds) <= maxFreeMapLen {
		poll.Clear(f.c.poll, root.binds)
		rootBinds = root.binds[:0]
	}
	*root = scope{
		binds: rootBinds,
	}
	clear(f.numConsts)
	clear(f.strConsts)
	clear(f.bigConsts)
	clear(f.keys)
	clear(f.mutated)
	clear(f.hoistedUpvals)
	var upvals []*binding
	if cap(f.upvals) <= maxFreeFnSlice {
		poll.Clear(f.c.poll, f.upvals)
		upvals = f.upvals[:0]
	}
	var upvalSaves []capture
	if cap(f.upvalSaves) <= maxFreeFnSlice {
		poll.Clear(f.c.poll, f.upvalSaves)
		upvalSaves = f.upvalSaves[:0]
	}
	var control []*ctl
	if cap(f.control) <= maxFreeFnSlice {
		// The constructs that were popped off the control stack are still in its storage.
		poll.Clear(f.c.poll, f.control[:cap(f.control)])
		control = f.control[:0]
	}
	*f = fn{
		numConsts:     f.numConsts,
		strConsts:     f.strConsts,
		bigConsts:     f.bigConsts,
		keys:          f.keys,
		mutated:       f.mutated,
		hoistedUpvals: f.hoistedUpvals,
		scope:         root,
		upvals:        upvals,
		upvalSaves:    upvalSaves,
		accumRegs:     f.accumRegs[:0],
		control:       control,
		mapsPeak:      max(f.mapsPeak, n),
	}
	sc.fns = append(sc.fns, f)
	return b
}

func rewriteInstr(in *bytecode.Instr, op bytecode.Opcode, a, b, c int32, flags bytecode.InstrFlags) {
	*in = bytecode.Instr{
		Op:    op,
		Flags: flags,
		A:     a,
		B:     b,
		C:     c,
	}
}

func (f *fn) emit(op bytecode.Opcode, a, b, c int32) int {
	code := f.f.Code
	n := len(code)
	if n < cap(code) {
		code = code[:n+1]
		code[n] = bytecode.Instr{
			Op: op,
			A:  a,
			B:  b,
			C:  c,
		}
		f.f.Code = code
		return n
	}
	return f.emitGrow(op, a, b, c)
}

//go:noinline
func (f *fn) emitGrow(op bytecode.Opcode, a, b, c int32) int {
	f.f.Code = append(f.f.Code, bytecode.Instr{
		Op: op,
		A:  a,
		B:  b,
		C:  c,
	})
	return len(f.f.Code) - 1
}

// emitGetProp emits OpGetProp dst, obj, site.
func (f *fn) emitGetProp(dst, obj, site int32) {
	// An OpGetProp right before it that writes obj becomes an OpGetPropChain, which may run
	// both. A jump to the new instruction still runs it on its own.
	if n := len(f.f.Code); n > 0 && !f.c.disableOpts {
		if p := &f.f.Code[n-1]; p.Op == bytecode.OpGetProp && p.A == obj {
			rewriteInstr(p, bytecode.OpGetPropChain, p.A, p.B, p.C, 0)
		}
	}
	f.emit(bytecode.OpGetProp, dst, obj, site)
}

// emitGetIndex emits OpGetIndex dst, obj, key.
// discardKey reports whether key is a temporary register dead after the OpGetIndex.
func (f *fn) emitGetIndex(dst, obj, key int32, discardKey bool) {
	// An increment right before it that writes key becomes one that may run both, as in
	// a[++i] and a[i++]. A jump to the new instruction still runs it on its own.
	if n := len(f.f.Code); n > 0 && !f.c.disableOpts {
		switch p := &f.f.Code[n-1]; {
		case p.Op == bytecode.OpInc && p.A == key:
			rewriteInstr(p, bytecode.OpIncGetIndex, p.A, p.B, p.C, 0)
		case p.Op == bytecode.OpPostInc && p.A == key && p.B != key:
			var flags bytecode.InstrFlags
			if discardKey {
				flags = bytecode.FlagDiscard
			}
			rewriteInstr(p, bytecode.OpPostIncGetIndex, p.A, p.B, p.C, flags)
		}
	}
	f.emit(bytecode.OpGetIndex, dst, obj, key)
}

// pc returns the index of the next instruction.
func (f *fn) pc() int32 {
	return int32(len(f.f.Code))
}

// patch makes the jump instruction at index i jump to the next instruction.
func (f *fn) patch(i int) {
	f.f.Code[i].A = f.pc()
}

func (f *fn) patchAll(list []int) {
	for _, i := range list {
		f.c.step()
		f.patch(i)
	}
}

// jumps is a list of jump instructions that go to the same place.
type jumps struct {
	// first is the index of a jump when ok is set, and rest holds the indices of the others.
	ok    bool
	first int
	rest  []int
}

// jumpAt returns the list of the jump instruction at index i.
func jumpAt(i int) jumps {
	return jumps{
		ok:    true,
		first: i,
	}
}

// join returns the jumps of l and m together.
func (l jumps) join(m jumps) jumps {
	switch {
	case !m.ok:
		return l
	case !l.ok:
		return m
	}
	l.rest = append(l.rest, m.first)
	l.rest = append(l.rest, m.rest...)
	return l
}

// patchJumps makes the jumps of l jump to the next instruction.
func (f *fn) patchJumps(l jumps) {
	if l.ok {
		f.patch(l.first)
	}
	f.patchAll(l.rest)
}

// patchC is patch for the instructions that jump to their C operand.
func (f *fn) patchC(i int) {
	f.f.Code[i].C = f.pc()
}

func (f *fn) jump() int {
	return f.emit(bytecode.OpJump, 0, 0, 0)
}

func (f *fn) jumpTo(pc int32) {
	f.emit(bytecode.OpJump, pc, 0, 0)
}

// setPos records the source position at offset for the instructions that follow.
func (f *fn) setPos(offset int32) {
	pos := bytecode.Pos{
		PC:     f.pc(),
		Offset: offset,
	}
	k := len(f.f.Positions)
	if k > 0 && f.f.Positions[k-1].Offset == pos.Offset {
		return
	}
	if k > 0 && f.f.Positions[k-1].PC == pos.PC {
		f.f.Positions[k-1] = pos
		return
	}
	f.f.Positions = append(f.f.Positions, pos)
}

// currentPos returns the source position of the instructions emitted next, or -1 when none is
// recorded.
func (f *fn) currentPos() int32 {
	if k := len(f.f.Positions); k > 0 {
		return f.f.Positions[k-1].Offset
	}
	return -1
}

// setRefPos records the position of n, a reference to the variable name that resolve returned r
// for, when using the reference may throw.
func (f *fn) setRefPos(n ast.Node, name string, r ref) {
	if r.kind == refGlobal || r.needsCheck() || (r.kind == refLocal && r.b.unset) || f.dynDepth(name) > 0 {
		f.setPos(n.Start())
	}
}

// maxRegs is the maximum number of registers a single function may use.
const maxRegs = 65535

func (f *fn) failRegs() {
	offset := f.currentPos()
	if offset < 0 && f.node != nil {
		offset = f.node.Start()
	}
	if offset < 0 {
		offset = 0
	}
	f.c.failAt(offset, "too many registers in function")
}

// newReg reserves the next register.
func (f *fn) newReg() int32 {
	if f.top >= maxRegs {
		f.failRegs()
	}
	r := f.top
	f.top++
	if int(f.top) > f.f.NumRegs {
		f.f.NumRegs = int(f.top)
	}
	return r
}

// newRegs reserves n consecutive registers and returns the first.
func (f *fn) newRegs(n int) int32 {
	if n < 0 || n > maxRegs-int(f.top) {
		f.failRegs()
	}
	r := f.top
	f.top += int32(n)
	if int(f.top) > f.f.NumRegs {
		f.f.NumRegs = int(f.top)
	}
	return r
}

// free releases the registers from mark on.
func (f *fn) free(mark int32) {
	f.top = mark
}

func (f *fn) constNum(n float64) int32 {
	return f.constant(bytecode.Const{
		Kind: bytecode.ConstNumber,
		Num:  n,
	})
}

func (f *fn) constStr(s wtf8.String) int32 {
	return f.constant(bytecode.Const{
		Kind: bytecode.ConstString,
		Str:  s,
	})
}

// maxScanned is the number of keys, and of constants, that a function finds by a scan before
// maps take over.
const maxScanned = 16

// constant returns the index of a constant with the value of c, which is a number, a string or
// a BigInt.
func (f *fn) constant(c bytecode.Const) int32 {
	if !f.constsMapped {
		for _, i := range f.scannedConsts[:f.numScannedConsts] {
			if sameConst(f.f.Consts[i], c) {
				return i
			}
		}
		i := int32(len(f.f.Consts))
		f.f.Consts = append(f.f.Consts, c)
		if f.numScannedConsts < maxScanned {
			f.scannedConsts[f.numScannedConsts] = i
			f.numScannedConsts++
			return i
		}
		for _, j := range f.scannedConsts {
			f.mapConst(f.f.Consts[j], j)
		}
		f.mapConst(c, i)
		f.constsMapped = true
		return i
	}
	if i, ok := f.mappedConst(c); ok {
		return i
	}
	i := int32(len(f.f.Consts))
	f.f.Consts = append(f.f.Consts, c)
	f.mapConst(c, i)
	return i
}

// sameConst reports whether the constants a and b, which are numbers, strings or BigInts, can
// share an index.
func sameConst(a, b bytecode.Const) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == bytecode.ConstNumber {
		return math.Float64bits(a.Num) == math.Float64bits(b.Num)
	}
	if a.Kind == bytecode.ConstBigInt {
		return bytes.Equal(a.Bytes, b.Bytes)
	}
	return a.Str == b.Str
}

// mappedConst returns the index of the constant c in the constant maps, if they have it.
func (f *fn) mappedConst(c bytecode.Const) (int32, bool) {
	var i int32
	var ok bool
	switch c.Kind {
	case bytecode.ConstNumber:
		i, ok = f.numConsts[math.Float64bits(c.Num)]
	case bytecode.ConstString:
		i, ok = f.strConsts[c.Str]
	default:
		i, ok = f.bigConsts[string(c.Bytes)]
	}
	return i, ok
}

// mapConst records in the constant maps that the constant c is at index i.
func (f *fn) mapConst(c bytecode.Const, i int32) {
	switch c.Kind {
	case bytecode.ConstNumber:
		if f.numConsts == nil {
			f.numConsts = map[uint64]int32{}
		}
		f.numConsts[math.Float64bits(c.Num)] = i
	case bytecode.ConstString:
		if f.strConsts == nil {
			f.strConsts = map[wtf8.String]int32{}
		}
		f.strConsts[c.Str] = i
	default:
		if f.bigConsts == nil {
			f.bigConsts = map[string]int32{}
		}
		f.bigConsts[string(c.Bytes)] = i
	}
}

// key returns the index of the property or variable name s, which does not need an inline cache.
// Plain keys are stored in plainKeys and appended after inline-cache sites in finish, which
// adjusts OperandKey indices by NumCaches.
func (f *fn) key(s wtf8.String) int32 {
	if !f.keysMapped {
		for i, k := range f.plainKeys {
			if k == s {
				return int32(i)
			}
		}
		if f.plainKeys == nil {
			f.plainKeys = takeBuf(&f.c.scratch.keyBufs)
		}
		i := int32(len(f.plainKeys))
		f.plainKeys = append(f.plainKeys, s)
		if len(f.plainKeys) > maxScanned {
			if f.keys == nil {
				f.keys = make(map[wtf8.String]int32, len(f.plainKeys))
			}
			for j, k := range f.plainKeys {
				f.keys[k] = int32(j)
			}
			f.keysMapped = true
		}
		return i
	}
	if i, ok := f.keys[s]; ok {
		return i
	}
	i := int32(len(f.plainKeys))
	f.plainKeys = append(f.plainKeys, s)
	f.keys[s] = i
	return i
}

// site returns a fresh index for the name s. The index also names an inline cache,
// so every instruction that caches gets a site of its own.
func (f *fn) site(s wtf8.String) int32 {
	i := int32(len(f.f.Keys))
	f.f.Keys = append(f.f.Keys, s)
	f.f.NumCaches = len(f.f.Keys)
	return i
}

// globalCache returns a fresh inline cache of a global variable.
func (f *fn) globalCache() int32 {
	i := int32(f.f.NumGlobalCaches)
	f.f.NumGlobalCaches++
	return i
}

// declare creates a variable in the current scope and gives it a register.
func (f *fn) declare(name string, kind bindKind) *binding {
	sym := f.c.symbol(name)
	if b := sym.top; b != nil && b.scope == f.scope {
		return b
	}
	b := f.c.newBinding()
	b.name = name
	b.reg = f.newReg()
	b.kind = kind
	f.scope.bind(sym, b)
	return b
}

// declareAt creates a variable in the current scope that lives in the existing register reg.
// It replaces a variable of the same name in the scope.
func (f *fn) declareAt(name string, kind bindKind, reg int32) *binding {
	sym := f.c.symbol(name)
	if old := sym.top; old != nil && old.scope == f.scope {
		f.scope.unbind(old)
	}
	b := f.c.newBinding()
	b.name = name
	b.reg = reg
	b.kind = kind
	f.scope.bind(sym, b)
	return b
}

// bind adds the binding b of the symbol sym to s. Every scope nested in s that is open must not
// have a binding of the same name.
func (s *scope) bind(sym *symbol, b *binding) {
	b.sym = sym
	b.scope = s
	b.shadowed = sym.top
	sym.top = b
	if s.binds == nil {
		s.binds = s.inline[:0]
	}
	s.binds = append(s.binds, b)
	s.sortedBindsCache = nil
	s.evalSiteValid = false
}

// unbind removes the binding b from s.
func (s *scope) unbind(b *binding) {
	b.unlink()
	i := len(s.binds) - 1
	for s.binds[i] != b {
		s.fn.c.step()
		i--
	}
	s.binds = slices.Delete(s.binds, i, i+1)
	s.sortedBindsCache = nil
	s.evalSiteValid = false
}

// unlink removes the binding b from the bindings of its name.
func (b *binding) unlink() {
	sym := b.sym
	if sym.top == b {
		sym.top = b.shadowed
		return
	}
	p := sym.top
	for p.shadowed != b {
		p = p.shadowed
	}
	p.shadowed = b.shadowed
}

// close hides the bindings of s, whose code was compiled.
func (s *scope) close() {
	for _, b := range slices.Backward(s.binds) {
		s.fn.c.step()
		b.unlink()
	}
}

// reopen makes the bindings of s visible again after close. Every scope nested in s that is
// open must not have a binding of a name of s.
func (s *scope) reopen() {
	for _, b := range s.binds {
		s.fn.c.step()
		b.shadowed = b.sym.top
		b.sym.top = b
	}
}

// lookup returns the binding of name that s declares, or nil. s must be open.
func (s *scope) lookup(name string) *binding {
	for b := s.fn.c.symbol(name).top; b != nil; b = b.shadowed {
		if b.scope == s {
			return b
		}
		if b.scope.fn.depth < s.fn.depth {
			break
		}
	}
	return nil
}

// sortedBinds returns the bindings of s sorted by name.
func (s *scope) sortedBinds() []*binding {
	if len(s.binds) == 0 {
		return nil
	}
	if s.sortedBindsCache != nil {
		return s.sortedBindsCache
	}
	bs := slices.Clone(s.binds)
	poll.SortFunc(s.fn.c.poll, bs, poll.Interval, func(a, b *binding) int {
		return strings.Compare(a.name, b.name)
	})
	s.sortedBindsCache = bs
	return bs
}

func (f *fn) pushScope() *scope {
	s := &scope{
		fn:       f,
		parent:   f.scope,
		firstReg: f.top,
		withs:    f.withDepth,
	}
	f.scope = s
	return s
}

// popScope leaves the current scope, detaching the closures that captured its variables.
func (f *fn) popScope() {
	s := f.scope
	if s.captured {
		f.emit(bytecode.OpCloseUpvals, s.firstReg, 0, 0)
	}
	s.close()
	f.scope = s.parent
	f.free(s.firstReg)
}

// lookupLocal finds the variable name in the scopes of f.
func (f *fn) lookupLocal(name string) (*binding, *scope) {
	for b := f.c.symbol(name).top; b != nil; b = b.shadowed {
		g := b.scope.fn
		if g == f {
			return b, b.scope
		}
		if g.depth < f.depth {
			break
		}
	}
	return nil, nil
}

// resolve finds the variable that name refers to.
func (f *fn) resolve(name string) ref {
	return f.resolveSym(f.c.symbol(name), name)
}

// resolveSym is resolve for the symbol sym of name. f must be the innermost function being
// compiled, or one that the innermost function's resolveSym asks.
func (f *fn) resolveSym(sym *symbol, name string) ref {
	f.c.step()
	b := sym.top
	switch {
	case b != nil && b.scope.fn == f:
		return ref{
			kind: refLocal,
			b:    b,
		}
	case b != nil && b.capFn == f:
		return ref{
			kind:    refUpval,
			b:       b,
			index:   b.capIndex,
			byValue: f.isUpvalByValue(b.capIndex),
		}
	case b == nil && !f.c.evalCode:
		return ref{kind: refGlobal}
	}
	if f.parent == nil {
		if f.eval != nil {
			if r, ok := f.eval.resolve(f, name); ok {
				return r
			}
		}
		return ref{kind: refGlobal}
	}
	r := f.parent.resolveSym(sym, name)
	if r.kind == refGlobal {
		return r
	}
	if i, ok := f.upvalIndex(r.b); ok {
		return ref{
			kind:    refUpval,
			b:       r.b,
			index:   i,
			byValue: f.isUpvalByValue(i),
		}
	}
	d := bytecode.UpvalDesc{Index: r.index}
	shared := false
	if r.kind == refLocal {
		d.Local = true
		d.Index = r.b.reg
		if f.parent.isFinal(r.b) {
			d.ByValue = true
		} else {
			r.b.scope.captured = true
			shared = !r.b.alwaysCheck
		}
	}
	i := f.addUpval(r.b, d)
	if shared && f.parent.node != nil {
		f.parent.copyCands = append(f.parent.copyCands, copyCandidate{
			fn:    f.f,
			index: i,
			reg:   r.b.reg,
			b:     r.b,
		})
	}
	return ref{
		kind:    refUpval,
		b:       r.b,
		index:   i,
		byValue: d.ByValue || r.byValue,
	}
}

// isUpvalByValue reports whether upvalue i of f captures a binding by value,
// either directly from its enclosing function or through an ancestor closure.
func (f *fn) isUpvalByValue(i int32) bool {
	for g := f; g != nil; g = g.parent {
		f.c.step()
		d := g.f.Upvals[i]
		if d.Local {
			return d.ByValue
		}
		if g.parent == nil {
			return false
		}
		i = d.Index
	}
	return false
}

// isBindingByValue reports whether the outer binding b resolves to a by-value upvalue of f
// without creating upvalue entries.
func (f *fn) isBindingByValue(b *binding) bool {
	if b.capFn == f {
		return f.isUpvalByValue(b.capIndex)
	}
	if b.scope == nil || b.scope.fn == nil {
		return false
	}
	for g := f.parent; g != nil; g = g.parent {
		f.c.step()
		if g == b.scope.fn {
			return g.isFinal(b)
		}
		if idx, ok := g.upvalIndex(b); ok {
			return g.isUpvalByValue(idx)
		}
	}
	return false
}

// upvalIndex returns the index of the upvalue of f for the binding b, if f has one.
func (f *fn) upvalIndex(b *binding) (int32, bool) {
	// The upvalues of b form a chain from the innermost function that has one outwards.
	g, i := b.capFn, b.capIndex
	for g != nil && g.depth > f.depth {
		s := g.upvalSaves[i]
		g, i = s.fn, s.index
	}
	if g == f {
		return i, true
	}
	return 0, false
}

// addUpval adds an upvalue described by d for the binding b to f, and returns its index.
func (f *fn) addUpval(b *binding, d bytecode.UpvalDesc) int32 {
	i := int32(len(f.upvals))
	f.upvals = append(f.upvals, b)
	f.upvalSaves = append(f.upvalSaves, capture{
		fn:    b.capFn,
		index: b.capIndex,
	})
	f.f.Upvals = append(f.f.Upvals, d)
	b.capFn = f
	b.capIndex = i
	return i
}

// assigns reports whether the code of the function f, or of a function nested in it, assigns
// to the variable name other than by a declaration, as recorded in [ast.Program.Assigned]. It is
// false for a script, a module or eval code.
func (f *fn) assigns(name string) bool {
	n := f.node
	return n != nil && f.c.assignedIn(name, n.Order-n.Nested, n.Order)
}

// nestedAssigns reports whether the code of a function nested in the function f assigns to the
// variable name. For a script, a module or eval code, every function of the program is nested.
func (f *fn) nestedAssigns(name string) bool {
	n := f.node
	if n == nil {
		return len(f.c.prog.Assigned[name]) > 0
	}
	if n.Nested == 0 {
		return false
	}
	return f.c.assignedIn(name, n.Order-n.Nested, n.Order-1)
}

// assignedIn reports whether the own code of a function whose [ast.Function.Order] is from lo
// to hi assigns to the variable name.
func (c *compiler) assignedIn(name string, lo, hi int32) bool {
	orders := c.prog.Assigned[name]
	i, _ := slices.BinarySearch(orders, lo)
	return i < len(orders) && orders[i] <= hi
}

// isFinal reports whether the local binding b of f holds its final value from now on, so that
// a closure created at this point can copy it.
func (f *fn) isFinal(b *binding) bool {
	if f.node == nil || f.anyMutated || !b.initialized || b.alwaysCheck {
		return false
	}
	if f.assigns(b.name) || f.mutated[b.name] {
		return false
	}
	// A parameter can also be declared by var or function declarations, and a catch parameter
	// by var declarations in the catch block (Annex B.3.4), which assign to it.
	if (b.kind == bindVar || b.catch) && f.redeclares(b.name) {
		return false
	}
	return true
}

// redeclares reports whether the function scope of f has a declaration of name other than a
// parameter.
func (f *fn) redeclares(name string) bool {
	decls := f.node.Scope.Decls
	if len(decls) > 16 {
		if f.nonParamDecls == nil {
			f.nonParamDecls = make(map[string]bool)
			for _, d := range decls {
				f.c.step()
				if d.Kind != ast.DeclParam {
					f.nonParamDecls[d.Name] = true
				}
			}
		}
		return f.nonParamDecls[name]
	}
	for _, d := range decls {
		f.c.step()
		if d.Name == name && d.Kind != ast.DeclParam {
			return true
		}
	}
	return false
}

// withsAround returns the number of with statements and dynamic scopes of eval code around
// the code being compiled, including those around the enclosing functions.
func (f *fn) withsAround() int {
	n := f.withDepth + f.outerWiths
	if f.eval != nil {
		n += int(f.eval.scope.Depth)
	}
	return n
}

// evalScopesAround reports whether a scope of OpEvalScope can be among the dynamic scopes
// around the code being compiled.
func (f *fn) evalScopesAround() bool {
	for g := f; g != nil; g = g.parent {
		if g.evalLevel > 0 || g.eval != nil && g.eval.scope.VarDepth > 0 {
			return true
		}
	}
	return false
}

// dynDepth returns the number of the innermost dynamic scopes that a reference to the variable
// name searches before its binding.
func (f *fn) dynDepth(name string) int32 {
	if f.withsAround() == 0 || name == "this" || name == "new.target" || name[0] == '#' || name[0] == '%' {
		return 0
	}
	var n int32
	for g := f; g != nil; g = g.parent {
		if _, s := g.lookupLocal(name); s != nil {
			return n + int32(g.withDepth-s.withs)
		}
		n += int32(g.withDepth)
		if g.eval != nil {
			if v, ok := g.eval.vars[name]; ok {
				return n + v.Depth
			}
			return n + g.eval.scope.Depth
		}
	}
	return n
}

// resolveName emits the search of the dynamic scopes for the variable name, and returns the
// register that holds the scope found or undefined. It returns -1 when no dynamic scope can
// hold the variable.
func (f *fn) resolveName(name string) int32 {
	d := f.dynDepth(name)
	if d == 0 {
		return -1
	}
	s := f.newReg()
	f.emit(bytecode.OpResolveName, s, f.key(wtf8.String(name)), d)
	return s
}

// captureScopes emits what makes the closure dst see the dynamic scopes that are open.
func (f *fn) captureScopes(dst int32) {
	if f.withsAround() > 0 {
		f.emit(bytecode.OpCaptureScopes, dst, 0, 0)
	}
}

// needsCheck reports whether a read of the binding of r can see it uninitialized.
func (r ref) needsCheck() bool {
	if r.b == nil {
		return false
	}
	if r.kind == refUpval {
		if r.byValue && !r.b.tdz {
			return false
		}
		return r.b.kind == bindLet || r.b.kind == bindConst || r.b.kind == bindClass || r.b.tdz
	}
	return r.b.tdz || r.b.alwaysCheck
}

// loadVar emits the read of the variable name into dst. orUndef makes an unresolvable
// reference read as undefined.
func (f *fn) loadVar(name string, dst int32, orUndef bool) {
	f.loadVarRef(name, f.resolve(name), dst, orUndef)
}

// loadVarRef is loadVar for the reference r that resolve returned for name.
func (f *fn) loadVarRef(name string, r ref, dst int32, orUndef bool) {
	mark := f.top
	f.loadVarFrom(name, r, dst, orUndef, f.resolveName(name))
	f.free(mark)
}

// emitStrict emits op and sets [bytecode.FlagStrict] when compiling strict code.
func (f *fn) emitStrict(op bytecode.Opcode, a, b, c int32) int {
	pc := f.emit(op, a, b, c)
	if f.strict() {
		f.f.Code[pc].Flags |= bytecode.FlagStrict
	}
	return pc
}

// loadVarFrom is loadVarRef for the variable whose dynamic scope resolveName put in the register
// scope.
func (f *fn) loadVarFrom(name string, r ref, dst int32, orUndef bool, scope int32) {
	end := -1
	if scope >= 0 {
		skip := f.emit(bytecode.OpJumpIfUndef, 0, scope, 0)
		f.emitStrict(bytecode.OpGetScoped, dst, scope, f.key(wtf8.String(name)))
		end = f.jump()
		f.patch(skip)
	}
	f.loadStatic(name, r, dst, orUndef)
	if end >= 0 {
		f.patch(end)
	}
}

// loadStatic emits the read of the binding of the variable name, which resolve returned r for,
// outside the dynamic scopes into dst.
func (f *fn) loadStatic(name string, r ref, dst int32, orUndef bool) {
	switch r.kind {
	case refLocal:
		if r.b.unset {
			f.checkTDZ(r, name)
			break
		}
		if r.needsCheck() {
			f.emit(bytecode.OpCheckTDZ, r.b.reg, f.key(wtf8.String(name)), 0)
		}
		if r.b.reg != dst {
			f.emit(bytecode.OpMove, dst, r.b.reg, 0)
		}
	case refUpval:
		if reg, ok := f.hoistedUpvals[name]; ok {
			if reg != dst {
				f.emit(bytecode.OpMove, dst, reg, 0)
			}
			return
		}
		if r.needsCheck() {
			f.emit(bytecode.OpGetUpvalChecked, dst, r.index, f.key(wtf8.String(name)))
		} else {
			f.emit(bytecode.OpGetUpval, dst, r.index, 0)
		}
	case refGlobal:
		op := bytecode.OpGetGlobal
		if orUndef {
			op = bytecode.OpGetGlobalOrUndef
		}
		f.emitStrict(op, dst, f.key(wtf8.String(name)), f.globalCache())
	}
}

// storeResolves is the scope of a global variable whose reference the store resolves.
const storeResolves = -2

// assignmentScope resolves the target before evaluation of the assigned value.
// Even a var declaration can refer to a configurable global property.
// When the store can resolve a global variable instead, it returns storeResolves. immediate
// reports whether nothing that the resolution can affect, or that can affect it, runs before
// the store.
func (f *fn) assignmentScope(n ast.Node, name string, immediate bool) int32 {
	scope := f.resolveName(name)
	if f.resolve(name).kind != refGlobal || f.c.globalLexical(name) {
		return scope
	}
	if scope < 0 && immediate && !f.c.conservativeAssignments {
		return storeResolves
	}
	f.setPos(n.Start())
	key := f.key(wtf8.String(name))
	if scope < 0 {
		scope = f.newReg()
		f.emit(bytecode.OpResolveGlobal, scope, key, f.globalCache())
		return scope
	}
	// A with or eval scope takes precedence over the global environment.
	found := f.emit(bytecode.OpJumpIfNotUndef, 0, scope, 0)
	f.emit(bytecode.OpResolveGlobal, scope, key, f.globalCache())
	f.patch(found)
	return scope
}

// readAssignment reads name into dst and returns its scope for the matching store.
func (f *fn) readAssignment(n ast.Node, name string, dst int32) int32 {
	r := f.resolve(name)
	f.setRefPos(n, name, r)
	scope := f.resolveName(name)
	f.loadVarFrom(name, r, dst, false, scope)
	return scope
}

// storeVar emits the assignment of the register src to the variable name.
// init marks the store that initializes a declaration, which is allowed for a constant.
func (f *fn) storeVar(n ast.Node, name string, src int32, init bool) {
	mark := f.top
	scope := int32(-1)
	if !init {
		scope = f.assignmentScope(n, name, true)
	}
	f.storeVarTo(n, name, src, init, scope)
	f.free(mark)
}

// storeVarTo writes to the reference resolved by assignmentScope or a preceding read.
func (f *fn) storeVarTo(n ast.Node, name string, src int32, init bool, scope int32) {
	r := f.resolve(name)
	if !init {
		f.setRefPos(n, name, r)
	}
	if scope == storeResolves {
		f.emitStrict(bytecode.OpPutGlobal, src, f.key(wtf8.String(name)), f.globalCache())
		return
	}
	end := -1
	if scope >= 0 {
		skip := f.emit(bytecode.OpJumpIfUndef, 0, scope, 0)
		f.emitStrict(bytecode.OpSetScoped, src, scope, f.key(wtf8.String(name)))
		end = f.jump()
		f.patch(skip)
	}
	f.storeStatic(n, name, r, src, init)
	if end >= 0 {
		f.patch(end)
	}
}

// storeStatic emits the assignment of the register src to the binding of the variable name,
// which resolve returned r for, outside the dynamic scopes.
func (f *fn) storeStatic(n ast.Node, name string, r ref, src int32, init bool) {
	if r.b != nil && !init {
		switch r.b.kind {
		case bindConst, bindImport:
			if r.b.kind == bindConst && r.needsCheck() {
				f.checkTDZ(r, name)
			}
			f.emit(bytecode.OpThrowConstAssign, f.key(wtf8.String(name)), 0, 0)
			return
		case bindFuncName:
			// Assigning to the name of a function expression is an error in strict code only.
			if f.strict() {
				f.emit(bytecode.OpThrowConstAssign, f.key(wtf8.String(name)), 0, 0)
			}
			return
		}
		if r.needsCheck() {
			f.checkTDZ(r, name)
		}
	}
	switch r.kind {
	case refLocal:
		if r.b.reg != src {
			f.emit(bytecode.OpMove, r.b.reg, src, 0)
		}
	case refUpval:
		f.emit(bytecode.OpSetUpval, src, r.index, 0)
	case refGlobal:
		if init && f.isScript && f.c.globalLexical(name) {
			f.emit(bytecode.OpInitGlobalLex, src, f.key(wtf8.String(name)), 0)
		} else {
			f.emitStrict(bytecode.OpSetGlobal, src, f.key(wtf8.String(name)), f.globalCache())
		}
	}
}

// checkTDZ emits the check that the binding of r is initialized.
func (f *fn) checkTDZ(r ref, name string) {
	switch r.kind {
	case refLocal:
		if r.b.unset {
			t := f.newReg()
			f.emit(bytecode.OpLoadTDZ, t, 0, 0)
			f.emit(bytecode.OpCheckTDZ, t, f.key(wtf8.String(name)), 0)
			f.free(t)
			break
		}
		f.emit(bytecode.OpCheckTDZ, r.b.reg, f.key(wtf8.String(name)), 0)
	case refUpval:
		t := f.newReg()
		f.emit(bytecode.OpGetUpvalChecked, t, r.index, f.key(wtf8.String(name)))
		f.free(t)
	}
}

// globalLexical reports whether the top level of the program declares name with let, const or class.
func (c *compiler) globalLexical(name string) bool {
	lexical := func(kind ast.DeclKind) bool {
		return kind == ast.DeclLet || kind == ast.DeclConst || kind == ast.DeclClass
	}
	decls := c.prog.Scope.Decls
	if len(decls) > 16 {
		if c.topLexicals == nil {
			c.topLexicals = make(map[string]bool)
			for _, d := range decls {
				c.step()
				if lexical(d.Kind) {
					c.topLexicals[d.Name] = true
				}
			}
		}
		return c.topLexicals[name]
	}
	for _, d := range decls {
		c.step()
		if d.Name == name && lexical(d.Kind) {
			return true
		}
	}
	return false
}

// localReg returns the register of the variable name when it is a local of f that can be
// read without a check, and -1 otherwise.
func (f *fn) localReg(name string) int32 {
	if f.dynDepth(name) > 0 {
		return -1
	}
	b, _ := f.lookupLocal(name)
	if b != nil {
		if b.tdz || b.alwaysCheck {
			return -1
		}
		return b.reg
	}
	if r, ok := f.hoistedUpvals[name]; ok {
		return r
	}
	return -1
}

func (f *fn) uncheckedLocal(name string) *binding {
	if f.dynDepth(name) > 0 {
		return nil
	}
	b, _ := f.lookupLocal(name)
	if b == nil || b.tdz || b.alwaysCheck {
		return nil
	}
	return b
}

// declareAnnexBGlobal declares the global variable name of a block-level function when it can,
// and records in a register whether evaluating the declaration assigns the function to it.
// flags is a set of the bytecode GlobalVar flags.
func (f *fn) declareAnnexBGlobal(name string, flags int32) {
	r := f.newReg()
	f.emit(bytecode.OpDeclareAnnexB, r, f.key(wtf8.String(name)), flags)
	if f.annexBRegs == nil {
		f.annexBRegs = map[string]int32{}
	}
	f.annexBRegs[name] = r
}

// declaredFunctions returns the last function for each name in initialization order.
func declaredFunctions(c *compiler, decls []ast.Decl) (map[string]*ast.Function, []string) {
	funcs := map[string]*ast.Function{}
	var order []string
	for _, d := range slices.Backward(decls) {
		c.step()
		if d.Kind == ast.DeclFunction && funcs[d.Name] == nil {
			funcs[d.Name] = d.Func
			order = append(order, d.Name)
		}
	}
	slices.Reverse(order)
	return funcs, order
}

// checkGlobalVars checks the var-scoped names of a script or sloppy global eval
// and returns the names that exclude Annex B hoisting.
func (f *fn) checkGlobalVars(decls []ast.Decl, funcs map[string]*ast.Function, funcOrder []string) map[string]bool {
	// Lexical conflicts take precedence over all global property checks.
	names := map[string]bool{}
	for _, d := range decls {
		f.c.step()
		if (d.Kind == ast.DeclVar || d.Kind == ast.DeclFunction) && !names[d.Name] {
			names[d.Name] = true
			f.emit(bytecode.OpCheckGlobalDecl, f.key(wtf8.String(d.Name)), bytecode.DeclVarName, 0)
		}
	}
	for _, name := range slices.Backward(funcOrder) {
		f.c.step()
		f.emit(bytecode.OpCheckGlobalDecl, f.key(wtf8.String(name)), bytecode.DeclFunction, 0)
	}
	for _, d := range decls {
		f.c.step()
		if d.Kind == ast.DeclVar && funcs[d.Name] == nil {
			f.emit(bytecode.OpCheckGlobalDecl, f.key(wtf8.String(d.Name)), bytecode.DeclVar, 0)
		}
	}
	return names
}

func (c *compiler) compileScript() *bytecode.Func {
	prog := c.prog
	c.resolveProgram(prog, c.dynamic, false, false)
	f := c.newFn(nil, nil, "")
	f.isScript = true
	f.f.IsScript = true
	f.f.Strict = prog.Strict
	f.anyMutated = prog.Scope.ContainsDirectEval

	// Register 0 holds this, and register 1 the completion value.
	this := f.declare("this", bindPseudo)
	f.emit(bytecode.OpLoadThis, this.reg, 0, 0)
	f.completion = f.newReg()
	f.emit(bytecode.OpLoadUndef, f.completion, 0, 0)

	// GlobalDeclarationInstantiation: check everything before declaring anything.
	for _, d := range prog.Scope.Decls {
		c.step()
		switch d.Kind {
		case ast.DeclLet, ast.DeclConst, ast.DeclClass:
			f.emit(bytecode.OpCheckGlobalDecl, f.key(wtf8.String(d.Name)), bytecode.DeclLexical, 0)
		}
	}
	funcs, funcOrder := declaredFunctions(c, prog.Scope.Decls)
	varNames := f.checkGlobalVars(prog.Scope.Decls, funcs, funcOrder)
	for _, d := range prog.Scope.Decls {
		c.step()
		switch d.Kind {
		case ast.DeclLet, ast.DeclClass:
			f.emit(bytecode.OpDeclareGlobalLex, f.key(wtf8.String(d.Name)), 0, 0)
		case ast.DeclConst:
			f.emit(bytecode.OpDeclareGlobalLex, f.key(wtf8.String(d.Name)), 1, 0)
		}
	}
	for _, name := range funcOrder {
		c.step()
		t := f.newReg()
		f.closure(funcs[name], t, wtf8.String(name))
		f.emit(bytecode.OpDeclareGlobalVar, f.key(wtf8.String(name)), bytecode.GlobalVarFunc, t)
		f.free(t)
	}
	for _, d := range prog.Scope.Decls {
		c.step()
		if d.Kind == ast.DeclVar {
			if _, ok := funcs[d.Name]; !ok {
				f.emit(bytecode.OpDeclareGlobalVar, f.key(wtf8.String(d.Name)), 0, -1)
			}
		}
	}
	for _, d := range prog.Scope.Decls {
		c.step()
		if d.Kind == ast.DeclAnnexBVar && !varNames[d.Name] {
			f.declareAnnexBGlobal(d.Name, 0)
		}
	}

	f.stmts(prog.Body)
	f.emit(bytecode.OpReturn, f.completion, 0, 0)
	f.f.NumClear = 0
	return f.finish()
}
