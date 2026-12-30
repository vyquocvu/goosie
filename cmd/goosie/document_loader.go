package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/download"
	"github.com/vyquocvu/goosie/internal/engine"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/media"
	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/pdf"
	"github.com/vyquocvu/goosie/internal/perms"
	"github.com/vyquocvu/goosie/internal/platform"
	"github.com/vyquocvu/goosie/internal/raster"
	"github.com/vyquocvu/goosie/internal/userscript"
	"github.com/vyquocvu/goosie/internal/viewsource"
)

type historySeed struct {
	URLs         []string
	States       [][]byte
	SameDocument []bool
	Index        int
	Window       windowSeed
}

func documentDeviceViewport(viewportW, viewportH int, scale float32) frame.Size {
	return browser.DocumentDeviceViewport(viewportW, viewportH, scale)
}

type loadOptions struct {
	mgr               *download.Manager
	storageReg        *js.OriginStorageRegistry
	sessionID         string
	appMode           appearanceMode
	userscriptMgr     *userscript.Manager
	permsMgr          *perms.Manager
	broadcastHub      *js.BroadcastHub
	clipboardProvider js.ClipboardProvider
	mediaBackend      media.Backend
	savePathPicker    platform.SavePathPicker
	policy            scriptPolicy
	request           navRequest
	seed              historySeed
	window            windowSeed
	contexts          *browsingContextRegistry
}

func (o *loadOptions) setInterfaceValue(value any) {
	switch v := value.(type) {
	case js.ClipboardProvider:
		o.clipboardProvider = v
	case media.Backend:
		o.mediaBackend = v
	case platform.SavePathPicker:
		o.savePathPicker = v
	}
}

func loadURLCtx(ctx context.Context, client net.HTTP, fonts *raster.Fonts, rawURL string, viewportW, viewportH int, scale float32, downloadDir string, deferImages, deferFonts bool, extra ...any) (*frame.Layer, paint.SceneSpec, frame.Color, *engine.Session, string, error) {
	var opts loadOptions
	browser.ExecuteLoadURLOptions(extra, func(ex any, kind browser.LoadOptionKind) {
		switch kind {
		case browser.LoadOptionDownloadManager:
			opts.mgr = ex.(*download.Manager)
		case browser.LoadOptionStorageRegistry:
			opts.storageReg = ex.(*js.OriginStorageRegistry)
		case browser.LoadOptionSessionID:
			opts.sessionID = ex.(string)
		case browser.LoadOptionUserScriptManager:
			opts.userscriptMgr = ex.(*userscript.Manager)
		case browser.LoadOptionPermsManager:
			opts.permsMgr = ex.(*perms.Manager)
		case browser.LoadOptionBroadcastHub:
			opts.broadcastHub = ex.(*js.BroadcastHub)
		case browser.LoadOptionClipboardProvider, browser.LoadOptionSavePathPicker:
			opts.setInterfaceValue(ex)
		default:
			switch v := ex.(type) {
			case appearanceMode:
				opts.appMode = v
			case media.Backend:
				opts.setInterfaceValue(v)
			case scriptPolicy:
				opts.policy = v
			case navRequest:
				opts.request = v
			case historySeed:
				opts.seed = v
				opts.window = v.Window
			case windowSeed:
				opts.window = v
			case *browsingContextRegistry:
				opts.contexts = v
			}
		}
	})
	return loadDocument(ctx, client, fonts, rawURL, viewportW, viewportH, scale, downloadDir, deferImages, deferFonts, opts)
}

func loadDocument(ctx context.Context, client net.HTTP, fonts *raster.Fonts, rawURL string, viewportW, viewportH int, scale float32, downloadDir string, deferImages, deferFonts bool, opts loadOptions) (*frame.Layer, paint.SceneSpec, frame.Color, *engine.Session, string, error) {
	mgr := opts.mgr
	storageReg := opts.storageReg
	sessionID := opts.sessionID
	appMode := opts.appMode
	userscriptMgr := opts.userscriptMgr
	permsMgr := opts.permsMgr
	broadcastHub := opts.broadcastHub
	clipboardProvider := opts.clipboardProvider
	mediaBackend := opts.mediaBackend
	savePathPicker := opts.savePathPicker
	policy := opts.policy
	request := opts.request
	seed := opts.seed
	window := opts.window
	contexts := opts.contexts
	var rt *js.Runtime
	fetchURL, isViewSource, navigationStart, headErr := browser.ExecuteLoadHead(rawURL, browser.LoadHeadDeps{
		ValidateViewport: func() error {
			if err := engine.ValidateViewport(viewportW, viewportH, float64(scale)); err != nil {
				return fmt.Errorf("goosie: viewport: %w", err)
			}
			return nil
		},
		ContextErr: ctx.Err,
		AssignOpaqueID: func() {
			if window.OpaqueID == "" && contexts != nil {
				window.OpaqueID = contexts.newOpaqueID()
			}
		},
		WithCookiePolicy: func() {
			ctx = browser.WithCookiePolicyForManager(ctx, permsMgr)
		},
		Now: time.Now,
	})
	if headErr != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", headErr
	}
	fetchCtx := subresourceCtx(ctx, fetchURL)
	resp, stream, err := browser.FetchDocumentResponse(fetchCtx, client, fetchURL, browser.DocumentFetchRequest{
		Method: request.Method, ContentType: request.ContentType, Body: request.Body,
	})
	if err != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", err
	}
	if stream != nil {
		defer stream.Close()
	}
	if isViewSource && stream != nil {
		body, readErr := browser.ReadViewSourceStreamBody(stream)
		if readErr != nil {
			return nil, paint.SceneSpec{}, frame.Color(0), nil, "", readErr
		}
		resp.Body = body
	}

	baseValues := browser.BaseSessionValues(viewportH, scale, appMode.dark, appMode.highContrast)
	if isViewSource {
		viewHTML := viewsource.RenderHTML(resp.Text(), resp.URL, appMode.dark)
		sessOpts := []engine.Option{
			engine.WithMetrics(fonts),
			engine.WithViewportH(baseValues.ViewportH),
			engine.WithDevicePixelRatio(baseValues.DevicePixelRatio),
			engine.WithDarkMode(baseValues.DarkMode),
			engine.WithHighContrast(baseValues.HighContrast),
		}
		callbacks := htmlPaintCallbacks(scale, viewportW, viewportH)
		callbacks.Build = func(htmlText string, css []string, vw float32) (any, error) {
			return engine.NewSession(htmlText, css, vw, sessOpts...)
		}
		painted, err := browser.PaintHTMLDocument(callbacks, browser.PaintStageNames{
			Build: "build view-source session", Paint: "paint view-source document", Bounds: "size view-source document bounds", Budget: "size view-source tile cache",
		}, viewHTML, nil, float32(viewportW), viewsource.WrapViewSourceURL(resp.URL))
		if err != nil {
			return nil, paint.SceneSpec{}, frame.Color(0), nil, "", err
		}
		return painted.Layer, paint.SceneSpec{DocHeight: painted.DocHeight}, painted.Background, painted.Session.(*engine.Session), painted.FinalURL, nil
	}

	contentType := resp.Headers["Content-Type"]
	contentDisposition := resp.Headers["Content-Disposition"]
	isAttachment := strings.Contains(strings.ToLower(contentDisposition), "attachment")

	var streamBody io.Reader
	var streamReader io.Reader
	var streamLen int64
	if stream != nil {
		streamReader, streamLen = stream.Body, stream.ContentLength
	}
	classifyRes, classifyErr := browser.ExecuteStreamClassification(browser.StreamClassifyDeps{
		HasStream: stream != nil, Body: streamReader, ContentLength: streamLen, ContentType: contentType, ContentDisposition: contentDisposition, URL: resp.URL,
		IsAttachment: isAttachment,
		IsPDFPrefix: func(prefix []byte) bool {
			return pdf.IsPDF(prefix, contentType, resp.URL)
		},
	})
	if classifyErr != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", classifyErr
	}
	if stream != nil {
		streamBody, isAttachment = classifyRes.StreamBody, classifyRes.IsAttachment
		if classifyRes.ConsumedStream {
			resp.Body = classifyRes.InlineBody
			stream = nil
		}
	}
	if pdfResult, handled := browser.ExecutePDFBranch(isAttachment, func() bool {
		return pdf.IsPDF(resp.Body, contentType, resp.URL)
	}, func() (string, bool) {
		fallbackTitle := download.FileName(contentDisposition, resp.URL)
		pdfDoc, pdfErr := pdf.Parse(resp.Body, fallbackTitle)
		if pdfErr != nil || pdfDoc == nil {
			return "", false
		}
		return pdf.RenderHTML(pdfDoc, resp.URL), true
	}, func(pdfHTML string) browser.PDFPaintResult {
		rt, _ := js.New(browser.BuildDocumentJSOptions(browser.DocumentJSOptionsDeps{
			URL:          resp.URL,
			DarkMode:     appMode.dark,
			HighContrast: appMode.highContrast,
		}))
		sessOpts := []engine.Option{
			engine.WithMetrics(fonts),
			engine.WithViewportH(baseValues.ViewportH),
			engine.WithDevicePixelRatio(baseValues.DevicePixelRatio),
			engine.WithDarkMode(baseValues.DarkMode),
			engine.WithHighContrast(baseValues.HighContrast),
		}
		if browser.PlanSessionAssembly(browser.SessionAssemblySnapshot{HasJSRuntime: rt != nil}).AttachJSRuntime {
			sessOpts = append(sessOpts, engine.WithJS(rt))
		}
		callbacks := htmlPaintCallbacks(scale, viewportW, viewportH)
		callbacks.Build = func(htmlText string, css []string, vw float32) (any, error) {
			return engine.NewSession(htmlText, css, vw, sessOpts...)
		}
		painted, err := browser.PaintHTMLDocument(callbacks, browser.PaintStageNames{
			Build: "build pdf session", Paint: "paint pdf document", Bounds: "size pdf document bounds", Budget: "size pdf tile cache",
		}, pdfHTML, nil, float32(viewportW), resp.URL)
		if err != nil {
			return browser.PDFPaintResult{Err: err}
		}
		return browser.PDFPaintResult{
			Layer: painted.Layer, DocHeight: painted.DocHeight, Background: painted.Background,
			Session: painted.Session, FinalURL: painted.FinalURL,
		}
	}); handled {
		if pdfResult.Err != nil {
			return nil, paint.SceneSpec{}, frame.Color(0), nil, "", pdfResult.Err
		}
		return pdfResult.Layer, paint.SceneSpec{DocHeight: pdfResult.DocHeight}, pdfResult.Background, pdfResult.Session.(*engine.Session), pdfResult.FinalURL, nil
	}

	if download.ShouldDownload(contentType, contentDisposition) {
		name := download.FileName(resp.Headers["Content-Disposition"], resp.URL)
		if stream != nil {
			outcome := browser.ExecuteStreamDownload(ctx, browser.StreamDownloadDeps{
				Mgr: mgr, Client: client, URL: resp.URL, Name: name, ContentLength: stream.ContentLength,
				Body: streamBody, CancelStream: stream.Cancel, SavePathPicker: savePathPicker, DownloadDir: downloadDir,
			})
			if outcome.Paused {
				return nil, paint.SceneSpec{}, frame.Color(0), nil, "", downloadPaused{id: outcome.PausedItemID}
			}
			if outcome.Err != nil {
				return nil, paint.SceneSpec{}, frame.Color(0), nil, "", outcome.Err
			}
			return nil, paint.SceneSpec{}, frame.Color(0), nil, "", downloadDone{path: outcome.SavedPath, url: resp.URL, contentType: contentType, contentDisposition: contentDisposition}
		}
		savedPath, saveErr := browser.ExecuteBufferedDownload(mgr, resp.URL, name, downloadDir, resp.Body)
		if saveErr != nil {
			return nil, paint.SceneSpec{}, frame.Color(0), nil, "", saveErr
		}
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", downloadDone{path: savedPath, url: resp.URL, contentType: contentType, contentDisposition: contentDisposition}
	}
	csp := browser.DocumentCSP(resp)
	cssCtx, cssCancel := context.WithTimeout(ctx, engine.CSSFetchBudget)
	defer cssCancel()
	imgLoad := browser.NewImageLoadContext(ctx, engine.ImageFetchBudget, deferImages)
	if !deferImages {
		defer imgLoad.Cancel()
	}
	imageFetchCtx := imgLoad.Context
	fontCtx := ctx
	if !deferFonts {
		var fontCancel context.CancelFunc
		fontCtx, fontCancel = context.WithTimeout(ctx, engine.FontFetchBudget)
		defer fontCancel()
	}
	_, jsAllowed, imgAllowed, cookiesAllowed := browser.DocumentPermissions(permsMgr, resp.URL)

	resourceTiming := browser.ResourceTiming{Runtime: func() *js.Runtime { return rt }}
	resourceDeps := browser.ResourceFetchDeps{
		Client: client, CSP: csp, DocumentURL: resp.URL,
		JSAllowed: jsAllowed, ImageAllowed: imgAllowed,
		BaseCtx: ctx, ScriptTimeout: engine.ScriptFetchBudget,
		Guard:         subresourceCtx,
		ResourceStart: resourceTiming.Start,
		ResourceDone:  resourceTiming.Done,
		CSSCtx:        cssCtx, FontCtx: fontCtx, ImageCtx: imageFetchCtx,
	}
	fetchScript := func(fetchCtx engine.ScriptFetchContext, base, url string) ([]byte, error) {
		return browser.FetchScript(resourceDeps, fetchCtx.Dynamic, base, url)
	}
	scriptFetcher := func(base, url string) ([]byte, error) {
		return browser.FetchScript(resourceDeps, false, base, url)
	}
	jsFetch := browser.NewJSDocumentTransport(client, subresourceCtx(ctx, resp.URL), csp, resp.URL)
	linker := func(base, href string) (string, error) {
		return browser.FetchStylesheet(resourceDeps, base, href)
	}
	imageFetcher := func(base, url string) ([]byte, error) {
		return browser.FetchImage(resourceDeps, base, url)
	}
	iframeDeps := browser.IframeFetchDeps{
		Client: client, CSP: csp, DocumentURL: resp.URL,
		Guard:             func(base string) context.Context { return subresourceCtx(ctx, base) },
		MaxDocumentBytes:  engine.MaxDocumentBytes,
		Limits:            dom.ParseLimits{Nodes: engine.MaxDocumentNodes, Depth: engine.MaxDocumentDepth, Attributes: engine.MaxAttributes, AttributeBytes: engine.MaxAttributeBytes},
		SniffCharset:      engine.SniffMetaCharsetLabel,
		NormalizeEncoding: engine.NormalizeDocumentEncoding,
	}
	iframeFetcher := func(base, source string) (*dom.Document, error) {
		return browser.FetchIframeDocument(iframeDeps, base, source)
	}
	iframeFormSubmitter := func(base, target, contentType string, body []byte) (*dom.Document, error) {
		return browser.SubmitIframeForm(iframeDeps, base, target, contentType, body)
	}
	if ctx.Err() != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", ctx.Err()
	}
	cookieStore := browser.CookieStoreFor(client, cookiesAllowed)
	clipboardPermissionState := browser.ClipboardPermissionStateFunc(permsMgr)
	documentURL := resp.URL
	workerScriptFetcher := func(scriptURL string) ([]byte, error) {
		return browser.ExecuteWorkerScriptFetch(browser.WorkerScriptFetchDeps{
			ValidateRequest: func() error {
				return browser.ValidateWorkerScriptRequest(jsAllowed, client != nil, csp.AllowsWorker(scriptURL, documentURL), scriptURL, documentURL)
			},
			NewTimeoutContext: func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.WithoutCancel(ctx), engine.ScriptFetchBudget)
			},
			Fetch: func(fetchCtx context.Context) (int, []byte, string, error) {
				workerResp, err := client.Get(subresourceCtx(fetchCtx, documentURL), scriptURL)
				if err != nil {
					return 0, nil, "", err
				}
				return workerResp.StatusCode, workerResp.Body, workerResp.URL, nil
			},
			ValidateResponse: func(statusCode, bodyLen int, finalURL string) error {
				return browser.ValidateWorkerScriptResponse(statusCode, bodyLen, finalURL, documentURL)
			},
		})
	}
	wsDialer := newWebSocketDialer(ctx, documentURL, client, csp, cookiesAllowed)
	var jsFontSession *engine.Session
	if built := browser.ExecuteJSRuntimeBuild(browser.JSRuntimeBuildDeps{
		Enabled:     jsAllowed && !policy.disabled,
		HasContexts: contexts != nil,
		Create: func() (any, error) {
			r, rtErr := js.New(browser.BuildDocumentJSOptions(browser.DocumentJSOptionsDeps{
				URL:                      resp.URL,
				Referrer:                 navigationSourceFromContext(ctx),
				HistoryURLs:              seed.URLs,
				HistoryStates:            seed.States,
				HistoryIndex:             seed.Index,
				BroadcastHub:             broadcastHub,
				HTTPClient:               jsFetch,
				WorkerScriptFetcher:      workerScriptFetcher,
				WebSocketDialer:          wsDialer,
				Cookies:                  cookieStore,
				Storage:                  storageReg,
				ClipboardProvider:        clipboardProvider,
				ClipboardPermissionState: clipboardPermissionState,
				SessionID:                sessionID,
				WindowHandle:             window.Handle,
				WindowName:               window.Name,
				WindowOrigin:             window.Origin,
				WindowOpaqueID:           window.OpaqueID,
				OpenerHandle:             window.OpenerHandle,
				OpenerName:               window.OpenerName,
				DarkMode:                 appMode.dark,
				HighContrast:             appMode.highContrast,
				Timeout:                  policy.timeout,
				CSP:                      csp,
				NavigationStart:          navigationStart,
				StreamFetcher:            browser.NewDocumentStreamFetcher(client, csp, resp.URL, subresourceCtx),
				FontFaceLoader: func(family, source string, data []byte, descriptors map[string]string) error {
					if jsFontSession == nil {
						return fmt.Errorf("goosie: font loading is not ready")
					}
					return jsFontSession.LoadJSFontFace(family, source, data, descriptors)
				},
			}))
			return r, rtErr
		},
		AttachSinks: func(rtAny any) {
			r := rtAny.(*js.Runtime)
			r.SetWindowMessageSink(contexts.deliver)
			r.SetWindowClosed(contexts.closed)
			r.SetWindowNameSink(contexts.rename)
		},
		ReportError: func(err error) {
			fmt.Fprintf(os.Stderr, "goosie: js runtime: %v\n", err)
		},
	}); built != nil {
		rt = built.(*js.Runtime)
	}
	completed := false
	defer func() {
		if !completed && rt != nil {
			_ = rt.Close()
		}
	}()
	var matchedScripts []*userscript.Script
	matchedScripts = browser.CollectMatchedUserScripts(userscriptMgr != nil && jsAllowed && !policy.disabled, func() []*userscript.Script {
		return userscriptMgr.MatchingScripts(resp.URL, userscript.RunAtDocumentStart)
	}, func() []*userscript.Script {
		return userscriptMgr.MatchingScripts(resp.URL, userscript.RunAtDocumentEnd)
	})
	documentText, documentEncoding, _ := resp.TextWithEncoding()
	if browser.ShouldSniffDocumentCharset(resp.Headers != nil, resp.Headers["Content-Type"]) {
		if sniffed := engine.SniffMetaCharsetLabel(resp.Body); sniffed != "" {
			documentEncoding = sniffed
		}
	}
	isXML := browser.IsXMLDocumentContentType(contentType)
	xmlDoc := browser.ExecuteBuildXMLDocument(browser.XMLDocumentBuildDeps{
		IsXML:       isXML,
		ContentType: contentType,
		Build: func() *dom.Document {
			return browser.ParseXMLDocumentForgiving(documentText, contentType, browser.DocumentParseLimits(engine.MaxDocumentNodes, engine.MaxDocumentDepth, engine.MaxAttributes, engine.MaxAttributeBytes))
		},
		CharsetLabel: func() string {
			return browser.CharsetForLabel(engine.NormalizeDocumentEncoding(documentEncoding), documentEncoding, false)
		},
	})
	spec := browser.BuildSessionOptionSpec(browser.SessionOptionSpecDeps{
		Base: baseValues, URL: resp.URL,
		Linker: linker, ScriptFetcher: scriptFetcher,
		ScriptFetchContext: func(dynamic bool, base, url string) ([]byte, error) {
			return fetchScript(engine.ScriptFetchContext{Dynamic: dynamic}, base, url)
		},
		IFrameLoader:        iframeFetcher,
		IFrameFormSubmitter: iframeFormSubmitter,
		JSRuntime:           rt,
		GeneratedImagePolicy: func(source string) bool {
			return browser.ImagePolicyAllowed(imgAllowed, csp.AllowsImage(source, resp.URL))
		},
		ImageFetcher:   imageFetcher,
		FontFetcher:    func(base, url string) (browser.FontData, error) { return browser.FetchFont(resourceDeps, base, url) },
		MatchedScripts: matchedScripts,
		MediaBackend:   mediaBackend,
		GuardedMedia: func(ctx context.Context, source string) (browser.MediaData, error) {
			return browser.FetchGuardedMedia(client, csp, resp.URL, subresourceCtx, ctx, source)
		},
		DocumentEncoding: documentEncoding,
		XMLDocument:      xmlDoc,
		Snapshot: browser.SessionAssemblySnapshot{
			HasJSRuntime:         rt != nil,
			HasUserScriptManager: userscriptMgr != nil,
			JSAllowed:            jsAllowed,
			PolicyDisabled:       policy.disabled,
			MatchedUserScripts:   len(matchedScripts),
			HasMediaBackend:      mediaBackend != nil,
			HasMediaClient:       client != nil,
			IsXMLDocument:        isXML,
			IsTextualDocument:    textualDocument(contentType),
			DeferImages:          deferImages,
			DeferFonts:           deferFonts,
		},
	})
	var sessOpts []engine.Option
	browser.TranslateSessionOptions(spec, browser.SessionOptionTranslationDeps{
		Append:           func(opt any) { sessOpts = append(sessOpts, opt.(engine.Option)) },
		Metrics:          func() any { return engine.WithMetrics(fonts) },
		ViewportH:        func(h float32) any { return engine.WithViewportH(h) },
		DevicePixelRatio: func(dpr float32) any { return engine.WithDevicePixelRatio(dpr) },
		LinkedCSS: func(url string, linker func(base, href string) (string, error)) any {
			return engine.WithLinkedCSS(url, linker)
		},
		Scripts: func(url string, fetcher func(base, url string) ([]byte, error)) any {
			return engine.WithScripts(url, fetcher)
		},
		ScriptFetchContext: func(f func(dynamic bool, base, url string) ([]byte, error)) any {
			return engine.WithScriptFetchContext(func(fetchCtx engine.ScriptFetchContext, base, url string) ([]byte, error) {
				return f(fetchCtx.Dynamic, base, url)
			})
		},
		IFrameDocumentLoader: func(loader func(base, source string) (*dom.Document, error)) any {
			return engine.WithIFrameDocumentLoader(loader)
		},
		IFrameFormSubmitter: func(submitter func(base, target, contentType string, body []byte) (*dom.Document, error)) any {
			return engine.WithIFrameFormSubmitter(submitter)
		},
		JSRuntime: func(rtAny any) any {
			rtForOptions, _ := rtAny.(*js.Runtime)
			return engine.WithJS(rtForOptions)
		},
		DarkMode:     func(dark bool) any { return engine.WithDarkMode(dark) },
		HighContrast: func(highContrast bool) any { return engine.WithHighContrast(highContrast) },
		Invalidation: func() any { return engine.WithInvalidation(&engine.Invalidation{}) },
		Images: func(deferred bool, url string, fetcher func(base, url string) ([]byte, error)) any {
			return imageOption(deferred, url, fetcher)
		},
		GeneratedContentImagePolicy: func(policy func(source string) bool) any {
			return engine.WithGeneratedContentImagePolicy(policy)
		},
		Fonts: func(deferred bool, url string, fetcher func(base, url string) (browser.FontData, error)) any {
			return fontOption(deferred, url, func(base, url string) (engine.FontResult, error) {
				data, err := fetcher(base, url)
				if err != nil {
					return engine.FontResult{}, err
				}
				return engine.FontResult{Data: data.Data, Headers: data.Headers}, nil
			}, fonts)
		},
		UserScripts: func(scripts []*userscript.Script) any { return engine.WithUserScripts(scripts) },
		Media: func(backend any, guarded func(ctx context.Context, source string) (browser.MediaData, error), url string) any {
			guardedMedia := engine.MediaFetcher(func(ctx context.Context, source string) (engine.MediaResponse, error) {
				data, err := guarded(ctx, source)
				if err != nil {
					return engine.MediaResponse{}, err
				}
				return engine.MediaResponse{StatusCode: data.StatusCode, Body: data.Body, URL: data.URL}, nil
			})
			return engine.WithMedia(backend.(media.Backend), guardedMedia, url)
		},
		DocumentEncoding: func(encoding string) any { return engine.WithDocumentEncoding(encoding) },
		DocumentTree:     func(doc *dom.Document) any { return engine.WithDocumentTree(doc) },
	})
	documentText = browser.SelectDocumentText(spec.Plan.AppendXMLTree, spec.Plan.WrapTextual, documentText, textDocumentHTML)
	callbacks := htmlPaintCallbacks(scale, viewportW, viewportH)
	callbacks.Build = func(htmlText string, css []string, vw float32) (any, error) {
		return browser.ExecuteBuildSession(func() (any, error) {
			return engine.NewSession(htmlText, css, vw, sessOpts...)
		}, func(sessAny any) {
			imgLoad.FinishInitial()
			jsFontSession = sessAny.(*engine.Session)
		})
	}
	painted, err := browser.PaintHTMLDocument(callbacks, browser.PaintStageNames{
		Build: "build session", Paint: "paint document", Bounds: "size document bounds", Budget: "size document cache",
	}, documentText, nil, float32(viewportW), resp.URL)
	if err != nil {
		return nil, paint.SceneSpec{}, frame.Color(0), nil, "", err
	}
	sess := painted.Session.(*engine.Session)
	browser.ExecuteSessionBuildTail(browser.SessionBuildTailDeps{
		StatusCode:    resp.StatusCode,
		MarkCompleted: func() { completed = true },
		ReportRefused: func() { reportRefusedDocument(os.Stderr, resp) },
		ReportScriptErrors: func() {
			reportScriptErrors(os.Stderr, resp.URL, sess)
		},
	})
	return painted.Layer, paint.SceneSpec{DocHeight: painted.DocHeight}, painted.Background, sess, painted.FinalURL, nil
}

func textualDocument(contentType string) bool {
	return browser.TextualDocument(contentType)
}

func textDocumentHTML(text string) string {
	return browser.TextDocumentHTML(text)
}

func reportScriptErrors(w io.Writer, rawURL string, sess *engine.Session) {
	errs := sess.ScriptErrors()
	first := ""
	if len(errs) > 0 {
		first = errs[0].String()
	}
	browser.ReportScriptErrors(w, rawURL, sess.ScriptErrorCount(), len(errs), first)
}

func reportRefusedDocument(w io.Writer, resp *net.Response) {
	browser.ReportRefusedDocument(w, resp.URL, resp.StatusCode, len(resp.Body))
}

var errDownloadSaveCanceled = browser.ErrDownloadSaveCanceled

func isHTTPURL(raw string) bool {
	return browser.IsHTTPURL(raw)
}

func htmlPaintCallbacks(scale float32, viewportW, viewportH int) browser.HTMLPaintCallbacks {
	return browser.HTMLPaintCallbacks{
		Paint: func(sess any) (any, error) {
			return sess.(*engine.Session).PaintChecked(scale)
		},
		BuildLayer: func(list any) any {
			return list.(*paint.List).Build(1)
		},
		Extent: func(dl any) frame.Rect {
			return dl.(*paint.LayerDL).Extent()
		},
		Bounds: func(sess any, painted frame.Rect) (frame.Rect, error) {
			return sess.(*engine.Session).DocumentLayerBounds(painted, scale, documentDeviceViewport(viewportW, viewportH, scale))
		},
		TileBudget: engine.TileCacheBudget,
		Assemble: func(dl any, extent frame.Rect, tiles int, bytes int64) *frame.Layer {
			pool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, tiles)
			layer := frame.NewLayer(1, extent, bytes, pool)
			layer.SetContent(dl.(*paint.LayerDL))
			return layer
		},
		Background: func(sess any) frame.Color {
			return sess.(*engine.Session).BackgroundColor()
		},
	}
}
