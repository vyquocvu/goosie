// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package xerrors carries failures that cannot be handled by JavaScript.
package xerrors

import "sync/atomic"

// InternalError is a failure of an engine operation.
type InternalError struct {
	Op    string
	Err   error
	owner atomic.Uint64
}

// Claim reports whether ownerID owns e, claiming an unowned error for a nonzero ID.
func (e *InternalError) Claim(ownerID uint64) bool {
	if e == nil {
		return false
	}
	return e.owner.CompareAndSwap(0, ownerID) || e.owner.Load() == ownerID
}

func (e *InternalError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Err == nil {
		if e.Op == "" {
			return "ekuma: internal error"
		}
		return "ekuma: " + e.Op
	}
	return "ekuma: " + e.Op + ": " + e.Err.Error()
}

func (e *InternalError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}
