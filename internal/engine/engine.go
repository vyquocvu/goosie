package engine

import (
	"encoding/base64"
	"errors"
	"fmt"
	stdimage "image"
	"math"
	"mime"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
	imgdec "github.com/vyquocvu/goosie/internal/image"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/style"
	"github.com/vyquocvu/goosie/internal/userscript"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

type Session struct {
	Doc          *dom.Document
	Styles       map[dom.NodeID]*style.ComputedStyle
	PseudoStyles map[style.PseudoKey]*style.ComputedStyle
	Arena        *layout.Arena
	spareArena   *layout.Arena

	metrics     layout.Metrics
	viewportW   float32
	viewportH   float32
	dpr         float32
	linkBase    string
	linker      CSSLinker
	documentURL string

	scriptBase         string
	scriptFetch        ScriptFetcher
	scriptFetchContext ContextScriptFetcher
	moduleFetch        ModuleFetcher
	contentLanguage    string
	documentEncoding   string
	iframeLoader       IFrameDocumentLoader
	iframeFormSubmit   IFrameFormSubmitter

	sheets        []*css.Stylesheet
	authorCSS     []string
	styleResolver *style.Resolver
	cssomRevision uint64
	cssomOverlay  js.CSSOMOverlayFunc

	imgBase                 string
	imgFetch                ImageFetcher
	generatedImageAllowed   func(string) bool
	generatedImages         map[string]stdimage.Image
	natural                 map[dom.NodeID]layout.NaturalSize
	decodedNatural          map[dom.NodeID]layout.NaturalSize
	sourceNatural           map[dom.NodeID]layout.NaturalSize
	images                  map[dom.NodeID]stdimage.Image
	scriptImgs              map[dom.NodeID]scriptImagePixels
	pendingScriptImgs       map[dom.NodeID]scriptImagePixels
	scriptImgsLayoutPending bool
	bgImages                map[dom.NodeID]stdimage.Image
	bgImageLists            map[dom.NodeID][]stdimage.Image
	pseudoBgImages          map[style.PseudoKey]stdimage.Image
	pseudoBgImageLists      map[style.PseudoKey][]stdimage.Image
	pseudoBgVectorRef       map[style.PseudoKey]string
	borderImages            map[dom.NodeID]stdimage.Image
	masks                   map[dom.NodeID]stdimage.Image
	pseudoMasks             map[style.PseudoKey]stdimage.Image
	bgVectorSrc             map[string][]byte
	bgVectorRef             map[dom.NodeID]string
	bgNoRatio               map[string]bool
	imageCache              map[string]stdimage.Image
	parserDataImageTried    map[string]bool
	svgFallback             map[string]bool
	svgNoRatio              map[string]bool
	svgRatioOnly            map[string]bool
	svgMetaNatural          map[string]layout.NaturalSize
	imgReservation          *imageReservation
	bgVectorUsed            int64
	scriptImgAttempts       int
	scriptImgInFlight       int
	scriptImgDeadline       time.Time
	queuedScriptImgs        []queuedScriptImage
	sub                     *subBudget
	cssText                 *cssTextCache
	styleInstalled          styleInstall
	loadSheetsInstalled     bool
	styleDOMSeq             uint64
	styleDOMSeqInstalled    atomic.Uint64
	arenaTreeSeq            uint64
	cssomStatsCache         documentStats
	cssomInlineBudgetCache  cssBudget
	cssomStatsSeq           uint64
	cssomStatsDoc           *dom.Document
	cssomStatsOK            bool
	cssomWalkScratch        walkScratch

	imgMu sync.Mutex

	mixedMu      sync.Mutex
	mixedReports []MixedContentReport
	mixedSeen    map[string]struct{}

	deferImages bool
	pendingImgs []imgRef

	fontBase  string
	fontFetch FontFetcher
	fontReg   FontRegistry

	deferFonts   bool
	pendingFonts []fontJob

	customFonts     *style.CustomFonts
	jsFontFaces     []fontFaceReg
	cssFontFaces    []fontFaceReg
	localFontFaces  []fontFaceReg
	localFontsReady bool
	loadedFontJobs  map[string]bool
	fontsCollected  bool
	fontDoc         *dom.Document

	focus                  *dom.Node
	focusTabAfter          *dom.Node
	focusTabBefore         *dom.Node
	focusState             atomic.Pointer[dom.Node]
	removalObservedDoc     *dom.Document
	hovered                *dom.Node
	active                 *dom.Node
	keyboardActive         *dom.Node
	keyboardActiveMarked   []*dom.Node
	keyboardFocusModality  bool
	pendingKey             *heldKey
	keysDown               map[string]bool
	lastKeyDownIdentity    string
	lastKeyDownRepeat      bool
	caret                  int
	controlSelectionAnchor int
	controlSelectionActive bool
	marked                 string
	markedNode             dom.NodeID
	markedHasNode          bool
	markedOffset           int
	imeComposing           bool
	focusValue             string
	focusUserChanged       bool
	focusStylePending      bool
	segmentedFocus         *segmentedInputState
	lastRestyleStart       time.Time
	lastRestyleDuration    time.Duration
	restyleDeferredAt      time.Time
	animatedArena          map[dom.NodeID]bool
	submittedForm          *FormSubmission
	navigationMu           sync.Mutex
	pendingNavigations     []js.NavigationRequest
	pendingNavigationBytes int
	navigationClosed       bool
	rangePointerNode       *dom.Node
	rangePointerMoved      bool
	press                  pressSequence
	pressRight             pressSequence
	pressMiddle            pressSequence
	auxPress               *auxPressSequence
	pressFocusChanged      bool

	pendingFilePicker *dom.Node

	selActive bool
	selAnchor selPos
	selHead   selPos

	findMarks  []findMark
	findActive int

	validationAnchor  *dom.Node
	validationMessage string

	selectPopup *dom.Node

	inspectNode *dom.Node

	jsRT                  *js.Runtime
	providedDoc           *dom.Document
	moduleLinkers         map[*js.Runtime]*moduleLinker
	moduleMu              sync.Mutex
	parserExecutedScripts map[*dom.Node]bool
	parserExternalCount   int
	runtimeBound          bool
	iframeLayouts         map[*dom.Document]*iframeDocumentLayout
	iframeLayoutMu        sync.Mutex
	onViewportScroll      func(x, y float64)
	scrollCbMu            sync.Mutex
	onPrint               func()
	printCbMu             sync.Mutex
	documentStartRan      bool

	drag           *dragState
	testDriverDrag *testDriverDragCandidate

	touches       map[string]*dom.Touch
	touchGestures map[string]*touchGesture
	touchSeq      int

	scriptErrMu        sync.Mutex
	scriptErrs         []ScriptError
	scriptErrTotal     int
	scriptTimeoutTotal int

	jsNodeBudget *docNodeBudget

	media *mediaRegistry

	Transitions *TransitionTracker

	Animations *AnimationController

	pendingTransitionEnds []*ActiveTransition
	pendingAnimationEnds  []AnimationEvent
	pendingTransitionEvts []TransitionLifecycleEvent

	workCounts  pipelineWorkCounts
	styleDirty  atomic.Bool
	layoutDirty atomic.Bool

	inv *Invalidation

	darkMode     bool
	highContrast bool

	userScripts []*userscript.Script

	lifecycleMu    sync.RWMutex
	opMu           sync.Mutex
	jsMu           sync.Mutex
	deferredActive int32
}

type WorkCounts struct {
	StyleResolves     uint64
	StyleNodeVisits   uint64
	LayoutBuilds      uint64
	DisplayListBuilds uint64
	CSSCollections    uint64
}

type pipelineWorkCounts struct {
	styleResolves     atomic.Uint64
	styleNodeVisits   atomic.Uint64
	layoutBuilds      atomic.Uint64
	displayListBuilds atomic.Uint64
	cssCollections    atomic.Uint64
}

func (s *Session) WorkCounts() WorkCounts {
	if s == nil {
		return WorkCounts{}
	}
	return WorkCounts{
		StyleResolves:     s.workCounts.styleResolves.Load(),
		StyleNodeVisits:   s.workCounts.styleNodeVisits.Load(),
		LayoutBuilds:      s.workCounts.layoutBuilds.Load(),
		DisplayListBuilds: s.workCounts.displayListBuilds.Load(),
		CSSCollections:    s.workCounts.cssCollections.Load(),
	}
}

func (s *Session) collectSheets(doc *dom.Document, authorCSS []string) ([]*css.Stylesheet, error) {
	s.workCounts.cssCollections.Add(1)
	sheets, err := checkedSheets(doc, authorCSS, s.linkBase, s.linker, s.mediaOptions(), s.sub, s.cssText, s.reportMixed)
	if err != nil || s.jsRT == nil {
		return sheets, err
	}
	overlay := s.cssomOverlaySnapshot()
	s.cssomRevision = overlay.Revision
	return s.appendAdoptedSheets(sheets, overlay)
}

func (s *Session) LayoutPassCounts() [5]uint64 {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.Arena == nil {
		return [5]uint64{}
	}
	return s.Arena.PassCounts
}

type CSSLinker func(base, href string) (string, error)

type IFrameDocumentLoader func(base, src string) (*dom.Document, error)

type IFrameFormSubmitter func(base, target, contentType string, body []byte) (*dom.Document, error)

type ImageFetcher func(base, url string) ([]byte, error)

type FontResult struct {
	Data    []byte
	Headers map[string]string
}

type FontFetcher func(base, url string) (FontResult, error)

type FontRegistry interface {
	Register(data []byte) (uint16, error)
}

type Option func(*Session)

func WithMetrics(m layout.Metrics) Option {
	return func(s *Session) {
		if isNilMetrics(m) {
			s.metrics = nil
			return
		}
		s.metrics = m
	}
}

func WithViewportH(h float32) Option {
	return func(s *Session) {
		if finite(float64(h)) && h > 0 {
			s.viewportH = h
		}
	}
}

func WithDevicePixelRatio(dpr float32) Option {
	return func(s *Session) {
		if validateScale(float64(dpr)) == nil {
			s.dpr = dpr
		}
	}
}

func validateDocumentTreeLimits(doc *dom.Document, limits dom.ParseLimits) error {
	if doc == nil {
		return fmt.Errorf("pre-parsed document is nil")
	}
	nodes, attributes, attributeBytes := 0, 0, 0
	var visit func(*dom.Node, int) error
	visit = func(node *dom.Node, depth int) error {
		if node == nil {
			return nil
		}
		nodes++
		if nodes > limits.Nodes {
			return fmt.Errorf("document node limit exceeded (%d)", limits.Nodes)
		}
		if depth > limits.Depth {
			return fmt.Errorf("document tree depth limit exceeded (%d)", limits.Depth)
		}
		attributes += len(node.Attr)
		for _, attr := range node.Attr {
			attributeBytes += len(attr.Name) + len(attr.Value)
		}
		if attributes > limits.Attributes {
			return fmt.Errorf("document attribute limit exceeded (%d)", limits.Attributes)
		}
		if attributeBytes > limits.AttributeBytes {
			return fmt.Errorf("document attribute byte limit exceeded (%d)", limits.AttributeBytes)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := visit(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(&doc.Node, 0)
}

func WithLinkedCSS(base string, fetch CSSLinker) Option {
	return func(s *Session) {
		s.linkBase = base
		s.linker = fetch
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithImages(base string, fetch ImageFetcher) Option {
	return func(s *Session) {
		s.imgBase = base
		s.imgFetch = fetch
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithDeferredImages(base string, fetch ImageFetcher) Option {
	return func(s *Session) {
		s.imgBase = base
		s.imgFetch = fetch
		s.deferImages = true
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithCustomFontLoading(base string, fetch FontFetcher, reg FontRegistry) Option {
	return func(s *Session) {
		s.fontBase = base
		s.fontFetch = fetch
		s.fontReg = reg
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithDeferredCustomFontLoading(base string, fetch FontFetcher, reg FontRegistry) Option {
	return func(s *Session) {
		s.fontBase = base
		s.fontFetch = fetch
		s.fontReg = reg
		s.deferFonts = true
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithScripts(base string, fetch ScriptFetcher) Option {
	return func(s *Session) {
		s.scriptBase = base
		s.scriptFetch = fetch
		if base != "" {
			s.documentURL = base
		}
	}
}

func WithScriptFetchContext(fetch ContextScriptFetcher) Option {
	return func(s *Session) { s.scriptFetchContext = fetch }
}

func WithModuleFetcher(fetch ModuleFetcher) Option {
	return func(s *Session) { s.moduleFetch = fetch }
}

func WithIFrameDocumentLoader(loader IFrameDocumentLoader) Option {
	return func(s *Session) {
		if loader == nil {
			s.iframeLoader = nil
			return
		}
		s.iframeLoader = func(base, src string) (*dom.Document, error) {
			if abs, mixed := mixedContentURL(base, src); mixed {
				s.reportMixed(MixedContentIFrame, abs)
				return nil, errMixedContentBlocked
			}
			return loader(base, src)
		}
	}
}

func WithIFrameFormSubmitter(submit IFrameFormSubmitter) Option {
	return func(s *Session) { s.iframeFormSubmit = submit }
}

func WithContentLanguage(value string) Option {
	return func(s *Session) { s.contentLanguage = value }
}

func WithDocumentEncoding(label string) Option {
	return func(s *Session) { s.documentEncoding = documentEncodingLabel(label) }
}

func documentEncodingLabel(label string) string {
	if normalized := NormalizeDocumentEncoding(label); normalized != "" {
		return normalized
	}
	if strings.EqualFold(label, "utf-8") {
		return "UTF-8"
	}
	if strings.HasPrefix(strings.ToLower(label), "iso-8859-") {
		return strings.ToUpper(label)
	}
	return label
}

func WithJS(rt *js.Runtime) Option {
	return func(s *Session) { s.jsRT = rt }
}

func WithDocumentTree(doc *dom.Document) Option {
	return func(s *Session) { s.providedDoc = doc }
}

func WithInvalidation(inv *Invalidation) Option {
	return func(s *Session) { s.inv = inv }
}

func WithDarkMode(enabled bool) Option {
	return func(s *Session) {
		s.darkMode = enabled
	}
}

func WithHighContrast(enabled bool) Option {
	return func(s *Session) {
		s.highContrast = enabled
	}
}

func WithUserScripts(scripts []*userscript.Script) Option {
	return func(s *Session) {
		s.userScripts = scripts
	}
}

type fontJob struct {
	family, srcURL, weightStr, styleStr string
	stretchStr                          string
	sizeAdjustStr                       string
	localName                           string
	ranges                              []style.RuneRange
	base                                string
}

func parseSizeAdjustDescriptor(s string) (float32, bool) {
	v := strings.TrimSpace(s)
	if v == "" {
		return 0, false
	}
	percent := strings.HasSuffix(v, "%")
	v = strings.TrimSuffix(v, "%")
	n, err := strconv.ParseFloat(strings.TrimSpace(v), 32)
	if err != nil || n < 0 {
		return 0, false
	}
	if percent {
		return float32(n) / 100, true
	}
	return float32(n), true
}

func parseFontStyleDescriptor(s string) (style.FontStyle, float32, float32) {
	v := strings.ToLower(strings.TrimSpace(s))
	fields := strings.Fields(v)
	if len(fields) == 0 {
		return style.FontStyleNormal, 0, 0
	}
	switch fields[0] {
	case "italic":
		return style.FontStyleItalic, 0, 0
	case "oblique":
		if len(fields) == 1 {
			return style.FontStyleOblique, 14, 14
		}
		parseAngle := func(f string) (float32, bool) {
			f = strings.TrimSuffix(f, "deg")
			n, err := strconv.ParseFloat(f, 32)
			return float32(n), err == nil
		}
		lo, ok1 := parseAngle(fields[1])
		hi := lo
		if len(fields) >= 3 {
			if h, ok2 := parseAngle(fields[2]); ok2 {
				hi = h
			}
		}
		if !ok1 {
			return style.FontStyleOblique, 14, 14
		}
		if hi < lo {
			lo, hi = hi, lo
		}
		return style.FontStyleOblique, lo, hi
	default:
		return style.FontStyleNormal, 0, 0
	}
}

type localFontResolver interface {
	LocalFont(name string) (uint16, bool)
}

type localFontFacesProvider interface {
	LocalFontFaces() []frame.LocalFontFace
}

func parseFontWeightRange(s string) (float32, float32) {
	v := strings.ToLower(strings.TrimSpace(s))
	switch v {
	case "", "normal":
		return 400, 400
	case "bold":
		return 700, 700
	}
	fields := strings.Fields(v)
	if len(fields) == 0 {
		return 400, 400
	}
	nums := make([]float32, 0, len(fields))
	for _, f := range fields {
		if f == "normal" {
			nums = append(nums, 400)
			continue
		}
		if f == "bold" {
			nums = append(nums, 700)
			continue
		}
		n, err := strconv.ParseFloat(f, 32)
		if err != nil {
			return 400, 400
		}
		nums = append(nums, float32(n))
	}
	if len(nums) >= 2 {
		lo, hi := nums[0], nums[1]
		if hi < lo {
			lo, hi = hi, lo
		}
		return lo, hi
	}
	return nums[0], nums[0]
}

func fontStyleIsItalic(s string) bool {
	v := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(v, "italic") || strings.Contains(v, "oblique")
}

func (s *Session) ensureLocalFonts() {
	if s == nil || s.fontReg == nil || s.localFontsReady {
		return
	}
	provider, ok := s.fontReg.(localFontFacesProvider)
	if !ok {
		s.localFontsReady = true
		return
	}
	faces := provider.LocalFontFaces()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.localFontsReady {
		return
	}
	s.localFontsReady = true
	for _, face := range faces {
		if face.Idx == 0 || face.Family == "" {
			continue
		}
		w := float32(face.Weight)
		if w <= 0 {
			w = 400
		}
		kind := style.FontStyleNormal
		if face.Italic {
			kind = style.FontStyleItalic
		}
		reg := fontFaceReg{family: face.Family, idx: face.Idx, italic: face.Italic, weightLo: w, weightHi: w, styleKind: kind, stretchLo: 100, stretchHi: 100, mathScales: s.mathScriptScalesFor(face.Idx)}
		s.localFontFaces = append(s.localFontFaces, reg)
		if s.customFonts == nil {
			s.customFonts = &style.CustomFonts{}
		}
		s.customFonts.RegisterStyled(reg.family, reg.idx, reg.weightLo, reg.weightHi, reg.styleKind, reg.angleLo, reg.angleHi, reg.stretchLo, reg.stretchHi)
		s.customFonts.SetMathScriptScales(reg.idx, reg.mathScales)
	}
}

func (s *Session) localFontIndex(name string) (uint16, bool) {
	resolver, ok := s.fontReg.(localFontResolver)
	if !ok || name == "" {
		return 0, false
	}
	return resolver.LocalFont(name)
}

func NewSession(html string, authorCSS []string, viewportW float32, opts ...Option) (*Session, error) {
	s := &Session{sub: &subBudget{}, cssText: &cssTextCache{}, keyboardFocusModality: true, Transitions: NewTransitionTracker()}
	for _, opt := range opts {
		opt(s)
	}
	if err := validateWidth(viewportW); err != nil {
		return nil, err
	}
	s.viewportW = viewportW
	if s.jsRT != nil {
		s.jsRT.SetFontFaceLoader(s.LoadJSFontFace)
		s.jsRT.SetFontFamilyLoader(s.LoadDeferredFontsForFamilies)
		s.jsRT.SetLoadedFontFamilies(s.LoadedFontFamilies)
		s.jsRT.SetCanvasCustomFontFace(s.canvasCustomFontFace)
		s.jsRT.SetPendingFontCount(s.PendingFontFamilyCount)
	}
	s.authorCSS = append([]string(nil), authorCSS...)
	s.ensureLocalFonts()
	if s.dpr <= 0 {
		s.dpr = 1.0
	}
	if len(html) > MaxDocumentBytes {
		return nil, fmt.Errorf("HTML byte limit exceeded (%d)", MaxDocumentBytes)
	}
	parseLimits := dom.ParseLimits{
		Nodes: MaxDocumentNodes, Depth: MaxDocumentDepth,
		Attributes: MaxAttributes, AttributeBytes: MaxAttributeBytes,
	}
	var doc *dom.Document
	var err error
	if s.providedDoc != nil {
		doc = s.providedDoc
		if err = validateDocumentTreeLimits(doc, parseLimits); err != nil {
			return nil, err
		}
	} else if s.jsRT != nil {
		doc, err = dom.ParseBoundedWithParserCallbacks(html, parseLimits,
			func(node *dom.Node, attrs []dom.Attribute) *dom.Node {
				if s.runtimeBound && s.jsRT != nil {
					return s.jsRT.UpgradeParserElementWithAttributes(node, attrs)
				}
				return node
			},
			func(node *dom.Node, attr dom.Attribute) {
				if s.runtimeBound && s.jsRT != nil {
					s.jsRT.ParserElementAttributeChanged(node, attr)
				}
			},
			func(node *dom.Node) {
				if s.runtimeBound && s.jsRT != nil {
					s.jsRT.ParserNodeInserted(node)
				}
			},
			func(doc *dom.Document, node *dom.Node) {
				if s.documentEncoding != "" {
					doc.CharacterSet = s.documentEncoding
				}
				doc.ContentLanguage = s.contentLanguage
				s.runParserScript(doc, node, authorCSS)
			},
		)
	} else {
		doc, err = dom.ParseBounded(html, parseLimits)
	}
	if err != nil {
		return nil, err
	}
	if s.documentEncoding != "" {
		doc.CharacterSet = s.documentEncoding
	}
	s.Doc = doc
	doc.ContentLanguage = s.contentLanguage
	var processMetas func(*dom.Node)
	processMetas = func(current *dom.Node) {
		if current == nil {
			return
		}
		if current.Element() && current.Data == "meta" {
			doc.ProcessMetaPostConnection(current)
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			processMetas(child)
		}
	}
	processMetas(&doc.Node)
	s.bindJSRuntime(doc)
	s.initImageMaps()
	preScriptSheets, err := s.collectSheets(doc, authorCSS)
	if err != nil {
		return nil, err
	}
	s.styleInstalled = s.installSignature(doc)
	s.sheets = preScriptSheets
	s.styleResolver = style.NewResolver(preScriptSheets)
	s.styleDirty.Store(true)
	s.layoutDirty.Store(true)
	s.runScripts()
	s.clearDetachedFocus()
	sheets := s.sheets
	if sig := s.installSignature(doc); sig != s.styleInstalled {
		sheets, err = s.collectSheets(doc, authorCSS)
		if err != nil {
			return nil, err
		}
		s.styleInstalled = sig
	}
	if s.jsRT != nil {
		if overlay := s.cssomOverlaySnapshot(); overlay.Revision != s.cssomRevision {
			sheets, err = s.collectCSSOMSheets(overlay)
			if err != nil {
				return nil, err
			}
			s.cssomRevision = overlay.Revision
		}
	}
	s.loadFonts(sheets)
	s.sheets = sheets
	s.styleResolver = style.NewResolver(sheets)
	s.workCounts.styleResolves.Add(1)
	styles := s.styleResolver.ResolveViewport(doc, s.styleViewport(), s.customFonts)
	s.syncTransitions(s.Styles, styles, time.Now())
	s.Styles = styles
	s.workCounts.styleNodeVisits.Add(uint64(len(s.Styles)))
	s.PseudoStyles = s.styleResolver.ResolvePseudoElements(doc, s.Styles, s.customFonts)
	s.styleDirty.Store(false)
	s.loadSheetsInstalled = true
	s.startAnimations()
	s.loadImages()
	if err := s.Reflow(viewportW); err != nil {
		return nil, err
	}
	if s.deferFonts {
		s.LoadDeferredFonts(nil)
		if err := s.Reflow(viewportW); err != nil {
			return nil, err
		}
	}
	if s.jsRT != nil {
		s.jsRT.ResolveFontsReady()
	}
	lifecycleMutated := false
	if s.jsRT != nil {
		s.jsRT.AutofocusDocument()
		lifecycleMutated = s.jsRT.FireDocumentDOMContentLoaded()
		s.jsRT.FlushIFrameLoads()
		startupTaskRan := s.jsRT.TickDeferredTimer()
		lifecycleMutated = s.jsRT.FireDocumentLoad() || lifecycleMutated || startupTaskRan
	}
	if lifecycleMutated {
		if err := s.RestyleAndReflow(viewportW); err != nil {
			return nil, err
		}
	}
	if s.jsRT != nil {
		s.jsRT.ResolveFontsReady()
	}
	s.noteScriptTimeout()
	return s, nil
}

func fnv64aWriteString(h uint64, s string) uint64 {
	const prime64 = 1099511628211
	l := uint64(len(s))
	for i := 0; i < 8; i++ {
		h ^= uint64(byte(l >> (i * 8)))
		h *= prime64
	}
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= prime64
	}
	return h
}

func stylesheetDOMSignature(doc *dom.Document) string {
	if doc == nil {
		return ""
	}
	h := uint64(14695981039346656037)
	for cur := doc.Node.FirstChild; cur != nil; {
		if cur.Element() {
			switch cur.Data {
			case "style":
				h = fnv64aWriteString(h, "style")
				h = fnv64aWriteString(h, cur.GetAttribute("type"))
				h = fnv64aWriteString(h, cur.GetAttribute("media"))
				if cur.HasAttribute("disabled") {
					h = fnv64aWriteString(h, "disabled")
				} else {
					h = fnv64aWriteString(h, "")
				}
				h = fnv64aWriteString(h, cur.TextContent())
			case "link":
				h = fnv64aWriteString(h, "link")
				h = fnv64aWriteString(h, cur.GetAttribute("rel"))
				h = fnv64aWriteString(h, cur.GetAttribute("href"))
				h = fnv64aWriteString(h, cur.GetAttribute("media"))
				h = fnv64aWriteString(h, cur.GetAttribute("title"))
				if cur.HasAttribute("disabled") {
					h = fnv64aWriteString(h, "disabled")
				} else {
					h = fnv64aWriteString(h, "")
				}
			case "meta":
				if strings.EqualFold(strings.TrimSpace(cur.GetAttribute("http-equiv")), "default-style") {
					h = fnv64aWriteString(h, "default-style")
					h = fnv64aWriteString(h, cur.GetAttribute("content"))
				}
			}
		}
		if cur.FirstChild != nil {
			cur = cur.FirstChild
			continue
		}
		for cur != nil && cur != &doc.Node {
			if cur.NextSibling != nil {
				cur = cur.NextSibling
				break
			}
			cur = cur.Parent
		}
		if cur == &doc.Node {
			break
		}
	}
	return strconv.FormatUint(h, 16)
}

type styleInstall struct {
	dom   string
	media css.MediaOptions
}

func (s *Session) installSignature(doc *dom.Document) styleInstall {
	return styleInstall{dom: stylesheetDOMSignature(doc), media: s.mediaOptions()}
}

func (s *Session) fetchScript(fetchCtx ScriptFetchContext, base, url string) ([]byte, error) {
	if s.scriptFetchContext != nil {
		return s.scriptFetchContext(fetchCtx, base, url)
	}
	if s.scriptFetch == nil {
		return nil, errors.New("script fetcher unavailable")
	}
	return s.scriptFetch(base, url)
}

func (s *Session) bindJSRuntime(doc *dom.Document) {
	s.Doc = doc
	if doc != nil && s.removalObservedDoc != doc {
		s.removalObservedDoc = doc
		doc.RegisterBeforeNodeRemovalCallback(func(_, child *dom.Node) {
			if child != nil && child.Doc != nil && child.Doc.InAtomicMove() {
				return
			}
			s.focusRemovalFixup(child)
		})
	}
	s.initImageMaps()
	if s.jsRT == nil || doc == nil {
		return
	}
	if s.fontDoc != doc {
		s.jsRT.DeferFontsReady()
		s.fontDoc = doc
	}
	firstBind := !s.runtimeBound
	if firstBind {
		s.jsRT.SetNavigationSink(s.queueScriptNavigation)
		if s.iframeLoader != nil {
			s.jsRT.SetIFrameLoaderWithBase(s.iframeLoader)
		}
		if s.iframeFormSubmit != nil {
			s.jsRT.SetIFrameFormSubmitter(s.iframeFormSubmit)
		}
		if s.scriptFetch != nil || s.scriptFetchContext != nil {
			if s.scriptFetch != nil {
				s.jsRT.SetIFrameScriptFetcher(s.scriptFetch)
			}
			s.jsRT.SetDynamicScriptLimit(maxExternalScripts)
			s.jsRT.SetDynamicScriptFetcher(func(base, src string) ([]byte, error) {
				abs, ok := s.resolveScriptURL(base, src)
				if !ok || !s.jsRT.AllowsScriptURL(abs, base) {
					return nil, errors.New("external script blocked")
				}
				return s.fetchScript(ScriptFetchContext{Dynamic: true}, base, abs)
			})
			if s.scriptFetch != nil {
				workerBase := s.scriptBase
				s.jsRT.SetWorkerScriptFetcherIfUnset(func(scriptURL string) ([]byte, error) {
					abs, ok := s.resolveScriptURL(workerBase, scriptURL)
					if !ok || !s.jsRT.AllowsWorkerURL(abs, workerBase) {
						return nil, errors.New("worker script blocked")
					}
					if baseURL, baseErr := url.Parse(workerBase); baseErr == nil && isWebScheme(baseURL.Scheme) {
						targetURL, targetErr := url.Parse(abs)
						if targetErr != nil || !isWebScheme(targetURL.Scheme) || !sameOrigin(baseURL, targetURL) {
							return nil, errors.New("worker script must be same-origin")
						}
					}
					return s.scriptFetch(workerBase, abs)
				})
			}
		}
		s.jsRT.SetIFrameModuleRunner(func(runtime *js.Runtime, childDoc *dom.Document, documentURL string) {
			if childDoc == nil {
				return
			}
			root := childDoc.HTML
			if root == nil {
				root = &childDoc.Node
			}
			s.runModuleScripts(runtime, root, documentURL, maxExternalScripts, time.Now().Add(ScriptFetchBudget))
		})
		s.jsRT.SetComputedStyleProvider(s.computedStyleValues)
		s.jsRT.SetComputedStyleOnlyProvider(s.computedStyleOnlyValues)
		s.jsRT.SetComputedStyleMapProvider(s.computedStyleMapValues)
		s.jsRT.SetStaticComputedStyleProvider(s.staticComputedStyleValues)
		s.jsRT.SetScrollSnapTypeProvider(s.staticScrollSnapType)
		s.jsRT.SetComputedStyleAuthoritative(func(n *dom.Node) bool { return n != nil && n.Doc == s.Doc })
		s.jsRT.SetPseudoStyleProvider(s.pseudoStyleValues)
		s.jsRT.SetLinkedCSSProvider(s.StyleSheetText)
		s.cssomOverlay = s.jsRT.CSSOMOverlayProvider()
		s.jsRT.SetCSSOMAdmissionProvider(s.admitCSSOMText)
		s.jsRT.SetCSSOMDeclarationProvider(s.acceptsCSSOMDeclaration)
		s.jsRT.SetCSSOMDeclarationValueProvider(s.cssomDeclarationValue)
		s.jsRT.SetSpecifiedFontVariationProvider(s.specifiedFontVariationSettings)
		s.installLayoutProviders()
		s.jsRT.SetFindProvider(s.WindowFind)
		s.jsRT.SetPrintProvider(func() {
			s.printCbMu.Lock()
			fn := s.onPrint
			s.printCbMu.Unlock()
			if fn != nil {
				fn()
			}
		})
		s.jsRT.SetSubresourceBudget(s.sub)
		s.jsRT.SetImageLoader(s)
		s.jsRT.SetImagePixelSink(s.retainScriptImage)
		s.jsRT.SetViewportRect(0, 0, s.viewportW, s.viewportH)
		s.jsRT.SetDevicePixelRatio(float64(s.dpr))
		s.jsRT.ChainActiveElementProvider(s.ActiveElement)
		s.jsRT.ChainOnFocusChange(func(node *dom.Node, focused bool) {
			if focused {
				s.FocusNode(node)
			} else {
				s.BlurNode(node)
			}
		})
		s.jsRT.ChainOnFocusRestore(func(node *dom.Node) {
			s.RestoreFocusNode(node)
		})
		s.jsRT.SetSegmentTabNavigation(func(backwards bool) bool {
			s.opMu.Lock()
			handled := s.advanceSegmentedFocusLocked(backwards)
			anchor := s.focusTabAfter
			if backwards {
				anchor = s.focusTabBefore
			}
			s.opMu.Unlock()
			if handled {
				return true
			}
			if anchor == nil {
				return false
			}
			if backwards {
				s.FocusPrev()
			} else {
				s.FocusNext()
			}
			return true
		})
		var testDriverClipboardText, testDriverClipboardHTML string
		s.jsRT.ChainOnTestDriverKeyDefault(func(key string, shift, ctrl, alt, meta bool) {
			if s.accessKeyAction(key, shift, ctrl, alt, meta) {
				return
			}
			if meta && !ctrl && !alt && key == "Delete" && s.FocusedEditable() {
				s.deleteContentEditableSoftLineForward()
				return
			}
			if alt && (key == "Backspace" || key == "Delete") {
				s.deleteContentEditableByWord(key == "Delete")
				return
			}
			if (ctrl || meta) && !alt {
				switch strings.ToLower(key) {
				case "backspace":
					s.deleteContentEditableByWord(false)
				case "delete":
					s.deleteContentEditableByWord(true)
				case "a":
					s.SelectAllInFocus()
				case "c":
					testDriverClipboardText, testDriverClipboardHTML = s.CopySelectionData()
				case "x":
					testDriverClipboardText, testDriverClipboardHTML, _ = s.CutSelectionData()
				case "v":
					s.PasteData(testDriverClipboardText, testDriverClipboardHTML)
				case "z":
					if host := s.Focused(); s.FocusedEditable() && host != nil && s.jsRT != nil {
						inputType := "historyUndo"
						if shift {
							inputType = "historyRedo"
						}
						if s.jsRT.DispatchTrustedInputEvent(host, nil, inputType) {
							s.jsRT.DispatchTrustedInput(host, nil, inputType, false)
						}
					}
				case "b":
					if host := s.Focused(); s.FocusedEditable() && host != nil && s.jsRT != nil {
						if s.jsRT.DispatchTrustedInputEvent(host, nil, "formatBold") {
							_, _ = s.jsRT.EvaluateUserInput(`document.execCommand("bold")`, "formatBold")
						}
					}
				}
				return
			}
			if shift && !ctrl && !alt && !meta && key == "Enter" {
				s.EditWithShift(EditEnter, 0, true)
				return
			}
			if ctrl || alt || meta {
				return
			}
			switch key {
			case "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End":
				if isRangeInput(s.focus) {
					s.keyDefaultAction(key, shift)
					return
				}
				if s.FocusedEditable() {
					switch key {
					case "ArrowLeft":
						s.Edit(EditLeft, 0)
					case "ArrowRight":
						s.Edit(EditRight, 0)
					case "ArrowUp":
						if s.focus != nil && s.focus.DataAtom == dom.AtomInput {
							s.Edit(EditHome, 0)
						} else {
							s.Edit(EditUp, 0)
						}
					case "ArrowDown":
						if s.focus != nil && s.focus.DataAtom == dom.AtomInput {
							s.Edit(EditEnd, 0)
						} else {
							s.Edit(EditDown, 0)
						}
					case "Home":
						s.Edit(EditHome, 0)
					case "End":
						s.Edit(EditEnd, 0)
					}
					return
				}
				s.keyDefaultAction(key, shift)
				return
			}
			switch key {
			case "Backspace":
				s.Edit(EditBackspace, 0)
			case "Delete":
				s.Edit(EditDelete, 0)
			case "Enter":
				s.Edit(EditEnter, '\n')
			default:
				runes := []rune(key)
				if len(runes) == 1 && runes[0] >= 0x20 {
					s.Edit(EditRune, runes[0])
				}
			}
		})
		s.jsRT.ChainOnTestDriverKeyDefaultAt(func(target *dom.Node, key string, shift, ctrl, alt, meta bool) {
			if ctrl || alt || meta || target == nil {
				return
			}
			switch key {
			case "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End":
				if isRangeInput(s.focus) || s.FocusedEditable() {
					s.keyDefaultAction(key, shift)
					return
				}
				s.opMu.Lock()
				rt := s.jsRT
				s.opMu.Unlock()
				if rt != nil {
					rt.ScrollForKey(target, key, shift)
				}
			}
		})
		s.jsRT.ChainOnTestDriverPointer(s.TestDriverPointerAction)
		s.jsRT.SetOnPseudoTargetAt(s.HitTestPseudoAt)
		s.jsRT.ChainOnTestDriverWheel(s.TestDriverWheelAction)
		s.jsRT.ChainOnTestDriverTouch(s.TestDriverTouchAction)
		s.jsRT.ChainOnEscapeKey(func() bool {
			return s.CancelTestDriverDrag() || s.CloseTopmostAutoPopover()
		})
		s.jsRT.ChainOnUserInput(s.MarkUserInput)
		if s.media != nil {
			s.jsRT.SetMediaProvider(s.MediaController)
		}
		s.jsRT.ChainOnMutation(s.JSMutationSink())
		s.jsRT.ChainOnMutation(func() {
			s.styleDirty.Store(true)
			s.layoutDirty.Store(true)
		})
		s.jsRT.ChainOnMutation(s.cssomMutationChanged)
		s.jsRT.ChainOnViewportScroll(func(x, y float64) {
			s.scrollCbMu.Lock()
			fn := s.onViewportScroll
			s.scrollCbMu.Unlock()
			if fn != nil {
				fn(x, y)
			}
		})
	}
	if firstBind {
		s.jsRT.SetDOM(doc)
		s.runtimeBound = true
	} else {
		s.jsRT.QueueExistingIFrames()
	}
	s.jsRT.RefreshDocumentTreeReferences()
	s.jsRT.RefreshDocumentPatternMismatches()
	s.jsNodeBudget = newDocNodeBudget(doc)
	s.jsRT.SetMutationBudget(s.jsNodeBudget)
	if !s.documentStartRan {
		s.runUserScripts(userscript.RunAtDocumentStart)
		s.documentStartRan = true
	}
}

func (s *Session) runParserScript(doc *dom.Document, node *dom.Node, authorCSS []string) {
	if s.jsRT == nil || doc == nil || node == nil || !node.Element() || node.Data != "script" || !isClassicScript(node) {
		return
	}
	if node.Namespace != dom.NSHTML && (node.Namespace != dom.NSSVG || !node.SVGScriptReady) {
		return
	}
	if s.parserExecutedScripts == nil {
		s.parserExecutedScripts = make(map[*dom.Node]bool)
	}
	if s.parserExecutedScripts[node] {
		return
	}
	s.bindJSRuntime(doc)
	src := scriptSrc(node)
	if src != "" {
		if s.parserExternalCount >= maxExternalScripts {
			s.parserExecutedScripts[node] = true
			return
		}
		s.parserExternalCount++
	}
	if src != "" && (node.HasAttribute("async") || node.HasAttribute("defer")) {
		return
	}
	source, name := node.TextContent(), "inline"
	if src != "" {
		name = src
		if strings.HasPrefix(strings.ToLower(src), "data:") {
			var ok bool
			source, ok = decodeDataScriptURL(src)
			if !ok {
				s.parserExecutedScripts[node] = true
				return
			}
		} else {
			if s.scriptFetch == nil {
				s.parserExecutedScripts[node] = true
				return
			}
			abs, ok := s.resolveScriptURL(s.scriptBase, src)
			if !ok {
				s.parserExecutedScripts[node] = true
				return
			}
			name = abs
			data, err := s.scriptFetch(s.scriptBase, abs)
			if err != nil {
				s.parserExecutedScripts[node] = true
				return
			}
			source = string(data)
		}
	}
	s.parserExecutedScripts[node] = true
	if source == "" {
		return
	}
	if sig := s.installSignature(doc); sig != s.styleInstalled {
		sheets, err := s.collectSheets(doc, authorCSS)
		if err != nil {
			s.recordScriptError(err)
		} else {
			s.sheets = sheets
			s.styleResolver = style.NewResolver(sheets)
			s.styleDirty.Store(true)
			s.layoutDirty.Store(true)
			s.styleInstalled = sig
		}
	}
	s.ensureTransitionBaseline()
	s.loadParserDataImages(doc)
	if err := s.jsRT.RunParserScriptForNode(source, name, node); err != nil {
		s.recordScriptError(err)
	}
}

func (s *Session) loadFonts(sheets []*css.Stylesheet) {
	s.ensureLocalFonts()
	if s.fontFetch == nil || s.fontReg == nil {
		return
	}
	jobs := collectFontJobs(sheets, s.fontBase)
	if len(jobs) == 0 {
		return
	}
	s.fontsCollected = true
	if s.deferFonts {
		var immediate, pending []fontJob
		for _, job := range jobs {
			if s.loadedFontJobs[fontJobKey(job)] {
				continue
			}
			if job.srcURL == "" && job.localName != "" {
				immediate = append(immediate, job)
			} else {
				pending = append(pending, job)
			}
		}
		s.pendingFonts = pending
		if len(immediate) > 0 {
			s.applyFontJobs(immediate)
		}
		return
	}
	s.applyFontJobs(jobs)
}

func (s *Session) EnsureFontsCollected() {
	if s.fontsCollected || s.fontFetch == nil || s.fontReg == nil {
		return
	}
	sheets := s.sheets
	if len(sheets) == 0 {
		doc := s.Doc
		if doc == nil && s.jsRT != nil {
			doc = s.jsRT.BoundDocument()
		}
		if doc == nil {
			return
		}
		collected, err := s.collectSheets(doc, s.authorCSS)
		if err != nil {
			return
		}
		sheets = collected
	}
	if len(sheets) > 0 {
		s.loadFonts(sheets)
	}
}

func (s *Session) canvasCustomFontFace(family string, bold, italic bool, size float64) (font.Face, bool) {
	if s == nil || s.fontReg == nil || size <= 0 || size > 16384 || math.IsNaN(size) || math.IsInf(size, 0) {
		return nil, false
	}
	provider, ok := s.fontReg.(interface {
		Face(int32, frame.FontSlot) font.Face
	})
	if !ok {
		return nil, false
	}
	name := strings.ToLower(strings.Trim(strings.TrimSpace(family), "\"'"))
	if name == "" {
		return nil, false
	}
	s.opMu.Lock()
	var candidates []fontFaceReg
	for _, regs := range [][]fontFaceReg{s.localFontFaces, s.cssFontFaces, s.jsFontFaces} {
		for _, reg := range regs {
			if reg.idx != 0 && strings.EqualFold(strings.Trim(strings.TrimSpace(reg.family), "\"'"), name) {
				candidates = append(candidates, reg)
			}
		}
	}
	s.opMu.Unlock()
	if len(candidates) == 0 {
		return nil, false
	}
	chosen := candidates[0]
	for _, reg := range candidates {
		if reg.bold == bold && reg.italic == italic {
			chosen = reg
			break
		}
	}
	face := provider.Face(int32(math.Round(size)), frame.FontSlot{CustomIdx: chosen.idx, Bold: bold, Italic: italic})
	if face == nil {
		return nil, false
	}
	return face, true
}

func (s *Session) LoadedFontFamilies() []string {
	s.EnsureFontsCollected()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.customFonts == nil {
		return nil
	}
	return s.customFonts.Families()
}

func (s *Session) PendingFontFamilyCount() int {
	return len(s.pendingFonts)
}

func (s *Session) LoadDeferredFontsForFamilies(families []string) int {
	if s.Doc != nil && s.jsRT != nil {
		_ = s.flushCSSOMStyles(true)
	}
	s.EnsureFontsCollected()
	if len(families) == 0 {
		s.LoadDeferredFonts(nil)
		return 1
	}
	want := map[string]bool{}
	for _, family := range families {
		name := strings.ToLower(strings.Trim(strings.TrimSpace(family), "\"'"))
		if name != "" {
			want[name] = true
		}
	}
	var selected, remaining []fontJob
	for _, job := range s.pendingFonts {
		if want[strings.ToLower(strings.TrimSpace(job.family))] {
			selected = append(selected, job)
		} else {
			remaining = append(remaining, job)
		}
	}
	if len(selected) == 0 {
		return 0
	}
	s.pendingFonts = remaining
	atomic.AddInt32(&s.deferredActive, 1)
	defer atomic.AddInt32(&s.deferredActive, -1)
	s.applyFontJobs(selected)
	s.RefreshAfterFonts()
	return len(selected)
}

func (s *Session) DeferredFontsPending() int {
	return len(s.pendingFonts)
}

func (s *Session) LoadDeferredFonts(onReady func(loaded int)) {
	jobs := s.pendingFonts
	s.pendingFonts = nil
	if len(jobs) == 0 {
		if onReady != nil {
			onReady(0)
		}
		return
	}
	atomic.AddInt32(&s.deferredActive, 1)
	defer atomic.AddInt32(&s.deferredActive, -1)
	s.applyFontJobs(jobs)
	s.RefreshAfterFonts()
	if onReady != nil {
		onReady(1)
	}
}

func (s *Session) RefreshAfterFonts() {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if len(s.sheets) == 0 {
		return
	}
	s.workCounts.styleResolves.Add(1)
	if s.styleResolver == nil {
		s.styleResolver = style.NewResolver(s.sheets)
	}
	styles := s.styleResolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
	s.syncTransitions(s.Styles, styles, time.Now())
	s.Styles = styles
	s.workCounts.styleNodeVisits.Add(uint64(len(s.Styles)))
	s.PseudoStyles = s.styleResolver.ResolvePseudoElements(s.Doc, s.Styles, s.customFonts)
	if s.jsRT != nil {
		s.jsRT.ResolveFontsReady()
	}
}

func (s *Session) applyFontJobs(jobs []fontJob) {
	data := make([]FontResult, len(jobs))
	deadline := time.Now().Add(FontFetchBudget)
	const fontWorkers = 8
	sem := make(chan struct{}, fontWorkers)
	var wg sync.WaitGroup
	for i := range jobs {
		if time.Now().After(deadline) {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			if jobs[i].srcURL == "" {
				return
			}
			fetched, err := s.fontFetch(s.fontBase, jobs[i].srcURL)
			if err != nil {
				return
			}
			if !s.sub.take(len(fetched.Data)) {
				return
			}
			data[i] = fetched
		}(i)
	}
	wg.Wait()

	var fetchedBytes int64
	var regs []fontFaceReg
	var regKeys []string
	for i, j := range jobs {
		weightLo, weightHi := parseFontWeightRange(j.weightStr)
		bold := weightHi >= 700
		light := weightLo < 400
		italic := fontStyleIsItalic(j.styleStr)
		styleKind, angleLo, angleHi := parseFontStyleDescriptor(j.styleStr)
		stretchLo, stretchHi := style.ParseStretchRange(j.stretchStr)
		if j.srcURL == "" {
			if j.localName == "" {
				continue
			}
			idx, ok := s.localFontIndex(j.localName)
			if !ok {
				continue
			}
			sa, saSet := parseSizeAdjustDescriptor(j.sizeAdjustStr)
			regs = append(regs, fontFaceReg{family: j.family, idx: idx, bold: bold, italic: italic, light: light, ranges: j.ranges, weightLo: weightLo, weightHi: weightHi, styleKind: styleKind, angleLo: angleLo, angleHi: angleHi, stretchLo: stretchLo, stretchHi: stretchHi, mathScales: s.mathScriptScalesFor(idx), sizeAdjust: sa, sizeAdjustSet: saSet})
			regKeys = append(regKeys, fontJobKey(j))
			continue
		}
		if len(data[i].Data) == 0 {
			continue
		}
		fetchedBytes += int64(len(data[i].Data))
		if fetchedBytes > maxFontBytes {
			return
		}
		if !fontCORSAllowed(jobs[i].base, jobs[i].srcURL, data[i].Headers) {
			continue
		}
		idx, err := s.fontReg.Register(data[i].Data)
		if err != nil {
			continue
		}
		sa, saSet := parseSizeAdjustDescriptor(j.sizeAdjustStr)
		regs = append(regs, fontFaceReg{family: j.family, idx: idx, bold: bold, italic: italic, light: light, ranges: j.ranges, metrics: fontSizeAdjustMetrics(data[i].Data), weightLo: weightLo, weightHi: weightHi, styleKind: styleKind, angleLo: angleLo, angleHi: angleHi, stretchLo: stretchLo, stretchHi: stretchHi, mathScales: s.mathScriptScalesFor(idx), sizeAdjust: sa, sizeAdjustSet: saSet})
		regKeys = append(regKeys, fontJobKey(j))
	}
	s.opMu.Lock()
	if s.loadedFontJobs == nil {
		s.loadedFontJobs = map[string]bool{}
	}
	for _, key := range regKeys {
		s.loadedFontJobs[key] = true
	}
	s.cssFontFaces = append(s.cssFontFaces, regs...)
	fonts := &style.CustomFonts{}
	registerReg := func(reg fontFaceReg) {
		lo, hi := reg.weightLo, reg.weightHi
		if lo == 0 && hi == 0 {
			lo, hi = parseFontWeightRange("")
			if reg.bold {
				lo, hi = 700, 700
			} else if reg.light {
				lo, hi = 300, 300
			}
		}
		kind := reg.styleKind
		if kind == style.FontStyleNormal && reg.italic {
			kind = style.FontStyleItalic
		}
		slo, shi := reg.stretchLo, reg.stretchHi
		if slo <= 0 {
			slo, shi = 100, 100
		}
		fonts.RegisterStyled(reg.family, reg.idx, lo, hi, kind, reg.angleLo, reg.angleHi, slo, shi)
		fonts.SetUnicodeRange(reg.idx, reg.ranges)
		fonts.SetSizeAdjustMetrics(reg.idx, reg.metrics)
		if reg.sizeAdjustSet {
			fonts.SetDescriptorSizeAdjust(reg.idx, reg.sizeAdjust)
		}
		fonts.SetMathScriptScales(reg.idx, reg.mathScales)
		if aliaser, ok := s.fontReg.(interface{ AliasFontName(string, uint16) }); ok {
			aliaser.AliasFontName(reg.family, reg.idx)
		}
	}
	for _, reg := range s.localFontFaces {
		registerReg(reg)
	}
	for _, reg := range s.cssFontFaces {
		registerReg(reg)
	}
	for _, jf := range s.jsFontFaces {
		registerReg(jf)
	}
	s.customFonts = fonts
	s.opMu.Unlock()
}

type fontFaceReg struct {
	family        string
	idx           uint16
	bold          bool
	italic        bool
	light         bool
	ranges        []style.RuneRange
	weightLo      float32
	weightHi      float32
	styleKind     style.FontStyle
	angleLo       float32
	angleHi       float32
	stretchLo     float32
	stretchHi     float32
	metrics       style.FontSizeAdjustMetrics
	mathScales    style.MathScriptScales
	sizeAdjust    float32
	sizeAdjustSet bool
}

func (s *Session) mathScriptScalesFor(idx uint16) style.MathScriptScales {
	provider, ok := s.fontReg.(interface {
		MathScriptScales(uint16) (float32, float32, bool)
	})
	if !ok {
		return style.MathScriptScales{}
	}
	script, scriptScript, has := provider.MathScriptScales(idx)
	if !has {
		return style.MathScriptScales{}
	}
	return style.MathScriptScales{Script: script, ScriptScript: scriptScript}
}

func fontSizeAdjustMetrics(data []byte) style.FontSizeAdjustMetrics {
	var out style.FontSizeAdjustMetrics
	if len(data) == 0 {
		return out
	}
	parsed, err := sfnt.Parse(data)
	if err != nil {
		return out
	}
	upem := parsed.UnitsPerEm()
	if upem <= 0 {
		return out
	}
	ppem := fixed.I(int(upem))
	var buf sfnt.Buffer
	metrics, err := parsed.Metrics(&buf, ppem, font.HintingNone)
	if err != nil {
		return out
	}
	ratio := func(v fixed.Int26_6) float32 {
		if ppem == 0 {
			return 0
		}
		return float32(v) / float32(ppem)
	}
	out.ExHeight = ratio(metrics.XHeight)
	out.CapHeight = ratio(metrics.CapHeight)
	advance := func(r rune) float32 {
		gid, err := parsed.GlyphIndex(&buf, r)
		if err != nil || gid == 0 {
			return 0
		}
		adv, err := parsed.GlyphAdvance(&buf, gid, ppem, font.HintingNone)
		if err != nil {
			return 0
		}
		return ratio(adv)
	}
	out.ChWidth = advance('0')
	out.IcWidth = advance('水')
	out.IcHeight = out.IcWidth
	return out
}

func (s *Session) LoadJSFontFace(family, source string, data []byte, descriptors map[string]string) error {
	family = strings.TrimSpace(family)
	if family == "" {
		return fmt.Errorf("engine: font face family is empty")
	}
	localIdx := uint16(0)
	if len(data) == 0 {
		if localName, isLocal := parseLocalFontName(source); isLocal {
			idx, ok := s.localFontIndex(localName)
			if !ok {
				return fmt.Errorf("engine: local font %q is not available", localName)
			}
			localIdx = idx
			data = []byte{0}
		}
	}
	if len(data) == 0 {
		ref := ""
		if t, ok := css.ScanURL(source); ok {
			ref = strings.TrimSpace(css.URLPayload(t))
		}
		if ref == "" {
			return fmt.Errorf("engine: unsupported font source %q", source)
		}
		if strings.HasPrefix(strings.ToLower(ref), "data:") {
			decoded, err := decodeFontDataURL(ref)
			if err != nil {
				return err
			}
			data = decoded
		} else {
			if s.fontFetch == nil {
				return fmt.Errorf("engine: font loading is unavailable")
			}
			abs, ok := resolveSubresourceURL(s.fontBase, ref)
			if !ok {
				return fmt.Errorf("engine: font source %q cannot be resolved", ref)
			}
			fetched, err := s.fontFetch(s.fontBase, abs)
			if err != nil {
				return err
			}
			if !s.sub.take(len(fetched.Data)) {
				return fmt.Errorf("engine: font budget exhausted")
			}
			data = fetched.Data
		}
	}
	if len(data) > maxFontBytes {
		return fmt.Errorf("engine: font face exceeds the font byte limit")
	}
	if s.fontReg == nil {
		return fmt.Errorf("engine: no font registry is configured")
	}
	idx := localIdx
	if idx == 0 {
		registered, err := s.fontReg.Register(data)
		if err != nil {
			return err
		}
		idx = registered
	}
	weightLo, weightHi := parseFontWeightRange(descriptors["weight"])
	bold := weightHi >= 700
	light := weightLo < 400
	italic := fontStyleIsItalic(descriptors["style"])
	styleKind, angleLo, angleHi := parseFontStyleDescriptor(descriptors["style"])
	stretchLo, stretchHi := style.ParseStretchRange(descriptors["stretch"])
	ranges := style.ParseUnicodeRange(descriptors["unicodeRange"])
	metrics := fontSizeAdjustMetrics(data)
	sa, saSet := parseSizeAdjustDescriptor(descriptors["sizeAdjust"])
	s.ensureLocalFonts()
	s.opMu.Lock()
	s.jsFontFaces = append(s.jsFontFaces, fontFaceReg{family: family, idx: idx, bold: bold, italic: italic, light: light, ranges: ranges, metrics: metrics, weightLo: weightLo, weightHi: weightHi, styleKind: styleKind, angleLo: angleLo, angleHi: angleHi, stretchLo: stretchLo, stretchHi: stretchHi, mathScales: s.mathScriptScalesFor(idx), sizeAdjust: sa, sizeAdjustSet: saSet})
	if s.customFonts == nil {
		s.customFonts = &style.CustomFonts{}
		for _, reg := range s.localFontFaces {
			s.customFonts.RegisterStyled(reg.family, reg.idx, reg.weightLo, reg.weightHi, reg.styleKind, reg.angleLo, reg.angleHi, reg.stretchLo, reg.stretchHi)
			s.customFonts.SetMathScriptScales(reg.idx, reg.mathScales)
		}
	}
	s.customFonts.RegisterStyled(family, idx, weightLo, weightHi, styleKind, angleLo, angleHi, stretchLo, stretchHi)
	s.customFonts.SetUnicodeRange(idx, ranges)
	s.customFonts.SetSizeAdjustMetrics(idx, metrics)
	if saSet {
		s.customFonts.SetDescriptorSizeAdjust(idx, sa)
	}
	s.customFonts.SetMathScriptScales(idx, s.mathScriptScalesFor(idx))
	if aliaser, ok := s.fontReg.(interface{ AliasFontName(string, uint16) }); ok {
		aliaser.AliasFontName(family, idx)
	}
	s.opMu.Unlock()
	s.RefreshAfterFonts()
	return nil
}

func decodeFontDataURL(u string) ([]byte, error) {
	rest := strings.TrimPrefix(u, "data:")
	comma := strings.IndexByte(rest, ',')
	if comma < 0 {
		return nil, fmt.Errorf("engine: malformed data URI (no payload)")
	}
	meta, payload := rest[:comma], rest[comma+1:]
	isB64 := strings.HasSuffix(meta, ";base64")
	media := strings.TrimSuffix(meta, ";base64")
	if i := strings.IndexByte(media, ';'); i >= 0 {
		media = media[:i]
	}
	media = strings.TrimSpace(media)
	if media != "" && !strings.HasPrefix(media, "font/") && !strings.HasPrefix(media, "application/font") && !strings.HasPrefix(media, "application/octet-stream") {
		return nil, fmt.Errorf("engine: data URI is %q, not a font", media)
	}
	var data []byte
	var err error
	if isB64 {
		payload = strings.TrimSpace(payload)
		if len(payload) > maxFontBytes*4/3+8 {
			return nil, fmt.Errorf("engine: data URI payload exceeds font byte limit")
		}
		data, err = base64.StdEncoding.DecodeString(payload)
		if err != nil {
			data, err = base64.RawStdEncoding.DecodeString(payload)
		}
		if err != nil {
			return nil, fmt.Errorf("engine: data URI base64: %w", err)
		}
	} else {
		if len(payload) > maxFontBytes*3 {
			return nil, fmt.Errorf("engine: data URI payload exceeds font byte limit")
		}
		s, decErr := lenientPathUnescape(payload)
		if decErr != nil {
			return nil, fmt.Errorf("engine: data URI escape: %w", decErr)
		}
		data = []byte(s)
	}
	if len(data) > maxFontBytes {
		return nil, fmt.Errorf("engine: data URI decodes past the font byte limit")
	}
	return data, nil
}

func collectFontJobs(sheets []*css.Stylesheet, fontBase string) []fontJob {
	var jobs []fontJob
	seen := map[string]bool{}
	for _, sheet := range sheets {
		for _, ff := range sheet.FontFaces {
			if len(jobs) >= maxFontRequests {
				break
			}
			var family, srcURL, weightStr, styleStr, stretchStr, sizeAdjustStr, localName string
			var ranges []style.RuneRange
			for _, d := range ff.Declarations {
				switch d.Property {
				case "font-family":
					family = strings.Trim(d.Value, "\"'")
				case "src":
					srcURL = extractFontURL(d.Value)
					if srcURL == "" {
						localName, _ = parseLocalFontName(d.Value)
					}
				case "font-weight":
					weightStr = strings.TrimSpace(d.Value)
				case "font-style":
					styleStr = strings.TrimSpace(d.Value)
				case "font-stretch", "font-width":
					stretchStr = strings.TrimSpace(d.Value)
				case "unicode-range":
					ranges = style.ParseUnicodeRange(d.Value)
				case "size-adjust":
					sizeAdjustStr = strings.TrimSpace(d.Value)
				}
			}
			if family == "" || (srcURL == "" && localName == "") {
				continue
			}
			abs := ""
			if srcURL != "" {
				resolved, ok := resolveSubresourceURL(fontBase, srcURL)
				if !ok {
					continue
				}
				abs = resolved
			}
			job := fontJob{family: family, srcURL: abs, localName: localName, ranges: ranges, weightStr: weightStr, styleStr: styleStr, stretchStr: stretchStr, sizeAdjustStr: sizeAdjustStr, base: fontBase}
			key := fontJobKey(job)
			if seen[key] {
				continue
			}
			seen[key] = true
			jobs = append(jobs, job)
		}
	}
	return jobs
}

func fontJobKey(job fontJob) string {
	return job.family + "\x00" + job.srcURL + "\x00" + job.localName + "\x00" + job.weightStr + "\x00" + job.styleStr + "\x00" + job.stretchStr
}

func parseLocalFontName(v string) (string, bool) {
	lower := strings.ToLower(v)
	at := strings.Index(lower, "local(")
	if at < 0 {
		return "", false
	}
	rest := v[at+len("local("):]
	depth := 1
	var quote byte
	end := -1
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return "", false
	}
	name := strings.TrimSpace(rest[:end])
	name = strings.Trim(name, "\"'")
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	return name, true
}

func extractFontURL(v string) string {
	t, ok := css.ScanURL(v)
	if !ok {
		return ""
	}
	return css.URLPayload(t)
}

const maxFontRequests = 16

const maxFontBytes = 10 << 20

const FontFetchBudget = 6 * time.Second

const maxLoadedImages = 256

type ScriptFetcher func(base, url string) ([]byte, error)

type ScriptFetchContext struct {
	Dynamic bool
}

type ContextScriptFetcher func(fetchCtx ScriptFetchContext, base, url string) ([]byte, error)

type ModuleFetchResult struct {
	Body       []byte
	Headers    map[string]string
	URL        string
	StatusCode int
}

type ModuleFetcher func(base, url string) (ModuleFetchResult, error)

const maxExternalScripts = 128

const ScriptFetchBudget = 6 * time.Second

const ImageFetchBudget = 6 * time.Second

const MaxDocumentDecodedPixels = 33554432

type imageReservation struct {
	limit    int64
	reserved int64
	mu       sync.Mutex
}

func newImageReservation(limit int64) *imageReservation {
	return &imageReservation{limit: limit}
}

func (r *imageReservation) reserve(pixels int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if pixels > r.limit-r.reserved {
		return false
	}
	r.reserved += pixels
	return true
}

func (r *imageReservation) release(pixels int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reserved -= pixels
}

type imgRef struct {
	id        dom.NodeID
	abs       string
	bg        bool
	pseudo    style.PseudoKey
	hasPseudo bool
	border    bool
	mask      bool
	cors      bool
	generated string
}

func imageFetchKey(abs string, cors bool) string {
	if cors {
		return abs + "\x00cors"
	}
	return abs
}

func (r imgRef) fetchKey() string {
	return imageFetchKey(r.abs, r.cors)
}

func (s *Session) loadImages() {
	if s.Doc == nil {
		return
	}
	s.initImageMaps()
	if s.deferImages {
		s.pendingImgs = s.collectImageRefs()
		return
	}
	refs := s.collectImageRefs()
	s.applyImages(refs, s.fetchImages(refs))
}

func (s *Session) initImageMaps() {
	if s.imgReservation != nil {
		return
	}
	s.natural = make(map[dom.NodeID]layout.NaturalSize)
	s.decodedNatural = make(map[dom.NodeID]layout.NaturalSize)
	s.sourceNatural = make(map[dom.NodeID]layout.NaturalSize)
	s.images = make(map[dom.NodeID]stdimage.Image)
	s.generatedImages = make(map[string]stdimage.Image)
	s.scriptImgs = make(map[dom.NodeID]scriptImagePixels)
	s.pendingScriptImgs = make(map[dom.NodeID]scriptImagePixels)
	s.bgImages = make(map[dom.NodeID]stdimage.Image)
	s.bgImageLists = make(map[dom.NodeID][]stdimage.Image)
	s.pseudoBgImages = make(map[style.PseudoKey]stdimage.Image)
	s.pseudoBgImageLists = make(map[style.PseudoKey][]stdimage.Image)
	s.pseudoBgVectorRef = make(map[style.PseudoKey]string)
	s.borderImages = make(map[dom.NodeID]stdimage.Image)
	s.masks = make(map[dom.NodeID]stdimage.Image)
	s.pseudoMasks = make(map[style.PseudoKey]stdimage.Image)
	s.bgVectorSrc = make(map[string][]byte)
	s.bgVectorRef = make(map[dom.NodeID]string)
	s.bgNoRatio = make(map[string]bool)
	s.imageCache = make(map[string]stdimage.Image)
	s.parserDataImageTried = make(map[string]bool)
	s.svgFallback = make(map[string]bool)
	s.svgNoRatio = make(map[string]bool)
	s.svgRatioOnly = make(map[string]bool)
	s.svgMetaNatural = make(map[string]layout.NaturalSize)
	s.imgReservation = newImageReservation(MaxDocumentDecodedPixels)
	s.bgVectorUsed = 0
}

func (s *Session) DeferredImagesPending() int {
	s.imgMu.Lock()
	defer s.imgMu.Unlock()
	return len(s.pendingImgs)
}

func (s *Session) LoadDeferredImages(onReady func(loaded int)) {
	s.imgMu.Lock()
	refs := s.pendingImgs
	s.pendingImgs = nil
	s.imgMu.Unlock()
	loaded := 0
	if len(refs) > 0 && s.imgFetch != nil {
		atomic.AddInt32(&s.deferredActive, 1)
		defer atomic.AddInt32(&s.deferredActive, -1)
		byURL := s.fetchImages(refs)
		s.applyImages(refs, byURL)
		loaded = len(byURL)
	}
	if onReady != nil {
		onReady(loaded)
	}
}

func (s *Session) loadParserDataImages(doc *dom.Document) {
	if s == nil || doc == nil {
		return
	}
	s.initImageMaps()
	var refs []imgRef
	attempted := map[string]bool{}
	_ = walkDocumentNoStats(doc, nil, func(n *dom.Node) error {
		if !n.Element() || (n.Data != "img" && !dom.IsImageInput(n)) {
			return nil
		}
		candidate := resolveImgSource(n, s.viewportW, float32(s.dpr))
		src := strings.TrimSpace(candidate.Src)
		if !strings.HasPrefix(src, "data:") {
			return nil
		}
		s.imgMu.Lock()
		_, decoded := s.decodedNatural[n.ID]
		_, cached := s.imageCache[src]
		tried := s.parserDataImageTried[src]
		s.imgMu.Unlock()
		if decoded || (tried && !cached) {
			return nil
		}
		if !cached {
			attempted[src] = true
		}
		refs = append(refs, imgRef{id: n.ID, abs: src})
		return nil
	})
	if len(refs) == 0 {
		return
	}
	if len(attempted) > 0 {
		s.imgMu.Lock()
		for src := range attempted {
			s.parserDataImageTried[src] = true
		}
		s.imgMu.Unlock()
	}
	s.applyImages(refs, s.fetchImages(refs))
}

func (s *Session) collectImageRefs() []imgRef {
	s.updateImgSourceSizes()
	var refs, generatedRefs []imgRef
	seenGeneratedStyles := make(map[string]bool)
	seenGeneratedURLs := make(map[string]bool)
	var uniq []string
	seen := make(map[string]bool)
	_ = walkDocumentNoStats(s.Doc, nil, func(n *dom.Node) error {
		if !n.Element() {
			return nil
		}
		if n.Data == "img" || dom.IsImageInput(n) {
			candidate := resolveImgSource(n, s.viewportW, float32(s.dpr))
			if src := strings.TrimSpace(candidate.Src); src != "" {
				if strings.HasPrefix(src, "data:") {
					refs = append(refs, imgRef{id: n.ID, abs: src})
					if !seen[src] {
						seen[src] = true
						uniq = append(uniq, src)
					}
					return nil
				}
				if abs, ok := s.resolveImageURL(s.imgBase, src); ok {
					refs = append(refs, imgRef{id: n.ID, abs: abs})
					if !seen[abs] {
						seen[abs] = true
						uniq = append(uniq, abs)
					}
				}
			}
		}
		if st, ok := s.Styles[n.ID]; ok {
			for _, u := range backgroundImageURLs(st.BackgroundImageRaw, st.BackgroundImage) {
				s.appendImageRef(&refs, &uniq, seen, imgRef{id: n.ID, bg: true}, u)
			}
		}
		for _, pseudo := range []string{"before", "after", "first-letter"} {
			key := style.PseudoKey{NodeID: n.ID, Pseudo: pseudo}
			ps, ok := s.PseudoStyles[key]
			if !ok {
				continue
			}
			if pseudo != "first-letter" && ps.Display != style.DisplayNone && !seenGeneratedStyles[ps.ContentRaw] {
				seenGeneratedStyles[ps.ContentRaw] = true
				generatedRefs = s.appendGeneratedImageRefs(generatedRefs, ps, seenGeneratedURLs)
			}
			if ps.BackgroundImage != "" {
				for _, u := range backgroundImageURLs(ps.BackgroundImageRaw, ps.BackgroundImage) {
					s.appendImageRef(&refs, &uniq, seen, imgRef{bg: true, pseudo: key, hasPseudo: true}, u)
				}
			}
			s.appendImageRef(&refs, &uniq, seen, imgRef{mask: true, cors: true, pseudo: key, hasPseudo: true}, ps.MaskImage)
		}
		if st, ok := s.Styles[n.ID]; ok {
			s.appendImageRef(&refs, &uniq, seen, imgRef{id: n.ID, mask: true, cors: true}, st.MaskImage)
			s.appendImageRef(&refs, &uniq, seen, imgRef{id: n.ID, bg: true, border: true}, st.BorderImageValue().Source)
		}
		return nil
	})
	return append(refs, generatedRefs...)
}

func (s *Session) fetchImageBytes(u string) ([]byte, error) {
	if strings.HasPrefix(u, "data:") {
		return decodeDataImageURL(u)
	}
	if s.imgFetch == nil {
		return nil, fmt.Errorf("engine: no image fetcher for %q", u)
	}
	if bad, mixed := mixedContentURL(s.documentBase(), u); mixed {
		s.reportMixed(MixedContentImage, bad)
		return nil, errMixedContentBlocked
	}
	return s.imgFetch(s.imgBase, u)
}

type imageFetchUnit struct {
	key       string
	abs       string
	bgOnly    bool
	initiator string
}

func (s *Session) fetchImages(refs []imgRef) map[string]stdimage.Image {
	uniq := make([]imageFetchUnit, 0, len(refs))
	seen := make(map[string]int)
	bgOnly := make(map[string]bool)
	initiator := make(map[string]string)
	for _, r := range refs {
		key := r.fetchKey()
		kind := "css"
		if !r.bg && !r.mask && r.generated == "" {
			kind = "img"
		}
		if idx, ok := seen[key]; ok {
			if !r.bg {
				bgOnly[key] = false
			}
			if initiator[key] != "img" && kind == "img" {
				initiator[key] = kind
				uniq[idx].initiator = kind
			}
			continue
		}
		seen[key] = len(uniq)
		bgOnly[key] = r.bg
		initiator[key] = kind
		uniq = append(uniq, imageFetchUnit{key: key, abs: r.abs, bgOnly: r.bg, initiator: kind})
	}
	absByKey := make(map[string]string, len(uniq))
	for _, unit := range uniq {
		absByKey[unit.key] = unit.abs
	}
	byURL := make(map[string]stdimage.Image, len(uniq))
	s.imgMu.Lock()
	for _, unit := range uniq {
		if img, ok := s.imageCache[unit.key]; ok {
			byURL[unit.key] = img
		}
	}
	s.imgMu.Unlock()
	fresh := uniq[:0]
	for _, unit := range uniq {
		if _, ok := byURL[unit.key]; ok {
			continue
		}
		fresh = append(fresh, unit)
	}
	uniq = fresh
	var mu sync.Mutex
	loaded := 0
	if len(uniq) > maxLoadedImages {
		uniq = uniq[:maxLoadedImages]
	}
	deadline := time.Now().Add(ImageFetchBudget)
	const imageWorkers = 12
	sem := make(chan struct{}, imageWorkers)
	var wg sync.WaitGroup
	s.imgMu.Lock()
	if s.imgReservation == nil {
		s.imgReservation = newImageReservation(MaxDocumentDecodedPixels)
	}
	reservation := s.imgReservation
	s.imgMu.Unlock()
	for _, unit := range uniq {
		unit := unit
		if time.Now().After(deadline) {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			mu.Lock()
			full := loaded >= maxLoadedImages
			mu.Unlock()
			if full {
				return
			}
			u := unit.abs
			var startedAt float64
			if s.jsRT != nil {
				startedAt = s.jsRT.PerformanceNow()
			}
			data, err := s.fetchImageBytes(u)
			if err != nil || len(data) == 0 {
				return
			}
			if !s.sub.take(len(data)) {
				return
			}
			if s.jsRT != nil && !strings.HasPrefix(u, "data:") {
				s.jsRT.RecordResourceTiming(unit.initiator, u, startedAt, len(data), true)
			}
			if bgOnly[unit.key] && imgdec.IsSVG(data) {
				hasDims, hasRatio := imgdec.SVGIntrinsicKind(data)
				if (!hasDims && !hasRatio) || imgdec.SVGPreserveNone(data) {
					mu.Lock()
					if s.bgVectorSrc == nil {
						s.bgVectorSrc = make(map[string][]byte)
					}
					s.bgVectorSrc[u] = data
					if !hasDims && !hasRatio {
						if s.bgNoRatio == nil {
							s.bgNoRatio = make(map[string]bool)
						}
						s.bgNoRatio[u] = true
					}
					mu.Unlock()
					return
				}
			}
			cfg, err := imgdec.Probe(data)
			if err != nil {
				if w, h, ok := imgdec.SVGOversizedIntrinsicSize(data); ok {
					mu.Lock()
					if s.svgMetaNatural == nil {
						s.svgMetaNatural = make(map[string]layout.NaturalSize)
					}
					s.svgMetaNatural[u] = layout.NaturalSize{W: float32(w), H: float32(h)}
					mu.Unlock()
				}
				return
			}
			pixels := int64(cfg.Width) * int64(cfg.Height)
			if !reservation.reserve(pixels) {
				return
			}
			img, err := imgdec.Decode(data)
			if err != nil {
				reservation.release(pixels)
				return
			}
			fallback := false
			noRatio := false
			ratioOnly := false
			if imgdec.IsSVG(data) {
				hasDims, hasRatio := imgdec.SVGIntrinsicKind(data)
				fallback = !hasDims && !hasRatio
				noRatio = !hasDims && !hasRatio
				if hasRatio && !hasDims {
					_, _, hasW, hasH := imgdec.SVGAbsoluteDims(data)
					ratioOnly = !hasW && !hasH
				}
			}
			mu.Lock()
			loaded++
			byURL[unit.key] = img
			if fallback {
				s.svgFallback[u] = true
			}
			if noRatio {
				if s.svgNoRatio == nil {
					s.svgNoRatio = make(map[string]bool)
				}
				s.svgNoRatio[u] = true
			}
			if ratioOnly {
				if s.svgRatioOnly == nil {
					s.svgRatioOnly = make(map[string]bool)
				}
				s.svgRatioOnly[u] = true
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	s.imgMu.Lock()
	for unitKey, img := range byURL {
		s.imageCache[unitKey] = img
		if abs, ok := absByKey[unitKey]; ok {
			s.imageCache[abs] = img
		}
	}
	s.imgMu.Unlock()
	return byURL
}

func (s *Session) applyImages(refs []imgRef, byURL map[string]stdimage.Image) {
	s.imgMu.Lock()
	defer s.imgMu.Unlock()
	claimed := make(map[dom.NodeID]bool)
	claimedPseudo := make(map[style.PseudoKey]bool)
	bgLists := make(map[dom.NodeID][]stdimage.Image)
	pseudoBgLists := make(map[style.PseudoKey][]stdimage.Image)
	claimedBorder := make(map[dom.NodeID]bool)
	claimedMask := make(map[dom.NodeID]bool)
	claimedPseudoMask := make(map[style.PseudoKey]bool)
	for _, r := range refs {
		if r.generated != "" {
			if img, ok := byURL[r.fetchKey()]; ok {
				s.generatedImages[r.generated] = img
			}
			continue
		}
		if r.mask {
			if r.hasPseudo {
				if claimedPseudoMask[r.pseudo] {
					continue
				}
				if img, ok := byURL[r.fetchKey()]; ok {
					if s.pseudoMasks == nil {
						s.pseudoMasks = make(map[style.PseudoKey]stdimage.Image)
					}
					s.pseudoMasks[r.pseudo] = img
					claimedPseudoMask[r.pseudo] = true
				}
				continue
			}
			if claimedMask[r.id] {
				continue
			}
			if img, ok := byURL[r.fetchKey()]; ok {
				s.masks[r.id] = img
				claimedMask[r.id] = true
			}
			continue
		}
		if r.border {
			if claimedBorder[r.id] {
				continue
			}
			if _, ok := s.bgVectorSrc[r.abs]; ok {
				continue
			}
			if img, ok := byURL[r.fetchKey()]; ok {
				s.borderImages[r.id] = img
				claimedBorder[r.id] = true
			}
			continue
		}
		if r.bg {
			idx := 0
			if r.hasPseudo {
				idx = len(pseudoBgLists[r.pseudo])
				pseudoBgLists[r.pseudo] = append(pseudoBgLists[r.pseudo], nil)
			} else {
				idx = len(bgLists[r.id])
				bgLists[r.id] = append(bgLists[r.id], nil)
			}
			if _, ok := s.bgVectorSrc[r.abs]; ok {
				if idx == 0 {
					if r.hasPseudo {
						s.pseudoBgVectorRef[r.pseudo] = r.abs
					} else {
						s.bgVectorRef[r.id] = r.abs
					}
				}
				continue
			}
			img, ok := byURL[r.fetchKey()]
			if !ok {
				continue
			}
			if r.hasPseudo {
				pseudoBgLists[r.pseudo][idx] = img
				if !claimedPseudo[r.pseudo] {
					s.pseudoBgImages[r.pseudo] = img
					claimedPseudo[r.pseudo] = true
				}
			} else {
				bgLists[r.id][idx] = img
				if !claimed[r.id] {
					s.bgImages[r.id] = img
					claimed[r.id] = true
				}
			}
			continue
		}
		img, ok := byURL[r.fetchKey()]
		if !ok {
			if nat, has := s.svgMetaNatural[r.abs]; has {
				if s.decodedNatural == nil {
					s.decodedNatural = make(map[dom.NodeID]layout.NaturalSize)
				}
				s.decodedNatural[r.id] = nat
				s.syncNaturalSizeLocked(r.id)
			}
			continue
		}
		if b := img.Bounds(); b.Dx() > 0 && b.Dy() > 0 {
			noRatio := s.svgNoRatio[r.abs]
			ratioOnly := s.svgRatioOnly[r.abs]
			s.decodedNatural[r.id] = layout.NaturalSize{W: float32(b.Dx()), H: float32(b.Dy()), NoRatio: noRatio, RatioOnly: ratioOnly}
			s.syncNaturalSizeLocked(r.id)
			s.images[r.id] = img
		}
	}
	if s.bgImageLists == nil {
		s.bgImageLists = make(map[dom.NodeID][]stdimage.Image)
	}
	for id, list := range bgLists {
		s.bgImageLists[id] = list
	}
	if s.pseudoBgImageLists == nil {
		s.pseudoBgImageLists = make(map[style.PseudoKey][]stdimage.Image)
	}
	for key, list := range pseudoBgLists {
		s.pseudoBgImageLists[key] = list
	}
}

func (s *Session) attachVectorBackground(candidate *layout.Arena, i int, abs string) {
	data, ok := s.bgVectorSrc[abs]
	if !ok || len(data) == 0 {
		return
	}
	obj := &candidate.Objects[i]
	if obj.Style == nil {
		return
	}
	x0, y0, x1, y1 := obj.BgAreaRect(obj.Style.BackgroundOrigin)
	areaW, areaH := x1-x0, y1-y0
	if areaW <= 0 || areaH <= 0 {
		return
	}
	var natW, natH float32
	if cfg, err := imgdec.Probe(data); err == nil {
		natW, natH = float32(cfg.Width), float32(cfg.Height)
	}
	if obj.Style.BackgroundSize == style.BgSizeAuto {
		if hasDims, _ := imgdec.SVGIntrinsicKind(data); !hasDims {
			aw, ah, hasW, hasH := imgdec.SVGAbsoluteDims(data)
			rw, rh, hasRatio := imgdec.SVGRatio(data)
			switch {
			case hasW && hasH:
				natW, natH = float32(aw), float32(ah)
			case hasW && hasRatio && rw > 0:
				natW, natH = float32(aw), float32(aw*rh/rw)
			case hasH && hasRatio && rh > 0:
				natW, natH = float32(ah*rw/rh), float32(ah)
			case hasW:
				natW, natH = float32(aw), areaH
			case hasH:
				natW, natH = areaW, float32(ah)
			case hasRatio && rw > 0 && rh > 0:
				scale := areaW / float32(rw)
				if s := areaH / float32(rh); s < scale {
					scale = s
				}
				natW, natH = float32(rw)*scale, float32(rh)*scale
			default:
				if imgdec.SVGDefersBothSides(data) {
					natW, natH = areaW, areaH
				}
			}
		}
	}
	if bs := obj.Style.BackgroundSize; bs == style.BgSizeCover || bs == style.BgSizeContain {
		if hasDims, _ := imgdec.SVGIntrinsicKind(data); !hasDims {
			if rw, rh, ok := imgdec.SVGRatio(data); ok {
				natW, natH = float32(rw), float32(rh)
			}
		}
	}
	tileW, tileH := paint.BGTileSize(obj.Style, areaW, areaH, natW, natH, s.bgNoRatio[abs])
	tw, th := int(tileW+0.5), int(tileH+0.5)
	if tw <= 0 || th <= 0 {
		return
	}
	if tw > imgdec.MaxImageDimension || th > imgdec.MaxImageDimension {
		if obj.Style.BackgroundSize != style.BgSizeCover {
			return
		}
		scale := float64(imgdec.MaxImageDimension) / float64(tw)
		if s := float64(imgdec.MaxImageDimension) / float64(th); s < scale {
			scale = s
		}
		tw = int(float64(tw)*scale + 0.5)
		th = int(float64(th)*scale + 0.5)
		if tw <= 0 || th <= 0 {
			tw = int(areaW + 0.5)
			th = int(areaH + 0.5)
		}
		if tw <= 0 || th <= 0 || tw > imgdec.MaxImageDimension || th > imgdec.MaxImageDimension {
			return
		}
	}
	pixels := int64(tw) * int64(th)
	if s.imgReservation == nil || !s.imgReservation.reserve(pixels) {
		return
	}
	img, err := imgdec.DecodeSVGAt(data, tw, th)
	if err != nil {
		s.imgReservation.release(pixels)
		return
	}
	s.bgVectorUsed += pixels
	obj.BgImage = img
	obj.BgVector = true
	obj.BgNoRatio = s.bgNoRatio[abs]
}

func (s *Session) styleViewport() style.Viewport {
	return style.Viewport{W: s.viewportW, H: s.viewportH, DarkMode: s.darkMode}
}

func pseudoStyleKey(k layout.BoxKey) (style.PseudoKey, bool) {
	var pseudo string
	switch k.Kind() {
	case layout.BoxKindPseudoBefore:
		pseudo = "before"
	case layout.BoxKindPseudoAfter:
		pseudo = "after"
	case layout.BoxKindPseudoFirstLetter:
		pseudo = "first-letter"
	case layout.BoxKindPseudoBackdrop:
		pseudo = "backdrop"
	default:
		return style.PseudoKey{}, false
	}
	return style.PseudoKey{NodeID: dom.NodeID(k.NodeID()), Pseudo: pseudo}, true
}

func (s *Session) recordViewportWidth(w float32) {
	if finite(float64(w)) && w > 0 && w <= MaxGeometry {
		s.viewportW = w
	}
}

func (s *Session) Viewport() (w, h float32) {
	return s.viewportW, s.viewportH
}

func (s *Session) SetDevicePixelRatio(dpr float32) {
	if s == nil || validateScale(float64(dpr)) != nil {
		return
	}
	s.opMu.Lock()
	s.dpr = dpr
	s.opMu.Unlock()
	if s.jsRT != nil {
		s.jsRT.SetDevicePixelRatio(float64(dpr))
	}
}

func (s *Session) Reflow(viewportW float32) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.imgMu.Lock()
	imgLocked := true
	defer func() {
		if imgLocked {
			s.imgMu.Unlock()
		}
	}()
	if err := validateWidth(viewportW); err != nil {
		return err
	}
	if s == nil {
		return fmt.Errorf("missing session")
	}
	s.viewportW = viewportW
	if err := s.validateLayoutInput(); err != nil {
		return err
	}
	s.updateImgSourceSizesLocked()
	s.workCounts.layoutBuilds.Add(1)
	hint := 0
	if s.Arena != nil {
		hint = len(s.Arena.Objects)
	}
	candidate := layout.BuildIntoArena(s.takeSpareArena(), s.Doc, s.animatedLayoutStyles(), s.PseudoStyles, s.generatedImages, hint)
	candidate.Metrics = newCachedMetrics(s.metrics)
	candidate.NaturalSizes = s.natural
	layout.Block(candidate, layout.ObjectID(1), viewportW, s.viewportH)
	if err := validateArenaPrePositioning(candidate); err != nil {
		s.spareArena = candidate
		return err
	}
	layout.Inline(candidate, layout.ObjectID(1))
	s.applyImplicitPopoverAnchors(candidate)
	s.applyScrollInfo(candidate)
	layout.Positioning(candidate, layout.ObjectID(1), viewportW, s.viewportH)
	if err := validateArena(candidate); err != nil {
		s.spareArena = candidate
		return err
	}
	if s.imgReservation != nil {
		s.imgReservation.release(s.bgVectorUsed)
		s.bgVectorUsed = 0
	}
	s.attachArenaImagesLocked(candidate)
	if s.jsRT != nil {
		for i := range candidate.Objects {
			if n := candidate.Objects[i].Node; n != nil && n.Data == "canvas" {
				ops := s.jsRT.CanvasOps(int(n.ID))
				if len(ops) > 0 {
					w, h := s.jsRT.CanvasDimensions(int(n.ID))
					if canvasBitmapFits(w, h) {
						b := frame.NewBitmap(w, h)
						frameOps := make([]frame.CanvasOp, len(ops))
						for j, op := range ops {
							frameOps[j] = frame.CanvasOp{Method: op.Method, Args: op.Args}
						}
						frame.ReplayCanvasOps(b, frameOps, w, h)
						candidate.Objects[i].Image = b.AsRGBA()
						s.jsRT.SetCanvasBitmap(int(n.ID), b.RGBA, w, h)
					}
				}
			}
		}
	}
	if s.jsRT != nil {
		s.imgMu.Unlock()
		imgLocked = false
		s.jsRT.SetViewportRect(0, 0, s.viewportW, s.viewportH)
		s.jsRT.SetDevicePixelRatio(float64(s.dpr))
		hasIO, hasRO := s.jsRT.HasLayoutObservers()
		if hasIO || hasRO {
			for i := range candidate.Objects {
				if n := candidate.Objects[i].Node; n != nil {
					if hasIO {
						s.jsRT.SetElementRect(int(n.ID), candidate.Objects[i].X, candidate.Objects[i].Y, candidate.Objects[i].W, candidate.Objects[i].H)
					}
					if hasRO {
						s.jsRT.SetElementSize(n, float64(candidate.Objects[i].W), float64(candidate.Objects[i].H))
					}
				}
			}
			if hasIO {
				s.jsRT.CheckIntersections()
			}
			if hasRO {
				s.jsRT.DrainResizeObservers()
			}
		}
	}
	candidate.Metrics = s.metrics
	s.commitArena(candidate)
	s.arenaTreeSeq = s.Doc.TreeSeq()
	s.layoutDirty.Store(false)
	s.selActive = false
	s.findMarks = nil
	s.findActive = 0
	return nil
}

func (s *Session) attachArenaImagesLocked(candidate *layout.Arena) {
	if s.images != nil {
		for i := range candidate.Objects {
			obj := &candidate.Objects[i]
			if n := obj.Node; n != nil {
				if img, ok := s.images[n.ID]; ok {
					obj.Image = img
				}
				if img, ok := s.bgImages[n.ID]; ok {
					obj.BgImage = img
				}
				if imgs, ok := s.bgImageLists[n.ID]; ok {
					obj.BgImages = imgs
				}
				if img, ok := s.masks[n.ID]; ok {
					obj.MaskImage = img
				}
				if img, ok := s.borderImages[n.ID]; ok {
					obj.BorderImage = img
				}
				if abs, ok := s.bgVectorRef[n.ID]; ok {
					s.attachVectorBackground(candidate, i, abs)
				}
			}
			if key, ok := pseudoStyleKey(obj.Key); ok {
				if img, ok := s.pseudoMasks[key]; ok {
					obj.MaskImage = img
				}
				if img, ok := s.pseudoBgImages[key]; ok {
					obj.BgImage = img
				}
				if imgs, ok := s.pseudoBgImageLists[key]; ok {
					obj.BgImages = imgs
				}
				if abs, ok := s.pseudoBgVectorRef[key]; ok {
					s.attachVectorBackground(candidate, i, abs)
				}
			}
		}
	}
	if s.media != nil {
		for i := range candidate.Objects {
			if n := candidate.Objects[i].Node; n != nil && n.Data == "video" {
				if c := s.media.controllerByID(n.ID); c != nil {
					candidate.Objects[i].Media = c.View()
				}
			}
		}
	} else {
		for i := range candidate.Objects {
			if n := candidate.Objects[i].Node; n != nil && n.Data == "video" {
				candidate.Objects[i].Media = paint.VideoView{
					State:       paint.VideoFailed,
					Message:     "playback unsupported",
					Unsupported: true,
				}
			}
		}
	}
}

func hitBoxContains(obj *layout.Object, tx, ty float32) bool {
	x0, y0, x1, y1 := obj.BorderRect()
	if obj.Style == nil {
		return tx >= x0 && tx < x1 && ty >= y0 && ty < y1
	}
	return obj.Style.UsedBorderRadius(x1-x0, y1-y0, 1).Contains(x0, y0, x1, y1, tx, ty)
}

func (s *Session) HitTestLink(x, y float32) string {
	if s.Arena == nil {
		return ""
	}
	objs := s.Arena.Objects
	for i := len(objs) - 1; i >= 1; i-- {
		obj := &objs[i]
		if obj.Style != nil && obj.Style.PointerEvents == "none" {
			continue
		}
		adjX, adjY := s.ancestorScrollOffset(obj)
		tx, ty := x+adjX, y+adjY
		if !hitBoxContains(obj, tx, ty) {
			continue
		}
		for cur := &objs[i]; cur != nil; cur = parentObj(objs, cur) {
			if cur.Style != nil && cur.Style.PointerEvents == "none" {
				break
			}
			if cur.Node != nil && cur.Node.DataAtom == dom.AtomA {
				if href := cur.Node.GetAttribute("href"); href != "" {
					return href
				}
			}
		}
	}
	return ""
}

type LinkInfo struct {
	Href   string
	Target string
	Rel    string
}

func (s *Session) HitTestLinkInfo(x, y float32) LinkInfo {
	if s.Arena == nil {
		return LinkInfo{}
	}
	objs := s.Arena.Objects
	for i := len(objs) - 1; i >= 1; i-- {
		obj := &objs[i]
		if obj.Style != nil && obj.Style.PointerEvents == "none" {
			continue
		}
		adjX, adjY := s.ancestorScrollOffset(obj)
		tx, ty := x+adjX, y+adjY
		if !hitBoxContains(obj, tx, ty) {
			continue
		}
		for cur := &objs[i]; cur != nil; cur = parentObj(objs, cur) {
			if cur.Style != nil && cur.Style.PointerEvents == "none" {
				break
			}
			if cur.Node == nil || cur.Node.DataAtom != dom.AtomA {
				continue
			}
			href := cur.Node.GetAttribute("href")
			if href == "" {
				continue
			}
			info := LinkInfo{
				Href:   href,
				Target: strings.TrimSpace(cur.Node.GetAttribute("target")),
				Rel:    cur.Node.GetAttribute("rel"),
			}
			if info.Target == "" && cur.Node.Doc != nil {
				cur.Node.Doc.Node.Walk(func(candidate *dom.Node) bool {
					if candidate.Element() && candidate.Namespace == dom.NSHTML && candidate.Data == "base" && candidate.HasAttribute("target") {
						info.Target = strings.TrimSpace(candidate.GetAttribute("target"))
						return false
					}
					return true
				})
			}
			return info
		}
	}
	return LinkInfo{}
}

func (s *Session) HitTestImage(x, y float32) string {
	if s.Arena == nil {
		return ""
	}
	objs := s.Arena.Objects
	for i := len(objs) - 1; i >= 1; i-- {
		obj := &objs[i]
		if obj.Style != nil && obj.Style.PointerEvents == "none" {
			continue
		}
		adjX, adjY := s.ancestorScrollOffset(obj)
		tx, ty := x+adjX, y+adjY
		if !hitBoxContains(obj, tx, ty) {
			continue
		}
		if obj.Node != nil && obj.Node.DataAtom == dom.AtomImg {
			if src := resolveImgSource(obj.Node, s.viewportW, float32(s.dpr)).Src; src != "" {
				return src
			}
		}
	}
	return ""
}

func resolveImgSource(n *dom.Node, viewportW, dpr float32) style.ImageSource {
	return selectedImageSource(n, viewportW, dpr)
}

func (s *Session) updateImgSourceSizes() {
	s.imgMu.Lock()
	defer s.imgMu.Unlock()
	s.updateImgSourceSizesLocked()
}

func (s *Session) updateImgSourceSizesLocked() {
	if s.Doc == nil || s.natural == nil || s.decodedNatural == nil || s.sourceNatural == nil {
		return
	}
	clear(s.sourceNatural)
	_ = walkDocumentNoStats(s.Doc, &s.cssomWalkScratch, func(n *dom.Node) error {
		if n.Element() && (n.Data == "img" || dom.IsImageInput(n)) {
			candidate := resolveImgSource(n, s.viewportW, float32(s.dpr))
			if candidate.W > 0 && candidate.H > 0 {
				s.sourceNatural[n.ID] = layout.NaturalSize{W: candidate.W, H: candidate.H, FromSource: true}
			}
			s.syncNaturalSizeLocked(n.ID)
		}
		return nil
	})
}

func (s *Session) syncNaturalSizeLocked(id dom.NodeID) {
	if s.natural == nil {
		return
	}
	if size, ok := s.sourceNatural[id]; ok {
		s.natural[id] = size
		return
	}
	if size, ok := s.decodedNatural[id]; ok {
		s.natural[id] = size
		return
	}
	delete(s.natural, id)
}

func (s *Session) ClickAt(x, y float32) bool {
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	s.opMu.Lock()
	s.pressFocusChanged = false
	s.opMu.Unlock()
	s.dismissValidationBubble()
	var dismissedPopup *dom.Node
	if open := s.selectPopupNode(); open != nil {
		if s.clickSelectPopup(x, y) {
			return true
		}
		dismissedPopup = open
	}
	hitNode := s.nodeAt(x, y)
	dismissed := s.dismissAutoPopoversExcept(hitNode)
	if hitNode != nil && !hitNode.Element() {
		for hitNode != nil && !hitNode.Element() {
			hitNode = hitNode.Parent
		}
	}
	count := s.nextPressCount(hitNode, x, y)
	disabled := disabledFormControlAt(hitNode)
	captured := (*dom.Node)(nil)
	if hitNode != nil {
		captured = s.dispatchPointerSequence(hitNode, x, y, disabled != nil, count)
	}
	clickNode := hitNode
	if captured != nil {
		clickNode = captured
	}
	if disabled != nil {
		return dismissed || dismissedPopup != nil
	}
	if isRangeInput(hitNode) && !dom.IsFormControlDisabled(hitNode) {
		if s.jsRT != nil {
			s.jsRT.SetTransientUserActivation(true)
		}
		click := newPointerClickEvent(x, y, count)
		if !dom.DispatchEvent(clickNode, click) {
			return true
		}
		s.opMu.Lock()
		changed := s.setRangeValueAtLocked(hitNode, x)
		rt := s.jsRT
		s.opMu.Unlock()
		if changed {
			if rt != nil {
				rt.DispatchTrustedInput(hitNode, nil, "", false)
			} else {
				event := dom.NewTrustedInputEvent("input", true, false, nil, "", false)
				dom.DispatchEvent(hitNode, &event.Event)
			}
			dom.DispatchEvent(hitNode, dom.NewTrustedEvent("change", true, false))
		}
		if count == 2 {
			dispatchDoubleClick(hitNode, x, y)
		}
		return true
	}

	n := s.activatableAt(x, y)
	if captured != nil {
		n = captured
	}
	if n == nil {
		if clickNode != nil {
			if s.jsRT != nil {
				s.jsRT.SetTransientUserActivation(true)
			}
			click := newPointerClickEvent(x, y, count)
			activated := false
			if dom.DispatchEvent(clickNode, click) {
				activated = s.activateLabeledControl(clickNode, x, y)
			}
			if sel := s.openableSelect(clickNode); sel != nil && sel != dismissedPopup {
				s.openSelectPopup(sel, x, y)
				return true
			}
			if count == 2 {
				dispatchDoubleClick(hitNode, x, y)
			}
			if activated {
				return true
			}
		}
		return dismissed || dismissedPopup != nil
	}
	if s.jsRT != nil {
		s.jsRT.SetTransientUserActivation(true)
	}
	ev := newPointerClickEvent(x, y, count)
	if !dom.DispatchEvent(n, ev) {
		return true
	}
	s.runClickDefault(n)
	if count == 2 {
		dispatchDoubleClick(n, x, y)
	}
	return true
}

type pressSequence struct {
	node  *dom.Node
	at    time.Time
	x     float32
	y     float32
	count int
}

const (
	multiPressInterval = 500 * time.Millisecond
	multiPressSlop     = float32(4)
)

func (s *Session) nextPressCount(target *dom.Node, x, y float32) int {
	return nextCountIn(&s.press, target, x, y)
}

func nextCountIn(seq *pressSequence, target *dom.Node, x, y float32) int {
	now := time.Now()
	repeated := seq.node == target && target != nil &&
		now.Sub(seq.at) <= multiPressInterval &&
		abs32(x-seq.x) <= multiPressSlop && abs32(y-seq.y) <= multiPressSlop
	if repeated {
		seq.count++
	} else {
		seq.count = 1
	}
	seq.node = target
	seq.at = now
	seq.x = x
	seq.y = y
	return seq.count
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func newPointerClickEvent(x, y float32, count int) *dom.Event {
	click := dom.NewTrustedPointerEvent("click", int32(x), int32(y), 0)
	if pointer := click.AsPointer(); pointer != nil {
		pointer.Detail = count
	}
	return click
}

func dispatchDoubleClick(target *dom.Node, x, y float32) {
	if target == nil {
		return
	}
	dom.DispatchEvent(target, dom.NewTrustedMouseEvent("dblclick", int32(x), int32(y), 0, 0, 2))
}

func (s *Session) dispatchPointerSequence(target *dom.Node, x, y float32, disabled bool, count int) *dom.Node {
	if target == nil || s.Doc == nil {
		return nil
	}
	cx, cy := int32(x), int32(y)
	s.keyboardFocusModality = false
	if s.jsRT != nil {
		s.jsRT.SetKeyboardModality(false)
	}
	s.Doc.BeginPointerPress()
	defer s.Doc.EndPointerPress()
	down := dom.NewTrustedPointerEvent("pointerdown", cx, cy, 0)
	if pointer := down.AsPointer(); pointer != nil {
		pointer.Buttons = 1
	}
	dom.DispatchEvent(target, down)
	if disabled {
		dom.DispatchEvent(target, dom.NewTrustedPointerEvent("pointerup", cx, cy, 0))
		return nil
	}
	mouseDown := dom.NewTrustedMouseEvent("mousedown", cx, cy, 0, 1, count)
	if dom.DispatchEvent(target, mouseDown) {
		if s.FocusControl(x, y) {
			s.opMu.Lock()
			s.pressFocusChanged = true
			s.opMu.Unlock()
		}
	}
	if captured := s.Doc.PromotePointerCapture(); captured != nil {
		dom.DispatchEvent(captured, dom.NewTrustedPointerEvent("gotpointercapture", cx, cy, -1))
	}
	upTarget := target
	activeCapture := s.Doc.CapturedPointerNode()
	if activeCapture != nil {
		upTarget = activeCapture
	}
	dom.DispatchEvent(upTarget, dom.NewTrustedPointerEvent("pointerup", cx, cy, 0))
	dom.DispatchEvent(upTarget, dom.NewTrustedMouseEvent("mouseup", cx, cy, 0, 0, count))
	if lost := s.Doc.TakeLostPointerCapture(); lost != nil {
		dom.DispatchEvent(lost, dom.NewTrustedPointerEvent("lostpointercapture", cx, cy, -1))
	}
	return activeCapture
}

type auxPressSequence struct {
	node     *dom.Node
	button   int
	count    int
	disabled bool
}

func auxButtonBits(button int) int {
	if button == 1 {
		return 4
	}
	return 2
}

func (s *Session) hitElementAt(x, y float32) *dom.Node {
	n := s.nodeAt(x, y)
	for n != nil && !n.Element() {
		n = n.Parent
	}
	return n
}

func commonAncestorNode(a, b *dom.Node) *dom.Node {
	if a == nil || b == nil {
		return nil
	}
	ancestors := make(map[*dom.Node]bool)
	for n := a; n != nil; n = n.Parent {
		ancestors[n] = true
	}
	for n := b; n != nil; n = n.Parent {
		if ancestors[n] {
			return n
		}
	}
	return nil
}

func (s *Session) RightPressAt(x, y float32) bool {
	s.opMu.Lock()
	s.pressFocusChanged = false
	s.opMu.Unlock()
	if s.Doc == nil {
		return false
	}
	target := s.hitElementAt(x, y)
	if target == nil {
		s.auxPress = nil
		return false
	}
	count := nextCountIn(&s.pressRight, target, x, y)
	return s.dispatchAuxPress(target, x, y, 2, count, disabledFormControlAt(target) != nil)
}

func (s *Session) RightReleaseAt(x, y float32) bool {
	_, completed := s.dispatchAuxRelease(x, y, 2)
	return completed
}

func (s *Session) MiddlePressAt(x, y float32) bool {
	s.opMu.Lock()
	s.pressFocusChanged = false
	s.opMu.Unlock()
	if s.Doc == nil {
		return false
	}
	target := s.hitElementAt(x, y)
	if target == nil {
		s.auxPress = nil
		return false
	}
	count := nextCountIn(&s.pressMiddle, target, x, y)
	s.dispatchAuxPress(target, x, y, 1, count, disabledFormControlAt(target) != nil)
	return true
}

func (s *Session) MiddleReleaseAt(x, y float32) (auxclickPrevented, completed bool) {
	return s.dispatchAuxRelease(x, y, 1)
}

func (s *Session) dispatchAuxPress(target *dom.Node, x, y float32, button, count int, disabled bool) bool {
	if s.auxPress != nil {
		s.Doc.EndPointerPress()
		s.auxPress = nil
	}
	cx, cy := int32(x), int32(y)
	s.keyboardFocusModality = false
	if s.jsRT != nil {
		s.jsRT.SetKeyboardModality(false)
	}
	bits := auxButtonBits(button)
	s.Doc.BeginPointerPress()
	down := dom.NewTrustedPointerEvent("pointerdown", cx, cy, button)
	if pointer := down.AsPointer(); pointer != nil {
		pointer.Buttons = bits
	}
	dom.DispatchEvent(target, down)
	if !disabled {
		mouseDown := dom.NewTrustedMouseEvent("mousedown", cx, cy, button, bits, count)
		if dom.DispatchEvent(target, mouseDown) {
			if s.FocusControl(x, y) {
				s.opMu.Lock()
				s.pressFocusChanged = true
				s.opMu.Unlock()
			}
		}
		if captured := s.Doc.PromotePointerCapture(); captured != nil {
			dom.DispatchEvent(captured, dom.NewTrustedPointerEvent("gotpointercapture", cx, cy, -1))
		}
	}
	s.auxPress = &auxPressSequence{node: target, button: button, count: count, disabled: disabled}
	if button != 2 {
		return false
	}
	menu := dom.NewTrustedPointerEvent("contextmenu", cx, cy, button)
	if pointer := menu.AsPointer(); pointer != nil {
		pointer.Buttons = bits
	}
	return !dom.DispatchEvent(target, menu)
}

func (s *Session) dispatchAuxRelease(x, y float32, button int) (auxclickPrevented, completed bool) {
	pending := s.auxPress
	if pending == nil || pending.button != button || s.Doc == nil {
		return false, false
	}
	s.auxPress = nil
	cx, cy := int32(x), int32(y)
	upTarget := pending.node
	auxTarget := pending.node
	if captured := s.Doc.CapturedPointerNode(); captured != nil {
		upTarget = captured
		auxTarget = captured
	} else if releaseTarget := s.hitElementAt(x, y); releaseTarget != nil {
		upTarget = releaseTarget
		if ancestor := commonAncestorNode(pending.node, releaseTarget); ancestor != nil {
			auxTarget = ancestor
		}
	}
	dom.DispatchEvent(upTarget, dom.NewTrustedPointerEvent("pointerup", cx, cy, button))
	if !pending.disabled {
		dom.DispatchEvent(upTarget, dom.NewTrustedMouseEvent("mouseup", cx, cy, button, 0, pending.count))
	}
	lost := s.Doc.TakeLostPointerCapture()
	s.Doc.EndPointerPress()
	if lost != nil {
		dom.DispatchEvent(lost, dom.NewTrustedPointerEvent("lostpointercapture", cx, cy, -1))
	}
	aux := dom.NewTrustedPointerEvent("auxclick", cx, cy, button)
	if pointer := aux.AsPointer(); pointer != nil {
		pointer.Detail = pending.count
	}
	return !dom.DispatchEvent(auxTarget, aux), true
}

func (s *Session) toggleDetailsWithoutRuntime(n *dom.Node) {
	wasOpen := n.HasAttribute("open")
	if wasOpen {
		n.RemoveAttribute("open")
	} else {
		n.SetAttribute("open", "")
	}
	oldState, newState := "closed", "open"
	if wasOpen {
		oldState, newState = "open", "closed"
	}
	event := dom.NewTrustedToggleEvent("toggle", false, false, oldState, newState)
	dom.DispatchEvent(n, &event.Event)
	if wasOpen {
		return
	}
	for _, peer := range dom.CloseOtherNamedDetails(n) {
		peerEvent := dom.NewTrustedToggleEvent("toggle", false, false, "open", "closed")
		dom.DispatchEvent(peer, &peerEvent.Event)
	}
}

func (s *Session) runClickDefault(n *dom.Node) {
	typ := strings.ToLower(n.GetAttribute("type"))
	switch n.Data {
	case "input":
		if targetID := n.GetAttribute("popovertarget"); targetID != "" {
			action := strings.ToLower(n.GetAttribute("popovertargetaction"))
			s.handlePopoverTarget(targetID, action)
			return
		}
		switch typ {
		case "checkbox", "radio":
			s.ToggleControl(n)
		case "file":
			if !dom.IsFormControlDisabled(n) {
				s.queueFilePicker(n)
			}
		case "submit":
			if form := FindForm(n); form != nil {
				s.SubmitForm(form, n)
			}
		case "reset":
			if form := FindForm(n); form != nil {
				s.ResetForm(form)
			}
		}
	case "summary":
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Element() && p.Data == "details" {
				if s.jsRT != nil {
					s.jsRT.SetDetailsOpen(p, !p.HasAttribute("open"), nil)
				} else {
					s.toggleDetailsWithoutRuntime(p)
				}
				break
			}
		}
	case "details":
		hasSummary := false
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && child.Data == "summary" {
				hasSummary = true
				break
			}
		}
		if !hasSummary {
			if s.jsRT != nil {
				s.jsRT.SetDetailsOpen(n, !n.HasAttribute("open"), nil)
			} else {
				s.toggleDetailsWithoutRuntime(n)
			}
		}
	case "button":
		if targetID := n.GetAttribute("commandfor"); targetID != "" {
			action := strings.ToLower(strings.TrimSpace(n.GetAttribute("command")))
			if action == "toggle" && s.Doc != nil {
				if target := s.Doc.ElementByID(targetID); target != nil && target.Data == "details" {
					if s.jsRT != nil {
						s.jsRT.SetDetailsOpen(target, !target.HasAttribute("open"), n)
					} else {
						wasOpen := target.HasAttribute("open")
						if wasOpen {
							target.RemoveAttribute("open")
						} else {
							target.SetAttribute("open", "")
						}
						oldState, newState := "closed", "open"
						if wasOpen {
							oldState, newState = "open", "closed"
						}
						event := dom.NewTrustedToggleEvent("toggle", false, false, oldState, newState)
						event.Source = n
						dom.DispatchEvent(target, &event.Event)
					}
					return
				}
			}
			switch action {
			case "show-popover":
				s.handlePopoverTarget(targetID, "show")
				return
			case "hide-popover":
				s.handlePopoverTarget(targetID, "hide")
				return
			case "toggle-popover":
				s.handlePopoverTarget(targetID, "toggle")
				return
			}
		}
		if targetID := n.GetAttribute("popovertarget"); targetID != "" {
			action := strings.ToLower(n.GetAttribute("popovertargetaction"))
			s.handlePopoverTarget(targetID, action)
			return
		}
		btnType := strings.ToLower(n.GetAttribute("type"))
		switch btnType {
		case "submit", "":
			if form := FindForm(n); form != nil {
				s.SubmitForm(form, n)
			}
		case "reset":
			if form := FindForm(n); form != nil {
				s.ResetForm(form)
			}
		}
	}
}

func (s *Session) activatableAt(x, y float32) *dom.Node {
	if s.Arena == nil {
		return nil
	}
	objs := s.Arena.Objects
	for i := len(objs) - 1; i >= 1; i-- {
		obj := &objs[i]
		if obj.Style != nil && obj.Style.PointerEvents == "none" {
			continue
		}
		if !hitBoxContains(obj, x, y) {
			continue
		}
		for cur := &objs[i]; cur != nil; cur = parentObj(objs, cur) {
			if cur.Style != nil && cur.Style.PointerEvents == "none" {
				break
			}
			if IsActivatable(cur.Node) {
				return cur.Node
			}
		}
	}
	return nil
}

type FormSubmission struct {
	Action  string
	Method  string
	Enctype string
	Target  string
	Data    []FormData
	Encoded string
}

func (s *Session) SubmitForm(form, submitter *dom.Node) {
	s.submitForm(form, submitter)
}

func (s *Session) queueDialogClose(node *dom.Node) {
	if node == nil {
		return
	}
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt == nil {
		dom.DispatchEvent(node, dom.NewTrustedEvent("close", false, false))
		return
	}
	rt.QueueTask(func() {
		dom.DispatchEvent(node, dom.NewTrustedEvent("close", false, false))
	})
}

func markFormControlsUserInteracted(form *dom.Node) {
	if form == nil {
		return
	}
	form.Walk(func(n *dom.Node) bool {
		if n.Element() && isConstraintControl(n) && formForControl(n) == form && !isBarredFromConstraintValidation(n) {
			n.UserInteracted = true
			n.MarkStyleDirty()
		}
		return true
	})
}

func (s *Session) submitForm(form, submitter *dom.Node) {
	if form == nil {
		return
	}
	s.opMu.Lock()
	s.clearValidationBubbleLocked()
	var invalid []*dom.Node
	if !form.HasAttribute("novalidate") && !SubmitterNoValidate(submitter) {
		invalid = s.validateForm(form)
		markFormControlsUserInteracted(form)
	}
	if len(invalid) > 0 {
		form.UserInteracted = true
		for _, control := range invalid {
			control.UserInteracted = true
			control.MarkStyleDirty()
		}
	}
	s.opMu.Unlock()
	if len(invalid) > 0 {
		for _, control := range invalid {
			dom.DispatchEvent(control, dom.NewTrustedEvent("invalid", false, false))
		}
		s.setFocusedNodeUnlocked(invalid[0])
		s.opMu.Lock()
		s.validationAnchor = invalid[0]
		s.validationMessage = constraintValidationMessage(invalid[0])
		s.opMu.Unlock()
		return
	}
	ev := dom.NewTrustedSubmitEvent("submit", true, true, submitter)
	if !dom.DispatchEvent(form, &ev.Event) {
		return
	}
	s.opMu.Lock()
	data := s.collectFormData(form, submitter)
	method := FormMethodFor(form, submitter)
	if strings.EqualFold(method, "dialog") {
		for cur := form.Parent; cur != nil; cur = cur.Parent {
			if cur.Element() && cur.Data == "dialog" {
				cur.RemoveAttribute("open")
				cur.IsModal = false
				previous := s.dialogFocusReturnLocked(cur)
				s.opMu.Unlock()
				if previous != nil {
					s.setFocusedNodeUnlocked(previous)
				}
				s.queueDialogClose(cur)
				return
			}
		}
		s.opMu.Unlock()
		return
	}
	rt := s.jsRT
	s.opMu.Unlock()
	if rt != nil && (strings.EqualFold(method, "GET") || strings.EqualFold(method, "POST")) &&
		rt.NavigateFormTargetToFrame(form, submitter) {
		return
	}
	s.opMu.Lock()
	action := FormActionFor(form, submitter)
	declaredEnctype := FormEnctypeFor(form, submitter)
	enctype := "application/x-www-form-urlencoded"
	var encoded string
	switch {
	case strings.EqualFold(method, "GET"):
		encoded = EncodeFormURLEncoded(data)
	case declaredEnctype == "text/plain":
		enctype = "text/plain"
		encoded = EncodeFormPlainText(data)
	case declaredEnctype == "multipart/form-data":
		boundary, body, err := EncodeFormMultipart(data)
		if err == nil {
			enctype = "multipart/form-data; boundary=" + boundary
			encoded = string(body)
		} else {
			encoded = EncodeFormURLEncoded(data)
		}
	default:
		encoded = EncodeFormURLEncoded(data)
	}

	s.submittedForm = &FormSubmission{
		Action:  action,
		Method:  method,
		Enctype: enctype,
		Target:  FormTargetFor(form, submitter),
		Data:    data,
		Encoded: encoded,
	}
	s.opMu.Unlock()
}

func (s *Session) PopSubmittedForm() (*FormSubmission, bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.submittedForm == nil {
		return nil, false
	}
	sub := s.submittedForm
	s.submittedForm = nil
	return sub, true
}

func (s *Session) ResetForm(form *dom.Node) {
	if form == nil {
		return
	}
	ev := dom.NewTrustedEvent("reset", false, true)
	if !dom.DispatchEvent(form, ev) {
		return
	}

	var resetNode func(n *dom.Node)
	resetNode = func(n *dom.Node) {
		if n == nil {
			return
		}
		if n.Element() {
			if n.Data == "input" || n.Data == "textarea" || n.Data == "select" {
				n.UserInteracted = false
				n.ValueChangedByUser = false
				n.MarkStyleDirty()
			}
			switch n.Data {
			case "input":
				typ := strings.ToLower(n.GetAttribute("type"))
				switch typ {
				case "checkbox", "radio":
					n.ResetInputChecked()
					if typ == "radio" && n.InputChecked() {
						reconcileFormRadioGroups(form)
					}
				case "submit", "reset", "button", "image":
				default:
					n.ResetInputControlValue()
					if s.jsRT != nil {
						s.jsRT.RefreshInputPatternMismatch(n)
					}
				}
			case "textarea":
				n.ResetInputControlValue()
			case "select":
				n.SelectNoSelection = false
				for _, option := range dom.SelectOptions(n) {
					option.ResetOptionSelectedness()
				}
				dom.NormalizeSelectSelectedness(n)
			case "output":
				if s.jsRT != nil {
					s.jsRT.ResetOutputElement(n)
				} else {
					value := n.ResetOutputControlValue()
					for child := n.FirstChild; child != nil; {
						next := child.NextSibling
						n.RemoveChild(child)
						child = next
					}
					if value != "" && n.Doc != nil {
						n.AppendChild(n.Doc.NewText(value))
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			resetNode(c)
		}
	}
	resetNode(form)
}

func reconcileFormRadioGroups(form *dom.Node) {
	if form == nil {
		return
	}
	checked := make(map[string]*dom.Node)
	form.Walk(func(node *dom.Node) bool {
		if !node.Element() || node.Data != "input" || !strings.EqualFold(node.GetAttribute("type"), "radio") || !node.InputChecked() {
			return true
		}
		name := node.GetAttribute("name")
		if name == "" {
			return true
		}
		if earlier := checked[name]; earlier != nil {
			earlier.SetInputChecked(false, true)
		}
		checked[name] = node
		return true
	})
}

type Match struct {
	X0, Y0, X1, Y1 float32
}

const maxFindMatches = 1000

type findMark struct {
	key   layout.BoxKey
	rect  Match
	match int
}

func (s *Session) Find(query string) []Match {
	matches, _ := s.find(query, false)
	return matches
}

func (s *Session) FindWithCase(query string, caseSensitive bool) []Match {
	matches, _ := s.find(query, caseSensitive)
	return matches
}

func (s *Session) WindowFind(query string, caseSensitive, preventScroll bool) bool {
	if query == "" {
		return false
	}
	matches, ready := s.find(query, caseSensitive)
	if !ready {
		if s.jsRT != nil {
			return s.jsRT.FindText(query, caseSensitive, preventScroll)
		}
		return false
	}
	if len(matches) == 0 {
		s.SetFindActive(-1)
		return false
	}
	s.SetFindActive(0)
	if !preventScroll && s.jsRT != nil {
		_, vh := s.Viewport()
		y := float64(matches[0].Y0) - float64(vh)/4
		if y < 0 {
			y = 0
		}
		s.jsRT.SetWindowScrollY(y)
	}
	return true
}

func (s *Session) find(query string, caseSensitive bool) ([]Match, bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.findMarks = nil
	s.findActive = 0
	if s.Arena == nil || strings.TrimSpace(query) == "" {
		return nil, s.Arena != nil
	}
	q := query
	if !caseSensitive {
		q = strings.ToLower(query)
	}

	objs := s.Arena.Objects
	var matches []Match
	var marks []findMark
	var run []*layout.Object

	flushRun := func() {
		if len(matches) >= maxFindMatches || len(run) == 0 {
			run = run[:0]
			return
		}
		var words []*layout.Object
		for _, o := range run {
			if strings.TrimSpace(o.TextContent()) != "" {
				words = append(words, o)
			}
		}
		run = run[:0]
		if len(words) == 0 {
			return
		}
		texts := make([]string, len(words))
		off := make([]int, len(words))
		pos := 0
		for i, o := range words {
			texts[i] = o.TextContent()
			if !caseSensitive {
				texts[i] = strings.ToLower(o.TextContent())
			}
			off[i] = pos
			pos += len(texts[i]) + 1
		}
		joined := strings.Join(texts, " ")
		for at := 0; len(matches) < maxFindMatches; {
			idx := strings.Index(joined[at:], q)
			if idx < 0 {
				break
			}
			start := at + idx
			rect, first := matchRect(words, off, start, start+len(q))
			marks = append(marks, findMark{key: words[first].Key, rect: rect, match: len(matches)})
			matches = append(matches, rect)
			at = start + 1
		}
	}

	var walk func(layout.ObjectID)
	walk = func(id layout.ObjectID) {
		if id == 0 || int(id) >= len(objs) {
			return
		}
		obj := &objs[id]
		if obj.Node != nil && obj.Node.Type == dom.NodeText {
			if x0, y0, x1, y1 := obj.BorderRect(); x0 < x1 && y0 < y1 {
				if len(run) > 0 && run[len(run)-1].Parent != obj.Parent {
					flushRun()
				}
				run = append(run, obj)
			}
		}
		for k := obj.FirstKid; k != 0; k = objs[k].NextSibling {
			walk(k)
		}
	}
	walk(1)
	flushRun()
	s.findMarks = marks
	return matches, true
}

func (s *Session) SetFindActive(index int) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if index < 0 || index >= len(s.findMarks) {
		s.findActive = -1
		return
	}
	s.findActive = index
}

func (s *Session) ClearFind() {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.findMarks = nil
	s.findActive = 0
}

func (s *Session) clearValidationBubbleLocked() {
	s.validationAnchor = nil
	s.validationMessage = ""
}

func (s *Session) dismissValidationBubble() {
	s.opMu.Lock()
	s.clearValidationBubbleLocked()
	s.opMu.Unlock()
}

func (s *Session) SelectionBounds() (frame.Rect, bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	words, from, to, ok := s.selCoverage()
	if !ok || len(words) == 0 {
		return frame.Rect{}, false
	}
	if from.word < 0 {
		from.word = 0
	}
	if to.word >= len(words) {
		to.word = len(words) - 1
	}
	if from.word > to.word {
		return frame.Rect{}, false
	}
	first := true
	var x0, y0, x1, y1 float32
	for i := from.word; i <= to.word; i++ {
		cx0, cy0, cx1, cy1 := words[i].ContentRect()
		if first || cx0 < x0 {
			x0 = cx0
		}
		if first || cy0 < y0 {
			y0 = cy0
		}
		if first || cx1 > x1 {
			x1 = cx1
		}
		if first || cy1 > y1 {
			y1 = cy1
		}
		first = false
	}
	if x1 <= x0 || y1 <= y0 {
		return frame.Rect{}, false
	}
	return frame.Rect4(int32(math.Floor(float64(x0))), int32(math.Floor(float64(y0))),
		int32(math.Ceil(float64(x1))), int32(math.Ceil(float64(y1)))), true
}

func (s *Session) ScrollToID(targetID string) float32 {
	if s.Arena == nil || targetID == "" {
		return 0
	}

	objs := s.Arena.Objects
	var walk func(layout.ObjectID)
	foundY := float32(0)

	walk = func(objID layout.ObjectID) {
		if objID == 0 || int(objID) >= len(objs) {
			return
		}
		obj := &objs[objID]

		if obj.Node != nil {
			for _, attr := range obj.Node.Attr {
				if strings.EqualFold(attr.Name, "id") && attr.Value == targetID {
					_, y, _, _ := obj.BorderRect()
					if y > 0 {
						foundY = y
					}
					return
				}
			}
		}

		if foundY == 0 {
			for k := obj.FirstKid; k != 0 && foundY == 0; k = objs[k].NextSibling {
				walk(k)
			}
		}
	}

	walk(1)
	return foundY
}

func matchRect(words []*layout.Object, off []int, start, end int) (Match, int) {
	first, last := 0, len(words)-1
	for i := range words {
		if off[i] <= start {
			first = i
		}
		if off[i] < end {
			last = i
		}
	}
	x0, y0, x1, y1 := words[first].BorderRect()
	if first == last {
		if w := len(words[first].TextContent()); w > 0 {
			sx := x0 + (x1-x0)*float32(start-off[first])/float32(w)
			ex := x0 + (x1-x0)*float32(end-off[first])/float32(w)
			return Match{X0: sx, Y0: y0, X1: ex, Y1: y1}, first
		}
		return Match{X0: x0, Y0: y0, X1: x1, Y1: y1}, first
	}
	lx0, ly0, lx1, ly1 := words[last].BorderRect()
	if w := len(words[first].TextContent()); w > 0 {
		x0 = x0 + (x1-x0)*float32(start-off[first])/float32(w)
	}
	if w := len(words[last].TextContent()); w > 0 {
		x1 = lx0 + (lx1-lx0)*float32(end-off[last])/float32(w)
	} else {
		x1 = lx1
	}
	top, bot := y0, y1
	if ly0 < top {
		top = ly0
	}
	if ly1 > bot {
		bot = ly1
	}
	return Match{x0, top, x1, bot}, first
}

func parentObj(objs []layout.Object, o *layout.Object) *layout.Object {
	if o.Parent == 0 || int(o.Parent) >= len(objs) {
		return nil
	}
	return &objs[o.Parent]
}

func (s *Session) runScripts() {
	if s.jsRT == nil || s.Doc == nil {
		return
	}
	root := s.Doc.HTML
	if root == nil {
		root = &s.Doc.Node
	}
	type scriptItem struct {
		text        string
		ext         string
		name        string
		deferScript bool
		node        *dom.Node
	}
	var items []scriptItem
	extLeft := maxExternalScripts - s.parserExternalCount
	var collect func(n *dom.Node)
	collect = func(n *dom.Node) {
		if n == nil {
			return
		}
		if n.Element() && n.Data == "script" && isClassicScript(n) && !s.parserExecutedScripts[n] &&
			(n.Namespace != dom.NSSVG || n.SVGScriptReady) {
			if src := scriptSrc(n); src != "" {
				if strings.HasPrefix(strings.ToLower(src), "data:") {
					if text, ok := decodeDataScriptURL(src); ok {
						items = append(items, scriptItem{text: text, name: src, deferScript: n.HasAttribute("defer") && !n.HasAttribute("async"), node: n})
					}
				} else if s.scriptFetch != nil && extLeft > 0 {
					if abs, ok := s.resolveScriptURL(s.scriptBase, src); ok {
						extLeft--
						items = append(items, scriptItem{ext: abs, name: abs, deferScript: n.HasAttribute("defer") && !n.HasAttribute("async"), node: n})
					}
				}
			} else if text := n.TextContent(); text != "" {
				items = append(items, scriptItem{text: text, name: "inline", node: n})
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	collect(root)

	deadline := time.Now().Add(ScriptFetchBudget)
	const scriptWorkers = 8
	sem := make(chan struct{}, scriptWorkers)
	var wg sync.WaitGroup
	var fetchMu sync.Mutex
	fetchClosed := false
	fetchedTexts := make([]string, len(items))
	for i, it := range items {
		if it.ext == "" {
			continue
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			break
		}
		timer := time.NewTimer(rem)
		select {
		case sem <- struct{}{}:
			if !timer.Stop() {
				<-timer.C
			}
		case <-timer.C:
			goto fetchDone
		}
		wg.Add(1)
		go func(i int, abs string) {
			defer wg.Done()
			defer func() { <-sem }()
			if data, err := s.scriptFetch(s.scriptBase, abs); err == nil && len(data) > 0 {
				fetchMu.Lock()
				if !fetchClosed {
					fetchedTexts[i] = string(data)
				}
				fetchMu.Unlock()
			}
		}(i, it.ext)
	}
fetchDone:
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	rem := time.Until(deadline)
	if rem < 0 {
		rem = 0
	}
	waitTimer := time.NewTimer(rem)
	select {
	case <-done:
		if !waitTimer.Stop() {
			<-waitTimer.C
		}
	case <-waitTimer.C:
	}
	fetchMu.Lock()
	fetchClosed = true
	for i := range items {
		if fetchedTexts[i] != "" {
			items[i].text = fetchedTexts[i]
		}
	}
	fetchMu.Unlock()

	for _, deferred := range []bool{false, true} {
		for _, it := range items {
			if it.text == "" || it.deferScript != deferred {
				continue
			}
			var err error
			if it.deferScript {
				err = s.jsRT.RunParserDeferScriptForNode(it.text, it.name, it.node)
			} else {
				err = s.jsRT.RunParserScriptForNode(it.text, it.name, it.node)
			}
			if err != nil {
				s.recordScriptError(err)
			}
		}
	}
	s.runModuleScripts(s.jsRT, root, s.scriptBase, extLeft, deadline)
	s.runUserScripts(userscript.RunAtDocumentEnd)
}

func decodeDataScriptURL(raw string) (string, bool) {
	if len(raw) > js.MaxScriptBytes*3+8192 {
		return "", false
	}
	scheme, _, ok := strings.Cut(raw, ":")
	if !ok || !strings.EqualFold(scheme, "data") {
		return "", false
	}
	metadata, payload, ok := strings.Cut(raw[len(scheme)+1:], ",")
	if !ok || len(metadata) > 1024 {
		return "", false
	}
	base64Encoded := strings.HasSuffix(strings.ToLower(metadata), ";base64")
	if base64Encoded {
		metadata = metadata[:len(metadata)-len(";base64")]
	}
	mediaType := "text/plain"
	if metadata != "" {
		parsedType, _, err := mime.ParseMediaType(metadata)
		if err != nil {
			return "", false
		}
		mediaType = strings.ToLower(parsedType)
	}
	switch mediaType {
	case "application/ecmascript", "application/javascript", "application/x-ecmascript", "application/x-javascript",
		"text/ecmascript", "text/javascript", "text/javascript1.0", "text/javascript1.1", "text/javascript1.2", "text/javascript1.3", "text/javascript1.4", "text/javascript1.5", "text/jscript", "text/livescript":
	default:
		return "", false
	}
	decodedPayload, err := lenientPathUnescape(payload)
	if err != nil {
		return "", false
	}
	source := []byte(decodedPayload)
	if base64Encoded {
		source, err = base64.StdEncoding.DecodeString(decodedPayload)
		if err != nil {
			return "", false
		}
	}
	if len(source) > js.MaxScriptBytes {
		return "", false
	}
	return string(source), true
}

func (s *Session) runUserScripts(stage userscript.RunAt) {
	if s.jsRT == nil || len(s.userScripts) == 0 {
		return
	}
	for _, us := range s.userScripts {
		if !us.Enabled {
			continue
		}
		if us.RunAt != stage {
			if !(stage == userscript.RunAtDocumentEnd && us.RunAt == userscript.RunAtDocumentIdle) {
				continue
			}
		}
		if us.Code != "" {
			name := "userscript:" + us.Name
			if err := s.jsRT.Run(us.Code, name); err != nil {
				s.recordScriptError(err)
			}
		}
	}
}

func scriptSrc(n *dom.Node) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Name, "src") {
			return strings.TrimSpace(a.Value)
		}
	}
	if n.Namespace == dom.NSSVG {
		if href := strings.TrimSpace(n.GetAttribute("href")); href != "" {
			return href
		}
		return strings.TrimSpace(n.GetAttribute("xlink:href"))
	}
	return ""
}

func isClassicScript(n *dom.Node) bool {
	for _, a := range n.Attr {
		if !strings.EqualFold(a.Name, "type") {
			continue
		}
		t := strings.ToLower(strings.TrimSpace(a.Value))
		switch t {
		case "", "text/javascript", "application/javascript",
			"application/ecmascript", "application/x-ecmascript",
			"application/x-javascript", "text/ecmascript",
			"text/jscript", "text/livescript":
			return true
		default:
			return false
		}
	}
	return true
}

func (s *Session) Close() {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.spareArena = nil
	for n := s.active; n != nil && n.Element(); n = n.Parent {
		css.SetActive(n, false)
	}
	for n := s.hovered; n != nil && n.Element(); n = n.Parent {
		css.SetHover(n, false)
	}
	if s.focus != nil {
		css.SetFocus(s.focus, false)
		css.SetFocusVisible(s.focus, false)
	}
	s.active = nil
	s.hovered = nil
	s.focus = nil
	s.focusState.Store(nil)
	if s.media != nil {
		s.media.closeAll()
	}
	s.moduleMu.Lock()
	for _, linker := range s.moduleLinkers {
		linker.closeRegistry()
	}
	s.moduleMu.Unlock()
	if s.jsRT != nil {
		_ = s.jsRT.Close()
	}
	s.imgMu.Lock()
	s.queuedScriptImgs = nil
	s.imgMu.Unlock()
	s.closeScriptNavigations()
}

func (s *Session) PumpMedia() []frame.RectF {
	if s.media == nil {
		return nil
	}
	s.opMu.Lock()
	if s.Doc == nil {
		s.opMu.Unlock()
		return nil
	}
	dmg := s.media.pump(&s.Doc.Node, s.Arena)
	var dispatch []mediaDispatch
	if s.jsRT != nil {
		dispatch = s.media.drainEvents()
	}
	rt := s.jsRT
	s.opMu.Unlock()

	for _, d := range dispatch {
		rt.DispatchMediaEvents(d.node, d.events)
	}
	return dmg
}

func (s *Session) JSTitle() string {
	if s.jsRT == nil {
		return ""
	}
	return s.jsRT.Title()
}

func (s *Session) PendingLoadTimerDelay() (time.Duration, bool) {
	if s.jsRT == nil {
		return 0, false
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	return s.jsRT.PendingLoadTimerDelay()
}

func (s *Session) PumpJS(viewportW float32) bool {
	s.startQueuedScriptImages()
	now := time.Now()
	animChanged := s.tickCSSAnimations(now)
	if s.jsRT == nil {
		s.flushTransitionEndEvents()
		if !animChanged {
			return false
		}
		if s.refreshPaintOnlyAnimationStyles(now) {
			return true
		}
		if err := s.Reflow(viewportW); err != nil {
			return false
		}
		return true
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	s.flushTransitionEndEvents()
	canvasBefore := s.jsRT.CanvasVisualStamp()
	s.jsRT.FlushScrollEvents()
	s.jsRT.Tick()
	if s.jsRT.HasPendingRAF() {
		s.jsRT.TickRAF(time.Now())
	}
	s.jsRT.TickIFrameRAF(time.Now())
	s.noteScriptTimeout()
	s.jsRT.FlushIFrameLoads()
	s.fixupDisabledFocus()
	canvasChanged := canvasBefore != s.jsRT.CanvasVisualStamp()
	layoutPending := s.drainScriptImages()
	mutated := s.focusStylePending
	if s.inv != nil {
		mutated = mutated || !s.inv.Empty()
		s.inv.Reset()
	}
	if !mutated && !layoutPending && !animChanged && !s.styleDirty.Load() && !s.layoutDirty.Load() {
		s.fixupHiddenFocus()
		if s.jsRT.ApplyInitialScrollSnaps() {
			return true
		}
		return canvasChanged
	}
	if animChanged && !mutated && !layoutPending && !s.styleDirty.Load() && !s.layoutDirty.Load() {
		if !s.refreshPaintOnlyAnimationStyles(now) {
			if err := s.Reflow(viewportW); err != nil {
				return false
			}
		}
		s.jsRT.ApplyInitialScrollSnaps()
		return true
	}
	if atomic.LoadInt32(&s.deferredActive) > 0 {
		s.focusStylePending = true
		return false
	}
	if s.lastRestyleDuration > 50*time.Millisecond && time.Since(s.lastRestyleStart) < 250*time.Millisecond {
		if s.restyleDeferredAt.IsZero() {
			s.restyleDeferredAt = time.Now()
		}
		if time.Since(s.restyleDeferredAt) < 100*time.Millisecond {
			s.focusStylePending = true
			return canvasChanged
		}
	}
	s.restyleDeferredAt = time.Time{}
	wasFocusPending := s.focusStylePending
	s.focusStylePending = false
	if !wasFocusPending && !animChanged && !layoutPending && !s.styleDirty.Load() && !s.layoutDirty.Load() && (s.Doc == nil || !s.Doc.FullStyleDirty) && s.Arena != nil && s.viewportW == viewportW && !s.hasInFlightStyles() {
		s.fixupHiddenFocus()
		return s.jsRT.ApplyInitialScrollSnaps() || canvasChanged
	}
	restyleStart := time.Now()
	visits := s.workCounts.styleNodeVisits.Load()
	layouts := s.workCounts.layoutBuilds.Load()
	if err := s.RestyleAndReflow(viewportW); err != nil {
		return false
	}
	s.fixupHiddenFocus()
	s.lastRestyleStart = restyleStart
	s.lastRestyleDuration = time.Since(restyleStart)
	if animChanged && s.workCounts.layoutBuilds.Load() == layouts {
		if err := s.Reflow(viewportW); err != nil {
			return false
		}
	}
	if layoutPending && s.workCounts.layoutBuilds.Load() == layouts {
		if err := s.Reflow(viewportW); err != nil {
			return false
		}
	}
	if layoutPending {
		s.clearScriptImgsLayoutPending()
	}
	snapped := s.jsRT.ApplyInitialScrollSnaps()
	return s.workCounts.styleNodeVisits.Load() != visits || s.workCounts.layoutBuilds.Load() != layouts || canvasChanged || animChanged || layoutPending || snapped
}

func (s *Session) RestyleAndReflow(viewportW float32) error {
	if s == nil {
		return nil
	}
	beforeResolves := s.workCounts.styleResolves.Load()
	_ = s.flushCSSOMStyles(false)
	if s.workCounts.styleResolves.Load() != beforeResolves {
		s.clearDetachedFocus()
		return s.Reflow(viewportW)
	}
	s.clearDetachedFocus()
	s.opMu.Lock()
	s.workCounts.styleResolves.Add(1)
	if s.styleResolver == nil {
		s.styleResolver = style.NewResolver(s.sheets)
	}
	if incremental, ok := s.styleResolver.ResolveInteractiveStates(s.Doc, s.styleViewport(), s.customFonts, s.Styles, s.PseudoStyles); ok {
		s.styleDirty.Store(false)
		s.workCounts.styleNodeVisits.Add(uint64(incremental.Visited))
		s.syncTransitions(incremental.PreviousStyles, s.Styles, time.Now())
		layoutChanged := interactiveLayoutChanged(incremental, s.Styles, s.PseudoStyles)
		if !layoutChanged && !s.hasInFlightStyles() && s.Arena.RefreshComputedStylesForNodes(s.Styles, incremental.Nodes) {
			s.Arena.RefreshPlaceholderStyles(s.PseudoStyles)
			s.layoutDirty.Store(false)
			s.opMu.Unlock()
			return nil
		}
		s.opMu.Unlock()
		return s.Reflow(viewportW)
	}
	if s.PseudoStyles == nil {
		s.PseudoStyles = make(map[style.PseudoKey]*style.ComputedStyle)
	}
	if delta, ok := s.styleResolver.ResolveViewportIncrementalDelta(s.Doc, s.styleViewport(), s.customFonts, s.Styles, s.PseudoStyles); ok {
		s.styleDirty.Store(false)
		s.workCounts.styleNodeVisits.Add(uint64(delta.Visited))
		if delta.Visited == 0 && s.Doc.TreeSeq() == s.arenaTreeSeq && !s.hasInFlightStyles() {
			s.layoutDirty.Store(false)
			s.opMu.Unlock()
			return nil
		}
		s.syncTransitions(delta.PreviousStyles, s.Styles, time.Now())
		layoutChanged := interactiveLayoutChanged(delta, s.Styles, s.PseudoStyles)
		if s.Doc.TreeSeq() == s.arenaTreeSeq && !layoutChanged && !s.hasInFlightStyles() && s.Arena.RefreshComputedStylesForNodes(s.Styles, delta.Nodes) {
			s.Arena.RefreshPlaceholderStyles(s.PseudoStyles)
			s.layoutDirty.Store(false)
			s.opMu.Unlock()
			return nil
		}
		s.opMu.Unlock()
		return s.Reflow(viewportW)
	}
	styles := s.styleResolver.ResolveViewport(s.Doc, s.styleViewport(), s.customFonts)
	pseudoStyles := s.styleResolver.ResolvePseudoElements(s.Doc, styles, s.customFonts)
	s.styleDirty.Store(false)
	s.workCounts.styleNodeVisits.Add(uint64(len(styles)))
	s.syncTransitions(s.Styles, styles, time.Now())
	if s.Doc.TreeSeq() == s.arenaTreeSeq && !s.hasInFlightStyles() && sameLayoutStyles(s.Styles, styles) && sameLayoutPseudoStyles(s.PseudoStyles, pseudoStyles) && s.Arena.RefreshComputedStyles(styles) {
		s.Arena.RefreshPlaceholderStyles(pseudoStyles)
		s.Styles = styles
		s.PseudoStyles = pseudoStyles
		s.layoutDirty.Store(false)
		s.opMu.Unlock()
		return nil
	}
	s.Styles = styles
	s.PseudoStyles = pseudoStyles
	s.opMu.Unlock()
	return s.Reflow(viewportW)
}

func (s *Session) HasPseudoClassRule(pseudo string) bool {
	if s == nil || pseudo == "" {
		return false
	}
	needle := ":" + strings.ToLower(strings.TrimSpace(pseudo))
	s.opMu.Lock()
	defer s.opMu.Unlock()
	for _, sheet := range s.sheets {
		if sheet == nil {
			continue
		}
		for _, rule := range sheet.Rules {
			for _, selector := range rule.SelectorStrs {
				if strings.Contains(strings.ToLower(selector), needle) {
					return true
				}
			}
		}
	}
	return false
}

func (s *Session) HasValidityClassRules() bool {
	return s.HasPseudoClassRule("valid") || s.HasPseudoClassRule("invalid") ||
		s.HasPseudoClassRule("user-valid") || s.HasPseudoClassRule("user-invalid")
}

func (s *Session) JSMutationSink() func() {
	return func() {
		atomic.AddUint64(&s.styleDOMSeq, 1)
		if s.inv != nil {
			s.inv.Add(DOMMutation, frame.RectF{}, 0)
		}
	}
}

func (s *Session) JSLiveNodeCount() int {
	if s == nil || s.jsNodeBudget == nil {
		return 0
	}
	return s.jsNodeBudget.liveCount()
}

func (s *Session) SubresourceBytesUsed() int64 {
	if s == nil || s.sub == nil {
		return 0
	}
	s.sub.mu.Lock()
	defer s.sub.mu.Unlock()
	return s.sub.used
}

func (s *Session) HasPendingDOMMutation() bool {
	return s != nil && s.inv != nil && s.inv.domMutationPending
}

func (s *Session) CanDeferControlEditReflow() bool {
	return s.HasPendingDOMMutation() && atomic.LoadInt32(&s.deferredActive) == 0
}

func (s *Session) FocusedInputValueDoesNotAffectLayout() bool {
	if s == nil {
		return false
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.focus == nil || s.focus.DataAtom != dom.AtomInput {
		return false
	}
	switch strings.ToLower(s.focus.GetAttribute("type")) {
	case "", "text", "password", "email", "tel", "url", "search", "number":
		return true
	default:
		return false
	}
}

func (s *Session) FocusedTextareaValueDoesNotAffectLayout() bool {
	if s == nil {
		return false
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.focus == nil || s.focus.DataAtom != dom.AtomTextarea {
		return false
	}
	cs := s.Styles[s.focus.ID]
	if cs == nil || cs.Width < 0 || cs.Height < 0 {
		return false
	}
	if s.HasPendingDOMMutation() {
		return false
	}
	obj := s.objectFor(s.focus)
	if obj == nil {
		return false
	}
	value := s.controlValue(s.focus)
	if strings.ContainsAny(value, "\n\r") {
		return false
	}
	x0, _, x1, _ := obj.ContentRect()
	avail := x1 - x0
	if avail <= 0 {
		return false
	}
	fontSize := int32(cs.FontSize)
	if fontSize <= 0 {
		fontSize = 16
	}
	slot := cs.FontSlot()
	var pen int32
	for _, r := range value {
		advance := fontSize / 2 * 64
		if s.metrics != nil {
			advance = s.metrics.GlyphAdvanceFixed(fontSize, r, slot)
		}
		pen += advance
	}
	return float32((pen+32)>>6) <= avail
}

func (s *Session) ActiveElement() *dom.Node {
	if s == nil {
		return nil
	}
	if n := s.focusState.Load(); n != nil {
		return n
	}
	if s.Doc == nil {
		return nil
	}
	if s.Doc.Body != nil {
		return s.Doc.Body
	}
	return s.Doc.HTML
}

func (s *Session) tickCSSAnimations(now time.Time) bool {
	changed := false
	if s.Animations != nil {
		revision := s.Animations.Revision()
		s.TickAnimations(now)
		changed = s.Animations.Revision() != revision
		if ends := s.Animations.TakeEndEvents(); len(ends) > 0 {
			s.pendingAnimationEnds = append(s.pendingAnimationEnds, ends...)
			changed = true
		}
	}
	if s.tickCSSTransitions(now) {
		changed = true
	}
	return changed
}

func (s *Session) TickAnimations(now time.Time) bool {
	if s.Animations == nil {
		return false
	}
	s.Animations.PinUnpinned(now)
	active := s.Animations.Update(now)
	return active
}

func (s *Session) AnimationsActive() bool {
	if s.Animations != nil && s.Animations.HasActive() {
		return true
	}
	return s.Transitions != nil && s.Transitions.HasActive()
}

func (s *Session) startAnimations() {
	if s.Styles == nil {
		return
	}
	kfMap := make(map[string][]css.KeyframeStop)
	for _, sheet := range s.sheets {
		for _, kf := range sheet.Keyframes {
			kfMap[kf.Name] = kf.Stops
		}
	}
	if len(kfMap) == 0 {
		return
	}
	hasAnimations := false
	for _, cs := range s.Styles {
		al := cs.AnimationList()
		for i := 0; i < al.Count(); i++ {
			name := al.At(i).Name
			if name == "" || strings.EqualFold(name, "none") {
				continue
			}
			if _, ok := kfMap[name]; ok {
				hasAnimations = true
				break
			}
		}
		if hasAnimations {
			break
		}
	}
	if !hasAnimations {
		return
	}
	if s.Animations == nil {
		s.Animations = &AnimationController{}
	}
	now := time.Now()
	for id, cs := range s.Styles {
		al := cs.AnimationList()
		for i := 0; i < al.Count(); i++ {
			a := al.At(i)
			if a.Name == "" || strings.EqualFold(a.Name, "none") {
				continue
			}
			stops, ok := kfMap[a.Name]
			if !ok {
				continue
			}
			s.Animations.Add(
				id,
				a.Name,
				stops,
				a.Duration,
				a.Delay,
				a.Timing,
				a.IterCount,
				a.Direction,
				a.FillMode,
				now,
			)
			if strings.EqualFold(a.PlayState, "paused") {
				s.Animations.SetPlayState(id, a.Name, "paused")
			}
		}
	}
}

func (s *Session) StyleSheetText(url string) (string, bool) {
	return s.cssText.lookup(url)
}

func (s *Session) Stylesheets() []*css.Stylesheet {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	out := make([]*css.Stylesheet, len(s.sheets))
	copy(out, s.sheets)
	return out
}

func (s *Session) DOMStats() (nodeCount int, maxDepth int) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.Doc == nil {
		return 0, 0
	}
	var walk func(n *dom.Node, depth int)
	walk = func(n *dom.Node, depth int) {
		if n == nil {
			return
		}
		nodeCount++
		if depth > maxDepth {
			maxDepth = depth
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, depth+1)
		}
	}
	walk(&s.Doc.Node, 1)
	return nodeCount, maxDepth
}

func (s *Session) EvaluateJS(expr string) (string, error) {
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt == nil {
		return "", errors.New("engine: JS runtime not active")
	}
	res, err := rt.Evaluate(expr)
	if err == nil {
		_ = s.flushCSSOMStyles(true)
	}
	return res, err
}

func (s *Session) ConsoleLogs() []js.ConsoleEntry {
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt == nil {
		return nil
	}
	return rt.ConsoleLogs()
}

func (s *Session) ClearConsoleLogs() {
	s.opMu.Lock()
	rt := s.jsRT
	s.opMu.Unlock()
	if rt != nil {
		rt.ClearConsoleLogs()
	}
}

func (s *Session) DarkMode() bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.darkMode
}

func (s *Session) HighContrast() bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.highContrast
}

func (s *Session) SetDarkMode(enabled bool) {
	s.opMu.Lock()
	s.darkMode = enabled
	s.opMu.Unlock()
}

func (s *Session) SetHighContrast(enabled bool) {
	s.opMu.Lock()
	s.highContrast = enabled
	s.opMu.Unlock()
}

func (s *Session) SetViewportScrollCallback(fn func(x, y float64)) {
	s.scrollCbMu.Lock()
	s.onViewportScroll = fn
	s.scrollCbMu.Unlock()
}

func (s *Session) SetPrintCallback(fn func()) {
	s.printCbMu.Lock()
	s.onPrint = fn
	s.printCbMu.Unlock()
}

func (s *Session) SyncViewportScroll(x, y float64) {
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	if s.jsRT == nil {
		return
	}
	s.jsRT.SyncWindowScroll(x, y)
}

func (s *Session) ViewportScroll() (float64, float64) {
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	s.jsMu.Lock()
	defer s.jsMu.Unlock()
	if s.jsRT == nil {
		return 0, 0
	}
	return s.jsRT.WindowScrollX(), s.jsRT.WindowScrollY()
}

func (s *Session) takeSpareArena() *layout.Arena {
	a := s.spareArena
	s.spareArena = nil
	return a
}

func (s *Session) commitArena(candidate *layout.Arena) {
	if s.Arena != nil && s.Arena != candidate {
		s.spareArena = s.Arena
	}
	s.Arena = candidate
}

func (s *Session) HasViewportDependentPositioning() bool {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.Arena != nil && s.Arena.HasViewportDependentPos
}

func (s *Session) mediaOptions() css.MediaOptions {
	return css.MediaOptions{
		ViewportWidth: s.viewportW,
		DarkMode:      s.darkMode,
		HighContrast:  s.highContrast,
	}
}
