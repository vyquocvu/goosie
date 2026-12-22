// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"strings"

	"github.com/hajimehoshi/ekuma/internal/limits"
	"github.com/hajimehoshi/ekuma/internal/numconv"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/regexp"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/shortstrings"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

const maxRegExpKernelBytes = poll.Interval

func RegExpExecKernel(q Context, this, s heap.Value) (heap.Value, bool) {
	if !this.IsObject() || !s.IsString() || s.StringByteLength() > maxRegExpKernelBytes {
		return heap.Undefined, false
	}
	r := this.Object()
	re := r.RegExpMatcher()
	if re == nil || !plainMatchResult(re) {
		return heap.Undefined, false
	}
	lastIndex, ok := q.RegExpLastIndex(r)
	if !ok || !lastIndex.IsNumber() {
		return heap.Undefined, false
	}
	flags := re.Flags()
	stateful := flags&(regexp.FlagGlobal|regexp.FlagSticky) != 0
	var from int
	if stateful {
		index := numconv.ToLength(lastIndex.Number())
		if index > 0 && index > int64(s.StringLength()) {
			q.SetRegExpLastIndex(r, heap.Number(0))
			return heap.Null, true
		}
		from = int(index)
	}
	text := heap.RealmCachedStr(q.realm, s)
	if literal, matched, ok := r.RegExpLiteral(); ok && len(literal) <= maxRegExpKernelBytes {
		start, end := findLiteral(text, literal, s.IsASCII(), from, flags)
		if start < 0 {
			if stateful {
				q.SetRegExpLastIndex(r, heap.Number(0))
			}
			return heap.Null, true
		}
		if stateful {
			q.SetRegExpLastIndex(r, heap.Number(float64(end)))
		}
		q.recordRegExpMatch2(r, s, start, end)
		if q.discard {
			return heap.Undefined, true
		}
		return heap.ObjectValue(q.realm.NewLiteralMatchResult(matched, heap.Number(float64(start)), s)), true
	}
	ascii := heap.RealmIsASCII(q.realm, s)
	m := heap.SpaceRegExpMatcher(q.realm.Space)
	m.SetASCII(text, ascii)
	if !ascii && from > 0 && !heap.ValueIsShortString(s) {
		m.SetPosition(text, heap.ObjectSeek(heap.ValueRawObject(s), q.realm, from))
	}
	caps, err := re.Match(q.realm, m, text, from)
	if err != nil {
		return heap.Undefined, false
	}
	if caps == nil {
		if stateful {
			q.SetRegExpLastIndex(r, heap.Number(0))
		}
		return heap.Null, true
	}
	if stateful {
		q.SetRegExpLastIndex(r, heap.Number(float64(caps[1])))
	}
	n := re.GroupCount()
	if n == 0 {
		q.recordRegExpMatch2(r, s, caps[0], caps[1])
		if q.discard {
			return heap.Undefined, true
		}
		return heap.ObjectValue(q.realm.NewLiteralMatchResult(q.LastMatchCapture(s, caps, 0), heap.Number(float64(caps[0])), s)), true
	}
	q.RecordRegExpMatch(r, s, caps)
	if q.discard {
		return heap.Undefined, true
	}
	index := heap.Number(float64(caps[0]))
	a, elems := heap.RealmNewMatchResultStorage(q.realm, n+1, index, s)
	for i := 0; i <= n; i++ {
		heap.PollerPollAtIndex(&q.realm.Space.Poller, int64(i))
		elems[i] = q.LastMatchCapture(s, caps, i)
	}
	return heap.ObjectValue(a), true
}

func RegExpTestKernel(q Context, this, s heap.Value) (heap.Value, bool) {
	if !this.IsObject() || !s.IsString() || s.StringByteLength() > maxRegExpKernelBytes {
		return heap.Undefined, false
	}
	r := this.Object()
	re := q.UnmodifiedRegExpMatcher(r)
	if re == nil {
		return heap.Undefined, false
	}
	lastIndex, ok := q.RegExpLastIndex(r)
	if !ok || !lastIndex.IsNumber() {
		return heap.Undefined, false
	}
	flags := re.Flags()
	stateful := flags&(regexp.FlagGlobal|regexp.FlagSticky) != 0
	var from int
	if stateful {
		index := numconv.ToLength(lastIndex.Number())
		if index > 0 && index > int64(s.StringLength()) {
			q.SetRegExpLastIndex(r, heap.Number(0))
			return heap.False, true
		}
		from = int(index)
	}
	text := heap.RealmCachedStr(q.realm, s)
	if literal, _, ok := r.RegExpLiteral(); ok && len(literal) <= maxRegExpKernelBytes {
		start, end := findLiteral(text, literal, s.IsASCII(), from, flags)
		if start < 0 {
			if stateful {
				q.SetRegExpLastIndex(r, heap.Number(0))
			}
			return heap.False, true
		}
		if stateful {
			q.SetRegExpLastIndex(r, heap.Number(float64(end)))
		}
		q.recordRegExpMatch2(r, s, start, end)
		return heap.True, true
	}
	ascii := heap.RealmIsASCII(q.realm, s)
	m := heap.SpaceRegExpMatcher(q.realm.Space)
	m.SetASCII(text, ascii)
	if !ascii && from > 0 && !heap.ValueIsShortString(s) {
		m.SetPosition(text, heap.ObjectSeek(heap.ValueRawObject(s), q.realm, from))
	}
	caps, err := re.Match(q.realm, m, text, from)
	if err != nil {
		return heap.Undefined, false
	}
	if caps == nil {
		if stateful {
			q.SetRegExpLastIndex(r, heap.Number(0))
		}
		return heap.False, true
	}
	if stateful {
		q.SetRegExpLastIndex(r, heap.Number(float64(caps[1])))
	}
	recordRegExpMatch(q, r, s, re.GroupCount(), caps, caps[0], caps[1])
	return heap.True, true
}

func plainMatchResult(re *regexp.Regexp) bool {
	return len(re.Names()) == 0 && re.Flags()&regexp.FlagHasIndices == 0 && re.GroupCount() <= maxRegExpKernelBytes && int64(re.GroupCount())+1 <= heap.MaxValueSliceLen()
}

// findLiteral returns the UTF-16 span of the match or -1, -1 on a miss.
func findLiteral(s, literal wtf8.String, ascii bool, from int, flags regexp.Flags) (int, int) {
	sticky := flags&regexp.FlagSticky != 0
	byteOffset := from
	if !ascii {
		pos := wtf8.Seek(s, wtf8.Pos{}, from)
		byteOffset = pos.Byte
		if pos.Low {
			switch {
			case flags&(regexp.FlagUnicode|regexp.FlagUnicodeSets) != 0:
				from--
			case sticky:
				return -1, -1
			default:
				// A whole literal cannot start with the low half of the code point.
				from++
				byteOffset += 4
			}
		}
	}
	gap := literalByteIndex(s[byteOffset:], literal, sticky)
	if gap < 0 {
		return -1, -1
	}
	if ascii {
		start := from + gap
		return start, start + len(literal)
	}
	start := from + wtf8.Len(nil, s[byteOffset:byteOffset+gap])
	return start, start + wtf8.Len(nil, literal)
}

func literalByteIndex(s, literal wtf8.String, sticky bool) int {
	if sticky {
		if strings.HasPrefix(string(s), string(literal)) {
			return 0
		}
		return -1
	}
	return strings.Index(string(s), string(literal))
}

func StringReplaceKernel(q Context, this, pattern, replacement heap.Value) (heap.Value, bool) {
	if !this.IsString() || !replacement.IsString() ||
		this.StringByteLength() > maxRegExpKernelBytes || replacement.StringByteLength() > maxRegExpKernelBytes {
		return heap.Undefined, false
	}
	rep := heap.RealmCachedStr(q.realm, replacement)
	hasDollar := strings.IndexByte(string(rep), '$') >= 0
	ascii := this.IsASCII() && replacement.IsASCII()
	if hasDollar && !ascii {
		return heap.Undefined, false
	}
	text := heap.RealmCachedStr(q.realm, this)
	// Follow ECMA-262 #3009: primitive patterns do not consult @@replace, so String.prototype
	// and Object.prototype do not need to be checked here.
	if pattern.IsString() {
		if pattern.StringByteLength() > maxRegExpKernelBytes || !isWellFormedBounded(pattern) || !ascii && !wellFormedReplace(this, replacement) {
			return heap.Undefined, false
		}
		literal := heap.RealmCachedStr(q.realm, pattern)
		if !hasDollar && !shortReplacement(len(text), len(literal), len(rep), 1) {
			return heap.Undefined, false
		}
		if q.discard && !hasDollar {
			return heap.Undefined, true
		}
		start := strings.Index(string(text), string(literal))
		if start < 0 {
			return this, true
		}
		if hasDollar {
			return replaceOnceSubst(q, text, start, start+len(literal), nil, 0, rep)
		}
		return replaceOnce(q, text, start, start+len(literal), rep, ascii), true
	}
	if !pattern.IsObject() {
		return heap.Undefined, false
	}
	r := pattern.Object()
	literal, _, hasLiteral := r.RegExpLiteral()
	if !ascii && !hasLiteral {
		return heap.Undefined, false
	}
	re := q.UnmodifiedRegExpMatcher(r)
	if re == nil || !plainMatchResult(re) {
		return heap.Undefined, false
	}
	if lastIndex, _ := q.RegExpLastIndex(r); !lastIndex.IsNumber() {
		return heap.Undefined, false
	}
	flags := re.Flags()
	global, sticky := flags&regexp.FlagGlobal != 0, flags&regexp.FlagSticky != 0
	if sticky && !global {
		return heap.Undefined, false
	}
	if hasLiteral && len(literal) <= maxRegExpKernelBytes {
		if hasDollar {
			return replaceLiteralRegExpSubst(q, r, this, text, literal, rep, global, sticky)
		}
		maxMatches := 1
		if global {
			maxMatches = len(text) / len(literal)
		}
		if !shortReplacement(len(text), len(literal), len(rep), maxMatches) || !ascii && !wellFormedReplace(this, replacement) {
			return heap.Undefined, false
		}
		return replaceLiteralRegExp(q, r, this, text, literal, rep, ascii, global, sticky), true
	}
	if !ascii {
		return heap.Undefined, false
	}
	if hasDollar {
		if global && int64(len(text))*int64(len(rep)) > maxRegExpKernelBytes*4 {
			return heap.Undefined, false
		}
		return replaceRegExpSubst(q, r, re, this, text, rep, global)
	}
	maxMatches := 1
	if global {
		maxMatches = len(text) + 1
	}
	if !shortReplacement(len(text), 0, len(rep), maxMatches) {
		return heap.Undefined, false
	}
	return replaceRegExp(q, r, re, this, text, rep, global)
}

// isWellFormedBounded reports whether s is well formed and within maxRegExpKernelBytes.
func isWellFormedBounded(s heap.Value) bool {
	if heap.ValueIsShortString(s) {
		return shortstrings.IsWellFormed(heap.ValueShortStringBits(s))
	}
	if s.StringByteLength() > maxRegExpKernelBytes {
		return false
	}
	return wtf8.IsWellFormed(nil, heap.ValueRawObject(s).String())
}

// wellFormedReplace reports whether s and its replacement text are well formed and within
// maxRegExpKernelBytes. Removing a match or inserting replacement text can join lone surrogates.
func wellFormedReplace(s, replacement heap.Value) bool {
	return isWellFormedBounded(s) && isWellFormedBounded(replacement)
}

// Limit the output before setting lastIndex or recording matches. Larger results and any
// invalid string length error are handled by the generic call.
func shortReplacement(subject, match, replacement, maxMatches int) bool {
	n := int64(subject) + int64(max(replacement-match, 0))*int64(maxMatches)
	return n <= min(limits.MaxStringLength, maxRegExpKernelBytes)
}

func replacedString(q Context, b []byte, ascii bool) heap.Value {
	if ascii {
		return q.newASCIIStringBytes(b)
	}
	return q.newStringBytes(b)
}

func replacedBuilder(q Context, b *strings.Builder, ascii bool) heap.Value {
	return q.newStringBuilder(b, ascii)
}

func replaceOnce(q Context, text wtf8.String, start, end int, rep wtf8.String, ascii bool) heap.Value {
	n := len(text) - (end - start) + len(rep)
	if n <= shortstrings.MaxBytes {
		var buf [shortstrings.MaxBytes]byte
		out := append(buf[:0], text[:start]...)
		out = append(out, rep...)
		out = append(out, text[end:]...)
		return replacedString(q, out, ascii)
	}
	var b strings.Builder
	b.Grow(n)
	b.WriteString(string(text[:start]))
	b.WriteString(string(rep))
	b.WriteString(string(text[end:]))
	return replacedBuilder(q, &b, ascii)
}

func literalReplaceCapacity(textLen, litLen, repLen int) int {
	if repLen <= litLen {
		return textLen
	}
	maxOut := textLen + (repLen-litLen)*(textLen/litLen)
	if maxOut <= 2*textLen {
		return maxOut
	}
	return textLen + 2*(repLen-litLen)
}

func recordLiteralMatch(q Context, r *heap.Object, s heap.Value, text wtf8.String, byteStart, byteEnd int) {
	start, end := byteStart, byteEnd
	if !s.IsASCII() {
		start = wtf8.Len(q.realm, text[:byteStart])
		end = start + wtf8.Len(q.realm, text[byteStart:byteEnd])
	}
	q.recordRegExpMatch2(r, s, start, end)
}

func replaceLiteralRegExp(q Context, r *heap.Object, s heap.Value, text, literal, rep wtf8.String, ascii, global, sticky bool) heap.Value {
	gap := literalByteIndex(text, literal, sticky)
	if gap < 0 {
		if global {
			q.SetRegExpLastIndex(r, heap.Number(0))
		}
		return s
	}
	firstStart, firstEnd := gap, gap+len(literal)
	if !global {
		recordLiteralMatch(q, r, s, text, firstStart, firstEnd)
		if q.discard {
			return heap.Undefined
		}
		return replaceOnce(q, text, firstStart, firstEnd, rep, ascii)
	}
	if q.discard {
		lastStart, next := firstStart, firstEnd
		for {
			gap = literalByteIndex(text[next:], literal, sticky)
			if gap < 0 {
				break
			}
			lastStart = next + gap
			next = lastStart + len(literal)
		}
		q.SetRegExpLastIndex(r, heap.Number(0))
		recordLiteralMatch(q, r, s, text, lastStart, next)
		return heap.Undefined
	}
	lastStart, next := firstStart, firstEnd
	gap = literalByteIndex(text[next:], literal, sticky)
	if gap < 0 {
		q.SetRegExpLastIndex(r, heap.Number(0))
		recordLiteralMatch(q, r, s, text, lastStart, next)
		return replaceOnce(q, text, firstStart, firstEnd, rep, ascii)
	}
	var b strings.Builder
	b.Grow(literalReplaceCapacity(len(text), len(literal), len(rep)))
	b.WriteString(string(text[:firstStart]))
	b.WriteString(string(rep))
	for {
		lastStart = next + gap
		b.WriteString(string(text[next:lastStart]))
		b.WriteString(string(rep))
		next = lastStart + len(literal)
		gap = literalByteIndex(text[next:], literal, sticky)
		if gap < 0 {
			break
		}
	}
	b.WriteString(string(text[next:]))
	q.SetRegExpLastIndex(r, heap.Number(0))
	recordLiteralMatch(q, r, s, text, lastStart, next)
	return replacedBuilder(q, &b, ascii)
}

func recordRegExpMatch(q Context, r *heap.Object, s heap.Value, groupCount int, caps []int, start, end int) {
	if groupCount == 0 {
		q.recordRegExpMatch2(r, s, start, end)
		return
	}
	q.RecordRegExpMatch(r, s, caps)
}

func snapshotRegExpMatch(dst *heap.LegacyRegExpMatch, groupCount int, caps []int) {
	if groupCount == 0 {
		heap.LegacyRegExpMatchSet2(dst, caps[0], caps[1])
		return
	}
	heap.LegacyRegExpMatchSet(dst, caps)
}

func replaceRegExp(q Context, r *heap.Object, re *regexp.Regexp, s heap.Value, text, rep wtf8.String, global bool) (heap.Value, bool) {
	m := heap.SpaceRegExpMatcher(q.realm.Space)
	m.SetASCII(text, true)
	caps, err := re.Match(q.realm, m, text, 0)
	if err != nil {
		return heap.Undefined, false
	}
	if caps == nil {
		if global {
			q.SetRegExpLastIndex(r, heap.Number(0))
		}
		return s, true
	}
	firstStart, firstEnd := caps[0], caps[1]
	groupCount := re.GroupCount()
	if !global {
		recordRegExpMatch(q, r, s, groupCount, caps, firstStart, firstEnd)
		if q.discard {
			return heap.Undefined, true
		}
		return replaceOnce(q, text, firstStart, firstEnd, rep, true), true
	}
	var lastMatch heap.LegacyRegExpMatch
	snapshotRegExpMatch(&lastMatch, groupCount, caps)
	next := firstEnd
	pos := next
	if firstStart == next {
		pos++
	}
	if q.discard {
		for pos <= len(text) {
			m.SetASCII(text, true)
			caps, err = re.Match(q.realm, m, text, pos)
			if err != nil {
				return heap.Undefined, false
			}
			if caps == nil {
				break
			}
			snapshotRegExpMatch(&lastMatch, groupCount, caps)
			pos = caps[1]
			if caps[0] == pos {
				pos++
			}
		}
		q.SetRegExpLastIndex(r, heap.Number(0))
		q.recordRegExpMatchSnapshot(r, s, &lastMatch)
		return heap.Undefined, true
	}
	if pos <= len(text) {
		m.SetASCII(text, true)
		caps, err = re.Match(q.realm, m, text, pos)
		if err != nil {
			return heap.Undefined, false
		}
	} else {
		caps = nil
	}
	if caps == nil {
		q.SetRegExpLastIndex(r, heap.Number(0))
		q.recordRegExpMatchSnapshot(r, s, &lastMatch)
		return replaceOnce(q, text, firstStart, firstEnd, rep, true), true
	}
	var b strings.Builder
	b.Grow(max(len(text), len(text)-(firstEnd-firstStart)-(caps[1]-caps[0])+2*len(rep)))
	b.WriteString(string(text[:firstStart]))
	b.WriteString(string(rep))
	for {
		snapshotRegExpMatch(&lastMatch, groupCount, caps)
		lastStart := caps[0]
		b.WriteString(string(text[next:lastStart]))
		b.WriteString(string(rep))
		next = caps[1]
		pos = next
		if lastStart == next {
			pos++
		}
		if pos > len(text) {
			break
		}
		m.SetASCII(text, true)
		caps, err = re.Match(q.realm, m, text, pos)
		if err != nil {
			return heap.Undefined, false
		}
		if caps == nil {
			break
		}
	}
	b.WriteString(string(text[next:]))
	q.SetRegExpLastIndex(r, heap.Number(0))
	q.recordRegExpMatchSnapshot(r, s, &lastMatch)
	return replacedBuilder(q, &b, true), true
}

func writeLimitedASCII(b *strings.Builder, s wtf8.String) bool {
	if len(s) > maxRegExpKernelBytes-b.Len() {
		return false
	}
	b.WriteString(string(s))
	return true
}

func emitSubstChunk(b *strings.Builder, remain int, out *int, chunk wtf8.String) bool {
	if b != nil {
		return writeLimitedASCII(b, chunk)
	}
	if len(chunk) > remain-*out {
		return false
	}
	*out += len(chunk)
	return true
}

// scanSubstitutionASCII expands or measures ECMAScript GetSubstitution for ASCII subject and
// template with no named capturing groups. When b is non-nil it writes chunks bounded by
// maxRegExpKernelBytes; when b is nil it returns the total byte length bounded by remain.
func scanSubstitutionASCII(b *strings.Builder, remain int, text wtf8.String, start, end int, caps []int, groupCount int, template wtf8.String) (int, bool) {
	var out int
	for i := 0; i < len(template); {
		if template[i] != '$' || i+1 >= len(template) {
			j := strings.IndexByte(string(template[i+1:]), '$')
			if j < 0 {
				if !emitSubstChunk(b, remain, &out, template[i:]) {
					return 0, false
				}
				return out, true
			}
			if !emitSubstChunk(b, remain, &out, template[i:i+1+j]) {
				return 0, false
			}
			i += 1 + j
			continue
		}
		switch next := template[i+1]; {
		case next == '$':
			if !emitSubstChunk(b, remain, &out, "$") {
				return 0, false
			}
			i += 2
		case next == '&':
			if !emitSubstChunk(b, remain, &out, text[start:end]) {
				return 0, false
			}
			i += 2
		case next == '`':
			if !emitSubstChunk(b, remain, &out, text[:start]) {
				return 0, false
			}
			i += 2
		case next == '\'':
			if !emitSubstChunk(b, remain, &out, text[end:]) {
				return 0, false
			}
			i += 2
		case next >= '0' && next <= '9':
			digits := 1
			index := int(next - '0')
			if i+2 < len(template) && template[i+2] >= '0' && template[i+2] <= '9' {
				digits = 2
				index = index*10 + int(template[i+2]-'0')
			}
			if index > groupCount && digits == 2 {
				digits = 1
				index = int(next - '0')
			}
			if index >= 1 && index <= groupCount {
				if cs := caps[2*index]; cs >= 0 {
					if !emitSubstChunk(b, remain, &out, text[cs:caps[2*index+1]]) {
						return 0, false
					}
				}
			} else {
				if !emitSubstChunk(b, remain, &out, template[i:i+1+digits]) {
					return 0, false
				}
			}
			i += 1 + digits
		default:
			if !emitSubstChunk(b, remain, &out, "$") {
				return 0, false
			}
			i++
		}
	}
	return out, true
}

// appendSubstitutionASCII expands ECMAScript GetSubstitution for ASCII subject and template
// with no named capturing groups, returning false if the output exceeds maxRegExpKernelBytes.
func appendSubstitutionASCII(b *strings.Builder, text wtf8.String, start, end int, caps []int, groupCount int, template wtf8.String) bool {
	_, ok := scanSubstitutionASCII(b, 0, text, start, end, caps, groupCount, template)
	return ok
}

// substLenASCII computes the byte length of ECMAScript GetSubstitution for ASCII subject and
// template with no named capturing groups, returning false if it exceeds remain.
func substLenASCII(text wtf8.String, start, end int, caps []int, groupCount int, template wtf8.String, remain int) (int, bool) {
	return scanSubstitutionASCII(nil, remain, text, start, end, caps, groupCount, template)
}

func replaceOnceSubst(q Context, text wtf8.String, start, end int, caps []int, groupCount int, rep wtf8.String) (heap.Value, bool) {
	if q.discard {
		remain := maxRegExpKernelBytes - start - (len(text) - end)
		if remain < 0 {
			return heap.Undefined, false
		}
		if _, ok := substLenASCII(text, start, end, caps, groupCount, rep, remain); !ok {
			return heap.Undefined, false
		}
		return heap.Undefined, true
	}
	var b strings.Builder
	b.Grow(len(text))
	if !writeLimitedASCII(&b, text[:start]) ||
		!appendSubstitutionASCII(&b, text, start, end, caps, groupCount, rep) ||
		!writeLimitedASCII(&b, text[end:]) {
		return heap.Undefined, false
	}
	return replacedBuilder(q, &b, true), true
}

func replaceLiteralRegExpSubst(q Context, r *heap.Object, s heap.Value, text, literal, rep wtf8.String, global, sticky bool) (heap.Value, bool) {
	gap := literalByteIndex(text, literal, sticky)
	if gap < 0 {
		if global {
			q.SetRegExpLastIndex(r, heap.Number(0))
		}
		return s, true
	}
	firstStart, firstEnd := gap, gap+len(literal)
	if !global {
		v, ok := replaceOnceSubst(q, text, firstStart, firstEnd, nil, 0, rep)
		if !ok {
			return heap.Undefined, false
		}
		q.recordRegExpMatch2(r, s, firstStart, firstEnd)
		return v, true
	}
	if q.discard {
		remain := maxRegExpKernelBytes - firstStart
		if remain < 0 {
			return heap.Undefined, false
		}
		n, ok := substLenASCII(text, firstStart, firstEnd, nil, 0, rep, remain)
		if !ok {
			return heap.Undefined, false
		}
		remain -= n
		lastStart, next := firstStart, firstEnd
		for {
			gap = literalByteIndex(text[next:], literal, sticky)
			if gap < 0 {
				break
			}
			lastStart = next + gap
			if remain -= lastStart - next; remain < 0 {
				return heap.Undefined, false
			}
			next = lastStart + len(literal)
			n, ok = substLenASCII(text, lastStart, next, nil, 0, rep, remain)
			if !ok {
				return heap.Undefined, false
			}
			remain -= n
		}
		if len(text)-next > remain {
			return heap.Undefined, false
		}
		q.SetRegExpLastIndex(r, heap.Number(0))
		q.recordRegExpMatch2(r, s, lastStart, next)
		return heap.Undefined, true
	}
	var b strings.Builder
	b.Grow(len(text))
	lastStart, next := firstStart, firstEnd
	if !writeLimitedASCII(&b, text[:firstStart]) || !appendSubstitutionASCII(&b, text, firstStart, firstEnd, nil, 0, rep) {
		return heap.Undefined, false
	}
	for {
		gap = literalByteIndex(text[next:], literal, sticky)
		if gap < 0 {
			break
		}
		lastStart = next + gap
		if !writeLimitedASCII(&b, text[next:lastStart]) {
			return heap.Undefined, false
		}
		next = lastStart + len(literal)
		if !appendSubstitutionASCII(&b, text, lastStart, next, nil, 0, rep) {
			return heap.Undefined, false
		}
	}
	if !writeLimitedASCII(&b, text[next:]) {
		return heap.Undefined, false
	}
	q.SetRegExpLastIndex(r, heap.Number(0))
	q.recordRegExpMatch2(r, s, lastStart, next)
	return replacedBuilder(q, &b, true), true
}

func replaceRegExpSubst(q Context, r *heap.Object, re *regexp.Regexp, s heap.Value, text, rep wtf8.String, global bool) (heap.Value, bool) {
	m := heap.SpaceRegExpMatcher(q.realm.Space)
	m.SetASCII(text, true)
	caps, err := re.Match(q.realm, m, text, 0)
	if err != nil {
		return heap.Undefined, false
	}
	if caps == nil {
		if global {
			q.SetRegExpLastIndex(r, heap.Number(0))
		}
		return s, true
	}
	firstStart, firstEnd := caps[0], caps[1]
	groupCount := re.GroupCount()
	if !global {
		v, ok := replaceOnceSubst(q, text, firstStart, firstEnd, caps, groupCount, rep)
		if !ok {
			return heap.Undefined, false
		}
		recordRegExpMatch(q, r, s, groupCount, caps, firstStart, firstEnd)
		return v, true
	}
	var lastMatch heap.LegacyRegExpMatch
	snapshotRegExpMatch(&lastMatch, groupCount, caps)
	if q.discard {
		remain := maxRegExpKernelBytes - firstStart
		if remain < 0 {
			return heap.Undefined, false
		}
		n, ok := substLenASCII(text, firstStart, firstEnd, caps, groupCount, rep, remain)
		if !ok {
			return heap.Undefined, false
		}
		remain -= n
		lastStart, next := firstStart, firstEnd
		for {
			pos := next
			if lastStart == next {
				pos++
			}
			if pos > len(text) {
				break
			}
			m.SetASCII(text, true)
			caps, err = re.Match(q.realm, m, text, pos)
			if err != nil {
				return heap.Undefined, false
			}
			if caps == nil {
				break
			}
			lastStart = caps[0]
			if remain -= lastStart - next; remain < 0 {
				return heap.Undefined, false
			}
			next = caps[1]
			n, ok = substLenASCII(text, lastStart, next, caps, groupCount, rep, remain)
			if !ok {
				return heap.Undefined, false
			}
			remain -= n
			snapshotRegExpMatch(&lastMatch, groupCount, caps)
		}
		if len(text)-next > remain {
			return heap.Undefined, false
		}
		q.SetRegExpLastIndex(r, heap.Number(0))
		q.recordRegExpMatchSnapshot(r, s, &lastMatch)
		return heap.Undefined, true
	}
	var b strings.Builder
	b.Grow(len(text))
	lastStart, next := firstStart, firstEnd
	if !writeLimitedASCII(&b, text[:firstStart]) || !appendSubstitutionASCII(&b, text, firstStart, firstEnd, caps, groupCount, rep) {
		return heap.Undefined, false
	}
	for {
		pos := next
		if lastStart == next {
			pos++
		}
		if pos > len(text) {
			break
		}
		m.SetASCII(text, true)
		caps, err = re.Match(q.realm, m, text, pos)
		if err != nil {
			return heap.Undefined, false
		}
		if caps == nil {
			break
		}
		lastStart = caps[0]
		if !writeLimitedASCII(&b, text[next:lastStart]) {
			return heap.Undefined, false
		}
		next = caps[1]
		if !appendSubstitutionASCII(&b, text, lastStart, next, caps, groupCount, rep) {
			return heap.Undefined, false
		}
		snapshotRegExpMatch(&lastMatch, groupCount, caps)
	}
	if !writeLimitedASCII(&b, text[next:]) {
		return heap.Undefined, false
	}
	q.SetRegExpLastIndex(r, heap.Number(0))
	q.recordRegExpMatchSnapshot(r, s, &lastMatch)
	return replacedBuilder(q, &b, true), true
}

// UnmodifiedPattern returns the source and matcher of r when [Context.UnmodifiedRegExpMatcher]
// accepts r. It reports false otherwise.
func UnmodifiedPattern(q Context, r *heap.Object) (wtf8.String, *regexp.Regexp, bool) {
	m := q.UnmodifiedRegExpMatcher(r)
	if m == nil {
		return "", nil, false
	}
	src, _ := r.RegExpOriginal()
	return src, m, true
}

// AdvanceStringIndex implements AdvanceStringIndex.
func AdvanceStringIndex(poller poll.Poller, s heap.Value, index int64, unicode bool) int64 {
	if !unicode {
		return index + 1
	}
	n := int64(s.StringLength())
	if index+1 >= n {
		return index + 1
	}
	if u := s.UnitAt(poller, int(index)); wtf8.IsHighSurrogate(rune(u)) {
		if lo := s.UnitAt(poller, int(index)+1); wtf8.IsLowSurrogate(rune(lo)) {
			return index + 2
		}
	}
	return index + 1
}

// Capture returns the capture i of caps in s, or undefined.
func Capture(q Context, s heap.Value, caps []int, i int) heap.Value {
	a, b := caps[2*i], caps[2*i+1]
	if a < 0 {
		return heap.Undefined
	}
	if a == 0 && b == s.StringLength() {
		return s
	}
	return q.substring(s, a, b)
}

// StringSplitKernel is the 1-argument fast path for String.prototype.split with an unmodified RegExp.
func StringSplitKernel(q Context, this, sep heap.Value) (heap.Value, bool) {
	if !this.IsString() || !sep.IsObject() || this.StringByteLength() > maxRegExpKernelBytes {
		return heap.Undefined, false
	}
	r := sep.Object()
	re := q.UnmodifiedRegExpMatcher(r)
	if re == nil {
		return heap.Undefined, false
	}
	v, res := SplitUnmodified(q, r, re, this, ^uint32(0), re.Flags()&(regexp.FlagUnicode|regexp.FlagUnicodeSets) != 0)
	return v, res == heap.FastOK
}

// UnmodifiedStatus reports the outcome of a shared unmodified RegExp helper.
type UnmodifiedStatus uint8

const (
	UnmodifiedOK UnmodifiedStatus = iota
	UnmodifiedDeclined
	UnmodifiedStackOverflow
	UnmodifiedLengthOverflow
)

// StringMatchKernel is the 1-argument fast path for String.prototype.match with an unmodified RegExp.
func StringMatchKernel(q Context, this, pat heap.Value) (heap.Value, bool) {
	if !this.IsString() || !pat.IsObject() || this.StringByteLength() > maxRegExpKernelBytes {
		return heap.Undefined, false
	}
	r := pat.Object()
	re := q.UnmodifiedRegExpMatcher(r)
	if re == nil || !plainMatchResult(re) {
		return heap.Undefined, false
	}
	if lastIndex, ok := q.RegExpLastIndex(r); !ok || !lastIndex.IsNumber() {
		return heap.Undefined, false
	}
	if re.Flags()&regexp.FlagGlobal == 0 {
		return RegExpExecKernel(q, pat, this)
	}
	v, st := MatchGlobalUnmodified(q, r, re, this, true)
	return v, st == UnmodifiedOK
}

// MatchGlobalUnmodified collects all global matches of re against s for an unmodified RegExp r.
// When kernel is true, failures decline without mutating r; otherwise lastIndex and legacy match
// properties are committed even before returning UnmodifiedStackOverflow.
func MatchGlobalUnmodified(q Context, r *heap.Object, re *regexp.Regexp, s heap.Value, kernel bool) (heap.Value, UnmodifiedStatus) {
	size := s.StringLength()
	maxLen := heap.MaxValueSliceLen()
	if kernel && int64(size) >= maxLen {
		return heap.Undefined, UnmodifiedDeclined
	}
	text := heap.RealmCachedStr(q.realm, s)
	ascii := s.IsASCII()
	flags := re.Flags()
	unicodeMatching := flags&(regexp.FlagUnicode|regexp.FlagUnicodeSets) != 0
	m := heap.SpaceRegExpMatcher(q.realm.Space)
	groupCount := re.GroupCount()
	var out []heap.Value
	var lastMatch heap.LegacyRegExpMatch
	var curPos wtf8.Pos
	var hasCurPos bool
	for pos := 0; pos <= size; {
		if !kernel {
			heap.PollerPollAtIndex(&q.realm.Space.Poller, int64(len(out)))
		}
		m.SetASCII(text, ascii)
		if !ascii && pos > 0 {
			if hasCurPos && curPos.Unit == pos {
				m.SetPosition(text, curPos)
			} else if hasCurPos && pos > curPos.Unit && pos-curPos.Unit <= 2 {
				curPos = wtf8.Seek(text, curPos, pos)
				m.SetPosition(text, curPos)
			} else if !heap.ValueIsShortString(s) {
				curPos = heap.ObjectSeek(heap.ValueRawObject(s), q.realm, pos)
				hasCurPos = true
				m.SetPosition(text, curPos)
			}
		}
		caps, err := re.Match(q.realm, m, text, pos)
		if err != nil {
			if kernel {
				return heap.Undefined, UnmodifiedDeclined
			}
			if lastMatch.HasMatch() {
				q.recordRegExpMatchSnapshot(r, s, &lastMatch)
			}
			q.SetRegExpLastIndex(r, heap.Number(float64(pos)))
			return heap.Undefined, UnmodifiedStackOverflow
		}
		if caps == nil {
			break
		}
		if !ascii {
			_, curPos = m.Span(0)
			hasCurPos = true
		}
		snapshotRegExpMatch(&lastMatch, groupCount, caps)
		if !q.discard {
			if int64(len(out)) >= maxLen {
				if kernel {
					return heap.Undefined, UnmodifiedDeclined
				}
				if lastMatch.HasMatch() {
					q.recordRegExpMatchSnapshot(r, s, &lastMatch)
				}
				q.SetRegExpLastIndex(r, heap.Number(float64(caps[1])))
				return heap.Undefined, UnmodifiedLengthOverflow
			}
			out = append(out, q.LastMatchCapture(s, caps, 0))
		}
		pos = caps[1]
		if caps[0] == pos {
			pos = int(AdvanceStringIndex(q.realm, s, int64(pos), unicodeMatching))
		}
	}
	q.SetRegExpLastIndex(r, heap.Number(0))
	if lastMatch.HasMatch() {
		q.recordRegExpMatchSnapshot(r, s, &lastMatch)
	}
	if q.discard {
		return heap.Undefined, UnmodifiedOK
	}
	if !lastMatch.HasMatch() {
		return heap.Null, UnmodifiedOK
	}
	return heap.ObjectValue(q.newArray(out)), UnmodifiedOK
}

// ReplaceUnmodified replaces matches of an unmodified RegExp rx in s using string template.
// It handles global and non-global (non-sticky) flags, UTF-16/WTF-8 subjects, and all
// GetSubstitution sequences including named captures.
func ReplaceUnmodified(q Context, rx *heap.Object, re *regexp.Regexp, s heap.Value, template wtf8.String) (heap.Value, UnmodifiedStatus) {
	if v, ok := q.RegExpLastIndex(rx); !ok || !v.IsNumber() {
		return heap.Undefined, UnmodifiedDeclined
	}
	f := re.Flags()
	global := f&regexp.FlagGlobal != 0
	if !global && f&regexp.FlagSticky != 0 {
		return heap.Undefined, UnmodifiedDeclined
	}
	fullUnicode := f&(regexp.FlagUnicode|regexp.FlagUnicodeSets) != 0
	if global {
		q.SetRegExpLastIndex(rx, heap.Number(0))
	}
	length := s.StringLength()
	hasDollar := wtf8.IndexByte(q.realm, template, '$') >= 0
	b := wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
	var pacer poll.Pacer
	next := 0
	found := false
	for pos := 0; pos <= length; {
		pacer.Step(q.realm)
		caps, err := q.MatchRegExp(re, s, pos)
		if err != nil {
			return heap.Undefined, UnmodifiedStackOverflow
		}
		if caps == nil {
			break
		}
		if !found {
			b.Grow(min(s.StringByteLength(), poll.Interval))
			found = true
		}
		q.RecordRegExpMatch(rx, s, caps)
		if next >= 0 {
			if !hasDollar {
				if caps[0] >= next {
					if !b.TryWriteString(q.realm, s.Substring(q.realm, next, caps[0])) || !b.TryWriteString(q.realm, template) {
						next = -1
						b = wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
					} else {
						next = caps[1]
					}
				}
			} else {
				next = substituteDirectMatch(q.realm, &pacer, &b, s, length, template, re, caps, next)
				if next < 0 {
					b = wtf8.LimitedBuilder{Limit: limits.MaxStringLength}
				}
			}
		}
		if !global {
			break
		}
		pos = caps[1]
		if caps[0] == caps[1] {
			pos = int(AdvanceStringIndex(q.realm, s, int64(pos), fullUnicode))
		}
		q.SetRegExpLastIndex(rx, heap.Number(float64(pos)))
	}
	if global {
		q.SetRegExpLastIndex(rx, heap.Number(0))
	}
	if !found {
		return s, UnmodifiedOK
	}
	if next < 0 {
		return heap.Undefined, UnmodifiedLengthOverflow
	}
	if next < length {
		if !b.TryWriteString(q.realm, s.Substring(q.realm, next, length)) {
			return heap.Undefined, UnmodifiedLengthOverflow
		}
	}
	return q.realm.NewBuilderString(&b.Builder), UnmodifiedOK
}

// substituteDirectMatch writes the unmatched prefix [next, caps[0]) and the GetSubstitution
// expansion of template for caps into b, returning the index after the match or -1 on overflow.
func substituteDirectMatch(poller poll.Poller, pacer *poll.Pacer, b *wtf8.LimitedBuilder, s heap.Value, length int, template wtf8.String, re *regexp.Regexp, caps []int, next int) int {
	start, end := caps[0], caps[1]
	if start < next {
		return next
	}
	if start > next {
		if !b.TryWriteString(poller, s.Substring(poller, next, start)) {
			return -1
		}
	}
	ncaps := len(caps)/2 - 1
	hasNamed := re != nil && len(re.Names()) > 0
	noGT := false
	for i := 0; i < len(template); {
		pacer.Step(poller)
		c := template[i]
		if c != '$' || i+1 >= len(template) {
			j := wtf8.IndexByte(poller, template[i+1:], '$')
			if j < 0 {
				pacer.Steps(poller, len(template)-i)
				if !b.TryWriteString(poller, template[i:]) {
					return -1
				}
				break
			}
			chunk := template[i : i+1+j]
			pacer.Steps(poller, len(chunk))
			if !b.TryWriteString(poller, chunk) {
				return -1
			}
			i += 1 + j
			continue
		}
		switch nextCh := template[i+1]; {
		case nextCh == '$':
			if !b.TryWriteString(poller, "$") {
				return -1
			}
			i += 2
		case nextCh == '&':
			if !b.TryWriteString(poller, s.Substring(poller, start, end)) {
				return -1
			}
			i += 2
		case nextCh == '`':
			if !b.TryWriteString(poller, s.Substring(poller, 0, start)) {
				return -1
			}
			i += 2
		case nextCh == '\'':
			if end < length {
				if !b.TryWriteString(poller, s.Substring(poller, end, length)) {
					return -1
				}
			}
			i += 2
		case nextCh >= '0' && nextCh <= '9':
			digits := 1
			index := int(nextCh - '0')
			if i+2 < len(template) && template[i+2] >= '0' && template[i+2] <= '9' {
				digits = 2
				index = index*10 + int(template[i+2]-'0')
			}
			if index > ncaps && digits == 2 {
				digits = 1
				index = int(nextCh - '0')
			}
			ref := template[i : i+1+digits]
			if index >= 1 && index <= ncaps {
				if a := caps[2*index]; a >= 0 {
					if !b.TryWriteString(poller, s.Substring(poller, a, caps[2*index+1])) {
						return -1
					}
				}
			} else {
				if !b.TryWriteString(poller, ref) {
					return -1
				}
			}
			i += len(ref)
		case nextCh == '<':
			if !hasNamed || noGT {
				if !b.TryWriteString(poller, "$<") {
					return -1
				}
				i += 2
				continue
			}
			gt := wtf8.IndexByte(poller, template[i:], '>')
			if gt < 0 {
				pacer.Steps(poller, len(template)-i)
				noGT = true
				if !b.TryWriteString(poller, "$<") {
					return -1
				}
				i += 2
				continue
			}
			name := template[i+2 : i+gt]
			pacer.Steps(poller, gt+1+len(name))
			for _, gi := range re.GroupIndices(name) {
				pacer.Step(poller)
				if a := caps[2*gi]; a >= 0 {
					if !b.TryWriteString(poller, s.Substring(poller, a, caps[2*gi+1])) {
						return -1
					}
					break
				}
			}
			i += gt + 1
		default:
			if !b.TryWriteString(poller, "$") {
				return -1
			}
			i++
		}
	}
	return end
}

// SplitUnmodified returns the array of at most lim strings that splitting s by the matches of re
// makes, when [Context.UnmodifiedRegExpMatcher] accepts r. It returns [heap.FastOverflow] when
// the result would exceed [heap.MaxValueSliceLen], or [heap.FastDeclined] otherwise.
func SplitUnmodified(qx Context, r *heap.Object, re *regexp.Regexp, s heap.Value, lim uint32, unicodeMatching bool) (result heap.Value, status heap.FastResult) {
	if qx.UnmodifiedRegExpMatcher(r) == nil {
		return heap.Undefined, heap.FastDeclined
	}
	maxLen := heap.MaxValueSliceLen()
	size := s.StringLength()
	if size == 0 {
		// The splitter is sticky and its lastIndex is 0, so it can only match at 0.
		caps, err := qx.findRegExp(re, s, 0)
		if err != nil {
			return heap.Undefined, heap.FastDeclined
		}
		if caps != nil {
			qx.UpdateLegacyRegExpStaticProperties(s, caps)
			if qx.discard {
				return heap.Undefined, heap.FastOK
			}
			return heap.ObjectValue(qx.newArray(nil)), heap.FastOK
		}
		if maxLen < 1 {
			return heap.Undefined, heap.FastOverflow
		}
		if qx.discard {
			return heap.Undefined, heap.FastOK
		}
		return heap.ObjectValue(qx.newArray([]heap.Value{s})), heap.FastOK
	}
	var lastMatch heap.LegacyRegExpMatch
	// The match precedes the append that can overflow. A declined split is retried.
	defer func() {
		if (status == heap.FastOK || status == heap.FastOverflow) && lastMatch.HasMatch() {
			heap.RealmUpdateLegacyRegExpStaticPropertiesMatch(qx.realm, s, &lastMatch)
		}
	}()
	if qx.discard {
		var count uint64
		var pacer poll.Pacer
		p, q := 0, 0
		for q < size {
			pacer.Step(&qx.realm.Poller)
			caps, err := qx.findRegExpBeforeEnd(re, s, q)
			if err != nil {
				return heap.Undefined, heap.FastDeclined
			}
			if caps == nil || caps[0] >= size {
				break
			}
			heap.LegacyRegExpMatchSet(&lastMatch, caps)
			q = caps[0]
			end := caps[1]
			if end == p {
				q = int(AdvanceStringIndex(qx.realm, s, int64(q), unicodeMatching))
				continue
			}
			if int64(count) >= maxLen {
				return heap.Undefined, heap.FastOverflow
			}
			count++
			if count == uint64(lim) {
				return heap.Undefined, heap.FastOK
			}
			p = end
			if ng := uint64(len(caps)/2 - 1); ng > 0 {
				add := min(ng, uint64(lim)-count)
				if int64(add) > maxLen-int64(count) {
					return heap.Undefined, heap.FastOverflow
				}
				count += add
				if count == uint64(lim) {
					return heap.Undefined, heap.FastOK
				}
			}
			q = p
		}
		if int64(count) >= maxLen {
			return heap.Undefined, heap.FastOverflow
		}
		return heap.Undefined, heap.FastOK
	}
	var out []heap.Value
	var pacer poll.Pacer
	p, q := 0, 0
	for q < size {
		pacer.Step(&qx.realm.Poller)
		caps, err := qx.findRegExpBeforeEnd(re, s, q)
		if err != nil {
			return heap.Undefined, heap.FastDeclined
		}
		if caps == nil || caps[0] >= size {
			break
		}
		heap.LegacyRegExpMatchSet(&lastMatch, caps)
		q = caps[0]
		end := caps[1]
		if end == p {
			q = int(AdvanceStringIndex(qx.realm, s, int64(q), unicodeMatching))
			continue
		}
		var ok bool
		if out, ok = heap.AppendValue(&qx.realm.Poller, out, qx.substring(s, p, q)); !ok {
			return heap.Undefined, heap.FastOverflow
		}
		if uint32(len(out)) == lim {
			return heap.ObjectValue(qx.newArray(out)), heap.FastOK
		}
		p = end
		for i := 1; i < len(caps)/2; i++ {
			pacer.Step(&qx.realm.Poller)
			if out, ok = heap.AppendValue(&qx.realm.Poller, out, Capture(qx, s, caps, i)); !ok {
				return heap.Undefined, heap.FastOverflow
			}
			if uint32(len(out)) == lim {
				return heap.ObjectValue(qx.newArray(out)), heap.FastOK
			}
		}
		q = p
	}
	var ok bool
	if out, ok = heap.AppendValue(&qx.realm.Poller, out, qx.substring(s, p, size)); !ok {
		return heap.Undefined, heap.FastOverflow
	}
	return heap.ObjectValue(qx.newArray(out)), heap.FastOK
}
