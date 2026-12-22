// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package segment

func ClearTrieMRU() {
	trieMRUMu.Lock()
	defer trieMRUMu.Unlock()
	clear(trieMRU[:])
}

func TrieCached(name string) bool {
	switch name {
	case "thai":
		return thaiTrieCache.peek() != nil
	case "cj":
		return cjTrieCache.peek() != nil
	case "khmer":
		return khmerTrieCache.peek() != nil
	case "burmese":
		return burmeseTrieCache.peek() != nil
	default:
		panic("unknown dictionary: " + name)
	}
}

func LoadTrie(data string) {
	_ = loadTrie(data)
}
