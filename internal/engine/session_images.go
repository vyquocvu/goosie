package engine

import (
	stdimage "image"
	"time"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

type imageResourceState struct {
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
}
