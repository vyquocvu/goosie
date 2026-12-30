package engine

import (
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func (s *Session) applyScrollInfo(a *layout.Arena) {
	if a == nil || s.jsRT == nil {
		return
	}
	a.RootScrollX = float32(s.jsRT.WindowScrollX())
	a.RootScrollY = float32(s.jsRT.WindowScrollY())
	a.ScrollProvider = func(obj *layout.Object, prop string) float64 {
		if obj == nil || obj.Node == nil {
			return 0
		}
		return s.jsRT.ElementScrollOffset(obj.Node, prop)
	}
}

func (s *Session) applyImplicitPopoverAnchors(a *layout.Arena) {
	if a == nil {
		return
	}
	for i := range a.Objects {
		obj := &a.Objects[i]
		if obj.Node == nil || obj.Style == nil || !obj.Node.HasAttribute("popover") {
			continue
		}
		obj.Style.PositionAnchorNodeID = 0
		if s.jsRT != nil {
			if source := s.jsRT.PopoverInvoker(obj.Node); source != nil {
				obj.Style.PositionAnchorNodeID = source.ID
			}
		}
	}
}

func (s *Session) refreshFullLocked(authorCSS []string, viewportW float32) {
	s.recordViewportWidth(viewportW)
	mediaOpts := s.mediaOptions()
	sheets := make([]*css.Stylesheet, 0, len(authorCSS))
	for _, src := range authorCSS {
		if cached, ok := s.cssText.lookupParsed(src, mediaOpts); ok {
			cp := *cached
			sheets = append(sheets, &cp)
			continue
		}
		parsed := css.ParseWithOptions(src, mediaOpts)
		s.cssText.storeParsed(src, mediaOpts, parsed)
		cp := *parsed
		sheets = append(sheets, &cp)
	}
	s.sheets = sheets
	s.styleResolver = style.NewResolver(sheets)
	s.workCounts.styleResolves.Add(1)
	styles := s.styleResolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
	s.syncTransitions(s.Styles, styles, time.Now())
	s.Styles = styles
	s.workCounts.styleNodeVisits.Add(uint64(len(s.Styles)))
	s.PseudoStyles = s.styleResolver.ResolvePseudoElements(s.Doc, s.Styles, s.customFonts)
	s.workCounts.layoutBuilds.Add(1)
	candidate := s.buildLayoutWithGeneratedImages(s.Styles)
	candidate.Metrics = newCachedMetrics(s.metrics)
	layout.Block(candidate, layout.ObjectID(1), viewportW, s.viewportH)
	layout.Inline(candidate, layout.ObjectID(1))
	s.applyImplicitPopoverAnchors(candidate)
	s.applyScrollInfo(candidate)
	layout.Positioning(candidate, layout.ObjectID(1), viewportW, s.viewportH)
	s.commitArena(candidate)
	s.layoutDirty.Store(false)
}

func arenaNeedsScrollPositioning(a *layout.Arena) bool {
	if a == nil {
		return false
	}
	for i := range a.Objects {
		st := a.Objects[i].Style
		if st == nil {
			continue
		}
		if st.Position == style.PositionSticky {
			return true
		}
		if st.PositionAnchorNodeID != 0 || (st.Rare != nil && st.Rare.PositionAnchor != "" && st.Rare.PositionAnchor != "auto") {
			return true
		}
	}
	return false
}

func equalCSSSources(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s *Session) refreshIncrementalLocked(authorCSS []string, viewportW float32) bool {
	if s.Arena == nil || s.Styles == nil || s.styleResolver == nil || s.Doc == nil {
		return false
	}
	if !equalCSSSources(authorCSS, s.authorCSS) {
		return false
	}
	if viewportW != s.viewportW {
		return false
	}
	if s.Doc.TreeSeq() != s.arenaTreeSeq || s.hasInFlightStyles() {
		return false
	}
	delta, ok := s.styleResolver.ResolveViewportIncrementalDelta(s.Doc, s.styleViewport(), s.customFonts, s.Styles, s.PseudoStyles)
	if !ok {
		return false
	}
	s.styleDirty.Store(false)
	s.workCounts.styleResolves.Add(1)
	s.workCounts.styleNodeVisits.Add(uint64(delta.Visited))
	restore := func() {
		for id, prev := range delta.PreviousStyles {
			s.Styles[id] = prev
		}
	}
	if interactiveLayoutChanged(delta, s.Styles, s.PseudoStyles) {
		restore()
		return false
	}
	if !s.Arena.RefreshComputedStylesForNodes(s.Styles, delta.Nodes) {
		restore()
		return false
	}
	s.syncTransitions(delta.PreviousStyles, s.Styles, time.Now())
	s.Arena.RefreshPlaceholderStyles(s.PseudoStyles)
	s.layoutDirty.Store(false)
	return true
}

func (s *Session) Refresh(plan Plan, authorCSS []string, viewportW float32) bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if plan.FullDoc == false && len(plan.Subtree) == 0 && plan.StyleObjects == 0 && plan.LayoutObjects == 0 {
		if s.Arena == nil {
			return false
		}
		oldX, oldY := s.Arena.RootScrollX, s.Arena.RootScrollY
		s.applyScrollInfo(s.Arena)
		changed := s.Arena.RootScrollX != oldX || s.Arena.RootScrollY != oldY
		if changed {
			if s.Arena.HasAnchorPos {
				layout.Positioning(s.Arena, layout.ObjectID(1), viewportW, s.viewportH)
			} else if len(s.Arena.StickyObjects) > 0 {
				layout.UpdateStickyPositions(s.Arena, viewportW, s.viewportH)
			}
		}
		return changed
	}
	if plan.FullDoc || len(plan.Subtree) > 0 || plan.StyleObjects > 0 || plan.LayoutObjects > 0 {
		if !plan.FullDoc && s.refreshIncrementalLocked(authorCSS, viewportW) {
			return true
		}
		s.refreshFullLocked(authorCSS, viewportW)
		return true
	}
	return false
}

func (s *Session) RefreshNode(node *dom.Node, authorCSS []string, viewportW float32) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if node == nil {
		return
	}
	if s.refreshIncrementalLocked(authorCSS, viewportW) {
		return
	}
	s.refreshFullLocked(authorCSS, viewportW)
}
