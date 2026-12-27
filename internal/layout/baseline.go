package layout

import (
	"sort"
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

type flexBaseline int

const (
	flexBaselineNone flexBaseline = iota
	flexBaselineFirst
	flexBaselineLast
)

type baselineGroup struct {
	ascent  float32
	descent float32
	any     bool
}

func (g *baselineGroup) add(asc, desc float32) {
	if !g.any {
		g.ascent, g.descent, g.any = asc, desc, true
		return
	}
	if asc > g.ascent {
		g.ascent = asc
	}
	if desc > g.descent {
		g.descent = desc
	}
}

func flexAlignName(s *style.ComputedStyle, alignItems string) string {
	v := ""
	if s != nil {
		v = strings.TrimSpace(strings.ToLower(s.AlignSelf))
	}
	if v == "" || v == "auto" {
		v = strings.TrimSpace(strings.ToLower(alignItems))
	}
	for _, p := range []string{"safe ", "unsafe "} {
		if strings.HasPrefix(v, p) {
			v = strings.TrimSpace(strings.TrimPrefix(v, p))
		}
	}
	return v
}

func flexBaselineKind(align string) flexBaseline {
	switch align {
	case "baseline", "first baseline":
		return flexBaselineFirst
	case "last baseline":
		return flexBaselineLast
	}
	return flexBaselineNone
}

func baselineAscentDescent(base, boxSize, mStart, mEnd float32, startPositive bool) (float32, float32) {
	if startPositive {
		return base + mStart, boxSize - base + mEnd
	}
	return boxSize - base + mStart, base + mEnd
}

func objectBaseline(a *Arena, id ObjectID, last bool) (float32, bool) {
	k := a.Get(id)
	if k.Style == nil || k.Style.Display == style.DisplayNone {
		return 0, false
	}
	overflow := k.Style.OverflowX != style.OverflowVisible || k.Style.OverflowY != style.OverflowVisible
	clamp := func(v float32) float32 {
		if !overflow {
			return v
		}
		if v < 0 {
			return 0
		}
		if v > k.BorderH() {
			return k.BorderH()
		}
		return v
	}
	if k.Style.ColumnCount >= 2 && writingSide(k.Style) == 0 {
		if v, ok := multicolBaselineOffset(a, id, last, false); ok {
			return clamp(v), true
		}
	}
	if k.Style.Display == style.DisplayInlineBlock {
		direct := false
		for kid := k.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			c := a.Get(kid)
			if c.Style == nil || c.Style.Display == style.DisplayNone || isOutOfFlow(c.Style) {
				continue
			}
			if c.Node != nil && c.Node.Text() && strings.TrimSpace(c.Node.DataContent) == "" {
				continue
			}
			if !isBlock(c) || c.flags&flagAnonymous != 0 || atomicInlineLevel(c.Style) {
				direct = true
				break
			}
		}
		if !direct {
			if k.W == 0 && k.H == 0 {
				return 0, false
			}
			return clamp(k.BorderH()), true
		}
	}
	if last && k.flags&flagHasLastBaseline != 0 {
		return clamp(k.LastBaseline), true
	}
	if !last && k.flags&flagHasBaseline != 0 {
		return clamp(k.Baseline), true
	}
	if k.Style.Display == style.DisplayTable || k.Style.Display == style.DisplayInlineTable {
		if v, ok := tableBaselineOffset(a, id, last); ok {
			return clamp(v), true
		}
	}
	if (k.Style.Display == style.DisplayGrid || k.Style.Display == style.DisplayInlineGrid) && writingSide(k.Style) == 0 {
		if v, ok := gridBaselineOffset(a, id, last); ok {
			return clamp(v), true
		}
	}
	if k.Node != nil && k.Node.Text() {
		if strings.TrimSpace(k.Node.DataContent) == "" {
			return 0, false
		}
		asc, _, _ := fontHeights(a.Metrics, k.Style.FontSize, k.Style.FontSlot(), k.Style.LineHeight)
		return clamp(asc), true
	}
	kids := make([]ObjectID, 0, 4)
	for kid := k.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		c := a.Get(kid)
		if c.Style == nil || c.Style.Display == style.DisplayNone || isOutOfFlow(c.Style) {
			continue
		}
		if isFieldsetLegend(k, c) {
			continue
		}
		if k.Style.Display == style.DisplayInlineBlock && isBlock(c) && c.flags&flagAnonymous == 0 && !atomicInlineLevel(c.Style) {
			continue
		}
		kids = append(kids, kid)
	}
	if k.Style.Display == style.DisplayFlex || k.Style.Display == style.DisplayInlineFlex {
		kids = flexBaselineCandidates(a, k, kids, last)
		if writingSide(k.Style) == 0 && (k.Style.FlexDirection == style.FlexRow || k.Style.FlexDirection == style.FlexRowReverse) {
			wantKind := flexBaselineFirst
			if last {
				wantKind = flexBaselineLast
			}
			for pass := 0; pass < 2; pass++ {
				kind := wantKind
				if pass == 1 {
					kind = flexBaselineFirst
					if wantKind == flexBaselineFirst {
						kind = flexBaselineLast
					}
				}
				for _, kid := range kids {
					c := a.Get(kid)
					if flexBaselineKind(flexAlignName(c.Style, k.Style.AlignItems)) != kind {
						continue
					}
					if o, ok := objectBaseline(a, kid, kind == flexBaselineLast); ok {
						return clamp(c.Y - k.Y + o), true
					}
				}
			}
		}
	}
	var off float32
	found := false
	hasKids := len(kids) > 0
	for _, kid := range kids {
		c := a.Get(kid)
		o, ok := objectBaseline(a, kid, last)
		if !ok {
			continue
		}
		off, found = c.Y-k.Y+o, true
		if !last {
			break
		}
	}
	if !found && overflow {
		if last {
			return 0, true
		}
		return k.BorderH(), true
	}
	if !found && !hasKids {
		if k.W == 0 && k.H == 0 {
			return 0, false
		}
		return k.BorderH(), true
	}
	return clamp(off), found
}

func gridBaselineKids(a *Arena, id ObjectID) []ObjectID {
	k := a.Get(id)
	var kids []ObjectID
	for kid := k.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		c := a.Get(kid)
		if c.Style == nil || c.Style.Display == style.DisplayNone || isOutOfFlow(c.Style) {
			continue
		}
		if c.Node != nil && !c.Node.Element() {
			continue
		}
		if isCollapsedFlexText(c) || anonymousOnlyWhitespace(a, kid) {
			continue
		}
		if isFieldsetLegend(k, c) {
			continue
		}
		kids = append(kids, kid)
	}
	return kids
}

func gridBaselineOffset(a *Arena, id ObjectID, last bool) (float32, bool) {
	k := a.Get(id)
	kids := gridBaselineKids(a, id)
	if len(kids) == 0 {
		return 0, false
	}
	targetRow := a.Get(kids[0]).GridRow
	for _, kid := range kids {
		r := a.Get(kid).GridRow
		if !last && r < targetRow {
			targetRow = r
		} else if last {
			end := r + a.Get(kid).GridRowSpan - 1
			if end > targetRow {
				targetRow = end
			}
		}
	}
	if last {
		first := true
		for _, kid := range kids {
			c := a.Get(kid)
			if c.GridRow+c.GridRowSpan-1 == targetRow && first {
				targetRow = c.GridRow
				first = false
			}
		}
	}
	inRow := func(kid ObjectID) bool {
		c := a.Get(kid)
		return c.GridRow <= targetRow && targetRow < c.GridRow+maxInt(c.GridRowSpan, 1)
	}
	best := float32(0)
	found := false
	for _, kid := range kids {
		if !inRow(kid) {
			continue
		}
		c := a.Get(kid)
		if flexBaselineKind(flexAlignName(c.Style, k.Style.AlignItems)) == flexBaselineNone {
			continue
		}
		off, ok := objectBaseline(a, kid, last)
		if !ok {
			continue
		}
		v := c.Y - k.Y + off
		if !found || v > best {
			best, found = v, true
		}
	}
	if found {
		return best, true
	}
	var pick ObjectID
	for _, kid := range kids {
		if !inRow(kid) {
			continue
		}
		pick = kid
		if !last {
			break
		}
	}
	if pick == 0 {
		return 0, false
	}
	c := a.Get(pick)
	off, ok := objectBaseline(a, pick, last)
	if !ok {
		return 0, false
	}
	return c.Y - k.Y + off, true
}

func gridBlockBaselineOffset(a *Arena, id ObjectID, last bool) (float32, bool) {
	k := a.Get(id)
	kids := gridBaselineKids(a, id)
	if len(kids) == 0 {
		return 0, false
	}
	side := writingSide(k.Style)
	targetRow := a.Get(kids[0]).GridRow
	if last {
		bestEnd := a.Get(kids[0]).GridRow + a.Get(kids[0]).GridRowSpan - 1
		for _, kid := range kids {
			c := a.Get(kid)
			if end := c.GridRow + c.GridRowSpan - 1; end > bestEnd {
				bestEnd = end
			}
		}
		targetRow = bestEnd
		for _, kid := range kids {
			c := a.Get(kid)
			if c.GridRow+c.GridRowSpan-1 == bestEnd {
				targetRow = c.GridRow
				break
			}
		}
	} else {
		for _, kid := range kids {
			if r := a.Get(kid).GridRow; r < targetRow {
				targetRow = r
			}
		}
	}
	offsetRow := targetRow
	if side == 2 {
		if last {
			offsetRow = a.Get(kids[0]).GridRow
			for _, kid := range kids {
				if r := a.Get(kid).GridRow; r < offsetRow {
					offsetRow = r
				}
			}
		} else {
			bestEnd := a.Get(kids[0]).GridRow + a.Get(kids[0]).GridRowSpan - 1
			for _, kid := range kids {
				c := a.Get(kid)
				if end := c.GridRow + c.GridRowSpan - 1; end > bestEnd {
					bestEnd = end
				}
			}
			offsetRow = bestEnd
			for _, kid := range kids {
				c := a.Get(kid)
				if c.GridRow+c.GridRowSpan-1 == bestEnd {
					offsetRow = c.GridRow
					break
				}
			}
		}
	}
	inRow := func(kid ObjectID) bool {
		c := a.Get(kid)
		return c.GridRow <= targetRow && targetRow < c.GridRow+maxInt(c.GridRowSpan, 1)
	}
	inset := k.BorderLeft + k.PaddingLeft
	if side == 2 {
		inset = k.BorderRight + k.PaddingRight
	}
	trackSize := float32(0)
	trackOffset := float32(0)
	if targetRow >= 0 && targetRow < len(k.GridRows) {
		trackSize = k.GridRows[targetRow]
		gap := k.Style.RowGap
		prefix := float32(0)
		total := float32(0)
		for i, sz := range k.GridRows {
			total += sz
			if i < len(k.GridRows)-1 {
				total += gap
			}
			if i < offsetRow {
				prefix += sz + gap
			}
		}
		if side == 2 && k.W > total {
			total = k.W
		}
		if side == 2 {
			offsetSize := trackSize
			if offsetRow >= 0 && offsetRow < len(k.GridRows) {
				offsetSize = k.GridRows[offsetRow]
			}
			trackOffset = total - prefix - offsetSize
		} else {
			trackOffset = prefix
		}
	}
	baseOf := func(kid ObjectID) (float32, bool) {
		off, ok := blockBaselineOffset(a, kid, last)
		if !ok {
			return synthesizedBlockBaseline(a.Get(kid).Style, a.Get(kid).BorderW(), last), true
		}
		return off, true
	}
	contentBlockSize := func(kid ObjectID) float32 {
		c := a.Get(kid)
		lo, hi := c.X, c.X+c.BorderW()
		found := false
		for g := c.FirstKid; g != 0; g = a.Get(g).NextSibling {
			gc := a.Get(g)
			if gc.Style == nil || gc.Style.Display == style.DisplayNone || isOutOfFlow(gc.Style) {
				continue
			}
			if !found || gc.X < lo {
				lo = gc.X
			}
			if !found || gc.X+gc.BorderW() > hi {
				hi = gc.X + gc.BorderW()
			}
			found = true
		}
		if !found {
			return c.BorderW()
		}
		if side == 2 {
			return c.X + c.BorderW() - lo
		}
		return hi - c.X
	}
	var participants []ObjectID
	for _, kid := range kids {
		if !inRow(kid) {
			continue
		}
		if flexBaselineKind(flexAlignName(a.Get(kid).Style, k.Style.AlignItems)) != flexBaselineNone {
			participants = append(participants, kid)
		}
	}
	if len(participants) > 0 {
		lastAligned := false
		for _, kid := range participants {
			if flexBaselineKind(flexAlignName(a.Get(kid).Style, k.Style.AlignItems)) == flexBaselineLast {
				lastAligned = true
				break
			}
		}
		var within float32
		if lastAligned {
			maxDesc := float32(0)
			for _, kid := range participants {
				off, _ := blockBaselineOffset(a, kid, true)
				if d := contentBlockSize(kid) - off; d > maxDesc {
					maxDesc = d
				}
			}
			within = trackSize - maxDesc
		} else {
			within = 0
			for _, kid := range participants {
				off, _ := baseOf(kid)
				if off > within {
					within = off
				}
			}
		}
		return inset + trackOffset + within, true
	}
	var pick ObjectID
	for _, kid := range kids {
		if !inRow(kid) {
			continue
		}
		pick = kid
		if !last {
			break
		}
	}
	if pick == 0 {
		return 0, false
	}
	off, _ := baseOf(pick)
	within := off
	align := flexAlignName(a.Get(pick).Style, k.Style.AlignItems)
	if trackSize > 0 {
		switch align {
		case "flex-end", "end", "self-end":
			within = trackSize - a.Get(pick).BorderW() + off
		case "center":
			within = (trackSize-a.Get(pick).BorderW())/2 + off
		}
	}
	return inset + trackOffset + within, true
}

func maxInt(v, other int) int {
	if v > other {
		return v
	}
	return other
}

func tableCellEmpty(a *Arena, id ObjectID) bool {
	for kid := a.Get(id).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		c := a.Get(kid)
		if c.Style == nil || c.Style.Display == style.DisplayNone || isOutOfFlow(c.Style) {
			continue
		}
		if c.Node != nil && c.Node.Text() && strings.TrimSpace(c.Node.DataContent) == "" {
			continue
		}
		return false
	}
	return true
}

func tableCellBaselineAligned(a *Arena, cellID ObjectID, rowID ObjectID) bool {
	return cellVAClass(a.Get(cellID).Style, a.Get(rowID).Style) == cellVABaseline
}

func tableCellFirstBaseline(a *Arena, id ObjectID) (float32, bool) {
	o := a.Get(id)
	if tableCellEmpty(a, id) {
		return o.BorderH() - o.BorderBottom - o.PaddingBottom, true
	}
	return objectBaseline(a, id, false)
}

func tableBaselineOffset(a *Arena, id ObjectID, last bool) (float32, bool) {
	k := a.Get(id)
	var rows []tableRow
	collectRows(a, id, &rows)
	if len(rows) == 0 {
		return k.BorderH(), true
	}
	row := rows[0]
	if last {
		row = rows[len(rows)-1]
	}
	rowObj := a.Get(row.id)
	if len(row.cells) == 0 {
		return rowObj.Y - k.Y, true
	}
	aligned := make([]ObjectID, 0, len(row.cells))
	for _, cid := range row.cells {
		if tableSpan(a, cid, "rowspan") > 1 {
			continue
		}
		if tableCellBaselineAligned(a, cid, row.id) {
			aligned = append(aligned, cid)
		}
	}
	best := float32(0)
	found := false
	if len(aligned) > 0 {
		for _, cid := range aligned {
			base, ok := tableCellFirstBaseline(a, cid)
			if !ok {
				continue
			}
			off := a.Get(cid).Y - rowObj.Y + base
			if !found || off > best {
				best, found = off, true
			}
		}
	}
	if !found {
		for _, cid := range row.cells {
			if tableSpan(a, cid, "rowspan") > 1 {
				continue
			}
			c := a.Get(cid)
			off := c.Y - rowObj.Y + c.BorderH() - c.BorderBottom - c.PaddingBottom
			if !found || off > best {
				best, found = off, true
			}
		}
	}
	if !found {
		best = rowObj.H
	}
	return rowObj.Y - k.Y + best, true
}

func tableBlockBaselineOffset(a *Arena, id ObjectID, last bool) (float32, bool) {
	k := a.Get(id)
	side := writingSide(k.Style)
	var rows []tableRow
	collectRows(a, id, &rows)
	if len(rows) == 0 {
		return synthesizedBlockBaseline(k.Style, k.BorderW(), last), true
	}
	colCount := 0
	cells := buildTableGrid(a, rows, &colCount)
	if colCount == 0 {
		return synthesizedBlockBaseline(k.Style, k.BorderW(), last), true
	}
	targetCol := 0
	if side == 2 {
		targetCol = colCount - 1
		if last {
			targetCol = 0
		}
	} else if last {
		targetCol = colCount - 1
	}
	var colCells []tableCell
	for _, c := range cells {
		if c.col == targetCol && c.row >= 0 && c.row < len(rows) {
			colCells = append(colCells, c)
		}
	}
	if len(colCells) == 0 {
		return synthesizedBlockBaseline(k.Style, k.BorderW(), last), true
	}
	anyAligned := false
	for _, c := range colCells {
		if tableCellBaselineAligned(a, c.id, rows[c.row].id) {
			anyAligned = true
			break
		}
	}
	captionExtent := float32(0)
	for kid := k.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		capObj := a.Get(kid)
		if capObj.Style == nil || capObj.Style.Display != style.DisplayTableCaption {
			continue
		}
		if strings.EqualFold(capObj.Style.CaptionSide, "bottom") {
			continue
		}
		captionExtent += capObj.MarginLeft + capObj.BorderW() + capObj.MarginRight
	}
	best := float32(0)
	found := false
	for _, c := range colCells {
		cell := a.Get(c.id)
		if anyAligned && !tableCellBaselineAligned(a, c.id, rows[c.row].id) {
			continue
		}
		var off float32
		if anyAligned && !tableCellEmpty(a, c.id) {
			base, ok := blockBaselineOffset(a, c.id, false)
			if !ok {
				continue
			}
			if side == 2 {
				off = k.X + k.BorderW() - (cell.X + cell.BorderW()) + base
			} else {
				off = cell.X - k.X + base
			}
		} else if side == 2 {
			off = k.X + k.BorderW() - (cell.X + cell.BorderLeft + cell.PaddingLeft)
		} else {
			off = cell.X - k.X + cell.BorderW() - cell.BorderRight - cell.PaddingRight
		}
		if !found || off > best {
			best, found = off, true
		}
	}
	if !found {
		return synthesizedBlockBaseline(k.Style, k.BorderW(), last), true
	}
	if side == 2 {
		return best - captionExtent, true
	}
	return best + captionExtent, true
}

type multicolSegKid struct {
	extent float32
	lead   float32
	base   float32
	has    bool
}

func multicolBaselineKid(a *Arena, kid ObjectID, last bool, vertical bool) (multicolSegKid, bool) {
	c := a.Get(kid)
	var out multicolSegKid
	if vertical {
		out.extent = c.MarginLeft + c.BorderW() + c.MarginRight
		if writingSide(c.Style) == 2 {
			out.lead = c.MarginRight
		} else {
			out.lead = c.MarginLeft
		}
		out.base, out.has = blockBaselineOffset(a, kid, last)
	} else {
		out.extent = c.MarginTop + c.BorderH() + c.MarginBottom
		out.lead = c.MarginTop
		out.base, out.has = objectBaseline(a, kid, last)
	}
	if out.extent < 0 {
		out.extent = 0
	}
	return out, true
}

func multicolBaselineSegment(seg []multicolSegKid, count int, start float32, last bool, consider func(float32)) float32 {
	if len(seg) == 0 {
		return 0
	}
	var lo, hi float64
	for _, kid := range seg {
		v := float64(kid.extent)
		hi += v
		if v > lo {
			lo = v
		}
	}
	for j := 0; j < 32 && hi-lo > 0.00001; j++ {
		mid := (hi + lo) / 2
		var height float64
		columns := 1
		for _, kid := range seg {
			v := float64(kid.extent)
			if height+v > mid {
				columns++
				height = 0
			}
			height += v
		}
		if columns > count {
			lo = mid
		} else {
			hi = mid
		}
	}
	col := 0
	var cursor, tallest float64
	for _, kid := range seg {
		v := float64(kid.extent)
		if col+1 < count && cursor+v > hi {
			col++
			cursor = 0
		}
		if kid.has {
			consider(start + float32(cursor) + kid.lead + kid.base)
		}
		cursor += v
		if cursor > tallest {
			tallest = cursor
		}
	}
	return float32(tallest)
}

func multicolBaselineOffset(a *Arena, id ObjectID, last bool, vertical bool) (float32, bool) {
	k := a.Get(id)
	s := k.Style
	if s == nil || s.ColumnCount < 2 || s.ColumnCount > 32 {
		return 0, false
	}
	var inset float32
	if vertical {
		if writingSide(s) == 2 {
			inset = k.BorderRight + k.PaddingRight
		} else {
			inset = k.BorderLeft + k.PaddingLeft
		}
	} else {
		inset = k.BorderTop + k.PaddingTop
	}
	best := float32(0)
	found := false
	consider := func(v float32) {
		if !found || (!last && v < best) || (last && v > best) {
			best, found = v, true
		}
	}
	cursor := inset
	var seg []multicolSegKid
	var maxStrip float32
	flush := func() {
		cursor += multicolBaselineSegment(seg, s.ColumnCount, cursor, last, consider)
		seg = nil
	}
	for kid := k.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		c := a.Get(kid)
		if c.Style == nil || c.Style.Display == style.DisplayNone || isOutOfFlow(c.Style) || isWhitespaceText(c) {
			continue
		}
		if c.Node == nil || !c.Node.Element() || c.Style.Display != style.DisplayBlock ||
			c.Style.Position != style.PositionStatic || c.Style.Float != style.FloatNone {
			return 0, false
		}
		mk, _ := multicolBaselineKid(a, kid, last, vertical)
		if c.Style.ColumnSpanAll {
			flush()
			if mk.has {
				consider(cursor + mk.lead + mk.base)
			}
			cursor += mk.extent
			continue
		}
		if mk.extent > maxStrip {
			maxStrip = mk.extent
		}
		seg = append(seg, mk)
	}
	flush()
	if vertical && writingSide(s) == 2 && found {
		best += maxStrip
	}
	return best, found
}

func flexBaselineLines(a *Arena, k *Object, kids []ObjectID) [][]ObjectID {
	if len(kids) == 0 || k.Style == nil {
		return nil
	}
	ordered := make([]ObjectID, len(kids))
	copy(ordered, kids)
	sort.SliceStable(ordered, func(i, j int) bool {
		return a.Get(ordered[i]).Style.Order < a.Get(ordered[j]).Style.Order
	})
	verticalMain := flexMainIsColumn(k.Style)
	wrap := k.Style.FlexWrap
	wraps := wrap == style.FlexWrapValue || wrap == style.FlexWrapReverse || wrap == style.FlexWrapBalance || wrap == style.FlexWrapReverseBalance
	if !wraps {
		return [][]ObjectID{ordered}
	}
	limit := k.W
	if verticalMain {
		limit = k.H
	}
	base := k.W
	if flexWritingVertical(k.Style) {
		base = k.H
	}
	var lines [][]ObjectID
	var cur []ObjectID
	var used float32
	for _, kid := range ordered {
		it := a.Get(kid)
		var outer float32
		if verticalMain {
			outer = flexMarginTop(a, it.Style, base) + flexMarginBottom(a, it.Style, base) + it.BorderH()
		} else {
			outer = flexMarginLeft(a, it.Style, base) + flexMarginRight(a, it.Style, base) + it.BorderW()
		}
		if len(cur) > 0 && limit > 0 && used+outer > limit+0.5 {
			lines = append(lines, cur)
			cur = nil
			used = 0
		}
		cur = append(cur, kid)
		used += outer
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}
	return lines
}

func flexBaselineCandidates(a *Arena, k *Object, kids []ObjectID, last bool) []ObjectID {
	if len(kids) == 0 || k.Style == nil {
		return kids
	}
	lines := flexBaselineLines(a, k, kids)
	if len(lines) == 0 {
		return nil
	}
	wrap := k.Style.FlexWrap
	visualLines := lines
	if wrap == style.FlexWrapReverse || wrap == style.FlexWrapReverseBalance {
		visualLines = make([][]ObjectID, len(lines))
		for i := range lines {
			visualLines[len(lines)-1-i] = lines[i]
		}
	}
	var line []ObjectID
	if last {
		line = visualLines[len(visualLines)-1]
	} else {
		line = visualLines[0]
	}
	out := make([]ObjectID, len(line))
	copy(out, line)
	dir := k.Style.FlexDirection
	if dir == style.FlexRowReverse || dir == style.FlexColumnReverse {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out
}

func isFieldsetLegend(host, kid *Object) bool {
	return host != nil && kid != nil && host.Node != nil && kid.Node != nil &&
		host.Node.Data == "fieldset" && kid.Node.Data == "legend"
}

func writingSide(s *style.ComputedStyle) int {
	if s == nil {
		return 0
	}
	switch s.WritingMode {
	case "vertical-lr", "sideways-lr":
		return 1
	case "vertical-rl", "sideways-rl":
		return 2
	}
	return 0
}

func dominantBlockBaseline(a *Arena, o *Object, last bool) float32 {
	s := o.Style
	if s == nil {
		return 0
	}
	asc, desc, lineH := fontHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight)
	above, below := strutSplit(asc, desc, lineH)
	var off float32
	if writingSide(s) != 0 {
		if s.TextOrientation == "sideways" && s.WritingMode == "vertical-lr" {
			off = below
		} else if s.TextOrientation == "sideways" || s.WritingMode == "sideways-rl" || s.WritingMode == "sideways-lr" {
			off = above
		} else {
			off = lineH / 2
		}
	} else {
		off = above
	}
	if last && o.flags&flagHasBaseline != 0 && o.flags&flagHasLastBaseline != 0 {
		off += o.LastBaseline - o.Baseline
	}
	return off
}

func synthesizedBlockBaseline(s *style.ComputedStyle, boxW float32, last bool) float32 {
	if writingSide(s) != 0 {
		if s.TextOrientation == "sideways" || s.WritingMode == "sideways-rl" || s.WritingMode == "sideways-lr" {
			if writingSide(s) == 2 {
				if last {
					return 0
				}
				return boxW
			}
			if last {
				return boxW
			}
			return 0
		}
		return boxW / 2
	}
	if last {
		return boxW
	}
	return 0
}

func flexRowBlockBaseline(a *Arena, k *Object, kids []ObjectID, last bool, side int) (float32, bool) {
	lines := flexBaselineLines(a, k, kids)
	if len(lines) == 0 {
		return 0, false
	}
	wrap := k.Style.FlexWrap
	visual := lines
	if wrap == style.FlexWrapReverse || wrap == style.FlexWrapReverseBalance {
		visual = make([][]ObjectID, len(lines))
		for i := range lines {
			visual[len(lines)-1-i] = lines[i]
		}
	}
	lineIdx := 0
	if last {
		lineIdx = len(visual) - 1
	}
	line := visual[lineIdx]
	base := k.W
	if flexWritingVertical(k.Style) {
		base = k.H
	}
	outerCross := func(id ObjectID) float32 {
		it := a.Get(id)
		if side != 0 {
			return flexMarginLeft(a, it.Style, base) + flexMarginRight(a, it.Style, base) + it.BorderW()
		}
		return flexMarginTop(a, it.Style, base) + flexMarginBottom(a, it.Style, base) + it.BorderH()
	}
	lineCross := make([]float32, len(visual))
	for i, l := range visual {
		for _, id := range l {
			if oc := outerCross(id); oc > lineCross[i] {
				lineCross[i] = oc
			}
		}
	}
	crossGapBase := k.H
	if side != 0 {
		crossGapBase = k.W
	}
	crossGap := resolveGapV(a, k.Style.RowGap, crossGapBase, crossGapBase > 0)
	lineOffset := crossGap * float32(lineIdx)
	for i := 0; i < lineIdx; i++ {
		lineOffset += lineCross[i]
	}
	edge := k.BorderTop + k.PaddingTop
	if side == 1 {
		edge = k.BorderLeft + k.PaddingLeft
	} else if side == 2 {
		edge = k.BorderRight + k.PaddingRight
	}
	marginBS := func(id ObjectID) float32 {
		it := a.Get(id)
		if side == 2 {
			return flexMarginRight(a, it.Style, base)
		}
		if side == 1 {
			return flexMarginLeft(a, it.Style, base)
		}
		return flexMarginTop(a, it.Style, base)
	}
	ordered := make([]ObjectID, len(line))
	copy(ordered, line)
	if k.Style.FlexDirection == style.FlexRowReverse {
		for i, j := 0, len(ordered)-1; i < j; i, j = i+1, j-1 {
			ordered[i], ordered[j] = ordered[j], ordered[i]
		}
	}
	total := func(id ObjectID, kind flexBaseline, baseOff float32, within float32) float32 {
		return edge + lineOffset + within + marginBS(id) + baseOff
	}
	withinLine := func(id ObjectID, kind flexBaseline, baseOff float32) float32 {
		best := float32(0)
		found := false
		for _, other := range line {
			oStyle := a.Get(other).Style
			ok2 := flexBaselineKind(flexAlignName(oStyle, k.Style.AlignItems))
			if ok2 == flexBaselineNone {
				continue
			}
			ob, ok3 := blockBaselineOffset(a, other, ok2 == flexBaselineLast)
			if !ok3 {
				continue
			}
			if asc := marginBS(other) + ob; !found || asc > best {
				best, found = asc, true
			}
		}
		if !found {
			return 0
		}
		if within := best - (marginBS(id) + baseOff); within > 0 {
			return within
		}
		return 0
	}
	wantKind := flexBaselineFirst
	if last {
		wantKind = flexBaselineLast
	}
	for pass := 0; pass < 2; pass++ {
		kind := wantKind
		if pass == 1 {
			kind = flexBaselineFirst
			if wantKind == flexBaselineFirst {
				kind = flexBaselineLast
			}
		}
		for _, kid := range ordered {
			c := a.Get(kid)
			if flexBaselineKind(flexAlignName(c.Style, k.Style.AlignItems)) != kind {
				continue
			}
			if o, ok := blockBaselineOffset(a, kid, kind == flexBaselineLast); ok {
				return total(kid, kind, o, withinLine(kid, kind, o)), true
			}
		}
	}
	var result float32
	found := false
	for _, kid := range ordered {
		o, ok := blockBaselineOffset(a, kid, last)
		if !ok {
			continue
		}
		result = total(kid, wantKind, o, 0)
		found = true
		if !last {
			break
		}
	}
	return result, found
}

func blockBaselineOffset(a *Arena, id ObjectID, last bool) (float32, bool) {
	k := a.Get(id)
	if k.Style == nil || k.Style.Display == style.DisplayNone {
		return 0, false
	}
	side := writingSide(k.Style)
	overflow := k.Style.OverflowX != style.OverflowVisible || k.Style.OverflowY != style.OverflowVisible
	if side != 0 && (k.Style.Display == style.DisplayGrid || k.Style.Display == style.DisplayInlineGrid) {
		if v, ok := gridBlockBaselineOffset(a, id, last); ok {
			return v, true
		}
	}
	if overflow && side == 0 {
		return 0, false
	}
	clampOff := func(v float32) float32 {
		if !overflow {
			return v
		}
		if v < 0 {
			return 0
		}
		if v > k.BorderW() {
			return k.BorderW()
		}
		return v
	}
	if side != 0 && (k.Style.Display == style.DisplayTable || k.Style.Display == style.DisplayInlineTable) {
		if v, ok := tableBlockBaselineOffset(a, id, last); ok {
			if overflow {
				return clampOff(v), true
			}
			return v, true
		}
	}
	if side != 0 && k.Style.ColumnCount >= 2 {
		if v, ok := multicolBaselineOffset(a, id, last, true); ok {
			return v, true
		}
	}
	if side != 0 {
		edge := k.BorderLeft + k.PaddingLeft
		if side == 2 {
			edge = k.BorderRight + k.PaddingRight
		}
		if hasInFlowLineBoxes(a, id) {
			if last && k.flags&flagHasLastBaseline != 0 {
				return clampOff(edge + dominantBlockBaseline(a, k, true)), true
			}
			if !last && k.flags&flagHasBaseline != 0 {
				return clampOff(edge + dominantBlockBaseline(a, k, false)), true
			}
		}
	}
	if k.Node != nil && k.Node.Text() {
		if strings.TrimSpace(k.Node.DataContent) == "" || side == 0 {
			return 0, false
		}
		return dominantBlockBaseline(a, k, last), true
	}
	var off float32
	found := false
	var kidList []ObjectID
	for kid := k.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		c := a.Get(kid)
		if c.Style == nil || c.Style.Display == style.DisplayNone || isOutOfFlow(c.Style) {
			continue
		}
		if isFieldsetLegend(k, c) {
			continue
		}
		kidList = append(kidList, kid)
	}
	hasKids := len(kidList) > 0
	convert := func(kid ObjectID, o float32) float32 {
		c := a.Get(kid)
		kidBSEdge := c.X
		baseX := c.X + o
		if writingSide(c.Style) == 2 {
			kidBSEdge = c.X + c.BorderW()
			baseX = kidBSEdge - o
		}
		nodeBSEdge := k.X
		if side == 2 {
			nodeBSEdge = k.X + k.BorderW()
			off = nodeBSEdge - baseX + c.MarginTop
		} else if side == 1 {
			off = baseX - nodeBSEdge + c.MarginTop
		} else {
			off = baseX - nodeBSEdge
		}
		return off
	}
	if k.Style.Display == style.DisplayFlex || k.Style.Display == style.DisplayInlineFlex {
		if k.Style.FlexDirection == style.FlexRow || k.Style.FlexDirection == style.FlexRowReverse {
			if v, ok := flexRowBlockBaseline(a, k, kidList, last, side); ok {
				return v, true
			}
		}
		kidList = flexBaselineCandidates(a, k, kidList, last)
	}
	for _, kid := range kidList {
		o, ok := blockBaselineOffset(a, kid, last)
		if !ok {
			continue
		}
		off = convert(kid, o)
		found = true
		if !last {
			break
		}
	}
	if overflow && side != 0 {
		if !found {
			if last {
				return 0, true
			}
			return k.BorderW(), true
		}
		return clampOff(off), true
	}
	if !found && !hasKids {
		if side == 0 || (k.W == 0 && k.H == 0) {
			return 0, false
		}
		return synthesizedBlockBaseline(k.Style, k.BorderW(), last), true
	}
	return off, found
}
