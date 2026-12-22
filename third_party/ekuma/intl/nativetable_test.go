// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package intl_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	_ "github.com/hajimehoshi/ekuma/intl"
)

func TestNativeTableHeadroom(t *testing.T) {
	count, size := engine.NativeTableUsage()
	limit := size * 3 / 4
	if count == 0 {
		t.Errorf("NativeTableUsage() count = 0, want > 0")
	}
	if count > limit {
		t.Errorf("NativeTableUsage() count = %d, want <= %d (3/4 of %d)", count, limit, size)
	}

	fastCount, fastSize := engine.NativeFastTableUsage()
	fastLimit := fastSize * 3 / 4
	if fastCount == 0 {
		t.Errorf("NativeFastTableUsage() count = 0, want > 0")
	}
	if fastCount > fastLimit {
		t.Errorf("NativeFastTableUsage() count = %d, want <= %d (3/4 of %d)", fastCount, fastLimit, fastSize)
	}
}
