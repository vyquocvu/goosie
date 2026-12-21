package style

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

type ruleIndex struct {
	byID                 map[string][]*indexedSelector
	byClass              map[string][]*indexedSelector
	byTag                map[string][]*indexedSelector
	unkeyed              []*indexedSelector
	part                 []*indexedSelector
	slotted              []*indexedSelector
	declCount            int
	selectorCount        int
	stamp                int
	seenStamp            []int
	properties           map[string]dom.PropertyDefinition
	selectors            []css.Selector
	candScratch          []*indexedSelector
	normalScratch        []cascadeEntry
	importantScratch     []cascadeEntry
	pseudoMask           uint8
	hasHas               bool
	hasSiblingCombinator bool
	hasScope             bool
	useStyleSlab         bool
	styleSlab            []ComputedStyle
	styleSlabIdx         int
}

func (ix *ruleIndex) workerClone() *ruleIndex {
	return &ruleIndex{
		byID:                 ix.byID,
		byClass:              ix.byClass,
		byTag:                ix.byTag,
		unkeyed:              ix.unkeyed,
		part:                 ix.part,
		slotted:              ix.slotted,
		declCount:            ix.declCount,
		selectorCount:        ix.selectorCount,
		seenStamp:            make([]int, ix.selectorCount),
		properties:           ix.properties,
		selectors:            ix.selectors,
		pseudoMask:           ix.pseudoMask,
		hasHas:               ix.hasHas,
		hasSiblingCombinator: ix.hasSiblingCombinator,
		hasScope:             ix.hasScope,
		useStyleSlab:         true,
	}
}

func (ix *ruleIndex) allocStyle() *ComputedStyle {
	if ix != nil && ix.useStyleSlab {
		if ix.styleSlabIdx >= len(ix.styleSlab) {
			ix.styleSlab = make([]ComputedStyle, 64)
			ix.styleSlabIdx = 0
		}
		cs := &ix.styleSlab[ix.styleSlabIdx]
		ix.styleSlabIdx++
		*cs = DefaultStyle()
		return cs
	}
	cs := DefaultStyle()
	return &cs
}

type indexedSelector struct {
	rule       *css.Rule
	sel        css.Selector
	origin     int
	layerOrder int
	a, b, c    int
	rank       int
	slot       int
	pseudoMask uint8
	hasPart    bool
	hasHas     bool
}

func buildRuleIndex(sheets []*css.Stylesheet) *ruleIndex {
	ix := &ruleIndex{
		byID:       make(map[string][]*indexedSelector),
		byClass:    make(map[string][]*indexedSelector),
		byTag:      make(map[string][]*indexedSelector),
		properties: make(map[string]dom.PropertyDefinition),
	}

	for _, sheet := range sheets {
		for _, prop := range sheet.Properties {
			ix.properties[prop.Name] = prop
		}
	}

	layerSeq := 0
	layerMap := make(map[string]int)

	for _, sheet := range sheets {
		for _, name := range sheet.Layers {
			if _, ok := layerMap[name]; !ok {
				layerSeq++
				layerMap[name] = layerSeq
			}
		}
	}

	for _, sheet := range sheets {
		origin := 1
		if sheet == uaSheet {
			origin = 0
		}
		for i := range sheet.Rules {
			rule := &sheet.Rules[i]
			if !validWebKitRuleSelectors(rule) {
				continue
			}
			layerOrder := 0
			if rule.Layer != "" {
				if order, ok := layerMap[rule.Layer]; ok {
					layerOrder = order
				} else {
					layerSeq++
					layerMap[rule.Layer] = layerSeq
					layerOrder = layerSeq
				}
			}
			if rule.ScopeRoot != "" || rule.ScopeLimit != "" {
				ix.hasScope = true
			}
			for _, sel := range rule.Selectors {
				ix.selectors = append(ix.selectors, sel)
				a, b, c := sel.Specificity()
				slot := ix.selectorCount
				ix.selectorCount++
				e := &indexedSelector{
					rule:       rule,
					sel:        sel,
					origin:     origin,
					layerOrder: layerOrder,
					a:          a, b: b, c: c,
					rank:       ix.declCount,
					slot:       slot,
					pseudoMask: selectorPseudoMask(sel),
					hasPart:    selectorHasPart(sel),
					hasHas:     selectorHasHas(sel),
				}
				if e.hasHas {
					ix.hasHas = true
				}
				if !ix.hasSiblingCombinator && selectorHasSiblingCombinator(sel) {
					ix.hasSiblingCombinator = true
				}
				ix.pseudoMask |= e.pseudoMask
				ix.declCount += len(rule.Declarations)
				ix.insert(e)
				if selectorHasPart(e.sel) {
					ix.part = append(ix.part, e)
				}
				if selectorHasSlotted(e.sel) {
					ix.slotted = append(ix.slotted, e)
				}
			}
		}
	}
	return ix
}

func validWebKitRuleSelectors(rule *css.Rule) bool {
	for _, raw := range rule.SelectorStrs {
		if !strings.Contains(strings.ToLower(raw), "::-webkit") {
			continue
		}
		if _, err := css.ParseSelectorList(raw); err != nil {
			return false
		}
	}
	return true
}

func selectorHasSiblingCombinator(sel css.Selector) bool {
	for _, part := range sel.Parts {
		if part.Combinator == '+' || part.Combinator == '~' {
			return true
		}
		for _, cond := range part.Conditions {
			if cond.Type == css.CondPseudoClass && cond.Pseudo != "" && strings.ContainsAny(cond.Pseudo, "+~") {
				return true
			}
		}
	}
	return false
}

func selectorHasHas(sel css.Selector) bool {
	for _, part := range sel.Parts {
		for _, cond := range part.Conditions {
			if cond.Type == css.CondPseudoClass && cond.Value == "has" {
				return true
			}
		}
	}
	return false
}

func selectorHasPart(sel css.Selector) bool {
	for _, part := range sel.Parts {
		for _, cond := range part.Conditions {
			if cond.Type == css.CondPseudoElement && cond.Value == "part" {
				return true
			}
		}
	}
	return false
}

func selectorHasSlotted(sel css.Selector) bool {
	for _, part := range sel.Parts {
		for _, cond := range part.Conditions {
			if cond.Type == css.CondPseudoElement && cond.Value == "slotted" {
				return true
			}
		}
	}
	return false
}

func (ix *ruleIndex) insert(e *indexedSelector) {
	part := e.sel.Parts
	if len(part) == 0 {
		ix.unkeyed = append(ix.unkeyed, e)
		return
	}
	var (
		id      string
		classes []string
		tag     string
	)
	for _, cond := range part[len(part)-1].Conditions {
		switch cond.Type {
		case css.CondID:
			id = cond.Value
		case css.CondClass:
			classes = append(classes, cond.Value)
		case css.CondType:
			tag = cond.Value
		}
	}
	switch {
	case id != "":
		ix.byID[id] = append(ix.byID[id], e)
		if lower := strings.ToLower(id); lower != id {
			ix.byID[lower] = append(ix.byID[lower], e)
		}
	case len(classes) > 0:
		for _, cls := range classes {
			ix.byClass[cls] = append(ix.byClass[cls], e)
			if lower := strings.ToLower(cls); lower != cls {
				ix.byClass[lower] = append(ix.byClass[lower], e)
			}
		}
	case tag != "":
		ix.byTag[tag] = append(ix.byTag[tag], e)
	default:
		ix.unkeyed = append(ix.unkeyed, e)
	}
}

func (ix *ruleIndex) candidates(n *dom.Node) []*indexedSelector {
	if len(ix.seenStamp) < ix.selectorCount {
		ix.seenStamp = make([]int, ix.selectorCount)
	}
	ix.stamp++
	stamp := ix.stamp
	seen := ix.seenStamp
	out := ix.candScratch[:0]
	collect := func(list []*indexedSelector) {
		for _, e := range list {
			if seen[e.slot] == stamp {
				continue
			}
			seen[e.slot] = stamp
			out = append(out, e)
		}
	}
	if id := n.GetAttribute("id"); id != "" {
		collect(ix.byID[id])
		if n.Doc != nil && n.Doc.QuirksMode {
			collect(ix.byID[strings.ToLower(id)])
		}
	}
	for _, cls := range n.ClassList() {
		collect(ix.byClass[cls])
		if n.Doc != nil && n.Doc.QuirksMode {
			collect(ix.byClass[strings.ToLower(cls)])
		}
	}
	collect(ix.byTag[n.Data])
	collect(ix.unkeyed)
	collect(ix.part)

	ix.candScratch = out
	return out
}

func (ix *ruleIndex) loadDocumentProperties(doc *dom.Document) {
	if doc == nil {
		return
	}
	if reg := doc.RegisteredProperties(); len(reg) > 0 {
		if ix.properties == nil {
			ix.properties = make(map[string]dom.PropertyDefinition, len(reg))
		}
		for k, v := range reg {
			ix.properties[k] = v
		}
	}
}
