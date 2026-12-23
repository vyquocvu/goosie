package raster

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"

	"github.com/andybalholm/brotli"
	"golang.org/x/image/font/opentype"
)

const (
	maxDecodedFontBytes = 10 << 20
	maxFontTables       = 4096
	woff1Signature      = 0x774f4646
	woff2Signature      = 0x774f4632
	sfntHeadTag         = 0x68656164
	sfntMaxpTag         = 0x6d617870
	sfntHheaTag         = 0x68686561
	sfntHmtxTag         = 0x686d7478
	sfntGlyfTag         = 0x676c7966
	sfntLocaTag         = 0x6c6f6361
	ttcFontTag          = 0x74746366
)

var (
	errFontDataTruncated = errors.New("raster: truncated font data")
	errFontDataInvalid   = errors.New("raster: invalid font data")
	errFontDataTooLarge  = errors.New("raster: font data exceeds 10MB limit")
	errFontUnsupported   = errors.New("raster: unsupported font data")
)

func fontTag(s string) uint32 {
	return uint32(s[0])<<24 | uint32(s[1])<<16 | uint32(s[2])<<8 | uint32(s[3])
}

var woff2KnownTags = [63]uint32{
	fontTag("cmap"), fontTag("head"), fontTag("hhea"), fontTag("hmtx"),
	fontTag("maxp"), fontTag("name"), fontTag("OS/2"), fontTag("post"),
	fontTag("cvt "), fontTag("fpgm"), fontTag("glyf"), fontTag("loca"),
	fontTag("prep"), fontTag("CFF "), fontTag("VORG"), fontTag("EBDT"),
	fontTag("EBLC"), fontTag("gasp"), fontTag("hdmx"), fontTag("kern"),
	fontTag("LTSH"), fontTag("PCLT"), fontTag("VDMX"), fontTag("vhea"),
	fontTag("vmtx"), fontTag("BASE"), fontTag("GDEF"), fontTag("GPOS"),
	fontTag("GSUB"), fontTag("EBSC"), fontTag("JSTF"), fontTag("MATH"),
	fontTag("CBDT"), fontTag("CBLC"), fontTag("COLR"), fontTag("CPAL"),
	fontTag("SVG "), fontTag("sbix"), fontTag("acnt"), fontTag("avar"),
	fontTag("bdat"), fontTag("bloc"), fontTag("bsln"), fontTag("cvar"),
	fontTag("fdsc"), fontTag("feat"), fontTag("fmtx"), fontTag("fvar"),
	fontTag("gvar"), fontTag("hsty"), fontTag("just"), fontTag("lcar"),
	fontTag("mort"), fontTag("morx"), fontTag("opbd"), fontTag("prop"),
	fontTag("trak"), fontTag("Zapf"), fontTag("Silf"), fontTag("Glat"),
	fontTag("Gloc"), fontTag("Feat"), fontTag("Sill"),
}

func decodeFontData(data []byte) ([]byte, error) {
	if len(data) < 4 {
		return data, nil
	}
	switch binary.BigEndian.Uint32(data[:4]) {
	case woff1Signature:
		return decodeWOFF1(data)
	case woff2Signature:
		return decodeWOFF2(data)
	case ttcFontTag:
		return decodeFontCollection(data)
	}
	return data, nil
}

func decodeFontCollection(data []byte) ([]byte, error) {
	if len(data) < 16 {
		return nil, errFontDataTruncated
	}
	numFonts := binary.BigEndian.Uint32(data[8:])
	if numFonts == 0 {
		return nil, errFontDataInvalid
	}
	base := uint64(binary.BigEndian.Uint32(data[12:]))
	if base+12 > uint64(len(data)) {
		return nil, errFontDataTruncated
	}
	sfnt := data[base:]
	numTables := int(binary.BigEndian.Uint16(sfnt[4:]))
	if numTables == 0 || numTables > maxFontTables {
		return nil, errFontDataInvalid
	}
	headerLen := 12 + numTables*16
	if base+uint64(headerLen) > uint64(len(data)) {
		return nil, errFontDataTruncated
	}
	type collectionTable struct {
		tag      uint32
		checksum uint32
		data     []byte
	}
	tables := make([]collectionTable, numTables)
	for i := 0; i < numTables; i++ {
		rec := sfnt[12+i*16:]
		offset := uint64(binary.BigEndian.Uint32(rec[8:]))
		length := uint64(binary.BigEndian.Uint32(rec[12:]))
		if offset+length > uint64(len(data)) {
			return nil, errFontDataInvalid
		}
		tables[i] = collectionTable{
			tag:      binary.BigEndian.Uint32(rec),
			checksum: binary.BigEndian.Uint32(rec[4:]),
			data:     data[offset : offset+length],
		}
	}
	header := make([]byte, headerLen)
	copy(header, sfnt[:headerLen])
	body := make([]byte, 0, maxDecodedFontBytes/4)
	for i, table := range tables {
		for len(body)%4 != 0 {
			body = append(body, 0)
		}
		offset := headerLen + len(body)
		binary.BigEndian.PutUint32(header[12+i*16:], table.tag)
		binary.BigEndian.PutUint32(header[12+i*16+4:], table.checksum)
		binary.BigEndian.PutUint32(header[12+i*16+8:], uint32(offset))
		binary.BigEndian.PutUint32(header[12+i*16+12:], uint32(len(table.data)))
		body = append(body, table.data...)
	}
	if headerLen+len(body) > maxDecodedFontBytes {
		return nil, errFontDataTooLarge
	}
	return append(header, body...), nil
}

func parseFontData(data []byte) (*opentype.Font, error) {
	decoded, err := decodeFontData(data)
	if err != nil {
		return nil, err
	}
	return opentype.Parse(decoded)
}

type fontBytes struct {
	data []byte
	off  int
}

func (b *fontBytes) remaining() int { return len(b.data) - b.off }

func (b *fontBytes) rest() []byte { return b.data[b.off:] }

func (b *fontBytes) u8() (byte, error) {
	if b.off >= len(b.data) {
		return 0, errFontDataTruncated
	}
	v := b.data[b.off]
	b.off++
	return v, nil
}

func (b *fontBytes) u16() (uint16, error) {
	if b.remaining() < 2 {
		return 0, errFontDataTruncated
	}
	v := binary.BigEndian.Uint16(b.data[b.off:])
	b.off += 2
	return v, nil
}

func (b *fontBytes) u32() (uint32, error) {
	if b.remaining() < 4 {
		return 0, errFontDataTruncated
	}
	v := binary.BigEndian.Uint32(b.data[b.off:])
	b.off += 4
	return v, nil
}

func (b *fontBytes) skip(n int) error {
	if n < 0 || b.remaining() < n {
		return errFontDataTruncated
	}
	b.off += n
	return nil
}

func (b *fontBytes) take(n int) ([]byte, error) {
	if n < 0 || b.remaining() < n {
		return nil, errFontDataTruncated
	}
	v := b.data[b.off : b.off+n]
	b.off += n
	return v, nil
}

func (b *fontBytes) u255() (uint16, error) {
	code, err := b.u8()
	if err != nil {
		return 0, err
	}
	switch code {
	case 253:
		hi, err := b.u8()
		if err != nil {
			return 0, err
		}
		lo, err := b.u8()
		if err != nil {
			return 0, err
		}
		return uint16(hi)<<8 | uint16(lo), nil
	case 254:
		v, err := b.u8()
		if err != nil {
			return 0, err
		}
		return uint16(v) + 506, nil
	case 255:
		v, err := b.u8()
		if err != nil {
			return 0, err
		}
		return uint16(v) + 253, nil
	}
	return uint16(code), nil
}

func (b *fontBytes) base128() (uint32, error) {
	var accum uint32
	for i := 0; i < 5; i++ {
		v, err := b.u8()
		if err != nil {
			return 0, err
		}
		if i == 0 && v == 0x80 {
			return 0, errFontDataInvalid
		}
		if accum&0xfe000000 != 0 {
			return 0, errFontDataInvalid
		}
		accum = accum<<7 | uint32(v&0x7f)
		if v&0x80 == 0 {
			return accum, nil
		}
	}
	return 0, errFontDataInvalid
}

type sfntTable struct {
	tag  uint32
	data []byte
}

func pad4(n int) int { return (n + 3) &^ 3 }

func appendU16(dst []byte, v uint16) []byte {
	return append(dst, byte(v>>8), byte(v))
}

func appendU32(dst []byte, v uint32) []byte {
	return append(dst, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}

func tableChecksum(data []byte) uint32 {
	var sum uint32
	for len(data) >= 4 {
		sum += binary.BigEndian.Uint32(data)
		data = data[4:]
	}
	switch len(data) {
	case 1:
		sum += uint32(data[0]) << 24
	case 2:
		sum += uint32(binary.BigEndian.Uint16(data)) << 16
	case 3:
		sum += uint32(binary.BigEndian.Uint16(data)) << 16
		sum += uint32(data[2]) << 8
	}
	return sum
}

func buildSFNT(flavor uint32, tables []sfntTable) ([]byte, error) {
	if len(tables) == 0 || len(tables) > maxFontTables {
		return nil, errFontDataInvalid
	}
	sorted := append([]sfntTable(nil), tables...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].tag < sorted[j].tag })
	for i := 1; i < len(sorted); i++ {
		if sorted[i].tag == sorted[i-1].tag {
			return nil, fmt.Errorf("raster: duplicate font table %08x", sorted[i].tag)
		}
	}
	total := 12 + 16*len(sorted)
	for _, t := range sorted {
		total += pad4(len(t.data))
		if total > maxDecodedFontBytes {
			return nil, errFontDataTooLarge
		}
	}
	out := make([]byte, total)
	binary.BigEndian.PutUint32(out[0:], flavor)
	binary.BigEndian.PutUint16(out[4:], uint16(len(sorted)))
	maxPow2 := 0
	for 1<<(maxPow2+1) <= len(sorted) {
		maxPow2++
	}
	searchRange := (1 << maxPow2) << 4
	binary.BigEndian.PutUint16(out[6:], uint16(searchRange))
	binary.BigEndian.PutUint16(out[8:], uint16(maxPow2))
	binary.BigEndian.PutUint16(out[10:], uint16(len(sorted)<<4-searchRange))
	offset := 12 + 16*len(sorted)
	headOffset := -1
	for i, t := range sorted {
		dir := out[12+i*16:]
		binary.BigEndian.PutUint32(dir[0:], t.tag)
		binary.BigEndian.PutUint32(dir[8:], uint32(offset))
		binary.BigEndian.PutUint32(dir[12:], uint32(len(t.data)))
		copy(out[offset:], t.data)
		if t.tag == sfntHeadTag {
			if len(t.data) < 12 {
				return nil, errFontDataInvalid
			}
			headOffset = offset
			binary.BigEndian.PutUint32(out[offset+8:], 0)
		}
		offset += pad4(len(t.data))
	}
	for i, t := range sorted {
		start := int(binary.BigEndian.Uint32(out[12+i*16+8:]))
		binary.BigEndian.PutUint32(out[12+i*16+4:], tableChecksum(out[start:start+len(t.data)]))
	}
	if headOffset >= 0 {
		adjustment := uint32(0xb1b0afba) - tableChecksum(out)
		binary.BigEndian.PutUint32(out[headOffset+8:], adjustment)
	}
	return out, nil
}

type woff1Entry struct {
	tag        uint32
	offset     uint32
	compLength uint32
	origLength uint32
}

func decodeWOFF1(data []byte) ([]byte, error) {
	r := fontBytes{data: data}
	signature, err := r.u32()
	if err != nil {
		return nil, err
	}
	flavor, err := r.u32()
	if err != nil {
		return nil, err
	}
	declaredLength, err := r.u32()
	if err != nil {
		return nil, err
	}
	numTables, err := r.u16()
	if err != nil {
		return nil, err
	}
	if signature != woff1Signature {
		return nil, errFontDataInvalid
	}
	if declaredLength != uint32(len(data)) {
		return nil, errFontDataInvalid
	}
	if numTables == 0 || int(numTables) > maxFontTables {
		return nil, errFontDataInvalid
	}
	if err := r.skip(30); err != nil {
		return nil, err
	}
	entries := make([]woff1Entry, numTables)
	total := 0
	seen := make(map[uint32]bool, numTables)
	for i := range entries {
		tag, err := r.u32()
		if err != nil {
			return nil, err
		}
		offset, err := r.u32()
		if err != nil {
			return nil, err
		}
		compLength, err := r.u32()
		if err != nil {
			return nil, err
		}
		origLength, err := r.u32()
		if err != nil {
			return nil, err
		}
		if err := r.skip(4); err != nil {
			return nil, err
		}
		if seen[tag] {
			return nil, fmt.Errorf("raster: duplicate font table %08x", tag)
		}
		seen[tag] = true
		if uint64(offset)+uint64(compLength) > uint64(len(data)) {
			return nil, errFontDataTruncated
		}
		if compLength > origLength {
			return nil, errFontDataInvalid
		}
		if uint64(origLength) > uint64(maxDecodedFontBytes-total) {
			return nil, errFontDataTooLarge
		}
		total += int(origLength)
		entries[i] = woff1Entry{tag: tag, offset: offset, compLength: compLength, origLength: origLength}
	}
	tables := make([]sfntTable, 0, len(entries))
	for _, e := range entries {
		raw := data[e.offset : e.offset+e.compLength]
		var table []byte
		if e.compLength == e.origLength {
			table = append([]byte(nil), raw...)
		} else {
			table, err = inflateFontTable(raw, int(e.origLength))
			if err != nil {
				return nil, fmt.Errorf("raster: woff1 table %08x: %w", e.tag, err)
			}
		}
		tables = append(tables, sfntTable{tag: e.tag, data: table})
	}
	return buildSFNT(flavor, tables)
}

func inflateFontTable(src []byte, size int) ([]byte, error) {
	if size < 0 || size > maxDecodedFontBytes {
		return nil, errFontDataTooLarge
	}
	zr, err := zlib.NewReader(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	dst := make([]byte, size)
	if _, err := io.ReadFull(zr, dst); err != nil {
		return nil, err
	}
	if n, err := io.CopyN(io.Discard, zr, 1); n != 0 || (err != nil && err != io.EOF) {
		return nil, errFontDataInvalid
	}
	return dst, nil
}

type woff2Entry struct {
	tag         uint32
	origLen     int
	length      int
	transformed bool
	data        []byte
	decoded     []byte
}

func decodeWOFF2(data []byte) ([]byte, error) {
	r := fontBytes{data: data}
	signature, err := r.u32()
	if err != nil {
		return nil, err
	}
	flavor, err := r.u32()
	if err != nil {
		return nil, err
	}
	declaredLength, err := r.u32()
	if err != nil {
		return nil, err
	}
	numTables, err := r.u16()
	if err != nil {
		return nil, err
	}
	if signature != woff2Signature {
		return nil, errFontDataInvalid
	}
	if declaredLength != uint32(len(data)) {
		return nil, errFontDataInvalid
	}
	if numTables == 0 || int(numTables) > maxFontTables {
		return nil, errFontDataInvalid
	}
	if err := r.skip(6); err != nil {
		return nil, err
	}
	totalCompressedSize, err := r.u32()
	if err != nil {
		return nil, err
	}
	if err := r.skip(4 + 20); err != nil {
		return nil, err
	}
	entries := make([]woff2Entry, numTables)
	seen := make(map[uint32]bool, numTables)
	total := 0
	for i := range entries {
		flags, err := r.u8()
		if err != nil {
			return nil, err
		}
		index := flags & 0x3f
		version := flags >> 6
		var tag uint32
		if index == 63 {
			tag, err = r.u32()
			if err != nil {
				return nil, err
			}
		} else {
			tag = woff2KnownTags[index]
		}
		if seen[tag] {
			return nil, fmt.Errorf("raster: duplicate font table %08x", tag)
		}
		seen[tag] = true
		origLength, err := r.base128()
		if err != nil {
			return nil, err
		}
		if uint64(origLength) > uint64(maxDecodedFontBytes) {
			return nil, errFontDataTooLarge
		}
		transformed := false
		switch tag {
		case sfntGlyfTag, sfntLocaTag:
			switch version {
			case 0:
				transformed = true
			case 3:
			default:
				return nil, fmt.Errorf("raster: unsupported transform %d for table %08x", version, tag)
			}
		case sfntHmtxTag:
			switch version {
			case 0:
			case 1:
				transformed = true
			default:
				return nil, fmt.Errorf("raster: unsupported transform %d for table %08x", version, tag)
			}
		default:
			if version != 0 {
				return nil, fmt.Errorf("raster: unsupported transform %d for table %08x", version, tag)
			}
		}
		length := int(origLength)
		if transformed {
			transformLength, err := r.base128()
			if err != nil {
				return nil, err
			}
			if uint64(transformLength) > uint64(maxDecodedFontBytes) {
				return nil, errFontDataTooLarge
			}
			length = int(transformLength)
		}
		if length > maxDecodedFontBytes-total {
			return nil, errFontDataTooLarge
		}
		total += length
		entries[i] = woff2Entry{tag: tag, origLen: int(origLength), length: length, transformed: transformed}
	}
	if flavor == ttcFontTag {
		return nil, fmt.Errorf("%w: woff2 font collections", errFontUnsupported)
	}
	if uint64(totalCompressedSize) > uint64(len(data)-r.off) {
		return nil, errFontDataTruncated
	}
	stream, err := inflateBrotli(data[r.off:r.off+int(totalCompressedSize)], total)
	if err != nil {
		return nil, err
	}
	cursor := 0
	for i := range entries {
		entries[i].data = stream[cursor : cursor+entries[i].length]
		cursor += entries[i].length
	}
	return rebuildWOFF2SFNT(flavor, entries)
}

func inflateBrotli(src []byte, size int) ([]byte, error) {
	if size < 0 || size > maxDecodedFontBytes {
		return nil, errFontDataTooLarge
	}
	dst := make([]byte, size)
	br := brotli.NewReader(bytes.NewReader(src))
	if _, err := io.ReadFull(br, dst); err != nil {
		return nil, err
	}
	if n, err := io.CopyN(io.Discard, br, 1); n != 0 || (err != nil && err != io.EOF) {
		return nil, errFontDataInvalid
	}
	return dst, nil
}

func findWOFF2Entry(entries []woff2Entry, tag uint32) int {
	for i := range entries {
		if entries[i].tag == tag {
			return i
		}
	}
	return -1
}

func rebuildWOFF2SFNT(flavor uint32, entries []woff2Entry) ([]byte, error) {
	glyfIdx := findWOFF2Entry(entries, sfntGlyfTag)
	locaIdx := findWOFF2Entry(entries, sfntLocaTag)
	if (glyfIdx >= 0) != (locaIdx >= 0) {
		return nil, errFontDataInvalid
	}
	var xMins []int16
	if glyfIdx >= 0 {
		if entries[glyfIdx].transformed != entries[locaIdx].transformed {
			return nil, errFontDataInvalid
		}
		if entries[glyfIdx].transformed {
			glyf, loca, mins, err := decodeWOFF2Glyf(entries[glyfIdx].data, entries[locaIdx].origLen)
			if err != nil {
				return nil, err
			}
			entries[glyfIdx].decoded = glyf
			entries[locaIdx].decoded = loca
			xMins = mins
		} else {
			entries[glyfIdx].decoded = entries[glyfIdx].data
			entries[locaIdx].decoded = entries[locaIdx].data
		}
	}
	hmtxIdx := findWOFF2Entry(entries, sfntHmtxTag)
	if hmtxIdx >= 0 && entries[hmtxIdx].transformed {
		if glyfIdx < 0 {
			return nil, errFontDataInvalid
		}
		maxpIdx := findWOFF2Entry(entries, sfntMaxpTag)
		hheaIdx := findWOFF2Entry(entries, sfntHheaTag)
		if maxpIdx < 0 || hheaIdx < 0 {
			return nil, errFontDataInvalid
		}
		maxp := entries[maxpIdx].data
		hhea := entries[hheaIdx].data
		if len(maxp) < 6 || len(hhea) < 36 {
			return nil, errFontDataInvalid
		}
		numGlyphs := int(binary.BigEndian.Uint16(maxp[4:6]))
		numHMetrics := int(binary.BigEndian.Uint16(hhea[34:36]))
		if xMins == nil {
			headIdx := findWOFF2Entry(entries, sfntHeadTag)
			if headIdx < 0 || len(entries[headIdx].data) < 54 {
				return nil, errFontDataInvalid
			}
			indexFormat := int(int16(binary.BigEndian.Uint16(entries[headIdx].data[50:52])))
			if indexFormat != 0 && indexFormat != 1 {
				return nil, errFontDataInvalid
			}
			mins, err := glyphXMins(entries[glyfIdx].data, entries[locaIdx].data, indexFormat, numGlyphs)
			if err != nil {
				return nil, err
			}
			xMins = mins
		}
		if len(xMins) != numGlyphs {
			return nil, errFontDataInvalid
		}
		hmtx, err := decodeWOFF2Hmtx(entries[hmtxIdx].data, numGlyphs, numHMetrics, xMins)
		if err != nil {
			return nil, err
		}
		entries[hmtxIdx].decoded = hmtx
	}
	tables := make([]sfntTable, 0, len(entries))
	for _, e := range entries {
		table := e.decoded
		if table == nil {
			table = e.data
		}
		tables = append(tables, sfntTable{tag: e.tag, data: table})
	}
	return buildSFNT(flavor, tables)
}

func glyphXMins(glyf, loca []byte, indexFormat, numGlyphs int) ([]int16, error) {
	entrySize := 2
	if indexFormat != 0 {
		entrySize = 4
	}
	if numGlyphs < 0 || len(loca) != (numGlyphs+1)*entrySize {
		return nil, errFontDataInvalid
	}
	offsets := make([]uint32, numGlyphs+1)
	for i := range offsets {
		if indexFormat == 0 {
			offsets[i] = uint32(binary.BigEndian.Uint16(loca[i*2:])) * 2
		} else {
			offsets[i] = binary.BigEndian.Uint32(loca[i*4:])
		}
	}
	xMins := make([]int16, numGlyphs)
	for i := 0; i < numGlyphs; i++ {
		start, end := offsets[i], offsets[i+1]
		if start > end || uint64(end) > uint64(len(glyf)) {
			return nil, errFontDataInvalid
		}
		if start == end {
			continue
		}
		if end-start < 10 {
			return nil, errFontDataInvalid
		}
		xMins[i] = int16(binary.BigEndian.Uint16(glyf[start+2:]))
	}
	return xMins, nil
}

func decodeWOFF2Hmtx(data []byte, numGlyphs, numHMetrics int, xMins []int16) ([]byte, error) {
	if numHMetrics < 1 || numHMetrics > numGlyphs || len(xMins) != numGlyphs {
		return nil, errFontDataInvalid
	}
	r := fontBytes{data: data}
	flags, err := r.u8()
	if err != nil {
		return nil, err
	}
	if flags&0xfc != 0 || flags&3 == 0 {
		return nil, errFontDataInvalid
	}
	advances := make([]uint16, numHMetrics)
	for i := range advances {
		advances[i], err = r.u16()
		if err != nil {
			return nil, err
		}
	}
	lsbs := make([]int16, numGlyphs)
	for i := 0; i < numHMetrics; i++ {
		if flags&1 == 0 {
			v, err := r.u16()
			if err != nil {
				return nil, err
			}
			lsbs[i] = int16(v)
		} else {
			lsbs[i] = xMins[i]
		}
	}
	for i := numHMetrics; i < numGlyphs; i++ {
		if flags&2 == 0 {
			v, err := r.u16()
			if err != nil {
				return nil, err
			}
			lsbs[i] = int16(v)
		} else {
			lsbs[i] = xMins[i]
		}
	}
	if r.remaining() != 0 {
		return nil, errFontDataInvalid
	}
	out := make([]byte, 0, 2*numGlyphs+2*numHMetrics)
	for i := 0; i < numGlyphs; i++ {
		if i < numHMetrics {
			out = appendU16(out, advances[i])
		}
		out = appendU16(out, uint16(lsbs[i]))
	}
	return out, nil
}

func tripletByteCount(flag int) int {
	switch {
	case flag < 84:
		return 1
	case flag < 120:
		return 2
	case flag < 124:
		return 3
	default:
		return 4
	}
}

func withSign(base int, positive bool) int {
	if positive {
		return base
	}
	return -base
}

func decodeTripletValues(flag int, src []byte) (int, int) {
	switch {
	case flag < 10:
		return 0, withSign(((flag&14)<<7)+int(src[0]), flag&1 != 0)
	case flag < 20:
		f := flag - 10
		return withSign(((f&14)<<7)+int(src[0]), flag&1 != 0), 0
	case flag < 84:
		f := flag - 20
		return withSign(1+(f&0x30)+int(src[0]>>4), flag&1 != 0),
			withSign(1+((f&0x0c)<<2)+int(src[0]&0x0f), (flag>>1)&1 != 0)
	case flag < 120:
		f := flag - 84
		return withSign(1+((f/12)<<8)+int(src[0]), flag&1 != 0),
			withSign(1+(((f%12)>>2)<<8)+int(src[1]), (flag>>1)&1 != 0)
	case flag < 124:
		return withSign((int(src[0])<<4)+int(src[1]>>4), flag&1 != 0),
			withSign((int(src[1]&0x0f)<<8)+int(src[2]), (flag>>1)&1 != 0)
	default:
		return withSign((int(src[0])<<8)+int(src[1]), flag&1 != 0),
			withSign((int(src[2])<<8)+int(src[3]), (flag>>1)&1 != 0)
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func encodeSimplePoints(flags []byte, src []byte, overlap bool, budget int) ([]byte, []byte, []byte, [4]int16, int, error) {
	flagOut := make([]byte, 0, len(flags))
	xOut := make([]byte, 0, len(flags))
	yOut := make([]byte, 0, len(flags))
	consumed := 0
	x, y := 0, 0
	lastX, lastY := 0, 0
	minX, minY, maxX, maxY := 0, 0, 0, 0
	for i, rawFlag := range flags {
		flag := int(rawFlag & 0x7f)
		n := tripletByteCount(flag)
		if n > len(src)-consumed {
			return nil, nil, nil, [4]int16{}, 0, errFontDataTruncated
		}
		dx, dy := decodeTripletValues(flag, src[consumed:consumed+n])
		consumed += n
		x += dx
		y += dy
		if x < math.MinInt16 || x > math.MaxInt16 || y < math.MinInt16 || y > math.MaxInt16 {
			return nil, nil, nil, [4]int16{}, 0, errFontDataInvalid
		}
		if i == 0 {
			minX, maxX, minY, maxY = x, x, y, y
		} else {
			minX = min(minX, x)
			maxX = max(maxX, x)
			minY = min(minY, y)
			maxY = max(maxY, y)
		}
		outFlag := byte(0)
		if rawFlag&0x80 == 0 {
			outFlag |= 0x01
		}
		if overlap && i == 0 {
			outFlag |= 0x40
		}
		ddx := x - lastX
		ddy := y - lastY
		if ddx == 0 {
			outFlag |= 0x10
		} else if ddx > -256 && ddx < 256 {
			outFlag |= 0x02
			if ddx > 0 {
				outFlag |= 0x10
			}
			xOut = append(xOut, byte(absInt(ddx)))
		} else {
			if ddx < math.MinInt16 || ddx > math.MaxInt16 {
				return nil, nil, nil, [4]int16{}, 0, errFontDataInvalid
			}
			xOut = appendU16(xOut, uint16(int16(ddx)))
		}
		if ddy == 0 {
			outFlag |= 0x20
		} else if ddy > -256 && ddy < 256 {
			outFlag |= 0x04
			if ddy > 0 {
				outFlag |= 0x20
			}
			yOut = append(yOut, byte(absInt(ddy)))
		} else {
			if ddy < math.MinInt16 || ddy > math.MaxInt16 {
				return nil, nil, nil, [4]int16{}, 0, errFontDataInvalid
			}
			yOut = appendU16(yOut, uint16(int16(ddy)))
		}
		flagOut = append(flagOut, outFlag)
		if len(flagOut)+len(xOut)+len(yOut) > budget {
			return nil, nil, nil, [4]int16{}, 0, errFontDataTooLarge
		}
		lastX, lastY = x, y
	}
	return flagOut, xOut, yOut, [4]int16{int16(minX), int16(minY), int16(maxX), int16(maxY)}, consumed, nil
}

func assembleSimpleGlyph(nContours int, endPts []uint16, instructions []byte, flagBytes, xBytes, yBytes []byte, bbox [4]int16, budget int) ([]byte, error) {
	size := 12 + 2*len(endPts) + len(instructions) + len(flagBytes) + len(xBytes) + len(yBytes)
	if size > budget {
		return nil, errFontDataTooLarge
	}
	out := make([]byte, 0, size)
	out = appendU16(out, uint16(int16(nContours)))
	for _, v := range bbox {
		out = appendU16(out, uint16(v))
	}
	for _, ep := range endPts {
		out = appendU16(out, ep)
	}
	out = appendU16(out, uint16(len(instructions)))
	out = append(out, instructions...)
	out = append(out, flagBytes...)
	out = append(out, xBytes...)
	out = append(out, yBytes...)
	return out, nil
}

func encodeCompositeGlyph(bbox [4]int16, composite []byte, instructions []byte, haveInstructions bool, budget int) ([]byte, error) {
	size := 10 + len(composite)
	if haveInstructions {
		size += 2 + len(instructions)
	}
	if size > budget {
		return nil, errFontDataTooLarge
	}
	out := make([]byte, 0, size)
	out = appendU16(out, 0xffff)
	for _, v := range bbox {
		out = appendU16(out, uint16(v))
	}
	out = append(out, composite...)
	if haveInstructions {
		out = appendU16(out, uint16(len(instructions)))
		out = append(out, instructions...)
	}
	return out, nil
}

func readBBox(b *fontBytes) ([4]int16, error) {
	raw, err := b.take(8)
	if err != nil {
		return [4]int16{}, err
	}
	return [4]int16{
		int16(binary.BigEndian.Uint16(raw[0:2])),
		int16(binary.BigEndian.Uint16(raw[2:4])),
		int16(binary.BigEndian.Uint16(raw[4:6])),
		int16(binary.BigEndian.Uint16(raw[6:8])),
	}, nil
}

func decodeWOFF2Glyf(data []byte, locaOrigLen int) ([]byte, []byte, []int16, error) {
	r := fontBytes{data: data}
	if _, err := r.u16(); err != nil {
		return nil, nil, nil, err
	}
	optionFlags, err := r.u16()
	if err != nil {
		return nil, nil, nil, err
	}
	numGlyphs, err := r.u16()
	if err != nil {
		return nil, nil, nil, err
	}
	indexFormat, err := r.u16()
	if err != nil {
		return nil, nil, nil, err
	}
	if indexFormat > 1 {
		return nil, nil, nil, errFontDataInvalid
	}
	expectedLocaLen := (int(indexFormat) + 1) * 2 * (int(numGlyphs) + 1)
	if locaOrigLen != expectedLocaLen {
		return nil, nil, nil, errFontDataInvalid
	}
	var sizes [7]int
	for i := range sizes {
		size, err := r.u32()
		if err != nil {
			return nil, nil, nil, err
		}
		sizes[i] = int(size)
	}
	var streams [7]fontBytes
	for i, size := range sizes {
		raw, err := r.take(size)
		if err != nil {
			return nil, nil, nil, err
		}
		streams[i] = fontBytes{data: raw}
	}
	var overlap []byte
	if optionFlags&0x0001 != 0 {
		overlap, err = r.take((int(numGlyphs) + 7) / 8)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	nContourStream := &streams[0]
	nPointsStream := &streams[1]
	flagStream := &streams[2]
	glyphStream := &streams[3]
	compositeStream := &streams[4]
	bboxStream := &streams[5]
	instructionStream := &streams[6]

	bboxBitmapLen := ((int(numGlyphs) + 31) >> 5) << 2
	bboxBitmap, err := bboxStream.take(bboxBitmapLen)
	if err != nil {
		return nil, nil, nil, err
	}

	glyf := make([]byte, 0, 1024)
	locaValues := make([]uint32, int(numGlyphs)+1)
	xMins := make([]int16, numGlyphs)
	endPts := make([]uint16, 0, 32)
	for i := 0; i < int(numGlyphs); i++ {
		rawContours, err := nContourStream.u16()
		if err != nil {
			return nil, nil, nil, err
		}
		haveBBox := bboxBitmap[i>>3]&(0x80>>(i&7)) != 0
		budget := maxDecodedFontBytes - len(glyf)
		locaValues[i] = uint32(len(glyf))
		switch {
		case rawContours == 0:
			if haveBBox {
				return nil, nil, nil, errFontDataInvalid
			}
		case rawContours == 0xffff:
			if !haveBBox {
				return nil, nil, nil, errFontDataInvalid
			}
			bbox, err := readBBox(bboxStream)
			if err != nil {
				return nil, nil, nil, err
			}
			start := compositeStream.off
			haveInstructions := false
			more := true
			for more {
				flags, err := compositeStream.u16()
				if err != nil {
					return nil, nil, nil, err
				}
				if _, err := compositeStream.u16(); err != nil {
					return nil, nil, nil, err
				}
				haveInstructions = haveInstructions || flags&0x0100 != 0
				args := 2
				if flags&0x0001 != 0 {
					args = 4
				}
				if err := compositeStream.skip(args); err != nil {
					return nil, nil, nil, err
				}
				switch {
				case flags&0x0008 != 0:
					err = compositeStream.skip(2)
				case flags&0x0040 != 0:
					err = compositeStream.skip(4)
				case flags&0x0080 != 0:
					err = compositeStream.skip(8)
				}
				if err != nil {
					return nil, nil, nil, err
				}
				more = flags&0x0020 != 0
			}
			composite := compositeStream.data[start:compositeStream.off]
			var instructions []byte
			if haveInstructions {
				instrLen, err := glyphStream.u255()
				if err != nil {
					return nil, nil, nil, err
				}
				instructions, err = instructionStream.take(int(instrLen))
				if err != nil {
					return nil, nil, nil, err
				}
			}
			glyph, err := encodeCompositeGlyph(bbox, composite, instructions, haveInstructions, budget)
			if err != nil {
				return nil, nil, nil, err
			}
			glyf = append(glyf, glyph...)
			xMins[i] = bbox[0]
		default:
			nContours := int(rawContours)
			endPts = endPts[:0]
			total := 0
			for j := 0; j < nContours; j++ {
				n, err := nPointsStream.u255()
				if err != nil {
					return nil, nil, nil, err
				}
				if n == 0 || int(n) > 65536-total {
					return nil, nil, nil, errFontDataInvalid
				}
				total += int(n)
				endPts = append(endPts, uint16(total-1))
			}
			if total > flagStream.remaining() {
				return nil, nil, nil, errFontDataTruncated
			}
			flags, err := flagStream.take(total)
			if err != nil {
				return nil, nil, nil, err
			}
			hasOverlap := overlap != nil && overlap[i>>3]&(0x80>>(i&7)) != 0
			flagBytes, xBytes, yBytes, computed, consumed, err := encodeSimplePoints(flags, glyphStream.rest(), hasOverlap, budget)
			if err != nil {
				return nil, nil, nil, err
			}
			glyphStream.off += consumed
			instrLen, err := glyphStream.u255()
			if err != nil {
				return nil, nil, nil, err
			}
			instructions, err := instructionStream.take(int(instrLen))
			if err != nil {
				return nil, nil, nil, err
			}
			bbox := computed
			if haveBBox {
				explicit, err := readBBox(bboxStream)
				if err != nil {
					return nil, nil, nil, err
				}
				bbox = explicit
			}
			glyph, err := assembleSimpleGlyph(nContours, endPts, instructions, flagBytes, xBytes, yBytes, bbox, budget)
			if err != nil {
				return nil, nil, nil, err
			}
			glyf = append(glyf, glyph...)
			xMins[i] = bbox[0]
		}
		for len(glyf)&3 != 0 {
			glyf = append(glyf, 0)
		}
	}
	locaValues[numGlyphs] = uint32(len(glyf))
	loca := make([]byte, 0, expectedLocaLen)
	for _, v := range locaValues {
		if indexFormat == 0 {
			if v&1 != 0 || v > 0x1fffe {
				return nil, nil, nil, errFontDataInvalid
			}
			loca = appendU16(loca, uint16(v>>1))
		} else {
			loca = appendU32(loca, v)
		}
	}
	return glyf, loca, xMins, nil
}
