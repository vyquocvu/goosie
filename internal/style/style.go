package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

type Viewport struct {
	W, H     float32
	DarkMode bool
}

func usedColorScheme(supported string, prefersDark bool) string {
	light, dark := false, false
	for _, token := range strings.Fields(strings.ToLower(supported)) {
		switch token {
		case "light":
			light = true
		case "dark":
			dark = true
		}
	}
	if light && dark {
		if prefersDark {
			return "dark"
		}
		return "light"
	}
	if dark {
		return "dark"
	}
	if light {
		return "light"
	}
	if prefersDark {
		return "dark"
	}
	return "light"
}

func (cs *ComputedStyle) effectiveColorScheme(vp Viewport) string {
	if cs != nil {
		return usedColorScheme(cs.ColorScheme, vp.DarkMode)
	}
	if vp.DarkMode {
		return "dark"
	}
	return "light"
}

func (cs *ComputedStyle) scheme() string {
	if cs != nil && cs.isDark {
		return "dark"
	}
	return "light"
}

func (cs *ComputedStyle) UsedColorScheme() string {
	return cs.scheme()
}

func computeStyle(n *dom.Node, index *ruleIndex, slotted []*indexedSelector, parent *ComputedStyle, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex, result map[dom.NodeID]*ComputedStyle) *ComputedStyle {
	return computeStyleWithContainer(n, index, slotted, parent, vp, fonts, six, result, true, ^uint64(0))
}

func computeStyleWithContainer(n *dom.Node, index *ruleIndex, slotted []*indexedSelector, parent *ComputedStyle, vp Viewport, fonts *CustomFonts, six *css.SiblingIndex, result map[dom.NodeID]*ComputedStyle, hasContainer bool, ancestorMask uint64) *ComputedStyle {
	var normal, important []cascadeEntry
	order := index.declCount
	cands := index.candidates(n)
	matched := cands[:0]
	var startingMatched []*indexedSelector
	ruleDecls, ruleImportant := 0, 0
	for _, cand := range cands {
		if cand.rule.StartingStyle {
			startingMatched = append(startingMatched, cand)
			continue
		}
		if cand.rule.ScopeRoot != "" || cand.rule.ScopeLimit != "" {
			var rootNode *dom.Node
			if cand.rule.ScopeRoot == "" {
				if n.Doc != nil {
					rootNode = &n.Doc.Node
				}
			} else {
				rootSel := css.ParseSelector(cand.rule.ScopeRoot)
				if rootSel.Matches(n) {
					rootNode = n
				} else {
					for cur := n.Parent; cur != nil; cur = cur.Parent {
						if cur.Element() && rootSel.Matches(cur) {
							rootNode = cur
							break
						}
					}
				}
			}
			if rootNode == nil {
				continue
			}
			if cand.rule.ScopeLimit != "" {
				limitSel := css.ParseSelector(cand.rule.ScopeLimit)
				blocked := false
				for cur := n; cur != nil && cur != rootNode; cur = cur.Parent {
					if cur.Element() && limitSel.Matches(cur) {
						blocked = true
						break
					}
				}
				if blocked {
					continue
				}
			}
			rootNode.IsScopeRoot = true
			matchedSel := cand.sel.MatchesIndexed(n, six)
			rootNode.IsScopeRoot = false
			if !matchedSel {
				continue
			}
		} else {
			if !cand.hasPart && (ancestorMask&cand.ancestorMask) != cand.ancestorMask {
				continue
			}
			matchedSelector := cand.sel.MatchesIndexed(n, six)
			if !matchedSelector && cand.hasPart {
				for host := n.Parent; host != nil; host = host.Parent {
					if host.ShadowRoot != nil && isShadowDescendant(host, n) && cand.sel.MatchesPart(host, n) {
						matchedSelector = true
						break
					}
				}
			}
			if !matchedSelector {
				continue
			}
		}
		if cand.rule.ContainerQuery != "" && !matchesContainerQuery(n, cand.rule.ContainerQuery, result, vp) {
			continue
		}
		matched = append(matched, cand)
		for _, d := range cand.rule.Declarations {
			ruleDecls++
			if d.Important {
				ruleImportant++
			}
		}
	}

	var inlineDecls []css.Declaration
	if inline := n.GetAttribute("style"); inline != "" {
		inlineDecls = parseInlineDeclarations(inline)
	}

	hintDecls := presentationalHints(n, vp.W)

	mpcEligible := index != nil && index.mpc != nil && !hasLangAttribute(n) &&
		len(inlineDecls) == 0 && len(hintDecls) == 0 &&
		len(slotted) == 0 && len(startingMatched) == 0 &&
		(!hasContainer || !index.hasContainerQuery) && !index.hasScope &&
		n.ShadowRoot == nil &&
		!(n.Doc != nil && n.Doc.QuirksMode && n.Element() && n.Data == "table")
	mpcSlot := -1
	if mpcEligible {
		var cached *ComputedStyle
		cached, mpcSlot = index.lookupMPC(parent, matched)
		if cached != nil {
			return cached
		}
	}

	cs := index.allocStyle()
	if parent != nil {
		inheritFromParent(cs, parent)
	}
	if lang, ok := elementLangValue(n); ok {
		cs.Lang = primaryLangTag(lang)
	}
	if n.Doc != nil && n.Doc.QuirksMode && n.Element() && n.Data == "table" {
		resetQuirksTableFont(cs)
	}
	cs.inheritedFont = readFontGroup(cs)

	parentFontSize := float32(16)
	if parent != nil {
		parentFontSize = parent.FontSize
	}

	if cap := ruleDecls - ruleImportant + len(inlineDecls) + len(hintDecls); cap > 0 {
		normal = index.normalScratch[:0]
		if cap > capSlice(normal) {
			normal = make([]cascadeEntry, 0, cap)
		}
	}
	if cap := ruleImportant + len(inlineDecls); cap > 0 {
		important = index.importantScratch[:0]
		if cap > capSlice(important) {
			important = make([]cascadeEntry, 0, cap)
		}
	}

	var cqW, cqH float32
	if hasContainer {
		cqW, cqH = findNearestContainerDimensions(n, result, vp)
	} else {
		cqW, cqH = vp.W, vp.H
		if cqW <= 0 {
			cqW = 1440
		}
		if cqH <= 0 {
			cqH = 900
		}
	}
	for _, cand := range matched {
		dist := computeScopeDist(n, cand.rule.ScopeRoot)
		for _, d := range cand.rule.Declarations {
			d = inContainerUnits(inViewport(d, vp), cqW, cqH)
			e := cascadeEntry{decl: d, origin: cand.origin, layerOrder: cand.layerOrder, scopeDist: dist, a: cand.a, b: cand.b, c: cand.c, order: cand.rank}
			if d.Important {
				important = append(important, e)
			} else {
				normal = append(normal, e)
			}
		}
	}

	for i, cand := range slotted {
		if !cand.sel.MatchesSlotted(n, six) {
			continue
		}
		if cand.rule.ContainerQuery != "" && !matchesContainerQuery(n, cand.rule.ContainerQuery, result, vp) {
			continue
		}
		dist := computeScopeDist(n, cand.rule.ScopeRoot)
		for _, d := range cand.rule.Declarations {
			d = inContainerUnits(inViewport(d, vp), cqW, cqH)
			e := cascadeEntry{decl: d, origin: cand.origin, layerOrder: cand.layerOrder, scopeDist: dist, a: cand.a, b: cand.b, c: cand.c, order: index.declCount + i}
			if d.Important {
				important = append(important, e)
			} else {
				normal = append(normal, e)
			}
		}
	}

	for _, d := range inlineDecls {
		d = inContainerUnits(inViewport(d, vp), cqW, cqH)
		e := cascadeEntry{decl: d, origin: 2, a: 1, b: 1, c: 1, order: order}
		order++
		if d.Important {
			important = append(important, e)
		} else {
			normal = append(normal, e)
		}
	}

	for _, d := range hintDecls {
		normal = append(normal, cascadeEntry{decl: d, origin: 1, a: 0, b: 0, c: 0, order: -1})
	}

	sortCascade(normal)
	sortCascade(important)
	cs.Custom = resolveCustom(parent, normal, important, index.properties)
	cs.ColorScheme = resolveColorScheme(parent, normal, important)
	cs.isDark = usedColorScheme(cs.ColorScheme, vp.DarkMode) == "dark"
	vars := expanderFor(cs.Custom, normal, important, index.properties)
	if winner, ok := winningDeclValue("writing-mode", normal, important); ok {
		preResolveWritingMode(cs, parent, winner, vars)
	}
	for _, e := range normal {
		applyCascadeEntry(cs, parent, e, parentFontSize, vars, fonts)
	}
	for _, e := range important {
		applyCascadeEntry(cs, parent, e, parentFontSize, vars, fonts)
	}
	if len(startingMatched) > 0 {
		cs.Starting = resolveStartingStyle(startingMatched, vp, fonts, parentFontSize, vars)
	}

	resetSizeSlots(cs)
	resolveCustomFont(cs, fonts)
	cs.resolveFontSizeScale(fonts)
	computedFontSize := cs.FontSize
	if cs.fontSizeScaleSet && cs.fontSizeScale != 1 {
		cs.FontSize = computedFontSize * cs.FontSizeScaleFactor()
	}
	for _, e := range normal {
		if againstOwnFont(e.decl.Property) {
			applyCascadeEntry(cs, parent, e, parentFontSize, vars, fonts)
		}
	}
	for _, e := range important {
		if againstOwnFont(e.decl.Property) {
			applyCascadeEntry(cs, parent, e, parentFontSize, vars, fonts)
		}
	}
	cs.FontSize = computedFontSize
	if normal != nil {
		index.normalScratch = normal[:0]
	}
	if important != nil {
		index.importantScratch = important[:0]
	}

	if n.Doc != nil && n.Doc.QuirksMode && n.Element() && n.Data == "table" && !declaresTextAlign(normal, important) {
		cs.TextAlign = TextAlignStart
	}

	if parent != nil && cs.Position != PositionAbsolute && cs.Position != PositionFixed {
		switch parent.Display {
		case DisplayFlex, DisplayInlineFlex, DisplayGrid, DisplayInlineGrid:
			switch cs.Display {
			case DisplayInline, DisplayInlineBlock:
				cs.Display = DisplayBlock
			case DisplayInlineListItem:
				cs.Display = DisplayListItem
			case DisplayInlineFlex:
				cs.Display = DisplayFlex
			case DisplayInlineGrid:
				cs.Display = DisplayGrid
			}
		}
	}

	if cs.Float != FloatNone {
		switch cs.Display {
		case DisplayInline, DisplayInlineBlock, DisplayInlineFlex:
			cs.Display = DisplayBlock
		case DisplayInlineListItem:
			cs.Display = DisplayListItem
		case DisplayInlineGrid:
			cs.Display = DisplayGrid
		}
	}

	if cs.Position == PositionAbsolute || cs.Position == PositionFixed {
		switch cs.Display {
		case DisplayInline, DisplayInlineBlock, DisplayInlineFlex:
			cs.Display = DisplayBlock
		case DisplayInlineListItem:
			cs.Display = DisplayListItem
		case DisplayInlineGrid:
			cs.Display = DisplayGrid
		case DisplayInlineTable:
			cs.Display = DisplayTable
		}
	}

	if parent != nil && parent.Display == DisplayInline && cs.Display == DisplayInline {
		cs.firstLineSpecified |= parent.firstLineSpecified
	}

	resolveCurrentColor(cs, matched, inlineDecls, hintDecls)
	resolveBorderColors(cs, parent, normal, important, vars)
	resolveShadowColors(cs, parent, normal, important)
	resolveCustomFont(cs, fonts)
	if cs.MathFontSize {
		parentDepth := 0
		if parent != nil && parent.Rare != nil {
			parentDepth = parent.Rare.MathDepth
		}
		depth := 0
		if cs.Rare != nil {
			depth = cs.Rare.MathDepth
		}
		scales, hasScales := fonts.MathScriptScalesFor(cs.CustomFontIdx)
		cs.FontSize = clampFontSize(cs.FontSize * float32(mathScriptLevelScale(depth, scales, hasScales)/mathScriptLevelScale(parentDepth, scales, hasScales)))
	}
	if cs.LineHeightRatio > 0 {
		cs.LineHeight = cs.LineHeightRatio * cs.FontSize
	}
	if cs.LineHeightEm > 0 {
		cs.LineHeight = cs.LineHeightEm * cs.FontSize
	}
	resolveFontPaletteUsed(cs, index)
	if cs.CustomFontIdx != 0 && fonts != nil {
		if ranges := fonts.UnicodeRangeFor(cs.CustomFontIdx); len(ranges) > 0 {
			covered := false
			for _, ch := range n.TextContent() {
				for _, r := range ranges {
					if r.Contains(ch) {
						covered = true
						break
					}
				}
				if covered {
					break
				}
			}
			if !covered && n.TextContent() != "" {
				cs.CustomFontIdx = 0
			}
		}
	}
	if parent == nil {
		cs.rootFontSize = cs.FontSize
	}
	normalizeOverflowAxes(cs)
	if mpcEligible && mpcSlot >= 0 {
		index.storeMPC(mpcSlot, parent, matched, cs)
	}

	return cs
}

func applyProperty(cs *ComputedStyle, prop, value string, parsed css.Value, parentFontSize float32, fonts *CustomFonts) {
	applyPropertySpecified(cs, prop, value, parsed, parentFontSize, fonts, false)
}

func applyPropertySpecified(cs *ComputedStyle, prop, value string, parsed css.Value, parentFontSize float32, fonts *CustomFonts, author bool) {
	if bit := firstLineLonghandMask(prop); bit != 0 {
		if kw, ok := cssWideKeywordValue(parsed); ok {
			if kw == "initial" {
				applyFirstLineInitial(cs, prop)
				if author {
					cs.firstLineSpecified |= bit
				}
			}
			return
		}
	}
	if applyLayoutProperty(cs, prop, value, parsed, parentFontSize, fonts, author) {
		return
	}
	if applyContentSizeProperty(cs, prop, value, parsed, parentFontSize, fonts, author) {
		return
	}
	if applyMarginBorderProperty(cs, prop, value, parsed, parentFontSize, fonts, author) {
		return
	}
	if applyInsetBackgroundProperty(cs, prop, value, parsed, parentFontSize, fonts, author) {
		return
	}
	if applyFontTextProperty(cs, prop, value, parsed, parentFontSize, fonts, author) {
		return
	}
	if applyFlexGridProperty(cs, prop, value, parsed, parentFontSize, fonts, author) {
		return
	}
	if applyEffectsProperty(cs, prop, value, parsed, parentFontSize, fonts, author) {
		return
	}
}
