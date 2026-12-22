// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package limits defines target-dependent memory and recursion ceilings shared across Ekuma.
package limits

// SmallAddressSpace reports whether the target has a 32-bit or WebAssembly address space.
const SmallAddressSpace = largeAddressSpace == 0

// Address-space and memory ceilings.
const (
	// DefaultMaxStackSlots is the default ceiling on the VM value stack in slots.
	DefaultMaxStackSlots = 1 << (23 + 2*largeAddressSpace)

	// MaxBufferLength is the largest length of an ArrayBuffer in bytes.
	MaxBufferLength = min(1<<32-1, (1<<30)<<(2*largeAddressSpace))

	// MaxStringLength is the largest length of a JavaScript string in bytes.
	MaxStringLength = 1<<(27+3*largeAddressSpace) - 1

	// MinDetachBackingBytes is the minimum backing buffer size in bytes at which small
	// sub-slices are detached to avoid retaining oversized backing storage.
	MinDetachBackingBytes = 4096
)

// ShouldDetach reports whether a sub-slice of subLen bytes should be detached from a backing
// buffer of backingLen bytes.
func ShouldDetach(subLen, backingLen int) bool {
	return backingLen >= MinDetachBackingBytes && subLen <= backingLen/4
}
