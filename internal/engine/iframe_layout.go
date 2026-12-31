package engine

import (
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

type iframeDocumentLayout struct {
	arena         *layout.Arena
	styles        map[dom.NodeID]*style.ComputedStyle
	width         float32
	height        float32
	mutationStamp int64
}

func (s *Session) frameForDocument(doc *dom.Document) *dom.Node {
	if s == nil || s.jsRT == nil || doc == nil {
		return nil
	}
	return s.jsRT.FrameElementForDocument(doc)
}

func (s *Session) documentForFrame(frame *dom.Node) *dom.Document {
	if s == nil || s.jsRT == nil || frame == nil {
		return nil
	}
	owner := s.jsRT.RuntimeForDocument(frame.Doc)
	if owner == nil {
		owner = s.jsRT
	}
	return owner.IFrameDocument(frame)
}

func (s *Session) ensureFrameRuntime(frame *dom.Node) bool {
	if s == nil || s.jsRT == nil || frame == nil {
		return false
	}
	owner := s.jsRT.RuntimeForDocument(frame.Doc)
	if owner == nil {
		owner = s.jsRT
	}
	return owner.EnsureIFrameRuntime(frame) != nil
}

func (s *Session) layoutArenaForDocument(doc *dom.Document) *layout.Arena {
	if s == nil || doc == nil {
		return nil
	}
	if doc == s.Doc {
		return s.Arena
	}
	if l := s.iframeDocumentLayout(doc); l != nil {
		return l.arena
	}
	return nil
}

func (s *Session) frameContentRect(frame *dom.Node) (x, y, width, height float32, ok bool) {
	if frame == nil {
		return 0, 0, 0, 0, false
	}
	arena := s.layoutArenaForDocument(frame.Doc)
	if arena == nil {
		return 0, 0, 0, 0, false
	}
	id, found := arena.ForNode(frame.ID)
	if !found {
		return 0, 0, 0, 0, false
	}
	obj := arena.Get(id)
	if obj == nil {
		return 0, 0, 0, 0, false
	}
	x0, y0, x1, y1 := obj.BorderRect()
	x = x0 + obj.BorderLeft + obj.PaddingLeft
	y = y0 + obj.BorderTop + obj.PaddingTop
	width = x1 - x0 - obj.BorderLeft - obj.BorderRight - obj.PaddingLeft - obj.PaddingRight
	height = y1 - y0 - obj.BorderTop - obj.BorderBottom - obj.PaddingTop - obj.PaddingBottom
	return x, y, width, height, width > 0 && height > 0
}

func (s *Session) frameContentBox(frame *dom.Node) (width, height float32, ok bool) {
	_, _, width, height, ok = s.frameContentRect(frame)
	return width, height, ok
}

func (s *Session) iframeDocumentLayout(doc *dom.Document) *iframeDocumentLayout {
	if s == nil || doc == nil || s.jsRT == nil {
		return nil
	}
	frame := s.frameForDocument(doc)
	if frame == nil {
		return nil
	}
	width, height, ok := s.frameContentBox(frame)
	s.iframeLayoutMu.Lock()
	cached := s.iframeLayouts[doc]
	s.iframeLayoutMu.Unlock()
	if !ok {
		return cached
	}
	stamp := int64(0)
	if owner := s.jsRT.RuntimeForDocument(doc); owner != nil {
		stamp = owner.MutationStamp()
	}
	if cached != nil && cached.width == width && cached.height == height && cached.mutationStamp == stamp {
		return cached
	}
	built := s.buildIFrameDocumentLayout(doc, width, height, stamp)
	if built == nil {
		return cached
	}
	s.iframeLayoutMu.Lock()
	if s.iframeLayouts == nil {
		s.iframeLayouts = make(map[*dom.Document]*iframeDocumentLayout)
	}
	s.iframeLayouts[doc] = built
	s.iframeLayoutMu.Unlock()
	return built
}

func (s *Session) buildIFrameDocumentLayout(doc *dom.Document, width, height float32, stamp int64) *iframeDocumentLayout {
	sheets, err := s.collectSheets(doc, nil)
	if err != nil {
		return nil
	}
	styles := style.NewResolver(sheets).ResolveViewport(doc, style.Viewport{W: width, H: height, DarkMode: s.darkMode}, s.customFonts)
	arena := layout.Build(doc, styles, nil)
	arena.Metrics = newCachedMetrics(s.metrics)
	arena.NaturalSizes = s.natural
	layout.Block(arena, layout.ObjectID(1), width, height)
	layout.Inline(arena, layout.ObjectID(1))
	layout.Positioning(arena, layout.ObjectID(1), width, height)
	arena.Metrics = s.metrics
	return &iframeDocumentLayout{arena: arena, styles: styles, width: width, height: height, mutationStamp: stamp}
}

func (s *Session) iframeOwner(doc *dom.Document) *js.Runtime {
	if s == nil || s.jsRT == nil || doc == nil {
		return nil
	}
	return s.jsRT.RuntimeForDocument(doc)
}

func (s *Session) ancestorScrollOffsetInArena(arena *layout.Arena, obj *layout.Object) (float32, float32) {
	if s == nil || s.jsRT == nil || arena == nil || obj == nil || obj.Node == nil {
		return 0, 0
	}
	var dx, dy float32
	for parent := obj.Parent; parent != 0; parent = arena.Get(parent).Parent {
		p := arena.Get(parent)
		if p == nil || p.Node == nil || p.Style == nil {
			continue
		}
		ps := p.Style
		isScrollContainer := ps.Overflow == style.OverflowScroll || ps.Overflow == style.OverflowAuto || ps.Overflow == style.OverflowHidden ||
			ps.OverflowX == style.OverflowScroll || ps.OverflowX == style.OverflowAuto || ps.OverflowX == style.OverflowHidden ||
			ps.OverflowY == style.OverflowScroll || ps.OverflowY == style.OverflowAuto || ps.OverflowY == style.OverflowHidden
		if !isScrollContainer {
			continue
		}
		dx += float32(s.jsRT.ElementScrollOffset(p.Node, "scrollLeft"))
		dy += float32(s.jsRT.ElementScrollOffset(p.Node, "scrollTop"))
	}
	return dx, dy
}

func (s *Session) pointInsideAncestorClips(arena *layout.Arena, obj *layout.Object, px, py float32) bool {
	if s == nil || arena == nil || obj == nil || s.jsRT == nil {
		return true
	}
	var innerX, innerY float32
	for parent := obj.Parent; parent != 0; parent = arena.Get(parent).Parent {
		p := arena.Get(parent)
		if p == nil || p.Node == nil || p.Style == nil {
			continue
		}
		innerX += float32(s.jsRT.ElementScrollOffset(p.Node, "scrollLeft"))
		innerY += float32(s.jsRT.ElementScrollOffset(p.Node, "scrollTop"))
		clipX := p.Style.OverflowX != style.OverflowVisible
		clipY := p.Style.OverflowY != style.OverflowVisible
		if !clipX && !clipY {
			continue
		}
		x0, y0, x1, y1 := p.BorderRect()
		contentX := x0 + p.BorderLeft
		contentY := y0 + p.BorderTop
		clientW := x1 - x0 - p.BorderLeft - p.BorderRight
		clientH := y1 - y0 - p.BorderTop - p.BorderBottom
		if clipX && (px < contentX+innerX || px > contentX+innerX+clientW) {
			return false
		}
		if clipY && (py < contentY+innerY || py > contentY+innerY+clientH) {
			return false
		}
	}
	return true
}

type hitTestResult struct {
	Node   *dom.Node
	Pseudo string
}

func (s *Session) hitTestDocumentAt(doc *dom.Document, arena *layout.Arena, x, y float32) *dom.Node {
	res := s.hitTestDocumentAtInfo(doc, arena, x, y)
	return res.Node
}

func (s *Session) hitTestDocumentAtInfo(doc *dom.Document, arena *layout.Arena, x, y float32) hitTestResult {
	if s == nil || arena == nil {
		return hitTestResult{}
	}
	if doc != s.Doc {
		if owner := s.iframeOwner(doc); owner != nil {
			x += float32(owner.WindowScrollX())
			y += float32(owner.WindowScrollY())
		}
	}
	objs := arena.Objects
	best := -1
	bestRank := -1
	for i := len(objs) - 1; i >= 1; i-- {
		obj := &objs[i]
		if obj.Style != nil && obj.Style.PointerEvents == "none" {
			continue
		}
		adjX, adjY := s.ancestorScrollOffsetInArena(arena, obj)
		tx, ty := x+adjX, y+adjY
		if !hitBoxContains(obj, tx, ty) {
			continue
		}
		if doc != s.Doc && !s.pointInsideAncestorClips(arena, obj, tx, ty) {
			continue
		}
		if obj.Node == nil {
			continue
		}
		rank := hitStackingRank(arena, obj)
		if rank > bestRank {
			best = i
			bestRank = rank
		}
	}
	if best < 0 {
		return hitTestResult{}
	}
	bestObj := &objs[best]
	if bestObj.Node.Data == "iframe" {
		childDoc := s.documentForFrame(bestObj.Node)
		if childDoc != nil && s.ensureFrameRuntime(bestObj.Node) {
			if cx, cy, _, _, ok := s.frameContentRect(bestObj.Node); ok {
				adjX, adjY := s.ancestorScrollOffsetInArena(arena, bestObj)
				if child := s.hitTestDocumentAtInfo(childDoc, s.layoutArenaForDocument(childDoc), x+adjX-cx, y+adjY-cy); child.Node != nil {
					return child
				}
			}
		}
	}
	node, pseudo := s.resolveHitTestPseudo(arena, bestObj)
	return hitTestResult{Node: node, Pseudo: pseudo}
}

func (s *Session) resolveHitTestPseudo(arena *layout.Arena, obj *layout.Object) (*dom.Node, string) {
	if s == nil || arena == nil || obj == nil {
		return nil, ""
	}
	for cur := obj; cur != nil; {
		switch cur.Key.Kind() {
		case layout.BoxKindPseudoBefore, layout.BoxKindPseudoAfter, layout.BoxKindPseudoFirstLetter:
			originID := dom.NodeID(cur.Key.NodeID())
			if id, ok := arena.ForNode(originID); ok {
				if origin := arena.Get(id); origin != nil && origin.Node != nil {
					return origin.Node, pseudoNameForKind(cur.Key.Kind())
				}
			}
			return obj.Node, ""
		}
		if cur.Parent == 0 {
			break
		}
		cur = arena.Get(cur.Parent)
	}
	return obj.Node, ""
}

func pseudoNameForKind(kind layout.BoxKind) string {
	switch kind {
	case layout.BoxKindPseudoBefore:
		return "::before"
	case layout.BoxKindPseudoAfter:
		return "::after"
	case layout.BoxKindPseudoFirstLetter:
		return "::first-letter"
	default:
		return ""
	}
}

func hitStackingRank(arena *layout.Arena, obj *layout.Object) int {
	rank := 0
	for cur := obj; cur != nil; cur = arena.Get(cur.Parent) {
		if cur.Style != nil && cur.Style.Position != style.PositionStatic {
			rank = 1
			break
		}
		if cur.Parent == 0 {
			break
		}
	}
	return rank
}

func (s *Session) gestureNodeAt(x, y float32) *dom.Node {
	if s == nil {
		return nil
	}
	return s.hitTestDocumentAt(s.Doc, s.Arena, x, y)
}

func (s *Session) HitTestPseudoAt(x, y float32) (*dom.Node, string) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.Doc == nil || s.Arena == nil {
		return nil, ""
	}
	res := s.hitTestDocumentAtInfo(s.Doc, s.Arena, x, y)
	if res.Node == nil || res.Pseudo == "" {
		return nil, ""
	}
	return res.Node, res.Pseudo
}

func (s *Session) iframeLayoutBoxInfo(n *dom.Node) (js.LayoutBoxInfo, bool) {
	l := s.iframeDocumentLayout(n.Doc)
	if l == nil {
		return js.LayoutBoxInfo{}, false
	}
	id, ok := l.arena.ForNode(n.ID)
	if !ok {
		return js.LayoutBoxInfo{}, false
	}
	obj := l.arena.Get(id)
	if obj == nil {
		return js.LayoutBoxInfo{}, false
	}
	bx0, by0, bx1, by1 := obj.BorderRect()
	computed := l.styles[n.ID]
	positioned := false
	paintOrder := 0
	for parent := n; parent != nil; parent = parent.Parent {
		cs := l.styles[parent.ID]
		if cs == nil {
			continue
		}
		if cs.Position != style.PositionStatic {
			positioned = true
		}
		if paintOrder == 0 && cs.Order != 0 {
			paintOrder = cs.Order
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
	info.ScrollWidth, info.ScrollHeight = scrollableOverflow(l.arena, obj)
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

	return info, true
}
