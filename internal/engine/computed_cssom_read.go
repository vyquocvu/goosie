package engine

import (
	"net/url"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/style"
)

func (s *Session) pseudoStyleValues(n *dom.Node, pseudo string) map[string]string {
	if s == nil || n == nil || pseudo == "" || n.Doc != s.Doc {
		return nil
	}
	s.refreshStylesForCSSOMRead()
	cs, ok := s.pseudoStyleForRead(n, pseudo)
	if !ok {
		return nil
	}
	values := styleValuesFrom(cs, 0, 0, false)
	if values == nil {
		return nil
	}
	if cs.TextTransform != "" {
		values["text-transform"] = cs.TextTransform
	}
	if text := style.PseudoContentValue(pseudo, cs, s.pseudoAttrLookup(n), s.resolveContentURLRef); text != "" {
		values["content"] = text
	}
	if _, ok := values["width"]; !ok {
		values["width"] = "auto"
	}
	if _, ok := values["height"]; !ok {
		values["height"] = "auto"
	}
	if parent := s.Styles[n.ID]; parent != nil {
		for name, value := range parent.Custom {
			if _, exists := values[name]; !exists && strings.HasPrefix(name, "--") {
				values[name] = value
			}
		}
	}
	if pseudo == "backdrop" {
		values["position"] = "fixed"
		if !cs.HasTop {
			values["top"] = "0px"
		}
		if !cs.HasRight {
			values["right"] = "0px"
		}
		if !cs.HasBottom {
			values["bottom"] = "0px"
		}
		if !cs.HasLeft {
			values["left"] = "0px"
		}
	}
	if pseudo == "first-line" {
		values["width"] = "auto"
		values["height"] = "auto"
		values["opacity"] = "1"
		values["visibility"] = "visible"
	}
	return values
}

func (s *Session) pseudoStyleForRead(n *dom.Node, pseudo string) (*style.ComputedStyle, bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if cs := s.PseudoStyles[style.PseudoKey{NodeID: n.ID, Pseudo: pseudo}]; cs != nil {
		return cs, true
	}
	return s.styleResolver.PseudoStyleForRead(n, pseudo, s.Styles, s.customFonts)
}

func (s *Session) pseudoAttrLookup(n *dom.Node) func(string) (string, bool) {
	if n == nil {
		return nil
	}
	return func(name string) (string, bool) {
		if !n.HasAttribute(name) {
			return "", false
		}
		return n.GetAttribute(name), true
	}
}

func (s *Session) resolveContentURLRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	base := s.documentBase()
	if base == "" {
		return ref
	}
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return b.ResolveReference(r).String()
}

func (s *Session) refreshStylesForCSSOMRead() {
	if s == nil {
		return
	}
	s.clearDetachedFocus()
	if err := s.flushCSSOMStyles(false); err != nil {
		return
	}
	s.opMu.Lock()
	focusPending := s.focusStylePending
	if focusPending {
		s.focusStylePending = false
	}
	s.opMu.Unlock()
	full := s.Doc != nil && s.Doc.FullStyleDirty
	if focusPending || s.HasPendingDOMMutation() || full {
		s.styleDirty.Store(true)
	}
	if !s.styleDirty.Swap(false) {
		return
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.styleResolver == nil || s.Doc == nil {
		return
	}
	if s.PseudoStyles == nil {
		s.PseudoStyles = make(map[style.PseudoKey]*style.ComputedStyle)
	}
	if delta, ok := s.styleResolver.ResolveViewportIncrementalDelta(s.Doc, s.styleViewport(), s.customFonts, s.Styles, s.PseudoStyles); ok {
		s.syncTransitions(delta.PreviousStyles, s.Styles, time.Now())
		s.workCounts.styleResolves.Add(1)
		s.workCounts.styleNodeVisits.Add(uint64(delta.Visited))
	} else {
		styles := s.styleResolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
		pseudos := s.styleResolver.ResolvePseudoElements(s.Doc, styles, s.customFonts)
		s.syncTransitions(s.Styles, styles, time.Now())
		s.Styles = styles
		s.PseudoStyles = pseudos
		s.workCounts.styleResolves.Add(1)
		s.workCounts.styleNodeVisits.Add(uint64(len(styles)))
	}
}

func (s *Session) cssomOverlaySnapshot() js.CSSOMOverlay {
	if s == nil {
		return js.CSSOMOverlay{}
	}
	if s.cssomOverlay != nil {
		return s.cssomOverlay()
	}
	if s.jsRT == nil {
		return js.CSSOMOverlay{}
	}
	return s.jsRT.CSSOMOverlaySnapshot()
}

func (s *Session) cssomMutationChanged() {
	if s == nil {
		return
	}
	s.styleDirty.Store(true)
	s.layoutDirty.Store(true)
}

func (s *Session) flushCSSOMStyles(relayout bool) error {
	if s == nil || s.jsRT == nil || s.Doc == nil {
		return nil
	}
	if s.jsRT.CSSOMRevision() == s.cssomRevision {
		if !s.loadSheetsInstalled {
			if relayout && s.layoutDirty.Load() && s.Arena != nil {
				s.opMu.Lock()
				w := s.viewportW
				s.opMu.Unlock()
				return s.Reflow(w)
			}
			return nil
		}
		s.opMu.Lock()
		unchanged := s.Doc.StylesheetSeq() == s.styleDOMSeqInstalled.Load() && s.styleInstalled.dom != "" && s.mediaOptions() == s.styleInstalled.media
		w := s.viewportW
		s.opMu.Unlock()
		if unchanged {
			if relayout && s.layoutDirty.Load() && s.Arena != nil {
				return s.Reflow(w)
			}
			return nil
		}
	}
	if !s.opMu.TryLock() {
		s.styleDirty.Store(true)
		s.layoutDirty.Store(true)
		return nil
	}
	overlay := s.cssomOverlaySnapshot()
	domDue := false
	domSignature := s.styleInstalled
	if s.loadSheetsInstalled {
		domSeq := s.Doc.StylesheetSeq()
		domSig := s.styleInstalled.dom
		if domSeq != s.styleDOMSeqInstalled.Load() || domSig == "" {
			domSig = stylesheetDOMSignature(s.Doc)
			s.styleDOMSeqInstalled.Store(domSeq)
		}
		domSignature = styleInstall{dom: domSig, media: s.mediaOptions()}
		domDue = domSignature != s.styleInstalled
	}
	if overlay.Revision == s.cssomRevision && !domDue {
		w := s.viewportW
		needReflow := relayout && s.layoutDirty.Load() && s.Arena != nil
		s.opMu.Unlock()
		if needReflow {
			return s.Reflow(w)
		}
		return nil
	}
	sheets, err := s.collectCSSOMSheets(overlay)
	if err != nil {
		s.cssomRevision = overlay.Revision
		if s.loadSheetsInstalled {
			s.styleInstalled = domSignature
		}
		s.opMu.Unlock()
		s.recordScriptError(err)
		return err
	}
	resolver := style.NewResolver(sheets)
	styles := resolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
	pseudoStyles := resolver.ResolvePseudoElements(s.Doc, styles, s.customFonts)
	s.syncTransitions(s.Styles, styles, time.Now())
	s.sheets = sheets
	s.styleResolver = resolver
	s.Styles = styles
	s.PseudoStyles = pseudoStyles
	s.cssomRevision = overlay.Revision
	if s.loadSheetsInstalled {
		s.styleInstalled = domSignature
	}
	s.workCounts.styleResolves.Add(1)
	s.workCounts.styleNodeVisits.Add(uint64(len(styles)))
	s.styleDirty.Store(false)
	s.layoutDirty.Store(true)
	layoutPending := relayout && s.Arena != nil
	viewportW := s.viewportW
	previousFonts := s.customFonts
	s.opMu.Unlock()
	s.loadFonts(sheets)
	if s.deferFonts && s.loadSheetsInstalled && len(s.pendingFonts) > 0 {
		s.LoadDeferredFonts(nil)
	}
	s.opMu.Lock()
	if s.customFonts != previousFonts {
		styles := resolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
		s.syncTransitions(s.Styles, styles, time.Now())
		s.Styles = styles
		s.PseudoStyles = resolver.ResolvePseudoElements(s.Doc, s.Styles, s.customFonts)
		s.workCounts.styleResolves.Add(1)
		s.workCounts.styleNodeVisits.Add(uint64(len(s.Styles)))
	}
	s.opMu.Unlock()
	s.loadImages()
	if layoutPending {
		return s.Reflow(viewportW)
	}
	return nil
}
