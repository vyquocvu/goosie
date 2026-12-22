// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/shortstrings"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
	"github.com/hajimehoshi/ekuma/internal/xstrings"
)

// ToWellFormed returns s with lone surrogates replaced by U+FFFD.
// IsWellFormed reports whether the string s contains no lone surrogates, polling periodically
// over long strings.
func (cx *ExecutionContext) IsWellFormed(s heap.Value) bool {
	if heap.ValueIsShortString(s) {
		return shortstrings.IsWellFormed(heap.ValueShortStringBits(s))
	}
	return wtf8.IsWellFormed(cx, heap.ValueRawObject(s).String())
}

func (cx *ExecutionContext) ToWellFormed(s heap.Value) heap.Value {
	if heap.ValueIsShortString(s) {
		return cx.toWellFormedShort(s, heap.ValueShortStringBits(s), len(heap.ObjectRawString(heap.ValueRawObject(s))))
	}
	text := heap.ValueRawObject(s).String()
	repaired := wtf8.String(wtf8.ToValidUTF8(cx, text))
	if repaired == text {
		return cx.CopyString(s)
	}
	return cx.NewString(repaired)
}

func (cx *ExecutionContext) toWellFormedShort(s heap.Value, data uint64, n int) heap.Value {
	repaired := shortstrings.ToWellFormed(data)
	if repaired == data {
		return cx.CopyString(s)
	}
	return heap.RealmPackedShortString(&cx.realm.realmPart, repaired, n)
}

// MapASCII converts s to uppercase if upper is true, or lowercase otherwise.
// s must be a string; false means it is non-ASCII or too long to pack.
func (cx *ExecutionContext) MapASCII(s heap.Value, upper bool) (mapped heap.Value, ok bool) {
	if len(heap.ObjectRawString(heap.ValueRawObject(s))) > shortstrings.MaxBytes {
		return
	}
	mapped, ok = cx.mapASCII(s, upper)
	return
}

func (cx *ExecutionContext) mapASCII(s heap.Value, upper bool) (heap.Value, bool) {
	data := heap.ValueShortStringBits(s)
	if !shortstrings.IsASCII(data) {
		return heap.Value{}, false
	}
	n := len(heap.ObjectRawString(heap.ValueRawObject(s)))
	var mapped uint64
	if upper {
		mapped = shortstrings.ToUpperASCII(data)
	} else {
		mapped = shortstrings.ToLowerASCII(data)
	}
	if mapped == data {
		return cx.CopyString(s), true
	}
	if n == 1 {
		return heap.Character(byte(mapped)), true
	}
	return heap.RealmPackedShortString(&cx.realm.realmPart, mapped, n), true
}

// TrimString trims whitespace from the selected ends of the string s.
func (cx *ExecutionContext) TrimString(s heap.Value, start, end bool) heap.Value {
	if heap.ValueIsShortString(s) {
		return cx.trimShortString(s, start, end)
	}
	text := heap.ValueRawObject(s).String()
	trimmed := xstrings.TrimWhiteSpace(cx, text, start, end)
	if len(trimmed) == len(text) {
		return s
	}
	return cx.SliceString(s, trimmed)
}

func (cx *ExecutionContext) trimShortString(s heap.Value, start, end bool) heap.Value {
	data := heap.ValueShortStringBits(s)
	n := len(heap.ObjectRawString(heap.ValueRawObject(s)))
	var trimmed uint64
	var trimmedN int
	if shortstrings.IsASCII(data) {
		trimmed, trimmedN = shortstrings.TrimASCII(data, n, start, end)
	} else {
		text := shortstrings.String(data, n)
		part := xstrings.TrimWhiteSpace(nil, text, start, end)
		trimmedN = len(part)
		if trimmedN == n {
			return s
		}
		trimmed = shortstrings.Pack(part)
	}
	if trimmedN == n {
		return s
	}
	if trimmedN == 0 {
		return heap.EmptyString()
	}
	if trimmedN == 1 && byte(trimmed) < 0x80 {
		return heap.Character(byte(trimmed))
	}
	return heap.RealmPackedShortString(&cx.realm.realmPart, trimmed, trimmedN)
}

// RepeatShort returns count copies of s and reports whether the result fits a packed string.
// s must be a string, and count must be nonnegative.
func (cx *ExecutionContext) RepeatShort(s heap.Value, count int) (repeated heap.Value, ok bool) {
	if len(heap.ObjectRawString(heap.ValueRawObject(s))) > shortstrings.MaxBytes && count != 0 {
		return
	}
	repeated, ok = cx.repeatShort(s, count)
	return
}

func (cx *ExecutionContext) repeatShort(s heap.Value, count int) (heap.Value, bool) {
	if count == 0 {
		return heap.EmptyString(), true
	}
	n := s.StringByteLength()
	if n == 0 {
		return heap.EmptyString(), true
	}
	if count > shortstrings.MaxBytes/n {
		return heap.Value{}, false
	}
	if count == 1 {
		return s, true
	}
	data := heap.ValueShortStringBits(s)
	repeated, repeatedN, ok := shortstrings.Repeat(data, n, count)
	if !ok {
		return heap.Value{}, false
	}
	return heap.RealmPackedShortString(&cx.realm.realmPart, repeated, repeatedN), true
}

// PadShort pads s with fill to target UTF-16 units and reports whether the result fits.
// s and fill must be strings, fill must be nonempty, and need must be positive and equal target minus s's length.
func (cx *ExecutionContext) PadShort(s, fill heap.Value, target, need int, atStart bool) (padded heap.Value, ok bool) {
	if target > shortstrings.MaxBytes {
		return
	}
	padded, ok = cx.padShort(s, fill, need, atStart)
	return
}

func (cx *ExecutionContext) padShort(s, fill heap.Value, need int, atStart bool) (heap.Value, bool) {
	n := s.StringByteLength()
	if n > shortstrings.MaxBytes {
		return heap.Value{}, false
	}
	data := heap.ValueShortStringBits(s)
	var fillData uint64
	fillN := fill.StringByteLength()
	var fillLen int
	if fillN > shortstrings.MaxBytes {
		// Only the required prefix contributes to the result.
		text := heap.ValueRawObject(fill).String()
		end := wtf8.Seek(text, wtf8.Pos{}, need)
		fillN = end.Byte
		if end.Low {
			fillN += 3
		}
		if fillN > shortstrings.MaxBytes {
			return heap.Value{}, false
		}
		fillData = shortstrings.Pack(text[:end.Byte])
		if end.Low {
			var buf [3]byte
			high := wtf8.At(text, wtf8.Pos{Byte: end.Byte})
			tail := shortstrings.Pack(wtf8.String(wtf8.AppendRune(buf[:0], rune(high))))
			fillData |= tail << (8 * end.Byte)
		}
		fillLen = end.Unit
	} else {
		fillData = heap.ValueShortStringBits(fill)
		fillLen = shortstrings.Len(fillData, fillN)
	}
	padding, paddingN, ok := shortstrings.Repeat(fillData, fillN, need/fillLen)
	if !ok {
		return heap.Value{}, false
	}
	if tailLen := need % fillLen; tailLen != 0 {
		tail, tailN := shortstrings.Slice(fillData, 0, tailLen)
		padding, paddingN, ok = shortstrings.Concat(padding, paddingN, tail, tailN)
		if !ok {
			return heap.Value{}, false
		}
	}
	if atStart {
		data, n, ok = shortstrings.Concat(padding, paddingN, data, n)
	} else {
		data, n, ok = shortstrings.Concat(data, n, padding, paddingN)
	}
	if !ok {
		return heap.Value{}, false
	}
	if n == 1 && byte(data) < 0x80 {
		return heap.Character(byte(data)), true
	}
	return heap.RealmPackedShortString(&cx.realm.realmPart, data, n), true
}
