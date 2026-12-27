package layout

import (
	"image"
	"strconv"
	"strings"
	"unicode"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

type ObjectID uint32

const rootID ObjectID = 1

type Object struct {
	Node  *dom.Node
	Style *style.ComputedStyle

	Key BoxKey

	Parent ObjectID

	FirstKid, LastKid        ObjectID
	NextSibling, PrevSibling ObjectID

	X, Y, W, H                                           float32
	DefiniteH                                            float32
	MarginTop, MarginRight, MarginBottom, MarginLeft     float32
	PaddingTop, PaddingRight, PaddingBottom, PaddingLeft float32
	BorderTop, BorderRight, BorderBottom, BorderLeft     float32

	CollapsedBorderRight  *style.ComputedStyle
	CollapsedBorderBottom *style.ComputedStyle

	GlyphOrder []int

	BidiLevels []byte

	InlineFragments   []frame.RectF
	InlineMiddleFrags []bool

	GridCols    []float32
	GridRows    []float32
	GridCol     int
	GridRow     int
	GridColSpan int
	GridRowSpan int

	Image          any
	GeneratedImage bool

	BgImage any

	BgImages []image.Image

	MaskImage any

	BorderImage any

	Media any

	BgVector bool

	BgNoRatio bool

	StaticX, StaticY float32

	posShiftX, posShiftY       float32
	motionShiftX, motionShiftY float32

	floatBottomL, floatBottomR float32
	floatSeedL, floatSeedR     float32
	floatTop                   float32
	floatSeedTop               float32
	floatSeedHas               bool
	lineBandTop                float32
	lineBandHas                bool

	Baseline     float32
	LastBaseline float32
	inlineLines  int
	rowLines     int
	flags        uint8
}

const (
	flagInlineLaidOut uint8 = 1 << iota
	flagOutOfFlow
	flagRowPlaced
	flagAnonymous
	flagMinHeightClamped
	flagFlexSized
	flagHasBaseline
	flagHasLastBaseline
)

func (o *Object) IsImageInput() bool {
	return o != nil && dom.IsImageInput(o.Node)
}

func (o *Object) ContentRect() (x0, y0, x1, y1 float32) {
	x0 = o.X + o.BorderLeft + o.PaddingLeft
	y0 = o.Y + o.BorderTop + o.PaddingTop
	x1 = x0 + o.W
	y1 = y0 + o.H
	return
}

func (o *Object) BorderRect() (x0, y0, x1, y1 float32) {
	x0 = o.X
	y0 = o.Y
	x1 = x0 + o.W + o.PaddingLeft + o.PaddingRight + o.BorderLeft + o.BorderRight
	y1 = y0 + o.H + o.PaddingTop + o.PaddingBottom + o.BorderTop + o.BorderBottom
	return
}

func (o *Object) BgAreaRect(box style.BgBox) (x0, y0, x1, y1 float32) {
	x0, y0, x1, y1 = o.BorderRect()
	switch box {
	case style.BgBoxPadding, style.BgBoxContent:
		x0 += o.BorderLeft
		y0 += o.BorderTop
		x1 -= o.BorderRight
		y1 -= o.BorderBottom
		if box == style.BgBoxContent {
			x0 += o.PaddingLeft
			y0 += o.PaddingTop
			x1 -= o.PaddingRight
			y1 -= o.PaddingBottom
		}
	}
	return x0, y0, x1, y1
}

func (o *Object) BorderW() float32 {
	return o.W + o.PaddingLeft + o.PaddingRight + o.BorderLeft + o.BorderRight
}

func (o *Object) BorderH() float32 {
	return o.H + o.PaddingTop + o.PaddingBottom + o.BorderTop + o.BorderBottom
}

type Metrics interface {
	GlyphAdvance(sizePx int32, r rune, slot frame.FontSlot) int32
	GlyphAdvanceFixed(sizePx int32, r rune, slot frame.FontSlot) int32
	LineMetrics(sizePx int32, slot frame.FontSlot) (ascent, descent, normalLineHeight int32)
	XHeightFixed(sizePx int32, slot frame.FontSlot) int32
}

type RuneMetrics interface {
	RuneLineMetrics(sizePx int32, r rune, slot frame.FontSlot) (ascent, descent, normalLineHeight int32, ok bool)
}

type KernMetrics interface {
	PairAdvanceFixed(sizePx int32, prev, curr rune, slot frame.FontSlot) int32
}

type ShapeMetrics interface {
	ShapeTextFixed(sizePx int32, text string, slot frame.FontSlot) ([]uint16, []int32, bool)
}

type PositionSynthMetrics interface {
	SynthesizePosition(sizePx int32, text string, slot frame.FontSlot) bool
}

type WordMeasureMetrics interface {
	MeasureASCIIWordFixed(sizePx int32, word string, slot frame.FontSlot) (int64, bool)
}

func SynthesizePositionFor(m Metrics, sizePx int32, text string, slot frame.FontSlot) frame.FontSlot {
	if slot.VariantPosition != "sub" && slot.VariantPosition != "super" {
		return slot
	}
	if vm, ok := m.(PositionSynthMetrics); ok && vm.SynthesizePosition(sizePx, text, slot) {
		slot.SynthPosition = slot.VariantPosition
	}
	return slot
}

type Arena struct {
	Objects []Object
	byNode  map[dom.NodeID]ObjectID

	byKey   map[BoxKey]ObjectID
	wordSeq uint16
	anonSeq uint16

	PassCounts [5]uint64

	Metrics Metrics

	QuirksMode bool

	NaturalSizes    map[dom.NodeID]NaturalSize
	generatedImages map[string]image.Image
	generatedParts  map[string][]style.GeneratedImagePart
	generatedBoxes  int

	ViewportH float32

	ViewportW float32

	ScrollProvider func(obj *Object, prop string) float64

	RootScrollX float32

	RootScrollY float32

	HasViewportDependentPos bool

	MeasurePctSet bool
	MeasurePctW   float32
	MeasurePctH   float32

	QuoteDepth int

	FirstLineStyles map[dom.NodeID]*style.ComputedStyle

	PlaceholderStyles map[dom.NodeID]*style.ComputedStyle

	inlineFragLines map[ObjectID]map[int]frame.RectF

	floatSubtree map[ObjectID]bool
	floatKids    map[ObjectID][]ObjectID

	styleIndexBuilt bool
	hasAnonymousObj bool
	nodeObjFirst    map[dom.NodeID]ObjectID
	nodeObjExtra    map[dom.NodeID][]ObjectID

	wordNodeSlabs   [][]dom.Node
	wordNodeSlabIdx int
	wordNodeCur     []dom.Node
	wordNodeIdx     int

	anonStyleSlabs   [][]style.ComputedStyle
	anonStyleSlabIdx int
	anonStyleSlab    []style.ComputedStyle
	anonStyleIdx     int
}

func (a *Arena) allocAnonBlockStyle(parent *style.ComputedStyle) *style.ComputedStyle {
	if a.anonStyleIdx >= len(a.anonStyleSlab) {
		if a.anonStyleSlabIdx < len(a.anonStyleSlabs) {
			a.anonStyleSlab = a.anonStyleSlabs[a.anonStyleSlabIdx]
			a.anonStyleSlabIdx++
			a.anonStyleIdx = 0
		} else {
			slab := make([]style.ComputedStyle, 32)
			a.anonStyleSlabs = append(a.anonStyleSlabs, slab)
			a.anonStyleSlabIdx = len(a.anonStyleSlabs)
			a.anonStyleSlab = slab
			a.anonStyleIdx = 0
		}
	}
	dst := &a.anonStyleSlab[a.anonStyleIdx]
	a.anonStyleIdx++
	style.InitAnonymousBlockStyle(dst, parent)
	return dst
}

type NaturalSize struct {
	W, H       float32
	FromSource bool
	Fallback   bool
	NoRatio    bool
	RatioOnly  bool
}

func NewArena() *Arena {
	return newArenaWithCap(64, 0)
}

func newArenaWithCap(objCap, nodeCap int) *Arena {
	if objCap < 2 {
		objCap = 64
	}
	var byNode map[dom.NodeID]ObjectID
	if nodeCap > 0 {
		byNode = make(map[dom.NodeID]ObjectID, nodeCap)
	} else {
		byNode = make(map[dom.NodeID]ObjectID)
	}
	a := &Arena{
		Objects: make([]Object, 2, objCap),
		byNode:  byNode,
	}
	a.Objects[1].DefiniteH = -1
	return a
}

func (a *Arena) Alloc() (ObjectID, *Object) {
	id := ObjectID(len(a.Objects))
	if int(id) < cap(a.Objects) {
		a.Objects = a.Objects[:id+1]
		o := &a.Objects[id]
		o.DefiniteH = -1
		return id, o
	}
	a.Objects = append(a.Objects, Object{DefiniteH: -1})
	return id, &a.Objects[id]
}

func (a *Arena) ResetForRebuild(objCap, nodeCap int) {
	if objCap < 2 {
		objCap = 64
	}
	if cap(a.Objects) < objCap {
		a.Objects = make([]Object, 2, objCap)
	} else {
		clear(a.Objects)
		a.Objects = a.Objects[:2]
	}
	a.Objects[1].DefiniteH = -1

	if a.byNode == nil {
		if nodeCap > 0 {
			a.byNode = make(map[dom.NodeID]ObjectID, nodeCap)
		} else {
			a.byNode = make(map[dom.NodeID]ObjectID)
		}
	} else {
		clear(a.byNode)
	}
	if a.byKey != nil {
		clear(a.byKey)
		a.byKey = nil
	}

	a.wordSeq = 0
	a.anonSeq = 0
	a.PassCounts = [5]uint64{}
	a.Metrics = nil
	a.QuirksMode = false
	a.NaturalSizes = nil
	a.generatedImages = nil
	a.generatedParts = nil
	a.generatedBoxes = 0
	a.ViewportH = 0
	a.ViewportW = 0
	a.ScrollProvider = nil
	a.RootScrollX = 0
	a.RootScrollY = 0
	a.HasViewportDependentPos = false
	a.MeasurePctSet = false
	a.MeasurePctW = 0
	a.MeasurePctH = 0
	a.QuoteDepth = 0
	clear(a.FirstLineStyles)
	clear(a.PlaceholderStyles)
	a.inlineFragLines = nil
	a.floatSubtree = nil
	a.floatKids = nil
	a.styleIndexBuilt = false
	a.hasAnonymousObj = false
	clear(a.nodeObjFirst)
	clear(a.nodeObjExtra)

	// Clear only the used portions of slabs so old DOM/style pointers are released.
	for i := 0; i < a.wordNodeSlabIdx && i < len(a.wordNodeSlabs); i++ {
		if i == a.wordNodeSlabIdx-1 && a.wordNodeIdx < len(a.wordNodeSlabs[i]) {
			clear(a.wordNodeSlabs[i][:a.wordNodeIdx])
		} else {
			clear(a.wordNodeSlabs[i])
		}
	}
	a.wordNodeSlabIdx = 0
	a.wordNodeCur = nil
	a.wordNodeIdx = 0

	for i := 0; i < a.anonStyleSlabIdx && i < len(a.anonStyleSlabs); i++ {
		if i == a.anonStyleSlabIdx-1 && a.anonStyleIdx < len(a.anonStyleSlabs[i]) {
			clear(a.anonStyleSlabs[i][:a.anonStyleIdx])
		} else {
			clear(a.anonStyleSlabs[i])
		}
	}
	a.anonStyleSlabIdx = 0
	a.anonStyleSlab = nil
	a.anonStyleIdx = 0
}

func (a *Arena) allocWordNode(src *dom.Node, word string) *dom.Node {
	if a.wordNodeIdx >= len(a.wordNodeCur) {
		if a.wordNodeSlabIdx < len(a.wordNodeSlabs) {
			slab := a.wordNodeSlabs[a.wordNodeSlabIdx]
			a.wordNodeSlabIdx++
			a.wordNodeCur = slab
			a.wordNodeIdx = 0
		} else {
			slabSize := 256
			if len(a.wordNodeSlabs) >= 2 {
				slabSize = 1024
			}
			slab := make([]dom.Node, slabSize)
			a.wordNodeSlabs = append(a.wordNodeSlabs, slab)
			a.wordNodeSlabIdx = len(a.wordNodeSlabs)
			a.wordNodeCur = slab
			a.wordNodeIdx = 0
		}
	}
	dst := &a.wordNodeCur[a.wordNodeIdx]
	a.wordNodeIdx++
	dst.ID = src.ID
	dst.Type = src.Type
	dst.DataContent = word
	dst.Parent = src.Parent
	dst.Doc = src.Doc
	return dst
}

func (a *Arena) Get(id ObjectID) *Object {
	return &a.Objects[id]
}

func (a *Arena) ForNode(id dom.NodeID) (ObjectID, bool) {
	oid, ok := a.byNode[id]
	return oid, ok
}

func (a *Arena) setKey(id ObjectID, k BoxKey) {
	a.Objects[id].Key = k
	if a.byKey != nil {
		a.byKey[k] = id
	}
}

func (a *Arena) ForKey(k BoxKey) (ObjectID, bool) {
	if a.byKey == nil {
		a.byKey = make(map[BoxKey]ObjectID, len(a.Objects))
		for i := 1; i < len(a.Objects); i++ {
			if key := a.Objects[i].Key; key != 0 {
				a.byKey[key] = ObjectID(i)
			}
		}
	}
	id, ok := a.byKey[k]
	return id, ok
}

func (a *Arena) anonNodeID(id ObjectID) uint32 {
	for cur := id; cur != 0; cur = a.Objects[cur].Parent {
		if n := a.Objects[cur].Node; n != nil && n.ID != 0 {
			return uint32(n.ID)
		}
	}
	return 0
}

func (a *Arena) FCCount(k FCKind) uint64 { return a.PassCounts[k] }

func (a *Arena) RefreshPlaceholderStyles(pseudoStyles map[style.PseudoKey]*style.ComputedStyle) {
	if a == nil {
		return
	}
	if len(pseudoStyles) == 0 {
		a.PlaceholderStyles = nil
		a.FirstLineStyles = nil
		return
	}
	var updatedPlaceholder map[dom.NodeID]*style.ComputedStyle
	var updatedFirstLine map[dom.NodeID]*style.ComputedStyle
	for key, cs := range pseudoStyles {
		if cs == nil {
			continue
		}
		switch key.Pseudo {
		case "placeholder":
			if updatedPlaceholder == nil {
				updatedPlaceholder = make(map[dom.NodeID]*style.ComputedStyle)
			}
			updatedPlaceholder[key.NodeID] = cs
		case "first-line":
			if updatedFirstLine == nil {
				updatedFirstLine = make(map[dom.NodeID]*style.ComputedStyle)
			}
			updatedFirstLine[key.NodeID] = cs
		}
	}
	a.PlaceholderStyles = updatedPlaceholder
	a.FirstLineStyles = updatedFirstLine
	for i := 1; i < len(a.Objects); i++ {
		if a.Objects[i].Key.Kind() != BoxKindPseudoFirstLetter {
			continue
		}
		nid := dom.NodeID(a.Objects[i].Key.NodeID())
		if flStyle, ok := pseudoStyles[style.PseudoKey{NodeID: nid, Pseudo: "first-letter"}]; ok && flStyle != nil {
			st := flStyle
			if st.Float != style.FloatNone && st.Display == style.DisplayInline {
				stCopy := *st
				stCopy.Display = style.DisplayBlock
				st = &stCopy
			}
			a.Objects[i].Style = st
		}
	}
}

func (a *Arena) RefreshComputedStyles(styles map[dom.NodeID]*style.ComputedStyle) bool {
	if a == nil {
		return false
	}
	for i := 1; i < len(a.Objects); i++ {
		obj := &a.Objects[i]
		if obj.flags&flagAnonymous != 0 {
			return false
		}
		if obj.Node != nil && obj.Node.ID != 0 {
			if _, ok := styles[obj.Node.ID]; !ok && obj.Style != nil {
				return false
			}
		}
	}
	for i := 1; i < len(a.Objects); i++ {
		obj := &a.Objects[i]
		if obj.Node != nil {
			obj.Style = styles[obj.Node.ID]
		}
	}
	return true
}

func (a *Arena) ensureStyleIndex() {
	if a.styleIndexBuilt {
		return
	}
	a.styleIndexBuilt = true
	a.nodeObjFirst = make(map[dom.NodeID]ObjectID, len(a.Objects))
	for i := 1; i < len(a.Objects); i++ {
		obj := &a.Objects[i]
		if obj.flags&flagAnonymous != 0 {
			a.hasAnonymousObj = true
		}
		if obj.Node == nil {
			continue
		}
		id := obj.Node.ID
		if _, exists := a.nodeObjFirst[id]; !exists {
			a.nodeObjFirst[id] = ObjectID(i)
		} else {
			if a.nodeObjExtra == nil {
				a.nodeObjExtra = make(map[dom.NodeID][]ObjectID)
			}
			a.nodeObjExtra[id] = append(a.nodeObjExtra[id], ObjectID(i))
		}
	}
}

func (a *Arena) RefreshComputedStylesForNodes(styles map[dom.NodeID]*style.ComputedStyle, nodes []dom.NodeID) bool {
	if a == nil {
		return false
	}
	if len(nodes) == 0 {
		return true
	}
	if len(a.Objects) > 64 {
		a.ensureStyleIndex()
		if a.hasAnonymousObj {
			return false
		}
		for _, id := range nodes {
			cs := styles[id]
			if oid, ok := a.nodeObjFirst[id]; ok {
				a.Objects[oid].Style = cs
			}
			if extras := a.nodeObjExtra[id]; len(extras) > 0 {
				for _, oid := range extras {
					a.Objects[oid].Style = cs
				}
			}
		}
		return true
	}
	for i := 1; i < len(a.Objects); i++ {
		if a.Objects[i].flags&flagAnonymous != 0 {
			return false
		}
	}
	wanted := make(map[dom.NodeID]struct{}, len(nodes))
	for _, id := range nodes {
		wanted[id] = struct{}{}
	}
	for i := 1; i < len(a.Objects); i++ {
		obj := &a.Objects[i]
		if obj.Node == nil {
			continue
		}
		if _, ok := wanted[obj.Node.ID]; ok {
			obj.Style = styles[obj.Node.ID]
		}
	}
	return true
}

func (a *Arena) Link(parent, kid ObjectID) {
	p := &a.Objects[parent]
	k := &a.Objects[kid]
	k.Parent = parent
	if p.FirstKid == 0 {
		p.FirstKid = kid
		p.LastKid = kid
		return
	}
	last := &a.Objects[p.LastKid]
	last.NextSibling = kid
	k.PrevSibling = p.LastKid
	p.LastKid = kid
}

func Build(doc *dom.Document, styles map[dom.NodeID]*style.ComputedStyle, pseudoStyles map[style.PseudoKey]*style.ComputedStyle) *Arena {
	return BuildWithGeneratedImages(doc, styles, pseudoStyles, nil)
}

func BuildWithGeneratedImages(doc *dom.Document, styles map[dom.NodeID]*style.ComputedStyle, pseudoStyles map[style.PseudoKey]*style.ComputedStyle, images map[string]image.Image) *Arena {
	return BuildWithGeneratedImagesHint(doc, styles, pseudoStyles, images, 0)
}

func BuildWithGeneratedImagesHint(doc *dom.Document, styles map[dom.NodeID]*style.ComputedStyle, pseudoStyles map[style.PseudoKey]*style.ComputedStyle, images map[string]image.Image, objCapHint int) *Arena {
	return BuildIntoArena(nil, doc, styles, pseudoStyles, images, objCapHint)
}

func BuildIntoArena(reuse *Arena, doc *dom.Document, styles map[dom.NodeID]*style.ComputedStyle, pseudoStyles map[style.PseudoKey]*style.ComputedStyle, images map[string]image.Image, objCapHint int) *Arena {
	objCap := 64
	nodeNeed := 0
	if doc != nil {
		if n := countLayoutNodes(&doc.Node); n > 0 {
			nodeNeed = n + 2*len(pseudoStyles) + 2
			if objCapHint > n {
				objCap = objCapHint + objCapHint/16 + 64
			} else {
				reserve := 3*n + n/2
				if reserve > arenaPreallocLimit {
					reserve = arenaPreallocLimit
				}
				objCap = reserve + 2*len(pseudoStyles) + 2
			}
			if objCap < 64 {
				objCap = 64
			}
		}
	}
	var a *Arena
	if reuse != nil {
		// Avoid +6.25% geometric re-allocation on every reflow when the existing
		// backing array already fits the previous build's object count.
		reuseCap := objCap
		if objCapHint > 0 && cap(reuse.Objects) >= objCapHint {
			reuseCap = cap(reuse.Objects)
		}
		reuse.ResetForRebuild(reuseCap, nodeNeed)
		fresh := *reuse
		*reuse = Arena{}
		a = &fresh
	} else {
		a = newArenaWithCap(objCap, nodeNeed)
	}
	a.generatedImages = images
	defer func() { a.generatedImages, a.generatedParts = nil, nil }()
	if doc != nil {
		a.QuirksMode = doc.QuirksMode
	}
	a.Objects[rootID].Node = &doc.Node
	a.setKey(rootID, NewBoxKey(uint32(doc.Node.ID), BoxKindBlock, 0))
	if s, ok := styles[doc.Node.ID]; ok {
		a.Objects[rootID].Style = s
	}
	a.byNode[doc.Node.ID] = rootID
	for key, cs := range pseudoStyles {
		if key.Pseudo == "first-line" {
			if a.FirstLineStyles == nil {
				a.FirstLineStyles = make(map[dom.NodeID]*style.ComputedStyle)
			}
			a.FirstLineStyles[key.NodeID] = cs
		} else if key.Pseudo == "placeholder" {
			if a.PlaceholderStyles == nil {
				a.PlaceholderStyles = make(map[dom.NodeID]*style.ComputedStyle)
			}
			a.PlaceholderStyles[key.NodeID] = cs
		}
	}
	rootScope := &style.CounterScope{}
	for c := doc.Node.FirstChild; c != nil; c = c.NextSibling {
		if c.Element() || c.Type == dom.NodeText {
			kid := buildSubtree(a, c, doc, styles, pseudoStyles, rootScope)
			a.Link(rootID, kid)
		}
	}
	a.Objects[rootID].X = 0
	a.Objects[rootID].Y = 0
	return a
}

const arenaPreallocLimit = 1 << 17

func countLayoutNodes(root *dom.Node) int {
	n := 0
	stack := []*dom.Node{root}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top.ShadowRoot != nil {
			for c := top.ShadowRoot.FirstChild; c != nil; c = c.NextSibling {
				if c.Element() || c.Type == dom.NodeText {
					n++
				}
				if c.FirstChild != nil {
					stack = append(stack, c)
				}
			}
		}
		for c := top.FirstChild; c != nil; c = c.NextSibling {
			if c.Element() || c.Type == dom.NodeText {
				n++
			}
			if c.FirstChild != nil {
				stack = append(stack, c)
			}
		}
	}
	return n
}

func listItemChildCount(n *dom.Node) int {
	count := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Element() && c.Data == "li" {
			count++
		}
	}
	return count
}

func parseHTMLInteger(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	sign := 1
	i := 0
	if s[0] == '+' || s[0] == '-' {
		if s[0] == '-' {
			sign = -1
		}
		i++
	}
	if i >= len(s) || s[i] < '0' || s[i] > '9' {
		return 0, false
	}
	n := 0
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		n = n*10 + int(s[i]-'0')
	}
	return sign * n, true
}

func buildSubtree(a *Arena, n *dom.Node, doc *dom.Document, styles map[dom.NodeID]*style.ComputedStyle, pseudoStyles map[style.PseudoKey]*style.ComputedStyle, scope *style.CounterScope) ObjectID {
	return buildSubtreeWithHost(a, n, nil, doc, styles, pseudoStyles, scope)
}

func buildSubtreeWithHost(a *Arena, n *dom.Node, shadowHost *dom.Node, doc *dom.Document, styles map[dom.NodeID]*style.ComputedStyle, pseudoStyles map[style.PseudoKey]*style.ComputedStyle, scope *style.CounterScope) ObjectID {
	if n.ID != 0 {
		if id, ok := a.ForNode(n.ID); ok {
			return id
		}
	}
	id, obj := a.Alloc()
	if n.ID != 0 {
		a.byNode[n.ID] = id
	}
	obj.Node = n
	if s, ok := styles[n.ID]; ok {
		obj.Style = s
		if s != nil && isReplacedElement(obj) {
			switch s.Display {
			case style.DisplayTable:
				clone := *s
				clone.Display = style.DisplayBlock
				obj.Style = &clone
			case style.DisplayInlineTable, style.DisplayTableRow, style.DisplayTableCell,
				style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup,
				style.DisplayTableColumn, style.DisplayTableColumnGroup, style.DisplayTableCaption:
				clone := *s
				clone.Display = style.DisplayInline
				obj.Style = &clone
			}
		}
	}
	if n.ID != 0 {
		a.setKey(id, NewBoxKey(uint32(n.ID), boxKindForStyle(obj.Style), 0))
	}

	if n.Element() && obj.Style != nil {
		reset := obj.Style.CounterReset
		set := obj.Style.CounterSet
		incr := obj.Style.CounterIncrement

		if n.Data == "ol" || n.Data == "ul" || n.Data == "menu" {
			if _, has := reset["list-item"]; !has {
				start := 1
				reversed := false
				if n.Data == "ol" {
					reversed = n.HasAttribute("reversed")
					if v, ok := parseHTMLInteger(n.GetAttribute("start")); ok {
						start = v
					} else if reversed {
						start = listItemChildCount(n)
					}
				}
				base := start - 1
				if reversed {
					base = start + 1
				}
				m := make(map[string]int, len(reset)+1)
				for k, v := range reset {
					m[k] = v
				}
				m["list-item"] = base
				reset = m
			}
		}

		if obj.Style.Display == style.DisplayListItem || obj.Style.Display == style.DisplayInlineListItem {
			if n.Data == "li" {
				if v, ok := parseHTMLInteger(n.GetAttribute("value")); ok {
					m := make(map[string]int, len(set)+1)
					for k, vv := range set {
						m[k] = vv
					}
					m["list-item"] = v
					set = m
					if _, has := incr["list-item"]; !has {
						m2 := make(map[string]int, len(incr)+1)
						for k, vv := range incr {
							m2[k] = vv
						}
						m2["list-item"] = 0
						incr = m2
					}
				}
			}
			if _, has := incr["list-item"]; !has {
				step := 1
				if p := n.Parent; p != nil && p.Element() && p.Data == "ol" && p.HasAttribute("reversed") {
					step = -1
				}
				m := make(map[string]int, len(incr)+1)
				for k, v := range incr {
					m[k] = v
				}
				m["list-item"] = step
				incr = m
			}
		}

		scope = scope.ApplyReset(reset)
		scope = scope.ApplySet(set)
		scope = scope.ApplyIncrement(incr)
	}

	if obj.Style != nil && obj.Style.Display == style.DisplayInlineListItem {
		if markerID, ok := buildInlineMarker(a, doc, n, obj.Style, pseudoStyles, scope); ok {
			a.Link(id, markerID)
		}
	}

	if n.Element() && pseudoStyles != nil && n.IsTopLayerElement() {
		if backdropStyle, ok := pseudoStyles[style.PseudoKey{NodeID: n.ID, Pseudo: "backdrop"}]; ok && backdropStyle != nil && backdropStyle.Display != style.DisplayNone {
			backdropID := buildBackdropPseudoElement(a, n.ID, backdropStyle)
			a.Link(id, backdropID)
		}
	}

	if n.Element() && pseudoStyles != nil {
		if beforeStyle, ok := pseudoStyles[style.PseudoKey{NodeID: n.ID, Pseudo: "before"}]; ok {
			beforeID := buildPseudoElement(a, doc, n.ID, BoxKindPseudoBefore, beforeStyle, scope)
			a.Link(id, beforeID)
		}
	}

	var childHead *dom.Node
	currentHost := shadowHost
	if n.ShadowRoot != nil {
		childHead = n.ShadowRoot.FirstChild
		currentHost = n
	} else {
		childHead = n.FirstChild
	}
	textareaText := (*dom.Node)(nil)
	if n.Data == "textarea" {
		for c := childHead; c != nil; c = c.NextSibling {
			if c.Text() {
				textareaText = c
				break
			}
		}
		if n.InputValueInitialized && textareaText == nil && n.InputControlValue() != "" {
			virtualText := &dom.Node{Type: dom.NodeText, DataContent: n.InputControlValue(), Parent: n, Doc: doc}
			kid := buildSubtreeWithHost(a, virtualText, nil, doc, styles, pseudoStyles, scope)
			if obj.Style != nil {
				textStyle := *obj.Style
				textStyle.Display = style.DisplayInline
				a.Get(kid).Style = &textStyle
			}
			a.Link(id, kid)
		}
	}

	var flTextNode *dom.Node
	var flRemNode *dom.Node
	if n.Element() && pseudoStyles != nil && !flexOrGridContainer(obj.Style) {
		if flStyle, ok := pseudoStyles[style.PseudoKey{NodeID: n.ID, Pseudo: "first-letter"}]; ok && style.PseudoStyleApplies("first-letter", flStyle) {
			for c := childHead; c != nil; c = c.NextSibling {
				if !c.Element() && c.Type != dom.NodeText {
					continue
				}
				if c.Element() {
					break
				}
				if c.Type == dom.NodeText {
					if strings.TrimSpace(c.DataContent) != "" {
						flTextNode = c
						break
					}
				}
			}
			if flTextNode != nil {
				runes := []rune(flTextNode.DataContent)
				firstIdx := -1
				for i, r := range runes {
					if !unicode.IsSpace(r) {
						firstIdx = i
						break
					}
				}
				if firstIdx >= 0 {
					letter := string(runes[firstIdx])
					remCopy := *flTextNode
					remCopy.DataContent = string(runes[firstIdx+1:])
					flRemNode = &remCopy
					flID := buildFirstLetterPseudoElement(a, doc, n.ID, letter, flStyle)
					a.Link(id, flID)
				}
			}
		}
	}

	for c := childHead; c != nil; c = c.NextSibling {
		if !c.Element() && c.Type != dom.NodeText {
			continue
		}
		if c.Element() && c.Data == "slot" && currentHost != nil {
			if slotStyle := styles[c.ID]; slotStyle != nil && slotStyle.Display == style.DisplayNone {
				continue
			}
			slotName := c.GetAttribute("name")
			var assigned []*dom.Node
			for lc := currentHost.FirstChild; lc != nil; lc = lc.NextSibling {
				if !lc.Element() && lc.Type != dom.NodeText {
					continue
				}
				if lc.Type == dom.NodeText && strings.TrimSpace(lc.DataContent) == "" {
					continue
				}
				if slotName != "" {
					if lc.Element() && lc.GetAttribute("slot") == slotName {
						assigned = append(assigned, lc)
					}
				} else {
					if !lc.Element() || lc.GetAttribute("slot") == "" {
						assigned = append(assigned, lc)
					}
				}
			}
			if len(assigned) > 0 {
				for _, ak := range assigned {
					kid := buildSubtreeWithHost(a, ak, nil, doc, styles, pseudoStyles, scope)
					a.Link(id, kid)
				}
			} else {
				for sc := c.FirstChild; sc != nil; sc = sc.NextSibling {
					if sc.Element() || sc.Type == dom.NodeText {
						kid := buildSubtreeWithHost(a, sc, currentHost, doc, styles, pseudoStyles, scope)
						a.Link(id, kid)
					}
				}
			}
			continue
		}

		layoutChild := c
		if n.Data == "textarea" && n.InputValueInitialized && c.Text() {
			textCopy := *c
			if c == textareaText {
				textCopy.DataContent = n.InputControlValue()
			} else {
				textCopy.DataContent = ""
			}
			layoutChild = &textCopy
		}
		kid := buildSubtreeWithHost(a, layoutChild, currentHost, doc, styles, pseudoStyles, scope)
		if c == flTextNode && flRemNode != nil {
			a.Get(kid).Node = flRemNode
		}
		a.Link(id, kid)
	}

	if n.Element() && pseudoStyles != nil {
		if afterStyle, ok := pseudoStyles[style.PseudoKey{NodeID: n.ID, Pseudo: "after"}]; ok {
			afterID := buildPseudoElement(a, doc, n.ID, BoxKindPseudoAfter, afterStyle, scope)
			a.Link(id, afterID)
		}
	}

	return id
}

func buildInlineMarker(a *Arena, doc *dom.Document, n *dom.Node, elemStyle *style.ComputedStyle, pseudoStyles map[style.PseudoKey]*style.ComputedStyle, scope *style.CounterScope) (ObjectID, bool) {
	var markerStyle *style.ComputedStyle
	text := ""
	if pseudoStyles != nil {
		if ms, ok := pseudoStyles[style.PseudoKey{NodeID: n.ID, Pseudo: "marker"}]; ok && ms != nil {
			clone := *ms
			markerStyle = &clone
			if len(ms.ContentParts) > 0 {
				text = style.EvaluateContentWithQuotes(ms.ContentParts, scope, ms.Quotes, &a.QuoteDepth)
			} else if ms.ContentIsString {
				text = ms.Content
			} else {
				text = ms.Content
			}
		}
	}
	if text == "" || text == "normal" {
		text = defaultMarkerText(elemStyle, scope)
		if text == "" {
			return 0, false
		}
	}
	if text == "none" {
		return 0, false
	}
	if markerStyle == nil {
		clone := *elemStyle
		markerStyle = &clone
	}
	markerStyle.Display = style.DisplayInline
	id, obj := a.Alloc()
	obj.flags |= flagAnonymous
	obj.Style = markerStyle
	a.setKey(id, NewBoxKey(uint32(n.ID), BoxKindPseudoMarker, 0))
	obj.Node = doc.NewText(text)
	return id, true
}

func defaultMarkerText(s *style.ComputedStyle, scope *style.CounterScope) string {
	if s == nil || s.ListStyleType == style.ListStyleNone {
		return ""
	}
	ordinal := 1
	if scope != nil {
		if v, ok := scope.Lookup("list-item"); ok {
			ordinal = v
		}
	}
	switch s.ListStyleType {
	case style.ListStyleDisc:
		return "• "
	case style.ListStyleCircle:
		return "◦ "
	case style.ListStyleSquare:
		return "▪ "
	case style.ListStyleDecimal:
		return strconv.Itoa(ordinal) + ". "
	case style.ListStyleDecimalLeadingZero:
		return style.FormatCounter(ordinal, "decimal-leading-zero") + ". "
	case style.ListStyleUpperRoman:
		return style.FormatCounter(ordinal, "upper-roman") + ". "
	case style.ListStyleLowerRoman:
		return style.FormatCounter(ordinal, "lower-roman") + ". "
	case style.ListStyleUpperAlpha:
		return style.FormatCounter(ordinal, "upper-alpha") + ". "
	case style.ListStyleLowerAlpha:
		return style.FormatCounter(ordinal, "lower-alpha") + ". "
	case style.ListStyleGeorgian:
		return style.FormatCounter(ordinal, "georgian") + ". "
	case style.ListStyleArmenian:
		return style.FormatCounter(ordinal, "armenian") + ". "
	}
	return ""
}

func buildPseudoElement(a *Arena, doc *dom.Document, nodeID dom.NodeID, kind BoxKind, pseudoStyle *style.ComputedStyle, scope *style.CounterScope) ObjectID {
	id, obj := a.Alloc()
	obj.flags |= flagAnonymous
	obj.Style = pseudoStyle
	a.setKey(id, NewBoxKey(uint32(nodeID), kind, 0))

	if strings.Contains(strings.ToLower(pseudoStyle.ContentRaw), "url(") {
		if parts := a.generatedImageParts(pseudoStyle.ContentRaw); len(parts) != 0 {
			a.buildGeneratedImageContent(doc, id, nodeID, kind, pseudoStyle, parts)
			return id
		}
	}
	text := pseudoStyle.Content
	if len(pseudoStyle.ContentParts) > 0 {
		text = style.EvaluateContentWithQuotes(pseudoStyle.ContentParts, scope, pseudoStyle.Quotes, &a.QuoteDepth)
	}
	textNode := doc.NewText(text)
	obj.Node = textNode

	return id
}

func flexOrGridContainer(s *style.ComputedStyle) bool {
	if s == nil {
		return false
	}
	switch s.Display {
	case style.DisplayFlex, style.DisplayInlineFlex, style.DisplayGrid, style.DisplayInlineGrid:
		return true
	}
	return false
}

func buildBackdropPseudoElement(a *Arena, nodeID dom.NodeID, pseudoStyle *style.ComputedStyle) ObjectID {
	id, obj := a.Alloc()
	obj.flags |= flagAnonymous
	obj.Style = pseudoStyle
	a.setKey(id, NewBoxKey(uint32(nodeID), BoxKindPseudoBackdrop, 0))
	return id
}

func buildFirstLetterPseudoElement(a *Arena, doc *dom.Document, nodeID dom.NodeID, letter string, pseudoStyle *style.ComputedStyle) ObjectID {
	id, obj := a.Alloc()
	st := pseudoStyle
	if st.Float != style.FloatNone && st.Display == style.DisplayInline {
		stCopy := *st
		stCopy.Display = style.DisplayBlock
		st = &stCopy
	}
	obj.Style = st
	a.setKey(id, NewBoxKey(uint32(nodeID), BoxKindPseudoFirstLetter, 0))
	obj.Node = doc.NewText(letter)
	return id
}

type ViewTransitionRect struct {
	Name           string
	X0, Y0, X1, Y1 float32
}

func (a *Arena) FindViewTransitions() []ViewTransitionRect {
	var result []ViewTransitionRect
	for i := range a.Objects {
		obj := &a.Objects[i]
		if obj.Node != nil && obj.Node.Element() && obj.Style != nil && obj.Style.ViewTransitionName != "" && obj.Style.ViewTransitionName != "none" {
			x0, y0, x1, y1 := obj.BorderRect()
			result = append(result, ViewTransitionRect{
				Name: obj.Style.ViewTransitionName,
				X0:   x0, Y0: y0, X1: x1, Y1: y1,
			})
		}
	}
	return result
}
