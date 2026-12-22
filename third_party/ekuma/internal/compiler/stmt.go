// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler

import (
	"slices"

	"github.com/hajimehoshi/ekuma/internal/ast"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func (f *fn) stmts(list []ast.Stmt) {
	mark := f.top
	for _, s := range list {
		f.stmt(s, nil)
		f.assertTop(mark, "after statement")
	}
}

// enterScope opens a block scope for the declarations of s, which may be nil.
// It reports whether a scope was opened; the caller then has to call leaveScope.
func (f *fn) enterScope(s *ast.Scope, alwaysCheck bool) bool {
	if s == nil || len(s.Decls) == 0 {
		return false
	}
	sc := f.pushScope()
	f.control = append(f.control, &ctl{
		kind: ctlScope,
		reg:  sc.firstReg,
	})
	f.declareLexical(s, alwaysCheck)
	return true
}

func (f *fn) leaveScope() {
	f.control = f.control[:len(f.control)-1]
	f.popScope()
}

// declareLexical creates the let, const, class and function bindings of the scope s
// in the current scope and instantiates the functions.
func (f *fn) declareLexical(s *ast.Scope, alwaysCheck bool) {
	var funcs map[string]*ast.Function
	var order []string
	for _, d := range s.Decls {
		f.c.step()
		switch d.Kind {
		case ast.DeclLet, ast.DeclConst, ast.DeclClass, ast.DeclUsing, ast.DeclAwaitUsing:
			kind := bindLet
			switch d.Kind {
			case ast.DeclConst, ast.DeclUsing, ast.DeclAwaitUsing:
				kind = bindConst
			case ast.DeclClass:
				kind = bindClass
			}
			b := f.declare(d.Name, kind)
			b.id = f.c.resolved.bindingOf(s, d.Name, false)
			b.tdz = true
			b.alwaysCheck = alwaysCheck
			f.emit(bytecode.OpLoadTDZ, b.reg, 0, 0)
		case ast.DeclFunction:
			if funcs == nil {
				funcs = map[string]*ast.Function{}
			}
			if _, ok := funcs[d.Name]; !ok {
				order = append(order, d.Name)
				b := f.declare(d.Name, bindLet)
				b.id = f.c.resolved.bindingOf(s, d.Name, false)
			}
			funcs[d.Name] = d.Func
		}
	}
	for _, name := range order {
		f.c.step()
		b, _ := f.lookupLocal(name)
		f.closure(funcs[name], b.reg, wtf8.String(name))
	}
}

// initBinding stores the register src to the declared variable name as its first value.
func (f *fn) initBinding(n ast.Node, name string, src int32) {
	b, _ := f.lookupLocal(name)
	if b == nil {
		f.storeVar(n, name, src, true)
		if f.module {
			if mb := f.c.symbol(name).top; mb != nil && mb.scope != nil && mb.scope.fn == f.parent {
				mb.initialized = true
			}
		}
		return
	}
	if b.reg != src {
		f.emit(bytecode.OpMove, b.reg, src, 0)
	}
	b.tdz = false
	b.unset = false
	b.initialized = true
}

func (f *fn) varDecl(n *ast.VarDecl) {
	for i := range n.Decls {
		d := &n.Decls[i]
		id, isID := d.Target.(*ast.Identifier)
		if isID && f.isArgsAlias(id.Name) {
			// The reads of the alias read the arguments where they are.
			continue
		}
		mark := f.top
		switch {
		case !isID:
			v := f.sourceOperand(d.Init, d.Target)
			f.destructure(d.Target, v, declMode(n.Kind))
		case n.Kind == ast.DeclVar:
			if d.Init == nil {
				break
			}
			if b := f.uncheckedLocal(id.Name); b != nil {
				f.assignLocal(d.Init, b.reg, wtf8.String(id.Name), true)
				if f.c.stringValued(d.Init) {
					b.stringInit = true
				} else if f.c.nonStringValued(d.Init) {
					b.nonStringWrite = true
				}
				break
			}
			scope := f.assignmentScope(id, id.Name, f.inert(d.Init))
			t := f.newReg()
			f.named(d.Init, t, wtf8.String(id.Name))
			f.storeVarTo(d, id.Name, t, false, scope)
		case n.Kind == ast.DeclUsing || n.Kind == ast.DeclAwaitUsing:
			t := f.newReg()
			f.named(d.Init, t, wtf8.String(id.Name))
			f.initUsing(d, n.Kind, id.Name, t)
		default:
			b, _ := f.lookupLocal(id.Name)
			switch {
			case b == nil:
				// A lexical declaration at the top level of a script.
				t := f.newReg()
				if d.Init != nil {
					f.named(d.Init, t, wtf8.String(id.Name))
				} else {
					f.emit(bytecode.OpLoadUndef, t, 0, 0)
				}
				f.storeVar(d, id.Name, t, true)
			case d.Init == nil:
				f.emit(bytecode.OpLoadUndef, b.reg, 0, 0)
				b.tdz = false
				b.initialized = true
				b.stringInit = false
			default:
				f.assignLocal(d.Init, b.reg, wtf8.String(id.Name), true)
				b.tdz = false
				b.initialized = true
				if f.c.stringValued(d.Init) {
					b.stringInit = true
				} else if f.c.nonStringValued(d.Init) {
					b.nonStringWrite = true
				}
			}
		}
		f.free(mark)
	}
}

// initUsing adds the value of the register src as a resource of the using or await using
// declaration of the kind k, and then initializes the binding name with it.
func (f *fn) initUsing(n ast.Node, k ast.DeclKind, name string, src int32) {
	b, sc := f.lookupLocal(name)
	if b == nil && f.module {
		// A declaration of the top level of a module, whose binding is an upvalue.
		sc = f.varScope
	}
	if sc == nil || !sc.hasDispose {
		f.c.fail(n, "using declaration outside of a disposing scope")
	}
	hint := int32(bytecode.DisposeSync)
	if k == ast.DeclAwaitUsing {
		hint = bytecode.DisposeAsync
	}
	f.emit(bytecode.OpUsing, sc.dispose, src, hint)
	sc.used = true
	if b == nil {
		f.storeVar(n, name, src, true)
		if f.module {
			if mb := f.c.symbol(name).top; mb != nil && mb.scope != nil && mb.scope.fn == f.parent {
				mb.initialized = true
			}
		}
		return
	}
	f.emit(bytecode.OpMove, b.reg, src, 0)
	b.tdz = false
	b.initialized = true
}

func declMode(k ast.DeclKind) patMode {
	if k == ast.DeclVar {
		return patAssign
	}
	return patInit
}

// findTarget returns the construct that a break or continue with the given label targets.
func (f *fn) findTarget(n ast.Node, label *ast.Identifier, isContinue bool) *ctl {
	for _, c := range slices.Backward(f.control) {
		if c.kind != ctlLoop {
			continue
		}
		if label == nil {
			if c.isLoop || (!isContinue && c.isSwitch) {
				return c
			}
			continue
		}
		if slices.Contains(c.labels, label.Name) {
			return c
		}
	}
	f.c.fail(n, "no target for the jump")
	return nil
}

// exit emits the jump out of the constructs above target on the control stack.
// For exitReturn, target is nil and value is the register of the result.
func (f *fn) exit(kind exitKind, target *ctl, value int32) {
	for _, c := range slices.Backward(f.control) {
		if c.hasIter && (c != target || kind == exitBreak) {
			if kind == exitReturn && value != c.valueReg {
				f.emit(bytecode.OpMove, c.valueReg, value, 0)
			}
			idx := c.addPendingExit(kind, target)
			c.pending[idx].jumps = append(c.pending[idx].jumps, f.jump())
			return
		}
		if c == target {
			break
		}
		switch c.kind {
		case ctlArrayPattern:
			f.emit(bytecode.OpIterClose, c.reg, -1, 0)
		case ctlScope:
			f.emit(bytecode.OpCloseUpvals, c.reg, 0, 0)
		case ctlWith:
			f.emit(bytecode.OpPopScope, 0, 0, 0)
		case ctlFinalizer:
			// A break or continue out of a finally block carries the value of the block.
			if kind != exitReturn {
				f.emit(bytecode.OpMove, c.valueReg, c.reg, 0)
			}
		case ctlFinally:
			// Continue the jump after the finally block.
			id := int32(c.addPendingExit(kind, target)) + firstPendingExit
			if kind == exitReturn && value != c.valueReg {
				f.emit(bytecode.OpMove, c.valueReg, value, 0)
			}
			f.emit(bytecode.OpLoadInt, c.kindReg, id, 0)
			c.toFinal = append(c.toFinal, f.jump())
			return
		}
	}
	switch kind {
	case exitBreak:
		target.breaks = append(target.breaks, f.jump())
	case exitContinue:
		target.continues = append(target.continues, f.jump())
	case exitReturn:
		if f.node != nil && f.node.DerivedConstructor {
			b, _ := f.lookupLocal("this")
			f.emit(bytecode.OpReturnDerived, value, b.reg, 0)
			return
		}
		f.emit(bytecode.OpReturn, value, 0, 0)
	}
}

// A finally block reserves completion kinds 0 and 1 for normal completion and throw.
const firstPendingExit = 2

func (c *ctl) addPendingExit(kind exitKind, target *ctl) int {
	key := pendingExitKey{
		kind:   kind,
		target: target,
	}
	if c.pendingIdx != nil {
		if idx, ok := c.pendingIdx[key]; ok {
			return idx
		}
		idx := len(c.pending)
		c.pending = append(c.pending, pendingExit{
			kind:   kind,
			target: target,
		})
		c.pendingIdx[key] = idx
		return idx
	}
	for i, p := range c.pending {
		if p.kind == kind && p.target == target {
			return i
		}
	}
	idx := len(c.pending)
	c.pending = append(c.pending, pendingExit{
		kind:   kind,
		target: target,
	})
	if len(c.pending) >= 8 {
		c.pendingIdx = make(map[pendingExitKey]int, len(c.pending)*2)
		for i, p := range c.pending {
			c.pendingIdx[pendingExitKey{
				kind:   p.kind,
				target: p.target,
			}] = i
		}
	}
	return idx
}

// iterClose closes the iterator of the for-of or for-await loop c that is left normally.
func (f *fn) iterClose(c *ctl) {
	if c.asyncIter {
		f.asyncIterClose(c.reg)
		return
	}
	f.emit(bytecode.OpIterClose, c.reg, -1, 0)
}

// endForOf closes the iterator outside the body's exception handlers on every jump
// that leaves the loop. The exhausted step at done skips these exits.
func (f *fn) endForOf(c *ctl, done int) {
	f.control = f.control[:len(f.control)-1]
	pos := f.currentPos()
	for _, exit := range c.pending {
		f.c.step()
		f.patchAll(exit.jumps)
		f.setPos(f.f.SourceOffset(exit.jumps[0]))
		f.iterClose(c)
		if exit.target == c {
			c.breaks = append(c.breaks, f.jump())
		} else {
			f.exit(exit.kind, exit.target, c.valueReg)
		}
	}
	f.setPos(pos)
	f.patchAll(c.breaks)
	f.patchC(done)
}

// asyncIterClose closes the async iterator it, it+1 for a normal completion, as
// AsyncIteratorClose does.
func (f *fn) asyncIterClose(it int32) {
	mark := f.top
	r := f.newRegs(2)
	f.emit(bytecode.OpIterReturn, r, it, 0)
	skip := f.emit(bytecode.OpJumpIfNot, 0, r+1, 0)
	f.emit(bytecode.OpAwait, r, r, 0)
	f.emit(bytecode.OpIterCheckResult, r, 0, 0)
	f.patch(skip)
	f.free(mark)
}

// usingKinds reports whether the scope s, which may be nil, has using declarations, and
// whether any of them is an await using declaration.
func usingKinds(c *compiler, s *ast.Scope) (using, async bool) {
	if s == nil {
		return false, false
	}
	for _, d := range s.Decls {
		c.step()
		switch d.Kind {
		case ast.DeclUsing:
			using = true
		case ast.DeclAwaitUsing:
			using, async = true, true
		}
	}
	return using, async
}

// disposing compiles body so that every way out of it disposes the resources that the using
// declarations of the current scope add, as DisposeResources does. async reports whether the
// disposal awaits.
func (f *fn) disposing(async bool, body func()) {
	mark := f.top
	defer f.free(mark)
	sc := f.scope
	sc.dispose = f.newReg()
	sc.hasDispose = true
	f.emit(bytecode.OpLoadUndef, sc.dispose, 0, 0)
	fin := f.newFinally()
	fin.disposes = sc
	v := f.newReg()
	f.control = append(f.control, fin)
	start := f.pc()
	body()
	f.control = f.control[:len(f.control)-1]
	f.enterFinally(fin, start, nil)

	f.emit(bytecode.OpDisposeBegin, sc.dispose, fin.valueReg, fin.kindReg)
	top := f.pc()
	step := f.emit(bytecode.OpDisposeStep, v, sc.dispose, 0)
	if async {
		awaitStart := f.pc()
		f.emit(bytecode.OpAwait, v, v, 0)
		awaitEnd := f.pc()
		f.jumpTo(top)
		f.addHandler(awaitStart, awaitEnd, f.pc(), v, false)
		f.emit(bytecode.OpDisposeError, sc.dispose, v, 0)
		f.jumpTo(top)
	}
	f.patchC(step)
	f.emit(bytecode.OpDisposeEnd, sc.dispose, 0, 0)
	sc.hasDispose = false
	f.leaveFinally(fin)
}

func (f *fn) newFinally() *ctl {
	kind := f.newRegs(2)
	return &ctl{
		kind:     ctlFinally,
		kindReg:  kind,
		valueReg: kind + 1,
	}
}

// enterFinally ends the region that the finally block of fin covers, which starts at start, and
// starts the code that runs for every completion of the region. The registers of the region
// come after those of fin. done lists the jumps that complete the region normally.
func (f *fn) enterFinally(fin *ctl, start int32, done []int) {
	covered := f.pc()
	f.patchAll(done)
	f.emit(bytecode.OpLoadInt, fin.kindReg, 0, 0)
	normal := f.jump()

	// An exception from the region: remember it and run the finally block. Unwinding to the
	// handler detaches the upvalues from fin.valueReg on, which include those of the region.
	f.addHandler(start, covered, f.pc(), fin.valueReg, true)
	if f.f.IsGenerator {
		// A finalizer can yield and receive another return before it finishes.
		id := int32(fin.addPendingExit(exitReturn, nil)) + firstPendingExit
		f.emit(bytecode.OpGenFinally, fin.kindReg, id, 0)
	} else {
		f.emit(bytecode.OpLoadInt, fin.kindReg, 1, 0)
	}

	f.patch(normal)
	f.patchAll(fin.toFinal)
}

// leaveFinally continues after the finally block of fin with whatever led to it.
func (f *fn) leaveFinally(fin *ctl) {
	completed := f.emit(bytecode.OpJumpIfInt, 0, fin.kindReg, 0)
	dispatch := make([]int, len(fin.pending))
	for i := range fin.pending {
		f.c.step()
		dispatch[i] = f.emit(bytecode.OpJumpIfInt, 0, fin.kindReg, int32(i)+firstPendingExit)
	}
	f.emit(bytecode.OpRethrow, fin.valueReg, -1, 0)
	for i, p := range fin.pending {
		f.c.step()
		f.patch(dispatch[i])
		f.exit(p.kind, p.target, fin.valueReg)
	}
	f.patch(completed)
}

func (f *fn) addHandler(start, end, target, reg int32, finally bool) {
	f.f.Handlers = append(f.f.Handlers, bytecode.Handler{
		Start:   start,
		End:     end,
		Target:  target,
		Reg:     reg,
		Finally: finally,
		Scopes:  int32(f.withDepth),
	})
}

// stmt compiles the statement s. labels are the labels directly in front of it.
func (f *fn) stmt(s ast.Stmt, labels []string) {
	f.c.step()
	mark := f.top
	defer f.free(mark)
	f.setPos(s.Start())
	switch s.(type) {
	case *ast.IfStmt, *ast.ForStmt, *ast.ForInStmt, *ast.ForOfStmt, *ast.WhileStmt, *ast.DoWhileStmt,
		*ast.SwitchStmt, *ast.TryStmt, *ast.WithStmt:
		// The value of these statements is undefined unless a statement in them has a value.
		if f.completion >= 0 {
			f.emit(bytecode.OpLoadUndef, f.completion, 0, 0)
		}
	}
	switch s := s.(type) {
	case *ast.ExprStmt:
		if f.completion >= 0 {
			f.expr(s.Expr, f.completion)
		} else {
			f.effect(s.Expr)
		}
	case *ast.VarDecl:
		f.varDecl(s)
	case *ast.FuncDecl:
		if s.AnnexBHoist {
			f.annexBHoist(s)
		}
	case *ast.ClassDecl:
		name := s.Class.Name.Name
		t := f.newReg()
		f.class(s.Class, t, wtf8.String(name), true, -1)
		f.initBinding(s, name, t)
		f.free(t)
	case *ast.ImportDecl, *ast.ExportAllDecl:
	case *ast.ExportNamedDecl:
		if s.Decl != nil {
			f.stmt(s.Decl, nil)
		}
	case *ast.ExportDefaultDecl:
		f.exportDefault(s)
	case *ast.BlockStmt:
		f.block(s, labels)
	case *ast.EmptyStmt, *ast.DebuggerStmt:
	case *ast.IfStmt:
		no := f.jumpIfFalse(s.Test)
		f.stmt(s.Consequent, nil)
		if s.Alternate == nil {
			f.patchJumps(no)
			break
		}
		end := f.jump()
		f.patchJumps(no)
		f.stmt(s.Alternate, nil)
		f.patch(end)
	case *ast.ForStmt:
		seals := f.sealLoop(s)
		f.forStmt(s, labels)
		f.endLoop(seals)
	case *ast.ForInStmt:
		seals := f.sealLoop(s)
		f.forIn(s, labels)
		f.endLoop(seals)
	case *ast.ForOfStmt:
		seals := f.sealLoop(s)
		f.forOf(s, labels)
		f.endLoop(seals)
	case *ast.WhileStmt:
		seals := f.sealLoop(s)
		upvalMark, hoisted := f.hoistLoopUpvals(s.Test, s.Body, nil, true)
		c := f.pushLoop(labels)
		t := f.loopStart(s.Test)
		f.stmt(s.Body, nil)
		f.patchAll(c.continues)
		f.loopEnd(t, s.Test)
		f.popLoop(c)
		f.unhoistLoopUpvals(upvalMark, hoisted)
		f.endLoop(seals)
	case *ast.DoWhileStmt:
		seals := f.sealLoop(s)
		upvalMark, hoisted := f.hoistLoopUpvals(s.Test, s.Body, nil, false)
		c := f.pushLoop(labels)
		top := f.pc()
		f.stmt(s.Body, nil)
		f.patchAll(c.continues)
		// The condition throws where it is, and what follows the loop keeps the position of the
		// body.
		body := f.currentPos()
		f.setPos(s.Test.Start())
		f.loopBack(s.Test, top)
		f.setPos(body)
		f.popLoop(c)
		f.unhoistLoopUpvals(upvalMark, hoisted)
		f.endLoop(seals)
	case *ast.ReturnStmt:
		var v int32
		if s.Arg != nil {
			if f.canTailCall() {
				f.markTails(s.Arg)
			}
			awaits := f.f.IsAsync && f.f.IsGenerator
			if awaits {
				v = f.newReg()
				f.expr(s.Arg, v)
			} else {
				v = f.immediateOperand(s.Arg)
			}
			f.tails = f.tails[:0]
			if awaits {
				f.emit(bytecode.OpAwait, v, v, 0)
			}
		} else {
			v = f.newReg()
			f.emit(bytecode.OpLoadUndef, v, 0, 0)
		}
		f.exit(exitReturn, nil, v)
		f.free(mark)
	case *ast.BreakStmt:
		f.exit(exitBreak, f.findTarget(s, s.Label, false), 0)
	case *ast.ContinueStmt:
		f.exit(exitContinue, f.findTarget(s, s.Label, true), 0)
	case *ast.ThrowStmt:
		v := f.immediateOperand(s.Arg)
		f.setPos(s.Start())
		f.emit(bytecode.OpThrow, v, 0, 0)
		f.free(mark)
	case *ast.TryStmt:
		f.try(s)
	case *ast.SwitchStmt:
		f.switchStmt(s, labels)
	case *ast.LabeledStmt:
		labels = append(labels, s.Label.Name)
		switch s.Body.(type) {
		case *ast.ForStmt, *ast.ForInStmt, *ast.ForOfStmt, *ast.WhileStmt, *ast.DoWhileStmt, *ast.LabeledStmt, *ast.SwitchStmt, *ast.BlockStmt:
			f.stmt(s.Body, labels)
		default:
			c := &ctl{
				kind:   ctlLoop,
				labels: labels,
			}
			f.control = append(f.control, c)
			f.stmt(s.Body, nil)
			f.popLoop(c)
		}
	case *ast.WithStmt:
		v := f.immediateOperand(s.Object)
		f.emit(bytecode.OpWith, v, 0, 0)
		f.free(mark)
		f.withDepth++
		f.control = append(f.control, &ctl{kind: ctlWith})
		f.stmt(s.Body, nil)
		f.control = f.control[:len(f.control)-1]
		f.withDepth--
		f.emit(bytecode.OpPopScope, 0, 0, 0)
	default:
		f.c.fail(s, "unsupported statement %T", s)
	}
	f.assertTop(mark, "in stmt")
}

func (f *fn) pushLoop(labels []string) *ctl {
	c := &ctl{
		kind:   ctlLoop,
		labels: labels,
		isLoop: true,
	}
	f.control = append(f.control, c)
	return c
}

// popLoop ends the construct c: the break jumps continue here.
func (f *fn) popLoop(c *ctl) {
	f.control = f.control[:len(f.control)-1]
	f.patchAll(c.breaks)
}

func (f *fn) block(s *ast.BlockStmt, labels []string) {
	var c *ctl
	if len(labels) > 0 {
		c = &ctl{
			kind:   ctlLoop,
			labels: labels,
		}
		f.control = append(f.control, c)
	}
	scoped := f.enterScope(s.Scope, false)
	if using, async := usingKinds(f.c, s.Scope); using {
		f.disposing(async, func() {
			f.stmts(s.Body)
		})
	} else {
		f.stmts(s.Body)
	}
	if scoped {
		f.leaveScope()
	}
	if c != nil {
		f.popLoop(c)
	}
}

// annexBHoist assigns the function that the block-level declaration s declares to the
// variable of the same name of the enclosing function or script.
func (f *fn) annexBHoist(s *ast.FuncDecl) {
	name := s.Func.Name.Name
	inner, _ := f.lookupLocal(name)
	if inner == nil {
		return
	}
	if f.eval != nil && !f.f.Strict {
		if !f.eval.hoisted[name] {
			return
		}
		if f.eval.scope.VarDepth == 0 {
			f.setAnnexBGlobal(name, inner.reg)
			return
		}
		f.storeEvalVar(name, inner.reg)
		return
	}
	if outer := f.varScope.lookup(name); outer != nil {
		if outer != inner {
			f.emit(bytecode.OpMove, outer.reg, inner.reg, 0)
		}
		return
	}
	if f.isScript {
		f.setAnnexBGlobal(name, inner.reg)
	}
}

// setAnnexBGlobal assigns the register src to the global variable name of a block-level function,
// unless the top-level code found that the variable could not be declared.
func (f *fn) setAnnexBGlobal(name string, src int32) {
	j := -1
	if r, ok := f.annexBRegs[name]; ok {
		j = f.emit(bytecode.OpJumpIfNot, 0, r, 0)
	}
	f.emit(bytecode.OpSetGlobal, src, f.key(wtf8.String(name)), f.globalCache())
	if j >= 0 {
		f.patch(j)
	}
}

func (f *fn) forStmt(s *ast.ForStmt, labels []string) {
	scoped := f.enterScope(s.Scope, false)
	if using, async := usingKinds(f.c, s.Scope); using {
		f.disposing(async, func() {
			f.forLoop(s, labels, scoped)
		})
	} else {
		f.forLoop(s, labels, scoped)
	}
	if scoped {
		f.leaveScope()
	}
}

// forLoop compiles the for statement s in its scope, if scoped.
func (f *fn) forLoop(s *ast.ForStmt, labels []string, scoped bool) {
	switch init := s.Init.(type) {
	case nil:
	case *ast.VarDecl:
		if init != nil {
			f.varDecl(init)
		}
	case ast.Expr:
		f.effect(init)
	}
	if scoped && f.scope.captured {
		// The first iteration has its own copy too, apart from the closures of the
		// initializers.
		f.emit(bytecode.OpCloseUpvals, f.scope.firstReg, 0, 0)
	}
	upvalMark, hoisted := f.hoistLoopUpvals(s.Test, s.Body, s.Update, true)
	c := f.pushLoop(labels)
	t := f.loopStart(s.Test)
	f.stmt(s.Body, nil)
	f.patchAll(c.continues)
	// The update and the condition are compiled after the copy, so the closures and direct
	// evals in them are not known from the scope yet.
	if scoped && (f.scope.captured || f.c.mayCapture(s.Update) || f.c.mayCapture(s.Test)) {
		// Every iteration has its own copy of the loop variables.
		f.emit(bytecode.OpCloseUpvals, f.scope.firstReg, 0, 0)
	}
	if s.Update != nil {
		// The update throws where it is, and the rest of the loop keeps the position of the body.
		body := f.currentPos()
		f.setPos(s.Update.Start())
		f.effect(s.Update)
		f.setPos(body)
	}
	f.loopEnd(t, s.Test)
	f.popLoop(c)
	f.unhoistLoopUpvals(upvalMark, hoisted)
}

const maxHoistedUpvals = 8

// hoistLoopUpvals loads provably loop-invariant upvalues into local registers before a loop
// starts, returning the register mark and hoisted variable names for unhoistLoopUpvals.
func (f *fn) hoistLoopUpvals(test ast.Expr, body ast.Stmt, update ast.Expr, testAtEntry bool) (int32, []string) {
	if f.c.disableOpts || f.parent == nil || f.eval != nil || f.withDepth > 0 || f.loopScan.nodes >= maxLoopScanNodes {
		return f.top, nil
	}
	res := f.c.resolved
	var candidates []BindingID
	var seen map[BindingID]bool
	hasDynamic := false

	var visit func(m ast.Node) bool
	visit = func(m ast.Node) bool {
		f.loopScan.nodes++
		if hasDynamic || f.loopScan.nodes >= maxLoopScanNodes {
			return false
		}
		switch m := m.(type) {
		case *ast.Function:
			return false
		case *ast.WithStmt:
			hasDynamic = true
			return false
		case *ast.CallExpr:
			if !m.Optional {
				if id, ok := m.Callee.(*ast.Identifier); ok && id.Name == "eval" {
					hasDynamic = true
					return false
				}
			}
		case *ast.Identifier:
			bid := res.refOf(m)
			if bid == NoBinding {
				return false
			}
			rb := &res.bindings[bid]
			if int(rb.fnDepth) >= f.depth || rb.kind == bindImport || rb.flags&(bfAssigned|bfDynamic) != 0 {
				return false
			}
			if !seen[bid] {
				if seen == nil {
					seen = map[BindingID]bool{}
				}
				seen[bid] = true
				candidates = append(candidates, bid)
			}
			return false
		}
		return true
	}

	f.c.walk(test, visit)
	f.c.walk(body, visit)
	f.c.walk(update, visit)
	if hasDynamic || f.loopScan.nodes >= maxLoopScanNodes || len(candidates) == 0 {
		return f.top, nil
	}

	mark := f.top
	var hoisted []string
	for _, bid := range candidates {
		if len(hoisted) >= maxHoistedUpvals {
			break
		}
		rb := &res.bindings[bid]
		name := rb.name
		if f.dynDepth(name) > 0 {
			continue
		}
		if _, ok := f.hoistedUpvals[name]; ok {
			continue
		}
		// Check without side effects whether name resolves to a loop-invariant upvalue of f
		// before calling f.resolve, which creates upvalue entries and marks outer scopes captured.
		sym := f.c.symbol(name)
		b := sym.top
		if b == nil || b.scope == nil || b.scope.fn == f {
			continue
		}
		byVal := f.isBindingByValue(b)
		moduleConst := rb.flags&bfModule != 0 && rb.kind != bindImport && rb.flags&(bfAssigned|bfDynamic) == 0
		if !byVal && !moduleConst {
			continue
		}
		needsCheck := (ref{kind: refUpval, b: b, byValue: byVal}).needsCheck()
		if moduleConst && b.initialized && !b.tdz && !b.alwaysCheck {
			needsCheck = false
		}
		if needsCheck && (!testAtEntry || test == nil || !f.evalsUnconditionally(test, name)) {
			continue
		}
		r := f.resolve(name)
		reg := f.newReg()
		if needsCheck {
			f.emit(bytecode.OpGetUpvalChecked, reg, r.index, f.key(wtf8.String(name)))
		} else {
			f.emit(bytecode.OpGetUpval, reg, r.index, 0)
		}
		if f.hoistedUpvals == nil {
			f.hoistedUpvals = map[string]int32{}
		}
		f.hoistedUpvals[name] = reg
		hoisted = append(hoisted, name)
	}
	return mark, hoisted
}

func (f *fn) unhoistLoopUpvals(mark int32, hoisted []string) {
	for _, name := range hoisted {
		f.c.step()
		delete(f.hoistedUpvals, name)
	}
	f.free(mark)
}

// evalsUnconditionally reports whether evaluating e is guaranteed to evaluate the identifier name
// before any throwing or side-effecting operation.
func (f *fn) evalsUnconditionally(e ast.Expr, name string) bool {
	for {
		f.c.step()
		switch x := e.(type) {
		case *ast.Identifier:
			return x.Name == name
		case *ast.LogicalExpr:
			e = x.Left
		case *ast.BinaryExpr:
			if f.inert(x.Left) {
				if id, ok := x.Left.(*ast.Identifier); ok && id.Name == name {
					return true
				}
				e = x.Right
				continue
			}
			e = x.Left
		default:
			return false
		}
	}
}

// maxCopiedTest is the most nodes of a loop condition that is compiled both before and after
// the body.
const maxCopiedTest = 12

// loopTest is how a loop tests its condition, which [fn.loopStart] decides.
type loopTest struct {
	// top is where the jumps back go.
	top int32

	// exit holds the jumps out of the loop of a condition tested before the body.
	exit jumps

	// end reports whether the condition is tested after the body, where entry, unless it is -1,
	// jumps to before the first iteration.
	end   bool
	entry int

	// pos is the source position of the instructions at the start of the loop.
	pos int32
}

// loopStart compiles the start of a loop with the condition test, nil for none. A condition
// that jumps back when true is tested after the body, so that an iteration takes one jump; one
// that compiles the same twice is also tested before the body, so that entering the loop takes
// no jump.
func (f *fn) loopStart(test ast.Expr) loopTest {
	t := loopTest{
		entry: -1,
		pos:   f.currentPos(),
	}
	switch lit, _ := test.(*ast.BoolLit); {
	case test == nil || lit != nil && lit.Value:
	case !f.loopInvertible(test):
		t.top = f.pc()
		t.exit = f.jumpIfFalse(test)
		return t
	case f.c.loopTestCopyable(test):
		t.exit = f.jumpIfFalse(test)
		t.end = true
	default:
		t.entry = f.jump()
		t.end = true
	}
	t.top = f.pc()
	return t
}

// loopEnd ends the loop that loopStart started as t with the condition test.
func (f *fn) loopEnd(t loopTest, test ast.Expr) {
	if t.end {
		if t.entry >= 0 {
			f.patch(t.entry)
		}
		// The condition throws where it would at the start of the loop, and what follows the
		// loop keeps the position of the body.
		body := f.currentPos()
		f.setPos(t.pos)
		f.loopBack(test, t.top)
		f.setPos(body)
	} else {
		f.jumpTo(t.top)
	}
	f.patchJumps(t.exit)
}

// loopInvertible reports whether loopBack compiles the condition e to jumps back that are taken
// when e is true, rather than to a jump over a jump back.
func (f *fn) loopInvertible(e ast.Expr) bool {
	f.c.step()
	for {
		switch n := e.(type) {
		case *ast.BinaryExpr:
			if _, p := f.primComparison(n); p >= 0 {
				return true
			}
			if loopJumps[n.Op] != 0 {
				return true
			}
			return compareJumps[n.Op] == 0
		case *ast.LogicalExpr:
			switch n.Op {
			case ast.OpAnd:
				e = n.Right
				continue
			case ast.OpOr:
				if !f.loopInvertible(n.Right) {
					return false
				}
				e = n.Left
				continue
			}
			return true
		case *ast.UnaryExpr:
			if n.Op != ast.OpNot {
				return true
			}
			b, ok := n.Arg.(*ast.BinaryExpr)
			if !ok {
				return false
			}
			_, p := f.primComparison(b)
			return p >= 0
		case *ast.BoolLit:
			return false
		}
		return true
	}
}

// loopTestCopyable reports whether the condition e of a loop is small and made only of names,
// literals, member reads and operators, whose code can be compiled twice.
func (c *compiler) loopTestCopyable(e ast.Expr) bool {
	n := 0
	ok := true
	c.walk(e, func(m ast.Node) bool {
		n++
		switch m := m.(type) {
		case *ast.Identifier, *ast.NumberLit, *ast.StringLit, *ast.BoolLit, *ast.NullLit, *ast.BigIntLit,
			*ast.ThisExpr, *ast.MemberExpr, *ast.BinaryExpr, *ast.LogicalExpr:
		case *ast.UnaryExpr:
			ok = ok && m.Op != ast.OpDelete
		default:
			ok = false
		}
		ok = ok && n <= maxCopiedTest
		return ok
	})
	return ok
}

// bindLoopVar stores the register v to the variable of a for-in or for-of loop.
func (f *fn) bindLoopVar(decl *ast.VarDecl, target ast.Pattern, v int32) {
	if decl != nil {
		if decl.Kind == ast.DeclUsing || decl.Kind == ast.DeclAwaitUsing {
			d := &decl.Decls[0]
			f.initUsing(d, decl.Kind, d.Target.(*ast.Identifier).Name, v)
			return
		}
		f.destructure(decl.Decls[0].Target, v, declMode(decl.Kind))
		return
	}
	f.destructure(target, v, patAssign)
}

func (f *fn) forIn(s *ast.ForInStmt, labels []string) {
	mark := f.top
	defer f.free(mark)
	it := f.newReg()
	{
		// The loop variables are in their dead zone while the object expression is evaluated.
		scoped := f.enterScope(s.Scope, false)
		if s.Decl != nil && s.Decl.Kind == ast.DeclVar && s.Decl.Decls[0].Init != nil {
			f.varDecl(s.Decl)
		}
		src := f.immediateOperand(s.Right)
		f.emit(bytecode.OpForIn, it, src, 0)
		if scoped {
			f.leaveScope()
		}
	}
	c := f.pushLoop(labels)
	top := f.pc()
	scoped := f.enterScope(s.Scope, false)
	v := f.newReg()
	next := f.emit(bytecode.OpForInNext, v, it, 0)
	f.bindLoopVar(s.Decl, s.Target, v)
	f.stmt(s.Body, nil)
	f.patchAll(c.continues)
	if scoped {
		f.leaveScope()
	}
	f.jumpTo(top)
	f.patchC(next)
	f.popLoop(c)
}

func (f *fn) forOf(s *ast.ForOfStmt, labels []string) {
	mark := f.top
	defer f.free(mark)
	it := f.newRegs(2)
	{
		scoped := f.enterScope(s.Scope, false)
		src := f.immediateOperand(s.Right)
		kind := int32(bytecode.IterSync)
		if s.Await {
			kind = bytecode.IterAsync
		}
		f.emit(bytecode.OpGetIterator, it, src, kind)
		if scoped {
			f.leaveScope()
		}
	}
	if s.Await {
		f.forAwaitOf(s, labels, it)
		return
	}
	c := f.pushLoop(labels)
	c.hasIter = true
	c.reg = it
	c.valueReg = f.newReg()
	top := f.pc()
	base := f.top
	scoped := f.enterScope(s.Scope, false)
	v := f.forOfValueReg(s.Decl, c.valueReg)
	pair := -1
	if a, b, ok := f.pairTargets(s); ok {
		// The step for the binding [a, b] skips the value and its destructuring below when it can.
		pair = f.emit(bytecode.OpIterNextPair, a, it, 0)
		f.emit(bytecode.OpExtra, b, 0, 0)
	}
	next := f.emit(bytecode.OpIterNext, v, it, 0)
	start := f.pc()
	if body := f.loopBody(s, v); pair >= 0 {
		f.f.Code[pair].C = body
	}
	f.patchAll(c.continues)
	if scoped {
		f.leaveScope()
	}
	end := f.pc()
	f.jumpTo(top)

	// An exception in the body closes the iterator.
	exc := f.newReg()
	f.addHandler(start, end, f.pc(), exc, true)
	f.emit(bytecode.OpCloseUpvals, base, 0, 0)
	f.emit(bytecode.OpIterClose, it, exc, 0)
	f.emit(bytecode.OpRethrow, exc, -1, 0)

	f.endForOf(c, next)
}

// forOfValueReg selects the destination of the iterator step. An exhausted
// step can write directly to a binding whose scope ends with the iteration.
func (f *fn) forOfValueReg(decl *ast.VarDecl, scratch int32) int32 {
	if decl != nil && (decl.Kind == ast.DeclLet || decl.Kind == ast.DeclConst) {
		if r := f.targetReg(decl.Decls[0].Target, patInit); r >= 0 {
			return r
		}
	}
	return scratch
}

// loopBody compiles one iteration of the for-of or for-await statement s for the value v, and
// returns where the body starts after the binding, or -1 when the iteration disposes resources.
func (f *fn) loopBody(s *ast.ForOfStmt, v int32) int32 {
	if using, async := usingKinds(f.c, s.Scope); using {
		f.disposing(async, func() {
			f.bindLoopVar(s.Decl, s.Target, v)
			f.stmt(s.Body, nil)
		})
		return -1
	}
	f.bindLoopVar(s.Decl, s.Target, v)
	body := f.pc()
	f.stmt(s.Body, nil)
	return body
}

// pairTargets returns the registers that the binding of the for-of statement s writes, when the
// binding destructures exactly two elements and writes each to a register as it is.
func (f *fn) pairTargets(s *ast.ForOfStmt) (a, b int32, ok bool) {
	target, mode := s.Target, patAssign
	if d := s.Decl; d != nil {
		if d.Kind == ast.DeclUsing || d.Kind == ast.DeclAwaitUsing {
			return -1, -1, false
		}
		target, mode = d.Decls[0].Target, declMode(d.Kind)
	}
	p, isArray := target.(*ast.ArrayPattern)
	if !isArray || len(p.Elements) != 2 {
		return -1, -1, false
	}
	x, okX := p.Elements[0].(*ast.Identifier)
	y, okY := p.Elements[1].(*ast.Identifier)
	if !okX || !okY {
		return -1, -1, false
	}
	a, b = f.targetReg(x, mode), f.targetReg(y, mode)
	return a, b, a >= 0 && b >= 0
}

// forAwaitOf compiles the loop of a for-await statement over the async iterator it, it+1.
func (f *fn) forAwaitOf(s *ast.ForOfStmt, labels []string, it int32) {
	c := f.pushLoop(labels)
	c.hasIter = true
	c.asyncIter = true
	c.reg = it
	c.valueReg = f.newReg()
	top := f.pc()
	base := f.top
	scoped := f.enterScope(s.Scope, false)
	v := f.forOfValueReg(s.Decl, c.valueReg)
	call := f.newRegs(2)
	f.emit(bytecode.OpMove, call, it+1, 0)
	f.emit(bytecode.OpMove, call+1, it, 0)
	f.emit(bytecode.OpCall, call, call, 0)
	f.emit(bytecode.OpAwait, call, call, 0)
	next := f.emit(bytecode.OpIterResultValue, v, call, 0)
	f.free(call)
	start := f.pc()
	f.loopBody(s, v)
	f.patchAll(c.continues)
	if scoped {
		f.leaveScope()
	}
	end := f.pc()
	f.jumpTo(top)

	// An exception in the body closes the iterator. An exception of closing it is dropped,
	// unless the generator is returning, which the exception then replaces.
	exc := f.newReg()
	f.addHandler(start, end, f.pc(), exc, true)
	f.emit(bytecode.OpCloseUpvals, base, 0, 0)
	closeExc := f.newReg()
	closeStart := f.pc()
	f.asyncIterClose(it)
	closeEnd := f.pc()
	f.emit(bytecode.OpRethrow, exc, -1, 0)
	f.addHandler(closeStart, closeEnd, f.pc(), closeExc, false)
	f.emit(bytecode.OpRethrow, exc, closeExc, 0)

	f.endForOf(c, next)
}

func (f *fn) switchStmt(s *ast.SwitchStmt, labels []string) {
	mark := f.top
	defer f.free(mark)
	d := f.heldOperand(s.Discriminant, func(name string) bool {
		for i := range s.Cases {
			if f.clobbers(name, s.Cases[i].Test) {
				return true
			}
		}
		return false
	})
	c := &ctl{
		kind:     ctlLoop,
		labels:   labels,
		isSwitch: true,
	}
	f.control = append(f.control, c)
	scoped := f.enterScope(s.Scope, true)

	jumps := make([]int, len(s.Cases))
	def := -1
	for i := range s.Cases {
		f.c.step()
		cs := &s.Cases[i]
		if cs.Test == nil {
			def = i
			continue
		}
		mark := f.top
		if k, isNum := numberLit(cs.Test); isNum {
			jumps[i] = f.emit(bytecode.OpJumpNotSNeK, 0, d, f.constNum(k))
		} else {
			jumps[i] = f.emit(bytecode.OpJumpNotSNe, 0, d, f.immediateOperand(cs.Test))
		}
		f.free(mark)
	}
	miss := f.jump()
	for i := range s.Cases {
		f.c.step()
		if i == def {
			f.patch(miss)
			miss = -1
		} else {
			f.patch(jumps[i])
		}
		f.stmts(s.Cases[i].Body)
	}
	if miss >= 0 {
		f.patch(miss)
	}
	if scoped {
		f.leaveScope()
	}
	f.popLoop(c)
}

func (f *fn) try(s *ast.TryStmt) {
	mark := f.top
	defer f.free(mark)
	var fin *ctl
	if s.Finalizer != nil {
		fin = f.newFinally()
		f.control = append(f.control, fin)
	}
	base := f.top
	start := f.pc()
	if s.Handler != nil {
		f.catchDepth++
	}
	f.block(s.Block, nil)
	if s.Handler != nil {
		f.catchDepth--
	}
	end := f.pc()

	var done []int
	if s.Handler != nil {
		done = append(done, f.jump())
		sc := f.pushScope()
		f.control = append(f.control, &ctl{
			kind: ctlScope,
			reg:  sc.firstReg,
		})
		exc := f.newReg()
		f.addHandler(start, end, f.pc(), exc, false)
		f.emit(bytecode.OpCloseUpvals, base, 0, 0)
		if s.Param != nil {
			if s.CatchScope != nil {
				_, simple := s.Param.(*ast.Identifier)
				for _, d := range s.CatchScope.Decls {
					f.c.step()
					b := f.declare(d.Name, bindLet)
					b.id = f.c.resolved.bindingOf(s.CatchScope, d.Name, false)
					b.catch = simple
					if !simple {
						b.tdz = true
						f.emit(bytecode.OpLoadTDZ, b.reg, 0, 0)
					}
				}
			}
			f.destructure(s.Param, exc, patInit)
		}
		if f.completion >= 0 {
			// The value of the statement is undefined unless the catch block has a value.
			f.emit(bytecode.OpLoadUndef, f.completion, 0, 0)
		}
		f.block(s.Handler, nil)
		f.leaveScope()
	}
	if fin == nil {
		f.patchAll(done)
		return
	}

	f.control = f.control[:len(f.control)-1]
	f.enterFinally(fin, start, done)
	saved := f.completion
	if saved >= 0 {
		// The value of a finally block is the value of the statement only when the block
		// breaks or continues.
		f.completion = f.newReg()
		f.emit(bytecode.OpLoadUndef, f.completion, 0, 0)
		f.control = append(f.control, &ctl{
			kind:     ctlFinalizer,
			reg:      f.completion,
			valueReg: saved,
		})
	}
	f.block(s.Finalizer, nil)
	if saved >= 0 {
		f.control = f.control[:len(f.control)-1]
	}
	f.completion = saved
	f.leaveFinally(fin)
}

// canTailCall reports whether a call that ends a return statement or the body of an arrow
// function at the current point is in tail position, as IsInTailPosition defines it.
func (f *fn) canTailCall() bool {
	if !f.f.Strict || f.f.IsGenerator || f.f.IsAsync || f.node == nil || f.node.ClassConstructor || f.node.FieldInit || f.catchDepth > 0 {
		return false
	}
	for _, c := range f.control {
		if c.hasIter {
			return false
		}
		// A finally block, or using declarations that precede the call.
		if c.kind == ctlFinally && (c.disposes == nil || c.disposes.used) {
			return false
		}
	}
	return true
}

// markTails records the calls in tail position of e, an expression in tail position.
func (f *fn) markTails(e ast.Expr) {
	f.c.step()
	switch e := e.(type) {
	case *ast.CallExpr:
		if _, ok := e.Callee.(*ast.SuperExpr); !ok {
			f.tails = append(f.tails, e)
		}
	case *ast.TaggedTemplate:
		f.tails = append(f.tails, e)
	case *ast.CondExpr:
		f.markTails(e.Consequent)
		f.markTails(e.Alternate)
	case *ast.LogicalExpr:
		f.markTails(e.Right)
	case *ast.SequenceExpr:
		f.markTails(e.Exprs[len(e.Exprs)-1])
	case *ast.OptionalChain:
		if c, ok := e.Expr.(*ast.CallExpr); ok {
			f.tails = append(f.tails, c)
		}
	}
}

// isTail reports whether the call e is in tail position.
func (f *fn) isTail(e ast.Expr) bool {
	return len(f.tails) > 0 && slices.Contains(f.tails, e)
}
