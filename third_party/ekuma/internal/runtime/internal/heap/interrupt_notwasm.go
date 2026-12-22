// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !wasm

package heap

import (
	"sync/atomic"
)

// interruptFlag is the flag of a pending interruption.
type interruptFlag = atomic.Bool

// PollerPollYield does nothing, as the other goroutines run without waiting for a yield.
func PollerPollYield(p *Poller) {}
