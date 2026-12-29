package style

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func resetQuirksTableFont(cs *ComputedStyle) {
	base := DefaultStyle()
	cs.FontSize = base.FontSize
	cs.FontFamily = base.FontFamily
	cs.FontFamilyRaw = base.FontFamilyRaw
	cs.fontFallbacks = base.fontFallbacks
	cs.fontFallbacksReady = base.fontFallbacksReady
	cs.Lang = base.Lang
	cs.CustomFamily = base.CustomFamily
	cs.FontWeight = base.FontWeight
	cs.FontStyle = base.FontStyle
	cs.FontStyleRaw = base.FontStyleRaw
	cs.LineHeight = base.LineHeight
	cs.LineHeightRatio = 0
	cs.LineHeightEm = 0
	cs.MathFontSize = false
}

func normalizeOverflowAxes(cs *ComputedStyle) {
	if cs == nil {
		return
	}
	if cs.OverflowX == OverflowVisible && scrollContainerOverflow(cs.OverflowY) {
		cs.OverflowX = OverflowAuto
	} else if cs.OverflowY == OverflowVisible && scrollContainerOverflow(cs.OverflowX) {
		cs.OverflowY = OverflowAuto
	}
}

func declaresTextAlign(normal, important []cascadeEntry) bool {
	for _, e := range normal {
		if e.decl.Property == "text-align" {
			return true
		}
	}
	for _, e := range important {
		if e.decl.Property == "text-align" {
			return true
		}
	}
	return false
}

func isShadowDescendant(host, n *dom.Node) bool {
	for child := n; child != nil; child = child.Parent {
		if child.Parent != host {
			continue
		}
		for rootChild := host.ShadowRoot.FirstChild; rootChild != nil; rootChild = rootChild.NextSibling {
			if rootChild == child {
				return true
			}
		}
		return false
	}
	return false
}

func computeScopeDist(n *dom.Node, scopeRoot string) int {
	if scopeRoot == "" || n == nil {
		return 0
	}
	rootSel := css.ParseSelector(scopeRoot)
	hops := 1
	if rootSel.Matches(n) {
		return hops
	}
	for cur := n.Parent; cur != nil; cur = cur.Parent {
		hops++
		if cur.Element() && rootSel.Matches(cur) {
			return hops
		}
	}
	return 0
}

func resolveStartingStyle(matched []*indexedSelector, vp Viewport, fonts *CustomFonts, parentFontSize float32, vars *varExpander) *StartingStyle {
	var normal, important []cascadeEntry
	for _, cand := range matched {
		for _, d := range cand.rule.Declarations {
			d = inViewport(d, vp)
			e := cascadeEntry{decl: d, origin: cand.origin, layerOrder: cand.layerOrder, a: cand.a, b: cand.b, c: cand.c, order: cand.rank}
			if d.Important {
				important = append(important, e)
			} else {
				normal = append(normal, e)
			}
		}
	}
	sortCascade(normal)
	sortCascade(important)

	st := &StartingStyle{
		Values: make(map[string]string),
	}
	for _, es := range [][]cascadeEntry{normal, important} {
		for _, e := range es {
			val := e.decl.Value
			if vars != nil && hasSubstitution(val) {
				val = vars.expand(val)
			}
			st.Values[e.decl.Property] = val
			switch e.decl.Property {
			case "opacity":
				if op, err := strconv.ParseFloat(val, 32); err == nil {
					st.Opacity = float32(op)
					st.HasOpacity = true
				}
			case "display":
				if d, ok := parseDisplay(val); ok {
					st.Display = d
				}
			}
		}
	}
	return st
}

func resolveShadowColors(cs *ComputedStyle, parent *ComputedStyle, normal, important []cascadeEntry) {
	if v, ok := winningDeclValue("box-shadow", normal, important); ok && strings.EqualFold(strings.TrimSpace(v), "inherit") {
		cs.BoxShadow = nil
		if parent != nil && len(parent.BoxShadow) > 0 {
			cs.BoxShadow = append([]css.BoxShadow(nil), parent.BoxShadow...)
		}
	}
	if v, ok := winningDeclValue("text-shadow", normal, important); ok {
		v = strings.TrimSpace(v)
		if strings.EqualFold(v, "inherit") || strings.EqualFold(v, "unset") {
			cs.TextShadow = nil
			if parent != nil && len(parent.TextShadow) > 0 {
				cs.TextShadow = append([]css.TextShadow(nil), parent.TextShadow...)
			}
		}
	}
}

func winningDeclValue(prop string, normal, important []cascadeEntry) (string, bool) {
	for i := len(important) - 1; i >= 0; i-- {
		if important[i].decl.Property == prop {
			return important[i].decl.Value, true
		}
	}
	for i := len(normal) - 1; i >= 0; i-- {
		if normal[i].decl.Property == prop {
			return normal[i].decl.Value, true
		}
	}
	return "", false
}

func lastCascadeValue(entries []cascadeEntry, prop string) (string, bool) {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].decl.Property == prop {
			return entries[i].decl.Value, true
		}
	}
	return "", false
}
