// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package compiler

import (
	"slices"

	"github.com/hajimehoshi/ekuma/internal/ast"
)

// walk calls visit for n and, while visit returns true, for the nodes below it.
// Nil nodes are skipped.
func (c *compiler) walk(n ast.Node, visit func(ast.Node) bool) {
	c.step()
	if isNil(n) || !visit(n) {
		return
	}
	w := func(m ast.Node) {
		c.walk(m, visit)
	}
	switch n := n.(type) {
	case *ast.TemplateLit:
		for _, e := range n.Exprs {
			w(e)
		}
	case *ast.TaggedTemplate:
		if isWalkPostfix(n.Tag) {
			c.walkPostfix(n, visit)
			return
		}
		w(n.Tag)
		w(n.Quasi)
	case *ast.ImportCall:
		w(n.Source)
		w(n.Options)
	case *ast.ArrayLit:
		for _, e := range n.Elements {
			w(e)
		}
	case *ast.ObjectLit:
		for i := range n.Properties {
			p := &n.Properties[i]
			if p.Computed {
				w(p.Key)
			}
			w(p.Value)
		}
	case *ast.Function:
		for _, p := range n.Params {
			w(p)
		}
		for _, s := range n.Body {
			w(s)
		}
		w(n.ExprBody)
	case *ast.Class:
		for _, d := range n.Decorators {
			w(d)
		}
		w(n.Super)
		for i := range n.Members {
			c.step()
			m := &n.Members[i]
			for _, d := range m.Decorators {
				w(d)
			}
			if m.Computed {
				w(m.Key)
			}
			if m.Value != nil {
				w(m.Value)
			}
		}
	case *ast.UnaryExpr:
		w(n.Arg)
	case *ast.UpdateExpr:
		w(n.Arg)
	case *ast.BinaryExpr:
		if _, ok := n.Left.(*ast.BinaryExpr); !ok {
			w(n.Left)
			w(n.Right)
			return
		}
		var rights []ast.Expr
		rights = append(rights, n.Right)
		cur := n.Left
		for {
			b, ok := cur.(*ast.BinaryExpr)
			if !ok {
				break
			}
			c.step()
			if !visit(b) {
				cur = nil
				break
			}
			rights = append(rights, b.Right)
			cur = b.Left
		}
		if cur != nil {
			w(cur)
		}
		for _, right := range slices.Backward(rights) {
			w(right)
		}
	case *ast.LogicalExpr:
		if _, ok := n.Left.(*ast.LogicalExpr); !ok {
			w(n.Left)
			w(n.Right)
			return
		}
		var rights []ast.Expr
		rights = append(rights, n.Right)
		cur := n.Left
		for {
			l, ok := cur.(*ast.LogicalExpr)
			if !ok {
				break
			}
			c.step()
			if !visit(l) {
				cur = nil
				break
			}
			rights = append(rights, l.Right)
			cur = l.Left
		}
		if cur != nil {
			w(cur)
		}
		for _, right := range slices.Backward(rights) {
			w(right)
		}
	case *ast.PrivateInExpr:
		w(n.Right)
	case *ast.AssignExpr:
		w(n.Target)
		w(n.Value)
	case *ast.CondExpr:
		w(n.Test)
		w(n.Consequent)
		w(n.Alternate)
	case *ast.CallExpr:
		if isWalkPostfix(n.Callee) {
			c.walkPostfix(n, visit)
			return
		}
		w(n.Callee)
		for _, a := range n.Args {
			w(a)
		}
	case *ast.NewExpr:
		w(n.Callee)
		for _, a := range n.Args {
			w(a)
		}
	case *ast.MemberExpr:
		if isWalkPostfix(n.Object) {
			c.walkPostfix(n, visit)
			return
		}
		w(n.Object)
		if n.Computed {
			w(n.Property)
		}
	case *ast.OptionalChain:
		if isWalkPostfix(n.Expr) {
			c.walkPostfix(n, visit)
			return
		}
		w(n.Expr)
	case *ast.SequenceExpr:
		for _, e := range n.Exprs {
			w(e)
		}
	case *ast.SpreadElement:
		w(n.Arg)
	case *ast.YieldExpr:
		w(n.Arg)
	case *ast.AwaitExpr:
		w(n.Arg)
	case *ast.ObjectPattern:
		for i := range n.Properties {
			p := &n.Properties[i]
			if p.Computed {
				w(p.Key)
			}
			w(p.Value)
		}
		w(n.Rest)
	case *ast.ArrayPattern:
		for _, e := range n.Elements {
			w(e)
		}
	case *ast.AssignPattern:
		w(n.Target)
		w(n.Default)
	case *ast.RestElement:
		w(n.Target)
	case *ast.ExprStmt:
		w(n.Expr)
	case *ast.VarDecl:
		for i := range n.Decls {
			w(n.Decls[i].Target)
			w(n.Decls[i].Init)
		}
	case *ast.FuncDecl:
		w(n.Func)
	case *ast.ClassDecl:
		w(n.Class)
	case *ast.BlockStmt:
		for _, s := range n.Body {
			w(s)
		}
	case *ast.IfStmt:
		w(n.Test)
		w(n.Consequent)
		w(n.Alternate)
	case *ast.ForStmt:
		w(n.Init)
		w(n.Test)
		w(n.Update)
		w(n.Body)
	case *ast.ForInStmt:
		if n.Decl != nil {
			w(n.Decl)
		}
		w(n.Target)
		w(n.Right)
		w(n.Body)
	case *ast.ForOfStmt:
		if n.Decl != nil {
			w(n.Decl)
		}
		w(n.Target)
		w(n.Right)
		w(n.Body)
	case *ast.WhileStmt:
		w(n.Test)
		w(n.Body)
	case *ast.DoWhileStmt:
		w(n.Body)
		w(n.Test)
	case *ast.ReturnStmt:
		w(n.Arg)
	case *ast.ThrowStmt:
		w(n.Arg)
	case *ast.TryStmt:
		w(n.Block)
		w(n.Param)
		if n.Handler != nil {
			w(n.Handler)
		}
		if n.Finalizer != nil {
			w(n.Finalizer)
		}
	case *ast.SwitchStmt:
		w(n.Discriminant)
		for i := range n.Cases {
			w(n.Cases[i].Test)
			for _, s := range n.Cases[i].Body {
				w(s)
			}
		}
	case *ast.LabeledStmt:
		w(n.Body)
	case *ast.WithStmt:
		w(n.Object)
		w(n.Body)
	case *ast.ExportNamedDecl:
		w(n.Decl)
	case *ast.ExportDefaultDecl:
		w(n.Decl)
		w(n.Expr)
	}
}

func isWalkPostfix(e ast.Expr) bool {
	switch e.(type) {
	case *ast.MemberExpr, *ast.CallExpr, *ast.TaggedTemplate, *ast.OptionalChain:
		return true
	}
	return false
}

func walkPostfixChild(n ast.Node) ast.Expr {
	switch n := n.(type) {
	case *ast.MemberExpr:
		return n.Object
	case *ast.CallExpr:
		return n.Callee
	case *ast.TaggedTemplate:
		return n.Tag
	case *ast.OptionalChain:
		return n.Expr
	}
	return nil
}

// walkPostfix walks a left-nested chain of postfix expressions iteratively after n itself has
// already been visited.
func (c *compiler) walkPostfix(n ast.Node, visit func(ast.Node) bool) {
	chain := []ast.Node{n}
	cur := walkPostfixChild(n)
	for isWalkPostfix(cur) {
		c.step()
		if !visit(cur) {
			cur = nil
			break
		}
		chain = append(chain, cur)
		cur = walkPostfixChild(cur)
	}
	if cur != nil {
		c.walk(cur, visit)
	}
	for _, link := range slices.Backward(chain) {
		switch link := link.(type) {
		case *ast.MemberExpr:
			if link.Computed {
				c.walk(link.Property, visit)
			}
		case *ast.CallExpr:
			for _, a := range link.Args {
				c.walk(a, visit)
			}
		case *ast.TaggedTemplate:
			c.walk(link.Quasi, visit)
		}
	}
}

// isNil reports whether n is nil or holds a nil pointer.
func isNil(n ast.Node) bool {
	switch n := n.(type) {
	case nil:
		return true
	case *ast.Identifier:
		return n == nil
	case *ast.Function:
		return n == nil
	case *ast.Class:
		return n == nil
	case *ast.BlockStmt:
		return n == nil
	case *ast.VarDecl:
		return n == nil
	case *ast.TemplateLit:
		return n == nil
	}
	return false
}

// patternNames calls f for every identifier that the pattern p binds or assigns.
func (c *compiler) patternNames(p ast.Pattern, f func(*ast.Identifier)) {
	c.step()
	c.patternNamesBudget(p, nil, 0, f)
}

// patternNamesBudget calls f for every identifier in p while decrementing the remaining step
// budget when steps is non-nil. It reports whether the walk stayed within limit.
func (c *compiler) patternNamesBudget(p ast.Pattern, steps *int, limit int, f func(*ast.Identifier)) bool {
	c.step()
	if steps != nil {
		*steps++
		if *steps > limit {
			return false
		}
	}
	switch p := p.(type) {
	case *ast.Identifier:
		f(p)
	case *ast.ObjectPattern:
		for i := range p.Properties {
			if !c.patternNamesBudget(p.Properties[i].Value, steps, limit, f) {
				return false
			}
		}
		if p.Rest != nil {
			if !c.patternNamesBudget(p.Rest, steps, limit, f) {
				return false
			}
		}
	case *ast.ArrayPattern:
		for _, e := range p.Elements {
			if steps != nil {
				*steps++
				if *steps > limit {
					return false
				}
			}
			if e != nil {
				if !c.patternNamesBudget(e, steps, limit, f) {
					return false
				}
			}
		}
	case *ast.AssignPattern:
		return c.patternNamesBudget(p.Target, steps, limit, f)
	case *ast.RestElement:
		return c.patternNamesBudget(p.Target, steps, limit, f)
	}
	return true
}

// assignTarget returns the pattern whose variables the node n assigns to, or nil.
func assignTarget(n ast.Node) ast.Pattern {
	switch n := n.(type) {
	case *ast.AssignExpr:
		return n.Target
	case *ast.UpdateExpr:
		if id, ok := n.Arg.(*ast.Identifier); ok {
			return id
		}
	case *ast.ForInStmt:
		return n.Target
	case *ast.ForOfStmt:
		return n.Target
	}
	return nil
}

// maxAssignsToSteps bounds the AST walk in assignsTo so deeply nested expressions do not cause
// quadratic compilation time; exceeding the budget conservatively reports true.
const maxAssignsToSteps = 256

// assignsTo reports whether the code below n, outside the functions in n, assigns to the variable
// name.
func (c *compiler) assignsTo(n ast.Node, name string) bool {
	var found bool
	var steps int
	match := func(id *ast.Identifier) {
		if id.Name == name {
			found = true
		}
	}
	c.walk(n, func(m ast.Node) bool {
		if found {
			return false
		}
		steps++
		if steps > maxAssignsToSteps {
			found = true
			return false
		}
		if _, ok := m.(*ast.Function); ok {
			return false
		}
		if p := assignTarget(m); p != nil {
			if !c.patternNamesBudget(p, &steps, maxAssignsToSteps, match) {
				found = true
				return false
			}
		}
		return !found
	})
	return found
}

// patternAssigns reports whether destructuring to the pattern p, outside the functions in p,
// assigns to the variable name.
func (c *compiler) patternAssigns(p ast.Pattern, name string) bool {
	found := false
	c.patternNames(p, func(id *ast.Identifier) {
		if id.Name == name {
			found = true
		}
	})
	return found || c.assignsTo(p, name)
}
