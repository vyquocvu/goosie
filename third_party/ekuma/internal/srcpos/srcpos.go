// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package srcpos converts byte offsets in source text into lines and columns.
package srcpos

import (
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Table converts byte offsets in a source text into positions. A Table may be used by multiple
// goroutines at the same time.
type Table struct {
	src wtf8.String

	// baseOffset and baseLine locate src within a larger parent source when this Table covers
	// a slice of that parent. baseCol and baseUTF16Col record the 0-based code point and UTF-16
	// column offsets of src[0] within its first line when clipped mid-line. All are zero for a
	// full-source Table.
	baseOffset   int32
	baseLine     int32
	baseCol      int32
	baseUTF16Col int32

	linesMu    sync.Mutex
	linesDone  atomic.Bool
	lineStarts []int32

	// ascii reports whether src consists of ASCII characters only.
	ascii bool

	codePointsMu   sync.Mutex
	codePointsDone atomic.Bool

	// codePoints and utf16Units hold the number of code points and UTF-16 code units before
	// each multiple of codePointBlock in src.
	codePoints []int32
	utf16Units []int32
}

// codePointBlock is the interval in bytes at which a [Table] counts the code points of its source.
const codePointBlock = 256

// pollBytes is the number of source bytes scanned between two calls of a poll function.
const pollBytes = 1 << 16

// NewTable returns a Table for the prefix of src that fits in int32 byte offsets.
func NewTable(src wtf8.String) *Table {
	if len(src) > math.MaxInt32 {
		end := math.MaxInt32
		for end > 0 && !utf8.RuneStart(src[end]) {
			end--
		}
		src = src[:end]
	}
	return &Table{
		src: src,
	}
}

func (t *Table) initLines(poller poll.Poller) {
	t.linesMu.Lock()
	defer t.linesMu.Unlock()
	if t.linesDone.Load() {
		return
	}
	ascii := isASCII(poller, t.src)
	starts := lineStarts(poller, t.src, ascii)
	t.ascii = ascii
	t.lineStarts = starts
	t.linesDone.Store(true)
}

func (t *Table) initCodePoints(poller poll.Poller) {
	t.codePointsMu.Lock()
	defer t.codePointsMu.Unlock()
	if t.codePointsDone.Load() {
		return
	}
	cp := make([]int32, len(t.src)/codePointBlock+1)
	u16 := make([]int32, len(cp))
	const pollBlocks = pollBytes / codePointBlock
	for i := 1; i < len(cp); i++ {
		if poller != nil && i%pollBlocks == 0 {
			poller.Poll()
		}
		blk := t.src[(i-1)*codePointBlock : i*codePointBlock]
		cp[i] = cp[i-1] + int32(wtf8.CountCodePoints(blk))
		u16[i] = u16[i-1] + int32(wtf8.Len(poller, blk))
	}
	t.codePoints = cp
	t.utf16Units = u16
	t.codePointsDone.Store(true)
}

func (t *Table) clamp(offset int32) int32 {
	rel := int64(offset) - int64(t.baseOffset)
	if rel < 0 {
		return 0
	}
	if rel > int64(len(t.src)) {
		return int32(len(t.src))
	}
	return int32(rel)
}

func (t *Table) locate(poller poll.Poller, offset int32) (index int, at int32) {
	if !t.linesDone.Load() {
		t.initLines(poller)
	}
	at = t.clamp(offset)
	index = sort.Search(len(t.lineStarts), func(i int) bool {
		return t.lineStarts[i] > at
	}) - 1
	return index, at
}

// SourceLen returns the byte length of the source text held by t.
func (t *Table) SourceLen() int {
	return len(t.src)
}

// CacheBytes estimates the size of the source and its position indexes.
func (t *Table) CacheBytes(poller poll.Poller) int {
	return len(t.src) + t.LineIndexBytes(poller) + 8*(len(t.src)/codePointBlock+1)
}

// LineIndexBytes estimates the byte size of the line offsets for t.
func (t *Table) LineIndexBytes(poller poll.Poller) int {
	if t.linesDone.Load() {
		return 4 * cap(t.lineStarts)
	}
	// Bound the number of line breaks without constructing the index.
	lines := 1
	for start, end := range poll.Ranges(poller, len(t.src), pollBytes) {
		s := string(t.src[start:end])
		lines += strings.Count(s, "\n") + strings.Count(s, "\r") + strings.Count(s, "\xe2")
	}
	return 4 * lines
}

// Slice returns the substring of t's source covering the parent byte range [start, end).
func (t *Table) Slice(start, end int32) wtf8.String {
	s := t.clamp(start)
	e := max(t.clamp(end), s)
	return t.src[s:e]
}

// SubTable returns a detached Table covering [start, end) and the slice of that Table
// corresponding to [start, end), when the detached window is strictly smaller than t's source
// and at most maxLen bytes. It prefers a line-aligned window and falls back to a span-clipped
// window when the enclosing lines exceed maxLen or are not smaller than t's source.
func (t *Table) SubTable(poller poll.Poller, start, end int32, maxLen int) (sub *Table, slice wtf8.String, ok bool) {
	if !t.linesDone.Load() {
		t.initLines(poller)
	}
	lStart := t.clamp(start)
	lEnd := max(t.clamp(end), lStart)
	i := sort.Search(len(t.lineStarts), func(k int) bool {
		return t.lineStarts[k] > lStart
	}) - 1
	j := i
	if lEnd > lStart {
		last := lEnd - 1
		j = sort.Search(len(t.lineStarts), func(k int) bool {
			return t.lineStarts[k] > last
		}) - 1
	}
	winStart := t.lineStarts[i]
	winEnd := int32(len(t.src))
	if j+1 < len(t.lineStarts) {
		winEnd = t.lineStarts[j+1]
	}
	var baseCol, baseUTF16Col int32
	if i == 0 {
		baseCol = t.baseCol
		baseUTF16Col = t.baseUTF16Col
	}
	winLen := int(winEnd - winStart)
	if winLen > maxLen || winLen >= len(t.src) {
		clipStart := lStart
		for k := 0; k < 3 && clipStart > t.lineStarts[i] && clipStart < int32(len(t.src)) && !utf8.RuneStart(t.src[clipStart]); k++ {
			clipStart--
		}
		clipEnd := lEnd
		for k := 0; k < 3 && clipEnd < int32(len(t.src)) && !utf8.RuneStart(t.src[clipEnd]); k++ {
			clipEnd++
		}
		clipLen := int(clipEnd - clipStart)
		if clipLen > maxLen || clipLen >= len(t.src) {
			return nil, "", false
		}
		if clipStart > t.lineStarts[i] {
			baseCol += int32(t.column(poller, t.lineStarts[i], clipStart, t.ascii) - 1)
			baseUTF16Col += int32(t.utf16Column(poller, t.lineStarts[i], clipStart, t.ascii) - 1)
		}
		winStart = clipStart
		winEnd = clipEnd
	}
	win := wtf8.Clone(poller, t.src[winStart:winEnd])
	n := j - i + 1
	subStarts := make([]int32, n)
	var pacer poll.Pacer
	for k := 1; k < n; k++ {
		pacer.Step(poller)
		subStarts[k] = t.lineStarts[i+k] - winStart
	}
	sub = &Table{
		src:          win,
		baseOffset:   t.baseOffset + winStart,
		baseLine:     t.baseLine + int32(i),
		baseCol:      baseCol,
		baseUTF16Col: baseUTF16Col,
		lineStarts:   subStarts,
		ascii:        t.ascii,
	}
	sub.linesDone.Store(true)
	return sub, win[lStart-winStart : lEnd-winStart], true
}

// Position converts a byte offset into a 1-based line and a 1-based column counted in code points,
// calling a non-nil poller periodically during long scans.
func (t *Table) Position(poller poll.Poller, offset int32) (line, column int) {
	i, at := t.locate(poller, offset)
	column = t.column(poller, t.lineStarts[i], at, t.ascii)
	if i == 0 {
		column += int(t.baseCol)
	}
	return int(t.baseLine) + i + 1, column
}

// SourceLine returns the line containing offset and its 1-based line and UTF-16 column numbers,
// calling a non-nil poller periodically during long scans. When t is a span-clipped sub-table
// whose first line omits a prefix, text is empty for offsets on that line so text and column
// remain consistent.
func (t *Table) SourceLine(poller poll.Poller, offset int32) (text wtf8.String, line, column int) {
	i, at := t.locate(poller, offset)
	start, end := t.lineStarts[i], int32(len(t.src))
	if i+1 < len(t.lineStarts) {
		end = t.lineStarts[i+1]
	}
	column = t.utf16Column(poller, start, at, t.ascii)
	if i == 0 && t.baseUTF16Col > 0 {
		return "", int(t.baseLine) + 1, column + int(t.baseUTF16Col)
	}
	return wtf8.String(strings.TrimRight(string(t.src[start:end]), "\r\n\u2028\u2029")), int(t.baseLine) + i + 1, column
}

// column returns the 1-based column of offset on the line starting at lineStart. ascii reports
// whether the source consists of ASCII characters only.
func (t *Table) column(poller poll.Poller, lineStart, offset int32, ascii bool) int {
	if ascii {
		return int(offset-lineStart) + 1
	}
	if offset-lineStart <= 2*codePointBlock {
		return wtf8.CountCodePoints(t.src[lineStart:offset]) + 1
	}
	if !t.codePointsDone.Load() {
		t.initCodePoints(poller)
	}
	return t.codePointsBefore(offset) - t.codePointsBefore(lineStart) + 1
}

// codePointsBefore returns the number of code points in the source before offset.
func (t *Table) codePointsBefore(offset int32) int {
	k := int(offset) / codePointBlock
	return int(t.codePoints[k]) + wtf8.CountCodePoints(t.src[k*codePointBlock:offset])
}

// utf16Column returns the 1-based UTF-16 column of offset on the line starting at lineStart.
func (t *Table) utf16Column(poller poll.Poller, lineStart, offset int32, ascii bool) int {
	if ascii {
		return int(offset-lineStart) + 1
	}
	if offset-lineStart <= 2*codePointBlock {
		return wtf8.Len(poller, t.src[lineStart:offset]) + 1
	}
	if !t.codePointsDone.Load() {
		t.initCodePoints(poller)
	}
	return t.utf16Before(poller, offset) - t.utf16Before(poller, lineStart) + 1
}

// utf16Before returns the number of UTF-16 code units in the source before offset.
func (t *Table) utf16Before(poller poll.Poller, offset int32) int {
	k := int(offset) / codePointBlock
	return int(t.utf16Units[k]) + wtf8.Len(poller, t.src[k*codePointBlock:offset])
}

// Position converts a byte offset in src into a 1-based line and a 1-based column counted in
// code points, calling a non-nil poller periodically during long scans.
func Position(poller poll.Poller, src wtf8.String, offset int) (line, column int) {
	offset = min(max(offset, 0), len(src))
	line = 1
	lineStart := 0
	var lastPoll int
	for i := 0; i < offset; i++ {
		if poller != nil && i-lastPoll >= pollBytes {
			poller.Poll()
			lastPoll = i
		}
		switch c := src[i]; {
		case c == '\n':
			line++
			lineStart = i + 1
		case c == '\r':
			if i+1 < len(src) && src[i+1] == '\n' {
				if i+1 >= offset {
					break
				}
				i++
			}
			line++
			lineStart = i + 1
		case c == 0xe2 && len(src)-i > 2 && src[i+1] == 0x80 && (src[i+2] == 0xa8 || src[i+2] == 0xa9):
			if i+2 >= offset {
				break
			}
			i += 2
			line++
			lineStart = i + 1
		}
	}
	return line, countCodePoints(poller, src[lineStart:offset]) + 1
}

func countCodePoints(poller poll.Poller, s wtf8.String) int {
	if poller == nil || len(s) <= pollBytes {
		return wtf8.CountCodePoints(s)
	}
	var n int
	for i := 0; i < len(s); {
		if i > 0 {
			poller.Poll()
		}
		end := i + min(pollBytes, len(s)-i)
		if end < len(s) {
			for k := 0; k < 3 && end > i && !utf8.RuneStart(s[end]); k++ {
				end--
			}
		}
		n += wtf8.CountCodePoints(s[i:end])
		i = end
	}
	return n
}

func isASCII(poller poll.Poller, src wtf8.String) bool {
	for i := 0; i < len(src); {
		if poller != nil && i > 0 {
			poller.Poll()
		}
		end := i + min(pollBytes, len(src)-i)
		if !wtf8.IsASCII(src[i:end]) {
			return false
		}
		i = end
	}
	return true
}

func hasByte(poller poll.Poller, s wtf8.String, b byte) bool {
	for i := 0; i < len(s); {
		if poller != nil && i > 0 {
			poller.Poll()
		}
		end := i + min(pollBytes, len(s)-i)
		if strings.IndexByte(string(s[i:end]), b) >= 0 {
			return true
		}
		i = end
	}
	return false
}

// lineStarts returns the offsets at which the lines of src start. ascii reports whether src
// consists of ASCII characters only.
func lineStarts(poller poll.Poller, src wtf8.String, ascii bool) []int32 {
	if !hasByte(poller, src, '\r') && (ascii || !hasLineSeparator(poller, src)) {
		// Every line ends with LF.
		starts := []int32{0}
		for base := 0; base < len(src); {
			if poller != nil && base > 0 {
				poller.Poll()
			}
			end := base + min(pollBytes, len(src)-base)
			chunk := src[base:end]
			for i := 0; ; {
				j := strings.IndexByte(string(chunk[i:]), '\n')
				if j < 0 {
					break
				}
				i += j + 1
				starts = append(starts, int32(base+i))
			}
			base = end
		}
		return starts
	}
	starts := []int32{0}
	var lastPoll int
	for i := 0; i < len(src); i++ {
		if poller != nil && i-lastPoll >= pollBytes {
			poller.Poll()
			lastPoll = i
		}
		switch c := src[i]; {
		case c == '\n':
			starts = append(starts, int32(i+1))
		case c == '\r':
			if i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
			starts = append(starts, int32(i+1))
		case c == 0xe2 && len(src)-i > 2 && src[i+1] == 0x80 && (src[i+2] == 0xa8 || src[i+2] == 0xa9):
			i += 2
			starts = append(starts, int32(i+1))
		}
	}
	return starts
}

// hasLineSeparator reports whether s contains U+2028 or U+2029.
func hasLineSeparator(poller poll.Poller, s wtf8.String) bool {
	var pacer poll.Pacer
	for base := 0; base < len(s); {
		if poller != nil && base > 0 {
			poller.Poll()
		}
		end := base + min(pollBytes, len(s)-base)
		chunk := s[base:end]
		for i := 0; i < len(chunk); {
			pacer.Step(poller)
			j := strings.IndexByte(string(chunk[i:]), 0xe2)
			if j < 0 {
				break
			}
			pos := base + i + j
			if len(s)-pos > 2 && s[pos+1] == 0x80 && (s[pos+2] == 0xa8 || s[pos+2] == 0xa9) {
				return true
			}
			i += j + 1
		}
		base = end
	}
	return false
}
