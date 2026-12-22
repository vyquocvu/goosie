// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package datetime implements the date and time operations of ECMAScript.
// Time values count milliseconds since 1970-01-01T00:00:00Z.
// day numbers count calendar days from the same epoch, starting at zero.
package datetime

import (
	"math"
	"math/big"

	"github.com/hajimehoshi/ekuma/internal/numconv"
)

const (
	msPerSecond = 1000
	msPerMinute = 60 * msPerSecond
	msPerHour   = 60 * msPerMinute

	// msPerDay is the number of milliseconds in a day.
	msPerDay = 24 * msPerHour

	// maxTime is the largest absolute value of a time value.
	maxTime = 8.64e15
)

// maxExactInt is the largest magnitude below which every integer is a float64.
const maxExactInt = 1 << 53

// modulo returns x modulo y with the sign of y.
func modulo(x, y float64) float64 {
	if y != 0 && x == math.Trunc(x) && y == math.Trunc(y) && math.Abs(x) <= maxExactInt && math.Abs(y) <= maxExactInt {
		r := int64(x) % int64(y)
		if r != 0 && (r < 0) != (y < 0) {
			r += int64(y)
		}
		return float64(r)
	}
	r := math.Mod(x, y)
	if r != 0 && (r < 0) != (y < 0) {
		r += y
	}
	return r + 0 // Turn -0 into +0.
}

// dayNumber returns the day number containing the time value t, with 1970-01-01 as day zero.
func dayNumber(t float64) float64 {
	return math.Floor(t / msPerDay)
}

// clockFields returns the time of day for a finite time value.
func clockFields(t float64) (hour, minute, second int, millisecond float64) {
	if -maxExactInt <= t && t <= maxExactInt && t == math.Trunc(t) {
		ms := millisecondsSinceMidnight(int64(t))
		return int(ms / msPerHour), int(ms / msPerMinute % 60), int(ms / msPerSecond % 60), float64(ms % msPerSecond)
	}
	return int(HourFromTime(t)), int(MinFromTime(t)), int(SecFromTime(t)), MsFromTime(t)
}

func millisecondsSinceMidnight(t int64) int64 {
	ms := t % msPerDay
	if ms < 0 {
		ms += msPerDay
	}
	return ms
}

// daysInYear returns the number of days (365 or 366) in the Gregorian calendar year y.
func daysInYear(y float64) float64 {
	if -maxExactInt <= y && y <= maxExactInt && y == math.Trunc(y) {
		year := int64(y)
		if year%4 == 0 && (year%100 != 0 || year%400 == 0) {
			return 366
		}
		return 365
	}
	if modulo(y, 4) == 0 && (modulo(y, 100) != 0 || modulo(y, 400) == 0) {
		return 366
	}
	return 365
}

// dayFromYear returns the day number of January 1 of year y.
func dayFromYear(y float64) float64 {
	return 365*(y-1970) + math.Floor((y-1969)/4) - math.Floor((y-1901)/100) + math.Floor((y-1601)/400)
}

// timeFromYear returns the time value at midnight on January 1 of year y.
func timeFromYear(y float64) float64 {
	return msPerDay * dayFromYear(y)
}

// YearFromTime returns the calendar year containing the finite time value t.
func YearFromTime(t float64) float64 {
	y := math.Floor(t/(msPerDay*365.2425)) + 1970
	for timeFromYear(y) > t {
		y--
	}
	for timeFromYear(y+1) <= t {
		y++
	}
	return y
}

// cumulativeDays is the number of days before each month in a year that is not a leap year.
var cumulativeDays = [13]float64{0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334, 365}

// daysBeforeMonth returns the number of days in a year before the month m (0 to 11).
func daysBeforeMonth(m int, leap bool) float64 {
	d := cumulativeDays[m]
	if leap && m >= 2 {
		d++
	}
	return d
}

// monthFromTime returns the year, month (0 to 11), day within the year, and leap status of t.
func monthFromTime(t float64) (year float64, month int, day float64, leap bool) {
	year = YearFromTime(t)
	day = dayNumber(t) - dayFromYear(year)
	leap = daysInYear(year) == 366
	for month < 11 && day >= daysBeforeMonth(month+1, leap) {
		month++
	}
	return year, month, day, leap
}

// CalendarFromTime returns the year, the month (0 to 11) and the day of the month (1 to 31) of the
// finite time value t.
func CalendarFromTime(t float64) (year float64, month int, date float64) {
	year, month, day, leap := monthFromTime(t)
	return year, month, day - daysBeforeMonth(month, leap) + 1
}

// MonthFromTime returns the month of the finite time value t, from 0 (January) to 11 (December).
func MonthFromTime(t float64) float64 {
	_, m, _, _ := monthFromTime(t)
	return float64(m)
}

// DateFromTime returns the day of the month (1 to 31) for the finite time value t.
func DateFromTime(t float64) float64 {
	_, m, d, leap := monthFromTime(t)
	return d - daysBeforeMonth(m, leap) + 1
}

// WeekDay returns the weekday of the time value t, from 0 (Sunday) to 6 (Saturday).
func WeekDay(t float64) float64 {
	d := dayNumber(t) + 4
	if -maxExactInt <= d && d <= maxExactInt {
		w := int64(d) % 7
		if w < 0 {
			w += 7
		}
		return float64(w)
	}
	return modulo(d, 7)
}

// HourFromTime returns the hour of the day (0 to 23) for the time value t.
func HourFromTime(t float64) float64 {
	if -maxExactInt <= t && t <= maxExactInt && t == math.Trunc(t) {
		return float64(millisecondsSinceMidnight(int64(t)) / msPerHour)
	}
	return modulo(math.Floor(t/msPerHour), 24)
}

// MinFromTime returns the minute within the hour (0 to 59) for the time value t.
func MinFromTime(t float64) float64 {
	if -maxExactInt <= t && t <= maxExactInt && t == math.Trunc(t) {
		return float64(millisecondsSinceMidnight(int64(t)) / msPerMinute % 60)
	}
	return modulo(math.Floor(t/msPerMinute), 60)
}

// SecFromTime returns the second within the minute (0 to 59) for the time value t.
func SecFromTime(t float64) float64 {
	if -maxExactInt <= t && t <= maxExactInt && t == math.Trunc(t) {
		return float64(millisecondsSinceMidnight(int64(t)) / msPerSecond % 60)
	}
	return modulo(math.Floor(t/msPerSecond), 60)
}

// MsFromTime returns the millisecond within the second (0 to 999) for the time value t.
func MsFromTime(t float64) float64 {
	return modulo(t, msPerSecond)
}

func isFinite(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

// toInteger implements ToIntegerOrInfinity for a finite number.
func toInteger(f float64) float64 {
	return math.Trunc(f) + 0
}

// MakeTime combines hours, minutes, seconds, and milliseconds into a millisecond offset
// from midnight. It truncates each component toward zero and returns NaN for non-finite input.
func MakeTime(hour, min, sec, ms float64) float64 {
	if !isFinite(hour) || !isFinite(min) || !isFinite(sec) || !isFinite(ms) {
		return math.NaN()
	}
	// The conversions keep the compiler from fusing a multiplication and an addition,
	// which would round differently from the operators of ECMAScript.
	t := float64(toInteger(hour) * msPerHour)
	t = float64(t + float64(toInteger(min)*msPerMinute))
	t = float64(t + float64(toInteger(sec)*msPerSecond))
	return t + toInteger(ms)
}

var (
	bigInt1     = big.NewInt(1)
	bigInt4     = big.NewInt(4)
	bigInt12    = big.NewInt(12)
	bigInt100   = big.NewInt(100)
	bigInt365   = big.NewInt(365)
	bigInt400   = big.NewInt(400)
	bigInt1601  = big.NewInt(1601)
	bigInt1901  = big.NewInt(1901)
	bigInt1969  = big.NewInt(1969)
	bigInt1970  = big.NewInt(1970)
	bigMsPerDay = big.NewInt(msPerDay)
)

// MakeDay returns the day number for the given year, zero-based month, and one-based date.
// It truncates the components toward zero and normalizes out-of-range months and dates.
// It returns NaN for non-finite input or if no finite time value represents the normalized
// year and month.
func MakeDay(year, month, date float64) float64 {
	if !isFinite(year) || !isFinite(month) || !isFinite(date) {
		return math.NaN()
	}
	y, m, dt := toInteger(year), toInteger(month), toInteger(date)
	ym, mn := y, int(m)
	if m < 0 || m >= 12 {
		var ok bool
		if ym, mn, ok = yearMonth(y, m); !ok {
			return math.NaN()
		}
	}
	// For |ym| <= 1e12, the day number fits in an exact float64 (< 2^53) and the
	// millisecond value has ULP <= 2^26 < msPerDay, so a finite integral time value
	// always exists for the first of the month.
	const fastMaxYear = 1e12
	if math.Abs(ym) <= fastMaxYear {
		yi, _ := numconv.ExactInt64(ym)
		leap := yi%4 == 0 && (yi%100 != 0 || yi%400 == 0)
		d := dayFromYearInt64(yi) + daysBeforeMonthInt64(mn, leap)
		return float64(float64(d)+dt) - 1
	}
	return makeDayLarge(ym, mn, dt)
}

// daysBeforeMonthInt64 returns the number of days in a year before the month m (0 to 11).
func daysBeforeMonthInt64(m int, leap bool) int64 {
	var cumulativeDaysInt64 = [13]int64{0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334, 365}
	d := cumulativeDaysInt64[m]
	if leap && m >= 2 {
		d++
	}
	return d
}

func floorDivInt64(a, b int64) int64 {
	q, r := a/b, a%b
	if r < 0 {
		q--
	}
	return q
}

func dayFromYearInt64(y int64) int64 {
	return 365*(y-1970) + floorDivInt64(y-1969, 4) - floorDivInt64(y-1901, 100) + floorDivInt64(y-1601, 400)
}

func dayFromYearBig(y *big.Int) *big.Int {
	var d, t big.Int
	d.Sub(y, bigInt1970)
	d.Mul(&d, bigInt365)

	t.Sub(y, bigInt1969)
	t.Div(&t, bigInt4)
	d.Add(&d, &t)

	t.Sub(y, bigInt1901)
	t.Div(&t, bigInt100)
	d.Sub(&d, &t)

	t.Sub(y, bigInt1601)
	t.Div(&t, bigInt400)
	d.Add(&d, &t)
	return &d
}

// ceilFloat64 returns the smallest finite float64 f such that f >= n,
// or reports false if n exceeds math.MaxFloat64.
func ceilFloat64(n *big.Int) (float64, bool) {
	f, acc := new(big.Float).SetInt(n).Float64()
	if math.IsInf(f, 1) {
		return 0, false
	}
	if math.IsInf(f, -1) {
		return -math.MaxFloat64, true
	}
	if acc == big.Below {
		f = math.Nextafter(f, math.Inf(1))
		if math.IsInf(f, 1) {
			return 0, false
		}
	}
	return f, true
}

func makeDayLarge(ym float64, mn int, dt float64) float64 {
	var yBig, yNextBig big.Int
	new(big.Float).SetFloat64(ym).Int(&yBig)
	yNextBig.Add(&yBig, bigInt1)

	dJan1 := dayFromYearBig(&yBig)
	dJan1Next := dayFromYearBig(&yNextBig)

	var tStartBig, tEndBig big.Int
	tStartBig.Mul(dJan1, bigMsPerDay)
	tEndBig.Mul(dJan1Next, bigMsPerDay)
	tStart, _ := new(big.Float).SetInt(&tStartBig).Float64()
	tEnd, _ := new(big.Float).SetInt(&tEndBig).Float64()
	if math.IsInf(tStart, 1) || math.IsInf(tEnd, -1) || tStart >= tEnd {
		return math.NaN()
	}

	var yearDays big.Int
	yearDays.Sub(dJan1Next, dJan1)
	leap := yearDays.Int64() == 366

	var d, dNext, loBound, hiBound big.Int
	d.Add(dJan1, big.NewInt(daysBeforeMonthInt64(mn, leap)))
	dNext.Add(&d, bigInt1)
	loBound.Mul(&d, bigMsPerDay)
	hiBound.Mul(&dNext, bigMsPerDay)

	tv, ok := ceilFloat64(&loBound)
	if !ok {
		return math.NaN()
	}
	if tv < tStart {
		tv = tStart
	}
	if tv >= tEnd {
		return math.NaN()
	}
	var tvBig big.Int
	new(big.Float).SetFloat64(tv).Int(&tvBig)
	if tvBig.Cmp(&hiBound) >= 0 {
		return math.NaN()
	}

	day, _ := new(big.Float).SetInt(&d).Float64()
	return float64(day+dt) - 1
}

// yearMonth returns the balanced year and the month from 0 to 11 for integral year y and month m.
// It reports false when the balanced year is not finite.
func yearMonth(y, m float64) (float64, int, bool) {
	// The quotient of a division of a float64 can round up past an integer, so compute
	// floor(m / 12) exactly before converting to float64 and adding to y.
	const limit = 1 << 62
	if math.Abs(m) < limit {
		mi := int64(m)
		q, r := mi/12, mi%12
		if r < 0 {
			q--
			r += 12
		}
		ym := y + float64(q)
		if !isFinite(ym) {
			return 0, 0, false
		}
		return ym, int(r), true
	}
	var bm, q, r big.Int
	new(big.Float).SetFloat64(m).Int(&bm)
	// DivMod divides with a remainder from 0 to 11.
	q.DivMod(&bm, bigInt12, &r)
	qf, _ := new(big.Float).SetInt(&q).Float64()
	ym := y + qf
	if !isFinite(ym) {
		return 0, 0, false
	}
	return ym, int(r.Int64()), true
}

// MakeDate returns the time value for the given day number and millisecond offset from
// midnight. It returns NaN if either input or the result is non-finite.
func MakeDate(day, time float64) float64 {
	if !isFinite(day) || !isFinite(time) {
		return math.NaN()
	}
	tv := float64(day*msPerDay) + time
	if !isFinite(tv) {
		return math.NaN()
	}
	return tv
}

// MakeFullYear truncates year toward zero and maps years 0 through 99 to 1900 through 1999.
// It preserves NaN and infinities.
func MakeFullYear(year float64) float64 {
	if math.IsNaN(year) {
		return math.NaN()
	}
	if math.IsInf(year, 0) {
		return year
	}
	y := toInteger(year)
	if 0 <= y && y <= 99 {
		return 1900 + y
	}
	return y
}

// TimeClip truncates time toward zero to whole milliseconds. It returns NaN if time is
// non-finite or its magnitude exceeds 8.64e15 milliseconds.
func TimeClip(time float64) float64 {
	if !isFinite(time) || math.Abs(time) > maxTime {
		return math.NaN()
	}
	return toInteger(time)
}
