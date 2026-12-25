package raster

import (
	"encoding/binary"
	"strings"
)

func sfntOffsets(data []byte) []int {
	if len(data) < 12 {
		return nil
	}
	if string(data[:4]) != "ttcf" {
		return []int{0}
	}
	count := int(binary.BigEndian.Uint32(data[8:12]))
	if count <= 0 || count > 64 || 12+count*4 > len(data) {
		return nil
	}
	offsets := make([]int, 0, count)
	for i := 0; i < count; i++ {
		offsets = append(offsets, int(binary.BigEndian.Uint32(data[12+i*4:16+i*4])))
	}
	return offsets
}

func sfntTableRange(data []byte, base int, tag string) (int, int, bool) {
	if base < 0 || base+12 > len(data) {
		return 0, 0, false
	}
	numTables := int(binary.BigEndian.Uint16(data[base+4 : base+6]))
	if numTables <= 0 || base+12+numTables*16 > len(data) {
		return 0, 0, false
	}
	for t := 0; t < numTables; t++ {
		rec := base + 12 + t*16
		if string(data[rec:rec+4]) != tag {
			continue
		}
		off := int(binary.BigEndian.Uint32(data[rec+8 : rec+12]))
		length := int(binary.BigEndian.Uint32(data[rec+12 : rec+16]))
		if off < 0 || length < 0 || off+length > len(data) {
			return 0, 0, false
		}
		return off, length, true
	}
	return 0, 0, false
}

func sfntU16(data []byte, off int) uint16 {
	if off < 0 || off+2 > len(data) {
		return 0
	}
	return binary.BigEndian.Uint16(data[off : off+2])
}

func sfntI16(data []byte, off int) int16 {
	return int16(sfntU16(data, off))
}

func sfntFamilyName(data []byte, base int) string {
	off, length, ok := sfntTableRange(data, base, "name")
	if !ok || length < 6 {
		return ""
	}
	count := int(binary.BigEndian.Uint16(data[off+2 : off+4]))
	storage := off + int(binary.BigEndian.Uint16(data[off+4:off+6]))
	best := ""
	bestID := -1
	for i := 0; i < count; i++ {
		r := off + 6 + i*12
		if r+12 > off+length || r+12 > len(data) {
			break
		}
		nameID := int(binary.BigEndian.Uint16(data[r+6 : r+8]))
		if nameID != 1 && nameID != 16 {
			continue
		}
		length := int(binary.BigEndian.Uint16(data[r+8 : r+10]))
		strOff := storage + int(binary.BigEndian.Uint16(data[r+10:r+12]))
		if strOff < 0 || strOff+length > len(data) {
			continue
		}
		platform := binary.BigEndian.Uint16(data[r : r+2])
		raw := data[strOff : strOff+length]
		var text string
		if platform == 3 || platform == 0 {
			runes := make([]rune, 0, len(raw)/2)
			for j := 0; j+2 <= len(raw); j += 2 {
				runes = append(runes, rune(binary.BigEndian.Uint16(raw[j:j+2])))
			}
			text = strings.TrimSpace(string(runes))
		} else {
			text = strings.TrimSpace(string(raw))
		}
		if text == "" {
			continue
		}
		if nameID == 16 || bestID != 16 {
			best, bestID = text, nameID
		}
	}
	return best
}

func sfntWeightItalic(data []byte, base int) (int, bool) {
	weight := 400
	italic := false
	if off, length, ok := sfntTableRange(data, base, "OS/2"); ok && length >= 64 {
		if w := int(sfntU16(data, off+4)); w > 0 {
			weight = w
		}
		italic = sfntU16(data, off+62)&1 != 0
		return weight, italic
	}
	if off, length, ok := sfntTableRange(data, base, "head"); ok && length >= 46 {
		italic = sfntU16(data, off+44)&2 != 0
	}
	return weight, italic
}

type kernPairKey struct {
	first  uint16
	second uint16
}

type kernFontData struct {
	upem        int32
	pairs       map[kernPairKey]int32
	class1      map[uint16]uint16
	class2      map[uint16]uint16
	classValues [][]int32
}

func (k kernFontData) empty() bool {
	return k.upem <= 0 || (len(k.pairs) == 0 && len(k.classValues) == 0)
}

func (k kernFontData) units(first, second uint16) int32 {
	if v, ok := k.pairs[kernPairKey{first: first, second: second}]; ok {
		return v
	}
	if len(k.classValues) == 0 {
		return 0
	}
	c1, ok1 := k.class1[first]
	if !ok1 {
		return 0
	}
	c2, ok2 := k.class2[second]
	if !ok2 {
		return 0
	}
	if int(c1) >= len(k.classValues) || int(c2) >= len(k.classValues[c1]) {
		return 0
	}
	return k.classValues[c1][c2]
}

func parseKernData(data []byte) kernFontData {
	k := kernFontData{pairs: map[kernPairKey]int32{}}
	for _, base := range sfntOffsets(data) {
		if off, length, ok := sfntTableRange(data, base, "head"); ok && length >= 20 {
			if upem := int32(sfntU16(data, off+18)); upem > 0 && k.upem == 0 {
				k.upem = upem
			}
		}
		parseKernTable(data, base, &k)
		parseGPOSKern(data, base, &k)
	}
	if k.empty() {
		return kernFontData{}
	}
	return k
}

func parseKernTable(data []byte, base int, k *kernFontData) {
	off, length, ok := sfntTableRange(data, base, "kern")
	if !ok || length < 4 {
		return
	}
	nTables := int(sfntU16(data, off+2))
	pos := off + 4
	end := off + length
	for t := 0; t < nTables && pos+6 <= end; t++ {
		subLen := int(sfntU16(data, pos+2))
		if subLen < 14 || pos+subLen > end || pos+subLen > len(data) {
			break
		}
		coverage := sfntU16(data, pos+4)
		if coverage&0xff == 0 {
			nPairs := int(sfntU16(data, pos+6))
			for i := 0; i < nPairs; i++ {
				p := pos + 14 + i*6
				if p+6 > pos+subLen {
					break
				}
				k.pairs[kernPairKey{first: sfntU16(data, p), second: sfntU16(data, p+2)}] = int32(sfntI16(data, p+4))
			}
		}
		pos += subLen
	}
}

func kernValueRecordSize(format uint16) int {
	n := 0
	for f := format; f != 0; f >>= 1 {
		n += int(f & 1)
	}
	return n * 2
}

func kernXAdvanceOffset(format uint16) (int, bool) {
	if format&4 == 0 {
		return 0, false
	}
	n := 0
	for f := format & 3; f != 0; f >>= 1 {
		n += int(f & 1)
	}
	return n * 2, true
}

func parseCoverage(data []byte, off int) []uint16 {
	if off < 0 || off+4 > len(data) {
		return nil
	}
	format := sfntU16(data, off)
	var glyphs []uint16
	switch format {
	case 1:
		count := int(sfntU16(data, off+2))
		for i := 0; i < count; i++ {
			p := off + 4 + i*2
			if p+2 > len(data) {
				return glyphs
			}
			glyphs = append(glyphs, sfntU16(data, p))
		}
	case 2:
		count := int(sfntU16(data, off+2))
		for i := 0; i < count; i++ {
			p := off + 4 + i*6
			if p+6 > len(data) {
				return glyphs
			}
			start := sfntU16(data, p)
			end := sfntU16(data, p+2)
			if int(end)-int(start) > 4096 {
				continue
			}
			for g := int(start); g <= int(end); g++ {
				glyphs = append(glyphs, uint16(g))
			}
		}
	}
	return glyphs
}

func parseClassDef(data []byte, off int) map[uint16]uint16 {
	out := map[uint16]uint16{}
	if off < 0 || off+4 > len(data) {
		return out
	}
	switch sfntU16(data, off) {
	case 1:
		start := int(sfntU16(data, off+2))
		count := int(sfntU16(data, off+4))
		for i := 0; i < count; i++ {
			p := off + 6 + i*2
			if p+2 > len(data) {
				return out
			}
			out[uint16(start+i)] = sfntU16(data, p)
		}
	case 2:
		count := int(sfntU16(data, off+2))
		for i := 0; i < count; i++ {
			p := off + 4 + i*6
			if p+6 > len(data) {
				return out
			}
			start := int(sfntU16(data, p))
			end := int(sfntU16(data, p+2))
			class := sfntU16(data, p+4)
			if end-start > 4096 {
				continue
			}
			for g := start; g <= end; g++ {
				out[uint16(g)] = class
			}
		}
	}
	return out
}

func parseGPOSKern(data []byte, base int, k *kernFontData) {
	off, length, ok := sfntTableRange(data, base, "GPOS")
	if !ok || length < 10 {
		return
	}
	featureListOff := off + int(sfntU16(data, off+6))
	lookupListOff := off + int(sfntU16(data, off+8))
	if lookupListOff < 0 || lookupListOff+2 > len(data) {
		return
	}
	lookupCount := int(sfntU16(data, lookupListOff))
	lookupOffsets := make([]int, 0, lookupCount)
	for i := 0; i < lookupCount; i++ {
		p := lookupListOff + 2 + i*2
		if p+2 > len(data) {
			break
		}
		lookupOffsets = append(lookupOffsets, lookupListOff+int(sfntU16(data, p)))
	}
	wanted := map[int]bool{}
	if featureListOff+2 <= len(data) {
		count := int(sfntU16(data, featureListOff))
		for i := 0; i < count; i++ {
			p := featureListOff + 2 + i*6
			if p+6 > len(data) {
				break
			}
			if string(data[p:p+4]) != "kern" {
				continue
			}
			feat := featureListOff + int(sfntU16(data, p+4))
			if feat+4 > len(data) {
				continue
			}
			n := int(sfntU16(data, feat+2))
			for j := 0; j < n; j++ {
				lp := feat + 4 + j*2
				if lp+2 > len(data) {
					break
				}
				wanted[int(sfntU16(data, lp))] = true
			}
		}
	}
	for idx, loff := range lookupOffsets {
		if len(wanted) > 0 && !wanted[idx] {
			continue
		}
		if loff < 0 || loff+6 > len(data) {
			continue
		}
		if sfntU16(data, loff) != 2 {
			continue
		}
		nSub := int(sfntU16(data, loff+4))
		for s := 0; s < nSub; s++ {
			p := loff + 6 + s*2
			if p+2 > len(data) {
				break
			}
			parseGPOSPairSubtable(data, loff+int(sfntU16(data, p)), k)
		}
	}
}

func parseGPOSPairSubtable(data []byte, off int, k *kernFontData) {
	if off < 0 || off+2 > len(data) {
		return
	}
	switch sfntU16(data, off) {
	case 1:
		parseGPOSPairFormat1(data, off, k)
	case 2:
		parseGPOSPairFormat2(data, off, k)
	}
}

func parseGPOSPairFormat1(data []byte, off int, k *kernFontData) {
	if off+10 > len(data) {
		return
	}
	format1 := sfntU16(data, off+4)
	format2 := sfntU16(data, off+6)
	xOff, hasX := kernXAdvanceOffset(format1)
	if !hasX {
		return
	}
	rec1 := kernValueRecordSize(format1)
	rec2 := kernValueRecordSize(format2)
	coverage := parseCoverage(data, off+int(sfntU16(data, off+2)))
	pairSetCount := int(sfntU16(data, off+8))
	for i := 0; i < pairSetCount && i < len(coverage); i++ {
		p := off + 10 + i*2
		if p+2 > len(data) {
			return
		}
		set := off + int(sfntU16(data, p))
		if set < 0 || set+2 > len(data) {
			continue
		}
		count := int(sfntU16(data, set))
		for j := 0; j < count; j++ {
			r := set + 2 + j*(2+rec1+rec2)
			if r+2+rec1 > len(data) {
				return
			}
			second := sfntU16(data, r)
			v := int32(sfntI16(data, r+2+xOff))
			if v != 0 {
				k.pairs[kernPairKey{first: coverage[i], second: second}] = v
			}
		}
	}
}

func parseGPOSPairFormat2(data []byte, off int, k *kernFontData) {
	if off+16 > len(data) {
		return
	}
	format1 := sfntU16(data, off+4)
	format2 := sfntU16(data, off+6)
	xOff, hasX := kernXAdvanceOffset(format1)
	if !hasX {
		return
	}
	recSize := kernValueRecordSize(format1) + kernValueRecordSize(format2)
	if recSize == 0 {
		return
	}
	class1Count := int(sfntU16(data, off+12))
	class2Count := int(sfntU16(data, off+14))
	if class1Count <= 0 || class2Count <= 0 || class1Count*class2Count > 65536 {
		return
	}
	values := make([][]int32, class1Count)
	for i := range values {
		values[i] = make([]int32, class2Count)
	}
	pos := off + 16
	for c1 := 0; c1 < class1Count; c1++ {
		for c2 := 0; c2 < class2Count; c2++ {
			r := pos + (c1*class2Count+c2)*recSize
			if r+2+rec1Pad(format1) > len(data) {
				return
			}
			values[c1][c2] = int32(sfntI16(data, r+xOff))
		}
	}
	class1 := parseClassDef(data, off+int(sfntU16(data, off+8)))
	class2 := parseClassDef(data, off+int(sfntU16(data, off+10)))
	if k.class1 == nil {
		k.class1 = class1
		k.class2 = class2
		k.classValues = values
		return
	}
	offset := len(k.classValues)
	for g, c := range class1 {
		k.class1[g] = c + uint16(offset)
	}
	for g, c := range class2 {
		k.class2[g] = c
	}
	k.classValues = append(k.classValues, values...)
}

func rec1Pad(format uint16) int {
	return kernValueRecordSize(format)
}

type paltFontData struct {
	upem int32
	adj  map[uint16]int32
}

func (p paltFontData) empty() bool {
	return p.upem <= 0 || len(p.adj) == 0
}

func parsePaltData(data []byte) paltFontData {
	p := paltFontData{adj: map[uint16]int32{}}
	for _, base := range sfntOffsets(data) {
		if off, length, ok := sfntTableRange(data, base, "head"); ok && length >= 20 {
			if upem := int32(sfntU16(data, off+18)); upem > 0 && p.upem == 0 {
				p.upem = upem
			}
		}
		parseGPOSPalt(data, base, &p)
	}
	if p.empty() {
		return paltFontData{}
	}
	return p
}

func gposFeatureLookups(data []byte, base int, table string, tag string) ([]int, []int) {
	off, length, ok := sfntTableRange(data, base, table)
	if !ok || length < 10 {
		return nil, nil
	}
	featureListOff := off + int(sfntU16(data, off+6))
	lookupListOff := off + int(sfntU16(data, off+8))
	if lookupListOff < 0 || lookupListOff+2 > len(data) {
		return nil, nil
	}
	lookupCount := int(sfntU16(data, lookupListOff))
	lookupOffsets := make([]int, 0, lookupCount)
	for i := 0; i < lookupCount; i++ {
		q := lookupListOff + 2 + i*2
		if q+2 > len(data) {
			break
		}
		lookupOffsets = append(lookupOffsets, lookupListOff+int(sfntU16(data, q)))
	}
	var wanted []int
	if featureListOff+2 <= len(data) && featureListOff >= 0 {
		count := int(sfntU16(data, featureListOff))
		for i := 0; i < count; i++ {
			q := featureListOff + 2 + i*6
			if q+6 > len(data) {
				break
			}
			if string(data[q:q+4]) != tag {
				continue
			}
			feat := featureListOff + int(sfntU16(data, q+4))
			if feat+4 > len(data) {
				continue
			}
			n := int(sfntU16(data, feat+2))
			for j := 0; j < n; j++ {
				lp := feat + 4 + j*2
				if lp+2 > len(data) {
					break
				}
				wanted = append(wanted, int(sfntU16(data, lp)))
			}
		}
	}
	return lookupOffsets, wanted
}

func parseGPOSPalt(data []byte, base int, p *paltFontData) {
	lookupOffsets, wanted := gposFeatureLookups(data, base, "GPOS", "palt")
	wantedSet := map[int]bool{}
	for _, idx := range wanted {
		wantedSet[idx] = true
	}
	for idx, loff := range lookupOffsets {
		if len(wantedSet) > 0 && !wantedSet[idx] {
			continue
		}
		if loff < 0 || loff+6 > len(data) {
			continue
		}
		if sfntU16(data, loff) != 1 {
			continue
		}
		nSub := int(sfntU16(data, loff+4))
		for s := 0; s < nSub; s++ {
			q := loff + 6 + s*2
			if q+2 > len(data) {
				break
			}
			parseSinglePosSubtable(data, loff+int(sfntU16(data, q)), p)
		}
	}
}

func parseSinglePosSubtable(data []byte, off int, p *paltFontData) {
	if off < 0 || off+6 > len(data) {
		return
	}
	format := sfntU16(data, off+4)
	xOff, hasX := kernXAdvanceOffset(format)
	if !hasX {
		return
	}
	recSize := kernValueRecordSize(format)
	if recSize == 0 {
		return
	}
	coverage := parseCoverage(data, off+int(sfntU16(data, off+2)))
	switch sfntU16(data, off) {
	case 1:
		v := int32(sfntI16(data, off+6+xOff))
		if v != 0 {
			for _, g := range coverage {
				p.adj[g] = v
			}
		}
	case 2:
		count := int(sfntU16(data, off+6))
		for i := 0; i < count && i < len(coverage); i++ {
			r := off + 8 + i*recSize
			if r+xOff+2 > len(data) {
				return
			}
			v := int32(sfntI16(data, r+xOff))
			if v != 0 {
				p.adj[coverage[i]] = v
			}
		}
	}
}
