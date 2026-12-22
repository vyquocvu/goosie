// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package datetime_test

import (
	"syscall/js"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma/internal/datetime"
)

// TestLoadZoneIdentifier checks that a time zone of the JavaScript host has the given name in
// the case of the database as its identifier and the IANA primary identifier, not a legacy link
// name that the host resolves it to.
func TestLoadZoneIdentifier(t *testing.T) {
	if _, _, _, ok := datetime.LoadZone("Asia/Kolkata"); !ok {
		t.Skip("the host has no time zones")
	}
	for _, c := range []struct {
		name        string
		wantID      string
		wantPrimary string
	}{
		{
			// A zone that some hosts resolve to its former name, Asia/Calcutta.
			name:        "Asia/Kolkata",
			wantID:      "Asia/Kolkata",
			wantPrimary: "Asia/Kolkata",
		},
		{
			name:        "asia/CALCUTTA",
			wantID:      "Asia/Calcutta",
			wantPrimary: "Asia/Kolkata",
		},
		{
			name:        "us/PACIFIC",
			wantID:      "US/Pacific",
			wantPrimary: "America/Los_Angeles",
		},
		{
			name:        "Antarctica/South_Pole",
			wantID:      "Antarctica/South_Pole",
			wantPrimary: "Antarctica/McMurdo",
		},
	} {
		if id, primary, _, ok := datetime.LoadZone(c.name); !ok || id != c.wantID || primary != c.wantPrimary {
			t.Errorf("LoadZone(%q): got %q, %q, %v, want %q, %q, true", c.name, id, primary, ok, c.wantID, c.wantPrimary)
		}
	}
}

// TestLoadZoneRejectsUnlisted checks that non-IANA / auxiliary zone names are rejected on
// both native and GOOS=js builds.
func TestLoadZoneRejectsUnlisted(t *testing.T) {
	for _, bad := range []string{"Factory", "factory", "US/Pacific-New", "SystemV/AST4", "posixrules", "localtime"} {
		if id, _, _, ok := datetime.LoadZone(bad); ok {
			t.Errorf("LoadZone(%q): got (%q, true), want false", bad, id)
		}
	}
}

func TestLoadZoneLinkHistory(t *testing.T) {
	intl := js.Global().Get("Intl")
	if intl.Type() != js.TypeObject {
		t.Skip("the host has no Intl")
	}
	original := intl.Get("DateTimeFormat")
	t.Cleanup(func() { intl.Set("DateTimeFormat", original) })
	// Simulate ICU versions that resolve HST to a fixed offset.
	intl.Set("DateTimeFormat", js.Global().Get("Function").New(`
		this.resolvedOptions = () => ({timeZone: "Etc/GMT+10"});
	`))
	_, primary, z, ok := datetime.LoadZone("hst")
	if !ok {
		t.Fatal("LoadZone(hst) failed")
	}
	// Before 1947, Honolulu observed a different offset from Etc/GMT+10.
	sec := time.Date(1930, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	if off := z.OffsetSeconds(sec); primary != "Pacific/Honolulu" || off != -37800 {
		t.Errorf("HST in 1930 = %q, %d, want Pacific/Honolulu, -37800", primary, off)
	}
}

func TestThrowingSupportedValuesOf(t *testing.T) {
	intl := js.Global().Get("Intl")
	if intl.Type() != js.TypeObject {
		t.Skip("the host has no Intl")
	}
	original := intl.Get("supportedValuesOf")
	t.Cleanup(func() { intl.Set("supportedValuesOf", original) })
	// JSON.parse throws a SyntaxError for the argument "timeZone".
	intl.Set("supportedValuesOf", js.Global().Get("JSON").Get("parse"))
	datetime.AddPlatformZoneIDs(make(map[string]string))
}

func TestJSZoneFractionalMinutes(t *testing.T) {
	proto := js.Global().Get("Date").Get("prototype")
	original := proto.Get("getTimezoneOffset")
	var minutes float64
	fn := js.FuncOf(func(js.Value, []js.Value) any { return minutes })
	defer fn.Release()
	proto.Set("getTimezoneOffset", fn)
	defer proto.Set("getTimezoneOffset", original)

	tz := datetime.NewJSZone("")
	for _, seconds := range []float64{31, 62, -65, -67105} {
		minutes = seconds / 60
		if got, _ := tz.Offset(0); got != -seconds*1000 {
			t.Errorf("getTimezoneOffset = %v: got %v ms, want %v", minutes, got, -seconds*1000)
		}
	}
}

func TestUTCJSZoneUsesHostOffsetNotTZData(t *testing.T) {
	tz := datetime.NewJSZone("America/New_York")
	if primary, z, ok := datetime.ZoneOf(tz); !ok || primary != "America/New_York" || z == nil {
		t.Fatalf("ZoneOf(jsZone) = (%q, %v, %v), want (America/New_York, non-nil, true)", primary, z, ok)
	}

	// Override Date.prototype.getTimezoneOffset so the JS host has a DST transition on
	// 2025-06-15T07:00:00Z (-5h -> -4h), where Go's embedded time/tzdata has no transition.
	transitionMs := float64(time.Date(2025, 6, 15, 7, 0, 0, 0, time.UTC).UnixMilli())
	proto := js.Global().Get("Date").Get("prototype")
	original := proto.Get("getTimezoneOffset")
	t.Cleanup(func() { proto.Set("getTimezoneOffset", original) })
	fn := js.FuncOf(func(this js.Value, args []js.Value) any {
		if this.Call("getTime").Float() < transitionMs {
			return 300.0 // UTC-5
		}
		return 240.0 // UTC-4
	})
	t.Cleanup(fn.Release)
	proto.Set("getTimezoneOffset", fn)

	// Wall-clock 2025-06-15T03:30:00 local occurs at 2025-06-15T07:30:00Z under the host's -4h offset.
	local := float64(time.Date(2025, 6, 15, 3, 30, 0, 0, time.UTC).UnixMilli())
	wantUTC := float64(time.Date(2025, 6, 15, 7, 30, 0, 0, time.UTC).UnixMilli())
	if got := datetime.UTC(local, tz); got != wantUTC {
		t.Errorf("UTC(local, jsZone) = %.0f, want %.0f", got, wantUTC)
	}
	if roundTrip := datetime.LocalTime(datetime.UTC(local, tz), tz); roundTrip != local {
		t.Errorf("LocalTime(UTC(local, jsZone), jsZone) = %.0f, want %.0f", roundTrip, local)
	}
}
