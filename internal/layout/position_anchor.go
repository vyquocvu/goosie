package layout

import (
	"sort"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/style"
)

func absposContentW(a *Arena, id ObjectID) (float32, bool) {
	type leafBox struct {
		y0, y1, outerW float32
	}
	var leaves []leafBox
	var walk func(ObjectID)
	walk = func(cid ObjectID) {
		for kid := a.Get(cid).FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
			k := a.Get(kid)
			if k.Style == nil || k.Style.Display == style.DisplayNone {
				continue
			}
			if isOutOfFlow(k.Style) && (k.Node == nil || !k.Node.Text()) {
				continue
			}
			isTable := k.Style.Display == style.DisplayTable || k.Style.Display == style.DisplayInlineTable
			if k.FirstKid == 0 || isTable {
				if k.W <= 0 {
					if k.FirstKid != 0 {
						walk(kid)
					}
					continue
				}
				leaves = append(leaves, leafBox{
					y0:     k.Y - k.MarginTop,
					y1:     k.Y + k.BorderH() + k.MarginBottom,
					outerW: k.BorderW() + k.MarginLeft + k.MarginRight,
				})
				continue
			}
			walk(kid)
		}
	}
	walk(id)
	if len(leaves) == 0 {
		return 0, false
	}
	sort.Slice(leaves, func(i, j int) bool { return leaves[i].y0 < leaves[j].y0 })
	best := float32(0)
	bandY1 := leaves[0].y1
	bandW := leaves[0].outerW
	for _, leaf := range leaves[1:] {
		if leaf.y0 >= bandY1 {
			if bandW > best {
				best = bandW
			}
			bandY1 = leaf.y1
			bandW = leaf.outerW
			continue
		}
		if leaf.y1 > bandY1 {
			bandY1 = leaf.y1
		}
		bandW += leaf.outerW
	}
	if bandW > best {
		best = bandW
	}
	if best <= 0 {
		return 0, false
	}
	return best, true
}

func relativePctHeightDefinite(a *Arena, id ObjectID) bool {
	if a == nil || id == 0 || id == rootID {
		return false
	}
	obj := a.Get(id)
	if obj == nil || obj.Style == nil {
		return false
	}
	s := obj.Style
	if obj.DefiniteH >= 0 {
		if s.HeightContentSized {
			return false
		}
		return true
	}
	if s.Height >= 0 {
		return true
	}
	if isPctLength(s.Height) {
		return relativePctHeightDefinite(a, obj.Parent)
	}
	return false
}

func shiftSubtree(a *Arena, id ObjectID, dx, dy float32) {
	if dx == 0 && dy == 0 {
		return
	}
	obj := a.Get(id)
	obj.X += dx
	obj.Y += dy
	if obj.flags&flagOutOfFlow != 0 {
		obj.StaticX += dx
		obj.StaticY += dy
	}
	for i := range obj.InlineFragments {
		obj.InlineFragments[i].X0 += dx
		obj.InlineFragments[i].Y0 += dy
		obj.InlineFragments[i].X1 += dx
		obj.InlineFragments[i].Y1 += dy
	}
	if byLine := a.inlineFragLines[id]; len(byLine) > 0 {
		for line, r := range byLine {
			byLine[line] = r.Translate(dx, dy)
		}
	}
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style != nil && k.Style.Position == style.PositionFixed {
			continue
		}
		shiftSubtree(a, kid, dx, dy)
	}
}

func resolveAnchor(a *Arena, expr, defaultAnchor string, anchors map[string]ObjectID, vertical bool) (float32, bool) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return 0, false
	}
	parts := strings.Split(expr, ",")
	first := strings.TrimSpace(parts[0])
	fallback := ""
	if len(parts) > 1 {
		fallback = strings.TrimSpace(parts[1])
	}
	tokens := strings.Fields(first)
	anchorName := defaultAnchor
	side := ""
	for _, tok := range tokens {
		if strings.HasPrefix(tok, "--") {
			anchorName = tok
		} else {
			side = strings.ToLower(tok)
		}
	}
	ancID, ok := anchors[anchorName]
	if !ok {
		if fallback != "" {
			return parseFallbackLength(fallback), true
		}
		return 0, false
	}
	anc := a.Get(ancID)
	switch side {
	case "top":
		return anc.Y, true
	case "bottom":
		return anc.Y + anc.BorderH(), true
	case "left":
		return anc.X, true
	case "right":
		return anc.X + anc.BorderW(), true
	case "center":
		if vertical {
			return anc.Y + anc.BorderH()/2, true
		}
		return anc.X + anc.BorderW()/2, true
	case "start":
		if vertical {
			return anc.Y, true
		}
		return anc.X, true
	case "end":
		if vertical {
			return anc.Y + anc.BorderH(), true
		}
		return anc.X + anc.BorderW(), true
	}
	if fallback != "" {
		return parseFallbackLength(fallback), true
	}
	return 0, false
}

func resolveAnchorSize(a *Arena, expr, defaultAnchor string, anchors map[string]ObjectID, vertical bool) (float32, bool) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return 0, false
	}
	parts := strings.Split(expr, ",")
	first := strings.TrimSpace(parts[0])
	fallback := ""
	if len(parts) > 1 {
		fallback = strings.TrimSpace(parts[1])
	}
	tokens := strings.Fields(first)
	anchorName := defaultAnchor
	axis := ""
	for _, tok := range tokens {
		if strings.HasPrefix(tok, "--") {
			anchorName = tok
		} else {
			axis = strings.ToLower(tok)
		}
	}
	ancID, ok := anchors[anchorName]
	if !ok {
		if fallback != "" {
			return parseFallbackLength(fallback), true
		}
		return 0, false
	}
	anc := a.Get(ancID)
	switch axis {
	case "width":
		return anc.BorderW(), true
	case "height":
		return anc.BorderH(), true
	default:
		if vertical {
			return anc.BorderH(), true
		}
		return anc.BorderW(), true
	}
}

func parseFallbackLength(s string) float32 {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "px")
	f, err := strconv.ParseFloat(s, 32)
	if err != nil {
		return 0
	}
	return float32(f)
}

func hasMulticolAncestor(a *Arena, obj *Object) bool {
	for pid := obj.Parent; pid != 0; {
		p := a.Get(pid)
		if p == nil {
			return false
		}
		if p.Style != nil && p.Style.ColumnCount > 0 {
			return true
		}
		pid = p.Parent
	}
	return false
}
