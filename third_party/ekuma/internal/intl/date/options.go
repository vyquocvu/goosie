// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package date

import (
	"strings"

	"github.com/hajimehoshi/ekuma/internal/cache"
	"github.com/hajimehoshi/ekuma/internal/intl/locale"
)

// parseLocale parses l as a BCP 47 locale tag, falling back to "und" if invalid.
func parseLocale(l string) locale.Tag {
	if t, ok := locale.Parse(nil, l); ok {
		return t
	}
	return locale.Tag{Language: "und"}
}

// Components are the date and time components of a format, with the values of the options
// of Intl.DateTimeFormat. An empty string or a zero FractionalSecondDigits is an absent
// component.
type Components struct {
	Weekday                string
	Era                    string
	Year                   string
	Month                  string
	Day                    string
	DayPeriod              string
	Hour                   string
	Minute                 string
	Second                 string
	FractionalSecondDigits int
	TimeZoneName           string
}

// Format is a pattern for formatting dates and times in a locale and a calendar.
type Format struct {
	// tag is the parsed available locale, with its Unicode extension keywords.
	tag      locale.Tag
	calendar string
	// hourCycle is the hour cycle of the pattern, or empty when it has no hour.
	hourCycle string
	items     pattern
	// numbers is the pattern's field-specific numbering override, if any.
	numbers      string
	monthDayOnly bool
}

// ForPlainMonthDay returns a format whose ranges omit reference years and eras.
func (f Format) ForPlainMonthDay() *Format {
	f.monthDayOnly = true
	return &f
}

// hourLetters maps the hour cycles to their pattern letters.
var hourLetters = map[string]byte{
	"h11": 'K',
	"h12": 'h',
	"h23": 'H',
	"h24": 'k',
}

// hourCycleOf returns the hour cycle of the first hour field of the pattern items, or an empty
// string when it has none.
func hourCycleOf(items pattern) string {
	for _, it := range items {
		switch it.ch {
		case 'K':
			return "h11"
		case 'h':
			return "h12"
		case 'H':
			return "h23"
		case 'k':
			return "h24"
		}
	}
	return ""
}

// replaceHourCycle replaces the hour letters of the pattern p with that of the hour cycle hc,
// putting a space between a day and an hour that follows it immediately.
func replaceHourCycle(p pattern, hc string) pattern {
	c, ok := hourLetters[hc]
	if !ok {
		return p
	}
	out := make(pattern, 0, len(p))
	var last byte
	for _, it := range p {
		switch it.ch {
		case 'H', 'h', 'K', 'k':
			if last == 'd' {
				out = appendItem(out, item{lit: " "})
			}
			it.ch = c
			out = appendItem(out, it)
		default:
			out = appendItem(out, it)
		}
		last = it.ch
	}
	return out
}

// skeletonFor returns the skeleton for the components c with the hour cycle hc.
func skeletonFor(c Components, hc string) string {
	var b strings.Builder
	switch c.Weekday {
	case "narrow":
		b.WriteString("EEEEE")
	case "long":
		b.WriteString("EEEE")
	case "short":
		b.WriteString("EEE")
	}
	switch c.Era {
	case "narrow":
		b.WriteString("GGGGG")
	case "long":
		b.WriteString("GGGG")
	case "short":
		b.WriteString("GGG")
	}
	switch c.Year {
	case "2-digit":
		b.WriteString("yy")
	case "numeric":
		b.WriteByte('y')
	}
	switch c.Month {
	case "narrow":
		b.WriteString("MMMMM")
	case "long":
		b.WriteString("MMMM")
	case "short":
		b.WriteString("MMM")
	case "2-digit":
		b.WriteString("MM")
	case "numeric":
		b.WriteByte('M')
	}
	switch c.Day {
	case "2-digit":
		b.WriteString("dd")
	case "numeric":
		b.WriteByte('d')
	}
	switch c.DayPeriod {
	case "narrow":
		b.WriteString("BBBBB")
	case "long":
		b.WriteString("BBBB")
	case "short":
		b.WriteByte('B')
	}
	if h := hourLetters[hc]; h != 0 {
		switch c.Hour {
		case "2-digit":
			b.WriteByte(h)
			b.WriteByte(h)
		case "numeric":
			b.WriteByte(h)
		}
	}
	switch c.Minute {
	case "2-digit":
		b.WriteString("mm")
	case "numeric":
		b.WriteByte('m')
	}
	switch c.Second {
	case "2-digit":
		b.WriteString("ss")
	case "numeric":
		b.WriteByte('s')
	}
	for range c.FractionalSecondDigits {
		b.WriteByte('S')
	}
	switch c.TimeZoneName {
	case "long":
		b.WriteString("zzzz")
	case "short":
		b.WriteByte('z')
	case "longOffset":
		b.WriteString("OOOO")
	case "shortOffset":
		b.WriteByte('O')
	case "longGeneric":
		b.WriteString("vvvv")
	case "shortGeneric":
		b.WriteByte('v')
	}
	return b.String()
}

type formatCacheKey struct {
	locale string
	cal    string
	hc     string
	nu     string
	comp   Components
}

type styleFormatCacheKey struct {
	locale    string
	cal       string
	hc        string
	nu        string
	dateStyle string
	timeStyle string
}

const maxFormatCache = 128

var (
	formatCache = cache.TwoGen[formatCacheKey, *Format]{
		Max: maxFormatCache,
	}
	styleFormatCache = cache.TwoGen[styleFormatCacheKey, *Format]{
		Max: maxFormatCache,
	}
)

// NewFormat returns the format for the components c in the available locale l, calendar cal,
// hour cycle hc, and numbering system nu.
func NewFormat(l, cal, hc, nu string, c Components) *Format {
	k := formatCacheKey{
		locale: l,
		cal:    cal,
		hc:     hc,
		nu:     nu,
		comp:   c,
	}
	if f, ok := formatCache.Get(k); ok {
		return f
	}
	l = strings.Clone(l)
	cal = strings.Clone(cal)
	hc = strings.Clone(hc)
	nu = strings.Clone(nu)
	k = formatCacheKey{
		locale: l,
		cal:    cal,
		hc:     hc,
		nu:     nu,
		comp: Components{
			Weekday:                strings.Clone(c.Weekday),
			Era:                    strings.Clone(c.Era),
			Year:                   strings.Clone(c.Year),
			Month:                  strings.Clone(c.Month),
			Day:                    strings.Clone(c.Day),
			DayPeriod:              strings.Clone(c.DayPeriod),
			Hour:                   strings.Clone(c.Hour),
			Minute:                 strings.Clone(c.Minute),
			Second:                 strings.Clone(c.Second),
			FractionalSecondDigits: c.FractionalSecondDigits,
			TimeZoneName:           strings.Clone(c.TimeZoneName),
		},
	}
	t := parseLocale(l)
	if nu != "" {
		t = t.WithKeyword("nu", nu)
	}
	f := newFormatForTag(t, cal, hc, k.comp)
	return formatCache.Store(k, f)
}

func newFormatForTag(t locale.Tag, cal, hc string, c Components) *Format {
	g := generatorFor(t, cal)
	p := g.bestPattern(skeletonFor(c, hc), matchOptions{
		hourLength: true,
	})
	f := newFormat(t, cal, replaceHourCycle(p, hc))
	f.numbers = f.patternNumbers(f.items)
	return f
}

// patternNumbers returns the numbering override for a component or interval pattern.
func (f *Format) patternNumbers(p pattern) string {
	if f.calendar == "japanese" && f.tag.Language == "ja" && p.hasLiteralRune('年') {
		return "y=jpanyear"
	}
	return ""
}

func newFormat(t locale.Tag, cal string, items pattern) *Format {
	return &Format{
		tag:       t,
		calendar:  cal,
		hourCycle: hourCycleOf(items),
		items:     items,
	}
}

// styleLetter returns the letter of the records for the style s.
func styleLetter(s string) string {
	switch s {
	case "full":
		return "f"
	case "long":
		return "l"
	case "medium":
		return "m"
	}
	return "s"
}

// NewStyleFormat returns the format for dateStyle and timeStyle (either may be empty) in the
// available locale l, calendar cal, hour cycle hc, and numbering system nu.
func NewStyleFormat(l, cal, hc, nu, dateStyle, timeStyle string) *Format {
	k := styleFormatCacheKey{
		locale:    l,
		cal:       cal,
		hc:        hc,
		nu:        nu,
		dateStyle: dateStyle,
		timeStyle: timeStyle,
	}
	if f, ok := styleFormatCache.Get(k); ok {
		return f
	}
	l = strings.Clone(l)
	cal = strings.Clone(cal)
	hc = strings.Clone(hc)
	nu = strings.Clone(nu)
	dateStyle = strings.Clone(dateStyle)
	timeStyle = strings.Clone(timeStyle)
	k = styleFormatCacheKey{
		locale:    l,
		cal:       cal,
		hc:        hc,
		nu:        nu,
		dateStyle: dateStyle,
		timeStyle: timeStyle,
	}
	t := parseLocale(l)
	if nu != "" {
		t = t.WithKeyword("nu", nu)
	}
	var d *localeData
	var g *generator
	if timeStyle != "" {
		g = generatorFor(t, cal)
		d = g.data
	} else {
		d = localeDataFor(locale.DataLocale(t.BaseName(nil)), cal)
	}
	var p pattern
	if dateStyle != "" {
		raw, _ := d.calendar("F" + styleLetter(dateStyle))
		p = parsePattern(raw)
	}
	if timeStyle != "" {
		tp := g.timeStylePattern(timeStyle, hc)
		if dateStyle == "" {
			p = tp
		} else {
			glue, ok := d.calendar("A" + styleLetter(dateStyle))
			if !ok {
				glue, _ = d.calendar("C" + styleLetter(dateStyle))
			}
			p = substituteMessage(glue, tp, p)
		}
	}
	f := newFormat(t, cal, p)
	if dateStyle != "" {
		f.numbers, _ = d.calendar("N" + styleLetter(dateStyle))
	}
	return styleFormatCache.Store(k, f)
}

func (g *generator) timeStylePattern(style, hc string) pattern {
	raw, _ := g.data.calendar("T" + styleLetter(style))
	p := parsePattern(raw)
	if hourCycleOf(p) == hc {
		return p
	}
	s := newSkeletonItems(p).String()
	c := hourLetters[hc]
	var b strings.Builder
	for i := range len(s) {
		switch s[i] {
		case 'a', 'b', 'B':
		case 'h', 'H', 'K', 'k':
			b.WriteByte(c)
		default:
			b.WriteByte(s[i])
		}
	}
	return replaceHourCycle(g.bestPattern(b.String(), matchOptions{
		hourLength: true,
	}), hc)
}

// Components returns the components of f.
func (f *Format) Components() Components {
	var c Components
	width := func(n int) string {
		switch {
		case n == 4:
			return "long"
		case n == 5:
			return "narrow"
		}
		return "short"
	}
	digits := func(n int) string {
		if n == 2 {
			return "2-digit"
		}
		return "numeric"
	}
	for _, it := range f.items {
		switch it.ch {
		case 'E', 'c':
			if it.ch == 'c' && it.n < 3 {
				continue
			}
			c.Weekday = width(it.n)
		case 'G':
			c.Era = width(it.n)
		case 'y', 'Y':
			c.Year = digits(it.n)
		case 'u', 'U', 'r':
			c.Year = "numeric"
		case 'M', 'L':
			if it.n <= 2 {
				c.Month = digits(it.n)
			} else {
				c.Month = width(it.n)
			}
		case 'd':
			c.Day = digits(it.n)
		case 'b', 'B':
			c.DayPeriod = width(it.n)
		case 'h', 'H', 'K', 'k':
			c.Hour = digits(it.n)
		case 'm':
			c.Minute = digits(it.n)
		case 's':
			c.Second = digits(it.n)
		case 'S':
			c.FractionalSecondDigits = it.n
		case 'z':
			if it.n == 4 {
				c.TimeZoneName = "long"
			} else {
				c.TimeZoneName = "short"
			}
		case 'O':
			if it.n == 4 {
				c.TimeZoneName = "longOffset"
			} else {
				c.TimeZoneName = "shortOffset"
			}
		case 'v':
			if it.n == 4 {
				c.TimeZoneName = "longGeneric"
			} else {
				c.TimeZoneName = "shortGeneric"
			}
		}
	}
	return c
}
