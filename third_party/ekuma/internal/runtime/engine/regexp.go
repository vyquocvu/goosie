// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"slices"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/cache"
	"github.com/hajimehoshi/ekuma/internal/regexp"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// regExpCacheLimit bounds the number of compiled patterns that an agent keeps.
const regExpCacheLimit = 1024

// maxRegExpCacheBytes is the maximum total key byte length retained by regExpCache.
const maxRegExpCacheBytes = 256 << 10

// maxRegExpCachePattern is the maximum pattern and flags byte length cached in regExpCache.
const maxRegExpCachePattern = 128 << 10

type compiledRegExp struct {
	source  bytecode.RegExp
	matcher *regexp.Regexp
}

type regExpCache struct {
	cache cache.SizedFIFO[bytecode.RegExp, compiledRegExp]
}

func (c *regExpCache) add(entry compiledRegExp) {
	k := entry.source
	size := max(len(k.Pattern)+len(k.Flags), entry.matcher.ByteSize())
	c.cache.Add(k, entry, size, regExpCacheLimit, maxRegExpCacheBytes)
}

func (cx *ExecutionContext) regExpShape() *heap.Shape {
	cx.Intrinsic(heap.IntrinsicRegExpPrototype)
	return heap.RealmRegExpShape(cx.realmPart)
}

// RegExpAlloc implements RegExpAlloc: it returns a RegExp object for the constructor
// newTarget, with an own lastIndex property and no matcher yet.
func (cx *ExecutionContext) RegExpAlloc(newTarget *heap.Object) *heap.Object {
	legacy := newTarget == cx.Intrinsic(heap.IntrinsicRegExp)
	var s *heap.Shape
	if legacy {
		// The prototype property of %RegExp% is neither writable nor configurable.
		s = cx.regExpShape()
	} else {
		proto := cx.GetPrototypeFromConstructor(newTarget, heap.IntrinsicRegExpPrototype)
		s = heap.RealmShapeFor(cx.realmPart, proto).With(cx.Key(heap.KeyLastIndex), heap.FlagWritable)
	}
	return heap.NewRegExpObject(s, heap.NewRegExpState(nil, "", "", legacy, cx.realmPart))
}

// RegExpInitialize implements RegExpInitialize for the RegExp object o and returns o.
// It throws a SyntaxError for an invalid pattern or invalid flags.
func (cx *ExecutionContext) RegExpInitialize(o *heap.Object, pattern, flags heap.Value) *heap.Object {
	var r bytecode.RegExp
	if !pattern.IsUndefined() {
		r.Pattern = cx.ToString(pattern)
	}
	if !flags.IsUndefined() {
		r.Flags = cx.ToString(flags)
	}
	st := heap.ObjectExtState(o).(*heap.RegExpState)
	heap.ObjectSetExtState(o, cx.newRegExpState(r, st.Legacy(), st.Realm()))
	cx.Set(o, heap.NamedKey(cx.Key(heap.KeyLastIndex)), heap.Number(0))
	return o
}

func (cx *ExecutionContext) newRegExpState(r bytecode.RegExp, legacy bool, realm *heap.RealmPart) *heap.RegExpState {
	entry := cx.compileRegExp(r)
	st := heap.NewRegExpState(entry.matcher, entry.source.Pattern, entry.source.Flags, legacy, realm)
	if literal, ok := entry.matcher.WholeLiteral(); ok {
		st.SetLiteral(literal, cx.NewString(literal))
	}
	return st
}

// compileRegExp compiles r or throws a SyntaxError.
func (cx *ExecutionContext) compileRegExp(r bytecode.RegExp) compiledRegExp {
	cacheable := len(r.Pattern)+len(r.Flags) <= maxRegExpCachePattern
	if cacheable {
		if entry, ok := cx.regExps.cache.Get(r); ok {
			return entry
		}
	}
	flags, err := regexp.ParseFlags(r.Flags)
	if err != nil {
		cx.ThrowSyntaxError(err.Error())
	}
	re, pattern, err := regexp.CompileWithSource(cx, r.Pattern, flags)
	if err != nil {
		cx.ThrowSyntaxError(err.Error())
	}
	entry := compiledRegExp{
		source: bytecode.RegExp{
			Pattern: pattern,
			Flags:   wtf8.Clone(cx, r.Flags),
		},
		matcher: re,
	}
	if cacheable {
		cx.regExps.add(entry)
	}
	return entry
}

// newRegExpLiteral evaluates the regular expression literal site: it returns a new RegExp object.
func (cx *ExecutionContext) newRegExpLiteral(site *heap.RegExpSite) *heap.Object {
	return heap.NewRegExpObject(cx.regExpShape(), cx.regExpLiteralState(site))
}

type regExpBudget interface {
	chargeRegExp(size, available int) int
}

// regExpLiteralState returns the state that the RegExp objects of the literal site share.
func (cx *ExecutionContext) regExpLiteralState(site *heap.RegExpSite) *heap.RegExpState {
	if site.State() == nil {
		st := cx.newRegExpState(site.Literal(), true, cx.realmPart)
		if budget := site.SetState(st); budget != nil {
			b := &cx.compiledCaches
			b.bytes += budget.(regExpBudget).chargeRegExp(st.ByteSize(), maxAgentCompiledCacheBytes-b.bytes)
		}
	}
	return site.State()
}

// LendRegExpLiterals marks the native function f as one that may receive, as the first argument
// of a call in the current realm written with a regular expression literal there, a RegExp object
// that other evaluations of the literal reuse instead of a new one. Unless f replaces that
// argument by [ExecutionContext.OwnRegExp] before using it, f must not keep it, expose it to script code, or use
// it after running script code.
func (cx *ExecutionContext) LendRegExpLiterals(f *heap.Object) {
	cx.realm.regExpBorrowers = append(cx.realm.regExpBorrowers, f)
}

// LendRegExpLiteralReceivers is like [ExecutionContext.LendRegExpLiterals] for the this value of a method call
// on a regular expression literal.
func (cx *ExecutionContext) LendRegExpLiteralReceivers(f *heap.Object) {
	cx.realm.regExpReceiverBorrowers = append(cx.realm.regExpReceiverBorrowers, f)
}

// lendRegExpLiteral evaluates the regular expression literal site into the register dst of
// regs for the call of the callee in the register callee: dst is the first argument, or the
// this value, which it sets only when [ExecutionContext.regExpLiteralMethodFast] left the lent object there.
func (cx *ExecutionContext) lendRegExpLiteral(regs []heap.Value, dst, callee int32, site *heap.RegExpSite) {
	f := heap.ValueRawObject(regs[callee])
	if dst == callee+2 {
		regs[dst] = heap.RawObjectValue(cx.regExpLiteralFor(f, site, cx.realm.regExpBorrowers))
		return
	}
	if o := heap.ValueRawObject(regs[dst]); o != nil && o == site.Lent() {
		// The register keeps the lent object, without a write barrier, when f borrows it.
		if lent := cx.regExpLiteralFor(f, site, cx.realm.regExpReceiverBorrowers); lent != o {
			regs[dst] = heap.RawObjectValue(lent)
		}
	}
}

// regExpLiteralFor returns the lent object of the literal site, as new, when f is one of
// borrowers and [quiet.Context.UnmodifiedRegExpMatcher] accepts it, or else a new RegExp object.
func (cx *ExecutionContext) regExpLiteralFor(f *heap.Object, site *heap.RegExpSite, borrowers []*heap.Object) *heap.Object {
	if f == nil || !slices.Contains(borrowers, f) {
		return cx.newRegExpLiteral(site)
	}
	o := cx.resetLentRegExp(site)
	if cx.Quiet().UnmodifiedRegExpMatcher(o) == nil {
		return cx.newRegExpLiteral(site)
	}
	return o
}

// resetLentRegExp returns the lent object of the literal site in the state of a new RegExp object.
func (cx *ExecutionContext) resetLentRegExp(site *heap.RegExpSite) *heap.Object {
	o := site.Lent()
	if o == nil {
		lent := *cx.regExpLiteralState(site)
		lent.SetLent(true)
		o = heap.NewRegExpObject(cx.regExpShape(), &lent)
		site.SetLent(o)
		return o
	}
	// A borrower that runs script code may still hold o, but no longer uses it.
	heap.ObjectRenewRegExp(o, cx.regExpShape())
	return o
}

// regExpLiteralMethodFast looks up a literal's method without running JavaScript.
func (cx *ExecutionContext) regExpLiteralMethodFast(site *heap.RegExpSite, key *heap.Object, c *heap.PropCache) (heap.Value, *heap.Object, bool) {
	o := cx.resetLentRegExp(site)
	e := c.First()
	if heap.ObjectShape(o) != e.Shape() {
		e = c.Second()
	}
	if heap.ObjectShape(o) == e.Shape() && e.Kind() == heap.CacheProto && e.Epoch() == heap.SpaceProtoEpoch(cx.space) {
		if validateExec {
			cx.checkEntryRead(nil, 0, heap.RawObjectValue(o), o, key, e)
		}
		return *e.Ref(), o, true
	}
	if v, ok := heap.RealmGetVWithoutCall(cx.realmPart, heap.RawObjectValue(o), key, c); ok {
		return v, o, true
	}
	return heap.Undefined, nil, false
}

// OwnRegExp returns v, or a new RegExp object for the same literal when v is a RegExp object
// lent under [ExecutionContext.LendRegExpLiterals] or [ExecutionContext.LendRegExpLiteralReceivers].
// v must not have been used since it was lent.
func (cx *ExecutionContext) OwnRegExp(v heap.Value) heap.Value {
	if o := heap.ValueRawObject(v); o != nil && heap.ObjectClass(o) == heap.ClassRegExp {
		if st := heap.ObjectExtState(o).(*heap.RegExpState); st.IsLent() {
			own := *st
			own.SetLent(false)
			return heap.RawObjectValue(heap.NewRegExpObject(cx.regExpShape(), &own))
		}
	}
	return v
}

// IsRegExpOfCurrentRealm reports whether the [[Realm]] of the RegExp object o is the current realm.
func (cx *ExecutionContext) IsRegExpOfCurrentRealm(o *heap.Object) bool {
	return heap.ObjectExtState(o).(*heap.RegExpState).Realm() == cx.realmPart
}

// RegExpFlagsString returns the string of the flags f in the order of the flags getter.
func (cx *ExecutionContext) RegExpFlagsString(f regexp.Flags) heap.Value {
	t := heap.RealmRegExpFlagStrings(&cx.realm.realmPart)
	if t == nil {
		t = new([1 << 8]heap.Value)
		heap.RealmSetRegExpFlagStrings(&cx.realm.realmPart, t)
	}
	v := &t[f]
	if !v.IsString() {
		*v = cx.NewString(wtf8.String(f.String()))
	}
	return *v
}

// LegacyRegExpInput returns the [[RegExpInput]] slot of %RegExp%, or undefined for empty.
func (cx *ExecutionContext) LegacyRegExpInput() heap.Value {
	return heap.RealmLegacyRegExpInput(&cx.realm.realmPart)
}

// InitLegacyRegExpStaticProperties initializes the legacy %RegExp% static slots of cx's realm.
func (cx *ExecutionContext) InitLegacyRegExpStaticProperties() {
	heap.RealmInitLegacyRegExpStaticProperties(&cx.realm.realmPart)
}

// SetLegacyRegExpInput sets the [[RegExpInput]] slot of %RegExp% to the string s.
func (cx *ExecutionContext) SetLegacyRegExpInput(s heap.Value) {
	heap.RealmSetLegacyRegExpInput(&cx.realm.realmPart, s)
}

// LegacyRegExpMatch returns the subject and capture spans of the last match that the legacy
// static properties of %RegExp% show. s is undefined when they are unavailable.
func (cx *ExecutionContext) LegacyRegExpMatch() (s heap.Value, match heap.LegacyRegExpMatch) {
	return heap.RealmLegacyRegExpMatch(&cx.realm.realmPart)
}
