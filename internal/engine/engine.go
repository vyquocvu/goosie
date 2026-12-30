package engine

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/style"
	"github.com/vyquocvu/goosie/internal/userscript"
)

type Session struct {
	Doc          *dom.Document
	Styles       map[dom.NodeID]*style.ComputedStyle
	PseudoStyles map[style.PseudoKey]*style.ComputedStyle
	Arena        *layout.Arena
	spareArena   *layout.Arena

	viewportState

	scriptSourceState

	styleCacheState

	imageResourceState

	imgMu sync.Mutex

	mixedContentState

	deferImages bool
	pendingImgs []imgRef

	fontLoadState

	focusKeyboardState
	lastRestyleStart    time.Time
	lastRestyleDuration time.Duration
	restyleDeferredAt   time.Time
	animatedArena       map[dom.NodeID]bool
	formInteractionState
	navigation navigationState
	pressSelectionState

	inspectNode *dom.Node

	scriptRuntimeState

	dragInteractionState

	touchState

	scriptErrorState

	jsNodeBudget *docNodeBudget

	media *mediaRegistry

	Transitions *TransitionTracker

	Animations *AnimationController

	animationPendingState

	pipelineState

	inv *Invalidation

	darkMode     bool
	highContrast bool

	userScripts []*userscript.Script

	axCache axTreeCache
	axGen   uint64

	sessionLockState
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

func NewSession(html string, authorCSS []string, viewportW float32, opts ...Option) (*Session, error) {
	s := &Session{styleCacheState: styleCacheState{sub: &subBudget{}, cssText: &cssTextCache{}}, focusKeyboardState: focusKeyboardState{keyboardFocusModality: true}, Transitions: NewTransitionTracker()}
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
		s.jsRT.SetScrollContainerProvider(s.staticScrollContainer)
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
