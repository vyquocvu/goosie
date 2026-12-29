package layout

import (
	"strconv"
	"strings"
	"sync"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

type textRun struct {
	text     string
	size     float32
	lineH    float32
	contentH float32
	obj      ObjectID
	slot     frame.FontSlot
	w        float32
	lead     float32
	atomic   bool
	srcX     float32
	srcY     float32
}

const (
	atomicOnBaseline = iota
	atomicToTop
	atomicToBottom
	atomicToTextTop
	atomicToTextBottom
	atomicToLength
	atomicToScript
	atomicToMiddle
)

type atomicBox struct {
	extent float32
	align  int
	below  float32
	length float32
}

func atomicAlign(va string) (int, float32) {
	switch va {
	case "", "baseline":
		return atomicOnBaseline, 0
	case "super":
		return atomicToScript, 1
	case "sub":
		return atomicToScript, -1
	case "top":
		return atomicToTop, 0
	case "bottom":
		return atomicToBottom, 0
	case "text-top":
		return atomicToTextTop, 0
	case "text-bottom":
		return atomicToTextBottom, 0
	case "middle":
		return atomicToMiddle, 0
	}
	if n, ok := alignLength(va); ok {
		return atomicToLength, n
	}
	return atomicToBottom, 0
}

func alignLength(va string) (float32, bool) {
	s := strings.TrimSpace(va)
	if !strings.HasSuffix(s, "px") {
		return 0, false
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, "px")), 32)
	if err != nil {
		return 0, false
	}
	return float32(n), true
}

func resolveScript(a *Arena, k *Object, b *atomicBox, sm strutMetrics) {
	if b.align != atomicToScript {
		return
	}
	if isRubyAnnotation(k, a) {
		b.align, b.length = atomicOnBaseline, 0
		return
	}
	if b.length > 0 {
		b.length = sm.sup
	} else {
		b.length = -sm.sub
	}
	b.align = atomicToLength
}

func boxOfAtomic(a *Arena, id ObjectID, sm strutMetrics) atomicBox {
	k := a.Get(id)
	va := ""
	if k.Style != nil {
		va = k.Style.VerticalAlign
	}
	b := atomicBox{extent: k.MarginTop + k.BorderH() + k.MarginBottom}
	b.align, b.length = atomicAlign(va)
	resolveScript(a, k, &b, sm)
	if k.Style != nil && b.align == atomicOnBaseline && (k.Style.Display == style.DisplayTable || k.Style.Display == style.DisplayInlineTable) {
		if base, ok := objectBaseline(a, id, false); ok {
			below := b.extent - (k.MarginTop + base)
			if below < 0 {
				below = 0
			}
			if below > b.extent {
				below = b.extent
			}
			b.below = below
		}
		return b
	}
	if (b.align != atomicOnBaseline && b.align != atomicToLength) || k.Style == nil ||
		(!isFormControl(k) && (isReplacedElement(k) || !hasInFlowLineBoxes(a, id))) {
		if k.Style != nil && (k.Style.Display == style.DisplayInlineFlex || k.Style.Display == style.DisplayInlineGrid) &&
			b.align == atomicOnBaseline {
			if k.Style.OverflowX != style.OverflowVisible || k.Style.OverflowY != style.OverflowVisible {
				b.below = 0
				return b
			}
			if base, ok := objectBaseline(a, id, false); ok {
				below := b.extent - (k.MarginTop + base)
				if below < 0 {
					below = 0
				}
				if below > b.extent {
					below = b.extent
				}
				b.below = below
			}
		}
		return b
	}
	if isAppearanceWidget(k) {
		b.below = k.MarginBottom
		return b
	}
	if b.align == atomicOnBaseline && !isFormControl(k) {
		if base, ok := objectBaseline(a, id, true); ok {
			below := b.extent - (k.MarginTop + base)
			if below < 0 {
				below = 0
			}
			if below > b.extent {
				below = b.extent
			}
			b.below = below
			return b
		}
	}
	asc, desc, lineH := fontHeights(a.Metrics, k.Style.FontSize, k.Style.FontSlot(), k.Style.LineHeight)
	_, below := strutSplit(asc, desc, lineH)
	b.below = below + k.PaddingBottom + k.BorderBottom + k.MarginBottom
	if b.below > b.extent {
		b.below = b.extent
	}
	return b
}

func isFormControl(k *Object) bool {
	if k.Node == nil || !k.Node.Element() {
		return false
	}
	switch k.Node.Data {
	case "select":
		return true
	case "input":
		return !k.IsImageInput()
	}
	return false
}

func isAppearanceWidget(k *Object) bool {
	if k.Node == nil || k.Node.Data != "input" {
		return false
	}
	switch strings.ToLower(k.Node.GetAttribute("type")) {
	case "checkbox", "radio", "range":
		return true
	}
	return false
}

func hasInFlowLineBoxes(a *Arena, id ObjectID) bool {
	left := 256
	var found bool
	var walk func(ObjectID)
	walk = func(cur ObjectID) {
		if found || left <= 0 {
			return
		}
		left--
		k := a.Get(cur)
		if k.Style != nil && k.Style.Display == style.DisplayNone {
			return
		}
		if k.Node != nil && k.Node.Text() {
			if strings.TrimSpace(k.TextContent()) != "" {
				found = true
				return
			}
		}
		for c := k.FirstKid; c != 0; c = a.Get(c).NextSibling {
			walk(c)
		}
	}
	walk(id)
	return found
}

type strutMetrics struct {
	above, below float32
	asc, desc    float32
	xh           float32
	sup, sub     float32
}

func ofStrut(asc, desc, lineH, xh, sizePx float32) strutMetrics {
	above, below := strutSplit(asc, desc, lineH)
	trunc := func(v float32) float32 { return float32(int64(v*64)) / 64 }
	return strutMetrics{
		above: above, below: below, asc: asc, desc: desc, xh: xh,
		sup: trunc(sizePx/3) + 1, sub: trunc(sizePx/5) + 1,
	}
}

func faceXHeight(m Metrics, size float32, slot frame.FontSlot) float32 {
	if m == nil || size <= 0 {
		return 0
	}
	if v := m.XHeightFixed(int32(size), slot); v > 0 {
		return float32(v) / 64
	}
	return size * 0.5
}

type lineFrame struct {
	base   float32
	height float32
	sm     strutMetrics
}

type runDemand struct {
	above  float32
	below  float32
	asc    float32
	half   float32
	box    atomicBox
	atomic bool
	edge   bool
	bottom bool
}

func atomicDemand(b atomicBox, sm strutMetrics) runDemand {
	d := runDemand{box: b, atomic: true}
	switch b.align {
	case atomicOnBaseline:
		d.above, d.below = b.extent-b.below, b.below
	case atomicToLength:
		d.above, d.below = b.extent-b.below+b.length, b.below-b.length
	case atomicToTextTop:
		d.above, d.below = sm.asc, b.extent-sm.asc
	case atomicToTextBottom:
		d.above, d.below = b.extent-sm.desc, sm.desc
	case atomicToMiddle:
		d.above, d.below = sm.xh/2+b.extent/2, b.extent/2-sm.xh/2
	default:
		d.edge = true
		d.bottom = b.align != atomicToTop
	}
	return d
}

func demandOfRun(a *Arena, r textRun, sm strutMetrics) runDemand {
	if r.atomic {
		return atomicDemand(boxOfAtomic(a, r.obj, sm), sm)
	}
	asc, desc, lineH := fontHeights(a.Metrics, r.size, r.slot, r.lineH)
	k := a.Get(r.obj)
	if rm, ok := a.Metrics.(RuneMetrics); ok {
		declaredLineHeight := k.Style != nil && (k.Style.LineHeight >= 0 || k.Style.LineHeightRatio > 0 || k.Style.LineHeightEm > 0)
		runes := []rune(r.text)
		probed := make(map[rune]bool, len(runes))
		for i, rn := range runes {
			if i+1 < len(runes) && runes[i+1] == '\ufe0f' {
				continue
			}
			if probed[rn] {
				continue
			}
			probed[rn] = true
			_, _, rh, rok := rm.RuneLineMetrics(int32(r.size), rn, r.slot)
			if !rok {
				continue
			}
			if !declaredLineHeight && float32(rh) > lineH {
				lineH = float32(rh)
			}
		}
	}
	va := ""
	if k.Style != nil {
		va = k.Style.VerticalAlign
	}
	b := atomicBox{extent: lineH}
	b.align, b.length = atomicAlign(va)
	resolveScript(a, k, &b, sm)
	b.below = lineH - (asc + (lineH-(asc+desc))/2)
	d := atomicDemand(b, sm)
	d.atomic = false
	d.asc, d.half, d.box = asc, (lineH-(asc+desc))/2, b
	return d
}

var demandPool = sync.Pool{
	New: func() any {
		s := make([]runDemand, 0, 32)
		return &s
	},
}

func runDemandsInto(a *Arena, runs []textRun, sm strutMetrics, buf []runDemand) []runDemand {
	if len(runs) == 0 {
		return buf[:0]
	}
	if cap(buf) < len(runs) {
		buf = make([]runDemand, len(runs))
	} else {
		buf = buf[:len(runs)]
	}
	for i, r := range runs {
		buf[i] = demandOfRun(a, r, sm)
	}
	return buf
}

func runDemands(a *Arena, runs []textRun, sm strutMetrics) []runDemand {
	if len(runs) == 0 {
		return nil
	}
	return runDemandsInto(a, runs, sm, nil)
}

func demandForRun(ds []runDemand, runs []textRun, id ObjectID) runDemand {
	for i, r := range runs {
		if r.obj == id && i < len(ds) {
			return ds[i]
		}
	}
	return runDemand{}
}

func (a *Arena) lineUsesStrut(ds []runDemand) bool {
	if !a.QuirksMode || len(ds) == 0 {
		return true
	}
	for _, d := range ds {
		if !d.atomic {
			return true
		}
	}
	return false
}

func lineExtent(sm strutMetrics, ds []runDemand, useStrut bool) lineFrame {
	base, below := sm.above, sm.below
	if !useStrut {
		base, below = 0, 0
	}
	for _, d := range ds {
		if d.edge {
			continue
		}
		if d.above > base {
			base = d.above
		}
		if d.below > below {
			below = d.below
		}
	}
	height := base + below
	topStretch, bottomStretch := height, height
	for _, d := range ds {
		if !d.edge {
			continue
		}
		if d.bottom {
			if d.box.extent > bottomStretch {
				bottomStretch = d.box.extent
			}
			continue
		}
		if d.box.extent > topStretch {
			topStretch = d.box.extent
		}
	}
	if bottomStretch > height {
		height = bottomStretch
		if b := height - below; b > base {
			base = b
		}
	}
	if topStretch > height {
		height = topStretch
	}
	return lineFrame{base: base, height: height, sm: sm}
}

func (f lineFrame) atomicTop(b atomicBox) float32 {
	switch b.align {
	case atomicOnBaseline:
		return f.base - (b.extent - b.below)
	case atomicToLength:
		return f.base - (b.extent - b.below) - b.length
	case atomicToTextTop:
		return f.base - f.sm.asc
	case atomicToTextBottom:
		return f.base + f.sm.desc - b.extent
	case atomicToMiddle:
		return f.base - f.sm.xh/2 - b.extent/2
	case atomicToTop:
		return 0
	default:
		return f.height - b.extent
	}
}

func atomicInlineBlock(a *Arena, id ObjectID, lines *[]lineBox, current *lineBox, bc *breakCtx) {
	blockInto(a, id, bc.contentW)
	inlineInto(a, id)
	k := a.Get(id)
	intrinsicControl := isIntrinsicSizedControl(k.Node)
	if k.Style != nil && !intrinsicControl && resolveBoxWidth(a, k.Style, bc.contentW) < 0 {
		if w := itemMaxContentW(a, id); w > 0 && w < k.W {
			k.W = w
			k = a.Get(id)
			clampWidth(a, k, bc.contentW)
			k = a.Get(id)
			clearInlineLaidOut(a, id)
			blockIntoSized(a, id, k.W)
			inlineInto(a, id)
			k = a.Get(id)
		}
	}
	boxW := k.W + k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
	lineW := boxW + k.MarginLeft + k.MarginRight
	lineH := k.BorderH() + k.MarginTop + k.MarginBottom
	if bc.vertical {
		lineW, lineH = lineH, lineW
	}
	if !bc.nowrap && !noWrapStyle(k.Style) && len(current.runs) > 0 && current.w+lineW > bc.avail {
		trimTrailingSpaces(a, current)
		if len(current.runs) > 0 {
			*lines = append(*lines, *current)
			bc.nextLine(current.h)
		}
		*current = lineBox{}
	}
	current.runs = append(current.runs, textRun{
		obj:      id,
		atomic:   true,
		w:        lineW,
		lineH:    lineH,
		contentH: lineH,
		srcX:     k.X,
		srcY:     k.Y,
	})
	current.w += lineW
	current.h = maxF(current.h, lineH)
}

func atomicInlineReplaced(a *Arena, id ObjectID, lines *[]lineBox, current *lineBox, bc *breakCtx) {
	k := a.Get(id)
	if s := k.Style; s != nil {
		k.PaddingTop = pctLen(a, s.PaddingTop, bc.contentW)
		k.PaddingRight = pctLen(a, s.PaddingRight, bc.contentW)
		k.PaddingBottom = pctLen(a, s.PaddingBottom, bc.contentW)
		k.PaddingLeft = pctLen(a, s.PaddingLeft, bc.contentW)
		ubw := s.UsedBorderWidths()
		k.BorderTop, k.BorderRight = ubw[0], ubw[1]
		k.BorderBottom, k.BorderLeft = ubw[2], ubw[3]
		margins := [4]float32{s.MarginTop, s.MarginRight, s.MarginBottom, s.MarginLeft}
		dst := [4]*float32{&k.MarginTop, &k.MarginRight, &k.MarginBottom, &k.MarginLeft}
		auto := [4]bool{s.MarginTop == style.MarginAuto, s.MarginRightAuto, s.MarginBottom == style.MarginAuto, s.MarginLeftAuto}
		for i, m := range margins {
			if auto[i] {
				*dst[i] = 0
			} else {
				*dst[i] = pctLen(a, m, bc.contentW)
			}
		}
		k = a.Get(id)
	}
	w, h, ok := replacedSize(a, k, bc.contentW)
	if !ok {
		return
	}
	if s := k.Style; s != nil {
		if dw := resolveBoxWidth(a, s, bc.contentW); dw >= 0 {
			w = dw
			if s.BoxSizing == style.BoxSizingBorderBox {
				w -= k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
			}
			if w < 0 {
				w = 0
			}
		}
		if dh := resolveBoxHeight(a, s, definiteH(a, k.Parent)); dh >= 0 {
			h = dh
			if s.BoxSizing == style.BoxSizingBorderBox {
				h -= k.PaddingTop + k.PaddingBottom + k.BorderTop + k.BorderBottom
			}
			if h < 0 {
				h = 0
			}
		}
	}
	if k.flags&flagFlexSized == 0 {
		k.W = w
	}
	k.H = h
	boxW := k.W + k.PaddingLeft + k.PaddingRight + k.BorderLeft + k.BorderRight
	lineW := boxW + k.MarginLeft + k.MarginRight
	lineH := k.BorderH() + k.MarginTop + k.MarginBottom
	if !bc.nowrap && !noWrapStyle(k.Style) && len(current.runs) > 0 && current.w+lineW > bc.avail {
		trimTrailingSpaces(a, current)
		if len(current.runs) > 0 {
			*lines = append(*lines, *current)
			bc.nextLine(current.h)
		}
		*current = lineBox{}
	}
	current.runs = append(current.runs, textRun{
		obj:      id,
		atomic:   true,
		w:        lineW,
		lineH:    lineH,
		contentH: lineH,
		srcX:     k.X,
		srcY:     k.Y,
	})
	current.w += lineW
	current.h = maxF(current.h, lineH)
}

func runHeights(m Metrics, size float32, slot frame.FontSlot, styleLineHeight float32) (lineH, contentH float32) {
	asc, desc, lineH := fontHeights(m, size, slot, styleLineHeight)
	return lineH, asc + desc
}

func fontHeights(m Metrics, size float32, slot frame.FontSlot, styleLineHeight float32) (asc, desc, lineH float32) {
	normal := float32(0)
	if m != nil {
		a, d, h := m.LineMetrics(int32(size), slot)
		asc, desc, normal = float32(a), float32(d), float32(h)
	}
	if asc+desc == 0 {
		asc, desc, normal = size*0.8, size*0.2, size*1.2
	}
	lineH = normal
	if styleLineHeight >= 0 {
		lineH = styleLineHeight
	}
	return asc, desc, lineH
}

func strutSplit(asc, desc, lineH float32) (above, below float32) {
	half := lineH - (asc + desc)
	above = asc + half/2
	return above, lineH - above
}
