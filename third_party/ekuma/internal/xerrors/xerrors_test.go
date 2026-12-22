// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package xerrors_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/xerrors"
)

func TestInternalErrorClaimConcurrent(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("boom")
	e := &xerrors.InternalError{
		Op:  "test",
		Err: sentinel,
	}
	if !errors.Is(e, sentinel) {
		t.Error("errors.Is(e, sentinel) = false, want true")
	}
	const goroutines = 16
	var winners atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range goroutines {
		wg.Add(1)
		go func(owner uint64) {
			defer wg.Done()
			<-start
			if e.Claim(owner) {
				winners.Add(1)
				if !e.Claim(owner) {
					t.Errorf("owner %d failed to re-claim", owner)
				}
			}
		}(uint64(i + 1))
	}
	close(start)
	wg.Wait()
	if got := winners.Load(); got != 1 {
		t.Errorf("winners = %d, want 1", got)
	}
}

func TestInternalErrorNilSafety(t *testing.T) {
	t.Parallel()
	var nilErr *xerrors.InternalError
	if nilErr.Claim(1) {
		t.Error("nil InternalError.Claim returned true, want false")
	}
	if nilErr.Error() == "" {
		t.Error("nil InternalError.Error returned empty string")
	}
	if nilErr.Unwrap() != nil {
		t.Errorf("nil InternalError.Unwrap = %v, want nil", nilErr.Unwrap())
	}

	emptyErr := &xerrors.InternalError{}
	if emptyErr.Error() == "" {
		t.Error("empty InternalError.Error returned empty string")
	}
	opOnly := &xerrors.InternalError{
		Op: "op",
	}
	if opOnly.Error() == "" {
		t.Error("op-only InternalError.Error returned empty string")
	}
	if !opOnly.Claim(0) {
		t.Error("unclaimed InternalError.Claim(0) returned false, want true")
	}
	if !opOnly.Claim(1) {
		t.Error("InternalError.Claim after zero claim returned false, want true")
	}
	if opOnly.Claim(0) {
		t.Error("claimed InternalError.Claim(0) returned true, want false")
	}
}
