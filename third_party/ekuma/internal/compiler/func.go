// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler

import (
	"slices"

	"github.com/hajimehoshi/ekuma/internal/ast"
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// closure compiles the function node and emits the creation of its closure into dst.
// name is the value of the name property.
func (f *fn) closure(node *ast.Function, dst int32, name wtf8.String) {
	p := f.c.compileFunction(f, node, name, nil)
	f.f.Protos = append(f.f.Protos, p)
	f.emit(bytecode.OpClosure, dst, int32(len(f.f.Protos)-1), 0)
	f.captureScopes(dst)
}

// forwardsArguments reports whether f can forward its arguments, and read their count and
// elements, from its parameter registers. alias is the name of a variable that a declaration at
// the top level of the body initializes with arguments and that the reads can go through, or "".
func (f *fn) forwardsArguments() (alias string, ok bool) {
	node := f.node
	// The parameter registers hold the arguments only while no parameter code has run.
	if !node.SimpleParams {
		return "", false
	}
	for _, p := range node.Params {
		f.c.step()
		// A var or function declaration of a parameter's name assigns to the parameter.
		if name := p.(*ast.Identifier).Name; f.assigns(name) || f.redeclares(name) {
			return "", false
		}
	}
	for _, d := range node.Scope.Decls {
		f.c.step()
		if d.Name == "arguments" {
			return "", false
		}
	}

	aliasVar, aliasInit := argumentsAlias(f.c, node)
	// allowed holds the identifiers that can stand for the arguments: references to arguments in
	// a forwarding position, references to arguments or to the alias that are the object of a
	// read of length or of a computed key, and the identifiers of the alias declaration.
	allowed := map[*ast.Identifier]bool{}
	if aliasVar != nil {
		allowed[aliasVar] = true
		allowed[aliasInit] = true
	}
	// notRead holds the member expressions that can be more than a read of their property:
	// assignment targets, operands of updates and delete, and callees, tags and decorators
	// that receive their object as this. Every member expression of a target counts.
	notRead := map[*ast.MemberExpr]bool{}
	markCallee := func(e ast.Expr) {
		if m, _ := callMember(e); m != nil {
			notRead[m] = true
		}
	}
	markNotRead := func(n ast.Node) {
		f.c.walk(n, func(n ast.Node) bool {
			if m, isMember := n.(*ast.MemberExpr); isMember {
				notRead[m] = true
			}
			return true
		})
	}
	// The registers of a generator or an async function do not live on the stack, where a read
	// finds the arguments.
	reads := !node.Generator && !node.Async
	ok = true
	depth := 0
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Function:
			if n == node {
				return true
			}
			if !n.Arrow {
				// The function has arguments of its own. An alias is not taken in a function
				// with nested functions, which could capture it or, as declarations of its
				// name, assign to it.
				if aliasVar != nil {
					ok = false
				}
				return false
			}
			// The arguments of an arrow function are those of the enclosing function,
			// but forwarding uses the arguments of the running function.
			depth++
			for _, p := range n.Params {
				f.c.walk(p, visit)
			}
			for _, s := range n.Body {
				f.c.walk(s, visit)
			}
			f.c.walk(n.ExprBody, visit)
			depth--
			return false
		case *ast.WithStmt:
			f.c.walk(n.Object, visit)
			// The with object can supply the arguments binding in the body.
			depth++
			f.c.walk(n.Body, visit)
			depth--
			return false
		case *ast.CallExpr:
			if depth == 0 {
				if id := forwardedArgument(n); id != nil {
					allowed[id] = true
				}
			}
			markCallee(n.Callee)
		case *ast.TaggedTemplate:
			markCallee(n.Tag)
		case *ast.Class:
			for _, d := range n.Decorators {
				f.c.step()
				markCallee(d)
			}
			for i := range n.Members {
				f.c.step()
				for _, d := range n.Members[i].Decorators {
					f.c.step()
					markCallee(d)
				}
			}
		case *ast.AssignExpr:
			markNotRead(n.Target)
		case *ast.UpdateExpr:
			markNotRead(n.Arg)
		case *ast.UnaryExpr:
			if n.Op == ast.OpDelete {
				markNotRead(n.Arg)
			}
		case *ast.ForInStmt:
			markNotRead(n.Target)
		case *ast.ForOfStmt:
			markNotRead(n.Target)
		case *ast.MemberExpr:
			id, isID := n.Object.(*ast.Identifier)
			if !isID || depth > 0 || !reads || n.Optional || notRead[n] {
				break
			}
			isArgs := id.Name == "arguments"
			// The alias holds the arguments after its initializer, which is in a statement of
			// the top level of the body.
			isAlias := aliasVar != nil && id.Name == aliasVar.Name && id.Start() >= aliasInit.End()
			if !isArgs && !isAlias {
				break
			}
			if !n.Computed {
				if p, named := n.Property.(*ast.Identifier); named && p.Name == "length" {
					allowed[id] = true
				}
				break
			}
			// The alias is not taken for a constant key other than length or an index, which a
			// read of the object finds through an inline cache.
			if s, isString := n.Property.(*ast.StringLit); isAlias && isString && s.Value != "length" {
				if _, isIndex := int32Index(s.Value); !isIndex {
					break
				}
			}
			allowed[id] = true
		case *ast.Identifier:
			if (n.Name == "arguments" || aliasVar != nil && n.Name == aliasVar.Name) && !allowed[n] {
				ok = false
			}
		}
		return ok
	}
	f.c.walk(node, visit)
	if !ok {
		return "", false
	}
	if aliasVar != nil {
		alias = aliasVar.Name
	}
	return alias, true
}

// argumentsAlias finds the first declarator of a var, let or const declaration at the top level
// of the body of node that initializes a variable with arguments. It returns the variable and the
// initializer, or nils when there is none.
func argumentsAlias(c *compiler, node *ast.Function) (variable, init *ast.Identifier) {
	for _, s := range node.Body {
		c.step()
		d, ok := s.(*ast.VarDecl)
		if !ok || d.Kind != ast.DeclVar && d.Kind != ast.DeclLet && d.Kind != ast.DeclConst {
			continue
		}
		for i := range d.Decls {
			c.step()
			v, isID := d.Decls[i].Target.(*ast.Identifier)
			if in, ok := d.Decls[i].Init.(*ast.Identifier); isID && ok && in.Name == "arguments" {
				return v, in
			}
		}
	}
	return nil, nil
}

// mappedArguments returns the operand of OpArguments that says whether
// the arguments object of the function node is mapped to its parameters.
func mappedArguments(node *ast.Function) int32 {
	if !node.Strict && node.SimpleParams {
		return 1
	}
	return 0
}

// isSuperCallee reports whether the callee e is super or a property of super.
func isSuperCallee(e ast.Expr) bool {
	if m, ok := e.(*ast.MemberExpr); ok {
		e = m.Object
	}
	_, ok := e.(*ast.SuperExpr)
	return ok
}

func (c *compiler) compileFunction(parent *fn, node *ast.Function, name wtf8.String, sourceNode ast.Node) *bytecode.Func {
	if sourceNode == nil {
		sourceNode = node
	}
	f := c.newFn(parent, node, name)
	b := f.f
	b.Strict = node.Strict
	b.IsArrow = node.Arrow
	b.IsGenerator = node.Generator
	b.IsAsync = node.Async
	b.IsMethod = node.Method || node.Getter || node.Setter
	b.IsClassConstructor = node.ClassConstructor
	b.IsDerived = node.DerivedConstructor
	b.IsConstructor = node.ClassConstructor ||
		!(node.Arrow || node.Generator || node.Async || node.Method || node.Getter || node.Setter || node.FieldInit || node.StaticBlock)
	b.Length = node.Length
	detached := c.attachSource(b, parent, sourceNode)
	f.setPos(node.Start())

	hasParamExprs := c.hasParamExprs(node)
	needsArgs := hasParamExprs || !bodyDeclaresArguments(c, node)
	if needsArgs && node.UsesArguments && mappedArguments(node) != 0 {
		// The arguments object can change the parameters.
		for _, p := range node.Params {
			c.step()
			if id, ok := p.(*ast.Identifier); ok {
				if f.mutated == nil {
					f.mutated = map[string]bool{}
				}
				f.mutated[id.Name] = true
			}
		}
	}
	f.anyMutated = node.Scope.ContainsDirectEval

	// A non-strict function that calls eval directly has a dynamic scope for the variables that
	// eval code declares. Only parameter expressions need a scope separate from the body.
	sloppyEval := node.HasDirectEval && !node.Strict
	evalInParams := sloppyEval && hasParamExprs && f.c.hasDirectEval(evalOwn, paramNodes(c, node.Params)...)
	evalInBody := sloppyEval && f.c.hasDirectEval(evalOwn, bodyNodes(c, node)...)
	if evalInParams || !hasParamExprs && evalInBody {
		f.pushEvalScope()
		f.scope.withs = f.withDepth
	}

	// The parameters are the first registers.
	nparams := len(node.Params)
	var rest *ast.RestElement
	if nparams > 0 {
		if r, ok := node.Params[nparams-1].(*ast.RestElement); ok {
			rest = r
			nparams--
		}
	}
	b.NumParams = nparams
	// The legacy arguments accessor reads these slots throughout the call.
	// For unmapped arguments they must retain the original values.
	keepRawParamSlots := !node.SimpleParams && b.LegacyCallerArguments()
	slots := f.newRegs(nparams)
	if node.SimpleParams {
		for i, p := range node.Params[:nparams] {
			c.step()
			// With duplicate names, the last parameter wins.
			name := p.(*ast.Identifier).Name
			if prev := f.scope.lookup(name); prev != nil && prev.reg >= slots {
				if b.ShadowedParams == nil {
					b.ShadowedParams = make([]bool, nparams)
				}
				b.ShadowedParams[prev.reg-slots] = true
			}
			pb := f.declareAt(name, bindVar, slots+int32(i))
			pb.id = c.resolved.bindingOf(node.Scope, name, true)
			pb.initialized = true
		}
	}
	// The parameters of a list that is not simple are in their temporal dead zone until bound.
	// A binding that a nested function can capture before then holds the TDZ marker. Any other
	// access before then is known at compile time.
	var early map[string]bool
	paramTDZ := func(pb *binding) {
		pb.tdz = true
		if early[pb.name] {
			f.emit(bytecode.OpLoadTDZ, pb.reg, 0, 0)
		} else {
			pb.unset = true
		}
	}
	if !node.SimpleParams {
		early = f.c.earlyCaptures(node.Params)
		if node.Scope.ContainsDirectEval && f.c.hasDirectEval(evalAll, paramNodes(c, node.Params)...) {
			// Eval code can see any parameter before it is bound.
			for _, p := range node.Params {
				f.c.patternNames(p, func(id *ast.Identifier) {
					early[id.Name] = true
				})
			}
		}
		for i, p := range node.Params[:nparams] {
			c.step()
			id, ok := p.(*ast.Identifier)
			if !ok {
				if a, isAssign := p.(*ast.AssignPattern); isAssign {
					id, ok = a.Target.(*ast.Identifier)
				}
			}
			if !ok {
				continue
			}
			var pb *binding
			if keepRawParamSlots || early[id.Name] {
				pb = f.declare(id.Name, bindVar)
			} else {
				pb = f.declareAt(id.Name, bindVar, slots+int32(i))
			}
			pb.id = c.resolved.bindingOf(node.Scope, id.Name, true)
			paramTDZ(pb)
		}
	}

	var paramNames map[string]bool
	if !node.SimpleParams {
		paramNames = map[string]bool{}
		for _, p := range node.Params {
			f.c.patternNames(p, func(id *ast.Identifier) {
				paramNames[id.Name] = true
			})
		}
	}

	// argsAlias is the name of the variable that reads of the forwarded arguments can go through.
	var argsAlias string

	// The values that the engine provides. An arrow function uses those of the enclosing function.
	if !node.Arrow {
		if node.UsesThis || node.DerivedConstructor || node.ClassConstructor || node.HasDirectEval {
			this := f.declare("this", bindPseudo)
			switch {
			case node.DerivedConstructor:
				this.tdz = true
				this.alwaysCheck = true
				f.emit(bytecode.OpLoadTDZ, this.reg, 0, 0)
			case node.Strict:
				f.emit(bytecode.OpLoadThis, this.reg, 0, 0)
				this.initialized = true
			default:
				f.emit(bytecode.OpLoadThisSloppy, this.reg, 0, 0)
				this.initialized = true
			}
		}
		if node.UsesNewTarget || node.UsesSuperCall || node.DerivedConstructor || node.HasDirectEval {
			nt := f.declare("new.target", bindPseudo)
			nt.initialized = true
			f.emit(bytecode.OpLoadNewTarget, nt.reg, 0, 0)
		}
		if node.UsesSuperProperty || node.HasDirectEval && (node.Method || node.FieldInit || node.StaticBlock) {
			home := f.declare("%home", bindPseudo)
			home.initialized = true
			f.emit(bytecode.OpLoadHome, home.reg, 0, 0)
		}
		if node.UsesSuperCall || node.ClassConstructor {
			callee := f.declare("%callee", bindPseudo)
			callee.initialized = true
			f.emit(bytecode.OpLoadCallee, callee.reg, 0, 0)
			if node.ClassConstructor && !node.DerivedConstructor {
				// The fields of a base class are initialized before the parameters.
				this, _ := f.lookupLocal("this")
				f.emit(bytecode.OpInitFields, callee.reg, this.reg, 0)
			}
		}
		if needsArgs && (node.UsesArguments || node.HasDirectEval && !node.FieldInit && !node.StaticBlock) {
			if f.scope.lookup("arguments") == nil && !paramNames["arguments"] {
				forwards := false
				if !node.Scope.ContainsDirectEval {
					argsAlias, forwards = f.forwardsArguments()
				}
				switch {
				case forwards:
					f.forwardedArgs = f.declare("arguments", bindVar)
				case !node.UsesArguments && mappedArguments(node) != 0 &&
					!f.c.arrowsHaveDirectEval(node):
					// Only the direct evals of the function itself can see the arguments object,
					// which the first of them that needs it creates.
					args := f.declare("arguments", bindVar)
					f.emit(bytecode.OpLoadTDZ, args.reg, 0, 0)
					f.lazyArgs = args
				default:
					args := f.declare("arguments", bindVar)
					f.emit(bytecode.OpArguments, args.reg, mappedArguments(node), 0)
				}
				b.NeedsExtra = true
			}
		}
	}

	// Parameter expressions can see the name of a function expression but not body declarations.
	selfName := node.Name != nil && c.isExpression[node]
	paramScope := f.scope
	if hasParamExprs {
		if selfName {
			selfName = false
			if n := node.Name.Name; !paramNames[n] && n != "arguments" {
				sc := f.scope
				if evalInParams {
					// The variables that the direct evals of the parameters declare shadow
					// the name, so the name lives in a scope outside that of OpEvalScope.
					sc = &scope{
						fn:       f,
						parent:   f.scope.parent,
						firstReg: f.top,
						withs:    f.scope.withs - 1,
					}
					f.scope.parent = sc
				}
				self := c.newBinding()
				self.name = n
				self.reg = f.newReg()
				self.kind = bindFuncName
				self.id = c.resolved.funcNameBinding(node)
				sc.bind(c.symbol(n), self)
				self.initialized = true
				f.emit(bytecode.OpLoadCallee, self.reg, 0, 0)
			}
		}
		// The registers of the body's declarations are reserved before the parameter code
		// so that they start cleared.
		f.varScope = &scope{
			fn:       f,
			parent:   paramScope,
			firstReg: f.top,
			withs:    f.withDepth,
		}
		if evalInBody {
			f.varScope.withs++
		}
		f.scope = f.varScope
	}

	// The variables and functions of the body.
	var funcs map[string]*ast.Function
	var funcOrder []string
	var lexicals []*binding
	for _, d := range node.Scope.Decls {
		c.step()
		switch d.Kind {
		case ast.DeclAnnexBVar:
			// A block-level function is not hoisted over a parameter of the same name.
			if paramNames[d.Name] {
				break
			}
			b := f.declare(d.Name, bindVar)
			b.id = c.resolved.bindingOf(node.Scope, d.Name, false)
		case ast.DeclVar:
			b := f.declare(d.Name, bindVar)
			b.id = c.resolved.bindingOf(node.Scope, d.Name, false)
		case ast.DeclFunction:
			if funcs == nil {
				funcs = map[string]*ast.Function{}
			}
			if _, ok := funcs[d.Name]; !ok {
				funcOrder = append(funcOrder, d.Name)
			}
			funcs[d.Name] = d.Func
			b := f.declare(d.Name, bindVar)
			b.id = c.resolved.bindingOf(node.Scope, d.Name, false)
		case ast.DeclLet, ast.DeclConst, ast.DeclClass, ast.DeclUsing, ast.DeclAwaitUsing:
			kind := bindLet
			switch d.Kind {
			case ast.DeclConst, ast.DeclUsing, ast.DeclAwaitUsing:
				kind = bindConst
			case ast.DeclClass:
				kind = bindClass
			}
			lb := f.declare(d.Name, kind)
			lb.id = c.resolved.bindingOf(node.Scope, d.Name, false)
			lb.tdz = true
			lexicals = append(lexicals, lb)
		}
	}
	if argsAlias != "" {
		f.argsAlias, _ = f.lookupLocal(argsAlias)
	}
	// Parameters that are patterns or have defaults bind after the registers above are
	// reserved, because their code can contain closures that capture any of them.
	if !node.SimpleParams {
		if hasParamExprs {
			f.varScope.close()
			f.scope = paramScope
		}
		for _, p := range node.Params {
			switch p := p.(type) {
			case *ast.Identifier:
				continue
			case *ast.AssignPattern:
				if _, ok := p.Target.(*ast.Identifier); ok {
					continue
				}
			}
			f.c.patternNames(p, func(id *ast.Identifier) {
				pb := f.declare(id.Name, bindVar)
				pb.id = c.resolved.bindingOf(node.Scope, id.Name, true)
				paramTDZ(pb)
			})
		}
		for i, p := range node.Params[:nparams] {
			slot := slots + int32(i)
			switch p := p.(type) {
			case *ast.Identifier:
				f.initBinding(p, p.Name, slot)
			case *ast.AssignPattern:
				if id, ok := p.Target.(*ast.Identifier); ok && !keepRawParamSlots {
					skip := f.emit(bytecode.OpJumpIfNotUndef, 0, slot, 0)
					if f.singleWrite(p.Default) {
						f.named(p.Default, slot, wtf8.String(id.Name))
					} else {
						t := f.newReg()
						f.named(p.Default, t, wtf8.String(id.Name))
						f.emit(bytecode.OpMove, slot, t, 0)
						f.free(t)
					}
					f.patch(skip)
					f.initBinding(id, id.Name, slot)
					break
				}
				f.destructure(p, slot, patInit)
			default:
				f.destructure(p, slot, patInit)
			}
		}
	}
	if rest != nil {
		b.NeedsExtra = true
		t := f.newReg()
		f.emit(bytecode.OpRestArgs, t, int32(nparams), 0)
		f.destructure(rest.Target, t, patInit)
		f.free(t)
	}
	if hasParamExprs {
		if evalInBody {
			f.pushEvalScope()
		}
		// A variable of the body starts with the value of the parameter of the same name.
		f.scope = f.varScope
		f.varScope.reopen()
		var moved map[string]bool
		for _, d := range node.Scope.Decls {
			c.step()
			if d.Kind != ast.DeclVar && d.Kind != ast.DeclAnnexBVar || funcs[d.Name] != nil || moved[d.Name] {
				continue
			}
			vb := f.varScope.lookup(d.Name)
			if vb == nil {
				continue
			}
			if pb := paramScope.lookup(d.Name); pb != nil && pb.kind == bindVar {
				f.emit(bytecode.OpMove, vb.reg, pb.reg, 0)
				if moved == nil {
					moved = map[string]bool{}
				}
				moved[d.Name] = true
			}
		}
	}
	if selfName {
		if f.scope.lookup(node.Name.Name) == nil {
			sc := f.scope
			if evalInBody {
				// The variables that the direct evals declare shadow the name, so the name
				// lives in a scope outside that of OpEvalScope.
				sc = &scope{
					fn:       f,
					parent:   f.scope.parent,
					firstReg: f.top,
					withs:    f.scope.withs - 1,
				}
				f.scope.parent = sc
			}
			self := c.newBinding()
			self.name = node.Name.Name
			self.reg = f.newReg()
			self.kind = bindFuncName
			sc.bind(c.symbol(self.name), self)
			self.initialized = true
			f.emit(bytecode.OpLoadCallee, self.reg, 0, 0)
		}
	}
	b.NumClear = int(f.top)
	for _, lb := range lexicals {
		c.step()
		f.emit(bytecode.OpLoadTDZ, lb.reg, 0, 0)
	}
	for _, fname := range funcOrder {
		c.step()
		fb, _ := f.lookupLocal(fname)
		f.closure(funcs[fname], fb.reg, wtf8.String(fname))
	}
	if node.Generator {
		f.emit(bytecode.OpInitialYield, 0, 0, 0)
	}

	if node.ExprBody != nil {
		mark := f.top
		t := f.newReg()
		if name, ok := c.fieldNames[node]; ok {
			f.named(node.ExprBody, t, name)
		} else if name, ok := c.fieldKeys[node]; ok {
			k := f.newReg()
			f.loadVar(name, k, false)
			f.namedByKey(node.ExprBody, t, k)
		} else {
			if f.canTailCall() {
				f.markTails(node.ExprBody)
			}
			f.expr(node.ExprBody, t)
			f.tails = f.tails[:0]
		}
		f.emit(bytecode.OpReturn, t, 0, 0)
		f.free(mark)
	} else {
		if using, async := usingKinds(c, node.Scope); using {
			f.disposing(async, func() {
				f.stmts(node.Body)
			})
		} else {
			f.stmts(node.Body)
		}
		if node.DerivedConstructor {
			t := f.newReg()
			f.emit(bytecode.OpLoadUndef, t, 0, 0)
			this, _ := f.lookupLocal("this")
			f.emit(bytecode.OpReturnDerived, t, this.reg, 0)
			f.free(t)
		} else if !f.endsWithFlowEnd() {
			f.emit(bytecode.OpReturnUndef, 0, 0, 0)
		} else {
			for len(f.f.Positions) > 0 && int(f.f.Positions[len(f.f.Positions)-1].PC) >= len(f.f.Code) {
				f.c.step()
				f.f.Positions = f.f.Positions[:len(f.f.Positions)-1]
			}
		}
	}
	out := f.finish()
	if detached {
		c.detachFuncStrings(out)
	}
	return out
}

// endsWithFlowEnd reports whether the last emitted instruction has [bytecode.FlowEnd] and the
// position immediately after it is neither a jump target nor an exception handler target.
func (f *fn) endsWithFlowEnd() bool {
	code := f.f.Code
	if len(code) == 0 || code[len(code)-1].Op.Flow() != bytecode.FlowEnd {
		return false
	}
	endPC := int32(len(code))
	for _, h := range f.f.Handlers {
		f.c.step()
		if h.Target == endPC {
			return false
		}
	}
	for pc := 0; pc < len(code); pc = bytecode.NextPC(code, pc) {
		f.c.step()
		ops := code[pc].Op.Operands()
		if mask := ops.TargetMask(); mask != 0 {
			for _, t := range targetsOf(code, pc, ops.Extra, mask) {
				if t < 0 {
					break
				}
				if t == endPC {
					return false
				}
			}
		}
	}
	return true
}

// paramNodes returns the parameters params as nodes.
func paramNodes(c *compiler, params []ast.Pattern) []ast.Node {
	nodes := make([]ast.Node, len(params))
	for i, p := range params {
		c.step()
		nodes[i] = p
	}
	return nodes
}

// bodyNodes returns the body of the function node as nodes.
func bodyNodes(c *compiler, node *ast.Function) []ast.Node {
	nodes := make([]ast.Node, 0, len(node.Body)+1)
	for _, s := range node.Body {
		c.step()
		nodes = append(nodes, s)
	}
	if node.ExprBody != nil {
		nodes = append(nodes, node.ExprBody)
	}
	return nodes
}

func (c *compiler) hasParamExprs(node *ast.Function) bool {
	return !node.SimpleParams && slices.ContainsFunc(node.Params, c.patternHasExpr)
}

// patternHasExpr reports whether the binding pattern p contains a default value or a computed key.
func (c *compiler) patternHasExpr(p ast.Pattern) bool {
	c.step()
	switch p := p.(type) {
	case *ast.AssignPattern:
		return true
	case *ast.RestElement:
		return c.patternHasExpr(p.Target)
	case *ast.ArrayPattern:
		for _, e := range p.Elements {
			if e != nil && c.patternHasExpr(e) {
				return true
			}
		}
	case *ast.ObjectPattern:
		for _, pp := range p.Properties {
			if pp.Computed || c.patternHasExpr(pp.Value) {
				return true
			}
		}
		if p.Rest != nil {
			return c.patternHasExpr(p.Rest)
		}
	}
	return false
}

// bodyDeclaresArguments reports whether the top-level body of node declares "arguments"
// lexically or as a function declaration, which suppresses the implicit arguments object
// in FunctionDeclarationInstantiation.
func bodyDeclaresArguments(c *compiler, node *ast.Function) bool {
	if node.Scope == nil {
		return false
	}
	for _, d := range node.Scope.Decls {
		c.step()
		if d.Name != "arguments" {
			continue
		}
		switch d.Kind {
		case ast.DeclFunction, ast.DeclLet, ast.DeclConst, ast.DeclClass, ast.DeclUsing, ast.DeclAwaitUsing:
			return true
		}
	}
	return false
}

// earlyCaptures returns the names of the parameters in params that a function nested in
// the parameter list can refer to before the parameter is bound.
func (c *compiler) earlyCaptures(params []ast.Pattern) map[string]bool {
	seen := map[string]bool{}
	early := map[string]bool{}
	depth := 0
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Function:
			depth++
			for _, p := range n.Params {
				c.walk(p, visit)
			}
			for _, s := range n.Body {
				c.walk(s, visit)
			}
			c.walk(n.ExprBody, visit)
			depth--
			return false
		case *ast.Identifier:
			if depth > 0 {
				seen[n.Name] = true
			}
		}
		return true
	}
	for _, p := range params {
		c.walk(p, visit)
		c.patternNames(p, func(id *ast.Identifier) {
			if seen[id.Name] {
				early[id.Name] = true
			}
		})
	}
	return early
}
