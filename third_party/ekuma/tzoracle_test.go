// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !js

package ekuma_test

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma"
	"github.com/hajimehoshi/ekuma/internal/datetime"
)

type oracleTZType struct {
	offset int32
	isDST  bool
	abbr   string
}

type oracleTZTransition struct {
	when  int64
	index uint8
}

func buildOracleTZif(types []oracleTZType, transitions []oracleTZTransition, footer string) []byte {
	be := binary.BigEndian
	var abbrBuf []byte
	abbrIdx := make([]byte, len(types))
	for i, typ := range types {
		abbrIdx[i] = byte(len(abbrBuf))
		abbrBuf = append(abbrBuf, typ.abbr...)
		abbrBuf = append(abbrBuf, 0)
	}
	var data []byte
	for _, n := range []int{0, len(transitions)} {
		data = append(data, "TZif3"...)
		data = append(data, make([]byte, 15+3*4)...)
		data = be.AppendUint32(data, uint32(n))
		data = be.AppendUint32(data, uint32(len(types)))
		data = be.AppendUint32(data, uint32(len(abbrBuf)))
		if n > 0 {
			for _, tr := range transitions {
				data = be.AppendUint64(data, uint64(tr.when))
			}
			for _, tr := range transitions {
				data = append(data, tr.index)
			}
		}
		for i, typ := range types {
			data = be.AppendUint32(data, uint32(typ.offset))
			if typ.isDST {
				data = append(data, 1)
			} else {
				data = append(data, 0)
			}
			data = append(data, abbrIdx[i])
		}
		data = append(data, abbrBuf...)
	}
	data = append(data, '\n')
	data = append(data, footer...)
	data = append(data, '\n')
	return data
}

func formatLongOffset(sec datetime.ExactOffsetSec) string {
	s := sec.Seconds()
	sign := "+"
	if s < 0 {
		sign = "-"
		s = -s
	}
	h, m, rem := s/3600, s/60%60, s%60
	if rem != 0 {
		return fmt.Sprintf("GMT%s%02d:%02d:%02d", sign, h, m, rem)
	}
	return fmt.Sprintf("GMT%s%02d:%02d", sign, h, m)
}

// TestTZifEndToEndOracle verifies Date string formatting, Intl.DateTimeFormat offset
// formatting, and Temporal.ZonedDateTime.prototype.getTimeZoneTransition ("next" and
// "previous") against the pure-Go TZif + POSIX evaluator for adversarial TZif payloads.
func TestTZifEndToEndOracle(t *testing.T) {
	y := func(year int, month time.Month, day, hour int) int64 {
		return time.Date(year, month, day, hour, 0, 0, 0, time.UTC).Unix()
	}

	for _, tc := range []struct {
		name        string
		types       []oracleTZType
		transitions []oracleTZTransition
		footer      string
		probes      []int64
	}{
		{
			name: "1969-1970 crossing with sub-second-adjacent transitions",
			types: []oracleTZType{
				{offset: -18000, abbr: "EST"},
				{offset: -14400, isDST: true, abbr: "EDT"},
				{offset: -10800, abbr: "AST"},
			},
			transitions: []oracleTZTransition{
				{when: -86400, index: 1},
				{when: -1, index: 0},
				{when: 0, index: 2},
				{when: 1, index: 0},
				{when: 86400, index: 1},
			},
			footer: "EST5EDT,M3.2.0,M11.1.0",
			probes: []int64{-86401, -86400, -1, 0, 1, 86399, 86400, y(1970, 3, 1, 0), y(1970, 6, 1, 0)},
		},
		{
			name: "sub-minute historical LMT transitions",
			types: []oracleTZType{
				{offset: -52, abbr: "LMT"},
				{offset: -1, abbr: "LMT"},
				{offset: -59, abbr: "LMT"},
				{offset: -60, abbr: "LMT"},
				{offset: 0, abbr: "GMT"},
			},
			transitions: []oracleTZTransition{
				{when: y(1900, 1, 1, 0), index: 1},
				{when: y(1905, 1, 1, 0), index: 2},
				{when: y(1910, 1, 1, 0), index: 3},
				{when: y(1915, 1, 1, 0), index: 4},
			},
			footer: "GMT0",
			probes: []int64{y(1899, 6, 1, 0), y(1900, 1, 1, 0), y(1905, 1, 1, 0), y(1910, 1, 1, 0), y(1915, 1, 1, 0)},
		},
		{
			name: "extreme +-14h to +-23:59 and invalid >=24h offsets",
			types: []oracleTZType{
				{offset: -14 * 3600, abbr: "-14"},
				{offset: 86369, abbr: "MAXP"},
				{offset: 86400, abbr: "BAD"},
				{offset: -86369, abbr: "MAXN"},
			},
			transitions: []oracleTZTransition{
				{when: y(2020, 1, 1, 0), index: 1},
				{when: y(2020, 4, 1, 0), index: 2},
				{when: y(2020, 7, 1, 0), index: 3},
			},
			footer: "<+14>-14",
			probes: []int64{y(2019, 12, 1, 0), y(2020, 2, 1, 0), y(2020, 5, 1, 0), y(2020, 8, 1, 0)},
		},
		{
			name: "consecutive same-direction DST gaps and abbreviation-only transitions",
			types: []oracleTZType{
				{offset: 0, abbr: "A1"},
				{offset: 0, abbr: "A2"},
				{offset: 3600, isDST: true, abbr: "D1"},
				{offset: 7200, isDST: true, abbr: "D2"},
			},
			transitions: []oracleTZTransition{
				{when: y(2024, 1, 1, 0), index: 1},
				{when: y(2024, 3, 10, 2), index: 2},
				{when: y(2024, 3, 10, 12), index: 3},
			},
			footer: "",
			probes: []int64{y(2023, 12, 1, 0), y(2024, 2, 1, 0), y(2024, 3, 10, 5), y(2024, 4, 1, 0)},
		},
		{
			name: "negative DST Dublin-style",
			types: []oracleTZType{
				{offset: 3600, abbr: "IST"},
			},
			footer: "IST-1GMT0,M10.5.0,M3.5.0/1",
			probes: []int64{y(2024, 1, 15, 0), y(2024, 7, 15, 0), y(2025, 1, 15, 0)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := buildOracleTZif(tc.types, tc.transitions, tc.footer)
			oracle, err := datetime.ParseTZif(data)
			if err != nil {
				t.Fatalf("ParseTZif: %v", err)
			}
			// Use a recognized IANA identifier so Temporal treats it as a named zone with exact offsets.
			loc, err := time.LoadLocationFromTZData("America/New_York", data)
			if err != nil {
				t.Fatalf("LoadLocationFromTZData: %v", err)
			}
			var vm ekuma.VM
			vm.SetTimeZone(loc)

			for _, sec := range tc.probes {
				vm.SetClock(func() time.Time { return time.Unix(sec, 0) })
				ms := sec * 1000
				off, abbr := oracle.Offset(float64(ms))
				wantDateStr := datetime.String(float64(ms), off, abbr)
				wantLongOffset := formatLongOffset(oracle.OffsetSeconds(sec))

				wantNext := "null"
				if tr, ok := oracle.Transition(sec, true); ok {
					wantNext = strconv.FormatInt(tr*1000, 10)
				}
				wantPrev := "null"
				if tr, ok := oracle.Transition(sec, false); ok {
					wantPrev = strconv.FormatInt(tr*1000, 10)
				}

				src := fmt.Sprintf(`(() => {
					const ms = %d;
					const d = new Date(ms);
					const z = Temporal.Now.zonedDateTimeISO();
					const nextTr = z.getTimeZoneTransition("next");
					const prevTr = z.getTimeZoneTransition("previous");
					const parts = new Intl.DateTimeFormat("en-US", {
						timeZoneName: "longOffset",
					}).formatToParts(d);
					const tzPart = parts.find(p => p.type === "timeZoneName").value;
					return [
						d.toString(),
						tzPart,
						nextTr ? String(nextTr.epochMilliseconds) : "null",
						prevTr ? String(prevTr.epochMilliseconds) : "null",
					].join(" | ");
				})()`, ms)

				got := run(t, &vm, src)
				want := fmt.Sprintf("%s | %s | %s | %s", wantDateStr, wantLongOffset, wantNext, wantPrev)
				if got != want {
					// Date.toString() can substitute a localized CLDR zone name when the
					// offset matches the system America/New_York zone. Check the date/time
					// and GMT±HHMM prefix plus all Temporal/Intl fields strictly.
					dateOnly := fmt.Sprintf(`(() => {
						const ms = %d;
						const z = Temporal.Now.zonedDateTimeISO();
						const nextTr = z.getTimeZoneTransition("next");
						const prevTr = z.getTimeZoneTransition("previous");
						const parts = new Intl.DateTimeFormat("en-US", {
							timeZoneName: "longOffset",
						}).formatToParts(new Date(ms));
						const tzPart = parts.find(p => p.type === "timeZoneName").value;
						return [
							new Date(ms).toString().slice(0, 33),
							tzPart,
							nextTr ? String(nextTr.epochMilliseconds) : "null",
							prevTr ? String(prevTr.epochMilliseconds) : "null",
						].join(" | ");
					})()`, ms)
					gotTrim := run(t, &vm, dateOnly)
					wantTrim := fmt.Sprintf("%s | %s | %s | %s", wantDateStr[:33], wantLongOffset, wantNext, wantPrev)
					if gotTrim != wantTrim {
						t.Errorf("sec=%d:\ngot:  %s\nwant: %s", sec, gotTrim, wantTrim)
					}
				}
			}
		})
	}
}
