package js

import (
	"errors"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
)

func (r *Runtime) installImageInterface(p *goja.Object) {
	_ = p.DefineAccessorProperty("src", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.HasAttribute("src") {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(r.resolveURLString(node.GetAttribute("src")))
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return goja.Undefined()
		}
		raw := call.Argument(0).String()
		r.setReflectedAttribute(node, "src", raw, true)
		r.startImageLoad(node, raw)
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	_ = p.DefineAccessorProperty("currentSrc", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue("")
		}
		if st := r.imageStates[node]; st != nil {
			switch st.status {
			case imageLoading:
				return r.vm.ToValue("")
			case imageLoaded, imageFailed:
				return r.vm.ToValue(st.currentSrc)
			}
		}
		if node.HasAttribute("src") {
			return r.vm.ToValue(r.resolveURLString(node.GetAttribute("src")))
		}
		return r.vm.ToValue("")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)

	for _, dim := range []string{"width", "height"} {
		dim := dim
		_ = p.DefineAccessorProperty(dim, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return r.vm.ToValue(0)
			}
			if node.HasAttribute(dim) {
				if v, ok := parseHTMLUnsigned(node.GetAttribute(dim)); ok {
					return r.vm.ToValue(v)
				}
				return r.vm.ToValue(0)
			}
			if st := r.imageStates[node]; st != nil && st.status == imageLoaded {
				if dim == "width" {
					return r.vm.ToValue(st.naturalW)
				}
				return r.vm.ToValue(st.naturalH)
			}
			return r.vm.ToValue(0)
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Undefined()
			}
			v := call.Argument(0).ToInteger()
			if v < 0 {
				v = 0
			}
			r.setReflectedAttribute(node, dim, strconv.FormatInt(v, 10), true)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}

	for _, dim := range []string{"naturalWidth", "naturalHeight"} {
		dim := dim
		_ = p.DefineAccessorProperty(dim, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return r.vm.ToValue(0)
			}
			st := r.imageStates[node]
			if st == nil || st.status != imageLoaded {
				return r.vm.ToValue(0)
			}
			if dim == "naturalWidth" {
				return r.vm.ToValue(st.naturalW)
			}
			return r.vm.ToValue(st.naturalH)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}

	_ = p.DefineAccessorProperty("complete", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(true)
		}
		st := r.imageStates[node]
		return r.vm.ToValue(st == nil || st.status != imageLoading)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)

	r.installEnumReflection(p, "loading", "loading", "auto", []string{"eager", "lazy"})
	r.installEnumReflection(p, "decoding", "decoding", "auto", []string{"sync", "async", "auto"})
	for _, prop := range []string{"alt", "srcset", "sizes", "name", "useMap", "border"} {
		r.installStringReflection(p, prop, strings.ToLower(prop))
	}
	r.installUnsignedReflection(p, "hspace", "hspace", 0, nil)
	r.installUnsignedReflection(p, "vspace", "vspace", 0, nil)
	r.installBoolReflection(p, "isMap", "ismap")
	r.installURLReflection(p, "longDesc", "longdesc")
	r.installReferrerPolicyReflection(p)

	for _, prop := range []string{"x", "y"} {
		_ = p.DefineAccessorProperty(prop, r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			return r.vm.ToValue(0)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}

	r.installCrossOriginReflection(p)

	_ = p.Set("decode", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			p := r.newPromiseObj()
			r.rejectPromise(p, r.encodingError("The image element is not usable."))
			return p.obj
		}
		st := r.imageStates[node]
		if st != nil {
			switch st.status {
			case imageLoaded:
				p := r.newPromiseObj()
				r.resolvePromise(p, goja.Undefined())
				return p.obj
			case imageLoading:
				p := r.newPromiseObj()
				st.waiters = append(st.waiters, p)
				return p.obj
			}
		}
		p := r.newPromiseObj()
		r.rejectPromise(p, r.encodingError("The image cannot be decoded."))
		return p.obj
	})

	r.installEventHandler(p, "load")
	r.installEventHandler(p, "error")
}

func (r *Runtime) installReferrerPolicyReflection(p *goja.Object) {
	r.installEnumReflection(p, "referrerPolicy", "referrerpolicy", "", []string{
		"no-referrer", "no-referrer-when-downgrade", "origin",
		"origin-when-cross-origin", "same-origin", "strict-origin",
		"strict-origin-when-cross-origin", "unsafe-url",
	})
}

func (r *Runtime) installImageConstructor() {
	imgProto := r.protoForTag("img")
	_ = r.vm.Set("__imgProto__", imgProto)
	v, err := r.vm.RunString(`(function(proto) {
		function Image() {
			var el = document.__createImage__();
			if (arguments.length > 0) el.width = arguments[0];
			if (arguments.length > 1) el.height = arguments[1];
			return el;
		}
		Object.defineProperty(Image, 'prototype', { value: proto, writable: false, enumerable: false, configurable: false });
		return Image;
	})(__imgProto__)`)
	_ = r.vm.Set("__imgProto__", nil)
	if err == nil && v != nil {
		_ = r.vm.Set("Image", v)
	}
}

func (r *Runtime) installAudioConstructor() {
	audioProto := r.protoForTag("audio")
	_ = r.vm.Set("__audioProto__", audioProto)
	v, err := r.vm.RunString(`(function(proto) {
		function Audio(src) {
			if (!(this instanceof Audio)) throw new TypeError("Failed to construct 'Audio': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
			var el = document.__createAudio__();
			if (arguments.length > 0) el.src = src;
			return el;
		}
		Object.defineProperty(Audio, 'prototype', { value: proto, writable: false, enumerable: false, configurable: false });
		return Audio;
	})(__audioProto__)`)
	_ = r.vm.Set("__audioProto__", nil)
	if err == nil && v != nil {
		_ = r.vm.Set("Audio", v)
		if win := r.vm.Get("window"); win != nil {
			if winObj, ok := win.(*goja.Object); ok {
				_ = winObj.Set("Audio", v)
			}
		}
	}
}

func (r *Runtime) imageState(node *dom.Node) *imageLoadState {
	st := r.imageStates[node]
	if st == nil {
		st = &imageLoadState{status: imageIdle}
		r.imageStates[node] = st
	}
	return st
}

func (r *Runtime) startImageLoad(node *dom.Node, raw string) {
	st := r.imageState(node)
	st.gen++
	gen := st.gen
	st.status = imageLoading
	st.src = raw
	st.currentSrc = ""
	st.naturalW, st.naturalH = 0, 0

	if raw == "" {
		r.queueImageResult(node, st, gen, LoadedImage{Src: "", Err: errImageEmpty})
		return
	}
	abs, _, ok := r.resolveURL(raw)
	if !ok {
		r.queueImageResult(node, st, gen, LoadedImage{Src: raw, Err: errImageUnparseable})
		return
	}
	r.mu.Lock()
	loader := r.opts.ImageLoader
	r.mu.Unlock()
	if loader == nil {
		r.queueImageResult(node, st, gen, LoadedImage{Src: abs, Err: errImageNoLoader})
		return
	}
	loader.LoadScriptImage(abs, func(res LoadedImage) {
		r.queueMicrotask(func() error {
			if st.gen != gen {
				return nil
			}
			r.applyImageResult(node, st, res)
			return nil
		})
	})
}

func (r *Runtime) selectedImageURL(node *dom.Node) string {
	if node == nil || node.Data != "img" {
		return ""
	}
	if parent := node.Parent; parent != nil && parent.Element() && parent.Data == "picture" {
		for c := parent.FirstChild; c != nil && c != node; c = c.NextSibling {
			if !c.Element() || c.Data != "source" || !c.HasAttribute("srcset") {
				continue
			}
			if typ := strings.TrimSpace(c.GetAttribute("type")); typ != "" && !supportedImageMIMEType(typ) {
				continue
			}
			if media := strings.TrimSpace(c.GetAttribute("media")); media != "" && !css.MatchMedia(media, r.viewportWidth) {
				continue
			}
			if url := pickSrcsetCandidate(c.GetAttribute("srcset"), float32(r.devicePixelRatioValue())); url != "" {
				return url
			}
		}
	}
	if srcset := node.GetAttribute("srcset"); strings.TrimSpace(srcset) != "" {
		if url := pickSrcsetCandidate(srcset, float32(r.devicePixelRatioValue())); url != "" {
			return url
		}
	}
	return node.GetAttribute("src")
}

func supportedImageMIMEType(typ string) bool {
	typ = strings.ToLower(strings.TrimSpace(typ))
	if i := strings.IndexByte(typ, ';'); i >= 0 {
		typ = strings.TrimSpace(typ[:i])
	}
	switch typ {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp", "image/svg+xml", "image/bmp":
		return true
	}
	return false
}

type srcsetCandidate struct {
	url     string
	density float64
	hasDesc bool
	isWidth bool
}

func pickSrcsetCandidate(srcset string, dpr float32) string {
	var candidates []srcsetCandidate
	i, n := 0, len(srcset)
	for i < n {
		for i < n && (srcset[i] == ' ' || srcset[i] == '\t' || srcset[i] == '\n' || srcset[i] == '\r' || srcset[i] == '\f' || srcset[i] == ',') {
			i++
		}
		if i >= n {
			break
		}
		start := i
		for i < n && srcset[i] != ' ' && srcset[i] != '\t' && srcset[i] != '\n' && srcset[i] != '\r' && srcset[i] != '\f' {
			i++
		}
		url := srcset[start:i]
		cand := srcsetCandidate{url: url, density: 1}
		for i < n && srcset[i] != ',' {
			for i < n && (srcset[i] == ' ' || srcset[i] == '\t' || srcset[i] == '\n' || srcset[i] == '\r' || srcset[i] == '\f') {
				i++
			}
			if i >= n || srcset[i] == ',' {
				break
			}
			tokStart := i
			for i < n && srcset[i] != ' ' && srcset[i] != '\t' && srcset[i] != '\n' && srcset[i] != '\r' && srcset[i] != '\f' && srcset[i] != ',' {
				i++
			}
			tok := srcset[tokStart:i]
			cand.hasDesc = true
			if strings.HasSuffix(tok, "x") {
				if v, err := strconv.ParseFloat(strings.TrimSuffix(tok, "x"), 64); err == nil && v > 0 {
					cand.density = v
				}
			} else if strings.HasSuffix(tok, "w") {
				cand.isWidth = true
			}
		}
		if url != "" {
			candidates = append(candidates, cand)
		}
		for i < n && srcset[i] != ',' {
			i++
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	best := candidates[0]
	for _, cand := range candidates[1:] {
		if cand.isWidth || best.isWidth {
			continue
		}
		if float64(dpr) >= best.density && cand.density >= float64(dpr) && cand.density < best.density {
			best = cand
		} else if best.density < float64(dpr) && cand.density > best.density {
			best = cand
		}
	}
	return best.url
}

func (r *Runtime) refreshImageLoad(node *dom.Node) {
	if node == nil || node.Data != "img" || !node.IsConnected() {
		return
	}
	selected := r.selectedImageURL(node)
	if selected == "" {
		return
	}
	if st := r.imageStates[node]; st != nil && st.status != imageIdle && st.src == selected {
		return
	}
	r.startImageLoad(node, selected)
}

func (r *Runtime) refreshPictureImages(picture *dom.Node) {
	if picture == nil || picture.Data != "picture" {
		return
	}
	for c := picture.FirstChild; c != nil; c = c.NextSibling {
		if c.Element() && c.Data == "img" {
			r.refreshImageLoad(c)
		}
	}
}

func (r *Runtime) refreshImagesAfterMove(moved, oldParent, newParent *dom.Node) {
	if moved == nil {
		return
	}
	if moved.Element() && moved.Data == "img" {
		r.refreshImageLoad(moved)
	}
	r.refreshPictureImages(oldParent)
	r.refreshPictureImages(newParent)
}

var (
	errImageEmpty       = errors.New("js: empty image source")
	errImageUnparseable = errors.New("js: image source is not a valid URL")
	errImageNoLoader    = errors.New("js: no image loader is installed")
)

func (r *Runtime) queueImageResult(node *dom.Node, st *imageLoadState, gen int, res LoadedImage) {
	r.queueMicrotask(func() error {
		if st.gen != gen {
			return nil
		}
		r.applyImageResult(node, st, res)
		return nil
	})
}

func (r *Runtime) applyImageResult(node *dom.Node, st *imageLoadState, res LoadedImage) {
	if res.Err != nil {
		st.status = imageFailed
		st.currentSrc = res.Src
		st.naturalW, st.naturalH = 0, 0
		reason := r.encodingError(res.Err.Error())
		for _, p := range st.waiters {
			r.rejectPromise(p, reason)
		}
		st.waiters = nil
		dom.DispatchEvent(node, dom.NewTrustedEvent("error", false, false))
		return
	}
	st.status = imageLoaded
	st.currentSrc = res.Src
	st.naturalW, st.naturalH = res.Width, res.Height
	for _, p := range st.waiters {
		r.resolvePromise(p, goja.Undefined())
	}
	st.waiters = nil
	r.mu.Lock()
	sink := r.opts.ImagePixelSink
	r.mu.Unlock()
	if sink != nil {
		sink(node, st.src, res)
	}
	dom.DispatchEvent(node, dom.NewTrustedEvent("load", false, false))
}

type ImageLoader interface {
	LoadScriptImage(src string, done func(LoadedImage))
}

type LoadedImage struct {
	Width, Height int
	Src           string
	Err           error
	Pixels        any
	NoRatio       bool
}

func normalizeDocumentCharsetLabel(label string) string {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "ibm866":
		return "IBM866"
	case "koi8-r":
		return "KOI8-R"
	case "koi8-u":
		return "KOI8-U"
	case "euc-jp":
		return "EUC-JP"
	case "iso-2022-jp":
		return "ISO-2022-JP"
	case "shift_jis":
		return "Shift_JIS"
	case "euc-kr":
		return "EUC-KR"
	case "gbk":
		return "GBK"
	case "big5":
		return "Big5"
	case "utf-8", "utf8", "unicode-1-1-utf-8", "utf-16", "utf-16be", "utf-16le":
		return "UTF-8"
	case "x-user-defined":
		return "windows-1252"
	default:
		return label
	}
}

func (r *Runtime) SetImageLoader(l ImageLoader) {
	r.mu.Lock()
	r.opts.ImageLoader = l
	r.mu.Unlock()
}

func (r *Runtime) SetImagePixelSink(sink func(node *dom.Node, rawSrc string, pixels any)) {
	r.mu.Lock()
	r.opts.ImagePixelSink = sink
	r.mu.Unlock()
}

type imageStatus uint8

const (
	imageIdle imageStatus = iota
	imageLoading
	imageLoaded
	imageFailed
)

type imageLoadState struct {
	gen        int
	status     imageStatus
	src        string
	currentSrc string
	naturalW   int
	naturalH   int
	waiters    []*promiseObj
}
