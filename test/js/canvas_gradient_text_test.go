package js_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/js"
)

func canvasFrameBitmap(t *testing.T, r *js.Runtime, canvasID int) *frame.Bitmap {
	t.Helper()
	ops := r.CanvasOps(canvasID)
	frameOps := make([]frame.CanvasOp, len(ops))
	for i, op := range ops {
		frameOps[i] = frame.CanvasOp{Method: op.Method, Args: op.Args}
	}
	bitmap := frame.NewBitmap(96, 96)
	frame.ReplayCanvasOps(bitmap, frameOps, 96, 96)
	return bitmap
}

func TestCanvasLinearGradientFillPixels(t *testing.T) {
	r, canvas := safeCanvasRuntime(t)
	gotValue, err := r.Evaluate(`(function(){
		var ctx = document.querySelector('canvas').getContext('2d', { willReadFrequently: true });
		var out = {};
		var pixel = function(name, x, y) { out[name] = Array.from(ctx.getImageData(x, y, 1, 1).data); };
		var gradient = ctx.createLinearGradient(0, 0, 90, 0);
		gradient.addColorStop(0, '#000000');
		gradient.addColorStop(1, '#ffffff');
		ctx.fillStyle = gradient;
		ctx.fillRect(0, 0, 90, 20);
		pixel('first', 0, 10);
		pixel('middle', 45, 10);
		pixel('last', 89, 10);
		pixel('outside', 90, 10);
		ctx.reset();
		ctx.globalAlpha = 0.5;
		var pathGradient = ctx.createLinearGradient(0, 40, 90, 40);
		pathGradient.addColorStop(0, '#ff0000');
		pathGradient.addColorStop(1, '#0000ff');
		ctx.fillStyle = pathGradient;
		ctx.beginPath();
		ctx.rect(0, 40, 90, 10);
		ctx.fill();
		pixel('pathMiddle', 45, 45);
		ctx.globalAlpha = 1;
		ctx.strokeStyle = pathGradient;
		ctx.lineWidth = 2;
		ctx.beginPath();
		ctx.moveTo(0, 60);
		ctx.lineTo(90, 60);
		ctx.stroke();
		pixel('strokeMiddle', 45, 60);
		return JSON.stringify(out);
	})()`)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	var got map[string][]int
	if err := json.Unmarshal([]byte(gotValue), &got); err != nil {
		t.Fatalf("decode pixels: %v", err)
	}
	if pixel := got["first"]; pixel[3] != 255 || pixel[0] > 16 || pixel[1] > 16 || pixel[2] > 16 {
		t.Errorf("first = %v, want near black opaque", pixel)
	}
	if pixel := got["middle"]; pixel[3] != 255 || pixel[0] < 110 || pixel[0] > 145 || pixel[1] < 110 || pixel[1] > 145 || pixel[2] < 110 || pixel[2] > 145 {
		t.Errorf("middle = %v, want near mid grey opaque", pixel)
	}
	if pixel := got["last"]; pixel[3] != 255 || pixel[0] < 240 || pixel[1] < 240 || pixel[2] < 240 {
		t.Errorf("last = %v, want near white opaque", pixel)
	}
	if pixel := got["outside"]; !reflect.DeepEqual(pixel, []int{0, 0, 0, 0}) {
		t.Errorf("outside = %v, want transparent", pixel)
	}
	if pixel := got["pathMiddle"]; pixel[3] != 128 || pixel[0] < 100 || pixel[0] > 155 || pixel[2] < 100 || pixel[2] > 155 {
		t.Errorf("pathMiddle = %v, want half-alpha interpolated colour", pixel)
	}
	if pixel := got["strokeMiddle"]; pixel[3] != 255 || pixel[0] < 100 || pixel[0] > 155 || pixel[2] < 100 || pixel[2] > 155 {
		t.Errorf("strokeMiddle = %v, want interpolated colour along stroke", pixel)
	}
	bitmap := canvasFrameBitmap(t, r, int(canvas.ID))
	if pixel := bitmap.Pix(45, 60); pixel[0] < 100 || pixel[0] > 155 || pixel[2] < 100 || pixel[2] > 155 || pixel[3] != 255 {
		t.Errorf("frame strokeMiddle = %v, want interpolated colour along stroke", pixel)
	}
	if pixel := bitmap.Pix(45, 45); pixel[3] != 128 {
		t.Errorf("frame pathMiddle = %v, want half alpha", pixel)
	}
}

func TestCanvasRadialGradientFillPixels(t *testing.T) {
	r, canvas := safeCanvasRuntime(t)
	gotValue, err := r.Evaluate(`(function(){
		var ctx = document.querySelector('canvas').getContext('2d', { willReadFrequently: true });
		var out = {};
		var pixel = function(name, x, y) { out[name] = Array.from(ctx.getImageData(x, y, 1, 1).data); };
		var gradient = ctx.createRadialGradient(48, 24, 5, 48, 24, 40);
		gradient.addColorStop(0, '#ff0000');
		gradient.addColorStop(1, '#0000ff');
		ctx.fillStyle = gradient;
		ctx.fillRect(0, 0, 96, 48);
		pixel('centre', 48, 24);
		pixel('middle', 68, 24);
		pixel('edge', 88, 24);
		ctx.reset();
		var eccentric = ctx.createRadialGradient(20, 72, 2, 60, 72, 38);
		eccentric.addColorStop(0, '#000000');
		eccentric.addColorStop(1, '#ffffff');
		ctx.fillStyle = eccentric;
		ctx.fillRect(0, 48, 96, 48);
		pixel('eccentricStart', 10, 72);
		pixel('eccentricMiddle', 20, 72);
		pixel('eccentricEnd', 94, 72);
		return JSON.stringify(out);
	})()`)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	var got map[string][]int
	if err := json.Unmarshal([]byte(gotValue), &got); err != nil {
		t.Fatalf("decode pixels: %v", err)
	}
	if pixel := got["centre"]; pixel[3] != 255 || pixel[0] < 240 || pixel[1] > 16 || pixel[2] > 16 {
		t.Errorf("centre = %v, want red stop colour", pixel)
	}
	if pixel := got["middle"]; pixel[3] != 255 || pixel[0] < 120 || pixel[0] > 165 || pixel[2] < 90 || pixel[2] > 140 {
		t.Errorf("middle = %v, want interpolated colour", pixel)
	}
	if pixel := got["edge"]; pixel[3] != 255 || pixel[2] < 240 || pixel[0] > 16 || pixel[1] > 16 {
		t.Errorf("edge = %v, want blue stop colour", pixel)
	}
	if pixel := got["eccentricStart"]; pixel[3] != 255 || pixel[0] > 16 || pixel[1] > 16 || pixel[2] > 16 {
		t.Errorf("eccentricStart = %v, want black stop colour", pixel)
	}
	if pixel := got["eccentricMiddle"]; pixel[3] != 255 || pixel[0] < 140 || pixel[0] > 175 {
		t.Errorf("eccentricMiddle = %v, want two-circle cone colour near the focal circle", pixel)
	}
	if pixel := got["eccentricEnd"]; pixel[3] != 255 || pixel[0] < 240 || pixel[1] < 240 || pixel[2] < 240 {
		t.Errorf("eccentricEnd = %v, want white stop colour", pixel)
	}
	bitmap := canvasFrameBitmap(t, r, int(canvas.ID))
	if pixel := bitmap.Pix(20, 72); pixel[0] < 140 || pixel[0] > 175 || pixel[3] != 255 {
		t.Errorf("frame eccentricMiddle = %v, want two-circle cone colour", pixel)
	}
	if pixel := bitmap.Pix(94, 72); pixel[0] < 240 || pixel[3] != 255 {
		t.Errorf("frame eccentricEnd = %v, want white stop colour", pixel)
	}
}

func TestCanvasFillTextPixelsAndMeasure(t *testing.T) {
	r, canvas := safeCanvasRuntime(t)
	gotValue, err := r.Evaluate(`(function(){
		var ctx = document.querySelector('canvas').getContext('2d', { willReadFrequently: true });
		var out = {};
		var inkIn = function(x0, x1, y0, y1) {
			var data = ctx.getImageData(x0, y0, x1 - x0, y1 - y0).data;
			var ink = 0;
			var minX = -1;
			var maxX = -1;
			for (var y = 0; y < y1 - y0; y++) {
				for (var x = 0; x < x1 - x0; x++) {
					if (data[(y * (x1 - x0) + x) * 4 + 3] > 0) {
						ink++;
						if (minX < 0 || x0 + x < minX) minX = x0 + x;
						if (x0 + x > maxX) maxX = x0 + x;
					}
				}
			}
			return [ink, minX, maxX];
		};
		ctx.font = '20px sans-serif';
		out.widthSmall = ctx.measureText('i').width;
		out.widthLarge = ctx.measureText('WWWW').width;
		out.widthHello = ctx.measureText('Hello').width;
		out.widthWords = ctx.measureText('Hello World').width;
		ctx.fillStyle = '#000000';
		ctx.fillText('Hello', 10, 40);
		out.alphabetic = inkIn(0, 96, 10, 50);
		out.belowBaseline = inkIn(0, 96, 41, 50);
		ctx.reset();
		ctx.font = '20px sans-serif';
		ctx.fillStyle = '#000000';
		ctx.textAlign = 'center';
		ctx.fillText('WW', 48, 30);
		out.centered = inkIn(0, 96, 5, 35);
		ctx.reset();
		ctx.font = '20px sans-serif';
		ctx.fillStyle = '#000000';
		ctx.textAlign = 'right';
		ctx.fillText('WW', 90, 30);
		out.rightAligned = inkIn(0, 96, 5, 35);
		ctx.reset();
		ctx.font = '20px sans-serif';
		ctx.fillStyle = '#000000';
		ctx.textBaseline = 'top';
		ctx.fillText('H', 10, 10);
		out.topBaseline = inkIn(0, 96, 0, 45);
		ctx.reset();
		ctx.font = '20px sans-serif';
		ctx.strokeStyle = '#000000';
		ctx.lineWidth = 1;
		ctx.strokeText('World', 10, 40);
		out.stroked = inkIn(0, 96, 10, 50);
		ctx.reset();
		ctx.font = '20px sans-serif';
		ctx.fillStyle = '#000000';
		ctx.fillText('WWWWWWWW', 0, 80, 20);
		out.maxWidth = inkIn(0, 96, 55, 85);
		ctx.reset();
		ctx.font = '20px sans-serif';
		ctx.fillStyle = '#000000';
		ctx.fillText('WWWWWWWW', 0, 80);
		out.uncompressed = inkIn(0, 96, 55, 85);
		return JSON.stringify(out);
	})()`)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	var got struct {
		WidthSmall    float64 `json:"widthSmall"`
		WidthLarge    float64 `json:"widthLarge"`
		WidthHello    float64 `json:"widthHello"`
		WidthWords    float64 `json:"widthWords"`
		Alphabetic    []int   `json:"alphabetic"`
		BelowBaseline []int   `json:"belowBaseline"`
		Centered      []int   `json:"centered"`
		RightAligned  []int   `json:"rightAligned"`
		TopBaseline   []int   `json:"topBaseline"`
		Stroked       []int   `json:"stroked"`
		MaxWidth      []int   `json:"maxWidth"`
		Uncompressed  []int   `json:"uncompressed"`
	}
	if err := json.Unmarshal([]byte(gotValue), &got); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if got.WidthSmall <= 0 || got.WidthLarge <= got.WidthSmall {
		t.Errorf("widths i=%v WWWW=%v, want positive increasing", got.WidthSmall, got.WidthLarge)
	}
	if got.WidthWords <= got.WidthHello || got.WidthHello <= 0 {
		t.Errorf("widths Hello=%v HelloWorld=%v, want positive increasing", got.WidthHello, got.WidthWords)
	}
	if len(got.Alphabetic) < 3 || got.Alphabetic[0] == 0 {
		t.Errorf("alphabetic ink = %v, want drawn text", got.Alphabetic)
	}
	if len(got.Centered) < 3 || got.Centered[1] >= 48 || got.Centered[2] < 48 {
		t.Errorf("centered ink bounds = %v, want text spanning x=48", got.Centered)
	}
	if len(got.RightAligned) < 3 || got.RightAligned[0] == 0 || got.RightAligned[2] >= 90 {
		t.Errorf("rightAligned ink bounds = %v, want text ending at x=90", got.RightAligned)
	}
	if len(got.TopBaseline) < 3 || got.TopBaseline[0] == 0 || got.TopBaseline[1] < 10 {
		t.Errorf("topBaseline ink bounds = %v, want text starting at or below y=10 anchor", got.TopBaseline)
	}
	if len(got.Stroked) < 3 || got.Stroked[0] == 0 {
		t.Errorf("stroked ink = %v, want drawn stroke text", got.Stroked)
	}
	if len(got.MaxWidth) < 3 || len(got.Uncompressed) < 3 || got.MaxWidth[0] == 0 || got.MaxWidth[2] < 0 || got.MaxWidth[2] >= got.Uncompressed[2] {
		t.Errorf("maxWidth ink bounds = %v, uncompressed = %v, want compressed text", got.MaxWidth, got.Uncompressed)
	}
	bitmap := canvasFrameBitmap(t, r, int(canvas.ID))
	ink := 0
	for y := 0; y < 96; y++ {
		for x := 0; x < 96; x++ {
			if bitmap.Pix(x, y)[3] > 0 {
				ink++
			}
		}
	}
	if ink == 0 {
		t.Error("frame replay drew no text ink")
	}
}

func TestCanvasGradientWithoutStopsAndPatternThrow(t *testing.T) {
	r, _ := safeCanvasRuntime(t)
	gotValue, err := r.Evaluate(`(function(){
		var ctx = document.querySelector('canvas').getContext('2d', { willReadFrequently: true });
		var out = {};
		var empty = ctx.createLinearGradient(0, 0, 90, 0);
		ctx.fillStyle = empty;
		out.emptyError = '';
		try { ctx.fillRect(0, 0, 90, 20); } catch (e) { out.emptyError = e.name; }
		out.emptyPixel = Array.from(ctx.getImageData(10, 10, 1, 1).data);
		ctx.reset();
		var pattern = ctx.createPattern(document.querySelector('canvas'), 'repeat');
		ctx.fillStyle = pattern;
		out.patternError = '';
		try { ctx.fillRect(0, 0, 20, 20); } catch (e) { out.patternError = e.name; }
		return JSON.stringify(out);
	})()`)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	var got struct {
		EmptyError   string `json:"emptyError"`
		EmptyPixel   []int  `json:"emptyPixel"`
		PatternError string `json:"patternError"`
	}
	if err := json.Unmarshal([]byte(gotValue), &got); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if got.EmptyError != "" {
		t.Errorf("emptyError = %v, want no throw for gradient without stops", got.EmptyError)
	}
	if !reflect.DeepEqual(got.EmptyPixel, []int{0, 0, 0, 0}) {
		t.Errorf("emptyPixel = %v, want transparent", got.EmptyPixel)
	}
	if got.PatternError != "NotSupportedError" {
		t.Errorf("patternError = %v, want NotSupportedError", got.PatternError)
	}
}
