package js_test

import (
	"encoding/base64"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/js"
)

func webAPIParityRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	r, err := js.New(js.Options{Timeout: 10 * time.Second, URL: "https://example.com"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func TestTextEncoderStreamRoundTrip(t *testing.T) {
	r := webAPIParityRuntime(t)
	err := r.Run(`
		window.encTypes = [typeof TextEncoderStream, typeof TextDecoderStream, typeof TransformStream, typeof WritableStream, typeof ReadableStream].join(",");
		var enc = new TextEncoderStream();
		window.encEncoding = enc.encoding;
		var decProbe = new TextDecoderStream();
		window.decEncoding = decProbe.encoding;
		var reader = enc.readable.getReader();
		reader.read().then(function(step) {
			window.encBytes = Array.from(step.value || []).join(",");
			window.encFirstDone = step.done;
			return reader.read();
		}).then(function(step) {
			window.encSecondDone = step.done;
		}).then(undefined, function(e) { window.encErr = String(e); });
		var writer = enc.writable.getWriter();
		writer.write("hi\u20ac").then(function() { return writer.close(); });
		var dec = new TextDecoderStream();
		var decReader = dec.readable.getReader();
		var decWriter = dec.writable.getWriter();
		var decChunks = [];
		var nextDec = function() {
			return decReader.read().then(function(step) {
				if (step.done) { window.decDone = true; return undefined; }
				decChunks.push(step.value);
				window.decText = decChunks.join("");
				return nextDec();
			});
		};
		nextDec().then(undefined, function(e) { window.decErr = String(e); });
		decWriter.write(new Uint8Array([104, 105])).then(function() {
			return decWriter.write(new Uint8Array([226]));
		}).then(function() {
			return decWriter.write(new Uint8Array([130, 172]));
		}).then(function() {
			return decWriter.close();
		});
	`, "text-encoder-stream.js")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	cases := map[string]string{
		"encTypes":    "function,function,function,function,function",
		"encEncoding": "utf-8",
		"decEncoding": "utf-8",
		"encBytes":    "104,105,226,130,172",
		"decText":     "hi\u20ac",
		"encErr":      "",
		"decErr":      "",
	}
	for name, want := range cases {
		got, ok := r.Global(name)
		if !ok {
			if want == "" {
				continue
			}
			t.Errorf("%s missing", name)
			continue
		}
		if got.Str != want {
			t.Errorf("%s = %q, want %q", name, got.Str, want)
		}
	}
	if got, ok := r.Global("encFirstDone"); !ok || got.Bool {
		t.Errorf("encFirstDone = %+v (present %v), want present false", got, ok)
	}
	for _, name := range []string{"encSecondDone", "decDone"} {
		got, ok := r.Global(name)
		if !ok || !got.Bool {
			t.Errorf("%s = %+v (present %v), want true", name, got, ok)
		}
	}
}

func TestTextStreamsPipeThrough(t *testing.T) {
	r := webAPIParityRuntime(t)
	err := r.Run(`
		var enc = new TextEncoderStream();
		var src = new ReadableStream({
			start(controller) {
				controller.enqueue("pipe");
				controller.enqueue("d");
				controller.close();
			}
		});
		var encoded = src.pipeThrough(enc);
		var encReader = encoded.getReader();
		var encParts = [];
		function nextEnc() {
			return encReader.read().then(function(step) {
				if (step.done) return undefined;
				encParts.push(Array.from(step.value).join(","));
				return nextEnc();
			});
		}
		nextEnc().then(function() {
			window.pipeEnc = encParts.join("|");
			var dec = new TextDecoderStream();
			var src2 = new ReadableStream({
				start(controller) {
					controller.enqueue(new TextEncoder().encode("hello "));
					controller.enqueue(new TextEncoder().encode("world"));
					controller.close();
				}
			});
			var decoded = src2.pipeThrough(dec);
			var decReader = decoded.getReader();
			var decParts = [];
			function nextDec() {
				return decReader.read().then(function(step) {
					if (step.done) return undefined;
					decParts.push(step.value);
					return nextDec();
				});
			}
			return nextDec().then(function() {
				window.pipeDec = decParts.join("");
			});
		}).then(undefined, function(e) { window.pipeErr = String(e); });
	`, "text-streams-pipe.js")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, _ := r.Global("pipeEnc"); got.Str != "112,105,112,101|100" {
		t.Errorf("pipeEnc = %q, want encoded chunks", got.Str)
	}
	if got, _ := r.Global("pipeDec"); got.Str != "hello world" {
		t.Errorf("pipeDec = %q, want hello world", got.Str)
	}
	if got, _ := r.Global("pipeErr"); got.Str != "" {
		t.Errorf("pipeErr = %q, want empty", got.Str)
	}
}

func TestCanvasToDataURL(t *testing.T) {
	r, _ := safeCanvasRuntime(t)
	url, err := r.Evaluate(`(function(){
		var canvas = document.querySelector('canvas');
		var ctx = canvas.getContext('2d');
		ctx.fillStyle = '#ff0000';
		ctx.fillRect(0, 0, 96, 96);
		return canvas.toDataURL();
	})()`)
	if err != nil {
		t.Fatalf("Evaluate png: %v", err)
	}
	const pngPrefix = "data:image/png;base64,"
	if !strings.HasPrefix(url, pngPrefix) {
		t.Fatalf("toDataURL = %.40q..., want png prefix", url)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(url, pngPrefix))
	if err != nil {
		t.Fatalf("decode png data url: %v", err)
	}
	if len(raw) < 8 || string(raw[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Fatalf("decoded bytes are not PNG: % x", raw[:min(8, len(raw))])
	}
	img, err := png.Decode(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	red, green, blue, alpha := img.At(10, 10).RGBA()
	if red>>8 != 255 || green>>8 != 0 || blue>>8 != 0 || alpha>>8 != 255 {
		t.Errorf("pixel (10,10) = (%d,%d,%d,%d), want red opaque", red>>8, green>>8, blue>>8, alpha>>8)
	}
	defaultURL, err := r.Evaluate(`document.querySelector('canvas').toDataURL('image/png') === document.querySelector('canvas').toDataURL()`)
	if err != nil {
		t.Fatalf("Evaluate default type: %v", err)
	}
	if defaultURL != "true" {
		t.Errorf("explicit png should equal default png, got %q", defaultURL)
	}
	jpegURL, err := r.Evaluate(`(function(){
		var canvas = document.createElement('canvas');
		canvas.width = 20;
		canvas.height = 10;
		return canvas.toDataURL('image/jpeg');
	})()`)
	if err != nil {
		t.Fatalf("Evaluate jpeg: %v", err)
	}
	const jpegPrefix = "data:image/jpeg;base64,"
	if !strings.HasPrefix(jpegURL, jpegPrefix) {
		t.Fatalf("jpeg toDataURL = %.40q..., want jpeg prefix", jpegURL)
	}
	jpegRaw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(jpegURL, jpegPrefix))
	if err != nil {
		t.Fatalf("decode jpeg data url: %v", err)
	}
	if len(jpegRaw) < 3 || jpegRaw[0] != 0xff || jpegRaw[1] != 0xd8 || jpegRaw[2] != 0xff {
		t.Fatalf("decoded bytes are not JPEG: % x", jpegRaw[:min(8, len(jpegRaw))])
	}
	webpURL, err := r.Evaluate(`document.querySelector('canvas').toDataURL('image/webp')`)
	if err != nil {
		t.Fatalf("Evaluate webp: %v", err)
	}
	if !strings.HasPrefix(webpURL, pngPrefix) {
		t.Errorf("webp fallback = %.40q..., want png fallback prefix", webpURL)
	}
}

func TestCanvasToDataURLEmptySize(t *testing.T) {
	r, _ := safeCanvasRuntime(t)
	got, err := r.Evaluate(`(function(){
		var canvas = document.querySelector('canvas');
		canvas.width = 0;
		canvas.height = 0;
		return canvas.toDataURL() + "|" + canvas.toDataURL('image/jpeg');
	})()`)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if got != "data:,|data:," {
		t.Errorf("0x0 toDataURL = %q, want data:,|data:,", got)
	}
}

func TestNavigatorFields(t *testing.T) {
	r := webAPIParityRuntime(t)
	err := r.Run(`
		window.navJava = [typeof navigator.javaEnabled, navigator.javaEnabled(), window.navigator.javaEnabled()].join(",");
		window.navVendor = navigator.vendor;
		window.navWebdriver = navigator.webdriver;
		window.navConcurrency = navigator.hardwareConcurrency;
		window.navMemory = navigator.deviceMemory;
		window.navTouch = navigator.maxTouchPoints;
		window.navPlugins = [navigator.plugins.length, navigator.plugins.item(0), navigator.plugins.namedItem("x"), Array.from(navigator.plugins).length].join(",");
		window.navSame = window.navigator === navigator;
	`, "navigator-fields.js")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	strCases := map[string]string{
		"navJava":    "function,false,false",
		"navVendor":  "Google Inc.",
		"navPlugins": "0,,,0",
	}
	for name, want := range strCases {
		got, _ := r.Global(name)
		if got.Str != want {
			t.Errorf("%s = %q, want %q", name, got.Str, want)
		}
	}
	if got, _ := r.Global("navWebdriver"); got.Bool {
		t.Error("navigator.webdriver should be false")
	}
	if got, _ := r.Global("navConcurrency"); got.Num < 1 {
		t.Errorf("navigator.hardwareConcurrency = %v, want >= 1", got.Num)
	}
	if got, _ := r.Global("navMemory"); got.Num != 8 {
		t.Errorf("navigator.deviceMemory = %v, want 8", got.Num)
	}
	if got, _ := r.Global("navTouch"); got.Num != 0 {
		t.Errorf("navigator.maxTouchPoints = %v, want 0", got.Num)
	}
	if got, _ := r.Global("navSame"); !got.Bool {
		t.Error("window.navigator should be navigator")
	}
}

func TestCryptoRandomUUIDAndSubtleDigest(t *testing.T) {
	r := webAPIParityRuntime(t)
	err := r.Run(`
		function hexOf(buf) {
			return Array.from(new Uint8Array(buf)).map(function(b) { return ("0" + b.toString(16)).slice(-2); }).join("");
		}
		var pattern = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
		var first = crypto.randomUUID();
		var second = window.crypto.randomUUID();
		window.uuidOk = [pattern.test(first), pattern.test(second), first !== second, window.crypto === crypto].join(",");
		var abc = new TextEncoder().encode("abc");
		crypto.subtle.digest("SHA-256", abc).then(function(buf) {
			window.sha256 = hexOf(buf);
		});
		crypto.subtle.digest({ name: "SHA-1" }, abc.buffer).then(function(buf) {
			window.sha1 = hexOf(buf);
		});
		crypto.subtle.digest("SHA-384", abc).then(function(buf) {
			window.sha384Len = buf.byteLength;
		});
		crypto.subtle.digest({ name: "SHA-512" }, abc).then(function(buf) {
			window.sha512Len = buf.byteLength;
		});
		crypto.subtle.digest("MD5", abc).then(function() {
			window.digestBad = "resolved";
		}).catch(function(e) {
			window.digestBad = e.name;
		});
	`, "crypto-parity.js")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, _ := r.Global("uuidOk"); got.Str != "true,true,true,true" {
		t.Errorf("uuidOk = %q, want true,true,true,true", got.Str)
	}
	if got, _ := r.Global("sha256"); got.Str != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("sha256(abc) = %q", got.Str)
	}
	if got, _ := r.Global("sha1"); got.Str != "a9993e364706816aba3e25717850c26c9cd0d89d" {
		t.Errorf("sha1(abc) = %q", got.Str)
	}
	if got, _ := r.Global("sha384Len"); got.Num != 48 {
		t.Errorf("sha384Len = %v, want 48", got.Num)
	}
	if got, _ := r.Global("sha512Len"); got.Num != 64 {
		t.Errorf("sha512Len = %v, want 64", got.Num)
	}
	if got, _ := r.Global("digestBad"); got.Str != "NotSupportedError" {
		t.Errorf("digestBad = %q, want NotSupportedError", got.Str)
	}
}
