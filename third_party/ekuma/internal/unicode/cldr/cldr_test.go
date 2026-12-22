// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package cldr_test

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"sync"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/unicode/cldr"
)

func TestRecords(t *testing.T) {
	for _, r := range recordSums {
		h := sha256.New()
		for i := range r.m.Len() {
			k := r.m.Key(i)
			v, ok := r.m.Lookup(k)
			if !ok {
				t.Errorf("%s: Lookup(%q) reports no key", r.name, k)
			}
			if v != r.m.Value(i) {
				t.Errorf("%s: Lookup(%q) and Value(%d) differ", r.name, k, i)
			}
			fmt.Fprintf(h, "%s\x00%s\x00", k, v)
		}
		if got := fmt.Sprintf("%x", h.Sum(nil)); got != r.sum {
			t.Errorf("%s: checksum %s, want %s", r.name, got, r.sum)
		}
	}
}

func TestRecordsConcurrently(t *testing.T) {
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for _, r := range recordSums {
				for _, k := range []string{"ja-JP", "ja", "de", "zh-Hant-TW", "sr-Latn"} {
					v, ok := r.m.Lookup(k)
					want := ""
					for i := range r.m.Len() {
						if r.m.Key(i) == k {
							want = r.m.Value(i)
						}
					}
					if ok && v != want {
						t.Errorf("%s: Lookup(%q) is not Value of its key", r.name, k)
					}
				}
			}
		})
	}
	wg.Wait()
}

func TestFieldThreeStateLookup(t *testing.T) {
	rec := "\x1epresent\x1fhello\x1eblocked\x1f" + cldr.Absent + "\x1eempty\x1f"
	if v, st := cldr.Field(rec, "present"); st != cldr.FieldPresent || v != "hello" {
		t.Errorf("Field(present) = (%q, %v), want (hello, FieldPresent)", v, st)
	}
	if v, st := cldr.Field(rec, "blocked"); st != cldr.FieldBlocked || v != "" {
		t.Errorf("Field(blocked) = (%q, %v), want (\"\", FieldBlocked)", v, st)
	}
	if v, st := cldr.Field(rec, "empty"); st != cldr.FieldPresent || v != "" {
		t.Errorf("Field(empty) = (%q, %v), want (\"\", FieldPresent)", v, st)
	}
	if v, st := cldr.Field(rec, "missing"); st != cldr.FieldMissing || v != "" {
		t.Errorf("Field(missing) = (%q, %v), want (\"\", FieldMissing)", v, st)
	}
	if v, st := cldr.Field(rec, ""); st != cldr.FieldMissing || v != "" {
		t.Errorf("Field(\"\") = (%q, %v), want (\"\", FieldMissing)", v, st)
	}
	longKey := "k" + fmt.Sprintf("%080d", 1)
	if v, st := cldr.Field("\x1e"+longKey+"\x1fok", longKey); st != cldr.FieldPresent || v != "ok" {
		t.Errorf("Field(longKey) = (%q, %v), want (ok, FieldPresent)", v, st)
	}

	got := maps.Collect(cldr.RecordFields(rec))
	if got["present"] != (cldr.FieldValue{Value: "hello"}) ||
		got["blocked"] != (cldr.FieldValue{Blocked: true}) ||
		got["empty"] != (cldr.FieldValue{Value: ""}) {
		t.Errorf("RecordFields = %+v", got)
	}
}
