// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package heap

import (
	"maps"
	"weak"
)

const sweptMinInserts = 256

// sweptTable maps keys to values without keeping alive for good the values that nothing else
// refers to. The zero value is an empty table.
//
// A value is found under its key for as long as anything else refers to it. A value that the
// table keeps (see [sweptTable.put]) is also found while the table keeps it, and a value stored
// strong at least until the next sweep. Once a value was collected, its key is not found, and
// the entry is removed when the table is swept.
type sweptTable[K comparable, V any] struct {
	entries map[K]sweptRef[V]

	// sweepAt is the number of entries from which an insertion sweeps the table. An insertion
	// into a table with fewer entries than the minimum that put is given does not sweep it.
	sweepAt int

	// inserts counts the insertions into a table of at least that minimum and fewer than sweepAt
	// entries. Once inserts reaches sweptMinInserts, the table is swept if a GC cycle
	// ended since epoch, the GC epoch at the last sweep.
	inserts uint32
	epoch   uint32
}

// sweptRef is the value of an entry of a [sweptTable]: strong for kept values and for values
// stored strong that no sweep has reached yet, weak otherwise.
type sweptRef[V any] struct {
	strong *V
	weak   weak.Pointer[V]
}

func (r sweptRef[V]) value() *V {
	if r.strong != nil {
		return r.strong
	}
	return r.weak.Value()
}

// get returns the value under key, or nil.
func (t *sweptTable[K, V]) get(key K) *V {
	r, ok := t.entries[key]
	if !ok {
		return nil
	}
	return r.value()
}

// put sets the value under key to v, which must not be nil. It does not sweep a table that has
// fewer than minSweep entries. When storeWeak is true, entries for which keep reports false are
// stored weak immediately; otherwise they are stored strong until the next sweep. The values for
// which keep reports true are kept alive by the table; keep may be nil.
func (t *sweptTable[K, V]) put(key K, v *V, minSweep int, storeWeak bool, keep func(*V) bool) {
	if len(t.entries) > 0 {
		if len(t.entries) >= max(t.sweepAt, minSweep) {
			t.sweep(keep)
		} else if len(t.entries) >= minSweep {
			t.inserts++
			if t.inserts >= sweptMinInserts {
				t.inserts = 0
				if ep := currentGCEpoch(); ep != t.epoch {
					t.sweep(keep)
				}
			}
		}
	}
	if t.entries == nil {
		// The first sweep establishes the epoch at the table's watermark.
		t.entries = map[K]sweptRef[V]{}
	}
	if !storeWeak || (keep != nil && keep(v)) {
		t.entries[key] = sweptRef[V]{strong: v}
		return
	}
	t.entries[key] = sweptRef[V]{weak: weak.Make(v)}
}

// keep promotes the entry under key to a strong reference to v.
func (t *sweptTable[K, V]) keep(key K, v *V) {
	if t.entries != nil {
		t.entries[key] = sweptRef[V]{
			strong: v,
		}
	}
}

// sweep removes the entries whose values were collected, and stops keeping alive the values for
// which keep no longer reports true.
func (t *sweptTable[K, V]) sweep(keep func(*V) bool) {
	n := len(t.entries)
	for k, r := range t.entries {
		if r.strong != nil {
			if keep != nil && keep(r.strong) {
				continue
			}
			t.entries[k] = sweptRef[V]{weak: weak.Make(r.strong)}
			continue
		}
		if r.weak.Value() == nil {
			delete(t.entries, k)
		}
	}
	// A map keeps the memory of its largest size, so a table that lost most of its entries
	// is copied to a new map.
	if len(t.entries) < n/2 {
		if len(t.entries) == 0 {
			t.entries = nil
		} else {
			m := make(map[K]sweptRef[V], len(t.entries))
			maps.Copy(m, t.entries)
			t.entries = m
		}
	}
	n = len(t.entries)
	t.sweepAt = n + n/2
	t.inserts = 0
	t.epoch = currentGCEpoch()
}
