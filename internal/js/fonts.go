package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) setupFonts() {
	docVal := r.vm.Get("document")
	doc, ok := docVal.(*goja.Object)
	if !ok {
		return
	}
	fonts := r.vm.NewObject()
	var faces []goja.Value
	var cssFaces []goja.Value
	currentFaces := func() []goja.Value {
		next := r.fontFacesForFamily("")
		if len(next) != len(cssFaces) {
			cssFaces = cssFaces[:0]
			for _, face := range next {
				cssFaces = append(cssFaces, face)
			}
		}
		out := make([]goja.Value, 0, len(cssFaces)+len(faces))
		out = append(out, cssFaces...)
		for _, face := range faces {
			seen := false
			for _, existing := range out {
				if existing.SameAs(face) {
					seen = true
					break
				}
			}
			if !seen {
				out = append(out, face)
			}
		}
		return out
	}

	_ = fonts.Set("status", "loaded")
	_ = fonts.Set("onloading", goja.Null())
	for _, eventName := range []string{"onloadingdone", "onloadingerror"} {
		eventName := eventName
		var handler goja.Value = goja.Null()
		_ = fonts.DefineAccessorProperty(eventName, r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			return handler
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			handler = call.Argument(0)
			if eventName == "onloadingdone" {
				if fn, ok := goja.AssertFunction(handler); ok {
					r.queueMicrotask(func() error {
						event := r.vm.NewObject()
						_ = event.Set("type", "loadingdone")
						matches := r.fontFacesForFamily("")
						values := make([]interface{}, len(matches))
						for i, face := range matches {
							values[i] = face
						}
						_ = event.Set("fontfaces", r.vm.NewArray(values...))
						_, err := fn(goja.Undefined(), event)
						return err
					})
				}
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}

	_ = fonts.Set("load", func(call goja.FunctionCall) goja.Value {
		p := r.newPromiseObj()
		if len(call.Arguments) == 0 || !isStringValue(call.Arguments[0]) {
			r.rejectPromise(p, namedError(r, "SyntaxError", "FontFaceSet.load: font argument must be a CSS font shorthand string"))
			return p.obj
		}
		spec := strings.TrimSpace(call.Arguments[0].String())
		if !hasFontSizeToken(spec) {
			r.rejectPromise(p, namedError(r, "SyntaxError", "FontFaceSet.load: could not parse font shorthand"))
			return p.obj
		}
		family := fontShorthandFamily(spec)
		if r.fontFamilyLoader != nil {
			r.fontFamilyLoader(fontShorthandFamilies(spec))
		}
		matches := r.fontFacesForFamily(family)
		values := make([]interface{}, len(matches))
		for i, face := range matches {
			values[i] = face
		}
		r.resolvePromise(p, r.vm.NewArray(values...))
		return p.obj
	})

	_ = fonts.Set("check", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 || !isStringValue(call.Arguments[0]) {
			return r.vm.ToValue(false)
		}
		spec := strings.TrimSpace(call.Arguments[0].String())
		if !hasFontSizeToken(spec) {
			return r.vm.ToValue(false)
		}
		if r.loadedFontFamilies == nil {
			return r.vm.ToValue(true)
		}
		loaded := map[string]bool{}
		for _, name := range r.loadedFontFamilies() {
			loaded[strings.ToLower(strings.TrimSpace(name))] = true
		}
		declared := map[string]bool{}
		for _, face := range r.fontFacesForFamily("") {
			if v := face.Get("family"); v != nil {
				declared[strings.ToLower(strings.TrimSpace(v.String()))] = true
			}
		}
		for _, family := range fontShorthandFamilies(spec) {
			name := strings.ToLower(strings.Trim(strings.TrimSpace(family), "\"'"))
			if name == "" || isGenericFontFamilyName(name) {
				continue
			}
			for _, face := range faces {
				faceObj, _ := face.(*goja.Object)
				st := r.fontFaceStates[faceObj]
				if st == nil || strings.ToLower(strings.TrimSpace(st.family)) != name {
					continue
				}
				if st.status != "loaded" {
					return r.vm.ToValue(false)
				}
			}
			if loaded[name] {
				continue
			}
			if declared[name] {
				return r.vm.ToValue(false)
			}
			for _, st := range r.fontFaceStates {
				if strings.ToLower(strings.TrimSpace(st.family)) == name && st.status == "loaded" {
					loaded[name] = true
				}
			}
			if !loaded[name] {
				hasJSFace := false
				for _, st := range r.fontFaceStates {
					if strings.ToLower(strings.TrimSpace(st.family)) == name {
						hasJSFace = true
					}
				}
				if hasJSFace {
					return r.vm.ToValue(false)
				}
			}
		}
		return r.vm.ToValue(true)
	})

	ready := r.newPromiseObj()
	r.fontsMu.Lock()
	r.fontsReady = ready
	r.fontsFaceSet = fonts
	r.fontsReadyResolved = true
	r.fontsMu.Unlock()
	r.resolvePromise(ready, fonts)
	_ = fonts.DefineAccessorProperty("ready", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if r.fontFamilyLoader != nil {
			r.fontFamilyLoader(nil)
		}
		r.ResolveFontsReady()
		r.fontsMu.Lock()
		current := r.fontsReady
		r.fontsMu.Unlock()
		if current == nil {
			return ready.obj
		}
		return current.obj
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)

	_ = fonts.Set("add", func(call goja.FunctionCall) goja.Value {
		v := call.Argument(0)
		obj, _ := v.(*goja.Object)
		if obj == nil || r.fontFaceStates[obj] == nil {
			panic(r.vm.NewTypeError("Failed to execute 'add' on 'FontFaceSet': parameter 1 is not of type 'FontFace'."))
		}
		for _, f := range faces {
			if f.SameAs(v) {
				return fonts
			}
		}
		faces = append(faces, v)
		return fonts
	})
	_ = fonts.Set("delete", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return r.vm.ToValue(false)
		}
		v := call.Arguments[0]
		for i, f := range faces {
			if f.SameAs(v) {
				faces = append(faces[:i], faces[i+1:]...)
				return r.vm.ToValue(true)
			}
		}
		return r.vm.ToValue(false)
	})
	_ = fonts.Set("has", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return r.vm.ToValue(false)
		}
		v := call.Arguments[0]
		for _, f := range currentFaces() {
			if f.SameAs(v) {
				return r.vm.ToValue(true)
			}
		}
		return r.vm.ToValue(false)
	})
	_ = fonts.Set("clear", func(call goja.FunctionCall) goja.Value {
		faces = nil
		return goja.Undefined()
	})

	_ = fonts.DefineAccessorProperty("size", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(len(currentFaces()))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	valuesFn := func(goja.FunctionCall) goja.Value {
		allFaces := currentFaces()
		values := make([]interface{}, len(allFaces))
		for i, f := range allFaces {
			values[i] = f
		}
		arr := r.vm.NewArray(values...)
		method := arr.Get("values")
		fn, _ := goja.AssertFunction(method)
		out, _ := fn(arr)
		return out
	}
	valuesVal := r.vm.ToValue(valuesFn)
	_ = fonts.Set("values", valuesVal)
	_ = fonts.Set("keys", valuesVal)
	_ = fonts.DefineDataPropertySymbol(goja.SymIterator, valuesVal, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = fonts.Set("entries", func(goja.FunctionCall) goja.Value {
		pairs := make([]interface{}, 0, len(currentFaces()))
		for _, f := range currentFaces() {
			pairs = append(pairs, r.vm.NewArray(f, f))
		}
		arr := r.vm.NewArray(pairs...)
		method := arr.Get("values")
		fn, _ := goja.AssertFunction(method)
		out, _ := fn(arr)
		return out
	})
	_ = fonts.Set("forEach", func(call goja.FunctionCall) goja.Value {
		cb, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			panic(r.vm.NewTypeError("FontFaceSet.forEach: argument is not a function"))
		}
		thisArg := call.Argument(1)
		for _, f := range currentFaces() {
			_, _ = cb(thisArg, f, f, fonts)
		}
		return goja.Undefined()
	})
	r.setupFontFace()
	_ = doc.Set("fonts", fonts)
}

type fontFaceState struct {
	family      string
	source      string
	data        []byte
	descriptors map[string]string
	status      string
	loaded      *promiseObj
}

var fontFaceDescriptorDefaults = map[string]string{
	"style":             "normal",
	"weight":            "normal",
	"stretch":           "normal",
	"unicodeRange":      "U+0-10FFFF",
	"featureSettings":   "normal",
	"variationSettings": "normal",
	"display":           "auto",
	"ascentOverride":    "normal",
	"descentOverride":   "normal",
	"lineGapOverride":   "normal",
}

func validFontFaceSource(src string) bool {
	s := strings.TrimSpace(strings.ToLower(src))
	if strings.HasPrefix(s, "url(") && strings.HasSuffix(s, ")") {
		return strings.TrimSpace(src[4:len(src)-1]) != ""
	}
	if strings.HasPrefix(s, "local(") && strings.HasSuffix(s, ")") {
		return strings.TrimSpace(src[6:len(src)-1]) != ""
	}
	return false
}

var supportedFontFaceFormats = map[string]bool{
	"woff": true, "truetype": true, "opentype": true, "woff2": true,
	"woff-variations": true, "truetype-variations": true,
	"opentype-variations": true, "woff2-variations": true,
}

func fontFaceSourceFormatSupported(source string) bool {
	lower := strings.ToLower(source)
	for {
		at := strings.Index(lower, "format(")
		if at < 0 {
			return true
		}
		rest := source[at+len("format("):]
		end := strings.IndexByte(rest, ')')
		if end < 0 {
			return false
		}
		token := strings.ToLower(strings.TrimSpace(rest[:end]))
		token = strings.Trim(token, "\"'")
		token = strings.TrimSpace(token)
		if !supportedFontFaceFormats[token] {
			return false
		}
		source = rest[end+1:]
		lower = strings.ToLower(source)
	}
}

func (r *Runtime) BoundDocument() *dom.Document {
	if r == nil {
		return nil
	}
	return r.domDoc
}

func (r *Runtime) SetFontFamilyLoader(loader func(families []string) int) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.fontFamilyLoader = loader
	r.mu.Unlock()
}

func (r *Runtime) SetLoadedFontFamilies(provider func() []string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.loadedFontFamilies = provider
	r.mu.Unlock()
}

func (r *Runtime) SetPendingFontCount(provider func() int) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.pendingFontCount = provider
	r.mu.Unlock()
}

func isGenericFontFamilyName(name string) bool {
	switch name {
	case "serif", "sans-serif", "cursive", "fantasy", "monospace", "system-ui", "math", "ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded":
		return true
	}
	return strings.HasPrefix(name, "generic(")
}

func fontShorthandFamilies(spec string) []string {
	fields := strings.Fields(spec)
	for i := 0; i < len(fields); i++ {
		if hasFontSizeToken(fields[i]) {
			rest := strings.TrimSpace(strings.Join(fields[i+1:], " "))
			if rest == "" {
				return nil
			}
			var out []string
			for _, part := range strings.Split(rest, ",") {
				name := strings.TrimSpace(part)
				if name != "" {
					out = append(out, name)
				}
			}
			return out
		}
	}
	return nil
}

func (r *Runtime) SetFontFaceLoader(loader func(family, source string, data []byte, descriptors map[string]string) error) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.opts.FontFaceLoader = loader
	r.mu.Unlock()
}

func (r *Runtime) setupFontFace() {
	proto := r.vm.NewObject()
	if r.fontFaceStates == nil {
		r.fontFaceStates = make(map[*goja.Object]*fontFaceState)
	}
	ctorVal := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		familyArg := call.Argument(0)
		sourceArg := call.Argument(1)
		if goja.IsUndefined(familyArg) || goja.IsUndefined(sourceArg) {
			panic(r.vm.NewTypeError("Failed to construct 'FontFace': 2 arguments required."))
		}
		family := strings.TrimSpace(familyArg.String())
		if family == "" || strings.ContainsAny(family, ";{}") {
			panic(namedError(r, "SyntaxError", "Failed to construct 'FontFace': The family must be a valid CSS font family."))
		}
		st := &fontFaceState{family: family, descriptors: map[string]string{}, status: "unloaded"}
		for k, v := range fontFaceDescriptorDefaults {
			st.descriptors[k] = v
		}
		if d := call.Argument(2); d != nil && !goja.IsUndefined(d) && !goja.IsNull(d) {
			if o, ok := d.(*goja.Object); ok {
				for k := range fontFaceDescriptorDefaults {
					if v := o.Get(k); v != nil && !goja.IsUndefined(v) {
						st.descriptors[k] = v.String()
					}
				}
			}
		}
		if obj, ok := sourceArg.(*goja.Object); ok && !goja.IsNull(sourceArg) {
			if data, isBuf := r.bufferSourceBytes(sourceArg); isBuf {
				st.data = data
			} else if obj != nil {
				panic(r.vm.NewTypeError("Failed to construct 'FontFace': The source must be a string or a BufferSource."))
			}
		} else {
			st.source = sourceArg.String()
			if !validFontFaceSource(st.source) {
				st.status = "error"
			}
		}
		obj := r.vm.NewObject()
		_ = obj.SetPrototype(proto)
		st.loaded = r.newPromiseObj()
		if st.status == "error" {
			r.rejectPromise(st.loaded, namedError(r, "SyntaxError", "FontFace: The source is not a valid font source."))
		}
		r.fontFaceStates[obj] = st
		return obj
	})
	ctorObj := ctorVal.(*goja.Object)
	_ = ctorObj.DefineDataProperty("prototype", proto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	_ = proto.DefineDataProperty("constructor", ctorVal, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	r.defineInterfaceToStringTag("FontFace", proto)
	_ = r.vm.Set("FontFace", ctorVal)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("FontFace", ctorVal)
		}
	}
	state := func(this goja.Value) *fontFaceState {
		obj, _ := this.(*goja.Object)
		if obj == nil || r.fontFaceStates[obj] == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		return r.fontFaceStates[obj]
	}
	_ = proto.DefineAccessorProperty("family", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(state(call.This).family)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		st := state(call.This)
		st.family = call.Argument(0).String()
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	for _, name := range []string{"style", "weight", "stretch", "unicodeRange", "featureSettings", "variationSettings", "display", "ascentOverride", "descentOverride", "lineGapOverride"} {
		name := name
		_ = proto.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return r.vm.ToValue(state(call.This).descriptors[name])
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			st := state(call.This)
			text := call.Argument(0).String()
			switch name {
			case "weight":
				canonical, ok := css.FontWeightDescriptorValue(text)
				if !ok {
					panic(namedError(r, "SyntaxError", "FontFace.weight: invalid value"))
				}
				text = canonical
			case "stretch":
				canonical, ok := css.FontStretchValue(text, true, true)
				if !ok {
					panic(namedError(r, "SyntaxError", "FontFace.stretch: invalid value"))
				}
				text = canonical
			case "style":
				canonical, ok := css.FontStyleValue(text, true, true)
				if !ok {
					panic(namedError(r, "SyntaxError", "FontFace.style: invalid value"))
				}
				text = canonical
			}
			st.descriptors[name] = text
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	_ = proto.DefineAccessorProperty("status", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(state(call.This).status)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = proto.DefineAccessorProperty("loaded", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return state(call.This).loaded.obj
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = proto.DefineDataProperty("load", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		obj, _ := call.This.(*goja.Object)
		st := state(call.This)
		if st.status == "loaded" || st.status == "error" || st.status == "loading" {
			return st.loaded.obj
		}
		if !fontFaceSourceFormatSupported(st.source) {
			st.status = "error"
			r.rejectPromise(st.loaded, r.domError("SyntaxError", "FontFace.load: unsupported font format."))
			return st.loaded.obj
		}
		r.mu.Lock()
		loader := r.opts.FontFaceLoader
		r.mu.Unlock()
		if loader == nil {
			st.status = "error"
			r.rejectPromise(st.loaded, r.domError("NetworkError", "FontFace.load: font loading is unavailable."))
			return st.loaded.obj
		}
		st.status = "loading"
		if err := loader(st.family, st.source, st.data, st.descriptors); err != nil {
			st.status = "error"
			r.rejectPromise(st.loaded, r.domError("NetworkError", err.Error()))
			return st.loaded.obj
		}
		st.status = "loaded"
		r.resolvePromise(st.loaded, obj)
		return st.loaded.obj
	}), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) DeferFontsReady() {
	if r == nil {
		return
	}
	ready := r.newPromiseObj()
	r.fontsMu.Lock()
	r.fontsReady = ready
	r.fontsReadyResolved = false
	fonts := r.fontsFaceSet
	r.fontsMu.Unlock()
	if fonts != nil {
		_ = fonts.Set("status", "loading")
	}
}

func (r *Runtime) ResolveFontsReady() {
	if r == nil {
		return
	}
	if r.pendingFontCount != nil && r.pendingFontCount() > 0 {
		return
	}
	r.fontsMu.Lock()
	if r.fontsReadyResolved {
		r.fontsMu.Unlock()
		return
	}
	r.fontsReadyResolved = true
	ready := r.fontsReady
	fonts := r.fontsFaceSet
	r.fontsMu.Unlock()
	if fonts != nil {
		_ = fonts.Set("status", "loaded")
	}
	if ready != nil {
		r.resolvePromise(ready, fonts)
	}
}

func fontShorthandFamily(spec string) string {
	fields := strings.Fields(spec)
	for i := 0; i < len(fields); i++ {
		if hasFontSizeToken(fields[i]) {
			return strings.Trim(strings.Join(fields[i+1:], " "), "\"'")
		}
	}
	return ""
}

func (r *Runtime) fontFacesForFamily(family string) []*goja.Object {
	if r == nil || r.domDoc == nil {
		return nil
	}
	all := strings.TrimSpace(family) == ""
	family = strings.ToLower(strings.Trim(strings.TrimSpace(family), "\"'"))
	var faces []*goja.Object
	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Element() && c.Data == "style" {
				sheet := css.Parse(c.TextContent())
				for _, rule := range sheet.FontFaces {
					decls := map[string]string{}
					for _, d := range rule.Declarations {
						decls[strings.ToLower(d.Property)] = strings.TrimSpace(d.Value)
					}
					name := strings.ToLower(strings.Trim(strings.TrimSpace(decls["font-family"]), "\"'"))
					if !all && name != family {
						continue
					}
					face := r.vm.NewObject()
					_ = face.Set("family", strings.Trim(strings.TrimSpace(decls["font-family"]), "\"'"))
					_ = face.Set("style", serializeFontFaceStyle(decls["font-style"]))
					_ = face.Set("weight", serializeFontFaceWeight(decls["font-weight"]))
					_ = face.Set("stretch", serializeFontFaceStretch(decls["font-stretch"]))
					_ = face.Set("status", "loaded")
					_ = face.Set("load", func(call goja.FunctionCall) goja.Value {
						p := r.newPromiseObj()
						r.resolvePromise(p, face)
						return p.obj
					})
					faces = append(faces, face)
				}
			}
			walk(c)
		}
	}
	walk(&r.domDoc.Node)
	return faces
}

func serializeFontFaceStyle(value string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 0 || fields[0] == "normal" {
		return "normal"
	}
	if fields[0] == "oblique" {
		clean := []string{"oblique"}
		for _, f := range fields[1:] {
			if strings.HasSuffix(f, "deg") {
				clean = append(clean, f)
			}
		}
		if len(clean) == 2 && clean[1] == "0deg" {
			return "normal"
		}
		return strings.Join(clean, " ")
	}
	if fields[0] == "italic" {
		return "italic"
	}
	return "normal"
}

func serializeFontFaceWeight(value string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 0 {
		return "normal"
	}
	for _, f := range fields {
		if f != "normal" && f != "bold" && f != "bolder" && f != "lighter" {
			if _, err := strconv.Atoi(f); err != nil {
				return "normal"
			}
		}
	}
	return strings.Join(fields, " ")
}

func serializeFontFaceStretch(value string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 0 {
		return "normal"
	}
	return strings.Join(fields, " ")
}
func namedError(r *Runtime, name, message string) goja.Value {
	return r.domError(name, message)
}

func isStringValue(v goja.Value) bool {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return false
	}
	_, ok := v.Export().(string)
	return ok
}

func hasFontSizeToken(spec string) bool {
	for i := 0; i < len(spec); i++ {
		if spec[i] < '0' || spec[i] > '9' {
			continue
		}
		j := i
		for j < len(spec) && spec[j] >= '0' && spec[j] <= '9' {
			j++
		}
		if j < len(spec) && spec[j] == '.' {
			k := j + 1
			for k < len(spec) && spec[k] >= '0' && spec[k] <= '9' {
				k++
			}
			if k > j+1 {
				j = k
			}
		}
		k := j
		for k < len(spec) && ((spec[k] >= 'a' && spec[k] <= 'z') || (spec[k] >= 'A' && spec[k] <= 'Z') || spec[k] == '%') {
			k++
		}
		if k > j {
			return true
		}
		i = j
	}
	return false
}
