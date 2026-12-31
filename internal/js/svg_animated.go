package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type svgAnimCacheKey struct {
	node *dom.Node
	prop string
}

type svgNumSource struct {
	get func() float64
	set func(float64)
}

func (r *Runtime) svgStoredAttrName(node *dom.Node, name string) (string, bool) {
	for _, a := range node.Attr {
		if a.NamespaceURI == "" && strings.EqualFold(a.Name, name) {
			return a.Name, true
		}
	}
	return name, false
}

func (r *Runtime) svgGetAttr(node *dom.Node, name string) (string, bool) {
	if node == nil {
		return "", false
	}
	if v, ok := node.NullAttribute(name); ok {
		return v, true
	}
	actual, found := r.svgStoredAttrName(node, name)
	if !found {
		return "", false
	}
	return node.NullAttribute(actual)
}

func (r *Runtime) svgSetAttr(node *dom.Node, name, value string) {
	if node == nil {
		return
	}
	actual, _ := r.svgStoredAttrName(node, name)
	r.setReflectedAttribute(node, actual, value, true)
}

func (r *Runtime) svgRemoveAttr(node *dom.Node, name string) {
	if node == nil {
		return
	}
	actual, _ := r.svgStoredAttrName(node, name)
	r.setReflectedAttribute(node, actual, "", false)
}

var svgIfaceParents = map[string]string{
	"SVGAngle":                             "",
	"SVGAnimatedAngle":                     "",
	"SVGAnimatedBoolean":                   "",
	"SVGAnimatedEnumeration":               "",
	"SVGAnimatedInteger":                   "",
	"SVGAnimatedLength":                    "",
	"SVGAnimatedLengthList":                "",
	"SVGAnimatedNumber":                    "",
	"SVGAnimatedNumberList":                "",
	"SVGAnimatedPathData":                  "",
	"SVGAnimatedPoints":                    "",
	"SVGAnimatedPreserveAspectRatio":       "",
	"SVGAnimatedRect":                      "",
	"SVGAnimatedString":                    "",
	"SVGAnimatedTransformList":             "",
	"SVGLength":                            "",
	"SVGLengthList":                        "",
	"SVGMarkerInstance":                    "",
	"SVGMarkerList":                        "",
	"SVGMatrix":                            "",
	"SVGNumber":                            "",
	"SVGNumberList":                        "",
	"SVGPoint":                             "",
	"SVGPointList":                         "",
	"SVGPreserveAspectRatio":               "",
	"SVGRect":                              "",
	"SVGStringList":                        "",
	"SVGTransform":                         "",
	"SVGTransformList":                     "",
	"SVGUnitTypes":                         "",
	"SVGElement":                           "Element",
	"SVGGraphicsElement":                   "SVGElement",
	"SVGGeometryElement":                   "SVGGraphicsElement",
	"SVGTextContentElement":                "SVGGraphicsElement",
	"SVGTextPositioningElement":            "SVGTextContentElement",
	"SVGAnimationElement":                  "SVGElement",
	"SVGGradientElement":                   "SVGElement",
	"SVGFilterPrimitiveStandardAttributes": "SVGElement",
	"SVGComponentTransferFunctionElement":  "SVGElement",
	"SVGCSSRule":                           "CSSRule",
	"SVGColorProfileRule":                  "SVGCSSRule",
	"TimeEvent":                            "Event",
	"SVGEvent":                             "Event",
	"SVGAElement":                          "SVGGraphicsElement",
	"SVGAnimateColorElement":               "SVGAnimationElement",
	"SVGAnimateElement":                    "SVGAnimationElement",
	"SVGAnimateMotionElement":              "SVGAnimationElement",
	"SVGAnimateTransformElement":           "SVGAnimationElement",
	"SVGCircleElement":                     "SVGGeometryElement",
	"SVGClipPathElement":                   "SVGElement",
	"SVGColorProfileElement":               "SVGElement",
	"SVGCursorElement":                     "SVGElement",
	"SVGDefsElement":                       "SVGGraphicsElement",
	"SVGDescElement":                       "SVGElement",
	"SVGEllipseElement":                    "SVGGeometryElement",
	"SVGFEBlendElement":                    "SVGElement",
	"SVGFEColorMatrixElement":              "SVGElement",
	"SVGFEComponentTransferElement":        "SVGElement",
	"SVGFECompositeElement":                "SVGElement",
	"SVGFEConvolveMatrixElement":           "SVGElement",
	"SVGFEDiffuseLightingElement":          "SVGElement",
	"SVGFEDistantLightElement":             "SVGElement",
	"SVGFEDisplacementMapElement":          "SVGElement",
	"SVGFEFloodElement":                    "SVGElement",
	"SVGFEFuncAElement":                    "SVGComponentTransferFunctionElement",
	"SVGFEFuncBElement":                    "SVGComponentTransferFunctionElement",
	"SVGFEFuncGElement":                    "SVGComponentTransferFunctionElement",
	"SVGFEFuncRElement":                    "SVGComponentTransferFunctionElement",
	"SVGFEGaussianBlurElement":             "SVGElement",
	"SVGFEImageElement":                    "SVGElement",
	"SVGFEMergeElement":                    "SVGElement",
	"SVGFEMergeNodeElement":                "SVGElement",
	"SVGFEMorphologyElement":               "SVGElement",
	"SVGFEOffsetElement":                   "SVGElement",
	"SVGFEPointLightElement":               "SVGElement",
	"SVGFESpecularLightingElement":         "SVGElement",
	"SVGFESpotLightElement":                "SVGElement",
	"SVGFETileElement":                     "SVGElement",
	"SVGFETurbulenceElement":               "SVGElement",
	"SVGFilterElement":                     "SVGElement",
	"SVGForeignObjectElement":              "SVGGraphicsElement",
	"SVGGElement":                          "SVGGraphicsElement",
	"SVGImageElement":                      "SVGGraphicsElement",
	"SVGLineElement":                       "SVGGeometryElement",
	"SVGLinearGradientElement":             "SVGGradientElement",
	"SVGMarkerElement":                     "SVGElement",
	"SVGMaskElement":                       "SVGElement",
	"SVGMeshGradientElement":               "SVGGradientElement",
	"SVGMeshPatchElement":                  "SVGElement",
	"SVGMeshRowElement":                    "SVGElement",
	"SVGPathElement":                       "SVGGeometryElement",
	"SVGPatternElement":                    "SVGElement",
	"SVGPolygonElement":                    "SVGGeometryElement",
	"SVGPolylineElement":                   "SVGGeometryElement",
	"SVGRadialGradientElement":             "SVGGradientElement",
	"SVGRectElement":                       "SVGGeometryElement",
	"SVGSVGElement":                        "SVGGraphicsElement",
	"SVGScriptElement":                     "SVGElement",
	"SVGSetElement":                        "SVGAnimationElement",
	"SVGStopElement":                       "SVGElement",
	"SVGStyleElement":                      "SVGElement",
	"SVGSwitchElement":                     "SVGGraphicsElement",
	"SVGSymbolElement":                     "SVGGraphicsElement",
	"SVGTextElement":                       "SVGTextPositioningElement",
	"SVGTextPathElement":                   "SVGTextContentElement",
	"SVGTSpanElement":                      "SVGTextPositioningElement",
	"SVGTitleElement":                      "SVGElement",
	"SVGUseElement":                        "SVGGraphicsElement",
	"SVGViewElement":                       "SVGElement",
}

var svgIfaceConstants = map[string]map[string]int64{
	"SVGLength": {
		"SVG_LENGTHTYPE_UNKNOWN": 0, "SVG_LENGTHTYPE_NUMBER": 1, "SVG_LENGTHTYPE_PERCENTAGE": 2,
		"SVG_LENGTHTYPE_EMS": 3, "SVG_LENGTHTYPE_EXS": 4, "SVG_LENGTHTYPE_PX": 5,
		"SVG_LENGTHTYPE_CM": 6, "SVG_LENGTHTYPE_MM": 7, "SVG_LENGTHTYPE_IN": 8,
		"SVG_LENGTHTYPE_PT": 9, "SVG_LENGTHTYPE_PC": 10,
	},
	"SVGAngle": {
		"SVG_ANGLETYPE_UNKNOWN": 0, "SVG_ANGLETYPE_UNSPECIFIED": 1, "SVG_ANGLETYPE_DEG": 2,
		"SVG_ANGLETYPE_RAD": 3, "SVG_ANGLETYPE_GRAD": 4,
	},
	"SVGPreserveAspectRatio": {
		"SVG_PRESERVEASPECTRATIO_UNKNOWN": 0, "SVG_PRESERVEASPECTRATIO_NONE": 1,
		"SVG_PRESERVEASPECTRATIO_XMINYMIN": 2, "SVG_PRESERVEASPECTRATIO_XMIDYMIN": 3,
		"SVG_PRESERVEASPECTRATIO_XMAXYMIN": 4, "SVG_PRESERVEASPECTRATIO_XMINYMID": 5,
		"SVG_PRESERVEASPECTRATIO_XMIDYMID": 6, "SVG_PRESERVEASPECTRATIO_XMAXYMID": 7,
		"SVG_PRESERVEASPECTRATIO_XMINYMAX": 8, "SVG_PRESERVEASPECTRATIO_XMIDYMAX": 9,
		"SVG_PRESERVEASPECTRATIO_XMAXYMAX": 10, "SVG_MEETORSLICE_UNKNOWN": 0,
		"SVG_MEETORSLICE_MEET": 1, "SVG_MEETORSLICE_SLICE": 2,
	},
	"SVGUnitTypes": {
		"SVG_UNIT_TYPE_UNKNOWN": 0, "SVG_UNIT_TYPE_USERSPACEONUSE": 1, "SVG_UNIT_TYPE_OBJECTBOUNDINGBOX": 2,
	},
	"SVGTransform": {
		"SVG_TRANSFORM_UNKNOWN": 0, "SVG_TRANSFORM_MATRIX": 1, "SVG_TRANSFORM_TRANSLATE": 2,
		"SVG_TRANSFORM_SCALE": 3, "SVG_TRANSFORM_ROTATE": 4, "SVG_TRANSFORM_SKEW_X": 5, "SVG_TRANSFORM_SKEW_Y": 6,
	},
	"SVGFEBlendElement": {
		"SVG_FEBLEND_MODE_UNKNOWN": 0, "SVG_FEBLEND_MODE_NORMAL": 1, "SVG_FEBLEND_MODE_MULTIPLY": 2,
		"SVG_FEBLEND_MODE_SCREEN": 3, "SVG_FEBLEND_MODE_DARKEN": 4, "SVG_FEBLEND_MODE_LIGHTEN": 5,
	},
	"SVGMarkerElement": {
		"SVG_MARKER_ORIENT_UNKNOWN": 0, "SVG_MARKER_ORIENT_ANGLE": 1, "SVG_MARKER_ORIENT_AUTO": 2,
		"SVG_MARKER_ORIENT_AUTO_START_REVERSE": 3, "SVG_MARKERUNITS_UNKNOWN": 0,
		"SVG_MARKERUNITS_STROKEWIDTH": 1, "SVG_MARKERUNITS_USERSPACEONUSE": 2,
	},
	"SVGTextContentElement": {
		"SVG_LENGTHADJUST_UNKNOWN": 0, "SVG_LENGTHADJUST_SPACING": 1, "SVG_LENGTHADJUST_SPACINGANDGLYPHS": 2,
		"LENGTHADJUST_UNKNOWN": 0, "LENGTHADJUST_SPACING": 1, "LENGTHADJUST_SPACINGANDGLYPHS": 2,
	},
	"SVGTextPathElement": {
		"SVG_TEXTPATH_METHOD_UNKNOWN": 0, "SVG_TEXTPATH_METHOD_ALIGN": 1, "SVG_TEXTPATH_METHOD_STRETCH": 2,
		"SVG_TEXTPATH_SPACING_UNKNOWN": 0, "SVG_TEXTPATH_SPACING_AUTO": 1, "SVG_TEXTPATH_SPACING_EXACT": 2,
	},
	"SVGGradientElement": {
		"SVG_SPREADMETHOD_UNKNOWN": 0, "SVG_SPREADMETHOD_PAD": 1, "SVG_SPREADMETHOD_REFLECT": 2, "SVG_SPREADMETHOD_REPEAT": 3,
	},
	"SVGFEColorMatrixElement": {
		"SVG_FECOLORMATRIX_TYPE_UNKNOWN": 0, "SVG_FECOLORMATRIX_TYPE_MATRIX": 1,
		"SVG_FECOLORMATRIX_TYPE_SATURATE": 2, "SVG_FECOLORMATRIX_TYPE_HUEROTATE": 3,
		"SVG_FECOLORMATRIX_TYPE_LUMINANCETOALPHA": 4,
	},
	"SVGComponentTransferFunctionElement": {
		"SVG_TRANSFER_TYPE_UNKNOWN": 0, "SVG_TRANSFER_TYPE_IDENTITY": 1, "SVG_TRANSFER_TYPE_TABLE": 2,
		"SVG_TRANSFER_TYPE_DISCRETE": 3, "SVG_TRANSFER_TYPE_LINEAR": 4, "SVG_TRANSFER_TYPE_GAMMA": 5,
		"SVG_FECOMPONENTTRANSFER_TYPE_UNKNOWN": 0, "SVG_FECOMPONENTTRANSFER_TYPE_IDENTITY": 1,
		"SVG_FECOMPONENTTRANSFER_TYPE_TABLE": 2, "SVG_FECOMPONENTTRANSFER_TYPE_DISCRETE": 3,
		"SVG_FECOMPONENTTRANSFER_TYPE_LINEAR": 4, "SVG_FECOMPONENTTRANSFER_TYPE_GAMMA": 5,
	},
	"SVGFECompositeElement": {
		"SVG_FECOMPOSITE_OPERATOR_UNKNOWN": 0, "SVG_FECOMPOSITE_OPERATOR_OVER": 1,
		"SVG_FECOMPOSITE_OPERATOR_IN": 2, "SVG_FECOMPOSITE_OPERATOR_OUT": 3,
		"SVG_FECOMPOSITE_OPERATOR_ATOP": 4, "SVG_FECOMPOSITE_OPERATOR_XOR": 5,
		"SVG_FECOMPOSITE_OPERATOR_ARITHMETIC": 6,
	},
	"SVGFEConvolveMatrixElement": {
		"SVG_EDGEMODE_UNKNOWN": 0, "SVG_EDGEMODE_DUPLICATE": 1, "SVG_EDGEMODE_WRAP": 2, "SVG_EDGEMODE_NONE": 3,
	},
	"SVGFEDisplacementMapElement": {
		"SVG_CHANNEL_UNKNOWN": 0, "SVG_CHANNEL_A": 1, "SVG_CHANNEL_R": 2, "SVG_CHANNEL_G": 3, "SVG_CHANNEL_B": 4,
	},
	"SVGFEMorphologyElement": {
		"SVG_MORPHOLOGY_OPERATOR_UNKNOWN": 0, "SVG_MORPHOLOGY_OPERATOR_ERODE": 1, "SVG_MORPHOLOGY_OPERATOR_DILATE": 2,
	},
	"SVGFETurbulenceElement": {
		"SVG_TURBULENCE_TYPE_UNKNOWN": 0, "SVG_TURBULENCE_TYPE_FRACTALNOISE": 1, "SVG_TURBULENCE_TYPE_TURBULENCE": 2,
		"SVG_STITCHTILES_UNKNOWN": 0, "SVG_STITCHTILES_STITCH": 1, "SVG_STITCHTILES_NOSTITCH": 2,
		"SVG_STITCHTYPE_UNKNOWN": 0, "SVG_STITCHTYPE_STITCH": 1, "SVG_STITCHTYPE_NOSTITCH": 2,
	},
}

var svgTagInterfaces = map[string]string{
	"a": "SVGAElement", "animate": "SVGAnimateElement", "animatecolor": "SVGAnimateColorElement",
	"animatemotion": "SVGAnimateMotionElement", "animatetransform": "SVGAnimateTransformElement",
	"set": "SVGSetElement", "mpath": "SVGMPathElement", "circle": "SVGCircleElement",
	"clippath": "SVGClipPathElement", "color-profile": "SVGColorProfileElement", "cursor": "SVGCursorElement",
	"defs": "SVGDefsElement", "desc": "SVGDescElement", "ellipse": "SVGEllipseElement",
	"feblend": "SVGFEBlendElement", "fecolormatrix": "SVGFEColorMatrixElement",
	"fecomponenttransfer": "SVGFEComponentTransferElement", "fecomposite": "SVGFECompositeElement",
	"feconvolvematrix": "SVGFEConvolveMatrixElement", "fediffuselighting": "SVGFEDiffuseLightingElement",
	"fedistantlight": "SVGFEDistantLightElement", "fedisplacementmap": "SVGFEDisplacementMapElement",
	"fedropshadow": "SVGFEDropShadowElement", "feflood": "SVGFEFloodElement", "fefunca": "SVGFEFuncAElement", "fefuncb": "SVGFEFuncBElement",
	"fefuncg": "SVGFEFuncGElement", "fefuncr": "SVGFEFuncRElement", "fegaussianblur": "SVGFEGaussianBlurElement",
	"feimage": "SVGFEImageElement", "femerge": "SVGFEMergeElement", "femergenode": "SVGFEMergeNodeElement",
	"femorphology": "SVGFEMorphologyElement", "feoffset": "SVGFEOffsetElement",
	"fepointlight": "SVGFEPointLightElement", "fespecularlighting": "SVGFESpecularLightingElement",
	"fespotlight": "SVGFESpotLightElement", "fetile": "SVGFETileElement", "feturbulence": "SVGFETurbulenceElement",
	"filter": "SVGFilterElement", "foreignobject": "SVGForeignObjectElement", "g": "SVGGElement",
	"image": "SVGImageElement", "line": "SVGLineElement", "lineargradient": "SVGLinearGradientElement",
	"marker": "SVGMarkerElement", "mask": "SVGMaskElement", "metadata": "SVGMetadataElement",
	"meshgradient": "SVGMeshGradientElement", "meshpatch": "SVGMeshPatchElement", "meshrow": "SVGMeshRowElement",
	"path": "SVGPathElement", "pattern": "SVGPatternElement", "polygon": "SVGPolygonElement",
	"polyline": "SVGPolylineElement", "radialgradient": "SVGRadialGradientElement", "rect": "SVGRectElement",
	"script": "SVGScriptElement", "stop": "SVGStopElement", "style": "SVGStyleElement", "svg": "SVGSVGElement",
	"switch": "SVGSwitchElement", "symbol": "SVGSymbolElement", "text": "SVGTextElement",
	"textpath": "SVGTextPathElement", "title": "SVGTitleElement", "tspan": "SVGTSpanElement",
	"use": "SVGUseElement", "view": "SVGViewElement",
}

func (r *Runtime) defineSVGInterface(name string, proto *goja.Object) *goja.Object {
	r.defineInterfaceToStringTag(name, proto)
	if c, ok := r.ifaceCtors[name]; ok && c != nil {
		return proto
	}
	ctorVal := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		panic(r.vm.NewTypeError("Illegal constructor"))
	})
	ctor, ok := ctorVal.(*goja.Object)
	if !ok {
		return proto
	}
	_ = r.vm.Set("__svgCtor__", ctor)
	_, _ = r.vm.RunString(`Object.defineProperty(__svgCtor__, "name", { value: ` + strconvQuote(name) + `, configurable: true })`)
	_ = r.vm.Set("__svgCtor__", nil)
	_ = ctor.Set("prototype", proto)
	_ = proto.Set("constructor", ctor)
	for cname, cval := range svgIfaceConstants[name] {
		_ = ctor.DefineDataProperty(cname, r.vm.ToValue(cval), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	if r.ifaceCtors == nil {
		r.ifaceCtors = make(map[string]*goja.Object)
	}
	r.ifaceCtors[name] = ctor
	_ = r.vm.Set(name, ctor)
	return proto
}

func strconvQuote(s string) string {
	return "\"" + s + "\""
}

func (r *Runtime) svgEnsureIface(name string) *goja.Object {
	if r.svgIfaceProtos != nil {
		if p := r.svgIfaceProtos[name]; p != nil {
			return p
		}
	} else {
		r.svgIfaceProtos = make(map[string]*goja.Object)
	}
	parentName := svgIfaceParents[name]
	var parent *goja.Object
	switch parentName {
	case "":
		parent = r.vm.GlobalObject().Get("Object").ToObject(r.vm).Get("prototype").ToObject(r.vm)
	case "Element":
		parent = r.elementProto
	case "CSSRule":
		if r.cssRuleProto == nil {
			r.cssRuleProto = r.vm.NewObject()
		}
		parent = r.cssRuleProto
	case "Event":
		parent = r.vm.GlobalObject().Get("Object").ToObject(r.vm).Get("prototype").ToObject(r.vm)
		if ev := r.vm.Get("Event"); ev != nil && !goja.IsUndefined(ev) {
			if ep, ok := ev.ToObject(r.vm).Get("prototype").(*goja.Object); ok && ep != nil {
				parent = ep
			}
		}
	default:
		parent = r.svgEnsureIface(parentName)
	}
	var proto *goja.Object
	if name == "SVGElement" {
		proto = r.svgElementProto
	} else {
		proto = r.vm.NewObject()
		_ = proto.SetPrototype(parent)
	}
	r.svgIfaceProtos[name] = proto
	if name == "SVGCSSRule" {
		r.svgCSSRuleProto = proto
	}
	r.defineSVGInterface(name, proto)
	return proto
}

func (r *Runtime) setupSVGInterfaces() {
	if r.svgIfaceProtos != nil && r.svgIfaceProtos["SVGElement"] != nil {
		return
	}
	for name := range svgIfaceParents {
		r.svgEnsureIface(name)
	}
	if p := r.svgIfaceProtos["SVGSVGElement"]; p != nil {
		r.installSVGFactoryMethods(p)
		r.installSVGAnimationMethods(p)
		intersectionList := func(call goja.FunctionCall) goja.Value {
			arg := call.Argument(0)
			valid := false
			if obj, ok := arg.(*goja.Object); ok {
				valid = true
				for _, field := range []string{"x", "y", "width", "height"} {
					fv := obj.Get(field)
					if fv == nil || goja.IsUndefined(fv) || goja.IsNull(fv) {
						valid = false
						break
					}
				}
			}
			if !valid {
				panic(r.vm.NewTypeError("Failed to execute 'getIntersectionList' on 'SVGSVGElement': parameter 1 is not of type 'SVGRect'."))
			}
			return r.vm.NewArray()
		}
		check := func(call goja.FunctionCall) goja.Value {
			for i := 0; i < 2; i++ {
				arg := call.Argument(i)
				if arg == nil || goja.IsUndefined(arg) || goja.IsNull(arg) {
					panic(r.vm.NewTypeError("Failed to execute 'checkIntersection' on 'SVGSVGElement': 2 arguments required."))
				}
			}
			return r.vm.ToValue(false)
		}
		_ = p.Set("checkIntersection", check)
		_ = p.Set("checkEnclosure", check)
		_ = p.Set("getIntersectionList", intersectionList)
		_ = p.Set("getEnclosureList", intersectionList)
	}
	if p := r.svgIfaceProtos["SVGAnimationElement"]; p != nil {
		r.installSVGAnimationElementMethods(p)
		r.installSVGOwnerSVGElement(p)
	}
	if p := r.svgIfaceProtos["SVGGraphicsElement"]; p != nil {
		r.installSVGOwnerSVGElement(p)
		_ = p.Set("isPointInFill", func(goja.FunctionCall) goja.Value { return r.vm.ToValue(false) })
		_ = p.Set("isPointInStroke", func(goja.FunctionCall) goja.Value { return r.vm.ToValue(false) })
	}
	transferConsts := svgIfaceConstants["SVGComponentTransferFunctionElement"]
	for _, fname := range []string{"SVGFEFuncAElement", "SVGFEFuncBElement", "SVGFEFuncGElement", "SVGFEFuncRElement"} {
		if ctor := r.ifaceCtors[fname]; ctor != nil {
			for cname, cval := range transferConsts {
				_ = ctor.DefineDataProperty(cname, r.vm.ToValue(cval), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
			}
		}
	}
}

func svgTagKey(data string) string {
	local := data
	if idx := strings.LastIndexByte(local, ':'); idx >= 0 {
		local = local[idx+1:]
	}
	return strings.ToLower(local)
}

func (r *Runtime) svgProtoForTag(key string) *goja.Object {
	if r.svgTagProtos != nil {
		if p := r.svgTagProtos[key]; p != nil {
			return p
		}
	} else {
		r.svgTagProtos = make(map[string]*goja.Object)
	}
	iface := svgTagInterfaces[key]
	if iface == "" {
		r.svgTagProtos[key] = r.svgElementProto
		return r.svgElementProto
	}
	ifaceProto := r.svgIfaceProtos[iface]
	if ifaceProto == nil {
		r.svgTagProtos[key] = r.svgElementProto
		return r.svgElementProto
	}
	proto := r.vm.NewObject()
	_ = proto.SetPrototype(ifaceProto)
	for _, def := range svgTagAnimDefs(key) {
		def := def
		prop := def.prop
		setter := func(call goja.FunctionCall) goja.Value {
			return goja.Undefined()
		}
		_ = proto.DefineAccessorProperty(prop, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.This)
			if node == nil {
				return goja.Undefined()
			}
			return r.svgAnimatedWrapper(node, def)
		}), r.vm.ToValue(setter), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	if key == "style" {
		r.installSheetAccessor(proto)
		r.installStyleDisabledAccessor(proto)
	}
	r.svgTagProtos[key] = proto
	return proto
}

func (r *Runtime) installSVGFactoryMethods(proto *goja.Object) {
	_ = proto.Set("createSVGLength", func(goja.FunctionCall) goja.Value {
		v := svgLenVal{unit: svgLenNumber}
		return svgLengthObject(r, svgStoredLenSource{v: &v})
	})
	_ = proto.Set("createSVGNumber", func(goja.FunctionCall) goja.Value {
		f := 0.0
		return svgNumberObject(r, func() float64 { return f }, func(x float64) { f = x })
	})
	_ = proto.Set("createSVGAngle", func(goja.FunctionCall) goja.Value {
		v := svgAngVal{unit: svgAngUnspecified}
		return svgAngleObject(r, svgStoredAngSource{v: &v})
	})
	_ = proto.Set("createSVGPoint", func(goja.FunctionCall) goja.Value {
		return svgPointObject(r, &svgPointState{})
	})
	_ = proto.Set("createSVGMatrix", func(goja.FunctionCall) goja.Value {
		return svgStandaloneMatrixObject(r, svgIdentityMatrix())
	})
	_ = proto.Set("createSVGRect", func(goja.FunctionCall) goja.Value {
		st := svgRectVal{}
		return svgRectObject(r, func() svgRectVal { return st }, func(x svgRectVal) { st = x })
	})
	_ = proto.Set("createSVGTransform", func(goja.FunctionCall) goja.Value {
		st := &svgTransformState{typ: svgTransformMatrix, matrix: svgIdentityMatrix()}
		return svgTransformObject(r, st)
	})
	_ = proto.Set("createSVGTransformFromMatrix", func(call goja.FunctionCall) goja.Value {
		m, ok := svgMatrixFromValue(call.Argument(0))
		if !ok {
			panic(r.vm.NewTypeError("Failed to execute 'createSVGTransformFromMatrix' on 'SVGSVGElement': parameter 1 is not of type 'SVGMatrix'."))
		}
		st := &svgTransformState{typ: svgTransformMatrix, matrix: m}
		return svgTransformObject(r, st)
	})
	_ = proto.Set("createSVGPointList", func(goja.FunctionCall) goja.Value {
		var pts []*svgPointState
		obj := r.svgNewValueObject("SVGPointList")
		r.svgDefineAccessor(obj, "numberOfItems", func(goja.FunctionCall) goja.Value {
			return r.vm.ToValue(len(pts))
		}, nil)
		r.svgDefineAccessor(obj, "length", func(goja.FunctionCall) goja.Value {
			return r.vm.ToValue(len(pts))
		}, nil)
		_ = obj.Set("getItem", func(call goja.FunctionCall) goja.Value {
			idx := int(call.Argument(0).ToInteger())
			if idx < 0 || idx >= len(pts) {
				panic(r.newDOMExceptionValue("IndexSizeError", "Failed to execute 'getItem' on 'SVGPointList': The index provided is outside the range of the list."))
			}
			return svgPointObject(r, pts[idx])
		})
		_ = obj.Set("appendItem", func(call goja.FunctionCall) goja.Value {
			p := svgPointFromValue(call.Argument(0))
			pts = append(pts, p)
			return svgPointObject(r, pts[len(pts)-1])
		})
		return obj
	})
}

func svgPointFromValue(v goja.Value) *svgPointState {
	st := &svgPointState{}
	if obj, ok := v.(*goja.Object); ok {
		if x := obj.Get("x"); x != nil && !goja.IsUndefined(x) {
			st.x = x.ToFloat()
		}
		if y := obj.Get("y"); y != nil && !goja.IsUndefined(y) {
			st.y = y.ToFloat()
		}
	}
	return st
}

type svgAnimDef struct {
	prop           string
	attr           string
	kind           string
	defNum         float64
	defInt         int64
	enumVals       map[string]int64
	enumDef        int64
	pct            bool
	part           int
	defLen         *svgLenVal
	defLenFallback string
}

func svgLenDef(prop string) svgAnimDef { return svgAnimDef{prop: prop, attr: prop, kind: "len"} }
func svgLenDefAttr(prop, attr string) svgAnimDef {
	return svgAnimDef{prop: prop, attr: attr, kind: "len"}
}
func svgLenDefDefault(prop string, def svgLenVal) svgAnimDef {
	d := def
	return svgAnimDef{prop: prop, attr: prop, kind: "len", defLen: &d}
}
func svgLenDefFallback(prop, fallbackAttr string, def svgLenVal) svgAnimDef {
	d := def
	return svgAnimDef{prop: prop, attr: prop, kind: "len", defLen: &d, defLenFallback: fallbackAttr}
}
func svgAngDef(prop, attr string) svgAnimDef { return svgAnimDef{prop: prop, attr: attr, kind: "ang"} }
func svgNumDef(prop, attr string) svgAnimDef { return svgAnimDef{prop: prop, attr: attr, kind: "num"} }
func svgNumPctDef(prop, attr string) svgAnimDef {
	return svgAnimDef{prop: prop, attr: attr, kind: "num", pct: true}
}
func svgIntDef(prop, attr string, def int64) svgAnimDef {
	return svgAnimDef{prop: prop, attr: attr, kind: "int", defInt: def}
}
func svgStrDef(prop, attr string) svgAnimDef { return svgAnimDef{prop: prop, attr: attr, kind: "str"} }
func svgBoolDef(prop, attr string) svgAnimDef {
	return svgAnimDef{prop: prop, attr: attr, kind: "bool"}
}
func svgEnumDef(prop, attr string, vals map[string]int64, def int64) svgAnimDef {
	return svgAnimDef{prop: prop, attr: attr, kind: "enum", enumVals: vals, enumDef: def}
}
func svgPARDef(prop string) svgAnimDef  { return svgAnimDef{prop: prop, attr: prop, kind: "par"} }
func svgRectDef(prop string) svgAnimDef { return svgAnimDef{prop: prop, attr: prop, kind: "rect"} }
func svgLenListDef(prop, attr string) svgAnimDef {
	return svgAnimDef{prop: prop, attr: attr, kind: "lenlist"}
}
func svgNumListDef(prop, attr string) svgAnimDef {
	return svgAnimDef{prop: prop, attr: attr, kind: "numlist"}
}
func svgStrListDef(prop string) svgAnimDef {
	return svgAnimDef{prop: prop, attr: prop, kind: "strlist"}
}
func svgTransformListDef(prop, attr string) svgAnimDef {
	return svgAnimDef{prop: prop, attr: attr, kind: "transformlist"}
}
func svgNumPairDef(prop, attr string, part int) svgAnimDef {
	return svgAnimDef{prop: prop, attr: attr, kind: "numpair", part: part}
}
func svgIntPairDef(prop, attr string, part int, def int64) svgAnimDef {
	return svgAnimDef{prop: prop, attr: attr, kind: "intpair", part: part, defInt: def}
}

var svgUnitEnum = map[string]int64{"userSpaceOnUse": 1, "objectBoundingBox": 2}
var svgSpreadEnum = map[string]int64{"pad": 1, "reflect": 2, "repeat": 3}

func svgTagAnimDefs(key string) []svgAnimDef {
	graphicsTests := []svgAnimDef{svgStrListDef("requiredExtensions"), svgStrListDef("systemLanguage")}
	transform := svgTransformListDef("transform", "transform")
	xywh := []svgAnimDef{svgLenDef("x"), svgLenDef("y"), svgLenDef("width"), svgLenDef("height")}
	feStd := func(extra ...svgAnimDef) []svgAnimDef {
		out := append([]svgAnimDef{}, xywh...)
		out = append(out, svgStrDef("result", "result"))
		return append(out, extra...)
	}
	switch key {
	case "svg":
		return append([]svgAnimDef{svgRectDef("viewBox"), svgPARDef("preserveAspectRatio"), transform}, append(xywh, graphicsTests...)...)
	case "rect":
		return append(append([]svgAnimDef{}, xywh...), append([]svgAnimDef{transform}, graphicsTests...)...)
	case "circle":
		return []svgAnimDef{svgLenDef("cx"), svgLenDef("cy"), svgLenDef("r"), transform, graphicsTests[0], graphicsTests[1]}
	case "ellipse":
		return []svgAnimDef{svgLenDef("cx"), svgLenDef("cy"), svgLenDef("rx"), svgLenDef("ry"), transform, graphicsTests[0], graphicsTests[1]}
	case "line":
		return []svgAnimDef{svgLenDef("x1"), svgLenDef("y1"), svgLenDef("x2"), svgLenDef("y2"), transform, graphicsTests[0], graphicsTests[1]}
	case "path":
		return []svgAnimDef{svgStrDef("d", "d"), svgNumDef("pathLength", "pathLength"), transform, graphicsTests[0], graphicsTests[1]}
	case "polygon", "polyline":
		return []svgAnimDef{
			{prop: "points", attr: "points", kind: "points"},
			{prop: "animatedPoints", attr: "points", kind: "pointsalias"},
			transform, graphicsTests[0], graphicsTests[1],
		}
	case "image":
		return append(append([]svgAnimDef{}, xywh...), svgPARDef("preserveAspectRatio"), svgStrDef("href", "href"), transform, graphicsTests[0], graphicsTests[1])
	case "use":
		return append(append([]svgAnimDef{}, xywh...), svgStrDef("href", "href"), transform, graphicsTests[0], graphicsTests[1])
	case "text":
		return []svgAnimDef{
			svgLenListDef("x", "x"), svgLenListDef("y", "y"), svgLenListDef("dx", "dx"), svgLenListDef("dy", "dy"),
			svgNumListDef("rotate", "rotate"), svgLenDef("textLength"),
			svgEnumDef("lengthAdjust", "lengthAdjust", map[string]int64{"spacing": 1, "spacingAndGlyphs": 2}, 1),
			transform, graphicsTests[0], graphicsTests[1],
		}
	case "tspan":
		return []svgAnimDef{
			svgLenListDef("x", "x"), svgLenListDef("y", "y"), svgLenListDef("dx", "dx"), svgLenListDef("dy", "dy"),
			svgNumListDef("rotate", "rotate"), transform,
		}
	case "textpath":
		return []svgAnimDef{
			svgStrDef("href", "href"), svgLenDef("startOffset"),
			svgEnumDef("method", "method", map[string]int64{"align": 1, "stretch": 2}, 1),
			svgEnumDef("spacing", "spacing", map[string]int64{"auto": 1, "exact": 2}, 1),
		}
	case "a":
		return []svgAnimDef{svgStrDef("href", "href"), svgStrDef("target", "target"), transform, graphicsTests[0], graphicsTests[1]}
	case "foreignobject":
		return append(append([]svgAnimDef{}, xywh...), transform, graphicsTests[0], graphicsTests[1])
	case "g", "defs", "switch":
		return []svgAnimDef{transform, graphicsTests[0], graphicsTests[1]}
	case "symbol":
		return []svgAnimDef{svgRectDef("viewBox"), svgPARDef("preserveAspectRatio"), transform, graphicsTests[0], graphicsTests[1]}
	case "marker":
		return []svgAnimDef{
			svgLenDef("refX"), svgLenDef("refY"), svgLenDef("markerWidth"), svgLenDef("markerHeight"),
			svgAngDef("orientAngle", "orient"),
			{prop: "orientType", attr: "orient", kind: "orienttype"},
			svgEnumDef("markerUnits", "markerUnits", map[string]int64{"strokeWidth": 1, "userSpaceOnUse": 2}, 1),
			svgRectDef("viewBox"), svgPARDef("preserveAspectRatio"),
		}
	case "pattern":
		return append(append([]svgAnimDef{}, xywh...),
			svgEnumDef("patternUnits", "patternUnits", svgUnitEnum, 2),
			svgEnumDef("patternContentUnits", "patternContentUnits", svgUnitEnum, 1),
			svgTransformListDef("patternTransform", "patternTransform"),
			svgStrDef("href", "href"), svgRectDef("viewBox"), svgPARDef("preserveAspectRatio"))
	case "clippath":
		return []svgAnimDef{svgEnumDef("clipPathUnits", "clipPathUnits", svgUnitEnum, 1), transform}
	case "mask":
		return append(append([]svgAnimDef{}, xywh...),
			svgEnumDef("maskUnits", "maskUnits", svgUnitEnum, 2),
			svgEnumDef("maskContentUnits", "maskContentUnits", svgUnitEnum, 1))
	case "filter":
		return append(append([]svgAnimDef{}, xywh...),
			svgEnumDef("filterUnits", "filterUnits", svgUnitEnum, 2),
			svgEnumDef("primitiveUnits", "primitiveUnits", svgUnitEnum, 1),
			svgStrDef("href", "href"))
	case "lineargradient":
		return []svgAnimDef{
			svgLenDefDefault("x1", svgLenVal{unit: svgLenPercentage}),
			svgLenDefDefault("y1", svgLenVal{unit: svgLenPercentage}),
			svgLenDefDefault("x2", svgLenVal{num: 100, unit: svgLenPercentage}),
			svgLenDefDefault("y2", svgLenVal{unit: svgLenPercentage}),
			svgEnumDef("gradientUnits", "gradientUnits", svgUnitEnum, 2),
			svgTransformListDef("gradientTransform", "gradientTransform"),
			svgEnumDef("spreadMethod", "spreadMethod", svgSpreadEnum, 1),
			svgStrDef("href", "href"),
		}
	case "radialgradient":
		return []svgAnimDef{
			svgLenDefDefault("cx", svgLenVal{num: 50, unit: svgLenPercentage}),
			svgLenDefDefault("cy", svgLenVal{num: 50, unit: svgLenPercentage}),
			svgLenDefDefault("r", svgLenVal{num: 50, unit: svgLenPercentage}),
			svgLenDefFallback("fx", "cx", svgLenVal{num: 50, unit: svgLenPercentage}),
			svgLenDefFallback("fy", "cy", svgLenVal{num: 50, unit: svgLenPercentage}),
			svgEnumDef("gradientUnits", "gradientUnits", svgUnitEnum, 2),
			svgTransformListDef("gradientTransform", "gradientTransform"),
			svgEnumDef("spreadMethod", "spreadMethod", svgSpreadEnum, 1),
			svgStrDef("href", "href"),
		}
	case "stop":
		return []svgAnimDef{svgNumPctDef("offset", "offset")}
	case "script":
		return []svgAnimDef{svgStrDef("href", "href")}
	case "fedropshadow":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"), svgNumDef("dx", "dx"), svgNumDef("dy", "dy"),
			svgNumPairDef("stdDeviationX", "stdDeviation", 0), svgNumPairDef("stdDeviationY", "stdDeviation", 1),
			svgStrDef("floodColor", "flood-color"), svgNumDef("floodOpacity", "flood-opacity"))
	case "feblend":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"), svgStrDef("in2", "in2"),
			svgEnumDef("mode", "mode", map[string]int64{"normal": 1, "multiply": 2, "screen": 3, "darken": 4, "lighten": 5}, 1))
	case "fecolormatrix":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"),
			svgEnumDef("type", "type", map[string]int64{"matrix": 1, "saturate": 2, "hueRotate": 3, "luminanceToAlpha": 4}, 1),
			svgNumListDef("values", "values"))
	case "fecomponenttransfer":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"))
	case "fefunca", "fefuncb", "fefuncg", "fefuncr":
		return feStd(
			svgEnumDef("type", "type", map[string]int64{"identity": 1, "table": 2, "discrete": 3, "linear": 4, "gamma": 5}, 1),
			svgNumListDef("tableValues", "tableValues"),
			svgNumDef("slope", "slope"), svgNumDef("intercept", "intercept"),
			svgNumDef("amplitude", "amplitude"), svgNumDef("exponent", "exponent"), svgNumDef("offset", "offset"))
	case "fecomposite":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"), svgStrDef("in2", "in2"),
			svgEnumDef("operator", "operator", map[string]int64{"over": 1, "in": 2, "out": 3, "atop": 4, "xor": 5, "arithmetic": 6}, 1),
			svgNumDef("k1", "k1"), svgNumDef("k2", "k2"), svgNumDef("k3", "k3"), svgNumDef("k4", "k4"))
	case "feconvolvematrix":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"),
			svgNumPairDef("kernelUnitLengthX", "kernelUnitLength", 0), svgNumPairDef("kernelUnitLengthY", "kernelUnitLength", 1),
			svgIntPairDef("orderX", "order", 0, 3), svgIntPairDef("orderY", "order", 1, 3),
			svgEnumDef("edgeMode", "edgeMode", map[string]int64{"duplicate": 1, "wrap": 2, "none": 3}, 1),
			svgNumListDef("kernelMatrix", "kernelMatrix"),
			svgNumDef("divisor", "divisor"), svgNumDef("bias", "bias"),
			svgIntDef("targetX", "targetX", 0), svgIntDef("targetY", "targetY", 0),
			svgBoolDef("preserveAlpha", "preserveAlpha"))
	case "fediffuselighting":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"), svgNumDef("surfaceScale", "surfaceScale"),
			svgNumDef("diffuseConstant", "diffuseConstant"), svgNumPairDef("kernelUnitLengthX", "kernelUnitLength", 0), svgNumPairDef("kernelUnitLengthY", "kernelUnitLength", 1))
	case "fedistantlight":
		return feStd(svgNumDef("azimuth", "azimuth"), svgNumDef("elevation", "elevation"))
	case "fepointlight":
		return feStd(svgNumDef("x", "x"), svgNumDef("y", "y"), svgNumDef("z", "z"))
	case "fespotlight":
		return feStd(svgNumDef("x", "x"), svgNumDef("y", "y"), svgNumDef("z", "z"),
			svgNumDef("pointsAtX", "pointsAtX"), svgNumDef("pointsAtY", "pointsAtY"), svgNumDef("pointsAtZ", "pointsAtZ"),
			svgNumDef("specularExponent", "specularExponent"), svgNumDef("limitingConeAngle", "limitingConeAngle"))
	case "fedisplacementmap":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"), svgStrDef("in2", "in2"), svgNumDef("scale", "scale"),
			svgEnumDef("xChannelSelector", "xChannelSelector", map[string]int64{"A": 1, "R": 2, "G": 3, "B": 4}, 1),
			svgEnumDef("yChannelSelector", "yChannelSelector", map[string]int64{"A": 1, "R": 2, "G": 3, "B": 4}, 1))
	case "feflood":
		return feStd(svgStrDef("floodColor", "flood-color"), svgNumDef("floodOpacity", "flood-opacity"))
	case "fegaussianblur":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"), svgNumPairDef("stdDeviationX", "stdDeviation", 0), svgNumPairDef("stdDeviationY", "stdDeviation", 1))
	case "feimage":
		return feStd(svgStrDef("href", "href"), svgPARDef("preserveAspectRatio"))
	case "femergenode":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"))
	case "femorphology":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"),
			svgEnumDef("operator", "operator", map[string]int64{"erode": 1, "dilate": 2}, 1),
			svgNumPairDef("radiusX", "radius", 0), svgNumPairDef("radiusY", "radius", 1))
	case "feoffset":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"), svgNumDef("dx", "dx"), svgNumDef("dy", "dy"))
	case "fespecularlighting":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"), svgNumDef("surfaceScale", "surfaceScale"),
			svgNumDef("specularConstant", "specularConstant"), svgNumDef("specularExponent", "specularExponent"),
			svgNumPairDef("kernelUnitLengthX", "kernelUnitLength", 0), svgNumPairDef("kernelUnitLengthY", "kernelUnitLength", 1))
	case "fetile":
		return feStd(svgStrDef("in", "in"), svgStrDef("in1", "in"))
	case "femerge":
		return feStd()
	case "feturbulence":
		return feStd(svgNumPairDef("baseFrequencyX", "baseFrequency", 0), svgNumPairDef("baseFrequencyY", "baseFrequency", 1),
			svgIntDef("numOctaves", "numOctaves", 1), svgIntDef("seed", "seed", 0),
			svgEnumDef("stitchTiles", "stitchTiles", map[string]int64{"stitch": 1, "noStitch": 2}, 2),
			svgEnumDef("type", "type", map[string]int64{"fractalNoise": 1, "turbulence": 2}, 2))
	}
	return nil
}

func (r *Runtime) svgAnimNumberGet(node *dom.Node, def svgAnimDef) float64 {
	raw, present := r.svgGetAttr(node, def.attr)
	if !present {
		return def.defNum
	}
	s := svgTrimWS(raw)
	if def.pct && strings.HasSuffix(s, "%") {
		body := s[:len(s)-1]
		if body == svgTrimWS(body) {
			if v, ok := svgParseStrictNumber(body); ok {
				return v / 100
			}
		}
		return def.defNum
	}
	if v, ok := svgParseStrictNumber(s); ok {
		return v
	}
	return def.defNum
}

func (r *Runtime) svgAnimNumberSet(node *dom.Node, def svgAnimDef, v float64) {
	if def.pct {
		r.svgSetAttr(node, def.attr, svgFormatFloat(v*100)+"%")
		return
	}
	r.svgSetAttr(node, def.attr, svgFormatFloat(v))
}

func (r *Runtime) svgAnimIntGet(node *dom.Node, def svgAnimDef) int64 {
	raw, present := r.svgGetAttr(node, def.attr)
	if !present {
		return def.defInt
	}
	if v, ok := svgParseStrictInteger(raw); ok {
		return v
	}
	return def.defInt
}

func (r *Runtime) svgAnimEnumGet(node *dom.Node, def svgAnimDef) int64 {
	raw, present := r.svgGetAttr(node, def.attr)
	if !present {
		return def.enumDef
	}
	s := svgTrimWS(raw)
	if v, ok := def.enumVals[s]; ok {
		return v
	}
	return def.enumDef
}

func (r *Runtime) svgAnimPairGet(node *dom.Node, def svgAnimDef, isInt bool) float64 {
	raw, present := r.svgGetAttr(node, def.attr)
	defVal := def.defNum
	if isInt {
		defVal = float64(def.defInt)
	}
	if !present {
		return defVal
	}
	toks := svgSplitListTokens(svgTrimWS(raw))
	var vals []float64
	for _, tok := range toks {
		if isInt {
			if v, ok := svgParseStrictInteger(tok); ok {
				vals = append(vals, float64(v))
			}
		} else if v, ok := svgParseStrictNumber(tok); ok {
			vals = append(vals, v)
		}
	}
	if len(vals) == 0 {
		return defVal
	}
	if def.part == 0 {
		return vals[0]
	}
	if len(vals) > 1 {
		return vals[1]
	}
	return vals[0]
}

func (r *Runtime) svgAnimPairSet(node *dom.Node, def svgAnimDef, isInt bool, v float64) {
	cur0 := r.svgAnimPairGet(node, svgAnimDef{attr: def.attr, kind: def.kind, defNum: def.defNum, defInt: def.defInt, part: 0}, isInt)
	cur1 := r.svgAnimPairGet(node, svgAnimDef{attr: def.attr, kind: def.kind, defNum: def.defNum, defInt: def.defInt, part: 1}, isInt)
	if def.part == 0 {
		cur0 = v
	} else {
		cur1 = v
	}
	r.svgSetAttr(node, def.attr, svgFormatFloat(cur0)+" "+svgFormatFloat(cur1))
}

func (r *Runtime) svgAnimatedWrapper(node *dom.Node, def svgAnimDef) goja.Value {
	if r.svgAnimCache == nil {
		r.svgAnimCache = make(map[svgAnimCacheKey]*goja.Object)
	}
	keyProp := def.prop
	if def.kind == "pointsalias" {
		keyProp = "points"
	}
	key := svgAnimCacheKey{node: node, prop: keyProp}
	if cached := r.svgAnimCache[key]; cached != nil {
		return cached
	}
	if def.kind == "points" || def.kind == "pointsalias" {
		wrapper := r.svgPointsWrapper(node, def.attr)
		r.svgAnimCache[key] = wrapper
		return wrapper
	}
	obj := r.vm.NewObject()
	var iface string
	switch def.kind {
	case "len":
		iface = "SVGAnimatedLength"
	case "ang":
		iface = "SVGAnimatedAngle"
	case "num", "numpair":
		iface = "SVGAnimatedNumber"
	case "int", "intpair":
		iface = "SVGAnimatedInteger"
	case "str":
		iface = "SVGAnimatedString"
	case "bool":
		iface = "SVGAnimatedBoolean"
	case "enum", "orienttype":
		iface = "SVGAnimatedEnumeration"
	case "par":
		iface = "SVGAnimatedPreserveAspectRatio"
	case "rect":
		iface = "SVGAnimatedRect"
	case "lenlist":
		iface = "SVGAnimatedLengthList"
	case "numlist":
		iface = "SVGAnimatedNumberList"
	case "strlist":
		iface = "SVGAnimatedStringList"
	case "transformlist":
		iface = "SVGAnimatedTransformList"
	case "points", "pointsalias":
		iface = "SVGAnimatedPoints"
	default:
		iface = "SVGAnimatedLength"
	}
	_ = obj.SetPrototype(r.svgIfaceProtoOf(iface))
	r.svgAnimCache[key] = obj
	r.installSVGAnimatedAccessors(obj, node, def)
	return obj
}

func (r *Runtime) installSVGAnimatedAccessors(obj *goja.Object, node *dom.Node, def svgAnimDef) {
	var getVal func() goja.Value
	var getAnimVal func() goja.Value
	var setVal func(goja.Value)
	switch def.kind {
	case "len":
		srcDef := svgLenVal{unit: svgLenNumber}
		if def.defLen != nil {
			srcDef = *def.defLen
		}
		var src svgLenSource
		if def.defLenFallback != "" {
			src = svgLenFallbackSource{r: r, node: node, attr: def.attr, def: srcDef, fallbackAttr: def.defLenFallback}
		} else {
			src = svgAttachedLenSource{r: r, node: node, attr: def.attr, def: srcDef}
		}
		valObj := svgLengthObject(r, src)
		getVal = func() goja.Value { return valObj }
	case "ang":
		src := svgAttachedAngSource{r: r, node: node, attr: def.attr, def: svgAngVal{unit: svgAngUnspecified}}
		valObj := svgAngleObject(r, src)
		getVal = func() goja.Value { return valObj }
	case "num":
		getVal = func() goja.Value { return r.vm.ToValue(r.svgAnimNumberGet(node, def)) }
		setVal = func(v goja.Value) { r.svgAnimNumberSet(node, def, r.svgFloatStrict(v, def.prop)) }
	case "numpair":
		getVal = func() goja.Value { return r.vm.ToValue(r.svgAnimPairGet(node, def, false)) }
		setVal = func(v goja.Value) { r.svgAnimPairSet(node, def, false, r.svgFloatStrict(v, def.prop)) }
	case "int":
		getVal = func() goja.Value { return r.vm.ToValue(r.svgAnimIntGet(node, def)) }
		setVal = func(v goja.Value) {
			r.svgSetAttr(node, def.attr, formatSVGInt(int64(r.svgFloatStrict(v, def.prop))))
		}
	case "intpair":
		getVal = func() goja.Value { return r.vm.ToValue(int64(r.svgAnimPairGet(node, def, true))) }
		setVal = func(v goja.Value) { r.svgAnimPairSet(node, def, true, r.svgFloatStrict(v, def.prop)) }
	case "str":
		getVal = func() goja.Value {
			raw, present := r.svgGetAttr(node, def.attr)
			if !present && def.attr == "href" {
				for _, a := range node.Attr {
					if a.Name == "xlink:href" || (a.Name == "href" && a.NamespaceURI == "http://www.w3.org/1999/xlink") {
						return r.vm.ToValue(a.Value)
					}
				}
			}
			return r.vm.ToValue(raw)
		}
		setVal = func(v goja.Value) {
			r.svgSetAttr(node, def.attr, v.String())
			if def.attr == "href" {
				for _, a := range node.Attr {
					if a.Name == "xlink:href" {
						r.svgSetAttr(node, "xlink:href", v.String())
						break
					}
				}
			}
		}
	case "bool":
		getVal = func() goja.Value {
			raw, present := r.svgGetAttr(node, def.attr)
			return r.vm.ToValue(present && svgTrimWS(raw) == "true")
		}
		setVal = func(v goja.Value) {
			if v.ToBoolean() {
				r.svgSetAttr(node, def.attr, "true")
			} else {
				r.svgSetAttr(node, def.attr, "false")
			}
		}
	case "enum":
		getVal = func() goja.Value { return r.vm.ToValue(r.svgAnimEnumGet(node, def)) }
		setVal = func(v goja.Value) {
			target := v.ToInteger()
			for s, code := range def.enumVals {
				if code == target {
					r.svgSetAttr(node, def.attr, s)
					return
				}
			}
			for s, code := range def.enumVals {
				if code == def.enumDef {
					r.svgSetAttr(node, def.attr, s)
					return
				}
			}
		}
	case "orienttype":
		getVal = func() goja.Value {
			raw, _ := r.svgGetAttr(node, def.attr)
			switch svgTrimWS(raw) {
			case "auto":
				return r.vm.ToValue(2)
			case "auto-start-reverse":
				return r.vm.ToValue(3)
			}
			return r.vm.ToValue(1)
		}
		setVal = func(v goja.Value) {
			switch v.ToInteger() {
			case 2:
				r.svgSetAttr(node, def.attr, "auto")
			case 3:
				r.svgSetAttr(node, def.attr, "auto-start-reverse")
			case 1:
				cur, present := r.svgGetAttr(node, def.attr)
				if present {
					if av, ok := svgParseAngle(cur); ok {
						r.svgSetAttr(node, def.attr, svgFormatFloat(svgAngleToDeg(av)))
						return
					}
				}
				r.svgSetAttr(node, def.attr, "0")
			}
		}
	case "par":
		valObj := svgPARObject(r, func() svgPARVal {
			raw, present := r.svgGetAttr(node, def.attr)
			if !present {
				return svgPARDefault()
			}
			return svgParsePreserveAspectRatio(raw)
		}, func(v svgPARVal) {
			r.svgSetAttr(node, def.attr, v.String())
		})
		getVal = func() goja.Value { return valObj }
	case "rect":
		valObj := svgRectObject(r, func() svgRectVal {
			raw, _ := r.svgGetAttr(node, def.attr)
			toks := svgSplitListTokens(svgTrimWS(raw))
			var out svgRectVal
			vals := []float64{0, 0, 0, 0}
			for i, tok := range toks {
				if i >= 4 {
					break
				}
				if v, ok := svgParseStrictNumber(tok); ok {
					vals[i] = v
				}
			}
			out = svgRectVal{x: vals[0], y: vals[1], width: vals[2], height: vals[3]}
			return out
		}, func(rect svgRectVal) {
			r.svgSetAttr(node, def.attr, svgFormatFloat(rect.x)+" "+svgFormatFloat(rect.y)+" "+svgFormatFloat(rect.width)+" "+svgFormatFloat(rect.height))
		})
		getVal = func() goja.Value { return valObj }
	case "lenlist":
		valObj := r.svgLengthListObject(node, def.attr, false)
		animObj := r.svgLengthListObject(node, def.attr, true)
		getVal = func() goja.Value { return valObj }
		getAnimVal = func() goja.Value { return animObj }
	case "numlist":
		valObj := r.svgNumberListObject(node, def.attr, false)
		animObj := r.svgNumberListObject(node, def.attr, true)
		getVal = func() goja.Value { return valObj }
		getAnimVal = func() goja.Value { return animObj }
	case "strlist":
		valObj := r.svgStringListObject(node, def.attr, false)
		animObj := r.svgStringListObject(node, def.attr, true)
		getVal = func() goja.Value { return valObj }
		getAnimVal = func() goja.Value { return animObj }
	case "transformlist":
		valObj := r.svgTransformListObject(node, def.attr, false)
		animObj := r.svgTransformListObject(node, def.attr, true)
		getVal = func() goja.Value { return valObj }
		getAnimVal = func() goja.Value { return animObj }
	case "points", "pointsalias":
		valObj := r.svgPointsWrapper(node, def.attr)
		getVal = func() goja.Value { return valObj }
	default:
		getVal = func() goja.Value { return goja.Undefined() }
	}
	var baseSetter goja.Value = goja.Undefined()
	if setVal != nil {
		baseSetter = r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			setVal(call.Argument(0))
			return goja.Undefined()
		})
	}
	_ = obj.DefineAccessorProperty("baseVal", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return getVal()
	}), baseSetter, goja.FLAG_TRUE, goja.FLAG_TRUE)
	if getAnimVal == nil {
		getAnimVal = getVal
	}
	_ = obj.DefineAccessorProperty("animVal", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return getAnimVal()
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func formatSVGInt(v int64) string {
	return strconv.FormatInt(v, 10)
}

func (r *Runtime) svgLenFromObject(v goja.Value) svgLenVal {
	if obj, ok := v.(*goja.Object); ok {
		if r.svgLenSources != nil {
			if src, ok := r.svgLenSources[obj]; ok {
				return src.get()
			}
		}
		if s := obj.Get("valueAsString"); s != nil && !goja.IsUndefined(s) {
			if lv, ok := svgParseLength(s.String()); ok {
				return lv
			}
		}
	}
	return svgLenVal{unit: svgLenNumber}
}

func (r *Runtime) svgNumFromObject(v goja.Value) float64 {
	if obj, ok := v.(*goja.Object); ok {
		if r.svgNumSources != nil {
			if src, ok := r.svgNumSources[obj]; ok {
				return src.get()
			}
		}
		if s := obj.Get("value"); s != nil && !goja.IsUndefined(s) && !goja.IsNull(s) {
			return s.ToFloat()
		}
	}
	if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		if _, isObj := v.(*goja.Object); !isObj {
			return v.ToFloat()
		}
	}
	return 0
}

type svgLenListState struct {
	r        *Runtime
	node     *dom.Node
	attr     string
	vals     []svgLenVal
	lastAttr string
	hasLast  bool
	gen      int
}

func (s *svgLenListState) sync() {
	raw, _ := s.r.svgGetAttr(s.node, s.attr)
	if s.hasLast && raw == s.lastAttr {
		return
	}
	s.gen++
	s.hasLast = true
	s.lastAttr = raw
	s.vals = nil
	for _, tok := range svgSplitListTokens(svgTrimWS(raw)) {
		if v, ok := svgParseLength(tok); ok {
			s.vals = append(s.vals, v)
		}
	}
}

func (s *svgLenListState) write() {
	if len(s.vals) == 0 {
		s.r.svgRemoveAttr(s.node, s.attr)
		s.lastAttr = ""
		return
	}
	parts := make([]string, len(s.vals))
	for i, v := range s.vals {
		parts[i] = v.String()
	}
	ser := strings.Join(parts, " ")
	s.r.svgSetAttr(s.node, s.attr, ser)
	s.lastAttr = ser
}

type svgLenListItemSource struct {
	list  *svgLenListState
	index int
	gen   int
	val   svgLenVal
}

func (s *svgLenListItemSource) get() svgLenVal { return s.val }
func (s *svgLenListItemSource) set(v svgLenVal) {
	s.val = v
	if s.list != nil && s.gen == s.list.gen && s.index >= 0 && s.index < len(s.list.vals) {
		s.list.vals[s.index] = v
		s.list.write()
	}
}

func (r *Runtime) svgLengthListObject(node *dom.Node, attr string, immutable bool) *goja.Object {
	state := &svgLenListState{r: r, node: node, attr: attr}
	obj := r.svgNewValueObject("SVGLengthList")
	guard := func(method string) {
		if immutable {
			panic(r.newDOMExceptionValue("NoModificationAllowedError", "Failed to execute '"+method+"' on 'SVGLengthList': The list is readonly."))
		}
	}
	r.svgDefineAccessor(obj, "numberOfItems", func(goja.FunctionCall) goja.Value {
		state.sync()
		return r.vm.ToValue(len(state.vals))
	}, nil)
	r.svgDefineAccessor(obj, "length", func(goja.FunctionCall) goja.Value {
		state.sync()
		return r.vm.ToValue(len(state.vals))
	}, nil)
	itemAt := func(idx int) *goja.Object {
		state.sync()
		src := &svgLenListItemSource{list: state, index: idx, gen: state.gen, val: state.vals[idx]}
		return svgLengthObject(r, src)
	}
	boundsPanic := func(method string) {
		panic(r.newDOMExceptionValue("IndexSizeError", "Failed to execute '"+method+"' on 'SVGLengthList': The index provided is outside the range of the list."))
	}
	_ = obj.Set("getItem", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'getItem' on 'SVGLengthList': 1 argument required, but only 0 present."))
		}
		idx := int(call.Argument(0).ToInteger())
		state.sync()
		if idx < 0 || idx >= len(state.vals) {
			boundsPanic("getItem")
		}
		return itemAt(idx)
	})
	_ = obj.Set("initialize", func(call goja.FunctionCall) goja.Value {
		guard("initialize")
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'initialize' on 'SVGLengthList': 1 argument required, but only 0 present."))
		}
		v := r.svgLenFromObject(call.Argument(0))
		state.sync()
		state.vals = []svgLenVal{v}
		state.write()
		return itemAt(0)
	})
	_ = obj.Set("insertItemBefore", func(call goja.FunctionCall) goja.Value {
		guard("insertItemBefore")
		state.sync()
		idx := int(call.Argument(1).ToInteger())
		if idx < 0 || idx > len(state.vals) {
			boundsPanic("insertItemBefore")
		}
		v := r.svgLenFromObject(call.Argument(0))
		state.vals = append(state.vals, svgLenVal{})
		copy(state.vals[idx+1:], state.vals[idx:])
		state.vals[idx] = v
		state.write()
		return itemAt(idx)
	})
	_ = obj.Set("replaceItem", func(call goja.FunctionCall) goja.Value {
		guard("replaceItem")
		state.sync()
		idx := int(call.Argument(1).ToInteger())
		if idx < 0 || idx >= len(state.vals) {
			boundsPanic("replaceItem")
		}
		state.vals[idx] = r.svgLenFromObject(call.Argument(0))
		state.write()
		return itemAt(idx)
	})
	_ = obj.Set("removeItem", func(call goja.FunctionCall) goja.Value {
		guard("removeItem")
		state.sync()
		idx := int(call.Argument(0).ToInteger())
		if idx < 0 || idx >= len(state.vals) {
			boundsPanic("removeItem")
		}
		removed := state.vals[idx]
		state.vals = append(state.vals[:idx], state.vals[idx+1:]...)
		state.write()
		vv := removed
		return svgLengthObject(r, svgStoredLenSource{v: &vv})
	})
	_ = obj.Set("appendItem", func(call goja.FunctionCall) goja.Value {
		guard("appendItem")
		state.sync()
		state.vals = append(state.vals, r.svgLenFromObject(call.Argument(0)))
		state.write()
		return itemAt(len(state.vals) - 1)
	})
	_ = obj.Set("clear", func(goja.FunctionCall) goja.Value {
		guard("clear")
		state.sync()
		state.vals = nil
		state.write()
		return goja.Undefined()
	})
	var setIndex func(int, goja.Value)
	if !immutable {
		setIndex = func(idx int, v goja.Value) {
			state.sync()
			if idx < 0 || idx > len(state.vals) {
				boundsPanic("setItem")
			}
			if idx == len(state.vals) {
				state.vals = append(state.vals, r.svgLenFromObject(v))
			} else {
				state.vals[idx] = r.svgLenFromObject(v)
			}
			state.write()
		}
	}
	return r.svgListProxy(obj, func(idx int) goja.Value {
		state.sync()
		if idx < 0 || idx >= len(state.vals) {
			return goja.Undefined()
		}
		return itemAt(idx)
	}, setIndex)
}

type svgNumListState struct {
	r        *Runtime
	node     *dom.Node
	attr     string
	vals     []float64
	lastAttr string
	hasLast  bool
	gen      int
}

func (s *svgNumListState) sync() {
	raw, _ := s.r.svgGetAttr(s.node, s.attr)
	if s.hasLast && raw == s.lastAttr {
		return
	}
	s.gen++
	s.hasLast = true
	s.lastAttr = raw
	s.vals = nil
	for _, tok := range svgSplitListTokens(svgTrimWS(raw)) {
		if v, ok := svgParseStrictNumber(tok); ok {
			s.vals = append(s.vals, float64(float32(v)))
		}
	}
}

func (s *svgNumListState) write() {
	if len(s.vals) == 0 {
		s.r.svgRemoveAttr(s.node, s.attr)
		s.lastAttr = ""
		return
	}
	parts := make([]string, len(s.vals))
	for i, v := range s.vals {
		parts[i] = svgFormatFloat(v)
	}
	ser := strings.Join(parts, " ")
	s.r.svgSetAttr(s.node, s.attr, ser)
	s.lastAttr = ser
}

func (r *Runtime) svgNumberListObject(node *dom.Node, attr string, immutable bool) *goja.Object {
	state := &svgNumListState{r: r, node: node, attr: attr}
	obj := r.svgNewValueObject("SVGNumberList")
	guard := func(method string) {
		if immutable {
			panic(r.newDOMExceptionValue("NoModificationAllowedError", "Failed to execute '"+method+"' on 'SVGNumberList': The list is readonly."))
		}
	}
	r.svgDefineAccessor(obj, "numberOfItems", func(goja.FunctionCall) goja.Value {
		state.sync()
		return r.vm.ToValue(len(state.vals))
	}, nil)
	r.svgDefineAccessor(obj, "length", func(goja.FunctionCall) goja.Value {
		state.sync()
		return r.vm.ToValue(len(state.vals))
	}, nil)
	itemAt := func(idx int) *goja.Object {
		state.sync()
		gen := state.gen
		val := state.vals[idx]
		return svgNumberObject(r, func() float64 { return val }, func(x float64) {
			val = float64(float32(x))
			if gen == state.gen && idx >= 0 && idx < len(state.vals) {
				state.vals[idx] = val
				state.write()
			}
		})
	}
	boundsPanic := func(method string) {
		panic(r.newDOMExceptionValue("IndexSizeError", "Failed to execute '"+method+"' on 'SVGNumberList': The index provided is outside the range of the list."))
	}
	_ = obj.Set("getItem", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'getItem' on 'SVGNumberList': 1 argument required, but only 0 present."))
		}
		idx := int(call.Argument(0).ToInteger())
		state.sync()
		if idx < 0 || idx >= len(state.vals) {
			boundsPanic("getItem")
		}
		return itemAt(idx)
	})
	_ = obj.Set("initialize", func(call goja.FunctionCall) goja.Value {
		guard("initialize")
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'initialize' on 'SVGNumberList': 1 argument required, but only 0 present."))
		}
		v := float64(float32(r.svgNumFromObject(call.Argument(0))))
		state.sync()
		state.vals = []float64{v}
		state.write()
		return itemAt(0)
	})
	_ = obj.Set("insertItemBefore", func(call goja.FunctionCall) goja.Value {
		guard("insertItemBefore")
		state.sync()
		idx := int(call.Argument(1).ToInteger())
		if idx < 0 || idx > len(state.vals) {
			boundsPanic("insertItemBefore")
		}
		state.vals = append(state.vals, 0)
		copy(state.vals[idx+1:], state.vals[idx:])
		state.vals[idx] = float64(float32(r.svgNumFromObject(call.Argument(0))))
		state.write()
		return itemAt(idx)
	})
	_ = obj.Set("replaceItem", func(call goja.FunctionCall) goja.Value {
		guard("replaceItem")
		state.sync()
		idx := int(call.Argument(1).ToInteger())
		if idx < 0 || idx >= len(state.vals) {
			boundsPanic("replaceItem")
		}
		state.vals[idx] = float64(float32(r.svgNumFromObject(call.Argument(0))))
		state.write()
		return itemAt(idx)
	})
	_ = obj.Set("removeItem", func(call goja.FunctionCall) goja.Value {
		guard("removeItem")
		state.sync()
		idx := int(call.Argument(0).ToInteger())
		if idx < 0 || idx >= len(state.vals) {
			boundsPanic("removeItem")
		}
		removed := state.vals[idx]
		state.vals = append(state.vals[:idx], state.vals[idx+1:]...)
		state.write()
		return svgNumberObject(r, func() float64 { return removed }, func(x float64) { removed = x })
	})
	_ = obj.Set("appendItem", func(call goja.FunctionCall) goja.Value {
		guard("appendItem")
		state.sync()
		state.vals = append(state.vals, float64(float32(r.svgNumFromObject(call.Argument(0)))))
		state.write()
		return itemAt(len(state.vals) - 1)
	})
	_ = obj.Set("clear", func(goja.FunctionCall) goja.Value {
		guard("clear")
		state.sync()
		state.vals = nil
		state.write()
		return goja.Undefined()
	})
	var setIndex func(int, goja.Value)
	if !immutable {
		setIndex = func(idx int, v goja.Value) {
			state.sync()
			if idx < 0 || idx > len(state.vals) {
				boundsPanic("setItem")
			}
			nv := float64(float32(r.svgNumFromObject(v)))
			if idx == len(state.vals) {
				state.vals = append(state.vals, nv)
			} else {
				state.vals[idx] = nv
			}
			state.write()
		}
	}
	return r.svgListProxy(obj, func(idx int) goja.Value {
		state.sync()
		if idx < 0 || idx >= len(state.vals) {
			return goja.Undefined()
		}
		return itemAt(idx)
	}, setIndex)
}

func (r *Runtime) svgStringListObject(node *dom.Node, attr string, immutable bool) *goja.Object {
	obj := r.svgNewValueObject("SVGStringList")
	guard := func(method string) {
		if immutable {
			panic(r.newDOMExceptionValue("NoModificationAllowedError", "Failed to execute '"+method+"' on 'SVGStringList': The list is readonly."))
		}
	}
	read := func() []string {
		raw, _ := r.svgGetAttr(node, attr)
		return svgSplitListTokens(svgTrimWS(raw))
	}
	write := func(vals []string) {
		if len(vals) == 0 {
			r.svgRemoveAttr(node, attr)
			return
		}
		r.svgSetAttr(node, attr, strings.Join(vals, " "))
	}
	boundsPanic := func(method string) {
		panic(r.newDOMExceptionValue("IndexSizeError", "Failed to execute '"+method+"' on 'SVGStringList': The index provided is outside the range of the list."))
	}
	r.svgDefineAccessor(obj, "numberOfItems", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(len(read()))
	}, nil)
	r.svgDefineAccessor(obj, "length", func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(len(read()))
	}, nil)
	_ = obj.Set("getItem", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'getItem' on 'SVGStringList': 1 argument required, but only 0 present."))
		}
		vals := read()
		idx := int(call.Argument(0).ToInteger())
		if idx < 0 || idx >= len(vals) {
			boundsPanic("getItem")
		}
		return r.vm.ToValue(vals[idx])
	})
	_ = obj.Set("initialize", func(call goja.FunctionCall) goja.Value {
		guard("initialize")
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'initialize' on 'SVGStringList': 1 argument required, but only 0 present."))
		}
		vals := []string{call.Argument(0).String()}
		write(vals)
		return r.vm.ToValue(vals[0])
	})
	_ = obj.Set("insertItemBefore", func(call goja.FunctionCall) goja.Value {
		guard("insertItemBefore")
		vals := read()
		idx := int(call.Argument(1).ToInteger())
		if idx < 0 || idx > len(vals) {
			boundsPanic("insertItemBefore")
		}
		vals = append(vals, "")
		copy(vals[idx+1:], vals[idx:])
		vals[idx] = call.Argument(0).String()
		write(vals)
		return r.vm.ToValue(vals[idx])
	})
	_ = obj.Set("replaceItem", func(call goja.FunctionCall) goja.Value {
		guard("replaceItem")
		vals := read()
		idx := int(call.Argument(1).ToInteger())
		if idx < 0 || idx >= len(vals) {
			boundsPanic("replaceItem")
		}
		vals[idx] = call.Argument(0).String()
		write(vals)
		return r.vm.ToValue(vals[idx])
	})
	_ = obj.Set("removeItem", func(call goja.FunctionCall) goja.Value {
		guard("removeItem")
		vals := read()
		idx := int(call.Argument(0).ToInteger())
		if idx < 0 || idx >= len(vals) {
			boundsPanic("removeItem")
		}
		removed := vals[idx]
		vals = append(vals[:idx], vals[idx+1:]...)
		write(vals)
		return r.vm.ToValue(removed)
	})
	_ = obj.Set("appendItem", func(call goja.FunctionCall) goja.Value {
		vals := append(read(), call.Argument(0).String())
		write(vals)
		return r.vm.ToValue(vals[len(vals)-1])
	})
	_ = obj.Set("clear", func(goja.FunctionCall) goja.Value {
		guard("clear")
		write(nil)
		return goja.Undefined()
	})
	var setIndex func(int, goja.Value)
	if !immutable {
		setIndex = func(idx int, v goja.Value) {
			vals := read()
			if idx < 0 || idx > len(vals) {
				boundsPanic("setItem")
			}
			if idx == len(vals) {
				vals = append(vals, v.String())
			} else {
				vals[idx] = v.String()
			}
			write(vals)
		}
	}
	return r.svgListProxy(obj, func(idx int) goja.Value {
		vals := read()
		if idx < 0 || idx >= len(vals) {
			return goja.Undefined()
		}
		return r.vm.ToValue(vals[idx])
	}, setIndex)
}

type svgTransformListState struct {
	r        *Runtime
	node     *dom.Node
	attr     string
	vals     []*svgTransformState
	lastAttr string
	hasLast  bool
	gen      int
}

func (s *svgTransformListState) sync() {
	raw, _ := s.r.svgGetAttr(s.node, s.attr)
	if s.hasLast && raw == s.lastAttr {
		return
	}
	s.gen++
	s.hasLast = true
	s.lastAttr = raw
	s.vals = svgParseTransformList(raw)
	gen := s.gen
	for _, st := range s.vals {
		st.onChange = func() {
			if gen == s.gen {
				s.write()
			}
		}
	}
}

func (s *svgTransformListState) write() {
	if len(s.vals) == 0 {
		s.r.svgRemoveAttr(s.node, s.attr)
		s.lastAttr = ""
		return
	}
	parts := make([]string, len(s.vals))
	for i, st := range s.vals {
		parts[i] = svgTransformString(st)
	}
	ser := strings.Join(parts, " ")
	s.r.svgSetAttr(s.node, s.attr, ser)
	s.lastAttr = ser
}

func (r *Runtime) svgTransformListObject(node *dom.Node, attr string, immutable bool) *goja.Object {
	state := &svgTransformListState{r: r, node: node, attr: attr}
	obj := r.svgNewValueObject("SVGTransformList")
	guard := func(method string) {
		if immutable {
			panic(r.newDOMExceptionValue("NoModificationAllowedError", "Failed to execute '"+method+"' on 'SVGTransformList': The list is readonly."))
		}
	}
	r.svgDefineAccessor(obj, "numberOfItems", func(goja.FunctionCall) goja.Value {
		state.sync()
		return r.vm.ToValue(len(state.vals))
	}, nil)
	r.svgDefineAccessor(obj, "length", func(goja.FunctionCall) goja.Value {
		state.sync()
		return r.vm.ToValue(len(state.vals))
	}, nil)
	boundsPanic := func(method string) {
		panic(r.newDOMExceptionValue("IndexSizeError", "Failed to execute '"+method+"' on 'SVGTransformList': The index provided is outside the range of the list."))
	}
	cloneOf := func(v goja.Value) *svgTransformState {
		var st *svgTransformState
		if o, ok := v.(*goja.Object); ok && r.svgTransformSources != nil {
			if src, ok := r.svgTransformSources[o]; ok && src != nil {
				cp := *src
				cp.onChange = nil
				st = &cp
			}
		}
		if st == nil {
			st = &svgTransformState{typ: svgTransformUnknown, matrix: svgIdentityMatrix()}
			if o, ok := v.(*goja.Object); ok {
				if m := o.Get("matrix"); m != nil && !goja.IsUndefined(m) {
					if mv, ok := svgMatrixFromValue(m); ok {
						st.matrix = mv
						st.typ = svgTransformMatrix
					}
				}
				if a := o.Get("angle"); a != nil && !goja.IsUndefined(a) {
					st.angle = a.ToFloat()
				}
				if t := o.Get("type"); t != nil && !goja.IsUndefined(t) {
					st.typ = int(t.ToInteger())
				}
			}
		}
		return st
	}
	attach := func(idx int) {
		if idx < 0 || idx >= len(state.vals) {
			return
		}
		gen := state.gen
		state.vals[idx].onChange = func() {
			if gen == state.gen {
				state.write()
			}
		}
	}
	_ = obj.Set("getItem", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'getItem' on 'SVGTransformList': 1 argument required, but only 0 present."))
		}
		idx := int(call.Argument(0).ToInteger())
		state.sync()
		if idx < 0 || idx >= len(state.vals) {
			boundsPanic("getItem")
		}
		return svgTransformObject(r, state.vals[idx])
	})
	_ = obj.Set("initialize", func(call goja.FunctionCall) goja.Value {
		guard("initialize")
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'initialize' on 'SVGTransformList': 1 argument required, but only 0 present."))
		}
		state.sync()
		state.vals = []*svgTransformState{cloneOf(call.Argument(0))}
		attach(0)
		state.write()
		return svgTransformObject(r, state.vals[0])
	})
	_ = obj.Set("insertItemBefore", func(call goja.FunctionCall) goja.Value {
		guard("insertItemBefore")
		state.sync()
		idx := int(call.Argument(1).ToInteger())
		if idx < 0 || idx > len(state.vals) {
			boundsPanic("insertItemBefore")
		}
		state.vals = append(state.vals, nil)
		copy(state.vals[idx+1:], state.vals[idx:])
		state.vals[idx] = cloneOf(call.Argument(0))
		attach(idx)
		state.write()
		return svgTransformObject(r, state.vals[idx])
	})
	_ = obj.Set("replaceItem", func(call goja.FunctionCall) goja.Value {
		guard("replaceItem")
		state.sync()
		idx := int(call.Argument(1).ToInteger())
		if idx < 0 || idx >= len(state.vals) {
			boundsPanic("replaceItem")
		}
		state.vals[idx] = cloneOf(call.Argument(0))
		attach(idx)
		state.write()
		return svgTransformObject(r, state.vals[idx])
	})
	_ = obj.Set("removeItem", func(call goja.FunctionCall) goja.Value {
		guard("removeItem")
		state.sync()
		idx := int(call.Argument(0).ToInteger())
		if idx < 0 || idx >= len(state.vals) {
			boundsPanic("removeItem")
		}
		removed := state.vals[idx]
		removed.onChange = nil
		state.vals = append(state.vals[:idx], state.vals[idx+1:]...)
		state.write()
		return svgTransformObject(r, removed)
	})
	_ = obj.Set("appendItem", func(call goja.FunctionCall) goja.Value {
		guard("appendItem")
		state.sync()
		state.vals = append(state.vals, cloneOf(call.Argument(0)))
		attach(len(state.vals) - 1)
		state.write()
		return svgTransformObject(r, state.vals[len(state.vals)-1])
	})
	_ = obj.Set("clear", func(goja.FunctionCall) goja.Value {
		guard("clear")
		state.sync()
		for _, st := range state.vals {
			st.onChange = nil
		}
		state.vals = nil
		state.write()
		return goja.Undefined()
	})
	_ = obj.Set("createSVGTransformFromMatrix", func(call goja.FunctionCall) goja.Value {
		m, ok := svgMatrixFromValue(call.Argument(0))
		if !ok {
			panic(r.vm.NewTypeError("Failed to execute 'createSVGTransformFromMatrix' on 'SVGTransformList': parameter 1 is not of type 'SVGMatrix'."))
		}
		st := &svgTransformState{typ: svgTransformMatrix, matrix: m}
		return svgTransformObject(r, st)
	})
	var setIndex func(int, goja.Value)
	if !immutable {
		setIndex = func(idx int, v goja.Value) {
			state.sync()
			if idx < 0 || idx > len(state.vals) {
				boundsPanic("setItem")
			}
			if idx == len(state.vals) {
				state.vals = append(state.vals, cloneOf(v))
				attach(idx)
			} else {
				state.vals[idx] = cloneOf(v)
				attach(idx)
			}
			state.write()
		}
	}
	return r.svgListProxy(obj, func(idx int) goja.Value {
		state.sync()
		if idx < 0 || idx >= len(state.vals) {
			return goja.Undefined()
		}
		return svgTransformObject(r, state.vals[idx])
	}, setIndex)
}
