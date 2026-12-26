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

type boxPaintContext struct {
	x0, y0, x1, y1 float32
	rect           frame.Rect
	radius         frame.Corners
	backgroundClip frame.Rect
	clipRadius     frame.Corners
	opacity        float32
	hidden         bool
}

func boxDeclaresOpacity(obj *layout.Object) bool {
	if obj.Style == nil || obj.Node == nil {
		return false
	}
	return obj.Node.Element() || obj.Node.Parent == nil
}

func (b *Builder) fragmentOwnsDecorations(obj *layout.Object) bool {
	if obj.Node == nil || !obj.Node.Text() || obj.Node.Parent == nil {
		return true
	}
	generator, ok := b.arena.ForNode(obj.Node.Parent.ID)
	if !ok {
		return true
	}
	st := b.arena.Get(generator).Style
	return st == nil || st.Display.IsInlineContainer()
}

func (b *Builder) fragmentShadowOwnedByInlineParent(obj *layout.Object) bool {
	if obj.Node == nil || !obj.Node.Text() || obj.Node.Parent == nil {
		return false
	}
	generator, ok := b.arena.ForNode(obj.Node.Parent.ID)
	if !ok {
		return false
	}
	genObj := b.arena.Get(generator)
	return genObj.Style != nil && genObj.Style.Display.IsInlineContainer() && len(genObj.InlineFragments) > 0
}

func (b *Builder) paintInlineBoxShadowFragments(obj *layout.Object, opacity float32) {
	s := obj.Style
	if s == nil || len(s.BoxShadow) == 0 {
		return
	}
	for _, frag := range obj.InlineFragments {
		rect := frag.ToDevice(b.scale)
		if rect.Empty() {
			continue
		}
		radius := corners(s, rect, b.scale)
		b.paintBoxShadow(obj, boxPaintContext{
			x0:      frag.X0,
			y0:      frag.Y0,
			x1:      frag.X1,
			y1:      frag.Y1,
			rect:    rect,
			radius:  radius,
			opacity: opacity,
		})
	}
}

func (b *Builder) paintBox(id layout.ObjectID, inheritedClip *frame.Rect, ordinal int, inheritedOpacity float32, fixedCB bool) {
	obj := b.arena.Get(id)
	if obj.Style != nil && (obj.Style.Display == style.DisplayNone || obj.Style.ContentVisibility == "hidden") {
		return
	}
	isViewportFixed := obj.Style != nil && obj.Style.Position == style.PositionFixed && !fixedCB
	if isViewportFixed {
		inheritedClip = nil
	}
	if obj.Style != nil && obj.Style.Position == style.PositionAbsolute && absposEscapesScrollClip(b.arena, id) {
		inheritedClip = nil
	}
	if inheritedClip != nil && inheritedClip.Empty() {
		return
	}

	effective := inheritedOpacity
	groupOpacity := float32(0)
	if boxDeclaresOpacity(obj) {
		o := obj.Style.Opacity
		if o < 0 {
			o = 0
		} else if o > 1 {
			o = 1
		}
		if o > 0 && o < 1 && b.isCleanFadedGroup(obj) {
			groupOpacity = o
		} else {
			effective *= o
		}
	}
	if effective <= 0 {
		return
	}

	visibilityHidden := obj.Style != nil && obj.Style.Visibility != "visible"

	commandStart := b.list.Len()
	savedZBase := b.zBase
	savedZPath := b.list.ZPath()
	if z, ok := zIndexOf(obj.Style); ok {
		b.zBase = appendZKey(b.zBase, z, uint32(commandStart))
		b.list.SetZPath(b.zBase)
	}
	defer func() {
		b.zBase = savedZBase
		b.list.SetZPath(savedZPath)
	}()

	childClip := inheritedClip
	headConflict := len(b.groupHeadStack) > 0 && b.groupHeadStack[len(b.groupHeadStack)-1] == int32(commandStart)
	recordThis := groupOpacity > 0 && !headConflict
	if groupOpacity > 0 && headConflict {
		effective *= groupOpacity
	}
	var box boxPaintContext
	cvAutoSkipped := obj.Style != nil && obj.Style.ContentVisibility == "auto" && layout.ContentVisibilitySkipped(b.arena, obj)
	hasBox := obj.Style != nil
	if hasBox {
		box = b.paintContextFor(obj, effective)
		start := b.list.Len()
		if !box.hidden && !visibilityHidden {
			b.paintBoxDecoration(obj, box, ordinal, id)
			if !cvAutoSkipped {
				b.paintBoxContents(obj, box, inheritedClip)
			}
		}
		b.applyBoxEffects(obj, box, start)
		if inheritedClip != nil {
			clipCommands(b.list, start, *inheritedClip)
		}
		var overflowClipBuf frame.Rect
		childClip = b.overflowClip(obj, childClip, &overflowClipBuf)
		var clipPathBuf frame.Rect
		if obj.Style.Rare != nil && obj.Style.Rare.ClipPath != "" {
			if cp, ok := b.resolveClipPathInsetRect(obj); ok {
				clipCommands(b.list, start, cp)
				if childClip == nil {
					childClip = &cp
				} else {
					clipPathBuf = childClip.Intersection(cp)
					childClip = &clipPathBuf
				}
			}
		}
	}
	if recordThis {
		b.groupHeadStack = append(b.groupHeadStack, int32(commandStart))
	}
	if !cvAutoSkipped {
		b.paintChildren(obj, childClip, effective, fixedCB || isViewportFixed || establishesFixedContainingBlock(obj.Style))
	}
	if recordThis {
		b.groupHeadStack = b.groupHeadStack[:len(b.groupHeadStack)-1]
		b.list.AddGroup(groupOpacity, b.list.Len()-commandStart)
	}
	if hasBox {
		b.applyTransform(obj, commandStart, box.x0, box.y0, box.x1, box.y1)
	}
	if isViewportFixed && (b.rootScrollX != 0 || b.rootScrollY != 0) {
		fixedDX := int32(math.Round(float64(b.rootScrollX) * float64(b.scale)))
		fixedDY := int32(math.Round(float64(b.rootScrollY) * float64(b.scale)))
		if fixedDX != 0 || fixedDY != 0 {
			cmds := b.list.All()
			for i := commandStart; i < len(cmds); i++ {
				cmds[i].Rect.X0 += fixedDX
				cmds[i].Rect.X1 += fixedDX
				cmds[i].Rect.Y0 += fixedDY
				cmds[i].Rect.Y1 += fixedDY
				if !cmds[i].Clip.Empty() {
					cmds[i].Clip.X0 += fixedDX
					cmds[i].Clip.X1 += fixedDX
					cmds[i].Clip.Y0 += fixedDY
					cmds[i].Clip.Y1 += fixedDY
				}
				if cmds[i].Kind == CmdText {
					glyphs := cmds[i].Text.Glyphs
					for j := range glyphs {
						glyphs[j].X += fixedDX
						glyphs[j].Y += fixedDY
					}
				}
			}
		}
	}
}

func appendZKey(path string, z, order uint32) string {
	var part [8]byte
	part[0] = byte(z >> 24)
	part[1] = byte(z >> 16)
	part[2] = byte(z >> 8)
	part[3] = byte(z)
	part[4] = byte(order >> 24)
	part[5] = byte(order >> 16)
	part[6] = byte(order >> 8)
	part[7] = byte(order)
	return path + string(part[:])
}

func zIndexOf(s *style.ComputedStyle) (uint32, bool) {
	if s == nil || s.Position == style.PositionStatic {
		return 0, false
	}
	if s.HasZIndex {
		if s.ZIndex < 0 {
			return 0, false
		}
		return uint32(s.ZIndex), true
	}
	return 0, true
}

func (b *Builder) isCleanFadedGroup(obj *layout.Object) bool {
	for kid := obj.FirstKid; kid != 0; kid = b.arena.Get(kid).NextSibling {
		k := b.arena.Get(kid)
		if z, ok := zIndexOf(k.Style); ok && z > 0 {
			return false
		}
		if !b.isCleanFadedGroup(k) {
			return false
		}
	}
	return true
}

func clipCommands(list *List, start int, clip frame.Rect) {
	commands := list.All()
	for i := start; i < len(commands); i++ {
		if commands[i].Clip.Empty() {
			commands[i].Clip = clip
		} else {
			commands[i].Clip = commands[i].Clip.Intersection(clip)
		}
	}
}

func (b *Builder) paintContextFor(obj *layout.Object, opacity float32) boxPaintContext {
	x0, y0, x1, y1 := obj.BorderRect()
	rect := frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale)
	radius := corners(obj.Style, rect, b.scale)
	cx0, cy0, cx1, cy1 := obj.BgAreaRect(obj.Style.BackgroundClip)
	backgroundClip := rect.Intersection(frame.RectF4(cx0, cy0, cx1, cy1).ToDevice(b.scale))

	return boxPaintContext{
		x0:             x0,
		y0:             y0,
		x1:             x1,
		y1:             y1,
		rect:           rect,
		radius:         radius,
		backgroundClip: backgroundClip,
		clipRadius: radius.Shrunk(
			backgroundClip.Y0-rect.Y0, rect.X1-backgroundClip.X1,
			rect.Y1-backgroundClip.Y1, backgroundClip.X0-rect.X0).Normalized(float32(backgroundClip.W()), float32(backgroundClip.H())),
		opacity: opacity,
		hidden:  obj.Style.HasClip && (obj.Style.ClipTop >= obj.Style.ClipBottom || obj.Style.ClipLeft >= obj.Style.ClipRight),
	}
}

func (b *Builder) paintBoxDecoration(obj *layout.Object, paint boxPaintContext, ordinal int, id layout.ObjectID) {
	computed := obj.Style
	atomicPositionedInline := computed.Display.IsInlineContainer() && len(obj.InlineFragments) == 0 &&
		(computed.Position == style.PositionAbsolute || computed.Position == style.PositionFixed)
	paintsInlineFragments := !computed.Display.IsInlineContainer() || atomicPositionedInline || (obj.Node != nil && obj.Node.Text())
	if computed.Display.IsInlineContainer() && len(obj.InlineFragments) > 0 && len(computed.BoxShadow) > 0 {
		b.paintInlineBoxShadowFragments(obj, paint.opacity)
	}
	if paintsInlineFragments {
		owns := b.fragmentOwnsDecorations(obj)
		if owns && len(computed.BoxShadow) > 0 && !b.fragmentShadowOwnedByInlineParent(obj) {
			b.paintBoxShadow(obj, paint)
		}
		if owns {
			if (!solidTextClip(computed) || borderAreaTextClip(computed)) && (computed.BackgroundClip != style.BgBoxText || borderAreaTextClip(computed)) {
				b.paintOwnBackground(obj, paint, id)
			}
			b.paintInsetBoxShadow(obj, paint)
		} else if obj.Node != nil && obj.Node.Text() {
			b.paintFirstLineBackground(obj, paint)
		}
	}
	switch {
	case computed.Display.IsInlineContainer():
		if len(obj.InlineFragments) > 0 {
			b.paintInlineBorderFragments(obj, paint.opacity)
		} else if atomicPositionedInline {
			b.paintBorders(obj, paint.rect, paint.radius, paint.opacity)
			b.paintOutline(computed, paint.rect, paint.opacity)
		}
	case computed.Display != style.DisplayNone:
		b.paintBorders(obj, paint.rect, paint.radius, paint.opacity)
		b.paintOutline(computed, paint.rect, paint.opacity)
	}
	if computed.Display == style.DisplayListItem {
		b.paintMarker(obj, ordinal)
	}
}

func uniformStopsColor(stops []style.GradientStop) (css.Color, bool) {
	if len(stops) < 2 {
		return css.Color{}, false
	}
	c := stops[0].Color
	for i := 1; i < len(stops); i++ {
		if stops[i].Color != c {
			return css.Color{}, false
		}
	}
	return c, true
}

func borderAreaClip(s *style.ComputedStyle) bool {
	return s != nil && s.BackgroundClip == style.BgBoxBorderArea
}

func borderAreaTextClip(s *style.ComputedStyle) bool {
	if !borderAreaClip(s) || s.Rare == nil {
		return false
	}
	hasText, hasBorderArea := false, false
	for _, f := range strings.Fields(strings.ToLower(s.Rare.BackgroundClipRaw)) {
		if f == "text" {
			hasText = true
		}
		if f == "border-area" {
			hasBorderArea = true
		}
	}
	return hasText && hasBorderArea
}

func textClipColor(s *style.ComputedStyle) (css.Color, bool) {
	if s == nil || (s.BackgroundClip != style.BgBoxText && !borderAreaTextClip(s)) {
		return css.Color{}, false
	}
	raw := strings.TrimSpace(s.BackgroundImageRaw)
	lower := strings.ToLower(raw)
	hasURL := raw != "" && s.BackgroundGradient.Empty() && s.BackgroundRadialGradient.Empty()
	if hasURL {
		return css.Color{}, false
	}
	if strings.Contains(lower, "url(") {
		return css.Color{}, false
	}
	gradientCount := strings.Count(lower, "linear-gradient(") + strings.Count(lower, "radial-gradient(") + strings.Count(lower, "conic-gradient(")
	if gradientCount > 1 {
		return css.Color{}, false
	}
	if !s.BackgroundGradient.Empty() {
		return uniformStopsColor(s.BackgroundGradient.Stops)
	}
	if !s.BackgroundRadialGradient.Empty() {
		return uniformStopsColor(s.BackgroundRadialGradient.Stops)
	}
	if raw == "" && s.BackgroundColor.A > 0 {
		return s.BackgroundColor, true
	}
	return css.Color{}, false
}

func (b *Builder) textClipBackground(obj *layout.Object) (css.Color, bool) {
	for cur := obj; cur != nil; {
		if cur.Style != nil {
			if layers, ok := multiBackgroundLayers(cur); ok && layersHaveTextClip(layers) {
				if c, ok := blendedTextColor(cur, layers); ok {
					return c, true
				}
			}
			if c, ok := textClipColor(cur.Style); ok {
				return c, true
			}
		}
		if cur.Parent == 0 {
			break
		}
		cur = b.arena.Get(cur.Parent)
	}
	return css.Color{}, false
}

func (b *Builder) textClipGradientFor(obj *layout.Object) *textClipGradient {
	for cur := obj; cur != nil; {
		if cur.Style != nil && cur.Style.BackgroundClip == style.BgBoxText && !borderAreaTextClip(cur.Style) {
			s := cur.Style
			x0, y0, x1, y1 := cur.BgAreaRect(s.BackgroundOrigin)
			rect := frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale)
			if rect.Empty() {
				return nil
			}
			if !s.BackgroundGradient.Empty() {
				w, h := x1-x0, y1-y0
				lineLen := gradientLineLength(s.BackgroundGradient.Angle, w, h)
				g := gradient(s.BackgroundGradient, lineLen, 1)
				if !g.Empty() {
					return &textClipGradient{linear: g, rect: rect}
				}
				return nil
			}
			if !s.BackgroundRadialGradient.Empty() {
				w, h := x1-x0, y1-y0
				rx, ry, cx, cy := radialRadii(s.BackgroundRadialGradient, w, h)
				rg := radialGradient(s.BackgroundRadialGradient, rx, ry, cx, cy, 1)
				if !rg.Empty() {
					rg.Rx = rx * b.scale
					rg.Ry = ry * b.scale
					return &textClipGradient{radial: rg, rect: rect}
				}
				return nil
			}
			return nil
		}
		if cur.Parent == 0 {
			break
		}
		cur = b.arena.Get(cur.Parent)
	}
	return nil
}

func solidTextClip(s *style.ComputedStyle) bool {
	_, ok := textClipColor(s)
	return ok
}

func (b *Builder) paintBoxBackground(obj *layout.Object, paint boxPaintContext) {
	if layers, ok := multiBackgroundLayers(obj); ok {
		b.paintMultiBackground(obj, paint, layers)
		return
	}
	computed := obj.Style
	if computed.BackgroundColor.A > 0 && !paint.backgroundClip.Empty() {
		b.appendBgFill(obj, paint.backgroundClip, paint.clipRadius, convertColor(computed.BackgroundColor), paint.opacity)
	}
	if !computed.BackgroundGradient.Empty() {
		b.paintGradientTiles(obj, paint.backgroundClip, paint.clipRadius, &computed.BackgroundGradient, nil, paint.opacity)
	}
	if !computed.BackgroundRadialGradient.Empty() {
		b.paintGradientTiles(obj, paint.backgroundClip, paint.clipRadius, nil, &computed.BackgroundRadialGradient, paint.opacity)
	}
	b.paintBackground(obj, paint.opacity)
}

func (b *Builder) paintOwnBackground(obj *layout.Object, paint boxPaintContext, id layout.ObjectID) {
	if id == b.canvasOwner {
		b.bgClip = b.canvasBackgroundClip()
		defer func() { b.bgClip = nil }()
	}
	b.paintBoxBackground(obj, paint)
}

func (b *Builder) paintBoxContents(obj *layout.Object, box boxPaintContext, clip *frame.Rect) {
	if obj.Node != nil && obj.Node.Text() && (obj.Node.DataContent != "" || b.composingTextareaText(obj)) {
		b.paintText(obj, box.rect, box.opacity, clip)
	}
	b.paintInput(obj, box, clip)
	if obj.Node != nil && obj.Node.Data == "textarea" {
		b.paintPlaceholder(obj, box.opacity, clip)
	}
	if obj.Node != nil && obj.Node.Data == "select" {
		b.paintSelect(obj, box.opacity, clip)
	}
	b.paintReplacedElement(obj, box.opacity, clip)
	b.paintProgressMeter(obj, box.rect, box.opacity)
	if obj.Node != nil && obj.Node.Namespace == svgNamespace && isSVGShape(obj.Node.Data) {
		start := b.list.Len()
		b.paintSVGShape(obj, box.opacity)
		if clip != nil {
			clipCommands(b.list, start, *clip)
		}
	}
	if b.focus.object != nil && obj == b.focus.object {
		b.paintFocus(obj, clip)
	}
}

func (b *Builder) paintInput(obj *layout.Object, box boxPaintContext, clip *frame.Rect) {
	if obj.Node == nil || obj.Node.Data != "input" {
		return
	}
	switch strings.ToLower(obj.Node.GetAttribute("type")) {
	case "checkbox":
		b.paintCheckbox(obj, box.rect, box.opacity)
	case "radio":
		b.paintRadio(obj, box.rect, box.opacity)
	case "range":
		b.paintRange(obj, box.opacity, clip)
	case "color":
		b.paintColorSwatch(obj, box.opacity, clip)
	case "file":
		b.paintFileControl(obj, box.opacity, clip)
	case "date", "month", "week", "time", "datetime-local", "datetime":
		b.paintDatePlaceholder(obj, box.opacity, clip)
		b.paintControlValue(obj, box.opacity, clip)
	case "submit", "reset", "button":
		b.paintButtonLabel(obj, box.opacity, clip)
	default:
		b.paintControlValue(obj, box.opacity, clip)
		b.paintPlaceholder(obj, box.opacity, clip)
	}
}

func (b *Builder) paintReplacedElement(obj *layout.Object, opacity float32, clip *frame.Rect) {
	if obj.Node == nil {
		return
	}
	if obj.IsImageInput() {
		b.paintImageInput(obj, opacity, clip)
		return
	}
	switch obj.Node.Data {
	case "img", "canvas":
		b.paintImage(obj, opacity, clip)
	case "video":
		b.paintVideo(obj, opacity, clip)
	case "audio":
		b.paintAudio(obj, opacity, clip)
	}
	if color, ok := b.selectedElems[obj.Key]; ok {
		x0, y0, x1, y1 := obj.ContentRect()
		if x1 > x0 && y1 > y0 {
			rect := frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale)
			if clip != nil {
				rect = rect.Intersection(*clip)
			}
			if !rect.Empty() {
				b.list.Append(DisplayCmd{Kind: CmdFill, Rect: rect, Color: color, Opacity: opacity})
			}
		}
	}
}

func (b *Builder) paintProgressMeter(obj *layout.Object, rect frame.Rect, opacity float32) {
	if obj.Node == nil {
		return
	}
	switch obj.Node.Data {
	case "progress":
		b.paintProgress(obj, rect, opacity)
	case "meter":
		b.paintMeter(obj, rect, opacity)
	}
}

func (b *Builder) applyBoxEffects(obj *layout.Object, box boxPaintContext, commandStart int) {
	hasFilter := len(obj.Style.Filter) > 0
	hasBackdropFilter := len(obj.Style.BackdropFilter) > 0
	if !hasFilter && !hasBackdropFilter {
		return
	}

	filter := css.FormatFilter(obj.Style.Filter)
	backdropFilter := css.FormatFilter(obj.Style.BackdropFilter)
	commands := b.list.All()
	for i := commandStart; i < len(commands); i++ {
		if hasFilter {
			commands[i].Filter = filter
		}
		if hasBackdropFilter {
			commands[i].BackdropFilter = backdropFilter
		}
	}
}

func absposEscapesScrollClip(a *layout.Arena, id layout.ObjectID) bool {
	if a == nil {
		return false
	}
	isScroll := func(s *style.ComputedStyle) bool {
		if s == nil {
			return false
		}
		for _, o := range [3]style.Overflow{s.Overflow, s.OverflowX, s.OverflowY} {
			if o == style.OverflowHidden || o == style.OverflowScroll || o == style.OverflowAuto {
				return true
			}
		}
		return false
	}
	scrollSeq := -1
	cbSeq := -1
	seq := 0
	for pid := a.Get(id).Parent; pid != 0; {
		p := a.Get(pid)
		if p == nil {
			break
		}
		if scrollSeq < 0 && isScroll(p.Style) {
			scrollSeq = seq
		}
		if cbSeq < 0 && p.Style != nil && p.Style.Position != style.PositionStatic {
			cbSeq = seq
		}
		if scrollSeq >= 0 && cbSeq >= 0 {
			break
		}
		seq++
		pid = p.Parent
	}
	if scrollSeq < 0 {
		return false
	}
	if cbSeq < 0 {
		return true
	}
	return scrollSeq < cbSeq
}

func (b *Builder) overflowClip(obj *layout.Object, inherited, dst *frame.Rect) *frame.Rect {
	computed := obj.Style
	hasClip := computed.Overflow == style.OverflowHidden ||
		computed.Overflow == style.OverflowScroll ||
		computed.Overflow == style.OverflowAuto ||
		computed.OverflowX == style.OverflowHidden ||
		computed.OverflowX == style.OverflowScroll ||
		computed.OverflowX == style.OverflowAuto ||
		computed.OverflowY == style.OverflowHidden ||
		computed.OverflowY == style.OverflowScroll ||
		computed.OverflowY == style.OverflowAuto
	if !hasClip {
		return inherited
	}
	x0, y0, x1, y1 := obj.BgAreaRect(style.BgBoxPadding)
	clip := frame.RectF4(x0, y0, x1, y1).ToDevice(b.scale)
	if inherited == nil {
		*dst = clip
		return dst
	}
	*dst = inherited.Intersection(clip)
	return dst
}

func (b *Builder) clipPathClip(obj *layout.Object, inherited, dst *frame.Rect) *frame.Rect {
	if obj == nil || obj.Style == nil || obj.Style.Rare == nil || obj.Style.Rare.ClipPath == "" {
		return inherited
	}
	clip, ok := b.resolveClipPathInsetRect(obj)
	if !ok {
		return inherited
	}
	if inherited == nil {
		*dst = clip
		return dst
	}
	*dst = inherited.Intersection(clip)
	return dst
}

func (b *Builder) resolveClipPathInsetRect(obj *layout.Object) (frame.Rect, bool) {
	expr := strings.TrimSpace(obj.Style.Rare.ClipPath)
	lower := strings.ToLower(expr)
	if !strings.HasPrefix(lower, "inset(") {
		return frame.Rect{}, false
	}
	rest := expr[len("inset("):]
	end := strings.LastIndex(rest, ")")
	if end < 0 {
		return frame.Rect{}, false
	}
	body := strings.TrimSpace(rest[:end])
	if roundIdx := strings.Index(strings.ToLower(body), "round"); roundIdx >= 0 {
		body = strings.TrimSpace(body[:roundIdx])
	}
	fields := strings.Fields(body)
	if len(fields) == 0 {
		return frame.Rect{}, false
	}
	x0, y0, x1, y1 := obj.BorderRect()
	w := x1 - x0
	h := y1 - y0
	parseLen := func(tok string, dim float32) (float32, bool) {
		tok = strings.TrimSpace(tok)
		if strings.HasSuffix(tok, "%") {
			v, err := strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64)
			if err != nil {
				return 0, false
			}
			return float32(v) * dim / 100.0, true
		}
		if strings.HasSuffix(tok, "px") {
			v, err := strconv.ParseFloat(strings.TrimSuffix(tok, "px"), 64)
			if err != nil {
				return 0, false
			}
			return float32(v), true
		}
		v, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			return 0, false
		}
		return float32(v), true
	}
	topV, ok := parseLen(fields[0], h)
	if !ok {
		return frame.Rect{}, false
	}
	rightV, ok := parseLen(fields[minInt(1, len(fields)-1)], w)
	if !ok {
		return frame.Rect{}, false
	}
	bottomV, ok := parseLen(fields[minInt(2, len(fields)-1)], h)
	if !ok {
		return frame.Rect{}, false
	}
	leftV, ok := parseLen(fields[minInt(3, len(fields)-1)], w)
	if !ok {
		return frame.Rect{}, false
	}
	clip := frame.RectF4(x0+leftV, y0+topV, x1-rightV, y1-bottomV).ToDevice(b.scale)
	return clip, true
}

func establishesFixedContainingBlock(s *style.ComputedStyle) bool {
	return style.EstablishesFixedContainingBlock(s)
}

func (b *Builder) paintChildren(obj *layout.Object, clip *frame.Rect, opacity float32, fixedCB bool) {
	var scrollDX, scrollDY int32
	if b.scrollOffset != nil && obj.Style != nil {
		s := obj.Style
		isScrollContainer := s.Overflow == style.OverflowScroll || s.Overflow == style.OverflowAuto || s.Overflow == style.OverflowHidden ||
			s.OverflowX == style.OverflowScroll || s.OverflowX == style.OverflowAuto || s.OverflowX == style.OverflowHidden ||
			s.OverflowY == style.OverflowScroll || s.OverflowY == style.OverflowAuto || s.OverflowY == style.OverflowHidden
		isDocRoot := obj.Parent == 0 || (obj.Node != nil && obj.Node.Element() && obj.Node.Data == "html")
		if isScrollContainer && !isDocRoot {
			scrollX := b.scrollOffset(obj, "scrollLeft")
			scrollY := b.scrollOffset(obj, "scrollTop")
			scrollDX = int32(-scrollX * float64(b.scale))
			scrollDY = int32(-scrollY * float64(b.scale))
		}
	}
	cmdStart := b.list.Len()
	item := 0
	hasStaticFloat := false
	hasNegativeZ := false
	for kid := obj.FirstKid; kid != 0; kid = b.arena.Get(kid).NextSibling {
		child := b.arena.Get(kid)
		if child.Style != nil && child.Style.HasZIndex && child.Style.ZIndex < 0 && child.Style.Position != style.PositionStatic {
			hasNegativeZ = true
			break
		}
	}
	if hasNegativeZ {
		for kid := obj.FirstKid; kid != 0; kid = b.arena.Get(kid).NextSibling {
			child := b.arena.Get(kid)
			if child.Style != nil && child.Style.HasZIndex && child.Style.ZIndex < 0 && child.Style.Position != style.PositionStatic {
				b.paintBox(kid, clip, 0, opacity, fixedCB)
			}
		}
	}
	for kid := obj.FirstKid; kid != 0; kid = b.arena.Get(kid).NextSibling {
		child := b.arena.Get(kid)
		if child.Style != nil && child.Style.HasZIndex && child.Style.ZIndex < 0 && child.Style.Position != style.PositionStatic {
			continue
		}
		if child.Style != nil && child.Style.Float != style.FloatNone && child.Style.Position == style.PositionStatic {
			hasStaticFloat = true
			continue
		}
		ordinal := 0
		if child.Style != nil && child.Style.Display == style.DisplayListItem {
			item++
			ordinal = item
		}
		b.paintBox(kid, clip, ordinal, opacity, fixedCB)
	}
	if hasStaticFloat {
		for kid := obj.FirstKid; kid != 0; kid = b.arena.Get(kid).NextSibling {
			child := b.arena.Get(kid)
			if child.Style != nil && child.Style.Float != style.FloatNone && child.Style.Position == style.PositionStatic {
				b.paintBox(kid, clip, 0, opacity, fixedCB)
			}
		}
	}
	if scrollDX != 0 || scrollDY != 0 {
		cmds := b.list.All()
		for i := cmdStart; i < len(cmds); i++ {
			cmds[i].Rect.X0 += scrollDX
			cmds[i].Rect.X1 += scrollDX
			cmds[i].Rect.Y0 += scrollDY
			cmds[i].Rect.Y1 += scrollDY
			if cmds[i].Kind == CmdText {
				glyphs := cmds[i].Text.Glyphs
				for j := range glyphs {
					glyphs[j].X += scrollDX
					glyphs[j].Y += scrollDY
				}
			}
		}
	}
}
