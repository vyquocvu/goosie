// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:generate go run gen.go

// Package cldr holds the data of the Unicode Common Locale Data Repository that Intl uses,
// generated from a CLDR release.
//
// Each table is a [Map] or [stringTable] named after the CLDR data it comes from. Locale
// identifiers in the tables are BCP 47 language tags with "und" for the root locale.
//
// The tables are under the Unicode License v3 in internal/unicode/LICENSE.
package cldr

import (
	"bytes"
	"compress/flate"
	"io"
	"iter"
	"math"
	"slices"
	"strings"
	"sync"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/xerrors"
)

// stringTable is a sorted list of strings.
type stringTable struct {
	data string
	// ends holds the end offset in data of each string; a string starts where the previous
	// one ends.
	ends []uint32
}

// Len returns the number of strings in s.
func (s stringTable) Len() int {
	return len(s.ends)
}

// At returns the string i of s.
func (s stringTable) At(i int) string {
	var start uint32
	if i > 0 {
		start = s.ends[i-1]
	}
	return s.data[start:s.ends[i]]
}

// index returns the index of x in s, or -1 when s does not contain x.
func (s stringTable) index(x string) int {
	lo, hi := 0, len(s.ends)
	for lo < hi {
		m := int(uint(lo+hi) >> 1)
		switch c := strings.Compare(s.At(m), x); {
		case c == 0:
			return m
		case c < 0:
			lo = m + 1
		default:
			hi = m
		}
	}
	return -1
}

// Contains reports whether s contains x.
func (s stringTable) Contains(x string) bool {
	return s.index(x) >= 0
}

// Map maps the sorted strings of keys to the strings of values with the same index.
type Map struct {
	keys stringTable
	// values holds the values of m, except those that blocks holds, which are empty here.
	values stringTable
	blocks *blocks
}

// Lookup returns the value of the key k, and reports whether m has the key.
func (m Map) Lookup(k string) (string, bool) {
	i := m.keys.index(k)
	if i < 0 {
		return "", false
	}
	return m.Value(i), true
}

// Len returns the number of keys in m.
func (m Map) Len() int {
	return m.keys.Len()
}

// Key returns the key i of m in sorted order.
func (m Map) Key(i int) string {
	return m.keys.At(i)
}

// Value returns the value of the key i of m.
func (m Map) Value(i int) string {
	if v := m.values.At(i); v != "" || m.blocks == nil {
		return v
	}
	return m.blocks.value(i, m.values.data)
}

// blocks holds the values of a Map compressed with DEFLATE in blocks of consecutive keys.
// Every non-empty value of the Map that the Map's values do not hold is in a block. The preset
// dictionary of every block is the end of the data of the Map's values, at most
// [maxDictSize] bytes.
type blocks struct {
	// data is the compressed blocks, one after another.
	data string
	// firstKeys holds the index of the first key of each block. The keys of a block end
	// where the next block starts.
	firstKeys []uint32
	// dataEnds holds the end offset in data of each block; a block starts where the
	// previous one ends.
	dataEnds []uint32
	// valueEnds holds, for each key, the end offset of its value in the inflated block that
	// holds the key; a value starts where the previous one of the same block ends.
	valueEnds []uint32
	// inflated holds the inflated blocks, in the order of firstKeys.
	inflated []inflatedBlock
}

const (
	blockMRUSize = 64
	blockMRUHot  = 8
)

var (
	blockMu  sync.RWMutex
	blockMRU [blockMRUSize]*string
)

func pinBlockLocked(s *string) {
	if blockMRU[0] == s {
		return
	}
	for i := 1; i < len(blockMRU); i++ {
		if blockMRU[i] == s {
			copy(blockMRU[1:i+1], blockMRU[0:i])
			blockMRU[0] = s
			return
		}
	}
	copy(blockMRU[1:], blockMRU[:len(blockMRU)-1])
	blockMRU[0] = s
}

func pinBlock(s *string) {
	blockMu.Lock()
	defer blockMu.Unlock()
	pinBlockLocked(s)
}

type inflatedBlock struct {
	wp weak.Pointer[string]
}

// maxDictSize is the maximum size of a preset dictionary of DEFLATE.
const maxDictSize = 32 << 10

// value returns the value of the key i, which is in a block, with dict the data of the values
// of the Map.
func (b *blocks) value(i int, dict string) string {
	j, ok := slices.BinarySearch(b.firstKeys, uint32(i))
	if !ok {
		j--
	}
	data := b.block(j, dict)
	var start uint32
	if uint32(i) > b.firstKeys[j] {
		start = b.valueEnds[i-1]
	}
	return data[start:b.valueEnds[i]]
}

func (b *blocks) peekBlock(j int) (s *string, hot bool) {
	blockMu.RLock()
	defer blockMu.RUnlock()
	s = b.inflated[j].wp.Value()
	if s != nil {
		hot = slices.Contains(blockMRU[:blockMRUHot], s)
	}
	return s, hot
}

func (b *blocks) storeBlock(j int, data string) string {
	blockMu.Lock()
	defer blockMu.Unlock()
	if existing := b.inflated[j].wp.Value(); existing != nil {
		pinBlockLocked(existing)
		return *existing
	}
	s := new(string)
	*s = data
	b.inflated[j].wp = weak.Make(s)
	pinBlockLocked(s)
	return *s
}

// block returns the inflated block j.
func (b *blocks) block(j int, dict string) string {
	if s, hot := b.peekBlock(j); s != nil {
		if !hot {
			pinBlock(s)
		}
		return *s
	}
	data, err := b.inflate(j, dict[max(0, len(dict)-maxDictSize):])
	if err != nil {
		panic(err)
	}
	return b.storeBlock(j, data)
}

// inflate inflates the block j with the preset dictionary dict.
func (b *blocks) inflate(j int, dict string) (string, error) {
	var start uint32
	if j > 0 {
		start = b.dataEnds[j-1]
	}
	endKey := uint32(len(b.valueEnds))
	if j+1 < len(b.firstKeys) {
		endKey = b.firstKeys[j+1]
	}
	firstKey := b.firstKeys[j]
	var size uint32
	for k := endKey; k > firstKey; k-- {
		if b.valueEnds[k-1] > 0 {
			size = b.valueEnds[k-1]
			break
		}
	}
	r := flate.NewReaderDict(strings.NewReader(b.data[start:b.dataEnds[j]]), []byte(dict))
	defer r.Close()
	var out bytes.Buffer
	if size > 0 && size <= math.MaxInt32-bytes.MinRead {
		out.Grow(int(size) + bytes.MinRead)
	}
	if _, err := io.Copy(&out, r); err != nil {
		return "", &xerrors.InternalError{
			Op:  "inflate CLDR block",
			Err: err,
		}
	}
	return out.String(), nil
}

// absent is the value of a field of a calendar table that the calendar does not have, although
// the tables that it falls back to have one.
const absent = "\x00"

// FieldStatus reports the result of looking up a field in a CLDR record.
type FieldStatus uint8

const (
	// FieldMissing means the record does not contain the key; callers should continue inheritance.
	FieldMissing FieldStatus = iota
	// FieldBlocked means the record explicitly blocks inheritance of the key (encoded as [absent]).
	FieldBlocked
	// FieldPresent means the record contains a concrete value for the key.
	FieldPresent
)

// fieldValue is a field entry yielded by [RecordFields].
type fieldValue struct {
	Value   string
	Blocked bool
}

// Field returns the value of the field key in record, a sequence of fields that each start
// with U+001E and hold a key and a value separated by U+001F, and its [FieldStatus].
func Field(record, key string) (string, FieldStatus) {
	if len(key) > len(record)-2 {
		return "", FieldMissing
	}
	_, v, ok := strings.Cut(record, "\x1e"+key+"\x1f")
	if !ok {
		return "", FieldMissing
	}
	if k := strings.IndexByte(v, '\x1e'); k >= 0 {
		v = v[:k]
	}
	if v == absent {
		return "", FieldBlocked
	}
	return strings.Clone(v), FieldPresent
}

// RecordFields returns the keys and structured values of the fields of record, separating
// blocked ([absent]) fields from present values.
func RecordFields(record string) iter.Seq2[string, fieldValue] {
	return func(yield func(string, fieldValue) bool) {
		for f := range strings.SplitSeq(record, "\x1e") {
			k, v, ok := strings.Cut(f, "\x1f")
			if !ok {
				continue
			}
			var fv fieldValue
			if v == absent {
				fv.Blocked = true
			} else {
				fv.Value = strings.Clone(v)
			}
			if !yield(strings.Clone(k), fv) {
				return
			}
		}
	}
}

// fields returns the keys and values of the fields of record, which is in the form of
// [Field].
func fields(record string) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for f := range strings.SplitSeq(record, "\x1e") {
			k, v, ok := strings.Cut(f, "\x1f")
			if ok && !yield(strings.Clone(k), strings.Clone(v)) {
				return
			}
		}
	}
}
