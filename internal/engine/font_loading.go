package engine

import (
	"encoding/base64"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

func (s *Session) loadFonts(sheets []*css.Stylesheet) {
	s.ensureLocalFonts()
	if s.fontFetch == nil || s.fontReg == nil {
		return
	}
	jobs := collectFontJobs(sheets, s.fontBase)
	if len(jobs) == 0 {
		return
	}
	s.fontsCollected = true
	if s.deferFonts {
		var immediate, pending []fontJob
		for _, job := range jobs {
			if s.loadedFontJobs[fontJobKey(job)] {
				continue
			}
			if job.srcURL == "" && job.localName != "" {
				immediate = append(immediate, job)
			} else {
				pending = append(pending, job)
			}
		}
		s.pendingFonts = pending
		if len(immediate) > 0 {
			s.applyFontJobs(immediate)
		}
		return
	}
	s.applyFontJobs(jobs)
}

func (s *Session) EnsureFontsCollected() {
	if s.fontsCollected || s.fontFetch == nil || s.fontReg == nil {
		return
	}
	sheets := s.sheets
	if len(sheets) == 0 {
		doc := s.Doc
		if doc == nil && s.jsRT != nil {
			doc = s.jsRT.BoundDocument()
		}
		if doc == nil {
			return
		}
		collected, err := s.collectSheets(doc, s.authorCSS)
		if err != nil {
			return
		}
		sheets = collected
	}
	if len(sheets) > 0 {
		s.loadFonts(sheets)
	}
}

func (s *Session) canvasCustomFontFace(family string, bold, italic bool, size float64) (font.Face, bool) {
	if s == nil || s.fontReg == nil || size <= 0 || size > 16384 || math.IsNaN(size) || math.IsInf(size, 0) {
		return nil, false
	}
	provider, ok := s.fontReg.(interface {
		Face(int32, frame.FontSlot) font.Face
	})
	if !ok {
		return nil, false
	}
	name := strings.ToLower(strings.Trim(strings.TrimSpace(family), "\"'"))
	if name == "" {
		return nil, false
	}
	s.opMu.Lock()
	var candidates []fontFaceReg
	for _, regs := range [][]fontFaceReg{s.localFontFaces, s.cssFontFaces, s.jsFontFaces} {
		for _, reg := range regs {
			if reg.idx != 0 && strings.EqualFold(strings.Trim(strings.TrimSpace(reg.family), "\"'"), name) {
				candidates = append(candidates, reg)
			}
		}
	}
	s.opMu.Unlock()
	if len(candidates) == 0 {
		return nil, false
	}
	chosen := candidates[0]
	for _, reg := range candidates {
		if reg.bold == bold && reg.italic == italic {
			chosen = reg
			break
		}
	}
	face := provider.Face(int32(math.Round(size)), frame.FontSlot{CustomIdx: chosen.idx, Bold: bold, Italic: italic})
	if face == nil {
		return nil, false
	}
	return face, true
}

func (s *Session) LoadedFontFamilies() []string {
	s.EnsureFontsCollected()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.customFonts == nil {
		return nil
	}
	return s.customFonts.Families()
}

func (s *Session) PendingFontFamilyCount() int {
	return len(s.pendingFonts)
}

func (s *Session) LoadDeferredFontsForFamilies(families []string) int {
	if s.Doc != nil && s.jsRT != nil {
		_ = s.flushCSSOMStyles(true)
	}
	s.EnsureFontsCollected()
	if len(families) == 0 {
		s.LoadDeferredFonts(nil)
		return 1
	}
	want := map[string]bool{}
	for _, family := range families {
		name := strings.ToLower(strings.Trim(strings.TrimSpace(family), "\"'"))
		if name != "" {
			want[name] = true
		}
	}
	var selected, remaining []fontJob
	for _, job := range s.pendingFonts {
		if want[strings.ToLower(strings.TrimSpace(job.family))] {
			selected = append(selected, job)
		} else {
			remaining = append(remaining, job)
		}
	}
	if len(selected) == 0 {
		return 0
	}
	s.pendingFonts = remaining
	atomic.AddInt32(&s.deferredActive, 1)
	defer atomic.AddInt32(&s.deferredActive, -1)
	s.applyFontJobs(selected)
	s.RefreshAfterFonts()
	return len(selected)
}

func (s *Session) DeferredFontsPending() int {
	return len(s.pendingFonts)
}

func (s *Session) LoadDeferredFonts(onReady func(loaded int)) {
	jobs := s.pendingFonts
	s.pendingFonts = nil
	if len(jobs) == 0 {
		if onReady != nil {
			onReady(0)
		}
		return
	}
	atomic.AddInt32(&s.deferredActive, 1)
	defer atomic.AddInt32(&s.deferredActive, -1)
	s.applyFontJobs(jobs)
	s.RefreshAfterFonts()
	if onReady != nil {
		onReady(1)
	}
}

func (s *Session) RefreshAfterFonts() {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if len(s.sheets) == 0 {
		return
	}
	s.workCounts.styleResolves.Add(1)
	if s.styleResolver == nil {
		s.styleResolver = style.NewResolver(s.sheets)
	}
	styles := s.styleResolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
	s.syncTransitions(s.Styles, styles, time.Now())
	s.Styles = styles
	s.workCounts.styleNodeVisits.Add(uint64(len(s.Styles)))
	s.PseudoStyles = s.styleResolver.ResolvePseudoElements(s.Doc, s.Styles, s.customFonts)
	if s.jsRT != nil {
		s.jsRT.ResolveFontsReady()
	}
}

func (s *Session) applyFontJobs(jobs []fontJob) {
	data := make([]FontResult, len(jobs))
	deadline := time.Now().Add(FontFetchBudget)
	const fontWorkers = 8
	sem := make(chan struct{}, fontWorkers)
	var wg sync.WaitGroup
	for i := range jobs {
		if time.Now().After(deadline) {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			if jobs[i].srcURL == "" {
				return
			}
			fetched, err := s.fontFetch(s.fontBase, jobs[i].srcURL)
			if err != nil {
				return
			}
			if !s.sub.take(len(fetched.Data)) {
				return
			}
			data[i] = fetched
		}(i)
	}
	wg.Wait()

	var fetchedBytes int64
	var regs []fontFaceReg
	var regKeys []string
	for i, j := range jobs {
		weightLo, weightHi := parseFontWeightRange(j.weightStr)
		bold := weightHi >= 700
		light := weightLo < 400
		italic := fontStyleIsItalic(j.styleStr)
		styleKind, angleLo, angleHi := parseFontStyleDescriptor(j.styleStr)
		stretchLo, stretchHi := style.ParseStretchRange(j.stretchStr)
		if j.srcURL == "" {
			if j.localName == "" {
				continue
			}
			idx, ok := s.localFontIndex(j.localName)
			if !ok {
				continue
			}
			sa, saSet := parseSizeAdjustDescriptor(j.sizeAdjustStr)
			regs = append(regs, fontFaceReg{family: j.family, idx: idx, bold: bold, italic: italic, light: light, ranges: j.ranges, weightLo: weightLo, weightHi: weightHi, styleKind: styleKind, angleLo: angleLo, angleHi: angleHi, stretchLo: stretchLo, stretchHi: stretchHi, mathScales: s.mathScriptScalesFor(idx), sizeAdjust: sa, sizeAdjustSet: saSet})
			regKeys = append(regKeys, fontJobKey(j))
			continue
		}
		if len(data[i].Data) == 0 {
			continue
		}
		fetchedBytes += int64(len(data[i].Data))
		if fetchedBytes > maxFontBytes {
			return
		}
		if !fontCORSAllowed(jobs[i].base, jobs[i].srcURL, data[i].Headers) {
			continue
		}
		idx, err := s.fontReg.Register(data[i].Data)
		if err != nil {
			continue
		}
		sa, saSet := parseSizeAdjustDescriptor(j.sizeAdjustStr)
		regs = append(regs, fontFaceReg{family: j.family, idx: idx, bold: bold, italic: italic, light: light, ranges: j.ranges, metrics: fontSizeAdjustMetrics(data[i].Data), weightLo: weightLo, weightHi: weightHi, styleKind: styleKind, angleLo: angleLo, angleHi: angleHi, stretchLo: stretchLo, stretchHi: stretchHi, mathScales: s.mathScriptScalesFor(idx), sizeAdjust: sa, sizeAdjustSet: saSet})
		regKeys = append(regKeys, fontJobKey(j))
	}
	s.opMu.Lock()
	if s.loadedFontJobs == nil {
		s.loadedFontJobs = map[string]bool{}
	}
	for _, key := range regKeys {
		s.loadedFontJobs[key] = true
	}
	s.cssFontFaces = append(s.cssFontFaces, regs...)
	fonts := &style.CustomFonts{}
	registerReg := func(reg fontFaceReg) {
		lo, hi := reg.weightLo, reg.weightHi
		if lo == 0 && hi == 0 {
			lo, hi = parseFontWeightRange("")
			if reg.bold {
				lo, hi = 700, 700
			} else if reg.light {
				lo, hi = 300, 300
			}
		}
		kind := reg.styleKind
		if kind == style.FontStyleNormal && reg.italic {
			kind = style.FontStyleItalic
		}
		slo, shi := reg.stretchLo, reg.stretchHi
		if slo <= 0 {
			slo, shi = 100, 100
		}
		fonts.RegisterStyled(reg.family, reg.idx, lo, hi, kind, reg.angleLo, reg.angleHi, slo, shi)
		fonts.SetUnicodeRange(reg.idx, reg.ranges)
		fonts.SetSizeAdjustMetrics(reg.idx, reg.metrics)
		if reg.sizeAdjustSet {
			fonts.SetDescriptorSizeAdjust(reg.idx, reg.sizeAdjust)
		}
		fonts.SetMathScriptScales(reg.idx, reg.mathScales)
		if aliaser, ok := s.fontReg.(interface{ AliasFontName(string, uint16) }); ok {
			aliaser.AliasFontName(reg.family, reg.idx)
		}
	}
	for _, reg := range s.localFontFaces {
		registerReg(reg)
	}
	for _, reg := range s.cssFontFaces {
		registerReg(reg)
	}
	for _, jf := range s.jsFontFaces {
		registerReg(jf)
	}
	s.customFonts = fonts
	s.opMu.Unlock()
}

type fontFaceReg struct {
	family        string
	idx           uint16
	bold          bool
	italic        bool
	light         bool
	ranges        []style.RuneRange
	weightLo      float32
	weightHi      float32
	styleKind     style.FontStyle
	angleLo       float32
	angleHi       float32
	stretchLo     float32
	stretchHi     float32
	metrics       style.FontSizeAdjustMetrics
	mathScales    style.MathScriptScales
	sizeAdjust    float32
	sizeAdjustSet bool
}

func (s *Session) mathScriptScalesFor(idx uint16) style.MathScriptScales {
	provider, ok := s.fontReg.(interface {
		MathScriptScales(uint16) (float32, float32, bool)
	})
	if !ok {
		return style.MathScriptScales{}
	}
	script, scriptScript, has := provider.MathScriptScales(idx)
	if !has {
		return style.MathScriptScales{}
	}
	return style.MathScriptScales{Script: script, ScriptScript: scriptScript}
}

func fontSizeAdjustMetrics(data []byte) style.FontSizeAdjustMetrics {
	var out style.FontSizeAdjustMetrics
	if len(data) == 0 {
		return out
	}
	parsed, err := sfnt.Parse(data)
	if err != nil {
		return out
	}
	upem := parsed.UnitsPerEm()
	if upem <= 0 {
		return out
	}
	ppem := fixed.I(int(upem))
	var buf sfnt.Buffer
	metrics, err := parsed.Metrics(&buf, ppem, font.HintingNone)
	if err != nil {
		return out
	}
	ratio := func(v fixed.Int26_6) float32 {
		if ppem == 0 {
			return 0
		}
		return float32(v) / float32(ppem)
	}
	out.ExHeight = ratio(metrics.XHeight)
	out.CapHeight = ratio(metrics.CapHeight)
	advance := func(r rune) float32 {
		gid, err := parsed.GlyphIndex(&buf, r)
		if err != nil || gid == 0 {
			return 0
		}
		adv, err := parsed.GlyphAdvance(&buf, gid, ppem, font.HintingNone)
		if err != nil {
			return 0
		}
		return ratio(adv)
	}
	out.ChWidth = advance('0')
	out.IcWidth = advance('水')
	out.IcHeight = out.IcWidth
	return out
}

func (s *Session) LoadJSFontFace(family, source string, data []byte, descriptors map[string]string) error {
	family = strings.TrimSpace(family)
	if family == "" {
		return fmt.Errorf("engine: font face family is empty")
	}
	localIdx := uint16(0)
	if len(data) == 0 {
		if localName, isLocal := parseLocalFontName(source); isLocal {
			idx, ok := s.localFontIndex(localName)
			if !ok {
				return fmt.Errorf("engine: local font %q is not available", localName)
			}
			localIdx = idx
			data = []byte{0}
		}
	}
	if len(data) == 0 {
		ref := ""
		if t, ok := css.ScanURL(source); ok {
			ref = strings.TrimSpace(css.URLPayload(t))
		}
		if ref == "" {
			return fmt.Errorf("engine: unsupported font source %q", source)
		}
		if strings.HasPrefix(strings.ToLower(ref), "data:") {
			decoded, err := decodeFontDataURL(ref)
			if err != nil {
				return err
			}
			data = decoded
		} else {
			if s.fontFetch == nil {
				return fmt.Errorf("engine: font loading is unavailable")
			}
			abs, ok := resolveSubresourceURL(s.fontBase, ref)
			if !ok {
				return fmt.Errorf("engine: font source %q cannot be resolved", ref)
			}
			fetched, err := s.fontFetch(s.fontBase, abs)
			if err != nil {
				return err
			}
			if !s.sub.take(len(fetched.Data)) {
				return fmt.Errorf("engine: font budget exhausted")
			}
			data = fetched.Data
		}
	}
	if len(data) > maxFontBytes {
		return fmt.Errorf("engine: font face exceeds the font byte limit")
	}
	if s.fontReg == nil {
		return fmt.Errorf("engine: no font registry is configured")
	}
	idx := localIdx
	if idx == 0 {
		registered, err := s.fontReg.Register(data)
		if err != nil {
			return err
		}
		idx = registered
	}
	weightLo, weightHi := parseFontWeightRange(descriptors["weight"])
	bold := weightHi >= 700
	light := weightLo < 400
	italic := fontStyleIsItalic(descriptors["style"])
	styleKind, angleLo, angleHi := parseFontStyleDescriptor(descriptors["style"])
	stretchLo, stretchHi := style.ParseStretchRange(descriptors["stretch"])
	ranges := style.ParseUnicodeRange(descriptors["unicodeRange"])
	metrics := fontSizeAdjustMetrics(data)
	sa, saSet := parseSizeAdjustDescriptor(descriptors["sizeAdjust"])
	s.ensureLocalFonts()
	s.opMu.Lock()
	s.jsFontFaces = append(s.jsFontFaces, fontFaceReg{family: family, idx: idx, bold: bold, italic: italic, light: light, ranges: ranges, metrics: metrics, weightLo: weightLo, weightHi: weightHi, styleKind: styleKind, angleLo: angleLo, angleHi: angleHi, stretchLo: stretchLo, stretchHi: stretchHi, mathScales: s.mathScriptScalesFor(idx), sizeAdjust: sa, sizeAdjustSet: saSet})
	if s.customFonts == nil {
		s.customFonts = &style.CustomFonts{}
		for _, reg := range s.localFontFaces {
			s.customFonts.RegisterStyled(reg.family, reg.idx, reg.weightLo, reg.weightHi, reg.styleKind, reg.angleLo, reg.angleHi, reg.stretchLo, reg.stretchHi)
			s.customFonts.SetMathScriptScales(reg.idx, reg.mathScales)
		}
	}
	s.customFonts.RegisterStyled(family, idx, weightLo, weightHi, styleKind, angleLo, angleHi, stretchLo, stretchHi)
	s.customFonts.SetUnicodeRange(idx, ranges)
	s.customFonts.SetSizeAdjustMetrics(idx, metrics)
	if saSet {
		s.customFonts.SetDescriptorSizeAdjust(idx, sa)
	}
	s.customFonts.SetMathScriptScales(idx, s.mathScriptScalesFor(idx))
	if aliaser, ok := s.fontReg.(interface{ AliasFontName(string, uint16) }); ok {
		aliaser.AliasFontName(family, idx)
	}
	s.opMu.Unlock()
	s.RefreshAfterFonts()
	return nil
}

func decodeFontDataURL(u string) ([]byte, error) {
	rest := strings.TrimPrefix(u, "data:")
	comma := strings.IndexByte(rest, ',')
	if comma < 0 {
		return nil, fmt.Errorf("engine: malformed data URI (no payload)")
	}
	meta, payload := rest[:comma], rest[comma+1:]
	isB64 := strings.HasSuffix(meta, ";base64")
	media := strings.TrimSuffix(meta, ";base64")
	if i := strings.IndexByte(media, ';'); i >= 0 {
		media = media[:i]
	}
	media = strings.TrimSpace(media)
	if media != "" && !strings.HasPrefix(media, "font/") && !strings.HasPrefix(media, "application/font") && !strings.HasPrefix(media, "application/octet-stream") {
		return nil, fmt.Errorf("engine: data URI is %q, not a font", media)
	}
	var data []byte
	var err error
	if isB64 {
		payload = strings.TrimSpace(payload)
		if len(payload) > maxFontBytes*4/3+8 {
			return nil, fmt.Errorf("engine: data URI payload exceeds font byte limit")
		}
		data, err = base64.StdEncoding.DecodeString(payload)
		if err != nil {
			data, err = base64.RawStdEncoding.DecodeString(payload)
		}
		if err != nil {
			return nil, fmt.Errorf("engine: data URI base64: %w", err)
		}
	} else {
		if len(payload) > maxFontBytes*3 {
			return nil, fmt.Errorf("engine: data URI payload exceeds font byte limit")
		}
		s, decErr := lenientPathUnescape(payload)
		if decErr != nil {
			return nil, fmt.Errorf("engine: data URI escape: %w", decErr)
		}
		data = []byte(s)
	}
	if len(data) > maxFontBytes {
		return nil, fmt.Errorf("engine: data URI decodes past the font byte limit")
	}
	return data, nil
}

func collectFontJobs(sheets []*css.Stylesheet, fontBase string) []fontJob {
	var jobs []fontJob
	seen := map[string]bool{}
	for _, sheet := range sheets {
		for _, ff := range sheet.FontFaces {
			if len(jobs) >= maxFontRequests {
				break
			}
			var family, srcURL, weightStr, styleStr, stretchStr, sizeAdjustStr, localName string
			var ranges []style.RuneRange
			for _, d := range ff.Declarations {
				switch d.Property {
				case "font-family":
					family = strings.Trim(d.Value, "\"'")
				case "src":
					srcURL = extractFontURL(d.Value)
					if srcURL == "" {
						localName, _ = parseLocalFontName(d.Value)
					}
				case "font-weight":
					weightStr = strings.TrimSpace(d.Value)
				case "font-style":
					styleStr = strings.TrimSpace(d.Value)
				case "font-stretch", "font-width":
					stretchStr = strings.TrimSpace(d.Value)
				case "unicode-range":
					ranges = style.ParseUnicodeRange(d.Value)
				case "size-adjust":
					sizeAdjustStr = strings.TrimSpace(d.Value)
				}
			}
			if family == "" || (srcURL == "" && localName == "") {
				continue
			}
			abs := ""
			if srcURL != "" {
				resolved, ok := resolveSubresourceURL(fontBase, srcURL)
				if !ok {
					continue
				}
				abs = resolved
			}
			job := fontJob{family: family, srcURL: abs, localName: localName, ranges: ranges, weightStr: weightStr, styleStr: styleStr, stretchStr: stretchStr, sizeAdjustStr: sizeAdjustStr, base: fontBase}
			key := fontJobKey(job)
			if seen[key] {
				continue
			}
			seen[key] = true
			jobs = append(jobs, job)
		}
	}
	return jobs
}

func fontJobKey(job fontJob) string {
	return job.family + "\x00" + job.srcURL + "\x00" + job.localName + "\x00" + job.weightStr + "\x00" + job.styleStr + "\x00" + job.stretchStr
}

func parseLocalFontName(v string) (string, bool) {
	lower := strings.ToLower(v)
	at := strings.Index(lower, "local(")
	if at < 0 {
		return "", false
	}
	rest := v[at+len("local("):]
	depth := 1
	var quote byte
	end := -1
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return "", false
	}
	name := strings.TrimSpace(rest[:end])
	name = strings.Trim(name, "\"'")
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	return name, true
}

func extractFontURL(v string) string {
	t, ok := css.ScanURL(v)
	if !ok {
		return ""
	}
	return css.URLPayload(t)
}
