// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package collate

import (
	"encoding/binary"
	"slices"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/unicode/collation"
	"github.com/hajimehoshi/ekuma/internal/unorm"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

type TailoringEntry = tailoringEntry

func (e *tailoringEntry) Load(compressed string) { e.get(compressed) }

func ClearTailoringMRU() {
	tailoringMRUMu.Lock()
	defer tailoringMRUMu.Unlock()
	clear(tailoringMRU[:])
}

func TailoringCached(key string) bool {
	i, ok := slices.BinarySearch(collation.TailoringKeys, key)
	if !ok {
		return false
	}
	return tailorings[i].peek() != nil
}

func (c *Collator) CompareChunks(a, b wtf8.String, size int) int {
	return c.compare(nil, a, b, size)
}

// SortKey materializes the entire input independently of cursor boundaries.
func (c *Collator) SortKey(p poll.Poller, s wtf8.String) []byte {
	var buf buffer
	var pace poll.Pacer
	ces := c.appendCEs(p, &buf, s, &pace)
	var key []byte
	add := func(w uint32) {
		if w != 0 {
			key = binary.BigEndian.AppendUint32(key, w)
		}
	}
	end := func() { key = binary.BigEndian.AppendUint32(key, 0) }
	for _, e := range ces {
		add(e.primary())
	}
	end()
	if c.strength >= 2 {
		if c.backwards {
			start := 0
			for i := 0; i <= len(ces); i++ {
				if i == len(ces) || ces[i].primary() == mergeSeparatorPrimary {
					for _, e := range slices.Backward(ces[start:i]) {
						add(e.secondary())
					}
					end()
					start = i + 1
				}
			}
		} else {
			for _, e := range ces {
				add(e.secondary())
			}
			end()
		}
	}
	if c.caseLevel {
		for _, e := range ces {
			add(c.weight(e, caseLevel))
		}
		end()
	}
	if c.strength >= 3 {
		for _, e := range ces {
			add(c.weight(e, tertiaryLevel))
		}
		end()
	}
	for _, q := range buf.quats {
		add(q)
	}
	end()
	if c.strength == StrengthIdentical {
		s = wtf8.MapWellFormed(p, s, func(p poll.Poller, v string) string { return unorm.String(p, unorm.NFD, v) })
		for len(s) > 0 {
			r, n := wtf8.DecodeRune(s)
			s = s[n:]
			if r == '\uFFFE' {
				add(1)
			} else {
				add(uint32(r) + 2)
			}
		}
	}
	return key
}
