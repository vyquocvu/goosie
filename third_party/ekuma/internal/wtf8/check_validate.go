// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build ekumavalidate

package wtf8

import "fmt"

func checkCanonical(s String) {
	if !IsCanonical(s) {
		panic(fmt.Sprintf("wtf8: non-canonical WTF-8 string (%d bytes)", len(s)))
	}
}

func checkCanonicalBytes(p []byte) {
	if !isCanonical(p) {
		panic(fmt.Sprintf("wtf8: non-canonical WTF-8 byte slice (%d bytes)", len(p)))
	}
}
