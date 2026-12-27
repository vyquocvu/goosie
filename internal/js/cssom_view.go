package js

import (
	"fmt"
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

type scrollTurn struct {
	quiet int
}

type snapTargets struct {
	block  *dom.Node
	inline *dom.Node
}

type snapTargetState struct {
	changing    snapTargets
	hasChanging bool
	changed     snapTargets
	hasChanged  bool
}

type scrollSnapResult struct {
	moved   bool
	ready   bool
	snap    bool
	found   bool
	targets snapTargets
}

type scrollAnimation struct {
	startX  float64
	startY  float64
	targetX float64
	targetY float64
	steps   int
	done    int
}

const touchFlingDecay = 0.9

const touchFlingMinVelocity = 1.0

type touchFling struct {
	target *dom.Node
	velX   float64
	velY   float64
}

func smoothScrollSteps(distance float64) int {
	if distance <= 0 {
		return 0
	}
	steps := 4 + int(math.Ceil(distance/50))
	if steps > 20 {
		steps = 20
	}
	return steps
}

func (r *Runtime) viewportScrollNode() *dom.Node {
	if r == nil || r.domDoc == nil {
		return nil
	}
	return &r.domDoc.Node
}

func (r *Runtime) cancelScrollAnimation(key *dom.Node) {
	if r == nil || key == nil {
		return
	}
	r.scrollMu.Lock()
	if r.scrollAnims != nil {
		delete(r.scrollAnims, key)
	}
	r.scrollMu.Unlock()
}

func (r *Runtime) cancelViewportScrollAnimation() {
	r.cancelScrollAnimation(r.viewportScrollNode())
}

func (r *Runtime) startScrollAnimation(key *dom.Node, startX, startY, targetX, targetY float64) bool {
	if r == nil || key == nil {
		return false
	}
	if startX == targetX && startY == targetY {
		r.cancelScrollAnimation(key)
		return false
	}
	distance := math.Max(math.Abs(targetX-startX), math.Abs(targetY-startY))
	steps := smoothScrollSteps(distance)
	if steps <= 0 {
		r.cancelScrollAnimation(key)
		return false
	}
	r.scrollMu.Lock()
	if r.scrollAnims == nil {
		r.scrollAnims = make(map[*dom.Node]*scrollAnimation)
	}
	r.scrollAnims[key] = &scrollAnimation{startX: startX, startY: startY, targetX: targetX, targetY: targetY, steps: steps}
	r.scrollMu.Unlock()
	return true
}

func (r *Runtime) startWindowSmoothScroll(x, y float64) bool {
	x, y = r.clampWindowScroll(x, y)
	r.scrollMu.Lock()
	curX, curY := r.windowScrollX, r.windowScrollY
	r.scrollMu.Unlock()
	return r.startScrollAnimation(r.viewportScrollNode(), curX, curY, x, y)
}

func (r *Runtime) clampedScrollTarget(node *dom.Node, prop string, value float64) float64 {
	current := r.elementScrollOffset(node, prop)
	max, scrollable, bounded := r.elementScrollBounds(node, prop)
	if bounded && !scrollable {
		return current
	}
	if prop == "scrollLeft" && r.scrollLeftIsRTL(node) {
		if value > 0 {
			return 0
		}
		if bounded && value < -max {
			return -max
		}
		return value
	}
	if value < 0 {
		value = 0
	}
	if bounded && value > max {
		value = max
	}
	return value
}

func (r *Runtime) startElementSmoothScroll(node *dom.Node, x, y float64) bool {
	if node == nil {
		return false
	}
	targetX := r.clampedScrollTarget(node, "scrollLeft", x)
	targetY := r.clampedScrollTarget(node, "scrollTop", y)
	curX := r.elementScrollOffset(node, "scrollLeft")
	curY := r.elementScrollOffset(node, "scrollTop")
	return r.startScrollAnimation(node, curX, curY, targetX, targetY)
}

func (r *Runtime) advanceScrollAnimations() {
	if r == nil {
		return
	}
	r.scrollMu.Lock()
	if len(r.scrollAnims) == 0 {
		r.scrollMu.Unlock()
		return
	}
	keys := make([]*dom.Node, 0, len(r.scrollAnims))
	for key := range r.scrollAnims {
		keys = append(keys, key)
	}
	r.scrollMu.Unlock()
	for _, key := range keys {
		r.scrollMu.Lock()
		anim := r.scrollAnims[key]
		if anim == nil {
			r.scrollMu.Unlock()
			continue
		}
		anim.done++
		done := anim.done
		steps := anim.steps
		startX, startY := anim.startX, anim.startY
		targetX, targetY := anim.targetX, anim.targetY
		if done >= steps {
			delete(r.scrollAnims, key)
		}
		r.scrollMu.Unlock()
		progress := 1.0
		if done < steps {
			u := float64(done) / float64(steps)
			remaining := 1 - u
			progress = 1 - remaining*remaining*remaining
		}
		x := startX + (targetX-startX)*progress
		y := startY + (targetY-startY)*progress
		if key == r.viewportScrollNode() {
			r.setWindowScroll(x, y, false)
		} else {
			r.setElementScrollOffset(key, "scrollLeft", x)
			r.setElementScrollOffset(key, "scrollTop", y)
		}
	}
}

func scrollBehaviorFromObject(obj *goja.Object) string {
	if obj == nil {
		return ""
	}
	v := obj.Get("behavior")
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(v.String()))
}

func (r *Runtime) cssScrollBehavior(node *dom.Node) string {
	if r == nil || node == nil {
		return "auto"
	}
	v := strings.ToLower(strings.TrimSpace(r.computedValuesStyleOnly(node)["scroll-behavior"]))
	if v == "" {
		return "auto"
	}
	return v
}

func (r *Runtime) effectiveScrollBehavior(node *dom.Node, explicit string) bool {
	switch strings.ToLower(strings.TrimSpace(explicit)) {
	case "smooth":
		return true
	case "instant":
		return false
	case "", "auto":
		return r.cssScrollBehavior(node) == "smooth"
	default:
		return false
	}
}

func (r *Runtime) FlushScrollEvents() {
	if r == nil {
		return
	}
	r.advanceTouchFlings()
	r.advanceScrollAnimations()
	r.clampElementScrollOffsets()
	r.scrollMu.Lock()
	due := r.scrollQueue
	r.scrollQueue = nil
	r.scrollQueued = make(map[*dom.Node]bool)
	if r.scrollTurns == nil {
		r.scrollTurns = make(map[*dom.Node]*scrollTurn)
	}
	r.scrollMu.Unlock()
	activeNow := make(map[*dom.Node]bool)
	for _, node := range due {
		if node == nil {
			continue
		}
		r.scrollMu.Lock()
		if r.scrollTurns[node] == nil {
			r.scrollTurns[node] = &scrollTurn{}
			r.scrollTurnOrder = append(r.scrollTurnOrder, node)
		}
		r.scrollTurns[node].quiet = 0
		r.scrollMu.Unlock()
		activeNow[node] = true
		viewport := r.domDoc != nil && node == &r.domDoc.Node
		if r.hasSnapState(node) {
			if result := r.evaluateScrollSnap(node, false); result.ready {
				r.noteSnapChanging(node, result.targets)
			}
		}
		r.dispatchWithWindowStep(node, dom.NewTrustedEvent("scroll", viewport, false))
	}
	r.scrollMu.Lock()
	held := r.touchHolds > 0
	var ending []*dom.Node
	for _, node := range r.scrollTurnOrder {
		if activeNow[node] {
			continue
		}
		turn := r.scrollTurns[node]
		if turn == nil {
			continue
		}
		if held {
			turn.quiet = 0
			continue
		}
		turn.quiet++
		if turn.quiet >= scrollEndQuietFlushes {
			ending = append(ending, node)
			delete(r.scrollTurns, node)
		}
	}
	if len(ending) > 0 {
		kept := make([]*dom.Node, 0, len(r.scrollTurnOrder)-len(ending))
		for _, node := range r.scrollTurnOrder {
			if r.scrollTurns[node] != nil {
				kept = append(kept, node)
			}
		}
		r.scrollTurnOrder = kept
	}
	r.scrollMu.Unlock()
	for _, node := range ending {
		if !r.nodeConnectedToDocument(node) {
			continue
		}
		viewport := r.domDoc != nil && node == &r.domDoc.Node
		result := r.evaluateScrollSnap(node, true)
		if result.moved {
			r.dispatchWithWindowStep(node, dom.NewTrustedEvent("scroll", viewport, false))
		}
		if result.ready && (result.snap || r.hasSnapState(node)) {
			r.noteSnapChanged(node, result.targets)
		}
		r.dispatchWithWindowStep(node, dom.NewTrustedEvent("scrollend", viewport, false))
	}
	r.eachIFrameChild(func(child *Runtime) bool {
		child.FlushScrollEvents()
		return false
	})
}

func (r *Runtime) documentScrollingElementNode() *dom.Node {
	if r == nil || r.domDoc == nil {
		return nil
	}
	if r.domDoc.QuirksMode {
		if body := documentBodyOf(r.domDoc); body != nil {
			return body
		}
	}
	return documentElementOf(r.domDoc)
}

func scrollSnapAxes(style map[string]string) (axisX, axisY bool, strictness string) {
	return scrollSnapAxesFromValue(style["scroll-snap-type"])
}

func scrollSnapAxesFromValue(raw string) (axisX, axisY bool, strictness string) {
	var sawX, sawY, sawBoth, sawNone bool
	for _, field := range strings.Fields(strings.ToLower(raw)) {
		switch field {
		case "x", "inline":
			sawX = true
		case "y", "block":
			sawY = true
		case "both":
			sawBoth = true
		case "none":
			sawNone = true
		case "mandatory", "proximity":
			strictness = field
		}
	}
	if strictness == "" {
		return false, false, ""
	}
	if sawNone && !sawX && !sawY && !sawBoth {
		return false, false, ""
	}
	if sawBoth {
		return true, true, strictness
	}
	if sawX || sawY {
		return sawX, sawY, strictness
	}
	return true, true, strictness
}

func scrollSnapAlignToken(token string) string {
	switch strings.ToLower(strings.TrimSpace(token)) {
	case "start", "center", "end":
		return strings.ToLower(strings.TrimSpace(token))
	}
	return "none"
}

func scrollSnapAlignValues(value string) (blockAlign, inlineAlign string) {
	fields := strings.Fields(strings.ToLower(value))
	if len(fields) == 0 {
		return "none", "none"
	}
	if len(fields) == 1 {
		token := scrollSnapAlignToken(fields[0])
		return token, token
	}
	return scrollSnapAlignToken(fields[0]), scrollSnapAlignToken(fields[1])
}

func scrollPaddingPx(style map[string]string, name string) float64 {
	v := strings.ToLower(strings.TrimSpace(style[name]))
	if v == "" || v == "auto" || strings.HasSuffix(v, "%") {
		return 0
	}
	v = strings.TrimSuffix(v, "px")
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func snapPositionForAlign(rel, size, client, padStart, padEnd float64, align string) float64 {
	switch align {
	case "center":
		return rel + size/2 - (client+padStart-padEnd)/2
	case "end":
		return rel + size - (client - padEnd)
	default:
		return rel - padStart
	}
}

func clampSnapPosition(value, max float64, bounded bool) float64 {
	if value < 0 {
		return 0
	}
	if bounded && value > max {
		return max
	}
	return value
}

func (r *Runtime) setSnapOffset(scroller *dom.Node, viewport bool, prop string, value float64) bool {
	if value < 0 {
		value = 0
	}
	if viewport {
		r.scrollMu.Lock()
		oldX, oldY := r.windowScrollX, r.windowScrollY
		if prop == "scrollLeft" {
			r.windowScrollX = value
		} else {
			r.windowScrollY = value
		}
		changed := r.windowScrollX != oldX || r.windowScrollY != oldY
		x, y := r.windowScrollX, r.windowScrollY
		r.scrollMu.Unlock()
		if changed && r.opts.OnViewportScroll != nil {
			r.opts.OnViewportScroll(x, y)
		}
		return changed
	}
	r.scrollMu.Lock()
	if r.scrollPositions == nil {
		r.scrollPositions = make(map[scrollKey]float64)
	}
	key := scrollKey{node: scroller, prop: prop}
	changed := r.scrollPositions[key] != value
	r.scrollPositions[key] = value
	r.scrollMu.Unlock()
	if changed {
		if state := r.cssomState(); state != nil {
			state.mu.Lock()
			state.revision++
			state.mu.Unlock()
		}
	}
	return changed
}

func (r *Runtime) applyScrollSnap(node *dom.Node) bool {
	return r.evaluateScrollSnap(node, true).moved
}

func (r *Runtime) evaluateScrollSnap(node *dom.Node, apply bool) scrollSnapResult {
	return r.evaluateScrollSnapWith(node, apply, r.computedValues)
}

func (r *Runtime) evaluateScrollSnapWith(node *dom.Node, apply bool, styleFn func(*dom.Node) map[string]string) scrollSnapResult {
	if r == nil || node == nil {
		return scrollSnapResult{}
	}
	provider := r.layoutGeometryProvider()
	if provider == nil {
		return scrollSnapResult{}
	}
	viewport := r.domDoc != nil && node == &r.domDoc.Node
	scroller := node
	if viewport {
		scroller = r.documentScrollingElementNode()
		if scroller == nil {
			return scrollSnapResult{}
		}
	} else if !node.Element() {
		return scrollSnapResult{}
	}
	style := styleFn(scroller)
	axisX, axisY, strictness := scrollSnapAxes(style)
	if strictness == "" || (!axisX && !axisY) {
		return scrollSnapResult{ready: true}
	}
	var originX, originY, clientW, clientH float64
	var maxX, maxY float64
	var boundedX, boundedY bool
	ready := true
	if viewport {
		vw, vh := r.ViewportSize()
		clientW, clientH = float64(vw), float64(vh)
		if clientW <= 0 || clientH <= 0 {
			return scrollSnapResult{}
		}
		if info, ok := provider(scroller); ok {
			originX = info.X + info.BorderLeft
			originY = info.Y + info.BorderTop
			if info.ScrollWidth > 0 {
				if m := info.ScrollWidth - clientW; m > 0 {
					maxX, boundedX = m, true
				}
			}
			if info.ScrollHeight > 0 {
				if m := info.ScrollHeight - clientH; m > 0 {
					maxY, boundedY = m, true
				}
			}
		} else {
			ready = false
		}
	} else {
		info, ok := provider(scroller)
		if !ok {
			return scrollSnapResult{}
		}
		if !info.ScrollContainer {
			return scrollSnapResult{ready: true}
		}
		originX = info.X + info.BorderLeft
		originY = info.Y + info.BorderTop
		clientW = info.Width - info.BorderLeft - info.BorderRight
		clientH = info.Height - info.BorderTop - info.BorderBottom
		if clientW < 0 {
			clientW = 0
		}
		if clientH < 0 {
			clientH = 0
		}
		maxX, _, boundedX = r.elementScrollBounds(scroller, "scrollLeft")
		maxY, _, boundedY = r.elementScrollBounds(scroller, "scrollTop")
	}
	if axisX && clientW <= 0 {
		axisX = false
	}
	if axisY && clientH <= 0 {
		axisY = false
	}
	if !axisX && !axisY {
		return scrollSnapResult{}
	}
	curX := r.ElementScrollOffset(scroller, "scrollLeft")
	curY := r.ElementScrollOffset(scroller, "scrollTop")
	padLeft := scrollPaddingPx(style, "scroll-padding-left")
	padRight := scrollPaddingPx(style, "scroll-padding-right")
	padTop := scrollPaddingPx(style, "scroll-padding-top")
	padBottom := scrollPaddingPx(style, "scroll-padding-bottom")
	var bestX, bestXDist float64
	var bestY, bestYDist float64
	var bestXNode, bestYNode *dom.Node
	var foundX, foundY bool
	var walk func(parent *dom.Node)
	walk = func(parent *dom.Node) {
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if !child.Element() {
				continue
			}
			if child == scroller {
				walk(child)
				continue
			}
			childStyle := styleFn(child)
			if strings.TrimSpace(strings.ToLower(childStyle["position"])) == "fixed" {
				continue
			}
			blockAlign, inlineAlign := scrollSnapAlignValues(childStyle["scroll-snap-align"])
			info, hasInfo := provider(child)
			if hasInfo {
				if axisX && inlineAlign != "none" {
					rel := info.X - originX
					if rel+info.Width > curX && rel < curX+clientW {
						snap := clampSnapPosition(snapPositionForAlign(rel, info.Width, clientW, padLeft, padRight, inlineAlign), maxX, boundedX)
						if dist := math.Abs(snap - curX); !foundX || dist < bestXDist {
							bestX, bestXDist, foundX, bestXNode = snap, dist, true, child
						}
					}
				}
				if axisY && blockAlign != "none" {
					rel := info.Y - originY
					if rel+info.Height > curY && rel < curY+clientH {
						snap := clampSnapPosition(snapPositionForAlign(rel, info.Height, clientH, padTop, padBottom, blockAlign), maxY, boundedY)
						if dist := math.Abs(snap - curY); !foundY || dist < bestYDist {
							bestY, bestYDist, foundY, bestYNode = snap, dist, true, child
						}
					}
				}
			}
			childAxisX, childAxisY, _ := scrollSnapAxes(childStyle)
			if childAxisX || childAxisY || (hasInfo && info.ScrollContainer) {
				continue
			}
			walk(child)
		}
	}
	walk(node)
	result := scrollSnapResult{ready: ready, snap: true, found: foundX || foundY}
	if axisY && foundY && (strictness != "proximity" || bestYDist <= clientH/3) {
		result.targets.block = bestYNode
	}
	if axisX && foundX && (strictness != "proximity" || bestXDist <= clientW/3) {
		result.targets.inline = bestXNode
	}
	if !apply {
		return result
	}
	if axisX && foundX && math.Abs(bestX-curX) > 1e-9 {
		if strictness != "proximity" || bestXDist <= clientW/3 {
			if r.setSnapOffset(scroller, viewport, "scrollLeft", bestX) {
				result.moved = true
			}
		}
	}
	if axisY && foundY && math.Abs(bestY-curY) > 1e-9 {
		if strictness != "proximity" || bestYDist <= clientH/3 {
			if r.setSnapOffset(scroller, viewport, "scrollTop", bestY) {
				result.moved = true
			}
		}
	}
	return result
}

func (r *Runtime) hasSnapState(node *dom.Node) bool {
	if r == nil || node == nil {
		return false
	}
	r.scrollMu.Lock()
	_, ok := r.snapStates[node]
	r.scrollMu.Unlock()
	return ok
}

func (r *Runtime) setSnapBaseline(node *dom.Node, targets snapTargets) {
	if r == nil || node == nil {
		return
	}
	r.scrollMu.Lock()
	if r.snapStates == nil {
		r.snapStates = make(map[*dom.Node]*snapTargetState)
	}
	r.snapStates[node] = &snapTargetState{
		changing: targets, hasChanging: true,
		changed: targets, hasChanged: true,
	}
	r.scrollMu.Unlock()
}

func (r *Runtime) fireSnapEvent(node *dom.Node, typ string, targets snapTargets) {
	viewport := r.domDoc != nil && node == &r.domDoc.Node
	r.dispatchWithWindowStep(node, dom.NewTrustedScrollSnapEvent(typ, viewport, targets.block, targets.inline))
}

func (r *Runtime) noteSnapChanging(node *dom.Node, targets snapTargets) {
	r.scrollMu.Lock()
	if r.snapStates == nil {
		r.snapStates = make(map[*dom.Node]*snapTargetState)
	}
	state := r.snapStates[node]
	if state == nil {
		r.snapStates[node] = &snapTargetState{changing: targets, hasChanging: true}
		r.scrollMu.Unlock()
		return
	}
	if !state.hasChanging {
		state.changing = targets
		state.hasChanging = true
		r.scrollMu.Unlock()
		return
	}
	if state.changing == targets {
		r.scrollMu.Unlock()
		return
	}
	state.changing = targets
	r.scrollMu.Unlock()
	r.fireSnapEvent(node, "scrollsnapchanging", targets)
}

func (r *Runtime) noteSnapChanged(node *dom.Node, targets snapTargets) {
	r.scrollMu.Lock()
	if r.snapStates == nil {
		r.snapStates = make(map[*dom.Node]*snapTargetState)
	}
	state := r.snapStates[node]
	if state == nil {
		r.snapStates[node] = &snapTargetState{
			changing: targets, hasChanging: true,
			changed: targets, hasChanged: true,
		}
		r.scrollMu.Unlock()
		return
	}
	if !state.hasChanged {
		state.changed = targets
		state.hasChanged = true
		if !state.hasChanging {
			state.changing = targets
			state.hasChanging = true
		}
		r.scrollMu.Unlock()
		return
	}
	if state.changed == targets {
		r.scrollMu.Unlock()
		return
	}
	state.changed = targets
	r.scrollMu.Unlock()
	r.fireSnapEvent(node, "scrollsnapchange", targets)
}

func (r *Runtime) collectInitialSnapScrollers() []*dom.Node {
	if r == nil || r.domDoc == nil {
		return nil
	}
	var out []*dom.Node
	scroller := r.documentScrollingElementNode()
	seen := make(map[*dom.Node]bool)
	if scroller != nil {
		if _, _, strictness := scrollSnapAxesFromValue(r.snapTypeForNode(scroller)); strictness != "" {
			docNode := &r.domDoc.Node
			out = append(out, docNode)
			seen[docNode] = true
		}
	}
	var walk func(parent *dom.Node)
	walk = func(parent *dom.Node) {
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && child != scroller && !seen[child] {
				if _, _, strictness := scrollSnapAxesFromValue(r.snapTypeForNode(child)); strictness != "" {
					out = append(out, child)
					seen[child] = true
				}
			}
			walk(child)
		}
	}
	walk(&r.domDoc.Node)
	return out
}

func (r *Runtime) ApplyInitialScrollSnaps() bool {
	if r == nil {
		return false
	}
	moved := r.applyInitialScrollSnaps()
	r.eachIFrameChild(func(child *Runtime) bool {
		if child.ApplyInitialScrollSnaps() {
			moved = true
		}
		return false
	})
	return moved
}

func (r *Runtime) applyInitialScrollSnaps() bool {
	if r == nil || r.domDoc == nil {
		return false
	}
	r.scrollMu.Lock()
	if r.snapInitialDoc != r.domDoc {
		r.snapInitialDoc = r.domDoc
		r.snapInitialSwept = false
		r.snapInitialPending = nil
		r.snapStates = nil
	}
	swept := r.snapInitialSwept
	pending := append([]*dom.Node(nil), r.snapInitialPending...)
	r.scrollMu.Unlock()
	if !swept {
		pending = r.collectInitialSnapScrollers()
		r.scrollMu.Lock()
		r.snapInitialPending = append([]*dom.Node(nil), pending...)
		r.snapInitialSwept = true
		r.scrollMu.Unlock()
	}
	if len(pending) == 0 {
		return false
	}
	r.scrollMu.Lock()
	queued := make(map[*dom.Node]bool, len(r.scrollQueued))
	for node := range r.scrollQueued {
		queued[node] = true
	}
	active := make(map[*dom.Node]bool, len(r.scrollTurns))
	for node := range r.scrollTurns {
		active[node] = true
	}
	r.scrollMu.Unlock()
	remaining := make([]*dom.Node, 0, len(pending))
	movedAny := false
	for _, node := range pending {
		if node == nil || !r.nodeConnectedToDocument(node) {
			continue
		}
		if queued[node] || active[node] {
			continue
		}
		result := r.evaluateScrollSnapWith(node, true, r.snapComputedValues)
		if !result.ready {
			remaining = append(remaining, node)
			continue
		}
		r.setSnapBaseline(node, result.targets)
		if result.moved {
			movedAny = true
			r.scrollMu.Lock()
			r.queueScrollTarget(node)
			r.scrollMu.Unlock()
		}
	}
	r.scrollMu.Lock()
	r.snapInitialPending = remaining
	r.scrollMu.Unlock()
	return movedAny
}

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
	nodes := make(map[*dom.Node]bool)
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

func (r *Runtime) installElementScrollMethods() {
	p := r.htmlElementProto

	for _, prop := range []string{"scrollTop", "scrollLeft"} {
		prop := prop
		_ = p.DefineAccessorProperty(prop, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return r.vm.ToValue(0)
			}
			if r.isDocumentScrollingElement(node) {
				if prop == "scrollTop" {
					return r.vm.ToValue(r.WindowScrollY())
				}
				r.scrollMu.Lock()
				x := r.windowScrollX
				r.scrollMu.Unlock()
				return r.vm.ToValue(x)
			}
			r.scrollMu.Lock()
			v := r.scrollPositions[scrollKey{node: node, prop: prop}]
			r.scrollMu.Unlock()
			return r.vm.ToValue(v)
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Undefined()
			}
			v := call.Argument(0).ToFloat()
			if v < 0 && !(prop == "scrollLeft" && r.scrollLeftIsRTL(node)) {
				v = 0
			}
			if r.isDocumentScrollingElement(node) {
				if r.effectiveScrollBehavior(node, "") {
					if prop == "scrollTop" {
						r.scrollMu.Lock()
						curX := r.windowScrollX
						r.scrollMu.Unlock()
						r.startWindowSmoothScroll(curX, v)
					} else {
						r.startWindowSmoothScroll(v, r.WindowScrollY())
					}
					return goja.Undefined()
				}
				if prop == "scrollTop" {
					r.scrollMu.Lock()
					curX := r.windowScrollX
					r.scrollMu.Unlock()
					r.setWindowScroll(curX, v, false)
				} else {
					r.setWindowScroll(v, r.WindowScrollY(), false)
				}
				return goja.Undefined()
			}
			if r.effectiveScrollBehavior(node, "") {
				curX := r.ElementScrollOffset(node, "scrollLeft")
				curY := r.ElementScrollOffset(node, "scrollTop")
				if prop == "scrollTop" {
					r.startElementSmoothScroll(node, curX, v)
				} else {
					r.startElementSmoothScroll(node, v, curY)
				}
				return goja.Undefined()
			}
			r.cancelScrollAnimation(node)
			r.setElementScrollOffset(node, prop, v)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}

	for _, prop := range []string{"scrollWidth", "scrollHeight"} {
		prop := prop
		_ = p.DefineAccessorProperty(prop, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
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
			if prop == "scrollWidth" {
				v := info.ScrollWidth
				if v <= 0 {
					v = info.Width
				}
				return r.vm.ToValue(v)
			}
			v := info.ScrollHeight
			if v <= 0 {
				v = info.Height
			}
			return r.vm.ToValue(v)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}

	for _, prop := range []string{"clientWidth", "clientHeight"} {
		prop := prop
		_ = p.DefineAccessorProperty(prop, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return r.vm.ToValue(0)
			}
			if r.isDocumentScrollingElement(node) {
				vw, vh := r.ViewportSize()
				if prop == "clientWidth" {
					return r.vm.ToValue(vw)
				}
				return r.vm.ToValue(vh)
			}
			provider := r.layoutGeometryProvider()
			if provider == nil {
				return r.vm.ToValue(0)
			}
			info, ok := provider(node)
			if !ok {
				return r.vm.ToValue(0)
			}
			if prop == "clientWidth" {
				v := info.Width - info.BorderLeft - info.BorderRight
				if v < 0 {
					v = 0
				}
				return r.vm.ToValue(v)
			}
			v := info.Height - info.BorderTop - info.BorderBottom
			if v < 0 {
				v = 0
			}
			return r.vm.ToValue(v)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}

	_ = p.Set("scrollIntoView", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		r.scrollElementIntoView(node, call)
		return goja.Undefined()
	})

	for _, method := range []string{"scrollTo", "scrollBy", "scroll"} {
		method := method
		_ = p.Set(method, func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Undefined()
			}
			r.handleElementScroll(node, method, call)
			return goja.Undefined()
		})
	}
}

func (r *Runtime) handleElementScroll(node *dom.Node, method string, call goja.FunctionCall) {
	var dx, dy float64
	behavior := ""
	if len(call.Arguments) > 0 {
		arg := call.Arguments[0]
		if arg != nil && !goja.IsUndefined(arg) && !goja.IsNull(arg) {
			obj, isObj := arg.(*goja.Object)
			if isObj {
				behavior = scrollBehaviorFromObject(obj)
				if v := obj.Get("top"); v != nil && !goja.IsUndefined(v) {
					dy = v.ToFloat()
				}
				if v := obj.Get("left"); v != nil && !goja.IsUndefined(v) {
					dx = v.ToFloat()
				}
			} else {
				dx = arg.ToFloat()
				if len(call.Arguments) > 1 {
					dy = call.Arguments[1].ToFloat()
				}
			}
		}
	}

	if r.isDocumentScrollingElement(node) {
		if method == "scrollBy" {
			dy += r.WindowScrollY()
			r.scrollMu.Lock()
			dx += r.windowScrollX
			r.scrollMu.Unlock()
		}
		if r.effectiveScrollBehavior(node, behavior) {
			r.startWindowSmoothScroll(dx, dy)
			return
		}
		r.cancelViewportScrollAnimation()
		r.setWindowScroll(dx, dy, false)
		return
	}
	if method == "scrollBy" {
		dx += r.elementScrollOffset(node, "scrollLeft")
		dy += r.elementScrollOffset(node, "scrollTop")
	}
	if r.effectiveScrollBehavior(node, behavior) {
		r.startElementSmoothScroll(node, dx, dy)
		return
	}
	r.cancelScrollAnimation(node)
	r.setElementScrollOffset(node, "scrollLeft", dx)
	r.setElementScrollOffset(node, "scrollTop", dy)
}

func (r *Runtime) scrollElementIntoView(node *dom.Node, call goja.FunctionCall) {
	block, inline := "start", "nearest"
	behavior := ""
	if len(call.Arguments) > 0 {
		arg := call.Arguments[0]
		if !goja.IsUndefined(arg) && !goja.IsNull(arg) {
			if obj, ok := arg.(*goja.Object); ok {
				behavior = scrollBehaviorFromObject(obj)
				if v := obj.Get("block"); v != nil && !goja.IsUndefined(v) {
					block = v.String()
				}
				if v := obj.Get("inline"); v != nil && !goja.IsUndefined(v) {
					inline = v.String()
				}
			} else if arg.ToBoolean() {
				block = "start"
				inline = "nearest"
			} else {
				block = "end"
				inline = "nearest"
			}
		}
	}
	block = strings.ToLower(strings.TrimSpace(block))
	inline = strings.ToLower(strings.TrimSpace(inline))

	provider := r.layoutGeometryProvider()
	if provider == nil {
		return
	}

	for ancestor := node.Parent; ancestor != nil; ancestor = ancestor.Parent {
		info, ok := provider(ancestor)
		if !ok || !info.ScrollContainer {
			continue
		}
		r.scrollAncestorToReveal(ancestor, node, provider, r.computedValuesStyleOnly, block, inline, behavior)
	}

	r.scrollViewportToReveal(node, provider, r.computedValuesStyleOnly, block, inline, behavior)
}

func (r *Runtime) revealNodeNearest(node *dom.Node) {
	if r == nil || node == nil {
		return
	}
	provider := r.cachedLayoutGeometryProvider()
	if provider == nil {
		return
	}
	styleFn := r.staticComputedStyleProvider()
	if styleFn == nil {
		styleFn = r.computedValuesStyleOnly
	}
	for ancestor := node.Parent; ancestor != nil; ancestor = ancestor.Parent {
		info, ok := provider(ancestor)
		if !ok || !info.ScrollContainer {
			continue
		}
		r.scrollAncestorToReveal(ancestor, node, provider, styleFn, "nearest", "nearest", "")
	}
	r.scrollViewportToReveal(node, provider, styleFn, "nearest", "nearest", "")
}

func (r *Runtime) scrollAncestorToReveal(ancestor, target *dom.Node, provider LayoutGeometryProvider, styleFn func(*dom.Node) map[string]string, block, inline, behavior string) {
	aInfo, ok := provider(ancestor)
	if !ok {
		return
	}
	tInfo, ok := provider(target)
	if !ok {
		return
	}

	curTop := r.elementScrollOffset(ancestor, "scrollTop")
	curLeft := r.elementScrollOffset(ancestor, "scrollLeft")

	targetX, targetY := tInfo.X, tInfo.Y
	if tInfo.Sticky {
		targetX, targetY = tInfo.StaticX, tInfo.StaticY
	}
	relY := targetY - (aInfo.Y + aInfo.BorderTop)
	relX := targetX - (aInfo.X + aInfo.BorderLeft)

	clientH := aInfo.Height - aInfo.BorderTop - aInfo.BorderBottom
	clientW := aInfo.Width - aInfo.BorderLeft - aInfo.BorderRight
	if clientH < 0 {
		clientH = 0
	}
	if clientW < 0 {
		clientW = 0
	}
	style := styleFn(ancestor)
	padTop := scrollPaddingPx(style, "scroll-padding-top")
	padBottom := scrollPaddingPx(style, "scroll-padding-bottom")
	padLeft := scrollPaddingPx(style, "scroll-padding-left")
	padRight := scrollPaddingPx(style, "scroll-padding-right")

	newTop := scrollAxisTarget(relY, tInfo.Height, clientH, padTop, padBottom, curTop, block)
	newLeft := scrollAxisTarget(relX, tInfo.Width, clientW, padLeft, padRight, curLeft, inline)

	if newTop != curTop || newLeft != curLeft {
		if strings.EqualFold(behavior, "smooth") || (behavior == "" && strings.EqualFold(strings.TrimSpace(style["scroll-behavior"]), "smooth")) {
			r.startElementSmoothScroll(ancestor, newLeft, newTop)
			return
		}
	}
	r.cancelScrollAnimation(ancestor)
	if newTop != curTop {
		r.setElementScrollOffset(ancestor, "scrollTop", newTop)
	}
	if newLeft != curLeft {
		r.setElementScrollOffset(ancestor, "scrollLeft", newLeft)
	}
}

func (r *Runtime) scrollViewportToReveal(target *dom.Node, provider LayoutGeometryProvider, styleFn func(*dom.Node) map[string]string, block, inline, behavior string) {
	tInfo, ok := provider(target)
	if !ok {
		return
	}
	vw, vh := r.ViewportSize()
	curY := r.WindowScrollY()
	r.scrollMu.Lock()
	curX := r.windowScrollX
	r.scrollMu.Unlock()

	scroller := r.documentScrollingElementNode()
	var originX, originY float64
	var style map[string]string
	if scroller != nil {
		style = styleFn(scroller)
	}
	padTop := scrollPaddingPx(style, "scroll-padding-top")
	padBottom := scrollPaddingPx(style, "scroll-padding-bottom")
	padLeft := scrollPaddingPx(style, "scroll-padding-left")
	padRight := scrollPaddingPx(style, "scroll-padding-right")

	targetX, targetY := tInfo.X, tInfo.Y
	if tInfo.Sticky {
		targetX, targetY = tInfo.StaticX, tInfo.StaticY
	}
	relY := targetY - originY
	relX := targetX - originX

	newY := scrollAxisTarget(relY, tInfo.Height, float64(vh), padTop, padBottom, curY, block)
	newX := scrollAxisTarget(relX, tInfo.Width, float64(vw), padLeft, padRight, curX, inline)

	if newY != curY || newX != curX {
		if strings.EqualFold(behavior, "smooth") || (behavior == "" && strings.EqualFold(strings.TrimSpace(style["scroll-behavior"]), "smooth")) {
			r.startWindowSmoothScroll(newX, newY)
			return
		}
	}
	r.cancelViewportScrollAnimation()
	if newY != curY || newX != curX {
		r.setWindowScroll(newX, newY, false)
	}
}

func scrollAxisTarget(elPos, elSize, clientSize, padStart, padEnd, cur float64, alignment string) float64 {
	switch strings.ToLower(strings.TrimSpace(alignment)) {
	case "center", "end":
		return snapPositionForAlign(elPos, elSize, clientSize, padStart, padEnd, alignment)
	case "nearest":
		viewStart := cur + padStart
		viewEnd := cur + clientSize - padEnd
		if elPos >= viewStart && elPos+elSize <= viewEnd {
			return cur
		}
		if elPos < viewStart {
			return elPos - padStart
		}
		return elPos + elSize - (clientSize - padEnd)
	default:
		return snapPositionForAlign(elPos, elSize, clientSize, padStart, padEnd, "start")
	}
}

func (r *Runtime) elementScrollOffset(node *dom.Node, prop string) float64 {
	r.scrollMu.Lock()
	defer r.scrollMu.Unlock()
	return r.scrollPositions[scrollKey{node: node, prop: prop}]
}

func (r *Runtime) installWindowScrollMethods() {
	win := r.vm.GlobalObject()
	for prop, index := range map[string]int{"innerWidth": 0, "innerHeight": 1} {
		index := index
		_ = win.DefineAccessorProperty(prop, r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			width, height := r.ViewportSize()
			if index == 0 {
				return r.vm.ToValue(width)
			}
			return r.vm.ToValue(height)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}

	_ = win.DefineAccessorProperty("devicePixelRatio", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		r.dprMu.Lock()
		v := r.devicePixelRatio
		r.dprMu.Unlock()
		return r.vm.ToValue(v)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	for _, prop := range []string{"scrollX", "pageXOffset"} {
		prop := prop
		_ = win.DefineAccessorProperty(prop, r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			r.scrollMu.Lock()
			v := r.windowScrollX
			r.scrollMu.Unlock()
			return r.vm.ToValue(v)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	for _, prop := range []string{"scrollY", "pageYOffset"} {
		prop := prop
		_ = win.DefineAccessorProperty(prop, r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			r.scrollMu.Lock()
			v := r.windowScrollY
			r.scrollMu.Unlock()
			return r.vm.ToValue(v)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}

	for _, method := range []string{"scrollTo", "scroll", "scrollBy"} {
		method := method
		_ = win.Set(method, func(call goja.FunctionCall) goja.Value {
			r.handleWindowScroll(method, call)
			return goja.Undefined()
		})
	}
}

func (r *Runtime) SetDevicePixelRatio(dpr float64) {
	if !(dpr > 0) || math.IsInf(dpr, 0) {
		return
	}
	r.dprMu.Lock()
	r.devicePixelRatio = dpr
	r.dprMu.Unlock()
	r.refreshMediaQueries()
}

func (r *Runtime) handleWindowScroll(method string, call goja.FunctionCall) {
	var dx, dy float64
	behavior := ""
	if len(call.Arguments) > 0 {
		arg := call.Arguments[0]
		if arg != nil && !goja.IsUndefined(arg) && !goja.IsNull(arg) {
			obj, isObj := arg.(*goja.Object)
			if isObj {
				behavior = scrollBehaviorFromObject(obj)
				if v := obj.Get("top"); v != nil && !goja.IsUndefined(v) {
					dy = v.ToFloat()
				}
				if v := obj.Get("left"); v != nil && !goja.IsUndefined(v) {
					dx = v.ToFloat()
				}
			} else {
				dx = arg.ToFloat()
				if len(call.Arguments) > 1 {
					dy = call.Arguments[1].ToFloat()
				}
			}
		}
	}

	if r.effectiveScrollBehavior(r.documentScrollingElementNode(), behavior) {
		if method == "scrollBy" {
			r.scrollMu.Lock()
			dx += r.windowScrollX
			dy += r.windowScrollY
			r.scrollMu.Unlock()
		}
		r.startWindowSmoothScroll(dx, dy)
		return
	}
	r.cancelViewportScrollAnimation()
	r.setWindowScroll(dx, dy, method == "scrollBy")
}

func (r *Runtime) setWindowScroll(x, y float64, relative bool) {
	if r == nil {
		return
	}
	maxX, maxY, boundedX, boundedY := r.windowScrollBounds()
	r.scrollMu.Lock()
	oldX, oldY := r.windowScrollX, r.windowScrollY
	if relative {
		x += oldX
		y += oldY
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if boundedX && x > maxX {
		x = maxX
	}
	if boundedY && y > maxY {
		y = maxY
	}
	r.windowScrollX, r.windowScrollY = x, y
	moved := x != oldX || y != oldY
	r.scrollMu.Unlock()
	if moved {
		r.queueViewportScrollEvent()
		if r.opts.OnViewportScroll != nil {
			r.opts.OnViewportScroll(x, y)
		}
	}
}

func (r *Runtime) ScrollWindowBy(dx, dy float64) {
	r.cancelViewportScrollAnimation()
	r.setWindowScroll(dx, dy, true)
}

func (r *Runtime) SetElementScrollOffset(node *dom.Node, prop string, value float64) {
	if r == nil || node == nil {
		return
	}
	r.cancelScrollAnimation(node)
	r.setElementScrollOffset(node, prop, value)
}

func isScrollTextControl(node *dom.Node) bool {
	if node == nil || !node.Element() {
		return false
	}
	if node.DataAtom == dom.AtomTextarea {
		return true
	}
	if node.DataAtom != dom.AtomInput {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(node.GetAttribute("type"))) {
	case "email", "date", "month", "week", "time", "datetime-local", "number", "range", "color", "checkbox", "radio", "file", "hidden", "submit", "image", "reset", "button":
		return false
	default:
		return true
	}
}

func normalizeScrollToken(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimSuffix(value, "!important")
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func (r *Runtime) scrollOverflowAxis(node *dom.Node, xAxis bool) string {
	style := r.computedValuesStyleOnly(node)
	axis := "y"
	if xAxis {
		axis = "x"
	}
	if v, ok := style["overflow-"+axis]; ok {
		if token := normalizeScrollToken(v); token != "" {
			return token
		}
	}
	if v, ok := style["overflow"]; ok {
		fields := strings.Fields(normalizeScrollToken(v))
		if len(fields) >= 2 {
			if xAxis {
				return fields[0]
			}
			return fields[1]
		}
		if len(fields) == 1 {
			return fields[0]
		}
	}
	return ""
}

func (r *Runtime) userScrollableAxes(node *dom.Node) (bool, bool) {
	if isScrollTextControl(node) {
		if node.DataAtom == dom.AtomTextarea {
			return true, true
		}
		return true, false
	}
	ox := r.scrollOverflowAxis(node, true)
	oy := r.scrollOverflowAxis(node, false)
	return ox == "scroll" || ox == "auto", oy == "scroll" || oy == "auto"
}

func (r *Runtime) overscrollChainingBlocked(node *dom.Node, xAxis bool) bool {
	style := r.computedValuesStyleOnly(node)
	key := "overscroll-behavior-y"
	if xAxis {
		key = "overscroll-behavior-x"
	}
	if v, ok := style[key]; ok {
		token := normalizeScrollToken(v)
		if token == "contain" || token == "none" {
			return true
		}
		if token != "" {
			return false
		}
	}
	if v, ok := style["overscroll-behavior"]; ok {
		v = strings.ToLower(strings.TrimSpace(v))
		v = strings.TrimSuffix(v, "!important")
		fields := strings.Fields(strings.TrimSpace(v))
		token := ""
		if len(fields) >= 2 {
			if xAxis {
				token = fields[0]
			} else {
				token = fields[1]
			}
		} else if len(fields) == 1 {
			token = fields[0]
		}
		return token == "contain" || token == "none"
	}
	return false
}

func (r *Runtime) consumeWindowScroll(remX, remY float64) (float64, float64) {
	r.cancelViewportScrollAnimation()
	curX := r.WindowScrollX()
	curY := r.WindowScrollY()
	newX, newY := r.clampWindowScroll(curX+remX, curY+remY)
	if newX != curX || newY != curY {
		r.setWindowScroll(newX, newY, false)
	}
	return remX - (newX - curX), remY - (newY - curY)
}

func (r *Runtime) BeginTouchScroll() {
	if r == nil {
		return
	}
	r.scrollMu.Lock()
	r.touchHolds++
	r.scrollMu.Unlock()
}

func (r *Runtime) EndTouchScroll(target *dom.Node, velX, velY float64) {
	if r == nil {
		return
	}
	if target != nil {
		allowX, allowY := r.touchActionAxes(target)
		if !allowX {
			velX = 0
		}
		if !allowY {
			velY = 0
		}
	}
	r.scrollMu.Lock()
	if r.touchHolds > 0 {
		r.touchHolds--
	}
	if target != nil && (math.Abs(velX) >= touchFlingMinVelocity || math.Abs(velY) >= touchFlingMinVelocity) {
		if r.touchFlings == nil {
			r.touchFlings = make(map[*dom.Node]*touchFling)
		}
		r.touchFlings[target] = &touchFling{target: target, velX: velX, velY: velY}
	}
	r.scrollMu.Unlock()
}

func (r *Runtime) advanceTouchFlings() {
	if r == nil {
		return
	}
	r.scrollMu.Lock()
	if len(r.touchFlings) == 0 {
		r.scrollMu.Unlock()
		return
	}
	targets := make([]*dom.Node, 0, len(r.touchFlings))
	for target := range r.touchFlings {
		targets = append(targets, target)
	}
	r.scrollMu.Unlock()
	for _, target := range targets {
		r.scrollMu.Lock()
		fling := r.touchFlings[target]
		var velX, velY float64
		if fling != nil {
			velX, velY = fling.velX, fling.velY
		}
		r.scrollMu.Unlock()
		if fling == nil {
			continue
		}
		if !r.nodeConnectedToDocument(target) {
			r.scrollMu.Lock()
			if r.touchFlings[target] == fling {
				delete(r.touchFlings, target)
			}
			r.scrollMu.Unlock()
			continue
		}
		consumedX, consumedY := r.scrollChainBy(target, velX, velY)
		r.scrollMu.Lock()
		if r.touchFlings[target] == fling {
			fling.velX *= touchFlingDecay
			fling.velY *= touchFlingDecay
			if (consumedX == 0 && consumedY == 0) || (math.Abs(fling.velX) < touchFlingMinVelocity && math.Abs(fling.velY) < touchFlingMinVelocity) {
				delete(r.touchFlings, target)
			}
		}
		r.scrollMu.Unlock()
	}
}

func (r *Runtime) touchActionAxes(node *dom.Node) (bool, bool) {
	allowX, allowY := true, true
	for cur := node; cur != nil && cur.Element(); cur = cur.Parent {
		for _, token := range strings.Fields(strings.ToLower(r.computedValuesStyleOnly(cur)["touch-action"])) {
			switch token {
			case "none":
				allowX, allowY = false, false
			case "pan-x", "pan-left", "pan-right":
				allowY = false
			case "pan-y", "pan-up", "pan-down":
				allowX = false
			}
		}
		if r.isDocumentScrollingElement(cur) {
			break
		}
		if canX, canY := r.userScrollableAxes(cur); canX || canY {
			break
		}
	}
	return allowX, allowY
}

func (r *Runtime) ScrollChainByTouch(node *dom.Node, dx, dy float64) {
	if r == nil || node == nil {
		return
	}
	allowX, allowY := r.touchActionAxes(node)
	if !allowX {
		dx = 0
	}
	if !allowY {
		dy = 0
	}
	r.scrollChainBy(node, dx, dy)
}

func (r *Runtime) ScrollChainBy(node *dom.Node, dx, dy float64) {
	r.scrollChainBy(node, dx, dy)
}

func (r *Runtime) ConsumeElementScrollChain(node *dom.Node, dx, dy float64) (float64, float64, bool) {
	if r == nil || node == nil || (dx == 0 && dy == 0) {
		return dx, dy, false
	}
	remX, remY := dx, dy
	for cur := node; cur != nil && (remX != 0 || remY != 0); cur = cur.Parent {
		if !cur.Element() {
			continue
		}
		if r.isDocumentScrollingElement(cur) {
			break
		}
		remX, remY = r.consumeElementScroll(cur, remX, remY)
	}
	return remX, remY, remX != dx || remY != dy
}

func (r *Runtime) consumeElementScroll(cur *dom.Node, remX, remY float64) (float64, float64) {
	canX, canY := r.userScrollableAxes(cur)
	if !canX && !canY {
		return remX, remY
	}
	if canX && remX != 0 {
		if max, _, bounded := r.elementScrollBounds(cur, "scrollLeft"); bounded {
			old := r.ElementScrollOffset(cur, "scrollLeft")
			value := old + remX
			if value < 0 {
				value = 0
			}
			if value > max {
				value = max
			}
			if value != old {
				r.cancelScrollAnimation(cur)
				r.setElementScrollOffset(cur, "scrollLeft", value)
				remX -= value - old
			}
		}
	}
	if canY && remY != 0 {
		if max, _, bounded := r.elementScrollBounds(cur, "scrollTop"); bounded {
			old := r.ElementScrollOffset(cur, "scrollTop")
			value := old + remY
			if value < 0 {
				value = 0
			}
			if value > max {
				value = max
			}
			if value != old {
				r.cancelScrollAnimation(cur)
				r.setElementScrollOffset(cur, "scrollTop", value)
				remY -= value - old
			}
		}
	}
	if remX != 0 && canX && r.overscrollChainingBlocked(cur, true) {
		remX = 0
	}
	if remY != 0 && canY && r.overscrollChainingBlocked(cur, false) {
		remY = 0
	}
	return remX, remY
}

func (r *Runtime) consumeDocumentScroll(node *dom.Node, dx, dy float64) (float64, float64) {
	remX, remY := dx, dy
	for cur := node; cur != nil && (remX != 0 || remY != 0); cur = cur.Parent {
		if !cur.Element() {
			continue
		}
		if r.isDocumentScrollingElement(cur) {
			remX, remY = r.consumeWindowScroll(remX, remY)
			break
		}
		remX, remY = r.consumeElementScroll(cur, remX, remY)
	}
	return remX, remY
}

func (r *Runtime) scrollChainBy(node *dom.Node, dx, dy float64) (float64, float64) {
	if r == nil || (dx == 0 && dy == 0) {
		return 0, 0
	}
	remX, remY := dx, dy
	for cur := node; cur != nil && (remX != 0 || remY != 0); {
		if cur.Element() && cur.Doc != nil && cur.Doc != r.domDoc {
			if owner := r.runtimeForDocument(cur.Doc); owner != nil && owner != r {
				remX, remY = owner.consumeDocumentScroll(cur, remX, remY)
				frame := r.iframeForDocument(cur.Doc)
				if frame == nil {
					return dx - remX, dy - remY
				}
				cur = frame
				continue
			}
		}
		if !cur.Element() {
			cur = cur.Parent
			continue
		}
		if r.isDocumentScrollingElement(cur) {
			remX, remY = r.consumeWindowScroll(remX, remY)
			break
		}
		remX, remY = r.consumeElementScroll(cur, remX, remY)
		cur = cur.Parent
	}
	if remX != 0 || remY != 0 {
		remX, remY = r.consumeWindowScroll(remX, remY)
	}
	return dx - remX, dy - remY
}

func (r *Runtime) keyScrollClient(node *dom.Node) (float64, float64) {
	vw, vh := r.ViewportSize()
	defW, defH := float64(vw), float64(vh)
	provider := r.layoutGeometryProvider()
	if provider == nil {
		return defW, defH
	}
	for cur := node; cur != nil; cur = cur.Parent {
		if !cur.Element() {
			continue
		}
		if cur.Doc != nil && cur.Doc != r.domDoc {
			if owner := r.runtimeForDocument(cur.Doc); owner != nil && owner != r {
				return owner.keyScrollClient(cur)
			}
		}
		if r.isDocumentScrollingElement(cur) {
			return defW, defH
		}
		if isScrollTextControl(cur) {
			continue
		}
		canX, canY := r.userScrollableAxes(cur)
		if !canX && !canY {
			continue
		}
		info, ok := provider(cur)
		if !ok {
			continue
		}
		w := info.Width - info.BorderLeft - info.BorderRight
		h := info.Height - info.BorderTop - info.BorderBottom
		if w > 0 && h > 0 {
			return w, h
		}
		if w <= 0 {
			w = defW
		}
		if h <= 0 {
			h = defH
		}
		return w, h
	}
	return defW, defH
}

func (r *Runtime) ScrollForKey(node *dom.Node, key string, shift bool) bool {
	if r == nil {
		return false
	}
	const line = 40.0
	clientW, clientH := r.keyScrollClient(node)
	pageX := clientW * 9 / 10
	if pageX < 1 {
		pageX = 1
	}
	pageY := clientH * 9 / 10
	if pageY < 1 {
		pageY = 1
	}
	var dx, dy float64
	switch key {
	case "ArrowLeft":
		dx = -line
	case "ArrowRight":
		dx = line
	case "ArrowUp":
		dy = -line
	case "ArrowDown":
		dy = line
	case "PageUp":
		dy = -pageY
	case "PageDown":
		dy = pageY
	case "Home":
		dy = -1e9
	case "End":
		dy = 1e9
	case " ":
		if shift {
			dy = -pageY
		} else {
			dy = pageY
		}
	default:
		return false
	}
	r.ScrollChainBy(node, dx, dy)
	return true
}

func (r *Runtime) newDOMRectList(rects []*goja.Object) *goja.Object {
	list := r.vm.NewObject()
	if rects == nil {
		rects = []*goja.Object{}
	}
	for i, rect := range rects {
		_ = list.Set(fmt.Sprintf("%d", i), rect)
	}
	_ = list.Set("length", len(rects))
	_ = list.Set("item", func(call goja.FunctionCall) goja.Value {
		idx := int(call.Argument(0).ToInteger())
		if idx < 0 || idx >= len(rects) {
			return goja.Null()
		}
		return rects[idx]
	})
	if iterator, err := r.vm.RunString("Array.prototype[Symbol.iterator]"); err == nil {
		_ = list.DefineDataPropertySymbol(goja.SymIterator, iterator, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	return list
}

type scrollKey struct {
	node *dom.Node
	prop string
}

func min64(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
