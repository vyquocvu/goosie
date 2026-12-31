package style

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func resolveCustomFont(cs *ComputedStyle, fonts *CustomFonts) {
	if cs.CustomFamily == "" {
		cs.CustomFontIdx = 0
		return
	}
	stretch := float32(100)
	if cs.Rare != nil && cs.Rare.FontStretch != "" {
		stretch = ParseStretchPercent(cs.Rare.FontStretch)
	} else if cs.Rare != nil && cs.Rare.FontWidth != "" {
		stretch = ParseStretchPercent(cs.Rare.FontWidth)
	}
	cs.CustomFontIdx = fonts.index(cs.CustomFamily, cs.FontWeight, cs.FontStyle, stretch)
}

func (cs *ComputedStyle) FontSizeScaleFactor() float32 {
	if cs == nil || !cs.fontSizeScaleSet {
		return 1
	}
	if cs.fontSizeScale < 0 {
		return 0
	}
	return cs.fontSizeScale
}

func (cs *ComputedStyle) resolveFontSizeScale(fonts *CustomFonts) {
	cs.fontSizeScale = 1
	cs.fontSizeScaleSet = true
	cs.fontSizeScaleDescriptor = false
	if cs.Rare != nil && strings.TrimSpace(cs.Rare.FontSizeAdjust) != "" {
		if scale, ok := fontSizeAdjustScale(cs, fonts); ok {
			cs.fontSizeScale = scale
			return
		}
	}
	if fonts != nil && cs.CustomFontIdx != 0 {
		if scale, ok := fonts.DescriptorSizeAdjustFor(cs.CustomFontIdx); ok && scale >= 0 {
			cs.fontSizeScale = scale
			cs.fontSizeScaleDescriptor = true
		}
	}
}

func fontSizeAdjustScale(cs *ComputedStyle, fonts *CustomFonts) (float32, bool) {
	fields := splitTopLevelSpaceBuf(strings.ToLower(strings.TrimSpace(cs.Rare.FontSizeAdjust)), nil)
	if len(fields) == 0 || len(fields) > 2 {
		return 0, false
	}
	basis := "ex-height"
	item := fields[0]
	if len(fields) == 2 {
		basis = fields[0]
		item = fields[1]
	}
	switch item {
	case "none":
		return 0, false
	case "from-font":
		return 1, true
	}
	var target float32
	if strings.HasPrefix(item, "calc(") {
		inner := strings.TrimSuffix(strings.TrimPrefix(item, "calc("), ")")
		v, ok := css.EvalCalc(inner, cs.FontSize, 1440, 900)
		if !ok {
			return 0, false
		}
		target = v
	} else {
		n, err := strconv.ParseFloat(item, 32)
		if err != nil || n < 0 {
			return 0, false
		}
		target = float32(n)
	}
	actual := fontSizeAdjustMetric(basis, fonts, cs.CustomFontIdx)
	if actual <= 0 {
		return 0, false
	}
	return target / actual, true
}

func fontSizeAdjustMetric(basis string, fonts *CustomFonts, idx uint16) float32 {
	var m FontSizeAdjustMetrics
	if fonts != nil && idx != 0 {
		m, _ = fonts.SizeAdjustMetricsFor(idx)
	}
	switch basis {
	case "cap-height":
		if m.CapHeight > 0 {
			return m.CapHeight
		}
		return 0.7
	case "ch-width":
		if m.ChWidth > 0 {
			return m.ChWidth
		}
		return 0.5
	case "ic-width":
		if m.IcWidth > 0 {
			return m.IcWidth
		}
		return 1
	case "ic-height":
		if m.IcHeight > 0 {
			return m.IcHeight
		}
		if m.IcWidth > 0 {
			return m.IcWidth
		}
		return 1
	default:
		if m.ExHeight > 0 {
			return m.ExHeight
		}
		return 0.5
	}
}

func htmlFontSizeKeyword(size string) (string, bool) {
	if size == "" {
		return "", false
	}
	level := 3
	if size[0] == '+' || size[0] == '-' {
		delta, err := strconv.Atoi(size)
		if err != nil {
			return "", false
		}
		level += delta
	} else {
		n, err := strconv.Atoi(size)
		if err != nil {
			return "", false
		}
		level = n
	}
	switch {
	case level <= 1:
		return "x-small", true
	case level == 2:
		return "small", true
	case level == 3:
		return "medium", true
	case level == 4:
		return "large", true
	case level == 5:
		return "x-large", true
	case level == 6:
		return "xx-large", true
	default:
		return "xxx-large", true
	}
}

func presentationalHints(n *dom.Node, viewportW float32) []css.Declaration {
	var out []css.Declaration
	add := func(prop, v string) {
		if v == "" {
			return
		}
		if _, ok := css.ParseColor(v); !ok {
			return
		}
		out = append(out, css.Declaration{Property: prop, Value: v, Parsed: css.ParseValue(v)})
	}
	addLen := func(prop, v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		parsed := css.ParseValue(v)
		if parsed.Type == css.ValueLength && parsed.Unit == "px" && parsed.Num >= 0 {
			out = append(out, css.Declaration{Property: prop, Value: v, Parsed: parsed})
			return
		}
		if parsed.Type == css.ValuePercentage && parsed.Num >= 0 {
			out = append(out, css.Declaration{Property: prop, Value: v, Parsed: parsed})
			return
		}
		f, err := strconv.ParseFloat(v, 32)
		if err != nil || f < 0 {
			return
		}
		v = strconv.FormatFloat(f, 'f', -1, 32) + "px"
		parsed = css.ParseValue(v)
		out = append(out, css.Declaration{Property: prop, Value: v, Parsed: parsed})
	}
	add("background-color", n.GetAttribute("bgcolor"))
	add("color", n.GetAttribute("color"))
	dir := strings.ToLower(strings.TrimSpace(n.GetAttribute("dir")))
	if dir == "auto" || n.Data == "bdi" && dir == "" {
		dir = n.Directionality()
	}
	if dir == "" && n.Data == "input" && strings.EqualFold(strings.TrimSpace(n.GetAttribute("type")), "tel") {
		dir = "ltr"
	}
	if dir == "ltr" || dir == "rtl" {
		out = append(out, css.Declaration{Property: "direction", Value: dir, Parsed: css.ParseValue(dir)})
	}
	widthAttr, heightAttr := n.GetAttribute("width"), n.GetAttribute("height")
	if (n.Data == "img" || dom.IsImageInput(n)) && viewportW > 0 && n.Parent != nil && n.Parent.Data == "picture" {
		selected := SelectedImageSource(n, viewportW)
		if selected.W > 0 {
			widthAttr = strconv.FormatFloat(float64(selected.W), 'f', -1, 32)
		}
		if selected.H > 0 {
			heightAttr = strconv.FormatFloat(float64(selected.H), 'f', -1, 32)
		}
	}
	if n.Data != "canvas" {
		addLen("width", widthAttr)
		addLen("height", heightAttr)
	}
	addLen("border-spacing", n.GetAttribute("cellspacing"))
	switch n.Data {
	case "font":
		if keyword, ok := htmlFontSizeKeyword(strings.TrimSpace(n.GetAttribute("size"))); ok {
			out = append(out, css.Declaration{Property: "font-size", Value: keyword, Parsed: css.ParseValue(keyword)})
		}
	case "div", "p", "h1", "h2", "h3", "h4", "h5", "h6", "tr", "tbody", "thead", "tfoot":
		switch v := strings.ToLower(strings.TrimSpace(n.GetAttribute("align"))); v {
		case "left", "right", "center", "justify":
			out = append(out, css.Declaration{Property: "text-align", Value: v, Parsed: css.ParseValue(v)})
		}
	case "marquee":
		dir := strings.ToLower(strings.TrimSpace(n.GetAttribute("direction")))
		if dir != "up" && dir != "down" {
			out = append(out, css.Declaration{Property: "white-space", Value: "nowrap", Parsed: css.ParseValue("nowrap")})
		}
	case "table":
		borderAttr := n.GetAttribute("border")
		hasBorder := n.HasAttribute("border")
		frameAttr := strings.ToLower(strings.TrimSpace(n.GetAttribute("frame")))
		rulesAttr := strings.ToLower(strings.TrimSpace(n.GetAttribute("rules")))
		if hasBorder {
			bw := 1
			borderStr := strings.TrimSpace(borderAttr)
			if borderStr == "" {
				bw = 1
			} else if parsedBW, err := strconv.Atoi(borderStr); err == nil {
				if parsedBW < 0 {
					bw = 1
				} else if parsedBW > 1000 {
					bw = 1000
				} else {
					bw = parsedBW
				}
			} else {
				bw = 1
			}
			borderColor := "rgb(128, 128, 128)"
			borderStyle := "outset"
			if rulesAttr == "groups" && bw == 0 && frameAttr != "box" && frameAttr != "border" {
				borderStyle = "hidden"
			}
			if frameAttr == "box" || frameAttr == "border" {
				borderStyle = "outset"
				if bw == 0 {
					bw = 1
				}
				if rulesAttr == "groups" && strings.TrimSpace(borderAttr) == "0" {
					borderColor = "rgb(0, 0, 0)"
				}
			}
			add("border-top-color", borderColor)
			add("border-right-color", borderColor)
			add("border-bottom-color", borderColor)
			add("border-left-color", borderColor)
			addDecl := func(prop, v string) {
				out = append(out, css.Declaration{Property: prop, Value: v, Parsed: css.ParseValue(v)})
			}
			addDecl("border-top-style", borderStyle)
			addDecl("border-right-style", borderStyle)
			addDecl("border-bottom-style", borderStyle)
			addDecl("border-left-style", borderStyle)
			bwStr := strconv.Itoa(bw) + "px"
			addDecl("border-top-width", bwStr)
			addDecl("border-right-width", bwStr)
			addDecl("border-bottom-width", bwStr)
			addDecl("border-left-width", bwStr)
			switch frameAttr {
			case "hsides":
				addDecl("border-left-style", "hidden")
				addDecl("border-right-style", "hidden")
				addDecl("border-top-style", "outset")
				addDecl("border-bottom-style", "outset")
			case "vsides":
				addDecl("border-top-style", "hidden")
				addDecl("border-bottom-style", "hidden")
				addDecl("border-left-style", "outset")
				addDecl("border-right-style", "outset")
			case "void":
				addDecl("border-top-style", "hidden")
				addDecl("border-right-style", "hidden")
				addDecl("border-bottom-style", "hidden")
				addDecl("border-left-style", "hidden")
			case "above":
				addDecl("border-left-style", "hidden")
				addDecl("border-right-style", "hidden")
				addDecl("border-bottom-style", "hidden")
				addDecl("border-top-style", "outset")
			case "below":
				addDecl("border-left-style", "hidden")
				addDecl("border-right-style", "hidden")
				addDecl("border-top-style", "hidden")
				addDecl("border-bottom-style", "outset")
			case "lhs":
				addDecl("border-top-style", "hidden")
				addDecl("border-right-style", "hidden")
				addDecl("border-bottom-style", "hidden")
				addDecl("border-left-style", "outset")
			case "rhs":
				addDecl("border-top-style", "hidden")
				addDecl("border-left-style", "hidden")
				addDecl("border-bottom-style", "hidden")
				addDecl("border-right-style", "outset")
			}
		} else if rulesAttr != "" && rulesAttr != "none" {
			addDecl := func(prop, v string) {
				out = append(out, css.Declaration{Property: prop, Value: v, Parsed: css.ParseValue(v)})
			}
			addDecl("border-top-style", "hidden")
			addDecl("border-right-style", "hidden")
			addDecl("border-bottom-style", "hidden")
			addDecl("border-left-style", "hidden")
			add("border-top-color", "rgb(0, 0, 0)")
			add("border-right-color", "rgb(0, 0, 0)")
			add("border-bottom-color", "rgb(0, 0, 0)")
			add("border-left-color", "rgb(0, 0, 0)")
		}
	case "td", "th":
		var tableNode *dom.Node
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Data == "table" {
				tableNode = p
				if p.HasAttribute("cellpadding") {
					raw := strings.TrimLeft(p.GetAttribute("cellpadding"), " \t\n\r\f")
					if raw != "" {
						i := 0
						for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
							i++
						}
						v := "0px"
						if i > 0 {
							v = raw[:i] + "px"
						}
						out = append(out, css.Declaration{Property: "padding", Value: v, Parsed: css.ParseValue(v)})
					}
				}
				break
			}
		}
		if tableNode != nil {
			hasBorder := tableNode.HasAttribute("border")
			rulesAttr := strings.ToLower(strings.TrimSpace(tableNode.GetAttribute("rules")))
			addDecl := func(prop, v string) {
				out = append(out, css.Declaration{Property: prop, Value: v, Parsed: css.ParseValue(v)})
			}
			if hasBorder {
				add("border-top-color", "rgb(128, 128, 128)")
				add("border-right-color", "rgb(128, 128, 128)")
				add("border-bottom-color", "rgb(128, 128, 128)")
				add("border-left-color", "rgb(128, 128, 128)")
				addDecl("border-top-width", "1px")
				addDecl("border-right-width", "1px")
				addDecl("border-bottom-width", "1px")
				addDecl("border-left-width", "1px")
				addDecl("border-top-style", "inset")
				addDecl("border-right-style", "inset")
				addDecl("border-bottom-style", "inset")
				addDecl("border-left-style", "inset")
			}
			switch rulesAttr {
			case "all":
				add("border-top-color", "rgb(128, 128, 128)")
				add("border-right-color", "rgb(128, 128, 128)")
				add("border-bottom-color", "rgb(128, 128, 128)")
				add("border-left-color", "rgb(128, 128, 128)")
				addDecl("border-top-width", "1px")
				addDecl("border-right-width", "1px")
				addDecl("border-bottom-width", "1px")
				addDecl("border-left-width", "1px")
				addDecl("border-top-style", "solid")
				addDecl("border-right-style", "solid")
				addDecl("border-bottom-style", "solid")
				addDecl("border-left-style", "solid")
			case "rows":
				add("border-top-color", "rgb(128, 128, 128)")
				add("border-bottom-color", "rgb(128, 128, 128)")
				addDecl("border-top-width", "1px")
				addDecl("border-bottom-width", "1px")
				addDecl("border-top-style", "solid")
				addDecl("border-bottom-style", "solid")
			case "cols":
				add("border-left-color", "rgb(128, 128, 128)")
				add("border-right-color", "rgb(128, 128, 128)")
				addDecl("border-left-width", "1px")
				addDecl("border-right-width", "1px")
				addDecl("border-left-style", "solid")
				addDecl("border-right-style", "solid")
			case "groups":
				// group borders handled at row-group/col-group level; leave cells alone
			case "none":
				// no cell borders
			}
		}
		switch v := strings.ToLower(strings.TrimSpace(n.GetAttribute("align"))); v {
		case "left", "right", "center", "justify":
			out = append(out, css.Declaration{Property: "text-align", Value: v, Parsed: css.ParseValue(v)})
		}
	}
	return out
}
