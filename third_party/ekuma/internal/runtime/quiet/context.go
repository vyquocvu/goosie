// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package quiet holds realm-bound operations and fast-path built-in kernels that run no script or
// host code, for use by internal/runtime/engine and internal/builtin.
//
// Key invariants:
//   - Package quiet must not import internal/runtime/engine. The compiler rejects that
//     import cycle. TestQuietContextBoundary checks the operations available to quiet code.
//   - A [Context] binds quiet operations to one realm of an agent. Every fast-path kernel must
//     either produce the exact observable result and side effects of the ordinary algorithm or
//     decline before mutating observable state so the caller can fall back to the general path.
//   - Quiet helpers must respect exotic objects and prototype chains rather than bypassing them
//     through raw slot reads.
package quiet

import (
	"strings"

	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Context binds operations that run no script or host code to one realm of an agent.
// A shortcut must preserve the ordinary result and effects or decline before changing observable state.
type Context struct {
	realm *heap.RealmPart

	// discard says that the caller discards the return value of a method kernel, so the kernel
	// may return Undefined after performing all observable effects.
	discard bool
}

// Realm returns the realm to which q is bound.
func (q Context) Realm() *heap.RealmPart {
	return q.realm
}

// ContextOf returns the quiet context of the realm that embeds r.
func ContextOf(r *heap.RealmPart) Context {
	return Context{
		realm: r,
	}
}

// ContextOfDiscard returns the quiet context of the realm that embeds r with the given discard flag.
func ContextOfDiscard(r *heap.RealmPart, discard bool) Context {
	return Context{
		realm:   r,
		discard: discard,
	}
}

// newArray is [heap.RealmPart.NewArray].
func (q Context) newArray(elems []heap.Value) *heap.Object {
	return q.realm.NewArray(elems)
}

// newArrayPair is [heap.RealmPart.NewArrayPair].
func (q Context) newArrayPair(a, b heap.Value) *heap.Object {
	return q.realm.NewArrayPair(a, b)
}

// newString is [heap.RealmPart.NewString].
func (q Context) newString(s wtf8.String) heap.Value {
	return q.realm.NewString(s)
}

// newASCIIStringBytes is [heap.RealmPart.NewASCIIStringBytes].
func (q Context) newASCIIStringBytes(b []byte) heap.Value {
	return q.realm.NewASCIIStringBytes(b)
}

// newStringBytes is [heap.RealmPart.NewStringBytes].
func (q Context) newStringBytes(b []byte) heap.Value {
	return q.realm.NewStringBytes(b)
}

// newStringBuilder is [heap.RealmPart.NewStringBuilder].
func (q Context) newStringBuilder(b *strings.Builder, ascii bool) heap.Value {
	return q.realm.NewStringBuilder(b, ascii)
}

// unitString is [heap.RealmPart.UnitString].
func (q Context) unitString(u uint16) heap.Value {
	return q.realm.UnitString(u)
}

// substring is [heap.RealmPart.Substring].
func (q Context) substring(s heap.Value, start, end int) heap.Value {
	return q.realm.Substring(s, start, end)
}

// sliceString is [heap.RealmPart.SliceString].
func (q Context) sliceString(parent heap.Value, piece wtf8.String) heap.Value {
	return q.realm.SliceString(parent, piece)
}

// creationContext returns the quiet context of the creation realm of o.
func creationContext(o *heap.Object) Context {
	return Context{
		realm: heap.ObjectCreationRealm(o),
	}
}

// Poll is [heap.Poller.Poll].
func (q Context) Poll() {
	q.realm.Poll()
}

// intrinsic returns the intrinsic object id of q's realm, or nil when it is not initialized yet.
// It does not initialize built-ins on demand.
func (q Context) intrinsic(id heap.Intrinsic) *heap.Object {
	return heap.RealmIntrinsic(q.realm, id)
}

// key is [heap.Space.Key].
func (q Context) key(k heap.CommonKey) *heap.Object {
	return q.realm.Key(k)
}

// wellKnownSymbol is [heap.Space.WellKnownSymbol].
func (q Context) wellKnownSymbol(s heap.WellKnownSymbol) *heap.Object {
	return q.realm.WellKnownSymbol(s)
}

// NumberToString returns Number::toString of n as a string value.
func (q Context) NumberToString(n float64) heap.Value {
	return heap.RealmNumberToString(q.realm, n)
}
