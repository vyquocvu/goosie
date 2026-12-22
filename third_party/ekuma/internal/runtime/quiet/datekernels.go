// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"math"
	"sync/atomic"

	"github.com/hajimehoshi/ekuma/internal/datetime"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

var hasDateTimeZoneNameHook atomic.Bool

// SetDateTimeZoneNameHook records whether Date formatting calls a name hook.
func SetDateTimeZoneNameHook(present bool) {
	hasDateTimeZoneNameHook.Store(present)
}

func DateNowKernel(q Context, this heap.Value) (heap.Value, bool) {
	// A host clock can reenter JavaScript and observe the native call frame.
	ms, ok := q.systemUTCEpochMilliseconds()
	return heap.Number(ms), ok
}

func DateParseKernel(q Context, this, text heap.Value) (heap.Value, bool) {
	if !text.IsString() || text.StringByteLength() > 256 {
		return heap.Undefined, false
	}
	tz, ok := q.defaultTimeZone()
	if !ok {
		s := text.String()
		// A parenthesized suffix can require the host's time zone name.
		if len(s) > 0 && s[len(s)-1] == ')' {
			return heap.Undefined, false
		}
		t, parsed := datetime.ParseUTCOnly(q.realm, string(s))
		if !parsed {
			return heap.Undefined, false
		}
		return heap.Number(t), true
	}
	return heap.Number(datetime.Parse(q.realm, string(text.String()), tz)), true
}

func DateToISOStringKernel(q Context, this heap.Value) (heap.Value, bool) {
	t, ok := heap.ThisTimeValue(this)
	if !ok || math.IsNaN(t) {
		return heap.Undefined, false
	}
	var buf [32]byte
	return q.newASCIIStringBytes(datetime.AppendISOString(buf[:0], t)), true
}

func DateToUTCStringKernel(q Context, this heap.Value) (heap.Value, bool) {
	t, ok := heap.ThisTimeValue(this)
	if !ok {
		return heap.Undefined, false
	}
	if math.IsNaN(t) {
		return q.newString("Invalid Date"), true
	}
	var buf [40]byte
	return q.newASCIIStringBytes(datetime.AppendUTCString(buf[:0], t)), true
}

func DateToStringKernel(q Context, this heap.Value) (heap.Value, bool) {
	if hasDateTimeZoneNameHook.Load() {
		return heap.Undefined, false
	}
	t, ok := heap.ThisTimeValue(this)
	if !ok {
		return heap.Undefined, false
	}
	if math.IsNaN(t) {
		return q.newString("Invalid Date"), true
	}
	tz, ok := q.defaultTimeZone()
	if !ok {
		return heap.Undefined, false
	}
	offset, name := tz.Offset(t)
	// The short kernel cannot poll while copying a host-supplied name.
	if len(name) > 64 {
		return heap.Undefined, false
	}
	var buf [64]byte
	b := datetime.AppendString(buf[:0], t, offset, name)
	if wtf8.IsASCII(wtf8.String(b)) {
		return q.newASCIIStringBytes(b), true
	}
	return q.newString(wtf8.FromValidUTF8(q.realm, string(b))), true
}
