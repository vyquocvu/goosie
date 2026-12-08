package layout

import (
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
	if k.Style.OverflowX != style.OverflowVisible || k.Style.OverflowY != style.OverflowVisible {
		if last {
			return 0, true
		}
		return k.BorderH(), true
	}
	if last && k.flags&flagHasLastBaseline != 0 {
		return k.LastBaseline, true
	}
	if !last && k.flags&flagHasBaseline != 0 {
		return k.Baseline, true
	}
	if k.Node != nil && k.Node.Text() {
		if strings.TrimSpace(k.Node.DataContent) == "" {
			return 0, false
		}
		asc, _, _ := fontHeights(a.Metrics, k.Style.FontSize, k.Style.FontSlot(), k.Style.LineHeight)
		return asc, true
	}
	var off float32
	found := false
	hasKids := false
	for kid := k.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		c := a.Get(kid)
		if c.Style == nil || c.Style.Display == style.DisplayNone || isOutOfFlow(c.Style) {
			continue
		}
		hasKids = true
		o, ok := objectBaseline(a, kid, last)
		if !ok {
			continue
		}
		off, found = c.Y-k.Y+o, true
		if !last {
			break
		}
	}
	if !found && !hasKids {
		if k.W == 0 && k.H == 0 {
			return 0, false
		}
		return k.BorderH(), true
	}
	return off, found
}
