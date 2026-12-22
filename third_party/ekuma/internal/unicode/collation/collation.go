// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:generate go run gen.go

// Package collation holds the collation data of CLDR: the CLDR root collation and the
// tailorings of the locales, generated from the XML release of CLDR.
//
// The tables are under the Unicode License v3 in internal/unicode/LICENSE.
//
// A collation element (CE) of the root is a uint32: the primary weight in bits 16 to 31,
// the secondary weight in bits 7 to 15, the tertiary weight in bits 2 to 6, and a tag in
// bits 0 and 1. Tag 0 is a single CE, and the value 0 means that the root has no entry.
// Tag 1 is an expansion: bits 10 to 31 are the index of its first CE in Root at
// RootExpansions, and bits 2 to 9 the number of CEs. Tag 2 is a contraction: bits 2 to 31
// are the index of its entry in Root at RootContractions. Tag 3 is a CE whose weights are all zero.
//
// A tailored CE has wider weights: a 31-bit primary whose upper 16 bits are a root primary
// weight and whose lower 15 bits order tailored weights after it, a 20-bit secondary (a
// root secondary weight shifted left by 11), an 11-bit tertiary (a root tertiary weight
// shifted left by 6) and a 2-bit case (0 lower, 1 mixed, 2 upper).
package collation

import (
	"bytes"
	"compress/flate"
	"strings"
	"sync"

	"github.com/hajimehoshi/ekuma/internal/xerrors"
)

var (
	rootOnce sync.Once
	rootData string
)

// Root returns the uncompressed root collation table in little-endian words: the uint16 stage 1
// of its trie at offset 0, the uint16 stage 2 blocks of 32 entries at RootStage2, the uint32
// leaves of 32 values at RootLeaves, the uint32 CEs of expansions at RootExpansions, and the
// uint32 contractions at RootContractions.
func Root() string {
	rootOnce.Do(func() {
		r := flate.NewReader(strings.NewReader(rootCompressed))
		defer r.Close()
		var buf bytes.Buffer
		buf.Grow(RootLen)
		if _, err := buf.ReadFrom(r); err != nil {
			panic(&xerrors.InternalError{
				Op:  "collation",
				Err: err,
			})
		}
		rootData = buf.String()
	})
	return rootData
}
