package engine

import (
	"maps"
	"slices"
	"time"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/style"
)

type layoutStyleKey struct {
	Display, Position, Float, Clear               uint8
	FlowRoot                                      bool
	FixedCB                                       bool
	Overflow, OverflowX, OverflowY                uint8
	BoxSizing                                     uint8
	Visibility, ContentVisibility                 string
	ContainIntrinsicWidth, ContainIntrinsicHeight float32
	AnchorName, PositionAnchor                    string
	PositionAnchorNodeID                          dom.NodeID
	PositionArea                                  string
	TopAnchor, RightAnchor                        string
	BottomAnchor, LeftAnchor                      string
	WidthAnchor, HeightAnchor                     string
	TextWrap, ViewTransitionName                  string
	ShapeOutside                                  string
	LineClamp                                     int
	ShapeMargin                                   float32
	Width, Height, MinWidth, MinHeight            float32
	WidthStretch, HeightStretch                   bool
	MinWidthAuto                                  bool
	WidthIntrinsic                                uint8
	MinWidthIntrinsic, MaxWidthIntrinsic          uint8
	MaxWidth, MaxHeight                           float32
	MarginTop, MarginRight                        float32
	MarginBottom, MarginLeft                      float32
	MarginLeftAuto, MarginRightAuto               bool
	PaddingTop, PaddingRight                      float32
	PaddingBottom, PaddingLeft                    float32
	BorderTopWidth, BorderRightWidth              float32
	BorderBottomWidth, BorderLeftWidth            float32
	BorderTopStyle, BorderRightStyle              string
	BorderBottomStyle, BorderLeftStyle            string
	BorderImage                                   css.BorderImage
	Top, Right, Bottom, Left                      float32
	HasTop, HasRight, HasBottom, HasLeft          bool
	FontSlot                                      frame.FontSlot
	FontSize, LineHeight                          float32
	LineHeightRatio, LineHeightEm                 float32
	FirstLineSpecified                            uint8
	Direction                                     string
	TextAlign                                     style.TextAlign
	TextIndent                                    float32
	TextTransform, VerticalAlign                  string
	WhiteSpace                                    style.WhiteSpace
	WordSpacing, LetterSpacing                    float32
	WordBreak, Hyphens                            string
	TabSize                                       float32
	WritingMode, TextOrientation                  string
	FontVariantNumeric                            string
	FlexDirection, FlexWrap                       uint8
	FlexGrow, FlexShrink, FlexBasis               float32
	JustifyContent, AlignItems, AlignSelf         string
	AlignContent                                  string
	RowGap, ColumnGap                             float32
	Order                                         int
	GridTemplateColumns, GridTemplateRows         string
	GridTemplateAreas, GridArea                   string
	GridColumn, GridRow                           string
	GridColumnSpan, GridRowSpan                   int
	JustifyItems                                  string
	TableLayout                                   string
	BorderCollapse                                bool
	BorderSpacingH, BorderSpacingV                float32
	Content                                       string
	AspectRatio                                   float32
	OffsetPath, OffsetRotate                      string
	OffsetDistance                                float32
	ScrollPaddingTop, ScrollPaddingRight          float32
	ScrollPaddingBottom, ScrollPaddingLeft        float32
	ScrollMarginTop, ScrollMarginRight            float32
	ScrollMarginBottom, ScrollMarginLeft          float32
	ContainerType, ContainerName                  string
	AnimationName                                 string
	AnimationDuration, AnimationDelay             time.Duration
	AnimationIterCount                            int
	AnimationDirection                            css.AnimationDirection
	AnimationFillMode                             css.AnimationFillMode
	AnimationTimeline                             string
}

type layoutStyleRefs struct {
	ContentParts     []style.ContentPart
	CounterReset     map[string]int
	CounterSet       map[string]int
	CounterIncrement map[string]int
	Quotes           []string
	Animations       css.AnimationList
	WidthCalc        style.DeferredLength
	HeightCalc       style.DeferredLength
	MinWidthCalc     style.DeferredLength
	MinHeightCalc    style.DeferredLength
	MaxWidthCalc     style.DeferredLength
	MaxHeightCalc    style.DeferredLength
}

func layoutRefsOf(s *style.ComputedStyle) layoutStyleRefs {
	if s == nil {
		return layoutStyleRefs{}
	}
	return layoutStyleRefs{
		ContentParts:     s.ContentParts,
		CounterReset:     s.CounterReset,
		CounterSet:       s.CounterSet,
		CounterIncrement: s.CounterIncrement,
		Quotes:           s.Quotes,
		Animations:       s.AnimationList(),
		WidthCalc:        s.WidthCalc,
		HeightCalc:       s.HeightCalc,
		MinWidthCalc:     s.MinWidthCalc,
		MinHeightCalc:    s.MinHeightCalc,
		MaxWidthCalc:     s.MaxWidthCalc,
		MaxHeightCalc:    s.MaxHeightCalc,
	}
}

func (r layoutStyleRefs) empty() bool {
	return len(r.ContentParts) == 0 && len(r.CounterReset) == 0 && len(r.CounterSet) == 0 &&
		len(r.CounterIncrement) == 0 && len(r.Quotes) == 0 && r.Animations.Count() == 0 &&
		!r.WidthCalc.Set && !r.HeightCalc.Set && !r.MinWidthCalc.Set &&
		!r.MinHeightCalc.Set && !r.MaxWidthCalc.Set && !r.MaxHeightCalc.Set
}

func animationListEqual(a, b css.AnimationList) bool {
	return slices.Equal(a.Names, b.Names) &&
		slices.Equal(a.Durations, b.Durations) &&
		slices.Equal(a.Timings, b.Timings) &&
		slices.Equal(a.Delays, b.Delays) &&
		slices.Equal(a.IterCounts, b.IterCounts) &&
		slices.Equal(a.Directions, b.Directions) &&
		slices.Equal(a.FillModes, b.FillModes) &&
		slices.Equal(a.PlayStates, b.PlayStates)
}

func layoutRefsEqual(a, b layoutStyleRefs) bool {
	return slices.Equal(a.ContentParts, b.ContentParts) &&
		maps.Equal(a.CounterReset, b.CounterReset) &&
		maps.Equal(a.CounterSet, b.CounterSet) &&
		maps.Equal(a.CounterIncrement, b.CounterIncrement) &&
		slices.Equal(a.Quotes, b.Quotes) &&
		animationListEqual(a.Animations, b.Animations) &&
		a.WidthCalc.Equal(b.WidthCalc) &&
		a.HeightCalc.Equal(b.HeightCalc) &&
		a.MinWidthCalc.Equal(b.MinWidthCalc) &&
		a.MinHeightCalc.Equal(b.MinHeightCalc) &&
		a.MaxWidthCalc.Equal(b.MaxWidthCalc) &&
		a.MaxHeightCalc.Equal(b.MaxHeightCalc)
}

func layoutStyleEqual(a, b *style.ComputedStyle) bool {
	if a == b {
		return true
	}
	if !layoutStyleKeyEqual(a, b) {
		return false
	}
	ra, rb := layoutRefsOf(a), layoutRefsOf(b)
	if ra.empty() && rb.empty() {
		return true
	}
	return layoutRefsEqual(ra, rb)
}

func makeLayoutStyleKey(s *style.ComputedStyle) layoutStyleKey {
	if s == nil {
		return layoutStyleKey{}
	}
	var anchorName, positionAnchor, positionArea, topAnchor, rightAnchor, bottomAnchor, leftAnchor, widthAnchor, heightAnchor, viewTransitionName string
	if s.Rare != nil {
		anchorName, positionAnchor, positionArea = s.Rare.AnchorName, s.Rare.PositionAnchor, s.Rare.PositionArea
		topAnchor, rightAnchor, bottomAnchor, leftAnchor = s.Rare.TopAnchor, s.Rare.RightAnchor, s.Rare.BottomAnchor, s.Rare.LeftAnchor
		widthAnchor, heightAnchor, viewTransitionName = s.Rare.WidthAnchor, s.Rare.HeightAnchor, s.Rare.ViewTransitionName
	}
	return layoutStyleKey{
		Display: uint8(s.Display), Position: uint8(s.Position), Float: uint8(s.Float), Clear: uint8(s.Clear),
		FlowRoot: s.FlowRoot,
		FixedCB:  style.EstablishesFixedContainingBlock(s),
		Overflow: uint8(s.Overflow), OverflowX: uint8(s.OverflowX), OverflowY: uint8(s.OverflowY), BoxSizing: uint8(s.BoxSizing),
		Visibility: s.Visibility, ContentVisibility: s.ContentVisibility,
		ContainIntrinsicWidth: s.ContainIntrinsicWidth, ContainIntrinsicHeight: s.ContainIntrinsicHeight,
		AnchorName: anchorName, PositionAnchor: positionAnchor, PositionAnchorNodeID: s.PositionAnchorNodeID, PositionArea: positionArea,
		TopAnchor: topAnchor, RightAnchor: rightAnchor,
		BottomAnchor: bottomAnchor, LeftAnchor: leftAnchor, WidthAnchor: widthAnchor, HeightAnchor: heightAnchor,
		TextWrap: s.TextWrap, ViewTransitionName: viewTransitionName, ShapeOutside: s.ShapeOutside,
		LineClamp: s.LineClamp, ShapeMargin: s.ShapeMargin,
		Width: s.Width, Height: s.Height, MinWidth: s.MinWidth, MinHeight: s.MinHeight, MaxWidth: s.MaxWidth, MaxHeight: s.MaxHeight,
		WidthStretch: s.WidthStretch, HeightStretch: s.HeightStretch,
		MinWidthAuto: s.MinWidthAuto, WidthIntrinsic: uint8(s.WidthIntrinsic), MinWidthIntrinsic: uint8(s.MinWidthIntrinsic), MaxWidthIntrinsic: uint8(s.MaxWidthIntrinsic),
		MarginTop: s.MarginTop, MarginRight: s.MarginRight, MarginBottom: s.MarginBottom, MarginLeft: s.MarginLeft,
		MarginLeftAuto: s.MarginLeftAuto, MarginRightAuto: s.MarginRightAuto,
		PaddingTop: s.PaddingTop, PaddingRight: s.PaddingRight, PaddingBottom: s.PaddingBottom, PaddingLeft: s.PaddingLeft,
		BorderTopWidth: s.BorderTopWidth, BorderRightWidth: s.BorderRightWidth,
		BorderBottomWidth: s.BorderBottomWidth, BorderLeftWidth: s.BorderLeftWidth,
		BorderTopStyle: s.BorderTopStyle, BorderRightStyle: s.BorderRightStyle,
		BorderBottomStyle: s.BorderBottomStyle, BorderLeftStyle: s.BorderLeftStyle, BorderImage: s.BorderImageValue(),
		Top: s.Top, Right: s.Right, Bottom: s.Bottom, Left: s.Left,
		HasTop: s.HasTop, HasRight: s.HasRight, HasBottom: s.HasBottom, HasLeft: s.HasLeft,
		FontSlot: s.FontSlot(), FontSize: s.FontSize, LineHeight: s.LineHeight,
		LineHeightRatio: s.LineHeightRatio, LineHeightEm: s.LineHeightEm, FirstLineSpecified: s.FirstLineSpecified(), Direction: s.Direction,
		TextAlign: s.TextAlign, TextIndent: s.TextIndent, TextTransform: s.TextTransform, VerticalAlign: s.VerticalAlign,
		WhiteSpace: s.WhiteSpace, WordSpacing: s.WordSpacing, LetterSpacing: s.LetterSpacing,
		WordBreak: s.WordBreak, Hyphens: s.Hyphens, TabSize: s.TabSize,
		WritingMode: s.WritingMode, TextOrientation: s.TextOrientation, FontVariantNumeric: s.FontVariantNumeric,
		FlexDirection: uint8(s.FlexDirection), FlexWrap: uint8(s.FlexWrap), FlexGrow: s.FlexGrow, FlexShrink: s.FlexShrink,
		FlexBasis: s.FlexBasis, JustifyContent: s.JustifyContent, AlignItems: s.AlignItems,
		AlignSelf: s.AlignSelf, AlignContent: s.AlignContent, RowGap: s.RowGap, ColumnGap: s.ColumnGap, Order: s.Order,
		GridTemplateColumns: s.GridTemplateColumns, GridTemplateRows: s.GridTemplateRows,
		GridTemplateAreas: s.GridTemplateAreas, GridArea: s.GridArea,
		GridColumn: s.GridColumn, GridRow: s.GridRow, GridColumnSpan: s.GridColumnSpan, GridRowSpan: s.GridRowSpan,
		JustifyItems: s.JustifyItems, TableLayout: s.TableLayout, BorderCollapse: s.BorderCollapse,
		BorderSpacingH: s.BorderSpacingH, BorderSpacingV: s.BorderSpacingV,
		Content: s.Content, AspectRatio: s.AspectRatio,
		OffsetPath: s.OffsetPath, OffsetRotate: s.OffsetRotate, OffsetDistance: s.OffsetDistance,
		ScrollPaddingTop: s.ScrollPaddingTop, ScrollPaddingRight: s.ScrollPaddingRight,
		ScrollPaddingBottom: s.ScrollPaddingBottom, ScrollPaddingLeft: s.ScrollPaddingLeft,
		ScrollMarginTop: s.ScrollMarginTop, ScrollMarginRight: s.ScrollMarginRight,
		ScrollMarginBottom: s.ScrollMarginBottom, ScrollMarginLeft: s.ScrollMarginLeft,
		ContainerType: s.ContainerType, ContainerName: s.ContainerName,
		AnimationName: s.AnimationName, AnimationDuration: s.AnimationDuration, AnimationDelay: s.AnimationDelay,
		AnimationIterCount: s.AnimationIterCount, AnimationDirection: s.AnimationDirection,
		AnimationFillMode: s.AnimationFillMode, AnimationTimeline: s.AnimationTimeline,
	}
}

func sameLayoutStyles(before, after map[dom.NodeID]*style.ComputedStyle) bool {
	if len(before) != len(after) {
		return false
	}
	for id, oldStyle := range before {
		newStyle, ok := after[id]
		if !ok || !layoutStyleEqual(oldStyle, newStyle) {
			return false
		}
	}
	return true
}

func sameLayoutPseudoStyles(before, after map[style.PseudoKey]*style.ComputedStyle) bool {
	if len(before) != len(after) {
		return false
	}
	for key, oldStyle := range before {
		newStyle, ok := after[key]
		if !ok || !layoutStyleEqual(oldStyle, newStyle) {
			return false
		}
	}
	return true
}

func interactiveLayoutChanged(resolution style.InteractiveResolution, current map[dom.NodeID]*style.ComputedStyle, pseudos map[style.PseudoKey]*style.ComputedStyle) bool {
	for id, before := range resolution.PreviousStyles {
		after, ok := current[id]
		if !ok || !layoutStyleEqual(before, after) {
			return true
		}
	}
	if len(resolution.PreviousPseudo) == 0 && len(pseudos) == 0 {
		return false
	}
	for _, id := range resolution.Nodes {
		for _, pseudo := range [...]string{"before", "after", "first-letter", "first-line"} {
			key := style.PseudoKey{NodeID: id, Pseudo: pseudo}
			before, hadBefore := resolution.PreviousPseudo[key]
			after, hasAfter := pseudos[key]
			if hadBefore != hasAfter || (hadBefore && !layoutStyleEqual(before, after)) {
				return true
			}
		}
	}
	return false
}

func layoutStyleKeyEqual(a, b *style.ComputedStyle) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return makeLayoutStyleKey(a) == makeLayoutStyleKey(b)
	}
	return a.Display == b.Display && a.Position == b.Position && a.Float == b.Float && a.Clear == b.Clear &&
		a.FlowRoot == b.FlowRoot &&
		style.EstablishesFixedContainingBlock(a) == style.EstablishesFixedContainingBlock(b) &&
		a.Overflow == b.Overflow && a.OverflowX == b.OverflowX && a.OverflowY == b.OverflowY && a.BoxSizing == b.BoxSizing &&
		a.Width == b.Width && a.Height == b.Height && a.MinWidth == b.MinWidth && a.MinHeight == b.MinHeight &&
		a.WidthStretch == b.WidthStretch && a.HeightStretch == b.HeightStretch &&
		a.MaxWidth == b.MaxWidth && a.MaxHeight == b.MaxHeight && a.MinWidthAuto == b.MinWidthAuto &&
		a.WidthIntrinsic == b.WidthIntrinsic && a.MinWidthIntrinsic == b.MinWidthIntrinsic && a.MaxWidthIntrinsic == b.MaxWidthIntrinsic &&
		a.MarginTop == b.MarginTop && a.MarginRight == b.MarginRight && a.MarginBottom == b.MarginBottom && a.MarginLeft == b.MarginLeft &&
		a.MarginLeftAuto == b.MarginLeftAuto && a.MarginRightAuto == b.MarginRightAuto &&
		a.PaddingTop == b.PaddingTop && a.PaddingRight == b.PaddingRight && a.PaddingBottom == b.PaddingBottom && a.PaddingLeft == b.PaddingLeft &&
		a.BorderTopWidth == b.BorderTopWidth && a.BorderRightWidth == b.BorderRightWidth &&
		a.BorderBottomWidth == b.BorderBottomWidth && a.BorderLeftWidth == b.BorderLeftWidth &&
		a.BorderTopStyle == b.BorderTopStyle && a.BorderRightStyle == b.BorderRightStyle &&
		a.BorderBottomStyle == b.BorderBottomStyle && a.BorderLeftStyle == b.BorderLeftStyle &&
		a.Top == b.Top && a.Right == b.Right && a.Bottom == b.Bottom && a.Left == b.Left &&
		a.HasTop == b.HasTop && a.HasRight == b.HasRight && a.HasBottom == b.HasBottom && a.HasLeft == b.HasLeft &&
		a.FontSize == b.FontSize && a.LineHeight == b.LineHeight && a.FontSlot() == b.FontSlot() &&
		a.LineHeightRatio == b.LineHeightRatio && a.LineHeightEm == b.LineHeightEm && a.FirstLineSpecified() == b.FirstLineSpecified() &&
		a.Visibility == b.Visibility && a.ContentVisibility == b.ContentVisibility &&
		a.ContainIntrinsicWidth == b.ContainIntrinsicWidth && a.ContainIntrinsicHeight == b.ContainIntrinsicHeight &&
		a.Direction == b.Direction && a.TextAlign == b.TextAlign && a.TextIndent == b.TextIndent &&
		a.TextTransform == b.TextTransform && a.VerticalAlign == b.VerticalAlign && a.WhiteSpace == b.WhiteSpace &&
		a.WordSpacing == b.WordSpacing && a.LetterSpacing == b.LetterSpacing && a.WordBreak == b.WordBreak && a.Hyphens == b.Hyphens && a.TabSize == b.TabSize &&
		a.WritingMode == b.WritingMode && a.TextOrientation == b.TextOrientation && a.FontVariantNumeric == b.FontVariantNumeric &&
		a.FlexDirection == b.FlexDirection && a.FlexWrap == b.FlexWrap && a.FlexGrow == b.FlexGrow && a.FlexShrink == b.FlexShrink && a.FlexBasis == b.FlexBasis &&
		a.JustifyContent == b.JustifyContent && a.AlignItems == b.AlignItems && a.AlignSelf == b.AlignSelf && a.AlignContent == b.AlignContent &&
		a.RowGap == b.RowGap && a.ColumnGap == b.ColumnGap && a.Order == b.Order &&
		a.GridTemplateColumns == b.GridTemplateColumns && a.GridTemplateRows == b.GridTemplateRows &&
		a.GridTemplateAreas == b.GridTemplateAreas && a.GridArea == b.GridArea &&
		a.GridColumn == b.GridColumn && a.GridRow == b.GridRow && a.GridColumnSpan == b.GridColumnSpan && a.GridRowSpan == b.GridRowSpan &&
		a.JustifyItems == b.JustifyItems && a.TableLayout == b.TableLayout && a.BorderCollapse == b.BorderCollapse &&
		a.BorderSpacingH == b.BorderSpacingH && a.BorderSpacingV == b.BorderSpacingV &&
		a.Content == b.Content && a.AspectRatio == b.AspectRatio && a.LineClamp == b.LineClamp &&
		a.TextWrap == b.TextWrap && rareAnchorFieldsEqual(a.Rare, b.Rare) && a.PositionAnchorNodeID == b.PositionAnchorNodeID && a.ShapeOutside == b.ShapeOutside && a.ShapeMargin == b.ShapeMargin &&
		a.OffsetPath == b.OffsetPath && a.OffsetRotate == b.OffsetRotate && a.OffsetDistance == b.OffsetDistance &&
		a.ScrollPaddingTop == b.ScrollPaddingTop && a.ScrollPaddingRight == b.ScrollPaddingRight &&
		a.ScrollPaddingBottom == b.ScrollPaddingBottom && a.ScrollPaddingLeft == b.ScrollPaddingLeft &&
		a.ScrollMarginTop == b.ScrollMarginTop && a.ScrollMarginRight == b.ScrollMarginRight &&
		a.ScrollMarginBottom == b.ScrollMarginBottom && a.ScrollMarginLeft == b.ScrollMarginLeft &&
		a.ContainerType == b.ContainerType && a.ContainerName == b.ContainerName &&
		a.AnimationName == b.AnimationName && a.AnimationDuration == b.AnimationDuration && a.AnimationDelay == b.AnimationDelay &&
		a.AnimationIterCount == b.AnimationIterCount && a.AnimationDirection == b.AnimationDirection &&
		a.AnimationFillMode == b.AnimationFillMode && a.AnimationTimeline == b.AnimationTimeline &&
		a.BorderImageValue() == b.BorderImageValue()
}

func rareAnchorFieldsEqual(a, b *style.RareStyle) bool {
	if a == b {
		return true
	}
	if a == nil {
		return b.ViewTransitionName == "" && b.AnchorName == "" && b.PositionAnchor == "" && b.PositionArea == "" &&
			b.TopAnchor == "" && b.RightAnchor == "" && b.BottomAnchor == "" && b.LeftAnchor == "" &&
			b.WidthAnchor == "" && b.HeightAnchor == ""
	}
	if b == nil {
		return a.ViewTransitionName == "" && a.AnchorName == "" && a.PositionAnchor == "" && a.PositionArea == "" &&
			a.TopAnchor == "" && a.RightAnchor == "" && a.BottomAnchor == "" && a.LeftAnchor == "" &&
			a.WidthAnchor == "" && a.HeightAnchor == ""
	}
	return a.ViewTransitionName == b.ViewTransitionName && a.AnchorName == b.AnchorName &&
		a.PositionAnchor == b.PositionAnchor && a.PositionArea == b.PositionArea &&
		a.TopAnchor == b.TopAnchor && a.RightAnchor == b.RightAnchor &&
		a.BottomAnchor == b.BottomAnchor && a.LeftAnchor == b.LeftAnchor &&
		a.WidthAnchor == b.WidthAnchor && a.HeightAnchor == b.HeightAnchor
}
