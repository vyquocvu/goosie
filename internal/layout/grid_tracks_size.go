package layout

import (
	"sort"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

func parseGridTrack(tok string, fontSize, inlineSize, viewportW, viewportH float32) gridTrack {
	tok = strings.TrimSpace(tok)
	if strings.HasPrefix(tok, "minmax(") {
		inner := strings.TrimSuffix(strings.TrimPrefix(tok, "minmax("), ")")
		if parts := splitTopLevel(inner); len(parts) == 2 {
			lo := parseGridTrack(strings.TrimSpace(parts[0]), fontSize, inlineSize, viewportW, viewportH)
			hi := parseGridTrack(strings.TrimSpace(parts[1]), fontSize, inlineSize, viewportW, viewportH)
			t := gridTrack{min: lo.min, max: -1}
			switch {
			case hi.fr > 0:
				t.fr = hi.fr
			case hi.min >= 0:
				t.max = hi.min
				t.content = true
				t.fill = !hi.content
			case hi.stretchAuto:
				t.content = true
				t.stretchAuto = true
			}
			return t
		}
	}
	if strings.HasPrefix(tok, "fit-content(") {
		inner := strings.TrimSuffix(strings.TrimPrefix(tok, "fit-content("), ")")
		if maxLen, ok := gridLen(inner, fontSize, inlineSize, viewportW, viewportH); ok {
			return gridTrack{min: -1, max: maxLen, content: true}
		}
	}
	if tok == "auto" {
		return gridTrack{min: -1, max: -1, stretchAuto: true}
	}
	if tok == "min-content" || tok == "max-content" {
		return gridTrack{min: -1, max: -1, content: true}
	}
	if strings.HasSuffix(tok, "fr") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(tok, "fr"), 32); err == nil && f > 0 {
			return gridTrack{min: -1, max: -1, fr: float32(f)}
		}
		return gridTrack{min: -1, max: -1}
	}
	if f, ok := gridLen(tok, fontSize, inlineSize, viewportW, viewportH); ok {
		return gridTrack{min: f, max: -1}
	}
	return gridTrack{min: -1, max: -1}
}

func gridLen(s string, fontSize, inlineSize, viewportW, viewportH float32) (float32, bool) {
	return style.ResolveGridTrackLength(s, fontSize, inlineSize, viewportW, viewportH)
}

func splitGridTracks(v string) []string {
	var out []string
	depth := 0
	brackets := 0
	start := 0
	flush := func(end int) {
		if s := strings.TrimSpace(v[start:end]); s != "" {
			out = append(out, s)
		}
	}
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '[':
			brackets++
		case ']':
			if brackets > 0 {
				brackets--
			}
		case ' ', '\t', '\n', ',':
			if depth == 0 && brackets == 0 {
				flush(i)
				start = i + 1
			}
		}
	}
	flush(len(v))
	return out
}

func splitTopLevel(v string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(v[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(v[start:]))
}

func expandAutoTracks(tracks []gridTrack, avail, gap float32) []gridTrack {
	start := -1
	end := -1
	for i, t := range tracks {
		if t.autoRepeat {
			if start < 0 {
				start = i
			}
			end = i + 1
		} else if start >= 0 {
			break
		}
	}
	if start < 0 {
		return tracks
	}
	repeatSlice := tracks[start:end]
	var groupMin float32
	for i, t := range repeatSlice {
		m := t.min
		if m <= 0 {
			m = 1
		}
		groupMin += m
		if i > 0 {
			groupMin += gap
		}
	}
	if groupMin <= 0 {
		groupMin = 1
	}
	n := int((avail + gap) / (groupMin + gap))
	if n < 1 {
		n = 1
	}
	out := make([]gridTrack, 0, len(tracks)-len(repeatSlice)+n*len(repeatSlice))
	out = append(out, tracks[:start]...)
	for i := 0; i < n; i++ {
		for _, t := range repeatSlice {
			o := t
			o.autoRepeat = false
			out = append(out, o)
		}
	}
	return append(out, tracks[end:]...)
}

func autoTracks(n int) []gridTrack {
	out := make([]gridTrack, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, gridTrack{min: -1, max: -1})
	}
	return out
}

func gridColumnFlow(flow string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(flow)), "column")
}

func implicitTracks(specs []gridTrack, n int) []gridTrack {
	out := make([]gridTrack, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, implicitTrack(specs, i))
	}
	return out
}

func implicitTrack(specs []gridTrack, i int) gridTrack {
	if len(specs) == 0 {
		return gridTrack{min: -1, max: -1}
	}
	if i < 0 {
		i = 0
	}
	return specs[i%len(specs)]
}

func trackNeedsContentSize(t gridTrack) bool {
	if t.fr > 0 {
		return false
	}
	if t.content {
		return t.max < 0 || t.min < 0
	}
	return t.min < 0
}

func measureAutoCols(a *Arena, items []gridItem, cols []gridTrack) []float32 {
	needed := false
	for _, t := range cols {
		if trackNeedsContentSize(t) {
			needed = true
			break
		}
	}
	if !needed {
		return nil
	}
	out := make([]float32, len(cols))

	measured := make(map[ObjectID]bool)

	for i := range items {
		p := &items[i]
		if p.colSpan != 1 || p.col < 0 || p.col >= len(cols) {
			continue
		}
		if !trackNeedsContentSize(cols[p.col]) {
			continue
		}

		if measured[p.id] {
			continue
		}
		measured[p.id] = true

		if w := gridItemMaxContentW(a, p.id); w > out[p.col] {
			out[p.col] = w
		}
	}
	return out
}

func gridItemMaxContentW(a *Arena, id ObjectID) float32 {
	state := setPctBase(a, -1, -1)
	defer restorePctBase(a, state)
	it := a.Get(id)
	if it.Style != nil && resolveBoxWidth(a, it.Style, maxFlexMeasureWidth) < 0 && blockifiesChildren(it.Style) {
		ubw := it.Style.UsedBorderWidths()
		pL := pctLen(a, it.Style.PaddingLeft, maxFlexMeasureWidth)
		pR := pctLen(a, it.Style.PaddingRight, maxFlexMeasureWidth)
		mLeft, mRight := marginPctLen(a, it.Style.MarginLeft, -1), marginPctLen(a, it.Style.MarginRight, -1)
		if it.Style.MarginLeftAuto {
			mLeft = 0
		}
		if it.Style.MarginRightAuto {
			mRight = 0
		}
		return pL + pR + ubw[3] + ubw[1] + mLeft + mRight
	}
	blockInto(a, id, maxFlexMeasureWidth)
	it = a.Get(id)
	if it.W <= 0 {
		it.W = maxFlexMeasureWidth - it.PaddingLeft - it.PaddingRight - it.BorderLeft - it.BorderRight
		it = a.Get(id)
	}
	contentW := float32(-1)
	if resolveBoxWidth(a, it.Style, maxFlexMeasureWidth) >= 0 {
		contentW = it.W
	} else if !blockifiesChildren(it.Style) {
		clearInlineLaidOut(a, id)
		inlineInto(a, id)
		it = a.Get(id)
		if srcX, right, ok := inlineExtent(a, id); ok {
			contentW = right - srcX
		} else if w := itemMaxContentW(a, id); w > 0 {
			contentW = w
		}
	}
	if contentW < 0 {
		contentW = 0
	}
	clearInlineLaidOut(a, id)
	mLeft, mRight := marginPctLen(a, it.Style.MarginLeft, -1), marginPctLen(a, it.Style.MarginRight, -1)
	if it.Style.MarginLeftAuto {
		mLeft = 0
	}
	if it.Style.MarginRightAuto {
		mRight = 0
	}
	return contentW + it.PaddingLeft + it.PaddingRight + it.BorderLeft + it.BorderRight + mLeft + mRight
}

func gridMaxContentW(a *Arena, id ObjectID) float32 {
	obj := a.Get(id)
	if obj == nil || obj.Style == nil {
		return 0
	}
	s := obj.Style
	_, areaCols, areas := parseGridAreas(s.GridTemplateAreas)
	autoColSpecs := parseGridTracks(s.GridAutoColumns, s.FontSize, 0, a.ViewportW, a.ViewportH)
	cols, colLines := parseGridTracksAndLines(s.GridTemplateColumns, s.FontSize, 0, a.ViewportW, a.ViewportH)
	rowSpecs, rowLines := parseGridTracksAndLines(s.GridTemplateRows, s.FontSize, 0, a.ViewportW, a.ViewportH)
	explicitCols := len(cols)
	switch {
	case len(cols) == 0:
		cols = implicitTracks(autoColSpecs, max(areaCols, 1))
	case areaCols > len(cols):
		for i := len(cols); i < areaCols; i++ {
			cols = append(cols, implicitTrack(autoColSpecs, i-explicitCols))
		}
	}
	cols = expandAutoTracks(cols, 0, s.ColumnGap)
	items := collectGridItems(a, id, obj.X+obj.BorderLeft+obj.PaddingLeft, obj.Y+obj.BorderTop+obj.PaddingTop, s, areas, colLines, rowLines, len(cols), len(rowSpecs))
	if len(items) == 0 {
		return 0
	}
	if gridColumnFlow(s.GridAutoFlow) {
		maxCol, _ := autoPlaceGridItemsColumn(items, max(len(rowSpecs), 1))
		for i := len(cols); i <= maxCol; i++ {
			cols = append(cols, implicitTrack(autoColSpecs, i-explicitCols))
		}
	} else {
		autoPlaceGridItems(items, len(cols))
	}
	nCols := len(cols)
	for _, p := range items {
		if end := p.col + p.colSpan; end > nCols {
			nCols = end
		}
	}
	sizes := make([]float32, nCols)
	for i := range sizes {
		if i >= len(cols) {
			continue
		}
		t := cols[i]
		switch {
		case t.max > 0 && t.fill:
			floor := t.max
			if t.min > floor {
				floor = t.min
			}
			sizes[i] = floor
		case t.min > 0:
			sizes[i] = t.min
		}
	}
	var spanning []gridItem
	for _, p := range items {
		if p.col < 0 || p.col >= nCols {
			continue
		}
		if p.colSpan > 1 {
			spanning = append(spanning, p)
			continue
		}
		if w := gridItemMaxContentW(a, p.id); w > sizes[p.col] {
			sizes[p.col] = w
		}
	}
	sort.SliceStable(spanning, func(i, j int) bool { return spanning[i].colSpan < spanning[j].colSpan })
	for _, p := range spanning {
		last := p.col + p.colSpan - 1
		if last >= nCols {
			last = nCols - 1
		}
		cur := gapsOf(s.ColumnGap, last-p.col+1)
		for c := p.col; c <= last; c++ {
			cur += sizes[c]
		}
		if w := gridItemMaxContentW(a, p.id); w > cur {
			sizes[last] += w - cur
		}
	}
	for i := 0; i < len(cols) && i < nCols; i++ {
		limit := cols[i].max
		if limit <= 0 || cols[i].fill || sizes[i] <= limit {
			continue
		}
		floor := limit
		if cols[i].min > floor {
			floor = cols[i].min
		}
		sizes[i] = floor
	}
	total := gapsOf(s.ColumnGap, nCols)
	for _, w := range sizes {
		total += w
	}
	return total
}
