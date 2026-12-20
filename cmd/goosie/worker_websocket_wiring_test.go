package main

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"io"
	stdnet "net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/engine"
	gonet "github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/raster"
)

func pollBodyAttribute(t *testing.T, sess *engine.Session, attribute, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		sess.PumpJS(800)
		value, err := sess.EvaluateJS(`document.body.getAttribute('` + attribute + `')`)
		if err == nil && value == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	value, _ := sess.EvaluateJS(`document.body.getAttribute('` + attribute + `')`)
	t.Fatalf("body attribute %s = %q, want %q", attribute, value, want)
}

func TestLoadURLWiresWorkerScriptFetchOverHTTP(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/worker.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		_, _ = w.Write([]byte(`onmessage = function(event) { postMessage('worker:' + event.data); };`))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><script>
			document.body.setAttribute('data-ws-type', typeof WebSocket);
			var worker = new Worker('/worker.js');
			worker.onmessage = function(event) { document.body.setAttribute('data-worker', event.data); };
			worker.onerror = function(event) { document.body.setAttribute('data-worker', 'error:' + event.message); };
			worker.postMessage('ping');
		</script></body></html>`))
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client := gonet.DefaultClient()
	defer client.Close()
	fonts, err := raster.NewFonts()
	if err != nil {
		t.Fatalf("fonts: %v", err)
	}
	_, _, _, sess, _, err := loadURLCtx(context.Background(), client, fonts, server.URL+"/", 800, 600, 1, t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("loadURLCtx: %v", err)
	}
	defer sess.Close()
	pollBodyAttribute(t, sess, "data-worker", "worker:ping")
	wsType, err := sess.EvaluateJS(`document.body.getAttribute('data-ws-type')`)
	if err != nil {
		t.Fatalf("read ws type: %v", err)
	}
	if wsType != "function" {
		t.Fatalf("typeof WebSocket in loaded runtime = %q, want %q", wsType, "function")
	}
}

func TestLoadURLWiresWebSocketEchoOverHTTP(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", serveWebSocketEchoForTest)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		wsURL := "ws://" + r.Host + "/ws"
		_, _ = fmt.Fprintf(w, `<html><body><script>
			var ws = new WebSocket(%q);
			ws.onopen = function() { ws.send('hello'); };
			ws.onmessage = function(event) { document.body.setAttribute('data-ws', event.data); };
			ws.onerror = function() { document.body.setAttribute('data-ws', 'error'); };
		</script></body></html>`, wsURL)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client := gonet.DefaultClient()
	defer client.Close()
	fonts, err := raster.NewFonts()
	if err != nil {
		t.Fatalf("fonts: %v", err)
	}
	_, _, _, sess, _, err := loadURLCtx(context.Background(), client, fonts, server.URL+"/", 800, 600, 1, t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("loadURLCtx: %v", err)
	}
	defer sess.Close()
	pollBodyAttribute(t, sess, "data-ws", "echo:hello")
}

func TestWebSocketDialerRejectsBadAcceptKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		conn, _, err := hijacker.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: bogus\r\n\r\n")
		_, _ = io.Copy(io.Discard, conn)
	}))
	defer server.Close()
	dialer := newWebSocketDialer(context.Background(), server.URL+"/", nil, nil, false)
	host := strings.TrimPrefix(server.URL, "http://")
	_, _, err := dialer.Dial("ws://"+host+"/ws", nil)
	if err == nil {
		t.Fatal("Dial with a bad Sec-WebSocket-Accept succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "accept") {
		t.Fatalf("Dial error = %v, want an accept-key mismatch", err)
	}
}

func TestWebSocketDialerRejectsMixedContentLocalTargetAndHTTPScheme(t *testing.T) {
	remote := newWebSocketDialer(context.Background(), "https://example.com/page", nil, nil, false)
	if _, _, err := remote.Dial("ws://127.0.0.1:9/ws", nil); err == nil {
		t.Fatal("Dial from an https document to a loopback ws URL succeeded, want a block")
	}
	local := newWebSocketDialer(context.Background(), "http://127.0.0.1:8000/page", nil, nil, false)
	if _, _, err := local.Dial("http://127.0.0.1:9/ws", nil); err == nil {
		t.Fatal("Dial with an absolute http URL succeeded, want an unsupported-scheme error")
	}
}

func serveWebSocketEchoForTest(w http.ResponseWriter, r *http.Request) {
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		return
	}
	conn, buffered, err := hijacker.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	key := r.Header.Get("Sec-WebSocket-Key")
	sum := sha1.Sum([]byte(key + websocketGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	_, _ = fmt.Fprintf(buffered, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept)
	if err := buffered.Flush(); err != nil {
		return
	}
	reader := bufio.NewReader(conn)
	for {
		opcode, payload, err := readClientFrameForTest(reader)
		if err != nil {
			return
		}
		if opcode == 8 {
			_ = writeServerFrameForTest(conn, 8, payload)
			return
		}
		if opcode == 1 || opcode == 2 {
			if err := writeServerFrameForTest(conn, opcode, []byte("echo:"+string(payload))); err != nil {
				return
			}
		}
	}
}

func readClientFrameForTest(reader *bufio.Reader) (byte, []byte, error) {
	var header [2]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return 0, nil, err
	}
	opcode := header[0] & 0x0F
	length := uint64(header[1] & 0x7F)
	masked := header[1]&0x80 != 0
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(reader, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(ext[0])<<8 | uint64(ext[1])
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(reader, ext[:]); err != nil {
			return 0, nil, err
		}
		length = 0
		for _, b := range ext {
			length = length<<8 | uint64(b)
		}
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(reader, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return opcode, payload, nil
}

func writeServerFrameForTest(conn stdnet.Conn, opcode byte, payload []byte) error {
	var frame []byte
	frame = append(frame, 0x80|opcode)
	switch {
	case len(payload) < 126:
		frame = append(frame, byte(len(payload)))
	case len(payload) <= 0xFFFF:
		frame = append(frame, 126, byte(len(payload)>>8), byte(len(payload)))
	default:
		frame = append(frame, 127)
		for shift := 56; shift >= 0; shift -= 8 {
			frame = append(frame, byte(uint64(len(payload))>>uint(shift)))
		}
	}
	frame = append(frame, payload...)
	_, err := conn.Write(frame)
	return err
}
