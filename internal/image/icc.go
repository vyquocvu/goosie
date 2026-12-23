package image

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"image"
	"image/color"
	"io"
	"math"
)

type iccCurve struct {
	identity bool
	gamma    float64
	lut      []float64
}

func (c iccCurve) eval(v float64) float64 {
	if c.identity {
		return v
	}
	if len(c.lut) > 0 {
		if v <= 0 {
			return c.lut[0]
		}
		if v >= 1 {
			return c.lut[len(c.lut)-1]
		}
		pos := v * float64(len(c.lut)-1)
		i := int(pos)
		frac := pos - float64(i)
		if i+1 >= len(c.lut) {
			return c.lut[i]
		}
		return c.lut[i]*(1-frac) + c.lut[i+1]*frac
	}
	if v <= 0 {
		return 0
	}
	return math.Pow(v, c.gamma)
}

type iccTransform struct {
	matrix [3][3]float64
	trc    [3]iccCurve
}

func s15Fixed16(b []byte) float64 {
	return float64(int32(binary.BigEndian.Uint32(b))) / 65536.0
}

func parseICCProfile(icc []byte) (*iccTransform, bool) {
	if len(icc) < 132 {
		return nil, false
	}
	if declared := binary.BigEndian.Uint32(icc[:4]); int(declared) > len(icc) {
		return nil, false
	}
	if string(icc[16:20]) != "RGB " || string(icc[20:24]) != "XYZ " {
		return nil, false
	}
	count := int(binary.BigEndian.Uint32(icc[128:132]))
	if count <= 0 || 132+12*count > len(icc) {
		return nil, false
	}
	tags := make(map[string][]byte, count)
	for i := 0; i < count; i++ {
		entry := icc[132+12*i : 132+12*(i+1)]
		sig := string(entry[:4])
		offset := int(binary.BigEndian.Uint32(entry[4:8]))
		size := int(binary.BigEndian.Uint32(entry[8:12]))
		if offset < 0 || size < 0 || offset+size > len(icc) {
			return nil, false
		}
		tags[sig] = icc[offset : offset+size]
	}

	xyz := func(sig string) ([3]float64, bool) {
		var out [3]float64
		tag, ok := tags[sig]
		if !ok || len(tag) < 20 || string(tag[:4]) != "XYZ " {
			return out, false
		}
		out[0] = s15Fixed16(tag[8:12])
		out[1] = s15Fixed16(tag[12:16])
		out[2] = s15Fixed16(tag[16:20])
		return out, true
	}
	curve := func(sig string) (iccCurve, bool) {
		tag, ok := tags[sig]
		if !ok || len(tag) < 12 || string(tag[:4]) != "curv" {
			return iccCurve{}, false
		}
		n := int(binary.BigEndian.Uint32(tag[8:12]))
		if 12+n*2 > len(tag) {
			return iccCurve{}, false
		}
		switch n {
		case 0:
			return iccCurve{identity: true}, true
		case 1:
			return iccCurve{gamma: float64(binary.BigEndian.Uint16(tag[12:14])) / 256.0}, true
		default:
			lut := make([]float64, n)
			for i := 0; i < n; i++ {
				lut[i] = float64(binary.BigEndian.Uint16(tag[12+2*i:14+2*i])) / 65535.0
			}
			return iccCurve{lut: lut}, true
		}
	}

	tr := &iccTransform{}
	for i, sig := range []string{"rXYZ", "gXYZ", "bXYZ"} {
		v, ok := xyz(sig)
		if !ok {
			return nil, false
		}
		tr.matrix[0][i], tr.matrix[1][i], tr.matrix[2][i] = v[0], v[1], v[2]
	}
	for i, sig := range []string{"rTRC", "gTRC", "bTRC"} {
		c, ok := curve(sig)
		if !ok {
			return nil, false
		}
		tr.trc[i] = c
	}
	return tr, true
}

func srgbEncode(linear float64) float64 {
	if linear <= 0.0031308 {
		return 12.92 * linear
	}
	return 1.055*math.Pow(linear, 1/2.4) - 0.055
}

func (t *iccTransform) toSRGB(r, g, b float64) (float64, float64, float64) {
	lr := t.trc[0].eval(r)
	lg := t.trc[1].eval(g)
	lb := t.trc[2].eval(b)
	x := t.matrix[0][0]*lr + t.matrix[0][1]*lg + t.matrix[0][2]*lb
	y := t.matrix[1][0]*lr + t.matrix[1][1]*lg + t.matrix[1][2]*lb
	z := t.matrix[2][0]*lr + t.matrix[2][1]*lg + t.matrix[2][2]*lb
	x, y, z = 0.9555766*x-0.0230393*y+0.0631636*z,
		-0.0282895*x+1.0099416*y+0.0210077*z,
		0.0122982*x-0.0204830*y+1.3299098*z
	sr := 3.2404542*x - 1.5371385*y - 0.4985314*z
	sg := -0.9692660*x + 1.8760108*y + 0.0415560*z
	sb := 0.0556434*x - 0.2040259*y + 1.0572252*z
	return clampUnit(srgbEncode(sr)), clampUnit(srgbEncode(sg)), clampUnit(srgbEncode(sb))
}

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func pngICCPProfile(data []byte) []byte {
	if len(data) < 8 || !bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return nil
	}
	for pos := 8; pos+8 <= len(data); {
		length := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		typ := string(data[pos+4 : pos+8])
		start := pos + 8
		end := start + length
		if length < 0 || end > len(data) {
			return nil
		}
		if typ == "iCCP" {
			chunk := data[start:end]
			nameEnd := bytes.IndexByte(chunk, 0)
			if nameEnd < 0 || nameEnd+2 > len(chunk) {
				return nil
			}
			if chunk[nameEnd+1] != 0 {
				return nil
			}
			zr, err := zlib.NewReader(bytes.NewReader(chunk[nameEnd+2:]))
			if err != nil {
				return nil
			}
			profile, err := io.ReadAll(io.LimitReader(zr, 1<<20))
			zr.Close()
			if err != nil {
				return nil
			}
			return profile
		}
		if typ == "IEND" {
			return nil
		}
		pos = end + 4
	}
	return nil
}

func pngColorManaged(data []byte, img image.Image) image.Image {
	profile := pngICCPProfile(data)
	if profile == nil {
		return img
	}
	tr, ok := parseICCProfile(profile)
	if !ok {
		return img
	}
	bounds := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			r, g, b := tr.toSRGB(float64(c.R)/255, float64(c.G)/255, float64(c.B)/255)
			out.SetNRGBA(x-bounds.Min.X, y-bounds.Min.Y, color.NRGBA{
				R: uint8(r*255 + 0.5),
				G: uint8(g*255 + 0.5),
				B: uint8(b*255 + 0.5),
				A: c.A,
			})
		}
	}
	return out
}
