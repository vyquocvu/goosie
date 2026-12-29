package js

import (
	"image"
	"math"
	"sort"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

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

func canvasPackedPremultiplied(pr, pg, pb, pa float64) uint32 {
	clamp := func(value float64) uint32 {
		if value < 0 || math.IsNaN(value) {
			return 0
		}
		if value > 255 {
			return 255
		}
		return uint32(math.Round(value))
	}
	return clamp(pr)<<24 | clamp(pg)<<16 | clamp(pb)<<8 | clamp(pa)
}

func canvasFillCoverageGradient(pixels []byte, width int, coverage []uint8, bounds image.Rectangle, clip *canvasClipMask, spec *canvasGradientSpec, alpha float64, matrix []float64) {
	inverse, ok := canvasInverseMatrix(matrix)
	if !ok || spec == nil {
		return
	}
	alpha = canvasClampAlpha(alpha)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			cov := coverage[y*width+x]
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
			offset := (y*width + x) * 4
			dst := uint32(pixels[offset])<<24 | uint32(pixels[offset+1])<<16 | uint32(pixels[offset+2])<<8 | uint32(pixels[offset+3])
			out := canvasBlendOver(dst, scaled)
			pixels[offset], pixels[offset+1], pixels[offset+2], pixels[offset+3] = byte(out>>24), byte(out>>16&0xff), byte(out>>8&0xff), byte(out)
		}
	}
}

func canvasDrawTextPixels(pixels []byte, width, height int, rgba []float64, alpha float64, matrix []float64, fontString string, text string, x, y, maxWidth float64, align string, baseline string, stroke bool, lineWidth float64, spec *canvasGradientSpec, clip *canvasClipMask) {
	if len(pixels) == 0 || width <= 0 || height <= 0 || text == "" {
		return
	}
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
	source := canvasFontSource(fontSpec)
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
		var scaled uint32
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
			sr := uint32(uint8(basePacked>>24)) * uint32(coverage*255+0.5) / 255
			sg := uint32(uint8(basePacked>>16&0xff)) * uint32(coverage*255+0.5) / 255
			sb := uint32(uint8(basePacked>>8&0xff)) * uint32(coverage*255+0.5) / 255
			sa := uint32(uint8(basePacked)) * uint32(coverage*255+0.5) / 255
			scaled = sr<<24 | sg<<16 | sb<<8 | sa
		}
		if uint8(scaled) == 0 {
			return
		}
		offset := (dstY*width + dstX) * 4
		dst := uint32(pixels[offset])<<24 | uint32(pixels[offset+1])<<16 | uint32(pixels[offset+2])<<8 | uint32(pixels[offset+3])
		out := canvasBlendOver(dst, scaled)
		pixels[offset], pixels[offset+1], pixels[offset+2], pixels[offset+3] = byte(out>>24), byte(out>>16&0xff), byte(out>>8&0xff), byte(out)
	}
	currentX := startX
	var previous rune
	hasPrevious := false
	var outline canvasPath
	var outlineBuffer sfnt.Buffer
	for _, current := range text {
		current = canvasTextSpace(current)
		if hasPrevious {
			currentX += float64(face.Kern(previous, current)) / 64
		}
		dot := fixed.Point26_6{X: fixed.Int26_6(math.Round(currentX * 64)), Y: fixed.Int26_6(math.Round(dotY * 64))}
		dr, mask, maskPoint, advance, glyphOK := face.Glyph(dot, current)
		if stroke {
			canvasAppendGlyphOutline(&outline, source, &outlineBuffer, current, fixed.Int26_6(math.Round(fontSpec.size*64)), currentX, dotY, startX, hx)
		} else if glyphOK && mask != nil && !dr.Empty() {
			canvasBlendGlyph(blendPixel, dr, mask, maskPoint, startX, hx, width, height)
		}
		currentX += float64(advance) / 64
		previous = current
		hasPrevious = true
	}
	if stroke {
		canvasStrokeTextPixels(pixels, width, height, outline, lineWidth, matrix, rgba, alpha, spec, clip)
	}
}

func canvasBlendGlyph(blend func(int, int, float64), dr image.Rectangle, mask image.Image, maskPoint image.Point, startX, hx float64, width, height int) {
	bounds := mask.Bounds()
	gridW, gridH := bounds.Dx(), bounds.Dy()
	if gridW <= 0 || gridH <= 0 {
		return
	}
	grid := make([]float64, gridW*gridH)
	for gy := 0; gy < gridH; gy++ {
		for gx := 0; gx < gridW; gx++ {
			_, _, _, a := mask.At(bounds.Min.X+gx, bounds.Min.Y+gy).RGBA()
			grid[gy*gridW+gx] = float64(a) / 65535
		}
	}
	baseX := dr.Min.X - maskPoint.X
	baseY := dr.Min.Y - maskPoint.Y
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

func canvasAppendGlyphOutline(path *canvasPath, source *opentype.Font, buf *sfnt.Buffer, current rune, ppem fixed.Int26_6, originX, originY, anchorX, hx float64) {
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
	identity := [6]float64{1, 0, 0, 1, 0, 0}
	point := func(p fixed.Point26_6) canvasPoint {
		x := originX + float64(p.X)/64
		return canvasPoint{x: anchorX + (x-anchorX)*hx, y: originY + float64(p.Y)/64}
	}
	started := false
	var first canvasPoint
	for _, segment := range segments {
		switch segment.Op {
		case sfnt.SegmentOpMoveTo:
			if started {
				path.line(first)
			}
			first = point(segment.Args[0])
			path.move(first)
			started = true
		case sfnt.SegmentOpLineTo:
			path.line(point(segment.Args[0]))
		case sfnt.SegmentOpQuadTo:
			control := point(segment.Args[0])
			end := point(segment.Args[1])
			path.quadratic([]float64{control.x, control.y, end.x, end.y}, identity)
		case sfnt.SegmentOpCubeTo:
			firstControl := point(segment.Args[0])
			secondControl := point(segment.Args[1])
			end := point(segment.Args[2])
			path.bezier([]float64{firstControl.x, firstControl.y, secondControl.x, secondControl.y, end.x, end.y}, identity)
		}
	}
	if started {
		path.line(first)
	}
}

func canvasStrokeTextPixels(pixels []byte, width, height int, outline canvasPath, lineWidth float64, matrix []float64, rgba []float64, alpha float64, spec *canvasGradientSpec, clip *canvasClipMask) {
	stroked := canvasStrokePath(outline, lineWidth, [6]float64{1, 0, 0, 1, 0, 0})
	if len(stroked.subpaths) == 0 {
		return
	}
	subpaths := make([][]float64, 0, len(stroked.subpaths))
	for _, subpath := range stroked.subpaths {
		points := make([]float64, 0, len(subpath.points)*2)
		for _, point := range subpath.points {
			if !canvasFinite(point.x) || !canvasFinite(point.y) {
				continue
			}
			points = append(points, point.x, point.y)
		}
		if len(points) >= 6 {
			subpaths = append(subpaths, points)
		}
	}
	if len(subpaths) == 0 {
		return
	}
	replay := newCanvasReplay(width, height)
	coverage, bounds := replay.coverage(subpaths)
	if bounds.Empty() {
		return
	}
	if spec != nil {
		canvasFillCoverageGradient(pixels, width, coverage, bounds, clip, spec, alpha, matrix)
		return
	}
	canvasFillCoverage(pixels, width, canvasPackedColor(rgba, alpha), coverage, bounds, clip)
}

func canvasTextSpace(current rune) rune {
	switch current {
	case '\t', '\n', '\r', '\f':
		return ' '
	}
	return current
}

func replayCanvasPixels(pixels []byte, width, height int, ops []canvasDrawOp) {
	if width <= 0 || height <= 0 || len(pixels) < width*height*4 {
		return
	}
	clear(pixels)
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
			clear(pixels)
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
				canvasDrawTextPixels(pixels, width, height, rgba, alpha, matrix, fontString, text, textX, textY, maxWidth, align, baseline, isStroke, lineWidth, gradient, replay.clip)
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
				canvasClearCoverage(pixels, width, coverage, bounds, replay.clip)
			case "fill":
				if hasGradient {
					if gradient != nil && len(gradient.stops) > 0 {
						matrix, _ := args[5].([]float64)
						canvasFillCoverageGradient(pixels, width, coverage, bounds, replay.clip, gradient, alpha, matrix)
					}
				} else {
					source := canvasPackedColor(rgba, alpha)
					canvasFillCoverage(pixels, width, source, coverage, bounds, replay.clip)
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

func canvasPackedColor(rgba []float64, alpha float64) uint32 {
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
	return uint32(uint32(r)*uint32(a)/255)<<24 |
		uint32(uint32(g)*uint32(a)/255)<<16 |
		uint32(uint32(b)*uint32(a)/255)<<8 |
		uint32(a)
}

func canvasFillCoverage(pixels []byte, width int, source uint32, coverage []uint8, bounds image.Rectangle, clip *canvasClipMask) {
	sa := uint8(source)
	sr, sg, sb := uint8(source>>24), uint8(source>>16&0xff), uint8(source>>8&0xff)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			cov := coverage[y*width+x]
			if clip != nil {
				cov = uint8((uint32(cov)*uint32(canvasClipAlpha(clip, x, y)) + 127) / 255)
			}
			if cov == 0 {
				continue
			}
			scaled := uint32(uint32(sr)*uint32(cov)+127)/255<<24 |
				uint32(uint32(sg)*uint32(cov)+127)/255<<16 |
				uint32(uint32(sb)*uint32(cov)+127)/255<<8 |
				uint32(uint32(sa)*uint32(cov)+127)/255
			offset := (y*width + x) * 4
			dst := uint32(pixels[offset])<<24 | uint32(pixels[offset+1])<<16 | uint32(pixels[offset+2])<<8 | uint32(pixels[offset+3])
			out := canvasBlendOver(dst, scaled)
			pixels[offset], pixels[offset+1], pixels[offset+2], pixels[offset+3] = byte(out>>24), byte(out>>16&0xff), byte(out>>8&0xff), byte(out)
		}
	}
}

func canvasClearCoverage(pixels []byte, width int, coverage []uint8, bounds image.Rectangle, clip *canvasClipMask) {
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			cov := coverage[y*width+x]
			if clip != nil {
				cov = uint8((uint32(cov)*uint32(canvasClipAlpha(clip, x, y)) + 127) / 255)
			}
			if cov == 0 {
				continue
			}
			keep := uint32(255 - cov)
			offset := (y*width + x) * 4
			for channel := 0; channel < 4; channel++ {
				pixels[offset+channel] = byte((uint32(pixels[offset+channel])*keep + 127) / 255)
			}
		}
	}
}

func canvasBlendOver(dst, src uint32) uint32 {
	sa := uint32(uint8(src))
	if sa == 255 {
		return src
	}
	if sa == 0 {
		return dst
	}
	inv := 255 - sa
	r := (uint32(uint8(src>>24))*255 + uint32(uint8(dst>>24))*inv + 127) / 255
	g := (uint32(uint8(src>>16&0xff))*255 + uint32(uint8(dst>>16&0xff))*inv + 127) / 255
	b := (uint32(uint8(src>>8&0xff))*255 + uint32(uint8(dst>>8&0xff))*inv + 127) / 255
	a := (sa*255 + uint32(uint8(dst))*inv + 127) / 255
	return r<<24 | g<<16 | b<<8 | a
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

func copyCanvasRegion(dst []byte, dstWidth, dstHeight, x, y int, src []byte, srcWidth, srcHeight int) {
	for row := 0; row < dstHeight; row++ {
		srcY := int64(y) + int64(row)
		if srcY < 0 || srcY >= int64(srcHeight) {
			continue
		}
		for col := 0; col < dstWidth; col++ {
			srcX := int64(x) + int64(col)
			if srcX < 0 || srcX >= int64(srcWidth) {
				continue
			}
			srcOffset := int(srcY)*srcWidth*4 + int(srcX)*4
			dstOffset := (row*dstWidth + col) * 4
			a := int(src[srcOffset+3])
			if a == 0 {
				continue
			}
			for channel := 0; channel < 3; channel++ {
				value := (int(src[srcOffset+channel])*255 + a/2) / a
				if value > 255 {
					value = 255
				}
				dst[dstOffset+channel] = byte(value)
			}
			dst[dstOffset+3] = byte(a)
		}
	}
}
