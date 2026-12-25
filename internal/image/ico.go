package image

import (
	"bytes"
	"encoding/binary"
	"fmt"
	gimage "image"
	"image/color"
	"image/png"
)

type icoEntry struct {
	w    int
	h    int
	bpp  int
	off  int
	size int
}

func bestICOEntry(data []byte) (icoEntry, bool) {
	if len(data) < 6 {
		return icoEntry{}, false
	}
	if binary.LittleEndian.Uint16(data[0:2]) != 0 {
		return icoEntry{}, false
	}
	typ := binary.LittleEndian.Uint16(data[2:4])
	if typ != 1 && typ != 2 {
		return icoEntry{}, false
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count <= 0 || 6+16*count > len(data) {
		return icoEntry{}, false
	}
	var best icoEntry
	found := false
	for i := 0; i < count; i++ {
		e := data[6+16*i : 6+16*i+16]
		w := int(e[0])
		if w == 0 {
			w = 256
		}
		h := int(e[1])
		if h == 0 {
			h = 256
		}
		bpp := int(binary.LittleEndian.Uint16(e[6:8]))
		size := int(binary.LittleEndian.Uint32(e[8:12]))
		off := int(binary.LittleEndian.Uint32(e[12:16]))
		if size <= 0 || off < 0 || off+size > len(data) {
			continue
		}
		cand := icoEntry{w: w, h: h, bpp: bpp, off: off, size: size}
		if !found || cand.w*cand.h > best.w*best.h || (cand.w*cand.h == best.w*best.h && cand.bpp > best.bpp) {
			best = cand
			found = true
		}
	}
	return best, found
}

func decodeICO(data []byte) (gimage.Image, error) {
	e, ok := bestICOEntry(data)
	if !ok {
		return nil, fmt.Errorf("image: ico: no usable icon entry")
	}
	return decodeICOEntry(data[e.off : e.off+e.size])
}

func decodeICOEntry(dib []byte) (gimage.Image, error) {
	if len(dib) >= 8 && bytes.Equal(dib[:8], []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		img, err := png.Decode(bytes.NewReader(dib))
		if err != nil {
			return nil, fmt.Errorf("image: ico png: %w", err)
		}
		b := img.Bounds()
		if b.Dx() <= 0 || b.Dy() <= 0 || b.Dx() > MaxImageDimension || b.Dy() > MaxImageDimension ||
			int64(b.Dx()) > MaxDecodedImagePixels/int64(b.Dy()) {
			return nil, fmt.Errorf("image: ico png: dimensions exceed admission limit")
		}
		return img, nil
	}
	if len(dib) < 40 {
		return nil, fmt.Errorf("image: ico: truncated bitmap header")
	}
	hdrSize := int(binary.LittleEndian.Uint32(dib[0:4]))
	if hdrSize < 40 || hdrSize > len(dib) {
		return nil, fmt.Errorf("image: ico: bad bitmap header size")
	}
	w := int(int32(binary.LittleEndian.Uint32(dib[4:8])))
	hRaw := int(int32(binary.LittleEndian.Uint32(dib[8:12])))
	bpp := int(binary.LittleEndian.Uint16(dib[14:16]))
	if w <= 0 || hRaw == 0 || binary.LittleEndian.Uint32(dib[16:20]) != 0 {
		return nil, fmt.Errorf("image: ico: unsupported bitmap header")
	}
	topDown := hRaw < 0
	h := hRaw
	if topDown {
		h = -hRaw
	} else {
		h = hRaw / 2
	}
	if h <= 0 || w > MaxImageDimension || h > MaxImageDimension || int64(w) > MaxDecodedImagePixels/int64(h) {
		return nil, fmt.Errorf("image: ico: dimensions %dx%d exceed admission limit", w, h)
	}
	var palette []color.RGBA
	dataOff := hdrSize
	if bpp <= 8 {
		n := 1 << uint(bpp)
		if used := int(binary.LittleEndian.Uint32(dib[32:36])); used > 0 && used <= 256 {
			n = used
		}
		if hdrSize+4*n > len(dib) {
			return nil, fmt.Errorf("image: ico: truncated palette")
		}
		palette = make([]color.RGBA, n)
		for i := 0; i < n; i++ {
			p := dib[hdrSize+4*i : hdrSize+4*i+4]
			palette[i] = color.RGBA{R: p[2], G: p[1], B: p[0], A: 255}
		}
		dataOff += 4 * n
	}
	stride := ((w*bpp + 31) / 32) * 4
	if dataOff+stride*h > len(dib) {
		return nil, fmt.Errorf("image: ico: truncated pixel data")
	}
	img := gimage.NewRGBA(gimage.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		srcY := y
		if !topDown {
			srcY = h - 1 - y
		}
		row := dib[dataOff+srcY*stride:]
		for x := 0; x < w; x++ {
			var c color.RGBA
			switch bpp {
			case 32:
				p := row[x*4 : x*4+4]
				c = color.RGBA{R: p[2], G: p[1], B: p[0], A: p[3]}
				if c.A == 0 {
					c.A = 255
				}
			case 24:
				p := row[x*3 : x*3+3]
				c = color.RGBA{R: p[2], G: p[1], B: p[0], A: 255}
			case 16:
				v := binary.LittleEndian.Uint16(row[x*2:])
				c = color.RGBA{R: uint8(((v >> 10) & 31) * 255 / 31), G: uint8(((v >> 5) & 31) * 255 / 31), B: uint8((v & 31) * 255 / 31), A: 255}
			case 8:
				if int(row[x]) >= len(palette) {
					return nil, fmt.Errorf("image: ico: palette index out of range")
				}
				c = palette[row[x]]
			case 4:
				b := row[x/2]
				idx := int(b & 15)
				if x%2 == 0 {
					idx = int(b >> 4)
				}
				if idx >= len(palette) {
					return nil, fmt.Errorf("image: ico: palette index out of range")
				}
				c = palette[idx]
			case 1:
				if len(palette) < 2 {
					return nil, fmt.Errorf("image: ico: palette index out of range")
				}
				b := row[x/8]
				if b>>(7-uint(x%8))&1 == 1 {
					c = palette[1]
				} else {
					c = palette[0]
				}
			default:
				return nil, fmt.Errorf("image: ico: unsupported bit depth %d", bpp)
			}
			img.SetRGBA(x, y, c)
		}
	}
	if !topDown {
		maskOff := dataOff + stride*h
		maskStride := ((w + 31) / 32) * 4
		if maskOff+maskStride*h <= len(dib) {
			for y := 0; y < h; y++ {
				srcY := h - 1 - y
				row := dib[maskOff+srcY*maskStride:]
				for x := 0; x < w; x++ {
					if row[x/8]>>(7-uint(x%8))&1 == 1 {
						c := img.RGBAAt(x, y)
						c.A = 0
						img.SetRGBA(x, y, c)
					}
				}
			}
		}
	}
	return img, nil
}
