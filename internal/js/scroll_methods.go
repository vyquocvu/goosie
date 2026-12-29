package js

import (
	"fmt"
	"math"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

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
