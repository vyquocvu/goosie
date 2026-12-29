package js

import (
	"sync"

	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type runtimeFontState struct {
	fontsMu            sync.Mutex
	fontsReady         *promiseObj
	fontsFaceSet       *goja.Object
	fontsReadyResolved bool
	fontFaceStates     map[*goja.Object]*fontFaceState
	fontFamilyLoader   func(families []string) int
	loadedFontFamilies func() []string
	pendingFontCount   func() int
	canvasCustomFont   canvasCustomFontFaceFunc
}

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
