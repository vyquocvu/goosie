package layout

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

const maxWordFragment = float32(1 << 16)

func splitOverlongWords(words []string, maxW, fontSize float32, m Metrics, slot frame.FontSlot, letterSpacing float32) []string {
	advance := func(r rune) float32 {
		if m == nil {
			return fontSize * 0.5
		}
		return float32(int64(m.GlyphAdvanceFixed(int32(fontSize), r, slot))) / 64
	}
	maxRuneW := fontSize * 2.5
	if letterSpacing > 0 {
		maxRuneW += letterSpacing
	}
	bounded := func(word string) bool {
		if word == " " || word == "\n" {
			return true
		}
		if float32(len(word))*maxRuneW <= maxW {
			return true
		}
		return measureWord(word, fontSize, m, slot, letterSpacing) <= maxW
	}
	for _, word := range words {
		if !bounded(word) {
			return breakOverlongWords(words, maxW, bounded, advance, letterSpacing)
		}
	}
	return words
}

func breakOverlongWords(words []string, maxW float32, bounded func(string) bool, advance func(rune) float32, letterSpacing float32) []string {
	out := make([]string, 0, len(words)+8)
	for _, word := range words {
		if bounded(word) {
			out = append(out, word)
			continue
		}
		runes := []rune(word)
		start, sum, count := 0, float32(0), 0
		for i := range runes {
			next := sum + advance(runes[i])
			if count > 0 {
				next += letterSpacing
			}
			if count > 0 && next > maxW {
				out = append(out, string(runes[start:i]))
				start, sum, count = i, advance(runes[i]), 1
				continue
			}
			sum, count = next, count+1
		}
		out = append(out, string(runes[start:]))
	}
	return out
}

func cjkBreakRune(r rune) bool {
	return (r >= 0x3040 && r <= 0x30FF) ||
		(r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0xF900 && r <= 0xFAFF)
}

func kinsokuNoLineStart(r rune) bool {
	switch r {
	case 0x3001, 0x3002, 0x30FC:
		return true
	case 0xFF01, 0xFF09, 0xFF0C, 0xFF0E, 0xFF1A, 0xFF1B, 0xFF1F, 0xFF3D, 0xFF5D:
		return true
	case 0x3009, 0x300B, 0x300D, 0x300F, 0x3011, 0x3015:
		return true
	case 0x3041, 0x3043, 0x3045, 0x3047, 0x3048, 0x3063, 0x3083, 0x3085, 0x3087, 0x308E, 0x3095, 0x3096:
		return true
	case 0x30A1, 0x30A3, 0x30A5, 0x30A7, 0x30A9, 0x30C3, 0x30E3, 0x30E5, 0x30E7, 0x30EE, 0x30F5, 0x30F6:
		return true
	case 0x3005, 0x309D, 0x309E, 0x30FD, 0x30FE:
		return true
	case 0x2026, 0x2025, 0x3003:
		return true
	}
	return false
}

func splitCJKWords(words []string, avail, fontSize float32, m Metrics, slot frame.FontSlot, letterSpacing float32) []string {
	overlong := false
	for _, w := range words {
		if w != " " && w != "\n" && strings.ContainsFunc(w, cjkBreakRune) &&
			measureWord(w, fontSize, m, slot, letterSpacing) > avail {
			overlong = true
			break
		}
	}
	if !overlong {
		return words
	}
	out := make([]string, 0, len(words)+8)
	for _, word := range words {
		if word == " " || word == "\n" || !strings.ContainsFunc(word, cjkBreakRune) ||
			measureWord(word, fontSize, m, slot, letterSpacing) <= avail {
			out = append(out, word)
			continue
		}
		runes := []rune(word)
		start := 0
		for i := 0; i < len(runes); i++ {
			if !cjkBreakRune(runes[i]) {
				continue
			}
			end := i + 1
			for end < len(runes) && unicode.IsMark(runes[end]) {
				end++
			}
			for end < len(runes) && kinsokuNoLineStart(runes[end]) {
				end++
				for end < len(runes) && unicode.IsMark(runes[end]) {
					end++
				}
			}
			if end == len(runes) {
				break
			}
			out = append(out, string(runes[start:end]))
			start = end
			i = end - 1
		}
		out = append(out, string(runes[start:]))
	}
	return out
}

func softBreakRune(r rune) bool {
	return r == '\u00AD' || r == '\u200B'
}

func splitSoftBreaks(words []string, avail, fontSize float32, m Metrics, slot frame.FontSlot, letterSpacing float32) []string {
	overlong := false
	for _, w := range words {
		if w != " " && w != "\n" && strings.ContainsFunc(w, softBreakRune) &&
			measureWord(w, fontSize, m, slot, letterSpacing) > avail {
			overlong = true
			break
		}
	}
	if !overlong {
		return words
	}
	out := make([]string, 0, len(words)+8)
	for _, word := range words {
		if word == " " || word == "\n" || !strings.ContainsFunc(word, softBreakRune) ||
			measureWord(word, fontSize, m, slot, letterSpacing) <= avail {
			out = append(out, word)
			continue
		}
		runes := []rune(word)
		start := 0
		for i := 0; i < len(runes); i++ {
			if !softBreakRune(runes[i]) {
				continue
			}
			end := i + 1
			for end < len(runes) && unicode.IsMark(runes[end]) {
				end++
			}
			if end == len(runes) {
				break
			}
			out = append(out, string(runes[start:end]))
			start = end
			i = end - 1
		}
		out = append(out, string(runes[start:]))
	}
	return out
}

func applyTakenSoftHyphens(a *Arena, lines []lineBox) {
	if len(lines) < 2 {
		return
	}
	for i := 0; i < len(lines)-1; i++ {
		line := &lines[i]
		if len(line.runs) == 0 {
			continue
		}
		last := &line.runs[len(line.runs)-1]
		if last.atomic || !strings.HasSuffix(last.text, "\u00AD") {
			continue
		}
		replaced := strings.TrimSuffix(last.text, "\u00AD") + "-"
		letterSpacing := float32(0)
		obj := a.Get(last.obj)
		if obj.Style != nil {
			letterSpacing = obj.Style.LetterSpacing
		}
		newW := measureWord(replaced, last.size, a.Metrics, last.slot, letterSpacing)
		line.w += newW - last.w
		last.w = newW
		last.text = replaced
		if obj.Node != nil {
			obj.SetTextContent(replaced)
		}
	}
}

func measureWord(word string, fontSize float32, m Metrics, slot frame.FontSlot, letterSpacing float32) float32 {
	if word == "" {
		return 0
	}
	ascii := true
	for i := 0; i < len(word); i++ {
		if word[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	n := len(word)
	if !ascii {
		n = utf8.RuneCountInString(word)
	}
	extra := float32(n) * letterSpacing
	if m == nil {
		return float32(n)*fontSize*0.5 + extra
	}
	slot = SynthesizePositionFor(m, int32(fontSize), word, slot)
	if sm, ok := m.(ShapeMetrics); ok {
		if _, advs, shaped := sm.ShapeTextFixed(int32(fontSize), word, slot); shaped {
			var shapedSum int64
			for _, adv := range advs {
				shapedSum += int64(adv)
			}
			return float32(shapedSum)/64 + extra
		}
	}
	sum := int64(0)
	var prev rune
	km, hasKern := m.(KernMetrics)
	if ascii {
		sizePx := int32(fontSize)
		if wm, ok := m.(WordMeasureMetrics); ok {
			if sum, ok := wm.MeasureASCIIWordFixed(sizePx, word, slot); ok {
				return float32(sum)/64 + extra
			}
		}
		for i := 0; i < len(word); i++ {
			r := rune(word[i])
			sum += int64(m.GlyphAdvanceFixed(sizePx, r, slot))
			if hasKern && prev != 0 {
				sum += int64(km.PairAdvanceFixed(sizePx, prev, r, slot))
			}
			prev = r
		}
		return float32(sum)/64 + extra
	}
	wordRunes := []rune(word)
	for i, r := range wordRunes {
		runeSlot := slot
		if i+1 < len(wordRunes) {
			runeSlot = slot.WithEmojiPresentation(r, wordRunes[i+1])
		} else {
			runeSlot = slot.WithEmojiPresentation(r, 0)
		}
		sum += int64(m.GlyphAdvanceFixed(int32(fontSize), r, runeSlot))
		if hasKern && prev != 0 {
			sum += int64(km.PairAdvanceFixed(int32(fontSize), prev, r, slot))
		}
		prev = r
	}
	return float32(sum)/64 + extra
}

func hasASCIIWhitespace(text string) bool {
	for i := 0; i < len(text); i++ {
		if b := text[i]; b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == 0x0b || b == 0x0c {
			return true
		}
	}
	return false
}

func splitCollapsedWords(text string) []string {
	nword, inWord := 0, false
	for i := 0; i < len(text); i++ {
		if b := text[i]; b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == 0x0b || b == 0x0c {
			inWord = false
		} else if !inWord {
			inWord = true
			nword++
		}
	}
	out := make([]string, 0, 2*nword+1)
	start := -1
	spaced := false
	for i, r := range text {
		if isBreakSpace(r) {
			if start >= 0 {
				out = append(out, text[start:i])
				start = -1
			}
			if !spaced {
				out = append(out, " ")
				spaced = true
			}
		} else {
			if start < 0 {
				start = i
			}
			spaced = false
		}
	}
	if start >= 0 {
		out = append(out, text[start:])
	}
	return out
}

func isBreakSpace(r rune) bool {
	return unicode.IsSpace(r) && r != '\u00a0'
}

func splitWords(text string) []string {
	var words []string
	var current strings.Builder
	for _, r := range text {
		if r == '\n' {
			if current.Len() > 0 {
				words = append(words, current.String())
				current.Reset()
			}
			words = append(words, "\n")
		} else if isBreakSpace(r) {
			if current.Len() > 0 {
				words = append(words, current.String())
				current.Reset()
			}
			words = append(words, string(r))
		} else {
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		words = append(words, current.String())
	}
	return words
}

func shouldCollapseWhitespace(obj *Object) bool {
	if obj.Style == nil {
		return true
	}
	switch obj.Style.WhiteSpace {
	case style.WhiteSpacePre, style.WhiteSpacePrewrite:
		return false
	}
	return true
}

func isSpaceWord(s string) bool {
	for _, r := range s {
		if !isBreakSpace(r) {
			return false
		}
	}
	return len(s) > 0
}

func collapseWhitespace(s string) string {
	clean := true
	prevSpace := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			clean = false
			break
		}
		if c == ' ' {
			if prevSpace {
				clean = false
				break
			}
			prevSpace = true
		} else if c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f' {
			clean = false
			break
		} else {
			prevSpace = false
		}
	}
	if clean {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	prevSpace = false
	for _, r := range s {
		if isBreakSpace(r) {
			if !prevSpace {
				out.WriteByte(' ')
				prevSpace = true
			}
		} else {
			out.WriteRune(r)
			prevSpace = false
		}
	}
	return out.String()
}

func collapseWhitespacePreserveNewlines(s string) string {
	var out strings.Builder
	prevSpace := true
	for _, r := range s {
		if r == '\n' {
			out.WriteRune('\n')
			prevSpace = true
		} else if isBreakSpace(r) {
			if !prevSpace {
				out.WriteRune(' ')
				prevSpace = true
			}
		} else {
			out.WriteRune(r)
			prevSpace = false
		}
	}
	return strings.TrimRight(out.String(), " \t")
}

func isRubyAnnotation(obj *Object, a *Arena) bool {
	for curr := obj; curr != nil; {
		if curr.Node != nil {
			if curr.Node.DataAtom == dom.AtomRt {
				return true
			}
			if curr.Node.Parent != nil && curr.Node.Parent.DataAtom == dom.AtomRt {
				return true
			}
		}
		if curr.Parent == 0 {
			break
		}
		curr = a.Get(curr.Parent)
	}
	return false
}

func applyTextTransform(text string, transform string) string {
	if text == "" || transform == "" || transform == "none" {
		return text
	}
	switch transform {
	case "uppercase":
		return strings.ToUpper(text)
	case "lowercase":
		return strings.ToLower(text)
	case "capitalize":
		return strings.Title(text)
	case "full-width":
		var b strings.Builder
		for _, r := range text {
			if r >= 0x21 && r <= 0x7E {
				b.WriteRune(r + 0xFEE0)
			} else if r == 0x20 {
				b.WriteRune(0x3000)
			} else {
				b.WriteRune(r)
			}
		}
		return b.String()
	case "full-size-kana":
		var b strings.Builder
		for _, r := range text {
			switch r {
			case 'ぁ':
				b.WriteRune('あ')
			case 'ぃ':
				b.WriteRune('い')
			case 'ぅ':
				b.WriteRune('う')
			case 'ぇ':
				b.WriteRune('え')
			case 'ぉ':
				b.WriteRune('お')
			case 'っ':
				b.WriteRune('つ')
			case 'ゃ':
				b.WriteRune('や')
			case 'ゅ':
				b.WriteRune('ゆ')
			case 'ょ':
				b.WriteRune('よ')
			case 'ァ':
				b.WriteRune('ア')
			case 'ィ':
				b.WriteRune('イ')
			case 'ゥ':
				b.WriteRune('ウ')
			case 'ェ':
				b.WriteRune('エ')
			case 'ォ':
				b.WriteRune('オ')
			case 'ッ':
				b.WriteRune('ツ')
			case 'ャ':
				b.WriteRune('ヤ')
			case 'ュ':
				b.WriteRune('ユ')
			case 'ョ':
				b.WriteRune('ヨ')
			default:
				b.WriteRune(r)
			}
		}
		return b.String()
	default:
		return text
	}
}

func applyFirstLineRuns(a *Arena, line *lineBox, flStyle, containerStyle *style.ComputedStyle) {
	if line == nil || flStyle == nil {
		return
	}
	for i := range line.runs {
		run := &line.runs[i]
		if run.atomic {
			continue
		}
		runObj := a.Get(run.obj)
		base := runObj.Style
		if base == nil {
			base = containerStyle
		}
		runObj.Style = style.FirstLinePaint(base, flStyle)
	}
}
