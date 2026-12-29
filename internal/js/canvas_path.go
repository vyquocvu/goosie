package js

import (
	"math"
	"strings"

	"github.com/dop251/goja"
)

func (r *Runtime) canvasPaintArgs(kind string, path canvasPath, rule string, rgba [4]uint8, alpha float64, matrix [6]float64, font string, lineWidth float64, gradient []float64) []interface{} {
	subpaths := make([][]float64, 0, len(path.subpaths))
	for _, subpath := range path.subpaths {
		if len(subpath.points) == 0 {
			continue
		}
		points := make([]float64, 0, len(subpath.points)*2)
		for _, point := range subpath.points {
			if !canvasFinite(point.x) || !canvasFinite(point.y) {
				continue
			}
			points = append(points, point.x, point.y)
		}
		if len(points) >= 4 {
			subpaths = append(subpaths, points)
		}
	}
	stateMatrix := make([]float64, len(matrix))
	copy(stateMatrix, matrix[:])
	var gradientArg interface{}
	if gradient != nil {
		gradientArg = gradient
	}
	return []interface{}{kind, subpaths, []float64{float64(rgba[0]), float64(rgba[1]), float64(rgba[2]), float64(rgba[3])}, alpha, rule, stateMatrix, font, lineWidth, gradientArg}
}

func (r *Runtime) canvasPathArgument(call goja.FunctionCall) ([]canvasDrawOp, string) {
	rule := "nonzero"
	if len(call.Arguments) == 0 {
		return nil, rule
	}
	if text, ok := call.Arguments[0].Export().(string); ok {
		rule = strings.ToLower(text)
		if rule != "evenodd" {
			rule = "nonzero"
		}
		return nil, rule
	}
	pathObj, ok := call.Arguments[0].(*goja.Object)
	if !ok {
		return nil, rule
	}
	if len(call.Arguments) > 1 {
		rule = strings.ToLower(call.Arguments[1].String())
		if rule != "evenodd" {
			rule = "nonzero"
		}
	}
	pOpsVal := pathObj.Get("__path_ops__")
	if pOpsVal == nil || goja.IsUndefined(pOpsVal) {
		return nil, rule
	}
	fn, ok := goja.AssertFunction(pOpsVal)
	if !ok {
		return nil, rule
	}
	res, err := fn(pathObj)
	if err != nil {
		return nil, rule
	}
	ops, _ := res.Export().([]canvasDrawOp)
	return append([]canvasDrawOp{}, ops...), rule
}

func canvasRectPoints(x, y, width, height float64) []canvasPoint {
	return []canvasPoint{{x, y}, {x + width, y}, {x + width, y + height}, {x, y + height}, {x, y}}
}

func (path *canvasPath) transform(matrix [6]float64) {
	for i := range path.subpaths {
		for j := range path.subpaths[i].points {
			path.subpaths[i].points[j] = canvasTransformPoint(matrix, path.subpaths[i].points[j].x, path.subpaths[i].points[j].y)
		}
	}
}

func (path *canvasPath) move(point canvasPoint) {
	path.subpaths = append(path.subpaths, canvasSubpath{points: []canvasPoint{point}})
}

func (path *canvasPath) line(point canvasPoint) {
	if len(path.subpaths) == 0 {
		path.subpaths = append(path.subpaths, canvasSubpath{points: []canvasPoint{{0, 0}, point}})
		return
	}
	last := &path.subpaths[len(path.subpaths)-1]
	last.points = append(last.points, point)
}

func (path *canvasPath) close() {
	if len(path.subpaths) == 0 {
		return
	}
	last := &path.subpaths[len(path.subpaths)-1]
	if len(last.points) == 0 {
		return
	}
	last.closed = true
	first := last.points[0]
	lastPoint := last.points[len(last.points)-1]
	if first != lastPoint {
		last.points = append(last.points, first)
	}
}

func (path *canvasPath) rect(points []canvasPoint, matrix [6]float64) {
	for i := range points {
		points[i] = canvasTransformPoint(matrix, points[i].x, points[i].y)
	}
	path.subpaths = append(path.subpaths, canvasSubpath{points: points, closed: true})
}

func (path *canvasPath) arc(x, y, radius, start, end float64, counterclockwise bool, matrix [6]float64) {
	delta := end - start
	if !counterclockwise && delta < 0 {
		delta += 2 * math.Pi
	} else if counterclockwise && delta > 0 {
		delta -= 2 * math.Pi
	}
	scale := math.Max(math.Abs(matrix[0]), math.Abs(matrix[1]))
	scale = math.Max(scale, math.Max(math.Abs(matrix[2]), math.Abs(matrix[3])))
	steps := int(math.Ceil(math.Abs(delta) * math.Max(radius*scale, 1) / 0.5))
	if steps < 16 {
		steps = 8
	}
	if steps > 512 {
		steps = 512
	}
	if len(path.subpaths) > 0 {
		last := &path.subpaths[len(path.subpaths)-1]
		if len(last.points) > 0 {
			first := canvasTransformPoint(matrix, x+radius*math.Cos(start), y+radius*math.Sin(start))
			last.points = append(last.points, first)
		}
	}
	startPoint := canvasTransformPoint(matrix, x+radius*math.Cos(start), y+radius*math.Sin(start))
	if len(path.subpaths) == 0 || len(path.subpaths[len(path.subpaths)-1].points) == 0 {
		path.move(startPoint)
	}
	for i := 1; i <= steps; i++ {
		angle := start + delta*float64(i)/float64(steps)
		point := canvasPoint{x + radius*math.Cos(angle), y + radius*math.Sin(angle)}
		path.line(canvasTransformPoint(matrix, point.x, point.y))
	}
}

func (path *canvasPath) ellipse(args []float64, counterclockwise bool, matrix [6]float64) {
	cx, cy, rx, ry, rotation, start, end := args[0], args[1], args[2], args[3], args[4], args[5], args[6]
	delta := end - start
	if !counterclockwise && delta < 0 {
		delta += 2 * math.Pi
	} else if counterclockwise && delta > 0 {
		delta -= 2 * math.Pi
	}
	steps := 64
	cosRot, sinRot := math.Cos(rotation), math.Sin(rotation)
	for i := 0; i <= steps; i++ {
		angle := start + delta*float64(i)/float64(steps)
		x, y := rx*math.Cos(angle), ry*math.Sin(angle)
		point := canvasTransformPoint(matrix, cx+x*cosRot-y*sinRot, cy+x*sinRot+y*cosRot)
		if i == 0 {
			path.move(point)
		} else {
			path.line(point)
		}
	}
}

func (path *canvasPath) bezier(args []float64, matrix [6]float64) {
	if len(path.subpaths) == 0 {
		path.move(canvasPoint{})
	}
	last := path.subpaths[len(path.subpaths)-1]
	start := last.points[len(last.points)-1]
	for i := 1; i <= 16; i++ {
		t := float64(i) / 16
		it := 1 - t
		x := it*it*it*start.x + 3*it*it*t*canvasTransformPoint(matrix, args[0], args[1]).x + 3*it*t*t*canvasTransformPoint(matrix, args[2], args[3]).x + t*t*t*canvasTransformPoint(matrix, args[4], args[5]).x
		y := it*it*it*start.y + 3*it*it*t*canvasTransformPoint(matrix, args[0], args[1]).y + 3*it*t*t*canvasTransformPoint(matrix, args[2], args[3]).y + t*t*t*canvasTransformPoint(matrix, args[4], args[5]).y
		path.line(canvasPoint{x, y})
	}
}

func (path *canvasPath) quadratic(args []float64, matrix [6]float64) {
	if len(path.subpaths) == 0 {
		path.move(canvasPoint{})
	}
	last := path.subpaths[len(path.subpaths)-1]
	start := last.points[len(last.points)-1]
	control := canvasTransformPoint(matrix, args[0], args[1])
	end := canvasTransformPoint(matrix, args[2], args[3])
	for i := 1; i <= 16; i++ {
		t := float64(i) / 16
		it := 1 - t
		path.line(canvasPoint{it*it*start.x + 2*it*t*control.x + t*t*end.x, it*it*start.y + 2*it*t*control.y + t*t*end.y})
	}
}

func (path *canvasPath) roundRect(x, y, width, height float64, radii []float64, matrix [6]float64) {
	r := 0.0
	if len(radii) > 0 {
		r = radii[0]
	}
	if r < 0 {
		r = 0
	}
	r = math.Min(r, math.Min(math.Abs(width)/2, math.Abs(height)/2))
	points := []canvasPoint{{x + r, y}, {x + width - r, y}, {x + width, y + r}, {x + width, y + height - r}, {x + width - r, y + height}, {x + r, y + height}, {x, y + height - r}, {x, y + r}, {x + r, y}}
	for i := range points {
		points[i] = canvasTransformPoint(matrix, points[i].x, points[i].y)
	}
	path.subpaths = append(path.subpaths, canvasSubpath{points: points, closed: true})
}

func canvasPathFromOps(ops []canvasDrawOp, matrix [6]float64) canvasPath {
	var path canvasPath
	for _, op := range ops {
		args := make([]float64, 0, len(op.Args))
		flag := false
		valid := true
		for _, arg := range op.Args {
			switch value := arg.(type) {
			case float64:
				if !canvasFinite(value) {
					valid = false
				} else {
					args = append(args, value)
				}
			case bool:
				flag = value
			}
		}
		if !valid {
			continue
		}
		switch op.Method {
		case "beginPath":
			path = canvasPath{}
		case "moveTo":
			if len(args) >= 2 {
				path.move(canvasTransformPoint(matrix, args[0], args[1]))
			}
		case "lineTo":
			if len(args) >= 2 {
				path.line(canvasTransformPoint(matrix, args[0], args[1]))
			}
		case "closePath":
			path.close()
		case "rect":
			if len(args) >= 4 {
				path.rect(canvasRectPoints(args[0], args[1], args[2], args[3]), matrix)
			}
		case "arc":
			if len(args) >= 5 && args[2] >= 0 {
				path.arc(args[0], args[1], args[2], args[3], args[4], flag, matrix)
			}
		case "ellipse":
			if len(args) >= 7 && args[2] >= 0 && args[3] >= 0 {
				path.ellipse(args[:7], flag, matrix)
			}
		case "bezierCurveTo":
			if len(args) >= 6 {
				path.bezier(args[:6], matrix)
			}
		case "quadraticCurveTo":
			if len(args) >= 4 {
				path.quadratic(args[:4], matrix)
			}
		case "roundRect":
			if len(args) >= 5 {
				path.roundRect(args[0], args[1], args[2], args[3], []float64{args[4]}, matrix)
			}
		}
	}
	return path
}

func canvasStrokePath(path canvasPath, lineWidth float64, matrix [6]float64) canvasPath {
	if lineWidth <= 0 || !canvasFinite(lineWidth) {
		return canvasPath{}
	}
	user := cloneCanvasPath(path)
	if determinant := matrix[0]*matrix[3] - matrix[1]*matrix[2]; math.Abs(determinant) > 1e-12 {
		inverse := [6]float64{matrix[3] / determinant, -matrix[1] / determinant, -matrix[2] / determinant, matrix[0] / determinant, 0, 0}
		inverse[4] = -(inverse[0]*matrix[4] + inverse[2]*matrix[5])
		inverse[5] = -(inverse[1]*matrix[4] + inverse[3]*matrix[5])
		user.transform(inverse)
	}
	half := lineWidth / 2
	var outline canvasPath
	for _, subpath := range user.subpaths {
		points := subpath.points
		closed := subpath.closed
		if closed && len(points) > 1 && points[0] == points[len(points)-1] {
			points = points[:len(points)-1]
		}
		if len(points) < 2 {
			continue
		}
		segmentCount := len(points) - 1
		if closed {
			segmentCount = len(points)
		}
		if segmentCount == 0 {
			continue
		}
		segments := make([][2]canvasPoint, segmentCount)
		for i := 0; i < segmentCount; i++ {
			segments[i] = [2]canvasPoint{points[i], points[(i+1)%len(points)]}
		}
		left := make([]canvasPoint, segmentCount)
		right := make([]canvasPoint, segmentCount)
		leftEnd := make([]canvasPoint, segmentCount)
		rightEnd := make([]canvasPoint, segmentCount)
		for i, segment := range segments {
			dx, dy := segment[1].x-segment[0].x, segment[1].y-segment[0].y
			length := math.Hypot(dx, dy)
			if length == 0 {
				left[i], right[i] = segment[0], segment[0]
				leftEnd[i], rightEnd[i] = segment[1], segment[1]
				continue
			}
			nx, ny := -dy/length*half, dx/length*half
			left[i] = canvasPoint{segment[0].x + nx, segment[0].y + ny}
			right[i] = canvasPoint{segment[0].x - nx, segment[0].y - ny}
			leftEnd[i] = canvasPoint{segment[1].x + nx, segment[1].y + ny}
			rightEnd[i] = canvasPoint{segment[1].x - nx, segment[1].y - ny}
		}
		leftSide := make([]canvasPoint, 0, segmentCount+1)
		rightSide := make([]canvasPoint, 0, segmentCount+1)
		if closed {
			for i := 0; i < segmentCount; i++ {
				prev := (i + segmentCount - 1) % segmentCount
				leftSide = append(leftSide, canvasOffsetJoin(left[prev], leftEnd[prev], left[i], leftEnd[i], half))
				rightSide = append(rightSide, canvasOffsetJoin(right[prev], rightEnd[prev], right[i], rightEnd[i], half))
			}
		} else {
			leftSide = append(leftSide, left[0])
			rightSide = append(rightSide, right[0])
			for i := 1; i < segmentCount; i++ {
				leftSide = append(leftSide, canvasOffsetJoin(left[i-1], leftEnd[i-1], left[i], leftEnd[i], half))
				rightSide = append(rightSide, canvasOffsetJoin(right[i-1], rightEnd[i-1], right[i], rightEnd[i], half))
			}
			leftSide = append(leftSide, left[segmentCount-1])
			rightSide = append(rightSide, right[segmentCount-1])
			last := segments[segmentCount-1]
			dx, dy := last[1].x-last[0].x, last[1].y-last[0].y
			length := math.Hypot(dx, dy)
			if length > 0 {
				nx, ny := -dy/length*half, dx/length*half
				leftSide = append(leftSide, canvasPoint{last[1].x + nx, last[1].y + ny})
				rightSide = append(rightSide, canvasPoint{last[1].x - nx, last[1].y - ny})
			}
		}
		polygon := append([]canvasPoint(nil), leftSide...)
		for i := len(rightSide) - 1; i >= 0; i-- {
			polygon = append(polygon, rightSide[i])
		}
		if canvasPolygonArea(polygon) < 0 {
			for i, j := 0, len(polygon)-1; i < j; i, j = i+1, j-1 {
				polygon[i], polygon[j] = polygon[j], polygon[i]
			}
		}
		outline.subpaths = append(outline.subpaths, canvasSubpath{points: polygon, closed: true})
	}
	outline.transform(matrix)
	return outline
}

func canvasOffsetJoin(a, b, c, d canvasPoint, limit float64) canvasPoint {
	v1x, v1y := b.x-a.x, b.y-a.y
	v2x, v2y := d.x-c.x, d.y-c.y
	denominator := v1x*v2y - v1y*v2x
	if math.Abs(denominator) < 1e-12 {
		return c
	}
	t := ((c.x-a.x)*v2y - (c.y-a.y)*v2x) / denominator
	point := canvasPoint{a.x + t*v1x, a.y + t*v1y}
	if math.Hypot(point.x-c.x, point.y-c.y) > limit*10 {
		return c
	}
	return point
}

func canvasPolygonArea(points []canvasPoint) float64 {
	var area float64
	for i := 0; i+1 < len(points); i++ {
		area += points[i].x*points[i+1].y - points[i+1].x*points[i].y
	}
	return area / 2
}
