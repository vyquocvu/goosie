// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package waiterlist

// HasMap reports whether the internal index map is non-nil.
func (s *Lists[T]) HasMap() bool {
	return s.lists != nil
}

// Peak returns the peak map length tracked for compaction.
func (s *Lists[T]) Peak() int {
	return s.peak
}

// ListBackingCap returns the total backing capacity pinned by the list at index, or 0 if absent.
func (s *Lists[T]) ListBackingCap(index int) int {
	l := s.lists[index]
	if l == nil {
		return 0
	}
	return l.head + cap(l.entries)
}
