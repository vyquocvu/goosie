package engine

import (
	"sync"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
)

type scriptRuntimeState struct {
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
}
