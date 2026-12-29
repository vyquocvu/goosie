package engine

import (
	"sync"

	"github.com/vyquocvu/goosie/internal/layout"
)

type viewportState struct {
	metrics     layout.Metrics
	viewportW   float32
	viewportH   float32
	dpr         float32
	linkBase    string
	linker      CSSLinker
	documentURL string
}

type mixedContentState struct {
	mixedMu      sync.Mutex
	mixedReports []MixedContentReport
	mixedSeen    map[string]struct{}
}
