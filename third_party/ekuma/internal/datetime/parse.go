// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package datetime

import (
	"math"
	"strings"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// ParseUTCOnly parses s without a local time zone. It reports false when s has no offset;
// otherwise it returns the parsed time value (or NaN when invalid).
func ParseUTCOnly(p poll.Poller, s string) (float64, bool) {
	var u utcOnlyZone
	t := Parse(p, s, &u)
	if u.needed {
		return math.NaN(), false
	}
	return t, true
}

type utcOnlyZone struct {
	needed bool
}

func (u *utcOnlyZone) Offset(float64) (float64, string) {
	u.needed = true
	return 0, ""
}

// Parse returns the time value that the string s represents, or NaN, checking p
// (if non-nil) while parsing a long string. tz must be non-nil.
func Parse(p poll.Poller, s string, tz TimeZone) float64 {
	if tz == nil {
		panic("datetime: Parse requires a non-nil TimeZone")
	}
	if f, ok := parseDateTime(p, s, tz); ok {
		return f
	}
	if len(s) >= 29 && (s[3] == ' ' || s[3] == ',') {
		if f, ok := parseFormatted(p, s, tz); ok {
			return f
		}
	}
	return parseLegacy(p, s, tz)
}

// fields are the components of a parsed date. month is from 1 to 12.
type fields struct {
	year, month, day                  float64
	hour, minute, second, millisecond float64
	subMsNonZero                      bool

	// offset is the offset from UTC in milliseconds when hasOffset is set.
	offset    float64
	hasOffset bool
}

// timeValue returns the time value of f. A time without an offset is a local time of tz.
func (f *fields) timeValue(tz TimeZone) float64 {
	day := MakeDay(f.year, f.month-1, f.day)
	t := MakeDate(day, MakeTime(f.hour, f.minute, f.second, f.millisecond))
	if f.hasOffset {
		t -= f.offset
	} else {
		if u, ok := tz.(*utcOnlyZone); ok {
			u.needed = true
			return math.NaN()
		}
		t = UTC(t, tz)
	}
	return TimeClip(t)
}

func isDigit(c byte) bool {
	return '0' <= c && c <= '9'
}

func isLetter(c byte) bool {
	return 'a' <= c|0x20 && c|0x20 <= 'z'
}

// pollSteps is the number of bytes that a scanner reads between two calls of its poll function.
const pollSteps = 1 << 16

// scanner reads a string byte by byte.
type scanner struct {
	s   string
	pos int

	// poll, which may be nil, is called every pollSteps steps.
	poll  poll.Poller
	steps int
}

// step counts a step of a loop over the string.
func (sc *scanner) step() {
	sc.steps++
	if sc.steps == pollSteps {
		sc.steps = 0
		if sc.poll != nil {
			sc.poll.Poll()
		}
	}
}

func (sc *scanner) done() bool {
	return sc.pos >= len(sc.s)
}

func (sc *scanner) peek() byte {
	if sc.pos < len(sc.s) {
		return sc.s[sc.pos]
	}
	return 0
}

// accept consumes c if it is the next byte.
func (sc *scanner) accept(c byte) bool {
	if sc.peek() == c && !sc.done() {
		sc.pos++
		return true
	}
	return false
}

// fixed reads exactly n digits.
func (sc *scanner) fixed(n int) (float64, bool) {
	if sc.pos+n > len(sc.s) {
		return 0, false
	}
	s := sc.s[sc.pos : sc.pos+n]
	switch n {
	case 2:
		a, b := s[0]-'0', s[1]-'0'
		if a > 9 || b > 9 {
			return 0, false
		}
		sc.pos += 2
		return float64(10*a + b), true
	case 4:
		a, b, c, d := s[0]-'0', s[1]-'0', s[2]-'0', s[3]-'0'
		if a > 9 || b > 9 || c > 9 || d > 9 {
			return 0, false
		}
		sc.pos += 4
		return float64(1000*int(a) + 100*int(b) + 10*int(c) + int(d)), true
	}
	var v float64
	for i := range len(s) {
		c := s[i]
		if !isDigit(c) {
			return 0, false
		}
		v = v*10 + float64(c-'0')
	}
	sc.pos += n
	return v, true
}

// number reads a run of digits and returns its value and its length.
func (sc *scanner) number() (float64, int) {
	start := sc.pos
	var v float64
	for !sc.done() && isDigit(sc.s[sc.pos]) {
		sc.step()
		v = v*10 + float64(sc.s[sc.pos]-'0')
		sc.pos++
	}
	return v, sc.pos - start
}

// timeField reads a two-digit field, allowing a single digit when relaxed.
func (sc *scanner) timeField(relaxed bool) (float64, bool) {
	if !relaxed {
		return sc.fixed(2)
	}
	v, n := sc.number()
	return v, n >= 1 && n <= 2
}

// fraction reads the digits after a decimal point as milliseconds, truncated,
// and reports whether any discarded digit beyond the third was non-zero.
func (sc *scanner) fraction() (ms float64, subMsNonZero bool, ok bool) {
	n := 0
	for !sc.done() && isDigit(sc.s[sc.pos]) {
		sc.step()
		if n < 3 {
			ms = ms*10 + float64(sc.s[sc.pos]-'0')
		} else if sc.s[sc.pos] != '0' {
			subMsNonZero = true
		}
		n++
		sc.pos++
	}
	switch n {
	case 1:
		ms *= 100
	case 2:
		ms *= 10
	}
	return ms, subMsNonZero, n > 0
}

// daysInMonth returns the number of days in the month m (1 to 12) of the year y.
func daysInMonth(y, m float64) float64 {
	if m == 2 && daysInYear(y) == 366 {
		return 29
	}
	return cumulativeDays[int(m)] - cumulativeDays[int(m)-1]
}

// validTime reports whether the time of day in f is in range. 24:00 is the end of the day.
func (f *fields) validTime() bool {
	if f.hour == 24 {
		return f.minute == 0 && f.second == 0 && f.millisecond == 0 && !f.subMsNonZero
	}
	return f.hour <= 23 && f.minute <= 59 && f.second <= 59
}

// utcOffset reads a signed UTC offset in milliseconds.
func (sc *scanner) utcOffset(relaxed bool) (float64, bool) {
	c := sc.peek()
	if c != '+' && c != '-' {
		return 0, false
	}
	sc.pos++
	h, ok := sc.fixed(2)
	if !ok || h > 23 {
		return 0, false
	}
	var m float64
	if !relaxed || !sc.done() {
		if !sc.accept(':') && !relaxed {
			return 0, false
		}
		if m, ok = sc.fixed(2); !ok || m > 59 {
			return 0, false
		}
	}
	offset := h*msPerHour + m*msPerMinute
	if c == '-' {
		offset = -offset
	}
	return offset, true
}

// parseDateTime parses ISO and space-separated date-time strings.
func parseDateTime(poll poll.Poller, s string, tz TimeZone) (float64, bool) {
	sc := scanner{
		s:    s,
		poll: poll,
	}
	f := fields{
		month: 1,
		day:   1,
	}
	var ok bool
	switch c := sc.peek(); {
	case c == '+' || c == '-':
		sc.pos++
		if f.year, ok = sc.fixed(6); !ok {
			return 0, false
		}
		if c == '-' {
			if f.year == 0 {
				return 0, false
			}
			f.year = -f.year
		}
	default:
		if f.year, ok = sc.fixed(4); !ok {
			return 0, false
		}
	}
	isoDate := true
	var hasDay bool
	if sc.accept('-') {
		var n int
		f.month, n = sc.number()
		if n < 1 || n > 2 || f.month < 1 || f.month > 12 {
			return 0, false
		}
		isoDate = n == 2
		if sc.accept('-') {
			f.day, n = sc.number()
			if n < 1 || n > 2 || f.day < 1 || f.day > daysInMonth(f.year, f.month) {
				return 0, false
			}
			isoDate = isoDate && n == 2
			hasDay = true
		}
	}
	if sc.done() {
		// ISO date-only forms are UTC. A single-digit month or day denotes a local date.
		f.hasOffset = isoDate
		return f.timeValue(tz), true
	}
	var relaxed bool
	if sc.accept('T') {
		if !isoDate {
			return 0, false
		}
	} else if sc.accept(' ') && hasDay {
		relaxed = true
	} else {
		return 0, false
	}
	if f.hour, ok = sc.timeField(relaxed); !ok || !sc.accept(':') {
		return 0, false
	}
	if f.minute, ok = sc.timeField(relaxed); !ok {
		return 0, false
	}
	if sc.accept(':') {
		if f.second, ok = sc.timeField(relaxed); !ok {
			return 0, false
		}
		if sc.accept('.') {
			if f.millisecond, f.subMsNonZero, ok = sc.fraction(); !ok {
				return 0, false
			}
		}
	}
	if !f.validTime() {
		return 0, false
	}
	switch c := sc.peek(); {
	case sc.done():
	case c == 'Z':
		sc.pos++
		f.hasOffset = true
	case c == '+' || c == '-':
		f.offset, ok = sc.utcOffset(relaxed)
		if !ok {
			return 0, false
		}
		f.hasOffset = true
	}
	if !sc.done() {
		return 0, false
	}
	return f.timeValue(tz), true
}

// parseFormatted parses the formats of String and UTCString.
func parseFormatted(poll poll.Poller, s string, tz TimeZone) (float64, bool) {
	if len(s) < 29 {
		return 0, false
	}
	// Only exact abbreviations enter this path.
	switch s[:3] {
	case "Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat":
	default:
		return 0, false
	}
	var f fields
	f.hasOffset = true
	sc := scanner{
		s:    s,
		pos:  4,
		poll: poll,
	}
	var month string
	var ok bool
	utc := s[3] == ','
	if utc {
		if s[4] != ' ' {
			return 0, false
		}
		sc.pos = 5
		if f.day, ok = sc.fixed(2); !ok || !sc.accept(' ') {
			return 0, false
		}
		month = s[8:11]
		sc.pos = 11
	} else {
		if s[3] != ' ' || s[7] != ' ' {
			return 0, false
		}
		month = s[4:7]
		sc.pos = 8
		if f.day, ok = sc.fixed(2); !ok {
			return 0, false
		}
	}
	m := matchMonth3(month)
	// A leading number above 31 can be a year in the legacy grammar.
	if m < 0 || f.day > 31 || !sc.accept(' ') {
		return 0, false
	}
	f.month = float64(m + 1)
	neg := sc.accept('-')
	y, n := sc.number()
	if n < 4 || n > 6 || !sc.accept(' ') {
		return 0, false
	}
	f.year = y
	if neg {
		f.year = -y
	}
	if f.hour, ok = sc.fixed(2); !ok || !sc.accept(':') {
		return 0, false
	}
	if f.minute, ok = sc.fixed(2); !ok || !sc.accept(':') {
		return 0, false
	}
	if f.second, ok = sc.fixed(2); !ok {
		return 0, false
	}
	if !strings.HasPrefix(s[sc.pos:], " GMT") {
		return 0, false
	}
	sc.pos += 4
	if !utc {
		sign := sc.peek()
		if sign != '+' && sign != '-' {
			return 0, false
		}
		sc.pos++
		h, ok := sc.fixed(2)
		if !ok || h > 23 {
			return 0, false
		}
		m, ok := sc.fixed(2)
		if !ok || m > 59 {
			return 0, false
		}
		f.offset = h*msPerHour + m*msPerMinute
		if sign == '-' {
			f.offset = -f.offset
		}
		if !sc.done() {
			tail := s[sc.pos:]
			if len(tail) < 3 || !strings.HasPrefix(tail, " (") || tail[len(tail)-1] != ')' {
				return 0, false
			}
			if !sc.singleComment() {
				// A custom zone name can itself contain an unmatched closing parenthesis.
				if f.day < 1 || !f.validTime() {
					return 0, false
				}
				tv := f.timeValue(tz)
				if !isFinite(tv) {
					return 0, false
				}
				_, name := tz.Offset(tv)
				label := tail[2 : len(tail)-1]
				// Each run of invalid bytes becomes one U+FFFD, so a shorter
				// label is possible only if it contains a replacement character.
				if uint64(len(label)) > 3*uint64(len(name)) ||
					len(label) < len(name) && wtf8.IndexByte(poll, label, "\uFFFD"[0]) < 0 ||
					!wtf8.Equal(poll, label, string(wtf8.FromValidUTF8(poll, name))) {
					return 0, false
				}
				return tv, true
			}
		}
	}
	if !sc.done() {
		return 0, false
	}
	if f.day < 1 || !f.validTime() {
		return math.NaN(), true
	}
	return f.timeValue(tz), true
}

// singleComment consumes a tail enclosed in " (" and ")" and reports whether
// the opening parenthesis stays open until the last byte. A localized display
// name may contain unmatched opening parentheses.
func (sc *scanner) singleComment() bool {
	var depth int
	single := true
	for !sc.done() {
		sc.step()
		switch sc.s[sc.pos] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && sc.pos < len(sc.s)-1 {
				single = false
			}
		}
		sc.pos++
	}
	return single
}

func matchMonth3(s string) int {
	switch s {
	case "Jan":
		return 0
	case "Feb":
		return 1
	case "Mar":
		return 2
	case "Apr":
		return 3
	case "May":
		return 4
	case "Jun":
		return 5
	case "Jul":
		return 6
	case "Aug":
		return 7
	case "Sep":
		return 8
	case "Oct":
		return 9
	case "Nov":
		return 10
	case "Dec":
		return 11
	}
	return -1
}

var fullMonthNames = [12]string{"january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december"}

var legacyZoneHours = map[string]float64{
	"ut": 0, "utc": 0, "gmt": 0, "z": 0,
	"est": -5, "edt": -4,
	"cst": -6, "cdt": -5,
	"mst": -7, "mdt": -6,
	"pst": -8, "pdt": -7,
}

// matchMonth reports the index of the month in fullMonthNames that word is, either in full or
// abbreviated to its first three letters, or -1.
func matchMonth(word string) int {
	for i, n := range fullMonthNames {
		if word == n || len(word) == 3 && word == n[:3] {
			return i
		}
	}
	return -1
}

// legacyYear interprets a year of a legacy format with n digits.
func legacyYear(y float64, n int) float64 {
	if n <= 2 {
		if y < 50 {
			return 2000 + y
		}
		return 1900 + y
	}
	return y
}

func (sc *scanner) skipLegacySpace() bool {
	switch sc.peek() {
	case ' ', '\t', '\n', '\r':
		sc.pos++
		return true
	}
	// Localized times can separate AM or PM with a narrow no-break space.
	if strings.HasPrefix(sc.s[sc.pos:], "\u202f") {
		sc.pos += len("\u202f")
		return true
	}
	return false
}

func (sc *scanner) legacyWord() string {
	start := sc.pos
	for !sc.done() && isLetter(sc.peek()) {
		sc.step()
		sc.pos++
	}
	if sc.pos-start > len("september") {
		return ""
	}
	return strings.ToLower(sc.s[start:sc.pos])
}

// legacyTime reads the fields after the hour and colon.
func (sc *scanner) legacyTime(f *fields) bool {
	var ok bool
	if f.minute, ok = sc.fixed(2); !ok {
		return false
	}
	if sc.accept(':') {
		if f.second, ok = sc.fixed(2); !ok {
			return false
		}
		if sc.accept('.') {
			f.millisecond, f.subMsNonZero, ok = sc.fraction()
			return ok
		}
	}
	// Only a zone designator or a numeric offset may directly follow a whole time field.
	if sc.done() || sc.skipLegacySpace() {
		return true
	}
	switch sc.peek() {
	case 'Z', 'z', '+', '-':
		return true
	}
	return false
}

// parseLegacy parses the formats of [String] and [UTCString] and some common legacy formats.
func parseLegacy(poll poll.Poller, s string, tz TimeZone) float64 {
	nan := math.NaN()
	sc := scanner{
		s:    s,
		poll: poll,
	}
	f := fields{}

	// nums are the numbers that are not part of a time or a slash date, with their digit counts.
	var nums [2]float64
	var numLens [2]int
	var numNeg [2]bool
	numCount := 0

	var hasMonth, hasSlashDate, hasTime bool
	ampm := 0 // 1 for AM and 2 for PM.

	for !sc.done() {
		sc.step()
		if sc.skipLegacySpace() {
			continue
		}
		c := sc.peek()
		switch {
		case c == ',':
			sc.pos++

		case c == '(':
			// A comment ends at its matching parenthesis or at the end of the input.
			var depth int
			for !sc.done() {
				sc.step()
				switch sc.s[sc.pos] {
				case '(':
					depth++
				case ')':
					depth--
				}
				sc.pos++
				if depth == 0 {
					break
				}
			}

		case isLetter(c):
			w := sc.legacyWord()
			if month := matchMonth(w); month >= 0 {
				if hasMonth || hasSlashDate {
					return nan
				}
				hasMonth = true
				f.month = float64(month + 1)
				sc.accept('.')
				continue
			}
			hasNumber := hasTime || hasSlashDate || numCount > 0
			zoneHours, isZone := legacyZoneHours[w]
			switch {
			case hasTime && (w == "am" || w == "pm"):
				if ampm != 0 {
					return nan
				}
				ampm = 1
				if w == "pm" {
					ampm = 2
				}
			case hasNumber && isZone:
				if f.hasOffset {
					return nan
				}
				// GMT and UTC can introduce a signed numeric offset.
				if (w == "gmt" || w == "utc") && hasTime && (sc.peek() == '+' || sc.peek() == '-') {
					continue
				}
				f.offset = zoneHours * msPerHour
				f.hasOffset = true
			default:
				// Ignore weekday names and other words before the first number.
				if hasNumber || isDigit(sc.peek()) {
					return nan
				}
				sc.accept('.')
			}

		case (c == '+' || c == '-') && hasTime:
			// An offset: +hh, +hhmm or +hh:mm.
			if f.hasOffset {
				return nan
			}
			sc.pos++
			h, n := sc.number()
			var m float64
			switch n {
			case 4:
				h, m = math.Floor(h/100), modulo(h, 100)
			case 1, 2:
				if sc.accept(':') {
					var ok bool
					if m, ok = sc.fixed(2); !ok {
						return nan
					}
				}
			default:
				return nan
			}
			if h > 23 || m > 59 {
				return nan
			}
			off := h*msPerHour + m*msPerMinute
			if c == '-' {
				off = -off
			}
			f.offset = off
			f.hasOffset = true

		case c == '-' || isDigit(c):
			neg := sc.accept('-')
			if !isDigit(sc.peek()) {
				return nan
			}
			v, n := sc.number()
			switch {
			case !neg && sc.peek() == ':':
				if hasTime {
					return nan
				}
				hasTime = true
				f.hour = v
				sc.pos++
				if !sc.legacyTime(&f) {
					return nan
				}
			case !neg && sc.peek() == '/':
				if hasSlashDate || hasMonth || numCount > 0 {
					return nan
				}
				hasSlashDate = true
				var parts [3]float64
				var lens [3]int
				parts[0], lens[0] = v, n
				for i := 1; i < 3; i++ {
					if !sc.accept('/') || !isDigit(sc.peek()) {
						return nan
					}
					parts[i], lens[i] = sc.number()
				}
				if lens[0] >= 3 || parts[0] > 31 {
					f.year, f.month, f.day = legacyYear(parts[0], lens[0]), parts[1], parts[2]
				} else {
					f.month, f.day, f.year = parts[0], parts[1], legacyYear(parts[2], lens[2])
				}
			default:
				if numCount == len(nums) {
					return nan
				}
				nums[numCount], numLens[numCount], numNeg[numCount] = v, n, neg
				numCount++
			}

		default:
			return nan
		}
	}

	switch {
	case hasSlashDate:
		if numCount != 0 {
			return nan
		}
	case hasMonth:
		if numCount != 2 {
			return nan
		}
		d, y := 0, 1
		if numLens[0] >= 3 || nums[0] > 31 || numNeg[0] {
			d, y = 1, 0
		}
		if numNeg[d] {
			return nan
		}
		f.day = nums[d]
		f.year = legacyYear(nums[y], numLens[y])
		if numNeg[y] {
			f.year = -nums[y]
		}
	default:
		return nan
	}

	if f.month < 1 || f.month > 12 || f.day < 1 || f.day > 31 {
		return nan
	}
	switch ampm {
	case 0:
		if !f.validTime() {
			return nan
		}
	default:
		if f.hour > 12 || f.minute > 59 || f.second > 59 {
			return nan
		}
		f.hour = modulo(f.hour, 12)
		if ampm == 2 {
			f.hour += 12
		}
	}
	return f.timeValue(tz)
}
