package js

import (
	"math"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type LayoutBoxInfo struct {
	X, Y                                                 float64
	Width, Height                                        float64
	BorderTop, BorderRight, BorderBottom, BorderLeft     float64
	PaddingTop, PaddingRight, PaddingBottom, PaddingLeft float64
	MarginTop, MarginRight, MarginBottom, MarginLeft     float64
	ScrollWidth, ScrollHeight                            float64
	ScrollContainer                                      bool
	Positioned                                           bool
	FixedPosition                                        bool
	Sticky                                               bool
	StaticX, StaticY                                     float64
	PaintOrder                                           int
	Fragments                                            [][4]float64
	TransformedRect                                      [4]float64
	HasTransformedRect                                   bool
}

type LayoutGeometryProvider func(node *dom.Node) (info LayoutBoxInfo, ok bool)

type OffsetParentProvider func(node *dom.Node) *dom.Node

func (r *Runtime) SetLayoutGeometryProvider(fn LayoutGeometryProvider) {
	r.mu.Lock()
	r.layoutGeometry = fn
	r.mu.Unlock()
}

func (r *Runtime) SetCachedLayoutGeometryProvider(fn LayoutGeometryProvider) {
	r.mu.Lock()
	r.cachedLayoutGeometry = fn
	r.mu.Unlock()
}

func (r *Runtime) cachedLayoutGeometryProvider() LayoutGeometryProvider {
	r.mu.Lock()
	fn := r.cachedLayoutGeometry
	if fn == nil {
		fn = r.layoutGeometry
	}
	r.mu.Unlock()
	return fn
}

func (r *Runtime) SetOffsetParentProvider(fn OffsetParentProvider) {
	r.mu.Lock()
	r.offsetParent = fn
	r.mu.Unlock()
}

func (r *Runtime) WindowScrollY() float64 {
	if r == nil {
		return 0
	}
	r.scrollMu.Lock()
	y := r.windowScrollY
	r.scrollMu.Unlock()
	return y
}

func (r *Runtime) WindowScrollX() float64 {
	if r == nil {
		return 0
	}
	r.scrollMu.Lock()
	x := r.windowScrollX
	r.scrollMu.Unlock()
	return x
}

func (r *Runtime) SetWindowScrollX(x float64) {
	if r == nil {
		return
	}
	r.cancelViewportScrollAnimation()
	if x < 0 {
		x = 0
	}
	r.scrollMu.Lock()
	oldX := r.windowScrollX
	r.windowScrollX = x
	y := r.windowScrollY
	moved := x != oldX
	r.scrollMu.Unlock()
	if moved {
		r.queueViewportScrollEvent()
		if r.opts.OnViewportScroll != nil {
			r.opts.OnViewportScroll(x, y)
		}
	}
}

func (r *Runtime) SetWindowScrollY(y float64) {
	if r == nil {
		return
	}
	r.cancelViewportScrollAnimation()
	if y < 0 {
		y = 0
	}
	r.scrollMu.Lock()
	oldY := r.windowScrollY
	r.windowScrollY = y
	x := r.windowScrollX
	moved := y != oldY
	r.scrollMu.Unlock()
	if moved {
		r.queueViewportScrollEvent()
		if r.opts.OnViewportScroll != nil {
			r.opts.OnViewportScroll(x, y)
		}
	}
}

func (r *Runtime) SyncWindowScroll(x, y float64) {
	if r == nil {
		return
	}
	r.cancelViewportScrollAnimation()
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	r.scrollMu.Lock()
	moved := x != r.windowScrollX || y != r.windowScrollY
	r.windowScrollX = x
	r.windowScrollY = y
	r.scrollMu.Unlock()
	if moved {
		r.queueViewportScrollEvent()
	}
}

func (r *Runtime) IsDocumentScrollingElement(node *dom.Node) bool {
	return r.isDocumentScrollingElement(node)
}

func (r *Runtime) QueueViewportScroll() {
	r.queueViewportScrollEvent()
}

func (r *Runtime) queueViewportScrollEvent() {
	if r == nil || r.domDoc == nil {
		return
	}
	r.scrollMu.Lock()
	r.queueScrollTarget(&r.domDoc.Node)
	r.scrollMu.Unlock()
	r.scheduleIntersectionCheck()
}

func (r *Runtime) queueScrollTarget(node *dom.Node) {
	if node == nil {
		return
	}
	if r.scrollQueued == nil {
		r.scrollQueued = make(map[*dom.Node]bool)
	}
	if !r.scrollQueued[node] {
		r.scrollQueued[node] = true
		r.scrollQueue = append(r.scrollQueue, node)
	}
}

func (r *Runtime) isDocumentScrollingElement(node *dom.Node) bool {
	if r == nil || r.domDoc == nil || node == nil {
		return false
	}
	if r.domDoc.QuirksMode {
		return node == documentBodyOf(r.domDoc)
	}
	return node == documentElementOf(r.domDoc)
}

func (r *Runtime) ancestorScrollOffset(node *dom.Node) (float64, float64) {
	if r == nil || node == nil {
		return 0, 0
	}
	var dx, dy float64
	styleFn := r.computedStyleProvider()
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if !parent.Element() || styleFn == nil {
			continue
		}
		sx := r.ElementScrollOffset(parent, "scrollLeft")
		sy := r.ElementScrollOffset(parent, "scrollTop")
		if sx == 0 && sy == 0 {
			continue
		}
		style := styleFn(parent)
		if style == nil {
			continue
		}
		isScrollContainer := style["overflow"] == "scroll" || style["overflow"] == "auto" || style["overflow"] == "hidden" ||
			style["overflow-x"] == "scroll" || style["overflow-x"] == "auto" || style["overflow-x"] == "hidden" ||
			style["overflow-y"] == "scroll" || style["overflow-y"] == "auto" || style["overflow-y"] == "hidden"
		if !isScrollContainer {
			continue
		}
		dx += sx
		dy += sy
	}
	return dx, dy
}

func (r *Runtime) clientRectFromInfo(info LayoutBoxInfo) [4]float64 {
	r.scrollMu.Lock()
	x, y := r.windowScrollX, r.windowScrollY
	r.scrollMu.Unlock()
	if info.HasTransformedRect {
		tr := info.TransformedRect
		return [4]float64{tr[0] - x, tr[1] - y, tr[2], tr[3]}
	}
	return [4]float64{info.X - x, info.Y - y, info.Width, info.Height}
}

func (r *Runtime) clientRectFromNodeInfo(node *dom.Node, info LayoutBoxInfo) [4]float64 {
	rect := r.clientRectFromInfo(info)
	if node == nil {
		return rect
	}
	if info.FixedPosition {
		r.scrollMu.Lock()
		x, y := r.windowScrollX, r.windowScrollY
		r.scrollMu.Unlock()
		rect[0] += x
		rect[1] += y
		return rect
	}
	adjX, adjY := r.ancestorScrollOffset(node)
	rect[0] -= adjX
	rect[1] -= adjY
	return rect
}

func (r *Runtime) layoutGeometryProvider() LayoutGeometryProvider {
	r.mu.Lock()
	provider := r.layoutGeometry
	r.mu.Unlock()
	if provider == nil && r.iframeParent != nil {
		return r.iframeParent.layoutGeometryProvider()
	}
	return provider
}

func (r *Runtime) offsetParentProvider() OffsetParentProvider {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.offsetParent
}

func (r *Runtime) installCSSOMView() {
	r.installDOMRectConstructor()
	r.installGeometryInterfaces()
	r.installElementGeometryMethods()
	r.installElementScrollMethods()
	r.installWindowScrollMethods()
}

func (r *Runtime) installDOMRectConstructor() {
	_ = r.vm.Set("__makeDOMRect__", func(x, y, w, h float64) *goja.Object {
		return r.newDOMRect(x, y, w, h)
	})
	_, _ = r.vm.RunString(`
		function DOMRect(x, y, width, height) {
			if (!(this instanceof DOMRect)) {
				return __makeDOMRect__(Number(x)||0, Number(y)||0, Number(width)||0, Number(height)||0);
			}
			x = Number(x) || 0;
			y = Number(y) || 0;
			width = Number(width) || 0;
			height = Number(height) || 0;
			Object.defineProperties(this, {
				x: { value: x, writable: true, enumerable: true, configurable: true },
				y: { value: y, writable: true, enumerable: true, configurable: true },
				width: { value: width, writable: true, enumerable: true, configurable: true },
				height: { value: height, writable: true, enumerable: true, configurable: true },
				top: { value: Math.min(y, y + height), enumerable: true, configurable: true },
				right: { value: Math.max(x, x + width), enumerable: true, configurable: true },
				bottom: { value: Math.max(y, y + height), enumerable: true, configurable: true },
				left: { value: Math.min(x, x + width), enumerable: true, configurable: true }
			});
		}
		DOMRect.prototype.toJSON = function() {
			return { x: this.x, y: this.y, width: this.width, height: this.height,
			         top: this.top, right: this.right, bottom: this.bottom, left: this.left };
		};
		window.DOMRect = DOMRect;
	`)
	_ = r.vm.Set("__makeDOMRect__", nil)
}

func (r *Runtime) newDOMRect(x, y, w, h float64) *goja.Object {
	rect := r.vm.NewObject()
	_ = rect.Set("x", x)
	_ = rect.Set("y", y)
	_ = rect.Set("width", w)
	_ = rect.Set("height", h)
	_ = rect.Set("top", min64(y, y+h))
	_ = rect.Set("right", max64(x, x+w))
	_ = rect.Set("bottom", max64(y, y+h))
	_ = rect.Set("left", min64(x, x+w))
	return rect
}

func (r *Runtime) installElementGeometryMethods() {
	p := r.elementProto

	_ = p.Set("getBoundingClientRect", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.newDOMRect(0, 0, 0, 0)
		}
		provider := r.layoutGeometryProvider()
		if provider == nil {
			return r.newDOMRect(0, 0, 0, 0)
		}
		info, ok := provider(node)
		if !ok {
			return r.newDOMRect(0, 0, 0, 0)
		}
		rect := r.clientRectFromNodeInfo(node, info)
		return r.newDOMRect(rect[0], rect[1], rect[2], rect[3])
	})

	_ = p.Set("getClientRects", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.newDOMRectList(nil)
		}
		provider := r.layoutGeometryProvider()
		if provider == nil {
			return r.newDOMRectList(nil)
		}
		info, ok := provider(node)
		if !ok {
			return r.newDOMRectList(nil)
		}
		if len(info.Fragments) > 0 {
			rects := make([]*goja.Object, 0, len(info.Fragments))
			for _, f := range info.Fragments {
				frag := info
				frag.Fragments = nil
				frag.X, frag.Y = f[0], f[1]
				frag.Width, frag.Height = f[2]-f[0], f[3]-f[1]
				rect := r.clientRectFromNodeInfo(node, frag)
				rects = append(rects, r.newDOMRect(rect[0], rect[1], rect[2], rect[3]))
			}
			return r.newDOMRectList(rects)
		}
		rect := r.clientRectFromNodeInfo(node, info)
		return r.newDOMRectList([]*goja.Object{r.newDOMRect(rect[0], rect[1], rect[2], rect[3])})
	})

	_ = p.Set("checkVisibility", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.Element() {
			return r.vm.ToValue(false)
		}
		checkOpacity, checkVisibilityCSS := false, false
		if opts, ok := call.Argument(0).(*goja.Object); ok {
			optBool := func(name string) bool {
				v := opts.Get(name)
				return v != nil && !goja.IsUndefined(v) && v.ToBoolean()
			}
			checkOpacity = optBool("checkOpacity") || optBool("opacityProperty")
			checkVisibilityCSS = optBool("checkVisibilityCSS") || optBool("visibilityProperty")
		}
		values := r.computedValues(node)
		if values["display"] == "none" {
			return r.vm.ToValue(false)
		}
		if cv := values["content-visibility"]; cv == "hidden" {
			return r.vm.ToValue(false)
		}
		if checkVisibilityCSS {
			if v := values["visibility"]; v == "hidden" || v == "collapse" {
				return r.vm.ToValue(false)
			}
		}
		if checkOpacity {
			if o := values["opacity"]; o != "" {
				if f, err := strconv.ParseFloat(o, 64); err == nil && f == 0 {
					return r.vm.ToValue(false)
				}
			}
		}
		return r.vm.ToValue(true)
	})

	_ = r.htmlElementProto.DefineAccessorProperty("offsetParent", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		provider := r.offsetParentProvider()
		if provider == nil {
			return goja.Null()
		}
		parent := provider(node)
		if parent == nil {
			return goja.Null()
		}
		return r.wrapNode(parent)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	for _, prop := range []string{"offsetTop", "offsetLeft"} {
		prop := prop
		_ = r.htmlElementProto.DefineAccessorProperty(prop, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return r.vm.ToValue(0)
			}
			provider := r.layoutGeometryProvider()
			if provider == nil {
				return r.vm.ToValue(0)
			}
			info, ok := provider(node)
			if !ok {
				return r.vm.ToValue(0)
			}
			opProvider := r.offsetParentProvider()
			if opProvider != nil {
				parent := opProvider(node)
				if parent != nil {
					if parentInfo, pok := provider(parent); pok {
						if prop == "offsetTop" {
							return r.vm.ToValue(math.Round(info.Y - parentInfo.Y - parentInfo.BorderTop))
						}
						return r.vm.ToValue(math.Round(info.X - parentInfo.X - parentInfo.BorderLeft))
					}
				}
			}
			if prop == "offsetTop" {
				return r.vm.ToValue(math.Round(info.Y))
			}
			return r.vm.ToValue(math.Round(info.X))
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}

	for _, prop := range []string{"offsetWidth", "offsetHeight"} {
		prop := prop
		_ = r.htmlElementProto.DefineAccessorProperty(prop, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return r.vm.ToValue(0)
			}
			provider := r.layoutGeometryProvider()
			if provider == nil {
				return r.vm.ToValue(0)
			}
			info, ok := provider(node)
			if !ok {
				return r.vm.ToValue(0)
			}
			if prop == "offsetWidth" {
				return r.vm.ToValue(math.Round(info.Width))
			}
			return r.vm.ToValue(math.Round(info.Height))
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}

	for _, prop := range []struct {
		name  string
		value func(LayoutBoxInfo) float64
	}{
		{"clientLeft", func(info LayoutBoxInfo) float64 { return info.BorderLeft }},
		{"clientTop", func(info LayoutBoxInfo) float64 { return info.BorderTop }},
	} {
		prop := prop
		_ = r.htmlElementProto.DefineAccessorProperty(prop.name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return r.vm.ToValue(0)
			}
			provider := r.layoutGeometryProvider()
			if provider == nil {
				return r.vm.ToValue(0)
			}
			info, ok := provider(node)
			if !ok {
				return r.vm.ToValue(0)
			}
			return r.vm.ToValue(prop.value(info))
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}

	_ = r.elementProto.Set("computedStyleMap", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		styleMap := r.vm.NewObject()
		_ = styleMap.Set("get", func(getCall goja.FunctionCall) goja.Value {
			if node == nil {
				return r.vm.ToValue("")
			}
			name := strings.ToLower(strings.TrimSpace(getCall.Argument(0).String()))
			values := r.computedValues(node)
			if provider := r.computedStyleMapProvider(); provider != nil {
				for key, override := range provider(node) {
					values[key] = override
				}
			}
			return r.vm.ToValue(values[name])
		})
		return styleMap
	})
}

func (r *Runtime) scrollOwnerRuntime(node *dom.Node) *Runtime {
	if r == nil || node == nil || node.Doc == nil || node.Doc == r.domDoc {
		return nil
	}
	owner := r.runtimeForDocument(node.Doc)
	if owner == r {
		return nil
	}
	return owner
}

func (r *Runtime) scrollLeftIsRTL(node *dom.Node) bool {
	if r == nil || node == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(r.computedValuesStyleOnly(node)["direction"]), "rtl")
}

func (r *Runtime) setElementScrollOffset(node *dom.Node, prop string, value float64) {
	if owner := r.scrollOwnerRuntime(node); owner != nil {
		owner.setElementScrollOffset(node, prop, value)
		return
	}
	max, scrollable, bounded := r.elementScrollBounds(node, prop)
	if bounded && !scrollable {
		return
	}
	if prop == "scrollLeft" && r.scrollLeftIsRTL(node) {
		if value > 0 {
			value = 0
		}
		if bounded && value < -max {
			value = -max
		}
	} else {
		if value < 0 {
			value = 0
		}
		if bounded && value > max {
			value = max
		}
	}
	r.scrollMu.Lock()
	if r.scrollPositions == nil {
		r.scrollPositions = make(map[scrollKey]float64)
	}
	key := scrollKey{node: node, prop: prop}
	changed := r.scrollPositions[key] != value
	r.scrollPositions[key] = value
	if changed {
		r.queueScrollTarget(node)
		if state := r.cssomState(); state != nil {
			state.mu.Lock()
			state.revision++
			state.mu.Unlock()
		}
	}
	r.scrollMu.Unlock()
}

func (r *Runtime) ElementScrollOffset(node *dom.Node, prop string) float64 {
	if r == nil || node == nil {
		return 0
	}
	if owner := r.scrollOwnerRuntime(node); owner != nil {
		return owner.ElementScrollOffset(node, prop)
	}
	if r.isDocumentScrollingElement(node) {
		r.scrollMu.Lock()
		defer r.scrollMu.Unlock()
		if prop == "scrollTop" {
			return r.windowScrollY
		}
		if prop == "scrollLeft" {
			return r.windowScrollX
		}
		return 0
	}
	r.scrollMu.Lock()
	v := r.scrollPositions[scrollKey{node: node, prop: prop}]
	r.scrollMu.Unlock()
	return v
}

func (r *Runtime) elementScrollBounds(node *dom.Node, prop string) (max float64, scrollable, bounded bool) {
	provider := r.layoutGeometryProvider()
	if provider == nil {
		return 0, false, false
	}
	info, ok := provider(node)
	if !ok {
		return 0, false, false
	}
	extent, client := info.ScrollHeight, info.Height-info.BorderTop-info.BorderBottom
	if prop == "scrollLeft" {
		extent, client = info.ScrollWidth, info.Width-info.BorderLeft-info.BorderRight
	}
	if extent <= 0 {
		extent = info.Height
		if prop == "scrollLeft" {
			extent = info.Width
		}
	}
	if client < 0 {
		client = 0
	}
	max = extent - client
	if max < 0 {
		max = 0
	}
	return max, info.ScrollContainer, true
}

func (r *Runtime) windowScrollBounds() (maxX, maxY float64, boundedX, boundedY bool) {
	if r == nil {
		return 0, 0, false, false
	}
	provider := r.layoutGeometryProvider()
	if provider == nil {
		return 0, 0, false, false
	}
	scroller := r.documentScrollingElementNode()
	if scroller == nil {
		return 0, 0, false, false
	}
	info, ok := provider(scroller)
	if !ok {
		return 0, 0, false, false
	}
	vw, vh := r.ViewportSize()
	extentX := info.ScrollWidth
	if extentX <= 0 {
		extentX = info.Width
	}
	extentY := info.ScrollHeight
	if extentY <= 0 {
		extentY = info.Height
	}
	if vw > 0 && extentX > 0 {
		maxX = extentX - float64(vw)
		if maxX < 0 {
			maxX = 0
		}
		boundedX = true
	}
	if vh > 0 && extentY > 0 {
		maxY = extentY - float64(vh)
		if maxY < 0 {
			maxY = 0
		}
		boundedY = true
	}
	return maxX, maxY, boundedX, boundedY
}

func (r *Runtime) clampWindowScroll(x, y float64) (float64, float64) {
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	maxX, maxY, boundedX, boundedY := r.windowScrollBounds()
	if boundedX && x > maxX {
		x = maxX
	}
	if boundedY && y > maxY {
		y = maxY
	}
	return x, y
}

const scrollEndQuietFlushes = 1

func (r *Runtime) nodeConnectedToDocument(node *dom.Node) bool {
	if r == nil || node == nil {
		return false
	}
	if r.domDoc == nil {
		return true
	}
	for current := node; ; current = current.Parent {
		if current == &r.domDoc.Node {
			return true
		}
		if current.Parent == nil {
			return false
		}
	}
}

func (r *Runtime) clampElementScrollOffsets() {
	if r == nil || r.domDoc == nil {
		return
	}
	r.scrollMu.Lock()
	if len(r.scrollPositions) == 0 {
		r.scrollMu.Unlock()
		return
	}
	nodes := make(map[*dom.Node]bool, len(r.scrollPositions))
	for key := range r.scrollPositions {
		nodes[key.node] = true
	}
	r.scrollMu.Unlock()
	for node := range nodes {
		if node == nil || r.isDocumentScrollingElement(node) || !r.nodeConnectedToDocument(node) {
			continue
		}
		for _, prop := range []string{"scrollLeft", "scrollTop"} {
			max, scrollable, bounded := r.elementScrollBounds(node, prop)
			if !bounded || !scrollable {
				continue
			}
			r.scrollMu.Lock()
			key := scrollKey{node: node, prop: prop}
			clamped := false
			if value, ok := r.scrollPositions[key]; ok && value > max {
				r.scrollPositions[key] = max
				clamped = true
			}
			if value, ok := r.scrollPositions[key]; ok && prop == "scrollLeft" && r.scrollLeftIsRTL(node) && value < -max {
				r.scrollPositions[key] = -max
				clamped = true
			}
			if clamped {
				r.queueScrollTarget(node)
				if state := r.cssomState(); state != nil {
					state.mu.Lock()
					state.revision++
					state.mu.Unlock()
				}
			}
			r.scrollMu.Unlock()
		}
	}
}
