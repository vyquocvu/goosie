package engine

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
)

const (
	maxModuleScripts    = 128
	maxModuleGraphDepth = 8
	maxModuleGraphBytes = 8 << 20
)

var errStaticModuleSubset = errors.New("module syntax is outside the supported static default-import subset")

var errModulePending = errors.New("module evaluation pending")

type moduleTokenKind uint8

const (
	moduleTokenIdentifier moduleTokenKind = iota
	moduleTokenString
	moduleTokenTemplate
	moduleTokenPunct
	moduleTokenNumber
	moduleTokenRegex
)

type moduleToken struct {
	kind       moduleTokenKind
	start, end int
	line       int
	value      string
}

type moduleRequest struct {
	spec       string
	target     string
	targetID   int
	start, end int
}

type moduleImport struct {
	local     string
	imported  string
	request   int
	namespace bool
}

type moduleExport struct {
	name      string
	local     string
	request   int
	targetID  int
	imported  string
	namespace bool
	star      bool
}

type moduleRecord struct {
	id             int
	url            string
	base           string
	name           string
	source         string
	tokens         []moduleToken
	body           string
	requests       []moduleRequest
	imports        []moduleImport
	exports        []moduleExport
	locals         map[string]bool
	depth          int
	state          uint8
	executed       bool
	running        bool
	dynImportName  string
	importMetaName string
	hasTLA         bool
	pending        bool
	blocked        bool
	failed         bool
	failErr        error
	entryReport    bool
	nonce          string
	dynamic        bool
	waiters        []*moduleRecord
}

type moduleEdit struct {
	start, end int
	text       string
}

type moduleExportRef struct {
	module int
	name   string
	ns     bool
}

type moduleLinker struct {
	session          *Session
	runtime          *js.Runtime
	documentURL      string
	deadline         time.Time
	budgetStarted    bool
	records          []*moduleRecord
	byURL            map[string]*moduleRecord
	graphBytes       int
	moduleCount      int
	registryName     string
	registryUp       bool
	registryRecords  int
	resolved         []map[string]moduleExportRef
	ambiguous        []map[string]bool
	preparedRecords  int
	preparedByURL    int
	importMap        map[string]string
	importMapScanned bool
	loadStarted      bool
	fetchMu          sync.Mutex
	fetchCache       map[string]*moduleFetchResult
}

type moduleFetchResult struct {
	body       []byte
	headers    map[string]string
	finalURL   string
	statusCode int
	fromModule bool
	err        error
	done       chan struct{}
}

const maxModulePrefetchWorkers = 8

func isModuleScript(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Data != "script" {
		return false
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Name, "type") {
			return strings.EqualFold(strings.TrimSpace(a.Value), "module")
		}
	}
	return false
}

func (s *Session) runModuleScripts(runtime *js.Runtime, root *dom.Node, baseURL string, externalLeft int, deadline time.Time) {
	if runtime == nil || root == nil {
		return
	}
	linker := s.moduleLinkerFor(runtime, baseURL, deadline)
	if linker == nil {
		return
	}
	linker.scanImportMap(root)
	externalRemaining := externalLeft
	var deferred []*dom.Node
	var visit func(*dom.Node)
	visit = func(n *dom.Node) {
		if n == nil {
			return
		}
		if isModuleScript(n) && !s.parserExecutedScripts[n] {
			if s.parserExecutedScripts == nil {
				s.parserExecutedScripts = make(map[*dom.Node]bool)
			}
			s.parserExecutedScripts[n] = true
			if scriptSrc(n) != "" && externalRemaining <= 0 {
				s.recordScriptError(errors.New("external module script limit exhausted"))
			} else if n.HasAttribute("async") {
				if scriptSrc(n) != "" {
					externalRemaining--
				}
				s.runModuleScriptNode(linker, n, baseURL)
			} else {
				deferred = append(deferred, n)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(root)
	for _, n := range deferred {
		if scriptSrc(n) != "" {
			if externalRemaining <= 0 {
				s.recordScriptError(errors.New("external module script limit exhausted"))
				continue
			}
			externalRemaining--
		}
		s.runModuleScriptNode(linker, n, baseURL)
	}
}

func (s *Session) runModuleScriptNode(linker *moduleLinker, n *dom.Node, baseURL string) {
	nonce := strings.TrimSpace(n.GetAttribute("nonce"))
	src := scriptSrc(n)
	if src == "" {
		if !linker.runtime.AllowsInlineScriptWithNonce(nonce) {
			s.recordScriptError(errors.New("inline module script blocked by Content-Security-Policy"))
			return
		}
		record, err := linker.addRecord(n.TextContent(), baseURL, "inline module", "", 1)
		if err != nil {
			s.recordScriptError(err)
			return
		}
		record.nonce = nonce
		record.entryReport = true
		if err := linker.execute(record); err != nil {
			s.recordScriptError(err)
		}
		return
	}
	abs, ok := src, true
	if !isDataURL(src) {
		abs, ok = s.resolveScriptURL(baseURL, src)
	}
	if !ok {
		s.recordScriptError(fmt.Errorf("cannot resolve module script %q", src))
		return
	}
	if !linker.scriptAllowed(abs, nonce) {
		s.recordScriptError(errors.New("module script blocked by Content-Security-Policy"))
		return
	}
	record, err := linker.loadURL(baseURL, abs, 1, nonce, false)
	if err != nil {
		s.recordScriptError(err)
		return
	}
	record.entryReport = true
	if err := linker.execute(record); err != nil {
		s.recordScriptError(err)
	}
}

func (l *moduleLinker) scriptAllowed(abs, nonce string) bool {
	if l.runtime.AllowsScriptURL(abs, l.documentURL) {
		return true
	}
	return nonce != "" && l.runtime.AllowsInlineScriptWithNonce(nonce)
}

func (s *Session) moduleLinkerFor(runtime *js.Runtime, documentURL string, deadline time.Time) *moduleLinker {
	if s == nil || runtime == nil {
		return nil
	}
	s.moduleMu.Lock()
	if s.moduleLinkers == nil {
		s.moduleLinkers = make(map[*js.Runtime]*moduleLinker)
	}
	if existing := s.moduleLinkers[runtime]; existing != nil {
		if !deadline.IsZero() && !existing.budgetStarted {
			existing.deadline = deadline
		}
		s.moduleMu.Unlock()
		return existing
	}
	linker := newModuleLinker(s, runtime, documentURL, deadline)
	if linker != nil {
		s.moduleLinkers[runtime] = linker
	}
	s.moduleMu.Unlock()
	if linker != nil {
		runtime.SetDynamicImportHandler(func(spec, referrer string) (string, error) {
			return s.dynamicImportWithLinker(linker, spec, referrer)
		})
		runtime.SetAsyncModuleCompletionHandler(func(key string, err error) {
			linker.moduleSettledByKey(key, err)
		})
	}
	return linker
}

func (s *Session) dynamicImportWithLinker(l *moduleLinker, spec, referrer string) (string, error) {
	if l == nil {
		return "", errors.New("module runtime unavailable")
	}
	l.scanImportMap(nil)
	if strings.TrimSpace(spec) == "" {
		return "", errors.New("dynamic import specifier is empty")
	}
	base := referrer
	if base == "" {
		base = l.documentURL
	}
	abs, ok := l.resolveModuleSpecifier(base, spec)
	if !ok {
		return "", fmt.Errorf("cannot resolve module import %q", spec)
	}
	l.restartFetchBudget()
	l.loadStarted = true
	nonce := ""
	if referrerRecord := l.byURL[referrer]; referrerRecord != nil {
		nonce = referrerRecord.nonce
	}
	record, err := l.loadURL(base, abs, 1, nonce, true)
	if err != nil {
		return "", err
	}
	if record.executed {
		return l.registryName + ".ns(" + strconv.Itoa(record.id) + ")", nil
	}
	if record.failed {
		return "", record.failErr
	}
	if record.pending || record.blocked {
		return "", js.ErrDynamicImportPending
	}
	if err := l.execute(record); err != nil {
		return "", err
	}
	if record.executed {
		return l.registryName + ".ns(" + strconv.Itoa(record.id) + ")", nil
	}
	return "", js.ErrDynamicImportPending
}

func newModuleLinker(s *Session, runtime *js.Runtime, documentURL string, deadline time.Time) *moduleLinker {
	if s == nil || runtime == nil {
		return nil
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil
	}
	return &moduleLinker{
		session:         s,
		runtime:         runtime,
		documentURL:     documentURL,
		deadline:        deadline,
		byURL:           make(map[string]*moduleRecord),
		registryName:    "__goosie_modules_" + hex.EncodeToString(random[:]),
		preparedRecords: -1,
		preparedByURL:   -1,
	}
}

func (l *moduleLinker) addRecord(source, base, name, url string, depth int) (*moduleRecord, error) {
	if depth > maxModuleGraphDepth {
		return nil, errors.New("module graph exceeds the 8-level depth limit")
	}
	if len(source) > js.MaxScriptBytes {
		return nil, js.ErrTooLarge
	}
	if l.graphBytes+len(source) > maxModuleGraphBytes {
		return nil, errors.New("module graph exceeds the 8 MiB admission limit")
	}
	if l.moduleCount >= maxModuleScripts {
		return nil, errors.New("module graph exceeds the 128-module admission limit")
	}
	tokens, err := lexModule(source)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	l.loadStarted = true
	record := &moduleRecord{
		id:     len(l.records),
		url:    url,
		base:   base,
		name:   name,
		source: source,
		tokens: tokens,
		locals: make(map[string]bool),
		depth:  depth,
	}
	if err := parseModule(record); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	l.records = append(l.records, record)
	l.moduleCount++
	l.graphBytes += len(source)
	if url != "" {
		l.byURL[url] = record
	}
	return record, nil
}

func (l *moduleLinker) loadURL(base, target string, depth int, nonce string, dynamic bool) (*moduleRecord, error) {
	if depth > maxModuleGraphDepth {
		return nil, errors.New("module graph exceeds the 8-level depth limit")
	}
	abs, ok := target, true
	if !isDataURL(target) {
		abs, ok = l.session.resolveScriptURL(base, target)
	}
	if !ok {
		return nil, fmt.Errorf("cannot resolve module import %q", target)
	}
	if !l.scriptAllowed(abs, nonce) {
		return nil, fmt.Errorf("module %q blocked by Content-Security-Policy", abs)
	}
	if existing := l.byURL[abs]; existing != nil {
		return existing, nil
	}
	l.beginFetchBudget()
	if time.Now().After(l.deadline) {
		return nil, errors.New("module graph fetch budget exhausted")
	}
	if l.moduleCount >= maxModuleScripts {
		return nil, errors.New("module graph exceeds the 128-module admission limit")
	}
	var body []byte
	var headers map[string]string
	finalURL := abs
	fetched := l.fetchCached(base, abs, dynamic)
	if fetched.err != nil {
		if l.session.moduleFetch == nil && l.session.scriptFetch == nil && l.session.scriptFetchContext == nil {
			return nil, fmt.Errorf("failed to fetch module %q", abs)
		}
		return nil, fmt.Errorf("failed to fetch module %q: %w", abs, fetched.err)
	}
	body = fetched.body
	headers = fetched.headers
	if fetched.finalURL != "" {
		finalURL = fetched.finalURL
	}
	if fetched.fromModule && fetched.statusCode >= 400 {
		return nil, fmt.Errorf("module %q returned HTTP %d", abs, fetched.statusCode)
	}
	if time.Now().After(l.deadline) {
		return nil, errors.New("module graph fetch budget exhausted")
	}
	if len(body) > js.MaxScriptBytes {
		return nil, fmt.Errorf("module %q: %w", abs, js.ErrTooLarge)
	}
	if !isDataURL(abs) {
		if err := validateModuleResponse(l.documentURL, abs, finalURL, headers, fetched.fromModule); err != nil {
			return nil, fmt.Errorf("module %q: %w", abs, err)
		}
	}
	if l.graphBytes+len(body) > maxModuleGraphBytes {
		return nil, errors.New("module graph exceeds the 8 MiB admission limit")
	}
	record, err := l.addRecord(string(body), abs, abs, abs, depth)
	if err != nil {
		return nil, err
	}
	record.nonce = nonce
	record.dynamic = dynamic
	return record, nil
}

func validateModuleResponse(documentURL, requestedURL, finalURL string, headers map[string]string, corsAware bool) error {
	corsURL := finalURL
	if corsURL == "" {
		corsURL = requestedURL
	}
	if corsAware && (js.IsCORSRequest(documentURL, requestedURL) || js.IsCORSRequest(documentURL, corsURL)) {
		origin := moduleOrigin(documentURL)
		if headers == nil || origin == "" || !js.CheckCORSResponse(origin, headers, false) {
			return errors.New("CORS response refused")
		}
	}
	if headers == nil {
		return nil
	}
	contentType := js.GetHeader(headers, "Content-Type")
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return fmt.Errorf("JavaScript MIME type %q refused", contentType)
	}
	switch strings.ToLower(mediaType) {
	case "application/ecmascript", "application/javascript", "application/x-ecmascript", "application/x-javascript",
		"text/ecmascript", "text/javascript", "text/javascript1.0", "text/javascript1.1", "text/javascript1.2",
		"text/javascript1.3", "text/javascript1.4", "text/javascript1.5", "text/jscript", "text/livescript":
		return nil
	default:
		return fmt.Errorf("JavaScript MIME type %q refused", contentType)
	}
}
