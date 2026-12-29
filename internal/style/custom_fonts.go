package style

import (
	"strconv"
	"strings"
	"sync"
)

type RuneRange struct {
	Lo rune
	Hi rune
}

func ParseUnicodeRange(value string) []RuneRange {
	var ranges []RuneRange
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if len(part) < 3 || (part[0] != 'U' && part[0] != 'u') || part[1] != '+' {
			continue
		}
		body := part[2:]
		if dash := strings.IndexByte(body, '-'); dash >= 0 {
			lo, errLo := strconv.ParseInt(strings.TrimSpace(body[:dash]), 16, 32)
			hi, errHi := strconv.ParseInt(strings.TrimSpace(body[dash+1:]), 16, 32)
			if errLo != nil || errHi != nil || hi < lo {
				continue
			}
			ranges = append(ranges, RuneRange{Lo: rune(lo), Hi: rune(hi)})
			continue
		}
		wildcards := 0
		for wildcards < len(body) && body[len(body)-1-wildcards] == '?' {
			wildcards++
		}
		digits := body[:len(body)-wildcards]
		if digits == "" {
			continue
		}
		base, err := strconv.ParseInt(digits, 16, 32)
		if err != nil {
			continue
		}
		span := int64(1)
		for i := 0; i < wildcards; i++ {
			span *= 16
		}
		ranges = append(ranges, RuneRange{Lo: rune(base * span), Hi: rune(base*span + span - 1)})
	}
	return ranges
}

func (r RuneRange) Contains(ch rune) bool {
	return ch >= r.Lo && ch <= r.Hi
}

type FontSizeAdjustMetrics struct {
	ExHeight  float32
	CapHeight float32
	ChWidth   float32
	IcWidth   float32
	IcHeight  float32
}

type MathScriptScales struct {
	Script       float32
	ScriptScript float32
}

type CustomFonts struct {
	mu         sync.RWMutex
	families   map[string]uint16
	variants   map[CustomFontKey]uint16
	ranges     map[uint16][]RuneRange
	sizeAdjust map[uint16]FontSizeAdjustMetrics
	descriptor map[uint16]float32
	mathScales map[uint16]MathScriptScales
	entries    []customFontEntry
}

func (f *CustomFonts) SetMathScriptScales(idx uint16, scales MathScriptScales) {
	if f == nil || idx == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mathScales == nil {
		f.mathScales = map[uint16]MathScriptScales{}
	}
	f.mathScales[idx] = scales
}

func (f *CustomFonts) MathScriptScalesFor(idx uint16) (MathScriptScales, bool) {
	if f == nil || idx == 0 {
		return MathScriptScales{}, false
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	scales, ok := f.mathScales[idx]
	return scales, ok
}

func (f *CustomFonts) SetSizeAdjustMetrics(idx uint16, m FontSizeAdjustMetrics) {
	if f == nil || idx == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sizeAdjust == nil {
		f.sizeAdjust = map[uint16]FontSizeAdjustMetrics{}
	}
	f.sizeAdjust[idx] = m
}

func (f *CustomFonts) SetDescriptorSizeAdjust(idx uint16, scale float32) {
	if f == nil || idx == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.descriptor == nil {
		f.descriptor = map[uint16]float32{}
	}
	f.descriptor[idx] = scale
}

func (f *CustomFonts) DescriptorSizeAdjustFor(idx uint16) (float32, bool) {
	if f == nil || idx == 0 {
		return 0, false
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	v, ok := f.descriptor[idx]
	return v, ok
}

func (f *CustomFonts) SizeAdjustMetricsFor(idx uint16) (FontSizeAdjustMetrics, bool) {
	if f == nil || idx == 0 {
		return FontSizeAdjustMetrics{}, false
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	m, ok := f.sizeAdjust[idx]
	return m, ok
}

type customFontEntry struct {
	family    string
	idx       uint16
	lo        float32
	hi        float32
	italic    bool
	styleKind FontStyle
	angleLo   float32
	angleHi   float32
	stretchLo float32
	stretchHi float32
}

func ParseStretchPercent(s string) float32 {
	v := strings.ToLower(strings.TrimSpace(s))
	switch v {
	case "", "normal":
		return 100
	case "ultra-condensed":
		return 50
	case "extra-condensed":
		return 62.5
	case "condensed":
		return 75
	case "semi-condensed":
		return 87.5
	case "semi-expanded":
		return 112.5
	case "expanded":
		return 125
	case "extra-expanded":
		return 150
	case "ultra-expanded":
		return 200
	}
	v = strings.TrimSuffix(v, "%")
	n, err := strconv.ParseFloat(v, 32)
	if err != nil || n < 0 {
		return 100
	}
	return float32(n)
}

func ParseStretchRange(s string) (float32, float32) {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(s)))
	if len(fields) == 0 {
		return 100, 100
	}
	lo := ParseStretchPercent(fields[0])
	hi := lo
	if len(fields) >= 2 {
		hi = ParseStretchPercent(fields[1])
	}
	if hi < lo {
		lo, hi = hi, lo
	}
	return lo, hi
}

func (f *CustomFonts) Register(family string, idx uint16, bold, italic, light bool) {
	weight := float32(400)
	if bold {
		weight = 700
	} else if light {
		weight = 300
	}
	f.RegisterWeighted(family, idx, weight, weight, italic)
	if f == nil {
		return
	}
	name := strings.ToLower(family)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.families == nil {
		f.families = map[string]uint16{}
	}
	if f.variants == nil {
		f.variants = map[CustomFontKey]uint16{}
	}
	f.families[name] = idx
	f.variants[CustomFontKey{Family: name, Bold: bold, Italic: italic, Light: light}] = idx
}

func (f *CustomFonts) RegisterWeighted(family string, idx uint16, lo, hi float32, italic bool) {
	kind := FontStyleNormal
	if italic {
		kind = FontStyleItalic
	}
	f.RegisterStyled(family, idx, lo, hi, kind, 0, 0, 100, 100)
}

func (f *CustomFonts) RegisterStyled(family string, idx uint16, lo, hi float32, styleKind FontStyle, angleLo, angleHi, stretchLo, stretchHi float32) {
	if f == nil {
		return
	}
	name := strings.ToLower(strings.TrimSpace(family))
	if name == "" || idx == 0 {
		return
	}
	if hi < lo {
		hi = lo
	}
	if stretchHi < stretchLo {
		stretchHi = stretchLo
	}
	if stretchLo <= 0 {
		stretchLo = 100
		stretchHi = 100
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.families == nil {
		f.families = map[string]uint16{}
	}
	f.families[name] = idx
	f.entries = append(f.entries, customFontEntry{family: name, idx: idx, lo: lo, hi: hi, italic: styleKind != FontStyleNormal, styleKind: styleKind, angleLo: angleLo, angleHi: angleHi, stretchLo: stretchLo, stretchHi: stretchHi})
}

func (f *CustomFonts) SetUnicodeRange(idx uint16, ranges []RuneRange) {
	if f == nil || idx == 0 || len(ranges) == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ranges == nil {
		f.ranges = map[uint16][]RuneRange{}
	}
	f.ranges[idx] = append([]RuneRange(nil), ranges...)
}

func (f *CustomFonts) UnicodeRangeFor(idx uint16) []RuneRange {
	if f == nil || idx == 0 {
		return nil
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.ranges[idx]
}

func (f *CustomFonts) Families() []string {
	if f == nil {
		return nil
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]string, 0, len(f.families))
	for name := range f.families {
		out = append(out, name)
	}
	return out
}

func (f *CustomFonts) has(name string) bool {
	if f == nil {
		return false
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	_, ok := f.families[name]
	return ok
}

func (f *CustomFonts) index(family string, weight FontWeight, style FontStyle, stretch float32) uint16 {
	if f == nil || family == "" {
		return 0
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	var matched []customFontEntry
	for _, e := range f.entries {
		if e.family == family {
			matched = append(matched, e)
		}
	}
	if len(matched) == 0 {
		if idx, ok := f.variants[CustomFontKey{Family: family}]; ok {
			return idx
		}
		return 0
	}
	if stretch <= 0 {
		stretch = 100
	}
	w := float32(weight)
	if w <= 0 {
		w = 400
	}
	best := matched[0]
	for _, e := range matched[1:] {
		if customFontEntryLess(e, best, w, style, stretch) {
			best = e
		}
	}
	return best.idx
}

func customFontEntryLess(a, b customFontEntry, w float32, style FontStyle, stretch float32) bool {
	if c := customStretchCompare(a, b, stretch); c != 0 {
		return c < 0
	}
	if c := customStyleCompare(a, b, style); c != 0 {
		return c < 0
	}
	ka := customFontMatchKey(a, w)
	kb := customFontMatchKey(b, w)
	if customFontKeyLess(ka, kb) {
		return true
	}
	if customFontKeyLess(kb, ka) {
		return false
	}
	return false
}

func customStretchCompare(a, b customFontEntry, s float32) int {
	ka := customStretchKey(a, s)
	kb := customStretchKey(b, s)
	if ka.category != kb.category {
		if ka.category < kb.category {
			return -1
		}
		return 1
	}
	if ka.rep < kb.rep {
		return -1
	}
	if ka.rep > kb.rep {
		return 1
	}
	return 0
}

func customStretchKey(e customFontEntry, s float32) customFontMatchRank {
	lo, hi := e.stretchLo, e.stretchHi
	if lo <= 0 {
		lo, hi = 100, 100
	}
	rep := s
	if s < lo {
		rep = lo
	} else if s > hi {
		rep = hi
	}
	if rep == s {
		return customFontMatchRank{category: -1, rep: rep, exact: true}
	}
	if s >= 100 {
		if rep > s {
			return customFontMatchRank{category: 0, rep: rep}
		}
		return customFontMatchRank{category: 1, rep: -rep}
	}
	if rep < s {
		return customFontMatchRank{category: 0, rep: -rep}
	}
	return customFontMatchRank{category: 1, rep: rep}
}

func customStyleCategory(e customFontEntry, desired FontStyle) int {
	switch desired {
	case FontStyleItalic:
		switch e.styleKind {
		case FontStyleItalic:
			return 0
		case FontStyleOblique:
			if e.angleHi < 0 {
				return 3
			}
			return 1
		default:
			return 2
		}
	case FontStyleOblique:
		switch e.styleKind {
		case FontStyleOblique:
			return 0
		case FontStyleItalic:
			return 1
		default:
			return 2
		}
	default:
		switch e.styleKind {
		case FontStyleNormal:
			return 0
		case FontStyleOblique:
			return 1
		default:
			return 2
		}
	}
}

func customStyleCompare(a, b customFontEntry, desired FontStyle) int {
	ca := customStyleCategory(a, desired)
	cb := customStyleCategory(b, desired)
	if ca < cb {
		return -1
	}
	if ca > cb {
		return 1
	}
	return 0
}

type customFontMatchRank struct {
	category int
	rep      float32
	exact    bool
}

func customFontMatchKey(e customFontEntry, w float32) customFontMatchRank {
	rep := w
	if w < e.lo {
		rep = e.lo
	} else if w > e.hi {
		rep = e.hi
	}
	if rep == w {
		return customFontMatchRank{category: -1, rep: rep, exact: true}
	}
	switch {
	case w < 400:
		if rep < w {
			return customFontMatchRank{category: 0, rep: -rep}
		}
		return customFontMatchRank{category: 1, rep: rep}
	case w <= 500:
		if rep >= w && rep <= 500 {
			return customFontMatchRank{category: 0, rep: rep}
		}
		if rep < w {
			return customFontMatchRank{category: 1, rep: -rep}
		}
		return customFontMatchRank{category: 2, rep: rep}
	default:
		if rep > w {
			return customFontMatchRank{category: 0, rep: rep}
		}
		return customFontMatchRank{category: 1, rep: -rep}
	}
}

func customFontKeyLess(a, b customFontMatchRank) bool {
	if a.exact != b.exact {
		return a.exact
	}
	if a.category != b.category {
		return a.category < b.category
	}
	return a.rep < b.rep
}

type CustomFontKey struct {
	Family string
	Bold   bool
	Italic bool
	Light  bool
}
