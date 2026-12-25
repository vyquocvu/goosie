package wpt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const wptTrustedClickScript = "function trusted_click(container = document.body) {\n" +
	"  var doc = container.ownerDocument;\n" +
	"  var button = doc.createElement(\"button\");\n" +
	"  button.textContent = \"click to continue test\";\n" +
	"  button.style.display = \"block\";\n" +
	"  button.style.fontSize = \"20px\";\n" +
	"  button.style.padding = \"10px\";\n" +
	"  button.addEventListener(\"click\", function () { button.remove(); });\n" +
	"  container.appendChild(button);\n" +
	"  if (window.top !== window && window.test_driver && typeof window.test_driver.set_test_context === \"function\") test_driver.set_test_context(window.top);\n" +
	"  return Promise.race([\n" +
	"    window.test_driver ? test_driver.click(button) : Promise.reject(new Error(\"test_driver unavailable\")),\n" +
	"    new Promise(function (resolve) { button.addEventListener(\"click\", resolve); })\n" +
	"  ]);\n" +
	"}\n" +
	"async function trusted_request(element = document.body, whereToCreateButton = null) {\n" +
	"  await trusted_click(whereToCreateButton ?? element.parentNode ?? element);\n" +
	"  return element.requestFullscreen();\n" +
	"}\n" +
	"function fullScreenChange(target = document) {\n" +
	"  return new Promise(function (resolve) { target.addEventListener(\"fullscreenchange\", resolve, {once: true}); });\n" +
	"}\n" +
	"function promiseMessage(iframe) {\n" +
	"  return new Promise(function (resolve) {\n" +
	"    window.addEventListener(\"message\", function (e) {\n" +
	"      if (e.data && e.data.report && e.data.report.api === \"fullscreen\") resolve(e.data);\n" +
	"    }, {once: true});\n" +
	"    iframe.contentWindow.postMessage({action: \"report\"}, \"*\");\n" +
	"  });\n" +
	"}\n"

const wptViewportSupportScript = `async function pinchZoomIn() {
  const cx = window.innerWidth / 2;
  const cy = window.innerHeight / 2;
  const pointerActions = (id, from, mid, to) => [
    {type: "pointerMove", x: from, y: cy, origin: "viewport"},
    {type: "pointerDown", button: 0},
    {type: "pause", duration: 50},
    {type: "pointerMove", x: mid, y: cy, origin: "viewport"},
    {type: "pause", duration: 50},
    {type: "pointerMove", x: to, y: cy, origin: "viewport"},
    {type: "pointerUp", button: 0}
  ];
  await test_driver.action_sequence([
    {type: "pointer", id: "pinchPointer1", parameters: {pointerType: "touch"}, actions: pointerActions("pinchPointer1", cx - 10, cx - 100, cx - 180)},
    {type: "pointer", id: "pinchPointer2", parameters: {pointerType: "touch"}, actions: pointerActions("pinchPointer2", cx + 10, cx + 100, cx + 180)}
  ]);
}
async function pinchZoomOut() {
  const cx = window.innerWidth / 2;
  const cy = window.innerHeight / 2;
  const pointerActions = (from, mid, to) => [
    {type: "pointerMove", x: from, y: cy, origin: "viewport"},
    {type: "pointerDown", button: 0},
    {type: "pause", duration: 50},
    {type: "pointerMove", x: mid, y: cy, origin: "viewport"},
    {type: "pause", duration: 50},
    {type: "pointerMove", x: to, y: cy, origin: "viewport"},
    {type: "pointerUp", button: 0}
  ];
  await test_driver.action_sequence([
    {type: "pointer", id: "pinchPointer1", parameters: {pointerType: "touch"}, actions: pointerActions(cx - 180, cx - 100, cx - 10)},
    {type: "pointer", id: "pinchPointer2", parameters: {pointerType: "touch"}, actions: pointerActions(cx + 180, cx + 100, cx + 10)}
  ]);
}
`

var wptGetSubstitution = regexp.MustCompile(`\{\{GET\[([^\]]+)\]\}\}`)
var wptPortSubstitution = regexp.MustCompile(`\{\{ports\[([a-zA-Z]+)\]\[([0-9]+)\]\}\}`)

type Server struct {
	mu             sync.Mutex
	listener       net.Listener
	server         *http.Server
	port           int
	root           string
	dispatchMu     sync.Mutex
	dispatchQueues map[string][][]byte
	dispatchGETs   int
	dispatchPOSTs  int
}

func NewServer(wptRoot string) *Server {
	return &Server{
		root:           wptRoot,
		dispatchQueues: make(map[string][][]byte),
	}
}

func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleRequest)

	var err error
	s.listener, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("wpt: listen: %w", err)
	}
	s.port = s.listener.Addr().(*net.TCPAddr).Port

	s.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = s.server.Serve(s.listener)
	}()
	return nil
}

func (s *Server) URL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprintf("http://wpt.localhost:%d", s.port)
}

func (s *Server) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

func (s *Server) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.server == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.server.Shutdown(ctx)
}

func (s *Server) handleRequest(w http.ResponseWriter, r *http.Request) {
	cleanPath := filepath.Clean(r.URL.Path)
	if cleanPath == "." || cleanPath == "/" {
		cleanPath = "/"
	}
	if cleanPath == "/common/dispatcher/dispatcher.py" {
		s.serveDispatcher(w, r)
		return
	}
	if strings.HasSuffix(cleanPath, "/dom/nodes/encoding.py") && r.Method == http.MethodGet {
		label := r.URL.Query().Get("label")
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprintf(w, "<!doctype html><meta charset=\"%s\">", html.EscapeString(label))
		return
	}
	if strings.HasSuffix(cleanPath, "/redirect.py") && r.Method == http.MethodGet {
		s.serveRedirect(w, r)
		return
	}
	if strings.HasSuffix(cleanPath, "/contenttype_setter.py") && r.Method == http.MethodGet {
		s.serveContentTypeSetter(w, r)
		return
	}
	if strings.HasSuffix(cleanPath, "/echo-referrer-text.py") && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, r.Header.Get("Referer"))
		return
	}
	if r.Method == http.MethodPost && (strings.HasSuffix(cleanPath, "/echo-content.py") || strings.HasSuffix(cleanPath, "/echo-content-escaped.py")) {
		s.serveEchoContent(w, r, strings.HasSuffix(cleanPath, "/echo-content-escaped.py"))
		return
	}
	if r.Method == http.MethodPost && strings.HasSuffix(cleanPath, "/html/semantics/forms/form-submission-0/form-echo.py") {
		s.serveFormEcho(w, r)
		return
	}
	if r.Method == http.MethodPost && strings.HasSuffix(cleanPath, "/html/semantics/forms/form-submission-0/resources/form-submission.py") {
		s.serveFormSubmissionCheck(w, r)
		return
	}
	if r.Method == http.MethodPost && strings.HasSuffix(cleanPath, "/html/semantics/forms/form-submission-0/resources/file-submission.py") {
		s.serveFormFileSubmission(w, r)
		return
	}
	if strings.EqualFold(cleanPath, "/resources/WebIDLParser.js") {
		cleanPath = "/resources/webidl2/lib/webidl2.js"
	}

	fullPath := filepath.Join(s.root, cleanPath)
	absRoot, err := filepath.Abs(s.root)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	absPath, err := filepath.Abs(fullPath)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil || len(rel) >= 2 && rel[:2] == ".." {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if strings.EqualFold(cleanPath, "/visual-viewport/viewport_support.js") {
		if _, statErr := os.Stat(absPath); os.IsNotExist(statErr) {
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, wptViewportSupportScript)
			return
		}
	}
	if strings.EqualFold(cleanPath, "/fullscreen/trusted-click.js") {
		if _, statErr := os.Stat(absPath); os.IsNotExist(statErr) {
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, wptTrustedClickScript)
			return
		}
	}

	switch {
	case filepath.Ext(absPath) == ".xhtml" || filepath.Ext(absPath) == ".xht":
		w.Header().Set("Content-Type", "application/xhtml+xml")
	case filepath.Ext(absPath) == ".xml":
		w.Header().Set("Content-Type", "application/xml")
	case filepath.Ext(absPath) == ".html" || filepath.Ext(absPath) == ".htm":
		w.Header().Set("Content-Type", "text/html")
	case filepath.Ext(absPath) == ".js":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case filepath.Ext(absPath) == ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case filepath.Ext(absPath) == ".json":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	case filepath.Ext(absPath) == ".png":
		w.Header().Set("Content-Type", "image/png")
	case filepath.Ext(absPath) == ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case filepath.Ext(absPath) == ".woff" || filepath.Ext(absPath) == ".woff2":
		w.Header().Set("Content-Type", "font/woff2")
	}
	if data, readErr := os.ReadFile(absPath + ".headers"); readErr == nil && len(data) <= 16<<10 {
		for _, line := range strings.Split(string(data), "\n") {
			name, value, ok := strings.Cut(strings.TrimSpace(line), ":")
			if !ok {
				continue
			}
			name, value = strings.TrimSpace(name), strings.TrimSpace(value)
			if name != "" {
				if strings.EqualFold(name, "Content-Type") {
					w.Header().Set(name, value)
				} else {
					w.Header().Add(name, value)
				}
			}
		}
	}

	if strings.Contains(filepath.Base(absPath), ".sub.") {
		data, readErr := os.ReadFile(absPath)
		if readErr != nil {
			http.NotFound(w, r)
			return
		}
		data = wptGetSubstitution.ReplaceAllFunc(data, func(match []byte) []byte {
			parts := wptGetSubstitution.FindSubmatch(match)
			if len(parts) != 2 {
				return match
			}
			return []byte(html.EscapeString(r.URL.Query().Get(string(parts[1]))))
		})
		data = bytes.ReplaceAll(data, []byte("{{host}}"), []byte("wpt.localhost"))
		data = bytes.ReplaceAll(data, []byte("{{domains[www1]}}"), []byte("www1.wpt.localhost"))
		data = bytes.ReplaceAll(data, []byte("{{domains[www2]}}"), []byte("www2.wpt.localhost"))
		data = bytes.ReplaceAll(data, []byte("{{hosts[alt][]}}"), []byte("wpt-other.localhost"))
		data = bytes.ReplaceAll(data, []byte("{{hosts[alt][www2]}}"), []byte("www2.wpt-other.localhost"))
		data = bytes.ReplaceAll(data, []byte("{{location[port]}}"), []byte(fmt.Sprint(s.Port())))
		locationScheme := "http"
		if r.TLS != nil {
			locationScheme = "https"
		}
		data = bytes.ReplaceAll(data, []byte("{{location[scheme]}}"), []byte(locationScheme))
		data = bytes.ReplaceAll(data, []byte("{{location[path]}}"), []byte(r.URL.Path))
		data = wptPortSubstitution.ReplaceAllFunc(data, func(match []byte) []byte {
			parts := wptPortSubstitution.FindSubmatch(match)
			if len(parts) != 3 || (!strings.EqualFold(string(parts[1]), "http") && !strings.EqualFold(string(parts[1]), "https")) || string(parts[2]) != "0" {
				return match
			}
			return []byte(fmt.Sprintf("%d", s.Port()))
		})
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	http.ServeFile(w, r, absPath)
}

func (s *Server) serveContentTypeSetter(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	typeName := q.Get("type")
	subtype := q.Get("subtype")
	if typeName != "" && subtype != "" {
		w.Header().Set("Content-Type", typeName+"/"+subtype)
	}
	if q.Get("removeContentType") != "" {
		w.Header().Del("Content-Type")
	}
	content := "<head>"
	mimeHead := q.Get("mime")
	if mimeHead == "" {
		mimeHead = q.Get("mimeHead")
	}
	if mimeHead != "" {
		content += `<meta http-equiv="Content-Type" content="` + mimeHead + `; charset=utf-8"/>`
	}
	content += "</head>"
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(content))
}

func (s *Server) serveRedirect(w http.ResponseWriter, r *http.Request) {
	status := http.StatusFound
	if raw := r.URL.Query().Get("status"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 300 && n <= 399 {
			status = n
		}
	}
	location := r.URL.Query().Get("location")
	if location == "" {
		http.Error(w, "missing location", http.StatusBadRequest)
		return
	}
	if r.URL.Query().Get("enable-cors") != "" {
		if origin := r.Header.Get("Origin"); origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
	}
	w.Header().Set("Location", location)
	w.WriteHeader(status)
}

func (s *Server) serveDispatcher(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = "*"
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Credentials", "true")
	w.Header().Set("Access-Control-Allow-Methods", "OPTIONS, GET, POST")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Add("Vary", "Origin")
	if _, cacheable := r.URL.Query()["cacheable"]; cacheable {
		w.Header().Set("Cache-Control", "max-age=31536000")
	} else {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "OPTIONS, GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	uuid := r.URL.Query().Get("uuid")
	if uuid == "" {
		http.Error(w, "uuid is required", http.StatusBadRequest)
		return
	}
	if _, showHeaders := r.URL.Query()["show-headers"]; showHeaders {
		if r.Method != http.MethodGet {
			http.Error(w, "show-headers requires GET", http.StatusBadRequest)
			return
		}
		headers := make(map[string]string, len(r.Header))
		for name, values := range r.Header {
			headers[name] = strings.Join(values, ", ")
		}
		if err := json.NewEncoder(w).Encode(headers); err != nil {
			return
		}
		return
	}

	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	if r.Method == http.MethodPost {
		s.dispatchPOSTs++
		const maxDispatchMessageBytes = 1 << 20
		body, err := io.ReadAll(io.LimitReader(r.Body, maxDispatchMessageBytes+1))
		if err != nil {
			http.Error(w, "unable to read dispatcher message", http.StatusBadRequest)
			return
		}
		if len(body) > maxDispatchMessageBytes {
			http.Error(w, "dispatcher message exceeds size limit", http.StatusRequestEntityTooLarge)
			return
		}
		s.dispatchQueues[uuid] = append(s.dispatchQueues[uuid], body)
		_, _ = io.WriteString(w, "done")
		return
	}
	s.dispatchGETs++
	queue := s.dispatchQueues[uuid]
	if len(queue) == 0 {
		_, _ = io.WriteString(w, "not ready")
		return
	}
	message := queue[0]
	if len(queue) == 1 {
		delete(s.dispatchQueues, uuid)
	} else {
		s.dispatchQueues[uuid] = queue[1:]
	}
	_, _ = w.Write(message)
}

type dispatcherStats struct {
	GETs            int `json:"gets"`
	POSTs           int `json:"posts"`
	Queues          int `json:"queues"`
	PendingMessages int `json:"pendingMessages"`
}

func (s *Server) dispatcherStats() dispatcherStats {
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	stats := dispatcherStats{GETs: s.dispatchGETs, POSTs: s.dispatchPOSTs, Queues: len(s.dispatchQueues)}
	for _, queue := range s.dispatchQueues {
		stats.PendingMessages += len(queue)
	}
	return stats
}

func (s *Server) serveFormFileSubmission(w http.ResponseWriter, r *http.Request) {
	const maxBody = 4 << 20
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, "request body exceeds WPT file submission limit", http.StatusRequestEntityTooLarge)
		return
	}
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		http.Error(w, "invalid WPT multipart file submission", http.StatusBadRequest)
		return
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	var fileData []byte
	found := false
	for {
		part, nextErr := reader.NextPart()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			http.Error(w, "invalid WPT multipart body", http.StatusBadRequest)
			return
		}
		if part.FormName() == "testinput" {
			fileData, err = io.ReadAll(io.LimitReader(part, maxBody+1))
			found = err == nil && len(fileData) <= maxBody
		}
		_ = part.Close()
		if err != nil || len(fileData) > maxBody {
			http.Error(w, "WPT uploaded file exceeds limit", http.StatusRequestEntityTooLarge)
			return
		}
	}
	quoted, _ := json.Marshal(string(fileData))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !found {
		_, _ = io.WriteString(w, "<!doctype html><script>parent.postMessage(null, '*');</script>")
		return
	}
	_, _ = fmt.Fprintf(w, "<!doctype html><script>parent.postMessage(%s, '*');</script>", quoted)
}

func (s *Server) serveEchoContent(w http.ResponseWriter, r *http.Request, escaped bool) {
	const maxEchoBody = 4 << 20
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxEchoBody))
	if err != nil {
		http.Error(w, "request body exceeds WPT echo limit", http.StatusRequestEntityTooLarge)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Request-Method", r.Method)
	w.Header().Set("X-Request-Content-Length", fmt.Sprint(len(body)))
	w.Header().Set("X-Request-Content-Type", r.Header.Get("Content-Type"))
	if escaped {
		var output bytes.Buffer
		for _, b := range body {
			switch {
			case b < 0x20 || b >= 0x7f:
				fmt.Fprintf(&output, "\\x%02x", b)
			case b == '\\':
				output.WriteString("\\\\")
			default:
				output.WriteByte(b)
			}
		}
		body = bytes.ReplaceAll(output.Bytes(), []byte("\\x0d\\x0a"), []byte("\r\n"))
	}
	_, _ = w.Write(body)
}

func (s *Server) serveFormEcho(w http.ResponseWriter, r *http.Request) {
	const maxEchoBody = 4 << 20
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxEchoBody))
	if err != nil {
		http.Error(w, "request body exceeds WPT form echo limit", http.StatusRequestEntityTooLarge)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("X-Request-Method", r.Method)
	w.Header().Set("X-Request-Content-Type", r.Header.Get("Content-Type"))
	var encoded strings.Builder
	encoded.Grow(len(body) * 3)
	for i, value := range body {
		if i != 0 {
			encoded.WriteByte(' ')
		}
		const digits = "0123456789abcdef"
		encoded.WriteByte(digits[value>>4])
		encoded.WriteByte(digits[value&0x0f])
	}
	_, _ = io.WriteString(w, encoded.String())
}

func (s *Server) serveFormSubmissionCheck(w http.ResponseWriter, r *http.Request) {
	const maxBody = 4 << 20
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, "request body exceeds WPT form submission limit", http.StatusRequestEntityTooLarge)
		return
	}
	ok := false
	query := r.URL.Query()
	if query.Get("query") == "1" {
		mediaType, params, parseErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if parseErr == nil {
			switch mediaType {
			case "application/x-www-form-urlencoded":
				ok = bytes.Equal(body, []byte("foo=bara"))
			case "text/plain":
				ok = bytes.Equal(body, []byte("qux=baz\r\n"))
			case "multipart/form-data":
				if boundary := params["boundary"]; boundary != "" {
					reader := multipart.NewReader(bytes.NewReader(body), boundary)
					for {
						part, nextErr := reader.NextPart()
						if nextErr == io.EOF {
							break
						}
						if nextErr != nil {
							break
						}
						value, readErr := io.ReadAll(io.LimitReader(part, maxBody+1))
						name := part.FormName()
						_ = part.Close()
						if readErr != nil || len(value) > maxBody {
							break
						}
						if name == "foo" && bytes.Equal(value, []byte("bar")) {
							ok = true
						}
					}
				}
			}
		}
	} else if expected, present := query["expected_body"]; present && len(expected) > 0 {
		ok = bytes.Equal(body, []byte(expected[0]))
	}
	w.Header().Set("Content-Type", "text/plain")
	if ok {
		_, _ = io.WriteString(w, "OK")
	} else {
		_, _ = io.WriteString(w, "FAIL")
	}
}
