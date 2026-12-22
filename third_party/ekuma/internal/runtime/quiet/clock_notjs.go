// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !js

package quiet

import (
	"github.com/hajimehoshi/ekuma/internal/datetime"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// defaultTimeZone returns the local time zone when it can be used without running host code.
func (q Context) defaultTimeZone() (datetime.TimeZone, bool) {
	if heap.SpaceHasHostTimeZone(q.realm.Space) {
		return nil, false
	}
	return datetime.Local(), true
}
