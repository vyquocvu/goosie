package js

import (
	"math"
	"sort"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) jsElementsFromPoint(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil || len(call.Arguments) < 2 {
		return newJSArray(r.vm, nil)
	}
	x, y := call.Arguments[0].ToFloat(), call.Arguments[1].ToFloat()
	if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return newJSArray(r.vm, nil)
	}
	provider := r.layoutGeometryProvider()
	if provider == nil {
		return newJSArray(r.vm, nil)
	}
	type hit struct {
		node  *dom.Node
		order int
	}
	var hits []hit
	r.scrollMu.Lock()
	rootX, rootY := r.windowScrollX, r.windowScrollY
	r.scrollMu.Unlock()
	var walk func(*dom.Node, float64, float64, bool)
	walk = func(n *dom.Node, scrollX, scrollY float64, inScrollClip bool) {
		if n == nil {
			return
		}
		if n.Element() && n.HasAttribute("inert") {
			return
		}
		if n.Element() && n.HasAttribute("popover") && !n.IsPopoverOpen {
			return
		}
		if n.Element() {
			box, ok := provider(n)
			if ok && box.FixedPosition {
				scrollX, scrollY, inScrollClip = 0, 0, true
			}
			viewportX, viewportY := box.X-scrollX, box.Y-scrollY
			if ok && inScrollClip && !box.PointerEventsNone && !box.VisibilityHidden &&
				box.Width > 0 && box.Height > 0 && x >= viewportX && y >= viewportY && x < viewportX+box.Width && y < viewportY+box.Height &&
				(!box.HasBorderRadius || pointInRoundedRect(viewportX, viewportY, box.Width, box.Height, box.BorderRadius, x, y)) {
				key := box.PaintOrder
				if box.Positioned {
					key += 1 << 20
				}
				hits = append(hits, hit{node: n, order: key})
			}
			if ok && box.ScrollContainer && !r.isDocumentScrollingElement(n) {
				inScrollClip = inScrollClip &&
					x >= viewportX+box.BorderLeft && x < viewportX+box.Width-box.BorderRight &&
					y >= viewportY+box.BorderTop && y < viewportY+box.Height-box.BorderBottom
				scrollX += r.ElementScrollOffset(n, "scrollLeft")
				scrollY += r.ElementScrollOffset(n, "scrollTop")
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, scrollX, scrollY, inScrollClip)
		}
		if n.ShadowRoot != nil {
			for child := n.ShadowRoot.FirstChild; child != nil; child = child.NextSibling {
				walk(child, scrollX, scrollY, inScrollClip)
			}
		}
	}
	walk(&r.domDoc.Node, rootX, rootY, true)
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].order < hits[j].order })
	values := make([]goja.Value, len(hits))
	for i := range hits {
		values[i] = r.wrapNode(hits[len(hits)-1-i].node)
	}
	return newJSArray(r.vm, values)
}

func (r *Runtime) jsElementFromPoint(call goja.FunctionCall) goja.Value {
	hits := r.jsElementsFromPoint(call)
	array, ok := hits.(*goja.Object)
	if !ok || array.Get("length").ToInteger() == 0 {
		return goja.Null()
	}
	return array.Get("0")
}

func pointInRoundedRect(x0, y0, w, h float64, radii [4][2]float64, px, py float64) bool {
	x1, y1 := x0+w, y0+h
	if rx, ry := radii[0][0], radii[0][1]; rx > 0 && ry > 0 && px < x0+rx && py < y0+ry {
		dx := (x0 + rx - px) / rx
		dy := (y0 + ry - py) / ry
		if dx*dx+dy*dy > 1 {
			return false
		}
	}
	if rx, ry := radii[1][0], radii[1][1]; rx > 0 && ry > 0 && px > x1-rx && py < y0+ry {
		dx := (px - (x1 - rx)) / rx
		dy := (y0 + ry - py) / ry
		if dx*dx+dy*dy > 1 {
			return false
		}
	}
	if rx, ry := radii[2][0], radii[2][1]; rx > 0 && ry > 0 && px > x1-rx && py > y1-ry {
		dx := (px - (x1 - rx)) / rx
		dy := (py - (y1 - ry)) / ry
		if dx*dx+dy*dy > 1 {
			return false
		}
	}
	if rx, ry := radii[3][0], radii[3][1]; rx > 0 && ry > 0 && px < x0+rx && py > y1-ry {
		dx := (x0 + rx - px) / rx
		dy := (py - (y1 - ry)) / ry
		if dx*dx+dy*dy > 1 {
			return false
		}
	}
	return true
}
