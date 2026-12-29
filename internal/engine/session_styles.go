package engine

import (
	"sync/atomic"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/style"
)

type styleCacheState struct {
	sheets        []*css.Stylesheet
	authorCSS     []string
	styleResolver *style.Resolver
	cssomRevision uint64
	cssomOverlay  js.CSSOMOverlayFunc
	sub           *subBudget
	cssText       *cssTextCache

	styleInstalled         styleInstall
	loadSheetsInstalled    bool
	styleDOMSeq            uint64
	styleDOMSeqInstalled   atomic.Uint64
	arenaTreeSeq           uint64
	cssomStatsCache        documentStats
	cssomInlineBudgetCache cssBudget
	cssomStatsSeq          uint64
	cssomStatsDoc          *dom.Document
	cssomStatsOK           bool
	cssomWalkScratch       walkScratch
}
