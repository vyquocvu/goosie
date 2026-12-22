// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler

import (
	"github.com/hajimehoshi/ekuma/internal/ast"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
)

const (
	MaxFreeFns      = maxFreeFns
	MaxFreeMapLen   = maxFreeMapLen
	MaxSparseMapLen = maxSparseMapLen
	MaxFreeCode     = maxFreeCode
	MaxFreeChunks   = maxFreeChunks
	MaxSearches     = maxSearches

	MaxLoopScanNodes = maxLoopScanNodes
	MaxScanned       = maxScanned
)

// ConstPoolForTest wraps an unexported function constant pool for external tests.
type ConstPoolForTest struct {
	c *compiler
	f *fn
}

// NewConstPoolForTest creates a fresh constant pool for testing.
func NewConstPoolForTest() *ConstPoolForTest {
	c := newCompiler(&ast.Program{}, "test.js")
	return &ConstPoolForTest{
		c: c,
		f: c.newFn(nil, nil, "f"),
	}
}

func (p *ConstPoolForTest) Release()                 { p.c.release() }
func (p *ConstPoolForTest) ConstNum(v float64) int32 { return p.f.constNum(v) }
func (p *ConstPoolForTest) Finish() *bytecode.Func   { return p.f.finish() }

// KeptScratch compiles the scripts progs in turn with one scratch set and returns the total
// capacity of the code buffers and counts of retained function states, symbol and binding
// chunks, and references to closure bytecode in the copy runs.
func KeptScratch(progs ...*ast.Program) (code, fns, symChunks, bindChunks, copyFuncs int) {
	s := &scratch{}
	for _, prog := range progs {
		c := newCompiler(prog, "test.js")
		putScratch(c.scratch)
		c.scratch = s
		c.compileScript()
		s.trim()
	}
	for _, b := range s.codeBufs {
		code += cap(b)
	}
	for _, r := range s.copies.runs[:cap(s.copies.runs)] {
		if r.fn != nil {
			copyFuncs++
		}
	}
	return code, len(s.fns), len(s.symChunks), len(s.bindChunks), copyFuncs
}

// KeptModuleScratch compiles the modules progs in turn with one scratch set and returns the
// number of retained code buffers, their total capacity, and counts of retained function states,
// symbol and binding chunks, and references to closure bytecode in the copy runs.
func KeptModuleScratch(progs ...*ast.Program) (codeBufs, code, fns, symChunks, bindChunks, copyFuncs int) {
	s := &scratch{}
	for _, prog := range progs {
		c := newCompiler(prog, "test.mjs")
		putScratch(c.scratch)
		c.scratch = s
		c.compileModule()
		s.trim()
	}
	for _, b := range s.codeBufs {
		code += cap(b)
	}
	for _, r := range s.copies.runs[:cap(s.copies.runs)] {
		if r.fn != nil {
			copyFuncs++
		}
	}
	return len(s.codeBufs), code, len(s.fns), len(s.symChunks), len(s.bindChunks), copyFuncs
}

// ExclusiveReadsForTest runs exclusiveReads on synthetic bytecode for regs.
func ExclusiveReadsForTest(code []bytecode.Instr, regs []int32, bigint bool) (refused uint64, seals []uint64) {
	c := &compiler{
		scratch: &scratch{},
	}
	f := &fn{
		c: c,
		f: &bytecode.Func{
			Code: code,
		},
	}
	return f.exclusiveReads(regs, bigint)
}

type cancelPoller struct {
	limit int
	calls int
}

var errCancelForTest = new(struct{})

func (p *cancelPoller) Poll() {
	p.calls++
	if p.calls >= p.limit {
		panic(errCancelForTest)
	}
}

// CancelCompileScratch runs CompileScript against a dedicated scratch set with a poller that
// panics at cancelAt polls, then returns whether the panic occurred and the number of non-nil
// pointers remaining in copyScratch.checked and copyScratch.runs after cleanup.
func CancelCompileScratch(prog *ast.Program, cancelAt int, followUp *ast.Program) (cancelled bool, checkedPtrs, runFuncs int, followFn *bytecode.Func) {
	s := &scratch{}
	p := &cancelPoller{limit: cancelAt}
	func() {
		defer func() {
			if r := recover(); r != nil {
				if r != errCancelForTest {
					panic(r)
				}
				cancelled = true
			}
		}()
		c := newCompiler(prog, "cancel.js")
		putScratch(c.scratch)
		c.scratch = s
		c.poll = p
		defer s.trim()
		c.compileScript()
	}()
	for _, b := range s.copies.checked[:cap(s.copies.checked)] {
		if b != nil {
			checkedPtrs++
		}
	}
	for _, r := range s.copies.runs[:cap(s.copies.runs)] {
		if r.fn != nil {
			runFuncs++
		}
	}
	if followUp != nil {
		c := newCompiler(followUp, "followup.js")
		putScratch(c.scratch)
		c.scratch = s
		followFn = c.compileScript()
		s.trim()
	}
	return cancelled, checkedPtrs, runFuncs, followFn
}

// DeclareAtEvalScopesForTest declares bindings in a scope, records an eval site, replaces one
// binding via declareAt (preserving len(scope.binds)), and records a second eval site.
func DeclareAtEvalScopesForTest() (before, after bytecode.EvalScope) {
	c := newCompiler(&ast.Program{}, "test.js")
	defer putScratch(c.scratch)
	f := &fn{
		c:        c,
		f:        &bytecode.Func{},
		isScript: true,
	}
	f.scope = &scope{fn: f}
	f.declareAt("a", bindVar, 0).initialized = true
	f.declareAt("b", bindVar, 1).initialized = true
	i1 := f.evalSite()
	f.declareAt("a", bindVar, 2).initialized = true
	i2 := f.evalSite()
	return f.f.EvalScopes[i1], f.f.EvalScopes[i2]
}
