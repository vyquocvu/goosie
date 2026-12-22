// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// IterationKind identifies what an iterator yields.
type IterationKind uint8

const (
	IterateKeys IterationKind = iota
	IterateValues
	IterateEntries
)

// PairStep is the outcome of a step of an iterator that yields pairs.
type PairStep uint8

const (
	// PairDeclined says that the step did nothing.
	PairDeclined PairStep = iota

	// PairDone says that the iterator is done.
	PairDone

	// PairYielded says that the iterator yielded the two values of a pair.
	PairYielded
)

type stringIterator struct {
	str wtf8.String
	pos int
}

// NewStringIterator returns a string iterator over s.
func NewStringIterator(s wtf8.String) *stringIterator {
	return &stringIterator{
		str: s,
	}
}

func (it *stringIterator) Str() wtf8.String { return it.str }

// Release clears the string reference once the iterator is exhausted.
func (it *stringIterator) Release() {
	it.str = ""
	it.pos = 0
}

func StringIteratorStep(q Context, _ *heap.Object, it *stringIterator) (heap.Value, bool) {
	if it.pos >= len(it.str) {
		it.Release()
		return heap.Undefined, false
	}
	_, size := wtf8.DecodeRune(it.str[it.pos:])
	s := it.str[it.pos : it.pos+size]
	it.pos += size
	if it.pos >= len(it.str) {
		it.Release()
	}
	return q.newString(s), true
}
