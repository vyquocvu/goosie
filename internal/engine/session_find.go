package engine

import (
	"math"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/layout"
)

type Match struct {
	X0, Y0, X1, Y1 float32
}

const maxFindMatches = 1000

type findMark struct {
	key   layout.BoxKey
	rect  Match
	match int
}

func (s *Session) Find(query string) []Match {
	matches, _ := s.find(query, false)
	return matches
}

func (s *Session) FindWithCase(query string, caseSensitive bool) []Match {
	matches, _ := s.find(query, caseSensitive)
	return matches
}

func (s *Session) WindowFind(query string, caseSensitive, preventScroll bool) bool {
	if query == "" {
		return false
	}
	matches, ready := s.find(query, caseSensitive)
	if !ready {
		if s.jsRT != nil {
			return s.jsRT.FindText(query, caseSensitive, preventScroll)
		}
		return false
	}
	if len(matches) == 0 {
		s.SetFindActive(-1)
		return false
	}
	s.SetFindActive(0)
	if !preventScroll && s.jsRT != nil {
		_, vh := s.Viewport()
		y := float64(matches[0].Y0) - float64(vh)/4
		if y < 0 {
			y = 0
		}
		s.jsRT.SetWindowScrollY(y)
	}
	return true
}

func (s *Session) find(query string, caseSensitive bool) ([]Match, bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.findMarks = nil
	s.findActive = 0
	if s.Arena == nil || strings.TrimSpace(query) == "" {
		return nil, s.Arena != nil
	}
	q := query
	if !caseSensitive {
		q = strings.ToLower(query)
	}

	objs := s.Arena.Objects
	var matches []Match
	var marks []findMark
	var run []*layout.Object

	flushRun := func() {
		if len(matches) >= maxFindMatches || len(run) == 0 {
			run = run[:0]
			return
		}
		var words []*layout.Object
		for _, o := range run {
			if strings.TrimSpace(o.TextContent()) != "" {
				words = append(words, o)
			}
		}
		run = run[:0]
		if len(words) == 0 {
			return
		}
		texts := make([]string, len(words))
		off := make([]int, len(words))
		pos := 0
		for i, o := range words {
			texts[i] = o.TextContent()
			if !caseSensitive {
				texts[i] = strings.ToLower(o.TextContent())
			}
			off[i] = pos
			pos += len(texts[i]) + 1
		}
		joined := strings.Join(texts, " ")
		for at := 0; len(matches) < maxFindMatches; {
			idx := strings.Index(joined[at:], q)
			if idx < 0 {
				break
			}
			start := at + idx
			rect, first := matchRect(words, off, start, start+len(q))
			marks = append(marks, findMark{key: words[first].Key, rect: rect, match: len(matches)})
			matches = append(matches, rect)
			at = start + 1
		}
	}

	var walk func(layout.ObjectID)
	walk = func(id layout.ObjectID) {
		if id == 0 || int(id) >= len(objs) {
			return
		}
		obj := &objs[id]
		if obj.Node != nil && obj.Node.Type == dom.NodeText {
			if x0, y0, x1, y1 := obj.BorderRect(); x0 < x1 && y0 < y1 {
				if len(run) > 0 && run[len(run)-1].Parent != obj.Parent {
					flushRun()
				}
				run = append(run, obj)
			}
		}
		for k := obj.FirstKid; k != 0; k = objs[k].NextSibling {
			walk(k)
		}
	}
	walk(1)
	flushRun()
	s.findMarks = marks
	return matches, true
}

func (s *Session) SetFindActive(index int) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if index < 0 || index >= len(s.findMarks) {
		s.findActive = -1
		return
	}
	s.findActive = index
}

func (s *Session) ClearFind() {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.findMarks = nil
	s.findActive = 0
}

func (s *Session) clearValidationBubbleLocked() {
	s.validationAnchor = nil
	s.validationMessage = ""
}

func (s *Session) dismissValidationBubble() {
	s.opMu.Lock()
	s.clearValidationBubbleLocked()
	s.opMu.Unlock()
}

func (s *Session) SelectionBounds() (frame.Rect, bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	words, from, to, ok := s.selCoverage()
	if !ok || len(words) == 0 {
		return frame.Rect{}, false
	}
	if from.word < 0 {
		from.word = 0
	}
	if to.word >= len(words) {
		to.word = len(words) - 1
	}
	if from.word > to.word {
		return frame.Rect{}, false
	}
	first := true
	var x0, y0, x1, y1 float32
	for i := from.word; i <= to.word; i++ {
		cx0, cy0, cx1, cy1 := words[i].ContentRect()
		if first || cx0 < x0 {
			x0 = cx0
		}
		if first || cy0 < y0 {
			y0 = cy0
		}
		if first || cx1 > x1 {
			x1 = cx1
		}
		if first || cy1 > y1 {
			y1 = cy1
		}
		first = false
	}
	if x1 <= x0 || y1 <= y0 {
		return frame.Rect{}, false
	}
	return frame.Rect4(int32(math.Floor(float64(x0))), int32(math.Floor(float64(y0))),
		int32(math.Ceil(float64(x1))), int32(math.Ceil(float64(y1)))), true
}

func (s *Session) ScrollToID(targetID string) float32 {
	if s.Arena == nil || targetID == "" {
		return 0
	}

	objs := s.Arena.Objects
	var walk func(layout.ObjectID)
	foundY := float32(0)

	walk = func(objID layout.ObjectID) {
		if objID == 0 || int(objID) >= len(objs) {
			return
		}
		obj := &objs[objID]

		if obj.Node != nil {
			for _, attr := range obj.Node.Attr {
				if strings.EqualFold(attr.Name, "id") && attr.Value == targetID {
					_, y, _, _ := obj.BorderRect()
					if y > 0 {
						foundY = y
					}
					return
				}
			}
		}

		if foundY == 0 {
			for k := obj.FirstKid; k != 0 && foundY == 0; k = objs[k].NextSibling {
				walk(k)
			}
		}
	}

	walk(1)
	return foundY
}

func matchRect(words []*layout.Object, off []int, start, end int) (Match, int) {
	first, last := 0, len(words)-1
	for i := range words {
		if off[i] <= start {
			first = i
		}
		if off[i] < end {
			last = i
		}
	}
	x0, y0, x1, y1 := words[first].BorderRect()
	if first == last {
		if w := len(words[first].TextContent()); w > 0 {
			sx := x0 + (x1-x0)*float32(start-off[first])/float32(w)
			ex := x0 + (x1-x0)*float32(end-off[first])/float32(w)
			return Match{X0: sx, Y0: y0, X1: ex, Y1: y1}, first
		}
		return Match{X0: x0, Y0: y0, X1: x1, Y1: y1}, first
	}
	lx0, ly0, lx1, ly1 := words[last].BorderRect()
	if w := len(words[first].TextContent()); w > 0 {
		x0 = x0 + (x1-x0)*float32(start-off[first])/float32(w)
	}
	if w := len(words[last].TextContent()); w > 0 {
		x1 = lx0 + (lx1-lx0)*float32(end-off[last])/float32(w)
	} else {
		x1 = lx1
	}
	top, bot := y0, y1
	if ly0 < top {
		top = ly0
	}
	if ly1 > bot {
		bot = ly1
	}
	return Match{x0, top, x1, bot}, first
}

func parentObj(objs []layout.Object, o *layout.Object) *layout.Object {
	if o.Parent == 0 || int(o.Parent) >= len(objs) {
		return nil
	}
	return &objs[o.Parent]
}
