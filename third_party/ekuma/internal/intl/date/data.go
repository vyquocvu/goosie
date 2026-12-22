// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package date

import (
	"slices"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/cache"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
	"github.com/hajimehoshi/ekuma/internal/unicode/cldr"
)

// localeData looks up the CLDR data of a locale, inheriting it from its ancestors.
type localeData struct {
	// chain is the CLDR locale whose data applies, followed by its ancestors.
	chain []locale.CLDR
	// calendars are the tables of the calendar, the first one that has a field winning.
	calendars []cldr.Map
	// monthCalendars, when non-empty, replaces calendars for month-name (M*) lookups.
	monthCalendars []cldr.Map
	iso8601        bool
}

var (
	gregorianTables       = []cldr.Map{cldr.GregorianData}
	iso8601Tables         = []cldr.Map{cldr.ISO8601Patterns}
	buddhistTables        = []cldr.Map{cldr.BuddhistData, cldr.GenericData, cldr.GregorianData}
	buddhistMonthTables   = []cldr.Map{cldr.BuddhistData, cldr.GregorianData}
	chineseTables         = []cldr.Map{cldr.ChineseData, cldr.GenericData, cldr.GregorianData}
	copticTables          = []cldr.Map{cldr.CopticData, cldr.GenericData, cldr.GregorianData}
	dangiTables           = []cldr.Map{cldr.DangiData, cldr.ChineseData, cldr.GenericData, cldr.GregorianData}
	ethioaaTables         = []cldr.Map{cldr.EthioaaData, cldr.EthiopicData, cldr.GenericData, cldr.GregorianData}
	ethiopicTables        = []cldr.Map{cldr.EthiopicData, cldr.GenericData, cldr.GregorianData}
	hebrewTables          = []cldr.Map{cldr.HebrewData, cldr.GenericData, cldr.GregorianData}
	indianTables          = []cldr.Map{cldr.IndianData, cldr.GenericData, cldr.GregorianData}
	islamicCivilTables    = []cldr.Map{cldr.IslamicCivilData, cldr.IslamicData, cldr.GenericData, cldr.GregorianData}
	islamicTblaTables     = []cldr.Map{cldr.IslamicTblaData, cldr.IslamicData, cldr.GenericData, cldr.GregorianData}
	islamicUmalquraTables = []cldr.Map{cldr.IslamicUmalquraData, cldr.IslamicData, cldr.GenericData, cldr.GregorianData}
	japaneseTables        = []cldr.Map{cldr.JapaneseData, cldr.GenericData, cldr.GregorianData}
	japaneseMonthTables   = []cldr.Map{cldr.JapaneseData, cldr.GregorianData}
	persianTables         = []cldr.Map{cldr.PersianData, cldr.GenericData, cldr.GregorianData}
	rocTables             = []cldr.Map{cldr.ROCData, cldr.GenericData, cldr.GregorianData}
	rocMonthTables        = []cldr.Map{cldr.ROCData, cldr.GregorianData}
)

// calendarTables returns the tables of the data of the calendar cal, each falling back to the
// ones after it, along with an optional override table list for month-name (M*) lookups.
func calendarTables(cal string) (tables, monthTables []cldr.Map) {
	switch cal {
	case "buddhist":
		return buddhistTables, buddhistMonthTables
	case "chinese":
		return chineseTables, nil
	case "coptic":
		return copticTables, nil
	case "dangi":
		return dangiTables, nil
	case "ethioaa":
		return ethioaaTables, nil
	case "ethiopic":
		return ethiopicTables, nil
	case "hebrew":
		return hebrewTables, nil
	case "indian":
		return indianTables, nil
	case "islamic-civil":
		return islamicCivilTables, nil
	case "islamic-tbla":
		return islamicTblaTables, nil
	case "islamic-umalqura":
		return islamicUmalquraTables, nil
	case "japanese":
		return japaneseTables, japaneseMonthTables
	case "persian":
		return persianTables, nil
	case "roc":
		return rocTables, rocMonthTables
	}
	return gregorianTables, nil
}

type localeDataKey struct {
	locale   locale.CLDR
	calendar string
}

const maxLocaleDataCache = 128

var (
	localeDataCache = cache.TwoGen[localeDataKey, *localeData]{
		Max: maxLocaleDataCache,
	}
	localeChainCache = cache.TwoGen[locale.CLDR, []locale.CLDR]{
		Max: maxLocaleDataCache,
	}
)

// localeDataFor returns the cached immutable data of the CLDR locale l for the calendar cal.
func localeDataFor(l locale.CLDR, cal string) *localeData {
	k := localeDataKey{
		locale:   l,
		calendar: cal,
	}
	if d, ok := localeDataCache.Get(k); ok {
		return d
	}
	k.locale = locale.CLDR(strings.Clone(string(k.locale)))
	k.calendar = strings.Clone(k.calendar)
	return localeDataCache.Store(k, newLocaleData(k.locale, k.calendar))
}

// newLocaleData returns the data of the CLDR locale l for the calendar cal.
func newLocaleData(l locale.CLDR, cal string) *localeData {
	cals, monthCals := calendarTables(cal)
	return &localeData{
		chain:          localeChainFor(l),
		calendars:      cals,
		monthCalendars: monthCals,
		iso8601:        cal == "iso8601",
	}
}

func localeChainFor(l locale.CLDR) []locale.CLDR {
	if c, ok := localeChainCache.Get(l); ok {
		return c
	}
	key := locale.CLDR(strings.Clone(string(l)))
	var chain []locale.CLDR
	for c, ok := key, true; ok; c, ok = locale.Parent(c) {
		chain = append(chain, c)
	}
	return localeChainCache.Store(key, chain)
}

// lookupStatus returns the field key of the records in m for the locale and its three-state
// status.
func (d *localeData) lookupStatus(m cldr.Map, key string) (string, cldr.FieldStatus) {
	for _, l := range d.chain {
		r, ok := m.Lookup(string(l))
		if !ok {
			continue
		}
		if v, st := cldr.Field(r, key); st != cldr.FieldMissing {
			return v, st
		}
	}
	return "", cldr.FieldMissing
}

// lookup returns the field key of the records in m for the locale.
func (d *localeData) lookup(m cldr.Map, key string) (string, bool) {
	v, st := d.lookupStatus(m, key)
	return v, st == cldr.FieldPresent
}

// tables returns the calendar tables supplying the field key or prefix.
func (d *localeData) tables(key string) []cldr.Map {
	// ISO 8601 has its own patterns and inherits names and append items from Gregorian.
	if d.iso8601 && strings.ContainsRune("FTCASIN", rune(key[0])) {
		return iso8601Tables
	}
	if len(d.monthCalendars) > 0 && key[0] == 'M' {
		return d.monthCalendars
	}
	return d.calendars
}

// calendar returns the field key of the calendar data.
func (d *localeData) calendar(key string) (string, bool) {
	for _, m := range d.tables(key) {
		switch v, st := d.lookupStatus(m, key); st {
		case cldr.FieldPresent:
			return v, true
		case cldr.FieldBlocked:
			return "", false
		}
	}
	return "", false
}

// calendarFields returns the fields of the calendar data whose keys start with prefix, by
// their keys without the prefix.
func (d *localeData) calendarFields(prefix string) map[string]string {
	out := map[string]string{}
	var blocked map[string]bool
	for _, m := range d.tables(prefix) {
		for _, l := range d.chain {
			r, ok := m.Lookup(string(l))
			if !ok {
				continue
			}
			for k, fv := range cldr.RecordFields(r) {
				k, ok := strings.CutPrefix(k, prefix)
				if !ok || blocked[k] {
					continue
				}
				if _, ok := out[k]; ok {
					continue
				}
				if fv.Blocked {
					if blocked == nil {
						blocked = map[string]bool{}
					}
					blocked[k] = true
				} else {
					out[k] = fv.Value
				}
			}
		}
	}
	return out
}

// sortedKeys returns the keys of m sorted.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// numberSymbol returns the number symbol of the locale for the numbering system nu, with the
// key of the records of cldr.NumberData.
func (d *localeData) numberSymbol(nu, key string) string {
	if v, ok := d.lookup(cldr.NumberData, nu+"."+key); ok {
		return v
	}
	v, _ := d.lookup(cldr.NumberData, "latn."+key)
	return v
}

// allowedHours returns the hour formats that the locale tag t allows, most preferred first,
// and its preferred hour letter.
func allowedHours(t locale.Tag) (allowed []string, preferred byte) {
	lang := t.Language
	r := t.EffectiveRegion()
	if t.Language == "" || t.Language == "und" || t.Region == "" {
		if max, ok := locale.AddLikelySubtags(t.LanguageID); ok {
			lang = max.Language
		}
	}
	a, ok := cldr.AllowedHours.Lookup(lang + "-" + r)
	p, _ := cldr.PreferredHours.Lookup(lang + "-" + r)
	if !ok {
		a, ok = cldr.AllowedHours.Lookup(r)
		p, _ = cldr.PreferredHours.Lookup(r)
	}
	if !ok {
		return []string{"H"}, 'H'
	}
	if p == "" {
		p = "H"
	}
	return strings.Fields(a), p[0]
}
