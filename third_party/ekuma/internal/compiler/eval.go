// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler

import (
	"maps"
	"slices"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/ast"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/srcpos"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// CompileEval compiles the program prog as the eval code of a direct eval at the call site
// that scope describes, or of an indirect eval when scope describes no variables. The returned
// function reaches the variables of the call site as its upvalues and returns the completion
// value of the code. poller, when not nil, is called now and then during a long compilation, and
// may stop it by panicking. backingLen is the byte length of the buffer holding prog.Source.
func CompileEval(poller poll.Poller, prog *ast.Program, backingLen int, file string, scope *bytecode.EvalScope) (f *bytecode.Func, err error) {
	c := newCompiler(prog, file)
	defer c.release()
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
	if backingLen > len(prog.Source) {
		c.lines = srcpos.NewTable(wtf8.Clone(poller, prog.Source))
		c.detachedSource = true
	}
	f = c.compileEval(scope)
	if c.detachedSource {
		c.detachFuncStrings(f)
	}
	return validated(f), nil
}

// evalOuter is what the eval code being compiled sees of its call site.
type evalOuter struct {
	scope *bytecode.EvalScope
	vars  map[string]*bytecode.EvalVar

	// binds holds the bindings that stand for the variables of the call site.
	binds map[string]*binding

	// varBinds holds bindings for variable-environment slots that differ from binds because a
	// catch parameter shadows them.
	varBinds map[string]*binding

	// hoisted holds the names of the block-level functions that are also var-scoped.
	hoisted map[string]bool
}

var evalBindKinds = [...]bindKind{
	bytecode.EvalVarVar:      bindVar,
	bytecode.EvalVarLet:      bindLet,
	bytecode.EvalVarConst:    bindConst,
	bytecode.EvalVarClass:    bindClass,
	bytecode.EvalVarImport:   bindImport,
	bytecode.EvalVarFuncName: bindFuncName,
	bytecode.EvalVarPseudo:   bindPseudo,
}

var evalVarKinds = [...]bytecode.EvalVarKind{
	bindVar:      bytecode.EvalVarVar,
	bindLet:      bytecode.EvalVarLet,
	bindConst:    bytecode.EvalVarConst,
	bindClass:    bytecode.EvalVarClass,
	bindImport:   bytecode.EvalVarImport,
	bindFuncName: bytecode.EvalVarFuncName,
	bindPseudo:   bytecode.EvalVarPseudo,
}

// resolve finds the variable name of the call site for the eval code f, as an upvalue of f.
func (e *evalOuter) resolve(f *fn, name string) (ref, bool) {
	v, ok := e.vars[name]
	if !ok {
		return ref{}, false
	}
	b := e.binds[name]
	if b == nil {
		b = &binding{
			name: name,
			kind: evalBindKinds[v.Kind],
			tdz:  v.Check,
		}
		e.binds[name] = b
	}
	if i, ok := f.upvalIndex(b); ok {
		return ref{
			kind:  refUpval,
			b:     b,
			index: i,
		}, true
	}
	return ref{
		kind: refUpval,
		b:    b,
		index: f.addUpval(b, bytecode.UpvalDesc{
			Local: v.Local,
			Index: v.Index,
		}),
	}, true
}

// resolveVarEnv finds the variable-environment binding for name at the call site as an upvalue of f.
func (e *evalOuter) resolveVarEnv(f *fn, name string) (ref, bool) {
	v, ok := e.vars[name]
	if !ok || !v.InVarEnv {
		return ref{}, false
	}
	if v.VarLocal == v.Local && v.VarIndex == v.Index {
		return e.resolve(f, name)
	}
	b := e.varBinds[name]
	if b == nil {
		b = &binding{
			name: name,
			kind: bindVar,
			tdz:  v.VarCheck,
		}
		e.varBinds[name] = b
	}
	if i, ok := f.upvalIndex(b); ok {
		return ref{
			kind:  refUpval,
			b:     b,
			index: i,
		}, true
	}
	return ref{
		kind: refUpval,
		b:    b,
		index: f.addUpval(b, bytecode.UpvalDesc{
			Local: v.VarLocal,
			Index: v.VarIndex,
		}),
	}, true
}

// The functions nested in the nodes that hasDirectEval searches.
const (
	evalOwn    = iota // none
	evalArrows        // the arrow functions, and those nested in them
	evalAll           // all
)

// hasDirectEval reports whether a direct eval call occurs in the nodes, or in the functions
// nested in them that nested, one of the eval constants, says.
func (c *compiler) hasDirectEval(nested int, nodes ...ast.Node) bool {
	found := false
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Function:
			return nested == evalAll || nested == evalArrows && n.Arrow
		case *ast.CallExpr:
			if id, ok := n.Callee.(*ast.Identifier); ok && id.Name == "eval" && !n.Optional {
				found = true
			}
		}
		return !found
	}
	for _, n := range nodes {
		if !isNil(n) {
			c.walk(n, visit)
		}
	}
	return found
}

// mayCapture reports whether e can create a closure or run a direct eval.
func (c *compiler) mayCapture(e ast.Expr) bool {
	found := false
	c.walk(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Function, *ast.Class:
			found = true
		case *ast.CallExpr:
			if id, ok := n.Callee.(*ast.Identifier); ok && id.Name == "eval" && !n.Optional {
				found = true
			}
		}
		return !found
	})
	return found
}

// arrowsHaveDirectEval reports whether a direct eval call occurs in an arrow function
// nested in the function node, or in one nested in such an arrow function.
func (c *compiler) arrowsHaveDirectEval(node *ast.Function) bool {
	found := false
	c.walk(node, func(n ast.Node) bool {
		if g, ok := n.(*ast.Function); ok && g != node {
			if g.Arrow && g.HasDirectEval {
				found = true
			}
			return false
		}
		return !found
	})
	return found
}

// pushEvalScope emits the scope that the direct evals of the code that follows declare
// their variables in.
func (f *fn) pushEvalScope() {
	f.emit(bytecode.OpEvalScope, 0, 0, 0)
	f.withDepth++
	f.evalLevel = f.withDepth
}

// evalSite records what a direct eval at the code being compiled sees, and returns the
// index of the record.
func (f *fn) evalSite() int32 {
	if s := f.scope; s.evalSiteValid &&
		s.evalSiteWith == f.withDepth &&
		s.evalSiteLevel == f.evalLevel &&
		s.evalSiteStrict == f.strict() &&
		s.evalSiteBindsLen == len(s.binds) {
		return s.evalSiteIdx
	}
	es := bytecode.EvalScope{
		Strict: f.strict(),
		Depth:  int32(f.withsAround()),
	}
	for g := f; g != nil; g = g.parent {
		f.c.step()
		if g.eval != nil {
			es.NewTarget = g.eval.scope.NewTarget
			es.SuperProperty = g.eval.scope.SuperProperty
			es.SuperCall = g.eval.scope.SuperCall
			es.InFieldInit = g.eval.scope.InFieldInit
			break
		}
		if g.node == nil {
			break
		}
		if !g.node.Arrow {
			n := g.node
			es.NewTarget = true
			es.SuperProperty = n.Method || n.FieldInit || n.StaticBlock
			es.SuperCall = n.DerivedConstructor
			es.InFieldInit = n.FieldInit || n.StaticBlock
			break
		}
	}

	if f.lazyArgs != nil {
		if r := f.resolve("arguments"); r.kind == refLocal && r.b == f.lazyArgs {
			es.LazyArguments = true
		}
	}

	// The scope of the function f that is the variable environment of non-strict eval code,
	// which is nil for the code of the parameters.
	var varEnv *scope
	switch {
	case es.Strict:
	case f.eval != nil:
		if f.eval.scope.VarDepth > 0 {
			es.VarDepth = int32(f.withDepth) + f.eval.scope.VarDepth
		}
	case f.isScript:
	default:
		// A non-strict function has the scope of OpEvalScope when it contains a direct eval.
		if f.evalLevel == 0 {
			f.c.fail(f.node, "direct eval without a variable scope")
		}
		es.VarDepth = int32(f.withDepth - f.evalLevel + 1)
		for s := f.scope; s != nil; s = s.parent {
			f.c.step()
			if s == f.varScope {
				varEnv = s
			}
		}
	}

	evalVarIndex := map[string]int{}
	add := func(name string, kind bindKind, inVarEnv, blocksVar bool, varLocal bool, varIndex int32, varCheck bool) {
		if i, ok := evalVarIndex[name]; ok {
			// References use the innermost binding, but a hidden lexical binding can still block a declaration,
			// and a variable-environment binding shadowed by a catch parameter is still updated by var/function declarations.
			es.Vars[i].BlocksVar = es.Vars[i].BlocksVar || blocksVar
			if inVarEnv {
				es.Vars[i].InVarEnv = true
				es.Vars[i].VarLocal = varLocal
				es.Vars[i].VarIndex = varIndex
				es.Vars[i].VarCheck = varCheck
			}
			return
		}
		evalVarIndex[name] = len(es.Vars)
		r := f.resolve(name)
		v := bytecode.EvalVar{
			Name:      name,
			Kind:      evalVarKinds[kind],
			InVarEnv:  inVarEnv,
			BlocksVar: blocksVar,
			Check:     r.needsCheck() || kind == bindLet || kind == bindConst || kind == bindClass,
			Depth:     f.dynDepth(name),
		}
		switch r.kind {
		case refLocal:
			v.Local = true
			v.Index = r.b.reg
		case refUpval:
			v.Index = r.index
		}
		if inVarEnv {
			v.VarLocal = varLocal
			v.VarIndex = varIndex
			v.VarCheck = varCheck
		}
		es.Vars = append(es.Vars, v)
	}
	inner := true
	for g := f; g != nil; g = g.parent {
		f.c.step()
		for s := g.scope; s != nil; s = s.parent {
			f.c.step()
			if g == f {
				s.captured = true
			}
			for _, b := range s.sortedBinds() {
				f.c.step()
				inVarEnv := g == f && s == varEnv && b.kind == bindVar
				blocksVar := g == f && inner && !inVarEnv && !b.catch && b.kind != bindFuncName
				add(b.name, b.kind, inVarEnv, blocksVar, true, b.reg, b.tdz || b.alwaysCheck)
			}
			if s == varEnv {
				inner = false
			}
		}
		if g.eval != nil {
			for _, name := range slices.Sorted(maps.Keys(g.eval.vars)) {
				f.c.step()
				v := g.eval.vars[name]
				inVarEnv := !es.Strict && g == f && v.InVarEnv
				blocksVar := !es.Strict && g == f && v.BlocksVar
				var varIndex int32
				var varCheck bool
				if inVarEnv {
					vr, _ := g.eval.resolveVarEnv(f, name)
					varIndex = vr.index
					varCheck = v.VarCheck
				}
				add(name, evalBindKinds[v.Kind], inVarEnv, blocksVar, false, varIndex, varCheck)
			}
		}
	}
	poll.SortFunc(f.c.poll, es.Vars, poll.Interval, func(a, b bytecode.EvalVar) int {
		return strings.Compare(a.Name, b.Name)
	})
	f.f.EvalScopes = append(f.f.EvalScopes, es)
	idx := int32(len(f.f.EvalScopes) - 1)
	if s := f.scope; s != nil {
		s.evalSiteIdx = idx
		s.evalSiteWith = f.withDepth
		s.evalSiteLevel = f.evalLevel
		s.evalSiteStrict = es.Strict
		s.evalSiteBindsLen = len(s.binds)
		s.evalSiteValid = true
	}
	return idx
}

func (c *compiler) compileEval(es *bytecode.EvalScope) *bytecode.Func {
	prog := c.prog
	f := c.newFn(nil, nil, "")
	ev := &evalOuter{
		scope:    es,
		vars:     map[string]*bytecode.EvalVar{},
		binds:    map[string]*binding{},
		varBinds: map[string]*binding{},
		hoisted:  map[string]bool{},
	}
	for i := range es.Vars {
		c.step()
		ev.vars[es.Vars[i].Name] = &es.Vars[i]
	}
	f.eval = ev
	c.evalCode = true
	c.resolveProgram(prog, nil, false, true)
	f.f.Strict = prog.Strict
	f.f.IsArrow = true
	f.f.IsEval = true
	f.anyMutated = prog.Scope.ContainsDirectEval

	// The eval code of an indirect eval sees no call site, and its this is the one it is called with.
	if ev.vars["this"] == nil {
		this := f.declare("this", bindPseudo)
		f.emit(bytecode.OpLoadThis, this.reg, 0, 0)
	}
	f.completion = f.newReg()
	f.emit(bytecode.OpLoadUndef, f.completion, 0, 0)

	// EvalDeclarationInstantiation. Strict eval code has a variable environment of its own,
	// whose variables are registers. The variables of other eval code live in the variable
	// environment of the call site.
	strict := prog.Strict
	var varNames []string
	var varSet map[string]bool
	var lexicals []*binding
	// annexBOnly holds the hoisted names of block-level functions that are not also var names.
	annexBOnly := map[string]bool{}
	for _, d := range prog.Scope.Decls {
		c.step()
		switch d.Kind {
		case ast.DeclVar:
			varNames = append(varNames, d.Name)
			if varSet == nil {
				varSet = map[string]bool{}
			}
			varSet[d.Name] = true
		case ast.DeclAnnexBVar:
			if strict {
				break
			}
			// A catch parameter does not stop the hoisting (Annex B.3.4).
			if v := ev.vars[d.Name]; v != nil && v.BlocksVar {
				break
			}
			ev.hoisted[d.Name] = true
			if !varSet[d.Name] {
				annexBOnly[d.Name] = true
				varNames = append(varNames, d.Name)
				if varSet == nil {
					varSet = map[string]bool{}
				}
				varSet[d.Name] = true
			}
		case ast.DeclFunction:
		case ast.DeclLet, ast.DeclConst, ast.DeclClass:
			kind := bindLet
			switch d.Kind {
			case ast.DeclConst:
				kind = bindConst
			case ast.DeclClass:
				kind = bindClass
			}
			lb := f.declare(d.Name, kind)
			lb.tdz = true
			lexicals = append(lexicals, lb)
		}
	}
	funcs, funcOrder := declaredFunctions(c, prog.Scope.Decls)
	if !strict {
		for _, d := range prog.Scope.Decls {
			c.step()
			if d.Kind != ast.DeclVar && d.Kind != ast.DeclFunction {
				continue
			}
			if v := ev.vars[d.Name]; v != nil && v.BlocksVar {
				c.failAt(d.Pos, "identifier '%s' has already been declared", d.Name)
			}
		}
	}

	switch {
	case strict:
		for _, name := range funcOrder {
			c.step()
			f.declare(name, bindVar)
		}
		for _, name := range varNames {
			c.step()
			f.declare(name, bindVar)
		}
		f.f.NumClear = int(f.top)
		for _, lb := range lexicals {
			c.step()
			f.emit(bytecode.OpLoadTDZ, lb.reg, 0, 0)
		}
		for _, name := range funcOrder {
			c.step()
			fb, _ := f.lookupLocal(name)
			f.closure(funcs[name], fb.reg, wtf8.String(name))
		}
	case es.VarDepth == 0:
		f.f.NumClear = int(f.top)
		f.checkGlobalVars(prog.Scope.Decls, funcs, funcOrder)
		for _, lb := range lexicals {
			c.step()
			f.emit(bytecode.OpLoadTDZ, lb.reg, 0, 0)
		}
		for _, name := range funcOrder {
			c.step()
			t := f.newReg()
			f.closure(funcs[name], t, wtf8.String(name))
			f.emit(bytecode.OpDeclareGlobalVar, f.key(wtf8.String(name)), bytecode.GlobalVarFunc|bytecode.GlobalVarDeletable, t)
			f.free(t)
		}
		for _, name := range varNames {
			c.step()
			if funcs[name] == nil && !annexBOnly[name] {
				f.emit(bytecode.OpDeclareGlobalVar, f.key(wtf8.String(name)), bytecode.GlobalVarDeletable, -1)
			}
		}
		for _, name := range varNames {
			c.step()
			if funcs[name] == nil && annexBOnly[name] {
				f.declareAnnexBGlobal(name, bytecode.GlobalVarDeletable)
			}
		}
	default:
		f.f.NumClear = int(f.top)
		for _, lb := range lexicals {
			c.step()
			f.emit(bytecode.OpLoadTDZ, lb.reg, 0, 0)
		}
		for _, name := range funcOrder {
			c.step()
			t := f.newReg()
			f.closure(funcs[name], t, wtf8.String(name))
			f.storeEvalVar(name, t)
			f.free(t)
		}
		for _, name := range varNames {
			c.step()
			if funcs[name] != nil {
				continue
			}
			if v := ev.vars[name]; v != nil && v.InVarEnv {
				continue
			}
			f.emit(bytecode.OpDeclareEvalVar, f.key(wtf8.String(name)), es.VarDepth, -1)
		}
	}

	f.stmts(prog.Body)
	f.emit(bytecode.OpReturn, f.completion, 0, 0)
	return f.finish()
}

// storeEvalVar emits the assignment of the register src to the variable name of the variable
// environment of the non-strict eval code f, which a scope of OpEvalScope holds unless the
// variable is one of the call site, and declares the variable when it is not.
func (f *fn) storeEvalVar(name string, src int32) {
	if r, ok := f.eval.resolveVarEnv(f, name); ok {
		if r.needsCheck() {
			f.checkTDZ(r, name)
		}
		f.emit(bytecode.OpSetUpval, src, r.index, 0)
		return
	}
	f.emit(bytecode.OpDeclareEvalVar, f.key(wtf8.String(name)), int32(f.withDepth)+f.eval.scope.VarDepth, src)
}

// failAt aborts the compilation with an error at the byte offset pos.
func (c *compiler) failAt(pos int32, format string, args ...any) {
	c.fail(&ast.Identifier{
		StartOff: pos,
		EndOff:   pos,
	}, format, args...)
}
