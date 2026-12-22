// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package cache provides bounded generic caches.
package cache

import (
	"iter"
	"maps"
	"sync"
)

type twoGenEntry[K comparable, V any] struct {
	key K
	val V
}

// TwoGen is a concurrent bounded two-generation cache. Entries inserted into
// the current generation rotate into the previous generation when Max is
// reached, and hits in the previous generation are promoted back.
type TwoGen[K comparable, V any] struct {
	Max int

	mu   sync.RWMutex
	cur  map[K]twoGenEntry[K, V]
	prev map[K]twoGenEntry[K, V]
}

func (c *TwoGen[K, V]) peek(k K) (v V, ok bool, inPrev bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if e, found := c.cur[k]; found {
		return e.val, true, false
	}
	if e, found := c.prev[k]; found {
		return e.val, true, true
	}
	return v, false, false
}

func (c *TwoGen[K, V]) promote(k K) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.cur[k]; ok {
		return
	}
	e, ok := c.prev[k]
	if !ok {
		return
	}
	c.putLocked(e.key, e.val)
}

// Get returns the value stored for k, promoting it from the previous generation
// when needed.
func (c *TwoGen[K, V]) Get(k K) (V, bool) {
	v, ok, inPrev := c.peek(k)
	if ok && inPrev {
		c.promote(k)
	}
	return v, ok
}

func (c *TwoGen[K, V]) putLocked(k K, v V) {
	if len(c.cur) >= c.Max {
		c.prev, c.cur = c.cur, c.prev
		clear(c.cur)
	}
	if c.cur == nil {
		c.cur = make(map[K]twoGenEntry[K, V])
	}
	c.cur[k] = twoGenEntry[K, V]{
		key: k,
		val: v,
	}
}

// Store returns the existing value for k if present, or stores and returns v.
func (c *TwoGen[K, V]) Store(k K, v V) V {
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.cur[k]; ok {
		return existing.val
	}
	if existing, ok := c.prev[k]; ok {
		c.putLocked(existing.key, existing.val)
		return existing.val
	}
	c.putLocked(k, v)
	return v
}

// Clear removes all entries from both generations.
func (c *TwoGen[K, V]) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.cur)
	clear(c.prev)
}

type sizedFIFOEntry[K comparable] struct {
	key  K
	size int
}

// SizedFIFO is a non-concurrent FIFO cache bounded by entry count and total byte size.
type SizedFIFO[K comparable, V any] struct {
	entries map[K]V
	order   []sizedFIFOEntry[K]
	head    int
	bytes   int
}

// Get returns the value stored for k.
func (c *SizedFIFO[K, V]) Get(k K) (V, bool) {
	v, ok := c.entries[k]
	return v, ok
}

// Values returns an iterator over the cached values.
func (c *SizedFIFO[K, V]) Values() iter.Seq[V] {
	return maps.Values(c.entries)
}

// Grow charges extra bytes to the first entry with value v, dropping it if
// the charge exceeds available space. It returns the net change in Bytes.
func Grow[K, V comparable](c *SizedFIFO[K, V], v V, extra, available int) int {
	for i := c.head; i < len(c.order); i++ {
		e := &c.order[i]
		if c.entries[e.key] != v {
			continue
		}
		if extra > available {
			key := e.key
			return -c.DeleteFunc(func(k K) bool { return k == key })
		}
		e.size += extra
		c.bytes += extra
		return extra
	}
	return 0
}

// Len returns the number of entries in c.
func (c *SizedFIFO[K, V]) Len() int {
	return len(c.entries)
}

// Bytes returns the total tracked byte size of entries in c.
func (c *SizedFIFO[K, V]) Bytes() int {
	return c.bytes
}

// Add inserts (k, v) with tracked byte cost size, evicting oldest entries to
// stay within maxEntries and maxBytes. It returns the net change in Bytes().
func (c *SizedFIFO[K, V]) Add(k K, v V, size, maxEntries, maxBytes int) int {
	if size > maxBytes {
		return 0
	}
	if c.entries == nil {
		c.entries = map[K]V{}
	}
	if _, ok := c.entries[k]; ok {
		return 0
	}
	before := c.bytes
	for c.head < len(c.order) && (len(c.entries) >= maxEntries || c.bytes+size > maxBytes) {
		old := c.order[c.head]
		c.order[c.head] = sizedFIFOEntry[K]{}
		c.head++
		c.bytes -= old.size
		delete(c.entries, old.key)
	}
	c.compact()
	c.entries[k] = v
	c.order = append(c.order, sizedFIFOEntry[K]{
		key:  k,
		size: size,
	})
	c.bytes += size
	return c.bytes - before
}

// EvictOldest evicts oldest entries until at least need bytes have been freed
// or c is empty, returning the total bytes freed.
func (c *SizedFIFO[K, V]) EvictOldest(need int) int {
	if need <= 0 || len(c.entries) == 0 {
		return 0
	}
	freed := 0
	for c.head < len(c.order) && freed < need {
		old := c.order[c.head]
		c.order[c.head] = sizedFIFOEntry[K]{}
		c.head++
		c.bytes -= old.size
		freed += old.size
		delete(c.entries, old.key)
	}
	if len(c.entries) == 0 {
		c.entries = nil
		c.order = nil
		c.head = 0
		c.bytes = 0
		return freed
	}
	c.compact()
	return freed
}

// ClearAll removes all entries from c and returns the bytes freed.
func (c *SizedFIFO[K, V]) ClearAll() int {
	freed := c.bytes
	c.entries = nil
	c.order = nil
	c.head = 0
	c.bytes = 0
	return freed
}

// DeleteFunc removes all entries whose key satisfies match and returns the bytes freed.
func (c *SizedFIFO[K, V]) DeleteFunc(match func(K) bool) int {
	if len(c.entries) == 0 {
		return 0
	}
	before := c.bytes
	w := c.head
	for i := c.head; i < len(c.order); i++ {
		e := c.order[i]
		if match(e.key) {
			delete(c.entries, e.key)
			c.bytes -= e.size
			continue
		}
		c.order[w] = e
		w++
	}
	clear(c.order[w:])
	c.order = c.order[:w]
	if w == c.head {
		c.order = nil
		c.head = 0
		c.entries = nil
		c.bytes = 0
	}
	return before - c.bytes
}

func (c *SizedFIFO[K, V]) compact() {
	if c.head > 0 && (c.head == len(c.order) || (c.head >= 16 && c.head >= len(c.order)/2)) {
		n := copy(c.order, c.order[c.head:])
		clear(c.order[n:])
		c.order = c.order[:n]
		c.head = 0
	}
}
