// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler

import (
	"github.com/hajimehoshi/ekuma/internal/ast"
	"github.com/hajimehoshi/ekuma/internal/poll"
)

// BindingID uniquely identifies a statically resolved binding within a compilation unit.
// Zero represents an unresolved, global, or dynamically shadowed reference.
type BindingID uint32

// NoBinding indicates no statically resolved binding.
const NoBinding BindingID = 0

type bindingFlag uint8

const (
	bfAssigned bindingFlag = 1 << iota
	bfNestedAssigned
	bfCaptured
	bfDynamic
	bfRedeclared
	bfModule
)

type resolvedBinding struct {
	name    string
	kind    bindKind
	fnDepth int32
	flags   bindingFlag
}

type scopeDeclKey struct {
	scope *ast.Scope
	name  string
	param bool
}

type resScope struct {
	parent  int32
	fnDepth int32
	first   int32
	count   int32
}

type resLink struct {
	name string
	prev BindingID
}

// scopeTable holds pre-codegen lexical and var binding resolution results for one compilation.
// Storage is pooled inside scratch and trimmed between compilations.
type scopeTable struct {
	bindings []resolvedBinding
	refs     map[*ast.Identifier]BindingID
	decls    map[scopeDeclKey]BindingID
	fnNames  map[*ast.Function]BindingID

	// Transient resolution state, cleared at the end of resolveProgram.
	active   map[string]BindingID
	links    []resLink
	scopes   []resScope
	refsPeak int
}

func (t *scopeTable) refOf(id *ast.Identifier) BindingID {
	if t == nil || len(t.refs) == 0 {
		return NoBinding
	}
	return t.refs[id]
}

func (t *scopeTable) bindingOf(sc *ast.Scope, name string, param bool) BindingID {
	if t == nil || sc == nil || len(t.decls) == 0 {
		return NoBinding
	}
	return t.decls[scopeDeclKey{
		scope: sc,
		name:  name,
		param: param,
	}]
}

func (t *scopeTable) funcNameBinding(fn *ast.Function) BindingID {
	if t == nil || fn == nil || len(t.fnNames) == 0 {
		return NoBinding
	}
	return t.fnNames[fn]
}

func (t *scopeTable) isCaptured(id BindingID) bool {
	if t == nil || id == NoBinding || uint64(id) >= uint64(len(t.bindings)) {
		return false
	}
	return t.bindings[id].flags&bfCaptured != 0
}

func (t *scopeTable) isNestedAssigned(id BindingID) bool {
	if t == nil || id == NoBinding || uint64(id) >= uint64(len(t.bindings)) {
		return false
	}
	return t.bindings[id].flags&(bfNestedAssigned|bfDynamic) != 0
}

func (t *scopeTable) info(id BindingID) *resolvedBinding {
	if t == nil || id == NoBinding || uint64(id) >= uint64(len(t.bindings)) {
		return nil
	}
	return &t.bindings[id]
}

// resolveProgram walks prog once before bytecode emission to assign dense BindingIDs,
// resolve identifier references, and compute per-binding mutation, capture, and dynamic-scope flags.
func (c *compiler) resolveProgram(prog *ast.Program, dynamic *ast.Function, isModule, isEval bool) {
	t := &c.scratch.resolved
	t.bindings = append(t.bindings[:0], resolvedBinding{})
	t.links = t.links[:0]
	t.scopes = t.scopes[:0]
	c.resolved = t
	if prog == nil {
		return
	}
	if t.refs == nil {
		t.refs = map[*ast.Identifier]BindingID{}
	}
	if t.decls == nil {
		t.decls = map[scopeDeclKey]BindingID{}
	}
	if t.active == nil {
		t.active = map[string]BindingID{}
	}

	r := scopeResolver{
		c:        c,
		t:        t,
		dynamic:  dynamic,
		isModule: isModule,
		isEval:   isEval,
	}
	if isModule && prog.Scope != nil {
		r.pushScope(0)
		for _, d := range prog.Scope.Decls {
			c.step()
			kind := declBindKind(d.Kind, true)
			flags := bfModule
			if prog.Scope.ContainsDirectEval {
				flags |= bfDynamic | bfAssigned | bfCaptured
			}
			r.declare(prog.Scope, d.Name, kind, false, 0, flags)
		}
		// Module body runs at fnDepth 1 (parent is the module env at fnDepth 0).
		r.fnDepth = 1
		for _, s := range prog.Body {
			c.step()
			r.walk(s)
		}
		r.fnDepth = 0
		r.popScope()
	} else {
		// In script and eval top-level code, global declarations are not local registers,
		// except lexical/strict bindings in eval. Functions nested in scripts/eval still
		// resolve their own lexical and var scopes accurately.
		if isEval && prog.Scope != nil {
			r.pushScope(0)
			for _, d := range prog.Scope.Decls {
				c.step()
				switch d.Kind {
				case ast.DeclLet, ast.DeclConst, ast.DeclClass, ast.DeclUsing, ast.DeclAwaitUsing:
					flags := bfDynamic
					r.declare(prog.Scope, d.Name, declBindKind(d.Kind, false), false, 0, flags)
				}
			}
			for _, s := range prog.Body {
				c.step()
				r.walk(s)
			}
			r.popScope()
		} else {
			for _, s := range prog.Body {
				c.step()
				r.walk(s)
			}
		}
	}
	poll.Clear(c.poll, t.links)
	t.links = t.links[:0]
	t.scopes = t.scopes[:0]
}

func declBindKind(k ast.DeclKind, isModule bool) bindKind {
	switch k {
	case ast.DeclVar, ast.DeclParam, ast.DeclAnnexBVar:
		return bindVar
	case ast.DeclFunction:
		if isModule {
			return bindVar
		}
		return bindLet
	case ast.DeclConst, ast.DeclUsing, ast.DeclAwaitUsing:
		return bindConst
	case ast.DeclClass:
		return bindClass
	case ast.DeclImport:
		return bindImport
	default:
		return bindLet
	}
}

type scopeResolver struct {
	c         *compiler
	t         *scopeTable
	dynamic   *ast.Function
	isModule  bool
	isEval    bool
	fnDepth   int32
	withDepth int32
	declFunc  *ast.Function
}

func (r *scopeResolver) pushScope(fnDepth int32) {
	parent := int32(len(r.t.scopes) - 1)
	r.t.scopes = append(r.t.scopes, resScope{
		parent:  parent,
		fnDepth: fnDepth,
		first:   int32(len(r.t.links)),
	})
}

func (r *scopeResolver) popScope() {
	sc := r.t.scopes[len(r.t.scopes)-1]
	r.t.scopes = r.t.scopes[:len(r.t.scopes)-1]
	for i := len(r.t.links) - 1; i >= int(sc.first); i-- {
		r.c.step()
		lnk := r.t.links[i]
		if lnk.prev == NoBinding {
			delete(r.t.active, lnk.name)
		} else {
			r.t.active[lnk.name] = lnk.prev
		}
	}
	poll.Clear(r.c.poll, r.t.links[sc.first:])
	r.t.links = r.t.links[:sc.first]
}

func (r *scopeResolver) declare(astScope *ast.Scope, name string, kind bindKind, param bool, fnDepth int32, flags bindingFlag) BindingID {
	key := scopeDeclKey{
		scope: astScope,
		name:  name,
		param: param,
	}
	if astScope != nil {
		if existing, ok := r.t.decls[key]; ok {
			r.t.bindings[existing].flags |= flags
			return existing
		}
	}
	id := BindingID(len(r.t.bindings))
	r.t.bindings = append(r.t.bindings, resolvedBinding{
		name:    name,
		kind:    kind,
		fnDepth: fnDepth,
		flags:   flags,
	})
	prev := r.t.active[name]
	r.t.active[name] = id
	r.t.links = append(r.t.links, resLink{
		name: name,
		prev: prev,
	})
	r.t.scopes[len(r.t.scopes)-1].count++
	if astScope != nil {
		r.t.decls[key] = id
	}
	return id
}

func (r *scopeResolver) declareLexicalScope(sc *ast.Scope) bool {
	if sc == nil || len(sc.Decls) == 0 {
		return false
	}
	r.pushScope(r.fnDepth)
	for _, d := range sc.Decls {
		r.c.step()
		switch d.Kind {
		case ast.DeclFunction:
			// Sloppy-mode Annex B.3.3 assigns a block function to the enclosing var binding.
			if prev := r.t.active[d.Name]; prev != NoBinding && r.t.bindings[prev].fnDepth == r.fnDepth {
				r.t.bindings[prev].flags |= bfAssigned
			}
			r.declare(sc, d.Name, declBindKind(d.Kind, false), false, r.fnDepth, 0)
		case ast.DeclLet, ast.DeclConst, ast.DeclClass, ast.DeclUsing, ast.DeclAwaitUsing, ast.DeclCatchParam:
			r.declare(sc, d.Name, declBindKind(d.Kind, false), false, r.fnDepth, 0)
		}
	}
	if sc.ContainsDirectEval {
		r.markAllOpenDynamic()
	}
	return true
}

func (r *scopeResolver) markAllOpenDynamic() {
	for _, id := range r.t.active {
		r.c.step()
		if id != NoBinding {
			r.t.bindings[id].flags |= bfDynamic | bfAssigned | bfCaptured
		}
	}
}

func (r *scopeResolver) markAssigned(id *ast.Identifier) {
	bid := r.t.active[id.Name]
	if bid == NoBinding {
		return
	}
	b := &r.t.bindings[bid]
	b.flags |= bfAssigned
	if r.withDepth > 0 {
		b.flags |= bfDynamic
	}
	if r.fnDepth > b.fnDepth {
		if !(b.flags&bfModule != 0 && r.fnDepth == 1) {
			b.flags |= bfCaptured | bfNestedAssigned
		}
	}
}

func (r *scopeResolver) markPatternAssigned(p ast.Pattern) {
	if isNil(p) {
		return
	}
	r.c.patternNames(p, func(id *ast.Identifier) {
		r.markAssigned(id)
	})
}

func (r *scopeResolver) recordRef(id *ast.Identifier) {
	bid := r.t.active[id.Name]
	if bid == NoBinding {
		return
	}
	b := &r.t.bindings[bid]
	if r.fnDepth > b.fnDepth {
		if !(b.flags&bfModule != 0 && r.fnDepth == 1) {
			b.flags |= bfCaptured
		}
	}
	if r.withDepth > 0 {
		b.flags |= bfDynamic
		return
	}
	r.t.refs[id] = bid
}

func (r *scopeResolver) walk(n ast.Node) {
	r.c.walk(n, r.visit)
}

func (r *scopeResolver) visit(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.Identifier:
		r.recordRef(n)
		return false

	case *ast.FuncDecl:
		prev := r.declFunc
		r.declFunc = n.Func
		r.walk(n.Func)
		r.declFunc = prev
		return false

	case *ast.Function:
		r.visitFunction(n)
		return false

	case *ast.Class:
		for _, d := range n.Decorators {
			r.c.step()
			r.walk(d)
		}
		pushed := r.declareLexicalScope(n.Scope)
		r.walk(n.Super)
		for i := range n.Members {
			r.c.step()
			m := &n.Members[i]
			for _, d := range m.Decorators {
				r.c.step()
				r.walk(d)
			}
			if m.Computed {
				r.walk(m.Key)
			}
			if m.Value != nil {
				r.walk(m.Value)
			}
		}
		if pushed {
			r.popScope()
		}
		return false

	case *ast.BlockStmt:
		pushed := r.declareLexicalScope(n.Scope)
		for _, s := range n.Body {
			r.c.step()
			r.walk(s)
		}
		if pushed {
			r.popScope()
		}
		return false

	case *ast.ForStmt:
		pushed := r.declareLexicalScope(n.Scope)
		r.walk(n.Init)
		r.walk(n.Test)
		r.walk(n.Update)
		r.walk(n.Body)
		if pushed {
			r.popScope()
		}
		return false

	case *ast.ForInStmt:
		pushed := r.declareLexicalScope(n.Scope)
		if n.Decl != nil {
			if n.Decl.Kind == ast.DeclVar {
				for i := range n.Decl.Decls {
					r.c.step()
					r.markPatternAssigned(n.Decl.Decls[i].Target)
				}
			}
			r.walk(n.Decl)
		}
		if n.Target != nil {
			r.markPatternAssigned(n.Target)
			r.walk(n.Target)
		}
		r.walk(n.Right)
		r.walk(n.Body)
		if pushed {
			r.popScope()
		}
		return false

	case *ast.ForOfStmt:
		pushed := r.declareLexicalScope(n.Scope)
		if n.Decl != nil {
			if n.Decl.Kind == ast.DeclVar {
				for i := range n.Decl.Decls {
					r.c.step()
					r.markPatternAssigned(n.Decl.Decls[i].Target)
				}
			}
			r.walk(n.Decl)
		}
		if n.Target != nil {
			r.markPatternAssigned(n.Target)
			r.walk(n.Target)
		}
		r.walk(n.Right)
		r.walk(n.Body)
		if pushed {
			r.popScope()
		}
		return false

	case *ast.SwitchStmt:
		r.walk(n.Discriminant)
		pushed := r.declareLexicalScope(n.Scope)
		for i := range n.Cases {
			r.c.step()
			r.walk(n.Cases[i].Test)
			for _, s := range n.Cases[i].Body {
				r.c.step()
				r.walk(s)
			}
		}
		if pushed {
			r.popScope()
		}
		return false

	case *ast.TryStmt:
		r.walk(n.Block)
		if n.Handler != nil {
			pushed := r.declareLexicalScope(n.CatchScope)
			r.walk(n.Param)
			r.walk(n.Handler)
			if pushed {
				r.popScope()
			}
		}
		if n.Finalizer != nil {
			r.walk(n.Finalizer)
		}
		return false

	case *ast.WithStmt:
		r.walk(n.Object)
		r.withDepth++
		r.walk(n.Body)
		r.withDepth--
		return false

	case *ast.CallExpr:
		if !n.Optional {
			if id, ok := n.Callee.(*ast.Identifier); ok && id.Name == "eval" {
				r.markAllOpenDynamic()
			}
		}
		return true

	case *ast.AssignExpr:
		r.markPatternAssigned(n.Target)
		return true

	case *ast.UpdateExpr:
		if id, ok := n.Arg.(*ast.Identifier); ok {
			r.markAssigned(id)
		}
		return true

	case *ast.VarDecl:
		if n.Kind == ast.DeclVar {
			for i := range n.Decls {
				r.c.step()
				if n.Decls[i].Init != nil {
					r.markPatternAssigned(n.Decls[i].Target)
				}
			}
		}
		return true
	}
	return true
}

func (r *scopeResolver) visitFunction(n *ast.Function) {
	r.fnDepth++
	defer func() {
		r.fnDepth--
	}()

	hasNameScope := n.Name != nil && n != r.declFunc && n != r.dynamic
	if hasNameScope {
		r.pushScope(r.fnDepth)
		id := r.declare(nil, n.Name.Name, bindFuncName, false, r.fnDepth, 0)
		if r.t.fnNames == nil {
			r.t.fnNames = map[*ast.Function]BindingID{}
		}
		r.t.fnNames[n] = id
	}

	sc := n.Scope
	r.pushScope(r.fnDepth)
	var paramNames map[string]bool
	if sc != nil {
		for _, d := range sc.Decls {
			r.c.step()
			if d.Kind == ast.DeclParam {
				r.declare(sc, d.Name, bindVar, true, r.fnDepth, 0)
				if paramNames == nil {
					paramNames = map[string]bool{}
				}
				paramNames[d.Name] = true
			}
		}
	}
	if sc != nil && sc.ContainsDirectEval {
		r.markAllOpenDynamic()
	}
	for _, p := range n.Params {
		r.c.step()
		r.walk(p)
	}

	hasParamExprs := r.c.hasParamExprs(n)
	if sc != nil {
		if hasParamExprs {
			r.pushScope(r.fnDepth)
		}
		for _, d := range sc.Decls {
			r.c.step()
			switch d.Kind {
			case ast.DeclParam:
				continue
			case ast.DeclAnnexBVar:
				if paramNames[d.Name] {
					continue
				}
				r.declare(sc, d.Name, bindVar, false, r.fnDepth, 0)
			case ast.DeclVar, ast.DeclFunction:
				if paramNames[d.Name] {
					if pid := r.t.bindingOf(sc, d.Name, true); pid != NoBinding {
						r.t.bindings[pid].flags |= bfRedeclared
					}
					if !hasParamExprs {
						r.t.decls[scopeDeclKey{
							scope: sc,
							name:  d.Name,
							param: false,
						}] = r.t.bindingOf(sc, d.Name, true)
						continue
					}
				}
				r.declare(sc, d.Name, bindVar, false, r.fnDepth, 0)
			case ast.DeclLet, ast.DeclConst, ast.DeclClass, ast.DeclUsing, ast.DeclAwaitUsing:
				r.declare(sc, d.Name, declBindKind(d.Kind, false), false, r.fnDepth, 0)
			}
		}
		if sc.ContainsDirectEval {
			r.markAllOpenDynamic()
		}
	}

	for _, s := range n.Body {
		r.c.step()
		r.walk(s)
	}
	r.walk(n.ExprBody)

	if sc != nil && hasParamExprs {
		r.popScope()
	}
	r.popScope()
	if hasNameScope {
		r.popScope()
	}
}
