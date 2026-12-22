// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin

import (
	"math"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/unorm"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

const MaxInitialDecodeCap = maxInitialDecodeCap

func FromBase64CapForTest(cx *engine.ExecutionContext, s wtf8.String) int {
	return cap(fromBase64(cx, s, false, "loose", math.MaxInt).bytes)
}

func FromHexCapForTest(cx *engine.ExecutionContext, sVal value.Value) int {
	return cap(fromHex(cx, sVal, math.MaxInt).bytes)
}

func MapInChunksLimitedForTest(cx *engine.ExecutionContext, s string, limit int, fLimited func(poller poll.Poller, s string, start, end, rem int) (string, bool)) (string, bool) {
	return mapInChunksLimited(cx, s, limit, stringMapping{
		fLimited: fLimited,
		boundary: lastBoundary(unorm.NFD),
	})
}

var (
	CompareNFC              = compareNFC
	AppendStringPart        = appendStringPart
	ReplacementCapacity     = replacementCapacity
	RegExpEscape            = regExpEscape
	TypedArrayJoinOverflows = typedArrayJoinOverflows
	JoinSeparatorsOverflow  = joinSeparatorsOverflow
	LockedRuns              = lockedRuns
)

// RegExpStringIteratorRefs returns the matcher and input string objects held by a RegExp String
// Iterator, and reports whether v is one.
func RegExpStringIteratorRefs(v value.Value) (r, s *value.Object, ok bool) {
	st, ok := value.IteratorState(v).(*regexpStringIterator)
	if !ok {
		return nil, nil, false
	}
	var so *value.Object
	if !st.s.IsUndefined() {
		so = engine.MaterializeString(st.s)
	}
	return st.r, so, true
}

func ShadowRealmExportGetter(cx *engine.ExecutionContext, target engine.RealmRef, name value.Value) value.Value {
	st := &shadowRealmImport{
		target:     target,
		exportName: name,
	}
	return value.ObjectValue(cx.NewNativeWithState("", 1, nativeShadowRealmExportGetter, st))
}

func ConcatInputStorage(iter value.Value) weak.Pointer[concatInput] {
	h := value.IteratorState(iter).(*iteratorHelper).body.(*concatHelper)
	return weak.Make(&h.inputs[0])
}
