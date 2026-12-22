// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package limits

// largeAddressSpace is 0 on WebAssembly, whose linear memory is limited to 4 GiB.
const largeAddressSpace = 0

// Call-stack recursion and graph ceilings for WebAssembly targets, constrained by the host
// WebAssembly call stack.
const (
	MaxValueDepth    = 400
	MaxFlatDepth     = 400
	MaxEngineDepth   = 300
	MaxEngineNatives = 500
	MaxJSONDepth     = 2000
	MaxParserDepth   = 400
	MaxParserLinks   = 3000
	MaxRegExpDepth   = 400
	MaxRegExpNodes   = 250_000
	MaxRegExpInsts   = 450_000
)
