package raster

import (
	"encoding/binary"
	"image"
	"image/color"
	"strconv"
	"strings"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"

	"github.com/vyquocvu/goosie/internal/frame"
)

type colorLayerRec struct {
	glyph   uint16
	palette uint16
}

type colorFontData struct {
	palettes [][]frame.Color
	types    []uint16
	layers   map[uint16][]colorLayerRec
}

func (d colorFontData) empty() bool {
	return len(d.layers) == 0 || len(d.palettes) == 0
}

func fontTable(data []byte, tag string) []byte {
	base := 0
	if len(data) >= 12 && string(data[:4]) == "ttcf" {
		if len(data) < 16 {
			return nil
		}
		off := int(binary.BigEndian.Uint32(data[12:16]))
		if off < 0 || off+12 > len(data) {
			return nil
		}
		base = off
	}
	if base+12 > len(data) {
		return nil
	}
	num := int(binary.BigEndian.Uint16(data[base+4 : base+6]))
	if num < 0 || num > 512 {
		return nil
	}
	for i := 0; i < num; i++ {
		rec := base + 12 + i*16
		if rec+16 > len(data) {
			return nil
		}
		if string(data[rec:rec+4]) != tag {
			continue
		}
		off := int(binary.BigEndian.Uint32(data[rec+8 : rec+12]))
		length := int(binary.BigEndian.Uint32(data[rec+12 : rec+16]))
		if off < 0 || length <= 0 || off+length > len(data) || off+length < off {
			return nil
		}
		return data[off : off+length]
	}
	return nil
}

func parseColorFontData(data []byte) colorFontData {
	colr := fontTable(data, "COLR")
	cpal := fontTable(data, "CPAL")
	if len(colr) < 14 || len(cpal) < 12 {
		return colorFontData{}
	}
	if binary.BigEndian.Uint16(colr[0:2]) != 0 {
		return colorFontData{}
	}
	numBase := int(binary.BigEndian.Uint16(colr[2:4]))
	baseOff := int(binary.BigEndian.Uint32(colr[4:8]))
	layerOff := int(binary.BigEndian.Uint32(colr[8:12]))
	numLayers := int(binary.BigEndian.Uint16(colr[12:14]))
	if numBase <= 0 || numBase > 65536 || numLayers <= 0 || numLayers > 1<<20 {
		return colorFontData{}
	}
	if baseOff < 0 || baseOff+numBase*6 > len(colr) || layerOff < 0 || layerOff+numLayers*4 > len(colr) {
		return colorFontData{}
	}
	version := int(binary.BigEndian.Uint16(cpal[0:2]))
	numEntries := int(binary.BigEndian.Uint16(cpal[2:4]))
	numPalettes := int(binary.BigEndian.Uint16(cpal[4:6]))
	numRecords := int(binary.BigEndian.Uint16(cpal[6:8]))
	recordsOff := int(binary.BigEndian.Uint32(cpal[8:12]))
	if numEntries <= 0 || numEntries > 65536 || numPalettes <= 0 || numPalettes > 4096 || numRecords <= 0 || numRecords > 1<<20 {
		return colorFontData{}
	}
	if recordsOff < 0 || recordsOff+numRecords*4 > len(cpal) {
		return colorFontData{}
	}
	if 12+numPalettes*2 > len(cpal) {
		return colorFontData{}
	}
	out := colorFontData{
		palettes: make([][]frame.Color, numPalettes),
		layers:   make(map[uint16][]colorLayerRec, numBase),
	}
	for i := 0; i < numPalettes; i++ {
		poff := int(binary.BigEndian.Uint16(cpal[12+i*2 : 14+i*2]))
		start := recordsOff + poff*4
		palette := make([]frame.Color, numEntries)
		for j := 0; j < numEntries; j++ {
			pos := start + j*4
			if pos+4 > len(cpal) {
				break
			}
			b, g, r, a := cpal[pos], cpal[pos+1], cpal[pos+2], cpal[pos+3]
			palette[j] = frame.RGBA(r, g, b, a)
		}
		out.palettes[i] = palette
	}
	if version >= 1 {
		typesOff := 12 + numPalettes*2
		if typesOff+4 <= len(cpal) {
			if toff := int(binary.BigEndian.Uint32(cpal[typesOff : typesOff+4])); toff >= 0 && toff+numPalettes*4 <= len(cpal) {
				out.types = make([]uint16, numPalettes)
				for i := 0; i < numPalettes; i++ {
					out.types[i] = uint16(binary.BigEndian.Uint32(cpal[toff+i*4:toff+i*4+4]) & 0xFFFF)
				}
			}
		}
	}
	for i := 0; i < numBase; i++ {
		rec := baseOff + i*6
		baseGlyph := binary.BigEndian.Uint16(colr[rec : rec+2])
		first := int(binary.BigEndian.Uint16(colr[rec+2 : rec+4]))
		count := int(binary.BigEndian.Uint16(colr[rec+4 : rec+6]))
		if count <= 0 || first < 0 || first+count > numLayers {
			continue
		}
		layers := make([]colorLayerRec, 0, count)
		for j := 0; j < count; j++ {
			pos := layerOff + (first+j)*4
			layers = append(layers, colorLayerRec{
				glyph:   binary.BigEndian.Uint16(colr[pos : pos+2]),
				palette: binary.BigEndian.Uint16(colr[pos+2 : pos+4]),
			})
		}
		out.layers[baseGlyph] = layers
	}
	if len(out.layers) == 0 {
		return colorFontData{}
	}
	return out
}

func (d colorFontData) selectedPalette(descriptor string) ([]frame.Color, map[uint16]frame.Color) {
	overrides := map[uint16]frame.Color{}
	base := descriptor
	rest := ""
	if i := strings.IndexByte(descriptor, '|'); i >= 0 {
		base = strings.TrimSpace(descriptor[:i])
		rest = descriptor[i+1:]
	}
	for _, part := range strings.Split(rest, ",") {
		part = strings.TrimSpace(part)
		eq := strings.IndexByte(part, '=')
		if eq <= 0 {
			continue
		}
		idx, err := strconv.Atoi(strings.TrimSpace(part[:eq]))
		if err != nil || idx < 0 {
			continue
		}
		hex := strings.TrimSpace(part[eq+1:])
		if len(hex) != 9 || hex[0] != '#' {
			continue
		}
		v, err := strconv.ParseUint(hex[1:], 16, 32)
		if err != nil {
			continue
		}
		overrides[uint16(idx)] = frame.RGBA(uint8(v>>24), uint8(v>>16), uint8(v>>8), uint8(v))
	}
	lower := strings.ToLower(strings.TrimSpace(base))
	index := 0
	switch lower {
	case "", "normal":
		index = 0
	case "light":
		for i := range d.palettes {
			if i < len(d.types) && d.types[i]&1 != 0 {
				index = i
				break
			}
		}
	case "dark":
		for i := range d.palettes {
			if i < len(d.types) && d.types[i]&2 != 0 {
				index = i
				break
			}
		}
	default:
		if n, err := strconv.Atoi(lower); err == nil && n >= 0 && n < len(d.palettes) {
			index = n
		}
	}
	if index < 0 || index >= len(d.palettes) {
		return nil, overrides
	}
	return d.palettes[index], overrides
}

func renderColorGlyphLayers(src *sfnt.Font, data colorFontData, glyphID uint16, descriptor string, size int32, sub int32) []ColorLayer {
	recs, ok := data.layers[glyphID]
	if !ok || len(recs) == 0 || src == nil {
		return nil
	}
	palette, overrides := data.selectedPalette(descriptor)
	ppem := fixed.Int26_6(int64(size) << 6)
	layers := make([]ColorLayer, 0, len(recs))
	for _, rec := range recs {
		segments, err := src.LoadGlyph(nil, sfnt.GlyphIndex(rec.glyph), ppem, nil)
		if err != nil || len(segments) == 0 {
			continue
		}
		mask, bounds := rasterizeSegments(segments, sub)
		if mask == nil || mask.Bounds().Empty() {
			continue
		}
		layer := ColorLayer{Mask: mask, Bounds: bounds}
		if rec.palette == 0xFFFF {
			layer.Foreground = true
		} else if c, ok := overrides[rec.palette]; ok {
			layer.Color = c
		} else if int(rec.palette) < len(palette) {
			layer.Color = palette[rec.palette]
		} else {
			layer.Foreground = true
		}
		layers = append(layers, layer)
	}
	if len(layers) == 0 {
		return nil
	}
	return layers
}

func rasterizeSegments(segments sfnt.Segments, sub int32) (*image.Alpha, frame.Rect) {
	bounds := segments.Bounds()
	minX := floorFixed(bounds.Min.X)
	minY := floorFixed(bounds.Min.Y)
	maxX := ceilFixed(bounds.Max.X)
	maxY := ceilFixed(bounds.Max.Y)
	w := maxX - minX
	h := maxY - minY
	if w <= 0 || h <= 0 || w > 4096 || h > 4096 {
		return nil, frame.Rect{}
	}
	r := vector.NewRasterizer(w, h)
	shift := fixed.Int26_6(sub & 63)
	px := func(v fixed.Int26_6) float32 {
		return float32(v+shift)/64 - float32(minX)
	}
	py := func(v fixed.Int26_6) float32 {
		return float32(v)/64 - float32(minY)
	}
	for _, seg := range segments {
		switch seg.Op {
		case sfnt.SegmentOpMoveTo:
			r.MoveTo(px(seg.Args[0].X), py(seg.Args[0].Y))
		case sfnt.SegmentOpLineTo:
			r.LineTo(px(seg.Args[0].X), py(seg.Args[0].Y))
		case sfnt.SegmentOpQuadTo:
			r.QuadTo(px(seg.Args[0].X), py(seg.Args[0].Y), px(seg.Args[1].X), py(seg.Args[1].Y))
		case sfnt.SegmentOpCubeTo:
			r.CubeTo(px(seg.Args[0].X), py(seg.Args[0].Y), px(seg.Args[1].X), py(seg.Args[1].Y), px(seg.Args[2].X), py(seg.Args[2].Y))
		}
	}
	dst := image.NewAlpha(image.Rect(0, 0, w, h))
	r.Draw(dst, dst.Bounds(), image.NewUniform(color.Alpha{A: 0xFF}), image.Point{})
	for i, a := range dst.Pix {
		dst.Pix[i] = glyphGammaLUT[a]
	}
	return dst, frame.Rect4(int32(minX), int32(minY), int32(maxX), int32(maxY))
}

func floorFixed(v fixed.Int26_6) int {
	return int(int32(v) >> 6)
}

func ceilFixed(v fixed.Int26_6) int {
	return int(-((-int32(v)) >> 6))
}
