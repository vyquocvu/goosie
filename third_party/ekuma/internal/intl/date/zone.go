// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package date

import (
	"strconv"
	"strings"
	"sync"

	"github.com/hajimehoshi/ekuma/internal/cache"
	"github.com/hajimehoshi/ekuma/internal/datetime"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/intl/number"
	"github.com/hajimehoshi/ekuma/internal/temporal"
	"github.com/hajimehoshi/ekuma/internal/unicode/cldr"
)

// msPerDay is the number of milliseconds in a day.
const msPerDay = 86400000

// cldrZoneID returns the CLDR identifier of the zone with the identifier id.
func cldrZoneID(id string) string {
	if c, ok := cldr.ZoneAliases.Lookup(id); ok {
		return c
	}
	return id
}

var (
	zoneCountriesOnce sync.Once
	// zoneCountries maps the CLDR identifiers of zones to their countries.
	zoneCountries map[string]string
	// countryZones counts the zones of each country.
	countryZones map[string]int
)

// countryOf returns the country of the zone with the CLDR identifier id, and reports whether
// it is the primary zone of the country.
func countryOf(id string) (country string, primary bool) {
	zoneCountriesOnce.Do(func() {
		zoneCountries = map[string]string{}
		countryZones = map[string]int{}
		for _, z := range datetime.PrimaryZones() {
			c := datetime.CountryOfZone(z)
			if c == "" {
				continue
			}
			zoneCountries[cldrZoneID(z)] = c
			countryZones[c]++
		}
	})
	country = zoneCountries[id]
	if country == "" {
		return "", false
	}
	if countryZones[country] == 1 {
		return country, true
	}
	p, _ := cldr.PrimaryZones.Lookup(country)
	return country, p == id
}

type metazone struct {
	name string
	// The standard and daylight offsets in seconds are equal when CLDR specifies neither.
	standard, daylight int64
}

// metazoneOf returns the metazone of the CLDR zone id at Unix time sec.
func metazoneOf(id string, sec int64) metazone {
	v, ok := cldr.MetaZoneUsages.Lookup(id)
	if !ok {
		return metazone{}
	}
	for u := range strings.SplitSeq(v, ";") {
		name, rest, _ := strings.Cut(u, " ")
		fromStr, rest, _ := strings.Cut(rest, " ")
		if fromStr != "" {
			if from, _ := strconv.ParseInt(fromStr, 10, 64); sec < from {
				continue
			}
		}
		toStr, rest, hasOffsets := strings.Cut(rest, " ")
		if toStr != "" {
			if to, _ := strconv.ParseInt(toStr, 10, 64); sec >= to {
				continue
			}
		}
		mz := metazone{
			name: name,
		}
		if hasOffsets {
			stdStr, dstStr, hasDst := strings.Cut(rest, " ")
			if hasDst {
				mz.standard, _ = strconv.ParseInt(stdStr, 10, 64)
				mz.daylight, _ = strconv.ParseInt(dstStr, 10, 64)
			}
		}
		return mz
	}
	return metazone{}
}

// zoneAt is a time zone at an instant.
type zoneAt struct {
	tz temporal.TimeZone
	// t is the instant in milliseconds since the epoch.
	t int64
	// offset is the offset of tz at t in milliseconds.
	offset int64
}

// epochNs returns t milliseconds since the epoch in nanoseconds.
func epochNs(t int64) temporal.Int128 {
	return temporal.Mul64(t, 1e6)
}

// offsetAt returns the offset of tz at t milliseconds since the epoch in milliseconds.
func offsetAt(tz temporal.TimeZone, t int64) int64 {
	return tz.OffsetNanosecondsFor(epochNs(t)) / 1e6
}

// transitionAt returns the time of the first transition of tz after t when next is true, or of
// the last one strictly before t when it is false, in milliseconds since the epoch, and reports
// false when there is none.
func transitionAt(tz temporal.TimeZone, t int64, next bool) (int64, bool) {
	ns, ok := tz.Transition(epochNs(t), next)
	if !ok {
		return 0, false
	}
	q, _ := ns.FloorDivInt64(1e6)
	ms, _ := q.Int64()
	return ms, true
}

// isDST reports whether the daylight name of tz applies at t milliseconds since the epoch.
func isDST(tz temporal.TimeZone, t int64) bool {
	mz := metazoneOf(cldrZoneID(tz.ID()), temporal.FloorDiv(t, 1000))
	return mz.isDST(tz, t)
}

func (mz metazone) isDST(tz temporal.TimeZone, t int64) bool {
	if mz.standard != mz.daylight {
		switch offsetAt(tz, t) / 1000 {
		case mz.standard:
			return false
		case mz.daylight:
			return true
		}
	}
	return tz.IsDST(temporal.FloorDiv(t, 1000))
}

// dstCheckRange is the range around an instant in which a transition into or out of daylight
// saving time makes a generic name preferred over a standard name.
const dstCheckRange = 184 * msPerDay

// usesDSTAround reports whether the adjacent period across either nearby transition uses
// daylight saving time. The caller checks the period containing t.
func usesDSTAround(tz temporal.TimeZone, t int64) bool {
	if prev, ok := transitionAt(tz, t+1, false); ok && t-prev < dstCheckRange && isDST(tz, prev-1) {
		return true
	}
	if next, ok := transitionAt(tz, t, true); ok && next-t < dstCheckRange && isDST(tz, next) {
		return true
	}
	return false
}

// zoneFormatter formats time zones in a locale.
type zoneFormatter struct {
	data   *localeData
	region string
	digits []string

	gmtLoaded bool
	gmtPos    pattern
	gmtNeg    pattern
	gmtFormat string
}

// name returns the field key of the time zone names.
func (z *zoneFormatter) name(key string) string {
	v, _ := z.data.lookup(cldr.TimeZoneNames, key)
	return v
}

func (z *zoneFormatter) initGMT() {
	if z.gmtLoaded {
		return
	}
	z.gmtLoaded = true
	hf := z.name("h")
	if hf == "" {
		hf = "+HH:mm;-HH:mm"
	}
	pos, neg, _ := strings.Cut(hf, ";")
	z.gmtPos = parsePattern(pos)
	z.gmtNeg = parsePattern(neg)
	g := z.name("g")
	if g == "" {
		g = "GMT{0}"
	}
	z.gmtFormat = g
}

// gmt returns the localized GMT format of the offset in milliseconds.
func (z *zoneFormatter) gmt(offset int64, short bool) string {
	z.initGMT()
	pat := z.gmtPos
	if offset < 0 {
		pat = z.gmtNeg
		offset = -offset
	}
	sec := offset / 1000
	h, m, s := sec/3600, sec/60%60, sec%60
	var b strings.Builder
	var sep strings.Builder
	seenH := false
	for _, it := range pat {
		switch it.ch {
		case 0:
			if seenH {
				sep.WriteString(it.lit)
			}
			b.WriteString(it.lit)
		case 'H':
			seenH = true
			if short {
				b.WriteString(strconv.FormatInt(h, 10))
			} else {
				b.WriteString(padUint(uint64(h), 2))
			}
		case 'm':
			seenH = false
			if short && m == 0 && s == 0 {
				// The short format leaves out zero minutes with their separator.
				return z.wrapGMT(strings.TrimSuffix(b.String(), sep.String()))
			}
			b.WriteString(padUint(uint64(m), 2))
			if s != 0 {
				b.WriteString(sep.String())
				b.WriteString(padUint(uint64(s), 2))
			}
		}
	}
	return z.wrapGMT(b.String())
}

// wrapGMT returns the offset s in the GMT format of the locale.
func (z *zoneFormatter) wrapGMT(s string) string {
	z.initGMT()
	return formatMessage(z.gmtFormat, number.Transliterate(nil, z.digits, s))
}

// padUint returns n in decimal with at least w digits.
func padUint(n uint64, w int) string {
	s := strconv.FormatUint(n, 10)
	for len(s) < w {
		s = "0" + s
	}
	return s
}

// exemplarCity returns the exemplar city of the zone with the CLDR identifier id.
func (z *zoneFormatter) exemplarCity(id string) string {
	if s := z.name("z" + id + "|e"); s != "" {
		return s
	}
	if strings.HasPrefix(id, "Etc/") || strings.HasPrefix(id, "SystemV/") {
		return ""
	}
	i := strings.LastIndexByte(id, '/')
	if i < 0 {
		return ""
	}
	return strings.ReplaceAll(id[i+1:], "_", " ")
}

// territoryName returns the name of the region r.
func (z *zoneFormatter) territoryName(r string) string {
	v, _ := z.data.lookup(cldr.TerritoryNames, r)
	return v
}

type specificZoneKey struct {
	locale locale.CLDR
	id     string
	mz     string
	long   bool
	dst    bool
}

const maxSpecificZoneCache = 128

var specificZoneCache = cache.TwoGen[specificZoneKey, string]{
	Max: maxSpecificZoneCache,
}

func lookupSpecificZoneCache(k specificZoneKey) (string, bool) {
	return specificZoneCache.Get(k)
}

func storeSpecificZoneCache(k specificZoneKey, v string) {
	k.locale = locale.CLDR(strings.Clone(string(k.locale)))
	k.id = strings.Clone(k.id)
	k.mz = strings.Clone(k.mz)
	specificZoneCache.Store(k, strings.Clone(v))
}

func (z *zoneFormatter) lookupSpecific(id, mzName string, long, dst bool) string {
	key := "ss"
	switch {
	case long && dst:
		key = "ld"
	case long:
		key = "ls"
	case dst:
		key = "sd"
	}
	if s := z.name("z" + id + "|" + key); s != "" {
		return s
	}
	if mzName != "" {
		return z.name("m" + mzName + "|" + key)
	}
	return ""
}

// specific returns the specific name of tz at Unix millisecond t, or empty if unavailable.
func (z *zoneFormatter) specific(tz temporal.TimeZone, t int64, long bool) string {
	id := cldrZoneID(tz.ID())
	if tz.IsOffset() {
		if tz.ID() != "+00:00" {
			return ""
		}
		// The fixed offset +00:00 takes the localized name of Greenwich Mean Time.
		id = "Etc/GMT"
	}
	mz := metazoneOf(id, temporal.FloorDiv(t, 1000))
	dst := mz.isDST(tz, t)
	k := specificZoneKey{
		locale: z.data.chain[0],
		id:     id,
		mz:     mz.name,
		long:   long,
		dst:    dst,
	}
	if s, ok := lookupSpecificZoneCache(k); ok {
		return s
	}
	s := z.lookupSpecific(id, mz.name, long, dst)
	storeSpecificZoneCache(k, s)
	return s
}

// DateTimeZoneName returns a localized name for tz at Unix millisecond t with the given
// truncated UTC offset, or empty if unavailable.
func DateTimeZoneName(l locale.CLDR, tz datetime.TimeZone, t int64, offset datetime.MinuteOffset) string {
	primary, _, ok := datetime.ZoneOf(tz)
	if !ok || primary == "" {
		return ""
	}
	z, ok := temporal.GetAvailableNamedTimeZone(primary)
	if !ok {
		return ""
	}
	// An application-supplied location can share a zone's name but use different rules.
	// Date truncates historical offsets to whole minutes.
	if zOff, ok := datetime.MinuteOffsetFromMillisecondsInt64(offsetAt(z, t)); !ok || zOff != offset {
		return ""
	}
	id := cldrZoneID(z.ID())
	mz := metazoneOf(id, temporal.FloorDiv(t, 1000))
	dst := mz.isDST(z, t)
	k := specificZoneKey{
		locale: l,
		id:     id,
		mz:     mz.name,
		long:   true,
		dst:    dst,
	}
	if s, ok := lookupSpecificZoneCache(k); ok {
		return s
	}
	f := zoneFormatter{
		data: localeDataFor(l, "gregory"),
	}
	s := f.lookupSpecific(id, mz.name, true, dst)
	storeSpecificZoneCache(k, s)
	return s
}

// genericLocation returns the generic location name of the zone id.
func (z *zoneFormatter) genericLocation(id string) string {
	country, primary := countryOf(id)
	if country == "" {
		return ""
	}
	var loc string
	if primary {
		loc = z.territoryName(country)
	} else {
		loc = z.exemplarCity(id)
	}
	if loc == "" {
		return ""
	}
	return formatMessage(z.name("r"), loc)
}

// goldenZone returns the zone that stands for the metazone mz in the region.
func goldenZone(mz, region string) string {
	if g, ok := cldr.MetaZoneGoldenZones.Lookup(mz + "/" + region); ok {
		return g
	}
	g, _ := cldr.MetaZoneGoldenZones.Lookup(mz + "/001")
	return g
}

// partialLocation returns the name mzName of a metazone qualified with the location of the
// zone id.
func (z *zoneFormatter) partialLocation(id, mz, mzName string) string {
	var loc string
	if country, _ := countryOf(id); country != "" {
		if goldenZone(mz, country) == id {
			loc = z.territoryName(country)
		} else {
			loc = z.exemplarCity(id)
		}
	} else {
		loc = z.exemplarCity(id)
		if loc == "" {
			loc = id
		}
	}
	f := z.name("f")
	if f == "" {
		f = "{1} ({0})"
	}
	return formatMessage(f, loc, mzName)
}

// genericNonLocation returns the generic name of the zone of za other than its location name,
// or an empty string.
func (z *zoneFormatter) genericNonLocation(id string, za zoneAt, long bool) string {
	key := "sg"
	std := "ss"
	if long {
		key = "lg"
		std = "ls"
	}
	if s := z.name("z" + id + "|" + key); s != "" {
		return s
	}
	sec := temporal.FloorDiv(za.t, 1000)
	mz := metazoneOf(id, sec)
	if mz.name == "" {
		return ""
	}
	mzGeneric := z.name("m" + mz.name + "|" + key)
	dst := mz.isDST(za.tz, za.t)
	if !dst && !usesDSTAround(za.tz, za.t) {
		// A zone that uses no daylight saving time around the instant has the standard name.
		s := z.name("z" + id + "|" + std)
		if s == "" {
			s = z.name("m" + mz.name + "|" + std)
		}
		if s != "" && !strings.EqualFold(s, mzGeneric) {
			return s
		}
	}
	if mzGeneric == "" {
		return ""
	}
	golden := goldenZone(mz.name, z.region)
	if golden == "" || golden == id {
		return mzGeneric
	}
	gz, ok := temporal.GetAvailableNamedTimeZone(golden)
	if !ok {
		return mzGeneric
	}
	off := za.offset
	// The offsets of the golden zone are taken at the same wall time.
	gt := za.t + off
	goff := offsetAt(gz, gt)
	gt = za.t + off - goff
	goff = offsetAt(gz, gt)
	if goff != off || isDST(gz, gt) != dst {
		return z.partialLocation(id, mz.name, mzGeneric)
	}
	return mzGeneric
}

// format returns the time zone of za formatted with the pattern field of the letter c and the
// length n.
func (z *zoneFormatter) format(c byte, n int, za zoneAt) string {
	var id string
	if !za.tz.IsOffset() {
		id = cldrZoneID(za.tz.ID())
	} else if c == 'v' && za.tz.ID() == "+00:00" {
		// The fixed offset +00:00 takes the localized name of Greenwich Mean Time.
		id = "Etc/GMT"
	}
	long := n >= 4
	var s string
	switch c {
	case 'z':
		s = z.specific(za.tz, za.t, long)
	case 'v':
		if id != "" {
			s = z.genericNonLocation(id, za, long)
			if s == "" {
				s = z.genericLocation(id)
			}
		}
	case 'V':
		if id != "" && n == 4 {
			s = z.genericLocation(id)
		}
	case 'O':
	}
	if s == "" {
		return z.gmt(za.offset, !long)
	}
	return s
}
