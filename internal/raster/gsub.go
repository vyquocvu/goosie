package raster

import (
	"encoding/binary"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/vyquocvu/goosie/internal/frame"
)

type gsubData struct {
	lookups  []gsubLookup
	features map[string][]int
}

type gsubLookup struct {
	typ  uint16
	subs []gsubSub
}

type gsubSub struct {
	single map[uint16]uint16
	rules  []ctxRule
}

type glyphMatcher struct {
	set      map[uint16]bool
	classDef map[uint16]uint16
	useClass bool
	class    uint16
}

func (m glyphMatcher) match(gid uint16) bool {
	if m.useClass {
		return m.classDef[gid] == m.class
	}
	return m.set[gid]
}

type substRecord struct {
	seq    int
	lookup int
}

type ctxRule struct {
	backtrack []glyphMatcher
	input     []glyphMatcher
	lookahead []glyphMatcher
	records   []substRecord
}

func (r ctxRule) matches(gids []uint16, i int) bool {
	for j, m := range r.input {
		pos := i + j
		if pos < 0 || pos >= len(gids) || !m.match(gids[pos]) {
			return false
		}
	}
	for k, m := range r.backtrack {
		pos := i - 1 - k
		if pos < 0 || pos >= len(gids) || !m.match(gids[pos]) {
			return false
		}
	}
	base := i + len(r.input)
	for k, m := range r.lookahead {
		pos := base + k
		if pos < 0 || pos >= len(gids) || !m.match(gids[pos]) {
			return false
		}
	}
	return true
}

func matcherSet(glyphs []uint16) glyphMatcher {
	set := make(map[uint16]bool, len(glyphs))
	for _, g := range glyphs {
		set[g] = true
	}
	return glyphMatcher{set: set}
}

func matcherClass(def map[uint16]uint16, class uint16) glyphMatcher {
	return glyphMatcher{classDef: def, useClass: true, class: class}
}

func coverageSet(data []byte, off int) map[uint16]bool {
	set := map[uint16]bool{}
	for _, g := range parseCoverage(data, off) {
		set[g] = true
	}
	return set
}

func parseSubstRecords(data []byte, off int, count int) []substRecord {
	if count < 0 || count > 64 {
		return nil
	}
	records := make([]substRecord, 0, count)
	for i := 0; i < count; i++ {
		p := off + i*4
		if p+4 > len(data) {
			break
		}
		records = append(records, substRecord{seq: int(sfntU16(data, p)), lookup: int(sfntU16(data, p+2))})
	}
	return records
}

func parseSingleSubst(data []byte, off int) gsubSub {
	sub := gsubSub{single: map[uint16]uint16{}}
	if off < 0 || off+6 > len(data) {
		return sub
	}
	coverage := parseCoverage(data, off+int(sfntU16(data, off+2)))
	switch sfntU16(data, off) {
	case 1:
		delta := int32(sfntI16(data, off+4))
		for _, g := range coverage {
			sub.single[g] = uint16(int32(g) + delta)
		}
	case 2:
		count := int(sfntU16(data, off+4))
		for i := 0; i < count && i < len(coverage); i++ {
			sub.single[coverage[i]] = sfntU16(data, off+6+i*2)
		}
	}
	return sub
}

func parseContextRuleSet1(data []byte, setOff int, first glyphMatcher, inputGlyphs []uint16, records []substRecord) ctxRule {
	rule := ctxRule{input: []glyphMatcher{first}, records: records}
	for _, g := range inputGlyphs {
		rule.input = append(rule.input, matcherSet([]uint16{g}))
	}
	return rule
}

func parseGSUBContextSubtable(data []byte, off int, typ uint16) gsubSub {
	sub := gsubSub{}
	if off < 0 || off+6 > len(data) {
		return sub
	}
	format := sfntU16(data, off)
	switch format {
	case 1:
		coverage := parseCoverage(data, off+int(sfntU16(data, off+2)))
		backCount := 0
		setCountOff := off + 4
		if typ == 6 {
			setCountOff = off + 4
			_ = backCount
		}
		count := int(sfntU16(data, setCountOff))
		if count > 4096 {
			return sub
		}
		for s := 0; s < count && s < len(coverage); s++ {
			setOff := off + int(sfntU16(data, setCountOff+2+s*2))
			if setOff < 0 || setOff+2 > len(data) {
				continue
			}
			ruleCount := int(sfntU16(data, setOff))
			if ruleCount > 4096 {
				continue
			}
			for r := 0; r < ruleCount; r++ {
				ruleOff := setOff + int(sfntU16(data, setOff+2+r*2))
				if ruleOff < 0 || ruleOff+4 > len(data) {
					continue
				}
				sub.rules = append(sub.rules, parseContextFormat1(data, ruleOff, typ, matcherSet([]uint16{coverage[s]}), s))
			}
		}
	case 2:
		sub.rules = parseContextFormat2(data, off, typ)
	case 3:
		sub.rules = parseContextFormat3(data, off, typ)
	}
	return sub
}

func parseContextFormat1(data []byte, ruleOff int, typ uint16, first glyphMatcher, setIdx int) ctxRule {
	_ = setIdx
	if typ == 5 {
		glyphCount := int(sfntU16(data, ruleOff))
		substCount := int(sfntU16(data, ruleOff+2))
		if glyphCount <= 0 || glyphCount > 64 {
			return ctxRule{}
		}
		p := ruleOff + 4
		rule := ctxRule{input: []glyphMatcher{first}}
		for i := 1; i < glyphCount; i++ {
			rule.input = append(rule.input, matcherSet([]uint16{sfntU16(data, p)}))
			p += 2
		}
		rule.records = parseSubstRecords(data, p, substCount)
		return rule
	}
	backCount := int(sfntU16(data, ruleOff))
	inputCount := int(sfntU16(data, ruleOff+2))
	lookCount := int(sfntU16(data, ruleOff+4))
	substCount := int(sfntU16(data, ruleOff+6))
	if inputCount <= 0 || inputCount > 64 || backCount > 64 || lookCount > 64 {
		return ctxRule{}
	}
	p := ruleOff + 8
	rule := ctxRule{input: []glyphMatcher{first}}
	for i := 1; i < inputCount; i++ {
		rule.input = append(rule.input, matcherSet([]uint16{sfntU16(data, p)}))
		p += 2
	}
	for i := 0; i < backCount; i++ {
		rule.backtrack = append(rule.backtrack, matcherSet([]uint16{sfntU16(data, p)}))
		p += 2
	}
	for i := 0; i < lookCount; i++ {
		rule.lookahead = append(rule.lookahead, matcherSet([]uint16{sfntU16(data, p)}))
		p += 2
	}
	rule.records = parseSubstRecords(data, p, substCount)
	return rule
}

func parseContextFormat2(data []byte, off int, typ uint16) []ctxRule {
	var rules []ctxRule
	if typ == 5 {
		classDefOff := off + int(sfntU16(data, off+4))
		classDef := parseClassDef(data, classDefOff)
		count := int(sfntU16(data, off+6))
		if count > 4096 {
			return nil
		}
		for s := 0; s < count; s++ {
			setOff := off + int(sfntU16(data, off+8+s*2))
			if setOff < 0 || setOff+2 > len(data) {
				continue
			}
			ruleCount := int(sfntU16(data, setOff))
			if ruleCount > 4096 {
				continue
			}
			for r := 0; r < ruleCount; r++ {
				ruleOff := setOff + int(sfntU16(data, setOff+2+r*2))
				if ruleOff < 0 || ruleOff+4 > len(data) {
					continue
				}
				glyphCount := int(sfntU16(data, ruleOff))
				substCount := int(sfntU16(data, ruleOff+2))
				if glyphCount <= 0 || glyphCount > 64 {
					continue
				}
				p := ruleOff + 4
				rule := ctxRule{input: []glyphMatcher{matcherClass(classDef, uint16(s))}}
				for i := 1; i < glyphCount; i++ {
					rule.input = append(rule.input, matcherClass(classDef, sfntU16(data, p)))
					p += 2
				}
				rule.records = parseSubstRecords(data, p, substCount)
				rules = append(rules, rule)
			}
		}
		return rules
	}
	backDef := parseClassDef(data, off+int(sfntU16(data, off+4)))
	inputDef := parseClassDef(data, off+int(sfntU16(data, off+6)))
	lookDef := parseClassDef(data, off+int(sfntU16(data, off+8)))
	count := int(sfntU16(data, off+10))
	if count > 4096 {
		return nil
	}
	for s := 0; s < count; s++ {
		setOff := off + int(sfntU16(data, off+12+s*2))
		if setOff < 0 || setOff+2 > len(data) {
			continue
		}
		ruleCount := int(sfntU16(data, setOff))
		if ruleCount > 4096 {
			continue
		}
		for r := 0; r < ruleCount; r++ {
			ruleOff := setOff + int(sfntU16(data, setOff+2+r*2))
			if ruleOff < 0 || ruleOff+8 > len(data) {
				continue
			}
			backCount := int(sfntU16(data, ruleOff))
			inputCount := int(sfntU16(data, ruleOff+2))
			lookCount := int(sfntU16(data, ruleOff+4))
			substCount := int(sfntU16(data, ruleOff+6))
			if inputCount <= 0 || inputCount > 64 || backCount > 64 || lookCount > 64 {
				continue
			}
			p := ruleOff + 8
			rule := ctxRule{input: []glyphMatcher{matcherClass(inputDef, uint16(s))}}
			for i := 1; i < inputCount; i++ {
				rule.input = append(rule.input, matcherClass(inputDef, sfntU16(data, p)))
				p += 2
			}
			for i := 0; i < backCount; i++ {
				rule.backtrack = append(rule.backtrack, matcherClass(backDef, sfntU16(data, p)))
				p += 2
			}
			for i := 0; i < lookCount; i++ {
				rule.lookahead = append(rule.lookahead, matcherClass(lookDef, sfntU16(data, p)))
				p += 2
			}
			rule.records = parseSubstRecords(data, p, substCount)
			rules = append(rules, rule)
		}
	}
	return rules
}

func parseContextFormat3(data []byte, off int, typ uint16) []ctxRule {
	var backCount, inputCount, lookCount, substCount int
	p := off + 2
	if typ == 5 {
		glyphCount := int(sfntU16(data, off+2))
		substCount = int(sfntU16(data, off+4))
		p = off + 6
		inputCount = glyphCount
	} else {
		rule := ctxRule{}
		p = off + 2
		backCount = int(sfntU16(data, p))
		p += 2
		if backCount > 64 {
			return nil
		}
		for i := 0; i < backCount; i++ {
			rule.backtrack = append(rule.backtrack, glyphMatcher{set: coverageSet(data, off+int(sfntU16(data, p)))})
			p += 2
		}
		inputCount = int(sfntU16(data, p))
		p += 2
		if inputCount <= 0 || inputCount > 64 {
			return nil
		}
		for i := 0; i < inputCount; i++ {
			rule.input = append(rule.input, glyphMatcher{set: coverageSet(data, off+int(sfntU16(data, p)))})
			p += 2
		}
		lookCount = int(sfntU16(data, p))
		p += 2
		if lookCount > 64 {
			return nil
		}
		for i := 0; i < lookCount; i++ {
			rule.lookahead = append(rule.lookahead, glyphMatcher{set: coverageSet(data, off+int(sfntU16(data, p)))})
			p += 2
		}
		substCount = int(sfntU16(data, p))
		p += 2
		rule.records = parseSubstRecords(data, p, substCount)
		return []ctxRule{rule}
	}
	if inputCount <= 0 || inputCount > 64 || backCount > 64 || lookCount > 64 {
		return nil
	}
	rule := ctxRule{}
	for i := 0; i < inputCount; i++ {
		rule.input = append(rule.input, glyphMatcher{set: coverageSet(data, off+int(sfntU16(data, p)))})
		p += 2
	}
	rule.records = parseSubstRecords(data, p, substCount)
	return []ctxRule{rule}
}

func parseGSUBData(data []byte) *gsubData {
	g := &gsubData{features: map[string][]int{}}
	for _, base := range sfntOffsets(data) {
		off, length, ok := sfntTableRange(data, base, "GSUB")
		if !ok || length < 10 {
			continue
		}
		featureListOff := off + int(sfntU16(data, off+6))
		lookupListOff := off + int(sfntU16(data, off+8))
		if lookupListOff < 0 || lookupListOff+2 > len(data) {
			continue
		}
		if len(g.lookups) == 0 {
			lookupCount := int(sfntU16(data, lookupListOff))
			if lookupCount > 8192 {
				lookupCount = 8192
			}
			for i := 0; i < lookupCount; i++ {
				q := lookupListOff + 2 + i*2
				if q+2 > len(data) {
					break
				}
				loff := lookupListOff + int(sfntU16(data, q))
				if loff < 0 || loff+6 > len(data) {
					g.lookups = append(g.lookups, gsubLookup{})
					continue
				}
				typ := sfntU16(data, loff)
				lk := gsubLookup{typ: typ}
				nSub := int(sfntU16(data, loff+4))
				if nSub > 4096 {
					nSub = 4096
				}
				resolvedTyp := typ
				for s := 0; s < nSub; s++ {
					sq := loff + 6 + s*2
					if sq+2 > len(data) {
						break
					}
					soff := loff + int(sfntU16(data, sq))
					effTyp := typ
					effOff := soff
					if typ == 7 {
						if soff < 0 || soff+8 > len(data) {
							continue
						}
						effTyp = sfntU16(data, soff+2)
						effOff = soff + int(binary.BigEndian.Uint32(data[soff+4:soff+8]))
						if effOff < 0 || effOff+2 > len(data) {
							continue
						}
						if resolvedTyp == 7 {
							resolvedTyp = effTyp
						} else if resolvedTyp != effTyp {
							resolvedTyp = 0
						}
					}
					switch effTyp {
					case 1:
						lk.subs = append(lk.subs, parseSingleSubst(data, effOff))
					case 5, 6:
						lk.subs = append(lk.subs, parseGSUBContextSubtable(data, effOff, effTyp))
					}
				}
				if typ == 7 && resolvedTyp != 0 && resolvedTyp != 7 {
					lk.typ = resolvedTyp
				}
				g.lookups = append(g.lookups, lk)
			}
		}
		if featureListOff >= 0 && featureListOff+2 <= len(data) && len(g.features) == 0 {
			count := int(sfntU16(data, featureListOff))
			for i := 0; i < count; i++ {
				q := featureListOff + 2 + i*6
				if q+6 > len(data) {
					break
				}
				tag := string(data[q : q+4])
				feat := featureListOff + int(sfntU16(data, q+4))
				if feat+4 > len(data) {
					continue
				}
				n := int(sfntU16(data, feat+2))
				var idxs []int
				for j := 0; j < n; j++ {
					lp := feat + 4 + j*2
					if lp+2 > len(data) {
						break
					}
					idxs = append(idxs, int(sfntU16(data, lp)))
				}
				if _, exists := g.features[tag]; !exists {
					g.features[tag] = idxs
				}
			}
		}
	}
	if len(g.lookups) == 0 {
		return nil
	}
	return g
}

func (g *gsubData) applyLookup(gids []uint16, idx int, only map[int]bool, depth int) {
	if g == nil || idx < 0 || idx >= len(g.lookups) || depth > 8 {
		return
	}
	lk := g.lookups[idx]
	switch lk.typ {
	case 1:
		for i, gid := range gids {
			if only != nil && !only[i] {
				continue
			}
			for _, sub := range lk.subs {
				if mapped, ok := sub.single[gid]; ok {
					gids[i] = mapped
					break
				}
			}
		}
	case 5, 6:
		for i := 0; i < len(gids); i++ {
			if only != nil && !only[i] {
				continue
			}
			for _, sub := range lk.subs {
				applied := false
				for _, rule := range sub.rules {
					if len(rule.input) == 0 || !rule.matches(gids, i) {
						continue
					}
					for _, rec := range rule.records {
						target := i + rec.seq
						if target < 0 || target >= len(gids) {
							continue
						}
						g.applyLookup(gids, rec.lookup, map[int]bool{target: true}, depth+1)
					}
					applied = true
					break
				}
				if applied {
					break
				}
			}
		}
	}
}

func (g *gsubData) applyFeature(gids []uint16, tag string) {
	for _, idx := range g.features[tag] {
		g.applyLookup(gids, idx, nil, 0)
	}
}

func isMongolianRune(r rune) bool {
	return r >= 0x1800 && r <= 0x18AF
}

func isMongolianLetter(r rune) bool {
	return r >= 0x1820 && r <= 0x18AF
}

func isMongolianTransparent(r rune) bool {
	return r >= 0x180B && r <= 0x180D
}

func mongolianFormTag(runes []rune, i int) string {
	prevJoin := false
	for j := i - 1; j >= 0; j-- {
		if isMongolianTransparent(runes[j]) {
			continue
		}
		prevJoin = isMongolianLetter(runes[j])
		break
	}
	nextJoin := false
	for j := i + 1; j < len(runes); j++ {
		if isMongolianTransparent(runes[j]) {
			continue
		}
		nextJoin = isMongolianLetter(runes[j])
		break
	}
	switch {
	case prevJoin && nextJoin:
		return "medi"
	case prevJoin:
		return "fina"
	case nextJoin:
		return "init"
	default:
		return "isol"
	}
}

func shapeMongolian(g *gsubData, gids []uint16, runes []rune) {
	for i := range gids {
		tag := mongolianFormTag(runes, i)
		for _, idx := range g.features[tag] {
			g.applyLookup(gids, idx, map[int]bool{i: true}, 0)
		}
	}
	g.applyFeature(gids, "calt")
	g.applyFeature(gids, "rclt")
}

type shapeCacheKey struct {
	idx  uint16
	size int32
	text string
	tag  string
}

func positionFeatureTag(slot frame.FontSlot) string {
	for _, tag := range []string{"subs", "sups"} {
		if enabled, found := featureTagEnabled(slot.Features, tag); found {
			if !enabled {
				return ""
			}
			return tag
		}
	}
	switch slot.VariantPosition {
	case "sub":
		return "subs"
	case "super":
		return "sups"
	}
	return ""
}

func variantPositionTag(slot frame.FontSlot) string {
	switch slot.VariantPosition {
	case "sub":
		return "subs"
	case "super":
		return "sups"
	}
	return ""
}

func (g *gsubData) mapGlyph(tag string, gid uint16) (uint16, bool) {
	if g == nil {
		return gid, false
	}
	gids := []uint16{gid}
	for _, idx := range g.features[tag] {
		g.applyLookup(gids, idx, map[int]bool{0: true}, 0)
	}
	if gids[0] != gid {
		return gids[0], true
	}
	return gid, false
}

func (f *Fonts) SynthesizePosition(sizePx int32, text string, slot frame.FontSlot) bool {
	tag := variantPositionTag(slot)
	if tag == "" || slot.NoPositionSynthesis || text == "" {
		return false
	}
	if enabled, found := featureTagEnabled(slot.Features, tag); found && !enabled {
		return false
	}
	if slot.CustomIdx == 0 {
		return true
	}
	f.mu.RLock()
	gsub := f.gsubByIdx[slot.CustomIdx]
	var src *opentype.Font
	if int(slot.CustomIdx-1) < len(f.custom) {
		src = f.custom[slot.CustomIdx-1]
	}
	f.mu.RUnlock()
	if gsub == nil || src == nil || len(gsub.features[tag]) == 0 {
		return true
	}
	var buf sfnt.Buffer
	for _, r := range text {
		if isDefaultIgnorable(r) {
			continue
		}
		gid, err := src.GlyphIndex(&buf, r)
		if err != nil || gid == 0 {
			return true
		}
		if _, ok := gsub.mapGlyph(tag, uint16(gid)); !ok {
			return true
		}
	}
	return false
}

type shapeResult struct {
	gids []uint16
	advs []int32
}

func (f *Fonts) ShapeTextFixed(sizePx int32, text string, slot frame.FontSlot) ([]uint16, []int32, bool) {
	if f == nil || sizePx <= 0 || slot.CustomIdx == 0 || text == "" {
		return nil, nil, false
	}
	if slot.SynthPosition != "" {
		return nil, nil, false
	}
	runes := []rune(text)
	hasMongolian := false
	for _, r := range runes {
		if isMongolianRune(r) {
			hasMongolian = true
			break
		}
	}
	posTag := ""
	if !hasMongolian {
		posTag = positionFeatureTag(slot)
		if posTag == "" {
			return nil, nil, false
		}
	}
	key := shapeCacheKey{idx: slot.CustomIdx, size: sizePx, text: text, tag: posTag}
	f.mu.RLock()
	if f.shapeCache != nil {
		if res, ok := f.shapeCache[key]; ok {
			f.mu.RUnlock()
			return res.gids, res.advs, true
		}
	}
	gsub := f.gsubByIdx[slot.CustomIdx]
	var src *opentype.Font
	if int(slot.CustomIdx-1) < len(f.custom) {
		src = f.custom[slot.CustomIdx-1]
	}
	f.mu.RUnlock()
	if gsub == nil || src == nil {
		return nil, nil, false
	}
	if hasMongolian {
		if _, ok := gsub.features["isol"]; !ok {
			return nil, nil, false
		}
	} else if len(gsub.features[posTag]) == 0 {
		return nil, nil, false
	}
	gids := make([]uint16, len(runes))
	var buf sfnt.Buffer
	for i, r := range runes {
		gid, err := src.GlyphIndex(&buf, r)
		if err != nil || gid == 0 {
			if r == ' ' {
				gids[i] = 0
				continue
			}
			return nil, nil, false
		}
		gids[i] = uint16(gid)
	}
	if hasMongolian {
		shapeMongolian(gsub, gids, runes)
	} else {
		if variantPositionTag(slot) == posTag {
			for i, r := range runes {
				if isDefaultIgnorable(r) || gids[i] == 0 {
					continue
				}
				if _, ok := gsub.mapGlyph(posTag, gids[i]); !ok {
					return nil, nil, false
				}
			}
		}
		original := make([]uint16, len(gids))
		copy(original, gids)
		gsub.applyFeature(gids, posTag)
		changed := false
		for i := range gids {
			if gids[i] != original[i] {
				changed = true
				break
			}
		}
		if !changed {
			return nil, nil, false
		}
	}
	ppem := fixed.Int26_6(int64(slotScaledSize(sizePx, slot)) << 6)
	advs := make([]int32, len(gids))
	for i, gid := range gids {
		adv, err := src.GlyphAdvance(&buf, sfnt.GlyphIndex(gid), ppem, font.HintingNone)
		if err != nil {
			return nil, nil, false
		}
		advs[i] = int32(adv)
	}
	f.mu.Lock()
	if f.shapeCache == nil {
		f.shapeCache = map[shapeCacheKey]shapeResult{}
	} else if len(f.shapeCache) >= 4096 {
		clear(f.shapeCache)
	}
	f.shapeCache[key] = shapeResult{gids: gids, advs: advs}
	f.mu.Unlock()
	return gids, advs, true
}

func (f *Fonts) GlyphByID(size int32, gid uint16, slot frame.FontSlot, sub int32) Glyph {
	if f == nil || size <= 0 || slot.CustomIdx == 0 {
		return Glyph{}
	}
	f.mu.RLock()
	var src *opentype.Font
	if int(slot.CustomIdx-1) < len(f.custom) {
		src = f.custom[slot.CustomIdx-1]
	}
	f.mu.RUnlock()
	if src == nil {
		return Glyph{}
	}
	ppem := fixed.Int26_6(int64(slotScaledSize(size, slot)) << 6)
	var buf sfnt.Buffer
	advFixed, err := src.GlyphAdvance(&buf, sfnt.GlyphIndex(gid), ppem, font.HintingNone)
	adv := int32((advFixed + 32) >> 6)
	if err != nil {
		return Glyph{Advance: adv}
	}
	segments, err := src.LoadGlyph(&buf, sfnt.GlyphIndex(gid), ppem, nil)
	if err != nil || len(segments) == 0 {
		return Glyph{Advance: adv, Ok: true}
	}
	mask, bounds := rasterizeSegments(segments, sub)
	if mask == nil {
		return Glyph{Advance: adv, Ok: true}
	}
	return Glyph{Mask: mask, Bounds: bounds, Advance: adv, Ok: true}
}
