// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package json

import (
	"reflect"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func StringifyLimit(cx *engine.ExecutionContext, v, space value.Value, limit int) value.Value {
	var s Stringifier
	return s.stringify(cx, v, value.Undefined, space, limit)
}

var (
	AppendQuote = appendQuote
	ScanNumber  = scanNumber
	ScanString  = scanString
	Valid       = valid
)

const (
	MaxRetainedValues = maxRetainedValues
	MaxRetainedKeys   = maxRetainedKeys
	MaxRetainedPtrs   = maxRetainedPtrs
	MaxRetainedCaches = maxRetainedCaches
	StackSetThreshold = stackSetThreshold
)

func (s *Stringifier) ScratchCaps() (keysCap, getCachesCap int) {
	return cap(s.keys), cap(s.getCaches)
}

func (s *Stringifier) AllScratchCaps() (stackCap, keysCap, getCachesCap, toJSONCachesCap int) {
	return cap(s.stack), cap(s.keys), cap(s.getCaches), cap(s.toJSONCaches)
}

func (s *Stringifier) HasStackSet() bool {
	return s.stackSet != nil
}

func (p *Parser) AllScratchCaps() (valsCap, keysCap, recsCap int) {
	return cap(p.vals), cap(p.keys), cap(p.recs)
}

func assertZeroedCapacity[S ~[]E, E any](t *testing.T, name string, s S) {
	t.Helper()
	if len(s) != 0 {
		t.Errorf("%s: len = %d, want 0", name, len(s))
	}
	full := s[:cap(s)]
	for i := range full {
		if !reflect.ValueOf(full[i]).IsZero() {
			t.Errorf("%s[%d] (cap=%d) is non-zero: %#v", name, i, cap(s), full[i])
			return
		}
	}
}

func AssertParserClean(t *testing.T, p *Parser) {
	t.Helper()
	if p.cx != nil {
		t.Errorf("Parser.cx is non-nil")
	}
	if p.src != "" {
		t.Errorf("Parser.src is non-empty")
	}
	if len(p.frames) != 0 {
		t.Errorf("Parser.frames: len = %d, want 0", len(p.frames))
	}
	assertZeroedCapacity(t, "Parser.vals", p.vals)
	assertZeroedCapacity(t, "Parser.keys", p.keys)
	assertZeroedCapacity(t, "Parser.recs", p.recs)
}

func AssertStringifierClean(t *testing.T, s *Stringifier) {
	t.Helper()
	if s.busy {
		t.Errorf("Stringifier.busy is true")
	}
	if len(s.stackSet) != 0 {
		t.Errorf("Stringifier.stackSet: len = %d, want 0", len(s.stackSet))
	}
	assertZeroedCapacity(t, "Stringifier.stack", s.stack)
	assertZeroedCapacity(t, "Stringifier.keys", s.keys)
	assertZeroedCapacity(t, "Stringifier.getCaches", s.getCaches)
	assertZeroedCapacity(t, "Stringifier.toJSONCaches", s.toJSONCaches)
}

// ParseWithRecord is like [Parser.Parse], and also returns the parse record of the value.
func (p *Parser) ParseWithRecord(cx *engine.ExecutionContext, src wtf8.String) (value.Value, *record) {
	return p.parse(cx, src, value.Value{}, true)
}

// ObjectRecordStats returns the key slice length, entry slice length, and index map length of r.
func (r *record) ObjectRecordStats() (keysLen, entriesLen, indexLen int) {
	return len(r.keys), len(r.entries), len(r.index)
}
