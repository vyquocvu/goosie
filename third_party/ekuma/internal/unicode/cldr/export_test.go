// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package cldr

import "slices"

// BrokenMap returns a map with a truncated compressed block.
func BrokenMap() Map {
	return Map{
		keys: stringTable{
			data: "key",
			ends: []uint32{3},
		},
		values: stringTable{
			ends: []uint32{0},
		},
		blocks: &blocks{
			firstKeys: []uint32{0},
			dataEnds:  []uint32{0},
			valueEnds: []uint32{1},
			inflated:  make([]inflatedBlock, 1),
		},
	}
}

func ClearBlockMRU() {
	blockMu.Lock()
	defer blockMu.Unlock()
	clear(blockMRU[:])
}

func BlockCached(m Map, key string) bool {
	if m.blocks == nil {
		return false
	}
	i := m.keys.index(key)
	if i < 0 {
		return false
	}
	j, ok := slices.BinarySearch(m.blocks.firstKeys, uint32(i))
	if !ok {
		j--
	}
	s, _ := m.blocks.peekBlock(j)
	return s != nil
}

const Absent = absent

type FieldValue = fieldValue
