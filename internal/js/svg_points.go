package js

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) svgListProxy(target *goja.Object, getIndex func(int) goja.Value, setIndex func(int, goja.Value)) *goja.Object {
	proxy := r.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(t *goja.Object, property string, _ goja.Value) goja.Value {
			if isCanonicalIndex(property) {
				idx, _ := strconv.Atoi(property)
				if getIndex != nil {
					return getIndex(idx)
				}
				return goja.Undefined()
			}
			return t.Get(property)
		},
		Set: func(t *goja.Object, property string, _ goja.Value, _ goja.Value) bool {
			if isCanonicalIndex(property) {
				panic(r.newDOMExceptionValue("NoModificationAllowedError", "Failed to set the '"+property+"' property: The list is readonly."))
			}
			return true
		},
	})
	return r.vm.ToValue(proxy).ToObject(r.vm)
}

type svgPointListState struct {
	r        *Runtime
	node     *dom.Node
	attr     string
	pts      []*svgPointState
	lastAttr string
	hasLast  bool
	gen      int
}

func svgParsePointNumbers(s string) []float64 {
	skipWS := func(i int) int {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '\f') {
			i++
		}
		return i
	}
	var nums []float64
	i := skipWS(0)
	for i < len(s) {
		v, rest, ok := svgScanNumber(s[i:])
		if !ok {
			return nil
		}
		nums = append(nums, float64(float32(v)))
		i = len(s) - len(rest)
		i = skipWS(i)
		if i < len(s) && s[i] == ',' {
			i++
			i = skipWS(i)
			if i < len(s) && s[i] == ',' {
				return nil
			}
		}
	}
	return nums
}

func (s *svgPointListState) sync() {
	raw, _ := s.r.svgGetAttr(s.node, s.attr)
	if s.hasLast && raw == s.lastAttr {
		return
	}
	s.gen++
	s.hasLast = true
	s.lastAttr = raw
	nums := svgParsePointNumbers(raw)
	s.pts = nil
	for i := 0; i+1 < len(nums); i += 2 {
		s.pts = append(s.pts, &svgPointState{x: nums[i], y: nums[i+1]})
	}
}

func (s *svgPointListState) write() {
	if len(s.pts) == 0 {
		s.r.svgRemoveAttr(s.node, s.attr)
		s.lastAttr = ""
		return
	}
	parts := make([]string, len(s.pts))
	for i, p := range s.pts {
		parts[i] = svgFormatFloat(p.x) + "," + svgFormatFloat(p.y)
	}
	ser := strings.Join(parts, " ")
	s.r.svgSetAttr(s.node, s.attr, ser)
	s.lastAttr = ser
}

func (r *Runtime) svgPointListObject(state *svgPointListState, immutable bool) *goja.Object {
	obj := r.svgNewValueObject("SVGPointList")
	guard := func(method string) {
		if immutable {
			panic(r.newDOMExceptionValue("NoModificationAllowedError", "Failed to execute '"+method+"' on 'SVGPointList': The list is readonly."))
		}
	}
	itemAt := func(idx int) *goja.Object {
		state.sync()
		gen := state.gen
		src := state.pts[idx]
		itemVal := &svgPointState{x: src.x, y: src.y}
		return svgPointObjectTracked(r, itemVal, func() {
			if gen == state.gen && idx >= 0 && idx < len(state.pts) {
				state.pts[idx].x = itemVal.x
				state.pts[idx].y = itemVal.y
				state.write()
			}
		})
	}
	boundsPanic := func(method string) {
		panic(r.newDOMExceptionValue("IndexSizeError", "Failed to execute '"+method+"' on 'SVGPointList': The index provided is outside the range of the list."))
	}
	r.svgDefineAccessor(obj, "numberOfItems", func(goja.FunctionCall) goja.Value {
		state.sync()
		return r.vm.ToValue(len(state.pts))
	}, nil)
	r.svgDefineAccessor(obj, "length", func(goja.FunctionCall) goja.Value {
		state.sync()
		return r.vm.ToValue(len(state.pts))
	}, nil)
	_ = obj.Set("getItem", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'getItem' on 'SVGPointList': 1 argument required, but only 0 present."))
		}
		idx := int(call.Argument(0).ToInteger())
		state.sync()
		if idx < 0 || idx >= len(state.pts) {
			boundsPanic("getItem")
		}
		return itemAt(idx)
	})
	_ = obj.Set("initialize", func(call goja.FunctionCall) goja.Value {
		guard("initialize")
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'initialize' on 'SVGPointList': 1 argument required, but only 0 present."))
		}
		state.sync()
		state.pts = []*svgPointState{svgPointFromValue(call.Argument(0))}
		state.write()
		return itemAt(0)
	})
	_ = obj.Set("insertItemBefore", func(call goja.FunctionCall) goja.Value {
		guard("insertItemBefore")
		state.sync()
		idx := int(call.Argument(1).ToInteger())
		if idx < 0 || idx > len(state.pts) {
			boundsPanic("insertItemBefore")
		}
		state.pts = append(state.pts, nil)
		copy(state.pts[idx+1:], state.pts[idx:])
		state.pts[idx] = svgPointFromValue(call.Argument(0))
		state.write()
		return itemAt(idx)
	})
	_ = obj.Set("replaceItem", func(call goja.FunctionCall) goja.Value {
		guard("replaceItem")
		state.sync()
		idx := int(call.Argument(1).ToInteger())
		if idx < 0 || idx >= len(state.pts) {
			boundsPanic("replaceItem")
		}
		state.pts[idx] = svgPointFromValue(call.Argument(0))
		state.write()
		return itemAt(idx)
	})
	_ = obj.Set("removeItem", func(call goja.FunctionCall) goja.Value {
		guard("removeItem")
		state.sync()
		idx := int(call.Argument(0).ToInteger())
		if idx < 0 || idx >= len(state.pts) {
			boundsPanic("removeItem")
		}
		removed := state.pts[idx]
		state.pts = append(state.pts[:idx], state.pts[idx+1:]...)
		state.write()
		return svgPointObject(r, removed)
	})
	_ = obj.Set("appendItem", func(call goja.FunctionCall) goja.Value {
		guard("appendItem")
		state.sync()
		state.pts = append(state.pts, svgPointFromValue(call.Argument(0)))
		state.write()
		return itemAt(len(state.pts) - 1)
	})
	_ = obj.Set("clear", func(goja.FunctionCall) goja.Value {
		guard("clear")
		state.sync()
		state.pts = nil
		state.write()
		return goja.Undefined()
	})
	var setIndex func(int, goja.Value)
	if !immutable {
		setIndex = func(idx int, v goja.Value) {
			state.sync()
			if idx < 0 || idx > len(state.pts) {
				boundsPanic("setItem")
			}
			if idx == len(state.pts) {
				state.pts = append(state.pts, svgPointFromValue(v))
			} else {
				state.pts[idx] = svgPointFromValue(v)
			}
			state.write()
		}
	}
	return r.svgListProxy(obj, func(idx int) goja.Value {
		state.sync()
		if idx < 0 || idx >= len(state.pts) {
			return goja.Undefined()
		}
		return itemAt(idx)
	}, setIndex)
}

func (r *Runtime) svgPointsWrapper(node *dom.Node, attr string) *goja.Object {
	state := &svgPointListState{r: r, node: node, attr: attr}
	obj := r.svgNewValueObject("SVGAnimatedPoints")
	noMod := func(method string) goja.Value {
		panic(r.newDOMExceptionValue("NoModificationAllowedError", "Failed to execute '"+method+"' on 'SVGAnimatedPoints': The list is readonly."))
	}
	baseList := r.svgPointListObject(state, false)
	animList := r.svgPointListObject(state, true)
	_ = obj.DefineAccessorProperty("baseVal", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return baseList
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = obj.DefineAccessorProperty("animVal", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return animList
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.svgDefineAccessor(obj, "numberOfItems", func(goja.FunctionCall) goja.Value {
		state.sync()
		return r.vm.ToValue(len(state.pts))
	}, nil)
	r.svgDefineAccessor(obj, "length", func(goja.FunctionCall) goja.Value {
		state.sync()
		return r.vm.ToValue(len(state.pts))
	}, nil)
	_ = obj.Set("getItem", func(call goja.FunctionCall) goja.Value {
		idx := int(call.Argument(0).ToInteger())
		state.sync()
		if idx < 0 || idx >= len(state.pts) {
			panic(r.newDOMExceptionValue("IndexSizeError", "Failed to execute 'getItem' on 'SVGPointList': The index provided is outside the range of the list."))
		}
		return svgPointObject(r, state.pts[idx])
	})
	for _, m := range []string{"clear", "initialize", "insertItemBefore", "replaceItem", "removeItem", "appendItem"} {
		method := m
		_ = obj.Set(method, func(goja.FunctionCall) goja.Value {
			return noMod(method)
		})
	}
	return r.svgListProxy(obj, func(idx int) goja.Value {
		state.sync()
		if idx < 0 || idx >= len(state.pts) {
			return goja.Undefined()
		}
		return svgPointObject(r, state.pts[idx])
	}, nil)
}

type svgAnimTimeline struct {
	anchor  time.Time
	base    float64
	paused  bool
	frozen  float64
	started bool
}

func (r *Runtime) svgTimelineFor(node *dom.Node) *svgAnimTimeline {
	if r.svgTimelines == nil {
		r.svgTimelines = make(map[*dom.Node]*svgAnimTimeline)
	}
	tl := r.svgTimelines[node]
	if tl == nil {
		tl = &svgAnimTimeline{anchor: time.Now()}
		r.svgTimelines[node] = tl
	}
	return tl
}

func (r *Runtime) svgCurrentTime(node *dom.Node) float64 {
	tl := r.svgTimelineFor(node)
	if tl.paused {
		return tl.frozen
	}
	if !tl.started {
		return 0
	}
	return tl.base + time.Since(tl.anchor).Seconds()
}

func (r *Runtime) svgStartAllTimelines() {
	if r.svgTimelines == nil {
		return
	}
	now := time.Now()
	for _, tl := range r.svgTimelines {
		if !tl.started && !tl.paused {
			tl.started = true
			tl.anchor = now
		}
	}
}

func (r *Runtime) svgSetArity(fn *goja.Object, n int) {
	if fn != nil {
		_ = fn.DefineDataProperty("length", r.vm.ToValue(n), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	}
}

func (r *Runtime) installSVGAnimationMethods(proto *goja.Object) {
	_ = proto.Set("getCurrentTime", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(0)
		}
		return r.vm.ToValue(r.svgCurrentTime(node))
	}))
	_ = proto.Set("setCurrentTime", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'setCurrentTime' on 'SVGSVGElement': 1 argument required, but only 0 present."))
		}
		v := call.Argument(0).ToFloat()
		if math.IsNaN(v) || math.IsInf(v, 0) {
			panic(r.vm.NewTypeError("Failed to execute 'setCurrentTime' on 'SVGSVGElement': The provided value is not finite."))
		}
		node := r.getNode(call.This)
		if node != nil {
			tl := r.svgTimelineFor(node)
			tl.started = true
			if tl.paused {
				tl.frozen = v
			} else {
				tl.base = v
				tl.anchor = time.Now()
			}
		}
		return goja.Undefined()
	}))
	_ = proto.Set("pauseAnimations", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node != nil {
			tl := r.svgTimelineFor(node)
			if !tl.started {
				tl.started = true
				tl.frozen = 0
			} else if !tl.paused {
				tl.frozen = tl.base + time.Since(tl.anchor).Seconds()
			}
			tl.paused = true
		}
		return goja.Undefined()
	}))
	_ = proto.Set("unpauseAnimations", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node != nil {
			tl := r.svgTimelineFor(node)
			tl.started = true
			if tl.paused {
				tl.base = tl.frozen
			} else {
				tl.base = 0
			}
			tl.anchor = time.Now()
			tl.paused = false
		}
		return goja.Undefined()
	}))
	suspend := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'suspendRedraw' on 'SVGSVGElement': 1 argument required, but only 0 present."))
		}
		return goja.Undefined()
	})
	r.svgSetArity(suspend.ToObject(r.vm), 1)
	_ = proto.Set("suspendRedraw", suspend)
	unsuspend := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'unsuspendRedraw' on 'SVGSVGElement': 1 argument required, but only 0 present."))
		}
		return goja.Undefined()
	})
	r.svgSetArity(unsuspend.ToObject(r.vm), 1)
	_ = proto.Set("unsuspendRedraw", unsuspend)
	_ = proto.Set("unsuspendRedrawAll", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return goja.Undefined()
	}))
	_ = proto.Set("forceRedraw", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return goja.Undefined()
	}))
}

func (r *Runtime) installSVGAnimationElementMethods(proto *goja.Object) {
	begin := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'beginElementAt' on 'SVGAnimationElement': 1 argument required, but only 0 present."))
		}
		return goja.Undefined()
	})
	r.svgSetArity(begin.ToObject(r.vm), 1)
	_ = proto.Set("beginElementAt", begin)
	_ = proto.Set("endElement", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return goja.Undefined()
	}))
	for _, name := range []string{"onbegin", "onend", "onrepeat"} {
		prop := name
		storageKey := "__svgAnimHandler_" + prop
		_ = proto.DefineAccessorProperty(prop, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			obj, ok := call.This.(*goja.Object)
			if !ok {
				return goja.Null()
			}
			v := obj.Get(storageKey)
			if v == nil || goja.IsUndefined(v) {
				return goja.Null()
			}
			return v
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			obj, ok := call.This.(*goja.Object)
			if !ok {
				return goja.Undefined()
			}
			arg := call.Argument(0)
			if arg == nil || goja.IsUndefined(arg) || goja.IsNull(arg) {
				arg = goja.Null()
			} else if _, isObj := arg.(*goja.Object); isObj {
				_ = r.vm.Set("__svgHandlerArg__", arg)
				isFn := false
				if tv, err := r.vm.RunString(`typeof __svgHandlerArg__ === "function"`); err == nil && tv != nil {
					isFn = tv.ToBoolean()
				}
				_ = r.vm.Set("__svgHandlerArg__", nil)
				if !isFn {
					arg = goja.Null()
				}
			} else if s, isStr := arg.Export().(string); isStr {
				if s == "" {
					arg = goja.Null()
				} else {
					arg = r.vm.ToValue(func(goja.FunctionCall) goja.Value { return goja.Undefined() })
				}
			} else {
				arg = goja.Null()
			}
			_ = obj.DefineDataProperty(storageKey, arg, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
}

func (r *Runtime) installSVGOwnerSVGElement(proto *goja.Object) {
	_ = proto.DefineAccessorProperty("ownerSVGElement", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Null()
		}
		for n := node; n != nil; n = n.Parent {
			if n.Element() && n.Namespace == dom.NSSVG && svgTagKey(n.Data) == "svg" {
				return r.wrapNode(n)
			}
		}
		return goja.Null()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
}
