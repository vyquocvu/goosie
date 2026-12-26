package raster

import (
	"encoding/binary"
	"image"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/vyquocvu/goosie/internal/frame"
)

const faceDPI = 72

type Glyph struct {
	Mask    *image.Alpha
	Bounds  frame.Rect
	Advance int32
	Ok      bool
	Missing bool
	Layers  []ColorLayer
}

type ColorLayer struct {
	Mask       *image.Alpha
	Bounds     frame.Rect
	Color      frame.Color
	Foreground bool
}

func (g Glyph) Bytes() int64 {
	var total int64
	if g.Mask != nil {
		total += int64(len(g.Mask.Pix))
	}
	for _, layer := range g.Layers {
		if layer.Mask != nil {
			total += int64(len(layer.Mask.Pix))
		}
	}
	return total
}

type faceKey struct {
	slot frame.FontSlot
	size int32
}

type fallbackKey struct {
	idx  int
	size int32
}

type runeRange struct {
	start rune
	end   rune
}

type runeCoverage []runeRange

type fallbackCandidate struct {
	path       string
	runeRanges runeCoverage
}

func (rc runeCoverage) contains(r rune) bool {
	i := sort.Search(len(rc), func(i int) bool {
		return rc[i].end >= r
	})
	if i < len(rc) && rc[i].start <= r {
		return true
	}
	return false
}

func parseCmapRanges(data []byte) runeCoverage {
	if len(data) < 12 {
		return nil
	}
	offsets := []int{0}
	if string(data[:4]) == "ttcf" {
		if len(data) < 12 {
			return nil
		}
		count := binary.BigEndian.Uint32(data[8:12])
		if count == 0 || count > 64 || uint64(12)+uint64(count)*4 > uint64(len(data)) {
			return nil
		}
		offsets = make([]int, 0, count)
		for i := uint32(0); i < count; i++ {
			offset := binary.BigEndian.Uint32(data[12+i*4 : 16+i*4])
			if uint64(offset)+12 <= uint64(len(data)) {
				offsets = append(offsets, int(offset))
			}
		}
	}
	var ranges []runeRange
	for _, offset := range offsets {
		ranges = append(ranges, parseSFNTCmapRangesAt(data, offset)...)
	}
	if len(ranges) == 0 {
		return nil
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].start < ranges[j].start })
	merged := make([]runeRange, 0, len(ranges))
	curr := ranges[0]
	for _, next := range ranges[1:] {
		if next.start <= curr.end+1 {
			if next.end > curr.end {
				curr.end = next.end
			}
		} else {
			merged = append(merged, curr)
			curr = next
		}
	}
	merged = append(merged, curr)
	return runeCoverage(merged)
}

func parseSFNTCmapRangesAt(data []byte, offset int) []runeRange {
	if offset < 0 || offset+12 > len(data) {
		return nil
	}
	numTables := binary.BigEndian.Uint16(data[offset+4 : offset+6])
	if offset+12+int(numTables)*16 > len(data) {
		return nil
	}
	var cmapOffset, cmapLen uint32
	for i := 0; i < int(numTables); i++ {
		entry := data[offset+12+i*16 : offset+12+(i+1)*16]
		if string(entry[:4]) == "cmap" {
			cmapOffset = binary.BigEndian.Uint32(entry[8:12])
			cmapLen = binary.BigEndian.Uint32(entry[12:16])
			break
		}
	}
	if cmapOffset == 0 || int(cmapOffset+cmapLen) > len(data) {
		return nil
	}

	cmap := data[cmapOffset : cmapOffset+cmapLen]
	if len(cmap) < 4 {
		return nil
	}
	subTables := binary.BigEndian.Uint16(cmap[2:4])
	if len(cmap) < int(4+subTables*8) {
		return nil
	}

	var fmt12Offset, fmt4Offset uint32
	for i := 0; i < int(subTables); i++ {
		rec := cmap[4+i*8 : 4+(i+1)*8]
		pid := binary.BigEndian.Uint16(rec[:2])
		psid := binary.BigEndian.Uint16(rec[2:4])
		offset := binary.BigEndian.Uint32(rec[4:8])
		if int(offset+2) > len(cmap) {
			continue
		}
		format := binary.BigEndian.Uint16(cmap[offset : offset+2])
		if format == 12 && (pid == 0 || (pid == 3 && psid == 10)) {
			fmt12Offset = offset
		} else if format == 4 && (pid == 0 || (pid == 3 && psid == 1)) && fmt4Offset == 0 {
			fmt4Offset = offset
		}
	}

	var ranges []runeRange
	if fmt12Offset > 0 && int(fmt12Offset+16) <= len(cmap) {
		sub := cmap[fmt12Offset:]
		numGroups := binary.BigEndian.Uint32(sub[12:16])
		if int(16+numGroups*12) <= len(sub) {
			for i := uint32(0); i < numGroups; i++ {
				g := sub[16+i*12 : 16+(i+1)*12]
				start := binary.BigEndian.Uint32(g[:4])
				end := binary.BigEndian.Uint32(g[4:8])
				ranges = append(ranges, runeRange{start: rune(start), end: rune(end)})
			}
		}
	} else if fmt4Offset > 0 && int(fmt4Offset+14) <= len(cmap) {
		sub := cmap[fmt4Offset:]
		segCountX2 := binary.BigEndian.Uint16(sub[6:8])
		segCount := int(segCountX2 / 2)
		endCodesOffset := 14
		startCodesOffset := 14 + segCount*2 + 2
		if startCodesOffset+segCount*2 <= len(sub) {
			for i := 0; i < segCount; i++ {
				end := binary.BigEndian.Uint16(sub[endCodesOffset+i*2 : endCodesOffset+(i+1)*2])
				start := binary.BigEndian.Uint16(sub[startCodesOffset+i*2 : startCodesOffset+(i+1)*2])
				if start == 0xFFFF {
					break
				}
				ranges = append(ranges, runeRange{start: rune(start), end: rune(end)})
			}
		}
	}

	if len(ranges) == 0 {
		return nil
	}
	return ranges
}

type Fonts struct {
	mu                    sync.RWMutex
	sources               map[frame.FontSlot]*opentype.Font
	entries               map[faceKey]*faceEntry
	fbCache               map[faceKey][]*faceEntry
	custom                []*opentype.Font
	customColor           []colorFontData
	customMath            []mathScriptScales
	fallbacks             []*opentype.Font
	fbEntries             map[fallbackKey]*faceEntry
	candidateCoverage     map[string]runeCoverage
	rejectedFallbackPaths map[string]bool
	retainedFallbackPaths map[string]bool
	fallbackCandidates    []fallbackCandidate
	runeFaces             map[runeFaceKey]*faceEntry
	fallbackBytes         int64
	fallbackFilesRead     atomic.Int64
	fallbackHook          func(path string)
	missingCount          atomic.Int64
	localByName           map[string]uint16
	localData             map[string][]byte
	localFaces            []scannedLocalFont
	kernByIdx             map[uint16]kernFontData
	paltByIdx             map[uint16]paltFontData
	gsubByIdx             map[uint16]*gsubData
	shapeCache            map[shapeCacheKey]shapeResult
	pairCache             map[pairAdvanceKey]int32
	langSystemFonts       map[string]*opentype.Font
	langEntries           map[langFaceKey]*faceEntry
}

type mathScriptScales struct {
	script       float32
	scriptScript float32
	ok           bool
}

func parseMathScriptScales(data []byte) mathScriptScales {
	if len(data) < 12 {
		return mathScriptScales{}
	}
	numTables := int(binary.BigEndian.Uint16(data[4:6]))
	if numTables <= 0 || numTables > maxFontTables || len(data) < 12+numTables*16 {
		return mathScriptScales{}
	}
	for i := 0; i < numTables; i++ {
		rec := data[12+i*16:]
		if string(rec[:4]) != "MATH" {
			continue
		}
		offset := int(binary.BigEndian.Uint32(rec[8:12]))
		length := int(binary.BigEndian.Uint32(rec[12:16]))
		if offset < 0 || length < 6 || offset+length > len(data) {
			return mathScriptScales{}
		}
		constantsAt := offset + int(binary.BigEndian.Uint16(data[offset+4:offset+6]))
		if constantsAt < offset || constantsAt+4 > offset+length {
			return mathScriptScales{}
		}
		return mathScriptScales{
			script:       float32(int16(binary.BigEndian.Uint16(data[constantsAt:]))) / 100,
			scriptScript: float32(int16(binary.BigEndian.Uint16(data[constantsAt+2:]))) / 100,
			ok:           true,
		}
	}
	return mathScriptScales{}
}

func (f *Fonts) MathScriptScales(idx uint16) (float32, float32, bool) {
	if idx == 0 {
		return 0, 0, false
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	if int(idx-1) >= len(f.customMath) {
		return 0, 0, false
	}
	scales := f.customMath[idx-1]
	return scales.script, scales.scriptScript, scales.ok
}

type scannedLocalFont struct {
	family string
	weight int
	italic bool
	path   string
	names  []string
	idx    uint16
}

type pairAdvanceKey struct {
	idx       uint16
	size      int32
	prev, cur rune
}

type langFaceKey struct {
	path string
	size int32
}

func fontNameKeys(data []byte) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, name := range sfntNameStrings(data) {
		add(name)
	}
	return out
}

func sfntNameStrings(data []byte) []string {
	if len(data) < 12 {
		return nil
	}
	var offsets []int
	if string(data[:4]) == "ttcf" {
		count := binary.BigEndian.Uint32(data[8:12])
		if count == 0 || count > 64 || uint64(12)+uint64(count)*4 > uint64(len(data)) {
			return nil
		}
		for i := uint32(0); i < count; i++ {
			offsets = append(offsets, int(binary.BigEndian.Uint32(data[12+i*4:16+i*4])))
		}
	} else {
		offsets = []int{0}
	}
	var out []string
	for _, base := range offsets {
		if base < 0 || base+12 > len(data) {
			continue
		}
		numTables := int(binary.BigEndian.Uint16(data[base+4 : base+6]))
		for t := 0; t < numTables; t++ {
			rec := base + 12 + t*16
			if rec+16 > len(data) {
				break
			}
			if string(data[rec:rec+4]) != "name" {
				continue
			}
			tableOff := int(binary.BigEndian.Uint32(data[rec+8 : rec+12]))
			tableLen := int(binary.BigEndian.Uint32(data[rec+12 : rec+16]))
			if tableOff < 0 || tableOff+6 > len(data) || tableLen < 6 {
				continue
			}
			count := int(binary.BigEndian.Uint16(data[tableOff+2 : tableOff+4]))
			storage := tableOff + int(binary.BigEndian.Uint16(data[tableOff+4:tableOff+6]))
			for i := 0; i < count; i++ {
				r := tableOff + 6 + i*12
				if r+12 > len(data) {
					break
				}
				nameID := binary.BigEndian.Uint16(data[r+6 : r+8])
				if nameID != 1 && nameID != 4 && nameID != 6 && nameID != 16 {
					continue
				}
				length := int(binary.BigEndian.Uint16(data[r+8 : r+10]))
				off := storage + int(binary.BigEndian.Uint16(data[r+10:r+12]))
				if off < 0 || off+length > len(data) {
					continue
				}
				raw := data[off : off+length]
				platform := binary.BigEndian.Uint16(data[r : r+2])
				if platform == 3 || platform == 0 {
					runes := make([]rune, 0, len(raw)/2)
					for j := 0; j+2 <= len(raw); j += 2 {
						runes = append(runes, rune(binary.BigEndian.Uint16(raw[j:j+2])))
					}
					out = append(out, string(runes))
				} else {
					out = append(out, string(raw))
				}
			}
		}
	}
	return out
}

func (f *Fonts) LocalFont(name string) (uint16, bool) {
	if f == nil {
		return 0, false
	}
	key := strings.ToLower(strings.Trim(strings.TrimSpace(name), "\"'"))
	if key == "" {
		return 0, false
	}
	f.mu.RLock()
	idx, ok := f.localByName[key]
	data := f.localData[key]
	var facePath string
	for i := range f.localFaces {
		for _, n := range f.localFaces[i].names {
			if n == key {
				facePath = f.localFaces[i].path
				break
			}
		}
		if facePath != "" {
			break
		}
	}
	f.mu.RUnlock()
	if ok {
		return idx, true
	}
	if len(data) == 0 && facePath != "" {
		data, _ = os.ReadFile(facePath)
	}
	if len(data) == 0 {
		return 0, false
	}
	newIdx, err := f.Register(data)
	if err != nil {
		return 0, false
	}
	return newIdx, true
}

func (f *Fonts) AliasFontName(name string, idx uint16) {
	if f == nil || idx == 0 {
		return
	}
	key := strings.ToLower(strings.Trim(strings.TrimSpace(name), "\"'"))
	if key == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.localByName == nil {
		f.localByName = map[string]uint16{}
	}
	f.localByName[key] = idx
	f.runeFaces = nil
}

func (f *Fonts) customIdxByNameLocked(name string) uint16 {
	key := strings.ToLower(strings.Trim(strings.TrimSpace(name), "\"'"))
	if key == "" {
		return 0
	}
	if idx, ok := f.localByName[key]; ok {
		return idx
	}
	data := f.localData[key]
	if len(data) == 0 {
		return 0
	}
	parsed, err := parseFontData(data)
	if err != nil {
		return 0
	}
	decoded, _ := decodeFontData(data)
	f.custom = append(f.custom, parsed)
	f.customColor = append(f.customColor, parseColorFontData(decoded))
	f.customMath = append(f.customMath, parseMathScriptScales(decoded))
	idx := uint16(len(f.custom))
	if f.localByName == nil {
		f.localByName = map[string]uint16{}
	}
	f.localByName[key] = idx
	for _, alias := range fontNameKeys(data) {
		f.localByName[alias] = idx
	}
	f.runeFaces = nil
	f.fbCache = map[faceKey][]*faceEntry{}
	return idx
}

func slotPrimaryLang(slot frame.FontSlot) string {
	lang := strings.ToLower(strings.TrimSpace(slot.Lang))
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i]
	}
	return lang
}

func localizedRune(slot frame.FontSlot, r rune) rune {
	switch slotPrimaryLang(slot) {
	case "tr", "az":
		if r == 'i' || r == 'I' {
			return 'ı'
		}
	}
	return r
}

type faceEntry struct {
	face    font.Face
	glyphs  map[glyphMaskKey]Glyph
	missing map[rune]struct{}
	adv     map[rune]int32
	advMiss map[rune]struct{}
}

type glyphMaskKey struct {
	r   rune
	sub int32
}

const MaxFallbackFontBytes = 4 * 1024 * 1024

const MaxParsedFallbackFonts = 2

const systemFontDir = "/System/Library/Fonts/Supplemental"

const hiraginoSansW0Path = "/System/Library/Fonts/ヒラギノ角ゴシック W0.ttc"

var systemFontFiles = []struct {
	slot frame.FontSlot
	file string
}{
	{frame.FontSlot{Family: frame.FontTimes}, "Times New Roman.ttf"},
	{frame.FontSlot{Family: frame.FontTimes, Bold: true}, "Times New Roman Bold.ttf"},
	{frame.FontSlot{Family: frame.FontTimes, Italic: true}, "Times New Roman Italic.ttf"},
	{frame.FontSlot{Family: frame.FontTimes, Bold: true, Italic: true}, "Times New Roman Bold Italic.ttf"},
	{frame.FontSlot{Family: frame.FontArial}, "Arial.ttf"},
	{frame.FontSlot{Family: frame.FontArial, Bold: true}, "Arial Bold.ttf"},
	{frame.FontSlot{Family: frame.FontArial, Italic: true}, "Arial Italic.ttf"},
	{frame.FontSlot{Family: frame.FontArial, Bold: true, Italic: true}, "Arial Bold Italic.ttf"},
	{frame.FontSlot{Family: frame.FontCourier}, "Courier New.ttf"},
	{frame.FontSlot{Family: frame.FontCourier, Bold: true}, "Courier New Bold.ttf"},
	{frame.FontSlot{Family: frame.FontCourier, Italic: true}, "Courier New Italic.ttf"},
	{frame.FontSlot{Family: frame.FontCourier, Bold: true, Italic: true}, "Courier New Bold Italic.ttf"},
	{frame.FontSlot{Family: frame.FontGeorgia}, "Georgia.ttf"},
	{frame.FontSlot{Family: frame.FontGeorgia, Bold: true}, "Georgia Bold.ttf"},
	{frame.FontSlot{Family: frame.FontGeorgia, Italic: true}, "Georgia Italic.ttf"},
	{frame.FontSlot{Family: frame.FontGeorgia, Bold: true, Italic: true}, "Georgia Bold Italic.ttf"},
	{frame.FontSlot{Family: frame.FontVerdana}, "Verdana.ttf"},
	{frame.FontSlot{Family: frame.FontVerdana, Bold: true}, "Verdana Bold.ttf"},
	{frame.FontSlot{Family: frame.FontVerdana, Italic: true}, "Verdana Italic.ttf"},
	{frame.FontSlot{Family: frame.FontVerdana, Bold: true, Italic: true}, "Verdana Bold Italic.ttf"},
}

var systemFontCollections = []struct {
	slot frame.FontSlot
	path string
	idx  int
}{
	{frame.FontSlot{Family: frame.FontHelvetica}, "/System/Library/Fonts/Helvetica.ttc", 0},
	{frame.FontSlot{Family: frame.FontHelvetica, Bold: true}, "/System/Library/Fonts/Helvetica.ttc", 1},
	{frame.FontSlot{Family: frame.FontHelvetica, Italic: true}, "/System/Library/Fonts/Helvetica.ttc", 2},
	{frame.FontSlot{Family: frame.FontHelvetica, Bold: true, Italic: true}, "/System/Library/Fonts/Helvetica.ttc", 3},
	{frame.FontSlot{Family: frame.FontHelvetica, Light: true}, "/System/Library/Fonts/Helvetica.ttc", 4},
	{frame.FontSlot{Family: frame.FontHelvetica, Light: true, Italic: true}, "/System/Library/Fonts/Helvetica.ttc", 5},
}

var systemFallbackCandidates = []fallbackCandidate{
	{path: "/System/Library/Fonts/CJKSymbolsFallback.ttc"},
	{
		path: hiraginoSansW0Path,
		runeRanges: runeCoverage{
			{start: 0x2600, end: 0x26FF},
			{start: 0x2E80, end: 0x2FDF},
			{start: 0x3007, end: 0x3007},
			{start: 0x3400, end: 0x4DBF},
			{start: 0x4E00, end: 0x9FFF},
			{start: 0xF900, end: 0xFAFF},
			{start: 0x20000, end: 0x2A6DF},
			{start: 0x2A700, end: 0x2B73F},
			{start: 0x2B740, end: 0x2B81F},
			{start: 0x2B820, end: 0x2CEAF},
			{start: 0x2CEB0, end: 0x2EBEF},
			{start: 0x2EBF0, end: 0x2EE5F},
			{start: 0x2F800, end: 0x2FA1F},
			{start: 0x30000, end: 0x3134F},
			{start: 0x31350, end: 0x323AF},
			{start: 0x323B0, end: 0x33479},
		},
	},
	{path: "/System/Library/Fonts/Apple Symbols.ttf"},
	{path: "/System/Library/Fonts/ZapfDingbats.ttf"},
	{path: "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"},
	{path: "/usr/share/fonts/dejavu/DejaVuSans.ttf"},
	{path: "/usr/share/fonts/truetype/noto/NotoSansSymbols2-Regular.ttf"},
	{path: "/usr/share/fonts/truetype/noto/NotoSansSymbols-Regular.ttf"},
	{path: "/usr/share/fonts/noto/NotoSansSymbols2-Regular.ttf"},
	{path: "/usr/share/fonts/noto/NotoSansSymbols-Regular.ttf"},
	{path: "/usr/share/fonts/opentype/noto/NotoSansSymbols2-Regular.otf"},
	{path: "/usr/share/fonts/truetype/freefont/FreeSans.ttf"},
	{path: "/System/Library/Fonts/Supplemental/Arial Unicode.ttf"},
	{path: "/Library/Fonts/Arial Unicode.ttf"},
}

func NewFonts() (*Fonts, error) {
	f, err := NewEmbeddedFonts()
	if err != nil {
		return nil, err
	}
	if systemFontsDisabled() {
		return f, nil
	}
	for _, sf := range systemFontFiles {
		data, err := os.ReadFile(systemFontDir + "/" + sf.file)
		if err != nil {
			continue
		}
		parsed, err := parseFontData(data)
		if err != nil {
			continue
		}
		f.sources[sf.slot] = parsed
		if f.localData == nil {
			f.localData = map[string][]byte{}
		}
		for _, key := range fontNameKeys(data) {
			f.localData[key] = data
		}
	}
	collections := map[string]*opentype.Collection{}
	for _, sc := range systemFontCollections {
		col, ok := collections[sc.path]
		if !ok {
			data, err := os.ReadFile(sc.path)
			if err != nil {
				continue
			}
			decoded, err := decodeFontData(data)
			if err != nil {
				continue
			}
			col, err = opentype.ParseCollection(decoded)
			if err != nil {
				continue
			}
			collections[sc.path] = col
		}
		if sc.idx >= col.NumFonts() {
			continue
		}
		parsed, err := col.Font(sc.idx)
		if err != nil {
			continue
		}
		f.sources[sc.slot] = parsed
	}
	f.scanLocalFonts()
	return f, nil
}

func (f *Fonts) scanLocalFonts() {
	dirs := []string{"/Library/Fonts"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, home+"/Library/Fonts")
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if len(f.localFaces) >= 512 {
				return
			}
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			lower := strings.ToLower(name)
			if !strings.HasSuffix(lower, ".ttf") && !strings.HasSuffix(lower, ".otf") {
				continue
			}
			info, err := entry.Info()
			if err != nil || info.Size() <= 0 || info.Size() > 32<<20 {
				continue
			}
			path := dir + "/" + name
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			offsets := sfntOffsets(data)
			if len(offsets) == 0 {
				continue
			}
			family := sfntFamilyName(data, offsets[0])
			if family == "" {
				continue
			}
			weight, italic := sfntWeightItalic(data, offsets[0])
			f.localFaces = append(f.localFaces, scannedLocalFont{
				family: family,
				weight: weight,
				italic: italic,
				path:   path,
				names:  fontNameKeys(data),
			})
		}
	}
}

func (f *Fonts) LocalFontFaces() []frame.LocalFontFace {
	if f == nil {
		return nil
	}
	f.mu.RLock()
	pending := make([]int, 0)
	for i := range f.localFaces {
		if f.localFaces[i].idx == 0 {
			pending = append(pending, i)
		}
	}
	f.mu.RUnlock()
	for _, i := range pending {
		f.mu.RLock()
		path := f.localFaces[i].path
		f.mu.RUnlock()
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		idx, err := f.Register(data)
		if err != nil {
			continue
		}
		f.mu.Lock()
		f.localFaces[i].idx = idx
		f.mu.Unlock()
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]frame.LocalFontFace, 0, len(f.localFaces))
	for _, face := range f.localFaces {
		if face.idx == 0 {
			continue
		}
		out = append(out, frame.LocalFontFace{Family: face.family, Weight: face.weight, Italic: face.italic, Idx: face.idx})
	}
	return out
}

func NewEmbeddedFonts() (*Fonts, error) {
	regular, err := parseFontData(goregular.TTF)
	if err != nil {
		return nil, err
	}
	bold, err := parseFontData(gobold.TTF)
	if err != nil {
		return nil, err
	}
	return &Fonts{
		sources: map[frame.FontSlot]*opentype.Font{
			{}:           regular,
			{Bold: true}: bold,
		},
		entries:               map[faceKey]*faceEntry{},
		fbCache:               map[faceKey][]*faceEntry{},
		fbEntries:             map[fallbackKey]*faceEntry{},
		candidateCoverage:     map[string]runeCoverage{},
		rejectedFallbackPaths: map[string]bool{},
		retainedFallbackPaths: map[string]bool{},
	}, nil
}

func (f *Fonts) AddFallback(font *opentype.Font) {
	if font == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fallbacks = append(f.fallbacks, font)
	f.fbCache = map[faceKey][]*faceEntry{}
	f.runeFaces = nil
}

func (f *Fonts) fallbackFaceLocked(idx int, size int32, src *opentype.Font) *faceEntry {
	if size <= 0 || src == nil {
		return nil
	}
	k := fallbackKey{idx: idx, size: size}
	if e, ok := f.fbEntries[k]; ok {
		return e
	}
	face, err := opentype.NewFace(src, &opentype.FaceOptions{
		Size:    float64(size),
		DPI:     faceDPI,
		Hinting: font.HintingNone,
	})
	if err != nil {
		return nil
	}
	e := &faceEntry{
		face:    face,
		glyphs:  map[glyphMaskKey]Glyph{},
		missing: map[rune]struct{}{},
		adv:     map[rune]int32{},
		advMiss: map[rune]struct{}{},
	}
	if f.fbEntries == nil {
		f.fbEntries = map[fallbackKey]*faceEntry{}
	}
	f.fbEntries[k] = e
	return e
}

func (f *Fonts) admitAndRetainFallbackLocked(path string, data []byte, size int32, r rune) *faceEntry {
	if len(f.fallbacks) >= MaxParsedFallbackFonts {
		return nil
	}
	var parsed *opentype.Font
	var face font.Face
	decoded, err := decodeFontData(data)
	if err != nil {
		f.rejectedFallbackPaths[path] = true
		return nil
	}
	if len(decoded) >= 4 && string(decoded[:4]) == "ttcf" {
		collection, err := opentype.ParseCollection(decoded)
		if err != nil {
			f.rejectedFallbackPaths[path] = true
			return nil
		}
		for i := 0; i < collection.NumFonts(); i++ {
			candidate, err := collection.Font(i)
			if err != nil {
				continue
			}
			candidateFace, err := opentype.NewFace(candidate, &opentype.FaceOptions{
				Size: float64(size), DPI: faceDPI, Hinting: font.HintingNone,
			})
			if err == nil && HasGlyph(candidateFace, r) {
				parsed, face = candidate, candidateFace
				break
			}
		}
	} else {
		candidate, err := opentype.Parse(decoded)
		if err != nil {
			f.rejectedFallbackPaths[path] = true
			return nil
		}
		candidateFace, err := opentype.NewFace(candidate, &opentype.FaceOptions{
			Size: float64(size), DPI: faceDPI, Hinting: font.HintingNone,
		})
		if err == nil && HasGlyph(candidateFace, r) {
			parsed, face = candidate, candidateFace
		}
	}
	if parsed == nil || face == nil {
		f.rejectedFallbackPaths[path] = true
		return nil
	}

	idx := len(f.fallbacks)
	f.fallbacks = append(f.fallbacks, parsed)
	f.retainedFallbackPaths[path] = true
	f.runeFaces = nil
	f.fallbackBytes += int64(len(data))

	e := &faceEntry{
		face:    face,
		glyphs:  map[glyphMaskKey]Glyph{},
		missing: map[rune]struct{}{},
		adv:     map[rune]int32{},
		advMiss: map[rune]struct{}{},
	}
	if f.fbEntries == nil {
		f.fbEntries = map[fallbackKey]*faceEntry{}
	}
	f.fbEntries[fallbackKey{idx: idx, size: size}] = e
	f.fbCache = map[faceKey][]*faceEntry{}
	return e
}

func (f *Fonts) lazyFallbackForRuneLocked(r rune, size int32) *faceEntry {
	if size <= 0 || systemFontsDisabled() {
		return nil
	}
	if isDefaultIgnorable(r) {
		return nil
	}
	if f.candidateCoverage == nil {
		f.candidateCoverage = make(map[string]runeCoverage)
	}
	if f.rejectedFallbackPaths == nil {
		f.rejectedFallbackPaths = make(map[string]bool)
	}
	if f.retainedFallbackPaths == nil {
		f.retainedFallbackPaths = make(map[string]bool)
	}

	candidates := f.fallbackCandidates
	if len(candidates) == 0 {
		candidates = systemFallbackCandidates
	}

	for _, candidate := range candidates {
		path := candidate.path
		if len(candidate.runeRanges) > 0 && !candidate.runeRanges.contains(r) {
			continue
		}
		if f.retainedFallbackPaths[path] {
			continue
		}
		if f.rejectedFallbackPaths[path] {
			continue
		}

		if cov, ok := f.candidateCoverage[path]; ok {
			if !cov.contains(r) {
				continue
			}
			if len(f.fallbacks) >= MaxParsedFallbackFonts {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				f.rejectedFallbackPaths[path] = true
				continue
			}
			if e := f.admitAndRetainFallbackLocked(path, data, size, r); e != nil {
				return e
			}
			continue
		}

		if f.fallbackHook != nil {
			f.fallbackHook(path)
		}

		st, err := os.Stat(path)
		if err != nil {
			f.rejectedFallbackPaths[path] = true
			continue
		}
		if st.Size() <= 0 || st.Size() > MaxFallbackFontBytes {
			f.rejectedFallbackPaths[path] = true
			continue
		}

		f.fallbackFilesRead.Add(1)

		data, err := os.ReadFile(path)
		if err != nil {
			f.rejectedFallbackPaths[path] = true
			continue
		}

		cov := parseCmapRanges(data)
		f.candidateCoverage[path] = cov

		if cov != nil && !cov.contains(r) {
			continue
		}

		if e := f.admitAndRetainFallbackLocked(path, data, size, r); e != nil {
			return e
		}
	}
	return nil
}

func (f *Fonts) FallbackFilesRead() int64 {
	return f.fallbackFilesRead.Load()
}

func (f *Fonts) FallbackFontsCount() int {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return len(f.fallbacks)
}

func (f *Fonts) FallbackBytes() int64 {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.fallbackBytes
}

func (f *Fonts) SetFallbackCandidates(paths []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runeFaces = nil
	if len(paths) == 0 {
		f.fallbackCandidates = nil
		return
	}
	f.fallbackCandidates = make([]fallbackCandidate, len(paths))
	for i, path := range paths {
		f.fallbackCandidates[i].path = path
	}
}

func (f *Fonts) SetFallbackHook(fn func(path string)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fallbackHook = fn
}

func (f *Fonts) Register(data []byte) (uint16, error) {
	decoded, err := decodeFontData(data)
	if err != nil {
		return 0, err
	}
	parsed, err := opentype.Parse(decoded)
	if err != nil {
		return 0, err
	}
	kern := parseKernData(decoded)
	palt := parsePaltData(decoded)
	gsub := parseGSUBData(decoded)
	colorData := parseColorFontData(decoded)
	mathScales := parseMathScriptScales(decoded)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.custom = append(f.custom, parsed)
	f.customColor = append(f.customColor, colorData)
	f.customMath = append(f.customMath, mathScales)
	f.runeFaces = nil
	idx := uint16(len(f.custom))
	if !kern.empty() {
		if f.kernByIdx == nil {
			f.kernByIdx = map[uint16]kernFontData{}
		}
		f.kernByIdx[idx] = kern
	}
	if !palt.empty() {
		if f.paltByIdx == nil {
			f.paltByIdx = map[uint16]paltFontData{}
		}
		f.paltByIdx[idx] = palt
	}
	if gsub != nil {
		if f.gsubByIdx == nil {
			f.gsubByIdx = map[uint16]*gsubData{}
		}
		f.gsubByIdx[idx] = gsub
	}
	if f.localByName == nil {
		f.localByName = map[string]uint16{}
	}
	for _, key := range fontNameKeys(data) {
		f.localByName[key] = idx
	}
	return idx, nil
}

func systemFontsDisabled() bool {
	switch strings.ToLower(os.Getenv("GOOSIE_SYSTEM_FONTS")) {
	case "0", "off", "no", "false":
		return true
	}
	return false
}

func slotScaledSize(size int32, slot frame.FontSlot) int32 {
	if !slot.SizeAdjustSet || slot.SizeAdjust == 1 {
		return size
	}
	if slot.SizeAdjust <= 0 {
		return 0
	}
	v := int32(float32(size)*slot.SizeAdjust + 0.5)
	if v < 1 {
		v = 1
	}
	return v
}

func (f *Fonts) Face(size int32, slot frame.FontSlot) font.Face {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if e := f.faceLocked(size, slot); e != nil {
		return e.face
	}
	return nil
}

func (f *Fonts) faceLocked(size int32, slot frame.FontSlot) *faceEntry {
	size = slotScaledSize(size, slot)
	if size <= 0 {
		return nil
	}
	slot, src := f.resolveLocked(slot)
	if src == nil {
		return nil
	}
	k := faceKey{slot: slot, size: size}
	if e, ok := f.entries[k]; ok {
		return e
	}
	face, err := opentype.NewFace(src, &opentype.FaceOptions{
		Size:    float64(size),
		DPI:     faceDPI,
		Hinting: font.HintingNone,
	})
	if err != nil {
		return nil
	}
	e := &faceEntry{face: face, glyphs: map[glyphMaskKey]Glyph{}, missing: map[rune]struct{}{}, adv: map[rune]int32{}, advMiss: map[rune]struct{}{}}
	f.entries[k] = e
	f.fbCache = map[faceKey][]*faceEntry{}
	return e
}

func (f *Fonts) resolveLocked(slot frame.FontSlot) (frame.FontSlot, *opentype.Font) {
	var src *opentype.Font
	if slot.CustomIdx != 0 && int(slot.CustomIdx-1) < len(f.custom) {
		src = f.custom[slot.CustomIdx-1]
	} else {
		lookup := frame.FontSlot{Family: slot.Family, Bold: slot.Bold, Italic: slot.Italic, Light: slot.Light}
		src = f.sources[lookup]
		if src == nil && lookup.Italic {
			lookup.Italic = false
			src = f.sources[lookup]
		}
		if src == nil && lookup.Light {
			lookup.Light = false
			src = f.sources[lookup]
		}
		if src == nil {
			lookup = frame.FontSlot{Bold: slot.Bold}
			src = f.sources[lookup]
		}
		slot.Family = lookup.Family
		slot.Italic = lookup.Italic
		slot.Light = lookup.Light
	}
	return slot, src
}

func (f *Fonts) lookupLocked(size int32, slot frame.FontSlot) *faceEntry {
	size = slotScaledSize(size, slot)
	if size <= 0 {
		return nil
	}
	slot, src := f.resolveLocked(slot)
	if src == nil {
		return nil
	}
	return f.entries[faceKey{slot: slot, size: size}]
}

func (f *Fonts) fallbackLocked(size int32, slot frame.FontSlot) []*faceEntry {
	k := faceKey{slot: slot, size: size}
	if fb, ok := f.fbCache[k]; ok {
		return fb
	}
	var out []*faceEntry
	if fb := f.faceLocked(size, frame.FontSlot{Bold: slot.Bold}); fb != nil {
		out = append(out, fb)
	}
	slots := make([]frame.FontSlot, 0, len(f.sources))
	for s := range f.sources {
		if s == slot || s == (frame.FontSlot{Bold: slot.Bold}) {
			continue
		}
		slots = append(slots, s)
	}
	sort.Slice(slots, func(i, j int) bool {
		a, b := slots[i], slots[j]
		if a.Family != b.Family {
			return a.Family < b.Family
		}
		if a.Bold != b.Bold {
			return b.Bold
		}
		if a.Italic != b.Italic {
			return a.Italic
		}
		return a.Light && !b.Light
	})
	for _, s := range slots {
		fb := f.faceLocked(size, s)
		if fb == nil {
			continue
		}
		seen := false
		for _, e := range out {
			if e == fb {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, fb)
		}
	}
	for i, fbSrc := range f.fallbacks {
		fb := f.fallbackFaceLocked(i, size, fbSrc)
		if fb == nil {
			continue
		}
		seen := false
		for _, e := range out {
			if e == fb {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, fb)
		}
	}
	f.fbCache[k] = out
	return out
}

func isHanRune(r rune) bool {
	return (r >= 0x3400 && r <= 0x4DBF) || (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0xF900 && r <= 0xFAFF) || (r >= 0x20000 && r <= 0x2FA1F)
}

func isKanaRune(r rune) bool {
	return (r >= 0x3040 && r <= 0x30FF) || (r >= 0x31F0 && r <= 0x31FF) ||
		(r >= 0xFF66 && r <= 0xFF9D)
}

func isArabicScriptRune(r rune) bool {
	return (r >= 0x0600 && r <= 0x06FF) || (r >= 0x0750 && r <= 0x077F) ||
		(r >= 0x08A0 && r <= 0x08FF) || (r >= 0xFB50 && r <= 0xFDFF) ||
		(r >= 0xFE70 && r <= 0xFEFF)
}

func loadLangSystemFont(path string, size int32, r rune, search bool) (*opentype.Font, string) {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, ""
	}
	if len(data) >= 4 && string(data[:4]) == "ttcf" {
		collection, err := opentype.ParseCollection(data)
		if err != nil {
			return nil, ""
		}
		if search {
			for i := 0; i < collection.NumFonts(); i++ {
				candidate, err := collection.Font(i)
				if err != nil {
					continue
				}
				face, err := opentype.NewFace(candidate, &opentype.FaceOptions{
					Size: float64(size), DPI: faceDPI, Hinting: font.HintingNone,
				})
				if err == nil && HasGlyph(face, r) {
					return candidate, path + "#" + string(rune('0'+i))
				}
			}
			return nil, ""
		}
		if collection.NumFonts() == 0 {
			return nil, ""
		}
		parsed, err := collection.Font(0)
		if err != nil {
			return nil, ""
		}
		return parsed, path + "#0"
	}
	parsed, err := parseFontData(data)
	if err != nil {
		return nil, ""
	}
	return parsed, path + "#0"
}

func (f *Fonts) systemLangFaceLocked(size int32, slot frame.FontSlot, r rune) *faceEntry {
	if size <= 0 || systemFontsDisabled() {
		return nil
	}
	lang := slotPrimaryLang(slot)
	path := ""
	search := false
	switch {
	case lang == "ja" && (isHanRune(r) || isKanaRune(r)):
		path = hiraginoSansW0Path
		search = true
	case lang == "zh" && isHanRune(r):
		path = "/System/Library/Fonts/Hiragino Sans GB.ttc"
	case isArabicScriptRune(r) && lang == "ur":
		path = "/System/Library/Fonts/NotoNastaliq.ttc"
	case isArabicScriptRune(r):
		switch lang {
		case "", "ar", "fa", "ps", "sd", "ug", "ku", "ckb", "bal", "ha", "so":
			path = "/System/Library/Fonts/GeezaPro.ttc"
		}
	}
	if path == "" {
		return nil
	}
	if f.langSystemFonts == nil {
		f.langSystemFonts = map[string]*opentype.Font{}
	}
	if f.langEntries == nil {
		f.langEntries = map[langFaceKey]*faceEntry{}
	}
	cacheKey := path
	if search {
		cacheKey = path + "#search"
	}
	parsed, ok := f.langSystemFonts[cacheKey]
	faceKeyPath := cacheKey
	if !ok {
		var key string
		parsed, key = loadLangSystemFont(path, size, r, search)
		if parsed == nil {
			return nil
		}
		f.langSystemFonts[cacheKey] = parsed
		faceKeyPath = key
	}
	k := langFaceKey{path: faceKeyPath, size: size}
	if e, ok := f.langEntries[k]; ok {
		return e
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{
		Size: float64(size), DPI: faceDPI, Hinting: font.HintingNone,
	})
	if err != nil {
		return nil
	}
	e := &faceEntry{
		face:    face,
		glyphs:  map[glyphMaskKey]Glyph{},
		missing: map[rune]struct{}{},
		adv:     map[rune]int32{},
		advMiss: map[rune]struct{}{},
	}
	f.langEntries[k] = e
	return e
}

var namedFamilySlots = map[string]frame.FontFamily{
	"arial":            frame.FontArial,
	"helvetica":        frame.FontHelvetica,
	"helvetica neue":   frame.FontHelvetica,
	"times":            frame.FontTimes,
	"times new roman":  frame.FontTimes,
	"liberation serif": frame.FontTimes,
	"liberation sans":  frame.FontArial,
	"dejavu sans":      frame.FontArial,
	"dejavu serif":     frame.FontTimes,
	"courier":          frame.FontCourier,
	"courier new":      frame.FontCourier,
	"menlo":            frame.FontCourier,
	"consolas":         frame.FontCourier,
	"georgia":          frame.FontGeorgia,
	"verdana":          frame.FontVerdana,
	"tahoma":           frame.FontVerdana,
	"segoe ui":         frame.FontArial,
}

func (f *Fonts) namedFallbackLocked(size int32, slot frame.FontSlot, name string, r rune) *faceEntry {
	name = strings.ToLower(strings.Trim(strings.TrimSpace(name), "\"'"))
	if name == "" {
		return nil
	}
	styled := frame.FontSlot{Family: frame.FontArial, Bold: slot.Bold, Italic: slot.Italic, Light: slot.Light}
	switch name {
	case "system-ui", "-apple-system", "blinkmacsystemfont", "ui-sans-serif", "applesystemuisansserif":
		if e := f.systemLangFaceLocked(size, slot, r); e != nil {
			return e
		}
		return f.faceLocked(size, styled)
	case "serif":
		styled.Family = frame.FontTimes
		return f.faceLocked(size, styled)
	case "sans-serif":
		return f.faceLocked(size, styled)
	case "monospace", "ui-monospace", "applesystemuimonospace":
		styled.Family = frame.FontCourier
		return f.faceLocked(size, styled)
	case "cursive", "fantasy", "ui-rounded", "applesystemuirounded":
		styled.Family = frame.FontGeorgia
		return f.faceLocked(size, styled)
	case "ui-serif", "applesystemuiserif":
		styled.Family = frame.FontGeorgia
		return f.faceLocked(size, styled)
	case "math", "emoji", "fangsong":
		styled.Family = frame.FontTimes
		return f.faceLocked(size, styled)
	}
	if fam, ok := namedFamilySlots[name]; ok {
		styled.Family = fam
		return f.faceLocked(size, styled)
	}
	if idx := f.customIdxByNameLocked(name); idx != 0 {
		if idx == slot.CustomIdx {
			return nil
		}
		return f.faceLocked(size, frame.FontSlot{CustomIdx: idx, Bold: slot.Bold, Italic: slot.Italic, Light: slot.Light})
	}
	return nil
}

func (f *Fonts) fallbackForRuneLocked(size int32, slot frame.FontSlot, r rune) []*faceEntry {
	var out []*faceEntry
	seen := map[*faceEntry]bool{}
	add := func(e *faceEntry) {
		if e != nil && !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	if slot.Fallbacks != "" {
		for _, name := range strings.Split(slot.Fallbacks, ",") {
			add(f.namedFallbackLocked(size, slot, name, r))
		}
	}
	for _, e := range f.fallbackLocked(size, slot) {
		add(e)
	}
	return out
}

func isDefaultIgnorable(r rune) bool {
	return (r >= 0xFE00 && r <= 0xFE0F) ||
		(r >= 0xE0100 && r <= 0xE01EF) ||
		r == 0x00AD || r == 0x200B || r == 0x200C || r == 0x200D ||
		r == 0x200E || r == 0x200F || r == 0xFEFF
}

func tofuAdvanceFixed(size int32) int32 {
	if size <= 0 {
		return 0
	}
	return size << 6
}

func tofuGlyph(size int32) Glyph {
	if size <= 0 {
		return Glyph{}
	}
	adv := size
	w := (size * 3) / 4
	if w < 2 {
		w = 2
	}
	pad := (adv - w) / 2
	top := -size
	if top >= 0 {
		top = -1
	}
	bottom := size / 8
	if bottom <= 0 {
		bottom = 1
	}
	h := bottom - top
	if h < 2 {
		h = 2
	}
	bounds := frame.Rect4(pad, top, pad+w, bottom)
	m := image.NewAlpha(image.Rect(0, 0, int(w), int(h)))
	stroke := int32(1)
	if size >= 32 {
		stroke = size / 16
	}
	for y := 0; y < int(h); y++ {
		row := m.Pix[y*m.Stride : y*m.Stride+int(w)]
		for x := 0; x < int(w); x++ {
			if x < int(stroke) || x >= int(w)-int(stroke) || y < int(stroke) || y >= int(h)-int(stroke) {
				row[x] = 0xFF
			}
		}
	}
	return Glyph{
		Mask:    m,
		Bounds:  bounds,
		Advance: adv,
		Ok:      true,
		Missing: true,
	}
}

func synthShiftPx(size int32, position string) int32 {
	switch position {
	case "sub":
		return size * 20 / 100
	case "super":
		return -size * 35 / 100
	}
	return 0
}

func synthScaledSize(size int32) int32 {
	scaled := size * 65 / 100
	if scaled < 1 {
		scaled = 1
	}
	return scaled
}

func (f *Fonts) presentationFaceLocked(size int32, slot frame.FontSlot, r rune) (*faceEntry, uint16, bool) {
	if !frame.IsEmojiCodepoint(r) {
		return nil, 0, false
	}
	pres := slot.VariantEmoji
	if pres != "text" && pres != "emoji" {
		if frame.DefaultEmojiPresentation(r) {
			pres = "emoji"
		} else {
			pres = "text"
		}
	}
	primary := f.faceLocked(size, slot)
	if primary == nil {
		return nil, 0, false
	}
	customColorFont := func(idx uint16) bool {
		return idx != 0 && int(idx-1) < len(f.customColor) && int(idx-1) < len(f.custom) && !f.customColor[idx-1].empty()
	}
	customFace := func(idx uint16) *faceEntry {
		return f.faceLocked(size, frame.FontSlot{CustomIdx: idx, Bold: slot.Bold, Italic: slot.Italic, Light: slot.Light})
	}
	customByName := func(name string) uint16 {
		return f.customIdxByNameLocked(strings.ToLower(strings.Trim(strings.TrimSpace(name), "\"'")))
	}
	if pres == "emoji" {
		if customColorFont(slot.CustomIdx) {
			return nil, 0, false
		}
		if slot.CustomIdx != 0 && slot.Fallbacks != "" {
			for _, name := range strings.Split(slot.Fallbacks, ",") {
				idx := customByName(name)
				if idx == 0 || idx == slot.CustomIdx || !customColorFont(idx) {
					continue
				}
				if e := customFace(idx); e != nil && HasGlyph(e.face, r) {
					return e, idx, true
				}
			}
		}
		primaryGlyph := renderGlyph(primary.face, r, 0)
		visible := func(e *faceEntry) bool {
			if e == nil || e == primary {
				return false
			}
			g := renderGlyph(e.face, r, 0)
			if !g.Ok || g.Mask == nil || g.Mask.Bounds().Empty() {
				return false
			}
			if primaryGlyph.Ok && primaryGlyph.Mask != nil && !primaryGlyph.Mask.Bounds().Empty() && g.Bounds == primaryGlyph.Bounds {
				gb := g.Mask.Bounds()
				pb := primaryGlyph.Mask.Bounds()
				if gb.Dx() == pb.Dx() && gb.Dy() == pb.Dy() {
					same := true
					for y := 0; same && y < gb.Dy(); y++ {
						gRow := g.Mask.Pix[y*g.Mask.Stride : y*g.Mask.Stride+gb.Dx()]
						pRow := primaryGlyph.Mask.Pix[y*primaryGlyph.Mask.Stride : y*primaryGlyph.Mask.Stride+pb.Dx()]
						for x := range gRow {
							if gRow[x] != pRow[x] {
								same = false
								break
							}
						}
					}
					if same {
						return false
					}
				}
			}
			return true
		}
		for _, fb := range f.fallbackForRuneLocked(size, slot, r) {
			if visible(fb) {
				return fb, 0, false
			}
		}
		if fb := f.lazyFallbackForRuneLocked(r, size); visible(fb) {
			return fb, 0, false
		}
		return nil, 0, false
	}
	if !customColorFont(slot.CustomIdx) {
		return nil, 0, false
	}
	if slot.Fallbacks != "" {
		for _, name := range strings.Split(slot.Fallbacks, ",") {
			idx := customByName(name)
			if idx == 0 || idx == slot.CustomIdx || customColorFont(idx) {
				continue
			}
			if e := customFace(idx); e != nil && HasGlyph(e.face, r) {
				return e, idx, false
			}
		}
	}
	return primary, slot.CustomIdx, false
}

func (f *Fonts) Glyph(size int32, r rune, slot frame.FontSlot) Glyph {
	return f.GlyphSubpixel(size, r, slot, 0)
}

func (f *Fonts) GlyphSubpixel(size int32, r rune, slot frame.FontSlot, sub int32) Glyph {
	if f == nil || size <= 0 {
		return Glyph{}
	}
	r = localizedRune(slot, r)
	if isDefaultIgnorable(r) || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
		return Glyph{Ok: true}
	}
	if slot.SynthPosition != "" {
		inner := slot
		inner.SynthPosition = ""
		g := f.GlyphSubpixel(synthScaledSize(size), r, inner, sub)
		shift := synthShiftPx(size, slot.SynthPosition)
		g.Bounds.Y0 += shift
		g.Bounds.Y1 += shift
		for i := range g.Layers {
			g.Layers[i].Bounds.Y0 += shift
			g.Layers[i].Bounds.Y1 += shift
		}
		return g
	}
	sub &= 63
	k := glyphMaskKey{r: r, sub: sub}
	f.mu.RLock()
	if e := f.lookupLocked(size, slot); e != nil {
		if g, ok := e.glyphs[k]; ok {
			if g.Missing {
				f.missingCount.Add(1)
			}
			f.mu.RUnlock()
			return g
		}
	}
	f.mu.RUnlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.faceLocked(size, slot)
	if e == nil {
		return Glyph{}
	}
	if g, ok := e.glyphs[k]; ok {
		if g.Missing {
			f.missingCount.Add(1)
		}
		return g
	}
	if presEntry, presIdx, useColor := f.presentationFaceLocked(size, slot, r); presEntry != nil {
		g := renderGlyph(presEntry.face, r, sub)
		if g.Ok && useColor && presIdx != 0 && int(presIdx-1) < len(f.customColor) && int(presIdx-1) < len(f.custom) {
			if gid, err := f.custom[presIdx-1].GlyphIndex(nil, r); err == nil && gid <= 0xFFFF {
				g.Layers = renderColorGlyphLayers(f.custom[presIdx-1], f.customColor[presIdx-1], uint16(gid), slot.Palette, slotScaledSize(size, slot), sub)
			}
		}
		if g.Ok {
			e.glyphs[k] = g
			return g
		}
	}
	g := renderGlyph(e.face, r, sub)
	if g.Ok && slot.CustomIdx != 0 && int(slot.CustomIdx-1) < len(f.customColor) && int(slot.CustomIdx-1) < len(f.custom) {
		data := f.customColor[slot.CustomIdx-1]
		if !data.empty() {
			if gid, err := f.custom[slot.CustomIdx-1].GlyphIndex(nil, r); err == nil && gid <= 0xFFFF {
				g.Layers = renderColorGlyphLayers(f.custom[slot.CustomIdx-1], data, uint16(gid), slot.Palette, slotScaledSize(size, slot), sub)
			}
		}
	}
	if !g.Ok {
		for _, fb := range f.fallbackForRuneLocked(size, slot, r) {
			if g = renderGlyph(fb.face, r, sub); g.Ok {
				break
			}
		}
		if !g.Ok {
			if fb := f.lazyFallbackForRuneLocked(r, size); fb != nil {
				g = renderGlyph(fb.face, r, sub)
			}
		}
	}
	if !g.Ok {
		e.missing[r] = struct{}{}
		f.missingCount.Add(1)
		tofu := tofuGlyph(slotScaledSize(size, slot))
		e.glyphs[k] = tofu
		return tofu
	}
	e.glyphs[k] = g
	return g
}

func isCJKScriptRune(r rune) bool {
	return isHanRune(r) || isKanaRune(r) ||
		(r >= 0xAC00 && r <= 0xD7AF) || (r >= 0x1100 && r <= 0x11FF) ||
		(r >= 0x3130 && r <= 0x318F)
}

func kerningEnabled(slot frame.FontSlot, prev, curr rune) bool {
	switch strings.ToLower(strings.TrimSpace(slot.Kerning)) {
	case "none":
		return false
	case "normal":
		return true
	default:
		return !isCJKScriptRune(prev) && !isCJKScriptRune(curr)
	}
}

func featureTagEnabled(features string, tag string) (bool, bool) {
	tokens := featureSettingTokens(features)
	for i, tok := range tokens {
		if tok != tag {
			continue
		}
		if i+1 >= len(tokens) {
			return true, true
		}
		switch strings.ToLower(tokens[i+1]) {
		case "0", "off", "false":
			return false, true
		case "1", "on", "true":
			return true, true
		default:
			for _, c := range tokens[i+1] {
				if c == '-' {
					continue
				}
				if c < '0' || c > '9' {
					return true, true
				}
			}
			return tokens[i+1] != "0" && tokens[i+1] != "" && tokens[i+1] != "-0", true
		}
	}
	return false, false
}

func featureSettingTokens(features string) []string {
	var tokens []string
	i := 0
	for i < len(features) {
		c := features[i]
		if c == '"' || c == '\'' {
			j := i + 1
			for j < len(features) && features[j] != c {
				j++
			}
			tokens = append(tokens, features[i+1:j])
			i = j + 1
			continue
		}
		if c == ' ' || c == '\t' || c == ',' || c == '\n' || c == '\r' {
			i++
			continue
		}
		j := i
		for j < len(features) {
			d := features[j]
			if d == ' ' || d == '\t' || d == ',' || d == '\n' || d == '\r' || d == '"' || d == '\'' {
				break
			}
			j++
		}
		tokens = append(tokens, features[i:j])
		i = j
	}
	return tokens
}

func paltEnabled(slot frame.FontSlot) bool {
	if enabled, found := featureTagEnabled(slot.Features, "palt"); found {
		return enabled
	}
	lang := strings.ToLower(strings.TrimSpace(slot.Lang))
	return lang == "ja" || strings.HasPrefix(lang, "ja-") || strings.HasPrefix(lang, "ja_")
}

func (f *Fonts) PairAdvanceFixed(size int32, prev, curr rune, slot frame.FontSlot) int32 {
	if f == nil || size <= 0 || slot.CustomIdx == 0 || prev == 0 || curr == 0 {
		return 0
	}
	size = slotScaledSize(size, slot)
	if size <= 0 {
		return 0
	}
	if !kerningEnabled(slot, prev, curr) {
		return 0
	}
	key := pairAdvanceKey{idx: slot.CustomIdx, size: size, prev: prev, cur: curr}
	f.mu.RLock()
	if f.pairCache != nil {
		if v, ok := f.pairCache[key]; ok {
			f.mu.RUnlock()
			return v
		}
	}
	kern, hasKern := f.kernByIdx[slot.CustomIdx]
	var src *opentype.Font
	if int(slot.CustomIdx-1) < len(f.custom) && slot.CustomIdx > 0 {
		src = f.custom[slot.CustomIdx-1]
	}
	f.mu.RUnlock()
	if !hasKern || src == nil {
		return 0
	}
	var buf sfnt.Buffer
	g1, err1 := src.GlyphIndex(&buf, prev)
	if err1 != nil {
		return 0
	}
	g2, err2 := src.GlyphIndex(&buf, curr)
	if err2 != nil {
		return 0
	}
	units := kern.units(uint16(g1), uint16(g2))
	if units == 0 {
		return 0
	}
	adv := int32(int64(units) * int64(size) * 64 / int64(kern.upem))
	f.mu.Lock()
	if f.pairCache == nil {
		f.pairCache = map[pairAdvanceKey]int32{}
	} else if len(f.pairCache) >= 8192 {
		clear(f.pairCache)
	}
	f.pairCache[key] = adv
	f.mu.Unlock()
	return adv
}

func (f *Fonts) GlyphAdvance(size int32, r rune, slot frame.FontSlot) int32 {
	return f.Glyph(size, r, slot).Advance
}

func (f *Fonts) GlyphAdvanceFixed(size int32, r rune, slot frame.FontSlot) int32 {
	if f == nil || size <= 0 {
		return 0
	}
	r = localizedRune(slot, r)
	if isDefaultIgnorable(r) {
		return 0
	}
	if slot.SynthPosition != "" {
		inner := slot
		inner.SynthPosition = ""
		return f.GlyphAdvanceFixed(synthScaledSize(size), r, inner)
	}
	f.mu.RLock()
	if e := f.lookupLocked(size, slot); e != nil {
		if adv, ok := e.adv[r]; ok {
			if _, bad := e.advMiss[r]; bad {
				f.missingCount.Add(1)
			}
			f.mu.RUnlock()
			return adv
		}
	}
	f.mu.RUnlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.faceLocked(size, slot)
	if e == nil {
		return 0
	}
	if adv, ok := e.adv[r]; ok {
		if _, bad := e.advMiss[r]; bad {
			f.missingCount.Add(1)
		}
		return adv
	}
	if presEntry, _, _ := f.presentationFaceLocked(size, slot, r); presEntry != nil && presEntry != e {
		if presAdv, presOk := presEntry.face.GlyphAdvance(r); presOk {
			v := int32(presAdv)
			e.adv[r] = v
			return v
		}
	}
	adv, ok := e.face.GlyphAdvance(r)
	if !ok {
		for _, fb := range f.fallbackForRuneLocked(size, slot, r) {
			if adv, ok = fb.face.GlyphAdvance(r); ok {
				break
			}
		}
		if !ok {
			if fb := f.lazyFallbackForRuneLocked(r, size); fb != nil {
				adv, ok = fb.face.GlyphAdvance(r)
			}
		}
		if !ok {
			f.missingCount.Add(1)
			fixedAdv := tofuAdvanceFixed(slotScaledSize(size, slot))
			e.advMiss[r] = struct{}{}
			e.adv[r] = fixedAdv
			return fixedAdv
		}
	}
	v := int32(adv)
	if slot.CustomIdx != 0 && paltEnabled(slot) {
		if palt, hasPalt := f.paltByIdx[slot.CustomIdx]; hasPalt && int(slot.CustomIdx-1) < len(f.custom) {
			var buf sfnt.Buffer
			if gid, err := f.custom[slot.CustomIdx-1].GlyphIndex(&buf, r); err == nil {
				if units, ok := palt.adj[uint16(gid)]; ok && palt.upem > 0 {
					v += int32(int64(units) * int64(slotScaledSize(size, slot)) * 64 / int64(palt.upem))
				}
			}
		}
	}
	e.adv[r] = v
	return v
}

func (f *Fonts) MissingCount() int64 {
	if f == nil {
		return 0
	}
	return f.missingCount.Load()
}

func (f *Fonts) ResetMissingCount() {
	if f == nil {
		return
	}
	f.missingCount.Store(0)
}

func HasGlyph(face font.Face, r rune) bool {
	if face == nil {
		return false
	}
	_, _, _, _, ok := face.Glyph(fixed.Point26_6{}, r)
	return ok
}

type runeFaceKey struct {
	size int32
	slot frame.FontSlot
	r    rune
}

const maxRuneFaceEntries = 8192

func (f *Fonts) FaceForRune(size int32, r rune, slot frame.FontSlot) (font.Face, bool) {
	if f == nil || size <= 0 {
		return nil, false
	}
	r = localizedRune(slot, r)
	f.mu.Lock()
	defer f.mu.Unlock()
	key := runeFaceKey{size: size, slot: slot, r: r}
	if f.runeFaces != nil {
		if e, ok := f.runeFaces[key]; ok {
			if e == nil {
				return nil, false
			}
			return e.face, true
		}
	}
	var chosen *faceEntry
	e := f.faceLocked(size, slot)
	if e != nil {
		if HasGlyph(e.face, r) {
			chosen = e
		} else {
			for _, fb := range f.fallbackForRuneLocked(size, slot, r) {
				if HasGlyph(fb.face, r) {
					chosen = fb
					break
				}
			}
			if chosen == nil {
				if fb := f.lazyFallbackForRuneLocked(r, size); fb != nil && HasGlyph(fb.face, r) {
					chosen = fb
				}
			}
		}
	}
	if f.runeFaces == nil {
		f.runeFaces = make(map[runeFaceKey]*faceEntry, 1024)
	} else if len(f.runeFaces) >= maxRuneFaceEntries {
		clear(f.runeFaces)
	}
	f.runeFaces[key] = chosen
	if chosen == nil {
		return nil, false
	}
	return chosen.face, true
}

func (f *Fonts) LineMetrics(size int32, slot frame.FontSlot) (int32, int32, int32) {
	if f == nil {
		return 0, 0, 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.faceLocked(size, slot)
	if e == nil {
		return 0, 0, 0
	}
	return roundedLineMetrics(e.face.Metrics())
}

func (f *Fonts) RuneLineMetrics(size int32, r rune, slot frame.FontSlot) (int32, int32, int32, bool) {
	face, ok := f.FaceForRune(size, r, slot)
	if !ok || face == nil {
		return 0, 0, 0, false
	}
	m := face.Metrics()
	round := func(v fixed.Int26_6) int32 { return int32((int64(v) + 32) >> 6) }
	return round(m.Ascent), round(m.Descent), round(m.Height), true
}

func roundedLineMetrics(m font.Metrics) (int32, int32, int32) {
	round := func(v fixed.Int26_6) int32 { return int32((int64(v) + 32) >> 6) }
	height := round(m.Height)
	ascent := round(m.Ascent)
	if ascent > height {
		ascent = height
	}
	return ascent, height - ascent, height
}

func (f *Fonts) XHeightFixed(size int32, slot frame.FontSlot) int32 {
	if f == nil {
		return 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.faceLocked(size, slot)
	if e == nil {
		return 0
	}
	return int32(e.face.Metrics().XHeight)
}

func renderGlyph(face font.Face, r rune, sub int32) Glyph {
	dr, mask, maskp, advance, ok := face.Glyph(fixed.Point26_6{X: fixed.Int26_6(sub & 63)}, r)
	adv := int32((advance + 32) >> 6)
	if !ok {
		return Glyph{Advance: adv}
	}
	w, h := dr.Dx(), dr.Dy()
	g := Glyph{
		Bounds:  frame.Rect4(int32(dr.Min.X), int32(dr.Min.Y), int32(dr.Max.X), int32(dr.Max.Y)),
		Advance: adv,
		Ok:      true,
	}
	if w <= 0 || h <= 0 {
		return g
	}
	m := image.NewAlpha(image.Rect(0, 0, w, h))
	if am, isAlpha := mask.(*image.Alpha); isAlpha {
		mb := am.Bounds()
		for y := 0; y < h; y++ {
			my := y + maskp.Y
			if my < mb.Min.Y || my >= mb.Max.Y {
				continue
			}
			row := m.Pix[y*m.Stride : y*m.Stride+w]
			for x := 0; x < w; x++ {
				mx := x + maskp.X
				if mx < mb.Min.X || mx >= mb.Max.X {
					continue
				}
				row[x] = am.Pix[my*am.Stride+mx]
			}
		}
	} else {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				_, _, _, a := mask.At(x+maskp.X, y+maskp.Y).RGBA()
				m.Pix[y*m.Stride+x] = byte(a >> 8)
			}
		}
	}
	for i, a := range m.Pix {
		m.Pix[i] = glyphGammaLUT[a]
	}
	g.Mask = m
	return g
}

var glyphGammaLUT [256]byte

func init() {
	for i := range glyphGammaLUT {
		c := float64(i) / 255.0
		v := 1 - math.Pow(1-c, 1.4)
		v = (v-0.5)*1.1 + 0.5
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		glyphGammaLUT[i] = byte(v*255.0 + 0.5)
	}
}
