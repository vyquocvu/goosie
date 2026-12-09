package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	stdnet "net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/js"
	gonet "github.com/vyquocvu/goosie/internal/net"
)

const websocketDialTimeout = 30 * time.Second

const websocketGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

var errWebSocketClosed = errors.New("websocket: connection is closed")

type websocketDialer struct {
	ctx         context.Context
	documentURL string
	csp         *js.CSPPolicy
	jar         *gonet.CookieJar
}

func newWebSocketDialer(ctx context.Context, documentURL string, client gonet.HTTP, csp *js.CSPPolicy, cookiesAllowed bool) *websocketDialer {
	if ctx == nil {
		ctx = context.Background()
	}
	d := &websocketDialer{
		ctx:         context.WithoutCancel(ctx),
		documentURL: documentURL,
		csp:         csp,
	}
	if client != nil && cookiesAllowed {
		d.jar = client.Jar()
	}
	return d
}

func (d *websocketDialer) Dial(rawURL string, protocols []string) (js.WebSocketConn, string, error) {
	target, err := d.resolveTarget(rawURL)
	if err != nil {
		return nil, "", err
	}
	for _, protocol := range protocols {
		if !validWebSocketProtocol(protocol) {
			return nil, "", fmt.Errorf("websocket: invalid subprotocol %q", protocol)
		}
	}
	if err := d.checkTarget(target); err != nil {
		return nil, "", err
	}
	dialCtx, cancel := context.WithTimeout(d.ctx, websocketDialTimeout)
	defer cancel()
	guardedCtx := subresourceCtx(dialCtx, d.documentURL)
	addr := target.Host
	if target.Port() == "" {
		addr = stdnet.JoinHostPort(target.Hostname(), websocketDefaultPort(target.Scheme))
	}
	rawConn, err := gonet.DialAddressGuarded(guardedCtx, "tcp", addr)
	if err != nil {
		return nil, "", err
	}
	conn := rawConn
	if target.Scheme == "wss" {
		tlsConn := tls.Client(rawConn, &tls.Config{ServerName: target.Hostname(), MinVersion: tls.VersionTLS12})
		if err := tlsConn.HandshakeContext(guardedCtx); err != nil {
			_ = rawConn.Close()
			return nil, "", err
		}
		conn = tlsConn
	}
	wsConn, protocol, err := websocketHandshake(conn, target, d.documentOrigin(), protocols, d.cookieHeader(target))
	if err != nil {
		_ = conn.Close()
		return nil, "", err
	}
	return wsConn, protocol, nil
}

func (d *websocketDialer) resolveTarget(rawURL string) (*url.URL, error) {
	ref, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("websocket: parsing URL: %w", err)
	}
	target := ref
	relative := !ref.IsAbs()
	if d.documentURL != "" {
		base, baseErr := url.Parse(d.documentURL)
		if baseErr == nil && base.Scheme != "" {
			target = base.ResolveReference(ref)
		}
	}
	switch strings.ToLower(target.Scheme) {
	case "ws", "wss":
	case "http":
		if !relative {
			return nil, fmt.Errorf("websocket: unsupported scheme %q", target.Scheme)
		}
		target.Scheme = "ws"
	case "https":
		if !relative {
			return nil, fmt.Errorf("websocket: unsupported scheme %q", target.Scheme)
		}
		target.Scheme = "wss"
	default:
		return nil, fmt.Errorf("websocket: unsupported scheme %q", target.Scheme)
	}
	target.Scheme = strings.ToLower(target.Scheme)
	if target.Host == "" || target.Hostname() == "" {
		return nil, errors.New("websocket: URL has no hostname")
	}
	if target.User != nil {
		return nil, errors.New("websocket: credentials in URL are not supported")
	}
	if strings.ContainsAny(target.Host, " \t\r\n") {
		return nil, errors.New("websocket: invalid host")
	}
	if _, port, splitErr := stdnet.SplitHostPort(target.Host); splitErr == nil && port != "" {
		validPort := true
		for _, r := range port {
			if r < '0' || r > '9' {
				validPort = false
			}
		}
		if !validPort || len(port) > 5 {
			return nil, fmt.Errorf("websocket: invalid port %q", port)
		}
	}
	return target, nil
}

func (d *websocketDialer) checkTarget(target *url.URL) error {
	if strings.EqualFold(d.documentScheme(), "https") && target.Scheme == "ws" && !engine.InitiatorIsLocal(target.String()) {
		return errors.New("websocket: insecure websocket blocked as mixed content")
	}
	if engine.InitiatorIsLocal(target.String()) && !engine.InitiatorIsLocal(d.documentURL) {
		return errors.New("websocket: local address blocked for a remote document")
	}
	if !d.csp.AllowsConnect(target.String(), d.documentURL) {
		mapped := *target
		if target.Scheme == "ws" {
			mapped.Scheme = "http"
		} else {
			mapped.Scheme = "https"
		}
		if !d.csp.AllowsConnect(mapped.String(), d.documentURL) {
			return errors.New("websocket: blocked by Content-Security-Policy connect-src")
		}
	}
	return nil
}

func (d *websocketDialer) documentScheme() string {
	u, err := url.Parse(d.documentURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme)
}

func (d *websocketDialer) documentOrigin() string {
	u, err := url.Parse(d.documentURL)
	if err != nil || u.Host == "" {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "ws", "wss":
		return strings.ToLower(u.Scheme) + "://" + u.Host
	}
	return ""
}

func (d *websocketDialer) cookieHeader(target *url.URL) string {
	if d.jar == nil {
		return ""
	}
	cookieURL := *target
	if target.Scheme == "wss" {
		cookieURL.Scheme = "https"
	} else {
		cookieURL.Scheme = "http"
	}
	return d.jar.HeaderFor(&cookieURL)
}

func websocketDefaultPort(scheme string) string {
	if scheme == "wss" {
		return "443"
	}
	return "80"
}

func validWebSocketProtocol(protocol string) bool {
	if protocol == "" {
		return false
	}
	for _, r := range protocol {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("!#$%&'*+-.^_`|~", r):
		default:
			return false
		}
	}
	return true
}

func websocketHandshake(conn stdnet.Conn, target *url.URL, origin string, protocols []string, cookie string) (js.WebSocketConn, string, error) {
	var keyBytes [16]byte
	if _, err := rand.Read(keyBytes[:]); err != nil {
		return nil, "", err
	}
	key := base64.StdEncoding.EncodeToString(keyBytes[:])
	if err := conn.SetDeadline(time.Now().Add(websocketDialTimeout)); err != nil {
		return nil, "", err
	}
	requestTarget := target.RequestURI()
	if requestTarget == "" {
		requestTarget = "/"
	}
	var request strings.Builder
	fmt.Fprintf(&request, "GET %s HTTP/1.1\r\n", requestTarget)
	fmt.Fprintf(&request, "Host: %s\r\n", target.Host)
	request.WriteString("Upgrade: websocket\r\n")
	request.WriteString("Connection: Upgrade\r\n")
	fmt.Fprintf(&request, "Sec-WebSocket-Key: %s\r\n", key)
	request.WriteString("Sec-WebSocket-Version: 13\r\n")
	if origin != "" {
		fmt.Fprintf(&request, "Origin: %s\r\n", origin)
	}
	if len(protocols) > 0 {
		fmt.Fprintf(&request, "Sec-WebSocket-Protocol: %s\r\n", strings.Join(protocols, ", "))
	}
	if cookie != "" {
		fmt.Fprintf(&request, "Cookie: %s\r\n", cookie)
	}
	request.WriteString("\r\n")
	if _, err := io.WriteString(conn, request.String()); err != nil {
		return nil, "", err
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		return nil, "", err
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		return nil, "", fmt.Errorf("websocket: handshake rejected with HTTP %d", response.StatusCode)
	}
	if !headerContainsToken(response.Header.Get("Upgrade"), "websocket") || !headerContainsToken(response.Header.Get("Connection"), "upgrade") {
		return nil, "", errors.New("websocket: handshake response is not a websocket upgrade")
	}
	sum := sha1.Sum([]byte(key + websocketGUID))
	if response.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		return nil, "", errors.New("websocket: handshake accept key mismatch")
	}
	protocol := response.Header.Get("Sec-WebSocket-Protocol")
	if protocol != "" {
		matched := false
		for _, offered := range protocols {
			if offered == protocol {
				matched = true
				break
			}
		}
		if !matched {
			return nil, "", errors.New("websocket: server selected an unoffered subprotocol")
		}
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, "", err
	}
	return &websocketConn{conn: conn, reader: reader}, protocol, nil
}

func headerContainsToken(header, token string) bool {
	for _, part := range strings.Split(header, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

type websocketConn struct {
	conn       stdnet.Conn
	reader     *bufio.Reader
	writeMu    sync.Mutex
	closeOnce  sync.Once
	closeErr   error
	closed     bool
	fragOpcode byte
	fragData   []byte
	fragActive bool
}

func (c *websocketConn) Send(data string) error {
	return c.writeFrame(1, []byte(data))
}

func (c *websocketConn) SendBytes(data []byte) error {
	return c.writeFrame(2, data)
}

func (c *websocketConn) Close() error {
	c.closeOnce.Do(func() {
		_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_ = c.writeFrame(8, []byte{0x03, 0xE8})
		_ = c.conn.SetWriteDeadline(time.Time{})
		c.closeErr = c.terminate()
	})
	return c.closeErr
}

func (c *websocketConn) terminate() error {
	c.writeMu.Lock()
	if c.closed {
		c.writeMu.Unlock()
		return nil
	}
	c.closed = true
	c.writeMu.Unlock()
	return c.conn.Close()
}

func (c *websocketConn) writeFrame(opcode byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed {
		return errWebSocketClosed
	}
	var maskKey [4]byte
	if _, err := rand.Read(maskKey[:]); err != nil {
		return err
	}
	var frame bytes.Buffer
	frame.WriteByte(0x80 | opcode)
	switch {
	case len(payload) < 126:
		frame.WriteByte(0x80 | byte(len(payload)))
	case len(payload) <= 0xFFFF:
		frame.WriteByte(0x80 | 126)
		var ext [2]byte
		binary.BigEndian.PutUint16(ext[:], uint16(len(payload)))
		frame.Write(ext[:])
	default:
		frame.WriteByte(0x80 | 127)
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(len(payload)))
		frame.Write(ext[:])
	}
	frame.Write(maskKey[:])
	for i, b := range payload {
		frame.WriteByte(b ^ maskKey[i%4])
	}
	_, err := c.conn.Write(frame.Bytes())
	return err
}

func (c *websocketConn) ReadMessage() (int, []byte, error) {
	for {
		fin, opcode, payload, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch opcode {
		case 8:
			if len(payload) <= 125 {
				_ = c.writeFrame(8, payload)
			} else {
				_ = c.writeFrame(8, []byte{0x03, 0xE8})
			}
			_ = c.terminate()
			return 0, nil, io.EOF
		case 9:
			if err := c.writeFrame(10, payload); err != nil {
				return 0, nil, err
			}
		case 10:
		case 1, 2:
			if c.fragActive {
				return 0, nil, errors.New("websocket: fragmented message interleaved with a new message")
			}
			if fin {
				return int(opcode), payload, nil
			}
			c.fragActive = true
			c.fragOpcode = opcode
			c.fragData = append([]byte(nil), payload...)
		case 0:
			if !c.fragActive {
				return 0, nil, errors.New("websocket: unexpected continuation frame")
			}
			c.fragData = append(c.fragData, payload...)
			if len(c.fragData) > gonet.MaxResponseBytes {
				return 0, nil, errors.New("websocket: message exceeds size limit")
			}
			if fin {
				data := c.fragData
				messageType := int(c.fragOpcode)
				c.fragActive = false
				c.fragData = nil
				return messageType, data, nil
			}
		default:
			return 0, nil, fmt.Errorf("websocket: unknown opcode %d", opcode)
		}
	}
}

func (c *websocketConn) readFrame() (bool, byte, []byte, error) {
	var header [2]byte
	if _, err := io.ReadFull(c.reader, header[:]); err != nil {
		return false, 0, nil, err
	}
	if header[0]&0x70 != 0 {
		return false, 0, nil, errors.New("websocket: reserved frame bits set")
	}
	fin := header[0]&0x80 != 0
	opcode := header[0] & 0x0F
	if header[1]&0x80 != 0 {
		return false, 0, nil, errors.New("websocket: masked server frame")
	}
	length := uint64(header[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.reader, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.reader, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > gonet.MaxResponseBytes {
		return false, 0, nil, errors.New("websocket: frame exceeds size limit")
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(c.reader, payload); err != nil {
		return false, 0, nil, err
	}
	return fin, opcode, payload, nil
}

func webOriginEqual(a, b string) bool {
	ua, err := url.Parse(a)
	if err != nil {
		return false
	}
	ub, err := url.Parse(b)
	if err != nil {
		return false
	}
	if !strings.EqualFold(ua.Scheme, ub.Scheme) {
		return false
	}
	return normalizedHost(ua) == normalizedHost(ub)
}

func normalizedHost(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		if strings.EqualFold(u.Scheme, "https") || strings.EqualFold(u.Scheme, "wss") {
			port = "443"
		} else {
			port = "80"
		}
	}
	if strings.Contains(host, ":") {
		return "[" + host + "]:" + port
	}
	return host + ":" + port
}
