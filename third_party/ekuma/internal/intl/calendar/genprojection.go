// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build ignore

// This program generates chinaprojection.deflate from astronomical new moons and
// principal solar terms (Jean Meeus, Astronomical Algorithms, 2nd ed.).
// Run it with go generate in the calendar package.
package main

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"log"
	"math"
	"os"
	"time"
)

// The first projected year follows the ICU4X table. The last ends at the
// handoff to the mean calendar before the projection has a new year earlier
// than January 19.
const (
	firstYear = 2103
	lastYear  = 8485
)

const degToRad = math.Pi / 180

func julianDay(year int, month time.Month, day int) int {
	const unixEpoch = 2440588
	return int(time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Unix()/86400) + unixEpoch
}

// deltaT returns TT - UT in seconds using the Espenak and Meeus (2006)
// polynomial expressions for years from 2050 onward.
func deltaT(year float64) float64 {
	u := (year - 1820) / 100
	dt := -20 + 32*u*u
	if year < 2150 {
		dt -= 0.5628 * (2150 - year)
	}
	return dt
}

// utcPlus8Day converts a Julian Ephemeris Day (TT) to the Julian Day Number of
// the civil date in UTC+8.
func utcPlus8Day(jde float64) int {
	year := 2000 + (jde-2451545.0)/365.25
	jdUT := jde - deltaT(year)/86400.0
	return int(math.Floor(jdUT + 0.5 + 8.0/24.0))
}

func mod360(deg float64) float64 {
	r := math.Mod(deg, 360)
	if r < 0 {
		r += 360
	}
	return r
}

func wrap180(deg float64) float64 {
	r := mod360(deg)
	if r >= 180 {
		r -= 360
	}
	return r
}

// solarLongitude returns the Sun's apparent ecliptic longitude in degrees
// [0, 360) at the given Julian Ephemeris Day (Meeus, Ch. 25).
func solarLongitude(jde float64) float64 {
	t := (jde - 2451545.0) / 36525.0
	t2 := t * t

	l0 := mod360(280.46646 + 36000.76983*t + 0.0003032*t2)
	m := mod360(357.52911 + 35999.05029*t - 0.0001537*t2)
	mRad := m * degToRad

	c := (1.914602-0.004817*t-0.000014*t2)*math.Sin(mRad) +
		(0.019993-0.000101*t)*math.Sin(2*mRad) +
		0.000289*math.Sin(3*mRad)

	trueLong := l0 + c
	omega := (125.04 - 1934.136*t) * degToRad
	return mod360(trueLong - 0.00569 - 0.00478*math.Sin(omega))
}

// solarTermJDE finds the Julian Ephemeris Day near approxJDE when the Sun's
// apparent ecliptic longitude equals targetDeg.
func solarTermJDE(approxJDE, targetDeg float64) float64 {
	jde := approxJDE
	for range 12 {
		diff := wrap180(targetDeg - solarLongitude(jde))
		if math.Abs(diff) < 1e-7 {
			break
		}
		jde += diff * (365.2422 / 360.0)
	}
	return jde
}

// winterSolsticeDay returns the UTC+8 civil Julian Day Number of the December
// solstice (solar longitude 270 degrees) in the given Gregorian year.
func winterSolsticeDay(year int) int {
	approx := float64(julianDay(year, time.December, 21))
	return utcPlus8Day(solarTermJDE(approx, 270))
}

// newMoonJDE returns the Julian Ephemeris Day of astronomical new moon k,
// where k = 0 is the new moon of January 2000 (Meeus, Ch. 49).
func newMoonJDE(k int) float64 {
	kf := float64(k)
	t := kf / 1236.85
	t2 := t * t
	t3 := t2 * t
	t4 := t3 * t

	jde := 2451550.09766 +
		29.530588861*kf +
		0.00015437*t2 -
		0.000000150*t3 +
		0.00000000073*t4

	e := 1 - 0.002516*t - 0.0000074*t2
	e2 := e * e

	m := mod360(2.5534+29.10535670*kf-0.0000014*t2-0.00000011*t3) * degToRad
	mp := mod360(201.5643+385.81693528*kf+0.0107582*t2+0.00001238*t3-0.000000058*t4) * degToRad
	f := mod360(160.7108+390.67050284*kf-0.0016118*t2-0.00000227*t3+0.000000011*t4) * degToRad
	omega := mod360(124.7746-1.56375588*kf+0.0020672*t2+0.00000215*t3) * degToRad

	corr := -0.40720*math.Sin(mp) +
		0.17241*e*math.Sin(m) +
		0.01608*math.Sin(2*mp) +
		0.01039*math.Sin(2*f) +
		0.00739*e*math.Sin(mp-m) -
		0.00514*e*math.Sin(mp+m) +
		0.00208*e2*math.Sin(2*m) -
		0.00111*math.Sin(mp-2*f) -
		0.00057*math.Sin(mp+2*f) +
		0.00056*e*math.Sin(2*mp+m) -
		0.00042*math.Sin(3*mp) +
		0.00042*e*math.Sin(m+2*f) +
		0.00038*e*math.Sin(m-2*f) -
		0.00024*e*math.Sin(2*mp-m) -
		0.00017*math.Sin(omega) -
		0.00007*math.Sin(mp+2*m) +
		0.00004*math.Sin(2*mp-2*f) +
		0.00004*math.Sin(3*m) +
		0.00003*math.Sin(mp+m-2*f) +
		0.00003*math.Sin(2*mp+2*f) -
		0.00003*math.Sin(mp+m+2*f) +
		0.00003*math.Sin(mp-m+2*f) -
		0.00002*math.Sin(mp-m-2*f) -
		0.00002*math.Sin(3*mp+m) +
		0.00002*math.Sin(4*mp)

	// Planetary arguments (Meeus, Ch. 49).
	a1 := mod360(299.77+0.107408*kf-0.009173*t2) * degToRad
	a2 := mod360(251.88+0.016321*kf) * degToRad
	a3 := mod360(251.83+26.651886*kf) * degToRad
	a4 := mod360(349.42+36.412478*kf) * degToRad
	a5 := mod360(84.66+18.206239*kf) * degToRad
	a6 := mod360(141.74+53.303771*kf) * degToRad
	a7 := mod360(207.14+2.453732*kf) * degToRad
	a8 := mod360(154.84+7.306860*kf) * degToRad
	a9 := mod360(34.52+27.261239*kf) * degToRad
	a10 := mod360(207.19+0.121824*kf) * degToRad
	a11 := mod360(291.34+1.844379*kf) * degToRad
	a12 := mod360(161.72+24.198154*kf) * degToRad
	a13 := mod360(239.56+25.513099*kf) * degToRad
	a14 := mod360(331.55+3.592518*kf) * degToRad

	corr += 0.000325*math.Sin(a1) +
		0.000165*math.Sin(a2) +
		0.000164*math.Sin(a3) +
		0.000126*math.Sin(a4) +
		0.000110*math.Sin(a5) +
		0.000062*math.Sin(a6) +
		0.000060*math.Sin(a7) +
		0.000056*math.Sin(a8) +
		0.000047*math.Sin(a9) +
		0.000042*math.Sin(a10) +
		0.000040*math.Sin(a11) +
		0.000037*math.Sin(a12) +
		0.000035*math.Sin(a13) +
		0.000023*math.Sin(a14)

	return jde + corr
}

func newMoonDay(k int) int {
	return utcPlus8Day(newMoonJDE(k))
}

// newMoonOnOrBefore returns the lunation index k of the latest new moon whose
// UTC+8 civil day is on or before day.
func newMoonOnOrBefore(day int) int {
	k := int(math.Round((float64(day) - 2451550.09766) / 29.530588861))
	for newMoonDay(k) > day {
		k--
	}
	for newMoonDay(k+1) <= day {
		k++
	}
	return k
}

// hasMajorSolarTerm reports whether the lunar month starting on startDay and
// ending before endDay contains a principal solar term (multiple of 30 degrees).
func hasMajorSolarTerm(startDay, endDay int) bool {
	approx := float64(startDay+endDay) / 2.0
	lon := solarLongitude(approx)
	base := math.Floor(lon/30.0) * 30.0
	for _, offset := range []float64{-30, 0, 30} {
		target := mod360(base + offset)
		diff := wrap180(target - lon)
		termDay := utcPlus8Day(solarTermJDE(approx+diff*(365.2422/360.0), target))
		if termDay >= startDay && termDay < endDay {
			return true
		}
	}
	return false
}

type lunarMonth struct {
	startDay int
	days     int
	number   int
	leap     bool
}

// suiMonths returns the lunar months from the Month 11 containing the December
// solstice of year-1 through the month before the Month 11 containing the
// December solstice of year.
func suiMonths(year int) []lunarMonth {
	wsPrev := winterSolsticeDay(year - 1)
	wsCurr := winterSolsticeDay(year)
	k0 := newMoonOnOrBefore(wsPrev)
	k1 := newMoonOnOrBefore(wsCurr)
	n := k1 - k0
	if n != 12 && n != 13 {
		log.Fatalf("sui %d: unexpected month count %d", year, n)
	}

	starts := make([]int, n+1)
	for i := range n + 1 {
		starts[i] = newMoonDay(k0 + i)
	}

	leapIndex := -1
	if n == 13 {
		for i := 1; i < n; i++ {
			if !hasMajorSolarTerm(starts[i], starts[i+1]) {
				leapIndex = i
				break
			}
		}
		if leapIndex < 0 {
			log.Fatalf("sui %d: 13 months but no leap month found", year)
		}
	}

	months := make([]lunarMonth, n)
	num := 11
	for i := range n {
		isLeap := i == leapIndex
		if i > 0 && !isLeap {
			num = num%12 + 1
		}
		months[i] = lunarMonth{
			startDay: starts[i],
			days:     starts[i+1] - starts[i],
			number:   num,
			leap:     isLeap,
		}
	}
	return months
}

func main() {
	var data []byte
	nextDay := julianDay(firstYear, time.February, 7)

	prevSui := suiMonths(firstYear)
	for year := firstYear; year <= lastYear; year++ {
		nextSui := suiMonths(year + 1)

		// Collect the months belonging to Chinese year: from regular Month 1
		// in prevSui through the last month before regular Month 1 in nextSui.
		var months []lunarMonth
		inYear := false
		for _, m := range prevSui {
			if m.number == 1 && !m.leap {
				inYear = true
			}
			if inYear {
				months = append(months, m)
			}
		}
		for _, m := range nextSui {
			if m.number == 1 && !m.leap {
				break
			}
			months = append(months, m)
		}
		prevSui = nextSui

		offset := nextDay - julianDay(year, time.January, 19)
		if offset < 0 || offset >= 64 {
			log.Fatalf("year %d: new year offset %d is outside the packed range", year, offset)
		}
		record := uint32(offset) << 17
		var ordinal, regular, leap int
		for _, m := range months {
			ordinal++
			if m.startDay != nextDay {
				log.Fatalf("year %d month %d: discontinuous new moon (got %d, want %d)", year, ordinal, m.startDay, nextDay)
			}
			if m.leap {
				if regular == 0 || leap != 0 || m.number != regular {
					log.Fatalf("year %d month %d: invalid leap month %d", year, ordinal, m.number)
				}
				leap = ordinal
			} else {
				regular++
				if m.number != regular {
					log.Fatalf("year %d month %d: invalid regular month %d", year, ordinal, m.number)
				}
			}
			switch m.days {
			case 29:
			case 30:
				record |= 1 << (ordinal - 1)
			default:
				log.Fatalf("year %d month %d: invalid length %d", year, ordinal, m.days)
			}
			nextDay += m.days
		}
		if regular != 12 {
			log.Fatalf("year %d: got %d regular months", year, regular)
		}
		data = binary.LittleEndian.AppendUint32(data, record|uint32(leap)<<13)
	}
	if nextDay != julianDay(lastYear+1, time.February, 14) {
		log.Fatalf("last projected year ends at unexpected Julian day %d (want %d)", nextDay, julianDay(lastYear+1, time.February, 14))
	}
	var compressed bytes.Buffer
	w, err := flate.NewWriter(&compressed, flate.BestCompression)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		log.Fatal(err)
	}
	if err := w.Close(); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("chinaprojection.deflate", compressed.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}
