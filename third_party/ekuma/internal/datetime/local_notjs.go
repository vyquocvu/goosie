// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !js

package datetime

import (
	"sync/atomic"
	"time"
)

type localZoneEntry struct {
	loc  *time.Location
	zone TimeZone
}

var cachedLocalZone atomic.Pointer[localZoneEntry]

// Local returns the time zone of [time.Local].
func Local() TimeZone {
	loc := time.Local
	if e := cachedLocalZone.Load(); e != nil && e.loc == loc {
		return e.zone
	}
	z := LocationZone(loc)
	cachedLocalZone.Store(&localZoneEntry{
		loc:  loc,
		zone: z,
	})
	return z
}
