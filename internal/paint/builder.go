package paint

import (
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

type Builder struct {
	list             *List
	arena            *layout.Arena
	scale            float32
	metrics          layout.Metrics
	focus            focusState
	selection        map[layout.BoxKey]SelSpan
	selectedElems    map[layout.BoxKey]frame.Color
	find             map[layout.BoxKey][]FindMark
	validation       *ValidationBubble
	listbox          *ListBox
	inspect          *InspectHighlight
	scrollOffset     func(obj *layout.Object, prop string) float64
	scrollExtent     func(obj *layout.Object) (float64, float64)
	rootScrollX      float32
	rootScrollY      float32
	canvasOwner      layout.ObjectID
	bgClip           *[4]float32
	groupHeadStack   []int32
	zBase            string
	firstLineBands   map[layout.ObjectID]firstLineBand
	glyphSlab        []GlyphRun
	glyphSlabIdx     int
	textGradient     *textClipGradient
	lastSlotStyle    *style.ComputedStyle
	lastSlotFontSize int32
	lastSlot         frame.FontSlot
	lastAscent       int32
}

type textClipGradient struct {
	linear frame.LinearGradient
	radial frame.RadialGradient
	rect   frame.Rect
}

func (b *Builder) allocGlyphs(n int) []GlyphRun {
	if n <= 0 {
		return nil
	}
	if n > 4096 {
		return make([]GlyphRun, n)
	}
	if b.glyphSlabIdx+n > len(b.glyphSlab) {
		b.glyphSlab = make([]GlyphRun, 4096)
		b.glyphSlabIdx = 0
	}
	start := b.glyphSlabIdx
	b.glyphSlabIdx += n
	return b.glyphSlab[start:b.glyphSlabIdx:b.glyphSlabIdx]
}

type focusState struct {
	object            *layout.Object
	caret             int
	marked            string
	markedLen         int
	compositionNode   uint32
	compositionOffset int
}

func NewBuilder(list *List, arena *layout.Arena, scale float32, metrics layout.Metrics) *Builder {
	return &Builder{list: list, arena: arena, scale: scale, metrics: metrics}
}

func (b *Builder) SetFocus(obj *layout.Object, caret int, marked string, markedLen int) {
	b.focus = focusState{object: obj, caret: caret, marked: marked, markedLen: markedLen}
}

func (b *Builder) SetCompositionCaret(nodeID uint32, offset int) {
	b.focus.compositionNode = nodeID
	b.focus.compositionOffset = offset
}

func (b *Builder) SetSelection(spans []SelSpan) {
	b.selection = make(map[layout.BoxKey]SelSpan, len(spans))
	for _, sp := range spans {
		b.selection[sp.Key] = sp
	}
}

func (b *Builder) SetSelectedElements(fills map[layout.BoxKey]frame.Color) {
	b.selectedElems = fills
}

func (b *Builder) SetFind(marks []FindMark) {
	b.find = make(map[layout.BoxKey][]FindMark, len(marks))
	for _, m := range marks {
		b.find[m.Key] = append(b.find[m.Key], m)
	}
}

func (b *Builder) SetScrollOffsetProvider(fn func(obj *layout.Object, prop string) float64) {
	b.scrollOffset = fn
}

func (b *Builder) SetScrollExtentProvider(fn func(obj *layout.Object) (float64, float64)) {
	b.scrollExtent = fn
}

func (b *Builder) SetRootScroll(x, y float64) {
	b.rootScrollX = float32(x)
	b.rootScrollY = float32(y)
}

func (b *Builder) Build(root layout.ObjectID) {
	b.list.SetRootScrollMeta(b.scale, b.rootScrollX, b.rootScrollY)
	b.canvasOwner = b.canvasBackgroundOwner()
	b.paintBox(root, nil, 0, 1, false)
	b.paintValidationBubble()
	b.paintSelectListBox()
	b.paintInspectHighlight()
}
