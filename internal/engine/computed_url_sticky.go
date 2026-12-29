package engine

import (
	"net/url"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func (s *Session) resolveStickyInsetUsedValues(n *dom.Node, cs *style.ComputedStyle, values map[string]string) {
	if s == nil || n == nil || cs == nil {
		return
	}
	s.opMu.Lock()
	a := s.Arena
	id := layout.ObjectID(0)
	ok := false
	if a != nil {
		id, ok = a.ForNode(n.ID)
	}
	s.opMu.Unlock()
	if !ok {
		s.refreshLayoutForCSSOMRead()
		s.opMu.Lock()
		a = s.Arena
		if a == nil {
			s.opMu.Unlock()
			return
		}
		id, ok = a.ForNode(n.ID)
		s.opMu.Unlock()
		if !ok {
			return
		}
	}
	var vBase, hBase float32
	var vOK, hOK bool
	s.opMu.Lock()
	for pid := a.Get(id).Parent; pid != 0; pid = a.Get(pid).Parent {
		p := a.Get(pid)
		if p == nil || p.Style == nil {
			continue
		}
		if !vOK && axisScrollContainerStyle(p.Style, true) {
			vBase = p.H
			vOK = true
		}
		if !hOK && axisScrollContainerStyle(p.Style, false) {
			hBase = p.W
			hOK = true
		}
		if vOK && hOK {
			break
		}
	}
	if !vOK || !hOK {
		vp := s.styleViewport()
		if !vOK {
			vBase = vp.H
		}
		if !hOK {
			hBase = vp.W
		}
	}
	s.opMu.Unlock()

	resolve := func(prop string, has bool, pct bool, val float32, calc string, base float32) {
		if !has {
			return
		}
		if calc != "" {
			if pxv, ok := resolveStickyInsetCalc(calc, cs.FontSize, base); ok {
				values[prop] = px(pxv)
				return
			}
		}
		if pct {
			pctv := -10000 - val
			values[prop] = px(pctv * base / 100)
			return
		}
		values[prop] = px(val)
	}

	var rare style.RareStyle
	if cs.Rare != nil {
		rare = *cs.Rare
	}
	resolve("top", cs.HasTop, cs.TopPct, cs.Top, rare.TopCalc, vBase)
	resolve("bottom", cs.HasBottom, cs.BottomPct, cs.Bottom, rare.BottomCalc, vBase)
	resolve("left", cs.HasLeft, cs.LeftPct, cs.Left, rare.LeftCalc, hBase)
	resolve("right", cs.HasRight, cs.RightPct, cs.Right, rare.RightCalc, hBase)
}

func axisScrollContainerStyle(s *style.ComputedStyle, vertical bool) bool {
	if s == nil {
		return false
	}
	isContainer := func(o style.Overflow) bool {
		return o == style.OverflowAuto || o == style.OverflowScroll || o == style.OverflowHidden
	}
	if vertical {
		return isContainer(s.OverflowY) || isContainer(s.Overflow)
	}
	return isContainer(s.OverflowX) || isContainer(s.Overflow)
}

func resolveStickyInsetCalc(calc string, fontSize, base float32) (float32, bool) {
	name, inner, ok := splitCSSFuncExpr(calc)
	if !ok {
		name, inner = "calc", calc
	}
	if v, ok := css.EvalFuncWithBaseAndRem(name, inner, fontSize, 16, 0, 0, base); ok {
		return v, true
	}
	return 0, false
}

func splitCSSFuncExpr(s string) (string, string, bool) {
	s = strings.TrimSpace(s)
	i := strings.IndexByte(s, '(')
	if i < 0 || !strings.HasSuffix(s, ")") {
		return "", "", false
	}
	name := strings.ToLower(strings.TrimSpace(s[:i]))
	inner := s[i+1 : len(s)-1]
	return name, inner, true
}

func resolveComputedCSSURLs(value, base string) string {
	if base == "" || !strings.Contains(strings.ToLower(value), "url(") {
		return value
	}
	lower := strings.ToLower(value)
	var b strings.Builder
	changed := false
	for i := 0; i < len(value); {
		if i+4 <= len(value) && lower[i:i+4] == "url(" {
			j := i + 4
			depth := 1
			quote := byte(0)
			for j < len(value) && depth > 0 {
				c := value[j]
				if quote != 0 {
					if c == '\\' && j+1 < len(value) {
						j += 2
						continue
					}
					if c == quote {
						quote = 0
					}
					j++
					continue
				}
				if c == '"' || c == '\'' {
					quote = c
					j++
					continue
				}
				if c == '(' {
					depth++
				} else if c == ')' {
					depth--
					if depth == 0 {
						j++
						break
					}
				}
				j++
			}
			token := value[i:j]
			if resolved := resolveComputedCSSURL(token, base); resolved != "" {
				b.WriteString(resolved)
				changed = true
			} else {
				b.WriteString(token)
			}
			i = j
			continue
		}
		b.WriteByte(value[i])
		i++
	}
	if !changed {
		return value
	}
	return b.String()
}

func resolveComputedCSSURL(value, base string) string {
	if base == "" {
		return ""
	}
	lower := strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(lower, "url(") || !strings.HasSuffix(strings.TrimSpace(value), ")") {
		return ""
	}
	raw := strings.TrimSpace(value)
	inner := strings.TrimSpace(raw[4 : len(raw)-1])
	inner = strings.Trim(inner, "\"'")
	if inner == "" || strings.Contains(inner, "://") || strings.HasPrefix(inner, "data:") {
		return ""
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return ""
	}
	ref, err := url.Parse(inner)
	if err != nil {
		return ""
	}
	return "url(\"" + baseURL.ResolveReference(ref).String() + "\")"
}

func (s *Session) withinDisplayNone(n *dom.Node) bool {
	for node := n; node != nil; node = node.Parent {
		if !node.Element() {
			continue
		}
		if cs := s.Styles[node.ID]; cs != nil && cs.Display == style.DisplayNone {
			return true
		}
	}
	return false
}
