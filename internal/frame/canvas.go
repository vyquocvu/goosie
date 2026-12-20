package frame

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

const (
	canvasPaintMethod   = "canvasPaint"
	maxCanvasStateStack = 64
	maxCanvasCoordinate = 1 << 20
	maxCanvasReplayOps  = 100000
)

type CanvasOp struct {
	Method string
	Args   []interface{}
}

var canvasRegularFont *opentype.Font
var canvasBoldFont *opentype.Font
var canvasItalicFont *opentype.Font
var canvasBoldItalicFont *opentype.Font
var canvasMonoFont *opentype.Font

func init() {
	canvasRegularFont, _ = opentype.Parse(goregular.TTF)
	canvasBoldFont, _ = opentype.Parse(gobold.TTF)
	canvasItalicFont, _ = opentype.Parse(goitalic.TTF)
	canvasBoldItalicFont, _ = opentype.Parse(gobolditalic.TTF)
	canvasMonoFont, _ = opentype.Parse(gomono.TTF)
}

type canvasFontKey struct {
	family string
	bold   bool
	italic bool
}

const canvasSystemFontDir = "/System/Library/Fonts/Supplemental"

var canvasSystemFontFamilies = map[string]string{
	"sans-serif":      "Arial",
	"system-ui":       "Arial",
	"ui-sans-serif":   "Arial",
	"arial":           "Arial",
	"helvetica":       "Arial",
	"helvetica neue":  "Arial",
	"serif":           "Times New Roman",
	"ui-serif":        "Times New Roman",
	"times":           "Times New Roman",
	"times new roman": "Times New Roman",
	"monospace":       "Courier New",
	"ui-monospace":    "Courier New",
	"courier":         "Courier New",
	"courier new":     "Courier New",
	"georgia":         "Georgia",
	"verdana":         "Verdana",
}

var canvasSystemFontLoaders = canvasSystemFontLoaderTable()

func canvasSystemFontLoaderTable() map[canvasFontKey]func() *opentype.Font {
	styles := []struct{ bold, italic bool }{{false, false}, {true, false}, {false, true}, {true, true}}
	loaders := make(map[canvasFontKey]func() *opentype.Font, len(canvasSystemFontFamilies)*len(styles))
	for family, base := range canvasSystemFontFamilies {
		for _, style := range styles {
			key := canvasFontKey{family: family, bold: style.bold, italic: style.italic}
			if _, exists := loaders[key]; exists {
				continue
			}
			path := filepath.Join(canvasSystemFontDir, canvasSystemFontFileName(base, style.bold, style.italic))
			loaders[key] = sync.OnceValue(func() *opentype.Font {
				data, err := os.ReadFile(path)
				if err != nil {
					return nil
				}
				parsed, err := opentype.Parse(data)
				if err != nil {
					return nil
				}
				return parsed
			})
		}
	}
	return loaders
}

func canvasSystemFontFileName(family string, bold, italic bool) string {
	name := family
	switch {
	case bold && italic:
		name += " Bold Italic"
	case bold:
		name += " Bold"
	case italic:
		name += " Italic"
	}
	return name + ".ttf"
}

func ReplayCanvasOps(b *Bitmap, ops []CanvasOp, width, height int) {
	if b == nil || len(ops) == 0 || len(ops) > maxCanvasReplayOps {
		return
	}
	if width <= 0 || width > b.W {
		width = b.W
	}
	if height <= 0 || height > b.H {
		height = b.H
	}
	if width <= 0 || height <= 0 {
		return
	}
	for y := 0; y < height; y++ {
		clear(b.RGBA[y*b.Stride : y*b.Stride+width*4])
	}
	for _, op := range ops {
		if op.Method == canvasPaintMethod {
			replayCanonicalCanvasOps(b, ops, width, height)
			return
		}
	}
	replayLegacyCanvasOps(b, ops, width, height)
}

type canvasClipSpan struct {
	x0, x1 int
	alpha  uint8
}

type canvasClipMask struct {
	rows [][]canvasClipSpan
}

type canvasReplay struct {
	width, height int
	mask          *image.Alpha
	clip          *canvasClipMask
	stack         []*canvasClipMask
}

func newCanvasReplay(width, height int) *canvasReplay {
	return &canvasReplay{
		width: width, height: height,
		mask: image.NewAlpha(image.Rect(0, 0, width, height)),
	}
}

type canvasFontSpec struct {
	size   float64
	family string
	bold   bool
	italic bool
	mono   bool
}

func parseCanvasFontSizeToken(token string) (float64, bool) {
	token = strings.Trim(token, ",;\"'")
	if slash := strings.Index(token, "/"); slash >= 0 {
		token = token[:slash]
	}
	units := []struct {
		suffix string
		factor float64
	}{
		{"px", 1},
		{"pt", 96.0 / 72.0},
		{"rem", 16},
		{"em", 16},
		{"%", 0.16},
	}
	for _, unit := range units {
		if strings.HasSuffix(token, unit.suffix) {
			numberPart := strings.TrimSuffix(token, unit.suffix)
			if value, err := strconv.ParseFloat(numberPart, 64); err == nil && value > 0 && canvasFinite(value*unit.factor) {
				return value * unit.factor, true
			}
			return 0, false
		}
	}
	return 0, false
}

func parseCanvasFont(fontString string) canvasFontSpec {
	spec := canvasFontSpec{size: 10}
	lower := strings.ToLower(fontString)
	for _, rawToken := range strings.FieldsFunc(lower, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == ',' || r == '\r'
	}) {
		token := strings.Trim(rawToken, "\"'")
		if token == "bold" || token == "bolder" {
			spec.bold = true
			continue
		}
		if token == "italic" || token == "oblique" {
			spec.italic = true
			continue
		}
		if strings.Contains(token, "mono") || token == "courier" || strings.Contains(token, "consolas") || strings.Contains(token, "menlo") {
			spec.mono = true
		}
		if weight, err := strconv.ParseFloat(token, 64); err == nil && weight >= 600 && weight <= 1000 {
			spec.bold = true
			continue
		}
		if size, ok := parseCanvasFontSizeToken(token); ok {
			spec.size = size
		}
	}
	if spec.size <= 0 || !canvasFinite(spec.size) {
		spec.size = 10
	}
	if spec.size > 4096 {
		spec.size = 4096
	}
	spec.family = parseCanvasFontFamily(fontString)
	return spec
}

func parseCanvasFontFamily(fontString string) string {
	parts := strings.Split(fontString, ",")
	fields := strings.Fields(parts[0])
	for i, field := range fields {
		if _, ok := parseCanvasFontSizeToken(strings.ToLower(strings.Trim(field, "\"'"))); !ok {
			continue
		}
		family := strings.Join(fields[i+1:], " ")
		family = strings.Trim(strings.TrimSpace(family), "\"'")
		if family == "" && len(parts) > 1 {
			family = strings.Trim(strings.TrimSpace(parts[1]), "\"'")
		}
		return strings.ToLower(family)
	}
	return ""
}

func canvasSystemFont(spec canvasFontSpec) *opentype.Font {
	loader, ok := canvasSystemFontLoaders[canvasFontKey{family: spec.family, bold: spec.bold, italic: spec.italic}]
	if !ok {
		return nil
	}
	return loader()
}

func canvasFontSource(spec canvasFontSpec) *opentype.Font {
	if source := canvasSystemFont(spec); source != nil {
		return source
	}
	var source *opentype.Font
	switch {
	case spec.mono:
		source = canvasMonoFont
	case spec.bold && spec.italic:
		source = canvasBoldItalicFont
	case spec.bold:
		source = canvasBoldFont
	case spec.italic:
		source = canvasItalicFont
	default:
		source = canvasRegularFont
	}
	if source == nil {
		source = canvasRegularFont
	}
	if source == nil {
		source = canvasBoldFont
	}
	return source
}

func canvasFontFace(spec canvasFontSpec) (font.Face, bool) {
	source := canvasFontSource(spec)
	if source == nil {
		return nil, false
	}
	face, err := opentype.NewFace(source, &opentype.FaceOptions{Size: spec.size, DPI: 72, Hinting: font.HintingNone})
	if err != nil || face == nil {
		return nil, false
	}
	return face, true
}

type canvasGradientStop struct {
	offset float64
	color  [4]float64
}

type canvasGradientSpec struct {
	kind   int
	linear [4]float64
	radial [6]float64
	stops  []canvasGradientStop
}

func decodeCanvasGradient(encoding []float64) *canvasGradientSpec {
	if len(encoding) < 1 {
		return nil
	}
	for _, value := range encoding {
		if !canvasFinite(value) {
			return nil
		}
	}
	spec := &canvasGradientSpec{}
	header := 0
	switch int(encoding[0]) {
	case 1:
		if len(encoding) < 6 {
			return nil
		}
		spec.kind = 1
		copy(spec.linear[:], encoding[1:5])
		header = 6
	case 2:
		if len(encoding) < 8 {
			return nil
		}
		spec.kind = 2
		copy(spec.radial[:], encoding[1:7])
		if spec.radial[2] < 0 {
			spec.radial[2] = 0
		}
		if spec.radial[5] < 0 {
			spec.radial[5] = 0
		}
		header = 8
	default:
		return nil
	}
	count := int(encoding[header-1])
	if count < 0 || header+count*5 > len(encoding) {
		return nil
	}
	for i := 0; i < count; i++ {
		base := header + i*5
		spec.stops = append(spec.stops, canvasGradientStop{
			offset: math.Max(0, math.Min(1, encoding[base])),
			color:  [4]float64{encoding[base+1], encoding[base+2], encoding[base+3], encoding[base+4]},
		})
	}
	sort.SliceStable(spec.stops, func(i, j int) bool { return spec.stops[i].offset < spec.stops[j].offset })
	return spec
}

func (spec *canvasGradientSpec) sampleStop(t float64) (float64, float64, float64, float64, bool) {
	if spec == nil || len(spec.stops) == 0 {
		return 0, 0, 0, 0, false
	}
	premultiply := func(color [4]float64) (float64, float64, float64, float64) {
		alpha := color[3]
		return color[0] * alpha / 255, color[1] * alpha / 255, color[2] * alpha / 255, alpha
	}
	if t <= spec.stops[0].offset {
		r, g, b, a := premultiply(spec.stops[0].color)
		return r, g, b, a, true
	}
	last := spec.stops[len(spec.stops)-1]
	if t >= last.offset {
		r, g, b, a := premultiply(last.color)
		return r, g, b, a, true
	}
	for i := 0; i+1 < len(spec.stops); i++ {
		low := spec.stops[i]
		high := spec.stops[i+1]
		if t < low.offset || t > high.offset {
			continue
		}
		if high.offset == low.offset {
			r, g, b, a := premultiply(high.color)
			return r, g, b, a, true
		}
		fraction := (t - low.offset) / (high.offset - low.offset)
		r0, g0, b0, a0 := premultiply(low.color)
		r1, g1, b1, a1 := premultiply(high.color)
		return r0 + (r1-r0)*fraction, g0 + (g1-g0)*fraction, b0 + (b1-b0)*fraction, a0 + (a1-a0)*fraction, true
	}
	r, g, b, a := premultiply(last.color)
	return r, g, b, a, true
}

func (spec *canvasGradientSpec) sampleAt(px, py float64) (float64, float64, float64, float64, bool) {
	if spec == nil || len(spec.stops) == 0 {
		return 0, 0, 0, 0, false
	}
	var t float64
	switch spec.kind {
	case 1:
		dx := spec.linear[2] - spec.linear[0]
		dy := spec.linear[3] - spec.linear[1]
		lengthSquare := dx*dx + dy*dy
		if lengthSquare == 0 {
			return 0, 0, 0, 0, false
		}
		t = ((px-spec.linear[0])*dx + (py-spec.linear[1])*dy) / lengthSquare
	case 2:
		cx0, cy0, r0 := spec.radial[0], spec.radial[1], spec.radial[2]
		cx1, cy1, r1 := spec.radial[3], spec.radial[4], spec.radial[5]
		dx := cx1 - cx0
		dy := cy1 - cy0
		dr := r1 - r0
		fx := cx0 - px
		fy := cy0 - py
		a := dx*dx + dy*dy - dr*dr
		b := 2 * (dx*fx + dy*fy - r0*dr)
		c := fx*fx + fy*fy - r0*r0
		if math.Abs(a) < 1e-12 {
			if math.Abs(b) < 1e-12 {
				if c <= 0 {
					t = 0
				} else {
					t = 1
				}
				break
			}
			t = -c / b
			break
		}
		discriminant := b*b - 4*a*c
		if discriminant < 0 {
			if fx*fx+fy*fy <= r0*r0 {
				t = 0
			} else {
				t = 1
			}
			break
		}
		root := math.Sqrt(discriminant)
		t0 := (-b + root) / (2 * a)
		t1 := (-b - root) / (2 * a)
		t = math.Max(t0, t1)
	default:
		return 0, 0, 0, 0, false
	}
	return spec.sampleStop(t)
}

func canvasInverseMatrix(matrix []float64) ([6]float64, bool) {
	m := [6]float64{1, 0, 0, 1, 0, 0}
	if len(matrix) >= 6 {
		copy(m[:], matrix[:6])
	}
	determinant := m[0]*m[3] - m[1]*m[2]
	if math.Abs(determinant) < 1e-12 || !canvasFinite(determinant) {
		return m, false
	}
	inverse := [6]float64{m[3] / determinant, -m[1] / determinant, -m[2] / determinant, m[0] / determinant, 0, 0}
	inverse[4] = -(inverse[0]*m[4] + inverse[2]*m[5])
	inverse[5] = -(inverse[1]*m[4] + inverse[3]*m[5])
	return inverse, true
}

func canvasClampAlpha(alpha float64) float64 {
	if alpha < 0 || math.IsNaN(alpha) {
		return 0
	}
	if alpha > 1 {
		return 1
	}
	return alpha
}

func canvasPackedPremultiplied(pr, pg, pb, pa float64) Color {
	clamp := func(value float64) uint32 {
		if value < 0 || math.IsNaN(value) {
			return 0
		}
		if value > 255 {
			return 255
		}
		return uint32(math.Round(value))
	}
	return Color(clamp(pr)<<24 | clamp(pg)<<16 | clamp(pb)<<8 | clamp(pa))
}

func canvasFillCoverageGradient(b *Bitmap, coverage []uint8, bounds image.Rectangle, clip *canvasClipMask, spec *canvasGradientSpec, alpha float64, matrix []float64) {
	inverse, ok := canvasInverseMatrix(matrix)
	if !ok || spec == nil || b == nil {
		return
	}
	alpha = canvasClampAlpha(alpha)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			cov := coverage[y*b.W+x]
			if clip != nil {
				cov = uint8((uint32(cov)*uint32(canvasClipAlpha(clip, x, y)) + 127) / 255)
			}
			if cov == 0 {
				continue
			}
			deviceX := float64(x) + 0.5
			deviceY := float64(y) + 0.5
			userX := inverse[0]*deviceX + inverse[2]*deviceY + inverse[4]
			userY := inverse[1]*deviceX + inverse[3]*deviceY + inverse[5]
			pr, pg, pb, pa, sampled := spec.sampleAt(userX, userY)
			if !sampled || pa == 0 {
				continue
			}
			factor := alpha * float64(cov) / 255
			scaled := canvasPackedPremultiplied(pr*factor, pg*factor, pb*factor, pa*factor)
			b.Set(x, y, BlendOver(b.At(x, y), scaled))
		}
	}
}

func canvasDrawTextBitmap(b *Bitmap, rgba []float64, alpha float64, matrix []float64, fontString string, text string, x, y, maxWidth float64, align string, baseline string, stroke bool, lineWidth float64, spec *canvasGradientSpec, clip *canvasClipMask) {
	if b == nil || b.W <= 0 || b.H <= 0 || text == "" {
		return
	}
	width, height := b.W, b.H
	m := [6]float64{1, 0, 0, 1, 0, 0}
	if len(matrix) >= 6 {
		copy(m[:], matrix[:6])
	}
	originX := m[0]*x + m[2]*y + m[4]
	originY := m[1]*x + m[3]*y + m[5]
	if !canvasFinite(originX) || !canvasFinite(originY) {
		return
	}
	scaleX := math.Hypot(m[0], m[1])
	scaleY := math.Hypot(m[2], m[3])
	if scaleX == 0 || scaleY == 0 || !canvasFinite(scaleX) || !canvasFinite(scaleY) {
		return
	}
	fontSpec := parseCanvasFont(fontString)
	fontSpec.size *= scaleY
	if fontSpec.size <= 0 || fontSpec.size > 16384 || !canvasFinite(fontSpec.size) {
		return
	}
	face, ok := canvasFontFace(fontSpec)
	if !ok {
		return
	}
	defer func() { _ = face.Close() }()
	source := canvasFontSource(fontSpec)
	measured := float64(font.MeasureString(face, text)) / 64
	hx := scaleX / scaleY
	if maxWidth > 0 && measured*hx > maxWidth && measured > 0 {
		hx = maxWidth / measured
	}
	drawWidth := measured * hx
	startX := originX
	switch strings.ToLower(strings.TrimSpace(align)) {
	case "center":
		startX = originX - drawWidth/2
	case "right", "end":
		startX = originX - drawWidth
	}
	metrics := face.Metrics()
	ascent := float64(metrics.Ascent) / 64
	descent := float64(metrics.Descent) / 64
	if ascent+descent > 0 {
		emScale := fontSpec.size / (ascent + descent)
		ascent *= emScale
		descent *= emScale
	}
	var dotY float64
	switch strings.ToLower(strings.TrimSpace(baseline)) {
	case "top", "hanging":
		dotY = originY + ascent
	case "middle":
		dotY = originY + (ascent-descent)/2
	case "bottom", "ideographic":
		dotY = originY - descent
	default:
		dotY = originY
	}
	if startX < -100000 || startX > float64(width)+100000 || dotY < -100000 || dotY > float64(height)+100000 {
		return
	}
	inverse, inverseOK := canvasInverseMatrix(matrix)
	alpha = canvasClampAlpha(alpha)
	basePacked := canvasPackedColor(rgba, alpha)
	blendPixel := func(dstX, dstY int, coverage float64) {
		if dstX < 0 || dstY < 0 || dstX >= width || dstY >= height {
			return
		}
		if clip != nil {
			coverage *= float64(canvasClipAlpha(clip, dstX, dstY)) / 255
		}
		if coverage <= 0 {
			return
		}
		if coverage > 1 {
			coverage = 1
		}
		var scaled Color
		if spec != nil && inverseOK {
			userX := inverse[0]*(float64(dstX)+0.5) + inverse[2]*(float64(dstY)+0.5) + inverse[4]
			userY := inverse[1]*(float64(dstX)+0.5) + inverse[3]*(float64(dstY)+0.5) + inverse[5]
			pr, pg, pb, pa, sampled := spec.sampleAt(userX, userY)
			if !sampled || pa == 0 {
				return
			}
			factor := alpha * coverage
			scaled = canvasPackedPremultiplied(pr*factor, pg*factor, pb*factor, pa*factor)
		} else if spec != nil {
			return
		} else {
			coverageByte := uint32(coverage*255 + 0.5)
			scaled = Color(uint32(basePacked.R())*coverageByte/255<<24 | uint32(basePacked.G())*coverageByte/255<<16 | uint32(basePacked.B())*coverageByte/255<<8 | uint32(basePacked.A())*coverageByte/255)
		}
		if scaled.A() == 0 {
			return
		}
		b.Set(dstX, dstY, BlendOver(b.At(dstX, dstY), scaled))
	}
	penX := startX
	var previous rune
	hasPrevious := false
	var outline legacyCanvasPath
	var outlineBuffer sfnt.Buffer
	for _, current := range text {
		current = canvasTextSpace(current)
		if hasPrevious {
			penX += float64(face.Kern(previous, current)) / 64
		}
		dot := fixed.Point26_6{X: fixed.Int26_6(math.Round(penX * 64)), Y: fixed.Int26_6(math.Round(dotY * 64))}
		dr, mask, maskPoint, advance, glyphOK := face.Glyph(dot, current)
		if stroke {
			canvasAppendGlyphOutline(&outline, source, &outlineBuffer, current, fixed.Int26_6(math.Round(fontSpec.size*64)), penX, dotY, startX, hx)
		} else if glyphOK && mask != nil && !dr.Empty() {
			canvasBlendGlyph(blendPixel, dr, mask, maskPoint, startX, hx, width, height)
		}
		penX += float64(advance) / 64
		previous = current
		hasPrevious = true
	}
	if stroke {
		canvasStrokeTextOutline(b, outline, lineWidth, matrix, rgba, alpha, spec, clip)
	}
}

func canvasTextSpace(current rune) rune {
	switch current {
	case '\t', '\n', '\r', '\f':
		return ' '
	}
	return current
}

func canvasAppendGlyphOutline(path *legacyCanvasPath, source *opentype.Font, buf *sfnt.Buffer, current rune, ppem fixed.Int26_6, originX, originY, anchorX, hx float64) {
	if source == nil {
		return
	}
	index, err := source.GlyphIndex(buf, current)
	if err != nil {
		return
	}
	segments, err := source.LoadGlyph(buf, index, ppem, nil)
	if err != nil {
		return
	}
	matrix := [6]float64{hx, 0, 0, 1, anchorX + (originX-anchorX)*hx, originY}
	started := false
	var first legacyCanvasPoint
	for _, segment := range segments {
		switch segment.Op {
		case sfnt.SegmentOpMoveTo:
			if started {
				path.lineTo(matrix, first.x, first.y)
			}
			first = legacyCanvasPoint{x: float64(segment.Args[0].X) / 64, y: float64(segment.Args[0].Y) / 64}
			point := legacyCanvasTransform(matrix, first.x, first.y)
			path.subpaths = append(path.subpaths, []legacyCanvasPoint{point})
			path.closed = append(path.closed, false)
			path.start = point
			started = true
		case sfnt.SegmentOpLineTo:
			path.lineTo(matrix, float64(segment.Args[0].X)/64, float64(segment.Args[0].Y)/64)
		case sfnt.SegmentOpQuadTo:
			path.appendQuadratic(matrix, []float64{
				float64(segment.Args[0].X) / 64, float64(segment.Args[0].Y) / 64,
				float64(segment.Args[1].X) / 64, float64(segment.Args[1].Y) / 64,
			})
		case sfnt.SegmentOpCubeTo:
			path.appendBezier(matrix, []float64{
				float64(segment.Args[0].X) / 64, float64(segment.Args[0].Y) / 64,
				float64(segment.Args[1].X) / 64, float64(segment.Args[1].Y) / 64,
				float64(segment.Args[2].X) / 64, float64(segment.Args[2].Y) / 64,
			})
		}
	}
	if started {
		path.lineTo(matrix, first.x, first.y)
	}
}

func (path *legacyCanvasPath) lineTo(matrix [6]float64, x, y float64) {
	point := legacyCanvasTransform(matrix, x, y)
	if len(path.subpaths) == 0 {
		path.subpaths = append(path.subpaths, []legacyCanvasPoint{point})
		path.closed = append(path.closed, false)
		return
	}
	last := len(path.subpaths) - 1
	path.subpaths[last] = append(path.subpaths[last], point)
}

func canvasStrokeTextOutline(b *Bitmap, outline legacyCanvasPath, lineWidth float64, matrix []float64, rgba []float64, alpha float64, spec *canvasGradientSpec, clip *canvasClipMask) {
	subpaths := legacyStrokeSubpaths(outline, lineWidth)
	if len(subpaths) == 0 {
		return
	}
	replay := newCanvasReplay(b.W, b.H)
	coverage, bounds := replay.coverage(subpaths)
	if bounds.Empty() {
		return
	}
	if spec != nil {
		canvasFillCoverageGradient(b, coverage, bounds, clip, spec, alpha, matrix)
		return
	}
	canvasFillCoverage(b, canvasPackedColor(rgba, alpha), coverage, bounds, clip)
}

func canvasBlendGlyph(blend func(int, int, float64), dr image.Rectangle, mask image.Image, maskPoint image.Point, startX, hx float64, width, height int) {
	grid, gridW, gridH, originX, originY := canvasGlyphCoverage(mask)
	if gridW <= 0 || gridH <= 0 {
		return
	}
	baseX := dr.Min.X - maskPoint.X + originX
	baseY := dr.Min.Y - maskPoint.Y + originY
	if hx == 1 {
		for gy := 0; gy < gridH; gy++ {
			dstY := baseY + gy
			if dstY < 0 || dstY >= height {
				continue
			}
			for gx := 0; gx < gridW; gx++ {
				dstX := baseX + gx
				if dstX < 0 || dstX >= width {
					continue
				}
				if coverage := grid[gy*gridW+gx]; coverage > 0 {
					blend(dstX, dstY, coverage)
				}
			}
		}
		return
	}
	if hx <= 0 || !canvasFinite(hx) {
		return
	}
	for gy := 0; gy < gridH; gy++ {
		dstY := baseY + gy
		if dstY < 0 || dstY >= height {
			continue
		}
		row := grid[gy*gridW : (gy+1)*gridW]
		cumulative := make([]float64, gridW+1)
		for gx := 0; gx < gridW; gx++ {
			cumulative[gx+1] = cumulative[gx] + row[gx]
		}
		sample := func(position float64) float64 {
			if position <= 0 {
				return 0
			}
			if position >= float64(gridW) {
				return cumulative[gridW]
			}
			index := int(position)
			return cumulative[index] + (position-float64(index))*row[index]
		}
		left := startX + (float64(baseX)-startX)*hx
		right := startX + (float64(baseX+gridW)-startX)*hx
		if right <= left {
			continue
		}
		dstX0 := max(0, int(math.Floor(left)))
		dstX1 := min(width, int(math.Ceil(right)))
		for dstX := dstX0; dstX < dstX1; dstX++ {
			m0 := startX + (float64(dstX)-startX)/hx - float64(baseX)
			m1 := startX + (float64(dstX+1)-startX)/hx - float64(baseX)
			if m1 <= 0 || m0 >= float64(gridW) {
				continue
			}
			span := m1 - m0
			if span <= 0 {
				continue
			}
			coverage := (sample(m1) - sample(m0)) / span
			if coverage <= 0 {
				continue
			}
			if coverage > 1 {
				coverage = 1
			}
			blend(dstX, dstY, coverage)
		}
	}
}

func canvasGlyphCoverage(mask image.Image) ([]float64, int, int, int, int) {
	bounds := mask.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0, 0, 0
	}
	grid := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			_, _, _, a := mask.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			grid[y*w+x] = float64(a) / 65535
		}
	}
	return grid, w, h, bounds.Min.X, bounds.Min.Y
}

func replayCanonicalCanvasOps(b *Bitmap, ops []CanvasOp, width, height int) {
	replay := newCanvasReplay(width, height)
	for _, op := range ops {
		switch op.Method {
		case "save":
			if len(replay.stack) < maxCanvasStateStack {
				replay.stack = append(replay.stack, replay.clip)
			}
		case "restore":
			if len(replay.stack) > 0 {
				last := len(replay.stack) - 1
				replay.clip = replay.stack[last]
				replay.stack = replay.stack[:last]
			}
		case "reset":
			clear(b.RGBA)
			replay.clip = nil
			replay.stack = nil
		case canvasPaintMethod:
			args := op.Args
			if len(args) < 8 {
				continue
			}
			kind, _ := args[0].(string)
			subpaths, _ := args[1].([][]float64)
			rgba, _ := args[2].([]float64)
			alpha, _ := args[3].(float64)
			if len(rgba) < 4 || !canvasFinite(alpha) {
				continue
			}
			var gradient *canvasGradientSpec
			hasGradient := false
			if len(args) > 8 && args[8] != nil {
				if encoding, ok := args[8].([]float64); ok {
					hasGradient = true
					gradient = decodeCanvasGradient(encoding)
				}
			}
			if kind == "fillText" || kind == "strokeText" {
				if len(args) < 16 {
					continue
				}
				text, _ := args[9].(string)
				textX, _ := args[10].(float64)
				textY, _ := args[11].(float64)
				maxWidth, _ := args[12].(float64)
				align, _ := args[13].(string)
				baseline, _ := args[14].(string)
				isStroke, _ := args[15].(bool)
				matrix, _ := args[5].([]float64)
				fontString, _ := args[6].(string)
				lineWidth, _ := args[7].(float64)
				canvasDrawTextBitmap(b, rgba, alpha, matrix, fontString, text, textX, textY, maxWidth, align, baseline, isStroke, lineWidth, gradient, replay.clip)
				continue
			}
			coverage, bounds := replay.coverage(subpaths)
			if bounds.Empty() {
				continue
			}
			switch kind {
			case "clip":
				replay.clip = intersectCanvasClip(replay.clip, canvasClipFromCoverage(coverage, bounds, width, height))
			case "clear":
				canvasClearCoverage(b, coverage, bounds, replay.clip)
			case "fill":
				if hasGradient {
					if gradient != nil && len(gradient.stops) > 0 {
						matrix, _ := args[5].([]float64)
						canvasFillCoverageGradient(b, coverage, bounds, replay.clip, gradient, alpha, matrix)
					}
				} else {
					canvasFillCoverage(b, canvasPackedColor(rgba, alpha), coverage, bounds, replay.clip)
				}
			}
		}
	}
}

type canvasIntersection struct {
	x     float64
	delta int
}

func (replay *canvasReplay) coverage(subpaths [][]float64) ([]uint8, image.Rectangle) {
	clear(replay.mask.Pix)
	bounds := image.Rectangle{}
	validPaths := make([][]float64, 0, len(subpaths))
	for _, points := range subpaths {
		if len(points) < 6 || len(points)%2 != 0 {
			continue
		}
		valid := true
		for i := 0; i+1 < len(points); i += 2 {
			if !canvasFinite(points[i]) || !canvasFinite(points[i+1]) {
				valid = false
				break
			}
			x0, y0 := int(math.Floor(points[i])), int(math.Floor(points[i+1]))
			x1, y1 := int(math.Ceil(points[i]))+1, int(math.Ceil(points[i+1]))+1
			bounds = bounds.Union(image.Rect(x0, y0, x1, y1))
		}
		if valid {
			validPaths = append(validPaths, points)
		}
	}
	if bounds.Empty() {
		return nil, bounds
	}
	bounds = bounds.Intersect(image.Rect(0, 0, replay.width, replay.height))
	if bounds.Empty() {
		return nil, bounds
	}
	var intersections []canvasIntersection
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for subY := 0; subY < 4; subY++ {
			sampleY := float64(y) + (float64(subY)+0.5)/4
			intersections = intersections[:0]
			for _, points := range validPaths {
				count := len(points) / 2
				for i := 0; i < count; i++ {
					next := (i + 1) % count
					x1, y1 := points[i*2], points[i*2+1]
					x2, y2 := points[next*2], points[next*2+1]
					if y1 <= sampleY && y2 > sampleY {
						x := x1 + (sampleY-y1)*(x2-x1)/(y2-y1)
						intersections = append(intersections, canvasIntersection{x: x, delta: 1})
					} else if y2 <= sampleY && y1 > sampleY {
						x := x1 + (sampleY-y1)*(x2-x1)/(y2-y1)
						intersections = append(intersections, canvasIntersection{x: x, delta: -1})
					}
				}
			}
			if len(intersections) < 2 {
				continue
			}
			sort.Slice(intersections, func(i, j int) bool { return intersections[i].x < intersections[j].x })
			winding := 0
			previous := intersections[0].x
			for i := 0; i < len(intersections); {
				x := intersections[i].x
				if winding != 0 && x > previous {
					canvasAccumulateSpan(replay.mask.Pix, replay.width, y, previous, x)
				}
				for i < len(intersections) && intersections[i].x == x {
					winding += intersections[i].delta
					i++
				}
				previous = x
			}
		}
	}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			offset := y*replay.width + x
			replay.mask.Pix[offset] = byte((int(replay.mask.Pix[offset])*255 + 8) / 16)
		}
	}
	return replay.mask.Pix, bounds
}

func canvasAccumulateSpan(mask []byte, width, y int, left, right float64) {
	if left >= right {
		return
	}
	x0, x1 := max(0, int(math.Floor(left))), min(width, int(math.Ceil(right)))
	for x := x0; x < x1; x++ {
		sx0 := max(0, int(math.Ceil((left-float64(x))*4-0.5)))
		sx1 := min(4, int(math.Ceil((right-float64(x))*4-0.5)))
		if sx0 < sx1 {
			offset := y*width + x
			mask[offset] = byte(int(mask[offset]) + sx1 - sx0)
		}
	}
}

func canvasFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && math.Abs(value) <= maxCanvasCoordinate
}

func canvasPackedColor(rgba []float64, alpha float64) Color {
	if alpha < 0 {
		alpha = 0
	}
	if alpha > 1 {
		alpha = 1
	}
	a := uint8(math.Round(math.Max(0, math.Min(255, rgba[3])) * alpha))
	r := uint8(math.Max(0, math.Min(255, rgba[0])))
	g := uint8(math.Max(0, math.Min(255, rgba[1])))
	b := uint8(math.Max(0, math.Min(255, rgba[2])))
	return Color(uint32(r)*uint32(a)/255)<<24 |
		Color(uint32(g)*uint32(a)/255)<<16 |
		Color(uint32(b)*uint32(a)/255)<<8 |
		Color(a)
}

func canvasFillCoverage(b *Bitmap, source Color, coverage []uint8, bounds image.Rectangle, clip *canvasClipMask) {
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			cov := coverage[y*b.W+x]
			if clip != nil {
				cov = uint8((uint32(cov)*uint32(canvasClipAlpha(clip, x, y)) + 127) / 255)
			}
			if cov == 0 {
				continue
			}
			scaled := Color(uint32(source.R())*uint32(cov)+127)/255<<24 |
				Color(uint32(source.G())*uint32(cov)+127)/255<<16 |
				Color(uint32(source.B())*uint32(cov)+127)/255<<8 |
				Color(uint32(source.A())*uint32(cov)+127)/255
			b.Set(x, y, BlendOver(b.At(x, y), scaled))
		}
	}
}

func canvasClearCoverage(b *Bitmap, coverage []uint8, bounds image.Rectangle, clip *canvasClipMask) {
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			cov := coverage[y*b.W+x]
			if clip != nil {
				cov = uint8((uint32(cov)*uint32(canvasClipAlpha(clip, x, y)) + 127) / 255)
			}
			if cov == 0 {
				continue
			}
			keep := uint32(255 - cov)
			pixel := b.Pix(x, y)
			for channel := range pixel {
				pixel[channel] = byte((uint32(pixel[channel])*keep + 127) / 255)
			}
		}
	}
}

func canvasClipFromCoverage(coverage []uint8, bounds image.Rectangle, width, height int) *canvasClipMask {
	clip := &canvasClipMask{rows: make([][]canvasClipSpan, height)}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; {
			alpha := coverage[y*width+x]
			if alpha == 0 {
				x++
				continue
			}
			start := x
			for x < bounds.Max.X && coverage[y*width+x] == alpha {
				x++
			}
			clip.rows[y] = append(clip.rows[y], canvasClipSpan{x0: start, x1: x, alpha: alpha})
		}
	}
	return clip
}

func intersectCanvasClip(base, next *canvasClipMask) *canvasClipMask {
	if base == nil {
		return next
	}
	if next == nil {
		return base
	}
	out := &canvasClipMask{rows: make([][]canvasClipSpan, len(base.rows))}
	for y, a := range base.rows {
		b := next.rows[y]
		var spans []canvasClipSpan
		for i, j := 0, 0; i < len(a) && j < len(b); {
			x0, x1 := max(a[i].x0, b[j].x0), min(a[i].x1, b[j].x1)
			if x0 < x1 {
				alpha := uint8((uint32(a[i].alpha)*uint32(b[j].alpha) + 127) / 255)
				if alpha > 0 {
					spans = append(spans, canvasClipSpan{x0: x0, x1: x1, alpha: alpha})
				}
			}
			if a[i].x1 <= b[j].x1 {
				i++
			} else {
				j++
			}
		}
		out.rows[y] = spans
	}
	return out
}

func canvasClipAlpha(clip *canvasClipMask, x, y int) uint8 {
	if y < 0 || y >= len(clip.rows) {
		return 0
	}
	spans := clip.rows[y]
	lo, hi := 0, len(spans)
	for lo < hi {
		mid := (lo + hi) / 2
		if x < spans[mid].x0 {
			hi = mid
		} else if x >= spans[mid].x1 {
			lo = mid + 1
		} else {
			return spans[mid].alpha
		}
	}
	return 0
}

type legacyCanvasState struct {
	fill, stroke color.RGBA
	alpha        float64
	lineWidth    float64
	font         string
	matrix       [6]float64
	clip         *canvasClipMask
}

type legacyCanvasPoint struct {
	x, y float64
}

type legacyCanvasPath struct {
	subpaths [][]legacyCanvasPoint
	closed   []bool
	start    legacyCanvasPoint
}

func replayLegacyCanvasOps(b *Bitmap, ops []CanvasOp, width, height int) {
	replay := newCanvasReplay(width, height)
	state := legacyCanvasState{
		fill: color.RGBA{A: 255}, stroke: color.RGBA{A: 255},
		alpha: 1, lineWidth: 1, font: "10px sans-serif",
		matrix: [6]float64{1, 0, 0, 1, 0, 0},
	}
	var stack []legacyCanvasState
	var path legacyCanvasPath
	for _, op := range ops {
		switch op.Method {
		case "fillStyle":
			if c, ok := legacyCanvasColor(op.Args); ok {
				state.fill = c
			}
		case "strokeStyle":
			if c, ok := legacyCanvasColor(op.Args); ok {
				state.stroke = c
			}
		case "globalAlpha":
			if value, ok := legacyCanvasFloat(op.Args, 0); ok && value >= 0 && value <= 1 {
				state.alpha = value
			}
		case "lineWidth":
			if value, ok := legacyCanvasFloat(op.Args, 0); ok && value > 0 {
				state.lineWidth = value
			}
		case "font":
			if len(op.Args) > 0 {
				state.font, _ = op.Args[0].(string)
			}
		case "save":
			if len(stack) < maxCanvasStateStack {
				stack = append(stack, state)
			}
		case "restore":
			if len(stack) > 0 {
				state = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				replay.clip = state.clip
			}
		case "reset":
			clear(b.RGBA)
			state = legacyCanvasState{fill: color.RGBA{A: 255}, stroke: color.RGBA{A: 255}, alpha: 1, lineWidth: 1, font: "10px sans-serif", matrix: [6]float64{1, 0, 0, 1, 0, 0}}
			replay.clip = nil
			stack = nil
			path = legacyCanvasPath{}
		case "translate":
			x, okX := legacyCanvasFloat(op.Args, 0)
			y, okY := legacyCanvasFloat(op.Args, 1)
			if okX && okY {
				m := state.matrix
				next := m
				next[4], next[5] = m[0]*x+m[2]*y+m[4], m[1]*x+m[3]*y+m[5]
				state.matrix = next
			}
		case "scale":
			x, okX := legacyCanvasFloat(op.Args, 0)
			y, okY := legacyCanvasFloat(op.Args, 1)
			if okX && okY {
				m := state.matrix
				state.matrix = [6]float64{m[0] * x, m[1] * x, m[2] * y, m[3] * y, m[4], m[5]}
			}
		case "rotate":
			angle, ok := legacyCanvasFloat(op.Args, 0)
			if ok {
				m := state.matrix
				sin, cos := math.Sin(angle), math.Cos(angle)
				state.matrix = [6]float64{m[0]*cos + m[2]*sin, m[1]*cos + m[3]*sin, -m[0]*sin + m[2]*cos, -m[1]*sin + m[3]*cos, m[4], m[5]}
			}
		case "transform":
			values, ok := legacyCanvasFloats(op.Args, 6)
			if ok {
				m := state.matrix
				state.matrix = [6]float64{
					m[0]*values[0] + m[2]*values[1], m[1]*values[0] + m[3]*values[1],
					m[0]*values[2] + m[2]*values[3], m[1]*values[2] + m[3]*values[3],
					m[0]*values[4] + m[2]*values[5] + m[4], m[1]*values[4] + m[3]*values[5] + m[5],
				}
			}
		case "setTransform":
			if values, ok := legacyCanvasFloats(op.Args, 6); ok {
				state.matrix = [6]float64{values[0], values[1], values[2], values[3], values[4], values[5]}
			}
		case "resetTransform":
			state.matrix = [6]float64{1, 0, 0, 1, 0, 0}
		case "fillRect":
			if values, ok := legacyCanvasFloats(op.Args, 4); ok {
				subpaths := legacyRectSubpaths(values[0], values[1], values[2], values[3], state.matrix)
				canvasFillSubpaths(b, replay, subpaths, state.fill, state.alpha, replay.clip)
			}
		case "strokeRect":
			if values, ok := legacyCanvasFloats(op.Args, 4); ok {
				subpaths := legacyStrokeRectSubpaths(values, state.lineWidth, state.matrix)
				canvasFillSubpaths(b, replay, subpaths, state.stroke, state.alpha, replay.clip)
			}
		case "clearRect":
			if values, ok := legacyCanvasFloats(op.Args, 4); ok {
				subpaths := legacyRectSubpaths(values[0], values[1], values[2], values[3], state.matrix)
				coverage, bounds := replay.coverage(subpaths)
				canvasClearCoverage(b, coverage, bounds, replay.clip)
			}
		case "beginPath":
			path = legacyCanvasPath{}
		case "moveTo":
			if values, ok := legacyCanvasFloats(op.Args, 2); ok {
				point := legacyCanvasTransform(state.matrix, values[0], values[1])
				path.subpaths = append(path.subpaths, []legacyCanvasPoint{point})
				path.closed = append(path.closed, false)
				path.start = point
			}
		case "lineTo":
			if values, ok := legacyCanvasFloats(op.Args, 2); ok {
				point := legacyCanvasTransform(state.matrix, values[0], values[1])
				if len(path.subpaths) == 0 {
					path.subpaths = append(path.subpaths, []legacyCanvasPoint{{0, 0}, point})
					path.closed = append(path.closed, false)
				} else {
					last := len(path.subpaths) - 1
					path.subpaths[last] = append(path.subpaths[last], point)
				}
			}
		case "closePath":
			if len(path.subpaths) > 0 {
				last := len(path.subpaths) - 1
				path.closed[last] = true
				path.subpaths[last] = append(path.subpaths[last], path.start)
			}
		case "rect":
			if values, ok := legacyCanvasFloats(op.Args, 4); ok {
				points := []legacyCanvasPoint{{values[0], values[1]}, {values[0] + values[2], values[1]}, {values[0] + values[2], values[1] + values[3]}, {values[0], values[1] + values[3]}, {values[0], values[1]}}
				for i := range points {
					points[i] = legacyCanvasTransform(state.matrix, points[i].x, points[i].y)
				}
				path.subpaths = append(path.subpaths, points)
				path.closed = append(path.closed, true)
				path.start = points[0]
			}
		case "arc":
			if values, ok := legacyCanvasFloats(op.Args, 5); ok && values[2] >= 0 {
				counterclockwise := len(op.Args) > 5 && op.Args[5] == true
				path.appendArc(state.matrix, values, counterclockwise)
			}
		case "ellipse":
			if values, ok := legacyCanvasFloats(op.Args, 7); ok && values[2] >= 0 && values[3] >= 0 {
				counterclockwise := len(op.Args) > 7 && op.Args[7] == true
				path.appendEllipse(state.matrix, values, counterclockwise)
			}
		case "bezierCurveTo":
			if values, ok := legacyCanvasFloats(op.Args, 6); ok {
				path.appendBezier(state.matrix, values)
			}
		case "quadraticCurveTo":
			if values, ok := legacyCanvasFloats(op.Args, 4); ok {
				path.appendQuadratic(state.matrix, values)
			}
		case "fill":
			canvasFillSubpaths(b, replay, path.subpathsFloat(), state.fill, state.alpha, replay.clip)
		case "stroke":
			canvasFillSubpaths(b, replay, legacyStrokeSubpaths(path, state.lineWidth), state.stroke, state.alpha, replay.clip)
		case "clip":
			coverage, bounds := replay.coverage(path.subpathsFloat())
			replay.clip = intersectCanvasClip(replay.clip, canvasClipFromCoverage(coverage, bounds, width, height))
		}
	}
}

func legacyCanvasColor(args []interface{}) (color.RGBA, bool) {
	values, ok := legacyCanvasFloats(args, 4)
	if !ok {
		return color.RGBA{}, false
	}
	return color.RGBA{R: uint8(values[0]), G: uint8(values[1]), B: uint8(values[2]), A: uint8(values[3])}, true
}

func legacyCanvasFloat(args []interface{}, index int) (float64, bool) {
	if index >= len(args) {
		return 0, false
	}
	value := toFloat(args[index])
	return value, canvasFinite(value)
}

func legacyCanvasFloats(args []interface{}, count int) ([]float64, bool) {
	values := make([]float64, count)
	for i := range values {
		value, ok := legacyCanvasFloat(args, i)
		if !ok {
			return nil, false
		}
		values[i] = value
	}
	return values, true
}

func legacyCanvasTransform(matrix [6]float64, x, y float64) legacyCanvasPoint {
	return legacyCanvasPoint{x: matrix[0]*x + matrix[2]*y + matrix[4], y: matrix[1]*x + matrix[3]*y + matrix[5]}
}

func legacyRectSubpaths(x, y, width, height float64, matrix [6]float64) [][]float64 {
	points := []legacyCanvasPoint{{x, y}, {x + width, y}, {x + width, y + height}, {x, y + height}}
	values := make([]float64, 0, 8)
	for _, point := range points {
		point = legacyCanvasTransform(matrix, point.x, point.y)
		values = append(values, point.x, point.y)
	}
	return [][]float64{values}
}

func legacyStrokeRectSubpaths(values []float64, lineWidth float64, matrix [6]float64) [][]float64 {
	x, y, width, height := values[0], values[1], values[2], values[3]
	half := lineWidth / 2
	outer := legacyRectSubpaths(x-half, y-half, width+lineWidth, height+lineWidth, matrix)[0]
	if math.Abs(width) <= lineWidth || math.Abs(height) <= lineWidth {
		return [][]float64{outer}
	}
	innerX, innerY := x+half, y+half
	innerWidth, innerHeight := width-lineWidth, height-lineWidth
	if width < 0 {
		innerX, innerWidth = x-half, width+lineWidth
	}
	if height < 0 {
		innerY, innerHeight = y-half, height+lineWidth
	}
	inner := legacyRectSubpaths(innerX, innerY, innerWidth, innerHeight, matrix)[0]
	for i := 0; i+3 < len(inner); i += 4 {
		inner[i], inner[i+4], inner[i+5], inner[i+6] = inner[i+6], inner[i], inner[i+1], inner[i+2]
		break
	}
	return [][]float64{outer, inner}
}

func (path *legacyCanvasPath) subpathsFloat() [][]float64 {
	out := make([][]float64, 0, len(path.subpaths))
	for _, subpath := range path.subpaths {
		values := make([]float64, 0, len(subpath)*2)
		for _, point := range subpath {
			values = append(values, point.x, point.y)
		}
		out = append(out, values)
	}
	return out
}

func (path *legacyCanvasPath) appendArc(matrix [6]float64, values []float64, counterclockwise bool) {
	x, y, radius, start, end := values[0], values[1], values[2], values[3], values[4]
	delta := end - start
	if !counterclockwise && delta < 0 {
		delta += 2 * math.Pi
	} else if counterclockwise && delta > 0 {
		delta -= 2 * math.Pi
	}
	const steps = 64
	for i := 0; i <= steps; i++ {
		angle := start + delta*float64(i)/float64(steps)
		point := legacyCanvasTransform(matrix, x+radius*math.Cos(angle), y+radius*math.Sin(angle))
		if i == 0 {
			path.subpaths = append(path.subpaths, []legacyCanvasPoint{point})
			path.closed = append(path.closed, false)
			path.start = point
		} else {
			last := len(path.subpaths) - 1
			path.subpaths[last] = append(path.subpaths[last], point)
		}
	}
}

func (path *legacyCanvasPath) appendEllipse(matrix [6]float64, values []float64, counterclockwise bool) {
	x, y, rx, ry, rotation, start, end := values[0], values[1], values[2], values[3], values[4], values[5], values[6]
	delta := end - start
	if !counterclockwise && delta < 0 {
		delta += 2 * math.Pi
	} else if counterclockwise && delta > 0 {
		delta -= 2 * math.Pi
	}
	const steps = 64
	cos, sin := math.Cos(rotation), math.Sin(rotation)
	for i := 0; i <= steps; i++ {
		angle := start + delta*float64(i)/float64(steps)
		px, py := rx*math.Cos(angle), ry*math.Sin(angle)
		point := legacyCanvasTransform(matrix, x+px*cos-py*sin, y+px*sin+py*cos)
		if i == 0 {
			path.subpaths = append(path.subpaths, []legacyCanvasPoint{point})
			path.closed = append(path.closed, false)
			path.start = point
		} else {
			last := len(path.subpaths) - 1
			path.subpaths[last] = append(path.subpaths[last], point)
		}
	}
}

func (path *legacyCanvasPath) appendBezier(matrix [6]float64, values []float64) {
	start := legacyCanvasPoint{}
	if len(path.subpaths) > 0 {
		points := path.subpaths[len(path.subpaths)-1]
		start = points[len(points)-1]
	}
	cp1 := legacyCanvasTransform(matrix, values[0], values[1])
	cp2 := legacyCanvasTransform(matrix, values[2], values[3])
	end := legacyCanvasTransform(matrix, values[4], values[5])
	for i := 1; i <= 16; i++ {
		t := float64(i) / 16
		it := 1 - t
		point := legacyCanvasPoint{
			x: it*it*it*start.x + 3*it*it*t*cp1.x + 3*it*t*t*cp2.x + t*t*t*end.x,
			y: it*it*it*start.y + 3*it*it*t*cp1.y + 3*it*t*t*cp2.y + t*t*t*end.y,
		}
		if len(path.subpaths) == 0 {
			path.subpaths = append(path.subpaths, []legacyCanvasPoint{point})
			path.closed = append(path.closed, false)
		} else {
			last := len(path.subpaths) - 1
			path.subpaths[last] = append(path.subpaths[last], point)
		}
	}
}

func (path *legacyCanvasPath) appendQuadratic(matrix [6]float64, values []float64) {
	start := legacyCanvasPoint{}
	if len(path.subpaths) > 0 {
		points := path.subpaths[len(path.subpaths)-1]
		start = points[len(points)-1]
	}
	control := legacyCanvasTransform(matrix, values[0], values[1])
	end := legacyCanvasTransform(matrix, values[2], values[3])
	for i := 1; i <= 16; i++ {
		t := float64(i) / 16
		it := 1 - t
		point := legacyCanvasPoint{x: it*it*start.x + 2*it*t*control.x + t*t*end.x, y: it*it*start.y + 2*it*t*control.y + t*t*end.y}
		if len(path.subpaths) == 0 {
			path.subpaths = append(path.subpaths, []legacyCanvasPoint{point})
			path.closed = append(path.closed, false)
		} else {
			last := len(path.subpaths) - 1
			path.subpaths[last] = append(path.subpaths[last], point)
		}
	}
}

func legacyStrokeSubpaths(path legacyCanvasPath, lineWidth float64) [][]float64 {
	if lineWidth <= 0 {
		return nil
	}
	half := lineWidth / 2
	var out [][]float64
	for _, subpath := range path.subpaths {
		for i := 0; i+1 < len(subpath); i++ {
			a, b := subpath[i], subpath[i+1]
			dx, dy := b.x-a.x, b.y-a.y
			length := math.Hypot(dx, dy)
			if length == 0 {
				continue
			}
			nx, ny := -dy/length*half, dx/length*half
			out = append(out, []float64{a.x + nx, a.y + ny, b.x + nx, b.y + ny, b.x - nx, b.y - ny, a.x - nx, a.y - ny})
		}
	}
	return out
}

func canvasFillSubpaths(b *Bitmap, replay *canvasReplay, subpaths [][]float64, source color.RGBA, alpha float64, clip *canvasClipMask) {
	coverage, bounds := replay.coverage(subpaths)
	if bounds.Empty() {
		return
	}
	rgba := []float64{float64(source.R), float64(source.G), float64(source.B), float64(source.A)}
	canvasFillCoverage(b, canvasPackedColor(rgba, alpha), coverage, bounds, clip)
}

func toFloat(v interface{}) float64 {
	switch val := v.(type) {
	case float64:
		return val
	case float32:
		return float64(val)
	case int:
		return float64(val)
	case int64:
		return float64(val)
	default:
		return 0
	}
}
