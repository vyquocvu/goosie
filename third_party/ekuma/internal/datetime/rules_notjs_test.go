// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !js

package datetime_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/hajimehoshi/ekuma/internal/datetime"
)

func TestLoadZoneFromZip(t *testing.T) {
	if runtime.GOOS == "wasip1" || runtime.GOOS == "ios" {
		t.Skip("requires a subprocess to isolate the time zone caches")
	}
	const name = "America/New_York"
	if os.Getenv("EKUMA_TEST_ZONEINFO_ZIP") == "1" {
		_, _, z, ok := datetime.LoadZone("america/new_york")
		if !ok {
			t.Fatalf("LoadZone(%q) failed", name)
		}
		if got := z.OffsetSeconds(0); got != 0 {
			t.Errorf("%s offset at the Unix epoch = %d seconds, want 0", name, got)
		}
		return
	}

	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	entry, err := w.CreateHeader(&zip.FileHeader{
		Name:   name,
		Method: zip.Store,
	})
	if err != nil {
		t.Fatal(err)
	}
	// A TZif v1 file with one UTC time type and no transitions.
	data := make([]byte, 50)
	copy(data, "TZif")
	data[39] = 1 // Number of local time types.
	data[43] = 4 // Number of bytes in the abbreviation table.
	data = append(data, "UTC\x00"...)
	if _, err := entry.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "zoneinfo.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	// Go records ZONEINFO on first use, and Ekuma caches each loaded zone.
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), "ZONEINFO="+path, "EKUMA_TEST_ZONEINFO_ZIP=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("test with ZONEINFO zip: %v\n%s", err, output)
	}
}

func makeFixedTZif(offsetSec int32) []byte {
	data := make([]byte, 50)
	copy(data, "TZif")
	data[39] = 1 // Number of local time types.
	data[43] = 4 // Number of bytes in the abbreviation table.
	binary.BigEndian.PutUint32(data[44:48], uint32(offsetSec))
	return append(data, "UTC\x00"...)
}

func TestFindZoneInZip(t *testing.T) {
	dir := t.TempDir()

	// Multi-entry archive with Store and Deflate entries plus an archive comment.
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	if err := w.SetComment("synthetic zoneinfo archive"); err != nil {
		t.Fatal(err)
	}
	for _, e := range []struct {
		name   string
		method uint16
		offset int32
	}{
		{
			name:   "Asia/Tokyo",
			method: zip.Store,
			offset: 9 * 3600,
		},
		{
			name:   "Europe/London",
			method: zip.Store,
			offset: 0,
		},
		{
			name:   "America/Chicago",
			method: zip.Deflate,
			offset: -6 * 3600,
		},
	} {
		f, err := w.CreateHeader(&zip.FileHeader{
			Name:   e.name,
			Method: e.method,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(makeFixedTZif(e.offset)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	multiPath := filepath.Join(dir, "multi.zip")
	if err := os.WriteFile(multiPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	if z, ok := datetime.FindZoneInZip(multiPath, "Asia/Tokyo"); !ok || z.OffsetSeconds(0) != 9*3600 {
		t.Errorf("FindZoneInZip(Asia/Tokyo) = (%v, %v), want offset %d", z, ok, 9*3600)
	}
	// Second lookup exercises the cached Central Directory index.
	if z, ok := datetime.FindZoneInZip(multiPath, "Europe/London"); !ok || z.OffsetSeconds(0) != 0 {
		t.Errorf("FindZoneInZip(Europe/London) = (%v, %v), want offset 0", z, ok)
	}
	if _, ok := datetime.FindZoneInZip(multiPath, "America/Chicago"); ok {
		t.Errorf("FindZoneInZip(America/Chicago, deflated) = true, want false")
	}
	if _, ok := datetime.FindZoneInZip(multiPath, "Pacific/Honolulu"); ok {
		t.Errorf("FindZoneInZip(missing) = true, want false")
	}

	// Corrupt, truncated, and ZIP64-sentinel archives must safely return false.
	raw := buf.Bytes()
	eocdPos := bytes.LastIndex(raw, []byte{0x50, 0x4b, 0x05, 0x06})
	zip64 := slices.Clone(raw)
	binary.LittleEndian.PutUint16(zip64[eocdPos+10:eocdPos+12], 0xffff)

	badLocal := slices.Clone(raw)
	badLocal[8] = 8 // Change first local header method from Store (0) to Deflate (8).

	for _, tc := range []struct {
		file string
		data []byte
	}{
		{
			file: "empty.zip",
			data: nil,
		},
		{
			file: "truncated.zip",
			data: raw[:len(raw)/2],
		},
		{
			file: "garbage.zip",
			data: bytes.Repeat([]byte{0xde, 0xad, 0xbe, 0xef}, 16),
		},
		{
			file: "zip64.zip",
			data: zip64,
		},
		{
			file: "badlocal.zip",
			data: badLocal,
		},
	} {
		p := filepath.Join(dir, tc.file)
		if err := os.WriteFile(p, tc.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := datetime.FindZoneInZip(p, "Asia/Tokyo"); ok {
			t.Errorf("FindZoneInZip(%s) = true, want false", tc.file)
		}
	}
	// A 22-byte EOCD claiming 65534 entries with cdSize=0 must be rejected before map preallocation.
	var crafted [22]byte
	binary.LittleEndian.PutUint32(crafted[0:4], 0x06054b50)
	binary.LittleEndian.PutUint16(crafted[8:10], 65534)
	binary.LittleEndian.PutUint16(crafted[10:12], 65534)
	p := filepath.Join(dir, "crafted-eocd.zip")
	if err := os.WriteFile(p, crafted[:], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := datetime.FindZoneInZip(p, "Asia/Tokyo"); ok {
		t.Error("FindZoneInZip(crafted-eocd.zip) = true, want false")
	}
}

// TestLoadZone checks the identifiers of the time zones of the system's time zone database:
// a name in any case finds the zone in the case of the database, a link has the zone it
// resolves to as its primary identifier, and an identifier in zone.tab is primary.
func TestLoadZone(t *testing.T) {
	if _, _, _, ok := datetime.LoadZone("Asia/Kolkata"); !ok {
		t.Skip("no time zone database")
	}
	for _, c := range []struct {
		name string
		want string
	}{
		{
			name: "Africa/CAIRO",
			want: "Africa/Cairo",
		},
		{
			// A zone whose primary identifier is UTC.
			name: "etc/UTC",
			want: "Etc/UTC",
		},
	} {
		if id, _, _, ok := datetime.LoadZone(c.name); !ok || id != c.want {
			t.Errorf("LoadZone(%q): got %q, %v, want %q, true", c.name, id, ok, c.want)
		}
	}
	if id, primary, _, ok := datetime.LoadZone("asia/CALCUTTA"); !ok || id != "Asia/Calcutta" || primary != "Asia/Kolkata" {
		t.Errorf("LoadZone(asia/CALCUTTA): got %q, %q, %v, want Asia/Calcutta, Asia/Kolkata, true", id, primary, ok)
	}
	// The link resolves to Europe/Oslo in the database, but Jan Mayen is in Svalbard and Jan
	// Mayen, whose only zone in zone.tab is Arctic/Longyearbyen.
	if _, primary, _, ok := datetime.LoadZone("Atlantic/Jan_Mayen"); !ok || primary != "Arctic/Longyearbyen" {
		t.Errorf("LoadZone(Atlantic/Jan_Mayen): got the primary identifier %q, %v, want Arctic/Longyearbyen, true", primary, ok)
	}
	if _, oslo, _, ok := datetime.LoadZone("Europe/Oslo"); ok && oslo != "Europe/Oslo" {
		t.Errorf("LoadZone(Europe/Oslo): got the primary identifier %q, want Europe/Oslo", oslo)
	}
	if _, utc, _, ok := datetime.LoadZone("Etc/UTC"); ok && utc != "UTC" {
		t.Errorf("LoadZone(Etc/UTC): got the primary identifier %q, want UTC", utc)
	}
	if _, _, _, ok := datetime.LoadZone("Asia/Nowhere"); ok {
		t.Errorf("LoadZone(Asia/Nowhere): got true, want false")
	}
	for _, bad := range []string{"Factory", "factory"} {
		if _, _, _, ok := datetime.LoadZone(bad); ok {
			t.Errorf("LoadZone(%q): got true, want false", bad)
		}
	}
}

func TestLocationZoneExtremeSeconds(t *testing.T) {
	_, _, z, ok := datetime.LoadZone("America/New_York")
	if !ok {
		t.Skip("no time zone database")
	}
	if tr, ok := z.Transition(math.MinInt64, false); ok {
		t.Errorf("Transition(MinInt64, false) = (%d, true), want (_, false)", tr)
	}
	if tr, ok := z.Transition(math.MaxInt64, true); ok {
		t.Errorf("Transition(MaxInt64, true) = (%d, true), want (_, false)", tr)
	}
	const maxSec = 8.64e12
	if got, want := z.IsDST(math.MinInt64), z.IsDST(-maxSec); got != want {
		t.Errorf("IsDST(MinInt64) = %v, want %v", got, want)
	}
	if got, want := z.IsDST(math.MaxInt64), z.IsDST(maxSec); got != want {
		t.Errorf("IsDST(MaxInt64) = %v, want %v", got, want)
	}
}

func tzifWithFooter(t *testing.T, footer string, transitions []int64, offsets ...int32) datetime.Zone {
	t.Helper()
	be := binary.BigEndian
	var data []byte
	for _, n := range []int{0, len(transitions)} {
		data = append(data, "TZif2"...)
		data = append(data, make([]byte, 15+3*4)...)
		data = be.AppendUint32(data, uint32(n))
		data = be.AppendUint32(data, uint32(n+1))
		data = be.AppendUint32(data, 4)
		for _, sec := range transitions[:n] {
			data = be.AppendUint64(data, uint64(sec))
		}
		for i := range n {
			data = append(data, byte(i+1))
		}
		for _, off := range offsets[:n+1] {
			data = be.AppendUint32(data, uint32(off))
			data = append(data, 0, 0)
		}
		data = append(data, "LMT\x00"...)
	}
	data = append(data, "\n"+footer+"\n"...)
	loc, err := time.LoadLocationFromTZData("America/New_York", data)
	if err != nil {
		t.Fatal(err)
	}
	_, z, ok := datetime.ZoneOf(datetime.LocationZone(loc))
	if !ok {
		t.Fatal("ZoneOf(LocationZone(loc)) failed")
	}
	return z
}

func scanOffsetTransitions(z datetime.Zone, from, to int64) []int64 {
	var transitions []int64
	prev := from
	prevOff := z.OffsetSeconds(prev)
	record := func(cur int64) {
		if cur <= prev || cur >= to {
			return
		}
		off := z.OffsetSeconds(cur)
		if off != prevOff {
			lo, hi := prev, cur
			for hi-lo > 1 {
				mid := lo + (hi-lo)/2
				if z.OffsetSeconds(mid) == prevOff {
					lo = mid
				} else {
					hi = mid
				}
			}
			transitions = append(transitions, hi)
			prevOff = off
		}
		prev = cur
	}
	for day := from; day < to; day += 86400 {
		record(day)
		record(day + 1)
		for h := int64(3600); h < 86400; h += 3600 {
			record(day + h)
		}
	}
	record(to - 1)
	return transitions
}

func TestLocationZoneFooterTransitions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		footer string
		from   time.Time
		to     time.Time
		must   []time.Time
	}{
		{
			name:   "standard pre-1970 leap year 1968",
			footer: "EST5EDT,M3.2.0,M11.1.0",
			from:   time.Date(1967, 1, 1, 0, 0, 0, 0, time.UTC),
			to:     time.Date(1971, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:   "standard post-table leap year 2040",
			footer: "EST5EDT,M3.2.0,M11.1.0",
			from:   time.Date(2039, 1, 1, 0, 0, 0, 0, time.UTC),
			to:     time.Date(2043, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:   "year-spanning negative offset 1968-1972",
			footer: "EST5EDT,0/0,J365/25",
			from:   time.Date(1968, 1, 1, 0, 0, 0, 0, time.UTC),
			to:     time.Date(1972, 1, 1, 0, 0, 0, 0, time.UTC),
			must: []time.Time{
				time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC),
				time.Date(1970, 1, 1, 5, 0, 0, 0, time.UTC),
			},
		},
		{
			name:   "year-spanning negative offset 2023-2027",
			footer: "EST5EDT,0/0,J365/25",
			from:   time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC),
			to:     time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
			must: []time.Time{
				time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
				time.Date(2026, 1, 1, 5, 0, 0, 0, time.UTC),
			},
		},
		{
			name:   "year-spanning positive offset 1968-1972",
			footer: "<+14>-14<+15>,0/0,J365/25",
			from:   time.Date(1968, 1, 1, 0, 0, 0, 0, time.UTC),
			to:     time.Date(1972, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:   "year-spanning positive offset 2023-2027",
			footer: "<+14>-14<+15>,0/0,J365/25",
			from:   time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC),
			to:     time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
			must: []time.Time{
				time.Date(2024, 12, 31, 10, 0, 0, 0, time.UTC),
				time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			z := tzifWithFooter(t, tc.footer, nil, 0)
			want := scanOffsetTransitions(z, tc.from.Unix(), tc.to.Unix())
			if len(want) == 0 {
				t.Fatalf("no offset transitions found in [%s, %s)", tc.from.Format(time.RFC3339), tc.to.Format(time.RFC3339))
			}
			for _, m := range tc.must {
				if !slices.Contains(want, m.Unix()) {
					t.Errorf("expected transition %s missing from scanned transitions %v", m.Format(time.RFC3339), want)
				}
			}

			var forward []int64
			for cur := tc.from.Unix(); ; {
				tr, ok := z.Transition(cur, true)
				if !ok || tr >= tc.to.Unix() {
					break
				}
				forward = append(forward, tr)
				cur = tr
			}
			var backward []int64
			for cur := tc.to.Unix(); ; {
				tr, ok := z.Transition(cur, false)
				if !ok || tr <= tc.from.Unix() {
					break
				}
				backward = append(backward, tr)
				cur = tr
			}
			slices.Reverse(backward)

			if !slices.Equal(forward, want) {
				t.Errorf("forward transitions (%d) != scanned (%d)\nforward: %v\nwant:    %v", len(forward), len(want), forward, want)
			}
			if !slices.Equal(backward, want) {
				t.Errorf("backward transitions (%d) != scanned (%d)\nbackward: %v\nwant:     %v", len(backward), len(want), backward, want)
			}
		})
	}
}

func TestLocationZoneFixedFooterLongBackward(t *testing.T) {
	z := tzifWithFooter(t, "EST5", []int64{0}, 0, -5*3600)
	far := time.Date(3500, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	if tr, ok := z.Transition(far, false); !ok || tr != 0 {
		t.Errorf("Transition(3500-01-01, false) = (%d, %v), want (0, true)", tr, ok)
	}
	if tr, ok := z.Transition(far, true); ok {
		t.Errorf("Transition(3500-01-01, true) = (%d, true), want (_, false)", tr)
	}
}

func TestFindZoneInZipCreatedLater(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "late-zoneinfo.zip")
	if _, ok := datetime.FindZoneInZip(zipPath, "Asia/Tokyo"); ok {
		t.Fatal("FindZoneInZip succeeded for missing file")
	}

	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.CreateHeader(&zip.FileHeader{
		Name:   "Asia/Tokyo",
		Method: zip.Store,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(makeFixedTZif(9 * 3600)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zipPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	z, ok := datetime.FindZoneInZip(zipPath, "Asia/Tokyo")
	if !ok {
		t.Fatal("FindZoneInZip did not pick up newly created zip file")
	}
	if got := z.OffsetSeconds(0); got != 9*3600 {
		t.Errorf("OffsetSeconds(0) = %d, want %d", got, 9*3600)
	}
}
