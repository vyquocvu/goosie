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
	fontPalettes         []css.FontPaletteValuesRule
	selectors            []css.Selector
	candScratch          []*indexedSelector
	normalScratch        []cascadeEntry
	importantScratch     []cascadeEntry
	pseudoMask           uint8
	hasHas               bool
	hasHasNonSubject     bool
	hasSiblingCombinator bool
	hasScope             bool
	hasContainerQuery    bool
	useStyleSlab         bool
	styleSlab            []ComputedStyle
	styleSlabIdx         int

	mpc    *[mpcSize]mpcEntry
	mpcGen uint32
}

const (
	mpcSize     = 4096
	mpcMaxRules = 24
)

type mpcEntry struct {
	gen      uint32
	parent   *ComputedStyle
	cs       *ComputedStyle
	nMatched uint8
	slots    [mpcMaxRules]int32
}

func (ix *ruleIndex) resetMPC() {
	if ix == nil {
		return
	}
	if ix.mpc == nil {
		ix.mpc = new([mpcSize]mpcEntry)
	}
	ix.mpcGen++
	if ix.mpcGen == 0 {
		clear(ix.mpc[:])
		ix.mpcGen = 1
	}
}

func mpcBucket(parent *ComputedStyle, matched []*indexedSelector) int {
	var h uint32 = 2166136261
	if parent != nil {
		h ^= uint32(parent.Display)
		h *= 16777619
		h ^= uint32(parent.FontSize * 16)
		h *= 16777619
		h ^= uint32(parent.Color.R)<<24 | uint32(parent.Color.G)<<16 | uint32(parent.Color.B)<<8 | uint32(parent.Color.A)
		h *= 16777619
		h ^= uint32(parent.FontWeight)
		h *= 16777619
	}
	h ^= uint32(len(matched))
	h *= 16777619
	for _, s := range matched {
		h ^= uint32(s.slot)
		h *= 16777619
	}
	return int(h & (mpcSize - 1))
}

func (ix *ruleIndex) lookupMPC(parent *ComputedStyle, matched []*indexedSelector) (*ComputedStyle, int) {
	if ix == nil || ix.mpc == nil || len(matched) > mpcMaxRules {
		return nil, -1
	}
	b := mpcBucket(parent, matched)
	// 2-way probe (b and b^1) to minimize collisions.
	for step := 0; step < 2; step++ {
		idx := b ^ step
		e := &ix.mpc[idx]
		if e.gen != ix.mpcGen || e.parent != parent || int(e.nMatched) != len(matched) {
			continue
		}
		same := true
		for i, s := range matched {
			if e.slots[i] != int32(s.slot) {
				same = false
				break
			}
		}
		if same {
			return e.cs, idx
		}
	}
	if ix.mpc[b].gen != ix.mpcGen {
		return nil, b
	}
	if ix.mpc[b^1].gen != ix.mpcGen {
		return nil, b ^ 1
	}
	return nil, b
}

func (ix *ruleIndex) storeMPC(idx int, parent *ComputedStyle, matched []*indexedSelector, cs *ComputedStyle) {
	if ix == nil || ix.mpc == nil || idx < 0 || len(matched) > mpcMaxRules {
		return
	}
	e := &ix.mpc[idx]
	e.gen = ix.mpcGen
	e.parent = parent
	e.cs = cs
	e.nMatched = uint8(len(matched))
	for i, s := range matched {
		e.slots[i] = int32(s.slot)
	}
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
		hasHasNonSubject:     ix.hasHasNonSubject,
		hasSiblingCombinator: ix.hasSiblingCombinator,
		hasScope:             ix.hasScope,
		hasContainerQuery:    ix.hasContainerQuery,
		useStyleSlab:         true,
		mpc:                  new([mpcSize]mpcEntry),
		mpcGen:               1,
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
	rule         *css.Rule
	sel          css.Selector
	origin       int
	layerOrder   int
	a, b, c      int
	rank         int
	slot         int
	ancestorMask uint64
	pseudoMask   uint8
	hasPart      bool
	hasHas       bool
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
		ix.fontPalettes = append(ix.fontPalettes, sheet.FontPalettes...)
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
			if rule.ContainerQuery != "" {
				ix.hasContainerQuery = true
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
					rank:         ix.declCount,
					slot:         slot,
					ancestorMask: selectorAncestorMask(sel),
					pseudoMask:   selectorPseudoMask(sel),
					hasPart:      selectorHasPart(sel),
					hasHas:       selectorHasHas(sel),
				}
				if e.hasHas {
					ix.hasHas = true
					if !ix.hasHasNonSubject && selectorHasHasNonSubject(sel) {
						ix.hasHasNonSubject = true
					}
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

func selectorHasHasNonSubject(sel css.Selector) bool {
	for i := 0; i+1 < len(sel.Parts); i++ {
		for _, cond := range sel.Parts[i].Conditions {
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

func bloomBits(kind byte, s string) uint64 {
	var h uint64 = 14695981039346656037
	h ^= uint64(kind)
	h *= 1099511628211
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		h ^= uint64(c)
		h *= 1099511628211
	}
	b1 := h & 63
	b2 := (h >> 6) & 63
	return (uint64(1) << b1) | (uint64(1) << b2)
}

func nodeBloomMask(n *dom.Node) uint64 {
	if n == nil || !n.Element() {
		return 0
	}
	m := bloomBits('t', n.Data)
	if idx := strings.LastIndexByte(n.Data, ':'); idx >= 0 {
		m |= bloomBits('t', n.Data[idx+1:])
	}
	if len(n.Attr) > 0 {
		for _, cls := range n.ClassList() {
			if cls != "" {
				m |= bloomBits('c', cls)
			}
		}
		if id := n.GetAttribute("id"); id != "" {
			m |= bloomBits('i', id)
		}
	}
	return m
}

func ancestorBloomMask(n *dom.Node) uint64 {
	var m uint64
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Element() {
			m |= nodeBloomMask(p)
		}
	}
	return m
}

func selectorAncestorMask(sel css.Selector) uint64 {
	if len(sel.Parts) < 2 {
		return 0
	}
	var mask uint64
	added := 0
	for i := len(sel.Parts) - 1; i >= 1; i-- {
		comb := sel.Parts[i].Combinator
		if comb != ' ' && comb != '>' {
			break
		}
		part := sel.Parts[i-1]
		for _, cond := range part.Conditions {
			switch cond.Type {
			case css.CondType:
				if cond.Namespace == "" && cond.Value != "" && !strings.ContainsRune(cond.Value, ':') {
					mask |= bloomBits('t', cond.Value)
					added++
				}
			case css.CondClass:
				if !cond.ClassPrefix && cond.Value != "" {
					mask |= bloomBits('c', cond.Value)
					added++
				}
			case css.CondID:
				if cond.Value != "" {
					mask |= bloomBits('i', cond.Value)
					added++
				}
			}
			if added >= 6 {
				return mask
			}
		}
	}
	return mask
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
