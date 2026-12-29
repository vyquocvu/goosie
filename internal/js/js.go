package js

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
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

	runtimeFontState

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
	runtimeCSSOMWrapperState
	selectorPlans        map[string]*selectorPlan
	xpathEvaluatorProto  *goja.Object
	xpathExpressionProto *goja.Object
	xpathResultProto     *goja.Object
	xpathExpressions     map[*goja.Object]*xpathCompiled
	xpathResults         map[*goja.Object]*xpathResultState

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

	runtimeScrollState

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

	r.setupDOMGlobals()
	doc := r.setupDOMDocumentMethods()
	docNID := r.nextNID
	r.nextNID++
	r.nodeRegistry[docNID] = &r.domDoc.Node
	_ = doc.Set("__nid__", docNID)
	r.nodeWrappers[docNID] = doc
	r.wrapCache[&r.domDoc.Node] = docNID
	r.setupDOMDocumentTail(doc, docNID)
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

func (r *Runtime) setupDOMGlobals() {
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

}

func (r *Runtime) setupDOMDocumentMethods() *goja.Object {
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

	return doc
}

func (r *Runtime) setupDOMDocumentTail(doc *goja.Object, docNID int) {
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
