package engine

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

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

func (l *moduleLinker) beginFetchBudget() {
	if l.budgetStarted {
		return
	}
	l.restartFetchBudget()
}

func (l *moduleLinker) restartFetchBudget() {
	l.budgetStarted = true
	l.deadline = time.Now().Add(ScriptFetchBudget)
}

func (l *moduleLinker) fetchCached(base, abs string, dynamic bool) *moduleFetchResult {
	key := abs
	if dynamic {
		key = "\x00dynamic\x00" + abs
	}
	l.fetchMu.Lock()
	if l.fetchCache == nil {
		l.fetchCache = make(map[string]*moduleFetchResult)
	}
	if res, ok := l.fetchCache[key]; ok {
		l.fetchMu.Unlock()
		<-res.done
		return res
	}
	res := &moduleFetchResult{done: make(chan struct{})}
	l.fetchCache[key] = res
	l.fetchMu.Unlock()
	res.body, res.headers, res.finalURL, res.statusCode, res.fromModule, res.err = l.fetchModuleUncached(base, abs, dynamic)
	close(res.done)
	return res
}

func isDataURL(raw string) bool {
	return strings.HasPrefix(strings.ToLower(raw), "data:")
}

func (l *moduleLinker) fetchModuleUncached(base, abs string, dynamic bool) ([]byte, map[string]string, string, int, bool, error) {
	if isDataURL(abs) {
		source, ok := decodeDataScriptURL(abs)
		if !ok {
			return nil, nil, "", 0, false, errors.New("invalid data URL module source")
		}
		return []byte(source), nil, abs, 200, false, nil
	}
	if l.session.moduleFetch != nil {
		result, err := l.session.moduleFetch(base, abs)
		if err != nil {
			return nil, nil, "", 0, true, err
		}
		return result.Body, result.Headers, result.URL, result.StatusCode, true, nil
	}
	data, err := l.session.fetchScript(ScriptFetchContext{Dynamic: dynamic}, base, abs)
	if err != nil {
		return nil, nil, "", 0, false, err
	}
	return data, nil, "", 200, false, nil
}

func (l *moduleLinker) prefetchRequests(record *moduleRecord) {
	if len(record.requests) == 0 {
		return
	}
	targets := make([]string, 0, len(record.requests))
	seen := make(map[string]bool)
	for i := range record.requests {
		abs, ok := l.resolveModuleSpecifier(record.base, record.requests[i].spec)
		if !ok || seen[abs] {
			continue
		}
		seen[abs] = true
		targets = append(targets, abs)
	}
	if len(targets) == 0 {
		return
	}
	if remaining := maxModuleScripts - l.moduleCount; remaining <= 0 {
		return
	} else if len(targets) > remaining {
		targets = targets[:remaining]
	}
	sem := make(chan struct{}, maxModulePrefetchWorkers)
	var wg sync.WaitGroup
	for _, abs := range targets {
		sem <- struct{}{}
		wg.Add(1)
		go func(abs string) {
			defer wg.Done()
			defer func() { <-sem }()
			l.fetchCached(record.base, abs, record.dynamic)
		}(abs)
	}
	wg.Wait()
}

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
	if !linker.scriptAllowed(baseURL, nonce) {
		s.recordScriptError(errors.New("module script blocked by Content-Security-Policy"))
		return
	}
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
		if err := validateModuleResponse(l.documentURL, abs, finalURL, headers); err != nil {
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

func validateModuleResponse(documentURL, requestedURL, finalURL string, headers map[string]string) error {
	corsURL := finalURL
	if corsURL == "" {
		corsURL = requestedURL
	}
	if js.IsCORSRequest(documentURL, requestedURL) || js.IsCORSRequest(documentURL, corsURL) {
		origin := moduleOrigin(documentURL)
		if headers == nil || origin == "" || !js.CheckCORSResponse(origin, headers, false) {
			return errors.New("CORS response refused")
		}
	}
	if headers == nil {
		if js.IsCORSRequest(documentURL, corsURL) {
			return errors.New("CORS response metadata missing")
		}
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

func isImportMapScript(n *dom.Node) bool {
	if n == nil || !n.Element() || n.Data != "script" {
		return false
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Name, "type") {
			return strings.EqualFold(strings.TrimSpace(a.Value), "importmap")
		}
	}
	return false
}

func (l *moduleLinker) scanImportMap(root *dom.Node) {
	if l.importMapScanned {
		return
	}
	if root == nil && l.session != nil && l.session.Doc != nil {
		root = &l.session.Doc.Node
	}
	if root == nil {
		return
	}
	l.importMapScanned = true
	if l.loadStarted {
		return
	}
	var visit func(n *dom.Node) bool
	visit = func(n *dom.Node) bool {
		if n == nil {
			return false
		}
		if isModuleScript(n) {
			return true
		}
		if isImportMapScript(n) {
			if parsed, ok := parseImportMap(strings.TrimSpace(n.TextContent())); ok {
				l.importMap = parsed
				return true
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if visit(c) {
				return true
			}
		}
		return false
	}
	visit(root)
}

func parseImportMap(text string) (map[string]string, bool) {
	if text == "" || len(text) > js.MaxScriptBytes {
		return nil, false
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &top); err != nil {
		return nil, false
	}
	raw, ok := top["imports"]
	if !ok {
		return nil, false
	}
	var imports map[string]string
	if err := json.Unmarshal(raw, &imports); err != nil {
		return nil, false
	}
	if len(imports) > 1024 {
		return nil, false
	}
	out := make(map[string]string, len(imports))
	for key, value := range imports {
		if key == "" || len(key) > 4096 || len(value) > 4096 {
			continue
		}
		if strings.HasSuffix(key, "/") && !strings.HasSuffix(value, "/") {
			continue
		}
		if !strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "./") && !strings.HasPrefix(value, "../") && !moduleSpecifierHasScheme(value) {
			continue
		}
		out[key] = value
	}
	return out, true
}

func moduleSpecifierHasScheme(spec string) bool {
	head := spec
	if i := strings.IndexAny(head, "/?#"); i >= 0 {
		head = head[:i]
	}
	colon := strings.Index(head, ":")
	if colon <= 0 {
		return false
	}
	if c := head[0]; !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
		return false
	}
	for i := 1; i < colon; i++ {
		c := head[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func (l *moduleLinker) applyImportMap(spec string) (string, bool) {
	if len(l.importMap) == 0 || spec == "" {
		return "", false
	}
	if moduleSpecifierHasScheme(spec) {
		return "", false
	}
	if value, ok := l.importMap[spec]; ok {
		return value, true
	}
	bestKey := ""
	bestValue := ""
	for key, value := range l.importMap {
		if strings.HasSuffix(key, "/") && strings.HasPrefix(spec, key) && len(key) > len(bestKey) {
			bestKey = key
			bestValue = value
		}
	}
	if bestKey == "" {
		return "", false
	}
	return bestValue + spec[len(bestKey):], true
}

func (l *moduleLinker) resolveModuleSpecifier(base, spec string) (string, bool) {
	if isDataURL(spec) {
		return spec, true
	}
	if mapped, ok := l.applyImportMap(spec); ok {
		if isDataURL(mapped) {
			return mapped, true
		}
		return l.session.resolveScriptURL(l.documentURL, mapped)
	}
	return l.session.resolveScriptURL(base, spec)
}

func moduleOrigin(rawURL string) string {
	scheme, rest, ok := strings.Cut(rawURL, "://")
	if !ok {
		return ""
	}
	end := strings.IndexAny(rest, "/?#")
	if end >= 0 {
		rest = rest[:end]
	}
	if rest == "" {
		return ""
	}
	return strings.ToLower(scheme) + "://" + strings.ToLower(rest)
}

func (l *moduleLinker) loadGraph(record *moduleRecord, depth int) error {
	if depth > maxModuleGraphDepth {
		return errors.New("module graph exceeds the 8-level depth limit")
	}
	l.beginFetchBudget()
	if record.state == 2 || record.running {
		return nil
	}
	record.running = true
	defer func() { record.running = false }()
	l.prefetchRequests(record)
	for i := range record.requests {
		if time.Now().After(l.deadline) {
			return errors.New("module graph fetch budget exhausted")
		}
		request := &record.requests[i]
		l.loadStarted = true
		abs, ok := l.resolveModuleSpecifier(record.base, request.spec)
		if !ok {
			return fmt.Errorf("cannot resolve module import %q", request.spec)
		}
		request.target = abs
		target, err := l.loadURL(record.base, abs, depth+1, record.nonce, record.dynamic)
		if err != nil {
			return err
		}
		request.targetID = target.id
		for j := range record.exports {
			if record.exports[j].request == i {
				record.exports[j].targetID = target.id
			}
		}
		if err := l.loadGraph(target, depth+1); err != nil {
			return err
		}
	}
	record.state = 2
	return nil
}

func (l *moduleLinker) prepare(record *moduleRecord) error {
	if record.state == 2 && l.preparedRecords == len(l.records) && l.preparedByURL == len(l.byURL) && len(l.resolved) == len(l.records) {
		if err := l.validateBindings(); err != nil {
			l.preparedRecords = -1
			l.preparedByURL = -1
			return err
		}
		return nil
	}
	if err := l.loadGraph(record, record.depth); err != nil {
		l.preparedRecords = -1
		l.preparedByURL = -1
		return err
	}
	l.resolveExports()
	if err := l.validateBindings(); err != nil {
		l.preparedRecords = -1
		l.preparedByURL = -1
		return err
	}
	l.preparedRecords = len(l.records)
	l.preparedByURL = len(l.byURL)
	return nil
}

func (l *moduleLinker) resolveExports() {
	l.resolved = make([]map[string]moduleExportRef, len(l.records))
	l.ambiguous = make([]map[string]bool, len(l.records))
	for i := range l.resolved {
		l.resolved[i] = make(map[string]moduleExportRef)
		l.ambiguous[i] = make(map[string]bool)
	}
	for iteration := 0; iteration < len(l.records); iteration++ {
		next := make([]map[string]moduleExportRef, len(l.records))
		ambiguous := make([]map[string]bool, len(l.records))
		for i, record := range l.records {
			next[i] = make(map[string]moduleExportRef)
			ambiguous[i] = make(map[string]bool)
			for _, exp := range record.exports {
				if exp.star {
					continue
				}
				ref := moduleExportRef{module: i, name: exp.name}
				if exp.namespace {
					ref = moduleExportRef{module: exp.targetID, name: "*", ns: true}
				} else if exp.local == "" {
					ref = moduleExportRef{module: exp.targetID, name: exp.imported}
					if exp.targetID >= 0 && exp.targetID < len(l.resolved) {
						if chased, ok := l.resolved[exp.targetID][exp.imported]; ok {
							ref = chased
						}
					}
				}
				next[i][exp.name] = ref
			}
		}
		for i, record := range l.records {
			for _, exp := range record.exports {
				if !exp.star {
					continue
				}
				for name, ref := range l.resolved[exp.targetID] {
					if name == "default" || ambiguous[i][name] {
						continue
					}
					if existing, ok := next[i][name]; ok && existing != ref {
						delete(next[i], name)
						ambiguous[i][name] = true
						continue
					}
					next[i][name] = ref
				}
			}
		}
		l.resolved, l.ambiguous = next, ambiguous
	}
}

func (l *moduleLinker) validateBindings() error {
	for _, record := range l.records {
		seenImports := make(map[string]bool)
		for _, imp := range record.imports {
			if seenImports[imp.local] {
				return fmt.Errorf("%s: duplicate import binding %q", record.name, imp.local)
			}
			seenImports[imp.local] = true
			if record.locals[imp.local] {
				return fmt.Errorf("%s: import binding %q conflicts with a local declaration", record.name, imp.local)
			}
			if imp.namespace {
				continue
			}
			targetID := record.requests[imp.request].targetID
			if targetID < 0 || targetID >= len(l.resolved) || l.ambiguous[targetID][imp.imported] {
				return fmt.Errorf("%s: module does not provide export %q", record.name, imp.imported)
			}
			if _, ok := l.resolved[targetID][imp.imported]; !ok {
				return fmt.Errorf("%s: module does not provide export %q", record.name, imp.imported)
			}
		}
		for _, exp := range record.exports {
			if exp.local != "" && !moduleHasLocalBinding(record, exp.local) {
				return fmt.Errorf("%s: export %q has no local binding", record.name, exp.name)
			}
			if exp.local != "" || exp.star {
				continue
			}
			targetID := record.requests[exp.request].targetID
			if exp.namespace {
				if targetID < 0 || targetID >= len(l.records) {
					return fmt.Errorf("%s: unresolved namespace re-export", record.name)
				}
				continue
			}
			if targetID < 0 || targetID >= len(l.resolved) || l.ambiguous[targetID][exp.imported] {
				return fmt.Errorf("%s: module does not provide re-export %q", record.name, exp.imported)
			}
			if _, ok := l.resolved[targetID][exp.imported]; !ok {
				return fmt.Errorf("%s: module does not provide re-export %q", record.name, exp.imported)
			}
		}
	}
	return nil
}

func moduleHasLocalBinding(record *moduleRecord, name string) bool {
	if record.locals[name] {
		return true
	}
	for _, imp := range record.imports {
		if imp.local == name {
			return true
		}
	}
	return false
}

func (l *moduleLinker) execute(record *moduleRecord) error {
	if record.executed {
		return nil
	}
	if record.failed {
		return record.failErr
	}
	if err := l.prepare(record); err != nil {
		return err
	}
	if err := l.ensureRegistry(); err != nil {
		return err
	}
	err := l.executeRecord(record)
	if errors.Is(err, errModulePending) {
		return nil
	}
	if err != nil {
		record.entryReport = false
		return err
	}
	return nil
}

func (l *moduleLinker) moduleSettledByKey(key string, err error) {
	idx := strings.LastIndex(key, ":")
	if idx < 0 {
		return
	}
	id, convErr := strconv.Atoi(key[idx+1:])
	if convErr != nil || id < 0 || id >= len(l.records) {
		return
	}
	l.moduleSettled(l.records[id], err)
}

func (l *moduleLinker) moduleSettled(record *moduleRecord, err error) {
	if record == nil || !record.pending {
		return
	}
	record.pending = false
	waiters := record.waiters
	record.waiters = nil
	if err != nil {
		record.failed = true
		record.failErr = err
		if record.entryReport {
			record.entryReport = false
			l.session.recordScriptError(err)
		}
		for _, waiter := range waiters {
			l.failRecord(waiter, err)
		}
		return
	}
	record.executed = true
	for _, waiter := range waiters {
		l.resumeRecord(waiter)
	}
}

func (l *moduleLinker) resumeRecord(record *moduleRecord) {
	if record.executed || record.failed || record.pending {
		return
	}
	record.blocked = false
	err := l.executeRecord(record)
	if errors.Is(err, errModulePending) {
		return
	}
	if err != nil {
		l.failRecord(record, err)
		return
	}
	waiters := record.waiters
	record.waiters = nil
	for _, waiter := range waiters {
		l.resumeRecord(waiter)
	}
}

func (l *moduleLinker) failRecord(record *moduleRecord, err error) {
	if record.executed {
		return
	}
	if !record.failed {
		record.failed = true
		record.failErr = err
	}
	record.blocked = false
	if record.entryReport {
		record.entryReport = false
		l.session.recordScriptError(err)
	}
	waiters := record.waiters
	record.waiters = nil
	for _, waiter := range waiters {
		l.failRecord(waiter, err)
	}
}

func (l *moduleLinker) markFailed(record *moduleRecord, err error) {
	if record.executed || record.failed {
		return
	}
	record.failed = true
	record.failErr = err
}

func (l *moduleLinker) registerWaiter(dep, waiter *moduleRecord) {
	for _, existing := range dep.waiters {
		if existing == waiter {
			waiter.blocked = true
			return
		}
	}
	dep.waiters = append(dep.waiters, waiter)
	waiter.blocked = true
}

func (l *moduleLinker) executeRecord(record *moduleRecord) error {
	if record.executed {
		return nil
	}
	if record.failed {
		return record.failErr
	}
	if record.pending {
		return errModulePending
	}
	if record.running {
		return nil
	}
	record.running = true
	defer func() { record.running = false }()
	for _, request := range record.requests {
		target := l.records[request.targetID]
		if err := l.executeRecord(target); err != nil {
			if errors.Is(err, errModulePending) {
				l.registerWaiter(target, record)
				return errModulePending
			}
			l.markFailed(record, err)
			return err
		}
	}
	wrapped, err := l.wrapModule(record)
	if err != nil {
		l.markFailed(record, err)
		return err
	}
	if record.hasTLA {
		record.pending = true
		if err := l.runtime.Run(wrapped, record.name); err != nil {
			record.pending = false
			l.markFailed(record, err)
			return err
		}
		return errModulePending
	}
	if err := l.runtime.Run(wrapped, record.name); err != nil {
		l.markFailed(record, err)
		return err
	}
	record.executed = true
	return nil
}

func (l *moduleLinker) ensureRegistry() error {
	if l.registryUp {
		if l.registryRecords == len(l.records) {
			return nil
		}
		encoded, err := l.registryEntries(l.registryRecords)
		if err != nil {
			return err
		}
		source := l.registryName + ".extend(" + string(encoded) + ");"
		if err := l.runtime.Run(source, "module graph"); err != nil {
			return err
		}
		l.registryRecords = len(l.records)
		return nil
	}
	source, err := l.registrySource()
	if err != nil {
		return err
	}
	if err := l.runtime.Run(source, "module graph"); err != nil {
		return err
	}
	l.registryUp = true
	l.registryRecords = len(l.records)
	return nil
}

func (l *moduleLinker) closeRegistry() {
	if !l.registryUp {
		return
	}
	_ = l.runtime.Run("delete globalThis["+strconv.Quote(l.registryName)+"];", "module graph")
	l.registryUp = false
}

func (l *moduleLinker) registrySource() (string, error) {
	encoded, err := l.registryEntries(0)
	if err != nil {
		return "", err
	}
	var source strings.Builder
	source.WriteString("Object.defineProperty(globalThis,")
	source.WriteString(strconv.Quote(l.registryName))
	source.WriteString(",{configurable:true,value:(function(){var records=")
	source.Write(encoded)
	source.WriteString(`;var graph={extend:function(entries){Array.prototype.push.apply(records,entries);},ns:function(id){var rec=records[id];if(!rec.n){rec.n=Object.create(null);Object.keys(rec.e).forEach(function(name){Object.defineProperty(rec.n,name,{enumerable:true,get:function(){return graph.get(id,name);}});});Object.preventExtensions(rec.n);}return rec.n;},get:function(id,name){var rec=records[id];if(!rec.r){throw new ReferenceError("module binding accessed before initialization");}var ref=rec.e[name];if(!ref){throw new SyntaxError("module does not provide export "+name);}if(ref[2]){return graph.ns(ref[0]);}var target=records[ref[0]];if(!target.r){throw new ReferenceError("module binding accessed before initialization");}if(!Object.prototype.hasOwnProperty.call(target.v,ref[1])){throw new SyntaxError("module does not provide export "+ref[1]);}return target.v[ref[1]];},imports:function(id){var rec=records[id],env=Object.create(null);Object.keys(rec.i).forEach(function(local){var ref=rec.i[local];Object.defineProperty(env,local,{enumerable:true,get:function(){if(ref[2]){return graph.ns(ref[0]);}return graph.get(ref[0],ref[1]);},set:function(){throw new TypeError("module imports are read-only");}});});return env;},set:function(id,value){var rec=records[id];rec.v=value;rec.r=true;}};return graph;})()});`)
	return source.String(), nil
}

func (l *moduleLinker) registryEntries(start int) ([]byte, error) {
	type registryRecord struct {
		Exports map[string][3]any `json:"e"`
		Imports map[string][3]any `json:"i"`
	}
	entries := make([]registryRecord, len(l.records)-start)
	for i := start; i < len(l.records); i++ {
		record := l.records[i]
		entries[i-start].Exports = make(map[string][3]any)
		entries[i-start].Imports = make(map[string][3]any)
		for name, ref := range l.resolved[i] {
			entries[i-start].Exports[name] = [3]any{ref.module, ref.name, ref.ns}
		}
		for _, imp := range record.imports {
			targetID := record.requests[imp.request].targetID
			if imp.namespace {
				entries[i-start].Imports[imp.local] = [3]any{targetID, "*", true}
				continue
			}
			ref := l.resolved[targetID][imp.imported]
			entries[i-start].Imports[imp.local] = [3]any{ref.module, ref.name, ref.ns}
		}
	}
	return json.Marshal(entries)
}

func (l *moduleLinker) wrapModule(record *moduleRecord) (string, error) {
	graphName := l.uniqueName(record, "__goosieGraph")
	idName := l.uniqueName(record, "__goosieModuleID")
	importsName := l.uniqueName(record, "__goosieImports")
	exportsName := l.uniqueName(record, "__goosieExports")
	params := []string{graphName, idName, importsName}
	args := []string{l.registryName, strconv.Itoa(record.id), l.registryName + ".imports(" + strconv.Itoa(record.id) + ")"}
	recordURL := moduleRecordURL(record)
	if record.dynImportName != "" {
		params = append(params, record.dynImportName)
		args = append(args, "(function(spec){return __goosieDynamicImport__(spec,"+strconv.Quote(recordURL)+");})")
	}
	if record.importMetaName != "" {
		params = append(params, record.importMetaName)
		args = append(args, "({url:"+strconv.Quote(recordURL)+",resolve:function(spec){return new URL(String(spec),"+strconv.Quote(recordURL)+").href;}})")
	}
	funcKeyword := "(function("
	settlePrefix := ""
	settleSuffix := ""
	if record.hasTLA {
		key := l.registryName + ":" + strconv.Itoa(record.id)
		funcKeyword = "(async function("
		settlePrefix = "__goosieAsyncModuleStart__(" + strconv.Quote(key) + ");"
		settleSuffix = ".then(function(){__goosieAsyncModuleSettled__(" + strconv.Quote(key) + ");},function(__goosieSettleErr){__goosieAsyncModuleSettled__(" + strconv.Quote(key) + ",__goosieSettleErr);})"
	}
	var source strings.Builder
	source.WriteString(settlePrefix)
	fmt.Fprintf(&source, "%s%s){var %s=Object.create(null);with(%s){\n", funcKeyword, strings.Join(params, ","), exportsName, importsName)
	source.WriteString(record.body)
	source.WriteByte('\n')
	names := make([]string, 0, len(record.exports))
	for _, exp := range record.exports {
		if exp.local != "" {
			names = append(names, exp.name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		local := ""
		for _, exp := range record.exports {
			if exp.name == name && exp.local != "" {
				local = exp.local
				break
			}
		}
		fmt.Fprintf(&source, "Object.defineProperty(%s,%s,{enumerable:true,get:function(){return %s;}});\n", exportsName, strconv.Quote(name), local)
	}
	fmt.Fprintf(&source, "}%s.set(%s,%s);}).call(undefined,%s)%s;", graphName, idName, exportsName, strings.Join(args, ","), settleSuffix)
	if len(source.String()) > js.MaxScriptBytes {
		return "", js.ErrTooLarge
	}
	return source.String(), nil
}

func (l *moduleLinker) uniqueName(record *moduleRecord, base string) string {
	name := base
	for {
		used := false
		for _, token := range record.tokens {
			if token.kind == moduleTokenIdentifier && token.value == name {
				used = true
				break
			}
		}
		if !used {
			return name
		}
		name += "_"
	}
}

func (s *Session) executeDefaultImportModule(runtime *js.Runtime, source, baseURL, name string, deadline time.Time, graphBytes, moduleCount *int) error {
	linker := s.moduleLinkerFor(runtime, baseURL, deadline)
	if linker == nil {
		return errors.New("module runtime unavailable")
	}
	linker.scanImportMap(nil)
	record, err := linker.addRecord(source, baseURL, name, "", 1)
	if err != nil {
		return err
	}
	if graphBytes != nil {
		*graphBytes = linker.graphBytes
	}
	if moduleCount != nil {
		*moduleCount = linker.moduleCount
	}
	record.entryReport = true
	return linker.execute(record)
}

func parseModule(record *moduleRecord) error {
	tokens := record.tokens
	var edits []moduleEdit
	depth := 0
	for i := 0; i < len(tokens); {
		token := tokens[i]
		if depth != 0 || token.kind != moduleTokenIdentifier || (token.value != "import" && token.value != "export") {
			depth += moduleDepthDelta(token)
			i++
			continue
		}
		if token.value == "import" {
			if i+1 < len(tokens) && (tokens[i+1].value == "(" || tokens[i+1].value == ".") {
				depth += moduleDepthDelta(token)
				i++
				continue
			}
			end, imports, _, err := parseModuleImport(record, tokens, i)
			if err != nil {
				return err
			}
			edits = append(edits, moduleEdit{start: token.start, end: tokens[end-1].end, text: ""})
			record.imports = append(record.imports, imports...)
			depth += moduleDepthRange(tokens, i, end)
			i = end
			continue
		}
		end, exports, declarationEdits, err := parseModuleExport(record, tokens, i)
		if err != nil {
			return err
		}
		edits = append(edits, declarationEdits...)
		record.exports = append(record.exports, exports...)
		depth += moduleDepthRange(tokens, i, end)
		i = end
	}
	if err := collectModuleLocals(record); err != nil {
		return err
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var body strings.Builder
	cursor := 0
	for _, edit := range edits {
		if edit.start < cursor || edit.end < edit.start {
			return errors.New("overlapping module declarations")
		}
		body.WriteString(record.source[cursor:edit.start])
		body.WriteString(edit.text)
		cursor = edit.end
	}
	body.WriteString(record.source[cursor:])
	record.body = body.String()
	if err := rewriteModuleDynamicAndMeta(record); err != nil {
		return err
	}
	record.hasTLA = moduleHasTopLevelAwait(tokens)
	return nil
}

type moduleAwaitFrame struct {
	funcBody bool
	arrow    bool
}

func moduleHasTopLevelAwait(tokens []moduleToken) bool {
	var stack []moduleAwaitFrame
	funcDepth := 0
	push := func(frame moduleAwaitFrame) {
		stack = append(stack, frame)
		if frame.funcBody {
			funcDepth++
		}
	}
	pop := func() {
		if len(stack) == 0 {
			return
		}
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top.funcBody {
			funcDepth--
		}
	}
	popArrow := func() {
		if len(stack) > 0 && stack[len(stack)-1].arrow {
			pop()
		}
	}
	for i, token := range tokens {
		if len(stack) > 0 && stack[len(stack)-1].arrow && i > 0 && token.line > tokens[i-1].line && tokens[i-1].value != "=>" && !moduleExpressionContinues(token) {
			popArrow()
		}
		if token.kind == moduleTokenIdentifier && token.value == "await" && funcDepth == 0 && !moduleAwaitExcluded(tokens, i) {
			return true
		}
		if token.kind != moduleTokenPunct {
			continue
		}
		switch token.value {
		case ",", ";":
			popArrow()
		case "(", "[", "${":
			push(moduleAwaitFrame{})
		case "{":
			push(moduleAwaitFrame{funcBody: moduleBraceOpensFunction(tokens, i)})
		case ")", "]", "}":
			popArrow()
			pop()
		case "=>":
			if i+1 >= len(tokens) || tokens[i+1].value != "{" {
				push(moduleAwaitFrame{funcBody: true, arrow: true})
			}
		}
	}
	return false
}

func moduleBraceOpensFunction(tokens []moduleToken, index int) bool {
	if index == 0 {
		return false
	}
	prev := tokens[index-1]
	if prev.value == "=>" {
		return true
	}
	if prev.value != ")" {
		return false
	}
	open := moduleMatchingParenOpen(tokens, index-1)
	if open <= 0 {
		return false
	}
	switch tokens[open-1].value {
	case "if", "for", "while", "switch", "with", "catch":
		return false
	}
	return true
}

func moduleMatchingParenOpen(tokens []moduleToken, closeIndex int) int {
	depth := 0
	for i := closeIndex; i >= 0; i-- {
		if tokens[i].kind != moduleTokenPunct {
			continue
		}
		if tokens[i].value == ")" {
			depth++
		} else if tokens[i].value == "(" {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func moduleMatchingParenClose(tokens []moduleToken, openIndex int) int {
	depth := 0
	for i := openIndex; i < len(tokens); i++ {
		if tokens[i].kind != moduleTokenPunct {
			continue
		}
		if tokens[i].value == "(" {
			depth++
		} else if tokens[i].value == ")" {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func moduleAwaitExcluded(tokens []moduleToken, index int) bool {
	if index > 0 && (tokens[index-1].value == "." || tokens[index-1].value == "?.") {
		return true
	}
	if index+1 >= len(tokens) {
		return false
	}
	next := tokens[index+1]
	if next.value == ":" {
		return true
	}
	if next.value == "(" && !(index > 0 && tokens[index-1].value == "for") {
		closeIndex := moduleMatchingParenClose(tokens, index+1)
		if closeIndex >= 0 && closeIndex+1 < len(tokens) && tokens[closeIndex+1].value == "{" {
			return true
		}
	}
	return false
}

func moduleFreshName(tokens []moduleToken, base string) string {
	name := base
	for {
		used := false
		for _, token := range tokens {
			if token.kind == moduleTokenIdentifier && token.value == name {
				used = true
				break
			}
		}
		if !used {
			return name
		}
		name += "_"
	}
}

func moduleRecordURL(record *moduleRecord) string {
	if record.url != "" {
		return record.url
	}
	return record.base
}

func rewriteModuleDynamicAndMeta(record *moduleRecord) error {
	if !strings.Contains(record.body, "import") {
		return nil
	}
	tokens, err := lexModule(record.body)
	if err != nil {
		return err
	}
	dynName := moduleFreshName(tokens, "__goosieDynamicImport")
	metaName := moduleFreshName(tokens, "__goosieImportMeta")
	var edits []moduleEdit
	for i, token := range tokens {
		if token.kind != moduleTokenIdentifier || token.value != "import" {
			continue
		}
		if i > 0 && (tokens[i-1].value == "." || tokens[i-1].value == "?.") {
			continue
		}
		if i+1 < len(tokens) && tokens[i+1].value == "(" {
			edits = append(edits, moduleEdit{start: token.start, end: token.end, text: dynName})
			record.dynImportName = dynName
			continue
		}
		if i+2 < len(tokens) && tokens[i+1].value == "." && tokens[i+2].kind == moduleTokenIdentifier && tokens[i+2].value == "meta" {
			edits = append(edits, moduleEdit{start: token.start, end: tokens[i+2].end, text: metaName})
			record.importMetaName = metaName
		}
	}
	if len(edits) == 0 {
		return nil
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var body strings.Builder
	cursor := 0
	for _, edit := range edits {
		if edit.start < cursor || edit.end < edit.start {
			return errors.New("overlapping module declarations")
		}
		body.WriteString(record.body[cursor:edit.start])
		body.WriteString(edit.text)
		cursor = edit.end
	}
	body.WriteString(record.body[cursor:])
	record.body = body.String()
	return nil
}

func moduleDepthDelta(token moduleToken) int {
	if token.kind != moduleTokenPunct {
		return 0
	}
	switch token.value {
	case "{", "${", "(", "[":
		return 1
	case "}", ")", "]":
		return -1
	}
	return 0
}

func moduleBraceDelta(token moduleToken) int {
	if token.kind != moduleTokenPunct {
		return 0
	}
	switch token.value {
	case "{", "${":
		return 1
	case "}":
		return -1
	}
	return 0
}

func moduleDepthRange(tokens []moduleToken, start, end int) int {
	depth := 0
	for i := start; i < end; i++ {
		depth += moduleDepthDelta(tokens[i])
	}
	return depth
}

func parseModuleImport(record *moduleRecord, tokens []moduleToken, start int) (int, []moduleImport, []moduleRequest, error) {
	i := start + 1
	if i >= len(tokens) {
		return 0, nil, nil, errors.New("incomplete import declaration")
	}
	var imports []moduleImport
	var requestIndex int
	if tokens[i].kind == moduleTokenString {
		spec, err := tokens[i].value, error(nil)
		requestIndex = len(record.requests)
		record.requests = append(record.requests, moduleRequest{spec: spec, start: tokens[i].start, end: tokens[i].end})
		i++
		return moduleDeclarationEnd(tokens, i), imports, record.requests[requestIndex:], err
	}
	if tokens[i].kind == moduleTokenIdentifier {
		imports = append(imports, moduleImport{local: tokens[i].value, imported: "default", request: len(record.requests)})
		i++
		if i < len(tokens) && tokens[i].value == "," {
			i++
		} else {
			if err := parseImportFrom(record, tokens, &i, &imports); err != nil {
				return 0, nil, nil, err
			}
			return moduleDeclarationEnd(tokens, i), imports, record.requests[len(record.requests)-1:], nil
		}
	}
	if i < len(tokens) && tokens[i].value == "*" {
		i++
		if i >= len(tokens) || tokens[i].value != "as" || i+1 >= len(tokens) || tokens[i+1].kind != moduleTokenIdentifier {
			return 0, nil, nil, errors.New("namespace import requires an identifier")
		}
		imports = append(imports, moduleImport{local: tokens[i+1].value, request: len(record.requests), namespace: true})
		i += 2
	} else if i < len(tokens) && tokens[i].value == "{" {
		named, next, err := parseImportNames(tokens, i, len(record.requests))
		if err != nil {
			return 0, nil, nil, err
		}
		imports = append(imports, named...)
		i = next
	} else {
		return 0, nil, nil, errors.New("import clause is unsupported")
	}
	if err := parseImportFrom(record, tokens, &i, &imports); err != nil {
		return 0, nil, nil, err
	}
	requestStart := len(record.requests) - 1
	return moduleDeclarationEnd(tokens, i), imports, record.requests[requestStart:], nil
}

func parseImportFrom(record *moduleRecord, tokens []moduleToken, index *int, imports *[]moduleImport) error {
	i := *index
	if i >= len(tokens) || tokens[i].value != "from" || i+1 >= len(tokens) || tokens[i+1].kind != moduleTokenString {
		return errors.New("import clause requires a module specifier")
	}
	request := len(record.requests)
	record.requests = append(record.requests, moduleRequest{spec: tokens[i+1].value, start: tokens[i+1].start, end: tokens[i+1].end})
	for j := range *imports {
		if (*imports)[j].request < 0 {
			(*imports)[j].request = request
		}
	}
	*index = moduleDeclarationEnd(tokens, i+2)
	return nil
}

func parseImportNames(tokens []moduleToken, start, request int) ([]moduleImport, int, error) {
	var imports []moduleImport
	i := start + 1
	for {
		if i >= len(tokens) {
			return nil, 0, errors.New("unterminated named import")
		}
		if tokens[i].value == "}" {
			return imports, i + 1, nil
		}
		if tokens[i].kind != moduleTokenIdentifier && tokens[i].kind != moduleTokenString {
			return nil, 0, errors.New("named import requires an identifier")
		}
		imported := tokens[i].value
		i++
		local := imported
		if i < len(tokens) && tokens[i].value == "as" {
			if i+1 >= len(tokens) || tokens[i+1].kind != moduleTokenIdentifier {
				return nil, 0, errors.New("import alias requires an identifier")
			}
			local = tokens[i+1].value
			i += 2
		} else if tokens[i-1].kind == moduleTokenString {
			return nil, 0, errors.New("string-named import requires an alias")
		}
		imports = append(imports, moduleImport{local: local, imported: imported, request: request})
		if i >= len(tokens) {
			return nil, 0, errors.New("unterminated named import")
		}
		if tokens[i].value == "," {
			i++
			continue
		}
		if tokens[i].value != "}" {
			return nil, 0, errors.New("named import requires a comma")
		}
	}
}

func moduleDeclarationEnd(tokens []moduleToken, index int) int {
	if index < len(tokens) && tokens[index].value == ";" {
		return index + 1
	}
	return index
}

func parseModuleExport(record *moduleRecord, tokens []moduleToken, start int) (int, []moduleExport, []moduleEdit, error) {
	i := start + 1
	if i >= len(tokens) {
		return 0, nil, nil, errors.New("incomplete export declaration")
	}
	if tokens[i].value == "default" {
		return parseDefaultExport(record, tokens, start, i+1)
	}
	if tokens[i].value == "{" {
		exports, next, err := parseExportNames(record, tokens, i)
		if err != nil {
			return 0, nil, nil, err
		}
		end := moduleDeclarationEnd(tokens, next)
		return end, exports, []moduleEdit{{start: tokens[start].start, end: tokens[end-1].end}}, nil
	}
	if tokens[i].value == "*" {
		i++
		namespace := false
		name := ""
		if i < len(tokens) && tokens[i].value == "as" {
			if i+1 >= len(tokens) || (tokens[i+1].kind != moduleTokenIdentifier && tokens[i+1].kind != moduleTokenString) {
				return 0, nil, nil, errors.New("namespace re-export requires a name")
			}
			namespace = true
			name = tokens[i+1].value
			i += 2
		}
		request, next, err := parseExportFrom(record, tokens, i)
		if err != nil {
			return 0, nil, nil, err
		}
		exp := moduleExport{request: request, namespace: namespace, star: !namespace}
		if namespace {
			exp.name = name
		}
		end := moduleDeclarationEnd(tokens, next)
		return end, []moduleExport{exp}, []moduleEdit{{start: tokens[start].start, end: tokens[end-1].end}}, nil
	}
	declarationStart := i
	if tokens[i].value == "async" && i+1 < len(tokens) && tokens[i+1].value == "function" {
		i++
	}
	switch tokens[i].value {
	case "const", "let", "var":
		names, next, err := parseVariableDeclaration(tokens, i)
		if err != nil {
			return 0, nil, nil, err
		}
		var exports []moduleExport
		for _, name := range names {
			record.locals[name] = true
			exports = append(exports, moduleExport{name: name, local: name})
		}
		return next, exports, []moduleEdit{{start: tokens[start].start, end: tokens[declarationStart].start}}, nil
	case "function", "class":
		name, end, err := parseNamedFunctionOrClass(tokens, i)
		if err != nil {
			return 0, nil, nil, err
		}
		record.locals[name] = true
		return end, []moduleExport{{name: name, local: name}}, []moduleEdit{{start: tokens[start].start, end: tokens[declarationStart].start}}, nil
	default:
		return 0, nil, nil, fmt.Errorf("%w: export declaration", errStaticModuleSubset)
	}
}

func parseDefaultExport(record *moduleRecord, tokens []moduleToken, start, expressionStart int) (int, []moduleExport, []moduleEdit, error) {
	synthetic := record.defaultName()
	i := expressionStart
	if i < len(tokens) && tokens[i].value == "async" && i+1 < len(tokens) && tokens[i+1].value == "function" {
		i++
	}
	if i < len(tokens) && (tokens[i].value == "function" || tokens[i].value == "class") {
		name := ""
		nameIndex := i + 1
		if nameIndex < len(tokens) && tokens[nameIndex].value == "*" {
			nameIndex++
		}
		if nameIndex < len(tokens) && tokens[nameIndex].kind == moduleTokenIdentifier {
			name = tokens[nameIndex].value
		}
		declarationEnd, err := functionOrClassEnd(tokens, i)
		if err != nil {
			return 0, nil, nil, err
		}
		record.locals[synthetic] = true
		if name != "" {
			text := record.source[tokens[i].start:tokens[declarationEnd-1].end] + "\nconst " + synthetic + " = " + name + ";"
			return declarationEnd, []moduleExport{{name: "default", local: synthetic}}, []moduleEdit{{start: tokens[start].start, end: tokens[declarationEnd-1].end, text: text}}, nil
		}
		text := "const " + synthetic + " = " + record.source[tokens[i].start:tokens[declarationEnd-1].end] + ";"
		return declarationEnd, []moduleExport{{name: "default", local: synthetic}}, []moduleEdit{{start: tokens[start].start, end: tokens[declarationEnd-1].end, text: text}}, nil
	}
	expressionEnd, err := moduleExpressionEnd(tokens, expressionStart)
	if err != nil {
		return 0, nil, nil, err
	}
	text := "const " + synthetic + " = (" + record.source[tokens[expressionStart].start:tokens[expressionEnd-1].end] + ");"
	record.locals[synthetic] = true
	return expressionEnd, []moduleExport{{name: "default", local: synthetic}}, []moduleEdit{{start: tokens[start].start, end: tokens[expressionEnd-1].end, text: text}}, nil
}

func (r *moduleRecord) defaultName() string {
	name := "__goosieDefault"
	for {
		used := false
		for _, token := range r.tokens {
			if token.kind == moduleTokenIdentifier && token.value == name {
				used = true
				break
			}
		}
		if !used {
			return name
		}
		name += "_"
	}
}

func parseExportNames(record *moduleRecord, tokens []moduleToken, start int) ([]moduleExport, int, error) {
	var exports []moduleExport
	var origins []string
	request := -1
	i := start + 1
	for {
		if i >= len(tokens) {
			return nil, 0, errors.New("unterminated export list")
		}
		if tokens[i].value == "}" {
			i++
			break
		}
		if tokens[i].kind != moduleTokenIdentifier && tokens[i].kind != moduleTokenString {
			return nil, 0, errors.New("export list requires an identifier")
		}
		local := tokens[i].value
		name := local
		i++
		if i < len(tokens) && tokens[i].value == "as" {
			if i+1 >= len(tokens) || (tokens[i+1].kind != moduleTokenIdentifier && tokens[i+1].kind != moduleTokenString) {
				return nil, 0, errors.New("export alias requires a name")
			}
			name = tokens[i+1].value
			i += 2
		} else if tokens[i-1].kind == moduleTokenString {
			return nil, 0, errors.New("string-named export requires an alias")
		}
		exports = append(exports, moduleExport{name: name, local: local})
		origins = append(origins, local)
		if i >= len(tokens) {
			return nil, 0, errors.New("unterminated export list")
		}
		if tokens[i].value == "," {
			i++
			continue
		}
		if tokens[i].value != "}" {
			return nil, 0, errors.New("export list requires a comma")
		}
	}
	if i < len(tokens) && tokens[i].value == "from" {
		var err error
		request, i, err = parseExportFrom(record, tokens, i)
		if err != nil {
			return nil, 0, err
		}
		for j := range exports {
			exports[j].local = ""
			exports[j].imported = origins[j]
			exports[j].request = request
		}
	}
	return exports, i, nil
}

func parseExportFrom(record *moduleRecord, tokens []moduleToken, index int) (int, int, error) {
	if index >= len(tokens) || tokens[index].value != "from" || index+1 >= len(tokens) || tokens[index+1].kind != moduleTokenString {
		return 0, 0, errors.New("re-export requires a module specifier")
	}
	request := len(record.requests)
	record.requests = append(record.requests, moduleRequest{spec: tokens[index+1].value, start: tokens[index+1].start, end: tokens[index+1].end})
	return request, moduleDeclarationEnd(tokens, index+2), nil
}

func parseNamedFunctionOrClass(tokens []moduleToken, start int) (string, int, error) {
	i := start + 1
	if i < len(tokens) && tokens[i].value == "*" {
		i++
	}
	if i >= len(tokens) || tokens[i].kind != moduleTokenIdentifier {
		return "", 0, errors.New("exported declaration requires a name")
	}
	name := tokens[i].value
	end, err := functionOrClassEnd(tokens, start)
	return name, end, err
}

func functionOrClassEnd(tokens []moduleToken, start int) (int, error) {
	i := start + 1
	if i < len(tokens) && tokens[i].value == "*" {
		i++
	}
	if i < len(tokens) && tokens[i].kind == moduleTokenIdentifier {
		i++
	}
	parenDepth := 0
	for ; i < len(tokens); i++ {
		token := tokens[i]
		if token.kind != moduleTokenPunct {
			continue
		}
		switch token.value {
		case "(":
			parenDepth++
		case ")":
			parenDepth--
		case "{":
			if parenDepth == 0 {
				return matchingBraceEnd(tokens, i), nil
			}
		}
	}
	return 0, errors.New("declaration has no body")
}

func matchingBraceEnd(tokens []moduleToken, start int) int {
	depth := 0
	for i := start; i < len(tokens); i++ {
		delta := moduleBraceDelta(tokens[i])
		if delta > 0 {
			depth++
		} else if delta < 0 {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(tokens)
}

func moduleExpressionEnd(tokens []moduleToken, start int) (int, error) {
	if start >= len(tokens) {
		return 0, errors.New("default export requires an expression")
	}
	depth := 0
	last := start
	for i := start; i < len(tokens); i++ {
		token := tokens[i]
		delta := moduleDepthDelta(token)
		if delta > 0 {
			depth++
		} else if delta < 0 {
			if depth == 0 {
				return i, nil
			}
			depth--
		}
		if token.kind == moduleTokenPunct && token.value == ";" && depth == 0 {
			return i, nil
		}
		if depth == 0 && i > start && tokens[i].line > tokens[i-1].line && !moduleExpressionContinues(tokens[i]) {
			return i, nil
		}
		last = i + 1
	}
	return last, nil
}

func moduleExpressionContinues(token moduleToken) bool {
	switch token.value {
	case ".", "?.", "[", "(", ",", "?", ":", "=", "+", "-", "*", "/", "%", "**", "&&", "||", "??", "&", "|", "^", "==", "===", "!=", "!==", "<", ">", "<=", ">=", "<<", ">>", ">>>", "in", "instanceof":
		return true
	}
	return token.kind == moduleTokenTemplate
}

func parseVariableDeclaration(tokens []moduleToken, start int) ([]string, int, error) {
	var names []string
	i := start + 1
	for {
		bound, next, err := parseBindingPattern(tokens, i)
		if err != nil {
			return nil, 0, err
		}
		names = append(names, bound...)
		i = next
		depth := 0
		for i < len(tokens) {
			value := tokens[i].value
			if depth == 0 && (value == ";" || value == ",") {
				break
			}
			if depth == 0 && i > next && tokens[i].line > tokens[i-1].line && moduleStatementStarts(tokens[i]) {
				return names, i, nil
			}
			depth += moduleDepthDelta(tokens[i])
			i++
		}
		if i >= len(tokens) {
			return names, i, nil
		}
		if tokens[i].value == ";" {
			return names, i + 1, nil
		}
		i++
	}
}

func parseBindingPattern(tokens []moduleToken, start int) ([]string, int, error) {
	if start >= len(tokens) {
		return nil, 0, errors.New("variable declaration requires a binding")
	}
	if tokens[start].kind == moduleTokenIdentifier {
		return []string{tokens[start].value}, start + 1, nil
	}
	open := tokens[start].value
	if open != "{" && open != "[" {
		return nil, 0, errors.New("destructured export declaration is unsupported")
	}
	close := "}"
	if open == "[" {
		close = "]"
	}
	var names []string
	i := start + 1
	for {
		if i >= len(tokens) {
			return nil, 0, errors.New("unterminated binding pattern")
		}
		if tokens[i].value == close {
			return names, i + 1, nil
		}
		if tokens[i].value == "," {
			i++
			continue
		}
		if tokens[i].value == "..." {
			i++
		}
		if open == "{" {
			if tokens[i].kind != moduleTokenIdentifier && tokens[i].kind != moduleTokenString {
				return nil, 0, errors.New("object binding requires a property name")
			}
			i++
			if i < len(tokens) && tokens[i].value == ":" {
				i++
			}
		}
		bound, next, err := parseBindingPattern(tokens, i)
		if err != nil {
			return nil, 0, err
		}
		names = append(names, bound...)
		i = next
		if i < len(tokens) && tokens[i].value == "=" {
			i = skipModuleExpression(tokens, i+1, close)
		}
		if i < len(tokens) && tokens[i].value == "," {
			i++
			continue
		}
		if i >= len(tokens) || tokens[i].value != close {
			return nil, 0, errors.New("binding pattern requires a comma")
		}
	}
}

func skipModuleExpression(tokens []moduleToken, start int, stop string) int {
	depth := 0
	for i := start; i < len(tokens); i++ {
		value := tokens[i].value
		if depth == 0 && (value == "," || value == stop) {
			return i
		}
		switch value {
		case "(", "[", "{", "${":
			depth++
		case ")", "]", "}":
			depth--
		}
	}
	return len(tokens)
}

func moduleDeclarationStartAt(tokens []moduleToken, index int) bool {
	if index == 0 {
		return true
	}
	previous := tokens[index-1]
	switch previous.value {
	case ";", "{", "}", "export":
		return true
	}
	return tokens[index].line > previous.line
}

func moduleStatementStarts(token moduleToken) bool {
	if token.kind != moduleTokenIdentifier {
		return false
	}
	switch token.value {
	case "const", "let", "var", "function", "class", "if", "for", "while", "switch", "return", "throw", "try", "import", "export":
		return true
	}
	return false
}

func collectModuleLocals(record *moduleRecord) error {
	tokens := record.tokens
	depth := 0
	for i := 0; i < len(tokens); i++ {
		if depth == 0 && tokens[i].kind == moduleTokenIdentifier && moduleDeclarationStartAt(tokens, i) {
			next := i
			switch tokens[i].value {
			case "const", "let", "var":
				names, end, err := parseVariableDeclaration(tokens, i)
				if err != nil {
					return err
				}
				for _, name := range names {
					record.locals[name] = true
				}
				next = end
			case "function", "class":
				name, end, err := parseNamedFunctionOrClass(tokens, i)
				if err != nil {
					return err
				}
				record.locals[name] = true
				next = end
			case "async":
				if i+1 < len(tokens) && tokens[i+1].value == "function" {
					name, end, err := parseNamedFunctionOrClass(tokens, i+1)
					if err != nil {
						return err
					}
					record.locals[name] = true
					next = end
				}
			}
			if next > i {
				depth += moduleDepthRange(tokens, i, next)
				i = next - 1
				continue
			}
		}
		depth += moduleDepthDelta(tokens[i])
	}
	return nil
}

func lexModule(source string) ([]moduleToken, error) {
	lexer := moduleLexer{source: source, line: 1}
	tokens, err := lexer.scanCode(false)
	if err != nil {
		return nil, err
	}
	return tokens, nil
}

type moduleLexer struct {
	source string
	index  int
	line   int
}

func (l *moduleLexer) scanCode(stopTemplateExpression bool) ([]moduleToken, error) {
	var tokens []moduleToken
	depth := 0
	for l.index < len(l.source) {
		ch := l.source[l.index]
		if stopTemplateExpression && ch == '}' && depth == 0 {
			return tokens, nil
		}
		if moduleSpace(ch) {
			l.advance(1)
			continue
		}
		if ch == '/' && l.index+1 < len(l.source) && l.source[l.index+1] == '/' {
			l.advance(2)
			for l.index < len(l.source) && l.source[l.index] != '\n' {
				l.advance(1)
			}
			continue
		}
		if ch == '/' && l.index+1 < len(l.source) && l.source[l.index+1] == '*' {
			startLine := l.line
			l.advance(2)
			closed := false
			for l.index < len(l.source) {
				if l.source[l.index] == '*' && l.index+1 < len(l.source) && l.source[l.index+1] == '/' {
					l.advance(2)
					closed = true
					break
				}
				l.advance(1)
			}
			if !closed {
				return nil, fmt.Errorf("line %d: unterminated comment", startLine)
			}
			continue
		}
		start, line := l.index, l.line
		if ch == '\'' || ch == '"' {
			value, err := l.scanString()
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, moduleToken{kind: moduleTokenString, start: start, end: l.index, line: line, value: value})
			continue
		}
		if ch == '`' {
			templateTokens, err := l.scanTemplate()
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, templateTokens...)
			continue
		}
		if ch == '/' && moduleRegexStarts(tokens) && !(l.index+1 < len(l.source) && (l.source[l.index+1] == '/' || l.source[l.index+1] == '*')) {
			if err := l.scanRegex(); err != nil {
				return nil, err
			}
			tokens = append(tokens, moduleToken{kind: moduleTokenRegex, start: start, end: l.index, line: line})
			continue
		}
		r, size := utf8.DecodeRuneInString(l.source[l.index:])
		if r == utf8.RuneError && size == 1 {
			return nil, fmt.Errorf("line %d: invalid UTF-8", line)
		}
		if unicode.IsLetter(r) || r == '_' || r == '$' {
			l.advance(size)
			for l.index < len(l.source) {
				r, size = utf8.DecodeRuneInString(l.source[l.index:])
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '$' {
					break
				}
				l.advance(size)
			}
			tokens = append(tokens, moduleToken{kind: moduleTokenIdentifier, start: start, end: l.index, line: line, value: l.source[start:l.index]})
			continue
		}
		if unicode.IsDigit(r) {
			l.advance(size)
			for l.index < len(l.source) {
				ch := l.source[l.index]
				if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f' || ch >= 'A' && ch <= 'F' || ch == '.' || ch == '_' || ch == 'x' || ch == 'X' || ch == 'o' || ch == 'O' || ch == 'b' || ch == 'B' || ch == 'n' || ch == 'N' || ch == 'e' || ch == 'E' || ch == '+' || ch == '-') {
					break
				}
				l.advance(1)
			}
			tokens = append(tokens, moduleToken{kind: moduleTokenNumber, start: start, end: l.index, line: line})
			continue
		}
		value := l.source[l.index : l.index+1]
		if strings.HasPrefix(l.source[l.index:], "${") {
			value = "${"
		} else {
			for _, punct := range []string{">>>=", "===", "!==", "**=", "&&=", "||=", "??=", "<<=", ">>=", ">>>", "...", "=>", "==", "!=", "<=", ">=", "++", "--", "&&", "||", "??", "?.", "**", "<<", ">>", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^="} {
				if strings.HasPrefix(l.source[l.index:], punct) {
					value = punct
					break
				}
			}
		}
		l.advance(len(value))
		switch value {
		case "(", "[", "{", "${":
			depth++
		case ")", "]", "}":
			depth--
		}
		tokens = append(tokens, moduleToken{kind: moduleTokenPunct, start: start, end: l.index, line: line, value: value})
	}
	if stopTemplateExpression {
		return nil, errors.New("unterminated template expression")
	}
	return tokens, nil
}

func (l *moduleLexer) scanTemplate() ([]moduleToken, error) {
	var tokens []moduleToken
	l.advance(1)
	for {
		start, line := l.index, l.line
		for l.index < len(l.source) {
			ch := l.source[l.index]
			if ch == '\\' {
				l.advance(1)
				if l.index < len(l.source) {
					l.advance(1)
				}
				continue
			}
			if ch == '`' {
				tokens = append(tokens, moduleToken{kind: moduleTokenTemplate, start: start, end: l.index, line: line})
				l.advance(1)
				return tokens, nil
			}
			if ch == '$' && l.index+1 < len(l.source) && l.source[l.index+1] == '{' {
				tokens = append(tokens, moduleToken{kind: moduleTokenTemplate, start: start, end: l.index, line: line})
				l.advance(2)
				tokens = append(tokens, moduleToken{kind: moduleTokenPunct, start: l.index - 2, end: l.index, line: line, value: "${"})
				expression, err := l.scanCode(true)
				if err != nil {
					return nil, err
				}
				if l.index >= len(l.source) || l.source[l.index] != '}' {
					return nil, errors.New("unterminated template expression")
				}
				tokens = append(tokens, expression...)
				closeStart := l.index
				l.advance(1)
				tokens = append(tokens, moduleToken{kind: moduleTokenPunct, start: closeStart, end: l.index, line: l.line, value: "}"})
				break
			}
			l.advance(1)
		}
		if l.index >= len(l.source) && (len(tokens) == 0 || tokens[len(tokens)-1].value != "`") {
			return nil, fmt.Errorf("line %d: unterminated template literal", line)
		}
	}
}

func (l *moduleLexer) scanString() (string, error) {
	startLine := l.line
	quote := l.source[l.index]
	l.advance(1)
	var value strings.Builder
	for l.index < len(l.source) {
		ch := l.source[l.index]
		l.advance(1)
		if ch == quote {
			return value.String(), nil
		}
		if ch == '\n' || ch == '\r' {
			return "", fmt.Errorf("line %d: unterminated string literal", startLine)
		}
		if ch != '\\' {
			value.WriteByte(ch)
			continue
		}
		if l.index >= len(l.source) {
			break
		}
		escaped := l.source[l.index]
		l.advance(1)
		switch escaped {
		case '\n':
		case '\r':
			if l.index < len(l.source) && l.source[l.index] == '\n' {
				l.advance(1)
			}
		case 'n':
			value.WriteByte('\n')
		case 'r':
			value.WriteByte('\r')
		case 't':
			value.WriteByte('\t')
		case 'b':
			value.WriteByte('\b')
		case 'f':
			value.WriteByte('\f')
		case 'v':
			value.WriteByte('\v')
		case '0':
			value.WriteByte(0)
		case 'x':
			r, err := l.scanHex(2)
			if err != nil {
				return "", err
			}
			value.WriteRune(r)
		case 'u':
			if l.index < len(l.source) && l.source[l.index] == '{' {
				l.advance(1)
				start := l.index
				for l.index < len(l.source) && l.source[l.index] != '}' {
					l.advance(1)
				}
				if l.index >= len(l.source) {
					return "", errors.New("unterminated Unicode escape")
				}
				number, err := strconv.ParseUint(l.source[start:l.index], 16, 32)
				if err != nil {
					return "", err
				}
				l.advance(1)
				value.WriteRune(rune(number))
			} else {
				r, err := l.scanHex(4)
				if err != nil {
					return "", err
				}
				value.WriteRune(r)
			}
		default:
			value.WriteByte(escaped)
		}
	}
	return "", fmt.Errorf("line %d: unterminated string literal", startLine)
}

func (l *moduleLexer) scanHex(count int) (rune, error) {
	if l.index+count > len(l.source) {
		return 0, errors.New("incomplete hexadecimal escape")
	}
	number, err := strconv.ParseUint(l.source[l.index:l.index+count], 16, 32)
	if err != nil {
		return 0, err
	}
	l.advance(count)
	return rune(number), nil
}

func (l *moduleLexer) scanRegex() error {
	l.advance(1)
	inClass := false
	for l.index < len(l.source) {
		ch := l.source[l.index]
		l.advance(1)
		if ch == '\\' {
			if l.index < len(l.source) {
				l.advance(1)
			}
			continue
		}
		if ch == '[' {
			inClass = true
			continue
		}
		if ch == ']' {
			inClass = false
			continue
		}
		if ch == '/' && !inClass {
			for l.index < len(l.source) {
				r, size := utf8.DecodeRuneInString(l.source[l.index:])
				if !unicode.IsLetter(r) {
					break
				}
				l.advance(size)
			}
			return nil
		}
		if ch == '\n' || ch == '\r' {
			return errors.New("unterminated regular expression")
		}
	}
	return errors.New("unterminated regular expression")
}

func moduleRegexStarts(tokens []moduleToken) bool {
	if len(tokens) == 0 {
		return true
	}
	previous := tokens[len(tokens)-1]
	if previous.kind == moduleTokenIdentifier {
		switch previous.value {
		case "return", "throw", "case", "delete", "void", "typeof", "new", "in", "of", "instanceof", "yield", "await", "else", "do":
			return true
		}
		return false
	}
	if previous.kind == moduleTokenString || previous.kind == moduleTokenNumber || previous.kind == moduleTokenTemplate || previous.kind == moduleTokenRegex {
		return false
	}
	switch previous.value {
	case ")", "]", "}", "++", "--":
		return false
	}
	return true
}

func moduleSpace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' || ch == '\v'
}

func (l *moduleLexer) advance(count int) {
	for i := 0; i < count && l.index < len(l.source); i++ {
		if l.source[l.index] == '\n' {
			l.line++
		}
		l.index++
	}
}
