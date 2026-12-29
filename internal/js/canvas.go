package js

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
)

const (
	maxImageDataBytes        = 64 << 20
	maxCanvasOps             = 100000
	maxCanvasStateStack      = 64
	maxCanvasCoordinate      = 1 << 20
	maxCanvasBitmapDimension = 16384
	maxCanvasBitmapPixels    = 16 * 1024 * 1024
	canvasPaintMethod        = "canvasPaint"
)

var canvasRegularFont *opentype.Font
var canvasBoldFont *opentype.Font
var canvasItalicFont *opentype.Font
var canvasBoldItalicFont *opentype.Font
var canvasMonoFont *opentype.Font

func init() {
	canvasRegularFont, _ = opentype.Parse(goregular.TTF)
	canvasBoldFont, _ = opentype.Parse(gobold.TTF)
	canvasItalicFont, _ = opentype.Parse(goitalic.TTF)
	canvasBoldItalicFont, _ = opentype.Parse(gobolditalic.TTF)
	canvasMonoFont, _ = opentype.Parse(gomono.TTF)
}

type canvasFontKey struct {
	family string
	bold   bool
	italic bool
}

const canvasSystemFontDir = "/System/Library/Fonts/Supplemental"

var canvasSystemFontFamilies = map[string]string{
	"sans-serif":      "Arial",
	"system-ui":       "Arial",
	"ui-sans-serif":   "Arial",
	"arial":           "Arial",
	"helvetica":       "Arial",
	"helvetica neue":  "Arial",
	"serif":           "Times New Roman",
	"ui-serif":        "Times New Roman",
	"times":           "Times New Roman",
	"times new roman": "Times New Roman",
	"monospace":       "Courier New",
	"ui-monospace":    "Courier New",
	"courier":         "Courier New",
	"courier new":     "Courier New",
	"georgia":         "Georgia",
	"verdana":         "Verdana",
}

var canvasSystemFontLoaders = canvasSystemFontLoaderTable()

func canvasSystemFontLoaderTable() map[canvasFontKey]func() *opentype.Font {
	styles := []struct{ bold, italic bool }{{false, false}, {true, false}, {false, true}, {true, true}}
	loaders := make(map[canvasFontKey]func() *opentype.Font, len(canvasSystemFontFamilies)*len(styles))
	for family, base := range canvasSystemFontFamilies {
		for _, style := range styles {
			key := canvasFontKey{family: family, bold: style.bold, italic: style.italic}
			if _, exists := loaders[key]; exists {
				continue
			}
			path := filepath.Join(canvasSystemFontDir, canvasSystemFontFileName(base, style.bold, style.italic))
			loaders[key] = sync.OnceValue(func() *opentype.Font {
				data, err := os.ReadFile(path)
				if err != nil {
					return nil
				}
				parsed, err := opentype.Parse(data)
				if err != nil {
					return nil
				}
				return parsed
			})
		}
	}
	return loaders
}

func canvasSystemFontFileName(family string, bold, italic bool) string {
	name := family
	switch {
	case bold && italic:
		name += " Bold Italic"
	case bold:
		name += " Bold"
	case italic:
		name += " Italic"
	}
	return name + ".ttf"
}

type canvasDrawOp struct {
	Method string
	Args   []interface{}
}

type CanvasOp = canvasDrawOp

type canvasDrawState struct {
	fillStyle         string
	fillStyleObject   *goja.Object
	fillColor         [4]uint8
	strokeStyle       string
	strokeStyleObject *goja.Object
	strokeColor       [4]uint8
	globalAlpha       float64
	lineWidth         float64
	font              string
	matrix            [6]float64
}

type canvasPoint struct {
	x, y float64
}

type canvasSubpath struct {
	points []canvasPoint
	closed bool
}

type canvasPath struct {
	subpaths []canvasSubpath
}

type canvasContext2D struct {
	mu                       sync.Mutex
	width                    int
	height                   int
	fillStyle                string
	fillStyleObject          *goja.Object
	fillColor                [4]uint8
	strokeStyle              string
	strokeStyleObject        *goja.Object
	strokeColor              [4]uint8
	lineWidth                float64
	font                     string
	textAlign                string
	textBaseline             string
	imageSmoothingEnabled    bool
	imageSmoothingQuality    string
	filter                   string
	globalAlpha              float64
	globalCompositeOperation string
	shadowBlur               float64
	shadowColor              string
	shadowOffsetX            float64
	shadowOffsetY            float64
	lineCap                  string
	lineJoin                 string
	miterLimit               float64
	matrix                   [6]float64
	stateStack               []canvasDrawState
	path                     canvasPath
	ops                      []canvasDrawOp
	nodeID                   int
	bitmap                   []byte
	bitmapW                  int
	bitmapH                  int
	obj                      *goja.Object
}

func defaultCanvasDrawState() canvasDrawState {
	return canvasDrawState{
		fillStyle:   "#000000",
		fillColor:   [4]uint8{0, 0, 0, 255},
		strokeStyle: "#000000",
		strokeColor: [4]uint8{0, 0, 0, 255},
		globalAlpha: 1,
		lineWidth:   1,
		font:        "10px sans-serif",
		matrix:      [6]float64{1, 0, 0, 1, 0, 0},
	}
}

func (ctx *canvasContext2D) snapshotState() canvasDrawState {
	return canvasDrawState{
		fillStyle:         ctx.fillStyle,
		fillStyleObject:   ctx.fillStyleObject,
		fillColor:         ctx.fillColor,
		strokeStyle:       ctx.strokeStyle,
		strokeStyleObject: ctx.strokeStyleObject,
		strokeColor:       ctx.strokeColor,
		globalAlpha:       ctx.globalAlpha,
		lineWidth:         ctx.lineWidth,
		font:              ctx.font,
		matrix:            ctx.matrix,
	}
}

func (ctx *canvasContext2D) restoreState(state canvasDrawState) {
	ctx.fillStyle = state.fillStyle
	ctx.fillStyleObject = state.fillStyleObject
	ctx.fillColor = state.fillColor
	ctx.strokeStyle = state.strokeStyle
	ctx.strokeStyleObject = state.strokeStyleObject
	ctx.strokeColor = state.strokeColor
	ctx.globalAlpha = state.globalAlpha
	ctx.lineWidth = state.lineWidth
	ctx.font = state.font
	ctx.matrix = state.matrix
}

func (ctx *canvasContext2D) resetState() {
	ctx.restoreState(defaultCanvasDrawState())
	ctx.textAlign = "start"
	ctx.textBaseline = "alphabetic"
	ctx.imageSmoothingEnabled = true
	ctx.imageSmoothingQuality = "low"
	ctx.filter = "none"
	ctx.globalCompositeOperation = "source-over"
	ctx.shadowBlur = 0
	ctx.shadowColor = "rgba(0, 0, 0, 0)"
	ctx.shadowOffsetX = 0
	ctx.shadowOffsetY = 0
	ctx.lineCap = "butt"
	ctx.lineJoin = "miter"
	ctx.miterLimit = 10
	ctx.stateStack = nil
	ctx.path = canvasPath{}
}

func canvasFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && math.Abs(v) <= maxCanvasCoordinate
}

func canvasMatrixFinite(m [6]float64) bool {
	for _, v := range m {
		if !canvasFinite(v) {
			return false
		}
	}
	return true
}

func canvasTransformPoint(m [6]float64, x, y float64) canvasPoint {
	return canvasPoint{x: m[0]*x + m[2]*y + m[4], y: m[1]*x + m[3]*y + m[5]}
}

func canvasBitmapFits(width, height int) bool {
	if width <= 0 || height <= 0 || width > maxCanvasBitmapDimension || height > maxCanvasBitmapDimension {
		return false
	}
	return int64(width)*int64(height) <= maxCanvasBitmapPixels
}

func (r *Runtime) setupImageData() {
	prototype := r.vm.NewObject()
	constructor := r.vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to construct 'ImageData': 1 argument required"))
		}
		clampedArrayCtor, hasClampedArrayCtor := r.vm.Get("Uint8ClampedArray").(*goja.Object)
		if source, ok := call.Arguments[0].(*goja.Object); ok && hasClampedArrayCtor && r.vm.InstanceOf(source, clampedArrayCtor) {
			if len(call.Arguments) < 2 {
				panic(r.vm.NewTypeError("Failed to construct 'ImageData': width is required"))
			}
			width := int(call.Arguments[1].ToInteger())
			if width <= 0 {
				panic(r.domError("IndexSizeError", "ImageData width must be positive"))
			}
			length := int(source.Get("length").ToInteger())
			if length <= 0 || length%(width*4) != 0 {
				panic(r.domError("IndexSizeError", "ImageData data length does not match its dimensions"))
			}
			height := length / (width * 4)
			if len(call.Arguments) > 2 && !goja.IsUndefined(call.Arguments[2]) && int(call.Arguments[2].ToInteger()) != height {
				panic(r.domError("IndexSizeError", "ImageData data length does not match its dimensions"))
			}
			return r.newImageData(width, height, source)
		}
		width := int(call.Arguments[0].ToInteger())
		height := 1
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) {
			height = int(call.Arguments[1].ToInteger())
		}
		if width <= 0 || height <= 0 {
			panic(r.domError("IndexSizeError", "ImageData dimensions must be positive"))
		}
		if width > math.MaxInt/4 || height > maxImageDataBytes/(width*4) {
			panic(r.vm.NewTypeError("ImageData dimensions exceed the implementation limit"))
		}
		data := r.newUint8ClampedArray(width * height * 4)
		return r.newImageData(width, height, data)
	}).(*goja.Object)
	_ = constructor.Set("prototype", prototype)
	_ = prototype.Set("constructor", constructor)
	r.defineInterfaceToStringTag("ImageData", prototype)
	r.imageDataProto = prototype
	_ = r.vm.Set("ImageData", constructor)
	if window, ok := r.vm.Get("window").(*goja.Object); ok {
		_ = window.Set("ImageData", constructor)
	}
}

func (r *Runtime) newUint8ClampedArray(length int) *goja.Object {
	if length < 0 || length > maxImageDataBytes {
		panic(r.vm.NewTypeError("ImageData data exceeds the implementation limit"))
	}
	constructor, ok := goja.AssertConstructor(r.vm.Get("Uint8ClampedArray"))
	if !ok {
		panic(r.vm.NewTypeError("Uint8ClampedArray is unavailable"))
	}
	array, err := constructor(nil, r.vm.ToValue(length))
	if err != nil {
		panic(err)
	}
	return array
}

func (r *Runtime) validateImageDataRegion(width, height int) {
	if width <= 0 || height <= 0 || width > math.MaxInt/4 || height > maxImageDataBytes/(width*4) {
		panic(r.domError("IndexSizeError", "ImageData dimensions are invalid or exceed the implementation limit"))
	}
}

func (r *Runtime) newImageData(width, height int, data *goja.Object) *goja.Object {
	r.validateImageDataRegion(width, height)
	if data == nil {
		data = r.newUint8ClampedArray(width * height * 4)
	}
	obj := r.vm.NewObject()
	if r.imageDataProto != nil {
		_ = obj.SetPrototype(r.imageDataProto)
	}
	_ = obj.DefineDataProperty("width", r.vm.ToValue(width), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = obj.DefineDataProperty("height", r.vm.ToValue(height), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = obj.DefineDataProperty("data", data, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	if r.imageDataObjects == nil {
		r.imageDataObjects = make(map[*goja.Object]struct{})
	}
	r.imageDataObjects[obj] = struct{}{}
	return obj
}

func (r *Runtime) CanvasOps(nodeID int) []CanvasOp {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.canvasContexts == nil {
		return nil
	}
	for _, ctx := range r.canvasContexts {
		if ctx.nodeID == nodeID {
			ctx.mu.Lock()
			ops := make([]CanvasOp, len(ctx.ops))
			for i, op := range ctx.ops {
				ops[i] = CanvasOp{Method: op.Method, Args: op.Args}
			}
			ctx.mu.Unlock()
			return ops
		}
	}
	return nil
}

func (r *Runtime) CanvasVisualStamp() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	var stamp uint64
	for nodeID, ctx := range r.canvasContexts {
		if ctx == nil {
			continue
		}
		ctx.mu.Lock()
		width, height, opCount := ctx.width, ctx.height, len(ctx.ops)
		ctx.mu.Unlock()

		value := uint64(uint32(nodeID))<<32 | uint64(uint32(width))
		value ^= uint64(uint32(height)) * 0x9e3779b185ebca87
		value ^= uint64(opCount) * 0xc2b2ae3d27d4eb4f
		value ^= value >> 30
		value *= 0xbf58476d1ce4e5b9
		value ^= value >> 27
		value *= 0x94d049bb133111eb
		value ^= value >> 31
		stamp += value
	}
	return stamp
}

func (r *Runtime) CanvasDimensions(nodeID int) (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.canvasContexts == nil {
		return 0, 0
	}
	for _, ctx := range r.canvasContexts {
		if ctx.nodeID == nodeID {
			ctx.mu.Lock()
			width, height := ctx.width, ctx.height
			ctx.mu.Unlock()
			return width, height
		}
	}
	return 0, 0
}

func (r *Runtime) BindCanvasContext(nodeID int, ctx *canvasContext2D) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.canvasContexts == nil {
		r.canvasContexts = make(map[int]*canvasContext2D)
	}
	ctx.nodeID = nodeID
	r.canvasContexts[nodeID] = ctx
}

func (r *Runtime) SetCanvasBitmap(nodeID int, rgba []byte, w, h int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.canvasContexts == nil {
		return
	}
	ctx, ok := r.canvasContexts[nodeID]
	if !ok || ctx == nil {
		return
	}
	ctx.mu.Lock()
	defer ctx.mu.Unlock()
	ctx.bitmap = make([]byte, len(rgba))
	copy(ctx.bitmap, rgba)
	ctx.bitmapW = w
	ctx.bitmapH = h
}

const (
	defaultCanvasWidth  = 300
	defaultCanvasHeight = 150
)

func canvasNodeDimension(node *dom.Node, attr string, def int) int {
	if v, ok := parseHTMLUnsigned(node.GetAttribute(attr)); ok {
		return int(v)
	}
	return def
}

func isCanvasDimensionAttribute(node *dom.Node, name string) bool {
	if node == nil || node.Data != "canvas" {
		return false
	}
	local := domAttributeLocalName(name)
	return strings.EqualFold(local, "width") || strings.EqualFold(local, "height")
}

func (r *Runtime) resetCanvasForAttribute(node *dom.Node) {
	if node == nil || node.Data != "canvas" {
		return
	}
	width := canvasNodeDimension(node, "width", defaultCanvasWidth)
	height := canvasNodeDimension(node, "height", defaultCanvasHeight)

	r.mu.Lock()
	var ctx *canvasContext2D
	if r.canvasContexts != nil {
		for _, candidate := range r.canvasContexts {
			if candidate != nil && candidate.nodeID == int(node.ID) {
				ctx = candidate
				break
			}
		}
	}
	r.mu.Unlock()
	if ctx == nil {
		return
	}

	ctx.mu.Lock()
	ctx.width, ctx.height = width, height
	ctx.ops = nil
	ctx.bitmap = nil
	ctx.bitmapW, ctx.bitmapH = 0, 0
	ctx.resetState()
	ctx.mu.Unlock()
}

func (r *Runtime) newCanvasContextObject(width, height int, canvas goja.Value) (*canvasContext2D, *goja.Object) {
	ctx := &canvasContext2D{width: width, height: height}
	ctx.resetState()
	obj := r.vm.NewObject()
	ctx.obj = obj
	r.setupCanvasContextObject(obj, ctx, canvas)
	return ctx, obj
}

func (r *Runtime) setupCanvasContextObject(obj *goja.Object, ctx *canvasContext2D, canvas goja.Value) {
	_ = obj.Set("canvas", canvas)
	r.defineCanvasAccessor(obj, "fillStyle", func() goja.Value {
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		if ctx.fillStyleObject != nil {
			return ctx.fillStyleObject
		}
		return r.vm.ToValue(ctx.fillStyle)
	}, func(value goja.Value) {
		r.setCanvasFillStyle(ctx, value)
	})
	r.defineCanvasAccessor(obj, "strokeStyle", func() goja.Value {
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		if ctx.strokeStyleObject != nil {
			return ctx.strokeStyleObject
		}
		return r.vm.ToValue(ctx.strokeStyle)
	}, func(value goja.Value) {
		r.setCanvasStrokeStyle(ctx, value)
	})
	r.defineCanvasAccessor(obj, "globalAlpha", func() goja.Value {
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		return r.vm.ToValue(ctx.globalAlpha)
	}, func(value goja.Value) {
		alpha := value.ToFloat()
		if !canvasFinite(alpha) || alpha < 0 || alpha > 1 {
			return
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		ctx.globalAlpha = alpha
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "globalAlpha", Args: []interface{}{alpha}})
	})
	r.defineCanvasAccessor(obj, "lineWidth", func() goja.Value {
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		return r.vm.ToValue(ctx.lineWidth)
	}, func(value goja.Value) {
		width := value.ToFloat()
		if !canvasFinite(width) || width <= 0 {
			return
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		ctx.lineWidth = width
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "lineWidth", Args: []interface{}{width}})
	})
	r.defineCanvasAccessor(obj, "font", func() goja.Value {
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		return r.vm.ToValue(ctx.font)
	}, func(value goja.Value) {
		font := value.String()
		if !canvasFinite(float64(len(font))) || len(font) > 4096 {
			return
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		ctx.font = font
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "font", Args: []interface{}{font}})
	})
	r.defineCanvasAccessor(obj, "textAlign", func() goja.Value {
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		return r.vm.ToValue(ctx.textAlign)
	}, func(value goja.Value) {
		ctx.mu.Lock()
		ctx.textAlign = value.String()
		ctx.mu.Unlock()
	})
	r.defineCanvasAccessor(obj, "textBaseline", func() goja.Value {
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		return r.vm.ToValue(ctx.textBaseline)
	}, func(value goja.Value) {
		ctx.mu.Lock()
		ctx.textBaseline = value.String()
		ctx.mu.Unlock()
	})
	_ = obj.Set("imageSmoothingEnabled", true)
	_ = obj.Set("imageSmoothingQuality", "low")
	_ = obj.Set("filter", "none")
	_ = obj.Set("globalCompositeOperation", "source-over")
	_ = obj.Set("shadowBlur", 0.0)
	_ = obj.Set("shadowColor", "rgba(0, 0, 0, 0)")
	_ = obj.Set("shadowOffsetX", 0.0)
	_ = obj.Set("shadowOffsetY", 0.0)
	_ = obj.Set("lineCap", "butt")
	_ = obj.Set("lineJoin", "miter")
	_ = obj.Set("miterLimit", 10.0)
	_ = obj.Set("lineDashOffset", 0.0)
	r.setupCanvasContextMethods(obj, ctx)
}

func (r *Runtime) defineCanvasAccessor(obj *goja.Object, name string, get func() goja.Value, set func(goja.Value)) {
	_ = obj.DefineAccessorProperty(name, r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return get()
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			set(call.Arguments[0])
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) setCanvasFillStyle(ctx *canvasContext2D, value goja.Value) {
	style, object, rgba, ok := r.canvasStyleValue(value)
	if !ok {
		return
	}
	ctx.mu.Lock()
	defer ctx.mu.Unlock()
	ctx.fillStyle = style
	ctx.fillStyleObject = object
	ctx.fillColor = rgba
	args := []interface{}{float64(rgba[0]), float64(rgba[1]), float64(rgba[2]), float64(rgba[3])}
	if object != nil {
		args = []interface{}{"unsupported"}
	}
	r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "fillStyle", Args: args})
}

func (r *Runtime) setCanvasStrokeStyle(ctx *canvasContext2D, value goja.Value) {
	style, object, rgba, ok := r.canvasStyleValue(value)
	if !ok {
		return
	}
	ctx.mu.Lock()
	defer ctx.mu.Unlock()
	ctx.strokeStyle = style
	ctx.strokeStyleObject = object
	ctx.strokeColor = rgba
	args := []interface{}{float64(rgba[0]), float64(rgba[1]), float64(rgba[2]), float64(rgba[3])}
	if object != nil {
		args = []interface{}{"unsupported"}
	}
	r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "strokeStyle", Args: args})
}

func (r *Runtime) canvasStyleValue(value goja.Value) (string, *goja.Object, [4]uint8, bool) {
	if object, ok := value.(*goja.Object); ok {
		if gradient := object.Get("__is_gradient__"); gradient != nil && gradient.ToBoolean() {
			return "", object, [4]uint8{}, true
		}
		if pattern := object.Get("__is_pattern__"); pattern != nil && pattern.ToBoolean() {
			return "", object, [4]uint8{}, true
		}
	}
	style := value.String()
	parsed, ok := css.ParseColor(style)
	if !ok {
		return "", nil, [4]uint8{}, false
	}
	return style, nil, [4]uint8{parsed.R, parsed.G, parsed.B, parsed.A}, true
}

func (r *Runtime) canvasGradientEncoding(object *goja.Object) ([]float64, bool) {
	if object == nil {
		return nil, false
	}
	if marker := object.Get("__is_gradient__"); marker == nil || !marker.ToBoolean() {
		return nil, false
	}
	snapshot := object.Get("__gradient_snapshot__")
	if snapshot == nil || goja.IsUndefined(snapshot) {
		return []float64{1, 0, 0, 0, 0, 0}, true
	}
	fn, ok := goja.AssertFunction(snapshot)
	if !ok {
		return []float64{1, 0, 0, 0, 0, 0}, true
	}
	result, err := fn(object)
	if err != nil || result == nil || goja.IsUndefined(result) {
		return []float64{1, 0, 0, 0, 0, 0}, true
	}
	switch exported := result.Export().(type) {
	case []float64:
		out := make([]float64, len(exported))
		copy(out, exported)
		return out, true
	case []interface{}:
		out := make([]float64, 0, len(exported))
		for _, value := range exported {
			switch number := value.(type) {
			case float64:
				out = append(out, number)
			case int64:
				out = append(out, float64(number))
			case int:
				out = append(out, float64(number))
			default:
				out = append(out, 0)
			}
		}
		return out, true
	}
	return []float64{1, 0, 0, 0, 0, 0}, true
}

func (r *Runtime) canvasPaintGradient(object *goja.Object, method string) []float64 {
	if object == nil {
		return nil
	}
	if marker := object.Get("__is_pattern__"); marker != nil && marker.ToBoolean() {
		r.unsupportedCanvasMethod(method)
	}
	encoding, ok := r.canvasGradientEncoding(object)
	if !ok {
		r.unsupportedCanvasMethod(method)
	}
	if len(encoding) > 0 && encoding[0] == 3 {
		r.unsupportedCanvasMethod(method)
	}
	return encoding
}

func (r *Runtime) appendCanvasOpLocked(ctx *canvasContext2D, op canvasDrawOp) {
	if len(ctx.ops) >= maxCanvasOps {
		panic(r.vm.NewTypeError("Canvas operation limit exceeded"))
	}
	ctx.ops = append(ctx.ops, op)
}

func (r *Runtime) appendCanvasOpsLocked(ctx *canvasContext2D, ops ...canvasDrawOp) {
	if len(ops) > maxCanvasOps-len(ctx.ops) {
		panic(r.vm.NewTypeError("Canvas operation limit exceeded"))
	}
	ctx.ops = append(ctx.ops, ops...)
}

func canvasRoundRectRadius(call goja.FunctionCall, index int) (float64, bool) {
	if index >= len(call.Arguments) {
		return 0, true
	}
	radius := call.Arguments[index].ToFloat()
	if values, ok := call.Arguments[index].Export().([]interface{}); ok {
		if len(values) == 0 {
			return 0, true
		}
		switch value := values[0].(type) {
		case float64:
			radius = value
		case int64:
			radius = float64(value)
		default:
			return 0, false
		}
	}
	if !canvasFinite(radius) {
		return 0, false
	}
	if radius < 0 {
		radius = 0
	}
	return radius, true
}

func parseCanvasFloatArgs(call goja.FunctionCall, count int) ([]float64, bool) {
	args := make([]float64, count)
	for i := range args {
		if i < len(call.Arguments) {
			args[i] = call.Arguments[i].ToFloat()
		}
		if !canvasFinite(args[i]) {
			return nil, false
		}
	}
	return args, true
}

func (r *Runtime) jsGetContext(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 1 {
		return goja.Null()
	}
	contextType := call.Arguments[0].String()
	if contextType != "2d" {
		return goja.Null()
	}

	thisObj, ok := call.This.(*goja.Object)
	if !ok {
		return goja.Null()
	}
	nidVal := thisObj.Get("__nid__")
	if nidVal == nil || goja.IsUndefined(nidVal) {
		return goja.Null()
	}
	nodeID := int(nidVal.ToInteger())

	r.mu.Lock()
	node := r.nodeRegistry[nodeID]
	r.mu.Unlock()
	if node == nil || node.Data != "canvas" {
		return goja.Null()
	}

	r.mu.Lock()
	if ctx, exists := r.canvasContexts[nodeID]; exists {
		obj := ctx.obj
		r.mu.Unlock()
		if obj != nil {
			return obj
		}
		return goja.Null()
	}
	if node.ID != 0 {
		if ctx, exists := r.canvasContexts[int(node.ID)]; exists {
			obj := ctx.obj
			r.mu.Unlock()
			if obj != nil {
				return obj
			}
			return goja.Null()
		}
	}
	r.mu.Unlock()

	width := canvasNodeDimension(node, "width", defaultCanvasWidth)
	height := canvasNodeDimension(node, "height", defaultCanvasHeight)
	ctx, obj := r.newCanvasContextObject(width, height, call.This)

	r.BindCanvasContext(nodeID, ctx)
	if node.ID != 0 && int(node.ID) != nodeID {
		r.BindCanvasContext(int(node.ID), ctx)
	}
	return obj
}

func (r *Runtime) jsCanvasToDataURL(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || node.Data != "canvas" {
		panic(r.vm.NewTypeError("Failed to execute 'toDataURL' on 'HTMLCanvasElement': Illegal invocation"))
	}
	typ := "image/png"
	if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
		typ = strings.ToLower(call.Arguments[0].String())
	}
	quality := 0.92
	if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) {
		if q := call.Arguments[1].ToFloat(); !math.IsNaN(q) {
			quality = math.Max(0, math.Min(1, q))
		}
	}
	width, height := canvasNodeDimension(node, "width", defaultCanvasWidth), canvasNodeDimension(node, "height", defaultCanvasHeight)
	var pixels []byte
	thisObj, _ := call.This.(*goja.Object)
	r.mu.Lock()
	var ctx *canvasContext2D
	if thisObj != nil {
		if nidVal := thisObj.Get("__nid__"); nidVal != nil && !goja.IsUndefined(nidVal) {
			ctx = r.canvasContexts[int(nidVal.ToInteger())]
		}
	}
	if ctx == nil && r.canvasContexts != nil {
		ctx = r.canvasContexts[int(node.ID)]
	}
	r.mu.Unlock()
	if ctx != nil {
		ctx.mu.Lock()
		width, height = ctx.width, ctx.height
		if canvasBitmapFits(width, height) {
			pixels = make([]byte, width*height*4)
			replayCanvasPixels(pixels, width, height, ctx.ops)
			ctx.bitmap = append([]byte(nil), pixels...)
			ctx.bitmapW, ctx.bitmapH = width, height
		}
		ctx.mu.Unlock()
	}
	if width <= 0 || height <= 0 {
		return r.vm.ToValue("data:,")
	}
	if !canvasBitmapFits(width, height) {
		return r.vm.ToValue("data:,")
	}
	if pixels == nil {
		pixels = make([]byte, width*height*4)
	}
	img := &image.NRGBA{Pix: pixels, Stride: width * 4, Rect: image.Rect(0, 0, width, height)}
	var buf bytes.Buffer
	switch typ {
	case "image/jpeg":
		jpegQuality := int(math.Round(quality * 100))
		if jpegQuality < 1 {
			jpegQuality = 1
		}
		if jpegQuality > 100 {
			jpegQuality = 100
		}
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality}); err != nil {
			return r.vm.ToValue("data:,")
		}
		return r.vm.ToValue("data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()))
	default:
		if err := png.Encode(&buf, img); err != nil {
			return r.vm.ToValue("data:,")
		}
		return r.vm.ToValue("data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()))
	}
}

func (r *Runtime) unsupportedCanvasMethod(name string) {
	panic(r.domError("NotSupportedError", "CanvasRenderingContext2D."+name+" is not supported"))
}

func (r *Runtime) setupCanvasContextMethods(obj *goja.Object, ctx *canvasContext2D) {
	r.setupCanvasContextPathMethods(obj, ctx)
	r.setupCanvasContextTextMethods(obj, ctx)
	r.setupCanvasContextGradientStateMethods(obj, ctx)
	r.setupCanvasContextImageDataMethods(obj, ctx)
}

func (r *Runtime) setupCanvas() {
	r.setupImageData()
	constructor := func(call goja.ConstructorCall) *goja.Object {
		width, height := defaultCanvasWidth, defaultCanvasHeight
		if len(call.Arguments) >= 1 {
			width = int(call.Arguments[0].ToInteger())
		}
		if len(call.Arguments) >= 2 {
			height = int(call.Arguments[1].ToInteger())
		}
		if width < 0 {
			width = 0
		}
		if height < 0 {
			height = 0
		}
		_, obj := r.newCanvasContextObject(width, height, goja.Null())
		return obj
	}
	ctor := r.vm.ToValue(constructor)
	_ = r.vm.Set("CanvasRenderingContext2D", ctor)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("CanvasRenderingContext2D", ctor)
		}
	}
	r.setupPath2D()
	r.setupCanvasGradient()
	r.setupCanvasPattern()
}

func (r *Runtime) setupCanvasContextPathMethods(obj *goja.Object, ctx *canvasContext2D) {
	_ = obj.Set("fillRect", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 4)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		gradient := r.canvasPaintGradient(ctx.fillStyleObject, "fillRect with a gradient or pattern")
		path := canvasPath{subpaths: []canvasSubpath{{points: canvasRectPoints(args[0], args[1], args[2], args[3]), closed: true}}}
		path.transform(ctx.matrix)
		r.appendCanvasOpsLocked(ctx,
			canvasDrawOp{Method: "fillRect", Args: []interface{}{args[0], args[1], args[2], args[3]}},
			canvasDrawOp{Method: canvasPaintMethod, Args: r.canvasPaintArgs("fill", path, "nonzero", ctx.fillColor, ctx.globalAlpha, ctx.matrix, ctx.font, ctx.lineWidth, gradient)},
		)
		return goja.Undefined()
	})

	_ = obj.Set("strokeRect", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 4)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		gradient := r.canvasPaintGradient(ctx.strokeStyleObject, "strokeRect with a gradient or pattern")
		path := canvasPath{subpaths: []canvasSubpath{{points: canvasRectPoints(args[0], args[1], args[2], args[3]), closed: true}}}
		outline := canvasStrokePath(path, ctx.lineWidth, ctx.matrix)
		r.appendCanvasOpsLocked(ctx,
			canvasDrawOp{Method: "strokeRect", Args: []interface{}{args[0], args[1], args[2], args[3]}},
			canvasDrawOp{Method: canvasPaintMethod, Args: r.canvasPaintArgs("fill", outline, "nonzero", ctx.strokeColor, ctx.globalAlpha, ctx.matrix, ctx.font, ctx.lineWidth, gradient)},
		)
		return goja.Undefined()
	})

	_ = obj.Set("clearRect", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 4)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		path := canvasPath{subpaths: []canvasSubpath{{points: canvasRectPoints(args[0], args[1], args[2], args[3]), closed: true}}}
		path.transform(ctx.matrix)
		r.appendCanvasOpsLocked(ctx,
			canvasDrawOp{Method: "clearRect", Args: []interface{}{args[0], args[1], args[2], args[3]}},
			canvasDrawOp{Method: canvasPaintMethod, Args: r.canvasPaintArgs("clear", path, "nonzero", [4]uint8{}, 1, ctx.matrix, ctx.font, ctx.lineWidth, nil)},
		)
		return goja.Undefined()
	})

	_ = obj.Set("beginPath", func(call goja.FunctionCall) goja.Value {
		ctx.mu.Lock()
		ctx.path = canvasPath{}
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "beginPath"})
		ctx.mu.Unlock()
		return goja.Undefined()
	})

	_ = obj.Set("closePath", func(call goja.FunctionCall) goja.Value {
		ctx.mu.Lock()
		ctx.path.close()
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "closePath"})
		ctx.mu.Unlock()
		return goja.Undefined()
	})

	_ = obj.Set("moveTo", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 2)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		ctx.path.move(canvasTransformPoint(ctx.matrix, args[0], args[1]))
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "moveTo", Args: []interface{}{args[0], args[1]}})
		ctx.mu.Unlock()
		return goja.Undefined()
	})

	_ = obj.Set("lineTo", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 2)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		ctx.path.line(canvasTransformPoint(ctx.matrix, args[0], args[1]))
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "lineTo", Args: []interface{}{args[0], args[1]}})
		ctx.mu.Unlock()
		return goja.Undefined()
	})

	_ = obj.Set("arc", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 6)
		if !ok {
			return goja.Undefined()
		}
		if args[2] < 0 {
			panic(r.domError("IndexSizeError", "Canvas arc radius must not be negative"))
		}
		counterclockwise := false
		if len(call.Arguments) >= 6 {
			counterclockwise = call.Arguments[5].ToBoolean()
		}
		ctx.mu.Lock()
		ctx.path.arc(args[0], args[1], args[2], args[3], args[4], counterclockwise, ctx.matrix)
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "arc", Args: []interface{}{args[0], args[1], args[2], args[3], args[4], counterclockwise}})
		ctx.mu.Unlock()
		return goja.Undefined()
	})

	_ = obj.Set("rect", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 4)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		ctx.path.rect(canvasRectPoints(args[0], args[1], args[2], args[3]), ctx.matrix)
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "rect", Args: []interface{}{args[0], args[1], args[2], args[3]}})
		ctx.mu.Unlock()
		return goja.Undefined()
	})

	_ = obj.Set("roundRect", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 4)
		if !ok {
			return goja.Undefined()
		}
		radius, ok := canvasRoundRectRadius(call, 4)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		ctx.path.roundRect(args[0], args[1], args[2], args[3], []float64{radius}, ctx.matrix)
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "roundRect", Args: []interface{}{args[0], args[1], args[2], args[3], radius}})
		ctx.mu.Unlock()
		return goja.Undefined()
	})

	_ = obj.Set("bezierCurveTo", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 6)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		ctx.path.bezier(args, ctx.matrix)
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "bezierCurveTo", Args: []interface{}{args[0], args[1], args[2], args[3], args[4], args[5]}})
		ctx.mu.Unlock()
		return goja.Undefined()
	})

	_ = obj.Set("quadraticCurveTo", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 4)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		ctx.path.quadratic(args, ctx.matrix)
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "quadraticCurveTo", Args: []interface{}{args[0], args[1], args[2], args[3]}})
		ctx.mu.Unlock()
		return goja.Undefined()
	})

	_ = obj.Set("ellipse", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 8)
		if !ok {
			return goja.Undefined()
		}
		if args[2] < 0 || args[3] < 0 {
			panic(r.domError("IndexSizeError", "Canvas ellipse radii must not be negative"))
		}
		counterclockwise := false
		if len(call.Arguments) >= 8 {
			counterclockwise = call.Arguments[7].ToBoolean()
		}
		ctx.mu.Lock()
		ctx.path.ellipse(args, counterclockwise, ctx.matrix)
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "ellipse", Args: []interface{}{args[0], args[1], args[2], args[3], args[4], args[5], args[6], counterclockwise}})
		ctx.mu.Unlock()
		return goja.Undefined()
	})

	_ = obj.Set("fill", func(call goja.FunctionCall) goja.Value {
		pathOps, rule := r.canvasPathArgument(call)
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		gradient := r.canvasPaintGradient(ctx.fillStyleObject, "fill with a gradient or pattern")
		path := ctx.path
		if pathOps != nil {
			path = canvasPathFromOps(pathOps, ctx.matrix)
		}
		ops := make([]canvasDrawOp, 0, len(pathOps)+2)
		ops = append(ops, pathOps...)
		ops = append(ops, canvasDrawOp{Method: "fill", Args: []interface{}{rule}})
		if len(path.subpaths) > 0 {
			ops = append(ops, canvasDrawOp{Method: canvasPaintMethod, Args: r.canvasPaintArgs("fill", path, rule, ctx.fillColor, ctx.globalAlpha, ctx.matrix, ctx.font, ctx.lineWidth, gradient)})
		}
		r.appendCanvasOpsLocked(ctx, ops...)
		return goja.Undefined()
	})

	_ = obj.Set("stroke", func(call goja.FunctionCall) goja.Value {
		pathOps, _ := r.canvasPathArgument(call)
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		gradient := r.canvasPaintGradient(ctx.strokeStyleObject, "stroke with a gradient or pattern")
		path := ctx.path
		if pathOps != nil {
			path = canvasPathFromOps(pathOps, ctx.matrix)
		}
		outline := canvasStrokePath(path, ctx.lineWidth, ctx.matrix)
		ops := make([]canvasDrawOp, 0, len(pathOps)+2)
		ops = append(ops, pathOps...)
		ops = append(ops, canvasDrawOp{Method: "stroke"})
		if len(outline.subpaths) > 0 {
			ops = append(ops, canvasDrawOp{Method: canvasPaintMethod, Args: r.canvasPaintArgs("fill", outline, "nonzero", ctx.strokeColor, ctx.globalAlpha, ctx.matrix, ctx.font, ctx.lineWidth, gradient)})
		}
		r.appendCanvasOpsLocked(ctx, ops...)
		return goja.Undefined()
	})

}

func (r *Runtime) setupCanvasContextTextMethods(obj *goja.Object, ctx *canvasContext2D) {
	_ = obj.Set("clip", func(call goja.FunctionCall) goja.Value {
		pathOps, rule := r.canvasPathArgument(call)
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		path := ctx.path
		if pathOps != nil {
			path = canvasPathFromOps(pathOps, ctx.matrix)
		}
		ops := make([]canvasDrawOp, 0, len(pathOps)+2)
		ops = append(ops, pathOps...)
		ops = append(ops, canvasDrawOp{Method: "clip", Args: []interface{}{rule}})
		if len(path.subpaths) > 0 {
			ops = append(ops, canvasDrawOp{Method: canvasPaintMethod, Args: r.canvasPaintArgs("clip", path, rule, [4]uint8{}, 1, ctx.matrix, ctx.font, ctx.lineWidth, nil)})
		}
		r.appendCanvasOpsLocked(ctx, ops...)
		return goja.Undefined()
	})

	_ = obj.Set("fillText", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 3 {
			return goja.Undefined()
		}
		text := call.Arguments[0].String()
		x := call.Arguments[1].ToFloat()
		y := call.Arguments[2].ToFloat()
		if !canvasFinite(x) || !canvasFinite(y) {
			return goja.Undefined()
		}
		maxWidth := 0.0
		if len(call.Arguments) >= 4 && !goja.IsUndefined(call.Arguments[3]) {
			if candidate := call.Arguments[3].ToFloat(); canvasFinite(candidate) && candidate > 0 {
				maxWidth = candidate
			}
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		gradient := r.canvasPaintGradient(ctx.fillStyleObject, "fillText with a gradient or pattern")
		paintArgs := r.canvasPaintArgs("fillText", canvasPath{}, "nonzero", ctx.fillColor, ctx.globalAlpha, ctx.matrix, ctx.font, ctx.lineWidth, gradient)
		paintArgs = append(paintArgs, text, x, y, maxWidth, ctx.textAlign, ctx.textBaseline, false)
		r.appendCanvasOpsLocked(ctx,
			canvasDrawOp{Method: "fillText", Args: []interface{}{text, x, y, maxWidth}},
			canvasDrawOp{Method: canvasPaintMethod, Args: paintArgs},
		)
		return goja.Undefined()
	})
	_ = obj.Set("strokeText", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 3 {
			return goja.Undefined()
		}
		text := call.Arguments[0].String()
		x := call.Arguments[1].ToFloat()
		y := call.Arguments[2].ToFloat()
		if !canvasFinite(x) || !canvasFinite(y) {
			return goja.Undefined()
		}
		maxWidth := 0.0
		if len(call.Arguments) >= 4 && !goja.IsUndefined(call.Arguments[3]) {
			if candidate := call.Arguments[3].ToFloat(); canvasFinite(candidate) && candidate > 0 {
				maxWidth = candidate
			}
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		gradient := r.canvasPaintGradient(ctx.strokeStyleObject, "strokeText with a gradient or pattern")
		paintArgs := r.canvasPaintArgs("strokeText", canvasPath{}, "nonzero", ctx.strokeColor, ctx.globalAlpha, ctx.matrix, ctx.font, ctx.lineWidth, gradient)
		paintArgs = append(paintArgs, text, x, y, maxWidth, ctx.textAlign, ctx.textBaseline, true)
		r.appendCanvasOpsLocked(ctx,
			canvasDrawOp{Method: "strokeText", Args: []interface{}{text, x, y, maxWidth}},
			canvasDrawOp{Method: canvasPaintMethod, Args: paintArgs},
		)
		return goja.Undefined()
	})

	_ = obj.Set("measureText", func(call goja.FunctionCall) goja.Value {
		text := ""
		if len(call.Arguments) >= 1 {
			text = call.Arguments[0].String()
		}
		fontString := "10px sans-serif"
		if fontVal := obj.Get("font"); fontVal != nil && !goja.IsUndefined(fontVal) {
			fontString = fontVal.String()
		}
		spec := parseCanvasFont(fontString)
		fontSize := spec.size
		width := float64(len([]rune(text))) * (fontSize * 0.6)
		ascent := fontSize * 0.8
		descent := fontSize * 0.2
		face, customOK := r.canvasCustomFace(spec)
		if !customOK {
			face, _ = canvasFontFace(spec)
		}
		if face != nil {
			width = float64(font.MeasureString(face, text)) / 64
			metrics := face.Metrics()
			ascent = float64(metrics.Ascent) / 64
			descent = float64(metrics.Descent) / 64
			if ascent <= 0 {
				ascent = fontSize * 0.8
			}
			if descent < 0 {
				descent = fontSize * 0.2
			}
			_ = face.Close()
		}
		res := r.vm.NewObject()
		_ = res.Set("width", width)
		align := "start"
		if alignVal := obj.Get("textAlign"); alignVal != nil && !goja.IsUndefined(alignVal) {
			align = strings.ToLower(alignVal.String())
		}
		var left, right float64
		switch align {
		case "center":
			left = -width / 2.0
			right = width / 2.0
		case "right", "end":
			left = -width
			right = 0.0
		default:
			left = 0.0
			right = width
		}
		_ = res.Set("actualBoundingBoxAscent", ascent)
		_ = res.Set("actualBoundingBoxDescent", descent)
		_ = res.Set("fontBoundingBoxAscent", ascent)
		_ = res.Set("fontBoundingBoxDescent", descent)
		_ = res.Set("actualBoundingBoxLeft", left)
		_ = res.Set("actualBoundingBoxRight", right)
		_ = res.Set("emHeightAscent", ascent)
		_ = res.Set("emHeightDescent", descent)
		_ = res.Set("alphabeticBaseline", 0.0)
		return res
	})

}

func (r *Runtime) setupCanvasContextGradientStateMethods(obj *goja.Object, ctx *canvasContext2D) {
	_ = obj.Set("createLinearGradient", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 4)
		if !ok {
			return goja.Null()
		}
		return r.newCanvasGradient("linear", args)
	})
	_ = obj.Set("createRadialGradient", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 6)
		if !ok {
			return goja.Null()
		}
		return r.newCanvasGradient("radial", args)
	})
	_ = obj.Set("createConicGradient", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 4)
		if !ok {
			return goja.Null()
		}
		return r.newCanvasGradient("conic", args)
	})
	_ = obj.Set("createPattern", func(call goja.FunctionCall) goja.Value {
		repetition := "repeat"
		if len(call.Arguments) >= 2 {
			repetition = strings.ToLower(call.Arguments[1].String())
		}
		var imageObj interface{}
		if len(call.Arguments) >= 1 {
			imageObj = call.Arguments[0].Export()
		}
		return r.newCanvasPattern(imageObj, repetition)
	})

	_ = obj.Set("save", func(call goja.FunctionCall) goja.Value {
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		if len(ctx.stateStack) >= maxCanvasStateStack {
			panic(r.vm.NewTypeError("Canvas state stack limit exceeded"))
		}
		ctx.stateStack = append(ctx.stateStack, ctx.snapshotState())
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "save"})
		return goja.Undefined()
	})
	_ = obj.Set("restore", func(call goja.FunctionCall) goja.Value {
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		if len(ctx.stateStack) > 0 {
			last := len(ctx.stateStack) - 1
			ctx.restoreState(ctx.stateStack[last])
			ctx.stateStack = ctx.stateStack[:last]
		}
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "restore"})
		return goja.Undefined()
	})
	_ = obj.Set("translate", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 2)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		m := ctx.matrix
		next := m
		next[4] = m[0]*args[0] + m[2]*args[1] + m[4]
		next[5] = m[1]*args[0] + m[3]*args[1] + m[5]
		if canvasMatrixFinite(next) {
			ctx.matrix = next
			r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "translate", Args: []interface{}{args[0], args[1]}})
		}
		return goja.Undefined()
	})
	_ = obj.Set("rotate", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 1)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		m := ctx.matrix
		sin, cos := math.Sin(args[0]), math.Cos(args[0])
		next := [6]float64{
			m[0]*cos + m[2]*sin,
			m[1]*cos + m[3]*sin,
			-m[0]*sin + m[2]*cos,
			-m[1]*sin + m[3]*cos,
			m[4], m[5],
		}
		if canvasMatrixFinite(next) {
			ctx.matrix = next
			r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "rotate", Args: []interface{}{args[0]}})
		}
		return goja.Undefined()
	})
	_ = obj.Set("scale", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 2)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		m := ctx.matrix
		next := [6]float64{m[0] * args[0], m[1] * args[0], m[2] * args[1], m[3] * args[1], m[4], m[5]}
		if canvasMatrixFinite(next) {
			ctx.matrix = next
			r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "scale", Args: []interface{}{args[0], args[1]}})
		}
		return goja.Undefined()
	})
	_ = obj.Set("transform", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 6)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		m := ctx.matrix
		next := [6]float64{
			m[0]*args[0] + m[2]*args[1],
			m[1]*args[0] + m[3]*args[1],
			m[0]*args[2] + m[2]*args[3],
			m[1]*args[2] + m[3]*args[3],
			m[0]*args[4] + m[2]*args[5] + m[4],
			m[1]*args[4] + m[3]*args[5] + m[5],
		}
		if canvasMatrixFinite(next) {
			ctx.matrix = next
			r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "transform", Args: []interface{}{args[0], args[1], args[2], args[3], args[4], args[5]}})
		}
		return goja.Undefined()
	})
	_ = obj.Set("setTransform", func(call goja.FunctionCall) goja.Value {
		args, ok := parseCanvasFloatArgs(call, 6)
		if !ok {
			return goja.Undefined()
		}
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		next := [6]float64{args[0], args[1], args[2], args[3], args[4], args[5]}
		ctx.matrix = next
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "setTransform", Args: []interface{}{args[0], args[1], args[2], args[3], args[4], args[5]}})
		return goja.Undefined()
	})
	_ = obj.Set("resetTransform", func(call goja.FunctionCall) goja.Value {
		ctx.mu.Lock()
		ctx.matrix = [6]float64{1, 0, 0, 1, 0, 0}
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "resetTransform"})
		ctx.mu.Unlock()
		return goja.Undefined()
	})

	_ = obj.Set("reset", func(call goja.FunctionCall) goja.Value {
		ctx.mu.Lock()
		ctx.resetState()
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "reset"})
		ctx.mu.Unlock()
		_ = obj.Set("imageSmoothingEnabled", true)
		_ = obj.Set("imageSmoothingQuality", "low")
		_ = obj.Set("filter", "none")
		_ = obj.Set("globalCompositeOperation", "source-over")
		_ = obj.Set("shadowBlur", 0.0)
		_ = obj.Set("shadowColor", "rgba(0, 0, 0, 0)")
		_ = obj.Set("shadowOffsetX", 0.0)
		_ = obj.Set("shadowOffsetY", 0.0)
		_ = obj.Set("lineCap", "butt")
		_ = obj.Set("lineJoin", "miter")
		_ = obj.Set("miterLimit", 10.0)
		_ = obj.Set("lineDashOffset", 0.0)
		return goja.Undefined()
	})

}

func (r *Runtime) setupCanvasContextImageDataMethods(obj *goja.Object, ctx *canvasContext2D) {
	var lineDash []float64
	_ = obj.Set("setLineDash", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			if arr, ok := call.Arguments[0].Export().([]interface{}); ok {
				lineDash = make([]float64, 0, len(arr))
				for _, v := range arr {
					switch n := v.(type) {
					case int64:
						if canvasFinite(float64(n)) && n >= 0 {
							lineDash = append(lineDash, float64(n))
						}
					case float64:
						if canvasFinite(n) && n >= 0 {
							lineDash = append(lineDash, n)
						}
					}
				}
			}
		}
		return goja.Undefined()
	})
	_ = obj.Set("getLineDash", func(call goja.FunctionCall) goja.Value {
		res := make([]float64, len(lineDash))
		copy(res, lineDash)
		return r.vm.ToValue(res)
	})

	_ = obj.Set("drawImage", func(call goja.FunctionCall) goja.Value {
		r.unsupportedCanvasMethod("drawImage")
		return goja.Undefined()
	})
	_ = obj.Set("createImageData", func(call goja.FunctionCall) goja.Value {
		w, h := 1, 1
		if len(call.Arguments) >= 2 {
			w = int(call.Arguments[0].ToInteger())
			h = int(call.Arguments[1].ToInteger())
		} else if len(call.Arguments) == 1 {
			if o, ok := call.Arguments[0].(*goja.Object); ok {
				if wv := o.Get("width"); wv != nil {
					w = int(wv.ToInteger())
				}
				if hv := o.Get("height"); hv != nil {
					h = int(hv.ToInteger())
				}
			}
		}
		if w <= 0 {
			w = 1
		}
		if h <= 0 {
			h = 1
		}
		return r.newImageData(w, h, nil)
	})
	_ = obj.Set("getImageData", func(call goja.FunctionCall) goja.Value {
		args := parseIntArgs(call, 0, 0, 0, 0)
		x, y, w, h := args[0], args[1], args[2], args[3]
		if w <= 0 {
			w = 1
		}
		if h <= 0 {
			h = 1
		}
		r.validateImageDataRegion(w, h)
		data := make([]byte, w*h*4)
		ctx.mu.Lock()
		width, height := ctx.width, ctx.height
		var bitmap []byte
		if canvasBitmapFits(width, height) {
			bitmap = make([]byte, width*height*4)
			replayCanvasPixels(bitmap, width, height, ctx.ops)
			ctx.bitmap = bitmap
			ctx.bitmapW, ctx.bitmapH = width, height
			copyCanvasRegion(data, w, h, x, y, bitmap, width, height)
		}
		ctx.mu.Unlock()
		imgData := r.newImageData(w, h, nil)
		pixels := imgData.Get("data").ToObject(r.vm)
		for index, value := range data {
			_ = pixels.Set(strconv.Itoa(index), value)
		}
		return imgData
	})
	_ = obj.Set("putImageData", func(call goja.FunctionCall) goja.Value {
		ctx.mu.Lock()
		r.appendCanvasOpLocked(ctx, canvasDrawOp{Method: "putImageData"})
		ctx.mu.Unlock()
		return goja.Undefined()
	})
}
