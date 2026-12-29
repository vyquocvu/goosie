package layout

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

type inlineEdges struct {
	left, right float32
}

type oofStatic struct {
	obj ObjectID
	pen float32
}

type lineBox struct {
	runs     []textRun
	trailing []textRun
	oof      []oofStatic
	w, h     float32
	emptyH   float32
}

type textRunMetrics struct {
	size          float32
	slot          frame.FontSlot
	lineH         float32
	contentH      float32
	letterSpacing float32
	wordSpacing   float32
}

func textMetricsForStyle(a *Arena, s *style.ComputedStyle) textRunMetrics {
	m := textRunMetrics{}
	if s != nil {
		m.size, m.slot = s.FontSize, s.FontSlot()
		m.lineH, m.contentH = runHeights(a.Metrics, m.size, m.slot, s.LineHeight)
		m.letterSpacing, m.wordSpacing = s.LetterSpacing, s.WordSpacing
	}
	return m
}

func (m textRunMetrics) measure(word string, a *Arena, tabSpaces int) float32 {
	width := measureWord(word, m.size, a.Metrics, m.slot, m.letterSpacing)
	if word == " " {
		width += m.wordSpacing
		if width < 0 {
			width = 0
		}
	} else if word == "\t" {
		spaceW := measureWord(" ", m.size, a.Metrics, m.slot, m.letterSpacing) + m.wordSpacing
		if spaceW < 0 {
			spaceW = 0
		}
		width = float32(tabSpaces) * spaceW
	}
	return width
}

func firstLineBreakingEligible(s *style.ComputedStyle, words []string, fontSize float32, a *Arena, slot frame.FontSlot, letterSpacing float32) bool {
	if s == nil || s.WordBreak == "break-all" {
		return false
	}
	for _, word := range words {
		if strings.ContainsFunc(word, cjkBreakRune) || strings.ContainsFunc(word, softBreakRune) {
			return false
		}
		if word != " " && word != "\n" && measureWord(word, fontSize, a.Metrics, slot, letterSpacing) > maxWordFragment {
			return false
		}
	}
	return true
}

func trimTrailingSpaces(a *Arena, lb *lineBox) {
	for len(lb.runs) > 0 {
		last := lb.runs[len(lb.runs)-1]
		if !isSpaceWord(last.text) {
			return
		}
		if s := a.Get(last.obj).Style; s != nil {
			switch s.WhiteSpace {
			case style.WhiteSpacePre, style.WhiteSpacePrewrite, style.WhiteSpacePreline:
				return
			}
		}
		lb.w -= last.w
		lb.trailing = append(lb.trailing, last)
		lb.runs = lb.runs[:len(lb.runs)-1]
	}
}

func balanceLines(a *Arena, lines []lineBox, contentW float32) []lineBox {
	if len(lines) <= 1 || len(lines) > 10 || contentW <= 0 {
		return lines
	}
	var allRuns []textRun
	totalW := float32(0)
	for _, l := range lines {
		allRuns = append(allRuns, l.runs...)
		for i := len(l.trailing) - 1; i >= 0; i-- {
			allRuns = append(allRuns, l.trailing[i])
			totalW += l.trailing[i].w
		}
		totalW += l.w
	}
	targetW := totalW / float32(len(lines))
	var newLines []lineBox
	var cur lineBox
	curH := lines[0].h
	for _, r := range allRuns {
		if cur.w > 0 && len(cur.runs) > 0 && cur.w+r.w > targetW*1.15 && len(newLines) < len(lines)-1 {
			trimTrailingSpaces(a, &cur)
			newLines = append(newLines, cur)
			cur = lineBox{h: curH}
			if isSpaceWord(r.text) {
				continue
			}
		}
		cur.runs = append(cur.runs, r)
		cur.w += r.w
		if r.lineH > cur.h {
			cur.h = r.lineH
		}
	}
	if len(cur.runs) > 0 {
		trimTrailingSpaces(a, &cur)
		newLines = append(newLines, cur)
	}
	if len(newLines) == len(lines) {
		return newLines
	}
	return lines
}
