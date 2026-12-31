package style

import (
	"encoding/base64"
	"net/url"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func Resolve(doc *dom.Document, sheets []*css.Stylesheet, fonts *CustomFonts) map[dom.NodeID]*ComputedStyle {
	return ResolveViewport(doc, sheets, Viewport{}, fonts)
}

type Resolver struct {
	mu                         sync.Mutex
	index                      *ruleIndex
	incrementalInteractiveSafe bool
	hasSnapshot                bool
	snapshotViewport           Viewport
	snapshotTreeSeq            uint64
	snapshotInteractiveSeq     uint64
	snapshotStates             map[*dom.Node]uint8
	snapshotProperties         map[string]dom.PropertyDefinition
	lastResultSize             int
	hasFullResolve             bool
	lastDoc                    *dom.Document
	lastViewport               Viewport
	lastFonts                  *CustomFonts
	lastTargetID               string
}

func NewResolver(sheets []*css.Stylesheet) *Resolver {
	allSheets := make([]*css.Stylesheet, 0, len(sheets)+1)
	allSheets = append(allSheets, UserAgentStylesheet())
	allSheets = append(allSheets, sheets...)
	index := buildRuleIndex(allSheets)
	interactiveSafe, _ := interactiveSelectorSupport(index.selectors)
	return &Resolver{index: index, incrementalInteractiveSafe: interactiveSafe}
}

func (r *Resolver) ResolveViewport(doc *dom.Document, vp Viewport, fonts *CustomFonts) map[dom.NodeID]*ComputedStyle {
	if r == nil || r.index == nil || doc == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.index.loadDocumentProperties(doc)
	result := make(map[dom.NodeID]*ComputedStyle, r.lastResultSize)
	six := css.NewSiblingIndex()
	r.index.styleSlab = nil
	r.index.styleSlabIdx = 0
	r.index.useStyleSlab = true
	r.index.resetMPC()
	defer func() {
		r.index.useStyleSlab = false
		r.index.styleSlab = nil
		r.index.styleSlabIdx = 0
		if r.index.mpc != nil {
			clear(r.index.mpc[:])
		}
	}()
	canParallel := runtime.GOMAXPROCS(0) > 1 && !r.index.hasScope && !r.index.hasHas
	for c := doc.Node.FirstChild; c != nil; c = c.NextSibling {
		resolveNodeTop(c, r.index, nil, result, vp, fonts, six, nil, false, canParallel, 0)
	}
	r.lastResultSize = len(result)
	r.hasFullResolve = true
	r.lastDoc = doc
	r.lastViewport = vp
	r.lastFonts = fonts
	r.lastTargetID = doc.TargetID
	doc.FullStyleDirty = false
	doc.Node.ClearStyleDirty()
	if r.incrementalInteractiveSafe {
		r.snapshotInteractiveState(doc, vp)
	}
	return result
}

func nodeHasHasCandidate(index *ruleIndex, n *dom.Node) bool {
	if !index.hasHas || n == nil || !n.Element() {
		return false
	}
	for _, c := range index.candidates(n) {
		if c.hasHas {
			return true
		}
	}
	return false
}

func deleteNodePseudos(pseudos map[PseudoKey]*ComputedStyle, id dom.NodeID) {
	if len(pseudos) == 0 {
		return
	}
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "before"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "after"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "first-letter"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "first-line"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "placeholder"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "selection"})
	delete(pseudos, PseudoKey{NodeID: id, Pseudo: "marker"})
}

func saveNodePseudos(pseudos map[PseudoKey]*ComputedStyle, dst map[PseudoKey]*ComputedStyle, id dom.NodeID) {
	if len(pseudos) == 0 {
		return
	}
	for _, name := range [...]string{"before", "after", "first-letter", "first-line", "placeholder", "selection", "marker"} {
		key := PseudoKey{NodeID: id, Pseudo: name}
		if cs, ok := pseudos[key]; ok {
			if _, saved := dst[key]; !saved {
				dst[key] = cs
			}
		}
	}
}

func (r *Resolver) ResolveViewportIncrementalDelta(doc *dom.Document, vp Viewport, fonts *CustomFonts, styles map[dom.NodeID]*ComputedStyle, pseudos map[PseudoKey]*ComputedStyle) (InteractiveResolution, bool) {
	var out InteractiveResolution
	if r == nil || r.index == nil || doc == nil {
		return out, false
	}
	if !r.hasFullResolve || styles == nil || doc.FullStyleDirty || r.lastDoc != doc || r.lastViewport != vp || r.lastFonts != fonts || r.lastTargetID != doc.TargetID || len(doc.RegisteredProperties()) > 0 {
		return out, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !doc.Node.StyleDirty && !doc.Node.ChildStyleDirty {
		return out, true
	}
	if pseudos == nil {
		pseudos = make(map[PseudoKey]*ComputedStyle)
	}
	r.index.styleSlab = nil
	r.index.styleSlabIdx = 0
	r.index.useStyleSlab = true
	r.index.resetMPC()
	defer func() {
		r.index.useStyleSlab = false
		r.index.styleSlab = nil
		r.index.styleSlabIdx = 0
		if r.index.mpc != nil {
			clear(r.index.mpc[:])
		}
	}()
	six := css.NewSiblingIndex()
	recordPrev := func(id dom.NodeID) {
		if out.PreviousStyles == nil {
			out.PreviousStyles = make(map[dom.NodeID]*ComputedStyle, 16)
		}
		if _, exists := out.PreviousStyles[id]; !exists {
			out.PreviousStyles[id] = styles[id]
			out.Nodes = append(out.Nodes, id)
		}
	}
	var walk func(n *dom.Node, force bool)
	walk = func(n *dom.Node, force bool) {
		if n == nil {
			return
		}
		if !force && !n.StyleDirty && !n.ChildStyleDirty {
			return
		}
		recompute := force || n.StyleDirty || nodeHasHasCandidate(r.index, n)
		onlyHasCheck := recompute && !force && !n.StyleDirty
		var prevStyle *ComputedStyle
		if onlyHasCheck && n.Element() {
			prevStyle = styles[n.ID]
		}
		if recompute {
			out.Visited++
			if n.Element() {
				recordPrev(n.ID)
				parentStyle := findParentStyle(n, styles)
				cs := computeStyle(n, r.index, nil, parentStyle, vp, fonts, six, styles)
				styles[n.ID] = cs
				if len(pseudos) > 0 {
					if out.PreviousPseudo == nil {
						out.PreviousPseudo = make(map[PseudoKey]*ComputedStyle)
					}
					saveNodePseudos(pseudos, out.PreviousPseudo, n.ID)
					deleteNodePseudos(pseudos, n.ID)
				}
				if r.index.pseudoMask != 0 {
					cands := r.index.candidates(n)
					resolveGeneratedPseudoStyles(n, cands, generatedPseudoMask(cands), cs, fonts, six, pseudos)
				}
			} else if n.Text() {
				if parentStyle := findParentStyle(n, styles); parentStyle != nil {
					recordPrev(n.ID)
					styles[n.ID] = inheritStyle(parentStyle)
				}
			}
		}
		n.StyleDirty = false
		n.ChildStyleDirty = false
		if n.ShadowRoot != nil {
			sub := make(map[dom.NodeID]struct{})
			collectStyleSubtree(n, sub)
			for id := range sub {
				recordPrev(id)
			}
			resolveNode(n, r.index, nil, styles, vp, fonts, six)
			return
		}
		childForce := recompute
		if onlyHasCheck && !r.index.hasHasNonSubject && prevStyle != nil && reflect.DeepEqual(prevStyle, styles[n.ID]) {
			childForce = false
		}
		hasDirtyChild := false
		if !childForce && r.index.hasHas && r.index.hasSiblingCombinator {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.StyleDirty {
					hasDirtyChild = true
					break
				}
			}
		}
		var selfStyle, textStyle *ComputedStyle
		if childForce && n.Element() {
			selfStyle = styles[n.ID]
		}
		siblingDirty := false
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if childForce && c.Text() && selfStyle != nil {
				if textStyle == nil {
					textStyle = inheritStyle(selfStyle)
				}
				recordPrev(c.ID)
				styles[c.ID] = textStyle
				c.StyleDirty = false
				c.ChildStyleDirty = false
				out.Visited++
				continue
			}
			forceChild := childForce || siblingDirty
			if !forceChild && !c.StyleDirty && !c.ChildStyleDirty {
				if hasDirtyChild && nodeHasHasCandidate(r.index, c) {
					walk(c, false)
				}
				continue
			}
			wasDirty := c.StyleDirty
			walk(c, forceChild)
			if r.index.hasSiblingCombinator && wasDirty && c.Element() {
				siblingDirty = true
			}
		}
	}
	doc.Node.StyleDirty = false
	doc.Node.ChildStyleDirty = false
	for c := doc.Node.FirstChild; c != nil; c = c.NextSibling {
		walk(c, false)
	}
	r.lastResultSize = len(styles)
	if r.incrementalInteractiveSafe {
		r.snapshotInteractiveState(doc, vp)
	}
	return out, true
}

func (r *Resolver) ResolveViewportIncremental(doc *dom.Document, vp Viewport, fonts *CustomFonts, prevStyles map[dom.NodeID]*ComputedStyle, prevPseudos map[PseudoKey]*ComputedStyle) (map[dom.NodeID]*ComputedStyle, map[PseudoKey]*ComputedStyle, int, bool) {
	if r == nil || r.index == nil || doc == nil {
		return nil, nil, 0, false
	}
	if !r.hasFullResolve || prevStyles == nil || doc.FullStyleDirty || r.lastDoc != doc || r.lastViewport != vp || r.lastFonts != fonts || r.lastTargetID != doc.TargetID || len(doc.RegisteredProperties()) > 0 {
		styles := r.ResolveViewport(doc, vp, fonts)
		pseudos := r.ResolvePseudoElements(doc, styles, fonts)
		return styles, pseudos, len(styles), false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !doc.Node.StyleDirty && !doc.Node.ChildStyleDirty {
		return prevStyles, prevPseudos, 0, true
	}
	result := make(map[dom.NodeID]*ComputedStyle, len(prevStyles)+16)
	for k, v := range prevStyles {
		result[k] = v
	}
	pseudos := make(map[PseudoKey]*ComputedStyle, len(prevPseudos)+8)
	for k, v := range prevPseudos {
		pseudos[k] = v
	}
	six := css.NewSiblingIndex()
	visited := 0
	var walk func(n *dom.Node, force bool)
	walk = func(n *dom.Node, force bool) {
		if n == nil {
			return
		}
		if !force && !n.StyleDirty && !n.ChildStyleDirty {
			return
		}
		recompute := force || n.StyleDirty || nodeHasHasCandidate(r.index, n)
		onlyHasCheck := recompute && !force && !n.StyleDirty
		var prevStyle *ComputedStyle
		if onlyHasCheck && n.Element() {
			prevStyle = result[n.ID]
		}
		if recompute {
			visited++
			if n.Element() {
				parentStyle := findParentStyle(n, result)
				cs := computeStyle(n, r.index, nil, parentStyle, vp, fonts, six, result)
				result[n.ID] = cs
				deleteNodePseudos(pseudos, n.ID)
				if r.index.pseudoMask != 0 {
					cands := r.index.candidates(n)
					resolveGeneratedPseudoStyles(n, cands, generatedPseudoMask(cands), cs, fonts, six, pseudos)
				}
			} else if n.Text() {
				if parentStyle := findParentStyle(n, result); parentStyle != nil {
					result[n.ID] = inheritStyle(parentStyle)
				}
			}
		}
		n.StyleDirty = false
		n.ChildStyleDirty = false
		if n.ShadowRoot != nil {
			resolveNode(n, r.index, nil, result, vp, fonts, six)
			return
		}
		childForce := recompute
		if onlyHasCheck && !r.index.hasHasNonSubject && prevStyle != nil && reflect.DeepEqual(prevStyle, result[n.ID]) {
			childForce = false
		}
		hasDirtyChild := false
		if !childForce && r.index.hasHas && r.index.hasSiblingCombinator {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.StyleDirty {
					hasDirtyChild = true
					break
				}
			}
		}
		var selfStyle, textStyle *ComputedStyle
		if childForce && n.Element() {
			selfStyle = result[n.ID]
		}
		siblingDirty := false
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if childForce && c.Text() && selfStyle != nil {
				if textStyle == nil {
					textStyle = inheritStyle(selfStyle)
				}
				result[c.ID] = textStyle
				c.StyleDirty = false
				c.ChildStyleDirty = false
				visited++
				continue
			}
			forceChild := childForce || siblingDirty
			if !forceChild && !c.StyleDirty && !c.ChildStyleDirty {
				if hasDirtyChild && nodeHasHasCandidate(r.index, c) {
					walk(c, false)
				}
				continue
			}
			wasDirty := c.StyleDirty
			walk(c, forceChild)
			if r.index.hasSiblingCombinator && wasDirty && c.Element() {
				siblingDirty = true
			}
		}
	}
	doc.Node.StyleDirty = false
	doc.Node.ChildStyleDirty = false
	for c := doc.Node.FirstChild; c != nil; c = c.NextSibling {
		walk(c, false)
	}
	r.lastResultSize = len(result)
	if r.incrementalInteractiveSafe {
		r.snapshotInteractiveState(doc, vp)
	}
	return result, pseudos, visited, true
}

func (r *Resolver) ResolvePseudoElements(doc *dom.Document, elementStyles map[dom.NodeID]*ComputedStyle, fonts *CustomFonts) map[PseudoKey]*ComputedStyle {
	if r == nil || r.index == nil || doc == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return resolvePseudoElements(doc, r.index, elementStyles, fonts)
}

func ResolveViewport(doc *dom.Document, sheets []*css.Stylesheet, vp Viewport, fonts *CustomFonts) map[dom.NodeID]*ComputedStyle {
	return NewResolver(sheets).ResolveViewport(doc, vp, fonts)
}

type nodeStylePair struct {
	id dom.NodeID
	cs *ComputedStyle
}

func resolveNode(n *dom.Node, index *ruleIndex, slotted []*indexedSelector, result map[dom.NodeID]*ComputedStyle, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex) {
	parentStyle := findParentStyle(n, result)
	resolveNodeTop(n, index, slotted, result, vp, fonts, six, parentStyle, true, false, ancestorBloomMask(n))
}

func resolveNodeTop(n *dom.Node, index *ruleIndex, slotted []*indexedSelector, result map[dom.NodeID]*ComputedStyle, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex, parentStyle *ComputedStyle, hasContainer bool, canParallel bool, ancestorMask uint64) {
	if n == nil {
		return
	}
	var selfStyle *ComputedStyle
	if n.Element() {
		selfStyle = computeStyleWithContainer(n, index, slotted, parentStyle, vp, fonts, six, result, hasContainer, ancestorMask)
		ancestorMask |= nodeBloomMask(n)
		result[n.ID] = selfStyle
		if selfStyle.ContainerType != "" && selfStyle.ContainerType != "normal" {
			hasContainer = true
		}
	} else if n.Text() {
		if parentStyle != nil {
			result[n.ID] = inheritStyleWithIndex(index, parentStyle)
		}
		return
	}
	if n.ShadowRoot != nil {
		prevShadowStyle := six.InShadowStyle()
		six.SetShadowStyle(true)
		var shadowSheets []*css.Stylesheet
		collectShadowStyleSheets(n.ShadowRoot.FirstChild, &shadowSheets)
		partSheet := &css.Stylesheet{}
		for _, indexed := range index.part {
			rule := *indexed.rule
			rule.Selectors = []css.Selector{indexed.sel}
			partSheet.Rules = append(partSheet.Rules, rule)
		}
		if len(partSheet.Rules) > 0 {
			shadowSheets = append(shadowSheets, partSheet)
		}
		for _, text := range n.ShadowRoot.AdoptedStyleSheetTexts {
			if strings.TrimSpace(text) != "" {
				shadowSheets = append(shadowSheets, css.Parse(text))
			}
		}
		shadowIndex := index
		var slottedRules []*indexedSelector
		if len(shadowSheets) > 0 {
			allShadowSheets := []*css.Stylesheet{UserAgentStylesheet()}
			allShadowSheets = append(allShadowSheets, shadowSheets...)
			shadowIndex = buildRuleIndex(allShadowSheets)
			slottedRules = shadowIndex.slotted
			if n.Doc != nil {
				shadowIndex.loadDocumentProperties(n.Doc)
			}

			pSize := float32(16)
			if parentStyle != nil {
				pSize = parentStyle.FontSize
			}
			applyHostStyles(n, shadowSheets, selfStyle, pSize, vp, fonts, six)
		}
		for sc := n.ShadowRoot.FirstChild; sc != nil; sc = sc.NextSibling {
			resolveNodeTop(sc, shadowIndex, nil, result, vp, fonts, six, selfStyle, true, false, ^uint64(0))
		}
		for sc := n.ShadowRoot.FirstChild; sc != nil; sc = sc.NextSibling {
			sc.ClearStyleDirty()
		}
		six.SetShadowStyle(prevShadowStyle)
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			parentForChild := selfStyle
			if slot := c.AssignedSlot(); slot != nil {
				if cs, ok := result[slot.ID]; ok {
					parentForChild = cs
				}
			}
			resolveNodeTop(c, index, slottedRules, result, vp, fonts, six, parentForChild, true, false, ancestorMask)
		}
		return
	}
	if canParallel && !hasContainer && selfStyle != nil && slotted == nil {
		elemKids := 0
		hasShadow := false
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Element() {
				elemKids++
				if c.ShadowRoot != nil {
					hasShadow = true
					break
				}
			}
		}
		if !hasShadow && elemKids >= 32 {
			resolveChildrenParallel(n, elemKids, index, selfStyle, result, vp, fonts, ancestorMask)
			return
		}
	}
	var textStyle *ComputedStyle
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Text() && selfStyle != nil {
			if textStyle == nil {
				textStyle = inheritStyleWithIndex(index, selfStyle)
			}
			result[c.ID] = textStyle
			continue
		}
		resolveNodeTop(c, index, nil, result, vp, fonts, six, selfStyle, hasContainer, canParallel, ancestorMask)
	}
}

func resolveChildrenParallel(parent *dom.Node, elemKids int, index *ruleIndex, parentStyle *ComputedStyle, result map[dom.NodeID]*ComputedStyle, vp Viewport, fonts *CustomFonts, ancestorMask uint64) {
	kids := make([]*dom.Node, 0, elemKids)
	var textStyle *ComputedStyle
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Text() {
			if textStyle == nil {
				textStyle = inheritStyleWithIndex(index, parentStyle)
			}
			result[c.ID] = textStyle
			continue
		}
		if c.Element() {
			_ = c.ClassList()
			kids = append(kids, c)
		}
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > len(kids) {
		workers = len(kids)
	}
	if workers < 2 {
		six := css.NewSiblingIndex()
		for _, c := range kids {
			resolveNodeTop(c, index, nil, result, vp, fonts, six, parentStyle, false, false, ancestorMask)
		}
		return
	}
	chunks := make([][]nodeStylePair, workers)
	fallbacks := make([]map[dom.NodeID]*ComputedStyle, workers)
	var wg sync.WaitGroup
	chunkSize := (len(kids) + workers - 1) / workers
	for w := 0; w < workers; w++ {
		start := w * chunkSize
		if start >= len(kids) {
			break
		}
		end := start + chunkSize
		if end > len(kids) {
			end = len(kids)
		}
		wg.Add(1)
		go func(wi int, slice []*dom.Node) {
			defer wg.Done()
			wIdx := index.workerClone()
			wSix := css.NewSiblingIndex()
			local := make([]nodeStylePair, 0, len(slice)*4)
			var localMap map[dom.NodeID]*ComputedStyle
			for _, c := range slice {
				resolveSubtreeLocal(c, wIdx, parentStyle, vp, fonts, wSix, &local, &localMap, ancestorMask)
			}
			chunks[wi] = local
			fallbacks[wi] = localMap
		}(w, kids[start:end])
	}
	wg.Wait()
	for _, ch := range chunks {
		for _, p := range ch {
			result[p.id] = p.cs
		}
	}
	for _, fm := range fallbacks {
		for id, cs := range fm {
			result[id] = cs
		}
	}
}

func resolveSubtreeLocal(n *dom.Node, index *ruleIndex, parentStyle *ComputedStyle, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex, out *[]nodeStylePair, fallback *map[dom.NodeID]*ComputedStyle, ancestorMask uint64) {
	if n == nil {
		return
	}
	if n.Text() {
		if parentStyle != nil {
			*out = append(*out, nodeStylePair{id: n.ID, cs: inheritStyleWithIndex(index, parentStyle)})
		}
		return
	}
	if !n.Element() {
		return
	}
	if n.ShadowRoot != nil {
		if *fallback == nil {
			*fallback = make(map[dom.NodeID]*ComputedStyle, 32)
		}
		resolveNodeTop(n, index, nil, *fallback, vp, fonts, six, parentStyle, true, false, ancestorMask)
		return
	}
	selfStyle := computeStyleWithContainer(n, index, nil, parentStyle, vp, fonts, six, nil, false, ancestorMask)
	*out = append(*out, nodeStylePair{id: n.ID, cs: selfStyle})
	childMask := ancestorMask | nodeBloomMask(n)
	if selfStyle.ContainerType != "" && selfStyle.ContainerType != "normal" {
		if *fallback == nil {
			*fallback = make(map[dom.NodeID]*ComputedStyle, 32)
		}
		(*fallback)[n.ID] = selfStyle
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			resolveNodeTop(c, index, nil, *fallback, vp, fonts, six, selfStyle, true, false, childMask)
		}
		return
	}
	var textStyle *ComputedStyle
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Text() {
			if textStyle == nil {
				textStyle = inheritStyleWithIndex(index, selfStyle)
			}
			*out = append(*out, nodeStylePair{id: c.ID, cs: textStyle})
			continue
		}
		if c.Element() {
			resolveSubtreeLocal(c, index, selfStyle, vp, fonts, six, out, fallback, childMask)
		}
	}
}

func slottedRulesFor(n *dom.Node) []*indexedSelector {
	if n == nil || n.Parent == nil || n.Parent.ShadowRoot == nil || n.AssignedSlot() == nil {
		return nil
	}
	var sheets []*css.Stylesheet
	collectShadowStyleSheets(n.Parent.ShadowRoot.FirstChild, &sheets)
	for _, text := range n.Parent.ShadowRoot.AdoptedStyleSheetTexts {
		if strings.TrimSpace(text) != "" {
			sheets = append(sheets, css.Parse(text))
		}
	}
	if len(sheets) == 0 {
		return nil
	}
	return buildRuleIndex(sheets).slotted
}

func collectShadowStyleSheets(root *dom.Node, sheets *[]*css.Stylesheet) {
	for c := root; c != nil; c = c.NextSibling {
		if c.Element() && c.Data == "style" {
			text := c.TextContent()
			if strings.TrimSpace(text) != "" {
				*sheets = append(*sheets, css.Parse(text))
			}
		} else if c.Element() && c.Data == "link" {
			if text, ok := shadowLinkDataCSS(c); ok && strings.TrimSpace(text) != "" {
				*sheets = append(*sheets, css.Parse(text))
			}
		}
		if c.FirstChild != nil {
			collectShadowStyleSheets(c.FirstChild, sheets)
		}
	}
}

func shadowLinkDataCSS(link *dom.Node) (string, bool) {
	if link == nil {
		return "", false
	}
	hasStylesheet := false
	isAlternate := false
	for _, tok := range strings.Fields(strings.ToLower(link.GetAttribute("rel"))) {
		if tok == "stylesheet" {
			hasStylesheet = true
		} else if tok == "alternate" {
			isAlternate = true
		}
	}
	if !hasStylesheet || isAlternate {
		return "", false
	}
	raw := strings.TrimSpace(link.GetAttribute("href"))
	if len(raw) < 5 || !strings.EqualFold(raw[:5], "data:") {
		return "", false
	}
	comma := strings.IndexByte(raw, ',')
	if comma < 0 {
		return "", false
	}
	meta := strings.ToLower(raw[5:comma])
	payload := raw[comma+1:]
	isBase64 := false
	if strings.HasSuffix(meta, ";base64") {
		isBase64 = true
		meta = strings.TrimSuffix(meta, ";base64")
	}
	mime := meta
	if semi := strings.IndexByte(mime, ';'); semi >= 0 {
		mime = mime[:semi]
	}
	mime = strings.TrimSpace(mime)
	if mime != "" && mime != "text/css" {
		return "", false
	}
	if isBase64 {
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return "", false
		}
		return string(decoded), true
	}
	decoded, err := url.PathUnescape(payload)
	if err != nil {
		return "", false
	}
	return decoded, true
}

func applyHostStyles(n *dom.Node, shadowSheets []*css.Stylesheet, cs *ComputedStyle, parentFontSize float32, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex) {
	if cs == nil || n == nil {
		return
	}
	var normal, important []cascadeEntry
	order := 0
	for _, sheet := range shadowSheets {
		for i := range sheet.Rules {
			rule := &sheet.Rules[i]
			matches := false
			for _, sel := range rule.Selectors {
				if sel.MatchesIndexed(n, six) {
					matches = true
					break
				}
			}
			if matches {
				for _, d := range rule.Declarations {
					e := cascadeEntry{
						decl:       inViewport(d, vp),
						origin:     2,
						layerOrder: 0,
						order:      order,
					}
					order++
					if d.Important {
						important = append(important, e)
					} else {
						normal = append(normal, e)
					}
				}
			}
		}
	}
	sortCascade(normal)
	sortCascade(important)
	vars := expanderFor(cs.Custom, normal, important, nil)
	if winner, ok := winningDeclValue("writing-mode", normal, important); ok {
		preResolveWritingMode(cs, nil, winner, vars)
	}
	for _, e := range normal {
		applyCascadeEntry(cs, nil, e, parentFontSize, vars, fonts)
	}
	for _, e := range important {
		applyCascadeEntry(cs, nil, e, parentFontSize, vars, fonts)
	}
}

func findParentStyle(n *dom.Node, result map[dom.NodeID]*ComputedStyle) *ComputedStyle {
	if slot := n.AssignedSlot(); slot != nil {
		if cs, ok := result[slot.ID]; ok {
			return cs
		}
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if cs, ok := result[p.ID]; ok {
			return cs
		}
	}
	return nil
}

func inheritStyle(parent *ComputedStyle) *ComputedStyle {
	return inheritStyleWithIndex(nil, parent)
}

func inheritStyleWithIndex(index *ruleIndex, parent *ComputedStyle) *ComputedStyle {
	if (parent.Display == DisplayInline || parent.Display == DisplayInlineListItem) && parent.Position == PositionStatic {
		return parent
	}
	switch parent.Display {
	case DisplayBlock, DisplayListItem, DisplayInlineBlock:
		if parent.Float == FloatNone && parent.Position == PositionStatic && parent.firstLineSpecified == 0 && (parent.VerticalAlign == "" || parent.VerticalAlign == "baseline") {
			return parent
		}
	}
	if index != nil && index.useStyleSlab {
		if index.styleSlabIdx >= len(index.styleSlab) {
			index.styleSlab = make([]ComputedStyle, 64)
			index.styleSlabIdx = 0
		}
		cs := &index.styleSlab[index.styleSlabIdx]
		index.styleSlabIdx++
		*cs = *parent
		cs.Display = DisplayInline
		cs.Float = FloatNone
		cs.Position = PositionStatic
		cs.firstLineSpecified = 0
		if parent.Display != DisplayInline {
			cs.VerticalAlign = "baseline"
		}
		return cs
	}
	cs := *parent
	cs.Display = DisplayInline
	cs.Float = FloatNone
	cs.Position = PositionStatic
	cs.firstLineSpecified = 0
	if parent.Display != DisplayInline {
		cs.VerticalAlign = "baseline"
	}
	return &cs
}

type cascadeEntry struct {
	decl       css.Declaration
	origin     int
	layerOrder int
	scopeDist  int
	a, b, c    int
	order      int
}

func layerPrecedenceRank(layerOrder int, important bool) int {
	if !important {
		if layerOrder == 0 {
			return 1_000_000_000
		}
		return layerOrder
	}
	if layerOrder == 0 {
		return 0
	}
	return 1_000_000_000 - layerOrder
}

func (e cascadeEntry) before(o cascadeEntry) bool {
	if e.origin != o.origin {
		return e.origin < o.origin
	}
	if e.origin > 0 {
		rE := layerPrecedenceRank(e.layerOrder, e.decl.Important)
		rO := layerPrecedenceRank(o.layerOrder, o.decl.Important)
		if rE != rO {
			return rE < rO
		}
	}
	if e.a != o.a {
		return e.a < o.a
	}
	if e.b != o.b {
		return e.b < o.b
	}
	if e.c != o.c {
		return e.c < o.c
	}
	if e.scopeDist != o.scopeDist {
		if e.scopeDist == 0 && o.scopeDist > 0 {
			return true
		}
		if e.scopeDist > 0 && o.scopeDist == 0 {
			return false
		}
		return e.scopeDist > o.scopeDist
	}
	return e.order < o.order
}

func sortCascade(entries []cascadeEntry) {
	if len(entries) < 2 {
		return
	}
	slices.SortStableFunc(entries, func(a, b cascadeEntry) int {
		if a.before(b) {
			return -1
		}
		if b.before(a) {
			return 1
		}
		return 0
	})
}

func capSlice(s []cascadeEntry) int {
	return cap(s)
}
