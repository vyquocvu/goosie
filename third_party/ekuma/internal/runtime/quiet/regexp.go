// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/regexp"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// MatchRegExp matches re against the string s at the code unit index start, or after it unless re
// is sticky. It returns the code unit indices of the captures, or nil when there is no match. They
// are valid until the next match.
func (q Context) MatchRegExp(re *regexp.Regexp, s heap.Value, start int) ([]int, error) {
	m := heap.SpaceRegExpMatcher(q.realm.Space)
	str := s.String()
	ascii := heap.RealmIsASCII(q.realm, s)
	m.SetASCII(str, ascii)
	if !ascii && start > 0 && !heap.ValueIsShortString(s) {
		m.SetPosition(str, heap.ObjectSeek(heap.ValueRawObject(s), q.realm, start))
	}
	return re.Match(q.realm, m, str, start)
}

// findRegExp is like [Context.MatchRegExp], but it finds the first match at start or after it
// even when re is sticky.
func (q Context) findRegExp(re *regexp.Regexp, s heap.Value, start int) ([]int, error) {
	m := heap.SpaceRegExpMatcher(q.realm.Space)
	str := s.String()
	ascii := heap.RealmIsASCII(q.realm, s)
	m.SetASCII(str, ascii)
	if !ascii && start > 0 && !heap.ValueIsShortString(s) {
		m.SetPosition(str, heap.ObjectSeek(heap.ValueRawObject(s), q.realm, start))
	}
	return re.Find(q.realm, m, str, start)
}

// findRegExpBeforeEnd is like [Context.findRegExp], but when s is non-empty it only attempts
// matches starting strictly before the end of s.
func (q Context) findRegExpBeforeEnd(re *regexp.Regexp, s heap.Value, start int) ([]int, error) {
	m := heap.SpaceRegExpMatcher(q.realm.Space)
	str := s.String()
	ascii := heap.RealmIsASCII(q.realm, s)
	m.SetASCII(str, ascii)
	if !ascii && start > 0 && !heap.ValueIsShortString(s) {
		m.SetPosition(str, heap.ObjectSeek(heap.ValueRawObject(s), q.realm, start))
	}
	return re.FindBeforeEnd(q.realm, m, str, start)
}

// regExpMatchSpan returns the positions in the subject of the capture i of the last match, which
// must have succeeded.
func (q Context) regExpMatchSpan(i int) (start, end wtf8.Pos) {
	return heap.SpaceRegExpMatcher(q.realm.Space).Span(i)
}

// LastMatchCapture returns capture i of the match the realm matcher still holds, or undefined.
func (q Context) LastMatchCapture(s heap.Value, caps []int, i int) heap.Value {
	if caps[2*i] < 0 {
		return heap.Undefined
	}
	if s.IsASCII() || heap.ValueIsShortString(s) {
		return Capture(q, s, caps, i)
	}
	text := heap.ValueRawObject(s).String()
	start, end := q.regExpMatchSpan(i)
	if heap.ValidateExec {
		if !heap.SpaceRegExpMatcher(q.realm.Space).HasLastSubject(text) {
			panic("quiet: LastMatchCapture subject does not match matcher's last match")
		}
		if start.Unit != caps[2*i] || end.Unit != caps[2*i+1] {
			panic("quiet: LastMatchCapture caps do not match matcher's last match")
		}
	}
	if start.Byte == 0 && !start.Low && end.Byte == len(text) && !end.Low {
		return s
	}
	piece, cloned := wtf8.Slice(text, start, end)
	if cloned {
		return q.realm.NewOwnedString(piece)
	}
	return q.sliceString(s, piece)
}

// RecordRegExpMatch updates the legacy static properties of %RegExp% after a match of the RegExp
// object r against s with the capture indices caps. It does nothing when the [[Realm]] of r is not
// the current realm.
func (q Context) RecordRegExpMatch(r *heap.Object, s heap.Value, caps []int) {
	st, ok := heap.ObjectRegExpState(r)
	if !ok || st.Realm() != q.realm {
		return
	}
	if st.Legacy() {
		q.UpdateLegacyRegExpStaticProperties(s, caps)
		return
	}
	heap.RealmInvalidateLegacyRegExpStaticProperties(q.realm)
}

// recordRegExpMatch2 is like [Context.RecordRegExpMatch] for a match without capturing groups
// whose span is from start to end.
func (q Context) recordRegExpMatch2(r *heap.Object, s heap.Value, start, end int) {
	st, ok := heap.ObjectRegExpState(r)
	if !ok || st.Realm() != q.realm {
		return
	}
	if st.Legacy() {
		heap.RealmUpdateLegacyRegExpStaticProperties2(q.realm, s, start, end)
		return
	}
	heap.RealmInvalidateLegacyRegExpStaticProperties(q.realm)
}

// recordRegExpMatchSnapshot is like [Context.RecordRegExpMatch] using a pre-extracted legacy match.
func (q Context) recordRegExpMatchSnapshot(r *heap.Object, s heap.Value, m *heap.LegacyRegExpMatch) {
	st, ok := heap.ObjectRegExpState(r)
	if !ok || st.Realm() != q.realm {
		return
	}
	if st.Legacy() {
		heap.RealmUpdateLegacyRegExpStaticPropertiesMatch(q.realm, s, m)
		return
	}
	heap.RealmInvalidateLegacyRegExpStaticProperties(q.realm)
}

// UpdateLegacyRegExpStaticProperties implements UpdateLegacyRegExpStaticProperties for %RegExp%
// after a match against s with the capture indices caps.
func (q Context) UpdateLegacyRegExpStaticProperties(s heap.Value, caps []int) {
	heap.RealmUpdateLegacyRegExpStaticProperties(q.realm, s, caps)
}

// RegExpLastIndex returns the value of the own lastIndex property of o, or false when o may not
// have it as a writable data property where ExecutionContext.RegExpAlloc puts it.
func (q Context) RegExpLastIndex(o *heap.Object) (heap.Value, bool) {
	return heap.RealmRegExpLastIndex(q.realm, o)
}

// SetRegExpLastIndex sets the own lastIndex property of o to v and reports true, or reports
// false when o may not have it as a writable data property where ExecutionContext.RegExpAlloc puts it.
func (q Context) SetRegExpLastIndex(o *heap.Object, v heap.Value) bool {
	return heap.RealmSetRegExpLastIndex(q.realm, o, v)
}

// UnmodifiedRegExpMatcher returns the compiled pattern of o when o is an initialized RegExp object
// whose prototype is %RegExp.prototype% and whose only own property is a writable lastIndex, while
// the properties recorded by [heap.RealmPart.RecordRegExpOriginals] are unchanged, and nil
// otherwise. When it is not nil, those properties are the only ones that reading the recorded keys
// from o finds, and lastIndex is an ordinary data property.
func (q Context) UnmodifiedRegExpMatcher(o *heap.Object) *regexp.Regexp {
	return heap.RealmUnmodifiedRegExpMatcher(q.realm, o)
}
