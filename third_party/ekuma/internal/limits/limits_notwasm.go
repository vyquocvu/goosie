// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !wasm

package limits

// largeAddressSpace is 1 on 64-bit non-WebAssembly targets and 0 on 32-bit targets.
const largeAddressSpace = int(^uint(0) >> 63)

// Call-stack recursion and graph ceilings for non-WebAssembly targets.
const (
	MaxValueDepth    = 3000
	MaxFlatDepth     = 3000
	MaxEngineDepth   = 400
	MaxEngineNatives = 10000
	MaxJSONDepth     = 10000
	MaxParserDepth   = 3000
	MaxParserLinks   = 1 << 17
	MaxRegExpDepth   = 3000
	MaxRegExpNodes   = 500_000
	MaxRegExpInsts   = 500_000
)
