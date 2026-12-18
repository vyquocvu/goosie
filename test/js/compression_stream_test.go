package js_test

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"io"
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/test/domtest"
)

func compressionRuntime(t *testing.T) *js.Runtime {
	t.Helper()
	doc := domtest.Parse(`<!DOCTYPE html><html><head><title>t</title></head><body></body></html>`)
	return newRuntime(t, js.Options{URL: "https://example.test/", DOM: doc})
}

const runCompress = `
window.__rt = 'pending';
window.__chunks = null;
window.__err = null;
(async function(){
  try {
    const cs = new CompressionStream(FORMAT);
    const writer = cs.writable.getWriter();
    const reader = cs.readable.getReader();
    for (const part of PARTS) { await writer.write(new TextEncoder().encode(part)); }
    await writer.close();
    const chunks = [];
    for (;;) { const r = await reader.read(); if (r.done) break; chunks.push(Array.from(r.value)); }
    window.__chunks = chunks.flat();
    window.__rt = 'done';
  } catch (e) { window.__err = String(e); window.__rt = 'error'; }
})();
`

func compressInGoosie(t *testing.T, rt *js.Runtime, format string, parts []string) []byte {
	t.Helper()
	script := runCompress
	script = replaceOnce(script, "FORMAT", "'"+format+"'")
	payload, _ := json.Marshal(parts)
	script = replaceOnce(script, "PARTS", string(payload))
	if err := rt.Run(script, ""); err != nil {
		t.Fatalf("run: %v", err)
	}
	for i := 0; i < 200; i++ {
		if evalString(t, rt, `window.__rt`) != "pending" {
			break
		}
		if err := rt.Run("", ""); err != nil {
			t.Fatalf("pump: %v", err)
		}
	}
	if got := evalString(t, rt, `window.__rt`); got != "done" {
		t.Fatalf("compress state = %s (err %s)", got, evalString(t, rt, `String(window.__err)`))
	}
	var out []byte
	if err := json.Unmarshal([]byte(evalString(t, rt, `JSON.stringify(window.__chunks)`)), &out); err != nil {
		t.Fatalf("decode chunks: %v", err)
	}
	return out
}

func replaceOnce(s, old, new string) string {
	i := bytes.Index([]byte(s), []byte(old))
	if i < 0 {
		return s
	}
	return s[:i] + new + s[i+len(old):]
}

func TestCompressionStreamRoundTrips(t *testing.T) {
	for _, format := range []string{"gzip", "deflate", "deflate-raw"} {
		format := format
		t.Run(format, func(t *testing.T) {
			rt := compressionRuntime(t)
			parts := []string{"hello hello hello ", "hello hello hello"}
			want := parts[0] + parts[1]
			got := compressInGoosie(t, rt, format, parts)
			var rd io.Reader
			switch format {
			case "gzip":
				gz, err := gzip.NewReader(bytes.NewReader(got))
				if err != nil {
					t.Fatalf("go gzip reader: %v", err)
				}
				rd = gz
			case "deflate":
				zr, err := zlib.NewReader(bytes.NewReader(got))
				if err != nil {
					t.Fatalf("go zlib reader: %v", err)
				}
				rd = zr
			default:
				rd = flate.NewReader(bytes.NewReader(got))
			}
			plain, err := io.ReadAll(rd)
			if err != nil {
				t.Fatalf("go decompress: %v", err)
			}
			if string(plain) != want {
				t.Fatalf("roundtrip = %q, want %q", plain, want)
			}
		})
	}
}

func TestDecompressionStream(t *testing.T) {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, _ = gw.Write([]byte("back again"))
	_ = gw.Close()
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	rt := compressionRuntime(t)
	script := `
window.__text = 'pending';
window.__derr = null;
(async function(){
  try {
  const bin = atob('` + encoded + `');
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  const ds = new DecompressionStream('gzip');
  const writer = ds.writable.getWriter();
  const reader = ds.readable.getReader();
  await writer.write(bytes);
  await writer.close();
  let text = '';
  const dec = new TextDecoder();
  for (;;) { const r = await reader.read(); if (r.done) break; text += dec.decode(r.value, {stream: true}); }
  window.__text = text;
  } catch (e) { window.__derr = String(e) + '\n' + String(e && e.stack); window.__text = 'error:' + String(e); }
})();
`
	if err := rt.Run(script, ""); err != nil {
		t.Fatalf("run: %v", err)
	}
	for i := 0; i < 200; i++ {
		if evalString(t, rt, `window.__text`) != "pending" {
			break
		}
		if err := rt.Run("", ""); err != nil {
			t.Fatalf("pump: %v", err)
		}
	}
	if got := evalString(t, rt, `window.__text`); got != "back again" {
		t.Fatalf("decompressed = %q, want back again", got)
	}
}

func TestCompressionStreamRejectsUnknownFormat(t *testing.T) {
	rt := compressionRuntime(t)
	runJSCases(t, rt, []jsCase{
		{"unknown format throws", `(function(){try{new CompressionStream('brotli')}catch(e){return e.name}})()`, "TypeError"},
		{"no format property", `'format' in new CompressionStream('gzip')`, "false"},
		{"has readable and writable", `(function(){var c=new CompressionStream('gzip');return typeof c.readable + ',' + typeof c.writable})()`, "object,object"},
	})
}
