// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package segment

import (
	"compress/flate"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"sync"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/unicode/wordbreak"
	"github.com/hajimehoshi/ekuma/internal/xerrors"
)

type trieNode struct {
	firstChild uint32
	label      uint16
	cost       byte
}

type wordTrie []trieNode

func loadTrie(data string) wordTrie {
	r := flate.NewReader(strings.NewReader(data))
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		panic(&xerrors.InternalError{
			Op:  "segment",
			Err: err,
		})
	}
	if len(b) == 0 || len(b)%5 != 0 {
		panic(&xerrors.InternalError{
			Op:  "segment",
			Err: fmt.Errorf("malformed dictionary trie length %d", len(b)),
		})
	}
	// A sentinel delimits the last child range.
	n := len(b) / 5
	nodes := make(wordTrie, n+1)
	first := uint32(1)
	for i := range n {
		nodes[i] = trieNode{
			firstChild: first,
			label:      binary.LittleEndian.Uint16(b[2*i:]),
			cost:       b[2*n+i],
		}
		childCount := uint32(binary.LittleEndian.Uint16(b[3*n+2*i:]))
		if childCount > uint32(n)-first {
			panic(&xerrors.InternalError{
				Op:  "segment",
				Err: fmt.Errorf("malformed dictionary trie child range [%d:%d] exceeds %d", first, uint64(first)+uint64(childCount), n),
			})
		}
		first += childCount
	}
	nodes[n].firstChild = first
	return nodes
}

const (
	trieMRUSize = 2
	trieMRUHot  = 1
)

var (
	trieMRUMu sync.RWMutex
	trieMRU   [trieMRUSize]*wordTrie
)

func isTrieHot(t *wordTrie) bool {
	trieMRUMu.RLock()
	defer trieMRUMu.RUnlock()
	return slices.Contains(trieMRU[:trieMRUHot], t)
}

func pinTrie(t *wordTrie) {
	if isTrieHot(t) {
		return
	}
	trieMRUMu.Lock()
	defer trieMRUMu.Unlock()
	if trieMRU[0] == t {
		return
	}
	for i := 1; i < len(trieMRU); i++ {
		if trieMRU[i] == t {
			copy(trieMRU[1:i+1], trieMRU[0:i])
			trieMRU[0] = t
			return
		}
	}
	copy(trieMRU[1:], trieMRU[:len(trieMRU)-1])
	trieMRU[0] = t
}

type trieCache struct {
	data string
	mu   sync.RWMutex
	wp   weak.Pointer[wordTrie]
}

func (c *trieCache) peek() *wordTrie {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.wp.Value()
}

func (c *trieCache) get() wordTrie {
	if t := c.peek(); t != nil {
		pinTrie(t)
		return *t
	}
	return *c.load()
}

func (c *trieCache) load() *wordTrie {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t := c.wp.Value(); t != nil {
		pinTrie(t)
		return t
	}
	t := new(wordTrie)
	*t = loadTrie(c.data)
	c.wp = weak.Make(t)
	pinTrie(t)
	return t
}

var (
	thaiTrieCache = trieCache{
		data: wordbreak.Thai,
	}
	cjTrieCache = trieCache{
		data: wordbreak.CJ,
	}
	khmerTrieCache = trieCache{
		data: wordbreak.Khmer,
	}
	burmeseTrieCache = trieCache{
		data: wordbreak.Burmese,
	}
)

func thaiTrie() wordTrie    { return thaiTrieCache.get() }
func cjTrie() wordTrie      { return cjTrieCache.get() }
func khmerTrie() wordTrie   { return khmerTrieCache.get() }
func burmeseTrie() wordTrie { return burmeseTrieCache.get() }

func (t wordTrie) child(parent int, r rune) int {
	if r > 0xffff {
		return -1
	}
	start, end := t[parent].firstChild, t[parent+1].firstChild
	children := t[start:end]
	i := sort.Search(len(children), func(i int) bool { return children[i].label >= uint16(r) })
	if i == len(children) || children[i].label != uint16(r) {
		return -1
	}
	return int(start) + i
}

type wordScript int

const (
	otherScript wordScript = iota
	thaiScript
	cjScript
	khmerScript
	burmeseScript
)

func trieForScript(script wordScript) wordTrie {
	switch script {
	case cjScript:
		return cjTrie()
	case thaiScript:
		return thaiTrie()
	case khmerScript:
		return khmerTrie()
	case burmeseScript:
		return burmeseTrie()
	}
	return nil
}

// appendDictionaryBreaks adds the boundaries strictly inside each dictionary
// run of a single rule-based word.
func appendDictionaryBreaks(poller poll.Poller, out []Boundary, rs []rune, ps []propertyIndex, start, end int, p *poll.Pacer) []Boundary {
	var tries [5]wordTrie
	for i := start; i < end; {
		p.Steps(poller, pollWeight)
		script := scriptOf(ps[i])
		j := i + 1
		for j < end && scriptOf(ps[j]) == script {
			p.Steps(poller, pollWeight)
			j++
		}
		if j-i > 1 {
			switch script {
			case cjScript:
				if tries[script] == nil {
					tries[script] = trieForScript(script)
				}
				out = appendCJBreaks(poller, out, rs[i:j], i, tries[script], p)
			case thaiScript, khmerScript, burmeseScript:
				if j-i >= 4 && !(script == thaiScript && j-i == 4) {
					if tries[script] == nil {
						tries[script] = trieForScript(script)
					}
					out = appendSoutheastAsianBreaks(poller, out, rs[i:j], ps[i:j], i, script, tries[script], p)
				}
			}
		}
		i = j
	}
	return out
}
