// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !ekumavalidate

package compiler

// validateCode says whether every compilation validates the code that it returns.
const validateCode = false

func (f *fn) assertTop(int32, string) {}

func (f *fn) assertRootTop() {}
