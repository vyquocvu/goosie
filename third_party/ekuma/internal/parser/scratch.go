// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package parser

import (
	"sync"

	"github.com/hajimehoshi/ekuma/internal/ast"
)

// scratch is the storage of a parse that does not become part of the syntax tree, which later
// parses reuse. Every slice is empty.
type scratch struct {
	// scopes are free scope records, cleared.
	scopes []*scope

	stmts    []ast.Stmt
	exprs    []ast.Expr
	props    []ast.Property
	pending  []*ast.Scope
	assigned []string
	deferred []string
	labels   []label
	hoist    []hoistCand
}

// Limits of what is kept for later parses, so that parsing a large program does not keep its
// memory alive. The name limit is per scope record.
const (
	maxFreeScopes = 32
	maxFreeNames  = 128
	maxFreeItems  = 1024
	maxFreeList   = 256
)

// scratchPool holds scratch sets for reuse across parses.
var scratchPool sync.Pool

// getScratch returns a scratch set that no other parse uses.
func getScratch() *scratch {
	if s, ok := scratchPool.Get().(*scratch); ok {
		return s
	}
	return &scratch{}
}

// putScratch gives back the scratch set s for reuse.
func putScratch(s *scratch) {
	scratchPool.Put(s)
}

// takeScratch moves the storage of the scratch set s into p.
func (p *parser) takeScratch(s *scratch) {
	p.scratch = s
	p.pool = s.scopes
	p.stmts.items = s.stmts
	p.stmts.high = 0
	p.exprs.items = s.exprs
	p.exprs.high = 0
	p.props.items = s.props
	p.props.high = 0
	p.pending = s.pending
	p.assigned = s.assigned
	p.deferred = s.deferred
	p.labels = s.labels
	p.hoist = s.hoist
}

// release gives the storage of p that is not part of the syntax tree back for later parses.
// p must not be used afterwards.
func (p *parser) release() {
	if s := p.giveBack(); s != nil {
		putScratch(s)
	}
}

// giveBack moves the storage of p that is not part of the syntax tree back into the scratch set
// that it came from, within the limits, and returns the set, or nil when p has none.
func (p *parser) giveBack() *scratch {
	s := p.scratch
	if s == nil {
		return nil
	}
	p.scratch = nil
	*s = scratch{
		scopes:   keptScopes(p.pool),
		stmts:    keptHigh(p.stmts.items, p.stmts.high, maxFreeItems),
		exprs:    keptHigh(p.exprs.items, p.exprs.high, maxFreeItems),
		props:    keptHigh(p.props.items, p.props.high, maxFreeList),
		pending:  kept(p.pending, maxFreeList),
		assigned: kept(p.assigned, maxFreeList),
		deferred: kept(p.deferred, maxFreeList),
		labels:   kept(p.labels, maxFreeList),
		hoist:    kept(p.hoist, maxFreeList),
	}
	return s
}

// keptHigh returns list emptied for reuse, clearing only up to the high-water mark used by
// the parse, or nil when its capacity is above limit.
func keptHigh[T any](list []T, high, limit int) []T {
	if cap(list) > limit {
		return nil
	}
	if high = min(high, cap(list)); high > 0 {
		clear(list[:high])
	}
	return list[:0]
}

// kept returns list emptied for reuse, or nil when its capacity is above limit.
func kept[T any](list []T, limit int) []T {
	if cap(list) > limit {
		return nil
	}
	// The elements beyond the length can still point into the tree of the parse.
	list = list[:cap(list)]
	clear(list)
	return list[:0]
}

// keptScopes returns the free scope records of pool that are kept for reuse.
func keptScopes(pool []*scope) []*scope {
	// The elements beyond the length are records that were taken out of the pool, which can
	// still point into the tree.
	clear(pool[len(pool):cap(pool)])
	if cap(pool) > maxFreeScopes {
		pool = append(make([]*scope, 0, maxFreeScopes), pool[:min(len(pool), maxFreeScopes)]...)
	}
	for _, s := range pool {
		if cap(s.names) > maxFreeNames {
			s.names = nil
		}
	}
	return pool
}
