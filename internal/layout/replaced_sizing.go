package layout

import (
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
)

func isIntrinsicSizedControl(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Namespace != dom.NSHTML {
		return false
	}
	switch n.Data {
	case "input", "textarea", "select":
		return true
	case "button":
		return !controlHasElementChild(n)
	default:
		return false
	}
}

func ratioOnlyReplaced(a *Arena, obj *Object) bool {
	if a == nil || a.NaturalSizes == nil || obj == nil || obj.Node == nil {
		return false
	}
	if obj.Node.Data != "img" && !obj.IsImageInput() {
		return false
	}
	ns, ok := a.NaturalSizes[obj.Node.ID]
	return ok && ns.RatioOnly
}

func replacedTransfersWidth(obj *Object) bool {
	if obj == nil || obj.Node == nil || !obj.Node.Element() {
		return false
	}
	s := obj.Style
	if s == nil || s.AspectRatio > 0 {
		return false
	}
	switch obj.Node.Data {
	case "canvas", "video":
		return true
	}
	return false
}

func replacedSize(a *Arena, obj *Object, containingW float32) (w, h float32, ok bool) {
	s := obj.Style
	if s == nil || obj.Node == nil || !obj.Node.Element() {
		return 0, 0, false
	}
	if obj.Node.Data == "img" || obj.IsImageInput() {
		return imgContentSize(a, obj, containingW, replacedContainingH(a, obj))
	}
	if obj.Node.Data == "select" {
		w = closedSelectContentWidth(a, obj.Node, s)
		if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
			h = lh + 2
		}
		return w, h, true
	}
	if obj.Node.Data == "button" && !controlHasElementChild(obj.Node) {
		w = estimateTextWidth(a, s, normalizedControlLabel(renderedControlText(obj.Node)))
		if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
			h = lh
		} else {
			h = 15
		}
		return w, h, true
	}
	if obj.Node.Data == "svg" {
		return svgContentSize(a, obj, containingW)
	}
	if obj.Node.Data == "video" || obj.Node.Data == "canvas" {
		w, h = 300, 150
		if wAttr := obj.Node.GetAttribute("width"); wAttr != "" {
			if parsedW, err := strconv.ParseFloat(strings.TrimSuffix(wAttr, "px"), 32); err == nil && parsedW > 0 {
				w = float32(parsedW)
			}
		}
		if hAttr := obj.Node.GetAttribute("height"); hAttr != "" {
			if parsedH, err := strconv.ParseFloat(strings.TrimSuffix(hAttr, "px"), 32); err == nil && parsedH > 0 {
				h = float32(parsedH)
			}
		}
		return w, h, true
	}
	if obj.Node.Data == "audio" {
		if !obj.Node.HasAttribute("controls") && !obj.Node.HasAttribute("width") && !obj.Node.HasAttribute("height") {
			return 0, 0, true
		}
		w, h = 300, 32
		if wAttr := obj.Node.GetAttribute("width"); wAttr != "" {
			if parsedW, err := strconv.ParseFloat(strings.TrimSuffix(wAttr, "px"), 32); err == nil && parsedW > 0 {
				w = float32(parsedW)
			}
		}
		if hAttr := obj.Node.GetAttribute("height"); hAttr != "" {
			if parsedH, err := strconv.ParseFloat(strings.TrimSuffix(hAttr, "px"), 32); err == nil && parsedH > 0 {
				h = float32(parsedH)
			}
		}
		return w, h, true
	}
	if obj.Node.Data == "iframe" || (obj.Node.Data == "object" && obj.Node.HasAttribute("data")) {
		w, h = 300, 150
		if wAttr := obj.Node.GetAttribute("width"); wAttr != "" {
			if parsedW, err := strconv.ParseFloat(strings.TrimSuffix(wAttr, "px"), 32); err == nil && parsedW > 0 {
				w = float32(parsedW)
			}
		}
		if hAttr := obj.Node.GetAttribute("height"); hAttr != "" {
			if parsedH, err := strconv.ParseFloat(strings.TrimSuffix(hAttr, "px"), 32); err == nil && parsedH > 0 {
				h = float32(parsedH)
			}
		}
		if s.Width >= 0 {
			w = pctLen(a, s.Width, containingW)
		}
		if s.Height >= 0 && !isPctLength(s.Height) {
			h = s.Height
		}
		return w, h, true
	}
	if obj.Node.Data != "input" && obj.Node.Data != "textarea" {
		return 0, 0, false
	}
	if obj.Node.Data == "textarea" {
		advance := controlAverageAdvance(a, s)
		w = float32(math.Round(float64(float32(obj.Node.TextareaCols())*advance + textareaScrollbarAllowance)))
		if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
			h = lh
		} else {
			h = s.FontSize
		}
		h *= float32(obj.Node.TextareaRows())
		if w > 16384 {
			w = 16384
		}
		if h > 16384 {
			h = 16384
		}
		return w, h, true
	}
	switch strings.ToLower(obj.Node.GetAttribute("type")) {
	case "checkbox", "radio":
		return 13, 13, true
	case "range":
		return 129, 16, true
	case "submit", "reset", "button":
		var text string
		if obj.Node.HasAttribute("value") {
			text = obj.Node.GetAttribute("value")
		} else {
			switch strings.ToLower(obj.Node.GetAttribute("type")) {
			case "submit":
				text = "Submit"
			case "reset":
				text = "Reset"
			}
		}
		w = estimateTextWidth(a, s, text)
		if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
			h = lh
		} else {
			h = 15
		}
		return w, h, true
	case "", "text", "password", "email", "tel", "url", "search", "number":
	case "date", "time", "datetime-local", "datetime", "month", "week", "color", "file":
		switch strings.ToLower(obj.Node.GetAttribute("type")) {
		case "date":
			w, h = 119.328125, 17.328125
		case "time":
			w, h = 72, 20
		case "datetime-local", "datetime":
			w, h = 179.328125, 17.328125
		case "month":
			w, h = 149.328125, 17.328125
		case "week":
			w, h = 141.328125, 17.328125
		case "color":
			w, h = 44, 23
		case "file":
			w = 253
			h = 21
			if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
				h = lh + 6
			}
		}
		return w, h, true
	default:
		return 0, 0, false
	}
	avg := controlAverageAdvance(a, s)
	maxAdvance := avg + float32(math.Round(float64(s.FontSize*0.4)))
	if a.Metrics != nil {
		maxAdvance = float32(math.Floor(float64(controlGlyphAdvance(a, s, 'W'))))
	}
	w = float32(math.Round(float64(float32(obj.Node.InputSize())*avg + max(0, maxAdvance-avg))))
	if lh, _ := runHeights(a.Metrics, s.FontSize, s.FontSlot(), s.LineHeight); lh > 0 {
		h = lh
	}
	return w, h, true
}

const textareaScrollbarAllowance float32 = 16

func controlGlyphAdvance(a *Arena, s *style.ComputedStyle, r rune) float32 {
	if s == nil || s.FontSize <= 0 {
		return 0
	}
	if a.Metrics == nil {
		return s.FontSize / 2
	}
	sizePx := int32(s.FontSize)
	if sizePx <= 0 {
		return 0
	}
	advance := a.Metrics.GlyphAdvanceFixed(sizePx, r, s.FontSlot())
	if advance <= 0 {
		return s.FontSize / 2
	}
	return float32(advance) / 64 * s.FontSize / float32(sizePx)
}

func controlAverageAdvance(a *Arena, s *style.ComputedStyle) float32 {
	return float32(math.Round(float64(controlGlyphAdvance(a, s, 'x'))))
}

func closedSelectContentWidth(a *Arena, n *dom.Node, s *style.ComputedStyle) float32 {
	widest := float32(0)
	var walk func(*dom.Node)
	walk = func(cur *dom.Node) {
		if cur == nil {
			return
		}
		if cur.Element() && cur.Namespace == dom.NSHTML && cur.Data == "option" {
			label := cur.GetAttribute("label")
			if label == "" {
				label = cur.TextContent()
			}
			label = normalizedControlLabel(label)
			if width := estimateTextWidth(a, s, label); width > widest {
				widest = width
			}
		}
		for child := cur.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return float32(math.Ceil(float64(widest))) + 20
}

func normalizedControlLabel(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func controlHasElementChild(n *dom.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if !c.Element() {
			continue
		}
		switch strings.ToLower(c.Data) {
		case "style", "script", "template", "noscript":
			continue
		}
		return true
	}
	return false
}

func renderedControlText(n *dom.Node) string {
	var b strings.Builder
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			if c.Text() {
				b.WriteString(c.DataContent)
				continue
			}
			if c.Element() {
				switch strings.ToLower(c.Data) {
				case "style", "script", "template", "noscript", "head", "title", "meta", "link":
					continue
				}
			}
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func estimateTextWidth(a *Arena, s *style.ComputedStyle, text string) float32 {
	if text == "" || s == nil || s.FontSize <= 0 {
		return 0
	}
	if a != nil && a.Metrics != nil {
		if sm, ok := a.Metrics.(ShapeMetrics); ok {
			if _, advs, shaped := sm.ShapeTextFixed(int32(s.FontSize), text, s.FontSlot()); shaped {
				var shapedPen float64
				for _, adv := range advs {
					shapedPen += float64(adv) / 64
				}
				return float32(shapedPen + float64(s.LetterSpacing*float32(len([]rune(text)))) + float64(s.WordSpacing*float32(strings.Count(text, " "))))
			}
		}
	}
	runes := []rune(text)
	var pen float64
	var prev rune
	var km KernMetrics
	if a != nil && a.Metrics != nil {
		km, _ = a.Metrics.(KernMetrics)
	}
	for _, r := range runes {
		pen += float64(controlGlyphAdvance(a, s, r))
		if km != nil && prev != 0 {
			pen += float64(km.PairAdvanceFixed(int32(s.FontSize), prev, r, s.FontSlot())) / 64
		}
		prev = r
		pen += float64(s.LetterSpacing)
		if r == ' ' {
			pen += float64(s.WordSpacing)
		}
	}
	return float32(pen)
}

func ImageInputFallbackLabel(n *dom.Node) string {
	if !dom.IsImageInput(n) {
		return ""
	}
	if n.HasAttribute("alt") {
		return n.GetAttribute("alt")
	}
	return "Submit"
}

func imageInputFallbackSize(a *Arena, obj *Object) (float32, float32) {
	label := ImageInputFallbackLabel(obj.Node)
	if label == "" || obj.Style == nil {
		return 0, 0
	}
	lineH, _ := runHeights(a.Metrics, obj.Style.FontSize, obj.Style.FontSlot(), obj.Style.LineHeight)
	return 16 + estimateTextWidth(a, obj.Style, label), max(16, lineH)
}

func imgContentSize(a *Arena, obj *Object, containingW, containingH float32) (w, h float32, ok bool) {
	s := obj.Style
	natW, natH := float32(0), float32(0)
	sourceW, sourceH := float32(0), float32(0)
	natNoRatio := false
	natRatioOnly := false
	if a.NaturalSizes != nil && obj.Node != nil {
		if ns, found := a.NaturalSizes[obj.Node.ID]; found && !ns.Fallback {
			if ns.FromSource {
				sourceW, sourceH = ns.W, ns.H
			} else {
				natW, natH = ns.W, ns.H
				natNoRatio = ns.NoRatio
				natRatioOnly = ns.RatioOnly
			}
		}
	}
	if obj.GeneratedImage {
		if src, ok := obj.Image.(image.Image); ok {
			bounds := src.Bounds()
			natW, natH = float32(bounds.Dx()), float32(bounds.Dy())
		}
	}
	attrW := attrPx(obj.Node.GetAttribute("width"))
	attrH := attrPx(obj.Node.GetAttribute("height"))
	extraX := obj.PaddingLeft + obj.PaddingRight + obj.BorderLeft + obj.BorderRight
	extraY := obj.PaddingTop + obj.PaddingBottom + obj.BorderTop + obj.BorderBottom
	cssW := resolveBoxWidth(a, s, containingW)
	cssH := replacedHeight(a, s, containingH)
	if s.BoxSizing == style.BoxSizingBorderBox {
		if cssW >= 0 {
			cssW = max(0, cssW-extraX)
		}
		if cssH >= 0 {
			cssH = max(0, cssH-extraY)
		}
		if attrW > 0 {
			attrW = max(0, attrW-extraX)
		}
		if attrH > 0 {
			attrH = max(0, attrH-extraY)
		}
		if sourceW > 0 {
			sourceW = max(0, sourceW-extraX)
		}
		if sourceH > 0 {
			sourceH = max(0, sourceH-extraY)
		}
	}

	ratio := float32(0)
	switch {
	case s.AspectRatio > 0:
		ratio = 1.0 / s.AspectRatio
	case sourceW > 0 && sourceH > 0:
		ratio = sourceH / sourceW
	case !natNoRatio && natW > 0 && natH > 0:
		ratio = natH / natW
	case attrW > 0 && attrH > 0:
		ratio = attrH / attrW
	}

	h, haveH := float32(0), false
	switch {
	case cssH >= 0:
		h, haveH = cssH, true
	case cssW >= 0 && ratio > 0:
		h, haveH = cssW*ratio, true
	case sourceH > 0:
		h, haveH = sourceH, true
	case attrH > 0:
		h, haveH = attrH, true
	case natH > 0 && cssW < 0 && attrW <= 0 && sourceW <= 0 && !natRatioOnly:
		h, haveH = natH, true
	}
	w, haveW := float32(0), false
	switch {
	case cssW >= 0:
		w, haveW = cssW, true
	case cssW < 0 && cssH < 0 && natRatioOnly:
		w = containingW - obj.MarginLeft - obj.MarginRight - extraX
		if w < 0 {
			w = 0
		}
		haveW = true
	case haveH && ratio > 0:
		w, haveW = h/ratio, true
	case sourceW > 0:
		w, haveW = sourceW, true
	case attrW > 0:
		w, haveW = attrW, true
	case natW > 0:
		w, haveW = natW, true
	}

	if haveW && !haveH && ratio > 0 {
		h, haveH = w*ratio, true
	}
	if !haveW || !haveH {
		if !obj.IsImageInput() {
			if haveH {
				return 0, h, true
			}
			if haveW {
				return w, 0, true
			}
			return 0, 0, false
		}
		fallbackW, fallbackH := imageInputFallbackSize(a, obj)
		if !haveW {
			w, haveW = fallbackW, true
		}
		if !haveH {
			h, haveH = fallbackH, true
		}
	}
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	minW, maxW := resolveMinWidthFor(a, obj, containingW), resolveMaxWidthFor(a, obj, containingW)
	minH, maxH := resolveBoxMinHeight(a, s, containingH), resolveBoxMaxHeight(a, s, containingH)
	if s.BoxSizing == style.BoxSizingBorderBox {
		minW, maxW = replacedMinMax(minW, maxW, extraX)
		minH, maxH = replacedMinMax(minH, maxH, extraY)
	}
	if clamped := clampReplaced(w, minW, maxW); clamped != w {
		w = clamped
		if cssH < 0 && ratio > 0 {
			h = w * ratio
		}
	}
	originalH := h
	h = clampReplaced(h, minH, maxH)
	if cssW < 0 && ratio > 0 && h != originalH {
		w = clampReplaced(h/ratio, minW, maxW)
	}
	return w, h, true
}

func replacedContainingH(a *Arena, obj *Object) float32 {
	if obj == nil {
		return -1
	}
	if h := definiteH(a, obj.Parent); h >= 0 {
		return h
	}
	if obj.Parent != 0 {
		parent := a.Get(obj.Parent)
		if parent.DefiniteH >= 0 || resolveBoxHeight(a, parent.Style, definiteH(a, parent.Parent)) >= 0 {
			h := parent.H - parent.PaddingTop - parent.PaddingBottom - parent.BorderTop - parent.BorderBottom
			if h > 0 {
				return h
			}
		}
	}
	return -1
}

func replacedHeight(a *Arena, s *style.ComputedStyle, containingH float32) float32 {
	if s == nil {
		return -1
	}
	if s.HeightCalc.Set {
		if v, ok := s.HeightCalc.Resolve(pctBaseV(a, containingH), a.ViewportW, a.ViewportH); ok {
			return v
		}
		return -1
	}
	if isPctLength(s.Height) {
		if v := pctLenV(a, s.Height, containingH); v >= 0 {
			return v
		}
		return -1
	}
	return s.Height
}

func replacedMinMax(minV, maxV, extra float32) (float32, float32) {
	if minV >= 0 {
		minV -= extra
		if minV < 0 {
			minV = 0
		}
	}
	if maxV >= 0 {
		maxV -= extra
		if maxV < 0 {
			maxV = 0
		}
	}
	return minV, maxV
}

func clampReplaced(v, minW, maxW float32) float32 {
	if maxW >= 0 && v > maxW {
		v = maxW
	}
	if minW > 0 && v < minW {
		v = minW
	}
	return v
}

func svgContentSize(a *Arena, obj *Object, containingW float32) (w, h float32, ok bool) {
	w, h = 300, 150
	attrW := attrPx(obj.Node.GetAttribute("width"))
	attrH := attrPx(obj.Node.GetAttribute("height"))
	vbW, vbH := float32(0), float32(0)
	if f := strings.Fields(obj.Node.GetAttribute("viewBox")); len(f) == 4 {
		if v, err := strconv.ParseFloat(f[2], 32); err == nil && v > 0 {
			vbW = float32(v)
		}
		if v, err := strconv.ParseFloat(f[3], 32); err == nil && v > 0 {
			vbH = float32(v)
		}
	}
	ratio := float32(0)
	if vbW > 0 && vbH > 0 {
		ratio = vbH / vbW
	}
	switch {
	case attrW > 0 && attrH > 0:
		w, h = attrW, attrH
	case attrW > 0:
		w = attrW
		if ratio > 0 {
			h = w * ratio
		}
	case attrH > 0:
		h = attrH
		if ratio > 0 {
			w = h / ratio
		}
	case ratio > 0 && containingW > 0:
		w = containingW
		h = w * ratio
	}
	if w > 0 && h > 0 && obj.Style != nil {
		r := h / w
		if cw := clampReplaced(w, resolveMinWidthFor(a, obj, containingW), resolveMaxWidthFor(a, obj, containingW)); cw != w {
			w = cw
			h = w * r
		}
		if ch := clampReplaced(h, resolveBoxMinHeight(a, obj.Style, -1), resolveBoxMaxHeight(a, obj.Style, -1)); ch != h {
			h = ch
			w = h / r
		}
	}
	return w, h, true
}

func attrPx(v string) float32 {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if i := strings.IndexAny(v, " \t"); i >= 0 {
		v = v[:i]
	}
	if strings.HasSuffix(v, "px") {
		v = strings.TrimSuffix(v, "px")
	}
	f, err := strconv.ParseFloat(v, 32)
	if err != nil || f <= 0 {
		return 0
	}
	return float32(f)
}
