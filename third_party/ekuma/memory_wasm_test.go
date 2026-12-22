// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import "runtime/debug"

func init() {
	// The garbage collector does not account for the 4 GiB limit on WebAssembly linear memory.
	// After a collection that finds much of it live, as tests with large buffers or
	// maximum-length strings do, the heap would reach the end before the next collection.
	// A limit of half the memory leaves room for those allocations.
	debug.SetMemoryLimit(2 << 30)
}
