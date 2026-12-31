package engine

import (
	"math"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/style"
)

func (s *Session) layoutBoxInfo(n *dom.Node) (js.LayoutBoxInfo, bool) {
	if s == nil || n == nil {
		return js.LayoutBoxInfo{}, false
	}
	s.refreshLayoutForCSSOMRead()
	return s.cachedLayoutBoxInfo(n)
}

func (s *Session) cachedLayoutBoxInfo(n *dom.Node) (js.LayoutBoxInfo, bool) {
	if s == nil || n == nil {
		return js.LayoutBoxInfo{}, false
	}
	if n.Doc != nil && n.Doc != s.Doc {
		return s.iframeLayoutBoxInfo(n)
	}
	s.opMu.Lock()
	arena := s.Arena
	computed := s.Styles[n.ID]
	s.opMu.Unlock()
	id, ok := arena.ForNode(n.ID)
	if !ok {
		return js.LayoutBoxInfo{}, false
	}
	obj := arena.Get(id)
	if obj == nil {
		return js.LayoutBoxInfo{}, false
	}
	bx0, by0, bx1, by1 := obj.BorderRect()
	if (bx0 == bx1 || by0 == by1) && computed != nil && computed.Display == style.DisplayInline {
		if x0, y0, x1, y1, found := descendantFragmentBounds(arena, n); found {
			if computed.Position == style.PositionSticky {
				bx1, by1 = bx0+(x1-x0), by0+(y1-y0)
			} else {
				bx0, by0, bx1, by1 = x0, y0, x1, y1
			}
		} else if computed.FontSize > 0 && hasRenderedText(n) {
			for parent := n.Parent; parent != nil; parent = parent.Parent {
				if parent.Type == dom.NodeDocument {
					break
				}
				if parentID, ok := arena.ForNode(parent.ID); ok {
					if parentBox := arena.Get(parentID); parentBox != nil {
						x0, y0, x1, y1 := parentBox.BorderRect()
						if x0 < x1 && y0 < y1 {
							bx0, by0, bx1, by1 = x0, y0, x1, y1
							break
						}
					}
				}
			}
		}
	}
	positioned := false
	paintOrder := 0
	styles := s.Styles
	for parent := n; parent != nil; parent = parent.Parent {
		cs := styles[parent.ID]
		if cs == nil {
			continue
		}
		if cs.Position != style.PositionStatic {
			positioned = true
		}
		if paintOrder == 0 && cs.Order != 0 {
			paintOrder = cs.Order
		}
		if parent.Parent != nil {
			if ps := styles[parent.Parent.ID]; ps != nil && (ps.Display == style.DisplayFlex || ps.Display == style.DisplayInlineFlex) {
				if paintOrder == 0 {
					paintOrder = cs.Order
				}
				break
			}
		}
		if parent.Data == "body" || parent.Data == "html" {
			break
		}
	}
	info := js.LayoutBoxInfo{
		Positioned:    positioned,
		FixedPosition: computed != nil && computed.Position == style.PositionFixed,
		Sticky:        computed != nil && computed.Position == style.PositionSticky,
		StaticX:       float64(obj.StaticX),
		StaticY:       float64(obj.StaticY),
		PaintOrder:    paintOrder,
		X:             float64(bx0),
		Y:             float64(by0),
		Width:         float64(bx1 - bx0),
		Height:        float64(by1 - by0),
		BorderTop:     float64(obj.BorderTop),
		BorderRight:   float64(obj.BorderRight),
		BorderBottom:  float64(obj.BorderBottom),
		BorderLeft:    float64(obj.BorderLeft),
		PaddingTop:    float64(obj.PaddingTop),
		PaddingRight:  float64(obj.PaddingRight),
		PaddingBottom: float64(obj.PaddingBottom),
		PaddingLeft:   float64(obj.PaddingLeft),
		MarginTop:     float64(obj.MarginTop),
		MarginRight:   float64(obj.MarginRight),
		MarginBottom:  float64(obj.MarginBottom),
		MarginLeft:    float64(obj.MarginLeft),
	}
	if computed != nil && computed.Display == style.DisplayInline && len(obj.InlineFragments) > 0 {
		info.Fragments = make([][4]float64, 0, len(obj.InlineFragments))
		for _, f := range obj.InlineFragments {
			info.Fragments = append(info.Fragments, [4]float64{float64(f.X0), float64(f.Y0), float64(f.X1), float64(f.Y1)})
		}
	}
	info.ScrollWidth, info.ScrollHeight = scrollableOverflow(arena, obj)
	info.ScrollContainer = computed != nil && computed.ScrollContainer()
	if computed != nil {
		info.PointerEventsNone = computed.PointerEvents == "none"
		info.VisibilityHidden = computed.Visibility == "hidden" || computed.Visibility == "collapse"
		radii := computed.UsedBorderRadius(bx1-bx0, by1-by0, 1)
		if radii.TL.X > 0 || radii.TL.Y > 0 || radii.TR.X > 0 || radii.TR.Y > 0 || radii.BR.X > 0 || radii.BR.Y > 0 || radii.BL.X > 0 || radii.BL.Y > 0 {
			info.HasBorderRadius = true
			info.BorderRadius = [4][2]float64{
				{float64(radii.TL.X), float64(radii.TL.Y)},
				{float64(radii.TR.X), float64(radii.TR.Y)},
				{float64(radii.BR.X), float64(radii.BR.Y)},
				{float64(radii.BL.X), float64(radii.BL.Y)},
			}
		}
	}

	if width, height, ok := s.textControlScrollExtents(n, obj); ok {
		info.ScrollWidth, info.ScrollHeight = width, height
		info.ScrollContainer = true
	}
	if r, ok := s.transformedBorderRect(n, arena, styles, bx0, by0, bx1, by1); ok {
		info.HasTransformedRect = true
		info.TransformedRect = r
	}
	return info, true
}

func (s *Session) transformedBorderRect(n *dom.Node, arena *layout.Arena, styles map[dom.NodeID]*style.ComputedStyle, bx0, by0, bx1, by1 float32) ([4]float64, bool) {
	if n == nil || arena == nil {
		return [4]float64{}, false
	}
	has := false
	for cur := n; cur != nil; cur = cur.Parent {
		cs := styles[cur.ID]
		if cs != nil && len(cs.Transform) > 0 {
			has = true
			break
		}
		if cur.Data == "html" || cur.Data == "body" {
		}
	}
	if !has {
		return [4]float64{}, false
	}
	chain := make([]frame.Matrix4, 0, 4)
	for cur := n; cur != nil; cur = cur.Parent {
		cs := styles[cur.ID]
		if cs == nil || len(cs.Transform) == 0 {
			if cur.Type == dom.NodeDocument {
				break
			}
			continue
		}
		id, ok := arena.ForNode(cur.ID)
		if !ok {
			if cur.Type == dom.NodeDocument {
				break
			}
			continue
		}
		obj := arena.Get(id)
		if obj == nil {
			if cur.Type == dom.NodeDocument {
				break
			}
			continue
		}
		ox0, oy0, ox1, oy1 := obj.BorderRect()
		w := ox1 - ox0
		h := oy1 - oy0
		if w <= 0 || h <= 0 {
			w = bx1 - bx0
			h = by1 - by0
		}
		mat := paint.ResolveTransform4At(cs.Transform, cs.TransformOrigin, ox0, oy0, w, h)
		if !mat.IsIdentity() {
			chain = append(chain, mat)
		}
		if cur.Type == dom.NodeDocument {
			break
		}
	}
	if len(chain) == 0 {
		return [4]float64{}, false
	}
	mat := frame.Matrix4Identity
	for _, m := range chain {
		mat = m.Multiply(mat)
	}
	r := mat.TransformRect(frame.RectF4(bx0, by0, bx1, by1))
	snap := func(v float64) float64 {
		if math.Abs(v) < 1e-4 {
			return 0
		}
		return v
	}
	return [4]float64{snap(float64(r.X0)), snap(float64(r.Y0)), snap(float64(r.X1 - r.X0)), snap(float64(r.Y1 - r.Y0))}, true
}

func (s *Session) textControlScrollExtents(n *dom.Node, obj *layout.Object) (float64, float64, bool) {
	if n == nil || obj == nil || (n.DataAtom != dom.AtomInput && n.DataAtom != dom.AtomTextarea) {
		return 0, 0, false
	}
	fontSize := int32(16)
	lineHeight := float32(20)
	var slot frame.FontSlot
	if obj.Style != nil {
		if obj.Style.FontSize > 0 {
			fontSize = int32(obj.Style.FontSize)
		}
		slot = obj.Style.FontSlot()
		if obj.Style.LineHeight > 0 {
			lineHeight = obj.Style.LineHeight
		} else {
			lineHeight = float32(fontSize) * 5 / 4
		}
	} else {
		lineHeight = float32(fontSize) * 5 / 4
	}
	advanceOf := func(r rune) int32 {
		if s.metrics != nil {
			return s.metrics.GlyphAdvanceFixed(fontSize, r, slot)
		}
		if r == '\n' {
			return 0
		}
		return fontSize / 2 * 64
	}
	maxWidth := float64(0)
	lines := 1
	pen := int32(0)
	wrapWidth := float64(0)
	if n.DataAtom == dom.AtomTextarea {
		if x0, _, x1, _ := obj.ContentRect(); x1 > x0 {
			wrapWidth = float64(x1 - x0)
		}
	}
	wrappedLines := func(w float64) int {
		if wrapWidth <= 0 || w <= wrapWidth {
			return 1
		}
		n := int(w / wrapWidth)
		if float64(n)*wrapWidth < w {
			n++
		}
		if n < 1 {
			return 1
		}
		return n
	}
	for _, r := range s.controlValue(n) {
		if r == '\n' {
			w := float64(pen) / 64
			if w > maxWidth {
				maxWidth = w
			}
			lines += wrappedLines(w)
			pen = 0
			continue
		}
		pen += advanceOf(r)
	}
	w := float64(pen) / 64
	if w > maxWidth {
		maxWidth = w
	}
	if n.DataAtom == dom.AtomTextarea {
		lines += wrappedLines(w) - 1
	}
	width := maxWidth + float64(obj.PaddingLeft+obj.PaddingRight)
	height := float64(lineHeight)*float64(lines) + float64(obj.PaddingTop+obj.PaddingBottom)
	return width, height, true
}

func scrollableOverflow(arena *layout.Arena, root *layout.Object) (float64, float64) {
	return scrollableOverflowMode(arena, root, false)
}

func documentScrollableOverflow(arena *layout.Arena, root *layout.Object) (float64, float64) {
	return scrollableOverflowMode(arena, root, true)
}

func scrollableOverflowMode(arena *layout.Arena, root *layout.Object, document bool) (float64, float64) {
	contentX, contentY, contentX1, contentY1 := root.ContentRect()
	extentX, extentY := contentX1-contentX, contentY1-contentY
	absExtentX, absExtentY := float32(0), float32(0)
	minX, minY := float32(0), float32(0)
	var walk func(layout.ObjectID, bool)
	walk = func(id layout.ObjectID, inAbs bool) {
		for child := id; child != 0; {
			obj := arena.Get(child)
			if obj == nil {
				break
			}
			next := obj.NextSibling
			if obj.Style != nil && obj.Style.Position == style.PositionFixed {
				child = next
				continue
			}
			childInAbs := inAbs || (obj.Style != nil && obj.Style.Position == style.PositionAbsolute)
			x0, y0, x1, y1 := obj.BorderRect()
			marginRight, marginBottom := obj.MarginRight, obj.MarginBottom
			if document {
				marginRight, marginBottom = scrollableTrailingMargins(obj)
			}
			if childInAbs && !document {
				if x1+marginRight-contentX > absExtentX {
					absExtentX = x1 + marginRight - contentX
				}
				if y1+marginBottom-contentY > absExtentY {
					absExtentY = y1 + marginBottom - contentY
				}
			} else {
				if x1+marginRight-contentX > extentX {
					extentX = x1 + marginRight - contentX
				}
				if y1+marginBottom-contentY > extentY {
					extentY = y1 + marginBottom - contentY
				}
			}
			if !document {
				allowNegX, allowNegY := false, false
				if parent := arena.Get(obj.Parent); parent != nil {
					allowNegX, allowNegY = flexScrollNegativeAxes(parent.Style)
				}
				if x1 > x0 && allowNegX && x0-contentX < minX {
					minX = x0 - contentX
				}
				if y1 > y0 && allowNegY && y0-contentY < minY {
					minY = y0 - contentY
				}
			}
			if obj.Style == nil || (obj.Style.OverflowX == style.OverflowVisible && obj.Style.OverflowY == style.OverflowVisible) {
				walk(obj.FirstKid, childInAbs)
			}
			child = next
		}
	}
	walk(root.FirstKid, false)
	if document {
		if extentX < 0 {
			extentX = 0
		}
		if extentY < 0 {
			extentY = 0
		}
		return math.Ceil(float64(extentX + root.PaddingRight)), math.Ceil(float64(extentY + root.PaddingBottom))
	}
	extentX -= minX
	extentY -= minY
	if extentX < 0 {
		extentX = 0
	}
	if extentY < 0 {
		extentY = 0
	}
	extentX += root.PaddingLeft + root.PaddingRight
	extentY += root.PaddingTop + root.PaddingBottom
	if absExtentX > 0 {
		absExtentX -= minX
		if v := absExtentX + root.PaddingLeft; v > extentX {
			extentX = v
		}
	}
	if absExtentY > 0 {
		absExtentY -= minY
		if v := absExtentY + root.PaddingTop; v > extentY {
			extentY = v
		}
	}
	return math.Ceil(float64(extentX)), math.Ceil(float64(extentY))
}

func flexScrollNegativeAxes(s *style.ComputedStyle) (bool, bool) {
	if s == nil || (s.Display != style.DisplayFlex && s.Display != style.DisplayInlineFlex) {
		return false, false
	}
	vertical := s.WritingMode == "vertical-rl" || s.WritingMode == "vertical-lr" ||
		s.WritingMode == "sideways-rl" || s.WritingMode == "sideways-lr"
	row := s.FlexDirection == style.FlexRow || s.FlexDirection == style.FlexRowReverse
	horizontalMain := row != vertical
	wrapReverse := s.FlexWrap == style.FlexWrapReverse || s.FlexWrap == style.FlexWrapReverseBalance
	if horizontalMain {
		orderReverse := row && s.FlexDirection == style.FlexRowReverse
		if vertical {
			orderReverse = !row && s.FlexDirection == style.FlexColumnReverse
		}
		mainStartRight := orderReverse
		if vertical {
			if s.WritingMode == "vertical-rl" || s.WritingMode == "sideways-rl" {
				mainStartRight = !mainStartRight
			}
		} else if s.Direction == "rtl" {
			mainStartRight = !mainStartRight
		}
		return mainStartRight, wrapReverse
	}
	mainReverse := s.FlexDirection == style.FlexColumnReverse
	if vertical {
		mainReverse = s.FlexDirection == style.FlexRowReverse
	}
	crossStartLeft := s.Direction != "rtl"
	if vertical {
		crossStartLeft = s.WritingMode == "vertical-lr" || s.WritingMode == "sideways-lr"
	}
	if wrapReverse {
		crossStartLeft = !crossStartLeft
	}
	return !crossStartLeft, mainReverse
}

func scrollableTrailingMargins(obj *layout.Object) (right, bottom float32) {
	if obj.Style == nil {
		return obj.MarginRight, obj.MarginBottom
	}
	switch obj.Style.Position {
	case style.PositionAbsolute, style.PositionFixed:
		return 0, 0
	}
	if obj.Style.Float != style.FloatNone {
		return 0, obj.MarginBottom
	}
	switch obj.Style.Display {
	case style.DisplayInline, style.DisplayInlineBlock, style.DisplayInlineFlex, style.DisplayInlineGrid, style.DisplayInlineTable:
		return obj.MarginRight, obj.MarginBottom
	default:
		return 0, obj.MarginBottom
	}
}

func hasRenderedText(root *dom.Node) bool {
	if root == nil {
		return false
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		if child.Text() && strings.TrimSpace(child.DataContent) != "" {
			return true
		}
		if hasRenderedText(child) {
			return true
		}
	}
	return false
}

func descendantFragmentBounds(arena *layout.Arena, root *dom.Node) (x0, y0, x1, y1 float32, found bool) {
	var walk func(*dom.Node)
	walk = func(node *dom.Node) {
		if node == nil {
			return
		}
		if node != root {
			if id, ok := arena.ForNode(node.ID); ok {
				if obj := arena.Get(id); obj != nil {
					a, b, c, d := obj.BorderRect()
					if a < c && b < d {
						if !found {
							x0, y0, x1, y1, found = a, b, c, d, true
						} else {
							if a < x0 {
								x0 = a
							}
							if b < y0 {
								y0 = b
							}
							if c > x1 {
								x1 = c
							}
							if d > y1 {
								y1 = d
							}
						}
					}
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		walk(child)
	}
	return
}

func (s *Session) refreshLayoutForCSSOMRead() {
	if s == nil {
		return
	}
	s.clearDetachedFocus()
	scriptImgsPending := s.drainScriptImages()
	_ = s.flushCSSOMStyles(false)
	s.opMu.Lock()
	scrollChanged := false
	if s.jsRT != nil && s.Arena != nil && s.Arena.HasViewportDependentPos {
		if float32(s.jsRT.WindowScrollX()) != s.Arena.RootScrollX || float32(s.jsRT.WindowScrollY()) != s.Arena.RootScrollY {
			scrollChanged = true
		}
	}
	pending := scriptImgsPending || s.layoutDirty.Load() || s.styleDirty.Load() || s.focusStylePending || (s.Doc != nil && s.Doc.FullStyleDirty) || (s.Doc != nil && s.Arena != nil && s.Doc.TreeSeq() != s.arenaTreeSeq)
	if !pending && scrollChanged {
		s.applyScrollInfo(s.Arena)
		if s.Arena.HasAnchorPos {
			layout.Positioning(s.Arena, layout.ObjectID(1), s.viewportW, s.viewportH)
		} else if len(s.Arena.StickyObjects) > 0 {
			layout.UpdateStickyPositions(s.Arena, s.viewportW, s.viewportH)
		}
		s.opMu.Unlock()
		return
	}
	s.opMu.Unlock()
	if !pending {
		return
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.Doc == nil || (!scriptImgsPending && !s.layoutDirty.Load() && !s.styleDirty.Load() && !s.focusStylePending && !s.Doc.FullStyleDirty && !(s.Arena != nil && s.Doc.TreeSeq() != s.arenaTreeSeq)) {
		return
	}
	if s.focusStylePending {
		s.focusStylePending = false
		s.styleDirty.Store(true)
	}
	if s.Doc.FullStyleDirty || s.HasPendingDOMMutation() || (s.Arena != nil && s.Doc.TreeSeq() != s.arenaTreeSeq) {
		s.styleDirty.Store(true)
	}
	treeSeq := s.Doc.TreeSeq()
	layoutStyleChanged := true
	if s.styleDirty.Swap(false) && s.styleResolver != nil {
		if s.PseudoStyles == nil {
			s.PseudoStyles = make(map[style.PseudoKey]*style.ComputedStyle)
		}
		if delta, ok := s.styleResolver.ResolveViewportIncrementalDelta(s.Doc, s.styleViewport(), s.customFonts, s.Styles, s.PseudoStyles); ok {
			s.syncTransitions(delta.PreviousStyles, s.Styles, time.Now())
			layoutChanged := interactiveLayoutChanged(delta, s.Styles, s.PseudoStyles)
			if treeSeq == s.arenaTreeSeq && !layoutChanged && !s.hasInFlightStyles() && s.Arena != nil && s.Arena.RefreshComputedStylesForNodes(s.Styles, delta.Nodes) {
				s.Arena.RefreshPlaceholderStyles(s.PseudoStyles)
				layoutStyleChanged = false
			}
			s.workCounts.styleResolves.Add(1)
			s.workCounts.styleNodeVisits.Add(uint64(delta.Visited))
		} else {
			styles := s.styleResolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
			pseudos := s.styleResolver.ResolvePseudoElements(s.Doc, styles, s.customFonts)
			s.syncTransitions(s.Styles, styles, time.Now())
			if treeSeq == s.arenaTreeSeq && !s.hasInFlightStyles() && s.Arena != nil && sameLayoutStyles(s.Styles, styles) && sameLayoutPseudoStyles(s.PseudoStyles, pseudos) && s.Arena.RefreshComputedStyles(styles) {
				s.Arena.RefreshPlaceholderStyles(pseudos)
				layoutStyleChanged = false
			}
			s.Styles = styles
			s.PseudoStyles = pseudos
			s.workCounts.styleResolves.Add(1)
			s.workCounts.styleNodeVisits.Add(uint64(len(styles)))
		}
	}
	if scriptImgsPending {
		layoutStyleChanged = true
	}
	if !layoutStyleChanged {
		s.layoutDirty.Store(false)
		s.clearScriptImgsLayoutPending()
		return
	}
	candidate := s.buildLayoutWithGeneratedImages(s.animatedLayoutStyles())
	candidate.Metrics = newCachedMetrics(s.metrics)
	candidate.NaturalSizes = s.natural
	layout.Block(candidate, layout.ObjectID(1), s.viewportW, s.viewportH)
	layout.Inline(candidate, layout.ObjectID(1))
	s.applyImplicitPopoverAnchors(candidate)
	s.applyScrollInfo(candidate)
	layout.Positioning(candidate, layout.ObjectID(1), s.viewportW, s.viewportH)
	s.imgMu.Lock()
	if s.imgReservation != nil {
		s.imgReservation.release(s.bgVectorUsed)
		s.bgVectorUsed = 0
	}
	s.attachArenaImagesLocked(candidate)
	s.imgMu.Unlock()
	s.commitArena(candidate)
	s.arenaTreeSeq = treeSeq
	s.workCounts.layoutBuilds.Add(1)
	s.layoutDirty.Store(false)
	s.clearScriptImgsLayoutPending()
}

func (s *Session) offsetParentNode(n *dom.Node) *dom.Node {
	if s == nil || n == nil {
		return nil
	}
	s.refreshLayoutForCSSOMRead()
	s.opMu.Lock()
	styles := s.Styles
	s.opMu.Unlock()
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == dom.NodeDocument {
			return nil
		}
		if !p.Element() {
			continue
		}
		cs := styles[p.ID]
		if cs == nil {
			continue
		}
		if cs.Position != style.PositionStatic || style.EstablishesFixedContainingBlock(cs) {
			return p
		}
		switch p.Data {
		case "td", "th", "table":
			return p
		}
	}
	return nil
}

func (s *Session) installLayoutProviders() {
	if s.jsRT == nil {
		return
	}
	s.jsRT.SetLayoutGeometryProvider(s.layoutBoxInfo)
	s.jsRT.SetCachedLayoutGeometryProvider(s.cachedLayoutBoxInfo)
	s.jsRT.SetOffsetParentProvider(s.offsetParentNode)
}

func nodeLayoutBox(a *layout.Arena, n *dom.Node) (x, y, w, h float64, ok bool) {
	if a == nil || n == nil {
		return
	}
	id, found := a.ForNode(n.ID)
	if !found {
		return
	}
	obj := a.Get(id)
	if obj == nil {
		return
	}
	x0, y0, x1, y1 := obj.BorderRect()
	return float64(x0), float64(y0), float64(x1 - x0), float64(y1 - y0), true
}
