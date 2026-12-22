// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma"
)

func TestBigIntDivisionDeadline(t *testing.T) {
	if testing.Short() || runtime.GOARCH == "wasm" {
		t.Skip("large BigInt division needs native execution")
	}
	// Six levels of odd bit lengths at the production division threshold.
	const src = `
		let n = 1n << 19n;
		let y = (((1n << n) + 2n) << n) - 1n;
		for (let i = 1; i < 6; i++) {
			n *= 2n;
			y <<= n;
		}
		y / y === 1n && (y + 1n) / y === 1n && (y + 1n) % y === 1n
	`
	var vm ekuma.VM
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	got, err := runScript(ctx, &vm, "division.js", src)
	if err != nil || !got.Bool() {
		t.Errorf("BigInt division and remainder = %v, %v, want true, nil", got, err)
	}
}
