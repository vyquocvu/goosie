package js

import (
	"io"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/media"
)

type runtimeCSSOMWrapperState struct {
	styleObjects          map[*dom.Node]*goja.Object
	cssStyleSheetObjects  map[*dom.Node]*goja.Object
	styleSheetLists       map[*dom.Document]goja.Value
	cssomStatePtr         *cssomRuntimeState
	cssRuleLists          map[*dom.Node]*cachedCSSRules
	cssMediaLists         map[*dom.Node]goja.Value
	sheetDisabled         map[*dom.Node]bool
	cssRuleListObjects    map[*dom.Node]cachedCSSRuleList
	cssomCollectionProtos map[string]*goja.Object
	cssomCollections      map[*goja.Object]string
	cssSheetOwners        map[*goja.Object]*dom.Node
	cssMediaListStates    map[*goja.Object]*mediaListState
	cssRuleWrappers       map[*goja.Object]cssRuleInfo
	ruleStyleObjects      map[*goja.Object]*goja.Object
	fontsMu               sync.Mutex
	fontsReady            *promiseObj
	fontsFaceSet          *goja.Object
	fontsReadyResolved    bool
	fontFaceStates        map[*goja.Object]*fontFaceState
	fontFamilyLoader      func(families []string) int
	loadedFontFamilies    func() []string
	pendingFontCount      func() int
	canvasCustomFont      canvasCustomFontFaceFunc
}

type runtimeScrollState struct {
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
}

type runtimeHookState struct {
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
	dialogProvider           DialogHandler
	findProvider             FindProvider
	printProvider            PrintProvider
}

type executionState struct {
	mu                   sync.Mutex
	timers               map[int]*timer
	nextTimerID          int
	inDeferScript        bool
	timerNesting         int
	scriptExecutionDepth int
	currentScript        *dom.Node
	timedOut             atomic.Bool
	scriptBytesAdmitted  atomic.Int64
	microtasks           []func() error
	mutBudget            MutationBudget
	subBudget            SubresourceBudget
	consoleOut           io.Writer
	consoleMu            sync.Mutex
	consoleLogs          []ConsoleEntry
}

type messagingState struct {
	broadcastStateMu sync.Mutex
	broadcastState   *broadcastState
	eventSourceMu    sync.Mutex
	eventSources     []*eventSource
}

type performanceState struct {
	perfEntries   []perfEntry
	perfObservers []*perfObserver
	perfMu        sync.Mutex
	pendingPerf   []perfEntry
}

type domSelectionState struct {
	domDoc                *dom.Document
	history               *historyObj
	selection             *jsSelection
	textControlSelections map[*dom.Node]textControlSelection
	documentSelections    map[*dom.Document]*jsSelection
	selectionWrappers     map[*jsSelection]*goja.Object
	nodeRegistry          map[int]*dom.Node
}

type eventObserverState struct {
	genericEventTargets map[*goja.Object][]*genericEventListener
	currentEventStack   []goja.Value
	resizeSt            *resizeState
	intersectionSt      *intersectionState
	legacyWindowEvent   goja.Value
	activeEventObjects  map[*dom.Event]goja.Value
}

type popoverDialogState struct {
	popoverToggleTasks        map[*dom.Node][]*popoverToggleTask
	detailsToggleTasks        map[*dom.Node]*detailsToggleTask
	detailsInitialToggleDocs  map[*dom.Document]bool
	detailsInitialToggleNodes map[*dom.Node]bool
	dialogFocusReturn         map[*dom.Node]*dom.Node
	popoverTransitions        map[*dom.Node]bool
	popoverFocusTransitions   map[*dom.Node]bool
	popoverInvokers           map[*dom.Node]*dom.Node
	popoverTransitionSources  map[*dom.Node]*dom.Node
	popoverBeforeToggleDepth  int
	testDriverPointerDown     map[string]*dom.Node
	pseudoElements            map[string]goja.Value
	showingPopovers           map[*dom.Node]bool
	popoverReentrantClose     map[*dom.Node]bool
}

type nodeTreeState struct {
	attributeValues           map[*goja.Object]*jsAttribute
	nextNID                   int
	documentPositionOrder     map[*dom.Node]uint64
	nextDocumentPositionOrder uint64
	parserWriteBuffer         strings.Builder
	parserWriteDepth          int
	wrapCache                 map[*dom.Node]int
	nodeWrappers              map[int]*goja.Object
	nodeIterators             []*nodeIterator
	nodeRemovalObservers      map[*dom.Document]func()
}

type nodeProtoState struct {
	nodeProto                       *goja.Object
	eventTargetProto                *goja.Object
	elementProto                    *goja.Object
	svgElementProto                 *goja.Object
	svgTagProtos                    map[string]*goja.Object
	svgIfaceProtos                  map[string]*goja.Object
	svgAnimCache                    map[svgAnimCacheKey]*goja.Object
	svgLenSources                   map[*goja.Object]svgLenSource
	svgAngSources                   map[*goja.Object]svgAngSource
	svgNumSources                   map[*goja.Object]svgNumSource
	svgTransformSources             map[*goja.Object]*svgTransformState
	svgCSSRuleProto                 *goja.Object
	svgTimelines                    map[*dom.Node]*svgAnimTimeline
	htmlElementProto                *goja.Object
	unknownElementProto             *goja.Object
	htmlCollectionProto             *goja.Object
	htmlOptionsCollectionProto      *goja.Object
	htmlFormControlsCollectionProto *goja.Object
	radioNodeListProto              *goja.Object
	documentProto                   *goja.Object
	xmlDocumentProto                *goja.Object
	documentTypeProto               *goja.Object
	documentFragmentProto           *goja.Object
	tagProtos                       map[string]*goja.Object
	ifaceCtors                      map[string]*goja.Object
	namedFnFactories                map[string]*goja.Object
	lazyHTMLInterfaces              map[string]bool
	characterDataProto              *goja.Object
	textProto                       *goja.Object
	commentProto                    *goja.Object
	processingInstructionProto      *goja.Object
	attrProto                       *goja.Object
	shadowRootProto                 *goja.Object
}

type cssProtoState struct {
	cssStyleSheetProto            *goja.Object
	cssRuleProto                  *goja.Object
	cssStyleRuleProto             *goja.Object
	cssImportRuleProto            *goja.Object
	cssGroupingRuleProto          *goja.Object
	cssMediaRuleProto             *goja.Object
	cssMediaInnerRules            map[*goja.Object][]*goja.Object
	cssMediaInnerLists            map[*goja.Object]goja.Value
	cssMediaRuleLists             map[*goja.Object]goja.Value
	cssFontFeatureValuesRuleProto *goja.Object
	cssFontPaletteValuesRuleProto *goja.Object
	cssFontFaceRuleProto          *goja.Object
	cssFontFaceDescriptorsProto   *goja.Object
	cssFontFeatureValuesMapProto  *goja.Object
	fontFeatureValueMapStates     map[*goja.Object]map[string][]int
	windowProto                   *goja.Object
	fontFeatureValueMaps          map[*goja.Object]map[string]*goja.Object
	cssStyleDeclarationProto      *goja.Object
	ruleStyleDeclarations         map[*goja.Object]*ruleStyleDeclaration
	selectorPlans                 map[string]*selectorPlan
	xpathEvaluatorProto           *goja.Object
	xpathExpressionProto          *goja.Object
	xpathResultProto              *goja.Object
	xpathExpressions              map[*goja.Object]*xpathCompiled
	xpathResults                  map[*goja.Object]*xpathResultState
}

type blobFileState struct {
	fileListProto        *goja.Object
	imageDataProto       *goja.Object
	imageDataObjects     map[*goja.Object]struct{}
	imageBitmapProto     *goja.Object
	imageBitmapObjects   map[*goja.Object]*imageBitmapData
	indexedDBDateGetTime goja.Callable
	offscreenCanvasProto *goja.Object
	offscreenCanvases    map[*goja.Object]*offscreenCanvasData
	responseProto        *goja.Object
	blobProto            *goja.Object
	fileProto            *goja.Object
	fileValues           map[*goja.Object]*browserFile
	objectURLMu          sync.Mutex
	objectURLs           map[string][]byte
	objectURLBytes       int64
	formDataValues       map[*goja.Object]*formDataList
	fileReaderStates     map[*goja.Object]*fileReaderState
	fileListValues       map[*goja.Object][]*goja.Object
}

type domCollectionState struct {
	tokenListObjects          map[domTokenListKey]*goja.Object
	domTokenListProto         *goja.Object
	domTokenListStates        map[*goja.Object]*domTokenList
	attributesObjects         map[*dom.Node]*goja.Object
	attributesNodes           map[*goja.Object]*dom.Node
	namedNodeMapProto         *goja.Object
	childNodeLists            map[*dom.Node]goja.Value
	liveCollections           map[*goja.Object]*liveCollectionFns
	attributeNodes            map[*dom.Node]map[string]*goja.Object
	ariaElementReferences     map[*dom.Node]map[string]goja.Value
	ariaElementListReferences map[*dom.Node]map[string]goja.Value
	formElementCollections    map[*dom.Node]*goja.Object
	documentFormCollections   map[*dom.Node]*goja.Object
	documentNamedCollections  map[string]map[*dom.Node]*goja.Object
	fieldsetElements          map[*dom.Node]*goja.Object
	selectOptionsCollections  map[*dom.Node]*goja.Object
	selectSelectedCollections map[*dom.Node]*goja.Object
	formSubmissionInProgress  map[*dom.Node]bool
	constructingFormEntryList map[*dom.Node]bool
	formResetInProgress       map[*dom.Node]bool
	formValidationInProgress  map[*dom.Node]bool
	radioGroupsDirty          bool
	formControlValidities     map[*dom.Node]*goja.Object
	validityControlNodes      map[*goja.Object]*dom.Node
	validityProto             *goja.Object
	activeSubmitter           *dom.Node
	activationFormFrames      []*dom.Node
}

type clipboardDataTransferState struct {
	wasmMemories               map[*goja.Object]*wasmMemoryState
	inputFiles                 map[*dom.Node][]*goja.Object
	inputFileLists             map[*dom.Node]*goja.Object
	dataTransferFiles          map[*goja.Object][]*goja.Object
	dataTransferFilesByStore   map[*dom.DataTransferStore][]*goja.Object
	dataTransferFileIDs        map[*goja.Object][]uint64
	dataTransferFileIDsByStore map[*dom.DataTransferStore][]uint64
	dataTransferFileLists      map[*goja.Object]*goja.Object
	dataTransferFileModes      map[*goja.Object]dom.DataTransferMode
	dataTransferItems          map[*goja.Object]map[string]*goja.Object
	dataTransferItemOrder      map[*dom.DataTransferStore][]dataTransferItemRef
	dataTransferItemIndexCount map[*goja.Object]int
	dataTransferItemProto      *goja.Object
	dataTransferItemListProto  *goja.Object
	dataTransferItemLists      map[*goja.Object]dataTransferItemListBinding
	dataTransferTypesCache     map[*goja.Object]dataTransferTypesCacheEntry
	nextDataTransferItemID     uint64
	dtWrappers                 map[*dom.DataTransfer]*goja.Object
	dtProto                    *goja.Object
	clipboardProvider          ClipboardProvider
	hasPlatformClipboard       bool
	clipboardItems             map[*goja.Object]*clipboardItemData
}

type iframeDocumentState struct {
	iframeDocuments            map[*dom.Node]*dom.Document
	iframeFormerDocuments      map[*dom.Document]*dom.Node
	iframeLocations            map[*dom.Node]string
	iframeHistoryEntries       map[*dom.Node][]string
	iframeHistoryIndex         map[*dom.Node]int
	iframeHistoryDocs          map[*dom.Node]map[int]*dom.Document
	iframeOpenedContexts       map[*dom.Node]bool
	iframeContextOpeners       map[*dom.Node]goja.Value
	iframeContextNames         map[*dom.Node]string
	iframeNavigators           map[*dom.Node]*goja.Object
	iframeCrossOriginLocations map[*dom.Node]*goja.Object
	iframeUserActivations      map[*dom.Node]*goja.Object
	iframeClosedContexts       map[*dom.Node]bool
	frameNodesCache            []*dom.Node
	frameNodesCacheDoc         *dom.Document
	frameNodesCacheSeq         uint64
}

type iframeWindowState struct {
	detachedDocumentURLs               map[*dom.Document]*url.URL
	iframeLoadedSources                map[*dom.Node]string
	iframeWindows                      map[*dom.Node]*goja.Object
	iframeWindowTargets                map[*dom.Node]*goja.Object
	iframeWindowWrites                 map[*dom.Node]map[string]goja.Value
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
	dynamicScriptInflight              map[*dom.Node]bool
	dynamicScriptResults               map[*dom.Node]dynamicScriptFetch
	dynamicScriptDone                  chan dynamicScriptFetch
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
	liveRanges                         map[*jsRange]struct{}
	iframePendingEvents                map[*dom.Node][]iframePendingListener
	iframePendingOnMsg                 map[*dom.Node]goja.Value
	pendingIFrames                     []*dom.Node
	documentWrites                     map[*dom.Document]*documentWriteState
	onHandlers                         map[*dom.Node]map[string]*jsEventHandler
}

type iframeProtoState struct {
	iframeInterfaceConstructors        map[*dom.Node]map[string]*goja.Object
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
	iframeParentObjects                map[*goja.Object]goja.Value
	iframeImportedParentValues         map[*goja.Object]*goja.Object
	importingChildValues               map[*goja.Object]bool
}

type shadowDOMState struct {
	slotRoots                 []*dom.ShadowRoot
	slotRootSet               map[*dom.ShadowRoot]bool
	slotSnapshots             map[*dom.Node]*slotChangeSnapshot
	slotOrder                 []*dom.Node
	slotSignals               []*dom.Node
	slotSignalSet             map[*dom.Node]bool
	slotSignalQueued          bool
	slotScannedRoots          int
	slotDirtyRoots            map[*dom.ShadowRoot]bool
	slotFullRescanPending     bool
	slotLastFullScanMutations int64
	shadowRoots               map[int]*goja.Object
}

type canvasMediaState struct {
	canvasContexts map[int]*canvasContext2D
	mediaProvider  MediaProvider
	mediaCtrls     map[*dom.Node]media.Controller
	pendingPlays   map[uint64]*promiseObj
	imageStates    map[*dom.Node]*imageLoadState
}

type customElementState struct {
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
}

type computedStyleState struct {
	computedStyle              ComputedStyleFunc
	computedStyleMap           ComputedStyleFunc
	staticComputedStyle        ComputedStyleFunc
	computedStyleOnly          ComputedStyleFunc
	scrollSnapType             ScrollSnapTypeFunc
	scrollContainer            ScrollContainerFunc
	baseURLCache               *url.URL
	baseURLCacheDoc            *dom.Document
	baseURLCacheKey            string
	baseURLCacheMut            uint64
	baseURLCacheOK             bool
	computedStyleAuthoritative ComputedStyleAuthoritativeFunc
	pseudoStyle                PseudoStyleFunc
	linkedCSS                  LinkedCSSFunc
	layoutGeometry             LayoutGeometryProvider
	cachedLayoutGeometry       LayoutGeometryProvider
	offsetParent               OffsetParentProvider
}

type viewportState struct {
	dprMu                sync.Mutex
	devicePixelRatio     float64
	viewportMu           sync.Mutex
	viewportX            float32
	viewportY            float32
	viewportWidth        float32
	viewportHeight       float32
	canHover             bool
	finePointer          bool
	mediaQueries         map[*mediaQueryList]struct{}
	mediaQueryQueue      []*mediaQueryList
	mediaQueryQueued     map[*mediaQueryList]bool
	mediaQueryNotify     bool
	mediaQueryListeners  int
	visualViewportMu     sync.Mutex
	visualViewport       *visualViewportState
	visualViewportObj    *goja.Object
	visualViewportScroll bool
}

type windowState struct {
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
	windowNamedProperties map[string]bool
	windowHandle          WindowHandle
	windowName            string
	windowOriginOverride  string
	windowOpaqueID        string
	openerHandle          WindowHandle
	openerName            string
	windowMessageSink     WindowMessageSink
	windowClosed          WindowClosed
	windowControlSink     WindowControlSink
	windowNameSink        WindowNameSink
	openWindowCount       int
	hostWindowProxies     map[WindowHandle]*goja.Object
	filePickerMu          sync.Mutex
	filePickerRequest     *dom.Node
}
