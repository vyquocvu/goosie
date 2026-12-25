package js

import (
	"net/url"
	"strconv"

	"github.com/dop251/goja"
)

type perfEntry struct {
	name            string
	entryType       string
	startTime       float64
	duration        float64
	initiatorType   string
	transferSize    int64
	encodedBodySize int64
	decodedBodySize int64
}

type perfObserver struct {
	callback  goja.Value
	types     map[string]bool
	all       bool
	buffered  bool
	records   []perfEntry
	scheduled bool
	obj       *goja.Object
	active    bool
}

const maxPerformanceEntries = 4096

func (r *Runtime) perfEntryObject(e perfEntry) *goja.Object {
	obj := r.vm.NewObject()
	_ = obj.Set("name", e.name)
	_ = obj.Set("entryType", e.entryType)
	_ = obj.Set("startTime", e.startTime)
	_ = obj.Set("duration", e.duration)
	if e.entryType == "resource" {
		_ = obj.Set("initiatorType", e.initiatorType)
		_ = obj.Set("responseEnd", e.startTime+e.duration)
		_ = obj.Set("transferSize", e.transferSize)
		_ = obj.Set("encodedBodySize", e.encodedBodySize)
		_ = obj.Set("decodedBodySize", e.decodedBodySize)
	}
	_ = obj.Set("toJSON", func(goja.FunctionCall) goja.Value {
		out := r.vm.NewObject()
		_ = out.Set("name", e.name)
		_ = out.Set("entryType", e.entryType)
		_ = out.Set("startTime", e.startTime)
		_ = out.Set("duration", e.duration)
		if e.entryType == "resource" {
			_ = out.Set("initiatorType", e.initiatorType)
			_ = out.Set("responseEnd", e.startTime+e.duration)
			_ = out.Set("transferSize", e.transferSize)
			_ = out.Set("encodedBodySize", e.encodedBodySize)
			_ = out.Set("decodedBodySize", e.decodedBodySize)
		}
		return out
	})
	return obj
}

func (r *Runtime) perfEntryArray(entries []perfEntry) *goja.Object {
	values := make([]interface{}, len(entries))
	for i, e := range entries {
		values[i] = r.perfEntryObject(e)
	}
	return r.vm.NewArray(values...)
}

func (r *Runtime) addPerfEntry(e perfEntry) {
	if len(r.perfEntries) >= maxPerformanceEntries {
		r.perfEntries = r.perfEntries[1:]
	}
	r.perfEntries = append(r.perfEntries, e)
	for _, ob := range r.perfObservers {
		if ob == nil || !ob.active {
			continue
		}
		if !ob.all && !ob.types[e.entryType] {
			continue
		}
		ob.records = append(ob.records, e)
		r.schedulePerfObserver(ob)
	}
}

func (r *Runtime) schedulePerfObserver(ob *perfObserver) {
	if ob.scheduled {
		return
	}
	ob.scheduled = true
	r.queueMicrotask(func() error {
		ob.scheduled = false
		if !ob.active || len(ob.records) == 0 {
			return nil
		}
		records := ob.records
		ob.records = nil
		list := r.vm.NewObject()
		entries := func(sel []perfEntry) *goja.Object { return r.perfEntryArray(sel) }
		_ = list.Set("getEntries", func(goja.FunctionCall) goja.Value { return entries(records) })
		_ = list.Set("getEntriesByType", func(call goja.FunctionCall) goja.Value {
			typ := call.Argument(0).String()
			var out []perfEntry
			for _, e := range records {
				if e.entryType == typ {
					out = append(out, e)
				}
			}
			return entries(out)
		})
		_ = list.Set("getEntriesByName", func(call goja.FunctionCall) goja.Value {
			name := call.Argument(0).String()
			var out []perfEntry
			for _, e := range records {
				if e.name == name {
					out = append(out, e)
				}
			}
			return entries(out)
		})
		cb, ok := goja.AssertFunction(ob.callback)
		if !ok {
			return nil
		}
		_, _ = cb(nil, list, ob.obj)
		return nil
	})
}

func sameOriginURL(a, b string) bool {
	ua, err := url.Parse(a)
	if err != nil || ua.Scheme == "" || ua.Host == "" {
		return false
	}
	ub, err := url.Parse(b)
	if err != nil || ub.Scheme == "" || ub.Host == "" {
		return false
	}
	return ua.Scheme == ub.Scheme && ua.Host == ub.Host
}

func (r *Runtime) RecordResourceTiming(initiatorType, name string, startedAt float64, bodyLen int, ok bool) {
	if !ok {
		return
	}
	e := perfEntry{
		name:          name,
		entryType:     "resource",
		startTime:     startedAt,
		duration:      r.performanceNow() - startedAt,
		initiatorType: initiatorType,
	}
	if sameOriginURL(name, r.opts.URL) {
		e.transferSize = int64(bodyLen)
		e.encodedBodySize = int64(bodyLen)
		e.decodedBodySize = int64(bodyLen)
	}
	r.perfMu.Lock()
	r.pendingPerf = append(r.pendingPerf, e)
	r.perfMu.Unlock()
}

func (r *Runtime) drainPendingPerf() {
	r.perfMu.Lock()
	pending := r.pendingPerf
	r.pendingPerf = nil
	r.perfMu.Unlock()
	for _, e := range pending {
		r.addPerfEntry(e)
	}
}

func (r *Runtime) PerformanceNow() float64 {
	if r == nil {
		return 0
	}
	return r.performanceNow()
}

func (r *Runtime) perfMarkByName(name string) (perfEntry, bool) {
	for i := len(r.perfEntries) - 1; i >= 0; i-- {
		e := r.perfEntries[i]
		if e.entryType == "mark" && e.name == name {
			return e, true
		}
	}
	return perfEntry{}, false
}

func (r *Runtime) setupPerfEntries(perfObj *goja.Object) {
	r.perfEntries = nil
	r.perfObservers = nil
	resourceTimingProto := r.vm.NewObject()
	r.defineInterfaceToStringTag("PerformanceResourceTiming", resourceTimingProto)
	resourceTimingCtor := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := r.vm.NewObject()
		_ = obj.SetPrototype(resourceTimingProto)
		return obj
	})
	resourceTimingCtorObj := resourceTimingCtor.(*goja.Object)
	_ = resourceTimingCtorObj.DefineDataProperty("prototype", resourceTimingProto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	_ = resourceTimingProto.DefineDataProperty("constructor", resourceTimingCtor, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = r.vm.Set("PerformanceResourceTiming", resourceTimingCtor)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("PerformanceResourceTiming", resourceTimingCtor)
		}
	}
	now := func() float64 { return r.performanceNow() }

	_ = perfObj.Set("mark", func(call goja.FunctionCall) goja.Value {
		name := call.Argument(0).String()
		start := now()
		if opts, ok := call.Argument(1).(*goja.Object); ok {
			if v := opts.Get("startTime"); v != nil && !goja.IsUndefined(v) {
				start = v.ToFloat()
			}
		}
		r.addPerfEntry(perfEntry{name: name, entryType: "mark", startTime: start})
		return goja.Undefined()
	})

	measureBoundary := func(name string, marksOnly bool) (float64, bool) {
		if marksOnly {
			if e, ok := r.perfMarkByName(name); ok {
				return e.startTime, true
			}
			return 0, false
		}
		for i := len(r.perfEntries) - 1; i >= 0; i-- {
			if r.perfEntries[i].name == name {
				e := r.perfEntries[i]
				return e.startTime + e.duration, true
			}
		}
		return 0, false
	}

	_ = perfObj.Set("measure", func(call goja.FunctionCall) goja.Value {
		name := call.Argument(0).String()
		start, end := now(), now()
		switch second := call.Argument(1).(type) {
		case *goja.Object:
			start, end = now(), now()
			boundary := func(v goja.Value, fallback float64) float64 {
				if v == nil || goja.IsUndefined(v) {
					return fallback
				}
				if isStringValue(v) {
					b, ok := measureBoundary(v.String(), true)
					if !ok {
						panic(r.domError("SyntaxError", "Failed to execute 'measure' on 'Performance': The mark '"+v.String()+"' does not exist."))
					}
					return b
				}
				return v.ToFloat()
			}
			start = boundary(second.Get("start"), start)
			end = boundary(second.Get("end"), end)
			if v := second.Get("duration"); v != nil && !goja.IsUndefined(v) {
				start = 0
				end = v.ToFloat()
			}
		default:
			if len(call.Arguments) >= 2 && !goja.IsUndefined(call.Argument(1)) {
				b, ok := measureBoundary(call.Argument(1).String(), true)
				if !ok {
					panic(r.domError("SyntaxError", "Failed to execute 'measure' on 'Performance': The mark '"+call.Argument(1).String()+"' does not exist."))
				}
				start = b
			}
			if len(call.Arguments) >= 3 && !goja.IsUndefined(call.Argument(2)) {
				b, ok := measureBoundary(call.Argument(2).String(), true)
				if !ok {
					panic(r.domError("SyntaxError", "Failed to execute 'measure' on 'Performance': The mark '"+call.Argument(2).String()+"' does not exist."))
				}
				end = b
			}
		}
		duration := end - start
		if duration < 0 {
			duration = 0
		}
		r.addPerfEntry(perfEntry{name: name, entryType: "measure", startTime: start, duration: duration})
		return goja.Undefined()
	})

	filterByType := func(typ string) []perfEntry {
		var out []perfEntry
		for _, e := range r.perfEntries {
			if e.entryType == typ {
				out = append(out, e)
			}
		}
		return out
	}
	_ = perfObj.Set("getEntries", func(goja.FunctionCall) goja.Value {
		r.drainPendingPerf()
		return r.perfEntryArray(append([]perfEntry(nil), r.perfEntries...))
	})
	_ = perfObj.Set("getEntriesByType", func(call goja.FunctionCall) goja.Value {
		r.drainPendingPerf()
		return r.perfEntryArray(filterByType(call.Argument(0).String()))
	})
	_ = perfObj.Set("getEntriesByName", func(call goja.FunctionCall) goja.Value {
		r.drainPendingPerf()
		name := call.Argument(0).String()
		typ := ""
		if len(call.Arguments) >= 2 && !goja.IsUndefined(call.Argument(1)) {
			typ = call.Argument(1).String()
		}
		var out []perfEntry
		for _, e := range r.perfEntries {
			if e.name == name && (typ == "" || e.entryType == typ) {
				out = append(out, e)
			}
		}
		return r.perfEntryArray(out)
	})
	_ = perfObj.Set("clearMarks", func(call goja.FunctionCall) goja.Value {
		r.clearPerfEntries("mark", call.Argument(0))
		return goja.Undefined()
	})
	_ = perfObj.Set("clearMeasures", func(call goja.FunctionCall) goja.Value {
		r.clearPerfEntries("measure", call.Argument(0))
		return goja.Undefined()
	})

	observerProto := r.vm.NewObject()
	ctor := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		callback := call.Argument(0)
		if _, ok := goja.AssertFunction(callback); !ok {
			panic(r.vm.NewTypeError("Failed to construct 'PerformanceObserver': parameter 1 is not a function."))
		}
		ob := &perfObserver{callback: callback, obj: call.This}
		_ = ob.obj.SetPrototype(observerProto)
		_ = ob.obj.Set("__observer__", r.vm.ToValue(len(r.perfObservers)))
		r.perfObservers = append(r.perfObservers, ob)
		return ob.obj
	})
	ctorObj := ctor.(*goja.Object)
	_ = ctorObj.DefineDataProperty("prototype", observerProto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	_ = observerProto.DefineDataProperty("constructor", ctor, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	observerOf := func(this goja.Value) *perfObserver {
		obj, _ := this.(*goja.Object)
		if obj == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		idx := int(obj.Get("__observer__").ToInteger())
		if idx < 0 || idx >= len(r.perfObservers) || r.perfObservers[idx] == nil || r.perfObservers[idx].obj != obj {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		return r.perfObservers[idx]
	}
	_ = observerProto.Set("observe", func(call goja.FunctionCall) goja.Value {
		ob := observerOf(call.This)
		options, _ := call.Argument(0).(*goja.Object)
		if options == nil {
			panic(r.vm.NewTypeError("Failed to execute 'observe' on 'PerformanceObserver': 1 argument required."))
		}
		ob.all = false
		ob.types = map[string]bool{}
		if v := options.Get("type"); v != nil && !goja.IsUndefined(v) {
			ob.types[v.String()] = true
		} else if v := options.Get("entryTypes"); v != nil && !goja.IsUndefined(v) {
			if arr, ok := v.(*goja.Object); ok {
				n := int(arr.Get("length").ToInteger())
				for i := 0; i < n; i++ {
					ob.types[arr.Get(strconv.Itoa(i)).String()] = true
				}
			}
		} else {
			panic(r.vm.NewTypeError("Failed to execute 'observe' on 'PerformanceObserver': required member is undefined."))
		}
		if v := options.Get("buffered"); v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
			for _, e := range r.perfEntries {
				if ob.types[e.entryType] {
					ob.records = append(ob.records, e)
				}
			}
			r.schedulePerfObserver(ob)
		}
		ob.active = true
		return goja.Undefined()
	})
	_ = observerProto.Set("disconnect", func(call goja.FunctionCall) goja.Value {
		ob := observerOf(call.This)
		ob.active = false
		ob.records = nil
		return goja.Undefined()
	})
	_ = observerProto.Set("takeRecords", func(call goja.FunctionCall) goja.Value {
		ob := observerOf(call.This)
		records := ob.records
		ob.records = nil
		return r.perfEntryArray(records)
	})
	_ = r.vm.Set("PerformanceObserver", ctor)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("PerformanceObserver", ctor)
		}
	}
}

func (r *Runtime) clearPerfEntries(entryType string, name goja.Value) {
	hasName := name != nil && !goja.IsUndefined(name)
	target := ""
	if hasName {
		target = name.String()
	}
	kept := r.perfEntries[:0]
	for _, e := range r.perfEntries {
		if e.entryType == entryType && (!hasName || e.name == target) {
			continue
		}
		kept = append(kept, e)
	}
	r.perfEntries = kept
}
