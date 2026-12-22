// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package builtin_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/builtin"
	"github.com/hajimehoshi/ekuma/internal/intl/calendar"
	"github.com/hajimehoshi/ekuma/internal/runtime/engine"
	"github.com/hajimehoshi/ekuma/internal/runtime/value"
	"github.com/hajimehoshi/ekuma/internal/temporal"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

func BenchmarkTemporalPrepareCalendarFields(b *testing.B) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "PlainDateTimeFrom",
			src:  `Temporal.PlainDateTime.from({year: 2025, month: 6, day: 15, hour: 10, minute: 30, second: 45})`,
		},
		{
			name: "ZonedDateTimeFrom",
			src:  `Temporal.ZonedDateTime.from({year: 2025, month: 6, day: 15, hour: 10, minute: 30, timeZone: "UTC"})`,
		},
		{
			name: "ZonedDateTimeWith",
			src:  `zdt.with({hour: 12, minute: 15})`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			setup, err := cx.ParseScript(nil, "setup.js", wtf8.String(`var zdt = Temporal.ZonedDateTime.from("2025-06-15T10:30:00Z[UTC]");`))
			if err != nil {
				b.Fatal(err)
			}
			if _, _, err := setup.ScriptEvaluation(); err != nil {
				b.Fatal(err)
			}
			fnScript, err := cx.ParseScript(nil, "bench.js", wtf8.String(`(function() { return `+tc.src+`; })`))
			if err != nil {
				b.Fatal(err)
			}
			fnVal, _, err := fnScript.ScriptEvaluation()
			if err != nil {
				b.Fatal(err)
			}
			fnObj := fnVal.Object()
			b.ReportAllocs()
			for b.Loop() {
				_ = cx.Call(fnObj, value.Undefined)
			}
		})
	}
}

func TestTemporalPrepareCalendarFieldsOrder(t *testing.T) {
	temporal.SetCalendars(calendar.Temporal)
	t.Cleanup(func() {
		temporal.SetCalendars(nil)
	})
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	s, err := cx.ParseScript(nil, "order.js", wtf8.String(`
		function recordOrder(cal, fn) {
			const seen = [];
			const bag = new Proxy({year: 2025, month: 6, day: 15, hour: 10, minute: 30, timeZone: "UTC", calendar: cal}, {
				get(target, prop, receiver) {
					seen.push(String(prop));
					return Reflect.get(target, prop, receiver);
				},
			});
			fn(bag);
			return seen.join(",");
		}
		[
			recordOrder("iso8601", b => Temporal.PlainDateTime.from(b)),
			recordOrder("gregory", b => Temporal.PlainDateTime.from(b)),
			recordOrder("iso8601", b => Temporal.ZonedDateTime.from(b)),
			recordOrder("gregory", b => Temporal.ZonedDateTime.from(b)),
		].join("|");
	`))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	want := "calendar,day,hour,microsecond,millisecond,minute,month,monthCode,nanosecond,second,year|" +
		"calendar,day,era,eraYear,hour,microsecond,millisecond,minute,month,monthCode,nanosecond,second,year|" +
		"calendar,day,hour,microsecond,millisecond,minute,month,monthCode,nanosecond,offset,second,timeZone,year|" +
		"calendar,day,era,eraYear,hour,microsecond,millisecond,minute,month,monthCode,nanosecond,offset,second,timeZone,year"
	if got := string(v.String()); got != want {
		t.Errorf("field order:\ngot  %q\nwant %q", got, want)
	}
}

func BenchmarkTemporalAllocOptimizations(b *testing.B) {
	for _, tc := range []struct {
		name  string
		setup string
		src   string
	}{
		{
			name:  "InstantEpochNsRoundTrip",
			setup: `var inst = Temporal.Instant.fromEpochNanoseconds(1700000000123456789n);`,
			src:   `Temporal.Instant.fromEpochNanoseconds(inst.epochNanoseconds)`,
		},
		{
			name:  "DurationTotal",
			setup: `var dur = Temporal.Duration.from({hours: 2, minutes: 30, seconds: 45});`,
			src:   `dur.total("hours")`,
		},
		{
			name:  "PlainDateFrom",
			setup: `var pdBag = {year: 2025, month: 6, day: 15};`,
			src:   `Temporal.PlainDate.from(pdBag)`,
		},
		{
			name:  "InstantToString",
			setup: `var inst = Temporal.Instant.fromEpochNanoseconds(1700000000123456789n);`,
			src:   `inst.toString()`,
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cx, _ := engine.NewExecutionContext(nil)
			builtin.Install(cx)
			if tc.setup != "" {
				setup, err := cx.ParseScript(nil, "setup.js", wtf8.String(tc.setup))
				if err != nil {
					b.Fatal(err)
				}
				if _, _, err := setup.ScriptEvaluation(); err != nil {
					b.Fatal(err)
				}
			}
			fnScript, err := cx.ParseScript(nil, "bench.js", wtf8.String(`(function() { return `+tc.src+`; })`))
			if err != nil {
				b.Fatal(err)
			}
			fnVal, _, err := fnScript.ScriptEvaluation()
			if err != nil {
				b.Fatal(err)
			}
			fnObj := fnVal.Object()
			b.ReportAllocs()
			for b.Loop() {
				_ = cx.Call(fnObj, value.Undefined)
			}
		})
	}
}

func TestTemporalEpochNanosecondsBoundaries(t *testing.T) {
	cx, _ := engine.NewExecutionContext(nil)
	builtin.Install(cx)
	s, err := cx.ParseScript(nil, "epoch_ns.js", wtf8.String(`
		const cases = [
			0n,
			1n,
			-1n,
			1700000000123456789n,
			-(1n << 63n),
			(1n << 63n) - 1n,
			1n << 63n,
			-(1n << 63n) - 1n,
			8640000000000000000000n,
			-8640000000000000000000n,
		];
		for (const ns of cases) {
			const i1 = new Temporal.Instant(ns);
			if (i1.epochNanoseconds !== ns) {
				throw new Error("new Instant mismatch for " + ns + ": " + i1.epochNanoseconds);
			}
			const i2 = Temporal.Instant.fromEpochNanoseconds(ns);
			if (i2.epochNanoseconds !== ns) {
				throw new Error("fromEpochNanoseconds mismatch for " + ns + ": " + i2.epochNanoseconds);
			}
		}
		for (const bad of [8640000000000000000001n, -8640000000000000000001n, 1n << 128n]) {
			let threw = false;
			try {
				Temporal.Instant.fromEpochNanoseconds(bad);
			} catch (e) {
				threw = e instanceof RangeError;
			}
			if (!threw) {
				throw new Error("expected RangeError for " + bad);
			}
		}
		"ok";
	`))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ScriptEvaluation()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(v.String()); got != "ok" {
		t.Fatalf("got %q, want ok", got)
	}
}
