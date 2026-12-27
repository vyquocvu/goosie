package paint

import (
	"math"
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func (b *Builder) paintPlaceholder(obj *layout.Object, opacity float32, clip *frame.Rect) {
	s := obj.Style
	if s == nil || obj.Node == nil || !obj.Node.Element() {
		return
	}
	text := obj.Node.GetAttribute("placeholder")
	if text == "" || controlText(obj) != "" {
		return
	}
	if b.focus.object != nil && b.focus.object == obj && b.focus.marked != "" {
		return
	}
	col := frame.RGB(117, 117, 117)
	op := opacity
	var ps *style.ComputedStyle
	if b.arena != nil && b.arena.PlaceholderStyles != nil {
		if declared, ok := b.arena.PlaceholderStyles[obj.Node.ID]; ok && declared != nil {
			ps = declared
			col = convertColor(ps.Color)
			op = opacity * ps.Opacity
		}
	}
	x0, y0, x1, y1 := obj.ContentRect()
	content := frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale)
	leftInset := int32(0)
	borderTop, borderBottom, borderLeft, borderRight := placeholderBorderWidths(ps, b.scale)
	if ps != nil {
		leftInset = borderLeft + placeholderPaddingTruncate(ps.PaddingLeft, b.scale)
	}
	ink := controlTextRect(frame.Rect4(content.X0+leftInset, content.Y0, content.X1, content.Y1), text, s, b.scale, b.metrics)
	if clip != nil {
		ink = ink.Intersection(*clip)
	}
	if ink.Empty() {
		return
	}
	if ps != nil {
		box := placeholderPseudoBox(content, s, ps, borderTop, borderBottom, b.scale)
		b.appendPlaceholderBackground(ps, box.background, op)
		b.appendPlaceholderBorder(ps, box, borderLeft, borderRight, op)
	}
	b.appendRunGlyphs(text, ink, s, col, op, nil, nil, false)
	b.appendTextDecoration(text, ink, s, b.runBaseline(ink, s), col, op, &content, true)
	if ps != nil && !decorationMatchesHost(ps, s) {
		b.appendTextDecoration(text, ink, ps, b.runBaseline(ink, ps), col, op, &content, true)
	}
}

func placeholderBorderFloor(cssPx float32, scale float32) int32 {
	if cssPx <= 0 {
		return 0
	}
	if w := int32(cssPx * scale); w > 0 {
		return w
	}
	return 1
}

func placeholderPaddingTruncate(cssPx float32, scale float32) int32 {
	if cssPx <= 0 {
		return 0
	}
	return int32(cssPx * scale)
}

func placeholderBorderWidths(ps *style.ComputedStyle, scale float32) (int32, int32, int32, int32) {
	if ps == nil {
		return 0, 0, 0, 0
	}
	widths := ps.UsedBorderWidths()
	return placeholderBorderFloor(widths[0], scale), placeholderBorderFloor(widths[2], scale),
		placeholderBorderFloor(widths[3], scale), placeholderBorderFloor(widths[1], scale)
}

type placeholderBox struct {
	background frame.Rect
	edgeTop    int32
	edgeBottom int32
	left       int32
	right      int32
}

func placeholderPseudoBox(content frame.Rect, host, pseudo *style.ComputedStyle, top, bottom int32, scale float32) placeholderBox {
	hostTop := placeholderPaddingTruncate(host.PaddingTop, scale)
	hostBottom := placeholderPaddingTruncate(host.PaddingBottom, scale)
	padTop := placeholderPaddingTruncate(pseudo.PaddingTop, scale)
	padBottom := placeholderPaddingTruncate(pseudo.PaddingBottom, scale)
	return placeholderBox{
		background: frame.Rect4(
			content.X0+top,
			content.Y0-min32(hostTop, padTop),
			content.X1-bottom,
			content.Y1+min32(hostBottom, padBottom),
		),
		edgeTop:    content.Y0 - min32(hostTop, padTop+top),
		edgeBottom: content.Y1 + min32(hostBottom, padBottom+bottom),
		left:       content.X0,
		right:      content.X1,
	}
}

func (b *Builder) appendPlaceholderBackground(ps *style.ComputedStyle, rect frame.Rect, opacity float32) {
	if ps.BackgroundColor.A == 0 || rect.Empty() {
		return
	}
	b.list.Append(DisplayCmd{Kind: CmdFill, Rect: rect, Color: convertColor(ps.BackgroundColor), Opacity: opacity})
}

func (b *Builder) appendPlaceholderBorder(ps *style.ComputedStyle, box placeholderBox, left, right int32, opacity float32) {
	edges := []struct {
		color css.Color
		rect  frame.Rect
	}{
		{ps.BorderTopColor, frame.Rect4(box.left, box.edgeTop, box.right, box.background.Y0)},
		{ps.BorderBottomColor, frame.Rect4(box.left, box.background.Y1, box.right, box.edgeBottom)},
		{ps.BorderLeftColor, frame.Rect4(box.left, box.edgeTop, box.left+left, box.edgeBottom)},
		{ps.BorderRightColor, frame.Rect4(box.right-right, box.edgeTop, box.right, box.edgeBottom)},
	}
	for _, edge := range edges {
		if edge.color.A == 0 || edge.rect.Empty() {
			continue
		}
		b.list.Append(DisplayCmd{Kind: CmdFill, Rect: edge.rect, Color: convertColor(edge.color), Opacity: opacity})
	}
}

func decorationMatchesHost(pseudo, host *style.ComputedStyle) bool {
	return pseudo.TextDecoration == host.TextDecoration &&
		pseudo.TextDecorationStyle == host.TextDecorationStyle &&
		pseudo.TextDecorationColor == host.TextDecorationColor &&
		pseudo.TextDecorationThickness == host.TextDecorationThickness &&
		pseudo.TextUnderlineOffset == host.TextUnderlineOffset
}

func controlTextRect(rect frame.Rect, text string, s *style.ComputedStyle, scale float32, metrics layout.Metrics) frame.Rect {
	end := runeX(text, rect, s, len([]rune(text)), scale, metrics, nil)
	if end > rect.X0 && end < rect.X1 {
		rect.X1 = end
	}
	return rect
}

func (b *Builder) composeControlText(obj *layout.Object, text string) string {
	if b.focus.object == nil || b.focus.marked == "" || obj.Node == nil {
		return text
	}
	isInput := obj == b.focus.object
	isTextareaText := obj.Node.Parent == b.focus.object.Node && obj.Node.Text()
	if !isInput && !isTextareaText {
		return text
	}
	runes := []rune(text)
	caret := b.focus.caret
	if caret > len(runes) {
		caret = len(runes)
	}
	if caret < 0 {
		caret = 0
	}
	marked := []rune(b.focus.marked)
	out := make([]rune, 0, len(runes)+len(marked))
	out = append(out, runes[:caret]...)
	out = append(out, marked...)
	out = append(out, runes[caret:]...)
	return string(out)
}

func (b *Builder) paintControlSelectionHighlight(obj *layout.Object, rect frame.Rect, s *style.ComputedStyle, opacity float32) {
	if b.focus.object != obj || b.focus.markedLen == 0 {
		return
	}
	caret := b.focus.caret
	if caret < 0 {
		caret = 0
	}
	start := caret
	end := caret + b.focus.markedLen
	text := obj.Node.InputControlValue()
	if b.focus.marked != "" {
		text = b.composeControlText(obj, text)
	}
	xa := runeX(text, rect, s, start, b.scale, b.metrics, nil)
	xb := runeX(text, rect, s, end, b.scale, b.metrics, nil)
	x0, x1 := xa, xb
	if x1 < x0 {
		x0, x1 = x1, x0
	}
	if x1 <= x0 {
		return
	}
	b.list.Append(DisplayCmd{
		Kind:    CmdFill,
		Rect:    frame.Rect{X0: x0, Y0: rect.Y0, X1: x1, Y1: rect.Y1},
		Color:   selectionColor,
		Opacity: opacity,
	})
}

func controlDisabled(obj *layout.Object) bool {
	if obj == nil || obj.Node == nil {
		return false
	}
	node := obj.Node
	if node.HasAttribute("disabled") {
		return true
	}
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if parent.Data != "fieldset" || !parent.HasAttribute("disabled") {
			continue
		}
		insideFirstLegend := false
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if !child.Element() || child.Data != "legend" {
				continue
			}
			for current := node; current != nil && current != parent; current = current.Parent {
				if current == child {
					insideFirstLegend = true
					break
				}
			}
			break
		}
		if !insideFirstLegend {
			return true
		}
	}
	return false
}

func controlUnit(scale float32) int32 {
	unit := int32(math.Round(float64(scale)))
	if unit < 1 {
		unit = 1
	}
	return unit
}

func (b *Builder) appendControlFill(rect frame.Rect, color frame.Color, opacity float32, clip *frame.Rect) {
	if clip != nil {
		rect = rect.Intersection(*clip)
	}
	if rect.Empty() {
		return
	}
	b.list.Append(DisplayCmd{Kind: CmdFill, Rect: rect, Color: color, Opacity: opacity})
}

func (b *Builder) appendControlInteriorFill(obj *layout.Object, color frame.Color, opacity float32, clip *frame.Rect) {
	x0, y0, x1, y1 := obj.BorderRect()
	rect := frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale)
	rect = frame.Rect4(
		rect.X0+int32(obj.BorderLeft*b.scale),
		rect.Y0+int32(obj.BorderTop*b.scale),
		rect.X1-int32(obj.BorderRight*b.scale),
		rect.Y1-int32(obj.BorderBottom*b.scale),
	)
	b.appendControlFill(rect, color, opacity, clip)
}

func controlBackgroundIsWhite(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	bg := s.BackgroundColor
	return bg.A == 0 || (bg.R == 255 && bg.G == 255 && bg.B == 255 && bg.A == 255)
}

func controlTextWidth(b *Builder, text string, s *style.ComputedStyle) int32 {
	fontSize := int32(s.FontSize * b.scale)
	if fontSize <= 0 {
		return 0
	}
	width := int32(0)
	if b.metrics != nil {
		slot := s.FontSlot()
		for _, r := range text {
			width += b.metrics.GlyphAdvance(fontSize, r, slot)
		}
		return width
	}
	return int32(len([]rune(text))) * fontSize / 2
}

func (b *Builder) appendCircleRows(cx, cy, radius int32, color frame.Color, opacity float32, clip *frame.Rect) {
	if radius <= 0 {
		return
	}
	for dy := -radius; dy < radius; dy++ {
		offset := float64(dy) + 0.5
		half := int32(math.Sqrt(float64(radius*radius)-offset*offset) + 0.5)
		if half <= 0 {
			continue
		}
		if half > radius {
			half = radius
		}
		b.appendControlFill(frame.Rect4(cx-half, cy+dy, cx+half, cy+dy+1), color, opacity, clip)
	}
}

func (b *Builder) paintControlValue(obj *layout.Object, opacity float32, clip *frame.Rect) {
	s := obj.Style
	if s == nil || obj.Node == nil || !obj.Node.Element() {
		return
	}
	text := b.composeControlText(obj, obj.Node.InputControlValue())
	if text == "" {
		return
	}
	typ := strings.ToLower(obj.Node.GetAttribute("type"))
	switch typ {
	case "checkbox", "radio", "submit", "reset", "button":
		return
	case "date", "month", "time", "datetime-local", "datetime":
		if raw := obj.Node.InputControlValue(); text == raw {
			text = formatSegmentedControlValue(typ, raw)
		}
	}
	if obj.Node.GetAttribute("type") == "password" {
		text = strings.Repeat("•", len([]rune(text)))
	}
	x0, y0, x1, y1 := obj.ContentRect()
	rect := controlTextRect(frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale), text, s, b.scale, b.metrics)
	if rect.Empty() {
		return
	}
	if clip != nil {
		rect = rect.Intersection(*clip)
		if rect.Empty() {
			return
		}
	}
	b.paintControlSelectionHighlight(obj, rect, s, opacity)
	ink := frame.RGB(0, 0, 0)
	if s.Color.A > 0 {
		ink = convertColor(s.Color)
	}
	if controlDisabled(obj) {
		ink = frame.RGB(84, 84, 84)
	}
	b.appendRun(text, rect, s, ink, opacity)
}

func (b *Builder) paintCheckbox(obj *layout.Object, rect frame.Rect, opacity float32) {
	if rect.Empty() {
		return
	}
	checked := obj.Node != nil && obj.Node.InputChecked()
	fillColor := frame.RGB(255, 255, 255)
	borderColor := frame.RGB(117, 117, 117)
	checkColor := frame.RGB(0, 0, 0)
	if checked {
		fillColor = frame.RGB(0, 117, 255)
		if obj.Style != nil && obj.Style.AccentColor.A > 0 {
			fillColor = convertColor(obj.Style.AccentColor)
		}
		borderColor = fillColor
		checkColor = frame.RGB(255, 255, 255)
	}
	b.list.Append(DisplayCmd{
		Kind:    CmdFill,
		Rect:    rect,
		Color:   fillColor,
		Opacity: opacity,
	})
	b.list.Append(DisplayCmd{Kind: CmdFill, Rect: frame.Rect4(rect.X0, rect.Y0, rect.X1, rect.Y0+1), Color: borderColor, Opacity: opacity})
	b.list.Append(DisplayCmd{Kind: CmdFill, Rect: frame.Rect4(rect.X0, rect.Y1-1, rect.X1, rect.Y1), Color: borderColor, Opacity: opacity})
	b.list.Append(DisplayCmd{Kind: CmdFill, Rect: frame.Rect4(rect.X0, rect.Y0, rect.X0+1, rect.Y1), Color: borderColor, Opacity: opacity})
	b.list.Append(DisplayCmd{Kind: CmdFill, Rect: frame.Rect4(rect.X1-1, rect.Y0, rect.X1, rect.Y1), Color: borderColor, Opacity: opacity})

	if checked {
		cx := (rect.X0 + rect.X1) / 2
		cy := (rect.Y0 + rect.Y1) / 2
		b.list.Append(DisplayCmd{Kind: CmdFill, Rect: frame.Rect4(cx-3, cy-1, cx-2, cy+1), Color: checkColor, Opacity: opacity})
		b.list.Append(DisplayCmd{Kind: CmdFill, Rect: frame.Rect4(cx-2, cy, cx-1, cy+2), Color: checkColor, Opacity: opacity})
		b.list.Append(DisplayCmd{Kind: CmdFill, Rect: frame.Rect4(cx-1, cy+1, cx, cy+3), Color: checkColor, Opacity: opacity})
		b.list.Append(DisplayCmd{Kind: CmdFill, Rect: frame.Rect4(cx, cy, cx+1, cy+2), Color: checkColor, Opacity: opacity})
		b.list.Append(DisplayCmd{Kind: CmdFill, Rect: frame.Rect4(cx+1, cy-1, cx+2, cy+1), Color: checkColor, Opacity: opacity})
		b.list.Append(DisplayCmd{Kind: CmdFill, Rect: frame.Rect4(cx+2, cy-2, cx+3, cy), Color: checkColor, Opacity: opacity})
	}
}

func (b *Builder) paintRadio(obj *layout.Object, rect frame.Rect, opacity float32) {
	if rect.Empty() {
		return
	}
	b.list.Append(DisplayCmd{
		Kind:    CmdFill,
		Rect:    rect,
		Color:   frame.RGB(255, 255, 255),
		Opacity: opacity,
	})
	borderColor := frame.RGB(117, 117, 117)
	cx := (rect.X0 + rect.X1) / 2
	cy := (rect.Y0 + rect.Y1) / 2
	rx := (rect.X1 - rect.X0) / 2
	ry := (rect.Y1 - rect.Y0) / 2
	for dy := -ry; dy <= ry; dy++ {
		for dx := -rx; dx <= rx; dx++ {
			dist := float32(dx*dx)/float32(rx*rx) + float32(dy*dy)/float32(ry*ry)
			if dist >= 0.7 && dist <= 1.1 {
				b.list.Append(DisplayCmd{
					Kind:    CmdFill,
					Rect:    frame.Rect4(cx+dx, cy+dy, cx+dx+1, cy+dy+1),
					Color:   borderColor,
					Opacity: opacity,
				})
			}
		}
	}

	if obj.Node != nil && obj.Node.InputChecked() {
		dotColor := frame.RGB(0, 0, 0)
		if obj.Style != nil && obj.Style.AccentColor.A > 0 {
			dotColor = frame.RGBA(obj.Style.AccentColor.R, obj.Style.AccentColor.G, obj.Style.AccentColor.B, 255)
		}
		dotR := rx / 3
		if dotR < 1 {
			dotR = 1
		}
		for dy := -dotR; dy <= dotR; dy++ {
			for dx := -dotR; dx <= dotR; dx++ {
				if float32(dx*dx)+float32(dy*dy) <= float32(dotR*dotR)+1 {
					b.list.Append(DisplayCmd{
						Kind:    CmdFill,
						Rect:    frame.Rect4(cx+dx, cy+dy, cx+dx+1, cy+dy+1),
						Color:   dotColor,
						Opacity: opacity,
					})
				}
			}
		}
	}
}

func (b *Builder) paintColorSwatch(obj *layout.Object, opacity float32, clip *frame.Rect) {
	if obj == nil || obj.Node == nil {
		return
	}
	raw := obj.Node.InputControlValue()
	if raw == "" {
		raw = "#000000"
	}
	parsed, ok := css.ParseColor(raw)
	if !ok {
		parsed = css.Color{R: 0, G: 0, B: 0, A: 255}
	}
	x0, y0, x1, y1 := obj.ContentRect()
	content := frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale)
	if content.Empty() {
		return
	}
	unit := controlUnit(b.scale)
	if controlDisabled(obj) && obj.Style != nil && obj.Style.BackgroundColor.A > 0 &&
		obj.Style.BackgroundColor.R == 239 && obj.Style.BackgroundColor.G == 239 && obj.Style.BackgroundColor.B == 239 {
		b.appendControlInteriorFill(obj, frame.RGB(238, 238, 238), opacity, clip)
	}
	outer := frame.Rect4(content.X0+2*unit, content.Y0+4*unit, content.X1-2*unit, content.Y1-4*unit)
	if outer.X1-outer.X0 < 2*unit {
		centerX := (content.X0 + content.X1) / 2
		outer.X0 = centerX - unit
		outer.X1 = centerX + unit
	}
	if outer.Y1-outer.Y0 < 2*unit {
		centerY := (content.Y0 + content.Y1) / 2
		outer.Y0 = centerY - unit
		outer.Y1 = centerY + unit
	}
	outer = outer.Intersection(content)
	if clip != nil {
		outer = outer.Intersection(*clip)
	}
	if outer.Empty() {
		return
	}
	b.appendControlFill(outer, frame.RGB(119, 119, 119), opacity, nil)
	inner := frame.Rect4(outer.X0+unit, outer.Y0+unit, outer.X1-unit, outer.Y1-unit)
	if inner.Empty() {
		return
	}
	b.appendControlFill(inner, convertColor(parsed), opacity, nil)
}

func (b *Builder) paintFileControl(obj *layout.Object, opacity float32, clip *frame.Rect) {
	if obj == nil || obj.Node == nil || obj.Style == nil {
		return
	}
	x0, y0, x1, y1 := obj.ContentRect()
	rect := frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale)
	if clip != nil {
		rect = rect.Intersection(*clip)
	}
	if rect.Empty() {
		return
	}
	unit := controlUnit(b.scale)
	disabled := controlDisabled(obj)
	face := frame.RGB(239, 239, 239)
	edge := frame.RGB(118, 118, 118)
	ink := frame.RGB(0, 0, 0)
	if disabled {
		face = frame.RGB(238, 238, 238)
		edge = frame.RGB(171, 171, 171)
		ink = frame.RGB(84, 84, 84)
	}
	textW := controlTextWidth(b, "Choose File", obj.Style)
	buttonW := textW + 26*unit
	width := rect.X1 - rect.X0
	if buttonW > width {
		buttonW = width
	}
	if buttonW < 1 {
		buttonW = 1
	}
	button := frame.Rect4(rect.X0, rect.Y0, rect.X0+buttonW, rect.Y1)
	b.appendControlFill(button, face, opacity, nil)
	b.appendControlFill(frame.Rect4(button.X0, button.Y0, button.X1, button.Y0+unit), edge, opacity, nil)
	b.appendControlFill(frame.Rect4(button.X0, button.Y1-unit, button.X1, button.Y1), edge, opacity, nil)
	b.appendControlFill(frame.Rect4(button.X0, button.Y0, button.X0+unit, button.Y1), edge, opacity, nil)
	b.appendControlFill(frame.Rect4(button.X1-unit, button.Y0, button.X1, button.Y1), edge, opacity, nil)
	iconCX := button.X0 + 13*unit
	iconCY := (button.Y0 + button.Y1) / 2
	iconR := 5 * unit
	var iconClip frame.Rect
	if clip != nil {
		iconClip = *clip
	} else {
		iconClip = rect
	}
	b.appendCircleRows(iconCX, iconCY, iconR, ink, opacity, &iconClip)
	for i := int32(0); i < 3*unit; i++ {
		b.appendControlFill(frame.Rect4(iconCX+3*unit+i, iconCY+3*unit+i, iconCX+4*unit+i, iconCY+4*unit+i), ink, opacity, &iconClip)
	}
	textRect := frame.Rect4(button.X0+19*unit, button.Y0, button.X1-unit, button.Y1)
	if !textRect.Empty() {
		b.appendRun("Choose File", textRect, obj.Style, ink, opacity)
	}
	nameRect := frame.Rect4(button.X1+4*unit, rect.Y0, rect.X1, rect.Y1)
	if !nameRect.Empty() {
		b.appendRun("No file chosen", nameRect, obj.Style, ink, opacity)
	}
}

func formatSegmentedControlValue(typ, raw string) string {
	formatDate := func(v string) (string, bool) {
		parts := strings.Split(v, "-")
		if len(parts) != 3 {
			return "", false
		}
		year, m1 := parts[0], parts[1]
		day := parts[2]
		if len(year) != 4 || len(m1) != 2 || len(day) != 2 {
			return "", false
		}
		for _, p := range parts {
			for _, ch := range p {
				if ch < '0' || ch > '9' {
					return "", false
				}
			}
		}
		return m1 + "/" + day + "/" + year, true
	}
	formatTime := func(v string) (string, bool) {
		parts := strings.Split(v, ":")
		if len(parts) < 2 || len(parts) > 3 {
			return "", false
		}
		hour, err := strconv.Atoi(parts[0])
		if err != nil || hour < 0 || hour > 23 {
			return "", false
		}
		suffix := "AM"
		h12 := hour % 12
		if hour >= 12 {
			suffix = "PM"
		}
		if h12 == 0 {
			h12 = 12
		}
		hourText := strconv.Itoa(h12)
		if h12 < 10 {
			hourText = "0" + hourText
		}
		out := hourText + ":" + parts[1]
		if len(parts) == 3 && len(parts[2]) >= 2 {
			out += ":" + parts[2][:2]
		}
		return out + " " + suffix, true
	}
	switch typ {
	case "date":
		if v, ok := formatDate(raw); ok {
			return v
		}
	case "month":
		parts := strings.Split(raw, "-")
		if len(parts) == 2 && len(parts[0]) == 4 && len(parts[1]) == 2 {
			return parts[1] + "/" + parts[0]
		}
	case "time":
		if v, ok := formatTime(raw); ok {
			return v
		}
	case "datetime-local", "datetime":
		datePart, timePart, found := strings.Cut(raw, "T")
		if found {
			d, ok1 := formatDate(datePart)
			tv, ok2 := formatTime(timePart)
			if ok1 && ok2 {
				return d + ", " + tv
			}
		}
	}
	return raw
}

func (b *Builder) paintDatePlaceholder(obj *layout.Object, opacity float32, clip *frame.Rect) {
	if obj == nil || obj.Node == nil || obj.Style == nil {
		return
	}
	typ := strings.ToLower(obj.Node.GetAttribute("type"))
	switch typ {
	case "date", "month", "week", "time", "datetime-local", "datetime":
	default:
		return
	}
	x0, y0, x1, y1 := obj.ContentRect()
	rect := frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale)
	if rect.Empty() {
		return
	}
	disabled := controlDisabled(obj)
	if disabled && controlBackgroundIsWhite(obj.Style) {
		b.appendControlInteriorFill(obj, frame.RGB(248, 248, 248), opacity, clip)
	}
	if obj.Node.InputControlValue() == "" {
		var text string
		var ink frame.Color
		segmentInk := frame.RGB(0, 0, 0)
		if obj.Style.Color.A > 0 {
			segmentInk = convertColor(obj.Style.Color)
		}
		switch typ {
		case "date":
			text = "mm/dd/yyyy"
			ink = segmentInk
		case "month":
			text = "mm/yyyy"
			ink = segmentInk
		case "week":
			text = "yyyy-Www"
			ink = frame.RGB(117, 117, 117)
		case "time":
			text = "--:-- --"
			ink = frame.RGB(59, 59, 59)
		case "datetime-local", "datetime":
			text = "mm/dd/yyyy, --:-- --"
			ink = segmentInk
		}
		if disabled {
			ink = frame.RGB(84, 84, 84)
		}
		textRect := rect
		if clip != nil {
			textRect = textRect.Intersection(*clip)
		}
		if !textRect.Empty() {
			b.appendRun(text, textRect, obj.Style, ink, opacity)
		}
	}
	b.paintDateGlyph(obj, rect, typ, disabled, opacity, clip)
}

func (b *Builder) paintDateGlyph(obj *layout.Object, rect frame.Rect, typ string, disabled bool, opacity float32, clip *frame.Rect) {
	unit := controlUnit(b.scale)
	glyphW := 12 * unit
	glyphH := 12 * unit
	gx := rect.X1 - 4*unit - glyphW
	gy := (rect.Y0+rect.Y1)/2 - glyphH/2
	if gx < rect.X0 {
		gx = rect.X0
	}
	glyphClip := rect
	if clip != nil {
		glyphClip = glyphClip.Intersection(*clip)
	}
	if typ == "time" {
		b.paintClockGlyph(gx, gy, unit, disabled, opacity, &glyphClip)
		return
	}
	b.paintCalendarGlyph(gx, gy, unit, disabled, opacity, &glyphClip)
}

func (b *Builder) paintCalendarGlyph(gx, gy, unit int32, disabled bool, opacity float32, clip *frame.Rect) {
	outline := frame.RGB(127, 127, 127)
	bar := frame.RGB(0, 0, 0)
	if disabled {
		outline = frame.RGB(84, 84, 84)
		bar = frame.RGB(84, 84, 84)
	}
	parts := []struct {
		rect  frame.Rect
		color frame.Color
	}{
		{frame.Rect4(gx+2*unit, gy, gx+3*unit, gy+2*unit), outline},
		{frame.Rect4(gx+7*unit, gy, gx+8*unit, gy+2*unit), outline},
		{frame.Rect4(gx+unit, gy+unit, gx+11*unit, gy+3*unit), bar},
		{frame.Rect4(gx, gy+3*unit, gx+2*unit, gy+10*unit), outline},
		{frame.Rect4(gx+10*unit, gy+3*unit, gx+12*unit, gy+10*unit), outline},
		{frame.Rect4(gx, gy+10*unit, gx+12*unit, gy+11*unit), outline},
		{frame.Rect4(gx+unit, gy+11*unit, gx+11*unit, gy+12*unit), outline},
	}
	for _, part := range parts {
		b.appendControlFill(part.rect, part.color, opacity, clip)
	}
}

func (b *Builder) paintClockGlyph(gx, gy, unit int32, disabled bool, opacity float32, clip *frame.Rect) {
	ring := frame.RGB(127, 127, 127)
	hands := frame.RGB(59, 59, 59)
	if disabled {
		ring = frame.RGB(87, 87, 87)
		hands = frame.RGB(84, 84, 84)
	}
	cx := gx + 6*unit
	cy := gy + 6*unit
	radius := 5 * unit
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			dist := float64(dx*dx+dy*dy) / float64(radius*radius)
			if dist >= 0.72 && dist <= 1.08 {
				b.appendControlFill(frame.Rect4(cx+dx, cy+dy, cx+dx+1, cy+dy+1), ring, opacity, clip)
			}
		}
	}
	b.appendControlFill(frame.Rect4(cx, cy-3*unit, cx+unit, cy+unit), hands, opacity, clip)
	b.appendControlFill(frame.Rect4(cx+unit, cy+unit, cx+2*unit, cy+2*unit), hands, opacity, clip)
	b.appendControlFill(frame.Rect4(cx+2*unit, cy+2*unit, cx+3*unit, cy+3*unit), hands, opacity, clip)
}

func (b *Builder) paintRange(obj *layout.Object, opacity float32, clip *frame.Rect) {
	if obj == nil || obj.Node == nil || obj.Style == nil || b.scale <= 0 {
		return
	}
	x0, y0, x1, y1 := obj.ContentRect()
	unit := controlUnit(b.scale)
	contentX0 := int32(math.Round(float64(x0 * b.scale)))
	contentX1 := int32(math.Round(float64(x1 * b.scale)))
	contentY0 := int32(math.Round(float64(y0 * b.scale)))
	contentY1 := int32(math.Round(float64(y1 * b.scale)))
	contentH := contentY1 - contentY0
	diameter := 16 * unit
	if diameter > contentH && contentH > 0 {
		diameter = contentH
	}
	if diameter < 6 {
		diameter = 6
	}
	radius := diameter / 2
	left := contentX0 + radius
	right := contentX1 - radius
	centerY := (contentY0 + contentY1) / 2
	if right < left {
		left, right = contentX0, contentX1
	}
	minimum, hasMin := parseControlNumber(obj.Node.GetAttribute("min"))
	if !hasMin {
		minimum = 0
	}
	maximum, hasMax := parseControlNumber(obj.Node.GetAttribute("max"))
	if !hasMax {
		maximum = 100
	}
	if maximum < minimum {
		maximum = minimum
	}
	value, valid := parseControlNumber(obj.Node.InputControlValue())
	if !valid {
		value = minimum + (maximum-minimum)/2
	}
	fraction := float64(0.5)
	if maximum > minimum {
		fraction = (value - minimum) / (maximum - minimum)
	}
	if fraction < 0 {
		fraction = 0
	} else if fraction > 1 {
		fraction = 1
	}
	if obj.Style.Direction == "rtl" {
		fraction = 1 - fraction
	}
	thumbX := left + int32(math.Round(float64(right-left)*fraction))
	disabled := controlDisabled(obj)
	base := frame.RGB(239, 239, 239)
	active := frame.RGB(0, 117, 255)
	leftEdge := frame.RGB(59, 117, 186)
	rightEdge := frame.RGB(178, 178, 178)
	thumbRing := frame.RGB(59, 117, 186)
	if disabled {
		base = frame.RGB(250, 250, 250)
		active = frame.RGB(203, 203, 203)
		leftEdge = frame.RGB(211, 211, 211)
		thumbRing = frame.RGB(211, 211, 211)
	} else if obj.Style.AccentColor.A > 0 {
		active = frame.RGB(obj.Style.AccentColor.R, obj.Style.AccentColor.G, obj.Style.AccentColor.B)
		leftEdge = frame.RGB(178, 178, 178)
		thumbRing = frame.RGB(178, 178, 178)
	}
	trackHalf := 4 * unit
	if trackHalf*2 > contentH && contentH > 0 {
		trackHalf = contentH / 2
	}
	fillHalf := trackHalf - unit
	if fillHalf < 1 {
		fillHalf = 1
	}
	trackX0 := contentX0 + 3*unit
	trackX1 := contentX1 - 3*unit
	if trackX1 < trackX0 {
		trackX0, trackX1 = contentX0, contentX1
	}
	edgeTop := frame.Rect4(trackX0+2*unit, centerY-trackHalf, trackX1-2*unit, centerY-fillHalf)
	edgeBottom := frame.Rect4(trackX0+2*unit, centerY+fillHalf, trackX1-2*unit, centerY+trackHalf)
	b.appendRangeFill(edgeTop, rightEdge, opacity, clip)
	b.appendRangeFill(edgeBottom, rightEdge, opacity, clip)
	b.appendRangeFill(frame.Rect4(trackX0+unit, centerY-fillHalf, trackX1-unit, centerY+fillHalf), base, opacity, clip)
	b.appendCircleRows(trackX0+trackHalf, centerY, trackHalf, base, opacity, clip)
	b.appendCircleRows(trackX1-trackHalf, centerY, trackHalf, base, opacity, clip)
	activeEnd := thumbX
	if activeEnd < trackX0 {
		activeEnd = trackX0
	}
	if activeEnd > trackX1 {
		activeEnd = trackX1
	}
	b.appendRangeFill(frame.Rect4(trackX0+2*unit, centerY-trackHalf, activeEnd, centerY-fillHalf), leftEdge, opacity, clip)
	b.appendRangeFill(frame.Rect4(trackX0+2*unit, centerY+fillHalf, activeEnd, centerY+trackHalf), leftEdge, opacity, clip)
	b.appendRangeFill(frame.Rect4(trackX0+unit, centerY-fillHalf, activeEnd, centerY+fillHalf), active, opacity, clip)
	b.appendCircleRows(trackX0+trackHalf, centerY, trackHalf, active, opacity, clip)
	tickColor := frame.RGB(16, 16, 16)
	tickHeight := int32(math.Max(2, math.Round(float64(4*b.scale))))
	tickStart := left + int32(math.Round(float64(3*b.scale)))
	tickSpan := right - tickStart
	seenTicks := make(map[int32]struct{})
	for _, suggested := range obj.Node.DatalistOptions() {
		tickValue, ok := parseControlNumber(suggested)
		if !ok || tickValue < minimum || tickValue > maximum || maximum <= minimum {
			continue
		}
		tickFraction := (tickValue - minimum) / (maximum - minimum)
		if obj.Style.Direction == "rtl" {
			tickFraction = 1 - tickFraction
		}
		tickX := tickStart + int32(float64(tickSpan)*tickFraction)
		if _, duplicate := seenTicks[tickX]; duplicate {
			continue
		}
		seenTicks[tickX] = struct{}{}
		tickTop := centerY + radius + int32(math.Round(float64(5*b.scale)))
		b.appendRangeFill(frame.Rect4(tickX, tickTop, tickX+1, tickTop+tickHeight), tickColor, opacity, clip)
	}
	b.appendCircleRows(thumbX, centerY, radius, thumbRing, opacity, clip)
	innerRadius := radius - unit
	if innerRadius < 1 {
		innerRadius = 1
	}
	b.appendCircleRows(thumbX, centerY, innerRadius, active, opacity, clip)
}

func parseControlNumber(value string) (float64, bool) {
	number, err := strconv.ParseFloat(value, 64)
	return number, err == nil && !math.IsInf(number, 0) && !math.IsNaN(number)
}

func (b *Builder) appendRangeFill(rect frame.Rect, color frame.Color, opacity float32, clip *frame.Rect) {
	if clip != nil {
		rect = rect.Intersection(*clip)
	}
	if rect.Empty() {
		return
	}
	b.list.Append(DisplayCmd{Kind: CmdFill, Rect: rect, Color: color, Opacity: opacity})
}

func (b *Builder) paintButtonLabel(obj *layout.Object, opacity float32, clip *frame.Rect) {
	s := obj.Style
	if s == nil || obj.Node == nil {
		return
	}
	var text string
	if obj.Node.HasAttribute("value") {
		text = obj.Node.GetAttribute("value")
	} else {
		typ := strings.ToLower(obj.Node.GetAttribute("type"))
		switch typ {
		case "submit":
			text = "Submit"
		case "reset":
			text = "Reset"
		}
	}
	if text == "" {
		return
	}
	x0, y0, x1, y1 := obj.ContentRect()
	rect := frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale)
	if rect.Empty() {
		return
	}
	if clip != nil {
		rect = rect.Intersection(*clip)
		if rect.Empty() {
			return
		}
	}
	fontSize := int32(s.FontSize * b.scale)
	if fontSize <= 0 {
		return
	}
	runes := []rune(text)
	textW := int32(0)
	slot := s.FontSlot()
	if b.metrics != nil {
		for _, r := range runes {
			textW += b.metrics.GlyphAdvance(fontSize, r, slot)
		}
	} else {
		textW = int32(len(runes)) * fontSize / 2
	}
	rectW := rect.X1 - rect.X0
	if textW < rectW {
		rect.X0 += (rectW - textW) / 2
	}
	b.appendRun(text, rect, s, frame.RGB(0, 0, 0), opacity)
}

func (b *Builder) paintSelect(obj *layout.Object, opacity float32, clip *frame.Rect) {
	s := obj.Style
	if s == nil || obj.Node == nil {
		return
	}
	x0, y0, x1, y1 := obj.ContentRect()
	rect := frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale)
	if rect.Empty() {
		return
	}
	if clip != nil {
		rect = rect.Intersection(*clip)
		if rect.Empty() {
			return
		}
	}
	unit := controlUnit(b.scale)
	disabled := controlDisabled(obj)
	ink := frame.RGB(0, 0, 0)
	if s.Color.A > 0 {
		ink = convertColor(s.Color)
	}
	if disabled {
		if controlBackgroundIsWhite(s) {
			b.appendControlInteriorFill(obj, frame.RGB(251, 251, 251), opacity, clip)
		}
		ink = frame.RGB(166, 166, 166)
	}
	chevHalf := 5 * unit
	chevH := 6 * unit
	stroke := 2 * unit
	arrowReserve := 4*unit + 2*chevHalf + stroke
	arrowCX := rect.X1 - 4*unit - chevHalf
	textRect := rect
	if rect.X1-rect.X0 > arrowReserve {
		textRect.X1 = rect.X1 - arrowReserve
	}
	if option := obj.Node.SelectedOption(); option != nil {
		if text := option.OptionDisplayStyle(); text != "" {
			b.appendRun(text, textRect, s, ink, opacity)
		}
	}
	arrowTop := (rect.Y0+rect.Y1)/2 - chevH/2
	for i := int32(0); i < chevH; i++ {
		var travel int32
		if chevH > 1 {
			travel = (2 * chevHalf * i) / (chevH - 1)
		}
		leftCenter := arrowCX - chevHalf + travel
		rightCenter := arrowCX + chevHalf - travel
		b.appendControlFill(frame.Rect4(leftCenter-stroke/2, arrowTop+i, leftCenter+stroke-stroke/2, arrowTop+i+1), ink, opacity, clip)
		if rightCenter != leftCenter {
			b.appendControlFill(frame.Rect4(rightCenter-stroke/2, arrowTop+i, rightCenter+stroke-stroke/2, arrowTop+i+1), ink, opacity, clip)
		}
	}
}

func (b *Builder) paintFocus(obj *layout.Object, clip *frame.Rect) {
	if obj.Node == nil || obj.Style == nil ||
		(obj.Node.Data != "input" && obj.Node.Data != "textarea") {
		return
	}
	b.paintCaret(obj, clip)
	b.paintFocusRing(obj)
}

func controlText(obj *layout.Object) string {
	if obj.Node == nil {
		return ""
	}
	if obj.Node.Data == "input" || (obj.Node.Data == "textarea" && obj.Node.InputValueInitialized) {
		return obj.Node.InputControlValue()
	}
	for c := obj.Node.FirstChild; c != nil; c = c.NextSibling {
		if c.Text() {
			return c.DataContent
		}
	}
	return ""
}

func (b *Builder) paintCaret(obj *layout.Object, clip *frame.Rect) {
	s := obj.Style
	if s == nil {
		return
	}
	runes := []rune(controlText(obj))
	caret := b.focus.caret
	if caret > len(runes) {
		caret = len(runes)
	}
	if caret < 0 {
		caret = 0
	}
	fontSize := int32(s.FontSize * b.scale)
	if fontSize <= 0 {
		return
	}
	slot := s.FontSlot()
	x0, y0, _, y1 := obj.ContentRect()
	pen := int32(0)
	if order := obj.GlyphOrder; order != nil {
		visualSlot := len(order)
		for k, log := range order {
			if log == caret {
				visualSlot = k
				break
			}
		}
		for k := 0; k < visualSlot; k++ {
			r := runes[order[k]]
			if b.metrics != nil {
				pen += b.metrics.GlyphAdvanceFixed(fontSize, r, slot)
			} else {
				pen += fontSize / 2 * 64
			}
		}
	} else {
		for _, r := range runes[:caret] {
			if b.metrics != nil {
				pen += b.metrics.GlyphAdvanceFixed(fontSize, r, slot)
			} else {
				pen += fontSize / 2 * 64
			}
		}
	}
	x := x0 + float32((pen+32)>>6)
	rect := frame.RectF4(x, y0, x+1, y1).ToDevice(b.scale)
	if clip != nil {
		rect = rect.Intersection(*clip)
	}
	if rect.Empty() {
		return
	}
	caretColor := s.Color
	if s.CaretColor.A > 0 {
		caretColor = s.CaretColor
	}
	b.list.Append(DisplayCmd{
		Kind:    CmdFill,
		Rect:    rect,
		Color:   frame.RGB(caretColor.R, caretColor.G, caretColor.B),
		Opacity: float32(caretColor.A) / 255.0,
	})
}

func (b *Builder) paintFocusRing(obj *layout.Object) {
	if obj.Style != nil && obj.Style.OutlineStyle == "none" {
		return
	}
	x0, y0, x1, y1 := obj.BorderRect()
	if x1 <= x0 || y1 <= y0 {
		return
	}
	const gap = 2
	const thick = 2
	color := frame.RGB(0, 103, 244)
	outer := frame.RectF4(x0-gap, y0-gap, x1+gap, y1+gap).ToDevice(b.scale)
	inner := frame.RectF4(x0+thick-gap, y0+thick-gap, x1-thick+gap, y1-thick+gap).ToDevice(b.scale)
	strip := func(x0, y0, x1, y1 int32) {
		r := frame.Rect4(x0, y0, x1, y1)
		if r.Empty() {
			return
		}
		b.list.Append(DisplayCmd{
			Kind:    CmdFill,
			Rect:    r,
			Color:   color,
			Opacity: 1,
		})
	}
	strip(outer.X0, outer.Y0, outer.X1, inner.Y0)
	strip(outer.X0, inner.Y1, outer.X1, outer.Y1)
	strip(outer.X0, inner.Y0, inner.X0, inner.Y1)
	strip(inner.X1, inner.Y0, outer.X1, inner.Y1)
}

func listCounterStyle(t style.ListStyleType) string {
	switch t {
	case style.ListStyleDecimalLeadingZero:
		return "decimal-leading-zero"
	case style.ListStyleUpperRoman:
		return "upper-roman"
	case style.ListStyleLowerRoman:
		return "lower-roman"
	case style.ListStyleUpperAlpha:
		return "upper-alpha"
	case style.ListStyleLowerAlpha:
		return "lower-alpha"
	case style.ListStyleGeorgian:
		return "georgian"
	case style.ListStyleArmenian:
		return "armenian"
	default:
		return "decimal"
	}
}

func (b *Builder) paintMarker(obj *layout.Object, ordinal int) {
	s := obj.Style
	if s == nil || s.ListStyleType == style.ListStyleNone || s.Visibility != "visible" {
		return
	}
	var text string
	switch s.ListStyleType {
	case style.ListStyleDisc:
		text = "•"
	case style.ListStyleCircle:
		text = "◦"
	case style.ListStyleSquare:
		text = "▪"
	case style.ListStyleDecimal:
		text = strconv.Itoa(ordinal) + "."
	case style.ListStyleDecimalLeadingZero,
		style.ListStyleUpperRoman, style.ListStyleLowerRoman,
		style.ListStyleUpperAlpha, style.ListStyleLowerAlpha,
		style.ListStyleGeorgian, style.ListStyleArmenian:
		text = style.FormatCounter(ordinal, listCounterStyle(s.ListStyleType)) + "."
	default:
		return
	}
	fontSize := int32(s.FontSize * b.scale)
	if fontSize <= 0 {
		return
	}
	slot := s.FontSlot()
	width := int32(0)
	for _, r := range text {
		if b.metrics != nil {
			width += b.metrics.GlyphAdvance(fontSize, r, slot)
		} else {
			width += fontSize / 2
		}
	}
	if width <= 0 {
		return
	}
	gap := int32(0)
	if b.metrics != nil {
		gap = b.metrics.GlyphAdvance(fontSize, ' ', slot)
	}
	x0, y0, _, _ := obj.ContentRect()
	if line := firstTextObject(b.arena, obj); line != nil {
		_, ly, _, _ := line.ContentRect()
		y0 = ly
	}
	mx := int32(x0*b.scale) - width - gap
	my := int32(y0 * b.scale)
	rect := frame.Rect{X0: mx, Y0: my, X1: mx + width, Y1: my + fontSize}
	b.appendRun(text, rect, s, convertColor(s.Color), s.Opacity)
}

func firstTextObject(a *layout.Arena, obj *layout.Object) *layout.Object {
	for kid := obj.FirstKid; kid != 0; kid = a.Get(kid).NextSibling {
		k := a.Get(kid)
		if k.Style != nil && k.Style.Display == style.DisplayNone {
			continue
		}
		if k.Node != nil && k.Node.Text() && k.Node.DataContent != "" {
			return k
		}
		if d := firstTextObject(a, k); d != nil {
			return d
		}
	}
	return nil
}

func (b *Builder) paintProgress(obj *layout.Object, rect frame.Rect, opacity float32) {
	if rect.Empty() || obj.Node == nil {
		return
	}
	trackBg := frame.RGB(230, 230, 230)
	borderColor := frame.RGB(204, 204, 204)
	b.list.Append(DisplayCmd{
		Kind:  CmdFill,
		Rect:  rect,
		Color: trackBg,
	})
	b.list.Append(DisplayCmd{
		Kind: CmdBorder,
		Rect: rect,
		Border: BorderSpec{
			Top:    SideSpec{Width: 1, Color: borderColor},
			Right:  SideSpec{Width: 1, Color: borderColor},
			Bottom: SideSpec{Width: 1, Color: borderColor},
			Left:   SideSpec{Width: 1, Color: borderColor},
		},
	})
	valStr := obj.Node.InputControlValue()
	if valStr == "" {
		return
	}
	val, errVal := strconv.ParseFloat(valStr, 64)
	maxVal := 1.0
	if maxStr := obj.Node.GetAttribute("max"); maxStr != "" {
		if m, err := strconv.ParseFloat(maxStr, 64); err == nil && m > 0 {
			maxVal = m
		}
	}
	if errVal != nil || val < 0 {
		val = 0
	}
	if val > maxVal {
		val = maxVal
	}
	frac := float32(val / maxVal)
	if frac > 0 {
		fillW := int32(float32(rect.W()) * frac)
		if fillW > rect.W() {
			fillW = rect.W()
		}
		fillRect := frame.Rect4(rect.X0, rect.Y0, rect.X0+fillW, rect.Y1)
		barColor := frame.RGB(0, 117, 255)
		b.list.Append(DisplayCmd{
			Kind:  CmdFill,
			Rect:  fillRect,
			Color: barColor,
		})
	}
}

func (b *Builder) paintMeter(obj *layout.Object, rect frame.Rect, opacity float32) {
	if rect.Empty() || obj.Node == nil {
		return
	}
	trackBg := frame.RGB(230, 230, 230)
	borderColor := frame.RGB(204, 204, 204)
	b.list.Append(DisplayCmd{
		Kind:  CmdFill,
		Rect:  rect,
		Color: trackBg,
	})
	b.list.Append(DisplayCmd{
		Kind: CmdBorder,
		Rect: rect,
		Border: BorderSpec{
			Top:    SideSpec{Width: 1, Color: borderColor},
			Right:  SideSpec{Width: 1, Color: borderColor},
			Bottom: SideSpec{Width: 1, Color: borderColor},
			Left:   SideSpec{Width: 1, Color: borderColor},
		},
	})

	parseF := func(name string, def float64) float64 {
		s := obj.Node.GetAttribute(name)
		if s == "" {
			return def
		}
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			return v
		}
		return def
	}
	minVal := parseF("min", 0)
	maxVal := parseF("max", 1)
	if maxVal <= minVal {
		maxVal = minVal + 1
	}
	val := parseF("value", minVal)
	if val < minVal {
		val = minVal
	}
	if val > maxVal {
		val = maxVal
	}
	low := parseF("low", minVal)
	high := parseF("high", maxVal)
	opt := parseF("optimum", (minVal+maxVal)/2)

	meterColor := frame.RGB(40, 167, 69)
	if opt >= high {
		if val < low {
			meterColor = frame.RGB(220, 53, 69)
		} else if val < high {
			meterColor = frame.RGB(255, 193, 7)
		}
	} else if opt <= low {
		if val > high {
			meterColor = frame.RGB(220, 53, 69)
		} else if val > low {
			meterColor = frame.RGB(255, 193, 7)
		}
	} else {
		if val < low || val > high {
			meterColor = frame.RGB(255, 193, 7)
		}
	}

	frac := float32((val - minVal) / (maxVal - minVal))
	if frac > 0 {
		fillW := int32(float32(rect.W()) * frac)
		if fillW > rect.W() {
			fillW = rect.W()
		}
		fillRect := frame.Rect4(rect.X0, rect.Y0, rect.X0+fillW, rect.Y1)
		b.list.Append(DisplayCmd{
			Kind:  CmdFill,
			Rect:  fillRect,
			Color: meterColor,
		})
	}
}
