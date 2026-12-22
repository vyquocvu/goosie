// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package cache_test

import (
	"testing"

	"github.com/hajimehoshi/ekuma/internal/cache"
)

func TestTwoGenRotationAndPromotion(t *testing.T) {
	c := cache.TwoGen[string, int]{
		Max: 2,
	}
	if got := c.Store("a", 1); got != 1 {
		t.Fatalf("Store(a) = %d, want 1", got)
	}
	if got := c.Store("b", 2); got != 2 {
		t.Fatalf("Store(b) = %d, want 2", got)
	}
	// Storing "c" rotates {a, b} into prev.
	c.Store("c", 3)
	// Accessing "a" promotes it from prev back into cur.
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatalf("Get(a) = (%d, %t), want (1, true)", v, ok)
	}
	// Storing "d" rotates {c, a} into prev and drops "b".
	c.Store("d", 4)
	if _, ok := c.Get("b"); ok {
		t.Error("expected b to be evicted after two rotations")
	}
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Errorf("Get(a) after rotation = (%d, %t), want (1, true)", v, ok)
	}
	c.Clear()
	if _, ok := c.Get("a"); ok {
		t.Error("expected a to be absent after Clear")
	}
}

func TestSizedFIFOEvictOldest(t *testing.T) {
	var c cache.SizedFIFO[string, int]
	c.Add("a", 1, 100, 10, 1000)
	c.Add("b", 2, 100, 10, 1000)
	c.Add("c", 3, 100, 10, 1000)
	if got := c.EvictOldest(150); got != 200 {
		t.Fatalf("EvictOldest(150) = %d, want 200", got)
	}
	if c.Bytes() != 100 || c.Len() != 1 {
		t.Fatalf("after EvictOldest: bytes=%d len=%d, want 100, 1", c.Bytes(), c.Len())
	}
	if _, ok := c.Get("a"); ok {
		t.Error("expected a to be evicted")
	}
	if _, ok := c.Get("b"); ok {
		t.Error("expected b to be evicted")
	}
	if v, ok := c.Get("c"); !ok || v != 3 {
		t.Errorf("Get(c) = (%d, %t), want (3, true)", v, ok)
	}
}
