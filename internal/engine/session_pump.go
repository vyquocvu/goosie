package engine

import (
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func (s *Session) Close() {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.spareArena = nil
	for n := s.active; n != nil && n.Element(); n = n.Parent {
		css.SetActive(n, false)
	}
	for n := s.hovered; n != nil && n.Element(); n = n.Parent {
		css.SetHover(n, false)
	}
	if s.focus != nil {
		css.SetFocus(s.focus, false)
		css.SetFocusVisible(s.focus, false)
	}
	s.active = nil
	s.hovered = nil
	s.focus = nil
	s.focusState.Store(nil)
	if s.media != nil {
		s.media.closeAll()
	}
	s.moduleMu.Lock()
	for _, linker := range s.moduleLinkers {
		linker.closeRegistry()
	}
	s.moduleMu.Unlock()
	if s.jsRT != nil {
		_ = s.jsRT.Close()
	}
	s.imgMu.Lock()
	s.queuedScriptImgs = nil
	s.imgMu.Unlock()
	s.closeScriptNavigations()
}

func (s *Session) PumpMedia() []frame.RectF {
	if s.media == nil {
		return nil
	}
	s.opMu.Lock()
	if s.Doc == nil {
		s.opMu.Unlock()
		return nil
	}
	dmg := s.media.pump(&s.Doc.Node, s.Arena)
	var dispatch []mediaDispatch
	if s.jsRT != nil {
		dispatch = s.media.drainEvents()
	}
	rt := s.jsRT
	s.opMu.Unlock()

	for _, d := range dispatch {
		rt.DispatchMediaEvents(d.node, d.events)
	}
	return dmg
}

func (s *Session) JSTitle() string {
	if s.jsRT == nil {
		return ""
	}
	return s.jsRT.Title()
}

func (s *Session) PendingLoadTimerDelay() (time.Duration, bool) {
	if s.jsRT == nil {
		return 0, false
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	return s.jsRT.PendingLoadTimerDelay()
}

func (s *Session) PumpJS(viewportW float32) bool {
	s.startQueuedScriptImages()
	now := time.Now()
	animChanged := s.tickCSSAnimations(now)
	if s.jsRT == nil {
		s.flushTransitionEndEvents()
		if !animChanged {
			return false
		}
		if s.refreshPaintOnlyAnimationStyles(now) {
			return true
		}
		if err := s.Reflow(viewportW); err != nil {
			return false
		}
		return true
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	s.flushTransitionEndEvents()
	canvasBefore := s.jsRT.CanvasVisualStamp()
	s.jsRT.FlushScrollEvents()
	s.jsRT.Tick()
	if s.jsRT.HasPendingRAF() {
		s.jsRT.TickRAF(time.Now())
	}
	s.jsRT.TickIFrameRAF(time.Now())
	s.noteScriptTimeout()
	s.jsRT.FlushIFrameLoads()
	s.fixupDisabledFocus()
	canvasChanged := canvasBefore != s.jsRT.CanvasVisualStamp()
	dynPending := s.jsRT.HasPendingDynamicScripts()
	layoutPending := s.drainScriptImages()
	mutated := s.focusStylePending
	if s.inv != nil {
		mutated = mutated || !s.inv.Empty()
		s.inv.Reset()
	}
	if !mutated && !layoutPending && !animChanged && !dynPending && !s.styleDirty.Load() && !s.layoutDirty.Load() {
		s.fixupHiddenFocus()
		if s.jsRT.ApplyInitialScrollSnaps() {
			return true
		}
		return canvasChanged
	}
	if animChanged && !mutated && !layoutPending && !dynPending && !s.styleDirty.Load() && !s.layoutDirty.Load() {
		if !s.refreshPaintOnlyAnimationStyles(now) {
			if err := s.Reflow(viewportW); err != nil {
				return false
			}
		}
		s.jsRT.ApplyInitialScrollSnaps()
		return true
	}
	if atomic.LoadInt32(&s.deferredActive) > 0 {
		s.focusStylePending = true
		return false
	}
	if s.lastRestyleDuration > 50*time.Millisecond && time.Since(s.lastRestyleStart) < 250*time.Millisecond {
		if s.restyleDeferredAt.IsZero() {
			s.restyleDeferredAt = time.Now()
		}
		if time.Since(s.restyleDeferredAt) < 100*time.Millisecond {
			s.focusStylePending = true
			return canvasChanged
		}
	}
	s.restyleDeferredAt = time.Time{}
	wasFocusPending := s.focusStylePending
	s.focusStylePending = false
	if !wasFocusPending && !animChanged && !layoutPending && !dynPending && !s.styleDirty.Load() && !s.layoutDirty.Load() && (s.Doc == nil || !s.Doc.FullStyleDirty) && s.Arena != nil && s.viewportW == viewportW && !s.hasInFlightStyles() {
		s.fixupHiddenFocus()
		return s.jsRT.ApplyInitialScrollSnaps() || canvasChanged
	}
	restyleStart := time.Now()
	visits := s.workCounts.styleNodeVisits.Load()
	layouts := s.workCounts.layoutBuilds.Load()
	if err := s.RestyleAndReflow(viewportW); err != nil {
		return false
	}
	s.fixupHiddenFocus()
	s.lastRestyleStart = restyleStart
	s.lastRestyleDuration = time.Since(restyleStart)
	if animChanged && s.workCounts.layoutBuilds.Load() == layouts {
		if err := s.Reflow(viewportW); err != nil {
			return false
		}
	}
	if layoutPending && s.workCounts.layoutBuilds.Load() == layouts {
		if err := s.Reflow(viewportW); err != nil {
			return false
		}
	}
	if layoutPending {
		s.clearScriptImgsLayoutPending()
	}
	snapped := s.jsRT.ApplyInitialScrollSnaps()
	return s.workCounts.styleNodeVisits.Load() != visits || s.workCounts.layoutBuilds.Load() != layouts || canvasChanged || animChanged || layoutPending || snapped || dynPending
}

func (s *Session) RestyleAndReflow(viewportW float32) error {
	if s == nil {
		return nil
	}
	beforeResolves := s.workCounts.styleResolves.Load()
	_ = s.flushCSSOMStyles(false)
	if s.workCounts.styleResolves.Load() != beforeResolves {
		s.clearDetachedFocus()
		return s.Reflow(viewportW)
	}
	s.clearDetachedFocus()
	s.opMu.Lock()
	s.workCounts.styleResolves.Add(1)
	if s.styleResolver == nil {
		s.styleResolver = style.NewResolver(s.sheets)
	}
	if incremental, ok := s.styleResolver.ResolveInteractiveStates(s.Doc, s.styleViewport(), s.customFonts, s.Styles, s.PseudoStyles); ok {
		s.styleDirty.Store(false)
		s.workCounts.styleNodeVisits.Add(uint64(incremental.Visited))
		s.syncTransitions(incremental.PreviousStyles, s.Styles, time.Now())
		layoutChanged := interactiveLayoutChanged(incremental, s.Styles, s.PseudoStyles)
		if !layoutChanged && !s.hasInFlightStyles() && s.Arena.RefreshComputedStylesForNodes(s.Styles, incremental.Nodes) {
			s.Arena.RefreshPlaceholderStyles(s.PseudoStyles)
			s.layoutDirty.Store(false)
			s.opMu.Unlock()
			return nil
		}
		s.opMu.Unlock()
		return s.Reflow(viewportW)
	}
	if s.PseudoStyles == nil {
		s.PseudoStyles = make(map[style.PseudoKey]*style.ComputedStyle)
	}
	if delta, ok := s.styleResolver.ResolveViewportIncrementalDelta(s.Doc, s.styleViewport(), s.customFonts, s.Styles, s.PseudoStyles); ok {
		s.styleDirty.Store(false)
		s.workCounts.styleNodeVisits.Add(uint64(delta.Visited))
		if delta.Visited == 0 && s.Doc.TreeSeq() == s.arenaTreeSeq && !s.hasInFlightStyles() {
			s.layoutDirty.Store(false)
			s.opMu.Unlock()
			return nil
		}
		s.syncTransitions(delta.PreviousStyles, s.Styles, time.Now())
		layoutChanged := interactiveLayoutChanged(delta, s.Styles, s.PseudoStyles)
		if s.Doc.TreeSeq() == s.arenaTreeSeq && !layoutChanged && !s.hasInFlightStyles() && s.Arena.RefreshComputedStylesForNodes(s.Styles, delta.Nodes) {
			s.Arena.RefreshPlaceholderStyles(s.PseudoStyles)
			s.layoutDirty.Store(false)
			s.opMu.Unlock()
			return nil
		}
		s.opMu.Unlock()
		return s.Reflow(viewportW)
	}
	styles := s.styleResolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
	pseudoStyles := s.styleResolver.ResolvePseudoElements(s.Doc, styles, s.customFonts)
	s.styleDirty.Store(false)
	s.workCounts.styleNodeVisits.Add(uint64(len(styles)))
	s.syncTransitions(s.Styles, styles, time.Now())
	if s.Doc.TreeSeq() == s.arenaTreeSeq && !s.hasInFlightStyles() && sameLayoutStyles(s.Styles, styles) && sameLayoutPseudoStyles(s.PseudoStyles, pseudoStyles) && s.Arena.RefreshComputedStyles(styles) {
		s.Arena.RefreshPlaceholderStyles(pseudoStyles)
		s.Styles = styles
		s.PseudoStyles = pseudoStyles
		s.layoutDirty.Store(false)
		s.opMu.Unlock()
		return nil
	}
	s.Styles = styles
	s.PseudoStyles = pseudoStyles
	s.opMu.Unlock()
	return s.Reflow(viewportW)
}

func (s *Session) HasPseudoClassRule(pseudo string) bool {
	if s == nil || pseudo == "" {
		return false
	}
	needle := ":" + strings.ToLower(strings.TrimSpace(pseudo))
	s.opMu.Lock()
	defer s.opMu.Unlock()
	for _, sheet := range s.sheets {
		if sheet == nil {
			continue
		}
		for _, rule := range sheet.Rules {
			for _, selector := range rule.SelectorStrs {
				if strings.Contains(strings.ToLower(selector), needle) {
					return true
				}
			}
		}
	}
	return false
}

func (s *Session) HasValidityClassRules() bool {
	return s.HasPseudoClassRule("valid") || s.HasPseudoClassRule("invalid") ||
		s.HasPseudoClassRule("user-valid") || s.HasPseudoClassRule("user-invalid")
}

func (s *Session) JSMutationSink() func() {
	return func() {
		atomic.AddUint64(&s.styleDOMSeq, 1)
		if s.inv != nil {
			s.inv.Add(DOMMutation, frame.RectF{}, 0)
		}
	}
}

func (s *Session) JSLiveNodeCount() int {
	if s == nil || s.jsNodeBudget == nil {
		return 0
	}
	return s.jsNodeBudget.liveCount()
}

func (s *Session) SubresourceBytesUsed() int64 {
	if s == nil || s.sub == nil {
		return 0
	}
	s.sub.mu.Lock()
	defer s.sub.mu.Unlock()
	return s.sub.used
}

func (s *Session) HasPendingDOMMutation() bool {
	return s != nil && s.inv != nil && s.inv.domMutationPending
}

func (s *Session) CanDeferControlEditReflow() bool {
	return s.HasPendingDOMMutation() && atomic.LoadInt32(&s.deferredActive) == 0
}

func (s *Session) FocusedInputValueDoesNotAffectLayout() bool {
	if s == nil {
		return false
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.focus == nil || s.focus.DataAtom != dom.AtomInput {
		return false
	}
	switch strings.ToLower(s.focus.GetAttribute("type")) {
	case "", "text", "password", "email", "tel", "url", "search", "number":
		return true
	default:
		return false
	}
}

func (s *Session) FocusedTextareaValueDoesNotAffectLayout() bool {
	if s == nil {
		return false
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.focus == nil || s.focus.DataAtom != dom.AtomTextarea {
		return false
	}
	cs := s.Styles[s.focus.ID]
	if cs == nil || cs.Width < 0 || cs.Height < 0 {
		return false
	}
	if s.HasPendingDOMMutation() {
		return false
	}
	obj := s.objectFor(s.focus)
	if obj == nil {
		return false
	}
	value := s.controlValue(s.focus)
	if strings.ContainsAny(value, "\n\r") {
		return false
	}
	x0, _, x1, _ := obj.ContentRect()
	avail := x1 - x0
	if avail <= 0 {
		return false
	}
	fontSize := int32(cs.FontSize)
	if fontSize <= 0 {
		fontSize = 16
	}
	slot := cs.FontSlot()
	var pen int32
	for _, r := range value {
		advance := fontSize / 2 * 64
		if s.metrics != nil {
			advance = s.metrics.GlyphAdvanceFixed(fontSize, r, slot)
		}
		pen += advance
	}
	return float32((pen+32)>>6) <= avail
}

func (s *Session) ActiveElement() *dom.Node {
	if s == nil {
		return nil
	}
	if n := s.focusState.Load(); n != nil {
		return n
	}
	if s.Doc == nil {
		return nil
	}
	if s.Doc.Body != nil {
		return s.Doc.Body
	}
	return s.Doc.HTML
}

func (s *Session) tickCSSAnimations(now time.Time) bool {
	changed := false
	if s.Animations != nil {
		revision := s.Animations.Revision()
		s.TickAnimations(now)
		changed = s.Animations.Revision() != revision
		if ends := s.Animations.TakeEndEvents(); len(ends) > 0 {
			s.pendingAnimationEnds = append(s.pendingAnimationEnds, ends...)
			changed = true
		}
	}
	if s.tickCSSTransitions(now) {
		changed = true
	}
	return changed
}

func (s *Session) TickAnimations(now time.Time) bool {
	if s.Animations == nil {
		return false
	}
	s.Animations.PinUnpinned(now)
	active := s.Animations.Update(now)
	return active
}

func (s *Session) AnimationsActive() bool {
	if s.Animations != nil && s.Animations.HasActive() {
		return true
	}
	return s.Transitions != nil && s.Transitions.HasActive()
}

func (s *Session) startAnimations() {
	if s.Styles == nil {
		return
	}
	kfMap := make(map[string][]css.KeyframeStop)
	for _, sheet := range s.sheets {
		for _, kf := range sheet.Keyframes {
			kfMap[kf.Name] = kf.Stops
		}
	}
	if len(kfMap) == 0 {
		return
	}
	hasAnimations := false
	for _, cs := range s.Styles {
		al := cs.AnimationList()
		for i := 0; i < al.Count(); i++ {
			name := al.At(i).Name
			if name == "" || strings.EqualFold(name, "none") {
				continue
			}
			if _, ok := kfMap[name]; ok {
				hasAnimations = true
				break
			}
		}
		if hasAnimations {
			break
		}
	}
	if !hasAnimations {
		return
	}
	if s.Animations == nil {
		s.Animations = &AnimationController{}
	}
	now := time.Now()
	for id, cs := range s.Styles {
		al := cs.AnimationList()
		for i := 0; i < al.Count(); i++ {
			a := al.At(i)
			if a.Name == "" || strings.EqualFold(a.Name, "none") {
				continue
			}
			stops, ok := kfMap[a.Name]
			if !ok {
				continue
			}
			s.Animations.Add(
				id,
				a.Name,
				stops,
				a.Duration,
				a.Delay,
				a.Timing,
				a.IterCount,
				a.Direction,
				a.FillMode,
				now,
			)
			if strings.EqualFold(a.PlayState, "paused") {
				s.Animations.SetPlayState(id, a.Name, "paused")
			}
		}
	}
}

func (s *Session) StyleSheetText(url string) (string, bool) {
	return s.cssText.lookup(url)
}

func (s *Session) Stylesheets() []*css.Stylesheet {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	out := make([]*css.Stylesheet, len(s.sheets))
	copy(out, s.sheets)
	return out
}

func (s *Session) DOMStats() (nodeCount int, maxDepth int) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.Doc == nil {
		return 0, 0
	}
	var walk func(n *dom.Node, depth int)
	walk = func(n *dom.Node, depth int) {
		if n == nil {
			return
		}
		nodeCount++
		if depth > maxDepth {
			maxDepth = depth
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, depth+1)
		}
	}
	walk(&s.Doc.Node, 1)
	return nodeCount, maxDepth
}

func (s *Session) EvaluateJS(expr string) (string, error) {
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt == nil {
		return "", errors.New("engine: JS runtime not active")
	}
	res, err := rt.Evaluate(expr)
	if err == nil {
		_ = s.flushCSSOMStyles(true)
	}
	return res, err
}

func (s *Session) ConsoleLogs() []js.ConsoleEntry {
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt == nil {
		return nil
	}
	return rt.ConsoleLogs()
}

func (s *Session) ClearConsoleLogs() {
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt != nil {
		rt.ClearConsoleLogs()
	}
}

func (s *Session) DarkMode() bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.darkMode
}

func (s *Session) HighContrast() bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.highContrast
}

func (s *Session) SetDarkMode(enabled bool) {
	s.opMu.Lock()
	s.darkMode = enabled
	s.opMu.Unlock()
}

func (s *Session) SetHighContrast(enabled bool) {
	s.opMu.Lock()
	s.highContrast = enabled
	s.opMu.Unlock()
}

func (s *Session) SetViewportScrollCallback(fn func(x, y float64)) {
	s.scrollCbMu.Lock()
	s.onViewportScroll = fn
	s.scrollCbMu.Unlock()
}

func (s *Session) SetPrintCallback(fn func()) {
	s.printCbMu.Lock()
	s.onPrint = fn
	s.printCbMu.Unlock()
}

func (s *Session) SyncViewportScroll(x, y float64) {
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	if s.jsRT == nil {
		return
	}
	s.jsRT.SyncWindowScroll(x, y)
}

func (s *Session) ViewportScroll() (float64, float64) {
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	if s.jsRT == nil {
		return 0, 0
	}
	return s.jsRT.WindowScrollX(), s.jsRT.WindowScrollY()
}

func (s *Session) takeSpareArena() *layout.Arena {
	a := s.spareArena
	s.spareArena = nil
	return a
}

func (s *Session) commitArena(candidate *layout.Arena) {
	if s.Arena != nil && s.Arena != candidate {
		s.spareArena = s.Arena
	}
	s.Arena = candidate
}

func (s *Session) HasViewportDependentPositioning() bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.Arena != nil && s.Arena.HasViewportDependentPos
}

func (s *Session) mediaOptions() css.MediaOptions {
	return css.MediaOptions{
		ViewportWidth: s.viewportW,
		DarkMode:      s.darkMode,
		HighContrast:  s.highContrast,
	}
}
