// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package ekuma_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hajimehoshi/ekuma"
	"github.com/hajimehoshi/ekuma/internal/limits"
)

// run runs src in vm and returns the result as a string.
func run(t *testing.T, vm *ekuma.VM, src string) string {
	t.Helper()
	v, err := runScript(t.Context(), vm, "host", src)
	if err != nil {
		t.Fatalf("runScript: %v", err)
	}
	return toString(t, vm, v)
}

func TestRandomSource(t *testing.T) {
	var vm ekuma.VM
	vm.SetRandomSource(rand.NewPCG(1, 2))
	r := rand.New(rand.NewPCG(1, 2))
	for i := range 3 {
		got, err := strconv.ParseFloat(run(t, &vm, `Math.random()`), 64)
		if err != nil {
			t.Fatal(err)
		}
		if want := r.Float64(); got != want {
			t.Errorf("call %d: got %v, want %v", i, got, want)
		}
	}
}

// constSource is a [rand.Source] that returns its value.
type constSource uint64

func (s constSource) Uint64() uint64 {
	return uint64(s)
}

func TestRandomSourceBounds(t *testing.T) {
	var vm ekuma.VM
	for _, tc := range []struct {
		src  constSource
		want float64
	}{
		{
			src:  0,
			want: 0,
		},
		{
			src:  math.MaxUint64,
			want: 1 - 0x1p-53,
		},
	} {
		vm.SetRandomSource(tc.src)
		got, err := strconv.ParseFloat(run(t, &vm, `Math.random()`), 64)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("source %#x: got %v, want %v", uint64(tc.src), got, tc.want)
		}
	}
}

func TestRandomSourceNil(t *testing.T) {
	var vm ekuma.VM
	vm.SetRandomSource(constSource(0))
	vm.SetRandomSource(nil)
	// Two zeros in a row from a random source are practically impossible.
	if got := run(t, &vm, `var a = Math.random(), b = Math.random(); 0 <= a && a < 1 && 0 <= b && b < 1 && (a !== 0 || b !== 0)`); got != "true" {
		t.Errorf("got %s, want true", got)
	}
}

func TestTimeZone(t *testing.T) {
	var vm ekuma.VM
	vm.SetTimeZone(time.FixedZone("", 5*3600))
	if got, want := run(t, &vm, `new Date().getTimezoneOffset()`), "-300"; got != want {
		t.Errorf("fixed zone: got %q, want %q", got, want)
	}
	vm.SetTimeZone(nil)
	_, off := time.Now().Zone()
	if got, want := run(t, &vm, `new Date().getTimezoneOffset()`), strconv.Itoa(-off/60); got != want {
		t.Errorf("nil: got %q, want %q", got, want)
	}
}

func TestTimeZoneNameRoundTrip(t *testing.T) {
	for _, name := range []string{"a)b\xff", "a)b\xff\xff\xff\xff"} {
		var vm ekuma.VM
		vm.SetTimeZone(time.FixedZone(name, 0))
		if got := run(t, &vm, `Date.parse(new Date(0).toString())`); got != "0" {
			t.Errorf("zone %q: Date.parse returned %s, want 0", name, got)
		}
	}
}

func TestTimeZoneOffsetBounds(t *testing.T) {
	check := func(t *testing.T, loc *time.Location, wantDate, wantID string) {
		t.Helper()
		var vm ekuma.VM
		vm.SetClock(func() time.Time { return time.Unix(45000, 0) })
		vm.SetTimeZone(loc)
		got := run(t, &vm, `
			const d = new Date(1970, 0, 1, 12, 30);
			[d.getTime(), d.getTimezoneOffset(), d.toString().slice(25)].join()
		`)
		if got != wantDate {
			t.Errorf("%s: got %q, want %q", loc, got, wantDate)
		}
		for _, src := range []string{
			`Temporal.Now.timeZoneId()`,
			`Temporal.ZonedDateTime.from(Temporal.Now.zonedDateTimeISO().toString()).timeZoneId`,
			`new Intl.DateTimeFormat("en").resolvedOptions().timeZone`,
			`new Intl.DateTimeFormat("en", {timeZone: Temporal.Now.timeZoneId()}).resolvedOptions().timeZone`,
		} {
			if got := run(t, &vm, src); got != wantID {
				t.Errorf("%s: %s = %q, want %q", loc, src, got, wantID)
			}
		}
	}

	checkOffset := func(offset int32, wantDate, wantID string) {
		t.Run(strconv.Itoa(int(offset)), func(t *testing.T) {
			check(t, time.FixedZone("CUSTOM", int(offset)), wantDate, wantID)
			// Both transitions fall inside the search window for 12:30 local time.
			loc := namedDaylightSavingZone(t, "CustomZone", zoneType{
				offset: offset,
				abbr:   "CUSTOM",
			}, zoneType{
				offset: offset + 3600,
				abbr:   "DST",
			}, 0, 3600)
			check(t, loc, wantDate, wantID)
		})
	}
	check(t, time.FixedZone("+02:00", -5*3600-30), "63000000,300,GMT-0500", "-05:00")
	check(t, time.FixedZone("-00:00", 0), "45000000,0,GMT+0000", "UTC")
	checkOffset(86399, "-41340000,-1439,GMT+2359 (CUSTOM)", "+23:59")
	checkOffset(-86399, "131340000,1439,GMT-2359 (CUSTOM)", "-23:59")

	const utc = "45000000,0,GMT+0000 (UTC)"
	check(t, time.FixedZone("+02:00", 86400), utc, "UTC")
	for _, off := range []int32{86400, -86400, 90000, -90000} {
		checkOffset(off, utc, "UTC")
	}
	if strconv.IntSize == 64 {
		off := int64(-(1 << 54))
		check(t, time.FixedZone("CUSTOM", int(off)), utc, "UTC")
	}
	for _, off := range []int{30, -30} {
		check(t, time.FixedZone("CUSTOM", off), "45000000,0,GMT+0000 (CUSTOM)", "UTC")
	}
}

func TestDateTimeZoneAfterArgumentConversion(t *testing.T) {
	var vm ekuma.VM
	changeTimeZone := vm.FuncOf("changeTimeZone", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		vm.SetTimeZone(time.FixedZone("", 3600))
		return nil, nil
	})
	if err := vm.Global().Set(t.Context(), "changeTimeZone", changeTimeZone); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{
		`new Date({ valueOf() { changeTimeZone(); return 1970; } }, 0, 1).getTime()`,
		`new Date({ valueOf() { changeTimeZone(); return "1970-01-01T00:00:00"; } }).getTime()`,
	} {
		vm.SetTimeZone(time.UTC)
		if got, want := run(t, &vm, src), "-3600000"; got != want {
			t.Errorf("%s: got %s, want %s", src, got, want)
		}
	}
}

func TestNamedTimeZoneOffsetBounds(t *testing.T) {
	check := func(t *testing.T, loc *time.Location, wantID string) {
		t.Helper()
		var vm ekuma.VM
		vm.SetClock(func() time.Time { return time.Unix(3600, 0) })
		vm.SetTimeZone(loc)
		got := run(t, &vm, `
			const z = Temporal.Now.zonedDateTimeISO();
			[new Date().getTimezoneOffset(), new Date(1970, 0, 1, 1).getTime(),
				z.timeZoneId, z.offset, new Intl.DateTimeFormat("en-GB", {timeStyle: "short"}).format()].join()
		`)
		if want := "0,3600000," + wantID + ",+00:00,01:00"; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	offsets := []int64{86370, -86370, 86400, -90000}
	if strconv.IntSize == 64 {
		offsets = append(offsets, -(1 << 54))
	}
	for _, off := range offsets {
		t.Run(strconv.FormatInt(off, 10), func(t *testing.T) {
			check(t, time.FixedZone("Europe/Berlin", int(off)), "UTC")
		})
	}
	t.Run("transition", func(t *testing.T) {
		check(t, offsetLocation(t, []int64{1800}, -75, 86400), "Europe/Berlin")
	})
}

func TestTimeZoneName(t *testing.T) {
	if _, err := time.LoadLocation("Europe/Berlin"); err != nil {
		t.Skipf("no time zone database: %v", err)
	}
	var vm ekuma.VM
	vm.SetTimeZone(time.FixedZone("Europe/Berlin", 3*3600))
	vm.SetClock(func() time.Time {
		return time.Unix(0, 0)
	})
	got := run(t, &vm, `
		const date = new Date(0);
		const options = {timeStyle: "short"};
		const fmt = new Intl.DateTimeFormat("en-GB", options);
		const id = Temporal.Now.timeZoneId();
		[id, date.getTimezoneOffset(), Temporal.Now.zonedDateTimeISO().offset,
			fmt.resolvedOptions().timeZone, fmt.format(date), date.toLocaleTimeString("en-GB"),
			new Intl.DateTimeFormat("en-GB", {...options, timeZone: id}).format(date),
			Temporal.ZonedDateTime.from("1970-01-01T00:00Z[Europe/Berlin]").offset].join()
	`)
	if want := "Europe/Berlin,-180,+03:00,Europe/Berlin,03:00,03:00:00,01:00,+01:00"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLocalTimeZoneRules(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("the JavaScript host supplies the local time zone")
	}
	original := time.Local
	t.Cleanup(func() { time.Local = original })
	var vm ekuma.VM
	vm.SetClock(func() time.Time {
		return time.Unix(0, 0)
	})
	time.Local = time.FixedZone("Asia/Tokyo", 9*3600)
	run(t, &vm, `new Date(0).toLocaleTimeString("en-GB")`)

	// The replacement has the same identifier and its own transition data.
	time.Local = namedDaylightSavingZone(t, "Asia/Tokyo", zoneType{
		offset: 90,
		abbr:   "STD",
	}, zoneType{
		offset: 3690,
		abbr:   "DST",
	}, 3600, 7200)
	got := run(t, &vm, `
		const now = Temporal.Now.zonedDateTimeISO();
		[new Date(0).getTimezoneOffset(), new Date(0).toLocaleTimeString("en-GB"),
			new Intl.DateTimeFormat().resolvedOptions().timeZone, now.timeZoneId, now.offset,
			now.getTimeZoneTransition("next")?.epochMilliseconds].join()
	`)
	if want := "-1.5,00:01:30,Asia/Tokyo,Asia/Tokyo,+00:01:30,3600000"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLocalTimeZoneWithoutIdentifier(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("the JavaScript host supplies the local time zone")
	}
	original := time.Local
	t.Cleanup(func() { time.Local = original })
	time.Local = time.FixedZone("Office", 90)
	var vm ekuma.VM
	got := run(t, &vm, `[new Date(0).getTimezoneOffset(), Temporal.Now.timeZoneId(),
		new Date(0).toLocaleTimeString("en-GB")].join()`)
	if want := "-1,+00:01,00:01:00"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestTimeZoneLocalMeanTime checks that Date keeps the seconds of an offset of local mean time
// in a named zone, as Temporal does, and whole minutes in a zone without an identifier, whose
// identifier Temporal takes from the offset in minutes.
func TestTimeZoneLocalMeanTime(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("no time zone database: %v", err)
	}
	const src = `var ms = Date.UTC(1800, 0, 1);
		[new Date(ms).getTimezoneOffset(), new Date(1800, 0, 1) - ms, new Date(ms).toString().slice(25, 33),
			Temporal.Instant.fromEpochMilliseconds(ms).toZonedDateTimeISO(Temporal.Now.timeZoneId()).offset].join()`
	for _, tc := range []struct {
		loc  *time.Location
		want string
	}{
		{
			loc:  loc,
			want: "296.03333333333336,17762000,GMT-0456,-04:56:02",
		},
		{
			loc:  time.FixedZone("CUSTOM", -(4*3600 + 56*60 + 2)),
			want: "296,17760000,GMT-0456,-04:56",
		},
	} {
		var vm ekuma.VM
		vm.SetTimeZone(tc.loc)
		if got := run(t, &vm, src); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.loc, got, tc.want)
		}
	}
}

// TestClock checks that Date and Temporal read the current time from the clock, the time
// value rounded down, and both clamped to the range of Date.
func TestClock(t *testing.T) {
	var vm ekuma.VM
	for _, tc := range []struct {
		now  time.Time
		want string
	}{
		{
			now:  time.Unix(0, -1),
			want: "-1 -1",
		},
		{
			now:  time.Unix(1e13, 0),
			want: "8640000000000000 8640000000000000000000",
		},
		{
			now:  time.Unix(-1e13, 0),
			want: "-8640000000000000 -8640000000000000000000",
		},
	} {
		vm.SetClock(func() time.Time {
			return tc.now
		})
		if got := run(t, &vm, `Date.now() + " " + Temporal.Now.instant().epochNanoseconds`); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.now, got, tc.want)
		}
	}
}

func TestClockNil(t *testing.T) {
	var vm ekuma.VM
	vm.SetClock(func() time.Time {
		return time.Unix(0, 0)
	})
	vm.SetClock(nil)
	before := time.Now().UnixMilli()
	got, err := strconv.ParseFloat(run(t, &vm, `Date.now()`), 64)
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now().UnixMilli()
	if got < float64(before) || got > float64(after) {
		t.Errorf("got %v, want a time in [%d, %d]", got, before, after)
	}
}

// TestClockSystemTimeZone checks that a system time zone without an identifier becomes the
// offset time zone of its offset at the time of the clock.
func TestClockSystemTimeZone(t *testing.T) {
	var vm ekuma.VM
	vm.SetTimeZone(namedDaylightSavingZone(t, "-03:00", zoneType{offset: 1 * 3600, abbr: "CET"}, zoneType{offset: 2 * 3600, abbr: "CEST"},
		1616893200, // 2021-03-28T01:00:00Z
		1635642000, // 2021-10-31T01:00:00Z
	))
	for _, tc := range []struct {
		now  time.Time
		want string
	}{
		{
			now:  time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC),
			want: "-60,+01:00,+01:00,1:00:00 AM",
		},
		{
			now:  time.Date(2021, 7, 1, 0, 0, 0, 0, time.UTC),
			want: "-120,+02:00,+02:00,2:00:00 AM",
		},
	} {
		vm.SetClock(func() time.Time {
			return tc.now
		})
		got := run(t, &vm, `
			[new Date().getTimezoneOffset(), Temporal.Now.timeZoneId(),
				new Intl.DateTimeFormat("en").resolvedOptions().timeZone,
				new Date(0).toLocaleTimeString("en-US")].join()
		`)
		if got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.now, got, tc.want)
		}
	}
}

func TestExplicitTimeZoneDoesNotReadClock(t *testing.T) {
	var vm ekuma.VM
	vm.SetTimeZone(time.FixedZone("", 3600))
	var reads int
	vm.SetClock(func() time.Time {
		reads++
		return time.Unix(0, 0)
	})
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{
			name: "Intl.DateTimeFormat",
			src:  `new Intl.DateTimeFormat("en", {timeZone: "UTC"}).resolvedOptions().timeZone`,
			want: "UTC",
		},
		{
			name: "Temporal.ZonedDateTime",
			src:  `new Temporal.ZonedDateTime(0n, "Europe/Berlin").timeZoneId`,
			want: "Europe/Berlin",
		},
		{
			name: "Temporal.Instant.prototype.toZonedDateTimeISO",
			src:  `new Temporal.Instant(0n).toZonedDateTimeISO("Europe/Berlin").timeZoneId`,
			want: "Europe/Berlin",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads = 0
			if got := run(t, &vm, tc.src); got != tc.want {
				t.Errorf("time zone: got %q, want %q", got, tc.want)
			}
			if reads != 0 {
				t.Errorf("clock reads: got %d, want 0", reads)
			}
		})
	}
}

// TestClockReads checks that Temporal.Now reads the clock once when the system time zone has
// an identifier.
func TestClockReads(t *testing.T) {
	var vm ekuma.VM
	vm.SetTimeZone(time.UTC)
	var reads int
	vm.SetClock(func() time.Time {
		reads++
		return time.Unix(0, 0)
	})
	run(t, &vm, `void Temporal.Now.plainDateTimeISO()`)
	if reads != 1 {
		t.Errorf("reads: got %d, want 1", reads)
	}
}

// TestClockAtomicsWait checks that a synchronous wait lasts until the clock passes its
// timeout, however long the real time it takes.
func TestClockAtomicsWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var ms atomic.Int64
		var vm ekuma.VM
		vm.SetCanBlock(true)
		vm.SetClock(func() time.Time {
			return time.UnixMilli(ms.Load())
		})
		start := time.Now()
		go func() {
			time.Sleep(time.Second)
			ms.Store(10)
		}()
		if got, want := run(t, &vm, `Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 10)`), "timed-out"; got != want {
			t.Errorf("Atomics.wait: got %q, want %q", got, want)
		}
		if d := time.Since(start); d < time.Second {
			t.Errorf("Atomics.wait returned after %v, before the clock reached its timeout", d)
		}
	})
}

// TestClockAtomicsWaitAsync checks that the timeout of an asynchronous wait ends when the
// clock passes it, both when the jobs run and in [ekuma.VM.AwaitJobs].
func TestClockAtomicsWaitAsync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var ms atomic.Int64
		var vm ekuma.VM
		vm.SetClock(func() time.Time {
			return time.UnixMilli(ms.Load())
		})
		run(t, &vm, `
			var log = [];
			Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 10).value.then(r => log.push(r));
		`)
		// The real time passes the timeout, and the clock does not.
		time.Sleep(time.Second)
		if got, want := run(t, &vm, `log.join()`), ""; got != want {
			t.Errorf("log before the clock reached the timeout: got %q, want %q", got, want)
		}
		start := time.Now()
		go func() {
			time.Sleep(time.Second)
			ms.Store(10)
		}()
		if ok, err := vm.AwaitJobs(t.Context()); err != nil || !ok {
			t.Errorf("AwaitJobs: got %t, %v, want true, nil", ok, err)
		}
		if d := time.Since(start); d < time.Second {
			t.Errorf("AwaitJobs returned after %v, before the clock reached the timeout", d)
		}
		if got, want := run(t, &vm, `log.join()`), "timed-out"; got != want {
			t.Errorf("log: got %q, want %q", got, want)
		}
	})
}

// TestClockAtomicsWaitAsyncLongFiniteTimeout checks that finite asynchronous timeouts longer
// than one Go time.Duration remain finite, respect ordering, and do not expire early at the
// maximum VM clock time.
func TestClockAtomicsWaitAsyncLongFiniteTimeout(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start

	var vm ekuma.VM
	vm.SetClock(func() time.Time {
		return now
	})

	run(t, &vm, `
		var ia = new Int32Array(new SharedArrayBuffer(4));
		var results = { long: "", short: "", beyondReachable: "", beyondMaxSpan: "", inf: "" };
		Atomics.waitAsync(ia, 0, 0, 1e13).value.then(r => { results.long = r; });
		Atomics.waitAsync(ia, 0, 0, 1e12).value.then(r => { results.short = r; });
		Atomics.waitAsync(ia, 0, 0, 1e16).value.then(r => { results.beyondReachable = r; });
		Atomics.waitAsync(ia, 0, 0, 1e20).value.then(r => { results.beyondMaxSpan = r; });
		Atomics.waitAsync(ia, 0, 0, Infinity).value.then(r => { results.inf = r; });
	`)

	// After 100 years: 1e12 ms (~31.7 years) expired; 1e13 ms (~316.9 years) is still pending.
	now = start.AddDate(100, 0, 0)
	if ok, err := vm.AwaitJobs(t.Context()); err != nil || !ok {
		t.Errorf("AwaitJobs after 100 years: got %t, %v, want true, nil", ok, err)
	}
	if got, want := run(t, &vm, `[results.short, results.long, results.beyondReachable, results.beyondMaxSpan, results.inf].join(",")`), "timed-out,,,,"; got != want {
		t.Errorf("after 100 years: got %q, want %q", got, want)
	}

	// After 500 years: both 1e12 ms and 1e13 ms have expired.
	now = start.AddDate(500, 0, 0)
	if ok, err := vm.AwaitJobs(t.Context()); err != nil || !ok {
		t.Errorf("AwaitJobs after 500 years: got %t, %v, want true, nil", ok, err)
	}
	if got, want := run(t, &vm, `[results.short, results.long, results.beyondReachable, results.beyondMaxSpan, results.inf].join(",")`), "timed-out,timed-out,,,"; got != want {
		t.Errorf("after 500 years: got %q, want %q", got, want)
	}

	// At (and clamped from beyond) the maximum supported VM clock: deadlines beyond it must not expire early.
	now = time.Unix(9e12, 0)
	run(t, &vm, ``)
	if got, want := run(t, &vm, `[results.beyondReachable, results.beyondMaxSpan, results.inf].join(",")`), ",,"; got != want {
		t.Errorf("at max VM clock: got %q, want %q", got, want)
	}
	if got, want := run(t, &vm, `ia.length`), "1"; got != want {
		t.Errorf("ia.length = %q, want %q", got, want)
	}
}

// TestClockBackwardAwaitJobs checks that a clock that moves backward between waking
// and expiring waiters does not make [ekuma.VM.AwaitJobs] return true without running
// a job.
func TestClockBackwardAwaitJobs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int64
		var stepBack atomic.Bool
		var vm ekuma.VM
		vm.SetClock(func() time.Time {
			if !stepBack.Load() {
				return time.UnixMilli(0)
			}
			// Call 1 (awaitWake) passes the 10ms deadline, call 2 (expireWaiters) steps
			// backward before it, and later calls stay past it.
			if calls.Add(1) == 2 {
				return time.UnixMilli(5)
			}
			return time.UnixMilli(20)
		})
		run(t, &vm, `
			var log = [];
			Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 10).value.then(r => log.push(r));
		`)
		stepBack.Store(true)
		if ok, err := vm.AwaitJobs(t.Context()); err != nil || !ok {
			t.Errorf("AwaitJobs: got %t, %v, want true, nil", ok, err)
		}
		if got, want := run(t, &vm, `log.join()`), "timed-out"; got != want {
			t.Errorf("log after AwaitJobs: got %q, want %q", got, want)
		}
	})
}

func TestAwaitJobsClockInterrupt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var vm ekuma.VM
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var trigger atomic.Bool
		var fired atomic.Bool
		vm.SetClock(func() time.Time {
			if trigger.Load() && fired.CompareAndSwap(false, true) {
				cancel()
			}
			return time.UnixMilli(0)
		})
		run(t, &vm, `
			Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 1000);
		`)

		trigger.Store(true)
		start := time.Now()
		ok, err := vm.AwaitJobs(ctx)
		if ok || !errors.Is(err, context.Canceled) {
			t.Errorf("AwaitJobs: got %t, %v, want false, %v", ok, err, context.Canceled)
		}
		if d := time.Since(start); d >= 100*time.Millisecond {
			t.Errorf("AwaitJobs waited %v after interrupt", d)
		}
		checkUnusable(t, func() { vm.Global() })
	})
}

func TestEvalSyntaxErrorDoesNotSwallowCanceledContext(t *testing.T) {
	var vm ekuma.VM
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	cancelFn := vm.FuncOf("cancelNow", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		cancel()
		return nil, nil
	})
	if err := vm.Global().Set(t.Context(), "cancelNow", cancelFn); err != nil {
		t.Fatal(err)
	}
	_, err := runScript(ctx, &vm, "eval-cancel", `
		cancelNow();
		try {
			eval("function(");
		} catch (e) {
			"swallowed";
		}
	`)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("eval with canceled context: got err=%v, want %v", err, context.Canceled)
	}
}

func TestHostStringAndNewErrorPolling(t *testing.T) {
	largeInvalid := strings.Repeat("a\xff", 256<<10)

	t.Run("Func returning large string polls", func(t *testing.T) {
		var vm ekuma.VM
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		fn := vm.FuncOf("retBig", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			cancel()
			return largeInvalid, nil
		})
		if err := vm.Global().Set(t.Context(), "retBig", fn); err != nil {
			t.Fatal(err)
		}
		_, err := runScript(ctx, &vm, "host-string-poll", `try { retBig(); } catch (e) { "caught"; }`)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("retBig with canceled context: got err=%v, want %v", err, context.Canceled)
		}
	})

	t.Run("Func returning large error polls", func(t *testing.T) {
		var vm ekuma.VM
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		bigErr := errors.New(largeInvalid)
		fn := vm.FuncOf("errBig", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			cancel()
			return nil, bigErr
		})
		if err := vm.Global().Set(t.Context(), "errBig", fn); err != nil {
			t.Fatal(err)
		}
		_, err := runScript(ctx, &vm, "new-error-poll", `try { errBig(); } catch (e) { "caught"; }`)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("errBig with canceled context: got err=%v, want %v", err, context.Canceled)
		}
	})

	t.Run("ValueOf outside execution does not poll", func(t *testing.T) {
		var vm ekuma.VM
		v := vm.ValueOf(largeInvalid)
		if got := v.String(); len(got) == 0 {
			t.Errorf("ValueOf returned empty string")
		}
	})
}

func TestIntlLargeInputPolling(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "Segmenter large single word",
			src: `
				const s = "a".repeat(256 << 10);
				const seg = new Intl.Segmenter("en", { granularity: "word" });
				cancelNow();
				seg.segment(s).containing(0);
			`,
		},
		{
			name: "DisplayNames large uppercase calendar",
			src: `
				const s = "A" + "a".repeat(256 << 10);
				const dn = new Intl.DisplayNames("en", { type: "calendar" });
				cancelNow();
				try { dn.of(s); } catch (e) {}
			`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			cancelFn := vm.FuncOf("cancelNow", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				cancel()
				return nil, nil
			})
			if err := vm.Global().Set(t.Context(), "cancelNow", cancelFn); err != nil {
				t.Fatal(err)
			}
			_, err := runScript(ctx, &vm, tc.name, tc.src)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("%s: got err=%v, want %v", tc.name, err, context.Canceled)
			}
		})
	}
}

func TestFinalizationRegistryDetachedRealmSuppressed(t *testing.T) {
	var vm ekuma.VM
	detached := vm.NewRealm()
	ekuma.InstallGlobalProxy(detached, ekuma.Undefined(), nil, false)
	live := vm.NewRealm()

	var detachedCalls, liveCalls, crossLiveCalls atomic.Int32
	var crossLiveEntered atomic.Bool
	onDetached := vm.FuncOf("onDetached", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		detachedCalls.Add(1)
		return nil, nil
	})
	onLive := vm.FuncOf("onLive", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		liveCalls.Add(1)
		return nil, nil
	})
	onCrossLive := live.FuncOf("onCrossLive", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		crossLiveEntered.Store(ekuma.IsEnteredRealm(live))
		crossLiveCalls.Add(1)
		return nil, nil
	})
	if err := detached.Global().Set(t.Context(), "onDetached", onDetached); err != nil {
		t.Fatal(err)
	}
	if err := live.Global().Set(t.Context(), "onCrossLive", onCrossLive); err != nil {
		t.Fatal(err)
	}
	if err := vm.Global().Set(t.Context(), "onLive", onLive); err != nil {
		t.Fatal(err)
	}

	sDetachedCb, err := detached.ParseScript(t.Context(), "detached", `
		globalThis.reg = new FinalizationRegistry(() => onDetached());
		reg.register({}, 1);
		() => onDetached();
	`)
	if err != nil {
		t.Fatal(err)
	}
	detachedCb, err := sDetachedCb.Evaluate(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	sLiveCb, err := live.ParseScript(t.Context(), "liveCb", `() => onCrossLive()`)
	if err != nil {
		t.Fatal(err)
	}
	liveCb, err := sLiveCb.Evaluate(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if err := live.Global().Set(t.Context(), "detachedCb", detachedCb); err != nil {
		t.Fatal(err)
	}
	sLiveRegs, err := live.ParseScript(t.Context(), "liveRegs", `
		globalThis.regDirect = new FinalizationRegistry(detachedCb);
		regDirect.register({}, 1);
		globalThis.regBound = new FinalizationRegistry(detachedCb.bind(null));
		regBound.register({}, 2);
		globalThis.regProxy = new FinalizationRegistry(new Proxy(detachedCb, {}));
		regProxy.register({}, 3);
	`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sLiveRegs.Evaluate(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := detached.Global().Set(t.Context(), "liveCb", liveCb); err != nil {
		t.Fatal(err)
	}
	sDetachedRegLiveCb, err := detached.ParseScript(t.Context(), "detachedRegLiveCb", `
		globalThis.crossReg = new FinalizationRegistry(liveCb);
		crossReg.register({}, 1);
	`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sDetachedRegLiveCb.Evaluate(t.Context()); err != nil {
		t.Fatal(err)
	}

	ekuma.DetachGlobalProxy(detached)

	if _, err := runScript(t.Context(), &vm, "live", `
		globalThis.liveReg = new FinalizationRegistry(() => onLive());
		liveReg.register({}, 1);
	`); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(10 * time.Second)
	for liveCalls.Load() == 0 || crossLiveCalls.Load() == 0 {
		runtime.GC()
		if _, err := vm.AwaitJobs(t.Context()); err != nil {
			t.Fatalf("AwaitJobs: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("AwaitJobs: live cleanups never ran (live=%d, crossLive=%d)", liveCalls.Load(), crossLiveCalls.Load())
		}
		time.Sleep(time.Millisecond)
	}
	if got := detachedCalls.Load(); got != 0 {
		t.Errorf("detached realm FinalizationRegistry callback ran %d times, want 0", got)
	}
	if got := crossLiveCalls.Load(); got != 1 {
		t.Errorf("detached-registry live-callback ran %d times, want 1", got)
	}
	if !crossLiveEntered.Load() {
		t.Error("detached-registry live-callback did not enter live realm")
	}
	if ok, err := vm.AwaitJobs(t.Context()); ok || err != nil {
		t.Errorf("subsequent AwaitJobs = %t, %v, want false, nil", ok, err)
	}
	runtime.KeepAlive(detached)
	runtime.KeepAlive(live)
}

func TestAwaitJobsClockRecoveredPanicAborts(t *testing.T) {
	for _, tc := range []struct {
		name      string
		clockTime time.Time
	}{
		{
			name:      "before deadline",
			clockTime: time.UnixMilli(0),
		},
		{
			name:      "past deadline",
			clockTime: time.UnixMilli(20),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var vm ekuma.VM
				boomFn := vm.FuncOf("boom", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					panic("clock panic")
				})
				if err := vm.Global().Set(t.Context(), "boom", boomFn); err != nil {
					t.Fatal(err)
				}

				var trigger atomic.Bool
				var fired atomic.Bool
				vm.SetClock(func() time.Time {
					if trigger.Load() && fired.CompareAndSwap(false, true) {
						func() {
							defer func() {
								_ = recover()
							}()
							_, _ = runScript(t.Context(), &vm, "reenter", `
								Promise.resolve().then(() => log.push("microtask"));
								boom();
							`)
						}()
						return tc.clockTime
					}
					return time.UnixMilli(0)
				})
				run(t, &vm, `
					var log = [];
					Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 10).value.then(r => log.push(r));
				`)

				trigger.Store(true)
				start := time.Now()
				checkUnusable(t, func() { vm.AwaitJobs(t.Context()) })
				if d := time.Since(start); d >= 10*time.Millisecond {
					t.Errorf("AwaitJobs waited %v after recovered panic", d)
				}
			})
		})
	}
}

func TestShortStringOwnershipAndBigIntAllocs(t *testing.T) {
	var vm, otherVM ekuma.VM
	shortStr, err := runScript(t.Context(), &vm, "short", `"ab" + "cd"`)
	if err != nil {
		t.Fatal(err)
	}
	if got := shortStr.String(); got != "abcd" {
		t.Fatalf("got %q, want %q", got, "abcd")
	}

	// Passing a non-interned short string to ValueOf (acceptValue) must not allocate.
	var boxed any = shortStr
	if allocs := testing.AllocsPerRun(100, func() {
		_ = vm.ValueOf(boxed)
	}); allocs != 0 {
		t.Errorf("VM.ValueOf(shortStr) allocs = %v, want 0", allocs)
	}

	// Passing a short string from another VM must still panic with ownership error.
	func() {
		defer func() {
			r := recover()
			if r == nil {
				t.Fatal("VM.ValueOf with another VM's short string did not panic")
			}
			if _, ok := r.(string); !ok {
				t.Fatalf("panic = %v (%T), want a string", r, r)
			}
		}()
		otherVM.ValueOf(shortStr)
	}()

	// Value.vm on a non-interned short string resolves its owning VM.
	length, err := shortStr.Get(t.Context(), "length")
	if err != nil {
		t.Fatalf("shortStr.Get(length): %v", err)
	}
	if got := length.Int(); got != 4 {
		t.Fatalf("shortStr.length = %d, want 4", got)
	}

	// Inline int64 BigInt returns a fresh *big.Int without allocating a throwaway intermediate copy.
	zeroBI := vm.ValueOf(big.NewInt(0))
	if got := zeroBI.BigInt(); got.Sign() != 0 {
		t.Fatalf("0n.BigInt() = %v, want 0", got)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_ = zeroBI.BigInt()
	}); allocs > 1 {
		t.Errorf("Value.BigInt() on 0n allocs = %v, want <= 1", allocs)
	}

	bi42 := vm.ValueOf(big.NewInt(42))
	b1 := bi42.BigInt()
	if b1.Int64() != 42 {
		t.Fatalf("42n.BigInt() = %v, want 42", b1)
	}
	b1.SetInt64(99)
	if b2 := bi42.BigInt(); b2.Int64() != 42 {
		t.Fatalf("mutating returned *big.Int affected Value: got %v, want 42", b2)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_ = bi42.BigInt()
	}); allocs > 2 {
		t.Errorf("Value.BigInt() on 42n allocs = %v, want <= 2", allocs)
	}

	// Heap BigInt still returns an independent copy.
	huge := new(big.Int).Lsh(big.NewInt(1), 100)
	biHuge := vm.ValueOf(huge)
	gotHuge := biHuge.BigInt()
	if gotHuge.Cmp(huge) != 0 {
		t.Fatalf("huge.BigInt() = %v, want %v", gotHuge, huge)
	}
	gotHuge.Add(gotHuge, big.NewInt(1))
	if biHuge.BigInt().Cmp(huge) != 0 {
		t.Fatal("mutating returned heap *big.Int affected Value")
	}

	// Single-operand Value.Get, Value.Set, and PromiseResolver.Resolve with an uncancelable context
	// do not allocate.
	ctx := context.Background()
	obj, err := runScript(ctx, &vm, "obj", `({ x: 0 })`)
	if err != nil {
		t.Fatal(err)
	}
	var boxedNum any = 42
	if allocs := testing.AllocsPerRun(100, func() {
		if err := obj.Set(ctx, "x", boxedNum); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Errorf("Value.Set single operand allocs = %v, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if _, err := obj.Get(ctx, "x"); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Errorf("Value.Get allocs = %v, want 0", allocs)
	}
	_, resolver := vm.NewPromise()
	if err := resolver.Resolve(ctx, boxedNum); err != nil {
		t.Fatal(err)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if err := resolver.Resolve(ctx, boxedNum); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Errorf("PromiseResolver.Resolve single operand allocs = %v, want 0", allocs)
	}
}

func BenchmarkAcceptShortString(b *testing.B) {
	var vm ekuma.VM
	shortStr, err := runScript(b.Context(), &vm, "short", `"ab" + "cd"`)
	if err != nil {
		b.Fatal(err)
	}
	var boxed any = shortStr
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = vm.ValueOf(boxed)
	}
}

func BenchmarkValueBigInt64(b *testing.B) {
	var vm ekuma.VM
	v := vm.ValueOf(big.NewInt(42))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = v.BigInt()
	}
}

func BenchmarkSetDifferenceSmallInLarge(b *testing.B) {
	var vm ekuma.VM
	if _, err := runScript(b.Context(), &vm, "setup", `
		const small = new Set();
		for (let i = 0; i < 1000; i++) small.add(i);
		const large = new Set();
		for (let i = 0; i < 2000; i++) large.add(i);
		function run(n) {
			let sum = 0;
			for (let i = 0; i < n; i++) sum += small.difference(large).size;
			return sum;
		}
	`); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkSetAddNew(b *testing.B) {
	var vm ekuma.VM
	if _, err := runScript(b.Context(), &vm, "setup", `
		function run(n) {
			let sum = 0;
			for (let k = 0; k < n; k++) {
				const s = new Set();
				for (let i = 0; i < 1000; i++) s.add(i);
				sum += s.size;
			}
			return sum;
		}
	`); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	if _, err := runScript(b.Context(), &vm, "run", fmt.Sprintf("run(%d)", b.N)); err != nil {
		b.Fatal(err)
	}
}

func TestFuncOversizedBigInt(t *testing.T) {
	var vm ekuma.VM
	tooLarge := new(big.Int).Lsh(big.NewInt(1), 1<<30)

	// Standalone ValueOf still panics on oversized *big.Int, top-level or nested.
	for _, tc := range []struct {
		name string
		val  any
	}{
		{"direct", tooLarge},
		{"slice", []any{tooLarge}},
		{"map", map[string]any{"k": tooLarge}},
	} {
		if got := recoverHostPanic(func() { vm.ValueOf(tc.val) }); got == nil {
			t.Errorf("ValueOf(%s) with 2^30+1 bit BigInt did not panic", tc.name)
		}
	}

	sliceResult := []any{tooLarge}
	mapResult := map[string]any{"k": tooLarge}
	deepResult := map[string]any{"nested": []any{map[string]any{"big": tooLarge}}}
	for _, tc := range []struct {
		name   string
		result any
	}{
		{"direct", tooLarge},
		{"slice", sliceResult},
		{"map", mapResult},
		{"deep", deepResult},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := vm.Global().Set(t.Context(), "retHuge", vm.FuncOf("retHuge", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				return tc.result, nil
			})); err != nil {
				t.Fatal(err)
			}

			// Uncaught call returns *ekuma.ScriptError wrapping a RangeError rather than panicking.
			_, err := runScript(t.Context(), &vm, "uncaught", `retHuge()`)
			var se *ekuma.ScriptError
			if !errors.As(err, &se) {
				t.Fatalf("runScript error = %T (%v), want *ekuma.ScriptError", err, err)
			}
			rangeErrorCtor, err := vm.Global().Get(t.Context(), "RangeError")
			if err != nil {
				t.Fatalf("Global.Get(RangeError): %v", err)
			}
			if ok, err := se.Value.InstanceOf(t.Context(), rangeErrorCtor); err != nil || !ok {
				t.Errorf("ScriptError.Value instanceof RangeError = %v, %v, want true (err = %v)", ok, err, se)
			}

			// Catchable from JavaScript as a RangeError.
			got := run(t, &vm, `(() => {
				try {
					retHuge();
					return "no error";
				} catch (e) {
					return e instanceof RangeError;
				}
			})()`)
			if got != "true" {
				t.Errorf("caught instanceof RangeError = %q, want %q", got, "true")
			}
		})
	}

	// Ensure container cycle-tracking state was unwound cleanly after nested RangeErrors.
	okSlice := []any{1, map[string]any{"ok": big.NewInt(2)}}
	if err := vm.Global().Set(t.Context(), "retOK", vm.FuncOf("retOK", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		return okSlice, nil
	})); err != nil {
		t.Fatal(err)
	}
	if got := run(t, &vm, `const r = retOK(); r[0] + ":" + r[1].ok`); got != "1:2" {
		t.Errorf("after nested RangeError, retOK() = %q, want %q", got, "1:2")
	}
}

func TestTypedNilError(t *testing.T) {
	ctx := t.Context()

	t.Run("FuncScriptError", func(t *testing.T) {
		var vm ekuma.VM
		if err := vm.Global().Set(ctx, "fail", vm.FuncOf("fail", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			var se *ekuma.ScriptError
			return nil, se
		})); err != nil {
			t.Fatal(err)
		}
		_, err := runScript(ctx, &vm, "typednil.js", "fail()")
		var se *ekuma.ScriptError
		if !errors.As(err, &se) {
			t.Fatalf("got %T (%v), want *ekuma.ScriptError", err, err)
		}
		errorCtor, err := vm.Global().Get(ctx, "Error")
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := se.Value.InstanceOf(ctx, errorCtor); err != nil || !ok {
			t.Errorf("se.Value instanceof Error = %v, %v, want true, nil", ok, err)
		}
	})

	t.Run("LoaderScriptError", func(t *testing.T) {
		var vm ekuma.VM
		vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
			var se *ekuma.ScriptError
			return nil, se
		})
		m, err := vm.ParseModule(ctx, "a", "import 'b';")
		if err != nil {
			t.Fatal(err)
		}
		err = m.LoadRequestedModules(ctx)
		if _, ok := errors.AsType[*ekuma.ScriptError](err); !ok {
			t.Fatalf("got %T (%v), want *ekuma.ScriptError", err, err)
		}
	})

	t.Run("LoaderSyntaxError", func(t *testing.T) {
		var vm ekuma.VM
		vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
			var syn *ekuma.SyntaxError
			return nil, syn
		})
		m, err := vm.ParseModule(ctx, "a", "import 'b';")
		if err != nil {
			t.Fatal(err)
		}
		err = m.LoadRequestedModules(ctx)
		if _, ok := errors.AsType[*ekuma.ScriptError](err); !ok {
			t.Fatalf("got %T (%v), want *ekuma.ScriptError", err, err)
		}
	})

	t.Run("OtherErrors", func(t *testing.T) {
		var nilVE *ekuma.ValueError
		var nilIE *ekuma.InternalError
		emptyIE := &ekuma.InternalError{}
		if got := nilVE.Error(); got == "" {
			t.Error("(*ValueError)(nil).Error() is empty")
		}
		if got := nilIE.Error(); got == "" {
			t.Error("(*InternalError)(nil).Error() is empty")
		}
		if got := nilIE.Unwrap(); got != nil {
			t.Errorf("(*InternalError)(nil).Unwrap() = %v, want nil", got)
		}
		if got := emptyIE.Error(); got == "" {
			t.Error("(&InternalError{}).Error() is empty")
		}
		if got := emptyIE.Unwrap(); got != nil {
			t.Errorf("(&InternalError{}).Unwrap() = %v, want nil", got)
		}

		cases := []struct {
			name string
			err  error
		}{
			{
				name: "nil function",
				err:  funcError(nil),
			},
			{
				name: "nil ValueError",
				err:  nilVE,
			},
			{
				name: "nil InternalError",
				err:  nilIE,
			},
			{
				name: "empty InternalError",
				err:  emptyIE,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var vm ekuma.VM
				if err := vm.Global().Set(ctx, "fail", vm.FuncOf("fail", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					return nil, tc.err
				})); err != nil {
					t.Fatal(err)
				}
				_, err := runScript(ctx, &vm, "typednil.js", "fail()")
				var se *ekuma.ScriptError
				if !errors.As(err, &se) {
					t.Fatalf("Func: got %T (%v), want *ekuma.ScriptError", err, err)
				}
				errorCtor, err := vm.Global().Get(ctx, "Error")
				if err != nil {
					t.Fatal(err)
				}
				if ok, err := se.Value.InstanceOf(ctx, errorCtor); err != nil || !ok {
					t.Errorf("se.Value instanceof Error = %v, %v, want true, nil", ok, err)
				}

				vm.SetModuleLoader(func(context.Context, ekuma.ModuleRequest) (*ekuma.Module, error) {
					return nil, tc.err
				})
				m, err := vm.ParseModule(ctx, "a", "import 'b';")
				if err != nil {
					t.Fatal(err)
				}
				if err := m.LoadRequestedModules(ctx); !errors.As(err, &se) {
					t.Errorf("Loader: got %T (%v), want *ekuma.ScriptError", err, err)
				}
			})
		}
	})
}

func TestValueOfSubSliceCycles(t *testing.T) {
	ctx := t.Context()

	t.Run("AcyclicSiblingSubSlices", func(t *testing.T) {
		var vm ekuma.VM
		a := make([]any, 2)
		a[0] = a[1:2]
		a[1] = 42
		v := vm.ValueOf(a)
		if err := vm.Global().Set(ctx, "a", v); err != nil {
			t.Fatal(err)
		}
		if got := run(t, &vm, `JSON.stringify(a)`); got != `[[42],42]` {
			t.Errorf("ValueOf sibling sub-slice = %s, want [[42],42]", got)
		}
		if err := vm.Global().Set(ctx, "getA", vm.FuncOf("getA", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			return a, nil
		})); err != nil {
			t.Fatal(err)
		}
		if got := run(t, &vm, `JSON.stringify(getA())`); got != `[[42],42]` {
			t.Errorf("Func return sibling sub-slice = %s, want [[42],42]", got)
		}
	})

	makeDeepChain := func() []any {
		s := make([]any, limits.MaxValueDepth+1)
		for i := range limits.MaxValueDepth - 1 {
			s[i] = s[i+1:]
		}
		s[limits.MaxValueDepth-1] = s
		return s
	}
	makePrefixCycle := func() []any {
		s := make([]any, 2)
		s[0] = s[:1]
		return s
	}
	makeSuffixCycle := func() []any {
		s := make([]any, 4)
		s[0] = s[1:]
		s[1] = s
		return s
	}
	makeMapSubSliceCycle := func() []any {
		m := map[string]any{}
		s := []any{m, 1}
		m["s"] = s[:1]
		return s
	}

	for _, tc := range []struct {
		name  string
		build func() []any
	}{
		{
			name:  "prefix sub-slice",
			build: makePrefixCycle,
		},
		{
			name:  "suffix sub-slice",
			build: makeSuffixCycle,
		},
		{
			name:  "deep chain at maxValueDepth",
			build: makeDeepChain,
		},
		{
			name:  "map and sub-slice",
			build: makeMapSubSliceCycle,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vm ekuma.VM
			p := recoverHostPanic(func() { vm.ValueOf(tc.build()) })
			if s, ok := p.(string); !ok || !strings.Contains(s, "cyclic") {
				t.Errorf("ValueOf panic = %v, want cyclic value panic", p)
			}

			var vm2 ekuma.VM
			if err := vm2.Global().Set(ctx, "ret", vm2.FuncOf("ret", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				return tc.build(), nil
			})); err != nil {
				t.Fatal(err)
			}
			// Must panic (not throw a catchable JS RangeError) and poison the VM.
			p2 := recoverHostPanic(func() {
				_, _ = runScript(ctx, &vm2, "cycle.js", `try { ret(); } catch (e) { e.name; }`)
			})
			if s, ok := p2.(string); !ok || !strings.Contains(s, "cyclic") {
				t.Errorf("Func return panic = %v, want cyclic value panic", p2)
			}
			checkUnusable(t, func() { vm2.Global() })
		})
	}
}

func TestValueOfDepthLimit(t *testing.T) {
	const overLimit = 3001
	var deepSlice any = 1
	for range overLimit {
		deepSlice = []any{deepSlice}
	}
	var deepMap any = 1
	for range overLimit {
		deepMap = map[string]any{"a": deepMap}
	}

	var vm ekuma.VM
	for _, tc := range []struct {
		name string
		val  any
	}{
		{name: "slice", val: deepSlice},
		{name: "map", val: deepMap},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := recoverHostPanic(func() { vm.ValueOf(tc.val) }); got == nil {
				t.Errorf("ValueOf(%s) did not panic, want panic", tc.name)
			}

			if err := vm.Global().Set(t.Context(), "retDeep", vm.FuncOf("retDeep", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
				return tc.val, nil
			})); err != nil {
				t.Fatal(err)
			}
			_, err := runScript(t.Context(), &vm, "deep.js", "retDeep()")
			var se *ekuma.ScriptError
			if !errors.As(err, &se) {
				t.Fatalf("runScript error = %T (%v), want *ekuma.ScriptError", err, err)
			}
			rangeErrorCtor, err := vm.Global().Get(t.Context(), "RangeError")
			if err != nil {
				t.Fatal(err)
			}
			if ok, err := se.Value.InstanceOf(t.Context(), rangeErrorCtor); err != nil || !ok {
				t.Errorf("se.Value instanceof RangeError = %v, %v, want true, nil", ok, err)
			}
		})
	}

	// Ensure vm.valuePath was unwound cleanly after hitting the depth limit.
	okVal := vm.ValueOf([]any{map[string]any{"ok": 42}})
	if okVal.Type() != ekuma.TypeObject {
		t.Errorf("ValueOf after depth limit = %v, want object", okVal.Type())
	}
}

func TestHostData(t *testing.T) {
	ctx := t.Context()

	t.Run("LifecycleAndVisibility", func(t *testing.T) {
		var vm ekuma.VM
		obj, err := runScript(ctx, &vm, "hostdata", `Object.freeze({})`)
		if err != nil {
			t.Fatal(err)
		}
		if got := obj.HostData(); got != nil {
			t.Errorf("initial HostData = %v, want nil", got)
		}

		type state struct{ n int }
		s1 := &state{n: 1}
		s2 := &state{n: 2}

		obj.SetHostData(s1)
		if got := obj.HostData(); got != s1 {
			t.Errorf("HostData after first set = %v, want %v", got, s1)
		}

		// Host data must not appear as a JS property.
		if err := vm.Global().Set(ctx, "o", obj); err != nil {
			t.Fatal(err)
		}
		if got := run(t, &vm, `Reflect.ownKeys(o).length`); got != "0" {
			t.Errorf("Reflect.ownKeys(o).length = %s, want 0", got)
		}

		obj.SetHostData(s2)
		if got := obj.HostData(); got != s2 {
			t.Errorf("HostData after replace = %v, want %v", got, s2)
		}

		obj.SetHostData(nil)
		if got := obj.HostData(); got != nil {
			t.Errorf("HostData after clear = %v, want nil", got)
		}

		// Functions are also valid targets.
		fn := vm.FuncOf("f", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			return nil, nil
		})
		fn.SetHostData(s1)
		if got := fn.HostData(); got != s1 {
			t.Errorf("function HostData = %v, want %v", got, s1)
		}
	})

	t.Run("NonObjects", func(t *testing.T) {
		var vm ekuma.VM
		sym, err := runScript(ctx, &vm, "sym", `Symbol("s")`)
		if err != nil {
			t.Fatal(err)
		}
		cases := []struct {
			name string
			val  ekuma.Value
			typ  ekuma.Type
		}{
			{
				name: "undefined",
				val:  ekuma.Undefined(),
				typ:  ekuma.TypeUndefined,
			},
			{
				name: "null",
				val:  ekuma.Null(),
				typ:  ekuma.TypeNull,
			},
			{
				name: "boolean",
				val:  vm.ValueOf(true),
				typ:  ekuma.TypeBoolean,
			},
			{
				name: "number",
				val:  vm.ValueOf(42),
				typ:  ekuma.TypeNumber,
			},
			{
				name: "string",
				val:  vm.ValueOf("hello"),
				typ:  ekuma.TypeString,
			},
			{
				name: "symbol",
				val:  sym,
				typ:  ekuma.TypeSymbol,
			},
			{
				name: "bigint",
				val:  vm.ValueOf(big.NewInt(7)),
				typ:  ekuma.TypeBigInt,
			},
		}
		for _, tc := range cases {
			if got := tc.val.HostData(); got != nil {
				t.Errorf("%s.HostData() = %v, want nil", tc.name, got)
			}
			for _, data := range []any{"x", nil} {
				p := recoverHostPanic(func() {
					tc.val.SetHostData(data)
				})
				ve, ok := p.(*ekuma.ValueError)
				if !ok {
					t.Errorf("%s.SetHostData(%v) panic = %T (%v), want *ekuma.ValueError", tc.name, data, p, p)
					continue
				}
				if ve.Method != "Value.SetHostData" || ve.Type != tc.typ {
					t.Errorf("%s.SetHostData(%v) ValueError = {%q, %v}, want {%q, %v}", tc.name, data, ve.Method, ve.Type, "Value.SetHostData", tc.typ)
				}
			}
		}
	})

	t.Run("Coexistence", func(t *testing.T) {
		var vm ekuma.VM
		// Built-in objects with internal state (Date, TypedArray, Map).
		d, err := runScript(ctx, &vm, "date", `new Date(1234)`)
		if err != nil {
			t.Fatal(err)
		}
		d.SetHostData("date-data")
		if got := d.HostData(); got != "date-data" {
			t.Errorf("Date HostData = %v, want date-data", got)
		}
		if err := vm.Global().Set(ctx, "d", d); err != nil {
			t.Fatal(err)
		}
		if got := run(t, &vm, `d.getTime()`); got != "1234" {
			t.Errorf("d.getTime() = %s, want 1234", got)
		}

		ta, err := runScript(ctx, &vm, "ta", `new Uint8Array([10, 20, 30])`)
		if err != nil {
			t.Fatal(err)
		}
		ta.SetHostData("ta-data")
		if got := ta.HostData(); got != "ta-data" {
			t.Errorf("Uint8Array HostData = %v, want ta-data", got)
		}
		if err := vm.Global().Set(ctx, "ta", ta); err != nil {
			t.Fatal(err)
		}
		if got := run(t, &vm, `ta[1] = 99; ta[0] + ta[1] + ta[2]`); got != "139" {
			t.Errorf("Uint8Array sum = %s, want 139", got)
		}

		// WeakMap coexistence in both orders.
		if _, err := runScript(ctx, &vm, "wm", `var wm = new WeakMap(); var a = {}; var b = {}; wm.set(a, "wa");`); err != nil {
			t.Fatal(err)
		}
		a, err := vm.Global().Get(ctx, "a")
		if err != nil {
			t.Fatal(err)
		}
		b, err := vm.Global().Get(ctx, "b")
		if err != nil {
			t.Fatal(err)
		}
		a.SetHostData("ha")
		b.SetHostData("hb")
		if got := run(t, &vm, `wm.set(b, "wb"); wm.get(a) + "," + wm.get(b)`); got != "wa,wb" {
			t.Errorf("WeakMap gets = %q, want wa,wb", got)
		}
		if got := a.HostData(); got != "ha" {
			t.Errorf("a.HostData() = %v, want ha", got)
		}
		if got := b.HostData(); got != "hb" {
			t.Errorf("b.HostData() = %v, want hb", got)
		}

		// Constant array literal sharing a template tail must not leak host data across instances.
		if _, err := runScript(ctx, &vm, "arr", `function makeArr() { return [1, 2, 3]; } var arr1 = makeArr(); var arr2 = makeArr();`); err != nil {
			t.Fatal(err)
		}
		arr1, err := vm.Global().Get(ctx, "arr1")
		if err != nil {
			t.Fatal(err)
		}
		arr2, err := vm.Global().Get(ctx, "arr2")
		if err != nil {
			t.Fatal(err)
		}
		arr1.SetHostData("arr1-data")
		if got := arr1.HostData(); got != "arr1-data" {
			t.Errorf("arr1.HostData() = %v, want arr1-data", got)
		}
		if got := arr2.HostData(); got != nil {
			t.Errorf("arr2.HostData() = %v, want nil", got)
		}
	})

	t.Run("ProxyIsolation", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(ctx, &vm, "proxy", `
			var target = {};
			var trapCalls = 0;
			var handler = new Proxy({}, {
				get() {
					trapCalls++;
					throw new Error("trap called");
				}
			});
			var p = new Proxy(target, handler);
		`); err != nil {
			t.Fatal(err)
		}
		target, err := vm.Global().Get(ctx, "target")
		if err != nil {
			t.Fatal(err)
		}
		p, err := vm.Global().Get(ctx, "p")
		if err != nil {
			t.Fatal(err)
		}
		target.SetHostData("target-data")
		if got := p.HostData(); got != nil {
			t.Errorf("proxy.HostData() = %v, want nil", got)
		}
		p.SetHostData("proxy-data")
		if got := p.HostData(); got != "proxy-data" {
			t.Errorf("proxy.HostData() after set = %v, want proxy-data", got)
		}
		if got := target.HostData(); got != "target-data" {
			t.Errorf("target.HostData() = %v, want target-data", got)
		}
		if got := run(t, &vm, `trapCalls`); got != "0" {
			t.Errorf("trapCalls = %s, want 0", got)
		}
	})

	t.Run("HostBackedClass", func(t *testing.T) {
		var vm ekuma.VM
		type counter struct {
			n int
		}
		typeErrCtor, err := vm.Global().Get(ctx, "TypeError")
		if err != nil {
			t.Fatal(err)
		}
		newTypeError := func(ctx context.Context, msg string) error {
			e, err := typeErrCtor.New(ctx, msg)
			if err != nil {
				return err
			}
			return &ekuma.ScriptError{Value: e}
		}

		initFn := vm.FuncOf("initCounter", func(_ context.Context, this ekuma.Value, args []ekuma.Value) (any, error) {
			n := 0
			if len(args) > 0 && args[0].Type() == ekuma.TypeNumber {
				n = args[0].Int()
			}
			this.SetHostData(&counter{n: n})
			return nil, nil
		})
		incFn := vm.FuncOf("inc", func(ctx context.Context, this ekuma.Value, _ []ekuma.Value) (any, error) {
			c, ok := this.HostData().(*counter)
			if !ok {
				return nil, newTypeError(ctx, "incompatible receiver")
			}
			c.n++
			return c.n, nil
		})

		if err := vm.Global().Set(ctx, "__initCounter", initFn); err != nil {
			t.Fatal(err)
		}
		if err := vm.Global().Set(ctx, "__inc", incFn); err != nil {
			t.Fatal(err)
		}

		got := run(t, &vm, `
			class Counter {
				constructor(n) {
					__initCounter.call(this, n);
				}
				inc() {
					return __inc.call(this);
				}
			}
			class SubCounter extends Counter {
				incTwice() {
					this.inc();
					return this.inc();
				}
			}
			const c = new Counter(10);
			const s = new SubCounter(20);
			const results = [c.inc(), s.incTwice()];
			for (const bad of [null, undefined, 42, {}, new Proxy(c, {})]) {
				try {
					Counter.prototype.inc.call(bad);
					results.push("no-throw");
				} catch (e) {
					results.push(e instanceof TypeError ? "TypeError" : String(e));
				}
			}
			results.join(",");
		`)
		want := "11,22,TypeError,TypeError,TypeError,TypeError,TypeError"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

type funcRandSource func() uint64

func (f funcRandSource) Uint64() uint64 { return f() }

func TestClockAndRandomSourceInterruption(t *testing.T) {
	t.Run("RandomSourceCancelInLoopFreeScript", func(t *testing.T) {
		var vm ekuma.VM
		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)
		wantCause := errors.New("stop-random")
		vm.SetRandomSource(funcRandSource(func() uint64 {
			cancel(wantCause)
			return 1
		}))
		_, err := runScript(ctx, &vm, "rand.js", `
			globalThis.after = false;
			Math.random();
			globalThis.after = true;
		`)
		if !errors.Is(err, wantCause) {
			t.Errorf("err = %v, want %v", err, wantCause)
		}
		checkUnusable(t, func() { vm.Global() })
	})

	t.Run("ClockCancelInLoopFreeScript", func(t *testing.T) {
		var vm ekuma.VM
		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)
		wantCause := errors.New("stop-clock")
		vm.SetClock(func() time.Time {
			cancel(wantCause)
			return time.Unix(0, 0)
		})
		_, err := runScript(ctx, &vm, "clock.js", `
			globalThis.after = false;
			Date.now();
			globalThis.after = true;
		`)
		if !errors.Is(err, wantCause) {
			t.Errorf("err = %v, want %v", err, wantCause)
		}
		checkUnusable(t, func() { vm.Global() })
	})

}

func TestValueOfDAGCancellation(t *testing.T) {
	var vm ekuma.VM
	node := []any{1, 2}
	for range 35 {
		node = []any{node, node}
	}
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	wantCause := errors.New("cancel-dag")
	getDAG := vm.FuncOf("getDAG", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
		cancel(wantCause)
		return node, nil
	})
	if err := vm.Global().Set(t.Context(), "getDAG", getDAG); err != nil {
		t.Fatal(err)
	}
	_, err := runScript(ctx, &vm, "dag.js", `getDAG()`)
	if !errors.Is(err, wantCause) {
		t.Errorf("err = %v, want %v", err, wantCause)
	}
}

func TestRecoveredSourceFailureStopsScript(t *testing.T) {
	for _, expr := range []string{"Date.now()", "Math.random()"} {
		t.Run(expr, func(t *testing.T) {
			var vm ekuma.VM
			buf := make([]byte, 1)
			if err := vm.Global().Set(t.Context(), "buf", vm.NewArrayBuffer(buf)); err != nil {
				t.Fatal(err)
			}
			child, cancel := context.WithCancel(t.Context())
			cancel()
			if expr == "Date.now()" {
				boom := vm.FuncOf("boom", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
					panic("boom")
				})
				vm.SetClock(func() time.Time {
					recoverHostPanic(func() { boom.Invoke(t.Context()) })
					return time.Time{}
				})
			} else {
				vm.SetRandomSource(funcRandSource(func() uint64 {
					recoverHostPanic(func() { vm.Global().Get(child, "x") })
					return 1
				}))
			}
			src := "const bytes = new Uint8Array(buf); " + expr + "; bytes[0] = 1"
			checkUnusable(t, func() { runScript(t.Context(), &vm, "source", src) })
			if buf[0] != 0 {
				t.Error("script wrote to host memory after a recovered failure")
			}
		})
	}
}

func TestAwaitJobsAfterNestedInterruption(t *testing.T) {
	var vm ekuma.VM
	f := vm.FuncOf("recover", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
		child, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := vm.Global().Get(child, "x"); !errors.Is(err, context.Canceled) {
			t.Errorf("Get returned %v", err)
		}
		if ran, err := vm.AwaitJobs(ctx); ran || !errors.Is(err, context.Canceled) {
			t.Errorf("AwaitJobs = %v, %v", ran, err)
		}
		return nil, nil
	})
	if _, err := f.Invoke(t.Context()); !errors.Is(err, context.Canceled) {
		t.Errorf("Invoke = %v, want context.Canceled", err)
	}
}

func TestAtomicsNotifyOrdering(t *testing.T) {
	t.Run("cross-agent before same-agent", func(t *testing.T) {
		var vmA, vmB ekuma.VM
		sab, err := runScript(t.Context(), &vmA, "setup", `
			const sab = new SharedArrayBuffer(4);
			const ia = new Int32Array(sab);
			const log = [];
			Atomics.waitAsync(ia, 0, 0).value.then(v => log.push("w1:" + v));
			Atomics.waitAsync(ia, 0, 0).value.then(v => log.push("w2:" + v));
			sab
		`)
		if err != nil {
			t.Fatal(err)
		}
		if err := vmB.Global().Set(t.Context(), "sab", sab.SharedDataBlock()); err != nil {
			t.Fatal(err)
		}
		if got := run(t, &vmB, `Atomics.notify(new Int32Array(sab), 0, 1)`); got != "1" {
			t.Errorf("vmB notify = %s, want 1", got)
		}
		if got := run(t, &vmA, `Atomics.notify(ia, 0, 1)`); got != "1" {
			t.Errorf("vmA notify = %s, want 1", got)
		}
		if got := run(t, &vmA, `log.join(",")`); got != "w1:ok,w2:ok" {
			t.Errorf("resolution order = %q, want %q", got, "w1:ok,w2:ok")
		}
	})

	t.Run("multi-batch notify does not wake re-entered waiter", func(t *testing.T) {
		var syncVM, padVM, notifierVM ekuma.VM
		syncVM.SetCanBlock(true)
		sab, err := runScript(t.Context(), &syncVM, "setup", `
			const sab = new SharedArrayBuffer(4);
			const ia = new Int32Array(sab);
			sab
		`)
		if err != nil {
			t.Fatal(err)
		}
		for _, vm := range []*ekuma.VM{&padVM, &notifierVM} {
			if err := vm.Global().Set(t.Context(), "sab", sab.SharedDataBlock()); err != nil {
				t.Fatal(err)
			}
			run(t, vm, `const ia = new Int32Array(sab)`)
		}

		// Register syncVM as the very first waiter, wait until it is listed, then pad past poll.Interval.
		done := make(chan string, 1)
		block := sab.SharedDataBlock()
		go func() {
			res, err := runScript(t.Context(), &syncVM, "syncwait", `
				const first = Atomics.wait(ia, 0, 0, 60000);
				var second = "pending";
				Atomics.waitAsync(ia, 0, 0).value.then(v => { second = v; });
				first
			`)
			if err != nil {
				done <- "err:" + err.Error()
				return
			}
			done <- res.String()
		}()
		for ekuma.SharedDataBlockWaiterListLen(block) == 0 {
			runtime.Gosched()
		}

		// Exceed poll.Interval (65536) so NotifyWaiters loops across multiple batches.
		const padCount = 65536
		run(t, &padVM, fmt.Sprintf(`for (let i = 0; i < %d; i++) Atomics.waitAsync(ia, 0, 0);`, padCount))

		if got := run(t, &notifierVM, `Atomics.notify(ia, 0, Infinity)`); got != fmt.Sprintf("%d", padCount+1) {
			t.Errorf("notify count = %s, want %d", got, padCount+1)
		}
		if got := <-done; got != "ok" {
			t.Errorf("first sync wait = %q, want ok", got)
		}
		if got := run(t, &syncVM, `second`); got != "pending" {
			t.Errorf("re-entered wait = %q, want pending", got)
		}
	})
}

func TestHostNameLengthLimit(t *testing.T) {
	if testing.Short() || raceEnabled || runtime.GOARCH == "wasm" {
		t.Skip("allocates a string beyond the maximum length")
	}
	name := strings.Repeat("x", limits.MaxStringLength+1)
	var vm ekuma.VM
	if recoverHostPanic(func() {
		vm.FuncOf(name, func(context.Context, ekuma.Value, []ekuma.Value) (any, error) { return nil, nil })
	}) == nil {
		t.Error("FuncOf accepted an oversized name")
	}
	if recoverHostPanic(func() {
		vm.NewSyntheticModule("m", map[string]ekuma.Value{name: ekuma.Null()})
	}) == nil {
		t.Error("NewSyntheticModule accepted an oversized export")
	}
	vm.SetImportMeta(func(context.Context, *ekuma.Module) map[string]any {
		return map[string]any{name: nil}
	})
	m, err := vm.ParseModule(t.Context(), "meta", "import.meta")
	if err != nil {
		t.Fatal(err)
	}
	if recoverHostPanic(func() { m.Evaluate(t.Context()) }) == nil {
		t.Error("import.meta accepted an oversized key")
	}
}

func TestImportMetaElementLimit(t *testing.T) {
	if testing.Short() || raceEnabled || runtime.GOARCH == "wasm" {
		t.Skip("allocates a slice near the element limit")
	}
	var vm ekuma.VM
	vm.SetImportMeta(func(context.Context, *ekuma.Module) map[string]any {
		// The slice fits on its own, but the map and its entries also count.
		return map[string]any{"a": 1, "b": make([]any, (1<<24)-1)}
	})
	m, err := vm.ParseModule(t.Context(), "meta", "import.meta")
	if err != nil {
		t.Fatal(err)
	}
	if recoverHostPanic(func() { m.Evaluate(t.Context()) }) == nil {
		t.Error("import.meta exceeded the total element limit")
	}
}

func TestHostPropertyPolling(t *testing.T) {
	const n = 1 << 16
	t.Run("ImportMetaSort", func(t *testing.T) {
		var vm ekuma.VM
		props := make(map[string]any, n)
		for i := range n {
			// Sorting must be interruptible before converting any property.
			props[strconv.Itoa(i)] = struct{}{}
		}
		vm.SetImportMeta(func(context.Context, *ekuma.Module) map[string]any { return props })
		m, err := vm.ParseModule(t.Context(), "meta", "import.meta")
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Link(t.Context()); err != nil {
			t.Fatal(err)
		}
		ekuma.MeasureVMPoll(&vm, 2, func() {
			_, err = m.Evaluate(t.Context())
		})
		if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("Evaluate = %v, want interruption during key sorting", err)
		}
	})
	t.Run("Namespace", func(t *testing.T) {
		var vm ekuma.VM
		exports := make(map[string]ekuma.Value, n)
		for i := range n {
			exports[strconv.Itoa(i)] = ekuma.Null()
		}
		m := vm.NewSyntheticModule("exports", exports)
		if err := m.Link(t.Context()); err != nil {
			t.Fatal(err)
		}
		var err error
		ekuma.MeasureVMPoll(&vm, 3, func() {
			_, err = m.Namespace(t.Context())
		})
		if !errors.Is(err, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("Namespace = %v, want interruption while building the namespace", err)
		}
	})
}

func TestFunctionCallerAcrossHostReentrancy(t *testing.T) {
	setupProbe := func(t *testing.T, vm *ekuma.VM) ekuma.Value {
		t.Helper()
		probe, err := runScript(t.Context(), vm, "probe.js", `
			globalThis.leaked = "unset";
			function probe() {
				globalThis.leaked = probe.caller;
			}
			probe;
		`)
		if err != nil {
			t.Fatal(err)
		}
		return probe
	}

	checkLeakedNull := func(t *testing.T, vm *ekuma.VM) {
		t.Helper()
		leaked, err := vm.Global().Get(t.Context(), "leaked")
		if err != nil {
			t.Fatal(err)
		}
		if !leaked.IsNull() {
			t.Errorf("probe.caller = %v (%s), want null", leaked, leaked.Type())
		}
	}

	t.Run("ShadowRealmSetModuleLoader", func(t *testing.T) {
		var vm ekuma.VM
		probe := setupProbe(t, &vm)
		var loaderCalled bool
		vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
			loaderCalled = true
			if _, err := probe.Invoke(ctx); err != nil {
				return nil, err
			}
			return nil, errors.New("not found")
		})

		_, err := runScript(t.Context(), &vm, "shadow.js", `
			const sr = new ShadowRealm();
			sr.evaluate('(function secret() { import("trigger").catch(() => {}); })()');
		`)
		if err != nil {
			t.Fatal(err)
		}
		if !loaderCalled {
			t.Fatal("SetModuleLoader was not called")
		}
		checkLeakedNull(t, &vm)
	})

	t.Run("SetImportMeta", func(t *testing.T) {
		var vm ekuma.VM
		probe := setupProbe(t, &vm)
		var metaCalled bool
		vm.SetImportMeta(func(ctx context.Context, _ *ekuma.Module) map[string]any {
			metaCalled = true
			if _, err := probe.Invoke(ctx); err != nil {
				t.Errorf("probe.Invoke: %v", err)
			}
			return map[string]any{"url": "test:meta"}
		})
		m, err := vm.ParseModule(t.Context(), "meta.mjs", `
			function f() { return import.meta.url; }
			export const url = f();
		`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Evaluate(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !metaCalled {
			t.Fatal("SetImportMeta was not called")
		}
		checkLeakedNull(t, &vm)
	})

	t.Run("FuncOfAndSameEntryEval", func(t *testing.T) {
		var vm ekuma.VM
		probe := setupProbe(t, &vm)
		sameEntry, err := runScript(t.Context(), &vm, "same.js", `
			function inner() { return inner.caller; }
			function wrapper() { return eval("inner()") === wrapper; }
			wrapper;
		`)
		if err != nil {
			t.Fatal(err)
		}
		var sameEntryOK bool
		hostFn := vm.FuncOf("hostFn", func(ctx context.Context, _ ekuma.Value, _ []ekuma.Value) (any, error) {
			if _, err := probe.Invoke(ctx); err != nil {
				return nil, err
			}
			v, err := sameEntry.Invoke(ctx)
			if err != nil {
				return nil, err
			}
			sameEntryOK = v.Bool()
			return nil, nil
		})
		if err := vm.Global().Set(t.Context(), "hostFn", hostFn); err != nil {
			t.Fatal(err)
		}
		if _, err := runScript(t.Context(), &vm, "call.js", `(function outer() { hostFn(); })()`); err != nil {
			t.Fatal(err)
		}
		checkLeakedNull(t, &vm)
		if !sameEntryOK {
			t.Error("eval inside same host entry did not preserve caller")
		}
	})
}

func TestTypedArrayLengthConcurrentGrow(t *testing.T) {
	const maxElems = 4096

	var growerVM, readerVM ekuma.VM
	sabVal, err := runScript(t.Context(), &growerVM, "sab.js", fmt.Sprintf(`
		globalThis.sab = new SharedArrayBuffer(4, { maxByteLength: %d });
		sab;
	`, maxElems*4))
	if err != nil {
		t.Fatal(err)
	}
	if err := readerVM.Global().Set(t.Context(), "sab", sabVal.SharedDataBlock()); err != nil {
		t.Fatal(err)
	}
	// Warm up the inline cache for TypedArray.prototype.length on the length-tracking view.
	if _, err := runScript(t.Context(), &readerVM, "setup.js", `
		globalThis.ta = new Int32Array(sab);
		globalThis.readLen = function(a) { return a.length; };
		for (let i = 0; i < 64; i++) {
			readLen(ta);
		}
	`); err != nil {
		t.Fatal(err)
	}

	growErr := make(chan error, 1)
	go func() {
		_, err := runScript(t.Context(), &growerVM, "grow.js", fmt.Sprintf(`
			for (let n = 2; n <= %d; n++) {
				sab.grow(n * 4);
			}
		`, maxElems))
		growErr <- err
	}()

	res, err := runScript(t.Context(), &readerVM, "read.js", fmt.Sprintf(`
		let prev = readLen(ta);
		let ok = prev >= 1;
		while (prev < %d) {
			const cur = readLen(ta);
			if (cur < prev) {
				ok = false;
				break;
			}
			prev = cur;
		}
		ok && prev === %d;
	`, maxElems, maxElems))
	if err != nil {
		t.Fatalf("reader failed: %v", err)
	}
	if err := <-growErr; err != nil {
		t.Fatalf("grower failed: %v", err)
	}
	if !res.Bool() {
		t.Error("length observations were not monotonically non-decreasing up to maxElems")
	}
}

func TestArrayBufferSliceToImmutableReclaimsParent(t *testing.T) {
	waitCollected := func(t *testing.T, collected <-chan struct{}, desc string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			select {
			case <-collected:
				return
			default:
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: parent immutable ArrayBuffer backing slice was not collected", desc)
			}
			runtime.GC()
			time.Sleep(time.Millisecond)
		}
	}

	var vm ekuma.VM
	for _, tc := range []struct {
		name     string
		sliceJS  string
		wantText string
	}{
		{
			name: "DirectSmallSlice",
			sliceJS: `
				globalThis.small = parent.sliceToImmutable(100, 116);
				delete globalThis.parent;
			`,
			wantText: "true,16,42,99",
		},
		{
			name: "ChainedPrefixHalving",
			sliceJS: `{
				let b = parent;
				delete globalThis.parent;
				while (b.byteLength > 16) {
					b = b.sliceToImmutable(0, b.byteLength >> 1);
				}
				globalThis.small = b;
			}`,
			wantText: "true,16,11,22",
		},
		{
			name: "ChainedSuffixHalving",
			sliceJS: `{
				let b = parent;
				delete globalThis.parent;
				while (b.byteLength > 16) {
					b = b.sliceToImmutable(b.byteLength >> 1);
				}
				globalThis.small = b;
			}`,
			wantText: "true,16,33,44",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			collected := make(chan struct{})
			func() {
				parent, err := runScript(t.Context(), &vm, "parent.js", `(() => {
					const n = 2 * 1024 * 1024;
					const b = new ArrayBuffer(n);
					const u = new Uint8Array(b);
					u[0] = 11;
					u[15] = 22;
					u[100] = 42;
					u[115] = 99;
					u[n - 16] = 33;
					u[n - 1] = 44;
					return b.transferToImmutable();
				})()`)
				if err != nil {
					t.Fatal(err)
				}
				runtime.AddCleanup(&ekuma.ArrayBufferBytes(parent)[0], func(ch chan struct{}) {
					close(ch)
				}, collected)
				if err := vm.Global().Set(t.Context(), "parent", parent); err != nil {
					t.Fatal(err)
				}
				if _, err := runScript(t.Context(), &vm, "slice.js", tc.sliceJS); err != nil {
					t.Fatal(err)
				}
			}()
			waitCollected(t, collected, tc.name)
			if got := run(t, &vm, `(() => {
				const u = new Uint8Array(small);
				return [small.immutable, small.byteLength, u[0], u[15]].join(",");
			})()`); got != tc.wantText {
				t.Errorf("%s: small slice = %q, want %q", tc.name, got, tc.wantText)
			}
		})
	}

	// Verify a large chained slice (2 MiB -> 1.5 MiB -> 1.1 MiB) still shares the backing buffer.
	t.Run("LargeChainedSliceSharesBacking", func(t *testing.T) {
		parent, err := runScript(t.Context(), &vm, "large-parent.js", `(() => {
			const b = new ArrayBuffer(2 * 1024 * 1024);
			new Uint8Array(b)[65536] = 88;
			return b.transferToImmutable();
		})()`)
		if err != nil {
			t.Fatal(err)
		}
		if err := vm.Global().Set(t.Context(), "largeParent", parent); err != nil {
			t.Fatal(err)
		}
		sub, err := runScript(t.Context(), &vm, "large-chain.js", `(() => {
			const mid = largeParent.sliceToImmutable(0, 1572864);
			const out = mid.sliceToImmutable(65536, 65536 + 1153434);
			delete globalThis.largeParent;
			return out;
		})()`)
		if err != nil {
			t.Fatal(err)
		}
		parentBytes := ekuma.ArrayBufferBytes(parent)
		subBytes := ekuma.ArrayBufferBytes(sub)
		if len(subBytes) != 1153434 || subBytes[0] != 88 {
			t.Errorf("sub slice len=%d first=%d, want 1153434, 88", len(subBytes), subBytes[0])
		}
		if &subBytes[0] != &parentBytes[65536] {
			t.Error("large chained slice copied instead of sharing parent backing buffer")
		}
	})

	// Verify small immutable buffers, large slices, detached, and resizable shrinking edge cases.
	if got, want := run(t, &vm, `
		const tiny = new Uint8Array([1, 2, 3, 4]).buffer.transferToImmutable().sliceToImmutable(1, 3);
		const big = new ArrayBuffer(1024);
		new Uint8Array(big)[600] = 77;
		const bigSlice = big.transferToImmutable().sliceToImmutable(0, 700);
		let detachedErr = "";
		try {
			const d = new ArrayBuffer(8);
			d.transfer();
			d.sliceToImmutable(0, 4);
		} catch (e) {
			detachedErr = e.name;
		}
		let shrunkErr = "";
		try {
			const r = new ArrayBuffer(16, { maxByteLength: 32 });
			r.sliceToImmutable(0, { valueOf() { r.resize(4); return 12; } });
		} catch (e) {
			shrunkErr = e.name;
		}
		[
			tiny.immutable, new Uint8Array(tiny).join("-"),
			bigSlice.immutable, bigSlice.byteLength, new Uint8Array(bigSlice)[600],
			detachedErr, shrunkErr,
		].join(",");
	`), "true,2-3,true,700,77,TypeError,RangeError"; got != want {
		t.Errorf("sliceToImmutable edge cases = %q, want %q", got, want)
	}
}

func TestVMArgsIdleCapacityReclaimed(t *testing.T) {
	var vm ekuma.VM
	hostFn := vm.FuncOf("hostFn", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		return len(args), nil
	})
	if err := vm.Global().Set(t.Context(), "hostFn", hostFn); err != nil {
		t.Fatal(err)
	}

	// Normal small-arity call retains vm.args capacity for reuse.
	if got, want := run(t, &vm, `hostFn(1, 2, 3, 4)`), "4"; got != want {
		t.Errorf("small hostFn = %q, want %q", got, want)
	}
	smallCap := ekuma.ArgsCap(&vm)
	if smallCap < 4 || smallCap > 1024 {
		t.Errorf("ArgsCap after small call = %d, want in [4, 1024]", smallCap)
	}

	// Large-arity call drops oversized vm.args capacity upon returning to top level.
	if got, want := run(t, &vm, `hostFn(...new Array(2048).fill(1))`), "2048"; got != want {
		t.Errorf("large hostFn = %q, want %q", got, want)
	}
	if got := ekuma.ArgsCap(&vm); got != 0 {
		t.Errorf("ArgsCap after large call = %d, want 0", got)
	}

	// Subsequent small-arity call retains capacity again.
	if got, want := run(t, &vm, `hostFn(1, 2)`), "2"; got != want {
		t.Errorf("post-large small hostFn = %q, want %q", got, want)
	}
	if got := ekuma.ArgsCap(&vm); got < 2 || got > 1024 {
		t.Errorf("ArgsCap after subsequent small call = %d, want in [2, 1024]", got)
	}

	// Same check for VM.callArgs via Value.Invoke.
	jsFn, err := runScript(t.Context(), &vm, "fn.js", `(function() { return arguments.length; })`)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsFn.Invoke(t.Context(), 1, 2, 3, 4)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Int(); got != 4 {
		t.Errorf("small Invoke = %v, want 4", got)
	}
	smallCallCap := ekuma.CallArgsCap(&vm)
	if smallCallCap < 4 || smallCallCap > 1024 {
		t.Errorf("CallArgsCap after small Invoke = %d, want in [4, 1024]", smallCallCap)
	}

	largeArgs := make([]any, 2048)
	for i := range largeArgs {
		largeArgs[i] = i
	}
	v, err = jsFn.Invoke(t.Context(), largeArgs...)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Int(); got != 2048 {
		t.Errorf("large Invoke = %v, want 2048", got)
	}
	if got := ekuma.CallArgsCap(&vm); got != 0 {
		t.Errorf("CallArgsCap after large Invoke = %d, want 0", got)
	}

	v, err = jsFn.Invoke(t.Context(), 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Int(); got != 2 {
		t.Errorf("post-large small Invoke = %v, want 2", got)
	}
	if got := ekuma.CallArgsCap(&vm); got < 2 || got > 1024 {
		t.Errorf("CallArgsCap after subsequent small Invoke = %d, want in [2, 1024]", got)
	}
}

func TestArrayBufferResizeReclaimsBacking(t *testing.T) {
	waitCollected := func(t *testing.T, collected <-chan struct{}, desc string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			select {
			case <-collected:
				return
			default:
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: old ArrayBuffer backing slice was not collected", desc)
			}
			runtime.GC()
			time.Sleep(time.Millisecond)
		}
	}

	t.Run("ShrinkToZero", func(t *testing.T) {
		var vm ekuma.VM
		collected := make(chan struct{})
		func() {
			ab, err := runScript(t.Context(), &vm, "setup.js", `(() => {
				const n = 4 * 1024 * 1024;
				const b = new ArrayBuffer(n, { maxByteLength: n });
				new Uint8Array(b)[0] = 77;
				globalThis.ab = b;
				return b;
			})()`)
			if err != nil {
				t.Fatal(err)
			}
			runtime.AddCleanup(&ekuma.ArrayBufferBytes(ab)[0], func(ch chan struct{}) {
				close(ch)
			}, collected)
			if _, err := runScript(t.Context(), &vm, "shrink.js", `ab.resize(0);`); err != nil {
				t.Fatal(err)
			}
		}()
		waitCollected(t, collected, "ShrinkToZero")

		ab, err := vm.Global().Get(t.Context(), "ab")
		if err != nil {
			t.Fatal(err)
		}
		if b := ekuma.ArrayBufferBytes(ab); b == nil || len(b) != 0 {
			t.Errorf("ArrayBufferBytes after resize(0): nil=%v len=%d, want non-nil len=0", b == nil, len(b))
		}
		if got, want := run(t, &vm, `(() => {
			ab.resize(16);
			const u = new Uint8Array(ab);
			return [ab.byteLength, u[0], u[15]].join(",");
		})()`), "16,0,0"; got != want {
			t.Errorf("after regrow from 0 = %q, want %q", got, want)
		}
	})

	t.Run("ShrinkToSmall", func(t *testing.T) {
		var vm ekuma.VM
		collected := make(chan struct{})
		func() {
			ab, err := runScript(t.Context(), &vm, "setup.js", `(() => {
				const n = 4 * 1024 * 1024;
				const b = new ArrayBuffer(n, { maxByteLength: n });
				const u = new Uint8Array(b);
				u[0] = 11;
				u[15] = 22;
				u[16] = 33;
				globalThis.ab = b;
				return b;
			})()`)
			if err != nil {
				t.Fatal(err)
			}
			runtime.AddCleanup(&ekuma.ArrayBufferBytes(ab)[0], func(ch chan struct{}) {
				close(ch)
			}, collected)
			if _, err := runScript(t.Context(), &vm, "shrink.js", `ab.resize(16);`); err != nil {
				t.Fatal(err)
			}
		}()
		waitCollected(t, collected, "ShrinkToSmall")

		if got, want := run(t, &vm, `(() => {
			const u = new Uint8Array(ab);
			const before = [ab.byteLength, u[0], u[15]].join(",");
			ab.resize(32);
			const u2 = new Uint8Array(ab);
			return before + "|" + [ab.byteLength, u2[0], u2[15], u2[16], u2[31]].join(",");
		})()`), "16,11,22|32,11,22,0,0"; got != want {
			t.Errorf("ShrinkToSmall result = %q, want %q", got, want)
		}
	})

	t.Run("ModerateShrinkKeepsBacking", func(t *testing.T) {
		var vm ekuma.VM
		ab, err := runScript(t.Context(), &vm, "setup.js", `(() => {
			const n = 2 * 1024 * 1024;
			const b = new ArrayBuffer(n, { maxByteLength: n });
			const u = new Uint8Array(b);
			u[0] = 55;
			u[1024 * 1024] = 99;
			globalThis.ab = b;
			return b;
		})()`)
		if err != nil {
			t.Fatal(err)
		}
		beforePtr := &ekuma.ArrayBufferBytes(ab)[0]
		if _, err := runScript(t.Context(), &vm, "shrink.js", `ab.resize(1024 * 1024);`); err != nil {
			t.Fatal(err)
		}
		midPtr := &ekuma.ArrayBufferBytes(ab)[0]
		if midPtr != beforePtr {
			t.Error("moderate shrink (2 MiB -> 1 MiB) reallocated backing slice unexpectedly")
		}
		if _, err := runScript(t.Context(), &vm, "grow.js", `ab.resize(2 * 1024 * 1024);`); err != nil {
			t.Fatal(err)
		}
		afterPtr := &ekuma.ArrayBufferBytes(ab)[0]
		if afterPtr != beforePtr {
			t.Error("regrow within retained capacity reallocated backing slice unexpectedly")
		}
		if got, want := run(t, &vm, `(() => {
			const u = new Uint8Array(ab);
			return [u[0], u[1024 * 1024], u[2 * 1024 * 1024 - 1]].join(",");
		})()`), "55,0,0"; got != want {
			t.Errorf("bytes after moderate shrink and regrow = %q, want %q", got, want)
		}
	})
}

func TestArrayBufferResizePollAndCancel(t *testing.T) {
	t.Run("InPlaceClearPolledAndInterruptible", func(t *testing.T) {
		var vmInt ekuma.VM
		ab, err := runScript(t.Context(), &vmInt, "setup.js", `(() => {
			const n = 8 * 1024 * 1024;
			const b = new ArrayBuffer(n, { maxByteLength: n });
			const u = new Uint8Array(b);
			u[0] = 42;
			u[4 * 1024 * 1024 - 1] = 84;
			u[4 * 1024 * 1024] = 99;
			b.resize(4 * 1024 * 1024);
			globalThis.ab = b;
			return b;
		})()`)
		if err != nil {
			t.Fatal(err)
		}

		// Interrupt mid-clear (after 2 polls) and confirm state remains intact at 4 MiB.
		var runErr error
		ekuma.MeasureVMPoll(&vmInt, 2, func() {
			_, runErr = runScript(t.Context(), &vmInt, "clear-int.js", `ab.resize(8 * 1024 * 1024);`)
		})
		if !errors.Is(runErr, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("interrupted clear err = %v, want ErrPollBudgetExceeded", runErr)
		}
		if b := ekuma.ArrayBufferBytes(ab); len(b) != 4*1024*1024 || b[0] != 42 || b[4*1024*1024-1] != 84 {
			t.Errorf("state after interrupted clear: len=%d first=%d last=%d, want 4194304, 42, 84", len(b), b[0], b[len(b)-1])
		}

		// Completing the 4 MiB clear polls at least once per MiB chunk.
		var vmOK ekuma.VM
		if _, err := runScript(t.Context(), &vmOK, "setup.js", `
			const n = 8 * 1024 * 1024;
			globalThis.ab = new ArrayBuffer(n, { maxByteLength: n });
			const u = new Uint8Array(ab);
			u[0] = 42;
			u[4 * 1024 * 1024 - 1] = 84;
			u[4 * 1024 * 1024] = 99;
			ab.resize(4 * 1024 * 1024);
		`); err != nil {
			t.Fatal(err)
		}
		polls, _ := ekuma.MeasureVMPoll(&vmOK, 0, func() {
			_, runErr = runScript(t.Context(), &vmOK, "clear-ok.js", `ab.resize(8 * 1024 * 1024);`)
		})
		if runErr != nil {
			t.Fatalf("clear failed: %v", runErr)
		}
		if polls < 4 {
			t.Errorf("in-place 4 MiB clear poll count = %d, want >= 4", polls)
		}
		if got, want := run(t, &vmOK, `(() => {
			const u = new Uint8Array(ab);
			return [ab.byteLength, u[0], u[4 * 1024 * 1024 - 1], u[4 * 1024 * 1024]].join(",");
		})()`), "8388608,42,84,0"; got != want {
			t.Errorf("state after completed clear = %q, want %q", got, want)
		}
	})

	t.Run("GrowCopyPolledAndInterruptible", func(t *testing.T) {
		var vmInt ekuma.VM
		ab, err := runScript(t.Context(), &vmInt, "setup.js", `(() => {
			const b = new ArrayBuffer(4 * 1024 * 1024, { maxByteLength: 16 * 1024 * 1024 });
			const u = new Uint8Array(b);
			u[0] = 17;
			u[4 * 1024 * 1024 - 1] = 34;
			globalThis.ab = b;
			return b;
		})()`)
		if err != nil {
			t.Fatal(err)
		}

		var runErr error
		ekuma.MeasureVMPoll(&vmInt, 2, func() {
			_, runErr = runScript(t.Context(), &vmInt, "grow-int.js", `ab.resize(8 * 1024 * 1024);`)
		})
		if !errors.Is(runErr, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("interrupted grow err = %v, want ErrPollBudgetExceeded", runErr)
		}
		if b := ekuma.ArrayBufferBytes(ab); len(b) != 4*1024*1024 || b[0] != 17 || b[4*1024*1024-1] != 34 {
			t.Errorf("state after interrupted grow: len=%d first=%d last=%d, want 4194304, 17, 34", len(b), b[0], b[len(b)-1])
		}

		var vmOK ekuma.VM
		if _, err := runScript(t.Context(), &vmOK, "setup.js", `
			globalThis.ab = new ArrayBuffer(4 * 1024 * 1024, { maxByteLength: 16 * 1024 * 1024 });
			const u = new Uint8Array(ab);
			u[0] = 17;
			u[4 * 1024 * 1024 - 1] = 34;
		`); err != nil {
			t.Fatal(err)
		}
		polls, _ := ekuma.MeasureVMPoll(&vmOK, 0, func() {
			_, runErr = runScript(t.Context(), &vmOK, "grow-ok.js", `ab.resize(8 * 1024 * 1024);`)
		})
		if runErr != nil {
			t.Fatalf("grow failed: %v", runErr)
		}
		if polls < 4 {
			t.Errorf("grow 4 MiB -> 8 MiB poll count = %d, want >= 4", polls)
		}
		if got, want := run(t, &vmOK, `(() => {
			const u = new Uint8Array(ab);
			return [ab.byteLength, u[0], u[4 * 1024 * 1024 - 1], u[8 * 1024 * 1024 - 1]].join(",");
		})()`), "8388608,17,34,0"; got != want {
			t.Errorf("state after completed grow = %q, want %q", got, want)
		}
	})

	t.Run("ContextCancel", func(t *testing.T) {
		var vm ekuma.VM
		if _, err := runScript(t.Context(), &vm, "setup.js", `
			const n = 8 * 1024 * 1024;
			globalThis.ab = new ArrayBuffer(n, { maxByteLength: n });
		`); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		_, err := runScript(ctx, &vm, "loop.js", `
			for (let i = 0; i < 100000; i++) {
				ab.resize(4 * 1024 * 1024);
				ab.resize(8 * 1024 * 1024);
			}
		`)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("canceled resize loop err = %v, want context.DeadlineExceeded", err)
		}
	})
}

func TestSharedArrayBufferGrowPollCancelAndConcurrent(t *testing.T) {
	t.Run("GrowPolledAndInterruptible", func(t *testing.T) {
		var vm1, vm2 ekuma.VM
		sabVal, err := runScript(t.Context(), &vm1, "setup.js", `
			globalThis.sab = new SharedArrayBuffer(4 * 1024 * 1024, { maxByteLength: 16 * 1024 * 1024 });
			const u = new Uint8Array(sab);
			u[0] = 61;
			u[4 * 1024 * 1024 - 1] = 73;
			sab;
		`)
		if err != nil {
			t.Fatal(err)
		}
		if err := vm2.Global().Set(t.Context(), "sab", sabVal.SharedDataBlock()); err != nil {
			t.Fatal(err)
		}

		// Limit 3 interrupts mid-Copy inside commitGrow (after pre/post-alloc polls).
		var runErr error
		ekuma.MeasureVMPoll(&vm1, 3, func() {
			_, runErr = runScript(t.Context(), &vm1, "grow-int.js", `sab.grow(8 * 1024 * 1024);`)
		})
		if !errors.Is(runErr, ekuma.ErrPollBudgetExceeded) {
			t.Errorf("interrupted grow err = %v, want ErrPollBudgetExceeded", runErr)
		}

		// Second VM must see the pre-grow SharedDataBlock unlocked, valid, and intact.
		if got, want := run(t, &vm2, `(() => {
			const u = new Uint8Array(sab);
			return [sab.byteLength, u[0], u[4 * 1024 * 1024 - 1]].join(",");
		})()`), "4194304,61,73"; got != want {
			t.Errorf("peer state after interrupted grow = %q, want %q", got, want)
		}

		// Completing the grow polls across allocation and copy chunks.
		polls, _ := ekuma.MeasureVMPoll(&vm2, 0, func() {
			_, runErr = runScript(t.Context(), &vm2, "grow-ok.js", `sab.grow(8 * 1024 * 1024);`)
		})
		if runErr != nil {
			t.Fatalf("peer grow failed: %v", runErr)
		}
		if polls < 4 {
			t.Errorf("grow 4 MiB -> 8 MiB poll count = %d, want >= 4", polls)
		}
		if got, want := run(t, &vm2, `(() => {
			const u = new Uint8Array(sab);
			return [sab.byteLength, u[0], u[4 * 1024 * 1024 - 1], u[8 * 1024 * 1024 - 1]].join(",");
		})()`), "8388608,61,73,0"; got != want {
			t.Errorf("state after peer grow = %q, want %q", got, want)
		}
	})

	t.Run("ContextCancel", func(t *testing.T) {
		var vm1, vm2 ekuma.VM
		sabVal, err := runScript(t.Context(), &vm1, "setup.js", `
			globalThis.sab = new SharedArrayBuffer(1024 * 1024, { maxByteLength: 128 * 1024 * 1024 });
			sab;
		`)
		if err != nil {
			t.Fatal(err)
		}
		if err := vm2.Global().Set(t.Context(), "sab", sabVal.SharedDataBlock()); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = runScript(ctx, &vm1, "grow-cancel.js", `sab.grow(8 * 1024 * 1024);`)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("canceled grow err = %v, want context.Canceled", err)
		}
		if got, want := run(t, &vm2, `String(sab.byteLength)`), "1048576"; got != want {
			t.Errorf("byteLength after canceled grow = %q, want %q", got, want)
		}
	})

	t.Run("ConcurrentGrowAndAtomics", func(t *testing.T) {
		const (
			initialBytes = 1024 * 1024
			maxBytes     = 8 * 1024 * 1024
			stepBytes    = 1024 * 1024
			increments   = 2000
		)
		var growerVM, writerVM, readerVM ekuma.VM
		sabVal, err := runScript(t.Context(), &growerVM, "setup.js", fmt.Sprintf(`
			globalThis.sab = new SharedArrayBuffer(%d, { maxByteLength: %d });
			sab;
		`, initialBytes, maxBytes))
		if err != nil {
			t.Fatal(err)
		}
		blk := sabVal.SharedDataBlock()
		if err := writerVM.Global().Set(t.Context(), "sab", blk); err != nil {
			t.Fatal(err)
		}
		if err := readerVM.Global().Set(t.Context(), "sab", blk); err != nil {
			t.Fatal(err)
		}

		growErr := make(chan error, 1)
		writeErr := make(chan error, 1)
		go func() {
			_, err := runScript(t.Context(), &growerVM, "grow.js", fmt.Sprintf(`
				for (let n = %d; n <= %d; n += %d) {
					sab.grow(n);
				}
			`, initialBytes+stepBytes, maxBytes, stepBytes))
			growErr <- err
		}()
		go func() {
			_, err := runScript(t.Context(), &writerVM, "write.js", fmt.Sprintf(`
				const ia = new Int32Array(sab);
				for (let i = 0; i < %d; i++) {
					Atomics.add(ia, 0, 1);
					Atomics.add(ia, 1024, 1);
				}
			`, increments))
			writeErr <- err
		}()

		res, err := runScript(t.Context(), &readerVM, "read.js", fmt.Sprintf(`
			const ia = new Int32Array(sab);
			let prevLen = sab.byteLength;
			let ok = prevLen >= %d;
			while (prevLen < %d) {
				const cur = sab.byteLength;
				if (cur < prevLen) {
					ok = false;
					break;
				}
				const a = Atomics.load(ia, 0);
				const b = Atomics.load(ia, 1024);
				if (a < 0 || b < 0 || a > %d || b > %d) {
					ok = false;
					break;
				}
				prevLen = cur;
			}
			ok;
		`, initialBytes, maxBytes, increments, increments))
		if err != nil {
			t.Fatalf("reader failed: %v", err)
		}
		if err := <-growErr; err != nil {
			t.Fatalf("grower failed: %v", err)
		}
		if err := <-writeErr; err != nil {
			t.Fatalf("writer failed: %v", err)
		}
		if !res.Bool() {
			t.Error("concurrent reader observed non-monotonic length or out-of-range atomic counter")
		}
		if got, want := run(t, &readerVM, `(() => {
			const ia = new Int32Array(sab);
			return [sab.byteLength, Atomics.load(ia, 0), Atomics.load(ia, 1024), Atomics.load(ia, ia.length - 1)].join(",");
		})()`), fmt.Sprintf("%d,%d,%d,0", maxBytes, increments, increments); got != want {
			t.Errorf("final shared buffer state = %q, want %q", got, want)
		}
	})
}

func TestClockFractionalNanosecondWait(t *testing.T) {
	var vm ekuma.VM
	vm.SetCanBlock(true)
	var reads int
	vm.SetClock(func() time.Time {
		reads++
		if reads <= 2 {
			return time.Unix(0, 0)
		}
		return time.Unix(0, 1)
	})
	if got := run(t, &vm, `Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 1e-7)`); got != "timed-out" || reads < 3 {
		t.Errorf("wait returned %q after %d clock reads, want timeout after the clock advances", got, reads)
	}

	var ns int64
	vm.SetClock(func() time.Time { return time.Unix(0, ns) })
	run(t, &vm, `
		var result = "pending";
		Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 1.5e-6).value.then(r => result = r);
	`)
	ns = 1
	run(t, &vm, "0")
	if got := run(t, &vm, "result"); got != "pending" {
		t.Errorf("after 1 ns got %q, want pending", got)
	}
	ns = 2
	run(t, &vm, "0")
	if got := run(t, &vm, "result"); got != "timed-out" {
		t.Errorf("after 2 ns got %q, want timed-out", got)
	}
}
