package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

type PseudoKey struct {
	NodeID dom.NodeID
	Pseudo string
}

func PseudoStyleApplies(pseudo string, cs *ComputedStyle) bool {
	if cs == nil {
		return false
	}
	switch pseudo {
	case "first-line", "placeholder", "selection", "marker", "backdrop":
		return true
	case "first-letter":
		return cs.Content != "" && cs.Content != "none"
	case "before", "after":
		return len(cs.ContentParts) > 0 || (cs.Content != "normal" && cs.Content != "none")
	default:
		return false
	}
}

func storePseudoStyle(result map[PseudoKey]*ComputedStyle, nodeID dom.NodeID, pseudo string, cs *ComputedStyle) {
	if !PseudoStyleApplies(pseudo, cs) {
		return
	}
	if pseudo == "first-line" {
		filterFirstLineProperties(cs)
	}
	result[PseudoKey{NodeID: nodeID, Pseudo: pseudo}] = cs
}

const (
	generatedBefore uint8 = 1 << iota
	generatedAfter
	generatedFirstLetter
	generatedFirstLine
	generatedPlaceholder
	generatedSelection
	generatedMarker
	generatedBackdrop
)

func generatedPseudoBit(pseudo string) uint8 {
	switch pseudo {
	case "before":
		return generatedBefore
	case "after":
		return generatedAfter
	case "first-letter":
		return generatedFirstLetter
	case "first-line":
		return generatedFirstLine
	case "placeholder":
		return generatedPlaceholder
	case "selection":
		return generatedSelection
	case "marker":
		return generatedMarker
	case "backdrop":
		return generatedBackdrop
	default:
		return 0
	}
}

func selectorPseudoMask(sel css.Selector) uint8 {
	var mask uint8
	for _, part := range sel.Parts {
		for _, cond := range part.Conditions {
			if cond.Type != css.CondPseudoElement {
				continue
			}
			mask |= generatedPseudoBit(cond.Value)
		}
	}
	return mask
}

func generatedPseudoMask(candidates []*indexedSelector) uint8 {
	var mask uint8
	for _, entry := range candidates {
		mask |= entry.pseudoMask
	}
	return mask
}

func resolveGeneratedPseudoStyles(n *dom.Node, candidates []*indexedSelector, mask uint8, parent *ComputedStyle, fonts *CustomFonts, six *css.SiblingIndex, result map[PseudoKey]*ComputedStyle) {
	resolveGeneratedPseudoStylesMasked(n, candidates, mask, parent, fonts, six, result, ^uint64(0))
}

func resolveGeneratedPseudoStylesMasked(n *dom.Node, candidates []*indexedSelector, mask uint8, parent *ComputedStyle, fonts *CustomFonts, six *css.SiblingIndex, result map[PseudoKey]*ComputedStyle, ancestorMask uint64) {
	if mask == 0 {
		return
	}
	names := [...]string{"before", "after", "first-letter", "first-line", "placeholder", "selection", "marker", "backdrop"}
	for i, pseudo := range names {
		bit := uint8(1 << i)
		if mask&bit == 0 {
			continue
		}
		requireContent := pseudo == "before" || pseudo == "after"
		cs := computePseudoStyleInternal(n, pseudo, bit, candidates, parent, fonts, six, ancestorMask, requireContent)
		if cs != nil {
			storePseudoStyle(result, n.ID, pseudo, cs)
		}
	}
}

func ResolvePseudoElements(doc *dom.Document, sheets []*css.Stylesheet, elementStyles map[dom.NodeID]*ComputedStyle, fonts *CustomFonts) map[PseudoKey]*ComputedStyle {
	return NewResolver(sheets).ResolvePseudoElements(doc, elementStyles, fonts)
}

func resolvePseudoElements(doc *dom.Document, index *ruleIndex, elementStyles map[dom.NodeID]*ComputedStyle, fonts *CustomFonts) map[PseudoKey]*ComputedStyle {
	result := make(map[PseudoKey]*ComputedStyle)
	if index == nil || index.pseudoMask == 0 {
		return result
	}
	six := css.NewSiblingIndex()

	var walk func(n *dom.Node, ancestorMask uint64)
	walk = func(n *dom.Node, ancestorMask uint64) {
		if n == nil {
			return
		}
		childMask := ancestorMask
		if n.Element() {
			parentStyle := elementStyles[n.ID]
			if parentStyle == nil {
				parentStyle = findParentStyle(n, elementStyles)
			}
			if parentStyle != nil {
				candidates := index.candidates(n)
				resolveGeneratedPseudoStylesMasked(n, candidates, generatedPseudoMask(candidates), parentStyle, fonts, six, result, ancestorMask)
			}
			childMask |= nodeBloomMask(n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, childMask)
		}
	}

	for c := doc.Node.FirstChild; c != nil; c = c.NextSibling {
		walk(c, 0)
	}
	return result
}

func reResolvePseudoSubtree(roots []*dom.Node, index *ruleIndex, elementStyles map[dom.NodeID]*ComputedStyle, fonts *CustomFonts, affected map[dom.NodeID]struct{}, result map[PseudoKey]*ComputedStyle) {
	if result == nil {
		return
	}
	for key := range result {
		if _, ok := affected[key.NodeID]; ok {
			delete(result, key)
		}
	}
	six := css.NewSiblingIndex()
	var walk func(*dom.Node, uint64)
	walk = func(n *dom.Node, ancestorMask uint64) {
		if n == nil {
			return
		}
		childMask := ancestorMask
		if n.Element() {
			parentStyle := elementStyles[n.ID]
			if parentStyle == nil {
				parentStyle = findParentStyle(n, elementStyles)
			}
			if parentStyle != nil {
				candidates := index.candidates(n)
				resolveGeneratedPseudoStylesMasked(n, candidates, generatedPseudoMask(candidates), parentStyle, fonts, six, result, ancestorMask)
			}
			childMask |= nodeBloomMask(n)
		}
		if n.ShadowRoot != nil {
			for c := n.ShadowRoot.FirstChild; c != nil; c = c.NextSibling {
				walk(c, ^uint64(0))
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, childMask)
		}
	}
	for _, root := range roots {
		walk(root, ancestorBloomMask(root))
	}
}

func firstLetterExcludedProperty(prop string) bool {
	switch prop {
	case "order", "gap", "row-gap", "column-gap", "flex", "flex-grow", "flex-shrink", "flex-basis",
		"flex-direction", "flex-wrap", "flex-flow", "align-content", "align-items", "align-self",
		"justify-content", "justify-items", "justify-self", "place-content", "place-items", "place-self":
		return true
	}
	return strings.HasPrefix(prop, "grid-")
}

func entryValues(entries []cascadeEntry) []string {
	values := make([]string, 0, len(entries))
	for _, entry := range entries {
		values = append(values, entry.decl.Value)
	}
	return values
}

func computePseudoStyle(n *dom.Node, pseudo string, bit uint8, candidates []*indexedSelector, parent *ComputedStyle, fonts *CustomFonts, six *css.SiblingIndex) *ComputedStyle {
	return computePseudoStyleInternal(n, pseudo, bit, candidates, parent, fonts, six, ^uint64(0), false)
}

func computePseudoStyleInternal(n *dom.Node, pseudo string, bit uint8, candidates []*indexedSelector, parent *ComputedStyle, fonts *CustomFonts, six *css.SiblingIndex, ancestorMask uint64, requireContent bool) *ComputedStyle {
	var entries []cascadeEntry
	hasContent := !requireContent
	for _, entry := range candidates {
		if bit != 0 && entry.pseudoMask&bit == 0 {
			continue
		}
		if !entry.hasPart && (ancestorMask&entry.ancestorMask) != entry.ancestorMask {
			continue
		}
		if !entry.sel.MatchesPseudoElementIndexed(n, pseudo, six) {
			continue
		}
		dist := computeScopeDist(n, entry.rule.ScopeRoot)
		for _, decl := range entry.rule.Declarations {
			if !hasContent && decl.Property == "content" {
				hasContent = true
			}
			entries = append(entries, cascadeEntry{decl: decl, origin: entry.origin, layerOrder: entry.layerOrder, scopeDist: dist, a: entry.a, b: entry.b, c: entry.c, order: entry.rank})
		}
	}

	if len(entries) == 0 || !hasContent {
		return nil
	}

	sortCascade(entries)

	cs := DefaultStyle()
	inheritFromParent(&cs, parent)
	cs.inheritedFont = readFontGroup(&cs)
	if len(parent.Custom) > 0 {
		hasCustom := false
		for _, e := range entries {
			if strings.HasPrefix(e.decl.Property, "--") {
				hasCustom = true
				break
			}
		}
		if hasCustom {
			cs.Custom = make(map[string]string, len(parent.Custom))
			for name, value := range parent.Custom {
				cs.Custom[name] = value
			}
		} else {
			cs.Custom = parent.Custom
		}
	}

	if pseudo == "placeholder" {
		cs.Color = css.Color{R: 117, G: 117, B: 117, A: 255}
	}

	var vars *varExpander
	for _, e := range entries {
		if hasSubstitution(e.decl.Value) {
			vars = newVarExpander(cs.Custom, nil)
			break
		}
	}
	if winner, ok := lastCascadeValue(entries, "writing-mode"); ok {
		preResolveWritingMode(&cs, parent, winner, vars)
	}
	for _, e := range entries {
		decl := e.decl
		if pseudo == "first-letter" && firstLetterExcludedProperty(decl.Property) {
			continue
		}
		value := decl.Value
		parsed := decl.Parsed
		if vars != nil && hasSubstitution(value) {
			vars.failed = false
			value = vars.expand(value)
			if vars.failed || strings.TrimSpace(value) == "" {
				continue
			}
			parsed = css.ParseValue(value)
		}
		if keyword, ok := cssWideKeywordValue(parsed); ok && !specialWideHandling(decl.Property) && firstLineLonghandMask(decl.Property) == 0 {
			applyWideKeyword(&cs, parent, decl.Property, keyword)
			continue
		}
		applyPropertySpecified(&cs, decl.Property, value, parsed, parent.FontSize, fonts, e.origin > 0)
		if pseudo == "placeholder" && strings.EqualFold(strings.TrimSpace(decl.Property), "color") &&
			(strings.EqualFold(strings.TrimSpace(decl.Value), "inherit") || strings.EqualFold(strings.TrimSpace(decl.Value), "unset")) {
			cs.Color = parent.Color
		}
	}
	resetSizeSlots(&cs)
	for _, e := range entries {
		decl := e.decl
		if !isSizeProperty(decl.Property) {
			continue
		}
		if pseudo == "first-letter" && firstLetterExcludedProperty(decl.Property) {
			continue
		}
		value := decl.Value
		parsed := decl.Parsed
		if vars != nil && hasSubstitution(value) {
			vars.failed = false
			value = vars.expand(value)
			if vars.failed || strings.TrimSpace(value) == "" {
				continue
			}
			parsed = css.ParseValue(value)
		}
		if keyword, ok := cssWideKeywordValue(parsed); ok && !specialWideHandling(decl.Property) && firstLineLonghandMask(decl.Property) == 0 {
			applyWideKeyword(&cs, parent, decl.Property, keyword)
			continue
		}
		applyPropertySpecified(&cs, decl.Property, value, parsed, parent.FontSize, fonts, e.origin > 0)
	}
	if pseudo == "backdrop" {
		hasDisplay, hasPosition := false, false
		for _, e := range entries {
			switch strings.ToLower(e.decl.Property) {
			case "display":
				hasDisplay = true
			case "position":
				hasPosition = true
			}
		}
		if !hasDisplay {
			cs.Display = DisplayBlock
		}
		if !hasPosition {
			cs.Position = PositionFixed
		}
		if !cs.HasTop {
			cs.HasTop, cs.Top = true, 0
		}
		if !cs.HasRight {
			cs.HasRight, cs.Right = true, 0
		}
		if !cs.HasBottom {
			cs.HasBottom, cs.Bottom = true, 0
		}
		if !cs.HasLeft {
			cs.HasLeft, cs.Left = true, 0
		}
	}
	resolveBorderColors(&cs, parent, entries, nil, nil)
	resolveCustomFont(&cs, fonts)
	if cs.LineHeightRatio > 0 {
		cs.LineHeight = cs.LineHeightRatio * cs.FontSize
	}
	if cs.LineHeightEm > 0 {
		cs.LineHeight = cs.LineHeightEm * cs.FontSize
	}

	return &cs
}

var pseudoInitialDisplays = map[string]Display{
	"marker":          DisplayInlineBlock,
	"backdrop":        DisplayBlock,
	"cue":             DisplayBlock,
	"view-transition": DisplayBlock,
}

var pseudoReadUnresolved = map[string]bool{
	"part":    true,
	"slotted": true,
}

func (r *Resolver) PseudoStyleForRead(n *dom.Node, pseudo string, elementStyles map[dom.NodeID]*ComputedStyle, fonts *CustomFonts) (*ComputedStyle, bool) {
	if r == nil || r.index == nil || n == nil || !n.Element() || pseudoReadUnresolved[pseudo] {
		return nil, false
	}
	parent := elementStyles[n.ID]
	if parent == nil {
		parent = findParentStyle(n, elementStyles)
	}
	if parent == nil {
		return nil, false
	}
	candidates := r.index.candidates(n)
	if slotted := slottedRulesFor(n); len(slotted) > 0 {
		combined := make([]*indexedSelector, 0, len(candidates)+len(slotted))
		combined = append(combined, candidates...)
		combined = append(combined, slotted...)
		candidates = combined
	}
	cs := computePseudoStyle(n, pseudo, generatedPseudoBit(pseudo), candidates, parent, fonts, css.NewSiblingIndex())
	if cs == nil {
		defaulted := DefaultStyle()
		inheritFromParent(&defaulted, parent)
		if pseudo == "placeholder" && css.IsPlaceholderShown(n) {
			defaulted.Color = css.Color{R: 117, G: 117, B: 117, A: 255}
		}
		cs = &defaulted
	} else if pseudo == "first-line" {
		filterFirstLineProperties(cs)
	}
	if cs.Display == DisplayInline {
		if initial, ok := pseudoInitialDisplays[pseudo]; ok {
			cs.Display = initial
		}
	}
	return cs, true
}

func PseudoContentValue(pseudo string, cs *ComputedStyle, attr func(string) (string, bool), resolveURL func(string) string) string {
	if cs == nil {
		return ""
	}
	if pseudo == "first-line" || pseudo == "first-letter" {
		return "normal"
	}
	if text, ok := readContentValue(cs.ContentRaw, attr, resolveURL); ok {
		if text == "normal" && (pseudo == "before" || pseudo == "after") {
			return "none"
		}
		return text
	}
	if len(cs.ContentParts) > 0 {
		return ""
	}
	switch cs.Content {
	case "":
		if cs.ContentIsString {
			return `""`
		}
		return ""
	case "normal":
		if pseudo == "before" || pseudo == "after" {
			return "none"
		}
		return "normal"
	}
	if cs.ContentIsString {
		return `"` + cs.Content + `"`
	}
	return cs.Content
}
