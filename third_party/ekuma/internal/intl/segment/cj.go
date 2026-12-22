// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package segment

import (
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/unorm"
)

// normalizeCJ maps normalized rune indices back to the start of each source
// normalization segment. A nil map denotes the identity.
func normalizeCJ(poller poll.Poller, rs []rune, p *poll.Pacer) ([]rune, []int32) {
	if unorm.QuickCheckRunes(poller, unorm.NFKC, rs) {
		return rs, nil
	}
	var normalized []rune
	var source []int32
	for i := 0; i < len(rs); {
		p.Steps(poller, pollWeight)
		j := i + 1
		for j < len(rs) && !unorm.BoundaryBefore(unorm.NFKC, rs[j]) {
			p.Steps(poller, pollWeight)
			j++
		}
		for _, r := range unorm.String(poller, unorm.NFKC, string(rs[i:j])) {
			p.Steps(poller, pollWeight)
			normalized = append(normalized, r)
			source = append(source, int32(i))
		}
		i = j
	}
	return normalized, source
}

func isKatakana(r rune) bool {
	return 0x30a1 <= r && r <= 0x30fe && r != 0x30fb || 0xff66 <= r && r <= 0xff9f
}

func appendCJBreaks(poller poll.Poller, out []Boundary, input []rune, start int, trie wordTrie, p *poll.Pacer) []Boundary {
	rs, source := normalizeCJ(poller, input, p)
	// At each end position keep the lowest-cost path and the length of its
	// last word. Dictionary matches and Katakana runs span at most 20 runes.
	const maxWord = 20
	var costs [maxWord + 1]int64
	lengths := make([]byte, len(rs)+1)
	for i, r := range rs {
		p.Steps(poller, pollWeight)
		add := func(length, cost int) {
			end := i + length
			total := costs[i%len(costs)] + int64(cost)
			if lengths[end] == 0 || total < costs[end%len(costs)] {
				lengths[end] = byte(length)
				costs[end%len(costs)] = total
			}
		}
		node := trie.child(0, r)
		if node < 0 || trie[node].cost == 0 {
			add(1, 255)
		}
		for n := 1; node >= 0; n++ {
			if cost := trie[node].cost; cost != 0 {
				add(n, int(cost))
			}
			if n == maxWord || i+n == len(rs) {
				break
			}
			node = trie.child(node, rs[i+n])
		}

		if isKatakana(r) && (i == 0 || !isKatakana(rs[i-1])) {
			n := 1
			for n < maxWord && i+n < len(rs) && isKatakana(rs[i+n]) {
				n++
			}
			if n < maxWord {
				// ICU's costs for a Katakana run, indexed by rune count.
				short := [...]int{0, 984, 408, 240, 204, 252, 300, 372, 480}
				cost := 8192
				if n < len(short) {
					cost = short[n]
				}
				add(n, cost)
			}
		}
	}

	base := len(out)
	for end := len(rs); end > 0; {
		p.Steps(poller, pollWeight)
		end -= int(lengths[end])
		pos := int32(end)
		if source != nil {
			pos = source[end]
		}
		b := boundaryAt(start + int(pos))
		if pos > 0 && (len(out) == base || out[len(out)-1] != b) {
			out = append(out, b)
		}
	}
	for i, j := base, len(out)-1; i < j; i, j = i+1, j-1 {
		p.Steps(poller, pollWeight)
		out[i], out[j] = out[j], out[i]
	}
	return out
}
