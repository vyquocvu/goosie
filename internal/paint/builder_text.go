package paint

import (
	"math"
	"strings"
	"unicode/utf16"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func (b *Builder) paintText(obj *layout.Object, rect frame.Rect, opacity float32, clip *frame.Rect) {
	text := obj.Node.DataContent
	order := obj.GlyphOrder
	levels := obj.BidiLevels
	if b.composingTextareaText(obj) {
		text, order, levels = b.composeControlText(obj, text), nil, nil
	} else if live, replace, skip := b.staleTextareaLiveText(obj); skip {
		return
	} else if replace {
		text, order, levels = live, nil, nil
	} else if b.composingEditableText(obj) {
		text, order, levels = b.composeTextAtUTF16Offset(text), nil, nil
	}
	if text == "" {
		return
	}
	if rect.Empty() {
		return
	}
	if clip != nil {
		rect = rect.Intersection(*clip)
		if rect.Empty() {
			return
		}
	}
	s := obj.Style
	if s == nil {
		return
	}
	if marks := b.find[obj.Key]; len(marks) > 0 {
		b.paintFindHighlights(marks, opacity, clip)
	}
	if sp, ok := b.selection[obj.Key]; ok {
		b.paintSelectionHighlight(obj, rect, s, sp, opacity)
	}
	if len(s.TextShadow) > 0 {
		b.paintTextShadow(text, rect, s, opacity, order, levels)
	}
	color := s.Color
	if clipBG, ok := b.textClipBackground(obj); ok {
		color = compositeOverBackground(color, clipBG)
	}
	if tg := b.textClipGradientFor(obj); tg != nil {
		prev := b.textGradient
		b.textGradient = tg
		b.appendRunOrdered(text, rect, s, convertColor(color), opacity, order, levels)
		b.textGradient = prev
		return
	}
	b.appendRunOrdered(text, rect, s, convertColor(color), opacity, order, levels)
}

func compositeOverBackground(fg, bg css.Color) css.Color {
	fa := float64(fg.A) / 255
	ba := float64(bg.A) / 255
	outA := fa + ba*(1-fa)
	if outA <= 0 {
		return css.Color{}
	}
	mix := func(f, b uint8) uint8 {
		v := (float64(f)*fa + float64(b)*ba*(1-fa)) / outA
		if v < 0 {
			v = 0
		} else if v > 255 {
			v = 255
		}
		return uint8(v + 0.5)
	}
	return css.Color{R: mix(fg.R, bg.R), G: mix(fg.G, bg.G), B: mix(fg.B, bg.B), A: uint8(outA*255 + 0.5)}
}

func (b *Builder) composingEditableText(obj *layout.Object) bool {
	return b.focus.object != nil && b.focus.marked != "" && b.focus.compositionNode != 0 && obj != nil && obj.Node != nil && uint32(obj.Node.ID) == b.focus.compositionNode
}

func (b *Builder) composeTextAtUTF16Offset(text string) string {
	runes := []rune(text)
	index, units := 0, 0
	for index < len(runes) && units < b.focus.compositionOffset {
		length := utf16.RuneLen(runes[index])
		if length < 0 {
			length = 1
		}
		units += length
		index++
	}
	marked := []rune(b.focus.marked)
	out := make([]rune, 0, len(runes)+len(marked))
	out = append(out, runes[:index]...)
	out = append(out, marked...)
	out = append(out, runes[index:]...)
	return string(out)
}

func (b *Builder) staleTextareaLiveText(obj *layout.Object) (string, bool, bool) {
	if obj == nil || obj.Node == nil || !obj.Node.Text() || b.arena == nil {
		return "", false, false
	}
	parent := obj.Node.Parent
	if parent == nil || parent.Data != "textarea" || !parent.InputValueInitialized {
		return "", false, false
	}
	live := parent.InputControlValue()
	if strings.ContainsAny(live, "\n\r") {
		return "", false, false
	}
	var laid strings.Builder
	var first *layout.Object
	for i := range b.arena.Objects {
		sib := &b.arena.Objects[i]
		if sib.Node == nil || !sib.Node.Text() || sib.Node.Parent != parent {
			continue
		}
		if first == nil {
			first = sib
		}
		laid.WriteString(sib.Node.DataContent)
	}
	if live == laid.String() {
		return "", false, false
	}
	isFirst := first != nil && obj.Node.ID == first.Node.ID && obj.X == first.X && obj.Y == first.Y && obj.W == first.W && obj.H == first.H
	if !isFirst {
		return "", false, true
	}
	return live, true, false
}

func (b *Builder) composingTextareaText(obj *layout.Object) bool {
	if b.focus.object == nil || b.focus.marked == "" || obj.Node == nil || b.focus.object.Node == nil {
		return false
	}
	if b.focus.object.Node.Data != "textarea" {
		return false
	}
	if obj.Node.Parent != b.focus.object.Node || !obj.Node.Text() {
		return false
	}
	for c := b.focus.object.Node.FirstChild; c != nil; c = c.NextSibling {
		if c.Text() {
			return obj.Node.ID == c.ID
		}
	}
	return false
}

func positionVariantActive(slot frame.FontSlot) bool {
	if slot.VariantPosition == "sub" || slot.VariantPosition == "super" {
		return true
	}
	f := slot.Features
	return strings.Contains(f, "subs") || strings.Contains(f, "sups")
}

func (b *Builder) applyTextGradient(cmd *DisplayCmd) {
	if b.textGradient == nil {
		return
	}
	cmd.Text.Gradient = b.textGradient.linear
	cmd.Text.RadialGradient = b.textGradient.radial
	cmd.Text.GradientRect = b.textGradient.rect
	cmd.Text.HasGradientRect = true
}

func (b *Builder) appendRun(text string, rect frame.Rect, s *style.ComputedStyle, color frame.Color, opacity float32) {
	b.appendRunOrdered(text, rect, s, color, opacity, nil, nil)
}

func (b *Builder) appendRunOrdered(text string, rect frame.Rect, s *style.ComputedStyle, color frame.Color, opacity float32, order []int, levels []byte) {
	b.appendRunGlyphs(text, rect, s, color, opacity, order, levels, true)
}

func isASCIIText(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func (b *Builder) appendRunGlyphs(text string, rect frame.Rect, s *style.ComputedStyle, color frame.Color, opacity float32, order []int, levels []byte, decorate bool) {
	fontSize := int32(s.FontSize*b.scale + 0.5)
	if fontSize <= 0 || isBlankText(text) {
		return
	}
	var slot frame.FontSlot
	var baseline int32
	if b.lastSlotStyle == s && b.lastSlotFontSize == fontSize {
		slot = b.lastSlot
		baseline = rect.Y0 + b.lastAscent
	} else {
		slot = s.FontSlot()
		var ascent int32
		if b.metrics != nil {
			ascent, _, _ = b.metrics.LineMetrics(fontSize, slot)
		} else {
			ascent = int32(s.FontSize * b.scale * 0.8)
		}
		b.lastSlotStyle = s
		b.lastSlotFontSize = fontSize
		b.lastSlot = slot
		b.lastAscent = ascent
		baseline = rect.Y0 + ascent
	}
	slot = layout.SynthesizePositionFor(b.metrics, fontSize, text, slot)
	letterSpacing := int32(s.LetterSpacing * b.scale)
	wordSpacing := int32(s.WordSpacing * b.scale)
	var glyphs []GlyphRun
	if len(order) == 0 && len(levels) == 0 && (s.WritingMode == "" || s.WritingMode == "horizontal-tb") && isASCIIText(text) && slot.SynthPosition == "" && !positionVariantActive(slot) {
		n := len(text)
		glyphs = b.allocGlyphs(n)
		if b.metrics != nil {
			pen := int32(0)
			var km layout.KernMetrics
			if b.metrics != nil {
				km, _ = b.metrics.(layout.KernMetrics)
			}
			for k := 0; k < n; k++ {
				r := rune(text[k])
				x := rect.X0 + pen>>6
				glyphs[k] = GlyphRun{Rune: r, X: x, SubX: pen & 63, Y: baseline, Size: fontSize, Slot: slot}
				pen += b.metrics.GlyphAdvanceFixed(fontSize, r, slot)
				if km != nil && k < n-1 {
					pen += km.PairAdvanceFixed(fontSize, r, rune(text[k+1]), slot)
				}
				if k < n-1 {
					pen += letterSpacing * 64
				}
				if r == ' ' {
					pen += wordSpacing * 64
				}
			}
		} else {
			x := rect.X0
			advance := fontSize / 2
			for k := 0; k < n; k++ {
				r := rune(text[k])
				glyphs[k] = GlyphRun{Rune: r, X: x, Y: baseline, Size: fontSize, Slot: slot}
				x += advance
				if k < n-1 {
					x += letterSpacing
				}
				if r == ' ' {
					x += wordSpacing
				}
			}
		}
	} else {
		runes := []rune(text)
		if len(runes) == 0 {
			return
		}
		if vglyphs, ok := b.verticalGlyphs(runes, rect, s, slot, fontSize, letterSpacing, wordSpacing, order, levels); ok {
			cmd := DisplayCmd{
				Kind: CmdText,
				Rect: rect,
				Text: TextRun{
					Glyphs: vglyphs,
					Color:  color,
				},
				Opacity: opacity,
			}
			b.applyTextGradient(&cmd)
			b.list.Append(cmd)
			return
		}
		glyphs = b.allocGlyphs(len(runes))
		if b.metrics != nil {
			var shapedGIDs []uint16
			var shapedAdvs []int32
			shaped := false
			if sm, ok := b.metrics.(layout.ShapeMetrics); ok {
				shapedGIDs, shapedAdvs, shaped = sm.ShapeTextFixed(fontSize, text, slot)
			}
			var km layout.KernMetrics
			if !shaped {
				km, _ = b.metrics.(layout.KernMetrics)
			}
			pen := int32(0)
			var prevRune rune
			for k := range runes {
				logical := logicalRune(order, k)
				r := runes[logical]
				drawRune := mirrorRune(r, bidiLevel(levels, k))
				var nextRune rune
				if logical+1 < len(runes) {
					nextRune = runes[logical+1]
				}
				runeSlot := slot.WithEmojiPresentation(r, nextRune)
				if !shaped && km != nil && prevRune != 0 {
					pen += km.PairAdvanceFixed(fontSize, prevRune, r, slot)
				}
				x := rect.X0 + pen>>6
				gr := GlyphRun{Rune: drawRune, X: x, SubX: pen & 63, Y: baseline, Size: fontSize, Slot: runeSlot}
				if shaped && logical >= 0 && logical < len(shapedGIDs) {
					gr.GlyphID = shapedGIDs[logical]
				}
				glyphs[k] = gr
				if shaped && logical >= 0 && logical < len(shapedAdvs) {
					pen += shapedAdvs[logical]
				} else {
					pen += b.metrics.GlyphAdvanceFixed(fontSize, r, runeSlot)
				}
				prevRune = r
				if k < len(runes)-1 {
					pen += letterSpacing * 64
				}
				if r == ' ' {
					pen += wordSpacing * 64
				}
			}
		} else {
			x := rect.X0
			advance := fontSize / 2
			for k := range runes {
				logical := logicalRune(order, k)
				r := runes[logical]
				drawRune := mirrorRune(r, bidiLevel(levels, k))
				glyphs[k] = GlyphRun{Rune: drawRune, X: x, Y: baseline, Size: fontSize, Slot: slot}
				x += advance
				if k < len(runes)-1 {
					x += letterSpacing
				}
				if r == ' ' {
					x += wordSpacing
				}
			}
		}
	}
	cmd := DisplayCmd{
		Kind: CmdText,
		Rect: rect,
		Text: TextRun{
			Glyphs: glyphs,
			Color:  color,
		},
		Opacity: opacity,
	}
	b.applyTextGradient(&cmd)
	b.list.Append(cmd)
	if decorate {
		b.appendTextDecoration(text, rect, s, baseline, color, opacity, nil, true)
	}
}

func (b *Builder) runBaseline(rect frame.Rect, s *style.ComputedStyle) int32 {
	fontSize := int32(s.FontSize*b.scale + 0.5)
	if b.metrics != nil {
		ascent, _, _ := b.metrics.LineMetrics(fontSize, s.FontSlot())
		return rect.Y0 + ascent
	}
	return rect.Y0 + int32(s.FontSize*b.scale*0.8)
}

func (b *Builder) appendTextDecoration(text string, rect frame.Rect, s *style.ComputedStyle, baseline int32, color frame.Color, opacity float32, clip *frame.Rect, declaredColor bool) {
	if s == nil || s.TextDecoration == style.TextDecorationNone || isBlankText(text) || b.scale <= 0 {
		return
	}
	fontSize := int32(s.FontSize * b.scale)
	if fontSize <= 0 {
		return
	}
	explicitThickness := s.TextDecorationThickness > 0
	thicknessCSS := s.FontSize / 16
	if explicitThickness {
		thicknessCSS = s.TextDecorationThickness
	}
	thickness := int32(thicknessCSS * b.scale)
	if thickness < 1 {
		thickness = 1
	}
	height := thickness
	barThickness := thickness
	gap := int32(0)
	switch s.TextDecorationStyle {
	case style.TextDecorationStyleDouble:
		if !explicitThickness {
			barThickness = int32(b.scale)
			if barThickness < 1 {
				barThickness = 1
			}
			gap = barThickness
			height = barThickness*2 + gap
		} else if thickness >= 3 {
			barThickness = thickness / 3
			if barThickness < 1 {
				barThickness = 1
			}
			gap = thickness - barThickness*2
			if gap < 1 {
				barThickness = (thickness - 1) / 2
				gap = 1
			}
			height = thickness
		}
	case style.TextDecorationStyleDotted, style.TextDecorationStyleDashed:
		if !explicitThickness {
			thickness = int32(2 * b.scale)
			if thickness < 1 {
				thickness = 1
			}
			height = thickness
		}
	case style.TextDecorationStyleWavy:
		waveHeight := int32(4 * b.scale)
		if waveHeight < 4 {
			waveHeight = 4
		}
		if height < waveHeight {
			height = waveHeight
		}
	}
	deco := color
	if declaredColor && s.TextDecorationColor.A > 0 {
		deco = convertColor(s.TextDecorationColor)
	}
	appendLine := func(top, doubleHeight, doubleGap int32) {
		switch s.TextDecorationStyle {
		case style.TextDecorationStyleDouble:
			if doubleGap == 0 {
				b.appendDecorationBar(frame.Rect4(rect.X0, top, rect.X1, top+doubleHeight), deco, opacity, clip)
				return
			}
			b.appendDecorationBar(frame.Rect4(rect.X0, top, rect.X1, top+barThickness), deco, opacity, clip)
			b.appendDecorationBar(frame.Rect4(rect.X0, top+barThickness+doubleGap, rect.X1, top+doubleHeight), deco, opacity, clip)
		case style.TextDecorationStyleDotted:
			b.appendDecorationPattern(rect.X0, rect.X1, top, height, thickness, thickness, deco, opacity, clip)
		case style.TextDecorationStyleDashed:
			b.appendDecorationPattern(rect.X0, rect.X1, top, height, int32(6*b.scale), int32(4*b.scale), deco, opacity, clip)
		case style.TextDecorationStyleWavy:
			b.appendDecorationWave(rect.X0, rect.X1, top, height, deco, opacity, clip)
		default:
			b.appendDecorationBar(frame.Rect4(rect.X0, top, rect.X1, top+height), deco, opacity, clip)
		}
	}
	doubleHeight, doubleGap := height, gap
	if !explicitThickness && s.TextDecorationStyle == style.TextDecorationStyleDouble {
		doubleHeight = barThickness * 4
		doubleGap = barThickness * 2
	}
	if s.TextDecoration&style.TextDecorationUnderline != 0 {
		offset := int32(0)
		if s.TextUnderlineOffset != 0 {
			offset = int32(s.TextUnderlineOffset * b.scale)
		} else if explicitThickness {
			offset = int32(math.Ceil(float64(thicknessCSS)/2) * float64(b.scale))
		} else {
			switch s.TextDecorationStyle {
			case style.TextDecorationStyleDotted, style.TextDecorationStyleDashed:
				offset = 0
			case style.TextDecorationStyleDouble:
				offset = int32(b.scale)
			case style.TextDecorationStyleWavy:
				offset = int32(2 * b.scale)
			default:
				offset = int32(math.Ceil(float64(thicknessCSS)/2) * float64(b.scale))
			}
		}
		appendLine(baseline+offset, doubleHeight, doubleGap)
	}
	if s.TextDecoration&style.TextDecorationOverline != 0 {
		appendLine(rect.Y0-doubleHeight, doubleHeight, doubleGap)
	}
	if s.TextDecoration&style.TextDecorationLineThrough != 0 {
		center := baseline - int32(s.FontSize*b.scale*5/16)
		top := center - height/2
		if s.TextDecorationStyle == style.TextDecorationStyleDouble {
			top = center
		}
		appendLine(top, height, gap)
	}
}

func (b *Builder) appendDecorationBar(rect frame.Rect, color frame.Color, opacity float32, clip *frame.Rect) {
	if clip != nil {
		rect = rect.Intersection(*clip)
	}
	if rect.Empty() {
		return
	}
	b.list.Append(DisplayCmd{Kind: CmdFill, Rect: rect, Color: color, Opacity: opacity})
}

func (b *Builder) appendDecorationPattern(x0, x1, y0, height, on, off int32, color frame.Color, opacity float32, clip *frame.Rect) {
	if on < 1 {
		on = 1
	}
	if off < 1 {
		off = 1
	}
	for x := x0; x < x1; x += on + off {
		end := x + on
		if end > x1 {
			end = x1
		}
		b.appendDecorationBar(frame.Rect4(x, y0, end, y0+height), color, opacity, clip)
	}
}

func (b *Builder) appendDecorationWave(x0, x1, y0, height int32, color frame.Color, opacity float32, clip *frame.Rect) {
	if height <= 1 || x1 <= x0 {
		b.appendDecorationBar(frame.Rect4(x0, y0, x1, y0+height), color, opacity, clip)
		return
	}
	period := int32(10 * b.scale)
	if period < 10 {
		period = 10
	}
	profile := [...]int32{3, 3, 3, 2, 1, 0, 0, 1, 2, 3}
	starts := make([]int32, height)
	for i := range starts {
		starts[i] = -1
	}
	for x := x0; x < x1; x++ {
		phase := (x - x0) % period
		row := profile[phase*10/period] * (height - 1) / 3
		for other, start := range starts {
			if start >= 0 && int32(other) != row {
				b.appendDecorationBar(frame.Rect4(start, y0+int32(other), x, y0+int32(other)+1), color, opacity, clip)
				starts[other] = -1
			}
		}
		if starts[row] < 0 {
			starts[row] = x
		}
	}
	for row, start := range starts {
		if start >= 0 {
			b.appendDecorationBar(frame.Rect4(start, y0+int32(row), x1, y0+int32(row)+1), color, opacity, clip)
		}
	}
}

func isBlankText(text string) bool {
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\f' {
			return false
		}
	}
	return true
}

func logicalRune(order []int, k int) int {
	if k >= len(order) {
		return k
	}
	return order[k]
}

func bidiLevel(levels []byte, k int) byte {
	if k >= len(levels) {
		return 0
	}
	return levels[k]
}

func paintWritingVertical(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	switch s.WritingMode {
	case "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
		return true
	}
	return false
}

func paintUprightRune(r rune) bool {
	return (r >= 0x1100 && r <= 0x11FF) ||
		(r >= 0x2E80 && r <= 0x9FFF) ||
		(r >= 0xA960 && r <= 0xA97F) ||
		(r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0x2600 && r <= 0x27BF) ||
		(r >= 0x1F000 && r <= 0x1FAFF) ||
		(r >= 0x20000 && r <= 0x2FA1F)
}

func paintStrongRTL(runes []rune) bool {
	for _, r := range runes {
		if (r >= 0x0590 && r <= 0x08FF) || (r >= 0xFB1D && r <= 0xFDFF) || (r >= 0xFE70 && r <= 0xFEFF) {
			return true
		}
	}
	return false
}

func verticalGlyphRot(s *style.ComputedStyle, r rune) int8 {
	switch s.WritingMode {
	case "sideways-rl":
		return 1
	case "sideways-lr":
		return -1
	}
	if s.TextOrientation == "upright" {
		return 0
	}
	if s.TextOrientation == "sideways" {
		return 1
	}
	if paintUprightRune(r) {
		return 0
	}
	return 1
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func (b *Builder) verticalGlyphs(runes []rune, rect frame.Rect, s *style.ComputedStyle, slot frame.FontSlot, fontSize, letterSpacing, wordSpacing int32, order []int, levels []byte) ([]GlyphRun, bool) {
	if s == nil || !paintWritingVertical(s) || paintStrongRTL(runes) {
		return nil, false
	}
	advances := make([]int32, len(runes))
	total := int32(0)
	for k := range runes {
		r := runes[logicalRune(order, k)]
		var adv int32
		if b.metrics != nil {
			adv = int32(b.metrics.GlyphAdvanceFixed(fontSize, r, slot))
		} else {
			adv = (fontSize / 2) << 6
		}
		advances[k] = adv
		total += adv
		if k < len(runes)-1 {
			total += letterSpacing * 64
		}
		if r == ' ' {
			total += wordSpacing * 64
		}
	}
	advPx := total >> 6
	rectW := rect.X1 - rect.X0
	rectH := rect.Y1 - rect.Y0
	if abs32(rectH-advPx) > abs32(rectW-advPx) {
		return nil, false
	}
	var ascent int32
	if b.metrics != nil {
		ascent, _, _ = b.metrics.LineMetrics(fontSize, slot)
	} else {
		ascent = int32(float32(fontSize) * 0.8)
	}
	baselineCW := rect.X1 - ascent
	baselineCCW := rect.X0 + ascent
	glyphs := make([]GlyphRun, 0, len(runes))
	pen := int32(0)
	for k := range runes {
		logical := logicalRune(order, k)
		r := runes[logical]
		drawRune := mirrorRune(r, bidiLevel(levels, k))
		rot := verticalGlyphRot(s, r)
		var gx, gy int32
		switch rot {
		case 1:
			gx, gy = baselineCW, rect.Y0+((pen+32)>>6)
		case -1:
			gx, gy = baselineCCW, rect.Y1-(pen>>6)
		default:
			advPx := advances[k] >> 6
			gx = rect.X0
			if rectW > advPx {
				gx += (rectW - advPx) / 2
			}
			gy = rect.Y0 + (pen >> 6) + ascent
		}
		glyphs = append(glyphs, GlyphRun{Rune: drawRune, X: gx, Y: gy, Size: fontSize, Slot: slot, Rot: rot})
		pen += advances[k]
		if k < len(runes)-1 {
			pen += letterSpacing * 64
		}
		if r == ' ' {
			pen += wordSpacing * 64
		}
	}
	return glyphs, true
}

func (b *Builder) paintTextShadow(text string, rect frame.Rect, s *style.ComputedStyle, opacity float32, order []int, levels []byte) {
	for i := len(s.TextShadow) - 1; i >= 0; i-- {
		sh := s.TextShadow[i]
		dx := int32(sh.OffsetX * b.scale)
		dy := int32(sh.OffsetY * b.scale)
		shadowRect := frame.Rect4(
			rect.X0+dx,
			rect.Y0+dy,
			rect.X1+dx,
			rect.Y1+dy,
		)
		if shadowRect.Empty() {
			continue
		}
		color := convertColor(sh.Color)
		if sh.ColorIsCurrent {
			color = convertColor(s.Color)
		}
		sigma := float32(int32(sh.Blur*b.scale)) / 2
		if sigma <= 0 {
			b.appendTextShadowLayer(text, shadowRect, s, color, opacity, order, levels)
			continue
		}
		for _, tap := range textShadowTaps(sigma, len([]rune(text))) {
			tapRect := frame.Rect4(
				shadowRect.X0+tap.X,
				shadowRect.Y0+tap.Y,
				shadowRect.X1+tap.X,
				shadowRect.Y1+tap.Y,
			)
			b.appendTextShadowLayer(text, tapRect, s, color, opacity*tap.Weight, order, levels)
		}
	}
}

func (b *Builder) appendTextShadowLayer(text string, rect frame.Rect, s *style.ComputedStyle, color frame.Color, opacity float32, order []int, levels []byte) {
	if opacity <= 0 || color.A() == 0 {
		return
	}
	b.appendRunGlyphs(text, rect, s, color, opacity, order, levels, false)
	b.appendTextDecoration(text, rect, s, b.runBaseline(rect, s), color, opacity, nil, false)
}

type textShadowTap struct {
	X, Y   int32
	Weight float32
}

const textShadowTapGrid = 5

const textShadowTapBudget = 1 << 18

const textShadowStackLift = 1.25

func textShadowTaps(sigma float32, runes int) []textShadowTap {
	step := int32(math.Ceil(float64(sigma)))
	if step < 1 {
		step = 1
	}
	side := int32(textShadowTapGrid)
	if runes > 1 {
		for side > 1 && int64(side)*int64(side)*int64(runes) > textShadowTapBudget {
			side -= 2
		}
	}
	radius := side / 2
	taps := make([]textShadowTap, 0, (2*radius+1)*(2*radius+1))
	var total float64
	twoSigmaSquared := 2 * float64(sigma) * float64(sigma)
	for y := -radius; y <= radius; y++ {
		for x := -radius; x <= radius; x++ {
			ox, oy := x*step, y*step
			w := math.Exp(-(float64(ox)*float64(ox) + float64(oy)*float64(oy)) / twoSigmaSquared)
			taps = append(taps, textShadowTap{X: ox, Y: oy, Weight: float32(w)})
			total += w
		}
	}
	for i := range taps {
		taps[i].Weight = float32(float64(taps[i].Weight) / total * textShadowStackLift)
	}
	return taps
}
