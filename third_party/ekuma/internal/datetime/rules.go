// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:generate go run genzonelink.go

package datetime

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Zone is a [TimeZone] whose offsets are known to the second, along with the instants at
// which they change.
type Zone interface {
	TimeZone

	// OffsetSeconds returns the offset from UTC in seconds at the Unix time sec.
	OffsetSeconds(sec int64) ExactOffsetSec

	// IsDST reports whether the zone observes daylight saving time at Unix time sec.
	IsDST(sec int64) bool

	// Transition returns the first Unix time after sec at which the offset changes when next
	// is true, or the last such time before sec when next is false. It reports false when
	// there is none.
	Transition(sec int64, next bool) (int64, bool)
}

// maxTransitionSteps bounds the zone periods that a search for a transition walks through.
// Periods whose offset does not change only change the abbreviation, and zones have few.
const maxTransitionSteps = 1000

func (z locationZone) OffsetSeconds(sec int64) ExactOffsetSec {
	sec = max(-maxSeconds, min(maxSeconds, sec))
	_, off := z.zoneAt(sec)
	return off
}

func (z locationZone) IsDST(sec int64) bool {
	sec = max(-maxSeconds, min(maxSeconds, sec))
	return time.Unix(sec, 0).In(z.loc).IsDST()
}

func (z locationZone) Transition(sec int64, next bool) (int64, bool) {
	if next {
		if sec >= maxSeconds {
			return 0, false
		}
		sec = max(-maxSeconds, sec)
	} else {
		if sec <= -maxSeconds {
			return 0, false
		}
		sec = min(maxSeconds, sec-1)
	}
	off := z.OffsetSeconds(sec)
	for range maxTransitionSteps {
		probe, ok := z.transitionProbe(sec, next, off)
		if !ok {
			return 0, false
		}
		other := z.OffsetSeconds(probe)
		if other == off {
			sec = probe
			continue
		}
		// A POSIX rule can place a bound outside the year in which
		// the offset takes effect. Verify the reported boundary first.
		if next {
			if z.OffsetSeconds(probe-1) == off {
				return probe, true
			}
			return offsetChange(z, sec, probe, off.Milliseconds()), true
		}
		if z.OffsetSeconds(probe+1) == off {
			return probe + 1, true
		}
		return offsetChange(z, probe, sec, other.Milliseconds()), true
	}
	return 0, false
}

// transitionProbe returns a second beyond the current zone period.
// Go's time package evaluates a POSIX TZ rule in the UTC year of the queried
// instant and, before 1970, can evaluate it a day ahead at UTC midnight before
// reverting one second later. Clamp POSIX bounds to UTC year boundaries and
// probe that midnight on the way to a bound.
func (z locationZone) transitionProbe(sec int64, next bool, off ExactOffsetSec) (int64, bool) {
	// A POSIX TZ rule with DST always produces bounds within ~395 days of sec.
	// Skipping the year-boundary clamp for longer periods avoids walking year
	// by year across multi-year fixed historical periods.
	const maxExtendSpan = 400 * 86400

	t := time.Unix(sec, 0)
	start, end := t.In(z.loc).ZoneBounds()
	if next {
		if end.IsZero() {
			return 0, false
		}
		s := end.Unix()
		if s <= sec {
			// ZoneBounds can end a leap year at December 31 00:00 UTC.
			s += 86400
		}
		if !start.IsZero() && s <= sec+maxExtendSpan && start.Unix() >= sec-maxExtendSpan {
			nextYear := time.Date(t.UTC().Year()+1, time.January, 1, 0, 0, 0, 0, time.UTC).Unix()
			if s > nextYear {
				s = nextYear
			}
		}
		if sec < 0 {
			if sec%86400 == 0 {
				return sec + 1, true
			}
			midnight := (min(s, 0)/86400 - 1) * 86400
			if midnight > sec && z.OffsetSeconds(midnight) != off {
				return midnight, true
			}
		}
		return s, s > sec && s <= maxSeconds
	}
	if start.IsZero() {
		return 0, false
	}
	s := start.Unix()
	if s > sec {
		// Before 1970, ZoneBounds can start January 1 at January 2 00:00 UTC.
		s -= 86400
	}
	if !end.IsZero() && s >= sec-maxExtendSpan && end.Unix() <= sec+maxExtendSpan {
		curYear := time.Date(t.UTC().Year(), time.January, 1, 0, 0, 0, 0, time.UTC).Unix()
		if s < curYear {
			s = curYear
		}
		// Go's ZoneBounds in a POSIX extend period can report a start earlier than the
		// last explicit TZif transition in the same year. Advance past any shorter
		// explicit periods that end at or before sec so s is the true period start.
		if _, sEnd := time.Unix(s, 0).In(z.loc).ZoneBounds(); !sEnd.IsZero() && sEnd.Unix() <= sec {
			cur := sEnd.Unix()
			for range maxTransitionSteps {
				_, cEnd := time.Unix(cur, 0).In(z.loc).ZoneBounds()
				if cEnd.IsZero() || cEnd.Unix() > sec || cEnd.Unix() <= cur {
					break
				}
				cur = cEnd.Unix()
			}
			if cur <= sec {
				s = cur
			}
		}
	}
	if sec < 0 {
		if sec%86400 == 0 {
			return sec - 1, true
		}
		midnight := (sec/86400 - 1) * 86400
		if midnight >= s && z.OffsetSeconds(midnight) != off {
			return midnight, true
		}
	}
	return s - 1, s <= sec && s > -maxSeconds
}

// loadedZone is a time zone that [LoadZone] found, or not.
type loadedZone struct {
	id, primary string
	zone        Zone
	ok          bool
}

// loadedZones caches the time zones that [LoadZone] found by the lower-case name, as the results
// must not change while a program runs. Names that were not found are not cached, so that the
// cache is bounded by the size of the time zone database.
var loadedZones sync.Map

var (
	zoneIDsOnce       sync.Once
	zoneIDByLowerCase map[string]string
)

// zoneIDs maps lower-case IANA zone and link names to their database spelling.
func zoneIDs() map[string]string {
	zoneIDsOnce.Do(func() {
		ids := map[string]string{}
		for _, e := range zoneTab {
			ids[strings.ToLower(e.zone)] = e.zone
		}
		for link, target := range zoneLinks {
			ids[strings.ToLower(link)] = link
			ids[strings.ToLower(target)] = target
		}
		addPlatformZoneIDs(ids)
		zoneIDByLowerCase = ids
	})
	return zoneIDByLowerCase
}

// LoadZone returns the time zone that the IANA time zone identifier name stands for, matched
// without regard to ASCII case, together with the identifier in the case of the time zone
// database and the primary identifier that name is a link to. It reports false when the
// platform has no such time zone.
func LoadZone(name string) (id, primary string, z Zone, ok bool) {
	if !isZoneName(name) {
		return "", "", nil, false
	}
	key := strings.ToLower(name)
	if v, ok := loadedZones.Load(key); ok {
		l := v.(loadedZone)
		return l.id, l.primary, l.zone, l.ok
	}
	canonicalID, ok := zoneIDs()[key]
	if !ok {
		return "", "", nil, false
	}
	l := findZone(canonicalID)
	if !l.ok {
		return "", "", nil, false
	}
	v, _ := loadedZones.LoadOrStore(strings.Clone(key), l)
	l = v.(loadedZone)
	return l.id, l.primary, l.zone, l.ok
}

// isZoneName reports whether name has the form of an identifier of the IANA time zone database:
// at most maxZoneNameLength bytes of path components separated by slashes, each of at most
// maxZoneComponentLength ASCII letters, digits, '.', '-', '_' or '+', and not starting with
// '.' or '-'.
func isZoneName(name string) bool {
	if name == "" || len(name) > maxZoneNameLength {
		return false
	}
	for c := range strings.SplitSeq(name, "/") {
		if c == "" || len(c) > maxZoneComponentLength || c[0] == '.' || c[0] == '-' {
			return false
		}
		for i := range len(c) {
			switch b := c[i]; {
			case 'a' <= b && b <= 'z', 'A' <= b && b <= 'Z', '0' <= b && b <= '9':
			case b == '.', b == '-', b == '_', b == '+':
			default:
				return false
			}
		}
	}
	return true
}

const (
	// maxZoneComponentLength is the longest path component of an identifier that the theory
	// file of the IANA time zone database allows.
	maxZoneComponentLength = 14

	// maxZoneNameLength bounds the length of an identifier well above the longest one in the
	// database, America/Argentina/ComodRivadavia.
	maxZoneNameLength = 64
)

// ZoneName returns the identifier of tz, or an empty string if it is unknown.
func ZoneName(tz TimeZone) string {
	switch tz := tz.(type) {
	case locationZone:
		name := tz.loc.String()
		// Only the host's placeholder and zoneinfo paths need platform resolution.
		if tz.loc == time.Local && (name == "Local" || filepath.IsAbs(name)) {
			return localZoneName()
		}
		return name
	case *tzifZone:
		return tz.name
	}
	return platformZoneName(tz)
}

// primaryZoneID returns the primary identifier of name independently of platform rule data.
func primaryZoneID(name string) string {
	if !isZoneName(name) {
		return ""
	}
	id := zoneIDs()[strings.ToLower(name)]
	if target, ok := zoneLinks[id]; ok {
		id = target
	}
	return primaryOfUTC(id)
}

// ZoneOf returns the rules of tz, with its primary identifier when known.
func ZoneOf(tz TimeZone) (primary string, z Zone, ok bool) {
	name := ZoneName(tz)
	if z, ok := tz.(Zone); ok {
		return primaryZoneID(name), z, true
	}
	_, primary, z, ok = LoadZone(name)
	return primary, z, ok
}

// primaryOfUTC returns the primary identifier for the identifiers that ECMA-262 treats as UTC.
func primaryOfUTC(id string) string {
	switch id {
	case "Etc/UTC", "Etc/GMT", "GMT":
		return "UTC"
	}
	return id
}

// zoneTabEntry is a zone of the IANA time zone database.
type zoneTabEntry struct {
	// zone is the primary identifier of the zone.
	zone string
	// country is the ISO 3166 code of the country that zone.tab gives the zone, or empty.
	country string
}

// PrimaryZones returns the primary identifiers of the zones of the IANA time zone database,
// sorted.
func PrimaryZones() []string {
	zones := make([]string, len(zoneTab))
	for i, e := range zoneTab {
		zones[i] = e.zone
	}
	return zones
}

// ZonesOfCountry returns the primary identifiers of the zones that the IANA time zone
// database gives the country with the ISO 3166 code country, sorted.
func ZonesOfCountry(country string) []string {
	var zones []string
	for _, e := range zoneTab {
		if e.country == country {
			zones = append(zones, e.zone)
		}
	}
	return zones
}

// CountryOfZone returns the ISO 3166 code of the country that the IANA time zone database
// gives the zone with the primary identifier zone, or an empty string when it gives none.
func CountryOfZone(zone string) string {
	entry, _ := lookupZoneTab(zone)
	return entry.country
}

func lookupZoneTab(zone string) (zoneTabEntry, bool) {
	i, ok := slices.BinarySearchFunc(zoneTab, zone, func(e zoneTabEntry, target string) int {
		return cmp.Compare(e.zone, target)
	})
	if !ok {
		return zoneTabEntry{}, false
	}
	return zoneTab[i], true
}
