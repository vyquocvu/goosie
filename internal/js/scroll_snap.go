package js

import (
	"math"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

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

func (r *Runtime) hasDispatchListeners(node *dom.Node, typ string) bool {
	for n := node; n != nil; n = n.Parent {
		if dom.HasEventListeners(n, typ) {
			return true
		}
	}
	r.winMu.Lock()
	defer r.winMu.Unlock()
	for _, l := range r.winListeners {
		if l.typ == typ {
			return true
		}
	}
	return false
}

func (r *Runtime) FlushScrollEvents() {
	if r == nil {
		return
	}
	r.advanceTouchFlings()
	r.advanceScrollAnimations()
	r.clampElementScrollOffsets()
	r.scrollMu.Lock()
	if len(r.scrollQueue) == 0 && len(r.scrollTurnOrder) == 0 {
		r.scrollMu.Unlock()
		return
	}
	due := r.scrollQueue
	r.scrollQueue = nil
	if len(r.scrollQueued) > 0 {
		clear(r.scrollQueued)
	}
	if r.scrollTurns == nil && len(due) > 0 {
		r.scrollTurns = make(map[*dom.Node]*scrollTurn)
	}
	r.scrollMu.Unlock()
	var activeNow map[*dom.Node]bool
	if len(due) > 0 {
		activeNow = make(map[*dom.Node]bool, len(due))
	}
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
		if r.hasDispatchListeners(node, "scroll") {
			r.dispatchWithWindowStep(node, dom.NewTrustedEvent("scroll", viewport, false))
		}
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
		if result.moved && r.hasDispatchListeners(node, "scroll") {
			r.dispatchWithWindowStep(node, dom.NewTrustedEvent("scroll", viewport, false))
		}
		if result.ready && (result.snap || r.hasSnapState(node)) {
			r.noteSnapChanged(node, result.targets)
		}
		if r.hasDispatchListeners(node, "scrollend") {
			r.dispatchWithWindowStep(node, dom.NewTrustedEvent("scrollend", viewport, false))
		}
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
