package js

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/media"
	"github.com/vyquocvu/goosie/internal/net"
)

const DefaultTimeout = 10 * time.Second

const MaxScriptBytes = 4 << 20

const MaxDocumentScriptBytes = 32 << 20

const MaxMicrotasksPerCheckpoint = 100000

func (r *Runtime) timeout() time.Duration {
	if r.opts.Timeout > 0 {
		return r.opts.Timeout
	}
	return DefaultTimeout
}

func (r *Runtime) admitScriptSource(n int) bool {
	if n > MaxScriptBytes {
		return false
	}
	for {
		current := r.scriptBytesAdmitted.Load()
		if current+int64(n) > MaxDocumentScriptBytes {
			return false
		}
		if r.scriptBytesAdmitted.CompareAndSwap(current, current+int64(n)) {
			return true
		}
	}
}

func (r *Runtime) callBounded(fn func() (goja.Value, error)) (goja.Value, error) {
	previousScript := r.currentScript
	r.currentScript = nil
	defer func() { r.currentScript = previousScript }()

	var fired atomic.Bool
	if r.scriptExecutionDepth == 0 {
		t := time.AfterFunc(r.timeout(), func() {
			fired.Store(true)
			r.vm.Interrupt(ErrInterrupted)
		})
		defer t.Stop()
	}
	r.scriptExecutionDepth++
	var v goja.Value
	var err error
	func() {
		defer func() { r.scriptExecutionDepth-- }()
		defer func() {
			if rec := recover(); rec != nil {
				if perr, ok := scriptPanicError(rec); ok {
					err = perr
				} else {
					panic(rec)
				}
			}
		}()
		v, err = fn()
	}()
	if err == nil {
		return v, nil
	}
	var ie *goja.InterruptedError
	if errors.As(err, &ie) {
		if fired.Load() {
			r.timedOut.Store(true)
		}
		return v, ErrInterrupted
	}
	return v, err
}

var (
	ErrInterrupted    = errors.New("js: script execution interrupted")
	ErrClosed         = errors.New("js: runtime is closed")
	ErrTooLarge       = errors.New("js: script source exceeds the limit")
	ErrNotImplemented = errors.New("js: runtime not implemented (roadmap gate 6, sub-project 1)")
)

type Options struct {
	ScriptingDisabled bool
	Timeout           time.Duration
	Console           io.Writer
	URL               string
	Referrer          string
	NavigationStart   time.Time
	Title             string
	DOM               *dom.Document

	HistoryURLs   []string
	HistoryStates [][]byte
	HistoryIndex  int

	HTTPClient HTTPFetcher

	Cookies                  CookieStore
	ClipboardProvider        ClipboardProvider
	ClipboardPermissionState func(documentURL, name string) string

	DialogHandler  DialogHandler
	DialogProvider DialogProvider
	PrintProvider  PrintProvider
	FindProvider   FindProvider

	WebSocketDialer WebSocketDialer

	WorkerDialer        WorkerDialer
	WorkerScriptFetcher func(scriptURL string) ([]byte, error)

	CSP *CSPPolicy

	OnMutation               func()
	OnFocusChange            func(*dom.Node, bool)
	OnFocusRestore           func(*dom.Node)
	OnUserInput              func(*dom.Node) bool
	OnNumberInputEdit        func(*dom.Node, bool)
	OnEmailInputEdit         func(*dom.Node, string)
	OnActiveState            func(*dom.Node, bool)
	OnTabNavigation          func(backwards bool)
	OnTabNavigationFrom      func(from *dom.Node, backwards bool)
	OnTestDriverKeyDefault   func(key string, shift, ctrl, alt, meta bool)
	OnTestDriverKeyDefaultAt func(target *dom.Node, key string, shift, ctrl, alt, meta bool)
	ActiveElement            func() *dom.Node
	OnEscapeKey              func() bool
	OnTestDriverPointer      func(action string, x, y float32, button int) bool
	OnPseudoTargetAt         func(x, y float32) (*dom.Node, string)
	OnTestDriverWheel        func(x, y float32, deltaX, deltaY float64)
	OnTestDriverTouch        func(id, phase string, x, y float32)
	OnViewportScroll         func(x, y float64)

	Storage *OriginStorageRegistry

	BroadcastHub *BroadcastHub

	SessionID string

	WindowHandle      WindowHandle
	WindowName        string
	WindowOrigin      string
	WindowOpaqueID    string
	OpenerHandle      WindowHandle
	OpenerName        string
	WindowMessageSink WindowMessageSink
	WindowClosed      WindowClosed
	WindowControlSink WindowControlSink
	WindowNameSink    WindowNameSink

	DarkMode bool

	HighContrast bool

	ReducedMotion bool

	ImageLoader ImageLoader

	ImagePixelSink func(node *dom.Node, rawSrc string, pixels any)

	FontFaceLoader func(family, source string, data []byte, descriptors map[string]string) error

	StreamFetcher StreamFetcher
}

type Kind uint8

const (
	KindUndefined Kind = iota
	KindNull
	KindBool
	KindNumber
	KindString
	KindObject
	KindFunction
)

type Value struct {
	Kind Kind
	Num  float64
	Str  string
	Bool bool
}

type Error struct {
	SourceURL string
	Line      int
	Message   string
}

func (e *Error) Error() string {
	return e.SourceURL + ":" + strconv.Itoa(e.Line) + ": " + e.Message
}

type timer struct {
	id         int
	callback   goja.Value
	interval   time.Duration
	nextFire   time.Time
	repeat     bool
	fromDefer  bool
	beforeLoad bool
	nesting    int
}

const (
	maxTimerNestingLevel  = 5
	nestedTimerMinDelayMS = 4
)

type Runtime struct {
	vm                       *goja.Runtime
	opts                     Options
	title                    string
	referrer                 string
	performanceOrigin        time.Time
	closed                   bool
	workerClosed             bool
	workerParent             *Runtime
	crossOriginIsolated      bool
	userInput                bool
	userInputType            string
	transientUserActivation  bool
	hasBeenActive            bool
	transientActivationUntil time.Time
	testUserActivationHook   bool
	testKeyboardModality     func(bool)
	cssomDeclaration         func(prop, value string) bool
	cssomDeclarationValue    func(prop, value string) (string, bool)
	specifiedFontVariation   func(node *dom.Node) string
	keyboardModality         atomic.Bool
	documentDomains          map[*dom.Document]string
	mu                       sync.Mutex
	timers                   map[int]*timer
	nextTimerID              int
	inDeferScript            bool
	timerNesting             int
	scriptExecutionDepth     int
	currentScript            *dom.Node
	timedOut                 atomic.Bool
	scriptBytesAdmitted      atomic.Int64
	consoleOut               io.Writer

	broadcastStateMu sync.Mutex
	broadcastState   *broadcastState

	microtasks []func() error

	fontsMu            sync.Mutex
	fontsReady         *promiseObj
	fontsFaceSet       *goja.Object
	fontsReadyResolved bool
	fontFaceStates     map[*goja.Object]*fontFaceState
	fontFamilyLoader   func(families []string) int
	loadedFontFamilies func() []string
	pendingFontCount   func() int
	canvasCustomFont   canvasCustomFontFaceFunc

	perfEntries   []perfEntry
	perfObservers []*perfObserver
	perfMu        sync.Mutex
	pendingPerf   []perfEntry

	eventSourceMu sync.Mutex
	eventSources  []*eventSource

	consoleMu   sync.Mutex
	consoleLogs []ConsoleEntry

	domDoc                             *dom.Document
	history                            *historyObj
	selection                          *jsSelection
	textControlSelections              map[*dom.Node]textControlSelection
	documentSelections                 map[*dom.Document]*jsSelection
	selectionWrappers                  map[*jsSelection]*goja.Object
	nodeRegistry                       map[int]*dom.Node
	genericEventTargets                map[*goja.Object][]*genericEventListener
	currentEventStack                  []goja.Value
	resizeSt                           *resizeState
	intersectionSt                     *intersectionState
	legacyWindowEvent                  goja.Value
	popoverToggleTasks                 map[*dom.Node][]*popoverToggleTask
	detailsToggleTasks                 map[*dom.Node]*detailsToggleTask
	detailsInitialToggleDocs           map[*dom.Document]bool
	detailsInitialToggleNodes          map[*dom.Node]bool
	dialogFocusReturn                  map[*dom.Node]*dom.Node
	popoverTransitions                 map[*dom.Node]bool
	popoverFocusTransitions            map[*dom.Node]bool
	popoverInvokers                    map[*dom.Node]*dom.Node
	popoverTransitionSources           map[*dom.Node]*dom.Node
	popoverBeforeToggleDepth           int
	testDriverPointerDown              map[string]*dom.Node
	pseudoElements                     map[string]goja.Value
	showingPopovers                    map[*dom.Node]bool
	popoverReentrantClose              map[*dom.Node]bool
	attributeValues                    map[*goja.Object]*jsAttribute
	nextNID                            int
	documentPositionOrder              map[*dom.Node]uint64
	nextDocumentPositionOrder          uint64
	parserWriteBuffer                  strings.Builder
	parserWriteDepth                   int
	nodeProto                          *goja.Object
	eventTargetProto                   *goja.Object
	elementProto                       *goja.Object
	svgElementProto                    *goja.Object
	htmlElementProto                   *goja.Object
	unknownElementProto                *goja.Object
	htmlCollectionProto                *goja.Object
	htmlOptionsCollectionProto         *goja.Object
	htmlFormControlsCollectionProto    *goja.Object
	radioNodeListProto                 *goja.Object
	documentProto                      *goja.Object
	xmlDocumentProto                   *goja.Object
	documentTypeProto                  *goja.Object
	documentFragmentProto              *goja.Object
	shadowRootProto                    *goja.Object
	cssStyleSheetProto                 *goja.Object
	cssRuleProto                       *goja.Object
	cssStyleRuleProto                  *goja.Object
	cssImportRuleProto                 *goja.Object
	cssGroupingRuleProto               *goja.Object
	cssMediaRuleProto                  *goja.Object
	cssMediaInnerRules                 map[*goja.Object][]*goja.Object
	cssMediaInnerLists                 map[*goja.Object]goja.Value
	cssMediaRuleLists                  map[*goja.Object]goja.Value
	cssFontFeatureValuesRuleProto      *goja.Object
	cssFontPaletteValuesRuleProto      *goja.Object
	cssFontFaceRuleProto               *goja.Object
	cssFontFaceDescriptorsProto        *goja.Object
	cssFontFeatureValuesMapProto       *goja.Object
	fontFeatureValueMapStates          map[*goja.Object]map[string][]int
	windowProto                        *goja.Object
	fontFeatureValueMaps               map[*goja.Object]map[string]*goja.Object
	cssStyleDeclarationProto           *goja.Object
	ruleStyleDeclarations              map[*goja.Object]*ruleStyleDeclaration
	fileListProto                      *goja.Object
	characterDataProto                 *goja.Object
	textProto                          *goja.Object
	commentProto                       *goja.Object
	processingInstructionProto         *goja.Object
	attrProto                          *goja.Object
	tagProtos                          map[string]*goja.Object
	ifaceCtors                         map[string]*goja.Object
	namedFnFactories                   map[string]*goja.Object
	lazyHTMLInterfaces                 map[string]bool
	tokenListObjects                   map[domTokenListKey]*goja.Object
	domTokenListProto                  *goja.Object
	domTokenListStates                 map[*goja.Object]*domTokenList
	attributesObjects                  map[*dom.Node]*goja.Object
	attributesNodes                    map[*goja.Object]*dom.Node
	namedNodeMapProto                  *goja.Object
	childNodeLists                     map[*dom.Node]goja.Value
	liveCollections                    map[*goja.Object]*liveCollectionFns
	attributeNodes                     map[*dom.Node]map[string]*goja.Object
	ariaElementReferences              map[*dom.Node]map[string]goja.Value
	ariaElementListReferences          map[*dom.Node]map[string]goja.Value
	formElementCollections             map[*dom.Node]*goja.Object
	documentFormCollections            map[*dom.Node]*goja.Object
	documentNamedCollections           map[string]map[*dom.Node]*goja.Object
	fieldsetElements                   map[*dom.Node]*goja.Object
	selectOptionsCollections           map[*dom.Node]*goja.Object
	selectSelectedCollections          map[*dom.Node]*goja.Object
	formSubmissionInProgress           map[*dom.Node]bool
	constructingFormEntryList          map[*dom.Node]bool
	formResetInProgress                map[*dom.Node]bool
	formValidationInProgress           map[*dom.Node]bool
	radioGroupsDirty                   bool
	formControlValidities              map[*dom.Node]*goja.Object
	validityControlNodes               map[*goja.Object]*dom.Node
	validityProto                      *goja.Object
	imageDataProto                     *goja.Object
	imageDataObjects                   map[*goja.Object]struct{}
	imageBitmapProto                   *goja.Object
	imageBitmapObjects                 map[*goja.Object]*imageBitmapData
	indexedDBDateGetTime               goja.Callable
	offscreenCanvasProto               *goja.Object
	offscreenCanvases                  map[*goja.Object]*offscreenCanvasData
	responseProto                      *goja.Object
	blobProto                          *goja.Object
	fileProto                          *goja.Object
	fileValues                         map[*goja.Object]*browserFile
	objectURLMu                        sync.Mutex
	objectURLs                         map[string][]byte
	objectURLBytes                     int64
	formDataValues                     map[*goja.Object]*formDataList
	activeEventObjects                 map[*dom.Event]goja.Value
	activeSubmitter                    *dom.Node
	activationFormFrames               []*dom.Node
	fileReaderStates                   map[*goja.Object]*fileReaderState
	fileListValues                     map[*goja.Object][]*goja.Object
	wasmMemories                       map[*goja.Object]*wasmMemoryState
	inputFiles                         map[*dom.Node][]*goja.Object
	inputFileLists                     map[*dom.Node]*goja.Object
	dataTransferFiles                  map[*goja.Object][]*goja.Object
	dataTransferFilesByStore           map[*dom.DataTransferStore][]*goja.Object
	dataTransferFileIDs                map[*goja.Object][]uint64
	dataTransferFileIDsByStore         map[*dom.DataTransferStore][]uint64
	dataTransferFileLists              map[*goja.Object]*goja.Object
	dataTransferFileModes              map[*goja.Object]dom.DataTransferMode
	dataTransferItems                  map[*goja.Object]map[string]*goja.Object
	dataTransferItemOrder              map[*dom.DataTransferStore][]dataTransferItemRef
	dataTransferItemIndexCount         map[*goja.Object]int
	dataTransferItemProto              *goja.Object
	dataTransferItemListProto          *goja.Object
	dataTransferItemLists              map[*goja.Object]dataTransferItemListBinding
	dataTransferTypesCache             map[*goja.Object]dataTransferTypesCacheEntry
	nextDataTransferItemID             uint64
	imageStates                        map[*dom.Node]*imageLoadState
	iframeDocuments                    map[*dom.Node]*dom.Document
	iframeFormerDocuments              map[*dom.Document]*dom.Node
	iframeLocations                    map[*dom.Node]string
	iframeHistoryEntries               map[*dom.Node][]string
	iframeHistoryIndex                 map[*dom.Node]int
	iframeHistoryDocs                  map[*dom.Node]map[int]*dom.Document
	iframeOpenedContexts               map[*dom.Node]bool
	iframeContextOpeners               map[*dom.Node]goja.Value
	iframeContextNames                 map[*dom.Node]string
	iframeNavigators                   map[*dom.Node]*goja.Object
	iframeCrossOriginLocations         map[*dom.Node]*goja.Object
	iframeUserActivations              map[*dom.Node]*goja.Object
	iframeClosedContexts               map[*dom.Node]bool
	detachedDocumentURLs               map[*dom.Document]*url.URL
	iframeLoadedSources                map[*dom.Node]string
	iframeWindows                      map[*dom.Node]*goja.Object
	iframeWindowTargets                map[*dom.Node]*goja.Object
	iframeInterfaceConstructors        map[*dom.Node]map[string]*goja.Object
	iframeWindowWrites                 map[*dom.Node]map[string]goja.Value
	iframeChildObjects                 map[*goja.Object]*goja.Object
	iframeImportedChildNodes           map[*goja.Object]*dom.Node
	iframeImportedFunctionRealms       map[*goja.Object]*Runtime
	iframeSiblingFunctions             map[*goja.Object]goja.Value
	iframeImportedObjectRealms         map[*goja.Object]*Runtime
	iframeAccessorFunctions            map[*goja.Object]*Runtime
	iframeImportedFunctionAliases      map[*goja.Object]*goja.Object
	htmlConstructorNewTargetPrototypes map[*goja.Object]goja.Value
	htmlConstructorNewTargetCache      map[htmlConstructorTargetKey]*goja.Object
	htmlConstructorNewTargetDepth      map[*goja.Object]int
	iframeRegistries                   map[*dom.Node]*CustomElementRegistry
	iframeLoader                       func(base, src string) (*dom.Document, error)
	iframeFormSubmitter                func(base, target, contentType string, body []byte) (*dom.Document, error)
	iframeFormRequests                 map[*dom.Node]iframeFormRequest
	plannedIFrameGETURLs               map[*dom.Node]string
	iframeNavigationIDs                map[*dom.Node]uint64
	formNavigationFrames               map[*dom.Node]*dom.Node
	iframeScriptFetcher                func(base, src string) ([]byte, error)
	dynamicScriptFetcher               func(base, src string) ([]byte, error)
	pendingDynamicScripts              []*dom.Node
	dynamicScriptQueued                map[*dom.Node]bool
	dynamicScriptStarted               map[*dom.Node]bool
	dynamicScriptErrors                []string
	dynamicScriptLimit                 int
	dynamicScriptCount                 int
	pendingDynamicLinks                []*dom.Node
	dynamicLinkQueued                  map[*dom.Node]bool
	dynamicLinkStarted                 map[*dom.Node]string
	dynamicLinkCSS                     map[*dom.Node]string
	iframeModuleRunner                 func(runtime *Runtime, doc *dom.Document, documentURL string)
	dynamicImportHandler               DynamicImportHandler
	pendingDynamicImports              []pendingDynamicImport
	asyncModuleHandler                 AsyncModuleCompletionHandler
	pendingAsyncModules                []pendingAsyncModule
	asyncModuleStarts                  map[string]time.Time
	iframeChildRuntimes                map[*dom.Node]*Runtime
	framelessDocumentRealms            map[*dom.Document]*Runtime
	domImplDocuments                   map[*goja.Object]*dom.Document
	iframeConnectedContexts            map[*dom.Node]bool
	frameConnectedContexts             map[*dom.Node]bool
	mediaNetworkStates                 map[*dom.Node]int64
	iframeGlobalBaseline               map[*dom.Node]map[string]goja.Value
	iframeGlobalDirty                  map[*dom.Node]bool
	iframeParent                       *Runtime
	iframeParentFrame                  *dom.Node
	iframeParentWindow                 goja.Value
	iframeEventContext                 goja.Value
	iframeEventListenerInvocationDepth int
	incumbentRealm                     *Runtime
	callerRealm                        *Runtime
	preserveWindowErrorEvent           bool
	reportingWindowError               bool
	iframeParentObjects                map[*goja.Object]goja.Value
	iframeImportedParentValues         map[*goja.Object]*goja.Object
	importingChildValues               map[*goja.Object]bool
	liveRanges                         map[*jsRange]struct{}
	iframePendingEvents                map[*dom.Node][]iframePendingListener
	iframePendingOnMsg                 map[*dom.Node]goja.Value
	pendingIFrames                     []*dom.Node
	documentWrites                     map[*dom.Document]*documentWriteState
	onHandlers                         map[*dom.Node]map[string]*jsEventHandler
	slotRoots                          []*dom.ShadowRoot
	slotRootSet                        map[*dom.ShadowRoot]bool
	slotSnapshots                      map[*dom.Node]*slotChangeSnapshot
	slotOrder                          []*dom.Node
	slotSignals                        []*dom.Node
	slotSignalSet                      map[*dom.Node]bool
	slotSignalQueued                   bool
	slotScannedRoots                   int
	slotDirtyRoots                     map[*dom.ShadowRoot]bool
	slotFullRescanPending              bool
	slotLastFullScanMutations          int64
	wrapCache                          map[*dom.Node]int
	styleObjects                       map[*dom.Node]*goja.Object
	cssStyleSheetObjects               map[*dom.Node]*goja.Object
	styleSheetLists                    map[*dom.Document]goja.Value
	cssomStatePtr                      *cssomRuntimeState
	cssRuleLists                       map[*dom.Node]*cachedCSSRules
	cssMediaLists                      map[*dom.Node]goja.Value
	sheetDisabled                      map[*dom.Node]bool
	cssRuleListObjects                 map[*dom.Node]cachedCSSRuleList
	cssomCollectionProtos              map[string]*goja.Object
	cssomCollections                   map[*goja.Object]string
	cssSheetOwners                     map[*goja.Object]*dom.Node
	cssMediaListStates                 map[*goja.Object]*mediaListState
	cssRuleWrappers                    map[*goja.Object]cssRuleInfo
	ruleStyleObjects                   map[*goja.Object]*goja.Object
	selectorPlans                      map[string]*selectorPlan
	xpathEvaluatorProto                *goja.Object
	xpathExpressionProto               *goja.Object
	xpathResultProto                   *goja.Object
	xpathExpressions                   map[*goja.Object]*xpathCompiled
	xpathResults                       map[*goja.Object]*xpathResultState

	canvasContexts map[int]*canvasContext2D

	mediaProvider MediaProvider
	mediaCtrls    map[*dom.Node]media.Controller
	pendingPlays  map[uint64]*promiseObj

	customElementRegistry                      *CustomElementRegistry
	customHTMLElementConstruction              int
	customConstructionNodes                    []*dom.Node
	dynamicMarkupInsertionCounters             map[*dom.Document]int
	customConstructionAlready                  []bool
	customConstructionSynchronous              []bool
	customConstructionCrossRealmException      []bool
	customConstructionCrossRealmErrors         []error
	customConstructionCrossRealmErrorRuntimes  []*Runtime
	customConstructionAllowAdditional          []bool
	customElementInstances                     map[*dom.Node]*customElementDefinition
	customElementDisabledStates                map[*dom.Node]bool
	customElementFormOwners                    map[*dom.Node]*dom.Node
	customElementConnected                     map[*dom.Node]bool
	customElementReactionBatch                 *customElementReactionBatch
	customElementShadowRootsDuringConstruction map[*dom.Node]goja.Value
	adoptedStyleSheets                         map[*dom.ShadowRoot][]goja.Value
	customElementCandidates                    map[*dom.Node]string
	customElementFailures                      map[*dom.Node]bool
	customElementRegistryObjects               map[*goja.Object]*CustomElementRegistry
	customElementNodeRegistries                map[*dom.Node]*CustomElementRegistry
	customElementNullRegistryLocks             map[*dom.Node]bool
	customElementInitialRegistryDocs           map[*dom.Document]struct{}
	customElementDocumentRegistries            map[*dom.Document]*CustomElementRegistry
	customElementShadowRegistries              map[*dom.ShadowRoot]*CustomElementRegistry
	customElementConstructionRegistry          *CustomElementRegistry
	execCommandTypingStyles                    map[*dom.Document]map[string]execCommandTypingStyle
	elementInternals                           map[*dom.Node]*elementInternalsState
	elementInternalsByObject                   map[*goja.Object]*elementInternalsState
	submitBehaviors                            map[*goja.Object]*submitBehaviorState
	promiseProto                               *goja.Object

	nodeWrappers         map[int]*goja.Object
	nodeIterators        []*nodeIterator
	nodeRemovalObservers map[*dom.Document]func()

	shadowRoots           map[int]*goja.Object
	windowNamedProperties map[string]bool
	frameNodesCache       []*dom.Node
	frameNodesCacheDoc    *dom.Document
	frameNodesCacheSeq    uint64

	dtWrappers map[*dom.DataTransfer]*goja.Object
	dtProto    *goja.Object

	clipboardProvider    ClipboardProvider
	hasPlatformClipboard bool
	clipboardItems       map[*goja.Object]*clipboardItemData

	dialogProvider DialogHandler
	findProvider   FindProvider
	printProvider  PrintProvider

	mutBudget MutationBudget
	subBudget SubresourceBudget

	computedStyle              ComputedStyleFunc
	computedStyleMap           ComputedStyleFunc
	staticComputedStyle        ComputedStyleFunc
	computedStyleOnly          ComputedStyleFunc
	scrollSnapType             ScrollSnapTypeFunc
	baseURLCache               *url.URL
	baseURLCacheDoc            *dom.Document
	baseURLCacheKey            string
	baseURLCacheMut            uint64
	baseURLCacheOK             bool
	computedStyleAuthoritative ComputedStyleAuthoritativeFunc
	pseudoStyle                PseudoStyleFunc
	linkedCSS                  LinkedCSSFunc

	layoutGeometry       LayoutGeometryProvider
	cachedLayoutGeometry LayoutGeometryProvider
	offsetParent         OffsetParentProvider

	scrollMu           sync.Mutex
	scrollPositions    map[scrollKey]float64
	windowScrollX      float64
	windowScrollY      float64
	scrollQueued       map[*dom.Node]bool
	scrollQueue        []*dom.Node
	scrollTurns        map[*dom.Node]*scrollTurn
	scrollTurnOrder    []*dom.Node
	scrollAnims        map[*dom.Node]*scrollAnimation
	touchHolds         int
	touchFlings        map[*dom.Node]*touchFling
	snapStates         map[*dom.Node]*snapTargetState
	snapInitialDoc     *dom.Document
	snapInitialPending []*dom.Node
	snapInitialSwept   bool

	dprMu            sync.Mutex
	devicePixelRatio float64

	viewportMu          sync.Mutex
	viewportX           float32
	viewportY           float32
	viewportWidth       float32
	viewportHeight      float32
	canHover            bool
	finePointer         bool
	mediaQueries        map[*mediaQueryList]struct{}
	mediaQueryQueue     []*mediaQueryList
	mediaQueryQueued    map[*mediaQueryList]bool
	mediaQueryNotify    bool
	mediaQueryListeners int

	visualViewportMu     sync.Mutex
	visualViewport       *visualViewportState
	visualViewportObj    *goja.Object
	visualViewportScroll bool

	winMu                 sync.Mutex
	winListeners          []*windowListener
	ready                 string
	domContentLoadedFired bool
	loadFired             bool
	mutations             int64
	locRaw                string
	locURL                *url.URL
	locObj                *goja.Object
	navigationSink        func(NavigationRequest)
	collectionProto       *goja.Object
	collectionLengthKey   *goja.Symbol

	windowHandle         WindowHandle
	windowName           string
	windowOriginOverride string
	windowOpaqueID       string
	openerHandle         WindowHandle
	openerName           string
	windowMessageSink    WindowMessageSink
	windowClosed         WindowClosed
	windowControlSink    WindowControlSink
	windowNameSink       WindowNameSink
	openWindowCount      int
	hostWindowProxies    map[WindowHandle]*goja.Object

	filePickerMu      sync.Mutex
	filePickerRequest *dom.Node
}

type dataTransferItemRef struct {
	kind      string
	typeValue string
	id        uint64
	file      *goja.Object
}

type dataTransferItemListBinding struct {
	dt       *dom.DataTransfer
	transfer *goja.Object
}

type dataTransferTypesCacheEntry struct {
	signature string
	value     *goja.Object
}

const maxDataTransferWrappers = 256

func New(opts Options) (*Runtime, error) {
	if opts.Timeout < 0 {
		return nil, fmt.Errorf("js: negative timeout %v rejected", opts.Timeout)
	}
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}

	consoleWriter := opts.Console
	if consoleWriter == nil {
		consoleWriter = io.Discard
	}

	r := &Runtime{
		opts:                       opts,
		title:                      opts.Title,
		referrer:                   opts.Referrer,
		vm:                         goja.New(),
		timers:                     make(map[int]*timer),
		fileValues:                 make(map[*goja.Object]*browserFile),
		imageDataObjects:           make(map[*goja.Object]struct{}),
		imageBitmapObjects:         make(map[*goja.Object]*imageBitmapData),
		offscreenCanvases:          make(map[*goja.Object]*offscreenCanvasData),
		objectURLs:                 make(map[string][]byte),
		formDataValues:             make(map[*goja.Object]*formDataList),
		fileReaderStates:           make(map[*goja.Object]*fileReaderState),
		fileListValues:             make(map[*goja.Object][]*goja.Object),
		inputFiles:                 make(map[*dom.Node][]*goja.Object),
		inputFileLists:             make(map[*dom.Node]*goja.Object),
		dataTransferFiles:          make(map[*goja.Object][]*goja.Object),
		dataTransferFilesByStore:   make(map[*dom.DataTransferStore][]*goja.Object),
		dataTransferFileIDs:        make(map[*goja.Object][]uint64),
		dataTransferFileIDsByStore: make(map[*dom.DataTransferStore][]uint64),
		dataTransferFileLists:      make(map[*goja.Object]*goja.Object),
		dataTransferFileModes:      make(map[*goja.Object]dom.DataTransferMode),
		dataTransferItems:          make(map[*goja.Object]map[string]*goja.Object),
		dataTransferItemOrder:      make(map[*dom.DataTransferStore][]dataTransferItemRef),
		dataTransferItemIndexCount: make(map[*goja.Object]int),
		dataTransferItemLists:      make(map[*goja.Object]dataTransferItemListBinding),
		dataTransferTypesCache:     make(map[*goja.Object]dataTransferTypesCacheEntry),
		devicePixelRatio:           1.0,
		canHover:                   true,
		finePointer:                true,
		windowHandle:               opts.WindowHandle,
		windowName:                 opts.WindowName,
		windowOriginOverride:       opts.WindowOrigin,
		windowOpaqueID:             opts.WindowOpaqueID,
		openerHandle:               opts.OpenerHandle,
		openerName:                 opts.OpenerName,
		windowMessageSink:          opts.WindowMessageSink,
		windowClosed:               opts.WindowClosed,
		windowControlSink:          opts.WindowControlSink,
		windowNameSink:             opts.WindowNameSink,
		mediaQueries:               make(map[*mediaQueryList]struct{}),
		mediaQueryQueued:           make(map[*mediaQueryList]bool),
	}

	r.keyboardModality.Store(true)
	r.dialogProvider = opts.DialogHandler
	if r.dialogProvider == nil {
		r.dialogProvider = opts.DialogProvider
	}
	r.findProvider = opts.FindProvider
	r.printProvider = opts.PrintProvider
	r.setupConsole(consoleWriter)
	r.setupDocument()
	r.setupWindow()
	r.setupDOMException()
	r.setupDOM()
	r.setupXPath()
	r.installInputEventConstructors()
	r.installTouchEvents()
	r.queueInitialDetailsToggleEvents()
	r.refreshDocumentPatternMismatches()
	r.setupDocumentWrite()
	if opts.HTTPClient != nil {
		r.setupFetch(opts.HTTPClient)
	}
	r.setupXHR(opts.HTTPClient)
	r.setupTimers()
	r.setupPromise()
	r.setupDynamicImport()
	r.setupAsyncModule()
	r.setupCookies()
	r.setupFonts()
	r.setupIndexedDB()
	r.setupIntersectionObserver()
	r.setupRAF()
	r.setupIdleCallback()
	r.setupExtras()
	r.setupIteratorHelpers()
	r.setupEventSource()
	r.setupAnimations()
	r.setupStorage()
	r.setupURLAPI()
	r.setupTextEncoding()
	r.setupIntl()
	r.setupQueueMicrotask()
	r.setupReportError()
	r.setupFloat16Array()
	r.setupFileAPI()
	r.setupResponse()
	r.setupFormData()
	r.setupAbortController()
	r.setupWeakRef()
	r.setupDateLegacyAliases()
	r.setupCrypto()
	r.setupPerformance()
	r.setupHistory()
	if opts.WebSocketDialer != nil {
		r.setupWebSocket(opts.WebSocketDialer)
	}
	r.setupMutationObserver()
	r.setupResizeObserver()
	r.setupCanvas()
	r.setupImageBitmap()
	r.setupOffscreenCanvas()
	r.setupCustomElements()
	r.setupWorker(opts.WorkerDialer)
	r.setupWebAssemblyMemory()
	r.setupServiceWorker()
	r.setupClipboard()
	r.setupBroadcastChannel()
	r.setupMessageChannel()
	r.setupStructuredClone()
	r.setupCSS()
	r.setupDragDrop()
	r.setupMicrodata()
	r.setupRange()
	r.setupSelection()
	r.setupDOMParser()
	r.setupXMLSerializer()
	r.setupUnsupportedAPIs()
	r.linkWindowPrototype()
	_ = timeout

	return r, nil
}

const maxConsoleEntries = 200

type ConsoleEntry struct {
	Level     string
	Message   string
	Timestamp time.Time
}

func (r *Runtime) recordConsole(level, msg string) {
	r.consoleMu.Lock()
	defer r.consoleMu.Unlock()
	if len(r.consoleLogs) >= maxConsoleEntries {
		copy(r.consoleLogs, r.consoleLogs[1:])
		r.consoleLogs[len(r.consoleLogs)-1] = ConsoleEntry{Level: level, Message: msg, Timestamp: time.Now()}
		return
	}
	r.consoleLogs = append(r.consoleLogs, ConsoleEntry{Level: level, Message: msg, Timestamp: time.Now()})
}

func (r *Runtime) ConsoleLogs() []ConsoleEntry {
	r.consoleMu.Lock()
	defer r.consoleMu.Unlock()
	out := make([]ConsoleEntry, len(r.consoleLogs))
	copy(out, r.consoleLogs)
	return out
}

func (r *Runtime) ClearConsoleLogs() {
	r.consoleMu.Lock()
	defer r.consoleMu.Unlock()
	r.consoleLogs = nil
}

func (r *Runtime) setupConsole(w io.Writer) {
	r.consoleOut = w
	_ = r.vm.Set("console", r.newConsole())
}

func (r *Runtime) newConsole() *goja.Object {
	w := r.consoleOut
	if w == nil {
		w = io.Discard
	}
	console := r.vm.NewObject()
	makeLogFn := func(level string) func(...goja.Value) {
		return func(args ...goja.Value) {
			parts := make([]string, len(args))
			for i, arg := range args {
				parts[i] = formatConsoleArg(arg)
			}
			msg := strings.Join(parts, " ")
			r.recordConsole(level, msg)
			fmt.Fprintln(w, msg)
		}
	}
	_ = console.Set("log", makeLogFn("log"))
	_ = console.Set("warn", makeLogFn("warn"))
	_ = console.Set("error", makeLogFn("error"))
	_ = console.Set("info", makeLogFn("info"))
	_ = console.Set("debug", makeLogFn("debug"))
	_ = console.Set("clear", func() {
		r.ClearConsoleLogs()
	})
	return console
}

func formatConsoleArg(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	if goja.IsNull(v) {
		return "null"
	}
	return v.String()
}

func (r *Runtime) setupDocument() {
	doc := r.vm.NewObject()
	_ = r.vm.Set("document", doc)

	_ = doc.Set("__title__", r.title)
	_ = doc.Set("nodeType", NodeTypeDocument)
	_ = doc.Set("nodeName", "#document")
	_ = doc.DefineAccessorProperty("currentScript", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if r.scriptExecutionDepth == 0 {
			return goja.Null()
		}
		return r.wrapNode(r.currentScript)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)

	_ = doc.DefineAccessorProperty("title", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if titleNode := firstTitle(r.domDoc); titleNode != nil {
			return r.vm.ToValue(titleNode.TextContent())
		}
		return r.vm.ToValue(r.title)
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return goja.Undefined()
		}
		title := call.Arguments[0].String()
		r.title = title
		_ = doc.Set("__title__", title)
		if titleNode := firstTitle(r.domDoc); titleNode != nil {
			setNodeText(titleNode, title)
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (r *Runtime) setupWindow() {
	win := r.vm.GlobalObject()
	_ = win.Set("event", goja.Undefined())
	_ = win.Set("window", win)
	_ = win.Set("self", win)
	_ = win.Set("globalThis", win)
	_ = win.Set("eval", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return goja.Undefined()
		}
		v := call.Arguments[0]
		if s, ok := v.Export().(string); ok {
			prog, err := goja.Compile("eval", s, false)
			if err != nil {
				panic(r.vm.NewGoError(err))
			}
			res, err := r.vm.RunProgram(prog)
			if err != nil {
				panic(err)
			}
			return res
		}
		return v
	})
	r.setupWindowConstructor(win)
	nav := r.vm.NewObject()
	_ = nav.Set("userAgent", net.DefaultUserAgent())
	_ = nav.Set("platform", net.NavigatorPlatform())
	_ = nav.Set("language", "en-US")
	_ = nav.Set("languages", r.vm.ToValue([]string{"en-US", "en"}))
	_ = nav.Set("cookieEnabled", true)
	_ = nav.Set("onLine", true)
	_ = nav.Set("javaEnabled", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(false)
	})
	_ = nav.Set("webdriver", false)
	_ = nav.Set("vendor", "Google Inc.")
	hardwareConcurrency := runtime.NumCPU()
	if hardwareConcurrency < 1 {
		hardwareConcurrency = 1
	}
	_ = nav.Set("hardwareConcurrency", hardwareConcurrency)
	_ = nav.Set("deviceMemory", 8)
	_ = nav.Set("maxTouchPoints", 0)
	plugins := r.vm.NewObject()
	_ = plugins.Set("length", 0)
	_ = plugins.Set("item", func(call goja.FunctionCall) goja.Value {
		return goja.Null()
	})
	_ = plugins.Set("namedItem", func(call goja.FunctionCall) goja.Value {
		return goja.Null()
	})
	_ = plugins.Set("refresh", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	_ = plugins.SetSymbol(goja.SymIterator, func(call goja.FunctionCall) goja.Value {
		iterator := r.vm.NewObject()
		_ = iterator.Set("next", func(call goja.FunctionCall) goja.Value {
			result := r.vm.NewObject()
			_ = result.Set("done", true)
			_ = result.Set("value", goja.Undefined())
			return result
		})
		return iterator
	})
	_ = nav.Set("plugins", plugins)
	activation := r.vm.NewObject()
	_ = activation.DefineAccessorProperty("isActive", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(r.HasTransientUserActivation())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = activation.DefineAccessorProperty("hasBeenActive", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(r.hasBeenActive)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = nav.Set("userActivation", activation)
	_ = nav.Set("userAgentData", r.navigatorUAData())
	_ = win.Set("navigator", nav)
	r.setupBeacon()
	r.setupScreen(win)
	r.setupVisualViewport(win)

	_ = win.Set("matchMedia", func(call goja.FunctionCall) goja.Value {
		return r.matchMedia(call)
	})
	r.setupWindowEvents()
	if window, ok := r.vm.Get("window").(*goja.Object); ok {
		_ = window.DefineAccessorProperty("event", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			if r.legacyWindowEvent == nil {
				return goja.Undefined()
			}
			return r.legacyWindowEvent
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			r.legacyWindowEvent = goja.Undefined()
			if len(call.Arguments) != 0 {
				r.legacyWindowEvent = call.Arguments[0]
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	r.setupLocationParts(win)
	r.jsDefaultView()
	_ = win.Set("top", win)
	_ = win.Set("parent", win)
	r.installWindowIdentity(win)
	r.setupWindowOpen(win)
	r.setupWindowDialogAndFind()
	_ = win.Set("getComputedStyle", r.nativeNamedFunction("getComputedStyle", "getComputedStyle", 1, r.jsGetComputedStyle))
}

const (
	maxMediaQueries        = 256
	maxMediaQueryListeners = 512
	maxMediaQueryBytes     = 4096
)

type mediaQueryListener struct {
	fn      goja.Callable
	value   goja.Value
	capture bool
	once    bool
}

type mediaQueryList struct {
	r         *Runtime
	obj       *goja.Object
	media     string
	mu        sync.Mutex
	matches   bool
	listeners []*mediaQueryListener
}

func (r *Runtime) matchMedia(call goja.FunctionCall) goja.Value {
	query := ""
	if len(call.Arguments) > 0 && call.Arguments[0] != nil && !goja.IsUndefined(call.Arguments[0]) {
		query = call.Arguments[0].String()
	}
	r.viewportMu.Lock()
	if len(r.mediaQueries) >= maxMediaQueries {
		r.viewportMu.Unlock()
		panic(r.vm.NewTypeError("Media query limit exceeded"))
	}
	width, height := r.viewportWidth, r.viewportHeight
	dpr := r.devicePixelRatioValue()
	mql := &mediaQueryList{
		r:       r,
		obj:     r.vm.NewObject(),
		media:   query,
		matches: mediaQueryMatches(query, width, height, dpr, r.canHover, r.finePointer, r.opts),
	}
	r.mediaQueries[mql] = struct{}{}
	r.viewportMu.Unlock()

	_ = mql.obj.Set("media", query)
	_ = mql.obj.DefineAccessorProperty("matches", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		mql.mu.Lock()
		matches := mql.matches
		mql.mu.Unlock()
		return r.vm.ToValue(matches)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = mql.obj.Set("addListener", func(call goja.FunctionCall) goja.Value {
		r.addMediaQueryListener(mql, call.Arguments, false, false)
		return goja.Undefined()
	})
	_ = mql.obj.Set("removeListener", func(call goja.FunctionCall) goja.Value {
		r.removeMediaQueryListener(mql, call.Argument(1), false)
		return goja.Undefined()
	})
	_ = mql.obj.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 && call.Arguments[0].String() == "change" {
			r.addMediaQueryListener(mql, call.Arguments[1:], true, false)
		}
		return goja.Undefined()
	})
	_ = mql.obj.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 && call.Arguments[0].String() == "change" {
			capture, _, _, _ := windowListenerOptions(r.vm, call.Arguments[2:], false)
			r.removeMediaQueryListener(mql, call.Argument(1), capture)
		}
		return goja.Undefined()
	})
	return mql.obj
}

func (r *Runtime) addMediaQueryListener(mql *mediaQueryList, args []goja.Value, options bool, once bool) {
	if len(args) == 0 || args[0] == nil {
		return
	}
	fn, ok := goja.AssertFunction(args[0])
	if !ok {
		return
	}
	capture := false
	if options {
		capture, once, _, _ = windowListenerOptions(r.vm, args[1:], false)
	}
	mql.mu.Lock()
	for _, listener := range mql.listeners {
		if listener.capture == capture && listener.value.StrictEquals(args[0]) {
			mql.mu.Unlock()
			return
		}
	}
	mql.mu.Unlock()
	r.viewportMu.Lock()
	if r.mediaQueryListeners >= maxMediaQueryListeners {
		r.viewportMu.Unlock()
		panic(r.vm.NewTypeError("Media query listener limit exceeded"))
	}
	r.mediaQueryListeners++
	mql.mu.Lock()
	mql.listeners = append(mql.listeners, &mediaQueryListener{fn: fn, value: args[0], capture: capture, once: once})
	mql.mu.Unlock()
	r.viewportMu.Unlock()
}

func (r *Runtime) removeMediaQueryListener(mql *mediaQueryList, value goja.Value, capture bool) {
	if mql == nil || value == nil {
		return
	}
	mql.mu.Lock()
	removed := false
	for i, listener := range mql.listeners {
		if listener.capture == capture && listener.value.StrictEquals(value) {
			mql.listeners = append(mql.listeners[:i], mql.listeners[i+1:]...)
			removed = true
			break
		}
	}
	mql.mu.Unlock()
	if removed {
		r.viewportMu.Lock()
		r.mediaQueryListeners--
		r.viewportMu.Unlock()
	}
}

func (r *Runtime) devicePixelRatioValue() float64 {
	r.dprMu.Lock()
	dpr := r.devicePixelRatio
	r.dprMu.Unlock()
	return dpr
}

func (r *Runtime) refreshMediaQueries() {
	r.viewportMu.Lock()
	r.refreshMediaQueriesLocked()
	r.viewportMu.Unlock()
	r.scheduleMediaQueryNotify()
}

func (r *Runtime) refreshMediaQueriesLocked() {
	dpr := r.devicePixelRatioValue()
	for mql := range r.mediaQueries {
		matches := mediaQueryMatches(mql.media, r.viewportWidth, r.viewportHeight, dpr, r.canHover, r.finePointer, r.opts)
		mql.mu.Lock()
		changed := matches != mql.matches
		mql.matches = matches
		mql.mu.Unlock()
		if changed && !r.mediaQueryQueued[mql] {
			r.mediaQueryQueued[mql] = true
			r.mediaQueryQueue = append(r.mediaQueryQueue, mql)
		}
	}
	if len(r.mediaQueryQueue) > 0 {
		r.mediaQueryNotify = true
	}
}

func (r *Runtime) scheduleMediaQueryNotify() {
	r.viewportMu.Lock()
	queued := r.mediaQueryNotify
	if queued {
		r.mediaQueryNotify = false
	}
	r.viewportMu.Unlock()
	if !queued {
		return
	}
	r.queueMicrotask(func() error {
		r.flushMediaQueryChanges()
		return nil
	})
}

func (r *Runtime) flushMediaQueryChanges() {
	r.viewportMu.Lock()
	queued := r.mediaQueryQueue
	r.mediaQueryQueue = nil
	clear(r.mediaQueryQueued)
	r.viewportMu.Unlock()
	for _, mql := range queued {
		mql.mu.Lock()
		matches := mql.matches
		listeners := append([]*mediaQueryListener(nil), mql.listeners...)
		remaining := make([]*mediaQueryListener, 0, len(mql.listeners))
		removed := 0
		for _, listener := range mql.listeners {
			if !listener.once {
				remaining = append(remaining, listener)
			} else {
				removed++
			}
		}
		mql.listeners = remaining
		mql.mu.Unlock()
		if removed > 0 {
			r.viewportMu.Lock()
			r.mediaQueryListeners -= removed
			r.viewportMu.Unlock()
		}
		if len(listeners) == 0 {
			continue
		}
		event := r.vm.NewObject()
		_ = event.Set("type", "change")
		_ = event.Set("media", mql.media)
		_ = event.Set("matches", matches)
		_ = event.Set("target", mql.obj)
		_ = event.Set("currentTarget", mql.obj)
		_ = event.Set("eventPhase", 2)
		_ = event.Set("bubbles", false)
		_ = event.Set("cancelable", false)
		_ = event.Set("composed", false)
		_ = event.Set("isTrusted", true)
		for _, listener := range listeners {
			if !listener.capture {
				continue
			}
			r.invokeMediaQueryListener(mql, listener, event)
		}
		for _, listener := range listeners {
			if listener.capture {
				continue
			}
			r.invokeMediaQueryListener(mql, listener, event)
		}
	}
}

func (r *Runtime) invokeMediaQueryListener(mql *mediaQueryList, listener *mediaQueryListener, event *goja.Object) {
	r.withCurrentEvent(event, func() {
		if _, err := listener.fn(mql.obj, event); err != nil {
			r.reportWindowException(err)
		}
	})
}

func (r *Runtime) SetPointerCapabilities(canHover, finePointer bool) {
	if r == nil {
		return
	}
	r.viewportMu.Lock()
	r.canHover, r.finePointer = canHover, finePointer
	r.refreshMediaQueriesLocked()
	r.viewportMu.Unlock()
	r.scheduleMediaQueryNotify()
}

func (r *Runtime) DispatchWindowResize() {
	if r == nil {
		return
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return
	}
	r.fireWindowListeners(dom.NewTrustedEvent("resize", false, false), false)
	r.flushMediaQueryChanges()
}

func mediaQueryMatches(query string, width, height float32, dpr float64, canHover, finePointer bool, opts Options) bool {
	query = strings.ToLower(strings.TrimSpace(css.StripComments(query)))
	if query == "" || query == "all" {
		return true
	}
	if len(query) > maxMediaQueryBytes || !mediaParensBalanced(query) {
		return false
	}
	for _, group := range css.SplitTopLevel(query, ',') {
		if matches, valid := mediaGroupMatches(group, width, height, dpr, canHover, finePointer, opts); valid && matches {
			return true
		}
	}
	return false
}

func mediaGroupMatches(group string, width, height float32, dpr float64, canHover, finePointer bool, opts Options) (bool, bool) {
	group = strings.TrimSpace(group)
	if group == "" {
		return false, false
	}
	if alternatives := css.SplitOutsideParens(group, " or "); len(alternatives) > 1 {
		valid := false
		for _, alternative := range alternatives {
			matches, ok := mediaGroupMatches(alternative, width, height, dpr, canHover, finePointer, opts)
			if ok && matches {
				return true, true
			}
			valid = valid || ok
		}
		return false, valid
	}
	negate := false
	if strings.HasPrefix(group, "not ") {
		negate = true
		group = strings.TrimSpace(strings.TrimPrefix(group, "not "))
	} else if group == "not" {
		return false, false
	}
	if strings.HasPrefix(group, "only ") {
		group = strings.TrimSpace(strings.TrimPrefix(group, "only "))
	} else if group == "only" {
		return false, false
	}
	if group == "" {
		return false, false
	}
	parts := css.SplitTopLevel(group, ' ')
	result := true
	sawType := false
	sawTerm := false
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || part == "and" {
			continue
		}
		sawTerm = true
		if strings.HasPrefix(part, "(") && strings.HasSuffix(part, ")") {
			matches, valid := mediaFeatureMatches(part[1:len(part)-1], width, height, dpr, canHover, finePointer, opts)
			if !valid {
				return false, false
			}
			if !matches {
				result = false
			}
			continue
		}
		if sawType {
			return false, false
		}
		sawType = true
		switch part {
		case "all", "screen":
		case "print", "speech":
			result = false
		default:
			return false, false
		}
	}
	if !sawTerm {
		return false, false
	}
	if negate {
		result = !result
	}
	return result, true
}

func mediaFeatureMatches(feature string, width, height float32, dpr float64, canHover, finePointer bool, opts Options) (bool, bool) {
	feature = strings.TrimSpace(feature)
	if feature == "" || !mediaParensBalanced(feature) {
		return false, false
	}
	if strings.ContainsAny(feature, "<>=") {
		axis := ""
		value := float32(0)
		for _, candidate := range []struct {
			name string
			size float32
		}{{"width", width}, {"height", height}} {
			if mediaRangeAxis(feature, candidate.name) {
				axis, value = candidate.name, candidate.size
				break
			}
		}
		if axis == "" {
			return false, false
		}
		matches, valid := mediaRangeMatches(feature, axis, value)
		if !valid {
			return false, false
		}
		if axis == "width" && width > 0 {
			return css.MatchMediaWithOptions("("+feature+")", css.MediaOptions{ViewportWidth: width, DarkMode: opts.DarkMode, HighContrast: opts.HighContrast}), true
		}
		return matches, true
	}
	name, value := feature, ""
	if colon := strings.IndexByte(feature, ':'); colon >= 0 {
		name = strings.TrimSpace(feature[:colon])
		value = strings.TrimSpace(feature[colon+1:])
	}
	switch name {
	case "width", "min-width", "max-width", "min-device-width", "max-device-width":
		px, valid := mediaLengthPx(value)
		if !valid {
			if width <= 0 || !cssMediaLengthValueValid(value, width, opts) {
				return false, false
			}
			return css.MatchMediaWithOptions("("+name+":"+value+")", css.MediaOptions{ViewportWidth: width, DarkMode: opts.DarkMode, HighContrast: opts.HighContrast}), true
		}
		if width <= 0 {
			return mediaLengthComparison(width, px, name), true
		}
		if name == "width" {
			return width == px, true
		}
		return css.MatchMediaWithOptions("("+name+":"+value+")", css.MediaOptions{ViewportWidth: width, DarkMode: opts.DarkMode, HighContrast: opts.HighContrast}), true
	case "height", "min-height", "max-height", "min-device-height", "max-device-height":
		px, valid := mediaLengthPx(value)
		if !valid {
			return false, false
		}
		return mediaLengthComparison(height, px, name), true
	case "orientation":
		switch value {
		case "landscape":
			return width >= height, true
		case "portrait":
			return height > width, true
		default:
			return false, false
		}
	case "resolution", "min-resolution", "max-resolution":
		resolution, valid := mediaResolutionDppx(value)
		if !valid {
			return false, false
		}
		switch name {
		case "resolution":
			return mediaFloatEqual(float64(dpr), resolution), true
		case "min-resolution":
			return float64(dpr) >= resolution, true
		default:
			return float64(dpr) <= resolution, true
		}
	case "min-device-pixel-ratio":
		ratio, err := strconv.ParseFloat(value, 32)
		if err != nil || ratio != ratio || ratio < 0 {
			return false, false
		}
		return false, true
	case "-webkit-min-device-pixel-ratio", "-webkit-max-device-pixel-ratio", "-webkit-device-pixel-ratio":
		ratio, err := strconv.ParseFloat(value, 32)
		if err != nil || ratio != ratio || ratio < 0 {
			return false, false
		}
		switch name {
		case "-webkit-min-device-pixel-ratio":
			return float64(dpr) >= ratio, true
		case "-webkit-max-device-pixel-ratio":
			return float64(dpr) <= ratio, true
		default:
			return mediaFloatEqual(float64(dpr), ratio), true
		}
	case "prefers-color-scheme":
		if value == "" {
			return true, true
		}
		if value != "light" && value != "dark" {
			return false, false
		}
		return (value == "dark") == opts.DarkMode, true
	case "hover", "any-hover":
		if value == "" {
			return true, true
		}
		if value != "hover" && value != "none" {
			return false, false
		}
		return (value == "hover") == canHover, true
	case "pointer", "any-pointer":
		if value == "" {
			return true, true
		}
		if value != "fine" && value != "coarse" {
			return false, false
		}
		return (value == "fine") == finePointer, true
	case "prefers-reduced-motion":
		if value == "" {
			return opts.ReducedMotion, true
		}
		if value != "reduce" && value != "no-preference" {
			return false, false
		}
		return (value == "reduce") == opts.ReducedMotion, true
	case "prefers-contrast":
		if value == "" {
			return opts.HighContrast, true
		}
		switch value {
		case "more", "custom":
			return opts.HighContrast, true
		case "no-preference":
			return !opts.HighContrast, true
		case "less":
			return false, true
		default:
			return false, false
		}
	case "forced-colors":
		switch value {
		case "":
			return false, true
		case "none":
			return true, true
		case "active":
			return false, true
		default:
			return false, false
		}
	default:
		return false, false
	}
}

func cssMediaLengthValueValid(value string, width float32, options Options) bool {
	opts := css.MediaOptions{ViewportWidth: width, DarkMode: options.DarkMode, HighContrast: options.HighContrast}
	less := css.MatchMediaWithOptions("(width < "+value+")", opts)
	greater := css.MatchMediaWithOptions("(width > "+value+")", opts)
	return !less || !greater
}

func mediaLengthComparison(size, px float32, name string) bool {
	switch name {
	case "min-width", "min-device-width", "min-height", "min-device-height":
		return size >= px
	case "max-width", "max-device-width", "max-height", "max-device-height":
		return size <= px
	default:
		return size == px
	}
}

func mediaLengthPx(value string) (float32, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	scale := float64(1)
	switch {
	case strings.HasSuffix(value, "px"):
		value = strings.TrimSpace(strings.TrimSuffix(value, "px"))
	case strings.HasSuffix(value, "rem"):
		value = strings.TrimSpace(strings.TrimSuffix(value, "rem"))
		scale = 16
	case strings.HasSuffix(value, "em"):
		value = strings.TrimSpace(strings.TrimSuffix(value, "em"))
		scale = 16
	case value == "0":
	default:
		return 0, false
	}
	n, err := strconv.ParseFloat(value, 32)
	if err != nil || n < 0 || n != n || n > 1e12 {
		return 0, false
	}
	return float32(n * scale), true
}

func mediaResolutionDppx(value string) (float64, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	scale := float64(1)
	switch {
	case strings.HasSuffix(value, "dppx"):
		value = strings.TrimSpace(strings.TrimSuffix(value, "dppx"))
	case strings.HasSuffix(value, "dpi"):
		value = strings.TrimSpace(strings.TrimSuffix(value, "dpi"))
		scale = 1.0 / 96.0
	case strings.HasSuffix(value, "dpcm"):
		value = strings.TrimSpace(strings.TrimSuffix(value, "dpcm"))
		scale = 2.54 / 96.0
	default:
		return 0, false
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil || n < 0 || n != n || n > 1e12 {
		return 0, false
	}
	return n * scale, true
}

func mediaFloatEqual(a, b float64) bool {
	delta := a - b
	return delta >= -1e-6 && delta <= 1e-6
}

func mediaParensBalanced(value string) bool {
	depth := 0
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

func mediaRangeAxis(feature, axis string) bool {
	for _, token := range strings.Fields(feature) {
		if token == axis {
			return true
		}
	}
	return false
}

func mediaRangeMatches(feature, axis string, size float32) (bool, bool) {
	tokens := strings.Fields(feature)
	if len(tokens) != 2 && len(tokens) != 3 {
		return false, false
	}
	operands := make([]string, 0, len(tokens))
	operators := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if token == "<" || token == "<=" || token == ">" || token == ">=" || token == "=" {
			operators = append(operators, token)
		} else {
			operands = append(operands, token)
		}
	}
	if len(operators) != len(operands)-1 {
		return false, false
	}
	values := make([]float32, len(operands))
	for i, operand := range operands {
		if operand == axis {
			values[i] = size
			continue
		}
		px, valid := mediaLengthPx(operand)
		if !valid {
			return false, false
		}
		values[i] = px
	}
	for i, operator := range operators {
		if !mediaRangeHolds(values[i], values[i+1], operator) {
			return false, true
		}
	}
	return true, true
}

func mediaRangeHolds(left, right float32, operator string) bool {
	switch operator {
	case "<":
		return left < right
	case "<=":
		return left <= right
	case ">":
		return left > right
	case ">=":
		return left >= right
	case "=":
		return left == right
	default:
		return false
	}
}

func (r *Runtime) SetTransientUserActivation(active bool) {
	if r == nil {
		return
	}
	if r.iframeParent != nil {
		if r.iframeParent.iframeChildRuntimes == nil {
			r.iframeParent.iframeChildRuntimes = make(map[*dom.Node]*Runtime)
		}
		r.iframeParent.iframeChildRuntimes[r.iframeParentFrame] = r
	}
	if active {
		expires := time.Now().Add(5 * time.Second)
		mark := func(target *Runtime) {
			if target == nil {
				return
			}
			target.transientUserActivation = true
			target.hasBeenActive = true
			target.transientActivationUntil = expires
		}
		for ancestor := r.iframeParent; ancestor != nil; ancestor = ancestor.iframeParent {
			mark(ancestor)
		}
		mark(r)
		origin := runtimeActivationOrigin(r)
		var visit func(*Runtime)
		visit = func(parent *Runtime) {
			for _, child := range parent.iframeChildRuntimes {
				if child == nil {
					continue
				}
				if origin != "" && runtimeActivationOrigin(child) == origin {
					mark(child)
				}
				visit(child)
			}
		}
		visit(r)
		return
	}
	root := r
	for root.iframeParent != nil {
		root = root.iframeParent
	}
	var clear func(*Runtime)
	clear = func(target *Runtime) {
		if target == nil {
			return
		}
		target.transientUserActivation = false
		target.transientActivationUntil = time.Time{}
		for _, child := range target.iframeChildRuntimes {
			clear(child)
		}
	}
	clear(root)
}

func runtimeActivationOrigin(r *Runtime) string {
	if r == nil {
		return ""
	}
	u := r.documentURL()
	if u == nil || (u.Scheme == "about" && r.iframeParent != nil) {
		return runtimeActivationOrigin(r.iframeParent)
	}
	if u.Hostname() == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Hostname()) + ":" + port
}

func (r *Runtime) HasTransientUserActivation() bool {
	if r == nil || !r.transientUserActivation {
		return false
	}
	if !r.transientActivationUntil.IsZero() && time.Now().After(r.transientActivationUntil) {
		r.transientUserActivation = false
		return false
	}
	return true
}

func (r *Runtime) sameOriginWithTopLevel() bool {
	if r == nil || r.iframeParent == nil {
		return true
	}
	root := r
	for root.iframeParent != nil {
		root = root.iframeParent
	}
	currentOrigin := runtimeOrigin(r.locURL)
	if currentOrigin == "" && r.locURL != nil && strings.EqualFold(r.locURL.String(), "about:blank") {
		currentOrigin = runtimeOrigin(r.iframeParent.locURL)
	}
	topOrigin := runtimeOrigin(root.locURL)
	return currentOrigin != "" && topOrigin != "" && currentOrigin == topOrigin
}

func runtimeOrigin(u *url.URL) string {
	if u == nil || u.Scheme == "" || u.Hostname() == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return scheme + "://" + host + ":" + port
}

func (r *Runtime) SetKeyboardModality(modality bool) {
	if r == nil {
		return
	}
	r.keyboardModality.Store(modality)
	css.SetKeyboardModality(modality)
	css.SetKeyboardModalityFor(r.domDoc, modality)
}

func (r *Runtime) KeyboardModality() bool {
	if r == nil {
		return true
	}
	return r.keyboardModality.Load()
}

func (r *Runtime) SetTestKeyboardModalityHook(fn func(bool)) {
	if r == nil {
		return
	}
	r.testKeyboardModality = fn
}

type testGCSync struct {
	running          atomic.Bool
	lastFinishedNano atomic.Int64
}

var sharedTestGC = &testGCSync{}

func (r *Runtime) InstallTestGC() {
	if r == nil || r.vm == nil {
		return
	}
	_, _ = r.vm.RunString(`
		(function() {
			var root = (typeof globalThis !== 'undefined' && globalThis) || (typeof self !== 'undefined' && self) || this;
			var _WeakRef = root.WeakRef;
			if (typeof _WeakRef !== 'function' || _WeakRef.__goosieWrapped) return;
			var Wrapped = function(target) {
				var wr = new _WeakRef(target);
				this.__wr = wr;
			};
			Wrapped.prototype = Object.create(_WeakRef.prototype);
			Wrapped.prototype.constructor = Wrapped;
			Wrapped.prototype.deref = function() {
				var v = this.__wr.deref();
				if (v && typeof v === 'object' && v.__goosiePortOrphanCollected) return undefined;
				return v;
			};
			Object.defineProperty(Wrapped, '__goosieWrapped', { value: true });
			root.WeakRef = Wrapped;
			WeakRef = Wrapped;
		})();
	`)
	gc := func(goja.FunctionCall) goja.Value {
		if sharedTestGC.running.CompareAndSwap(false, true) {
			defer func() {
				sharedTestGC.lastFinishedNano.Store(time.Now().UnixNano())
				sharedTestGC.running.Store(false)
			}()
			last := sharedTestGC.lastFinishedNano.Load()
			if last == 0 || time.Since(time.Unix(0, last)) >= 30*time.Millisecond {
				for i := 0; i < 4; i++ {
					runtime.GC()
					runtime.Gosched()
					time.Sleep(5 * time.Millisecond)
				}
			} else {
				runtime.GC()
			}
		} else {
			runtime.GC()
		}
		r.collectOrphanMessagePortsForTestGC()
		r.DrainMessagePortEvents()
		return goja.Undefined()
	}
	gcValue := r.vm.ToValue(gc)
	_ = r.vm.Set("gc", gcValue)
	if self, ok := r.vm.Get("self").(*goja.Object); ok {
		_ = self.Set("gc", gcValue)
	}
	if globalThis, ok := r.vm.Get("globalThis").(*goja.Object); ok {
		_ = globalThis.Set("gc", gcValue)
	}
}

func (r *Runtime) EnableTestUserActivationHook() {
	if r == nil {
		return
	}
	r.testUserActivationHook = true
	_ = r.vm.Set("__goosieGrantUserActivation", func() { r.SetTransientUserActivation(true) })
	_ = r.vm.Set("__goosieSetKeyboardModality", func(call goja.FunctionCall) goja.Value {
		r.SetKeyboardModality(call.Argument(0).ToBoolean())
		if r.testKeyboardModality != nil {
			r.testKeyboardModality(call.Argument(0).ToBoolean())
		}
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosieTestDriverClick", func(call goja.FunctionCall) goja.Value {
		r.testDriverClick(call.Argument(0))
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosieEscapeKey", func() bool {
		if r.opts.OnEscapeKey == nil {
			return false
		}
		return r.opts.OnEscapeKey()
	})
	_ = r.vm.Set("__goosieTestDriverKeyDefault", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnTestDriverKeyDefault != nil {
			r.opts.OnTestDriverKeyDefault(call.Argument(0).String(), call.Argument(1).ToBoolean(), call.Argument(2).ToBoolean(), call.Argument(3).ToBoolean(), call.Argument(4).ToBoolean())
		}
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosieTestDriverKeyDefaultAt", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnTestDriverKeyDefaultAt != nil && len(call.Arguments) >= 6 {
			r.opts.OnTestDriverKeyDefaultAt(r.getNode(call.Argument(0)), call.Argument(1).String(), call.Argument(2).ToBoolean(), call.Argument(3).ToBoolean(), call.Argument(4).ToBoolean(), call.Argument(5).ToBoolean())
		}
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosiePointerDown", func(call goja.FunctionCall) goja.Value {
		target := r.getNode(call.Argument(0))
		if target == nil {
			return r.vm.ToValue(false)
		}
		if r.testDriverPointerDown == nil {
			r.testDriverPointerDown = make(map[string]*dom.Node)
		}
		r.testDriverPointerDown[call.Argument(1).String()] = target
		button := 0
		if len(call.Arguments) > 2 {
			button = int(call.Argument(2).ToInteger())
		}
		if button == 0 && target.Doc != nil {
			target.Doc.BeginPointerPress()
		}
		return r.vm.ToValue(true)
	})
	_ = r.vm.Set("__goosieTestDriverPointer", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnTestDriverPointer == nil || len(call.Arguments) < 4 {
			return r.vm.ToValue(false)
		}
		return r.vm.ToValue(r.opts.OnTestDriverPointer(
			call.Argument(0).String(),
			float32(call.Argument(1).ToFloat()),
			float32(call.Argument(2).ToFloat()),
			int(call.Argument(3).ToInteger()),
		))
	})
	_ = r.vm.Set("__goosiePseudoTargetAt", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnPseudoTargetAt == nil || len(call.Arguments) < 2 {
			return goja.Null()
		}
		node, name := r.opts.OnPseudoTargetAt(float32(call.Argument(0).ToFloat()), float32(call.Argument(1).ToFloat()))
		if node == nil || name == "" {
			return goja.Null()
		}
		return r.wrapPseudoElement(&dom.PseudoElement{Element: node, Name: name})
	})
	_ = r.vm.Set("__goosieTestDriverWheel", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnTestDriverWheel == nil || len(call.Arguments) < 4 {
			return goja.Undefined()
		}
		r.opts.OnTestDriverWheel(
			float32(call.Argument(0).ToFloat()),
			float32(call.Argument(1).ToFloat()),
			call.Argument(2).ToFloat(),
			call.Argument(3).ToFloat(),
		)
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosieTestDriverTouch", func(call goja.FunctionCall) goja.Value {
		if r.opts.OnTestDriverTouch == nil || len(call.Arguments) < 4 {
			return goja.Undefined()
		}
		r.opts.OnTestDriverTouch(
			call.Argument(0).String(),
			call.Argument(1).String(),
			float32(call.Argument(2).ToFloat()),
			float32(call.Argument(3).ToFloat()),
		)
		return goja.Undefined()
	})
	_ = r.vm.Set("__goosiePointerUp", func(call goja.FunctionCall) goja.Value {
		target := r.getNode(call.Argument(0))
		if target == nil {
			return r.vm.ToValue(false)
		}
		button := 0
		if len(call.Arguments) > 2 {
			button = int(call.Argument(2).ToInteger())
		}
		handled := r.handleTestDriverPointerUp(target, call.Argument(1).String(), button)
		if button == 0 && target.Doc != nil {
			target.Doc.EndPointerPress()
		}
		return r.vm.ToValue(handled)
	})
	for _, child := range r.iframeChildRuntimes {
		child.EnableTestUserActivationHook()
	}
}

func (r *Runtime) ChainOnEscapeKey(fn func() bool) {
	if r == nil || fn == nil {
		return
	}
	if previous := r.opts.OnEscapeKey; previous != nil {
		r.opts.OnEscapeKey = func() bool { return fn() || previous() }
	} else {
		r.opts.OnEscapeKey = fn
	}
}

func (r *Runtime) SetOnPseudoTargetAt(fn func(x, y float32) (*dom.Node, string)) {
	if r == nil {
		return
	}
	r.opts.OnPseudoTargetAt = fn
}

func (r *Runtime) ChainOnTestDriverPointer(fn func(action string, x, y float32, button int) bool) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnTestDriverPointer
	if previous == nil {
		r.opts.OnTestDriverPointer = fn
		return
	}
	r.opts.OnTestDriverPointer = func(action string, x, y float32, button int) bool {
		return fn(action, x, y, button) || previous(action, x, y, button)
	}
}

func (r *Runtime) ChainOnTestDriverWheel(fn func(x, y float32, deltaX, deltaY float64)) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnTestDriverWheel
	if previous == nil {
		r.opts.OnTestDriverWheel = fn
		return
	}
	r.opts.OnTestDriverWheel = func(x, y float32, deltaX, deltaY float64) {
		fn(x, y, deltaX, deltaY)
		previous(x, y, deltaX, deltaY)
	}
}

func (r *Runtime) ChainOnTestDriverTouch(fn func(id, phase string, x, y float32)) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnTestDriverTouch
	if previous == nil {
		r.opts.OnTestDriverTouch = fn
		return
	}
	r.opts.OnTestDriverTouch = func(id, phase string, x, y float32) {
		fn(id, phase, x, y)
		previous(id, phase, x, y)
	}
}

func (r *Runtime) setupDOMException() {
	_, _ = r.vm.RunString(`(function(global) {
		var codes = {
			IndexSizeError: 1, HierarchyRequestError: 3, WrongDocumentError: 4,
			InvalidCharacterError: 5, NoModificationAllowedError: 7, NotFoundError: 8,
			NotSupportedError: 9, InUseAttributeError: 10, InvalidStateError: 11,
			SyntaxError: 12, InvalidModificationError: 13, NamespaceError: 14,
			InvalidAccessError: 15, TypeMismatchError: 17, SecurityError: 18,
			NetworkError: 19, AbortError: 20, URLMismatchError: 21,
			TimeoutError: 23, InvalidNodeTypeError: 24, DataCloneError: 25
		};
		var constants = {
			INDEX_SIZE_ERR: 1, HIERARCHY_REQUEST_ERR: 3, WRONG_DOCUMENT_ERR: 4,
			INVALID_CHARACTER_ERR: 5, NO_MODIFICATION_ALLOWED_ERR: 7, NOT_FOUND_ERR: 8,
			NOT_SUPPORTED_ERR: 9, INUSE_ATTRIBUTE_ERR: 10, INVALID_STATE_ERR: 11,
			SYNTAX_ERR: 12, INVALID_MODIFICATION_ERR: 13, NAMESPACE_ERR: 14,
			INVALID_ACCESS_ERR: 15, TYPE_MISMATCH_ERR: 17, SECURITY_ERR: 18,
			NETWORK_ERR: 19, ABORT_ERR: 20, URL_MISMATCH_ERR: 21,
			QUOTA_EXCEEDED_ERR: 22, TIMEOUT_ERR: 23, INVALID_NODE_TYPE_ERR: 24,
			DATA_CLONE_ERR: 25
		};
		function DOMException(message, name) {
			message = message === undefined ? '' : String(message);
			name = name === undefined ? 'Error' : String(name);
			var exception = new Error(message);
			Object.setPrototypeOf(exception, DOMException.prototype);
			delete exception.stack;
			Object.defineProperties(exception, {
				name: {value: name, writable: true, configurable: true},
				message: {value: message, writable: true, configurable: true},
				code: {value: codes[name] || 0, writable: true, configurable: true}
			});
			Object.defineProperty(exception, Symbol.toStringTag, {value: 'DOMException', configurable: true});
			return exception;
		}
		DOMException.prototype = Object.create(Error.prototype);
		Object.defineProperty(DOMException.prototype, 'constructor', {value: DOMException, writable: true, configurable: true});
		for (var key in constants) {
			Object.defineProperty(DOMException, key, {value: constants[key], enumerable: true});
			Object.defineProperty(DOMException.prototype, key, {value: constants[key], enumerable: true});
		}
		Object.defineProperty(global, 'DOMException', {value: DOMException, writable: true, configurable: true, enumerable: true});
	})(window);`)
}

func (r *Runtime) setupUnsupportedAPIs() {
}

func (r *Runtime) setupDOM() {
	r.observeNodeRemoval(r.opts.DOM)
	if r.opts.DOM == nil {
		return
	}

	r.domDoc = r.opts.DOM
	r.domDoc.RegisterBeforeNodeRemovalCallback(func(_, child *dom.Node) {
		if child != nil && child.Doc != nil && child.Doc.InAtomicMove() {
			return
		}
		if child != nil && child.Doc != nil {
			child.Doc.ReleasePointerCapture(child)
		}
		fullscreen := r.domDoc.FullscreenElement
		if fullscreen == nil || child == nil {
			return
		}
		for current := fullscreen; current != nil; current = current.Parent {
			if current == child {
				fullscreen.MarkSiblingsAndSelfStyleDirty()
				r.domDoc.FullscreenElement = nil
				r.notifyMutation()
				r.queueFullscreenChange()
				return
			}
		}
	})
	r.mu.Lock()
	locURL := r.locURL
	r.mu.Unlock()
	if locURL != nil {
		r.domDoc.TargetID = locURL.Fragment
	} else {
		r.domDoc.TargetID = ""
	}
	if document, ok := r.vm.Get("document").(*goja.Object); ok {
		_ = document.DefineAccessorProperty("scrollingElement", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			if r.domDoc == nil {
				return goja.Null()
			}
			root := documentElementOf(r.domDoc)
			if r.domDoc.QuirksMode {
				root = documentBodyOf(r.domDoc)
			}
			return r.wrapNode(root)
		}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	r.nodeRegistry = make(map[int]*dom.Node)
	r.nodeWrappers = make(map[int]*goja.Object)
	r.shadowRoots = make(map[int]*goja.Object)
	r.windowNamedProperties = make(map[string]bool)
	r.wrapCache = make(map[*dom.Node]int)
	r.styleObjects = make(map[*dom.Node]*goja.Object)
	r.tokenListObjects = make(map[domTokenListKey]*goja.Object)
	r.domTokenListStates = make(map[*goja.Object]*domTokenList)
	r.attributesObjects = make(map[*dom.Node]*goja.Object)
	r.attributesNodes = make(map[*goja.Object]*dom.Node)
	r.childNodeLists = make(map[*dom.Node]goja.Value)
	r.attributeNodes = make(map[*dom.Node]map[string]*goja.Object)
	r.ariaElementReferences = make(map[*dom.Node]map[string]goja.Value)
	r.ariaElementListReferences = make(map[*dom.Node]map[string]goja.Value)
	r.imageStates = make(map[*dom.Node]*imageLoadState)
	r.iframeDocuments = make(map[*dom.Node]*dom.Document)
	r.iframeFormerDocuments = make(map[*dom.Document]*dom.Node)
	r.iframeWindows = make(map[*dom.Node]*goja.Object)
	r.iframeWindowTargets = make(map[*dom.Node]*goja.Object)
	r.iframeWindowWrites = make(map[*dom.Node]map[string]goja.Value)
	r.iframeChildObjects = make(map[*goja.Object]*goja.Object)
	r.iframeChildRuntimes = make(map[*dom.Node]*Runtime)
	r.iframeGlobalBaseline = make(map[*dom.Node]map[string]goja.Value)
	r.iframeGlobalDirty = make(map[*dom.Node]bool)
	r.onHandlers = make(map[*dom.Node]map[string]*jsEventHandler)
	r.nextNID = 1

	r.setupProtoChain()
	r.installLegacyOptionConstructor()
	r.protoForTag("input")
	r.installFileInputAccessors()
	r.installGlobalEventHandlerAttributes()
	r.setupShadowDOM()
	if r.opts.OnUserInput != nil {
		_ = r.vm.Set("__goosieNotifyUserInput", func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.Argument(0))
			if node != nil && (node.Data == "input" || node.Data == "textarea") {
				node.ValueChangedByUser = true
				return r.vm.ToValue(r.opts.OnUserInput(node))
			}
			return r.vm.ToValue(false)
		})
	}
	if r.opts.OnNumberInputEdit != nil {
		_ = r.vm.Set("__goosieSetNumberBadInput", func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.Argument(0))
			if node != nil && node.Data == "input" && strings.EqualFold(node.GetAttribute("type"), "number") {
				bad := call.Argument(1).ToBoolean()
				node.InputBadInput = bad
				r.opts.OnNumberInputEdit(node, bad)
			}
			return goja.Undefined()
		})
	}
	if r.opts.OnEmailInputEdit != nil {
		_ = r.vm.Set("__goosieSetEmailEditValue", func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.Argument(0))
			if node != nil && node.Data == "input" && strings.EqualFold(node.GetAttribute("type"), "email") {
				value := call.Argument(1).String()
				node.InputUserEditValue = value
				node.InputUserEditValueActive = true
				r.opts.OnEmailInputEdit(node, value)
			}
			return goja.Undefined()
		})
	}
	if r.opts.OnActiveState != nil {
		_ = r.vm.Set("__goosieSetActiveState", func(call goja.FunctionCall) goja.Value {
			node := r.getNode(call.Argument(0))
			active := call.Argument(1).ToBoolean()
			if node != nil && node.Element() {
				r.opts.OnActiveState(node, active)
			}
			return goja.Undefined()
		})
	}
	if r.opts.OnTabNavigation != nil {
		_ = r.vm.Set("__goosieTabNavigation", func(call goja.FunctionCall) goja.Value {
			r.opts.OnTabNavigation(call.Argument(0).ToBoolean())
			return goja.Undefined()
		})
	}
	if r.opts.OnTabNavigationFrom != nil {
		_ = r.vm.Set("__goosieTabNavigationFrom", func(call goja.FunctionCall) goja.Value {
			r.opts.OnTabNavigationFrom(r.getNode(call.Argument(0)), call.Argument(1).ToBoolean())
			return goja.Undefined()
		})
	}
	_ = r.nodeProto.Set("append", func(call goja.FunctionCall) goja.Value {
		return r.jsAppend(call)
	})
	_ = r.nodeProto.Set("prepend", func(call goja.FunctionCall) goja.Value {
		return r.jsPrepend(call)
	})
	_ = r.nodeProto.Set("appendChild", func(call goja.FunctionCall) goja.Value {
		return r.jsAppendChild(call)
	})
	_ = r.nodeProto.Set("removeChild", func(call goja.FunctionCall) goja.Value {
		return r.jsRemoveChild(call)
	})
	_ = r.nodeProto.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		return r.jsAddEventListener(call)
	})
	_ = r.nodeProto.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		return r.jsRemoveEventListener(call)
	})
	_ = r.nodeProto.Set("dispatchEvent", func(call goja.FunctionCall) goja.Value {
		return r.jsDispatchEvent(call)
	})
	_ = r.htmlElementProto.Set("focus", func(call goja.FunctionCall) goja.Value {
		if node := r.getNode(call.This); node != nil && r.opts.OnFocusChange != nil {
			r.opts.OnFocusChange(node, true)
		}
		return goja.Undefined()
	})
	_ = r.htmlElementProto.Set("blur", func(call goja.FunctionCall) goja.Value {
		if node := r.getNode(call.This); node != nil && r.opts.OnFocusChange != nil {
			r.opts.OnFocusChange(node, false)
		}
		return goja.Undefined()
	})
	_ = r.htmlElementProto.Set("click", func(call goja.FunctionCall) goja.Value {
		return r.clickHTMLElement(call)
	})
	_ = r.htmlElementProto.Set("requestFullscreen", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		p := r.newPromiseObj()
		if node == nil || r.domDoc == nil {
			r.rejectPromise(p, r.domError("TypeError", "The element is not usable"))
			return p.obj
		}
		r.domDoc.FullscreenElement = node
		node.MarkSiblingsAndSelfStyleDirty()
		r.notifyMutation()
		r.queueFullscreenChange()
		r.resolvePromise(p, goja.Undefined())
		return p.obj
	})
	_ = r.elementProto.Set("setPointerCapture", func(call goja.FunctionCall) goja.Value {
		if node := r.getNode(call.This); node != nil {
			r.domDoc.RequestPointerCapture(node)
		}
		return goja.Undefined()
	})
	_ = r.elementProto.Set("releasePointerCapture", func(call goja.FunctionCall) goja.Value {
		if node := r.getNode(call.This); node != nil {
			r.domDoc.ReleasePointerCapture(node)
		}
		return goja.Undefined()
	})
	_ = r.elementProto.Set("hasPointerCapture", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.ToValue(false)
		}
		return r.vm.ToValue(r.domDoc.HasPointerCapture(node))
	})
	_ = r.elementProto.Set("getAttribute", func(call goja.FunctionCall) goja.Value {
		return r.jsGetAttribute(call)
	})
	_ = r.elementProto.Set("getAttributeNS", func(call goja.FunctionCall) goja.Value {
		return r.jsGetAttributeNS(call)
	})
	_ = r.elementProto.Set("getAttributeNode", func(call goja.FunctionCall) goja.Value {
		return r.jsGetAttributeNode(call)
	})
	_ = r.elementProto.Set("getAttributeNodeNS", func(call goja.FunctionCall) goja.Value {
		return r.jsGetAttributeNodeNS(call)
	})
	_ = r.elementProto.Set("setAttributeNode", func(call goja.FunctionCall) goja.Value {
		return r.jsSetAttributeNode(call)
	})
	_ = r.elementProto.Set("setAttributeNodeNS", func(call goja.FunctionCall) goja.Value {
		return r.jsSetAttributeNode(call)
	})
	_ = r.elementProto.Set("removeAttributeNode", func(call goja.FunctionCall) goja.Value {
		return r.jsRemoveAttributeNode(call)
	})
	_ = r.elementProto.Set("setAttribute", func(call goja.FunctionCall) goja.Value {
		return r.jsSetAttribute(call)
	})
	_ = r.elementProto.Set("setAttributeNS", func(call goja.FunctionCall) goja.Value {
		return r.jsSetAttributeNS(call)
	})
	_ = r.elementProto.Set("removeAttribute", func(call goja.FunctionCall) goja.Value {
		return r.jsRemoveAttribute(call)
	})
	_ = r.elementProto.Set("removeAttributeNS", func(call goja.FunctionCall) goja.Value {
		return r.jsRemoveAttributeNS(call)
	})
	_ = r.elementProto.Set("toggleAttribute", func(call goja.FunctionCall) goja.Value {
		return r.jsToggleAttribute(call)
	})
	_ = r.elementProto.Set("hasAttribute", func(call goja.FunctionCall) goja.Value {
		return r.jsHasAttribute(call)
	})
	_ = r.elementProto.Set("hasAttributeNS", func(call goja.FunctionCall) goja.Value {
		return r.jsHasAttributeNS(call)
	})
	_ = r.elementProto.Set("hasAttributes", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		return r.vm.ToValue(node != nil && len(node.Attr) > 0)
	})
	_ = r.elementProto.Set("getAttributeNames", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			return r.vm.NewArray()
		}
		names := make([]interface{}, len(node.Attr))
		for i, a := range node.Attr {
			names[i] = a.Name
		}
		return r.vm.NewArray(names...)
	})
	_ = r.elementProto.Set("remove", func(call goja.FunctionCall) goja.Value {
		return r.jsRemove(call)
	})
	_ = r.elementProto.Set("getContext", func(call goja.FunctionCall) goja.Value {
		return r.jsGetContext(call)
	})
	_ = r.elementProto.Set("toDataURL", func(call goja.FunctionCall) goja.Value {
		return r.jsCanvasToDataURL(call)
	})
	_ = r.elementProto.Set("querySelector", func(call goja.FunctionCall) goja.Value {
		return r.jsQuerySelector(call)
	})
	_ = r.elementProto.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
		return r.jsQuerySelectorAll(call)
	})
	_ = r.documentFragmentProto.Set("querySelector", func(call goja.FunctionCall) goja.Value {
		return r.jsQuerySelector(call)
	})
	_ = r.documentFragmentProto.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
		return r.jsQuerySelectorAll(call)
	})
	_ = r.documentFragmentProto.Set("getElementById", func(call goja.FunctionCall) goja.Value {
		root := r.getNode(call.This)
		if root == nil || !root.DocumentFragment() || len(call.Arguments) == 0 {
			return goja.Null()
		}
		wanted := call.Arguments[0].String()
		if wanted == "" {
			return goja.Null()
		}
		var found *dom.Node
		for child := root.FirstChild; child != nil && found == nil; child = child.NextSibling {
			child.Walk(func(node *dom.Node) bool {
				if node.Element() && node.GetAttribute("id") == wanted {
					found = node
					return false
				}
				return true
			})
		}
		return r.wrapNode(found)
	})
	_ = r.elementProto.Set("matches", func(call goja.FunctionCall) goja.Value {
		return r.jsMatches(call)
	})
	_ = r.elementProto.Set("webkitMatchesSelector", func(call goja.FunctionCall) goja.Value {
		return r.jsMatches(call)
	})
	_ = r.elementProto.Set("closest", func(call goja.FunctionCall) goja.Value {
		return r.jsClosest(call)
	})
	_ = r.elementProto.Set("pseudo", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil || !node.Element() {
			return goja.Null()
		}
		if len(call.Arguments) == 0 {
			return goja.Null()
		}
		name := call.Arguments[0].String()
		if name == "" {
			return goja.Null()
		}
		return r.wrapPseudoElement(&dom.PseudoElement{Element: node, Name: name})
	})
	_ = r.elementProto.Set("insertAdjacentHTML", func(call goja.FunctionCall) goja.Value {
		return r.jsInsertAdjacentHTML(call)
	})
	_ = r.elementProto.Set("insertAdjacentElement", func(call goja.FunctionCall) goja.Value {
		return r.jsInsertAdjacentElement(call)
	})
	_ = r.elementProto.Set("insertAdjacentText", func(call goja.FunctionCall) goja.Value {
		return r.jsInsertAdjacentText(call)
	})
	_ = r.elementProto.Set("setHTMLUnsafe", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(r.vm.NewTypeError("Failed to execute 'setHTMLUnsafe' on 'Element': 1 argument required"))
		}
		node := r.getNode(call.This)
		if node == nil || !node.Element() {
			panic(r.vm.NewTypeError("Failed to execute 'setHTMLUnsafe' on 'Element': this is not an Element"))
		}
		documentSetInnerHTML(r, thisNID(call), call.Arguments[0].String(), true)
		return goja.Undefined()
	})
	_ = r.elementProto.Set("prepend", func(call goja.FunctionCall) goja.Value {
		return r.jsPrepend(call)
	})
	_ = r.elementProto.Set("append", func(call goja.FunctionCall) goja.Value {
		return r.jsAppend(call)
	})
	r.installNodeTreeMethods()
	r.installNodeAccessors()
	r.installElementAccessors()
	r.installMicrodataAccessors()
	r.installPopoverMethods()
	r.installParentNodeAccessors()
	r.installCSSOMView()

	doc := r.vm.Get("document").(*goja.Object)
	_ = doc.SetPrototype(r.documentProto)

	_ = doc.Set("querySelector", func(call goja.FunctionCall) goja.Value {
		return r.jsQuerySelector(call)
	})
	_ = doc.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
		return r.jsQuerySelectorAll(call)
	})
	_ = doc.Set("elementsFromPoint", func(call goja.FunctionCall) goja.Value {
		return r.jsElementsFromPoint(call)
	})
	_ = doc.Set("elementFromPoint", func(call goja.FunctionCall) goja.Value {
		return r.jsElementFromPoint(call)
	})
	_ = doc.Set("createElement", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateElement(call)
	})
	_ = doc.Set("createElementNS", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateElementNS(call)
	})
	_ = doc.Set("createAttribute", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateAttribute(call, r.domDoc)
	})
	_ = doc.Set("createAttributeNS", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateAttributeNS(call, r.domDoc)
	})
	_ = doc.Set("getElementById", func(call goja.FunctionCall) goja.Value {
		return r.jsGetElementByID(call)
	})
	_ = doc.Set("getElementsByClassName", func(call goja.FunctionCall) goja.Value {
		return r.jsGetElementsByClassName(call)
	})
	_ = doc.Set("getElementsByTagName", func(call goja.FunctionCall) goja.Value {
		return r.jsGetElementsByTagName(call)
	})
	_ = doc.Set("getElementsByTagNameNS", func(call goja.FunctionCall) goja.Value {
		if r.domDoc == nil || len(call.Arguments) < 2 {
			return r.newLiveHTMLCollectionNS(nil, "", "")
		}
		return r.newLiveHTMLCollectionNS(&r.domDoc.Node, call.Arguments[0].String(), call.Arguments[1].String())
	})
	_ = doc.Set("createTextNode", func(call goja.FunctionCall) goja.Value {
		return r.jsCreateTextNode(call)
	})
	_ = doc.Set("createComment", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(r.vm.NewTypeError("Failed to execute 'createComment': 1 argument required"))
		}
		data := call.Argument(0)
		if goja.IsUndefined(data) {
			data = r.vm.ToValue("undefined")
		}
		return r.wrapNode(r.domDoc.NewComment(data.String()))
	})
	r.installCreateCDATASection(doc, r.domDoc)
	r.installCreateProcessingInstruction(doc, r.domDoc)
	_ = doc.Set("createDocumentFragment", r.jsCreateDocumentFragment)
	_ = doc.Set("importNode", func(call goja.FunctionCall) goja.Value {
		return r.jsImportNode(call, r.domDoc)
	})
	_ = doc.Set("adoptNode", func(call goja.FunctionCall) goja.Value {
		return r.jsAdoptNode(call, r.domDoc)
	})
	for _, name := range []string{"appendChild", "insertBefore", "replaceChild", "cloneNode", "contains", "hasChildNodes"} {
		if v := r.nodeProto.Get(name); v != nil {
			_ = doc.Set(name, v)
		}
	}

	docNID := r.nextNID
	r.nextNID++
	r.nodeRegistry[docNID] = &r.domDoc.Node
	_ = doc.Set("__nid__", docNID)
	r.nodeWrappers[docNID] = doc
	r.wrapCache[&r.domDoc.Node] = docNID
	r.setupDocumentImplementation()

	_ = doc.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		return r.jsAddEventListener(call)
	})
	_ = doc.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		return r.jsRemoveEventListener(call)
	})
	_ = doc.Set("dispatchEvent", func(call goja.FunctionCall) goja.Value {
		return r.jsDispatchEvent(call)
	})

	_ = doc.Set("__getTextContent__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return r.vm.ToValue("")
		}
		if node.Type == dom.NodeDocument || node.Type == dom.NodeDoctype {
			return goja.Null()
		}
		if isRangeCharacterData(node) {
			return goja.StringFromUTF16(characterDataCodeUnits(node))
		}
		return r.vm.ToValue(node.TextContent())
	})
	_ = doc.Set("__setTextContent__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		textValue := call.Arguments[1]
		node := r.nodeRegistry[nid]
		if node == nil {
			return goja.Undefined()
		}
		if node.Type == dom.NodeDocument || node.Type == dom.NodeDoctype {
			return goja.Undefined()
		}
		if isRangeCharacterData(node) {
			r.replaceCharacterDataUnits(node, 0, len(characterDataCodeUnits(node)), characterDataValueUnits(textValue))
			return goja.Undefined()
		}
		if goja.IsNull(textValue) {
			textValue = r.vm.ToValue("")
		}
		r.setNodeTextContent(node, textValue.String())
		return goja.Undefined()
	})
	_ = doc.Set("__getInnerHTML__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return r.vm.ToValue("")
		}
		if node.IsHTMLTemplate() {
			node = node.TemplateContent()
		}
		return r.vm.ToValue(r.serializeChildren(node))
	})
	_ = doc.Set("__setInnerHTML__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		html := call.Arguments[1].String()
		forceHTMLFragment := len(call.Arguments) > 2 && call.Arguments[2].ToBoolean()
		node := r.nodeRegistry[nid]
		if node == nil {
			return goja.Undefined()
		}
		templateContext := node.IsHTMLTemplate()
		var newChildren []*dom.Node
		limits := dom.ParseLimits{
			Nodes: 1024, Depth: 128, Attributes: 256, AttributeBytes: 4096,
		}
		var parsed *dom.Node
		var err error
		if node.Doc != nil && node.Doc.IsXML && !forceHTMLFragment {
			parsed, err = ParseXMLFragmentBounded(node, html, limits)
		} else {
			parsed, err = dom.ParseFragmentBounded(node, html, limits)
		}
		if err != nil {
			if node.Doc != nil && node.Doc.IsXML && !forceHTMLFragment {
				panic(r.domError("SyntaxError", "The XML fragment could not be parsed"))
			}
			if html != "" {
				newChildren = append(newChildren, node.Doc.NewText(html))
			}
		} else {
			markParsedScriptsStarted(parsed)
			for c := parsed.FirstChild; c != nil; c = c.NextSibling {
				newChildren = append(newChildren, c)
			}
		}
		if len(newChildren) == 0 && node.Namespace == dom.NSHTML && node.Data == "html" && node.Doc != nil {
			newChildren = append(newChildren, node.Doc.NewElement("body"))
		}
		target := node
		if templateContext {
			target = node.TemplateContent()
		}
		parentWasLive := r.nodeIsLive(node)
		var old []*dom.Node
		for c := target.FirstChild; c != nil; c = c.NextSibling {
			old = append(old, c)
		}
		r.admitInsert("innerHTML", node, newChildren, func() {
			for _, c := range old {
				target.RemoveChild(c)
			}
			if parentWasLive {
				r.releaseNodes(old)
			}
			for _, c := range newChildren {
				target.AppendChild(c)
			}
		})
		if len(old) > 0 || len(newChildren) > 0 {
			r.queueMutationRecord(MutationRecord{Type: "childList", Target: target, AddedNodes: newChildren, RemovedNodes: old})
		}
		r.markRadioGroupsDirtyForNodes(append(old, newChildren...))
		if parentWasLive {
			for _, child := range old {
				r.invokeDisconnectedCallbacks(child)
			}
		}
		parseRegistry := (*CustomElementRegistry)(nil)
		preserveNullRegistry := !templateContext
		if !templateContext {
			parseRegistry = r.customElementRegistryForNode(node)
			r.associateScopedRegistryWithDocument(parseRegistry, node.Doc)
		}
		for _, child := range newChildren {
			r.associateParsedSubtreeWithRegistry(child, parseRegistry, preserveNullRegistry)
		}
		for _, child := range newChildren {
			r.activateInsertedSubtree(child)
		}
		r.notifyMutation()
		return goja.Undefined()
	})
	_ = doc.Set("prepend", func(call goja.FunctionCall) goja.Value {
		return r.jsPrepend(call)
	})
	_ = doc.Set("append", func(call goja.FunctionCall) goja.Value {
		return r.jsAppend(call)
	})
	_ = doc.Set("__getChildren__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return r.vm.ToValue([]any{})
		}
		var list []goja.Value
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			if c.Element() {
				list = append(list, r.wrapNode(c))
			}
		}
		if list == nil {
			list = []goja.Value{}
		}
		return r.vm.ToValue(list)
	})
	_ = doc.Set("__getParentElement__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil || node.Parent == nil || !node.Parent.Element() {
			return goja.Null()
		}
		return r.wrapNode(node.Parent)
	})
	_ = doc.Set("__getParentNode__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return goja.Null()
		}
		return r.wrapNode(node.Parent)
	})

	_ = doc.Set("__getChecked__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return r.vm.ToValue(false)
		}
		return r.vm.ToValue(node.InputChecked())
	})
	_ = doc.Set("__setChecked__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		checked := call.Arguments[1].ToBoolean()
		node := r.nodeRegistry[nid]
		if node == nil {
			return goja.Undefined()
		}
		if r.setInputCheckedness(node, checked) {
			r.notifyMutation()
		}
		return goja.Undefined()
	})
	_ = doc.Set("__getValue__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return r.vm.ToValue("")
		}
		if node.Data == "input" && strings.EqualFold(inputType(node), "file") {
			files := r.inputFiles[node]
			if len(files) == 0 {
				return r.vm.ToValue("")
			}
			if file := r.fileValues[files[0]]; file != nil {
				return r.vm.ToValue(`C:\fakepath\` + file.name)
			}
			return r.vm.ToValue("")
		}
		if node.Data == "input" {
			value := node.InputControlValue()
			if !node.InputValueDirty {
				value = r.sanitizeInputValue(node, value)
				if value != node.InputControlValue() {
					node.SetInputControlValue(value, false)
				}
			}
			return r.vm.ToValue(value)
		}
		if node.Data == "textarea" {
			return r.vm.ToValue(node.InputControlValue())
		}
		if node.HasAttribute("value") {
			return r.vm.ToValue(node.GetAttribute("value"))
		}
		return r.vm.ToValue("")
	})
	_ = doc.Set("__setValue__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		v := call.Arguments[1].String()
		node := r.nodeRegistry[nid]
		if node == nil {
			return goja.Undefined()
		}
		if node.Data == "input" && strings.EqualFold(inputType(node), "file") {
			if v != "" {
				panic(r.domError("InvalidStateError", "The value of a file input can only be set to the empty string."))
			}
			r.clearInputFiles(node)
			return goja.Undefined()
		}
		if node.Data == "input" && dom.InputValueMode(inputType(node)) {
			before := node.InputControlValue()
			node.SetInputControlValue(r.sanitizeInputValue(node, v), true)
			node.ValueChangedByUser = false
			if before != node.InputControlValue() {
				r.resetTextSelectionAfterValueSet(node, node.InputControlValue())
			}
			r.RefreshInputPatternMismatch(node)
			if before != node.InputControlValue() {
				r.notifyMutation()
			}
			return goja.Undefined()
		}
		if node.Data == "textarea" {
			before := node.InputControlValue()
			node.SetInputControlValue(strings.ReplaceAll(v, "\r", ""), true)
			node.ValueChangedByUser = false
			if before != node.InputControlValue() {
				r.resetTextSelectionAfterValueSet(node, node.InputControlValue())
			}
			if before != node.InputControlValue() {
				r.notifyMutation()
			}
			return goja.Undefined()
		}
		before, hadValue := node.GetAttribute("value"), node.HasAttribute("value")
		node.SetAttribute("value", v)
		r.RefreshInputPatternMismatch(node)
		if !hadValue || before != v {
			r.notifyMutation()
		}
		return goja.Undefined()
	})
	_ = doc.Set("__getDialogOpen__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return r.vm.ToValue(false)
		}
		return r.vm.ToValue(node.HasAttribute("open"))
	})
	_ = doc.Set("__setDialogOpen__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		open := call.Arguments[1].ToBoolean()
		node := r.nodeRegistry[nid]
		if node == nil {
			return goja.Undefined()
		}
		if open {
			node.SetAttribute("open", "")
		} else {
			node.RemoveAttribute("open")
			node.IsModal = false
			node.MarkStyleDirty()
		}
		r.notifyMutation()
		return goja.Undefined()
	})
	_ = doc.Set("__getDialogClosedBy__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return r.vm.ToValue("none")
		}
		if node.HasAttribute("closedby") {
			switch strings.ToLower(node.GetAttribute("closedby")) {
			case "any":
				return r.vm.ToValue("any")
			case "closerequest":
				return r.vm.ToValue("closerequest")
			case "none":
				return r.vm.ToValue("none")
			}
		}
		if node.HasAttribute("open") && node.IsModal {
			return r.vm.ToValue("closerequest")
		}
		return r.vm.ToValue("none")
	})
	_ = doc.Set("__setDialogClosedBy__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return goja.Undefined()
		}
		node.SetAttribute("closedby", call.Arguments[1].String())
		r.notifyMutation()
		return goja.Undefined()
	})
	_ = doc.Set("__getDialogReturnValue__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(node.ReturnValue)
	})
	_ = doc.Set("__setDialogReturnValue__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		v := call.Arguments[1].String()
		node := r.nodeRegistry[nid]
		if node == nil {
			return goja.Undefined()
		}
		node.ReturnValue = v
		return goja.Undefined()
	})
	_ = doc.Set("__getPopover__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil || !node.HasAttribute("popover") {
			return goja.Null()
		}
		val := node.GetAttribute("popover")
		if val == "" || strings.EqualFold(val, "auto") {
			return r.vm.ToValue("auto")
		}
		if strings.EqualFold(val, "manual") {
			return r.vm.ToValue("manual")
		}
		return r.vm.ToValue(val)
	})
	_ = doc.Set("__setPopover__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return goja.Undefined()
		}
		if len(call.Arguments) < 2 || goja.IsNull(call.Arguments[1]) || goja.IsUndefined(call.Arguments[1]) {
			r.preparePopoverAttributeChange(node, "popover", "", false)
			r.setReflectedAttribute(node, "popover", "", false)
			node.IsPopoverOpen = false
		} else {
			r.preparePopoverAttributeChange(node, "popover", call.Arguments[1].String(), true)
			r.setReflectedAttribute(node, "popover", call.Arguments[1].String(), true)
		}
		r.notifyMutation()
		return goja.Undefined()
	})
	_ = doc.Set("__getId__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil {
			return r.vm.ToValue("")
		}
		return r.wtf8StringValue(node.GetAttribute("id"))
	})
	_ = doc.Set("__setId__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		v := jsValueWTF8(call.Arguments[1])
		node := r.nodeRegistry[nid]
		if node == nil {
			return goja.Undefined()
		}
		node.SetAttribute("id", v)
		r.notifyMutation()
		return goja.Undefined()
	})
	r.installMediaBridge(doc)
	_ = doc.Set("__datasetSupported__", func(call goja.FunctionCall) goja.Value {
		node := r.nodeRegistry[int(call.Argument(0).ToInteger())]
		return r.vm.ToValue(node != nil && node.Element() &&
			(node.Namespace == dom.NSHTML || node.Namespace == dom.NSSVG || node.Namespace == dom.NSMathML))
	})
	_ = doc.Set("__getDataset__", func(call goja.FunctionCall) goja.Value {
		nid := int(call.Arguments[0].ToInteger())
		node := r.nodeRegistry[nid]
		m := r.vm.NewObject()
		if node == nil || !node.Element() {
			return m
		}
		for _, a := range node.Attr {
			if a.Namespace != dom.NSHTML || a.NamespaceURI != "" {
				continue
			}
			key, ok := datasetKey(strings.ToLower(a.Name))
			if !ok {
				continue
			}
			attrName := a.Name
			getter := r.vm.ToValue(func(goja.FunctionCall) goja.Value {
				cur := r.nodeRegistry[nid]
				if cur == nil {
					return goja.Undefined()
				}
				v, _ := cur.GetAttributeNS("", attrName)
				return r.vm.ToValue(v)
			})
			setter := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
				cur := r.nodeRegistry[nid]
				if cur == nil {
					return goja.Undefined()
				}
				var v string
				if len(call.Arguments) > 0 && call.Arguments[0] != nil {
					v = call.Arguments[0].String()
				}
				r.setDatasetAttribute(cur, attrName, v)
				return goja.Undefined()
			})
			_ = m.DefineAccessorProperty(key, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		_ = m.DefineDataProperty("__nid__", r.vm.ToValue(nid), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
		return m
	})
	_ = doc.Set("__getDatasetAttr__", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			return goja.Null()
		}
		node := r.nodeRegistry[int(call.Arguments[0].ToInteger())]
		if node == nil || !node.Element() {
			return goja.Null()
		}
		attr := call.Arguments[1].String()
		for _, a := range node.Attr {
			if a.Namespace == dom.NSHTML && a.NamespaceURI == "" && strings.EqualFold(a.Name, attr) {
				return r.vm.ToValue(a.Value)
			}
		}
		return goja.Null()
	})
	_ = doc.Set("__deleteDatasetAttr__", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			return goja.Undefined()
		}
		node := r.nodeRegistry[int(call.Arguments[0].ToInteger())]
		if node == nil || !node.Element() {
			return goja.Undefined()
		}
		attr := call.Arguments[1].String()
		r.deleteDatasetAttribute(node, attr)
		return goja.Undefined()
	})
	_ = doc.Set("__setDatasetAttr__", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 4 {
			return goja.Undefined()
		}
		target, _ := call.Arguments[0].(*goja.Object)
		nid := int(call.Arguments[1].ToInteger())
		node := r.nodeRegistry[nid]
		if node == nil || !node.Element() || target == nil {
			return goja.Undefined()
		}
		attr, v := call.Arguments[2].String(), call.Arguments[3].String()
		r.setDatasetAttribute(node, attr, v)
		if key, ok := datasetKey(strings.ToLower(attr)); ok {
			attrName := attr
			getter := r.vm.ToValue(func(goja.FunctionCall) goja.Value {
				if cur := r.nodeRegistry[nid]; cur != nil {
					v, _ := cur.GetAttributeNS("", attrName)
					return r.vm.ToValue(v)
				}
				return goja.Undefined()
			})
			setter := r.vm.ToValue(func(setCall goja.FunctionCall) goja.Value {
				cur := r.nodeRegistry[nid]
				if cur == nil {
					return goja.Undefined()
				}
				var sv string
				if len(setCall.Arguments) > 0 && setCall.Arguments[0] != nil {
					sv = setCall.Arguments[0].String()
				}
				r.setDatasetAttribute(cur, attrName, sv)
				return goja.Undefined()
			})
			_ = target.DefineAccessorProperty(key, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		return goja.Undefined()
	})

	_ = doc.DefineAccessorProperty("body", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.wrapNode(r.currentDocumentBody())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = doc.DefineAccessorProperty("documentElement", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.wrapNode(r.currentDocumentElement())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = doc.DefineAccessorProperty("head", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.wrapNode(r.currentDocumentChild("head"))
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = doc.DefineAccessorProperty("doctype", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.wrapNode(r.currentDocumentDoctype())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = doc.DefineAccessorProperty("dir", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if r.domDoc == nil || r.domDoc.HTML == nil {
			return r.vm.ToValue("")
		}
		value := strings.ToLower(r.domDoc.HTML.GetAttribute("dir"))
		if value == "ltr" || value == "rtl" || value == "auto" {
			return r.vm.ToValue(value)
		}
		return r.vm.ToValue("")
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if r.domDoc != nil && r.domDoc.HTML != nil {
			r.domDoc.HTML.SetAttribute("dir", call.Argument(0).String())
			r.notifyMutation()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = doc.Set("__getActiveElement__", func(goja.FunctionCall) goja.Value {
		var active *dom.Node
		if r.opts.ActiveElement != nil {
			active = r.opts.ActiveElement()
		}
		if active != nil && !active.IsConnected() {
			active = nil
		}
		if active == nil && r.domDoc != nil {
			active = r.domDoc.Body
			if active == nil {
				active = r.domDoc.HTML
			}
		}
		return r.wrapNode(retargetDocumentActiveElement(active))
	})
	_ = r.vm.Set("__document__", doc)
	_, _ = r.vm.RunString(`Object.defineProperty(__document__, 'activeElement', {
		get: function() { return document.__getActiveElement__(); },
		configurable: true,
		enumerable: true
	});`)
	_ = r.vm.Set("__document__", nil)

	_ = doc.Set("__getShadowRoot__", func(call goja.FunctionCall) goja.Value {
		return r.jsGetShadowRoot(call)
	})

	r.installTreeWalkerAPI(doc)
	r.installInitialWindowNamedProperties()
	if r.domDoc != nil {
		var visit func(*dom.Node)
		visit = func(n *dom.Node) {
			if n == nil {
				return
			}
			for _, attr := range n.Attr {
				if attr.Namespace == dom.NSHTML && attr.NamespaceURI == "" {
					r.syncEventHandlerContentAttribute(n, attr.Name, attr.Value, true)
				}
			}
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				visit(child)
			}
		}
		visit(&r.domDoc.Node)
	}
	r.installWindowFrameProperties()
	r.installDocumentNamedProperties(doc, docNID)
	r.initializeSlotTracking()
}

func (r *Runtime) wrapNode(node *dom.Node) goja.Value {
	if node == nil {
		return goja.Null()
	}
	if node.Type != dom.NodeDocument {
		if owner := r.runtimeForNodeCreation(node); owner != nil && owner != r {
			if source, ok := owner.wrapNodeLocal(node).(*goja.Object); ok {
				return r.importChildNode(owner, source, node, make(map[*goja.Object]*goja.Object), 0)
			}
		}
	}
	return r.wrapNodeLocal(node)
}

func (r *Runtime) runtimeForNodeCreation(node *dom.Node) *Runtime {
	if node == nil {
		return nil
	}
	candidates := []*dom.Document{node.CreationDoc, node.Doc}
	if node.TemplateHost != nil {
		candidates = append(candidates, node.TemplateHost.CreationDoc, node.TemplateHost.Doc)
	}
	root := r.realmRoot()
	if root == nil {
		return nil
	}
	for _, doc := range candidates {
		if doc != nil {
			if owner := root.runtimeForDocument(doc); owner != nil {
				return owner
			}
		}
	}
	return nil
}

func (r *Runtime) wrapNodeLocal(node *dom.Node) goja.Value {
	if node == nil {
		return goja.Null()
	}
	if r.wrapCache == nil {
		r.wrapCache = make(map[*dom.Node]int)
	}
	if nid, ok := r.wrapCache[node]; ok {
		if obj := r.nodeWrappers[nid]; obj != nil {
			if node.Element() && ((node.Doc != nil && node.Doc != r.domDoc) || (node.CreationDoc != nil && node.CreationDoc != r.domDoc)) {
				_, upgraded := r.customElementInstances[node]
				constructing := false
				for _, current := range r.customConstructionNodes {
					if current == node {
						constructing = true
						break
					}
				}
				if !upgraded && !constructing && !r.isFailedCustomElement(node) {
					if prototype := r.protoForNode(node); prototype != nil && obj.Prototype() != prototype {
						_ = obj.SetPrototype(prototype)
					}
				}
			}
			return obj
		}
	}
	nid := r.nextNID
	r.nextNID++
	r.nodeRegistry[nid] = node
	r.wrapCache[node] = nid

	obj := r.vm.NewObject()
	_ = obj.Set("__nid__", nid)
	r.nodeWrappers[nid] = obj
	_ = obj.Set("nodeType", domNodeType(node.Type))
	if node.Type == dom.NodeDoctype {
		name := node.DoctypeName
		if name == "" {
			parts := strings.Fields(node.DataContent)
			if len(parts) > 0 {
				name = parts[0]
			}
		}
		_ = obj.Set("name", name)
		_ = obj.Set("publicId", node.PublicID)
		_ = obj.Set("systemId", node.SystemID)
	}

	_ = obj.SetPrototype(r.protoForNode(node))

	if node.Element() {
		if node.Data == "input" {
			r.defineCheckedAccessor(obj)
			r.defineValueAccessor(obj)
		}
		if node.Data == "video" || node.Data == "audio" {
			r.defineMediaAccessors(obj)
		}
		if node.Data == "dialog" {
			r.defineDialogElement(obj, node)
		}
		r.definePopoverTargetAccessor(obj, node)
	}
	if node.Element() && node.Namespace == dom.NSHTML && node.Data == "form" {
		obj = r.newHTMLFormElementProxy(obj, node)
		r.nodeWrappers[nid] = obj
	} else if node.Element() && node.Namespace == dom.NSHTML && node.Data == "select" {
		obj = r.newHTMLSelectElementProxy(obj, node)
		r.nodeWrappers[nid] = obj
	}

	return obj
}

func (r *Runtime) defineCheckedAccessor(obj *goja.Object) {
	_ = r.vm.Set("__chkTarget__", obj)
	_, _ = r.vm.RunString(`
		Object.defineProperty(__chkTarget__, 'checked', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return false;
				return document.__getChecked__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setChecked__(nid, !!v);
			},
			configurable: true,
			enumerable: true
		});
	`)
	_ = r.vm.Set("__chkTarget__", nil)
}

func (r *Runtime) defineValueAccessor(obj *goja.Object) {
	_ = r.vm.Set("__valTarget__", obj)
	_, _ = r.vm.RunString(`
		Object.defineProperty(__valTarget__, 'value', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return '';
				return document.__getValue__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setValue__(nid, v === null ? '' : String(v));
			},
			configurable: true,
			enumerable: true
		});
	`)
	_ = r.vm.Set("__valTarget__", nil)
}

func (r *Runtime) defineDialogElement(obj *goja.Object, node *dom.Node) {
	_ = obj.Set("show", func(call goja.FunctionCall) goja.Value {
		if node.HasAttribute("open") {
			return goja.Undefined()
		}
		r.saveDialogFocus(node)
		node.SetAttribute("open", "")
		node.IsModal = false
		node.MarkStyleDirty()
		r.focusDialogInitialTarget(node, false)
		r.notifyMutation()
		return goja.Undefined()
	})

	_ = obj.Set("showModal", func(call goja.FunctionCall) goja.Value {
		if !node.IsConnected() {
			panic(r.domError("InvalidStateError", "The dialog is not connected"))
		}
		if node.HasAttribute("open") {
			panic(r.domError("InvalidStateError", "The dialog is already open"))
		}
		r.closeAllAutoAndHintPopovers()
		r.saveDialogFocus(node)
		node.SetAttribute("open", "")
		node.IsModal = true
		node.MarkStyleDirty()
		r.focusDialogInitialTarget(node, true)
		r.notifyMutation()
		return goja.Undefined()
	})

	_ = obj.Set("close", func(call goja.FunctionCall) goja.Value {
		if !node.HasAttribute("open") {
			return goja.Undefined()
		}
		wasOpenWithFocus := r.hasDialogFocusReturn(node)
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
			node.ReturnValue = call.Arguments[0].String()
		}
		node.RemoveAttribute("open")
		node.IsModal = false
		node.MarkStyleDirty()
		if wasOpenWithFocus {
			r.RestoreDialogFocus(node)
		}
		r.QueueTask(func() {
			dom.DispatchEvent(node, dom.NewTrustedEvent("close", false, false))
		})
		r.notifyMutation()
		return goja.Undefined()
	})

	_ = obj.Set("requestClose", func(call goja.FunctionCall) goja.Value {
		if !node.HasAttribute("open") {
			return goja.Undefined()
		}
		if !dom.DispatchEvent(node, dom.NewTrustedEvent("cancel", false, true)) {
			return goja.Undefined()
		}
		wasOpenWithFocus := r.hasDialogFocusReturn(node)
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
			node.ReturnValue = call.Arguments[0].String()
		}
		node.RemoveAttribute("open")
		node.IsModal = false
		node.MarkStyleDirty()
		if wasOpenWithFocus {
			r.RestoreDialogFocus(node)
		}
		r.QueueTask(func() {
			dom.DispatchEvent(node, dom.NewTrustedEvent("close", false, false))
		})
		r.notifyMutation()
		return goja.Undefined()
	})

	_ = r.vm.Set("__dlgTarget__", obj)
	_, _ = r.vm.RunString(`
		Object.defineProperty(__dlgTarget__, 'open', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return false;
				return document.__getDialogOpen__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setDialogOpen__(nid, !!v);
			},
			configurable: true,
			enumerable: true
		});
		Object.defineProperty(__dlgTarget__, 'returnValue', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return '';
				return document.__getDialogReturnValue__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setDialogReturnValue__(nid, String(v));
			},
			configurable: true,
			enumerable: true
		});
		Object.defineProperty(__dlgTarget__, 'closedBy', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return 'none';
				return document.__getDialogClosedBy__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setDialogClosedBy__(nid, String(v));
			},
			configurable: true,
			enumerable: true
		});
	`)
	_ = r.vm.Set("__dlgTarget__", nil)
}

func (r *Runtime) focusDialogInitialTarget(dialog *dom.Node, modal bool) {
	if r == nil || dialog == nil || r.opts.OnFocusChange == nil {
		return
	}
	if dialog.HasAttribute("inert") {
		if modal && r.domDoc != nil && r.domDoc.Body != nil {
			r.opts.OnFocusChange(r.domDoc.Body, true)
		}
		return
	}
	var autofocus, firstTabbable *dom.Node
	var walk func(*dom.Node)
	walk = func(parent *dom.Node) {
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if child.Element() && child.Data == "dialog" {
				continue
			}
			if child.Element() {
				if autofocus == nil && child.HasAttribute("autofocus") && dialogFocusCandidate(child, true) {
					autofocus = child
				}
				if firstTabbable == nil && dialogFocusCandidate(child, false) {
					firstTabbable = child
				}
			}
			walk(child)
		}
	}
	walk(dialog)
	target := autofocus
	if dialog.HasAttribute("autofocus") {
		target = dialog
	}
	if target == nil {
		target = firstTabbable
	}
	if target == nil {
		target = dialog
	}
	if target != nil {
		r.opts.OnFocusChange(target, true)
	}
}

func (r *Runtime) RestoreDialogFocus(dialog *dom.Node) {
	if r == nil || dialog == nil || r.opts.OnFocusChange == nil || !r.hasDialogFocusReturn(dialog) {
		return
	}
	previous, _ := r.TakeDialogFocusReturn(dialog)
	if previous == nil || !previous.IsConnected() {
		if r.domDoc != nil {
			previous = r.domDoc.Body
			if previous == nil {
				previous = r.domDoc.HTML
			}
		}
	}
	if previous != nil {
		if r.opts.OnFocusRestore != nil {
			r.opts.OnFocusRestore(previous)
		} else {
			r.opts.OnFocusChange(previous, true)
		}
	}
}

func (r *Runtime) TakeDialogFocusReturn(dialog *dom.Node) (*dom.Node, bool) {
	if r == nil || dialog == nil {
		return nil, false
	}
	previous, exists := r.dialogFocusReturn[dialog]
	delete(r.dialogFocusReturn, dialog)
	return previous, exists
}

func (r *Runtime) saveDialogFocus(dialog *dom.Node) {
	if r == nil || dialog == nil {
		return
	}
	if r.dialogFocusReturn == nil {
		r.dialogFocusReturn = make(map[*dom.Node]*dom.Node)
	}
	var previous *dom.Node
	if r.opts.ActiveElement != nil {
		previous = r.opts.ActiveElement()
	}
	r.dialogFocusReturn[dialog] = previous
}

func (r *Runtime) hasDialogFocusReturn(dialog *dom.Node) bool {
	if r == nil || dialog == nil {
		return false
	}
	_, exists := r.dialogFocusReturn[dialog]
	return exists
}

func (r *Runtime) AutofocusDocument() bool {
	if r == nil || r.domDoc == nil || r.opts.OnFocusChange == nil {
		return false
	}
	if r.opts.ActiveElement != nil {
		active := r.opts.ActiveElement()
		if active != nil && active != r.domDoc.Body && active != r.domDoc.HTML {
			return false
		}
	}
	var target *dom.Node
	var walk func(*dom.Node)
	walk = func(parent *dom.Node) {
		for child := parent.FirstChild; child != nil && target == nil; child = child.NextSibling {
			if child.Element() && child.HasAttribute("autofocus") && dialogFocusCandidate(child, true) {
				target = child
				return
			}
			walk(child)
		}
	}
	walk(&r.domDoc.Node)
	if target == nil {
		return false
	}
	r.opts.OnFocusChange(target, true)
	return true
}

func dialogFocusCandidate(node *dom.Node, allowNegativeTabIndex bool) bool {
	if node == nil || !node.Element() || dom.IsFormControlDisabled(node) || node.HasAttribute("disabled") || node.HasAttribute("hidden") {
		return false
	}
	for ancestor := node; ancestor != nil; ancestor = ancestor.Parent {
		if ancestor.HasAttribute("inert") {
			return false
		}
	}
	if node.HasAttribute("tabindex") {
		tabIndex, err := strconv.Atoi(strings.TrimSpace(node.GetAttribute("tabindex")))
		return err == nil && (allowNegativeTabIndex || tabIndex >= 0)
	}
	switch node.Data {
	case "input":
		return !strings.EqualFold(node.GetAttribute("type"), "hidden")
	case "textarea", "select", "button", "summary":
		return true
	case "a", "area":
		return node.HasAttribute("href")
	default:
		return dom.IsContentEditable(node)
	}
}

func (r *Runtime) definePopoverTargetAccessor(obj *goja.Object, node *dom.Node) {
	if node.Data == "button" || node.Data == "input" {
		_ = obj.DefineAccessorProperty("popoverTargetElement", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
			id := node.GetAttribute("popovertarget")
			if id == "" {
				return goja.Null()
			}
			target := r.popoverTargetForInvoker(node, id)
			if target == nil {
				return goja.Null()
			}
			return r.wrapNode(target)
		}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 || goja.IsNull(call.Argument(0)) || goja.IsUndefined(call.Argument(0)) {
				if node.HasAttribute("popovertarget") {
					node.RemoveAttribute("popovertarget")
					r.notifyMutation()
				}
				return goja.Undefined()
			}
			target := r.getNode(call.Argument(0))
			if target == nil || !target.Element() {
				panic(r.vm.NewTypeError("popoverTargetElement must be an Element or null"))
			}
			id := target.GetAttribute("id")
			if id == "" {
				panic(r.domError("NotFoundError", "The popover target element must have an id."))
			}
			node.SetAttribute("popovertarget", id)
			r.notifyMutation()
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
}

func (r *Runtime) installPopoverMethods() {
	if r.elementProto == nil {
		return
	}
	_ = r.elementProto.Set("showPopover", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !node.HasAttribute("popover") {
			panic(r.domError("NotSupportedError", "The element does not have a valid popover attribute."))
		}
		if !r.isFullyActiveDocument(node.Doc) {
			panic(r.domError("InvalidStateError", "The popover's document is not fully active."))
		}
		if r.popoverTransitions[node] {
			panic(r.domError("InvalidStateError", "The popover is already being shown or hidden."))
		}
		if node.IsPopoverOpen {
			panic(r.vm.NewTypeError("Failed to execute 'showPopover' on 'HTMLElement': The popover is already open."))
		}
		var source *dom.Node
		if len(call.Arguments) > 0 && !goja.IsNull(call.Argument(0)) && !goja.IsUndefined(call.Argument(0)) {
			options := call.Argument(0).ToObject(r.vm)
			source, _ = r.popoverSourceOption(options)
		}
		if source != nil {
			if r.popoverInvokers == nil {
				r.popoverInvokers = make(map[*dom.Node]*dom.Node)
			}
			r.popoverInvokers[node] = source
		}
		doc := node.Doc
		if !r.setPopoverOpenFrom(node, true, source) {
			if source != nil {
				delete(r.popoverInvokers, node)
			}
			if !node.IsConnected() || node.Doc != doc || !node.HasAttribute("popover") {
				panic(r.domError("InvalidStateError", "The popover is no longer valid to show."))
			}
		}
		return goja.Undefined()
	})

	_ = r.elementProto.Set("hidePopover", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !node.HasAttribute("popover") {
			panic(r.domError("NotSupportedError", "The element does not have a valid popover attribute."))
		}
		if !node.IsPopoverOpen {
			return goja.Undefined()
		}
		r.setPopoverOpen(node, false)
		return goja.Undefined()
	})

	_ = r.elementProto.Set("togglePopover", func(call goja.FunctionCall) goja.Value {
		node := r.getNode(call.This)
		if node == nil {
			panic(r.vm.NewTypeError("Illegal invocation"))
		}
		if !node.HasAttribute("popover") {
			panic(r.domError("NotSupportedError", "The element does not have a valid popover attribute."))
		}
		if !node.IsConnected() {
			panic(r.domError("InvalidStateError", "The element is not connected."))
		}
		var force *bool
		var source *dom.Node
		hasSource := false
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
			arg := call.Arguments[0]
			if _, ok := arg.Export().(bool); ok {
				b := arg.ToBoolean()
				force = &b
			} else if options, ok := arg.(*goja.Object); ok {
				if value := options.Get("force"); value != nil && !goja.IsUndefined(value) {
					b := value.ToBoolean()
					force = &b
				}
				source, hasSource = r.popoverSourceOption(options)
			} else {
				b := arg.ToBoolean()
				force = &b
			}
		}
		if !node.IsPopoverOpen && !r.isFullyActiveDocument(node.Doc) {
			panic(r.domError("InvalidStateError", "The popover's document is not fully active."))
		}
		if force != nil {
			if *force && !node.IsPopoverOpen {
				if hasSource {
					if r.popoverInvokers == nil {
						r.popoverInvokers = make(map[*dom.Node]*dom.Node)
					}
					r.popoverInvokers[node] = source
				}
				r.setPopoverOpenFrom(node, true, source)
			} else if !*force && node.IsPopoverOpen {
				r.setPopoverOpen(node, false)
			}
			return r.vm.ToValue(node.IsPopoverOpen)
		}
		if node.IsPopoverOpen {
			r.setPopoverOpen(node, false)
		} else {
			if hasSource {
				if r.popoverInvokers == nil {
					r.popoverInvokers = make(map[*dom.Node]*dom.Node)
				}
				r.popoverInvokers[node] = source
			}
			r.setPopoverOpenFrom(node, true, source)
		}
		return r.vm.ToValue(node.IsPopoverOpen)
	})

	_ = r.vm.Set("__popoverTarget__", r.elementProto)
	_, _ = r.vm.RunString(`
		Object.defineProperty(__popoverTarget__, 'popover', {
			get: function() {
				var nid = this.__nid__;
				if (nid === undefined) return null;
				return document.__getPopover__(nid);
			},
			set: function(v) {
				var nid = this.__nid__;
				if (nid === undefined) return;
				document.__setPopover__(nid, v === null || v === undefined ? null : String(v));
			},
			configurable: true,
			enumerable: true
		});
	`)
	_ = r.vm.Set("__popoverTarget__", nil)
}

func (r *Runtime) popoverSourceOption(options *goja.Object) (*dom.Node, bool) {
	if options == nil {
		return nil, false
	}
	value := options.Get("source")
	if value == nil || goja.IsUndefined(value) {
		return nil, false
	}
	if goja.IsNull(value) {
		panic(r.vm.NewTypeError("The source option must be an Element"))
	}
	node := r.getNode(value)
	if node == nil || !node.Element() {
		panic(r.vm.NewTypeError("The source option must be an Element"))
	}
	return node, true
}

func (r *Runtime) closeOpenAutoPopovers(except *dom.Node) {
	closing := r.popoversToClose(except)
	for _, popover := range closing {
		if r.popoverTransitions[popover] {
			panic(r.domError("InvalidStateError", "The popover is already being shown or hidden."))
		}
	}
	for i := len(closing) - 1; i >= 0; i-- {
		r.setPopoverOpen(closing[i], false)
	}
}

func (r *Runtime) jsInsertAdjacentHTML(call goja.FunctionCall) goja.Value {
	thisObj := call.This.ToObject(r.vm)
	nidVal := thisObj.Get("__nid__")
	if nidVal == nil || goja.IsUndefined(nidVal) {
		return goja.Undefined()
	}
	nid := int(nidVal.ToInteger())
	node := r.nodeRegistry[nid]
	if node == nil {
		return goja.Undefined()
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'insertAdjacentHTML': 2 arguments required"))
	}
	position := strings.ToLower(call.Arguments[0].String())
	switch position {
	case "beforebegin", "afterbegin", "beforeend", "afterend":
	default:
		panic(r.domError("SyntaxError", "The position provided is not a valid position."))
	}
	if (position == "beforebegin" || position == "afterend") &&
		(node.Parent == nil || node.Parent.Type == dom.NodeDocument) {
		panic(r.domError("NoModificationAllowedError", "The element has no modifiable parent."))
	}
	html := call.Arguments[1].String()
	if html == "" {
		return goja.Undefined()
	}

	parseContext := node
	if position == "beforebegin" || position == "afterend" {
		parseContext = node.Parent
	}
	if parseContext != nil && parseContext.Element() && parseContext.Namespace == dom.NSHTML && parseContext.Data == "html" {
		htmlRootContext := *parseContext
		htmlRootContext.Data = "body"
		parseContext = &htmlRootContext
	}
	limits := dom.ParseLimits{
		Nodes: 1024, Depth: 32, Attributes: 256, AttributeBytes: 4096,
	}
	var parsed *dom.Node
	var err error
	if parseContext != nil && parseContext.Doc != nil && parseContext.Doc.IsXML {
		parsed, err = ParseXMLFragmentBounded(parseContext, html, limits)
	} else {
		parsed, err = dom.ParseFragmentBounded(parseContext, html, limits)
	}
	if err != nil {
		if parseContext != nil && parseContext.Doc != nil && parseContext.Doc.IsXML {
			panic(r.domError("SyntaxError", "The XML fragment could not be parsed"))
		}
		return goja.Undefined()
	}
	markParsedScriptsStarted(parsed)

	var children []*dom.Node
	for c := parsed.FirstChild; c != nil; c = c.NextSibling {
		children = append(children, c)
	}

	var parent *dom.Node
	var insertChild func(child *dom.Node)
	switch position {
	case "beforebegin":
		if node.Parent == nil {
			return goja.Undefined()
		}
		parent = node.Parent
		insertChild = func(c *dom.Node) { parent.InsertBefore(c, node) }
	case "afterbegin":
		parent = node
		if node.IsHTMLTemplate() {
			parent = node.TemplateContent()
		}
		ref := node.FirstChild
		if node.IsHTMLTemplate() {
			ref = parent.FirstChild
		}
		insertChild = func(c *dom.Node) { parent.InsertBefore(c, ref) }
	case "beforeend":
		parent = node
		if node.IsHTMLTemplate() {
			parent = node.TemplateContent()
		}
		insertChild = func(c *dom.Node) { parent.AppendChild(c) }
	case "afterend":
		if node.Parent == nil {
			return goja.Undefined()
		}
		parent = node.Parent
		ref := node.NextSibling
		insertChild = func(c *dom.Node) { parent.InsertBefore(c, ref) }
	}

	if insertChild != nil {
		oldDocuments := captureOwnerDocuments(children)
		wasConnected := captureConnectedState(children)
		r.admitInsert("insertAdjacentHTML", parent, children, func() {
			for _, c := range children {
				parsed.RemoveChild(c)
				insertChild(c)
			}
		})
		r.notifyDisconnected(children, wasConnected)
		r.notifyAdopted(children, oldDocuments)
		registryContext := node
		shadowRegistryContext := (*dom.ShadowRoot)(nil)
		if position == "beforebegin" || position == "afterend" {
			registryContext = parent
			if parent != nil && parent.ShadowRoot != nil && shadowRootContains(parent.ShadowRoot, node) {
				shadowRegistryContext = parent.ShadowRoot
			}
		}
		parseRegistry := (*CustomElementRegistry)(nil)
		preserveNullRegistry := true
		if shadowRegistryContext != nil {
			parseRegistry = r.customElementRegistryForShadowRoot(shadowRegistryContext)
			r.associateScopedRegistryWithDocument(parseRegistry, parent.Doc)
		} else if registryContext != nil && registryContext.IsHTMLTemplate() {
			preserveNullRegistry = false
		} else if registryContext != nil {
			parseRegistry = r.customElementRegistryForNode(registryContext)
			r.associateScopedRegistryWithDocument(parseRegistry, registryContext.Doc)
		}
		for _, child := range children {
			r.associateParsedSubtreeWithRegistry(child, parseRegistry, preserveNullRegistry)
		}
		for _, child := range children {
			r.activateInsertedSubtree(child)
		}
	}
	r.markRadioGroupsDirtyForNodes(children)
	r.notifyMutation()
	return goja.Undefined()
}

func (r *Runtime) jsInsertAdjacentElement(call goja.FunctionCall) goja.Value {
	target := r.getNode(call.This)
	if target == nil || !target.Element() {
		return goja.Null()
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'insertAdjacentElement': 2 arguments required"))
	}
	if call.Argument(0).String() == "" {
		panic(r.domError("SyntaxError", "The position provided is not a valid position."))
	}
	position := strings.ToLower(call.Argument(0).String())
	if position != "beforebegin" && position != "afterbegin" && position != "beforeend" && position != "afterend" {
		panic(r.domError("SyntaxError", "The position provided is not a valid position."))
	}
	element := r.getNode(call.Argument(1))
	if element == nil || !element.Element() {
		panic(r.vm.NewTypeError("The second argument must be an Element"))
	}
	var parent, reference *dom.Node
	switch position {
	case "beforebegin":
		parent = target.Parent
		reference = target
	case "afterbegin":
		parent = target
		reference = target.FirstChild
	case "beforeend":
		parent = target
	case "afterend":
		parent = target.Parent
		reference = target.NextSibling
	}
	if parent == nil {
		return goja.Null()
	}
	r.jsInsertBefore(goja.FunctionCall{
		This: r.wrapNode(parent),
		Arguments: []goja.Value{
			call.Argument(1),
			func() goja.Value {
				if reference == nil {
					return goja.Null()
				}
				return r.wrapNode(reference)
			}(),
		},
	})
	return call.Argument(1)
}

func (r *Runtime) jsInsertAdjacentText(call goja.FunctionCall) goja.Value {
	target := r.getNode(call.This)
	if target == nil || !target.Element() {
		return goja.Undefined()
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'insertAdjacentText': 2 arguments required"))
	}
	position := strings.ToLower(call.Argument(0).String())
	if position != "beforebegin" && position != "afterbegin" && position != "beforeend" && position != "afterend" {
		panic(r.domError("SyntaxError", "The position provided is not a valid position."))
	}
	doc := target.Doc
	if doc == nil {
		return goja.Undefined()
	}
	text := doc.NewText(call.Argument(1).String())
	var parent, reference *dom.Node
	switch position {
	case "beforebegin":
		parent = target.Parent
		reference = target
	case "afterbegin":
		parent = target
		reference = target.FirstChild
	case "beforeend":
		parent = target
	case "afterend":
		parent = target.Parent
		reference = target.NextSibling
	}
	if parent == nil {
		return goja.Undefined()
	}
	var ref goja.Value = goja.Null()
	if reference != nil {
		ref = r.wrapNode(reference)
	}
	r.jsInsertBefore(goja.FunctionCall{
		This:      r.wrapNode(parent),
		Arguments: []goja.Value{r.wrapNode(text), ref},
	})
	return goja.Undefined()
}

func (r *Runtime) jsPrepend(call goja.FunctionCall) goja.Value {
	thisObj := call.This.ToObject(r.vm)
	nidVal := thisObj.Get("__nid__")
	if nidVal == nil || goja.IsUndefined(nidVal) {
		return goja.Undefined()
	}
	node := r.nodeRegistry[int(nidVal.ToInteger())]
	if node == nil {
		return goja.Undefined()
	}
	type pending struct {
		kid    *dom.Node
		before *dom.Node
	}
	var plan []pending
	var kids []*dom.Node
	ref := node.FirstChild
	for _, arg := range call.Arguments {
		if kidNode := r.getNode(arg); kidNode != nil {
			if kidNode.DocumentFragment() {
				for c := kidNode.FirstChild; c != nil; c = c.NextSibling {
					plan = append(plan, pending{c, ref})
					kids = append(kids, c)
				}
				continue
			}
			if kidNode == ref {
				ref = kidNode.NextSibling
				continue
			}
			plan = append(plan, pending{kidNode, ref})
			kids = append(kids, kidNode)
			continue
		}
		textNode := node.Doc.NewText(arg.String())
		plan = append(plan, pending{textNode, ref})
		kids = append(kids, textNode)
	}
	r.requireNoAncestorInsertion(node, kids)
	r.validateParentNodeInsertion(node, kids, true)
	oldDocuments := captureOwnerDocuments(kids)
	wasConnected := captureConnectedState(kids)
	r.admitInsert("prepend", node, kids, func() {
		for _, p := range plan {
			node.InsertBefore(p.kid, p.before)
		}
	})
	r.markRadioGroupsDirtyForNodes(kids)
	r.notifyMutation()
	r.notifyDisconnected(kids, wasConnected)
	r.notifyAdopted(kids, oldDocuments)
	r.activateDOMInsertedSubtrees(kids)
	return goja.Undefined()
}

func (r *Runtime) jsAppend(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil {
		return goja.Undefined()
	}
	var kids []*dom.Node
	for _, arg := range call.Arguments {
		if kidNode := r.getNode(arg); kidNode != nil {
			if kidNode.DocumentFragment() {
				for c := kidNode.FirstChild; c != nil; c = c.NextSibling {
					kids = append(kids, c)
				}
				continue
			}
			kids = append(kids, kidNode)
			continue
		}
		kids = append(kids, node.Doc.NewText(arg.String()))
	}
	r.requireNoAncestorInsertion(node, kids)
	r.validateParentNodeInsertion(node, kids, false)
	oldDocuments := captureOwnerDocuments(kids)
	wasConnected := captureConnectedState(kids)
	removals := snapshotChildRemovals(kids)
	r.admitInsert("append", node, kids, func() {
		for _, k := range kids {
			node.AppendChild(k)
		}
	})
	r.queueInsertionMutation(node, kids, removals)
	r.markRadioGroupsDirtyForNodes(kids)
	r.notifyMutation()
	r.notifyDisconnected(kids, wasConnected)
	r.notifyAdopted(kids, oldDocuments)
	r.activateDOMInsertedSubtrees(kids)
	return goja.Undefined()
}

func datasetKey(attr string) (string, bool) {
	if !strings.HasPrefix(attr, "data-") || len(attr) < 5 {
		return "", false
	}
	rest := attr[5:]
	var sb strings.Builder
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		switch {
		case c >= 'A' && c <= 'Z':
			return "", false
		case c == '-' && i+1 < len(rest) && rest[i+1] >= 'a' && rest[i+1] <= 'z':
			i++
			sb.WriteByte(rest[i] - ('a' - 'A'))
		default:
			sb.WriteByte(c)
		}
	}
	return sb.String(), true
}

func datasetAttr(key string) string {
	var sb strings.Builder
	sb.WriteString("data-")
	for _, c := range key {
		if c >= 'A' && c <= 'Z' {
			sb.WriteByte('-')
			sb.WriteRune(c + ('a' - 'A'))
		} else {
			sb.WriteRune(c)
		}
	}
	return sb.String()
}

func (r *Runtime) getNode(v goja.Value) *dom.Node {
	if v == nil || goja.IsNull(v) || goja.IsUndefined(v) {
		return nil
	}
	obj, ok := v.(*goja.Object)
	if !ok {
		return nil
	}
	if node := r.iframeImportedChildNodes[obj]; node != nil {
		return node
	}
	if source := r.iframeImportedParentValues[obj]; source != nil {
		if source != obj {
			if node := r.iframeImportedChildNodes[source]; node != nil {
				return node
			}
			if sourceNID := source.Get("__nid__"); sourceNID != nil && !goja.IsUndefined(sourceNID) {
				if node := r.nodeRegistry[int(sourceNID.ToInteger())]; node != nil {
					return node
				}
			}
		}
	}
	nidVal := obj.Get("__nid__")
	if nidVal == nil || goja.IsUndefined(nidVal) {
		return nil
	}
	nid := int(nidVal.ToInteger())
	node := r.nodeRegistry[nid]
	return node
}

func (r *Runtime) jsAppendChild(call goja.FunctionCall) goja.Value {
	parentNode := r.getNode(call.This)
	if parentNode == nil {
		return goja.Undefined()
	}
	if len(call.Arguments) < 1 {
		panic(r.vm.NewTypeError("Failed to execute 'appendChild' on 'Node': 1 argument required"))
	}
	childNode := r.getNode(call.Arguments[0])
	_, childShadow := r.shadowRootFromValue(call.Arguments[0])
	if childNode == nil && childShadow == nil {
		panic(r.vm.NewTypeError("Failed to execute 'appendChild' on 'Node': parameter 1 is not of type 'Node'"))
	}
	r.requireContainerNode(parentNode, "appendChild")
	if shadow := childShadow; shadow != nil {
		var children []*dom.Node
		for child := shadow.FirstChild; child != nil; child = child.NextSibling {
			children = append(children, child)
		}
		r.requireNoAncestorInsertion(parentNode, children)
		for _, child := range children {
			r.preserveCustomElementRegistryForDetachedNode(child)
		}
		oldDocuments := captureOwnerDocuments(children)
		wasConnected := captureConnectedState(children)
		removals := snapshotChildRemovals(children)
		r.admitInsert("appendChild", parentNode, children, func() {
			for _, child := range children {
				unlinkShadowRootChild(shadow, child)
				parentNode.InsertNode(child, nil)
			}
		})
		r.queueInsertionMutation(parentNode, children, removals)
		r.markRadioGroupsDirtyForNodes(children)
		r.notifyMutation()
		r.notifyDisconnected(children, wasConnected)
		r.notifyAdopted(children, oldDocuments)
		r.activateDOMInsertedSubtrees(children)
		return call.Arguments[0]
	}
	insertedNodes := insertCharge(childNode)
	r.requireNoAncestorInsertion(parentNode, insertedNodes)
	for _, node := range insertedNodes {
		switch node.Type {
		case dom.NodeDocumentFragment, dom.NodeDoctype, dom.NodeElement, dom.NodeText, dom.NodeCDATASection, dom.NodeProcessingInstruction, dom.NodeComment:
		default:
			panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
		}
	}
	if parentNode.Type == dom.NodeDocument {
		moveSet := make(map[*dom.Node]struct{}, len(insertedNodes))
		for _, node := range insertedNodes {
			moveSet[node] = struct{}{}
		}
		prospective := make([]*dom.Node, 0, len(insertedNodes)+4)
		for child := parentNode.FirstChild; child != nil; child = child.NextSibling {
			if _, willMove := moveSet[child]; !willMove {
				prospective = append(prospective, child)
			}
		}
		prospective = append(prospective, insertedNodes...)
		r.validateReplaceChildren(parentNode, prospective)
	} else {
		for _, node := range insertedNodes {
			if node.Type == dom.NodeDoctype {
				panic(r.domError("HierarchyRequestError", "The node cannot be inserted at this position."))
			}
		}
	}
	connectedNodes := []*dom.Node{childNode}
	if childNode.DocumentFragment() {
		connectedNodes = childNode.ChildNodes()
	}
	oldDocuments := captureOwnerDocuments(connectedNodes)
	wasConnected := captureConnectedState(connectedNodes)
	removals := snapshotChildRemovals(insertedNodes)
	r.admitInsert("appendChild", parentNode, insertedNodes, func() {
		parentNode.InsertNode(childNode, nil)
	})
	r.queueInsertionMutation(parentNode, insertedNodes, removals)
	r.markRadioGroupsDirtyForNodes(connectedNodes)
	r.notifyMutation()
	r.notifyDisconnected(connectedNodes, wasConnected)
	r.notifyMovedSubtrees(connectedNodes, oldDocuments)
	r.activateDOMInsertedSubtrees(connectedNodes)
	if childNode.Element() && childNode.Data == "iframe" {
		r.queueIFrameLoad(childNode)
	}
	return call.Arguments[0]
}

func (r *Runtime) requireContainerNode(node *dom.Node, operation string) {
	if node != nil && (node.Type == dom.NodeDocument || node.Type == dom.NodeElement || node.Type == dom.NodeDocumentFragment) {
		return
	}
	panic(r.domError("HierarchyRequestError", "This node type cannot have children"))
}

func (r *Runtime) jsRemoveChild(call goja.FunctionCall) goja.Value {
	parent := r.getNode(call.This)
	if parent == nil || len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'removeChild' on 'Node': 1 argument required"))
	}
	child := r.getNode(call.Arguments[0])
	if child == nil {
		panic(r.vm.NewTypeError("Failed to execute 'removeChild' on 'Node': parameter 1 is not of type 'Node'"))
	}
	if child.Parent != parent {
		panic(r.domError("NotFoundError", "Failed to execute 'removeChild' on 'Node': the node to be removed is not a child of this node."))
	}
	wasLive := r.nodeIsLive(child)
	wasConnected := child.IsConnected()
	removal := snapshotChildRemovals([]*dom.Node{child})
	if r.hasLiveRanges() {
		r.adjustLiveRangesForNodeRemoval(parent, child, childIndex(parent, child))
	}
	parent.RemoveChild(child)
	for _, snapshot := range removal {
		r.queueMutationRecord(MutationRecord{Type: "childList", Target: parent, RemovedNodes: []*dom.Node{child}, PreviousSibling: snapshot.previous, NextSibling: snapshot.next})
	}
	r.markRadioGroupsDirtyForNodes([]*dom.Node{child})
	if wasLive {
		r.releaseNodes([]*dom.Node{child})
	}
	r.notifyMutation()
	if wasConnected {
		r.invokeDisconnectedCallbacks(child)
	}
	return r.wrapNode(child)
}

func newJSArray(vm *goja.Runtime, vals []goja.Value) *goja.Object {
	arr := vm.NewArray()
	for i, v := range vals {
		_ = arr.Set(fmt.Sprintf("%d", i), v)
	}
	return arr
}

func (r *Runtime) setupTimers() {
	setTimeout := func(callback goja.Value, delay goja.Value) int {
		ms := int64(0)
		if delay != nil && !goja.IsUndefined(delay) && !goja.IsNull(delay) {
			ms = delay.ToInteger()
		}
		if ms < 0 {
			ms = 0
		}
		nesting := r.timerNesting + 1
		if nesting > maxTimerNestingLevel && ms < nestedTimerMinDelayMS {
			ms = nestedTimerMinDelayMS
		}
		r.nextTimerID++
		id := r.nextTimerID
		r.timers[id] = &timer{
			id:         id,
			callback:   callback,
			interval:   time.Duration(ms) * time.Millisecond,
			nextFire:   time.Now().Add(time.Duration(ms) * time.Millisecond),
			repeat:     false,
			fromDefer:  r.inDeferScript,
			beforeLoad: r.readyState() != ReadyComplete,
			nesting:    nesting,
		}
		return id
	}

	setInterval := func(callback goja.Value, delay goja.Value) int {
		ms := int64(0)
		if delay != nil && !goja.IsUndefined(delay) && !goja.IsNull(delay) {
			ms = delay.ToInteger()
		}
		if ms < 1 {
			ms = 1
		}
		nesting := r.timerNesting + 1
		if nesting > maxTimerNestingLevel && ms < nestedTimerMinDelayMS {
			ms = nestedTimerMinDelayMS
		}
		r.nextTimerID++
		id := r.nextTimerID
		r.timers[id] = &timer{
			id:         id,
			callback:   callback,
			interval:   time.Duration(ms) * time.Millisecond,
			nextFire:   time.Now().Add(time.Duration(ms) * time.Millisecond),
			repeat:     true,
			fromDefer:  r.inDeferScript,
			beforeLoad: r.readyState() != ReadyComplete,
			nesting:    nesting,
		}
		return id
	}

	clearTimeout := func(id int) {
		delete(r.timers, id)
	}

	clearInterval := func(id int) {
		delete(r.timers, id)
	}

	_ = r.vm.Set("setTimeout", setTimeout)
	_ = r.vm.Set("setInterval", setInterval)
	_ = r.vm.Set("clearTimeout", clearTimeout)
	_ = r.vm.Set("clearInterval", clearInterval)

	win := r.vm.Get("window").(*goja.Object)
	_ = win.Set("setTimeout", setTimeout)
	_ = win.Set("setInterval", setInterval)
	_ = win.Set("clearTimeout", clearTimeout)
	_ = win.Set("clearInterval", clearInterval)
}

func (r *Runtime) QueueTask(callback func()) int {
	if r == nil || callback == nil {
		return 0
	}
	wrapped := r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		callback()
		return goja.Undefined()
	})
	r.nextTimerID++
	id := r.nextTimerID
	r.timers[id] = &timer{id: id, callback: wrapped, nextFire: time.Now()}
	return id
}

func (r *Runtime) runTimerCallback(next *timer) error {
	previous := r.timerNesting
	r.timerNesting = next.nesting
	defer func() { r.timerNesting = previous }()
	if fn, ok := goja.AssertFunction(next.callback); ok {
		_, err := r.callBounded(func() (goja.Value, error) { return fn(nil) })
		return err
	}
	return nil
}

func (r *Runtime) TickDeferredTimer() bool {
	var next *timer
	for _, candidate := range r.timers {
		if !candidate.fromDefer || time.Now().Before(candidate.nextFire) {
			continue
		}
		if next == nil || candidate.nextFire.Before(next.nextFire) ||
			(candidate.nextFire.Equal(next.nextFire) && candidate.id < next.id) {
			next = candidate
		}
	}
	if next == nil {
		return false
	}
	if next.repeat {
		next.nextFire = time.Now().Add(next.interval)
		next.fromDefer = false
	} else {
		delete(r.timers, next.id)
	}
	next.beforeLoad = false
	if err := r.runTimerCallback(next); err != nil {
		return true
	}
	_ = r.drainMicrotasks()
	return true
}

func (r *Runtime) Tick() bool {
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return false
	}
	r.drainPendingPerf()
	r.drainEventSources()
	r.DrainFetchCallbacks()
	r.DrainWSEvents()
	r.DrainWorkerMessages()
	r.DrainServiceWorkerEvents()
	r.DrainBroadcastEvents()
	r.DrainMessagePortEvents()
	if err := r.drainMicrotasks(); err != nil {
		return false
	}
	if r.mutations != r.slotLastFullScanMutations {
		r.slotFullRescanPending = true
		r.reconcileSlotChanges()
		_ = r.drainMicrotasks()
	}
	r.flushIFrameLoads()
	r.tickAsyncModules()
	if r.tickDynamicImports() {
		_ = r.drainMicrotasks()
		return true
	}
	if r.tickDynamicScripts() {
		return true
	}
	if r.tickDynamicLinks() {
		return true
	}
	if r.tickIFrameChildren() {
		return true
	}
	now := time.Now()
	var due []*timer
	for _, candidate := range r.timers {
		if now.Before(candidate.nextFire) {
			continue
		}
		due = append(due, candidate)
	}
	if len(due) == 0 {
		return false
	}
	slices.SortFunc(due, func(a, b *timer) int {
		if a.nextFire.Before(b.nextFire) {
			return -1
		}
		if b.nextFire.Before(a.nextFire) {
			return 1
		}
		switch {
		case a.id < b.id:
			return -1
		case a.id > b.id:
			return 1
		}
		return 0
	})
	for _, next := range due {
		if r.timers[next.id] != next {
			continue
		}
		if next.repeat {
			next.nextFire = now.Add(next.interval)
		} else {
			delete(r.timers, next.id)
		}
		next.beforeLoad = false
		if err := r.runTimerCallback(next); err != nil {
			return true
		}
		if err := r.drainMicrotasks(); err != nil {
			return true
		}
		r.flushIFrameLoads()
	}
	return true
}

func (r *Runtime) PendingLoadTimerDelay() (time.Duration, bool) {
	if r == nil {
		return 0, false
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return 0, false
	}
	var best time.Duration
	found := false
	consider := func(d time.Duration, ok bool) {
		if ok && (!found || d < best) {
			best, found = d, true
		}
	}
	for _, t := range r.timers {
		if t.beforeLoad {
			consider(time.Until(t.nextFire), true)
		}
	}
	r.eachIFrameChild(func(child *Runtime) bool {
		consider(child.PendingLoadTimerDelay())
		return false
	})
	return best, found
}

func (r *Runtime) eachIFrameChild(visit func(*Runtime) bool) {
	if len(r.iframeChildRuntimes) == 0 {
		return
	}
	var walk func(*dom.Node) bool
	walk = func(node *dom.Node) bool {
		if node == nil {
			return false
		}
		if node.Element() && node.Data == "iframe" {
			if child := r.iframeChildRuntimes[node]; child != nil && visit(child) {
				return true
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if walk(child) {
				return true
			}
		}
		return false
	}
	if r.domDoc != nil {
		walk(&r.domDoc.Node)
	}
}

func (r *Runtime) tickIFrameChildren() bool {
	work := false
	r.eachIFrameChild(func(child *Runtime) bool {
		if child.Tick() {
			work = true
			return true
		}
		return false
	})
	return work
}

func (r *Runtime) TickIFrameRAF(timestamp time.Time) {
	if r == nil {
		return
	}
	r.eachIFrameChild(func(child *Runtime) bool {
		if child.HasPendingRAF() {
			child.TickRAF(timestamp)
		}
		child.TickIFrameRAF(timestamp)
		return false
	})
}

func (r *Runtime) runClassicScript(src, sourceURL string, node *dom.Node) error {
	previous := r.currentScript
	r.currentScript = node
	defer func() { r.currentScript = previous }()
	return r.Run(src, sourceURL)
}

func (r *Runtime) Run(src, sourceURL string) error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return ErrClosed
	}
	r.mu.Unlock()

	if !r.admitScriptSource(len(src)) {
		return ErrTooLarge
	}

	timeout := r.opts.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}

	var fired atomic.Bool
	timer := time.AfterFunc(timeout, func() {
		fired.Store(true)
		r.vm.Interrupt(ErrInterrupted)
	})

	prog, err := goja.Compile(sourceURL, replaceGojaMaxCodePointEscape(rewriteDynamicImport(src)), false)
	if err != nil {
		timer.Stop()
		return r.mapError(err, sourceURL)
	}

	outermostScript := r.scriptExecutionDepth == 0
	var runErr error
	r.scriptExecutionDepth++
	func() {
		defer func() { r.scriptExecutionDepth-- }()
		defer func() {
			if rec := recover(); rec != nil {
				if perr, ok := scriptPanicError(rec); ok {
					runErr = perr
				} else {
					panic(rec)
				}
			}
		}()
		_, runErr = r.vm.RunProgram(prog)
	}()

	var drainErr error
	if outermostScript {
		previousScript := r.currentScript
		r.currentScript = nil
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					if perr, ok := scriptPanicError(rec); ok {
						drainErr = perr
					} else {
						panic(rec)
					}
				}
			}()
			drainErr = r.drainMicrotasks()
		}()
		r.currentScript = previousScript
	}
	timer.Stop()
	if runErr != nil {
		var ie *goja.InterruptedError
		if fired.Load() && errors.As(runErr, &ie) {
			r.timedOut.Store(true)
		}
		return r.mapError(runErr, sourceURL)
	}
	if drainErr != nil {
		var ie *goja.InterruptedError
		if fired.Load() && errors.As(drainErr, &ie) {
			r.timedOut.Store(true)
		}
		return drainErr
	}
	if r.parserWriteDepth == 0 {
		r.flushIFrameLoads()
	}

	return nil
}

func (r *Runtime) Evaluate(expr string) (string, error) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return "", ErrClosed
	}
	r.mu.Unlock()

	if !r.admitScriptSource(len(expr)) {
		return "", ErrTooLarge
	}

	timeout := r.opts.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}

	var fired atomic.Bool
	timer := time.AfterFunc(timeout, func() {
		fired.Store(true)
		r.vm.Interrupt(ErrInterrupted)
	})
	defer timer.Stop()

	prog, err := goja.Compile("eval", replaceGojaMaxCodePointEscape(expr), false)
	if err != nil {
		return "", r.mapError(err, "eval")
	}
	var val goja.Value
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				if perr, ok := scriptPanicError(rec); ok {
					err = perr
				} else {
					panic(rec)
				}
			}
		}()
		val, err = r.vm.RunProgram(prog)
		_ = r.drainMicrotasks()
	}()
	if err != nil {
		var ie *goja.InterruptedError
		if fired.Load() && errors.As(err, &ie) {
			r.timedOut.Store(true)
		}
		return "", r.mapError(err, "eval")
	}
	if val == nil || goja.IsUndefined(val) {
		return "undefined", nil
	}
	if goja.IsNull(val) {
		return "null", nil
	}
	return val.String(), nil
}

func scriptPanicError(rec interface{}) (error, bool) {
	switch v := rec.(type) {
	case *goja.Exception:
		return v, true
	case *goja.InterruptedError:
		return v, true
	case *goja.StackOverflowError:
		return v, true
	case *goja.Object:
		return errors.New(v.String()), true
	}
	return nil, false
}

func (r *Runtime) mapError(err error, sourceURL string) error {
	if err == nil {
		return nil
	}

	var gojaErr *goja.InterruptedError
	if errors.As(err, &gojaErr) {
		return ErrInterrupted
	}

	var exc *goja.Exception
	if errors.As(err, &exc) {
		msg := exc.String()
		line := extractLine(err.Error())
		return &Error{
			SourceURL: sourceURL,
			Line:      line,
			Message:   msg,
		}
	}

	line := extractLine(err.Error())
	return &Error{
		SourceURL: sourceURL,
		Line:      line,
		Message:   err.Error(),
	}
}

func extractLine(errMsg string) int {
	for i := 0; i < len(errMsg); i++ {
		if i+5 < len(errMsg) && errMsg[i:i+5] == "line " {
			j := i + 5
			for j < len(errMsg) && errMsg[j] >= '0' && errMsg[j] <= '9' {
				j++
			}
			if j > i+5 {
				if n, err := strconv.Atoi(errMsg[i+5 : j]); err == nil {
					return n
				}
			}
		}
	}
	return 1
}

func (r *Runtime) Global(name string) (Value, bool) {
	v := r.vm.Get(name)
	if v == nil || goja.IsUndefined(v) {
		return Value{}, false
	}
	return exportValue(v), true
}

func exportValue(v goja.Value) Value {
	if goja.IsNull(v) {
		return Value{Kind: KindNull}
	}

	switch val := v.Export().(type) {
	case float64:
		return Value{Kind: KindNumber, Num: val}
	case int64:
		return Value{Kind: KindNumber, Num: float64(val)}
	case string:
		return Value{Kind: KindString, Str: val}
	case bool:
		return Value{Kind: KindBool, Bool: val}
	default:
		if v.ExportType().Kind().String() == "func" {
			return Value{Kind: KindFunction}
		}
		return Value{Kind: KindObject}
	}
}

func (r *Runtime) Title() string {
	v := r.vm.Get("document")
	if v != nil {
		doc := v.ToObject(r.vm)
		if doc != nil {
			titleVal := doc.Get("__title__")
			if titleVal != nil && !goja.IsUndefined(titleVal) {
				return titleVal.String()
			}
		}
	}
	return r.title
}

func (r *Runtime) Interrupt() {
	r.vm.Interrupt(ErrInterrupted)
}

func (r *Runtime) TimedOut() bool {
	return r != nil && r.timedOut.Load()
}

func (r *Runtime) TakeTimedOut() bool {
	return r != nil && r.timedOut.Swap(false)
}

func (r *Runtime) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	r.navigationSink = nil
	removeObservers := r.nodeRemovalObservers
	r.nodeRemovalObservers = nil
	r.mu.Unlock()
	for _, removeObserver := range removeObservers {
		removeObserver()
	}

	if state := workerStateOf(r); state != nil {
		state.mu.Lock()
		state.closed = true
		workers := append([]*workerObj(nil), state.workers...)
		sharedWorkers := make([]*sharedWorkerEntry, 0, len(state.shared))
		for _, worker := range state.shared {
			sharedWorkers = append(sharedWorkers, worker)
		}
		state.messages = nil
		state.mu.Unlock()
		for _, worker := range workers {
			worker.mu.Lock()
			worker.terminated = true
			runner := worker.runner
			worker.pending = nil
			worker.mu.Unlock()
			if runner != nil {
				_ = runner.Terminate()
			}
		}
		for _, worker := range sharedWorkers {
			r.releaseSharedWorker(worker)
		}
	}
	if state := swStateOf(r); state != nil {
		state.mu.Lock()
		runners := append([]*localWorkerRunner(nil), state.runners...)
		state.runners = nil
		state.mu.Unlock()
		for _, runner := range runners {
			_ = runner.Terminate()
		}
	}
	r.closeWebSockets()
	r.objectURLMu.Lock()
	clear(r.objectURLs)
	r.objectURLBytes = 0
	r.objectURLMu.Unlock()
	return nil
}

func (r *Runtime) SetDOM(doc *dom.Document) {
	r.mu.Lock()
	r.opts.DOM = doc
	r.domDoc = doc
	if r.customElementRegistry != nil {
		r.customElementRegistry.document = doc
	}
	if r.nodeRegistry == nil {
		r.nodeRegistry = make(map[int]*dom.Node)
		r.nodeWrappers = make(map[int]*goja.Object)
		r.shadowRoots = make(map[int]*goja.Object)
		r.wrapCache = make(map[*dom.Node]int)
		r.styleObjects = make(map[*dom.Node]*goja.Object)
		r.nextNID = 1
	}
	r.mu.Unlock()
	r.associateNullRegistryAttributesInDocument(doc)
	r.setupDOM()
	r.installAnimationElementAPI(getAnimRegistry(r))
	_ = r.ensureDOMTokenListProto()
	r.setupStyleSheetInterfaces()
	r.setupElementInternals()
	r.setupRange()
	r.setupSelection()
	r.setupDocumentWrite()
	r.queueExistingIFrames()
	r.installInitialWindowNamedProperties()
	if doc != nil {
		var visit func(*dom.Node)
		visit = func(n *dom.Node) {
			if n == nil {
				return
			}
			for _, attr := range n.Attr {
				if attr.Namespace == dom.NSHTML && attr.NamespaceURI == "" {
					r.syncEventHandlerContentAttribute(n, attr.Name, attr.Value, true)
				}
			}
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				visit(child)
			}
		}
		visit(&doc.Node)
	}
	r.queueInitialDetailsToggleEventsForDocument(doc)
}

func (r *Runtime) jsAddEventListener(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		return goja.Undefined()
	}
	typ := call.Arguments[0].String()
	capture, once := false, false
	passive := defaultPassiveEventType(typ) && defaultPassiveNodeTarget(node)
	var signal *goja.Object
	if len(call.Arguments) >= 3 {
		options := call.Arguments[2]
		if object, ok := options.(*goja.Object); ok && !goja.IsNull(options) {
			if value := object.Get("capture"); value != nil {
				capture = value.ToBoolean()
			}
			if value := object.Get("once"); value != nil {
				once = value.ToBoolean()
			}
			if value := object.Get("passive"); value != nil && !goja.IsUndefined(value) {
				passive = value.ToBoolean()
			}
			if value := object.Get("signal"); value != nil && !goja.IsUndefined(value) {
				if signalObject, ok := value.(*goja.Object); ok {
					signal = signalObject
				} else {
					panic(r.vm.NewTypeError("EventListenerOptions.signal must be an AbortSignal"))
				}
			}
		} else {
			capture = options.ToBoolean()
		}
	}
	if signal != nil {
		if _, callable := goja.AssertFunction(signal.Get("__registerAbortAlgorithm__")); !callable {
			panic(r.vm.NewTypeError("EventListenerOptions.signal must be an AbortSignal"))
		}
		if signal.Get("aborted").ToBoolean() {
			return goja.Undefined()
		}
	}
	listener := call.Arguments[1]
	fn, callable := goja.AssertFunction(listener)
	listenerRealm := r
	if listenerObject, ok := listener.(*goja.Object); ok {
		if callable {
			if realm := r.iframeImportedFunctionRealms[listenerObject]; realm != nil {
				listenerRealm = realm
			} else {
				listenerRealm = r.runtimeForFunctionObject(listenerObject)
			}
		} else {
			listenerRealm = r.importedObjectRealm(listenerObject)
		}
	}
	if !callable {
		if goja.IsNull(listener) || goja.IsUndefined(listener) {
			return goja.Undefined()
		}
		listenerObject, ok := listener.(*goja.Object)
		if !ok {
			return goja.Undefined()
		}
		realm := listenerRealm
		if realm == nil {
			realm = r
		}
		reflectObject := realm.vm.Get("Reflect").ToObject(realm.vm)
		reflectGet, _ := goja.AssertFunction(reflectObject.Get("get"))
		reflectApply, _ := goja.AssertFunction(reflectObject.Get("apply"))
		fn = func(_ goja.Value, args ...goja.Value) (goja.Value, error) {
			method, err := reflectGet(goja.Undefined(), listenerObject, realm.vm.ToValue("handleEvent"))
			if err != nil {
				return nil, err
			}
			arguments := make([]interface{}, len(args))
			for i, arg := range args {
				arguments[i] = arg
			}
			return reflectApply(goja.Undefined(), method, listenerObject, realm.vm.NewArray(arguments...))
		}
	}
	thisValue := call.This
	registeredIncumbent := listenerRealm
	if r.callerRealm != nil && r.callerRealm != r {
		registeredIncumbent = r.callerRealm
	}

	callback := func(e *dom.Event) {
		if listenerRealm != nil && !listenerRealm.isFullyActiveBrowsingContext() {
			return
		}
		eventObj := r.wrapEvent(e)
		var callbackErr error
		previousIncumbent := r.incumbentRealm
		if registeredIncumbent != nil && registeredIncumbent != r {
			r.incumbentRealm = registeredIncumbent
		}
		r.withEventListenerInvocation(func() {
			r.withCurrentEventOnNode(eventObj, node, func() { _, callbackErr = fn(thisValue, eventObj) })
		})
		r.incumbentRealm = previousIncumbent
		listenerRealm.reportWindowExceptionFrom(r, callbackErr)
	}
	key := call.Arguments[1]
	if once {
		callback = func(e *dom.Event) {
			dom.RemoveEventListenerByKey(node, typ, key, capture)
			if listenerRealm != nil && !listenerRealm.isFullyActiveBrowsingContext() {
				return
			}
			eventObj := r.wrapEvent(e)
			var callbackErr error
			previousIncumbent := r.incumbentRealm
			if registeredIncumbent != nil && registeredIncumbent != r {
				r.incumbentRealm = registeredIncumbent
			}
			r.withEventListenerInvocation(func() {
				r.withCurrentEventOnNode(eventObj, node, func() { _, callbackErr = fn(thisValue, eventObj) })
			})
			r.incumbentRealm = previousIncumbent
			listenerRealm.reportWindowExceptionFrom(r, callbackErr)
		}
	}
	added := dom.AddEventListenerWithOptionsAndKey(node, typ, callback, capture, passive, key)
	if added && signal != nil {
		register := signal.Get("__registerAbortAlgorithm__")
		if fn, ok := goja.AssertFunction(register); ok {
			cleanup := r.vm.ToValue(func(goja.FunctionCall) goja.Value {
				dom.RemoveEventListenerByKey(node, typ, key, capture)
				return goja.Undefined()
			})
			_, _ = fn(signal, cleanup)
		}
	}
	return goja.Undefined()
}

func (r *Runtime) withCurrentEvent(event goja.Value, run func()) {
	previousScript := r.currentScript
	r.currentScript = nil
	defer func() { r.currentScript = previousScript }()

	previous := r.legacyWindowEvent
	if previous == nil {
		previous = goja.Undefined()
	}
	if previous != nil && !goja.IsUndefined(previous) && !goja.IsNull(previous) {
		isCurrent := false
		for _, current := range r.currentEventStack {
			if previous.StrictEquals(current) {
				isCurrent = true
				break
			}
		}
		if !isCurrent {
			run()
			return
		}
	}
	r.legacyWindowEvent = event
	r.currentEventStack = append(r.currentEventStack, event)
	defer func() {
		r.currentEventStack = r.currentEventStack[:len(r.currentEventStack)-1]
		if r.legacyWindowEvent != nil && r.legacyWindowEvent.StrictEquals(event) {
			r.legacyWindowEvent = previous
		}
	}()
	run()
}

func (r *Runtime) withCurrentEventOnNode(event goja.Value, node *dom.Node, run func()) {
	if r.shadowRootForNode(node) != nil {
		run()
		return
	}
	r.withCurrentEvent(event, run)
}

func (r *Runtime) jsRemoveEventListener(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		return goja.Undefined()
	}
	typ := call.Arguments[0].String()
	capture := false
	if len(call.Arguments) >= 3 {
		option := call.Arguments[2]
		if object, ok := option.(*goja.Object); ok && !goja.IsNull(option) {
			if value := object.Get("capture"); value != nil && !goja.IsUndefined(value) {
				capture = value.ToBoolean()
			}
		} else {
			capture = option.ToBoolean()
		}
	}
	dom.RemoveEventListenerByKey(node, typ, call.Arguments[1], capture)
	return goja.Undefined()
}

func (r *Runtime) jsDispatchEvent(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 1 {
		return r.vm.ToValue(false)
	}
	eventObj := call.Arguments[0]
	object := eventObj.ToObject(r.vm)
	if value := object.Get("__dispatching"); value != nil && value.ToBoolean() {
		panic(r.domError("InvalidStateError", "The event is already being dispatched"))
	}
	if value := object.Get("__initialized"); value != nil && !value.ToBoolean() {
		panic(r.domError("InvalidStateError", "The event has not been initialized"))
	}
	if typ := object.Get("type"); typ == nil || goja.IsUndefined(typ) {
		panic(r.vm.NewTypeError("parameter 1 is not of type 'Event'"))
	}
	preStopped := object.Get("__propagationStopped") != nil && object.Get("__propagationStopped").ToBoolean()
	preImmediateStopped := object.Get("__immediateStopped") != nil && object.Get("__immediateStopped").ToBoolean()
	if trusted := object.Get("__isTrusted"); trusted != nil && !goja.IsUndefined(trusted) {
		_ = object.Set("__isTrusted", false)
	} else {
		_ = object.Set("isTrusted", false)
	}
	_ = object.Set("__dispatching", true)
	defer func() { _ = object.Set("__dispatching", false) }()
	typ := ""
	if t := object.Get("type"); t != nil && !goja.IsUndefined(t) {
		typ = t.String()
	}
	readBool := func(name string, fallback bool) bool {
		value := object.Get(name)
		if value == nil || goja.IsUndefined(value) {
			return fallback
		}
		return value.ToBoolean()
	}
	readString := func(name string) string {
		value := object.Get(name)
		if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
			return ""
		}
		return value.String()
	}
	readInt32 := func(name string) int32 {
		value := object.Get(name)
		if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
			return 0
		}
		return int32(value.ToInteger())
	}
	readInt := func(name string) int {
		value := object.Get(name)
		if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
			return 0
		}
		return int(value.ToInteger())
	}
	bubbles := readBool("bubbles", true)
	cancelable := readBool("cancelable", true)
	var event *dom.Event
	marker := object.Get("__goosieEventInterface")
	markerName := ""
	if marker != nil && !goja.IsUndefined(marker) && !goja.IsNull(marker) {
		markerName = marker.String()
	}
	switch markerName {
	case "FormDataEvent":
		formData := object.Get("formData")
		if formData == nil || goja.IsUndefined(formData) || goja.IsNull(formData) {
			formData = goja.Null()
		}
		wrapped := dom.NewFormDataEvent(typ, bubbles, cancelable, formData)
		event = &wrapped.Event
	case "SubmitEvent":
		var submitter *dom.Node
		if value := object.Get("submitter"); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
			submitter = r.getNode(value)
		}
		wrapped := dom.NewSubmitEvent(typ, bubbles, cancelable, submitter)
		event = &wrapped.Event
	case "ToggleEvent":
		wrapped := dom.NewToggleEvent(typ, bubbles, cancelable, readString("oldState"), readString("newState"))
		if source := object.Get("source"); source != nil && !goja.IsUndefined(source) && !goja.IsNull(source) {
			wrapped.Source = r.getNode(source)
		}
		event = &wrapped.Event
	case "ErrorEvent":
		errorValue := object.Get("error")
		if errorValue == nil {
			errorValue = goja.Null()
		}
		lineno := readInt("lineno")
		colno := readInt("colno")
		if lineno < 0 {
			lineno = 0
		}
		if colno < 0 {
			colno = 0
		}
		wrapped := dom.NewErrorEvent(typ, bubbles, cancelable, readString("message"), readString("filename"), uint32(lineno), uint32(colno), errorValue)
		wrapped.ErrorSource = r
		event = &wrapped.Event
	case "MessageEvent":
		data := object.Get("data")
		if data == nil {
			data = goja.Null()
		}
		source := object.Get("source")
		if source == nil {
			source = goja.Null()
		}
		ports := eventPorts(object.Get("ports"), r.vm)
		message := dom.NewMessageEvent(typ, bubbles, cancelable, data, readString("origin"), readString("lastEventId"), source, ports)
		event = &message.Event
	case "SnapEvent":
		event = dom.NewScrollSnapEvent(typ, bubbles, cancelable, r.getNode(object.Get("snapTargetBlock")), r.getNode(object.Get("snapTargetInline")))
	case "MouseEvent":
		mouse := dom.NewMouseEvent(typ, bubbles, cancelable, readInt32("clientX"), readInt32("clientY"), readInt32("screenX"), readInt32("screenY"), readInt("button"))
		mouse.AltKey = readBool("altKey", false)
		mouse.CtrlKey = readBool("ctrlKey", false)
		mouse.ShiftKey = readBool("shiftKey", false)
		mouse.MetaKey = readBool("metaKey", false)
		mouse.Buttons = readInt("buttons")
		mouse.Detail = readInt("detail")
		if pt := object.Get("pseudoTarget"); pt != nil && !goja.IsUndefined(pt) && !goja.IsNull(pt) {
			if ptObj, ok := pt.(*goja.Object); ok {
				nameVal := ptObj.Get("__pseudoElementType")
				nodeVal := ptObj.Get("__pseudoElementNode")
				if nameVal != nil && !goja.IsUndefined(nameVal) && nodeVal != nil && !goja.IsUndefined(nodeVal) {
					if n := r.getNode(nodeVal); n != nil {
						mouse.PseudoTarget = &dom.PseudoElement{Element: n, Name: nameVal.String()}
					}
				}
			}
		}
		event = &mouse.Event
	case "PointerEvent":
		pointer := dom.NewPointerEvent(typ, bubbles, cancelable, readInt32("clientX"), readInt32("clientY"), readInt("button"))
		pointer.AltKey = readBool("altKey", false)
		pointer.CtrlKey = readBool("ctrlKey", false)
		pointer.ShiftKey = readBool("shiftKey", false)
		pointer.MetaKey = readBool("metaKey", false)
		pointer.Buttons = readInt("buttons")
		pointer.Detail = readInt("detail")
		pointer.PointerID = readInt32("pointerId")
		pointer.Width = float32(object.Get("width").ToFloat())
		pointer.Height = float32(object.Get("height").ToFloat())
		pointer.Pressure = float32(object.Get("pressure").ToFloat())
		pointer.TiltX = readInt32("tiltX")
		pointer.TiltY = readInt32("tiltY")
		pointer.Twist = readInt32("twist")
		if pointerType := readString("pointerType"); pointerType != "" {
			pointer.PointerType = pointerType
		}
		pointer.IsPrimary = readBool("isPrimary", true)
		event = &pointer.Event
	case "KeyboardEvent":
		keyboard := dom.NewKeyboardEvent(typ, bubbles, cancelable, readString("key"), readString("code"))
		keyboard.AltKey = readBool("altKey", false)
		keyboard.CtrlKey = readBool("ctrlKey", false)
		keyboard.ShiftKey = readBool("shiftKey", false)
		keyboard.MetaKey = readBool("metaKey", false)
		keyboard.Repeat = readBool("repeat", false)
		keyboard.Location = readInt("location")
		keyboard.IsComposing = readBool("isComposing", false)
		keyboard.CharCode = readInt("charCode")
		if keyboard.CharCode == 0 {
			keyboard.CharCode = readInt("which")
		}
		event = &keyboard.Event
	case "InputEvent":
		var data *string
		if value := object.Get("data"); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
			value := value.String()
			data = &value
		}
		input := dom.NewInputEvent(typ, bubbles, cancelable, data, readString("inputType"), readBool("isComposing", false))
		event = &input.Event
	case "CompositionEvent":
		composition := dom.NewCompositionEvent(typ, bubbles, cancelable, readString("data"))
		event = &composition.Event
	default:
		if strings.HasPrefix(typ, "key") {
			keyboard := dom.NewKeyboardEvent(typ, bubbles, cancelable, readString("key"), readString("code"))
			keyboard.AltKey = readBool("altKey", false)
			keyboard.CtrlKey = readBool("ctrlKey", false)
			keyboard.ShiftKey = readBool("shiftKey", false)
			keyboard.MetaKey = readBool("metaKey", false)
			keyboard.Repeat = readBool("repeat", false)
			keyboard.Location = readInt("location")
			keyboard.IsComposing = readBool("isComposing", false)
			keyboard.CharCode = readInt("charCode")
			if keyboard.CharCode == 0 {
				keyboard.CharCode = readInt("which")
			}
			event = &keyboard.Event
		} else {
			event = dom.NewEvent(typ, bubbles, cancelable)
		}
	}
	if preStopped {
		event.StopPropagation()
	}
	if preImmediateStopped {
		event.StopImmediatePropagation()
	}
	if readBool("defaultPrevented", false) {
		event.PreventDefault()
	}
	if mouse := event.AsMouse(); mouse != nil {
		if provider := r.layoutGeometryProvider(); provider != nil {
			if info, ok := provider(node); ok {
				rect := r.clientRectFromNodeInfo(node, info)
				_ = object.Set("offsetX", float64(mouse.ClientX)-rect[0])
				_ = object.Set("offsetY", float64(mouse.ClientY)-rect[1])
			}
		}
	}
	if r.activeEventObjects == nil {
		r.activeEventObjects = make(map[*dom.Event]goja.Value)
	}
	_ = object.Set("target", r.wrapNode(node))
	_ = object.Set("srcElement", r.wrapNode(node))
	_ = object.Set("currentTarget", goja.Null())
	_ = object.Set("stopPropagation", func() { event.StopPropagation() })
	_ = object.Set("stopImmediatePropagation", func() { event.StopImmediatePropagation() })
	_ = object.Set("preventDefault", func() { event.PreventDefault() })
	_ = object.DefineAccessorProperty("defaultPrevented", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(event.DefaultPrevented())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = object.DefineAccessorProperty("returnValue", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(!event.DefaultPrevented())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if !call.Argument(0).ToBoolean() {
			event.PreventDefault()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	r.activeEventObjects[event] = eventObj
	defer delete(r.activeEventObjects, event)
	var result bool
	if typ == "click" {
		result = r.dispatchSyntheticClick(node, event)
	} else {
		result = r.dispatchWithWindowStep(node, event)
	}
	_ = object.Set("__propagationStopped", false)
	_ = object.Set("__immediateStopped", false)
	_ = object.Set("stopPropagation", func() { _ = object.Set("__propagationStopped", true) })
	_ = object.Set("stopImmediatePropagation", func() {
		_ = object.Set("__propagationStopped", true)
		_ = object.Set("__immediateStopped", true)
	})
	_ = object.DefineAccessorProperty("cancelBubble", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(object.Get("__propagationStopped").ToBoolean())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if call.Argument(0).ToBoolean() {
			_ = object.Set("__propagationStopped", true)
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = object.Set("defaultPrevented", event.DefaultPrevented())
	_ = object.Set("returnValue", !event.DefaultPrevented())
	_ = object.Set("currentTarget", goja.Null())
	_ = object.Set("eventPhase", 0)
	if toggleEvent := event.AsToggle(); toggleEvent != nil {
		if host := shadowTreeHost(toggleEvent.Source); host != nil {
			toggleEvent.Source = host
			_ = object.DefineDataProperty("source", r.wrapNode(host), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
	}
	if trusted := object.Get("isTrusted"); trusted != nil && trusted.ToBoolean() {
		if trusted := object.Get("__isTrusted"); trusted != nil && !goja.IsUndefined(trusted) {
			_ = object.Set("__isTrusted", false)
		} else {
			_ = object.Set("isTrusted", false)
		}
	}
	return r.vm.ToValue(result)
}

func (r *Runtime) wrapPseudoElement(pe *dom.PseudoElement) goja.Value {
	if pe == nil || pe.Element == nil {
		return goja.Null()
	}
	name := pe.Name
	key := fmt.Sprintf("%p\x00%s", pe.Element, name)
	if r.pseudoElements == nil {
		r.pseudoElements = make(map[string]goja.Value)
	}
	if existing, ok := r.pseudoElements[key]; ok {
		return existing
	}
	obj := r.vm.NewObject()
	_ = obj.Set("type", name)
	_ = obj.Set("element", r.wrapNode(pe.Element))
	_ = obj.Set("parent", r.wrapNode(pe.Element))
	_ = obj.Set("__pseudoElementType", name)
	_ = obj.Set("__pseudoElementNode", r.wrapNode(pe.Element))
	r.pseudoElements[key] = obj
	return obj
}

func (r *Runtime) wrapEvent(e *dom.Event) goja.Value {
	if wrapped := r.activeEventObjects[e]; wrapped != nil {
		if object, ok := wrapped.(*goja.Object); ok {
			_ = object.Set("__passiveListener", e.InPassiveListener())
			_ = object.Set("eventPhase", int(e.Phase()))
			if target := e.Target(); target != nil {
				_ = object.Set("target", r.wrapNode(target))
				_ = object.Set("srcElement", r.wrapNode(target))
			}
			if current := e.CurrentTarget(); current != nil {
				_ = object.Set("currentTarget", r.wrapNode(current))
				if input := e.AsInput(); input != nil {
					_ = object.Set("__targetRanges", r.staticRangeArray(r.inputTargetRangesForTree(input.TargetRanges, current)))
				}
			} else {
				_ = object.Set("currentTarget", goja.Null())
			}
			_ = object.DefineAccessorProperty("cancelBubble", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
				return r.vm.ToValue(e.PropagationStopped())
			}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
				if call.Argument(0).ToBoolean() {
					e.StopPropagation()
				}
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			if fe := e.AsFocus(); fe != nil {
				related := dom.Retarget(fe.RelatedTarget, e.CurrentTarget())
				if related == nil {
					_ = object.Set("relatedTarget", goja.Null())
				} else {
					_ = object.Set("relatedTarget", r.wrapNode(related))
				}
			}
		}
		return wrapped
	}
	obj := r.vm.NewObject()
	if ctorValue := r.vm.Get(e.InterfaceName()); ctorValue != nil && !goja.IsUndefined(ctorValue) {
		if ctor, ok := ctorValue.(*goja.Object); ok {
			if protoValue := ctor.Get("prototype"); protoValue != nil && !goja.IsUndefined(protoValue) {
				if proto, ok := protoValue.(*goja.Object); ok {
					_ = obj.SetPrototype(proto)
				}
			}
		}
	}
	_ = obj.Set("type", e.Type)
	_ = obj.Set("bubbles", e.Bubbles())
	_ = obj.Set("composed", e.Composed())
	_ = obj.DefineAccessorProperty("cancelable", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(e.Cancelable())
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = obj.Set("isTrusted", e.IsTrusted())
	_ = obj.Set("__timeStamp", r.eventTimestamp(e.TimeStamp()))
	_ = obj.Set("__goosieEvent", true)
	_ = obj.Set("__initialized", true)
	_ = obj.Set("__dispatching", e.CurrentTarget() != nil)
	_ = obj.Set("__composedPath", r.vm.NewArray())
	_ = obj.Set("composedPath", func() goja.Value {
		if !obj.Get("__dispatching").ToBoolean() {
			return r.vm.NewArray()
		}
		path, _ := obj.Get("__composedPath").(*goja.Object)
		if path == nil {
			return r.vm.NewArray()
		}
		length := path.Get("length").ToInteger()
		values := make([]interface{}, length)
		for i := int64(0); i < length; i++ {
			values[i] = path.Get(strconv.FormatInt(i, 10))
		}
		return r.vm.NewArray(values...)
	})
	_ = obj.Set("eventPhase", int(e.Phase()))
	if e.InterfaceName() == "PageTransitionEvent" {
		_ = obj.Set("persisted", e.Persisted())
	}
	if errorEvent := e.AsError(); errorEvent != nil {
		_ = obj.Set("message", errorEvent.Message)
		_ = obj.Set("filename", errorEvent.Filename)
		_ = obj.Set("lineno", errorEvent.Lineno)
		_ = obj.Set("colno", errorEvent.Colno)
		if value, ok := errorEvent.Error.(goja.Value); ok {
			if source, _ := errorEvent.ErrorSource.(*Runtime); source != nil && source != r {
				_ = obj.Set("error", importRuntimeValue(source, r, value))
			} else {
				_ = obj.Set("error", value)
			}
		} else {
			_ = obj.Set("error", errorEvent.Error)
		}
	}
	if hashChange := e.AsHashChange(); hashChange != nil {
		_ = obj.Set("oldURL", hashChange.OldURL)
		_ = obj.Set("newURL", hashChange.NewURL)
	}
	if snapEvent := e.AsScrollSnap(); snapEvent != nil {
		if snapEvent.SnapTargetBlock == nil {
			_ = obj.Set("snapTargetBlock", goja.Null())
			_ = obj.Set("snapTargetY", goja.Null())
		} else {
			block := r.wrapNode(snapEvent.SnapTargetBlock)
			_ = obj.Set("snapTargetBlock", block)
			_ = obj.Set("snapTargetY", block)
		}
		if snapEvent.SnapTargetInline == nil {
			_ = obj.Set("snapTargetInline", goja.Null())
			_ = obj.Set("snapTargetX", goja.Null())
		} else {
			inline := r.wrapNode(snapEvent.SnapTargetInline)
			_ = obj.Set("snapTargetInline", inline)
			_ = obj.Set("snapTargetX", inline)
		}
	}
	if popState := e.AsPopState(); popState != nil {
		if value, ok := popState.State.(goja.Value); ok {
			_ = obj.Set("state", value)
		} else if popState.State == nil {
			_ = obj.Set("state", goja.Null())
		} else {
			_ = obj.Set("state", r.vm.ToValue(popState.State))
		}
	}
	if submitEvent := e.AsSubmit(); submitEvent != nil {
		if submitEvent.Submitter == nil {
			_ = obj.Set("submitter", goja.Null())
		} else {
			_ = obj.Set("submitter", r.wrapNode(submitEvent.Submitter))
		}
	}
	if toggleEvent := e.AsToggle(); toggleEvent != nil {
		_ = obj.Set("oldState", toggleEvent.OldState)
		_ = obj.Set("newState", toggleEvent.NewState)
		if toggleEvent.Source == nil {
			_ = obj.Set("source", goja.Null())
		} else {
			_ = obj.Set("source", r.wrapNode(toggleEvent.Source))
		}
	}
	if formDataEvent := e.AsFormData(); formDataEvent != nil {
		if value, ok := formDataEvent.FormData.(goja.Value); ok {
			_ = obj.Set("formData", value)
		} else if formDataEvent.FormData == nil {
			_ = obj.Set("formData", goja.Null())
		} else {
			_ = obj.Set("formData", formDataEvent.FormData)
		}
	}
	if messageEvent := e.AsMessage(); messageEvent != nil {
		if value, ok := messageEvent.Data.(goja.Value); ok {
			_ = obj.Set("data", value)
		} else {
			_ = obj.Set("data", messageEvent.Data)
		}
		_ = obj.Set("origin", messageEvent.Origin)
		_ = obj.Set("lastEventId", messageEvent.LastEventID)
		if value, ok := messageEvent.Source.(goja.Value); ok {
			_ = obj.Set("source", value)
		} else {
			_ = obj.Set("source", messageEvent.Source)
		}
		ports := r.vm.NewArray()
		for i, port := range messageEvent.Ports {
			value, ok := port.(goja.Value)
			if !ok {
				value = r.vm.ToValue(port)
			}
			_ = ports.Set(strconv.Itoa(i), value)
		}
		if object := r.vm.Get("Object").ToObject(r.vm); object != nil {
			if freeze, ok := goja.AssertFunction(object.Get("freeze")); ok {
				if frozen, err := freeze(object, ports); err == nil {
					ports, _ = frozen.(*goja.Object)
				}
			}
		}
		_ = obj.Set("ports", ports)
	}
	_ = obj.Set("stopPropagation", func() { e.StopPropagation() })
	_ = obj.Set("stopImmediatePropagation", func() { e.StopImmediatePropagation() })
	_ = obj.Set("preventDefault", func() { e.PreventDefault() })
	_ = obj.Set("__passiveListener", e.InPassiveListener())
	_ = obj.DefineAccessorProperty("returnValue", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		return r.vm.ToValue(!e.DefaultPrevented())
	}), r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		if !call.Argument(0).ToBoolean() {
			e.PreventDefault()
		}
		return goja.Undefined()
	}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	_ = obj.Set("__getDP__", func() bool { return e.DefaultPrevented() })
	_ = r.vm.Set("__goosieWrappedEvent__", obj)
	_ = r.vm.Set("__goosieEventInterfaceName__", e.InterfaceName())
	_, _ = r.vm.RunString(`Object.defineProperty(__goosieWrappedEvent__, Symbol.toStringTag, {
		value: __goosieEventInterfaceName__, configurable: true
	});`)
	_ = r.vm.Set("__goosieWrappedEvent__", nil)
	_ = r.vm.Set("__goosieEventInterfaceName__", nil)
	_ = r.vm.Set("__ev__", obj)
	_, _ = r.vm.RunString(`
		(function() {
			var o = __ev__;
			var getter = o.__getDP__;
			Object.defineProperty(o, 'defaultPrevented', {
				get: getter,
				configurable: true,
				enumerable: true
			});
		})();
	`)
	_ = r.vm.Set("__ev__", nil)

	if e.Target() != nil {
		_ = obj.Set("target", r.wrapNode(e.Target()))
	}
	if e.CurrentTarget() != nil {
		_ = obj.Set("currentTarget", r.wrapNode(e.CurrentTarget()))
	}

	if me := e.AsMouse(); me != nil {
		_ = obj.Set("clientX", me.ClientX)
		_ = obj.Set("clientY", me.ClientY)
		_ = obj.Set("screenX", me.ScreenX)
		_ = obj.Set("screenY", me.ScreenY)
		if me.RelatedTarget == nil {
			_ = obj.Set("relatedTarget", goja.Null())
		} else {
			_ = obj.Set("relatedTarget", r.wrapNode(me.RelatedTarget))
		}
		if me.PseudoTarget == nil {
			_ = obj.Set("pseudoTarget", goja.Null())
		} else {
			_ = obj.Set("pseudoTarget", r.wrapPseudoElement(me.PseudoTarget))
		}
		_ = obj.Set("button", me.Button)
		_ = obj.Set("buttons", me.Buttons)
		_ = obj.Set("detail", me.Detail)
		_ = obj.Set("which", me.Button+1)
		_ = obj.Set("altKey", me.AltKey)
		_ = obj.Set("ctrlKey", me.CtrlKey)
		_ = obj.Set("shiftKey", me.ShiftKey)
		_ = obj.Set("metaKey", me.MetaKey)
	}
	if fe := e.AsFocus(); fe != nil {
		related := dom.Retarget(fe.RelatedTarget, e.CurrentTarget())
		if related == nil {
			_ = obj.Set("relatedTarget", goja.Null())
		} else {
			_ = obj.Set("relatedTarget", r.wrapNode(related))
		}
	}

	if pe := e.AsPointer(); pe != nil {
		_ = obj.Set("pointerId", pe.PointerID)
		_ = obj.Set("pointerType", pe.PointerType)
		_ = obj.Set("isPrimary", pe.IsPrimary)
		_ = obj.Set("width", pe.Width)
		_ = obj.Set("height", pe.Height)
		_ = obj.Set("pressure", pe.Pressure)
		_ = obj.Set("tiltX", pe.TiltX)
		_ = obj.Set("tiltY", pe.TiltY)
		_ = obj.Set("twist", pe.Twist)
	}

	if we := e.AsWheel(); we != nil {
		_ = obj.Set("deltaX", we.DeltaX)
		_ = obj.Set("deltaY", we.DeltaY)
		_ = obj.Set("deltaZ", we.DeltaZ)
	}

	if te := e.AsTouch(); te != nil {
		_ = obj.Set("touches", r.newTouchList(te.Touches))
		_ = obj.Set("targetTouches", r.newTouchList(te.TargetTouches))
		_ = obj.Set("changedTouches", r.newTouchList(te.ChangedTouches))
		_ = obj.Set("altKey", false)
		_ = obj.Set("ctrlKey", false)
		_ = obj.Set("shiftKey", false)
		_ = obj.Set("metaKey", false)
	}

	if ke := e.AsKeyboard(); ke != nil {
		_ = obj.Set("key", ke.Key)
		_ = obj.Set("code", ke.Code)
		_ = obj.Set("altKey", ke.AltKey)
		_ = obj.Set("ctrlKey", ke.CtrlKey)
		_ = obj.Set("shiftKey", ke.ShiftKey)
		_ = obj.Set("metaKey", ke.MetaKey)
		_ = obj.Set("repeat", ke.Repeat)
		_ = obj.Set("location", ke.Location)
		_ = obj.Set("isComposing", ke.IsComposing)
		_ = obj.Set("charCode", ke.CharCode)
		_ = obj.Set("keyCode", ke.CharCode)
		_ = obj.Set("which", ke.CharCode)
	}
	if input := e.AsInput(); input != nil {
		if input.Data == nil {
			_ = obj.Set("data", goja.Null())
		} else {
			_ = obj.Set("data", *input.Data)
		}
		_ = obj.Set("inputType", input.InputType)
		_ = obj.Set("isComposing", input.IsComposing)
		_ = obj.Set("__targetRanges", r.staticRangeArray(r.inputTargetRangesForTree(input.TargetRanges, e.CurrentTarget())))
		_ = obj.Set("getTargetRanges", func(call goja.FunctionCall) goja.Value {
			if !obj.Get("__dispatching").ToBoolean() {
				return r.vm.NewArray()
			}
			targetShadowRoot := r.shadowRootContainingNode(e.Target())
			if targetShadowRoot != nil {
				currentShadowRoot := r.shadowRootContainingNode(r.getNode(obj.Get("currentTarget")))
				if _, shadow := r.shadowRootFromValue(obj.Get("currentTarget")); shadow != nil {
					currentShadowRoot = shadow
				}
				if currentShadowRoot != targetShadowRoot {
					return r.vm.NewArray()
				}
			}
			ranges := input.TargetRanges
			current := obj.Get("currentTarget")
			node := r.getNode(current)
			if node == nil && r.domDoc != nil && current != nil && !goja.IsNull(current) && !goja.IsUndefined(current) {
				if object, ok := current.(*goja.Object); ok && object.Get("nodeType") != nil && object.Get("nodeType").ToInteger() == int64(dom.NodeDocument) {
					node = &r.domDoc.Node
				}
			}
			if node != nil {
				ranges = r.inputTargetRangesForTree(ranges, node)
			} else if _, shadow := r.shadowRootFromValue(current); shadow != nil {
				ranges = r.inputTargetRangesForShadowRoot(ranges, shadow)
			}
			return r.staticRangeArray(ranges)
		})
		if input.DataTransfer == nil {
			_ = obj.Set("__dataTransfer", goja.Null())
		} else {
			_ = obj.Set("__dataTransfer", r.wrapDataTransfer(input.DataTransfer))
		}
	}
	if clipboard := e.AsClipboard(); clipboard != nil {
		if clipboard.ClipboardData == nil {
			_ = obj.Set("__clipboardData", goja.Null())
		} else {
			_ = obj.Set("__clipboardData", r.wrapDataTransfer(clipboard.ClipboardData))
		}
	}
	if composition := e.AsComposition(); composition != nil {
		_ = obj.Set("data", composition.Data)
	}

	if de := e.AsDrag(); de != nil {
		_ = obj.Set("clientX", de.ClientX)
		_ = obj.Set("clientY", de.ClientY)
		_ = obj.Set("screenX", de.ScreenX)
		_ = obj.Set("screenY", de.ScreenY)
		if de.RelatedTarget == nil {
			_ = obj.Set("relatedTarget", goja.Null())
		} else {
			_ = obj.Set("relatedTarget", r.wrapNode(de.RelatedTarget))
		}
		_ = obj.Set("button", de.Button)
		_ = obj.Set("altKey", de.AltKey)
		_ = obj.Set("ctrlKey", de.CtrlKey)
		_ = obj.Set("shiftKey", de.ShiftKey)
		_ = obj.Set("metaKey", de.MetaKey)
		_ = obj.Set("dataTransfer", r.wrapDataTransfer(de.DataTransfer))
	}

	return obj
}

func (r *Runtime) ensureDataTransferItemOrder(dt *dom.DataTransfer) []dataTransferItemRef {
	if dt == nil || dt.StoreIdentity() == nil {
		return nil
	}
	store := dt.StoreIdentity()
	if order, ok := r.dataTransferItemOrder[store]; ok {
		return order
	}
	order := make([]dataTransferItemRef, 0, len(r.dataTransferFilesByStore[store])+len(dt.Types()))
	files := r.dataTransferFilesByStore[store]
	ids := r.dataTransferFileIDsByStore[store]
	for i, file := range files {
		if i < len(ids) {
			order = append(order, dataTransferItemRef{kind: "file", id: ids[i], file: file})
		}
	}
	for _, typeValue := range dt.Types() {
		if id, ok := dt.ItemID(typeValue); ok {
			order = append(order, dataTransferItemRef{kind: "string", typeValue: typeValue, id: id})
		}
	}
	r.dataTransferItemOrder[store] = order
	return order
}

func canonicalDataTransferFormat(format string) string {
	switch strings.ToLower(strings.Trim(format, "\t\n\f\r ")) {
	case "text":
		return "text/plain"
	case "url":
		return "text/uri-list"
	default:
		return strings.ToLower(format)
	}
}

func (r *Runtime) dataTransferTypesValue(dt *dom.DataTransfer, obj *goja.Object) *goja.Object {
	order := r.ensureDataTransferItemOrder(dt)
	var signature strings.Builder
	if dt.Mode() == dom.DataTransferDisabled {
		signature.WriteString("disabled")
	} else {
		for _, item := range order {
			if item.kind == "file" {
				signature.WriteString("f:")
				signature.WriteString(strconv.FormatUint(item.id, 10))
			} else {
				signature.WriteString("s:")
				signature.WriteString(strconv.FormatUint(item.id, 10))
			}
			signature.WriteByte(';')
		}
	}
	key := signature.String()
	if cached := r.dataTransferTypesCache[obj]; cached.value != nil && cached.signature == key {
		return cached.value
	}
	array := r.vm.NewArray()
	if dt.Mode() != dom.DataTransferDisabled {
		for i, typeValue := range dt.Types() {
			_ = array.Set(strconv.Itoa(i), typeValue)
		}
		if len(r.dataTransferFiles[obj]) > 0 {
			_ = array.Set(strconv.Itoa(len(dt.Types())), "Files")
		}
	}
	r.dataTransferTypesCache[obj] = dataTransferTypesCacheEntry{signature: key, value: array}
	return array
}

func (r *Runtime) replaceDataTransferStringOrder(dt *dom.DataTransfer, typeValue string) {
	r.removeDataTransferStringOrder(dt, typeValue)
	if id, ok := dt.ItemID(typeValue); ok {
		store := dt.StoreIdentity()
		order := r.ensureDataTransferItemOrder(dt)
		r.dataTransferItemOrder[store] = append(order, dataTransferItemRef{kind: "string", typeValue: typeValue, id: id})
	}
}

func (r *Runtime) removeDataTransferStringOrder(dt *dom.DataTransfer, typeValue string, removeAll ...bool) {
	if dt == nil || dt.StoreIdentity() == nil {
		return
	}
	store := dt.StoreIdentity()
	order := r.ensureDataTransferItemOrder(dt)
	all := len(removeAll) > 0 && removeAll[0]
	kept := order[:0]
	for _, item := range order {
		if item.kind == "string" && (all || item.typeValue == typeValue) {
			continue
		}
		kept = append(kept, item)
	}
	r.dataTransferItemOrder[store] = kept
}

func (r *Runtime) syncDataTransferFileOrder(dt *dom.DataTransfer, files []*goja.Object, ids []uint64) {
	if dt == nil || dt.StoreIdentity() == nil {
		return
	}
	store := dt.StoreIdentity()
	order := r.ensureDataTransferItemOrder(dt)
	newIDs := make(map[uint64]*goja.Object, len(ids))
	for i, id := range ids {
		if i < len(files) {
			newIDs[id] = files[i]
		}
	}
	kept := order[:0]
	seen := make(map[uint64]bool, len(ids))
	for _, item := range order {
		if item.kind != "file" {
			kept = append(kept, item)
			continue
		}
		file, ok := newIDs[item.id]
		if ok {
			item.file = file
			kept = append(kept, item)
			seen[item.id] = true
		}
	}
	for i, id := range ids {
		if i < len(files) && !seen[id] {
			kept = append(kept, dataTransferItemRef{kind: "file", id: id, file: files[i]})
		}
	}
	r.dataTransferItemOrder[store] = kept
}

func (r *Runtime) dataTransferItemObject(dt *dom.DataTransfer, item dataTransferItemRef) *goja.Object {
	if item.kind == "file" {
		return r.dataTransferFileItem(dt, item.file, item.id)
	}
	return r.dataTransferStringItem(dt, item.typeValue)
}

func (r *Runtime) refreshDataTransferItemIndices(dt *dom.DataTransfer, items *goja.Object) {
	if dt == nil || items == nil {
		return
	}
	order := r.ensureDataTransferItemOrder(dt)
	oldCount := r.dataTransferItemIndexCount[items]
	for index, item := range order {
		_ = items.DefineDataProperty(strconv.Itoa(index), r.dataTransferItemObject(dt, item), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	for index := len(order); index < oldCount; index++ {
		items.Delete(strconv.Itoa(index))
	}
	r.dataTransferItemIndexCount[items] = len(order)
}

func (r *Runtime) refreshDataTransferItemIndicesForStore(store *dom.DataTransferStore) {
	if store == nil {
		return
	}
	for dt, obj := range r.dtWrappers {
		if dt.StoreIdentity() != store {
			continue
		}
		items, _ := obj.Get("items").(*goja.Object)
		r.refreshDataTransferItemIndices(dt, items)
	}
}

func (r *Runtime) wrapDataTransfer(dt *dom.DataTransfer) *goja.Object {
	if dt == nil {
		dt = dom.NewDataTransfer()
	}
	if r.dtWrappers == nil {
		r.dtWrappers = make(map[*dom.DataTransfer]*goja.Object)
	}
	if obj, ok := r.dtWrappers[dt]; ok {
		return obj
	}
	if len(r.dtWrappers) >= maxDataTransferWrappers {
		r.dtWrappers = make(map[*dom.DataTransfer]*goja.Object)
	}
	obj := r.vm.NewObject()
	if r.dtProto != nil {
		_ = obj.SetPrototype(r.dtProto)
	}
	r.dtWrappers[dt] = obj
	r.dataTransferFiles[obj] = append([]*goja.Object(nil), r.dataTransferFilesByStore[dt.StoreIdentity()]...)
	r.dataTransferFileIDs[obj] = append([]uint64(nil), r.dataTransferFileIDsByStore[dt.StoreIdentity()]...)
	r.ensureDataTransferItemOrder(dt)
	r.dataTransferItems[obj] = make(map[string]*goja.Object)
	r.dataTransferFileModes[obj] = dt.Mode()
	r.installDataTransferFiles(obj, dt)
	items, _ := obj.Get("items").(*goja.Object)

	_ = obj.Set("setData", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) >= 2 && dt.Mode() == dom.DataTransferReadWrite {
			format := call.Arguments[0].String()
			dt.SetData(format, call.Arguments[1].String())
			if normalized := canonicalDataTransferFormat(format); normalized != "" {
				r.replaceDataTransferStringOrder(dt, normalized)
			}
			r.refreshDataTransferItemIndices(dt, items)
		}
		return goja.Undefined()
	})
	_ = obj.Set("getData", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) >= 1 {
			return r.vm.ToValue(dt.GetData(call.Arguments[0].String()))
		}
		return r.vm.ToValue("")
	})
	_ = obj.Set("clearData", func(call goja.FunctionCall) goja.Value {
		if dt.Mode() != dom.DataTransferReadWrite {
			return goja.Undefined()
		}
		if len(call.Arguments) >= 1 {
			format := call.Arguments[0].String()
			dt.ClearData(format)
			r.removeDataTransferStringOrder(dt, canonicalDataTransferFormat(format))
		} else {
			dt.ClearData()
			r.removeDataTransferStringOrder(dt, "", true)
		}
		r.refreshDataTransferItemIndices(dt, items)
		return goja.Undefined()
	})
	_ = obj.Set("setDragImage", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	_ = obj.Set("__getTypes__", func() goja.Value { return r.dataTransferTypesValue(dt, obj) })
	_ = obj.Set("__getDropEffect__", func() string { return dt.DropEffect() })
	_ = obj.Set("__setDropEffect__", func(v string) { dt.SetDropEffect(v) })
	_ = obj.Set("__getEffectAllowed__", func() string { return dt.EffectAllowed() })
	_ = obj.Set("__setEffectAllowed__", func(v string) { dt.SetEffectAllowed(v) })
	_ = obj.Set("__getItemCount__", func() int {
		if dt.Mode() == dom.DataTransferDisabled {
			return 0
		}
		return len(r.ensureDataTransferItemOrder(dt))
	})

	_ = r.vm.Set("__dtTarget__", obj)
	_ = r.vm.Set("__dtItems__", items)
	_, _ = r.vm.RunString(`
		(function() {
			var o = __dtTarget__;
			var it = __dtItems__;
			Object.defineProperty(o, 'dropEffect', {
				get: function() { return o.__getDropEffect__(); },
				set: function(v) { o.__setDropEffect__(String(v)); },
				configurable: true,
				enumerable: true
			});
			Object.defineProperty(o, 'effectAllowed', {
				get: function() { return o.__getEffectAllowed__(); },
				set: function(v) { o.__setEffectAllowed__(String(v)); },
				configurable: true,
				enumerable: true
			});
			Object.defineProperty(o, 'types', {
				get: function() { return Object.freeze(o.__getTypes__()); },
				configurable: true,
				enumerable: true
			});
		})();
	`)
	_ = r.vm.Set("__dtTarget__", nil)
	_ = r.vm.Set("__dtItems__", nil)
	r.refreshDataTransferItemIndices(dt, items)
	return obj
}

func (r *Runtime) dataTransferStringItem(dt *dom.DataTransfer, format string) *goja.Object {
	id, ok := dt.ItemID(format)
	if !ok {
		return r.vm.NewObject()
	}
	cache := r.dataTransferItems[r.dtWrappers[dt]]
	if cache == nil {
		cache = make(map[string]*goja.Object)
		r.dataTransferItems[r.dtWrappers[dt]] = cache
	}
	key := "string:" + strconv.FormatUint(id, 10)
	if item := cache[key]; item != nil {
		return item
	}
	entry := r.vm.NewObject()
	if r.dataTransferItemProto != nil {
		_ = entry.SetPrototype(r.dataTransferItemProto)
	}
	_ = entry.DefineAccessorProperty("kind", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if dt.Mode() == dom.DataTransferDisabled || !dt.HasItemID(format, id) {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue("string")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = entry.DefineAccessorProperty("type", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if dt.Mode() == dom.DataTransferDisabled || !dt.HasItemID(format, id) {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue(format)
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = entry.Set("getAsFile", func(goja.FunctionCall) goja.Value { return goja.Null() })
	_ = entry.Set("getAsString", func(call goja.FunctionCall) goja.Value {
		callback, ok := r.dataTransferItemGetAsStringCallback(call)
		if !ok {
			return goja.Undefined()
		}
		if (dt.Mode() != dom.DataTransferReadWrite && dt.Mode() != dom.DataTransferReadOnly) || !dt.HasItemID(format, id) {
			return goja.Undefined()
		}
		data := dt.GetData(format)
		r.QueueTask(func() { _, _ = callback(goja.Undefined(), r.vm.ToValue(data)) })
		return goja.Undefined()
	})
	cache[key] = entry
	return entry
}

func (r *Runtime) dataTransferFileItem(dt *dom.DataTransfer, file *goja.Object, id uint64) *goja.Object {
	cache := r.dataTransferItems[r.dtWrappers[dt]]
	if cache == nil {
		cache = make(map[string]*goja.Object)
		r.dataTransferItems[r.dtWrappers[dt]] = cache
	}
	key := "file:" + strconv.FormatUint(id, 10)
	if item := cache[key]; item != nil {
		return item
	}
	entry := r.vm.NewObject()
	if r.dataTransferItemProto != nil {
		_ = entry.SetPrototype(r.dataTransferItemProto)
	}
	containsFile := func() bool {
		files := r.dataTransferFilesByStore[dt.StoreIdentity()]
		ids := r.dataTransferFileIDsByStore[dt.StoreIdentity()]
		for i, candidate := range files {
			if candidate == file && i < len(ids) && ids[i] == id {
				return true
			}
		}
		return false
	}
	_ = entry.DefineAccessorProperty("kind", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if dt.Mode() == dom.DataTransferDisabled || !containsFile() {
			return r.vm.ToValue("")
		}
		return r.vm.ToValue("file")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = entry.DefineAccessorProperty("type", r.vm.ToValue(func(goja.FunctionCall) goja.Value {
		if dt.Mode() == dom.DataTransferDisabled || !containsFile() {
			return r.vm.ToValue("")
		}
		if value := r.fileValues[file]; value != nil {
			return r.vm.ToValue(value.typeValue)
		}
		return r.vm.ToValue("")
	}), goja.Undefined(), goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = entry.Set("getAsString", func(call goja.FunctionCall) goja.Value {
		_, _ = r.dataTransferItemGetAsStringCallback(call)
		return goja.Undefined()
	})
	_ = entry.Set("getAsFile", func(goja.FunctionCall) goja.Value {
		if (dt.Mode() != dom.DataTransferReadWrite && dt.Mode() != dom.DataTransferReadOnly) || !containsFile() {
			return goja.Null()
		}
		value := r.fileValues[file]
		if value == nil || !value.isFile {
			return goja.Null()
		}
		return r.makeBlob(r.vm.NewObject(), value.data, value.typeValue, true, value.name, value.lastModified)
	})
	cache[key] = entry
	return entry
}

func (r *Runtime) dataTransferItemGetAsStringCallback(call goja.FunctionCall) (goja.Callable, bool) {
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'getAsString' on 'DataTransferItem': 1 argument required, but only 0 present."))
	}
	argument := call.Arguments[0]
	if goja.IsNull(argument) || goja.IsUndefined(argument) {
		return nil, false
	}
	callback, ok := goja.AssertFunction(argument)
	if !ok {
		panic(r.vm.NewTypeError("Failed to execute 'getAsString' on 'DataTransferItem': parameter 1 is not of type 'Function'."))
	}
	return callback, true
}

func (r *Runtime) setupDragDrop() {
	itemProto := r.vm.NewObject()
	r.dataTransferItemProto = itemProto
	itemCtor := func(call goja.ConstructorCall) *goja.Object {
		panic(r.vm.NewTypeError("Illegal constructor"))
	}
	itemCtorVal := r.vm.ToValue(itemCtor)
	_ = itemCtorVal.(*goja.Object).DefineDataProperty("prototype", itemProto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	_ = itemProto.DefineDataProperty("constructor", itemCtorVal, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	r.defineInterfaceToStringTag("DataTransferItem", itemProto)
	_ = r.vm.Set("DataTransferItem", itemCtorVal)
	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("DataTransferItem", itemCtorVal)
		}
	}

	itemsProto := r.vm.NewObject()
	r.dataTransferItemListProto = itemsProto
	itemListCtor := func(call goja.ConstructorCall) *goja.Object {
		panic(r.vm.NewTypeError("Illegal constructor"))
	}
	itemListCtorVal := r.vm.ToValue(itemListCtor)
	itemListCtorObj := itemListCtorVal.(*goja.Object)
	_ = itemListCtorObj.DefineDataProperty("prototype", itemsProto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	_ = itemsProto.DefineDataProperty("constructor", itemListCtorVal, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = itemsProto.DefineDataProperty("add", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.dataTransferItemListAdd(call)
	}), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = itemsProto.DefineDataProperty("remove", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.dataTransferItemListRemove(call)
	}), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = itemsProto.DefineDataProperty("clear", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return r.dataTransferItemListClear(call)
	}), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = itemsProto.DefineAccessorProperty("length", r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		binding, ok := r.dataTransferItemLists[r.asObject(call.This)]
		if !ok || binding.dt == nil || binding.dt.Mode() == dom.DataTransferDisabled {
			return r.vm.ToValue(0)
		}
		return r.vm.ToValue(len(r.ensureDataTransferItemOrder(binding.dt)))
	}), goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_FALSE)
	r.defineInterfaceToStringTag("DataTransferItemList", itemsProto)
	if iterator, err := r.vm.RunString("Array.prototype[Symbol.iterator]"); err == nil {
		_ = itemsProto.DefineDataPropertySymbol(goja.SymIterator, iterator, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	_ = r.vm.Set("DataTransferItemList", itemListCtorVal)

	dtProto := r.vm.NewObject()
	r.dtProto = dtProto
	dtCtor := func(call goja.ConstructorCall) *goja.Object {
		dt := dom.NewDataTransfer()
		return r.wrapDataTransfer(dt)
	}
	dtVal := r.vm.ToValue(dtCtor)
	dtCtorObj := dtVal.(*goja.Object)
	_ = dtCtorObj.DefineDataProperty("prototype", dtProto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	_ = dtProto.DefineDataProperty("constructor", dtVal, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	r.defineInterfaceToStringTag("DataTransfer", dtProto)
	_ = r.vm.Set("DataTransfer", dtVal)

	dragEventCtor := func(call goja.ConstructorCall) *goja.Object {
		eventType := ""
		if len(call.Arguments) > 0 {
			eventType = call.Arguments[0].String()
		}
		dt := dom.NewDataTransfer()
		de := dom.NewDragEvent(eventType, dom.MouseEvent{}, dt)
		return r.wrapEvent(de).(*goja.Object)
	}
	deVal := r.vm.ToValue(dragEventCtor)
	_ = r.vm.Set("DragEvent", deVal)

	if win := r.vm.Get("window"); win != nil {
		if winObj, ok := win.(*goja.Object); ok {
			_ = winObj.Set("DataTransferItemList", itemListCtorVal)
			_ = winObj.Set("DataTransfer", dtVal)
			_ = winObj.Set("DragEvent", deVal)
		}
	}
}

func (r *Runtime) dataTransferItemListAdd(call goja.FunctionCall) goja.Value {
	items := r.asObject(call.This)
	binding, ok := r.dataTransferItemLists[items]
	if !ok || binding.dt == nil {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'add': 1 argument required."))
	}
	dt, obj := binding.dt, binding.transfer
	if dt.Mode() != dom.DataTransferReadWrite {
		return goja.Null()
	}
	file, isObject := call.Argument(0).(*goja.Object)
	if isObject && r.fileValues[file] != nil && r.fileValues[file].isFile {
		files := append(append([]*goja.Object(nil), r.dataTransferFiles[obj]...), file)
		r.updateDataTransferFiles(obj, dt, files)
		if list := r.dataTransferFileLists[obj]; list != nil {
			r.setFileListFiles(list, r.dataTransferFiles[obj])
		}
		return r.dataTransferItemObject(dt, r.ensureDataTransferItemOrder(dt)[len(r.ensureDataTransferItemOrder(dt))-1])
	}
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'add': 2 arguments required for string data."))
	}
	typeValue := strings.ToLower(call.Argument(1).String())
	if dt.HasTypeString(typeValue) {
		panic(r.domError("NotSupportedError", "An item with this type is already present in the drag data store."))
	}
	if !dt.AddStringItem(typeValue, call.Argument(0).String()) {
		return goja.Null()
	}
	r.replaceDataTransferStringOrder(dt, typeValue)
	r.refreshDataTransferItemIndices(dt, items)
	return r.dataTransferStringItem(dt, typeValue)
}

func (r *Runtime) dataTransferItemListRemove(call goja.FunctionCall) goja.Value {
	items := r.asObject(call.This)
	binding, ok := r.dataTransferItemLists[items]
	if !ok || binding.dt == nil {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	if len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'remove': 1 argument required."))
	}
	dt, obj := binding.dt, binding.transfer
	if dt.Mode() != dom.DataTransferReadWrite {
		panic(r.domError("InvalidStateError", "The DataTransferItemList is not in read/write mode."))
	}
	i := int(call.Argument(0).ToInteger())
	order := r.ensureDataTransferItemOrder(dt)
	if i < 0 || i >= len(order) {
		return goja.Undefined()
	}
	item := order[i]
	if item.kind == "file" {
		files := make([]*goja.Object, 0, len(r.dataTransferFiles[obj])-1)
		for j, id := range r.dataTransferFileIDs[obj] {
			if id != item.id && j < len(r.dataTransferFiles[obj]) {
				files = append(files, r.dataTransferFiles[obj][j])
			}
		}
		r.updateDataTransferFiles(obj, dt, files)
		if list := r.dataTransferFileLists[obj]; list != nil {
			r.setFileListFiles(list, r.dataTransferFiles[obj])
		}
	} else {
		dt.RemoveStringItem(item.typeValue)
		r.removeDataTransferStringOrder(dt, item.typeValue)
	}
	items = binding.transfer.Get("items").(*goja.Object)
	r.refreshDataTransferItemIndices(dt, items)
	return goja.Undefined()
}

func (r *Runtime) dataTransferItemListClear(call goja.FunctionCall) goja.Value {
	items := r.asObject(call.This)
	binding, ok := r.dataTransferItemLists[items]
	if !ok || binding.dt == nil {
		panic(r.vm.NewTypeError("Illegal invocation"))
	}
	dt, obj := binding.dt, binding.transfer
	if dt.Mode() != dom.DataTransferReadWrite {
		return goja.Undefined()
	}
	r.updateDataTransferFiles(obj, dt, nil)
	if list := r.dataTransferFileLists[obj]; list != nil {
		r.setFileListFiles(list, nil)
	}
	dt.ClearData()
	r.removeDataTransferStringOrder(dt, "", true)
	items = binding.transfer.Get("items").(*goja.Object)
	r.refreshDataTransferItemIndices(dt, items)
	return goja.Undefined()
}

func (r *Runtime) jsGetAttribute(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 1 {
		return goja.Null()
	}
	name := call.Arguments[0].String()
	if !node.HasAttribute(name) {
		return goja.Null()
	}
	return r.wtf8StringValue(node.GetAttribute(name))
}

func (r *Runtime) jsGetAttributeNS(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'getAttributeNS': 2 arguments required"))
	}
	namespace := ""
	if value := call.Arguments[0]; value != nil && !goja.IsNull(value) && !goja.IsUndefined(value) {
		namespace = value.String()
	}
	localName := call.Arguments[1].String()
	for _, attr := range node.Attr {
		if attr.NamespaceURI == namespace && domAttributeLocalName(attr.Name) == localName {
			return r.wtf8StringValue(attr.Value)
		}
	}
	return goja.Null()
}

func domAttributeLocalName(name string) string {
	if colon := strings.IndexByte(name, ':'); colon >= 0 {
		return name[colon+1:]
	}
	return name
}

func (r *Runtime) jsSetAttribute(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		return goja.Undefined()
	}
	name := call.Arguments[0].String()
	value := jsValueWTF8(call.Arguments[1])
	r.requireAttributeLocalName(name, "setAttribute")
	before, hadValue := node.GetAttribute(name), node.HasAttribute(name)
	beforeDetailsOpen := node.Data == "details" && strings.EqualFold(name, "open") && node.HasAttribute("open")
	r.preparePopoverAttributeChange(node, name, value, true)
	node.SetAttributeQualified(name, value)
	canvasResized := isCanvasDimensionAttribute(node, name)
	if canvasResized {
		r.resetCanvasForAttribute(node)
	}
	if node.Data == "details" && strings.EqualFold(name, "open") {
		r.detailsOpenChanged(node, beforeDetailsOpen, node.HasAttribute("open"), nil)
	} else if node.Data == "details" && strings.EqualFold(name, "name") {
		r.detailsNameChanged(node)
	}
	r.RefreshInputPatternMismatch(node)
	if !hadValue || before != value {
		callbackName := name
		if node.Namespace == dom.NSHTML {
			callbackName = strings.ToLower(name)
		}
		r.notifyCustomElementAttributeChanged(node, callbackName, before, hadValue, value, true, "")
	}
	if strings.HasPrefix(strings.ToLower(name), "on") {
		r.syncEventHandlerContentAttribute(node, name, value, true)
	}
	if dom.IsImageInput(node) && (strings.EqualFold(name, "src") || strings.EqualFold(name, "type")) && node.IsConnected() {
		r.maybeLoadImageInput(node, true)
	}
	if strings.EqualFold(name, "id") && value != "" {
		r.installWindowNamedProperty(value)
	}
	if !hadValue || before != value || canvasResized || node.Data == "details" && strings.EqualFold(name, "open") {
		r.notifyMutation()
	}
	var old *string
	if hadValue {
		old = &before
	}
	attrName := domAttributeLocalName(name)
	if node.Namespace == dom.NSHTML {
		attrName = strings.ToLower(attrName)
	}
	r.notifyAttributeMutation(node, "", attrName, old)
	return goja.Undefined()
}

func (r *Runtime) jsSetAttributeNS(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 3 {
		return goja.Undefined()
	}
	var ns string
	if nsArg := call.Arguments[0]; nsArg != nil && !goja.IsNull(nsArg) && !goja.IsUndefined(nsArg) {
		ns = nsArg.String()
	}
	name := call.Arguments[1].String()
	value := jsValueWTF8(call.Arguments[2])
	if _, _, exception := validateDOMAttributeQName(ns, name); exception != "" {
		panic(r.domError(exception, "Failed to execute 'setAttributeNS': the qualified name is not valid"))
	}
	before, hadAttribute := node.GetAttributeNS(ns, name)
	beforeOpen := node.HasAttribute(name) && node.GetAttribute(name) != ""
	beforeDetailsOpen := ns == "" && node.Data == "details" && strings.EqualFold(name, "open") && node.HasAttribute("open")
	changed := node.SetAttributeNS(ns, name, value)
	canvasResized := ns == "" && isCanvasDimensionAttribute(node, name)
	if canvasResized {
		r.resetCanvasForAttribute(node)
	}
	if ns == "" && node.Data == "details" && strings.EqualFold(name, "open") {
		r.detailsOpenChanged(node, beforeDetailsOpen, node.HasAttribute("open"), nil)
	} else if ns == "" && node.Data == "details" && strings.EqualFold(name, "name") {
		r.detailsNameChanged(node)
	}
	r.RefreshInputPatternMismatch(node)
	if changed {
		localName := name
		if colon := strings.IndexByte(localName, ':'); colon >= 0 {
			localName = localName[colon+1:]
		}
		r.notifyCustomElementAttributeChanged(node, localName, before, hadAttribute, value, true, ns)
	}
	if ns == "" && strings.HasPrefix(strings.ToLower(name), "on") {
		r.syncEventHandlerContentAttribute(node, name, value, true)
	}
	if ns == "" && node.Data == "details" && strings.EqualFold(name, "open") && beforeOpen != node.HasAttribute(name) {
		changed = true
	}
	var old *string
	if hadAttribute {
		old = &before
	}
	r.notifyAttributeMutation(node, ns, domAttributeLocalName(name), old)
	if changed || canvasResized {
		r.notifyMutation()
	}
	return goja.Undefined()
}

func (r *Runtime) jsRemoveAttribute(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 1 {
		return goja.Undefined()
	}
	name := call.Arguments[0].String()
	lower := strings.ToLower(name)
	changed := node.HasAttribute(name)
	if !changed {
		return goja.Undefined()
	}
	oldValue := node.GetAttribute(name)
	removedName, removedNamespace := "", ""
	for _, attr := range node.Attr {
		if attributeNameForLookup(node, attr.Name) == attributeNameForLookup(node, name) {
			removedName, removedNamespace = attr.Name, attr.NamespaceURI
			break
		}
	}
	beforeDetailsOpen := node.Data == "details" && strings.EqualFold(name, "open") && node.HasAttribute("open")
	r.preparePopoverAttributeChange(node, name, "", false)
	node.RemoveAttribute(name)
	r.detachAttributeNode(node, removedNamespace, removedName)
	if isCanvasDimensionAttribute(node, name) {
		r.resetCanvasForAttribute(node)
	}
	if node.Data == "details" && strings.EqualFold(name, "open") {
		r.detailsOpenChanged(node, beforeDetailsOpen, node.HasAttribute("open"), nil)
	} else if node.Data == "details" && strings.EqualFold(name, "name") {
		r.detailsNameChanged(node)
	}
	r.RefreshInputPatternMismatch(node)
	r.notifyCustomElementAttributeChanged(node, lower, oldValue, true, "", false, "")
	old := oldValue
	r.notifyAttributeMutation(node, "", domAttributeLocalName(name), &old)
	if strings.HasPrefix(lower, "on") {
		r.syncEventHandlerContentAttribute(node, name, "", false)
	}
	r.notifyMutation()
	return goja.Undefined()
}

func (r *Runtime) jsRemoveAttributeNS(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		return goja.Undefined()
	}
	namespace := ""
	if value := call.Arguments[0]; value != nil && !goja.IsNull(value) && !goja.IsUndefined(value) {
		namespace = value.String()
	}
	localName := call.Arguments[1].String()
	beforeDetailsOpen := namespace == "" && node.Data == "details" && strings.EqualFold(localName, "open") && node.HasAttribute("open")
	oldValue, hadAttribute := "", false
	removedName := ""
	for _, attr := range node.Attr {
		name := attr.Name
		if namespace != "" {
			name = domAttributeLocalName(name)
		}
		if attr.NamespaceURI == namespace && name == localName {
			oldValue, hadAttribute = attr.Value, true
			removedName = attr.Name
			break
		}
	}
	if node.RemoveAttributeNS(namespace, localName) {
		r.detachAttributeNode(node, namespace, removedName)
		if namespace == "" && isCanvasDimensionAttribute(node, localName) {
			r.resetCanvasForAttribute(node)
		}
		if namespace == "" && node.Data == "details" && strings.EqualFold(localName, "open") {
			r.detailsOpenChanged(node, beforeDetailsOpen, node.HasAttribute("open"), nil)
		} else if namespace == "" && node.Data == "details" && strings.EqualFold(localName, "name") {
			r.detailsNameChanged(node)
		}
		r.RefreshInputPatternMismatch(node)
		r.notifyCustomElementAttributeChanged(node, localName, oldValue, hadAttribute, "", false, namespace)
		old := oldValue
		r.notifyAttributeMutation(node, namespace, localName, &old)
		r.notifyMutation()
	}
	return goja.Undefined()
}

func (r *Runtime) jsToggleAttribute(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) == 0 {
		panic(r.vm.NewTypeError("Failed to execute 'toggleAttribute': 1 argument required"))
	}
	name := call.Arguments[0].String()
	r.requireAttributeLocalName(name, "toggleAttribute")
	has := node.HasAttribute(name)
	beforeDetailsOpen := node.Data == "details" && strings.EqualFold(name, "open") && has
	forcePresent := !has
	if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) {
		forcePresent = call.Arguments[1].ToBoolean()
	}
	if forcePresent == has {
		return r.vm.ToValue(has)
	}
	callbackName := name
	if node.Namespace == dom.NSHTML {
		callbackName = strings.ToLower(name)
	}
	if forcePresent {
		r.preparePopoverAttributeChange(node, name, "", true)
		node.SetAttribute(name, "")
		r.notifyCustomElementAttributeChanged(node, callbackName, "", false, "", true, "")
		r.notifyAttributeMutation(node, "", domAttributeLocalName(name), nil)
	} else {
		oldValue := node.GetAttribute(name)
		r.preparePopoverAttributeChange(node, name, "", false)
		node.RemoveAttribute(name)
		r.notifyCustomElementAttributeChanged(node, callbackName, oldValue, true, "", false, "")
		r.notifyAttributeMutation(node, "", domAttributeLocalName(name), &oldValue)
	}
	if node.Data == "details" && strings.EqualFold(name, "open") {
		r.detailsOpenChanged(node, beforeDetailsOpen, node.HasAttribute("open"), nil)
	} else if node.Data == "details" && strings.EqualFold(name, "name") {
		r.detailsNameChanged(node)
	}
	if isCanvasDimensionAttribute(node, name) {
		r.resetCanvasForAttribute(node)
	}
	r.RefreshInputPatternMismatch(node)
	r.notifyMutation()
	return r.vm.ToValue(forcePresent)
}

func (r *Runtime) jsHasAttribute(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 1 {
		return r.vm.ToValue(false)
	}
	return r.vm.ToValue(node.HasAttribute(call.Arguments[0].String()))
}

func (r *Runtime) jsHasAttributeNS(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'hasAttributeNS': 2 arguments required"))
	}
	namespace := ""
	if value := call.Arguments[0]; value != nil && !goja.IsNull(value) && !goja.IsUndefined(value) {
		namespace = value.String()
	}
	localName := call.Arguments[1].String()
	for _, attr := range node.Attr {
		if attr.NamespaceURI != namespace {
			continue
		}
		if namespace == "" {
			if attr.Name == localName {
				return r.vm.ToValue(true)
			}
			continue
		}
		if domAttributeLocalName(attr.Name) == localName {
			return r.vm.ToValue(true)
		}
	}
	return r.vm.ToValue(false)
}

func (r *Runtime) currentDocumentElement() *dom.Node {
	return documentElementOf(r.domDoc)
}

func (r *Runtime) currentDocumentChild(name string) *dom.Node {
	return documentChildOf(r.domDoc, name)
}

func (r *Runtime) currentDocumentBody() *dom.Node {
	return documentBodyOf(r.domDoc)
}

func (r *Runtime) currentDocumentDoctype() *dom.Node {
	return documentDoctypeOf(r.domDoc)
}

func (r *Runtime) jsRemove(call goja.FunctionCall) goja.Value {
	node := r.getNode(call.This)
	if node == nil || node.Parent == nil {
		return goja.Undefined()
	}
	wasLive := r.nodeIsLive(node)
	parent := node.Parent
	r.preserveCustomElementRegistryForDetachedNode(node)
	if r.hasLiveRanges() {
		r.adjustLiveRangesForNodeRemoval(parent, node, childIndex(parent, node))
	}
	if root := parent.ShadowRoot; root == nil || !root.RemoveChild(node) {
		parent.RemoveChild(node)
	}
	r.markRadioGroupsDirtyForNodes([]*dom.Node{node})
	if wasLive {
		r.releaseNodes([]*dom.Node{node})
	}
	r.notifyMutation()
	r.invokeDisconnectedCallbacks(node)
	return goja.Undefined()
}

func (r *Runtime) jsGetElementByID(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil || len(call.Arguments) < 1 {
		return goja.Null()
	}
	id := call.Arguments[0].String()
	node := r.domDoc.ElementByID(id)
	if node == nil {
		return goja.Null()
	}
	return r.wrapNode(node)
}

func (r *Runtime) jsGetElementsByClassName(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil || len(call.Arguments) < 1 {
		return r.newLiveHTMLCollection(nil, "", "")
	}
	return r.newLiveHTMLCollection(&r.domDoc.Node, "", call.Arguments[0].String())
}

func (r *Runtime) jsGetElementsByTagName(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil || len(call.Arguments) < 1 {
		return r.newLiveHTMLCollection(nil, "", "")
	}
	return r.newLiveHTMLCollection(&r.domDoc.Node, call.Arguments[0].String(), "")
}

func (r *Runtime) jsCreateElement(call goja.FunctionCall) goja.Value {
	return r.jsCreateElementInDocument(call, r.domDoc, r.customElementRegistryForDocument(r.domDoc))
}

func (r *Runtime) jsCreateElementInDocument(call goja.FunctionCall, doc *dom.Document, defaultRegistry *CustomElementRegistry) goja.Value {
	if doc == nil || len(call.Arguments) < 1 {
		return goja.Null()
	}
	tag := call.Arguments[0].String()
	if !doc.IsXML {
		tag = asciiLowerString(tag)
	}
	r.requireElementLocalName(tag, "createElement")
	node := doc.NewElement(tag)
	if !doc.IsXML || strings.EqualFold(doc.ContentType, "application/xhtml+xml") {
		node.Namespace = dom.NSHTML
		node.NamespaceURI = "http://www.w3.org/1999/xhtml"
	} else {
		node.Namespace = dom.NSOther
		node.NamespaceURI = ""
	}
	if node.Namespace == dom.NSHTML && dom.IsValidCustomElementName(tag) {
		node.CustomElementUndefined = true
	}
	var is string
	customizedBuiltInRequested := false
	registry := defaultRegistry
	explicitNullRegistry := false
	if len(call.Arguments) > 1 {
		if options, ok := call.Arguments[1].(*goja.Object); ok && options != nil {
			if registryValue := options.Get("customElementRegistry"); registryValue != nil && !goja.IsUndefined(registryValue) {
				if goja.IsNull(registryValue) {
					registry = nil
					explicitNullRegistry = true
				} else if registryObject, ok := registryValue.(*goja.Object); ok {
					registry = r.customElementRegistryObjects[registryObject]
					if registry == nil {
						panic(r.vm.NewTypeError("The customElementRegistry option is not a CustomElementRegistry"))
					}
				} else {
					panic(r.vm.NewTypeError("The customElementRegistry option is not a CustomElementRegistry"))
				}
			}
			if isValue := options.Get("is"); isValue != nil && !goja.IsUndefined(isValue) && !goja.IsNull(isValue) {
				customizedBuiltInRequested = true
				is = isValue.String()
			}
		}
	}
	if customizedBuiltInRequested {
		node.CustomElementUndefined = true
	}
	if r.customElementNodeRegistries == nil {
		r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
	}
	r.customElementNodeRegistries[node] = registry
	if explicitNullRegistry {
		r.customElementNullRegistryLocks[node] = true
	}
	r.associateScopedRegistryWithDocument(registry, doc)
	wrapped := r.wrapNode(node)
	if node.Namespace == dom.NSHTML {
		if def := r.customElementDefinitionIn(registry, tag); def != nil && def.extends == "" {
			r.upgradeElementInRegistry(node, def, true, true, registry)
			return wrapped
		}
	}
	if is != "" && node.Namespace == dom.NSHTML {
		if dom.IsValidCustomElementName(is) {
			node.CustomElementUndefined = true
		}
		if r.customElementCandidates == nil {
			r.customElementCandidates = make(map[*dom.Node]string)
		}
		r.customElementCandidates[node] = is
		if def := r.customElementDefinitionIn(registry, is); def != nil && def.extends == tag {
			node.SetAttribute("is", is)
			r.upgradeElementInRegistry(node, def, true, false, registry)
		}
	}
	return wrapped
}

func (r *Runtime) jsCreateElementNS(call goja.FunctionCall) goja.Value {
	return r.jsCreateElementNSInDocument(call, r.domDoc)
}

func (r *Runtime) jsCreateElementNSInDocument(call goja.FunctionCall, doc *dom.Document) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'createElementNS': 2 arguments required"))
	}
	if doc == nil {
		return goja.Null()
	}
	namespace := ""
	if value := call.Argument(0); value != nil && !goja.IsNull(value) && !goja.IsUndefined(value) {
		namespace = value.String()
	}
	qualifiedName := call.Arguments[1].String()
	prefix, localName, exception := validateDOMElementQName(namespace, qualifiedName)
	if exception != "" {
		panic(r.domError(exception, "The namespace and qualified name are not valid for an element"))
	}
	node := doc.NewElement(qualifiedName)
	switch namespace {
	case "http://www.w3.org/1999/xhtml":
		node.Namespace = dom.NSHTML
	case "http://www.w3.org/2000/svg":
		node.Namespace = dom.NSSVG
	case "http://www.w3.org/1998/Math/MathML":
		node.Namespace = dom.NSMathML
	default:
		node.Namespace = dom.NSOther
	}
	node.NamespaceURI = namespace
	if node.Namespace == dom.NSHTML && dom.IsValidCustomElementName(localName) {
		node.CustomElementUndefined = true
	}
	var customDefinition *customElementDefinition
	if namespace == "http://www.w3.org/1999/xhtml" {
		customDefinition = r.customElementDefinition(localName)
	}
	if customDefinition != nil {
		node.Data = localName
		node.Prefix = ""
	} else {
		node.Data = qualifiedName
		node.Prefix = prefix
	}
	node.DataAtom = dom.Lookup(localName)
	registry := r.customElementRegistryForDocument(doc)
	explicitNullRegistry := false
	if len(call.Arguments) > 2 {
		if options, ok := call.Arguments[2].(*goja.Object); ok && options != nil {
			if registryValue := options.Get("customElementRegistry"); registryValue != nil && !goja.IsUndefined(registryValue) {
				if goja.IsNull(registryValue) {
					registry = nil
					explicitNullRegistry = true
				} else if registryObject, ok := registryValue.(*goja.Object); ok {
					registry = r.customElementRegistryObjects[registryObject]
					if registry == nil {
						panic(r.vm.NewTypeError("The customElementRegistry option is not a CustomElementRegistry"))
					}
				} else {
					panic(r.vm.NewTypeError("The customElementRegistry option is not a CustomElementRegistry"))
				}
			}
		}
	}
	if r.customElementNodeRegistries == nil {
		r.customElementNodeRegistries = make(map[*dom.Node]*CustomElementRegistry)
	}
	r.customElementNodeRegistries[node] = registry
	if explicitNullRegistry {
		r.customElementNullRegistryLocks[node] = true
	}
	r.associateScopedRegistryWithDocument(registry, doc)
	if namespace == "http://www.w3.org/1999/xhtml" {
		customDefinition = r.customElementDefinitionIn(registry, localName)
		if customDefinition != nil && customDefinition.extends == "" {
			r.upgradeElementInRegistry(node, customDefinition, true, true, registry)
			node.Data = qualifiedName
			node.Prefix = prefix
			return r.wrapNode(node)
		}
		if len(call.Arguments) > 2 {
			if options, ok := call.Arguments[2].(*goja.Object); ok && options != nil {
				if isValue := options.Get("is"); isValue != nil && !goja.IsUndefined(isValue) && !goja.IsNull(isValue) {
					node.CustomElementUndefined = true
					is := isValue.String()
					if is != "" {
						if r.customElementCandidates == nil {
							r.customElementCandidates = make(map[*dom.Node]string)
						}
						r.customElementCandidates[node] = is
						if def := r.customElementDefinitionIn(registry, is); def != nil && def.extends == localName {
							node.Data = localName
							node.Prefix = ""
							r.upgradeElementInRegistry(node, def, true, false, registry)
							node.Data = qualifiedName
							node.Prefix = prefix
						}
					}
				}
			}
		}
	}
	return r.wrapNode(node)
}

func (r *Runtime) jsCreateTextNode(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil || len(call.Arguments) < 1 {
		return goja.Null()
	}
	text := call.Arguments[0].String()
	node := r.domDoc.NewText(text)
	return r.wrapNode(node)
}

func (r *Runtime) jsConstructTextNode(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil {
		return goja.Null()
	}
	data := ""
	if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
		data = call.Arguments[0].String()
	}
	return r.wrapNode(r.domDoc.NewText(data))
}

func (r *Runtime) jsCreateComment(call goja.FunctionCall) goja.Value {
	if r.domDoc == nil {
		return goja.Null()
	}
	data := ""
	if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
		data = call.Arguments[0].String()
	}
	return r.wrapNode(r.domDoc.NewComment(data))
}

func (r *Runtime) jsCreateProcessingInstruction(call goja.FunctionCall) goja.Value {
	if len(call.Arguments) < 2 {
		panic(r.vm.NewTypeError("Failed to execute 'createProcessingInstruction': 2 arguments required"))
	}
	if r.domDoc == nil || !validXMLQName(call.Arguments[0].String()) {
		panic(r.domError("InvalidCharacterError", "The processing instruction target is not a valid XML name"))
	}
	target, data := call.Arguments[0].String(), call.Arguments[1].String()
	if strings.Contains(data, "?>") {
		panic(r.domError("InvalidCharacterError", "Processing instruction data must not contain ?>"))
	}
	return r.wrapNode(r.domDoc.NewProcessingInstruction(target, data))
}

var voidElements = map[string]bool{
	"br": true, "hr": true, "img": true, "input": true,
	"meta": true, "link": true, "area": true, "base": true,
	"col": true, "embed": true, "param": true, "source": true,
	"track": true, "wbr": true,
}

func (r *Runtime) serializeChildren(node *dom.Node) string {
	var sb strings.Builder
	r.serializeChildrenSeen(&sb, node, make(map[*dom.Node]struct{}))
	return sb.String()
}

func (r *Runtime) serializeChildrenSeen(sb *strings.Builder, node *dom.Node, seen map[*dom.Node]struct{}) {
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		if _, exists := seen[child]; exists {
			break
		}
		if child.Type == dom.NodeText && rawTextSerializationElement(node) {
			sb.WriteString(child.DataContent)
		} else {
			r.serializeNodeSeen(sb, child, seen)
		}
		child = next
	}
}

func rawTextSerializationElement(node *dom.Node) bool {
	if node == nil || !node.Element() || node.Namespace != dom.NSHTML {
		return false
	}
	switch strings.ToLower(node.Data) {
	case "noscript":
		return !insideTemplateContents(node)
	case "iframe", "noembed", "noframes", "plaintext", "script", "style", "xmp":
		return true
	default:
		return false
	}
}

func insideTemplateContents(node *dom.Node) bool {
	for current := node; current != nil; current = current.Parent {
		if current.Type == dom.NodeDocumentFragment && current.TemplateHost != nil {
			return true
		}
	}
	return false
}

func (r *Runtime) serializeNode(sb *strings.Builder, n *dom.Node) {
	r.serializeNodeSeen(sb, n, make(map[*dom.Node]struct{}))
}

func (r *Runtime) serializeNodeSeen(sb *strings.Builder, n *dom.Node, seen map[*dom.Node]struct{}) {
	if n == nil {
		return
	}
	if _, exists := seen[n]; exists {
		return
	}
	seen[n] = struct{}{}
	switch n.Type {
	case dom.NodeText:
		sb.WriteString(escapeHTML(n.DataContent))
	case dom.NodeElement:
		tag := strings.ToLower(n.Data)
		sb.WriteString("<")
		sb.WriteString(tag)
		if !n.HasAttribute("is") && r.customElementCandidates != nil {
			if is := r.customElementCandidates[n]; is != "" {
				sb.WriteString(` is="`)
				sb.WriteString(escapeAttr(is))
				sb.WriteString(`"`)
			}
		}
		for _, a := range n.Attr {
			sb.WriteString(" ")
			sb.WriteString(a.Name)
			sb.WriteString(`="`)
			sb.WriteString(escapeAttr(a.Value))
			sb.WriteString(`"`)
		}
		if voidElements[tag] {
			sb.WriteString(">")
			return
		}
		sb.WriteString(">")
		children := n
		if n.IsHTMLTemplate() {
			children = n.TemplateContent()
		}
		r.serializeChildrenSeen(sb, children, seen)
		sb.WriteString("</")
		sb.WriteString(tag)
		sb.WriteString(">")
	case dom.NodeComment:
		sb.WriteString("<!--")
		sb.WriteString(n.DataContent)
		sb.WriteString("-->")
	}
}

func escapeHTML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\u00a0", "&nbsp;")
	return s
}

func escapeAttr(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

func (r *Runtime) notifyMutation() {
	r.reconcileSlotChanges()
	r.reconcileDirtyRadioGroups()
	r.clampTrackedTextControlSelections()
	r.mu.Lock()
	r.mutations++
	r.mu.Unlock()
	if state := r.cssomState(); state != nil {
		state.mu.Lock()
		state.ownersOK = false
		state.cachedOK = false
		state.mu.Unlock()
	}
	if r.opts.OnMutation != nil {
		r.opts.OnMutation()
	}
}

func (r *Runtime) ChainOnMutation(fn func()) {
	if fn == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if prev := r.opts.OnMutation; prev != nil {
		r.opts.OnMutation = func() { prev(); fn() }
	} else {
		r.opts.OnMutation = fn
	}
}

func (r *Runtime) ChainOnFocusChange(fn func(*dom.Node, bool)) {
	if r == nil || fn == nil {
		return
	}
	if prev := r.opts.OnFocusChange; prev != nil {
		r.opts.OnFocusChange = func(node *dom.Node, focused bool) {
			prev(node, focused)
			fn(node, focused)
		}
	} else {
		r.opts.OnFocusChange = fn
	}
}

func (r *Runtime) ChainOnViewportScroll(fn func(x, y float64)) {
	if r == nil || fn == nil {
		return
	}
	if prev := r.opts.OnViewportScroll; prev != nil {
		r.opts.OnViewportScroll = func(x, y float64) {
			prev(x, y)
			fn(x, y)
		}
	} else {
		r.opts.OnViewportScroll = fn
	}
}

func (r *Runtime) SetSegmentTabNavigation(fn func(backwards bool) bool) {
	if r == nil || fn == nil {
		return
	}
	_ = r.vm.Set("__goosieSegmentTabNavigation", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(fn(call.Argument(0).ToBoolean()))
	})
}

func (r *Runtime) ChainOnTestDriverKeyDefault(fn func(key string, shift, ctrl, alt, meta bool)) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnTestDriverKeyDefault
	if previous != nil {
		r.opts.OnTestDriverKeyDefault = func(key string, shift, ctrl, alt, meta bool) {
			previous(key, shift, ctrl, alt, meta)
			fn(key, shift, ctrl, alt, meta)
		}
	} else {
		r.opts.OnTestDriverKeyDefault = fn
	}
}

func (r *Runtime) ChainOnTestDriverKeyDefaultAt(fn func(target *dom.Node, key string, shift, ctrl, alt, meta bool)) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnTestDriverKeyDefaultAt
	if previous != nil {
		r.opts.OnTestDriverKeyDefaultAt = func(target *dom.Node, key string, shift, ctrl, alt, meta bool) {
			previous(target, key, shift, ctrl, alt, meta)
			fn(target, key, shift, ctrl, alt, meta)
		}
	} else {
		r.opts.OnTestDriverKeyDefaultAt = fn
	}
}

func (r *Runtime) ChainOnFocusRestore(fn func(*dom.Node)) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnFocusRestore
	if previous != nil {
		r.opts.OnFocusRestore = func(node *dom.Node) {
			previous(node)
			fn(node)
		}
	} else {
		r.opts.OnFocusRestore = fn
	}
}

func (r *Runtime) ChainOnUserInput(fn func(*dom.Node) bool) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.OnUserInput
	if previous != nil {
		r.opts.OnUserInput = func(node *dom.Node) bool {
			previousResult := previous(node)
			return fn(node) || previousResult
		}
	} else {
		r.opts.OnUserInput = fn
	}
}

func (r *Runtime) ChainActiveElementProvider(fn func() *dom.Node) {
	if r == nil || fn == nil {
		return
	}
	previous := r.opts.ActiveElement
	r.opts.ActiveElement = func() *dom.Node {
		if active := fn(); active != nil {
			return active
		}
		if previous != nil {
			return previous()
		}
		return nil
	}
}
