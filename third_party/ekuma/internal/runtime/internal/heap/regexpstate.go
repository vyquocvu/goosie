// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/regexp"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// RegExpState holds the internal slots of a RegExp object. It does not change once it is
// set, so objects can share it.
type RegExpState struct {
	matcher *regexp.Regexp
	source  wtf8.String
	flags   wtf8.String
	legacy  bool

	literal      wtf8.String
	literalValue Value

	// lent marks the state of a RegExp object that ExecutionContext.LendRegExpLiterals lends.
	lent bool

	// realm is the [[Realm]] of the object.
	realm *RealmPart
}

// NewRegExpState returns a RegExpState for a compiled regular expression.
func NewRegExpState(matcher *regexp.Regexp, source, flags wtf8.String, legacy bool, realm *RealmPart) *RegExpState {
	return &RegExpState{
		matcher: matcher,
		source:  source,
		flags:   flags,
		legacy:  legacy,
		realm:   realm,
	}
}

func (s *RegExpState) Legacy() bool      { return s.legacy }
func (s *RegExpState) IsLent() bool      { return s.lent }
func (s *RegExpState) SetLent(lent bool) { s.lent = lent }
func (s *RegExpState) Realm() *RealmPart { return s.realm }
func (s *RegExpState) SetLiteral(lit wtf8.String, val Value) {
	s.literal = lit
	s.literalValue = val
}

// RegExpSite is a regular expression literal of a function.
type RegExpSite struct {
	literal bytecode.RegExp
	budget  any

	// state is the internal state that the RegExp objects of the literal share, once the
	// pattern is compiled.
	state *RegExpState

	// lent is the RegExp object that ExecutionContext.LendRegExpLiterals lends for the literal, once made.
	lent *Object
}

func (s *RegExpSite) Literal() bytecode.RegExp     { return s.literal }
func (s *RegExpSite) SetLiteral(l bytecode.RegExp) { s.literal = l }
func (s *RegExpSite) State() *RegExpState          { return s.state }
func (s *RegExpSite) SetBudget(b any)              { s.budget = b }

// SetState installs the compiled state and returns the site's dynamic cache budget.
func (s *RegExpSite) SetState(st *RegExpState) any {
	s.state = st
	s.literal = bytecode.RegExp{}
	b := s.budget
	s.budget = nil
	return b
}

// ByteSize estimates the bytes retained by the compiled literal.
func (s *RegExpState) ByteSize() int {
	return 128 + len(s.source) + len(s.flags) + s.matcher.ByteSize() + 24*s.matcher.GroupCount()
}

func (s *RegExpSite) Lent() *Object     { return s.lent }
func (s *RegExpSite) SetLent(o *Object) { s.lent = o }

// IsRegExpObject reports whether o is a RegExp object.
func (o *Object) IsRegExpObject() bool {
	return o.class == ClassRegExp
}

// ObjectRegExpState returns the internal state of a RegExp object, or (nil, false) for other classes.
func ObjectRegExpState(o *Object) (*RegExpState, bool) {
	if o.class != ClassRegExp {
		return nil, false
	}
	return ObjectExtState(o).(*RegExpState), true
}

// RegExpMatcher returns the compiled pattern of the RegExp object o,
// or nil when o is not a RegExp object.
func (o *Object) RegExpMatcher() *regexp.Regexp {
	st, ok := ObjectRegExpState(o)
	if !ok {
		return nil
	}
	return st.matcher
}

// RegExpOriginal returns the original source and flags of the RegExp object o.
func (o *Object) RegExpOriginal() (source, flags wtf8.String) {
	st, ok := ObjectRegExpState(o)
	if ValidateExec && !ok {
		panic("storage: RegExpOriginal on non-RegExp object")
	}
	return st.source, st.flags
}

// RegExpLiteral returns the text and string value of the whole literal pattern of o, if any.
func (o *Object) RegExpLiteral() (wtf8.String, Value, bool) {
	st, ok := ObjectRegExpState(o)
	if !ok {
		return "", Value{}, false
	}
	return st.literal, st.literalValue, st.literal != ""
}

// RegExpLegacyFeaturesEnabled implements the [[LegacyFeaturesEnabled]] slot of the RegExp
// object o: whether o was created for the RegExp constructor itself.
func (o *Object) RegExpLegacyFeaturesEnabled() bool {
	st, ok := ObjectRegExpState(o)
	if ValidateExec && !ok {
		panic("storage: RegExpLegacyFeaturesEnabled on non-RegExp object")
	}
	return st.legacy
}

// LegacyRegExpMatch holds the bounded capture spans used by %RegExp%'s legacy static properties.
type LegacyRegExpMatch struct {
	spans          [20]int
	lastParenStart int
	lastParenEnd   int
	groups         uint8
	hasMatch       bool
}

// LegacyRegExpMatchSet populates m from caps without zeroing unused group slots.
func LegacyRegExpMatchSet(m *LegacyRegExpMatch, caps []int) {
	if len(caps) < 2 {
		m.hasMatch = false
		return
	}
	groups := min(len(caps)/2-1, 9)
	copy(m.spans[:2*(groups+1)], caps)
	if len(caps) >= 4 {
		m.lastParenStart = caps[len(caps)-2]
		m.lastParenEnd = caps[len(caps)-1]
	} else {
		m.lastParenStart = -1
		m.lastParenEnd = -1
	}
	m.groups = uint8(groups)
	m.hasMatch = true
}

// LegacyRegExpMatchSet2 populates m with a single whole-match span and no capturing groups.
func LegacyRegExpMatchSet2(m *LegacyRegExpMatch, start, end int) {
	m.spans[0] = start
	m.spans[1] = end
	m.lastParenStart = -1
	m.lastParenEnd = -1
	m.groups = 0
	m.hasMatch = true
}

// LegacyRegExpMatchCopyFrom copies the active spans of src into m.
func LegacyRegExpMatchCopyFrom(m *LegacyRegExpMatch, src *LegacyRegExpMatch) {
	if !src.hasMatch {
		m.hasMatch = false
		return
	}
	copy(m.spans[:2*(int(src.groups)+1)], src.spans[:])
	m.lastParenStart = src.lastParenStart
	m.lastParenEnd = src.lastParenEnd
	m.groups = src.groups
	m.hasMatch = true
}

func (m LegacyRegExpMatch) HasMatch() bool { return m.hasMatch }

func (m LegacyRegExpMatch) LastMatch() (start, end int) {
	return m.spans[0], m.spans[1]
}

func (m LegacyRegExpMatch) LastParen() (start, end int) {
	return m.lastParenStart, m.lastParenEnd
}

func (m LegacyRegExpMatch) Group(n int) (start, end int) {
	if n < 1 || n > int(m.groups) {
		return -1, -1
	}
	return m.spans[2*n], m.spans[2*n+1]
}

// legacyRegExpStatics holds the internal slots of %RegExp% for its legacy static properties.
type legacyRegExpStatics struct {
	// input and str are undefined when their respective properties are unavailable.
	input Value
	// str and match are the subject and capture spans of the last match, if any.
	str   Value
	match LegacyRegExpMatch
}

func RealmLegacyRegExpInput(r *RealmPart) Value { return r.legacyRegExp.input }
func RealmSetLegacyRegExpInput(r *RealmPart, s Value) {
	if s.IsString() {
		s = r.CopyString(s)
	}
	r.legacyRegExp.input = s
}
func RealmLegacyRegExpMatch(r *RealmPart) (Value, LegacyRegExpMatch) {
	return r.legacyRegExp.str, r.legacyRegExp.match
}

func (r *RealmPart) setLegacyRegExpSubject(s Value) {
	if s.IsString() {
		s = r.CopyString(s)
	}
	l := &r.legacyRegExp
	if !SameBits(l.input, s) {
		l.input = s
	}
	if !SameBits(l.str, s) {
		l.str = s
	}
}

// RealmUpdateLegacyRegExpStaticProperties records the subject and capture indices of a RegExp match.
func RealmUpdateLegacyRegExpStaticProperties(r *RealmPart, s Value, caps []int) {
	r.setLegacyRegExpSubject(s)
	LegacyRegExpMatchSet(&r.legacyRegExp.match, caps)
}

// RealmUpdateLegacyRegExpStaticProperties2 records a match with a single span from start to end.
func RealmUpdateLegacyRegExpStaticProperties2(r *RealmPart, s Value, start, end int) {
	r.setLegacyRegExpSubject(s)
	LegacyRegExpMatchSet2(&r.legacyRegExp.match, start, end)
}

// RealmUpdateLegacyRegExpStaticPropertiesMatch records the subject and a pre-extracted legacy match.
func RealmUpdateLegacyRegExpStaticPropertiesMatch(r *RealmPart, s Value, m *LegacyRegExpMatch) {
	r.setLegacyRegExpSubject(s)
	LegacyRegExpMatchCopyFrom(&r.legacyRegExp.match, m)
}

// RealmInitLegacyRegExpStaticProperties initializes the legacy RegExp static properties of r to empty strings.
func RealmInitLegacyRegExpStaticProperties(r *RealmPart) {
	l := &r.legacyRegExp
	l.input = EmptyString()
	l.str = EmptyString()
	l.match.hasMatch = false
}

// RealmInvalidateLegacyRegExpStaticProperties clears the legacy RegExp static properties of r.
func RealmInvalidateLegacyRegExpStaticProperties(r *RealmPart) {
	l := &r.legacyRegExp
	l.input = Undefined
	l.str = Undefined
	l.match.hasMatch = false
}
