package engine

import (
	"fmt"
	stdimage "image"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vyquocvu/goosie/internal/dom"
	imgdec "github.com/vyquocvu/goosie/internal/image"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/paint"
	"github.com/vyquocvu/goosie/internal/style"
)

type imageReservation struct {
	limit    int64
	reserved int64
	mu       sync.Mutex
}

func newImageReservation(limit int64) *imageReservation {
	return &imageReservation{limit: limit}
}

func (r *imageReservation) reserve(pixels int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if pixels > r.limit-r.reserved {
		return false
	}
	r.reserved += pixels
	return true
}

func (r *imageReservation) release(pixels int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reserved -= pixels
}

type imgRef struct {
	id        dom.NodeID
	abs       string
	bg        bool
	pseudo    style.PseudoKey
	hasPseudo bool
	border    bool
	mask      bool
	cors      bool
	generated string
}

func imageFetchKey(abs string, cors bool) string {
	if cors {
		return abs + "\x00cors"
	}
	return abs
}

func (r imgRef) fetchKey() string {
	return imageFetchKey(r.abs, r.cors)
}

func (s *Session) loadImages() {
	if s.Doc == nil {
		return
	}
	s.initImageMaps()
	if s.deferImages {
		s.pendingImgs = s.collectImageRefs()
		return
	}
	refs := s.collectImageRefs()
	s.applyImages(refs, s.fetchImages(refs))
}

func (s *Session) initImageMaps() {
	if s.imgReservation != nil {
		return
	}
	s.natural = make(map[dom.NodeID]layout.NaturalSize)
	s.decodedNatural = make(map[dom.NodeID]layout.NaturalSize)
	s.sourceNatural = make(map[dom.NodeID]layout.NaturalSize)
	s.images = make(map[dom.NodeID]stdimage.Image)
	s.generatedImages = make(map[string]stdimage.Image)
	s.scriptImgs = make(map[dom.NodeID]scriptImagePixels)
	s.pendingScriptImgs = make(map[dom.NodeID]scriptImagePixels)
	s.bgImages = make(map[dom.NodeID]stdimage.Image)
	s.bgImageLists = make(map[dom.NodeID][]stdimage.Image)
	s.pseudoBgImages = make(map[style.PseudoKey]stdimage.Image)
	s.pseudoBgImageLists = make(map[style.PseudoKey][]stdimage.Image)
	s.pseudoBgVectorRef = make(map[style.PseudoKey]string)
	s.borderImages = make(map[dom.NodeID]stdimage.Image)
	s.masks = make(map[dom.NodeID]stdimage.Image)
	s.pseudoMasks = make(map[style.PseudoKey]stdimage.Image)
	s.bgVectorSrc = make(map[string][]byte)
	s.bgVectorRef = make(map[dom.NodeID]string)
	s.bgNoRatio = make(map[string]bool)
	s.imageCache = make(map[string]stdimage.Image)
	s.parserDataImageTried = make(map[string]bool)
	s.svgFallback = make(map[string]bool)
	s.svgNoRatio = make(map[string]bool)
	s.svgRatioOnly = make(map[string]bool)
	s.svgMetaNatural = make(map[string]layout.NaturalSize)
	s.imgReservation = newImageReservation(MaxDocumentDecodedPixels)
	s.bgVectorUsed = 0
}

func (s *Session) DeferredImagesPending() int {
	s.imgMu.Lock()
	defer s.imgMu.Unlock()
	return len(s.pendingImgs)
}

func (s *Session) LoadDeferredImages(onReady func(loaded int)) {
	s.imgMu.Lock()
	refs := s.pendingImgs
	s.pendingImgs = nil
	s.imgMu.Unlock()
	loaded := 0
	if len(refs) > 0 && s.imgFetch != nil {
		atomic.AddInt32(&s.deferredActive, 1)
		defer atomic.AddInt32(&s.deferredActive, -1)
		byURL := s.fetchImages(refs)
		s.applyImages(refs, byURL)
		loaded = len(byURL)
	}
	if onReady != nil {
		onReady(loaded)
	}
}

func (s *Session) loadParserDataImages(doc *dom.Document) {
	if s == nil || doc == nil {
		return
	}
	s.initImageMaps()
	var refs []imgRef
	attempted := map[string]bool{}
	_ = walkDocumentNoStats(doc, nil, func(n *dom.Node) error {
		if !n.Element() || (n.Data != "img" && !dom.IsImageInput(n)) {
			return nil
		}
		candidate := resolveImgSource(n, s.viewportW, float32(s.dpr))
		src := strings.TrimSpace(candidate.Src)
		if !strings.HasPrefix(src, "data:") {
			return nil
		}
		s.imgMu.Lock()
		_, decoded := s.decodedNatural[n.ID]
		_, cached := s.imageCache[src]
		tried := s.parserDataImageTried[src]
		s.imgMu.Unlock()
		if decoded || (tried && !cached) {
			return nil
		}
		if !cached {
			attempted[src] = true
		}
		refs = append(refs, imgRef{id: n.ID, abs: src})
		return nil
	})
	if len(refs) == 0 {
		return
	}
	if len(attempted) > 0 {
		s.imgMu.Lock()
		for src := range attempted {
			s.parserDataImageTried[src] = true
		}
		s.imgMu.Unlock()
	}
	s.applyImages(refs, s.fetchImages(refs))
}

func (s *Session) collectImageRefs() []imgRef {
	s.updateImgSourceSizes()
	var refs, generatedRefs []imgRef
	seenGeneratedStyles := make(map[string]bool)
	seenGeneratedURLs := make(map[string]bool)
	var uniq []string
	seen := make(map[string]bool)
	_ = walkDocumentNoStats(s.Doc, nil, func(n *dom.Node) error {
		if !n.Element() {
			return nil
		}
		if n.Data == "img" || dom.IsImageInput(n) {
			candidate := resolveImgSource(n, s.viewportW, float32(s.dpr))
			if src := strings.TrimSpace(candidate.Src); src != "" {
				if strings.HasPrefix(src, "data:") {
					refs = append(refs, imgRef{id: n.ID, abs: src})
					if !seen[src] {
						seen[src] = true
						uniq = append(uniq, src)
					}
					return nil
				}
				if abs, ok := s.resolveImageURL(s.imgBase, src); ok {
					refs = append(refs, imgRef{id: n.ID, abs: abs})
					if !seen[abs] {
						seen[abs] = true
						uniq = append(uniq, abs)
					}
				}
			}
		}
		if st, ok := s.Styles[n.ID]; ok {
			for _, u := range backgroundImageURLs(st.BackgroundImageRaw, st.BackgroundImage) {
				s.appendImageRef(&refs, &uniq, seen, imgRef{id: n.ID, bg: true}, u)
			}
		}
		for _, pseudo := range []string{"before", "after", "first-letter"} {
			key := style.PseudoKey{NodeID: n.ID, Pseudo: pseudo}
			ps, ok := s.PseudoStyles[key]
			if !ok {
				continue
			}
			if pseudo != "first-letter" && ps.Display != style.DisplayNone && !seenGeneratedStyles[ps.ContentRaw] {
				seenGeneratedStyles[ps.ContentRaw] = true
				generatedRefs = s.appendGeneratedImageRefs(generatedRefs, ps, seenGeneratedURLs)
			}
			if ps.BackgroundImage != "" {
				for _, u := range backgroundImageURLs(ps.BackgroundImageRaw, ps.BackgroundImage) {
					s.appendImageRef(&refs, &uniq, seen, imgRef{bg: true, pseudo: key, hasPseudo: true}, u)
				}
			}
			s.appendImageRef(&refs, &uniq, seen, imgRef{mask: true, cors: true, pseudo: key, hasPseudo: true}, ps.MaskImage)
		}
		if st, ok := s.Styles[n.ID]; ok {
			s.appendImageRef(&refs, &uniq, seen, imgRef{id: n.ID, mask: true, cors: true}, st.MaskImage)
			s.appendImageRef(&refs, &uniq, seen, imgRef{id: n.ID, bg: true, border: true}, st.BorderImageValue().Source)
		}
		return nil
	})
	return append(refs, generatedRefs...)
}

func (s *Session) fetchImageBytes(u string) ([]byte, error) {
	if strings.HasPrefix(u, "data:") {
		return decodeDataImageURL(u)
	}
	if s.imgFetch == nil {
		return nil, fmt.Errorf("engine: no image fetcher for %q", u)
	}
	if bad, mixed := mixedContentURL(s.documentBase(), u); mixed {
		s.reportMixed(MixedContentImage, bad)
		return nil, errMixedContentBlocked
	}
	return s.imgFetch(s.imgBase, u)
}

type imageFetchUnit struct {
	key       string
	abs       string
	bgOnly    bool
	initiator string
}

func (s *Session) fetchImages(refs []imgRef) map[string]stdimage.Image {
	uniq := make([]imageFetchUnit, 0, len(refs))
	seen := make(map[string]int)
	bgOnly := make(map[string]bool)
	initiator := make(map[string]string)
	for _, r := range refs {
		key := r.fetchKey()
		kind := "css"
		if !r.bg && !r.mask && r.generated == "" {
			kind = "img"
		}
		if idx, ok := seen[key]; ok {
			if !r.bg {
				bgOnly[key] = false
			}
			if initiator[key] != "img" && kind == "img" {
				initiator[key] = kind
				uniq[idx].initiator = kind
			}
			continue
		}
		seen[key] = len(uniq)
		bgOnly[key] = r.bg
		initiator[key] = kind
		uniq = append(uniq, imageFetchUnit{key: key, abs: r.abs, bgOnly: r.bg, initiator: kind})
	}
	absByKey := make(map[string]string, len(uniq))
	for _, unit := range uniq {
		absByKey[unit.key] = unit.abs
	}
	byURL := make(map[string]stdimage.Image, len(uniq))
	s.imgMu.Lock()
	for _, unit := range uniq {
		if img, ok := s.imageCache[unit.key]; ok {
			byURL[unit.key] = img
		}
	}
	s.imgMu.Unlock()
	fresh := uniq[:0]
	for _, unit := range uniq {
		if _, ok := byURL[unit.key]; ok {
			continue
		}
		fresh = append(fresh, unit)
	}
	uniq = fresh
	var mu sync.Mutex
	loaded := 0
	if len(uniq) > maxLoadedImages {
		uniq = uniq[:maxLoadedImages]
	}
	deadline := time.Now().Add(ImageFetchBudget)
	const imageWorkers = 12
	sem := make(chan struct{}, imageWorkers)
	var wg sync.WaitGroup
	s.imgMu.Lock()
	if s.imgReservation == nil {
		s.imgReservation = newImageReservation(MaxDocumentDecodedPixels)
	}
	reservation := s.imgReservation
	s.imgMu.Unlock()
	for _, unit := range uniq {
		unit := unit
		if time.Now().After(deadline) {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			mu.Lock()
			full := loaded >= maxLoadedImages
			mu.Unlock()
			if full {
				return
			}
			u := unit.abs
			var startedAt float64
			if s.jsRT != nil {
				startedAt = s.jsRT.PerformanceNow()
			}
			data, err := s.fetchImageBytes(u)
			if err != nil || len(data) == 0 {
				return
			}
			if !s.sub.take(len(data)) {
				return
			}
			if s.jsRT != nil && !strings.HasPrefix(u, "data:") {
				s.jsRT.RecordResourceTiming(unit.initiator, u, startedAt, len(data), true)
			}
			if bgOnly[unit.key] && imgdec.IsSVG(data) {
				hasDims, hasRatio := imgdec.SVGIntrinsicKind(data)
				if (!hasDims && !hasRatio) || imgdec.SVGPreserveNone(data) {
					mu.Lock()
					if s.bgVectorSrc == nil {
						s.bgVectorSrc = make(map[string][]byte)
					}
					s.bgVectorSrc[u] = data
					if !hasDims && !hasRatio {
						if s.bgNoRatio == nil {
							s.bgNoRatio = make(map[string]bool)
						}
						s.bgNoRatio[u] = true
					}
					mu.Unlock()
					return
				}
			}
			cfg, err := imgdec.Probe(data)
			if err != nil {
				if w, h, ok := imgdec.SVGOversizedIntrinsicSize(data); ok {
					mu.Lock()
					if s.svgMetaNatural == nil {
						s.svgMetaNatural = make(map[string]layout.NaturalSize)
					}
					s.svgMetaNatural[u] = layout.NaturalSize{W: float32(w), H: float32(h)}
					mu.Unlock()
				}
				return
			}
			pixels := int64(cfg.Width) * int64(cfg.Height)
			if !reservation.reserve(pixels) {
				return
			}
			img, err := imgdec.Decode(data)
			if err != nil {
				reservation.release(pixels)
				return
			}
			fallback := false
			noRatio := false
			ratioOnly := false
			if imgdec.IsSVG(data) {
				hasDims, hasRatio := imgdec.SVGIntrinsicKind(data)
				fallback = !hasDims && !hasRatio
				noRatio = !hasDims && !hasRatio
				if hasRatio && !hasDims {
					_, _, hasW, hasH := imgdec.SVGAbsoluteDims(data)
					ratioOnly = !hasW && !hasH
				}
			}
			mu.Lock()
			loaded++
			byURL[unit.key] = img
			if fallback {
				s.svgFallback[u] = true
			}
			if noRatio {
				if s.svgNoRatio == nil {
					s.svgNoRatio = make(map[string]bool)
				}
				s.svgNoRatio[u] = true
			}
			if ratioOnly {
				if s.svgRatioOnly == nil {
					s.svgRatioOnly = make(map[string]bool)
				}
				s.svgRatioOnly[u] = true
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	s.imgMu.Lock()
	for unitKey, img := range byURL {
		s.imageCache[unitKey] = img
		if abs, ok := absByKey[unitKey]; ok {
			s.imageCache[abs] = img
		}
	}
	s.imgMu.Unlock()
	return byURL
}

func (s *Session) applyImages(refs []imgRef, byURL map[string]stdimage.Image) {
	s.imgMu.Lock()
	defer s.imgMu.Unlock()
	claimed := make(map[dom.NodeID]bool)
	claimedPseudo := make(map[style.PseudoKey]bool)
	bgLists := make(map[dom.NodeID][]stdimage.Image)
	pseudoBgLists := make(map[style.PseudoKey][]stdimage.Image)
	claimedBorder := make(map[dom.NodeID]bool)
	claimedMask := make(map[dom.NodeID]bool)
	claimedPseudoMask := make(map[style.PseudoKey]bool)
	for _, r := range refs {
		if r.generated != "" {
			if img, ok := byURL[r.fetchKey()]; ok {
				s.generatedImages[r.generated] = img
			}
			continue
		}
		if r.mask {
			if r.hasPseudo {
				if claimedPseudoMask[r.pseudo] {
					continue
				}
				if img, ok := byURL[r.fetchKey()]; ok {
					if s.pseudoMasks == nil {
						s.pseudoMasks = make(map[style.PseudoKey]stdimage.Image)
					}
					s.pseudoMasks[r.pseudo] = img
					claimedPseudoMask[r.pseudo] = true
				}
				continue
			}
			if claimedMask[r.id] {
				continue
			}
			if img, ok := byURL[r.fetchKey()]; ok {
				s.masks[r.id] = img
				claimedMask[r.id] = true
			}
			continue
		}
		if r.border {
			if claimedBorder[r.id] {
				continue
			}
			if _, ok := s.bgVectorSrc[r.abs]; ok {
				continue
			}
			if img, ok := byURL[r.fetchKey()]; ok {
				s.borderImages[r.id] = img
				claimedBorder[r.id] = true
			}
			continue
		}
		if r.bg {
			idx := 0
			if r.hasPseudo {
				idx = len(pseudoBgLists[r.pseudo])
				pseudoBgLists[r.pseudo] = append(pseudoBgLists[r.pseudo], nil)
			} else {
				idx = len(bgLists[r.id])
				bgLists[r.id] = append(bgLists[r.id], nil)
			}
			if _, ok := s.bgVectorSrc[r.abs]; ok {
				if idx == 0 {
					if r.hasPseudo {
						s.pseudoBgVectorRef[r.pseudo] = r.abs
					} else {
						s.bgVectorRef[r.id] = r.abs
					}
				}
				continue
			}
			img, ok := byURL[r.fetchKey()]
			if !ok {
				continue
			}
			if r.hasPseudo {
				pseudoBgLists[r.pseudo][idx] = img
				if !claimedPseudo[r.pseudo] {
					s.pseudoBgImages[r.pseudo] = img
					claimedPseudo[r.pseudo] = true
				}
			} else {
				bgLists[r.id][idx] = img
				if !claimed[r.id] {
					s.bgImages[r.id] = img
					claimed[r.id] = true
				}
			}
			continue
		}
		img, ok := byURL[r.fetchKey()]
		if !ok {
			if nat, has := s.svgMetaNatural[r.abs]; has {
				if s.decodedNatural == nil {
					s.decodedNatural = make(map[dom.NodeID]layout.NaturalSize)
				}
				s.decodedNatural[r.id] = nat
				s.syncNaturalSizeLocked(r.id)
			}
			continue
		}
		if b := img.Bounds(); b.Dx() > 0 && b.Dy() > 0 {
			noRatio := s.svgNoRatio[r.abs]
			ratioOnly := s.svgRatioOnly[r.abs]
			s.decodedNatural[r.id] = layout.NaturalSize{W: float32(b.Dx()), H: float32(b.Dy()), NoRatio: noRatio, RatioOnly: ratioOnly}
			s.syncNaturalSizeLocked(r.id)
			s.images[r.id] = img
		}
	}
	if s.bgImageLists == nil {
		s.bgImageLists = make(map[dom.NodeID][]stdimage.Image)
	}
	for id, list := range bgLists {
		s.bgImageLists[id] = list
	}
	if s.pseudoBgImageLists == nil {
		s.pseudoBgImageLists = make(map[style.PseudoKey][]stdimage.Image)
	}
	for key, list := range pseudoBgLists {
		s.pseudoBgImageLists[key] = list
	}
}

func (s *Session) attachVectorBackground(candidate *layout.Arena, i int, abs string) {
	data, ok := s.bgVectorSrc[abs]
	if !ok || len(data) == 0 {
		return
	}
	obj := &candidate.Objects[i]
	if obj.Style == nil {
		return
	}
	x0, y0, x1, y1 := obj.BgAreaRect(obj.Style.BackgroundOrigin)
	areaW, areaH := x1-x0, y1-y0
	if areaW <= 0 || areaH <= 0 {
		return
	}
	var natW, natH float32
	if cfg, err := imgdec.Probe(data); err == nil {
		natW, natH = float32(cfg.Width), float32(cfg.Height)
	}
	if obj.Style.BackgroundSize == style.BgSizeAuto {
		if hasDims, _ := imgdec.SVGIntrinsicKind(data); !hasDims {
			aw, ah, hasW, hasH := imgdec.SVGAbsoluteDims(data)
			rw, rh, hasRatio := imgdec.SVGRatio(data)
			switch {
			case hasW && hasH:
				natW, natH = float32(aw), float32(ah)
			case hasW && hasRatio && rw > 0:
				natW, natH = float32(aw), float32(aw*rh/rw)
			case hasH && hasRatio && rh > 0:
				natW, natH = float32(ah*rw/rh), float32(ah)
			case hasW:
				natW, natH = float32(aw), areaH
			case hasH:
				natW, natH = areaW, float32(ah)
			case hasRatio && rw > 0 && rh > 0:
				scale := areaW / float32(rw)
				if s := areaH / float32(rh); s < scale {
					scale = s
				}
				natW, natH = float32(rw)*scale, float32(rh)*scale
			default:
				if imgdec.SVGDefersBothSides(data) {
					natW, natH = areaW, areaH
				}
			}
		}
	}
	if bs := obj.Style.BackgroundSize; bs == style.BgSizeCover || bs == style.BgSizeContain {
		if hasDims, _ := imgdec.SVGIntrinsicKind(data); !hasDims {
			if rw, rh, ok := imgdec.SVGRatio(data); ok {
				natW, natH = float32(rw), float32(rh)
			}
		}
	}
	tileW, tileH := paint.BGTileSize(obj.Style, areaW, areaH, natW, natH, s.bgNoRatio[abs])
	tw, th := int(tileW+0.5), int(tileH+0.5)
	if tw <= 0 || th <= 0 {
		return
	}
	if tw > imgdec.MaxImageDimension || th > imgdec.MaxImageDimension {
		if obj.Style.BackgroundSize != style.BgSizeCover {
			return
		}
		scale := float64(imgdec.MaxImageDimension) / float64(tw)
		if s := float64(imgdec.MaxImageDimension) / float64(th); s < scale {
			scale = s
		}
		tw = int(float64(tw)*scale + 0.5)
		th = int(float64(th)*scale + 0.5)
		if tw <= 0 || th <= 0 {
			tw = int(areaW + 0.5)
			th = int(areaH + 0.5)
		}
		if tw <= 0 || th <= 0 || tw > imgdec.MaxImageDimension || th > imgdec.MaxImageDimension {
			return
		}
	}
	pixels := int64(tw) * int64(th)
	if s.imgReservation == nil || !s.imgReservation.reserve(pixels) {
		return
	}
	img, err := imgdec.DecodeSVGAt(data, tw, th)
	if err != nil {
		s.imgReservation.release(pixels)
		return
	}
	s.bgVectorUsed += pixels
	obj.BgImage = img
	obj.BgVector = true
	obj.BgNoRatio = s.bgNoRatio[abs]
}
